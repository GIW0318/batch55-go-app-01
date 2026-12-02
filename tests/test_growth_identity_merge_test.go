package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-growth-07"
)

func growthFixture(t *testing.T) (*impl.GrowthIdentityMerge, time.Time) {
	t.Helper()
	return impl.NewGrowthIdentityMerge(), time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
}

func mustBind(t *testing.T, g *impl.GrowthIdentityMerge, deviceID, accountID string, at time.Time) impl.Identity {
	t.Helper()
	identity, err := g.Bind(deviceID, accountID, at)
	if err != nil {
		t.Fatalf("bind %s: %v", deviceID, err)
	}
	return identity
}

func mustAnonymous(t *testing.T, g *impl.GrowthIdentityMerge, deviceID, experimentID, variant string, exposures int, at time.Time) impl.Assignment {
	t.Helper()
	assignment, err := g.AssignAnonymous(deviceID, experimentID, variant, exposures, at)
	if err != nil {
		t.Fatalf("assign anonymous %s: %v", deviceID, err)
	}
	return assignment
}

func mustAccount(t *testing.T, g *impl.GrowthIdentityMerge, accountID, experimentID, variant string, at time.Time) impl.Assignment {
	t.Helper()
	assignment, err := g.AssignAccount(accountID, experimentID, variant, at)
	if err != nil {
		t.Fatalf("assign account %s: %v", accountID, err)
	}
	return assignment
}

func TestBindCreatesBoundIdentity(t *testing.T) {
	g, base := growthFixture(t)
	identity, err := g.Bind("DEV-1", "ACC-1", base)
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	if identity.State != impl.IdentityBound || identity.AccountID != "ACC-1" {
		t.Fatalf("identity = %+v", identity)
	}
	if !identity.BoundAt.Equal(base) {
		t.Fatalf("bound at = %v, want %v", identity.BoundAt, base)
	}
}

func TestAssignAnonymousBeforeBind(t *testing.T) {
	g, base := growthFixture(t)
	assignment, err := g.AssignAnonymous("DEV-1", "EXP-1", "control", 3, base)
	if err != nil {
		t.Fatalf("assign anonymous: %v", err)
	}
	if assignment.Source != impl.AssignmentAnonymous || assignment.Variant != "control" {
		t.Fatalf("assignment = %+v", assignment)
	}
	if assignment.Exposures != 3 {
		t.Fatalf("exposures = %d, want 3", assignment.Exposures)
	}
}

func TestAssignAnonymousAfterBindRejected(t *testing.T) {
	g, base := growthFixture(t)
	mustBind(t, g, "DEV-1", "ACC-1", base)
	_, err := g.AssignAnonymous("DEV-1", "EXP-1", "control", 1, base.Add(time.Hour))
	if !errors.Is(err, impl.ErrAlreadyBound) {
		t.Fatalf("err = %v, want ErrAlreadyBound", err)
	}
}

func TestAssignAccountStoresSourceAccount(t *testing.T) {
	g, base := growthFixture(t)
	assignment, err := g.AssignAccount("ACC-1", "EXP-1", "treatment", base)
	if err != nil {
		t.Fatalf("assign account: %v", err)
	}
	if assignment.Source != impl.AssignmentAccount || assignment.Variant != "treatment" {
		t.Fatalf("assignment = %+v", assignment)
	}
}

func TestAssignAccountRejectsVariantChange(t *testing.T) {
	g, base := growthFixture(t)
	mustAccount(t, g, "ACC-1", "EXP-1", "control", base)
	_, err := g.AssignAccount("ACC-1", "EXP-1", "treatment", base.Add(time.Hour))
	if !errors.Is(err, impl.ErrAssignmentImmutable) {
		t.Fatalf("err = %v, want ErrAssignmentImmutable", err)
	}
}

