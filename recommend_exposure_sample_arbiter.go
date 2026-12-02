package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrSessionConflict         = errors.New("session token bound to another user")
	ErrSessionNotFound         = errors.New("recommendation session not found")
	ErrGroupNotFound           = errors.New("exposure group not found")
	ErrGroupOpen               = errors.New("session and object still have an open group")
	ErrGroupClosed             = errors.New("exposure group already closed")
	ErrGroupNotClosed          = errors.New("exposure group is not closed")
	ErrGroupLimit              = errors.New("group limit reached for session and object")
	ErrArbitrationWindowClosed = errors.New("label arbitration window closed")
	ErrNoFeedback              = errors.New("exposure group has no feedback")
	ErrInvalidFeedback         = errors.New("feedback kind not recognised")
)

// Group states.
const (
	GroupCollecting  = "collecting"
	GroupClosedState = "closed"
	GroupLabeled     = "labeled"
)

// Sample states.
const (
	SampleOpen    = "open"
	SampleClosed  = "closed"
	SampleLabeled = "labeled"
)

// Feedback kinds, ordered by evidence level from low to high.
const (
	FeedbackClick    = "click"
	FeedbackStay     = "stay"
	FeedbackNegative = "negative"
	FeedbackPurchase = "purchase"
)

// ArbiterConfig carries the exposure and retention limits.
type ArbiterConfig struct {
	GroupSize                 int
	MaxGroupsPerObjectSession int
	RetentionDays             int
	ArbitrationWindow         time.Duration
	MaxLateHeld               int
}

// Session is one recommendation visit identified by a session token.
type Session struct {
	ID        string
	Token     string
	UserID    string
	DeviceID  string
	StartedAt time.Time
}

// ExposureGroup is one run of consecutive exposures of one object.
type ExposureGroup struct {
	ID            string
	SessionToken  string
	UserID        string
	ObjectID      string
	Seq           int
	ExposureCount int
	Status        string
	OpenedAt      time.Time
	ClosedAt      time.Time
}

// Feedback is one client signal received for an exposure group.
type Feedback struct {
	EventID string
	Kind    string
	At      time.Time
}

// Sample is the single training sample produced by one closed exposure group.
type Sample struct {
	GroupID      string
	UserID       string
	ObjectID     string
	SessionToken string
	Exposures    int
	Label        string
	BasisEventID string
	Status       string
	ClosedAt     time.Time
}

type sessionObjectKey struct {
	sessionToken string
	objectID     string
}

type exposureEventKey struct {
	sessionToken string
	objectID     string
	eventID      string
}

type sessionRecord struct {
	session         Session
	firstExposureAt time.Time
	devices         map[string]struct{}
}

type groupRecord struct {
	ExposureGroup
	exposureSeen map[string]struct{}
	feedbacks    []Feedback
	feedbackSeen map[string]struct{}
	label        string
	basisID      string
}

type heldFeedback struct {
	objectID string
	feedback Feedback
	seq      uint64
}

// RecommendExposureSampleArbiter owns exposure groups, feedback and samples.
type RecommendExposureSampleArbiter struct {
	mu  sync.Mutex
	cfg ArbiterConfig
	now time.Time

	sessions       map[string]*sessionRecord
	sessionSeq     int
	exposureEvents map[exposureEventKey]string

	keyGroups map[sessionObjectKey][]string
	groups    map[string]*groupRecord
	groupSeq  int

	samples map[string]Sample

	holding []heldFeedback
	holdSeq uint64
}

// NewRecommendExposureSampleArbiter builds an empty arbiter with the given limits.
func NewRecommendExposureSampleArbiter(cfg ArbiterConfig) *RecommendExposureSampleArbiter {
	a := &RecommendExposureSampleArbiter{cfg: cfg}
	a.initLocked()
	return a
}

// Config returns the limits the arbiter was built with.
func (a *RecommendExposureSampleArbiter) Config() ArbiterConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// SetNow moves the module clock.
func (a *RecommendExposureSampleArbiter) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

func (a *RecommendExposureSampleArbiter) initLocked() {
	if a.sessions == nil {
		a.sessions = make(map[string]*sessionRecord)
	}
	if a.exposureEvents == nil {
		a.exposureEvents = make(map[exposureEventKey]string)
	}
	if a.keyGroups == nil {
		a.keyGroups = make(map[sessionObjectKey][]string)
	}
	if a.groups == nil {
		a.groups = make(map[string]*groupRecord)
	}
	if a.samples == nil {
		a.samples = make(map[string]Sample)
	}
}

