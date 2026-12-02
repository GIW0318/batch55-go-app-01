package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-messaging-09"
)

var bounceTestNow = time.Date(2026, 9, 7, 14, 0, 0, 0, time.UTC)

func newBounceModule(threshold int) *impl.MessagingBounceSuppression {
	m := impl.NewMessagingBounceSuppression(impl.SuppressionConfig{
		SoftBounceThreshold: threshold,
		MaxRecords:          64,
	})
	m.SetNow(bounceTestNow)
	return m
}

func bounceEvent(address, tenantID, kind string, at time.Time) impl.BounceEvent {
	return impl.BounceEvent{
		Address:    address,
		TenantID:   tenantID,
		Kind:       kind,
		SMTPCode:   550,
		Diagnostic: "smtp diagnostic",
		At:         at,
	}
}

func mustReportBounce(t *testing.T, m *impl.MessagingBounceSuppression, ev impl.BounceEvent) impl.BounceRecord {
	t.Helper()
	record, err := m.ReportBounce(ev)
	if err != nil {
		t.Fatalf("ReportBounce(%s/%s) failed: %v", ev.TenantID, ev.Address, err)
	}
	return record
}

func mustCheckSend(t *testing.T, m *impl.MessagingBounceSuppression, tenantID, address string) impl.SendDecision {
	t.Helper()
	decision, err := m.CheckSend(tenantID, address)
	if err != nil {
		t.Fatalf("CheckSend(%s/%s) failed: %v", tenantID, address, err)
	}
	return decision
}

func TestClassifySMTPCodes(t *testing.T) {
	m := newBounceModule(3)

	cases := []struct {
		code int
		want string
	}{
		{500, impl.BounceHard},
		{550, impl.BounceHard},
		{599, impl.BounceHard},
		{400, impl.BounceSoft},
		{450, impl.BounceSoft},
		{499, impl.BounceSoft},
	}
	for _, tc := range cases {
		got, err := m.Classify(tc.code)
		if err != nil {
			t.Fatalf("Classify(%d) failed: %v", tc.code, err)
		}
		if got != tc.want {
			t.Fatalf("Classify(%d) = %q, want %q", tc.code, got, tc.want)
		}
	}
	for _, code := range []int{250, 399, 600, -1} {
		if _, err := m.Classify(code); !errors.Is(err, impl.ErrInvalidCode) {
			t.Fatalf("Classify(%d) error = %v, want ErrInvalidCode", code, err)
		}
	}
}

func TestReportBounceValidation(t *testing.T) {
	m := newBounceModule(3)

	record := mustReportBounce(t, m, bounceEvent("user@example.com", "tenant-a", impl.BounceSoft, bounceTestNow))
	if record.Kind != impl.BounceSoft || record.Count != 1 || record.Address != "user@example.com" {
		t.Fatalf("soft record = %+v, want one soft bounce", record)
	}
	if _, err := m.ReportBounce(impl.BounceEvent{Address: "  ", TenantID: "tenant-a", Kind: impl.BounceSoft, At: bounceTestNow}); !errors.Is(err, impl.ErrInvalidAddress) {
		t.Fatalf("blank address error = %v, want ErrInvalidAddress", err)
	}
	if _, err := m.ReportBounce(impl.BounceEvent{Address: "user@example.com", Kind: impl.BounceSoft, At: bounceTestNow}); !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("blank tenant error = %v, want ErrInvalidEvent", err)
	}
	if _, err := m.ReportBounce(impl.BounceEvent{Address: "user@example.com", TenantID: "tenant-a", Kind: "unknown", At: bounceTestNow}); !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidKind", err)
	}
	if _, err := m.ReportBounce(impl.BounceEvent{Address: "user@example.com", TenantID: "tenant-a", Kind: impl.BounceSoft}); !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("zero time error = %v, want ErrInvalidEvent", err)
	}
}

