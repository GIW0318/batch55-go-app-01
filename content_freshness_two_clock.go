package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("content freshness: not implemented")

var (
	ErrCategoryExists         = errors.New("category already registered")
	ErrCategoryNotFound       = errors.New("category not found")
	ErrContentExists          = errors.New("content already registered")
	ErrContentNotFound        = errors.New("content not found")
	ErrNotPendingReview       = errors.New("content is not awaiting review")
	ErrExtensionWindowClosed  = errors.New("extension window is closed")
	ErrExtensionTooLong       = errors.New("extension exceeds the per-call limit")
	ErrExtensionLimitExceeded = errors.New("extension limit exceeded for this cycle")
	ErrRevisionMismatch       = errors.New("revision does not match current revision")
	ErrContentArchived        = errors.New("content is archived")
	ErrInvalidReviewInterval  = errors.New("review interval must be positive")
	ErrInvalidExtensionDays   = errors.New("extension days must be positive")
	ErrSnapshotCorrupted      = errors.New("snapshot data is corrupted")
)

// ContentState is the freshness state of a content item.
type ContentState string

const (
	ContentFresh         ContentState = "fresh"
	ContentPending       ContentState = "pending_review"
	ContentStale         ContentState = "stale"
	ContentArchivedState ContentState = "archived"
)

// StateChange records one transition produced while advancing the clocks.
type StateChange struct {
	ContentID string
	From      ContentState
	To        ContentState
	At        time.Time
}

// ContentFreshnessTwoClock keeps one review clock and one expiry clock for
// every content item and drives review, extension, staleness and archival.
type ContentFreshnessTwoClock struct {
	mu         sync.Mutex
	categories map[string]int
	contents   map[string]*contentRecord
	order      []string
}

type contentRecord struct {
	id                   string
	category             string
	revisionID           string
	publishedAt          time.Time
	expiresAt            time.Time
	state                ContentState
	extensionsUsed       int
	lastReviewedRevision string
}

// NewContentFreshnessTwoClock builds an empty freshness book.
func NewContentFreshnessTwoClock() *ContentFreshnessTwoClock {
	return &ContentFreshnessTwoClock{
		categories: make(map[string]int),
		contents:   make(map[string]*contentRecord),
	}
}

// RegisterCategory declares a content category and the number of days between
// its publication and its expiry.
func (c *ContentFreshnessTwoClock) RegisterCategory(category string, reviewIntervalDays int) error {
	return errNotImplemented
}

// RegisterContent adds a content item with its current revision and publication
// time and computes the first review cycle.
func (c *ContentFreshnessTwoClock) RegisterContent(contentID, category, revisionID string, publishedAt time.Time) error {
	return errNotImplemented
}

// Advance moves every content item to the state implied by now and returns the
// transitions that happened.
func (c *ContentFreshnessTwoClock) Advance(now time.Time) ([]StateChange, error) {
	return nil, errNotImplemented
}

// DueList returns the identifiers of content that is waiting for review or has
// already gone stale, oldest expiry first.
func (c *ContentFreshnessTwoClock) DueList(now time.Time) ([]string, error) {
	return nil, errNotImplemented
}

// State returns the stored freshness state of one content item.
func (c *ContentFreshnessTwoClock) State(contentID string) (ContentState, error) {
	return "", errNotImplemented
}

// Expiry returns the absolute expiry time of one content item.
func (c *ContentFreshnessTwoClock) Expiry(contentID string) (time.Time, error) {
	return time.Time{}, errNotImplemented
}

// Readable reports whether readers may still open the content. Stale content
// stays readable; archived content does not.
func (c *ContentFreshnessTwoClock) Readable(contentID string) (bool, error) {
	return false, errNotImplemented
}

// ApproveReview closes the current review cycle, returns the content to fresh
// and schedules the next cycle.
func (c *ContentFreshnessTwoClock) ApproveReview(contentID, revisionID string, now time.Time) error {
	return errNotImplemented
}

// Extend pushes the current revision's expiry by days while the content is in
// its pending-review window.
func (c *ContentFreshnessTwoClock) Extend(contentID, revisionID string, days int, now time.Time) error {
	return errNotImplemented
}

// Archive moves the content into the terminal archived state.
func (c *ContentFreshnessTwoClock) Archive(contentID string, now time.Time) error {
	return errNotImplemented
}

// UpdateRevision replaces the current revision and recomputes both clocks from
// the new publication time.
func (c *ContentFreshnessTwoClock) UpdateRevision(contentID, revisionID string, publishedAt time.Time) error {
	return errNotImplemented
}

// ExtensionsUsed returns how many extensions the current cycle consumed.
func (c *ContentFreshnessTwoClock) ExtensionsUsed(contentID string) (int, error) {
	return 0, errNotImplemented
}

// Snapshot serializes categories and content freshness records.
func (c *ContentFreshnessTwoClock) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the in-memory book with snapshot data.
func (c *ContentFreshnessTwoClock) Restore(data []byte) error {
	return errNotImplemented
}
