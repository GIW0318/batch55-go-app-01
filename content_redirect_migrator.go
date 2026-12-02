package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidVersion       = errors.New("invalid rule version")
	ErrVersionExists        = errors.New("rule version already exists")
	ErrVersionNotFound      = errors.New("rule version not found")
	ErrVersionNotDraft      = errors.New("rule version is not a draft")
	ErrVersionNotActive     = errors.New("rule version is not active")
	ErrVersionAlreadyActive = errors.New("rule version already active")
	ErrNoActiveVersion      = errors.New("no active rule version")
	ErrInvalidPath          = errors.New("invalid path")
	ErrInvalidMapping       = errors.New("invalid path mapping")
	ErrInvalidWildcard      = errors.New("invalid wildcard mapping")
	ErrMappingExists        = errors.New("path mapping already exists")
	ErrMappingNotFound      = errors.New("path mapping not found")
	ErrBadSnapshot          = errors.New("malformed redirect snapshot")
)

// Rule version states.
const (
	VersionStateDraft      = "draft"
	VersionStateActive     = "active"
	VersionStateSuperseded = "superseded"
	VersionStateDisabled   = "disabled"
)

// Resolution results.
const (
	ResolutionDirect    = "direct"
	ResolutionFlattened = "flattened"
	ResolutionCycle     = "cycle"
	ResolutionTooLong   = "too_long"
	ResolutionTombstone = "tombstone"
	ResolutionNotFound  = "not_found"
)

// MaxRedirectHops is the hard hop ceiling for one resolution chain.
const MaxRedirectHops = 8

// RedirectRule is one source-to-target mapping inside a version.
type RedirectRule struct {
	Version  int
	Source   string
	Target   string
	Wildcard bool
	Disabled bool
}

// RuleVersion is one published collection of redirect rules.
type RuleVersion struct {
	Version int
	State   string
	Rules   int
}

// Resolution is the answer of one path resolution.
type Resolution struct {
	Source    string
	Target    string
	Hops      int
	Result    string
	Tombstone bool
}

// RedirectSnapshot is the recoverable state of the migrator.
type RedirectSnapshot struct {
	Versions      []RuleVersion
	Rules         []RedirectRule
	ActiveVersion int
}

// ContentRedirectMigrator owns redirect rule versions and path resolution.
type ContentRedirectMigrator struct {
}

// NewContentRedirectMigrator builds an empty redirect rule store.
func NewContentRedirectMigrator() *ContentRedirectMigrator {
	return &ContentRedirectMigrator{}
}

// CreateVersion creates one draft rule version.
func (m *ContentRedirectMigrator) CreateVersion(version int) (RuleVersion, error) {
	return RuleVersion{}, errNotImplemented
}

// AddMapping adds one path mapping to a draft version.
func (m *ContentRedirectMigrator) AddMapping(version int, source, target string, wildcard bool) error {
	return errNotImplemented
}

// Mapping returns one mapping from a version.
func (m *ContentRedirectMigrator) Mapping(version int, source string) (RedirectRule, error) {
	return RedirectRule{}, errNotImplemented
}

// Activate atomically replaces the active mapping set with one version.
func (m *ContentRedirectMigrator) Activate(version int) error {
	return errNotImplemented
}

// ActiveVersion returns the active version number, or zero when none.
func (m *ContentRedirectMigrator) ActiveVersion() int {
	return 0
}

// VersionState returns a copy of one version.
func (m *ContentRedirectMigrator) VersionState(version int) (RuleVersion, bool) {
	return RuleVersion{}, false
}

// Versions lists all versions in ascending order.
func (m *ContentRedirectMigrator) Versions() []RuleVersion {
	return nil
}

// Resolve follows the active mappings and returns the flattened final target.
func (m *ContentRedirectMigrator) Resolve(path string) (Resolution, error) {
	return Resolution{}, errNotImplemented
}

// Disable turns one active mapping into a tombstone.
func (m *ContentRedirectMigrator) Disable(version int, source string) error {
	return errNotImplemented
}

// Tombstones lists disabled sources of one version in sorted order.
func (m *ContentRedirectMigrator) Tombstones(version int) []string {
	return nil
}

// ExportSnapshot returns a deep copy of all versions and mappings.
func (m *ContentRedirectMigrator) ExportSnapshot() (RedirectSnapshot, error) {
	return RedirectSnapshot{}, errNotImplemented
}

// RestoreSnapshot replaces the store with an exported snapshot.
func (m *ContentRedirectMigrator) RestoreSnapshot(snapshot RedirectSnapshot) error {
	return errNotImplemented
}
