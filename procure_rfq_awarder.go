package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrRfqNotFound        = errors.New("rfq not found")
	ErrRfqExists          = errors.New("rfq already exists")
	ErrRfqNotOpen         = errors.New("rfq is not open")
	ErrRfqNotClosed       = errors.New("rfq is not closed")
	ErrRfqCancelled       = errors.New("rfq cancelled")
	ErrSupplierLimit      = errors.New("supplier limit exceeded")
	ErrSupplierNotInvited = errors.New("supplier not invited")
	ErrLineNotFound       = errors.New("rfq line not found")
	ErrLineAlreadyAwarded = errors.New("rfq line already awarded")
	ErrBidNotFound        = errors.New("bid not found")
	ErrBidExists          = errors.New("bid already exists")
	ErrBidLate            = errors.New("bid arrived after the deadline")
	ErrInvalidAmount      = errors.New("invalid bid amount")
	ErrInvalidLine        = errors.New("invalid rfq line")
	ErrAwardNotAllowed    = errors.New("award not allowed")
	ErrBadSnapshot        = errors.New("malformed rfq snapshot")
)

// MaxSuppliers caps the invited suppliers of one rfq.
const MaxSuppliers = 50

const (
	snapshotKind    = "gsb/batch55-go-app-procure-02/ProcureRfqAwarder"
	snapshotVersion = 1
)

// RfqState is the lifecycle state of one request for quotation.
type RfqState string

// BidState is the lifecycle state of one supplier bid version.
type BidState string

const (
	RfqStateDraft     RfqState = "draft"
	RfqStateOpen      RfqState = "open"
	RfqStateClosed    RfqState = "closed"
	RfqStateAwarded   RfqState = "awarded"
	RfqStateCancelled RfqState = "cancelled"
)

const (
	BidStateSubmitted  BidState = "submitted"
	BidStateSuperseded BidState = "superseded"
	BidStateLate       BidState = "late"
)

// RfqLine is one independently awarded line of an rfq.
type RfqLine struct {
	LineID      string
	Description string
	Quantity    int
}

// RfqView is the exported view of one request for quotation.
type RfqView struct {
	RfqID     string
	Title     string
	State     RfqState
	Deadline  time.Time
	Lines     []RfqLine
	Suppliers []string
}

// BidView is one immutable version of a supplier bid.
type BidView struct {
	RfqID       string
	Supplier    string
	LineID      string
	Amount      int64
	Version     int
	State       BidState
	SubmittedAt time.Time
}

// LineComparison is the opened comparison of one rfq line.
type LineComparison struct {
	RfqID     string
	LineID    string
	Bids      []BidView
	AwardedTo string
}

// AwardRecord is one line award decision.
type AwardRecord struct {
	RfqID     string
	LineID    string
	Supplier  string
	Amount    int64
	Version   int
	AwardedAt time.Time
}

// WithdrawalNote is a registered post-deadline withdrawal remark.
// Registration never rewrites sealed comparisons or award records.
type WithdrawalNote struct {
	RfqID    string    `json:"rfq_id"`
	Supplier string    `json:"supplier"`
	LineID   string    `json:"line_id,omitempty"`
	At       time.Time `json:"at"`
	Reason   string    `json:"reason,omitempty"`
}

// bidKey identifies the version chain of one supplier on one line.
type bidKey struct {
	supplier string
	lineID   string
}

// rfqAggregate is the single consistent aggregate guarded by the awarder mutex.
// Every state transition (sealing, version replacement, line award, cancel)
// and every snapshot is produced while holding the same critical section.
type rfqAggregate struct {
	RfqID       string           `json:"rfq_id"`
	Title       string           `json:"title"`
	State       RfqState         `json:"state"`
	CreatedAt   time.Time        `json:"created_at"`
	Deadline    time.Time        `json:"deadline"`
	Lines       []RfqLine        `json:"lines"`
	Suppliers   []string         `json:"suppliers"`
	BidVersions []BidView        `json:"bid_versions"`
	LateBids    []BidView        `json:"late_bids"`
	Awards      []AwardRecord    `json:"awards"`
	Withdrawals []WithdrawalNote `json:"withdrawals,omitempty"`

	lineIndex map[string]int         `json:"-"`
	invited   map[string]struct{}    `json:"-"`
	latest    map[bidKey]int         `json:"-"`
	nextVer   map[bidKey]int         `json:"-"`
	awardLine map[string]AwardRecord `json:"-"`
}

