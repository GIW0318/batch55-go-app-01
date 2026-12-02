package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-app-marketing-03"
)

func mustCampaign(t *testing.T, dailyLimit, prizeCount, maxEntries int) *impl.MarketingRaffleCampaign {
	t.Helper()
	c, err := impl.NewCampaign("campaign-1", dailyLimit, prizeCount, maxEntries)
	if err != nil {
		t.Fatalf("NewCampaign returned error: %v", err)
	}
	return c
}

func mustEnter(t *testing.T, c *impl.MarketingRaffleCampaign, participant, day string, seq int) impl.RaffleEntry {
	t.Helper()
	entry, err := c.Enter(participant, day, seq)
	if err != nil {
		t.Fatalf("Enter(%q, %q, %d) returned error: %v", participant, day, seq, err)
	}
	return entry
}

func TestEnterRegistersWithDaySequence(t *testing.T) {
	c := mustCampaign(t, 3, 2, 10)
	first := mustEnter(t, c, "p1", "2026-12-01", 1)
	if first.Sequence != 1 || first.DaySequence != 1 {
		t.Fatalf("first entry sequence = %d/%d, want 1/1", first.Sequence, first.DaySequence)
	}
	if first.State != impl.EntryRegistered {
		t.Fatalf("first entry state = %q, want %q", first.State, impl.EntryRegistered)
	}
	second := mustEnter(t, c, "p1", "2026-12-01", 2)
	if second.Sequence != 2 {
		t.Fatalf("second entry sequence = %d, want 2", second.Sequence)
	}
	third := mustEnter(t, c, "p1", "2026-12-02", 1)
	if third.Sequence != 3 || third.DaySequence != 1 {
		t.Fatalf("third entry sequence = %d/%d, want 3/1", third.Sequence, third.DaySequence)
	}
}

func TestEnterRejectsDuplicateKey(t *testing.T) {
	c := mustCampaign(t, 3, 2, 10)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	_, err := c.Enter("p1", "2026-12-01", 1)
	if !errors.Is(err, impl.ErrDuplicateEntry) {
		t.Fatalf("duplicate Enter error = %v, want %v", err, impl.ErrDuplicateEntry)
	}
}

func TestEnterRejectsDailyLimit(t *testing.T) {
	c := mustCampaign(t, 2, 2, 10)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	mustEnter(t, c, "p1", "2026-12-01", 2)
	_, err := c.Enter("p1", "2026-12-01", 3)
	if !errors.Is(err, impl.ErrDailyLimitReached) {
		t.Fatalf("daily limit error = %v, want %v", err, impl.ErrDailyLimitReached)
	}
}

func TestEnterRejectsCampaignCapacity(t *testing.T) {
	c := mustCampaign(t, 2, 2, 2)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	mustEnter(t, c, "p2", "2026-12-01", 1)
	_, err := c.Enter("p3", "2026-12-01", 1)
	if !errors.Is(err, impl.ErrCampaignCapacityReached) {
		t.Fatalf("capacity error = %v, want %v", err, impl.ErrCampaignCapacityReached)
	}
}

func TestSealBlocksNewEntries(t *testing.T) {
	c := mustCampaign(t, 2, 2, 10)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	if err := c.SealEntries(); err != nil {
		t.Fatalf("SealEntries returned error: %v", err)
	}
	if got := c.CampaignState(); got != impl.CampaignSealed {
		t.Fatalf("state = %q, want %q", got, impl.CampaignSealed)
	}
	if _, err := c.Enter("p2", "2026-12-01", 1); !errors.Is(err, impl.ErrCampaignSealed) {
		t.Fatalf("Enter after seal error = %v, want %v", err, impl.ErrCampaignSealed)
	}
	if err := c.SealEntries(); !errors.Is(err, impl.ErrAlreadySealed) {
		t.Fatalf("second SealEntries error = %v, want %v", err, impl.ErrAlreadySealed)
	}
}

