package task

import (
	"errors"
	"sort"
	"testing"
	"time"

	impl "gsb/batch55-go-app-warehouse-01"
)

var countNow = time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)

func newCountModule() *impl.WarehouseCycleCountAdjudicator {
	a := impl.NewWarehouseCycleCountAdjudicator(impl.CycleCountConfig{MaxOpenTasks: 6})
	a.SetNow(countNow)
	return a
}

func seedStock(t *testing.T, a *impl.WarehouseCycleCountAdjudicator, locationID, batchID string, qty int64) {
	t.Helper()
	if err := a.SeedStock(locationID, batchID, qty); err != nil {
		t.Fatalf("SeedStock(%q, %q, %d) failed: %v", locationID, batchID, qty, err)
	}
}

func createCountTask(t *testing.T, a *impl.WarehouseCycleCountAdjudicator, locationID, batchID string) impl.CycleCountTask {
	t.Helper()
	task, err := a.CreateCountTask(impl.CountTaskSpec{LocationID: locationID, BatchID: batchID})
	if err != nil {
		t.Fatalf("CreateCountTask(%q, %q) failed: %v", locationID, batchID, err)
	}
	return task
}

func startCountTask(t *testing.T, a *impl.WarehouseCycleCountAdjudicator, taskID string) impl.CycleCountTask {
	t.Helper()
	task, err := a.StartCount(taskID)
	if err != nil {
		t.Fatalf("StartCount(%q) failed: %v", taskID, err)
	}
	return task
}

func registerFirstCount(t *testing.T, a *impl.WarehouseCycleCountAdjudicator, taskID string, qty int64) impl.CountRecord {
	t.Helper()
	record, err := a.RegisterCount(taskID, "counter-1", impl.SourceManual, qty)
	if err != nil {
		t.Fatalf("RegisterCount(%q, %d) failed: %v", taskID, qty, err)
	}
	return record
}

func endCountTask(t *testing.T, a *impl.WarehouseCycleCountAdjudicator, taskID string) impl.VarianceItem {
	t.Helper()
	item, err := a.EndCount(taskID)
	if err != nil {
		t.Fatalf("EndCount(%q) failed: %v", taskID, err)
	}
	return item
}

func startBlind(t *testing.T, a *impl.WarehouseCycleCountAdjudicator, taskID string) impl.BlindCountView {
	t.Helper()
	view, err := a.StartBlindCount(taskID)
	if err != nil {
		t.Fatalf("StartBlindCount(%q) failed: %v", taskID, err)
	}
	return view
}

func submitBlind(t *testing.T, a *impl.WarehouseCycleCountAdjudicator, taskID string, qty int64) impl.BlindResult {
	t.Helper()
	result, err := a.SubmitBlindCount(taskID, "blind-counter", qty)
	if err != nil {
		t.Fatalf("SubmitBlindCount(%q, %d) failed: %v", taskID, qty, err)
	}
	return result
}

func generateAdjustment(t *testing.T, a *impl.WarehouseCycleCountAdjudicator, taskID string) impl.AdjustmentEntry {
	t.Helper()
	entry, err := a.GenerateAdjustment(taskID)
	if err != nil {
		t.Fatalf("GenerateAdjustment(%q) failed: %v", taskID, err)
	}
	return entry
}

func requireBookQty(t *testing.T, a *impl.WarehouseCycleCountAdjudicator, locationID, batchID string, want int64) {
	t.Helper()
	qty, ok := a.BookQty(locationID, batchID)
	if !ok {
		t.Fatalf("BookQty(%q, %q) not found", locationID, batchID)
	}
	if qty != want {
		t.Fatalf("book qty of %q/%q = %d, want %d", locationID, batchID, qty, want)
	}
}

func ledgerRow(t *testing.T, rows []impl.VarianceLedgerRow, locationID string) impl.VarianceLedgerRow {
	t.Helper()
	for _, row := range rows {
		if row.LocationID == locationID {
			return row
		}
	}
	t.Fatalf("ledger has no row for %q: %+v", locationID, rows)
	return impl.VarianceLedgerRow{}
}

