package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-success-05"
)

var cotermBase = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

func newSuccess(maxSubscriptions int) *impl.SuccessCotermRenewal {
	return impl.NewSuccessCotermRenewal(impl.CotermConfig{
		MaxSubscriptions: maxSubscriptions,
		Currency:         "CNY",
	})
}

func day(n int) time.Time {
	return cotermBase.AddDate(0, 0, n)
}

func mustSubscription(t *testing.T, s *impl.SuccessCotermRenewal, subscriptionID, customer, product string, days int, dailyPrice int64) impl.Subscription {
	t.Helper()
	sub, err := s.RegisterSubscription(impl.Subscription{
		SubscriptionID:  subscriptionID,
		Customer:        customer,
		Product:         product,
		ExpiresAt:       day(days),
		DailyPriceCents: dailyPrice,
	})
	if err != nil {
		t.Fatalf("RegisterSubscription(%q) failed: %v", subscriptionID, err)
	}
	return sub
}

func mustDraft(t *testing.T, s *impl.SuccessCotermRenewal, orderID, customer string, commonEnd time.Time, subscriptionIDs ...string) impl.CotermOrder {
	t.Helper()
	order, err := s.Draft(orderID, customer, commonEnd, subscriptionIDs)
	if err != nil {
		t.Fatalf("Draft(%q, %v) failed: %v", orderID, subscriptionIDs, err)
	}
	return order
}

func mustQuote(t *testing.T, s *impl.SuccessCotermRenewal, orderID string) impl.ProrationQuote {
	t.Helper()
	quote, err := s.QuoteProration(orderID)
	if err != nil {
		t.Fatalf("QuoteProration(%q) failed: %v", orderID, err)
	}
	return quote
}

func mustConfirm(t *testing.T, s *impl.SuccessCotermRenewal, orderID string) impl.CotermOrder {
	t.Helper()
	order, err := s.Confirm(orderID)
	if err != nil {
		t.Fatalf("Confirm(%q) failed: %v", orderID, err)
	}
	return order
}

func mustActivate(t *testing.T, s *impl.SuccessCotermRenewal, orderID string) impl.CotermOrder {
	t.Helper()
	order, err := s.Activate(orderID)
	if err != nil {
		t.Fatalf("Activate(%q) failed: %v", orderID, err)
	}
	return order
}

func orderByID(t *testing.T, s *impl.SuccessCotermRenewal, orderID string) impl.CotermOrder {
	t.Helper()
	order, ok := s.Order(orderID)
	if !ok {
		t.Fatalf("order %q not found", orderID)
	}
	return order
}

func itemByID(t *testing.T, items []impl.BreakdownItem, subscriptionID string) impl.BreakdownItem {
	t.Helper()
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			return item
		}
	}
	t.Fatalf("breakdown item %q not found in %+v", subscriptionID, items)
	return impl.BreakdownItem{}
}

