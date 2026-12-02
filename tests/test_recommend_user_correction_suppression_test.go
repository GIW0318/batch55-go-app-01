package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-recommend-10"
)

func corrTime(day, hour int) time.Time {
	return time.Date(2026, 6, day, hour, 0, 0, 0, time.UTC)
}

func corrSubmit(t *testing.T, s *impl.RecommendUserCorrectionSuppression, id, source, value string, createdAt time.Time) {
	t.Helper()
	err := s.SubmitAssertion(impl.Assertion{
		ID:        id,
		UserID:    "u1",
		Dimension: "母婴",
		Source:    source,
		Value:     value,
		CreatedAt: createdAt,
	})
	if err != nil {
		t.Fatalf("submit assertion %s: %v", id, err)
	}
}

func corrDeclare(t *testing.T, s *impl.RecommendUserCorrectionSuppression, id, value string, declared, expires time.Time) impl.Correction {
	t.Helper()
	c, err := s.DeclareCorrection(impl.Correction{
		ID:             id,
		UserID:         "u1",
		Dimension:      "母婴",
		CorrectedValue: value,
		DeclaredAt:     declared,
		ExpiresAt:      expires,
	})
	if err != nil {
		t.Fatalf("declare correction %s: %v", id, err)
	}
	return c
}

func corrContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestSubmitAssertionRejectsDuplicate(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	a := impl.Assertion{ID: "a1", UserID: "u1", Dimension: "母婴", Source: "浏览", Value: "奶粉", CreatedAt: corrTime(1, 9)}
	if err := s.SubmitAssertion(a); err != nil {
		t.Fatalf("submit assertion: %v", err)
	}
	if err := s.SubmitAssertion(a); !errors.Is(err, impl.ErrAssertionExists) {
		t.Fatalf("duplicate assertion error = %v, want ErrAssertionExists", err)
	}
}

func TestSubmitAssertionRejectsInvalidFields(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	err := s.SubmitAssertion(impl.Assertion{ID: "a1", UserID: "u1", Dimension: "", Value: "奶粉", CreatedAt: corrTime(1, 9)})
	if !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("error = %v, want ErrInvalidArgument", err)
	}
}

func TestSuppressionSetOnlyCapturesExistingAssertions(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	corrSubmit(t, s, "a2", "搜索", "纸尿裤", corrTime(3, 9))
	c := corrDeclare(t, s, "c1", "暂不关注母婴", corrTime(2, 9), corrTime(5, 9))
	set, err := s.SuppressionSet(c.ID)
	if err != nil {
		t.Fatalf("suppression set: %v", err)
	}
	if len(set) != 1 || set[0] != "a1" {
		t.Fatalf("suppression set = %v, want [a1]", set)
	}
	if corrContains(set, "a2") {
		t.Fatalf("suppression set = %v, later assertion a2 leaked in", set)
	}
}

func TestVisibleAssertionsEmptyDuringCorrection(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	c := corrDeclare(t, s, "c1", "暂不关注母婴", corrTime(2, 9), corrTime(5, 9))
	visible, err := s.VisibleAssertions("u1", "母婴", corrTime(3, 9))
	if err != nil {
		t.Fatalf("visible assertions: %v", err)
	}
	if len(visible) != 0 {
		t.Fatalf("visible = %v, want empty set", visible)
	}
	for _, id := range visible {
		if id == "" {
			t.Fatalf("visible set contains an empty placeholder")
		}
	}
	value, ok, err := s.CorrectedValue("u1", "母婴", corrTime(3, 9))
	if err != nil {
		t.Fatalf("corrected value: %v", err)
	}
	if !ok || value != "暂不关注母婴" {
		t.Fatalf("corrected value = %q ok=%v, want the correction", value, ok)
	}
	if c.ID == "" {
		t.Fatalf("correction id is empty")
	}
}

func TestVisibleAssertionsBeforeDeclaration(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	corrDeclare(t, s, "c1", "暂不关注母婴", corrTime(3, 9), corrTime(5, 9))
	visible, err := s.VisibleAssertions("u1", "母婴", corrTime(2, 9))
	if err != nil {
		t.Fatalf("visible assertions: %v", err)
	}
	if len(visible) != 1 || visible[0] != "a1" {
		t.Fatalf("visible = %v, want [a1] before declaration", visible)
	}
	_, ok, err := s.CorrectedValue("u1", "母婴", corrTime(2, 9))
	if err != nil {
		t.Fatalf("corrected value: %v", err)
	}
	if ok {
		t.Fatalf("correction reported active before its declaration")
	}
}

