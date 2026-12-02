package task

import (
	"bytes"
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-finance-07"
)

func financeFixture(t *testing.T) (*impl.FinancePeriodClose, time.Time, time.Time) {
	t.Helper()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return impl.NewFinancePeriodClose(), start, start.AddDate(0, 1, 0)
}

func mustOpenPeriod(t *testing.T, f *impl.FinancePeriodClose, id string, start, end time.Time) impl.Period {
	t.Helper()
	period, err := f.OpenPeriod(id, start, end)
	if err != nil {
		t.Fatalf("open period %s: %v", id, err)
	}
	return period
}

func mustAddItem(t *testing.T, f *impl.FinancePeriodClose, periodID, itemID, label string) impl.ChecklistItem {
	t.Helper()
	item, err := f.AddChecklistItem(periodID, itemID, label)
	if err != nil {
		t.Fatalf("add item %s: %v", itemID, err)
	}
	return item
}

func mustSatisfy(t *testing.T, f *impl.FinancePeriodClose, periodID, itemID string, at time.Time) impl.ChecklistItem {
	t.Helper()
	item, err := f.SatisfyItem(periodID, itemID, at)
	if err != nil {
		t.Fatalf("satisfy %s: %v", itemID, err)
	}
	return item
}

func mustClose(t *testing.T, f *impl.FinancePeriodClose, periodID string, at time.Time) impl.Period {
	t.Helper()
	period, err := f.ClosePeriod(periodID, at)
	if err != nil {
		t.Fatalf("close period %s: %v", periodID, err)
	}
	return period
}

func mustClosedPeriod(t *testing.T, f *impl.FinancePeriodClose, periodID string, start, end time.Time) impl.Period {
	t.Helper()
	mustOpenPeriod(t, f, periodID, start, end)
	mustAddItem(t, f, periodID, "BANK", "未核销收款")
	mustSatisfy(t, f, periodID, "BANK", start.Add(time.Hour))
	return mustClose(t, f, periodID, end.Add(time.Hour))
}

func TestOpenPeriodCreatesOpenPeriod(t *testing.T) {
	f, start, end := financeFixture(t)
	period, err := f.OpenPeriod("P-2026-01", start, end)
	if err != nil {
		t.Fatalf("open period: %v", err)
	}
	if period.ID != "P-2026-01" || period.State != impl.PeriodOpen {
		t.Fatalf("period = %+v", period)
	}
	if !period.Start.Equal(start) || !period.End.Equal(end) {
		t.Fatalf("period range = %v..%v", period.Start, period.End)
	}
}

func TestOpenPeriodRejectsInvalidRange(t *testing.T) {
	f, start, _ := financeFixture(t)
	if _, err := f.OpenPeriod("P-EQUAL", start, start); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("equal range err = %v, want ErrInvalidRange", err)
	}
	if _, err := f.OpenPeriod("P-REVERSED", start.Add(24*time.Hour), start); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("reversed range err = %v, want ErrInvalidRange", err)
	}
}

func TestOpenPeriodRejectsDuplicateID(t *testing.T) {
	f, start, end := financeFixture(t)
	mustOpenPeriod(t, f, "P-2026-01", start, end)
	_, err := f.OpenPeriod("P-2026-01", start.AddDate(0, 1, 0), end.AddDate(0, 1, 0))
	if !errors.Is(err, impl.ErrDuplicatePeriod) {
		t.Fatalf("err = %v, want ErrDuplicatePeriod", err)
	}
}

func TestAddChecklistItemDefaultsUnmet(t *testing.T) {
	f, start, end := financeFixture(t)
	mustOpenPeriod(t, f, "P-2026-01", start, end)
	item, err := f.AddChecklistItem("P-2026-01", "BANK", "未核销收款")
	if err != nil {
		t.Fatalf("add item: %v", err)
	}
	if item.ID != "BANK" || item.Label != "未核销收款" {
		t.Fatalf("item = %+v", item)
	}
	if item.State != impl.ItemUnmet {
		t.Fatalf("state = %q, want %q", item.State, impl.ItemUnmet)
	}
}

func TestAddChecklistItemRejectsDuplicate(t *testing.T) {
	f, start, end := financeFixture(t)
	mustOpenPeriod(t, f, "P-2026-01", start, end)
	mustAddItem(t, f, "P-2026-01", "BANK", "未核销收款")
	_, err := f.AddChecklistItem("P-2026-01", "BANK", "重复项")
	if !errors.Is(err, impl.ErrDuplicateItem) {
		t.Fatalf("err = %v, want ErrDuplicateItem", err)
	}
}

