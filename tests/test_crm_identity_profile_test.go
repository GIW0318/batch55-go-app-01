package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-crm-08"
)

func mustNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func utc(y int, m time.Month, d, h int) time.Time {
	return time.Date(y, m, d, h, 0, 0, 0, time.UTC)
}

func TestSubmitDocumentAssignsFirstVersion(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	doc, err := svc.SubmitDocument("p-1", "id_card", "fp-1", impl.LevelBasic, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	if doc.Version != 1 {
		t.Fatalf("first document version = %d, want 1", doc.Version)
	}
	if doc.Status != impl.DocumentSubmitted {
		t.Fatalf("document status = %q, want %q", doc.Status, impl.DocumentSubmitted)
	}
	if doc.ProfileID != "p-1" || doc.DocType != "id_card" {
		t.Fatalf("document identity = %q/%q, want p-1/id_card", doc.ProfileID, doc.DocType)
	}
	if doc.ExpiresAt != utc(2027, 1, 2, 0) {
		t.Fatalf("expiry = %v, want absolute instant %v", doc.ExpiresAt, utc(2027, 1, 2, 0))
	}
}

func TestReviewApproveMarksDocumentAndLevel(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-1", impl.LevelBasic, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	reviewedAt := utc(2026, 1, 3, 9)
	doc, err := svc.Review("p-1", "fp-1", true, reviewedAt)
	mustNoError(t, err)
	if doc.Status != impl.DocumentApproved {
		t.Fatalf("reviewed status = %q, want %q", doc.Status, impl.DocumentApproved)
	}
	if !doc.ReviewedAt.Equal(reviewedAt) {
		t.Fatalf("reviewed at = %v, want %v", doc.ReviewedAt, reviewedAt)
	}
	snapshot, ok := svc.Profile("p-1")
	if !ok {
		t.Fatal("profile p-1 missing after approval")
	}
	if snapshot.Status != impl.ProfileVerified {
		t.Fatalf("profile status = %q, want %q", snapshot.Status, impl.ProfileVerified)
	}
	if snapshot.Level != impl.LevelBasic {
		t.Fatalf("profile level = %d, want %d", snapshot.Level, impl.LevelBasic)
	}
	if snapshot.EvidenceVersion != 1 {
		t.Fatalf("evidence version = %d, want 1", snapshot.EvidenceVersion)
	}
}

func TestLevelIsMinimumOfApprovedDocuments(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-a", impl.LevelHigh, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.SubmitDocument("p-1", "id_card", "fp-b", impl.LevelEnhanced, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-a", true, utc(2026, 1, 3, 0))
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-b", true, utc(2026, 1, 3, 1))
	mustNoError(t, err)
	snapshot, ok := svc.Profile("p-1")
	if !ok {
		t.Fatal("profile p-1 missing")
	}
	if snapshot.Level != impl.LevelEnhanced {
		t.Fatalf("profile level = %d, want lower bound %d rather than a summed level", snapshot.Level, impl.LevelEnhanced)
	}
	if len(snapshot.Documents) != 2 {
		t.Fatalf("document count = %d, want 2", len(snapshot.Documents))
	}
}

func TestDuplicateFingerprintReturnsOriginalVersion(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-1", impl.LevelBasic, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-1", true, utc(2026, 1, 3, 0))
	mustNoError(t, err)
	again, err := svc.SubmitDocument("p-1", "id_card", "fp-1", impl.LevelHigh, utc(2026, 2, 2, 0), utc(2030, 2, 2, 0))
	mustNoError(t, err)
	if again.Version != 1 {
		t.Fatalf("duplicate submission version = %d, want original version 1", again.Version)
	}
	if again.Status != impl.DocumentApproved {
		t.Fatalf("duplicate submission status = %q, want original result %q", again.Status, impl.DocumentApproved)
	}
	if again.AllowedLevel != impl.LevelBasic {
		t.Fatalf("duplicate submission level = %d, want original level %d", again.AllowedLevel, impl.LevelBasic)
	}
	if docs := svc.Documents("p-1"); len(docs) != 1 {
		t.Fatalf("document count after duplicate = %d, want 1", len(docs))
	}
}

