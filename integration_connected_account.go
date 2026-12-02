package task

import (
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrInvalidConnection  = errors.New("invalid connection")
	ErrConnectionExists   = errors.New("connection id already exists")
	ErrConnectionNotFound = errors.New("connection not found")
	ErrStaleGeneration    = errors.New("stale refresh generation")
	ErrRefreshNotAllowed  = errors.New("refresh not allowed in current state")
	ErrReauthNotAllowed   = errors.New("reauthorization not allowed in current state")
	ErrConnectionRevoked  = errors.New("connection revoked")
	ErrUnknownOutcome     = errors.New("unknown refresh outcome")
)

// ConnectionState enumerates the lifecycle of an external account connection.
type ConnectionState string

const (
	StateConnected     ConnectionState = "connected"
	StateRefreshing    ConnectionState = "refreshing"
	StateRetryLimited  ConnectionState = "retry_limited"
	StatePendingReauth ConnectionState = "pending_reauth"
	StateRevoked       ConnectionState = "revoked"
)

// RefreshOutcome is the classified result of one credential refresh attempt.
type RefreshOutcome string

const (
	RefreshSuccess   RefreshOutcome = "success"
	RefreshTransient RefreshOutcome = "transient"
	RefreshPermanent RefreshOutcome = "permanent"
)

// Next-step action labels returned alongside connection state.
const (
	ActionNone        = "none"
	ActionRetry       = "retry_after_backoff"
	ActionReauthorize = "reauthorize"
)

// MaxRefreshAttempts is the hard retry ceiling for transient failures.
const MaxRefreshAttempts = 3

// MaxBackoff is the hard upper bound of a retry backoff.
const MaxBackoff = 16 * time.Second

// baseBackoff is the first retry delay; later attempts double until MaxBackoff.
const baseBackoff = time.Second

// AccountConnection is one external account connection and its refresh generation.
type AccountConnection struct {
	ID             string
	UserID         string
	Provider       string
	ExternalTenant string
	State          ConnectionState
	Generation     int
	Attempts       int
	NextAction     string
	Backoff        time.Duration
}

// RefreshResult reports whether one refresh result was accepted.
type RefreshResult struct {
	ConnectionID string
	Generation   int
	Outcome      RefreshOutcome
	Accepted     bool
	State        ConnectionState
	NextAction   string
}

// IntegrationConnectedAccount owns external account connections and refresh generations.
type IntegrationConnectedAccount struct {
	mu          sync.RWMutex
	connections map[string]*AccountConnection
}

// NewIntegrationConnectedAccount creates an empty connected account registry.
func NewIntegrationConnectedAccount() *IntegrationConnectedAccount {
	return &IntegrationConnectedAccount{connections: make(map[string]*AccountConnection)}
}

// backoffFor computes a monotonically non-decreasing backoff capped at MaxBackoff.
func backoffFor(attempts int) time.Duration {
	backoff := baseBackoff << (attempts - 1)
	if backoff <= 0 || backoff > MaxBackoff {
		return MaxBackoff
	}
	return backoff
}

// Register registers one external account connection.
func (i *IntegrationConnectedAccount) Register(id, userID, provider, externalTenant string) (AccountConnection, error) {
	if id == "" || userID == "" || provider == "" || externalTenant == "" {
		return AccountConnection{}, ErrInvalidConnection
	}

	i.mu.Lock()
	defer i.mu.Unlock()

	if _, ok := i.connections[id]; ok {
		return AccountConnection{}, ErrConnectionExists
	}

	connection := &AccountConnection{
		ID:             id,
		UserID:         userID,
		Provider:       provider,
		ExternalTenant: externalTenant,
		State:          StateConnected,
		Generation:     1,
		Attempts:       0,
		NextAction:     ActionNone,
		Backoff:        0,
	}
	i.connections[id] = connection
	return *connection, nil
}

// BeginRefresh starts a refresh attempt for the current generation.
func (i *IntegrationConnectedAccount) BeginRefresh(id string, generation int) (AccountConnection, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	connection, ok := i.connections[id]
	if !ok {
		return AccountConnection{}, ErrConnectionNotFound
	}
	if connection.State == StateRevoked {
		return AccountConnection{}, ErrConnectionRevoked
	}
	if generation != connection.Generation {
		return AccountConnection{}, ErrStaleGeneration
	}
	if connection.State != StateConnected && connection.State != StateRetryLimited {
		return AccountConnection{}, ErrRefreshNotAllowed
	}

	connection.State = StateRefreshing
	connection.NextAction = ActionNone
	return *connection, nil
}

