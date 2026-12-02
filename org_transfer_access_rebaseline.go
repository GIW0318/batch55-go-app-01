package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrInvalidInput            = errors.New("invalid input")
	ErrTransferExists          = errors.New("transfer order already exists")
	ErrTransferNotFound        = errors.New("transfer order not found")
	ErrBaselineNotFound        = errors.New("position baseline not found")
	ErrBaselineVersionConflict = errors.New("position baseline version already exists")
	ErrTransferState           = errors.New("transfer order state conflict")
	ErrEffectiveTooEarly       = errors.New("transfer effective date has not arrived")
	ErrTransferEffective       = errors.New("transfer order is already effective")
	ErrExceptionNotOwned       = errors.New("exception requires an accountable owner")
	ErrReceiptUnknown          = errors.New("receipt does not match a pending entitlement")
	ErrBadSnapshot             = errors.New("malformed access rebaseline snapshot")
)

// Transfer order states.
const (
	TransferDraft     = "draft"
	TransferPending   = "pending"
	TransferApplying  = "applying"
	TransferEffective = "effective"
	TransferRevoked   = "revoked"
)

// Exception states.
const (
	ExceptionRetained = "retained"
	ExceptionExpired  = "expired"
)

// Entitlement sources.
const (
	SourcePosition  = "position_baseline"
	SourceGrant     = "new_baseline_grant"
	SourceException = "exception_retention"
)

const (
	snapshotMagic  = "gsb/batch55-go-app-org-06/rebaseline-snapshot"
	snapshotSchema = 1
)

// OrgConfig carries the hard exception retention budget.
type OrgConfig struct {
	MaxExceptionRetention time.Duration
}

// BaselineEntitlement is one entitlement inside a position baseline.
type BaselineEntitlement struct {
	ID     string
	System string
}

// PositionBaseline is one immutable version of a position access baseline.
type PositionBaseline struct {
	PositionID   string
	Version      string
	Entitlements []BaselineEntitlement
}

// TransferOrder is one employee move between positions.
type TransferOrder struct {
	ID           string
	EmployeeID   string
	FromPosition string
	ToPosition   string
	FromVersion  string
	ToVersion    string
	State        string
	EffectiveAt  time.Time
	AppliedAt    time.Time
	CompletedAt  time.Time
}

// AccessDiff is the entitlement difference between two baseline versions.
type AccessDiff struct {
	Revoke []BaselineEntitlement
	Grant  []BaselineEntitlement
	Keep   []BaselineEntitlement
}

// ExceptionGrant is one old-baseline entitlement retained across the move.
type ExceptionGrant struct {
	ID            string
	TransferID    string
	EntitlementID string
	OwnerID       string
	Until         time.Time
	State         string
}

// RevokeReceipt records one system's answer for one old entitlement.
type RevokeReceipt struct {
	TransferID    string
	EntitlementID string
	System        string
	OK            bool
	At            time.Time
}

// EntitlementGrant is one active entitlement held by an employee.
type EntitlementGrant struct {
	ID     string
	System string
	Source string
}

// ApplyResult reports the per-entitlement progress of one transfer.
type ApplyResult struct {
	Transfer       TransferOrder
	Diff           AccessDiff
	PendingRevokes []BaselineEntitlement
	PendingGrants  []BaselineEntitlement
	Revoked        []BaselineEntitlement
	Granted        []BaselineEntitlement
}

// transferState is the mutable ledger record backing one transfer order.
type transferState struct {
	order   TransferOrder
	diff    AccessDiff
	granted map[string]bool
}

type snapshotEnvelope struct {
	Magic  string `json:"magic"`
	Schema int    `json:"schema"`
	Sum    string `json:"sum"`
	Body   []byte `json:"body"`
}

type snapshotFile struct {
	Magic      string                        `json:"magic"`
	Schema     int                           `json:"schema"`
	Cfg        OrgConfig                     `json:"cfg"`
	Baselines  []snapshotBaseline            `json:"baselines"`
	Employees  map[string][]EntitlementGrant `json:"employees"`
	Transfers  []snapshotTransfer            `json:"transfers"`
	Exceptions []ExceptionGrant              `json:"exceptions"`
	Receipts   []RevokeReceipt               `json:"receipts"`
}