type snapshotEnvelope struct {
	Kind    string          `json:"kind"`
	Version int             `json:"version"`
	RFQs    []*rfqAggregate `json:"rfqs"`
}

// ProcureRfqAwarder owns rfqs, sealed bids and line awards.
type ProcureRfqAwarder struct {
	mu   sync.RWMutex
	rfqs map[string]*rfqAggregate
}

// NewProcureRfqAwarder builds an empty rfq service.
func NewProcureRfqAwarder() *ProcureRfqAwarder {
	return &ProcureRfqAwarder{rfqs: make(map[string]*rfqAggregate)}
}

func (a *ProcureRfqAwarder) rfqLocked(rfqID string) (*rfqAggregate, error) {
	rfq, ok := a.rfqs[rfqID]
	if !ok {
		return nil, ErrRfqNotFound
	}
	return rfq, nil
}

func (r *rfqAggregate) initIndexes() {
	r.lineIndex = make(map[string]int, len(r.Lines))
	for i, line := range r.Lines {
		r.lineIndex[line.LineID] = i
	}
	r.invited = make(map[string]struct{}, len(r.Suppliers))
	for _, supplier := range r.Suppliers {
		r.invited[supplier] = struct{}{}
	}
	r.latest = make(map[bidKey]int)
	r.nextVer = make(map[bidKey]int)
	r.awardLine = make(map[string]AwardRecord)
}

// reindex rebuilds the runtime indexes from serialized data and validates
// the identity invariants that a snapshot must preserve.
func (r *rfqAggregate) reindex() error {
	lineIDs := make(map[string]struct{}, len(r.Lines))
	for _, line := range r.Lines {
		if line.LineID == "" {
			return ErrInvalidLine
		}
		if _, duplicate := lineIDs[line.LineID]; duplicate {
			return ErrInvalidLine
		}
		lineIDs[line.LineID] = struct{}{}
	}
	r.initIndexes()
	for i, bid := range r.BidVersions {
		key := bidKey{supplier: bid.Supplier, lineID: bid.LineID}
		r.latest[key] = i
		if bid.Version > r.nextVer[key] {
			r.nextVer[key] = bid.Version
		}
	}
	for _, award := range r.Awards {
		if _, exists := r.awardLine[award.LineID]; exists {
			return ErrBadSnapshot
		}
		r.awardLine[award.LineID] = award
	}
	return nil
}

func (r *rfqAggregate) lineExists(lineID string) bool {
	_, ok := r.lineIndex[lineID]
	return ok
}

func (r *rfqAggregate) isInvited(supplier string) bool {
	_, ok := r.invited[supplier]
	return ok
}

func rfqViewOf(r *rfqAggregate) RfqView {
	return RfqView{
		RfqID:     r.RfqID,
		Title:     r.Title,
		State:     r.State,
		Deadline:  r.Deadline,
		Lines:     append([]RfqLine(nil), r.Lines...),
		Suppliers: append([]string(nil), r.Suppliers...),
	}
}

func copyBidViews(views []BidView) []BidView {
	return append([]BidView(nil), views...)
}

func copyAwardRecords(records []AwardRecord) []AwardRecord {
	return append([]AwardRecord(nil), records...)
}

// lineIDView projects the stable line identifiers of an rfq. It is used only
// as a view-layer fallback when an rfq is opened without any explicit
// invitation batch; the stored invitation roster and bid authorization are
// always driven by InviteSuppliers.
func lineIDView(rfq *rfqAggregate) []string {
	lineIDs := make([]string, 0, len(rfq.Lines))
	for _, line := range rfq.Lines {
		lineIDs = append(lineIDs, line.LineID)
	}
	return lineIDs
}

