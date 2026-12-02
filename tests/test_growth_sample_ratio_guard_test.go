package task

import (
	"errors"
	"strconv"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-growth-06"
)

func registeredGuard(t *testing.T) *impl.GrowthSampleRatioGuard {
	t.Helper()
	guard := impl.NewGrowthSampleRatioGuard()
	cfg := impl.ExperimentConfig{
		Variants: []impl.VariantShare{
			{Variant: "A", ShareBasisPoints: 5000},
			{Variant: "B", ShareBasisPoints: 5000},
		},
		DeviationThresholdBasisPoints:    500,
		CompletenessToleranceBasisPoints: 100,
	}
	if err := guard.RegisterExperiment("exp-1", cfg); err != nil {
		t.Fatalf("register experiment: %v", err)
	}
	return guard
}

func equalCounts(a, b int) (map[string]int, map[string]int) {
	expected := map[string]int{"A": a, "B": b}
	recorded := map[string]int{"A": a, "B": b}
	return expected, recorded
}

func TestRegisterExperimentOnce(t *testing.T) {
	guard := registeredGuard(t)
	if !guard.EnrollmentOpen("exp-1") {
		t.Fatalf("enrollment closed after registration")
	}
	cfg := impl.ExperimentConfig{
		Variants: []impl.VariantShare{
			{Variant: "A", ShareBasisPoints: 5000},
			{Variant: "B", ShareBasisPoints: 5000},
		},
		DeviationThresholdBasisPoints:    500,
		CompletenessToleranceBasisPoints: 100,
	}
	err := guard.RegisterExperiment("exp-1", cfg)
	if !errors.Is(err, impl.ErrExperimentExists) {
		t.Fatalf("duplicate register err = %v, want ErrExperimentExists", err)
	}
}

func TestInvalidVariantShareSumRejected(t *testing.T) {
	guard := impl.NewGrowthSampleRatioGuard()
	err := guard.RegisterExperiment("exp-bad", impl.ExperimentConfig{
		Variants: []impl.VariantShare{
			{Variant: "A", ShareBasisPoints: 5000},
			{Variant: "B", ShareBasisPoints: 4000},
		},
		DeviationThresholdBasisPoints:    500,
		CompletenessToleranceBasisPoints: 100,
	})
	if !errors.Is(err, impl.ErrInvalidRatio) {
		t.Fatalf("register err = %v, want ErrInvalidRatio", err)
	}
}

func TestInvalidDeviationThresholdRejected(t *testing.T) {
	guard := impl.NewGrowthSampleRatioGuard()
	err := guard.RegisterExperiment("exp-bad", impl.ExperimentConfig{
		Variants: []impl.VariantShare{
			{Variant: "A", ShareBasisPoints: 5000},
			{Variant: "B", ShareBasisPoints: 5000},
		},
		DeviationThresholdBasisPoints:    0,
		CompletenessToleranceBasisPoints: 100,
	})
	if !errors.Is(err, impl.ErrInvalidThreshold) {
		t.Fatalf("register err = %v, want ErrInvalidThreshold", err)
	}
}

func TestCheckWindowUnknownExperiment(t *testing.T) {
	guard := impl.NewGrowthSampleRatioGuard()
	expected, recorded := equalCounts(1000, 1000)
	_, err := guard.CheckWindow("missing", 1, expected, recorded)
	if !errors.Is(err, impl.ErrExperimentNotFound) {
		t.Fatalf("check err = %v, want ErrExperimentNotFound", err)
	}
}

func TestCheckWindowRejectsSkippedWindow(t *testing.T) {
	guard := registeredGuard(t)
	expected, recorded := equalCounts(1000, 1000)
	_, err := guard.CheckWindow("exp-1", 2, expected, recorded)
	if !errors.Is(err, impl.ErrWindowOutOfOrder) {
		t.Fatalf("check window 2 err = %v, want ErrWindowOutOfOrder", err)
	}
}

func TestBalancedWindowIsNormal(t *testing.T) {
	guard := registeredGuard(t)
	expected, recorded := equalCounts(1000, 1000)
	check, err := guard.CheckWindow("exp-1", 1, expected, recorded)
	if err != nil {
		t.Fatalf("check window: %v", err)
	}
	if !check.Complete {
		t.Fatalf("complete = false, want true")
	}
	if check.Status != impl.WindowNormal || check.Imbalanced || check.Streak != 0 {
		t.Fatalf("check = %+v, want normal with streak 0", check)
	}
	if check.ExpectedTotal != 2000 || check.RecordedTotal != 2000 {
		t.Fatalf("totals = %d/%d, want 2000/2000", check.ExpectedTotal, check.RecordedTotal)
	}
}

