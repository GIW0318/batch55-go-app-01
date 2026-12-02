package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-marketing-08"
)

var waitlistBase = time.Date(2026, 5, 12, 10, 0, 0, 0, time.UTC)

func newWaitlist(t *testing.T) *impl.MarketingEventWaitlist {
	t.Helper()
	return impl.NewMarketingEventWaitlist(impl.WaitlistConfig{
		MaxEntriesPerEvent: 4,
		OfferTTL:           30 * time.Minute,
	})
}

func mustJoin(t *testing.T, w *impl.MarketingEventWaitlist, eventID, waiterID string) impl.WaitlistEntry {
	t.Helper()
	entry, err := w.Join(eventID, waiterID)
	if err != nil {
		t.Fatalf("Join(%q, %q) error: %v", eventID, waiterID, err)
	}
	return entry
}

func mustRelease(t *testing.T, w *impl.MarketingEventWaitlist, eventID string) impl.SeatRelease {
	t.Helper()
	release, err := w.ReleaseSeat(eventID)
	if err != nil {
		t.Fatalf("ReleaseSeat(%q) error: %v", eventID, err)
	}
	return release
}

func TestJoinAssignsSequentialPositions(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	first := mustJoin(t, w, "event-1", "waiter-a")
	second := mustJoin(t, w, "event-1", "waiter-b")
	third := mustJoin(t, w, "event-1", "waiter-c")

	if first.JoinSeq != 1 || second.JoinSeq != 2 || third.JoinSeq != 3 {
		t.Fatalf("join sequences = %d/%d/%d, want 1/2/3", first.JoinSeq, second.JoinSeq, third.JoinSeq)
	}
	queue := w.Waitlist("event-1")
	if len(queue) != 3 {
		t.Fatalf("queue length = %d, want 3", len(queue))
	}
	if queue[0].WaiterID != "waiter-a" || queue[1].WaiterID != "waiter-b" || queue[2].WaiterID != "waiter-c" {
		t.Fatalf("queue order = %+v, want join order", queue)
	}
	info, ok := w.Position("event-1", "waiter-b")
	if !ok || info.Position != 2 || info.State != impl.EntryStateQueued {
		t.Fatalf("position of waiter-b = %+v ok=%v, want position 2 queued", info, ok)
	}
}

func TestReleaseSeatOffersQueueHead(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	mustJoin(t, w, "event-1", "waiter-b")

	release := mustRelease(t, w, "event-1")
	if release.Offer == nil {
		t.Fatalf("first release produced no offer")
	}
	if release.Offer.WaiterID != "waiter-a" || release.Offer.JoinSeq != 1 {
		t.Fatalf("offer = %+v, want queue head waiter-a seq 1", release.Offer)
	}
	if release.Offer.State != impl.OfferStateIssued {
		t.Fatalf("offer state = %q, want %q", release.Offer.State, impl.OfferStateIssued)
	}
	if want := waitlistBase.Add(30 * time.Minute); !release.Offer.ExpiresAt.Equal(want) {
		t.Fatalf("offer deadline = %v, want %v", release.Offer.ExpiresAt, want)
	}
	if release.AvailableSeats != 0 {
		t.Fatalf("available seats = %d, want 0 after offering the only seat", release.AvailableSeats)
	}
	active, ok := w.ActiveOffer("event-1")
	if !ok || active.OfferID != release.Offer.OfferID {
		t.Fatalf("active offer = %+v ok=%v, want issued offer", active, ok)
	}
}

func TestSecondReleaseWaitsBehindActiveOffer(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	mustJoin(t, w, "event-1", "waiter-b")

	mustRelease(t, w, "event-1")
	second := mustRelease(t, w, "event-1")
	if second.Offer != nil {
		t.Fatalf("second release produced a second offer: %+v", second.Offer)
	}
	if second.AvailableSeats != 1 {
		t.Fatalf("pending released seats = %d, want 1", second.AvailableSeats)
	}
	offers := w.Offers("event-1")
	if len(offers) != 1 {
		t.Fatalf("offer count = %d, want 1 while the head still holds an offer", len(offers))
	}
	queue := w.Waitlist("event-1")
	if queue[0].State != impl.EntryStateOffered {
		t.Fatalf("head state = %q, want %q", queue[0].State, impl.EntryStateOffered)
	}
}

