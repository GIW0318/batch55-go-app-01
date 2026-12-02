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
	ErrInvalidSupplier      = errors.New("invalid supplier registration")
	ErrSupplierExists       = errors.New("supplier already exists")
	ErrSupplierNotFound     = errors.New("supplier not found")
	ErrCategoryUnknown      = errors.New("supplier category is not configured")
	ErrUnknownQualification = errors.New("qualification item is not required by category")
	ErrNotQualified         = errors.New("onboarding case is not qualified")
	ErrDuplicateReview      = errors.New("duplicate supplier review is pending")
	ErrDuplicateRejected    = errors.New("duplicate supplier review rejected the case")
	ErrInvalidDecision      = errors.New("invalid duplicate review decision")
	ErrCaseRejected         = errors.New("onboarding case is rejected")
	ErrSupplierState        = errors.New("supplier state does not allow the operation")
	ErrQualificationExpired = errors.New("a required qualification is missing or expired")
	ErrBadSnapshot          = errors.New("malformed onboarding snapshot")
)

// Onboarding case states.
const (
	CaseStateRegistered        = "registered"
	CaseStateScreening         = "screening"
	CaseStateDuplicateReview   = "duplicate_review"
	CaseStatePendingSupplement = "pending_supplement"
	CaseStateQualified         = "qualified"
	CaseStateRejected          = "rejected"
)

// Supplier states.
const (
	SupplierStatePotential = "potential"
	SupplierStateActive    = "active"
	SupplierStateSuspended = "suspended"
)

// Duplicate review states.
const (
	DuplicateStatePending  = "pending"
	DuplicateStateKept     = "kept"
	DuplicateStateRejected = "rejected"
)

// Qualification states.
const (
	QualificationStateActive  = "active"
	QualificationStateExpired = "expired"
)

// OnboardingConfig lists the required qualification items per category.
type OnboardingConfig struct {
	RequiredByCategory map[string][]string
	MaxResubmits       int
}

// SupplierRegistration is the request to open an onboarding case.
type SupplierRegistration struct {
	SupplierID  string
	Name        string
	Category    string
	LegalEntity string
	BankAccount string
}

// Qualification is one submitted qualification document.
type Qualification struct {
	ItemCode    string
	DocID       string
	ValidUntil  time.Time
	SubmittedAt time.Time
	State       string
}

// DuplicateReview records a legal-entity or bank-account match.
type DuplicateReview struct {
	MatchedSupplierID string
	MatchedOn         string
	State             string
	ResolvedAt        time.Time
}

// OnboardingCase is the supplier admission file.
type OnboardingCase struct {
	SupplierID     string
	Name           string
	Category       string
	LegalEntity    string
	BankAccount    string
	State          string
	Attempts       int
	Duplicate      DuplicateReview
	HasDuplicate   bool
	Qualifications []Qualification
	RegisteredAt   time.Time
	QualifiedAt    time.Time
	RejectedAt     time.Time
}

// Supplier is the admitted supplier record.
type Supplier struct {
	SupplierID    string
	Category      string
	State         string
	ActivatedAt   time.Time
	SuspendedAt   time.Time
	SuspendReason string
}

const (
	snapshotFormat      = "gsb/batch55-go-app-procure-10/onboarding-snapshot"
	snapshotVersion     = 1
	defaultMaxResubmits = 3
)

// snapshotPayload is the serialised desk. Every state that the admission chain
// must survive a recovery is stored: cases and their qualifications, duplicate
// reviews, supplement counters and supplier records.
type snapshotPayload struct {
	Format    string                    `json:"format"`
	Version   int                       `json:"version"`
	Now       time.Time                 `json:"now"`
	Cases     map[string]OnboardingCase `json:"cases"`
	Suppliers map[string]Supplier       `json:"suppliers"`
}

// ProcureSupplierOnboarding governs supplier admission and qualification checks.
//
// All mutable chain state is guarded by a single mutex: qualification
// replacement, supplement counting, validation, duplicate adjudication and
// activation happen inside one critical section so the chain is serialised and
// concurrent activations can only have one winner.
type ProcureSupplierOnboarding struct {
	cfg       OnboardingConfig
	now       time.Time
	mu        sync.Mutex
	cases     map[string]*OnboardingCase
	suppliers map[string]*Supplier
}

