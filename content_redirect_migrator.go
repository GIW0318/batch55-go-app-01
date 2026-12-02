package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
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

// ruleEntry is the internal storage form of one redirect mapping.
type ruleEntry struct {
	target   string
	wildcard bool
	disabled bool
}

// ContentRedirectMigrator owns redirect rule versions and path resolution.
type ContentRedirectMigrator struct {
	mu       sync.RWMutex
	versions map[int]*versionStore
	ordered  []int
	active   int
}

type versionStore struct {
	version int
	state   string
	rules   map[string]ruleEntry
}

// NewContentRedirectMigrator builds an empty redirect rule store.
func NewContentRedirectMigrator() *ContentRedirectMigrator {
	return &ContentRedirectMigrator{
		versions: make(map[int]*versionStore),
	}
}

// CreateVersion creates one draft rule version.
func (m *ContentRedirectMigrator) CreateVersion(version int) (RuleVersion, error) {
	if version <= 0 {
		return RuleVersion{}, ErrInvalidVersion
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.versions[version]; exists {
		return RuleVersion{}, ErrVersionExists
	}
	store := &versionStore{
		version: version,
		state:   VersionStateDraft,
		rules:   make(map[string]ruleEntry),
	}
	m.versions[version] = store
	m.ordered = append(m.ordered, version)
	sort.Ints(m.ordered)
	return store.snapshot(), nil
}

// AddMapping adds one path mapping to a draft version.
func (m *ContentRedirectMigrator) AddMapping(version int, source, target string, wildcard bool) error {
	if strings.TrimSpace(source) == "" || strings.TrimSpace(target) == "" {
		return ErrInvalidMapping
	}
	if wildcard {
		if !strings.HasSuffix(source, "*") || !strings.HasSuffix(target, "*") {
			return ErrInvalidWildcard
		}
	} else if strings.HasSuffix(source, "*") || strings.HasSuffix(target, "*") {
		return ErrInvalidWildcard
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	store, ok := m.versions[version]
	if !ok {
		return ErrVersionNotFound
	}
	if store.state != VersionStateDraft {
		return ErrVersionNotDraft
	}
	if _, exists := store.rules[source]; exists {
		return ErrMappingExists
	}
	store.rules[source] = ruleEntry{target: target, wildcard: wildcard}
	return nil
}

// Mapping returns one mapping from a version.
func (m *ContentRedirectMigrator) Mapping(version int, source string) (RedirectRule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	store, ok := m.versions[version]
	if !ok {
		return RedirectRule{}, ErrVersionNotFound
	}
	entry, ok := store.rules[source]
	if !ok {
		return RedirectRule{}, ErrMappingNotFound
	}
	return RedirectRule{
		Version:  version,
		Source:   source,
		Target:   entry.target,
		Wildcard: entry.wildcard,
		Disabled: entry.disabled,
	}, nil
}

// Activate atomically replaces the active mapping set with one version.
func (m *ContentRedirectMigrator) Activate(version int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	store, ok := m.versions[version]
	if !ok {
		return ErrVersionNotFound
	}
	if store.state == VersionStateActive {
		return ErrVersionAlreadyActive
	}
	if store.state != VersionStateDraft {
		return ErrVersionNotDraft
	}
	for _, other := range m.versions {
		if other.state == VersionStateActive {
			other.state = VersionStateSuperseded
		}
	}
	store.state = VersionStateActive
	m.active = version
	return nil
}

// ActiveVersion returns the active version number, or zero when none.
func (m *ContentRedirectMigrator) ActiveVersion() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.active
}

// VersionState returns a copy of one version.
func (m *ContentRedirectMigrator) VersionState(version int) (RuleVersion, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	store, ok := m.versions[version]
	if !ok {
		return RuleVersion{}, false
	}
	return store.snapshot(), true
}

// Versions lists all versions in ascending order.
func (m *ContentRedirectMigrator) Versions() []RuleVersion {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]RuleVersion, 0, len(m.ordered))
	for _, number := range m.ordered {
		out = append(out, m.versions[number].snapshot())
	}
	return out
}

