package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidArticle      = errors.New("invalid article argument")
	ErrVersionExists       = errors.New("article version already exists")
	ErrVersionNotFound     = errors.New("article version not found")
	ErrVersionRetired      = errors.New("article version is retired")
	ErrVersionInReview     = errors.New("article version is under retirement review")
	ErrVersionNotPublished = errors.New("article version is not published")
	ErrRefLimit            = errors.New("version reference limit reached")
	ErrNoReference         = errors.New("ticket has no reference to this version")
	ErrFeedbackExists      = errors.New("ticket already gave feedback for this version")
	ErrTallyFrozen         = errors.New("feedback tally is frozen")
	ErrThresholdNotReached = errors.New("negative feedback threshold not reached")
	ErrReviewRequired      = errors.New("retirement review is required first")
	ErrNoPublishedVersion  = errors.New("no published version")
	ErrBadSnapshot         = errors.New("malformed feedback snapshot")
)

// Article lifecycle states.
const (
	ArticleStateDraft     = "draft"
	ArticleStatePublished = "published"
	ArticleStateReview    = "retirement_review"
	ArticleStateRetired   = "retired"
)

// Reference lifecycle states.
const (
	RefStateValid    = "valid"
	RefStateReadOnly = "read_only"
)

// Feedback tally states.
const (
	TallyStateCollecting = "collecting"
	TallyStateFrozen     = "frozen"
)

// Review record states.
const (
	ReviewStateOpen    = "open"
	ReviewStateRetired = "retired"
)

// snapshotMagic and snapshotFormatVersion identify the on-disk snapshot envelope.
const (
	snapshotMagic         = "gsb/batch55-go-app-support-10"
	snapshotFormatVersion = 1
)

// FeedbackConfig carries the per-version limits.
type FeedbackConfig struct {
	NegativeThreshold     int
	MaxRefsPerVersion     int
	MaxFeedbackPerVersion int
}

// ArticleVersion is one published revision of a knowledge article.
type ArticleVersion struct {
	ArticleID   string
	Version     int
	Lang        string
	State       string
	PublishedAt time.Time
	RetiredAt   time.Time
}

// VersionRef is a ticket's immutable reference to one article version.
type VersionRef struct {
	TicketID  string
	ArticleID string
	Version   int
	Lang      string
	State     string
	BoundAt   time.Time
}

// VersionFeedbackTally collects feedback for one article version.
type VersionFeedbackTally struct {
	ArticleID     string
	Version       int
	Positive      int
	Negative      int
	Total         int
	StoredRecords int
	State         string
	Sampling      bool
}

// VersionReview records a retirement review opened by the negative threshold.
type VersionReview struct {
	ArticleID string
	Version   int
	OpenedAt  time.Time
	Negative  int
	State     string
}

// feedbackEntry is the per-ticket dedup record for one version.
type feedbackEntry struct {
	Negative bool
	At       time.Time
}

// versionRecord is the mutable in-memory state of one (article, version) pair.
type versionRecord struct {
	ArticleID   string
	Version     int
	Lang        string
	State       string
	PublishedAt time.Time
	RetiredAt   time.Time

	Tally    VersionFeedbackTally
	Review   *VersionReview
	Refs     []*VersionRef
	RefBy    map[string]*VersionRef
	Feedback map[string]feedbackEntry
}

// SupportArticleFeedback governs versioned references, feedback tallies and retirement.
type SupportArticleFeedback struct {
	mu   sync.Mutex
	cfg  FeedbackConfig
	now  time.Time
	arts map[string]map[int]*versionRecord
}

// NewSupportArticleFeedback builds an empty ledger with the given limits.
func NewSupportArticleFeedback(cfg FeedbackConfig) *SupportArticleFeedback {
	return &SupportArticleFeedback{
		cfg:  cfg,
		now:  time.Now(),
		arts: make(map[string]map[int]*versionRecord),
	}
}

// Config returns the limits the ledger was built with.
func (s *SupportArticleFeedback) Config() FeedbackConfig {
	return s.cfg
}

