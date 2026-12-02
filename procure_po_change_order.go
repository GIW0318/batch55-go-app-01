package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

// Net-increase bands are expressed in cents.
const (
	BandOneMaxCents   int64 = 5_000_000  // 5 万元
	BandTwoMaxCents   int64 = 10_000_000 // 10 万元
	BandThreeMaxCents int64 = 20_000_000 // 20 万元
)

const (
	poStatusDraft   = "draft"
	poStatusIssued  = "issued"
	changeDraft     = "draft"
	changeApproval  = "pending_approval"
	changeAck       = "pending_ack"
	changeEffective = "effective"
	changeWithdrawn = "withdrawn"
)

var (
	ErrPONotFound        = errors.New("procure: purchase order not found")
	ErrPODuplicate       = errors.New("procure: purchase order already exists")
	ErrPONotIssued       = errors.New("procure: purchase order is not issued")
	ErrLineNotFound      = errors.New("procure: purchase order line not found")
	ErrLineDuplicate     = errors.New("procure: purchase order line already exists")
	ErrLineLocked        = errors.New("procure: received line is locked")
	ErrChangeNotFound    = errors.New("procure: change order not found")
	ErrChangeOpen        = errors.New("procure: another change order is still open")
	ErrChangeNotDraft    = errors.New("procure: change order is not in draft")
	ErrNoChanges         = errors.New("procure: change order has no line changes")
	ErrChangeNotPending  = errors.New("procure: change order is not awaiting approval")
	ErrChangeEffective   = errors.New("procure: change order is already effective")
	ErrSnapshotInvalid   = errors.New("procure: snapshot is invalid")
	ErrChangeDuplicate   = errors.New("procure: change order already exists")
	ErrLineNotLocked     = fmt.Errorf("procure: replacement source line is not locked: %w", ErrLineLocked)
	ErrInvalidLineChange = errors.New("procure: invalid line change")
)

// POLine is one purchase order line. ReceivedQty greater than zero locks the
// whole line against quantity and price changes.
type POLine struct {
	LineID         string
	SKU            string
	Quantity       int
	UnitPriceCents int64
	ReceivedQty    int
	Locked         bool
}

// PurchaseOrder is one version of a purchase order.
type PurchaseOrder struct {
	POID           string
	Version        int
	Status         string
	Lines          []POLine
	ApprovedLayers int
	TotalCents     int64
}

// LineChange declares a quantity and price change for an existing line, or a
// replacement line for a locked line.
type LineChange struct {
	LineID            string
	NewQuantity       int
	NewUnitPriceCents int64
	NewLine           bool
	SKU               string
}

// ChangeOrder is the only vehicle that may modify an issued purchase order.
type ChangeOrder struct {
	ChangeID         string
	POID             string
	BaseVersion      int
	Status           string
	Changes          []LineChange
	NetIncreaseCents int64
	AddedLayers      int
}

type purchaseOrderRecord struct {
	versions         []*PurchaseOrder
	effectiveVersion int
}

// ProcurePoChangeOrder owns purchase orders, their version chain and changes.
type ProcurePoChangeOrder struct {
	mu      sync.Mutex
	orders  map[string]*purchaseOrderRecord
	changes map[string]*ChangeOrder
}

type purchaseOrderSnapshot struct {
	Versions         []PurchaseOrder `json:"versions"`
	EffectiveVersion int             `json:"effective_version"`
}

type procureSnapshot struct {
	PurchaseOrders map[string]purchaseOrderSnapshot `json:"purchase_orders"`
	Changes        map[string]ChangeOrder           `json:"changes"`
}

// NewProcurePoChangeOrder creates an empty purchase order change service.
func NewProcurePoChangeOrder() *ProcurePoChangeOrder {
	return &ProcurePoChangeOrder{
		orders:  make(map[string]*purchaseOrderRecord),
		changes: make(map[string]*ChangeOrder),
	}
}

