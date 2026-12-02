package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-integration-07"
)

func integrationFixture(t *testing.T) (*impl.IntegrationApiProductSubscription, time.Time, time.Time) {
	t.Helper()
	start := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	return impl.NewIntegrationApiProductSubscription(), start, start.AddDate(0, 1, 0)
}

func mustPlan(t *testing.T, s *impl.IntegrationApiProductSubscription, planID string, quota int) impl.Plan {
	t.Helper()
	plan, err := s.RegisterPlan(planID, quota)
	if err != nil {
		t.Fatalf("register plan %s: %v", planID, err)
	}
	return plan
}

func mustVersion(t *testing.T, s *impl.IntegrationApiProductSubscription, productID, version string, at time.Time) impl.ProductVersion {
	t.Helper()
	v, err := s.PublishProductVersion(productID, version, at)
	if err != nil {
		t.Fatalf("publish version %s/%s: %v", productID, version, err)
	}
	return v
}

func mustSubscription(t *testing.T, s *impl.IntegrationApiProductSubscription, appID, productID, version, planID string, start, end time.Time) impl.Subscription {
	t.Helper()
	mustPlan(t, s, planID, 1000)
	mustVersion(t, s, productID, version, start.Add(-24*time.Hour))
	sub, err := s.ApplySubscription(appID, productID, version, planID, start, end)
	if err != nil {
		t.Fatalf("apply subscription: %v", err)
	}
	return sub
}

func mustApprovedSubscription(t *testing.T, s *impl.IntegrationApiProductSubscription, appID, productID, version, planID string, start, end time.Time) impl.Subscription {
	t.Helper()
	sub := mustSubscription(t, s, appID, productID, version, planID, start, end)
	approved, err := s.ApproveSubscription(sub.ID, start.Add(-12*time.Hour))
	if err != nil {
		t.Fatalf("approve subscription: %v", err)
	}
	return approved
}

func mustIssuedSubscription(t *testing.T, s *impl.IntegrationApiProductSubscription, appID, productID, version, planID string, start, end time.Time) (impl.Subscription, impl.Credential) {
	t.Helper()
	sub := mustApprovedSubscription(t, s, appID, productID, version, planID, start, end)
	cred, err := s.IssueCredential(sub.ID, start.Add(-11*time.Hour))
	if err != nil {
		t.Fatalf("issue credential: %v", err)
	}
	return sub, cred
}

