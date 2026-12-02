package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-marketing-01"
)

func mustIssue(t *testing.T, m *impl.MarketingEventCheckin, passID, holder string) impl.CheckInPass {
	t.Helper()
	pass, err := m.IssuePass(passID, holder)
	if err != nil {
		t.Fatalf("IssuePass(%q) failed: %v", passID, err)
	}
	return pass
}

func mustScan(t *testing.T, m *impl.MarketingEventCheckin, stationID, passID string) impl.ScanResult {
	t.Helper()
	result, err := m.Scan(stationID, passID)
	if err != nil {
		t.Fatalf("Scan(%q,%q) failed: %v", stationID, passID, err)
	}
	return result
}

func mustBeginBatch(t *testing.T, m *impl.MarketingEventCheckin, stationID string, seq int) impl.StationBatch {
	t.Helper()
	batch, err := m.BeginBatch(stationID, seq)
	if err != nil {
		t.Fatalf("BeginBatch(%q,%d) failed: %v", stationID, seq, err)
	}
	return batch
}

func mustAppend(t *testing.T, m *impl.MarketingEventCheckin, stationID string, seq int, passIDs ...string) {
	t.Helper()
	for _, passID := range passIDs {
		if err := m.AppendRecord(stationID, seq, passID); err != nil {
			t.Fatalf("AppendRecord(%q,%d,%q) failed: %v", stationID, seq, passID, err)
		}
	}
}

func mustSync(t *testing.T, m *impl.MarketingEventCheckin, stationID string, seq int) impl.BatchSyncResult {
	t.Helper()
	result, err := m.SyncBatch(stationID, seq)
	if err != nil {
		t.Fatalf("SyncBatch(%q,%d) failed: %v", stationID, seq, err)
	}
	return result
}

func conflictFor(conflicts []impl.Conflict, kind, passID string) bool {
	for _, conflict := range conflicts {
		if conflict.Kind == kind && conflict.PassID == passID {
			return true
		}
	}
	return false
}

func TestIssuePassStartsIssued(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 10)
	pass := mustIssue(t, m, "pass-1", "alice")
	if pass.State != impl.PassStateIssued {
		t.Fatalf("pass state = %q, want %q", pass.State, impl.PassStateIssued)
	}
	if pass.EventID != "evt-1" {
		t.Fatalf("pass event = %q, want evt-1", pass.EventID)
	}
	if pass.Holder != "alice" {
		t.Fatalf("pass holder = %q, want alice", pass.Holder)
	}
	if _, err := m.IssuePass("pass-1", "bob"); !errors.Is(err, impl.ErrPassExists) {
		t.Fatalf("duplicate IssuePass error = %v, want ErrPassExists", err)
	}
	stored, ok := m.PassState("pass-1")
	if !ok || stored.ID != "pass-1" || stored.State != impl.PassStateIssued {
		t.Fatalf("PassState = %+v, %v", stored, ok)
	}
}

func TestIssuePassValidation(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 5)
	if _, err := m.IssuePass("", "alice"); !errors.Is(err, impl.ErrInvalidPass) {
		t.Fatalf("empty pass id error = %v, want ErrInvalidPass", err)
	}
	if _, err := m.IssuePass("pass-1", ""); !errors.Is(err, impl.ErrInvalidPass) {
		t.Fatalf("empty holder error = %v, want ErrInvalidPass", err)
	}
	m2 := impl.NewMarketingEventCheckin("", 5)
	if _, err := m2.IssuePass("pass-1", "alice"); !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("empty event error = %v, want ErrInvalidEvent", err)
	}
}

func TestScanAdmitsOnce(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 5)
	mustIssue(t, m, "pass-1", "alice")
	first := mustScan(t, m, "gate-a", "pass-1")
	if !first.Admitted || first.AlreadyRedeemed {
		t.Fatalf("first scan = %+v, want admitted without prior redemption", first)
	}
	if first.State != impl.PassStateAdmitted {
		t.Fatalf("first scan state = %q, want %q", first.State, impl.PassStateAdmitted)
	}
	snapshot := m.Capacity()
	if snapshot.Occupied != 1 || snapshot.Available != 4 || snapshot.State != impl.VenueStateOpen {
		t.Fatalf("capacity after first scan = %+v", snapshot)
	}
	second := mustScan(t, m, "gate-b", "pass-1")
	if second.Admitted || !second.AlreadyRedeemed {
		t.Fatalf("second scan = %+v, want already redeemed without admission", second)
	}
	if got := m.Capacity().Occupied; got != 1 {
		t.Fatalf("occupied after second scan = %d, want 1", got)
	}
}