// CreatePurchaseOrder creates a draft purchase order and locks received lines.
func (s *ProcurePoChangeOrder) CreatePurchaseOrder(poID string, lines []POLine, approvedLayers int) (*PurchaseOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.orders == nil {
		s.orders = make(map[string]*purchaseOrderRecord)
	}
	if _, exists := s.orders[poID]; exists {
		return nil, ErrPODuplicate
	}
	if approvedLayers < 0 {
		return nil, ErrInvalidLineChange
	}

	copied := make([]POLine, 0, len(lines))
	seen := make(map[string]struct{}, len(lines))
	var total int64
	for _, line := range lines {
		if line.Quantity < 0 || line.UnitPriceCents < 0 || line.ReceivedQty < 0 {
			return nil, ErrInvalidLineChange
		}
		if _, exists := seen[line.LineID]; exists {
			return nil, ErrLineDuplicate
		}
		seen[line.LineID] = struct{}{}
		if line.ReceivedQty > 0 {
			line.Locked = true
		}
		total += int64(line.Quantity) * line.UnitPriceCents
		copied = append(copied, line)
	}

	po := &PurchaseOrder{
		POID:           poID,
		Version:        1,
		Status:         poStatusDraft,
		Lines:          copied,
		ApprovedLayers: approvedLayers,
		TotalCents:     total,
	}
	s.orders[poID] = &purchaseOrderRecord{versions: []*PurchaseOrder{po}, effectiveVersion: 0}
	return clonePurchaseOrder(po), nil
}

// IssuePurchaseOrder moves a draft purchase order to issued.
func (s *ProcurePoChangeOrder) IssuePurchaseOrder(poID string) (*PurchaseOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.orders[poID]
	if !ok {
		return nil, ErrPONotFound
	}
	po := record.current()
	if po.Status == poStatusIssued {
		return clonePurchaseOrder(po), nil
	}
	if po.Status != poStatusDraft {
		return nil, ErrPONotIssued
	}
	po.Status = poStatusIssued
	return clonePurchaseOrder(po), nil
}

// OpenChangeOrder opens the single open change order of an issued PO.
func (s *ProcurePoChangeOrder) OpenChangeOrder(changeID, poID string) (*ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.changes == nil {
		s.changes = make(map[string]*ChangeOrder)
	}
	record, ok := s.orders[poID]
	if !ok {
		return nil, ErrPONotFound
	}
	if record.current().Status != poStatusIssued {
		return nil, ErrPONotIssued
	}
	for _, change := range s.changes {
		if change.POID == poID && isOpenChangeStatus(change.Status) {
			return nil, ErrChangeOpen
		}
	}
	if _, exists := s.changes[changeID]; exists {
		return nil, ErrChangeDuplicate
	}

	change := &ChangeOrder{
		ChangeID:    changeID,
		POID:        poID,
		BaseVersion: record.current().Version,
		Status:      changeDraft,
		Changes:     []LineChange{},
	}
	s.changes[changeID] = change
	return cloneChangeOrder(change), nil
}

// DeclareLineChange declares a quantity and unit price change on one line.
func (s *ProcurePoChangeOrder) DeclareLineChange(changeID, lineID string, newQuantity int, newUnitPriceCents int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	change, ok := s.changes[changeID]
	if !ok {
		return ErrChangeNotFound
	}
	if change.Status != changeDraft {
		return ErrChangeNotDraft
	}
	if newQuantity < 0 || newUnitPriceCents < 0 {
		return ErrInvalidLineChange
	}

	base, err := s.baseVersion(change)
	if err != nil {
		return err
	}
	line, ok := findPOLine(base, lineID)
	if !ok {
		return ErrLineNotFound
	}
	if line.Locked {
		return ErrLineLocked
	}

	for i := range change.Changes {
		if !change.Changes[i].NewLine && change.Changes[i].LineID == lineID {
			change.Changes[i].NewQuantity = newQuantity
			change.Changes[i].NewUnitPriceCents = newUnitPriceCents
			change.NetIncreaseCents = 0
			return nil
		}
	}
	change.Changes = append(change.Changes, LineChange{
		LineID:            lineID,
		NewQuantity:       newQuantity,
		NewUnitPriceCents: newUnitPriceCents,
	})
	change.NetIncreaseCents = 0
	return nil
}

