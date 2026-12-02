package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-support-10"
)

var supportBase = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func newSupportLedger(t *testing.T, threshold, refs, feedback int) *impl.SupportArticleFeedback {
	t.Helper()
	return impl.NewSupportArticleFeedback(impl.FeedbackConfig{
		NegativeThreshold:     threshold,
		MaxRefsPerVersion:     refs,
		MaxFeedbackPerVersion: feedback,
	})
}

func mustPublishVersion(t *testing.T, s *impl.SupportArticleFeedback, articleID string, version int, lang string) impl.ArticleVersion {
	t.Helper()
	v, err := s.Publish(articleID, version, lang)
	if err != nil {
		t.Fatalf("Publish(%q, %d, %q) error: %v", articleID, version, lang, err)
	}
	return v
}

func mustBindVersion(t *testing.T, s *impl.SupportArticleFeedback, ticketID, articleID string, version int) impl.VersionRef {
	t.Helper()
	ref, err := s.Bind(ticketID, articleID, version)
	if err != nil {
		t.Fatalf("Bind(%q, %q, %d) error: %v", ticketID, articleID, version, err)
	}
	return ref
}

func TestPublishVersionStartsPublished(t *testing.T) {
	s := newSupportLedger(t, 2, 10, 10)
	s.SetNow(supportBase)
	v := mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	if v.State != impl.ArticleStatePublished {
		t.Fatalf("published state = %q, want %q", v.State, impl.ArticleStatePublished)
	}
	if v.Lang != "zh-Hans" || !v.PublishedAt.Equal(supportBase) {
		t.Fatalf("published record = %+v, want lang zh-Hans at %v", v, supportBase)
	}
	if _, err := s.Publish("kb-1", 1, "zh-Hans"); !errors.Is(err, impl.ErrVersionExists) {
		t.Fatalf("duplicate publish error = %v, want %v", err, impl.ErrVersionExists)
	}
	if _, err := s.Publish("", 2, "zh-Hans"); !errors.Is(err, impl.ErrInvalidArticle) {
		t.Fatalf("empty article error = %v, want %v", err, impl.ErrInvalidArticle)
	}
}

func TestBindReferenceKeepsVersion(t *testing.T) {
	s := newSupportLedger(t, 2, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	ref := mustBindVersion(t, s, "t-1", "kb-1", 1)
	if ref.Version != 1 || ref.ArticleID != "kb-1" || ref.Lang != "zh-Hans" {
		t.Fatalf("reference = %+v, want article kb-1 version 1", ref)
	}
	if ref.State != impl.RefStateValid {
		t.Fatalf("reference state = %q, want %q", ref.State, impl.RefStateValid)
	}
	if !ref.BoundAt.Equal(supportBase) {
		t.Fatalf("reference bound at %v, want %v", ref.BoundAt, supportBase)
	}
	if _, err := s.Bind("t-1", "kb-1", 9); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("bind unknown version error = %v, want %v", err, impl.ErrVersionNotFound)
	}
}