func TestHardBounceSuppressesGlobally(t *testing.T) {
	m := newBounceModule(3)
	mustReportBounce(t, m, bounceEvent("bounce@example.com", "tenant-a", impl.BounceHard, bounceTestNow))

	for _, tenant := range []string{"tenant-a", "tenant-b"} {
		decision := mustCheckSend(t, m, tenant, "bounce@example.com")
		if decision.Allowed || decision.Scope != impl.ScopeGlobal {
			t.Fatalf("send decision %s = %+v, want denied with global scope", tenant, decision)
		}
	}
	suppression, ok := m.SuppressionFor("tenant-b", "bounce@example.com")
	if !ok || suppression.Scope != impl.ScopeGlobal || suppression.Kind != impl.BounceHard {
		t.Fatalf("global suppression = %+v ok=%v, want hard global", suppression, ok)
	}
}

func TestSoftBounceBelowThresholdStillAllowsSend(t *testing.T) {
	m := newBounceModule(3)
	mustReportBounce(t, m, bounceEvent("soft@example.com", "tenant-a", impl.BounceSoft, bounceTestNow))
	second := mustReportBounce(t, m, bounceEvent("soft@example.com", "tenant-a", impl.BounceSoft, bounceTestNow.Add(time.Minute)))
	if second.Count != 2 {
		t.Fatalf("second soft record count = %d, want 2", second.Count)
	}
	if count := m.SoftBounceCount("tenant-a", "soft@example.com"); count != 2 {
		t.Fatalf("soft count = %d, want 2", count)
	}
	decision := mustCheckSend(t, m, "tenant-a", "soft@example.com")
	if !decision.Allowed {
		t.Fatalf("send below threshold = %+v, want allowed", decision)
	}
	if _, ok := m.SuppressionFor("tenant-a", "soft@example.com"); ok {
		t.Fatal("suppression created below the threshold")
	}
}

func TestSoftBounceAtThresholdSuppressesTenant(t *testing.T) {
	m := newBounceModule(3)
	mustReportBounce(t, m, bounceEvent("soft@example.com", "tenant-a", impl.BounceSoft, bounceTestNow))
	mustReportBounce(t, m, bounceEvent("soft@example.com", "tenant-a", impl.BounceSoft, bounceTestNow.Add(time.Minute)))
	third := mustReportBounce(t, m, bounceEvent("soft@example.com", "tenant-a", impl.BounceSoft, bounceTestNow.Add(2*time.Minute)))
	if third.Count != 3 {
		t.Fatalf("third soft record count = %d, want 3", third.Count)
	}
	decision := mustCheckSend(t, m, "tenant-a", "soft@example.com")
	if decision.Allowed || decision.Scope != impl.ScopeTenant {
		t.Fatalf("send at threshold = %+v, want denied with tenant scope", decision)
	}
	suppression, ok := m.SuppressionFor("tenant-a", "soft@example.com")
	if !ok || suppression.Scope != impl.ScopeTenant || suppression.State != impl.SuppressionRegistered {
		t.Fatalf("tenant suppression = %+v ok=%v, want registered tenant scope", suppression, ok)
	}
}

func TestSoftBounceCountsArePerAddress(t *testing.T) {
	m := newBounceModule(3)
	mustReportBounce(t, m, bounceEvent("first@example.com", "tenant-a", impl.BounceSoft, bounceTestNow))
	mustReportBounce(t, m, bounceEvent("first@example.com", "tenant-a", impl.BounceSoft, bounceTestNow.Add(time.Minute)))
	mustReportBounce(t, m, bounceEvent("second@example.com", "tenant-a", impl.BounceSoft, bounceTestNow.Add(2*time.Minute)))

	if count := m.SoftBounceCount("tenant-a", "first@example.com"); count != 2 {
		t.Fatalf("first address count = %d, want 2", count)
	}
	if count := m.SoftBounceCount("tenant-a", "second@example.com"); count != 1 {
		t.Fatalf("second address count = %d, want 1", count)
	}
	if decision := mustCheckSend(t, m, "tenant-a", "first@example.com"); !decision.Allowed {
		t.Fatalf("first address below threshold = %+v, want allowed", decision)
	}
	if decision := mustCheckSend(t, m, "tenant-a", "second@example.com"); !decision.Allowed {
		t.Fatalf("second address below threshold = %+v, want allowed", decision)
	}
}

