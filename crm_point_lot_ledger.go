package task

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

const (
	LotStatusPending   = "pending"
	LotStatusAvailable = "available"
	LotStatusPartial   = "partial"
	LotStatusExhausted = "exhausted"
	LotStatusExpired   = "expired"

	ReversalNone     = "none"
	ReversalPartial  = "partial"
	ReversalComplete = "complete"

	EntryKindAccrue     = "accrue"
	EntryKindDeduct     = "deduct"
	EntryKindReverse    = "reverse"
	EntryKindExpire     = "expire"
	EntryKindCompensate = "compensate"
)

var (
	ErrLotNotFound        = errors.New("point lot not found")
	ErrInvalidAmount      = errors.New("invalid point amount")
	ErrInvalidTimeRange   = errors.New("invalid point time range")
	ErrActiveLotLimit     = errors.New("active point lot limit reached")
	ErrLotEntryLimit      = errors.New("point lot entry limit reached")
	ErrInsufficientPoints = errors.New("insufficient points")
	ErrReverseExceeds     = errors.New("reverse amount exceeds reversible amount")
	ErrLotExpired         = errors.New("point lot already expired")
)

// LedgerConfig carries the member limits, the compensation validity window and
// the accounting close cut-off.
type LedgerConfig struct {
	MaxActiveLots    int
	MaxEntriesPerLot int
	PageSize         int
	CompensationTTL  time.Duration
	ClosedBefore     time.Time
}

// PointLot is one accrual batch of member points.
type PointLot struct {
	ID             string
	MemberID       string
	Accrued        int64
	Used           int64
	Reversed       int64
	Remaining      int64
	EffectiveAt    time.Time
	ExpiresAt      time.Time
	Seq            int64
	Status         string
	ReversalStatus string
	SourceLotID    string
	Compensation   bool
}

// PointEntry is one movement recorded against a point lot.
type PointEntry struct {
	ID           string
	MemberID     string
	LotID        string
	Kind         string
	Points       int64
	At           time.Time
	ExpiresAt    time.Time
	SourceLotID  string
	ClosedPeriod string
	Seq          int64
}

// ReverseResult describes whether a reversal went back to the original lot or
// had to be booked into a compensation lot.
type ReverseResult struct {
	LotID                 string
	Reversed              int64
	Restored              bool
	CompensationLotID     string
	CompensationExpiresAt time.Time
	ClosedPeriod          bool
}

// ExpireReport is one page of an expiry scan.
type ExpireReport struct {
	Scanned       int
	ExpiredLots   int
	PointsRemoved int64
	NextCursor    string
	More          bool
}

// MemberSummary is the member-side view of usable points.
type MemberSummary struct {
	MemberID     string
	Balance      int64
	ActiveLots   int
	ExpiringSoon int
	At           time.Time
}

type memberLedger struct {
	mu           sync.RWMutex
	lots         []PointLot
	entries      []PointEntry
	nextLotSeq   int64
	nextEntrySeq int64
}

// CrmPointLotLedger keeps member points in accrual lots.
type CrmPointLotLedger struct {
	cfg              LedgerConfig
	mu               sync.RWMutex
	members          map[string]*memberLedger
	nextID           atomic.Int64
	lastExpireCursor string
}

func NewCrmPointLotLedger(cfg LedgerConfig) *CrmPointLotLedger {
	return &CrmPointLotLedger{
		cfg:     normalizeConfig(cfg),
		members: make(map[string]*memberLedger),
	}
}

func normalizeConfig(cfg LedgerConfig) LedgerConfig {
	if cfg.PageSize <= 0 {
		cfg.PageSize = 20
	}
	if cfg.CompensationTTL <= 0 {
		cfg.CompensationTTL = 30 * 24 * time.Hour
	}
	return cfg
}

func (l *CrmPointLotLedger) newID(prefix string) string {
	return fmt.Sprintf("%s%d", prefix, l.nextID.Add(1))
}

func (l *CrmPointLotLedger) getMember(memberID string) *memberLedger {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.members[memberID]
}