// NewProcureSupplierOnboarding builds an empty onboarding desk.
func NewProcureSupplierOnboarding(cfg OnboardingConfig) *ProcureSupplierOnboarding {
	return &ProcureSupplierOnboarding{
		cfg:       cfg,
		now:       time.Now(),
		cases:     make(map[string]*OnboardingCase),
		suppliers: make(map[string]*Supplier),
	}
}

// Config returns the category qualification requirements.
func (p *ProcureSupplierOnboarding) Config() OnboardingConfig {
	return p.cfg
}

// SetNow moves the onboarding clock.
func (p *ProcureSupplierOnboarding) SetNow(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = now
}

func (p *ProcureSupplierOnboarding) ensureLocked() {
	if p.cases == nil {
		p.cases = make(map[string]*OnboardingCase)
	}
	if p.suppliers == nil {
		p.suppliers = make(map[string]*Supplier)
	}
}

func (p *ProcureSupplierOnboarding) clockLocked() time.Time {
	if p.now.IsZero() {
		return time.Now()
	}
	return p.now
}

func (p *ProcureSupplierOnboarding) maxResubmitsLocked() int {
	if p.cfg.MaxResubmits > 0 {
		return p.cfg.MaxResubmits
	}
	return defaultMaxResubmits
}

func cloneQualifications(in []Qualification) []Qualification {
	out := make([]Qualification, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].ItemCode < out[j].ItemCode
	})
	return out
}

func cloneCase(c *OnboardingCase) OnboardingCase {
	if c == nil {
		return OnboardingCase{}
	}
	cp := *c
	cp.Qualifications = cloneQualifications(c.Qualifications)
	return cp
}

func cloneSupplier(s *Supplier) Supplier {
	if s == nil {
		return Supplier{}
	}
	return *s
}

func sortQualifications(q []Qualification) {
	sort.SliceStable(q, func(i, j int) bool {
		return q[i].ItemCode < q[j].ItemCode
	})
}

func qualificationStateAt(validUntil, now time.Time) string {
	if validUntil.Before(now) {
		return QualificationStateExpired
	}
	return QualificationStateActive
}

func itemRequired(items []string, code string) bool {
	for _, item := range items {
		if item == code {
			return true
		}
	}
	return false
}

// evaluateLocked checks the current qualification records of one case at the
// given moment. It returns the sorted codes of required items that are missing
// or expired and refreshes the persisted qualification state flags.
func (p *ProcureSupplierOnboarding) evaluateLocked(c *OnboardingCase, now time.Time) (missing []string, expired []string) {
	byCode := make(map[string]Qualification, len(c.Qualifications))
	for _, q := range c.Qualifications {
		byCode[q.ItemCode] = q
	}
	for _, code := range p.cfg.RequiredByCategory[c.Category] {
		q, ok := byCode[code]
		if !ok {
			missing = append(missing, code)
			continue
		}
		if q.ValidUntil.Before(now) {
			expired = append(expired, code)
		}
	}
	sort.Strings(missing)
	sort.Strings(expired)
	for i := range c.Qualifications {
		if c.Qualifications[i].ValidUntil.Before(now) {
			c.Qualifications[i].State = QualificationStateExpired
		} else {
			c.Qualifications[i].State = QualificationStateActive
		}
	}
	return missing, expired
}

func sweepReasonLocked(c *OnboardingCase, missing, expired []string, at time.Time) string {
	byCode := make(map[string]Qualification, len(c.Qualifications))
	for _, q := range c.Qualifications {
		byCode[q.ItemCode] = q
	}
	problems := make([]string, 0, len(missing)+len(expired))
	for _, code := range missing {
		problems = append(problems, "missing required qualification "+code)
	}
	for _, code := range expired {
		problems = append(problems, fmt.Sprintf("expired qualification %s (valid until %s)",
			code, byCode[code].ValidUntil.UTC().Format(time.RFC3339)))
	}
	return fmt.Sprintf("compliance sweep at %s suspended supplier: %s",
		at.UTC().Format(time.RFC3339), strings.Join(problems, "; "))
}

