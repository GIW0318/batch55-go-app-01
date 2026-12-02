package task

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidReceipt    = errors.New("invalid receipt")
	ErrOutsideWindow     = errors.New("purchase outside claim window")
	ErrClaimNotFound     = errors.New("claim not found")
	ErrReviewRequired    = errors.New("review required before approval")
	ErrAlreadyDecided    = errors.New("claim already decided")
	ErrInvalidTransition = errors.New("invalid claim transition")
	ErrUnknownSKU        = errors.New("unknown sku")
	ErrUnknownTimezone   = errors.New("unknown store timezone")
	ErrInvalidWindow     = errors.New("invalid claim window")
	ErrInvalidSnapshot   = errors.New("invalid claim snapshot")
)

// Claim limits and reward basis.
const (
	MaxReceiptLines   = 60
	MaxClaims         = 1000
	RewardBasisPoints = 500

	RewardStatusPending = "pending"

	receiptTimeLayout = "2006-01-02T15:04:05"
	windowDateLayout  = "2006-01-02"
	snapshotVersion   = 1
)

// ReceiptIdentity is the business identity of one paper receipt.
type ReceiptIdentity struct {
	MerchantID  string
	StoreID     string
	TerminalID  string
	TicketNo    string
	PurchasedAt time.Time
}

// ReceiptLine is one matched merchandise line.
type ReceiptLine struct {
	SKU       string
	Qty       int
	UnitCents int64
}

// Receipt is the parsed receipt content.
type Receipt struct {
	Identity   ReceiptIdentity
	Lines      []ReceiptLine
	TotalCents int64
}

// ClaimState is the claim lifecycle state.
type ClaimState string

// Claim lifecycle states.
const (
	ClaimSubmitted     ClaimState = "submitted"
	ClaimParsing       ClaimState = "parsing"
	ClaimPendingReview ClaimState = "pending_review"
	ClaimApproved      ClaimState = "approved"
	ClaimRejected      ClaimState = "rejected"
	ClaimVoided        ClaimState = "voided"
)

// ReceiptClaim is one submitted receipt claim.
type ReceiptClaim struct {
	ClaimID           string
	AccountID         string
	Fingerprint       string
	Status            ClaimState
	NeedsManualReview bool
	Reviewed          bool
	Duplicate         bool
	RejectReason      string
	Lines             []ReceiptLine
	TotalCents        int64
	CreatedAt         time.Time
}

// RewardGrant is the reward instruction produced by an approval.
type RewardGrant struct {
	ClaimID     string
	AmountCents int64
	Status      string
}

// MarketingReceiptClaim manages receipt claims for one campaign window.
type MarketingReceiptClaim struct {
	mu sync.RWMutex

	storeTZ    string
	startDate  string
	endDate    string
	location   *time.Location
	windowFrom time.Time
	windowTo   time.Time

	claims        map[string]ReceiptClaim
	byFingerprint map[string]string
	rewards       []RewardGrant
}

// NewMarketingReceiptClaim builds an empty claim book for the given window.
func NewMarketingReceiptClaim(startDate, endDate, storeTZ string) (*MarketingReceiptClaim, error) {
	storeTZ = strings.TrimSpace(storeTZ)
	if storeTZ == "" {
		return nil, ErrUnknownTimezone
	}
	loc, err := time.LoadLocation(storeTZ)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknownTimezone, storeTZ)
	}

	startDate = strings.TrimSpace(startDate)
	endDate = strings.TrimSpace(endDate)
	windowFrom, err := time.ParseInLocation(windowDateLayout, startDate, loc)
	if err != nil {
		return nil, fmt.Errorf("%w: start date %q: %v", ErrInvalidWindow, startDate, err)
	}
	windowTo, err := time.ParseInLocation(windowDateLayout, endDate, loc)
	if err != nil {
		return nil, fmt.Errorf("%w: end date %q: %v", ErrInvalidWindow, endDate, err)
	}
	if windowTo.Before(windowFrom) {
		return nil, fmt.Errorf("%w: end date precedes start date", ErrInvalidWindow)
	}

	return &MarketingReceiptClaim{
		storeTZ:       storeTZ,
		startDate:     startDate,
		endDate:       endDate,
		location:      loc,
		windowFrom:    windowFrom,
		windowTo:      windowTo.AddDate(0, 0, 1),
		claims:        make(map[string]ReceiptClaim),
		byFingerprint: make(map[string]string),
	}, nil
}