func TestExpireCorrectionBeforeDueTimeIsRejected(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	c := corrDeclare(t, s, "c1", "暂不关注母婴", corrTime(2, 9), corrTime(5, 9))
	if _, err := s.ExpireCorrection(c.ID, corrTime(4, 9)); !errors.Is(err, impl.ErrNotYetExpired) {
		t.Fatalf("expire early error = %v, want ErrNotYetExpired", err)
	}
	active, ok, err := s.ActiveCorrection("u1", "母婴")
	if err != nil {
		t.Fatalf("active correction: %v", err)
	}
	if !ok || active.ID != c.ID {
		t.Fatalf("active correction = %+v ok=%v, want %q", active, ok, c.ID)
	}
}

func TestExpireCorrectionExcludesSuppressedAssertions(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	c := corrDeclare(t, s, "c1", "暂不关注母婴", corrTime(2, 9), corrTime(5, 9))
	count, err := s.ExpireCorrection(c.ID, corrTime(6, 9))
	if err != nil {
		t.Fatalf("expire correction: %v", err)
	}
	if count != 1 {
		t.Fatalf("excluded count = %d, want 1", count)
	}
	visible, err := s.VisibleAssertions("u1", "母婴", corrTime(6, 9))
	if err != nil {
		t.Fatalf("visible assertions: %v", err)
	}
	if len(visible) != 0 {
		t.Fatalf("visible = %v, suppressed assertion came back", visible)
	}
	excluded, err := s.PermanentExclusions("u1", "母婴")
	if err != nil {
		t.Fatalf("permanent exclusions: %v", err)
	}
	if len(excluded) != 1 || excluded[0] != "a1" {
		t.Fatalf("exclusions = %v, want [a1]", excluded)
	}
	if !s.IsExcluded("a1") {
		t.Fatalf("a1 is not reported as permanently excluded")
	}
}

func TestAssertionArrivedDuringSuppressionParticipatesAfterExpiry(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	c := corrDeclare(t, s, "c1", "暂不关注母婴", corrTime(2, 9), corrTime(5, 9))
	corrSubmit(t, s, "a2", "搜索", "婴儿车", corrTime(3, 9))
	if _, err := s.ExpireCorrection(c.ID, corrTime(6, 9)); err != nil {
		t.Fatalf("expire correction: %v", err)
	}
	visible, err := s.VisibleAssertions("u1", "母婴", corrTime(6, 9))
	if err != nil {
		t.Fatalf("visible assertions: %v", err)
	}
	if len(visible) != 1 || visible[0] != "a2" {
		t.Fatalf("visible = %v, want [a2]", visible)
	}
	_, ok, err := s.CorrectedValue("u1", "母婴", corrTime(6, 9))
	if err != nil {
		t.Fatalf("corrected value: %v", err)
	}
	if ok {
		t.Fatalf("correction still active after expiry")
	}
}

func TestRevokeCorrectionLiftsSuppression(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	c := corrDeclare(t, s, "c1", "暂不关注母婴", corrTime(2, 9), corrTime(5, 9))
	corrSubmit(t, s, "a2", "搜索", "婴儿车", corrTime(3, 9))
	if err := s.RevokeCorrection(c.ID, corrTime(4, 9)); err != nil {
		t.Fatalf("revoke correction: %v", err)
	}
	visible, err := s.VisibleAssertions("u1", "母婴", corrTime(4, 9))
	if err != nil {
		t.Fatalf("visible assertions: %v", err)
	}
	if len(visible) != 2 || !corrContains(visible, "a1") || !corrContains(visible, "a2") {
		t.Fatalf("visible = %v, want both assertions", visible)
	}
	excluded, err := s.PermanentExclusions("u1", "母婴")
	if err != nil {
		t.Fatalf("permanent exclusions: %v", err)
	}
	if len(excluded) != 0 {
		t.Fatalf("exclusions = %v, want none after revoke", excluded)
	}
}

