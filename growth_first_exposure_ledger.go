package task

import "errors"

// 首曝归因账与分配预留的错误码。
var (
	ErrNotImplemented        = errors.New("not implemented")
	ErrAssignmentNotFound    = errors.New("assignment not found")
	ErrAssignmentNotReserved = errors.New("assignment not reserved")
	ErrAssignmentExists      = errors.New("assignment already exists")
	ErrVariantMismatch       = errors.New("variant mismatch")
	ErrExperimentEnded       = errors.New("experiment ended")
	ErrLockNotFound          = errors.New("exposure lock not found")
	ErrAssignmentLocked      = errors.New("assignment already locked")
)

// 分配状态。
const (
	AssignmentReserved  = "reserved"
	AssignmentLocked    = "locked"
	AssignmentReclaimed = "reclaimed"
	AssignmentExpired   = "expired"
)

// 曝光事件状态。
const (
	ExposureValid           = "valid"
	ExposureDuplicate       = "duplicate"
	ExposureVariantConflict = "variant_conflict"
	ExposureLate            = "late"
)

// 实验状态。
const (
	ExperimentRunning = "running"
	ExperimentEnded   = "ended"
)

// Assignment 是一条分配预留。
type Assignment struct {
	ID           string
	ExperimentID string
	UserID       string
	Variant      string
	ReservedAt   int64
	ExpiresAt    int64
	Status       string
}

// ExposureEvent 是一条曝光事件。
type ExposureEvent struct {
	ExperimentID string
	UserID       string
	Variant      string
	AssignmentID string
	ExposureID   string
	At           int64
}

// Lock 是唯一曝光锁。
type Lock struct {
	ExperimentID string
	UserID       string
	Variant      string
	ExposureID   string
	At           int64
}

// ExposureResult 是曝光记账结果。
type ExposureResult struct {
	Status    string
	Lock      Lock
	Duplicate bool
}

// ConflictRecord 是异变体曝光冲突记录。
type ConflictRecord struct {
	ExperimentID       string
	UserID             string
	FirstVariant       string
	ConflictingVariant string
	ExposureID         string
	At                 int64
}

// LateRecord 是迟到曝光记录。
type LateRecord struct {
	ExperimentID string
	UserID       string
	Variant      string
	ExposureID   string
	At           int64
}

// ReclaimResult 是未曝光预留回收结果。
type ReclaimResult struct {
	Reclaimed int
	Users     []string
}

// Attribution 是分析侧读取的归因解释。
type Attribution struct {
	ExperimentID string
	UserID       string
	Variant      string
	Locked       bool
	ExposureID   string
	Conflicts    []ConflictRecord
	Late         []LateRecord
}

// LedgerSnapshot 是首曝归因账快照。
type LedgerSnapshot struct {
	Assignments []Assignment
	Locks       []Lock
	Conflicts   []ConflictRecord
	Late        []LateRecord
}

// GrowthFirstExposureLedger 管理分配预留与首曝归因账。
type GrowthFirstExposureLedger struct {
	reclaimDays     int
	lateWindowHours int
}

// NewGrowthFirstExposureLedger 创建首曝归因账。
func NewGrowthFirstExposureLedger(reclaimDays, lateWindowHours int) *GrowthFirstExposureLedger {
	return &GrowthFirstExposureLedger{reclaimDays: reclaimDays, lateWindowHours: lateWindowHours}
}

// ReserveAssignment 写入一条分配预留。
func (g *GrowthFirstExposureLedger) ReserveAssignment(experimentID, userID, variant string, at int64) (Assignment, error) {
	return Assignment{}, ErrNotImplemented
}

// RecordExposure 校验并记录一次曝光。
func (g *GrowthFirstExposureLedger) RecordExposure(event ExposureEvent) (ExposureResult, error) {
	return ExposureResult{}, ErrNotImplemented
}

// LockFirstExposure 写入唯一曝光锁。
func (g *GrowthFirstExposureLedger) LockFirstExposure(event ExposureEvent) (Lock, error) {
	return Lock{}, ErrNotImplemented
}

// ReclaimUnexposed 回收未曝光预留。
func (g *GrowthFirstExposureLedger) ReclaimUnexposed(experimentID string, at int64) (ReclaimResult, error) {
	return ReclaimResult{}, ErrNotImplemented
}

// RecordConflictExposure 记录异变体冲突曝光。
func (g *GrowthFirstExposureLedger) RecordConflictExposure(event ExposureEvent) (ConflictRecord, error) {
	return ConflictRecord{}, ErrNotImplemented
}

// MarkLateExposure 记录实验结束后的迟到曝光。
func (g *GrowthFirstExposureLedger) MarkLateExposure(event ExposureEvent) (LateRecord, error) {
	return LateRecord{}, ErrNotImplemented
}

// SnapshotLedger 返回归因账快照。
func (g *GrowthFirstExposureLedger) SnapshotLedger() LedgerSnapshot {
	return LedgerSnapshot{}
}

// ExplainAttribution 解释一个用户在实验中的归因。
func (g *GrowthFirstExposureLedger) ExplainAttribution(experimentID, userID string) (Attribution, error) {
	return Attribution{}, ErrNotImplemented
}

// AnalysisQueue 返回进入分析的用户。
func (g *GrowthFirstExposureLedger) AnalysisQueue(experimentID string) []string {
	return nil
}

// AssignmentStatus 返回分配预留状态。
func (g *GrowthFirstExposureLedger) AssignmentStatus(experimentID, userID string) (string, error) {
	return "", ErrNotImplemented
}

// EndExperiment 结束实验。
func (g *GrowthFirstExposureLedger) EndExperiment(experimentID string, at int64) error {
	return ErrNotImplemented
}

// ExperimentState 返回实验状态。
func (g *GrowthFirstExposureLedger) ExperimentState(experimentID string) (string, error) {
	return "", ErrNotImplemented
}
