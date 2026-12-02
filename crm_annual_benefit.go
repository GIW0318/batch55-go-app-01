package task

import (
	"errors"
	"fmt"
	"sync"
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

type memberYearKey struct {
	memberID string
	year     int
}

type stockAccount struct {
	opening     int
	allocatable int
	occupied    int
	claimed     int
	reclaimed   int
}

// CrmAnnualBenefit owns annual grants, vouchers and benefit stock buckets.
type CrmAnnualBenefit struct {
	mu                sync.Mutex
	cfg               BenefitConfig
	now               time.Time
	nextID            uint64
	grants            map[string]*Grant
	grantByMemberYear map[memberYearKey]string
	vouchers          map[string]*Voucher
	vouchersByGrant   map[string][]string
	buckets           map[string]*stockAccount
	snapshots         map[memberYearKey]Eligibility
	ledger            []StockEntry
}

// NewCrmAnnualBenefit builds an empty benefit programme with the given limits.
func NewCrmAnnualBenefit(cfg BenefitConfig) *CrmAnnualBenefit {
	cfg = cloneBenefitConfig(cfg)
	c := &CrmAnnualBenefit{
		cfg:               cfg,
		grants:            make(map[string]*Grant),
		grantByMemberYear: make(map[memberYearKey]string),
		vouchers:          make(map[string]*Voucher),
		vouchersByGrant:   make(map[string][]string),
		buckets:           make(map[string]*stockAccount),
		snapshots:         make(map[memberYearKey]Eligibility),
	}

	for _, itemID := range c.cfg.Items {
		c.ensureBucketLocked(itemID, c.cfg.Stock[itemID])
	}
	for itemID, initialStock := range c.cfg.Stock {
		c.ensureBucketLocked(itemID, initialStock)
	}
	return c
}

// Config returns the limits the programme was built with.
func (c *CrmAnnualBenefit) Config() BenefitConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneBenefitConfig(c.cfg)
}

