package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Exported sentinel errors reported by CrmPreferenceAudit.
var (
	ErrInvalidArgument = errors.New("crm preference audit: invalid argument")
	ErrCustomerMissing = errors.New("crm preference audit: customer consent missing")
	ErrConsentRevoked  = errors.New("crm preference audit: consent revoked")
	ErrIntervalOverlap = errors.New("crm preference audit: preference interval overlap")
	ErrEntryRejected   = errors.New("crm preference audit: entry rejected")
	ErrEntryMissing    = errors.New("crm preference audit: entry missing")
	ErrEntryWithdrawn  = errors.New("crm preference audit: entry withdrawn")
	ErrEntryLimit      = errors.New("crm preference audit: entry limit reached")
	ErrKeyLimit        = errors.New("crm preference audit: preference key limit reached")
)

// errNotImplemented is retained from the initial scaffold and is no longer
// returned by any method.
var errNotImplemented = errors.New("crm preference audit: not implemented")

// Preference change entry states.
const (
	EntryStatusRegistered = "registered"
	EntryStatusValidating = "validating"
	EntryStatusActive     = "active"
	EntryStatusRejected   = "rejected"
	EntryStatusWithdrawn  = "withdrawn"
)

// Consent scope states.
const (
	ConsentStatusActive   = "active"
	ConsentStatusNarrowed = "narrowed"
	ConsentStatusRevoked  = "revoked"
)

// AuditOptions carries the per-customer limits and the time source used for
// backfill and archive decisions. A nil Now means the wall clock.
type AuditOptions struct {
	MaxKeysPerCustomer int
	MaxEntriesPerKey   int
	Now                func() time.Time
}

// PreferenceChange is the requested change handed to Propose.
type PreferenceChange struct {
	CustomerID    string
	Key           string
	Value         string
	EffectiveFrom time.Time
	EffectiveTo   time.Time
	Backfill      bool
	Reason        string
}

// PreferenceChangeEntry is one immutable change entry.
type PreferenceChangeEntry struct {
	ID            string
	CustomerID    string
	Key           string
	Value         string
	EffectiveFrom time.Time
	EffectiveTo   time.Time
	Backfill      bool
	Status        string
	RejectReason  string
	CreatedAt     time.Time
}

// ConsentScope is the customer's agreed preference key scope.
type ConsentScope struct {
	CustomerID string
	Keys       []string
	Status     string
	UpdatedAt  time.Time
}

// CrmPreferenceAudit owns customer preference change entries and consent scopes.
//
// All state transitions happen under mu. The lock serializes every write for a
// customer/key (and, in fact, all writes) so that consent adjudication, limit
// enforcement, archiving and interval checks form one atomic critical section;
// readers therefore never observe a half-updated interval chain.
type CrmPreferenceAudit struct {
	mu       sync.Mutex
	opts     AuditOptions
	consents map[string]*ConsentScope
	entries  map[string]*PreferenceChangeEntry
	archived map[string][]PreferenceChangeEntry
	order    []string
	seq      int

	// entrySeq records the monotonic registration order of every entry ID.
	entrySeq map[string]int
	// archivedSet marks entry IDs that were moved into the archive. Their
	// canonical records stay in entries so archived intervals keep resolving.
	archivedSet map[string]struct{}
}

// NewCrmPreferenceAudit builds an empty audit store.
func NewCrmPreferenceAudit(opts AuditOptions) *CrmPreferenceAudit {
	if opts.MaxKeysPerCustomer <= 0 {
		opts.MaxKeysPerCustomer = 16
	}
	if opts.MaxEntriesPerKey <= 0 {
		opts.MaxEntriesPerKey = 32
	}
	return &CrmPreferenceAudit{
		opts:        opts,
		consents:    make(map[string]*ConsentScope),
		entries:     make(map[string]*PreferenceChangeEntry),
		archived:    make(map[string][]PreferenceChangeEntry),
		entrySeq:    make(map[string]int),
		archivedSet: make(map[string]struct{}),
	}
}

func (a *CrmPreferenceAudit) now() time.Time {
	if a.opts.Now != nil {
		return a.opts.Now()
	}
	return time.Now()
}