func TestSingleImbalanceOnlySuspected(t *testing.T) {
	guard := registeredGuard(t)
	expected, recorded := equalCounts(1200, 800)
	check, err := guard.CheckWindow("exp-1", 1, expected, recorded)
	if err != nil {
		t.Fatalf("check window: %v", err)
	}
	if check.Status != impl.WindowSuspected || !check.Imbalanced {
		t.Fatalf("check = %+v, want suspected imbalance", check)
	}
	if check.Direction != "over:A" || check.Streak != 1 {
		t.Fatalf("direction = %q streak = %d, want over:A and 1", check.Direction, check.Streak)
	}
	if !guard.EnrollmentOpen("exp-1") {
		t.Fatalf("single imbalance paused enrollment")
	}
}

func TestCheckWindowRejectsRepeatedWindow(t *testing.T) {
	guard := registeredGuard(t)
	expected, recorded := equalCounts(1000, 1000)
	if _, err := guard.CheckWindow("exp-1", 1, expected, recorded); err != nil {
		t.Fatalf("first check window: %v", err)
	}
	_, err := guard.CheckWindow("exp-1", 1, expected, recorded)
	if !errors.Is(err, impl.ErrWindowAlreadyChecked) {
		t.Fatalf("repeated check err = %v, want ErrWindowAlreadyChecked", err)
	}
}

func TestThreeConsecutiveImbalancesVoidExperiment(t *testing.T) {
	guard := registeredGuard(t)
	for window := 1; window <= 3; window++ {
		expected, recorded := equalCounts(1200, 800)
		check, err := guard.CheckWindow("exp-1", window, expected, recorded)
		if err != nil {
			t.Fatalf("check window %d: %v", window, err)
		}
		if check.Streak != window {
			t.Fatalf("window %d streak = %d, want %d", window, check.Streak, window)
		}
	}
	flag, err := guard.FlagImbalance("exp-1", 3)
	if err != nil {
		t.Fatalf("flag imbalance: %v", err)
	}
	if !flag.Confirmed || flag.Streak != 3 {
		t.Fatalf("flag = %+v, want confirmed streak 3", flag)
	}
	verdict, err := guard.ConfirmInvalid("exp-1")
	if err != nil {
		t.Fatalf("confirm invalid: %v", err)
	}
	if verdict.Status != impl.ExperimentVoided || verdict.Reason != impl.VoidReasonRatioImbalance {
		t.Fatalf("verdict = %+v, want voided by ratio imbalance", verdict)
	}
	if verdict.Conclusion != impl.ConclusionUnavailable {
		t.Fatalf("conclusion = %q, want unavailable", verdict.Conclusion)
	}
	if guard.EnrollmentOpen("exp-1") {
		t.Fatalf("enrollment still open after void")
	}
	conclusion, err := guard.Conclusion("exp-1")
	if err != nil {
		t.Fatalf("conclusion: %v", err)
	}
	if conclusion.Status != impl.ConclusionUnavailable {
		t.Fatalf("conclusion status = %q, want unavailable", conclusion.Status)
	}
}

func TestOppositeDirectionResetsStreak(t *testing.T) {
	guard := registeredGuard(t)
	windows := [][2]int{{1200, 800}, {800, 1200}, {1200, 800}}
	for i, counts := range windows {
		expected, recorded := equalCounts(counts[0], counts[1])
		check, err := guard.CheckWindow("exp-1", i+1, expected, recorded)
		if err != nil {
			t.Fatalf("check window %d: %v", i+1, err)
		}
		if check.Streak != 1 {
			t.Fatalf("window %d streak = %d, want 1", i+1, check.Streak)
		}
	}
	_, err := guard.ConfirmInvalid("exp-1")
	if !errors.Is(err, impl.ErrInsufficientWindows) {
		t.Fatalf("confirm err = %v, want ErrInsufficientWindows", err)
	}
	if !guard.EnrollmentOpen("exp-1") {
		t.Fatalf("opposite directions paused enrollment")
	}
}

