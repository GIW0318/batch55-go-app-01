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
	ErrNoCandidates         = errors.New("no intent candidates")
	ErrTooManyCandidates    = errors.New("too many clarification candidates")
	ErrClarificationExists  = errors.New("clarification already open for this query")
	ErrClarificationClosed  = errors.New("clarification is already closed")
	ErrClarificationTimeout = errors.New("clarification has timed out")
	ErrSessionNotFound      = errors.New("clarification session not found")
	ErrIntentNotCandidate   = errors.New("intent is not in the candidate set")
	ErrInvalidIntent        = errors.New("invalid intent registration")
	ErrInvalidDevice        = errors.New("invalid device session")
	ErrNotAmbiguous         = errors.New("clarification is not needed")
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

type querySessionKey struct {
	deviceID string
	query    string
}

type clarificationRecord struct {
	session     ClarificationSession
	explanation Explanation
}

type pinRecord struct {
	sessionID string
	query     string
	intentID  string
	expiresAt time.Time
}

// RecommendIntentClarification owns intent arbitration, clarification
// sessions and session pins.
type RecommendIntentClarification struct {
	mu             sync.Mutex
	intents        map[string][]string
	sessions       map[string]*clarificationRecord
	querySessions  map[querySessionKey]string
	pins           map[string]pinRecord
	nextSessionSeq uint64
}

// NewRecommendIntentClarification creates an empty arbitration registry.
func NewRecommendIntentClarification() *RecommendIntentClarification {
	return &RecommendIntentClarification{
		intents:       make(map[string][]string),
		sessions:      make(map[string]*clarificationRecord),
		querySessions: make(map[querySessionKey]string),
		pins:          make(map[string]pinRecord),
	}
}

func (r *RecommendIntentClarification) initLocked() {
	if r.intents == nil {
		r.intents = make(map[string][]string)
	}
	if r.sessions == nil {
		r.sessions = make(map[string]*clarificationRecord)
	}
	if r.querySessions == nil {
		r.querySessions = make(map[querySessionKey]string)
	}
	if r.pins == nil {
		r.pins = make(map[string]pinRecord)
	}
}

// RegisterIntent registers an intent and its category set.
func (r *RecommendIntentClarification) RegisterIntent(intentID string, categories []string) error {
	if strings.TrimSpace(intentID) == "" || len(categories) == 0 {
		return ErrInvalidIntent
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	normalized := cloneCategories(categories)
	if len(categorySet(normalized)) == 0 {
		return ErrInvalidIntent
	}
	r.intents[intentID] = normalized
	return nil
}

// ShouldClarify reports whether the two best candidates need clarification.
func (r *RecommendIntentClarification) ShouldClarify(candidates []IntentCandidate) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	normalized := r.normalizeCandidatesLocked(candidates)
	return shouldClarifyNormalized(normalized)
}

