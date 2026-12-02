package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidAccount       = errors.New("invalid account")
	ErrInvalidTime          = errors.New("invalid time")
	ErrInvalidExperiment    = errors.New("invalid experiment")
	ErrMemberNotFound       = errors.New("holdout member not found")
	ErrFreezeNotExpired     = errors.New("holdout freeze has not expired")
	ErrAlreadyReleased      = errors.New("holdout member already released")
	ErrHoldoutMember        = errors.New("account is in the holdout group")
	ErrReviewRequired       = errors.New("contamination review required")
	ErrInvalidEvent         = errors.New("invalid contamination event")
	ErrEventConflict        = errors.New("contamination event belongs to another account")
	ErrEventNotFound        = errors.New("contamination event not found")
	ErrEventClosed          = errors.New("contamination event is closed")
	ErrEvidenceInsufficient = errors.New("two independent evidence items are required")
	ErrInvalidEvidence      = errors.New("invalid contamination evidence")
)

// Holdout freeze policy constants.
const (
	HoldoutFreezeDays       = 90
	HoldoutMaxRate          = 0.10
	HoldoutRequiredEvidence = 2
	HoldoutRuleVersion      = "holdout-freeze-90d-v1"
)

// Holdout member states.
const (
	MemberStateCandidate    = "candidate"
	MemberStateFrozen       = "frozen"
	MemberStateContaminated = "contaminated"
	MemberStateReleased     = "released"
	MemberStateRemoved      = "removed"
)

// Contamination event states.
const (
	ContaminationStateDetected  = "detected"
	ContaminationStateReviewing = "reviewing"
	ContaminationStateConfirmed = "confirmed"
	ContaminationStateExcluded  = "excluded"
)

// HoldoutMember is one account's holdout membership for one freeze period.
type HoldoutMember struct {
	AccountID       string
	State           string
	FrozenAt        time.Time
	FreezeUntil     time.Time
	RuleVersion     string
	Contaminated    bool
	ControlEligible bool
}

// ContaminationEvent is one reported bypass touch of a holdout member.
type ContaminationEvent struct {
	ID          string
	AccountID   string
	Source      string
	Evidence    []string
	State       string
	ConfirmedAt time.Time
}

// HoldoutMetrics is the holdout group's analysis view.
type HoldoutMetrics struct {
	Members         int
	Active          int
	Contaminated    int
	ControlEligible int
	ConfirmedEvents int
	Rate            float64
	ReviewRequired  bool
}

// Assignment is the answer to one experiment assignment request.
type Assignment struct {
	AccountID    string
	ExperimentID string
	Assigned     bool
	Reason       string
}

// GrowthHoldoutIntegrity owns holdout membership and contamination records.
//
// Every public operation takes the same mutex, so the freeze / assignment /
// release / contamination transitions for an account are serialized inside one
// critical section and the control denominator can never drift because of a
// contamination confirmation or an experiment ending.
type GrowthHoldoutIntegrity struct {
	mu sync.Mutex

	// members is keyed by the canonical (post-merge) account id.
	members map[string]*HoldoutMember
	// events is keyed by the globally unique event id.
	events map[string]*ContaminationEvent
	// accountEvents keeps event ids per canonical account in report order.
	accountEvents map[string][]string
	// aliases maps absorbed account ids to the canonical account that inherited them.
	aliases map[string]string

	reviewRequired    bool
	reviewCompletedAt time.Time
}

// NewGrowthHoldoutIntegrity builds an empty holdout ledger.
func NewGrowthHoldoutIntegrity() *GrowthHoldoutIntegrity {
	return &GrowthHoldoutIntegrity{
		members:       make(map[string]*HoldoutMember),
		events:        make(map[string]*ContaminationEvent),
		accountEvents: make(map[string][]string),
		aliases:       make(map[string]string),
	}
}

func (g *GrowthHoldoutIntegrity) ensureLocked() {
	if g.members == nil {
		g.members = make(map[string]*HoldoutMember)
	}
	if g.events == nil {
		g.events = make(map[string]*ContaminationEvent)
	}
	if g.accountEvents == nil {
		g.accountEvents = make(map[string][]string)
	}
	if g.aliases == nil {
		g.aliases = make(map[string]string)
	}
}

// resolveLocked follows merge aliases to the canonical account id.
func (g *GrowthHoldoutIntegrity) resolveLocked(accountID string) string {
	current := accountID
	visited := make(map[string]struct{})
	for {
		next, ok := g.aliases[current]
		if !ok || next == current {
			return current
		}
		if _, seen := visited[current]; seen {
			return current
		}
		visited[current] = struct{}{}
		current = next
	}
}

