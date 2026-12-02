package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrGrantNotFound     = errors.New("annual benefit grant not found")
	ErrVoucherNotFound   = errors.New("benefit voucher not found")
	ErrItemNotGranted    = errors.New("benefit item not in grant")
	ErrStockExhausted    = errors.New("benefit stock exhausted")
	ErrVoucherClaimed    = errors.New("benefit voucher already claimed")
	ErrVoucherVoided     = errors.New("benefit voucher void")
	ErrWindowClosed      = errors.New("benefit claim window closed")
	ErrWindowOpen        = errors.New("benefit claim window still open")
	ErrVoucherLimit      = errors.New("benefit voucher limit reached")
	ErrGrantEnded        = errors.New("annual benefit grant ended")
	ErrGrantNotClaimable = errors.New("annual benefit grant not claimable")
)

// Grant status values.
const (
	GrantGenerated        = "generated"
	GrantClaimable        = "claimable"
	GrantPartiallyClaimed = "partially_claimed"
	GrantEndedState       = "ended"
	GrantRevokedState     = "revoked"
)

// Voucher status values.
const (
	VoucherIssued  = "issued"
	VoucherClaimed = "claimed"
	VoucherVoid    = "void"
)

// Bucket line values used in the stock ledger.
const (
	StockLineAllocatable = "allocatable"
	StockLineOccupied    = "occupied"
	StockLineClaimed     = "claimed"
	StockLineReclaimed   = "reclaimed"
)

// BenefitConfig carries the stock and limits of one benefit programme.
type BenefitConfig struct {
	Items                []string
	Stock                map[string]int
	MaxVouchersPerMember int
	Window               time.Duration
}

// Grant is one annual benefit grant for a member and year.
type Grant struct {
	ID        string
	MemberID  string
	Year      int
	Items     []string
	Status    string
	CreatedAt time.Time
	Deadline  time.Time
}

// Voucher is one claimable certificate issued against a grant item.
type Voucher struct {
	ID        string
	GrantID   string
	MemberID  string
	ItemID    string
	Status    string
	IssuedAt  time.Time
	ClaimedAt time.Time
}

// StockBucket is the stock position of one benefit item.
type StockBucket struct {
	ItemID      string
	Allocatable int
	Occupied    int
	Claimed     int
	Reclaimed   int
}

// Eligibility is the annual qualification snapshot of one member.
type Eligibility struct {
	MemberID string
	Year     int
	Eligible bool
	Birthday time.Time
	Reason   string
}

// StockEntry is one line of the stock movement ledger.
type StockEntry struct {
	VoucherID string
	GrantID   string
	ItemID    string
	Line      string
	Qty       int
	At        time.Time
}

// CrmAnnualBenefit owns annual grants, vouchers and benefit stock buckets.
type CrmAnnualBenefit struct {
	cfg BenefitConfig
	now time.Time
}

// NewCrmAnnualBenefit builds an empty benefit programme with the given limits.
func NewCrmAnnualBenefit(cfg BenefitConfig) *CrmAnnualBenefit {
	return &CrmAnnualBenefit{cfg: cfg}
}

// Config returns the limits the programme was built with.
func (c *CrmAnnualBenefit) Config() BenefitConfig {
	return c.cfg
}

// SetNow moves the module clock used for grants, claims and expiry.
func (c *CrmAnnualBenefit) SetNow(now time.Time) {
	c.now = now
}

// Generate creates the single annual grant of one member and year.
func (c *CrmAnnualBenefit) Generate(memberID string, year int) (*Grant, error) {
	return nil, errNotImplemented
}

// SnapshotEligibility evaluates the annual qualification of one member.
func (c *CrmAnnualBenefit) SnapshotEligibility(memberID string, year int, birthday time.Time) (Eligibility, error) {
	return Eligibility{}, errNotImplemented
}

// IssueVoucher occupies one unit of stock and issues one voucher.
func (c *CrmAnnualBenefit) IssueVoucher(grantID, itemID string) (*Voucher, error) {
	return nil, errNotImplemented
}

// Claim consumes one issued voucher and moves its stock to the claimed line.
func (c *CrmAnnualBenefit) Claim(voucherID string) error {
	return errNotImplemented
}

// RevokeVoucher voids one unclaimed voucher and returns its stock.
func (c *CrmAnnualBenefit) RevokeVoucher(voucherID string) error {
	return errNotImplemented
}

// ExpireWindow voids every unclaimed voucher after the claim window ends.
func (c *CrmAnnualBenefit) ExpireWindow(grantID string) ([]string, error) {
	return nil, errNotImplemented
}

// ReclaimStock returns occupied stock of one item to the allocatable bucket.
func (c *CrmAnnualBenefit) ReclaimStock(grantID, itemID string, qty int) (int, error) {
	return 0, errNotImplemented
}

// Grant returns one annual grant record.
func (c *CrmAnnualBenefit) Grant(grantID string) (Grant, bool) {
	return Grant{}, false
}

// Voucher returns one voucher record.
func (c *CrmAnnualBenefit) Voucher(voucherID string) (Voucher, bool) {
	return Voucher{}, false
}

// Bucket returns the stock position of one item.
func (c *CrmAnnualBenefit) Bucket(itemID string) (StockBucket, bool) {
	return StockBucket{}, false
}

// Ledger returns the stock movement lines in order.
func (c *CrmAnnualBenefit) Ledger() []StockEntry {
	return nil
}

// GrantCount returns how many grants exist for one member and year.
func (c *CrmAnnualBenefit) GrantCount(memberID string, year int) int {
	return 0
}
