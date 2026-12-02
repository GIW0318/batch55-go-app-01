package task

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	impl "gsb/batch55-go-app-growth-09"
)

type grClassificationEntry struct {
	UserID           string    `json:"user_id"`
	Kind             string    `json:"kind"`
	TargetExperiment string    `json:"target_experiment,omitempty"`
	Excluded         bool      `json:"excluded"`
	ClassifiedAt     time.Time `json:"classified_at"`
	WindowEndsAt     time.Time `json:"window_ends_at"`
}

type grGenerationEntry struct {
	UserID string `json:"user_id"`
	Before int    `json:"before"`
	After  int    `json:"after"`
	Reason string `json:"reason"`
}

type grReadOnlyCheck struct {
	Operation string `json:"operation"`
	Error     string `json:"error"`
	ReadOnly  bool   `json:"read_only"`
}

type grCloseoutReport struct {
	ExperimentID    string                  `json:"experiment_id"`
	GeneratedAt     time.Time               `json:"generated_at"`
	Classifications []grClassificationEntry `json:"classifications"`
	GenerationLog   []grGenerationEntry     `json:"generation_log"`
	ReadOnlyChecks  []grReadOnlyCheck       `json:"read_only_checks"`
}

// TestCloseoutReportArtifact runs a full closeout scenario and writes the
// disposition classification list, the generation change log and the
// read-only check results to artifacts/closeout_report.json.
func TestCloseoutReportArtifact(t *testing.T) {
	base := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	g := impl.NewGrowthCloseoutDisposition("exp-a")

	users := []string{"u-keep", "u-rollback", "u-migrate"}
	for _, userID := range users {
		if _, err := g.Assign(userID); err != nil {
			t.Fatalf("Assign(%q) error: %v", userID, err)
		}
	}
	if err := g.StopEnrollment(); err != nil {
		t.Fatalf("StopEnrollment error: %v", err)
	}
	if err := g.SetTargetCapacity("exp-b", 10); err != nil {
		t.Fatalf("SetTargetCapacity error: %v", err)
	}

	classifications := make([]grClassificationEntry, 0, len(users))
	classify := func(userID string, kind impl.DispositionKind, target string) {
		d, err := g.ClassifyUser(userID, kind, target, base)
		if err != nil {
			t.Fatalf("ClassifyUser(%q) error: %v", userID, err)
		}
		classifications = append(classifications, grClassificationEntry{
			UserID:           d.UserID,
			Kind:             string(d.Kind),
			TargetExperiment: d.TargetExperiment,
			Excluded:         d.Excluded,
			ClassifiedAt:     d.ClassifiedAt,
			WindowEndsAt:     d.WindowEndsAt,
		})
	}
	classify("u-keep", impl.DispositionKeep, "")
	classify("u-rollback", impl.DispositionRollback, "")
	classify("u-migrate", impl.DispositionMigrate, "exp-b")

	generationLog := make([]grGenerationEntry, 0, len(users))
	apply := func(userID string) {
		before, err := g.ConfigGeneration(userID)
		if err != nil {
			t.Fatalf("ConfigGeneration(%q) before error: %v", userID, err)
		}
		d, err := g.ApplyDisposition(userID)
		if err != nil {
			t.Fatalf("ApplyDisposition(%q) error: %v", userID, err)
		}
		reason := "apply " + string(d.Kind)
		generationLog = append(generationLog, grGenerationEntry{
			UserID: userID,
			Before: before,
			After:  d.ConfigGeneration,
			Reason: reason,
		})
	}
	apply("u-keep")
	apply("u-rollback")
	apply("u-migrate")

	for i, entry := range classifications {
		d, err := g.UserDisposition(entry.UserID)
		if err != nil {
			t.Fatalf("UserDisposition(%q) error: %v", entry.UserID, err)
		}
		classifications[i].Excluded = d.Excluded
	}

	for _, userID := range users {
		if err := g.CompleteInflight(userID); err != nil {
			t.Fatalf("CompleteInflight(%q) error: %v", userID, err)
		}
	}
	finishAt := base.Add(impl.CloseoutWindow + 24*time.Hour)
	if err := g.FinishCloseout(finishAt); err != nil {
		t.Fatalf("FinishCloseout error: %v", err)
	}

	readOnlyChecks := make([]grReadOnlyCheck, 0, 3)
	recordCheck := func(operation string, err error) {
		entry := grReadOnlyCheck{Operation: operation, ReadOnly: errors.Is(err, impl.ErrClosed)}
		if err != nil {
			entry.Error = err.Error()
		}
		readOnlyChecks = append(readOnlyChecks, entry)
		if !entry.ReadOnly {
			t.Fatalf("%s after finish error = %v, want %v", operation, err, impl.ErrClosed)
		}
	}
	_, err := g.ClassifyUser("u-keep", impl.DispositionRollback, "", finishAt)
	recordCheck("ClassifyUser", err)
	_, err = g.ReclassifyUser("u-keep", impl.DispositionRollback, "", finishAt)
	recordCheck("ReclassifyUser", err)
	_, err = g.ApplyDisposition("u-rollback")
	recordCheck("ApplyDisposition", err)

	report := grCloseoutReport{
		ExperimentID:    "exp-a",
		GeneratedAt:     finishAt,
		Classifications: classifications,
		GenerationLog:   generationLog,
		ReadOnlyChecks:  readOnlyChecks,
	}
	payload, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatalf("marshal report error: %v", err)
	}
	path := filepath.Join("..", "artifacts", "closeout_report.json")
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatalf("write report error: %v", err)
	}
}
