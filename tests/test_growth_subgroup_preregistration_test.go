package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-growth-10"
)

func preregisterGrowth(t *testing.T, g *impl.GrowthSubgroupPreregistration, experimentID, dimension, value string) *impl.Hypothesis {
	t.Helper()
	h, err := g.PreRegister(impl.Hypothesis{
		ExperimentID: experimentID,
		Dimension:    dimension,
		Value:        value,
		Direction:    "increase",
		MinSample:    50,
		GroupingRule: "priority",
		Priority:     1,
	})
	if err != nil {
		t.Fatalf("PreRegister(%s/%s/%s): %v", experimentID, dimension, value, err)
	}
	if h == nil {
		t.Fatal("PreRegister returned nil hypothesis")
	}
	return h
}

func TestPreRegisterCreatesPreregisteredHypothesis(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	h := preregisterGrowth(t, g, "exp-1", "region", "north")
	if h.ID == "" {
		t.Fatal("hypothesis ID is empty")
	}
	if h.Status != impl.HypPreregistered {
		t.Fatalf("status = %q, want %q", h.Status, impl.HypPreregistered)
	}
	if h.Version != 1 || h.MinSample != 50 || h.Direction != "increase" {
		t.Fatalf("hypothesis = %+v", h)
	}
	all := g.Hypotheses("exp-1")
	if len(all) != 1 || all[0].ID != h.ID {
		t.Fatalf("Hypotheses = %+v", all)
	}
}

func TestPreRegisterRejectsSixthSubgroup(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	for _, value := range []string{"north", "south", "east", "west", "central"} {
		preregisterGrowth(t, g, "exp-1", "region", value)
	}
	_, err := g.PreRegister(impl.Hypothesis{
		ExperimentID: "exp-1",
		Dimension:    "region",
		Value:        "overseas",
		Direction:    "increase",
		MinSample:    50,
		GroupingRule: "priority",
	})
	if !errors.Is(err, impl.ErrSubgroupLimit) {
		t.Fatalf("sixth PreRegister error = %v, want ErrSubgroupLimit", err)
	}
}

func TestPreRegisterRejectsDuplicateValue(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	preregisterGrowth(t, g, "exp-1", "region", "north")
	_, err := g.PreRegister(impl.Hypothesis{
		ExperimentID: "exp-1",
		Dimension:    "region",
		Value:        "north",
		Direction:    "decrease",
		MinSample:    80,
		GroupingRule: "priority",
	})
	if !errors.Is(err, impl.ErrDuplicateHypothesis) {
		t.Fatalf("duplicate PreRegister error = %v, want ErrDuplicateHypothesis", err)
	}
}

func TestPreRegisterAfterLockRejected(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	preregisterGrowth(t, g, "exp-1", "region", "north")
	if err := g.LockPlan("exp-1"); err != nil {
		t.Fatalf("LockPlan: %v", err)
	}
	_, err := g.PreRegister(impl.Hypothesis{
		ExperimentID: "exp-1",
		Dimension:    "region",
		Value:        "south",
		Direction:    "increase",
		MinSample:    50,
		GroupingRule: "priority",
	})
	if !errors.Is(err, impl.ErrPlanLocked) {
		t.Fatalf("PreRegister after lock error = %v, want ErrPlanLocked", err)
	}
}

func TestReviseAfterPreregisterRejected(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	h := preregisterGrowth(t, g, "exp-1", "region", "north")
	revised := *h
	revised.Direction = "decrease"
	if _, err := g.ReviseHypothesis(revised); !errors.Is(err, impl.ErrHypothesisImmutable) {
		t.Fatalf("ReviseHypothesis error = %v, want ErrHypothesisImmutable", err)
	}
	all := g.Hypotheses("exp-1")
	if len(all) != 1 || all[0].Direction != "increase" {
		t.Fatalf("hypothesis direction changed: %+v", all)
	}
}

