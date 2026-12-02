package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-messaging-10"
)

var senderBase = time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)

func newSenderDesk(t *testing.T) *impl.MessagingSenderReputation {
	t.Helper()
	return impl.NewMessagingSenderReputation(impl.ReputationConfig{
		StableTier: 4,
		TierQuotas: map[int]int{
			1: 100,
			2: 500,
			3: 2000,
			4: 10000,
		},
		BounceRatePerMille:    30,
		ComplaintRatePerMille: 5,
		ObservationWindow:     7 * 24 * time.Hour,
	})
}

func mustVerifyDomain(t *testing.T, m *impl.MessagingSenderReputation, domain string) impl.SenderDomain {
	t.Helper()
	d, err := m.VerifyDomain(domain)
	if err != nil {
		t.Fatalf("VerifyDomain(%q) error: %v", domain, err)
	}
	return d
}

func TestRegisterDomainStartsPending(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	d, err := m.RegisterDomain("mail.example.com", "tenant-a")
	if err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	if d.State != impl.DomainStatePendingVerification || d.Tier != 0 {
		t.Fatalf("new domain = %+v, want pending with tier 0", d)
	}
	if got := m.RemainingQuota("mail.example.com"); got != 0 {
		t.Fatalf("pending domain remaining quota = %d, want 0", got)
	}
	if _, err := m.RegisterDomain("mail.example.com", "tenant-b"); !errors.Is(err, impl.ErrDomainExists) {
		t.Fatalf("duplicate domain error = %v, want %v", err, impl.ErrDomainExists)
	}
}

