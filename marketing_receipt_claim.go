package task

import (
	"errors"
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
)

// Claim limits and reward basis.
const (
	MaxReceiptLines   = 60
	RewardBasisPoints = 500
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
}

// NewMarketingReceiptClaim builds an empty claim book for the given window.
func NewMarketingReceiptClaim(startDate, endDate, storeTZ string) (*MarketingReceiptClaim, error) {
	return &MarketingReceiptClaim{}, nil
}

// SubmitReceipt parses a raw receipt and registers one claim.
func (m *MarketingReceiptClaim) SubmitReceipt(accountID, raw string) (ReceiptClaim, error) {
	return ReceiptClaim{}, errNotImplemented
}

// Parse turns the raw receipt text into a Receipt.
func (m *MarketingReceiptClaim) Parse(raw string) (Receipt, error) {
	return Receipt{}, errNotImplemented
}

// MatchItems binds receipt lines to catalog unit prices.
func (m *MarketingReceiptClaim) MatchItems(receipt Receipt, catalog map[string]int64) ([]ReceiptLine, error) {
	return nil, errNotImplemented
}

// Review performs the manual review step on a pending claim.
func (m *MarketingReceiptClaim) Review(claimID string) (ReceiptClaim, error) {
	return ReceiptClaim{}, errNotImplemented
}

// Approve approves a reviewed claim and produces its reward grant.
func (m *MarketingReceiptClaim) Approve(claimID string) (RewardGrant, error) {
	return RewardGrant{}, errNotImplemented
}

// Reject rejects a claim and keeps the reason.
func (m *MarketingReceiptClaim) Reject(claimID, reason string) error {
	return errNotImplemented
}

// Void voids a pending claim without releasing any inventory.
func (m *MarketingReceiptClaim) Void(claimID string) error {
	return errNotImplemented
}

// ClaimStatus returns the current state of a claim.
func (m *MarketingReceiptClaim) ClaimStatus(claimID string) (ClaimState, error) {
	return "", errNotImplemented
}

// ClaimCount reports how many distinct claims were registered.
func (m *MarketingReceiptClaim) ClaimCount() int {
	return 0
}

// Rewards returns the reward grants in approval order.
func (m *MarketingReceiptClaim) Rewards() []RewardGrant {
	return nil
}

// Fingerprint returns the stable identity fingerprint of a receipt.
func (m *MarketingReceiptClaim) Fingerprint(identity ReceiptIdentity) string {
	return ""
}

// ExportSnapshot serialises the claim book for recovery.
func (m *MarketingReceiptClaim) ExportSnapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// RestoreSnapshot replaces the claim book with a snapshot payload.
func (m *MarketingReceiptClaim) RestoreSnapshot(data []byte) error {
	return errNotImplemented
}
