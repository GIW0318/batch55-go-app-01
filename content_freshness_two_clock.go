package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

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

const (
	reviewWindowDays      = 7
	maxExtensionDays      = 14
	maxExtensionsPerCycle = 2
	snapshotVersion       = 1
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
	cycleStartedAt       time.Time
	pendingAt            time.Time
	expiresAt            time.Time
	reviewOpenedAt       time.Time
	state                ContentState
	extensionsUsed       int
	extensionChain       []extensionRecord
	lastReviewedRevision string
	lastReviewedAt       time.Time
	reviewed             bool
	archivedAt           time.Time
}

type extensionRecord struct {
	RevisionID  string    `json:"revision_id"`
	Days        int       `json:"days"`
	RequestedAt time.Time `json:"requested_at"`
	OldExpiry   time.Time `json:"old_expiry"`
	NewExpiry   time.Time `json:"new_expiry"`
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
	if reviewIntervalDays <= 0 {
		return ErrInvalidReviewInterval
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.categories == nil {
		c.categories = make(map[string]int)
	}
	if _, ok := c.categories[category]; ok {
		return ErrCategoryExists
	}
	c.categories[category] = reviewIntervalDays
	return nil
}

// RegisterContent adds a content item with its current revision and publication
// time and computes the first review cycle.
func (c *ContentFreshnessTwoClock) RegisterContent(contentID, category, revisionID string, publishedAt time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	interval, ok := c.categories[category]
	if !ok {
		return ErrCategoryNotFound
	}
	if c.contents == nil {
		c.contents = make(map[string]*contentRecord)
	}
	if _, ok := c.contents[contentID]; ok {
		return ErrContentExists
	}

	expiresAt := publishedAt.AddDate(0, 0, interval)
	c.contents[contentID] = &contentRecord{
		id:             contentID,
		category:       category,
		revisionID:     revisionID,
		publishedAt:    publishedAt,
		cycleStartedAt: publishedAt,
		pendingAt:      pendingStart(expiresAt),
		expiresAt:      expiresAt,
		state:          ContentFresh,
	}
	c.order = append(c.order, contentID)
	return nil
}

// Advance moves every content item to the state implied by now and returns the
// transitions that happened.
func (c *ContentFreshnessTwoClock) Advance(now time.Time) ([]StateChange, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ids := make([]string, 0, len(c.contents))
	for id := range c.contents {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	// Compute the complete advance first. There is no partial clock update if a
	// record cannot be evaluated, and the commit below only changes state.
	planned := make([]struct {
		record *contentRecord
		to     ContentState
	}, 0)
	changes := make([]StateChange, 0)
	for _, id := range ids {
		record := c.contents[id]
		to, at := nextState(record, now)
		if to == record.state {
			continue
		}
		planned = append(planned, struct {
			record *contentRecord
			to     ContentState
		}{record: record, to: to})
		changes = append(changes, StateChange{
			ContentID: id,
			From:      record.state,
			To:        to,
			At:        at,
		})
	}

	for _, item := range planned {
		if item.to == ContentPending {
			item.record.reviewOpenedAt = item.record.pendingAt
		}
		item.record.state = item.to
	}
	return changes, nil
}

// DueList returns the identifiers of content that is waiting for review or has
// already gone stale, oldest expiry first.
func (c *ContentFreshnessTwoClock) DueList(now time.Time) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	due := make([]*contentRecord, 0)
	for _, record := range c.contents {
		switch record.state {
		case ContentArchivedState:
			continue
		case ContentPending, ContentStale:
			due = append(due, record)
		case ContentFresh:
			if !now.Before(record.pendingAt) {
				due = append(due, record)
			}
		}
	}

	sort.Slice(due, func(i, j int) bool {
		if due[i].expiresAt.Equal(due[j].expiresAt) {
			return due[i].id < due[j].id
		}
		return due[i].expiresAt.Before(due[j].expiresAt)
	})

	ids := make([]string, len(due))
	for i, record := range due {
		ids[i] = record.id
	}
	return ids, nil
}

// State returns the stored freshness state of one content item.
func (c *ContentFreshnessTwoClock) State(contentID string) (ContentState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, ok := c.contents[contentID]
	if !ok {
		return "", ErrContentNotFound
	}
	return record.state, nil
}

// Expiry returns the absolute expiry time of one content item.
func (c *ContentFreshnessTwoClock) Expiry(contentID string) (time.Time, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, ok := c.contents[contentID]
	if !ok {
		return time.Time{}, ErrContentNotFound
	}
	return record.expiresAt, nil
}

// Readable reports whether readers may still open the content. Stale content
// stays readable; archived content does not.
func (c *ContentFreshnessTwoClock) Readable(contentID string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, ok := c.contents[contentID]
	if !ok {
		return false, ErrContentNotFound
	}
	return record.state != ContentArchivedState, nil
}

// ApproveReview closes the current review cycle, returns the content to fresh
// and schedules the next cycle.
func (c *ContentFreshnessTwoClock) ApproveReview(contentID, revisionID string, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, ok := c.contents[contentID]
	if !ok {
		return ErrContentNotFound
	}
	if record.state == ContentArchivedState {
		return ErrContentArchived
	}
	if record.revisionID != revisionID {
		return ErrRevisionMismatch
	}

	// Repeating the approval for the already-approved revision in the same
	// cycle is a no-op. Once the next review window opens, the same revision
	// can legitimately be reviewed again.
	if record.state == ContentFresh && record.reviewed && record.lastReviewedRevision == revisionID {
		return nil
	}
	if !reviewWindowOpen(record, now) {
		return ErrNotPendingReview
	}

	interval := c.categories[record.category]
	record.state = ContentFresh
	record.cycleStartedAt = now
	record.expiresAt = now.AddDate(0, 0, interval)
	record.pendingAt = pendingStart(record.expiresAt)
	record.extensionsUsed = 0
	record.extensionChain = nil
	record.lastReviewedRevision = revisionID
	record.lastReviewedAt = now
	record.reviewed = true
	record.reviewOpenedAt = time.Time{}
	return nil
}

// Extend pushes the current revision's expiry by days while the content is in
// its pending-review window.
func (c *ContentFreshnessTwoClock) Extend(contentID, revisionID string, days int, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, ok := c.contents[contentID]
	if !ok {
		return ErrContentNotFound
	}
	if record.state == ContentArchivedState {
		return ErrContentArchived
	}
	if record.revisionID != revisionID {
		return ErrRevisionMismatch
	}
	if days <= 0 {
		return ErrInvalidExtensionDays
	}
	if days > maxExtensionDays {
		return ErrExtensionTooLong
	}

	// A retried request has the same revision, duration and absolute request
	// time. It keeps the original chain entry and does not consume another slot.
	for _, extension := range record.extensionChain {
		if extension.RevisionID == revisionID && extension.Days == days && extension.RequestedAt.Equal(now) {
			return nil
		}
	}

	if !reviewWindowOpen(record, now) {
		return ErrExtensionWindowClosed
	}
	if record.extensionsUsed >= maxExtensionsPerCycle {
		return ErrExtensionLimitExceeded
	}

	oldExpiry := record.expiresAt
	newExpiry := oldExpiry.AddDate(0, 0, days)
	record.expiresAt = newExpiry
	record.pendingAt = pendingStart(newExpiry)
	record.extensionsUsed++
	record.extensionChain = append(record.extensionChain, extensionRecord{
		RevisionID:  revisionID,
		Days:        days,
		RequestedAt: now,
		OldExpiry:   oldExpiry,
		NewExpiry:   newExpiry,
	})
	if record.state != ContentPending {
		record.reviewOpenedAt = now
	}
	record.state = ContentPending
	return nil
}

// Archive moves the content into the terminal archived state.
func (c *ContentFreshnessTwoClock) Archive(contentID string, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, ok := c.contents[contentID]
	if !ok {
		return ErrContentNotFound
	}
	if record.state == ContentArchivedState {
		return nil
	}
	record.state = ContentArchivedState
	record.archivedAt = now
	return nil
}

// UpdateRevision replaces the current revision and recomputes both clocks from
// the new publication time.
func (c *ContentFreshnessTwoClock) UpdateRevision(contentID, revisionID string, publishedAt time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, ok := c.contents[contentID]
	if !ok {
		return ErrContentNotFound
	}
	if record.state == ContentArchivedState {
		return ErrContentArchived
	}

	interval := c.categories[record.category]
	record.revisionID = revisionID
	record.publishedAt = publishedAt
	record.cycleStartedAt = publishedAt
	record.expiresAt = publishedAt.AddDate(0, 0, interval)
	record.pendingAt = pendingStart(record.expiresAt)
	record.reviewOpenedAt = time.Time{}
	record.state = ContentFresh
	record.extensionsUsed = 0
	record.extensionChain = nil
	record.lastReviewedRevision = ""
	record.lastReviewedAt = time.Time{}
	record.reviewed = false
	record.archivedAt = time.Time{}
	return nil
}

// ExtensionsUsed returns how many extensions the current cycle consumed.
func (c *ContentFreshnessTwoClock) ExtensionsUsed(contentID string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, ok := c.contents[contentID]
	if !ok {
		return 0, ErrContentNotFound
	}
	return record.extensionsUsed, nil
}

type snapshotEnvelope struct {
	Version  int             `json:"version"`
	Payload  json.RawMessage `json:"payload"`
	Checksum string          `json:"checksum"`
}

type snapshotPayload struct {
	Categories map[string]int    `json:"categories"`
	Contents   []snapshotContent `json:"contents"`
}

type snapshotContent struct {
	ID                   string            `json:"id"`
	Category             string            `json:"category"`
	RevisionID           string            `json:"revision_id"`
	PublishedAt          time.Time         `json:"published_at"`
	CycleStartedAt       time.Time         `json:"cycle_started_at"`
	PendingAt            time.Time         `json:"pending_at"`
	ExpiresAt            time.Time         `json:"expires_at"`
	ReviewOpenedAt       time.Time         `json:"review_opened_at"`
	State                ContentState      `json:"state"`
	ExtensionsUsed       int               `json:"extensions_used"`
	ExtensionChain       []extensionRecord `json:"extension_chain,omitempty"`
	LastReviewedRevision string            `json:"last_reviewed_revision,omitempty"`
	LastReviewedAt       time.Time         `json:"last_reviewed_at,omitempty"`
	Reviewed             bool              `json:"reviewed,omitempty"`
	ArchivedAt           time.Time         `json:"archived_at,omitempty"`
}

// Snapshot serializes categories and content freshness records.
func (c *ContentFreshnessTwoClock) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	payload := snapshotPayload{
		Categories: make(map[string]int, len(c.categories)),
		Contents:   make([]snapshotContent, 0, len(c.contents)),
	}
	for category, interval := range c.categories {
		payload.Categories[category] = interval
	}

	ids := make([]string, 0, len(c.contents))
	for id := range c.contents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		record := c.contents[id]
		payload.Contents = append(payload.Contents, snapshotContent{
			ID:                   record.id,
			Category:             record.category,
			RevisionID:           record.revisionID,
			PublishedAt:          record.publishedAt,
			CycleStartedAt:       record.cycleStartedAt,
			PendingAt:            record.pendingAt,
			ExpiresAt:            record.expiresAt,
			ReviewOpenedAt:       record.reviewOpenedAt,
			State:                record.state,
			ExtensionsUsed:       record.extensionsUsed,
			ExtensionChain:       append([]extensionRecord(nil), record.extensionChain...),
			LastReviewedRevision: record.lastReviewedRevision,
			LastReviewedAt:       record.lastReviewedAt,
			Reviewed:             record.reviewed,
			ArchivedAt:           record.archivedAt,
		})
	}

	encodedPayload, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	checksum := sha256.Sum256(encodedPayload)
	return json.Marshal(snapshotEnvelope{
		Version:  snapshotVersion,
		Payload:  encodedPayload,
		Checksum: hex.EncodeToString(checksum[:]),
	})
}

