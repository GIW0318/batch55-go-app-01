package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	cfg GateConfig
	now time.Time
}

// NewRecommendExplanationFingerprintGate builds an empty module with the given limits.
func NewRecommendExplanationFingerprintGate(cfg GateConfig) *RecommendExplanationFingerprintGate {
	return &RecommendExplanationFingerprintGate{cfg: cfg}
}

// Config returns the limits the module was built with.
func (g *RecommendExplanationFingerprintGate) Config() GateConfig {
	return g.cfg
}

// SetNow moves the module clock used by observations and publications.
func (g *RecommendExplanationFingerprintGate) SetNow(now time.Time) {
	g.now = now
}

// ValueFingerprint returns the stable fingerprint of one canonical signal value.
func (g *RecommendExplanationFingerprintGate) ValueFingerprint(canonicalValue string) string {
	return ""
}

// ObserveSignal records the current canonical value of one signal.
func (g *RecommendExplanationFingerprintGate) ObserveSignal(obs SignalObservation) (Signal, error) {
	return Signal{}, errNotImplemented
}

// QuerySignal returns one current signal.
func (g *RecommendExplanationFingerprintGate) QuerySignal(objectID, signalKey string) (Signal, bool) {
	return Signal{}, false
}

// SetBlockedType blocks or unblocks one signal type for one user.
func (g *RecommendExplanationFingerprintGate) SetBlockedType(userID, signalType string, blocked bool) error {
	return errNotImplemented
}

// BlockedTypes returns the sorted blocked signal types of one user.
func (g *RecommendExplanationFingerprintGate) BlockedTypes(userID string) []string {
	return nil
}

// PublishExplanation creates the single published package of an object and request.
func (g *RecommendExplanationFingerprintGate) PublishExplanation(draft ExplanationDraft) (ExplanationPackage, error) {
	return ExplanationPackage{}, errNotImplemented
}

// ReadExplanation filters blocked and permanently expired reasons at read time.
func (g *RecommendExplanationFingerprintGate) ReadExplanation(userID, objectID, requestID string) (ExplanationView, error) {
	return ExplanationView{}, errNotImplemented
}

// QueryPackage returns the current package of one object and request.
func (g *RecommendExplanationFingerprintGate) QueryPackage(objectID, requestID string) (ExplanationPackage, bool) {
	return ExplanationPackage{}, false
}

// PackageByID returns one retained package by its identifier.
func (g *RecommendExplanationFingerprintGate) PackageByID(packageID string) (ExplanationPackage, bool) {
	return ExplanationPackage{}, false
}

// PackageStatus returns expiration counts of one package.
func (g *RecommendExplanationFingerprintGate) PackageStatus(objectID, requestID string) (ExplanationStatus, bool) {
	return ExplanationStatus{}, false
}

// ExpiredReasonKeys returns the permanently expired reason keys of one package.
func (g *RecommendExplanationFingerprintGate) ExpiredReasonKeys(objectID, requestID string) []string {
	return nil
}

// Snapshot serialises signals, blocked types, packages and expiry marks.
func (g *RecommendExplanationFingerprintGate) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (g *RecommendExplanationFingerprintGate) Restore(data []byte) error {
	return errNotImplemented
}
