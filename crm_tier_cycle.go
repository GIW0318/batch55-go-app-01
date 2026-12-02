package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidCycle    = errors.New("invalid cycle")
	ErrCycleExists     = errors.New("cycle already exists")
	ErrCycleNotFound   = errors.New("cycle not found")
	ErrCycleState      = errors.New("cycle state conflict")
	ErrCycleLimit      = errors.New("cycle limit reached")
	ErrInvalidMember   = errors.New("invalid member")
	ErrMemberNotFound  = errors.New("member not found")
	ErrMemberInactive  = errors.New("member inactive")
	ErrInvalidPoints   = errors.New("invalid points")
	ErrInvalidSource   = errors.New("invalid source")
	ErrAccrualNotFound = errors.New("accrual not found")
	ErrRefundExceeds   = errors.New("refund exceeds accrued points")
	ErrBadSnapshot     = errors.New("malformed tier cycle snapshot")
)

// Member tiers, from lowest to highest.
const (
	TierBasic    = "basic"
	TierSilver   = "silver"
	TierGold     = "gold"
	TierPlatinum = "platinum"
)

// Evaluation cycle states.
const (
	CycleOpen      = "open"
	CycleSettling  = "settling"
	CycleClosed    = "closed"
	CyclePublished = "published"
)

// Change order kinds and states.
const (
	ChangeUpgrade   = "upgrade"
	ChangeDowngrade = "downgrade"

	ChangePendingEffective = "pending_effective"
	ChangeEffective        = "effective"
	ChangeGrace            = "grace"
	ChangeRevoked          = "revoked"
)

const tierCycleSnapshotVersion = 1

// TierCycleConfig carries the hard limits and the tier thresholds of the module.
type TierCycleConfig struct {
	Thresholds         map[string]int64
	MaxCycles          int
	MaxMembersPerCycle int
}

// TierCycle is one evaluation period.
type TierCycle struct {
	ID          string
	Start       time.Time
	End         time.Time
	State       string
	MemberCount int
	ClosedAt    time.Time
	PublishedAt time.Time
}

// AccrualResult reports one accepted or deferred point entry.
type AccrualResult struct {
	AccrualID       string
	CycleID         string
	MemberID        string
	Points          int64
	EffectivePoints int64
	Source          string
	Pending         bool
	RecordedAt      time.Time
}

// RefundResult reports one reversal applied to its original accrual cycle.
type RefundResult struct {
	AccrualID string
	CycleID   string
	MemberID  string
	Reversed  int64
	Remaining int64
}

// TierChangeOrder is one upgrade, downgrade or revoked downgrade.
type TierChangeOrder struct {
	ID           string
	MemberID     string
	CycleID      string
	Kind         string
	FromTier     string
	ToTier       string
	State        string
	GraceCycleID string
	CreatedAt    time.Time
	EffectiveAt  time.Time
	Reason       string
}

// CycleSettlement is the frozen result of one close.
type CycleSettlement struct {
	CycleID   string
	State     string
	Changes   []TierChangeOrder
	Deferred  []string
	SettledAt time.Time
}

// MemberTier is the currently published tier of one member.
type MemberTier struct {
	MemberID  string
	Tier      string
	Active    bool
	UpdatedAt time.Time
}

// CycleAccount is one member account inside one cycle.
type CycleAccount struct {
	CycleID   string
	Accrued   int64
	Refunded  int64
	Effective int64
	Deferred  bool
}

// TierExplanation is the replayable account of one member.
type TierExplanation struct {
	MemberID string
	Tier     string
	Active   bool
	Cycles   []CycleAccount
	Changes  []TierChangeOrder
}

// PendingMember is a member deferred to the next cycle with retained points.
type PendingMember struct {
	MemberID string
	Points   int64
}

type accrualRecord struct {
	ID         string
	CycleID    string
	MemberID   string
	Points     int64
	Refunded   int64
	Source     string
	RecordedAt time.Time
	Seq        uint64
}

type accountRecord struct {
	MemberID string
	Accrued  int64
	Refunded int64
	Pending  bool
	Deferred bool
	Seq      uint64
}

type memberRecord struct {
	MemberID  string
	Tier      string
	Active    bool
	UpdatedAt time.Time
}

type changeRecord struct {
	Order TierChangeOrder
	Seq   uint64
}

// CrmTierCycle owns evaluation cycles, point ledgers and tier change orders.
type CrmTierCycle struct {
	cfg TierCycleConfig
	now time.Time
	mu  sync.Mutex

	cycles             map[string]*TierCycle
	accounts           map[string]map[string]*accountRecord
	accruals           map[string]*accrualRecord
	members            map[string]*memberRecord
	changes            map[string]*changeRecord
	changeKeys         map[string]string
	closeSettlements   map[string]CycleSettlement
	publishSettlements map[string]CycleSettlement
	accrualSeq         uint64
	changeSeq          uint64
	accountSeq         uint64
}

// NewCrmTierCycle builds an empty module with the given limits and thresholds.
func NewCrmTierCycle(cfg TierCycleConfig) *CrmTierCycle {
	cfg.Thresholds = cloneThresholds(cfg.Thresholds)
	c := &CrmTierCycle{
		cfg:                cfg,
		now:                time.Now(),
		cycles:             make(map[string]*TierCycle),
		accounts:           make(map[string]map[string]*accountRecord),
		accruals:           make(map[string]*accrualRecord),
		members:            make(map[string]*memberRecord),
		changes:            make(map[string]*changeRecord),
		changeKeys:         make(map[string]string),
		closeSettlements:   make(map[string]CycleSettlement),
		publishSettlements: make(map[string]CycleSettlement),
	}
	return c
}

// Config returns the limits the module was built with.
func (c *CrmTierCycle) Config() TierCycleConfig {
	c.mu.Lock()
	defer c.mu.Unlock()

	cfg := c.cfg
	cfg.Thresholds = cloneThresholds(c.cfg.Thresholds)
	return cfg
}

