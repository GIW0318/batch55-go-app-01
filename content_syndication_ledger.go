package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

const (
	// WithdrawalWindowSeconds is the receipt window measured from the freeze time.
	WithdrawalWindowSeconds int64 = 72 * 60 * 60
	// MaxPartnersPerContent caps how many partners one content can be shared with.
	MaxPartnersPerContent = 200

	snapshotFormatVersion = 1
)

const (
	ReconciliationWithdrawn      = "withdrawn"
	ReconciliationCannotWithdraw = "cannot_withdraw"
)

var (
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

// ReceiptRecord is the immutable first receipt fact for one receipt number.
type ReceiptRecord struct {
	ReceiptID  string `json:"receipt_id"`
	VersionID  string `json:"version_id"`
	PartnerID  string `json:"partner_id"`
	RecordedAt int64  `json:"recorded_at"`
}

// ReconciliationRecord is the conclusion that closes a pending reconciliation.
type ReconciliationRecord struct {
	ReconciliationID string `json:"reconciliation_id"`
	VersionID        string `json:"version_id"`
	PartnerID        string `json:"partner_id"`
	Conclusion       string `json:"conclusion"`
	RecordedAt       int64  `json:"recorded_at"`
}

// ReconciliationGap identifies a record that the chain view could not link.
type ReconciliationGap struct {
	VersionID  string `json:"version_id"`
	PartnerID  string `json:"partner_id"`
	RecordType string `json:"record_type"`
	Reason     string `json:"reason"`
}

// ReconciliationChain joins one partner version with its receipt, freeze and
// reconciliation records. Missing contains the record types still absent.
type ReconciliationChain struct {
	Version        PartnerVersion        `json:"version"`
	Withdrawal     *WithdrawalCase       `json:"withdrawal,omitempty"`
	Receipts       []ReceiptRecord       `json:"receipts"`
	Reconciliation *ReconciliationRecord `json:"reconciliation,omitempty"`
	Missing        []string              `json:"missing"`
	Complete       bool                  `json:"complete"`
}

// ReconciliationReport is the complete chain view for one content ledger.
type ReconciliationReport struct {
	ContentID string                `json:"content_id"`
	Chains    []ReconciliationChain `json:"chains"`
	Gaps      []ReconciliationGap   `json:"gaps"`
}

type withdrawalRecord struct {
	Sequence  int    `json:"sequence"`
	CaseID    string `json:"case_id"`
	VersionID string `json:"version_id"`
	PartnerID string `json:"partner_id"`
	FrozenAt  int64  `json:"frozen_at"`
	Deadline  int64  `json:"deadline"`
	ReceiptID string `json:"receipt_id,omitempty"`
}

type versionRecord struct {
	PartnerVersion
	Sequence       int                   `json:"sequence"`
	ReceiptIDs     []string              `json:"receipt_ids"`
	Withdrawal     *withdrawalRecord     `json:"withdrawal,omitempty"`
	Reconciliation *ReconciliationRecord `json:"reconciliation,omitempty"`
}

type snapshotFile struct {
	FormatVersion         int                       `json:"format_version"`
	ContentID             string                    `json:"content_id"`
	CurrentRevision       int                       `json:"current_revision"`
	NextVersionSeq        int                       `json:"next_version_seq"`
	NextCaseSeq           int                       `json:"next_case_seq"`
	NextReconciliationSeq int                       `json:"next_reconciliation_seq"`
	PartnerOrder          []string                  `json:"partner_order"`
	Partners              map[string]struct{}       `json:"partners"`
	Versions              []*versionRecord          `json:"versions"`
	Receipts              map[string]*ReceiptRecord `json:"receipts"`
}

// ContentSyndicationLedger manages partner versions for one content.
type ContentSyndicationLedger struct {
	mu                    sync.RWMutex
	contentID             string
	currentRevision       int
	partnerOrder          []string
	partners              map[string]struct{}
	versions              []*versionRecord
	versionByID           map[string]*versionRecord
	receiptByID           map[string]*ReceiptRecord
	nextVersionSeq        int
	nextCaseSeq           int
	nextReconciliationSeq int
}

// NewLedger creates a ledger for a content and its current revision.
func NewLedger(contentID string, initialRevision int) (*ContentSyndicationLedger, error) {
	if contentID == "" || initialRevision < 0 {
		return nil, fmt.Errorf("%w: contentID must be non-empty and initialRevision must be non-negative", ErrInvalidLedgerConfig)
	}
	return &ContentSyndicationLedger{
		contentID:       contentID,
		currentRevision: initialRevision,
		partners:        make(map[string]struct{}),
		versionByID:     make(map[string]*versionRecord),
		receiptByID:     make(map[string]*ReceiptRecord),
	}, nil
}

// RegisterPartner adds a partner that may receive the content.
func (l *ContentSyndicationLedger) RegisterPartner(partnerID string) error {
	if partnerID == "" {
		return fmt.Errorf("%w: partnerID is empty", ErrInvalidLedgerConfig)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.partners[partnerID]; exists {
		return fmt.Errorf("%w: %q", ErrPartnerAlreadyRegistered, partnerID)
	}
	if len(l.partnerOrder) >= MaxPartnersPerContent {
		return fmt.Errorf("%w: maximum is %d", ErrPartnerCapacityExceeded, MaxPartnersPerContent)
	}

	l.partners[partnerID] = struct{}{}
	l.partnerOrder = append(l.partnerOrder, partnerID)
	return nil
}

// AdvanceContentRevision moves the master content to a newer revision.
func (l *ContentSyndicationLedger) AdvanceContentRevision(revision int) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if revision <= l.currentRevision {
		return fmt.Errorf("%w: requested %d, current %d", ErrRevisionNotAdvanced, revision, l.currentRevision)
	}
	l.currentRevision = revision
	return nil
}

// PublishVersion creates or returns the partner version for the current revision.
func (l *ContentSyndicationLedger) PublishVersion(partnerID string) (PartnerVersion, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, registered := l.partners[partnerID]; !registered {
		return PartnerVersion{}, fmt.Errorf("%w: %q", ErrPartnerNotRegistered, partnerID)
	}
	if existing := l.findVersionAtRevisionLocked(partnerID, l.currentRevision); existing != nil {
		return existing.PartnerVersion, nil
	}
	if active := l.findActiveVersionLocked(partnerID); active != nil {
		return PartnerVersion{}, fmt.Errorf(
			"%w: partner %q has active version %s at revision %d",
			ErrVersionAlreadyActive, partnerID, active.VersionID, active.Revision,
		)
	}

	l.nextVersionSeq++
	versionID := newSequentialID("version", l.nextVersionSeq)
	version := &versionRecord{
		PartnerVersion: PartnerVersion{
			VersionID: versionID,
			ContentID: l.contentID,
			PartnerID: partnerID,
			Revision:  l.currentRevision,
			State:     VersionPendingDelivery,
		},
		Sequence: l.nextVersionSeq,
	}

	l.versions = append(l.versions, version)
	l.versionByID[versionID] = version
	return version.PartnerVersion, nil
}

// Deliver marks the partner version as delivered.
func (l *ContentSyndicationLedger) Deliver(partnerID string) (PartnerVersion, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, registered := l.partners[partnerID]; !registered {
		return PartnerVersion{}, fmt.Errorf("%w: %q", ErrPartnerNotRegistered, partnerID)
	}
	version := l.latestVersionLocked(partnerID)
	if version == nil {
		return PartnerVersion{}, fmt.Errorf("%w: partner %q", ErrVersionNotFound, partnerID)
	}

	switch version.State {
	case VersionPendingDelivery:
		version.State = VersionDelivered
		if version.DeliveredAt == 0 {
			version.DeliveredAt = time.Now().Unix()
		}
		return version.PartnerVersion, nil
	case VersionDelivered, VersionConfirmed:
		return version.PartnerVersion, nil
	case VersionFrozen, VersionPendingReconciliation:
		return PartnerVersion{}, fmt.Errorf("%w: %s", ErrVersionFrozen, version.VersionID)
	case VersionWithdrawn, VersionTerminated:
		return PartnerVersion{}, fmt.Errorf("%w: %s", ErrVersionTerminal, version.VersionID)
	default:
		return PartnerVersion{}, fmt.Errorf("%w: unknown state %q", ErrInvalidLedgerConfig, version.State)
	}
}

// RecordReceipt records an acknowledgement for a delivered or recalled version.
func (l *ContentSyndicationLedger) RecordReceipt(partnerID, receiptID string, at int64) (PartnerVersion, error) {
	if receiptID == "" {
		return PartnerVersion{}, fmt.Errorf("%w: receiptID is empty", ErrReceiptRequired)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if _, registered := l.partners[partnerID]; !registered {
		return PartnerVersion{}, fmt.Errorf("%w: %q", ErrPartnerNotRegistered, partnerID)
	}

	if previous, exists := l.receiptByID[receiptID]; exists {
		if previous.PartnerID != partnerID {
			return PartnerVersion{}, fmt.Errorf("%w: receipt %q is bound to another partner", ErrInvalidLedgerConfig, receiptID)
		}
		version := l.versionByID[previous.VersionID]
		if version == nil {
			return PartnerVersion{}, fmt.Errorf("%w: receipt %q references missing version", ErrRestoreFailed, receiptID)
		}
		return version.PartnerVersion, nil
	}

	version := l.latestVersionLocked(partnerID)
	if version == nil {
		return PartnerVersion{}, fmt.Errorf("%w: partner %q", ErrVersionNotFound, partnerID)
	}

	switch version.State {
	case VersionPendingDelivery:
		return PartnerVersion{}, fmt.Errorf("%w: %s", ErrNotDelivered, version.VersionID)
	case VersionDelivered, VersionConfirmed:
		return l.appendReceiptLocked(version, receiptID, at), nil
	case VersionFrozen:
		withdrawal := version.Withdrawal
		if withdrawal == nil {
			return PartnerVersion{}, fmt.Errorf("%w: frozen version %s has no withdrawal case", ErrWithdrawalNotFound, version.VersionID)
		}
		if at > withdrawal.Deadline {
			version.State = VersionPendingReconciliation
		}
		return l.appendWithdrawalReceiptLocked(version, withdrawal, receiptID, at)
	case VersionPendingReconciliation:
		withdrawal := version.Withdrawal
		if withdrawal == nil {
			return PartnerVersion{}, fmt.Errorf("%w: pending version %s has no withdrawal case", ErrWithdrawalNotFound, version.VersionID)
		}
		return l.appendWithdrawalReceiptLocked(version, withdrawal, receiptID, at)
	case VersionWithdrawn, VersionTerminated:
		return PartnerVersion{}, fmt.Errorf("%w: %s", ErrVersionTerminal, version.VersionID)
	default:
		return PartnerVersion{}, fmt.Errorf("%w: unknown state %q", ErrInvalidLedgerConfig, version.State)
	}
}

// BeginWithdrawal freezes the version and opens the receipt window.
func (l *ContentSyndicationLedger) BeginWithdrawal(partnerID string, at int64) (WithdrawalCase, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, registered := l.partners[partnerID]; !registered {
		return WithdrawalCase{}, fmt.Errorf("%w: %q", ErrPartnerNotRegistered, partnerID)
	}
	version := l.latestVersionLocked(partnerID)
	if version == nil {
		return WithdrawalCase{}, fmt.Errorf("%w: partner %q", ErrVersionNotFound, partnerID)
	}

	if version.Withdrawal != nil {
		switch version.State {
		case VersionFrozen, VersionPendingReconciliation:
			return withdrawalCaseFromVersion(version), nil
		case VersionWithdrawn, VersionTerminated:
			return WithdrawalCase{}, fmt.Errorf("%w: %s", ErrVersionTerminal, version.VersionID)
		default:
			return WithdrawalCase{}, fmt.Errorf("%w: withdrawal case %s is not active", ErrVersionFrozen, version.VersionID)
		}
	}

	if isTerminalState(version.State) {
		return WithdrawalCase{}, fmt.Errorf("%w: %s", ErrVersionTerminal, version.VersionID)
	}
	if version.State != VersionPendingDelivery &&
		version.State != VersionDelivered &&
		version.State != VersionConfirmed {
		return WithdrawalCase{}, fmt.Errorf("%w: state %q cannot be frozen", ErrInvalidLedgerConfig, version.State)
	}

	deadline, err := advanceWithdrawalDeadline(at)
	if err != nil {
		return WithdrawalCase{}, err
	}

	l.nextCaseSeq++
	withdrawal := &withdrawalRecord{
		Sequence:  l.nextCaseSeq,
		CaseID:    newSequentialID("case", l.nextCaseSeq),
		VersionID: version.VersionID,
		PartnerID: partnerID,
		FrozenAt:  at,
		Deadline:  deadline,
	}

	version.Withdrawal = withdrawal
	version.State = VersionFrozen
	version.FrozenAt = at
	return withdrawalCaseFromVersion(version), nil
}

// Sweep moves frozen versions whose window has expired to pending reconciliation.
func (l *ContentSyndicationLedger) Sweep(now int64) ([]WithdrawalCase, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	cases := make([]WithdrawalCase, 0)
	for _, version := range l.versions {
		if version.State != VersionFrozen || version.Withdrawal == nil {
			continue
		}
		if now <= version.Withdrawal.Deadline {
			continue
		}
		version.State = VersionPendingReconciliation
		cases = append(cases, withdrawalCaseFromVersion(version))
	}
	return cases, nil
}

// ReconcilePending closes a pending reconciliation with a conclusion.
func (l *ContentSyndicationLedger) ReconcilePending(partnerID, conclusion string, at int64) (PartnerVersion, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, registered := l.partners[partnerID]; !registered {
		return PartnerVersion{}, fmt.Errorf("%w: %q", ErrPartnerNotRegistered, partnerID)
	}
	version := l.latestVersionLocked(partnerID)
	if version == nil {
		return PartnerVersion{}, fmt.Errorf("%w: partner %q", ErrVersionNotFound, partnerID)
	}

	if version.State != VersionPendingReconciliation {
		switch version.State {
		case VersionFrozen:
			return PartnerVersion{}, fmt.Errorf("%w: window has not been swept for %s", ErrVersionFrozen, version.VersionID)
		case VersionWithdrawn, VersionTerminated:
			return PartnerVersion{}, fmt.Errorf("%w: %s", ErrVersionTerminal, version.VersionID)
		default:
			return PartnerVersion{}, fmt.Errorf("%w: version %s is not pending reconciliation", ErrReceiptRequired, version.VersionID)
		}
	}

	if conclusion == ReconciliationWithdrawn {
		return PartnerVersion{}, fmt.Errorf("%w: conclusion %q requires a late receipt", ErrReceiptRequired, conclusion)
	}
	if conclusion != ReconciliationCannotWithdraw {
		return PartnerVersion{}, fmt.Errorf("%w: invalid reconciliation conclusion %q", ErrInvalidReconciliation, conclusion)
	}

	l.nextReconciliationSeq++
	record := &ReconciliationRecord{
		ReconciliationID: newSequentialID("reconciliation", l.nextReconciliationSeq),
		VersionID:        version.VersionID,
		PartnerID:        partnerID,
		Conclusion:       conclusion,
		RecordedAt:       at,
	}
	version.Reconciliation = record
	version.State = VersionTerminated
	return version.PartnerVersion, nil
}

// PartnerStatus returns the latest version of one partner.
func (l *ContentSyndicationLedger) PartnerStatus(partnerID string) (PartnerVersion, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if _, registered := l.partners[partnerID]; !registered {
		return PartnerVersion{}, fmt.Errorf("%w: %q", ErrPartnerNotRegistered, partnerID)
	}
	version := l.latestVersionLocked(partnerID)
	if version == nil {
		return PartnerVersion{}, fmt.Errorf("%w: partner %q", ErrVersionNotFound, partnerID)
	}
	return version.PartnerVersion, nil
}

// WithdrawalCase returns the recall case of one partner's latest version.
func (l *ContentSyndicationLedger) WithdrawalCase(partnerID string) (WithdrawalCase, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if _, registered := l.partners[partnerID]; !registered {
		return WithdrawalCase{}, fmt.Errorf("%w: %q", ErrPartnerNotRegistered, partnerID)
	}
	version := l.latestVersionLocked(partnerID)
	if version == nil || version.Withdrawal == nil {
		return WithdrawalCase{}, fmt.Errorf("%w: partner %q", ErrWithdrawalNotFound, partnerID)
	}
	return withdrawalCaseFromVersion(version), nil
}

// ListVersions returns all distribution versions ordered by creation.
func (l *ContentSyndicationLedger) ListVersions() ([]PartnerVersion, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	versions := make([]PartnerVersion, 0, len(l.versions))
	for _, version := range l.versions {
		versions = append(versions, version.PartnerVersion)
	}
	return versions, nil
}

// ReconciliationView returns the verifiable version/freeze/receipt chain.
func (l *ContentSyndicationLedger) ReconciliationView() ([]ReconciliationChain, error) {
	report, err := l.ReconciliationReport()
	if err != nil {
		return nil, err
	}
	return report.Chains, nil
}

// ReconciliationReport returns every chain and the explicit missing records.
func (l *ContentSyndicationLedger) ReconciliationReport() (ReconciliationReport, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	report := ReconciliationReport{
		ContentID: l.contentID,
		Chains:    make([]ReconciliationChain, 0, len(l.versions)),
		Gaps:      make([]ReconciliationGap, 0),
	}
	for _, version := range l.versions {
		chain := l.chainLocked(version)
		report.Chains = append(report.Chains, chain)
		for _, recordType := range chain.Missing {
			report.Gaps = append(report.Gaps, ReconciliationGap{
				VersionID:  version.VersionID,
				PartnerID:  version.PartnerID,
				RecordType: recordType,
				Reason:     "missing_or_open_record",
			})
		}
	}
	return report, nil
}

// ChainForPartner returns the chain for a partner's latest version.
func (l *ContentSyndicationLedger) ChainForPartner(partnerID string) (ReconciliationChain, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if _, registered := l.partners[partnerID]; !registered {
		return ReconciliationChain{}, fmt.Errorf("%w: %q", ErrPartnerNotRegistered, partnerID)
	}
	version := l.latestVersionLocked(partnerID)
	if version == nil {
		return ReconciliationChain{}, fmt.Errorf("%w: partner %q", ErrVersionNotFound, partnerID)
	}
	return l.chainLocked(version), nil
}

// Export serializes the ledger state for recovery.
func (l *ContentSyndicationLedger) Export() ([]byte, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	snapshot := l.snapshotLocked()
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("export content syndication ledger: %w", err)
	}
	return data, nil
}

// Restore replaces the ledger state from a previously exported payload.
func (l *ContentSyndicationLedger) Restore(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("%w: empty snapshot", ErrRestoreFailed)
	}

	var snapshot snapshotFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: invalid snapshot JSON: %v", ErrRestoreFailed, err)
	}
	if err := validateSnapshot(&snapshot, l.contentID); err != nil {
		return err
	}

	partners := make(map[string]struct{}, len(snapshot.PartnerOrder))
	for _, partnerID := range snapshot.PartnerOrder {
		partners[partnerID] = struct{}{}
	}
	versionByID := make(map[string]*versionRecord, len(snapshot.Versions))
	for _, version := range snapshot.Versions {
		versionByID[version.VersionID] = version
	}
	receiptByID := make(map[string]*ReceiptRecord, len(snapshot.Receipts))
	for receiptID, receipt := range snapshot.Receipts {
		receiptByID[receiptID] = receipt
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.contentID = snapshot.ContentID
	l.currentRevision = snapshot.CurrentRevision
	l.partnerOrder = snapshot.PartnerOrder
	l.partners = partners
	l.versions = snapshot.Versions
	l.versionByID = versionByID
	l.receiptByID = receiptByID
	l.nextVersionSeq = snapshot.NextVersionSeq
	l.nextCaseSeq = snapshot.NextCaseSeq
	l.nextReconciliationSeq = snapshot.NextReconciliationSeq
	return nil
}