// findDuplicateLocked compares the registration against every existing case by
// legal entity first and bank account second. Legal-entity matches take
// precedence when both dimensions hit.
func (p *ProcureSupplierOnboarding) findDuplicateLocked(legalEntity, bankAccount string) (matchedID string, matchedOn string) {
	ids := make([]string, 0, len(p.cases))
	for id := range p.cases {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		c := p.cases[id]
		if legalEntity != "" && c.LegalEntity == legalEntity {
			return id, "legal_entity"
		}
	}
	for _, id := range ids {
		c := p.cases[id]
		if bankAccount != "" && c.BankAccount == bankAccount {
			return id, "bank_account"
		}
	}
	return "", ""
}

// Register opens a new supplier onboarding case.
func (p *ProcureSupplierOnboarding) Register(reg SupplierRegistration) (OnboardingCase, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	if reg.SupplierID == "" || reg.Name == "" || reg.Category == "" ||
		reg.LegalEntity == "" || reg.BankAccount == "" {
		return OnboardingCase{}, ErrInvalidSupplier
	}
	if _, ok := p.cfg.RequiredByCategory[reg.Category]; !ok {
		return OnboardingCase{}, ErrCategoryUnknown
	}
	if _, exists := p.cases[reg.SupplierID]; exists {
		return OnboardingCase{}, ErrSupplierExists
	}

	now := p.clockLocked()
	c := &OnboardingCase{
		SupplierID:     reg.SupplierID,
		Name:           reg.Name,
		Category:       reg.Category,
		LegalEntity:    reg.LegalEntity,
		BankAccount:    reg.BankAccount,
		State:          CaseStateScreening,
		Qualifications: []Qualification{},
		RegisteredAt:   now,
	}

	if matchedID, matchedOn := p.findDuplicateLocked(reg.LegalEntity, reg.BankAccount); matchedID != "" {
		c.HasDuplicate = true
		c.State = CaseStateDuplicateReview
		c.Duplicate = DuplicateReview{
			MatchedSupplierID: matchedID,
			MatchedOn:         matchedOn,
			State:             DuplicateStatePending,
		}
	}

	p.cases[reg.SupplierID] = c
	p.suppliers[reg.SupplierID] = &Supplier{
		SupplierID: reg.SupplierID,
		Category:   reg.Category,
		State:      SupplierStatePotential,
	}
	return cloneCase(c), nil
}

// SubmitQualification records one qualification document for a case. The same
// item keeps a single current record: submitting the same document is an
// idempotent no-op (no supplement count is touched); a new document replaces
// the old one and records the replacement moment, so validation never reads
// stale qualifications.
func (p *ProcureSupplierOnboarding) SubmitQualification(supplierID, itemCode, docID string, validUntil time.Time) (OnboardingCase, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	c := p.cases[supplierID]
	if c == nil {
		return OnboardingCase{}, ErrSupplierNotFound
	}
	required := p.cfg.RequiredByCategory[c.Category]
	if !itemRequired(required, itemCode) {
		return cloneCase(c), ErrUnknownQualification
	}

	now := p.clockLocked()
	for i := range c.Qualifications {
		q := &c.Qualifications[i]
		if q.ItemCode != itemCode {
			continue
		}
		if q.DocID == docID {
			return cloneCase(c), nil
		}
		q.DocID = docID
		q.ValidUntil = validUntil
		q.SubmittedAt = now
		q.State = qualificationStateAt(validUntil, now)
		return cloneCase(c), nil
	}

	c.Qualifications = append(c.Qualifications, Qualification{
		ItemCode:    itemCode,
		DocID:       docID,
		ValidUntil:  validUntil,
		SubmittedAt: now,
		State:       qualificationStateAt(validUntil, now),
	})
	sortQualifications(c.Qualifications)
	return cloneCase(c), nil
}

