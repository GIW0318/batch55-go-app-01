package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-integration-09"
)

var intBase = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func intSetupFormal(t *testing.T, s *impl.IntegrationPartnerCapabilityCert) {
	t.Helper()
	if err := s.RegisterPartner("pt-1", "qual-1", intBase.Add(24*time.Hour)); err != nil {
		t.Fatalf("RegisterPartner error: %v", err)
	}
	if _, err := s.RegisterCertification("pt-1", "cap-1", "cert-1", 1, true); err != nil {
		t.Fatalf("RegisterCertification error: %v", err)
	}
	if _, err := s.OpenCapability("pt-1", "cap-1", 1, impl.ModeReadonly, 120, intBase); err != nil {
		t.Fatalf("OpenCapability error: %v", err)
	}
}

func TestRegisterPartnerRejectsDuplicate(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	if err := s.RegisterPartner("pt-1", "qual-1", intBase.Add(time.Hour)); err != nil {
		t.Fatalf("first RegisterPartner error: %v", err)
	}
	err := s.RegisterPartner("pt-1", "qual-2", intBase.Add(time.Hour))
	if !errors.Is(err, impl.ErrPartnerExists) {
		t.Fatalf("second RegisterPartner error = %v, want %v", err, impl.ErrPartnerExists)
	}
}

func TestOpenWithoutCertificationRejected(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	if err := s.RegisterPartner("pt-1", "qual-1", intBase.Add(time.Hour)); err != nil {
		t.Fatalf("RegisterPartner error: %v", err)
	}
	_, err := s.OpenCapability("pt-1", "cap-1", 1, impl.ModeReadonly, 120, intBase)
	if !errors.Is(err, impl.ErrCertificationRequired) {
		t.Fatalf("OpenCapability without cert error = %v, want %v", err, impl.ErrCertificationRequired)
	}
}

func TestOpenWithValidCertificationIsFormal(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	intSetupFormal(t, s)
	state, err := s.CapabilityState("pt-1", "cap-1")
	if err != nil {
		t.Fatalf("CapabilityState error: %v", err)
	}
	if state.Mode != impl.ModeFormal {
		t.Fatalf("mode = %q, want %q", state.Mode, impl.ModeFormal)
	}
	if state.Version != 1 || state.CertVersion != 1 {
		t.Fatalf("versions = (%d, %d), want (1, 1)", state.Version, state.CertVersion)
	}
	if state.CertState != impl.CertStateValid {
		t.Fatalf("cert state = %q, want %q", state.CertState, impl.CertStateValid)
	}
}

func TestOpenRejectsExpiredQualification(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	if err := s.RegisterPartner("pt-1", "qual-1", intBase); err != nil {
		t.Fatalf("RegisterPartner error: %v", err)
	}
	if _, err := s.RegisterCertification("pt-1", "cap-1", "cert-1", 1, true); err != nil {
		t.Fatalf("RegisterCertification error: %v", err)
	}
	_, err := s.OpenCapability("pt-1", "cap-1", 1, impl.ModeReadonly, 120, intBase.Add(time.Hour))
	if !errors.Is(err, impl.ErrQualificationExpired) {
		t.Fatalf("OpenCapability with expired qualification error = %v, want %v", err, impl.ErrQualificationExpired)
	}
}

func TestQualificationExpiryAfterOpenKeepsFormal(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	intSetupFormal(t, s)
	verdict, err := s.CallVerdict("pt-1", "cap-1", intBase.Add(48*time.Hour))
	if err != nil {
		t.Fatalf("CallVerdict error: %v", err)
	}
	if verdict.Mode != impl.ModeFormal || !verdict.Allowed {
		t.Fatalf("verdict = %+v, want formal and allowed", verdict)
	}
}

