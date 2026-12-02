package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-project-04"
)

var ledgerNow = time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)

func newDayLedger() *impl.ProjectResourceDayLedger {
	l := impl.NewProjectResourceDayLedger(impl.LedgerConfig{MaxRequests: 100})
	l.SetNow(ledgerNow)
	return l
}

func registerLedgerResource(t *testing.T, l *impl.ProjectResourceDayLedger, resourceID string, offset, dailyCapacity int) {
	t.Helper()
	if _, err := l.RegisterResource(impl.ResourceSpec{
		ResourceID:           resourceID,
		UTCOffsetMinutes:     offset,
		DefaultDailyCapacity: dailyCapacity,
	}); err != nil {
		t.Fatalf("RegisterResource(%q) failed: %v", resourceID, err)
	}
}

func submitLedgerRequest(t *testing.T, l *impl.ProjectResourceDayLedger, requestID, resourceID string, start, end time.Time, units int) impl.Occupation {
	t.Helper()
	occupation, err := l.SubmitRequest(impl.OccupationRequest{
		RequestID:  requestID,
		ResourceID: resourceID,
		Start:      start,
		End:        end,
		DailyUnits: units,
	})
	if err != nil {
		t.Fatalf("SubmitRequest(%q) failed: %v", requestID, err)
	}
	return occupation
}

func confirmLedgerRequest(t *testing.T, l *impl.ProjectResourceDayLedger, requestID string) impl.Occupation {
	t.Helper()
	occupation, err := l.Confirm(requestID)
	if err != nil {
		t.Fatalf("Confirm(%q) failed: %v", requestID, err)
	}
	return occupation
}

func dayLoadOf(t *testing.T, l *impl.ProjectResourceDayLedger, resourceID, day string) impl.DayLoad {
	t.Helper()
	load, err := l.QueryDayLoad(resourceID, day)
	if err != nil {
		t.Fatalf("QueryDayLoad(%q, %q) failed: %v", resourceID, day, err)
	}
	return load
}

func TestRegisterResourceValidation(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 4)

	info, ok := l.QueryResource("equip-1")
	if !ok {
		t.Fatal("QueryResource(equip-1) not found")
	}
	if info.ResourceID != "equip-1" || info.UTCOffsetMinutes != 0 || info.DefaultDailyCapacity != 4 {
		t.Fatalf("resource info = %+v, want offset 0 and capacity 4", info)
	}
	if _, ok := l.QueryResource("equip-missing"); ok {
		t.Fatal("QueryResource(equip-missing) unexpectedly found")
	}

	if _, err := l.RegisterResource(impl.ResourceSpec{ResourceID: "equip-1", UTCOffsetMinutes: 0, DefaultDailyCapacity: 4}); !errors.Is(err, impl.ErrResourceExists) {
		t.Fatalf("duplicate resource error = %v, want ErrResourceExists", err)
	}
	if _, err := l.RegisterResource(impl.ResourceSpec{ResourceID: "  ", UTCOffsetMinutes: 0, DefaultDailyCapacity: 4}); !errors.Is(err, impl.ErrInvalidResource) {
		t.Fatalf("blank resource error = %v, want ErrInvalidResource", err)
	}
	if _, err := l.RegisterResource(impl.ResourceSpec{ResourceID: "equip-2", UTCOffsetMinutes: -900, DefaultDailyCapacity: 4}); !errors.Is(err, impl.ErrInvalidResource) {
		t.Fatalf("bad offset error = %v, want ErrInvalidResource", err)
	}
	if _, err := l.RegisterResource(impl.ResourceSpec{ResourceID: "equip-3", UTCOffsetMinutes: 0, DefaultDailyCapacity: -1}); !errors.Is(err, impl.ErrInvalidCapacity) {
		t.Fatalf("negative default capacity error = %v, want ErrInvalidCapacity", err)
	}
}

