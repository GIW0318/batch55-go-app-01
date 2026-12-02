package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidExperimentID  = errors.New("invalid experiment id")
	ErrInvalidUserID        = errors.New("invalid user id")
	ErrInvalidPrimaryMetric = errors.New("invalid primary metric")
	ErrInvalidVariantSpec   = errors.New("invalid variant specification")
	ErrDuplicateVariant     = errors.New("duplicate variant name")
	ErrExperimentExists     = errors.New("experiment already exists")
	ErrExperimentNotFound   = errors.New("experiment not found")
	ErrExperimentEnded      = errors.New("experiment already ended")
	ErrRevisionLimit        = errors.New("revision limit reached")
	ErrRevisionNotFound     = errors.New("revision not found")
	ErrRevisionState        = errors.New("revision state conflict")
	ErrRevisionStale        = errors.New("proposal base revision is stale")
	ErrPrimaryMetricLocked  = errors.New("primary metric is locked")
	ErrVariantCountChanged  = errors.New("variant count cannot change this way")
	ErrVariantRemoved       = errors.New("existing variant cannot be removed")
	ErrNoAcceptedRevision   = errors.New("experiment has no accepted revision")
	ErrRevisionPinned       = errors.New("revision still has pinned users")
	ErrRevisionInUse        = errors.New("latest revision cannot be retired")
	ErrPinNotFound          = errors.New("user pin not found")
	ErrBadSnapshot          = errors.New("malformed revision snapshot")
)

// Experiment states.
const (
	ExperimentStateRunning = "running"
	ExperimentStateEnded   = "ended"
)

// Revision states.
const (
	RevisionStatusDraft    = "draft"
	RevisionStatusAccepted = "accepted"
	RevisionStatusRejected = "rejected"
	RevisionStatusRetired  = "retired"
)

// User pin states.
const (
	PinStatePinned   = "pinned"
	PinStateReleased = "released"
)

const maxRevisionRecords = 3

// RevisionConfig carries the revision budget of one experiment.
type RevisionConfig struct {
	MaxRevisions int
}

// VariantSpec is one variant name with its parameter map.
type VariantSpec struct {
	Name   string
	Params map[string]float64
}

// Experiment is one growth experiment and its variant baseline.
type Experiment struct {
	ExperimentID   string
	PrimaryMetric  string
	State          string
	VariantCount   int
	LatestRevision int
	CreatedAt      time.Time
	EndedAt        time.Time
}

// VariantRevision is one submitted revision snapshot of an experiment.
type VariantRevision struct {
	ExperimentID    string
	Revision        int
	Status          string
	PrimaryMetric   string
	Variants        []VariantSpec
	VariantCount    int
	StructureDigest string
	Note            string
	RejectReason    string
	ProposedAt      time.Time
	AcceptedAt      time.Time
	RetiredAt       time.Time
}

// RevisionProposal is the desired variant structure submitted as a new revision.
type RevisionProposal struct {
	BaseRevision  int
	PrimaryMetric string
	Variants      []VariantSpec
	VariantCount  int
}

// UserPin is the revision and variant one exposed user stays on.
type UserPin struct {
	ExperimentID   string
	UserID         string
	Revision       int
	Variant        string
	State          string
	FirstExposedAt time.Time
	ReleasedAt     time.Time
}

// Assignment is the resolved revision and variant of one user.
type Assignment struct {
	ExperimentID   string
	UserID         string
	Revision       int
	Variant        string
	Pinned         bool
	FirstExposedAt time.Time
}

// PinRelease reports the release of one user pin.
type PinRelease struct {
	ExperimentID string
	UserID       string
	Revision     int
	ReleasedAt   time.Time
}

// RevisionSnapshot is the revision chain with pin counts per revision.
type RevisionSnapshot struct {
	Experiment Experiment
	Revisions  []VariantRevision
	PinCounts  map[int]int
}