func TestRedeemOfferMarksEntryPurchased(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	release := mustRelease(t, w, "event-1")

	result, err := w.RedeemOffer("event-1", release.Offer.OfferID)
	if err != nil {
		t.Fatalf("RedeemOffer error: %v", err)
	}
	if result.Offer.State != impl.OfferStateRedeemed {
		t.Fatalf("offer state = %q, want %q", result.Offer.State, impl.OfferStateRedeemed)
	}
	if result.Entry.State != impl.EntryStatePurchased {
		t.Fatalf("entry state = %q, want %q", result.Entry.State, impl.EntryStatePurchased)
	}
	if _, ok := w.ActiveOffer("event-1"); ok {
		t.Fatalf("active offer still present after redemption")
	}
	if seats, ok := w.AvailableSeats("event-1"); !ok || seats != 0 {
		t.Fatalf("available seats after redemption = %d ok=%v, want 0", seats, ok)
	}
}

func TestRedeemAfterDeadlineRejected(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	release := mustRelease(t, w, "event-1")

	w.SetNow(waitlistBase.Add(31 * time.Minute))
	if _, err := w.RedeemOffer("event-1", release.Offer.OfferID); !errors.Is(err, impl.ErrOfferExpired) {
		t.Fatalf("late RedeemOffer error = %v, want %v", err, impl.ErrOfferExpired)
	}
	active, ok := w.ActiveOffer("event-1")
	if !ok || active.State != impl.OfferStateIssued {
		t.Fatalf("active offer after rejected redemption = %+v ok=%v, want still issued", active, ok)
	}
	if _, ok := w.Offer("event-1", release.Offer.OfferID); !ok {
		t.Fatalf("offer disappeared after rejected redemption")
	}
}

func TestExpireOfferShiftsToNextWaiter(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	mustJoin(t, w, "event-1", "waiter-b")
	release := mustRelease(t, w, "event-1")

	w.SetNow(release.Offer.ExpiresAt)
	resolution, err := w.ExpireOffer("event-1", release.Offer.OfferID)
	if err != nil {
		t.Fatalf("ExpireOffer error: %v", err)
	}
	if resolution.State != impl.OfferStateExpired {
		t.Fatalf("resolved offer state = %q, want %q", resolution.State, impl.OfferStateExpired)
	}
	if resolution.Next == nil || resolution.Next.WaiterID != "waiter-b" {
		t.Fatalf("next offer = %+v, want waiter-b", resolution.Next)
	}
	queue := w.Waitlist("event-1")
	if queue[0].State != impl.EntryStateExpired {
		t.Fatalf("expired head state = %q, want %q", queue[0].State, impl.EntryStateExpired)
	}
	active, ok := w.ActiveOffer("event-1")
	if !ok || active.WaiterID != "waiter-b" {
		t.Fatalf("active offer after expiry = %+v ok=%v, want waiter-b", active, ok)
	}
}

func TestExpireOffersProcessesEveryDueEvent(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	mustJoin(t, w, "event-2", "waiter-b")
	mustRelease(t, w, "event-1")
	mustRelease(t, w, "event-2")

	expired, err := w.ExpireOffers(waitlistBase.Add(31 * time.Minute))
	if err != nil {
		t.Fatalf("ExpireOffers error: %v", err)
	}
	if expired != 2 {
		t.Fatalf("expired offer count = %d, want 2", expired)
	}
	if _, ok := w.ActiveOffer("event-1"); ok {
		t.Fatalf("event-1 still has an active offer")
	}
	if _, ok := w.ActiveOffer("event-2"); ok {
		t.Fatalf("event-2 still has an active offer")
	}
}

func TestAbandonOfferShiftsToNextWaiter(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	mustJoin(t, w, "event-1", "waiter-b")
	release := mustRelease(t, w, "event-1")

	resolution, err := w.AbandonOffer("event-1", release.Offer.OfferID)
	if err != nil {
		t.Fatalf("AbandonOffer error: %v", err)
	}
	if resolution.State != impl.OfferStateAbandoned {
		t.Fatalf("resolved offer state = %q, want %q", resolution.State, impl.OfferStateAbandoned)
	}
	if resolution.Next == nil || resolution.Next.WaiterID != "waiter-b" {
		t.Fatalf("next offer = %+v, want waiter-b", resolution.Next)
	}
	queue := w.Waitlist("event-1")
	if queue[0].State != impl.EntryStateAbandoned {
		t.Fatalf("abandoned head state = %q, want %q", queue[0].State, impl.EntryStateAbandoned)
	}
}

func TestLateJoinerNeverTakesHeadPlace(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	mustJoin(t, w, "event-1", "waiter-b")
	release := mustRelease(t, w, "event-1")
	late := mustJoin(t, w, "event-1", "waiter-c")

	if late.JoinSeq != 3 {
		t.Fatalf("late joiner sequence = %d, want 3", late.JoinSeq)
	}
	active, ok := w.ActiveOffer("event-1")
	if !ok || active.WaiterID != "waiter-a" {
		t.Fatalf("active offer = %+v ok=%v, want the original head waiter-a", active, ok)
	}
	if release.Offer.WaiterID != "waiter-a" {
		t.Fatalf("first offer went to %q, want waiter-a", release.Offer.WaiterID)
	}
}

