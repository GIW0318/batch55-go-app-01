package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotImplemented      = errors.New("not implemented")
	ErrNotFound            = errors.New("not found")
	ErrInvalidInput        = errors.New("invalid input")
	ErrAlreadyBound        = errors.New("device already bound")
	ErrAssignmentImmutable = errors.New("assignment is immutable")
	ErrAlreadyMerged       = errors.New("device already merged")
	ErrNotBound            = errors.New("device is not bound")
)

const (
	IdentityAnonymous = "anonymous"
	IdentityBound     = "bound"
	IdentityMerged    = "merged"
	IdentityConflict  = "conflict"

	AssignmentAnonymous = "anonymous"
	AssignmentAccount   = "account"
	AssignmentMerged    = "merged"
	AssignmentConflict  = "conflict"

	MergeResultMerged   = "merged"
	MergeResultConflict = "conflict"
)

// ContaminationRetention is how long a contamination exposure stays visible.
const ContaminationRetention = 30 * 24 * time.Hour

const (
	maxMergeRecords         = 10000
	maxContaminationRecords = 10000
)

// Identity is the experiment identity of one device.
type Identity struct {
	DeviceID  string
	AccountID string
	State     string
	BoundAt   time.Time
}

// Assignment is one experiment variant assigned to a device or an account.
type Assignment struct {
	ID           string
	SubjectID    string
	ExperimentID string
	Variant      string
	Source       string
	Exposures    int
	AssignedAt   time.Time
}

// MergeRecord is the single merge result of one device.
type MergeRecord struct {
	ID              string
	DeviceID        string
	AccountID       string
	Result          string
	Variant         string
	Source          string
	ContaminationID string
	MergedAt        time.Time
}

// Contamination records anonymous exposures polluted by a variant conflict.
type Contamination struct {
	ID           string
	DeviceID     string
	AccountID    string
	ExperimentID string
	Exposures    int
	RecordedAt   time.Time
	ExpiresAt    time.Time
}

// AssignmentExplanation is the support-facing view of one experiment assignment.
type AssignmentExplanation struct {
	DeviceID     string
	AccountID    string
	ExperimentID string
	Variant      string
	Source       string
	Contaminated bool
	MergedAt     time.Time
}

// GrowthIdentityMerge coordinates anonymous and account experiment identities.
type GrowthIdentityMerge struct {
	mu             sync.RWMutex
	identities     map[string]Identity
	anonymous      map[string]Assignment
	accounts       map[string]Assignment
	merges         map[string]MergeRecord
	contaminations map[string]Contamination
	mergeSeq       int
	contSeq        int
	anonymousSeq   int
	accountSeq     int
}

// NewGrowthIdentityMerge returns an empty identity merge ledger.
func NewGrowthIdentityMerge() *GrowthIdentityMerge {
	g := &GrowthIdentityMerge{
		identities:     make(map[string]Identity),
		anonymous:      make(map[string]Assignment),
		accounts:       make(map[string]Assignment),
		merges:         make(map[string]MergeRecord),
		contaminations: make(map[string]Contamination),
	}
	return g
}

