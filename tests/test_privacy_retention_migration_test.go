package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-privacy-07"
)

var (
	policyPublishedAt = time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	objectCreatedAt   = time.Date(2025, 1, 31, 12, 0, 0, 0, time.UTC)
)

func policyRulesV1() []impl.RetentionRule {
	return []impl.RetentionRule{
		{Class: "billing", RetentionMonths: 36, Basis: impl.BasisCreated},
		{Class: "content", RetentionMonths: 24, Basis: impl.BasisCreated},
	}
}

func policyRulesV2() []impl.RetentionRule {
	return []impl.RetentionRule{
		{Class: "billing", RetentionMonths: 24, Basis: impl.BasisCreated},
		{Class: "content", RetentionMonths: 24, Basis: impl.BasisCreated},
	}
}

func policyRulesV3() []impl.RetentionRule {
	return []impl.RetentionRule{
		{Class: "billing", RetentionMonths: 24, Basis: impl.BasisCreated},
		{Class: "content", RetentionMonths: 12, Basis: impl.BasisCreated},
	}
}

func newPrivacyModule(t *testing.T, versions int) *impl.PrivacyRetentionMigration {
	t.Helper()
	m := impl.NewPrivacyRetentionMigration()
	rules := [][]impl.RetentionRule{policyRulesV1(), policyRulesV2(), policyRulesV3()}
	for i := 0; i < versions; i++ {
		if err := m.PublishPolicy(i+1, rules[i], policyPublishedAt.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatalf("PublishPolicy(%d) failed: %v", i+1, err)
		}
	}
	return m
}

func addPrivacyObject(t *testing.T, m *impl.PrivacyRetentionMigration, id, class string, created time.Time, hold bool) {
	t.Helper()
	err := m.AddObject(impl.DataObject{
		ID:        id,
		Class:     class,
		CreatedAt: created,
		LegalHold: hold,
	})
	if err != nil {
		t.Fatalf("AddObject(%s) failed: %v", id, err)
	}
}

func makePlan(t *testing.T, m *impl.PrivacyRetentionMigration, from, to int) string {
	t.Helper()
	planID, err := m.CreatePlan(from, to, policyPublishedAt.Add(time.Hour))
	if err != nil {
		t.Fatalf("CreatePlan(%d,%d) failed: %v", from, to, err)
	}
	if planID == "" {
		t.Fatal("CreatePlan returned an empty identifier")
	}
	if err := m.FreezePlan(planID, policyPublishedAt.Add(2*time.Hour)); err != nil {
		t.Fatalf("FreezePlan(%s) failed: %v", planID, err)
	}
	if err := m.StartPlan(planID); err != nil {
		t.Fatalf("StartPlan(%s) failed: %v", planID, err)
	}
	return planID
}

func planInfo(t *testing.T, m *impl.PrivacyRetentionMigration, planID string) impl.MigrationPlan {
	t.Helper()
	plan, ok := m.PlanInfo(planID)
	if !ok {
		t.Fatalf("PlanInfo(%s) not found", planID)
	}
	return plan
}

func TestPublishPolicyAndLatest(t *testing.T) {
	m := impl.NewPrivacyRetentionMigration()
	if err := m.PublishPolicy(1, policyRulesV1(), policyPublishedAt); err != nil {
		t.Fatalf("PublishPolicy(1) failed: %v", err)
	}
	latest, ok := m.LatestPolicy()
	if !ok || latest.Version != 1 || latest.State != impl.PolicyStatePublished {
		t.Fatalf("latest policy = %+v ok=%v, want version 1 published", latest, ok)
	}
	if len(latest.Rules) != 2 || latest.Rules[0].Class != "billing" || latest.Rules[0].RetentionMonths != 36 {
		t.Fatalf("latest rules = %+v, want the published billing and content rules", latest.Rules)
	}
	if got := m.Generation(); got != 1 {
		t.Fatalf("Generation = %d, want 1", got)
	}
}