// SetNow moves the ledger clock used for publish, bind and review timestamps.
func (s *SupportArticleFeedback) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// getVersionLocked looks up a version record. The caller must hold s.mu.
func (s *SupportArticleFeedback) getVersionLocked(articleID string, version int) (*versionRecord, bool) {
	byArticle := s.arts[articleID]
	if byArticle == nil {
		return nil, false
	}
	record := byArticle[version]
	return record, record != nil
}

// articleVersionView returns a value copy of the public ArticleVersion record.
func articleVersionView(v *versionRecord) ArticleVersion {
	return ArticleVersion{
		ArticleID:   v.ArticleID,
		Version:     v.Version,
		Lang:        v.Lang,
		State:       v.State,
		PublishedAt: v.PublishedAt,
		RetiredAt:   v.RetiredAt,
	}
}

// thresholdReached reports whether the negative count has met the hard threshold.
func (s *SupportArticleFeedback) thresholdReached(negative int) bool {
	if s.cfg.NegativeThreshold <= 0 {
		return negative > 0
	}
	return negative >= s.cfg.NegativeThreshold
}

// Publish makes a new article version available for ticket references.
func (s *SupportArticleFeedback) Publish(articleID string, version int, lang string) (ArticleVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if articleID == "" || version <= 0 || lang == "" {
		return ArticleVersion{}, ErrInvalidArticle
	}
	if s.arts == nil {
		s.arts = make(map[string]map[int]*versionRecord)
	}
	byArticle := s.arts[articleID]
	if byArticle == nil {
		byArticle = make(map[int]*versionRecord)
		s.arts[articleID] = byArticle
	}
	if existing, ok := byArticle[version]; ok {
		if existing.State == ArticleStateRetired {
			return ArticleVersion{}, ErrVersionRetired
		}
		return ArticleVersion{}, ErrVersionExists
	}

	record := &versionRecord{
		ArticleID:   articleID,
		Version:     version,
		Lang:        lang,
		State:       ArticleStatePublished,
		PublishedAt: s.now,
		Tally: VersionFeedbackTally{
			ArticleID: articleID,
			Version:   version,
			State:     TallyStateCollecting,
		},
		RefBy:    make(map[string]*VersionRef),
		Feedback: make(map[string]feedbackEntry),
	}
	byArticle[version] = record
	return articleVersionView(record), nil
}

// Bind records a ticket reference to one published article version.
func (s *SupportArticleFeedback) Bind(ticketID, articleID string, version int) (VersionRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.getVersionLocked(articleID, version)
	if !ok {
		return VersionRef{}, ErrVersionNotFound
	}

	// Idempotent re-bind: the original reference is returned and the count is unchanged.
	if ref, exists := record.RefBy[ticketID]; exists {
		return *ref, nil
	}

	switch record.State {
	case ArticleStateRetired:
		return VersionRef{}, ErrVersionRetired
	case ArticleStateReview:
		return VersionRef{}, ErrVersionInReview
	case ArticleStatePublished:
		// A published version accepts new references.
	default:
		return VersionRef{}, ErrVersionNotPublished
	}

	if len(record.Refs) >= s.cfg.MaxRefsPerVersion {
		return VersionRef{}, ErrRefLimit
	}

	ref := &VersionRef{
		TicketID:  ticketID,
		ArticleID: articleID,
		Version:   version,
		Lang:      record.Lang,
		State:     RefStateValid,
		BoundAt:   s.now,
	}
	record.Refs = append(record.Refs, ref)
	record.RefBy[ticketID] = ref
	return *ref, nil
}

