package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Hard boundaries from the growth-trial specification.
const (
	baseTrialDays     = 14  // base trial length in inclusive account-timezone natural days
	maxExtensionCount = 2   // at most two extension requests
	maxExtensionDays  = 14  // one extension may add at most 14 days
	maxExtensionTotal = 14  // extensions may add at most 14 days in total
	cooldownDays      = 180 // post-expiry cooldown length in days

	snapshotKind    = "gsb/batch55-go-app-growth-05:GrowthTrialConversion:account"
	snapshotVersion = 1
)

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
// cooldown for all accounts. All mutating operations on one book are
// serialized by a single mutex so a query never observes a half-written
// extension chain or a trial terminal state without its conversion record.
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

// snapshotEnvelope is the self-contained serialized form of one account.
type snapshotEnvelope struct {
	Kind    string          `json:"kind"`
	Version int             `json:"version"`
	Account snapshotAccount `json:"account"`
}

type snapshotAccount struct {
	ID            string      `json:"id"`
	Timezone      string      `json:"timezone"`
	RegisteredAt  time.Time   `json:"registered_at"`
	QualifiedAt   time.Time   `json:"qualified_at"`
	Status        TrialStatus `json:"status"`
	StartAt       time.Time   `json:"start_at"`
	ExpiresAt     time.Time   `json:"expires_at"`
	CooldownUntil time.Time   `json:"cooldown_until"`
	Extensions    []Extension `json:"extensions"`
	Conversion    *Conversion `json:"conversion"`
}

// NewGrowthTrialConversion builds an empty trial book.
func NewGrowthTrialConversion() *GrowthTrialConversion {
	return &GrowthTrialConversion{accounts: make(map[string]*trialAccount)}
}

func (g *GrowthTrialConversion) ensureStoreLocked() {
	if g.accounts == nil {
		g.accounts = make(map[string]*trialAccount)
	}
}

func (g *GrowthTrialConversion) accountLocked(accountID string) (*trialAccount, error) {
	account, ok := g.accounts[accountID]
	if !ok {
		return nil, ErrAccountNotFound
	}
	return account, nil
}

// localCalendarDay returns midnight of t's calendar date in loc. The returned
// time carries loc, so date arithmetic stays in the account timezone.
func localCalendarDay(t time.Time, loc *time.Location) time.Time {
	local := t.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}

func endOfLocalDay(day time.Time, loc *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 59, 0, loc)
}

// baseExpiry computes the base 14-day expiry: the 23:59:59 of the account
// timezone calendar day that is the start calendar day plus 13 days (the
// start day itself counts as the first of the 14 natural days).
func baseExpiry(qualifiedAt time.Time, loc *time.Location) time.Time {
	firstDay := localCalendarDay(qualifiedAt, loc)
	lastDay := firstDay.AddDate(0, 0, baseTrialDays-1)
	return endOfLocalDay(lastDay, loc)
}

// shiftExpiry moves the expiry calendar date forward by days while keeping
// the 23:59:59 end-of-day instant in the account timezone. The start anchor
// is never touched.
func shiftExpiry(expiresAt time.Time, days int, loc *time.Location) time.Time {
	expiryDay := localCalendarDay(expiresAt, loc)
	return endOfLocalDay(expiryDay.AddDate(0, 0, days), loc)
}

// remainingNaturalDays converts the remaining trial window into whole account
// timezone natural days. The calendar day of `at` counts as one day and the
// expiry calendar day counts as the last one, so the answer is the inclusive
// count of calendar dates from at's date through the expiry date. The result
// is clamped to zero: an elapsed window never yields a negative paid credit.
func remainingNaturalDays(at time.Time, expiresAt time.Time, loc *time.Location) int {
	atDay := localCalendarDay(at, loc)
	expiryDay := localCalendarDay(expiresAt, loc)
	// Resolve both dates at noon UTC so the difference is an exact multiple
	// of 24 hours even across a DST transition in the account timezone.
	atNoon := time.Date(atDay.Year(), atDay.Month(), atDay.Day(), 12, 0, 0, 0, time.UTC)
	expiryNoon := time.Date(expiryDay.Year(), expiryDay.Month(), expiryDay.Day(), 12, 0, 0, 0, time.UTC)
	days := int(expiryNoon.Sub(atNoon).Hours()/24) + 1
	if days < 0 {
		return 0
	}
	return days
}

func cloneExtensions(in []Extension) []Extension {
	out := make([]Extension, len(in))
	copy(out, in)
	return out
}

// view returns an isolated exported snapshot of the account trial state.
func (a *trialAccount) view() *Trial {
	view := &Trial{
		AccountID:     a.id,
		Status:        a.status,
		StartAt:       a.startAt,
		ExpiresAt:     a.expiresAt,
		QualifiedAt:   a.qualifiedAt,
		Extensions:    cloneExtensions(a.extensions),
		CooldownUntil: a.cooldownUntil,
	}
	if a.conversion != nil {
		conversionCopy := *a.conversion
		view.Conversion = &conversionCopy
	}
	return view
}

