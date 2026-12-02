package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-crm-06"
)

var crmBase = time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC)

func newReferralLedger(t *testing.T) *impl.CrmReferralRelation {
	t.Helper()
	return impl.NewCrmReferralRelation(impl.ReferralConfig{
		QualificationWindow: 7 * 24 * time.Hour,
		MaturityWindow:      14 * 24 * time.Hour,
	})
}

func mustProfile(t *testing.T, c *impl.CrmReferralRelation, accountID, household, device, tool string) {
	t.Helper()
	if err := c.RegisterProfile(accountID, household, device, tool); err != nil {
		t.Fatalf("RegisterProfile(%q) error: %v", accountID, err)
	}
}

func mustInvite(t *testing.T, c *impl.CrmReferralRelation, inviter, referee string, at time.Time) impl.ReferralRelation {
	t.Helper()
	rel, err := c.Invite(inviter, referee, at)
	if err != nil {
		t.Fatalf("Invite(%q, %q) error: %v", inviter, referee, err)
	}
	return rel
}

func mustAccept(t *testing.T, c *impl.CrmReferralRelation, relationID string, at time.Time) impl.ReferralRelation {
	t.Helper()
	rel, err := c.AcceptCandidate(relationID, at)
	if err != nil {
		t.Fatalf("AcceptCandidate(%q) error: %v", relationID, err)
	}
	return rel
}

func cleanPayment(id string, at time.Time) impl.PaymentEvent {
	return impl.PaymentEvent{
		PaymentID:           id,
		Amount:              9900,
		Succeeded:           true,
		HouseholdID:         "hh-referee",
		DeviceID:            "dev-referee",
		PaymentInstrumentID: "tool-referee",
		PaidAt:              at,
	}
}

func mustEffective(t *testing.T, c *impl.CrmReferralRelation) (impl.ReferralRelation, impl.ReferralRewardMaturity) {
	t.Helper()
	mustProfile(t, c, "inviter", "hh-inviter", "dev-inviter", "tool-inviter")
	mustProfile(t, c, "referee", "hh-referee", "dev-referee", "tool-referee")
	rel := mustInvite(t, c, "inviter", "referee", crmBase)
	accepted := mustAccept(t, c, rel.ID, crmBase.Add(time.Hour))
	payment := cleanPayment("pay-1", accepted.AcceptedAt.Add(time.Minute))
	result, err := c.Qualify(rel.ID, payment)
	if err != nil {
		t.Fatalf("Qualify error: %v", err)
	}
	if result.Reward == nil {
		t.Fatalf("Qualify produced no reward")
	}
	return result.Relation, *result.Reward
}

func TestRegisterProfileRejectsEmptyFields(t *testing.T) {
	c := newReferralLedger(t)
	for _, tc := range []struct {
		name                          string
		account, household, dev, tool string
	}{
		{"empty account", "", "h1", "d1", "p1"},
		{"empty household", "a1", "", "d1", "p1"},
		{"empty device", "a1", "h1", "", "p1"},
		{"empty payment tool", "a1", "h1", "d1", ""},
	} {
		if err := c.RegisterProfile(tc.account, tc.household, tc.dev, tc.tool); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("%s: RegisterProfile error = %v, want %v", tc.name, err, impl.ErrInvalidInput)
		}
	}
}

func TestInviteCreatesCandidateRelation(t *testing.T) {
	c := newReferralLedger(t)
	mustProfile(t, c, "inviter", "hh-inviter", "dev-inviter", "tool-inviter")
	rel := mustInvite(t, c, "inviter", "referee", crmBase)

	if rel.State != impl.RelationCandidate {
		t.Fatalf("relation state = %q, want %q", rel.State, impl.RelationCandidate)
	}
	if rel.InviterID != "inviter" || rel.RefereeID != "referee" {
		t.Fatalf("relation identities = %q -> %q, want inviter -> referee", rel.InviterID, rel.RefereeID)
	}
	if !rel.CreatedAt.Equal(crmBase) {
		t.Fatalf("relation created at %v, want %v", rel.CreatedAt, crmBase)
	}
	if got := len(c.CandidateRelations("referee")); got != 1 {
		t.Fatalf("candidate relation count = %d, want 1", got)
	}
	if _, ok := c.RewardOf(rel.ID); ok {
		t.Fatalf("candidate relation already has a reward")
	}
}