func TestHardBounceOverridesSoftScope(t *testing.T) {
	m := newBounceModule(2)
	mustReportBounce(t, m, bounceEvent("mix@example.com", "tenant-a", impl.BounceSoft, bounceTestNow))
	mustReportBounce(t, m, bounceEvent("mix@example.com", "tenant-a", impl.BounceSoft, bounceTestNow.Add(time.Minute)))
	if decision := mustCheckSend(t, m, "tenant-a", "mix@example.com"); decision.Allowed || decision.Scope != impl.ScopeTenant {
		t.Fatalf("tenant suppression = %+v, want tenant denial", decision)
	}
	mustReportBounce(t, m, bounceEvent("mix@example.com", "tenant-a", impl.BounceHard, bounceTestNow.Add(2*time.Minute)))
	for _, tenant := range []string{"tenant-a", "tenant-b"} {
		decision := mustCheckSend(t, m, tenant, "mix@example.com")
		if decision.Allowed || decision.Scope != impl.ScopeGlobal {
			t.Fatalf("after hard bounce %s = %+v, want global denial", tenant, decision)
		}
	}
	suppression, ok := m.SuppressionFor("tenant-a", "mix@example.com")
	if !ok || suppression.Scope != impl.ScopeGlobal || suppression.Kind != impl.BounceHard {
		t.Fatalf("effective suppression = %+v ok=%v, want hard global", suppression, ok)
	}
}

func TestComplaintNeedsManualRelease(t *testing.T) {
	m := newBounceModule(3)
	complaint, err := m.RegisterComplaint("complaint@example.com", "tenant-a", "spam report")
	if err != nil {
		t.Fatalf("RegisterComplaint failed: %v", err)
	}
	if complaint.Scope != impl.ScopeComplaint || complaint.State != impl.SuppressionRegistered {
		t.Fatalf("complaint suppression = %+v, want registered complaint scope", complaint)
	}
	for _, tenant := range []string{"tenant-a", "tenant-b"} {
		if decision := mustCheckSend(t, m, tenant, "complaint@example.com"); decision.Allowed || decision.Scope != impl.ScopeComplaint {
			t.Fatalf("complaint send %s = %+v, want complaint denial", tenant, decision)
		}
	}
	recovery, err := m.VerifyRecovery("tenant-a", "complaint@example.com")
	if err != nil {
		t.Fatalf("VerifyRecovery complaint failed: %v", err)
	}
	if recovery.Recovered || recovery.Scope != impl.ScopeComplaint {
		t.Fatalf("complaint recovery = %+v, want not recovered", recovery)
	}
	if decision := mustCheckSend(t, m, "tenant-a", "complaint@example.com"); decision.Allowed {
		t.Fatalf("complaint send after verification = %+v, want still denied", decision)
	}
	state, ok := m.SuppressionFor("tenant-a", "complaint@example.com")
	if !ok || state.State != impl.SuppressionRegistered {
		t.Fatalf("complaint state after verification = %+v ok=%v, want registered", state, ok)
	}
}