// AddReplacementLine adds a new line instead of changing a locked line.
func (s *ProcurePoChangeOrder) AddReplacementLine(changeID, lockedLineID, newLineID, sku string, quantity int, unitPriceCents int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	change, ok := s.changes[changeID]
	if !ok {
		return ErrChangeNotFound
	}
	if change.Status != changeDraft {
		return ErrChangeNotDraft
	}
	if quantity < 0 || unitPriceCents < 0 {
		return ErrInvalidLineChange
	}

	base, err := s.baseVersion(change)
	if err != nil {
		return err
	}
	lockedLine, ok := findPOLine(base, lockedLineID)
	if !ok {
		return ErrLineNotFound
	}
	if !lockedLine.Locked {
		return ErrLineNotLocked
	}
	for _, line := range base.Lines {
		if line.LineID == newLineID {
			return ErrLineDuplicate
		}
	}
	for _, declared := range change.Changes {
		if declared.NewLine && declared.LineID == newLineID {
			return ErrLineDuplicate
		}
	}

	change.Changes = append(change.Changes, LineChange{
		LineID:            newLineID,
		NewQuantity:       quantity,
		NewUnitPriceCents: unitPriceCents,
		NewLine:           true,
		SKU:               sku,
	})
	change.NetIncreaseCents = 0
	return nil
}

// ComputeNetIncrease returns the net increase of the unlocked line changes.
func (s *ProcurePoChangeOrder) ComputeNetIncrease(changeID string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	change, ok := s.changes[changeID]
	if !ok {
		return 0, ErrChangeNotFound
	}
	base, err := s.baseVersion(change)
	if err != nil {
		return 0, err
	}
	return computeNetIncrease(base, change)
}

// SubmitChange validates line locks and moves the change into approval.
func (s *ProcurePoChangeOrder) SubmitChange(changeID string) (*ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	change, ok := s.changes[changeID]
	if !ok {
		return nil, ErrChangeNotFound
	}
	if change.Status != changeDraft {
		return nil, ErrChangeNotDraft
	}
	if len(change.Changes) == 0 {
		return nil, ErrNoChanges
	}
	base, err := s.baseVersion(change)
	if err != nil {
		return nil, err
	}
	if err := validateLineChanges(base, change); err != nil {
		return nil, err
	}
	net, err := computeNetIncrease(base, change)
	if err != nil {
		return nil, err
	}

	change.NetIncreaseCents = net
	change.AddedLayers = additionalLayers(net)
	change.Status = changeApproval
	return cloneChangeOrder(change), nil
}

// ApproveChange moves a submitted change to supplier acknowledgment.
func (s *ProcurePoChangeOrder) ApproveChange(changeID string) (*ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	change, ok := s.changes[changeID]
	if !ok {
		return nil, ErrChangeNotFound
	}
	if change.Status == changeAck {
		return cloneChangeOrder(change), nil
	}
	if change.Status != changeApproval {
		return nil, ErrChangeNotPending
	}
	change.Status = changeAck
	return cloneChangeOrder(change), nil
}