// SetNow moves the module clock used for timestamps.
func (c *CrmTierCycle) SetNow(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

// OpenCycle registers one evaluation cycle in the open state.
func (c *CrmTierCycle) OpenCycle(cycleID string, start, end time.Time) (TierCycle, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	cycleID = strings.TrimSpace(cycleID)
	if cycleID == "" || !start.Before(end) {
		return TierCycle{}, ErrInvalidCycle
	}
	if _, ok := c.cycles[cycleID]; ok {
		return TierCycle{}, ErrCycleExists
	}
	if c.cfg.MaxCycles > 0 && len(c.cycles) >= c.cfg.MaxCycles {
		return TierCycle{}, ErrCycleLimit
	}

	cycle := &TierCycle{
		ID:    cycleID,
		Start: start,
		End:   end,
		State: CycleOpen,
	}
	c.cycles[cycleID] = cycle
	c.accounts[cycleID] = make(map[string]*accountRecord)
	c.linkGraceOrdersLocked()

	return *cycle, nil
}

// Accrue records points against the original cycle of the member.
func (c *CrmTierCycle) Accrue(cycleID, memberID string, points int64, source string) (AccrualResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	cycleID = strings.TrimSpace(cycleID)
	memberID = strings.TrimSpace(memberID)
	source = strings.TrimSpace(source)

	cycle, ok := c.cycles[cycleID]
	if !ok {
		return AccrualResult{}, ErrCycleNotFound
	}
	if cycle.State != CycleOpen {
		return AccrualResult{}, ErrCycleState
	}
	if memberID == "" {
		return AccrualResult{}, ErrInvalidMember
	}
	if points <= 0 {
		return AccrualResult{}, ErrInvalidPoints
	}
	if source == "" {
		return AccrualResult{}, ErrInvalidSource
	}

	member, ok := c.members[memberID]
	if ok && !member.Active {
		return AccrualResult{}, ErrMemberInactive
	}
	if !ok {
		member = &memberRecord{
			MemberID:  memberID,
			Tier:      TierBasic,
			Active:    true,
			UpdatedAt: c.nowLocked(),
		}
		c.members[memberID] = member
	}

	acct := c.accounts[cycleID][memberID]
	if acct == nil {
		c.accountSeq++
		pending := c.cfg.MaxMembersPerCycle > 0 && cycle.MemberCount >= c.cfg.MaxMembersPerCycle
		acct = &accountRecord{
			MemberID: memberID,
			Pending:  pending,
			Seq:      c.accountSeq,
		}
		c.accounts[cycleID][memberID] = acct
		if !pending {
			cycle.MemberCount++
		}
	}

	c.accrualSeq++
	accrualID := fmt.Sprintf("acc-%08d", c.accrualSeq)
	rec := &accrualRecord{
		ID:         accrualID,
		CycleID:    cycleID,
		MemberID:   memberID,
		Points:     points,
		Source:     source,
		RecordedAt: c.nowLocked(),
		Seq:        c.accrualSeq,
	}
	c.accruals[accrualID] = rec
	acct.Accrued += points

	return AccrualResult{
		AccrualID:       accrualID,
		CycleID:         cycleID,
		MemberID:        memberID,
		Points:          points,
		EffectivePoints: accountEffective(acct),
		Source:          source,
		Pending:         acct.Pending,
		RecordedAt:      rec.RecordedAt,
	}, nil
}

// Refund reverses part of an accrual inside the accrual's original cycle.
func (c *CrmTierCycle) Refund(accrualID string, points int64, reason string) (RefundResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	accrualID = strings.TrimSpace(accrualID)
	rec, ok := c.accruals[accrualID]
	if !ok {
		return RefundResult{}, ErrAccrualNotFound
	}
	if points <= 0 {
		return RefundResult{}, ErrInvalidPoints
	}

	cycle, ok := c.cycles[rec.CycleID]
	if !ok {
		return RefundResult{}, ErrCycleNotFound
	}
	if cycle.State != CycleOpen {
		return RefundResult{}, ErrCycleState
	}

	remaining := rec.Points - rec.Refunded
	if points > remaining {
		return RefundResult{}, ErrRefundExceeds
	}
	acct := c.accounts[rec.CycleID][rec.MemberID]
	if acct == nil {
		return RefundResult{}, ErrAccrualNotFound
	}

	rec.Refunded += points
	acct.Refunded += points
	return RefundResult{
		AccrualID: rec.ID,
		CycleID:   rec.CycleID,
		MemberID:  rec.MemberID,
		Reversed:  points,
		Remaining: rec.Points - rec.Refunded,
	}, nil
}

// CloseCycle freezes one cycle and returns its first settlement.
func (c *CrmTierCycle) CloseCycle(cycleID string) (CycleSettlement, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	cycleID = strings.TrimSpace(cycleID)
	cycle, ok := c.cycles[cycleID]
	if !ok {
		return CycleSettlement{}, ErrCycleNotFound
	}
	if settlement, ok := c.closeSettlements[cycleID]; ok {
		return cloneSettlement(settlement), nil
	}
	if cycle.State != CycleOpen {
		return CycleSettlement{}, ErrCycleState
	}

	c.linkGraceOrdersLocked()
	settledAt := c.nowLocked()
	cycle.State = CycleSettling

	accounts := c.accountsLocked(cycle.ID)
	seenMembers := make(map[string]bool, len(accounts))
	deferred := make([]string, 0)
	settlementChanges := make([]TierChangeOrder, 0)

	for _, acct := range accounts {
		seenMembers[acct.MemberID] = true
		if acct.Pending {
			acct.Deferred = true
			deferred = append(deferred, acct.MemberID)
			continue
		}
		c.settleMemberLocked(cycle, acct.MemberID, accountEffective(acct), settledAt, &settlementChanges)
	}

	// A grace cycle must be rechecked even when the member has no entries in it.
	for _, rec := range c.changesLocked() {
		order := rec.Order
		if order.Kind != ChangeDowngrade || order.State != ChangeGrace || order.GraceCycleID != cycle.ID {
			continue
		}
		if seenMembers[order.MemberID] {
			continue
		}
		c.settleGraceLocked(cycle, order.MemberID, 0, settledAt, &settlementChanges)
	}

	sort.Strings(deferred)
	sortSettlementChanges(settlementChanges, c)

	settlement := CycleSettlement{
		CycleID:   cycle.ID,
		State:     CycleClosed,
		Changes:   settlementChanges,
		Deferred:  deferred,
		SettledAt: settledAt,
	}
	cycle.State = CycleClosed
	cycle.ClosedAt = settledAt
	c.closeSettlements[cycle.ID] = cloneSettlement(settlement)

	return cloneSettlement(settlement), nil
}

// Publish makes the settlement's upgrades and due downgrades effective.
func (c *CrmTierCycle) Publish(cycleID string) (CycleSettlement, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	cycleID = strings.TrimSpace(cycleID)
	cycle, ok := c.cycles[cycleID]
	if !ok {
		return CycleSettlement{}, ErrCycleNotFound
	}
	if cycle.State == CyclePublished {
		if settlement, ok := c.publishSettlements[cycleID]; ok {
			return cloneSettlement(settlement), nil
		}
		return CycleSettlement{}, ErrCycleState
	}
	if cycle.State != CycleClosed {
		return CycleSettlement{}, ErrCycleState
	}

	closed, ok := c.closeSettlements[cycleID]
	if !ok {
		return CycleSettlement{}, ErrCycleState
	}

	publishedAt := c.nowLocked()
	publishedChanges := make([]TierChangeOrder, 0, len(closed.Changes))
	for _, snapshot := range closed.Changes {
		rec := c.changes[snapshot.ID]
		if rec == nil {
			publishedChanges = append(publishedChanges, copyChangeOrder(snapshot))
			continue
		}

		order := rec.Order
		if order.State == ChangePendingEffective && c.changeDueInCycleLocked(order, cycle.ID) {
			if member := c.members[order.MemberID]; member != nil {
				member.Tier = order.ToTier
				member.UpdatedAt = publishedAt
			}
			order.State = ChangeEffective
			order.EffectiveAt = publishedAt
			rec.Order = order
		}
		publishedChanges = append(publishedChanges, copyChangeOrder(order))
	}
	sortSettlementChanges(publishedChanges, c)

	settlement := CycleSettlement{
		CycleID:   cycle.ID,
		State:     CyclePublished,
		Changes:   publishedChanges,
		Deferred:  append([]string(nil), closed.Deferred...),
		SettledAt: closed.SettledAt,
	}
	cycle.State = CyclePublished
	cycle.PublishedAt = publishedAt
	c.publishSettlements[cycle.ID] = cloneSettlement(settlement)

	return cloneSettlement(settlement), nil
}

// GetTier returns the currently published tier of one member.
func (c *CrmTierCycle) GetTier(memberID string) (MemberTier, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	memberID = strings.TrimSpace(memberID)
	member, ok := c.members[memberID]
	if !ok {
		return MemberTier{}, false
	}
	return MemberTier{
		MemberID:  member.MemberID,
		Tier:      member.Tier,
		Active:    member.Active,
		UpdatedAt: member.UpdatedAt,
	}, true
}

// ListChanges returns one member's change orders in creation order.
func (c *CrmTierCycle) ListChanges(memberID string) []TierChangeOrder {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	memberID = strings.TrimSpace(memberID)
	changes := make([]TierChangeOrder, 0)
	for _, rec := range c.changesLocked() {
		if rec.Order.MemberID == memberID {
			changes = append(changes, copyChangeOrder(rec.Order))
		}
	}
	return changes
}

// Explain returns the cycle accounts and change orders of one member.
func (c *CrmTierCycle) Explain(memberID string) TierExplanation {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	memberID = strings.TrimSpace(memberID)
	explanation := TierExplanation{MemberID: memberID}
	member := c.members[memberID]
	if member != nil {
		explanation.Tier = member.Tier
		explanation.Active = member.Active
	}

	relevantCycles := make(map[string]bool)
	for cycleID, acct := range c.accounts {
		if _, ok := acct[memberID]; ok {
			relevantCycles[cycleID] = true
		}
	}
	for _, rec := range c.changesLocked() {
		if rec.Order.MemberID != memberID {
			continue
		}
		relevantCycles[rec.Order.CycleID] = true
		if rec.Order.GraceCycleID != "" {
			relevantCycles[rec.Order.GraceCycleID] = true
		}
	}

	for _, cycle := range c.cyclesLocked() {
		if !relevantCycles[cycle.ID] {
			continue
		}
		acct := c.accounts[cycle.ID][memberID]
		account := CycleAccount{CycleID: cycle.ID}
		if acct != nil {
			account.Accrued = acct.Accrued
			account.Refunded = acct.Refunded
			account.Effective = accountEffective(acct)
			account.Deferred = acct.Deferred
		}
		explanation.Cycles = append(explanation.Cycles, account)
	}
	explanation.Changes = c.listChangesLocked(memberID)
	return explanation
}

// PendingMembers lists the members deferred by the cycle member limit.
func (c *CrmTierCycle) PendingMembers(cycleID string) []PendingMember {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	cycleID = strings.TrimSpace(cycleID)
	accts, ok := c.accounts[cycleID]
	if !ok {
		return nil
	}
	pending := make([]PendingMember, 0)
	for _, acct := range accts {
		if acct.Pending {
			pending = append(pending, PendingMember{
				MemberID: acct.MemberID,
				Points:   accountEffective(acct),
			})
		}
	}
	sort.Slice(pending, func(left, right int) bool { return pending[left].MemberID < pending[right].MemberID })
	return pending
}

// DeactivateMember stops a member from accruing new points.
func (c *CrmTierCycle) DeactivateMember(memberID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	memberID = strings.TrimSpace(memberID)
	if memberID == "" {
		return ErrInvalidMember
	}
	member, ok := c.members[memberID]
	if !ok {
		return ErrMemberNotFound
	}
	if member.Active {
		member.Active = false
		member.UpdatedAt = c.nowLocked()
	}
	return nil
}

// ReactivateMember restores a deactivated member without resetting grace state.
func (c *CrmTierCycle) ReactivateMember(memberID, cycleID string) (MemberTier, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	memberID = strings.TrimSpace(memberID)
	cycleID = strings.TrimSpace(cycleID)
	if memberID == "" {
		return MemberTier{}, ErrInvalidMember
	}
	member, ok := c.members[memberID]
	if !ok {
		return MemberTier{}, ErrMemberNotFound
	}
	if _, ok := c.cycles[cycleID]; !ok {
		return MemberTier{}, ErrCycleNotFound
	}

	if !member.Active {
		member.Active = true
		member.UpdatedAt = c.nowLocked()
	}
	return MemberTier{
		MemberID:  member.MemberID,
		Tier:      member.Tier,
		Active:    member.Active,
		UpdatedAt: member.UpdatedAt,
	}, nil
}

type accountSnapshot struct {
	CycleID  string `json:"cycle_id"`
	MemberID string `json:"member_id"`
	Accrued  int64  `json:"accrued"`
	Refunded int64  `json:"refunded"`
	Pending  bool   `json:"pending"`
	Deferred bool   `json:"deferred"`
	Seq      uint64 `json:"seq"`
}

type accrualSnapshot struct {
	ID         string    `json:"id"`
	CycleID    string    `json:"cycle_id"`
	MemberID   string    `json:"member_id"`
	Points     int64     `json:"points"`
	Refunded   int64     `json:"refunded"`
	Source     string    `json:"source"`
	RecordedAt time.Time `json:"recorded_at"`
	Seq        uint64    `json:"seq"`
}

type memberSnapshot struct {
	MemberID  string    `json:"member_id"`
	Tier      string    `json:"tier"`
	Active    bool      `json:"active"`
	UpdatedAt time.Time `json:"updated_at"`
}

type changeSnapshot struct {
	Order TierChangeOrder `json:"order"`
	Seq   uint64          `json:"seq"`
}

type tierCycleSnapshot struct {
	Version int `json:"version"`

	Cycles             []TierCycle       `json:"cycles"`
	Accounts           []accountSnapshot `json:"accounts"`
	Accruals           []accrualSnapshot `json:"accruals"`
	Members            []memberSnapshot  `json:"members"`
	Changes            []changeSnapshot  `json:"changes"`
	CloseSettlements   []CycleSettlement `json:"close_settlements"`
	PublishSettlements []CycleSettlement `json:"publish_settlements"`
	AccrualSeq         uint64            `json:"accrual_seq"`
	ChangeSeq          uint64            `json:"change_seq"`
	AccountSeq         uint64            `json:"account_seq"`
}

// Snapshot exports cycles, ledgers, member tiers and change orders.
func (c *CrmTierCycle) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	snapshot := tierCycleSnapshot{
		Version:            tierCycleSnapshotVersion,
		Cycles:             make([]TierCycle, 0, len(c.cycles)),
		Accounts:           make([]accountSnapshot, 0),
		Accruals:           make([]accrualSnapshot, 0, len(c.accruals)),
		Members:            make([]memberSnapshot, 0, len(c.members)),
		Changes:            make([]changeSnapshot, 0, len(c.changes)),
		CloseSettlements:   make([]CycleSettlement, 0, len(c.closeSettlements)),
		PublishSettlements: make([]CycleSettlement, 0, len(c.publishSettlements)),
		AccrualSeq:         c.accrualSeq,
		ChangeSeq:          c.changeSeq,
		AccountSeq:         c.accountSeq,
	}

	for _, cycle := range c.cyclesLocked() {
		snapshot.Cycles = append(snapshot.Cycles, *cycle)
	}
	for _, acct := range c.accountsLockedAll() {
		snapshot.Accounts = append(snapshot.Accounts, accountSnapshot{
			CycleID:  acct.cycleID,
			MemberID: acct.acct.MemberID,
			Accrued:  acct.acct.Accrued,
			Refunded: acct.acct.Refunded,
			Pending:  acct.acct.Pending,
			Deferred: acct.acct.Deferred,
			Seq:      acct.acct.Seq,
		})
	}

	accruals := make([]*accrualRecord, 0, len(c.accruals))
	for _, rec := range c.accruals {
		accruals = append(accruals, rec)
	}
	sort.Slice(accruals, func(left, right int) bool { return accruals[left].Seq < accruals[right].Seq })
	for _, rec := range accruals {
		snapshot.Accruals = append(snapshot.Accruals, accrualSnapshot{
			ID:         rec.ID,
			CycleID:    rec.CycleID,
			MemberID:   rec.MemberID,
			Points:     rec.Points,
			Refunded:   rec.Refunded,
			Source:     rec.Source,
			RecordedAt: rec.RecordedAt,
			Seq:        rec.Seq,
		})
	}

	members := make([]*memberRecord, 0, len(c.members))
	for _, member := range c.members {
		members = append(members, member)
	}
	sort.Slice(members, func(left, right int) bool { return members[left].MemberID < members[right].MemberID })
	for _, member := range members {
		snapshot.Members = append(snapshot.Members, memberSnapshot{
			MemberID:  member.MemberID,
			Tier:      member.Tier,
			Active:    member.Active,
			UpdatedAt: member.UpdatedAt,
		})
	}

	for _, rec := range c.changesLocked() {
		snapshot.Changes = append(snapshot.Changes, changeSnapshot{
			Order: copyChangeOrder(rec.Order),
			Seq:   rec.Seq,
		})
	}

	closeIDs := make([]string, 0, len(c.closeSettlements))
	for id := range c.closeSettlements {
		closeIDs = append(closeIDs, id)
	}
	sort.Strings(closeIDs)
	for _, id := range closeIDs {
		snapshot.CloseSettlements = append(snapshot.CloseSettlements, cloneSettlement(c.closeSettlements[id]))
	}

	publishIDs := make([]string, 0, len(c.publishSettlements))
	for id := range c.publishSettlements {
		publishIDs = append(publishIDs, id)
	}
	sort.Strings(publishIDs)
	for _, id := range publishIDs {
		snapshot.PublishSettlements = append(snapshot.PublishSettlements, cloneSettlement(c.publishSettlements[id]))
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore loads a snapshot atomically.
func (c *CrmTierCycle) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot tierCycleSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != tierCycleSnapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(snapshot); err != nil {
		return ErrBadSnapshot
	}

	cycles := make(map[string]*TierCycle, len(snapshot.Cycles))
	accounts := make(map[string]map[string]*accountRecord, len(snapshot.Cycles))
	for idx := range snapshot.Cycles {
		cycle := snapshot.Cycles[idx]
		cycles[cycle.ID] = &cycle
		accounts[cycle.ID] = make(map[string]*accountRecord)
	}
	for _, acct := range snapshot.Accounts {
		accounts[acct.CycleID][acct.MemberID] = &accountRecord{
			MemberID: acct.MemberID,
			Accrued:  acct.Accrued,
			Refunded: acct.Refunded,
			Pending:  acct.Pending,
			Deferred: acct.Deferred,
			Seq:      acct.Seq,
		}
	}
	accruals := make(map[string]*accrualRecord, len(snapshot.Accruals))
	for _, accrual := range snapshot.Accruals {
		accruals[accrual.ID] = &accrualRecord{
			ID:         accrual.ID,
			CycleID:    accrual.CycleID,
			MemberID:   accrual.MemberID,
			Points:     accrual.Points,
			Refunded:   accrual.Refunded,
			Source:     accrual.Source,
			RecordedAt: accrual.RecordedAt,
			Seq:        accrual.Seq,
		}
	}
	members := make(map[string]*memberRecord, len(snapshot.Members))
	for _, member := range snapshot.Members {
		members[member.MemberID] = &memberRecord{
			MemberID:  member.MemberID,
			Tier:      member.Tier,
			Active:    member.Active,
			UpdatedAt: member.UpdatedAt,
		}
	}
	changes := make(map[string]*changeRecord, len(snapshot.Changes))
	changeKeys := make(map[string]string, len(snapshot.Changes))
	for _, change := range snapshot.Changes {
		order := copyChangeOrder(change.Order)
		changes[order.ID] = &changeRecord{Order: order, Seq: change.Seq}
		changeKeys[changeKey(order.MemberID, order.CycleID)] = order.ID
	}
	closeSettlements := make(map[string]CycleSettlement, len(snapshot.CloseSettlements))
	for _, settlement := range snapshot.CloseSettlements {
		closeSettlements[settlement.CycleID] = cloneSettlement(settlement)
	}
	publishSettlements := make(map[string]CycleSettlement, len(snapshot.PublishSettlements))
	for _, settlement := range snapshot.PublishSettlements {
		publishSettlements[settlement.CycleID] = cloneSettlement(settlement)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()
	c.cycles = cycles
	c.accounts = accounts
	c.accruals = accruals
	c.members = members
	c.changes = changes
	c.changeKeys = changeKeys
	c.closeSettlements = closeSettlements
	c.publishSettlements = publishSettlements
	c.accrualSeq = snapshot.AccrualSeq
	c.changeSeq = snapshot.ChangeSeq
	c.accountSeq = snapshot.AccountSeq
	return nil
}

func (c *CrmTierCycle) initLocked() {
	if c.cycles == nil {
		c.cycles = make(map[string]*TierCycle)
	}
	if c.accounts == nil {
		c.accounts = make(map[string]map[string]*accountRecord)
	}
	if c.accruals == nil {
		c.accruals = make(map[string]*accrualRecord)
	}
	if c.members == nil {
		c.members = make(map[string]*memberRecord)
	}
	if c.changes == nil {
		c.changes = make(map[string]*changeRecord)
	}
	if c.changeKeys == nil {
		c.changeKeys = make(map[string]string)
	}
	if c.closeSettlements == nil {
		c.closeSettlements = make(map[string]CycleSettlement)
	}
	if c.publishSettlements == nil {
		c.publishSettlements = make(map[string]CycleSettlement)
	}
}

func (c *CrmTierCycle) nowLocked() time.Time {
	if c.now.IsZero() {
		return time.Now()
	}
	return c.now
}

func (c *CrmTierCycle) settleMemberLocked(cycle *TierCycle, memberID string, effective int64, at time.Time, changes *[]TierChangeOrder) {
	if grace := c.graceOrderLocked(memberID, cycle.ID); grace != nil {
		c.settleGraceLocked(cycle, memberID, effective, at, changes)
		return
	}

	member := c.members[memberID]
	if member == nil {
		return
	}
	achieved := c.qualifyingTierLocked(effective)
	currentRank, currentOK := tierRank(member.Tier)
	achievedRank, achievedOK := tierRank(achieved)
	if !currentOK || !achievedOK || achievedRank == currentRank {
		return
	}

	if achievedRank > currentRank {
		order := c.createChangeLocked(memberID, cycle.ID, ChangeUpgrade, member.Tier, achieved, ChangePendingEffective, "", at, "cycle points reached an upgrade threshold")
		if order != nil {
			*changes = append(*changes, copyChangeOrder(order.Order))
		}
		return
	}
	if c.hasOpenDowngradeLocked(memberID) {
		return
	}

	graceCycleID := c.nextCycleIDLocked(cycle)
	order := c.createChangeLocked(memberID, cycle.ID, ChangeDowngrade, member.Tier, achieved, ChangeGrace, graceCycleID, at, "cycle points below the current tier threshold")
	if order != nil {
		*changes = append(*changes, copyChangeOrder(order.Order))
	}
}

func (c *CrmTierCycle) hasOpenDowngradeLocked(memberID string) bool {
	for _, rec := range c.changesLocked() {
		if rec.Order.MemberID != memberID || rec.Order.Kind != ChangeDowngrade {
			continue
		}
		if rec.Order.State == ChangeGrace || rec.Order.State == ChangePendingEffective {
			return true
		}
	}
	return false
}

func (c *CrmTierCycle) settleGraceLocked(cycle *TierCycle, memberID string, effective int64, at time.Time, changes *[]TierChangeOrder) {
	rec := c.graceOrderLocked(memberID, cycle.ID)
	if rec == nil {
		return
	}
	member := c.members[memberID]
	if member == nil {
		return
	}

	threshold := c.thresholdLocked(member.Tier)
	order := rec.Order
	if effective >= threshold {
		order.State = ChangeRevoked
		order.EffectiveAt = at
		order.Reason = "grace requirement met; downgrade revoked"
		rec.Order = order
		return
	}

	order.State = ChangePendingEffective
	order.Reason = "grace expired; downgrade due at publish"
	rec.Order = order
	*changes = append(*changes, copyChangeOrder(order))
}

func (c *CrmTierCycle) graceOrderLocked(memberID, graceCycleID string) *changeRecord {
	for _, rec := range c.changesLocked() {
		if rec.Order.MemberID == memberID &&
			rec.Order.Kind == ChangeDowngrade &&
			rec.Order.State == ChangeGrace &&
			rec.Order.GraceCycleID == graceCycleID {
			return rec
		}
	}
	return nil
}

func (c *CrmTierCycle) createChangeLocked(memberID, cycleID, kind, fromTier, toTier, state, graceCycleID string, at time.Time, reason string) *changeRecord {
	key := changeKey(memberID, cycleID)
	if id, ok := c.changeKeys[key]; ok {
		if rec := c.changes[id]; rec != nil {
			return rec
		}
	}

	c.changeSeq++
	order := TierChangeOrder{
		ID:           fmt.Sprintf("chg-%08d", c.changeSeq),
		MemberID:     memberID,
		CycleID:      cycleID,
		Kind:         kind,
		FromTier:     fromTier,
		ToTier:       toTier,
		State:        state,
		GraceCycleID: graceCycleID,
		CreatedAt:    at,
		Reason:       reason,
	}
	rec := &changeRecord{Order: order, Seq: c.changeSeq}
	c.changes[order.ID] = rec
	c.changeKeys[key] = order.ID
	c.linkGraceOrdersLocked()
	return rec
}

func (c *CrmTierCycle) changeDueInCycleLocked(order TierChangeOrder, cycleID string) bool {
	if order.Kind == ChangeUpgrade {
		return order.CycleID == cycleID
	}
	if order.Kind == ChangeDowngrade {
		return order.GraceCycleID == cycleID
	}
	return false
}

func (c *CrmTierCycle) linkGraceOrdersLocked() {
	for _, rec := range c.changes {
		order := rec.Order
		if order.Kind != ChangeDowngrade || order.State != ChangeGrace {
			continue
		}
		origin := c.cycles[order.CycleID]
		if origin == nil {
			continue
		}
		nextID := c.nextCycleIDLocked(origin)
		if nextID != "" && nextID != order.GraceCycleID {
			order.GraceCycleID = nextID
			rec.Order = order
		}
	}
}

func (c *CrmTierCycle) nextCycleIDLocked(origin *TierCycle) string {
	var next *TierCycle
	for _, cycle := range c.cycles {
		if cycle.ID == origin.ID || !cycle.Start.After(origin.End) {
			continue
		}
		if next == nil || cycle.Start.Before(next.Start) ||
			(cycle.Start.Equal(next.Start) && cycle.ID < next.ID) {
			next = cycle
		}
	}
	if next == nil {
		return ""
	}
	return next.ID
}

func (c *CrmTierCycle) qualifyingTierLocked(points int64) string {
	tier := TierBasic
	rank, _ := tierRank(tier)
	for _, candidate := range []string{TierSilver, TierGold, TierPlatinum} {
		threshold, ok := c.cfg.Thresholds[candidate]
		if !ok || points < threshold {
			continue
		}
		candidateRank, ok := tierRank(candidate)
		if ok && candidateRank > rank {
			tier = candidate
			rank = candidateRank
		}
	}
	return tier
}

func (c *CrmTierCycle) thresholdLocked(tier string) int64 {
	if tier == TierBasic {
		return 0
	}
	return c.cfg.Thresholds[tier]
}

func (c *CrmTierCycle) changesLocked() []*changeRecord {
	changes := make([]*changeRecord, 0, len(c.changes))
	for _, rec := range c.changes {
		changes = append(changes, rec)
	}
	sort.Slice(changes, func(left, right int) bool { return changes[left].Seq < changes[right].Seq })
	return changes
}

func (c *CrmTierCycle) listChangesLocked(memberID string) []TierChangeOrder {
	changes := make([]TierChangeOrder, 0)
	for _, rec := range c.changesLocked() {
		if rec.Order.MemberID == memberID {
			changes = append(changes, copyChangeOrder(rec.Order))
		}
	}
	return changes
}

func (c *CrmTierCycle) cyclesLocked() []*TierCycle {
	cycles := make([]*TierCycle, 0, len(c.cycles))
	for _, cycle := range c.cycles {
		cycles = append(cycles, cycle)
	}
	sort.Slice(cycles, func(left, right int) bool {
		if cycles[left].Start.Equal(cycles[right].Start) {
			if cycles[left].End.Equal(cycles[right].End) {
				return cycles[left].ID < cycles[right].ID
			}
			return cycles[left].End.Before(cycles[right].End)
		}
		return cycles[left].Start.Before(cycles[right].Start)
	})
	return cycles
}

func (c *CrmTierCycle) accountsLocked(cycleID string) []*accountRecord {
	accounts := make([]*accountRecord, 0, len(c.accounts[cycleID]))
	for _, acct := range c.accounts[cycleID] {
		accounts = append(accounts, acct)
	}
	sort.Slice(accounts, func(left, right int) bool { return accounts[left].MemberID < accounts[right].MemberID })
	return accounts
}

type accountWithCycle struct {
	cycleID string
	acct    *accountRecord
}

func (c *CrmTierCycle) accountsLockedAll() []accountWithCycle {
	all := make([]accountWithCycle, 0)
	for _, cycle := range c.cyclesLocked() {
		for _, acct := range c.accountsLocked(cycle.ID) {
			all = append(all, accountWithCycle{cycleID: cycle.ID, acct: acct})
		}
	}
	return all
}

func sortSettlementChanges(changes []TierChangeOrder, c *CrmTierCycle) {
	sort.SliceStable(changes, func(leftIndex, rightIndex int) bool {
		leftOrder, rightOrder := c.changes[changes[leftIndex].ID], c.changes[changes[rightIndex].ID]
		if leftOrder != nil && rightOrder != nil {
			return leftOrder.Seq < rightOrder.Seq
		}
		if changes[leftIndex].CreatedAt.Equal(changes[rightIndex].CreatedAt) {
			return changes[leftIndex].ID < changes[rightIndex].ID
		}
		return changes[leftIndex].CreatedAt.Before(changes[rightIndex].CreatedAt)
	})
}

func accountEffective(acct *accountRecord) int64 {
	return acct.Accrued - acct.Refunded
}

func tierRank(tier string) (int, bool) {
	switch tier {
	case TierBasic:
		return 0, true
	case TierSilver:
		return 1, true
	case TierGold:
		return 2, true
	case TierPlatinum:
		return 3, true
	default:
		return 0, false
	}
}

func cloneThresholds(thresholds map[string]int64) map[string]int64 {
	if thresholds == nil {
		return nil
	}
	clone := make(map[string]int64, len(thresholds))
	for tier, threshold := range thresholds {
		clone[tier] = threshold
	}
	return clone
}

func copyChangeOrder(order TierChangeOrder) TierChangeOrder {
	return order
}

func cloneSettlement(settlement CycleSettlement) CycleSettlement {
	clone := settlement
	clone.Changes = append([]TierChangeOrder(nil), settlement.Changes...)
	clone.Deferred = append([]string(nil), settlement.Deferred...)
	return clone
}

func changeKey(memberID, cycleID string) string {
	return memberID + "\x00" + cycleID
}

func validateSnapshot(snapshot tierCycleSnapshot) error {
	if snapshot.Version != tierCycleSnapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Cycles == nil || snapshot.Accounts == nil || snapshot.Accruals == nil ||
		snapshot.Members == nil || snapshot.Changes == nil ||
		snapshot.CloseSettlements == nil || snapshot.PublishSettlements == nil {
		return ErrBadSnapshot
	}

	cycles := make(map[string]TierCycle, len(snapshot.Cycles))
	for _, cycle := range snapshot.Cycles {
		if strings.TrimSpace(cycle.ID) != cycle.ID || cycle.ID == "" || !cycle.Start.Before(cycle.End) {
			return ErrBadSnapshot
		}
		if _, ok := cycles[cycle.ID]; ok {
			return ErrBadSnapshot
		}
		switch cycle.State {
		case CycleOpen, CycleSettling, CycleClosed, CyclePublished:
		default:
			return ErrBadSnapshot
		}
		cycles[cycle.ID] = cycle
	}

	members := make(map[string]memberSnapshot, len(snapshot.Members))
	for _, member := range snapshot.Members {
		if strings.TrimSpace(member.MemberID) != member.MemberID || member.MemberID == "" {
			return ErrBadSnapshot
		}
		if _, ok := tierRank(member.Tier); !ok {
			return ErrBadSnapshot
		}
		if _, ok := members[member.MemberID]; ok {
			return ErrBadSnapshot
		}
		members[member.MemberID] = member
	}

	accounts := make(map[string]map[string]*accountRecord, len(cycles))
	for id := range cycles {
		accounts[id] = make(map[string]*accountRecord)
	}
	maxAccountSeq := uint64(0)
	for _, acct := range snapshot.Accounts {
		if _, ok := cycles[acct.CycleID]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := members[acct.MemberID]; !ok {
			return ErrBadSnapshot
		}
		if acct.Accrued < 0 || acct.Refunded < 0 || acct.Refunded > acct.Accrued {
			return ErrBadSnapshot
		}
		if _, ok := accounts[acct.CycleID][acct.MemberID]; ok {
			return ErrBadSnapshot
		}
		if acct.Seq > maxAccountSeq {
			maxAccountSeq = acct.Seq
		}
		accounts[acct.CycleID][acct.MemberID] = &accountRecord{
			MemberID: acct.MemberID,
			Accrued:  acct.Accrued,
			Refunded: acct.Refunded,
			Pending:  acct.Pending,
			Deferred: acct.Deferred,
			Seq:      acct.Seq,
		}
	}

	accrualSums := make(map[string]int64)
	refundSums := make(map[string]int64)
	accruals := make(map[string]accrualSnapshot, len(snapshot.Accruals))
	maxAccrualSeq := uint64(0)
	for _, accrual := range snapshot.Accruals {
		if strings.TrimSpace(accrual.ID) != accrual.ID || accrual.ID == "" {
			return ErrBadSnapshot
		}
		if _, ok := accruals[accrual.ID]; ok {
			return ErrBadSnapshot
		}
		if _, ok := cycles[accrual.CycleID]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := members[accrual.MemberID]; !ok {
			return ErrBadSnapshot
		}
		if accrual.Points <= 0 || accrual.Refunded < 0 || accrual.Refunded > accrual.Points || strings.TrimSpace(accrual.Source) == "" {
			return ErrBadSnapshot
		}
		if _, ok := accounts[accrual.CycleID][accrual.MemberID]; !ok {
			return ErrBadSnapshot
		}
		if accrual.Seq > maxAccrualSeq {
			maxAccrualSeq = accrual.Seq
		}
		accruals[accrual.ID] = accrual
		key := changeKey(accrual.CycleID, accrual.MemberID)
		accrualSums[key] += accrual.Points
		refundSums[key] += accrual.Refunded
	}
	for cycleID, memberAccounts := range accounts {
		for memberID, acct := range memberAccounts {
			key := changeKey(cycleID, memberID)
			if acct.Accrued != accrualSums[key] || acct.Refunded != refundSums[key] {
				return ErrBadSnapshot
			}
		}
	}

	for _, cycle := range cycles {
		expected := 0
		for _, acct := range accounts[cycle.ID] {
			if !acct.Pending {
				expected++
			}
		}
		if cycle.MemberCount != expected {
			return ErrBadSnapshot
		}
	}

	changes := make(map[string]changeSnapshot, len(snapshot.Changes))
	changeKeys := make(map[string]string, len(snapshot.Changes))
	maxChangeSeq := uint64(0)
	for _, change := range snapshot.Changes {
		order := change.Order
		if strings.TrimSpace(order.ID) != order.ID || order.ID == "" {
			return ErrBadSnapshot
		}
		if _, ok := changes[order.ID]; ok {
			return ErrBadSnapshot
		}
		if _, ok := cycles[order.CycleID]; !ok {
			return ErrBadSnapshot
		}
		if _, ok := members[order.MemberID]; !ok {
			return ErrBadSnapshot
		}
		if order.GraceCycleID != "" {
			if _, ok := cycles[order.GraceCycleID]; !ok {
				return ErrBadSnapshot
			}
		}
		if _, ok := tierRank(order.FromTier); !ok {
			return ErrBadSnapshot
		}
		if _, ok := tierRank(order.ToTier); !ok {
			return ErrBadSnapshot
		}
		switch order.Kind {
		case ChangeUpgrade:
			if order.State != ChangePendingEffective && order.State != ChangeEffective {
				return ErrBadSnapshot
			}
		case ChangeDowngrade:
			if order.State != ChangeGrace && order.State != ChangePendingEffective &&
				order.State != ChangeEffective && order.State != ChangeRevoked {
				return ErrBadSnapshot
			}
		default:
			return ErrBadSnapshot
		}
		key := changeKey(order.MemberID, order.CycleID)
		if existing, ok := changeKeys[key]; ok && existing != order.ID {
			return ErrBadSnapshot
		}
		changeKeys[key] = order.ID
		if change.Seq > maxChangeSeq {
			maxChangeSeq = change.Seq
		}
		changes[order.ID] = change
	}

	closeSettlements := make(map[string]CycleSettlement, len(snapshot.CloseSettlements))
	for _, settlement := range snapshot.CloseSettlements {
		if _, ok := cycles[settlement.CycleID]; !ok {
			return ErrBadSnapshot
		}
		if settlement.State != CycleClosed && settlement.State != CyclePublished {
			return ErrBadSnapshot
		}
		if _, ok := closeSettlements[settlement.CycleID]; ok {
			return ErrBadSnapshot
		}
		if !validateSettlementChanges(settlement, changes) {
			return ErrBadSnapshot
		}
		closeSettlements[settlement.CycleID] = settlement
	}
	publishSettlements := make(map[string]CycleSettlement, len(snapshot.PublishSettlements))
	for _, settlement := range snapshot.PublishSettlements {
		if _, ok := cycles[settlement.CycleID]; !ok {
			return ErrBadSnapshot
		}
		if settlement.State != CyclePublished {
			return ErrBadSnapshot
		}
		if _, ok := publishSettlements[settlement.CycleID]; ok {
			return ErrBadSnapshot
		}
		if _, ok := closeSettlements[settlement.CycleID]; !ok {
			return ErrBadSnapshot
		}
		if !validateSettlementChanges(settlement, changes) {
			return ErrBadSnapshot
		}
		publishSettlements[settlement.CycleID] = settlement
	}

	for id, cycle := range cycles {
		_, hasClose := closeSettlements[id]
		_, hasPublish := publishSettlements[id]
		switch cycle.State {
		case CycleOpen, CycleSettling:
			if hasClose || hasPublish {
				return ErrBadSnapshot
			}
		case CycleClosed:
			if !hasClose || hasPublish {
				return ErrBadSnapshot
			}
		case CyclePublished:
			if !hasClose || !hasPublish {
				return ErrBadSnapshot
			}
		}
	}

	if snapshot.AccrualSeq < maxAccrualSeq || snapshot.ChangeSeq < maxChangeSeq || snapshot.AccountSeq < maxAccountSeq {
		return ErrBadSnapshot
	}
	return nil
}

func validateSettlementChanges(settlement CycleSettlement, changes map[string]changeSnapshot) bool {
	for _, order := range settlement.Changes {
		if _, ok := changes[order.ID]; !ok {
			return false
		}
	}
	return true
}
