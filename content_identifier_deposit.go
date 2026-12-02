package task

import (
	"encoding/json"
	"errors"
	"sync"
)

// Metadata is the bibliographic payload carried by a deposit.
type Metadata struct {
	Title         string
	Creator       string
	PublishedYear int
}

// Reservation is the outcome of reserving a permanent identifier.
type Reservation struct {
	Identifier string
	State      string
}

// DepositReceipt describes one deposit or correction submission.
type DepositReceipt struct {
	DepositKey string
	Identifier string
	Status     string
	Kind       string
	References string
	Sequence   int
}

// HistoryEntry is one append-only registration history row.
type HistoryEntry struct {
	Sequence   int
	Kind       string
	DepositKey string
	Identifier string
	Status     string
}

// Identifier lifecycle states.
const (
	IdentifierReserved   = "reserved"
	IdentifierRegistered = "registered"
	IdentifierWithdrawn  = "withdrawn"
)

// Deposit lifecycle states.
const (
	DepositSubmitted = "submitted"
	DepositAccepted  = "accepted"
	DepositFailed    = "failed"
)

// Deposit kinds.
const (
	DepositKindBase       = "deposit"
	DepositKindCorrection = "correction"
)

// History kinds for non-deposit lifecycle events.
const (
	HistoryKindReserve  = "reserve"
	HistoryKindWithdraw = "withdraw"
)

var (
	ErrIdentifierTaken             = errors.New("identifier already taken")
	ErrIdentifierNotFound          = errors.New("identifier not found")
	ErrIdentifierWithdrawn         = errors.New("identifier withdrawn")
	ErrIdentifierAlreadyRegistered = errors.New("identifier already registered")
	ErrDepositNotFound             = errors.New("deposit not found")
	ErrDepositState                = errors.New("deposit state does not allow operation")
	ErrDepositKeyReused            = errors.New("deposit key reused with different payload")
	ErrCorrectionBaseInvalid       = errors.New("correction base deposit is not accepted for this identifier")
	ErrInvalidArgument             = errors.New("invalid argument")
)

// depositRecord is one submitted deposit and its lifecycle outcome.
type depositRecord struct {
	Key        string
	Identifier string
	Metadata   Metadata
	Status     string
	Kind       string
	References string
	Sequence   int
}

// identifierRecord is the full registration chain of one identifier.
type identifierRecord struct {
	Identifier   string
	State        string
	Deposits     []*depositRecord
	History      []HistoryEntry
	NextSequence int
	BaseKey      string
	CurrentKey   string
}

// ledgerSnapshot is the on-disk representation used for restart recovery.
type ledgerSnapshot struct {
	Version     int                          `json:"version"`
	Identifiers map[string]*identifierRecord `json:"identifiers"`
}

// ContentIdentifierDeposit owns permanent identifiers and their deposit history.
type ContentIdentifierDeposit struct {
	mu          sync.RWMutex
	identifiers map[string]*identifierRecord
	deposits    map[string]*depositRecord
}

// NewContentIdentifierDeposit creates an empty registration ledger.
func NewContentIdentifierDeposit() *ContentIdentifierDeposit {
	return &ContentIdentifierDeposit{
		identifiers: make(map[string]*identifierRecord),
		deposits:    make(map[string]*depositRecord),
	}
}

// Reserve occupies a permanent identifier without declaring it registered.
func (d *ContentIdentifierDeposit) Reserve(id string) (Reservation, error) {
	if id == "" {
		return Reservation{}, ErrInvalidArgument
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	record, ok := d.identifiers[id]
	if ok {
		if record.State == IdentifierWithdrawn {
			return Reservation{}, ErrIdentifierWithdrawn
		}
		return Reservation{}, ErrIdentifierTaken
	}
	record = &identifierRecord{Identifier: id, State: IdentifierReserved, NextSequence: 1}
	d.identifiers[id] = record
	record.History = append(record.History, HistoryEntry{
		Sequence:   record.NextSequence,
		Kind:       HistoryKindReserve,
		DepositKey: "",
		Identifier: id,
		Status:     IdentifierReserved,
	})
	record.NextSequence++
	return Reservation{Identifier: id, State: IdentifierReserved}, nil
}

// IdentifierState reports the current state of an identifier.
func (d *ContentIdentifierDeposit) IdentifierState(id string) (string, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	record, ok := d.identifiers[id]
	if !ok {
		return "", ErrIdentifierNotFound
	}
	return record.State, nil
}

// PubliclyAvailable reports whether the identifier may be announced externally.
func (d *ContentIdentifierDeposit) PubliclyAvailable(id string) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	record, ok := d.identifiers[id]
	return ok && record.State == IdentifierRegistered
}

