package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-app-integration-03"
)

func mustVersioner(t *testing.T) *impl.IntegrationMappingVersioner {
	t.Helper()
	v, err := impl.NewMappingVersioner(3, 8)
	if err != nil {
		t.Fatalf("NewMappingVersioner returned error: %v", err)
	}
	return v
}

func mustDraft(t *testing.T, v *impl.IntegrationMappingVersioner, mappingID string, entries []impl.MappingEntry) impl.MappingVersion {
	t.Helper()
	mv, err := v.CreateDraft(mappingID, entries)
	if err != nil {
		t.Fatalf("CreateDraft(%q) returned error: %v", mappingID, err)
	}
	return mv
}

func mustValidate(t *testing.T, v *impl.IntegrationMappingVersioner, mappingID string, sample []map[string]string) impl.ValidationReport {
	t.Helper()
	report, err := v.Validate(mappingID, sample)
	if err != nil {
		t.Fatalf("Validate(%q) returned error: %v", mappingID, err)
	}
	return report
}

func mustPublishSource(t *testing.T, v *impl.IntegrationMappingVersioner, mappingID, source string) impl.MappingVersion {
	t.Helper()
	entries := []impl.MappingEntry{{SourceField: source, TargetField: "email", Priority: 1}}
	mustDraft(t, v, mappingID, entries)
	mustValidate(t, v, mappingID, []map[string]string{{source: "sample"}})
	published, err := v.Publish(mappingID)
	if err != nil {
		t.Fatalf("Publish(%q) returned error: %v", mappingID, err)
	}
	return published
}

func mustStartTask(t *testing.T, v *impl.IntegrationMappingVersioner, taskID, mappingID string) impl.SyncTask {
	t.Helper()
	task, err := v.StartTask(taskID, mappingID)
	if err != nil {
		t.Fatalf("StartTask(%q) returned error: %v", taskID, err)
	}
	return task
}

func TestCreateDraftStartsAtVersionOneDraft(t *testing.T) {
	v := mustVersioner(t)
	entries := []impl.MappingEntry{{SourceField: "email", TargetField: "contact_email", Priority: 1}}
	draft := mustDraft(t, v, "mapping-1", entries)
	if draft.Version != 1 || draft.State != impl.MappingDraft {
		t.Fatalf("draft version/state = %d/%q, want 1/draft", draft.Version, draft.State)
	}
	if len(draft.Entries) != 1 || draft.Entries[0].TargetField != "contact_email" {
		t.Fatalf("draft entries = %+v, want one contact_email entry", draft.Entries)
	}
}

func TestCreateDraftRejectsEmptyFields(t *testing.T) {
	v := mustVersioner(t)
	_, err := v.CreateDraft("mapping-1", []impl.MappingEntry{{SourceField: "", TargetField: "email", Priority: 1}})
	if !errors.Is(err, impl.ErrInvalidMapping) {
		t.Fatalf("empty source error = %v, want %v", err, impl.ErrInvalidMapping)
	}
}

func TestValidateRejectsEqualPriorityConflict(t *testing.T) {
	v := mustVersioner(t)
	entries := []impl.MappingEntry{
		{SourceField: "email_primary", TargetField: "email", Priority: 1},
		{SourceField: "email_legacy", TargetField: "email", Priority: 1},
	}
	mustDraft(t, v, "mapping-1", entries)
	report, err := v.Validate("mapping-1", []map[string]string{{"email_primary": "a", "email_legacy": "b"}})
	if !errors.Is(err, impl.ErrMappingConflict) {
		t.Fatalf("conflict error = %v, want %v", err, impl.ErrMappingConflict)
	}
	if len(report.Conflicts) != 1 || report.Conflicts[0] != "email" {
		t.Fatalf("conflicts = %v, want [email]", report.Conflicts)
	}
	versions, err := v.ListVersions("mapping-1")
	if err != nil {
		t.Fatalf("ListVersions returned error: %v", err)
	}
	if versions[0].State != impl.MappingDraft {
		t.Fatalf("state after conflict = %q, want draft", versions[0].State)
	}
}

