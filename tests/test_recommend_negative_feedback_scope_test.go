package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-recommend-06"
)

var feedbackBase = time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)

func newFeedbackRegistry(t *testing.T) *impl.RecommendNegativeFeedbackScope {
	t.Helper()
	return impl.NewRecommendNegativeFeedbackScope()
}

func mustObject(t *testing.T, r *impl.RecommendNegativeFeedbackScope, objectID, brandID, categoryID string) {
	t.Helper()
	if err := r.RegisterObject(objectID, brandID, categoryID); err != nil {
		t.Fatalf("RegisterObject(%q, %q, %q) error: %v", objectID, brandID, categoryID, err)
	}
}

func mustItemSuppression(t *testing.T, r *impl.RecommendNegativeFeedbackScope, userID, objectID string, at time.Time) impl.Suppression {
	t.Helper()
	sup, err := r.SuppressItem(userID, objectID, at)
	if err != nil {
		t.Fatalf("SuppressItem(%q, %q) error: %v", userID, objectID, err)
	}
	return sup
}

func mustSnapshot(t *testing.T, r *impl.RecommendNegativeFeedbackScope, userID string, at time.Time) impl.FeedbackSnapshot {
	t.Helper()
	snap, err := r.SnapshotForRequest(userID, "", at)
	if err != nil {
		t.Fatalf("SnapshotForRequest(%q) error: %v", userID, err)
	}
	return snap
}

func filterIDs(t *testing.T, r *impl.RecommendNegativeFeedbackScope, snap impl.FeedbackSnapshot, candidates []impl.Candidate) []string {
	t.Helper()
	kept, err := r.FilterWithSnapshot(snap, candidates)
	if err != nil {
		t.Fatalf("FilterWithSnapshot error: %v", err)
	}
	ids := make([]string, 0, len(kept))
	for _, candidate := range kept {
		ids = append(ids, candidate.ObjectID)
	}
	return ids
}

func sameStrings(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func countScope(list []impl.Suppression, scope string) int {
	count := 0
	for _, item := range list {
		if item.Scope == scope {
			count++
		}
	}
	return count
}

func TestRegisterObjectAndMoveBeforeSuppression(t *testing.T) {
	r := newFeedbackRegistry(t)
	if err := r.RegisterObject("obj-1", "brand-1", "cat-1"); err != nil {
		t.Fatalf("RegisterObject error: %v", err)
	}
	if err := r.MoveObject("obj-1", "brand-2", "cat-2"); err != nil {
		t.Fatalf("MoveObject error: %v", err)
	}
	sup := mustItemSuppression(t, r, "user-1", "obj-1", feedbackBase)
	if sup.RegisteredBrand != "brand-2" || sup.RegisteredCategory != "cat-2" {
		t.Fatalf("frozen attribution = %q/%q, want brand-2/cat-2", sup.RegisteredBrand, sup.RegisteredCategory)
	}
	if err := r.RegisterObject("", "brand-1", "cat-1"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty object id error = %v, want %v", err, impl.ErrInvalidInput)
	}
	if err := r.MoveObject("obj-missing", "brand-1", "cat-1"); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("move missing object error = %v, want %v", err, impl.ErrObjectNotFound)
	}
}

