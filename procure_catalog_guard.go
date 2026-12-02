package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidSupplier    = errors.New("invalid supplier")
	ErrSupplierExists     = errors.New("supplier already registered")
	ErrSupplierNotFound   = errors.New("supplier not found")
	ErrSupplierUnknown    = errors.New("item supplier is not registered")
	ErrInvalidItem        = errors.New("invalid catalog item")
	ErrItemExists         = errors.New("catalog item revision already registered")
	ErrInvalidWindow      = errors.New("catalog item validity window is invalid")
	ErrCatalogFull        = errors.New("catalog item limit reached")
	ErrInvalidLine        = errors.New("invalid purchase line")
	ErrCredentialUnknown  = errors.New("exception credential not found")
	ErrCredentialUsed     = errors.New("exception credential already used")
	ErrCredentialClosed   = errors.New("exception credential already closed")
	ErrCredentialExpired  = errors.New("exception credential expired")
	ErrCredentialMismatch = errors.New("exception credential is bound to another order or line")
	ErrCredentialActive   = errors.New("an unused exception credential already exists for the line")
	ErrInvalidCredential  = errors.New("invalid exception credential")
	ErrBadSnapshot        = errors.New("malformed catalog snapshot")
)

const catalogItemLimit = 5000

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

// Purchase line verdict states.
const (
	LineStatusBlocked   = "blocked"
	LineStatusCompliant = "compliant"
	LineStatusException = "exception_approved"
)

// Exception credential states.
const (
	CredentialStatusIssued = "issued"
	CredentialStatusUsed   = "used"
	CredentialStatusClosed = "closed"
)

// Blocking reasons reported by the catalog guard.
const (
	ReasonItemMissing      = "item_missing"
	ReasonItemNotEffective = "item_not_effective"
	ReasonSupplierInactive = "supplier_inactive"
	ReasonSupplierMismatch = "supplier_mismatch"
	ReasonPriceMismatch    = "price_mismatch"
	ReasonCredentialState  = "credential_state"
)

// Supplier is one purchasing supplier and its active flag.
type Supplier struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// CatalogItem is one immutable revision of a catalog entry.
type CatalogItem struct {
	ItemID     string    `json:"item_id"`
	Revision   int       `json:"revision"`
	SupplierID string    `json:"supplier_id"`
	PriceCents int64     `json:"price_cents"`
	ValidFrom  time.Time `json:"valid_from"`
	ValidTo    time.Time `json:"valid_to"`
}

// PurchaseLine is one line submitted for catalog validation.
type PurchaseLine struct {
	LineID         string              `json:"line_id"`
	OrderID        string              `json:"order_id"`
	ItemID         string              `json:"item_id"`
	SupplierID     string              `json:"supplier_id"`
	UnitPriceCents int64               `json:"unit_price_cents"`
	Quantity       int                 `json:"quantity"`
	Splits         []PurchaseLineSplit `json:"splits,omitempty"`
}

// PurchaseLineSplit assigns one quantity and unit price of a split line to
// one catalog item.
type PurchaseLineSplit struct {
	ItemID         string `json:"item_id"`
	SupplierID     string `json:"supplier_id,omitempty"`
	Quantity       int    `json:"quantity"`
	UnitPriceCents int64  `json:"unit_price_cents"`
}

// CatalogSnapshot is the catalog content captured when a line was judged.
type CatalogSnapshot struct {
	ItemID     string    `json:"item_id"`
	Revision   int       `json:"revision"`
	SupplierID string    `json:"supplier_id"`
	PriceCents int64     `json:"price_cents"`
	ValidFrom  time.Time `json:"valid_from"`
	ValidTo    time.Time `json:"valid_to"`
	CapturedAt time.Time `json:"captured_at"`
}

// SplitVerdict is the catalog decision and snapshot of one split allocation.
type SplitVerdict struct {
	ItemID         string          `json:"item_id"`
	Revision       int             `json:"revision"`
	SupplierID     string          `json:"supplier_id"`
	Quantity       int             `json:"quantity"`
	UnitPriceCents int64           `json:"unit_price_cents"`
	AmountCents    int64           `json:"amount_cents"`
	Status         string          `json:"status"`
	Reason         string          `json:"reason"`
	Snapshot       CatalogSnapshot `json:"snapshot"`
}

