package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-growth-06"
)

func zzSpecGuard(t *testing.T, threshold, tolerance int) *impl.GrowthSampleRatioGuard {
	t.Helper()
	guard := impl.NewGrowthSampleRatioGuard()
	cfg := impl.ExperimentConfig{
		Variants: []impl.VariantShare{
			{Variant: "A", ShareBasisPoints: 5000},
			{Variant: "B", ShareBasisPoints: 5000},
		},
		DeviationThresholdBasisPoints:    threshold,
		CompletenessToleranceBasisPoints: tolerance,
	}
	if err := guard.RegisterExperiment("zz-spec", cfg); err != nil {
		t.Fatalf("register: %v", err)
	}
	return guard
}

func zzEqual(a, b int) (map[string]int, map[string]int) {
	return map[string]int{"A": a, "B": b}, map[string]int{"A": a, "B": b}
}

func zzFindGap(report impl.CompletenessReport, source, variant string) *impl.Gap {
	for i := range report.Gaps {
		gap := &report.Gaps[i]
		if gap.Source == source && gap.Variant == variant {
			return gap
		}
	}
	return nil
}

func TestZZSpecCompletenessGapsIdentifyTotalAndVariant(t *testing.T) {
	guard := zzSpecGuard(t, 500, 100)
	expected := map[string]int{"A": 1000, "B": 1000}
	recorded := map[string]int{"A": 1000, "B": 200}
	check, err := guard.CheckWindow("zz-spec", 1, expected, recorded)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if check.Complete || check.Status != impl.WindowIncomplete || check.Streak != 0 || check.Imbalanced {
		t.Fatalf("check = %+v, want incomplete/reset", check)
	}
	report, err := guard.VerifyCompleteness("zz-spec", 1)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if report.Complete {
		t.Fatalf("report complete, want false")
	}
	total := zzFindGap(report, impl.GapSourceTotal, "")
	if total == nil || total.Expected != 2000 || total.Recorded != 1200 || total.Difference != -800 {
		t.Fatalf("total gap = %+v", total)
	}
	variantB := zzFindGap(report, impl.GapSourceVariant, "B")
	if variantB == nil || variantB.Expected != 1000 || variantB.Recorded != 200 || variantB.Difference != -800 {
		t.Fatalf("variant B gap = %+v", variantB)
	}
	if gapA := zzFindGap(report, impl.GapSourceVariant, "A"); gapA != nil {
		t.Fatalf("unchanged variant A should not produce a gap: %+v", gapA)
	}
	replay, err := guard.VerifyCompleteness("zz-spec", 1)
	if err != nil {
		t.Fatalf("replay verify: %v", err)
	}
	if !reflect.DeepEqual(replay.Gaps, report.Gaps) || replay.Complete != report.Complete {
		t.Fatalf("diagnostic replay diverged from settlement reconciliation")
	}
	flag, err := guard.FlagImbalance("zz-spec", 1)
	if err != nil || flag.Confirmed || flag.Streak != 0 || flag.Direction != "" {
		t.Fatalf("flag = %+v err=%v", flag, err)
	}
	if _, err := guard.ConfirmInvalid("zz-spec"); !errors.Is(err, impl.ErrInsufficientWindows) {
		t.Fatalf("confirm after incomplete = %v, want ErrInsufficientWindows", err)
	}
}

func TestZZSpecIncompleteWindowCannotBeSkipped(t *testing.T) {
	guard := zzSpecGuard(t, 500, 100)
	skew := func(w int) {
		expected, recorded := zzEqual(1200, 800)
		check, err := guard.CheckWindow("zz-spec", w, expected, recorded)
		if err != nil {
			t.Fatalf("window %d: %v", w, err)
		}
		if check.Status != impl.WindowSuspected || check.Direction != "over:A" {
			t.Fatalf("window %d = %+v", w, check)
		}
	}
	skew(1)
	skew(2)
	lostExpected := map[string]int{"A": 1000, "B": 1000}
	lostRecorded := map[string]int{"A": 1000, "B": 100}
	check, err := guard.CheckWindow("zz-spec", 3, lostExpected, lostRecorded)
	if err != nil {
		t.Fatalf("window 3: %v", err)
	}
	if check.Status != impl.WindowIncomplete || check.Streak != 0 {
		t.Fatalf("window 3 = %+v, want incomplete reset", check)
	}
	report, _ := guard.VerifyCompleteness("zz-spec", 3)
	if gap := zzFindGap(report, impl.GapSourceVariant, "B"); gap == nil || gap.Recorded != 100 {
		t.Fatalf("lost raw counts not retained: %+v", report.Gaps)
	}
	skew(4)
	skew(5)
	if _, err := guard.ConfirmInvalid("zz-spec"); !errors.Is(err, impl.ErrInsufficientWindows) {
		t.Fatalf("confirm at streak 2 = %v, want ErrInsufficientWindows", err)
	}
	skew(6)
	flag, err := guard.FlagImbalance("zz-spec", 6)
	if err != nil || !flag.Confirmed || flag.Streak != 3 {
		t.Fatalf("flag w6 = %+v err=%v", flag, err)
	}
	verdict, err := guard.ConfirmInvalid("zz-spec")
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if verdict.Status != impl.ExperimentVoided || verdict.Reason != impl.VoidReasonRatioImbalance || verdict.Window != 6 {
		t.Fatalf("verdict = %+v", verdict)
	}
	if guard.EnrollmentOpen("zz-spec") {
		t.Fatalf("enrollment open after auto void")
	}
	conclusion, err := guard.Conclusion("zz-spec")
	if err != nil || conclusion.Status != impl.ConclusionUnavailable || conclusion.Reason != impl.VoidReasonRatioImbalance {
		t.Fatalf("conclusion = %+v err=%v", conclusion, err)
	}
}