// ResolveIntent returns the decision for one query.
func (r *RecommendIntentClarification) ResolveIntent(deviceID, query string, candidates []IntentCandidate, at time.Time) (IntentResult, error) {
	if strings.TrimSpace(deviceID) == "" {
		return IntentResult{}, ErrInvalidDevice
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	r.prepareQueryLocked(deviceID, query, at)

	if pin, ok := r.activePinLocked(deviceID, query, at); ok {
		return IntentResult{
			Query:     query,
			Decision:  DecisionDirect,
			IntentID:  pin.intentID,
			SessionID: pin.sessionID,
			Pinned:    true,
		}, nil
	}

	key := querySessionKey{deviceID: deviceID, query: query}
	if sessionID, ok := r.querySessions[key]; ok {
		if rec, exists := r.sessions[sessionID]; exists {
			switch rec.session.State {
			case ClarificationPending:
				if !at.Before(rec.session.ExpiresAt) {
					r.finalizeTimeoutLocked(rec)
					return broadFallbackResult(rec), nil
				}
				return IntentResult{
					Query:      query,
					Decision:   DecisionClarify,
					SessionID:  rec.session.ID,
					Candidates: cloneCandidates(rec.session.Candidates),
				}, nil
			case ClarificationTimedOut:
				return broadFallbackResult(rec), nil
			case ClarificationChosen:
				return r.directResultLocked(query, candidates)
			case ClarificationCancelled:
				return r.directResultLocked(query, candidates)
			}
		}
	}

	if hasInvalidIntentCandidate(candidates) {
		return IntentResult{}, ErrInvalidIntent
	}

	normalized := r.normalizeCandidatesLocked(candidates)
	if len(normalized) == 0 {
		return IntentResult{}, ErrNoCandidates
	}
	if shouldClarifyNormalized(normalized) {
		rec := r.newSessionLocked(deviceID, query, normalized, at)
		return IntentResult{
			Query:      query,
			Decision:   DecisionClarify,
			SessionID:  rec.session.ID,
			Candidates: cloneCandidates(rec.session.Candidates),
		}, nil
	}

	return IntentResult{
		Query:    query,
		Decision: DecisionDirect,
		IntentID: normalized[0].IntentID,
	}, nil
}

// OpenClarification opens one bounded clarification session.
func (r *RecommendIntentClarification) OpenClarification(deviceID, query string, candidates []IntentCandidate, at time.Time) (ClarificationSession, error) {
	if strings.TrimSpace(deviceID) == "" {
		return ClarificationSession{}, ErrInvalidDevice
	}
	if hasInvalidIntentCandidate(candidates) {
		return ClarificationSession{}, ErrInvalidIntent
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	r.prepareQueryLocked(deviceID, query, at)

	key := querySessionKey{deviceID: deviceID, query: query}
	if sessionID, ok := r.querySessions[key]; ok {
		if rec, exists := r.sessions[sessionID]; exists {
			switch rec.session.State {
			case ClarificationPending:
				if !at.Before(rec.session.ExpiresAt) {
					r.finalizeTimeoutLocked(rec)
					return cloneSession(rec.session), ErrClarificationTimeout
				}
				return cloneSession(rec.session), ErrClarificationExists
			case ClarificationTimedOut:
				return cloneSession(rec.session), ErrClarificationTimeout
			default:
				return cloneSession(rec.session), ErrClarificationClosed
			}
		}
	}

	normalized := r.normalizeCandidatesLocked(candidates)
	if len(normalized) == 0 {
		return ClarificationSession{}, ErrNoCandidates
	}

	rec := r.newSessionLocked(deviceID, query, normalized, at)
	return cloneSession(rec.session), nil
}

// ChooseIntent records the user's selection and pins it to the session.
func (r *RecommendIntentClarification) ChooseIntent(sessionID, intentID string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	rec, ok := r.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}

	switch rec.session.State {
	case ClarificationPending:
		if !at.Before(rec.session.ExpiresAt) {
			r.finalizeTimeoutLocked(rec)
			return ErrClarificationTimeout
		}
	case ClarificationTimedOut:
		return ErrClarificationTimeout
	default:
		return ErrClarificationClosed
	}

	if !isSessionCandidate(rec, intentID) {
		return ErrIntentNotCandidate
	}

	rec.session.State = ClarificationChosen
	rec.session.ChosenIntent = intentID
	rec.session.Pinned = true
	r.pins[rec.session.DeviceID] = pinRecord{
		sessionID: rec.session.ID,
		query:     rec.session.Query,
		intentID:  intentID,
		expiresAt: at.Add(PinTTLMinutes * time.Minute),
	}
	return nil
}

// PinForSession writes a bounded pin for one device session.
func (r *RecommendIntentClarification) PinForSession(deviceID, intentID, query string, at time.Time) error {
	if strings.TrimSpace(deviceID) == "" {
		return ErrInvalidDevice
	}
	if strings.TrimSpace(intentID) == "" {
		return ErrInvalidIntent
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	sessionID := ""
	key := querySessionKey{deviceID: deviceID, query: query}
	if id, ok := r.querySessions[key]; ok {
		if rec, exists := r.sessions[id]; exists {
			sessionID = rec.session.ID
			rec.session.Pinned = true
		}
	}
	r.pins[deviceID] = pinRecord{
		sessionID: sessionID,
		query:     query,
		intentID:  intentID,
		expiresAt: at.Add(PinTTLMinutes * time.Minute),
	}
	return nil
}

// ExpirePin drops an expired pin of one device session.
func (r *RecommendIntentClarification) ExpirePin(deviceID string, at time.Time) error {
	if strings.TrimSpace(deviceID) == "" {
		return ErrInvalidDevice
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	if pin, ok := r.pins[deviceID]; ok && !at.Before(pin.expiresAt) {
		delete(r.pins, deviceID)
	}
	return nil
}

// PinnedIntent returns the active pin of one device session.
func (r *RecommendIntentClarification) PinnedIntent(deviceID string, at time.Time) (string, bool, error) {
	if strings.TrimSpace(deviceID) == "" {
		return "", false, ErrInvalidDevice
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	pin, ok := r.pins[deviceID]
	if !ok {
		return "", false, nil
	}
	if !at.Before(pin.expiresAt) {
		delete(r.pins, deviceID)
		return "", false, nil
	}
	return pin.intentID, true, nil
}

// SessionState returns the lifecycle state of one clarification session.
func (r *RecommendIntentClarification) SessionState(sessionID string) (ClarificationState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	rec, ok := r.sessions[sessionID]
	if !ok {
		return ClarificationPending, ErrSessionNotFound
	}
	return rec.session.State, nil
}

// Candidates returns the bounded option list of one clarification session.
func (r *RecommendIntentClarification) Candidates(sessionID string) []IntentCandidate {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	rec, ok := r.sessions[sessionID]
	if !ok {
		return nil
	}
	return cloneCandidates(rec.session.Candidates)
}

// CancelClarification cancels a pending clarification session.
func (r *RecommendIntentClarification) CancelClarification(sessionID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	rec, ok := r.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	if rec.session.State != ClarificationPending {
		return ErrClarificationClosed
	}

	rec.session.State = ClarificationCancelled
	rec.session.ChosenIntent = ""
	rec.session.Pinned = false
	if pin, ok := r.pins[rec.session.DeviceID]; ok && pin.sessionID == sessionID {
		delete(r.pins, rec.session.DeviceID)
	}
	return nil
}

// ExplainChoice returns the score and category difference that triggered a
// clarification.
func (r *RecommendIntentClarification) ExplainChoice(sessionID string) (Explanation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	rec, ok := r.sessions[sessionID]
	if !ok {
		return Explanation{}, ErrSessionNotFound
	}
	return cloneExplanation(rec.explanation), nil
}

func (r *RecommendIntentClarification) prepareQueryLocked(deviceID, query string, at time.Time) {
	if pin, ok := r.pins[deviceID]; ok {
		if pin.query != query || !at.Before(pin.expiresAt) {
			delete(r.pins, deviceID)
		}
	}

	for _, rec := range r.sessions {
		if rec.session.DeviceID != deviceID ||
			rec.session.State != ClarificationPending ||
			rec.session.Query == query {
			continue
		}
		if !at.Before(rec.session.ExpiresAt) {
			r.finalizeTimeoutLocked(rec)
			continue
		}
		rec.session.State = ClarificationCancelled
		rec.session.ChosenIntent = ""
		rec.session.Pinned = false
	}
}

func (r *RecommendIntentClarification) activePinLocked(deviceID, query string, at time.Time) (pinRecord, bool) {
	pin, ok := r.pins[deviceID]
	if !ok {
		return pinRecord{}, false
	}
	if !at.Before(pin.expiresAt) {
		delete(r.pins, deviceID)
		return pinRecord{}, false
	}
	if pin.query != query {
		return pinRecord{}, false
	}
	return pin, true
}

func (r *RecommendIntentClarification) directResultLocked(query string, candidates []IntentCandidate) (IntentResult, error) {
	if hasInvalidIntentCandidate(candidates) {
		return IntentResult{}, ErrInvalidIntent
	}
	normalized := r.normalizeCandidatesLocked(candidates)
	if len(normalized) == 0 {
		return IntentResult{}, ErrNoCandidates
	}
	return IntentResult{
		Query:    query,
		Decision: DecisionDirect,
		IntentID: normalized[0].IntentID,
	}, nil
}

func (r *RecommendIntentClarification) normalizeCandidatesLocked(candidates []IntentCandidate) []IntentCandidate {
	normalized := make([]IntentCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.IntentID) == "" {
			continue
		}
		copied := IntentCandidate{
			IntentID:   candidate.IntentID,
			Score:      candidate.Score,
			Categories: cloneCategories(candidate.Categories),
		}
		if len(copied.Categories) == 0 {
			if registered, ok := r.intents[candidate.IntentID]; ok {
				copied.Categories = cloneCategories(registered)
			}
		}
		normalized = append(normalized, copied)
	}

	sort.SliceStable(normalized, func(i, j int) bool {
		if normalized[i].Score != normalized[j].Score {
			return normalized[i].Score > normalized[j].Score
		}
		if normalized[i].IntentID != normalized[j].IntentID {
			return normalized[i].IntentID < normalized[j].IntentID
		}
		return categoriesSortKey(normalized[i].Categories) < categoriesSortKey(normalized[j].Categories)
	})

	merged := make([]IntentCandidate, 0, len(normalized))
	indexByIntent := make(map[string]int, len(normalized))
	for _, candidate := range normalized {
		index, ok := indexByIntent[candidate.IntentID]
		if !ok {
			indexByIntent[candidate.IntentID] = len(merged)
			merged = append(merged, candidate)
			continue
		}
		if candidate.Score > merged[index].Score {
			merged[index] = candidate
		}
	}

	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].Score != merged[j].Score {
			return merged[i].Score > merged[j].Score
		}
		return merged[i].IntentID < merged[j].IntentID
	})
	return merged
}