// lookup finds the rule for a path in one version. Exact mappings always
// win over wildcard mappings; among wildcards the longest prefix matches.
func (store *versionStore) lookup(path string) (string, ruleEntry, bool) {
	if entry, ok := store.rules[path]; ok {
		return path, entry, true
	}
	bestSource := ""
	bestEntry := ruleEntry{}
	found := false
	for source, entry := range store.rules {
		if !entry.wildcard {
			continue
		}
		prefix := source[:len(source)-1]
		if strings.HasPrefix(path, prefix) && (!found || len(prefix) > len(bestSource)) {
			bestSource = prefix
			bestEntry = entry
			found = true
		}
	}
	if !found {
		return "", ruleEntry{}, false
	}
	matchedSource := bestSource + "*"
	remainder := path[len(bestSource):]
	target := bestEntry.target[:len(bestEntry.target)-1] + remainder
	bestEntry.target = target
	return matchedSource, bestEntry, true
}

// Resolve follows the active mappings and returns the flattened final target.
//
// Cross-version policy: one resolution is served entirely by the currently
// active version. Every hop is looked up in that same rule table, so draft
// and superseded versions can never leak into an answer and no chain can
// silently straddle two versions.
//
// Self-reference policy: a rule whose target equals its source re-visits the
// starting path on its first hop and is therefore reported as a cycle, never
// followed forever and never skipped.
func (m *ContentRedirectMigrator) Resolve(path string) (Resolution, error) {
	if strings.TrimSpace(path) == "" {
		return Resolution{}, ErrInvalidPath
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.active == 0 {
		return Resolution{}, ErrNoActiveVersion
	}
	store := m.versions[m.active]

	visited := map[string]bool{path: true}
	current := path
	hops := 0
	for {
		_, entry, ok := store.lookup(current)
		if !ok {
			if hops == 0 {
				return Resolution{Source: path, Target: "", Hops: 0, Result: ResolutionNotFound}, nil
			}
			result := ResolutionFlattened
			if hops == 1 {
				result = ResolutionDirect
			}
			return Resolution{Source: path, Target: current, Hops: hops, Result: result}, nil
		}
		hops++
		if entry.disabled {
			return Resolution{Source: path, Target: "", Hops: hops, Result: ResolutionTombstone, Tombstone: true}, nil
		}
		if visited[entry.target] {
			return Resolution{Source: path, Target: "", Hops: hops, Result: ResolutionCycle}, nil
		}
		if hops >= MaxRedirectHops {
			if _, _, hasSuccessor := store.lookup(entry.target); hasSuccessor {
				return Resolution{Source: path, Target: "", Hops: hops, Result: ResolutionTooLong}, nil
			}
			return Resolution{Source: path, Target: entry.target, Hops: hops, Result: ResolutionFlattened}, nil
		}
		visited[entry.target] = true
		current = entry.target
	}
}

// Disable turns one active mapping into a tombstone.
func (m *ContentRedirectMigrator) Disable(version int, source string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	store, ok := m.versions[version]
	if !ok {
		return ErrVersionNotFound
	}
	if store.state != VersionStateActive {
		return ErrVersionNotActive
	}
	entry, ok := store.rules[source]
	if !ok {
		return ErrMappingNotFound
	}
	entry.disabled = true
	store.rules[source] = entry
	return nil
}

// Tombstones lists disabled sources of one version in sorted order.
func (m *ContentRedirectMigrator) Tombstones(version int) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	store, ok := m.versions[version]
	if !ok {
		return nil
	}
	out := make([]string, 0)
	for source, entry := range store.rules {
		if entry.disabled {
			out = append(out, source)
		}
	}
	sort.Strings(out)
	return out
}