// SetNow moves the module clock used for grants, claims and expiry.
func (c *CrmAnnualBenefit) SetNow(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

// Generate creates the single annual grant of one member and year.
func (c *CrmAnnualBenefit) Generate(memberID string, year int) (*Grant, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := memberYearKey{memberID: memberID, year: year}
	if grantID, exists := c.grantByMemberYear[key]; exists {
		return cloneGrantPointer(c.grants[grantID]), nil
	}
	return cloneGrantPointer(c.createGrantLocked(key)), nil
}

// SnapshotEligibility evaluates the annual qualification of one member.
func (c *CrmAnnualBenefit) SnapshotEligibility(memberID string, year int, birthday time.Time) (Eligibility, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := memberYearKey{memberID: memberID, year: year}
	grantID, exists := c.grantByMemberYear[key]
	var grant *Grant
	if !exists {
		grant = c.createGrantLocked(key)
	} else {
		grant = c.grants[grantID]
	}

	eligible, reason := annualEligibility(year, birthday)
	snapshot := Eligibility{
		MemberID: memberID,
		Year:     year,
		Eligible: eligible,
		Birthday: birthday,
		Reason:   reason,
	}
	c.snapshots[key] = snapshot

	if eligible && grant.Status == GrantGenerated {
		grant.Status = GrantClaimable
	}
	return snapshot, nil
}

// IssueVoucher occupies one unit of stock and issues one voucher.
func (c *CrmAnnualBenefit) IssueVoucher(grantID, itemID string) (*Voucher, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	grant, ok := c.grants[grantID]
	if !ok {
		return nil, ErrGrantNotFound
	}
	switch grant.Status {
	case GrantClaimable, GrantPartiallyClaimed:
	default:
		if grant.Status == GrantEndedState || grant.Status == GrantRevokedState {
			return nil, ErrGrantEnded
		}
		return nil, ErrGrantNotClaimable
	}

	now := c.currentTimeLocked()
	if now.After(grant.Deadline) {
		return nil, ErrWindowClosed
	}
	if !containsItem(grant.Items, itemID) {
		return nil, ErrItemNotGranted
	}

	voucherIDs := c.vouchersByGrant[grantID]
	if c.cfg.MaxVouchersPerMember >= 0 && len(voucherIDs) >= c.cfg.MaxVouchersPerMember {
		return nil, ErrVoucherLimit
	}

	bucket := c.buckets[itemID]
	if bucket == nil || bucket.allocatable <= 0 {
		return nil, ErrStockExhausted
	}

	voucher := &Voucher{
		ID:       c.newIDLocked("voucher"),
		GrantID:  grant.ID,
		MemberID: grant.MemberID,
		ItemID:   itemID,
		Status:   VoucherIssued,
		IssuedAt: now,
	}
	c.vouchers[voucher.ID] = voucher
	c.vouchersByGrant[grantID] = append(voucherIDs, voucher.ID)

	bucket.allocatable--
	bucket.occupied++
	c.appendLedgerLocked(StockEntry{
		VoucherID: voucher.ID,
		GrantID:   grant.ID,
		ItemID:    itemID,
		Line:      StockLineOccupied,
		Qty:       1,
		At:        now,
	})

	return cloneVoucherPointer(voucher), nil
}

// Claim consumes one issued voucher and moves its stock to the claimed line.
func (c *CrmAnnualBenefit) Claim(voucherID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	voucher, ok := c.vouchers[voucherID]
	if !ok {
		return ErrVoucherNotFound
	}
	switch voucher.Status {
	case VoucherClaimed:
		return ErrVoucherClaimed
	case VoucherVoid:
		return ErrVoucherVoided
	case VoucherIssued:
	default:
		return ErrVoucherVoided
	}

	grant, ok := c.grants[voucher.GrantID]
	if !ok {
		return ErrGrantNotFound
	}
	if grant.Status == GrantEndedState || grant.Status == GrantRevokedState {
		return ErrGrantEnded
	}

	now := c.currentTimeLocked()
	if now.After(grant.Deadline) {
		return ErrWindowClosed
	}

	bucket := c.buckets[voucher.ItemID]
	if bucket == nil || bucket.occupied <= 0 {
		return ErrStockExhausted
	}

	bucket.occupied--
	bucket.claimed++
	voucher.Status = VoucherClaimed
	voucher.ClaimedAt = now

	if grant.Status == GrantClaimable {
		grant.Status = GrantPartiallyClaimed
	}
	c.appendLedgerLocked(StockEntry{
		VoucherID: voucher.ID,
		GrantID:   voucher.GrantID,
		ItemID:    voucher.ItemID,
		Line:      StockLineClaimed,
		Qty:       1,
		At:        now,
	})
	return nil
}

// RevokeVoucher voids one unclaimed voucher and returns its stock.
func (c *CrmAnnualBenefit) RevokeVoucher(voucherID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	voucher, ok := c.vouchers[voucherID]
	if !ok {
		return ErrVoucherNotFound
	}
	switch voucher.Status {
	case VoucherClaimed:
		return ErrVoucherClaimed
	case VoucherVoid:
		return ErrVoucherVoided
	case VoucherIssued:
	default:
		return ErrVoucherVoided
	}

	bucket := c.buckets[voucher.ItemID]
	if bucket == nil || bucket.occupied <= 0 {
		return ErrStockExhausted
	}

	now := c.currentTimeLocked()
	c.reclaimIssuedVoucherLocked(voucher, now)
	return nil
}

// ExpireWindow voids every unclaimed voucher after the claim window ends.
func (c *CrmAnnualBenefit) ExpireWindow(grantID string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	grant, ok := c.grants[grantID]
	if !ok {
		return nil, ErrGrantNotFound
	}
	if grant.Status == GrantEndedState || grant.Status == GrantRevokedState {
		return make([]string, 0), nil
	}

	now := c.currentTimeLocked()
	if now.Before(grant.Deadline) {
		return nil, ErrWindowOpen
	}

	expiredVouchers := make([]string, 0)
	for _, voucherID := range c.vouchersByGrant[grantID] {
		voucher := c.vouchers[voucherID]
		if voucher == nil || voucher.Status != VoucherIssued {
			continue
		}

		c.reclaimIssuedVoucherLocked(voucher, now)
		expiredVouchers = append(expiredVouchers, voucher.ID)
	}

	grant.Status = GrantEndedState
	return expiredVouchers, nil
}

// ReclaimStock returns occupied stock of one item to the allocatable bucket.
func (c *CrmAnnualBenefit) ReclaimStock(grantID, itemID string, qty int) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	grant, ok := c.grants[grantID]
	if !ok {
		return 0, ErrGrantNotFound
	}
	bucket, ok := c.buckets[itemID]
	if !ok || !containsItem(grant.Items, itemID) {
		return 0, ErrItemNotGranted
	}
	if qty < 0 {
		return 0, fmt.Errorf("reclaim quantity must not be negative: %d", qty)
	}
	if qty == 0 {
		return 0, nil
	}

	candidates := make([]*Voucher, 0)
	for _, voucherID := range c.vouchersByGrant[grantID] {
		voucher := c.vouchers[voucherID]
		if voucher != nil && voucher.ItemID == itemID && voucher.Status == VoucherIssued {
			candidates = append(candidates, voucher)
		}
	}

	reclaimed := qty
	if reclaimed > len(candidates) {
		reclaimed = len(candidates)
	}
	if reclaimed > bucket.occupied {
		reclaimed = bucket.occupied
	}
	if reclaimed == 0 {
		return 0, nil
	}

	now := c.currentTimeLocked()
	for index := 0; index < reclaimed; index++ {
		c.reclaimIssuedVoucherLocked(candidates[index], now)
	}
	return reclaimed, nil
}