func cloneEvent(event *ContaminationEvent) ContaminationEvent {
	clone := *event
	if event.Evidence != nil {
		clone.Evidence = append(make([]string, 0, len(event.Evidence)), event.Evidence...)
	}
	return clone
}

func distinctEvidenceCount(evidence []string) int {
	seen := make(map[string]struct{}, len(evidence))
	for _, item := range evidence {
		seen[item] = struct{}{}
	}
	return len(seen)
}

// refreshReviewLocked raises the human-review gate once the confirmed
// contamination rate of the canonical ledger exceeds ten percent. The gate is
// sticky until CompleteReview records the review outcome.
func (g *GrowthHoldoutIntegrity) refreshReviewLocked() {
	total := len(g.members)
	if total == 0 {
		return
	}
	confirmedAccounts := 0
	for _, member := range g.members {
		if member.Contaminated {
			confirmedAccounts++
		}
	}
	if float64(confirmedAccounts)/float64(total) > HoldoutMaxRate {
		g.reviewRequired = true
	}
}

// Freeze puts one account into the holdout group for the fixed 90-day period.
// Repeated freezes for the same account are idempotent and return the first
// member record; a second record is never created.
func (g *GrowthHoldoutIntegrity) Freeze(accountID string, now time.Time) (HoldoutMember, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	if strings.TrimSpace(accountID) == "" {
		return HoldoutMember{}, ErrInvalidAccount
	}
	if now.IsZero() {
		return HoldoutMember{}, ErrInvalidTime
	}

	canonical := g.resolveLocked(accountID)
	if existing, ok := g.members[canonical]; ok {
		return *existing, nil
	}
	if g.reviewRequired {
		return HoldoutMember{}, ErrReviewRequired
	}

	member := &HoldoutMember{
		AccountID:       canonical,
		State:           MemberStateFrozen,
		FrozenAt:        now,
		FreezeUntil:     now.AddDate(0, 0, HoldoutFreezeDays),
		RuleVersion:     HoldoutRuleVersion,
		Contaminated:    false,
		ControlEligible: true,
	}
	g.members[canonical] = member
	return *member, nil
}

// Member returns one holdout member. Merged-away account ids resolve to the
// canonical main account that inherited the membership.
func (g *GrowthHoldoutIntegrity) Member(accountID string) (HoldoutMember, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	member, ok := g.members[g.resolveLocked(accountID)]
	if !ok {
		return HoldoutMember{}, false
	}
	return *member, true
}

// RequestAssignment is the experiment admission gate. A frozen or confirmed
// contaminated member is always rejected with ErrHoldoutMember and never
// enters an incremental experiment. Only a released member or a non-member is
// assigned. The gate reads the ledger state; experiment end never releases a
// member.
func (g *GrowthHoldoutIntegrity) RequestAssignment(accountID, experimentID string, now time.Time) (Assignment, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	if strings.TrimSpace(accountID) == "" {
		return Assignment{}, ErrInvalidAccount
	}
	if strings.TrimSpace(experimentID) == "" {
		return Assignment{}, ErrInvalidExperiment
	}

	answer := Assignment{AccountID: accountID, ExperimentID: experimentID}
	member, ok := g.members[g.resolveLocked(accountID)]
	if !ok {
		answer.Assigned = true
		answer.Reason = "not-in-holdout"
		return answer, nil
	}

	switch member.State {
	case MemberStateReleased:
		answer.Assigned = true
		answer.Reason = "released-from-holdout"
		return answer, nil
	case MemberStateContaminated:
		answer.Assigned = false
		answer.Reason = "contaminated-holdout-member"
		return answer, ErrHoldoutMember
	default:
		answer.Assigned = false
		answer.Reason = "frozen-holdout-member"
		return answer, ErrHoldoutMember
	}
}

// Release closes the freeze period after FreezeUntil. Before expiry it returns
// ErrFreezeNotExpired; releasing an already released member returns
// ErrAlreadyReleased. The member record and its contamination history are
// retained; only the state changes.
func (g *GrowthHoldoutIntegrity) Release(accountID string, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	if strings.TrimSpace(accountID) == "" {
		return ErrInvalidAccount
	}
	member, ok := g.members[g.resolveLocked(accountID)]
	if !ok {
		return ErrMemberNotFound
	}
	if member.State == MemberStateReleased {
		return ErrAlreadyReleased
	}
	if now.Before(member.FreezeUntil) {
		return ErrFreezeNotExpired
	}

	member.State = MemberStateReleased
	member.ControlEligible = false
	return nil
}