func TestCreateTaskValidationAndLocationExclusivity(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	seedStock(t, a, "loc-2", "batch-a", 50)

	if _, err := a.CreateCountTask(impl.CountTaskSpec{LocationID: " ", BatchID: "batch-a"}); !errors.Is(err, impl.ErrInvalidLocation) {
		t.Fatalf("blank location error = %v, want ErrInvalidLocation", err)
	}
	if _, err := a.CreateCountTask(impl.CountTaskSpec{LocationID: "loc-1", BatchID: " "}); !errors.Is(err, impl.ErrInvalidBatch) {
		t.Fatalf("blank batch error = %v, want ErrInvalidBatch", err)
	}
	task := createCountTask(t, a, "loc-1", "batch-a")
	if task.State != impl.TaskScheduled || task.BookQty != 100 || task.ID == "" {
		t.Fatalf("created task = %+v, want scheduled with book qty 100", task)
	}
	if _, err := a.CreateCountTask(impl.CountTaskSpec{LocationID: "loc-1", BatchID: "batch-a"}); !errors.Is(err, impl.ErrLocationBusy) {
		t.Fatalf("duplicate location task error = %v, want ErrLocationBusy", err)
	}
	if _, err := a.CreateCountTask(impl.CountTaskSpec{LocationID: "loc-1", BatchID: "batch-b"}); !errors.Is(err, impl.ErrLocationBusy) {
		t.Fatalf("second batch on busy location error = %v, want ErrLocationBusy", err)
	}

	limited := impl.NewWarehouseCycleCountAdjudicator(impl.CycleCountConfig{MaxOpenTasks: 1})
	limited.SetNow(countNow)
	seedStock(t, limited, "loc-1", "batch-a", 10)
	seedStock(t, limited, "loc-2", "batch-a", 10)
	createCountTask(t, limited, "loc-1", "batch-a")
	if _, err := limited.CreateCountTask(impl.CountTaskSpec{LocationID: "loc-2", BatchID: "batch-a"}); !errors.Is(err, impl.ErrTaskLimit) {
		t.Fatalf("task over limit error = %v, want ErrTaskLimit", err)
	}
}

func TestStartCountFreezesLocation(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")
	if freeze, ok := a.FreezeState("loc-1"); ok || freeze.Frozen {
		t.Fatalf("freeze before start = %+v, %v; want not frozen", freeze, ok)
	}

	started := startCountTask(t, a, task.ID)
	if started.State != impl.TaskCounting || !started.Frozen {
		t.Fatalf("started task = %+v, want counting and frozen", started)
	}
	freeze, ok := a.FreezeState("loc-1")
	if !ok || !freeze.Frozen || freeze.TaskID != task.ID || freeze.Reason == "" {
		t.Fatalf("freeze record = %+v, %v; want frozen by task", freeze, ok)
	}
	movement, err := a.RequestMovement("loc-1", "batch-a", impl.MovementOut, 5)
	if !errors.Is(err, impl.ErrLocationFrozen) {
		t.Fatalf("movement on frozen location error = %v, want ErrLocationFrozen", err)
	}
	if movement.Accepted || movement.Reason == "" {
		t.Fatalf("movement on frozen location = %+v, want rejected with reason", movement)
	}
	requireBookQty(t, a, "loc-1", "batch-a", 100)
}

func TestRegisterFirstCountOnce(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, task.ID)

	record := registerFirstCount(t, a, task.ID, 90)
	if record.TaskID != task.ID || record.CountedQty != 90 || record.Source != impl.SourceManual || record.Operator != "counter-1" {
		t.Fatalf("count record = %+v, want manual 90 by counter-1", record)
	}
	if _, err := a.RegisterCount(task.ID, "counter-2", impl.SourceScanner, 91); !errors.Is(err, impl.ErrCountExists) {
		t.Fatalf("second first count error = %v, want ErrCountExists", err)
	}
	if _, err := a.RegisterCount(task.ID, "counter-1", "telepathy", 90); !errors.Is(err, impl.ErrInvalidSource) {
		t.Fatalf("bad source error = %v, want ErrInvalidSource", err)
	}
	if _, err := a.RegisterCount(task.ID, " ", impl.SourceManual, 90); !errors.Is(err, impl.ErrInvalidOperator) {
		t.Fatalf("blank operator error = %v, want ErrInvalidOperator", err)
	}
	if _, err := a.RegisterCount(task.ID, "counter-1", impl.SourceManual, -1); !errors.Is(err, impl.ErrInvalidCount) {
		t.Fatalf("negative count error = %v, want ErrInvalidCount", err)
	}
}