func TestSuppressItemFieldsAndPermanentDuration(t *testing.T) {
	r := newFeedbackRegistry(t)
	mustObject(t, r, "obj-1", "brand-1", "cat-1")
	sup := mustItemSuppression(t, r, "user-1", "obj-1", feedbackBase)

	if sup.ID == "" || sup.UserID != "user-1" || sup.ObjectID != "obj-1" {
		t.Fatalf("suppression identity = %+v", sup)
	}
	if sup.Scope != impl.ScopeItem {
		t.Fatalf("scope = %q, want %q", sup.Scope, impl.ScopeItem)
	}
	if sup.State != impl.SuppressionActive {
		t.Fatalf("state = %q, want %q", sup.State, impl.SuppressionActive)
	}
	if !sup.ExpiresAt.IsZero() {
		t.Fatalf("item suppression expiry = %v, want zero", sup.ExpiresAt)
	}
	if !sup.CreatedAt.Equal(feedbackBase) {
		t.Fatalf("created at %v, want %v", sup.CreatedAt, feedbackBase)
	}
	if sup.RegisteredBrand != "brand-1" || sup.RegisteredCategory != "cat-1" {
		t.Fatalf("frozen attribution = %q/%q, want brand-1/cat-1", sup.RegisteredBrand, sup.RegisteredCategory)
	}
}

func TestSuppressItemIsIdempotent(t *testing.T) {
	r := newFeedbackRegistry(t)
	mustObject(t, r, "obj-1", "brand-1", "cat-1")
	first := mustItemSuppression(t, r, "user-1", "obj-1", feedbackBase)
	second := mustItemSuppression(t, r, "user-1", "obj-1", feedbackBase.Add(time.Hour))
	if second.ID != first.ID {
		t.Fatalf("second suppression id = %q, want %q", second.ID, first.ID)
	}
	active := r.ActiveSuppressions("user-1")
	if got := countScope(active, impl.ScopeItem); got != 1 {
		t.Fatalf("active item suppression count = %d, want 1", got)
	}
}

func TestSuppressBrandRespectsSixtyDayLimit(t *testing.T) {
	r := newFeedbackRegistry(t)
	if _, err := r.SuppressBrand("user-1", "brand-1", 0, feedbackBase); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero day brand error = %v, want %v", err, impl.ErrInvalidInput)
	}
	if _, err := r.SuppressBrand("user-1", "brand-1", 61, feedbackBase); !errors.Is(err, impl.ErrScopeLimit) {
		t.Fatalf("overlong brand error = %v, want %v", err, impl.ErrScopeLimit)
	}
	sup, err := r.SuppressBrand("user-1", "brand-1", 30, feedbackBase)
	if err != nil {
		t.Fatalf("SuppressBrand error: %v", err)
	}
	if sup.Scope != impl.ScopeBrand || sup.BrandID != "brand-1" {
		t.Fatalf("brand suppression = %+v", sup)
	}
	if want := feedbackBase.Add(30 * 24 * time.Hour); !sup.ExpiresAt.Equal(want) {
		t.Fatalf("brand expiry = %v, want %v", sup.ExpiresAt, want)
	}
}

func TestSuppressCategoryRespectsNinetyDayLimit(t *testing.T) {
	r := newFeedbackRegistry(t)
	if _, err := r.SuppressCategory("user-1", "cat-1", 91, feedbackBase); !errors.Is(err, impl.ErrScopeLimit) {
		t.Fatalf("overlong category error = %v, want %v", err, impl.ErrScopeLimit)
	}
	sup, err := r.SuppressCategory("user-1", "cat-1", 90, feedbackBase)
	if err != nil {
		t.Fatalf("SuppressCategory error: %v", err)
	}
	if sup.Scope != impl.ScopeCategory || sup.CategoryID != "cat-1" {
		t.Fatalf("category suppression = %+v", sup)
	}
	if want := feedbackBase.Add(90 * 24 * time.Hour); !sup.ExpiresAt.Equal(want) {
		t.Fatalf("category expiry = %v, want %v", sup.ExpiresAt, want)
	}
}