func (r *RecommendIntentClarification) newSessionLocked(deviceID, query string, normalized []IntentCandidate, at time.Time) *clarificationRecord {
	r.nextSessionSeq++
	id := fmt.Sprintf("clarification-%d", r.nextSessionSeq)
	bounded := append([]IntentCandidate(nil), normalized...)
	if len(bounded) > MaxClarifyCandidates {
		bounded = bounded[:MaxClarifyCandidates]
	}
	bounded = cloneCandidates(bounded)

	rec := &clarificationRecord{
		session: ClarificationSession{
			ID:         id,
			DeviceID:   deviceID,
			Query:      query,
			State:      ClarificationPending,
			Candidates: bounded,
			ExpiresAt:  at.Add(ClarificationTTLMinutes * time.Minute),
		},
	}
	if len(normalized) >= 2 {
		rec.explanation = Explanation{
			TopIntent:        normalized[0].IntentID,
			SecondIntent:     normalized[1].IntentID,
			TopScore:         normalized[0].Score,
			SecondScore:      normalized[1].Score,
			Band:             AmbiguityBand,
			TopCategories:    cloneCategories(normalized[0].Categories),
			SecondCategories: cloneCategories(normalized[1].Categories),
		}
	}

	r.sessions[id] = rec
	r.querySessions[querySessionKey{deviceID: deviceID, query: query}] = id
	return rec
}