func (l *ContentSyndicationLedger) appendReceiptLocked(version *versionRecord, receiptID string, at int64) PartnerVersion {
	record := &ReceiptRecord{
		ReceiptID:  receiptID,
		VersionID:  version.VersionID,
		PartnerID:  version.PartnerID,
		RecordedAt: at,
	}
	l.receiptByID[receiptID] = record
	version.ReceiptIDs = append(version.ReceiptIDs, receiptID)
	version.ReceiptID = receiptID
	if version.State == VersionDelivered {
		version.State = VersionConfirmed
	}
	return version.PartnerVersion
}

func (l *ContentSyndicationLedger) appendWithdrawalReceiptLocked(version *versionRecord, withdrawal *withdrawalRecord, receiptID string, at int64) (PartnerVersion, error) {
	l.appendReceiptLocked(version, receiptID, at)
	withdrawal.ReceiptID = receiptID
	version.State = VersionWithdrawn
	return version.PartnerVersion, nil
}

func (l *ContentSyndicationLedger) latestVersionLocked(partnerID string) *versionRecord {
	for index := len(l.versions) - 1; index >= 0; index-- {
		if l.versions[index].PartnerID == partnerID {
			return l.versions[index]
		}
	}
	return nil
}

func (l *ContentSyndicationLedger) findVersionAtRevisionLocked(partnerID string, revision int) *versionRecord {
	for index := len(l.versions) - 1; index >= 0; index-- {
		version := l.versions[index]
		if version.PartnerID == partnerID && version.Revision == revision {
			return version
		}
	}
	return nil
}