func TestRevokeItemOnlyRemovesItemScope(t *testing.T) {
	r := newFeedbackRegistry(t)
	mustObject(t, r, "obj-1", "brand-1", "cat-1")
	mustItemSuppression(t, r, "user-1", "obj-1", feedbackBase)
	if _, err := r.SuppressBrand("user-1", "brand-1", 10, feedbackBase); err != nil {
		t.Fatalf("SuppressBrand error: %v", err)
	}
	if _, err := r.SuppressCategory("user-1", "cat-1", 10, feedbackBase); err != nil {
		t.Fatalf("SuppressCategory error: %v", err)
	}

	revoked, err := r.RevokeItem("user-1", "obj-1", feedbackBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("RevokeItem error: %v", err)
	}
	if revoked.State != impl.SuppressionRevoked {
		t.Fatalf("revoked state = %q, want %q", revoked.State, impl.SuppressionRevoked)
	}
	active := r.ActiveSuppressions("user-1")
	if got := countScope(active, impl.ScopeItem); got != 0 {
		t.Fatalf("active item count after revoke = %d, want 0", got)
	}
	if got := countScope(active, impl.ScopeBrand); got != 1 {
		t.Fatalf("active brand count = %d, want 1", got)
	}
	if got := countScope(active, impl.ScopeCategory); got != 1 {
		t.Fatalf("active category count = %d, want 1", got)
	}
}

func TestFilterItemAcrossTwoRecallSources(t *testing.T) {
	r := newFeedbackRegistry(t)
	mustObject(t, r, "obj-hidden", "brand-1", "cat-1")
	mustObject(t, r, "obj-visible", "brand-2", "cat-2")
	mustItemSuppression(t, r, "user-1", "obj-hidden", feedbackBase)
	snap := mustSnapshot(t, r, "user-1", feedbackBase.Add(time.Minute))
	if snap.State != impl.SnapshotSealed {
		t.Fatalf("snapshot state = %q, want %q", snap.State, impl.SnapshotSealed)
	}

	sourceA := []impl.Candidate{
		{ObjectID: "obj-hidden", BrandID: "brand-1", CategoryID: "cat-1"},
		{ObjectID: "obj-visible", BrandID: "brand-2", CategoryID: "cat-2"},
	}
	sourceB := []impl.Candidate{
		{ObjectID: "obj-visible", BrandID: "brand-2", CategoryID: "cat-2"},
		{ObjectID: "obj-hidden", BrandID: "brand-1", CategoryID: "cat-1"},
	}
	if got := filterIDs(t, r, snap, sourceA); !sameStrings(got, "obj-visible") {
		t.Fatalf("source A result = %v, want [obj-visible]", got)
	}
	if got := filterIDs(t, r, snap, sourceB); !sameStrings(got, "obj-visible") {
		t.Fatalf("source B result = %v, want [obj-visible]", got)
	}
}

func TestFilterBrandScope(t *testing.T) {
	r := newFeedbackRegistry(t)
	if _, err := r.SuppressBrand("user-1", "brand-1", 10, feedbackBase); err != nil {
		t.Fatalf("SuppressBrand error: %v", err)
	}
	snap := mustSnapshot(t, r, "user-1", feedbackBase.Add(time.Hour))
	candidates := []impl.Candidate{
		{ObjectID: "obj-a", BrandID: "brand-1", CategoryID: "cat-1"},
		{ObjectID: "obj-b", BrandID: "brand-2", CategoryID: "cat-1"},
	}
	if got := filterIDs(t, r, snap, candidates); !sameStrings(got, "obj-b") {
		t.Fatalf("brand filter result = %v, want [obj-b]", got)
	}
}

func TestFilterCategoryScope(t *testing.T) {
	r := newFeedbackRegistry(t)
	if _, err := r.SuppressCategory("user-1", "cat-1", 10, feedbackBase); err != nil {
		t.Fatalf("SuppressCategory error: %v", err)
	}
	snap := mustSnapshot(t, r, "user-1", feedbackBase.Add(time.Hour))
	candidates := []impl.Candidate{
		{ObjectID: "obj-a", BrandID: "brand-1", CategoryID: "cat-1"},
		{ObjectID: "obj-b", BrandID: "brand-1", CategoryID: "cat-2"},
	}
	if got := filterIDs(t, r, snap, candidates); !sameStrings(got, "obj-b") {
		t.Fatalf("category filter result = %v, want [obj-b]", got)
	}
}

