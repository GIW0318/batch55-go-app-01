package task

import (
	"bytes"
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-project-10"
)

func extraRiskTime(day, hour int) time.Time {
	return time.Date(2026, 5, day, hour, 0, 0, 0, time.UTC)
}

func extraRegisterMonitoring(t *testing.T, r *impl.ProjectRiskRegister, riskID string, exposureProbability, exposureImpact int) {
	t.Helper()
	if _, err := r.RegisterRisk(impl.RiskRegistration{
		ID:        riskID,
		Title:     "并发评审风险",
		Owner:     "pm-extra",
		ProjectID: "proj-extra",
		CreatedAt: extraRiskTime(1, 9),
	}); err != nil {
		t.Fatalf("register %s: %v", riskID, err)
	}
	if _, err := r.Assess(riskID, exposureProbability, exposureImpact); err != nil {
		t.Fatalf("assess %s: %v", riskID, err)
	}
	if err := r.AdvanceToMonitoring(riskID); err != nil {
		t.Fatalf("monitor %s: %v", riskID, err)
	}
}

func TestConcurrentSameKeyTriggerIsIdempotent(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	extraRegisterMonitoring(t, r, "risk-concurrent", 4, 3)

	const workers = 32
	start := make(chan struct{})
	cases := make(chan impl.BlockingCase, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			blockingCase, err := r.Trigger("risk-concurrent", "evt-shared")
			if err != nil {
				errs <- err
				return
			}
			cases <- blockingCase
		}()
	}
	close(start)
	wg.Wait()
	close(cases)
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent trigger error: %v", err)
	}
	var firstID string
	for blockingCase := range cases {
		if firstID == "" {
			firstID = blockingCase.ID
		}
		if blockingCase.ID != firstID {
			t.Fatalf("case id = %q, want %q", blockingCase.ID, firstID)
		}
	}
	if got := len(r.BlockingCases()); got != 1 {
		t.Fatalf("blocking case count = %d, want 1", got)
	}
	events, err := r.Events("risk-concurrent")
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	triggered := 0
	for _, event := range events {
		if event.Kind == "triggered" {
			triggered++
		}
	}
	if triggered != 1 {
		t.Fatalf("triggered event count = %d, want 1", triggered)
	}
}

func TestConcurrentEventKeyConflictAcrossRisks(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	extraRegisterMonitoring(t, r, "risk-a", 4, 3)
	extraRegisterMonitoring(t, r, "risk-b", 3, 4)

	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, riskID := range []string{"risk-a", "risk-b"} {
		riskID := riskID
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := r.Trigger(riskID, "evt-conflict")
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	successes := 0
	conflicts := 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrEventKeyConflict):
			conflicts++
		default:
			t.Fatalf("unexpected trigger error: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes=%d conflicts=%d, want 1 and 1", successes, conflicts)
	}
	if got := len(r.BlockingCases()); got != 1 {
		t.Fatalf("blocking case count = %d, want 1", got)
	}
}

func TestExportIsSerializedWithTrigger(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	extraRegisterMonitoring(t, r, "risk-export", 4, 3)

	const exports = 100
	triggerErrors := make(chan error, 1)
	triggerDone := make(chan struct{})
	go func() {
		defer close(triggerDone)
		for i := 0; i < exports; i++ {
			if _, err := r.Trigger("risk-export", "evt-export"); err != nil {
				triggerErrors <- err
				return
			}
		}
	}()

	for i := 0; i < exports; i++ {
		data, err := r.Export()
		if err != nil {
			t.Fatalf("export %d: %v", i, err)
		}
		restored := impl.NewProjectRiskRegister()
		if err := restored.Restore(data); err != nil {
			t.Fatalf("restore %d: %v", i, err)
		}
		record, err := restored.Risk("risk-export")
		if err != nil {
			t.Fatalf("restored risk %d: %v", i, err)
		}
		_, hasCase, err := restored.BlockingCaseOf("risk-export")
		if err != nil {
			t.Fatalf("restored case %d: %v", i, err)
		}
		events, err := restored.Events("risk-export")
		if err != nil {
			t.Fatalf("restored events %d: %v", i, err)
		}
		hasTriggeredEvent := false
		for _, event := range events {
			if event.Kind == "triggered" {
				hasTriggeredEvent = true
			}
		}
		switch record.Status {
		case impl.RiskStatusMonitoring:
			if hasCase || hasTriggeredEvent {
				t.Fatalf("export %d has partial trigger state", i)
			}
		case impl.RiskStatusTriggered:
			if !hasCase || !hasTriggeredEvent {
				t.Fatalf("export %d has incomplete trigger state", i)
			}
		default:
			t.Fatalf("export %d status = %q", i, record.Status)
		}
	}

	<-triggerDone
	close(triggerErrors)
	for err := range triggerErrors {
		t.Fatalf("trigger during export: %v", err)
	}
}

func TestRestorePreservesSidePathsAndContinuesEventSequence(t *testing.T) {
	r := impl.NewProjectRiskRegister()
	extraRegisterMonitoring(t, r, "risk-restore", 4, 3)
	if err := r.LinkTask("risk-restore", "task-extra"); err != nil {
		t.Fatalf("link task: %v", err)
	}
	if _, err := r.Trigger("risk-restore", "evt-restore"); err != nil {
		t.Fatalf("trigger: %v", err)
	}
	if err := r.ResolveCase("risk-restore"); err != nil {
		t.Fatalf("resolve case: %v", err)
	}

	data, err := r.Export()
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	restored := impl.NewProjectRiskRegister()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}

	record, err := restored.Risk("risk-restore")
	if err != nil {
		t.Fatalf("restored risk: %v", err)
	}
	if record.Status != impl.RiskStatusTriggered {
		t.Fatalf("restored status = %q, want triggered", record.Status)
	}
	if len(record.Tasks) != 1 || record.Tasks[0] != "task-extra" {
		t.Fatalf("restored tasks = %v", record.Tasks)
	}
	blockingCase, ok, err := restored.BlockingCaseOf("risk-restore")
	if err != nil || !ok || blockingCase.Status != impl.CaseStatusResolved {
		t.Fatalf("restored case = %+v ok=%v err=%v", blockingCase, ok, err)
	}

	dataAgain, err := restored.Export()
	if err != nil {
		t.Fatalf("re-export: %v", err)
	}
	if !bytes.Equal(data, dataAgain) {
		t.Fatalf("restore/export is not stable")
	}

	before, err := restored.Events("risk-restore")
	if err != nil {
		t.Fatalf("events before close: %v", err)
	}
	if before[len(before)-1].Kind != "triggered" {
		t.Fatalf("last event before close = %q, want triggered", before[len(before)-1].Kind)
	}
	if err := restored.Close("risk-restore", "  carol  "); err != nil {
		t.Fatalf("close after restore: %v", err)
	}
	after, err := restored.Events("risk-restore")
	if err != nil {
		t.Fatalf("events after close: %v", err)
	}
	if len(after) != len(before)+1 || after[len(after)-1].Kind != "closed" {
		t.Fatalf("events after close = %+v, want appended closed event", after)
	}
	if after[len(after)-1].Seq != before[len(before)-1].Seq+1 {
		t.Fatalf("closed event seq = %d, want %d", after[len(after)-1].Seq, before[len(before)-1].Seq+1)
	}
}