// initLocked makes a zero-value CrmPreferenceAudit usable and applies the same
// default limits as NewCrmPreferenceAudit. The caller must hold a.mu.
func (a *CrmPreferenceAudit) initLocked() {
	if a.consents == nil {
		a.consents = make(map[string]*ConsentScope)
	}
	if a.entries == nil {
		a.entries = make(map[string]*PreferenceChangeEntry)
	}
	if a.archived == nil {
		a.archived = make(map[string][]PreferenceChangeEntry)
	}
	if a.entrySeq == nil {
		a.entrySeq = make(map[string]int)
	}
	if a.archivedSet == nil {
		a.archivedSet = make(map[string]struct{})
	}
	if a.opts.MaxKeysPerCustomer <= 0 {
		a.opts.MaxKeysPerCustomer = 16
	}
	if a.opts.MaxEntriesPerKey <= 0 {
		a.opts.MaxEntriesPerKey = 32
	}
}

func invalidArgument(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidArgument, fmt.Sprintf(format, args...))
}

// DeclareConsent registers the preference keys the customer has agreed to.
// Re-declaring replaces a previous scope (including a revoked one) and makes it
// active again.
func (a *CrmPreferenceAudit) DeclareConsent(scope ConsentScope) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if scope.CustomerID == "" {
		return invalidArgument("customer id is empty")
	}
	if len(scope.Keys) > a.opts.MaxKeysPerCustomer {
		return fmt.Errorf("%w: customer %q declared %d keys, limit is %d",
			ErrKeyLimit, scope.CustomerID, len(scope.Keys), a.opts.MaxKeysPerCustomer)
	}
	for _, key := range scope.Keys {
		if key == "" {
			return invalidArgument("consent scope contains an empty preference key")
		}
	}

	keys := append([]string(nil), scope.Keys...)
	stored := &ConsentScope{
		CustomerID: scope.CustomerID,
		Keys:       keys,
		Status:     ConsentStatusActive,
		UpdatedAt:  scope.UpdatedAt,
	}
	if stored.UpdatedAt.IsZero() {
		stored.UpdatedAt = a.now()
	}
	a.consents[scope.CustomerID] = stored
	return nil
}

// NarrowConsent replaces the agreed key list with keepKeys. Narrowing only
// affects entries registered afterwards; already registered/scheduled entries
// keep the consent caliber they were admitted under.
func (a *CrmPreferenceAudit) NarrowConsent(customerID string, keepKeys []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if customerID == "" {
		return invalidArgument("customer id is empty")
	}
	scope, ok := a.consents[customerID]
	if !ok {
		return fmt.Errorf("%w: customer %q has no consent scope", ErrCustomerMissing, customerID)
	}
	if scope.Status == ConsentStatusRevoked {
		return fmt.Errorf("%w: customer %q consent is revoked", ErrConsentRevoked, customerID)
	}
	if len(keepKeys) > a.opts.MaxKeysPerCustomer {
		return fmt.Errorf("%w: customer %q keeps %d keys, limit is %d",
			ErrKeyLimit, customerID, len(keepKeys), a.opts.MaxKeysPerCustomer)
	}
	for _, key := range keepKeys {
		if key == "" {
			return invalidArgument("narrowed consent contains an empty preference key")
		}
	}

	scope.Keys = append([]string(nil), keepKeys...)
	scope.Status = ConsentStatusNarrowed
	scope.UpdatedAt = a.now()
	return nil
}

// RevokeConsent revokes the customer's consent entirely. Revocation is
// idempotent and only blocks registrations made after it; existing committed
// entries and their intervals are left untouched.
func (a *CrmPreferenceAudit) RevokeConsent(customerID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if customerID == "" {
		return invalidArgument("customer id is empty")
	}
	scope, ok := a.consents[customerID]
	if !ok {
		return fmt.Errorf("%w: customer %q has no consent scope", ErrCustomerMissing, customerID)
	}
	if scope.Status == ConsentStatusRevoked {
		return nil
	}
	scope.Status = ConsentStatusRevoked
	scope.UpdatedAt = a.now()
	return nil
}

// Consent returns the current consent scope for a customer.
func (a *CrmPreferenceAudit) Consent(customerID string) (ConsentScope, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if customerID == "" {
		return ConsentScope{}, false, invalidArgument("customer id is empty")
	}
	scope, ok := a.consents[customerID]
	if !ok {
		return ConsentScope{}, false, nil
	}
	copied := *scope
	copied.Keys = append([]string(nil), scope.Keys...)
	return copied, true, nil
}