// Grant returns one annual grant record.
func (c *CrmAnnualBenefit) Grant(grantID string) (Grant, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	grant, ok := c.grants[grantID]
	if !ok {
		return Grant{}, false
	}
	return cloneGrant(grant), true
}

// Voucher returns one voucher record.
func (c *CrmAnnualBenefit) Voucher(voucherID string) (Voucher, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	voucher, ok := c.vouchers[voucherID]
	if !ok {
		return Voucher{}, false
	}
	return *voucher, true
}

// Bucket returns the stock position of one item.
func (c *CrmAnnualBenefit) Bucket(itemID string) (StockBucket, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	bucket, ok := c.buckets[itemID]
	if !ok {
		return StockBucket{}, false
	}
	return StockBucket{
		ItemID:      itemID,
		Allocatable: bucket.allocatable,
		Occupied:    bucket.occupied,
		Claimed:     bucket.claimed,
		Reclaimed:   bucket.reclaimed,
	}, true
}

// Ledger returns the stock movement lines in order.
func (c *CrmAnnualBenefit) Ledger() []StockEntry {
	c.mu.Lock()
	defer c.mu.Unlock()

	ledger := make([]StockEntry, len(c.ledger))
	copy(ledger, c.ledger)
	return ledger
}

// GrantCount returns how many grants exist for one member and year.
func (c *CrmAnnualBenefit) GrantCount(memberID string, year int) int {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.grantByMemberYear[memberYearKey{memberID: memberID, year: year}]; ok {
		return 1
	}
	return 0
}

func (c *CrmAnnualBenefit) ensureBucketLocked(itemID string, initialStock int) *stockAccount {
	bucket, ok := c.buckets[itemID]
	if !ok {
		bucket = &stockAccount{
			opening:     initialStock,
			allocatable: initialStock,
		}
		c.buckets[itemID] = bucket
	}
	return bucket
}

func (c *CrmAnnualBenefit) currentTimeLocked() time.Time {
	if c.now.IsZero() {
		return time.Now()
	}
	return c.now
}

func (c *CrmAnnualBenefit) newIDLocked(prefix string) string {
	c.nextID++
	return fmt.Sprintf("%s-%06d", prefix, c.nextID)
}

func (c *CrmAnnualBenefit) appendLedgerLocked(entry StockEntry) {
	c.ledger = append(c.ledger, entry)
}

func (c *CrmAnnualBenefit) reclaimIssuedVoucherLocked(voucher *Voucher, at time.Time) {
	bucket := c.buckets[voucher.ItemID]
	if bucket != nil && bucket.occupied > 0 {
		bucket.occupied--
		bucket.allocatable++
		bucket.reclaimed++
	}
	voucher.Status = VoucherVoid
	c.appendLedgerLocked(StockEntry{
		VoucherID: voucher.ID,
		GrantID:   voucher.GrantID,
		ItemID:    voucher.ItemID,
		Line:      StockLineReclaimed,
		Qty:       1,
		At:        at,
	})
}

func (c *CrmAnnualBenefit) createGrantLocked(key memberYearKey) *Grant {
	now := c.currentTimeLocked()
	grant := &Grant{
		ID:        c.newIDLocked("grant"),
		MemberID:  key.memberID,
		Year:      key.year,
		Items:     append([]string(nil), c.cfg.Items...),
		Status:    GrantGenerated,
		CreatedAt: now,
		Deadline:  now.Add(c.cfg.Window),
	}
	c.grants[grant.ID] = grant
	c.grantByMemberYear[key] = grant.ID
	c.vouchersByGrant[grant.ID] = make([]string, 0)
	return grant
}

func cloneBenefitConfig(cfg BenefitConfig) BenefitConfig {
	clone := cfg
	clone.Items = append([]string(nil), cfg.Items...)
	if cfg.Stock != nil {
		clone.Stock = make(map[string]int, len(cfg.Stock))
		for itemID, stock := range cfg.Stock {
			clone.Stock[itemID] = stock
		}
	}
	return clone
}

func cloneGrant(grant *Grant) Grant {
	clone := *grant
	clone.Items = append([]string(nil), grant.Items...)
	return clone
}

func cloneGrantPointer(grant *Grant) *Grant {
	clone := cloneGrant(grant)
	return &clone
}

func cloneVoucherPointer(voucher *Voucher) *Voucher {
	clone := *voucher
	return &clone
}

func containsItem(items []string, itemID string) bool {
	for _, item := range items {
		if item == itemID {
			return true
		}
	}
	return false
}

func annualEligibility(year int, birthday time.Time) (bool, string) {
	if year <= 0 || birthday.IsZero() {
		return false, "invalid annual eligibility input"
	}

	_, month, day := birthday.Date()
	if month == time.February && day == 29 && !isLeapYear(year) {
		return true, "leap-day birthday has one stable annual attribution in the common-year cycle"
	}
	return true, "birthday is attributed to the requested annual benefit year"
}

func isLeapYear(year int) bool {
	return year%400 == 0 || (year%4 == 0 && year%100 != 0)
}