func (l *CrmPointLotLedger) getOrCreateMember(memberID string) *memberLedger {
	l.mu.Lock()
	defer l.mu.Unlock()
	if member := l.members[memberID]; member != nil {
		return member
	}
	member := &memberLedger{}
	l.members[memberID] = member
	return member
}

func (l *CrmPointLotLedger) Accrue(memberID string, points int64, effectiveAt, expiresAt time.Time) (PointLot, error) {
	if points <= 0 {
		return PointLot{}, ErrInvalidAmount
	}
	if !effectiveAt.Before(expiresAt) {
		return PointLot{}, ErrInvalidTimeRange
	}

	member := l.getOrCreateMember(memberID)
	member.mu.Lock()
	defer member.mu.Unlock()

	if l.cfg.MaxActiveLots > 0 && member.activeLotCount() >= l.cfg.MaxActiveLots {
		return PointLot{}, ErrActiveLotLimit
	}

	member.nextLotSeq++
	member.nextEntrySeq++
	lot := PointLot{
		ID:             l.newID("lot-"),
		MemberID:       memberID,
		Accrued:        points,
		Remaining:      points,
		EffectiveAt:    effectiveAt,
		ExpiresAt:      expiresAt,
		Seq:            member.nextLotSeq,
		Status:         LotStatusPending,
		ReversalStatus: ReversalNone,
	}
	entry := PointEntry{
		ID:        l.newID("entry-"),
		MemberID:  memberID,
		LotID:     lot.ID,
		Kind:      EntryKindAccrue,
		Points:    points,
		At:        effectiveAt,
		ExpiresAt: expiresAt,
		Seq:       member.nextEntrySeq,
	}
	member.lots = append(member.lots, lot)
	member.entries = append(member.entries, entry)
	return lot, nil
}

func (l *CrmPointLotLedger) Deduct(memberID string, points int64, at time.Time) ([]PointEntry, error) {
	if points <= 0 {
		return nil, ErrInvalidAmount
	}

	member := l.getMember(memberID)
	if member == nil {
		return nil, ErrInsufficientPoints
	}
	member.mu.Lock()
	defer member.mu.Unlock()

	indices := member.usableLotIndices(at)
	var available int64
	for _, index := range indices {
		available += member.lots[index].Remaining
	}
	if available < points {
		return nil, ErrInsufficientPoints
	}

	type allocation struct {
		index  int
		points int64
	}
	allocations := make([]allocation, 0, len(indices))
	left := points
	for _, index := range indices {
		if left == 0 {
			break
		}
		take := member.lots[index].Remaining
		if take > left {
			take = left
		}
		if l.cfg.MaxEntriesPerLot > 0 && member.entryCount(member.lots[index].ID)+1 > l.cfg.MaxEntriesPerLot {
			return nil, ErrLotEntryLimit
		}
		allocations = append(allocations, allocation{index: index, points: take})
		left -= take
	}

	entries := make([]PointEntry, 0, len(allocations))
	for _, allocation := range allocations {
		lot := &member.lots[allocation.index]
		lot.Used += allocation.points
		lot.Remaining -= allocation.points
		if lot.Remaining == 0 {
			lot.Status = LotStatusExhausted
		} else {
			lot.Status = LotStatusPartial
		}
		member.nextEntrySeq++
		entry := PointEntry{
			ID:        l.newID("entry-"),
			MemberID:  memberID,
			LotID:     lot.ID,
			Kind:      EntryKindDeduct,
			Points:    -allocation.points,
			At:        at,
			ExpiresAt: lot.ExpiresAt,
			Seq:       member.nextEntrySeq,
		}
		member.entries = append(member.entries, entry)
		entries = append(entries, entry)
	}
	return entries, nil
}