// LineVerdict is the stored compliance verdict of one purchase line.
type LineVerdict struct {
	LineID           string          `json:"line_id"`
	OrderID          string          `json:"order_id"`
	ItemID           string          `json:"item_id"`
	Status           string          `json:"status"`
	Reason           string          `json:"reason"`
	Snapshot         CatalogSnapshot `json:"snapshot"`
	SubmittedAt      time.Time       `json:"submitted_at"`
	ProcessedAt      time.Time       `json:"processed_at"`
	SplitVerdicts    []SplitVerdict  `json:"split_verdicts,omitempty"`
	TotalQuantity    int             `json:"total_quantity,omitempty"`
	TotalAmountCents int64           `json:"total_amount_cents,omitempty"`
}

// ExceptionCredential is a one-time approval bound to one purchase line.
type ExceptionCredential struct {
	ID        string    `json:"id"`
	OrderID   string    `json:"order_id"`
	LineID    string    `json:"line_id"`
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Status    string    `json:"status"`
	UsedAt    time.Time `json:"used_at,omitempty"`
}

// PriceRevision is an immutable entry in the price-change ledger.
type PriceRevision struct {
	ItemID      string    `json:"item_id"`
	Revision    int       `json:"revision"`
	PriceCents  int64     `json:"price_cents"`
	EffectiveAt time.Time `json:"effective_at"`
}

// ApprovalRecord is one submitted and processed line decision.
type ApprovalRecord struct {
	LineID           string          `json:"line_id"`
	OrderID          string          `json:"order_id"`
	ItemID           string          `json:"item_id"`
	SupplierID       string          `json:"supplier_id"`
	UnitPriceCents   int64           `json:"unit_price_cents"`
	Quantity         int             `json:"quantity"`
	CredentialID     string          `json:"credential_id,omitempty"`
	SubmittedAt      time.Time       `json:"submitted_at"`
	ProcessedAt      time.Time       `json:"processed_at"`
	Status           string          `json:"status"`
	Reason           string          `json:"reason"`
	Snapshot         CatalogSnapshot `json:"snapshot"`
	SplitVerdicts    []SplitVerdict  `json:"split_verdicts,omitempty"`
	TotalAmountCents int64           `json:"total_amount_cents,omitempty"`
}

// ExceptionUsage is an immutable record of one consumed credential.
type ExceptionUsage struct {
	CredentialID string    `json:"credential_id"`
	OrderID      string    `json:"order_id"`
	LineID       string    `json:"line_id"`
	UsedAt       time.Time `json:"used_at"`
	Status       string    `json:"status"`
}

// ProcureCatalogGuard owns the catalog, suppliers, line verdicts and
// exception credentials.
type ProcureCatalogGuard struct {
	mu            sync.Mutex
	suppliers     map[string]Supplier
	items         map[string]map[int]CatalogItem
	verdicts      map[string]LineVerdict
	credentials   map[string]ExceptionCredential
	activeCredits map[string]string
	priceLedger   []PriceRevision
	approvals     []ApprovalRecord
	exceptionUses []ExceptionUsage
	seq           int
}

type snapshotPayload struct {
	Version       int                   `json:"version"`
	Suppliers     []Supplier            `json:"suppliers"`
	Items         []CatalogItem         `json:"items"`
	Verdicts      []LineVerdict         `json:"verdicts"`
	Credentials   []ExceptionCredential `json:"credentials"`
	PriceLedger   []PriceRevision       `json:"price_ledger"`
	Approvals     []ApprovalRecord      `json:"approvals"`
	ExceptionUses []ExceptionUsage      `json:"exception_uses"`
	Seq           int                   `json:"seq"`
}

// NewProcureCatalogGuard builds an empty catalog guard.
func NewProcureCatalogGuard() *ProcureCatalogGuard {
	return &ProcureCatalogGuard{
		suppliers:     make(map[string]Supplier),
		items:         make(map[string]map[int]CatalogItem),
		verdicts:      make(map[string]LineVerdict),
		credentials:   make(map[string]ExceptionCredential),
		activeCredits: make(map[string]string),
	}
}

func (g *ProcureCatalogGuard) RegisterSupplier(s Supplier) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if isBlank(s.ID) {
		return ErrInvalidSupplier
	}
	if _, exists := g.suppliers[s.ID]; exists {
		return ErrSupplierExists
	}
	if isBlank(s.Name) {
		s.Name = s.ID
	}
	g.suppliers[s.ID] = s
	return nil
}

func (g *ProcureCatalogGuard) SetSupplierActive(supplierID string, active bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if isBlank(supplierID) {
		return ErrSupplierNotFound
	}
	s, ok := g.suppliers[supplierID]
	if !ok {
		return ErrSupplierNotFound
	}
	s.Active = active
	g.suppliers[supplierID] = s
	return nil
}

