package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	ErrTermNotFound    = errors.New("glossary linker: term not found")
	ErrAliasConflict   = errors.New("glossary linker: alias already bound")
	ErrInvalidTerm     = errors.New("glossary linker: invalid term")
	ErrTermNotActive   = errors.New("glossary linker: term is not active")
	ErrVersionMismatch = errors.New("glossary linker: version mismatch")
	ErrInvalidInput    = errors.New("glossary linker: invalid input")
)

// TermStatus is the lifecycle state of one glossary term version.
type TermStatus string

const (
	TermDraft      TermStatus = "draft"
	TermActive     TermStatus = "active"
	TermSuperseded TermStatus = "superseded"
	TermDisabled   TermStatus = "disabled"
)

// LinkStatus is the rendering state of one link record.
type LinkStatus string

const (
	LinkCandidate  LinkStatus = "candidate"
	LinkRendered   LinkStatus = "rendered"
	LinkSuppressed LinkStatus = "suppressed"
)

// TermEntry is one version of a glossary term.
type TermEntry struct {
	ID      string
	Name    string
	Version int
	Status  TermStatus
	Aliases []string
}

// LinkRecord is one link candidate or rendered link for a content revision.
type LinkRecord struct {
	ContentID   string
	Revision    int
	TermID      string
	TermVersion int
	Start       int
	End         int
	Matched     string
	Status      LinkStatus
}

// RenderResult carries one rendered content revision and its link records.
type RenderResult struct {
	ContentID string
	Revision  int
	Text      string
	Links     []LinkRecord
}

const (
	snapshotMagic   = "gsb-batch55-go-app-content-10"
	snapshotVersion = 1
)

// termState is the mutable aggregate behind one term id.
type termState struct {
	id       string
	versions []TermEntry // ascending version numbers
	aliases  []string    // term-level alias surfaces in binding order
	aliasSet map[string]struct{}
	disabled bool
}

// snapshotTerm is the persisted form of one term aggregate.
type snapshotTerm struct {
	ID       string      `json:"id"`
	Disabled bool        `json:"disabled"`
	Aliases  []string    `json:"aliases"`
	Versions []TermEntry `json:"versions"`
}

// snapshotFile is the complete on-disk book format.
type snapshotFile struct {
	Magic   string                          `json:"magic"`
	Version int                             `json:"version"`
	Order   []string                        `json:"order"`
	Terms   []snapshotTerm                  `json:"terms"`
	Aliases map[string]string               `json:"aliases"`
	Links   map[string]map[int][]LinkRecord `json:"links"`
}

// ContentGlossaryLinker owns glossary terms, aliases and rendered link records.
//
// Every read or mutation takes mu, so the link table and a render run in the
// same critical section and a snapshot never observes a half-updated book.
type ContentGlossaryLinker struct {
	mu sync.Mutex

	// termOrder keeps term ids in first-registration order and drives the
	// deterministic Terms() listing. Link tie-breaking never depends on it:
	// every candidate set is fully sorted before a winner is chosen.
	termOrder []string

	terms map[string]*termState

	// aliasOwner is the globally unique alias table: alias surface -> term id.
	// It holds explicit aliases plus the former names preserved by rename.
	aliasOwner map[string]string

	// links is keyed by content id and then revision; revisions never
	// overwrite each other.
	links map[string]map[int][]LinkRecord
}

// NewContentGlossaryLinker creates an empty glossary linker.
func NewContentGlossaryLinker() *ContentGlossaryLinker {
	return &ContentGlossaryLinker{
		terms:      make(map[string]*termState),
		aliasOwner: make(map[string]string),
		links:      make(map[string]map[int][]LinkRecord),
	}
}

func (l *ContentGlossaryLinker) ensureLocked() {
	if l.terms == nil {
		l.terms = make(map[string]*termState)
	}
	if l.aliasOwner == nil {
		l.aliasOwner = make(map[string]string)
	}
	if l.links == nil {
		l.links = make(map[string]map[int][]LinkRecord)
	}
}

func copyStringSlice(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	return append([]string(nil), values...)
}