func TestCheckAccessRequiresAllBusinessDocuments(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	mustNoError(t, svc.RegisterBusinessLine("loan", []string{"id_card", "income_proof"}, impl.LevelEnhanced))
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-id", impl.LevelHigh, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-id", true, utc(2026, 1, 3, 0))
	mustNoError(t, err)
	decision, err := svc.CheckAccess("p-1", "loan", utc(2026, 1, 4, 0))
	mustNoError(t, err)
	if decision.Allowed {
		t.Fatal("loan access allowed with income_proof missing")
	}
	if decision.Status != impl.GrantNeedsSupplement {
		t.Fatalf("grant status = %q, want %q", decision.Status, impl.GrantNeedsSupplement)
	}
	grant, ok := svc.Capability("p-1", "loan")
	if !ok {
		t.Fatal("loan capability missing")
	}
	if grant.Status != impl.GrantNeedsSupplement {
		t.Fatalf("stored grant status = %q, want %q", grant.Status, impl.GrantNeedsSupplement)
	}
}

func TestCheckAccessAllowedWhenDocumentsAndLevelSatisfied(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	mustNoError(t, svc.RegisterBusinessLine("wallet", []string{"id_card"}, impl.LevelBasic))
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-id", impl.LevelEnhanced, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-id", true, utc(2026, 1, 3, 0))
	mustNoError(t, err)
	decision, err := svc.CheckAccess("p-1", "wallet", utc(2026, 2, 1, 0))
	mustNoError(t, err)
	if !decision.Allowed {
		t.Fatalf("wallet access denied: %s", decision.Reason)
	}
	if decision.Status != impl.GrantAllowed {
		t.Fatalf("grant status = %q, want %q", decision.Status, impl.GrantAllowed)
	}
	if decision.Level != impl.LevelEnhanced {
		t.Fatalf("grant level = %d, want %d", decision.Level, impl.LevelEnhanced)
	}
	if decision.EvidenceVersion != 1 {
		t.Fatalf("decision evidence version = %d, want 1", decision.EvidenceVersion)
	}
}

func TestExpireDueDowngradesProfileAtAbsoluteInstant(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	mustNoError(t, svc.RegisterBusinessLine("loan", []string{"id_card"}, impl.LevelBasic))
	expires := utc(2026, 3, 1, 0)
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-id", impl.LevelEnhanced, utc(2026, 1, 2, 0), expires)
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-id", true, utc(2026, 1, 3, 0))
	mustNoError(t, err)
	before, err := svc.CheckAccess("p-1", "loan", expires.Add(-time.Nanosecond))
	mustNoError(t, err)
	if !before.Allowed {
		t.Fatal("access denied one nanosecond before expiry")
	}
	changes, err := svc.ExpireDue(expires)
	mustNoError(t, err)
	if len(changes) != 1 {
		t.Fatalf("expiry change count = %d, want 1", len(changes))
	}
	if changes[0].From != impl.LevelEnhanced || changes[0].To != impl.LevelUnverified {
		t.Fatalf("level change = %d->%d, want %d->%d", changes[0].From, changes[0].To, impl.LevelEnhanced, impl.LevelUnverified)
	}
	snapshot, ok := svc.Profile("p-1")
	if !ok {
		t.Fatal("profile p-1 missing after expiry")
	}
	if snapshot.Status != impl.ProfileDowngraded {
		t.Fatalf("profile status = %q, want %q", snapshot.Status, impl.ProfileDowngraded)
	}
	after, err := svc.CheckAccess("p-1", "loan", expires)
	mustNoError(t, err)
	if after.Allowed {
		t.Fatal("loan access still allowed at expiry instant")
	}
}

