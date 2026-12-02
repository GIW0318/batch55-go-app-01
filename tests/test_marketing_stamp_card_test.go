package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-marketing-04"
)

func openStampCardFixture(t *testing.T, dailyLimit, cardLimit int) (*impl.MarketingStampCard, impl.Card) {
	t.Helper()
	m := impl.NewMarketingStampCard()
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	err := m.DefineActivity(impl.ActivityConfig{
		ActivityID:  "spring",
		PeriodStart: start,
		PeriodEnd:   end,
		Timezone:    "Asia/Shanghai",
		DailyLimit:  dailyLimit,
		CardLimit:   cardLimit,
		RewardValue: 2000,
	})
	if err != nil {
		t.Fatalf("define activity: %v", err)
	}
	card, err := m.OpenCard("spring", "member-1")
	if err != nil {
		t.Fatalf("open card: %v", err)
	}
	return m, card
}

func TestDefineActivityValidatesConfiguration(t *testing.T) {
	m := impl.NewMarketingStampCard()
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	bad := impl.ActivityConfig{
		ActivityID:  "spring",
		PeriodStart: start,
		PeriodEnd:   end,
		Timezone:    "Mars/Olympus",
		DailyLimit:  2,
		CardLimit:   4,
		RewardValue: 100,
	}
	if err := m.DefineActivity(bad); !errors.Is(err, impl.ErrInvalidActivity) {
		t.Fatalf("unknown timezone: got %v, want ErrInvalidActivity", err)
	}
	bad.Timezone = "Asia/Shanghai"
	bad.DailyLimit = 0
	if err := m.DefineActivity(bad); !errors.Is(err, impl.ErrInvalidActivity) {
		t.Fatalf("zero daily limit: got %v, want ErrInvalidActivity", err)
	}
	bad.DailyLimit = 2
	if err := m.DefineActivity(bad); err != nil {
		t.Fatalf("valid activity rejected: %v", err)
	}
}

func TestOpenCardIsUniquePerMember(t *testing.T) {
	m, card := openStampCardFixture(t, 3, 5)
	if card.ID == "" {
		t.Fatalf("card id must not be empty")
	}
	if card.State != impl.CardCollecting {
		t.Fatalf("new card state = %q, want %q", card.State, impl.CardCollecting)
	}
	if card.StampCount != 0 {
		t.Fatalf("new card stamp count = %d, want 0", card.StampCount)
	}
	if _, err := m.OpenCard("spring", "member-1"); !errors.Is(err, impl.ErrCardExists) {
		t.Fatalf("second open: got %v, want ErrCardExists", err)
	}
	if _, ok := m.Card(card.ID); !ok {
		t.Fatalf("opened card must be queryable")
	}
}

func TestStampRegistersValidEntries(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 5)
	at := time.Date(2026, 3, 2, 2, 0, 0, 0, time.UTC)
	first, err := m.Stamp(card.ID, "voucher-1", 1500, at)
	if err != nil {
		t.Fatalf("first stamp: %v", err)
	}
	if first.State != impl.StampValid {
		t.Fatalf("first entry state = %q, want %q", first.State, impl.StampValid)
	}
	if first.Amount != 1500 {
		t.Fatalf("first entry amount = %d, want 1500", first.Amount)
	}
	if _, err := m.Stamp(card.ID, "voucher-2", 800, at.Add(time.Hour)); err != nil {
		t.Fatalf("second stamp: %v", err)
	}
	got, ok := m.Card(card.ID)
	if !ok {
		t.Fatalf("card must exist")
	}
	if got.StampCount != 2 {
		t.Fatalf("stamp count = %d, want 2", got.StampCount)
	}
	entries := m.Entries(card.ID)
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[0].VoucherID != "voucher-1" || entries[1].VoucherID != "voucher-2" {
		t.Fatalf("entries not in registration order: %+v", entries)
	}
}

