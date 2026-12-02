package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrInvalidAgreement   = errors.New("invalid agreement argument")
	ErrInvalidClauseSet   = errors.New("invalid clause set")
	ErrClauseSetStale     = errors.New("clause set version is stale")
	ErrClauseSetNotFound  = errors.New("clause set not found")
	ErrAgreementExists    = errors.New("agreement already exists")
	ErrAgreementNotFound  = errors.New("agreement not found")
	ErrAgreementSigned    = errors.New("agreement is already signed")
	ErrAgreementState     = errors.New("agreement state does not allow the operation")
	ErrAgreementConflict  = errors.New("another effective agreement covers the processor and scope")
	ErrMissingAttachment  = errors.New("required attachment is missing")
	ErrAttachmentExists   = errors.New("attachment already exists")
	ErrAttachmentNotFound = errors.New("attachment not found")
	ErrUnknownClause      = errors.New("attachment references an unknown clause")
	ErrActivityExists     = errors.New("processing activity already exists")
	ErrActivityNotFound   = errors.New("processing activity not found")
	ErrActivityBlocked    = errors.New("processing activity is blocked")
	ErrBadSnapshot        = errors.New("malformed agreement snapshot")
)

// Agreement states.
const (
	AgreementStateDraft     = "draft"
	AgreementStatePending   = "pending_signature"
	AgreementStateEffective = "effective"
	AgreementStateExpired   = "expired"
	AgreementStateRevoked   = "revoked"
)

// Processing activity states.
const (
	ActivityStateAdmitted  = "admitted"
	ActivityStateBlocked   = "blocked"
	ActivityStateCompleted = "completed"
)

// Snapshot envelope markers.
const (
	snapshotMagic   = "gsb/batch55-go-app-privacy-10/privacy-processing-agreement-gate"
	snapshotVersion = 1
)

// AgreementConfig carries the mandatory attachments per business scope.
type AgreementConfig struct {
	RequiredAttachments map[string][]string
	ClauseSets          map[int][]string
}

// ClauseSet is one immutable version of terms clauses.
type ClauseSet struct {
	Version   int
	ClauseIDs []string
}

// AttachmentRef ties one attachment to a clause in a clause set.
type AttachmentRef struct {
	AttachmentID string
	ClauseID     string
}

// AgreementSpec is the request to draft a processor agreement.
type AgreementSpec struct {
	AgreementID      string
	ProcessorID      string
	BusinessScope    string
	ClauseSetVersion int
	EffectiveUntil   time.Time
	Attachments      []AttachmentRef
}

// ProcessorAgreement is a processor agreement and its frozen signing content.
type ProcessorAgreement struct {
	AgreementID      string
	ProcessorID      string
	BusinessScope    string
	ClauseSetVersion int
	State            string
	Attachments      []AttachmentRef
	FrozenClauseIDs  []string
	EffectiveUntil   time.Time
	CreatedAt        time.Time
	SignedAt         time.Time
	TerminatedAt     time.Time
	RevokeReason     string
}

// ProcessingActivity is one processing activity request against an agreement.
type ProcessingActivity struct {
	ActivityID    string
	ProcessorID   string
	BusinessScope string
	AgreementID   string
	State         string
	BlockReason   string
	CreatedAt     time.Time
	CompletedAt   time.Time
}

// AuditEntry records one agreement lifecycle action.
type AuditEntry struct {
	AgreementID string
	Action      string
	Reason      string
	At          time.Time
}

// snapshotEnvelope is the on-disk/byte representation of the whole gate.
type snapshotEnvelope struct {
	Magic          string                  `json:"magic"`
	Version        int                     `json:"version"`
	Clock          time.Time               `json:"clock"`
	Config         AgreementConfig         `json:"config"`
	CurrentVersion int                     `json:"current_version"`
	ClauseSets     map[int][]string        `json:"clause_sets"`
	Agreements     []ProcessorAgreement    `json:"agreements"`
	Audit          map[string][]AuditEntry `json:"audit"`
	Activities     []ProcessingActivity    `json:"activities"`
	ActivityOrder  []string                `json:"activity_order"`
}