func (a *trialAccount) snapshotDTO() snapshotAccount {
	dto := snapshotAccount{
		ID:            a.id,
		Timezone:      a.timezone,
		RegisteredAt:  a.registeredAt,
		QualifiedAt:   a.qualifiedAt,
		Status:        a.status,
		StartAt:       a.startAt,
		ExpiresAt:     a.expiresAt,
		CooldownUntil: a.cooldownUntil,
		Extensions:    cloneExtensions(a.extensions),
	}
	if a.conversion != nil {
		conversionCopy := *a.conversion
		dto.Conversion = &conversionCopy
	}
	return dto
}

func validStatus(status TrialStatus) bool {
	switch status {
	case TrialNotStarted, TrialActive, TrialExtended, TrialConverted, TrialCooldown:
		return true
	default:
		return false
	}
}

// RegisterAccount records a new account and its billing timezone. The trial
// does not start until a qualified use is recorded and StartTrial is called.
func (g *GrowthTrialConversion) RegisterAccount(accountID, timezone string, registeredAt time.Time) error {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return fmt.Errorf("%w: timezone %q: %v", ErrInvalidTimezone, timezone, err)
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	if _, exists := g.accounts[accountID]; exists {
		return ErrAccountExists
	}
	g.accounts[accountID] = &trialAccount{
		id:           accountID,
		timezone:     timezone,
		location:     location,
		registeredAt: registeredAt,
		status:       TrialNotStarted,
	}
	return nil
}

// RecordQualifiedUse records a qualifying product use. The first recorded use
// is the immutable trial anchor; later uses never move the start.
func (g *GrowthTrialConversion) RecordQualifiedUse(accountID string, at time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	account, err := g.accountLocked(accountID)
	if err != nil {
		return err
	}
	if account.qualifiedAt.IsZero() {
		account.qualifiedAt = at
	}
	return nil
}

// StartTrial starts the 14-day trial anchored at the first qualified use. The
// `at` argument is the application/request time and never overrides the
// qualified-use anchor. Accounts inside the 180-day cooldown are rejected.
func (g *GrowthTrialConversion) StartTrial(accountID string, at time.Time) (*Trial, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	account, err := g.accountLocked(accountID)
	if err != nil {
		return nil, err
	}

	if account.status == TrialCooldown && at.Before(account.cooldownUntil) {
		return nil, ErrCooldownActive
	}
	if account.status != TrialNotStarted {
		return nil, ErrTrialAlreadyStarted
	}
	if account.qualifiedAt.IsZero() {
		return nil, ErrNoQualifiedUse
	}

	account.startAt = account.qualifiedAt
	account.expiresAt = baseExpiry(account.qualifiedAt, account.location)
	account.status = TrialActive
	return account.view(), nil
}

// Extend appends one approved extension to the expiry chain. The start anchor
// is unchanged. Requests violating the per-request length, count or total
// cap are rejected as a whole and leave the existing chain untouched.
func (g *GrowthTrialConversion) Extend(accountID string, days int, at time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	account, err := g.accountLocked(accountID)
	if err != nil {
		return err
	}
	if account.status != TrialActive && account.status != TrialExtended {
		return ErrTrialNotActive
	}
	if days <= 0 {
		return ErrInvalidDays
	}
	if days > maxExtensionDays {
		return ErrExtensionTooLong
	}
	if len(account.extensions) >= maxExtensionCount {
		return ErrExtensionLimit
	}
	totalDays := 0
	for _, extension := range account.extensions {
		totalDays += extension.Days
	}
	if totalDays+days > maxExtensionTotal {
		return ErrExtensionLimit
	}

	// Commit the expiry shift and the chain entry as one critical section so
	// concurrent readers never observe a half-applied extension.
	account.expiresAt = shiftExpiry(account.expiresAt, days, account.location)
	account.extensions = append(account.extensions, Extension{Days: days, At: at})
	account.status = TrialExtended
	return nil
}

// QuoteRemaining returns the whole account-timezone natural days left in the
// trial window at `at`.
func (g *GrowthTrialConversion) QuoteRemaining(accountID string, at time.Time) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	account, err := g.accountLocked(accountID)
	if err != nil {
		return 0, err
	}
	if account.startAt.IsZero() {
		return 0, ErrTrialNotActive
	}
	return remainingNaturalDays(at, account.expiresAt, account.location), nil
}

// Convert ends the trial immediately and records the remaining natural days as
// credited days on the paid plan. The trial terminal state and the conversion
// record are committed together; any validation failure returns before any
// mutation, so a trial can never end without its paid-period record.
func (g *GrowthTrialConversion) Convert(accountID, plan string, at time.Time) (*Conversion, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	account, err := g.accountLocked(accountID)
	if err != nil {
		return nil, err
	}

	switch account.status {
	case TrialActive, TrialExtended:
		// Compute the credit first; the commit below is the single ledger write.
		creditedDays := remainingNaturalDays(at, account.expiresAt, account.location)
		conversion := &Conversion{
			Plan:         plan,
			CreditedDays: creditedDays,
			At:           at,
			Status:       string(TrialConverted),
		}
		account.conversion = conversion
		account.status = TrialConverted
		return conversionCopy(conversion), nil
	case TrialConverted, TrialCooldown:
		// The expiry/conversion race has already produced the other terminal.
		return nil, ErrInvalidTrialState
	default:
		return nil, ErrTrialNotActive
	}
}