func TestSendRequiresVerifiedDomain(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	if _, err := m.AdmitSend("mail.example.com", 1); !errors.Is(err, impl.ErrDomainNotVerified) {
		t.Fatalf("send before verification error = %v, want %v", err, impl.ErrDomainNotVerified)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	decision, err := m.AdmitSend("mail.example.com", 50)
	if err != nil {
		t.Fatalf("send after verification error: %v", err)
	}
	if decision.Allowed != 50 {
		t.Fatalf("allowed after verification = %d, want 50", decision.Allowed)
	}
}

func TestVerifyDomainStartsWarming(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	d := mustVerifyDomain(t, m, "mail.example.com")
	if d.State != impl.DomainStateWarming || d.Tier != 1 || d.DailyQuota != 100 {
		t.Fatalf("verified domain = %+v, want warming tier 1 quota 100", d)
	}
	plan, err := m.PlanWarmup("mail.example.com")
	if err != nil {
		t.Fatalf("PlanWarmup error: %v", err)
	}
	if plan.Day != 1 || plan.Tier != 1 || plan.DailyQuota != 100 || plan.Remaining != 100 {
		t.Fatalf("first warmup plan = %+v, want day 1 tier 1 quota 100 remaining 100", plan)
	}
}

func TestAdmitSendCapsAtDailyQuota(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	decision, err := m.AdmitSend("mail.example.com", 500)
	if err != nil {
		t.Fatalf("AdmitSend error: %v", err)
	}
	if decision.Allowed != 100 || decision.Remaining != 0 {
		t.Fatalf("first send decision = %+v, want allowed 100 remaining 0", decision)
	}
}

func TestQuotaExhaustedDeniesSending(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	if _, err := m.AdmitSend("mail.example.com", 100); err != nil {
		t.Fatalf("exhausting AdmitSend error: %v", err)
	}
	decision, err := m.AdmitSend("mail.example.com", 1)
	if err != nil {
		t.Fatalf("second AdmitSend error: %v", err)
	}
	if decision.Allowed != 0 || decision.Remaining != 0 {
		t.Fatalf("decision after exhaustion = %+v, want allowed 0 remaining 0", decision)
	}
}

func TestWarmupAdvancesNextDay(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	m.SetNow(senderBase.Add(24 * time.Hour))
	plan, err := m.PlanWarmup("mail.example.com")
	if err != nil {
		t.Fatalf("PlanWarmup next day error: %v", err)
	}
	if plan.Day != 2 || plan.Tier != 2 || plan.DailyQuota != 500 || plan.Remaining != 500 {
		t.Fatalf("second day plan = %+v, want day 2 tier 2 quota 500 remaining 500", plan)
	}
	d, ok := m.DomainState("mail.example.com")
	if !ok || d.State != impl.DomainStateWarming || d.Tier != 2 {
		t.Fatalf("domain on second day = %+v ok=%v, want warming tier 2", d, ok)
	}
}

func TestPauseImmediatelyBlocksSending(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	paused, err := m.Pause("mail.example.com", "manual hold")
	if err != nil {
		t.Fatalf("Pause error: %v", err)
	}
	if paused.State != impl.DomainStatePaused {
		t.Fatalf("paused domain = %+v, want paused", paused)
	}
	if _, err := m.AdmitSend("mail.example.com", 1); !errors.Is(err, impl.ErrDomainPaused) {
		t.Fatalf("send while paused error = %v, want %v", err, impl.ErrDomainPaused)
	}
	if got := m.RemainingQuota("mail.example.com"); got != 0 {
		t.Fatalf("paused domain remaining quota = %d, want 0", got)
	}
}

func TestComplaintBreachDegradesAndFreezes(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	m.SetNow(senderBase.Add(48 * time.Hour))
	if _, err := m.PlanWarmup("mail.example.com"); err != nil {
		t.Fatalf("PlanWarmup day three error: %v", err)
	}
	state, err := m.RecordOutcome("mail.example.com", 1000, 10, 10)
	if err != nil {
		t.Fatalf("RecordOutcome error: %v", err)
	}
	if state.State != impl.DomainStateLimited || state.Tier != 2 || !state.Frozen {
		t.Fatalf("state after complaint breach = %+v, want limited tier 2 frozen", state)
	}
	if state.ComplaintRatePerMille != 10 {
		t.Fatalf("complaint rate = %d, want 10", state.ComplaintRatePerMille)
	}
	if got := m.RemainingQuota("mail.example.com"); got != 0 {
		t.Fatalf("remaining quota after breach = %d, want 0", got)
	}
	decision, err := m.AdmitSend("mail.example.com", 10)
	if err != nil {
		t.Fatalf("AdmitSend after breach error: %v", err)
	}
	if decision.Allowed != 0 || !decision.Frozen {
		t.Fatalf("send decision after breach = %+v, want allowed 0 frozen", decision)
	}
}

func TestBounceBreachDegrades(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	m.SetNow(senderBase.Add(24 * time.Hour))
	if _, err := m.PlanWarmup("mail.example.com"); err != nil {
		t.Fatalf("PlanWarmup day two error: %v", err)
	}
	state, err := m.RecordOutcome("mail.example.com", 1000, 50, 1)
	if err != nil {
		t.Fatalf("RecordOutcome error: %v", err)
	}
	if state.State != impl.DomainStateLimited || state.Tier != 1 {
		t.Fatalf("state after bounce breach = %+v, want limited tier 1", state)
	}
	if state.BounceRatePerMille != 50 {
		t.Fatalf("bounce rate = %d, want 50", state.BounceRatePerMille)
	}
}

func TestDegradeScopedToOneDomain(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("a.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain a error: %v", err)
	}
	if _, err := m.RegisterDomain("b.example.com", "tenant-b"); err != nil {
		t.Fatalf("RegisterDomain b error: %v", err)
	}
	mustVerifyDomain(t, m, "a.example.com")
	mustVerifyDomain(t, m, "b.example.com")
	m.SetNow(senderBase.Add(24 * time.Hour))
	if _, err := m.PlanWarmup("a.example.com"); err != nil {
		t.Fatalf("PlanWarmup a error: %v", err)
	}
	if _, err := m.PlanWarmup("b.example.com"); err != nil {
		t.Fatalf("PlanWarmup b error: %v", err)
	}
	if _, err := m.RecordOutcome("a.example.com", 1000, 50, 1); err != nil {
		t.Fatalf("RecordOutcome a error: %v", err)
	}
	if got := m.RemainingQuota("b.example.com"); got != 500 {
		t.Fatalf("healthy domain remaining quota = %d, want 500", got)
	}
	b, ok := m.DomainState("b.example.com")
	if !ok || b.State != impl.DomainStateWarming || b.Tier != 2 {
		t.Fatalf("healthy domain = %+v ok=%v, want warming tier 2", b, ok)
	}
}

func TestBeginObservationRequiresLimited(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	if _, err := m.BeginObservation("mail.example.com"); !errors.Is(err, impl.ErrObservationNotAllowed) {
		t.Fatalf("observation from warming error = %v, want %v", err, impl.ErrObservationNotAllowed)
	}
}

func TestFinishObservationRequiresWindow(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	m.SetNow(senderBase.Add(48 * time.Hour))
	if _, err := m.PlanWarmup("mail.example.com"); err != nil {
		t.Fatalf("PlanWarmup error: %v", err)
	}
	if _, err := m.RecordOutcome("mail.example.com", 1000, 0, 10); err != nil {
		t.Fatalf("RecordOutcome breach error: %v", err)
	}
	if _, err := m.BeginObservation("mail.example.com"); err != nil {
		t.Fatalf("BeginObservation error: %v", err)
	}
	if _, err := m.FinishObservation("mail.example.com"); !errors.Is(err, impl.ErrObservationWindow) {
		t.Fatalf("early FinishObservation error = %v, want %v", err, impl.ErrObservationWindow)
	}
	m.SetNow(senderBase.Add(48*time.Hour + 7*24*time.Hour))
	d, err := m.FinishObservation("mail.example.com")
	if err != nil {
		t.Fatalf("mature FinishObservation error: %v", err)
	}
	if d.State != impl.DomainStateWarming || d.Tier != 3 {
		t.Fatalf("domain after clean observation = %+v, want warming tier 3", d)
	}
}

