package task

import (
	"errors"
	"time"
)

const (
	LotStatusPending   = "pending"
	LotStatusAvailable = "available"
	LotStatusPartial   = "partial"
	LotStatusExhausted = "exhausted"
	LotStatusExpired   = "expired"

	ReversalNone     = "none"
	ReversalPartial  = "partial"
	ReversalComplete = "complete"

	EntryKindAccrue     = "accrue"
	EntryKindDeduct     = "deduct"
	EntryKindReverse    = "reverse"
	EntryKindExpire     = "expire"
	EntryKindCompensate = "compensate"
)

var (
	ErrLotNotFound        = errors.New("point lot not found")
	ErrInvalidAmount      = errors.New("invalid point amount")
	ErrInvalidTimeRange   = errors.New("invalid point time range")
	ErrActiveLotLimit     = errors.New("active point lot limit reached")
	ErrLotEntryLimit      = errors.New("point lot entry limit reached")
	ErrInsufficientPoints = errors.New("insufficient points")
	ErrReverseExceeds     = errors.New("reverse amount exceeds reversible amount")
	ErrLotExpired         = errors.New("point lot already expired")
	errNotImplemented     = errors.New("not implemented")
)

// LedgerConfig carries the member limits, the compensation validity window and
// the accounting close cut-off.
type LedgerConfig struct {
	MaxActiveLots    int
	MaxEntriesPerLot int
	PageSize         int
	CompensationTTL  time.Duration
	ClosedBefore     time.Time
}

// PointLot is one accrual batch of member points.
type PointLot struct {
	ID             string
	MemberID       string
	Accrued        int64
	Used           int64
	Reversed       int64
	Remaining      int64
	EffectiveAt    time.Time
	ExpiresAt      time.Time
	Seq            int64
	Status         string
	ReversalStatus string
	SourceLotID    string
	Compensation   bool
}

// PointEntry is one movement recorded against a point lot.
type PointEntry struct {
	ID           string
	MemberID     string
	LotID        string
	Kind         string
	Points       int64
	At           time.Time
	ExpiresAt    time.Time
	SourceLotID  string
	ClosedPeriod string
	Seq          int64
}

// ReverseResult describes whether a reversal went back to the original lot or
// had to be booked into a compensation lot.
type ReverseResult struct {
	LotID                 string
	Reversed              int64
	Restored              bool
	CompensationLotID     string
	CompensationExpiresAt time.Time
	ClosedPeriod          bool
}

// ExpireReport is one page of an expiry scan.
type ExpireReport struct {
	Scanned       int
	ExpiredLots   int
	PointsRemoved int64
	NextCursor    string
	More          bool
}

// MemberSummary is the member-side view of usable points.
type MemberSummary struct {
	MemberID     string
	Balance      int64
	ActiveLots   int
	ExpiringSoon int
	At           time.Time
}

// CrmPointLotLedger keeps member points in accrual lots.
type CrmPointLotLedger struct {
	cfg LedgerConfig
}

func NewCrmPointLotLedger(cfg LedgerConfig) *CrmPointLotLedger {
	return &CrmPointLotLedger{cfg: cfg}
}

func (l *CrmPointLotLedger) Accrue(memberID string, points int64, effectiveAt, expiresAt time.Time) (PointLot, error) {
	return PointLot{}, errNotImplemented
}

func (l *CrmPointLotLedger) Deduct(memberID string, points int64, at time.Time) ([]PointEntry, error) {
	return nil, errNotImplemented
}

func (l *CrmPointLotLedger) Reverse(memberID, lotID string, points int64, at time.Time) (ReverseResult, error) {
	return ReverseResult{}, errNotImplemented
}

func (l *CrmPointLotLedger) ExpireDue(now time.Time, cursor string, limit int) (ExpireReport, error) {
	return ExpireReport{}, errNotImplemented
}

func (l *CrmPointLotLedger) Balance(memberID string, at time.Time) int64 {
	return 0
}

func (l *CrmPointLotLedger) History(memberID string) []PointEntry {
	return nil
}

func (l *CrmPointLotLedger) Lots(memberID string) []PointLot {
	return nil
}

func (l *CrmPointLotLedger) MemberSummary(memberID string, at time.Time) MemberSummary {
	return MemberSummary{}
}

func (l *CrmPointLotLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (l *CrmPointLotLedger) Restore(data []byte) error {
	return errNotImplemented
}
