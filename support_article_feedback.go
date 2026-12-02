package task

import (
	"errors"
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

// SupportArticleFeedback governs versioned references, feedback tallies and retirement.
type SupportArticleFeedback struct {
	cfg FeedbackConfig
}

// NewSupportArticleFeedback builds an empty ledger with the given limits.
func NewSupportArticleFeedback(cfg FeedbackConfig) *SupportArticleFeedback {
	return &SupportArticleFeedback{cfg: cfg}
}

// Config returns the limits the ledger was built with.
func (s *SupportArticleFeedback) Config() FeedbackConfig {
	return s.cfg
}

// SetNow moves the ledger clock used for publish, bind and review timestamps.
func (s *SupportArticleFeedback) SetNow(now time.Time) {
}

// Publish makes a new article version available for ticket references.
func (s *SupportArticleFeedback) Publish(articleID string, version int, lang string) (ArticleVersion, error) {
	return ArticleVersion{}, errNotImplemented
}

// Bind records a ticket reference to one published article version.
func (s *SupportArticleFeedback) Bind(ticketID, articleID string, version int) (VersionRef, error) {
	return VersionRef{}, errNotImplemented
}

// Feedback records one ticket's feedback against the version it referenced.
func (s *SupportArticleFeedback) Feedback(ticketID, articleID string, version int, negative bool) (VersionFeedbackTally, error) {
	return VersionFeedbackTally{}, errNotImplemented
}

// Threshold returns the feedback tally and threshold state for one version.
func (s *SupportArticleFeedback) Threshold(articleID string, version int) (VersionFeedbackTally, error) {
	return VersionFeedbackTally{}, errNotImplemented
}

// Review opens the retirement review for a version that reached the threshold.
func (s *SupportArticleFeedback) Review(articleID string, version int) (VersionReview, error) {
	return VersionReview{}, errNotImplemented
}

// Retire moves a reviewed version into the terminal retired state.
func (s *SupportArticleFeedback) Retire(articleID string, version int) (ArticleVersion, error) {
	return ArticleVersion{}, errNotImplemented
}

// Recommend returns the highest published version for one language.
func (s *SupportArticleFeedback) Recommend(articleID, lang string) (ArticleVersion, error) {
	return ArticleVersion{}, errNotImplemented
}

// References returns the ticket references bound to one version.
func (s *SupportArticleFeedback) References(articleID string, version int) []VersionRef {
	return nil
}

// Tally returns the feedback tally for one version when it exists.
func (s *SupportArticleFeedback) Tally(articleID string, version int) (VersionFeedbackTally, bool) {
	return VersionFeedbackTally{}, false
}

// VersionState returns a copy of one article version record.
func (s *SupportArticleFeedback) VersionState(articleID string, version int) (ArticleVersion, bool) {
	return ArticleVersion{}, false
}

// Snapshot serialises the ledger for recovery.
func (s *SupportArticleFeedback) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the ledger content with a snapshot payload.
func (s *SupportArticleFeedback) Restore(data []byte) error {
	return errNotImplemented
}