func TestInviteRejectsSelfMissingProfileAndDuplicate(t *testing.T) {
	c := newReferralLedger(t)
	mustProfile(t, c, "inviter", "hh-inviter", "dev-inviter", "tool-inviter")

	if _, err := c.Invite("inviter", "inviter", crmBase); !errors.Is(err, impl.ErrSameAccount) {
		t.Fatalf("self invitation error = %v, want %v", err, impl.ErrSameAccount)
	}
	if _, err := c.Invite("nobody", "referee", crmBase); !errors.Is(err, impl.ErrProfileNotFound) {
		t.Fatalf("missing inviter profile error = %v, want %v", err, impl.ErrProfileNotFound)
	}
	first := mustInvite(t, c, "inviter", "referee", crmBase)
	second, err := c.Invite("inviter", "referee", crmBase.Add(time.Minute))
	if !errors.Is(err, impl.ErrRelationExists) {
		t.Fatalf("duplicate invitation error = %v, want %v", err, impl.ErrRelationExists)
	}
	if second.ID != "" && second.ID == first.ID {
		t.Fatalf("duplicate invitation returned the existing relation %q", second.ID)
	}
}

func TestInviteRejectsRefereeWithEffectiveRelation(t *testing.T) {
	c := newReferralLedger(t)
	mustProfile(t, c, "inviter-1", "hh-1", "dev-1", "tool-1")
	mustProfile(t, c, "inviter-2", "hh-2", "dev-2", "tool-2")
	mustProfile(t, c, "referee", "hh-ref", "dev-ref", "tool-ref")

	rel := mustInvite(t, c, "inviter-1", "referee", crmBase)
	mustAccept(t, c, rel.ID, crmBase.Add(time.Hour))
	if _, err := c.Qualify(rel.ID, cleanPayment("pay-1", crmBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("Qualify error: %v", err)
	}
	if _, err := c.Invite("inviter-2", "referee", crmBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrAlreadyEffective) {
		t.Fatalf("invitation to effective referee error = %v, want %v", err, impl.ErrAlreadyEffective)
	}
}

func TestAcceptCandidateStartsQualificationWindow(t *testing.T) {
	c := newReferralLedger(t)
	mustProfile(t, c, "inviter", "hh-inviter", "dev-inviter", "tool-inviter")
	rel := mustInvite(t, c, "inviter", "referee", crmBase)
	acceptedAt := crmBase.Add(2 * time.Hour)
	accepted := mustAccept(t, c, rel.ID, acceptedAt)

	if accepted.State != impl.RelationQualifying {
		t.Fatalf("accepted state = %q, want %q", accepted.State, impl.RelationQualifying)
	}
	if !accepted.AcceptedAt.Equal(acceptedAt) {
		t.Fatalf("accepted at %v, want %v", accepted.AcceptedAt, acceptedAt)
	}
	if want := acceptedAt.Add(7 * 24 * time.Hour); !accepted.ExpiresAt.Equal(want) {
		t.Fatalf("qualification window ends at %v, want %v", accepted.ExpiresAt, want)
	}
	if _, err := c.AcceptCandidate(rel.ID, acceptedAt.Add(time.Minute)); !errors.Is(err, impl.ErrRelationState) {
		t.Fatalf("second acceptance error = %v, want %v", err, impl.ErrRelationState)
	}
}

func TestExpireClosesElapsedQualificationWindows(t *testing.T) {
	c := newReferralLedger(t)
	mustProfile(t, c, "inviter", "hh-inviter", "dev-inviter", "tool-inviter")
	relA := mustInvite(t, c, "inviter", "referee-a", crmBase)
	relB := mustInvite(t, c, "inviter", "referee-b", crmBase.Add(time.Minute))
	mustAccept(t, c, relA.ID, crmBase.Add(time.Hour))
	mustAccept(t, c, relB.ID, crmBase.Add(time.Hour))

	late := crmBase.Add(8 * 24 * time.Hour)
	expired, err := c.Expire(late)
	if err != nil {
		t.Fatalf("Expire error: %v", err)
	}
	if expired != 2 {
		t.Fatalf("expired relation count = %d, want 2", expired)
	}
	for _, referee := range []string{"referee-a", "referee-b"} {
		rel, ok := c.RelationOf(referee)
		if !ok || rel.State != impl.RelationExpired {
			t.Fatalf("relation of %q = %+v ok=%v, want expired", referee, rel, ok)
		}
	}
	again, err := c.Expire(late.Add(time.Hour))
	if err != nil {
		t.Fatalf("second Expire error: %v", err)
	}
	if again != 0 {
		t.Fatalf("second Expire count = %d, want 0", again)
	}
	if _, err := c.AcceptCandidate(relA.ID, late); !errors.Is(err, impl.ErrRelationState) {
		t.Fatalf("accept expired candidate error = %v, want %v", err, impl.ErrRelationState)
	}
}

func TestQualifyAfterWindowRejected(t *testing.T) {
	c := newReferralLedger(t)
	mustProfile(t, c, "inviter", "hh-inviter", "dev-inviter", "tool-inviter")
	rel := mustInvite(t, c, "inviter", "referee", crmBase)
	mustAccept(t, c, rel.ID, crmBase.Add(time.Hour))
	if _, err := c.Expire(crmBase.Add(8 * 24 * time.Hour)); err != nil {
		t.Fatalf("Expire error: %v", err)
	}

	result, err := c.Qualify(rel.ID, cleanPayment("pay-late", crmBase.Add(8*24*time.Hour)))
	if !errors.Is(err, impl.ErrRelationState) {
		t.Fatalf("late Qualify error = %v, want %v", err, impl.ErrRelationState)
	}
	if result.Reward != nil {
		t.Fatalf("late Qualify created a reward")
	}
	if _, ok := c.RewardOf(rel.ID); ok {
		t.Fatalf("reward exists for an expired relation")
	}
}

func TestQualifyRejectsRefundedPayment(t *testing.T) {
	c := newReferralLedger(t)
	mustProfile(t, c, "inviter", "hh-inviter", "dev-inviter", "tool-inviter")
	rel := mustInvite(t, c, "inviter", "referee", crmBase)
	mustAccept(t, c, rel.ID, crmBase.Add(time.Hour))

	payment := cleanPayment("pay-refunded", crmBase.Add(2*time.Hour))
	payment.Refunded = true
	result, err := c.Qualify(rel.ID, payment)
	if !errors.Is(err, impl.ErrPaymentIneligible) {
		t.Fatalf("refunded payment error = %v, want %v", err, impl.ErrPaymentIneligible)
	}
	if result.Reward != nil {
		t.Fatalf("refunded payment created a reward")
	}
	relAfter, ok := c.RelationOf("referee")
	if !ok || relAfter.State != impl.RelationQualifying {
		t.Fatalf("relation after refunded payment = %+v ok=%v, want qualifying", relAfter, ok)
	}
}

func TestQualifyDeviceMatchExpiresRelation(t *testing.T) {
	c := newReferralLedger(t)
	mustProfile(t, c, "inviter", "hh-inviter", "dev-inviter", "tool-inviter")
	rel := mustInvite(t, c, "inviter", "referee", crmBase)
	mustAccept(t, c, rel.ID, crmBase.Add(time.Hour))

	payment := cleanPayment("pay-device", crmBase.Add(2*time.Hour))
	payment.DeviceID = "dev-inviter"
	result, err := c.Qualify(rel.ID, payment)
	if err != nil {
		t.Fatalf("Qualify error: %v", err)
	}
	if result.Relation.State != impl.RelationExpired {
		t.Fatalf("relation state after device match = %q, want %q", result.Relation.State, impl.RelationExpired)
	}
	if result.Reason != impl.ReasonDeviceMatch {
		t.Fatalf("qualification reason = %q, want %q", result.Reason, impl.ReasonDeviceMatch)
	}
	if result.Reward != nil {
		t.Fatalf("device match created a reward")
	}
	if _, ok := c.RewardOf(rel.ID); ok {
		t.Fatalf("device match left a reward record")
	}
}

func TestQualifyPaymentToolMatchExpiresRelation(t *testing.T) {
	c := newReferralLedger(t)
	mustProfile(t, c, "inviter", "hh-inviter", "dev-inviter", "tool-inviter")
	rel := mustInvite(t, c, "inviter", "referee", crmBase)
	mustAccept(t, c, rel.ID, crmBase.Add(time.Hour))

	payment := cleanPayment("pay-tool", crmBase.Add(2*time.Hour))
	payment.PaymentInstrumentID = "tool-inviter"
	result, err := c.Qualify(rel.ID, payment)
	if err != nil {
		t.Fatalf("Qualify error: %v", err)
	}
	if result.Relation.State != impl.RelationExpired {
		t.Fatalf("relation state after payment tool match = %q, want %q", result.Relation.State, impl.RelationExpired)
	}
	if result.Reason != impl.ReasonPaymentToolMatch {
		t.Fatalf("qualification reason = %q, want %q", result.Reason, impl.ReasonPaymentToolMatch)
	}
	if result.Reward != nil {
		t.Fatalf("payment tool match created a reward")
	}
}

func TestQualifyCreatesSinglePendingReward(t *testing.T) {
	c := newReferralLedger(t)
	mustProfile(t, c, "inviter", "hh-inviter", "dev-inviter", "tool-inviter")
	rel := mustInvite(t, c, "inviter", "referee", crmBase)
	mustAccept(t, c, rel.ID, crmBase.Add(time.Hour))
	paidAt := crmBase.Add(3 * time.Hour)

	result, err := c.Qualify(rel.ID, cleanPayment("pay-1", paidAt))
	if err != nil {
		t.Fatalf("Qualify error: %v", err)
	}
	if result.Relation.State != impl.RelationEffective {
		t.Fatalf("relation state = %q, want %q", result.Relation.State, impl.RelationEffective)
	}
	if !result.Relation.EffectiveAt.Equal(paidAt) {
		t.Fatalf("effective at %v, want %v", result.Relation.EffectiveAt, paidAt)
	}
	if result.Reward == nil {
		t.Fatalf("qualification returned no reward")
	}
	reward := *result.Reward
	if reward.State != impl.RewardPendingMaturity {
		t.Fatalf("reward state = %q, want %q", reward.State, impl.RewardPendingMaturity)
	}
	if want := paidAt.Add(14 * 24 * time.Hour); !reward.MatureAt.Equal(want) {
		t.Fatalf("reward matures at %v, want %v", reward.MatureAt, want)
	}
	if _, err := c.Qualify(rel.ID, cleanPayment("pay-2", paidAt.Add(time.Minute))); !errors.Is(err, impl.ErrRelationState) {
		t.Fatalf("second Qualify error = %v, want %v", err, impl.ErrRelationState)
	}
	after, ok := c.RewardOf(rel.ID)
	if !ok || after.State != impl.RewardPendingMaturity {
		t.Fatalf("reward after second Qualify = %+v ok=%v, want single pending reward", after, ok)
	}
}

func TestSecondCandidateCannotBecomeEffective(t *testing.T) {
	c := newReferralLedger(t)
	mustProfile(t, c, "inviter-1", "hh-1", "dev-1", "tool-1")
	mustProfile(t, c, "inviter-2", "hh-2", "dev-2", "tool-2")
	relA := mustInvite(t, c, "inviter-1", "referee", crmBase)
	relB := mustInvite(t, c, "inviter-2", "referee", crmBase.Add(time.Second))
	mustAccept(t, c, relA.ID, crmBase.Add(time.Hour))
	mustAccept(t, c, relB.ID, crmBase.Add(time.Hour))

	if _, err := c.Qualify(relA.ID, cleanPayment("pay-a", crmBase.Add(2*time.Hour))); err != nil {
		t.Fatalf("Qualify(relA) error: %v", err)
	}
	relations := c.CandidateRelations("referee")
	effective := 0
	for _, rel := range relations {
		if rel.State == impl.RelationEffective {
			effective++
		}
		if rel.ID == relB.ID && rel.State != impl.RelationExpired {
			t.Fatalf("sibling candidate state = %q, want %q", rel.State, impl.RelationExpired)
		}
	}
	if effective != 1 {
		t.Fatalf("effective relation count = %d, want 1", effective)
	}
	if _, err := c.Qualify(relB.ID, cleanPayment("pay-b", crmBase.Add(3*time.Hour))); !errors.Is(err, impl.ErrRelationState) {
		t.Fatalf("Qualify(relB) error = %v, want %v", err, impl.ErrRelationState)
	}
	current, ok := c.RelationOf("referee")
	if !ok || current.ID != relA.ID {
		t.Fatalf("relation of referee = %+v ok=%v, want relA", current, ok)
	}
}

func TestIssueRewardRequiresMaturity(t *testing.T) {
	c := newReferralLedger(t)
	rel, reward := mustEffective(t, c)

	if _, err := c.IssueReward(rel.ID, reward.MatureAt.Add(-time.Nanosecond)); !errors.Is(err, impl.ErrRewardNotMature) {
		t.Fatalf("early IssueReward error = %v, want %v", err, impl.ErrRewardNotMature)
	}
	pending, ok := c.RewardOf(rel.ID)
	if !ok || pending.State != impl.RewardPendingMaturity {
		t.Fatalf("reward after early issue = %+v ok=%v, want pending", pending, ok)
	}
	issued, err := c.IssueReward(rel.ID, reward.MatureAt)
	if err != nil {
		t.Fatalf("IssueReward error: %v", err)
	}
	if issued.State != impl.RewardIssued {
		t.Fatalf("issued reward state = %q, want %q", issued.State, impl.RewardIssued)
	}
	if !issued.IssuedAt.Equal(reward.MatureAt) {
		t.Fatalf("issued at %v, want %v", issued.IssuedAt, reward.MatureAt)
	}
	if _, err := c.IssueReward(rel.ID, reward.MatureAt.Add(time.Hour)); !errors.Is(err, impl.ErrRewardState) {
		t.Fatalf("second IssueReward error = %v, want %v", err, impl.ErrRewardState)
	}
}

func TestRefundAfterIssueReversesOriginalRewardOnly(t *testing.T) {
	c := newReferralLedger(t)
	rel, reward := mustEffective(t, c)
	issued, err := c.IssueReward(rel.ID, reward.MatureAt)
	if err != nil {
		t.Fatalf("IssueReward error: %v", err)
	}
	refundedAt := reward.MatureAt.Add(48 * time.Hour)

	reversed, err := c.Refund(impl.RefundEvent{RewardID: issued.ID, PaymentID: "pay-1", RefundedAt: refundedAt})
	if err != nil {
		t.Fatalf("Refund error: %v", err)
	}
	if reversed.State != impl.RewardReversed {
		t.Fatalf("reversed reward state = %q, want %q", reversed.State, impl.RewardReversed)
	}
	if !reversed.ReversedAt.Equal(refundedAt) {
		t.Fatalf("reversed at %v, want %v", reversed.ReversedAt, refundedAt)
	}
	if reversed.ReversedPaymentID != "pay-1" {
		t.Fatalf("reversed payment = %q, want pay-1", reversed.ReversedPaymentID)
	}
	after, ok := c.RewardOf(rel.ID)
	if !ok || after.ID != issued.ID || after.State != impl.RewardReversed {
		t.Fatalf("reward after refund = %+v ok=%v, want original reversed", after, ok)
	}
	if _, err := c.Refund(impl.RefundEvent{RewardID: issued.ID, PaymentID: "pay-1", RefundedAt: refundedAt.Add(time.Hour)}); !errors.Is(err, impl.ErrRewardState) {
		t.Fatalf("second refund error = %v, want %v", err, impl.ErrRewardState)
	}
	if _, err := c.Refund(impl.RefundEvent{RewardID: "reward-missing", PaymentID: "pay-x", RefundedAt: refundedAt}); !errors.Is(err, impl.ErrRewardNotFound) {
		t.Fatalf("unknown reward refund error = %v, want %v", err, impl.ErrRewardNotFound)
	}
}

func TestSnapshotRestoreKeepsRelationsAndRewards(t *testing.T) {
	c := newReferralLedger(t)
	rel, reward := mustEffective(t, c)
	if _, err := c.IssueReward(rel.ID, reward.MatureAt); err != nil {
		t.Fatalf("IssueReward error: %v", err)
	}
	pending := mustInvite(t, c, "inviter", "referee-2", crmBase.Add(2*time.Hour))
	mustAccept(t, c, pending.ID, crmBase.Add(3*time.Hour))

	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}
	restored := newReferralLedger(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	effective, ok := restored.RelationOf("referee")
	if !ok || effective.State != impl.RelationEffective {
		t.Fatalf("restored effective relation = %+v ok=%v", effective, ok)
	}
	restoredReward, ok := restored.RewardOf(rel.ID)
	if !ok || restoredReward.State != impl.RewardIssued {
		t.Fatalf("restored reward = %+v ok=%v, want issued", restoredReward, ok)
	}
	qualifying, ok := restored.RelationOf("referee-2")
	if !ok || qualifying.State != impl.RelationQualifying {
		t.Fatalf("restored qualifying relation = %+v ok=%v", qualifying, ok)
	}
	if err := restored.Restore([]byte("broken-referral-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore corrupt error = %v, want %v", err, impl.ErrBadSnapshot)
	}
	if _, ok := restored.RewardOf(rel.ID); !ok {
		t.Fatalf("existing reward disappeared after rejected restore")
	}
}