func TestSealedSnapshotIgnoresLaterSuppressions(t *testing.T) {
	r := newFeedbackRegistry(t)
	oldSnap := mustSnapshot(t, r, "user-1", feedbackBase)
	if _, err := r.SuppressBrand("user-1", "brand-1", 10, feedbackBase.Add(time.Hour)); err != nil {
		t.Fatalf("SuppressBrand error: %v", err)
	}
	candidates := []impl.Candidate{{ObjectID: "obj-a", BrandID: "brand-1", CategoryID: "cat-1"}}
	if got := filterIDs(t, r, oldSnap, candidates); !sameStrings(got, "obj-a") {
		t.Fatalf("old snapshot result = %v, want [obj-a] because snapshot was sealed before the suppression", got)
	}
	newSnap := mustSnapshot(t, r, "user-1", feedbackBase.Add(2*time.Hour))
	if got := filterIDs(t, r, newSnap, candidates); len(got) != 0 {
		t.Fatalf("new snapshot result = %v, want empty", got)
	}
	if _, err := r.FilterWithSnapshot(impl.FeedbackSnapshot{State: impl.SnapshotBuilding}, candidates); !errors.Is(err, impl.ErrSnapshotNotSealed) {
		t.Fatalf("unsealed snapshot error = %v, want %v", err, impl.ErrSnapshotNotSealed)
	}
}

func TestFilterPreservesCandidateOrder(t *testing.T) {
	r := newFeedbackRegistry(t)
	mustObject(t, r, "obj-1", "brand-1", "cat-1")
	mustObject(t, r, "obj-2", "brand-1", "cat-1")
	mustObject(t, r, "obj-3", "brand-1", "cat-1")
	mustItemSuppression(t, r, "user-1", "obj-2", feedbackBase)
	snap := mustSnapshot(t, r, "user-1", feedbackBase.Add(time.Minute))
	candidates := []impl.Candidate{
		{ObjectID: "obj-3", BrandID: "brand-1", CategoryID: "cat-1"},
		{ObjectID: "obj-1", BrandID: "brand-1", CategoryID: "cat-1"},
		{ObjectID: "obj-2", BrandID: "brand-1", CategoryID: "cat-1"},
	}
	if got := filterIDs(t, r, snap, candidates); !sameStrings(got, "obj-3", "obj-1") {
		t.Fatalf("filtered order = %v, want [obj-3 obj-1]", got)
	}
}

func TestSnapshotContainsOnlyActiveSuppressions(t *testing.T) {
	r := newFeedbackRegistry(t)
	mustObject(t, r, "obj-a", "brand-1", "cat-1")
	mustObject(t, r, "obj-b", "brand-2", "cat-2")
	mustItemSuppression(t, r, "user-1", "obj-a", feedbackBase)
	if _, err := r.SuppressBrand("user-1", "brand-2", 10, feedbackBase); err != nil {
		t.Fatalf("SuppressBrand error: %v", err)
	}
	if _, err := r.RevokeItem("user-1", "obj-a", feedbackBase.Add(time.Hour)); err != nil {
		t.Fatalf("RevokeItem error: %v", err)
	}
	snap := mustSnapshot(t, r, "user-1", feedbackBase.Add(2*time.Hour))
	candidates := []impl.Candidate{
		{ObjectID: "obj-a", BrandID: "brand-1", CategoryID: "cat-1"},
		{ObjectID: "obj-b", BrandID: "brand-2", CategoryID: "cat-2"},
	}
	if got := filterIDs(t, r, snap, candidates); !sameStrings(got, "obj-a") {
		t.Fatalf("snapshot filter result = %v, want [obj-a]", got)
	}
}

