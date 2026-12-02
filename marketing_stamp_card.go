package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidActivity      = errors.New("invalid activity configuration")
	ErrActivityNotFound     = errors.New("activity not found")
	ErrCardNotFound         = errors.New("card not found")
	ErrCardExists           = errors.New("card already exists for member")
	ErrInvalidVoucher       = errors.New("invalid voucher")
	ErrDuplicateVoucher     = errors.New("voucher already stamped on card")
	ErrOutsidePeriod        = errors.New("stamp time outside activity period")
	ErrDailyLimitReached    = errors.New("daily stamp limit reached")
	ErrCardLimitReached     = errors.New("card stamp limit reached")
	ErrCardCompleted        = errors.New("card completed and progress is read-only")
	ErrNotComplete          = errors.New("card has not reached its stamp limit")
	ErrRewardAlreadyIssued  = errors.New("reward already issued")
	ErrRewardNotClaimable   = errors.New("reward not claimable")
	ErrEntryNotFound        = errors.New("stamp entry not found")
	ErrEntryAlreadyReverted = errors.New("stamp entry already reverted")
	ErrCardClosed           = errors.New("card already closed")
)

// CardState enumerates the lifecycle of a stamp card.
type CardState string

const (
	CardCollecting    CardState = "collecting"
	CardCompleted     CardState = "completed"
	CardRewardReady   CardState = "reward_ready"
	CardRewardClaimed CardState = "reward_claimed"
	CardEnded         CardState = "ended"
)

// StampState enumerates the lifecycle of a single stamp entry.
type StampState string

const (
	StampValid    StampState = "valid"
	StampReverted StampState = "reverted"
)

// RewardState enumerates the lifecycle of a reward qualification.
type RewardState string

const (
	RewardPending   RewardState = "pending"
	RewardClaimable RewardState = "claimable"
	RewardClaimed   RewardState = "claimed"
	RewardExpired   RewardState = "expired"
)

// ActivityConfig describes one stamp campaign window and its limits.
type ActivityConfig struct {
	ActivityID  string
	PeriodStart time.Time
	PeriodEnd   time.Time
	Timezone    string
	DailyLimit  int
	CardLimit   int
	RewardValue int64
}

// Card is the projected state of one member's stamp card.
type Card struct {
	ID         string
	ActivityID string
	MemberID   string
	State      CardState
	StampCount int
	Limit      int
	OpenedAt   time.Time
}

// StampEntry is one registered or reverted stamp, including negative records.
type StampEntry struct {
	ID        string
	CardID    string
	VoucherID string
	Amount    int64
	StampedAt time.Time
	State     StampState
	Negative  bool
}

// Reward is a reward qualification produced by a completed card.
type Reward struct {
	ID     string
	CardID string
	State  RewardState
	Value  int64
}

// RevertResult reports the effect of reverting one voucher.
type RevertResult struct {
	Card     Card
	Entry    StampEntry
	Negative StampEntry
	Debt     int64
}

// MarketingStampCard owns campaign configuration, cards, stamp entries and rewards.
type MarketingStampCard struct {
}

// NewMarketingStampCard creates an empty stamp card ledger.
func NewMarketingStampCard() *MarketingStampCard {
	return &MarketingStampCard{}
}

// DefineActivity registers campaign configuration and its daily and card limits.
func (m *MarketingStampCard) DefineActivity(cfg ActivityConfig) error {
	return errNotImplemented
}

// OpenCard opens one card for a member inside an activity.
func (m *MarketingStampCard) OpenCard(activityID, memberID string) (Card, error) {
	return Card{}, errNotImplemented
}

// Stamp registers one consumption voucher on a card.
func (m *MarketingStampCard) Stamp(cardID, voucherID string, amount int64, at time.Time) (StampEntry, error) {
	return StampEntry{}, errNotImplemented
}

// DailyCount reports valid stamps on the activity-local day containing at.
func (m *MarketingStampCard) DailyCount(cardID string, at time.Time) (int, error) {
	return 0, errNotImplemented
}

// Complete freezes a fully stamped card.
func (m *MarketingStampCard) Complete(cardID string) (Card, error) {
	return Card{}, errNotImplemented
}

// IssueReward creates a claimable reward for a completed card.
func (m *MarketingStampCard) IssueReward(cardID string) (Reward, error) {
	return Reward{}, errNotImplemented
}

// ClaimReward marks a claimable reward as claimed.
func (m *MarketingStampCard) ClaimReward(cardID string) (Reward, error) {
	return Reward{}, errNotImplemented
}

// Revert reverts one voucher by appending a negative entry.
func (m *MarketingStampCard) Revert(cardID, voucherID string, at time.Time) (RevertResult, error) {
	return RevertResult{}, errNotImplemented
}

// Card returns a card by id.
func (m *MarketingStampCard) Card(cardID string) (Card, bool) {
	return Card{}, false
}

// Entries returns all stamp entries of a card in registration order.
func (m *MarketingStampCard) Entries(cardID string) []StampEntry {
	return nil
}

// Rewards returns all reward qualifications of a card.
func (m *MarketingStampCard) Rewards(cardID string) []Reward {
	return nil
}

// Debt returns the accrued debt of a card after reverts of claimed rewards.
func (m *MarketingStampCard) Debt(cardID string) int64 {
	return 0
}

// ExtendPeriod extends an activity end date without rewriting sealed days.
func (m *MarketingStampCard) ExtendPeriod(activityID string, newEnd time.Time) error {
	return errNotImplemented
}

// CloseCard ends a card whose reward has already been claimed.
func (m *MarketingStampCard) CloseCard(cardID string) (Card, error) {
	return Card{}, errNotImplemented
}
