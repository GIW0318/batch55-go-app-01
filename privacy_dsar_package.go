package task

import (
	"errors"
	"strings"
	"time"
)

// Sentinel errors used by the DSAR package service.
var (
	ErrNotImplemented          = errors.New("not implemented")
	ErrRequestNotFound         = errors.New("subject request not found")
	ErrRequestExists           = errors.New("subject request already exists")
	ErrReplicaNotFound         = errors.New("replica not found")
	ErrReplicaExists           = errors.New("replica already registered")
	ErrInvalidRequestState     = errors.New("invalid subject request state")
	ErrReplicaAlreadyConcluded = errors.New("replica already has a conclusion")
	ErrReplicaNotTimedOut      = errors.New("replica is not timed out")
	ErrReplicaNotPending       = errors.New("replica is not pending")
	ErrNoReplicas              = errors.New("no replicas registered")
	ErrEmptyReceipt            = errors.New("hit receipt has no items")
	ErrReceiptHasItems         = errors.New("no-data receipt must not carry items")
	ErrGapReasonRequired       = errors.New("gap reason is required")
	ErrPackageSealed           = errors.New("delivery package already sealed")
	ErrPackageNotSealed        = errors.New("delivery package is not sealed")
	ErrPackageNotFound         = errors.New("delivery package not found")
	ErrCredentialNotFound      = errors.New("download credential not found")
	ErrCredentialUsed          = errors.New("download credential already used")
	ErrCredentialExpired       = errors.New("download credential expired")
	ErrInvalidCredentialTTL    = errors.New("credential ttl must be positive")
)

// RequestState is the lifecycle state of one data-subject request.
type RequestState string

const (
	RequestVerified      RequestState = "verified"
	RequestScopeExpanded RequestState = "scope_expanded"
	RequestCollecting    RequestState = "collecting"
	RequestPendingSeal   RequestState = "pending_seal"
	RequestDelivered     RequestState = "delivered"
	RequestExpired       RequestState = "expired"
)

// ReplicaState is the collection state of one registered replica.
type ReplicaState string

const (
	ReplicaPending       ReplicaState = "pending"
	ReplicaHit           ReplicaState = "hit"
	ReplicaNoData        ReplicaState = "no_data"
	ReplicaTimedOut      ReplicaState = "timed_out"
	ReplicaGapRegistered ReplicaState = "gap_registered"
)

// PackageState is the lifecycle state of a delivery package.
type PackageState string

const (
	PackageBuilding  PackageState = "building"
	PackageSealed    PackageState = "sealed"
	PackageDelivered PackageState = "delivered"
	PackageExpired   PackageState = "expired"
)

// Replica is one system copy that must answer a request.
type Replica struct {
	ID     string
	System string
	Region string
	State  ReplicaState
}

// ReceiptItem is one data item returned by a replica.
type ReceiptItem struct {
	ItemID    string
	SubjectID string
	Payload   string
}

// ReplicaReceipt is a replica answer for a subject request.
type ReplicaReceipt struct {
	ReplicaID  string
	Hit        bool
	Items      []ReceiptItem
	ReceivedAt time.Time
}

// GapEntry records an explicitly registered coverage gap.
type GapEntry struct {
	ReplicaID    string
	Reason       string
	RegisteredAt time.Time
}

// PackageItem is one item inside a sealed delivery package.
type PackageItem struct {
	ReplicaID string
	ItemID    string
	SubjectID string
	Payload   string
}

// DeliveryPackage is the immutable package handed to the subject.
type DeliveryPackage struct {
	ID        string
	RequestID string
	State     PackageState
	Items     []PackageItem
	Gaps      []GapEntry
	Coverage  []string
	SealedAt  time.Time
}

// DownloadCredential is a one-time, expiring download token.
type DownloadCredential struct {
	Token     string
	PackageID string
	ExpiresAt time.Time
	Used      bool
}