func TestRegisterSubscriptionValidation(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	if _, err := s.RegisterSubscription(impl.Subscription{SubscriptionID: "  ", Customer: "acme", Product: "seats", ExpiresAt: day(10), DailyPriceCents: 100}); !errors.Is(err, impl.ErrInvalidSubscription) {
		t.Fatalf("blank subscription error = %v, want ErrInvalidSubscription", err)
	}
	if _, err := s.RegisterSubscription(impl.Subscription{SubscriptionID: "SUB-1", Customer: "  ", Product: "seats", ExpiresAt: day(10), DailyPriceCents: 100}); !errors.Is(err, impl.ErrInvalidSubscription) {
		t.Fatalf("blank customer error = %v, want ErrInvalidSubscription", err)
	}
	if _, err := s.RegisterSubscription(impl.Subscription{SubscriptionID: "SUB-1", Customer: "acme", Product: "  ", ExpiresAt: day(10), DailyPriceCents: 100}); !errors.Is(err, impl.ErrInvalidSubscription) {
		t.Fatalf("blank product error = %v, want ErrInvalidSubscription", err)
	}
	if _, err := s.RegisterSubscription(impl.Subscription{SubscriptionID: "SUB-1", Customer: "acme", Product: "seats", ExpiresAt: day(10), DailyPriceCents: 0}); !errors.Is(err, impl.ErrInvalidSubscription) {
		t.Fatalf("zero price error = %v, want ErrInvalidSubscription", err)
	}
	sub := mustSubscription(t, s, "SUB-1", "acme", "seats", 10, 100)
	if sub.State != impl.SubscriptionStateIndependent {
		t.Fatalf("registered state = %q, want independent", sub.State)
	}
	if _, err := s.RegisterSubscription(impl.Subscription{SubscriptionID: "SUB-1", Customer: "acme", Product: "seats", ExpiresAt: day(10), DailyPriceCents: 100}); !errors.Is(err, impl.ErrSubscriptionExists) {
		t.Fatalf("duplicate subscription error = %v, want ErrSubscriptionExists", err)
	}
}

func TestDraftRejectsCommonEndBeforeLatestExpiry(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustSubscription(t, s, "SUB-B", "acme", "storage", 30, 200)

	if _, err := s.Draft("CO-1", "acme", day(20), []string{"SUB-A", "SUB-B"}); !errors.Is(err, impl.ErrCommonEndTooEarly) {
		t.Fatalf("early common end error = %v, want ErrCommonEndTooEarly", err)
	}
	order := mustDraft(t, s, "CO-1", "acme", day(40), "SUB-A", "SUB-B")
	if order.State != impl.OrderStateDraft {
		t.Fatalf("draft state = %q, want draft", order.State)
	}
	if len(order.SubscriptionIDs) != 2 {
		t.Fatalf("draft subscriptions = %v, want two", order.SubscriptionIDs)
	}
}

func TestDraftRequiresSameCustomerAndIndependent(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustSubscription(t, s, "SUB-B", "globex", "storage", 20, 200)

	if _, err := s.Draft("CO-1", "acme", day(40), []string{"SUB-A", "SUB-B"}); !errors.Is(err, impl.ErrCustomerMismatch) {
		t.Fatalf("customer mismatch error = %v, want ErrCustomerMismatch", err)
	}
	mustDraft(t, s, "CO-1", "acme", day(40), "SUB-A")
	if _, err := s.Draft("CO-2", "acme", day(40), []string{"SUB-A"}); !errors.Is(err, impl.ErrNotIndependent) {
		t.Fatalf("reused subscription error = %v, want ErrNotIndependent", err)
	}
	if _, err := s.Draft("CO-3", "acme", day(40), []string{"SUB-missing"}); !errors.Is(err, impl.ErrSubscriptionNotFound) {
		t.Fatalf("unknown subscription error = %v, want ErrSubscriptionNotFound", err)
	}
}

func TestDraftRejectsTooManySubscriptions(t *testing.T) {
	s := newSuccess(3)
	s.SetNow(cotermBase)
	ids := []string{"SUB-1", "SUB-2", "SUB-3", "SUB-4"}
	for _, id := range ids {
		mustSubscription(t, s, id, "acme", "seats", 30, 100)
	}
	if _, err := s.Draft("CO-1", "acme", day(60), ids); !errors.Is(err, impl.ErrTooManySubscriptions) {
		t.Fatalf("too many subscriptions error = %v, want ErrTooManySubscriptions", err)
	}
}