func TestDeviationAtThresholdIsNormal(t *testing.T) {
	guard := impl.NewGrowthSampleRatioGuard()
	cfg := impl.ExperimentConfig{
		Variants: []impl.VariantShare{
			{Variant: "A", ShareBasisPoints: 5000},
			{Variant: "B", ShareBasisPoints: 5000},
		},
		DeviationThresholdBasisPoints:    250,
		CompletenessToleranceBasisPoints: 100,
	}
	if err := guard.RegisterExperiment("exp-boundary", cfg); err != nil {
		t.Fatalf("register experiment: %v", err)
	}
	expected, recorded := equalCounts(1050, 950)
	check, err := guard.CheckWindow("exp-boundary", 1, expected, recorded)
	if err != nil {
		t.Fatalf("check window: %v", err)
	}
	if check.Status != impl.WindowNormal || check.Imbalanced {
		t.Fatalf("check = %+v, want normal at threshold boundary", check)
	}
}

func TestFlagImbalanceBeforeCheckRejected(t *testing.T) {
	guard := registeredGuard(t)
	_, err := guard.FlagImbalance("exp-1", 1)
	if !errors.Is(err, impl.ErrWindowNotChecked) {
		t.Fatalf("flag err = %v, want ErrWindowNotChecked", err)
	}
}

func TestWindowBelowMinimumSampleIsInsufficient(t *testing.T) {
	guard := registeredGuard(t)
	expected, recorded := equalCounts(450, 450)
	check, err := guard.CheckWindow("exp-1", 1, expected, recorded)
	if err != nil {
		t.Fatalf("check window: %v", err)
	}
	if check.Status != impl.WindowInsufficient || check.RecordedTotal != 900 {
		t.Fatalf("check = %+v, want insufficient with total 900", check)
	}
	if check.Streak != 0 || check.Imbalanced {
		t.Fatalf("check = %+v, want clear streak and no imbalance", check)
	}
	if !guard.EnrollmentOpen("exp-1") {
		t.Fatalf("insufficient sample paused enrollment")
	}
}

func TestVoidIsIrreversibleAndNewExperimentIsIndependent(t *testing.T) {
	guard := registeredGuard(t)
	_, err := guard.VoidConclusion("exp-1", "")
	if !errors.Is(err, impl.ErrReasonRequired) {
		t.Fatalf("empty reason err = %v, want ErrReasonRequired", err)
	}
	verdict, err := guard.VoidConclusion("exp-1", "manual audit hold")
	if err != nil {
		t.Fatalf("void conclusion: %v", err)
	}
	if verdict.Status != impl.ExperimentVoided || verdict.Reason != "manual audit hold" {
		t.Fatalf("verdict = %+v, want voided with manual reason", verdict)
	}
	if guard.EnrollmentOpen("exp-1") {
		t.Fatalf("enrollment open after manual void")
	}
	err = guard.ResumeEnrollment("exp-1")
	if !errors.Is(err, impl.ErrExperimentVoided) {
		t.Fatalf("resume err = %v, want ErrExperimentVoided", err)
	}
	cfg := impl.ExperimentConfig{
		Variants: []impl.VariantShare{
			{Variant: "A", ShareBasisPoints: 5000},
			{Variant: "B", ShareBasisPoints: 5000},
		},
		DeviationThresholdBasisPoints:    500,
		CompletenessToleranceBasisPoints: 100,
	}
	if err := guard.RegisterExperiment("exp-2", cfg); err != nil {
		t.Fatalf("register new experiment: %v", err)
	}
	if !guard.EnrollmentOpen("exp-2") {
		t.Fatalf("new experiment enrollment closed")
	}
}

func TestConcurrentAssignmentsCountedOnce(t *testing.T) {
	guard := registeredGuard(t)
	const workers = 100
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			errs <- guard.RecordAssignment("exp-1", "assignment-"+strconv.Itoa(n), "A")
		}(i)
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("record assignment err = %v", err)
		}
	}
	if got := guard.AssignmentCount("exp-1", "A"); got != workers {
		t.Fatalf("assignment count = %d, want %d", got, workers)
	}
	if got := guard.AssignmentCount("exp-1", "B"); got != 0 {
		t.Fatalf("variant B assignment count = %d, want 0", got)
	}
}