// RequestProgress summarizes replica conclusions for one request.
type RequestProgress struct {
	RequestID string
	State     RequestState
	Replicas  int
	Hits      int
	NoData    int
	Gaps      int
	Pending   int
}

// IncompleteCoverageError lists replicas without any conclusion.
type IncompleteCoverageError struct {
	ReplicaIDs []string
}

func (e *IncompleteCoverageError) Error() string {
	return "replicas without conclusion: " + strings.Join(e.ReplicaIDs, ", ")
}

// Missing returns the replicas that block sealing.
func (e *IncompleteCoverageError) Missing() []string {
	out := make([]string, len(e.ReplicaIDs))
	copy(out, e.ReplicaIDs)
	return out
}

// PrivacyDsarPackage coordinates replica coverage and package delivery.
type PrivacyDsarPackage struct {
}

// NewPrivacyDsarPackage returns an empty DSAR package service.
func NewPrivacyDsarPackage() *PrivacyDsarPackage {
	return &PrivacyDsarPackage{}
}

// OpenRequest registers a verified subject request.
func (p *PrivacyDsarPackage) OpenRequest(reqID, subjectID string) error {
	return ErrNotImplemented
}

// RegisterReplica adds one system copy to the request scope.
func (p *PrivacyDsarPackage) RegisterReplica(reqID, replicaID, system, region string) error {
	return ErrNotImplemented
}

// ExpandScope records the replica scope of the request.
func (p *PrivacyDsarPackage) ExpandScope(reqID string) error {
	return ErrNotImplemented
}

// BeginCollection opens the collection phase.
func (p *PrivacyDsarPackage) BeginCollection(reqID string) error {
	return ErrNotImplemented
}

// SubmitReceipt stores a replica answer and its conclusion.
func (p *PrivacyDsarPackage) SubmitReceipt(reqID, replicaID string, receipt ReplicaReceipt) error {
	return ErrNotImplemented
}

// MarkTimeout moves a pending replica into the timed-out state.
func (p *PrivacyDsarPackage) MarkTimeout(reqID, replicaID string) error {
	return ErrNotImplemented
}

// RegisterGap records an explicit gap for a timed-out replica.
func (p *PrivacyDsarPackage) RegisterGap(reqID, replicaID, reason string) error {
	return ErrNotImplemented
}

// SealPackage freezes the coverage and data into one delivery package.
func (p *PrivacyDsarPackage) SealPackage(reqID string, at time.Time) (*DeliveryPackage, error) {
	return nil, ErrNotImplemented
}

// IssueCredential issues a one-time download credential for a sealed package.
func (p *PrivacyDsarPackage) IssueCredential(reqID string, ttl time.Duration, now time.Time) (*DownloadCredential, error) {
	return nil, ErrNotImplemented
}

// RedeemDownload consumes a credential and returns the sealed package.
func (p *PrivacyDsarPackage) RedeemDownload(token string, now time.Time) (*DeliveryPackage, error) {
	return nil, ErrNotImplemented
}

// RequestProgress summarizes the conclusions of all registered replicas.
func (p *PrivacyDsarPackage) RequestProgress(reqID string) (RequestProgress, error) {
	return RequestProgress{}, ErrNotImplemented
}

// ReplicaStates returns the current state of every registered replica.
func (p *PrivacyDsarPackage) ReplicaStates(reqID string) map[string]ReplicaState {
	return nil
}

// PackageForRequest returns the package sealed for the request, if any.
func (p *PrivacyDsarPackage) PackageForRequest(reqID string) (*DeliveryPackage, error) {
	return nil, ErrNotImplemented
}

// PackageItems returns a copy of the items of a sealed package.
func (p *PrivacyDsarPackage) PackageItems(packageID string) []PackageItem {
	return nil
}

// Snapshot serializes the service state.
func (p *PrivacyDsarPackage) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

// Restore replaces the service state from a snapshot.
func (p *PrivacyDsarPackage) Restore(data []byte) error {
	return ErrNotImplemented
}
