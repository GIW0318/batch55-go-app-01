package task

import (
	"errors"
	"sync"
	"time"
)

// Exported sentinel errors reported by ProjectRiskRegister.
var (
	ErrInvalidArgument         = errors.New("project risk register: invalid argument")
	ErrRiskNotFound            = errors.New("project risk register: risk not found")
	ErrInvalidGrade            = errors.New("project risk register: probability or impact out of range")
	ErrRiskState               = errors.New("project risk register: invalid risk state transition")
	ErrRiskFrozen              = errors.New("project risk register: risk grades are frozen")
	ErrAlreadyTriggered        = errors.New("project risk register: risk already triggered")
	ErrEventKeyConflict        = errors.New("project risk register: trigger event key already used")
	ErrResidualSignoffRequired = errors.New("project risk register: residual risk signoff required")
	ErrRiskClosed              = errors.New("project risk register: risk already closed")
	ErrTaskNotFound            = errors.New("project risk register: linked task not found")
)

var errNotImplemented = errors.New("project risk register: not implemented")

// Risk states.
const (
	RiskStatusIdentified = "identified"
	RiskStatusAssessed   = "assessed"
	RiskStatusMonitoring = "monitoring"
	RiskStatusTriggered  = "triggered"
	RiskStatusClosed     = "closed"
	RiskStatusAccepted   = "accepted"
)

// Blocking case states.
const (
	CaseStatusOpen     = "open"
	CaseStatusResolved = "resolved"
)

// Exposure levels derived from the probability times impact score.
const (
	LevelLow      = "low"
	LevelMedium   = "medium"
	LevelHigh     = "high"
	LevelCritical = "critical"
)

// RiskRegistration is the request used to open a risk record.
type RiskRegistration struct {
	ID        string
	Title     string
	Owner     string
	ProjectID string
	CreatedAt time.Time
}

// RiskRecord is the current view of one registered risk.
type RiskRecord struct {
	ID          string
	Title       string
	Owner       string
	ProjectID   string
	Status      string
	Probability int
	Impact      int
	Exposure    int
	Level       string
	TriggeredAt time.Time
	ClosedAt    time.Time
	Tasks       []string
}

// ExposureSnapshot is one immutable grade version of a risk.
type ExposureSnapshot struct {
	RiskID      string
	Version     int
	Probability int
	Impact      int
	Exposure    int
	Level       string
	Reason      string
	At          time.Time
}

// BlockingCase is opened once when a risk is triggered.
type BlockingCase struct {
	ID         string
	RiskID     string
	EventKey   string
	Status     string
	Exposure   int
	OpenedAt   time.Time
	ResolvedAt time.Time
}

// RiskEvent records one state change in order.
type RiskEvent struct {
	Seq    int
	RiskID string
	Kind   string
	Detail string
	At     time.Time
}

// ProjectRiskRegister owns risk records, exposure snapshots and blocking cases.
type ProjectRiskRegister struct {
	mu        sync.Mutex
	risks     map[string]*RiskRecord
	snaps     map[string][]ExposureSnapshot
	cases     map[string]*BlockingCase
	caseByKey map[string]string
	events    []RiskEvent
	seq       int
}

// NewProjectRiskRegister builds an empty risk register.
func NewProjectRiskRegister() *ProjectRiskRegister {
	return &ProjectRiskRegister{
		risks:     make(map[string]*RiskRecord),
		snaps:     make(map[string][]ExposureSnapshot),
		cases:     make(map[string]*BlockingCase),
		caseByKey: make(map[string]string),
	}
}

// RegisterRisk opens a new risk in the identified state.
func (r *ProjectRiskRegister) RegisterRisk(reg RiskRegistration) (RiskRecord, error) {
	return RiskRecord{}, errNotImplemented
}

// Risk returns the current record for a risk.
func (r *ProjectRiskRegister) Risk(riskID string) (RiskRecord, error) {
	return RiskRecord{}, errNotImplemented
}

// Assess records probability and impact and appends an exposure snapshot.
func (r *ProjectRiskRegister) Assess(riskID string, probability, impact int) (ExposureSnapshot, error) {
	return ExposureSnapshot{}, errNotImplemented
}

// LinkTask attaches a task to a risk.
func (r *ProjectRiskRegister) LinkTask(riskID, taskID string) error {
	return errNotImplemented
}

// AdvanceToMonitoring moves an assessed risk into monitoring.
func (r *ProjectRiskRegister) AdvanceToMonitoring(riskID string) error {
	return errNotImplemented
}

// Trigger opens a blocking case and freezes the current exposure.
func (r *ProjectRiskRegister) Trigger(riskID, eventKey string) (BlockingCase, error) {
	return BlockingCase{}, errNotImplemented
}

// ResolveCase closes the blocking case while the risk stays triggered.
func (r *ProjectRiskRegister) ResolveCase(riskID string) error {
	return errNotImplemented
}

// Close closes a triggered risk after residual risk signoff.
func (r *ProjectRiskRegister) Close(riskID, signer string) error {
	return errNotImplemented
}

// Accept accepts a triggered risk after residual risk signoff.
func (r *ProjectRiskRegister) Accept(riskID, signer string) error {
	return errNotImplemented
}

// Exposure returns the current exposure score.
func (r *ProjectRiskRegister) Exposure(riskID string) (int, error) {
	return 0, errNotImplemented
}

// Level returns the current exposure level.
func (r *ProjectRiskRegister) Level(riskID string) (string, error) {
	return "", errNotImplemented
}

// Snapshots returns the exposure snapshot chain in version order.
func (r *ProjectRiskRegister) Snapshots(riskID string) ([]ExposureSnapshot, error) {
	return nil, errNotImplemented
}

// BlockingCaseOf returns the blocking case opened for a risk.
func (r *ProjectRiskRegister) BlockingCaseOf(riskID string) (BlockingCase, bool, error) {
	return BlockingCase{}, false, errNotImplemented
}

// BlockingCases returns all blocking cases in creation order.
func (r *ProjectRiskRegister) BlockingCases() []BlockingCase {
	return nil
}

// Events returns the state change log for a risk.
func (r *ProjectRiskRegister) Events(riskID string) ([]RiskEvent, error) {
	return nil, errNotImplemented
}

// CancelTask removes a task link from every risk without changing risk state.
func (r *ProjectRiskRegister) CancelTask(taskID string) ([]string, error) {
	return nil, errNotImplemented
}

// Export serializes the register state.
func (r *ProjectRiskRegister) Export() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the register state from an exported snapshot.
func (r *ProjectRiskRegister) Restore(data []byte) error {
	return errNotImplemented
}