func TestEndCountCreatesShortageVariance(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, task.ID)
	registerFirstCount(t, a, task.ID, 90)

	item := endCountTask(t, a, task.ID)
	if item.ID == "" || item.Version != 1 {
		t.Fatalf("variance item = %+v, want identified version 1", item)
	}
	if item.BookQty != 100 || item.FirstCountedQty != 90 || item.Variance != 10 {
		t.Fatalf("variance numbers = %+v, want book 100 counted 90 variance 10", item)
	}
	if item.Direction != impl.VarianceShortage || item.State != impl.VarianceFirstMismatch {
		t.Fatalf("variance direction/state = %q/%q, want shortage/first_mismatch", item.Direction, item.State)
	}
	rows := a.ExportLedger()
	if len(rows) != 1 || rows[0].TaskID != task.ID || rows[0].Variance != 10 {
		t.Fatalf("ledger after end = %+v, want one +10 row", rows)
	}
	if freeze, ok := a.FreezeState("loc-1"); !ok || !freeze.Frozen {
		t.Fatalf("freeze during variance review = %+v, %v; want frozen", freeze, ok)
	}
}

func TestBlindViewHidesFirstCount(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, task.ID)
	registerFirstCount(t, a, task.ID, 90)
	item := endCountTask(t, a, task.ID)

	view := startBlind(t, a, task.ID)
	if view.VarianceID != item.ID || view.Version != 1 {
		t.Fatalf("blind view = %+v, want variance %q version 1", view, item.ID)
	}
	if view.FirstCountedQty != 0 {
		t.Fatalf("blind view exposes first count = %d, want 0", view.FirstCountedQty)
	}
	if view.Variance != 0 {
		t.Fatalf("blind view exposes variance = %d, want 0", view.Variance)
	}
	if _, err := a.StartBlindCount(task.ID); !errors.Is(err, impl.ErrTaskState) {
		t.Fatalf("second blind start error = %v, want ErrTaskState", err)
	}
}

func TestBlindMatchAdjustsOppositeDirection(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, task.ID)
	registerFirstCount(t, a, task.ID, 90)
	endCountTask(t, a, task.ID)
	startBlind(t, a, task.ID)

	result := submitBlind(t, a, task.ID, 90)
	if !result.Agreed || result.State != impl.VarianceBlindMatched {
		t.Fatalf("blind result = %+v, want agreed and matched", result)
	}
	if result.AdjustmentDirection != impl.AdjustmentDecrease {
		t.Fatalf("blind adjustment direction = %q, want decrease", result.AdjustmentDirection)
	}
	entry := generateAdjustment(t, a, task.ID)
	if entry.Direction != impl.AdjustmentDecrease || entry.Quantity != -10 {
		t.Fatalf("adjustment entry = %+v, want decrease 10", entry)
	}
	if entry.BeforeQty != 100 || entry.AfterQty != 90 || entry.Version != 1 {
		t.Fatalf("adjustment numbers = %+v, want 100 -> 90 at version 1", entry)
	}
	requireBookQty(t, a, "loc-1", "batch-a", 90)
	if freeze, _ := a.FreezeState("loc-1"); freeze.Frozen {
		t.Fatalf("freeze after adjustment = %+v, want released", freeze)
	}
	rows := a.ExportLedger()
	if len(rows) != 1 || rows[0].State != impl.VarianceAdjusted || rows[0].AdjustmentID != entry.ID {
		t.Fatalf("ledger after adjustment = %+v, want adjusted row with entry", rows)
	}
}