// AcknowledgeChange records the supplier receipt and switches the version.
func (s *ProcurePoChangeOrder) AcknowledgeChange(changeID string) (*ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	change, ok := s.changes[changeID]
	if !ok {
		return nil, ErrChangeNotFound
	}
	if change.Status == changeEffective {
		return cloneChangeOrder(change), nil
	}
	if change.Status != changeAck {
		return nil, ErrChangeNotPending
	}
	record, ok := s.orders[change.POID]
	if !ok {
		return nil, ErrPONotFound
	}
	base, err := s.baseVersion(change)
	if err != nil {
		return nil, err
	}
	if err := validateLineChanges(base, change); err != nil {
		return nil, err
	}

	next := clonePurchaseOrder(base)
	if err := applyLineChanges(next, change); err != nil {
		return nil, err
	}
	effective := record.current()
	next.POID = change.POID
	next.Version = effective.Version + 1
	next.Status = poStatusIssued
	next.ApprovedLayers = effective.ApprovedLayers + change.AddedLayers
	next.TotalCents = totalPurchaseOrder(next)

	record.versions = append(record.versions, next)
	record.effectiveVersion = len(record.versions) - 1
	change.Status = changeEffective
	return cloneChangeOrder(change), nil
}

// WithdrawChange withdraws a change that has not taken effect yet.
func (s *ProcurePoChangeOrder) WithdrawChange(changeID string) (*ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	change, ok := s.changes[changeID]
	if !ok {
		return nil, ErrChangeNotFound
	}
	if change.Status == changeEffective {
		return nil, ErrChangeEffective
	}
	if change.Status == changeWithdrawn {
		return cloneChangeOrder(change), nil
	}
	if change.Status != changeDraft && change.Status != changeApproval && change.Status != changeAck {
		return nil, ErrChangeNotPending
	}
	change.Status = changeWithdrawn
	return cloneChangeOrder(change), nil
}

// Change returns the current change order view.
func (s *ProcurePoChangeOrder) Change(changeID string) (*ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	change, ok := s.changes[changeID]
	if !ok {
		return nil, ErrChangeNotFound
	}
	return cloneChangeOrder(change), nil
}

// EffectiveVersion returns the version currently effective for ordering.
func (s *ProcurePoChangeOrder) EffectiveVersion(poID string) (*PurchaseOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.orders[poID]
	if !ok {
		return nil, ErrPONotFound
	}
	return clonePurchaseOrder(record.current()), nil
}

// Versions returns the purchase order version chain, oldest first.
func (s *ProcurePoChangeOrder) Versions(poID string) ([]PurchaseOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.orders[poID]
	if !ok {
		return nil, ErrPONotFound
	}
	versions := make([]PurchaseOrder, 0, len(record.versions))
	for _, version := range record.versions {
		versions = append(versions, *clonePurchaseOrder(version))
	}
	return versions, nil
}

// ExportSnapshot serializes purchase orders, changes and the version chain.
func (s *ProcurePoChangeOrder) ExportSnapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot := procureSnapshot{
		PurchaseOrders: make(map[string]purchaseOrderSnapshot, len(s.orders)),
		Changes:        make(map[string]ChangeOrder, len(s.changes)),
	}
	for poID, record := range s.orders {
		versions := make([]PurchaseOrder, 0, len(record.versions))
		for _, version := range record.versions {
			versions = append(versions, *clonePurchaseOrder(version))
		}
		snapshot.PurchaseOrders[poID] = purchaseOrderSnapshot{
			Versions:         versions,
			EffectiveVersion: record.effectiveVersion,
		}
	}
	for changeID, change := range s.changes {
		snapshot.Changes[changeID] = *cloneChangeOrder(change)
	}
	return json.Marshal(snapshot)
}

