package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrInvalidTaxConfig        = errors.New("invalid tax config")
	ErrInvalidCertificate      = errors.New("invalid certificate")
	ErrCertificateExists       = errors.New("certificate already exists")
	ErrCertificateNotFound     = errors.New("certificate not found")
	ErrCertificateNotYetValid  = errors.New("certificate not yet valid")
	ErrCertificateExpired      = errors.New("certificate expired")
	ErrCertificateRevoked      = errors.New("certificate revoked")
	ErrCertificateCustomer     = errors.New("certificate belongs to another customer")
	ErrCertificateCategory     = errors.New("certificate does not cover tax category")
	ErrInvoiceExists           = errors.New("invoice already exists")
	ErrInvoiceNotFound         = errors.New("invoice not found")
	ErrInvoiceSent             = errors.New("invoice already sent")
	ErrLineExists              = errors.New("invoice line already exists")
	ErrLineNotFound            = errors.New("invoice line not found")
	ErrUnknownTaxCategory      = errors.New("unknown tax category")
	ErrInvalidAmount           = errors.New("invalid amount")
	ErrLineAlreadyDetermined   = errors.New("invoice line already determined")
	ErrNoDetermination         = errors.New("no determination for invoice line")
	ErrRemediationExists       = errors.New("open remediation already exists")
	ErrRemediationNotFound     = errors.New("remediation case not found")
	ErrCaseNotVerified         = errors.New("remediation case not verified")
	ErrCaseAlreadyRecalculated = errors.New("remediation case already recalculated")
	ErrRemediationRejected     = errors.New("remediation rejected")
	ErrRestoreFailed           = errors.New("restore failed")

	errInvalidInput = errors.New("invalid input")
)

// CertificateState describes a tax exemption certificate.
type CertificateState string

const (
	CertificatePending CertificateState = "pending_verification"
	CertificateValid   CertificateState = "valid"
	CertificateExpired CertificateState = "expired"
	CertificateRevoked CertificateState = "revoked"
)

// TaxCertificate is a customer exemption certificate version.
type TaxCertificate struct {
	CertificateID string
	CustomerID    string
	Categories    []string
	Region        string
	ValidFrom     int64
	ValidTo       int64
	State         CertificateState
	Version       int
}

// LineState describes the tax determination state of one invoice line.
type LineState string

const (
	LinePendingDetermination LineState = "pending_determination"
	LineDetermined           LineState = "determined"
	LinePendingCertificate   LineState = "pending_certificate"
)

// Invoice is a billing document.
type Invoice struct {
	InvoiceID  string
	CustomerID string
	ShipTo     string
	Sent       bool
	SentAt     int64
}

// InvoiceLine is one taxable line of an invoice.
type InvoiceLine struct {
	InvoiceID   string
	LineID      string
	Category    string
	AmountCents int64
	State       LineState
	Version     int
}

// LineDetermination is the immutable basis recorded when a line is determined.
type LineDetermination struct {
	InvoiceID          string
	LineID             string
	LineVersion        int
	CertificateID      string
	CertificateVersion int
	ShipTo             string
	Category           string
	Exempt             bool
	PendingCertificate bool
	Reason             string
	TaxRateBps         int64
	TaxCents           int64
	DeterminedAt       int64
}

const (
	RemediationSubmitted    = "submitted"
	RemediationVerified     = "verified"
	RemediationRecalculated = "recalculated"
	RemediationRejected     = "rejected"
)

// RemediationCase is a supplementary certificate submission for one line.
type RemediationCase struct {
	CaseID        string
	InvoiceID     string
	LineID        string
	CertificateID string
	State         string
	SubmittedAt   int64
}

type certificateRecord struct {
	certificate TaxCertificate
	verifiedAt  int64
	hasVerified bool
}

type invoiceRecord struct {
	invoice   Invoice
	lineOrder []string
	lines     map[string]*lineRecord
}

type lineRecord struct {
	line           InvoiceLine
	determinations []LineDetermination
	openCaseID     string
}

type remediationRecord struct {
	caseInfo RemediationCase
}

type certificateSelection struct {
	record *certificateRecord
	usable bool
	reason string
}