func TestAdvanceVersionRestrictsCapability(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	intSetupFormal(t, s)
	report, err := s.AdvanceVersion("pt-1", "cap-1", 2)
	if err != nil {
		t.Fatalf("AdvanceVersion error: %v", err)
	}
	if report.OldVersion != 1 || report.CurrentVersion != 2 {
		t.Fatalf("report versions = (%d, %d), want (1, 2)", report.OldVersion, report.CurrentVersion)
	}
	if report.CertState != impl.CertStateExpired {
		t.Fatalf("report cert state = %q, want %q", report.CertState, impl.CertStateExpired)
	}
	if report.Mode != impl.ModeReadonly {
		t.Fatalf("report mode = %q, want %q", report.Mode, impl.ModeReadonly)
	}
	state, err := s.CapabilityState("pt-1", "cap-1")
	if err != nil {
		t.Fatalf("CapabilityState error: %v", err)
	}
	if state.Mode != impl.ModeReadonly || state.Version != 2 {
		t.Fatalf("state = %+v, want readonly version 2", state)
	}
}

func TestRestrictedCapabilityStillResponds(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	intSetupFormal(t, s)
	if _, err := s.AdvanceVersion("pt-1", "cap-1", 2); err != nil {
		t.Fatalf("AdvanceVersion error: %v", err)
	}
	verdict, err := s.CallVerdict("pt-1", "cap-1", intBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("CallVerdict error: %v", err)
	}
	if !verdict.Allowed {
		t.Fatalf("verdict allowed = false, want true in restricted mode")
	}
	if verdict.Mode != impl.ModeReadonly {
		t.Fatalf("verdict mode = %q, want %q", verdict.Mode, impl.ModeReadonly)
	}
}

func TestCertificationBoundToCurrentVersion(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	intSetupFormal(t, s)
	if _, err := s.AdvanceVersion("pt-1", "cap-1", 2); err != nil {
		t.Fatalf("AdvanceVersion error: %v", err)
	}
	cert, err := s.RegisterCertification("pt-1", "cap-1", "cert-2", 2, true)
	if err != nil {
		t.Fatalf("RegisterCertification error: %v", err)
	}
	if cert.Version != 2 || cert.State != impl.CertStateValid {
		t.Fatalf("cert = %+v, want version 2 valid", cert)
	}
	state, err := s.CapabilityState("pt-1", "cap-1")
	if err != nil {
		t.Fatalf("CapabilityState error: %v", err)
	}
	if state.CertVersion != 2 {
		t.Fatalf("cert version = %d, want 2", state.CertVersion)
	}
}

func TestRestoreFormalRequiresMatchingCert(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	intSetupFormal(t, s)
	if _, err := s.AdvanceVersion("pt-1", "cap-1", 2); err != nil {
		t.Fatalf("AdvanceVersion error: %v", err)
	}
	_, err := s.RestoreFormal("pt-1", "cap-1")
	if !errors.Is(err, impl.ErrCertVersionMismatch) {
		t.Fatalf("RestoreFormal without matching cert error = %v, want %v", err, impl.ErrCertVersionMismatch)
	}
}

func TestRestoreFormalAfterCurrentCert(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	intSetupFormal(t, s)
	if _, err := s.AdvanceVersion("pt-1", "cap-1", 2); err != nil {
		t.Fatalf("AdvanceVersion error: %v", err)
	}
	if _, err := s.RegisterCertification("pt-1", "cap-1", "cert-2", 2, true); err != nil {
		t.Fatalf("RegisterCertification error: %v", err)
	}
	capability, err := s.RestoreFormal("pt-1", "cap-1")
	if err != nil {
		t.Fatalf("RestoreFormal error: %v", err)
	}
	if capability.Mode != impl.ModeFormal || capability.Version != 2 {
		t.Fatalf("restored capability = %+v, want formal version 2", capability)
	}
	records, err := s.Records("pt-1", "cap-1")
	if err != nil {
		t.Fatalf("Records error: %v", err)
	}
	found := false
	for _, rec := range records {
		if rec.Kind == impl.RecordRestored {
			found = true
		}
	}
	if !found {
		t.Fatalf("records = %+v, want a restored entry", records)
	}
}

