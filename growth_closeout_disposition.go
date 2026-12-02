package task

import (
	"encoding/json"
	"errors"
	"hash/fnv"
	"sync"
	"time"
)

var (
	ErrEnrollmentStopped  = errors.New("experiment enrollment stopped")
	ErrNotExposed         = errors.New("user was not exposed to the experiment")
	ErrAlreadyClassified  = errors.New("user already classified")
	ErrWindowOpen         = errors.New("observation window still open")
	ErrClosed             = errors.New("closeout already finished")
	ErrInvalidDisposition = errors.New("invalid disposition kind")
	ErrStaleGeneration    = errors.New("stale configuration generation")
	ErrInflight           = errors.New("inflight requests still open")
	ErrTargetMissing      = errors.New("migration target experiment missing")
	ErrCapacityExceeded   = errors.New("migration target capacity exceeded")
)

// CloseoutWindow is the fixed observation window of every disposition class.
const CloseoutWindow = 7 * 24 * time.Hour

// DispositionKind is the frozen class assigned to one exposed user.
type DispositionKind string

// Disposition classes.
const (
	DispositionKeep     DispositionKind = "keep"
	DispositionRollback DispositionKind = "rollback"
	DispositionMigrate  DispositionKind = "migrate"
)

// UserDisposition records the single disposition of one exposed user.
type UserDisposition struct {
	UserID           string
	Kind             DispositionKind
	TargetExperiment string
	ConfigGeneration int
	Excluded         bool
	ClassifiedAt     time.Time
	WindowEndsAt     time.Time
	Applied          bool
}

// GrowthCloseoutDisposition manages experiment closeout dispositions.
type GrowthCloseoutDisposition struct {
	mu                sync.Mutex
	experimentID      string
	enrollmentStopped bool
	closed            bool
	variants          map[string]string
	inflight          map[string]int
	dispositions      map[string]*UserDisposition
	generations       map[string]int
	invalidated       map[string]bool
	exclusions        map[string]map[string]bool
	capacities        map[string]int
	capacityUsed      map[string]int
	locked            map[string]bool
}

// NewGrowthCloseoutDisposition builds an empty closeout book for one experiment.
func NewGrowthCloseoutDisposition(experimentID string) *GrowthCloseoutDisposition {
	return &GrowthCloseoutDisposition{
		experimentID: experimentID,
		variants:     make(map[string]string),
		inflight:     make(map[string]int),
		dispositions: make(map[string]*UserDisposition),
		generations:  make(map[string]int),
		invalidated:  make(map[string]bool),
		exclusions:   make(map[string]map[string]bool),
		capacities:   make(map[string]int),
		capacityUsed: make(map[string]int),
		locked:       make(map[string]bool),
	}
}

func validKind(kind DispositionKind) bool {
	switch kind {
	case DispositionKeep, DispositionRollback, DispositionMigrate:
		return true
	}
	return false
}

func assignVariant(userID string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(userID))
	if h.Sum32()%2 == 0 {
		return "control"
	}
	return "treatment"
}

// StopEnrollment closes the experiment to new assignments.
func (g *GrowthCloseoutDisposition) StopEnrollment() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.enrollmentStopped = true
	return nil
}

// Assign places one new user in a variant before enrollment stops.
func (g *GrowthCloseoutDisposition) Assign(userID string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.enrollmentStopped {
		return "", ErrEnrollmentStopped
	}
	variant, ok := g.variants[userID]
	if !ok {
		variant = assignVariant(userID)
		g.variants[userID] = variant
		g.generations[userID] = 1
	}
	g.inflight[userID]++
	return variant, nil
}

// classifyLocked performs classification while g.mu is held.
func (g *GrowthCloseoutDisposition) classifyLocked(userID string, kind DispositionKind, targetExperiment string, at time.Time) (UserDisposition, error) {
	if kind == DispositionMigrate {
		if targetExperiment == "" {
			return UserDisposition{}, ErrTargetMissing
		}
		if capacity, declared := g.capacities[targetExperiment]; declared && g.capacityUsed[targetExperiment] >= capacity {
			kind = DispositionKeep
			targetExperiment = ""
			g.locked[userID] = true
		} else {
			g.capacityUsed[targetExperiment]++
		}
	}
	d := &UserDisposition{
		UserID:           userID,
		Kind:             kind,
		TargetExperiment: targetExperiment,
		ConfigGeneration: g.generations[userID],
		ClassifiedAt:     at,
		WindowEndsAt:     at.Add(CloseoutWindow),
	}
	g.dispositions[userID] = d
	return *d, nil
}