// FinanceTaxExemption determines tax exemption at invoicing time.
type FinanceTaxExemption struct {
	mu           sync.Mutex
	rates        map[string]int64
	certificates map[string]*certificateRecord
	invoices     map[string]*invoiceRecord
	remediations map[string]*remediationRecord
	nextCaseID   int64
}

// NewTaxExemption creates a tax exemption engine with standard rates in basis
// points per tax category.
func NewTaxExemption(rates map[string]int64) (*FinanceTaxExemption, error) {
	if len(rates) == 0 {
		return nil, ErrInvalidTaxConfig
	}

	configuredRates := make(map[string]int64, len(rates))
	for category, rateBps := range rates {
		if category == "" || rateBps < 0 {
			return nil, ErrInvalidTaxConfig
		}
		configuredRates[category] = rateBps
	}

	return &FinanceTaxExemption{
		rates:        configuredRates,
		certificates: make(map[string]*certificateRecord),
		invoices:     make(map[string]*invoiceRecord),
		remediations: make(map[string]*remediationRecord),
	}, nil
}

// RegisterCertificate records an exemption certificate for a customer.
func (f *FinanceTaxExemption) RegisterCertificate(customerID, certificateID string, categories []string, region string, validFrom, validTo int64) (TaxCertificate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if customerID == "" || certificateID == "" || region == "" || validFrom > validTo || len(categories) == 0 {
		return TaxCertificate{}, ErrInvalidCertificate
	}
	for _, category := range categories {
		if category == "" {
			return TaxCertificate{}, ErrInvalidCertificate
		}
	}
	if _, exists := f.certificates[certificateID]; exists {
		return TaxCertificate{}, ErrCertificateExists
	}

	certificate := TaxCertificate{
		CertificateID: certificateID,
		CustomerID:    customerID,
		Categories:    append([]string(nil), categories...),
		Region:        region,
		ValidFrom:     validFrom,
		ValidTo:       validTo,
		State:         CertificatePending,
		Version:       1,
	}
	record := &certificateRecord{certificate: certificate}
	f.certificates[certificateID] = record
	return cloneCertificate(record), nil
}

// VerifyCertificate validates a certificate against a point in time.
func (f *FinanceTaxExemption) VerifyCertificate(certificateID string, at int64) (TaxCertificate, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, exists := f.certificates[certificateID]
	if !exists {
		return TaxCertificate{}, ErrCertificateNotFound
	}

	if record.certificate.State == CertificateRevoked {
		return cloneCertificate(record), ErrCertificateRevoked
	}
	if record.certificate.State == CertificateExpired || at > record.certificate.ValidTo {
		record.certificate.State = CertificateExpired
		return cloneCertificate(record), ErrCertificateExpired
	}
	if at < record.certificate.ValidFrom {
		return cloneCertificate(record), ErrCertificateNotYetValid
	}

	record.certificate.State = CertificateValid
	record.hasVerified = true
	record.verifiedAt = at
	return cloneCertificate(record), nil
}

// RevokeCertificate revokes a certificate.
func (f *FinanceTaxExemption) RevokeCertificate(certificateID string, at int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, exists := f.certificates[certificateID]
	if !exists {
		return ErrCertificateNotFound
	}
	record.certificate.State = CertificateRevoked
	return nil
}

// OpenInvoice creates an invoice for a customer and a ship-to region.
func (f *FinanceTaxExemption) OpenInvoice(invoiceID, customerID, shipTo string) (Invoice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if invoiceID == "" || customerID == "" || shipTo == "" {
		return Invoice{}, errInvalidInput
	}
	if _, exists := f.invoices[invoiceID]; exists {
		return Invoice{}, ErrInvoiceExists
	}

	invoice := Invoice{
		InvoiceID:  invoiceID,
		CustomerID: customerID,
		ShipTo:     shipTo,
	}
	f.invoices[invoiceID] = &invoiceRecord{
		invoice:   invoice,
		lineOrder: make([]string, 0),
		lines:     make(map[string]*lineRecord),
	}
	return invoice, nil
}

