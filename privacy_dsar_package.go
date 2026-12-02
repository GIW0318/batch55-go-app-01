package task

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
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
	mu          sync.RWMutex
	requests    map[string]*requestRecord
	packages    map[string]*DeliveryPackage
	credentials map[string]*DownloadCredential
}

// NewPrivacyDsarPackage returns an empty DSAR package service.
func NewPrivacyDsarPackage() *PrivacyDsarPackage {
	p := &PrivacyDsarPackage{}
	p.initLocked()
	return p
}

type requestRecord struct {
	ID           string                    `json:"id"`
	SubjectID    string                    `json:"subject_id"`
	State        RequestState              `json:"state"`
	ReplicaOrder []string                  `json:"replica_order"`
	Replicas     map[string]*Replica       `json:"replicas"`
	Receipts     map[string]ReplicaReceipt `json:"receipts"`
	Gaps         map[string]GapEntry       `json:"gaps"`
	PackageID    string                    `json:"package_id"`
}

type serviceSnapshot struct {
	Version     int                            `json:"version"`
	Requests    map[string]*requestRecord      `json:"requests"`
	Packages    map[string]*DeliveryPackage    `json:"packages"`
	Credentials map[string]*DownloadCredential `json:"credentials"`
}

func (p *PrivacyDsarPackage) initLocked() {
	if p.requests == nil {
		p.requests = make(map[string]*requestRecord)
	}
	if p.packages == nil {
		p.packages = make(map[string]*DeliveryPackage)
	}
	if p.credentials == nil {
		p.credentials = make(map[string]*DownloadCredential)
	}
}

func replicaConcluded(state ReplicaState) bool {
	switch state {
	case ReplicaHit, ReplicaNoData, ReplicaGapRegistered:
		return true
	default:
		return false
	}
}

func missingReplicaIDs(req *requestRecord) []string {
	missing := make([]string, 0)
	for _, replicaID := range req.ReplicaOrder {
		replica := req.Replicas[replicaID]
		if replica == nil || !replicaConcluded(replica.State) {
			missing = append(missing, replicaID)
		}
	}
	return missing
}

func allReplicasConcluded(req *requestRecord) bool {
	return len(req.ReplicaOrder) > 0 && len(missingReplicaIDs(req)) == 0
}

func (p *PrivacyDsarPackage) refreshRequestStateLocked(req *requestRecord) {
	if req.State == RequestCollecting && allReplicasConcluded(req) {
		req.State = RequestPendingSeal
	}
}

func cloneReceipt(receipt ReplicaReceipt) ReplicaReceipt {
	out := receipt
	out.Items = append([]ReceiptItem(nil), receipt.Items...)
	return out
}

func clonePackage(pkg *DeliveryPackage) *DeliveryPackage {
	if pkg == nil {
		return nil
	}
	out := *pkg
	out.Items = append([]PackageItem(nil), pkg.Items...)
	out.Gaps = append([]GapEntry(nil), pkg.Gaps...)
	out.Coverage = append([]string(nil), pkg.Coverage...)
	return &out
}

func cloneCredential(credential *DownloadCredential) *DownloadCredential {
	if credential == nil {
		return nil
	}
	out := *credential
	return &out
}

// OpenRequest registers a verified subject request.
func (p *PrivacyDsarPackage) OpenRequest(reqID, subjectID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()
	if _, exists := p.requests[reqID]; exists {
		return ErrRequestExists
	}
	p.requests[reqID] = &requestRecord{
		ID:           reqID,
		SubjectID:    subjectID,
		State:        RequestVerified,
		ReplicaOrder: make([]string, 0),
		Replicas:     make(map[string]*Replica),
		Receipts:     make(map[string]ReplicaReceipt),
		Gaps:         make(map[string]GapEntry),
	}
	return nil
}

// RegisterReplica adds one system copy to the request scope.
func (p *PrivacyDsarPackage) RegisterReplica(reqID, replicaID, system, region string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()
	req, ok := p.requests[reqID]
	if !ok {
		return ErrRequestNotFound
	}
	if _, exists := req.Replicas[replicaID]; exists {
		return ErrReplicaExists
	}
	if req.State != RequestVerified {
		return ErrInvalidRequestState
	}
	req.Replicas[replicaID] = &Replica{
		ID:     replicaID,
		System: system,
		Region: region,
		State:  ReplicaPending,
	}
	req.ReplicaOrder = append(req.ReplicaOrder, replicaID)
	return nil
}