func TestSatisfyItemMarksMet(t *testing.T) {
	f, start, end := financeFixture(t)
	mustOpenPeriod(t, f, "P-2026-01", start, end)
	mustAddItem(t, f, "P-2026-01", "BANK", "未核销收款")
	at := start.Add(48 * time.Hour)
	item, err := f.SatisfyItem("P-2026-01", "BANK", at)
	if err != nil {
		t.Fatalf("satisfy: %v", err)
	}
	if item.State != impl.ItemMet {
		t.Fatalf("state = %q, want %q", item.State, impl.ItemMet)
	}
	if !item.UpdatedAt.Equal(at) {
		t.Fatalf("updated at = %v, want %v", item.UpdatedAt, at)
	}
}

func TestExemptItemRequiresReason(t *testing.T) {
	f, start, end := financeFixture(t)
	mustOpenPeriod(t, f, "P-2026-01", start, end)
	mustAddItem(t, f, "P-2026-01", "BANK", "未核销收款")
	if _, err := f.ExemptItem("P-2026-01", "BANK", "   ", start.Add(time.Hour)); !errors.Is(err, impl.ErrReasonRequired) {
		t.Fatalf("empty reason err = %v, want ErrReasonRequired", err)
	}
	item, err := f.ExemptItem("P-2026-01", "BANK", "经财务总监批准", start.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("exempt: %v", err)
	}
	if item.State != impl.ItemExempt || item.ExemptReason != "经财务总监批准" {
		t.Fatalf("item = %+v", item)
	}
}

func TestCloseBlockedByUnmetItem(t *testing.T) {
	f, start, end := financeFixture(t)
	mustOpenPeriod(t, f, "P-2026-01", start, end)
	mustAddItem(t, f, "P-2026-01", "BANK", "未核销收款")
	mustAddItem(t, f, "P-2026-01", "INVOICE", "未开票收入")
	mustSatisfy(t, f, "P-2026-01", "BANK", start.Add(time.Hour))
	check, err := f.BeginClose("P-2026-01")
	if err != nil {
		t.Fatalf("begin close: %v", err)
	}
	if check.Ready {
		t.Fatalf("check reported ready with an unmet item")
	}
	if len(check.Blockers) != 1 || check.Blockers[0] != "未开票收入" {
		t.Fatalf("blockers = %#v", check.Blockers)
	}
	if _, err := f.ClosePeriod("P-2026-01", start.Add(2*time.Hour)); !errors.Is(err, impl.ErrChecklistUnmet) {
		t.Fatalf("close err = %v, want ErrChecklistUnmet", err)
	}
	period, err := f.PeriodState("P-2026-01")
	if err != nil {
		t.Fatalf("period state: %v", err)
	}
	if period.State == impl.PeriodClosed {
		t.Fatalf("period closed despite unmet item")
	}
	blockers, err := f.Blockers("P-2026-01")
	if err != nil {
		t.Fatalf("blockers: %v", err)
	}
	if len(blockers) != 1 || blockers[0] != "未开票收入" {
		t.Fatalf("blockers = %#v", blockers)
	}
}

func TestCloseSucceedsWhenAllSatisfied(t *testing.T) {
	f, start, end := financeFixture(t)
	mustOpenPeriod(t, f, "P-2026-01", start, end)
	mustAddItem(t, f, "P-2026-01", "BANK", "未核销收款")
	mustAddItem(t, f, "P-2026-01", "INVOICE", "未开票收入")
	mustSatisfy(t, f, "P-2026-01", "BANK", start.Add(time.Hour))
	mustSatisfy(t, f, "P-2026-01", "INVOICE", start.Add(2*time.Hour))
	check, err := f.BeginClose("P-2026-01")
	if err != nil {
		t.Fatalf("begin close: %v", err)
	}
	if !check.Ready {
		t.Fatalf("check not ready: %+v", check)
	}
	closedAt := end.Add(time.Hour)
	period, err := f.ClosePeriod("P-2026-01", closedAt)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if period.State != impl.PeriodClosed {
		t.Fatalf("state = %q, want %q", period.State, impl.PeriodClosed)
	}
	if !period.ClosedAt.Equal(closedAt) {
		t.Fatalf("closed at = %v, want %v", period.ClosedAt, closedAt)
	}
	snapshot, err := f.ExportSnapshot("P-2026-01")
	if err != nil {
		t.Fatalf("export snapshot: %v", err)
	}
	if len(snapshot) == 0 {
		t.Fatal("snapshot is empty")
	}
	again, err := f.ExportSnapshot("P-2026-01")
	if err != nil {
		t.Fatalf("export snapshot again: %v", err)
	}
	if !bytes.Equal(snapshot, again) {
		t.Fatal("snapshot changed between exports")
	}
}