// AddLine adds a line to an invoice in pending determination state.
func (f *FinanceTaxExemption) AddLine(invoiceID, lineID, category string, amountCents int64) (InvoiceLine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	invoiceRecord, exists := f.invoices[invoiceID]
	if !exists {
		return InvoiceLine{}, ErrInvoiceNotFound
	}
	if invoiceRecord.invoice.Sent {
		return InvoiceLine{}, ErrInvoiceSent
	}
	if lineID == "" {
		return InvoiceLine{}, errInvalidInput
	}
	if _, knownCategory := f.rates[category]; !knownCategory {
		return InvoiceLine{}, ErrUnknownTaxCategory
	}
	if amountCents <= 0 {
		return InvoiceLine{}, ErrInvalidAmount
	}
	if _, exists := invoiceRecord.lines[lineID]; exists {
		return InvoiceLine{}, ErrLineExists
	}

	line := InvoiceLine{
		InvoiceID:   invoiceID,
		LineID:      lineID,
		Category:    category,
		AmountCents: amountCents,
		State:       LinePendingDetermination,
	}
	invoiceRecord.lines[lineID] = &lineRecord{line: line}
	invoiceRecord.lineOrder = append(invoiceRecord.lineOrder, lineID)
	return line, nil
}

// DetermineLine determines tax for one invoice line at a point in time.
func (f *FinanceTaxExemption) DetermineLine(invoiceID, lineID string, at int64) (LineDetermination, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	invoiceRecord, line, err := f.getInvoiceLine(invoiceID, lineID)
	if err != nil {
		return LineDetermination{}, err
	}
	if invoiceRecord.invoice.Sent {
		return LineDetermination{}, ErrInvoiceSent
	}
	if len(line.determinations) > 0 {
		return LineDetermination{}, ErrLineAlreadyDetermined
	}

	category := line.line.Category
	rateBps := f.rates[category]
	basis := LineDetermination{
		InvoiceID:    invoiceID,
		LineID:       lineID,
		LineVersion:  1,
		ShipTo:       invoiceRecord.invoice.ShipTo,
		Category:     category,
		TaxRateBps:   rateBps,
		TaxCents:     calculateTaxCents(line.line.AmountCents, rateBps),
		DeterminedAt: at,
	}

	selection, found := f.selectCertificate(
		invoiceRecord.invoice.CustomerID,
		category,
		invoiceRecord.invoice.ShipTo,
		at,
	)
	if found && selection.usable {
		basis.CertificateID = selection.record.certificate.CertificateID
		basis.CertificateVersion = selection.record.certificate.Version
		basis.Exempt = true
		basis.TaxCents = 0
	} else if found {
		basis.CertificateID = selection.record.certificate.CertificateID
		basis.CertificateVersion = selection.record.certificate.Version
		basis.PendingCertificate = true
		basis.Reason = selection.reason
	}

	line.determinations = append(line.determinations, basis)
	line.line.Version = basis.LineVersion
	if basis.PendingCertificate {
		line.line.State = LinePendingCertificate
	} else {
		line.line.State = LineDetermined
	}
	return basis, nil
}

// MarkPendingCertificate manually moves a line to pending certificate state
// with a provisional standard-rate determination.
func (f *FinanceTaxExemption) MarkPendingCertificate(invoiceID, lineID, reason string, at int64) (InvoiceLine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	invoiceRecord, line, err := f.getInvoiceLine(invoiceID, lineID)
	if err != nil {
		return InvoiceLine{}, err
	}
	if invoiceRecord.invoice.Sent {
		return InvoiceLine{}, ErrInvoiceSent
	}
	if len(line.determinations) > 0 {
		return InvoiceLine{}, ErrLineAlreadyDetermined
	}

	rateBps := f.rates[line.line.Category]
	basis := LineDetermination{
		InvoiceID:          invoiceID,
		LineID:             lineID,
		LineVersion:        1,
		ShipTo:             invoiceRecord.invoice.ShipTo,
		Category:           line.line.Category,
		PendingCertificate: true,
		Reason:             reason,
		TaxRateBps:         rateBps,
		TaxCents:           calculateTaxCents(line.line.AmountCents, rateBps),
		DeterminedAt:       at,
	}
	line.determinations = append(line.determinations, basis)
	line.line.State = LinePendingCertificate
	line.line.Version = basis.LineVersion
	return line.line, nil
}

