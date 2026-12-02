package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-project-10"
)

func riskTime(day, hour int) time.Time {
	return time.Date(2026, 4, day, hour, 0, 0, 0, time.UTC)
}

func riskRegistered(t *testing.T, r *impl.ProjectRiskRegister) impl.RiskRecord {
	t.Helper()
	rec, err := r.RegisterRisk(impl.RiskRegistration{
		ID:        "risk-1",
		Title:     "供应商交付延迟",
		Owner:     "pm-1",
		ProjectID: "proj-1",
		CreatedAt: riskTime(1, 9),
	})
	if err != nil {
		t.Fatalf("register risk: %v", err)
	}
	return rec
}

func riskMonitoring(t *testing.T, r *impl.ProjectRiskRegister) {
	t.Helper()
	riskRegistered(t, r)
	if _, err := r.Assess("risk-1", 4, 3); err != nil {
		t.Fatalf("assess risk: %v", err)
	}
	if err := r.AdvanceToMonitoring("risk-1"); err != nil {
		t.Fatalf("advance to monitoring: %v", err)
	}
}

func riskTriggered(t *testing.T, r *impl.ProjectRiskRegister) impl.BlockingCase {
	t.Helper()
	riskMonitoring(t, r)
	c, err := r.Trigger("risk-1", "evt-1")
	if err != nil {
		t.Fatalf("trigger risk: %v", err)
	}
	return c
}

func TestRegisterRiskStartsIdentified(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	rec, err := r.RegisterRisk(impl.RiskRegistration{
		ID:        "risk-1",
		Title:     "供应商交付延迟",
		Owner:     "pm-1",
		ProjectID: "proj-1",
		CreatedAt: riskTime(1, 9),
	})
	if err != nil {
		t.Fatalf("register risk: %v", err)
	}
	if rec.Status != impl.RiskStatusIdentified {
		t.Fatalf("status = %q, want %q", rec.Status, impl.RiskStatusIdentified)
	}
	if rec.ID != "risk-1" || rec.Title != "供应商交付延迟" {
		t.Fatalf("record = %+v, want id and title preserved", rec)
	}
}

func TestAssessRejectsGradeOutOfRange(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskRegistered(t, r)
	if _, err := r.Assess("risk-1", 4, 0); !errors.Is(err, impl.ErrInvalidGrade) {
		t.Fatalf("impact 0 error = %v, want ErrInvalidGrade", err)
	}
	if _, err := r.Assess("risk-1", 6, 3); !errors.Is(err, impl.ErrInvalidGrade) {
		t.Fatalf("probability 6 error = %v, want ErrInvalidGrade", err)
	}
}

func TestAssessAppendsExposureSnapshot(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskRegistered(t, r)
	snapshot, err := r.Assess("risk-1", 4, 3)
	if err != nil {
		t.Fatalf("assess: %v", err)
	}
	if snapshot.Exposure != 12 {
		t.Fatalf("exposure = %d, want 12", snapshot.Exposure)
	}
	if snapshot.Level != impl.LevelHigh {
		t.Fatalf("level = %q, want %q", snapshot.Level, impl.LevelHigh)
	}
	if snapshot.Version != 1 {
		t.Fatalf("version = %d, want 1", snapshot.Version)
	}
}

func TestReassessRaisesExposureAndLevel(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskRegistered(t, r)
	if _, err := r.Assess("risk-1", 4, 3); err != nil {
		t.Fatalf("first assess: %v", err)
	}
	snapshot, err := r.Assess("risk-1", 4, 5)
	if err != nil {
		t.Fatalf("second assess: %v", err)
	}
	if snapshot.Exposure != 20 {
		t.Fatalf("exposure = %d, want 20", snapshot.Exposure)
	}
	if snapshot.Level != impl.LevelCritical {
		t.Fatalf("level = %q, want %q", snapshot.Level, impl.LevelCritical)
	}
	snaps, err := r.Snapshots("risk-1")
	if err != nil {
		t.Fatalf("snapshots: %v", err)
	}
	if len(snaps) != 2 {
		t.Fatalf("snapshot count = %d, want 2", len(snaps))
	}
	if snaps[0].Version != 1 || snaps[1].Version != 2 {
		t.Fatalf("versions = [%d %d], want [1 2]", snaps[0].Version, snaps[1].Version)
	}
}