// ExportSnapshot returns a deep copy of all versions and mappings.
func (m *ContentRedirectMigrator) ExportSnapshot() (RedirectSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	snapshot := RedirectSnapshot{
		Versions:      make([]RuleVersion, 0, len(m.ordered)),
		Rules:         make([]RedirectRule, 0),
		ActiveVersion: m.active,
	}
	for _, number := range m.ordered {
		store := m.versions[number]
		snapshot.Versions = append(snapshot.Versions, store.snapshot())
		sources := make([]string, 0, len(store.rules))
		for source := range store.rules {
			sources = append(sources, source)
		}
		sort.Strings(sources)
		for _, source := range sources {
			entry := store.rules[source]
			snapshot.Rules = append(snapshot.Rules, RedirectRule{
				Version:  number,
				Source:   source,
				Target:   entry.target,
				Wildcard: entry.wildcard,
				Disabled: entry.disabled,
			})
		}
	}
	return snapshot, nil
}

// RestoreSnapshot replaces the store with an exported snapshot.
func (m *ContentRedirectMigrator) RestoreSnapshot(snapshot RedirectSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	newVersions, newOrdered, err := buildSnapshotState(snapshot)
	if err != nil {
		return err
	}
	m.versions = newVersions
	m.ordered = newOrdered
	m.active = snapshot.ActiveVersion
	return nil
}

// buildSnapshotState validates the whole payload first and only returns a
// built store when every check passes, so a rejected restore cannot mutate
// the live rule table.
func buildSnapshotState(snapshot RedirectSnapshot) (map[int]*versionStore, []int, error) {
	if len(snapshot.Versions) == 0 {
		return nil, nil, ErrBadSnapshot
	}
	newVersions := make(map[int]*versionStore, len(snapshot.Versions))
	newOrdered := make([]int, 0, len(snapshot.Versions))
	activeCount := 0
	for _, ruleVersion := range snapshot.Versions {
		if ruleVersion.Version <= 0 {
			return nil, nil, ErrBadSnapshot
		}
		if _, exists := newVersions[ruleVersion.Version]; exists {
			return nil, nil, ErrBadSnapshot
		}
		switch ruleVersion.State {
		case VersionStateDraft, VersionStateActive, VersionStateSuperseded, VersionStateDisabled:
		default:
			return nil, nil, ErrBadSnapshot
		}
		newVersions[ruleVersion.Version] = &versionStore{
			version: ruleVersion.Version,
			state:   ruleVersion.State,
			rules:   make(map[string]ruleEntry),
		}
		newOrdered = append(newOrdered, ruleVersion.Version)
		if ruleVersion.State == VersionStateActive {
			activeCount++
		}
	}
	if _, ok := newVersions[snapshot.ActiveVersion]; !ok {
		return nil, nil, ErrBadSnapshot
	}
	if newVersions[snapshot.ActiveVersion].state != VersionStateActive {
		return nil, nil, ErrBadSnapshot
	}
	if activeCount != 1 {
		return nil, nil, ErrBadSnapshot
	}
	for _, rule := range snapshot.Rules {
		store, ok := newVersions[rule.Version]
		if !ok {
			return nil, nil, ErrBadSnapshot
		}
		if strings.TrimSpace(rule.Source) == "" || strings.TrimSpace(rule.Target) == "" {
			return nil, nil, ErrBadSnapshot
		}
		if rule.Wildcard && (!strings.HasSuffix(rule.Source, "*") || !strings.HasSuffix(rule.Target, "*")) {
			return nil, nil, ErrBadSnapshot
		}
		if _, exists := store.rules[rule.Source]; exists {
			return nil, nil, ErrBadSnapshot
		}
		store.rules[rule.Source] = ruleEntry{
			target:   rule.Target,
			wildcard: rule.Wildcard,
			disabled: rule.Disabled,
		}
	}
	for _, ruleVersion := range snapshot.Versions {
		if newVersions[ruleVersion.Version].snapshot().Rules != ruleVersion.Rules {
			return nil, nil, ErrBadSnapshot
		}
	}
	sort.Ints(newOrdered)
	return newVersions, newOrdered, nil
}

func (store *versionStore) snapshot() RuleVersion {
	return RuleVersion{
		Version: store.version,
		State:   store.state,
		Rules:   len(store.rules),
	}
}