func TestAddSubscriptionOnlyDraft(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustSubscription(t, s, "SUB-B", "acme", "storage", 20, 200)
	mustSubscription(t, s, "SUB-C", "acme", "support", 15, 50)
	mustSubscription(t, s, "SUB-D", "acme", "analytics", 25, 70)
	mustDraft(t, s, "CO-1", "acme", day(40), "SUB-A")
	mustDraft(t, s, "CO-2", "acme", day(40), "SUB-D")

	addB, err := s.AddSubscription("CO-1", "SUB-B")
	if err != nil {
		t.Fatalf("AddSubscription(SUB-B) failed: %v", err)
	}
	if len(addB.SubscriptionIDs) != 2 {
		t.Fatalf("order subscriptions = %v, want two", addB.SubscriptionIDs)
	}
	mustConfirm(t, s, "CO-1")
	if _, err := s.AddSubscription("CO-1", "SUB-C"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("add after confirm error = %v, want ErrOrderState", err)
	}
	mustDraft(t, s, "CO-3", "acme", day(40), "SUB-C")
	if _, err := s.AddSubscription("CO-3", "SUB-D"); !errors.Is(err, impl.ErrNotIndependent) {
		t.Fatalf("add merged subscription error = %v, want ErrNotIndependent", err)
	}
	if _, err := s.AddSubscription("CO-3", "SUB-missing"); !errors.Is(err, impl.ErrSubscriptionNotFound) {
		t.Fatalf("add unknown subscription error = %v, want ErrSubscriptionNotFound", err)
	}
}

func TestAddSubscriptionUpdatesTotal(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustSubscription(t, s, "SUB-B", "acme", "storage", 5, 200)
	mustDraft(t, s, "CO-1", "acme", day(40), "SUB-A")
	if _, err := s.AddSubscription("CO-1", "SUB-B"); err != nil {
		t.Fatalf("AddSubscription failed: %v", err)
	}
	quote := mustQuote(t, s, "CO-1")
	if len(quote.Items) != 2 {
		t.Fatalf("quote items = %+v, want two", quote.Items)
	}
	if quote.TotalCents != 2000 {
		t.Fatalf("quote total = %d, want 2000", quote.TotalCents)
	}
}

func TestExcludeSubscriptionStaysIndependent(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustSubscription(t, s, "SUB-B", "acme", "storage", 5, 200)
	mustDraft(t, s, "CO-1", "acme", day(40), "SUB-A", "SUB-B")

	order, err := s.ExcludeSubscription("CO-1", "SUB-B")
	if err != nil {
		t.Fatalf("ExcludeSubscription failed: %v", err)
	}
	if len(order.ExcludedIDs) != 1 || order.ExcludedIDs[0] != "SUB-B" {
		t.Fatalf("excluded ids = %v, want [SUB-B]", order.ExcludedIDs)
	}
	sub, ok := s.Subscription("SUB-B")
	if !ok || sub.State != impl.SubscriptionStateIndependent {
		t.Fatalf("excluded subscription = %+v ok=%v, want independent", sub, ok)
	}
	quote := mustQuote(t, s, "CO-1")
	if len(quote.Items) != 1 || quote.Items[0].SubscriptionID != "SUB-A" || quote.TotalCents != 1000 {
		t.Fatalf("quote after exclusion = %+v, want only SUB-A at 1000", quote)
	}
	if _, err := s.ExcludeSubscription("CO-1", "SUB-A"); err != nil {
		t.Fatalf("ExcludeSubscription(SUB-A) failed: %v", err)
	}
	if _, err := s.QuoteProration("CO-1"); !errors.Is(err, impl.ErrNoSubscriptions) {
		t.Fatalf("quote with no subscriptions error = %v, want ErrNoSubscriptions", err)
	}
}