func TestPublishPolicyOrderAndSupersede(t *testing.T) {
	m := newPrivacyModule(t, 2)
	first, ok := m.Policy(1)
	if !ok {
		t.Fatal("Policy(1) not found")
	}
	if first.State != impl.PolicyStateSuperseded {
		t.Fatalf("policy 1 state = %q, want superseded", first.State)
	}
	latest, ok := m.LatestPolicy()
	if !ok || latest.Version != 2 {
		t.Fatalf("latest policy = %+v ok=%v, want version 2", latest, ok)
	}
	if err := m.PublishPolicy(1, policyRulesV1(), policyPublishedAt); !errors.Is(err, impl.ErrVersionExists) {
		t.Fatalf("republish version 1 error = %v, want ErrVersionExists", err)
	}
	if err := m.PublishPolicy(0, policyRulesV1(), policyPublishedAt); !errors.Is(err, impl.ErrVersionOrder) {
		t.Fatalf("publish version 0 error = %v, want ErrVersionOrder", err)
	}
	if err := m.PublishPolicy(3, []impl.RetentionRule{{Class: "billing", RetentionMonths: 0, Basis: impl.BasisCreated}}, policyPublishedAt); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("publish zero retention error = %v, want ErrInvalidRule", err)
	}
	if latest, _ := m.LatestPolicy(); latest.Version != 2 {
		t.Fatalf("latest policy after rejected publishes = %d, want 2", latest.Version)
	}
}

func TestAddObjectComputesExpiry(t *testing.T) {
	m := newPrivacyModule(t, 1)
	addPrivacyObject(t, m, "obj-a", "billing", objectCreatedAt, false)

	state, ok := m.ObjectState("obj-a")
	if !ok {
		t.Fatal("ObjectState(obj-a) not found")
	}
	if state.PolicyVersion != 1 {
		t.Fatalf("object policy version = %d, want 1", state.PolicyVersion)
	}
	want := objectCreatedAt.AddDate(0, 36, 0)
	if !state.Expiry.Equal(want) {
		t.Fatalf("object expiry = %v, want %v", state.Expiry, want)
	}
	if err := m.AddObject(impl.DataObject{ID: "obj-a", Class: "billing", CreatedAt: objectCreatedAt}); !errors.Is(err, impl.ErrObjectExists) {
		t.Fatalf("duplicate object error = %v, want ErrObjectExists", err)
	}
	if err := m.AddObject(impl.DataObject{ID: "obj-x", Class: "unknown", CreatedAt: objectCreatedAt}); !errors.Is(err, impl.ErrObjectUnknownClass) {
		t.Fatalf("unknown class error = %v, want ErrObjectUnknownClass", err)
	}
}

func TestDiffOnlyChangedClasses(t *testing.T) {
	m := newPrivacyModule(t, 2)
	diff, err := m.Diff(1, 2)
	if err != nil {
		t.Fatalf("Diff(1,2) failed: %v", err)
	}
	if len(diff) != 2 {
		t.Fatalf("Diff(1,2) returned %d classes, want 2", len(diff))
	}
	byClass := make(map[string]impl.ClassDiff, len(diff))
	for _, item := range diff {
		byClass[item.Class] = item
	}
	billing, ok := byClass["billing"]
	if !ok || !billing.Changed || billing.OldMonths != 36 || billing.NewMonths != 24 {
		t.Fatalf("billing diff = %+v ok=%v, want changed 36 to 24", billing, ok)
	}
	content, ok := byClass["content"]
	if !ok || content.Changed || content.OldMonths != 24 || content.NewMonths != 24 {
		t.Fatalf("content diff = %+v ok=%v, want unchanged at 24", content, ok)
	}
}

