package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
)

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
	EntryVoided      EntryStatus = "voided"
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

	batchByAccountPeriod map[string]string
	openBatchByAccount   map[string]string
	nextSequence         uint64
}

type fxAccount struct {
	id           string
	currency     string
	balance      int64
	bookRate     float64
	bookValue    int64
	revaluedQty  int64
	revaluedRate float64
}

// NewFinanceFxRevaluation builds an empty revaluation book.
func NewFinanceFxRevaluation() *FinanceFxRevaluation {
	return &FinanceFxRevaluation{
		accounts:             make(map[string]*fxAccount),
		rates:                make(map[string]map[string]float64),
		batches:              make(map[string]*RevaluationBatch),
		entries:              make([]JournalEntry, 0),
		batchByAccountPeriod: make(map[string]string),
		openBatchByAccount:   make(map[string]string),
		nextSequence:         1,
	}
}

// RegisterAccount records a foreign currency account with its foreign balance
// and original book rate.
func (f *FinanceFxRevaluation) RegisterAccount(accountID, currency string, balance int64, bookRate float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, exists := f.accounts[accountID]; exists {
		return ErrAccountExists
	}
	if balance < 0 {
		return ErrInvalidAmount
	}
	if bookRate <= 0 || math.IsNaN(bookRate) || math.IsInf(bookRate, 0) {
		return ErrInvalidRate
	}

	f.accounts[accountID] = &fxAccount{
		id:        accountID,
		currency:  currency,
		balance:   balance,
		bookRate:  bookRate,
		bookValue: money(float64(balance) * bookRate),
	}
	return nil
}

// SetPeriodRate records the period-end rate snapshot for one currency.
func (f *FinanceFxRevaluation) SetPeriodRate(currency, period string, rate float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, _, err := parsePeriod(period); err != nil {
		return err
	}
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return ErrInvalidRate
	}
	if f.rates[currency] == nil {
		f.rates[currency] = make(map[string]float64)
	}
	f.rates[currency][period] = rate
	return nil
}

// PeriodRate returns the recorded period-end rate.
func (f *FinanceFxRevaluation) PeriodRate(currency, period string) (float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, _, err := parsePeriod(period); err != nil {
		return 0, err
	}
	periods := f.rates[currency]
	rate, ok := periods[period]
	if !ok {
		return 0, ErrRateNotFound
	}
	return rate, nil
}

// CalculateRevaluation computes the period-end revaluation amount and drafts
// the mirror reversal entry for the first day of the next period.
func (f *FinanceFxRevaluation) CalculateRevaluation(accountID, period string) (RevaluationBatch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, _, err := parsePeriod(period); err != nil {
		return RevaluationBatch{}, err
	}
	account, ok := f.accounts[accountID]
	if !ok {
		return RevaluationBatch{}, ErrAccountNotFound
	}
	rate, ok := f.rates[account.currency][period]
	if !ok {
		return RevaluationBatch{}, ErrRateNotFound
	}
	if _, exists := f.batchByAccountPeriod[accountPeriodKey(accountID, period)]; exists {
		return RevaluationBatch{}, ErrBatchExists
	}
	// A revaluation remains open until its next-period reversal (or a void)
	// closes it. Stacking another batch on top would double-count the same
	// foreign balance.
	if f.openBatchByAccount[accountID] != "" || account.revaluedQty != 0 {
		return RevaluationBatch{}, ErrInvalidState
	}

	periodEnd := periodEndDate(period)
	nextPeriod, nextStart := nextPeriodStart(period)
	amount := money(float64(account.balance)*rate) - account.bookValue

	batchID := f.allocateID("B")
	revaluationID := f.allocateID("E")
	reversalID := f.allocateID("E")

	batch := &RevaluationBatch{
		ID:         batchID,
		AccountID:  accountID,
		Currency:   account.currency,
		Period:     period,
		Quantity:   account.balance,
		BookRate:   account.bookRate,
		PeriodRate: rate,
		Amount:     amount,
		Status:     BatchCalculated,
		RevaluationEntry: JournalEntry{
			ID:        revaluationID,
			BatchID:   batchID,
			AccountID: accountID,
			Type:      EntryRevaluation,
			Period:    period,
			Date:      periodEnd,
			Amount:    amount,
			Status:    EntryScheduled,
		},
		ReversalEntry: JournalEntry{
			ID:        reversalID,
			BatchID:   batchID,
			AccountID: accountID,
			Type:      EntryReversal,
			Period:    nextPeriod,
			Date:      nextStart,
			Amount:    -amount,
			Status:    EntryScheduled,
		},
	}

	f.batches[batchID] = batch
	f.batchByAccountPeriod[accountPeriodKey(accountID, period)] = batchID
	f.openBatchByAccount[accountID] = batchID
	return cloneBatch(batch), nil
}