func TestDuplicateVoucherRejected(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 5)
	at := time.Date(2026, 3, 2, 2, 0, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 1000, at); err != nil {
		t.Fatalf("first stamp: %v", err)
	}
	if _, err := m.Stamp(card.ID, "voucher-1", 1000, at.Add(time.Minute)); !errors.Is(err, impl.ErrDuplicateVoucher) {
		t.Fatalf("duplicate stamp: got %v, want ErrDuplicateVoucher", err)
	}
	got, _ := m.Card(card.ID)
	if got.StampCount != 1 {
		t.Fatalf("stamp count after duplicate = %d, want 1", got.StampCount)
	}
	if len(m.Entries(card.ID)) != 1 {
		t.Fatalf("entries after duplicate = %d, want 1", len(m.Entries(card.ID)))
	}
}

func TestDailyLimitUsesActivityTimezone(t *testing.T) {
	m := impl.NewMarketingStampCard()
	start := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	err := m.DefineActivity(impl.ActivityConfig{
		ActivityID:  "spring",
		PeriodStart: start,
		PeriodEnd:   end,
		Timezone:    "Asia/Shanghai",
		DailyLimit:  1,
		CardLimit:   5,
		RewardValue: 500,
	})
	if err != nil {
		t.Fatalf("define activity: %v", err)
	}
	card, err := m.OpenCard("spring", "member-1")
	if err != nil {
		t.Fatalf("open card: %v", err)
	}
	first := time.Date(2026, 3, 2, 0, 30, 0, 0, time.UTC)
	second := time.Date(2026, 3, 2, 15, 30, 0, 0, time.UTC)
	third := time.Date(2026, 3, 2, 16, 30, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 100, first); err != nil {
		t.Fatalf("first stamp: %v", err)
	}
	if _, err := m.Stamp(card.ID, "voucher-2", 100, second); !errors.Is(err, impl.ErrDailyLimitReached) {
		t.Fatalf("same local day: got %v, want ErrDailyLimitReached", err)
	}
	count, err := m.DailyCount(card.ID, second)
	if err != nil {
		t.Fatalf("daily count: %v", err)
	}
	if count != 1 {
		t.Fatalf("daily count same local day = %d, want 1", count)
	}
	if _, err := m.Stamp(card.ID, "voucher-3", 100, third); err != nil {
		t.Fatalf("next local day stamp: %v", err)
	}
	nextCount, err := m.DailyCount(card.ID, third)
	if err != nil {
		t.Fatalf("next day count: %v", err)
	}
	if nextCount != 1 {
		t.Fatalf("daily count next local day = %d, want 1", nextCount)
	}
}

func TestStampOutsidePeriodRejected(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 5)
	before := time.Date(2026, 2, 28, 23, 0, 0, 0, time.UTC)
	after := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 100, before); !errors.Is(err, impl.ErrOutsidePeriod) {
		t.Fatalf("before period: got %v, want ErrOutsidePeriod", err)
	}
	if _, err := m.Stamp(card.ID, "voucher-2", 100, after); !errors.Is(err, impl.ErrOutsidePeriod) {
		t.Fatalf("at period end: got %v, want ErrOutsidePeriod", err)
	}
	got, _ := m.Card(card.ID)
	if got.StampCount != 0 {
		t.Fatalf("stamp count = %d, want 0", got.StampCount)
	}
	if len(m.Entries(card.ID)) != 0 {
		t.Fatalf("entries = %d, want 0", len(m.Entries(card.ID)))
	}
}

func TestCardLimitRejectsStampBeyondLimit(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 2)
	at := time.Date(2026, 3, 2, 2, 0, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 100, at); err != nil {
		t.Fatalf("first stamp: %v", err)
	}
	if _, err := m.Stamp(card.ID, "voucher-2", 100, at.Add(time.Hour)); err != nil {
		t.Fatalf("second stamp: %v", err)
	}
	if _, err := m.Stamp(card.ID, "voucher-3", 100, at.Add(2*time.Hour)); !errors.Is(err, impl.ErrCardLimitReached) {
		t.Fatalf("third stamp: got %v, want ErrCardLimitReached", err)
	}
	got, _ := m.Card(card.ID)
	if got.StampCount != 2 {
		t.Fatalf("stamp count = %d, want 2", got.StampCount)
	}
}