func TestExpireDueOnlyDowngradesDependentBusinessLine(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	mustNoError(t, svc.RegisterBusinessLine("loan", []string{"id_card"}, impl.LevelBasic))
	mustNoError(t, svc.RegisterBusinessLine("delivery", []string{"address_proof"}, impl.LevelBasic))
	addressExpiry := utc(2026, 3, 1, 0)
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-id", impl.LevelHigh, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.SubmitDocument("p-1", "address_proof", "fp-addr", impl.LevelHigh, utc(2026, 1, 2, 0), addressExpiry)
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-id", true, utc(2026, 1, 3, 0))
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-addr", true, utc(2026, 1, 3, 1))
	mustNoError(t, err)
	_, err = svc.ExpireDue(addressExpiry)
	mustNoError(t, err)
	loan, err := svc.CheckAccess("p-1", "loan", addressExpiry)
	mustNoError(t, err)
	if !loan.Allowed {
		t.Fatalf("loan access lost after unrelated address expiry: %s", loan.Reason)
	}
	delivery, err := svc.CheckAccess("p-1", "delivery", addressExpiry)
	mustNoError(t, err)
	if delivery.Allowed {
		t.Fatal("delivery access still allowed after its address proof expired")
	}
	if delivery.Status != impl.GrantNeedsSupplement {
		t.Fatalf("delivery status = %q, want %q", delivery.Status, impl.GrantNeedsSupplement)
	}
}

func TestRevokeDocumentImmediatelyDeniesAccess(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	mustNoError(t, svc.RegisterBusinessLine("loan", []string{"id_card"}, impl.LevelBasic))
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-id", impl.LevelHigh, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-id", true, utc(2026, 1, 3, 0))
	mustNoError(t, err)
	before, err := svc.CheckAccess("p-1", "loan", utc(2026, 2, 1, 0))
	mustNoError(t, err)
	if !before.Allowed {
		t.Fatal("loan access not allowed before revocation")
	}
	mustNoError(t, svc.RevokeDocument("p-1", "fp-id", utc(2026, 2, 2, 0)))
	after, err := svc.CheckAccess("p-1", "loan", utc(2026, 2, 2, 0))
	mustNoError(t, err)
	if after.Allowed {
		t.Fatal("loan access still allowed immediately after document revocation")
	}
	docs := svc.Documents("p-1")
	if len(docs) != 1 || docs[0].Status != impl.DocumentRevoked {
		t.Fatalf("document status after revoke = %+v, want one revoked document", docs)
	}
}

func TestRevokeUnknownDocumentReturnsError(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-id", impl.LevelBasic, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	err = svc.RevokeDocument("p-1", "fp-missing", utc(2026, 2, 2, 0))
	if !errors.Is(err, impl.ErrDocumentNotFound) {
		t.Fatalf("revoke unknown document error = %v, want ErrDocumentNotFound", err)
	}
}