func TestObservationUpgradesOneTierOnly(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	m.SetNow(senderBase.Add(72 * time.Hour))
	if _, err := m.PlanWarmup("mail.example.com"); err != nil {
		t.Fatalf("PlanWarmup stable error: %v", err)
	}
	if _, err := m.RecordOutcome("mail.example.com", 1000, 0, 10); err != nil {
		t.Fatalf("first breach error: %v", err)
	}
	m.SetNow(senderBase.Add(96 * time.Hour))
	if _, err := m.PlanWarmup("mail.example.com"); err != nil {
		t.Fatalf("PlanWarmup next day error: %v", err)
	}
	if _, err := m.RecordOutcome("mail.example.com", 1000, 0, 10); err != nil {
		t.Fatalf("second breach error: %v", err)
	}
	if _, err := m.BeginObservation("mail.example.com"); err != nil {
		t.Fatalf("BeginObservation error: %v", err)
	}
	m.SetNow(senderBase.Add(96*time.Hour + 7*24*time.Hour))
	d, err := m.FinishObservation("mail.example.com")
	if err != nil {
		t.Fatalf("FinishObservation error: %v", err)
	}
	if d.Tier != 3 {
		t.Fatalf("tier after one observation = %d, want 3", d.Tier)
	}
	if d.State == impl.DomainStateStable {
		t.Fatalf("state after one observation = %q, must not jump straight to stable", d.State)
	}
}

func TestObservationBreachAbortsRecovery(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	m.SetNow(senderBase.Add(72 * time.Hour))
	if _, err := m.PlanWarmup("mail.example.com"); err != nil {
		t.Fatalf("PlanWarmup stable error: %v", err)
	}
	if _, err := m.RecordOutcome("mail.example.com", 1000, 0, 10); err != nil {
		t.Fatalf("first breach error: %v", err)
	}
	m.SetNow(senderBase.Add(96 * time.Hour))
	if _, err := m.PlanWarmup("mail.example.com"); err != nil {
		t.Fatalf("PlanWarmup next day error: %v", err)
	}
	if _, err := m.RecordOutcome("mail.example.com", 1000, 0, 10); err != nil {
		t.Fatalf("second breach error: %v", err)
	}
	if _, err := m.BeginObservation("mail.example.com"); err != nil {
		t.Fatalf("BeginObservation error: %v", err)
	}
	state, err := m.RecordOutcome("mail.example.com", 100, 0, 1)
	if err != nil {
		t.Fatalf("observation breach error: %v", err)
	}
	if state.State != impl.DomainStateLimited || state.Tier != 1 {
		t.Fatalf("state after observation breach = %+v, want limited tier 1", state)
	}
	if _, err := m.FinishObservation("mail.example.com"); !errors.Is(err, impl.ErrNoObservation) {
		t.Fatalf("FinishObservation after abort error = %v, want %v", err, impl.ErrNoObservation)
	}
}

func TestSnapshotRestoreKeepsSenderState(t *testing.T) {
	m := newSenderDesk(t)
	m.SetNow(senderBase)
	if _, err := m.RegisterDomain("mail.example.com", "tenant-a"); err != nil {
		t.Fatalf("RegisterDomain error: %v", err)
	}
	mustVerifyDomain(t, m, "mail.example.com")
	m.SetNow(senderBase.Add(24 * time.Hour))
	if _, err := m.PlanWarmup("mail.example.com"); err != nil {
		t.Fatalf("PlanWarmup error: %v", err)
	}
	if _, err := m.RecordOutcome("mail.example.com", 1000, 50, 1); err != nil {
		t.Fatalf("RecordOutcome error: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}
	restored := newSenderDesk(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	d, ok := restored.DomainState("mail.example.com")
	if !ok || d.State != impl.DomainStateLimited || d.Tier != 1 || !d.Frozen {
		t.Fatalf("restored domain = %+v ok=%v, want limited tier 1 frozen", d, ok)
	}
	if got := restored.RemainingQuota("mail.example.com"); got != 0 {
		t.Fatalf("restored remaining quota = %d, want 0", got)
	}
	if err := restored.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want %v", err, impl.ErrBadSnapshot)
	}
}
