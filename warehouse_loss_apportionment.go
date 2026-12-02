package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Exported sentinel errors reported by WarehouseLossApportionment.
var (
	ErrInvalidArgument     = errors.New("warehouse loss apportionment: invalid argument")
	ErrContractNotFound    = errors.New("warehouse loss apportionment: contract not found")
	ErrDuplicateContract   = errors.New("warehouse loss apportionment: contract version already registered")
	ErrInvalidRatio        = errors.New("warehouse loss apportionment: liability ratio out of range")
	ErrItemNotFound        = errors.New("warehouse loss apportionment: loss item not found")
	ErrDuplicateItem       = errors.New("warehouse loss apportionment: loss item already registered")
	ErrItemLocked          = errors.New("warehouse loss apportionment: loss item is locked")
	ErrEvidenceNotFound    = errors.New("warehouse loss apportionment: evidence not found")
	ErrEvidenceNotAccepted = errors.New("warehouse loss apportionment: evidence has not been accepted")
	ErrNotAssessable       = errors.New("warehouse loss apportionment: loss item is not assessable")
	ErrAlreadyAssessed     = errors.New("warehouse loss apportionment: loss item already assessed")
	ErrNotAssessed         = errors.New("warehouse loss apportionment: loss item not assessed")
	ErrEntryExists         = errors.New("warehouse loss apportionment: entry already exists")
	ErrEntriesMissing      = errors.New("warehouse loss apportionment: paired entries are missing")
	ErrAlreadySettled      = errors.New("warehouse loss apportionment: loss item already settled")
	ErrNoContractVersion   = errors.New("warehouse loss apportionment: no contract version covers the loss time")
)

// Loss item states.
const (
	ItemStatusRegistered       = "registered"
	ItemStatusEvidencePending  = "evidence_pending"
	ItemStatusEvidenceReturned = "evidence_returned"
	ItemStatusAssessable       = "assessable"
	ItemStatusAssessed         = "assessed"
	ItemStatusSettled          = "settled"
)

// Carrier contract version states.
const (
	ContractStatusDraft     = "draft"
	ContractStatusEffective = "effective"
	ContractStatusReplaced  = "replaced"
)

// Evidence states.
const (
	EvidenceStatusPending  = "pending"
	EvidenceStatusAccepted = "accepted"
	EvidenceStatusReturned = "returned"
)

// Entry states.
const (
	EntryStatusUnpaired = "unpaired"
	EntryStatusPaired   = "paired"
	EntryStatusPosted   = "posted"
)

// PairStatusPosted marks a settlement pair that has been posted.
const PairStatusPosted = "posted"

// CarrierContractVersion is one version of the carrier liability contract.
type CarrierContractVersion struct {
	CarrierID      string
	Version        int
	LiabilityRatio int
	Deductible     int64
	PayableCap     int64
	Status         string
	EffectiveAt    time.Time
	ReplacedAt     time.Time
}

// LossItem is one independently assessable loss line.
type LossItem struct {
	ID              string
	CarrierID       string
	ShipmentID      string
	LossAt          time.Time
	LossAmount      int64
	Status          string
	ContractVersion int
	Payable         int64
	OurShare        int64
	AssessedAt      time.Time
}

// EvidenceItem is one material attached to a loss item.
type EvidenceItem struct {
	ID     string
	ItemID string
	Kind   string
	Status string
	At     time.Time
}

// PaymentEntry is the compensation leg for one loss item.
type PaymentEntry struct {
	ID        string
	ItemID    string
	CarrierID string
	Amount    int64
	Status    string
}

// WriteOffEntry is the inventory loss write-off leg for one loss item.
type WriteOffEntry struct {
	ID     string
	ItemID string
	Amount int64
	Status string
}

// SettlementPair links the compensation and write-off legs.
type SettlementPair struct {
	ItemID     string
	PaymentID  string
	WriteOffID string
	Status     string
	PostedAt   time.Time
}

// ApportionmentDetail is the frozen assessment result for one loss item.
type ApportionmentDetail struct {
	ItemID          string
	CarrierID       string
	ContractVersion int
	LossAmount      int64
	LiabilityRatio  int
	Deductible      int64
	PayableCap      int64
	CarrierShare    int64
	OurShare        int64
	Payable         int64
}

