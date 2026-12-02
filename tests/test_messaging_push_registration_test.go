package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-messaging-02"
)

var pushBase = time.Date(2026, 4, 1, 8, 0, 0, 0, time.UTC)

func newPushService(t *testing.T) *impl.MessagingPushRegistration {
	t.Helper()
	return impl.NewMessagingPushRegistration(24 * time.Hour)
}

func registeredPushToken(t *testing.T, service *impl.MessagingPushRegistration, tokenID, deviceID string) impl.RegistrationView {
	t.Helper()
	view, err := service.RegisterToken(tokenID, deviceID, pushBase)
	if err != nil {
		t.Fatalf("RegisterToken(%q) failed: %v", tokenID, err)
	}
	return view
}

func boundPushToken(t *testing.T, service *impl.MessagingPushRegistration, tokenID, deviceID, userID string) impl.PushBinding {
	t.Helper()
	registeredPushToken(t, service, tokenID, deviceID)
	binding, err := service.Bind(tokenID, userID, pushBase.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("Bind(%q, %q) failed: %v", tokenID, userID, err)
	}
	return binding
}

func TestRegisterTokenStartsPending(t *testing.T) {
	service := newPushService(t)
	view := registeredPushToken(t, service, "tok-1", "device-1")
	if view.State != impl.TokenStatePending {
		t.Fatalf("state = %q, want pending", view.State)
	}
	if view.DeviceID != "device-1" || view.UserID != "" {
		t.Fatalf("registration = %+v, want device-1 without user", view)
	}
	if !view.CooldownUntil.IsZero() {
		t.Fatalf("cooldown until = %v, want zero", view.CooldownUntil)
	}
}

func TestBindTokenToUser(t *testing.T) {
	service := newPushService(t)
	binding := boundPushToken(t, service, "tok-1", "device-1", "user-1")
	if !binding.Active || binding.UserID != "user-1" || binding.DeviceID != "device-1" {
		t.Fatalf("binding = %+v, want active user-1 device-1", binding)
	}
	view, ok := service.Registration("tok-1")
	if !ok {
		t.Fatal("registration not found")
	}
	if view.State != impl.TokenStateBound || view.UserID != "user-1" {
		t.Fatalf("registration = %+v, want bound user-1", view)
	}
}

func TestActiveDeliveriesListsBoundToken(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	deliveries := service.ActiveDeliveries("user-1")
	if len(deliveries) != 1 || deliveries[0] != "tok-1" {
		t.Fatalf("deliveries = %v, want [tok-1]", deliveries)
	}
	tokens := service.TokensFor("user-1")
	if len(tokens) != 1 || tokens[0].TokenID != "tok-1" {
		t.Fatalf("tokens = %+v, want one tok-1 binding", tokens)
	}
}

func TestRebindReleasesOldUser(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	rebound, err := service.Rebind("tok-1", "user-2", pushBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("Rebind failed: %v", err)
	}
	if !rebound.Active || rebound.UserID != "user-2" {
		t.Fatalf("rebound binding = %+v, want active user-2", rebound)
	}
	if got := service.ActiveDeliveries("user-1"); len(got) != 0 {
		t.Fatalf("old user deliveries = %v, want none", got)
	}
	if got := service.ActiveDeliveries("user-2"); len(got) != 1 || got[0] != "tok-1" {
		t.Fatalf("new user deliveries = %v, want [tok-1]", got)
	}
}

func TestRebindUnboundTokenRejected(t *testing.T) {
	service := newPushService(t)
	registeredPushToken(t, service, "tok-1", "device-1")
	if _, err := service.Rebind("tok-1", "user-1", pushBase.Add(time.Hour)); !errors.Is(err, impl.ErrTokenNotBound) {
		t.Fatalf("Rebind error = %v, want ErrTokenNotBound", err)
	}
}