// ReportContamination registers one bypass touch (for example a customer
// service compensation) on an active holdout member. Unknown accounts return
// ErrMemberNotFound. A repeated event id returns the first event; the same
// event id reported for another account returns ErrEventConflict.
func (g *GrowthHoldoutIntegrity) ReportContamination(eventID, accountID, source string, now time.Time) (ContaminationEvent, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	if strings.TrimSpace(eventID) == "" {
		return ContaminationEvent{}, ErrInvalidEvent
	}
	if strings.TrimSpace(accountID) == "" {
		return ContaminationEvent{}, ErrInvalidAccount
	}

	if existing, ok := g.events[eventID]; ok {
		if g.resolveLocked(existing.AccountID) == g.resolveLocked(accountID) {
			return cloneEvent(existing), nil
		}
		return ContaminationEvent{}, ErrEventConflict
	}

	canonical := g.resolveLocked(accountID)
	member, ok := g.members[canonical]
	if !ok || member.State == MemberStateReleased {
		return ContaminationEvent{}, ErrMemberNotFound
	}

	event := &ContaminationEvent{
		ID:        eventID,
		AccountID: canonical,
		Source:    source,
		Evidence:  []string{},
		State:     ContaminationStateDetected,
	}
	g.events[eventID] = event
	g.accountEvents[canonical] = append(g.accountEvents[canonical], eventID)
	return cloneEvent(event), nil
}

// AddEvidence appends one independent evidence item. Duplicate evidence strings
// are ignored so a repeated screenshot/ticket cannot pad the confirmation
// count. Evidence cannot be added to a terminal (confirmed or excluded) event.
func (g *GrowthHoldoutIntegrity) AddEvidence(eventID, evidence string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	event, ok := g.events[eventID]
	if !ok {
		return ErrEventNotFound
	}
	if event.State == ContaminationStateConfirmed || event.State == ContaminationStateExcluded {
		return ErrEventClosed
	}
	if strings.TrimSpace(evidence) == "" {
		return ErrInvalidEvidence
	}
	for _, item := range event.Evidence {
		if item == evidence {
			return nil
		}
	}
	event.Evidence = append(event.Evidence, evidence)
	return nil
}

// ConfirmContamination confirms an event only when it carries at least two
// distinct evidence items. Confirmation marks the member contaminated: the
// member stays in the holdout group and keeps its record, but leaves the
// control-eligible denominator.
func (g *GrowthHoldoutIntegrity) ConfirmContamination(eventID string, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	event, ok := g.events[eventID]
	if !ok {
		return ErrEventNotFound
	}
	switch event.State {
	case ContaminationStateConfirmed:
		return nil
	case ContaminationStateExcluded:
		return ErrEventClosed
	}
	if distinctEvidenceCount(event.Evidence) < HoldoutRequiredEvidence {
		return ErrEvidenceInsufficient
	}

	event.State = ContaminationStateConfirmed
	event.ConfirmedAt = now

	if member, ok := g.members[event.AccountID]; ok {
		member.Contaminated = true
		if member.State != MemberStateReleased {
			member.State = MemberStateContaminated
			member.ControlEligible = false
		}
	}

	g.refreshReviewLocked()
	return nil
}

// ExcludeContamination closes only the event. The member keeps its frozen
// state and control eligibility. A confirmed event cannot be excluded.
func (g *GrowthHoldoutIntegrity) ExcludeContamination(eventID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	event, ok := g.events[eventID]
	if !ok {
		return ErrEventNotFound
	}
	if event.State == ContaminationStateConfirmed || event.State == ContaminationStateExcluded {
		return ErrEventClosed
	}
	event.State = ContaminationStateExcluded
	return nil
}