func (l *ContentSyndicationLedger) findActiveVersionLocked(partnerID string) *versionRecord {
	for index := len(l.versions) - 1; index >= 0; index-- {
		version := l.versions[index]
		if version.PartnerID == partnerID && isActiveDistributionState(version.State) {
			return version
		}
	}
	return nil
}

func (l *ContentSyndicationLedger) snapshotLocked() *snapshotFile {
	partnerOrder := append([]string(nil), l.partnerOrder...)
	partners := make(map[string]struct{}, len(l.partners))
	for partnerID := range l.partners {
		partners[partnerID] = struct{}{}
	}
	versions := make([]*versionRecord, 0, len(l.versions))
	for _, version := range l.versions {
		versions = append(versions, version)
	}
	receipts := make(map[string]*ReceiptRecord, len(l.receiptByID))
	for receiptID, receipt := range l.receiptByID {
		receipts[receiptID] = receipt
	}
	return &snapshotFile{
		FormatVersion:         snapshotFormatVersion,
		ContentID:             l.contentID,
		CurrentRevision:       l.currentRevision,
		NextVersionSeq:        l.nextVersionSeq,
		NextCaseSeq:           l.nextCaseSeq,
		NextReconciliationSeq: l.nextReconciliationSeq,
		PartnerOrder:          partnerOrder,
		Partners:              partners,
		Versions:              versions,
		Receipts:              receipts,
	}
}