func TestWaitlistCapacityRejectsNewJoin(t *testing.T) {
	w := impl.NewMarketingEventWaitlist(impl.WaitlistConfig{
		MaxEntriesPerEvent: 2,
		OfferTTL:           30 * time.Minute,
	})
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	mustJoin(t, w, "event-1", "waiter-b")
	if _, err := w.Join("event-1", "waiter-c"); !errors.Is(err, impl.ErrWaitlistFull) {
		t.Fatalf("third Join error = %v, want %v", err, impl.ErrWaitlistFull)
	}
	if queue := w.Waitlist("event-1"); len(queue) != 2 {
		t.Fatalf("queue length after rejected join = %d, want 2", len(queue))
	}
}

func TestPositionAdvancesAfterPurchase(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	mustJoin(t, w, "event-1", "waiter-b")
	mustJoin(t, w, "event-1", "waiter-c")
	release := mustRelease(t, w, "event-1")
	if _, err := w.RedeemOffer("event-1", release.Offer.OfferID); err != nil {
		t.Fatalf("RedeemOffer error: %v", err)
	}
	info, ok := w.Position("event-1", "waiter-b")
	if !ok || info.Position != 1 {
		t.Fatalf("position of waiter-b = %+v ok=%v, want 1", info, ok)
	}
	if _, ok := w.Position("event-1", "missing"); ok {
		t.Fatalf("Position reported a missing waiter as queued")
	}
}

func TestOfferNextRequiresReleasedSeatAndNoActiveOffer(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	if _, err := w.OfferNext("event-1"); !errors.Is(err, impl.ErrNoSeatReleased) {
		t.Fatalf("OfferNext without release error = %v, want %v", err, impl.ErrNoSeatReleased)
	}
	mustRelease(t, w, "event-1")
	if _, err := w.OfferNext("event-1"); !errors.Is(err, impl.ErrOfferActive) {
		t.Fatalf("OfferNext with active offer error = %v, want %v", err, impl.ErrOfferActive)
	}
}

func TestSnapshotRestoreKeepsQueueAndOfferDeadline(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	mustJoin(t, w, "event-1", "waiter-b")
	release := mustRelease(t, w, "event-1")
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}

	restored := newWaitlist(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	active, ok := restored.ActiveOffer("event-1")
	if !ok || active.OfferID != release.Offer.OfferID || !active.ExpiresAt.Equal(release.Offer.ExpiresAt) {
		t.Fatalf("restored active offer = %+v ok=%v, want original offer and deadline", active, ok)
	}
	if queue := restored.Waitlist("event-1"); len(queue) != 2 {
		t.Fatalf("restored queue length = %d, want 2", len(queue))
	}
	restored.SetNow(waitlistBase.Add(31 * time.Minute))
	expired, err := restored.ExpireOffers(waitlistBase.Add(31 * time.Minute))
	if err != nil {
		t.Fatalf("ExpireOffers after restore error: %v", err)
	}
	if expired != 1 {
		t.Fatalf("restored expiry count = %d, want 1", expired)
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	mustJoin(t, w, "event-1", "waiter-a")
	if err := w.Restore([]byte("not-a-waitlist-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore corrupt error = %v, want %v", err, impl.ErrBadSnapshot)
	}
	if queue := w.Waitlist("event-1"); len(queue) != 1 {
		t.Fatalf("queue disappeared after rejected restore: %d", len(queue))
	}
}

func TestConcurrentReleaseProducesSingleOffer(t *testing.T) {
	w := newWaitlist(t)
	w.SetNow(waitlistBase)
	first := mustJoin(t, w, "event-1", "waiter-a")
	mustJoin(t, w, "event-1", "waiter-b")

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	offers := 0
	failures := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			release, err := w.ReleaseSeat("event-1")
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures++
				return
			}
			if release.Offer != nil {
				offers++
			}
		}(i)
	}
	wg.Wait()

	if failures != 0 {
		t.Fatalf("concurrent ReleaseSeat failures = %d, want 0", failures)
	}
	if offers != 1 {
		t.Fatalf("offers issued under concurrency = %d, want 1", offers)
	}
	active, ok := w.ActiveOffer("event-1")
	if !ok || active.WaiterID != first.WaiterID {
		t.Fatalf("active offer = %+v ok=%v, want %q", active, ok, first.WaiterID)
	}
	if seats, _ := w.AvailableSeats("event-1"); seats != workers-1 {
		t.Fatalf("pending seats = %d, want %d", seats, workers-1)
	}
	if got := len(w.Offers("event-1")); got != 1 {
		t.Fatalf("offer history length = %d, want 1", got)
	}
}