// Validate checks every required qualification and advances the case. A failed
// check parks the case in pending_supplement and consumes one supplement round;
// once the configured limit is reached the case is rejected. Validation only
// decides the admission case; it never changes the supplier record state.
func (p *ProcureSupplierOnboarding) Validate(supplierID string) (OnboardingCase, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	c := p.cases[supplierID]
	if c == nil {
		return OnboardingCase{}, ErrSupplierNotFound
	}
	if c.State == CaseStateDuplicateReview {
		return cloneCase(c), ErrDuplicateReview
	}
	if c.State == CaseStateRejected {
		return cloneCase(c), nil
	}

	now := p.clockLocked()
	missing, expired := p.evaluateLocked(c, now)
	if len(missing) == 0 && len(expired) == 0 {
		if c.State != CaseStateQualified {
			c.State = CaseStateQualified
			c.QualifiedAt = now
		}
		return cloneCase(c), nil
	}

	c.Attempts++
	if c.Attempts >= p.maxResubmitsLocked() {
		c.State = CaseStateRejected
		c.RejectedAt = now
	} else {
		c.State = CaseStatePendingSupplement
	}
	return cloneCase(c), nil
}

// ResolveDuplicate applies the keep/reject decision of a pending duplicate
// review. Re-adjudicating an already resolved review or passing an unknown
// decision returns ErrInvalidDecision without changing the record.
func (p *ProcureSupplierOnboarding) ResolveDuplicate(supplierID, decision string) (OnboardingCase, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	c := p.cases[supplierID]
	if c == nil {
		return OnboardingCase{}, ErrSupplierNotFound
	}
	if !c.HasDuplicate || c.Duplicate.State != DuplicateStatePending {
		return cloneCase(c), ErrInvalidDecision
	}

	now := p.clockLocked()
	switch decision {
	case "keep":
		c.Duplicate.State = DuplicateStateKept
		c.Duplicate.ResolvedAt = now
		c.State = CaseStateScreening
	case "reject":
		c.Duplicate.State = DuplicateStateRejected
		c.Duplicate.ResolvedAt = now
		c.State = CaseStateRejected
		c.RejectedAt = now
	default:
		return cloneCase(c), ErrInvalidDecision
	}
	return cloneCase(c), nil
}

// Activate enables an admitted supplier. The qualified-case precondition and a
// fresh full re-validation of every required qualification happen in the same
// critical section and the same submission as the state transition, so an
// expired document always blocks activation and rolls the case back to
// pending_supplement. A suspended supplier must pass this fresh check again;
// the pre-suspension qualified conclusion is never reused.
func (p *ProcureSupplierOnboarding) Activate(supplierID string) (Supplier, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	c := p.cases[supplierID]
	if c == nil {
		return Supplier{}, ErrSupplierNotFound
	}
	if c.State == CaseStateDuplicateReview ||
		(c.HasDuplicate && c.Duplicate.State == DuplicateStatePending) {
		return Supplier{}, ErrDuplicateReview
	}
	if c.State == CaseStateRejected {
		return Supplier{}, ErrCaseRejected
	}

	s := p.suppliers[supplierID]
	if s == nil {
		s = &Supplier{SupplierID: supplierID, Category: c.Category}
		p.suppliers[supplierID] = s
	}
	if s.State == SupplierStateActive {
		// Serialised critical section means concurrent activations reach here
		// one at a time; the first wins and every later attempt is rejected.
		return cloneSupplier(s), ErrSupplierState
	}

	now := p.clockLocked()
	missing, expired := p.evaluateLocked(c, now)
	if len(missing) > 0 || len(expired) > 0 {
		c.State = CaseStatePendingSupplement
		return Supplier{}, ErrNotQualified
	}
	if c.State != CaseStateQualified {
		return Supplier{}, ErrNotQualified
	}

	s.State = SupplierStateActive
	s.ActivatedAt = now
	return cloneSupplier(s), nil
}