func TestBlindMismatchEscalatesWithoutAdjustment(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, task.ID)
	registerFirstCount(t, a, task.ID, 90)
	endCountTask(t, a, task.ID)
	startBlind(t, a, task.ID)

	result := submitBlind(t, a, task.ID, 85)
	if result.Agreed {
		t.Fatalf("blind result = %+v, want disagreement", result)
	}
	if result.State != impl.VariancePendingAdjudication {
		t.Fatalf("blind result state = %q, want %q", result.State, impl.VariancePendingAdjudication)
	}
	if _, err := a.GenerateAdjustment(task.ID); !errors.Is(err, impl.ErrAdjustmentState) {
		t.Fatalf("adjustment on escalated task error = %v, want ErrAdjustmentState", err)
	}
	requireBookQty(t, a, "loc-1", "batch-a", 100)
	rows := a.ExportLedger()
	if len(rows) != 1 || rows[0].AdjustmentID != "" || rows[0].State != impl.VariancePendingAdjudication {
		t.Fatalf("ledger after escalation = %+v, want pending row without adjustment", rows)
	}
	if _, err := a.SubmitBlindCount(task.ID, "blind-counter", 90); !errors.Is(err, impl.ErrBlindDecided) {
		t.Fatalf("second blind submit error = %v, want ErrBlindDecided", err)
	}
}

func TestAdjustmentIsIdempotentPerVariance(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, task.ID)
	registerFirstCount(t, a, task.ID, 90)
	endCountTask(t, a, task.ID)
	startBlind(t, a, task.ID)
	submitBlind(t, a, task.ID, 90)

	first := generateAdjustment(t, a, task.ID)
	second := generateAdjustment(t, a, task.ID)
	if second.ID != first.ID {
		t.Fatalf("second adjustment id = %q, want first %q", second.ID, first.ID)
	}
	if second.Quantity != -10 || second.AfterQty != 90 {
		t.Fatalf("second adjustment = %+v, want the first result", second)
	}
	requireBookQty(t, a, "loc-1", "batch-a", 90)
	if rows := a.ExportLedger(); len(rows) != 1 {
		t.Fatalf("ledger rows = %d, want 1", len(rows))
	}
}

func TestCountTaskStateOrder(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")

	if _, err := a.RegisterCount(task.ID, "counter-1", impl.SourceManual, 90); !errors.Is(err, impl.ErrTaskState) {
		t.Fatalf("count before start error = %v, want ErrTaskState", err)
	}
	if _, err := a.EndCount(task.ID); !errors.Is(err, impl.ErrTaskState) {
		t.Fatalf("end before start error = %v, want ErrTaskState", err)
	}
	if _, err := a.StartBlindCount(task.ID); !errors.Is(err, impl.ErrTaskState) {
		t.Fatalf("blind before start error = %v, want ErrTaskState", err)
	}

	started := startCountTask(t, a, task.ID)
	if started.State != impl.TaskCounting {
		t.Fatalf("started task state = %q, want counting", started.State)
	}
	if _, err := a.StartCount(task.ID); !errors.Is(err, impl.ErrTaskState) {
		t.Fatalf("second start error = %v, want ErrTaskState", err)
	}
	registerFirstCount(t, a, task.ID, 90)
}

func TestMatchedCountClosesWithoutVariance(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, task.ID)
	registerFirstCount(t, a, task.ID, 100)

	item := endCountTask(t, a, task.ID)
	if item.Variance != 0 || item.State != impl.VarianceMatched {
		t.Fatalf("matched variance = %+v, want zero and matched", item)
	}
	if rows := a.ExportLedger(); len(rows) != 0 {
		t.Fatalf("ledger after matched count = %+v, want none", rows)
	}
	if freeze, _ := a.FreezeState("loc-1"); freeze.Frozen {
		t.Fatalf("freeze after matched count = %+v, want released", freeze)
	}
}

func TestSurplusVarianceDirection(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 90)
	task := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, task.ID)
	registerFirstCount(t, a, task.ID, 100)

	item := endCountTask(t, a, task.ID)
	if item.Variance != -10 {
		t.Fatalf("surplus variance = %d, want -10", item.Variance)
	}
	if item.Direction != impl.VarianceSurplus {
		t.Fatalf("surplus direction = %q, want %q", item.Direction, impl.VarianceSurplus)
	}
	if item.State != impl.VarianceFirstMismatch {
		t.Fatalf("surplus state = %q, want %q", item.State, impl.VarianceFirstMismatch)
	}
	requireBookQty(t, a, "loc-1", "batch-a", 90)
}