func conversionCopy(conversion *Conversion) *Conversion {
	if conversion == nil {
		return nil
	}
	copied := *conversion
	return &copied
}

// Expire moves an elapsed trial into the 180-day cooldown. It is rejected
// before the expiry instant and loses the terminal race against Convert. A
// repeated Expire on an already-cooling account is a no-op: the cooldown is
// advanced exactly once and never extended by a duplicate call.
func (g *GrowthTrialConversion) Expire(accountID string, at time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	account, err := g.accountLocked(accountID)
	if err != nil {
		return err
	}

	switch account.status {
	case TrialCooldown:
		return nil
	case TrialConverted:
		return ErrInvalidTrialState
	case TrialActive, TrialExtended:
		if at.Before(account.expiresAt) {
			return ErrTrialNotExpired
		}
		account.status = TrialCooldown
		account.cooldownUntil = account.expiresAt.AddDate(0, 0, cooldownDays)
		return nil
	default:
		return ErrTrialNotActive
	}
}

// Status returns the stored trial lifecycle state.
func (g *GrowthTrialConversion) Status(accountID string) (TrialStatus, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	account, err := g.accountLocked(accountID)
	if err != nil {
		return "", err
	}
	return account.status, nil
}

// ReadOnly reports whether the account data is retained but read-only during
// the post-trial cooldown.
func (g *GrowthTrialConversion) ReadOnly(accountID string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	account, err := g.accountLocked(accountID)
	if err != nil {
		return false, err
	}
	return account.status == TrialCooldown, nil
}

// Trial returns an isolated exported view of one account's trial.
func (g *GrowthTrialConversion) Trial(accountID string) (*Trial, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	account, err := g.accountLocked(accountID)
	if err != nil {
		return nil, err
	}
	return account.view(), nil
}

// Extensions returns a copy of the approved extension chain.
func (g *GrowthTrialConversion) Extensions(accountID string) ([]Extension, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	account, err := g.accountLocked(accountID)
	if err != nil {
		return nil, err
	}
	return cloneExtensions(account.extensions), nil
}

// CooldownUntil returns the absolute instant when the 180-day cooldown ends.
func (g *GrowthTrialConversion) CooldownUntil(accountID string) (time.Time, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	account, err := g.accountLocked(accountID)
	if err != nil {
		return time.Time{}, err
	}
	return account.cooldownUntil, nil
}

// SnapshotTrial serializes one account's complete trial state: anchor,
// start, expiry, extension chain and conversion record.
func (g *GrowthTrialConversion) SnapshotTrial(accountID string) ([]byte, error) {
	g.mu.Lock()
	g.ensureStoreLocked()
	account, ok := g.accounts[accountID]
	if !ok {
		g.mu.Unlock()
		return nil, ErrAccountNotFound
	}
	envelope := snapshotEnvelope{
		Kind:    snapshotKind,
		Version: snapshotVersion,
		Account: account.snapshotDTO(),
	}
	g.mu.Unlock()

	data, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("%w: marshal: %v", ErrSnapshotCorrupted, err)
	}
	return data, nil
}

// RestoreTrial loads an account snapshot produced by SnapshotTrial. The
// payload is fully decoded and validated before the book is touched, so a
// corrupted snapshot never destroys the current state.
func (g *GrowthTrialConversion) RestoreTrial(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("%w: invalid JSON: %v", ErrSnapshotCorrupted, err)
	}
	dto := envelope.Account
	if envelope.Kind != snapshotKind || envelope.Version != snapshotVersion || dto.ID == "" {
		return fmt.Errorf("%w: unsupported envelope", ErrSnapshotCorrupted)
	}
	if !validStatus(dto.Status) {
		return fmt.Errorf("%w: unknown status %q", ErrSnapshotCorrupted, dto.Status)
	}
	location, err := time.LoadLocation(dto.Timezone)
	if err != nil {
		return fmt.Errorf("%w: timezone %q: %v", ErrSnapshotCorrupted, dto.Timezone, err)
	}

	restored := &trialAccount{
		id:            dto.ID,
		timezone:      dto.Timezone,
		location:      location,
		registeredAt:  dto.RegisteredAt,
		qualifiedAt:   dto.QualifiedAt,
		status:        dto.Status,
		startAt:       dto.StartAt,
		expiresAt:     dto.ExpiresAt,
		cooldownUntil: dto.CooldownUntil,
		extensions:    cloneExtensions(dto.Extensions),
		conversion:    conversionCopy(dto.Conversion),
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureStoreLocked()
	g.accounts[restored.id] = restored
	return nil
}