// SubmitRemediation records a supplementary certificate for a pending line.
func (f *FinanceTaxExemption) SubmitRemediation(invoiceID, lineID, certificateID string, at int64) (RemediationCase, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	invoiceRecord, line, err := f.getInvoiceLine(invoiceID, lineID)
	if err != nil {
		return RemediationCase{}, err
	}
	if invoiceRecord.invoice.Sent {
		return RemediationCase{}, ErrInvoiceSent
	}

	certificateRecord, exists := f.certificates[certificateID]
	if !exists {
		return RemediationCase{}, ErrCertificateNotFound
	}
	if certificateRecord.certificate.CustomerID != invoiceRecord.invoice.CustomerID {
		return RemediationCase{}, ErrCertificateCustomer
	}
	if line.line.State != LinePendingCertificate {
		if len(line.determinations) > 0 {
			return RemediationCase{}, ErrLineAlreadyDetermined
		}
		return RemediationCase{}, ErrNoDetermination
	}
	if line.openCaseID != "" {
		if openCase, exists := f.remediations[line.openCaseID]; exists {
			if openCase.caseInfo.State == RemediationSubmitted || openCase.caseInfo.State == RemediationVerified {
				return RemediationCase{}, ErrRemediationExists
			}
		}
		line.openCaseID = ""
	}

	f.nextCaseID++
	caseID := fmt.Sprintf("remediation-case-%d", f.nextCaseID)
	caseInfo := RemediationCase{
		CaseID:        caseID,
		InvoiceID:     invoiceID,
		LineID:        lineID,
		CertificateID: certificateID,
		State:         RemediationSubmitted,
		SubmittedAt:   at,
	}
	f.remediations[caseID] = &remediationRecord{caseInfo: caseInfo}
	line.openCaseID = caseID
	return caseInfo, nil
}

// VerifyRemediation verifies a supplementary certificate.
func (f *FinanceTaxExemption) VerifyRemediation(caseID string, at int64) (RemediationCase, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	caseRecord, exists := f.remediations[caseID]
	if !exists {
		return RemediationCase{}, ErrRemediationNotFound
	}

	switch caseRecord.caseInfo.State {
	case RemediationVerified:
		return caseRecord.caseInfo, nil
	case RemediationRecalculated:
		return RemediationCase{}, ErrCaseAlreadyRecalculated
	case RemediationRejected:
		return caseRecord.caseInfo, ErrRemediationRejected
	case RemediationSubmitted:
	default:
		return RemediationCase{}, ErrRemediationNotFound
	}

	invoiceRecord, line, err := f.getInvoiceLine(caseRecord.caseInfo.InvoiceID, caseRecord.caseInfo.LineID)
	if err != nil {
		return RemediationCase{}, err
	}
	certificateRecord, exists := f.certificates[caseRecord.caseInfo.CertificateID]
	if !exists {
		return RemediationCase{}, ErrCertificateNotFound
	}

	selection := evaluateCertificate(
		certificateRecord,
		invoiceRecord.invoice.CustomerID,
		line.line.Category,
		invoiceRecord.invoice.ShipTo,
		at,
	)
	if !selection.usable {
		if selection.reason == "certificate_expired" {
			certificateRecord.certificate.State = CertificateExpired
		} else if selection.reason == "certificate_revoked" {
			certificateRecord.certificate.State = CertificateRevoked
		}
		caseRecord.caseInfo.State = RemediationRejected
		line.openCaseID = ""
		return caseRecord.caseInfo, ErrRemediationRejected
	}

	caseRecord.caseInfo.State = RemediationVerified
	return caseRecord.caseInfo, nil
}