// Bind associates an anonymous device with an account.
func (g *GrowthIdentityMerge) Bind(deviceID, accountID string, at time.Time) (Identity, error) {
	if !validIDs(deviceID, accountID) {
		return Identity{}, ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	if _, ok := g.merges[deviceID]; ok {
		return g.identities[deviceID], ErrAlreadyMerged
	}

	identity, ok := g.identities[deviceID]
	if ok {
		switch identity.State {
		case IdentityMerged, IdentityConflict:
			return identity, ErrAlreadyMerged
		case IdentityBound:
			if identity.AccountID == accountID {
				return identity, nil
			}
			return identity, ErrAlreadyBound
		}
	}

	identity = Identity{
		DeviceID:  deviceID,
		AccountID: accountID,
		State:     IdentityBound,
		BoundAt:   at,
	}
	g.identities[deviceID] = identity
	return identity, nil
}

// AssignAnonymous records the anonymous assignment of a device.
func (g *GrowthIdentityMerge) AssignAnonymous(deviceID, experimentID, variant string, exposures int, at time.Time) (Assignment, error) {
	if !validIDs(deviceID, experimentID, variant) || exposures < 0 {
		return Assignment{}, ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	if _, ok := g.merges[deviceID]; ok {
		return Assignment{}, ErrAlreadyMerged
	}
	if identity, ok := g.identities[deviceID]; ok && identity.State != IdentityAnonymous {
		return Assignment{}, ErrAlreadyBound
	}

	key := experimentKey(deviceID, experimentID)
	if existing, ok := g.anonymous[key]; ok {
		if existing.Variant == variant {
			return existing, nil
		}
		return Assignment{}, ErrAssignmentImmutable
	}

	g.anonymousSeq++
	assignment := Assignment{
		ID:           fmt.Sprintf("anonymous-%d", g.anonymousSeq),
		SubjectID:    deviceID,
		ExperimentID: experimentID,
		Variant:      variant,
		Source:       AssignmentAnonymous,
		Exposures:    exposures,
		AssignedAt:   at,
	}
	g.anonymous[key] = assignment
	if _, ok := g.identities[deviceID]; !ok {
		g.identities[deviceID] = Identity{DeviceID: deviceID, State: IdentityAnonymous}
	}
	return assignment, nil
}

// AssignAccount records the immutable account assignment of an experiment.
func (g *GrowthIdentityMerge) AssignAccount(accountID, experimentID, variant string, at time.Time) (Assignment, error) {
	if !validIDs(accountID, experimentID, variant) {
		return Assignment{}, ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	key := experimentKey(accountID, experimentID)
	if existing, ok := g.accounts[key]; ok {
		if existing.Variant == variant {
			return existing, nil
		}
		return Assignment{}, ErrAssignmentImmutable
	}

	g.accountSeq++
	assignment := Assignment{
		ID:           fmt.Sprintf("account-%d", g.accountSeq),
		SubjectID:    accountID,
		ExperimentID: experimentID,
		Variant:      variant,
		Source:       AssignmentAccount,
		AssignedAt:   at,
	}
	g.accounts[key] = assignment
	return assignment, nil
}

// Merge merges the anonymous identity into the account identity once.
func (g *GrowthIdentityMerge) Merge(deviceID string, at time.Time) (MergeRecord, error) {
	if !validIDs(deviceID) {
		return MergeRecord{}, ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	if record, ok := g.merges[deviceID]; ok {
		return record, ErrAlreadyMerged
	}

	identity, ok := g.identities[deviceID]
	if !ok || identity.State != IdentityBound || identity.AccountID == "" {
		return MergeRecord{}, ErrNotBound
	}

	anonymous := g.anonymousForDeviceLocked(deviceID)
	conflictVariant, hasConflict := g.conflictForLocked(identity.AccountID, anonymous)
	if hasConflict {
		record := MergeRecord{
			ID:        g.nextMergeIDLocked(),
			DeviceID:  deviceID,
			AccountID: identity.AccountID,
			Result:    MergeResultConflict,
			Variant:   conflictVariant,
			Source:    AssignmentAccount,
			MergedAt:  at,
		}
		g.merges[deviceID] = record
		identity.State = IdentityConflict
		g.identities[deviceID] = identity
		g.trimMergesLocked()
		return record, nil
	}

	source := AssignmentAnonymous
	for _, anonymousAssignment := range anonymous {
		key := experimentKey(identity.AccountID, anonymousAssignment.ExperimentID)
		if accountAssignment, exists := g.accounts[key]; exists {
			source = AssignmentAccount
			if accountAssignment.Variant == anonymousAssignment.Variant {
				accountAssignment.Exposures += anonymousAssignment.Exposures
				accountAssignment.Source = AssignmentMerged
				g.accounts[key] = accountAssignment
			}
			continue
		}

		g.accountSeq++
		g.accounts[key] = Assignment{
			ID:           fmt.Sprintf("account-%d", g.accountSeq),
			SubjectID:    identity.AccountID,
			ExperimentID: anonymousAssignment.ExperimentID,
			Variant:      anonymousAssignment.Variant,
			Source:       AssignmentMerged,
			Exposures:    anonymousAssignment.Exposures,
			AssignedAt:   at,
		}
	}

	variant := ""
	if len(anonymous) > 0 {
		first := anonymous[0]
		if accountAssignment, ok := g.accounts[experimentKey(identity.AccountID, first.ExperimentID)]; ok {
			variant = accountAssignment.Variant
		} else {
			variant = first.Variant
		}
	} else if accountAssignment, ok := g.firstAccountAssignmentLocked(identity.AccountID); ok {
		variant = accountAssignment.Variant
		source = AssignmentAccount
	}

	record := MergeRecord{
		ID:        g.nextMergeIDLocked(),
		DeviceID:  deviceID,
		AccountID: identity.AccountID,
		Result:    MergeResultMerged,
		Variant:   variant,
		Source:    source,
		MergedAt:  at,
	}
	g.merges[deviceID] = record
	identity.State = IdentityMerged
	g.identities[deviceID] = identity
	g.trimMergesLocked()
	return record, nil
}

// ResolveConflict adopts the account assignment and records contamination.
func (g *GrowthIdentityMerge) ResolveConflict(deviceID string, at time.Time) (MergeRecord, error) {
	if !validIDs(deviceID) {
		return MergeRecord{}, ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	record, ok := g.merges[deviceID]
	if !ok {
		return MergeRecord{}, ErrNotFound
	}
	if record.Result == MergeResultMerged {
		return record, nil
	}
	if record.Result != MergeResultConflict {
		return MergeRecord{}, ErrInvalidInput
	}

	for _, anonymousAssignment := range g.anonymousForDeviceLocked(deviceID) {
		key := experimentKey(record.AccountID, anonymousAssignment.ExperimentID)
		accountAssignment, exists := g.accounts[key]
		if !exists || accountAssignment.Variant == anonymousAssignment.Variant {
			continue
		}

		record.Variant = accountAssignment.Variant
		if anonymousAssignment.Exposures > 0 {
			contamination, exists := g.findContaminationLocked(deviceID, anonymousAssignment.ExperimentID)
			if !exists {
				contamination = g.newContaminationLocked(record.AccountID, anonymousAssignment, at)
			}
			if record.ContaminationID == "" {
				record.ContaminationID = contamination.ID
			}
		}
	}

	record.Result = MergeResultMerged
	g.merges[deviceID] = record
	if identity, ok := g.identities[deviceID]; ok {
		identity.State = IdentityMerged
		g.identities[deviceID] = identity
	}
	return record, nil
}

// RejectRemerge rejects any second merge attempt for a device.
func (g *GrowthIdentityMerge) RejectRemerge(deviceID string) error {
	if !validIDs(deviceID) {
		return ErrInvalidInput
	}

	g.mu.RLock()
	defer g.mu.RUnlock()
	if _, ok := g.merges[deviceID]; ok {
		return ErrAlreadyMerged
	}
	return nil
}

// MarkContamination writes a contamination record for one experiment.
func (g *GrowthIdentityMerge) MarkContamination(deviceID, experimentID string, exposures int, at time.Time) (Contamination, error) {
	if !validIDs(deviceID, experimentID) || exposures <= 0 {
		return Contamination{}, ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	identity, ok := g.identities[deviceID]
	if !ok || identity.AccountID == "" {
		return Contamination{}, ErrNotBound
	}
	if existing, ok := g.findContaminationLocked(deviceID, experimentID); ok {
		return existing, nil
	}

	anonymousAssignment, ok := g.anonymous[experimentKey(deviceID, experimentID)]
	if !ok {
		return Contamination{}, ErrNotFound
	}
	contamination := g.newContaminationLocked(identity.AccountID, anonymousAssignment, at)
	return contamination, nil
}

// SnapshotIdentity returns the current identity of a device.
func (g *GrowthIdentityMerge) SnapshotIdentity(deviceID string) (Identity, error) {
	if !validIDs(deviceID) {
		return Identity{}, ErrInvalidInput
	}

	g.mu.RLock()
	defer g.mu.RUnlock()
	identity, ok := g.identities[deviceID]
	if !ok {
		return Identity{}, ErrNotFound
	}
	return identity, nil
}

// ExplainAssignment explains which variant and source support should see.
func (g *GrowthIdentityMerge) ExplainAssignment(deviceID, experimentID string) (AssignmentExplanation, error) {
	if !validIDs(deviceID, experimentID) {
		return AssignmentExplanation{}, ErrInvalidInput
	}

	g.mu.RLock()
	defer g.mu.RUnlock()

	identity, identityExists := g.identities[deviceID]
	anonymous, anonymousExists := g.anonymous[experimentKey(deviceID, experimentID)]
	record, recordExists := g.merges[deviceID]
	accountID := identity.AccountID
	if recordExists {
		accountID = record.AccountID
	}
	account, accountExists := g.accounts[experimentKey(accountID, experimentID)]
	_, contaminated := g.findContaminationLocked(deviceID, experimentID)

	explanation := AssignmentExplanation{
		DeviceID:     deviceID,
		AccountID:    accountID,
		ExperimentID: experimentID,
	}
	if recordExists {
		explanation.MergedAt = record.MergedAt
		if accountExists {
			explanation.Variant = account.Variant
		} else if anonymousExists {
			explanation.Variant = anonymous.Variant
		} else {
			explanation.Variant = record.Variant
		}
		explanation.Contaminated = record.Result == MergeResultConflict || contaminated
		if explanation.Contaminated {
			explanation.Source = AssignmentConflict
		} else if accountExists {
			explanation.Source = account.Source
		} else if anonymousExists {
			explanation.Source = anonymous.Source
		} else {
			explanation.Source = record.Source
		}
		if contaminated && accountExists {
			explanation.Variant = account.Variant
		}
		return explanation, nil
	}

	if anonymousExists {
		explanation.Variant = anonymous.Variant
		explanation.Source = AssignmentAnonymous
		return explanation, nil
	}
	if identityExists && accountExists {
		explanation.AccountID = identity.AccountID
		explanation.Variant = account.Variant
		explanation.Source = AssignmentAccount
		return explanation, nil
	}
	return AssignmentExplanation{}, ErrNotFound
}

// ActiveAssignment returns the account assignment of one experiment.
func (g *GrowthIdentityMerge) ActiveAssignment(accountID, experimentID string) (Assignment, error) {
	if !validIDs(accountID, experimentID) {
		return Assignment{}, ErrInvalidInput
	}

	g.mu.RLock()
	defer g.mu.RUnlock()
	assignment, ok := g.accounts[experimentKey(accountID, experimentID)]
	if !ok {
		return Assignment{}, ErrNotFound
	}
	return assignment, nil
}

// MergeRecordFor returns the merge record of a device.
func (g *GrowthIdentityMerge) MergeRecordFor(deviceID string) (MergeRecord, error) {
	if !validIDs(deviceID) {
		return MergeRecord{}, ErrInvalidInput
	}

	g.mu.RLock()
	defer g.mu.RUnlock()
	record, ok := g.merges[deviceID]
	if !ok {
		return MergeRecord{}, ErrNotFound
	}
	return record, nil
}

// Contaminations returns the contamination records of a device.
func (g *GrowthIdentityMerge) Contaminations(deviceID string) []Contamination {
	if !validIDs(deviceID) {
		return nil
	}

	g.mu.RLock()
	defer g.mu.RUnlock()
	records := make([]Contamination, 0)
	for _, contamination := range g.contaminations {
		if contamination.DeviceID == deviceID {
			records = append(records, contamination)
		}
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].RecordedAt.Equal(records[j].RecordedAt) {
			return records[i].ID < records[j].ID
		}
		return records[i].RecordedAt.Before(records[j].RecordedAt)
	})
	return records
}

func (g *GrowthIdentityMerge) initLocked() {
	if g.identities == nil {
		g.identities = make(map[string]Identity)
	}
	if g.anonymous == nil {
		g.anonymous = make(map[string]Assignment)
	}
	if g.accounts == nil {
		g.accounts = make(map[string]Assignment)
	}
	if g.merges == nil {
		g.merges = make(map[string]MergeRecord)
	}
	if g.contaminations == nil {
		g.contaminations = make(map[string]Contamination)
	}
}

func (g *GrowthIdentityMerge) anonymousForDeviceLocked(deviceID string) []Assignment {
	assignments := make([]Assignment, 0)
	for _, assignment := range g.anonymous {
		if assignment.SubjectID == deviceID {
			assignments = append(assignments, assignment)
		}
	}
	sort.Slice(assignments, func(i, j int) bool {
		return assignments[i].ExperimentID < assignments[j].ExperimentID
	})
	return assignments
}

func (g *GrowthIdentityMerge) conflictForLocked(accountID string, anonymous []Assignment) (string, bool) {
	for _, assignment := range anonymous {
		accountAssignment, ok := g.accounts[experimentKey(accountID, assignment.ExperimentID)]
		if ok && accountAssignment.Variant != assignment.Variant && assignment.Exposures > 0 {
			return accountAssignment.Variant, true
		}
	}
	return "", false
}

func (g *GrowthIdentityMerge) firstAccountAssignmentLocked(accountID string) (Assignment, bool) {
	keys := make([]string, 0)
	for key, assignment := range g.accounts {
		if assignment.SubjectID == accountID {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return Assignment{}, false
	}
	sort.Strings(keys)
	return g.accounts[keys[0]], true
}

func (g *GrowthIdentityMerge) nextMergeIDLocked() string {
	g.mergeSeq++
	return fmt.Sprintf("merge-%d", g.mergeSeq)
}

func (g *GrowthIdentityMerge) newContaminationLocked(accountID string, assignment Assignment, at time.Time) Contamination {
	g.contSeq++
	contamination := Contamination{
		ID:           fmt.Sprintf("contamination-%d", g.contSeq),
		DeviceID:     assignment.SubjectID,
		AccountID:    accountID,
		ExperimentID: assignment.ExperimentID,
		Exposures:    assignment.Exposures,
		RecordedAt:   at,
		ExpiresAt:    at.Add(ContaminationRetention),
	}
	g.contaminations[contamination.ID] = contamination
	g.trimContaminationsLocked()
	return contamination
}

func (g *GrowthIdentityMerge) findContaminationLocked(deviceID, experimentID string) (Contamination, bool) {
	for _, contamination := range g.contaminations {
		if contamination.DeviceID == deviceID && contamination.ExperimentID == experimentID {
			return contamination, true
		}
	}
	return Contamination{}, false
}

func (g *GrowthIdentityMerge) trimMergesLocked() {
	if len(g.merges) <= maxMergeRecords {
		return
	}
	type mergeAge struct {
		key string
		id  string
		at  time.Time
	}
	ages := make([]mergeAge, 0, len(g.merges))
	for key, record := range g.merges {
		ages = append(ages, mergeAge{key: key, id: record.ID, at: record.MergedAt})
	}
	sort.Slice(ages, func(i, j int) bool {
		if ages[i].at.Equal(ages[j].at) {
			return ages[i].id < ages[j].id
		}
		return ages[i].at.Before(ages[j].at)
	})
	for len(g.merges) > maxMergeRecords {
		delete(g.merges, ages[0].key)
		ages = ages[1:]
	}
}

func (g *GrowthIdentityMerge) trimContaminationsLocked() {
	if len(g.contaminations) <= maxContaminationRecords {
		return
	}
	type contaminationAge struct {
		key string
		id  string
		at  time.Time
	}
	ages := make([]contaminationAge, 0, len(g.contaminations))
	for key, contamination := range g.contaminations {
		ages = append(ages, contaminationAge{key: key, id: contamination.ID, at: contamination.RecordedAt})
	}
	sort.Slice(ages, func(i, j int) bool {
		if ages[i].at.Equal(ages[j].at) {
			return ages[i].id < ages[j].id
		}
		return ages[i].at.Before(ages[j].at)
	})
	for len(g.contaminations) > maxContaminationRecords {
		delete(g.contaminations, ages[0].key)
		ages = ages[1:]
	}
}

func validIDs(values ...string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return true
}

func experimentKey(subjectID, experimentID string) string {
	return subjectID + "\x00" + experimentID
}