type snapshotBaseline struct {
	PositionID   string                `json:"position_id"`
	Version      string                `json:"version"`
	Entitlements []BaselineEntitlement `json:"entitlements"`
}

type snapshotTransfer struct {
	Order   TransferOrder `json:"order"`
	Diff    AccessDiff    `json:"diff"`
	Granted []string      `json:"granted"`
}

// OrgTransferAccessRebaseline owns position baselines and transfer receipts.
type OrgTransferAccessRebaseline struct {
	mu  sync.Mutex
	cfg OrgConfig

	baselines     map[string]map[string]*PositionBaseline
	versionOrder  map[string][]string
	employees     map[string]map[string]EntitlementGrant
	transfers     map[string]*transferState
	transferOrder []string
	exceptions    map[string][]ExceptionGrant
	receipts      map[string][]RevokeReceipt
}

// NewOrgTransferAccessRebaseline builds an empty access rebaseline ledger.
func NewOrgTransferAccessRebaseline(cfg OrgConfig) *OrgTransferAccessRebaseline {
	return &OrgTransferAccessRebaseline{
		cfg:          cfg,
		baselines:    make(map[string]map[string]*PositionBaseline),
		versionOrder: make(map[string][]string),
		employees:    make(map[string]map[string]EntitlementGrant),
		transfers:    make(map[string]*transferState),
		exceptions:   make(map[string][]ExceptionGrant),
		receipts:     make(map[string][]RevokeReceipt),
	}
}

func cloneBaselineList(in []BaselineEntitlement) []BaselineEntitlement {
	out := make([]BaselineEntitlement, len(in))
	copy(out, in)
	return out
}

func cloneDiff(diff AccessDiff) AccessDiff {
	return AccessDiff{
		Revoke: cloneBaselineList(diff.Revoke),
		Grant:  cloneBaselineList(diff.Grant),
		Keep:   cloneBaselineList(diff.Keep),
	}
}

// computeDiff derives the frozen revoke/grant/keep sets from two baseline
// snapshots. Membership is by entitlement ID; ordering follows the source
// baseline publication order (revoke/keep follow the old side, grant the new).
func computeDiff(from, to []BaselineEntitlement) AccessDiff {
	fromIDs := make(map[string]BaselineEntitlement, len(from))
	for _, item := range from {
		fromIDs[item.ID] = item
	}
	toIDs := make(map[string]BaselineEntitlement, len(to))
	for _, item := range to {
		toIDs[item.ID] = item
	}

	diff := AccessDiff{
		Revoke: make([]BaselineEntitlement, 0),
		Grant:  make([]BaselineEntitlement, 0),
		Keep:   make([]BaselineEntitlement, 0),
	}
	for _, item := range from {
		if _, shared := toIDs[item.ID]; shared {
			diff.Keep = append(diff.Keep, item)
		} else {
			diff.Revoke = append(diff.Revoke, item)
		}
	}
	for _, item := range to {
		if _, shared := fromIDs[item.ID]; !shared {
			diff.Grant = append(diff.Grant, item)
		}
	}
	return diff
}

// latestBaselineLocked returns the most recently published version of a
// position. The caller holds o.mu.
func (o *OrgTransferAccessRebaseline) latestBaselineLocked(positionID string) (*PositionBaseline, bool) {
	versions := o.versionOrder[positionID]
	if len(versions) == 0 {
		return nil, false
	}
	version := versions[len(versions)-1]
	baseline := o.baselines[positionID][version]
	if baseline == nil {
		return nil, false
	}
	return baseline, true
}

func (o *OrgTransferAccessRebaseline) ensureEmployeeLocked(employeeID string) map[string]EntitlementGrant {
	grants := o.employees[employeeID]
	if grants == nil {
		grants = make(map[string]EntitlementGrant)
		o.employees[employeeID] = grants
	}
	return grants
}

