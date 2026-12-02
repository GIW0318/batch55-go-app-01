package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-success-09"
)

var milestoneTestNow = time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC)

func newMilestoneModule(maxMilestones int) *impl.SuccessPlanMilestone {
	m := impl.NewSuccessPlanMilestone(impl.PlanConfig{MaxMilestones: maxMilestones})
	m.SetNow(milestoneTestNow)
	return m
}

func milestoneSpec(milestoneID string, dependsOn []string, target int64) impl.MilestoneSpec {
	return impl.MilestoneSpec{
		MilestoneID:   milestoneID,
		DependsOn:     dependsOn,
		TargetValue:   target,
		EvidenceStart: milestoneTestNow,
		EvidenceEnd:   milestoneTestNow.Add(24 * time.Hour),
		PlannedAt:     milestoneTestNow.Add(10 * 24 * time.Hour),
	}
}

func mustCreatePlan(t *testing.T, m *impl.SuccessPlanMilestone, planID, accountID string) impl.Plan {
	t.Helper()
	plan, err := m.CreatePlan(planID, accountID)
	if err != nil {
		t.Fatalf("CreatePlan(%q) failed: %v", planID, err)
	}
	return plan
}

func mustAddMilestone(t *testing.T, m *impl.SuccessPlanMilestone, planID string, spec impl.MilestoneSpec) impl.Milestone {
	t.Helper()
	milestone, err := m.AddMilestone(planID, spec)
	if err != nil {
		t.Fatalf("AddMilestone(%q, %q) failed: %v", planID, spec.MilestoneID, err)
	}
	return milestone
}

func mustActivate(t *testing.T, m *impl.SuccessPlanMilestone, planID string) impl.Plan {
	t.Helper()
	plan, err := m.ActivatePlan(planID)
	if err != nil {
		t.Fatalf("ActivatePlan(%q) failed: %v", planID, err)
	}
	return plan
}

func mustSubmitEvidence(t *testing.T, m *impl.SuccessPlanMilestone, planID, milestoneID string, value int64, at time.Time) impl.Milestone {
	t.Helper()
	milestone, err := m.SubmitEvidence(planID, milestoneID, impl.Evidence{Value: value, At: at})
	if err != nil {
		t.Fatalf("SubmitEvidence(%q, %q) failed: %v", planID, milestoneID, err)
	}
	return milestone
}

func mustAdvance(t *testing.T, m *impl.SuccessPlanMilestone, planID, milestoneID string) impl.Milestone {
	t.Helper()
	milestone, err := m.AdvanceMilestone(planID, milestoneID)
	if err != nil {
		t.Fatalf("AdvanceMilestone(%q, %q) failed: %v", planID, milestoneID, err)
	}
	return milestone
}

func completeMilestone(t *testing.T, m *impl.SuccessPlanMilestone, planID, milestoneID string, value int64) {
	t.Helper()
	mustSubmitEvidence(t, m, planID, milestoneID, value, milestoneTestNow.Add(time.Hour))
	mustAdvance(t, m, planID, milestoneID)
	if _, err := m.ConfirmMilestone(planID, milestoneID, true, "customer accepted"); err != nil {
		t.Fatalf("ConfirmMilestone(%q, %q) failed: %v", planID, milestoneID, err)
	}
}

func milestoneState(t *testing.T, m *impl.SuccessPlanMilestone, planID, milestoneID string) impl.Milestone {
	t.Helper()
	state, ok := m.MilestoneState(planID, milestoneID)
	if !ok {
		t.Fatalf("MilestoneState(%q, %q) not found", planID, milestoneID)
	}
	return state
}