func TestConcurrentCertificationsSingleValid(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	intSetupFormal(t, s)
	if _, err := s.AdvanceVersion("pt-1", "cap-1", 2); err != nil {
		t.Fatalf("AdvanceVersion error: %v", err)
	}
	const workers = 2
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = s.RegisterCertification("pt-1", "cap-1", fmt.Sprintf("cert-race-%d", idx), 2, true)
		}(i)
	}
	wg.Wait()
	success := 0
	for i := 0; i < workers; i++ {
		if errs[i] == nil {
			success++
		} else if !errors.Is(errs[i], impl.ErrVersionConflict) {
			t.Fatalf("worker %d cert error = %v, want %v", i, errs[i], impl.ErrVersionConflict)
		}
	}
	if success != 1 {
		t.Fatalf("successful certifications = %d, want 1", success)
	}
}

func TestCompareVersionReportsExpiredCert(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	intSetupFormal(t, s)
	if _, err := s.AdvanceVersion("pt-1", "cap-1", 2); err != nil {
		t.Fatalf("AdvanceVersion error: %v", err)
	}
	report, err := s.CompareVersion("pt-1", "cap-1")
	if err != nil {
		t.Fatalf("CompareVersion error: %v", err)
	}
	if report.CurrentVersion != 2 || report.CertState != impl.CertStateExpired {
		t.Fatalf("report = %+v, want current version 2 with expired cert", report)
	}
	if report.Mode != impl.ModeReadonly {
		t.Fatalf("report mode = %q, want %q", report.Mode, impl.ModeReadonly)
	}
}

func TestCallVerdictUnknownCapabilityRejected(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	_, err := s.CallVerdict("pt-x", "cap-x", intBase)
	if !errors.Is(err, impl.ErrCapabilityNotFound) {
		t.Fatalf("CallVerdict unknown error = %v, want %v", err, impl.ErrCapabilityNotFound)
	}
}

func TestSnapshotRestoresRestrictedState(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	intSetupFormal(t, s)
	if _, err := s.AdvanceVersion("pt-1", "cap-1", 2); err != nil {
		t.Fatalf("AdvanceVersion error: %v", err)
	}
	payload, err := s.ExportSnapshot()
	if err != nil {
		t.Fatalf("ExportSnapshot error: %v", err)
	}
	restored := impl.NewIntegrationPartnerCapabilityCert()
	if err := restored.RestoreSnapshot(payload); err != nil {
		t.Fatalf("RestoreSnapshot error: %v", err)
	}
	state, err := restored.CapabilityState("pt-1", "cap-1")
	if err != nil {
		t.Fatalf("restored CapabilityState error: %v", err)
	}
	if state.Mode != impl.ModeReadonly || state.Version != 2 || state.CertState != impl.CertStateExpired {
		t.Fatalf("restored state = %+v, want readonly version 2 with expired cert", state)
	}
	verdict, err := restored.CallVerdict("pt-1", "cap-1", intBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("restored CallVerdict error: %v", err)
	}
	if !verdict.Allowed || verdict.Mode != impl.ModeReadonly {
		t.Fatalf("restored verdict = %+v, want allowed readonly", verdict)
	}
}

func TestRecordsContainDowngrade(t *testing.T) {
	s := impl.NewIntegrationPartnerCapabilityCert()
	intSetupFormal(t, s)
	if _, err := s.AdvanceVersion("pt-1", "cap-1", 2); err != nil {
		t.Fatalf("AdvanceVersion error: %v", err)
	}
	records, err := s.Records("pt-1", "cap-1")
	if err != nil {
		t.Fatalf("Records error: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("record count = %d, want 1", len(records))
	}
	rec := records[0]
	if rec.Kind != impl.RecordDowngraded || rec.Mode != impl.ModeReadonly || rec.Version != 2 {
		t.Fatalf("record = %+v, want downgraded readonly version 2", rec)
	}
	if rec.Reason == "" {
		t.Fatal("record reason is empty, want a queryable downgrade reason")
	}
}