// activeExceptionsLocked returns the accountable, retained exceptions of a
// transfer keyed by entitlement ID. Ownerless records are never honoured.
func (o *OrgTransferAccessRebaseline) activeExceptionsLocked(transferID string) map[string]ExceptionGrant {
	active := make(map[string]ExceptionGrant)
	for _, exception := range o.exceptions[transferID] {
		if exception.OwnerID == "" || exception.State != ExceptionRetained {
			continue
		}
		active[exception.EntitlementID] = exception
	}
	return active
}

// requiredRevokesLocked lists the old-baseline exclusive entitlements that
// still need a per-system revocation receipt, excluding valid exceptions.
// The caller holds o.mu.
func (o *OrgTransferAccessRebaseline) requiredRevokesLocked(transfer *transferState) []BaselineEntitlement {
	active := o.activeExceptionsLocked(transfer.order.ID)
	required := make([]BaselineEntitlement, 0, len(transfer.diff.Revoke))
	for _, item := range transfer.diff.Revoke {
		if _, excepted := active[item.ID]; excepted {
			continue
		}
		required = append(required, item)
	}
	return required
}

func (o *OrgTransferAccessRebaseline) receiptStateLocked(transferID string) (receipted map[string]bool, succeeded map[string]bool) {
	receipted = make(map[string]bool)
	succeeded = make(map[string]bool)
	for _, receipt := range o.receipts[transferID] {
		receipted[receipt.EntitlementID] = true
		if receipt.OK {
			succeeded[receipt.EntitlementID] = true
		}
	}
	return receipted, succeeded
}

func revokeSystem(transfer *transferState, entitlementID string) string {
	for _, item := range transfer.diff.Revoke {
		if item.ID == entitlementID {
			return item.System
		}
	}
	return ""
}

// reconcileLocked advances one transfer through the receipt/grant state
// machine. It must run inside the transfer critical section (o.mu held).
func (o *OrgTransferAccessRebaseline) reconcileLocked(transfer *transferState, at time.Time) {
	if transfer.order.State != TransferApplying {
		return
	}

	employee := o.ensureEmployeeLocked(transfer.order.EmployeeID)

	// Exception retention is active from the applying phase onward: excepted
	// old entitlements are excluded from the revocation checklist and remain
	// held under the exception source for their bounded retention window.
	for entitlementID := range o.activeExceptionsLocked(transfer.order.ID) {
		employee[entitlementID] = EntitlementGrant{
			ID:     entitlementID,
			System: revokeSystem(transfer, entitlementID),
			Source: SourceException,
		}
	}

	required := o.requiredRevokesLocked(transfer)
	receipted, succeeded := o.receiptStateLocked(transfer.order.ID)

	allReceipted := true
	for _, item := range required {
		if !receipted[item.ID] {
			allReceipted = false
			break
		}
	}
	if !allReceipted {
		return
	}

	// Grant phase: new-baseline exclusive entitlements are granted exactly
	// once. Common entitlements were never removed and are not re-granted.
	for _, item := range transfer.diff.Grant {
		if transfer.granted[item.ID] {
			continue
		}
		transfer.granted[item.ID] = true
		employee[item.ID] = EntitlementGrant{ID: item.ID, System: item.System, Source: SourceGrant}
	}

	allSucceeded := true
	for _, item := range required {
		if !succeeded[item.ID] {
			allSucceeded = false
			break
		}
	}
	if allSucceeded {
		transfer.order.State = TransferEffective
		transfer.order.CompletedAt = at
		return
	}
	// At least one revocation failed: new entitlements are granted but the
	// transfer stays applying so the failed old entitlement and the new
	// entitlements coexist pending compensation.
	transfer.order.State = TransferApplying
}

