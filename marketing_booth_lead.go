package task

import "errors"

// errNotImplemented marks behaviour that this delivery does not provide yet.
var errNotImplemented = errors.New("marketing booth lead: not implemented")

var (
	ErrLeadNotFound      = errors.New("marketing booth lead: lead not found")
	ErrBoothFull         = errors.New("marketing booth lead: booth lead limit reached")
	ErrNoEligibleLeads   = errors.New("marketing booth lead: no eligible leads")
	ErrBatchNotFound     = errors.New("marketing booth lead: export batch not found")
	ErrBatchNotSealed    = errors.New("marketing booth lead: export batch is not sealed")
	ErrInvalidTransition = errors.New("marketing booth lead: invalid state transition")
	ErrInvalidInput      = errors.New("marketing booth lead: invalid input")
)

// LeadStatus is the lifecycle state of a booth lead.
type LeadStatus string

const (
	LeadScanned      LeadStatus = "scanned"
	LeadSupplemented LeadStatus = "supplemented"
	LeadExportable   LeadStatus = "exportable"
	LeadSealed       LeadStatus = "sealed"
	LeadWithdrawn    LeadStatus = "withdrawn"
)

// ConsentStatus is the consent state attached to a lead.
type ConsentStatus string

const (
	ConsentGranted   ConsentStatus = "granted"
	ConsentWithdrawn ConsentStatus = "withdrawn"
)

// BatchStatus is the lifecycle state of an export batch.
type BatchStatus string

const (
	BatchBuilding  BatchStatus = "building"
	BatchSealed    BatchStatus = "sealed"
	BatchDelivered BatchStatus = "delivered"
)

// Contact is the contact information captured with a booth lead.
type Contact struct {
	Name    string
	Company string
	Email   string
	Phone   string
}

// ScanInput carries one badge scan from a booth.
type ScanInput struct {
	ActivityID string
	BoothID    string
	BadgeID    string
	AttendeeID string
	ScanSeq    int64
	At         int64
	Contact    Contact
}

// Lead is one deduplicated booth lead.
type Lead struct {
	ID             string
	ActivityID     string
	BoothID        string
	BadgeID        string
	AttendeeID     string
	Status         LeadStatus
	ScanCount      int
	LastScanSeq    int64
	Contact        Contact
	Consent        ConsentStatus
	ConsentVersion int
	BatchID        string
}

// WithdrawalNotice records a consent withdrawal after a batch was sealed.
type WithdrawalNotice struct {
	BatchID        string
	LeadID         string
	BadgeID        string
	ConsentVersion int
	At             int64
}

// ExportBatch is a frozen set of leads and consent versions for export.
type ExportBatch struct {
	ID              string
	ActivityID      string
	BoothID         string
	Status          BatchStatus
	LeadIDs         []string
	ConsentVersions map[string]int
	CreatedAt       int64
	SealedAt        int64
}

// MarketingBoothLead coordinates booth scans, consent and sealed exports.
type MarketingBoothLead struct {
}

// NewMarketingBoothLead creates an empty booth lead book.
func NewMarketingBoothLead() *MarketingBoothLead {
	return &MarketingBoothLead{}
}

// SetLimits sets the per-booth lead limit and the per-batch export limit.
func (m *MarketingBoothLead) SetLimits(boothLeadLimit, exportBatchLimit int) error {
	return errNotImplemented
}

// Scan records one badge scan and merges repeat scans of the same booth badge.
func (m *MarketingBoothLead) Scan(in ScanInput) (*Lead, error) {
	return nil, errNotImplemented
}

// UpsertLead supplements an existing lead with corrected contact details.
func (m *MarketingBoothLead) UpsertLead(lead Lead) (*Lead, error) {
	return nil, errNotImplemented
}

// AttachConsent records a consent version for one lead.
func (m *MarketingBoothLead) AttachConsent(leadID string, granted bool, version int, at int64) (*Lead, error) {
	return nil, errNotImplemented
}

// AttachConsentByBadge records consent using the activity, booth and badge key.
func (m *MarketingBoothLead) AttachConsentByBadge(activityID, boothID, badgeID string, granted bool, version int, at int64) (*Lead, error) {
	return nil, errNotImplemented
}

// BuildExport freezes eligible leads into one or more building batches.
func (m *MarketingBoothLead) BuildExport(activityID, boothID string, at int64) ([]ExportBatch, error) {
	return nil, errNotImplemented
}

// SealBatch freezes a building batch and its consent snapshot.
func (m *MarketingBoothLead) SealBatch(batchID string, at int64) (*ExportBatch, error) {
	return nil, errNotImplemented
}

// Deliver marks a sealed batch as delivered.
func (m *MarketingBoothLead) Deliver(batchID string) error {
	return errNotImplemented
}

// NotifyWithdrawal appends withdrawal notices to every sealed batch holding the lead.
func (m *MarketingBoothLead) NotifyWithdrawal(leadID string, at int64) ([]WithdrawalNotice, error) {
	return nil, errNotImplemented
}

// Leads lists the leads of one activity and booth.
func (m *MarketingBoothLead) Leads(activityID, boothID string) []Lead {
	return nil
}

// Batch returns one export batch.
func (m *MarketingBoothLead) Batch(batchID string) (*ExportBatch, error) {
	return nil, errNotImplemented
}

// Notices lists the withdrawal notices recorded for one batch.
func (m *MarketingBoothLead) Notices(batchID string) []WithdrawalNotice {
	return nil
}

// Snapshot exports the complete booth lead book.
func (m *MarketingBoothLead) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the booth lead book from a snapshot.
func (m *MarketingBoothLead) Restore(data []byte) error {
	return errNotImplemented
}