// ClassifyUser freezes one disposition for an exposed user.
func (g *GrowthCloseoutDisposition) ClassifyUser(userID string, kind DispositionKind, targetExperiment string, at time.Time) (UserDisposition, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return UserDisposition{}, ErrClosed
	}
	if !validKind(kind) {
		return UserDisposition{}, ErrInvalidDisposition
	}
	if _, exposed := g.variants[userID]; !exposed {
		return UserDisposition{}, ErrNotExposed
	}
	if _, exists := g.dispositions[userID]; exists {
		return UserDisposition{}, ErrAlreadyClassified
	}
	return g.classifyLocked(userID, kind, targetExperiment, at)
}

// ReclassifyUser changes the disposition after its observation window.
func (g *GrowthCloseoutDisposition) ReclassifyUser(userID string, kind DispositionKind, targetExperiment string, at time.Time) (UserDisposition, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return UserDisposition{}, ErrClosed
	}
	if !validKind(kind) {
		return UserDisposition{}, ErrInvalidDisposition
	}
	if _, exposed := g.variants[userID]; !exposed {
		return UserDisposition{}, ErrNotExposed
	}
	current, exists := g.dispositions[userID]
	if !exists {
		return UserDisposition{}, ErrNotExposed
	}
	if g.locked[userID] {
		return UserDisposition{}, ErrAlreadyClassified
	}
	if at.Before(current.WindowEndsAt) {
		return UserDisposition{}, ErrWindowOpen
	}
	if current.Kind == DispositionMigrate && current.TargetExperiment != "" {
		if g.capacityUsed[current.TargetExperiment] > 0 {
			g.capacityUsed[current.TargetExperiment]--
		}
		if current.Excluded {
			delete(g.exclusions[userID], g.experimentID)
		}
	}
	if kind == DispositionMigrate {
		if targetExperiment == "" {
			return UserDisposition{}, ErrTargetMissing
		}
		if capacity, declared := g.capacities[targetExperiment]; declared && g.capacityUsed[targetExperiment] >= capacity {
			kind = DispositionKeep
			targetExperiment = ""
			g.locked[userID] = true
		} else {
			g.capacityUsed[targetExperiment]++
		}
	}
	current.Kind = kind
	current.TargetExperiment = targetExperiment
	current.Excluded = false
	current.Applied = false
	current.ClassifiedAt = at
	current.WindowEndsAt = at.Add(CloseoutWindow)
	current.ConfigGeneration = g.generations[userID]
	return *current, nil
}

// ApplyDisposition executes the frozen disposition once.
func (g *GrowthCloseoutDisposition) ApplyDisposition(userID string) (UserDisposition, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return UserDisposition{}, ErrClosed
	}
	d, exists := g.dispositions[userID]
	if !exists {
		return UserDisposition{}, ErrNotExposed
	}
	if d.Applied {
		d.ConfigGeneration = g.generations[userID]
		return *d, nil
	}
	switch d.Kind {
	case DispositionRollback:
		g.generations[userID]++
		g.invalidated[userID] = true
	case DispositionMigrate:
		if g.exclusions[userID] == nil {
			g.exclusions[userID] = make(map[string]bool)
		}
		g.exclusions[userID][g.experimentID] = true
		d.Excluded = true
	}
	d.Applied = true
	d.ConfigGeneration = g.generations[userID]
	return *d, nil
}

// CompleteInflight marks the user's inflight requests as finished.
func (g *GrowthCloseoutDisposition) CompleteInflight(userID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.inflight, userID)
	return nil
}

// FinishCloseout makes all configuration read-only.
func (g *GrowthCloseoutDisposition) FinishCloseout(at time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return ErrClosed
	}
	if len(g.inflight) > 0 {
		return ErrInflight
	}
	for _, d := range g.dispositions {
		if at.Before(d.WindowEndsAt) {
			return ErrWindowOpen
		}
	}
	g.closed = true
	return nil
}

// ConfigGeneration returns the current client configuration generation.
func (g *GrowthCloseoutDisposition) ConfigGeneration(userID string) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	generation, ok := g.generations[userID]
	if !ok {
		return 0, ErrNotExposed
	}
	return generation, nil
}

// CheckCache rejects a request carrying a stale configuration generation.
func (g *GrowthCloseoutDisposition) CheckCache(userID string, generation int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	current, ok := g.generations[userID]
	if !ok {
		return ErrNotExposed
	}
	if generation != current {
		return ErrStaleGeneration
	}
	return nil
}

// CrossExperimentExcluded reports whether the user is excluded from an experiment.
func (g *GrowthCloseoutDisposition) CrossExperimentExcluded(userID, experimentID string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.exclusions[userID][experimentID], nil
}