func TestCreatePlanAndMilestoneValidation(t *testing.T) {
	m := newMilestoneModule(12)
	plan := mustCreatePlan(t, m, "plan-1", "account-1")
	if plan.State != impl.PlanDraft || plan.BaselineVersion != 0 || plan.BaselineID != "" {
		t.Fatalf("created plan = %+v, want empty draft", plan)
	}
	if _, err := m.CreatePlan("plan-1", "account-2"); !errors.Is(err, impl.ErrPlanExists) {
		t.Fatalf("duplicate plan error = %v, want ErrPlanExists", err)
	}
	if _, err := m.CreatePlan("  ", "account-2"); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("blank plan error = %v, want ErrInvalidPlan", err)
	}
	first := mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))
	if first.Status != impl.MilestoneNotStarted || first.PlanID != "plan-1" {
		t.Fatalf("first milestone = %+v, want not started on plan-1", first)
	}
	if _, err := m.AddMilestone("plan-1", milestoneSpec("m1", nil, 200)); !errors.Is(err, impl.ErrMilestoneExists) {
		t.Fatalf("duplicate milestone error = %v, want ErrMilestoneExists", err)
	}
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m2", []string{"m1"}, 200))
	if _, err := m.AddMilestone("plan-1", milestoneSpec("m3", []string{"missing"}, 10)); !errors.Is(err, impl.ErrInvalidMilestone) {
		t.Fatalf("unknown dependency error = %v, want ErrInvalidMilestone", err)
	}
	if _, err := m.AddMilestone("plan-1", milestoneSpec("m4", []string{"m4"}, 10)); !errors.Is(err, impl.ErrInvalidMilestone) {
		t.Fatalf("self dependency error = %v, want ErrInvalidMilestone", err)
	}
	brokenWindow := milestoneSpec("m5", nil, 10)
	brokenWindow.EvidenceStart = brokenWindow.EvidenceEnd
	if _, err := m.AddMilestone("plan-1", brokenWindow); !errors.Is(err, impl.ErrInvalidMilestone) {
		t.Fatalf("broken evidence window error = %v, want ErrInvalidMilestone", err)
	}
	if _, err := m.AddMilestone("plan-9", milestoneSpec("m1", nil, 10)); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("add to unknown plan error = %v, want ErrPlanNotFound", err)
	}
}

func TestMilestoneLimit(t *testing.T) {
	m := newMilestoneModule(2)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 10))
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m2", nil, 10))
	if _, err := m.AddMilestone("plan-1", milestoneSpec("m3", nil, 10)); !errors.Is(err, impl.ErrMilestoneLimit) {
		t.Fatalf("third milestone error = %v, want ErrMilestoneLimit", err)
	}
	if milestones := m.Milestones("plan-1"); len(milestones) != 2 {
		t.Fatalf("milestone count = %d, want 2", len(milestones))
	}
}

func TestActivatePlanCreatesBaseline(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m2", []string{"m1"}, 200))

	plan := mustActivate(t, m, "plan-1")
	if plan.State != impl.PlanActive || plan.BaselineVersion != 1 || plan.BaselineID == "" {
		t.Fatalf("activated plan = %+v, want active baseline 1", plan)
	}
	baseline, ok := m.Baseline("plan-1")
	if !ok || baseline.Version != 1 || baseline.ReadOnly || len(baseline.MilestoneIDs) != 2 {
		t.Fatalf("current baseline = %+v ok=%v, want version 1 with two milestones", baseline, ok)
	}
	for _, milestoneID := range []string{"m1", "m2"} {
		if state := milestoneState(t, m, "plan-1", milestoneID); state.Status != impl.MilestoneInProgress {
			t.Fatalf("milestone %s status = %q, want in_progress", milestoneID, state.Status)
		}
	}
	if _, err := m.ActivatePlan("plan-1"); !errors.Is(err, impl.ErrPlanState) {
		t.Fatalf("second activation error = %v, want ErrPlanState", err)
	}
	mustCreatePlan(t, m, "plan-empty", "account-2")
	if _, err := m.ActivatePlan("plan-empty"); !errors.Is(err, impl.ErrPlanState) {
		t.Fatalf("activation without milestones error = %v, want ErrPlanState", err)
	}
}