// SubmitReceipt parses a raw receipt and registers one claim.
func (m *MarketingReceiptClaim) SubmitReceipt(accountID, raw string) (ReceiptClaim, error) {
	receipt, err := m.Parse(raw)
	if err != nil {
		return ReceiptClaim{}, err
	}
	fingerprint := m.Fingerprint(receipt.Identity)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureMaps()
	if !m.inWindowLocked(receipt.Identity.PurchasedAt) {
		return ReceiptClaim{}, ErrOutsideWindow
	}

	if claimID, ok := m.byFingerprint[fingerprint]; ok {
		claim, exists := m.claims[claimID]
		if exists {
			claim.Duplicate = true
			return cloneClaim(claim), nil
		}
	}

	claimID := "claim-" + fingerprint
	if _, exists := m.claims[claimID]; exists {
		// A hash collision must never merge two different receipt identities.
		claimID = fmt.Sprintf("%s-%d", claimID, len(m.claims)+1)
	}

	claim := ReceiptClaim{
		ClaimID:     claimID,
		AccountID:   accountID,
		Fingerprint: fingerprint,
		// Submission and parsing are completed synchronously. The observable
		// state after SubmitReceipt is therefore always pending review.
		Status:            ClaimPendingReview,
		NeedsManualReview: len(receipt.Lines) > MaxReceiptLines || len(m.claims) >= MaxClaims,
		Lines:             append([]ReceiptLine(nil), receipt.Lines...),
		TotalCents:        receipt.TotalCents,
		CreatedAt:         time.Now(),
	}
	m.claims[claimID] = claim
	m.byFingerprint[fingerprint] = claimID
	return cloneClaim(claim), nil
}

// Parse turns the raw receipt text into a Receipt.
func (m *MarketingReceiptClaim) Parse(raw string) (Receipt, error) {
	if m == nil {
		return Receipt{}, ErrInvalidReceipt
	}
	m.mu.RLock()
	location := m.location
	m.mu.RUnlock()
	if location == nil {
		return Receipt{}, ErrInvalidReceipt
	}

	text := strings.ReplaceAll(raw, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return Receipt{}, ErrInvalidReceipt
	}

	rows := strings.Split(text, "\n")
	header := strings.Split(rows[0], "|")
	if len(header) != 5 {
		return Receipt{}, ErrInvalidReceipt
	}
	fields := make([]string, len(header))
	for i, field := range header {
		fields[i] = strings.TrimSpace(field)
		if fields[i] == "" {
			return Receipt{}, ErrInvalidReceipt
		}
	}
	purchasedAt, err := time.ParseInLocation(receiptTimeLayout, fields[4], location)
	if err != nil {
		return Receipt{}, ErrInvalidReceipt
	}
	if len(rows) < 2 {
		return Receipt{}, ErrInvalidReceipt
	}

	receipt := Receipt{
		Identity: ReceiptIdentity{
			MerchantID:  fields[0],
			StoreID:     fields[1],
			TerminalID:  fields[2],
			TicketNo:    fields[3],
			PurchasedAt: purchasedAt,
		},
		Lines: make([]ReceiptLine, 0, len(rows)-1),
	}

	for _, row := range rows[1:] {
		parts := strings.Split(strings.TrimSpace(row), "|")
		if len(parts) != 3 {
			return Receipt{}, ErrInvalidReceipt
		}
		sku := strings.TrimSpace(parts[0])
		if sku == "" {
			return Receipt{}, ErrInvalidReceipt
		}
		qty, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || qty <= 0 {
			return Receipt{}, ErrInvalidReceipt
		}
		unitCents, err := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
		if err != nil || unitCents < 0 {
			return Receipt{}, ErrInvalidReceipt
		}
		if unitCents != 0 && int64(qty) > (int64(1<<63-1))/unitCents {
			return Receipt{}, ErrInvalidReceipt
		}
		lineAmount := int64(qty) * unitCents
		if lineAmount > int64(1<<63-1)-receipt.TotalCents {
			return Receipt{}, ErrInvalidReceipt
		}
		receipt.TotalCents += lineAmount
		receipt.Lines = append(receipt.Lines, ReceiptLine{
			SKU:       sku,
			Qty:       qty,
			UnitCents: unitCents,
		})
	}

	return receipt, nil
}

// MatchItems binds receipt lines to catalog unit prices.
func (m *MarketingReceiptClaim) MatchItems(receipt Receipt, catalog map[string]int64) ([]ReceiptLine, error) {
	matched := make([]ReceiptLine, 0, len(receipt.Lines))
	for _, line := range receipt.Lines {
		unitCents, ok := catalog[line.SKU]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrUnknownSKU, line.SKU)
		}
		matched = append(matched, ReceiptLine{
			SKU:       line.SKU,
			Qty:       line.Qty,
			UnitCents: unitCents,
		})
	}
	return matched, nil
}