func TestBindReferenceLimitEnforced(t *testing.T) {
	s := newSupportLedger(t, 2, 1, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	mustBindVersion(t, s, "t-1", "kb-1", 1)
	if _, err := s.Bind("t-2", "kb-1", 1); !errors.Is(err, impl.ErrRefLimit) {
		t.Fatalf("second reference error = %v, want %v", err, impl.ErrRefLimit)
	}
}

func TestBindDuringReviewRejected(t *testing.T) {
	s := newSupportLedger(t, 1, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	mustBindVersion(t, s, "t-1", "kb-1", 1)
	if _, err := s.Feedback("t-1", "kb-1", 1, true); err != nil {
		t.Fatalf("Feedback error: %v", err)
	}
	if _, err := s.Bind("t-2", "kb-1", 1); !errors.Is(err, impl.ErrVersionInReview) {
		t.Fatalf("bind during review error = %v, want %v", err, impl.ErrVersionInReview)
	}
}

func TestBindRetiredVersionRejected(t *testing.T) {
	s := newSupportLedger(t, 1, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	mustBindVersion(t, s, "t-1", "kb-1", 1)
	if _, err := s.Feedback("t-1", "kb-1", 1, true); err != nil {
		t.Fatalf("Feedback error: %v", err)
	}
	if _, err := s.Review("kb-1", 1); err != nil {
		t.Fatalf("Review error: %v", err)
	}
	if _, err := s.Retire("kb-1", 1); err != nil {
		t.Fatalf("Retire error: %v", err)
	}
	if _, err := s.Bind("t-2", "kb-1", 1); !errors.Is(err, impl.ErrVersionRetired) {
		t.Fatalf("bind retired version error = %v, want %v", err, impl.ErrVersionRetired)
	}
}

func TestFeedbackRequiresReference(t *testing.T) {
	s := newSupportLedger(t, 2, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	if _, err := s.Feedback("t-1", "kb-1", 1, true); !errors.Is(err, impl.ErrNoReference) {
		t.Fatalf("feedback without reference error = %v, want %v", err, impl.ErrNoReference)
	}
}

func TestFeedbackIsolatedPerVersion(t *testing.T) {
	s := newSupportLedger(t, 5, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	mustPublishVersion(t, s, "kb-1", 2, "zh-Hans")
	mustBindVersion(t, s, "t-1", "kb-1", 1)
	mustBindVersion(t, s, "t-2", "kb-1", 2)
	if _, err := s.Feedback("t-1", "kb-1", 1, true); err != nil {
		t.Fatalf("Feedback v1 error: %v", err)
	}
	v1, ok := s.Tally("kb-1", 1)
	if !ok || v1.Negative != 1 {
		t.Fatalf("v1 tally = %+v ok=%v, want negative 1", v1, ok)
	}
	v2, ok := s.Tally("kb-1", 2)
	if !ok || v2.Negative != 0 || v2.Total != 0 {
		t.Fatalf("v2 tally = %+v ok=%v, want empty tally", v2, ok)
	}
}

func TestFeedbackSameTicketCountsOnce(t *testing.T) {
	s := newSupportLedger(t, 5, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	mustBindVersion(t, s, "t-1", "kb-1", 1)
	if _, err := s.Feedback("t-1", "kb-1", 1, true); err != nil {
		t.Fatalf("first Feedback error: %v", err)
	}
	if _, err := s.Feedback("t-1", "kb-1", 1, true); !errors.Is(err, impl.ErrFeedbackExists) {
		t.Fatalf("second Feedback error = %v, want %v", err, impl.ErrFeedbackExists)
	}
	tally, ok := s.Tally("kb-1", 1)
	if !ok || tally.Negative != 1 || tally.Total != 1 {
		t.Fatalf("tally after duplicate = %+v ok=%v, want negative 1 total 1", tally, ok)
	}
}

func TestFeedbackOverflowGoesSampling(t *testing.T) {
	s := newSupportLedger(t, 10, 10, 2)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	for _, ticket := range []string{"t-1", "t-2", "t-3"} {
		mustBindVersion(t, s, ticket, "kb-1", 1)
		if _, err := s.Feedback(ticket, "kb-1", 1, false); err != nil {
			t.Fatalf("Feedback(%q) error: %v", ticket, err)
		}
	}
	tally, ok := s.Tally("kb-1", 1)
	if !ok {
		t.Fatalf("tally not found after three feedback entries")
	}
	if tally.Total != 3 || tally.StoredRecords != 2 || !tally.Sampling {
		t.Fatalf("tally = %+v, want total 3 stored 2 sampling true", tally)
	}
}

func TestFeedbackThresholdEntersReview(t *testing.T) {
	s := newSupportLedger(t, 2, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	mustBindVersion(t, s, "t-1", "kb-1", 1)
	mustBindVersion(t, s, "t-2", "kb-1", 1)
	mustBindVersion(t, s, "t-3", "kb-1", 1)
	if _, err := s.Feedback("t-1", "kb-1", 1, true); err != nil {
		t.Fatalf("first negative error: %v", err)
	}
	tally, err := s.Feedback("t-2", "kb-1", 1, true)
	if err != nil {
		t.Fatalf("second negative error: %v", err)
	}
	if tally.State != impl.TallyStateFrozen || tally.Negative != 2 {
		t.Fatalf("tally at threshold = %+v, want frozen negative 2", tally)
	}
	version, ok := s.VersionState("kb-1", 1)
	if !ok || version.State != impl.ArticleStateReview {
		t.Fatalf("version at threshold = %+v ok=%v, want state %q", version, ok, impl.ArticleStateReview)
	}
	if _, err := s.Feedback("t-3", "kb-1", 1, true); !errors.Is(err, impl.ErrTallyFrozen) {
		t.Fatalf("feedback after freeze error = %v, want %v", err, impl.ErrTallyFrozen)
	}
}

func TestReviewRequiresThreshold(t *testing.T) {
	s := newSupportLedger(t, 2, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	if _, err := s.Review("kb-1", 1); !errors.Is(err, impl.ErrThresholdNotReached) {
		t.Fatalf("review below threshold error = %v, want %v", err, impl.ErrThresholdNotReached)
	}
}

func TestRetireFromReviewMakesReferencesReadOnly(t *testing.T) {
	s := newSupportLedger(t, 1, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	mustBindVersion(t, s, "t-1", "kb-1", 1)
	if _, err := s.Feedback("t-1", "kb-1", 1, true); err != nil {
		t.Fatalf("Feedback error: %v", err)
	}
	review, err := s.Review("kb-1", 1)
	if err != nil {
		t.Fatalf("Review error: %v", err)
	}
	if review.State != impl.ReviewStateOpen || review.Negative != 1 || !review.OpenedAt.Equal(supportBase) {
		t.Fatalf("review record = %+v, want open with one negative", review)
	}
	retired, err := s.Retire("kb-1", 1)
	if err != nil {
		t.Fatalf("Retire error: %v", err)
	}
	if retired.State != impl.ArticleStateRetired || !retired.RetiredAt.Equal(supportBase) {
		t.Fatalf("retired version = %+v, want retired at %v", retired, supportBase)
	}
	refs := s.References("kb-1", 1)
	if len(refs) != 1 || refs[0].State != impl.RefStateReadOnly {
		t.Fatalf("references after retire = %+v, want one read-only", refs)
	}
	if _, err := s.Publish("kb-1", 1, "zh-Hans"); !errors.Is(err, impl.ErrVersionRetired) {
		t.Fatalf("republish retired version error = %v, want %v", err, impl.ErrVersionRetired)
	}
}

func TestRetireRequiresReview(t *testing.T) {
	s := newSupportLedger(t, 1, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	if _, err := s.Retire("kb-1", 1); !errors.Is(err, impl.ErrReviewRequired) {
		t.Fatalf("retire without review error = %v, want %v", err, impl.ErrReviewRequired)
	}
}

func TestRecommendExcludesRetiredVersion(t *testing.T) {
	s := newSupportLedger(t, 1, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	mustPublishVersion(t, s, "kb-1", 2, "zh-Hans")
	mustBindVersion(t, s, "t-1", "kb-1", 1)
	if _, err := s.Feedback("t-1", "kb-1", 1, true); err != nil {
		t.Fatalf("Feedback error: %v", err)
	}
	if _, err := s.Review("kb-1", 1); err != nil {
		t.Fatalf("Review error: %v", err)
	}
	if _, err := s.Retire("kb-1", 1); err != nil {
		t.Fatalf("Retire error: %v", err)
	}
	rec, err := s.Recommend("kb-1", "zh-Hans")
	if err != nil {
		t.Fatalf("Recommend error: %v", err)
	}
	if rec.Version != 2 {
		t.Fatalf("recommended version = %d, want 2", rec.Version)
	}
	if _, err := s.Recommend("kb-1", "fr-FR"); !errors.Is(err, impl.ErrNoPublishedVersion) {
		t.Fatalf("recommend missing language error = %v, want %v", err, impl.ErrNoPublishedVersion)
	}
}

func TestSnapshotRestoreKeepsFeedbackLedger(t *testing.T) {
	s := newSupportLedger(t, 5, 10, 10)
	s.SetNow(supportBase)
	mustPublishVersion(t, s, "kb-1", 1, "zh-Hans")
	mustBindVersion(t, s, "t-1", "kb-1", 1)
	if _, err := s.Feedback("t-1", "kb-1", 1, true); err != nil {
		t.Fatalf("Feedback error: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}
	restored := newSupportLedger(t, 5, 10, 10)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	refs := restored.References("kb-1", 1)
	if len(refs) != 1 || refs[0].TicketID != "t-1" {
		t.Fatalf("restored references = %+v, want ticket t-1", refs)
	}
	tally, ok := restored.Tally("kb-1", 1)
	if !ok || tally.Negative != 1 {
		t.Fatalf("restored tally = %+v ok=%v, want negative 1", tally, ok)
	}
	if err := restored.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want %v", err, impl.ErrBadSnapshot)
	}
}