func TestAdvanceRequiresDependencies(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m2", []string{"m1"}, 100))
	mustActivate(t, m, "plan-1")
	mustSubmitEvidence(t, m, "plan-1", "m2", 150, milestoneTestNow.Add(time.Hour))

	if _, err := m.AdvanceMilestone("plan-1", "m2"); !errors.Is(err, impl.ErrDependencyPending) {
		t.Fatalf("advance before dependency error = %v, want ErrDependencyPending", err)
	}
	if state := milestoneState(t, m, "plan-1", "m2"); state.Status != impl.MilestoneInProgress {
		t.Fatalf("m2 status = %q, want in_progress", state.Status)
	}

	completeMilestone(t, m, "plan-1", "m1", 150)
	advanced := mustAdvance(t, m, "plan-1", "m2")
	if advanced.Status != impl.MilestoneAwaitingConfirmation {
		t.Fatalf("m2 after dependency completion = %q, want awaiting confirmation", advanced.Status)
	}
	if state := milestoneState(t, m, "plan-1", "m1"); state.Status != impl.MilestoneAchieved {
		t.Fatalf("m1 status = %q, want achieved", state.Status)
	}
}

func TestEvidenceInsufficientKeepsInProgress(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))
	mustActivate(t, m, "plan-1")

	outside := mustSubmitEvidence(t, m, "plan-1", "m1", 200, milestoneTestNow.Add(-time.Hour))
	if outside.EvidenceValid {
		t.Fatalf("out-of-window evidence marked valid: %+v", outside)
	}
	if _, err := m.AdvanceMilestone("plan-1", "m1"); !errors.Is(err, impl.ErrEvidenceInsufficient) {
		t.Fatalf("advance with out-of-window evidence error = %v, want ErrEvidenceInsufficient", err)
	}
	if state := milestoneState(t, m, "plan-1", "m1"); state.Status != impl.MilestoneInProgress {
		t.Fatalf("status after out-of-window evidence = %q, want in_progress", state.Status)
	}

	low := mustSubmitEvidence(t, m, "plan-1", "m1", 50, milestoneTestNow.Add(time.Hour))
	if !low.EvidenceValid {
		t.Fatalf("in-window evidence marked invalid: %+v", low)
	}
	if _, err := m.AdvanceMilestone("plan-1", "m1"); !errors.Is(err, impl.ErrEvidenceInsufficient) {
		t.Fatalf("advance below target error = %v, want ErrEvidenceInsufficient", err)
	}
	if state := milestoneState(t, m, "plan-1", "m1"); state.Status != impl.MilestoneInProgress {
		t.Fatalf("status after low evidence = %q, want in_progress", state.Status)
	}

	mustSubmitEvidence(t, m, "plan-1", "m1", 100, milestoneTestNow.Add(2*time.Hour))
	advanced := mustAdvance(t, m, "plan-1", "m1")
	if advanced.Status != impl.MilestoneAwaitingConfirmation || advanced.EvidenceValue != 100 {
		t.Fatalf("advance at target = %+v, want awaiting with evidence 100", advanced)
	}
}

func TestEvidenceWindowBoundariesAreInclusive(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m2", nil, 100))
	mustActivate(t, m, "plan-1")

	mustSubmitEvidence(t, m, "plan-1", "m1", 100, milestoneTestNow)
	start := mustAdvance(t, m, "plan-1", "m1")
	if start.Status != impl.MilestoneAwaitingConfirmation {
		t.Fatalf("evidence at window start = %+v, want awaiting", start)
	}
	mustSubmitEvidence(t, m, "plan-1", "m2", 100, milestoneTestNow.Add(24*time.Hour))
	end := mustAdvance(t, m, "plan-1", "m2")
	if end.Status != impl.MilestoneAwaitingConfirmation {
		t.Fatalf("evidence at window end = %+v, want awaiting", end)
	}
	if !end.EvidenceValid {
		t.Fatalf("evidence at window end marked invalid: %+v", end)
	}
}