func TestZZSpecUnderDirectionChain(t *testing.T) {
	guard := zzSpecGuard(t, 500, 100)
	for w := 1; w <= 4; w++ {
		expected, recorded := zzEqual(800, 1200)
		check, err := guard.CheckWindow("zz-spec", w, expected, recorded)
		if err != nil {
			t.Fatalf("window %d: %v", w, err)
		}
		if check.Direction != "under:A" {
			t.Fatalf("window %d direction = %q", w, check.Direction)
		}
		wantStreak := w
		if w > 3 {
			wantStreak = 4
		}
		if check.Streak != wantStreak {
			t.Fatalf("window %d streak = %d want %d", w, check.Streak, wantStreak)
		}
	}
	verdict, err := guard.ConfirmInvalid("zz-spec")
	if err != nil || verdict.Window != 3 {
		t.Fatalf("confirm = %+v err=%v, want trigger window 3", verdict, err)
	}
}

func TestZZSpecInsufficientResetsAndKeepsCounts(t *testing.T) {
	guard := zzSpecGuard(t, 500, 100)
	skew := func(w int, a, b int) {
		expected, recorded := zzEqual(a, b)
		check, err := guard.CheckWindow("zz-spec", w, expected, recorded)
		if err != nil {
			t.Fatalf("window %d: %v", w, err)
		}
		if check.Streak != w {
			t.Fatalf("window %d streak = %d want %d", w, check.Streak, w)
		}
	}
	skew(1, 1200, 800)
	skew(2, 1200, 800)
	expected, recorded := zzEqual(450, 450)
	check, err := guard.CheckWindow("zz-spec", 3, expected, recorded)
	if err != nil {
		t.Fatalf("window 3: %v", err)
	}
	if check.Status != impl.WindowInsufficient || check.Complete != true || check.RecordedTotal != 900 || check.Streak != 0 {
		t.Fatalf("window 3 = %+v", check)
	}
	report, err := guard.VerifyCompleteness("zz-spec", 3)
	if err != nil || !report.Complete || len(report.Gaps) != 0 {
		t.Fatalf("insufficient window reconciliation = %+v err=%v", report, err)
	}
	expected4, recorded4 := zzEqual(1200, 800)
	check4, err := guard.CheckWindow("zz-spec", 4, expected4, recorded4)
	if err != nil {
		t.Fatalf("window 4: %v", err)
	}
	if check4.Streak != 1 || check4.Direction != "over:A" {
		t.Fatalf("window 4 after reset = %+v, want fresh streak 1", check4)
	}
	if _, err := guard.ConfirmInvalid("zz-spec"); !errors.Is(err, impl.ErrInsufficientWindows) {
		t.Fatalf("confirm after reset = %v", err)
	}
}

func TestZZSpecAssignmentDedupConflictAndConcurrency(t *testing.T) {
	guard := zzSpecGuard(t, 500, 100)
	if err := guard.RecordAssignment("zz-spec", "key-1", "A"); err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := guard.RecordAssignment("zz-spec", "key-1", "A"); err != nil {
		t.Fatalf("duplicate same variant: %v", err)
	}
	if got := guard.AssignmentCount("zz-spec", "A"); got != 1 {
		t.Fatalf("count A = %d want 1", got)
	}
	if err := guard.RecordAssignment("zz-spec", "key-1", "B"); !errors.Is(err, impl.ErrAssignmentConflict) {
		t.Fatalf("conflict err = %v", err)
	}
	if got := guard.AssignmentCount("zz-spec", "A"); got != 1 {
		t.Fatalf("conflict changed count A = %d", got)
	}
	if got := guard.AssignmentCount("zz-spec", "B"); got != 0 {
		t.Fatalf("conflict counted B = %d", got)
	}
	if err := guard.RecordAssignment("missing", "k", "A"); !errors.Is(err, impl.ErrExperimentNotFound) {
		t.Fatalf("unknown exp record err = %v", err)
	}
	if err := guard.RecordAssignment("zz-spec", "", "A"); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty key err = %v", err)
	}
	const workers = 64
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- guard.RecordAssignment("zz-spec", "shared-key", "A")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent duplicate record: %v", err)
		}
	}
	if got := guard.AssignmentCount("zz-spec", "A"); got != 2 {
		t.Fatalf("count A = %d want 2 (key-1 + shared-key)", got)
	}
}

