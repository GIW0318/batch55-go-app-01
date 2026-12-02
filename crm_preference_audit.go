package task

import (
	"errors"
	"sync"
	"time"
)

// Exported sentinel errors reported by CrmPreferenceAudit.
var (
	ErrInvalidArgument = errors.New("crm preference audit: invalid argument")
	ErrCustomerMissing = errors.New("crm preference audit: customer consent missing")
	ErrConsentRevoked  = errors.New("crm preference audit: consent revoked")
	ErrIntervalOverlap = errors.New("crm preference audit: preference interval overlap")
	ErrEntryRejected   = errors.New("crm preference audit: entry rejected")
	ErrEntryMissing    = errors.New("crm preference audit: entry missing")
	ErrEntryWithdrawn  = errors.New("crm preference audit: entry withdrawn")
	ErrEntryLimit      = errors.New("crm preference audit: entry limit reached")
	ErrKeyLimit        = errors.New("crm preference audit: preference key limit reached")
)

var errNotImplemented = errors.New("crm preference audit: not implemented")

// Preference change entry states.
const (
	EntryStatusRegistered = "registered"
	EntryStatusValidating = "validating"
	EntryStatusActive     = "active"
	EntryStatusRejected   = "rejected"
	EntryStatusWithdrawn  = "withdrawn"
)

// Consent scope states.
const (
	ConsentStatusActive   = "active"
	ConsentStatusNarrowed = "narrowed"
	ConsentStatusRevoked  = "revoked"
)

// AuditOptions carries the per-customer limits and the time source used for
// backfill and archive decisions. A nil Now means the wall clock.
type AuditOptions struct {
	MaxKeysPerCustomer int
	MaxEntriesPerKey   int
	Now                func() time.Time
}

// PreferenceChange is the requested change handed to Propose.
type PreferenceChange struct {
	CustomerID    string
	Key           string
	Value         string
	EffectiveFrom time.Time
	EffectiveTo   time.Time
	Backfill      bool
	Reason        string
}

// PreferenceChangeEntry is one immutable change entry.
type PreferenceChangeEntry struct {
	ID            string
	CustomerID    string
	Key           string
	Value         string
	EffectiveFrom time.Time
	EffectiveTo   time.Time
	Backfill      bool
	Status        string
	RejectReason  string
	CreatedAt     time.Time
}

// ConsentScope is the customer's agreed preference key scope.
type ConsentScope struct {
	CustomerID string
	Keys       []string
	Status     string
	UpdatedAt  time.Time
}

// CrmPreferenceAudit owns customer preference change entries and consent scopes.
type CrmPreferenceAudit struct {
	mu       sync.Mutex
	opts     AuditOptions
	consents map[string]*ConsentScope
	entries  map[string]*PreferenceChangeEntry
	archived map[string][]PreferenceChangeEntry
	order    []string
	seq      int
}

// NewCrmPreferenceAudit builds an empty audit store.
func NewCrmPreferenceAudit(opts AuditOptions) *CrmPreferenceAudit {
	if opts.MaxKeysPerCustomer <= 0 {
		opts.MaxKeysPerCustomer = 16
	}
	if opts.MaxEntriesPerKey <= 0 {
		opts.MaxEntriesPerKey = 32
	}
	return &CrmPreferenceAudit{
		opts:     opts,
		consents: make(map[string]*ConsentScope),
		entries:  make(map[string]*PreferenceChangeEntry),
		archived: make(map[string][]PreferenceChangeEntry),
	}
}

// DeclareConsent registers the preference keys the customer has agreed to.
func (a *CrmPreferenceAudit) DeclareConsent(scope ConsentScope) error {
	return errNotImplemented
}

// NarrowConsent replaces the agreed key list with keepKeys.
func (a *CrmPreferenceAudit) NarrowConsent(customerID string, keepKeys []string) error {
	return errNotImplemented
}

// RevokeConsent revokes the customer's consent entirely.
func (a *CrmPreferenceAudit) RevokeConsent(customerID string) error {
	return errNotImplemented
}

// Propose registers a change entry without committing it.
func (a *CrmPreferenceAudit) Propose(change PreferenceChange) (PreferenceChangeEntry, error) {
	return PreferenceChangeEntry{}, errNotImplemented
}

// ValidateConsent checks a proposed entry against the consent scope.
func (a *CrmPreferenceAudit) ValidateConsent(entryID string) (bool, error) {
	return false, errNotImplemented
}

// CommitEntry makes a validated entry effective after the interval check.
func (a *CrmPreferenceAudit) CommitEntry(entryID string) (PreferenceChangeEntry, error) {
	return PreferenceChangeEntry{}, errNotImplemented
}

// ResolveAt rebuilds the value in effect for a customer and key at one instant.
func (a *CrmPreferenceAudit) ResolveAt(customerID, key string, at time.Time) (string, bool, error) {
	return "", false, errNotImplemented
}

// History returns the retained entries for a customer and key in time order.
func (a *CrmPreferenceAudit) History(customerID, key string) ([]PreferenceChangeEntry, error) {
	return nil, errNotImplemented
}

// RevokeFuture withdraws entries whose effective time is after from.
func (a *CrmPreferenceAudit) RevokeFuture(customerID, key string, from time.Time) (int, error) {
	return 0, errNotImplemented
}

// Rejections returns rejected entries recorded for a customer.
func (a *CrmPreferenceAudit) Rejections(customerID string) ([]PreferenceChangeEntry, error) {
	return nil, errNotImplemented
}

// ArchivedCount reports how many entries were moved to the archive.
func (a *CrmPreferenceAudit) ArchivedCount(customerID string) int {
	return 0
}

// Consent returns the current consent scope for a customer.
func (a *CrmPreferenceAudit) Consent(customerID string) (ConsentScope, bool, error) {
	return ConsentScope{}, false, errNotImplemented
}