func TestQuoteProrationPerDayAndTotal(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustSubscription(t, s, "SUB-B", "acme", "storage", 5, 200)
	mustDraft(t, s, "CO-1", "acme", day(40), "SUB-B", "SUB-A")

	quote := mustQuote(t, s, "CO-1")
	if quote.Currency != "CNY" {
		t.Fatalf("quote currency = %q, want CNY", quote.Currency)
	}
	if quote.TotalCents != 2000 {
		t.Fatalf("quote total = %d, want 2000", quote.TotalCents)
	}
	itemA := itemByID(t, quote.Items, "SUB-A")
	if itemA.RemainingDays != 10 || itemA.DailyPriceCents != 100 || itemA.ProratedCents != 1000 {
		t.Fatalf("item A = %+v, want 10 days at 100 = 1000", itemA)
	}
	itemB := itemByID(t, quote.Items, "SUB-B")
	if itemB.RemainingDays != 5 || itemB.DailyPriceCents != 200 || itemB.ProratedCents != 1000 {
		t.Fatalf("item B = %+v, want 5 days at 200 = 1000", itemB)
	}
}

func TestConfirmFreezesQuote(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustSubscription(t, s, "SUB-B", "acme", "storage", 5, 200)
	mustSubscription(t, s, "SUB-C", "acme", "support", 20, 50)
	mustDraft(t, s, "CO-1", "acme", day(40), "SUB-A", "SUB-B")
	quote := mustQuote(t, s, "CO-1")

	order := mustConfirm(t, s, "CO-1")
	if order.State != impl.OrderStateConfirmed {
		t.Fatalf("confirmed state = %q, want confirmed", order.State)
	}
	if order.TotalCents != quote.TotalCents || order.TotalCents != 2000 {
		t.Fatalf("confirmed total = %d, want frozen %d", order.TotalCents, quote.TotalCents)
	}
	if _, err := s.AddSubscription("CO-1", "SUB-C"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("add after confirm error = %v, want ErrOrderState", err)
	}
	if _, err := s.ExcludeSubscription("CO-1", "SUB-B"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("exclude after confirm error = %v, want ErrOrderState", err)
	}
}

func TestWithdrawBeforeEffectiveRestoresIndependent(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustSubscription(t, s, "SUB-B", "acme", "storage", 5, 200)
	mustDraft(t, s, "CO-1", "acme", day(40), "SUB-A", "SUB-B")
	mustConfirm(t, s, "CO-1")

	order, err := s.Withdraw("CO-1")
	if err != nil {
		t.Fatalf("Withdraw failed: %v", err)
	}
	if order.State != impl.OrderStateWithdrawn {
		t.Fatalf("withdrawn state = %q, want withdrawn", order.State)
	}
	for _, id := range []string{"SUB-A", "SUB-B"} {
		sub, ok := s.Subscription(id)
		if !ok || sub.State != impl.SubscriptionStateIndependent {
			t.Fatalf("subscription %q = %+v ok=%v, want independent", id, sub, ok)
		}
	}
	if _, err := s.Withdraw("CO-1"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("second withdraw error = %v, want ErrOrderState", err)
	}
}

func TestWithdrawAfterEffectiveRejected(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustDraft(t, s, "CO-1", "acme", day(40), "SUB-A")
	mustConfirm(t, s, "CO-1")
	mustActivate(t, s, "CO-1")
	if _, err := s.Withdraw("CO-1"); !errors.Is(err, impl.ErrAlreadyEffective) {
		t.Fatalf("withdraw effective error = %v, want ErrAlreadyEffective", err)
	}
}

func TestActivateTerminatesSubscriptions(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustSubscription(t, s, "SUB-B", "acme", "storage", 5, 200)
	mustDraft(t, s, "CO-1", "acme", day(40), "SUB-A", "SUB-B")
	mustConfirm(t, s, "CO-1")
	order := mustActivate(t, s, "CO-1")
	if order.State != impl.OrderStateEffective {
		t.Fatalf("effective state = %q, want effective", order.State)
	}
	if !order.EffectiveAt.Equal(cotermBase) {
		t.Fatalf("effective at = %s, want %s", order.EffectiveAt, cotermBase)
	}
	for _, id := range []string{"SUB-A", "SUB-B"} {
		sub, ok := s.Subscription(id)
		if !ok || sub.State != impl.SubscriptionStateTerminated {
			t.Fatalf("subscription %q = %+v ok=%v, want terminated", id, sub, ok)
		}
	}
	if _, err := s.ExcludeSubscription("CO-1", "SUB-A"); !errors.Is(err, impl.ErrAlreadyEffective) {
		t.Fatalf("exclude after effective error = %v, want ErrAlreadyEffective", err)
	}
	if _, err := s.AddSubscription("CO-1", "SUB-B"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("add after effective error = %v, want ErrOrderState", err)
	}
	if _, err := s.Activate("CO-1"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("second activate error = %v, want ErrOrderState", err)
	}
}

