package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// FinanceTaxExemption determines tax exemption at invoicing time.
type FinanceTaxExemption struct {
	rates map[string]int64
}

// NewTaxExemption creates a tax exemption engine with standard rates in basis
// points per tax category.
func NewTaxExemption(rates map[string]int64) (*FinanceTaxExemption, error) {
	return nil, errNotImplemented
}

// RegisterCertificate records an exemption certificate for a customer.
func (f *FinanceTaxExemption) RegisterCertificate(customerID, certificateID string, categories []string, region string, validFrom, validTo int64) (TaxCertificate, error) {
	return TaxCertificate{}, errNotImplemented
}

// VerifyCertificate validates a certificate against a point in time.
func (f *FinanceTaxExemption) VerifyCertificate(certificateID string, at int64) (TaxCertificate, error) {
	return TaxCertificate{}, errNotImplemented
}

// RevokeCertificate revokes a certificate.
func (f *FinanceTaxExemption) RevokeCertificate(certificateID string, at int64) error {
	return errNotImplemented
}

// OpenInvoice creates an invoice for a customer and a ship-to region.
func (f *FinanceTaxExemption) OpenInvoice(invoiceID, customerID, shipTo string) (Invoice, error) {
	return Invoice{}, errNotImplemented
}

// AddLine adds a line to an invoice in pending determination state.
func (f *FinanceTaxExemption) AddLine(invoiceID, lineID, category string, amountCents int64) (InvoiceLine, error) {
	return InvoiceLine{}, errNotImplemented
}

// DetermineLine determines tax for one invoice line at a point in time.
func (f *FinanceTaxExemption) DetermineLine(invoiceID, lineID string, at int64) (LineDetermination, error) {
	return LineDetermination{}, errNotImplemented
}

// MarkPendingCertificate manually moves a line to pending certificate state
// with a provisional standard-rate determination.
func (f *FinanceTaxExemption) MarkPendingCertificate(invoiceID, lineID, reason string, at int64) (InvoiceLine, error) {
	return InvoiceLine{}, errNotImplemented
}

// SubmitRemediation records a supplementary certificate for a pending line.
func (f *FinanceTaxExemption) SubmitRemediation(invoiceID, lineID, certificateID string, at int64) (RemediationCase, error) {
	return RemediationCase{}, errNotImplemented
}

// VerifyRemediation verifies a supplementary certificate.
func (f *FinanceTaxExemption) VerifyRemediation(caseID string, at int64) (RemediationCase, error) {
	return RemediationCase{}, errNotImplemented
}

// RecalculateLine recalculates one pending certificate line after verification.
func (f *FinanceTaxExemption) RecalculateLine(caseID string, at int64) (LineDetermination, error) {
	return LineDetermination{}, errNotImplemented
}

// SendInvoice marks an invoice and all its lines as read-only.
func (f *FinanceTaxExemption) SendInvoice(invoiceID string, at int64) (Invoice, error) {
	return Invoice{}, errNotImplemented
}

// InvoiceTaxTotal returns the sum of current line taxes.
func (f *FinanceTaxExemption) InvoiceTaxTotal(invoiceID string) (int64, error) {
	return 0, errNotImplemented
}

// LineBasis returns the current determination of one line.
func (f *FinanceTaxExemption) LineBasis(invoiceID, lineID string) (LineDetermination, error) {
	return LineDetermination{}, errNotImplemented
}

// ExportByCategory returns current determinations grouped by tax category.
func (f *FinanceTaxExemption) ExportByCategory(category string) ([]LineDetermination, error) {
	return nil, errNotImplemented
}