// Feedback records one ticket's feedback against the version it referenced.
func (s *SupportArticleFeedback) Feedback(ticketID, articleID string, version int, negative bool) (VersionFeedbackTally, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.getVersionLocked(articleID, version)
	if !ok {
		return VersionFeedbackTally{}, ErrVersionNotFound
	}
	if _, referenced := record.RefBy[ticketID]; !referenced {
		return record.Tally, ErrNoReference
	}
	// The same ticket counts exactly once per version; retries are duplicates.
	if _, duplicated := record.Feedback[ticketID]; duplicated {
		return record.Tally, ErrFeedbackExists
	}
	if record.Tally.State == TallyStateFrozen {
		return record.Tally, ErrTallyFrozen
	}

	record.Tally.Total++
	if negative {
		record.Tally.Negative++
	} else {
		record.Tally.Positive++
	}
	record.Feedback[ticketID] = feedbackEntry{Negative: negative, At: s.now}

	// The stored-detail cap is a hard upper bound; overflow continues as sampling.
	if record.Tally.StoredRecords < s.cfg.MaxFeedbackPerVersion {
		record.Tally.StoredRecords++
	} else {
		record.Tally.Sampling = true
	}

	// Threshold judgement and the automatic move into retirement review happen in
	// the same critical section as the cumulative update.
	if record.State == ArticleStatePublished && s.thresholdReached(record.Tally.Negative) {
		record.Tally.State = TallyStateFrozen
		record.State = ArticleStateReview
	}

	return record.Tally, nil
}

// Threshold returns the feedback tally and threshold state for one version.
func (s *SupportArticleFeedback) Threshold(articleID string, version int) (VersionFeedbackTally, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.getVersionLocked(articleID, version)
	if !ok {
		return VersionFeedbackTally{}, ErrVersionNotFound
	}
	return record.Tally, nil
}

// Review opens the retirement review for a version that reached the threshold.
func (s *SupportArticleFeedback) Review(articleID string, version int) (VersionReview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.getVersionLocked(articleID, version)
	if !ok {
		return VersionReview{}, ErrVersionNotFound
	}
	if record.Review != nil {
		return *record.Review, nil
	}
	if !s.thresholdReached(record.Tally.Negative) {
		return VersionReview{}, ErrThresholdNotReached
	}

	if record.Tally.State != TallyStateFrozen {
		record.Tally.State = TallyStateFrozen
	}
	if record.State == ArticleStatePublished {
		record.State = ArticleStateReview
	}

	review := &VersionReview{
		ArticleID: articleID,
		Version:   version,
		OpenedAt:  s.now,
		Negative:  record.Tally.Negative,
		State:     ReviewStateOpen,
	}
	record.Review = review
	return *review, nil
}

// Retire moves a reviewed version into the terminal retired state.
func (s *SupportArticleFeedback) Retire(articleID string, version int) (ArticleVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.getVersionLocked(articleID, version)
	if !ok {
		return ArticleVersion{}, ErrVersionNotFound
	}
	if record.Review == nil || record.Review.State != ReviewStateOpen {
		return ArticleVersion{}, ErrReviewRequired
	}

	record.State = ArticleStateRetired
	record.RetiredAt = s.now
	record.Review.State = ReviewStateRetired
	for _, ref := range record.Refs {
		ref.State = RefStateReadOnly
	}
	return articleVersionView(record), nil
}

// Recommend returns the highest published version for one language.
func (s *SupportArticleFeedback) Recommend(articleID, lang string) (ArticleVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var best *versionRecord
	for _, record := range s.arts[articleID] {
		if record.Lang != lang || record.State != ArticleStatePublished {
			continue
		}
		if best == nil || record.Version > best.Version {
			best = record
		}
	}
	if best == nil {
		return ArticleVersion{}, ErrNoPublishedVersion
	}
	return articleVersionView(best), nil
}

// References returns the ticket references bound to one version.
func (s *SupportArticleFeedback) References(articleID string, version int) []VersionRef {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.getVersionLocked(articleID, version)
	if !ok {
		return nil
	}
	refs := make([]VersionRef, 0, len(record.Refs))
	for _, ref := range record.Refs {
		refs = append(refs, *ref)
	}
	return refs
}

// Tally returns the feedback tally for one version when it exists.
func (s *SupportArticleFeedback) Tally(articleID string, version int) (VersionFeedbackTally, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.getVersionLocked(articleID, version)
	if !ok {
		return VersionFeedbackTally{}, false
	}
	return record.Tally, true
}