func (a *RecommendExposureSampleArbiter) groupSize() int {
	if a.cfg.GroupSize > 0 {
		return a.cfg.GroupSize
	}
	return 5
}

func (a *RecommendExposureSampleArbiter) maxGroups() int {
	if a.cfg.MaxGroupsPerObjectSession > 0 {
		return a.cfg.MaxGroupsPerObjectSession
	}
	return 20
}

func (a *RecommendExposureSampleArbiter) retention() time.Duration {
	days := a.cfg.RetentionDays
	if days <= 0 {
		days = 90
	}
	return time.Duration(days) * 24 * time.Hour
}

func (a *RecommendExposureSampleArbiter) arbitrationWindow() time.Duration {
	if a.cfg.ArbitrationWindow > 0 {
		return a.cfg.ArbitrationWindow
	}
	return 10 * time.Minute
}

func (a *RecommendExposureSampleArbiter) maxHeld() int {
	if a.cfg.MaxLateHeld > 0 {
		return a.cfg.MaxLateHeld
	}
	return 8
}

func (a *RecommendExposureSampleArbiter) effectiveTime(at time.Time) time.Time {
	if at.IsZero() {
		return a.now
	}
	return at
}

func feedbackRank(kind string) int {
	switch kind {
	case FeedbackClick:
		return 1
	case FeedbackStay:
		return 2
	case FeedbackNegative:
		return 3
	case FeedbackPurchase:
		return 4
	default:
		return 0
	}
}

func validFeedbackKind(kind string) bool {
	return feedbackRank(kind) > 0
}

// BindSession binds a session token to one user and device.
func (a *RecommendExposureSampleArbiter) BindSession(sessionToken, userID, deviceID string, at time.Time) (Session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if record, ok := a.sessions[sessionToken]; ok {
		if record.session.UserID != userID {
			return Session{}, ErrSessionConflict
		}
		if deviceID != "" {
			record.devices[deviceID] = struct{}{}
		}
		return record.session, nil
	}

	a.sessionSeq++
	session := Session{
		ID:        fmt.Sprintf("session-%d", a.sessionSeq),
		Token:     sessionToken,
		UserID:    userID,
		DeviceID:  deviceID,
		StartedAt: a.effectiveTime(at),
	}
	record := &sessionRecord{
		session: session,
		devices: make(map[string]struct{}),
	}
	if deviceID != "" {
		record.devices[deviceID] = struct{}{}
	}
	a.sessions[sessionToken] = record
	return session, nil
}

// Session returns the session bound to one token.
func (a *RecommendExposureSampleArbiter) Session(sessionToken string) (Session, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	record, ok := a.sessions[sessionToken]
	if !ok {
		return Session{}, false
	}
	return record.session, true
}

func (a *RecommendExposureSampleArbiter) keyFor(sessionToken, objectID string) sessionObjectKey {
	return sessionObjectKey{sessionToken: sessionToken, objectID: objectID}
}

// collectingGroupLocked returns the newest group of the key while it still
// collects. The state machine keeps at most one collecting group per key.
func (a *RecommendExposureSampleArbiter) collectingGroupLocked(key sessionObjectKey) *groupRecord {
	ids := a.keyGroups[key]
	if len(ids) == 0 {
		return nil
	}
	group := a.groups[ids[len(ids)-1]]
	if group != nil && group.Status == GroupCollecting {
		return group
	}
	return nil
}

// createGroupLocked allocates the next monotonic group for the key and lets
// the new group take over any feedback held for that object.
func (a *RecommendExposureSampleArbiter) createGroupLocked(sessionToken, objectID string, at time.Time) *groupRecord {
	key := a.keyFor(sessionToken, objectID)
	seq := len(a.keyGroups[key]) + 1
	a.groupSeq++
	groupID := fmt.Sprintf("group-%d", a.groupSeq)

	group := &groupRecord{
		ExposureGroup: ExposureGroup{
			ID:           groupID,
			SessionToken: sessionToken,
			UserID:       a.sessions[sessionToken].session.UserID,
			ObjectID:     objectID,
			Seq:          seq,
			Status:       GroupCollecting,
			OpenedAt:     a.effectiveTime(at),
		},
		exposureSeen: make(map[string]struct{}),
		feedbackSeen: make(map[string]struct{}),
	}
	a.groups[groupID] = group
	a.keyGroups[key] = append(a.keyGroups[key], groupID)
	a.drainHoldingLocked(objectID, group)
	return group
}

