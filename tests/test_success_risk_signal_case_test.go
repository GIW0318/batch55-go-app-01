package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-success-02"
)

var riskBase = time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)

func newRiskService(t *testing.T) *impl.SuccessRiskSignalCase {
	t.Helper()
	return impl.NewSuccessRiskSignalCase(10)
}

func ingestRiskSignal(t *testing.T, service *impl.SuccessRiskSignalCase, key, signalType string, weight int, expiresAt time.Time) impl.RiskSignal {
	t.Helper()
	signal, err := service.IngestSignal("acct-1", key, signalType, "billing-feed", weight, expiresAt, riskBase)
	if err != nil {
		t.Fatalf("IngestSignal(%q) failed: %v", key, err)
	}
	return signal
}

func openRiskCase(t *testing.T, service *impl.SuccessRiskSignalCase) impl.RiskCase {
	t.Helper()
	riskCase, err := service.OpenCase("acct-1", riskBase)
	if err != nil {
		t.Fatalf("OpenCase failed: %v", err)
	}
	return riskCase
}

func TestLowWeightSignalDoesNotOpenCase(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 4, time.Time{})
	weight, err := service.Accumulate("acct-1", riskBase)
	if err != nil {
		t.Fatalf("Accumulate failed: %v", err)
	}
	if weight != 4 {
		t.Fatalf("weight = %d, want 4", weight)
	}
	riskCase, ok := service.Case("acct-1")
	if !ok {
		t.Fatal("case not found")
	}
	if riskCase.State != impl.CaseStateObserving {
		t.Fatalf("state = %q, want observing", riskCase.State)
	}
	if riskCase.ActiveWeight != 4 || riskCase.SignalCount != 1 {
		t.Fatalf("case = %+v, want weight 4 and one signal", riskCase)
	}
}

func TestOpenBelowThresholdRejected(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 4, time.Time{})
	if _, err := service.OpenCase("acct-1", riskBase); !errors.Is(err, impl.ErrThresholdNotMet) {
		t.Fatalf("OpenCase error = %v, want ErrThresholdNotMet", err)
	}
}

func TestThresholdOpensCase(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 4, time.Time{})
	ingestRiskSignal(t, service, "sig-b", "login", 3, time.Time{})
	ingestRiskSignal(t, service, "sig-c", "usage", 3, time.Time{})
	riskCase := openRiskCase(t, service)
	if riskCase.State != impl.CaseStateOpen {
		t.Fatalf("state = %q, want open", riskCase.State)
	}
	if riskCase.ActiveWeight != 10 {
		t.Fatalf("active weight = %d, want 10", riskCase.ActiveWeight)
	}
	if riskCase.SignalCount != 3 {
		t.Fatalf("signal count = %d, want 3", riskCase.SignalCount)
	}
	if riskCase.CaseID == "" {
		t.Fatal("case id is empty")
	}
	payload, err := service.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(payload) == 0 {
		t.Fatal("snapshot payload is empty")
	}
	restored := impl.NewSuccessRiskSignalCase(10)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	restoredCase, ok := restored.Case("acct-1")
	if !ok {
		t.Fatal("restored case not found")
	}
	if restoredCase.State != riskCase.State || restoredCase.ActiveWeight != 10 || restoredCase.SignalCount != 3 {
		t.Fatalf("restored case = %+v, want state %q weight 10 count 3", restoredCase, riskCase.State)
	}
	restoredWeight, err := restored.Accumulate("acct-1", riskBase)
	if err != nil {
		t.Fatalf("restored Accumulate failed: %v", err)
	}
	if restoredWeight != 10 {
		t.Fatalf("restored weight = %d, want 10", restoredWeight)
	}
	signal, ok := restored.Signal("sig-a")
	if !ok || !signal.Active || signal.Weight != 4 {
		t.Fatalf("restored signal = %+v, ok = %v, want active sig-a with weight 4", signal, ok)
	}
}

func TestDuplicateSignalKeyIsIdempotent(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 4, time.Time{})
	ingestRiskSignal(t, service, "sig-a", "billing", 99, time.Time{})
	weight, err := service.Accumulate("acct-1", riskBase)
	if err != nil {
		t.Fatalf("Accumulate failed: %v", err)
	}
	if weight != 4 {
		t.Fatalf("weight = %d, want 4", weight)
	}
	contributions, _, err := service.ExplainRisk("acct-1")
	if err != nil {
		t.Fatalf("ExplainRisk failed: %v", err)
	}
	if len(contributions) != 1 {
		t.Fatalf("contributions = %d, want 1", len(contributions))
	}
}