// Review performs the manual review step on a pending claim.
func (m *MarketingReceiptClaim) Review(claimID string) (ReceiptClaim, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	claim, ok := m.claims[claimID]
	if !ok {
		return ReceiptClaim{}, ErrClaimNotFound
	}
	switch claim.Status {
	case ClaimPendingReview:
		claim.Reviewed = true
		m.claims[claimID] = claim
		return cloneClaim(claim), nil
	case ClaimApproved, ClaimRejected, ClaimVoided:
		return ReceiptClaim{}, decidedTransitionError("review", claim.Status)
	default:
		return ReceiptClaim{}, fmt.Errorf("%w: review from %s", ErrInvalidTransition, claim.Status)
	}
}

// Approve approves a reviewed claim and produces its reward grant.
func (m *MarketingReceiptClaim) Approve(claimID string) (RewardGrant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	claim, ok := m.claims[claimID]
	if !ok {
		return RewardGrant{}, ErrClaimNotFound
	}
	if claim.Status != ClaimPendingReview {
		if isDecided(claim.Status) {
			return RewardGrant{}, decidedTransitionError("approve", claim.Status)
		}
		return RewardGrant{}, fmt.Errorf("%w: approve from %s", ErrInvalidTransition, claim.Status)
	}
	if !claim.Reviewed {
		return RewardGrant{}, ErrReviewRequired
	}

	amount := rewardAmount(claim.TotalCents)
	grant := RewardGrant{
		ClaimID:     claim.ClaimID,
		AmountCents: amount,
		Status:      RewardStatusPending,
	}
	claim.Status = ClaimApproved
	m.claims[claimID] = claim
	m.rewards = append(m.rewards, grant)
	return grant, nil
}

// Reject rejects a claim and keeps the reason.
func (m *MarketingReceiptClaim) Reject(claimID, reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	claim, ok := m.claims[claimID]
	if !ok {
		return ErrClaimNotFound
	}
	if claim.Status != ClaimPendingReview {
		if isDecided(claim.Status) {
			return decidedTransitionError("reject", claim.Status)
		}
		return fmt.Errorf("%w: reject from %s", ErrInvalidTransition, claim.Status)
	}
	claim.Status = ClaimRejected
	claim.RejectReason = reason
	m.claims[claimID] = claim
	return nil
}

// Void voids a pending claim without releasing any inventory.
func (m *MarketingReceiptClaim) Void(claimID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	claim, ok := m.claims[claimID]
	if !ok {
		return ErrClaimNotFound
	}
	if claim.Status != ClaimPendingReview {
		return fmt.Errorf("%w: void from %s", ErrInvalidTransition, claim.Status)
	}
	claim.Status = ClaimVoided
	m.claims[claimID] = claim
	return nil
}

// ClaimStatus returns the current state of a claim.
func (m *MarketingReceiptClaim) ClaimStatus(claimID string) (ClaimState, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	claim, ok := m.claims[claimID]
	if !ok {
		return "", ErrClaimNotFound
	}
	return claim.Status, nil
}

// ClaimCount reports how many distinct claims were registered.
func (m *MarketingReceiptClaim) ClaimCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.claims)
}

// Rewards returns the reward grants in approval order.
func (m *MarketingReceiptClaim) Rewards() []RewardGrant {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]RewardGrant(nil), m.rewards...)
}

// Fingerprint returns the stable identity fingerprint of a receipt.
func (m *MarketingReceiptClaim) Fingerprint(identity ReceiptIdentity) string {
	hash := sha256.New()
	for _, value := range []string{
		identity.MerchantID,
		identity.StoreID,
		identity.TerminalID,
		identity.TicketNo,
		identity.PurchasedAt.UTC().Format(time.RFC3339Nano),
	} {
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(value)))
		_, _ = hash.Write(length[:])
		_, _ = hash.Write([]byte(value))
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// ExportSnapshot serialises the claim book for recovery.
func (m *MarketingReceiptClaim) ExportSnapshot() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	claims := make([]ReceiptClaim, 0, len(m.claims))
	for _, claim := range m.claims {
		claims = append(claims, cloneClaim(claim))
	}
	sort.Slice(claims, func(i, j int) bool {
		return claims[i].ClaimID < claims[j].ClaimID
	})

	snapshot := claimSnapshot{
		Version:   snapshotVersion,
		StoreTZ:   m.storeTZ,
		StartDate: m.startDate,
		EndDate:   m.endDate,
		Claims:    claims,
		Rewards:   append([]RewardGrant(nil), m.rewards...),
	}
	return json.Marshal(snapshot)
}