// Restore replaces the in-memory book with snapshot data.
func (c *ContentFreshnessTwoClock) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrSnapshotCorrupted
	}
	if envelope.Version != snapshotVersion || len(envelope.Payload) == 0 {
		return ErrSnapshotCorrupted
	}
	checksum := sha256.Sum256(envelope.Payload)
	if envelope.Checksum != hex.EncodeToString(checksum[:]) {
		return ErrSnapshotCorrupted
	}

	var payload snapshotPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return ErrSnapshotCorrupted
	}
	categories, contents, order, err := validateSnapshot(payload)
	if err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.categories = categories
	c.contents = contents
	c.order = order
	return nil
}

func pendingStart(expiresAt time.Time) time.Time {
	return expiresAt.AddDate(0, 0, -reviewWindowDays)
}

func nextState(record *contentRecord, now time.Time) (ContentState, time.Time) {
	switch record.state {
	case ContentArchivedState:
		return ContentArchivedState, time.Time{}
	case ContentStale:
		// Staleness is latched. A caller clock moving backwards cannot make a
		// stale item fresh or pending again.
		return ContentStale, time.Time{}
	case ContentPending:
		if !now.Before(record.expiresAt) {
			return ContentStale, record.expiresAt
		}
		return ContentPending, time.Time{}
	case ContentFresh:
		if !now.Before(record.expiresAt) {
			return ContentStale, record.expiresAt
		}
		if !now.Before(record.pendingAt) {
			return ContentPending, record.pendingAt
		}
		return ContentFresh, time.Time{}
	default:
		return record.state, time.Time{}
	}
}