func (l *ContentSyndicationLedger) chainLocked(version *versionRecord) ReconciliationChain {
	chain := ReconciliationChain{
		Version:  version.PartnerVersion,
		Receipts: make([]ReceiptRecord, 0, len(version.ReceiptIDs)),
		Missing:  make([]string, 0),
	}
	if version.Withdrawal != nil {
		caseView := withdrawalCaseFromVersion(version)
		chain.Withdrawal = &caseView
	}
	for _, receiptID := range version.ReceiptIDs {
		if receipt, exists := l.receiptByID[receiptID]; exists && receipt != nil {
			chain.Receipts = append(chain.Receipts, *receipt)
		} else {
			chain.Missing = appendUniqueMissing(chain.Missing, "receipt")
		}
	}
	if version.Reconciliation != nil {
		reconciliation := *version.Reconciliation
		chain.Reconciliation = &reconciliation
	}
	chain.Missing = append(chain.Missing, expectedMissingRecords(version)...)
	chain.Missing = uniqueStrings(chain.Missing)
	chain.Complete = len(chain.Missing) == 0
	return chain
}

func expectedMissingRecords(version *versionRecord) []string {
	missing := make([]string, 0)
	switch version.State {
	case VersionPendingDelivery:
		if version.ReceiptID == "" {
			missing = append(missing, "receipt")
		}
	case VersionDelivered:
		if version.ReceiptID == "" {
			missing = append(missing, "receipt")
		}
	case VersionConfirmed:
		if version.ReceiptID == "" || len(version.ReceiptIDs) == 0 {
			missing = append(missing, "receipt")
		}
	case VersionFrozen:
		if version.Withdrawal == nil {
			missing = append(missing, "freeze")
		} else if version.Withdrawal.ReceiptID == "" {
			missing = append(missing, "receipt")
		}
	case VersionPendingReconciliation:
		if version.Withdrawal == nil {
			missing = append(missing, "freeze")
		} else if version.Withdrawal.ReceiptID == "" {
			missing = append(missing, "receipt")
		}
		if version.Reconciliation == nil {
			missing = append(missing, "reconciliation")
		}
	case VersionWithdrawn:
		if version.Withdrawal == nil {
			missing = append(missing, "freeze")
		} else if version.Withdrawal.ReceiptID == "" {
			missing = append(missing, "receipt")
		}
		if version.ReceiptID == "" {
			missing = append(missing, "receipt")
		}
	case VersionTerminated:
		if version.Withdrawal == nil {
			missing = append(missing, "freeze")
		}
		if version.Reconciliation == nil {
			missing = append(missing, "reconciliation")
		}
	}
	return missing
}