func TestManualReleaseComplaint(t *testing.T) {
	m := newBounceModule(3)
	if _, err := m.RegisterComplaint("complaint@example.com", "tenant-a", "spam report"); err != nil {
		t.Fatalf("RegisterComplaint failed: %v", err)
	}
	if _, err := m.ManualRelease("complaint@example.com", "  "); !errors.Is(err, impl.ErrOperatorRequired) {
		t.Fatalf("blank operator error = %v, want ErrOperatorRequired", err)
	}
	released, err := m.ManualRelease("complaint@example.com", "ops-1")
	if err != nil {
		t.Fatalf("ManualRelease failed: %v", err)
	}
	if released.State != impl.SuppressionReleased || released.Operator != "ops-1" {
		t.Fatalf("released suppression = %+v, want released by ops-1", released)
	}
	if decision := mustCheckSend(t, m, "tenant-a", "complaint@example.com"); !decision.Allowed {
		t.Fatalf("send after manual release = %+v, want allowed", decision)
	}
	if _, err := m.ManualRelease("missing@example.com", "ops-1"); !errors.Is(err, impl.ErrSuppressionNotFound) {
		t.Fatalf("release unknown address error = %v, want ErrSuppressionNotFound", err)
	}
}

func TestVerifyRecoveryClearsSoftSuppression(t *testing.T) {
	m := newBounceModule(2)
	mustReportBounce(t, m, bounceEvent("soft@example.com", "tenant-a", impl.BounceSoft, bounceTestNow))
	mustReportBounce(t, m, bounceEvent("soft@example.com", "tenant-a", impl.BounceSoft, bounceTestNow.Add(time.Minute)))
	if decision := mustCheckSend(t, m, "tenant-a", "soft@example.com"); decision.Allowed {
		t.Fatalf("soft suppression not applied: %+v", decision)
	}

	recovery, err := m.VerifyRecovery("tenant-a", "soft@example.com")
	if err != nil {
		t.Fatalf("VerifyRecovery failed: %v", err)
	}
	if !recovery.Recovered || recovery.Scope != impl.ScopeTenant {
		t.Fatalf("soft recovery = %+v, want recovered tenant scope", recovery)
	}
	if decision := mustCheckSend(t, m, "tenant-a", "soft@example.com"); !decision.Allowed {
		t.Fatalf("send after recovery = %+v, want allowed", decision)
	}
	if count := m.SoftBounceCount("tenant-a", "soft@example.com"); count != 0 {
		t.Fatalf("soft count after recovery = %d, want 0", count)
	}
	if _, err := m.VerifyRecovery("tenant-a", "soft@example.com"); !errors.Is(err, impl.ErrSuppressionNotFound) {
		t.Fatalf("second recovery error = %v, want ErrSuppressionNotFound", err)
	}
}

func TestVerifyRecoveryRejectsHardBounce(t *testing.T) {
	m := newBounceModule(3)
	mustReportBounce(t, m, bounceEvent("hard@example.com", "tenant-a", impl.BounceHard, bounceTestNow))

	recovery, err := m.VerifyRecovery("tenant-a", "hard@example.com")
	if err != nil {
		t.Fatalf("VerifyRecovery hard failed: %v", err)
	}
	if recovery.Recovered || recovery.Scope != impl.ScopeGlobal {
		t.Fatalf("hard recovery = %+v, want not recovered with global scope", recovery)
	}
	if decision := mustCheckSend(t, m, "tenant-a", "hard@example.com"); decision.Allowed {
		t.Fatalf("hard suppression cleared by verification: %+v", decision)
	}
}

func TestSuppressionAndBounceRecords(t *testing.T) {
	m := newBounceModule(2)
	mustReportBounce(t, m, bounceEvent("hard@example.com", "tenant-a", impl.BounceHard, bounceTestNow))
	mustReportBounce(t, m, bounceEvent("soft@example.com", "tenant-a", impl.BounceSoft, bounceTestNow.Add(time.Minute)))
	mustReportBounce(t, m, bounceEvent("soft@example.com", "tenant-a", impl.BounceSoft, bounceTestNow.Add(2*time.Minute)))

	if records := m.BounceRecords(); len(records) != 3 {
		t.Fatalf("bounce records = %d, want 3", len(records))
	}
	if records := m.SuppressionRecords(); len(records) != 2 {
		t.Fatalf("suppression records = %d, want hard and soft entries", len(records))
	}
	tenant, ok := m.SuppressionFor("tenant-a", "soft@example.com")
	if !ok || tenant.Scope != impl.ScopeTenant || tenant.Kind != impl.BounceSoft {
		t.Fatalf("soft suppression = %+v ok=%v, want tenant soft scope", tenant, ok)
	}
	hard, ok := m.SuppressionFor("tenant-a", "hard@example.com")
	if !ok || hard.Scope != impl.ScopeGlobal || hard.Kind != impl.BounceHard {
		t.Fatalf("hard suppression = %+v ok=%v, want global hard scope", hard, ok)
	}
	if _, ok := m.SuppressionFor("tenant-a", "clean@example.com"); ok {
		t.Fatal("clean address reported as suppressed")
	}
}