func TestScanUnknownAndVoided(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 5)
	if _, err := m.Scan("gate-a", "missing"); !errors.Is(err, impl.ErrPassNotFound) {
		t.Fatalf("unknown pass scan error = %v, want ErrPassNotFound", err)
	}
	mustIssue(t, m, "pass-1", "alice")
	if err := m.VoidPass("pass-1"); err != nil {
		t.Fatalf("VoidPass failed: %v", err)
	}
	voided, ok := m.PassState("pass-1")
	if !ok || voided.State != impl.PassStateVoided {
		t.Fatalf("voided pass state = %+v, %v", voided, ok)
	}
	if _, err := m.Scan("gate-a", "pass-1"); !errors.Is(err, impl.ErrPassVoided) {
		t.Fatalf("voided pass scan error = %v, want ErrPassVoided", err)
	}
	if err := m.VoidPass("pass-1"); !errors.Is(err, impl.ErrPassVoided) {
		t.Fatalf("second VoidPass error = %v, want ErrPassVoided", err)
	}
}

func TestScanAtCapacityGoesPending(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 1)
	mustIssue(t, m, "pass-1", "alice")
	mustIssue(t, m, "pass-2", "bob")
	mustScan(t, m, "gate-a", "pass-1")
	result := mustScan(t, m, "gate-b", "pass-2")
	if result.Admitted || !result.Pending {
		t.Fatalf("overflow scan = %+v, want pending without admission", result)
	}
	if result.State != impl.PassStatePendingAdmission {
		t.Fatalf("overflow pass state = %q, want %q", result.State, impl.PassStatePendingAdmission)
	}
	snapshot := m.Capacity()
	if snapshot.Occupied != 1 || snapshot.State != impl.VenueStateOverflowPending {
		t.Fatalf("capacity after overflow = %+v", snapshot)
	}
	if !conflictFor(m.Conflicts(), impl.ConflictCapacity, "pass-2") {
		t.Fatalf("missing capacity conflict for pass-2: %+v", m.Conflicts())
	}
}

func TestAdmitPendingAfterExit(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 1)
	mustIssue(t, m, "pass-1", "alice")
	mustIssue(t, m, "pass-2", "bob")
	mustScan(t, m, "gate-a", "pass-1")
	mustScan(t, m, "gate-b", "pass-2")
	if err := m.Exit("pass-1"); err != nil {
		t.Fatalf("Exit failed: %v", err)
	}
	result, err := m.Admit("pass-2")
	if err != nil {
		t.Fatalf("Admit pending pass failed: %v", err)
	}
	if !result.Admitted || result.Pending {
		t.Fatalf("Admit result = %+v, want admitted", result)
	}
	if got := m.Capacity().Occupied; got != 1 {
		t.Fatalf("occupied after admit = %d, want 1", got)
	}
	if _, err := m.Admit("pass-2"); !errors.Is(err, impl.ErrPassAlreadyAdmitted) {
		t.Fatalf("second Admit error = %v, want ErrPassAlreadyAdmitted", err)
	}
}

func TestExitRequiresAdmittedPass(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 3)
	mustIssue(t, m, "pass-1", "alice")
	if err := m.Exit("pass-1"); !errors.Is(err, impl.ErrNotAdmitted) {
		t.Fatalf("exit issued pass error = %v, want ErrNotAdmitted", err)
	}
	mustScan(t, m, "gate-a", "pass-1")
	if err := m.Exit("pass-1"); err != nil {
		t.Fatalf("exit admitted pass failed: %v", err)
	}
	if got := m.Capacity().Occupied; got != 0 {
		t.Fatalf("occupied after exit = %d, want 0", got)
	}
	if err := m.Exit("pass-1"); !errors.Is(err, impl.ErrNotAdmitted) {
		t.Fatalf("second exit error = %v, want ErrNotAdmitted", err)
	}
}