func (a *RecommendExposureSampleArbiter) ingestFeedbackLocked(group *groupRecord, feedback Feedback) {
	if _, duplicated := group.feedbackSeen[feedback.EventID]; duplicated {
		return
	}
	group.feedbackSeen[feedback.EventID] = struct{}{}
	group.feedbacks = append(group.feedbacks, feedback)
}

// drainHoldingLocked transfers every held feedback of one object into the new
// group in FIFO order; feedback staged for other objects stays in holding.
func (a *RecommendExposureSampleArbiter) drainHoldingLocked(objectID string, group *groupRecord) {
	kept := make([]heldFeedback, 0, len(a.holding))
	for _, item := range a.holding {
		if item.objectID == objectID {
			a.ingestFeedbackLocked(group, item.feedback)
			continue
		}
		kept = append(kept, item)
	}
	a.holding = kept
}

// closeGroupLocked seals a collecting group, fixes its close time and emits
// the single sample owned by the group.
func (a *RecommendExposureSampleArbiter) closeGroupLocked(group *groupRecord, at time.Time) {
	closedAt := a.effectiveTime(at)
	group.Status = GroupClosedState
	group.ClosedAt = closedAt
	a.samples[group.ID] = Sample{
		GroupID:      group.ID,
		UserID:       group.UserID,
		ObjectID:     group.ObjectID,
		SessionToken: group.SessionToken,
		Exposures:    group.ExposureCount,
		Status:       SampleClosed,
		ClosedAt:     closedAt,
	}
}

// OpenGroup opens the next exposure group for one session and object.
func (a *RecommendExposureSampleArbiter) OpenGroup(sessionToken, objectID string, at time.Time) (ExposureGroup, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if _, ok := a.sessions[sessionToken]; !ok {
		return ExposureGroup{}, ErrSessionNotFound
	}
	key := a.keyFor(sessionToken, objectID)
	if len(a.keyGroups[key]) >= a.maxGroups() {
		return ExposureGroup{}, ErrGroupLimit
	}
	if a.collectingGroupLocked(key) != nil {
		return ExposureGroup{}, ErrGroupOpen
	}
	group := a.createGroupLocked(sessionToken, objectID, at)
	return group.ExposureGroup, nil
}

// AppendExposure records one exposure in the collecting group. Once the group
// reaches its size it is sealed; the next exposure rolls into a fresh group.
func (a *RecommendExposureSampleArbiter) AppendExposure(sessionToken, objectID, eventID string, at time.Time) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	session, ok := a.sessions[sessionToken]
	if !ok {
		return "", ErrSessionNotFound
	}
	eventKey := exposureEventKey{sessionToken: sessionToken, objectID: objectID, eventID: eventID}
	if groupID, duplicated := a.exposureEvents[eventKey]; duplicated {
		return groupID, nil
	}

	key := a.keyFor(sessionToken, objectID)
	group := a.collectingGroupLocked(key)
	if group == nil {
		if len(a.keyGroups[key]) >= a.maxGroups() {
			return "", ErrGroupLimit
		}
		group = a.createGroupLocked(sessionToken, objectID, at)
	}

	a.exposureEvents[eventKey] = group.ID
	group.exposureSeen[eventID] = struct{}{}
	group.ExposureCount++
	if session.firstExposureAt.IsZero() {
		session.firstExposureAt = a.effectiveTime(at)
	}

	if group.ExposureCount >= a.groupSize() {
		a.closeGroupLocked(group, at)
	}
	return group.ID, nil
}

// CloseGroup closes the collecting group and fixes its close time.
func (a *RecommendExposureSampleArbiter) CloseGroup(groupID string, at time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	group, ok := a.groups[groupID]
	if !ok {
		return ErrGroupNotFound
	}
	if group.Status != GroupCollecting {
		return ErrGroupClosed
	}
	a.closeGroupLocked(group, at)
	return nil
}

// AddFeedback records one feedback signal while the group still collects.
func (a *RecommendExposureSampleArbiter) AddFeedback(groupID string, feedback Feedback, at time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	group, ok := a.groups[groupID]
	if !ok {
		return ErrGroupNotFound
	}
	if group.Status != GroupCollecting {
		return ErrGroupClosed
	}
	if !validFeedbackKind(feedback.Kind) {
		return ErrInvalidFeedback
	}
	if feedback.At.IsZero() {
		feedback.At = a.effectiveTime(at)
	}
	a.ingestFeedbackLocked(group, feedback)
	return nil
}