func TestSetDayCapacityAndQuery(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 4)

	capacity, err := l.SetDayCapacity("equip-1", "2026-05-04", 6)
	if err != nil {
		t.Fatalf("SetDayCapacity failed: %v", err)
	}
	if capacity.Capacity != 6 || capacity.Day != "2026-05-04" {
		t.Fatalf("day capacity = %+v, want 6 on 2026-05-04", capacity)
	}
	load := dayLoadOf(t, l, "equip-1", "2026-05-04")
	if load.Capacity != 6 || load.ConfirmedUnits != 0 || load.OverCapacity {
		t.Fatalf("day load = %+v, want capacity 6 and empty load", load)
	}

	if _, err := l.SetDayCapacity("equip-missing", "2026-05-04", 6); !errors.Is(err, impl.ErrResourceNotFound) {
		t.Fatalf("unknown resource capacity error = %v, want ErrResourceNotFound", err)
	}
	if _, err := l.SetDayCapacity("equip-1", "2026-13-01", 6); !errors.Is(err, impl.ErrInvalidDay) {
		t.Fatalf("bad day error = %v, want ErrInvalidDay", err)
	}
	if _, err := l.SetDayCapacity("equip-1", "2026-05-04", -1); !errors.Is(err, impl.ErrInvalidCapacity) {
		t.Fatalf("negative day capacity error = %v, want ErrInvalidCapacity", err)
	}
}

func TestSubmitRequestValidation(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 4)
	start := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)

	cases := []struct {
		name string
		req  impl.OccupationRequest
		want error
	}{
		{"blank id", impl.OccupationRequest{ResourceID: "equip-1", Start: start, End: start.Add(2 * time.Hour), DailyUnits: 1}, impl.ErrInvalidRequest},
		{"unknown resource", impl.OccupationRequest{RequestID: "req-1", ResourceID: "equip-missing", Start: start, End: start.Add(2 * time.Hour), DailyUnits: 1}, impl.ErrResourceNotFound},
		{"zero start", impl.OccupationRequest{RequestID: "req-1", ResourceID: "equip-1", DailyUnits: 1}, impl.ErrInvalidWindow},
		{"end before start", impl.OccupationRequest{RequestID: "req-1", ResourceID: "equip-1", Start: start, End: start.Add(-time.Hour), DailyUnits: 1}, impl.ErrInvalidWindow},
		{"zero units", impl.OccupationRequest{RequestID: "req-1", ResourceID: "equip-1", Start: start, End: start.Add(time.Hour), DailyUnits: 0}, impl.ErrInvalidUnits},
	}
	for _, tc := range cases {
		if _, err := l.SubmitRequest(tc.req); !errors.Is(err, tc.want) {
			t.Fatalf("%s error = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestSubmitSplitsThreeDays(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 4)
	start := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	end := time.Date(2026, 5, 6, 18, 0, 0, 0, time.UTC)

	occupation := submitLedgerRequest(t, l, "req-1", "equip-1", start, end, 2)
	if occupation.Status != impl.RequestPending {
		t.Fatalf("submitted status = %q, want pending", occupation.Status)
	}
	if !occupation.CreatedAt.Equal(ledgerNow) {
		t.Fatalf("created at = %v, want %v", occupation.CreatedAt, ledgerNow)
	}
	wantDays := []string{"2026-05-04", "2026-05-05", "2026-05-06"}
	if len(occupation.Shares) != 3 {
		t.Fatalf("share count = %d, want 3: %+v", len(occupation.Shares), occupation.Shares)
	}
	for i, day := range wantDays {
		if occupation.Shares[i].Day != day || occupation.Shares[i].Units != 2 {
			t.Fatalf("share %d = %+v, want %s with 2 units", i, occupation.Shares[i], day)
		}
	}
}

func TestSplitPartialDayCountsOnce(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 4)
	start := time.Date(2026, 5, 4, 23, 0, 0, 0, time.UTC)
	end := time.Date(2026, 5, 5, 1, 0, 0, 0, time.UTC)

	occupation := submitLedgerRequest(t, l, "req-1", "equip-1", start, end, 1)
	if len(occupation.Shares) != 2 {
		t.Fatalf("partial day share count = %d, want 2: %+v", len(occupation.Shares), occupation.Shares)
	}
	if occupation.Shares[0].Day != "2026-05-04" || occupation.Shares[1].Day != "2026-05-05" {
		t.Fatalf("partial day shares = %+v, want 05-04 and 05-05", occupation.Shares)
	}

	if _, err := l.SubmitRequest(impl.OccupationRequest{RequestID: "req-2", ResourceID: "equip-1", Start: start, End: start, DailyUnits: 1}); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("zero length window error = %v, want ErrInvalidWindow", err)
	}
}