// WarehouseLossApportionment owns contracts, loss items, evidence and entries.
type WarehouseLossApportionment struct {
	mu          sync.Mutex
	contracts   map[string][]*CarrierContractVersion
	items       map[string]*LossItem
	details     map[string]*ApportionmentDetail
	evidence    map[string][]*EvidenceItem
	payments    map[string]*PaymentEntry
	writeoffs   map[string]*WriteOffEntry
	pairs       map[string]*SettlementPair
	paymentSeq  int
	writeoffSeq int
}

// NewWarehouseLossApportionment builds an empty apportionment ledger.
func NewWarehouseLossApportionment() *WarehouseLossApportionment {
	return &WarehouseLossApportionment{
		contracts: make(map[string][]*CarrierContractVersion),
		items:     make(map[string]*LossItem),
		details:   make(map[string]*ApportionmentDetail),
		evidence:  make(map[string][]*EvidenceItem),
		payments:  make(map[string]*PaymentEntry),
		writeoffs: make(map[string]*WriteOffEntry),
		pairs:     make(map[string]*SettlementPair),
	}
}

// RegisterContractVersion stores a carrier contract version as a draft.
func (w *WarehouseLossApportionment) RegisterContractVersion(v CarrierContractVersion) error {
	if v.LiabilityRatio < 0 || v.LiabilityRatio > 100 {
		return ErrInvalidRatio
	}
	if v.CarrierID == "" || v.Version <= 0 || v.Deductible < 0 || v.PayableCap < 0 {
		return ErrInvalidArgument
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	for _, existing := range w.contracts[v.CarrierID] {
		if existing.Version == v.Version {
			return ErrDuplicateContract
		}
	}

	registered := v
	registered.Status = ContractStatusDraft
	registered.ReplacedAt = time.Time{}
	w.contracts[v.CarrierID] = append(w.contracts[v.CarrierID], &registered)
	return nil
}

// ActivateContract makes a contract version effective at the given time.
func (w *WarehouseLossApportionment) ActivateContract(carrierID string, version int, at time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	contract := w.findContractLocked(carrierID, version)
	if contract == nil {
		return ErrContractNotFound
	}
	switch contract.Status {
	case ContractStatusEffective:
		return nil
	case ContractStatusReplaced:
		return ErrInvalidArgument
	}

	for _, existing := range w.contracts[carrierID] {
		if existing.Status != ContractStatusEffective {
			continue
		}
		if !existing.EffectiveAt.After(at) {
			existing.Status = ContractStatusReplaced
			existing.ReplacedAt = at
		}
	}

	contract.Status = ContractStatusEffective
	contract.EffectiveAt = at
	contract.ReplacedAt = time.Time{}
	return nil
}

// ContractAt returns the contract version in force for a carrier at a time.
func (w *WarehouseLossApportionment) ContractAt(carrierID string, at time.Time) (CarrierContractVersion, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	contract := w.contractAtLocked(carrierID, at)
	if contract == nil {
		return CarrierContractVersion{}, ErrNoContractVersion
	}
	return *contract, nil
}

// RegisterLossItem registers one independently assessable loss line.
func (w *WarehouseLossApportionment) RegisterLossItem(item LossItem) (LossItem, error) {
	if item.ID == "" || item.CarrierID == "" || item.LossAmount < 0 {
		return LossItem{}, ErrInvalidArgument
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if _, exists := w.items[item.ID]; exists {
		return LossItem{}, ErrDuplicateItem
	}

	registered := item
	registered.Status = ItemStatusRegistered
	registered.ContractVersion = 0
	registered.Payable = 0
	registered.OurShare = 0
	registered.AssessedAt = time.Time{}
	w.items[item.ID] = &registered
	return registered, nil
}

// SubmitEvidence attaches a material to a loss item.
func (w *WarehouseLossApportionment) SubmitEvidence(itemID string, evidence EvidenceItem) (EvidenceItem, error) {
	if evidence.ID == "" {
		return EvidenceItem{}, ErrInvalidArgument
	}
	if evidence.ItemID != "" && evidence.ItemID != itemID {
		return EvidenceItem{}, ErrInvalidArgument
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	item := w.items[itemID]
	if item == nil {
		return EvidenceItem{}, ErrItemNotFound
	}
	if item.Status == ItemStatusAssessed || item.Status == ItemStatusSettled {
		return EvidenceItem{}, ErrItemLocked
	}

	for _, existing := range w.evidence[itemID] {
		if existing.ID != evidence.ID {
			continue
		}
		if existing.Status != EvidenceStatusReturned {
			return EvidenceItem{}, ErrInvalidArgument
		}
		existing.ItemID = itemID
		existing.Kind = evidence.Kind
		existing.At = evidence.At
		existing.Status = EvidenceStatusPending
		w.refreshItemStatusLocked(item)
		return *existing, nil
	}

	submitted := evidence
	submitted.ItemID = itemID
	submitted.Status = EvidenceStatusPending
	w.evidence[itemID] = append(w.evidence[itemID], &submitted)
	w.refreshItemStatusLocked(item)
	return submitted, nil
}

// AcceptEvidence accepts one material for a loss item.
func (w *WarehouseLossApportionment) AcceptEvidence(itemID, evidenceID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	item := w.items[itemID]
	if item == nil {
		return ErrItemNotFound
	}
	if item.Status == ItemStatusAssessed || item.Status == ItemStatusSettled {
		return ErrItemLocked
	}
	evidence := w.findEvidenceLocked(itemID, evidenceID)
	if evidence == nil {
		return ErrEvidenceNotFound
	}
	switch evidence.Status {
	case EvidenceStatusAccepted:
		return nil
	case EvidenceStatusPending:
		evidence.Status = EvidenceStatusAccepted
		w.refreshItemStatusLocked(item)
		return nil
	default:
		return ErrNotAssessable
	}
}

// ReturnEvidence returns one material without touching an assessed item.
func (w *WarehouseLossApportionment) ReturnEvidence(itemID, evidenceID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	item := w.items[itemID]
	if item == nil {
		return ErrItemNotFound
	}
	if item.Status == ItemStatusAssessed || item.Status == ItemStatusSettled {
		return ErrItemLocked
	}
	evidence := w.findEvidenceLocked(itemID, evidenceID)
	if evidence == nil {
		return ErrEvidenceNotFound
	}
	evidence.Status = EvidenceStatusReturned
	w.refreshItemStatusLocked(item)
	return nil
}

// AssessItem freezes the apportionment result for one loss item.
func (w *WarehouseLossApportionment) AssessItem(itemID string) (ApportionmentDetail, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	item := w.items[itemID]
	if item == nil {
		return ApportionmentDetail{}, ErrItemNotFound
	}
	if item.Status == ItemStatusAssessed || item.Status == ItemStatusSettled {
		return ApportionmentDetail{}, ErrAlreadyAssessed
	}
	if !w.hasAcceptedEvidenceLocked(itemID) {
		return ApportionmentDetail{}, ErrNotAssessable
	}

	contract := w.contractAtLocked(item.CarrierID, item.LossAt)
	if contract == nil {
		return ApportionmentDetail{}, ErrNoContractVersion
	}

	carrierShare := applyRatio(item.LossAmount, contract.LiabilityRatio)
	if carrierShare < contract.Deductible {
		carrierShare = 0
	} else {
		carrierShare -= contract.Deductible
	}
	if carrierShare > contract.PayableCap {
		carrierShare = contract.PayableCap
	}

	detail := ApportionmentDetail{
		ItemID:          item.ID,
		CarrierID:       item.CarrierID,
		ContractVersion: contract.Version,
		LossAmount:      item.LossAmount,
		LiabilityRatio:  contract.LiabilityRatio,
		Deductible:      contract.Deductible,
		PayableCap:      contract.PayableCap,
		CarrierShare:    carrierShare,
		OurShare:        item.LossAmount - carrierShare,
		Payable:         carrierShare,
	}

	assessedAt := time.Now().UTC()
	item.Status = ItemStatusAssessed
	item.ContractVersion = detail.ContractVersion
	item.Payable = detail.Payable
	item.OurShare = detail.OurShare
	item.AssessedAt = assessedAt
	w.details[itemID] = &detail
	return detail, nil
}

// CreatePaymentEntry creates the compensation leg for an assessed item.
func (w *WarehouseLossApportionment) CreatePaymentEntry(itemID string) (PaymentEntry, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	item := w.items[itemID]
	if item == nil {
		return PaymentEntry{}, ErrItemNotFound
	}
	detail := w.details[itemID]
	if detail == nil {
		return PaymentEntry{}, ErrNotAssessed
	}
	if _, exists := w.payments[itemID]; exists {
		return PaymentEntry{}, ErrEntryExists
	}

	w.paymentSeq++
	entry := PaymentEntry{
		ID:        fmt.Sprintf("payment-%06d", w.paymentSeq),
		ItemID:    itemID,
		CarrierID: item.CarrierID,
		Amount:    detail.Payable,
		Status:    EntryStatusUnpaired,
	}
	w.payments[itemID] = &entry
	return entry, nil
}

// CreateWriteOffEntry creates the inventory loss leg for an assessed item.
func (w *WarehouseLossApportionment) CreateWriteOffEntry(itemID string) (WriteOffEntry, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	item := w.items[itemID]
	if item == nil {
		return WriteOffEntry{}, ErrItemNotFound
	}
	detail := w.details[itemID]
	if detail == nil {
		return WriteOffEntry{}, ErrNotAssessed
	}
	if _, exists := w.writeoffs[itemID]; exists {
		return WriteOffEntry{}, ErrEntryExists
	}

	w.writeoffSeq++
	entry := WriteOffEntry{
		ID:     fmt.Sprintf("writeoff-%06d", w.writeoffSeq),
		ItemID: itemID,
		Amount: detail.OurShare,
		Status: EntryStatusUnpaired,
	}
	w.writeoffs[itemID] = &entry
	return entry, nil
}

// PairAndPost pairs both legs and posts the settlement once.
func (w *WarehouseLossApportionment) PairAndPost(itemID string) (SettlementPair, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	item := w.items[itemID]
	if item == nil {
		return SettlementPair{}, ErrItemNotFound
	}
	if item.Status == ItemStatusSettled {
		return SettlementPair{}, ErrAlreadySettled
	}
	if w.details[itemID] == nil {
		return SettlementPair{}, ErrNotAssessed
	}
	payment := w.payments[itemID]
	writeOff := w.writeoffs[itemID]
	if payment == nil || writeOff == nil {
		return SettlementPair{}, ErrEntriesMissing
	}
	if existing := w.pairs[itemID]; existing != nil {
		return SettlementPair{}, ErrAlreadySettled
	}

	postedAt := time.Now().UTC()
	payment.Status = EntryStatusPosted
	writeOff.Status = EntryStatusPosted
	pair := SettlementPair{
		ItemID:     itemID,
		PaymentID:  payment.ID,
		WriteOffID: writeOff.ID,
		Status:     PairStatusPosted,
		PostedAt:   postedAt,
	}
	w.pairs[itemID] = &pair
	item.Status = ItemStatusSettled
	return pair, nil
}

// Apportionment returns the frozen assessment for a loss item.
func (w *WarehouseLossApportionment) Apportionment(itemID string) (ApportionmentDetail, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.items[itemID] == nil {
		return ApportionmentDetail{}, ErrItemNotFound
	}
	detail := w.details[itemID]
	if detail == nil {
		return ApportionmentDetail{}, ErrNotAssessed
	}
	return *detail, nil
}

// PaymentLedger returns the compensation entries of one carrier.
func (w *WarehouseLossApportionment) PaymentLedger(carrierID string) ([]PaymentEntry, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	ledger := make([]PaymentEntry, 0)
	for _, entry := range w.payments {
		if entry.CarrierID == carrierID {
			ledger = append(ledger, *entry)
		}
	}
	sort.Slice(ledger, func(i, j int) bool { return ledger[i].ID < ledger[j].ID })
	return ledger, nil
}

// Evidence returns the materials recorded for a loss item.
func (w *WarehouseLossApportionment) Evidence(itemID string) ([]EvidenceItem, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.items[itemID] == nil {
		return nil, ErrItemNotFound
	}
	items := make([]EvidenceItem, 0, len(w.evidence[itemID]))
	for _, evidence := range w.evidence[itemID] {
		items = append(items, *evidence)
	}
	return items, nil
}

// ItemStatus returns the current state of a loss item.
func (w *WarehouseLossApportionment) ItemStatus(itemID string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	item := w.items[itemID]
	if item == nil {
		return "", ErrItemNotFound
	}
	return item.Status, nil
}

// InventoryWrittenOff returns the posted inventory loss amount for an item.
func (w *WarehouseLossApportionment) InventoryWrittenOff(itemID string) (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.items[itemID] == nil {
		return 0, ErrItemNotFound
	}
	entry := w.writeoffs[itemID]
	if entry == nil || entry.Status != EntryStatusPosted {
		return 0, nil
	}
	return entry.Amount, nil
}

// PaymentEntryOf returns the compensation leg of a loss item when present.
func (w *WarehouseLossApportionment) PaymentEntryOf(itemID string) (PaymentEntry, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.items[itemID] == nil {
		return PaymentEntry{}, false, ErrItemNotFound
	}
	entry := w.payments[itemID]
	if entry == nil {
		return PaymentEntry{}, false, nil
	}
	return *entry, true, nil
}

// WriteOffEntryOf returns the inventory loss leg of a loss item when present.
func (w *WarehouseLossApportionment) WriteOffEntryOf(itemID string) (WriteOffEntry, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.items[itemID] == nil {
		return WriteOffEntry{}, false, ErrItemNotFound
	}
	entry := w.writeoffs[itemID]
	if entry == nil {
		return WriteOffEntry{}, false, nil
	}
	return *entry, true, nil
}

func (w *WarehouseLossApportionment) findContractLocked(carrierID string, version int) *CarrierContractVersion {
	for _, contract := range w.contracts[carrierID] {
		if contract.Version == version {
			return contract
		}
	}
	return nil
}

func (w *WarehouseLossApportionment) contractAtLocked(carrierID string, at time.Time) *CarrierContractVersion {
	var latest *CarrierContractVersion
	for _, contract := range w.contracts[carrierID] {
		if contract.Status == ContractStatusDraft || contract.EffectiveAt.After(at) {
			continue
		}
		if !contract.ReplacedAt.IsZero() && !at.Before(contract.ReplacedAt) {
			continue
		}
		if latest == nil || contract.EffectiveAt.After(latest.EffectiveAt) ||
			(contract.EffectiveAt.Equal(latest.EffectiveAt) && contract.Version > latest.Version) {
			latest = contract
		}
	}
	return latest
}

func (w *WarehouseLossApportionment) findEvidenceLocked(itemID, evidenceID string) *EvidenceItem {
	for _, evidence := range w.evidence[itemID] {
		if evidence.ID == evidenceID {
			return evidence
		}
	}
	return nil
}

func (w *WarehouseLossApportionment) hasAcceptedEvidenceLocked(itemID string) bool {
	for _, evidence := range w.evidence[itemID] {
		if evidence.Status == EvidenceStatusAccepted {
			return true
		}
	}
	return false
}

func (w *WarehouseLossApportionment) refreshItemStatusLocked(item *LossItem) {
	if item.Status == ItemStatusAssessed || item.Status == ItemStatusSettled {
		return
	}

	hasPending := false
	hasReturned := false
	for _, evidence := range w.evidence[item.ID] {
		switch evidence.Status {
		case EvidenceStatusAccepted:
			item.Status = ItemStatusAssessable
			return
		case EvidenceStatusPending:
			hasPending = true
		case EvidenceStatusReturned:
			hasReturned = true
		}
	}
	switch {
	case hasPending:
		item.Status = ItemStatusEvidencePending
	case hasReturned:
		item.Status = ItemStatusEvidenceReturned
	default:
		item.Status = ItemStatusRegistered
	}
}

func applyRatio(amount int64, ratio int) int64 {
	if amount <= 0 || ratio <= 0 {
		return 0
	}
	whole := amount / 100
	remainder := amount % 100
	return whole*int64(ratio) + remainder*int64(ratio)/100
}