// RestoreSnapshot restores a previously exported snapshot.
func (s *ProcurePoChangeOrder) RestoreSnapshot(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var snapshot procureSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrSnapshotInvalid
	}
	if snapshot.PurchaseOrders == nil || snapshot.Changes == nil {
		return ErrSnapshotInvalid
	}

	orders := make(map[string]*purchaseOrderRecord, len(snapshot.PurchaseOrders))
	for poID, stored := range snapshot.PurchaseOrders {
		if len(stored.Versions) == 0 ||
			stored.EffectiveVersion < 0 ||
			stored.EffectiveVersion >= len(stored.Versions) {
			return ErrSnapshotInvalid
		}
		versions := make([]*PurchaseOrder, 0, len(stored.Versions))
		seenVersions := make(map[int]struct{}, len(stored.Versions))
		for _, storedVersion := range stored.Versions {
			version := clonePurchaseOrder(&storedVersion)
			if version.POID != poID || version.Version <= 0 {
				return ErrSnapshotInvalid
			}
			if _, exists := seenVersions[version.Version]; exists {
				return ErrSnapshotInvalid
			}
			seenVersions[version.Version] = struct{}{}
			if err := validatePurchaseOrder(version); err != nil {
				return ErrSnapshotInvalid
			}
			versions = append(versions, version)
		}
		orders[poID] = &purchaseOrderRecord{
			versions:         versions,
			effectiveVersion: stored.EffectiveVersion,
		}
	}

	changes := make(map[string]*ChangeOrder, len(snapshot.Changes))
	openByPO := make(map[string]bool)
	for changeID, stored := range snapshot.Changes {
		change := cloneChangeOrder(&stored)
		if change.ChangeID != changeID || change.POID == "" {
			return ErrSnapshotInvalid
		}
		record, ok := orders[change.POID]
		if !ok {
			return ErrSnapshotInvalid
		}
		base, ok := versionByNumber(record, change.BaseVersion)
		if !ok {
			return ErrSnapshotInvalid
		}
		if !validChangeStatus(change.Status) {
			return ErrSnapshotInvalid
		}
		if isOpenChangeStatus(change.Status) && change.BaseVersion != record.current().Version {
			return ErrSnapshotInvalid
		}
		if err := validateStoredChange(base, change); err != nil {
			return ErrSnapshotInvalid
		}
		if isOpenChangeStatus(change.Status) {
			if openByPO[change.POID] {
				return ErrSnapshotInvalid
			}
			openByPO[change.POID] = true
		}
		changes[changeID] = change
	}

	s.orders = orders
	s.changes = changes
	return nil
}

func (record *purchaseOrderRecord) current() *PurchaseOrder {
	return record.versions[record.effectiveVersion]
}

func clonePurchaseOrder(po *PurchaseOrder) *PurchaseOrder {
	if po == nil {
		return nil
	}
	cloned := *po
	if po.Lines != nil {
		cloned.Lines = append(make([]POLine, 0, len(po.Lines)), po.Lines...)
	}
	return &cloned
}

func cloneChangeOrder(change *ChangeOrder) *ChangeOrder {
	if change == nil {
		return nil
	}
	cloned := *change
	if change.Changes != nil {
		cloned.Changes = append(make([]LineChange, 0, len(change.Changes)), change.Changes...)
	}
	return &cloned
}

func (s *ProcurePoChangeOrder) baseVersion(change *ChangeOrder) (*PurchaseOrder, error) {
	record, ok := s.orders[change.POID]
	if !ok {
		return nil, ErrPONotFound
	}
	base, ok := versionByNumber(record, change.BaseVersion)
	if !ok {
		return nil, ErrSnapshotInvalid
	}
	return base, nil
}

func versionByNumber(record *purchaseOrderRecord, version int) (*PurchaseOrder, bool) {
	for _, candidate := range record.versions {
		if candidate.Version == version {
			return candidate, true
		}
	}
	return nil, false
}

func findPOLine(po *PurchaseOrder, lineID string) (POLine, bool) {
	for _, line := range po.Lines {
		if line.LineID == lineID {
			return line, true
		}
	}
	return POLine{}, false
}

func findPOLineIndex(po *PurchaseOrder, lineID string) int {
	for i := range po.Lines {
		if po.Lines[i].LineID == lineID {
			return i
		}
	}
	return -1
}

func isOpenChangeStatus(status string) bool {
	return status == changeDraft || status == changeApproval || status == changeAck
}

func validChangeStatus(status string) bool {
	return isOpenChangeStatus(status) || status == changeEffective || status == changeWithdrawn
}

