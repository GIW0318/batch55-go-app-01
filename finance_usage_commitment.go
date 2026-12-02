package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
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

const (
	recordStateReceived = "received"
	recordStateAssigned = "assigned"
	recordStateLate     = "late"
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

type periodState struct {
	AssignedUnits  int64
	CreditedUnits  int64
	EffectiveUnits int64
	Closed         bool
	Bill           PeriodBill
}

type commitmentAmendment struct {
	FromPeriod string
	Units      int64
}

// FinanceUsageCommitment applies tier pricing, commitment shortfall and credits.
type FinanceUsageCommitment struct {
	mu              sync.Mutex
	commitmentUnits int64
	tiers           []Tier
	meters          map[string]string
	records         map[string]*UsageRecord
	recordKeys      map[string]string
	periods         map[string]map[string]*periodState
	amendments      map[string][]commitmentAmendment
	nextRecordSeq   int64
}

// NewFinanceUsageCommitment validates the ladder and commitment.
func NewFinanceUsageCommitment(commitmentUnits int64, tiers []Tier) (*FinanceUsageCommitment, error) {
	if commitmentUnits < 0 {
		return nil, ErrInvalidCommitment
	}
	if len(tiers) == 0 {
		return nil, ErrInvalidTiers
	}
	prev := int64(0)
	for i, tier := range tiers {
		if tier.UpTo <= 0 || (i > 0 && tier.UpTo <= prev) {
			return nil, ErrInvalidTiers
		}
		prev = tier.UpTo
	}
	copied := make([]Tier, len(tiers))
	copy(copied, tiers)
	return &FinanceUsageCommitment{
		commitmentUnits: commitmentUnits,
		tiers:           copied,
		meters:          make(map[string]string),
		records:         make(map[string]*UsageRecord),
		recordKeys:      make(map[string]string),
		periods:         make(map[string]map[string]*periodState),
		amendments:      make(map[string][]commitmentAmendment),
	}, nil
}

// RegisterMeter registers one meter for a unit of measure.
func (f *FinanceUsageCommitment) RegisterMeter(meterID, unit string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.meters[meterID]; ok {
		return ErrMeterExists
	}
	f.meters[meterID] = unit
	return nil
}

// RecordUsage stores one idempotent meter reading.
func (f *FinanceUsageCommitment) RecordUsage(meterID string, units int64, occurredAt time.Time, recordKey string) (UsageRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.meters[meterID]; !ok {
		return UsageRecord{}, ErrUnknownMeter
	}
	if units <= 0 {
		return UsageRecord{}, ErrInvalidUnits
	}
	key := meterID + "\x00" + recordKey
	if id, ok := f.recordKeys[key]; ok {
		return *f.records[id], nil
	}
	f.nextRecordSeq++
	record := &UsageRecord{
		ID:         fmt.Sprintf("rec-%06d", f.nextRecordSeq),
		MeterID:    meterID,
		Units:      units,
		OccurredAt: occurredAt,
		State:      recordStateReceived,
		RecordKey:  recordKey,
	}
	f.records[record.ID] = record
	f.recordKeys[key] = record.ID
	return *record, nil
}

// AssignPeriod binds a usage record to a billing period.
func (f *FinanceUsageCommitment) AssignPeriod(recordID, period string) (UsageRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	record, ok := f.records[recordID]
	if !ok {
		return UsageRecord{}, ErrRecordNotFound
	}
	switch record.State {
	case recordStateAssigned:
		if record.Period == period {
			return *record, nil
		}
		return *record, ErrAlreadyAssigned
	case recordStateLate:
		if record.Period == period {
			return *record, ErrPeriodClosed
		}
		return *record, ErrAlreadyAssigned
	}
	if state := f.periods[record.MeterID][period]; state != nil && state.Closed {
		record.Period = period
		record.State = recordStateLate
		return *record, ErrPeriodClosed
	}
	record.Period = period
	record.State = recordStateAssigned
	f.periodStateLocked(record.MeterID, period).AssignedUnits += record.Units
	return *record, nil
}

// ClosePeriod freezes usage and tier amounts and computes the commitment charge.
func (f *FinanceUsageCommitment) ClosePeriod(meterID, period string) (PeriodBill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.meters[meterID]; !ok {
		return PeriodBill{}, ErrUnknownMeter
	}
	state := f.periodStateLocked(meterID, period)
	if state.Closed {
		return PeriodBill{}, ErrPeriodClosed
	}
	credited := f.creditAvailableLocked(meterID, period)
	effective := state.AssignedUnits - credited
	if effective < 0 {
		effective = 0
	}
	lines, amount := priceTiers(f.tiers, effective)
	commitment := f.commitmentForLocked(meterID, period)
	var shortfall int64
	if commitment > effective {
		shortfall = commitment - effective
	}
	commitmentAmount := shortfall * f.tiers[len(f.tiers)-1].UnitPriceCents
	bill := PeriodBill{
		MeterID:               meterID,
		Period:                period,
		TierLines:             lines,
		UsageUnits:            effective,
		AmountCents:           amount,
		CommitmentUnits:       commitment,
		ShortfallUnits:        shortfall,
		CommitmentAmountCents: commitmentAmount,
		TotalAmountCents:      amount + commitmentAmount,
		ClosedAt:              time.Now().UTC(),
	}
	state.Closed = true
	state.CreditedUnits = credited
	state.EffectiveUnits = effective
	state.Bill = bill
	return bill, nil
}

// ComputeCommitment returns the shortfall charge stored at close time.
func (f *FinanceUsageCommitment) ComputeCommitment(meterID, period string) (CommitmentCharge, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.meters[meterID]; !ok {
		return CommitmentCharge{}, ErrUnknownMeter
	}
	state := f.periods[meterID][period]
	if state == nil || !state.Closed {
		return CommitmentCharge{}, ErrNotClosed
	}
	return CommitmentCharge{
		MeterID:        meterID,
		Period:         period,
		ShortfallUnits: state.Bill.ShortfallUnits,
		AmountCents:    state.Bill.CommitmentAmountCents,
	}, nil
}

// PeriodUsage reports the usage book of one period.
func (f *FinanceUsageCommitment) PeriodUsage(meterID, period string) (PeriodUsage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.meters[meterID]; !ok {
		return PeriodUsage{}, ErrUnknownMeter
	}
	usage := PeriodUsage{MeterID: meterID, Period: period}
	if state := f.periods[meterID][period]; state != nil {
		usage.AssignedUnits = state.AssignedUnits
		if state.Closed {
			usage.CreditedUnits = state.CreditedUnits
			usage.EffectiveUnits = state.EffectiveUnits
			usage.Closed = true
			return usage, nil
		}
	}
	usage.CreditedUnits = f.creditAvailableLocked(meterID, period)
	usage.EffectiveUnits = usage.AssignedUnits - usage.CreditedUnits
	if usage.EffectiveUnits < 0 {
		usage.EffectiveUnits = 0
	}
	return usage, nil
}

// ExportPricing returns the frozen tier lines of a closed period.
func (f *FinanceUsageCommitment) ExportPricing(meterID, period string) ([]TierLine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.meters[meterID]; !ok {
		return nil, ErrUnknownMeter
	}
	state := f.periods[meterID][period]
	if state == nil || !state.Closed {
		return nil, ErrNotClosed
	}
	lines := make([]TierLine, len(state.Bill.TierLines))
	copy(lines, state.Bill.TierLines)
	return lines, nil
}

// AmendCommitment changes the commitment from a future period onward.
func (f *FinanceUsageCommitment) AmendCommitment(meterID string, newUnits int64, fromPeriod string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.meters[meterID]; !ok {
		return ErrUnknownMeter
	}
	if newUnits < 0 {
		return ErrInvalidCommitment
	}
	f.amendments[meterID] = append(f.amendments[meterID], commitmentAmendment{
		FromPeriod: fromPeriod,
		Units:      newUnits,
	})
	return nil
}

type snapshot struct {
	CommitmentUnits int64
	Tiers           []Tier
	Meters          map[string]string
	Records         []UsageRecord
	Periods         map[string]map[string]*periodState
	Amendments      map[string][]commitmentAmendment
	NextRecordSeq   int64
}

// ExportSnapshot serialises the usage book for recovery.
func (f *FinanceUsageCommitment) ExportSnapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	payload := snapshot{
		CommitmentUnits: f.commitmentUnits,
		Tiers:           f.tiers,
		Meters:          f.meters,
		Periods:         f.periods,
		Amendments:      f.amendments,
		NextRecordSeq:   f.nextRecordSeq,
	}
	for _, record := range f.records {
		payload.Records = append(payload.Records, *record)
	}
	sort.Slice(payload.Records, func(i, j int) bool {
		return payload.Records[i].ID < payload.Records[j].ID
	})
	return json.Marshal(payload)
}