func TestZZSpecPauseResumeAndVoidLifecycle(t *testing.T) {
	guard := zzSpecGuard(t, 500, 100)
	if err := guard.PauseEnrollment("zz-spec"); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if guard.EnrollmentOpen("zz-spec") {
		t.Fatalf("open after pause")
	}
	if err := guard.RecordAssignment("zz-spec", "a1", "A"); !errors.Is(err, impl.ErrEnrollmentClosed) {
		t.Fatalf("record while paused err = %v, want ErrEnrollmentClosed", err)
	}
	if err := guard.ResumeEnrollment("zz-spec"); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if !guard.EnrollmentOpen("zz-spec") {
		t.Fatalf("closed after resume")
	}
	if err := guard.RecordAssignment("zz-spec", "a1", "A"); err != nil {
		t.Fatalf("record after resume: %v", err)
	}
	if _, err := guard.VoidConclusion("zz-spec", "   "); !errors.Is(err, impl.ErrReasonRequired) {
		t.Fatalf("whitespace reason err = %v", err)
	}
	verdict, err := guard.VoidConclusion("zz-spec", "manual audit hold")
	if err != nil {
		t.Fatalf("manual void: %v", err)
	}
	if verdict.Status != impl.ExperimentVoided || verdict.Reason != "manual audit hold" || verdict.Conclusion != impl.ConclusionUnavailable {
		t.Fatalf("verdict = %+v", verdict)
	}
	if guard.EnrollmentOpen("zz-spec") {
		t.Fatalf("open after manual void")
	}
	if err := guard.ResumeEnrollment("zz-spec"); !errors.Is(err, impl.ErrExperimentVoided) {
		t.Fatalf("resume after void err = %v", err)
	}
	if err := guard.PauseEnrollment("zz-spec"); !errors.Is(err, impl.ErrExperimentVoided) {
		t.Fatalf("pause after void err = %v", err)
	}
	if err := guard.RecordAssignment("zz-spec", "a2", "B"); !errors.Is(err, impl.ErrExperimentVoided) {
		t.Fatalf("record after void err = %v", err)
	}
	if _, err := guard.VoidConclusion("zz-spec", "again"); !errors.Is(err, impl.ErrExperimentVoided) {
		t.Fatalf("repeat void err = %v", err)
	}
	if got := guard.AssignmentCount("zz-spec", "A"); got != 1 {
		t.Fatalf("assignments deleted by void, count A = %d", got)
	}
	conclusion, err := guard.Conclusion("zz-spec")
	if err != nil {
		t.Fatalf("conclusion: %v", err)
	}
	if conclusion.Status != impl.ConclusionUnavailable || conclusion.Reason != "manual audit hold" {
		t.Fatalf("conclusion = %+v", conclusion)
	}
	if conclusion.Enrolled["A"] != 1 {
		t.Fatalf("conclusion enrolled = %+v", conclusion.Enrolled)
	}
	conclusion.Enrolled["A"] = 999
	again, _ := guard.Conclusion("zz-spec")
	if again.Enrolled["A"] != 1 {
		t.Fatalf("returned map aliases internal state: %+v", again.Enrolled)
	}
}

