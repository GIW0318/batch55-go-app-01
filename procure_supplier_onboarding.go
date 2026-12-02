package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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

// ProcureSupplierOnboarding governs supplier admission and qualification checks.
type ProcureSupplierOnboarding struct {
	cfg OnboardingConfig
}

// NewProcureSupplierOnboarding builds an empty onboarding desk.
func NewProcureSupplierOnboarding(cfg OnboardingConfig) *ProcureSupplierOnboarding {
	return &ProcureSupplierOnboarding{cfg: cfg}
}

// Config returns the category qualification requirements.
func (p *ProcureSupplierOnboarding) Config() OnboardingConfig {
	return p.cfg
}

// SetNow moves the onboarding clock.
func (p *ProcureSupplierOnboarding) SetNow(now time.Time) {
}

// Register opens a new supplier onboarding case.
func (p *ProcureSupplierOnboarding) Register(reg SupplierRegistration) (OnboardingCase, error) {
	return OnboardingCase{}, errNotImplemented
}

// SubmitQualification records one qualification document for a case.
func (p *ProcureSupplierOnboarding) SubmitQualification(supplierID, itemCode, docID string, validUntil time.Time) (OnboardingCase, error) {
	return OnboardingCase{}, errNotImplemented
}

// Validate checks every required qualification and advances the case.
func (p *ProcureSupplierOnboarding) Validate(supplierID string) (OnboardingCase, error) {
	return OnboardingCase{}, errNotImplemented
}

// ResolveDuplicate applies the duplicate supplier review decision.
func (p *ProcureSupplierOnboarding) ResolveDuplicate(supplierID, decision string) (OnboardingCase, error) {
	return OnboardingCase{}, errNotImplemented
}

// Activate enables an admitted supplier.
func (p *ProcureSupplierOnboarding) Activate(supplierID string) (Supplier, error) {
	return Supplier{}, errNotImplemented
}

// Suspend pauses an active supplier.
func (p *ProcureSupplierOnboarding) Suspend(supplierID, reason string) (Supplier, error) {
	return Supplier{}, errNotImplemented
}

// SweepExpired suspends active suppliers whose qualifications have expired.
func (p *ProcureSupplierOnboarding) SweepExpired(now time.Time) (int, error) {
	return 0, errNotImplemented
}

// CaseState returns a copy of the onboarding case.
func (p *ProcureSupplierOnboarding) CaseState(supplierID string) (OnboardingCase, bool) {
	return OnboardingCase{}, false
}

// SupplierState returns a copy of the supplier record.
func (p *ProcureSupplierOnboarding) SupplierState(supplierID string) (Supplier, bool) {
	return Supplier{}, false
}

// Qualifications returns the submitted qualification documents in item order.
func (p *ProcureSupplierOnboarding) Qualifications(supplierID string) []Qualification {
	return nil
}

// Snapshot serialises the onboarding desk for recovery.
func (p *ProcureSupplierOnboarding) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the onboarding desk content with a snapshot payload.
func (p *ProcureSupplierOnboarding) Restore(data []byte) error {
	return errNotImplemented
}