// ExpandScope records the replica scope of the request.
func (p *PrivacyDsarPackage) ExpandScope(reqID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	req, ok := p.requests[reqID]
	if !ok {
		return ErrRequestNotFound
	}
	if req.State != RequestVerified {
		return ErrInvalidRequestState
	}
	if len(req.ReplicaOrder) == 0 {
		return ErrNoReplicas
	}
	req.State = RequestScopeExpanded
	return nil
}

// BeginCollection opens the collection phase.
func (p *PrivacyDsarPackage) BeginCollection(reqID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	req, ok := p.requests[reqID]
	if !ok {
		return ErrRequestNotFound
	}
	if req.State != RequestScopeExpanded {
		return ErrInvalidRequestState
	}
	if len(req.ReplicaOrder) == 0 {
		return ErrNoReplicas
	}
	req.State = RequestCollecting
	p.refreshRequestStateLocked(req)
	return nil
}

// SubmitReceipt stores a replica answer and its conclusion.
func (p *PrivacyDsarPackage) SubmitReceipt(reqID, replicaID string, receipt ReplicaReceipt) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	req, ok := p.requests[reqID]
	if !ok {
		return ErrRequestNotFound
	}
	replica, ok := req.Replicas[replicaID]
	if !ok {
		return ErrReplicaNotFound
	}
	if replica.State != ReplicaPending {
		if replicaConcluded(replica.State) {
			return ErrReplicaAlreadyConcluded
		}
		return ErrReplicaNotPending
	}
	if req.State != RequestCollecting {
		return ErrInvalidRequestState
	}
	if receipt.Hit {
		if len(receipt.Items) == 0 {
			return ErrEmptyReceipt
		}
	} else if len(receipt.Items) != 0 {
		return ErrReceiptHasItems
	}

	stored := cloneReceipt(receipt)
	stored.ReplicaID = replicaID
	req.Receipts[replicaID] = stored
	if stored.Hit {
		replica.State = ReplicaHit
	} else {
		replica.State = ReplicaNoData
	}
	p.refreshRequestStateLocked(req)
	return nil
}

// MarkTimeout moves a pending replica into the timed-out state.
func (p *PrivacyDsarPackage) MarkTimeout(reqID, replicaID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	req, ok := p.requests[reqID]
	if !ok {
		return ErrRequestNotFound
	}
	replica, ok := req.Replicas[replicaID]
	if !ok {
		return ErrReplicaNotFound
	}
	if req.State != RequestCollecting {
		if replicaConcluded(replica.State) {
			return ErrReplicaAlreadyConcluded
		}
		return ErrInvalidRequestState
	}
	if replica.State != ReplicaPending {
		if replicaConcluded(replica.State) {
			return ErrReplicaAlreadyConcluded
		}
		return ErrReplicaNotPending
	}
	replica.State = ReplicaTimedOut
	return nil
}

// RegisterGap records an explicit gap for a timed-out replica.
func (p *PrivacyDsarPackage) RegisterGap(reqID, replicaID, reason string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	req, ok := p.requests[reqID]
	if !ok {
		return ErrRequestNotFound
	}
	replica, ok := req.Replicas[replicaID]
	if !ok {
		return ErrReplicaNotFound
	}
	if strings.TrimSpace(reason) == "" {
		return ErrGapReasonRequired
	}
	if replica.State == ReplicaGapRegistered {
		return ErrReplicaAlreadyConcluded
	}
	if replica.State != ReplicaTimedOut {
		return ErrReplicaNotTimedOut
	}
	if req.State != RequestCollecting {
		return ErrInvalidRequestState
	}
	req.Gaps[replicaID] = GapEntry{
		ReplicaID:    replicaID,
		Reason:       reason,
		RegisteredAt: time.Now().UTC(),
	}
	replica.State = ReplicaGapRegistered
	p.refreshRequestStateLocked(req)
	return nil
}