func (o *OrgTransferAccessRebaseline) buildResultLocked(transfer *transferState) ApplyResult {
	required := o.requiredRevokesLocked(transfer)
	_, succeeded := o.receiptStateLocked(transfer.order.ID)

	pendingRevokes := make([]BaselineEntitlement, 0)
	revoked := make([]BaselineEntitlement, 0)
	for _, item := range required {
		if succeeded[item.ID] {
			revoked = append(revoked, item)
		} else {
			pendingRevokes = append(pendingRevokes, item)
		}
	}

	pendingGrants := make([]BaselineEntitlement, 0)
	granted := make([]BaselineEntitlement, 0)
	for _, item := range transfer.diff.Grant {
		if transfer.granted[item.ID] {
			granted = append(granted, item)
		} else {
			pendingGrants = append(pendingGrants, item)
		}
	}

	return ApplyResult{
		Transfer:       transfer.order,
		Diff:           cloneDiff(transfer.diff),
		PendingRevokes: cloneBaselineList(pendingRevokes),
		PendingGrants:  cloneBaselineList(pendingGrants),
		Revoked:        cloneBaselineList(revoked),
		Granted:        cloneBaselineList(granted),
	}
}

// PublishBaseline appends an immutable baseline version for a position.
func (o *OrgTransferAccessRebaseline) PublishBaseline(positionID, version string, entitlements []BaselineEntitlement) error {
	if positionID == "" || version == "" {
		return ErrInvalidInput
	}
	seen := make(map[string]bool, len(entitlements))
	for _, item := range entitlements {
		if item.ID == "" || seen[item.ID] {
			return ErrInvalidInput
		}
		seen[item.ID] = true
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	if o.baselines[positionID] != nil {
		if _, exists := o.baselines[positionID][version]; exists {
			return ErrBaselineVersionConflict
		}
	}
	stored := cloneBaselineList(entitlements)
	if o.baselines[positionID] == nil {
		o.baselines[positionID] = make(map[string]*PositionBaseline)
	}
	o.baselines[positionID][version] = &PositionBaseline{
		PositionID:   positionID,
		Version:      version,
		Entitlements: stored,
	}
	o.versionOrder[positionID] = append(o.versionOrder[positionID], version)
	return nil
}

// AssignPosition initialises an employee's active entitlements from the latest
// baseline of a position, keeping exactly one grant per entitlement ID.
func (o *OrgTransferAccessRebaseline) AssignPosition(employeeID, positionID string) error {
	if employeeID == "" || positionID == "" {
		return ErrInvalidInput
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	baseline, ok := o.latestBaselineLocked(positionID)
	if !ok {
		return ErrBaselineNotFound
	}

	grants := make(map[string]EntitlementGrant, len(baseline.Entitlements))
	for _, item := range baseline.Entitlements {
		grants[item.ID] = EntitlementGrant{ID: item.ID, System: item.System, Source: SourcePosition}
	}
	o.employees[employeeID] = grants
	return nil
}

// RegisterTransfer captures the two current baseline versions and opens a
// pending transfer whose difference set is frozen for its whole lifetime.
func (o *OrgTransferAccessRebaseline) RegisterTransfer(transferID, employeeID, fromPosition, toPosition string, effectiveAt time.Time) (TransferOrder, error) {
	if transferID == "" || employeeID == "" || fromPosition == "" || toPosition == "" {
		return TransferOrder{}, ErrInvalidInput
	}
	if fromPosition == toPosition {
		return TransferOrder{}, ErrInvalidInput
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	if _, exists := o.transfers[transferID]; exists {
		return TransferOrder{}, ErrTransferExists
	}

	fromBaseline, ok := o.latestBaselineLocked(fromPosition)
	if !ok {
		return TransferOrder{}, ErrBaselineNotFound
	}
	toBaseline, ok := o.latestBaselineLocked(toPosition)
	if !ok {
		return TransferOrder{}, ErrBaselineNotFound
	}

	order := TransferOrder{
		ID:           transferID,
		EmployeeID:   employeeID,
		FromPosition: fromPosition,
		ToPosition:   toPosition,
		FromVersion:  fromBaseline.Version,
		ToVersion:    toBaseline.Version,
		State:        TransferPending,
		EffectiveAt:  effectiveAt,
	}
	o.transfers[transferID] = &transferState{
		order:   order,
		diff:    computeDiff(fromBaseline.Entitlements, toBaseline.Entitlements),
		granted: make(map[string]bool),
	}
	o.transferOrder = append(o.transferOrder, transferID)
	return order, nil
}

// PreviewDifference returns the frozen revoke/grant/keep split without
// mutating any ledger state.
func (o *OrgTransferAccessRebaseline) PreviewDifference(transferID string) (AccessDiff, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	transfer, ok := o.transfers[transferID]
	if !ok {
		return AccessDiff{}, ErrTransferNotFound
	}
	return cloneDiff(transfer.diff), nil
}

// BindException retains one old-baseline entitlement under an accountable
// owner for a bounded period. Only pending transfers may be excepted.
func (o *OrgTransferAccessRebaseline) BindException(transferID, entitlementID, ownerID string, until time.Time) (ExceptionGrant, error) {
	if ownerID == "" {
		return ExceptionGrant{}, ErrExceptionNotOwned
	}
	if entitlementID == "" {
		return ExceptionGrant{}, ErrInvalidInput
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	transfer, ok := o.transfers[transferID]
	if !ok {
		return ExceptionGrant{}, ErrTransferNotFound
	}
	if transfer.order.State != TransferPending {
		return ExceptionGrant{}, ErrTransferState
	}

	inRevoke := false
	for _, item := range transfer.diff.Revoke {
		if item.ID == entitlementID {
			inRevoke = true
			break
		}
	}
	if !inRevoke {
		return ExceptionGrant{}, ErrInvalidInput
	}

	effectiveAt := transfer.order.EffectiveAt
	if !until.After(effectiveAt) {
		return ExceptionGrant{}, ErrInvalidInput
	}
	if until.Sub(effectiveAt) > o.cfg.MaxExceptionRetention {
		return ExceptionGrant{}, ErrInvalidInput
	}

	exception := ExceptionGrant{
		ID:            fmt.Sprintf("exc-%s-%s", transferID, entitlementID),
		TransferID:    transferID,
		EntitlementID: entitlementID,
		OwnerID:       ownerID,
		Until:         until,
		State:         ExceptionRetained,
	}

	list := o.exceptions[transferID]
	replaced := false
	for index := range list {
		if list[index].EntitlementID == entitlementID {
			list[index] = exception
			replaced = true
			break
		}
	}
	if !replaced {
		list = append(list, exception)
	}
	o.exceptions[transferID] = list
	return exception, nil
}

// ApplyTransfer opens the applying phase at/after the effective instant and
// reports the current per-entitlement progress. Repeated calls while applying
// are idempotent and never regenerate pending items or duplicate grants.
func (o *OrgTransferAccessRebaseline) ApplyTransfer(transferID string, at time.Time) (ApplyResult, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	transfer, ok := o.transfers[transferID]
	if !ok {
		return ApplyResult{}, ErrTransferNotFound
	}

	switch transfer.order.State {
	case TransferPending:
		if at.Before(transfer.order.EffectiveAt) {
			return ApplyResult{}, ErrEffectiveTooEarly
		}
		transfer.order.State = TransferApplying
		transfer.order.AppliedAt = at
	case TransferApplying:
		// Idempotent progress refresh.
	case TransferEffective, TransferRevoked:
		return ApplyResult{}, ErrTransferState
	default:
		return ApplyResult{}, ErrTransferState
	}

	o.reconcileLocked(transfer, at)
	return o.buildResultLocked(transfer), nil
}

// RecordReceipt registers one per-system answer for one required old
// entitlement. A success removes the old grant; a failure keeps it and leaves
// the transfer in the dual-permission compensation state.
func (o *OrgTransferAccessRebaseline) RecordReceipt(transferID, entitlementID, system string, ok bool, at time.Time) (RevokeReceipt, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	transfer, exists := o.transfers[transferID]
	if !exists {
		return RevokeReceipt{}, ErrTransferNotFound
	}
	if transfer.order.State != TransferApplying {
		return RevokeReceipt{}, ErrReceiptUnknown
	}

	var matched *BaselineEntitlement
	for index := range transfer.diff.Revoke {
		item := &transfer.diff.Revoke[index]
		if item.ID != entitlementID {
			continue
		}
		if _, excepted := o.activeExceptionsLocked(transferID)[entitlementID]; excepted {
			continue
		}
		matched = item
		break
	}
	if matched == nil || matched.System != system {
		return RevokeReceipt{}, ErrReceiptUnknown
	}

	receipt := RevokeReceipt{
		TransferID:    transferID,
		EntitlementID: entitlementID,
		System:        system,
		OK:            ok,
		At:            at,
	}
	o.receipts[transferID] = append(o.receipts[transferID], receipt)

	employee := o.ensureEmployeeLocked(transfer.order.EmployeeID)
	if ok {
		delete(employee, entitlementID)
	} else {
		employee[entitlementID] = EntitlementGrant{
			ID:     entitlementID,
			System: matched.System,
			Source: SourcePosition,
		}
	}

	// Receipt registration and the ensuing grant/state transition complete in
	// the same critical section.
	o.reconcileLocked(transfer, at)
	return receipt, nil
}

// RevokeTransfer cancels a pending transfer without touching entitlements.
func (o *OrgTransferAccessRebaseline) RevokeTransfer(transferID string, _ time.Time) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	transfer, ok := o.transfers[transferID]
	if !ok {
		return ErrTransferNotFound
	}
	if transfer.order.State != TransferPending {
		return ErrTransferState
	}
	transfer.order.State = TransferRevoked
	return nil
}

// TransferOf returns a copy of one transfer order.
func (o *OrgTransferAccessRebaseline) TransferOf(transferID string) (TransferOrder, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()

	transfer, ok := o.transfers[transferID]
	if !ok {
		return TransferOrder{}, false
	}
	return transfer.order, true
}

// ExceptionsOf lists the exception grants of a transfer in binding order.
func (o *OrgTransferAccessRebaseline) ExceptionsOf(transferID string) []ExceptionGrant {
	o.mu.Lock()
	defer o.mu.Unlock()

	list := o.exceptions[transferID]
	if len(list) == 0 {
		return nil
	}
	return append([]ExceptionGrant(nil), list...)
}

// EntitlementsOf lists the active entitlements of an employee in id order.
func (o *OrgTransferAccessRebaseline) EntitlementsOf(employeeID string) []EntitlementGrant {
	o.mu.Lock()
	defer o.mu.Unlock()

	grants := o.employees[employeeID]
	result := make([]EntitlementGrant, 0, len(grants))
	for _, grant := range grants {
		result = append(result, grant)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].ID < result[j].ID
	})
	return result
}

// Snapshot serialises the rebaseline ledger for recovery.
func (o *OrgTransferAccessRebaseline) Snapshot() ([]byte, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	file := snapshotFile{
		Magic:      snapshotMagic,
		Schema:     snapshotSchema,
		Cfg:        o.cfg,
		Baselines:  make([]snapshotBaseline, 0),
		Employees:  make(map[string][]EntitlementGrant),
		Transfers:  make([]snapshotTransfer, 0),
		Exceptions: make([]ExceptionGrant, 0),
		Receipts:   make([]RevokeReceipt, 0),
	}

	for positionID, versions := range o.versionOrder {
		for _, version := range versions {
			baseline := o.baselines[positionID][version]
			if baseline == nil {
				continue
			}
			file.Baselines = append(file.Baselines, snapshotBaseline{
				PositionID:   positionID,
				Version:      version,
				Entitlements: cloneBaselineList(baseline.Entitlements),
			})
		}
	}

	for employeeID, grants := range o.employees {
		list := make([]EntitlementGrant, 0, len(grants))
		for _, grant := range grants {
			list = append(list, grant)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
		file.Employees[employeeID] = list
	}

	for _, transferID := range o.transferOrder {
		transfer := o.transfers[transferID]
		if transfer == nil {
			continue
		}
		granted := make([]string, 0, len(transfer.granted))
		for entitlementID := range transfer.granted {
			granted = append(granted, entitlementID)
		}
		sort.Strings(granted)
		file.Transfers = append(file.Transfers, snapshotTransfer{
			Order:   transfer.order,
			Diff:    cloneDiff(transfer.diff),
			Granted: granted,
		})
		file.Exceptions = append(file.Exceptions, o.exceptions[transferID]...)
		file.Receipts = append(file.Receipts, o.receipts[transferID]...)
	}

	body, err := json.Marshal(file)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	envelope := snapshotEnvelope{
		Magic:  snapshotMagic,
		Schema: snapshotSchema,
		Sum:    hex.EncodeToString(sum[:]),
		Body:   body,
	}
	return json.Marshal(envelope)
}

// Restore replaces the rebaseline ledger with a validated snapshot payload.
// Any corrupt or tampered payload returns ErrBadSnapshot and leaves the
// existing ledger untouched.
func (o *OrgTransferAccessRebaseline) Restore(data []byte) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Schema != snapshotSchema {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.Body)
	if hex.EncodeToString(sum[:]) != envelope.Sum {
		return ErrBadSnapshot
	}

	var file snapshotFile
	if err := json.Unmarshal(envelope.Body, &file); err != nil {
		return ErrBadSnapshot
	}
	if file.Magic != snapshotMagic || file.Schema != snapshotSchema {
		return ErrBadSnapshot
	}

	baselines := make(map[string]map[string]*PositionBaseline)
	versionOrder := make(map[string][]string)
	for _, baseline := range file.Baselines {
		if baseline.PositionID == "" || baseline.Version == "" {
			return ErrBadSnapshot
		}
		for _, item := range baseline.Entitlements {
			if item.ID == "" {
				return ErrBadSnapshot
			}
		}
		if baselines[baseline.PositionID] == nil {
			baselines[baseline.PositionID] = make(map[string]*PositionBaseline)
		}
		if _, exists := baselines[baseline.PositionID][baseline.Version]; exists {
			return ErrBadSnapshot
		}
		stored := cloneBaselineList(baseline.Entitlements)
		baselines[baseline.PositionID][baseline.Version] = &PositionBaseline{
			PositionID:   baseline.PositionID,
			Version:      baseline.Version,
			Entitlements: stored,
		}
		versionOrder[baseline.PositionID] = append(versionOrder[baseline.PositionID], baseline.Version)
	}

	employees := make(map[string]map[string]EntitlementGrant)
	for employeeID, grants := range file.Employees {
		record := make(map[string]EntitlementGrant, len(grants))
		for _, grant := range grants {
			if grant.ID == "" {
				return ErrBadSnapshot
			}
			record[grant.ID] = grant
		}
		employees[employeeID] = record
	}

	transfers := make(map[string]*transferState)
	transferOrder := make([]string, 0, len(file.Transfers))
	for _, snapshotTransfer := range file.Transfers {
		order := snapshotTransfer.Order
		if order.ID == "" {
			return ErrBadSnapshot
		}
		if _, exists := transfers[order.ID]; exists {
			return ErrBadSnapshot
		}
		granted := make(map[string]bool, len(snapshotTransfer.Granted))
		for _, entitlementID := range snapshotTransfer.Granted {
			granted[entitlementID] = true
		}
		transfers[order.ID] = &transferState{
			order:   order,
			diff:    cloneDiff(snapshotTransfer.Diff),
			granted: granted,
		}
		transferOrder = append(transferOrder, order.ID)
	}

	exceptions := make(map[string][]ExceptionGrant)
	for _, exception := range file.Exceptions {
		if exception.TransferID == "" || exception.EntitlementID == "" {
			return ErrBadSnapshot
		}
		exceptions[exception.TransferID] = append(exceptions[exception.TransferID], exception)
	}

	receipts := make(map[string][]RevokeReceipt)
	for _, receipt := range file.Receipts {
		if receipt.TransferID == "" || receipt.EntitlementID == "" {
			return ErrBadSnapshot
		}
		receipts[receipt.TransferID] = append(receipts[receipt.TransferID], receipt)
	}

	o.cfg = file.Cfg
	o.baselines = baselines
	o.versionOrder = versionOrder
	o.employees = employees
	o.transfers = transfers
	o.transferOrder = transferOrder
	o.exceptions = exceptions
	o.receipts = receipts
	return nil
}
