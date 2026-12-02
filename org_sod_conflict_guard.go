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
	errNotImplemented = errors.New("not implemented")

	ErrInvalidPair       = errors.New("invalid conflict pair")
	ErrDuplicatePair     = errors.New("conflict pair already exists")
	ErrPairNotFound      = errors.New("conflict pair not found")
	ErrInvalidHolder     = errors.New("invalid holder")
	ErrInvalidRoles      = errors.New("invalid role set")
	ErrInvalidException  = errors.New("invalid exception request")
	ErrExceptionExists   = errors.New("exception already exists for holder and pair")
	ErrExceptionNotFound = errors.New("exception not found")
	ErrExceptionState    = errors.New("exception state conflict")
	ErrInvalidApprover   = errors.New("invalid approver")
	ErrBadSnapshot       = errors.New("malformed sod snapshot")
)

// Grant outcomes.
const (
	GrantApplied         = "applied"
	GrantPendingConflict = "conflict_pending"
)

// Exception states.
const (
	ExceptionPending  = "pending"
	ExceptionActive   = "active"
	ExceptionExpired  = "expired"
	ExceptionRejected = "rejected"
)

// SodConfig carries the hard limit of the module.
type SodConfig struct {
	MaxExceptionsPerHolder int
}

// ConflictPair is one symmetric separation-of-duties conflict pair.
type ConflictPair struct {
	RoleA string
	RoleB string
}

// ConflictRecord is one conflicting or exception-covered role pair.
type ConflictRecord struct {
	HolderID    string
	RoleA       string
	RoleB       string
	ExceptionID string
	Covered     bool
}

// GrantResult reports whether a whole batch of roles was applied.
type GrantResult struct {
	HolderID     string
	Status       string
	AppliedRoles []string
	HeldRoles    []string
	Conflicts    []ConflictRecord
}

// PrecheckResult reports the final role set and its uncovered conflicts.
type PrecheckResult struct {
	HolderID   string
	Allowed    bool
	FinalRoles []string
	Conflicts  []ConflictRecord
}

// SodException is a one-time, absolutely expiring conflict exception.
type SodException struct {
	ExceptionID string
	HolderID    string
	RoleA       string
	RoleB       string
	Reason      string
	Approver    string
	State       string
	RequestedAt time.Time
	ApprovedAt  time.Time
	ExpiresAt   time.Time
}

// RevokeResult reports roles removed and the recomputed conflicts.
type RevokeResult struct {
	HolderID       string
	RemovedRoles   []string
	RemainingRoles []string
	Conflicts      []ConflictRecord
}

// HolderView is the full role, exception and conflict view of one holder.
type HolderView struct {
	HolderID         string
	Roles            []string
	ActiveExceptions []SodException
	Conflicts        []ConflictRecord
}

// ConflictListItem is one uncovered conflict across all holders.
type ConflictListItem struct {
	HolderID string
	RoleA    string
	RoleB    string
}

// OrgSodConflictGuard owns conflict pairs, role grants and timed exceptions.
type OrgSodConflictGuard struct {
	cfg        SodConfig
	now        time.Time
	mu         sync.Mutex
	pairs      map[[2]string]struct{}
	holders    map[string]map[string]struct{}
	exceptions map[string]*SodException
	seq        uint64
}

// NewOrgSodConflictGuard builds an empty module with the given limit.
func NewOrgSodConflictGuard(cfg SodConfig) *OrgSodConflictGuard {
	return &OrgSodConflictGuard{
		cfg:        cfg,
		pairs:      make(map[[2]string]struct{}),
		holders:    make(map[string]map[string]struct{}),
		exceptions: make(map[string]*SodException),
	}
}

// Config returns the limit the module was built with.
func (g *OrgSodConflictGuard) Config() SodConfig {
	return g.cfg
}