// SealPackage freezes the coverage and data into one delivery package.
func (p *PrivacyDsarPackage) SealPackage(reqID string, at time.Time) (*DeliveryPackage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	req, ok := p.requests[reqID]
	if !ok {
		return nil, ErrRequestNotFound
	}
	if req.PackageID != "" {
		return nil, ErrPackageSealed
	}
	if len(req.ReplicaOrder) == 0 {
		return nil, ErrNoReplicas
	}
	if missing := missingReplicaIDs(req); len(missing) > 0 {
		return nil, &IncompleteCoverageError{ReplicaIDs: missing}
	}
	if req.State == RequestCollecting {
		req.State = RequestPendingSeal
	}
	if req.State != RequestPendingSeal {
		return nil, ErrInvalidRequestState
	}

	items := make([]PackageItem, 0)
	for _, replicaID := range req.ReplicaOrder {
		receipt, ok := req.Receipts[replicaID]
		if !ok || !receipt.Hit {
			continue
		}
		seen := make(map[string]struct{}, len(receipt.Items))
		for _, item := range receipt.Items {
			if _, exists := seen[item.ItemID]; exists {
				continue
			}
			seen[item.ItemID] = struct{}{}
			items = append(items, PackageItem{
				ReplicaID: replicaID,
				ItemID:    item.ItemID,
				SubjectID: item.SubjectID,
				Payload:   item.Payload,
			})
		}
	}

	coverage := append([]string(nil), req.ReplicaOrder...)
	gaps := make([]GapEntry, 0, len(req.Gaps))
	for _, replicaID := range req.ReplicaOrder {
		if gap, ok := req.Gaps[replicaID]; ok {
			gaps = append(gaps, gap)
		}
	}
	pkg := &DeliveryPackage{
		ID:        "PKG-" + reqID,
		RequestID: reqID,
		State:     PackageSealed,
		Items:     items,
		Gaps:      gaps,
		Coverage:  coverage,
		SealedAt:  at,
	}
	req.PackageID = pkg.ID
	p.packages[pkg.ID] = pkg
	return clonePackage(pkg), nil
}

// IssueCredential issues a one-time download credential for a sealed package.
func (p *PrivacyDsarPackage) IssueCredential(reqID string, ttl time.Duration, now time.Time) (*DownloadCredential, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	req, ok := p.requests[reqID]
	if !ok {
		return nil, ErrRequestNotFound
	}
	if ttl <= 0 {
		return nil, ErrInvalidCredentialTTL
	}
	if req.PackageID == "" {
		return nil, ErrPackageNotSealed
	}
	pkg, ok := p.packages[req.PackageID]
	if !ok {
		return nil, ErrPackageNotFound
	}
	if pkg.State != PackageSealed {
		return nil, ErrPackageNotSealed
	}

	var token string
	for {
		randomBytes := make([]byte, 32)
		if _, err := rand.Read(randomBytes); err != nil {
			return nil, err
		}
		token = hex.EncodeToString(randomBytes)
		if _, exists := p.credentials[token]; !exists {
			break
		}
	}
	credential := &DownloadCredential{
		Token:     token,
		PackageID: pkg.ID,
		ExpiresAt: now.Add(ttl),
	}
	p.credentials[token] = credential
	return cloneCredential(credential), nil
}

// RedeemDownload consumes a credential and returns the sealed package.
func (p *PrivacyDsarPackage) RedeemDownload(token string, now time.Time) (*DeliveryPackage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	credential, ok := p.credentials[token]
	if !ok {
		return nil, ErrCredentialNotFound
	}
	if credential.Used {
		return nil, ErrCredentialUsed
	}
	if !now.Before(credential.ExpiresAt) {
		return nil, ErrCredentialExpired
	}
	pkg, ok := p.packages[credential.PackageID]
	if !ok {
		return nil, ErrPackageNotFound
	}
	if pkg.State != PackageSealed {
		return nil, ErrPackageNotSealed
	}

	credential.Used = true
	pkg.State = PackageDelivered
	if req, ok := p.requests[pkg.RequestID]; ok {
		req.State = RequestDelivered
	}
	return clonePackage(pkg), nil
}

