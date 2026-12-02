// Package task contains the personal data access transparency contract.
package task

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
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
type PrivacyAccessTransparency struct {
	mu        sync.Mutex
	entries   map[string]AccessEntry
	byAccess  map[string]string
	views     map[string]*DisclosureView
	freezes   map[string]*InvestigationFreeze
	revoked   map[string]struct{}
	nextEntry int
	nextView  int
}

// NewPrivacyAccessTransparency creates an empty access transparency service.
func NewPrivacyAccessTransparency() *PrivacyAccessTransparency {
	return &PrivacyAccessTransparency{
		entries:  make(map[string]AccessEntry),
		byAccess: make(map[string]string),
		views:    make(map[string]*DisclosureView),
		freezes:  make(map[string]*InvestigationFreeze),
		revoked:  make(map[string]struct{}),
	}
}

func (p *PrivacyAccessTransparency) ensureLocked() {
	if p.entries == nil {
		p.entries = make(map[string]AccessEntry)
	}
	if p.byAccess == nil {
		p.byAccess = make(map[string]string)
	}
	if p.views == nil {
		p.views = make(map[string]*DisclosureView)
	}
	if p.freezes == nil {
		p.freezes = make(map[string]*InvestigationFreeze)
	}
	if p.revoked == nil {
		p.revoked = make(map[string]struct{})
	}
}

func cloneStringMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneSubjectRefs(in []SubjectRef) []SubjectRef {
	if in == nil {
		return nil
	}
	out := make([]SubjectRef, len(in))
	for i, ref := range in {
		out[i] = SubjectRef{SubjectID: ref.SubjectID, Fields: cloneStringMap(ref.Fields)}
	}
	return out
}

func cloneEntry(entry AccessEntry) AccessEntry {
	return AccessEntry{
		ID:            entry.ID,
		AccessID:      entry.AccessID,
		Subjects:      cloneSubjectRefs(entry.Subjects),
		ActorID:       entry.ActorID,
		Purpose:       entry.Purpose,
		At:            entry.At,
		Location:      entry.Location,
		Investigation: entry.Investigation,
	}
}

func cloneDisclosedSubjects(in []DisclosedSubject) []DisclosedSubject {
	if in == nil {
		return nil
	}
	out := make([]DisclosedSubject, len(in))
	for i, subject := range in {
		out[i] = DisclosedSubject{
			SubjectID: subject.SubjectID,
			Self:      subject.Self,
			Fields:    cloneStringMap(subject.Fields),
		}
	}
	return out
}

func cloneView(view DisclosureView) DisclosureView {
	out := view
	out.Items = make([]DisclosureItem, len(view.Items))
	for i, item := range view.Items {
		cloned := item
		cloned.Subjects = cloneDisclosedSubjects(item.Subjects)
		out.Items[i] = cloned
	}
	return out
}

func cloneFreeze(freeze InvestigationFreeze) InvestigationFreeze {
	return InvestigationFreeze{
		CaseID:   freeze.CaseID,
		EntryIDs: dedupStrings(append([]string(nil), freeze.EntryIDs...)),
		Until:    freeze.Until,
		LiftedAt: freeze.LiftedAt,
	}
}

func dedupStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, value := range in {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func mergeStrings(base []string, extra []string) []string {
	out := dedupStrings(base)
	seen := make(map[string]struct{}, len(out))
	for _, value := range out {
		seen[value] = struct{}{}
	}
	for _, value := range extra {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func idSequence(id string, prefix string) (int, bool) {
	if !strings.HasPrefix(id, prefix) {
		return 0, false
	}
	number, err := strconv.Atoi(strings.TrimPrefix(id, prefix))
	if err != nil || number < 0 {
		return 0, false
	}
	return number, true
}

func (p *PrivacyAccessTransparency) newEntryIDLocked() string {
	p.nextEntry++
	return fmt.Sprintf("entry-%d", p.nextEntry)
}

func (p *PrivacyAccessTransparency) newViewIDLocked() string {
	p.nextView++
	return fmt.Sprintf("view-%d", p.nextView)
}

func entryHasSubject(entry AccessEntry, subjectID string) bool {
	for _, ref := range entry.Subjects {
		if ref.SubjectID == subjectID {
			return true
		}
	}
	return false
}

// entriesBySubjectLocked returns every stored entry naming subjectID as one of
// its objects, ordered chronologically and then by entry id.
func (p *PrivacyAccessTransparency) entriesBySubjectLocked(subjectID string) []AccessEntry {
	out := make([]AccessEntry, 0)
	for _, entry := range p.entries {
		if entryHasSubject(entry, subjectID) {
			out = append(out, cloneEntry(entry))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].At.Equal(out[j].At) {
			return out[i].ID < out[j].ID
		}
		return out[i].At.Before(out[j].At)
	})
	return out
}

func freezeStateAt(freeze *InvestigationFreeze, now time.Time) FreezeState {
	if !freeze.LiftedAt.IsZero() {
		return FreezeLifted
	}
	if now.Before(freeze.Until) {
		return FreezeActive
	}
	return FreezeExpired
}

func (p *PrivacyAccessTransparency) freezesForEntryLocked(entryID string) []*InvestigationFreeze {
	covers := make([]*InvestigationFreeze, 0)
	for _, freeze := range p.freezes {
		for _, id := range freeze.EntryIDs {
			if id == entryID {
				covers = append(covers, freeze)
				break
			}
		}
	}
	return covers
}

func (p *PrivacyAccessTransparency) entryFreezeActiveLocked(entryID string, now time.Time) bool {
	for _, freeze := range p.freezesForEntryLocked(entryID) {
		if freezeStateAt(freeze, now) == FreezeActive {
			return true
		}
	}
	return false
}

func maskIdentifierFields(fields map[string]string) map[string]string {
	masked := make(map[string]string, len(fields))
	for key := range fields {
		masked[key] = MaskedValue
	}
	return masked
}

func projectSubject(ref SubjectRef, subjectID string) DisclosedSubject {
	if ref.SubjectID == subjectID {
		return DisclosedSubject{
			SubjectID: ref.SubjectID,
			Self:      true,
			Fields:    cloneStringMap(ref.Fields),
		}
	}
	return DisclosedSubject{
		SubjectID: MaskedValue,
		Self:      false,
		Fields:    maskIdentifierFields(ref.Fields),
	}
}

func buildDisclosureItem(entry AccessEntry, subjectID string) DisclosureItem {
	item := DisclosureItem{
		EntryID:     entry.ID,
		AccessCount: 1,
		Subjects:    make([]DisclosedSubject, 0, len(entry.Subjects)),
		ActorID:     entry.ActorID,
		Purpose:     entry.Purpose,
		At:          entry.At,
		Location:    entry.Location,
	}
	for _, ref := range entry.Subjects {
		item.Subjects = append(item.Subjects, projectSubject(ref, subjectID))
	}
	return item
}

// RecordAccess stores one access entry identified by its access key.
func (p *PrivacyAccessTransparency) RecordAccess(entry AccessEntry) (string, error) {
	if len(entry.Subjects) == 0 {
		return "", ErrInvalidEntry
	}
	stored := cloneEntry(entry)

	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	if stored.AccessID != "" {
		if existingID, ok := p.byAccess[stored.AccessID]; ok {
			return existingID, nil
		}
	}

	id := strings.TrimSpace(stored.ID)
	if id == "" {
		id = p.newEntryIDLocked()
	} else if _, taken := p.entries[id]; taken {
		id = p.newEntryIDLocked()
	}
	stored.ID = id
	p.entries[id] = stored
	if stored.AccessID != "" {
		p.byAccess[stored.AccessID] = id
	}
	return id, nil
}

// EntryCount reports how many distinct access entries are stored.
func (p *PrivacyAccessTransparency) EntryCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()
	return len(p.entries)
}

// Entry returns one stored access entry.
func (p *PrivacyAccessTransparency) Entry(id string) (AccessEntry, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()
	entry, ok := p.entries[id]
	if !ok {
		return AccessEntry{}, ErrUnknownEntry
	}
	return cloneEntry(entry), nil
}

// QueryBySubject returns the entries that have the subject as their object.
func (p *PrivacyAccessTransparency) QueryBySubject(subjectID string) ([]AccessEntry, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()
	return p.entriesBySubjectLocked(subjectID), nil
}

// BuildDisclosureView filters and masks entries for one data subject.
func (p *PrivacyAccessTransparency) BuildDisclosureView(subjectID string, now time.Time) (*DisclosureView, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	items := make([]DisclosureItem, 0)
	if _, revoked := p.revoked[subjectID]; !revoked {
		for _, entry := range p.entriesBySubjectLocked(subjectID) {
			if p.entryFreezeActiveLocked(entry.ID, now) {
				continue
			}
			items = append(items, buildDisclosureItem(entry, subjectID))
		}
	}

	view := &DisclosureView{
		ID:          p.newViewIDLocked(),
		SubjectID:   subjectID,
		Items:       items,
		GeneratedAt: now,
	}
	p.views[view.ID] = view
	built := cloneView(*view)
	return &built, nil
}

// View returns one generated disclosure view.
func (p *PrivacyAccessTransparency) View(viewID string) (*DisclosureView, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()
	view, ok := p.views[viewID]
	if !ok {
		return nil, ErrUnknownView
	}
	stored := cloneView(*view)
	return &stored, nil
}

// Deliver marks a disclosure view as delivered at the given time.
func (p *PrivacyAccessTransparency) Deliver(viewID string, now time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()
	view, ok := p.views[viewID]
	if !ok {
		return ErrUnknownView
	}
	if view.Delivered {
		return nil
	}
	view.Delivered = true
	view.DeliveredAt = now
	return nil
}

// ApplyInvestigationFreeze hides the listed entries until the absolute deadline.
func (p *PrivacyAccessTransparency) ApplyInvestigationFreeze(entryIDs []string, until time.Time, caseID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	for _, id := range entryIDs {
		if _, ok := p.entries[id]; !ok {
			return ErrUnknownEntry
		}
	}
	ids := dedupStrings(entryIDs)
	if freeze, ok := p.freezes[caseID]; ok {
		freeze.EntryIDs = mergeStrings(freeze.EntryIDs, ids)
		freeze.Until = until
		freeze.LiftedAt = time.Time{}
		return nil
	}
	p.freezes[caseID] = &InvestigationFreeze{
		CaseID:   caseID,
		EntryIDs: ids,
		Until:    until,
	}
	return nil
}

// LiftFreeze ends one investigation freeze before its deadline.
func (p *PrivacyAccessTransparency) LiftFreeze(caseID string, now time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()
	freeze, ok := p.freezes[caseID]
	if !ok {
		return ErrUnknownFreeze
	}
	if freeze.LiftedAt.IsZero() {
		freeze.LiftedAt = now
	}
	return nil
}

// FreezeStatus reports the freeze state of one entry at the given time.
func (p *PrivacyAccessTransparency) FreezeStatus(entryID string, now time.Time) (FreezeState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()
	if _, ok := p.entries[entryID]; !ok {
		return FreezeNone, ErrUnknownEntry
	}
	covers := p.freezesForEntryLocked(entryID)
	if len(covers) == 0 {
		return FreezeNone, nil
	}
	aggregate := FreezeNone
	for _, freeze := range covers {
		switch freezeStateAt(freeze, now) {
		case FreezeActive:
			return FreezeActive, nil
		case FreezeLifted:
			aggregate = FreezeLifted
		case FreezeExpired:
			if aggregate != FreezeLifted {
				aggregate = FreezeExpired
			}
		}
	}
	return aggregate, nil
}

// RevokeQueries stops future disclosure views for a subject without deleting entries.
func (p *PrivacyAccessTransparency) RevokeQueries(subjectID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()
	p.revoked[subjectID] = struct{}{}
	return nil
}

// AccessStats returns the per-subject access counts.
func (p *PrivacyAccessTransparency) AccessStats() []SubjectStat {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	stats := make(map[string]*SubjectStat)
	for _, entry := range p.entries {
		counted := make(map[string]struct{})
		for _, ref := range entry.Subjects {
			subjectID := ref.SubjectID
			if _, ok := counted[subjectID]; ok {
				continue
			}
			counted[subjectID] = struct{}{}
			stat := stats[subjectID]
			if stat == nil {
				stat = &SubjectStat{SubjectID: subjectID}
				stats[subjectID] = stat
			}
			stat.Accesses++
		}
	}
	for _, view := range p.views {
		stat := stats[view.SubjectID]
		if stat == nil {
			stat = &SubjectStat{SubjectID: view.SubjectID}
			stats[view.SubjectID] = stat
		}
		stat.Disclosures++
	}

	out := make([]SubjectStat, 0, len(stats))
	for _, stat := range stats {
		out = append(out, *stat)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SubjectID < out[j].SubjectID
	})
	return out
}