func (r *RecommendIntentClarification) finalizeTimeoutLocked(rec *clarificationRecord) {
	if rec.session.State != ClarificationPending {
		return
	}
	rec.session.State = ClarificationTimedOut
	rec.session.ChosenIntent = ""
	rec.session.Pinned = false
	if pin, ok := r.pins[rec.session.DeviceID]; ok && pin.sessionID == rec.session.ID {
		delete(r.pins, rec.session.DeviceID)
	}
}

func shouldClarifyNormalized(normalized []IntentCandidate) bool {
	if len(normalized) < 2 {
		return false
	}
	diff := normalized[0].Score - normalized[1].Score
	if diff < 0 {
		diff = -diff
	}
	if diff-AmbiguityBand > 1e-9 {
		return false
	}
	return !sameCategorySet(normalized[0].Categories, normalized[1].Categories)
}

func broadFallbackResult(rec *clarificationRecord) IntentResult {
	return IntentResult{
		Query:     rec.session.Query,
		Decision:  DecisionBroadFallback,
		IntentID:  BroadIntentID,
		SessionID: rec.session.ID,
	}
}

func hasInvalidIntentCandidate(candidates []IntentCandidate) bool {
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.IntentID) == "" {
			return true
		}
	}
	return false
}

func isSessionCandidate(rec *clarificationRecord, intentID string) bool {
	for _, candidate := range rec.session.Candidates {
		if candidate.IntentID == intentID {
			return true
		}
	}
	return false
}

func sameCategorySet(a, b []string) bool {
	setA := categorySet(a)
	setB := categorySet(b)
	if len(setA) != len(setB) {
		return false
	}
	for category := range setA {
		if _, ok := setB[category]; !ok {
			return false
		}
	}
	return true
}

func categorySet(categories []string) map[string]struct{} {
	set := make(map[string]struct{}, len(categories))
	for _, category := range categories {
		if category == "" {
			continue
		}
		set[category] = struct{}{}
	}
	return set
}

func categoriesSortKey(categories []string) string {
	set := categorySet(categories)
	keys := make([]string, 0, len(set))
	for category := range set {
		keys = append(keys, category)
	}
	sort.Strings(keys)
	return strings.Join(keys, "\x00")
}

func cloneCategories(categories []string) []string {
	if len(categories) == 0 {
		return nil
	}
	return append([]string(nil), categories...)
}

func cloneCandidates(candidates []IntentCandidate) []IntentCandidate {
	if len(candidates) == 0 {
		return nil
	}
	result := make([]IntentCandidate, len(candidates))
	for i, candidate := range candidates {
		result[i] = IntentCandidate{
			IntentID:   candidate.IntentID,
			Score:      candidate.Score,
			Categories: cloneCategories(candidate.Categories),
		}
	}
	return result
}

func cloneSession(session ClarificationSession) ClarificationSession {
	session.Candidates = cloneCandidates(session.Candidates)
	return session
}

func cloneExplanation(explanation Explanation) Explanation {
	explanation.TopCategories = cloneCategories(explanation.TopCategories)
	explanation.SecondCategories = cloneCategories(explanation.SecondCategories)
	return explanation
}
