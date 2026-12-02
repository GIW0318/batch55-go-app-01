package task

import (
	"errors"
	"strconv"
	"testing"
	"time"

	impl "gsb/batch55-go-app-content-07"
)

func contentFixture(t *testing.T) (*impl.ContentSeriesPlan, time.Time) {
	t.Helper()
	return impl.NewContentSeriesPlan(), time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
}

func mustSeries(t *testing.T, p *impl.ContentSeriesPlan, id string, slots int, base time.Time) impl.Series {
	t.Helper()
	series, err := p.CreateSeries(id, slots, base)
	if err != nil {
		t.Fatalf("create series %s: %v", id, err)
	}
	return series
}

func mustBind(t *testing.T, p *impl.ContentSeriesPlan, seriesID string, slot int, member string, at time.Time) impl.Slot {
	t.Helper()
	s, err := p.BindMember(seriesID, slot, member, at)
	if err != nil {
		t.Fatalf("bind %s slot %d: %v", seriesID, slot, err)
	}
	return s
}

func mustPublish(t *testing.T, p *impl.ContentSeriesPlan, seriesID string, slot int, at time.Time) impl.Slot {
	t.Helper()
	s, err := p.PublishSlot(seriesID, slot, at)
	if err != nil {
		t.Fatalf("publish %s slot %d: %v", seriesID, slot, err)
	}
	return s
}

func TestCreateSeriesBuildsFixedSlots(t *testing.T) {
	p, base := contentFixture(t)
	series, err := p.CreateSeries("S-1", 3, base)
	if err != nil {
		t.Fatalf("create series: %v", err)
	}
	if series.SlotCount != 3 || series.State != impl.SeriesPlanned {
		t.Fatalf("series = %+v", series)
	}
	catalog, err := p.Catalog("S-1")
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if len(catalog) != 3 {
		t.Fatalf("catalog length = %d, want 3", len(catalog))
	}
	for i, slot := range catalog {
		if slot.Number != i+1 {
			t.Fatalf("slot[%d].Number = %d, want %d", i, slot.Number, i+1)
		}
		if slot.State != impl.SlotPlanned {
			t.Fatalf("slot[%d].State = %q, want %q", i, slot.State, impl.SlotPlanned)
		}
	}
}

func TestCreateSeriesRejectsOutOfRangeSlotCount(t *testing.T) {
	p, base := contentFixture(t)
	if _, err := p.CreateSeries("S-ZERO", 0, base); !errors.Is(err, impl.ErrInvalidSlotCount) {
		t.Fatalf("zero slots err = %v, want ErrInvalidSlotCount", err)
	}
	q, _ := contentFixture(t)
	if _, err := q.CreateSeries("S-BIG", 501, base); !errors.Is(err, impl.ErrInvalidSlotCount) {
		t.Fatalf("501 slots err = %v, want ErrInvalidSlotCount", err)
	}
}

func TestCreateSeriesRejectsDuplicateID(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 2, base)
	_, err := p.CreateSeries("S-1", 4, base.Add(time.Minute))
	if !errors.Is(err, impl.ErrDuplicateSeries) {
		t.Fatalf("err = %v, want ErrDuplicateSeries", err)
	}
}

func TestBindMemberFillsPlannedSlot(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 3, base)
	slot, err := p.BindMember("S-1", 2, "MEMBER-2", base.Add(time.Hour))
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	if slot.Number != 2 || slot.MemberID != "MEMBER-2" {
		t.Fatalf("slot = %+v", slot)
	}
	if slot.State != impl.SlotFilled {
		t.Fatalf("state = %q, want %q", slot.State, impl.SlotFilled)
	}
	catalog, err := p.Catalog("S-1")
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if catalog[1].MemberID != "MEMBER-2" || catalog[1].State != impl.SlotFilled {
		t.Fatalf("catalog slot = %+v", catalog[1])
	}
}

func TestBindRejectsOccupiedSlot(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 2, base)
	mustBind(t, p, "S-1", 1, "MEMBER-1", base.Add(time.Hour))
	_, err := p.BindMember("S-1", 1, "MEMBER-9", base.Add(2*time.Hour))
	if !errors.Is(err, impl.ErrSlotOccupied) {
		t.Fatalf("err = %v, want ErrSlotOccupied", err)
	}
}

func TestPublishRequiresFilledSlot(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 2, base)
	_, err := p.PublishSlot("S-1", 1, base.Add(time.Hour))
	if !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("err = %v, want ErrInvalidState", err)
	}
}