// Snapshot captures entries, views and freezes.
func (p *PrivacyAccessTransparency) Snapshot() Snapshot {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureLocked()

	snapshot := Snapshot{
		Entries: make(map[string]AccessEntry, len(p.entries)),
		Views:   make(map[string]DisclosureView, len(p.views)),
		Freezes: make([]InvestigationFreeze, 0, len(p.freezes)),
	}
	for id, entry := range p.entries {
		snapshot.Entries[id] = cloneEntry(entry)
	}
	for id, view := range p.views {
		snapshot.Views[id] = cloneView(*view)
	}
	caseIDs := make([]string, 0, len(p.freezes))
	for caseID := range p.freezes {
		caseIDs = append(caseIDs, caseID)
	}
	sort.Strings(caseIDs)
	for _, caseID := range caseIDs {
		snapshot.Freezes = append(snapshot.Freezes, cloneFreeze(*p.freezes[caseID]))
	}
	return snapshot
}

// Restore replaces the current state with a previously captured snapshot.
func (p *PrivacyAccessTransparency) Restore(snapshot Snapshot) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.entries = make(map[string]AccessEntry, len(snapshot.Entries))
	p.byAccess = make(map[string]string)
	p.views = make(map[string]*DisclosureView, len(snapshot.Views))
	p.freezes = make(map[string]*InvestigationFreeze, len(snapshot.Freezes))
	p.revoked = make(map[string]struct{})
	p.nextEntry = 0
	p.nextView = 0

	for id, entry := range snapshot.Entries {
		cloned := cloneEntry(entry)
		key := id
		if key == "" {
			key = cloned.ID
		}
		cloned.ID = key
		p.entries[key] = cloned
		if cloned.AccessID != "" {
			p.byAccess[cloned.AccessID] = key
		}
		if number, ok := idSequence(key, "entry-"); ok && number > p.nextEntry {
			p.nextEntry = number
		}
	}

	for id, view := range snapshot.Views {
		cloned := cloneView(view)
		key := id
		if key == "" {
			key = cloned.ID
		}
		cloned.ID = key
		p.views[key] = &cloned
		if number, ok := idSequence(key, "view-"); ok && number > p.nextView {
			p.nextView = number
		}
	}

	for _, freeze := range snapshot.Freezes {
		cloned := cloneFreeze(freeze)
		if existing, ok := p.freezes[cloned.CaseID]; ok {
			existing.EntryIDs = mergeStrings(existing.EntryIDs, cloned.EntryIDs)
			if cloned.Until.After(existing.Until) {
				existing.Until = cloned.Until
			}
			if !cloned.LiftedAt.IsZero() {
				existing.LiftedAt = cloned.LiftedAt
			}
			continue
		}
		p.freezes[cloned.CaseID] = &cloned
	}

	return nil
}