func (l *CrmPointLotLedger) Reverse(memberID, lotID string, points int64, at time.Time) (ReverseResult, error) {
	if points <= 0 {
		return ReverseResult{}, ErrInvalidAmount
	}

	member := l.getMember(memberID)
	if member == nil {
		return ReverseResult{}, ErrLotNotFound
	}
	member.mu.Lock()
	defer member.mu.Unlock()

	index := member.lotIndex(lotID)
	if index < 0 {
		return ReverseResult{}, ErrLotNotFound
	}
	lot := &member.lots[index]
	reversible := member.reversibleAmount(lotID)
	closed := l.closedPeriod(at)
	expiresNow := !at.Before(lot.ExpiresAt)
	needsExpiry := expiresNow && lot.Status != LotStatusExpired && lot.Remaining > 0
	if needsExpiry {
		reversible += lot.Remaining
	}
	if lot.Reversed >= reversible || points > reversible-lot.Reversed {
		return ReverseResult{}, ErrReverseExceeds
	}
	direct := closed == "" && !needsExpiry && lot.Status != LotStatusExpired && lot.Status != LotStatusExhausted && lot.Remaining > 0

	if direct {
		if l.cfg.MaxEntriesPerLot > 0 && member.entryCount(lotID)+1 > l.cfg.MaxEntriesPerLot {
			return ReverseResult{}, ErrLotEntryLimit
		}
		lot.Remaining += points
		lot.Reversed += points
		lot.ReversalStatus = reversalStatus(lot.Reversed, reversible)
		lot.Status = restoredLotStatus(*lot)
		member.nextEntrySeq++
		entry := PointEntry{
			ID:        l.newID("entry-"),
			MemberID:  memberID,
			LotID:     lotID,
			Kind:      EntryKindReverse,
			Points:    points,
			At:        at,
			ExpiresAt: lot.ExpiresAt,
			Seq:       member.nextEntrySeq,
		}
		member.entries = append(member.entries, entry)
		return ReverseResult{
			LotID:    lotID,
			Reversed: points,
			Restored: true,
		}, nil
	}

	if needsExpiry && l.cfg.MaxEntriesPerLot > 0 && member.entryCount(lotID)+1 > l.cfg.MaxEntriesPerLot {
		return ReverseResult{}, ErrLotEntryLimit
	}

	activeBefore := member.activeLotCount()
	if needsExpiry && lotIsActive(lot.Status) {
		activeBefore--
	}
	if l.cfg.MaxActiveLots > 0 && activeBefore >= l.cfg.MaxActiveLots {
		return ReverseResult{}, ErrActiveLotLimit
	}

	if needsExpiry {
		remaining := lot.Remaining
		lot.Remaining = 0
		lot.Status = LotStatusExpired
		member.nextEntrySeq++
		entry := PointEntry{
			ID:        l.newID("entry-"),
			MemberID:  memberID,
			LotID:     lotID,
			Kind:      EntryKindExpire,
			Points:    -remaining,
			At:        at,
			ExpiresAt: lot.ExpiresAt,
			Seq:       member.nextEntrySeq,
		}
		member.entries = append(member.entries, entry)
	}

	lot.Reversed += points
	lot.ReversalStatus = reversalStatus(lot.Reversed, reversible)
	compensationExpiresAt := at.Add(l.cfg.CompensationTTL)
	member.nextLotSeq++
	member.nextEntrySeq++
	compensation := PointLot{
		ID:             l.newID("lot-"),
		MemberID:       memberID,
		Accrued:        points,
		Remaining:      points,
		EffectiveAt:    at,
		ExpiresAt:      compensationExpiresAt,
		Seq:            member.nextLotSeq,
		Status:         LotStatusPending,
		ReversalStatus: ReversalNone,
		SourceLotID:    lotID,
		Compensation:   true,
	}
	compensationEntry := PointEntry{
		ID:           l.newID("entry-"),
		MemberID:     memberID,
		LotID:        compensation.ID,
		Kind:         EntryKindCompensate,
		Points:       points,
		At:           at,
		ExpiresAt:    compensationExpiresAt,
		SourceLotID:  lotID,
		ClosedPeriod: closed,
		Seq:          member.nextEntrySeq,
	}
	member.lots = append(member.lots, compensation)
	member.entries = append(member.entries, compensationEntry)
	return ReverseResult{
		LotID:                 lotID,
		Reversed:              points,
		Restored:              false,
		CompensationLotID:     compensation.ID,
		CompensationExpiresAt: compensationExpiresAt,
		ClosedPeriod:          closed != "",
	}, nil
}