func TestConfirmUpdatesEachDay(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 5)
	start := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	end := time.Date(2026, 5, 6, 18, 0, 0, 0, time.UTC)
	submitLedgerRequest(t, l, "req-1", "equip-1", start, end, 2)

	confirmed := confirmLedgerRequest(t, l, "req-1")
	if confirmed.Status != impl.RequestConfirmed {
		t.Fatalf("confirmed status = %q, want confirmed", confirmed.Status)
	}
	for _, day := range []string{"2026-05-04", "2026-05-05", "2026-05-06"} {
		load := dayLoadOf(t, l, "equip-1", day)
		if load.ConfirmedUnits != 2 || load.Capacity != 5 || load.OverCapacity {
			t.Fatalf("load on %s = %+v, want 2 of 5", day, load)
		}
	}
}

func TestConfirmRejectsWhenSingleDayFull(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 5)
	if _, err := l.SetDayCapacity("equip-1", "2026-05-05", 1); err != nil {
		t.Fatalf("SetDayCapacity failed: %v", err)
	}
	start := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	end := time.Date(2026, 5, 6, 18, 0, 0, 0, time.UTC)
	submitLedgerRequest(t, l, "req-1", "equip-1", start, end, 2)

	if _, err := l.Confirm("req-1"); !errors.Is(err, impl.ErrDayCapacityExceeded) {
		t.Fatalf("confirm over day capacity error = %v, want ErrDayCapacityExceeded", err)
	}
	for _, day := range []string{"2026-05-04", "2026-05-05", "2026-05-06"} {
		load := dayLoadOf(t, l, "equip-1", day)
		if load.ConfirmedUnits != 0 {
			t.Fatalf("load on %s after rejected confirm = %d, want 0", day, load.ConfirmedUnits)
		}
	}
	rejection, ok := l.RejectionReason("req-1")
	if !ok {
		t.Fatal("RejectionReason(req-1) not found")
	}
	if rejection.Day != "2026-05-05" || rejection.Needed != 2 || rejection.Available != 1 {
		t.Fatalf("rejection = %+v, want day 2026-05-05 needing 2 with 1 available", rejection)
	}
	if status, ok := l.RequestStatus("req-1"); !ok || status.Status != impl.RequestRejected {
		t.Fatalf("request after rejection = %+v, %v; want rejected", status, ok)
	}
}

func TestRejectedRequestCannotBeConfirmedOrReleased(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 1)
	start := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	submitLedgerRequest(t, l, "req-1", "equip-1", start, start.Add(2*time.Hour), 2)
	if _, err := l.Confirm("req-1"); !errors.Is(err, impl.ErrDayCapacityExceeded) {
		t.Fatalf("first confirm error = %v, want ErrDayCapacityExceeded", err)
	}
	if _, err := l.Confirm("req-1"); !errors.Is(err, impl.ErrRequestRejected) {
		t.Fatalf("second confirm error = %v, want ErrRequestRejected", err)
	}
	if _, err := l.Release("req-1"); !errors.Is(err, impl.ErrRequestNotConfirmed) {
		t.Fatalf("release rejected request error = %v, want ErrRequestNotConfirmed", err)
	}
}