func validateCatalogItemInput(item CatalogItem) error {
	if isBlank(item.ItemID) || item.Revision <= 0 || isBlank(item.SupplierID) || item.PriceCents < 0 {
		return ErrInvalidItem
	}
	if item.ValidFrom.IsZero() || item.ValidTo.IsZero() || !item.ValidFrom.Before(item.ValidTo) {
		return ErrInvalidWindow
	}
	return nil
}

func (g *ProcureCatalogGuard) RegisterItem(item CatalogItem) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if err := validateCatalogItemInput(item); err != nil {
		return err
	}
	if _, ok := g.suppliers[item.SupplierID]; !ok {
		return ErrSupplierUnknown
	}
	revisions, exists := g.items[item.ItemID]
	if exists {
		if _, duplicate := revisions[item.Revision]; duplicate {
			return ErrItemExists
		}
	} else if len(g.items) >= catalogItemLimit {
		return ErrCatalogFull
	}

	if !exists {
		revisions = make(map[int]CatalogItem)
		g.items[item.ItemID] = revisions
	}
	revisions[item.Revision] = item
	g.priceLedger = append(g.priceLedger, PriceRevision{
		ItemID:      item.ItemID,
		Revision:    item.Revision,
		PriceCents:  item.PriceCents,
		EffectiveAt: item.ValidFrom,
	})
	return nil
}

func (g *ProcureCatalogGuard) RevisePrice(itemID string, priceCents int64, at time.Time) (CatalogItem, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if isBlank(itemID) || priceCents < 0 {
		return CatalogItem{}, ErrInvalidItem
	}
	revisions, ok := g.items[itemID]
	if !ok || len(revisions) == 0 {
		return CatalogItem{}, ErrInvalidItem
	}
	if at.IsZero() {
		return CatalogItem{}, ErrInvalidWindow
	}

	latest := revisions[1]
	overallFrom := latest.ValidFrom
	overallTo := latest.ValidTo
	for revision, item := range revisions {
		if revision > latest.Revision {
			latest = item
		}
		if item.ValidTo.After(overallTo) {
			overallTo = item.ValidTo
		}
		if item.ValidFrom.Before(overallFrom) {
			overallFrom = item.ValidFrom
		}
	}
	if at.Before(overallFrom) || !at.Before(overallTo) {
		return CatalogItem{}, ErrInvalidWindow
	}

	nextRevision := latest.Revision + 1
	for {
		if _, duplicate := revisions[nextRevision]; !duplicate {
			break
		}
		nextRevision++
	}
	revised := CatalogItem{
		ItemID:     itemID,
		Revision:   nextRevision,
		SupplierID: latest.SupplierID,
		PriceCents: priceCents,
		ValidFrom:  at,
		ValidTo:    overallTo,
	}
	revisions[nextRevision] = revised
	g.priceLedger = append(g.priceLedger, PriceRevision{
		ItemID:      itemID,
		Revision:    nextRevision,
		PriceCents:  priceCents,
		EffectiveAt: at,
	})
	return revised, nil
}

func (g *ProcureCatalogGuard) CatalogSize() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.items)
}

func validatePurchaseLine(line PurchaseLine) error {
	if isBlank(line.LineID) || isBlank(line.OrderID) || isBlank(line.ItemID) || isBlank(line.SupplierID) {
		return ErrInvalidLine
	}
	if line.Quantity <= 0 || line.UnitPriceCents < 0 {
		return ErrInvalidLine
	}
	return nil
}

func splitAmountCents(quantity int, unitPriceCents int64) (int64, error) {
	if quantity <= 0 || unitPriceCents < 0 {
		return 0, ErrInvalidLine
	}
	if unitPriceCents == 0 {
		return 0, nil
	}
	if int64(quantity) > math.MaxInt64/unitPriceCents {
		return 0, ErrInvalidLine
	}
	return int64(quantity) * unitPriceCents, nil
}

func validateSplitLine(line PurchaseLine) error {
	if isBlank(line.LineID) || isBlank(line.OrderID) || len(line.Splits) == 0 || line.UnitPriceCents < 0 {
		return ErrInvalidLine
	}
	totalQuantity := 0
	var totalAmount int64
	for _, split := range line.Splits {
		supplierID := split.SupplierID
		if supplierID == "" {
			supplierID = line.SupplierID
		}
		if isBlank(split.ItemID) || isBlank(supplierID) || split.Quantity <= 0 || split.UnitPriceCents < 0 {
			return ErrInvalidLine
		}
		amount, err := splitAmountCents(split.Quantity, split.UnitPriceCents)
		if err != nil {
			return ErrInvalidLine
		}
		if totalQuantity > math.MaxInt-split.Quantity || totalAmount > math.MaxInt64-amount {
			return ErrInvalidLine
		}
		totalQuantity += split.Quantity
		totalAmount += amount
	}
	if line.Quantity > 0 && line.Quantity != totalQuantity {
		return ErrInvalidLine
	}
	return nil
}