func TestNoSecondTaskWhileVarianceOpen(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, task.ID)
	registerFirstCount(t, a, task.ID, 90)
	endCountTask(t, a, task.ID)

	if _, err := a.CreateCountTask(impl.CountTaskSpec{LocationID: "loc-1", BatchID: "batch-a"}); !errors.Is(err, impl.ErrLocationBusy) {
		t.Fatalf("repeat task on open variance error = %v, want ErrLocationBusy", err)
	}
	if _, err := a.CreateCountTask(impl.CountTaskSpec{LocationID: "loc-1", BatchID: "batch-b"}); !errors.Is(err, impl.ErrLocationBusy) {
		t.Fatalf("other batch on frozen location error = %v, want ErrLocationBusy", err)
	}
}

func TestEndCountRequiresFirstCount(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, task.ID)
	if _, err := a.EndCount(task.ID); !errors.Is(err, impl.ErrCountMissing) {
		t.Fatalf("end without count error = %v, want ErrCountMissing", err)
	}
	if _, err := a.StartBlindCount(task.ID); !errors.Is(err, impl.ErrTaskState) {
		t.Fatalf("blind before variance error = %v, want ErrTaskState", err)
	}
}

func TestSnapshotRestoreKeepsLedgerAndStock(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	task := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, task.ID)
	registerFirstCount(t, a, task.ID, 90)
	endCountTask(t, a, task.ID)
	startBlind(t, a, task.ID)
	submitBlind(t, a, task.ID, 90)
	entry := generateAdjustment(t, a, task.ID)

	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCountModule()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	requireBookQty(t, restored, "loc-1", "batch-a", 90)
	rows := restored.ExportLedger()
	if len(rows) != 1 || rows[0].AdjustmentID != entry.ID || rows[0].State != impl.VarianceAdjusted {
		t.Fatalf("restored ledger = %+v, want adjusted row with %q", rows, entry.ID)
	}
	if freeze, _ := restored.FreezeState("loc-1"); freeze.Frozen {
		t.Fatalf("restored freeze = %+v, want released", freeze)
	}
	if err := restored.Restore([]byte("junk")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
	requireBookQty(t, restored, "loc-1", "batch-a", 90)
}

func TestExportLedgerSortedAndVersioned(t *testing.T) {
	a := newCountModule()
	seedStock(t, a, "loc-1", "batch-a", 100)
	seedStock(t, a, "loc-2", "batch-a", 50)

	first := createCountTask(t, a, "loc-1", "batch-a")
	startCountTask(t, a, first.ID)
	registerFirstCount(t, a, first.ID, 90)
	endCountTask(t, a, first.ID)
	startBlind(t, a, first.ID)
	submitBlind(t, a, first.ID, 90)
	entry := generateAdjustment(t, a, first.ID)

	second := createCountTask(t, a, "loc-2", "batch-a")
	startCountTask(t, a, second.ID)
	registerFirstCount(t, a, second.ID, 45)
	pending := endCountTask(t, a, second.ID)

	rows := a.ExportLedger()
	if len(rows) != 2 {
		t.Fatalf("ledger rows = %d, want 2", len(rows))
	}
	ids := []string{rows[0].VarianceID, rows[1].VarianceID}
	if !sort.StringsAreSorted(ids) {
		t.Fatalf("ledger order = %v, want sorted variance ids", ids)
	}
	adjusted := ledgerRow(t, rows, "loc-1")
	if adjusted.Version != 1 || adjusted.AdjustmentID != entry.ID || adjusted.Variance != 10 {
		t.Fatalf("adjusted ledger row = %+v, want version 1 entry %q variance 10", adjusted, entry.ID)
	}
	open := ledgerRow(t, rows, "loc-2")
	if open.VarianceID != pending.ID || open.Version != 1 || open.AdjustmentID != "" || open.Variance != 5 {
		t.Fatalf("open ledger row = %+v, want pending version 1 variance 5", open)
	}
}