func TestConcurrentConfirmSingleWinner(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 3)
	if _, err := l.SetDayCapacity("equip-1", "2026-05-05", 3); err != nil {
		t.Fatalf("SetDayCapacity failed: %v", err)
	}
	start := time.Date(2026, 5, 5, 9, 0, 0, 0, time.UTC)
	submitLedgerRequest(t, l, "req-a", "equip-1", start, start.Add(time.Hour), 2)
	submitLedgerRequest(t, l, "req-b", "equip-1", start, start.Add(time.Hour), 2)

	errs := make([]error, 2)
	startGate := make(chan struct{})
	var wg sync.WaitGroup
	for i, requestID := range []string{"req-a", "req-b"} {
		wg.Add(1)
		go func(index int, id string) {
			defer wg.Done()
			<-startGate
			_, errs[index] = l.Confirm(id)
		}(i, requestID)
	}
	close(startGate)
	wg.Wait()

	successes := 0
	for _, err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrDayCapacityExceeded) {
			t.Fatalf("concurrent confirm error = %v, want ErrDayCapacityExceeded", err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent confirm successes = %d, want exactly 1", successes)
	}
	load := dayLoadOf(t, l, "equip-1", "2026-05-05")
	if load.ConfirmedUnits != 2 {
		t.Fatalf("day load after concurrent confirm = %d, want 2", load.ConfirmedUnits)
	}
}

func TestReleaseRestoresEveryDay(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 5)
	start := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	end := time.Date(2026, 5, 6, 18, 0, 0, 0, time.UTC)
	submitLedgerRequest(t, l, "req-1", "equip-1", start, end, 2)
	confirmLedgerRequest(t, l, "req-1")

	result, err := l.Release("req-1")
	if err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if !result.Applied || result.ReleasedUnits != 6 || result.Status != impl.RequestReleased {
		t.Fatalf("release result = %+v, want applied 6 units released", result)
	}
	for _, day := range []string{"2026-05-04", "2026-05-05", "2026-05-06"} {
		load := dayLoadOf(t, l, "equip-1", day)
		if load.ConfirmedUnits != 0 {
			t.Fatalf("load on %s after release = %d, want 0", day, load.ConfirmedUnits)
		}
	}
}

func TestReleaseIsIdempotent(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 5)
	start := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	submitLedgerRequest(t, l, "req-1", "equip-1", start, start.Add(2*time.Hour), 2)
	confirmLedgerRequest(t, l, "req-1")
	if _, err := l.Release("req-1"); err != nil {
		t.Fatalf("first Release failed: %v", err)
	}

	second, err := l.Release("req-1")
	if err != nil {
		t.Fatalf("second Release failed: %v", err)
	}
	if second.Applied || second.ReleasedUnits != 0 {
		t.Fatalf("second release = %+v, want no additional release", second)
	}
	load := dayLoadOf(t, l, "equip-1", "2026-05-04")
	if load.ConfirmedUnits != 0 {
		t.Fatalf("day load after second release = %d, want 0", load.ConfirmedUnits)
	}
}

func TestCapacityLoweredBelowLoad(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 4)
	if _, err := l.SetDayCapacity("equip-1", "2026-05-04", 2); err != nil {
		t.Fatalf("SetDayCapacity failed: %v", err)
	}
	start := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	submitLedgerRequest(t, l, "req-1", "equip-1", start, start.Add(2*time.Hour), 2)
	confirmLedgerRequest(t, l, "req-1")

	if _, err := l.SetDayCapacity("equip-1", "2026-05-04", 1); err != nil {
		t.Fatalf("lower capacity failed: %v", err)
	}
	load := dayLoadOf(t, l, "equip-1", "2026-05-04")
	if load.ConfirmedUnits != 2 || load.Capacity != 1 || !load.OverCapacity {
		t.Fatalf("load after capacity lower = %+v, want 2 confirmed of 1 capacity and over", load)
	}

	submitLedgerRequest(t, l, "req-2", "equip-1", start, start.Add(time.Hour), 1)
	if _, err := l.Confirm("req-2"); !errors.Is(err, impl.ErrDayCapacityExceeded) {
		t.Fatalf("new confirm under lowered capacity error = %v, want ErrDayCapacityExceeded", err)
	}

	if _, err := l.Release("req-1"); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	load = dayLoadOf(t, l, "equip-1", "2026-05-04")
	if load.ConfirmedUnits != 0 || load.OverCapacity {
		t.Fatalf("load after release = %+v, want 0 without over capacity", load)
	}
}