func TestRepeatedHardBounceKeepsOneSuppression(t *testing.T) {
	m := newBounceModule(3)
	mustReportBounce(t, m, bounceEvent("hard@example.com", "tenant-a", impl.BounceHard, bounceTestNow))
	mustReportBounce(t, m, bounceEvent("hard@example.com", "tenant-b", impl.BounceHard, bounceTestNow.Add(time.Minute)))

	if records := m.SuppressionRecords(); len(records) != 1 {
		t.Fatalf("suppression records = %d, want one global entry", len(records))
	}
	if records := m.BounceRecords(); len(records) != 2 {
		t.Fatalf("bounce records = %d, want both reports", len(records))
	}
	if decision := mustCheckSend(t, m, "tenant-c", "hard@example.com"); decision.Allowed {
		t.Fatalf("hard suppression missing: %+v", decision)
	}
}

func TestSnapshotRestoreKeepsSuppressionState(t *testing.T) {
	m := newBounceModule(2)
	mustReportBounce(t, m, bounceEvent("hard@example.com", "tenant-a", impl.BounceHard, bounceTestNow))
	mustReportBounce(t, m, bounceEvent("soft@example.com", "tenant-a", impl.BounceSoft, bounceTestNow.Add(time.Minute)))
	mustReportBounce(t, m, bounceEvent("soft@example.com", "tenant-a", impl.BounceSoft, bounceTestNow.Add(2*time.Minute)))
	if _, err := m.RegisterComplaint("complaint@example.com", "tenant-a", "spam report"); err != nil {
		t.Fatalf("RegisterComplaint failed: %v", err)
	}

	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBounceModule(2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if decision := mustCheckSend(t, restored, "tenant-a", "hard@example.com"); decision.Allowed || decision.Scope != impl.ScopeGlobal {
		t.Fatalf("restored hard decision = %+v, want global denial", decision)
	}
	if decision := mustCheckSend(t, restored, "tenant-a", "soft@example.com"); decision.Allowed || decision.Scope != impl.ScopeTenant {
		t.Fatalf("restored soft decision = %+v, want tenant denial", decision)
	}
	if count := restored.SoftBounceCount("tenant-a", "soft@example.com"); count != 2 {
		t.Fatalf("restored soft count = %d, want 2", count)
	}
	released, err := restored.ManualRelease("complaint@example.com", "ops-2")
	if err != nil || released.State != impl.SuppressionReleased {
		t.Fatalf("release after restore = %+v, %v; want released", released, err)
	}
}

func TestMalformedSnapshotKeepsSuppressions(t *testing.T) {
	m := newBounceModule(3)
	mustReportBounce(t, m, bounceEvent("hard@example.com", "tenant-a", impl.BounceHard, bounceTestNow))

	if err := m.Restore([]byte(`{"bounces":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if decision := mustCheckSend(t, m, "tenant-a", "hard@example.com"); decision.Allowed {
		t.Fatalf("suppression lost after malformed restore: %+v", decision)
	}
	if records := m.SuppressionRecords(); len(records) != 1 {
		t.Fatalf("suppression records after malformed restore = %d, want 1", len(records))
	}
	if records := m.BounceRecords(); len(records) != 1 {
		t.Fatalf("bounce records after malformed restore = %d, want 1", len(records))
	}
}
