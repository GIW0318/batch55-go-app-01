package task

import (
	"errors"
	"fmt"
	"testing"
	"time"

	impl "gsb/batch55-go-app-recommend-09"
)

var recBase = time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)

func newArbiter() *impl.RecommendExposureSampleArbiter {
	a := impl.NewRecommendExposureSampleArbiter(impl.ArbiterConfig{
		GroupSize:                 5,
		MaxGroupsPerObjectSession: 20,
		RetentionDays:             90,
		ArbitrationWindow:         10 * time.Minute,
		MaxLateHeld:               8,
	})
	a.SetNow(recBase)
	return a
}

func bindSession(t *testing.T, a *impl.RecommendExposureSampleArbiter) impl.Session {
	t.Helper()
	session, err := a.BindSession("token-1", "user-1", "device-1", recBase)
	if err != nil {
		t.Fatalf("BindSession failed: %v", err)
	}
	if session.ID == "" {
		t.Fatal("bound session has an empty identifier")
	}
	return session
}

func openGroup(t *testing.T, a *impl.RecommendExposureSampleArbiter, at time.Time) impl.ExposureGroup {
	t.Helper()
	group, err := a.OpenGroup("token-1", "object-1", at)
	if err != nil {
		t.Fatalf("OpenGroup failed: %v", err)
	}
	if group.ID == "" {
		t.Fatal("opened group has an empty identifier")
	}
	return group
}

func appendExposure(t *testing.T, a *impl.RecommendExposureSampleArbiter, eventID string, at time.Time) string {
	t.Helper()
	groupID, err := a.AppendExposure("token-1", "object-1", eventID, at)
	if err != nil {
		t.Fatalf("AppendExposure(%q) failed: %v", eventID, err)
	}
	return groupID
}

func closeGroup(t *testing.T, a *impl.RecommendExposureSampleArbiter, groupID string, at time.Time) {
	t.Helper()
	if err := a.CloseGroup(groupID, at); err != nil {
		t.Fatalf("CloseGroup(%q) failed: %v", groupID, err)
	}
}

func addFeedback(t *testing.T, a *impl.RecommendExposureSampleArbiter, groupID, eventID, kind string, at time.Time) {
	t.Helper()
	feedback := impl.Feedback{EventID: eventID, Kind: kind, At: at}
	if err := a.AddFeedback(groupID, feedback, at); err != nil {
		t.Fatalf("AddFeedback(%q, %q) failed: %v", eventID, kind, err)
	}
}

func groupOf(t *testing.T, a *impl.RecommendExposureSampleArbiter, groupID string) impl.ExposureGroup {
	t.Helper()
	group, ok := a.Group(groupID)
	if !ok {
		t.Fatalf("Group(%q) not found", groupID)
	}
	return group
}

func TestBindSessionSameTokenIsIdempotent(t *testing.T) {
	a := newArbiter()
	first := bindSession(t, a)
	second, err := a.BindSession("token-1", "user-1", "device-1", recBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("second BindSession failed: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("same token produced session IDs %q and %q", first.ID, second.ID)
	}
	bound, ok := a.Session("token-1")
	if !ok {
		t.Fatal("bound session not found by token")
	}
	if bound.UserID != "user-1" || bound.ID != first.ID {
		t.Fatalf("session = id %q user %q, want %q/user-1", bound.ID, bound.UserID, first.ID)
	}
}

func TestBindSessionDifferentUserRejected(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)

	_, err := a.BindSession("token-1", "user-2", "device-2", recBase.Add(time.Minute))
	if !errors.Is(err, impl.ErrSessionConflict) {
		t.Fatalf("rebinding token to another user error = %v, want ErrSessionConflict", err)
	}
}