func TestCompleteRequiresFullCard(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 2)
	at := time.Date(2026, 3, 2, 2, 0, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 100, at); err != nil {
		t.Fatalf("first stamp: %v", err)
	}
	if _, err := m.Complete(card.ID); !errors.Is(err, impl.ErrNotComplete) {
		t.Fatalf("complete one of two: got %v, want ErrNotComplete", err)
	}
	if _, err := m.Stamp(card.ID, "voucher-2", 100, at.Add(time.Hour)); err != nil {
		t.Fatalf("second stamp: %v", err)
	}
	completed, err := m.Complete(card.ID)
	if err != nil {
		t.Fatalf("complete full card: %v", err)
	}
	if completed.State != impl.CardCompleted {
		t.Fatalf("state after complete = %q, want %q", completed.State, impl.CardCompleted)
	}
}

func TestCompleteFreezesProgress(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 2)
	at := time.Date(2026, 3, 2, 2, 0, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 100, at); err != nil {
		t.Fatalf("first stamp: %v", err)
	}
	if _, err := m.Stamp(card.ID, "voucher-2", 100, at.Add(time.Hour)); err != nil {
		t.Fatalf("second stamp: %v", err)
	}
	if _, err := m.Complete(card.ID); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if _, err := m.Stamp(card.ID, "voucher-3", 100, at.Add(2*time.Hour)); !errors.Is(err, impl.ErrCardCompleted) {
		t.Fatalf("stamp after complete: got %v, want ErrCardCompleted", err)
	}
	got, _ := m.Card(card.ID)
	if got.StampCount != 2 {
		t.Fatalf("frozen stamp count = %d, want 2", got.StampCount)
	}
}

func TestCompleteIsIdempotent(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 1)
	at := time.Date(2026, 3, 2, 2, 0, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 100, at); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	first, err := m.Complete(card.ID)
	if err != nil {
		t.Fatalf("first complete: %v", err)
	}
	second, err := m.Complete(card.ID)
	if err != nil {
		t.Fatalf("second complete: %v", err)
	}
	if first.State != second.State || first.StampCount != second.StampCount {
		t.Fatalf("complete not idempotent: first=%+v second=%+v", first, second)
	}
}

func TestIssueRewardRequiresCompletedCard(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 1)
	at := time.Date(2026, 3, 2, 2, 0, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 100, at); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	if _, err := m.IssueReward(card.ID); !errors.Is(err, impl.ErrNotComplete) {
		t.Fatalf("issue before complete: got %v, want ErrNotComplete", err)
	}
	if _, err := m.Complete(card.ID); err != nil {
		t.Fatalf("complete: %v", err)
	}
	reward, err := m.IssueReward(card.ID)
	if err != nil {
		t.Fatalf("issue reward: %v", err)
	}
	if reward.State != impl.RewardClaimable {
		t.Fatalf("reward state = %q, want %q", reward.State, impl.RewardClaimable)
	}
	got, _ := m.Card(card.ID)
	if got.State != impl.CardRewardReady {
		t.Fatalf("card state = %q, want %q", got.State, impl.CardRewardReady)
	}
	if len(m.Rewards(card.ID)) != 1 {
		t.Fatalf("rewards = %d, want 1", len(m.Rewards(card.ID)))
	}
	if _, err := m.IssueReward(card.ID); !errors.Is(err, impl.ErrRewardAlreadyIssued) {
		t.Fatalf("second issue: got %v, want ErrRewardAlreadyIssued", err)
	}
}