// entryFor returns an isolated TermEntry copy carrying the term's aliases.
func entryFor(st *termState, version *TermEntry) *TermEntry {
	entry := *version
	entry.Aliases = copyStringSlice(st.aliases)
	return &entry
}

// activeVersionLocked returns the currently effective version, or nil when the
// term has no active version (draft-only or disabled).
func activeVersionLocked(st *termState) *TermEntry {
	for i := range st.versions {
		if st.versions[i].Status == TermActive {
			return &st.versions[i]
		}
	}
	return nil
}

// currentEntryLocked returns the effective version when one exists, otherwise
// the newest version so callers can observe draft/disabled state truthfully.
func currentEntryLocked(st *termState) *TermEntry {
	if active := activeVersionLocked(st); active != nil {
		return entryFor(st, active)
	}
	head := &st.versions[len(st.versions)-1]
	return entryFor(st, head)
}

// RegisterTerm registers a new draft term version.
func (l *ContentGlossaryLinker) RegisterTerm(id, name string) (*TermEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLocked()

	if id == "" || name == "" {
		return nil, ErrInvalidTerm
	}
	if _, exists := l.terms[id]; exists {
		return nil, ErrInvalidTerm
	}

	entry := TermEntry{ID: id, Name: name, Version: 1, Status: TermDraft}
	st := &termState{
		id:       id,
		versions: []TermEntry{entry},
		aliasSet: make(map[string]struct{}),
	}
	l.terms[id] = st
	l.termOrder = append(l.termOrder, id)
	return entryFor(st, &st.versions[0]), nil
}

// PublishTerm activates the current draft version of a term.
func (l *ContentGlossaryLinker) PublishTerm(id string, version int) (*TermEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLocked()

	st, ok := l.terms[id]
	if !ok {
		return nil, ErrTermNotFound
	}
	head := &st.versions[len(st.versions)-1]
	if head.Status != TermDraft || head.Version != version {
		return nil, ErrVersionMismatch
	}
	for i := range st.versions {
		if st.versions[i].Status == TermActive {
			st.versions[i].Status = TermSuperseded
		}
	}
	head.Status = TermActive
	st.disabled = false
	return entryFor(st, head), nil
}

// RenameTerm creates a new active version under newName and preserves the
// previous name as an alias that resolves to the current effective version.
func (l *ContentGlossaryLinker) RenameTerm(id, newName string) (*TermEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLocked()

	st, ok := l.terms[id]
	if !ok {
		return nil, ErrTermNotFound
	}
	if newName == "" {
		return nil, ErrInvalidTerm
	}

	previous := st.versions[len(st.versions)-1]
	oldName := previous.Name
	if owner, exists := l.aliasOwner[oldName]; exists && owner != id {
		return nil, ErrAliasConflict
	}

	for i := range st.versions {
		if st.versions[i].Status == TermActive {
			st.versions[i].Status = TermSuperseded
		}
	}

	newEntry := TermEntry{
		ID:      id,
		Name:    newName,
		Version: previous.Version + 1,
		Status:  TermActive,
	}
	st.versions = append(st.versions, newEntry)
	st.disabled = false

	l.addAliasLocked(st, oldName)
	return entryFor(st, &st.versions[len(st.versions)-1]), nil
}

// AddAlias binds a globally unique alias to one term.
func (l *ContentGlossaryLinker) AddAlias(termID, alias string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLocked()

	if alias == "" {
		return ErrInvalidInput
	}
	st, ok := l.terms[termID]
	if !ok {
		return ErrTermNotFound
	}
	if owner, exists := l.aliasOwner[alias]; exists {
		if owner == termID {
			return nil
		}
		return ErrAliasConflict
	}
	l.addAliasLocked(st, alias)
	return nil
}

// addAliasLocked appends an alias to a term and registers it in the global
// owner table. Uniqueness must be checked by the caller beforehand.
func (l *ContentGlossaryLinker) addAliasLocked(st *termState, alias string) {
	if alias == "" {
		return
	}
	if _, exists := st.aliasSet[alias]; !exists {
		st.aliasSet[alias] = struct{}{}
		st.aliases = append(st.aliases, alias)
	}
	if _, exists := l.aliasOwner[alias]; !exists {
		l.aliasOwner[alias] = st.id
	}
}