// VersionState returns a copy of one article version record.
func (s *SupportArticleFeedback) VersionState(articleID string, version int) (ArticleVersion, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.getVersionLocked(articleID, version)
	if !ok {
		return ArticleVersion{}, false
	}
	return articleVersionView(record), true
}

// snapshotPayload is the serialised ledger envelope.
type snapshotPayload struct {
	Magic    string            `json:"magic"`
	Format   int               `json:"format"`
	Clock    time.Time         `json:"clock"`
	Articles []snapshotArticle `json:"articles"`
}

type snapshotArticle struct {
	ArticleID string            `json:"article_id"`
	Versions  []snapshotVersion `json:"versions"`
}

type snapshotVersion struct {
	ArticleID       string                   `json:"article_id"`
	Version         int                      `json:"version"`
	Lang            string                   `json:"lang"`
	State           string                   `json:"state"`
	PublishedAt     time.Time                `json:"published_at"`
	RetiredAt       time.Time                `json:"retired_at"`
	Tally           VersionFeedbackTally     `json:"tally"`
	Review          *VersionReview           `json:"review,omitempty"`
	Refs            []VersionRef             `json:"refs"`
	FeedbackTickets []snapshotFeedbackTicket `json:"feedback_tickets"`
}

type snapshotFeedbackTicket struct {
	TicketID string `json:"ticket_id"`
	Negative bool   `json:"negative"`
}

// Snapshot serialises the ledger for recovery.
func (s *SupportArticleFeedback) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	payload := snapshotPayload{
		Magic:  snapshotMagic,
		Format: snapshotFormatVersion,
		Clock:  s.now,
	}

	articleIDs := make([]string, 0, len(s.arts))
	for articleID := range s.arts {
		articleIDs = append(articleIDs, articleID)
	}
	sort.Strings(articleIDs)

	for _, articleID := range articleIDs {
		byVersion := s.arts[articleID]
		articleSnapshot := snapshotArticle{ArticleID: articleID}

		versions := make([]int, 0, len(byVersion))
		for version := range byVersion {
			versions = append(versions, version)
		}
		sort.Ints(versions)

		for _, version := range versions {
			record := byVersion[version]
			versionSnapshot := snapshotVersion{
				ArticleID:       record.ArticleID,
				Version:         record.Version,
				Lang:            record.Lang,
				State:           record.State,
				PublishedAt:     record.PublishedAt,
				RetiredAt:       record.RetiredAt,
				Tally:           record.Tally,
				Review:          record.Review,
				Refs:            make([]VersionRef, 0, len(record.Refs)),
				FeedbackTickets: make([]snapshotFeedbackTicket, 0, len(record.Feedback)),
			}
			for _, ref := range record.Refs {
				versionSnapshot.Refs = append(versionSnapshot.Refs, *ref)
			}

			ticketIDs := make([]string, 0, len(record.Feedback))
			for ticketID := range record.Feedback {
				ticketIDs = append(ticketIDs, ticketID)
			}
			sort.Strings(ticketIDs)
			for _, ticketID := range ticketIDs {
				entry := record.Feedback[ticketID]
				versionSnapshot.FeedbackTickets = append(versionSnapshot.FeedbackTickets, snapshotFeedbackTicket{
					TicketID: ticketID,
					Negative: entry.Negative,
				})
			}

			articleSnapshot.Versions = append(articleSnapshot.Versions, versionSnapshot)
		}
		payload.Articles = append(payload.Articles, articleSnapshot)
	}

	return json.Marshal(payload)
}