func TestPublishMarksSlotAndSeriesSerializing(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 2, base)
	mustBind(t, p, "S-1", 1, "MEMBER-1", base.Add(time.Hour))
	slot, err := p.PublishSlot("S-1", 1, base.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if slot.State != impl.SlotPublished {
		t.Fatalf("slot state = %q, want %q", slot.State, impl.SlotPublished)
	}
	series, err := p.SeriesState("S-1")
	if err != nil {
		t.Fatalf("series state: %v", err)
	}
	if series.State != impl.SeriesSerializing {
		t.Fatalf("series state = %q, want %q", series.State, impl.SeriesSerializing)
	}
}

func TestSeriesNotCompletedUntilAllSlotsPublished(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 3, base)
	for slot := 1; slot <= 2; slot++ {
		mustBind(t, p, "S-1", slot, "MEMBER-"+strconv.Itoa(slot), base.Add(time.Hour))
		mustPublish(t, p, "S-1", slot, base.Add(2*time.Hour))
	}
	series, err := p.SeriesState("S-1")
	if err != nil {
		t.Fatalf("series state: %v", err)
	}
	if series.State == impl.SeriesCompleted {
		t.Fatalf("series completed with one slot still planned")
	}
	if _, err := p.CompleteSeries("S-1"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("complete err = %v, want ErrInvalidState", err)
	}
}

func TestSeriesCompletesWhenAllSlotsPublished(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 3, base)
	for slot := 1; slot <= 3; slot++ {
		mustBind(t, p, "S-1", slot, "MEMBER-"+strconv.Itoa(slot), base.Add(time.Hour))
		mustPublish(t, p, "S-1", slot, base.Add(2*time.Hour))
	}
	series, err := p.SeriesState("S-1")
	if err != nil {
		t.Fatalf("series state: %v", err)
	}
	if series.State != impl.SeriesCompleted {
		t.Fatalf("state = %q, want %q", series.State, impl.SeriesCompleted)
	}
}

func TestWithdrawPublishedSlotReturnsSeriesToSerializing(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 3, base)
	for slot := 1; slot <= 2; slot++ {
		mustBind(t, p, "S-1", slot, "MEMBER-"+strconv.Itoa(slot), base.Add(time.Hour))
		mustPublish(t, p, "S-1", slot, base.Add(2*time.Hour))
	}
	slot, err := p.WithdrawSlot("S-1", 2, base.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	if slot.State != impl.SlotWithdrawn {
		t.Fatalf("slot state = %q, want %q", slot.State, impl.SlotWithdrawn)
	}
	series, err := p.SeriesState("S-1")
	if err != nil {
		t.Fatalf("series state: %v", err)
	}
	if series.State != impl.SeriesSerializing {
		t.Fatalf("series state = %q, want %q", series.State, impl.SeriesSerializing)
	}
	catalog, err := p.Catalog("S-1")
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if catalog[1].State != impl.SlotWithdrawn || catalog[1].MemberID != "" {
		t.Fatalf("withdrawn slot = %+v", catalog[1])
	}
}

func TestWithdrawFromCompletedIncrementsReopenCount(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 2, base)
	for slot := 1; slot <= 2; slot++ {
		mustBind(t, p, "S-1", slot, "MEMBER-"+strconv.Itoa(slot), base.Add(time.Hour))
		mustPublish(t, p, "S-1", slot, base.Add(2*time.Hour))
	}
	series, err := p.SeriesState("S-1")
	if err != nil {
		t.Fatalf("series state: %v", err)
	}
	if series.State != impl.SeriesCompleted {
		t.Fatalf("fixture state = %q", series.State)
	}
	if _, err := p.WithdrawSlot("S-1", 1, base.Add(3*time.Hour)); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	series, err = p.SeriesState("S-1")
	if err != nil {
		t.Fatalf("series state after withdraw: %v", err)
	}
	if series.State != impl.SeriesSerializing {
		t.Fatalf("state = %q, want %q", series.State, impl.SeriesSerializing)
	}
	if series.ReopenCount != 1 {
		t.Fatalf("reopen count = %d, want 1", series.ReopenCount)
	}
}