func TestValidateRequiresAllSourcesInSample(t *testing.T) {
	v := mustVersioner(t)
	mustDraft(t, v, "mapping-1", []impl.MappingEntry{{SourceField: "email", TargetField: "email", Priority: 1}})
	report, err := v.Validate("mapping-1", []map[string]string{{"phone": "123"}})
	if !errors.Is(err, impl.ErrSampleMissingField) {
		t.Fatalf("missing source error = %v, want %v", err, impl.ErrSampleMissingField)
	}
	if len(report.MissingSources) != 1 || report.MissingSources[0] != "email" {
		t.Fatalf("missing sources = %v, want [email]", report.MissingSources)
	}
	versions, err := v.ListVersions("mapping-1")
	if err != nil {
		t.Fatalf("ListVersions returned error: %v", err)
	}
	if versions[0].State != impl.MappingDraft {
		t.Fatalf("state after invalid sample = %q, want draft", versions[0].State)
	}
}

func TestValidateMarksMappingValidated(t *testing.T) {
	v := mustVersioner(t)
	mustDraft(t, v, "mapping-1", []impl.MappingEntry{{SourceField: "email", TargetField: "email", Priority: 1}})
	report := mustValidate(t, v, "mapping-1", []map[string]string{{"email": "a@b.c"}})
	if !report.Valid {
		t.Fatalf("report.Valid = false, want true")
	}
	versions, err := v.ListVersions("mapping-1")
	if err != nil {
		t.Fatalf("ListVersions returned error: %v", err)
	}
	if versions[0].State != impl.MappingValidated {
		t.Fatalf("state = %q, want validated", versions[0].State)
	}
}

func TestPublishRequiresValidated(t *testing.T) {
	v := mustVersioner(t)
	mustDraft(t, v, "mapping-1", []impl.MappingEntry{{SourceField: "email", TargetField: "email", Priority: 1}})
	if _, err := v.Publish("mapping-1"); !errors.Is(err, impl.ErrMappingNotValidated) {
		t.Fatalf("publish draft error = %v, want %v", err, impl.ErrMappingNotValidated)
	}
}

func TestPublishActivatesVersion(t *testing.T) {
	v := mustVersioner(t)
	published := mustPublishSource(t, v, "mapping-1", "email_v1")
	if published.State != impl.MappingPublished || published.Version != 1 {
		t.Fatalf("published = %+v, want version 1 published", published)
	}
	active, err := v.ActiveVersion("mapping-1")
	if err != nil {
		t.Fatalf("ActiveVersion returned error: %v", err)
	}
	if active.Version != 1 || active.State != impl.MappingPublished {
		t.Fatalf("active = %+v, want version 1 published", active)
	}
}