// UserDisposition returns the frozen disposition of one user.
func (g *GrowthCloseoutDisposition) UserDisposition(userID string) (UserDisposition, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	d, exists := g.dispositions[userID]
	if !exists {
		return UserDisposition{}, ErrNotExposed
	}
	d.ConfigGeneration = g.generations[userID]
	return *d, nil
}

// SetTargetCapacity declares the remaining capacity of a migration target.
func (g *GrowthCloseoutDisposition) SetTargetCapacity(experimentID string, capacity int) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return ErrClosed
	}
	g.capacities[experimentID] = capacity
	return nil
}

type closeoutSnapshot struct {
	ExperimentID      string                     `json:"experiment_id"`
	EnrollmentStopped bool                       `json:"enrollment_stopped"`
	Closed            bool                       `json:"closed"`
	Variants          map[string]string          `json:"variants"`
	Inflight          map[string]int             `json:"inflight"`
	Dispositions      map[string]UserDisposition `json:"dispositions"`
	Generations       map[string]int             `json:"generations"`
	Invalidated       map[string]bool            `json:"invalidated"`
	Exclusions        map[string]map[string]bool `json:"exclusions"`
	Capacities        map[string]int             `json:"capacities"`
	CapacityUsed      map[string]int             `json:"capacity_used"`
	Locked            map[string]bool            `json:"locked"`
}

// ExportSnapshot serialises the closeout book for recovery.
func (g *GrowthCloseoutDisposition) ExportSnapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	snap := closeoutSnapshot{
		ExperimentID:      g.experimentID,
		EnrollmentStopped: g.enrollmentStopped,
		Closed:            g.closed,
		Variants:          make(map[string]string, len(g.variants)),
		Inflight:          make(map[string]int, len(g.inflight)),
		Dispositions:      make(map[string]UserDisposition, len(g.dispositions)),
		Generations:       make(map[string]int, len(g.generations)),
		Invalidated:       make(map[string]bool, len(g.invalidated)),
		Exclusions:        make(map[string]map[string]bool, len(g.exclusions)),
		Capacities:        make(map[string]int, len(g.capacities)),
		CapacityUsed:      make(map[string]int, len(g.capacityUsed)),
		Locked:            make(map[string]bool, len(g.locked)),
	}
	for k, v := range g.variants {
		snap.Variants[k] = v
	}
	for k, v := range g.inflight {
		snap.Inflight[k] = v
	}
	for k, v := range g.dispositions {
		snap.Dispositions[k] = *v
	}
	for k, v := range g.generations {
		snap.Generations[k] = v
	}
	for k, v := range g.invalidated {
		snap.Invalidated[k] = v
	}
	for k, v := range g.exclusions {
		set := make(map[string]bool, len(v))
		for experiment, excluded := range v {
			set[experiment] = excluded
		}
		snap.Exclusions[k] = set
	}
	for k, v := range g.capacities {
		snap.Capacities[k] = v
	}
	for k, v := range g.capacityUsed {
		snap.CapacityUsed[k] = v
	}
	for k, v := range g.locked {
		snap.Locked[k] = v
	}
	return json.Marshal(snap)
}

// RestoreSnapshot replaces the closeout book with a snapshot payload.
func (g *GrowthCloseoutDisposition) RestoreSnapshot(data []byte) error {
	var snap closeoutSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.experimentID = snap.ExperimentID
	g.enrollmentStopped = snap.EnrollmentStopped
	g.closed = snap.Closed
	g.variants = snap.Variants
	g.inflight = snap.Inflight
	g.generations = snap.Generations
	g.invalidated = snap.Invalidated
	g.exclusions = snap.Exclusions
	g.capacities = snap.Capacities
	g.capacityUsed = snap.CapacityUsed
	g.locked = snap.Locked
	g.dispositions = make(map[string]*UserDisposition, len(snap.Dispositions))
	for userID, d := range snap.Dispositions {
		disposition := d
		g.dispositions[userID] = &disposition
	}
	if g.variants == nil {
		g.variants = make(map[string]string)
	}
	if g.inflight == nil {
		g.inflight = make(map[string]int)
	}
	if g.generations == nil {
		g.generations = make(map[string]int)
	}
	if g.invalidated == nil {
		g.invalidated = make(map[string]bool)
	}
	if g.exclusions == nil {
		g.exclusions = make(map[string]map[string]bool)
	}
	if g.capacities == nil {
		g.capacities = make(map[string]int)
	}
	if g.capacityUsed == nil {
		g.capacityUsed = make(map[string]int)
	}
	if g.locked == nil {
		g.locked = make(map[string]bool)
	}
	return nil
}