func TestCloseSucceedsWithExemption(t *testing.T) {
	f, start, end := financeFixture(t)
	mustOpenPeriod(t, f, "P-2026-01", start, end)
	mustAddItem(t, f, "P-2026-01", "BANK", "未核销收款")
	mustAddItem(t, f, "P-2026-01", "ISSUE", "未过账凭证")
	mustSatisfy(t, f, "P-2026-01", "BANK", start.Add(time.Hour))
	if _, err := f.ExemptItem("P-2026-01", "ISSUE", "本期无此类凭证", start.Add(2*time.Hour)); err != nil {
		t.Fatalf("exempt: %v", err)
	}
	check, err := f.BeginClose("P-2026-01")
	if err != nil {
		t.Fatalf("begin close: %v", err)
	}
	if !check.Ready {
		t.Fatalf("check not ready: %+v", check)
	}
	period, err := f.ClosePeriod("P-2026-01", end.Add(time.Hour))
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if period.State != impl.PeriodClosed {
		t.Fatalf("state = %q, want %q", period.State, impl.PeriodClosed)
	}
}

func TestSubmitPostingInOpenPeriod(t *testing.T) {
	f, start, end := financeFixture(t)
	mustOpenPeriod(t, f, "P-2026-01", start, end)
	date := start.Add(24 * time.Hour)
	posting, err := f.SubmitPosting("P-2026-01", "POST-1", 125000, date)
	if err != nil {
		t.Fatalf("submit posting: %v", err)
	}
	if posting.ID != "POST-1" || posting.AmountCents != 125000 {
		t.Fatalf("posting = %+v", posting)
	}
	if posting.State != impl.PostingPosted {
		t.Fatalf("state = %q, want %q", posting.State, impl.PostingPosted)
	}
}

func TestSubmitPostingAfterCloseRejected(t *testing.T) {
	f, start, end := financeFixture(t)
	mustClosedPeriod(t, f, "P-2026-01", start, end)
	_, err := f.SubmitPosting("P-2026-01", "POST-LATE", 9000, start.Add(24*time.Hour))
	if !errors.Is(err, impl.ErrPeriodClosed) {
		t.Fatalf("err = %v, want ErrPeriodClosed", err)
	}
}

func TestRequestReopenRequiresClosedPeriod(t *testing.T) {
	f, start, end := financeFixture(t)
	mustOpenPeriod(t, f, "P-2026-01", start, end)
	_, err := f.RequestReopen("P-2026-01", "补录调整凭证", start.Add(24*time.Hour))
	if !errors.Is(err, impl.ErrNotClosed) {
		t.Fatalf("err = %v, want ErrNotClosed", err)
	}
}

func TestSecondReopenRequestRejected(t *testing.T) {
	f, start, end := financeFixture(t)
	mustClosedPeriod(t, f, "P-2026-01", start, end)
	if _, err := f.RequestReopen("P-2026-01", "补录调整凭证", end.Add(2*time.Hour)); err != nil {
		t.Fatalf("first reopen request: %v", err)
	}
	_, err := f.RequestReopen("P-2026-01", "第二次申请", end.Add(3*time.Hour))
	if !errors.Is(err, impl.ErrReopenExists) {
		t.Fatalf("err = %v, want ErrReopenExists", err)
	}
}

func TestApproveReopenRestoresOpenState(t *testing.T) {
	f, start, end := financeFixture(t)
	mustClosedPeriod(t, f, "P-2026-01", start, end)
	request, err := f.RequestReopen("P-2026-01", "补录调整凭证", end.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("request reopen: %v", err)
	}
	period, err := f.ApproveReopen(request.ID, end.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("approve reopen: %v", err)
	}
	if period.State != impl.PeriodOpen {
		t.Fatalf("state = %q, want %q", period.State, impl.PeriodOpen)
	}
	if period.ReopenCount != 1 {
		t.Fatalf("reopen count = %d, want 1", period.ReopenCount)
	}
	count, err := f.ReopenCount("P-2026-01")
	if err != nil {
		t.Fatalf("reopen count: %v", err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
}