func TestDrawRequiresSealedCampaign(t *testing.T) {
	c := mustCampaign(t, 2, 2, 10)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	if _, err := c.Draw(); !errors.Is(err, impl.ErrNotSealed) {
		t.Fatalf("Draw before seal error = %v, want %v", err, impl.ErrNotSealed)
	}
}

func TestDrawUsesSealedSnapshotOnly(t *testing.T) {
	c := mustCampaign(t, 2, 2, 10)
	mustEnter(t, c, "p2", "2026-12-01", 1)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	if err := c.SealEntries(); err != nil {
		t.Fatalf("SealEntries returned error: %v", err)
	}
	result, err := c.Draw()
	if err != nil {
		t.Fatalf("Draw returned error: %v", err)
	}
	if result.SnapshotSize != 2 {
		t.Fatalf("snapshot size = %d, want 2", result.SnapshotSize)
	}
	if got := c.CampaignState(); got != impl.CampaignDrawn {
		t.Fatalf("state = %q, want %q", got, impl.CampaignDrawn)
	}
	if _, err := c.Enter("p3", "2026-12-01", 1); !errors.Is(err, impl.ErrCampaignSealed) {
		t.Fatalf("Enter after draw error = %v, want %v", err, impl.ErrCampaignSealed)
	}
	snapshot, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	if len(snapshot) != 2 {
		t.Fatalf("snapshot length = %d, want 2", len(snapshot))
	}
	for _, entry := range snapshot {
		if entry.State != impl.EntryValid {
			t.Fatalf("snapshot entry %q state = %q, want %q", entry.EntryID, entry.State, impl.EntryValid)
		}
	}
}

func TestDrawGivesOnePrizePerParticipant(t *testing.T) {
	c := mustCampaign(t, 2, 2, 10)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	mustEnter(t, c, "p1", "2026-12-01", 2)
	mustEnter(t, c, "p2", "2026-12-01", 1)
	if err := c.SealEntries(); err != nil {
		t.Fatalf("SealEntries returned error: %v", err)
	}
	result, err := c.Draw()
	if err != nil {
		t.Fatalf("Draw returned error: %v", err)
	}
	want := []string{"p1", "p2"}
	if !reflect.DeepEqual(result.Winners, want) {
		t.Fatalf("winners = %v, want %v", result.Winners, want)
	}
	entries, err := c.Result("p1")
	if err != nil {
		t.Fatalf("Result returned error: %v", err)
	}
	won := 0
	for _, entry := range entries {
		if entry.State == impl.EntryWon {
			won++
		}
	}
	if won != 1 {
		t.Fatalf("p1 won %d entries, want 1", won)
	}
}

func TestDrawOrderFollowsEntrySequence(t *testing.T) {
	c := mustCampaign(t, 2, 2, 10)
	mustEnter(t, c, "p2", "2026-12-01", 1)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	if err := c.SealEntries(); err != nil {
		t.Fatalf("SealEntries returned error: %v", err)
	}
	if _, err := c.Draw(); err != nil {
		t.Fatalf("Draw returned error: %v", err)
	}
	winners, err := c.Winners()
	if err != nil {
		t.Fatalf("Winners returned error: %v", err)
	}
	want := []string{"p2", "p1"}
	if !reflect.DeepEqual(winners, want) {
		t.Fatalf("winners = %v, want %v", winners, want)
	}
}