func (l *CrmPointLotLedger) ExpireDue(now time.Time, cursor string, limit int) (ExpireReport, error) {
	if limit <= 0 {
		limit = l.cfg.PageSize
	}
	key, err := decodeExpireCursor(cursor)
	if err != nil {
		return ExpireReport{}, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	refs := l.lockedMemberRefs()
	defer unlockMemberRefs(refs)

	type candidate struct {
		member *memberLedger
		index  int
		key    lotKey
	}
	candidates := make([]candidate, 0)
	for _, ref := range refs {
		member := ref.member
		for index := range member.lots {
			lot := &member.lots[index]
			if !lotIsActive(lot.Status) || lot.Remaining <= 0 || lot.ExpiresAt.After(now) {
				continue
			}
			lotKey := lotKey{
				ExpiresAt: lot.ExpiresAt,
				Seq:       lot.Seq,
				MemberID:  lot.MemberID,
				LotID:     lot.ID,
			}
			if cursor != "" && !lotKey.after(key) {
				continue
			}
			candidates = append(candidates, candidate{member: member, index: index, key: lotKey})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].key.less(candidates[j].key)
	})

	report := ExpireReport{}
	if len(candidates) == 0 {
		l.lastExpireCursor = ""
		return report, nil
	}
	if limit > len(candidates) {
		limit = len(candidates)
	}
	page := candidates[:limit]
	for _, candidate := range page {
		lot := &candidate.member.lots[candidate.index]
		if l.cfg.MaxEntriesPerLot > 0 && candidate.member.entryCount(lot.ID)+1 > l.cfg.MaxEntriesPerLot {
			return ExpireReport{}, ErrLotEntryLimit
		}
	}

	for _, candidate := range page {
		member := candidate.member
		lot := &member.lots[candidate.index]
		removed := lot.Remaining
		lot.Remaining = 0
		lot.Status = LotStatusExpired
		member.nextEntrySeq++
		entry := PointEntry{
			ID:        l.newID("entry-"),
			MemberID:  lot.MemberID,
			LotID:     lot.ID,
			Kind:      EntryKindExpire,
			Points:    -removed,
			At:        now,
			ExpiresAt: lot.ExpiresAt,
			Seq:       member.nextEntrySeq,
		}
		member.entries = append(member.entries, entry)
		report.ExpiredLots++
		report.PointsRemoved += removed
	}

	report.Scanned = len(page)
	report.More = len(candidates) > limit
	if report.More {
		report.NextCursor = encodeExpireCursor(page[len(page)-1].key)
	}
	l.lastExpireCursor = report.NextCursor
	return report, nil
}

func (l *CrmPointLotLedger) Balance(memberID string, at time.Time) int64 {
	member := l.getMember(memberID)
	if member == nil {
		return 0
	}
	member.mu.RLock()
	defer member.mu.RUnlock()
	var balance int64
	for index := range member.lots {
		lot := &member.lots[index]
		if lotIsActive(lot.Status) && lot.usableAt(at) {
			balance += lot.Remaining
		}
	}
	return balance
}

func (l *CrmPointLotLedger) History(memberID string) []PointEntry {
	member := l.getMember(memberID)
	if member == nil {
		return nil
	}
	member.mu.RLock()
	defer member.mu.RUnlock()
	history := make([]PointEntry, len(member.entries))
	copy(history, member.entries)
	return history
}

func (l *CrmPointLotLedger) Lots(memberID string) []PointLot {
	member := l.getMember(memberID)
	if member == nil {
		return nil
	}
	member.mu.RLock()
	defer member.mu.RUnlock()
	lots := make([]PointLot, len(member.lots))
	copy(lots, member.lots)
	return lots
}