// Restore replaces the ledger content with a snapshot payload.
func (s *SupportArticleFeedback) Restore(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic || payload.Format != snapshotFormatVersion {
		return ErrBadSnapshot
	}

	// Build the replacement state entirely before touching the live ledger so
	// that a corrupt payload leaves the existing content unchanged.
	restoredArts := make(map[string]map[int]*versionRecord, len(payload.Articles))
	for _, articleSnapshot := range payload.Articles {
		if articleSnapshot.ArticleID == "" {
			return ErrBadSnapshot
		}
		restoredVersions := make(map[int]*versionRecord, len(articleSnapshot.Versions))

		for _, versionSnapshot := range articleSnapshot.Versions {
			if versionSnapshot.Version <= 0 ||
				versionSnapshot.Lang == "" ||
				versionSnapshot.ArticleID != articleSnapshot.ArticleID {
				return ErrBadSnapshot
			}
			if !isKnownArticleState(versionSnapshot.State) {
				return ErrBadSnapshot
			}

			tally := versionSnapshot.Tally
			if tally.ArticleID != versionSnapshot.ArticleID || tally.Version != versionSnapshot.Version {
				return ErrBadSnapshot
			}
			if tally.Positive < 0 || tally.Negative < 0 || tally.Total < 0 || tally.StoredRecords < 0 {
				return ErrBadSnapshot
			}
			if tally.Positive+tally.Negative != tally.Total || tally.StoredRecords > tally.Total {
				return ErrBadSnapshot
			}
			if tally.State != TallyStateCollecting && tally.State != TallyStateFrozen {
				return ErrBadSnapshot
			}

			feedback := make(map[string]feedbackEntry, len(versionSnapshot.FeedbackTickets))
			negativeTickets := 0
			for _, ticket := range versionSnapshot.FeedbackTickets {
				if ticket.TicketID == "" {
					return ErrBadSnapshot
				}
				if _, exists := feedback[ticket.TicketID]; exists {
					return ErrBadSnapshot
				}
				feedback[ticket.TicketID] = feedbackEntry{Negative: ticket.Negative}
				if ticket.Negative {
					negativeTickets++
				}
			}
			if len(feedback) != tally.Total || negativeTickets != tally.Negative {
				return ErrBadSnapshot
			}

			refs := make([]*VersionRef, 0, len(versionSnapshot.Refs))
			refByTicket := make(map[string]*VersionRef, len(versionSnapshot.Refs))
			for _, refValue := range versionSnapshot.Refs {
				if refValue.TicketID == "" ||
					refValue.ArticleID != versionSnapshot.ArticleID ||
					refValue.Version != versionSnapshot.Version ||
					refValue.Lang != versionSnapshot.Lang {
					return ErrBadSnapshot
				}
				if refValue.State != RefStateValid && refValue.State != RefStateReadOnly {
					return ErrBadSnapshot
				}
				if _, exists := refByTicket[refValue.TicketID]; exists {
					return ErrBadSnapshot
				}
				ref := refValue
				refs = append(refs, &ref)
				refByTicket[ref.TicketID] = &ref
			}
			if versionSnapshot.State == ArticleStateRetired {
				for _, ref := range refs {
					ref.State = RefStateReadOnly
				}
			}

			var review *VersionReview
			if versionSnapshot.Review != nil {
				reviewCopy := *versionSnapshot.Review
				if reviewCopy.ArticleID != versionSnapshot.ArticleID || reviewCopy.Version != versionSnapshot.Version {
					return ErrBadSnapshot
				}
				if reviewCopy.State != ReviewStateOpen && reviewCopy.State != ReviewStateRetired {
					return ErrBadSnapshot
				}
				review = &reviewCopy
			}

			restoredVersions[versionSnapshot.Version] = &versionRecord{
				ArticleID:   versionSnapshot.ArticleID,
				Version:     versionSnapshot.Version,
				Lang:        versionSnapshot.Lang,
				State:       versionSnapshot.State,
				PublishedAt: versionSnapshot.PublishedAt,
				RetiredAt:   versionSnapshot.RetiredAt,
				Tally:       tally,
				Review:      review,
				Refs:        refs,
				RefBy:       refByTicket,
				Feedback:    feedback,
			}
		}
		restoredArts[articleSnapshot.ArticleID] = restoredVersions
	}

	s.arts = restoredArts
	s.now = payload.Clock
	return nil
}

// isKnownArticleState reports whether state is one of the lifecycle states.
func isKnownArticleState(state string) bool {
	switch state {
	case ArticleStateDraft, ArticleStatePublished, ArticleStateReview, ArticleStateRetired:
		return true
	default:
		return false
	}
}
