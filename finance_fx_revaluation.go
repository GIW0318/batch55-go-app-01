package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("fx revaluation: not implemented")

var (
	ErrAccountExists     = errors.New("foreign currency account already registered")
	ErrAccountNotFound   = errors.New("foreign currency account not found")
	ErrRateNotFound      = errors.New("period rate not recorded for currency")
	ErrBatchExists       = errors.New("revaluation batch already exists for account and period")
	ErrBatchNotFound     = errors.New("revaluation batch not found")
	ErrInvalidPeriod     = errors.New("period must use YYYY-MM format")
	ErrInvalidAmount     = errors.New("amount must be positive and within the account balance")
	ErrInvalidRate       = errors.New("rate must be positive")
	ErrInvalidState      = errors.New("operation is not allowed in the current batch state")
	ErrSnapshotCorrupted = errors.New("snapshot data is corrupted")
)

// BatchStatus is the lifecycle state of one period-end revaluation batch.
type BatchStatus string

const (
	BatchCalculated BatchStatus = "calculated"
	BatchPosted     BatchStatus = "posted"
	BatchReversed   BatchStatus = "reversed"
	BatchVoided     BatchStatus = "voided"
)

// EntryType distinguishes the period-end entry from its next-period reversal.
type EntryType string

const (
	EntryRevaluation EntryType = "revaluation"
	EntryReversal    EntryType = "reversal"
)

// EntryStatus is the posting state of a journal entry.
type EntryStatus string

const (
	EntryScheduled   EntryStatus = "scheduled"
	EntryPostedState EntryStatus = "posted"
)

// JournalEntry is one side of the revaluation mirror pair.
type JournalEntry struct {
	ID        string
	BatchID   string
	AccountID string
	Type      EntryType
	Period    string
	Date      time.Time
	Amount    int64
	Status    EntryStatus
}

// RevaluationBatch groups the period-end entry and its scheduled reversal.
type RevaluationBatch struct {
	ID               string
	AccountID        string
	Currency         string
	Period           string
	Quantity         int64
	BookRate         float64
	PeriodRate       float64
	Amount           int64
	Status           BatchStatus
	RevaluationEntry JournalEntry
	ReversalEntry    JournalEntry
}

// SettlementResult reports the realized exchange difference for one
// settlement, split from the already revalued quantity.
type SettlementResult struct {
	AccountID string
	Amount    int64
	Rate      float64
	PnL       int64
	Remaining int64
	BookValue int64
	SettledAt time.Time
}

// FinanceFxRevaluation owns foreign currency accounts, period rates,
// revaluation batches, reversal entries and settlements.
type FinanceFxRevaluation struct {
	mu       sync.Mutex
	accounts map[string]*fxAccount
	rates    map[string]map[string]float64
	batches  map[string]*RevaluationBatch
	entries  []JournalEntry
}

type fxAccount struct {
	id           string
	currency     string
	balance      int64
	bookRate     float64
	revaluedQty  int64
	revaluedRate float64
}

// NewFinanceFxRevaluation builds an empty revaluation book.
func NewFinanceFxRevaluation() *FinanceFxRevaluation {
	return &FinanceFxRevaluation{
		accounts: make(map[string]*fxAccount),
		rates:    make(map[string]map[string]float64),
		batches:  make(map[string]*RevaluationBatch),
	}
}

// RegisterAccount records a foreign currency account with its foreign balance
// and original book rate.
func (f *FinanceFxRevaluation) RegisterAccount(accountID, currency string, balance int64, bookRate float64) error {
	return errNotImplemented
}

// SetPeriodRate records the period-end rate snapshot for one currency.
func (f *FinanceFxRevaluation) SetPeriodRate(currency, period string, rate float64) error {
	return errNotImplemented
}

// PeriodRate returns the recorded period-end rate.
func (f *FinanceFxRevaluation) PeriodRate(currency, period string) (float64, error) {
	return 0, errNotImplemented
}

// CalculateRevaluation computes the period-end revaluation amount and drafts
// the mirror reversal entry for the first day of the next period.
func (f *FinanceFxRevaluation) CalculateRevaluation(accountID, period string) (RevaluationBatch, error) {
	return RevaluationBatch{}, errNotImplemented
}

// PostBatch posts the revaluation entry and registers the scheduled reversal.
func (f *FinanceFxRevaluation) PostBatch(batchID string) error {
	return errNotImplemented
}

// RunReversals applies every scheduled reversal that belongs to period.
func (f *FinanceFxRevaluation) RunReversals(period string) ([]JournalEntry, error) {
	return nil, errNotImplemented
}

// RegisterSettlement settles foreign currency units and computes the exchange
// difference only on the part that has not been revalued.
func (f *FinanceFxRevaluation) RegisterSettlement(accountID string, amount int64, rate float64) (SettlementResult, error) {
	return SettlementResult{}, errNotImplemented
}

// BookValue returns the base-currency carrying amount of the account.
func (f *FinanceFxRevaluation) BookValue(accountID string) (int64, error) {
	return 0, errNotImplemented
}

// Balance returns the remaining foreign currency balance.
func (f *FinanceFxRevaluation) Balance(accountID string) (int64, error) {
	return 0, errNotImplemented
}

// RevaluedQuantity returns how much of the balance currently carries a
// period-end rate.
func (f *FinanceFxRevaluation) RevaluedQuantity(accountID string) (int64, error) {
	return 0, errNotImplemented
}

// Batch returns the revaluation batch for one account and period.
func (f *FinanceFxRevaluation) Batch(accountID, period string) (RevaluationBatch, error) {
	return RevaluationBatch{}, errNotImplemented
}

// PeriodEntries returns the journal entries booked to one period.
func (f *FinanceFxRevaluation) PeriodEntries(period string) ([]JournalEntry, error) {
	return nil, errNotImplemented
}

// VoidBatch cancels a revaluation batch that has not been reversed yet.
func (f *FinanceFxRevaluation) VoidBatch(batchID string) error {
	return errNotImplemented
}

// Snapshot serializes accounts, rates, batches and entries.
func (f *FinanceFxRevaluation) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the in-memory book with snapshot data.
func (f *FinanceFxRevaluation) Restore(data []byte) error {
	return errNotImplemented
}