func withdrawalCaseFromVersion(version *versionRecord) WithdrawalCase {
	withdrawal := version.Withdrawal
	caseView := WithdrawalCase{
		VersionID: version.VersionID,
		PartnerID: version.PartnerID,
		State:     version.State,
	}
	if withdrawal != nil {
		caseView.CaseID = withdrawal.CaseID
		caseView.FrozenAt = withdrawal.FrozenAt
		caseView.Deadline = withdrawal.Deadline
		caseView.ReceiptID = withdrawal.ReceiptID
	}
	if version.Reconciliation != nil {
		caseView.ReconciledAt = version.Reconciliation.RecordedAt
	}
	return caseView
}

func isActiveDistributionState(state VersionState) bool {
	switch state {
	case VersionPendingDelivery, VersionDelivered, VersionFrozen, VersionPendingReconciliation:
		return true
	default:
		return false
	}
}

func isTerminalState(state VersionState) bool {
	return state == VersionWithdrawn || state == VersionTerminated
}

func validVersionState(state VersionState) bool {
	switch state {
	case VersionPendingDelivery, VersionDelivered, VersionConfirmed,
		VersionFrozen, VersionWithdrawn, VersionPendingReconciliation, VersionTerminated:
		return true
	default:
		return false
	}
}

func newSequentialID(prefix string, sequence int) string {
	return fmt.Sprintf("%s-%06d", prefix, sequence)
}