func TestMergeWithoutAccountAssignmentAdoptsAnonymous(t *testing.T) {
	g, base := growthFixture(t)
	mustAnonymous(t, g, "DEV-1", "EXP-1", "control", 4, base)
	mustBind(t, g, "DEV-1", "ACC-1", base.Add(time.Hour))
	record, err := g.Merge("DEV-1", base.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if record.Result != impl.MergeResultMerged || record.Variant != "control" {
		t.Fatalf("record = %+v", record)
	}
	assignment, err := g.ActiveAssignment("ACC-1", "EXP-1")
	if err != nil {
		t.Fatalf("active assignment: %v", err)
	}
	if assignment.Variant != "control" {
		t.Fatalf("variant = %q, want control", assignment.Variant)
	}
	identity, err := g.SnapshotIdentity("DEV-1")
	if err != nil {
		t.Fatalf("snapshot identity: %v", err)
	}
	if identity.State != impl.IdentityMerged {
		t.Fatalf("identity state = %q, want %q", identity.State, impl.IdentityMerged)
	}
}

func TestMergeSameVariantProducesSingleAssignment(t *testing.T) {
	g, base := growthFixture(t)
	mustAnonymous(t, g, "DEV-1", "EXP-1", "control", 2, base)
	mustBind(t, g, "DEV-1", "ACC-1", base.Add(time.Hour))
	mustAccount(t, g, "ACC-1", "EXP-1", "control", base.Add(90*time.Minute))
	record, err := g.Merge("DEV-1", base.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if record.Result != impl.MergeResultMerged || record.ContaminationID != "" {
		t.Fatalf("record = %+v", record)
	}
	assignment, err := g.ActiveAssignment("ACC-1", "EXP-1")
	if err != nil {
		t.Fatalf("active assignment: %v", err)
	}
	if assignment.Variant != "control" || assignment.Source != impl.AssignmentMerged {
		t.Fatalf("merged assignment = %+v", assignment)
	}
	if len(g.Contaminations("DEV-1")) != 0 {
		t.Fatalf("unexpected contamination for same variant")
	}
}

func TestMergeDifferentVariantEntersConflict(t *testing.T) {
	g, base := growthFixture(t)
	mustAnonymous(t, g, "DEV-1", "EXP-1", "control", 5, base)
	mustBind(t, g, "DEV-1", "ACC-1", base.Add(time.Hour))
	mustAccount(t, g, "ACC-1", "EXP-1", "treatment", base.Add(90*time.Minute))
	record, err := g.Merge("DEV-1", base.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if record.Result != impl.MergeResultConflict {
		t.Fatalf("result = %q, want conflict", record.Result)
	}
	identity, err := g.SnapshotIdentity("DEV-1")
	if err != nil {
		t.Fatalf("snapshot identity: %v", err)
	}
	if identity.State != impl.IdentityConflict {
		t.Fatalf("identity state = %q, want %q", identity.State, impl.IdentityConflict)
	}
	assignment, err := g.ActiveAssignment("ACC-1", "EXP-1")
	if err != nil {
		t.Fatalf("active assignment: %v", err)
	}
	if assignment.Variant != "treatment" {
		t.Fatalf("variant = %q, want treatment", assignment.Variant)
	}
}

func TestResolveConflictUsesAccountVariant(t *testing.T) {
	g, base := growthFixture(t)
	mustAnonymous(t, g, "DEV-1", "EXP-1", "control", 5, base)
	mustBind(t, g, "DEV-1", "ACC-1", base.Add(time.Hour))
	mustAccount(t, g, "ACC-1", "EXP-1", "treatment", base.Add(90*time.Minute))
	if _, err := g.Merge("DEV-1", base.Add(2*time.Hour)); err != nil {
		t.Fatalf("merge: %v", err)
	}
	record, err := g.ResolveConflict("DEV-1", base.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("resolve conflict: %v", err)
	}
	if record.Result != impl.MergeResultMerged || record.Variant != "treatment" {
		t.Fatalf("record = %+v", record)
	}
	identity, err := g.SnapshotIdentity("DEV-1")
	if err != nil {
		t.Fatalf("snapshot identity: %v", err)
	}
	if identity.State != impl.IdentityMerged {
		t.Fatalf("identity state = %q, want %q", identity.State, impl.IdentityMerged)
	}
	assignment, err := g.ActiveAssignment("ACC-1", "EXP-1")
	if err != nil {
		t.Fatalf("active assignment: %v", err)
	}
	if assignment.Variant != "treatment" {
		t.Fatalf("variant = %q, want treatment", assignment.Variant)
	}
}

func TestResolveConflictRecordsContaminationWithExposures(t *testing.T) {
	g, base := growthFixture(t)
	mustAnonymous(t, g, "DEV-1", "EXP-1", "control", 5, base)
	mustBind(t, g, "DEV-1", "ACC-1", base.Add(time.Hour))
	mustAccount(t, g, "ACC-1", "EXP-1", "treatment", base.Add(90*time.Minute))
	if _, err := g.Merge("DEV-1", base.Add(2*time.Hour)); err != nil {
		t.Fatalf("merge: %v", err)
	}
	record, err := g.ResolveConflict("DEV-1", base.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("resolve conflict: %v", err)
	}
	records := g.Contaminations("DEV-1")
	if len(records) != 1 {
		t.Fatalf("contamination count = %d, want 1", len(records))
	}
	if records[0].ExperimentID != "EXP-1" || records[0].Exposures != 5 {
		t.Fatalf("contamination = %+v", records[0])
	}
	if record.ContaminationID != records[0].ID {
		t.Fatalf("record contamination id = %q, want %q", record.ContaminationID, records[0].ID)
	}
}

func TestContaminationExpiresAfter30Days(t *testing.T) {
	g, base := growthFixture(t)
	mustAnonymous(t, g, "DEV-1", "EXP-1", "control", 5, base)
	mustBind(t, g, "DEV-1", "ACC-1", base.Add(time.Hour))
	mustAccount(t, g, "ACC-1", "EXP-1", "treatment", base.Add(90*time.Minute))
	if _, err := g.Merge("DEV-1", base.Add(2*time.Hour)); err != nil {
		t.Fatalf("merge: %v", err)
	}
	resolvedAt := base.Add(3 * time.Hour)
	if _, err := g.ResolveConflict("DEV-1", resolvedAt); err != nil {
		t.Fatalf("resolve conflict: %v", err)
	}
	records := g.Contaminations("DEV-1")
	if len(records) != 1 {
		t.Fatalf("contamination count = %d, want 1", len(records))
	}
	wantExpiry := resolvedAt.Add(impl.ContaminationRetention)
	if !records[0].ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("expires at = %v, want %v", records[0].ExpiresAt, wantExpiry)
	}
	if !records[0].RecordedAt.Equal(resolvedAt) {
		t.Fatalf("recorded at = %v, want %v", records[0].RecordedAt, resolvedAt)
	}
}

func TestSecondMergeRejected(t *testing.T) {
	g, base := growthFixture(t)
	mustAnonymous(t, g, "DEV-1", "EXP-1", "control", 2, base)
	mustBind(t, g, "DEV-1", "ACC-1", base.Add(time.Hour))
	if _, err := g.Merge("DEV-1", base.Add(2*time.Hour)); err != nil {
		t.Fatalf("merge: %v", err)
	}
	if _, err := g.Merge("DEV-1", base.Add(3*time.Hour)); !errors.Is(err, impl.ErrAlreadyMerged) {
		t.Fatalf("second merge err = %v, want ErrAlreadyMerged", err)
	}
	if err := g.RejectRemerge("DEV-1"); !errors.Is(err, impl.ErrAlreadyMerged) {
		t.Fatalf("reject remerge err = %v, want ErrAlreadyMerged", err)
	}
}

func TestSecondMergeKeepsOriginalRecord(t *testing.T) {
	g, base := growthFixture(t)
	mustAnonymous(t, g, "DEV-1", "EXP-1", "control", 2, base)
	mustBind(t, g, "DEV-1", "ACC-1", base.Add(time.Hour))
	first, err := g.Merge("DEV-1", base.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if _, err := g.Merge("DEV-1", base.Add(3*time.Hour)); !errors.Is(err, impl.ErrAlreadyMerged) {
		t.Fatalf("second merge err = %v", err)
	}
	record, err := g.MergeRecordFor("DEV-1")
	if err != nil {
		t.Fatalf("merge record: %v", err)
	}
	if record.ID != first.ID || record.Variant != first.Variant || !record.MergedAt.Equal(first.MergedAt) {
		t.Fatalf("record changed: got %+v want %+v", record, first)
	}
}

func TestExplainAssignmentShowsMergedSource(t *testing.T) {
	g, base := growthFixture(t)
	mustAnonymous(t, g, "DEV-1", "EXP-1", "control", 2, base)
	mustBind(t, g, "DEV-1", "ACC-1", base.Add(time.Hour))
	mustAccount(t, g, "ACC-1", "EXP-1", "control", base.Add(90*time.Minute))
	if _, err := g.Merge("DEV-1", base.Add(2*time.Hour)); err != nil {
		t.Fatalf("merge: %v", err)
	}
	explanation, err := g.ExplainAssignment("DEV-1", "EXP-1")
	if err != nil {
		t.Fatalf("explain assignment: %v", err)
	}
	if explanation.Variant != "control" || explanation.Source != impl.AssignmentMerged {
		t.Fatalf("explanation = %+v", explanation)
	}
	if explanation.Contaminated {
		t.Fatalf("same-variant merge reported contamination")
	}
}

func TestSnapshotIdentityAfterMerge(t *testing.T) {
	g, base := growthFixture(t)
	mustAnonymous(t, g, "DEV-1", "EXP-1", "control", 2, base)
	mustBind(t, g, "DEV-1", "ACC-1", base.Add(time.Hour))
	if _, err := g.Merge("DEV-1", base.Add(2*time.Hour)); err != nil {
		t.Fatalf("merge: %v", err)
	}
	identity, err := g.SnapshotIdentity("DEV-1")
	if err != nil {
		t.Fatalf("snapshot identity: %v", err)
	}
	if identity.State != impl.IdentityMerged || identity.AccountID != "ACC-1" {
		t.Fatalf("identity = %+v", identity)
	}
}