func TestAdvanceMovesToAwaitingThenAchieved(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))
	mustActivate(t, m, "plan-1")
	mustSubmitEvidence(t, m, "plan-1", "m1", 150, milestoneTestNow.Add(time.Hour))
	advanced := mustAdvance(t, m, "plan-1", "m1")
	if advanced.Status != impl.MilestoneAwaitingConfirmation || advanced.Confirmed {
		t.Fatalf("advanced milestone = %+v, want awaiting and unconfirmed", advanced)
	}
	if _, err := m.AdvanceMilestone("plan-1", "m1"); !errors.Is(err, impl.ErrStateConflict) {
		t.Fatalf("second advance error = %v, want ErrStateConflict", err)
	}

	confirmed, err := m.ConfirmMilestone("plan-1", "m1", true, "accepted by customer")
	if err != nil {
		t.Fatalf("ConfirmMilestone failed: %v", err)
	}
	if confirmed.Status != impl.MilestoneAchieved || !confirmed.Confirmed {
		t.Fatalf("confirmed milestone = %+v, want achieved and confirmed", confirmed)
	}
	if confirmed.ConfirmationNote != "accepted by customer" {
		t.Fatalf("confirmation note = %q, want stored note", confirmed.ConfirmationNote)
	}
	if _, err := m.ConfirmMilestone("plan-1", "m1", true, "again"); !errors.Is(err, impl.ErrAlreadyAchieved) {
		t.Fatalf("second confirmation error = %v, want ErrAlreadyAchieved", err)
	}
	if _, err := m.AdvanceMilestone("plan-1", "m1"); !errors.Is(err, impl.ErrAlreadyAchieved) {
		t.Fatalf("advance achieved error = %v, want ErrAlreadyAchieved", err)
	}
}

func TestConfirmRequiresAwaitingState(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))
	mustActivate(t, m, "plan-1")

	if _, err := m.ConfirmMilestone("plan-1", "m1", true, "premature"); !errors.Is(err, impl.ErrStateConflict) {
		t.Fatalf("confirm in progress error = %v, want ErrStateConflict", err)
	}
	if state := milestoneState(t, m, "plan-1", "m1"); state.Status != impl.MilestoneInProgress || state.Confirmed {
		t.Fatalf("milestone after rejected confirmation = %+v, want unchanged in progress", state)
	}
	if _, err := m.ConfirmMilestone("plan-1", "missing", true, "x"); !errors.Is(err, impl.ErrMilestoneNotFound) {
		t.Fatalf("confirm missing milestone error = %v, want ErrMilestoneNotFound", err)
	}
	if _, err := m.ConfirmMilestone("plan-9", "m1", true, "x"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("confirm missing plan error = %v, want ErrPlanNotFound", err)
	}
}

func TestSlipRebasesTargetAndKeepsAchievedMilestone(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	first := milestoneSpec("m1", nil, 100)
	first.PlannedAt = milestoneTestNow
	second := milestoneSpec("m2", []string{"m1"}, 100)
	second.PlannedAt = milestoneTestNow.Add(10 * 24 * time.Hour)
	mustAddMilestone(t, m, "plan-1", first)
	mustAddMilestone(t, m, "plan-1", second)
	mustActivate(t, m, "plan-1")
	completeMilestone(t, m, "plan-1", "m1", 100)

	slipped, err := m.SlipMilestone("plan-1", "m2", 2)
	if err != nil {
		t.Fatalf("SlipMilestone failed: %v", err)
	}
	if slipped.SlipDays != 2 {
		t.Fatalf("slipped milestone slip days = %d, want 2", slipped.SlipDays)
	}
	if want := milestoneTestNow.Add(12 * 24 * time.Hour); !slipped.PlannedAt.Equal(want) {
		t.Fatalf("slipped milestone planned at = %v, want %v", slipped.PlannedAt, want)
	}
	if slipped.Status != impl.MilestoneInProgress {
		t.Fatalf("slipped milestone status = %q, want in_progress", slipped.Status)
	}
	m1 := milestoneState(t, m, "plan-1", "m1")
	if m1.Status != impl.MilestoneAchieved || !m1.PlannedAt.Equal(milestoneTestNow) {
		t.Fatalf("achieved m1 after slip = %+v, want achieved and unchanged", m1)
	}
	if _, err := m.SlipMilestone("plan-1", "m1", 1); !errors.Is(err, impl.ErrAlreadyAchieved) {
		t.Fatalf("slip achieved milestone error = %v, want ErrAlreadyAchieved", err)
	}
}