func TestRecalculateLevelReportsEvidenceVersion(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	_, err := svc.SubmitDocument("p-1", "bank_card", "fp-a", impl.LevelHigh, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.SubmitDocument("p-1", "bank_card", "fp-b", impl.LevelEnhanced, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-a", true, utc(2026, 1, 3, 0))
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-b", true, utc(2026, 1, 3, 1))
	mustNoError(t, err)
	change, err := svc.RecalculateLevel("p-1", utc(2026, 1, 4, 0))
	mustNoError(t, err)
	if change.To != impl.LevelEnhanced {
		t.Fatalf("recalculated level = %d, want %d", change.To, impl.LevelEnhanced)
	}
	if change.EvidenceVersion != 2 {
		t.Fatalf("change evidence version = %d, want 2", change.EvidenceVersion)
	}
	version, err := svc.EvidenceVersion("p-1")
	mustNoError(t, err)
	if version != 2 {
		t.Fatalf("stored evidence version = %d, want 2", version)
	}
}

func TestRestoreRequiresNewEvidence(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	mustNoError(t, svc.RegisterBusinessLine("loan", []string{"id_card"}, impl.LevelBasic))
	expires := utc(2026, 3, 1, 0)
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-old", impl.LevelHigh, utc(2026, 1, 2, 0), expires)
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-old", true, utc(2026, 1, 3, 0))
	mustNoError(t, err)
	_, err = svc.ExpireDue(expires)
	mustNoError(t, err)
	replay, err := svc.SubmitDocument("p-1", "id_card", "fp-old", impl.LevelHigh, utc(2026, 1, 2, 0), utc(2030, 1, 2, 0))
	mustNoError(t, err)
	if replay.Version != 1 || replay.Status != impl.DocumentExpired {
		t.Fatalf("expired fingerprint replay = version %d status %q, want original expired version", replay.Version, replay.Status)
	}
	denied, err := svc.CheckAccess("p-1", "loan", expires)
	mustNoError(t, err)
	if denied.Allowed {
		t.Fatal("access restored by replaying an expired fingerprint")
	}
	fresh, err := svc.SubmitDocument("p-1", "id_card", "fp-new", impl.LevelHigh, utc(2026, 3, 2, 0), utc(2030, 3, 2, 0))
	mustNoError(t, err)
	if fresh.Version != 2 {
		t.Fatalf("fresh document version = %d, want 2", fresh.Version)
	}
	_, err = svc.Review("p-1", "fp-new", true, utc(2026, 3, 3, 0))
	mustNoError(t, err)
	restored, err := svc.CheckAccess("p-1", "loan", utc(2026, 3, 3, 0))
	mustNoError(t, err)
	if !restored.Allowed {
		t.Fatalf("loan access not restored with fresh evidence: %s", restored.Reason)
	}
}

func TestCheckAccessUnknownBusinessLineReturnsError(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-id", impl.LevelBasic, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.CheckAccess("p-1", "not-configured", utc(2026, 2, 1, 0))
	if !errors.Is(err, impl.ErrBusinessLineUnknown) {
		t.Fatalf("unknown business line error = %v, want ErrBusinessLineUnknown", err)
	}
}

func TestProfileSnapshotListsDocumentsInVersionOrder(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-1", impl.LevelBasic, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.SubmitDocument("p-1", "bank_card", "fp-2", impl.LevelEnhanced, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	_, err = svc.SubmitDocument("p-1", "address_proof", "fp-3", impl.LevelBasic, utc(2026, 1, 2, 0), utc(2027, 1, 2, 0))
	mustNoError(t, err)
	snapshot, ok := svc.Profile("p-1")
	if !ok {
		t.Fatal("profile p-1 missing")
	}
	if len(snapshot.Documents) != 3 {
		t.Fatalf("document count = %d, want 3", len(snapshot.Documents))
	}
	for i, doc := range snapshot.Documents {
		if doc.Version != i+1 {
			t.Fatalf("documents[%d].Version = %d, want %d", i, doc.Version, i+1)
		}
	}
}

func TestExpireDueReturnsEachProfileChangeOnce(t *testing.T) {
	svc := impl.NewCrmIdentityProfile()
	mustNoError(t, svc.RegisterBusinessLine("wallet", []string{"id_card"}, impl.LevelBasic))
	expires := utc(2026, 4, 1, 0)
	_, err := svc.SubmitDocument("p-1", "id_card", "fp-id", impl.LevelEnhanced, utc(2026, 1, 2, 0), expires)
	mustNoError(t, err)
	_, err = svc.Review("p-1", "fp-id", true, utc(2026, 1, 3, 0))
	mustNoError(t, err)
	first, err := svc.ExpireDue(expires)
	mustNoError(t, err)
	if len(first) != 1 {
		t.Fatalf("first expiry pass changes = %d, want 1", len(first))
	}
	second, err := svc.ExpireDue(expires.Add(time.Hour))
	mustNoError(t, err)
	if len(second) != 0 {
		t.Fatalf("second expiry pass changes = %d, want 0", len(second))
	}
	snapshot, ok := svc.Profile("p-1")
	if !ok {
		t.Fatal("profile p-1 missing")
	}
	if snapshot.Status != impl.ProfileDowngraded {
		t.Fatalf("profile status = %q, want %q", snapshot.Status, impl.ProfileDowngraded)
	}
}