func TestCalendarReturnsInclusiveDays(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 4)

	days, err := l.Calendar("equip-1", "2026-05-04", "2026-05-06")
	if err != nil {
		t.Fatalf("Calendar failed: %v", err)
	}
	if len(days) != 3 {
		t.Fatalf("calendar length = %d, want 3", len(days))
	}
	for i, wantDay := range []string{"2026-05-04", "2026-05-05", "2026-05-06"} {
		if days[i].Day != wantDay || days[i].Capacity != 4 || days[i].ConfirmedUnits != 0 {
			t.Fatalf("calendar day %d = %+v, want %s capacity 4 with no load", i, days[i], wantDay)
		}
	}
	if _, err := l.Calendar("equip-1", "2026-05-06", "2026-05-04"); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("reversed calendar error = %v, want ErrInvalidWindow", err)
	}
	if _, err := l.Calendar("equip-1", "2026-02-30", "2026-03-01"); !errors.Is(err, impl.ErrInvalidDay) {
		t.Fatalf("bad calendar day error = %v, want ErrInvalidDay", err)
	}
}

func TestRequestAndRejectionLookup(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 4)
	start := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	submitLedgerRequest(t, l, "req-1", "equip-1", start, start.Add(2*time.Hour), 1)
	confirmLedgerRequest(t, l, "req-1")

	status, ok := l.RequestStatus("req-1")
	if !ok || status.Status != impl.RequestConfirmed {
		t.Fatalf("RequestStatus(req-1) = %+v, %v; want confirmed", status, ok)
	}
	if _, ok := l.RequestStatus("req-missing"); ok {
		t.Fatal("RequestStatus(req-missing) unexpectedly found")
	}
	if _, ok := l.RejectionReason("req-1"); ok {
		t.Fatal("RejectionReason(req-1) unexpectedly found for confirmed request")
	}
	if _, ok := l.RejectionReason("req-missing"); ok {
		t.Fatal("RejectionReason(req-missing) unexpectedly found")
	}
}

func TestSnapshotRestoreKeepsLoadsAndCapacities(t *testing.T) {
	l := newDayLedger()
	registerLedgerResource(t, l, "equip-1", 0, 4)
	if _, err := l.SetDayCapacity("equip-1", "2026-05-04", 5); err != nil {
		t.Fatalf("SetDayCapacity failed: %v", err)
	}
	start := time.Date(2026, 5, 4, 9, 0, 0, 0, time.UTC)
	end := time.Date(2026, 5, 5, 18, 0, 0, 0, time.UTC)
	submitLedgerRequest(t, l, "req-1", "equip-1", start, end, 2)
	confirmLedgerRequest(t, l, "req-1")

	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDayLedger()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	first := dayLoadOf(t, restored, "equip-1", "2026-05-04")
	if first.ConfirmedUnits != 2 || first.Capacity != 5 {
		t.Fatalf("restored first day = %+v, want 2 of 5", first)
	}
	second := dayLoadOf(t, restored, "equip-1", "2026-05-05")
	if second.ConfirmedUnits != 2 || second.Capacity != 4 {
		t.Fatalf("restored second day = %+v, want 2 of 4", second)
	}

	submitLedgerRequest(t, restored, "req-2", "equip-1", start, start.Add(2*time.Hour), 1)
	confirmLedgerRequest(t, restored, "req-2")
	if load := dayLoadOf(t, restored, "equip-1", "2026-05-04"); load.ConfirmedUnits != 3 {
		t.Fatalf("restored load after new confirm = %d, want 3", load.ConfirmedUnits)
	}

	if err := restored.Restore([]byte(`{"resources":[{"resource_id":"equip-1"`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if load := dayLoadOf(t, restored, "equip-1", "2026-05-04"); load.ConfirmedUnits != 3 {
		t.Fatalf("load after malformed restore = %d, want 3", load.ConfirmedUnits)
	}
}
