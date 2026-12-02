package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-privacy-03"
)

func mustGeneration(t *testing.T, svc *impl.PrivacyBackupSuppression, genID string, subjects []string) *impl.BackupGeneration {
	t.Helper()
	gen, err := svc.RegisterGeneration(genID, "", subjects, 100)
	if err != nil {
		t.Fatalf("RegisterGeneration(%q): %v", genID, err)
	}
	if gen == nil {
		t.Fatalf("RegisterGeneration(%q) returned nil", genID)
	}
	return gen
}

func mustSealedGeneration(t *testing.T, svc *impl.PrivacyBackupSuppression, genID string, subjects []string) *impl.BackupGeneration {
	t.Helper()
	mustGeneration(t, svc, genID, subjects)
	gen, err := svc.SealGeneration(genID, 200)
	if err != nil {
		t.Fatalf("SealGeneration(%q): %v", genID, err)
	}
	return gen
}

func mustSuppression(t *testing.T, svc *impl.PrivacyBackupSuppression, genID, entryID, subject string) *impl.SuppressionEntry {
	t.Helper()
	entry, err := svc.AppendSuppression(genID, entryID, subject, 300)
	if err != nil {
		t.Fatalf("AppendSuppression(%q,%q): %v", genID, entryID, err)
	}
	if entry == nil {
		t.Fatalf("AppendSuppression(%q,%q) returned nil", genID, entryID)
	}
	return entry
}

func mustAppliedJob(t *testing.T, svc *impl.PrivacyBackupSuppression, jobID, genID string) *impl.RestoreJob {
	t.Helper()
	job, err := svc.ApplyRestore(jobID, genID)
	if err != nil {
		t.Fatalf("ApplyRestore(%q,%q): %v", jobID, genID, err)
	}
	if job == nil {
		t.Fatalf("ApplyRestore(%q,%q) returned nil", jobID, genID)
	}
	return job
}

func mustReplayedJob(t *testing.T, svc *impl.PrivacyBackupSuppression, jobID string) *impl.RestoreJob {
	t.Helper()
	job, err := svc.ExecuteReplay(jobID)
	if err != nil {
		t.Fatalf("ExecuteReplay(%q): %v", jobID, err)
	}
	return job
}

func mustMountedJob(t *testing.T, svc *impl.PrivacyBackupSuppression, jobID, genID string) *impl.RestoreJob {
	t.Helper()
	mustAppliedJob(t, svc, jobID, genID)
	mustReplayedJob(t, svc, jobID)
	if _, err := svc.SubmitVerification(jobID, true); err != nil {
		t.Fatalf("SubmitVerification(%q): %v", jobID, err)
	}
	job, err := svc.ApproveMount(jobID)
	if err != nil {
		t.Fatalf("ApproveMount(%q): %v", jobID, err)
	}
	return job
}

func visibleSubjects(t *testing.T, svc *impl.PrivacyBackupSuppression, jobID string) []string {
	t.Helper()
	subjects, err := svc.VisibleSubjects(jobID)
	if err != nil {
		t.Fatalf("VisibleSubjects(%q): %v", jobID, err)
	}
	return subjects
}

func containsSubject(subjects []string, want string) bool {
	for _, subject := range subjects {
		if subject == want {
			return true
		}
	}
	return false
}

func TestRegisterGenerationStartsBuilding(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	gen := mustGeneration(t, svc, "B1", []string{"alice", "bob"})
	if gen.Status != "building" || gen.CreatedAt != 100 {
		t.Fatalf("new generation should be building at 100, got %+v", gen)
	}
	if len(gen.Subjects) != 2 || gen.Subjects[0] != "alice" || gen.Subjects[1] != "bob" {
		t.Fatalf("subject list not preserved: %+v", gen.Subjects)
	}
	if gen.SuppressionCount != 0 {
		t.Fatalf("new generation should have no suppression entries, got %d", gen.SuppressionCount)
	}
}

func TestSealGenerationMarksSealed(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustGeneration(t, svc, "B1", []string{"alice"})
	gen, err := svc.SealGeneration("B1", 250)
	if err != nil {
		t.Fatalf("SealGeneration: %v", err)
	}
	if gen.Status != "sealed" || gen.SealedAt != 250 {
		t.Fatalf("sealed generation should record seal time 250, got %+v", gen)
	}
}