// PostBatch posts the revaluation entry and registers the scheduled reversal.
func (f *FinanceFxRevaluation) PostBatch(batchID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	batch, ok := f.batches[batchID]
	if !ok {
		return ErrBatchNotFound
	}
	if batch.Status != BatchCalculated {
		return ErrInvalidState
	}
	account, ok := f.accounts[batch.AccountID]
	if !ok {
		return ErrAccountNotFound
	}
	if f.openBatchByAccount[batch.AccountID] != batch.ID {
		return ErrInvalidState
	}
	// Posting a draft against a changed balance would make the pair describe
	// different quantities. Reject it rather than silently posting stale data.
	if account.balance != batch.Quantity || account.revaluedQty != 0 ||
		account.bookRate != batch.BookRate ||
		account.bookValue != money(float64(account.balance)*account.bookRate) {
		return ErrInvalidState
	}

	account.bookRate = batch.PeriodRate
	account.bookValue = money(float64(account.balance) * batch.PeriodRate)
	account.revaluedQty = account.balance
	account.revaluedRate = batch.PeriodRate

	batch.RevaluationEntry.Status = EntryPostedState
	batch.ReversalEntry.Status = EntryScheduled
	batch.Status = BatchPosted
	f.entries = append(f.entries, batch.RevaluationEntry, batch.ReversalEntry)
	return nil
}

// RunReversals applies every scheduled reversal that belongs to period.
func (f *FinanceFxRevaluation) RunReversals(period string) ([]JournalEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, _, err := parsePeriod(period); err != nil {
		return nil, err
	}
	applied := make([]JournalEntry, 0)
	for i := range f.entries {
		entry := &f.entries[i]
		if entry.Type != EntryReversal || entry.Period != period || entry.Status != EntryScheduled {
			continue
		}
		batch, ok := f.batches[entry.BatchID]
		if !ok || batch.Status != BatchPosted {
			continue
		}
		account, ok := f.accounts[batch.AccountID]
		if !ok {
			continue
		}

		entry.Status = EntryPostedState
		batch.ReversalEntry.Status = EntryPostedState
		batch.Status = BatchReversed

		// The reversal restores the carrying value of whatever quantity is
		// still in the account. Settlements may already have reduced it.
		account.bookRate = batch.BookRate
		account.bookValue = money(float64(account.balance) * batch.BookRate)
		account.revaluedQty = 0
		account.revaluedRate = 0

		if f.openBatchByAccount[batch.AccountID] == batch.ID {
			delete(f.openBatchByAccount, batch.AccountID)
		}
		applied = append(applied, *entry)
	}
	return applied, nil
}

// RegisterSettlement settles foreign currency units and computes the exchange
// difference only on the part that has not been revalued.
func (f *FinanceFxRevaluation) RegisterSettlement(accountID string, amount int64, rate float64) (SettlementResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	account, ok := f.accounts[accountID]
	if !ok {
		return SettlementResult{}, ErrAccountNotFound
	}
	if amount <= 0 || amount > account.balance {
		return SettlementResult{}, ErrInvalidAmount
	}
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return SettlementResult{}, ErrInvalidRate
	}

	unrevalued := account.balance - account.revaluedQty
	settledUnrevalued := amount
	if settledUnrevalued > unrevalued {
		settledUnrevalued = unrevalued
	}
	settledRevalued := amount - settledUnrevalued
	if settledRevalued < 0 {
		settledRevalued = 0
	}

	pnl := money(float64(settledUnrevalued) * (rate - account.bookRate))
	remaining := account.balance - amount
	remainingRevalued := account.revaluedQty - settledRevalued
	if remainingRevalued < 0 {
		remainingRevalued = 0
	}
	remainingUnrevalued := remaining - remainingRevalued

	account.balance = remaining
	account.revaluedQty = remainingRevalued
	account.bookValue = money(float64(remainingUnrevalued)*account.bookRate) +
		money(float64(remainingRevalued)*account.revaluedRate)
	if account.revaluedQty == 0 {
		account.revaluedRate = 0
	}

	return SettlementResult{
		AccountID: accountID,
		Amount:    amount,
		Rate:      rate,
		PnL:       pnl,
		Remaining: remaining,
		BookValue: account.bookValue,
		SettledAt: time.Now().UTC(),
	}, nil
}