func advanceWithdrawalDeadline(frozenAt int64) (int64, error) {
	if frozenAt > math.MaxInt64-WithdrawalWindowSeconds {
		return 0, fmt.Errorf("%w: frozen timestamp is out of range", ErrInvalidLedgerConfig)
	}
	return frozenAt + WithdrawalWindowSeconds, nil
}

func appendUniqueMissing(missing []string, value string) []string {
	for _, existing := range missing {
		if existing == value {
			return missing
		}
	}
	return append(missing, value)
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func validateSnapshot(snapshot *snapshotFile, contentID string) error {
	if snapshot == nil {
		return fmt.Errorf("%w: nil snapshot", ErrRestoreFailed)
	}
	if snapshot.FormatVersion != snapshotFormatVersion {
		return fmt.Errorf("%w: unsupported format version %d", ErrRestoreFailed, snapshot.FormatVersion)
	}
	if snapshot.ContentID == "" || snapshot.ContentID != contentID {
		return fmt.Errorf("%w: content id does not match ledger", ErrRestoreFailed)
	}
	if snapshot.CurrentRevision < 0 {
		return fmt.Errorf("%w: invalid current revision", ErrRestoreFailed)
	}
	if len(snapshot.PartnerOrder) > MaxPartnersPerContent {
		return fmt.Errorf("%w: partner count exceeds %d", ErrRestoreFailed, MaxPartnersPerContent)
	}

	partners := make(map[string]struct{}, len(snapshot.PartnerOrder))
	for _, partnerID := range snapshot.PartnerOrder {
		if partnerID == "" {
			return fmt.Errorf("%w: empty partner id", ErrRestoreFailed)
		}
		if _, exists := partners[partnerID]; exists {
			return fmt.Errorf("%w: duplicate partner %q", ErrRestoreFailed, partnerID)
		}
		partners[partnerID] = struct{}{}
	}
	for partnerID := range snapshot.Partners {
		if _, exists := partners[partnerID]; !exists {
			return fmt.Errorf("%w: partner %q missing from order", ErrRestoreFailed, partnerID)
		}
	}

	versionsByID := make(map[string]*versionRecord, len(snapshot.Versions))
	for _, version := range snapshot.Versions {
		if version == nil {
			return fmt.Errorf("%w: nil version", ErrRestoreFailed)
		}
		if version.VersionID == "" {
			return fmt.Errorf("%w: empty version id", ErrRestoreFailed)
		}
		if _, exists := versionsByID[version.VersionID]; exists {
			return fmt.Errorf("%w: duplicate version %s", ErrRestoreFailed, version.VersionID)
		}
		versionsByID[version.VersionID] = version
		if version.ContentID != snapshot.ContentID {
			return fmt.Errorf("%w: version %s belongs to another content", ErrRestoreFailed, version.VersionID)
		}
		if _, exists := partners[version.PartnerID]; !exists {
			return fmt.Errorf("%w: version %s references unregistered partner", ErrRestoreFailed, version.VersionID)
		}
		if !validVersionState(version.State) {
			return fmt.Errorf("%w: version %s has unknown state %q", ErrRestoreFailed, version.VersionID, version.State)
		}
		if version.Revision < 0 {
			return fmt.Errorf("%w: version %s has invalid revision", ErrRestoreFailed, version.VersionID)
		}
	}

	receiptsByID := make(map[string]struct{}, len(snapshot.Receipts))
	for receiptID, receipt := range snapshot.Receipts {
		if receipt == nil {
			return fmt.Errorf("%w: nil receipt %q", ErrRestoreFailed, receiptID)
		}
		if receiptID == "" || receipt.ReceiptID != receiptID {
			return fmt.Errorf("%w: receipt map key does not match record id", ErrRestoreFailed)
		}
		if _, exists := receiptsByID[receiptID]; exists {
			return fmt.Errorf("%w: duplicate receipt %s", ErrRestoreFailed, receiptID)
		}
		receiptsByID[receiptID] = struct{}{}
		version := versionsByID[receipt.VersionID]
		if version == nil {
			return fmt.Errorf("%w: receipt %s references missing version", ErrRestoreFailed, receiptID)
		}
		if receipt.PartnerID != version.PartnerID {
			return fmt.Errorf("%w: receipt %s partner does not match version", ErrRestoreFailed, receiptID)
		}
	}

	caseIDs := make(map[string]struct{})
	reconciliationIDs := make(map[string]struct{})
	for _, version := range snapshot.Versions {
		for _, receiptID := range version.ReceiptIDs {
			if _, exists := receiptsByID[receiptID]; !exists {
				return fmt.Errorf("%w: version %s references missing receipt %s", ErrRestoreFailed, version.VersionID, receiptID)
			}
		}
		if version.ReceiptID != "" {
			if _, exists := receiptsByID[version.ReceiptID]; !exists {
				return fmt.Errorf("%w: version %s references missing current receipt %s", ErrRestoreFailed, version.VersionID, version.ReceiptID)
			}
		}

		if version.Withdrawal != nil {
			withdrawal := version.Withdrawal
			if withdrawal.CaseID == "" {
				return fmt.Errorf("%w: version %s has empty case id", ErrRestoreFailed, version.VersionID)
			}
			if _, exists := caseIDs[withdrawal.CaseID]; exists {
				return fmt.Errorf("%w: duplicate case %s", ErrRestoreFailed, withdrawal.CaseID)
			}
			caseIDs[withdrawal.CaseID] = struct{}{}
			if withdrawal.VersionID != version.VersionID || withdrawal.PartnerID != version.PartnerID {
				return fmt.Errorf("%w: case %s is not linked to its version", ErrRestoreFailed, withdrawal.CaseID)
			}
			expectedDeadline, deadlineErr := advanceWithdrawalDeadline(withdrawal.FrozenAt)
			if deadlineErr != nil || withdrawal.Deadline != expectedDeadline {
				return fmt.Errorf("%w: case %s has invalid deadline", ErrRestoreFailed, withdrawal.CaseID)
			}
			if withdrawal.ReceiptID != "" {
				if _, exists := receiptsByID[withdrawal.ReceiptID]; !exists {
					return fmt.Errorf("%w: case %s references missing receipt", ErrRestoreFailed, withdrawal.CaseID)
				}
			}

			switch version.State {
			case VersionFrozen, VersionPendingReconciliation:
				if withdrawal.ReceiptID != "" {
					return fmt.Errorf("%w: open case %s has a closing receipt", ErrRestoreFailed, withdrawal.CaseID)
				}
			case VersionWithdrawn:
				if withdrawal.ReceiptID == "" || version.ReceiptID != withdrawal.ReceiptID {
					return fmt.Errorf("%w: withdrawn case %s lacks its receipt link", ErrRestoreFailed, withdrawal.CaseID)
				}
			case VersionTerminated:
				if version.Reconciliation == nil {
					return fmt.Errorf("%w: terminated case %s lacks reconciliation", ErrRestoreFailed, withdrawal.CaseID)
				}
			default:
				return fmt.Errorf("%w: case %s attached to invalid state %q", ErrRestoreFailed, withdrawal.CaseID, version.State)
			}
		} else if version.State == VersionFrozen ||
			version.State == VersionPendingReconciliation ||
			version.State == VersionWithdrawn ||
			version.State == VersionTerminated {
			return fmt.Errorf("%w: version %s is missing its freeze record", ErrRestoreFailed, version.VersionID)
		}

		if version.Reconciliation != nil {
			reconciliation := version.Reconciliation
			if reconciliation.ReconciliationID == "" {
				return fmt.Errorf("%w: version %s has empty reconciliation id", ErrRestoreFailed, version.VersionID)
			}
			if _, exists := reconciliationIDs[reconciliation.ReconciliationID]; exists {
				return fmt.Errorf("%w: duplicate reconciliation %s", ErrRestoreFailed, reconciliation.ReconciliationID)
			}
			reconciliationIDs[reconciliation.ReconciliationID] = struct{}{}
			if reconciliation.VersionID != version.VersionID || reconciliation.PartnerID != version.PartnerID {
				return fmt.Errorf("%w: reconciliation %s is not linked to its version", ErrRestoreFailed, reconciliation.ReconciliationID)
			}
			if reconciliation.Conclusion != ReconciliationCannotWithdraw {
				return fmt.Errorf("%w: reconciliation %s has invalid conclusion", ErrRestoreFailed, reconciliation.ReconciliationID)
			}
			if version.State != VersionTerminated || version.Withdrawal == nil {
				return fmt.Errorf("%w: reconciliation %s is attached to a non-terminated version", ErrRestoreFailed, reconciliation.ReconciliationID)
			}
		} else if version.State == VersionTerminated {
			return fmt.Errorf("%w: terminated version %s is missing reconciliation", ErrRestoreFailed, version.VersionID)
		}
	}

	if snapshot.NextVersionSeq < 0 || snapshot.NextCaseSeq < 0 || snapshot.NextReconciliationSeq < 0 {
		return fmt.Errorf("%w: invalid sequence counter", ErrRestoreFailed)
	}
	return nil
}
