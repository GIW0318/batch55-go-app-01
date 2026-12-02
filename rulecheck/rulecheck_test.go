package rulecheck

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-growth-10"
)

func prereg(t *testing.T, g *impl.GrowthSubgroupPreregistration, experimentID, dimension, value, rule string, priority, minSample int) *impl.Hypothesis {
	t.Helper()
	h, err := g.PreRegister(impl.Hypothesis{
		ExperimentID: experimentID,
		Dimension:    dimension,
		Value:        value,
		Direction:    "increase",
		MinSample:    minSample,
		GroupingRule: rule,
		Priority:     priority,
	})
	if err != nil {
		t.Fatalf("PreRegister(%s/%s/%s): %v", experimentID, dimension, value, err)
	}
	return h
}

func TestRule1InvalidInputs(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	base := impl.Hypothesis{ExperimentID: "e", Dimension: "d", Value: "v", Direction: "increase", MinSample: 10, GroupingRule: "priority"}

	cases := map[string]func(*impl.Hypothesis){
		"no experiment":   func(h *impl.Hypothesis) { h.ExperimentID = "" },
		"no dimension":    func(h *impl.Hypothesis) { h.Dimension = "" },
		"no value":        func(h *impl.Hypothesis) { h.Value = "" },
		"no direction":    func(h *impl.Hypothesis) { h.Direction = "" },
		"no rule":         func(h *impl.Hypothesis) { h.GroupingRule = "" },
		"zero sample":     func(h *impl.Hypothesis) { h.MinSample = 0 },
		"negative sample": func(h *impl.Hypothesis) { h.MinSample = -3 },
	}
	for name, mutate := range cases {
		h := base
		mutate(&h)
		if _, err := g.PreRegister(h); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("%s: error = %v, want ErrInvalidInput", name, err)
		}
	}
}

func TestRule11PriorityResolvesOverlapToHigherPriority(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	prereg(t, g, "exp", "stage", "new_customer", "priority", 1, 20)
	prereg(t, g, "exp", "stage", "returning", "priority", 2, 20)

	assignment, err := g.AssignAccount("exp", "acct-1", "stage", []string{"returning", "new_customer"})
	if err != nil {
		t.Fatalf("AssignAccount: %v", err)
	}
	if assignment.Value != "new_customer" {
		t.Fatalf("chosen value = %q, want new_customer (priority 1 wins)", assignment.Value)
	}
	if rows := g.Assignments("exp"); len(rows) != 1 {
		t.Fatalf("grouping rows = %d, want 1: %+v", len(rows), rows)
	}
}

func TestRule11TieVoidsInvolvedAndReturnsAmbiguous(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	first := prereg(t, g, "exp", "stage", "new_customer", "priority", 1, 20)
	second := prereg(t, g, "exp", "stage", "returning", "priority", 1, 20)

	_, err := g.AssignAccount("exp", "acct-1", "stage", []string{"new_customer", "returning"})
	if !errors.Is(err, impl.ErrGroupingAmbiguous) {
		t.Fatalf("AssignAccount error = %v, want ErrGroupingAmbiguous", err)
	}

	hypotheses := g.Hypotheses("exp")
	statusByID := map[string]impl.HypStatus{}
	for _, h := range hypotheses {
		statusByID[h.ID] = h.Status
		if h.VoidReason == "" {
			t.Fatalf("voided hypothesis %s missing reason", h.ID)
		}
	}
	if statusByID[first.ID] != impl.HypVoid || statusByID[second.ID] != impl.HypVoid {
		t.Fatalf("involved hypotheses statuses = %v, want both void", statusByID)
	}
	if rows := g.Assignments("exp"); len(rows) != 0 {
		t.Fatalf("ambiguous overlap wrote %d rows, want 0", len(rows))
	}

	// Voided hypotheses cannot be analyzed.
	if _, err := g.EvaluateSubgroup("exp", "stage", "new_customer", 60, "increase"); !errors.Is(err, impl.ErrHypothesisVoid) {
		t.Fatalf("evaluate voided = %v, want ErrHypothesisVoid", err)
	}
}