// CompleteRefresh feeds one refresh result back into the connection.
func (i *IntegrationConnectedAccount) CompleteRefresh(id string, generation int, outcome RefreshOutcome, detail string) (RefreshResult, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	connection, ok := i.connections[id]
	if !ok {
		return RefreshResult{}, ErrConnectionNotFound
	}
	if connection.State == StateRevoked {
		return RefreshResult{}, ErrConnectionRevoked
	}

	// Late results from an old generation are discarded: they never touch the
	// current generation's state, failure count or backoff.
	if generation != connection.Generation {
		return RefreshResult{
			ConnectionID: id,
			Generation:   generation,
			Outcome:      outcome,
			Accepted:     false,
			State:        connection.State,
			NextAction:   connection.NextAction,
		}, nil
	}

	switch outcome {
	case RefreshSuccess, RefreshTransient, RefreshPermanent:
	default:
		return RefreshResult{}, ErrUnknownOutcome
	}

	switch outcome {
	case RefreshSuccess:
		connection.State = StateConnected
		connection.Attempts = 0
		connection.Backoff = 0
		connection.NextAction = ActionNone
	case RefreshPermanent:
		connection.State = StatePendingReauth
		connection.Backoff = 0
		connection.NextAction = ActionReauthorize
	case RefreshTransient:
		connection.Attempts++
		if connection.Attempts >= MaxRefreshAttempts {
			connection.State = StatePendingReauth
			connection.Backoff = 0
			connection.NextAction = ActionReauthorize
		} else {
			connection.State = StateRetryLimited
			connection.Backoff = backoffFor(connection.Attempts)
			connection.NextAction = ActionRetry
		}
	}

	return RefreshResult{
		ConnectionID: id,
		Generation:   connection.Generation,
		Outcome:      outcome,
		Accepted:     true,
		State:        connection.State,
		NextAction:   connection.NextAction,
	}, nil
}

// ClassifyFailure maps an external error detail to a refresh outcome.
func (i *IntegrationConnectedAccount) ClassifyFailure(detail string) RefreshOutcome {
	switch detail {
	case "invalid_grant", "invalid_client", "unauthorized_client", "access_denied":
		return RefreshPermanent
	case "rate_limited", "timeout", "server_error":
		return RefreshTransient
	default:
		return RefreshTransient
	}
}

// BackoffPlan returns the pending backoff for a connection.
func (i *IntegrationConnectedAccount) BackoffPlan(id string) (time.Duration, error) {
	i.mu.RLock()
	defer i.mu.RUnlock()

	connection, ok := i.connections[id]
	if !ok {
		return 0, ErrConnectionNotFound
	}
	return connection.Backoff, nil
}

// Reauthorize completes reauthorization and increments the generation.
func (i *IntegrationConnectedAccount) Reauthorize(id string) (AccountConnection, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	connection, ok := i.connections[id]
	if !ok {
		return AccountConnection{}, ErrConnectionNotFound
	}
	if connection.State == StateRevoked {
		return AccountConnection{}, ErrConnectionRevoked
	}
	if connection.State != StatePendingReauth {
		return AccountConnection{}, ErrReauthNotAllowed
	}

	connection.Generation++
	connection.State = StateConnected
	connection.Attempts = 0
	connection.Backoff = 0
	connection.NextAction = ActionNone
	return *connection, nil
}

// Revoke actively revokes a connection. Repeated revocation is idempotent.
func (i *IntegrationConnectedAccount) Revoke(id string) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	connection, ok := i.connections[id]
	if !ok {
		return ErrConnectionNotFound
	}

	connection.State = StateRevoked
	connection.Backoff = 0
	connection.NextAction = ActionNone
	return nil
}

// Connection returns one connection by id.
func (i *IntegrationConnectedAccount) Connection(id string) (AccountConnection, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()

	connection, ok := i.connections[id]
	if !ok {
		return AccountConnection{}, false
	}
	return *connection, true
}

// CheckGeneration verifies that a generation is the current one.
func (i *IntegrationConnectedAccount) CheckGeneration(id string, generation int) error {
	i.mu.RLock()
	defer i.mu.RUnlock()

	connection, ok := i.connections[id]
	if !ok {
		return ErrConnectionNotFound
	}
	if generation != connection.Generation {
		return ErrStaleGeneration
	}
	return nil
}

// Connections returns all connections of one user ordered by external tenant then id.
func (i *IntegrationConnectedAccount) Connections(userID string) []AccountConnection {
	i.mu.RLock()
	defer i.mu.RUnlock()

	result := make([]AccountConnection, 0)
	for _, connection := range i.connections {
		if connection.UserID == userID {
			result = append(result, *connection)
		}
	}
	sort.Slice(result, func(left, right int) bool {
		if result[left].ExternalTenant != result[right].ExternalTenant {
			return result[left].ExternalTenant < result[right].ExternalTenant
		}
		return result[left].ID < result[right].ID
	})
	return result
}

// NextActionOf returns the connection state and its paired next action.
func (i *IntegrationConnectedAccount) NextActionOf(id string) (ConnectionState, string, error) {
	i.mu.RLock()
	defer i.mu.RUnlock()

	connection, ok := i.connections[id]
	if !ok {
		return "", "", ErrConnectionNotFound
	}
	return connection.State, connection.NextAction, nil
}