// consentDecisionLocked applies the consent gate at registration time.
// It returns a non-empty reason when the change must be recorded as a
// rejection. The caller holds a.mu.
func (a *CrmPreferenceAudit) consentDecisionLocked(customerID, key string) (string, bool) {
	scope, ok := a.consents[customerID]
	if !ok {
		return "customer has no declared consent scope", false
	}
	if scope.Status == ConsentStatusRevoked {
		return "customer consent has been revoked", false
	}
	for _, agreedKey := range scope.Keys {
		if agreedKey == key {
			return "", true
		}
	}
	return fmt.Sprintf("consent scope for customer %q does not include preference key %q", customerID, key), false
}

// Propose registers a change entry without committing it. A change that fails
// the registration-time consent gate is persisted directly as a rejected
// record (the append-only audit trail keeps the attempted change and reason).
func (a *CrmPreferenceAudit) Propose(change PreferenceChange) (PreferenceChangeEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if change.CustomerID == "" {
		return PreferenceChangeEntry{}, invalidArgument("customer id is empty")
	}
	if change.Key == "" {
		return PreferenceChangeEntry{}, invalidArgument("preference key is empty")
	}
	if change.EffectiveFrom.IsZero() {
		return PreferenceChangeEntry{}, invalidArgument("effective from time is zero")
	}
	if !change.EffectiveTo.IsZero() && !change.EffectiveTo.After(change.EffectiveFrom) {
		return PreferenceChangeEntry{}, invalidArgument("effective to must be strictly after effective from")
	}

	a.seq++
	entryID := fmt.Sprintf("crm-pref-%d", a.seq)
	entry := &PreferenceChangeEntry{
		ID:            entryID,
		CustomerID:    change.CustomerID,
		Key:           change.Key,
		Value:         change.Value,
		EffectiveFrom: change.EffectiveFrom,
		EffectiveTo:   change.EffectiveTo,
		Backfill:      change.Backfill,
		Status:        EntryStatusRegistered,
		CreatedAt:     a.now(),
	}
	a.entries[entryID] = entry
	a.order = append(a.order, entryID)
	a.entrySeq[entryID] = a.seq

	if reason, allowed := a.consentDecisionLocked(change.CustomerID, change.Key); !allowed {
		entry.Status = EntryStatusRejected
		entry.RejectReason = reason
	}

	return *entry, nil
}

// ValidateConsent moves a registered entry into the validating state and
// reports the registration-time consent verdict. Already-rejected entries
// report false without an error; unknown IDs return ErrEntryMissing.
func (a *CrmPreferenceAudit) ValidateConsent(entryID string) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	entry, ok := a.entries[entryID]
	if !ok {
		return false, fmt.Errorf("%w: entry %q", ErrEntryMissing, entryID)
	}

	switch entry.Status {
	case EntryStatusRejected:
		return false, nil
	case EntryStatusWithdrawn:
		return false, fmt.Errorf("%w: entry %q", ErrEntryWithdrawn, entryID)
	case EntryStatusActive:
		return true, nil
	case EntryStatusRegistered:
		// Propose already evaluated consent against the scope in force at
		// registration; the registered state is the admission verdict.
		entry.Status = EntryStatusValidating
		return true, nil
	case EntryStatusValidating:
		return true, nil
	default:
		return false, invalidArgument("entry %q has unsupported status %q", entryID, entry.Status)
	}
}