func TestRefillOnlyAcceptsWithdrawnSlot(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 2, base)
	mustBind(t, p, "S-1", 1, "MEMBER-1", base.Add(time.Hour))
	mustPublish(t, p, "S-1", 1, base.Add(2*time.Hour))
	_, err := p.RefillSlot("S-1", 1, "MEMBER-9", base.Add(3*time.Hour))
	if !errors.Is(err, impl.ErrSlotNotWithdrawn) {
		t.Fatalf("err = %v, want ErrSlotNotWithdrawn", err)
	}
}

func TestRefillAndRepublishCompletesSeries(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 2, base)
	for slot := 1; slot <= 2; slot++ {
		mustBind(t, p, "S-1", slot, "MEMBER-"+strconv.Itoa(slot), base.Add(time.Hour))
		mustPublish(t, p, "S-1", slot, base.Add(2*time.Hour))
	}
	if _, err := p.WithdrawSlot("S-1", 1, base.Add(3*time.Hour)); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	refilled, err := p.RefillSlot("S-1", 1, "MEMBER-9", base.Add(4*time.Hour))
	if err != nil {
		t.Fatalf("refill: %v", err)
	}
	if refilled.State != impl.SlotFilled || refilled.MemberID != "MEMBER-9" {
		t.Fatalf("refilled slot = %+v", refilled)
	}
	if _, err := p.PublishSlot("S-1", 1, base.Add(5*time.Hour)); err != nil {
		t.Fatalf("republish: %v", err)
	}
	series, err := p.SeriesState("S-1")
	if err != nil {
		t.Fatalf("series state: %v", err)
	}
	if series.State != impl.SeriesCompleted {
		t.Fatalf("state = %q, want %q", series.State, impl.SeriesCompleted)
	}
	if series.ReopenCount != 1 {
		t.Fatalf("reopen count = %d, want 1", series.ReopenCount)
	}
}

func TestArchivedSeriesRejectsSlotChanges(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 2, base)
	for slot := 1; slot <= 2; slot++ {
		mustBind(t, p, "S-1", slot, "MEMBER-"+strconv.Itoa(slot), base.Add(time.Hour))
		mustPublish(t, p, "S-1", slot, base.Add(2*time.Hour))
	}
	archived, err := p.ArchiveSeries("S-1")
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if archived.State != impl.SeriesArchived {
		t.Fatalf("state = %q, want %q", archived.State, impl.SeriesArchived)
	}
	if _, err := p.BindMember("S-1", 1, "MEMBER-9", base.Add(3*time.Hour)); !errors.Is(err, impl.ErrSeriesArchived) {
		t.Fatalf("bind err = %v, want ErrSeriesArchived", err)
	}
	if _, err := p.PublishSlot("S-1", 1, base.Add(3*time.Hour)); !errors.Is(err, impl.ErrSeriesArchived) {
		t.Fatalf("publish err = %v, want ErrSeriesArchived", err)
	}
	catalog, err := p.Catalog("S-1")
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if len(catalog) != 2 {
		t.Fatalf("catalog length = %d, want 2", len(catalog))
	}
}

func TestCatalogSortedAndSnapshotRoundTrip(t *testing.T) {
	p, base := contentFixture(t)
	mustSeries(t, p, "S-1", 3, base)
	mustBind(t, p, "S-1", 1, "MEMBER-1", base.Add(time.Hour))
	mustPublish(t, p, "S-1", 1, base.Add(2*time.Hour))
	mustBind(t, p, "S-1", 3, "MEMBER-3", base.Add(time.Hour))
	catalog, err := p.Catalog("S-1")
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	for i, slot := range catalog {
		if slot.Number != i+1 {
			t.Fatalf("catalog order broken at %d: %+v", i, catalog)
		}
	}
	snapshot, err := p.ExportSnapshot()
	if err != nil {
		t.Fatalf("export snapshot: %v", err)
	}
	restored := impl.NewContentSeriesPlan()
	if err := restored.RestoreSnapshot(snapshot); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	restoredCatalog, err := restored.Catalog("S-1")
	if err != nil {
		t.Fatalf("restored catalog: %v", err)
	}
	if len(restoredCatalog) != len(catalog) {
		t.Fatalf("restored catalog length = %d, want %d", len(restoredCatalog), len(catalog))
	}
	for i := range catalog {
		if restoredCatalog[i].Number != catalog[i].Number ||
			restoredCatalog[i].MemberID != catalog[i].MemberID ||
			restoredCatalog[i].State != catalog[i].State {
			t.Fatalf("slot %d mismatch: got %+v want %+v", i, restoredCatalog[i], catalog[i])
		}
	}
}