// RecalculateLine recalculates one pending certificate line after verification.
func (f *FinanceTaxExemption) RecalculateLine(caseID string, at int64) (LineDetermination, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	caseRecord, exists := f.remediations[caseID]
	if !exists {
		return LineDetermination{}, ErrRemediationNotFound
	}
	switch caseRecord.caseInfo.State {
	case RemediationSubmitted:
		return LineDetermination{}, ErrCaseNotVerified
	case RemediationRejected:
		return LineDetermination{}, ErrRemediationRejected
	case RemediationRecalculated:
		return LineDetermination{}, ErrCaseAlreadyRecalculated
	case RemediationVerified:
	default:
		return LineDetermination{}, ErrRemediationNotFound
	}

	invoiceRecord, line, err := f.getInvoiceLine(caseRecord.caseInfo.InvoiceID, caseRecord.caseInfo.LineID)
	if err != nil {
		return LineDetermination{}, err
	}
	if invoiceRecord.invoice.Sent {
		return LineDetermination{}, ErrInvoiceSent
	}

	certificateRecord, exists := f.certificates[caseRecord.caseInfo.CertificateID]
	if !exists {
		return LineDetermination{}, ErrCertificateNotFound
	}
	selection := evaluateCertificate(
		certificateRecord,
		invoiceRecord.invoice.CustomerID,
		line.line.Category,
		invoiceRecord.invoice.ShipTo,
		at,
	)
	if !selection.usable {
		return LineDetermination{}, certificateFailureError(selection.reason)
	}

	nextVersion := line.line.Version + 1
	rateBps := f.rates[line.line.Category]
	basis := LineDetermination{
		InvoiceID:          caseRecord.caseInfo.InvoiceID,
		LineID:             caseRecord.caseInfo.LineID,
		LineVersion:        nextVersion,
		CertificateID:      caseRecord.caseInfo.CertificateID,
		CertificateVersion: certificateRecord.certificate.Version,
		ShipTo:             invoiceRecord.invoice.ShipTo,
		Category:           line.line.Category,
		Exempt:             true,
		PendingCertificate: false,
		Reason:             "",
		TaxRateBps:         rateBps,
		TaxCents:           0,
		DeterminedAt:       at,
	}

	line.determinations = append(line.determinations, basis)
	line.line.State = LineDetermined
	line.line.Version = nextVersion
	line.openCaseID = ""
	caseRecord.caseInfo.State = RemediationRecalculated
	return basis, nil
}

// SendInvoice marks an invoice and all its lines as read-only.
func (f *FinanceTaxExemption) SendInvoice(invoiceID string, at int64) (Invoice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	invoiceRecord, exists := f.invoices[invoiceID]
	if !exists {
		return Invoice{}, ErrInvoiceNotFound
	}
	if invoiceRecord.invoice.Sent {
		return Invoice{}, ErrInvoiceSent
	}

	invoiceRecord.invoice.Sent = true
	invoiceRecord.invoice.SentAt = at
	return invoiceRecord.invoice, nil
}

// InvoiceTaxTotal returns the sum of current line taxes.
func (f *FinanceTaxExemption) InvoiceTaxTotal(invoiceID string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	invoiceRecord, exists := f.invoices[invoiceID]
	if !exists {
		return 0, ErrInvoiceNotFound
	}

	var totalCents int64
	for _, lineID := range invoiceRecord.lineOrder {
		line := invoiceRecord.lines[lineID]
		if len(line.determinations) == 0 {
			return 0, ErrNoDetermination
		}
		current := line.determinations[len(line.determinations)-1]
		totalCents += current.TaxCents
	}
	return totalCents, nil
}

// LineBasis returns the current determination of one line.
func (f *FinanceTaxExemption) LineBasis(invoiceID, lineID string) (LineDetermination, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	_, line, err := f.getInvoiceLine(invoiceID, lineID)
	if err != nil {
		return LineDetermination{}, err
	}
	if len(line.determinations) == 0 {
		return LineDetermination{}, ErrNoDetermination
	}
	return line.determinations[len(line.determinations)-1], nil
}

// ExportByCategory returns current determinations grouped by tax category.
func (f *FinanceTaxExemption) ExportByCategory(category string) ([]LineDetermination, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	rows := make([]LineDetermination, 0)
	for _, invoiceRecord := range f.invoices {
		for _, line := range invoiceRecord.lines {
			if len(line.determinations) == 0 {
				continue
			}
			current := line.determinations[len(line.determinations)-1]
			if current.Category == category {
				rows = append(rows, current)
			}
		}
	}

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].InvoiceID != rows[j].InvoiceID {
			return rows[i].InvoiceID < rows[j].InvoiceID
		}
		return rows[i].LineID < rows[j].LineID
	})
	return rows, nil
}