func TestRevokeAfterExpiryIsRejected(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	c := corrDeclare(t, s, "c1", "暂不关注母婴", corrTime(2, 9), corrTime(5, 9))
	count, err := s.ExpireCorrection(c.ID, corrTime(6, 9))
	if err != nil {
		t.Fatalf("expire correction: %v", err)
	}
	if count != 1 {
		t.Fatalf("excluded count = %d, want 1", count)
	}
	if err := s.RevokeCorrection(c.ID, corrTime(7, 9)); !errors.Is(err, impl.ErrCorrectionState) {
		t.Fatalf("revoke after expiry error = %v, want ErrCorrectionState", err)
	}
	excluded, err := s.PermanentExclusions("u1", "母婴")
	if err != nil {
		t.Fatalf("permanent exclusions: %v", err)
	}
	if len(excluded) != 1 || excluded[0] != "a1" {
		t.Fatalf("exclusions = %v, want [a1] kept after rejected revoke", excluded)
	}
	if !s.IsExcluded("a1") {
		t.Fatalf("a1 lost its permanent exclusion after rejected revoke")
	}
}

func TestAssertionExpiryDoesNotEndCorrection(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	c := corrDeclare(t, s, "c1", "暂不关注母婴", corrTime(2, 9), corrTime(5, 9))
	if err := s.ExpireAssertion("a1", corrTime(3, 9)); err != nil {
		t.Fatalf("expire assertion: %v", err)
	}
	value, ok, err := s.CorrectedValue("u1", "母婴", corrTime(4, 9))
	if err != nil {
		t.Fatalf("corrected value: %v", err)
	}
	if !ok || value != "暂不关注母婴" {
		t.Fatalf("corrected value = %q ok=%v, want correction still in force", value, ok)
	}
	count, err := s.ExpireCorrection(c.ID, corrTime(6, 9))
	if err != nil {
		t.Fatalf("expire correction: %v", err)
	}
	if count != 1 {
		t.Fatalf("excluded count = %d, want 1", count)
	}
}

func TestExpiredAssertionStaysHiddenAfterRevoke(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	corrSubmit(t, s, "a2", "搜索", "婴儿车", corrTime(2, 9))
	c := corrDeclare(t, s, "c1", "暂不关注母婴", corrTime(3, 9), corrTime(6, 9))
	if err := s.ExpireAssertion("a1", corrTime(4, 9)); err != nil {
		t.Fatalf("expire assertion: %v", err)
	}
	if err := s.RevokeCorrection(c.ID, corrTime(5, 9)); err != nil {
		t.Fatalf("revoke correction: %v", err)
	}
	visible, err := s.VisibleAssertions("u1", "母婴", corrTime(5, 9))
	if err != nil {
		t.Fatalf("visible assertions: %v", err)
	}
	if len(visible) != 1 || visible[0] != "a2" {
		t.Fatalf("visible = %v, want only a2", visible)
	}
}

func TestRemoveAssertionHidesIt(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	if err := s.RemoveAssertion("ghost"); !errors.Is(err, impl.ErrAssertionNotFound) {
		t.Fatalf("remove unknown error = %v, want ErrAssertionNotFound", err)
	}
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	if err := s.RemoveAssertion("a1"); err != nil {
		t.Fatalf("remove assertion: %v", err)
	}
	status, err := s.AssertionStatus("a1")
	if err != nil {
		t.Fatalf("assertion status: %v", err)
	}
	if status != impl.AssertionStatusRemoved {
		t.Fatalf("status = %q, want removed", status)
	}
	visible, err := s.VisibleAssertions("u1", "母婴", corrTime(2, 9))
	if err != nil {
		t.Fatalf("visible assertions: %v", err)
	}
	if len(visible) != 0 {
		t.Fatalf("visible = %v, want none after removal", visible)
	}
}

func TestExpireCorrectionTwiceIsRejected(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(1, 9))
	c := corrDeclare(t, s, "c1", "暂不关注母婴", corrTime(2, 9), corrTime(5, 9))
	if _, err := s.ExpireCorrection(c.ID, corrTime(6, 9)); err != nil {
		t.Fatalf("first expire: %v", err)
	}
	if _, err := s.ExpireCorrection(c.ID, corrTime(7, 9)); !errors.Is(err, impl.ErrCorrectionState) {
		t.Fatalf("second expire error = %v, want ErrCorrectionState", err)
	}
}

func TestFutureAssertionIsNotVisibleEarlier(t *testing.T) {
	s := impl.NewRecommendUserCorrectionSuppression()
	corrSubmit(t, s, "a1", "浏览", "奶粉", corrTime(3, 9))
	visible, err := s.VisibleAssertions("u1", "母婴", corrTime(2, 9))
	if err != nil {
		t.Fatalf("visible assertions: %v", err)
	}
	if len(visible) != 0 {
		t.Fatalf("visible = %v, want none before the assertion was created", visible)
	}
}