// DisableTerm disables the current effective version of a term. New content
// no longer links it; records of existing revisions are suppressed on their
// next render while remaining queryable.
func (l *ContentGlossaryLinker) DisableTerm(termID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLocked()

	st, ok := l.terms[termID]
	if !ok {
		return ErrTermNotFound
	}
	active := activeVersionLocked(st)
	if active == nil {
		return ErrTermNotActive
	}
	active.Status = TermDisabled
	st.disabled = true
	return nil
}

// ResolveAlias resolves an alias or a current term name to the term's current
// version entry.
func (l *ContentGlossaryLinker) ResolveAlias(alias string) (*TermEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLocked()

	if alias == "" {
		return nil, ErrTermNotFound
	}
	if owner, ok := l.aliasOwner[alias]; ok {
		if st, exists := l.terms[owner]; exists {
			return currentEntryLocked(st), nil
		}
	}
	for _, id := range l.termOrder {
		st := l.terms[id]
		head := &st.versions[len(st.versions)-1]
		if head.Name == alias {
			return entryFor(st, head), nil
		}
	}
	return nil, ErrTermNotFound
}

// matchCandidate is one literal surface occurrence before overlap resolution.
type matchCandidate struct {
	start   int
	end     int
	termID  string
	version int
	matched string
}

// Render builds link records for one content revision.
func (l *ContentGlossaryLinker) Render(contentID string, revision int, text string) (*RenderResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLocked()

	fresh := l.collectRenderedLinksLocked(contentID, revision, text)
	previous := l.links[contentID][revision]

	merged := make([]LinkRecord, 0, len(fresh)+len(previous))
	merged = append(merged, fresh...)

	// A term that has since been disabled keeps its established record for an
	// already stored revision, but the record is suppressed to plain text.
	// Brand-new revisions have no previous record and therefore get nothing.
	for _, old := range previous {
		st, ok := l.terms[old.TermID]
		if !ok || !st.disabled {
			continue
		}
		suppressed := old
		suppressed.Status = LinkSuppressed
		merged = append(merged, suppressed)
	}

	sortLinkRecords(merged)

	stored := append([]LinkRecord(nil), merged...)
	if l.links[contentID] == nil {
		l.links[contentID] = make(map[int][]LinkRecord)
	}
	l.links[contentID][revision] = stored

	return &RenderResult{
		ContentID: contentID,
		Revision:  revision,
		Text:      text,
		Links:     merged,
	}, nil
}