func TestSyncBatchAdmitsRecords(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 10)
	for _, passID := range []string{"pass-1", "pass-2", "pass-3"} {
		mustIssue(t, m, passID, "holder-"+passID)
	}
	batch := mustBeginBatch(t, m, "station-north", 1)
	if batch.State != impl.BatchStateCollecting || batch.Seq != 1 || batch.StationID != "station-north" {
		t.Fatalf("new batch = %+v", batch)
	}
	mustAppend(t, m, "station-north", 1, "pass-1", "pass-2")
	result := mustSync(t, m, "station-north", 1)
	if result.State != impl.BatchStateReconciled {
		t.Fatalf("sync state = %q, want %q", result.State, impl.BatchStateReconciled)
	}
	if result.Admitted != 2 || result.Duplicates != 0 || result.Pending != 0 {
		t.Fatalf("sync result = %+v", result)
	}
	if got := m.Capacity().Occupied; got != 2 {
		t.Fatalf("occupied after sync = %d, want 2", got)
	}
	stored, ok := m.Batch("station-north", 1)
	if !ok || stored.State != impl.BatchStateReconciled || len(stored.Records) != 2 {
		t.Fatalf("stored batch = %+v, %v", stored, ok)
	}
}

func TestSyncBatchIsIdempotent(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 10)
	mustIssue(t, m, "pass-1", "alice")
	mustIssue(t, m, "pass-2", "bob")
	mustBeginBatch(t, m, "station-north", 1)
	mustAppend(t, m, "station-north", 1, "pass-1", "pass-2")
	first := mustSync(t, m, "station-north", 1)
	second := mustSync(t, m, "station-north", 1)
	if first.Admitted != 2 || second.Admitted != 2 {
		t.Fatalf("first = %+v, second = %+v", first, second)
	}
	if got := m.Capacity().Occupied; got != 2 {
		t.Fatalf("occupied after repeated sync = %d, want 2", got)
	}
}

func TestSyncBatchDuplicatePassAcrossStations(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 10)
	mustIssue(t, m, "pass-1", "alice")
	mustIssue(t, m, "pass-2", "bob")
	mustScan(t, m, "gate-main", "pass-1")
	mustBeginBatch(t, m, "station-south", 1)
	mustAppend(t, m, "station-south", 1, "pass-1", "pass-2")
	result := mustSync(t, m, "station-south", 1)
	if result.Duplicates != 1 || result.Admitted != 1 {
		t.Fatalf("sync result = %+v, want one duplicate and one admission", result)
	}
	if result.State != impl.BatchStateConflict {
		t.Fatalf("sync state = %q, want %q", result.State, impl.BatchStateConflict)
	}
	if got := m.Capacity().Occupied; got != 2 {
		t.Fatalf("occupied after duplicate sync = %d, want 2", got)
	}
	if !conflictFor(m.Conflicts(), impl.ConflictDuplicatePass, "pass-1") {
		t.Fatalf("missing duplicate conflict: %+v", m.Conflicts())
	}
}

func TestSyncBatchStaleSequence(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 10)
	mustIssue(t, m, "pass-1", "alice")
	mustIssue(t, m, "pass-2", "bob")
	mustBeginBatch(t, m, "station-east", 2)
	mustAppend(t, m, "station-east", 2, "pass-1")
	mustSync(t, m, "station-east", 2)
	mustBeginBatch(t, m, "station-east", 1)
	mustAppend(t, m, "station-east", 1, "pass-2")
	if _, err := m.SyncBatch("station-east", 1); !errors.Is(err, impl.ErrStaleBatch) {
		t.Fatalf("stale batch error = %v, want ErrStaleBatch", err)
	}
	stale, ok := m.Batch("station-east", 1)
	if !ok || stale.State != impl.BatchStateConflict {
		t.Fatalf("stale batch = %+v, %v", stale, ok)
	}
	if !conflictFor(m.Conflicts(), impl.ConflictStaleSeq, "") {
		t.Fatalf("missing stale sequence conflict: %+v", m.Conflicts())
	}
	if _, err := m.BeginBatch("station-east", 0); !errors.Is(err, impl.ErrInvalidSeq) {
		t.Fatalf("zero sequence error = %v, want ErrInvalidSeq", err)
	}
}