func TestFiveExposuresStayInOneGroup(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	group := openGroup(t, a, recBase)

	lastAt := recBase
	for i := 1; i <= 5; i++ {
		lastAt = recBase.Add(time.Duration(i) * time.Second)
		groupID := appendExposure(t, a, fmt.Sprintf("exp-%d", i), lastAt)
		if groupID != group.ID {
			t.Fatalf("exposure %d landed in group %q, want %q", i, groupID, group.ID)
		}
	}
	current := groupOf(t, a, group.ID)
	if current.ExposureCount != 5 {
		t.Fatalf("group exposure count = %d, want 5", current.ExposureCount)
	}
	// The fifth exposure must close the group at the moment it arrives.
	if current.Status != impl.GroupClosedState {
		t.Fatalf("group status after fifth exposure = %q, want %q", current.Status, impl.GroupClosedState)
	}
	if !current.ClosedAt.Equal(lastAt) {
		t.Fatalf("group closed at %v, want fifth exposure time %v", current.ClosedAt, lastAt)
	}
	if got := a.GroupsFor("token-1", "object-1"); got != 1 {
		t.Fatalf("group count for session and object = %d, want 1", got)
	}
	// The closed group must produce exactly one sample carrying the five exposures.
	sample, ok := a.Sample(group.ID)
	if !ok {
		t.Fatalf("sample for closed group %q not found", group.ID)
	}
	if sample.GroupID != group.ID || sample.SessionToken != "token-1" || sample.UserID != "user-1" || sample.ObjectID != "object-1" {
		t.Fatalf("sample identity = group %q session %q user %q object %q, want %q/token-1/user-1/object-1",
			sample.GroupID, sample.SessionToken, sample.UserID, sample.ObjectID, group.ID)
	}
	if sample.Exposures != 5 {
		t.Fatalf("sample exposure count = %d, want 5", sample.Exposures)
	}
	if sample.Status != impl.SampleClosed {
		t.Fatalf("sample status = %q, want %q", sample.Status, impl.SampleClosed)
	}
	if !sample.ClosedAt.Equal(current.ClosedAt) {
		t.Fatalf("sample closed at %v, want group close time %v", sample.ClosedAt, current.ClosedAt)
	}
	// Only one group exists for this session and object, and only that group has a sample.
	if _, ok := a.Sample("group-never-opened"); ok {
		t.Fatal("sample found for a group that was never opened")
	}
}

func TestAppendExposureRequiresBoundSession(t *testing.T) {
	a := newArbiter()
	_, err := a.AppendExposure("token-missing", "object-1", "exp-1", recBase)
	if !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("append on unbound token error = %v, want ErrSessionNotFound", err)
	}
}

func TestCloseGroupFixesCloseTime(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	group := openGroup(t, a, recBase)
	for i := 1; i <= 3; i++ {
		appendExposure(t, a, fmt.Sprintf("exp-%d", i), recBase.Add(time.Duration(i)*time.Second))
	}
	closeAt := recBase.Add(3 * time.Minute)
	closeGroup(t, a, group.ID, closeAt)

	current := groupOf(t, a, group.ID)
	if current.Status != impl.GroupClosedState {
		t.Fatalf("group status = %q, want %q", current.Status, impl.GroupClosedState)
	}
	if !current.ClosedAt.Equal(closeAt) {
		t.Fatalf("group closed at %v, want %v", current.ClosedAt, closeAt)
	}
	if current.ExposureCount != 3 {
		t.Fatalf("closed group exposure count = %d, want 3", current.ExposureCount)
	}
}

func TestCloseGroupTwiceRejected(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	group := openGroup(t, a, recBase)
	appendExposure(t, a, "exp-1", recBase.Add(time.Second))
	closeGroup(t, a, group.ID, recBase.Add(time.Minute))

	err := a.CloseGroup(group.ID, recBase.Add(2*time.Minute))
	if !errors.Is(err, impl.ErrGroupClosed) {
		t.Fatalf("second CloseGroup error = %v, want ErrGroupClosed", err)
	}
	if got := groupOf(t, a, group.ID).ClosedAt; !got.Equal(recBase.Add(time.Minute)) {
		t.Fatalf("close time moved to %v after rejected close", got)
	}
}