func computeNetIncrease(base *PurchaseOrder, change *ChangeOrder) (int64, error) {
	var net int64
	for _, declared := range change.Changes {
		if declared.NewLine {
			net += int64(declared.NewQuantity) * declared.NewUnitPriceCents
			continue
		}
		line, ok := findPOLine(base, declared.LineID)
		if !ok {
			return 0, ErrLineNotFound
		}
		if line.Locked {
			continue
		}
		oldAmount := int64(line.Quantity) * line.UnitPriceCents
		newAmount := int64(declared.NewQuantity) * declared.NewUnitPriceCents
		net += newAmount - oldAmount
	}
	return net, nil
}

func validateLineChanges(base *PurchaseOrder, change *ChangeOrder) error {
	seenNewLines := make(map[string]struct{})
	for _, declared := range change.Changes {
		if declared.NewQuantity < 0 || declared.NewUnitPriceCents < 0 {
			return ErrInvalidLineChange
		}
		if declared.NewLine {
			if _, exists := seenNewLines[declared.LineID]; exists {
				return ErrLineDuplicate
			}
			seenNewLines[declared.LineID] = struct{}{}
			if _, exists := findPOLine(base, declared.LineID); exists {
				return ErrLineDuplicate
			}
			continue
		}
		line, ok := findPOLine(base, declared.LineID)
		if !ok {
			return ErrLineNotFound
		}
		if line.Locked {
			return ErrLineLocked
		}
	}
	return nil
}

func validateStoredChange(base *PurchaseOrder, change *ChangeOrder) error {
	if change.AddedLayers < 0 {
		return ErrSnapshotInvalid
	}
	return validateLineChanges(base, change)
}

func applyLineChanges(po *PurchaseOrder, change *ChangeOrder) error {
	for _, declared := range change.Changes {
		if declared.NewLine {
			if findPOLineIndex(po, declared.LineID) >= 0 {
				return ErrLineDuplicate
			}
			po.Lines = append(po.Lines, POLine{
				LineID:         declared.LineID,
				SKU:            declared.SKU,
				Quantity:       declared.NewQuantity,
				UnitPriceCents: declared.NewUnitPriceCents,
				ReceivedQty:    0,
				Locked:         false,
			})
			continue
		}
		index := findPOLineIndex(po, declared.LineID)
		if index < 0 {
			return ErrLineNotFound
		}
		if po.Lines[index].Locked {
			return ErrLineLocked
		}
		po.Lines[index].Quantity = declared.NewQuantity
		po.Lines[index].UnitPriceCents = declared.NewUnitPriceCents
	}
	return nil
}

func additionalLayers(netIncreaseCents int64) int {
	if netIncreaseCents <= 0 {
		return 0
	}
	if netIncreaseCents <= BandOneMaxCents {
		return 1
	}
	if netIncreaseCents <= BandTwoMaxCents {
		return 2
	}
	if netIncreaseCents <= BandThreeMaxCents {
		return 3
	}
	return 4
}

func totalPurchaseOrder(po *PurchaseOrder) int64 {
	var total int64
	for _, line := range po.Lines {
		total += int64(line.Quantity) * line.UnitPriceCents
	}
	return total
}

func validatePurchaseOrder(po *PurchaseOrder) error {
	if po.Status != poStatusDraft && po.Status != poStatusIssued {
		return ErrSnapshotInvalid
	}
	seen := make(map[string]struct{}, len(po.Lines))
	for i := range po.Lines {
		line := &po.Lines[i]
		if line.Quantity < 0 || line.UnitPriceCents < 0 || line.ReceivedQty < 0 {
			return ErrSnapshotInvalid
		}
		if _, exists := seen[line.LineID]; exists {
			return ErrSnapshotInvalid
		}
		seen[line.LineID] = struct{}{}
		if line.ReceivedQty > 0 {
			line.Locked = true
		}
	}
	if po.TotalCents != totalPurchaseOrder(po) {
		return ErrSnapshotInvalid
	}
	if po.ApprovedLayers < 0 {
		return ErrSnapshotInvalid
	}
	return nil
}