// SetNow moves the module clock used by exception expiry.
func (g *OrgSodConflictGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// AddConflictPair registers one symmetric conflict pair.
func (g *OrgSodConflictGuard) AddConflictPair(a, b string) error {
	roleA, roleB, ok := canonicalPair(a, b)
	if !ok {
		return ErrInvalidPair
	}
	key := [2]string{roleA, roleB}

	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.pairs[key]; exists {
		return ErrDuplicatePair
	}
	g.pairs[key] = struct{}{}
	return nil
}

// RemoveConflictPair removes one symmetric conflict pair.
func (g *OrgSodConflictGuard) RemoveConflictPair(a, b string) error {
	roleA, roleB, ok := canonicalPair(a, b)
	if !ok {
		return ErrInvalidPair
	}
	key := [2]string{roleA, roleB}

	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.pairs[key]; !exists {
		return ErrPairNotFound
	}
	delete(g.pairs, key)
	return nil
}

// IsConflictPair reports whether two roles form a conflict pair.
func (g *OrgSodConflictGuard) IsConflictPair(a, b string) bool {
	roleA, roleB, ok := canonicalPair(a, b)
	if !ok {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	_, exists := g.pairs[[2]string{roleA, roleB}]
	return exists
}

// PrecheckGrant evaluates the final role set before a batch grant.
func (g *OrgSodConflictGuard) PrecheckGrant(holderID string, roles []string) (PrecheckResult, error) {
	holder, err := normalizeHolder(holderID)
	if err != nil {
		return PrecheckResult{}, err
	}
	batch, err := normalizeRoleBatch(roles)
	if err != nil {
		return PrecheckResult{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	return g.precheckLocked(holder, batch), nil
}

// precheckLocked evaluates the union of the holder's current roles and the
// normalized batch as one final set. The batch slice is already sorted and
// de-duplicated. Caller holds g.mu.
func (g *OrgSodConflictGuard) precheckLocked(holder string, batch []string) PrecheckResult {
	now := g.clockLocked()
	finalSet := make(map[string]struct{}, len(g.holders[holder])+len(batch))
	for role := range g.holders[holder] {
		finalSet[role] = struct{}{}
	}
	for _, role := range batch {
		finalSet[role] = struct{}{}
	}
	details := g.evaluateConflictsLocked(holder, finalSet, now)
	return PrecheckResult{
		HolderID:   holder,
		Allowed:    len(uncoveredRecords(details)) == 0,
		FinalRoles: append([]string(nil), batch...),
		Conflicts:  details,
	}
}

// GrantRoles applies a whole batch of roles only when no uncovered conflict remains.
func (g *OrgSodConflictGuard) GrantRoles(holderID string, roles []string) (GrantResult, error) {
	holder, err := normalizeHolder(holderID)
	if err != nil {
		return GrantResult{}, err
	}
	batch, err := normalizeRoleBatch(roles)
	if err != nil {
		return GrantResult{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	precheck := g.precheckLocked(holder, batch)
	heldBefore := sortedRoleSet(g.holders[holder])
	result := GrantResult{
		HolderID:     holder,
		Status:       GrantApplied,
		AppliedRoles: []string{},
		HeldRoles:    heldBefore,
		Conflicts:    []ConflictRecord{},
	}

	uncovered := uncoveredRecords(precheck.Conflicts)
	if len(uncovered) > 0 {
		// Atomic pending decision: the batch writes nothing and the existing
		// role set stays exactly as it was.
		result.Status = GrantPendingConflict
		result.Conflicts = uncovered
		result.HeldRoles = heldBefore
		return result, nil
	}

	holderRoles, exists := g.holders[holder]
	if !exists {
		holderRoles = make(map[string]struct{})
		g.holders[holder] = holderRoles
	}
	for _, role := range batch {
		holderRoles[role] = struct{}{}
	}

	result.AppliedRoles = append([]string(nil), batch...)
	result.HeldRoles = sortedRoleSet(holderRoles)
	return result, nil
}

// RevokeRoles removes roles and recomputes conflicts immediately.
func (g *OrgSodConflictGuard) RevokeRoles(holderID string, roles []string) (RevokeResult, error) {
	holder, err := normalizeHolder(holderID)
	if err != nil {
		return RevokeResult{}, err
	}
	batch, err := normalizeRoleBatch(roles)
	if err != nil {
		return RevokeResult{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	holderRoles := g.holders[holder]
	removed := []string{}
	if holderRoles != nil {
		for _, role := range batch {
			if _, present := holderRoles[role]; present {
				delete(holderRoles, role)
				removed = append(removed, role)
			}
		}
	}
	sort.Strings(removed)

	remaining := sortedRoleSet(holderRoles)
	if len(holderRoles) == 0 {
		delete(g.holders, holder)
	}

	return RevokeResult{
		HolderID:       holder,
		RemovedRoles:   removed,
		RemainingRoles: remaining,
		Conflicts:      g.uncoveredConflictsLocked(holder, remaining),
	}, nil
}

// RequestException creates a one-time exception bound to a holder and pair.
func (g *OrgSodConflictGuard) RequestException(holderID, roleA, roleB, reason string, expiresAt time.Time) (SodException, error) {
	holder, err := normalizeHolder(holderID)
	if err != nil {
		return SodException{}, err
	}
	roleA, roleB, ok := canonicalPair(roleA, roleB)
	if !ok {
		return SodException{}, ErrInvalidPair
	}
	if strings.TrimSpace(reason) == "" {
		return SodException{}, ErrInvalidException
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.clockLocked()
	if _, registered := g.pairs[[2]string{roleA, roleB}]; !registered {
		return SodException{}, ErrInvalidPair
	}
	if !expiresAt.After(now) {
		return SodException{}, ErrInvalidException
	}
	for _, existing := range g.exceptions {
		if existing.HolderID != holder || existing.RoleA != roleA || existing.RoleB != roleB {
			continue
		}
		if existing.State == ExceptionPending || existing.State == ExceptionActive {
			return SodException{}, ErrExceptionExists
		}
	}

	g.seq++
	exception := SodException{
		ExceptionID: fmt.Sprintf("sod-exc-%d", g.seq),
		HolderID:    holder,
		RoleA:       roleA,
		RoleB:       roleB,
		Reason:      strings.TrimSpace(reason),
		State:       ExceptionPending,
		RequestedAt: now,
		ExpiresAt:   expiresAt,
	}
	g.exceptions[exception.ExceptionID] = &exception
	return exception, nil
}

// ApproveException activates a pending exception.
func (g *OrgSodConflictGuard) ApproveException(exceptionID, approver string) (SodException, error) {
	approverName := strings.TrimSpace(approver)
	if approverName == "" {
		return SodException{}, ErrInvalidApprover
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	exception, ok := g.exceptions[exceptionID]
	if !ok {
		return SodException{}, ErrExceptionNotFound
	}
	if exception.State != ExceptionPending {
		return SodException{}, ErrExceptionState
	}

	exception.State = ExceptionActive
	exception.Approver = approverName
	exception.ApprovedAt = g.clockLocked()
	return *exception, nil
}

// QueryException returns one exception record.
func (g *OrgSodConflictGuard) QueryException(exceptionID string) (SodException, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	exception, ok := g.exceptions[exceptionID]
	if !ok {
		return SodException{}, false
	}
	return *exception, true
}

// SweepExpired revokes every exception whose absolute expiry has passed.
func (g *OrgSodConflictGuard) SweepExpired() (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.clockLocked()
	swept := 0
	for _, exception := range g.exceptions {
		if exception.State == ExceptionActive && !exception.ExpiresAt.After(now) {
			exception.State = ExceptionExpired
			swept++
		}
	}
	return swept, nil
}

// Conflicts returns the uncovered conflicts of one holder.
func (g *OrgSodConflictGuard) Conflicts(holderID string) ([]ConflictRecord, error) {
	holder, err := normalizeHolder(holderID)
	if err != nil {
		return nil, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	roles := sortedRoleSet(g.holders[holder])
	return g.uncoveredConflictsLocked(holder, roles), nil
}

// ConflictList returns every uncovered conflict across holders.
func (g *OrgSodConflictGuard) ConflictList() ([]ConflictListItem, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.clockLocked()
	items := []ConflictListItem{}
	for holder, roleSet := range g.holders {
		records := g.evaluateConflictsLocked(holder, roleSet, now)
		for _, record := range records {
			if record.Covered {
				continue
			}
			items = append(items, ConflictListItem{
				HolderID: holder,
				RoleA:    record.RoleA,
				RoleB:    record.RoleB,
			})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].HolderID != items[j].HolderID {
			return items[i].HolderID < items[j].HolderID
		}
		if items[i].RoleA != items[j].RoleA {
			return items[i].RoleA < items[j].RoleA
		}
		return items[i].RoleB < items[j].RoleB
	})
	return items, nil
}

// HolderView returns roles, active exceptions and conflicts of one holder.
func (g *OrgSodConflictGuard) HolderView(holderID string) (HolderView, error) {
	holder, err := normalizeHolder(holderID)
	if err != nil {
		return HolderView{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.clockLocked()
	roles := sortedRoleSet(g.holders[holder])
	records := g.evaluateConflictsLocked(holder, roleSetFromSlice(roles), now)

	activeExceptions := []SodException{}
	for _, exception := range g.exceptions {
		if exception.HolderID != holder || exception.State != ExceptionActive {
			continue
		}
		activeExceptions = append(activeExceptions, *exception)
	}
	sort.Slice(activeExceptions, func(i, j int) bool {
		return activeExceptions[i].ExceptionID < activeExceptions[j].ExceptionID
	})

	return HolderView{
		HolderID:         holder,
		Roles:            roles,
		ActiveExceptions: activeExceptions,
		Conflicts:        uncoveredRecords(records),
	}, nil
}

// Snapshot serialises pairs, roles and exceptions for recovery.
func (g *OrgSodConflictGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := sodSnapshot{
		Version:    sodSnapshotVersion,
		Seq:        g.seq,
		Pairs:      []sodPairSnapshot{},
		Holders:    []sodHolderSnapshot{},
		Exceptions: []SodException{},
	}

	pairs := make([][2]string, 0, len(g.pairs))
	for pair := range g.pairs {
		pairs = append(pairs, pair)
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i][0] != pairs[j][0] {
			return pairs[i][0] < pairs[j][0]
		}
		return pairs[i][1] < pairs[j][1]
	})
	for _, pair := range pairs {
		snapshot.Pairs = append(snapshot.Pairs, sodPairSnapshot{RoleA: pair[0], RoleB: pair[1]})
	}

	holders := make([]string, 0, len(g.holders))
	for holder := range g.holders {
		holders = append(holders, holder)
	}
	sort.Strings(holders)
	for _, holder := range holders {
		snapshot.Holders = append(snapshot.Holders, sodHolderSnapshot{
			HolderID: holder,
			Roles:    sortedRoleSet(g.holders[holder]),
		})
	}

	exceptionIDs := make([]string, 0, len(g.exceptions))
	for id := range g.exceptions {
		exceptionIDs = append(exceptionIDs, id)
	}
	sort.Strings(exceptionIDs)
	for _, id := range exceptionIDs {
		snapshot.Exceptions = append(snapshot.Exceptions, *g.exceptions[id])
	}

	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the module content with a snapshot payload.
func (g *OrgSodConflictGuard) Restore(data []byte) error {
	var snapshot sodSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}

	pairs := make(map[[2]string]struct{}, len(snapshot.Pairs))
	for _, pair := range snapshot.Pairs {
		roleA, roleB, ok := canonicalPair(pair.RoleA, pair.RoleB)
		if !ok {
			return ErrBadSnapshot
		}
		pairs[[2]string{roleA, roleB}] = struct{}{}
	}

	holders := make(map[string]map[string]struct{}, len(snapshot.Holders))
	for _, holderEntry := range snapshot.Holders {
		holder, err := normalizeHolder(holderEntry.HolderID)
		if err != nil {
			return ErrBadSnapshot
		}
		roles := make(map[string]struct{}, len(holderEntry.Roles))
		for _, role := range holderEntry.Roles {
			normalized := strings.TrimSpace(role)
			if normalized == "" {
				return ErrBadSnapshot
			}
			roles[normalized] = struct{}{}
		}
		holders[holder] = roles
	}

	exceptions := make(map[string]*SodException, len(snapshot.Exceptions))
	for index := range snapshot.Exceptions {
		exception := snapshot.Exceptions[index]
		holder, err := normalizeHolder(exception.HolderID)
		if err != nil {
			return ErrBadSnapshot
		}
		roleA, roleB, ok := canonicalPair(exception.RoleA, exception.RoleB)
		if !ok || exception.ExceptionID == "" {
			return ErrBadSnapshot
		}
		switch exception.State {
		case ExceptionPending, ExceptionActive, ExceptionExpired, ExceptionRejected:
		default:
			return ErrBadSnapshot
		}
		exception.HolderID = holder
		exception.RoleA = roleA
		exception.RoleB = roleB
		exceptions[exception.ExceptionID] = &exception
	}

	// The payload is fully validated before any live state is touched, so a
	// corrupt restore leaves the current content intact.
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pairs = pairs
	g.holders = holders
	g.exceptions = exceptions
	g.seq = snapshot.Seq
	return nil
}

// ---------------------------------------------------------------------------
// Internal helpers. Callers of the locked helpers must hold g.mu.
// ---------------------------------------------------------------------------

const sodSnapshotVersion = 1

type sodSnapshot struct {
	Version    int                 `json:"version"`
	Seq        uint64              `json:"seq"`
	Pairs      []sodPairSnapshot   `json:"pairs"`
	Holders    []sodHolderSnapshot `json:"holders"`
	Exceptions []SodException      `json:"exceptions"`
}

type sodPairSnapshot struct {
	RoleA string `json:"role_a"`
	RoleB string `json:"role_b"`
}

type sodHolderSnapshot struct {
	HolderID string   `json:"holder_id"`
	Roles    []string `json:"roles"`
}

func normalizeHolder(holderID string) (string, error) {
	holder := strings.TrimSpace(holderID)
	if holder == "" {
		return "", ErrInvalidHolder
	}
	return holder, nil
}

// normalizeRoleBatch trims entries, rejects blank items and returns the
// de-duplicated, stably sorted role set of one request batch.
func normalizeRoleBatch(roles []string) ([]string, error) {
	seen := make(map[string]struct{}, len(roles))
	normalized := make([]string, 0, len(roles))
	for _, role := range roles {
		trimmed := strings.TrimSpace(role)
		if trimmed == "" {
			return nil, ErrInvalidRoles
		}
		if _, duplicate := seen[trimmed]; duplicate {
			continue
		}
		seen[trimmed] = struct{}{}
		normalized = append(normalized, trimmed)
	}
	sort.Strings(normalized)
	return normalized, nil
}

// canonicalPair trims and orders a pair so conflict registration is symmetric.
func canonicalPair(a, b string) (string, string, bool) {
	roleA := strings.TrimSpace(a)
	roleB := strings.TrimSpace(b)
	if roleA == "" || roleB == "" || roleA == roleB {
		return "", "", false
	}
	if roleA > roleB {
		roleA, roleB = roleB, roleA
	}
	return roleA, roleB, true
}

func (g *OrgSodConflictGuard) clockLocked() time.Time {
	if g.now.IsZero() {
		return time.Now()
	}
	return g.now
}

func sortedRoleSet(roles map[string]struct{}) []string {
	result := make([]string, 0, len(roles))
	for role := range roles {
		result = append(result, role)
	}
	sort.Strings(result)
	return result
}

func roleSetFromSlice(roles []string) map[string]struct{} {
	result := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		result[role] = struct{}{}
	}
	return result
}

func uncoveredRecords(records []ConflictRecord) []ConflictRecord {
	result := make([]ConflictRecord, 0, len(records))
	for _, record := range records {
		if !record.Covered {
			result = append(result, record)
		}
	}
	return result
}

// evaluateConflictsLocked returns every registered pair whose two roles are
// present in the evaluated set, in stable canonical pair order. A pair covered
// by a currently effective exception is marked Covered with the exception id.
func (g *OrgSodConflictGuard) evaluateConflictsLocked(holderID string, roles map[string]struct{}, now time.Time) []ConflictRecord {
	records := make([]ConflictRecord, 0)
	for pair := range g.pairs {
		roleA, roleB := pair[0], pair[1]
		if _, hasRoleA := roles[roleA]; !hasRoleA {
			continue
		}
		if _, hasRoleB := roles[roleB]; !hasRoleB {
			continue
		}
		record := ConflictRecord{HolderID: holderID, RoleA: roleA, RoleB: roleB}
		if exception, ok := g.effectiveExceptionLocked(holderID, roleA, roleB, now); ok {
			record.Covered = true
			record.ExceptionID = exception.ExceptionID
		}
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].RoleA != records[j].RoleA {
			return records[i].RoleA < records[j].RoleA
		}
		return records[i].RoleB < records[j].RoleB
	})
	return records
}

// uncoveredConflictsLocked recomputes the uncovered conflicts for a holder
// whose current roles are given as a sorted slice.
func (g *OrgSodConflictGuard) uncoveredConflictsLocked(holderID string, roles []string) []ConflictRecord {
	now := g.clockLocked()
	return uncoveredRecords(g.evaluateConflictsLocked(holderID, roleSetFromSlice(roles), now))
}

// effectiveExceptionLocked returns the active, unexpired exception bound to
// the exact holder and canonical pair. Caller holds g.mu.
func (g *OrgSodConflictGuard) effectiveExceptionLocked(holderID, roleA, roleB string, now time.Time) (SodException, bool) {
	var match *SodException
	for _, exception := range g.exceptions {
		if exception.HolderID != holderID || exception.RoleA != roleA || exception.RoleB != roleB {
			continue
		}
		if exception.State != ExceptionActive || !exception.ExpiresAt.After(now) {
			continue
		}
		if match == nil || exception.ExpiresAt.Before(match.ExpiresAt) {
			match = exception
		}
	}
	if match == nil {
		return SodException{}, false
	}
	return *match, true
}