func catalogSnapshotFor(item CatalogItem, at time.Time) CatalogSnapshot {
	return CatalogSnapshot{
		ItemID:     item.ItemID,
		Revision:   item.Revision,
		SupplierID: item.SupplierID,
		PriceCents: item.PriceCents,
		ValidFrom:  item.ValidFrom,
		ValidTo:    item.ValidTo,
		CapturedAt: at,
	}
}

func (g *ProcureCatalogGuard) governingRevisionLocked(itemID string, at time.Time) (CatalogItem, bool, bool, bool) {
	revisions, exists := g.items[itemID]
	if !exists || len(revisions) == 0 {
		return CatalogItem{}, false, false, false
	}
	var governing CatalogItem
	foundStarted := false
	for _, item := range revisions {
		if at.Before(item.ValidFrom) {
			continue
		}
		if !foundStarted || item.Revision > governing.Revision {
			governing = item
			foundStarted = true
		}
	}
	if !foundStarted {
		return CatalogItem{}, true, false, false
	}
	if !at.Before(governing.ValidTo) {
		return governing, true, false, false
	}
	return governing, true, true, true
}

func (g *ProcureCatalogGuard) judgeCatalogLineLocked(line PurchaseLine, at time.Time) (LineVerdict, error) {
	verdict := LineVerdict{
		LineID:      line.LineID,
		OrderID:     line.OrderID,
		ItemID:      line.ItemID,
		Status:      LineStatusBlocked,
		SubmittedAt: at,
		ProcessedAt: at,
	}

	item, exists, effective, _ := g.governingRevisionLocked(line.ItemID, at)
	if !exists {
		verdict.Reason = ReasonItemMissing
		return verdict, nil
	}
	if !effective {
		verdict.Reason = ReasonItemNotEffective
		return verdict, nil
	}
	verdict.Snapshot = catalogSnapshotFor(item, at)

	if line.SupplierID != item.SupplierID {
		verdict.Reason = ReasonSupplierMismatch
		return verdict, nil
	}
	supplier, ok := g.suppliers[item.SupplierID]
	if !ok || !supplier.Active {
		verdict.Reason = ReasonSupplierInactive
		return verdict, nil
	}
	if line.UnitPriceCents != item.PriceCents {
		verdict.Reason = ReasonPriceMismatch
		return verdict, nil
	}

	verdict.Status = LineStatusCompliant
	verdict.Reason = ""
	return verdict, nil
}

func (g *ProcureCatalogGuard) judgeSplitLineLocked(line PurchaseLine, at time.Time) LineVerdict {
	verdict := LineVerdict{
		LineID:      line.LineID,
		OrderID:     line.OrderID,
		ItemID:      line.ItemID,
		Status:      LineStatusCompliant,
		SubmittedAt: at,
		ProcessedAt: at,
	}
	for _, split := range line.Splits {
		supplierID := split.SupplierID
		if supplierID == "" {
			supplierID = line.SupplierID
		}
		subLine := PurchaseLine{
			LineID:         line.LineID,
			OrderID:        line.OrderID,
			ItemID:         split.ItemID,
			SupplierID:     supplierID,
			UnitPriceCents: split.UnitPriceCents,
			Quantity:       split.Quantity,
		}
		subVerdict, _ := g.judgeCatalogLineLocked(subLine, at)
		amount, _ := splitAmountCents(split.Quantity, split.UnitPriceCents)
		splitVerdict := SplitVerdict{
			ItemID:         split.ItemID,
			Revision:       subVerdict.Snapshot.Revision,
			SupplierID:     supplierID,
			Quantity:       split.Quantity,
			UnitPriceCents: split.UnitPriceCents,
			AmountCents:    amount,
			Status:         subVerdict.Status,
			Reason:         subVerdict.Reason,
			Snapshot:       subVerdict.Snapshot,
		}
		verdict.SplitVerdicts = append(verdict.SplitVerdicts, splitVerdict)
		verdict.TotalQuantity += split.Quantity
		verdict.TotalAmountCents += amount
		if subVerdict.Status != LineStatusCompliant && verdict.Status == LineStatusCompliant {
			verdict.Status = LineStatusBlocked
			verdict.Reason = subVerdict.Reason
			verdict.Snapshot = subVerdict.Snapshot
		}
	}
	if isBlank(verdict.ItemID) && len(verdict.SplitVerdicts) > 0 {
		verdict.ItemID = verdict.SplitVerdicts[0].ItemID
	}
	if verdict.Status == LineStatusCompliant && len(verdict.SplitVerdicts) > 0 {
		verdict.Snapshot = verdict.SplitVerdicts[0].Snapshot
	}
	return verdict
}

