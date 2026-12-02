package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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
}

// NewIntegrationConnectedAccount creates an empty connected account registry.
func NewIntegrationConnectedAccount() *IntegrationConnectedAccount {
	return &IntegrationConnectedAccount{}
}

// Register registers one external account connection.
func (i *IntegrationConnectedAccount) Register(id, userID, provider, externalTenant string) (AccountConnection, error) {
	return AccountConnection{}, errNotImplemented
}

// BeginRefresh starts a refresh attempt for the current generation.
func (i *IntegrationConnectedAccount) BeginRefresh(id string, generation int) (AccountConnection, error) {
	return AccountConnection{}, errNotImplemented
}

// CompleteRefresh feeds one refresh result back into the connection.
func (i *IntegrationConnectedAccount) CompleteRefresh(id string, generation int, outcome RefreshOutcome, detail string) (RefreshResult, error) {
	return RefreshResult{}, errNotImplemented
}

// ClassifyFailure maps an external error detail to a refresh outcome.
func (i *IntegrationConnectedAccount) ClassifyFailure(detail string) RefreshOutcome {
	return ""
}

// BackoffPlan returns the pending backoff for a connection.
func (i *IntegrationConnectedAccount) BackoffPlan(id string) (time.Duration, error) {
	return 0, errNotImplemented
}

// Reauthorize completes reauthorization and increments the generation.
func (i *IntegrationConnectedAccount) Reauthorize(id string) (AccountConnection, error) {
	return AccountConnection{}, errNotImplemented
}

// Revoke actively revokes a connection.
func (i *IntegrationConnectedAccount) Revoke(id string) error {
	return errNotImplemented
}

// Connection returns one connection by id.
func (i *IntegrationConnectedAccount) Connection(id string) (AccountConnection, bool) {
	return AccountConnection{}, false
}

// CheckGeneration verifies that a generation is the current one.
func (i *IntegrationConnectedAccount) CheckGeneration(id string, generation int) error {
	return errNotImplemented
}

// Connections returns all connections of one user ordered by id.
func (i *IntegrationConnectedAccount) Connections(userID string) []AccountConnection {
	return nil
}

// NextActionOf returns the connection state and its paired next action.
func (i *IntegrationConnectedAccount) NextActionOf(id string) (ConnectionState, string, error) {
	return "", "", errNotImplemented
}
