package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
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
//
// Accounting policy retained with every card:
//
//   - Day boundaries are calculated with ActivityConfig.Timezone through
//     time.Location. The server process timezone is never used to split days.
//     PeriodStart and PeriodEnd remain absolute instants and are compared as
//     supplied time.Time values.
//   - ExtendPeriod changes only the activity PeriodEnd. Timezone and DailyLimit
//     are unchanged. DailyCount is derived from immutable entry timestamps, so
//     days already registered before an extension keep their local-day key and
//     count; the added window uses the same configured daily cap.
//   - VoucherID is the unique consumption-voucher key on a card. A reverted
//     original remains registered and can never be submitted again. Revert
//     marks that original StampReverted and appends one negative adjustment.
//   - Complete freezes the qualification count at CardLimit. Later reversals
//     update entry states and append adjustments but do not rewrite the frozen
//     Card.StampCount or reset an issued/claimed reward.
//   - Before Complete, a reversal reduces the card's current valid progress.
//     After Complete but before reward claim, progress stays frozen and no
//     debt is created. After RewardClaimed, each reversal adds the claimed
//     reward's Value to Debt; Debt is therefore a reward-level accrued amount,
//     not the sum of negative voucher amounts. The claimed reward remains
//     RewardClaimed and is not automatically recovered.
type MarketingStampCard struct {
	mu          sync.Mutex
	sequence    uint64
	activities  map[string]*activityRecord
	cards       map[string]*cardRecord
	memberCards map[string]map[string]string
}

type activityRecord struct {
	config   ActivityConfig
	location *time.Location
}

type cardRecord struct {
	card           Card
	entries        []StampEntry
	voucherIndexes map[string]int
	rewards        []Reward
	debt           int64
}

// NewMarketingStampCard creates an empty stamp card ledger.
func NewMarketingStampCard() *MarketingStampCard {
	m := &MarketingStampCard{}
	m.initLocked()
	return m
}

func (m *MarketingStampCard) initLocked() {
	if m.activities == nil {
		m.activities = make(map[string]*activityRecord)
	}
	if m.cards == nil {
		m.cards = make(map[string]*cardRecord)
	}
	if m.memberCards == nil {
		m.memberCards = make(map[string]map[string]string)
	}
}

func (m *MarketingStampCard) newIDLocked(prefix string) string {
	m.sequence++
	return fmt.Sprintf("%s-%d", prefix, m.sequence)
}

func activityDay(location *time.Location, at time.Time) string {
	return at.In(location).Format("2006-01-02")
}

func (c *cardRecord) validStampCountLocked() int {
	count := 0
	for _, entry := range c.entries {
		if !entry.Negative && entry.State == StampValid {
			count++
		}
	}
	return count
}

func (m *MarketingStampCard) activityForCardLocked(card *Card) (*activityRecord, error) {
	activity, ok := m.activities[card.ActivityID]
	if !ok {
		return nil, ErrActivityNotFound
	}
	return activity, nil
}