// CommitEntry runs the commit gate (backfill timing, same-moment ordering,
// interval overlap, per-key retention/archive) and activates a validated
// entry. Committing an already-active entry returns it unchanged.
func (a *CrmPreferenceAudit) CommitEntry(entryID string) (PreferenceChangeEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	entry, ok := a.entries[entryID]
	if !ok {
		return PreferenceChangeEntry{}, fmt.Errorf("%w: entry %q", ErrEntryMissing, entryID)
	}

	switch entry.Status {
	case EntryStatusActive:
		// Idempotent: an effective entry's fields are never rewritten.
		return *entry, nil
	case EntryStatusRejected:
		return PreferenceChangeEntry{}, fmt.Errorf("%w: entry %q (%s)", ErrEntryRejected, entryID, entry.RejectReason)
	case EntryStatusWithdrawn:
		return PreferenceChangeEntry{}, fmt.Errorf("%w: entry %q", ErrEntryWithdrawn, entryID)
	case EntryStatusRegistered, EntryStatusValidating:
		// The entry is eligible for the commit gate.
	default:
		return PreferenceChangeEntry{}, invalidArgument("entry %q has unsupported status %q", entryID, entry.Status)
	}

	now := a.now()

	if entry.EffectiveFrom.IsZero() {
		return PreferenceChangeEntry{}, invalidArgument("effective from time is zero")
	}
	if !entry.EffectiveTo.IsZero() && !entry.EffectiveTo.After(entry.EffectiveFrom) {
		return PreferenceChangeEntry{}, invalidArgument("effective to must be strictly after effective from")
	}
	if entry.Backfill && !entry.EffectiveFrom.Before(now) {
		return *entry, fmt.Errorf("%w: backfill at %s must be in the past (clock now %s)",
			ErrInvalidArgument, entry.EffectiveFrom.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	}

	// Same-instant ordering has priority over the generic span check and may
	// turn the losing competitor into a rejection record.
	if err := a.adjudicateSameMomentLocked(entry); err != nil {
		return *entry, err
	}

	if err := a.checkIntervalOverlapLocked(entry); err != nil {
		return PreferenceChangeEntry{}, err
	}

	if err := a.applyRetentionLocked(entry, now); err != nil {
		return PreferenceChangeEntry{}, err
	}

	entry.Status = EntryStatusActive
	return *entry, nil
}

func (a *CrmPreferenceAudit) isArchivedLocked(entryID string) bool {
	_, archived := a.archivedSet[entryID]
	return archived
}

// tieRank orders competitors for the same effective instant: realtime changes
// (Backfill=false) outrank backfills, and within one kind the earlier
// registration wins. Smaller rank wins.
func (a *CrmPreferenceAudit) tieRank(entry *PreferenceChangeEntry) rankPair {
	backfillRank := 0
	if entry.Backfill {
		backfillRank = 1
	}
	return rankPair{backfillRank, a.entrySeq[entry.ID]}
}

// adjudicateSameMomentLocked enforces the single-occupant rule for equal
// EffectiveFrom values. The canonical arrival order (higher-priority entry
// already committed) rejects the newcomer. Under interleaved two-phase
// registration/commit ordering the preferred competitor may displace the
// current occupant through a status transition; no data field is rewritten.
func (a *CrmPreferenceAudit) adjudicateSameMomentLocked(candidate *PreferenceChangeEntry) error {
	var occupant *PreferenceChangeEntry
	for _, current := range a.entries {
		if current.CustomerID != candidate.CustomerID || current.Key != candidate.Key {
			continue
		}
		if current.Status != EntryStatusActive {
			continue
		}
		if !current.EffectiveFrom.Equal(candidate.EffectiveFrom) {
			continue
		}
		if a.isArchivedLocked(current.ID) {
			// An archived moment is settled history and must never be contested.
			return fmt.Errorf("%w: same effective moment %s is held by archived entry %s",
				ErrIntervalOverlap, candidate.EffectiveFrom.Format(time.RFC3339Nano), current.ID)
		}
		if occupant == nil || a.tieRank(current).Less(a.tieRank(occupant)) {
			occupant = current
		}
	}
	if occupant == nil {
		return nil
	}

	if a.tieRank(candidate).Less(a.tieRank(occupant)) {
		occupant.Status = EntryStatusRejected
		occupant.RejectReason = fmt.Sprintf(
			"same effective moment %s occupied by %s but higher-priority arrival %s wins the slot",
			candidate.EffectiveFrom.Format(time.RFC3339Nano), occupant.ID, candidate.ID)
		return nil
	}

	candidate.Status = EntryStatusRejected
	candidate.RejectReason = fmt.Sprintf(
		"same effective moment %s already occupied by %s; ordering rule keeps the realtime/earlier-registered entry",
		candidate.EffectiveFrom.Format(time.RFC3339Nano), occupant.ID)
	// The conflict is simultaneously an interval overlap and a rejection of
	// the losing entry; wrap both sentinels so callers can classify either.
	return fmt.Errorf("%w: same effective moment conflict with entry %s: %w",
		ErrIntervalOverlap, occupant.ID, ErrEntryRejected)
}

type rankPair [2]int

func (p rankPair) Less(other rankPair) bool {
	if p[0] != other[0] {
		return p[0] < other[0]
	}
	return p[1] < other[1]
}

// activeChainLocked returns the committed effective chain for a customer/key,
// including archived records (they still participate in point resolution),
// sorted by effective start and then registration order. The caller holds mu.
func (a *CrmPreferenceAudit) activeChainLocked(customerID, key string) []*PreferenceChangeEntry {
	chain := make([]*PreferenceChangeEntry, 0)
	for _, entry := range a.entries {
		if entry.CustomerID != customerID || entry.Key != key {
			continue
		}
		if entry.Status != EntryStatusActive {
			continue
		}
		chain = append(chain, entry)
	}
	sort.Slice(chain, func(i, j int) bool {
		if !chain[i].EffectiveFrom.Equal(chain[j].EffectiveFrom) {
			return chain[i].EffectiveFrom.Before(chain[j].EffectiveFrom)
		}
		return a.entrySeq[chain[i].ID] < a.entrySeq[chain[j].ID]
	})
	return chain
}

// chainEndLocked returns the exclusive end of an entry's resolved interval in
// the chain: an explicit EffectiveTo wins; an open-ended entry is bounded by
// the next chain start; a trailing open entry has no finite end (zero time).
func chainEnd(entry *PreferenceChangeEntry, next *PreferenceChangeEntry) time.Time {
	if !entry.EffectiveTo.IsZero() {
		return entry.EffectiveTo
	}
	if next != nil {
		return next.EffectiveFrom
	}
	return time.Time{}
}

// checkIntervalOverlapLocked verifies that inserting the candidate into the
// sorted chain produces non-overlapping half-open intervals. Open-ended
// entries are bounded by their successor's start, which is why two ordered
// open-ended changes form an adjacent chain rather than an overlap.
func (a *CrmPreferenceAudit) checkIntervalOverlapLocked(candidate *PreferenceChangeEntry) error {
	chain := a.activeChainLocked(candidate.CustomerID, candidate.Key)
	combined := make([]*PreferenceChangeEntry, 0, len(chain)+1)
	combined = append(combined, chain...)
	combined = append(combined, candidate)
	sort.Slice(combined, func(i, j int) bool {
		if !combined[i].EffectiveFrom.Equal(combined[j].EffectiveFrom) {
			return combined[i].EffectiveFrom.Before(combined[j].EffectiveFrom)
		}
		return a.entrySeq[combined[i].ID] < a.entrySeq[combined[j].ID]
	})

	for i := 0; i+1 < len(combined); i++ {
		left := combined[i]
		right := combined[i+1]
		end := chainEnd(left, right)
		if !end.IsZero() && end.After(right.EffectiveFrom) {
			return fmt.Errorf("%w: entry %s interval ending %s intersects entry %s starting %s",
				ErrIntervalOverlap, left.ID, end.Format(time.RFC3339Nano),
				right.ID, right.EffectiveFrom.Format(time.RFC3339Nano))
		}
	}
	return nil
}

// historyMembersLocked returns the entries visible through History for a key:
// committed entries (active or withdrawn) that have not been archived.
func (a *CrmPreferenceAudit) historyMembersLocked(customerID, key string) []*PreferenceChangeEntry {
	members := make([]*PreferenceChangeEntry, 0)
	for _, entry := range a.entries {
		if entry.CustomerID != customerID || entry.Key != key {
			continue
		}
		if a.isArchivedLocked(entry.ID) {
			continue
		}
		if entry.Status == EntryStatusActive || entry.Status == EntryStatusWithdrawn {
			members = append(members, entry)
		}
	}
	sort.Slice(members, func(i, j int) bool {
		if !members[i].EffectiveFrom.Equal(members[j].EffectiveFrom) {
			return members[i].EffectiveFrom.Before(members[j].EffectiveFrom)
		}
		return a.entrySeq[members[i].ID] < a.entrySeq[members[j].ID]
	})
	return members
}

// endedArchiveCandidatesLocked returns the oldest-first retained entries that
// have already ended and are therefore eligible for archival. An active
// entry ends when its resolved chain end (explicit EffectiveTo or the next
// chain start) is finite and not after the clock; a withdrawn entry is
// terminated and always eligible.
func (a *CrmPreferenceAudit) endedArchiveCandidatesLocked(customerID, key string, now time.Time) []*PreferenceChangeEntry {
	members := a.historyMembersLocked(customerID, key)
	chain := a.activeChainLocked(customerID, key)
	chainIndex := make(map[string]int, len(chain))
	for i, entry := range chain {
		chainIndex[entry.ID] = i
	}

	ended := make([]*PreferenceChangeEntry, 0)
	for _, member := range members {
		if member.Status == EntryStatusWithdrawn {
			ended = append(ended, member)
			continue
		}
		idx, inChain := chainIndex[member.ID]
		if !inChain {
			continue
		}
		var next *PreferenceChangeEntry
		if idx+1 < len(chain) {
			next = chain[idx+1]
		}
		end := chainEnd(member, next)
		if end.IsZero() {
			continue
		}
		if !end.After(now) {
			ended = append(ended, member)
		}
	}
	sort.Slice(ended, func(i, j int) bool {
		if !ended[i].EffectiveFrom.Equal(ended[j].EffectiveFrom) {
			return ended[i].EffectiveFrom.Before(ended[j].EffectiveFrom)
		}
		return a.entrySeq[ended[i].ID] < a.entrySeq[ended[j].ID]
	})
	return ended
}

// applyRetentionLocked enforces MaxEntriesPerKey on the write path. When the
// commit would exceed the cap, the oldest ended entries are archived first.
// If fewer than the required number of ended entries exist, ErrEntryLimit is
// returned and no state is mutated. The caller holds mu.
func (a *CrmPreferenceAudit) applyRetentionLocked(candidate *PreferenceChangeEntry, now time.Time) error {
	members := a.historyMembersLocked(candidate.CustomerID, candidate.Key)
	limit := a.opts.MaxEntriesPerKey
	overflow := len(members) + 1 - limit
	if overflow <= 0 {
		return nil
	}

	candidates := a.endedArchiveCandidatesLocked(candidate.CustomerID, candidate.Key, now)
	if len(candidates) < overflow {
		return fmt.Errorf("%w: key %q retains %d entries with limit %d and only %d ended entry(ies) available to archive",
			ErrEntryLimit, candidate.Key, len(members), limit, len(candidates))
	}

	for i := 0; i < overflow; i++ {
		archived := candidates[i]
		a.archivedSet[archived.ID] = struct{}{}
		a.archived[archived.CustomerID] = append(a.archived[archived.CustomerID], *archived)
	}
	return nil
}

// ResolveAt rebuilds the unique value in effect for a customer and key at one
// instant using interval boundaries only. It never falls back to the latest
// value and returns found=false for gaps or when no entry applies.
func (a *CrmPreferenceAudit) ResolveAt(customerID, key string, at time.Time) (string, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if customerID == "" {
		return "", false, invalidArgument("customer id is empty")
	}
	if key == "" {
		return "", false, invalidArgument("preference key is empty")
	}

	chain := a.activeChainLocked(customerID, key)
	for i, entry := range chain {
		if at.Before(entry.EffectiveFrom) {
			continue
		}
		var next *PreferenceChangeEntry
		if i+1 < len(chain) {
			next = chain[i+1]
		}
		end := chainEnd(entry, next)
		if !end.IsZero() && !at.Before(end) {
			continue
		}
		return entry.Value, true, nil
	}
	return "", false, nil
}

// History returns the retained (non-archived) committed entries for a customer
// and key in ascending effective-time order.
func (a *CrmPreferenceAudit) History(customerID, key string) ([]PreferenceChangeEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if customerID == "" {
		return nil, invalidArgument("customer id is empty")
	}
	if key == "" {
		return nil, invalidArgument("preference key is empty")
	}

	members := a.historyMembersLocked(customerID, key)
	result := make([]PreferenceChangeEntry, 0, len(members))
	for _, entry := range members {
		result = append(result, *entry)
	}
	return result, nil
}

// RevokeFuture withdraws non-archived committed entries whose effective start is
// strictly after from. Withdrawn entries leave the resolution chain, so
// earlier values extend naturally; the number of withdrawn entries is returned.
func (a *CrmPreferenceAudit) RevokeFuture(customerID, key string, from time.Time) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if customerID == "" {
		return 0, invalidArgument("customer id is empty")
	}
	if key == "" {
		return 0, invalidArgument("preference key is empty")
	}

	withdrawn := 0
	for _, entry := range a.entries {
		if entry.CustomerID != customerID || entry.Key != key {
			continue
		}
		if entry.Status != EntryStatusActive || a.isArchivedLocked(entry.ID) {
			continue
		}
		if entry.EffectiveFrom.After(from) {
			entry.Status = EntryStatusWithdrawn
			withdrawn++
		}
	}
	return withdrawn, nil
}

// Rejections returns every rejected record for a customer in registration
// order, including consent-gate rejections and same-moment ordering losers.
func (a *CrmPreferenceAudit) Rejections(customerID string) ([]PreferenceChangeEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if customerID == "" {
		return nil, invalidArgument("customer id is empty")
	}

	result := make([]PreferenceChangeEntry, 0)
	for _, entryID := range a.order {
		entry := a.entries[entryID]
		if entry.CustomerID == customerID && entry.Status == EntryStatusRejected {
			result = append(result, *entry)
		}
	}
	return result, nil
}

// ArchivedCount reports how many entries were moved to the archive for a customer.
func (a *CrmPreferenceAudit) ArchivedCount(customerID string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()
	return len(a.archived[customerID])
}