func TestSealGenerationTwiceIsRejected(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustSealedGeneration(t, svc, "B1", []string{"alice"})
	_, err := svc.SealGeneration("B1", 300)
	if !errors.Is(err, impl.ErrAlreadySealed) {
		t.Fatalf("sealing twice: want ErrAlreadySealed, got %v", err)
	}
}

func TestAppendSuppressionRequiresSealedGeneration(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustGeneration(t, svc, "B1", []string{"alice"})
	_, err := svc.AppendSuppression("B1", "E1", "alice", 300)
	if !errors.Is(err, impl.ErrGenerationNotSealed) {
		t.Fatalf("appending to a building generation: want ErrGenerationNotSealed, got %v", err)
	}
}

func TestAppendSuppressionKeepsAppendOrder(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustSealedGeneration(t, svc, "B1", []string{"alice", "bob"})
	mustSuppression(t, svc, "B1", "E1", "alice")
	mustSuppression(t, svc, "B1", "E2", "bob")
	entries, err := svc.Entries("B1")
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected two entries, got %d", len(entries))
	}
	if entries[0].EntryID != "E1" || entries[0].SubjectID != "alice" || entries[0].Status != "registered" {
		t.Fatalf("first entry changed: %+v", entries[0])
	}
	gen, err := svc.Generation("B1")
	if err != nil {
		t.Fatalf("Generation: %v", err)
	}
	if gen.SuppressionCount != 2 {
		t.Fatalf("suppression count should be 2, got %d", gen.SuppressionCount)
	}
}

func TestAppendSuppressionRejectsDuplicateEntryID(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustSealedGeneration(t, svc, "B1", []string{"alice", "bob"})
	mustSuppression(t, svc, "B1", "E1", "alice")
	_, err := svc.AppendSuppression("B1", "E1", "bob", 301)
	if !errors.Is(err, impl.ErrEntryExists) {
		t.Fatalf("duplicate entry id: want ErrEntryExists, got %v", err)
	}
}

func TestApplyRestoreRequiresSealedGeneration(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustGeneration(t, svc, "B1", []string{"alice"})
	_, err := svc.ApplyRestore("R1", "B1")
	if !errors.Is(err, impl.ErrGenerationNotSealed) {
		t.Fatalf("restoring a building generation: want ErrGenerationNotSealed, got %v", err)
	}
}

func TestApplyRestoreRejectsSecondActiveJob(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustSealedGeneration(t, svc, "B1", []string{"alice"})
	mustAppliedJob(t, svc, "R1", "B1")
	_, err := svc.ApplyRestore("R2", "B1")
	if !errors.Is(err, impl.ErrRestoreActive) {
		t.Fatalf("second active restore job: want ErrRestoreActive, got %v", err)
	}
}

func TestApproveMountBeforeReplayIsRejected(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustSealedGeneration(t, svc, "B1", []string{"alice"})
	mustAppliedJob(t, svc, "R1", "B1")
	_, err := svc.ApproveMount("R1")
	if !errors.Is(err, impl.ErrVerificationRequired) {
		t.Fatalf("mount before replay and verification: want ErrVerificationRequired, got %v", err)
	}
}

func TestReplayIsIdempotent(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustSealedGeneration(t, svc, "B1", []string{"alice", "bob"})
	mustSuppression(t, svc, "B1", "E1", "alice")
	mustSuppression(t, svc, "B1", "E2", "bob")
	mustAppliedJob(t, svc, "R1", "B1")
	job := mustReplayedJob(t, svc, "R1")
	if job.Status != "verifying" || job.ReplayedEntries != 2 {
		t.Fatalf("first replay should verify two entries, got %+v", job)
	}
	job = mustReplayedJob(t, svc, "R1")
	if job.ReplayedEntries != 2 {
		t.Fatalf("repeated replay must not double count, got %d", job.ReplayedEntries)
	}
	entries, err := svc.Entries("B1")
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	for _, entry := range entries {
		if entry.Status != "replayed" {
			t.Fatalf("entry %q should be replayed, got %q", entry.EntryID, entry.Status)
		}
	}
}

func TestVerificationMakesJobMountable(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustSealedGeneration(t, svc, "B1", []string{"alice"})
	mustSuppression(t, svc, "B1", "E1", "alice")
	mustAppliedJob(t, svc, "R1", "B1")
	mustReplayedJob(t, svc, "R1")
	job, err := svc.SubmitVerification("R1", true)
	if err != nil {
		t.Fatalf("SubmitVerification: %v", err)
	}
	if job.Status != "mountable" {
		t.Fatalf("verified job should be mountable, got %q", job.Status)
	}
}