func (l *CrmPointLotLedger) MemberSummary(memberID string, at time.Time) MemberSummary {
	summary := MemberSummary{MemberID: memberID, At: at}
	member := l.getMember(memberID)
	if member == nil {
		return summary
	}
	member.mu.RLock()
	defer member.mu.RUnlock()
	soon := at.Add(30 * 24 * time.Hour)
	for index := range member.lots {
		lot := &member.lots[index]
		if !lotIsActive(lot.Status) || !lot.usableAt(at) || lot.Remaining <= 0 {
			continue
		}
		summary.Balance += lot.Remaining
		summary.ActiveLots++
		if lot.ExpiresAt.After(at) && !lot.ExpiresAt.After(soon) {
			summary.ExpiringSoon++
		}
	}
	return summary
}

type snapshotData struct {
	Version          int              `json:"version"`
	Config           LedgerConfig     `json:"config"`
	NextID           int64            `json:"next_id"`
	LastExpireCursor string           `json:"last_expire_cursor,omitempty"`
	Members          []snapshotMember `json:"members"`
}

type snapshotMember struct {
	MemberID     string       `json:"member_id"`
	NextLotSeq   int64        `json:"next_lot_seq"`
	NextEntrySeq int64        `json:"next_entry_seq"`
	Lots         []PointLot   `json:"lots"`
	Entries      []PointEntry `json:"entries"`
}

func (l *CrmPointLotLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	refs := l.lockedMemberRefs()
	defer unlockMemberRefs(refs)

	data := snapshotData{
		Version:          1,
		Config:           l.cfg,
		NextID:           l.nextID.Load(),
		LastExpireCursor: l.lastExpireCursor,
		Members:          make([]snapshotMember, 0, len(refs)),
	}
	for _, ref := range refs {
		member := ref.member
		lots := make([]PointLot, len(member.lots))
		copy(lots, member.lots)
		entries := make([]PointEntry, len(member.entries))
		copy(entries, member.entries)
		data.Members = append(data.Members, snapshotMember{
			MemberID:     ref.id,
			NextLotSeq:   member.nextLotSeq,
			NextEntrySeq: member.nextEntrySeq,
			Lots:         lots,
			Entries:      entries,
		})
	}
	return json.Marshal(data)
}

func (l *CrmPointLotLedger) Restore(data []byte) error {
	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("restore point lot ledger: %w", err)
	}
	if snapshot.Version != 1 {
		return fmt.Errorf("restore point lot ledger: unsupported version %d", snapshot.Version)
	}

	members := make(map[string]*memberLedger, len(snapshot.Members))
	for _, memberSnapshot := range snapshot.Members {
		if _, exists := members[memberSnapshot.MemberID]; exists {
			return fmt.Errorf("restore point lot ledger: duplicate member %q", memberSnapshot.MemberID)
		}
		member := &memberLedger{
			nextLotSeq:   memberSnapshot.NextLotSeq,
			nextEntrySeq: memberSnapshot.NextEntrySeq,
		}
		member.lots = append(member.lots, memberSnapshot.Lots...)
		member.entries = append(member.entries, memberSnapshot.Entries...)
		members[memberSnapshot.MemberID] = member
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	refs := l.lockedMemberRefs()
	unlockMemberRefs(refs)
	l.cfg = normalizeConfig(snapshot.Config)
	l.members = members
	l.nextID.Store(snapshot.NextID)
	l.lastExpireCursor = snapshot.LastExpireCursor
	return nil
}

type memberRef struct {
	id     string
	member *memberLedger
}

func (l *CrmPointLotLedger) lockedMemberRefs() []memberRef {
	refs := make([]memberRef, 0, len(l.members))
	for id, member := range l.members {
		refs = append(refs, memberRef{id: id, member: member})
	}
	sort.Slice(refs, func(i, j int) bool {
		return refs[i].id < refs[j].id
	})
	for _, ref := range refs {
		ref.member.mu.Lock()
	}
	return refs
}

func unlockMemberRefs(refs []memberRef) {
	for index := len(refs) - 1; index >= 0; index-- {
		refs[index].member.mu.Unlock()
	}
}

func (m *memberLedger) activeLotCount() int {
	count := 0
	for index := range m.lots {
		if lotIsActive(m.lots[index].Status) {
			count++
		}
	}
	return count
}