func TestAddFeedbackRejectedAfterClose(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	group := openGroup(t, a, recBase)
	appendExposure(t, a, "exp-1", recBase.Add(time.Second))
	closeGroup(t, a, group.ID, recBase.Add(time.Minute))

	feedback := impl.Feedback{EventID: "fb-1", Kind: impl.FeedbackClick, At: recBase.Add(2 * time.Minute)}
	err := a.AddFeedback(group.ID, feedback, recBase.Add(2*time.Minute))
	if !errors.Is(err, impl.ErrGroupClosed) {
		t.Fatalf("feedback after close error = %v, want ErrGroupClosed", err)
	}
	sample, ok := a.Sample(group.ID)
	if !ok {
		t.Fatalf("sample for group %q not found", group.ID)
	}
	if sample.Label != "" {
		t.Fatalf("sample label became %q after rejected feedback", sample.Label)
	}
}

func TestArbitratePurchaseBeatsNegative(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	group := openGroup(t, a, recBase)
	appendExposure(t, a, "exp-1", recBase.Add(time.Second))
	addFeedback(t, a, group.ID, "fb-negative", impl.FeedbackNegative, recBase.Add(2*time.Second))
	addFeedback(t, a, group.ID, "fb-purchase", impl.FeedbackPurchase, recBase.Add(3*time.Second))
	closeGroup(t, a, group.ID, recBase.Add(time.Minute))

	label, basis, err := a.ArbitrateLabel(group.ID, recBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ArbitrateLabel failed: %v", err)
	}
	if label != impl.FeedbackPurchase || basis != "fb-purchase" {
		t.Fatalf("arbitrated label/basis = %q/%q, want purchase/fb-purchase", label, basis)
	}
	if got := groupOf(t, a, group.ID).Status; got != impl.GroupLabeled {
		t.Fatalf("group status after arbitration = %q, want %q", got, impl.GroupLabeled)
	}
}

func TestArbitrateNegativeBeatsClick(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	group := openGroup(t, a, recBase)
	appendExposure(t, a, "exp-1", recBase.Add(time.Second))
	addFeedback(t, a, group.ID, "fb-click", impl.FeedbackClick, recBase.Add(2*time.Second))
	addFeedback(t, a, group.ID, "fb-negative", impl.FeedbackNegative, recBase.Add(3*time.Second))
	closeGroup(t, a, group.ID, recBase.Add(time.Minute))

	label, basis, err := a.ArbitrateLabel(group.ID, recBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ArbitrateLabel failed: %v", err)
	}
	if label != impl.FeedbackNegative || basis != "fb-negative" {
		t.Fatalf("arbitrated label/basis = %q/%q, want negative/fb-negative", label, basis)
	}
}

func TestArbitrateStayBeatsClick(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	group := openGroup(t, a, recBase)
	appendExposure(t, a, "exp-1", recBase.Add(time.Second))
	addFeedback(t, a, group.ID, "fb-click", impl.FeedbackClick, recBase.Add(2*time.Second))
	addFeedback(t, a, group.ID, "fb-stay", impl.FeedbackStay, recBase.Add(3*time.Second))
	closeGroup(t, a, group.ID, recBase.Add(time.Minute))

	label, basis, err := a.ArbitrateLabel(group.ID, recBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ArbitrateLabel failed: %v", err)
	}
	if label != impl.FeedbackStay || basis != "fb-stay" {
		t.Fatalf("arbitrated label/basis = %q/%q, want stay/fb-stay", label, basis)
	}
}