type experimentState struct {
	experiment       Experiment
	baselineVariants []VariantSpec
	revisions        map[int]*VariantRevision
	pins             map[string]*UserPin
	nextRevision     int
}

// GrowthVariantRevisionPin owns experiments, revisions and user pins.
type GrowthVariantRevisionPin struct {
	mu          sync.RWMutex
	cfg         RevisionConfig
	now         time.Time
	experiments map[string]*experimentState
}

// NewGrowthVariantRevisionPin builds an empty revision module.
func NewGrowthVariantRevisionPin(cfg RevisionConfig) *GrowthVariantRevisionPin {
	return &GrowthVariantRevisionPin{
		cfg:         cfg,
		now:         time.Now(),
		experiments: make(map[string]*experimentState),
	}
}

// Config returns the revision budget.
func (g *GrowthVariantRevisionPin) Config() RevisionConfig {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.cfg
}

// SetNow moves the clock used by revision and pin records.
func (g *GrowthVariantRevisionPin) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// CreateExperiment opens a running experiment with its baseline variants.
func (g *GrowthVariantRevisionPin) CreateExperiment(experimentID, primaryMetric string, variants []string) (Experiment, error) {
	if !validIdentifier(experimentID) {
		return Experiment{}, ErrInvalidExperimentID
	}
	if !validPrimaryMetric(primaryMetric) {
		return Experiment{}, ErrInvalidPrimaryMetric
	}
	if len(variants) < 2 {
		return Experiment{}, ErrInvalidVariantSpec
	}

	specs := make([]VariantSpec, 0, len(variants))
	seen := make(map[string]struct{}, len(variants))
	for _, name := range variants {
		if !validVariantName(name) {
			return Experiment{}, ErrInvalidVariantSpec
		}
		if _, ok := seen[name]; ok {
			return Experiment{}, ErrDuplicateVariant
		}
		seen[name] = struct{}{}
		specs = append(specs, VariantSpec{Name: name, Params: map[string]float64{}})
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.experiments[experimentID]; ok {
		return Experiment{}, ErrExperimentExists
	}

	now := g.now
	experiment := Experiment{
		ExperimentID:   experimentID,
		PrimaryMetric:  primaryMetric,
		State:          ExperimentStateRunning,
		VariantCount:   len(specs),
		LatestRevision: 0,
		CreatedAt:      now,
	}
	g.experiments[experimentID] = &experimentState{
		experiment:       experiment,
		baselineVariants: cloneVariantSpecs(specs),
		revisions:        make(map[int]*VariantRevision),
		pins:             make(map[string]*UserPin),
		nextRevision:     1,
	}
	return experiment, nil
}

// ProposeRevision validates and stores one draft revision.
func (g *GrowthVariantRevisionPin) ProposeRevision(experimentID string, proposal RevisionProposal) (VariantRevision, error) {
	if !validIdentifier(experimentID) {
		return VariantRevision{}, ErrInvalidExperimentID
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	experiment, err := g.experimentLocked(experimentID)
	if err != nil {
		return VariantRevision{}, err
	}
	if experiment.experiment.State == ExperimentStateEnded {
		return VariantRevision{}, ErrExperimentEnded
	}
	if len(experiment.revisions) >= revisionLimit(g.cfg) {
		return VariantRevision{}, ErrRevisionLimit
	}
	if proposal.BaseRevision != experiment.experiment.LatestRevision {
		return VariantRevision{}, ErrRevisionStale
	}
	if proposal.PrimaryMetric != experiment.experiment.PrimaryMetric {
		return VariantRevision{}, ErrPrimaryMetricLocked
	}
	if err := validateProposal(proposal, g.latestVariantsLocked(experiment)); err != nil {
		return VariantRevision{}, err
	}

	revisionNumber := experiment.nextRevision
	experiment.nextRevision++
	revision := &VariantRevision{
		ExperimentID:    experimentID,
		Revision:        revisionNumber,
		Status:          RevisionStatusDraft,
		PrimaryMetric:   experiment.experiment.PrimaryMetric,
		Variants:        cloneVariantSpecs(proposal.Variants),
		VariantCount:    len(proposal.Variants),
		StructureDigest: structureDigest(experiment.experiment.PrimaryMetric, proposal.Variants),
		ProposedAt:      g.now,
	}
	experiment.revisions[revisionNumber] = revision
	return *cloneRevision(revision), nil
}

// AcceptRevision makes one draft revision available to new users.
func (g *GrowthVariantRevisionPin) AcceptRevision(experimentID string, revision int) (VariantRevision, error) {
	if !validIdentifier(experimentID) {
		return VariantRevision{}, ErrInvalidExperimentID
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	experiment, err := g.experimentLocked(experimentID)
	if err != nil {
		return VariantRevision{}, err
	}
	if experiment.experiment.State == ExperimentStateEnded {
		return VariantRevision{}, ErrExperimentEnded
	}
	record, ok := experiment.revisions[revision]
	if !ok {
		return VariantRevision{}, ErrRevisionNotFound
	}
	if record.Status != RevisionStatusDraft {
		return VariantRevision{}, ErrRevisionState
	}

	record.Status = RevisionStatusAccepted
	record.AcceptedAt = g.now
	experiment.experiment.LatestRevision = revision
	experiment.experiment.VariantCount = record.VariantCount
	return *cloneRevision(record), nil
}

// RejectRevision closes one draft revision without changing the latest revision.
func (g *GrowthVariantRevisionPin) RejectRevision(experimentID string, revision int, reason string) (VariantRevision, error) {
	if !validIdentifier(experimentID) {
		return VariantRevision{}, ErrInvalidExperimentID
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	experiment, err := g.experimentLocked(experimentID)
	if err != nil {
		return VariantRevision{}, err
	}
	if experiment.experiment.State == ExperimentStateEnded {
		return VariantRevision{}, ErrExperimentEnded
	}
	record, ok := experiment.revisions[revision]
	if !ok {
		return VariantRevision{}, ErrRevisionNotFound
	}
	if record.Status != RevisionStatusDraft {
		return VariantRevision{}, ErrRevisionState
	}

	record.Status = RevisionStatusRejected
	record.RejectReason = reason
	return *cloneRevision(record), nil
}

// AssignUser exposes one user to the latest accepted revision and pins it.
func (g *GrowthVariantRevisionPin) AssignUser(experimentID, userID string) (Assignment, error) {
	if !validIdentifier(experimentID) {
		return Assignment{}, ErrInvalidExperimentID
	}
	if !validIdentifier(userID) {
		return Assignment{}, ErrInvalidUserID
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	experiment, err := g.experimentLocked(experimentID)
	if err != nil {
		return Assignment{}, err
	}
	if experiment.experiment.State == ExperimentStateEnded {
		return Assignment{}, ErrExperimentEnded
	}

	if pin, ok := experiment.pins[userID]; ok {
		return assignmentForPin(pin), nil
	}
	if experiment.experiment.LatestRevision == 0 {
		return Assignment{}, ErrNoAcceptedRevision
	}
	latest, ok := experiment.revisions[experiment.experiment.LatestRevision]
	if !ok || latest.Status != RevisionStatusAccepted || len(latest.Variants) == 0 {
		return Assignment{}, ErrNoAcceptedRevision
	}

	variant := latest.Variants[stableVariantIndex(experimentID, userID, len(latest.Variants))].Name
	pin := &UserPin{
		ExperimentID:   experimentID,
		UserID:         userID,
		Revision:       latest.Revision,
		Variant:        variant,
		State:          PinStatePinned,
		FirstExposedAt: g.now,
	}
	experiment.pins[userID] = pin
	return assignmentForPin(pin), nil
}

// ResolveUser returns the assignment of an already pinned user.
func (g *GrowthVariantRevisionPin) ResolveUser(experimentID, userID string) (Assignment, bool) {
	if !validIdentifier(experimentID) || !validIdentifier(userID) {
		return Assignment{}, false
	}

	g.mu.RLock()
	defer g.mu.RUnlock()

	experiment, ok := g.experiments[experimentID]
	if !ok {
		return Assignment{}, false
	}
	pin, ok := experiment.pins[userID]
	if !ok || pin.State != PinStatePinned {
		return Assignment{}, false
	}
	return assignmentForPin(pin), true
}

// ReleasePin ends one user pin so its revision can later be retired.
func (g *GrowthVariantRevisionPin) ReleasePin(experimentID, userID string) (PinRelease, error) {
	if !validIdentifier(experimentID) {
		return PinRelease{}, ErrInvalidExperimentID
	}
	if !validIdentifier(userID) {
		return PinRelease{}, ErrInvalidUserID
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	experiment, err := g.experimentLocked(experimentID)
	if err != nil {
		return PinRelease{}, err
	}
	pin, ok := experiment.pins[userID]
	if !ok || pin.State != PinStatePinned {
		return PinRelease{}, ErrPinNotFound
	}

	pin.State = PinStateReleased
	pin.ReleasedAt = g.now
	return PinRelease{
		ExperimentID: experimentID,
		UserID:       userID,
		Revision:     pin.Revision,
		ReleasedAt:   g.now,
	}, nil
}

// RetireRevision retires one accepted revision after its pins are cleared.
func (g *GrowthVariantRevisionPin) RetireRevision(experimentID string, revision int) (VariantRevision, error) {
	if !validIdentifier(experimentID) {
		return VariantRevision{}, ErrInvalidExperimentID
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	experiment, err := g.experimentLocked(experimentID)
	if err != nil {
		return VariantRevision{}, err
	}
	record, ok := experiment.revisions[revision]
	if !ok {
		return VariantRevision{}, ErrRevisionNotFound
	}
	if record.Status != RevisionStatusAccepted {
		return VariantRevision{}, ErrRevisionState
	}
	if experiment.experiment.LatestRevision == revision {
		return VariantRevision{}, ErrRevisionInUse
	}
	if activePinCount(experiment, revision) > 0 {
		return VariantRevision{}, ErrRevisionPinned
	}

	record.Status = RevisionStatusRetired
	record.RetiredAt = g.now
	return *cloneRevision(record), nil
}

// RollbackViaRevision expresses a rollback as a brand new accepted revision.
func (g *GrowthVariantRevisionPin) RollbackViaRevision(experimentID string, targetRevision int, reason string) (VariantRevision, error) {
	if !validIdentifier(experimentID) {
		return VariantRevision{}, ErrInvalidExperimentID
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	experiment, err := g.experimentLocked(experimentID)
	if err != nil {
		return VariantRevision{}, err
	}
	if experiment.experiment.State == ExperimentStateEnded {
		return VariantRevision{}, ErrExperimentEnded
	}
	if len(experiment.revisions) >= revisionLimit(g.cfg) {
		return VariantRevision{}, ErrRevisionLimit
	}

	target, ok := experiment.revisions[targetRevision]
	if !ok {
		return VariantRevision{}, ErrRevisionNotFound
	}
	if target.Status != RevisionStatusAccepted && target.Status != RevisionStatusRetired {
		return VariantRevision{}, ErrRevisionState
	}

	proposal := RevisionProposal{
		BaseRevision:  experiment.experiment.LatestRevision,
		PrimaryMetric: target.PrimaryMetric,
		Variants:      cloneVariantSpecs(target.Variants),
		VariantCount:  target.VariantCount,
	}
	if err := validateProposal(proposal, g.latestVariantsLocked(experiment)); err != nil {
		return VariantRevision{}, err
	}

	revisionNumber := experiment.nextRevision
	experiment.nextRevision++
	revision := &VariantRevision{
		ExperimentID:    experimentID,
		Revision:        revisionNumber,
		Status:          RevisionStatusAccepted,
		PrimaryMetric:   experiment.experiment.PrimaryMetric,
		Variants:        cloneVariantSpecs(target.Variants),
		VariantCount:    len(target.Variants),
		StructureDigest: structureDigest(experiment.experiment.PrimaryMetric, target.Variants),
		Note:            reason,
		ProposedAt:      g.now,
		AcceptedAt:      g.now,
	}
	experiment.revisions[revisionNumber] = revision
	experiment.experiment.LatestRevision = revisionNumber
	experiment.experiment.VariantCount = revision.VariantCount
	return *cloneRevision(revision), nil
}

// EndExperiment closes an experiment to further revisions and new users.
func (g *GrowthVariantRevisionPin) EndExperiment(experimentID string) (Experiment, error) {
	if !validIdentifier(experimentID) {
		return Experiment{}, ErrInvalidExperimentID
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	experiment, err := g.experimentLocked(experimentID)
	if err != nil {
		return Experiment{}, err
	}
	if experiment.experiment.State == ExperimentStateEnded {
		return Experiment{}, ErrExperimentEnded
	}
	experiment.experiment.State = ExperimentStateEnded
	experiment.experiment.EndedAt = g.now
	return experiment.experiment, nil
}

// Revision returns one revision record.
func (g *GrowthVariantRevisionPin) Revision(experimentID string, revision int) (VariantRevision, bool) {
	if !validIdentifier(experimentID) {
		return VariantRevision{}, false
	}

	g.mu.RLock()
	defer g.mu.RUnlock()

	experiment, ok := g.experiments[experimentID]
	if !ok {
		return VariantRevision{}, false
	}
	record, ok := experiment.revisions[revision]
	if !ok {
		return VariantRevision{}, false
	}
	return *cloneRevision(record), true
}

// Revisions returns the revision chain in revision order.
func (g *GrowthVariantRevisionPin) Revisions(experimentID string) []VariantRevision {
	if !validIdentifier(experimentID) {
		return nil
	}

	g.mu.RLock()
	defer g.mu.RUnlock()

	experiment, ok := g.experiments[experimentID]
	if !ok {
		return nil
	}
	return revisionsInOrder(experiment)
}

// PinCount returns the number of users still pinned to one revision.
func (g *GrowthVariantRevisionPin) PinCount(experimentID string, revision int) int {
	if !validIdentifier(experimentID) {
		return 0
	}

	g.mu.RLock()
	defer g.mu.RUnlock()

	experiment, ok := g.experiments[experimentID]
	if !ok {
		return 0
	}
	return activePinCount(experiment, revision)
}

// SnapshotRevisions returns the revision chain and pin counts of one experiment.
func (g *GrowthVariantRevisionPin) SnapshotRevisions(experimentID string) (RevisionSnapshot, error) {
	if !validIdentifier(experimentID) {
		return RevisionSnapshot{}, ErrInvalidExperimentID
	}

	g.mu.RLock()
	defer g.mu.RUnlock()

	experiment, ok := g.experiments[experimentID]
	if !ok {
		return RevisionSnapshot{}, ErrExperimentNotFound
	}

	revisions := revisionsInOrder(experiment)
	counts := make(map[int]int, len(revisions))
	for _, revision := range revisions {
		counts[revision.Revision] = activePinCount(experiment, revision.Revision)
	}
	return RevisionSnapshot{
		Experiment: experiment.experiment,
		Revisions:  revisions,
		PinCounts:  counts,
	}, nil
}

const snapshotVersion = 1

type snapshotPayload struct {
	Version     int                  `json:"version"`
	Config      RevisionConfig       `json:"config"`
	Now         time.Time            `json:"now"`
	Experiments []snapshotExperiment `json:"experiments"`
}

type snapshotExperiment struct {
	Experiment       Experiment        `json:"experiment"`
	BaselineVariants []VariantSpec     `json:"baseline_variants"`
	Revisions        []VariantRevision `json:"revisions"`
	Pins             []UserPin         `json:"pins"`
	NextRevision     int               `json:"next_revision"`
}

// Snapshot serialises the module state for recovery.
func (g *GrowthVariantRevisionPin) Snapshot() ([]byte, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	payload := snapshotPayload{
		Version: snapshotVersion,
		Config:  g.cfg,
		Now:     g.now,
	}
	experimentIDs := make([]string, 0, len(g.experiments))
	for experimentID := range g.experiments {
		experimentIDs = append(experimentIDs, experimentID)
	}
	sort.Strings(experimentIDs)

	for _, experimentID := range experimentIDs {
		experiment := g.experiments[experimentID]
		item := snapshotExperiment{
			Experiment:       experiment.experiment,
			BaselineVariants: cloneVariantSpecs(experiment.baselineVariants),
			Revisions:        revisionsInOrder(experiment),
			NextRevision:     experiment.nextRevision,
		}
		userIDs := make([]string, 0, len(experiment.pins))
		for userID := range experiment.pins {
			userIDs = append(userIDs, userID)
		}
		sort.Strings(userIDs)
		for _, userID := range userIDs {
			item.Pins = append(item.Pins, *experiment.pins[userID])
		}
		payload.Experiments = append(payload.Experiments, item)
	}
	return json.Marshal(payload)
}

// Restore replaces the module state with a snapshot payload.
func (g *GrowthVariantRevisionPin) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	experiments, err := validateSnapshot(payload)
	if err != nil {
		return ErrBadSnapshot
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = payload.Config
	g.now = payload.Now
	g.experiments = experiments
	return nil
}

func validateSnapshot(payload snapshotPayload) (map[string]*experimentState, error) {
	experiments := make(map[string]*experimentState, len(payload.Experiments))
	limit := revisionLimit(payload.Config)

	for _, item := range payload.Experiments {
		experiment := item.Experiment
		if !validIdentifier(experiment.ExperimentID) || !validPrimaryMetric(experiment.PrimaryMetric) {
			return nil, ErrBadSnapshot
		}
		if _, exists := experiments[experiment.ExperimentID]; exists {
			return nil, ErrBadSnapshot
		}
		if experiment.State != ExperimentStateRunning && experiment.State != ExperimentStateEnded {
			return nil, ErrBadSnapshot
		}
		if experiment.VariantCount < 2 || experiment.LatestRevision < 0 {
			return nil, ErrBadSnapshot
		}
		if err := validateSnapshotVariants(item.BaselineVariants); err != nil {
			return nil, ErrBadSnapshot
		}
		if len(item.Revisions) > limit {
			return nil, ErrBadSnapshot
		}
		if item.NextRevision < 1 {
			return nil, ErrBadSnapshot
		}

		revisions := make(map[int]*VariantRevision, len(item.Revisions))
		maxRevision := 0
		for _, revision := range item.Revisions {
			if revision.ExperimentID != experiment.ExperimentID || revision.Revision <= 0 {
				return nil, ErrBadSnapshot
			}
			if _, exists := revisions[revision.Revision]; exists {
				return nil, ErrBadSnapshot
			}
			if revision.Status != RevisionStatusDraft &&
				revision.Status != RevisionStatusAccepted &&
				revision.Status != RevisionStatusRejected &&
				revision.Status != RevisionStatusRetired {
				return nil, ErrBadSnapshot
			}
			if revision.PrimaryMetric != experiment.PrimaryMetric {
				return nil, ErrBadSnapshot
			}
			if revision.VariantCount != len(revision.Variants) || revision.VariantCount < 2 {
				return nil, ErrBadSnapshot
			}
			if err := validateSnapshotVariants(revision.Variants); err != nil {
				return nil, ErrBadSnapshot
			}
			copy := cloneRevision(&revision)
			revisions[revision.Revision] = copy
			if revision.Revision > maxRevision {
				maxRevision = revision.Revision
			}
		}
		if item.NextRevision <= maxRevision {
			return nil, ErrBadSnapshot
		}
		if experiment.LatestRevision == 0 {
			for _, revision := range revisions {
				if revision.Status == RevisionStatusAccepted {
					return nil, ErrBadSnapshot
				}
			}
			if experiment.VariantCount != len(item.BaselineVariants) {
				return nil, ErrBadSnapshot
			}
		} else {
			latest, ok := revisions[experiment.LatestRevision]
			if !ok || latest.Status != RevisionStatusAccepted {
				return nil, ErrBadSnapshot
			}
			if experiment.VariantCount != latest.VariantCount {
				return nil, ErrBadSnapshot
			}
		}

		pins := make(map[string]*UserPin, len(item.Pins))
		for _, pin := range item.Pins {
			if pin.ExperimentID != experiment.ExperimentID || !validIdentifier(pin.UserID) {
				return nil, ErrBadSnapshot
			}
			if _, exists := pins[pin.UserID]; exists {
				return nil, ErrBadSnapshot
			}
			revision, ok := revisions[pin.Revision]
			if !ok {
				return nil, ErrBadSnapshot
			}
			if pin.State != PinStatePinned && pin.State != PinStateReleased {
				return nil, ErrBadSnapshot
			}
			if pin.State == PinStatePinned && revision.Status != RevisionStatusAccepted {
				return nil, ErrBadSnapshot
			}
			if pin.State == PinStateReleased &&
				(revision.Status != RevisionStatusAccepted && revision.Status != RevisionStatusRetired) {
				return nil, ErrBadSnapshot
			}
			if !containsVariant(revision.Variants, pin.Variant) {
				return nil, ErrBadSnapshot
			}
			copy := pin
			pins[pin.UserID] = &copy
		}

		experiments[experiment.ExperimentID] = &experimentState{
			experiment:       experiment,
			baselineVariants: cloneVariantSpecs(item.BaselineVariants),
			revisions:        revisions,
			pins:             pins,
			nextRevision:     item.NextRevision,
		}
	}
	return experiments, nil
}

func validateSnapshotVariants(variants []VariantSpec) error {
	if len(variants) < 2 {
		return ErrInvalidVariantSpec
	}
	seen := make(map[string]struct{}, len(variants))
	for _, variant := range variants {
		if !validVariantName(variant.Name) {
			return ErrInvalidVariantSpec
		}
		if _, ok := seen[variant.Name]; ok {
			return ErrDuplicateVariant
		}
		seen[variant.Name] = struct{}{}
		for _, value := range variant.Params {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return ErrInvalidVariantSpec
			}
		}
	}
	return nil
}

func validateProposal(proposal RevisionProposal, existing []VariantSpec) error {
	if proposal.VariantCount != len(proposal.Variants) {
		return ErrVariantCountChanged
	}
	if err := validateVariantSpecList(proposal.Variants); err != nil {
		return err
	}

	existingNames := make(map[string]struct{}, len(existing))
	for _, variant := range existing {
		existingNames[variant.Name] = struct{}{}
	}
	for _, variant := range existing {
		if !containsVariant(proposal.Variants, variant.Name) {
			return ErrVariantRemoved
		}
	}

	expectedCount := len(existing)
	for _, variant := range proposal.Variants {
		if _, ok := existingNames[variant.Name]; !ok {
			expectedCount++
		}
	}
	if proposal.VariantCount != expectedCount {
		return ErrVariantCountChanged
	}
	for index, variant := range existing {
		if proposal.Variants[index].Name != variant.Name {
			return ErrVariantRemoved
		}
	}
	return nil
}

func validateVariantSpecList(variants []VariantSpec) error {
	seen := make(map[string]struct{}, len(variants))
	for _, variant := range variants {
		if !validVariantName(variant.Name) {
			return ErrInvalidVariantSpec
		}
		if _, ok := seen[variant.Name]; ok {
			return ErrDuplicateVariant
		}
		seen[variant.Name] = struct{}{}
		for _, value := range variant.Params {
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return ErrInvalidVariantSpec
			}
		}
	}
	return nil
}

func (g *GrowthVariantRevisionPin) experimentLocked(experimentID string) (*experimentState, error) {
	experiment, ok := g.experiments[experimentID]
	if !ok {
		return nil, ErrExperimentNotFound
	}
	return experiment, nil
}

func (g *GrowthVariantRevisionPin) latestVariantsLocked(experiment *experimentState) []VariantSpec {
	if experiment.experiment.LatestRevision == 0 {
		return experiment.baselineVariants
	}
	latest, ok := experiment.revisions[experiment.experiment.LatestRevision]
	if !ok {
		return experiment.baselineVariants
	}
	return latest.Variants
}

func revisionLimit(cfg RevisionConfig) int {
	if cfg.MaxRevisions <= 0 || cfg.MaxRevisions > maxRevisionRecords {
		return maxRevisionRecords
	}
	return cfg.MaxRevisions
}

func revisionsInOrder(experiment *experimentState) []VariantRevision {
	revisionNumbers := make([]int, 0, len(experiment.revisions))
	for revisionNumber := range experiment.revisions {
		revisionNumbers = append(revisionNumbers, revisionNumber)
	}
	sort.Ints(revisionNumbers)

	revisions := make([]VariantRevision, 0, len(revisionNumbers))
	for _, revisionNumber := range revisionNumbers {
		revisions = append(revisions, *cloneRevision(experiment.revisions[revisionNumber]))
	}
	return revisions
}

func activePinCount(experiment *experimentState, revision int) int {
	count := 0
	for _, pin := range experiment.pins {
		if pin.Revision == revision && pin.State == PinStatePinned {
			count++
		}
	}
	return count
}

func assignmentForPin(pin *UserPin) Assignment {
	return Assignment{
		ExperimentID:   pin.ExperimentID,
		UserID:         pin.UserID,
		Revision:       pin.Revision,
		Variant:        pin.Variant,
		Pinned:         pin.State == PinStatePinned,
		FirstExposedAt: pin.FirstExposedAt,
	}
}

func stableVariantIndex(experimentID, userID string, count int) int {
	if count <= 0 {
		return 0
	}
	sum := sha256.Sum256([]byte(experimentID + "\x00" + userID))
	var value uint64
	for _, b := range sum[:8] {
		value = value<<8 | uint64(b)
	}
	return int(value % uint64(count))
}

func structureDigest(primaryMetric string, variants []VariantSpec) string {
	payload, err := json.Marshal(struct {
		PrimaryMetric string        `json:"primary_metric"`
		Variants      []VariantSpec `json:"variants"`
	}{
		PrimaryMetric: primaryMetric,
		Variants:      cloneVariantSpecs(variants),
	})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func cloneVariantSpecs(variants []VariantSpec) []VariantSpec {
	if variants == nil {
		return nil
	}
	copied := make([]VariantSpec, len(variants))
	for index, variant := range variants {
		copied[index] = VariantSpec{
			Name:   variant.Name,
			Params: cloneParams(variant.Params),
		}
	}
	return copied
}

func cloneParams(params map[string]float64) map[string]float64 {
	copied := make(map[string]float64, len(params))
	for key, value := range params {
		copied[key] = value
	}
	return copied
}

func cloneRevision(revision *VariantRevision) *VariantRevision {
	copied := *revision
	copied.Variants = cloneVariantSpecs(revision.Variants)
	return &copied
}

func containsVariant(variants []VariantSpec, name string) bool {
	for _, variant := range variants {
		if variant.Name == name {
			return true
		}
	}
	return false
}

func validIdentifier(value string) bool {
	return strings.TrimSpace(value) != ""
}

func validPrimaryMetric(value string) bool {
	return strings.TrimSpace(value) != ""
}

func validVariantName(value string) bool {
	return strings.TrimSpace(value) != ""
}
