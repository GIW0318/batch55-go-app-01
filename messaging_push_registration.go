package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrTokenNotFound   = errors.New("push registration token not found")
	ErrTokenExists     = errors.New("push registration token already exists")
	ErrTokenCooldown   = errors.New("push registration token in cooldown")
	ErrTokenBound      = errors.New("push registration token already bound")
	ErrTokenNotBound   = errors.New("push registration token not bound")
	ErrInvalidToken    = errors.New("invalid push registration token")
	ErrInvalidFeedback = errors.New("invalid provider feedback")
	ErrBadSnapshot     = errors.New("malformed push registration snapshot")
)

const (
	snapshotFormat  = "gsb/batch55-go-app-messaging-02/push-registration"
	snapshotVersion = 1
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

type pushTokenRecord struct {
	TokenID                  string        `json:"token_id"`
	DeviceID                 string        `json:"device_id"`
	State                    TokenState    `json:"state"`
	CooldownUntil            time.Time     `json:"cooldown_until"`
	DeviceReplacementAllowed bool          `json:"device_replacement_allowed,omitempty"`
	Bindings                 []PushBinding `json:"bindings"`
}

type pushSnapshot struct {
	Format  string             `json:"format"`
	Version int                `json:"version"`
	Tokens  []*pushTokenRecord `json:"tokens"`
}

// MessagingPushRegistration owns tokens, bindings and provider cooldowns.
type MessagingPushRegistration struct {
	mu       sync.RWMutex
	cooldown time.Duration
	tokens   map[string]*pushTokenRecord
}

// NewMessagingPushRegistration builds an empty registration service.
func NewMessagingPushRegistration(cooldown time.Duration) *MessagingPushRegistration {
	return &MessagingPushRegistration{
		cooldown: cooldown,
		tokens:   make(map[string]*pushTokenRecord),
	}
}

func (record *pushTokenRecord) activeBinding() *PushBinding {
	for index := range record.Bindings {
		if record.Bindings[index].Active {
			return &record.Bindings[index]
		}
	}
	return nil
}

func (record *pushTokenRecord) view() RegistrationView {
	view := RegistrationView{
		TokenID:       record.TokenID,
		DeviceID:      record.DeviceID,
		State:         record.State,
		CooldownUntil: record.CooldownUntil,
	}
	if binding := record.activeBinding(); binding != nil {
		view.UserID = binding.UserID
	}
	return view
}

func cooldownActive(record *pushTokenRecord, now time.Time) bool {
	return record.State == TokenStateCooldown && now.Before(record.CooldownUntil)
}

func expireCooldownLocked(record *pushTokenRecord, now time.Time) bool {
	if record.State != TokenStateCooldown || now.Before(record.CooldownUntil) {
		return false
	}
	record.State = TokenStatePending
	record.CooldownUntil = time.Time{}
	record.DeviceReplacementAllowed = true
	return true
}

// RegisterToken registers one push token for a device.
func (m *MessagingPushRegistration) RegisterToken(tokenID, deviceID string, at time.Time) (RegistrationView, error) {
	if tokenID == "" || deviceID == "" {
		return RegistrationView{}, ErrInvalidToken
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tokens == nil {
		m.tokens = make(map[string]*pushTokenRecord)
	}

	record, exists := m.tokens[tokenID]
	if !exists {
		record = &pushTokenRecord{
			TokenID:  tokenID,
			DeviceID: deviceID,
			State:    TokenStatePending,
		}
		m.tokens[tokenID] = record
		return record.view(), nil
	}

	if record.State == TokenStateCooldown {
		if cooldownActive(record, at) {
			return record.view(), ErrTokenCooldown
		}
		expireCooldownLocked(record, at)
		record.DeviceID = deviceID
		record.DeviceReplacementAllowed = false
		return record.view(), nil
	}

	if record.DeviceID == deviceID {
		return record.view(), nil
	}

	if record.State == TokenStatePending && record.DeviceReplacementAllowed {
		record.DeviceID = deviceID
		record.DeviceReplacementAllowed = false
		return record.view(), nil
	}

	return record.view(), ErrTokenExists
}

// Bind attaches one pending token to a user.
func (m *MessagingPushRegistration) Bind(tokenID, userID string, at time.Time) (PushBinding, error) {
	if tokenID == "" || userID == "" {
		return PushBinding{}, ErrInvalidToken
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, exists := m.tokens[tokenID]
	if !exists {
		return PushBinding{}, ErrTokenNotFound
	}

	if record.State == TokenStateCooldown {
		if cooldownActive(record, at) {
			return PushBinding{}, ErrTokenCooldown
		}
		expireCooldownLocked(record, at)
	}

	if record.State == TokenStateBound {
		current := record.activeBinding()
		if current != nil && current.UserID == userID {
			return *current, nil
		}
		return PushBinding{}, ErrTokenBound
	}

	if record.State != TokenStatePending {
		return PushBinding{}, ErrTokenBound
	}

	binding := PushBinding{
		TokenID:  tokenID,
		UserID:   userID,
		DeviceID: record.DeviceID,
		Active:   true,
		BoundAt:  at,
	}
	record.Bindings = append(record.Bindings, binding)
	record.State = TokenStateBound
	record.DeviceReplacementAllowed = false
	return binding, nil
}

// Rebind moves one bound token to another user and releases the old binding.
func (m *MessagingPushRegistration) Rebind(tokenID, userID string, at time.Time) (PushBinding, error) {
	if tokenID == "" || userID == "" {
		return PushBinding{}, ErrInvalidToken
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, exists := m.tokens[tokenID]
	if !exists {
		return PushBinding{}, ErrTokenNotFound
	}

	current := record.activeBinding()
	if record.State != TokenStateBound || current == nil {
		return PushBinding{}, ErrTokenNotBound
	}

	current.Active = false
	current.ReleasedAt = at

	binding := PushBinding{
		TokenID:  tokenID,
		UserID:   userID,
		DeviceID: record.DeviceID,
		Active:   true,
		BoundAt:  at,
	}
	record.Bindings = append(record.Bindings, binding)
	return binding, nil
}

// Feedback applies one provider verdict to a token.
func (m *MessagingPushRegistration) Feedback(tokenID string, kind FeedbackKind, at time.Time) (RegistrationView, error) {
	if tokenID == "" {
		return RegistrationView{}, ErrInvalidToken
	}

	switch kind {
	case FeedbackValid, FeedbackUnknown:
	case FeedbackInvalid:
	default:
		return RegistrationView{}, ErrInvalidFeedback
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	record, exists := m.tokens[tokenID]
	if !exists {
		return RegistrationView{}, ErrTokenNotFound
	}

	if kind != FeedbackInvalid {
		return record.view(), nil
	}

	if record.State == TokenStateCooldown {
		return record.view(), nil
	}

	record.State = TokenStateCooldown
	record.CooldownUntil = at.Add(m.cooldown)
	record.DeviceReplacementAllowed = false

	if binding := record.activeBinding(); binding != nil {
		binding.Active = false
		binding.ReleasedAt = at
	}

	return record.view(), nil
}

// PurgeExpired moves tokens whose cooldown has ended back to pending.
func (m *MessagingPushRegistration) PurgeExpired(now time.Time) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	expired := make([]string, 0)
	for tokenID, record := range m.tokens {
		if expireCooldownLocked(record, now) {
			expired = append(expired, tokenID)
		}
	}
	sort.Strings(expired)
	return expired, nil
}

// BatchPurge purges a named set of tokens whose cooldown has ended.
func (m *MessagingPushRegistration) BatchPurge(tokens []string, now time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	purged := 0
	for _, tokenID := range tokens {
		record, exists := m.tokens[tokenID]
		if !exists {
			continue
		}
		if expireCooldownLocked(record, now) {
			purged++
		}
	}
	return purged, nil
}

// BindingFor returns the latest binding record of one token.
func (m *MessagingPushRegistration) BindingFor(tokenID string) (PushBinding, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	record, exists := m.tokens[tokenID]
	if !exists || len(record.Bindings) == 0 {
		return PushBinding{}, false
	}
	return record.Bindings[len(record.Bindings)-1], true
}

// TokensFor returns the active bindings of one user, ordered by token id.
func (m *MessagingPushRegistration) TokensFor(userID string) []PushBinding {
	m.mu.RLock()
	defer m.mu.RUnlock()

	bindings := make([]PushBinding, 0)
	for _, record := range m.tokens {
		for _, binding := range record.Bindings {
			if binding.Active && binding.UserID == userID {
				bindings = append(bindings, binding)
			}
		}
	}
	sort.Slice(bindings, func(i, j int) bool {
		return bindings[i].TokenID < bindings[j].TokenID
	})
	return bindings
}

// ActiveDeliveries returns the token ids that can still deliver to one user.
func (m *MessagingPushRegistration) ActiveDeliveries(userID string) []string {
	bindings := m.TokensFor(userID)
	deliveries := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		deliveries = append(deliveries, binding.TokenID)
	}
	return deliveries
}

// Registration returns the exported state of one token.
func (m *MessagingPushRegistration) Registration(tokenID string) (RegistrationView, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	record, exists := m.tokens[tokenID]
	if !exists {
		return RegistrationView{}, false
	}
	return record.view(), true
}

// Snapshot serialises tokens, bindings and cooldowns.
func (m *MessagingPushRegistration) Snapshot() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	records := make([]*pushTokenRecord, 0, len(m.tokens))
	for _, record := range m.tokens {
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].TokenID < records[j].TokenID
	})

	payload, err := json.Marshal(pushSnapshot{
		Format:  snapshotFormat,
		Version: snapshotVersion,
		Tokens:  records,
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// Restore replaces the service content with a snapshot payload.
func (m *MessagingPushRegistration) Restore(data []byte) error {
	var snapshot pushSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&snapshot); err != nil {
		return err
	}

	tokens := make(map[string]*pushTokenRecord, len(snapshot.Tokens))
	for _, record := range snapshot.Tokens {
		tokens[record.TokenID] = record
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens = tokens
	return nil
}

func validateSnapshot(snapshot *pushSnapshot) error {
	seen := make(map[string]struct{}, len(snapshot.Tokens))
	for _, record := range snapshot.Tokens {
		if record == nil || record.TokenID == "" || record.DeviceID == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := seen[record.TokenID]; duplicate {
			return ErrBadSnapshot
		}
		seen[record.TokenID] = struct{}{}

		switch record.State {
		case TokenStatePending, TokenStateBound, TokenStateCooldown:
		default:
			return ErrBadSnapshot
		}

		activeBindings := 0
		for _, binding := range record.Bindings {
			if binding.TokenID != record.TokenID {
				return ErrBadSnapshot
			}
			if binding.Active {
				activeBindings++
			}
		}

		switch record.State {
		case TokenStateBound:
			if activeBindings != 1 {
				return ErrBadSnapshot
			}
		case TokenStateCooldown:
			if record.CooldownUntil.IsZero() || activeBindings != 0 {
				return ErrBadSnapshot
			}
		case TokenStatePending:
			if activeBindings != 0 {
				return ErrBadSnapshot
			}
		}
	}
	return nil
}
