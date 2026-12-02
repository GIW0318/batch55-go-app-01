package task

import (
	"errors"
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

var errNotImplemented = errors.New("warehouse loss apportionment: not implemented")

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
	return errNotImplemented
}

// ActivateContract makes a contract version effective at the given time.
func (w *WarehouseLossApportionment) ActivateContract(carrierID string, version int, at time.Time) error {
	return errNotImplemented
}

// ContractAt returns the contract version in force for a carrier at a time.
func (w *WarehouseLossApportionment) ContractAt(carrierID string, at time.Time) (CarrierContractVersion, error) {
	return CarrierContractVersion{}, errNotImplemented
}

// RegisterLossItem registers one independently assessable loss line.
func (w *WarehouseLossApportionment) RegisterLossItem(item LossItem) (LossItem, error) {
	return LossItem{}, errNotImplemented
}

// SubmitEvidence attaches a material to a loss item.
func (w *WarehouseLossApportionment) SubmitEvidence(itemID string, evidence EvidenceItem) (EvidenceItem, error) {
	return EvidenceItem{}, errNotImplemented
}

// AcceptEvidence accepts one material for a loss item.
func (w *WarehouseLossApportionment) AcceptEvidence(itemID, evidenceID string) error {
	return errNotImplemented
}

// ReturnEvidence returns one material without touching an assessed item.
func (w *WarehouseLossApportionment) ReturnEvidence(itemID, evidenceID string) error {
	return errNotImplemented
}

// AssessItem freezes the apportionment result for one loss item.
func (w *WarehouseLossApportionment) AssessItem(itemID string) (ApportionmentDetail, error) {
	return ApportionmentDetail{}, errNotImplemented
}

// CreatePaymentEntry creates the compensation leg for an assessed item.
func (w *WarehouseLossApportionment) CreatePaymentEntry(itemID string) (PaymentEntry, error) {
	return PaymentEntry{}, errNotImplemented
}

// CreateWriteOffEntry creates the inventory loss leg for an assessed item.
func (w *WarehouseLossApportionment) CreateWriteOffEntry(itemID string) (WriteOffEntry, error) {
	return WriteOffEntry{}, errNotImplemented
}

// PairAndPost pairs both legs and posts the settlement once.
func (w *WarehouseLossApportionment) PairAndPost(itemID string) (SettlementPair, error) {
	return SettlementPair{}, errNotImplemented
}

// Apportionment returns the frozen assessment for a loss item.
func (w *WarehouseLossApportionment) Apportionment(itemID string) (ApportionmentDetail, error) {
	return ApportionmentDetail{}, errNotImplemented
}

// PaymentLedger returns the compensation entries of one carrier.
func (w *WarehouseLossApportionment) PaymentLedger(carrierID string) ([]PaymentEntry, error) {
	return nil, errNotImplemented
}

// Evidence returns the materials recorded for a loss item.
func (w *WarehouseLossApportionment) Evidence(itemID string) ([]EvidenceItem, error) {
	return nil, errNotImplemented
}

// ItemStatus returns the current state of a loss item.
func (w *WarehouseLossApportionment) ItemStatus(itemID string) (string, error) {
	return "", errNotImplemented
}

// InventoryWrittenOff returns the posted inventory loss amount for an item.
func (w *WarehouseLossApportionment) InventoryWrittenOff(itemID string) (int64, error) {
	return 0, errNotImplemented
}

// PaymentEntryOf returns the compensation leg of a loss item when present.
func (w *WarehouseLossApportionment) PaymentEntryOf(itemID string) (PaymentEntry, bool, error) {
	return PaymentEntry{}, false, errNotImplemented
}

// WriteOffEntryOf returns the inventory loss leg of a loss item when present.
func (w *WarehouseLossApportionment) WriteOffEntryOf(itemID string) (WriteOffEntry, bool, error) {
	return WriteOffEntry{}, false, errNotImplemented
}