// BookValue returns the base-currency carrying amount of the account.
func (f *FinanceFxRevaluation) BookValue(accountID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	account, ok := f.accounts[accountID]
	if !ok {
		return 0, ErrAccountNotFound
	}
	return account.bookValue, nil
}

// Balance returns the remaining foreign currency balance.
func (f *FinanceFxRevaluation) Balance(accountID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	account, ok := f.accounts[accountID]
	if !ok {
		return 0, ErrAccountNotFound
	}
	return account.balance, nil
}

// RevaluedQuantity returns how much of the balance currently carries a
// period-end rate.
func (f *FinanceFxRevaluation) RevaluedQuantity(accountID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	account, ok := f.accounts[accountID]
	if !ok {
		return 0, ErrAccountNotFound
	}
	return account.revaluedQty, nil
}

// Batch returns the revaluation batch for one account and period.
func (f *FinanceFxRevaluation) Batch(accountID, period string) (RevaluationBatch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, _, err := parsePeriod(period); err != nil {
		return RevaluationBatch{}, err
	}
	if _, ok := f.accounts[accountID]; !ok {
		return RevaluationBatch{}, ErrAccountNotFound
	}
	batchID, ok := f.batchByAccountPeriod[accountPeriodKey(accountID, period)]
	if !ok {
		return RevaluationBatch{}, ErrBatchNotFound
	}
	batch, ok := f.batches[batchID]
	if !ok {
		return RevaluationBatch{}, ErrBatchNotFound
	}
	return cloneBatch(batch), nil
}

