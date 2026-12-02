package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrTokenNotFound   = errors.New("push registration token not found")
	ErrTokenExists     = errors.New("push registration token already exists")
	ErrTokenCooldown   = errors.New("push registration token in cooldown")
	ErrTokenBound      = errors.New("push registration token already bound")
	ErrTokenNotBound   = errors.New("push registration token not bound")
	ErrInvalidToken    = errors.New("invalid push registration token")
	ErrInvalidFeedback = errors.New("invalid provider feedback")
	ErrBadSnapshot     = errors.New("malformed push registration snapshot")
)

// TokenState is the lifecycle state of one push registration token.
type TokenState string

const (
	TokenStatePending   TokenState = "pending"
	TokenStateBound     TokenState = "bound"
	TokenStateRebinding TokenState = "rebinding"
	TokenStateInvalid   TokenState = "invalid"
	TokenStateCooldown  TokenState = "cooldown"
)

// FeedbackKind is the provider verdict for one push token.
type FeedbackKind string

const (
	FeedbackValid   FeedbackKind = "valid"
	FeedbackInvalid FeedbackKind = "invalid"
	FeedbackUnknown FeedbackKind = "unknown"
)

// PushBinding is one device binding of a push registration token.
type PushBinding struct {
	TokenID    string
	UserID     string
	DeviceID   string
	Active     bool
	BoundAt    time.Time
	ReleasedAt time.Time
}

// RegistrationView is the exported state of one push registration token.
type RegistrationView struct {
	TokenID       string
	DeviceID      string
	UserID        string
	State         TokenState
	CooldownUntil time.Time
}

// MessagingPushRegistration owns tokens, bindings and provider cooldowns.
type MessagingPushRegistration struct {
	cooldown time.Duration
}

// NewMessagingPushRegistration builds an empty registration service.
func NewMessagingPushRegistration(cooldown time.Duration) *MessagingPushRegistration {
	return &MessagingPushRegistration{cooldown: cooldown}
}

// RegisterToken registers one push token for a device.
func (m *MessagingPushRegistration) RegisterToken(tokenID, deviceID string, at time.Time) (RegistrationView, error) {
	return RegistrationView{}, errNotImplemented
}

// Bind attaches one pending token to a user.
func (m *MessagingPushRegistration) Bind(tokenID, userID string, at time.Time) (PushBinding, error) {
	return PushBinding{}, errNotImplemented
}

// Rebind moves one bound token to another user and releases the old binding.
func (m *MessagingPushRegistration) Rebind(tokenID, userID string, at time.Time) (PushBinding, error) {
	return PushBinding{}, errNotImplemented
}

// Feedback applies one provider verdict to a token.
func (m *MessagingPushRegistration) Feedback(tokenID string, kind FeedbackKind, at time.Time) (RegistrationView, error) {
	return RegistrationView{}, errNotImplemented
}

// PurgeExpired moves tokens whose cooldown has ended back to pending.
func (m *MessagingPushRegistration) PurgeExpired(now time.Time) ([]string, error) {
	return nil, errNotImplemented
}

// BatchPurge purges a named set of tokens whose cooldown has ended.
func (m *MessagingPushRegistration) BatchPurge(tokens []string, now time.Time) (int, error) {
	return 0, errNotImplemented
}

// BindingFor returns the current binding of one token.
func (m *MessagingPushRegistration) BindingFor(tokenID string) (PushBinding, bool) {
	return PushBinding{}, false
}

// TokensFor returns the active bindings of one user.
func (m *MessagingPushRegistration) TokensFor(userID string) []PushBinding {
	return nil
}

// ActiveDeliveries returns the token ids that can still deliver to one user.
func (m *MessagingPushRegistration) ActiveDeliveries(userID string) []string {
	return nil
}

// Registration returns the exported state of one token.
func (m *MessagingPushRegistration) Registration(tokenID string) (RegistrationView, bool) {
	return RegistrationView{}, false
}

// Snapshot serialises tokens, bindings and cooldowns.
func (m *MessagingPushRegistration) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the service content with a snapshot payload.
func (m *MessagingPushRegistration) Restore(data []byte) error {
	return errNotImplemented
}