func TestSyncBatchOverflowKeepsAdmitted(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 2)
	for _, passID := range []string{"pass-1", "pass-2", "pass-3"} {
		mustIssue(t, m, passID, "holder-"+passID)
	}
	mustScan(t, m, "gate-main", "pass-1")
	mustBeginBatch(t, m, "station-west", 1)
	mustAppend(t, m, "station-west", 1, "pass-2", "pass-3")
	result := mustSync(t, m, "station-west", 1)
	if result.Admitted != 1 || result.Pending != 1 {
		t.Fatalf("overflow sync result = %+v, want one admitted and one pending", result)
	}
	snapshot := m.Capacity()
	if snapshot.Occupied != 2 || snapshot.State != impl.VenueStateOverflowPending {
		t.Fatalf("capacity after overflow sync = %+v", snapshot)
	}
	admitted, ok := m.PassState("pass-1")
	if !ok || admitted.State != impl.PassStateAdmitted {
		t.Fatalf("earlier admitted pass state = %+v, %v", admitted, ok)
	}
	overflowed, ok := m.PassState("pass-3")
	if !ok || overflowed.State != impl.PassStatePendingAdmission {
		t.Fatalf("overflow pass state = %+v, %v", overflowed, ok)
	}
	if !conflictFor(m.Conflicts(), impl.ConflictCapacity, "pass-3") {
		t.Fatalf("missing overflow conflict: %+v", m.Conflicts())
	}
}

func TestReconcileReportsBatchOutcome(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 5)
	mustIssue(t, m, "pass-1", "alice")
	mustBeginBatch(t, m, "station-hill", 1)
	mustAppend(t, m, "station-hill", 1, "pass-1", "ghost")
	result := mustSync(t, m, "station-hill", 1)
	if result.State != impl.BatchStateConflict || result.Conflicts != 1 {
		t.Fatalf("sync result = %+v", result)
	}
	reconciled, err := m.Reconcile("station-hill", 1)
	if err != nil {
		t.Fatalf("Reconcile failed: %v", err)
	}
	if reconciled.Processed != 2 || reconciled.Conflicts != 1 || reconciled.State != impl.BatchStateConflict {
		t.Fatalf("reconcile result = %+v", reconciled)
	}
	mustBeginBatch(t, m, "station-hill", 2)
	mustAppend(t, m, "station-hill", 2, "pass-1")
	if _, err := m.Reconcile("station-hill", 2); !errors.Is(err, impl.ErrBatchNotSynced) {
		t.Fatalf("reconcile unsynced batch error = %v, want ErrBatchNotSynced", err)
	}
}

func TestConflictsAreDeterministic(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 10)
	mustIssue(t, m, "pass-1", "alice")
	mustIssue(t, m, "pass-2", "bob")
	mustScan(t, m, "gate-main", "pass-1")
	mustBeginBatch(t, m, "station-a", 2)
	mustAppend(t, m, "station-a", 2, "pass-1")
	mustSync(t, m, "station-a", 2)
	mustBeginBatch(t, m, "station-a", 1)
	mustAppend(t, m, "station-a", 1, "pass-2")
	if _, err := m.SyncBatch("station-a", 1); !errors.Is(err, impl.ErrStaleBatch) {
		t.Fatalf("stale sync error = %v, want ErrStaleBatch", err)
	}
	mustBeginBatch(t, m, "station-b", 1)
	mustAppend(t, m, "station-b", 1, "ghost")
	mustSync(t, m, "station-b", 1)
	conflicts := m.Conflicts()
	if len(conflicts) != 3 {
		t.Fatalf("conflict count = %d, want 3: %+v", len(conflicts), conflicts)
	}
	wantKinds := []string{impl.ConflictStaleSeq, impl.ConflictDuplicatePass, impl.ConflictUnknownPass}
	for i, want := range wantKinds {
		if conflicts[i].Kind != want {
			t.Fatalf("conflict[%d].Kind = %q, want %q (all: %+v)", i, conflicts[i].Kind, want, conflicts)
		}
	}
}

func TestAppendRecordDedupesAndCloses(t *testing.T) {
	m := impl.NewMarketingEventCheckin("evt-1", 5)
	mustIssue(t, m, "pass-1", "alice")
	mustBeginBatch(t, m, "station-lake", 1)
	if err := m.AppendRecord("station-lake", 1, "pass-1"); err != nil {
		t.Fatalf("first append failed: %v", err)
	}
	if err := m.AppendRecord("station-lake", 1, "pass-1"); err != nil {
		t.Fatalf("duplicate append failed: %v", err)
	}
	batch, ok := m.Batch("station-lake", 1)
	if !ok || len(batch.Records) != 1 {
		t.Fatalf("batch after duplicate append = %+v, %v", batch, ok)
	}
	mustSync(t, m, "station-lake", 1)
	if err := m.AppendRecord("station-lake", 1, "pass-1"); !errors.Is(err, impl.ErrBatchClosed) {
		t.Fatalf("append after sync error = %v, want ErrBatchClosed", err)
	}
}
