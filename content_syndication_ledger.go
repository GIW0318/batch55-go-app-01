package task

import "errors"

const (
	// WithdrawalWindowSeconds is the receipt window measured from the freeze time.
	WithdrawalWindowSeconds int64 = 72 * 60 * 60
	// MaxPartnersPerContent caps how many partners one content can be shared with.
	MaxPartnersPerContent = 200
)

const (
	ReconciliationWithdrawn      = "withdrawn"
	ReconciliationCannotWithdraw = "cannot_withdraw"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidLedgerConfig      = errors.New("invalid ledger config")
	ErrPartnerAlreadyRegistered = errors.New("partner already registered")
	ErrPartnerCapacityExceeded  = errors.New("partner capacity exceeded")
	ErrPartnerNotRegistered     = errors.New("partner not registered")
	ErrRevisionNotAdvanced      = errors.New("content revision not advanced")
	ErrVersionAlreadyActive     = errors.New("active distribution version already exists")
	ErrVersionNotFound          = errors.New("distribution version not found")
	ErrVersionFrozen            = errors.New("distribution version frozen")
	ErrVersionTerminal          = errors.New("distribution version already terminal")
	ErrNotDelivered             = errors.New("distribution version not delivered")
	ErrReceiptRequired          = errors.New("receipt or reconciliation conclusion required")
	ErrInvalidReconciliation    = errors.New("invalid reconciliation conclusion")
	ErrWithdrawalNotFound       = errors.New("withdrawal case not found")
	ErrRestoreFailed            = errors.New("restore failed")
)

// VersionState describes a partner distribution version.
type VersionState string

const (
	VersionPendingDelivery       VersionState = "pending_delivery"
	VersionDelivered             VersionState = "delivered"
	VersionConfirmed             VersionState = "confirmed"
	VersionFrozen                VersionState = "frozen"
	VersionWithdrawn             VersionState = "withdrawn"
	VersionPendingReconciliation VersionState = "pending_reconciliation"
	VersionTerminated            VersionState = "terminated"
)

// PartnerVersion is one distribution version bound to a master content revision.
type PartnerVersion struct {
	VersionID   string
	ContentID   string
	PartnerID   string
	Revision    int
	State       VersionState
	DeliveredAt int64
	FrozenAt    int64
	ReceiptID   string
}

// WithdrawalCase tracks the freeze and receipt window of one recall.
type WithdrawalCase struct {
	CaseID       string
	VersionID    string
	PartnerID    string
	FrozenAt     int64
	Deadline     int64
	State        VersionState
	ReceiptID    string
	ReconciledAt int64
}

// ContentSyndicationLedger manages partner versions for one content.
type ContentSyndicationLedger struct {
	contentID string
}

// NewLedger creates a ledger for a content and its current revision.
func NewLedger(contentID string, initialRevision int) (*ContentSyndicationLedger, error) {
	return nil, errNotImplemented
}

// RegisterPartner adds a partner that may receive the content.
func (l *ContentSyndicationLedger) RegisterPartner(partnerID string) error {
	return errNotImplemented
}

// AdvanceContentRevision moves the master content to a newer revision.
func (l *ContentSyndicationLedger) AdvanceContentRevision(revision int) error {
	return errNotImplemented
}

// PublishVersion creates or returns the partner version for the current revision.
func (l *ContentSyndicationLedger) PublishVersion(partnerID string) (PartnerVersion, error) {
	return PartnerVersion{}, errNotImplemented
}

// Deliver marks the partner version as delivered.
func (l *ContentSyndicationLedger) Deliver(partnerID string) (PartnerVersion, error) {
	return PartnerVersion{}, errNotImplemented
}

// RecordReceipt records an acknowledgement for a delivered version.
func (l *ContentSyndicationLedger) RecordReceipt(partnerID, receiptID string, at int64) (PartnerVersion, error) {
	return PartnerVersion{}, errNotImplemented
}

// BeginWithdrawal freezes the version and opens the receipt window.
func (l *ContentSyndicationLedger) BeginWithdrawal(partnerID string, at int64) (WithdrawalCase, error) {
	return WithdrawalCase{}, errNotImplemented
}

// Sweep moves frozen versions whose window has expired to pending reconciliation.
func (l *ContentSyndicationLedger) Sweep(now int64) ([]WithdrawalCase, error) {
	return nil, errNotImplemented
}

// ReconcilePending closes a pending reconciliation with a conclusion.
func (l *ContentSyndicationLedger) ReconcilePending(partnerID, conclusion string, at int64) (PartnerVersion, error) {
	return PartnerVersion{}, errNotImplemented
}

// PartnerStatus returns the latest version of one partner.
func (l *ContentSyndicationLedger) PartnerStatus(partnerID string) (PartnerVersion, error) {
	return PartnerVersion{}, errNotImplemented
}

// WithdrawalCase returns the recall case of one partner.
func (l *ContentSyndicationLedger) WithdrawalCase(partnerID string) (WithdrawalCase, error) {
	return WithdrawalCase{}, errNotImplemented
}

// ListVersions returns all distribution versions ordered by creation.
func (l *ContentSyndicationLedger) ListVersions() ([]PartnerVersion, error) {
	return nil, errNotImplemented
}

// Export serializes the ledger state for recovery.
func (l *ContentSyndicationLedger) Export() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the ledger state from a previously exported payload.
func (l *ContentSyndicationLedger) Restore(data []byte) error {
	return errNotImplemented
}