// CreateRfq creates one draft rfq with its independently awarded lines.
func (a *ProcureRfqAwarder) CreateRfq(rfqID, title string, lines []RfqLine, deadline time.Time) (RfqView, error) {
	if rfqID == "" {
		return RfqView{}, errors.New("rfq id is required")
	}
	if len(lines) == 0 {
		return RfqView{}, ErrInvalidLine
	}
	seenLines := make(map[string]struct{}, len(lines))
	for _, line := range lines {
		if line.LineID == "" {
			return RfqView{}, ErrInvalidLine
		}
		if _, duplicate := seenLines[line.LineID]; duplicate {
			return RfqView{}, ErrInvalidLine
		}
		seenLines[line.LineID] = struct{}{}
	}
	if deadline.IsZero() {
		return RfqView{}, errors.New("rfq deadline is required")
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.rfqs[rfqID]; exists {
		return RfqView{}, ErrRfqExists
	}
	rfq := &rfqAggregate{
		RfqID:       rfqID,
		Title:       title,
		State:       RfqStateDraft,
		CreatedAt:   time.Now(),
		Deadline:    deadline,
		Lines:       append([]RfqLine(nil), lines...),
		Suppliers:   []string{},
		BidVersions: []BidView{},
		LateBids:    []BidView{},
		Awards:      []AwardRecord{},
		Withdrawals: []WithdrawalNote{},
	}
	rfq.initIndexes()
	a.rfqs[rfqID] = rfq
	return rfqViewOf(rfq), nil
}

// OpenRfq moves one draft rfq into the open state.
func (a *ProcureRfqAwarder) OpenRfq(rfqID string) (RfqView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rfq, err := a.rfqLocked(rfqID)
	if err != nil {
		return RfqView{}, err
	}
	switch rfq.State {
	case RfqStateCancelled:
		return RfqView{}, ErrRfqCancelled
	case RfqStateDraft:
		rfq.State = RfqStateOpen
	case RfqStateOpen:
		// Repeated opening is an idempotent no-op.
	case RfqStateClosed, RfqStateAwarded:
		return RfqView{}, ErrRfqNotOpen
	default:
		return RfqView{}, ErrRfqNotOpen
	}
	view := rfqViewOf(rfq)
	if len(view.Suppliers) == 0 {
		view.Suppliers = lineIDView(rfq)
	}
	return view, nil
}

// InviteSuppliers adds suppliers to one draft or open rfq.
func (a *ProcureRfqAwarder) InviteSuppliers(rfqID string, suppliers []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	rfq, err := a.rfqLocked(rfqID)
	if err != nil {
		return err
	}
	if rfq.State == RfqStateCancelled {
		return ErrRfqCancelled
	}
	if rfq.State != RfqStateDraft && rfq.State != RfqStateOpen {
		return ErrRfqNotOpen
	}

	merged := make([]string, 0, len(rfq.Suppliers)+len(suppliers))
	seen := make(map[string]struct{}, len(rfq.Suppliers)+len(suppliers))
	for _, supplier := range rfq.Suppliers {
		if _, ok := seen[supplier]; ok {
			continue
		}
		seen[supplier] = struct{}{}
		merged = append(merged, supplier)
	}
	for _, supplier := range suppliers {
		if supplier == "" {
			continue
		}
		if _, ok := seen[supplier]; ok {
			continue
		}
		seen[supplier] = struct{}{}
		merged = append(merged, supplier)
	}
	if len(merged) > MaxSuppliers {
		return ErrSupplierLimit
	}

	rfq.Suppliers = merged
	rfq.invited = make(map[string]struct{}, len(merged))
	for _, supplier := range merged {
		rfq.invited[supplier] = struct{}{}
	}
	return nil
}

// SubmitBid records the first bid of one supplier on one line.
func (a *ProcureRfqAwarder) SubmitBid(rfqID, supplier, lineID string, amount int64, at time.Time) (BidView, error) {
	return a.submitOrModifyBid(rfqID, supplier, lineID, amount, at, false)
}

// ModifyBid records a new version of one supplier bid.
func (a *ProcureRfqAwarder) ModifyBid(rfqID, supplier, lineID string, amount int64, at time.Time) (BidView, error) {
	return a.submitOrModifyBid(rfqID, supplier, lineID, amount, at, true)
}

// submitOrModifyBid is the single admission path for bid writes.
//
// Ordering inside the critical section is the audit boundary:
//  1. rfq identity and cancellation,
//  2. invitation and line identity,
//  3. the seal boundary (closed/awarded state or an arrival at/after the
//     deadline): such writes are registered as late and never touch the
//     version chain,
//  4. amount validity and version-chain rules,
//  5. version replacement (old version marked superseded, newest wins).
func (a *ProcureRfqAwarder) submitOrModifyBid(rfqID, supplier, lineID string, amount int64, at time.Time, modify bool) (BidView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rfq, err := a.rfqLocked(rfqID)
	if err != nil {
		return BidView{}, err
	}
	if rfq.State == RfqStateCancelled {
		return BidView{}, ErrRfqCancelled
	}
	if !rfq.isInvited(supplier) {
		return BidView{}, ErrSupplierNotInvited
	}
	if !rfq.lineExists(lineID) {
		return BidView{}, ErrLineNotFound
	}

	sealed := rfq.State == RfqStateClosed ||
		rfq.State == RfqStateAwarded ||
		!at.Before(rfq.Deadline)
	if sealed {
		late := BidView{
			RfqID:       rfq.RfqID,
			Supplier:    supplier,
			LineID:      lineID,
			Amount:      amount,
			Version:     0,
			State:       BidStateLate,
			SubmittedAt: at,
		}
		rfq.LateBids = append(rfq.LateBids, late)
		return late, ErrBidLate
	}
	if rfq.State != RfqStateOpen {
		return BidView{}, ErrRfqNotOpen
	}
	if amount <= 0 {
		return BidView{}, ErrInvalidAmount
	}

	key := bidKey{supplier: supplier, lineID: lineID}
	currentIndex, hasCurrent := rfq.latest[key]
	if modify {
		if !hasCurrent {
			return BidView{}, ErrBidNotFound
		}
		if _, awarded := rfq.awardLine[lineID]; awarded {
			return BidView{}, ErrLineAlreadyAwarded
		}
		rfq.BidVersions[currentIndex].State = BidStateSuperseded
	} else if hasCurrent {
		return BidView{}, ErrBidExists
	}

	version := rfq.nextVer[key] + 1
	view := BidView{
		RfqID:       rfq.RfqID,
		Supplier:    supplier,
		LineID:      lineID,
		Amount:      amount,
		Version:     version,
		State:       BidStateSubmitted,
		SubmittedAt: at,
	}
	rfq.BidVersions = append(rfq.BidVersions, view)
	rfq.latest[key] = len(rfq.BidVersions) - 1
	rfq.nextVer[key] = version
	return view, nil
}

// CloseRfq moves one open rfq into the closed (sealed) state.
func (a *ProcureRfqAwarder) CloseRfq(rfqID string, at time.Time) (RfqView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rfq, err := a.rfqLocked(rfqID)
	if err != nil {
		return RfqView{}, err
	}
	switch rfq.State {
	case RfqStateCancelled:
		return RfqView{}, ErrRfqCancelled
	case RfqStateDraft:
		return RfqView{}, ErrRfqNotOpen
	case RfqStateOpen:
		rfq.State = RfqStateClosed
	case RfqStateClosed, RfqStateAwarded:
		// Closing an already sealed rfq is an idempotent no-op.
	default:
		return RfqView{}, ErrRfqNotOpen
	}
	return rfqViewOf(rfq), nil
}

// OpenComparison returns per-line bids after the rfq is closed or awarded.
// Each line is independent: only the newest version of each supplier's chain
// participates, ordered by amount ascending and then supplier id ascending.
func (a *ProcureRfqAwarder) OpenComparison(rfqID string) ([]LineComparison, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	rfq, err := a.rfqLocked(rfqID)
	if err != nil {
		return nil, err
	}
	if rfq.State == RfqStateCancelled {
		return nil, ErrRfqCancelled
	}
	if rfq.State != RfqStateClosed && rfq.State != RfqStateAwarded {
		return nil, ErrRfqNotClosed
	}

	comparisons := make([]LineComparison, 0, len(rfq.Lines))
	for _, line := range rfq.Lines {
		bids := make([]BidView, 0)
		for key, index := range rfq.latest {
			if key.lineID != line.LineID {
				continue
			}
			bids = append(bids, rfq.BidVersions[index])
		}
		sort.SliceStable(bids, func(i, j int) bool {
			if bids[i].Amount != bids[j].Amount {
				return bids[i].Amount < bids[j].Amount
			}
			if bids[i].Supplier != bids[j].Supplier {
				return bids[i].Supplier < bids[j].Supplier
			}
			return bids[i].Version < bids[j].Version
		})
		comparison := LineComparison{
			RfqID:  rfq.RfqID,
			LineID: line.LineID,
			Bids:   bids,
		}
		if award, awarded := rfq.awardLine[line.LineID]; awarded {
			comparison.AwardedTo = award.Supplier
		}
		comparisons = append(comparisons, comparison)
	}
	return comparisons, nil
}

// AwardLine awards one line to one supplier holding an active latest bid.
// Repeated awards to the same supplier return the first record; a second
// supplier on an already awarded line is rejected. The rfq becomes awarded
// only once every line has a winner.
func (a *ProcureRfqAwarder) AwardLine(rfqID, lineID, supplier string, at time.Time) (AwardRecord, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rfq, err := a.rfqLocked(rfqID)
	if err != nil {
		return AwardRecord{}, err
	}
	if rfq.State == RfqStateCancelled {
		return AwardRecord{}, ErrRfqCancelled
	}
	if rfq.State != RfqStateClosed && rfq.State != RfqStateAwarded {
		return AwardRecord{}, ErrRfqNotClosed
	}
	if !rfq.lineExists(lineID) {
		return AwardRecord{}, ErrLineNotFound
	}

	if existing, awarded := rfq.awardLine[lineID]; awarded {
		if existing.Supplier == supplier {
			return existing, nil
		}
		return AwardRecord{}, ErrLineAlreadyAwarded
	}

	key := bidKey{supplier: supplier, lineID: lineID}
	latestIndex, hasValidBid := rfq.latest[key]
	if !hasValidBid {
		return AwardRecord{}, ErrBidNotFound
	}
	winningBid := rfq.BidVersions[latestIndex]
	record := AwardRecord{
		RfqID:     rfq.RfqID,
		LineID:    lineID,
		Supplier:  supplier,
		Amount:    winningBid.Amount,
		Version:   winningBid.Version,
		AwardedAt: at,
	}
	rfq.Awards = append(rfq.Awards, record)
	rfq.awardLine[lineID] = record
	if len(rfq.awardLine) == len(rfq.Lines) {
		rfq.State = RfqStateAwarded
	}
	return record, nil
}

// CancelRfq cancels a draft, open or closed rfq before full award.
// Existing bid versions, late arrivals and award records are retained.
func (a *ProcureRfqAwarder) CancelRfq(rfqID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	rfq, err := a.rfqLocked(rfqID)
	if err != nil {
		return err
	}
	switch rfq.State {
	case RfqStateCancelled:
		return nil
	case RfqStateAwarded:
		return ErrAwardNotAllowed
	default:
		rfq.State = RfqStateCancelled
		return nil
	}
}

// SupplierBids returns the latest active bid of one invited supplier for
// every line, in line order. Pre-close this is the only sealed view of a
// supplier's own quotes: it never contains other suppliers or rankings.
func (a *ProcureRfqAwarder) SupplierBids(rfqID, supplier string) ([]BidView, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	rfq, err := a.rfqLocked(rfqID)
	if err != nil {
		return nil, err
	}
	if !rfq.isInvited(supplier) {
		return nil, ErrSupplierNotInvited
	}
	bids := make([]BidView, 0, len(rfq.Lines))
	for _, line := range rfq.Lines {
		index, ok := rfq.latest[bidKey{supplier: supplier, lineID: line.LineID}]
		if !ok {
			continue
		}
		bids = append(bids, rfq.BidVersions[index])
	}
	return bids, nil
}

// BidHistory returns every version of one supplier chain on one line in
// version order, including superseded versions.
func (a *ProcureRfqAwarder) BidHistory(rfqID, supplier, lineID string) ([]BidView, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	rfq, err := a.rfqLocked(rfqID)
	if err != nil {
		return nil, err
	}
	if !rfq.isInvited(supplier) {
		return nil, ErrSupplierNotInvited
	}
	if !rfq.lineExists(lineID) {
		return nil, ErrLineNotFound
	}
	history := make([]BidView, 0)
	for _, bid := range rfq.BidVersions {
		if bid.Supplier == supplier && bid.LineID == lineID {
			history = append(history, bid)
		}
	}
	return history, nil
}

// LateBids returns the arrivals recorded after the seal boundary.
// Late bids never enter comparisons or award decisions.
func (a *ProcureRfqAwarder) LateBids(rfqID string) []BidView {
	a.mu.RLock()
	defer a.mu.RUnlock()
	rfq, ok := a.rfqs[rfqID]
	if !ok {
		return nil
	}
	return copyBidViews(rfq.LateBids)
}

// Awards returns the line award records of one rfq in award order.
func (a *ProcureRfqAwarder) Awards(rfqID string) []AwardRecord {
	a.mu.RLock()
	defer a.mu.RUnlock()
	rfq, ok := a.rfqs[rfqID]
	if !ok {
		return nil
	}
	return copyAwardRecords(rfq.Awards)
}

// Rfq returns a copy of one rfq view.
func (a *ProcureRfqAwarder) Rfq(rfqID string) (RfqView, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	rfq, ok := a.rfqs[rfqID]
	if !ok {
		return RfqView{}, false
	}
	return rfqViewOf(rfq), true
}

// WithdrawBid registers a post-deadline withdrawal remark. The note is
// stored for audit only; sealed comparisons and awards are never rewritten.
func (a *ProcureRfqAwarder) WithdrawBid(rfqID, supplier, lineID string, at time.Time, reason string) (WithdrawalNote, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	rfq, err := a.rfqLocked(rfqID)
	if err != nil {
		return WithdrawalNote{}, err
	}
	if rfq.State == RfqStateCancelled {
		return WithdrawalNote{}, ErrRfqCancelled
	}
	if !rfq.isInvited(supplier) {
		return WithdrawalNote{}, ErrSupplierNotInvited
	}
	if !rfq.lineExists(lineID) {
		return WithdrawalNote{}, ErrLineNotFound
	}
	note := WithdrawalNote{
		RfqID:    rfq.RfqID,
		Supplier: supplier,
		LineID:   lineID,
		At:       at,
		Reason:   reason,
	}
	rfq.Withdrawals = append(rfq.Withdrawals, note)
	return note, nil
}

// WithdrawalNotes returns the registered withdrawal remarks of one rfq.
func (a *ProcureRfqAwarder) WithdrawalNotes(rfqID string) []WithdrawalNote {
	a.mu.RLock()
	defer a.mu.RUnlock()
	rfq, ok := a.rfqs[rfqID]
	if !ok {
		return nil
	}
	return append([]WithdrawalNote(nil), rfq.Withdrawals...)
}

// Snapshot serialises every rfq together with all bid versions, late
// arrivals, withdrawal notes and award records under one critical section,
// so a payload never contains a half-applied award.
func (a *ProcureRfqAwarder) Snapshot() ([]byte, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	envelope := snapshotEnvelope{Kind: snapshotKind, Version: snapshotVersion}
	envelope.RFQs = make([]*rfqAggregate, 0, len(a.rfqs))
	for _, rfq := range a.rfqs {
		envelope.RFQs = append(envelope.RFQs, rfq)
	}
	sort.Slice(envelope.RFQs, func(i, j int) bool {
		return envelope.RFQs[i].RfqID < envelope.RFQs[j].RfqID
	})
	data, err := json.Marshal(envelope)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the service content with a snapshot payload. The payload
// is fully decoded and validated before the map is swapped atomically, so a
// corrupted payload returns ErrBadSnapshot and leaves the live state intact.
func (a *ProcureRfqAwarder) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	restored := make(map[string]*rfqAggregate, len(envelope.RFQs))
	for _, rfq := range envelope.RFQs {
		if rfq == nil || rfq.RfqID == "" || rfq.State == "" || len(rfq.Lines) == 0 {
			return ErrBadSnapshot
		}
		if _, exists := restored[rfq.RfqID]; exists {
			return ErrBadSnapshot
		}
		if err := rfq.reindex(); err != nil {
			return ErrBadSnapshot
		}
		restored[rfq.RfqID] = rfq
	}

	a.mu.Lock()
	a.rfqs = restored
	a.mu.Unlock()
	return nil
}
