package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("trial conversion: not implemented")

var (
	ErrAccountExists       = errors.New("account already registered")
	ErrAccountNotFound     = errors.New("account not found")
	ErrNoQualifiedUse      = errors.New("trial requires a qualified use")
	ErrTrialAlreadyStarted = errors.New("trial already started")
	ErrTrialNotActive      = errors.New("trial is not active")
	ErrTrialNotExpired     = errors.New("trial has not reached its expiry")
	ErrExtensionLimit      = errors.New("extension count or total days exceeded")
	ErrExtensionTooLong    = errors.New("extension days must be between 1 and 14")
	ErrCooldownActive      = errors.New("account is in the post-trial cooldown")
	ErrInvalidTrialState   = errors.New("operation is not allowed in the current trial state")
	ErrInvalidDays         = errors.New("days must be positive")
	ErrInvalidTimezone     = errors.New("timezone cannot be loaded")
	ErrSnapshotCorrupted   = errors.New("snapshot data is corrupted")
)

// TrialStatus is the lifecycle state of one account's trial.
type TrialStatus string

const (
	TrialNotStarted TrialStatus = "not_started"
	TrialActive     TrialStatus = "active"
	TrialExtended   TrialStatus = "extended"
	TrialConverted  TrialStatus = "converted"
	TrialCooldown   TrialStatus = "cooldown"
)

// Extension records one approved extension of a trial.
type Extension struct {
	Days int
	At   time.Time
}

// Conversion records a mid-trial move to a paid plan.
type Conversion struct {
	Plan         string
	CreditedDays int
	At           time.Time
	Status       string
}

// Trial is the exported view of one account's trial history.
type Trial struct {
	AccountID     string
	Status        TrialStatus
	StartAt       time.Time
	ExpiresAt     time.Time
	QualifiedAt   time.Time
	Extensions    []Extension
	Conversion    *Conversion
	CooldownUntil time.Time
}

// GrowthTrialConversion owns trial starts, extensions, conversions, expiry and
// cooldown for all accounts.
type GrowthTrialConversion struct {
	mu       sync.Mutex
	accounts map[string]*trialAccount
}

type trialAccount struct {
	id            string
	timezone      string
	location      *time.Location
	registeredAt  time.Time
	qualifiedAt   time.Time
	status        TrialStatus
	startAt       time.Time
	expiresAt     time.Time
	extensions    []Extension
	conversion    *Conversion
	cooldownUntil time.Time
}

// NewGrowthTrialConversion builds an empty trial book.
func NewGrowthTrialConversion() *GrowthTrialConversion {
	return &GrowthTrialConversion{accounts: make(map[string]*trialAccount)}
}

// RegisterAccount records a new account and its billing timezone. The trial
// does not start until the account records a qualified use.
func (g *GrowthTrialConversion) RegisterAccount(accountID, timezone string, registeredAt time.Time) error {
	return errNotImplemented
}

// RecordQualifiedUse records the first qualifying product use for an account.
func (g *GrowthTrialConversion) RecordQualifiedUse(accountID string, at time.Time) error {
	return errNotImplemented
}

// StartTrial starts the 14-day trial from the first qualified use.
func (g *GrowthTrialConversion) StartTrial(accountID string, at time.Time) (*Trial, error) {
	return nil, errNotImplemented
}

// Extend adds days to the current expiry without moving the trial start.
func (g *GrowthTrialConversion) Extend(accountID string, days int, at time.Time) error {
	return errNotImplemented
}

// QuoteRemaining converts the remaining trial time into whole days for the
// paid-period credit.
func (g *GrowthTrialConversion) QuoteRemaining(accountID string, at time.Time) (int, error) {
	return 0, errNotImplemented
}

// Convert ends the trial immediately and records the credited days on the
// paid plan.
func (g *GrowthTrialConversion) Convert(accountID, plan string, at time.Time) (*Conversion, error) {
	return nil, errNotImplemented
}

// Expire moves an elapsed trial into the 180-day cooldown.
func (g *GrowthTrialConversion) Expire(accountID string, at time.Time) error {
	return errNotImplemented
}

// Status returns the stored trial state.
func (g *GrowthTrialConversion) Status(accountID string) (TrialStatus, error) {
	return "", errNotImplemented
}

// ReadOnly reports whether the account data is retained read-only during the
// cooldown.
func (g *GrowthTrialConversion) ReadOnly(accountID string) (bool, error) {
	return false, errNotImplemented
}

// Trial returns the exported trial view of one account.
func (g *GrowthTrialConversion) Trial(accountID string) (*Trial, error) {
	return nil, errNotImplemented
}

// Extensions returns the extension chain of one account.
func (g *GrowthTrialConversion) Extensions(accountID string) ([]Extension, error) {
	return nil, errNotImplemented
}

// CooldownUntil returns the end of the post-trial cooldown.
func (g *GrowthTrialConversion) CooldownUntil(accountID string) (time.Time, error) {
	return time.Time{}, errNotImplemented
}

// SnapshotTrial serializes one account's trial state.
func (g *GrowthTrialConversion) SnapshotTrial(accountID string) ([]byte, error) {
	return nil, errNotImplemented
}

// RestoreTrial replaces one account's trial state from snapshot data.
func (g *GrowthTrialConversion) RestoreTrial(data []byte) error {
	return errNotImplemented
}