// Metrics returns the fixed analysis view: the member total never shrinks on
// confirmation, active members include contaminated members, control eligible
// equals active minus contaminated, and the rate is confirmed contaminated
// accounts over the member total.
func (g *GrowthHoldoutIntegrity) Metrics() HoldoutMetrics {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	metrics := HoldoutMetrics{ReviewRequired: g.reviewRequired}
	confirmedAccounts := 0
	for _, member := range g.members {
		metrics.Members++
		if member.Contaminated {
			confirmedAccounts++
		}
		switch member.State {
		case MemberStateFrozen, MemberStateContaminated:
			metrics.Active++
		}
		if member.State == MemberStateContaminated {
			metrics.Contaminated++
		}
		if member.State == MemberStateFrozen && member.ControlEligible {
			metrics.ControlEligible++
		}
	}
	for _, event := range g.events {
		if event.State == ContaminationStateConfirmed {
			metrics.ConfirmedEvents++
		}
	}
	if metrics.Members > 0 {
		metrics.Rate = float64(confirmedAccounts) / float64(metrics.Members)
	}
	return metrics
}

// CompleteReview records that the over-threshold contamination review has been
// completed and reopens new freezes. Existing member states and metrics are not
// rewritten by the review.
func (g *GrowthHoldoutIntegrity) CompleteReview() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	g.reviewRequired = false
	g.reviewCompletedAt = time.Now().UTC()
	return nil
}

// MergeAccounts folds secondary into the surviving primary account. The
// primary inherits the holdout eligibility with the freeze window unchanged
// (when the primary has no record, the secondary window is adopted verbatim),
// and all contamination records move with the merged identity.
func (g *GrowthHoldoutIntegrity) MergeAccounts(primary, secondary string, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	if strings.TrimSpace(primary) == "" || strings.TrimSpace(secondary) == "" {
		return ErrInvalidAccount
	}
	if primary == secondary {
		return ErrInvalidAccount
	}

	primaryCanonical := g.resolveLocked(primary)
	secondaryCanonical := g.resolveLocked(secondary)
	if primaryCanonical == secondaryCanonical {
		return nil
	}

	primaryMember, primaryExists := g.members[primaryCanonical]
	secondaryMember, secondaryExists := g.members[secondaryCanonical]
	if !primaryExists && !secondaryExists {
		return ErrMemberNotFound
	}

	if !primaryExists {
		inherited := *secondaryMember
		inherited.AccountID = primaryCanonical
		g.members[primaryCanonical] = &inherited
		primaryMember = g.members[primaryCanonical]
		delete(g.members, secondaryCanonical)
	} else if secondaryExists {
		delete(g.members, secondaryCanonical)
	}

	if secondaryExists && secondaryMember.Contaminated && primaryMember.State != MemberStateReleased {
		primaryMember.Contaminated = true
		primaryMember.State = MemberStateContaminated
		primaryMember.ControlEligible = false
	}
	if primaryMember.State == MemberStateContaminated {
		primaryMember.ControlEligible = false
	}

	g.moveAccountEventsLocked(secondaryCanonical, primaryCanonical)

	for alias, target := range g.aliases {
		if target == secondaryCanonical {
			g.aliases[alias] = primaryCanonical
		}
	}
	g.aliases[secondary] = primaryCanonical
	if secondaryCanonical != secondary {
		g.aliases[secondaryCanonical] = primaryCanonical
	}
	if primary != primaryCanonical {
		g.aliases[primary] = primaryCanonical
	}

	g.refreshReviewLocked()
	return nil
}

func (g *GrowthHoldoutIntegrity) moveAccountEventsLocked(from, to string) {
	ids := g.accountEvents[from]
	if len(ids) > 0 {
		for _, id := range ids {
			if event, ok := g.events[id]; ok {
				event.AccountID = to
			}
			g.accountEvents[to] = append(g.accountEvents[to], id)
		}
	}
	delete(g.accountEvents, from)
}

// ContaminationEvent returns one event by id.
func (g *GrowthHoldoutIntegrity) ContaminationEvent(eventID string) (ContaminationEvent, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	event, ok := g.events[eventID]
	if !ok {
		return ContaminationEvent{}, false
	}
	return cloneEvent(event), true
}

// Events lists contamination events of one account in event id order. Merged
// accounts see the consolidated history of the inherited main account.
func (g *GrowthHoldoutIntegrity) Events(accountID string) []ContaminationEvent {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()

	ids := g.accountEvents[g.resolveLocked(accountID)]
	if len(ids) == 0 {
		return nil
	}
	ordered := append(make([]string, 0, len(ids)), ids...)
	sort.Strings(ordered)

	result := make([]ContaminationEvent, 0, len(ordered))
	for _, id := range ordered {
		if event, ok := g.events[id]; ok {
			result = append(result, cloneEvent(event))
		}
	}
	return result
}

// Count returns the number of canonical holdout member records.
func (g *GrowthHoldoutIntegrity) Count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureLocked()
	return len(g.members)
}