func cloneVerdict(verdict LineVerdict) LineVerdict {
	cloned := verdict
	cloned.SplitVerdicts = append([]SplitVerdict(nil), verdict.SplitVerdicts...)
	return cloned
}

func (g *ProcureCatalogGuard) ValidateLine(line PurchaseLine, at time.Time) (LineVerdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if isBlank(line.LineID) {
		return LineVerdict{}, ErrInvalidLine
	}
	if stored, ok := g.verdicts[line.LineID]; ok {
		return cloneVerdict(stored), nil
	}
	if len(line.Splits) > 0 {
		if err := validateSplitLine(line); err != nil {
			return LineVerdict{}, err
		}
		verdict := g.judgeSplitLineLocked(line, at)
		g.verdicts[line.LineID] = cloneVerdict(verdict)
		g.approvals = append(g.approvals, approvalFromVerdict(line, verdict, ""))
		return cloneVerdict(verdict), nil
	}
	if err := validatePurchaseLine(line); err != nil {
		return LineVerdict{}, err
	}

	verdict, err := g.judgeCatalogLineLocked(line, at)
	if err != nil {
		return LineVerdict{}, err
	}
	g.verdicts[line.LineID] = cloneVerdict(verdict)
	g.approvals = append(g.approvals, approvalFromVerdict(line, verdict, ""))
	return verdict, nil
}

func (g *ProcureCatalogGuard) LineResult(lineID string) (LineVerdict, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	v, ok := g.verdicts[lineID]
	return cloneVerdict(v), ok
}

func credentialSlot(orderID, lineID string) string {
	return orderID + "\x00" + lineID
}

func (g *ProcureCatalogGuard) IssueException(orderID, lineID string, issuedAt, expiresAt time.Time) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if isBlank(orderID) || isBlank(lineID) || issuedAt.IsZero() || expiresAt.IsZero() || !issuedAt.Before(expiresAt) {
		return "", ErrInvalidCredential
	}
	if credentialID, ok := g.activeCredits[credentialSlot(orderID, lineID)]; ok {
		if credential, exists := g.credentials[credentialID]; exists && credential.Status == CredentialStatusIssued {
			return "", ErrCredentialActive
		}
	}

	var credentialID string
	for {
		g.seq++
		credentialID = fmt.Sprintf("exception-%d", g.seq)
		if _, exists := g.credentials[credentialID]; !exists {
			break
		}
	}
	g.credentials[credentialID] = ExceptionCredential{
		ID:        credentialID,
		OrderID:   orderID,
		LineID:    lineID,
		IssuedAt:  issuedAt,
		ExpiresAt: expiresAt,
		Status:    CredentialStatusIssued,
	}
	g.activeCredits[credentialSlot(orderID, lineID)] = credentialID
	return credentialID, nil
}

func (g *ProcureCatalogGuard) Credential(credentialID string) (ExceptionCredential, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	c, ok := g.credentials[credentialID]
	return c, ok
}

func approvalFromVerdict(line PurchaseLine, verdict LineVerdict, credentialID string) ApprovalRecord {
	approval := ApprovalRecord{
		LineID:           line.LineID,
		OrderID:          line.OrderID,
		ItemID:           verdict.ItemID,
		SupplierID:       line.SupplierID,
		UnitPriceCents:   line.UnitPriceCents,
		Quantity:         verdict.TotalQuantity,
		CredentialID:     credentialID,
		SubmittedAt:      verdict.SubmittedAt,
		ProcessedAt:      verdict.ProcessedAt,
		Status:           verdict.Status,
		Reason:           verdict.Reason,
		Snapshot:         verdict.Snapshot,
		SplitVerdicts:    append([]SplitVerdict(nil), verdict.SplitVerdicts...),
		TotalAmountCents: verdict.TotalAmountCents,
	}
	if approval.ItemID == "" {
		approval.ItemID = line.ItemID
	}
	if approval.Quantity == 0 {
		approval.Quantity = line.Quantity
	}
	return approval
}