// DefineActivity registers campaign configuration and its daily and card limits.
func (m *MarketingStampCard) DefineActivity(cfg ActivityConfig) error {
	location, err := time.LoadLocation(cfg.Timezone)
	if err != nil ||
		!cfg.PeriodStart.Before(cfg.PeriodEnd) ||
		cfg.DailyLimit <= 0 ||
		cfg.CardLimit <= 0 ||
		cfg.RewardValue < 0 {
		return ErrInvalidActivity
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	m.activities[cfg.ActivityID] = &activityRecord{
		config:   cfg,
		location: location,
	}
	if m.memberCards[cfg.ActivityID] == nil {
		m.memberCards[cfg.ActivityID] = make(map[string]string)
	}
	return nil
}

// OpenCard opens one card for a member inside an activity.
func (m *MarketingStampCard) OpenCard(activityID, memberID string) (Card, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	activity, ok := m.activities[activityID]
	if !ok {
		return Card{}, ErrActivityNotFound
	}

	members := m.memberCards[activityID]
	if members == nil {
		members = make(map[string]string)
		m.memberCards[activityID] = members
	}
	if existingCardID, exists := members[memberID]; exists {
		if _, cardExists := m.cards[existingCardID]; cardExists {
			return Card{}, ErrCardExists
		}
	}

	cardID := m.newIDLocked("card")
	card := Card{
		ID:         cardID,
		ActivityID: activityID,
		MemberID:   memberID,
		State:      CardCollecting,
		StampCount: 0,
		Limit:      activity.config.CardLimit,
		OpenedAt:   time.Now().In(activity.location),
	}
	m.cards[cardID] = &cardRecord{
		card:           card,
		entries:        make([]StampEntry, 0),
		voucherIndexes: make(map[string]int),
		rewards:        make([]Reward, 0),
	}
	members[memberID] = cardID
	return card, nil
}

// Stamp registers one consumption voucher on a card.
func (m *MarketingStampCard) Stamp(cardID, voucherID string, amount int64, at time.Time) (StampEntry, error) {
	if strings.TrimSpace(voucherID) == "" {
		return StampEntry{}, ErrInvalidVoucher
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	cardRecord, ok := m.cards[cardID]
	if !ok {
		return StampEntry{}, ErrCardNotFound
	}
	if cardRecord.card.State == CardEnded {
		return StampEntry{}, ErrCardClosed
	}
	if cardRecord.card.State != CardCollecting {
		return StampEntry{}, ErrCardCompleted
	}

	activity, err := m.activityForCardLocked(&cardRecord.card)
	if err != nil {
		return StampEntry{}, err
	}
	if at.Before(activity.config.PeriodStart) || !at.Before(activity.config.PeriodEnd) {
		return StampEntry{}, ErrOutsidePeriod
	}
	if _, exists := cardRecord.voucherIndexes[voucherID]; exists {
		return StampEntry{}, ErrDuplicateVoucher
	}

	day := activityDay(activity.location, at)
	validCount := 0
	dailyCount := 0
	for _, entry := range cardRecord.entries {
		if entry.Negative || entry.State != StampValid {
			continue
		}
		validCount++
		if activityDay(activity.location, entry.StampedAt) == day {
			dailyCount++
		}
	}
	if dailyCount >= activity.config.DailyLimit {
		return StampEntry{}, ErrDailyLimitReached
	}
	if validCount >= cardRecord.card.Limit {
		return StampEntry{}, ErrCardLimitReached
	}

	entry := StampEntry{
		ID:        m.newIDLocked("stamp"),
		CardID:    cardID,
		VoucherID: voucherID,
		Amount:    amount,
		StampedAt: at,
		State:     StampValid,
	}
	cardRecord.entries = append(cardRecord.entries, entry)
	cardRecord.voucherIndexes[voucherID] = len(cardRecord.entries) - 1
	cardRecord.card.StampCount = validCount + 1
	return entry, nil
}

// DailyCount reports valid stamps on the activity-local day containing at.
func (m *MarketingStampCard) DailyCount(cardID string, at time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	cardRecord, ok := m.cards[cardID]
	if !ok {
		return 0, ErrCardNotFound
	}
	activity, err := m.activityForCardLocked(&cardRecord.card)
	if err != nil {
		return 0, err
	}

	day := activityDay(activity.location, at)
	count := 0
	for _, entry := range cardRecord.entries {
		if entry.Negative || entry.State != StampValid {
			continue
		}
		if activityDay(activity.location, entry.StampedAt) == day {
			count++
		}
	}
	return count, nil
}

// Complete freezes a fully stamped card.
func (m *MarketingStampCard) Complete(cardID string) (Card, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	cardRecord, ok := m.cards[cardID]
	if !ok {
		return Card{}, ErrCardNotFound
	}
	if cardRecord.card.State != CardCollecting {
		return cardRecord.card, nil
	}

	cardRecord.card.StampCount = cardRecord.validStampCountLocked()
	if cardRecord.card.StampCount < cardRecord.card.Limit {
		return Card{}, ErrNotComplete
	}

	cardRecord.card.State = CardCompleted
	return cardRecord.card, nil
}

// IssueReward creates a claimable reward for a completed card.
func (m *MarketingStampCard) IssueReward(cardID string) (Reward, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	cardRecord, ok := m.cards[cardID]
	if !ok {
		return Reward{}, ErrCardNotFound
	}
	if len(cardRecord.rewards) > 0 {
		return Reward{}, ErrRewardAlreadyIssued
	}
	if cardRecord.card.State != CardCompleted {
		return Reward{}, ErrNotComplete
	}

	activity, err := m.activityForCardLocked(&cardRecord.card)
	if err != nil {
		return Reward{}, err
	}

	reward := Reward{
		ID:     m.newIDLocked("reward"),
		CardID: cardID,
		State:  RewardClaimable,
		Value:  activity.config.RewardValue,
	}
	cardRecord.rewards = append(cardRecord.rewards, reward)
	cardRecord.card.State = CardRewardReady
	return reward, nil
}

// ClaimReward marks a claimable reward as claimed.
func (m *MarketingStampCard) ClaimReward(cardID string) (Reward, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	cardRecord, ok := m.cards[cardID]
	if !ok {
		return Reward{}, ErrCardNotFound
	}
	if cardRecord.card.State == CardEnded {
		return Reward{}, ErrCardClosed
	}
	if len(cardRecord.rewards) == 0 || cardRecord.rewards[0].State != RewardClaimable {
		return Reward{}, ErrRewardNotClaimable
	}

	cardRecord.rewards[0].State = RewardClaimed
	cardRecord.card.State = CardRewardClaimed
	return cardRecord.rewards[0], nil
}

// Revert reverts one voucher by appending a negative entry.
func (m *MarketingStampCard) Revert(cardID, voucherID string, at time.Time) (RevertResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	cardRecord, ok := m.cards[cardID]
	if !ok {
		return RevertResult{}, ErrCardNotFound
	}
	if cardRecord.card.State == CardEnded {
		return RevertResult{}, ErrCardClosed
	}

	entryIndex, exists := cardRecord.voucherIndexes[voucherID]
	if !exists {
		return RevertResult{}, ErrEntryNotFound
	}
	original := cardRecord.entries[entryIndex]
	if original.State == StampReverted {
		return RevertResult{}, ErrEntryAlreadyReverted
	}

	cardRecord.entries[entryIndex].State = StampReverted
	negative := StampEntry{
		ID:        m.newIDLocked("reversal"),
		CardID:    cardID,
		VoucherID: original.VoucherID,
		Amount:    -original.Amount,
		StampedAt: at,
		State:     StampValid,
		Negative:  true,
	}
	cardRecord.entries = append(cardRecord.entries, negative)

	if cardRecord.card.State == CardCollecting {
		cardRecord.card.StampCount = cardRecord.validStampCountLocked()
	}
	if cardRecord.card.State == CardRewardClaimed {
		for _, reward := range cardRecord.rewards {
			if reward.State == RewardClaimed {
				cardRecord.debt += reward.Value
				break
			}
		}
	}

	return RevertResult{
		Card:     cardRecord.card,
		Entry:    cardRecord.entries[entryIndex],
		Negative: cardRecord.entries[len(cardRecord.entries)-1],
		Debt:     cardRecord.debt,
	}, nil
}

// Card returns a card by id.
func (m *MarketingStampCard) Card(cardID string) (Card, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	cardRecord, ok := m.cards[cardID]
	if !ok {
		return Card{}, false
	}
	return cardRecord.card, true
}

// Entries returns all stamp entries of a card in registration order.
func (m *MarketingStampCard) Entries(cardID string) []StampEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	cardRecord, ok := m.cards[cardID]
	if !ok {
		return nil
	}
	entries := make([]StampEntry, len(cardRecord.entries))
	copy(entries, cardRecord.entries)
	return entries
}

// Rewards returns all reward qualifications of a card.
func (m *MarketingStampCard) Rewards(cardID string) []Reward {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	cardRecord, ok := m.cards[cardID]
	if !ok {
		return nil
	}
	rewards := make([]Reward, len(cardRecord.rewards))
	copy(rewards, cardRecord.rewards)
	return rewards
}

// Debt returns the accrued debt of a card after reverts of claimed rewards.
func (m *MarketingStampCard) Debt(cardID string) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	cardRecord, ok := m.cards[cardID]
	if !ok {
		return 0
	}
	return cardRecord.debt
}

// ExtendPeriod extends an activity end date without rewriting sealed days.
func (m *MarketingStampCard) ExtendPeriod(activityID string, newEnd time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	activity, ok := m.activities[activityID]
	if !ok {
		return ErrActivityNotFound
	}
	activity.config.PeriodEnd = newEnd
	return nil
}

// CloseCard ends a card whose reward has already been claimed.
func (m *MarketingStampCard) CloseCard(cardID string) (Card, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	cardRecord, ok := m.cards[cardID]
	if !ok {
		return Card{}, ErrCardNotFound
	}
	if cardRecord.card.State == CardEnded {
		return Card{}, ErrCardClosed
	}
	if cardRecord.card.State != CardRewardClaimed {
		return Card{}, ErrRewardNotClaimable
	}

	cardRecord.card.State = CardEnded
	return cardRecord.card, nil
}
