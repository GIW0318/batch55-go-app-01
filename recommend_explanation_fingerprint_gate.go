package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidObject       = errors.New("invalid explanation object")
	ErrInvalidSignal       = errors.New("invalid signal observation")
	ErrSignalNotFound      = errors.New("signal not found")
	ErrSignalLimit         = errors.New("signal limit reached")
	ErrInvalidUser         = errors.New("invalid user")
	ErrInvalidDraft        = errors.New("invalid explanation draft")
	ErrDuplicateReason     = errors.New("duplicate reason signal")
	ErrNoVisibleReasons    = errors.New("no visible reasons after filtering")
	ErrPackageNotExhausted = errors.New("published package still has valid reasons")
	ErrPackageNotFound     = errors.New("explanation package not found")
	ErrBadSnapshot         = errors.New("malformed explanation snapshot")
)

// Explanation package states.
const (
	PackagePublished  = "published"
	PackageExhausted  = "exhausted"
	PackageSuperseded = "superseded"
)

const snapshotVersion = 1

type packageKey struct {
	objectID  string
	requestID string
}

// GateConfig carries the hard limits of the module.
type GateConfig struct {
	MaxSignalsPerObject  int
	MinReasonsPerPackage int
	MaxReasonsPerPackage int
}

// SignalObservation is one canonical signal value seen for an object.
type SignalObservation struct {
	ObjectID       string
	SignalKey      string
	SignalType     string
	CanonicalValue string
}

// Signal is the current canonical value and value fingerprint of one signal.
type Signal struct {
	ObjectID       string
	SignalKey      string
	SignalType     string
	CanonicalValue string
	Fingerprint    string
	ObservedAt     time.Time
}

// ReasonItem is one reason draft bound to one signal key.
type ReasonItem struct {
	SignalKey  string
	SignalType string
	Text       string
}

// ExplanationDraft is a request to publish one explanation package.
type ExplanationDraft struct {
	ObjectID  string
	RequestID string
	UserID    string
	Reasons   []ReasonItem
}

// ReasonSnapshot is the immutable reason copy stored inside a package.
type ReasonSnapshot struct {
	SignalKey     string
	SignalType    string
	Text          string
	ObservedValue string
	Fingerprint   string
	ObservedAt    time.Time
}

// ExplanationPackage is one immutable published explanation package.
type ExplanationPackage struct {
	PackageID   string
	ObjectID    string
	RequestID   string
	UserID      string
	State       string
	PublishedAt time.Time
	Reasons     []ReasonSnapshot
}

// ReasonView is one reason visible to a reader.
type ReasonView struct {
	SignalKey  string
	SignalType string
	Text       string
}

// ExplanationView is the filtered read result of one package.
type ExplanationView struct {
	PackageID     string
	ObjectID      string
	RequestID     string
	Items         []ReasonView
	FilteredCount int
	BlockedCount  int
	ExpiredCount  int
	Empty         bool
}

// ExplanationStatus is the expiration bookkeeping of one package.
type ExplanationStatus struct {
	PackageID  string
	Total      int
	Expired    int
	AllExpired bool
	State      string
}

// RecommendExplanationFingerprintGate owns signals, packages and expiry marks.
type RecommendExplanationFingerprintGate struct {
	mu             sync.RWMutex
	cfg            GateConfig
	now            time.Time
	signals        map[string]map[string]Signal
	blocked        map[string]map[string]bool
	packages       map[packageKey]ExplanationPackage
	packagesByID   map[string]ExplanationPackage
	expired        map[string]map[string]bool
	nextPackageSeq uint64
}

type gateSnapshot struct {
	Version             int                  `json:"version"`
	Signals             []Signal             `json:"signals"`
	BlockedTypes        map[string][]string  `json:"blocked_types"`
	Packages            []ExplanationPackage `json:"packages"`
	ExpiredReasonKeys   map[string][]string  `json:"expired_reason_keys"`
	NextPackageSequence uint64               `json:"next_package_sequence"`
	Checksum            string               `json:"checksum"`
}