func TestSecondPublishSupersedesPrevious(t *testing.T) {
	v := mustVersioner(t)
	first := mustPublishSource(t, v, "mapping-1", "email_v1")
	second := mustPublishSource(t, v, "mapping-1", "email_v2")
	if second.Version != 2 {
		t.Fatalf("second version = %d, want 2", second.Version)
	}
	versions, err := v.ListVersions("mapping-1")
	if err != nil {
		t.Fatalf("ListVersions returned error: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("version count = %d, want 2", len(versions))
	}
	if versions[0].Version != first.Version || versions[0].State != impl.MappingSuperseded {
		t.Fatalf("first version = %+v, want superseded", versions[0])
	}
	active, err := v.ActiveVersion("mapping-1")
	if err != nil {
		t.Fatalf("ActiveVersion returned error: %v", err)
	}
	if active.Version != 2 {
		t.Fatalf("active version = %d, want 2", active.Version)
	}
}

func TestStartTaskRejectsUnpublishedMapping(t *testing.T) {
	v := mustVersioner(t)
	mustDraft(t, v, "mapping-1", []impl.MappingEntry{{SourceField: "email", TargetField: "email", Priority: 1}})
	if _, err := v.StartTask("task-1", "mapping-1"); !errors.Is(err, impl.ErrMappingNotPublished) {
		t.Fatalf("StartTask on draft error = %v, want %v", err, impl.ErrMappingNotPublished)
	}
}

func TestResolveTargetUsesPriorityAndRecordsSkipped(t *testing.T) {
	v := mustVersioner(t)
	entries := []impl.MappingEntry{
		{SourceField: "email_legacy", TargetField: "email", Priority: 2},
		{SourceField: "email_primary", TargetField: "email", Priority: 1},
	}
	mustDraft(t, v, "mapping-1", entries)
	mustValidate(t, v, "mapping-1", []map[string]string{{"email_legacy": "old", "email_primary": "new"}})
	if _, err := v.Publish("mapping-1"); err != nil {
		t.Fatalf("Publish returned error: %v", err)
	}
	mustStartTask(t, v, "task-1", "mapping-1")
	resolution, err := v.ResolveTarget("task-1", "email")
	if err != nil {
		t.Fatalf("ResolveTarget returned error: %v", err)
	}
	if resolution.SourceField != "email_primary" {
		t.Fatalf("resolved source = %q, want email_primary", resolution.SourceField)
	}
	if !reflect.DeepEqual(resolution.SkippedSources, []string{"email_legacy"}) {
		t.Fatalf("skipped sources = %v, want [email_legacy]", resolution.SkippedSources)
	}
}

func TestPublishDuringRunningTaskKeepsPinnedVersion(t *testing.T) {
	v := mustVersioner(t)
	mustPublishSource(t, v, "mapping-1", "email_v1")
	mustStartTask(t, v, "task-1", "mapping-1")
	mustPublishSource(t, v, "mapping-1", "email_v2")
	pinned, err := v.TaskVersion("task-1")
	if err != nil {
		t.Fatalf("TaskVersion returned error: %v", err)
	}
	if pinned.Version != 1 {
		t.Fatalf("pinned version = %d, want 1", pinned.Version)
	}
	resolution, err := v.ResolveTarget("task-1", "email")
	if err != nil {
		t.Fatalf("ResolveTarget returned error: %v", err)
	}
	if resolution.SourceField != "email_v1" {
		t.Fatalf("pinned source = %q, want email_v1", resolution.SourceField)
	}
	output, err := v.ApplyRecord("task-1", map[string]string{"email_v1": "old@example.com", "email_v2": "new@example.com"})
	if err != nil {
		t.Fatalf("ApplyRecord returned error: %v", err)
	}
	if !reflect.DeepEqual(output, map[string]string{"email": "old@example.com"}) {
		t.Fatalf("applied output = %v, want old@example.com", output)
	}
	status, err := v.TaskStatus("task-1")
	if err != nil {
		t.Fatalf("TaskStatus returned error: %v", err)
	}
	if status.AppliedCount != 1 {
		t.Fatalf("applied count = %d, want 1", status.AppliedCount)
	}
}

func TestNewTaskUsesNewPublishedVersion(t *testing.T) {
	v := mustVersioner(t)
	mustPublishSource(t, v, "mapping-1", "email_v1")
	mustStartTask(t, v, "task-1", "mapping-1")
	mustPublishSource(t, v, "mapping-1", "email_v2")
	mustStartTask(t, v, "task-2", "mapping-1")
	pinned, err := v.TaskVersion("task-2")
	if err != nil {
		t.Fatalf("TaskVersion returned error: %v", err)
	}
	if pinned.Version != 2 {
		t.Fatalf("new task pinned version = %d, want 2", pinned.Version)
	}
	output, err := v.ApplyRecord("task-2", map[string]string{"email_v1": "old@example.com", "email_v2": "new@example.com"})
	if err != nil {
		t.Fatalf("ApplyRecord returned error: %v", err)
	}
	if !reflect.DeepEqual(output, map[string]string{"email": "new@example.com"}) {
		t.Fatalf("applied output = %v, want new@example.com", output)
	}
}

func TestRollbackAffectsOnlyNewTasks(t *testing.T) {
	v := mustVersioner(t)
	first := mustPublishSource(t, v, "mapping-1", "email_v1")
	mustPublishSource(t, v, "mapping-1", "email_v2")
	mustStartTask(t, v, "task-old", "mapping-1")
	if _, err := v.Rollback("mapping-1", first.Version); err != nil {
		t.Fatalf("Rollback returned error: %v", err)
	}
	pinned, err := v.TaskVersion("task-old")
	if err != nil {
		t.Fatalf("TaskVersion returned error: %v", err)
	}
	if pinned.Version != 2 {
		t.Fatalf("running task version after rollback = %d, want 2", pinned.Version)
	}
	output, err := v.ApplyRecord("task-old", map[string]string{"email_v1": "old@example.com", "email_v2": "new@example.com"})
	if err != nil {
		t.Fatalf("ApplyRecord returned error: %v", err)
	}
	if !reflect.DeepEqual(output, map[string]string{"email": "new@example.com"}) {
		t.Fatalf("running task output = %v, want new@example.com", output)
	}
	mustStartTask(t, v, "task-new", "mapping-1")
	pinned, err = v.TaskVersion("task-new")
	if err != nil {
		t.Fatalf("TaskVersion returned error: %v", err)
	}
	if pinned.Version != 1 {
		t.Fatalf("new task version = %d, want 1", pinned.Version)
	}
	output, err = v.ApplyRecord("task-new", map[string]string{"email_v1": "old@example.com", "email_v2": "new@example.com"})
	if err != nil {
		t.Fatalf("ApplyRecord returned error: %v", err)
	}
	if !reflect.DeepEqual(output, map[string]string{"email": "old@example.com"}) {
		t.Fatalf("new task output = %v, want old@example.com", output)
	}
}

func TestCompletedTaskOutputSurvivesRollback(t *testing.T) {
	v := mustVersioner(t)
	first := mustPublishSource(t, v, "mapping-1", "email_v1")
	mustPublishSource(t, v, "mapping-1", "email_v2")
	mustStartTask(t, v, "task-1", "mapping-1")
	if _, err := v.ApplyRecord("task-1", map[string]string{"email_v2": "new@example.com"}); err != nil {
		t.Fatalf("ApplyRecord returned error: %v", err)
	}
	if _, err := v.CompleteTask("task-1", impl.TaskCompleted); err != nil {
		t.Fatalf("CompleteTask returned error: %v", err)
	}
	if _, err := v.Rollback("mapping-1", first.Version); err != nil {
		t.Fatalf("Rollback returned error: %v", err)
	}
	output, err := v.TaskOutput("task-1")
	if err != nil {
		t.Fatalf("TaskOutput returned error: %v", err)
	}
	if !reflect.DeepEqual(output, map[string]string{"email": "new@example.com"}) {
		t.Fatalf("completed output = %v, want new@example.com", output)
	}
	status, err := v.TaskStatus("task-1")
	if err != nil {
		t.Fatalf("TaskStatus returned error: %v", err)
	}
	if status.State != impl.TaskCompleted {
		t.Fatalf("completed state = %q, want %q", status.State, impl.TaskCompleted)
	}
	if _, err := v.ApplyRecord("task-1", map[string]string{"email_v1": "again"}); !errors.Is(err, impl.ErrTaskNotRunning) {
		t.Fatalf("ApplyRecord after completion error = %v, want %v", err, impl.ErrTaskNotRunning)
	}
}

func TestExportRestorePreservesPinnedVersion(t *testing.T) {
	v := mustVersioner(t)
	mustPublishSource(t, v, "mapping-1", "email_v1")
	mustPublishSource(t, v, "mapping-1", "email_v2")
	mustStartTask(t, v, "task-1", "mapping-1")
	data, err := v.Export()
	if err != nil {
		t.Fatalf("Export returned error: %v", err)
	}
	restored, err := impl.NewMappingVersioner(3, 8)
	if err != nil {
		t.Fatalf("NewMappingVersioner returned error: %v", err)
	}
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	active, err := restored.ActiveVersion("mapping-1")
	if err != nil {
		t.Fatalf("ActiveVersion returned error: %v", err)
	}
	if active.Version != 2 {
		t.Fatalf("restored active version = %d, want 2", active.Version)
	}
	pinned, err := restored.TaskVersion("task-1")
	if err != nil {
		t.Fatalf("TaskVersion returned error: %v", err)
	}
	if pinned.Version != 2 {
		t.Fatalf("restored pinned version = %d, want 2", pinned.Version)
	}
	mustStartTask(t, restored, "task-2", "mapping-1")
	pinned, err = restored.TaskVersion("task-2")
	if err != nil {
		t.Fatalf("TaskVersion returned error: %v", err)
	}
	if pinned.Version != 2 {
		t.Fatalf("new task version after restore = %d, want 2", pinned.Version)
	}
}