func TestRule8ConflictingValueKeepsSingleRow(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	prereg(t, g, "exp", "stage", "new_customer", "priority", 1, 20)
	prereg(t, g, "exp", "stage", "returning", "priority", 2, 20)

	if _, err := g.AssignAccount("exp", "acct-1", "stage", []string{"new_customer"}); err != nil {
		t.Fatalf("first assign: %v", err)
	}
	if _, err := g.AssignAccount("exp", "acct-1", "stage", []string{"new_customer"}); err != nil {
		t.Fatalf("idempotent assign: %v", err)
	}
	_, err := g.AssignAccount("exp", "acct-1", "stage", []string{"returning"})
	if !errors.Is(err, impl.ErrAccountAlreadyGrouped) {
		t.Fatalf("conflicting assign error = %v, want ErrAccountAlreadyGrouped", err)
	}
	rows := g.Assignments("exp")
	if len(rows) != 1 || rows[0].Value != "new_customer" {
		t.Fatalf("grouping table = %+v, want single new_customer row", rows)
	}
}

func TestRule7EmptyReportListsAreExplicit(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	report, err := g.ReportFindings("empty-exp")
	if err != nil {
		t.Fatalf("ReportFindings: %v", err)
	}
	if report.Confirmed == nil || report.Exploratory == nil {
		t.Fatalf("empty zones must be non-nil slices: %+v", report)
	}
	if len(report.Confirmed) != 0 || len(report.Exploratory) != 0 {
		t.Fatalf("empty report = %+v", report)
	}
}

func TestRule9SignificantMainEffectReleases(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	prereg(t, g, "exp", "region", "north", "priority", 1, 50)
	if _, err := g.EvaluateSubgroup("exp", "region", "north", 60, "decrease"); err != nil {
		t.Fatalf("conflicting subgroup evaluate: %v", err)
	}
	if _, err := g.MarkExploratory("exp", "device", "mobile", 90, "decrease"); err != nil {
		t.Fatalf("MarkExploratory: %v", err)
	}
	if err := g.RecordMainEffect("exp", "increase", true); err != nil {
		t.Fatalf("RecordMainEffect: %v", err)
	}
	decision, err := g.DecideRelease("exp")
	if err != nil {
		t.Fatalf("DecideRelease: %v", err)
	}
	if decision.Action != impl.DecisionActionRelease || decision.Reason != impl.DecisionReasonMainEffectSignificant {
		t.Fatalf("decision = %+v", decision)
	}

	report, _ := g.ReportFindings("exp")
	if len(report.Confirmed) != 1 || len(report.Exploratory) != 1 {
		t.Fatalf("zones must both retain records: %+v", report)
	}
}

func TestRule12NewDimensionAfterActivityRejected(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	prereg(t, g, "exp", "region", "north", "priority", 1, 50)
	if _, err := g.EvaluateSubgroup("exp", "region", "north", 60, "increase"); err != nil {
		t.Fatalf("EvaluateSubgroup: %v", err)
	}
	_, err := g.PreRegister(impl.Hypothesis{
		ExperimentID: "exp", Dimension: "device", Value: "mobile",
		Direction: "increase", MinSample: 10, GroupingRule: "priority",
	})
	if !errors.Is(err, impl.ErrPlanLocked) {
		t.Fatalf("mid-experiment new dimension error = %v, want ErrPlanLocked", err)
	}

	// A new value inside an already-known dimension is still a plan edit
	// allowed before the explicit lock and within the cap.
	if _, err := g.PreRegister(impl.Hypothesis{
		ExperimentID: "exp", Dimension: "region", Value: "south",
		Direction: "increase", MinSample: 50, GroupingRule: "priority",
	}); err != nil {
		t.Fatalf("new value in known dimension before lock: %v", err)
	}
}