func reviewWindowOpen(record *contentRecord, now time.Time) bool {
	if !now.Before(record.expiresAt) {
		return false
	}
	switch record.state {
	case ContentPending:
		// Extending moves the expiry but does not close the already opened
		// review cycle. This also permits a second extension in the cycle.
		return !now.Before(record.reviewOpenedAt)
	case ContentFresh:
		return !now.Before(record.pendingAt)
	default:
		return false
	}
}

func validateSnapshot(payload snapshotPayload) (map[string]int, map[string]*contentRecord, []string, error) {
	categories := make(map[string]int, len(payload.Categories))
	for category, interval := range payload.Categories {
		if interval <= 0 {
			return nil, nil, nil, ErrSnapshotCorrupted
		}
		categories[category] = interval
	}

	contents := make(map[string]*contentRecord, len(payload.Contents))
	order := make([]string, 0, len(payload.Contents))
	for _, item := range payload.Contents {
		if _, exists := contents[item.ID]; exists {
			return nil, nil, nil, ErrSnapshotCorrupted
		}
		_, ok := categories[item.Category]
		if !ok {
			return nil, nil, nil, ErrSnapshotCorrupted
		}
		if !validContentState(item.State) {
			return nil, nil, nil, ErrSnapshotCorrupted
		}
		if len(item.ExtensionChain) > maxExtensionsPerCycle || item.ExtensionsUsed != len(item.ExtensionChain) {
			return nil, nil, nil, ErrSnapshotCorrupted
		}

		var extensionExpiry time.Time
		for index, extension := range item.ExtensionChain {
			if extension.RevisionID != item.RevisionID || extension.Days <= 0 || extension.Days > maxExtensionDays {
				return nil, nil, nil, ErrSnapshotCorrupted
			}
			if index > 0 && !extension.OldExpiry.Equal(extensionExpiry) {
				return nil, nil, nil, ErrSnapshotCorrupted
			}
			extensionExpiry = extension.NewExpiry
		}
		if len(item.ExtensionChain) > 0 && (!item.ExpiresAt.Equal(extensionExpiry) || item.State == ContentFresh) {
			return nil, nil, nil, ErrSnapshotCorrupted
		}

		contents[item.ID] = &contentRecord{
			id:                   item.ID,
			category:             item.Category,
			revisionID:           item.RevisionID,
			publishedAt:          item.PublishedAt,
			cycleStartedAt:       item.CycleStartedAt,
			pendingAt:            item.PendingAt,
			expiresAt:            item.ExpiresAt,
			reviewOpenedAt:       item.ReviewOpenedAt,
			state:                item.State,
			extensionsUsed:       item.ExtensionsUsed,
			extensionChain:       append([]extensionRecord(nil), item.ExtensionChain...),
			lastReviewedRevision: item.LastReviewedRevision,
			lastReviewedAt:       item.LastReviewedAt,
			reviewed:             item.Reviewed,
			archivedAt:           item.ArchivedAt,
		}
		order = append(order, item.ID)
	}
	sort.Strings(order)
	return categories, contents, order, nil
}

func validContentState(state ContentState) bool {
	switch state {
	case ContentFresh, ContentPending, ContentStale, ContentArchivedState:
		return true
	default:
		return false
	}
}