func TestSlipRejectsAchievedAwaitingAndBadDays(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m2", nil, 100))
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m3", nil, 100))
	mustActivate(t, m, "plan-1")
	completeMilestone(t, m, "plan-1", "m1", 100)
	mustSubmitEvidence(t, m, "plan-1", "m2", 100, milestoneTestNow.Add(time.Hour))
	mustAdvance(t, m, "plan-1", "m2")

	if _, err := m.SlipMilestone("plan-1", "m1", 1); !errors.Is(err, impl.ErrAlreadyAchieved) {
		t.Fatalf("slip achieved error = %v, want ErrAlreadyAchieved", err)
	}
	if _, err := m.SlipMilestone("plan-1", "m2", 1); !errors.Is(err, impl.ErrStateConflict) {
		t.Fatalf("slip awaiting error = %v, want ErrStateConflict", err)
	}
	for _, days := range []int{0, -1} {
		if _, err := m.SlipMilestone("plan-1", "m3", days); !errors.Is(err, impl.ErrInvalidMilestone) {
			t.Fatalf("slip with %d days error = %v, want ErrInvalidMilestone", days, err)
		}
	}
	m3 := milestoneState(t, m, "plan-1", "m3")
	if !m3.PlannedAt.Equal(milestoneTestNow.Add(10 * 24 * time.Hour)) {
		t.Fatalf("m3 planned at after rejected slips = %v, want unchanged", m3.PlannedAt)
	}
}

func TestRebaselineCreatesNewVersionAndFreezesOld(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m2", []string{"m1"}, 100))
	mustActivate(t, m, "plan-1")
	completeMilestone(t, m, "plan-1", "m1", 100)
	first, ok := m.Baseline("plan-1")
	if !ok {
		t.Fatal("no baseline before rebaseline")
	}

	plan, err := m.RebaselinePlan("plan-1", "scope expanded")
	if err != nil {
		t.Fatalf("RebaselinePlan failed: %v", err)
	}
	if plan.BaselineVersion != 2 || plan.BaselineID == first.BaselineID {
		t.Fatalf("rebaselined plan = %+v, want new version 2 and new id", plan)
	}
	baselines := m.Baselines("plan-1")
	if len(baselines) != 2 {
		t.Fatalf("baseline count = %d, want 2", len(baselines))
	}
	if !baselines[0].ReadOnly || baselines[1].ReadOnly {
		t.Fatalf("baseline read-only flags = %v/%v, want old frozen and new current",
			baselines[0].ReadOnly, baselines[1].ReadOnly)
	}
	current, ok := m.Baseline("plan-1")
	if !ok || current.BaselineID != plan.BaselineID || current.Version != 2 {
		t.Fatalf("current baseline = %+v ok=%v, want version 2", current, ok)
	}
	if state := milestoneState(t, m, "plan-1", "m1"); state.Status != impl.MilestoneAchieved {
		t.Fatalf("achieved milestone after rebaseline = %q, want achieved", state.Status)
	}
}

func TestRebaselineRequiresActivePlan(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))

	if _, err := m.RebaselinePlan("plan-1", "not active"); !errors.Is(err, impl.ErrPlanState) {
		t.Fatalf("draft rebaseline error = %v, want ErrPlanState", err)
	}
	if _, err := m.RebaselinePlan("plan-9", "missing"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("unknown plan rebaseline error = %v, want ErrPlanNotFound", err)
	}
}

func TestSnapshotPlanReportsEvidenceAndBaseline(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))
	mustActivate(t, m, "plan-1")
	mustSubmitEvidence(t, m, "plan-1", "m1", 120, milestoneTestNow.Add(2*time.Hour))
	mustAdvance(t, m, "plan-1", "m1")

	snapshot, err := m.SnapshotPlan("plan-1")
	if err != nil {
		t.Fatalf("SnapshotPlan failed: %v", err)
	}
	if snapshot.Plan.State != impl.PlanActive || snapshot.Plan.BaselineVersion != 1 {
		t.Fatalf("snapshot plan = %+v, want active baseline 1", snapshot.Plan)
	}
	if snapshot.Baseline.Version != 1 || snapshot.Baseline.ReadOnly {
		t.Fatalf("snapshot baseline = %+v, want current version 1", snapshot.Baseline)
	}
	if len(snapshot.Milestones) != 1 {
		t.Fatalf("snapshot milestones = %d, want 1", len(snapshot.Milestones))
	}
	item := snapshot.Milestones[0]
	if item.Status != impl.MilestoneAwaitingConfirmation || item.EvidenceValue != 120 || !item.EvidenceValid {
		t.Fatalf("snapshot milestone = %+v, want awaiting with evidence 120", item)
	}
	if item.Confirmed {
		t.Fatal("snapshot milestone confirmed before customer decision")
	}
	if len(snapshot.Baselines) != 1 {
		t.Fatalf("snapshot baselines = %d, want 1", len(snapshot.Baselines))
	}
}