func (g *ProcureCatalogGuard) UseException(credentialID string, line PurchaseLine, at time.Time) (LineVerdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	credential, ok := g.credentials[credentialID]
	if !ok {
		return LineVerdict{}, ErrCredentialUnknown
	}
	switch credential.Status {
	case CredentialStatusUsed:
		return LineVerdict{}, ErrCredentialUsed
	case CredentialStatusClosed:
		return LineVerdict{}, ErrCredentialClosed
	case CredentialStatusIssued:
	default:
		return LineVerdict{}, ErrInvalidCredential
	}
	if !at.Before(credential.ExpiresAt) {
		return LineVerdict{}, ErrCredentialExpired
	}
	if at.Before(credential.IssuedAt) {
		return LineVerdict{}, ErrInvalidCredential
	}
	if credential.OrderID != line.OrderID || credential.LineID != line.LineID {
		return LineVerdict{}, ErrCredentialMismatch
	}
	if len(line.Splits) > 0 {
		if err := validateSplitLine(line); err != nil {
			return LineVerdict{}, err
		}
	} else if err := validatePurchaseLine(line); err != nil {
		return LineVerdict{}, err
	}

	verdict := LineVerdict{
		LineID:      line.LineID,
		OrderID:     line.OrderID,
		ItemID:      line.ItemID,
		Status:      LineStatusException,
		SubmittedAt: at,
		ProcessedAt: at,
	}
	previous, hasPrevious := g.verdicts[line.LineID]
	if hasPrevious {
		verdict.SubmittedAt = previous.SubmittedAt
		verdict.SplitVerdicts = append([]SplitVerdict(nil), previous.SplitVerdicts...)
		verdict.TotalQuantity = previous.TotalQuantity
		verdict.TotalAmountCents = previous.TotalAmountCents
		if isBlank(verdict.ItemID) {
			verdict.ItemID = previous.ItemID
		}
		if !previous.Snapshot.CapturedAt.IsZero() {
			verdict.Snapshot = previous.Snapshot
		}
	}
	if len(line.Splits) > 0 && len(verdict.SplitVerdicts) == 0 {
		splitVerdict := g.judgeSplitLineLocked(line, at)
		verdict.SplitVerdicts = append([]SplitVerdict(nil), splitVerdict.SplitVerdicts...)
		verdict.TotalQuantity = splitVerdict.TotalQuantity
		verdict.TotalAmountCents = splitVerdict.TotalAmountCents
		if isBlank(verdict.ItemID) {
			verdict.ItemID = splitVerdict.ItemID
		}
	}
	if verdict.Snapshot.CapturedAt.IsZero() {
		if item, exists, effective, _ := g.governingRevisionLocked(line.ItemID, at); exists && effective {
			verdict.Snapshot = catalogSnapshotFor(item, at)
		}
	}

	credential.Status = CredentialStatusUsed
	credential.UsedAt = at
	g.credentials[credentialID] = credential
	delete(g.activeCredits, credentialSlot(credential.OrderID, credential.LineID))
	g.verdicts[line.LineID] = cloneVerdict(verdict)
	g.exceptionUses = append(g.exceptionUses, ExceptionUsage{
		CredentialID: credentialID,
		OrderID:      credential.OrderID,
		LineID:       credential.LineID,
		UsedAt:       at,
		Status:       CredentialStatusUsed,
	})
	g.approvals = append(g.approvals, approvalFromVerdict(line, verdict, credentialID))
	return cloneVerdict(verdict), nil
}

func (g *ProcureCatalogGuard) CloseException(credentialID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	credential, ok := g.credentials[credentialID]
	if !ok {
		return ErrCredentialUnknown
	}
	switch credential.Status {
	case CredentialStatusUsed:
		return ErrCredentialUsed
	case CredentialStatusClosed:
		return ErrCredentialClosed
	case CredentialStatusIssued:
	default:
		return ErrInvalidCredential
	}
	credential.Status = CredentialStatusClosed
	g.credentials[credentialID] = credential
	delete(g.activeCredits, credentialSlot(credential.OrderID, credential.LineID))
	return nil
}

// PriceHistory returns the append-only price ledger for one catalog item.
func (g *ProcureCatalogGuard) PriceHistory(itemID string) []PriceRevision {
	g.mu.Lock()
	defer g.mu.Unlock()
	result := make([]PriceRevision, 0)
	for _, revision := range g.priceLedger {
		if revision.ItemID == itemID {
			result = append(result, revision)
		}
	}
	return result
}