func TestWithdrawMarksVoid(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	h := preregisterGrowth(t, g, "exp-1", "region", "north")
	voided, err := g.WithdrawHypothesis(h.ID, "definition changed")
	if err != nil {
		t.Fatalf("WithdrawHypothesis: %v", err)
	}
	if voided.Status != impl.HypVoid || voided.VoidReason != "definition changed" {
		t.Fatalf("voided hypothesis = %+v", voided)
	}
	if _, err := g.EvaluateSubgroup("exp-1", "region", "north", 60, "increase"); !errors.Is(err, impl.ErrHypothesisVoid) {
		t.Fatalf("EvaluateSubgroup void error = %v, want ErrHypothesisVoid", err)
	}
}

func TestCheckSampleBelowThreshold(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	h := preregisterGrowth(t, g, "exp-1", "region", "north")
	check, err := g.CheckSample(h.ID, 10)
	if err != nil {
		t.Fatalf("CheckSample: %v", err)
	}
	if check.Enough {
		t.Fatalf("Enough = true, want false: %+v", check)
	}
	if check.Direction != "" {
		t.Fatalf("Direction = %q, want empty", check.Direction)
	}
	if check.MinSample != 50 || check.SampleSize != 10 {
		t.Fatalf("sample check = %+v", check)
	}
}

func TestCheckSampleMeetsThreshold(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	h := preregisterGrowth(t, g, "exp-1", "region", "north")
	check, err := g.CheckSample(h.ID, 60)
	if err != nil {
		t.Fatalf("CheckSample: %v", err)
	}
	if !check.Enough {
		t.Fatalf("Enough = false, want true: %+v", check)
	}
	if check.Direction != "increase" {
		t.Fatalf("Direction = %q, want increase", check.Direction)
	}
	if check.MinSample != 50 || check.SampleSize != 60 {
		t.Fatalf("sample check = %+v", check)
	}
}

func TestEvaluateUnregisteredIsExploratory(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	preregisterGrowth(t, g, "exp-1", "region", "north")
	if err := g.LockPlan("exp-1"); err != nil {
		t.Fatalf("LockPlan: %v", err)
	}
	finding, err := g.EvaluateSubgroup("exp-1", "region", "east", 60, "increase")
	if err != nil {
		t.Fatalf("EvaluateSubgroup: %v", err)
	}
	if finding.Zone != impl.ZoneExploratory {
		t.Fatalf("zone = %q, want %q", finding.Zone, impl.ZoneExploratory)
	}
	if finding.Status != impl.FindingStatusExploratory {
		t.Fatalf("status = %q, want %q", finding.Status, impl.FindingStatusExploratory)
	}
	report, err := g.ReportFindings("exp-1")
	if err != nil {
		t.Fatalf("ReportFindings: %v", err)
	}
	if len(report.Confirmed) != 0 || len(report.Exploratory) != 1 {
		t.Fatalf("report = %+v, want 0 confirmed / 1 exploratory", report)
	}
}

func TestEvaluateRegisteredConfirmed(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	preregisterGrowth(t, g, "exp-1", "region", "north")
	if err := g.LockPlan("exp-1"); err != nil {
		t.Fatalf("LockPlan: %v", err)
	}
	finding, err := g.EvaluateSubgroup("exp-1", "region", "north", 60, "increase")
	if err != nil {
		t.Fatalf("EvaluateSubgroup: %v", err)
	}
	if finding.Zone != impl.ZoneConfirmed {
		t.Fatalf("zone = %q, want %q", finding.Zone, impl.ZoneConfirmed)
	}
	if finding.Direction != "increase" || finding.Status != impl.FindingStatusConfirmed {
		t.Fatalf("finding = %+v", finding)
	}
	if finding.SampleSize != 60 {
		t.Fatalf("sample size = %d, want 60", finding.SampleSize)
	}
}

func TestEvaluateBelowSampleHasNoDirection(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	preregisterGrowth(t, g, "exp-1", "region", "north")
	if err := g.LockPlan("exp-1"); err != nil {
		t.Fatalf("LockPlan: %v", err)
	}
	finding, err := g.EvaluateSubgroup("exp-1", "region", "north", 10, "increase")
	if err != nil {
		t.Fatalf("EvaluateSubgroup: %v", err)
	}
	if finding.Direction != "" {
		t.Fatalf("direction = %q, want empty", finding.Direction)
	}
	if finding.Status != impl.FindingStatusInsufficient {
		t.Fatalf("status = %q, want %q", finding.Status, impl.FindingStatusInsufficient)
	}
	if finding.SampleSize != 10 {
		t.Fatalf("sample size = %d, want 10", finding.SampleSize)
	}
}