func TestResolveSignalReducesWeightOnly(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 6, time.Time{})
	ingestRiskSignal(t, service, "sig-b", "login", 4, time.Time{})
	openRiskCase(t, service)
	if err := service.ResolveSignal("sig-b", riskBase.Add(time.Hour)); err != nil {
		t.Fatalf("ResolveSignal failed: %v", err)
	}
	weight, err := service.Accumulate("acct-1", riskBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("Accumulate failed: %v", err)
	}
	if weight != 6 {
		t.Fatalf("weight = %d, want 6", weight)
	}
	riskCase, ok := service.Case("acct-1")
	if !ok {
		t.Fatal("case not found")
	}
	if riskCase.State != impl.CaseStateProcessing {
		t.Fatalf("state = %q, want processing", riskCase.State)
	}
}

func TestExpireSignalsReducesWeightOnly(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-exp", "billing", 4, riskBase.Add(time.Hour))
	ingestRiskSignal(t, service, "sig-keep", "login", 6, time.Time{})
	openRiskCase(t, service)
	expired, err := service.ExpireSignals("acct-1", riskBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("ExpireSignals failed: %v", err)
	}
	if len(expired) != 1 || expired[0] != "sig-exp" {
		t.Fatalf("expired = %v, want [sig-exp]", expired)
	}
	weight, err := service.Accumulate("acct-1", riskBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Accumulate failed: %v", err)
	}
	if weight != 6 {
		t.Fatalf("weight = %d, want 6", weight)
	}
	riskCase, ok := service.Case("acct-1")
	if !ok {
		t.Fatal("case not found")
	}
	if riskCase.State != impl.CaseStateProcessing {
		t.Fatalf("state = %q, want processing", riskCase.State)
	}
	signal, ok := service.Signal("sig-exp")
	if !ok {
		t.Fatal("expired signal not found")
	}
	if signal.Active {
		t.Fatal("expired signal still active")
	}
}

func TestCloseWithActiveSignalsRejected(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 6, time.Time{})
	ingestRiskSignal(t, service, "sig-b", "login", 4, time.Time{})
	openRiskCase(t, service)
	if _, err := service.CloseCase("acct-1", "manual", riskBase.Add(time.Hour)); !errors.Is(err, impl.ErrCaseNotClosable) {
		t.Fatalf("CloseCase error = %v, want ErrCaseNotClosable", err)
	}
}

func TestCloseWithEmptyActiveSetSucceeds(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 6, time.Time{})
	ingestRiskSignal(t, service, "sig-b", "login", 4, time.Time{})
	openRiskCase(t, service)
	if err := service.ResolveSignal("sig-a", riskBase.Add(time.Hour)); err != nil {
		t.Fatalf("ResolveSignal(sig-a) failed: %v", err)
	}
	if err := service.ResolveSignal("sig-b", riskBase.Add(time.Hour)); err != nil {
		t.Fatalf("ResolveSignal(sig-b) failed: %v", err)
	}
	closed, err := service.CloseCase("acct-1", "all_signals_resolved", riskBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("CloseCase failed: %v", err)
	}
	if closed.State != impl.CaseStateResolved {
		t.Fatalf("state = %q, want resolved", closed.State)
	}
	if closed.CloseBasis != "all_signals_resolved" {
		t.Fatalf("close basis = %q", closed.CloseBasis)
	}
	if closed.ClosedAt.IsZero() {
		t.Fatal("closed at is zero")
	}
}

func TestRenewalSuccessForceCloses(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 6, time.Time{})
	ingestRiskSignal(t, service, "sig-b", "login", 4, time.Time{})
	openRiskCase(t, service)
	closed, err := service.RecordRenewalOutcome("acct-1", impl.RenewalSuccess, riskBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("RecordRenewalOutcome failed: %v", err)
	}
	if closed.State != impl.CaseStateResolved {
		t.Fatalf("state = %q, want resolved", closed.State)
	}
	if closed.CloseBasis != "renewal_success" {
		t.Fatalf("close basis = %q, want renewal_success", closed.CloseBasis)
	}
	weight, err := service.Accumulate("acct-1", riskBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Accumulate failed: %v", err)
	}
	if weight != 0 {
		t.Fatalf("weight after renewal success = %d, want 0", weight)
	}
}

func TestRenewalFailureThenChurned(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 10, time.Time{})
	openRiskCase(t, service)
	recorded, err := service.RecordRenewalOutcome("acct-1", impl.RenewalFailure, riskBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("RecordRenewalOutcome failed: %v", err)
	}
	if recorded.State != impl.CaseStateOpen {
		t.Fatalf("state after failure = %q, want open", recorded.State)
	}
	if recorded.Renewal != impl.RenewalFailure {
		t.Fatalf("renewal = %q, want failure", recorded.Renewal)
	}
	churned, err := service.MarkChurned("acct-1", "renewal_final_failure", riskBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("MarkChurned failed: %v", err)
	}
	if churned.State != impl.CaseStateChurned {
		t.Fatalf("state = %q, want churned", churned.State)
	}
	if churned.CloseBasis != "renewal_final_failure" {
		t.Fatalf("close basis = %q", churned.CloseBasis)
	}
	payload, err := service.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSuccessRiskSignalCase(10)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	restoredCase, ok := restored.Case("acct-1")
	if !ok {
		t.Fatal("restored case not found")
	}
	if restoredCase.State != impl.CaseStateChurned || restoredCase.Renewal != impl.RenewalFailure || restoredCase.CloseBasis != "renewal_final_failure" {
		t.Fatalf("restored case = %+v, want churned with renewal failure", restoredCase)
	}
	if _, err := restored.OpenCase("acct-1", riskBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrCaseTerminal) {
		t.Fatalf("restored OpenCase error = %v, want ErrCaseTerminal", err)
	}
}