func (m *memberLedger) lotIndex(lotID string) int {
	for index := range m.lots {
		if m.lots[index].ID == lotID {
			return index
		}
	}
	return -1
}

func (m *memberLedger) entryCount(lotID string) int {
	count := 0
	for index := range m.entries {
		if m.entries[index].LotID == lotID {
			count++
		}
	}
	return count
}

func (m *memberLedger) reversibleAmount(lotID string) int64 {
	var reversible int64
	for index := range m.entries {
		entry := &m.entries[index]
		if entry.LotID == lotID && (entry.Kind == EntryKindDeduct || entry.Kind == EntryKindExpire) && entry.Points < 0 {
			reversible += -entry.Points
		}
	}
	return reversible
}

func (m *memberLedger) usableLotIndices(at time.Time) []int {
	indices := make([]int, 0, len(m.lots))
	for index := range m.lots {
		lot := &m.lots[index]
		if lotIsActive(lot.Status) && lot.usableAt(at) && lot.Remaining > 0 {
			indices = append(indices, index)
		}
	}
	sort.Slice(indices, func(i, j int) bool {
		left := &m.lots[indices[i]]
		right := &m.lots[indices[j]]
		if !left.ExpiresAt.Equal(right.ExpiresAt) {
			return left.ExpiresAt.Before(right.ExpiresAt)
		}
		if left.Seq != right.Seq {
			return left.Seq < right.Seq
		}
		return left.ID < right.ID
	})
	return indices
}

func lotIsActive(status string) bool {
	return status == LotStatusPending || status == LotStatusAvailable || status == LotStatusPartial
}

func (lot PointLot) usableAt(at time.Time) bool {
	return !at.Before(lot.EffectiveAt) && at.Before(lot.ExpiresAt)
}

func reversalStatus(reversed, reversible int64) string {
	switch {
	case reversed <= 0:
		return ReversalNone
	case reversed >= reversible:
		return ReversalComplete
	default:
		return ReversalPartial
	}
}

func restoredLotStatus(lot PointLot) string {
	if lot.Remaining <= 0 {
		return LotStatusExhausted
	}
	if lot.Remaining >= lot.Accrued {
		return LotStatusAvailable
	}
	return LotStatusPartial
}

func (l *CrmPointLotLedger) closedPeriod(at time.Time) string {
	if l.cfg.ClosedBefore.IsZero() || !at.Before(l.cfg.ClosedBefore) {
		return ""
	}
	return "closed-before:" + l.cfg.ClosedBefore.UTC().Format(time.RFC3339Nano)
}

type lotKey struct {
	ExpiresAt time.Time `json:"expires_at"`
	Seq       int64     `json:"seq"`
	MemberID  string    `json:"member_id"`
	LotID     string    `json:"lot_id"`
}

func (key lotKey) less(other lotKey) bool {
	if !key.ExpiresAt.Equal(other.ExpiresAt) {
		return key.ExpiresAt.Before(other.ExpiresAt)
	}
	if key.Seq != other.Seq {
		return key.Seq < other.Seq
	}
	if key.MemberID != other.MemberID {
		return key.MemberID < other.MemberID
	}
	return key.LotID < other.LotID
}

func (key lotKey) after(other lotKey) bool {
	return other.less(key)
}

type expireCursorData struct {
	Version int    `json:"version"`
	Key     lotKey `json:"key"`
}

func encodeExpireCursor(key lotKey) string {
	data, _ := json.Marshal(expireCursorData{Version: 1, Key: key})
	return base64.RawURLEncoding.EncodeToString(data)
}

func decodeExpireCursor(cursor string) (lotKey, error) {
	if cursor == "" {
		return lotKey{}, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return lotKey{}, fmt.Errorf("decode expiry cursor: %w", err)
	}
	var data expireCursorData
	if err := json.Unmarshal(raw, &data); err != nil {
		return lotKey{}, fmt.Errorf("decode expiry cursor: %w", err)
	}
	if data.Version != 1 {
		return lotKey{}, fmt.Errorf("decode expiry cursor: unsupported version %d", data.Version)
	}
	return data.Key, nil
}
