package task

import (
	"errors"
	"time"
)

var (
	ErrNotImplemented        = errors.New("privacy_assessment_gate: not implemented")
	ErrInvalidArgument       = errors.New("privacy_assessment_gate: invalid argument")
	ErrActivityExists        = errors.New("privacy_assessment_gate: processing activity already exists")
	ErrActivityNotFound      = errors.New("privacy_assessment_gate: processing activity not found")
	ErrActivityInactive      = errors.New("privacy_assessment_gate: processing activity is inactive")
	ErrChangeExists          = errors.New("privacy_assessment_gate: change request already exists")
	ErrChangeNotFound        = errors.New("privacy_assessment_gate: change request not found")
	ErrCategoryUnknown       = errors.New("privacy_assessment_gate: data category is not registered on the activity")
	ErrAssessmentNotFound    = errors.New("privacy_assessment_gate: assessment not found")
	ErrAssessmentConcluded   = errors.New("privacy_assessment_gate: assessment already concluded")
	ErrAssessmentPending     = errors.New("privacy_assessment_gate: assessment has no conclusion")
	ErrAssessmentNotApproved = errors.New("privacy_assessment_gate: assessment did not approve the category")
	ErrAssessmentExpired     = errors.New("privacy_assessment_gate: assessment has expired")
)

type ChangeStatus string

const (
	ChangeDraft              ChangeStatus = "draft"
	ChangePartiallyEffective ChangeStatus = "partially_effective"
	ChangeFullyEffective     ChangeStatus = "fully_effective"
	ChangeRejected           ChangeStatus = "rejected"
)

type CategoryStatus string

const (
	CategoryPending   CategoryStatus = "pending_assessment"
	CategoryApproved  CategoryStatus = "approved"
	CategoryEffective CategoryStatus = "effective"
	CategoryExpired   CategoryStatus = "expired"
)

type AssessmentStatus string

const (
	AssessmentInProgress AssessmentStatus = "in_progress"
	AssessmentConcluded  AssessmentStatus = "concluded"
	AssessmentExpired    AssessmentStatus = "expired"
)

type Assessment struct {
	ID          string
	ChangeID    string
	ActivityID  string
	Category    string
	Version     int
	Status      AssessmentStatus
	Approved    bool
	ValidUntil  time.Time
	ConcludedAt time.Time
}

type CategoryState struct {
	ActivityID        string
	Category          string
	Purpose           string
	PreviousPurpose   string
	Status            CategoryStatus
	AssessmentID      string
	AssessmentVersion int
	EffectiveAt       time.Time
}

type Change struct {
	ID         string
	ActivityID string
	Categories []string
	NewPurpose string
	Status     ChangeStatus
	CreatedAt  time.Time
}

type LedgerEntry struct {
	At           time.Time
	Action       string
	ActivityID   string
	ChangeID     string
	Category     string
	AssessmentID string
	Detail       string
}

type PrivacyAssessmentGate struct {
	activities  map[string]map[string]string
	activityUse map[string]bool
	changes     map[string]*Change
	assessments map[string]*Assessment
	byCategory  map[string]map[string][]*Assessment
	categories  map[string]map[string]*CategoryState
	ledger      []LedgerEntry
}

func NewPrivacyAssessmentGate() *PrivacyAssessmentGate {
	return &PrivacyAssessmentGate{
		activities:  make(map[string]map[string]string),
		activityUse: make(map[string]bool),
		changes:     make(map[string]*Change),
		assessments: make(map[string]*Assessment),
		byCategory:  make(map[string]map[string][]*Assessment),
		categories:  make(map[string]map[string]*CategoryState),
	}
}

func (g *PrivacyAssessmentGate) RegisterActivity(activityID string, baseline map[string]string) error {
	return ErrNotImplemented
}

func (g *PrivacyAssessmentGate) SubmitChange(changeID, activityID string, categories []string, newPurpose string, now time.Time) error {
	return ErrNotImplemented
}

func (g *PrivacyAssessmentGate) OpenAssessment(changeID, category string, now time.Time) (string, error) {
	return "", ErrNotImplemented
}

func (g *PrivacyAssessmentGate) SubmitConclusion(assessmentID string, approved bool, validUntil, now time.Time) error {
	return ErrNotImplemented
}

func (g *PrivacyAssessmentGate) ReleaseCategory(changeID, category string, now time.Time) error {
	return ErrNotImplemented
}

func (g *PrivacyAssessmentGate) CategorySnapshot(activityID, category string) (CategoryState, error) {
	return CategoryState{}, ErrNotImplemented
}

func (g *PrivacyAssessmentGate) MarkAssessmentExpired(assessmentID string, now time.Time) error {
	return ErrNotImplemented
}

func (g *PrivacyAssessmentGate) DeactivateActivity(activityID string) error {
	return ErrNotImplemented
}

func (g *PrivacyAssessmentGate) ChangeStatus(changeID string) (ChangeStatus, error) {
	return "", ErrNotImplemented
}

func (g *PrivacyAssessmentGate) ExportLedger() []LedgerEntry {
	return nil
}

func (g *PrivacyAssessmentGate) AssessmentInfo(assessmentID string) (Assessment, error) {
	return Assessment{}, ErrNotImplemented
}

func (g *PrivacyAssessmentGate) AssessmentsFor(changeID string) []Assessment {
	return nil
}