func TestPlanMembersOnlyChangedExpiry(t *testing.T) {
	m := newPrivacyModule(t, 1)
	addPrivacyObject(t, m, "obj-a1", "billing", objectCreatedAt, false)
	addPrivacyObject(t, m, "obj-a2", "billing", objectCreatedAt.AddDate(0, 2, 0), false)
	addPrivacyObject(t, m, "obj-b1", "content", objectCreatedAt, false)
	if err := m.PublishPolicy(2, policyRulesV2(), policyPublishedAt.Add(time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(2) failed: %v", err)
	}

	planID, err := m.CreatePlan(1, 2, policyPublishedAt.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("CreatePlan(1,2) failed: %v", err)
	}
	plan := planInfo(t, m, planID)
	if plan.State != impl.PlanStateDraft {
		t.Fatalf("new plan state = %q, want draft", plan.State)
	}
	if len(plan.Members) != 2 || plan.Members[0] != "obj-a1" || plan.Members[1] != "obj-a2" {
		t.Fatalf("plan members = %v, want [obj-a1 obj-a2]", plan.Members)
	}
	if plan.FromVersion != 1 || plan.ToVersion != 2 {
		t.Fatalf("plan versions = %d to %d, want 1 to 2", plan.FromVersion, plan.ToVersion)
	}
}

func TestFreezeLocksPlanMembers(t *testing.T) {
	m := newPrivacyModule(t, 1)
	addPrivacyObject(t, m, "obj-a1", "billing", objectCreatedAt, false)
	addPrivacyObject(t, m, "obj-b1", "content", objectCreatedAt, false)
	if err := m.PublishPolicy(2, policyRulesV2(), policyPublishedAt.Add(time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(2) failed: %v", err)
	}
	planID, err := m.CreatePlan(1, 2, policyPublishedAt.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("CreatePlan failed: %v", err)
	}
	if err := m.FreezePlan(planID, policyPublishedAt.Add(3*time.Hour)); err != nil {
		t.Fatalf("FreezePlan failed: %v", err)
	}
	plan := planInfo(t, m, planID)
	if plan.State != impl.PlanStateFrozen || len(plan.Members) != 1 || plan.Members[0] != "obj-a1" {
		t.Fatalf("frozen plan = %+v, want frozen with obj-a1 only", plan)
	}
	if err := m.AddMember(planID, "obj-b1"); !errors.Is(err, impl.ErrPlanFrozen) {
		t.Fatalf("AddMember after freeze error = %v, want ErrPlanFrozen", err)
	}
	if err := m.FreezePlan(planID, policyPublishedAt.Add(4*time.Hour)); !errors.Is(err, impl.ErrPlanNotDraft) {
		t.Fatalf("second FreezePlan error = %v, want ErrPlanNotDraft", err)
	}
	if members := planInfo(t, m, planID).Members; len(members) != 1 {
		t.Fatalf("members after rejected add = %v, want unchanged", members)
	}
}

func TestExecutePlanMigratesMembers(t *testing.T) {
	m := newPrivacyModule(t, 1)
	addPrivacyObject(t, m, "obj-a1", "billing", objectCreatedAt, false)
	addPrivacyObject(t, m, "obj-b1", "content", objectCreatedAt, false)
	if err := m.PublishPolicy(2, policyRulesV2(), policyPublishedAt.Add(time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(2) failed: %v", err)
	}
	planID := makePlan(t, m, 1, 2)
	if state := planInfo(t, m, planID).State; state != impl.PlanStateExecuting {
		t.Fatalf("started plan state = %q, want executing", state)
	}

	result, err := m.ExecutePlan(planID, policyPublishedAt.Add(5*time.Hour))
	if err != nil {
		t.Fatalf("ExecutePlan failed: %v", err)
	}
	if result.Migrated != 1 || result.Skipped != 0 || result.State != impl.PlanStateCompleted {
		t.Fatalf("execution result = %+v, want one migrated, no skipped, completed", result)
	}
	migrated, ok := m.ObjectState("obj-a1")
	if !ok || migrated.PolicyVersion != 2 {
		t.Fatalf("migrated object = %+v ok=%v, want policy version 2", migrated, ok)
	}
	if want := objectCreatedAt.AddDate(0, 24, 0); !migrated.Expiry.Equal(want) {
		t.Fatalf("migrated expiry = %v, want %v", migrated.Expiry, want)
	}
	untouched, ok := m.ObjectState("obj-b1")
	if !ok || untouched.PolicyVersion != 1 || !untouched.Expiry.Equal(objectCreatedAt.AddDate(0, 24, 0)) {
		t.Fatalf("unchanged object = %+v ok=%v, want still on policy 1", untouched, ok)
	}
	plan := planInfo(t, m, planID)
	if plan.State != impl.PlanStateCompleted || len(plan.Migrated) != 1 || plan.Migrated[0] != "obj-a1" {
		t.Fatalf("completed plan = %+v, want completed with obj-a1 migrated", plan)
	}
}

func TestExecuteSkipsLegalHoldObjects(t *testing.T) {
	m := newPrivacyModule(t, 1)
	addPrivacyObject(t, m, "obj-a1", "billing", objectCreatedAt, true)
	addPrivacyObject(t, m, "obj-a2", "billing", objectCreatedAt.AddDate(0, 1, 0), false)
	if err := m.PublishPolicy(2, policyRulesV2(), policyPublishedAt.Add(time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(2) failed: %v", err)
	}
	planID := makePlan(t, m, 1, 2)

	result, err := m.ExecutePlan(planID, policyPublishedAt.Add(5*time.Hour))
	if err != nil {
		t.Fatalf("ExecutePlan failed: %v", err)
	}
	if result.Migrated != 1 || result.Skipped != 1 {
		t.Fatalf("execution result = %+v, want one migrated and one skipped", result)
	}
	held, ok := m.ObjectState("obj-a1")
	if !ok || !held.LegalHold || held.PolicyVersion != 1 {
		t.Fatalf("held object = %+v ok=%v, want legal hold on policy 1", held, ok)
	}
	if want := objectCreatedAt.AddDate(0, 36, 0); !held.Expiry.Equal(want) {
		t.Fatalf("held expiry = %v, want original %v", held.Expiry, want)
	}
	moved, ok := m.ObjectState("obj-a2")
	if !ok || moved.PolicyVersion != 2 {
		t.Fatalf("non-held object = %+v ok=%v, want policy 2", moved, ok)
	}
	plan := planInfo(t, m, planID)
	if len(plan.Skipped) != 1 || plan.Skipped[0] != "obj-a1" {
		t.Fatalf("plan skipped = %v, want [obj-a1]", plan.Skipped)
	}
}

func TestExecutePlanStateGuards(t *testing.T) {
	m := newPrivacyModule(t, 1)
	addPrivacyObject(t, m, "obj-a1", "billing", objectCreatedAt, false)
	if err := m.PublishPolicy(2, policyRulesV2(), policyPublishedAt.Add(time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(2) failed: %v", err)
	}
	planID, err := m.CreatePlan(1, 2, policyPublishedAt.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("CreatePlan failed: %v", err)
	}
	if _, err := m.ExecutePlan(planID, policyPublishedAt.Add(3*time.Hour)); !errors.Is(err, impl.ErrPlanNotExecuting) {
		t.Fatalf("execute draft error = %v, want ErrPlanNotExecuting", err)
	}
	if err := m.FreezePlan(planID, policyPublishedAt.Add(3*time.Hour)); err != nil {
		t.Fatalf("FreezePlan failed: %v", err)
	}
	if err := m.StartPlan(planID); err != nil {
		t.Fatalf("StartPlan failed: %v", err)
	}
	if _, err := m.ExecutePlan(planID, policyPublishedAt.Add(4*time.Hour)); err != nil {
		t.Fatalf("ExecutePlan failed: %v", err)
	}
	if _, err := m.ExecutePlan(planID, policyPublishedAt.Add(5*time.Hour)); !errors.Is(err, impl.ErrPlanNotExecuting) {
		t.Fatalf("second execute error = %v, want ErrPlanNotExecuting", err)
	}
}

func TestPublishDuringExecutionMakesPlanReadOnly(t *testing.T) {
	m := newPrivacyModule(t, 1)
	addPrivacyObject(t, m, "obj-a1", "billing", objectCreatedAt, false)
	if err := m.PublishPolicy(2, policyRulesV2(), policyPublishedAt.Add(time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(2) failed: %v", err)
	}
	planID := makePlan(t, m, 1, 2)
	if err := m.PublishPolicy(3, policyRulesV3(), policyPublishedAt.Add(6*time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(3) failed: %v", err)
	}
	if state := planInfo(t, m, planID).State; state != impl.PlanStateReadOnly {
		t.Fatalf("plan state after new policy = %q, want read_only", state)
	}
	if _, err := m.ExecutePlan(planID, policyPublishedAt.Add(7*time.Hour)); !errors.Is(err, impl.ErrPlanReadOnly) {
		t.Fatalf("execute read-only plan error = %v, want ErrPlanReadOnly", err)
	}
	state, ok := m.ObjectState("obj-a1")
	if !ok || state.PolicyVersion != 1 {
		t.Fatalf("object after rejected execution = %+v ok=%v, want policy 1", state, ok)
	}
	if got := m.Generation(); got != 3 {
		t.Fatalf("Generation = %d, want 3", got)
	}
}

func TestReadOnlyPlanRejectsNewMembers(t *testing.T) {
	m := newPrivacyModule(t, 1)
	addPrivacyObject(t, m, "obj-a1", "billing", objectCreatedAt, false)
	addPrivacyObject(t, m, "obj-b1", "content", objectCreatedAt, false)
	if err := m.PublishPolicy(2, policyRulesV2(), policyPublishedAt.Add(time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(2) failed: %v", err)
	}
	planID := makePlan(t, m, 1, 2)
	if err := m.PublishPolicy(3, policyRulesV3(), policyPublishedAt.Add(6*time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(3) failed: %v", err)
	}
	if err := m.AddMember(planID, "obj-b1"); !errors.Is(err, impl.ErrPlanReadOnly) {
		t.Fatalf("AddMember on read-only plan error = %v, want ErrPlanReadOnly", err)
	}
	if members := planInfo(t, m, planID).Members; len(members) != 1 || members[0] != "obj-a1" {
		t.Fatalf("read-only plan members = %v, want unchanged [obj-a1]", members)
	}
	if state, _ := m.ObjectState("obj-b1"); state.PolicyVersion != 1 {
		t.Fatalf("obj-b1 policy version = %d, want still 1", state.PolicyVersion)
	}
}

func TestPlanForNextVersionIncludesChangedClassOnly(t *testing.T) {
	m := newPrivacyModule(t, 2)
	addPrivacyObject(t, m, "obj-a1", "billing", objectCreatedAt, false)
	addPrivacyObject(t, m, "obj-b1", "content", objectCreatedAt, false)
	if err := m.PublishPolicy(3, policyRulesV3(), policyPublishedAt.Add(6*time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(3) failed: %v", err)
	}

	planID, err := m.CreatePlan(2, 3, policyPublishedAt.Add(7*time.Hour))
	if err != nil {
		t.Fatalf("CreatePlan(2,3) failed: %v", err)
	}
	plan := planInfo(t, m, planID)
	if plan.FromVersion != 2 || plan.ToVersion != 3 {
		t.Fatalf("plan versions = %d to %d, want 2 to 3", plan.FromVersion, plan.ToVersion)
	}
	if len(plan.Members) != 1 || plan.Members[0] != "obj-b1" {
		t.Fatalf("plan members = %v, want only [obj-b1]", plan.Members)
	}
	if err := m.FreezePlan(planID, policyPublishedAt.Add(8*time.Hour)); err != nil {
		t.Fatalf("FreezePlan failed: %v", err)
	}
	if err := m.StartPlan(planID); err != nil {
		t.Fatalf("StartPlan failed: %v", err)
	}
	result, err := m.ExecutePlan(planID, policyPublishedAt.Add(9*time.Hour))
	if err != nil {
		t.Fatalf("ExecutePlan failed: %v", err)
	}
	if result.Migrated != 1 || result.Skipped != 0 || result.State != impl.PlanStateCompleted {
		t.Fatalf("execution result = %+v, want one migrated, no skipped, completed", result)
	}
	moved, ok := m.ObjectState("obj-b1")
	if !ok || moved.PolicyVersion != 3 || !moved.Expiry.Equal(objectCreatedAt.AddDate(0, 12, 0)) {
		t.Fatalf("obj-b1 after migration = %+v ok=%v, want policy 3 with 12 month expiry", moved, ok)
	}
	untouched, ok := m.ObjectState("obj-a1")
	if !ok || untouched.PolicyVersion != 2 || !untouched.Expiry.Equal(objectCreatedAt.AddDate(0, 24, 0)) {
		t.Fatalf("obj-a1 after migration = %+v ok=%v, want untouched on policy 2", untouched, ok)
	}
}

func TestVoidPlanBlocksExecution(t *testing.T) {
	m := newPrivacyModule(t, 1)
	addPrivacyObject(t, m, "obj-a1", "billing", objectCreatedAt, false)
	if err := m.PublishPolicy(2, policyRulesV2(), policyPublishedAt.Add(time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(2) failed: %v", err)
	}
	planID, err := m.CreatePlan(1, 2, policyPublishedAt.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("CreatePlan failed: %v", err)
	}
	if err := m.VoidPlan(planID, "wrong scope"); err != nil {
		t.Fatalf("VoidPlan failed: %v", err)
	}
	if state := planInfo(t, m, planID).State; state != impl.PlanStateVoided {
		t.Fatalf("voided plan state = %q, want voided", state)
	}
	if _, err := m.ExecutePlan(planID, policyPublishedAt.Add(3*time.Hour)); !errors.Is(err, impl.ErrPlanNotExecuting) {
		t.Fatalf("execute voided plan error = %v, want ErrPlanNotExecuting", err)
	}
	if err := m.FreezePlan(planID, policyPublishedAt.Add(3*time.Hour)); !errors.Is(err, impl.ErrPlanNotDraft) {
		t.Fatalf("freeze voided plan error = %v, want ErrPlanNotDraft", err)
	}
}

func TestUnknownPolicyAndPlanErrors(t *testing.T) {
	m := newPrivacyModule(t, 2)
	if _, ok := m.Policy(9); ok {
		t.Fatal("Policy(9) unexpectedly found")
	}
	if _, err := m.Diff(1, 9); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("Diff unknown version error = %v, want ErrVersionNotFound", err)
	}
	if _, err := m.Diff(2, 1); !errors.Is(err, impl.ErrVersionOrder) {
		t.Fatalf("Diff reverse versions error = %v, want ErrVersionOrder", err)
	}
	if _, err := m.CreatePlan(2, 1, policyPublishedAt); !errors.Is(err, impl.ErrVersionOrder) {
		t.Fatalf("CreatePlan reverse versions error = %v, want ErrVersionOrder", err)
	}
	if _, ok := m.PlanInfo("plan-404"); ok {
		t.Fatal("PlanInfo(plan-404) unexpectedly found")
	}
	if _, err := m.ExecutePlan("plan-404", policyPublishedAt); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("ExecutePlan unknown error = %v, want ErrPlanNotFound", err)
	}
}

func TestSnapshotRestoreKeepsPoliciesAndPlans(t *testing.T) {
	m := newPrivacyModule(t, 1)
	addPrivacyObject(t, m, "obj-a1", "billing", objectCreatedAt, false)
	addPrivacyObject(t, m, "obj-b1", "content", objectCreatedAt, false)
	if err := m.PublishPolicy(2, policyRulesV2(), policyPublishedAt.Add(time.Hour)); err != nil {
		t.Fatalf("PublishPolicy(2) failed: %v", err)
	}
	planID, err := m.CreatePlan(1, 2, policyPublishedAt.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("CreatePlan failed: %v", err)
	}
	if err := m.FreezePlan(planID, policyPublishedAt.Add(3*time.Hour)); err != nil {
		t.Fatalf("FreezePlan failed: %v", err)
	}

	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewPrivacyRetentionMigration()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	latest, ok := restored.LatestPolicy()
	if !ok || latest.Version != 2 {
		t.Fatalf("restored latest policy = %+v ok=%v, want version 2", latest, ok)
	}
	if got := restored.Generation(); got != 2 {
		t.Fatalf("restored generation = %d, want 2", got)
	}
	object, ok := restored.ObjectState("obj-a1")
	if !ok || object.PolicyVersion != 1 || !object.Expiry.Equal(objectCreatedAt.AddDate(0, 36, 0)) {
		t.Fatalf("restored object = %+v ok=%v, want policy 1 with 36 month expiry", object, ok)
	}
	plan, ok := restored.PlanInfo(planID)
	if !ok || plan.State != impl.PlanStateFrozen || len(plan.Members) != 1 || plan.Members[0] != "obj-a1" {
		t.Fatalf("restored plan = %+v ok=%v, want frozen with obj-a1", plan, ok)
	}
}