// RestoreSnapshot replaces the usage book with a snapshot payload.
func (f *FinanceUsageCommitment) RestoreSnapshot(data []byte) error {
	var payload snapshot
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("restore snapshot: %w", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commitmentUnits = payload.CommitmentUnits
	f.tiers = payload.Tiers
	f.meters = payload.Meters
	f.periods = payload.Periods
	f.amendments = payload.Amendments
	f.nextRecordSeq = payload.NextRecordSeq
	f.records = make(map[string]*UsageRecord, len(payload.Records))
	f.recordKeys = make(map[string]string, len(payload.Records))
	for i := range payload.Records {
		record := payload.Records[i]
		f.records[record.ID] = &record
		f.recordKeys[record.MeterID+"\x00"+record.RecordKey] = record.ID
	}
	if f.meters == nil {
		f.meters = make(map[string]string)
	}
	if f.periods == nil {
		f.periods = make(map[string]map[string]*periodState)
	}
	if f.amendments == nil {
		f.amendments = make(map[string][]commitmentAmendment)
	}
	return nil
}

func (f *FinanceUsageCommitment) periodStateLocked(meterID, period string) *periodState {
	book, ok := f.periods[meterID]
	if !ok {
		book = make(map[string]*periodState)
		f.periods[meterID] = book
	}
	state, ok := book[period]
	if !ok {
		state = &periodState{}
		book[period] = state
	}
	return state
}

// creditAvailableLocked derives the credit pool carried into period from late
// records of earlier periods. It is a pure function of stored state, so
// repeated queries or restores never double-consume credits.
func (f *FinanceUsageCommitment) creditAvailableLocked(meterID, period string) int64 {
	book := f.periods[meterID]
	ordered := make([]string, 0, len(book))
	for p := range book {
		if p < period {
			ordered = append(ordered, p)
		}
	}
	sort.Strings(ordered)
	var pool int64
	for _, p := range ordered {
		state := book[p]
		var consumed int64
		if state.Closed {
			consumed = min(state.AssignedUnits, state.CreditedUnits)
		} else {
			consumed = min(state.AssignedUnits, pool)
		}
		pool -= consumed
		pool += f.lateCreditsLocked(meterID, p)
	}
	return pool
}

func (f *FinanceUsageCommitment) lateCreditsLocked(meterID, period string) int64 {
	var total int64
	for _, record := range f.records {
		if record.MeterID == meterID && record.State == recordStateLate && record.Period == period {
			total += record.Units
		}
	}
	return total
}

func (f *FinanceUsageCommitment) commitmentForLocked(meterID, period string) int64 {
	units := f.commitmentUnits
	found := false
	var best string
	for _, amendment := range f.amendments[meterID] {
		if amendment.FromPeriod <= period && (!found || amendment.FromPeriod >= best) {
			found = true
			best = amendment.FromPeriod
			units = amendment.Units
		}
	}
	return units
}

// priceTiers fills tier brackets left to right with the cumulative usage; the
// last declared tier is open-ended so overflow is billed at the last price.
func priceTiers(tiers []Tier, units int64) ([]TierLine, int64) {
	var lines []TierLine
	var total int64
	remaining := units
	var prev int64
	for i, tier := range tiers {
		if remaining <= 0 {
			break
		}
		var slice int64
		if i == len(tiers)-1 {
			slice = remaining
		} else {
			slice = min(remaining, tier.UpTo-prev)
		}
		lines = append(lines, TierLine{
			UpTo:           tier.UpTo,
			Units:          slice,
			UnitPriceCents: tier.UnitPriceCents,
			AmountCents:    slice * tier.UnitPriceCents,
		})
		total += slice * tier.UnitPriceCents
		remaining -= slice
		prev = tier.UpTo
	}
	return lines, total
}