// RestoreSnapshot replaces the claim book with a snapshot payload.
func (m *MarketingReceiptClaim) RestoreSnapshot(data []byte) error {
	var snapshot claimSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSnapshot, err)
	}
	if snapshot.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidSnapshot, snapshot.Version)
	}

	restored, err := NewMarketingReceiptClaim(snapshot.StartDate, snapshot.EndDate, snapshot.StoreTZ)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSnapshot, err)
	}

	claimIDs := make(map[string]struct{}, len(snapshot.Claims))
	for _, claim := range snapshot.Claims {
		if claim.ClaimID == "" || claim.Fingerprint == "" {
			return fmt.Errorf("%w: claim id and fingerprint are required", ErrInvalidSnapshot)
		}
		if _, exists := claimIDs[claim.ClaimID]; exists {
			return fmt.Errorf("%w: duplicate claim id %q", ErrInvalidSnapshot, claim.ClaimID)
		}
		if !validClaimState(claim.Status) {
			return fmt.Errorf("%w: invalid state %q", ErrInvalidSnapshot, claim.Status)
		}
		if _, exists := restored.byFingerprint[claim.Fingerprint]; exists {
			return fmt.Errorf("%w: duplicate fingerprint %q", ErrInvalidSnapshot, claim.Fingerprint)
		}

		claim.Lines = append([]ReceiptLine(nil), claim.Lines...)
		restored.claims[claim.ClaimID] = claim
		restored.byFingerprint[claim.Fingerprint] = claim.ClaimID
		claimIDs[claim.ClaimID] = struct{}{}
	}

	rewardClaims := make(map[string]struct{}, len(snapshot.Rewards))
	for _, grant := range snapshot.Rewards {
		claim, exists := restored.claims[grant.ClaimID]
		if !exists {
			return fmt.Errorf("%w: reward for unknown claim %q", ErrInvalidSnapshot, grant.ClaimID)
		}
		if claim.Status != ClaimApproved {
			return fmt.Errorf("%w: reward for non-approved claim %q", ErrInvalidSnapshot, grant.ClaimID)
		}
		if _, exists := rewardClaims[grant.ClaimID]; exists {
			// Recovery must retain the one reward implied by an approved claim.
			continue
		}
		rewardClaims[grant.ClaimID] = struct{}{}
		restored.rewards = append(restored.rewards, grant)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.storeTZ = restored.storeTZ
	m.startDate = restored.startDate
	m.endDate = restored.endDate
	m.location = restored.location
	m.windowFrom = restored.windowFrom
	m.windowTo = restored.windowTo
	m.claims = restored.claims
	m.byFingerprint = restored.byFingerprint
	m.rewards = restored.rewards
	return nil
}

type claimSnapshot struct {
	Version   int            `json:"version"`
	StoreTZ   string         `json:"store_timezone"`
	StartDate string         `json:"start_date"`
	EndDate   string         `json:"end_date"`
	Claims    []ReceiptClaim `json:"claims"`
	Rewards   []RewardGrant  `json:"rewards"`
}

func (m *MarketingReceiptClaim) ensureMaps() {
	if m.claims == nil {
		m.claims = make(map[string]ReceiptClaim)
	}
	if m.byFingerprint == nil {
		m.byFingerprint = make(map[string]string)
	}
}

func (m *MarketingReceiptClaim) inWindowLocked(purchasedAt time.Time) bool {
	if m == nil || m.location == nil {
		return false
	}
	local := purchasedAt.In(m.location)
	return !local.Before(m.windowFrom) && local.Before(m.windowTo)
}

func cloneClaim(claim ReceiptClaim) ReceiptClaim {
	claim.Lines = append([]ReceiptLine(nil), claim.Lines...)
	return claim
}

func isDecided(state ClaimState) bool {
	return state == ClaimApproved || state == ClaimRejected || state == ClaimVoided
}

func decidedTransitionError(action string, state ClaimState) error {
	return errors.Join(
		ErrAlreadyDecided,
		fmt.Errorf("%w: cannot %s from %s", ErrInvalidTransition, action, state),
	)
}

func validClaimState(state ClaimState) bool {
	switch state {
	case ClaimSubmitted, ClaimParsing, ClaimPendingReview, ClaimApproved, ClaimRejected, ClaimVoided:
		return true
	default:
		return false
	}
}

func rewardAmount(totalCents int64) int64 {
	if totalCents <= 0 {
		return 0
	}
	return (totalCents/10000)*RewardBasisPoints + (totalCents%10000)*RewardBasisPoints/10000
}
