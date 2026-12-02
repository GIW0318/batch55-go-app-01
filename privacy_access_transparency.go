// Package task contains the personal data access transparency contract.
package task

import (
	"errors"
	"time"
)

// MaskedValue replaces every third-party identifier field in a disclosure view.
const MaskedValue = "[masked]"

// SubjectRef is one data subject referenced by an access entry.
type SubjectRef struct {
	SubjectID string
	Fields    map[string]string
}

// AccessEntry records one access to personal data.
type AccessEntry struct {
	ID            string
	AccessID      string
	Subjects      []SubjectRef
	ActorID       string
	Purpose       string
	At            time.Time
	Location      string
	Investigation bool
}

// DisclosedSubject is the per-subject projection inside a disclosure item.
type DisclosedSubject struct {
	SubjectID string
	Self      bool
	Fields    map[string]string
}

// DisclosureItem is one visible access inside a disclosure view.
type DisclosureItem struct {
	EntryID     string
	AccessCount int
	Subjects    []DisclosedSubject
	ActorID     string
	Purpose     string
	At          time.Time
	Location    string
}

// DisclosureView is the disclosure object delivered to one data subject.
type DisclosureView struct {
	ID          string
	SubjectID   string
	Items       []DisclosureItem
	GeneratedAt time.Time
	Delivered   bool
	DeliveredAt time.Time
}

// FreezeState describes an investigation freeze at a given moment.
type FreezeState string

const (
	FreezeNone    FreezeState = "none"
	FreezeActive  FreezeState = "active"
	FreezeExpired FreezeState = "expired"
	FreezeLifted  FreezeState = "lifted"
)

// SubjectStat is the per-subject access count.
type SubjectStat struct {
	SubjectID   string
	Accesses    int
	Disclosures int
}

// InvestigationFreeze hides the listed entries until its absolute expiry.
type InvestigationFreeze struct {
	CaseID   string
	EntryIDs []string
	Until    time.Time
	LiftedAt time.Time
}

// Snapshot is the restorable view of entries, views and freezes.
type Snapshot struct {
	Entries map[string]AccessEntry
	Views   map[string]DisclosureView
	Freezes []InvestigationFreeze
}

// Errors returned by the access transparency module.
var (
	ErrNotImplemented = errors.New("privacy access transparency: not implemented")
	ErrUnknownEntry   = errors.New("privacy access transparency: unknown access entry")
	ErrUnknownView    = errors.New("privacy access transparency: unknown disclosure view")
	ErrUnknownFreeze  = errors.New("privacy access transparency: unknown investigation freeze")
	ErrInvalidEntry   = errors.New("privacy access transparency: access entry has no data subject")
)

// PrivacyAccessTransparency owns access entries, disclosure views and freezes.
type PrivacyAccessTransparency struct{}

// NewPrivacyAccessTransparency creates an empty access transparency service.
func NewPrivacyAccessTransparency() *PrivacyAccessTransparency {
	return &PrivacyAccessTransparency{}
}

// RecordAccess stores one access entry identified by its access key.
func (p *PrivacyAccessTransparency) RecordAccess(entry AccessEntry) (string, error) {
	return "", ErrNotImplemented
}

// EntryCount reports how many distinct access entries are stored.
func (p *PrivacyAccessTransparency) EntryCount() int {
	return 0
}

// Entry returns one stored access entry.
func (p *PrivacyAccessTransparency) Entry(id string) (AccessEntry, error) {
	return AccessEntry{}, ErrNotImplemented
}

// QueryBySubject returns the entries that have the subject as their object.
func (p *PrivacyAccessTransparency) QueryBySubject(subjectID string) ([]AccessEntry, error) {
	return nil, ErrNotImplemented
}

// BuildDisclosureView filters and masks entries for one data subject.
func (p *PrivacyAccessTransparency) BuildDisclosureView(subjectID string, now time.Time) (*DisclosureView, error) {
	return nil, ErrNotImplemented
}

// View returns one generated disclosure view.
func (p *PrivacyAccessTransparency) View(viewID string) (*DisclosureView, error) {
	return nil, ErrNotImplemented
}

// Deliver marks a disclosure view as delivered at the given time.
func (p *PrivacyAccessTransparency) Deliver(viewID string, now time.Time) error {
	return ErrNotImplemented
}

// ApplyInvestigationFreeze hides the listed entries until the absolute deadline.
func (p *PrivacyAccessTransparency) ApplyInvestigationFreeze(entryIDs []string, until time.Time, caseID string) error {
	return ErrNotImplemented
}

// LiftFreeze ends one investigation freeze before its deadline.
func (p *PrivacyAccessTransparency) LiftFreeze(caseID string, now time.Time) error {
	return ErrNotImplemented
}

// FreezeStatus reports the freeze state of one entry at the given time.
func (p *PrivacyAccessTransparency) FreezeStatus(entryID string, now time.Time) (FreezeState, error) {
	return "", ErrNotImplemented
}

// RevokeQueries stops future disclosure views for a subject without deleting entries.
func (p *PrivacyAccessTransparency) RevokeQueries(subjectID string) error {
	return ErrNotImplemented
}

// AccessStats returns the per-subject access counts.
func (p *PrivacyAccessTransparency) AccessStats() []SubjectStat {
	return nil
}

// Snapshot captures entries, views and freezes.
func (p *PrivacyAccessTransparency) Snapshot() Snapshot {
	return Snapshot{}
}

// Restore replaces the current state with a previously captured snapshot.
func (p *PrivacyAccessTransparency) Restore(snapshot Snapshot) error {
	return ErrNotImplemented
}
