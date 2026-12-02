package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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

// RecommendExposureSampleArbiter owns exposure groups, feedback and samples.
type RecommendExposureSampleArbiter struct {
	cfg ArbiterConfig
	now time.Time
}

// NewRecommendExposureSampleArbiter builds an empty arbiter with the given limits.
func NewRecommendExposureSampleArbiter(cfg ArbiterConfig) *RecommendExposureSampleArbiter {
	return &RecommendExposureSampleArbiter{cfg: cfg}
}

// Config returns the limits the arbiter was built with.
func (a *RecommendExposureSampleArbiter) Config() ArbiterConfig {
	return a.cfg
}

// SetNow moves the module clock.
func (a *RecommendExposureSampleArbiter) SetNow(now time.Time) {
	a.now = now
}

// BindSession binds a session token to one user and device.
func (a *RecommendExposureSampleArbiter) BindSession(sessionToken, userID, deviceID string, at time.Time) (Session, error) {
	return Session{}, errNotImplemented
}

// Session returns the session bound to one token.
func (a *RecommendExposureSampleArbiter) Session(sessionToken string) (Session, bool) {
	return Session{}, false
}

// OpenGroup opens the next exposure group for one session and object.
func (a *RecommendExposureSampleArbiter) OpenGroup(sessionToken, objectID string, at time.Time) (ExposureGroup, error) {
	return ExposureGroup{}, errNotImplemented
}

// AppendExposure records one exposure in the collecting group.
func (a *RecommendExposureSampleArbiter) AppendExposure(sessionToken, objectID, eventID string, at time.Time) (string, error) {
	return "", errNotImplemented
}

// CloseGroup closes the collecting group and fixes its close time.
func (a *RecommendExposureSampleArbiter) CloseGroup(groupID string, at time.Time) error {
	return errNotImplemented
}

// AddFeedback records one feedback signal while the group still collects.
func (a *RecommendExposureSampleArbiter) AddFeedback(groupID string, feedback Feedback, at time.Time) error {
	return errNotImplemented
}

// ArbitrateLabel picks the single label of one closed group.
func (a *RecommendExposureSampleArbiter) ArbitrateLabel(groupID string, at time.Time) (string, string, error) {
	return "", "", errNotImplemented
}

// ParkLateFeedback puts late feedback into the bounded holding area.
func (a *RecommendExposureSampleArbiter) ParkLateFeedback(objectID string, feedback Feedback) error {
	return errNotImplemented
}

// OpenNextGroup opens a fresh group and attaches any held feedback of the object.
func (a *RecommendExposureSampleArbiter) OpenNextGroup(sessionToken, objectID string, at time.Time) (string, error) {
	return "", errNotImplemented
}

// Group returns one exposure group.
func (a *RecommendExposureSampleArbiter) Group(groupID string) (ExposureGroup, bool) {
	return ExposureGroup{}, false
}

// Sample returns the sample produced by one group.
func (a *RecommendExposureSampleArbiter) Sample(groupID string) (Sample, bool) {
	return Sample{}, false
}

// Holding returns the late feedback still held for future exposures.
func (a *RecommendExposureSampleArbiter) Holding() []Feedback {
	return nil
}

// PurgeExpired drops samples past the retention window.
func (a *RecommendExposureSampleArbiter) PurgeExpired(at time.Time) (int, error) {
	return 0, errNotImplemented
}

// GroupsFor counts the groups of one session and object.
func (a *RecommendExposureSampleArbiter) GroupsFor(sessionToken, objectID string) int {
	return 0
}