func TestSnapshotsAreReadOnly(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskRegistered(t, r)
	if _, err := r.Assess("risk-1", 4, 3); err != nil {
		t.Fatalf("assess: %v", err)
	}
	snaps, err := r.Snapshots("risk-1")
	if err != nil {
		t.Fatalf("snapshots: %v", err)
	}
	snaps[0].Impact = 99
	again, err := r.Snapshots("risk-1")
	if err != nil {
		t.Fatalf("snapshots again: %v", err)
	}
	if again[0].Impact != 3 {
		t.Fatalf("stored snapshot impact = %d, want 3", again[0].Impact)
	}
}

func TestMonitoringRequiresAssessment(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskRegistered(t, r)
	if err := r.AdvanceToMonitoring("risk-1"); !errors.Is(err, impl.ErrRiskState) {
		t.Fatalf("monitoring before assessment error = %v, want ErrRiskState", err)
	}
	if _, err := r.Assess("risk-1", 2, 2); err != nil {
		t.Fatalf("assess: %v", err)
	}
	if err := r.AdvanceToMonitoring("risk-1"); err != nil {
		t.Fatalf("advance to monitoring: %v", err)
	}
	rec, err := r.Risk("risk-1")
	if err != nil {
		t.Fatalf("read risk: %v", err)
	}
	if rec.Status != impl.RiskStatusMonitoring {
		t.Fatalf("status = %q, want %q", rec.Status, impl.RiskStatusMonitoring)
	}
}

func TestTriggerRequiresMonitoring(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskRegistered(t, r)
	if _, err := r.Assess("risk-1", 4, 3); err != nil {
		t.Fatalf("assess: %v", err)
	}
	if _, err := r.Trigger("risk-1", "evt-1"); !errors.Is(err, impl.ErrRiskState) {
		t.Fatalf("trigger before monitoring error = %v, want ErrRiskState", err)
	}
}

func TestTriggerOpensBlockingCaseAndFreezesExposure(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	c := riskTriggered(t, r)
	if c.ID == "" {
		t.Fatalf("blocking case id is empty")
	}
	if c.Exposure != 12 {
		t.Fatalf("case exposure = %d, want 12", c.Exposure)
	}
	if c.Status != impl.CaseStatusOpen {
		t.Fatalf("case status = %q, want %q", c.Status, impl.CaseStatusOpen)
	}
	rec, err := r.Risk("risk-1")
	if err != nil {
		t.Fatalf("read risk: %v", err)
	}
	if rec.Status != impl.RiskStatusTriggered {
		t.Fatalf("risk status = %q, want %q", rec.Status, impl.RiskStatusTriggered)
	}
	got, ok, err := r.BlockingCaseOf("risk-1")
	if err != nil {
		t.Fatalf("blocking case: %v", err)
	}
	if !ok || got.ID != c.ID {
		t.Fatalf("blocking case = %+v ok=%v, want id %q", got, ok, c.ID)
	}
}

func TestAssessAfterTriggerIsFrozen(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskTriggered(t, r)
	if _, err := r.Assess("risk-1", 5, 5); !errors.Is(err, impl.ErrRiskFrozen) {
		t.Fatalf("assess after trigger error = %v, want ErrRiskFrozen", err)
	}
	exposure, err := r.Exposure("risk-1")
	if err != nil {
		t.Fatalf("exposure: %v", err)
	}
	if exposure != 12 {
		t.Fatalf("frozen exposure = %d, want 12", exposure)
	}
}