// PrivacyProcessingAgreementGate governs signing consistency and activity
// admission. The two gates are deliberately independent: signing validates
// and freezes an agreement, while admission only matches an activity request
// against a currently effective agreement. A later (re)signature never rewrites
// or unblocks previously recorded activities.
type PrivacyProcessingAgreementGate struct {
	mu sync.Mutex

	cfg AgreementConfig
	now time.Time

	// clauseSets holds every registered clause-set version.
	clauseSets map[int][]string
	// currentVersion is the latest successfully registered version (0 before
	// the first registration).
	currentVersion int

	// agreements keyed by agreement ID; agreementOrder preserves creation order.
	agreements     map[string]*ProcessorAgreement
	agreementOrder []string

	// audit entries keyed by agreement ID, in append order.
	audit map[string][]AuditEntry

	// activities keyed by activity ID; activityOrder preserves admission order.
	activities    map[string]*ProcessingActivity
	activityOrder []string
}

// NewPrivacyProcessingAgreementGate builds an empty agreement gate.
func NewPrivacyProcessingAgreementGate(cfg AgreementConfig) *PrivacyProcessingAgreementGate {
	return &PrivacyProcessingAgreementGate{
		cfg:            cfg,
		clauseSets:     make(map[int][]string),
		agreements:     make(map[string]*ProcessorAgreement),
		audit:          make(map[string][]AuditEntry),
		activities:     make(map[string]*ProcessingActivity),
		agreementOrder: make([]string, 0),
		activityOrder:  make([]string, 0),
	}
}

// Config returns the configured attachments and clause sets.
func (g *PrivacyProcessingAgreementGate) Config() AgreementConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetNow moves the agreement clock.
func (g *PrivacyProcessingAgreementGate) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// nowLocked returns the injected clock, falling back to the wall clock when
// no explicit time was set. The caller must hold g.mu.
func (g *PrivacyProcessingAgreementGate) nowLocked() time.Time {
	if g.now.IsZero() {
		return time.Now()
	}
	return g.now
}