// selectWinner ranks evidence level first and breaks equal ranks by the
// earliest occurrence time.
func selectWinner(feedbacks []Feedback) Feedback {
	winner := feedbacks[0]
	for _, candidate := range feedbacks[1:] {
		rankCandidate := feedbackRank(candidate.Kind)
		rankWinner := feedbackRank(winner.Kind)
		if rankCandidate > rankWinner ||
			(rankCandidate == rankWinner && candidate.At.Before(winner.At)) {
			winner = candidate
		}
	}
	return winner
}

// ArbitrateLabel picks the single label of one closed group.
func (a *RecommendExposureSampleArbiter) ArbitrateLabel(groupID string, at time.Time) (string, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	group, ok := a.groups[groupID]
	if !ok {
		return "", "", ErrGroupNotFound
	}
	if group.Status == GroupCollecting {
		return "", "", ErrGroupNotClosed
	}
	if group.Status == GroupLabeled {
		return group.label, group.basisID, nil
	}

	if a.effectiveTime(at).Sub(group.ClosedAt) > a.arbitrationWindow() {
		return "", "", ErrArbitrationWindowClosed
	}

	winner := Feedback{}
	if len(group.feedbacks) > 0 {
		winner = selectWinner(group.feedbacks)
	}
	group.Status = GroupLabeled
	group.label = winner.Kind
	group.basisID = winner.EventID

	sample, exists := a.samples[group.ID]
	if !exists {
		sample = Sample{
			GroupID:      group.ID,
			UserID:       group.UserID,
			ObjectID:     group.ObjectID,
			SessionToken: group.SessionToken,
			Exposures:    group.ExposureCount,
			ClosedAt:     group.ClosedAt,
		}
	}
	sample.Status = SampleLabeled
	sample.Label = winner.Kind
	sample.BasisEventID = winner.EventID
	a.samples[group.ID] = sample

	return winner.Kind, winner.EventID, nil
}

// ParkLateFeedback puts late feedback into the bounded holding area of one
// object; once the area is full the oldest staged entry is evicted.
func (a *RecommendExposureSampleArbiter) ParkLateFeedback(objectID string, feedback Feedback) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if !validFeedbackKind(feedback.Kind) {
		return ErrInvalidFeedback
	}
	if feedback.At.IsZero() {
		feedback.At = a.now
	}
	if len(a.holding) >= a.maxHeld() {
		a.holding = a.holding[1:]
	}
	a.holdSeq++
	a.holding = append(a.holding, heldFeedback{
		objectID: objectID,
		feedback: feedback,
		seq:      a.holdSeq,
	})
	return nil
}

// OpenNextGroup opens a fresh group and attaches any held feedback of the object.
func (a *RecommendExposureSampleArbiter) OpenNextGroup(sessionToken, objectID string, at time.Time) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if _, ok := a.sessions[sessionToken]; !ok {
		return "", ErrSessionNotFound
	}
	key := a.keyFor(sessionToken, objectID)
	if len(a.keyGroups[key]) >= a.maxGroups() {
		return "", ErrGroupLimit
	}
	if a.collectingGroupLocked(key) != nil {
		return "", ErrGroupOpen
	}
	group := a.createGroupLocked(sessionToken, objectID, at)
	return group.ID, nil
}

// Group returns one exposure group.
func (a *RecommendExposureSampleArbiter) Group(groupID string) (ExposureGroup, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	group, ok := a.groups[groupID]
	if !ok {
		return ExposureGroup{}, false
	}
	return group.ExposureGroup, true
}

// Sample returns the sample produced by one group.
func (a *RecommendExposureSampleArbiter) Sample(groupID string) (Sample, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	sample, ok := a.samples[groupID]
	if !ok {
		return Sample{}, false
	}
	return sample, true
}

// Holding returns the late feedback still held for future exposures.
func (a *RecommendExposureSampleArbiter) Holding() []Feedback {
	a.mu.Lock()
	defer a.mu.Unlock()
	held := make([]Feedback, 0, len(a.holding))
	for _, item := range a.holding {
		held = append(held, item.feedback)
	}
	return held
}

// PurgeExpired drops samples past the retention window. Retention is measured
// from the group close time, never from the arbitration time.
func (a *RecommendExposureSampleArbiter) PurgeExpired(at time.Time) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	purged := 0
	retention := a.retention()
	for groupID, sample := range a.samples {
		if sample.Status != SampleClosed && sample.Status != SampleLabeled {
			continue
		}
		if at.Sub(sample.ClosedAt) > retention {
			delete(a.samples, groupID)
			purged++
		}
	}
	return purged, nil
}

// GroupsFor counts the groups of one session and object.
func (a *RecommendExposureSampleArbiter) GroupsFor(sessionToken, objectID string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.keyGroups[a.keyFor(sessionToken, objectID)])
}