func TestAssignAccountUniquePerDimension(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	preregisterGrowth(t, g, "exp-1", "region", "north")
	if err := g.LockPlan("exp-1"); err != nil {
		t.Fatalf("LockPlan: %v", err)
	}
	assignment, err := g.AssignAccount("exp-1", "acct-1", "region", []string{"north"})
	if err != nil {
		t.Fatalf("AssignAccount: %v", err)
	}
	if assignment.AccountID != "acct-1" || assignment.Dimension != "region" || assignment.Value != "north" {
		t.Fatalf("assignment = %+v", assignment)
	}
	all := g.Assignments("exp-1")
	if len(all) != 1 || all[0].AccountID != "acct-1" {
		t.Fatalf("Assignments = %+v", all)
	}
}

func TestReportFindingsSeparatesZones(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	preregisterGrowth(t, g, "exp-1", "region", "north")
	if err := g.LockPlan("exp-1"); err != nil {
		t.Fatalf("LockPlan: %v", err)
	}
	if _, err := g.EvaluateSubgroup("exp-1", "region", "north", 60, "increase"); err != nil {
		t.Fatalf("EvaluateSubgroup: %v", err)
	}
	if _, err := g.MarkExploratory("exp-1", "device", "mobile", 30, "decrease"); err != nil {
		t.Fatalf("MarkExploratory: %v", err)
	}
	report, err := g.ReportFindings("exp-1")
	if err != nil {
		t.Fatalf("ReportFindings: %v", err)
	}
	if len(report.Confirmed) != 1 || len(report.Exploratory) != 1 {
		t.Fatalf("report counts = %d/%d, want 1/1", len(report.Confirmed), len(report.Exploratory))
	}
	if report.Confirmed[0].Zone != impl.ZoneConfirmed || report.Exploratory[0].Zone != impl.ZoneExploratory {
		t.Fatalf("report zones = %+v / %+v", report.Confirmed, report.Exploratory)
	}
}

func TestReleaseDecisionIgnoresExploratory(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	if _, err := g.MarkExploratory("exp-1", "device", "mobile", 80, "decrease"); err != nil {
		t.Fatalf("MarkExploratory: %v", err)
	}
	if err := g.RecordMainEffect("exp-1", "none", false); err != nil {
		t.Fatalf("RecordMainEffect: %v", err)
	}
	decision, err := g.DecideRelease("exp-1")
	if err != nil {
		t.Fatalf("DecideRelease: %v", err)
	}
	if decision.Action != impl.DecisionActionHold {
		t.Fatalf("action = %q, want %q", decision.Action, impl.DecisionActionHold)
	}
	if decision.Reason != impl.DecisionReasonMainEffectNotSignificant {
		t.Fatalf("reason = %q, want %q", decision.Reason, impl.DecisionReasonMainEffectNotSignificant)
	}
}

func TestSnapshotRestoreKeepsHypotheses(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	h := preregisterGrowth(t, g, "exp-1", "region", "north")
	if _, err := g.AssignAccount("exp-1", "acct-1", "region", []string{"north"}); err != nil {
		t.Fatalf("AssignAccount: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty data")
	}
	restored := impl.NewGrowthSubgroupPreregistration(5)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	hypotheses := restored.Hypotheses("exp-1")
	if len(hypotheses) != 1 || hypotheses[0].ID != h.ID {
		t.Fatalf("restored hypotheses = %+v", hypotheses)
	}
	if hypotheses[0].Status != impl.HypPreregistered || hypotheses[0].Direction != "increase" {
		t.Fatalf("restored hypothesis = %+v", hypotheses[0])
	}
	assignments := restored.Assignments("exp-1")
	if len(assignments) != 1 || assignments[0].Value != "north" {
		t.Fatalf("restored assignments = %+v", assignments)
	}
}