func (f *FinanceTaxExemption) getInvoiceLine(invoiceID, lineID string) (*invoiceRecord, *lineRecord, error) {
	invoiceRecord, exists := f.invoices[invoiceID]
	if !exists {
		return nil, nil, ErrInvoiceNotFound
	}
	line, exists := invoiceRecord.lines[lineID]
	if !exists {
		return nil, nil, ErrLineNotFound
	}
	return invoiceRecord, line, nil
}

func cloneCertificate(record *certificateRecord) TaxCertificate {
	certificate := record.certificate
	certificate.Categories = append([]string(nil), record.certificate.Categories...)
	return certificate
}

func containsCategory(categories []string, category string) bool {
	for _, declaredCategory := range categories {
		if declaredCategory == category {
			return true
		}
	}
	return false
}

func calculateTaxCents(amountCents, rateBps int64) int64 {
	return amountCents * rateBps / 10000
}

func evaluateCertificate(record *certificateRecord, customerID, category, shipTo string, at int64) certificateSelection {
	certificate := record.certificate
	selection := certificateSelection{record: record}

	if certificate.CustomerID != customerID || !containsCategory(certificate.Categories, category) {
		return selection
	}
	if certificate.Region != shipTo {
		selection.reason = "ship_to_region_mismatch"
		return selection
	}
	if certificate.State == CertificateRevoked {
		selection.reason = "certificate_revoked"
		return selection
	}
	if !record.hasVerified {
		selection.reason = "certificate_not_verified"
		return selection
	}
	if at < certificate.ValidFrom {
		selection.reason = "certificate_not_yet_valid"
		return selection
	}
	if at > certificate.ValidTo || certificate.State == CertificateExpired {
		selection.reason = "certificate_expired"
		return selection
	}

	selection.usable = true
	return selection
}

func (f *FinanceTaxExemption) selectCertificate(customerID, category, shipTo string, at int64) (certificateSelection, bool) {
	candidates := make([]certificateSelection, 0)
	for _, record := range f.certificates {
		certificate := record.certificate
		if certificate.CustomerID != customerID || !containsCategory(certificate.Categories, category) {
			continue
		}
		candidates = append(candidates, evaluateCertificate(record, customerID, category, shipTo, at))
	}
	if len(candidates) == 0 {
		return certificateSelection{}, false
	}

	usable := make([]certificateSelection, 0)
	regionBlocked := make([]certificateSelection, 0)
	regionMismatched := make([]certificateSelection, 0)
	for _, selection := range candidates {
		switch {
		case selection.usable:
			usable = append(usable, selection)
		case selection.reason == "ship_to_region_mismatch":
			regionMismatched = append(regionMismatched, selection)
		default:
			regionBlocked = append(regionBlocked, selection)
		}
	}

	if len(usable) > 0 {
		prioritizeCertificates(usable)
		return usable[0], true
	}
	if len(regionBlocked) > 0 {
		prioritizeCertificates(regionBlocked)
		return regionBlocked[0], true
	}
	prioritizeCertificates(regionMismatched)
	return regionMismatched[0], true
}

func prioritizeCertificates(selections []certificateSelection) {
	sort.SliceStable(selections, func(i, j int) bool {
		left := selections[i].record.certificate
		right := selections[j].record.certificate
		leftRecord := selections[i].record
		rightRecord := selections[j].record

		if leftRecord.verifiedAt != rightRecord.verifiedAt {
			return leftRecord.verifiedAt > rightRecord.verifiedAt
		}
		if len(left.Categories) != len(right.Categories) {
			return len(left.Categories) < len(right.Categories)
		}
		return left.CertificateID < right.CertificateID
	})
}

func certificateFailureError(reason string) error {
	switch reason {
	case "certificate_revoked":
		return ErrCertificateRevoked
	case "certificate_not_verified":
		return ErrCertificateNotYetValid
	case "certificate_not_yet_valid":
		return ErrCertificateNotYetValid
	case "certificate_expired":
		return ErrCertificateExpired
	case "ship_to_region_mismatch":
		return ErrCertificateCategory
	default:
		return ErrInvalidCertificate
	}
}