// ApprovalHistory returns all submitted and processed decisions for one line.
func (g *ProcureCatalogGuard) ApprovalHistory(lineID string) []ApprovalRecord {
	g.mu.Lock()
	defer g.mu.Unlock()
	result := make([]ApprovalRecord, 0)
	for _, approval := range g.approvals {
		if approval.LineID == lineID {
			cloned := approval
			cloned.SplitVerdicts = append([]SplitVerdict(nil), approval.SplitVerdicts...)
			result = append(result, cloned)
		}
	}
	return result
}

// ExceptionUsageList returns the append-only credential consumption ledger.
func (g *ProcureCatalogGuard) ExceptionUsageList() []ExceptionUsage {
	g.mu.Lock()
	defer g.mu.Unlock()
	result := make([]ExceptionUsage, len(g.exceptionUses))
	copy(result, g.exceptionUses)
	return result
}

func (g *ProcureCatalogGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	payload := snapshotPayload{Version: 1, Seq: g.seq}
	for _, supplier := range g.suppliers {
		payload.Suppliers = append(payload.Suppliers, supplier)
	}
	itemIDs := make([]string, 0, len(g.items))
	for itemID := range g.items {
		itemIDs = append(itemIDs, itemID)
	}
	sort.Strings(itemIDs)
	for _, itemID := range itemIDs {
		revisions := g.items[itemID]
		numbers := make([]int, 0, len(revisions))
		for revision := range revisions {
			numbers = append(numbers, revision)
		}
		sort.Ints(numbers)
		for _, revision := range numbers {
			payload.Items = append(payload.Items, revisions[revision])
		}
	}
	lineIDs := make([]string, 0, len(g.verdicts))
	for lineID := range g.verdicts {
		lineIDs = append(lineIDs, lineID)
	}
	sort.Strings(lineIDs)
	for _, lineID := range lineIDs {
		payload.Verdicts = append(payload.Verdicts, g.verdicts[lineID])
	}
	credentialIDs := make([]string, 0, len(g.credentials))
	for credentialID := range g.credentials {
		credentialIDs = append(credentialIDs, credentialID)
	}
	sort.Strings(credentialIDs)
	for _, credentialID := range credentialIDs {
		payload.Credentials = append(payload.Credentials, g.credentials[credentialID])
	}
	payload.PriceLedger = append(payload.PriceLedger, g.priceLedger...)
	payload.Approvals = append(payload.Approvals, g.approvals...)
	payload.ExceptionUses = append(payload.ExceptionUses, g.exceptionUses...)
	sort.Slice(payload.Suppliers, func(i, j int) bool { return payload.Suppliers[i].ID < payload.Suppliers[j].ID })

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

func validVerdictStatus(status string) bool {
	return status == LineStatusBlocked || status == LineStatusCompliant || status == LineStatusException
}

func validCredentialStatus(status string) bool {
	return status == CredentialStatusIssued || status == CredentialStatusUsed || status == CredentialStatusClosed
}

func splitVerdictTotals(splits []SplitVerdict) (int, int64, bool) {
	totalQuantity := 0
	var totalAmount int64
	for _, split := range splits {
		if split.ItemID == "" || split.SupplierID == "" || split.Quantity <= 0 || split.UnitPriceCents < 0 || split.AmountCents < 0 || !validVerdictStatus(split.Status) {
			return 0, 0, false
		}
		amount, err := splitAmountCents(split.Quantity, split.UnitPriceCents)
		if err != nil || amount != split.AmountCents {
			return 0, 0, false
		}
		if totalQuantity > math.MaxInt-split.Quantity || totalAmount > math.MaxInt64-amount {
			return 0, 0, false
		}
		totalQuantity += split.Quantity
		totalAmount += amount
	}
	return totalQuantity, totalAmount, true
}

func (g *ProcureCatalogGuard) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != 1 {
		return ErrBadSnapshot
	}
	if payload.Seq < 0 {
		return ErrBadSnapshot
	}

	suppliers := make(map[string]Supplier)
	for _, supplier := range payload.Suppliers {
		if isBlank(supplier.ID) {
			return ErrBadSnapshot
		}
		if _, exists := suppliers[supplier.ID]; exists {
			return ErrBadSnapshot
		}
		if isBlank(supplier.Name) {
			supplier.Name = supplier.ID
		}
		suppliers[supplier.ID] = supplier
	}

	items := make(map[string]map[int]CatalogItem)
	for _, item := range payload.Items {
		if err := validateCatalogItemInput(item); err != nil {
			return ErrBadSnapshot
		}
		if _, ok := suppliers[item.SupplierID]; !ok {
			return ErrBadSnapshot
		}
		revisions, exists := items[item.ItemID]
		if !exists {
			if len(items) >= catalogItemLimit {
				return ErrBadSnapshot
			}
			revisions = make(map[int]CatalogItem)
			items[item.ItemID] = revisions
		}
		if _, duplicate := revisions[item.Revision]; duplicate {
			return ErrBadSnapshot
		}
		revisions[item.Revision] = item
	}

	verdicts := make(map[string]LineVerdict)
	for _, verdict := range payload.Verdicts {
		if isBlank(verdict.LineID) || !validVerdictStatus(verdict.Status) {
			return ErrBadSnapshot
		}
		if len(verdict.SplitVerdicts) > 0 {
			quantity, amount, ok := splitVerdictTotals(verdict.SplitVerdicts)
			if !ok || quantity != verdict.TotalQuantity || amount != verdict.TotalAmountCents {
				return ErrBadSnapshot
			}
		}
		if _, duplicate := verdicts[verdict.LineID]; duplicate {
			return ErrBadSnapshot
		}
		verdicts[verdict.LineID] = verdict
	}

	credentials := make(map[string]ExceptionCredential)
	activeCredits := make(map[string]string)
	for _, credential := range payload.Credentials {
		if isBlank(credential.ID) || isBlank(credential.OrderID) || isBlank(credential.LineID) || !validCredentialStatus(credential.Status) {
			return ErrBadSnapshot
		}
		if credential.IssuedAt.IsZero() || credential.ExpiresAt.IsZero() || !credential.IssuedAt.Before(credential.ExpiresAt) {
			return ErrBadSnapshot
		}
		if _, duplicate := credentials[credential.ID]; duplicate {
			return ErrBadSnapshot
		}
		credentials[credential.ID] = credential
		if credential.Status == CredentialStatusIssued {
			slot := credentialSlot(credential.OrderID, credential.LineID)
			if _, duplicate := activeCredits[slot]; duplicate {
				return ErrBadSnapshot
			}
			activeCredits[slot] = credential.ID
		}
	}

	for _, revision := range payload.PriceLedger {
		if isBlank(revision.ItemID) || revision.Revision <= 0 || revision.PriceCents < 0 || revision.EffectiveAt.IsZero() {
			return ErrBadSnapshot
		}
		itemRevisions, ok := items[revision.ItemID]
		if !ok {
			return ErrBadSnapshot
		}
		item, ok := itemRevisions[revision.Revision]
		if !ok || item.PriceCents != revision.PriceCents || !item.ValidFrom.Equal(revision.EffectiveAt) {
			return ErrBadSnapshot
		}
	}
	for _, approval := range payload.Approvals {
		if isBlank(approval.LineID) || isBlank(approval.OrderID) || !validVerdictStatus(approval.Status) {
			return ErrBadSnapshot
		}
		if len(approval.SplitVerdicts) > 0 {
			_, amount, ok := splitVerdictTotals(approval.SplitVerdicts)
			if !ok || amount != approval.TotalAmountCents {
				return ErrBadSnapshot
			}
		}
	}
	uses := make(map[string]bool)
	for _, usage := range payload.ExceptionUses {
		if isBlank(usage.CredentialID) || isBlank(usage.OrderID) || isBlank(usage.LineID) || usage.UsedAt.IsZero() || usage.Status != CredentialStatusUsed {
			return ErrBadSnapshot
		}
		if _, ok := credentials[usage.CredentialID]; !ok {
			return ErrBadSnapshot
		}
		credential := credentials[usage.CredentialID]
		if credential.Status != CredentialStatusUsed || credential.OrderID != usage.OrderID || credential.LineID != usage.LineID || !credential.UsedAt.Equal(usage.UsedAt) {
			return ErrBadSnapshot
		}
		if uses[usage.CredentialID] {
			return ErrBadSnapshot
		}
		uses[usage.CredentialID] = true
	}
	for _, credential := range credentials {
		used := credential.Status == CredentialStatusUsed
		if used != uses[credential.ID] {
			return ErrBadSnapshot
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.suppliers = suppliers
	g.items = items
	g.verdicts = verdicts
	g.credentials = credentials
	g.activeCredits = activeCredits
	g.priceLedger = append([]PriceRevision(nil), payload.PriceLedger...)
	g.approvals = append([]ApprovalRecord(nil), payload.Approvals...)
	g.exceptionUses = append([]ExceptionUsage(nil), payload.ExceptionUses...)
	g.seq = payload.Seq
	return nil
}