func TestRule10CorruptSnapshotLeavesStateUntouched(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	h := prereg(t, g, "exp", "region", "north", "priority", 1, 50)
	if _, err := g.AssignAccount("exp", "acct-1", "region", []string{"north"}); err != nil {
		t.Fatalf("AssignAccount: %v", err)
	}
	before, _ := g.Snapshot()

	for _, payload := range [][]byte{nil, {}, []byte("not-json"), []byte("{\"version\":99}"), []byte(`{"version":1,"books":[{"experiment_id":"","hypotheses":[]}]}`)} {
		if err := g.Restore(payload); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("Restore(%q) error = %v, want ErrInvalidInput", payload, err)
		}
	}

	hypotheses := g.Hypotheses("exp")
	if len(hypotheses) != 1 || hypotheses[0].ID != h.ID {
		t.Fatalf("state changed after corrupt restore: %+v", hypotheses)
	}
	if rows := g.Assignments("exp"); len(rows) != 1 {
		t.Fatalf("assignments changed after corrupt restore: %+v", rows)
	}

	// The valid snapshot still restores into a fresh book and keeps working.
	fresh := impl.NewGrowthSubgroupPreregistration(5)
	if err := fresh.Restore(before); err != nil {
		t.Fatalf("Restore valid snapshot: %v", err)
	}
	if got := fresh.Hypotheses("exp"); len(got) != 1 || got[0].ID != h.ID {
		t.Fatalf("restored hypotheses = %+v", got)
	}
}

func TestRule10RestoreContinuesAnalysisConsistently(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	prereg(t, g, "exp", "region", "north", "priority", 1, 50)
	if err := g.LockPlan("exp"); err != nil {
		t.Fatalf("LockPlan: %v", err)
	}
	if _, err := g.EvaluateSubgroup("exp", "region", "north", 60, "increase"); err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if _, err := g.MarkExploratory("exp", "device", "mobile", 30, "decrease"); err != nil {
		t.Fatalf("MarkExploratory: %v", err)
	}
	if err := g.RecordMainEffect("exp", "increase", true); err != nil {
		t.Fatalf("RecordMainEffect: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}

	restored := impl.NewGrowthSubgroupPreregistration(5)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if err := restored.LockPlan("exp"); err != nil {
		t.Fatalf("re-lock after restore: %v", err)
	}
	report, err := restored.ReportFindings("exp")
	if err != nil {
		t.Fatalf("ReportFindings: %v", err)
	}
	if len(report.Confirmed) != 1 || len(report.Exploratory) != 1 {
		t.Fatalf("restored report = %d/%d", len(report.Confirmed), len(report.Exploratory))
	}
	decision, err := restored.DecideRelease("exp")
	if err != nil || decision.Action != impl.DecisionActionRelease {
		t.Fatalf("restored decision = %+v err=%v", decision, err)
	}
	// New IDs must not collide with restored sequence.
	next, err := restored.PreRegister(impl.Hypothesis{
		ExperimentID: "exp2", Dimension: "d", Value: "v", Direction: "increase", MinSample: 1, GroupingRule: "priority",
	})
	if err != nil {
		t.Fatalf("PreRegister after restore: %v", err)
	}
	if next.ID == "" {
		t.Fatal("empty id after restore")
	}
}

func TestConcurrentLedgerUpdatesAreSafe(t *testing.T) {
	g := impl.NewGrowthSubgroupPreregistration(5)
	prereg(t, g, "exp", "region", "north", "priority", 1, 1)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			account := "acct-" + string(rune('a'+i%5))
			_, _ = g.AssignAccount("exp", account, "region", []string{"north"})
			_, _ = g.EvaluateSubgroup("exp", "region", "north", 10+i, "increase")
			_, _ = g.MarkExploratory("exp", "dim", "value", i, "up")
			_, _ = g.ReportFindings("exp")
			_, _ = g.Snapshot()
		}(i)
	}
	wg.Wait()

	for accountIndex := 0; accountIndex < 5; accountIndex++ {
		account := "acct-" + string(rune('a'+accountIndex))
		rows := 0
		for _, a := range g.Assignments("exp") {
			if a.AccountID == account {
				rows++
			}
		}
		if rows != 1 {
			t.Fatalf("account %s has %d grouping rows, want 1", account, rows)
		}
	}
}