func TestZZSpecEndExperimentStates(t *testing.T) {
	early := zzSpecGuard(t, 500, 100)
	view, err := early.EndExperiment("zz-spec")
	if err != nil {
		t.Fatalf("end empty: %v", err)
	}
	if view.Status != impl.ConclusionInsufficient {
		t.Fatalf("empty end status = %q want insufficient", view.Status)
	}
	conclusion, err := early.Conclusion("zz-spec")
	if err != nil || conclusion.Status != impl.ConclusionInsufficient {
		t.Fatalf("conclusion after end = %+v err=%v", conclusion, err)
	}

	balanced := zzSpecGuard(t, 500, 100)
	for w := 1; w <= 3; w++ {
		expected, recorded := zzEqual(1000, 1000)
		if _, err := balanced.CheckWindow("zz-spec", w, expected, recorded); err != nil {
			t.Fatalf("balanced window %d: %v", w, err)
		}
	}
	view, err = balanced.EndExperiment("zz-spec")
	if err != nil {
		t.Fatalf("end balanced: %v", err)
	}
	if view.Status != impl.ConclusionAvailable {
		t.Fatalf("balanced end status = %q want available", view.Status)
	}

	withOne := zzSpecGuard(t, 500, 100)
	expected, recorded := zzEqual(1000, 1000)
	if _, err := withOne.CheckWindow("zz-spec", 1, expected, recorded); err != nil {
		t.Fatalf("check: %v", err)
	}
	view, err = withOne.EndExperiment("zz-spec")
	if err != nil || view.Status != impl.ConclusionInsufficient {
		t.Fatalf("one-window end = %+v err=%v", view, err)
	}
	if _, err := withOne.EndExperiment("zz-spec"); err != nil {
		t.Fatalf("repeat end: %v", err)
	}
}

func TestZZSpecVerifyRequiresSettledWindow(t *testing.T) {
	guard := zzSpecGuard(t, 500, 100)
	if _, err := guard.VerifyCompleteness("zz-spec", 1); !errors.Is(err, impl.ErrWindowNotChecked) {
		t.Fatalf("verify unsettled err = %v", err)
	}
	if _, err := guard.VerifyCompleteness("missing", 1); !errors.Is(err, impl.ErrExperimentNotFound) {
		t.Fatalf("verify unknown exp err = %v", err)
	}
	if _, err := guard.FlagImbalance("zz-spec", 9); !errors.Is(err, impl.ErrWindowNotChecked) {
		t.Fatalf("flag missing window err = %v", err)
	}
}

func TestZZSpecConcurrentSameWindowSettlement(t *testing.T) {
	guard := zzSpecGuard(t, 500, 100)
	const workers = 32
	var wg sync.WaitGroup
	var mu sync.Mutex
	success, already := 0, 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			expected, recorded := zzEqual(1000, 1000)
			_, err := guard.CheckWindow("zz-spec", 1, expected, recorded)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, impl.ErrWindowAlreadyChecked):
				already++
			default:
				t.Errorf("concurrent check unexpected err: %v", err)
			}
		}()
	}
	wg.Wait()
	if success != 1 || already != workers-1 {
		t.Fatalf("settlement outcomes success=%d already=%d, want 1/%d", success, already, workers-1)
	}
	check, err := guard.FlagImbalance("zz-spec", 1)
	if err != nil || check.Confirmed || check.Streak != 0 || check.Direction != "" {
		t.Fatalf("flag after concurrent settle = %+v err=%v", check, err)
	}
}

func TestZZSpecToleranceBoundaryAndWithinToleranceGaps(t *testing.T) {
	guard := zzSpecGuard(t, 500, 100)
	expected := map[string]int{"A": 1000, "B": 1000}
	atBoundary := map[string]int{"A": 1000, "B": 990}
	check, err := guard.CheckWindow("zz-spec", 1, expected, atBoundary)
	if err != nil {
		t.Fatalf("boundary check: %v", err)
	}
	if !check.Complete || check.Status != impl.WindowNormal {
		t.Fatalf("exact tolerance boundary = %+v, want complete/normal", check)
	}
	report, _ := guard.VerifyCompleteness("zz-spec", 1)
	if gap := zzFindGap(report, impl.GapSourceVariant, "B"); gap == nil || gap.Difference != -10 {
		t.Fatalf("within-tolerance B gap missing: %+v", report.Gaps)
	}

	guard2 := zzSpecGuard(t, 500, 100)
	overBoundary := map[string]int{"A": 1000, "B": 989}
	check, err = guard2.CheckWindow("zz-spec", 1, expected, overBoundary)
	if err != nil {
		t.Fatalf("over boundary check: %v", err)
	}
	if check.Complete || check.Status != impl.WindowIncomplete {
		t.Fatalf("over tolerance = %+v, want incomplete", check)
	}
}

func TestZZSpecConcurrentReadersAndWritersRace(t *testing.T) {
	guard := zzSpecGuard(t, 500, 100)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_ = guard.RecordAssignment("zz-spec", "racer-"+zzSpecItoa(n), "A")
		}(i)
	}
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = guard.AssignmentCount("zz-spec", "A")
			_ = guard.EnrollmentOpen("zz-spec")
			_, _ = guard.Conclusion("zz-spec")
		}()
	}
	wg.Wait()
	if got := guard.AssignmentCount("zz-spec", "A"); got != 20 {
		t.Fatalf("racer count = %d want 20", got)
	}
}

func zzSpecItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
