package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidTiers      = errors.New("invalid pricing tiers")
	ErrInvalidCommitment = errors.New("invalid commitment units")
	ErrMeterExists       = errors.New("meter already registered")
	ErrUnknownMeter      = errors.New("unknown meter")
	ErrInvalidUnits      = errors.New("invalid usage units")
	ErrRecordNotFound    = errors.New("usage record not found")
	ErrAlreadyAssigned   = errors.New("usage record already assigned to another period")
	ErrPeriodClosed      = errors.New("billing period already closed")
	ErrNotClosed         = errors.New("billing period not closed")
)

// Tier is one cumulative tier of the pricing ladder.
type Tier struct {
	UpTo           int64
	UnitPriceCents int64
}

// UsageRecord is one meter reading before or after period assignment.
type UsageRecord struct {
	ID         string
	MeterID    string
	Units      int64
	OccurredAt time.Time
	Period     string
	State      string
	RecordKey  string
}

// TierLine is one frozen tier slice of a closed period.
type TierLine struct {
	UpTo           int64
	Units          int64
	UnitPriceCents int64
	AmountCents    int64
}

// PeriodBill is the frozen bill of one closed period.
type PeriodBill struct {
	MeterID               string
	Period                string
	TierLines             []TierLine
	UsageUnits            int64
	AmountCents           int64
	CommitmentUnits       int64
	ShortfallUnits        int64
	CommitmentAmountCents int64
	TotalAmountCents      int64
	ClosedAt              time.Time
}

// CommitmentCharge is the shortfall charge of a closed period.
type CommitmentCharge struct {
	MeterID        string
	Period         string
	ShortfallUnits int64
	AmountCents    int64
}

// PeriodUsage reports raw, credited and billable usage of a period.
type PeriodUsage struct {
	MeterID        string
	Period         string
	AssignedUnits  int64
	CreditedUnits  int64
	EffectiveUnits int64
	Closed         bool
}

// FinanceUsageCommitment applies tier pricing, commitment shortfall and credits.
type FinanceUsageCommitment struct {
}

// NewFinanceUsageCommitment validates the ladder and commitment.
func NewFinanceUsageCommitment(commitmentUnits int64, tiers []Tier) (*FinanceUsageCommitment, error) {
	return &FinanceUsageCommitment{}, nil
}

// RegisterMeter registers one meter for a unit of measure.
func (f *FinanceUsageCommitment) RegisterMeter(meterID, unit string) error {
	return errNotImplemented
}

// RecordUsage stores one idempotent meter reading.
func (f *FinanceUsageCommitment) RecordUsage(meterID string, units int64, occurredAt time.Time, recordKey string) (UsageRecord, error) {
	return UsageRecord{}, errNotImplemented
}

// AssignPeriod binds a usage record to a billing period.
func (f *FinanceUsageCommitment) AssignPeriod(recordID, period string) (UsageRecord, error) {
	return UsageRecord{}, errNotImplemented
}

// ClosePeriod freezes usage and tier amounts and computes the commitment charge.
func (f *FinanceUsageCommitment) ClosePeriod(meterID, period string) (PeriodBill, error) {
	return PeriodBill{}, errNotImplemented
}

// ComputeCommitment returns the shortfall charge stored at close time.
func (f *FinanceUsageCommitment) ComputeCommitment(meterID, period string) (CommitmentCharge, error) {
	return CommitmentCharge{}, errNotImplemented
}

// PeriodUsage reports the usage book of one period.
func (f *FinanceUsageCommitment) PeriodUsage(meterID, period string) (PeriodUsage, error) {
	return PeriodUsage{}, errNotImplemented
}

// ExportPricing returns the frozen tier lines of a closed period.
func (f *FinanceUsageCommitment) ExportPricing(meterID, period string) ([]TierLine, error) {
	return nil, errNotImplemented
}

// AmendCommitment changes the commitment from a future period onward.
func (f *FinanceUsageCommitment) AmendCommitment(meterID string, newUnits int64, fromPeriod string) error {
	return errNotImplemented
}

// ExportSnapshot serialises the usage book for recovery.
func (f *FinanceUsageCommitment) ExportSnapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// RestoreSnapshot replaces the usage book with a snapshot payload.
func (f *FinanceUsageCommitment) RestoreSnapshot(data []byte) error {
	return errNotImplemented
}