// PeriodEntries returns the journal entries booked to one period.
func (f *FinanceFxRevaluation) PeriodEntries(period string) ([]JournalEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, _, err := parsePeriod(period); err != nil {
		return nil, err
	}
	entries := make([]JournalEntry, 0)
	for _, entry := range f.entries {
		if entry.Period == period {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

// VoidBatch cancels a revaluation batch that has not been reversed yet.
func (f *FinanceFxRevaluation) VoidBatch(batchID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	batch, ok := f.batches[batchID]
	if !ok {
		return ErrBatchNotFound
	}
	if batch.Status == BatchReversed || batch.Status == BatchVoided {
		return ErrInvalidState
	}

	wasPosted := batch.Status == BatchPosted
	var account *fxAccount
	if wasPosted {
		var ok bool
		account, ok = f.accounts[batch.AccountID]
		if !ok {
			return ErrAccountNotFound
		}
	}
	batch.Status = BatchVoided
	batch.RevaluationEntry.Status = EntryVoided
	batch.ReversalEntry.Status = EntryVoided

	if wasPosted {
		account.bookRate = batch.BookRate
		account.bookValue = money(float64(account.balance) * batch.BookRate)
		account.revaluedQty = 0
		account.revaluedRate = 0
		f.setLedgerEntryStatus(batch.RevaluationEntry.ID, EntryVoided)
		f.setLedgerEntryStatus(batch.ReversalEntry.ID, EntryVoided)
	}
	if f.openBatchByAccount[batch.AccountID] == batch.ID {
		delete(f.openBatchByAccount, batch.AccountID)
	}
	return nil
}

// Snapshot serializes accounts, rates, batches and entries.
func (f *FinanceFxRevaluation) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	data := snapshotBook{
		Version:  snapshotVersion,
		NextSeq:  f.nextSequence,
		Accounts: make(map[string]snapshotAccount, len(f.accounts)),
		Rates:    make(map[string]map[string]float64, len(f.rates)),
		Batches:  make(map[string]RevaluationBatch, len(f.batches)),
		Entries:  make([]JournalEntry, len(f.entries)),
	}
	copy(data.Entries, f.entries)
	for id, account := range f.accounts {
		data.Accounts[id] = snapshotAccount{
			ID:           account.id,
			Currency:     account.currency,
			Balance:      account.balance,
			BookRate:     account.bookRate,
			BookValue:    account.bookValue,
			RevaluedQty:  account.revaluedQty,
			RevaluedRate: account.revaluedRate,
		}
	}
	for currency, periods := range f.rates {
		data.Rates[currency] = make(map[string]float64, len(periods))
		for period, rate := range periods {
			data.Rates[currency][period] = rate
		}
	}
	for id, batch := range f.batches {
		data.Batches[id] = *batch
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, ErrSnapshotCorrupted
	}
	return raw, nil
}

// Restore replaces the in-memory book with snapshot data.
func (f *FinanceFxRevaluation) Restore(data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	var decoded snapshotBook
	if err := json.Unmarshal(data, &decoded); err != nil {
		return ErrSnapshotCorrupted
	}
	restored, err := decodeSnapshot(decoded)
	if err != nil {
		return ErrSnapshotCorrupted
	}

	f.accounts = restored.accounts
	f.rates = restored.rates
	f.batches = restored.batches
	f.entries = restored.entries
	f.batchByAccountPeriod = restored.batchByAccountPeriod
	f.openBatchByAccount = restored.openBatchByAccount
	f.nextSequence = restored.nextSequence
	return nil
}

const snapshotVersion = 1

type snapshotBook struct {
	Version  int                           `json:"version"`
	NextSeq  uint64                        `json:"next_seq"`
	Accounts map[string]snapshotAccount    `json:"accounts"`
	Rates    map[string]map[string]float64 `json:"rates"`
	Batches  map[string]RevaluationBatch   `json:"batches"`
	Entries  []JournalEntry                `json:"entries"`
}

type snapshotAccount struct {
	ID           string  `json:"id"`
	Currency     string  `json:"currency"`
	Balance      int64   `json:"balance"`
	BookRate     float64 `json:"book_rate"`
	BookValue    int64   `json:"book_value"`
	RevaluedQty  int64   `json:"revalued_qty"`
	RevaluedRate float64 `json:"revalued_rate"`
}

func decodeSnapshot(data snapshotBook) (*FinanceFxRevaluation, error) {
	if data.Version != snapshotVersion || data.Accounts == nil || data.Rates == nil ||
		data.Batches == nil || data.Entries == nil {
		return nil, ErrSnapshotCorrupted
	}

	book := NewFinanceFxRevaluation()
	book.nextSequence = data.NextSeq
	if book.nextSequence == 0 {
		book.nextSequence = 1
	}

	for id, stored := range data.Accounts {
		if id == "" || stored.ID != id || stored.Currency == "" || stored.Balance < 0 ||
			stored.BookRate <= 0 || math.IsNaN(stored.BookRate) || math.IsInf(stored.BookRate, 0) ||
			stored.RevaluedQty < 0 || stored.RevaluedQty > stored.Balance ||
			(stored.RevaluedQty > 0 && (stored.RevaluedRate <= 0 ||
				math.IsNaN(stored.RevaluedRate) || math.IsInf(stored.RevaluedRate, 0))) {
			return nil, ErrSnapshotCorrupted
		}
		unrevalued := stored.Balance - stored.RevaluedQty
		expectedValue := money(float64(unrevalued)*stored.BookRate) +
			money(float64(stored.RevaluedQty)*stored.RevaluedRate)
		if stored.BookValue != expectedValue {
			return nil, ErrSnapshotCorrupted
		}
		book.accounts[id] = &fxAccount{
			id:           id,
			currency:     stored.Currency,
			balance:      stored.Balance,
			bookRate:     stored.BookRate,
			bookValue:    stored.BookValue,
			revaluedQty:  stored.RevaluedQty,
			revaluedRate: stored.RevaluedRate,
		}
	}

	for currency, periods := range data.Rates {
		if currency == "" || periods == nil {
			return nil, ErrSnapshotCorrupted
		}
		book.rates[currency] = make(map[string]float64, len(periods))
		for period, rate := range periods {
			if _, _, err := parsePeriod(period); err != nil || rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
				return nil, ErrSnapshotCorrupted
			}
			book.rates[currency][period] = rate
		}
	}

	entryIDs := make(map[string]struct{}, len(data.Entries))
	for _, entry := range data.Entries {
		if entry.ID == "" {
			return nil, ErrSnapshotCorrupted
		}
		if _, duplicate := entryIDs[entry.ID]; duplicate {
			return nil, ErrSnapshotCorrupted
		}
		entryIDs[entry.ID] = struct{}{}
		book.entries = append(book.entries, entry)
		book.bumpSequence(entry.ID)
	}

	batchKeys := make(map[string]string, len(data.Batches))
	for id, batch := range data.Batches {
		if id == "" || batch.ID != id || batch.AccountID == "" || batch.Quantity < 0 ||
			batch.BookRate <= 0 || batch.PeriodRate <= 0 ||
			math.IsNaN(batch.BookRate) || math.IsInf(batch.BookRate, 0) ||
			math.IsNaN(batch.PeriodRate) || math.IsInf(batch.PeriodRate, 0) {
			return nil, ErrSnapshotCorrupted
		}
		if _, _, err := parsePeriod(batch.Period); err != nil {
			return nil, ErrSnapshotCorrupted
		}
		account, ok := book.accounts[batch.AccountID]
		if !ok || account.currency != batch.Currency {
			return nil, ErrSnapshotCorrupted
		}
		key := accountPeriodKey(batch.AccountID, batch.Period)
		if _, duplicate := batchKeys[key]; duplicate {
			return nil, ErrSnapshotCorrupted
		}
		batchKeys[key] = id
		if err := validateBatchEntries(batch); err != nil {
			return nil, ErrSnapshotCorrupted
		}
		switch batch.Status {
		case BatchCalculated, BatchPosted, BatchReversed, BatchVoided:
		default:
			return nil, ErrSnapshotCorrupted
		}
		if batch.Status == BatchCalculated || batch.Status == BatchPosted {
			if book.openBatchByAccount[batch.AccountID] != "" {
				return nil, ErrSnapshotCorrupted
			}
			book.openBatchByAccount[batch.AccountID] = id
		}

		storedBatch := batch
		book.batches[id] = &storedBatch
		book.batchByAccountPeriod[key] = id
		book.bumpSequence(batch.ID)
		book.bumpSequence(batch.RevaluationEntry.ID)
		book.bumpSequence(batch.ReversalEntry.ID)
	}

	if err := validateLedgerEntries(book); err != nil {
		return nil, ErrSnapshotCorrupted
	}
	return book, nil
}

func validateBatchEntries(batch RevaluationBatch) error {
	periodEnd := periodEndDate(batch.Period)
	nextPeriod, nextStart := nextPeriodStart(batch.Period)
	reval := batch.RevaluationEntry
	reversal := batch.ReversalEntry
	if reval.ID == "" || reval.BatchID != batch.ID || reval.AccountID != batch.AccountID ||
		reval.Type != EntryRevaluation || reval.Period != batch.Period ||
		!reval.Date.Equal(periodEnd) || reval.Amount != batch.Amount {
		return ErrSnapshotCorrupted
	}
	if reversal.ID == "" || reversal.BatchID != batch.ID || reversal.AccountID != batch.AccountID ||
		reversal.Type != EntryReversal || reversal.Period != nextPeriod ||
		!reversal.Date.Equal(nextStart) || reversal.Amount != -batch.Amount {
		return ErrSnapshotCorrupted
	}
	switch batch.Status {
	case BatchCalculated:
		if reval.Status != EntryScheduled || reversal.Status != EntryScheduled {
			return ErrSnapshotCorrupted
		}
	case BatchPosted:
		if reval.Status != EntryPostedState || reversal.Status != EntryScheduled {
			return ErrSnapshotCorrupted
		}
	case BatchReversed:
		if reval.Status != EntryPostedState || reversal.Status != EntryPostedState {
			return ErrSnapshotCorrupted
		}
	case BatchVoided:
		if reval.Status != EntryVoided || reversal.Status != EntryVoided {
			return ErrSnapshotCorrupted
		}
	}
	return nil
}

func validateLedgerEntries(book *FinanceFxRevaluation) error {
	for _, entry := range book.entries {
		batch, ok := book.batches[entry.BatchID]
		if !ok {
			return ErrSnapshotCorrupted
		}
		if entry.ID != batch.RevaluationEntry.ID && entry.ID != batch.ReversalEntry.ID {
			return ErrSnapshotCorrupted
		}
		if entry.Type == EntryRevaluation {
			if entry != batch.RevaluationEntry {
				return ErrSnapshotCorrupted
			}
		} else if entry.Type == EntryReversal {
			if entry != batch.ReversalEntry {
				return ErrSnapshotCorrupted
			}
		} else {
			return ErrSnapshotCorrupted
		}
	}

	for _, batch := range book.batches {
		reval, reversal, err := ledgerEntriesForBatch(book.entries, batch.ID)
		if err != nil {
			return err
		}
		switch batch.Status {
		case BatchCalculated:
			if reval || reversal {
				return ErrSnapshotCorrupted
			}
		case BatchPosted, BatchReversed:
			if !reval || !reversal {
				return ErrSnapshotCorrupted
			}
		case BatchVoided:
			if reval != reversal {
				return ErrSnapshotCorrupted
			}
		}
	}
	return nil
}

func ledgerEntriesForBatch(entries []JournalEntry, batchID string) (bool, bool, error) {
	var reval, reversal bool
	for _, entry := range entries {
		if entry.BatchID != batchID {
			continue
		}
		switch entry.Type {
		case EntryRevaluation:
			if reval {
				return false, false, ErrSnapshotCorrupted
			}
			reval = true
		case EntryReversal:
			if reversal {
				return false, false, ErrSnapshotCorrupted
			}
			reversal = true
		default:
			return false, false, ErrSnapshotCorrupted
		}
	}
	return reval, reversal, nil
}

func (f *FinanceFxRevaluation) setLedgerEntryStatus(entryID string, status EntryStatus) {
	for i := range f.entries {
		if f.entries[i].ID == entryID {
			f.entries[i].Status = status
			return
		}
	}
}

func (f *FinanceFxRevaluation) allocateID(prefix string) string {
	id := fmt.Sprintf("%s-%06d", prefix, f.nextSequence)
	f.nextSequence++
	return id
}

func (f *FinanceFxRevaluation) bumpSequence(id string) {
	index := strings.LastIndexByte(id, '-')
	if index < 0 || index == len(id)-1 {
		return
	}
	value, err := strconv.ParseUint(id[index+1:], 10, 64)
	if err != nil {
		return
	}
	if next := value + 1; next > f.nextSequence {
		f.nextSequence = next
	}
}

func cloneBatch(batch *RevaluationBatch) RevaluationBatch {
	return *batch
}

func accountPeriodKey(accountID, period string) string {
	return accountID + "\x00" + period
}

func parsePeriod(period string) (int, int, error) {
	if len(period) != 7 || period[4] != '-' {
		return 0, 0, ErrInvalidPeriod
	}
	for i, ch := range period {
		if i == 4 {
			continue
		}
		if ch < '0' || ch > '9' {
			return 0, 0, ErrInvalidPeriod
		}
	}
	year, err := strconv.Atoi(period[:4])
	if err != nil {
		return 0, 0, ErrInvalidPeriod
	}
	month, err := strconv.Atoi(period[5:])
	if err != nil || month < 1 || month > 12 {
		return 0, 0, ErrInvalidPeriod
	}
	return year, month, nil
}

func periodEndDate(period string) time.Time {
	_, next := nextPeriodStart(period)
	return next.AddDate(0, 0, -1)
}

func nextPeriodStart(period string) (string, time.Time) {
	year, month, _ := parsePeriod(period)
	start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	next := start.AddDate(0, 1, 0)
	return fmt.Sprintf("%04d-%02d", next.Year(), int(next.Month())), next
}

func money(value float64) int64 {
	return int64(math.Round(value))
}