func TestReservePrizeRejectsNonWinner(t *testing.T) {
	c := mustCampaign(t, 2, 1, 10)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	mustEnter(t, c, "p2", "2026-12-01", 1)
	if err := c.SealEntries(); err != nil {
		t.Fatalf("SealEntries returned error: %v", err)
	}
	if _, err := c.Draw(); err != nil {
		t.Fatalf("Draw returned error: %v", err)
	}
	if _, err := c.ReservePrize("p2"); !errors.Is(err, impl.ErrNotWinner) {
		t.Fatalf("ReservePrize for loser error = %v, want %v", err, impl.ErrNotWinner)
	}
	reservation, err := c.ReservePrize("p1")
	if err != nil {
		t.Fatalf("ReservePrize returned error: %v", err)
	}
	if reservation.PrizeID == "" || reservation.Rank != 1 || reservation.State != impl.PrizeReserved {
		t.Fatalf("reservation = %+v, want a prize at rank 1 reserved", reservation)
	}
	ledger, err := c.PrizeLedger()
	if err != nil {
		t.Fatalf("PrizeLedger returned error: %v", err)
	}
	if len(ledger) != 1 || ledger[0].ParticipantID != "p1" || ledger[0].State != impl.PrizeReserved {
		t.Fatalf("ledger = %+v, want one reserved prize for p1", ledger)
	}
}

func TestClaimRequiresReservation(t *testing.T) {
	c := mustCampaign(t, 2, 1, 10)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	if err := c.SealEntries(); err != nil {
		t.Fatalf("SealEntries returned error: %v", err)
	}
	if _, err := c.Draw(); err != nil {
		t.Fatalf("Draw returned error: %v", err)
	}
	if err := c.Claim("p1"); !errors.Is(err, impl.ErrPrizeNotReserved) {
		t.Fatalf("Claim without reservation error = %v, want %v", err, impl.ErrPrizeNotReserved)
	}
	if _, err := c.ReservePrize("p1"); err != nil {
		t.Fatalf("ReservePrize returned error: %v", err)
	}
	if err := c.Claim("p1"); err != nil {
		t.Fatalf("Claim returned error: %v", err)
	}
	ledger, err := c.PrizeLedger()
	if err != nil {
		t.Fatalf("PrizeLedger returned error: %v", err)
	}
	if len(ledger) != 1 || ledger[0].State != impl.PrizeClaimed || ledger[0].ParticipantID != "p1" {
		t.Fatalf("ledger = %+v, want one claimed prize for p1", ledger)
	}
}

func TestClaimTwiceRejected(t *testing.T) {
	c := mustCampaign(t, 2, 1, 10)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	if err := c.SealEntries(); err != nil {
		t.Fatalf("SealEntries returned error: %v", err)
	}
	if _, err := c.Draw(); err != nil {
		t.Fatalf("Draw returned error: %v", err)
	}
	if _, err := c.ReservePrize("p1"); err != nil {
		t.Fatalf("ReservePrize returned error: %v", err)
	}
	if err := c.Claim("p1"); err != nil {
		t.Fatalf("first Claim returned error: %v", err)
	}
	if err := c.Claim("p1"); !errors.Is(err, impl.ErrPrizeAlreadyClaimed) {
		t.Fatalf("second Claim error = %v, want %v", err, impl.ErrPrizeAlreadyClaimed)
	}
}

func TestForfeitReassignsPrizeWithoutGrowingInventory(t *testing.T) {
	c := mustCampaign(t, 2, 1, 10)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	mustEnter(t, c, "p2", "2026-12-01", 1)
	mustEnter(t, c, "p3", "2026-12-01", 1)
	if err := c.SealEntries(); err != nil {
		t.Fatalf("SealEntries returned error: %v", err)
	}
	if _, err := c.Draw(); err != nil {
		t.Fatalf("Draw returned error: %v", err)
	}
	if _, err := c.ReservePrize("p1"); err != nil {
		t.Fatalf("ReservePrize returned error: %v", err)
	}
	if err := c.Forfeit("p1"); err != nil {
		t.Fatalf("Forfeit returned error: %v", err)
	}
	winners, err := c.Winners()
	if err != nil {
		t.Fatalf("Winners returned error: %v", err)
	}
	if !reflect.DeepEqual(winners, []string{"p2"}) {
		t.Fatalf("winners after forfeit = %v, want [p2]", winners)
	}
	ledger, err := c.PrizeLedger()
	if err != nil {
		t.Fatalf("PrizeLedger returned error: %v", err)
	}
	if len(ledger) != 1 || ledger[0].ParticipantID != "p2" || ledger[0].State != impl.PrizeReserved {
		t.Fatalf("ledger = %+v, want one reserved prize for p2", ledger)
	}
	entries, err := c.Result("p1")
	if err != nil {
		t.Fatalf("Result returned error: %v", err)
	}
	if len(entries) != 1 || entries[0].State != impl.EntryForfeited {
		t.Fatalf("p1 entries = %+v, want one forfeited entry", entries)
	}
	snapshot, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	if len(snapshot) != 3 {
		t.Fatalf("snapshot length = %d, want 3", len(snapshot))
	}
	for _, entry := range snapshot {
		if entry.State != impl.EntryValid {
			t.Fatalf("snapshot entry %q state changed to %q", entry.EntryID, entry.State)
		}
	}
}

