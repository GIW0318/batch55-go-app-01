package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrNoCandidates         = errors.New("no intent candidates")
	ErrTooManyCandidates    = errors.New("too many clarification candidates")
	ErrClarificationExists  = errors.New("clarification already open for this query")
	ErrClarificationClosed  = errors.New("clarification is already closed")
	ErrClarificationTimeout = errors.New("clarification has timed out")
	ErrSessionNotFound      = errors.New("clarification session not found")
	ErrIntentNotCandidate   = errors.New("intent is not in the candidate set")
	ErrInvalidIntent        = errors.New("invalid intent registration")
	ErrInvalidDevice        = errors.New("invalid device session")
)

const (
	// AmbiguityBand is the fixed score distance that opens a clarification.
	AmbiguityBand = 0.05
	// MaxClarifyCandidates is the hard upper bound of options per clarification.
	MaxClarifyCandidates = 4
	// PinTTLMinutes is the maximum lifetime of a session pin.
	PinTTLMinutes = 30
	// ClarificationTTLMinutes is the lifetime of one pending clarification.
	ClarificationTTLMinutes = 5
	// BroadIntentID is the fallback intent when a clarification times out.
	BroadIntentID = "intent:__broad__"
)

// IntentCandidate is one recalled intent with its score and category set.
type IntentCandidate struct {
	IntentID   string
	Score      float64
	Categories []string
}

// IntentDecision is the arbitration result of one query.
type IntentDecision int

const (
	DecisionDirect IntentDecision = iota
	DecisionClarify
	DecisionBroadFallback
)

// ClarificationState is the lifecycle state of one clarification session.
type ClarificationState int

const (
	ClarificationPending ClarificationState = iota
	ClarificationChosen
	ClarificationTimedOut
	ClarificationCancelled
)

// IntentResult is the resolved decision for one query.
type IntentResult struct {
	Query      string
	Decision   IntentDecision
	IntentID   string
	SessionID  string
	Candidates []IntentCandidate
	Pinned     bool
}

// ClarificationSession is one pending clarification of a query.
type ClarificationSession struct {
	ID           string
	DeviceID     string
	Query        string
	State        ClarificationState
	Candidates   []IntentCandidate
	ChosenIntent string
	ExpiresAt    time.Time
	Pinned       bool
}

// Explanation describes why a clarification was opened.
type Explanation struct {
	TopIntent        string
	SecondIntent     string
	TopScore         float64
	SecondScore      float64
	Band             float64
	TopCategories    []string
	SecondCategories []string
}

// RecommendIntentClarification owns intent arbitration, clarification
// sessions and session pins.
type RecommendIntentClarification struct {
	intents map[string][]string
}

// NewRecommendIntentClarification creates an empty arbitration registry.
func NewRecommendIntentClarification() *RecommendIntentClarification {
	return &RecommendIntentClarification{}
}

// RegisterIntent registers an intent and its category set.
func (r *RecommendIntentClarification) RegisterIntent(intentID string, categories []string) error {
	return errNotImplemented
}

// ShouldClarify reports whether the two best candidates need clarification.
func (r *RecommendIntentClarification) ShouldClarify(candidates []IntentCandidate) bool {
	return false
}

// ResolveIntent returns the decision for one query.
func (r *RecommendIntentClarification) ResolveIntent(deviceID, query string, candidates []IntentCandidate, at time.Time) (IntentResult, error) {
	return IntentResult{}, errNotImplemented
}

// OpenClarification opens one bounded clarification session.
func (r *RecommendIntentClarification) OpenClarification(deviceID, query string, candidates []IntentCandidate, at time.Time) (ClarificationSession, error) {
	return ClarificationSession{}, errNotImplemented
}

// ChooseIntent records the user's selection and pins it to the session.
func (r *RecommendIntentClarification) ChooseIntent(sessionID, intentID string, at time.Time) error {
	return errNotImplemented
}

// PinForSession writes a bounded pin for one device session.
func (r *RecommendIntentClarification) PinForSession(deviceID, intentID, query string, at time.Time) error {
	return errNotImplemented
}

// ExpirePin drops an expired pin of one device session.
func (r *RecommendIntentClarification) ExpirePin(deviceID string, at time.Time) error {
	return errNotImplemented
}

// PinnedIntent returns the active pin of one device session.
func (r *RecommendIntentClarification) PinnedIntent(deviceID string, at time.Time) (string, bool, error) {
	return "", false, errNotImplemented
}

// SessionState returns the lifecycle state of one clarification session.
func (r *RecommendIntentClarification) SessionState(sessionID string) (ClarificationState, error) {
	return ClarificationPending, errNotImplemented
}

// Candidates returns the bounded option list of one clarification session.
func (r *RecommendIntentClarification) Candidates(sessionID string) []IntentCandidate {
	return nil
}

// CancelClarification cancels a pending clarification session.
func (r *RecommendIntentClarification) CancelClarification(sessionID string) error {
	return errNotImplemented
}

// ExplainChoice returns the score and category difference that triggered a
// clarification.
func (r *RecommendIntentClarification) ExplainChoice(sessionID string) (Explanation, error) {
	return Explanation{}, errNotImplemented
}