func TestRegisterPlanStoresQuota(t *testing.T) {
	s, _, _ := integrationFixture(t)
	plan, err := s.RegisterPlan("basic", 1000)
	if err != nil {
		t.Fatalf("register plan: %v", err)
	}
	if plan.ID != "basic" || plan.QuotaPerPeriod != 1000 {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestRegisterPlanRejectsDuplicate(t *testing.T) {
	s, _, _ := integrationFixture(t)
	mustPlan(t, s, "basic", 1000)
	_, err := s.RegisterPlan("basic", 2000)
	if !errors.Is(err, impl.ErrDuplicatePlan) {
		t.Fatalf("err = %v, want ErrDuplicatePlan", err)
	}
}

func TestPublishProductVersionActive(t *testing.T) {
	s, start, _ := integrationFixture(t)
	version, err := s.PublishProductVersion("payments", "2026.1", start)
	if err != nil {
		t.Fatalf("publish version: %v", err)
	}
	if version.State != impl.VersionActive {
		t.Fatalf("state = %q, want %q", version.State, impl.VersionActive)
	}
	if version.ProductID != "payments" || version.Version != "2026.1" {
		t.Fatalf("version = %+v", version)
	}
}

func TestApplySubscriptionPending(t *testing.T) {
	s, start, end := integrationFixture(t)
	sub := mustSubscription(t, s, "APP-1", "payments", "2026.1", "basic", start, end)
	if sub.State != impl.SubscriptionPending {
		t.Fatalf("state = %q, want %q", sub.State, impl.SubscriptionPending)
	}
	if sub.PlanID != "basic" || sub.Version != "2026.1" {
		t.Fatalf("subscription = %+v", sub)
	}
	if !sub.PeriodStart.Equal(start) || !sub.PeriodEnd.Equal(end) {
		t.Fatalf("period = %v..%v", sub.PeriodStart, sub.PeriodEnd)
	}
}

func TestApplySubscriptionRequiresActiveVersion(t *testing.T) {
	s, start, end := integrationFixture(t)
	mustPlan(t, s, "basic", 1000)
	mustVersion(t, s, "payments", "2026.1", start.Add(-24*time.Hour))
	if _, err := s.RetireProductVersion("payments", "2026.1", start.Add(-12*time.Hour)); err != nil {
		t.Fatalf("retire version: %v", err)
	}
	_, err := s.ApplySubscription("APP-1", "payments", "2026.1", "basic", start, end)
	if !errors.Is(err, impl.ErrVersionInactive) {
		t.Fatalf("err = %v, want ErrVersionInactive", err)
	}
}

func TestApproveSubscription(t *testing.T) {
	s, start, end := integrationFixture(t)
	sub := mustSubscription(t, s, "APP-1", "payments", "2026.1", "basic", start, end)
	approved, err := s.ApproveSubscription(sub.ID, start.Add(-12*time.Hour))
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if approved.State != impl.SubscriptionApproved {
		t.Fatalf("state = %q, want %q", approved.State, impl.SubscriptionApproved)
	}
	if !approved.ApprovedAt.Equal(start.Add(-12 * time.Hour)) {
		t.Fatalf("approved at = %v", approved.ApprovedAt)
	}
}

func TestIssueCredentialRequiresApproval(t *testing.T) {
	s, start, end := integrationFixture(t)
	sub := mustSubscription(t, s, "APP-1", "payments", "2026.1", "basic", start, end)
	_, err := s.IssueCredential(sub.ID, start.Add(-11*time.Hour))
	if !errors.Is(err, impl.ErrNotApproved) {
		t.Fatalf("err = %v, want ErrNotApproved", err)
	}
}

func TestIssueCredentialCreatesValidCredential(t *testing.T) {
	s, start, end := integrationFixture(t)
	sub := mustApprovedSubscription(t, s, "APP-1", "payments", "2026.1", "basic", start, end)
	cred, err := s.IssueCredential(sub.ID, start.Add(-11*time.Hour))
	if err != nil {
		t.Fatalf("issue credential: %v", err)
	}
	if cred.State != impl.CredentialValid || cred.SubscriptionID != sub.ID {
		t.Fatalf("credential = %+v", cred)
	}
	issued, err := s.SubscriptionState(sub.ID)
	if err != nil {
		t.Fatalf("subscription state: %v", err)
	}
	if issued.State != impl.SubscriptionIssued {
		t.Fatalf("subscription state = %q, want %q", issued.State, impl.SubscriptionIssued)
	}
}

func TestRejectSubscriptionPreventsCredential(t *testing.T) {
	s, start, end := integrationFixture(t)
	sub := mustSubscription(t, s, "APP-1", "payments", "2026.1", "basic", start, end)
	rejected, err := s.RejectSubscription(sub.ID, "资料不完整", start.Add(-12*time.Hour))
	if err != nil {
		t.Fatalf("reject: %v", err)
	}
	if rejected.State != impl.SubscriptionRejected {
		t.Fatalf("state = %q, want %q", rejected.State, impl.SubscriptionRejected)
	}
	if _, err := s.IssueCredential(sub.ID, start.Add(-11*time.Hour)); !errors.Is(err, impl.ErrNotApproved) {
		t.Fatalf("issue err = %v, want ErrNotApproved", err)
	}
}

func TestCheckCallAcceptsValidCredential(t *testing.T) {
	s, start, end := integrationFixture(t)
	_, cred := mustIssuedSubscription(t, s, "APP-1", "payments", "2026.1", "basic", start, end)
	if err := s.CheckCall(cred.ID, start.Add(time.Hour)); err != nil {
		t.Fatalf("check call: %v", err)
	}
}

func TestUnsubscribeRevokesCredential(t *testing.T) {
	s, start, end := integrationFixture(t)
	sub, cred := mustIssuedSubscription(t, s, "APP-1", "payments", "2026.1", "basic", start, end)
	unsubscribedAt := start.Add(48 * time.Hour)
	updated, err := s.Unsubscribe(sub.ID, unsubscribedAt)
	if err != nil {
		t.Fatalf("unsubscribe: %v", err)
	}
	if updated.State != impl.SubscriptionUnsubscribed {
		t.Fatalf("state = %q, want %q", updated.State, impl.SubscriptionUnsubscribed)
	}
	revoked, err := s.CredentialState(cred.ID)
	if err != nil {
		t.Fatalf("credential state: %v", err)
	}
	if revoked.State != impl.CredentialRevoked {
		t.Fatalf("credential state = %q, want %q", revoked.State, impl.CredentialRevoked)
	}
	if !revoked.RevokedAt.Equal(unsubscribedAt) {
		t.Fatalf("revoked at = %v, want %v", revoked.RevokedAt, unsubscribedAt)
	}
}

func TestCheckCallAfterUnsubscribeRejected(t *testing.T) {
	s, start, end := integrationFixture(t)
	sub, cred := mustIssuedSubscription(t, s, "APP-1", "payments", "2026.1", "basic", start, end)
	if _, err := s.Unsubscribe(sub.ID, start.Add(48*time.Hour)); err != nil {
		t.Fatalf("unsubscribe: %v", err)
	}
	if err := s.CheckCall(cred.ID, start.Add(49*time.Hour)); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("err = %v, want ErrCredentialRevoked", err)
	}
}

func TestChangePlanTakesEffectAtPeriodEnd(t *testing.T) {
	s, start, end := integrationFixture(t)
	mustPlan(t, s, "premium", 500)
	sub, _ := mustIssuedSubscription(t, s, "APP-1", "payments", "2026.1", "basic", start, end)
	change, err := s.ChangePlan(sub.ID, "premium")
	if err != nil {
		t.Fatalf("change plan: %v", err)
	}
	if change.FromPlan != "basic" || change.ToPlan != "premium" {
		t.Fatalf("change = %+v", change)
	}
	if !change.EffectiveAt.Equal(end) {
		t.Fatalf("effective at = %v, want %v", change.EffectiveAt, end)
	}
	before, err := s.ActivePlan(sub.ID, end.Add(-time.Second))
	if err != nil {
		t.Fatalf("active plan before boundary: %v", err)
	}
	if before != "basic" {
		t.Fatalf("plan before boundary = %q, want basic", before)
	}
	after, err := s.ActivePlan(sub.ID, end)
	if err != nil {
		t.Fatalf("active plan at boundary: %v", err)
	}
	if after != "premium" {
		t.Fatalf("plan at boundary = %q, want premium", after)
	}
}

func TestQuotaUnchangedUntilPeriodEnd(t *testing.T) {
	s, start, end := integrationFixture(t)
	mustPlan(t, s, "premium", 500)
	sub, _ := mustIssuedSubscription(t, s, "APP-1", "payments", "2026.1", "basic", start, end)
	if _, err := s.ChangePlan(sub.ID, "premium"); err != nil {
		t.Fatalf("change plan: %v", err)
	}
	current, err := s.QuotaAt(sub.ID, end.Add(-time.Hour))
	if err != nil {
		t.Fatalf("quota before boundary: %v", err)
	}
	if current != 1000 {
		t.Fatalf("current quota = %d, want 1000", current)
	}
	next, err := s.QuotaAt(sub.ID, end)
	if err != nil {
		t.Fatalf("quota at boundary: %v", err)
	}
	if next != 500 {
		t.Fatalf("next quota = %d, want 500", next)
	}
}

func TestHistoryAppendsResubscription(t *testing.T) {
	s, start, end := integrationFixture(t)
	sub, _ := mustIssuedSubscription(t, s, "APP-1", "payments", "2026.1", "basic", start, end)
	if _, err := s.Unsubscribe(sub.ID, start.Add(48*time.Hour)); err != nil {
		t.Fatalf("unsubscribe: %v", err)
	}
	second, err := s.ApplySubscription("APP-1", "payments", "2026.1", "basic", end, end.AddDate(0, 1, 0))
	if err != nil {
		t.Fatalf("reapply: %v", err)
	}
	history := s.History("APP-1", "payments")
	if len(history) != 2 {
		t.Fatalf("history length = %d, want 2", len(history))
	}
	if history[0].ID != sub.ID || history[0].State != impl.SubscriptionUnsubscribed {
		t.Fatalf("first history entry = %+v", history[0])
	}
	if history[1].ID != second.ID || history[1].State != impl.SubscriptionPending {
		t.Fatalf("second history entry = %+v", history[1])
	}
}