func TestSnapshotRestoreAndMalformedPayload(t *testing.T) {
	m := newMilestoneModule(12)
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 100))
	mustActivate(t, m, "plan-1")
	completeMilestone(t, m, "plan-1", "m1", 100)
	mustCreatePlan(t, m, "plan-2", "account-2")
	mustAddMilestone(t, m, "plan-2", milestoneSpec("n1", nil, 50))
	mustActivate(t, m, "plan-2")
	mustSubmitEvidence(t, m, "plan-2", "n1", 60, milestoneTestNow.Add(time.Hour))
	mustAdvance(t, m, "plan-2", "n1")
	if _, err := m.RebaselinePlan("plan-1", "second baseline"); err != nil {
		t.Fatalf("RebaselinePlan failed: %v", err)
	}

	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMilestoneModule(12)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	plan, ok := restored.PlanState("plan-1")
	if !ok || plan.BaselineVersion != 2 || plan.State != impl.PlanActive {
		t.Fatalf("restored plan-1 = %+v ok=%v, want active baseline 2", plan, ok)
	}
	baselines := restored.Baselines("plan-1")
	if len(baselines) != 2 || !baselines[0].ReadOnly {
		t.Fatalf("restored baselines = %+v, want old baseline frozen", baselines)
	}
	state := milestoneState(t, restored, "plan-2", "n1")
	if state.Status != impl.MilestoneAwaitingConfirmation || state.EvidenceValue != 60 {
		t.Fatalf("restored milestone = %+v, want awaiting with evidence 60", state)
	}
	if err := restored.Restore([]byte(`{"plans":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if plan, ok := restored.PlanState("plan-1"); !ok || plan.BaselineVersion != 2 {
		t.Fatalf("plan after malformed restore = %+v ok=%v, want unchanged", plan, ok)
	}
}

func TestUnknownPlanAndMilestoneLookups(t *testing.T) {
	m := newMilestoneModule(12)
	if _, ok := m.PlanState("plan-9"); ok {
		t.Fatal("unknown plan reported as present")
	}
	if milestones := m.Milestones("plan-9"); milestones != nil {
		t.Fatalf("unknown plan milestones = %v, want nil", milestones)
	}
	if _, ok := m.MilestoneState("plan-9", "m1"); ok {
		t.Fatal("unknown milestone reported as present")
	}
	if _, ok := m.Baseline("plan-9"); ok {
		t.Fatal("unknown plan baseline reported as present")
	}
	if _, err := m.SubmitEvidence("plan-9", "m1", impl.Evidence{Value: 1, At: milestoneTestNow}); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("submit to unknown plan error = %v, want ErrPlanNotFound", err)
	}
	if _, err := m.AdvanceMilestone("plan-9", "m1"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("advance unknown plan error = %v, want ErrPlanNotFound", err)
	}
	mustCreatePlan(t, m, "plan-1", "account-1")
	mustAddMilestone(t, m, "plan-1", milestoneSpec("m1", nil, 10))
	if _, err := m.SubmitEvidence("plan-1", "missing", impl.Evidence{Value: 1, At: milestoneTestNow}); !errors.Is(err, impl.ErrMilestoneNotFound) {
		t.Fatalf("submit to unknown milestone error = %v, want ErrMilestoneNotFound", err)
	}
	if _, err := m.AdvanceMilestone("plan-1", "missing"); !errors.Is(err, impl.ErrMilestoneNotFound) {
		t.Fatalf("advance unknown milestone error = %v, want ErrMilestoneNotFound", err)
	}
}