// RequestProgress summarizes the conclusions of all registered replicas.
func (p *PrivacyDsarPackage) RequestProgress(reqID string) (RequestProgress, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	req, ok := p.requests[reqID]
	if !ok {
		return RequestProgress{}, ErrRequestNotFound
	}
	progress := RequestProgress{
		RequestID: reqID,
		State:     req.State,
		Replicas:  len(req.ReplicaOrder),
	}
	for _, replicaID := range req.ReplicaOrder {
		replica := req.Replicas[replicaID]
		if replica == nil {
			progress.Pending++
			continue
		}
		switch replica.State {
		case ReplicaHit:
			progress.Hits++
		case ReplicaNoData:
			progress.NoData++
		case ReplicaGapRegistered:
			progress.Gaps++
		default:
			progress.Pending++
		}
	}
	return progress, nil
}

// ReplicaStates returns the current state of every registered replica.
func (p *PrivacyDsarPackage) ReplicaStates(reqID string) map[string]ReplicaState {
	p.mu.RLock()
	defer p.mu.RUnlock()
	req, ok := p.requests[reqID]
	if !ok {
		return nil
	}
	states := make(map[string]ReplicaState, len(req.Replicas))
	for replicaID, replica := range req.Replicas {
		if replica != nil {
			states[replicaID] = replica.State
		}
	}
	return states
}

// PackageForRequest returns the package sealed for the request, if any.
func (p *PrivacyDsarPackage) PackageForRequest(reqID string) (*DeliveryPackage, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	req, ok := p.requests[reqID]
	if !ok {
		return nil, ErrRequestNotFound
	}
	if req.PackageID == "" {
		return nil, ErrPackageNotFound
	}
	pkg, ok := p.packages[req.PackageID]
	if !ok {
		return nil, ErrPackageNotFound
	}
	return clonePackage(pkg), nil
}

// PackageItems returns a copy of the items of a sealed package.
func (p *PrivacyDsarPackage) PackageItems(packageID string) []PackageItem {
	p.mu.RLock()
	defer p.mu.RUnlock()
	pkg, ok := p.packages[packageID]
	if !ok {
		return nil
	}
	return append([]PackageItem(nil), pkg.Items...)
}

// Snapshot serializes the service state.
func (p *PrivacyDsarPackage) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return json.Marshal(serviceSnapshot{
		Version:     1,
		Requests:    p.requests,
		Packages:    p.packages,
		Credentials: p.credentials,
	})
}

// Restore replaces the service state from a snapshot.
func (p *PrivacyDsarPackage) Restore(data []byte) error {
	var snapshot serviceSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return err
	}
	if snapshot.Version != 1 {
		return errors.New("unsupported snapshot version")
	}

	requests := make(map[string]*requestRecord, len(snapshot.Requests))
	for reqID, req := range snapshot.Requests {
		if req == nil {
			return errors.New("snapshot contains a nil request")
		}
		if req.ID == "" {
			req.ID = reqID
		}
		if req.Replicas == nil {
			req.Replicas = make(map[string]*Replica)
		}
		if req.Receipts == nil {
			req.Receipts = make(map[string]ReplicaReceipt)
		}
		if req.Gaps == nil {
			req.Gaps = make(map[string]GapEntry)
		}
		ordered := make(map[string]struct{}, len(req.ReplicaOrder))
		for _, replicaID := range req.ReplicaOrder {
			ordered[replicaID] = struct{}{}
		}
		for replicaID, replica := range req.Replicas {
			if replica == nil {
				return errors.New("snapshot contains a nil replica")
			}
			if _, ok := ordered[replicaID]; !ok {
				req.ReplicaOrder = append(req.ReplicaOrder, replicaID)
				ordered[replicaID] = struct{}{}
			}
		}
		requests[reqID] = req
	}

	packages := make(map[string]*DeliveryPackage, len(snapshot.Packages))
	for packageID, pkg := range snapshot.Packages {
		if pkg == nil {
			return errors.New("snapshot contains a nil package")
		}
		if pkg.ID == "" {
			pkg.ID = packageID
		}
		packages[packageID] = pkg
	}

	credentials := make(map[string]*DownloadCredential, len(snapshot.Credentials))
	for token, credential := range snapshot.Credentials {
		if credential == nil {
			return errors.New("snapshot contains a nil credential")
		}
		if credential.Token == "" {
			credential.Token = token
		}
		credentials[token] = credential
	}

	p.mu.Lock()
	p.requests = requests
	p.packages = packages
	p.credentials = credentials
	p.mu.Unlock()
	return nil
}