// NewRecommendExplanationFingerprintGate builds an empty module with the given limits.
func NewRecommendExplanationFingerprintGate(cfg GateConfig) *RecommendExplanationFingerprintGate {
	return &RecommendExplanationFingerprintGate{
		cfg:          normalizeGateConfig(cfg),
		now:          time.Now(),
		signals:      make(map[string]map[string]Signal),
		blocked:      make(map[string]map[string]bool),
		packages:     make(map[packageKey]ExplanationPackage),
		packagesByID: make(map[string]ExplanationPackage),
		expired:      make(map[string]map[string]bool),
	}
}

func normalizeGateConfig(cfg GateConfig) GateConfig {
	if cfg.MaxSignalsPerObject <= 0 {
		cfg.MaxSignalsPerObject = 64
	}
	if cfg.MinReasonsPerPackage <= 0 {
		cfg.MinReasonsPerPackage = 1
	}
	if cfg.MinReasonsPerPackage > 5 {
		cfg.MinReasonsPerPackage = 5
	}
	if cfg.MaxReasonsPerPackage <= 0 || cfg.MaxReasonsPerPackage > 5 {
		cfg.MaxReasonsPerPackage = 5
	}
	if cfg.MaxReasonsPerPackage < cfg.MinReasonsPerPackage {
		cfg.MaxReasonsPerPackage = cfg.MinReasonsPerPackage
	}
	return cfg
}

// Config returns the limits the module was built with.
func (g *RecommendExplanationFingerprintGate) Config() GateConfig {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.cfg
}

// SetNow moves the module clock used by observations and publications.
func (g *RecommendExplanationFingerprintGate) SetNow(now time.Time) {
	g.mu.Lock()
	g.now = now
	g.mu.Unlock()
}

// ValueFingerprint returns the stable fingerprint of one canonical signal value.
func (g *RecommendExplanationFingerprintGate) ValueFingerprint(canonicalValue string) string {
	sum := sha256.Sum256([]byte(canonicalValue))
	return hex.EncodeToString(sum[:])
}

// ObserveSignal records the current canonical value of one signal.
func (g *RecommendExplanationFingerprintGate) ObserveSignal(obs SignalObservation) (Signal, error) {
	if blank(obs.ObjectID) || blank(obs.SignalKey) || blank(obs.SignalType) || blank(obs.CanonicalValue) {
		return Signal{}, ErrInvalidSignal
	}

	fingerprint := g.ValueFingerprint(obs.CanonicalValue)

	g.mu.Lock()
	defer g.mu.Unlock()

	objectSignals := g.signals[obs.ObjectID]
	if objectSignals == nil {
		objectSignals = make(map[string]Signal)
		g.signals[obs.ObjectID] = objectSignals
	}

	if current, ok := objectSignals[obs.SignalKey]; ok {
		current.CanonicalValue = obs.CanonicalValue
		current.Fingerprint = fingerprint
		current.ObservedAt = g.now
		objectSignals[obs.SignalKey] = current
		return current, nil
	}

	if len(objectSignals) >= g.cfg.MaxSignalsPerObject {
		return Signal{}, ErrSignalLimit
	}

	current := Signal{
		ObjectID:       obs.ObjectID,
		SignalKey:      obs.SignalKey,
		SignalType:     obs.SignalType,
		CanonicalValue: obs.CanonicalValue,
		Fingerprint:    fingerprint,
		ObservedAt:     g.now,
	}
	objectSignals[obs.SignalKey] = current
	return current, nil
}

// QuerySignal returns one current signal.
func (g *RecommendExplanationFingerprintGate) QuerySignal(objectID, signalKey string) (Signal, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	objectSignals := g.signals[objectID]
	if objectSignals == nil {
		return Signal{}, false
	}
	signal, ok := objectSignals[signalKey]
	return signal, ok
}