func TestForfeitKeepsWinnerOffReplacementList(t *testing.T) {
	c := mustCampaign(t, 2, 1, 10)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	mustEnter(t, c, "p2", "2026-12-01", 1)
	mustEnter(t, c, "p3", "2026-12-01", 1)
	if err := c.SealEntries(); err != nil {
		t.Fatalf("SealEntries returned error: %v", err)
	}
	if _, err := c.Draw(); err != nil {
		t.Fatalf("Draw returned error: %v", err)
	}
	if _, err := c.ReservePrize("p1"); err != nil {
		t.Fatalf("ReservePrize returned error: %v", err)
	}
	if err := c.Forfeit("p1"); err != nil {
		t.Fatalf("Forfeit p1 returned error: %v", err)
	}
	if err := c.Forfeit("p2"); err != nil {
		t.Fatalf("Forfeit p2 returned error: %v", err)
	}
	winners, err := c.Winners()
	if err != nil {
		t.Fatalf("Winners returned error: %v", err)
	}
	if !reflect.DeepEqual(winners, []string{"p3"}) {
		t.Fatalf("winners = %v, want [p3]", winners)
	}
	if err := c.Forfeit("p1"); !errors.Is(err, impl.ErrEntryForfeited) {
		t.Fatalf("second Forfeit p1 error = %v, want %v", err, impl.ErrEntryForfeited)
	}
}

func TestExportRestoreKeepsDrawnState(t *testing.T) {
	c := mustCampaign(t, 2, 2, 10)
	mustEnter(t, c, "p1", "2026-12-01", 1)
	mustEnter(t, c, "p2", "2026-12-01", 1)
	if err := c.SealEntries(); err != nil {
		t.Fatalf("SealEntries returned error: %v", err)
	}
	if _, err := c.Draw(); err != nil {
		t.Fatalf("Draw returned error: %v", err)
	}
	data, err := c.Export()
	if err != nil {
		t.Fatalf("Export returned error: %v", err)
	}
	restored, err := impl.NewCampaign("campaign-1", 2, 2, 10)
	if err != nil {
		t.Fatalf("NewCampaign returned error: %v", err)
	}
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	if got := restored.CampaignState(); got != impl.CampaignDrawn {
		t.Fatalf("restored state = %q, want %q", got, impl.CampaignDrawn)
	}
	wantWinners, err := c.Winners()
	if err != nil {
		t.Fatalf("Winners returned error: %v", err)
	}
	gotWinners, err := restored.Winners()
	if err != nil {
		t.Fatalf("restored Winners returned error: %v", err)
	}
	if !reflect.DeepEqual(gotWinners, wantWinners) {
		t.Fatalf("restored winners = %v, want %v", gotWinners, wantWinners)
	}
	snapshot, err := restored.Snapshot()
	if err != nil {
		t.Fatalf("restored Snapshot returned error: %v", err)
	}
	if len(snapshot) != 2 {
		t.Fatalf("restored snapshot length = %d, want 2", len(snapshot))
	}
	if _, err := restored.Enter("p3", "2026-12-01", 1); !errors.Is(err, impl.ErrCampaignSealed) {
		t.Fatalf("Enter after restore error = %v, want %v", err, impl.ErrCampaignSealed)
	}
}