// collectRenderedLinksLocked recomputes the active link set for one revision
// strictly from the supplied text. Every offset is a byte offset.
func (l *ContentGlossaryLinker) collectRenderedLinksLocked(contentID string, revision int, text string) []LinkRecord {
	candidates := make([]matchCandidate, 0)

	for _, termID := range l.termOrder {
		st := l.terms[termID]
		if st.disabled {
			continue
		}
		active := activeVersionLocked(st)
		if active == nil {
			// Draft-only terms never participate in linking.
			continue
		}

		surfaces := make(map[string]struct{})
		surfaces[active.Name] = struct{}{}
		for _, alias := range st.aliases {
			if alias != "" {
				surfaces[alias] = struct{}{}
			}
		}

		// strings.Index reports byte offsets, so Start/End are byte offsets.
		for surface := range surfaces {
			for offset := 0; offset <= len(text); {
				relative := strings.Index(text[offset:], surface)
				if relative < 0 {
					break
				}
				start := offset + relative
				end := start + len(surface)
				candidates = append(candidates, matchCandidate{
					start:   start,
					end:     end,
					termID:  termID,
					version: active.Version,
					matched: surface,
				})
				offset = end
			}
		}
	}

	if len(candidates) == 0 {
		return []LinkRecord{}
	}

	// Total deterministic ordering: earlier start first; at the same start the
	// longest surface wins; equal length breaks by surface bytes and then by
	// term id. The final choice is therefore independent of map iteration and
	// of registration order.
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.start != b.start {
			return a.start < b.start
		}
		if lengthA, lengthB := a.end-a.start, b.end-b.start; lengthA != lengthB {
			return lengthA > lengthB
		}
		if a.matched != b.matched {
			return a.matched < b.matched
		}
		return a.termID < b.termID
	})

	// The first sorted candidate at each start is the longest (or stable
	// tie-break) winner for that position.
	bestAtStart := make(map[int]matchCandidate)
	for _, candidate := range candidates {
		if _, seen := bestAtStart[candidate.start]; !seen {
			bestAtStart[candidate.start] = candidate
		}
	}

	starts := make([]int, 0, len(bestAtStart))
	for start := range bestAtStart {
		starts = append(starts, start)
	}
	sort.Ints(starts)

	// Each term keeps at most one link: its earliest winning occurrence.
	linkedTerms := make(map[string]struct{})
	links := make([]LinkRecord, 0, len(starts))
	for _, start := range starts {
		candidate := bestAtStart[start]
		if _, linked := linkedTerms[candidate.termID]; linked {
			continue
		}
		linkedTerms[candidate.termID] = struct{}{}
		links = append(links, LinkRecord{
			ContentID:   contentID,
			Revision:    revision,
			TermID:      candidate.termID,
			TermVersion: candidate.version,
			Start:       candidate.start,
			End:         candidate.end,
			Matched:     candidate.matched,
			Status:      LinkRendered,
		})
	}

	sortLinkRecords(links)
	return links
}

// sortLinkRecords returns records ordered by body start offset ascending.
func sortLinkRecords(records []LinkRecord) {
	sort.SliceStable(records, func(i, j int) bool {
		a, b := records[i], records[j]
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		if a.End != b.End {
			return a.End < b.End
		}
		if a.TermID != b.TermID {
			return a.TermID < b.TermID
		}
		if a.TermVersion != b.TermVersion {
			return a.TermVersion < b.TermVersion
		}
		return a.Matched < b.Matched
	})
}

// Links returns the stored link records for one content revision.
func (l *ContentGlossaryLinker) Links(contentID string, revision int) []LinkRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLocked()

	records := l.links[contentID][revision]
	if len(records) == 0 {
		return []LinkRecord{}
	}
	return append([]LinkRecord(nil), records...)
}

// Terms lists every registered term version in registration/version order.
func (l *ContentGlossaryLinker) Terms() []TermEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLocked()

	terms := make([]TermEntry, 0)
	for _, id := range l.termOrder {
		st := l.terms[id]
		for i := range st.versions {
			terms = append(terms, *entryFor(st, &st.versions[i]))
		}
	}
	return terms
}

// Snapshot exports the complete glossary, alias table and per-revision book.
func (l *ContentGlossaryLinker) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLocked()

	snap := snapshotFile{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Order:   copyStringSlice(l.termOrder),
		Terms:   make([]snapshotTerm, 0, len(l.termOrder)),
		Aliases: make(map[string]string, len(l.aliasOwner)),
		Links:   make(map[string]map[int][]LinkRecord, len(l.links)),
	}

	for _, id := range l.termOrder {
		st := l.terms[id]
		snap.Terms = append(snap.Terms, snapshotTerm{
			ID:       st.id,
			Disabled: st.disabled,
			Aliases:  copyStringSlice(st.aliases),
			Versions: append([]TermEntry(nil), st.versions...),
		})
	}
	for alias, owner := range l.aliasOwner {
		snap.Aliases[alias] = owner
	}
	for contentID, revisions := range l.links {
		copiedRevisions := make(map[int][]LinkRecord, len(revisions))
		for revision, records := range revisions {
			copiedRevisions[revision] = append([]LinkRecord(nil), records...)
		}
		snap.Links[contentID] = copiedRevisions
	}

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, ErrInvalidInput
	}
	return data, nil
}