// SetBlockedType blocks or unblocks one signal type for one user.
func (g *RecommendExplanationFingerprintGate) SetBlockedType(userID, signalType string, blocked bool) error {
	if blank(userID) {
		return ErrInvalidUser
	}
	if blank(signalType) {
		return ErrInvalidSignal
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if blocked {
		userBlocks := g.blocked[userID]
		if userBlocks == nil {
			userBlocks = make(map[string]bool)
			g.blocked[userID] = userBlocks
		}
		userBlocks[signalType] = true
		return nil
	}

	userBlocks := g.blocked[userID]
	delete(userBlocks, signalType)
	if len(userBlocks) == 0 {
		delete(g.blocked, userID)
	}
	return nil
}

// BlockedTypes returns the sorted blocked signal types of one user.
func (g *RecommendExplanationFingerprintGate) BlockedTypes(userID string) []string {
	g.mu.RLock()
	defer g.mu.RUnlock()

	userBlocks := g.blocked[userID]
	result := make([]string, 0, len(userBlocks))
	for signalType := range userBlocks {
		result = append(result, signalType)
	}
	sort.Strings(result)
	return result
}

// PublishExplanation creates the single published package of an object and request.
func (g *RecommendExplanationFingerprintGate) PublishExplanation(draft ExplanationDraft) (ExplanationPackage, error) {
	if blank(draft.ObjectID) {
		return ExplanationPackage{}, ErrInvalidObject
	}
	if blank(draft.RequestID) {
		return ExplanationPackage{}, ErrInvalidDraft
	}
	if blank(draft.UserID) {
		return ExplanationPackage{}, ErrInvalidUser
	}

	cfg := g.Config()
	if len(draft.Reasons) < cfg.MinReasonsPerPackage || len(draft.Reasons) > cfg.MaxReasonsPerPackage {
		return ExplanationPackage{}, ErrInvalidDraft
	}

	seenKeys := make(map[string]bool, len(draft.Reasons))
	for _, item := range draft.Reasons {
		if blank(item.SignalKey) {
			return ExplanationPackage{}, ErrInvalidDraft
		}
		if seenKeys[item.SignalKey] {
			return ExplanationPackage{}, ErrDuplicateReason
		}
		seenKeys[item.SignalKey] = true
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	key := packageKey{objectID: draft.ObjectID, requestID: draft.RequestID}
	if current, ok := g.packages[key]; ok && !g.allExpiredLocked(current) {
		return ExplanationPackage{}, ErrPackageNotExhausted
	}

	objectSignals := g.signals[draft.ObjectID]
	userBlocks := g.blocked[draft.UserID]
	reasons := make([]ReasonSnapshot, 0, len(draft.Reasons))
	for _, item := range draft.Reasons {
		signal, ok := objectSignals[item.SignalKey]
		if !ok {
			return ExplanationPackage{}, ErrSignalNotFound
		}
		if item.SignalType != signal.SignalType {
			return ExplanationPackage{}, ErrInvalidDraft
		}
		if userBlocks[signal.SignalType] {
			continue
		}
		reasons = append(reasons, ReasonSnapshot{
			SignalKey:     signal.SignalKey,
			SignalType:    signal.SignalType,
			Text:          item.Text,
			ObservedValue: signal.CanonicalValue,
			Fingerprint:   signal.Fingerprint,
			ObservedAt:    signal.ObservedAt,
		})
	}
	if len(reasons) == 0 {
		return ExplanationPackage{}, ErrNoVisibleReasons
	}

	if previous, ok := g.packages[key]; ok {
		previous.State = PackageSuperseded
		g.packagesByID[previous.PackageID] = clonePackage(previous)
	}

	g.nextPackageSeq++
	pkg := ExplanationPackage{
		PackageID:   fmt.Sprintf("pkg-%d", g.nextPackageSeq),
		ObjectID:    draft.ObjectID,
		RequestID:   draft.RequestID,
		UserID:      draft.UserID,
		State:       PackagePublished,
		PublishedAt: g.now,
		Reasons:     reasons,
	}
	g.packages[key] = clonePackage(pkg)
	g.packagesByID[pkg.PackageID] = clonePackage(pkg)
	return pkg, nil
}

// ReadExplanation filters blocked and permanently expired reasons at read time.
func (g *RecommendExplanationFingerprintGate) ReadExplanation(userID, objectID, requestID string) (ExplanationView, error) {
	if blank(userID) {
		return ExplanationView{}, ErrInvalidUser
	}
	if blank(objectID) {
		return ExplanationView{}, ErrInvalidObject
	}
	if blank(requestID) {
		return ExplanationView{}, ErrInvalidDraft
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	key := packageKey{objectID: objectID, requestID: requestID}
	pkg, ok := g.packages[key]
	if !ok {
		return ExplanationView{}, ErrPackageNotFound
	}

	userBlocks := g.blocked[userID]
	expired := g.expired[pkg.PackageID]
	if expired == nil {
		expired = make(map[string]bool)
		g.expired[pkg.PackageID] = expired
	}

	view := ExplanationView{
		PackageID: pkg.PackageID,
		ObjectID:  pkg.ObjectID,
		RequestID: pkg.RequestID,
		Items:     make([]ReasonView, 0, len(pkg.Reasons)),
	}
	objectSignals := g.signals[objectID]
	for _, item := range pkg.Reasons {
		if expired[item.SignalKey] {
			view.FilteredCount++
			view.ExpiredCount++
			continue
		}
		if userBlocks[item.SignalType] {
			view.FilteredCount++
			view.BlockedCount++
			continue
		}

		signal, found := objectSignals[item.SignalKey]
		if !found || g.ValueFingerprint(signal.CanonicalValue) != item.Fingerprint {
			expired[item.SignalKey] = true
			view.FilteredCount++
			view.ExpiredCount++
			continue
		}

		view.Items = append(view.Items, ReasonView{
			SignalKey:  item.SignalKey,
			SignalType: item.SignalType,
			Text:       item.Text,
		})
	}
	view.Empty = len(view.Items) == 0

	if g.allExpiredLocked(pkg) && pkg.State != PackageSuperseded {
		pkg.State = PackageExhausted
		g.packages[key] = clonePackage(pkg)
		g.packagesByID[pkg.PackageID] = clonePackage(pkg)
	}
	return view, nil
}

// QueryPackage returns the current package of one object and request.
func (g *RecommendExplanationFingerprintGate) QueryPackage(objectID, requestID string) (ExplanationPackage, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	pkg, ok := g.packages[packageKey{objectID: objectID, requestID: requestID}]
	if !ok {
		return ExplanationPackage{}, false
	}
	return clonePackage(pkg), true
}

// PackageByID returns one retained package by its identifier.
func (g *RecommendExplanationFingerprintGate) PackageByID(packageID string) (ExplanationPackage, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	pkg, ok := g.packagesByID[packageID]
	if !ok {
		return ExplanationPackage{}, false
	}
	return clonePackage(pkg), true
}

// PackageStatus returns expiration counts of one package.
func (g *RecommendExplanationFingerprintGate) PackageStatus(objectID, requestID string) (ExplanationStatus, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	pkg, ok := g.packages[packageKey{objectID: objectID, requestID: requestID}]
	if !ok {
		return ExplanationStatus{}, false
	}

	expiredCount := g.expiredCountLocked(pkg)
	status := ExplanationStatus{
		PackageID:  pkg.PackageID,
		Total:      len(pkg.Reasons),
		Expired:    expiredCount,
		AllExpired: len(pkg.Reasons) > 0 && expiredCount == len(pkg.Reasons),
		State:      pkg.State,
	}
	if status.AllExpired && status.State != PackageSuperseded {
		status.State = PackageExhausted
	}
	return status, true
}

// ExpiredReasonKeys returns the permanently expired reason keys of one package.
func (g *RecommendExplanationFingerprintGate) ExpiredReasonKeys(objectID, requestID string) []string {
	g.mu.RLock()
	defer g.mu.RUnlock()

	pkg, ok := g.packages[packageKey{objectID: objectID, requestID: requestID}]
	if !ok {
		return []string{}
	}
	expired := g.expired[pkg.PackageID]
	result := make([]string, 0, len(expired))
	for signalKey := range expired {
		result = append(result, signalKey)
	}
	sort.Strings(result)
	return result
}

// Snapshot serialises signals, blocked types, packages and expiry marks.
func (g *RecommendExplanationFingerprintGate) Snapshot() ([]byte, error) {
	g.mu.RLock()

	snapshot := gateSnapshot{
		Version:             snapshotVersion,
		Signals:             make([]Signal, 0),
		BlockedTypes:        make(map[string][]string),
		Packages:            make([]ExplanationPackage, 0),
		ExpiredReasonKeys:   make(map[string][]string),
		NextPackageSequence: g.nextPackageSeq,
	}

	objectIDs := make([]string, 0, len(g.signals))
	for objectID := range g.signals {
		objectIDs = append(objectIDs, objectID)
	}
	sort.Strings(objectIDs)
	for _, objectID := range objectIDs {
		signalKeys := make([]string, 0, len(g.signals[objectID]))
		for signalKey := range g.signals[objectID] {
			signalKeys = append(signalKeys, signalKey)
		}
		sort.Strings(signalKeys)
		for _, signalKey := range signalKeys {
			snapshot.Signals = append(snapshot.Signals, g.signals[objectID][signalKey])
		}
	}

	for userID, userBlocks := range g.blocked {
		types := make([]string, 0, len(userBlocks))
		for signalType := range userBlocks {
			types = append(types, signalType)
		}
		sort.Strings(types)
		snapshot.BlockedTypes[userID] = types
	}

	packageIDs := make([]string, 0, len(g.packagesByID))
	for packageID := range g.packagesByID {
		packageIDs = append(packageIDs, packageID)
	}
	sort.Strings(packageIDs)
	for _, packageID := range packageIDs {
		snapshot.Packages = append(snapshot.Packages, clonePackage(g.packagesByID[packageID]))
	}

	for packageID, keys := range g.expired {
		if len(keys) == 0 {
			continue
		}
		expiredKeys := make([]string, 0, len(keys))
		for signalKey := range keys {
			expiredKeys = append(expiredKeys, signalKey)
		}
		sort.Strings(expiredKeys)
		snapshot.ExpiredReasonKeys[packageID] = expiredKeys
	}

	g.mu.RUnlock()

	snapshot.Checksum = ""
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	snapshot.Checksum = snapshotDigest(payload)
	return json.Marshal(snapshot)
}

// Restore replaces the module content with a snapshot payload.
func (g *RecommendExplanationFingerprintGate) Restore(data []byte) error {
	var snapshot gateSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != snapshotVersion ||
		snapshot.Signals == nil ||
		snapshot.BlockedTypes == nil ||
		snapshot.Packages == nil ||
		snapshot.ExpiredReasonKeys == nil {
		return ErrBadSnapshot
	}
	checksum := snapshot.Checksum
	snapshot.Checksum = ""
	payload, err := json.Marshal(snapshot)
	if err != nil || checksum != snapshotDigest(payload) {
		return ErrBadSnapshot
	}

	cfg := g.Config()
	signals := make(map[string]map[string]Signal)
	for _, signal := range snapshot.Signals {
		if blank(signal.ObjectID) || blank(signal.SignalKey) || blank(signal.SignalType) ||
			blank(signal.CanonicalValue) || blank(signal.Fingerprint) ||
			signal.Fingerprint != g.ValueFingerprint(signal.CanonicalValue) {
			return ErrBadSnapshot
		}
		objectSignals := signals[signal.ObjectID]
		if objectSignals == nil {
			objectSignals = make(map[string]Signal)
			signals[signal.ObjectID] = objectSignals
		}
		if _, exists := objectSignals[signal.SignalKey]; exists {
			return ErrBadSnapshot
		}
		objectSignals[signal.SignalKey] = signal
		if len(objectSignals) > cfg.MaxSignalsPerObject {
			return ErrBadSnapshot
		}
	}

	blocked := make(map[string]map[string]bool)
	for userID, types := range snapshot.BlockedTypes {
		if blank(userID) {
			return ErrBadSnapshot
		}
		userBlocks := make(map[string]bool)
		for _, signalType := range types {
			if blank(signalType) {
				return ErrBadSnapshot
			}
			userBlocks[signalType] = true
		}
		blocked[userID] = userBlocks
	}

	packages := make(map[packageKey]ExplanationPackage)
	packagesByID := make(map[string]ExplanationPackage)
	for _, pkg := range snapshot.Packages {
		if blank(pkg.PackageID) || blank(pkg.ObjectID) || blank(pkg.RequestID) || blank(pkg.UserID) {
			return ErrBadSnapshot
		}
		if pkg.State != PackagePublished && pkg.State != PackageExhausted && pkg.State != PackageSuperseded {
			return ErrBadSnapshot
		}
		if len(pkg.Reasons) < 1 || len(pkg.Reasons) > cfg.MaxReasonsPerPackage {
			return ErrBadSnapshot
		}
		if _, exists := packagesByID[pkg.PackageID]; exists {
			return ErrBadSnapshot
		}
		seenKeys := make(map[string]bool, len(pkg.Reasons))
		for _, item := range pkg.Reasons {
			if blank(item.SignalKey) || blank(item.SignalType) || blank(item.ObservedValue) || blank(item.Fingerprint) {
				return ErrBadSnapshot
			}
			if seenKeys[item.SignalKey] {
				return ErrBadSnapshot
			}
			seenKeys[item.SignalKey] = true
		}

		pkgCopy := clonePackage(pkg)
		packagesByID[pkg.PackageID] = pkgCopy
		if pkg.State != PackageSuperseded {
			key := packageKey{objectID: pkg.ObjectID, requestID: pkg.RequestID}
			if _, exists := packages[key]; exists {
				return ErrBadSnapshot
			}
			packages[key] = pkgCopy
		}
	}
	if len(packages) > 0 && snapshot.NextPackageSequence == 0 {
		return ErrBadSnapshot
	}

	expired := make(map[string]map[string]bool)
	for packageID, signalKeys := range snapshot.ExpiredReasonKeys {
		pkg, ok := packagesByID[packageID]
		if !ok {
			return ErrBadSnapshot
		}
		knownKeys := make(map[string]bool, len(pkg.Reasons))
		for _, item := range pkg.Reasons {
			knownKeys[item.SignalKey] = true
		}
		expiredKeys := make(map[string]bool)
		for _, signalKey := range signalKeys {
			if !knownKeys[signalKey] {
				return ErrBadSnapshot
			}
			expiredKeys[signalKey] = true
		}
		expired[packageID] = expiredKeys
	}

	for key, pkg := range packages {
		expiredCount := len(expired[pkg.PackageID])
		if expiredCount == len(pkg.Reasons) {
			pkg.State = PackageExhausted
		} else if pkg.State == PackageExhausted {
			pkg.State = PackagePublished
		}
		packages[key] = pkg
		packagesByID[pkg.PackageID] = pkg
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.signals = signals
	g.blocked = blocked
	g.packages = packages
	g.packagesByID = packagesByID
	g.expired = expired
	g.nextPackageSeq = snapshot.NextPackageSequence
	return nil
}

func blank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func clonePackage(pkg ExplanationPackage) ExplanationPackage {
	clone := pkg
	clone.Reasons = append([]ReasonSnapshot(nil), pkg.Reasons...)
	return clone
}

func snapshotDigest(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func (g *RecommendExplanationFingerprintGate) expiredCountLocked(pkg ExplanationPackage) int {
	expired := g.expired[pkg.PackageID]
	count := 0
	for _, item := range pkg.Reasons {
		if expired[item.SignalKey] {
			count++
		}
	}
	return count
}

func (g *RecommendExplanationFingerprintGate) allExpiredLocked(pkg ExplanationPackage) bool {
	if len(pkg.Reasons) == 0 {
		return false
	}
	expired := g.expired[pkg.PackageID]
	for _, item := range pkg.Reasons {
		if !expired[item.SignalKey] {
			return false
		}
	}
	return true
}