func TestArbitrateSameKindUsesEarliestOccurrence(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	group := openGroup(t, a, recBase)
	appendExposure(t, a, "exp-1", recBase.Add(time.Second))
	addFeedback(t, a, group.ID, "fb-late", impl.FeedbackPurchase, recBase.Add(5*time.Second))
	addFeedback(t, a, group.ID, "fb-early", impl.FeedbackPurchase, recBase.Add(2*time.Second))
	closeGroup(t, a, group.ID, recBase.Add(time.Minute))

	label, basis, err := a.ArbitrateLabel(group.ID, recBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ArbitrateLabel failed: %v", err)
	}
	if label != impl.FeedbackPurchase || basis != "fb-early" {
		t.Fatalf("arbitrated label/basis = %q/%q, want purchase/fb-early", label, basis)
	}
}

func TestArbitrateRequiresClosedGroup(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	group := openGroup(t, a, recBase)
	appendExposure(t, a, "exp-1", recBase.Add(time.Second))
	addFeedback(t, a, group.ID, "fb-click", impl.FeedbackClick, recBase.Add(2*time.Second))

	_, _, err := a.ArbitrateLabel(group.ID, recBase.Add(3*time.Minute))
	if !errors.Is(err, impl.ErrGroupNotClosed) {
		t.Fatalf("arbitration on collecting group error = %v, want ErrGroupNotClosed", err)
	}
}

func TestArbitrateWindowExpiresAfterTenMinutes(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	group := openGroup(t, a, recBase)
	appendExposure(t, a, "exp-1", recBase.Add(time.Second))
	addFeedback(t, a, group.ID, "fb-click", impl.FeedbackClick, recBase.Add(2*time.Second))
	closeAt := recBase.Add(time.Minute)
	closeGroup(t, a, group.ID, closeAt)

	_, _, err := a.ArbitrateLabel(group.ID, closeAt.Add(11*time.Minute))
	if !errors.Is(err, impl.ErrArbitrationWindowClosed) {
		t.Fatalf("late arbitration error = %v, want ErrArbitrationWindowClosed", err)
	}
}

func TestPurgeHonorsNinetyDayRetention(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	group := openGroup(t, a, recBase)
	appendExposure(t, a, "exp-1", recBase.Add(time.Second))
	appendExposure(t, a, "exp-2", recBase.Add(2*time.Second))
	closeAt := recBase.Add(time.Minute)
	closeGroup(t, a, group.ID, closeAt)
	if _, _, err := a.ArbitrateLabel(group.ID, closeAt.Add(time.Minute)); err != nil {
		t.Fatalf("ArbitrateLabel failed: %v", err)
	}

	purged, err := a.PurgeExpired(closeAt.Add(89 * 24 * time.Hour))
	if err != nil {
		t.Fatalf("PurgeExpired within retention failed: %v", err)
	}
	if purged != 0 {
		t.Fatalf("within retention purged %d samples, want 0", purged)
	}
	if _, ok := a.Sample(group.ID); !ok {
		t.Fatal("sample vanished before the retention window ended")
	}
	purged, err = a.PurgeExpired(closeAt.Add(91 * 24 * time.Hour))
	if err != nil {
		t.Fatalf("PurgeExpired past retention failed: %v", err)
	}
	if purged != 1 {
		t.Fatalf("past retention purged %d samples, want 1", purged)
	}
	if _, ok := a.Sample(group.ID); ok {
		t.Fatal("expired sample still present")
	}
}

func TestGroupLimitPerObjectSession(t *testing.T) {
	a := newArbiter()
	bindSession(t, a)
	for i := 0; i < 20; i++ {
		at := recBase.Add(time.Duration(i) * time.Minute)
		group := openGroup(t, a, at)
		closeGroup(t, a, group.ID, at.Add(30*time.Second))
	}
	if got := a.GroupsFor("token-1", "object-1"); got != 20 {
		t.Fatalf("group count = %d, want 20", got)
	}
	_, err := a.OpenGroup("token-1", "object-1", recBase.Add(21*time.Minute))
	if !errors.Is(err, impl.ErrGroupLimit) {
		t.Fatalf("twenty-first group error = %v, want ErrGroupLimit", err)
	}
}