// Restore replaces the glossary and link book from a snapshot. Any corrupt or
// inconsistent payload yields ErrInvalidInput and leaves the live state
// untouched: the new book is fully built and validated before the swap.
func (l *ContentGlossaryLinker) Restore(data []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLocked()

	var snap snapshotFile
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrInvalidInput
	}
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion {
		return ErrInvalidInput
	}

	newTerms := make(map[string]*termState, len(snap.Terms))
	for _, term := range snap.Terms {
		if term.ID == "" {
			return ErrInvalidInput
		}
		if _, duplicate := newTerms[term.ID]; duplicate {
			return ErrInvalidInput
		}
		if len(term.Versions) == 0 {
			return ErrInvalidInput
		}

		versions := make([]TermEntry, len(term.Versions))
		seenVersions := make(map[int]struct{}, len(term.Versions))
		for i, version := range term.Versions {
			if version.ID != term.ID || version.Version <= 0 {
				return ErrInvalidInput
			}
			if _, duplicate := seenVersions[version.Version]; duplicate {
				return ErrInvalidInput
			}
			seenVersions[version.Version] = struct{}{}
			switch version.Status {
			case TermDraft, TermActive, TermSuperseded, TermDisabled:
			default:
				return ErrInvalidInput
			}
			versions[i] = version
		}

		aliases := make([]string, 0, len(term.Aliases))
		aliasSet := make(map[string]struct{}, len(term.Aliases))
		for _, alias := range term.Aliases {
			if alias == "" {
				return ErrInvalidInput
			}
			if _, duplicate := aliasSet[alias]; duplicate {
				return ErrInvalidInput
			}
			aliasSet[alias] = struct{}{}
			aliases = append(aliases, alias)
		}

		newTerms[term.ID] = &termState{
			id:       term.ID,
			versions: versions,
			aliases:  aliases,
			aliasSet: aliasSet,
			disabled: term.Disabled,
		}
	}

	newOrder := make([]string, 0, len(snap.Order))
	seenOrder := make(map[string]struct{}, len(snap.Order))
	for _, id := range snap.Order {
		if _, exists := newTerms[id]; !exists {
			return ErrInvalidInput
		}
		if _, duplicate := seenOrder[id]; duplicate {
			return ErrInvalidInput
		}
		seenOrder[id] = struct{}{}
		newOrder = append(newOrder, id)
	}
	if len(newOrder) != len(newTerms) {
		return ErrInvalidInput
	}

	newAliasOwner := make(map[string]string, len(snap.Aliases))
	for alias, owner := range snap.Aliases {
		if alias == "" {
			return ErrInvalidInput
		}
		if _, duplicate := newAliasOwner[alias]; duplicate {
			return ErrInvalidInput
		}
		st, ok := newTerms[owner]
		if !ok {
			return ErrInvalidInput
		}
		newAliasOwner[alias] = owner
		if _, listed := st.aliasSet[alias]; !listed {
			st.aliasSet[alias] = struct{}{}
			st.aliases = append(st.aliases, alias)
		}
	}
	for _, st := range newTerms {
		for _, alias := range st.aliases {
			owner, ok := newAliasOwner[alias]
			if !ok || owner != st.id {
				return ErrInvalidInput
			}
		}
	}

	newLinks := make(map[string]map[int][]LinkRecord, len(snap.Links))
	for contentID, revisions := range snap.Links {
		copiedRevisions := make(map[int][]LinkRecord, len(revisions))
		for revision, records := range revisions {
			restoredRecords := make([]LinkRecord, len(records))
			for i, record := range records {
				if record.ContentID != contentID || record.Revision != revision {
					return ErrInvalidInput
				}
				if _, ok := newTerms[record.TermID]; !ok {
					return ErrInvalidInput
				}
				if record.Start < 0 || record.End < record.Start {
					return ErrInvalidInput
				}
				switch record.Status {
				case LinkCandidate, LinkRendered, LinkSuppressed:
				default:
					return ErrInvalidInput
				}
				restoredRecords[i] = record
			}
			copiedRevisions[revision] = restoredRecords
		}
		newLinks[contentID] = copiedRevisions
	}

	// Atomic swap: every validation above succeeded.
	l.termOrder = newOrder
	l.terms = newTerms
	l.aliasOwner = newAliasOwner
	l.links = newLinks
	return nil
}