func TestTriggerSameEventKeyIsIdempotent(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	first := riskTriggered(t, r)
	second, err := r.Trigger("risk-1", "evt-1")
	if err != nil {
		t.Fatalf("repeat trigger: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("second case id = %q, want %q", second.ID, first.ID)
	}
	if got := len(r.BlockingCases()); got != 1 {
		t.Fatalf("blocking case count = %d, want 1", got)
	}
}

func TestTriggerDifferentEventKeyRejected(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskTriggered(t, r)
	if _, err := r.Trigger("risk-1", "evt-2"); !errors.Is(err, impl.ErrAlreadyTriggered) {
		t.Fatalf("second event key error = %v, want ErrAlreadyTriggered", err)
	}
}

func TestCloseRequiresResidualSignoff(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskTriggered(t, r)
	if err := r.Close("risk-1", "  "); !errors.Is(err, impl.ErrResidualSignoffRequired) {
		t.Fatalf("close without signoff error = %v, want ErrResidualSignoffRequired", err)
	}
	rec, err := r.Risk("risk-1")
	if err != nil {
		t.Fatalf("read risk: %v", err)
	}
	if rec.Status != impl.RiskStatusTriggered {
		t.Fatalf("status = %q, want triggered", rec.Status)
	}
}

func TestCloseFreezesRisk(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskTriggered(t, r)
	if err := r.Close("risk-1", "alice"); err != nil {
		t.Fatalf("close: %v", err)
	}
	rec, err := r.Risk("risk-1")
	if err != nil {
		t.Fatalf("read risk: %v", err)
	}
	if rec.Status != impl.RiskStatusClosed {
		t.Fatalf("status = %q, want closed", rec.Status)
	}
	if _, err := r.Assess("risk-1", 2, 2); !errors.Is(err, impl.ErrRiskClosed) {
		t.Fatalf("assess after close error = %v, want ErrRiskClosed", err)
	}
	if err := r.Accept("risk-1", "bob"); !errors.Is(err, impl.ErrRiskClosed) {
		t.Fatalf("accept after close error = %v, want ErrRiskClosed", err)
	}
}

func TestAcceptRequiresSignoffAndIsTerminal(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskTriggered(t, r)
	if err := r.Accept("risk-1", ""); !errors.Is(err, impl.ErrResidualSignoffRequired) {
		t.Fatalf("accept without signoff error = %v, want ErrResidualSignoffRequired", err)
	}
	if err := r.Accept("risk-1", "bob"); err != nil {
		t.Fatalf("accept: %v", err)
	}
	rec, err := r.Risk("risk-1")
	if err != nil {
		t.Fatalf("read risk: %v", err)
	}
	if rec.Status != impl.RiskStatusAccepted {
		t.Fatalf("status = %q, want accepted", rec.Status)
	}
	if err := r.Close("risk-1", "alice"); !errors.Is(err, impl.ErrRiskClosed) {
		t.Fatalf("close after accept error = %v, want ErrRiskClosed", err)
	}
}

func TestExportRestorePreservesTriggerAndCloseOrder(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	riskRegistered(t, r)
	if _, err := r.Assess("risk-1", 4, 3); err != nil {
		t.Fatalf("assess: %v", err)
	}
	if err := r.LinkTask("risk-1", "task-1"); err != nil {
		t.Fatalf("link task: %v", err)
	}
	if err := r.AdvanceToMonitoring("risk-1"); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if _, err := r.Trigger("risk-1", "evt-1"); err != nil {
		t.Fatalf("trigger: %v", err)
	}
	if err := r.Close("risk-1", "alice"); err != nil {
		t.Fatalf("close: %v", err)
	}
	data, err := r.Export()
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if len(data) == 0 {
		t.Fatalf("export produced no bytes")
	}
	restored := impl.NewProjectRiskRegister()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	rec, err := restored.Risk("risk-1")
	if err != nil {
		t.Fatalf("read restored risk: %v", err)
	}
	if rec.Status != impl.RiskStatusClosed {
		t.Fatalf("restored status = %q, want closed", rec.Status)
	}
	if rec.Exposure != 12 {
		t.Fatalf("restored exposure = %d, want 12", rec.Exposure)
	}
	snaps, err := restored.Snapshots("risk-1")
	if err != nil {
		t.Fatalf("restored snapshots: %v", err)
	}
	if len(snaps) != 1 {
		t.Fatalf("restored snapshot count = %d, want 1", len(snaps))
	}
	if _, ok, err := restored.BlockingCaseOf("risk-1"); err != nil || !ok {
		t.Fatalf("restored blocking case ok=%v err=%v, want present", ok, err)
	}
	events, err := restored.Events("risk-1")
	if err != nil {
		t.Fatalf("restored events: %v", err)
	}
	if len(events) < 5 {
		t.Fatalf("event count = %d, want at least 5", len(events))
	}
	for i := 1; i < len(events); i++ {
		if events[i].Seq <= events[i-1].Seq {
			t.Fatalf("event sequence not increasing at %d", i)
		}
	}
	if events[len(events)-2].Kind != "triggered" || events[len(events)-1].Kind != "closed" {
		t.Fatalf("last events = %q,%q, want triggered,closed", events[len(events)-2].Kind, events[len(events)-1].Kind)
	}
}