func TestInvalidFeedbackEntersCooldown(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	view, err := service.Feedback("tok-1", impl.FeedbackInvalid, pushBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("Feedback failed: %v", err)
	}
	if view.State != impl.TokenStateCooldown {
		t.Fatalf("state = %q, want cooldown", view.State)
	}
	wantUntil := pushBase.Add(time.Hour).Add(24 * time.Hour)
	if !view.CooldownUntil.Equal(wantUntil) {
		t.Fatalf("cooldown until = %v, want %v", view.CooldownUntil, wantUntil)
	}
	binding, ok := service.BindingFor("tok-1")
	if !ok {
		t.Fatal("binding record missing after invalid feedback")
	}
	if binding.Active {
		t.Fatalf("binding = %+v, want released", binding)
	}
	if got := service.ActiveDeliveries("user-1"); len(got) != 0 {
		t.Fatalf("deliveries after invalid feedback = %v, want none", got)
	}
}

func TestRegisterDuringCooldownRejected(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	if _, err := service.Feedback("tok-1", impl.FeedbackInvalid, pushBase.Add(time.Hour)); err != nil {
		t.Fatalf("Feedback failed: %v", err)
	}
	view, err := service.RegisterToken("tok-1", "device-2", pushBase.Add(2*time.Hour))
	if !errors.Is(err, impl.ErrTokenCooldown) {
		t.Fatalf("RegisterToken error = %v, want ErrTokenCooldown", err)
	}
	wantUntil := pushBase.Add(25 * time.Hour)
	if !view.CooldownUntil.Equal(wantUntil) {
		t.Fatalf("returned cooldown until = %v, want %v", view.CooldownUntil, wantUntil)
	}
}

func TestBindDuringCooldownRejected(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	if _, err := service.Feedback("tok-1", impl.FeedbackInvalid, pushBase.Add(time.Hour)); err != nil {
		t.Fatalf("Feedback failed: %v", err)
	}
	if _, err := service.Bind("tok-1", "user-2", pushBase.Add(2*time.Hour)); !errors.Is(err, impl.ErrTokenCooldown) {
		t.Fatalf("Bind error = %v, want ErrTokenCooldown", err)
	}
}

func TestPurgeBeforeExpiryKeepsCooldown(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	if _, err := service.Feedback("tok-1", impl.FeedbackInvalid, pushBase.Add(time.Hour)); err != nil {
		t.Fatalf("Feedback failed: %v", err)
	}
	purged, err := service.PurgeExpired(pushBase.Add(24 * time.Hour))
	if err != nil {
		t.Fatalf("PurgeExpired failed: %v", err)
	}
	if len(purged) != 0 {
		t.Fatalf("purged = %v, want none", purged)
	}
	view, ok := service.Registration("tok-1")
	if !ok {
		t.Fatal("registration not found")
	}
	if view.State != impl.TokenStateCooldown {
		t.Fatalf("state = %q, want cooldown", view.State)
	}
}

func TestPurgeAfterExpiryReturnsToken(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	if _, err := service.Feedback("tok-1", impl.FeedbackInvalid, pushBase.Add(time.Hour)); err != nil {
		t.Fatalf("Feedback failed: %v", err)
	}
	purged, err := service.PurgeExpired(pushBase.Add(25*time.Hour + time.Minute))
	if err != nil {
		t.Fatalf("PurgeExpired failed: %v", err)
	}
	if len(purged) != 1 || purged[0] != "tok-1" {
		t.Fatalf("purged = %v, want [tok-1]", purged)
	}
	view, ok := service.Registration("tok-1")
	if !ok {
		t.Fatal("registration not found")
	}
	if view.State != impl.TokenStatePending {
		t.Fatalf("state = %q, want pending", view.State)
	}
}