// SubmitDeposit records a metadata deposit awaiting review.
func (d *ContentIdentifierDeposit) SubmitDeposit(depositKey, id string, meta Metadata) (DepositReceipt, error) {
	if depositKey == "" || id == "" {
		return DepositReceipt{}, ErrInvalidArgument
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	record, ok := d.identifiers[id]
	if !ok {
		return DepositReceipt{}, ErrIdentifierNotFound
	}
	if record.State == IdentifierWithdrawn {
		return DepositReceipt{}, ErrIdentifierWithdrawn
	}
	if existing, exists := d.deposits[depositKey]; exists {
		if existing.Identifier != id || existing.Metadata != meta || existing.Kind != DepositKindBase {
			return DepositReceipt{}, ErrDepositKeyReused
		}
		return d.submissionReceipt(existing), nil
	}

	deposit := &depositRecord{
		Key:        depositKey,
		Identifier: id,
		Metadata:   meta,
		Status:     DepositSubmitted,
		Kind:       DepositKindBase,
		Sequence:   record.NextSequence,
	}
	d.deposits[depositKey] = deposit
	record.Deposits = append(record.Deposits, deposit)
	record.History = append(record.History, HistoryEntry{
		Sequence:   deposit.Sequence,
		Kind:       DepositKindBase,
		DepositKey: depositKey,
		Identifier: id,
		Status:     DepositSubmitted,
	})
	record.NextSequence++
	return d.receiptFor(deposit), nil
}

// AcceptDeposit accepts a submitted deposit and registers the identifier.
func (d *ContentIdentifierDeposit) AcceptDeposit(depositKey string) (DepositReceipt, error) {
	if depositKey == "" {
		return DepositReceipt{}, ErrInvalidArgument
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	deposit, ok := d.deposits[depositKey]
	if !ok {
		return DepositReceipt{}, ErrDepositNotFound
	}
	record := d.identifiers[deposit.Identifier]
	if record.State == IdentifierWithdrawn {
		return DepositReceipt{}, ErrIdentifierWithdrawn
	}
	if deposit.Status != DepositSubmitted {
		return DepositReceipt{}, ErrDepositState
	}
	if deposit.Kind == DepositKindBase && record.BaseKey != "" {
		return DepositReceipt{}, ErrIdentifierAlreadyRegistered
	}

	deposit.Status = DepositAccepted
	if deposit.Kind == DepositKindBase {
		record.BaseKey = deposit.Key
		record.State = IdentifierRegistered
	}
	record.CurrentKey = deposit.Key
	sequence := record.NextSequence
	record.History = append(record.History, HistoryEntry{
		Sequence:   sequence,
		Kind:       deposit.Kind,
		DepositKey: deposit.Key,
		Identifier: record.Identifier,
		Status:     DepositAccepted,
	})
	record.NextSequence++
	receipt := d.receiptFor(deposit)
	receipt.Sequence = sequence
	return receipt, nil
}

// FailDeposit marks a submitted deposit as failed.
func (d *ContentIdentifierDeposit) FailDeposit(depositKey, reason string) (DepositReceipt, error) {
	if depositKey == "" {
		return DepositReceipt{}, ErrInvalidArgument
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	deposit, ok := d.deposits[depositKey]
	if !ok {
		return DepositReceipt{}, ErrDepositNotFound
	}
	if deposit.Status != DepositSubmitted {
		return DepositReceipt{}, ErrDepositState
	}
	deposit.Status = DepositFailed
	return d.receiptFor(deposit), nil
}

// SubmitCorrection submits a new deposit that references an accepted base deposit.
func (d *ContentIdentifierDeposit) SubmitCorrection(id, depositKey, originalKey string, meta Metadata) (DepositReceipt, error) {
	if id == "" || depositKey == "" || originalKey == "" {
		return DepositReceipt{}, ErrInvalidArgument
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	record, ok := d.identifiers[id]
	if !ok {
		return DepositReceipt{}, ErrIdentifierNotFound
	}
	if record.State == IdentifierWithdrawn {
		return DepositReceipt{}, ErrIdentifierWithdrawn
	}
	original, exists := d.deposits[originalKey]
	if !exists {
		return DepositReceipt{}, ErrDepositNotFound
	}
	if original.Identifier != id || original.Kind != DepositKindBase || original.Status != DepositAccepted || record.BaseKey != originalKey {
		return DepositReceipt{}, ErrCorrectionBaseInvalid
	}
	if existing, exists := d.deposits[depositKey]; exists {
		if existing.Identifier != id || existing.Metadata != meta || existing.Kind != DepositKindCorrection || existing.References != originalKey {
			return DepositReceipt{}, ErrDepositKeyReused
		}
		return d.submissionReceipt(existing), nil
	}

	deposit := &depositRecord{
		Key:        depositKey,
		Identifier: id,
		Metadata:   meta,
		Status:     DepositSubmitted,
		Kind:       DepositKindCorrection,
		References: originalKey,
		Sequence:   record.NextSequence,
	}
	d.deposits[depositKey] = deposit
	record.Deposits = append(record.Deposits, deposit)
	record.History = append(record.History, HistoryEntry{
		Sequence:   deposit.Sequence,
		Kind:       DepositKindCorrection,
		DepositKey: depositKey,
		Identifier: id,
		Status:     DepositSubmitted,
	})
	record.NextSequence++
	return d.receiptFor(deposit), nil
}

// Withdraw moves an identifier to its terminal withdrawn state.
func (d *ContentIdentifierDeposit) Withdraw(id string) (Reservation, error) {
	if id == "" {
		return Reservation{}, ErrInvalidArgument
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	record, ok := d.identifiers[id]
	if !ok {
		return Reservation{}, ErrIdentifierNotFound
	}
	if record.State == IdentifierWithdrawn {
		return Reservation{}, ErrIdentifierWithdrawn
	}
	record.State = IdentifierWithdrawn
	record.History = append(record.History, HistoryEntry{
		Sequence:   record.NextSequence,
		Kind:       HistoryKindWithdraw,
		DepositKey: "",
		Identifier: id,
		Status:     IdentifierWithdrawn,
	})
	record.NextSequence++
	return Reservation{Identifier: id, State: IdentifierWithdrawn}, nil
}

// History returns the append-only registration history for an identifier.
func (d *ContentIdentifierDeposit) History(id string) ([]HistoryEntry, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	record, ok := d.identifiers[id]
	if !ok {
		return nil, ErrIdentifierNotFound
	}
	history := make([]HistoryEntry, len(record.History))
	copy(history, record.History)
	return history, nil
}

// MetadataSnapshot returns the current accepted metadata snapshot.
func (d *ContentIdentifierDeposit) MetadataSnapshot(id string) (Metadata, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	record, ok := d.identifiers[id]
	if !ok || record.CurrentKey == "" {
		return Metadata{}, false
	}
	deposit := d.deposits[record.CurrentKey]
	if deposit == nil || deposit.Status != DepositAccepted {
		return Metadata{}, false
	}
	return deposit.Metadata, true
}

// DepositSnapshot returns the metadata snapshot accepted for one deposit key.
func (d *ContentIdentifierDeposit) DepositSnapshot(depositKey string) (Metadata, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	deposit, ok := d.deposits[depositKey]
	if !ok || deposit.Status != DepositAccepted {
		return Metadata{}, false
	}
	return deposit.Metadata, true
}

// Snapshot exports the ledger for restart recovery.
func (d *ContentIdentifierDeposit) Snapshot() ([]byte, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	snapshot := ledgerSnapshot{Version: 1, Identifiers: d.identifiers}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore rebuilds the ledger from an exported snapshot.
func (d *ContentIdentifierDeposit) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrInvalidArgument
	}
	var snapshot ledgerSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return err
	}
	if snapshot.Version != 1 || snapshot.Identifiers == nil {
		return ErrInvalidArgument
	}
	deposits := make(map[string]*depositRecord)
	for id, record := range snapshot.Identifiers {
		if record == nil || record.Identifier != id {
			return ErrInvalidArgument
		}
		for _, deposit := range record.Deposits {
			if deposit == nil || deposit.Identifier != id {
				return ErrInvalidArgument
			}
			if _, dup := deposits[deposit.Key]; dup {
				return ErrInvalidArgument
			}
			deposits[deposit.Key] = deposit
		}
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	d.identifiers = snapshot.Identifiers
	d.deposits = deposits
	return nil
}

// submissionReceipt reproduces the receipt returned by the first submission.
func (d *ContentIdentifierDeposit) submissionReceipt(deposit *depositRecord) DepositReceipt {
	receipt := d.receiptFor(deposit)
	receipt.Status = DepositSubmitted
	return receipt
}

// receiptFor builds a receipt from a stored deposit record.
func (d *ContentIdentifierDeposit) receiptFor(deposit *depositRecord) DepositReceipt {
	return DepositReceipt{
		DepositKey: deposit.Key,
		Identifier: deposit.Identifier,
		Status:     deposit.Status,
		Kind:       deposit.Kind,
		References: deposit.References,
		Sequence:   deposit.Sequence,
	}
}