func TestExplainBreakdownListsEveryItem(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustSubscription(t, s, "SUB-B", "acme", "storage", 5, 200)
	mustDraft(t, s, "CO-1", "acme", day(40), "SUB-A", "SUB-B")
	mustConfirm(t, s, "CO-1")

	items, err := s.ExplainBreakdown("CO-1")
	if err != nil {
		t.Fatalf("ExplainBreakdown failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("breakdown items = %+v, want two", items)
	}
	var total int64
	for _, item := range items {
		if item.RemainingDays <= 0 || item.ProratedCents != item.DailyPriceCents*int64(item.RemainingDays) {
			t.Fatalf("breakdown item = %+v, want per-day product", item)
		}
		total += item.ProratedCents
	}
	if total != orderByID(t, s, "CO-1").TotalCents {
		t.Fatalf("breakdown total = %d, want order total %d", total, orderByID(t, s, "CO-1").TotalCents)
	}
}

func TestSnapshotRestoreKeepsOrdersAndStates(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)
	mustSubscription(t, s, "SUB-B", "acme", "storage", 5, 200)
	mustSubscription(t, s, "SUB-C", "acme", "support", 20, 50)
	mustDraft(t, s, "CO-1", "acme", day(40), "SUB-A")
	mustConfirm(t, s, "CO-1")
	mustActivate(t, s, "CO-1")
	mustDraft(t, s, "CO-2", "acme", day(50), "SUB-B", "SUB-C")
	mustConfirm(t, s, "CO-2")

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSuccess(20)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	effective := orderByID(t, restored, "CO-1")
	if effective.State != impl.OrderStateEffective || effective.TotalCents != 1000 {
		t.Fatalf("restored CO-1 = %+v, want effective total 1000", effective)
	}
	confirmed := orderByID(t, restored, "CO-2")
	if confirmed.State != impl.OrderStateConfirmed || confirmed.TotalCents != 2000 {
		t.Fatalf("restored CO-2 = %+v, want confirmed total 2000", confirmed)
	}
	if _, err := restored.Withdraw("CO-1"); !errors.Is(err, impl.ErrAlreadyEffective) {
		t.Fatalf("withdraw restored effective order error = %v, want ErrAlreadyEffective", err)
	}
	if err := restored.Restore([]byte(`{"orders":[`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Order("CO-1"); !ok {
		t.Fatal("order lost after rejected restore")
	}
}

func TestConcurrentDraftOnlyOneOwnsSubscription(t *testing.T) {
	s := newSuccess(20)
	s.SetNow(cotermBase)
	mustSubscription(t, s, "SUB-A", "acme", "seats", 10, 100)

	const workers = 16
	start := make(chan struct{})
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := s.Draft("CO-"+string(rune('a'+i)), "acme", day(40), []string{"SUB-A"})
			errs[i] = err
		}(i)
	}
	close(start)
	wg.Wait()

	successes := 0
	for i, err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrNotIndependent) && !errors.Is(err, impl.ErrSubscriptionMerged) {
			t.Fatalf("worker %d error = %v, want independent/merged rejection", i, err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful drafts = %d, want exactly 1", successes)
	}
	sub, ok := s.Subscription("SUB-A")
	if !ok || sub.State != impl.SubscriptionStateMerged {
		t.Fatalf("subscription after concurrent draft = %+v ok=%v, want merged", sub, ok)
	}
}