func TestRegisterAfterExpiryAllowed(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	if _, err := service.Feedback("tok-1", impl.FeedbackInvalid, pushBase.Add(time.Hour)); err != nil {
		t.Fatalf("Feedback failed: %v", err)
	}
	if _, err := service.PurgeExpired(pushBase.Add(25*time.Hour + time.Minute)); err != nil {
		t.Fatalf("PurgeExpired failed: %v", err)
	}
	view, err := service.RegisterToken("tok-1", "device-2", pushBase.Add(25*time.Hour+2*time.Minute))
	if err != nil {
		t.Fatalf("RegisterToken after expiry failed: %v", err)
	}
	if view.State != impl.TokenStatePending || view.DeviceID != "device-2" {
		t.Fatalf("registration = %+v, want pending device-2", view)
	}
}

func TestRepeatedInvalidFeedbackDoesNotExtendCooldown(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	if _, err := service.Feedback("tok-1", impl.FeedbackInvalid, pushBase.Add(time.Hour)); err != nil {
		t.Fatalf("first Feedback failed: %v", err)
	}
	view, err := service.Feedback("tok-1", impl.FeedbackInvalid, pushBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("second Feedback failed: %v", err)
	}
	wantUntil := pushBase.Add(25 * time.Hour)
	if !view.CooldownUntil.Equal(wantUntil) {
		t.Fatalf("cooldown until = %v, want unchanged %v", view.CooldownUntil, wantUntil)
	}
}

func TestBatchPurgeOnlyExpiredListed(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	boundPushToken(t, service, "tok-2", "device-2", "user-2")
	if _, err := service.Feedback("tok-1", impl.FeedbackInvalid, pushBase.Add(time.Hour)); err != nil {
		t.Fatalf("tok-1 Feedback failed: %v", err)
	}
	if _, err := service.Feedback("tok-2", impl.FeedbackInvalid, pushBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("tok-2 Feedback failed: %v", err)
	}
	count, err := service.BatchPurge([]string{"tok-1", "tok-2"}, pushBase.Add(25*time.Hour+30*time.Minute))
	if err != nil {
		t.Fatalf("BatchPurge failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("purged count = %d, want 1", count)
	}
	first, _ := service.Registration("tok-1")
	second, _ := service.Registration("tok-2")
	if first.State != impl.TokenStatePending {
		t.Fatalf("tok-1 state = %q, want pending", first.State)
	}
	if second.State != impl.TokenStateCooldown {
		t.Fatalf("tok-2 state = %q, want cooldown", second.State)
	}
}

func TestUnknownFeedbackKeepsBinding(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	view, err := service.Feedback("tok-1", impl.FeedbackUnknown, pushBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("Feedback failed: %v", err)
	}
	if view.State != impl.TokenStateBound {
		t.Fatalf("state = %q, want bound", view.State)
	}
	if got := service.ActiveDeliveries("user-1"); len(got) != 1 || got[0] != "tok-1" {
		t.Fatalf("deliveries = %v, want [tok-1]", got)
	}
}

func TestSnapshotRestorePreservesCooldown(t *testing.T) {
	service := newPushService(t)
	boundPushToken(t, service, "tok-1", "device-1", "user-1")
	if _, err := service.Feedback("tok-1", impl.FeedbackInvalid, pushBase.Add(time.Hour)); err != nil {
		t.Fatalf("Feedback failed: %v", err)
	}
	payload, err := service.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewMessagingPushRegistration(24 * time.Hour)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	view, ok := restored.Registration("tok-1")
	if !ok {
		t.Fatal("restored registration not found")
	}
	if view.State != impl.TokenStateCooldown {
		t.Fatalf("restored state = %q, want cooldown", view.State)
	}
	if !view.CooldownUntil.Equal(pushBase.Add(25 * time.Hour)) {
		t.Fatalf("restored cooldown until = %v", view.CooldownUntil)
	}
	if got := restored.ActiveDeliveries("user-1"); len(got) != 0 {
		t.Fatalf("restored deliveries = %v, want none", got)
	}
}