func TestClaimRewardLifecycle(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 1)
	at := time.Date(2026, 3, 2, 2, 0, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 100, at); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	if _, err := m.Complete(card.ID); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if _, err := m.IssueReward(card.ID); err != nil {
		t.Fatalf("issue: %v", err)
	}
	claimed, err := m.ClaimReward(card.ID)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed.State != impl.RewardClaimed {
		t.Fatalf("reward state = %q, want %q", claimed.State, impl.RewardClaimed)
	}
	got, _ := m.Card(card.ID)
	if got.State != impl.CardRewardClaimed {
		t.Fatalf("card state = %q, want %q", got.State, impl.CardRewardClaimed)
	}
	if _, err := m.ClaimReward(card.ID); !errors.Is(err, impl.ErrRewardNotClaimable) {
		t.Fatalf("second claim: got %v, want ErrRewardNotClaimable", err)
	}
}

func TestRevertBeforeCompletionReducesProgress(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 3)
	at := time.Date(2026, 3, 2, 2, 0, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 1200, at); err != nil {
		t.Fatalf("first stamp: %v", err)
	}
	if _, err := m.Stamp(card.ID, "voucher-2", 900, at.Add(time.Hour)); err != nil {
		t.Fatalf("second stamp: %v", err)
	}
	result, err := m.Revert(card.ID, "voucher-1", at.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("revert: %v", err)
	}
	if result.Card.StampCount != 1 {
		t.Fatalf("stamp count after revert = %d, want 1", result.Card.StampCount)
	}
	if result.Entry.State != impl.StampReverted {
		t.Fatalf("entry state = %q, want %q", result.Entry.State, impl.StampReverted)
	}
	if !result.Negative.Negative || result.Negative.Amount != -1200 {
		t.Fatalf("negative record = %+v, want amount -1200 and Negative true", result.Negative)
	}
	if len(m.Entries(card.ID)) != 3 {
		t.Fatalf("entries = %d, want 3 including the negative record", len(m.Entries(card.ID)))
	}
	if m.Debt(card.ID) != 0 {
		t.Fatalf("debt = %d, want 0", m.Debt(card.ID))
	}
}

func TestRevertAfterClaimRecordsDebtWithoutClawback(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 1)
	at := time.Date(2026, 3, 2, 2, 0, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 1200, at); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	if _, err := m.Complete(card.ID); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if _, err := m.IssueReward(card.ID); err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := m.ClaimReward(card.ID); err != nil {
		t.Fatalf("claim: %v", err)
	}
	result, err := m.Revert(card.ID, "voucher-1", at.Add(48*time.Hour))
	if err != nil {
		t.Fatalf("revert after claim: %v", err)
	}
	if m.Debt(card.ID) != 2000 {
		t.Fatalf("debt = %d, want reward value 2000", m.Debt(card.ID))
	}
	if result.Card.State != impl.CardRewardClaimed {
		t.Fatalf("card state = %q, want %q", result.Card.State, impl.CardRewardClaimed)
	}
	if result.Card.StampCount != 1 {
		t.Fatalf("frozen stamp count = %d, want 1", result.Card.StampCount)
	}
	rewards := m.Rewards(card.ID)
	if len(rewards) != 1 || rewards[0].State != impl.RewardClaimed {
		t.Fatalf("reward must stay claimed: %+v", rewards)
	}
}

func TestRevertRejectsUnknownAndDuplicateVoucher(t *testing.T) {
	m, card := openStampCardFixture(t, 5, 3)
	at := time.Date(2026, 3, 2, 2, 0, 0, 0, time.UTC)
	if _, err := m.Stamp(card.ID, "voucher-1", 700, at); err != nil {
		t.Fatalf("stamp: %v", err)
	}
	if _, err := m.Revert(card.ID, "missing-voucher", at); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("unknown voucher: got %v, want ErrEntryNotFound", err)
	}
	if _, err := m.Revert(card.ID, "voucher-1", at); err != nil {
		t.Fatalf("first revert: %v", err)
	}
	if _, err := m.Revert(card.ID, "voucher-1", at); !errors.Is(err, impl.ErrEntryAlreadyReverted) {
		t.Fatalf("second revert: got %v, want ErrEntryAlreadyReverted", err)
	}
	negatives := 0
	for _, entry := range m.Entries(card.ID) {
		if entry.Negative {
			negatives++
		}
	}
	if negatives != 1 {
		t.Fatalf("negative records = %d, want 1", negatives)
	}
}