func TestChurnedCaseRejectsOpen(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 10, time.Time{})
	openRiskCase(t, service)
	if _, err := service.MarkChurned("acct-1", "customer_cancelled", riskBase.Add(time.Hour)); err != nil {
		t.Fatalf("MarkChurned failed: %v", err)
	}
	ingestRiskSignal(t, service, "sig-b", "login", 10, time.Time{})
	if _, err := service.OpenCase("acct-1", riskBase.Add(2*time.Hour)); !errors.Is(err, impl.ErrCaseTerminal) {
		t.Fatalf("OpenCase error = %v, want ErrCaseTerminal", err)
	}
}

func TestFalsePositiveBlocksSameType(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 10, time.Time{})
	openRiskCase(t, service)
	if _, err := service.MarkFalsePositive("acct-1", riskBase.Add(time.Hour)); err != nil {
		t.Fatalf("MarkFalsePositive failed: %v", err)
	}
	ingestRiskSignal(t, service, "sig-b", "billing", 10, time.Time{})
	if _, err := service.OpenCase("acct-1", riskBase.Add(24*time.Hour)); !errors.Is(err, impl.ErrFalsePositiveCooldown) {
		t.Fatalf("OpenCase error = %v, want ErrFalsePositiveCooldown", err)
	}
	payload, err := service.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSuccessRiskSignalCase(10)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if _, err := restored.OpenCase("acct-1", riskBase.Add(24*time.Hour)); !errors.Is(err, impl.ErrFalsePositiveCooldown) {
		t.Fatalf("restored OpenCase error = %v, want ErrFalsePositiveCooldown", err)
	}
	if err := restored.Restore([]byte("{not-a-risk-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(corrupt) error = %v, want ErrBadSnapshot", err)
	}
}

func TestDifferentTypeCanReopenDuringCooldown(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-a", "billing", 10, time.Time{})
	first := openRiskCase(t, service)
	if _, err := service.MarkFalsePositive("acct-1", riskBase.Add(time.Hour)); err != nil {
		t.Fatalf("MarkFalsePositive failed: %v", err)
	}
	ingestRiskSignal(t, service, "sig-b", "usage", 10, time.Time{})
	reopened, err := service.OpenCase("acct-1", riskBase.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("OpenCase with a different type failed: %v", err)
	}
	if reopened.State != impl.CaseStateOpen {
		t.Fatalf("state = %q, want open", reopened.State)
	}
	if reopened.CaseID == first.CaseID {
		t.Fatalf("case id = %q, want a new case", reopened.CaseID)
	}
}

func TestActiveSignalLimitEnforced(t *testing.T) {
	service := newRiskService(t)
	for i := 0; i < impl.MaxActiveSignals; i++ {
		key := "sig-" + string(rune('a'+i%26)) + "-" + string(rune('a'+i/26))
		ingestRiskSignal(t, service, key, "billing", 1, time.Time{})
	}
	if _, err := service.IngestSignal("acct-1", "sig-over", "billing", "billing-feed", 1, time.Time{}, riskBase); !errors.Is(err, impl.ErrSignalLimit) {
		t.Fatalf("IngestSignal error = %v, want ErrSignalLimit", err)
	}
}

func TestExplainRiskListsContributionsAndBasis(t *testing.T) {
	service := newRiskService(t)
	ingestRiskSignal(t, service, "sig-b", "login", 4, time.Time{})
	ingestRiskSignal(t, service, "sig-a", "billing", 6, time.Time{})
	openRiskCase(t, service)
	if _, err := service.MarkFalsePositive("acct-1", riskBase.Add(time.Hour)); err != nil {
		t.Fatalf("MarkFalsePositive failed: %v", err)
	}
	contributions, basis, err := service.ExplainRisk("acct-1")
	if err != nil {
		t.Fatalf("ExplainRisk failed: %v", err)
	}
	if len(contributions) != 2 {
		t.Fatalf("contribution count = %d, want 2", len(contributions))
	}
	if contributions[0].SignalKey != "sig-a" || contributions[0].Weight != 6 {
		t.Fatalf("first contribution = %+v, want sig-a weight 6", contributions[0])
	}
	if contributions[1].SignalKey != "sig-b" || contributions[1].Weight != 4 {
		t.Fatalf("second contribution = %+v, want sig-b weight 4", contributions[1])
	}
	if basis != "false_positive" {
		t.Fatalf("basis = %q, want false_positive", basis)
	}
}