func TestMountHidesSuppressedSubjects(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustSealedGeneration(t, svc, "B1", []string{"alice", "bob", "carol"})
	mustSuppression(t, svc, "B1", "E1", "bob")
	mustAppliedJob(t, svc, "R1", "B1")
	mustReplayedJob(t, svc, "R1")
	if _, err := svc.SubmitVerification("R1", true); err != nil {
		t.Fatalf("SubmitVerification: %v", err)
	}
	if _, err := svc.VisibleSubjects("R1"); !errors.Is(err, impl.ErrNotMounted) {
		t.Fatalf("visible subjects before mount: want ErrNotMounted, got %v", err)
	}
	job, err := svc.ApproveMount("R1")
	if err != nil {
		t.Fatalf("ApproveMount: %v", err)
	}
	if !job.Visible {
		t.Fatalf("mounted job should be visible: %+v", job)
	}
	subjects := visibleSubjects(t, svc, "R1")
	if containsSubject(subjects, "bob") {
		t.Fatalf("suppressed subject bob must not be visible: %v", subjects)
	}
	if !containsSubject(subjects, "alice") || !containsSubject(subjects, "carol") {
		t.Fatalf("non-suppressed subjects should remain visible: %v", subjects)
	}
}

func TestMountedViewDoesNotPickUpLaterSupplements(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustSealedGeneration(t, svc, "B1", []string{"alice", "bob", "carol"})
	mustSuppression(t, svc, "B1", "E1", "bob")
	mustMountedJob(t, svc, "R1", "B1")
	before := visibleSubjects(t, svc, "R1")
	if containsSubject(before, "bob") || !containsSubject(before, "carol") {
		t.Fatalf("first mounted view mismatch: %v", before)
	}

	mustSuppression(t, svc, "B1", "E2", "carol")
	after := visibleSubjects(t, svc, "R1")
	if !containsSubject(after, "carol") {
		t.Fatalf("a later supplement must not change an already mounted view: %v", after)
	}

	mustMountedJob(t, svc, "R2", "B1")
	fresh := visibleSubjects(t, svc, "R2")
	if containsSubject(fresh, "bob") || containsSubject(fresh, "carol") {
		t.Fatalf("a new restore job must replay both suppressions: %v", fresh)
	}
	if !containsSubject(fresh, "alice") {
		t.Fatalf("alice should remain visible in the new restore set: %v", fresh)
	}
}

func TestDestroyGenerationPreventsRestore(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustSealedGeneration(t, svc, "B1", []string{"alice"})
	gen, err := svc.DestroyGeneration("B1")
	if err != nil {
		t.Fatalf("DestroyGeneration: %v", err)
	}
	if gen.Status != "destroyed" {
		t.Fatalf("destroyed generation should be marked destroyed, got %q", gen.Status)
	}
	_, err = svc.ApplyRestore("R1", "B1")
	if !errors.Is(err, impl.ErrGenerationDestroyed) {
		t.Fatalf("restore from destroyed generation: want ErrGenerationDestroyed, got %v", err)
	}
}

func TestSuppressionStatusCountsReplay(t *testing.T) {
	svc := impl.NewPrivacyBackupSuppression()
	mustSealedGeneration(t, svc, "B1", []string{"alice", "bob"})
	mustSuppression(t, svc, "B1", "E1", "alice")
	mustSuppression(t, svc, "B1", "E2", "bob")
	status, err := svc.SuppressionStatus("B1")
	if err != nil {
		t.Fatalf("SuppressionStatus: %v", err)
	}
	if status.Registered != 2 || status.Replayed != 0 || status.Invalid != 0 {
		t.Fatalf("before replay expected 2 registered, got %+v", status)
	}
	mustAppliedJob(t, svc, "R1", "B1")
	mustReplayedJob(t, svc, "R1")
	status, err = svc.SuppressionStatus("B1")
	if err != nil {
		t.Fatalf("SuppressionStatus after replay: %v", err)
	}
	if status.Registered != 0 || status.Replayed != 2 {
		t.Fatalf("after replay expected 2 replayed and 0 registered, got %+v", status)
	}
}