func TestRegistrySnapshotRestoreKeepsSuppressions(t *testing.T) {
	r := newFeedbackRegistry(t)
	mustObject(t, r, "obj-a", "brand-1", "cat-1")
	mustObject(t, r, "obj-b", "brand-2", "cat-2")
	mustItemSuppression(t, r, "user-1", "obj-a", feedbackBase)
	if _, err := r.SuppressBrand("user-1", "brand-2", 10, feedbackBase); err != nil {
		t.Fatalf("SuppressBrand error: %v", err)
	}

	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}
	restored := newFeedbackRegistry(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	snap := mustSnapshot(t, restored, "user-1", feedbackBase.Add(time.Hour))
	candidates := []impl.Candidate{
		{ObjectID: "obj-a", BrandID: "brand-1", CategoryID: "cat-1"},
		{ObjectID: "obj-b", BrandID: "brand-2", CategoryID: "cat-2"},
	}
	if got := filterIDs(t, restored, snap, candidates); len(got) != 0 {
		t.Fatalf("restored filtering result = %v, want empty", got)
	}
	if err := restored.Restore([]byte("broken-feedback-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore corrupt error = %v, want %v", err, impl.ErrBadSnapshot)
	}
	snapAfter := mustSnapshot(t, restored, "user-1", feedbackBase.Add(2*time.Hour))
	if got := filterIDs(t, restored, snapAfter, candidates); len(got) != 0 {
		t.Fatalf("filtering after rejected restore = %v, want empty", got)
	}
}

func TestConcurrentSuppressSameItemSingleRecord(t *testing.T) {
	r := newFeedbackRegistry(t)
	mustObject(t, r, "obj-1", "brand-1", "cat-1")

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	failures := 0
	ids := map[string]bool{}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			sup, err := r.SuppressItem("user-1", "obj-1", feedbackBase)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures++
				return
			}
			successes++
			ids[sup.ID] = true
		}(i)
	}
	wg.Wait()

	if successes != workers || failures != 0 {
		t.Fatalf("concurrent suppress outcomes: success=%d failure=%d, want %d/0", successes, failures, workers)
	}
	if len(ids) != 1 {
		t.Fatalf("distinct suppression ids = %d, want 1", len(ids))
	}
	active := r.ActiveSuppressions("user-1")
	if got := countScope(active, impl.ScopeItem); got != 1 {
		t.Fatalf("active item count = %d, want 1", got)
	}
}

func TestBrandExpiryReleasesOnlyThatBrand(t *testing.T) {
	r := newFeedbackRegistry(t)
	if _, err := r.SuppressBrand("user-1", "brand-short", 1, feedbackBase); err != nil {
		t.Fatalf("short brand suppression error: %v", err)
	}
	if _, err := r.SuppressBrand("user-1", "brand-long", 30, feedbackBase); err != nil {
		t.Fatalf("long brand suppression error: %v", err)
	}
	expired, err := r.Expire(feedbackBase.Add(2 * 24 * time.Hour))
	if err != nil {
		t.Fatalf("Expire error: %v", err)
	}
	if expired != 1 {
		t.Fatalf("expired suppression count = %d, want 1", expired)
	}
	snap := mustSnapshot(t, r, "user-1", feedbackBase.Add(2*24*time.Hour))
	candidates := []impl.Candidate{
		{ObjectID: "obj-short", BrandID: "brand-short", CategoryID: "cat-1"},
		{ObjectID: "obj-long", BrandID: "brand-long", CategoryID: "cat-1"},
	}
	if got := filterIDs(t, r, snap, candidates); !sameStrings(got, "obj-short") {
		t.Fatalf("filter after brand expiry = %v, want [obj-short]", got)
	}
	active := r.ActiveSuppressions("user-1")
	if len(active) != 1 || active[0].BrandID != "brand-long" || active[0].State != impl.SuppressionActive {
		t.Fatalf("active suppressions after expiry = %+v, want only brand-long", active)
	}
}