// Suspend pauses an active supplier and retains the reason and moment.
func (p *ProcureSupplierOnboarding) Suspend(supplierID, reason string) (Supplier, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	s := p.suppliers[supplierID]
	if s == nil {
		return Supplier{}, ErrSupplierNotFound
	}
	if s.State != SupplierStateActive {
		return cloneSupplier(s), ErrSupplierState
	}

	s.State = SupplierStateSuspended
	s.SuspendedAt = p.clockLocked()
	s.SuspendReason = reason
	return cloneSupplier(s), nil
}

// SweepExpired suspends active suppliers whose required qualifications are
// missing or expired at the supplied moment and returns how many were paused.
func (p *ProcureSupplierOnboarding) SweepExpired(now time.Time) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	ids := make([]string, 0, len(p.suppliers))
	for id, s := range p.suppliers {
		if s.State == SupplierStateActive {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	suspended := 0
	for _, id := range ids {
		s := p.suppliers[id]
		c := p.cases[id]
		if c == nil {
			continue
		}
		missing, expired := p.evaluateLocked(c, now)
		if len(missing) == 0 && len(expired) == 0 {
			continue
		}
		s.State = SupplierStateSuspended
		s.SuspendedAt = now
		s.SuspendReason = sweepReasonLocked(c, missing, expired, now)
		suspended++
	}
	return suspended, nil
}

// CaseState returns a copy of the onboarding case.
func (p *ProcureSupplierOnboarding) CaseState(supplierID string) (OnboardingCase, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	c, ok := p.cases[supplierID]
	if !ok {
		return OnboardingCase{}, false
	}
	return cloneCase(c), true
}

// SupplierState returns a copy of the supplier record.
func (p *ProcureSupplierOnboarding) SupplierState(supplierID string) (Supplier, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	s, ok := p.suppliers[supplierID]
	if !ok {
		return Supplier{}, false
	}
	return cloneSupplier(s), true
}

// Qualifications returns the submitted qualification documents sorted by item
// code; the returned slice is a copy and the call never changes state.
func (p *ProcureSupplierOnboarding) Qualifications(supplierID string) []Qualification {
	p.mu.Lock()
	defer p.mu.Unlock()

	c, ok := p.cases[supplierID]
	if !ok {
		return nil
	}
	return cloneQualifications(c.Qualifications)
}

// Snapshot serialises the onboarding desk for recovery.
func (p *ProcureSupplierOnboarding) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	payload := snapshotPayload{
		Format:    snapshotFormat,
		Version:   snapshotVersion,
		Now:       p.now,
		Cases:     make(map[string]OnboardingCase, len(p.cases)),
		Suppliers: make(map[string]Supplier, len(p.suppliers)),
	}
	for id, c := range p.cases {
		payload.Cases[id] = cloneCase(c)
	}
	for id, s := range p.suppliers {
		payload.Suppliers[id] = cloneSupplier(s)
	}
	return json.Marshal(payload)
}

// Restore replaces the desk content with a snapshot payload. The payload is
// fully decoded and validated into fresh maps before the live state is
// swapped, so a corrupt payload returns ErrBadSnapshot and leaves the existing
// content untouched.
func (p *ProcureSupplierOnboarding) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != snapshotFormat || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	nextCases := make(map[string]*OnboardingCase, len(payload.Cases))
	for id, c := range payload.Cases {
		cc := c
		cc.Qualifications = cloneQualifications(c.Qualifications)
		if cc.SupplierID == "" {
			cc.SupplierID = id
		}
		if cc.SupplierID == "" {
			return ErrBadSnapshot
		}
		nextCases[cc.SupplierID] = &cc
	}
	nextSuppliers := make(map[string]*Supplier, len(payload.Suppliers))
	for id, s := range payload.Suppliers {
		ss := s
		if ss.SupplierID == "" {
			ss.SupplierID = id
		}
		if ss.SupplierID == "" {
			return ErrBadSnapshot
		}
		nextSuppliers[ss.SupplierID] = &ss
	}

	p.mu.Lock()
	p.cases = nextCases
	p.suppliers = nextSuppliers
	if !payload.Now.IsZero() {
		p.now = payload.Now
	}
	p.mu.Unlock()
	return nil
}