func cloneStringSlice(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneAttachments(in []AttachmentRef) []AttachmentRef {
	if in == nil {
		return nil
	}
	out := make([]AttachmentRef, len(in))
	copy(out, in)
	return out
}

func cloneAgreement(a *ProcessorAgreement) ProcessorAgreement {
	if a == nil {
		return ProcessorAgreement{}
	}
	cp := *a
	cp.Attachments = cloneAttachments(a.Attachments)
	cp.FrozenClauseIDs = cloneStringSlice(a.FrozenClauseIDs)
	return cp
}

func cloneActivity(a *ProcessingActivity) ProcessingActivity {
	if a == nil {
		return ProcessingActivity{}
	}
	return *a
}

// RegisterClauseSet publishes a new clause set version and makes it current.
func (g *PrivacyProcessingAgreementGate) RegisterClauseSet(version int, clauseIDs []string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	seen := make(map[string]struct{}, len(clauseIDs))
	for _, clauseID := range clauseIDs {
		if _, duplicated := seen[clauseID]; duplicated {
			return fmt.Errorf("%w: clause id %q is duplicated in version %d", ErrInvalidClauseSet, clauseID, version)
		}
		seen[clauseID] = struct{}{}
	}
	if version <= g.currentVersion {
		return fmt.Errorf("%w: version %d is not newer than current version %d", ErrClauseSetStale, version, g.currentVersion)
	}

	g.clauseSets[version] = cloneStringSlice(clauseIDs)
	g.currentVersion = version
	return nil
}

// CurrentClauseSet returns a copy of the current clause set.
func (g *PrivacyProcessingAgreementGate) CurrentClauseSet() (ClauseSet, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.currentVersion == 0 {
		return ClauseSet{}, ErrClauseSetNotFound
	}
	return ClauseSet{
		Version:   g.currentVersion,
		ClauseIDs: cloneStringSlice(g.clauseSets[g.currentVersion]),
	}, nil
}

// CreateAgreement drafts a processor agreement against the current clause set.
func (g *PrivacyProcessingAgreementGate) CreateAgreement(spec AgreementSpec) (ProcessorAgreement, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if spec.AgreementID == "" || spec.ProcessorID == "" || spec.BusinessScope == "" || spec.EffectiveUntil.IsZero() {
		return ProcessorAgreement{}, ErrInvalidAgreement
	}
	if _, exists := g.agreements[spec.AgreementID]; exists {
		return ProcessorAgreement{}, fmt.Errorf("%w: %s", ErrAgreementExists, spec.AgreementID)
	}
	if g.currentVersion == 0 || spec.ClauseSetVersion != g.currentVersion {
		return ProcessorAgreement{}, fmt.Errorf("%w: agreement %s references clause set version %d but current is %d",
			ErrClauseSetStale, spec.AgreementID, spec.ClauseSetVersion, g.currentVersion)
	}

	agreement := &ProcessorAgreement{
		AgreementID:      spec.AgreementID,
		ProcessorID:      spec.ProcessorID,
		BusinessScope:    spec.BusinessScope,
		ClauseSetVersion: spec.ClauseSetVersion,
		State:            AgreementStateDraft,
		Attachments:      cloneAttachments(spec.Attachments),
		EffectiveUntil:   spec.EffectiveUntil,
		CreatedAt:        g.nowLocked(),
	}
	g.agreements[agreement.AgreementID] = agreement
	g.agreementOrder = append(g.agreementOrder, agreement.AgreementID)
	return cloneAgreement(agreement), nil
}

// attachmentMutationError enforces that the attachment list is only editable
// while the agreement is a draft. Signed agreements (including those later
// expired or revoked) keep their frozen list; a pending agreement is awaiting
// signature and its list is likewise not mutable through this API.
func attachmentMutationError(agreement *ProcessorAgreement) error {
	switch agreement.State {
	case AgreementStateDraft:
		return nil
	case AgreementStatePending:
		return fmt.Errorf("%w: agreement %s is pending signature", ErrAgreementState, agreement.AgreementID)
	case AgreementStateEffective, AgreementStateExpired, AgreementStateRevoked:
		return fmt.Errorf("%w: agreement %s is signed and its attachment list is frozen", ErrAgreementSigned, agreement.AgreementID)
	default:
		return fmt.Errorf("%w: agreement %s is in state %q", ErrAgreementState, agreement.AgreementID, agreement.State)
	}
}

// AddAttachment adds one attachment reference to a draft agreement.
func (g *PrivacyProcessingAgreementGate) AddAttachment(agreementID, attachmentID, clauseID string) (ProcessorAgreement, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	agreement, ok := g.agreements[agreementID]
	if !ok {
		return ProcessorAgreement{}, fmt.Errorf("%w: %s", ErrAgreementNotFound, agreementID)
	}
	if err := attachmentMutationError(agreement); err != nil {
		return ProcessorAgreement{}, err
	}
	for _, ref := range agreement.Attachments {
		if ref.AttachmentID == attachmentID {
			return ProcessorAgreement{}, fmt.Errorf("%w: %s on agreement %s", ErrAttachmentExists, attachmentID, agreementID)
		}
	}

	agreement.Attachments = append(agreement.Attachments, AttachmentRef{
		AttachmentID: attachmentID,
		ClauseID:     clauseID,
	})
	return cloneAgreement(agreement), nil
}

// RemoveAttachment removes one attachment reference from a draft agreement.
func (g *PrivacyProcessingAgreementGate) RemoveAttachment(agreementID, attachmentID string) (ProcessorAgreement, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	agreement, ok := g.agreements[agreementID]
	if !ok {
		return ProcessorAgreement{}, fmt.Errorf("%w: %s", ErrAgreementNotFound, agreementID)
	}
	if err := attachmentMutationError(agreement); err != nil {
		return ProcessorAgreement{}, err
	}

	index := -1
	for i, ref := range agreement.Attachments {
		if ref.AttachmentID == attachmentID {
			index = i
			break
		}
	}
	if index == -1 {
		return ProcessorAgreement{}, fmt.Errorf("%w: attachment %s on agreement %s", ErrAttachmentNotFound, attachmentID, agreementID)
	}

	agreement.Attachments = append(agreement.Attachments[:index], agreement.Attachments[index+1:]...)
	return cloneAgreement(agreement), nil
}

// SubmitForSignature moves a draft agreement into the pending signature state.
// Submitting an already pending agreement is a no-op that keeps the state.
func (g *PrivacyProcessingAgreementGate) SubmitForSignature(agreementID string) (ProcessorAgreement, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	agreement, ok := g.agreements[agreementID]
	if !ok {
		return ProcessorAgreement{}, fmt.Errorf("%w: %s", ErrAgreementNotFound, agreementID)
	}
	switch agreement.State {
	case AgreementStateDraft:
		agreement.State = AgreementStatePending
	case AgreementStatePending:
		// Repeated submission keeps the pending state.
	default:
		return ProcessorAgreement{}, fmt.Errorf("%w: agreement %s is in state %q", ErrAgreementState, agreementID, agreement.State)
	}
	return cloneAgreement(agreement), nil
}

// hasEndedPredecessorLocked reports whether the same processor and scope has a
// previously signed agreement that has already reached a terminal state
// (expired or revoked). Such a record is the business basis for a one-step
// renewal (补签) of a newly drafted agreement. The caller must hold g.mu.
func (g *PrivacyProcessingAgreementGate) hasEndedPredecessorLocked(processorID, scope, selfID string) bool {
	for _, id := range g.agreementOrder {
		other := g.agreements[id]
		if other.AgreementID == selfID {
			continue
		}
		if other.ProcessorID != processorID || other.BusinessScope != scope {
			continue
		}
		if other.State == AgreementStateExpired || other.State == AgreementStateRevoked {
			return true
		}
	}
	return false
}

// Sign validates attachments and clauses, then freezes and activates the
// agreement. Validation, freezing, the unique-effective-agreement check and
// the state transition all run inside one critical section guarded by g.mu,
// so concurrent signs for the same processor and scope can never produce two
// effective agreements.
func (g *PrivacyProcessingAgreementGate) Sign(agreementID string) (ProcessorAgreement, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	agreement, ok := g.agreements[agreementID]
	if !ok {
		return ProcessorAgreement{}, fmt.Errorf("%w: %s", ErrAgreementNotFound, agreementID)
	}

	// Signing is only possible from the pending signature state. A freshly
	// drafted renewal for a processor and scope whose previous agreement has
	// already ended (expired or revoked) may be signed in one step: the draft
	// is atomically submitted and signed inside this same critical section.
	// Every other direct sign on a draft is a state violation.
	if agreement.State == AgreementStateDraft {
		if !g.hasEndedPredecessorLocked(agreement.ProcessorID, agreement.BusinessScope, agreementID) {
			return ProcessorAgreement{}, fmt.Errorf("%w: agreement %s is in state %q; submit it for signature first",
				ErrAgreementState, agreementID, agreement.State)
		}
		agreement.State = AgreementStatePending
	} else if agreement.State != AgreementStatePending {
		return ProcessorAgreement{}, fmt.Errorf("%w: agreement %s is in state %q", ErrAgreementState, agreementID, agreement.State)
	}

	// The selected clause-set version must still be the current one.
	if agreement.ClauseSetVersion != g.currentVersion {
		return ProcessorAgreement{}, fmt.Errorf("%w: agreement %s references v%d but current is v%d",
			ErrClauseSetStale, agreementID, agreement.ClauseSetVersion, g.currentVersion)
	}
	clauseIDs := g.clauseSets[g.currentVersion]

	// Every mandatory attachment for the business scope must be present.
	required := g.cfg.RequiredAttachments[agreement.BusinessScope]
	present := make(map[string]struct{}, len(agreement.Attachments))
	for _, ref := range agreement.Attachments {
		present[ref.AttachmentID] = struct{}{}
	}
	missing := make([]string, 0)
	for _, requiredID := range required {
		if _, found := present[requiredID]; !found {
			missing = append(missing, requiredID)
		}
	}
	if len(missing) > 0 {
		return ProcessorAgreement{}, fmt.Errorf("%w: scope %q of agreement %s misses %v",
			ErrMissingAttachment, agreement.BusinessScope, agreementID, missing)
	}

	// Every attachment must reference a clause that exists in the selected set.
	clauseIndex := make(map[string]struct{}, len(clauseIDs))
	for _, clauseID := range clauseIDs {
		clauseIndex[clauseID] = struct{}{}
	}
	for _, ref := range agreement.Attachments {
		if _, exists := clauseIndex[ref.ClauseID]; !exists {
			return ProcessorAgreement{}, fmt.Errorf("%w: attachment %s of agreement %s references clause %q absent from clause set v%d",
				ErrUnknownClause, ref.AttachmentID, agreementID, ref.ClauseID, g.currentVersion)
		}
	}

	// Uniqueness invariant: at most one effective agreement per processor+scope.
	for _, otherID := range g.agreementOrder {
		other := g.agreements[otherID]
		if other.AgreementID == agreement.AgreementID {
			continue
		}
		if other.ProcessorID == agreement.ProcessorID &&
			other.BusinessScope == agreement.BusinessScope &&
			other.State == AgreementStateEffective {
			return ProcessorAgreement{}, fmt.Errorf("%w: processor %q scope %q already covered by effective agreement %s",
				ErrAgreementConflict, agreement.ProcessorID, agreement.BusinessScope, other.AgreementID)
		}
	}

	// All consistency checks passed: freeze the signing content and activate.
	signedAt := g.nowLocked()
	agreement.State = AgreementStateEffective
	agreement.SignedAt = signedAt
	agreement.FrozenClauseIDs = cloneStringSlice(clauseIDs)
	agreement.Attachments = cloneAttachments(agreement.Attachments)
	g.audit[agreementID] = append(g.audit[agreementID], AuditEntry{
		AgreementID: agreementID,
		Action:      "signed",
		At:          signedAt,
	})

	return cloneAgreement(agreement), nil
}

// findAdmissionAgreementLocked resolves the effective agreement that admits an
// activity for a processor and scope. It returns nil together with a
// human-readable blocking reason when no usable effective agreement exists.
// The caller must hold g.mu.
func (g *PrivacyProcessingAgreementGate) findAdmissionAgreementLocked(processorID, scope string, now time.Time) (*ProcessorAgreement, string) {
	matches := make([]*ProcessorAgreement, 0)
	for _, id := range g.agreementOrder {
		agreement := g.agreements[id]
		if agreement.ProcessorID == processorID && agreement.BusinessScope == scope {
			matches = append(matches, agreement)
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Sprintf("no agreement registered for processor %q and scope %q", processorID, scope)
	}

	// An effective agreement whose deadline has not yet passed admits the activity.
	for _, agreement := range matches {
		if agreement.State != AgreementStateEffective {
			continue
		}
		if !agreement.EffectiveUntil.IsZero() && !now.Before(agreement.EffectiveUntil) {
			// Deadline reached but the expiry scan has not run yet: do not admit.
			continue
		}
		return agreement, ""
	}

	// No usable effective agreement. Explain the block from the agreement that
	// most recently stopped governing this processor+scope: a terminated
	// (expired/revoked) signed agreement takes priority over an in-flight
	// draft/pending renewal, whose own state is reported only when no
	// terminated predecessor exists.
	var terminated *ProcessorAgreement
	for _, agreement := range matches {
		if agreement.State != AgreementStateExpired && agreement.State != AgreementStateRevoked {
			continue
		}
		if terminated == nil || agreement.TerminatedAt.After(terminated.TerminatedAt) ||
			(agreement.TerminatedAt.Equal(terminated.TerminatedAt) && agreement.AgreementID > terminated.AgreementID) {
			terminated = agreement
		}
	}
	if terminated != nil {
		if terminated.State == AgreementStateRevoked {
			return nil, fmt.Sprintf("agreement %s for processor %q scope %q was revoked at %s: %s",
				terminated.AgreementID, processorID, scope,
				terminated.TerminatedAt.Format(time.RFC3339), terminated.RevokeReason)
		}
		return nil, fmt.Sprintf("agreement %s for processor %q scope %q is expired (deadline %s, scan at %s)",
			terminated.AgreementID, processorID, scope,
			terminated.EffectiveUntil.Format(time.RFC3339), terminated.TerminatedAt.Format(time.RFC3339))
	}

	for _, agreement := range matches {
		if agreement.State == AgreementStateEffective {
			return nil, fmt.Sprintf("agreement %s for processor %q scope %q reached its effective-until deadline %s at clock %s",
				agreement.AgreementID, processorID, scope,
				agreement.EffectiveUntil.Format(time.RFC3339), now.Format(time.RFC3339))
		}
	}
	for i := len(matches) - 1; i >= 0; i-- {
		agreement := matches[i]
		switch agreement.State {
		case AgreementStatePending:
			return nil, fmt.Sprintf("agreement %s for processor %q scope %q is pending signature and is not effective",
				agreement.AgreementID, processorID, scope)
		case AgreementStateDraft:
			return nil, fmt.Sprintf("agreement %s for processor %q scope %q is still a draft and is not effective",
				agreement.AgreementID, processorID, scope)
		}
	}
	return nil, fmt.Sprintf("no effective agreement for processor %q scope %q", processorID, scope)
}

// AdmitActivity records one processing activity against the matching effective
// agreement. When no effective agreement exists the activity is still stored,
// in blocked state with an explicit reason; the returned error is nil so the
// caller can inspect the decision. Activity IDs are globally unique.
func (g *PrivacyProcessingAgreementGate) AdmitActivity(activityID, processorID, scope string) (ProcessingActivity, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.activities[activityID]; exists {
		return ProcessingActivity{}, fmt.Errorf("%w: %s", ErrActivityExists, activityID)
	}

	now := g.nowLocked()
	activity := &ProcessingActivity{
		ActivityID:    activityID,
		ProcessorID:   processorID,
		BusinessScope: scope,
		CreatedAt:     now,
	}
	if agreement, reason := g.findAdmissionAgreementLocked(processorID, scope, now); agreement != nil {
		activity.AgreementID = agreement.AgreementID
		activity.State = ActivityStateAdmitted
	} else {
		activity.State = ActivityStateBlocked
		activity.BlockReason = reason
	}

	g.activities[activityID] = activity
	g.activityOrder = append(g.activityOrder, activityID)
	return cloneActivity(activity), nil
}

// CompleteActivity finishes a previously admitted activity. Blocked activities
// are never completable; repeating completion on an already completed activity
// returns the completed record unchanged (idempotent).
func (g *PrivacyProcessingAgreementGate) CompleteActivity(activityID string) (ProcessingActivity, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	activity, ok := g.activities[activityID]
	if !ok {
		return ProcessingActivity{}, fmt.Errorf("%w: %s", ErrActivityNotFound, activityID)
	}
	switch activity.State {
	case ActivityStateCompleted:
		return cloneActivity(activity), nil
	case ActivityStateBlocked:
		return ProcessingActivity{}, fmt.Errorf("%w: activity %s is blocked: %s", ErrActivityBlocked, activityID, activity.BlockReason)
	case ActivityStateAdmitted:
		activity.State = ActivityStateCompleted
		activity.CompletedAt = g.nowLocked()
		return cloneActivity(activity), nil
	default:
		return ProcessingActivity{}, fmt.Errorf("%w: activity %s in state %q", ErrActivityBlocked, activityID, activity.State)
	}
}

// ExpireAgreements transitions every effective agreement whose effective-until
// instant is not later than now into expired state and returns the count.
func (g *PrivacyProcessingAgreementGate) ExpireAgreements(now time.Time) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	expired := 0
	for _, id := range g.agreementOrder {
		agreement := g.agreements[id]
		if agreement.State != AgreementStateEffective {
			continue
		}
		if agreement.EffectiveUntil.IsZero() || agreement.EffectiveUntil.After(now) {
			continue
		}
		agreement.State = AgreementStateExpired
		agreement.TerminatedAt = now
		expired++
	}
	return expired, nil
}

// Revoke terminates an effective agreement, keeps the reason and writes a
// revoked audit entry with the time. Only effective agreements can be revoked.
func (g *PrivacyProcessingAgreementGate) Revoke(agreementID, reason string) (ProcessorAgreement, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	agreement, ok := g.agreements[agreementID]
	if !ok {
		return ProcessorAgreement{}, fmt.Errorf("%w: %s", ErrAgreementNotFound, agreementID)
	}
	if agreement.State != AgreementStateEffective {
		return ProcessorAgreement{}, fmt.Errorf("%w: agreement %s is in state %q and cannot be revoked",
			ErrAgreementState, agreementID, agreement.State)
	}

	revokedAt := g.nowLocked()
	agreement.State = AgreementStateRevoked
	agreement.RevokeReason = reason
	agreement.TerminatedAt = revokedAt
	g.audit[agreementID] = append(g.audit[agreementID], AuditEntry{
		AgreementID: agreementID,
		Action:      "revoked",
		Reason:      reason,
		At:          revokedAt,
	})
	return cloneAgreement(agreement), nil
}

// AgreementState returns a copy of one agreement record.
func (g *PrivacyProcessingAgreementGate) AgreementState(agreementID string) (ProcessorAgreement, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	agreement, ok := g.agreements[agreementID]
	if !ok {
		return ProcessorAgreement{}, false
	}
	return cloneAgreement(agreement), true
}

// Activities returns the processing activities for one processor and scope in
// admission order.
func (g *PrivacyProcessingAgreementGate) Activities(processorID, scope string) []ProcessingActivity {
	g.mu.Lock()
	defer g.mu.Unlock()

	var result []ProcessingActivity
	for _, id := range g.activityOrder {
		activity := g.activities[id]
		if activity.ProcessorID == processorID && activity.BusinessScope == scope {
			result = append(result, cloneActivity(activity))
		}
	}
	return result
}

// AuditLog returns the lifecycle audit entries for one agreement in append order.
func (g *PrivacyProcessingAgreementGate) AuditLog(agreementID string) []AuditEntry {
	g.mu.Lock()
	defer g.mu.Unlock()

	entries := g.audit[agreementID]
	if len(entries) == 0 {
		return nil
	}
	result := make([]AuditEntry, len(entries))
	copy(result, entries)
	return result
}

// Snapshot serialises clause sets, agreements (including frozen lists),
// activities and audit entries together with the config and clock.
func (g *PrivacyProcessingAgreementGate) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := snapshotEnvelope{
		Magic:          snapshotMagic,
		Version:        snapshotVersion,
		Clock:          g.now,
		Config:         g.cfg,
		CurrentVersion: g.currentVersion,
		ClauseSets:     make(map[int][]string, len(g.clauseSets)),
		Audit:          make(map[string][]AuditEntry, len(g.audit)),
	}
	for version, clauseIDs := range g.clauseSets {
		snapshot.ClauseSets[version] = cloneStringSlice(clauseIDs)
	}
	for _, id := range g.agreementOrder {
		snapshot.Agreements = append(snapshot.Agreements, cloneAgreement(g.agreements[id]))
	}
	for agreementID, entries := range g.audit {
		copied := make([]AuditEntry, len(entries))
		copy(copied, entries)
		snapshot.Audit[agreementID] = copied
	}
	for _, id := range g.activityOrder {
		snapshot.Activities = append(snapshot.Activities, cloneActivity(g.activities[id]))
	}
	snapshot.ActivityOrder = cloneStringSlice(g.activityOrder)

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the gate content with a snapshot payload. The payload is
// fully decoded and validated and the replacement state is built before the
// receiver is touched, so a corrupt or foreign payload returns ErrBadSnapshot
// and leaves the existing content unchanged.
func (g *PrivacyProcessingAgreementGate) Restore(data []byte) error {
	var snapshot snapshotEnvelope
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return fmt.Errorf("%w: unrecognised snapshot envelope", ErrBadSnapshot)
	}

	clauseSets := make(map[int][]string, len(snapshot.ClauseSets))
	for version, clauseIDs := range snapshot.ClauseSets {
		clauseSets[version] = cloneStringSlice(clauseIDs)
	}

	agreements := make(map[string]*ProcessorAgreement, len(snapshot.Agreements))
	agreementOrder := make([]string, 0, len(snapshot.Agreements))
	for i := range snapshot.Agreements {
		record := snapshot.Agreements[i]
		if record.AgreementID == "" {
			return fmt.Errorf("%w: agreement with empty id", ErrBadSnapshot)
		}
		if _, duplicated := agreements[record.AgreementID]; duplicated {
			return fmt.Errorf("%w: duplicate agreement %s", ErrBadSnapshot, record.AgreementID)
		}
		copied := cloneAgreement(&record)
		agreements[copied.AgreementID] = &copied
		agreementOrder = append(agreementOrder, copied.AgreementID)
	}

	audit := make(map[string][]AuditEntry, len(snapshot.Audit))
	for agreementID, entries := range snapshot.Audit {
		copied := make([]AuditEntry, len(entries))
		copy(copied, entries)
		audit[agreementID] = copied
	}

	activities := make(map[string]*ProcessingActivity, len(snapshot.Activities))
	activityOrder := make([]string, 0, len(snapshot.Activities))
	for i := range snapshot.Activities {
		record := snapshot.Activities[i]
		if record.ActivityID == "" {
			return fmt.Errorf("%w: activity with empty id", ErrBadSnapshot)
		}
		if _, duplicated := activities[record.ActivityID]; duplicated {
			return fmt.Errorf("%w: duplicate activity %s", ErrBadSnapshot, record.ActivityID)
		}
		copied := cloneActivity(&record)
		activities[copied.ActivityID] = &copied
		activityOrder = append(activityOrder, copied.ActivityID)
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = snapshot.Config
	g.now = snapshot.Clock
	g.currentVersion = snapshot.CurrentVersion
	g.clauseSets = clauseSets
	g.agreements = agreements
	g.agreementOrder = agreementOrder
	g.audit = audit
	g.activities = activities
	g.activityOrder = activityOrder
	return nil
}
