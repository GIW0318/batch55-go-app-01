package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-privacy-05"
)

var privacyBase = time.Date(2026, time.May, 4, 9, 0, 0, 0, time.UTC)

const privacyWindow = 24 * time.Hour

func newPrivacy() *impl.PrivacySubprocessorChangeOrder {
	return impl.NewPrivacySubprocessorChangeOrder(impl.ChangeConfig{
		ObjectionWindow: privacyWindow,
		MaxChildren:     4,
		MaxCustomers:    8,
	})
}

func atHour(s *impl.PrivacySubprocessorChangeOrder, hours int) {
	s.SetNow(privacyBase.Add(time.Duration(hours) * time.Hour))
}

func mustRegisterOrder(t *testing.T, s *impl.PrivacySubprocessorChangeOrder, orderID string, customers ...string) impl.ChangeOrder {
	t.Helper()
	order, err := s.RegisterOrder(orderID, "subprocessor-north", customers)
	if err != nil {
		t.Fatalf("RegisterOrder(%q, %v) failed: %v", orderID, customers, err)
	}
	return order
}

func mustNotify(t *testing.T, s *impl.PrivacySubprocessorChangeOrder, orderID string) impl.ChangeOrder {
	t.Helper()
	order, err := s.Notify(orderID)
	if err != nil {
		t.Fatalf("Notify(%q) failed: %v", orderID, err)
	}
	return order
}

func mustObjection(t *testing.T, s *impl.PrivacySubprocessorChangeOrder, orderID, customer, reason string) impl.Objection {
	t.Helper()
	objection, err := s.RaiseObjection(orderID, customer, reason)
	if err != nil {
		t.Fatalf("RaiseObjection(%q, %q) failed: %v", orderID, customer, err)
	}
	return objection
}

func mustSettle(t *testing.T, s *impl.PrivacySubprocessorChangeOrder, orderID string) impl.ChangeOrder {
	t.Helper()
	order, err := s.SettleWindow(orderID)
	if err != nil {
		t.Fatalf("SettleWindow(%q) failed: %v", orderID, err)
	}
	return order
}

func mustSplit(t *testing.T, s *impl.PrivacySubprocessorChangeOrder, parentID, childID string, customers ...string) impl.ChangeOrder {
	t.Helper()
	child, err := s.Split(parentID, childID, customers)
	if err != nil {
		t.Fatalf("Split(%q, %q, %v) failed: %v", parentID, childID, customers, err)
	}
	return child
}

func orderByID(t *testing.T, s *impl.PrivacySubprocessorChangeOrder, orderID string) impl.ChangeOrder {
	t.Helper()
	order, ok := s.Order(orderID)
	if !ok {
		t.Fatalf("order %q not found", orderID)
	}
	return order
}

func TestRegisterOrderValidation(t *testing.T) {
	s := newPrivacy()
	if _, err := s.RegisterOrder("  ", "subprocessor-north", []string{"c1"}); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("blank order id error = %v, want ErrInvalidOrder", err)
	}
	if _, err := s.RegisterOrder("CO-1", "  ", []string{"c1"}); !errors.Is(err, impl.ErrInvalidSubprocessor) {
		t.Fatalf("blank subprocessor error = %v, want ErrInvalidSubprocessor", err)
	}
	if _, err := s.RegisterOrder("CO-1", "subprocessor-north", nil); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("empty scope error = %v, want ErrInvalidScope", err)
	}
	if _, err := s.RegisterOrder("CO-1", "subprocessor-north", []string{"c1", "c1"}); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("duplicate customer error = %v, want ErrInvalidScope", err)
	}
	order := mustRegisterOrder(t, s, "CO-1", "c1", "c2")
	if order.State != impl.OrderStateDraft {
		t.Fatalf("registered state = %q, want draft", order.State)
	}
	if len(order.Customers) != 2 {
		t.Fatalf("registered scope = %v, want two customers", order.Customers)
	}
}

func TestNotifyOpensWindow(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-1", "c1", "c2")
	atHour(s, 0)
	order := mustNotify(t, s, "CO-1")
	if order.State != impl.OrderStateNotifying {
		t.Fatalf("notified state = %q, want notifying", order.State)
	}
	if order.WindowRound != 1 {
		t.Fatalf("window round = %d, want 1", order.WindowRound)
	}
	if !order.WindowEndsAt.Equal(privacyBase.Add(privacyWindow)) {
		t.Fatalf("window end = %s, want %s", order.WindowEndsAt, privacyBase.Add(privacyWindow))
	}
	if _, err := s.Notify("CO-1"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("second notify error = %v, want ErrOrderState", err)
	}
}

func TestObjectionFreezesWholeOrder(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-1", "c1", "c2", "c3")
	atHour(s, 0)
	mustNotify(t, s, "CO-1")
	atHour(s, 1)
	objection := mustObjection(t, s, "CO-1", "c2", "new region lacks certification")
	if objection.State != impl.ObjectionStateRaised {
		t.Fatalf("objection state = %q, want raised", objection.State)
	}
	objections, err := s.Objections("CO-1")
	if err != nil {
		t.Fatalf("Objections failed: %v", err)
	}
	if len(objections) != 1 || objections[0].Customer != "c2" {
		t.Fatalf("objections = %+v, want one for c2", objections)
	}
	atHour(s, 25)
	order := mustSettle(t, s, "CO-1")
	if order.State != impl.OrderStateFrozen {
		t.Fatalf("settled state = %q, want frozen", order.State)
	}
	for _, customer := range []string{"c1", "c3"} {
		if _, err := s.ApplyToCustomer("CO-1", customer); !errors.Is(err, impl.ErrOrderNotEffective) {
			t.Fatalf("apply to %q error = %v, want ErrOrderNotEffective", customer, err)
		}
	}
}

func TestSettleWithoutObjectionMakesWholeEffective(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-1", "c1", "c2")
	atHour(s, 0)
	mustNotify(t, s, "CO-1")
	atHour(s, 25)
	order := mustSettle(t, s, "CO-1")
	if order.State != impl.OrderStateEffective {
		t.Fatalf("settled state = %q, want effective", order.State)
	}
	if !order.EffectiveAt.Equal(privacyBase.Add(25 * time.Hour)) {
		t.Fatalf("effective at = %s, want %s", order.EffectiveAt, privacyBase.Add(25*time.Hour))
	}
	if _, err := s.ApplyToCustomer("CO-1", "c1"); err != nil {
		t.Fatalf("apply to c1 failed: %v", err)
	}
	if _, err := s.ApplyToCustomer("CO-1", "c9"); !errors.Is(err, impl.ErrCustomerNotInScope) {
		t.Fatalf("apply outside scope error = %v, want ErrCustomerNotInScope", err)
	}
}

func TestSettleBeforeWindowEndRejected(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-1", "c1")
	atHour(s, 0)
	mustNotify(t, s, "CO-1")
	atHour(s, 1)
	if _, err := s.SettleWindow("CO-1"); !errors.Is(err, impl.ErrWindowOpen) {
		t.Fatalf("early settle error = %v, want ErrWindowOpen", err)
	}
	if order := orderByID(t, s, "CO-1"); order.State != impl.OrderStateNotifying {
		t.Fatalf("state after early settle = %q, want notifying", order.State)
	}
}

func TestObjectionScopeAndDuplicate(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-1", "c1", "c2")
	atHour(s, 0)
	mustNotify(t, s, "CO-1")
	atHour(s, 1)
	if _, err := s.RaiseObjection("CO-1", "c9", "concern"); !errors.Is(err, impl.ErrCustomerNotInScope) {
		t.Fatalf("outside scope objection error = %v, want ErrCustomerNotInScope", err)
	}
	if _, err := s.RaiseObjection("CO-1", "c1", "  "); !errors.Is(err, impl.ErrInvalidObjection) {
		t.Fatalf("blank reason error = %v, want ErrInvalidObjection", err)
	}
	mustObjection(t, s, "CO-1", "c1", "needs assessment")
	if _, err := s.RaiseObjection("CO-1", "c1", "second concern"); !errors.Is(err, impl.ErrObjectionExists) {
		t.Fatalf("duplicate objection error = %v, want ErrObjectionExists", err)
	}
}

func TestSplitCreatesChildrenAndPendingClose(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-P", "c1", "c2", "c3")
	atHour(s, 0)
	mustNotify(t, s, "CO-P")
	atHour(s, 2)
	childA := mustSplit(t, s, "CO-P", "CO-A", "c1", "c2")
	if childA.State != impl.OrderStateNotifying || childA.ParentID != "CO-P" {
		t.Fatalf("child A = %+v, want notifying child of CO-P", childA)
	}
	if !childA.WindowEndsAt.Equal(privacyBase.Add(2*time.Hour + privacyWindow)) {
		t.Fatalf("child A window end = %s, want own window", childA.WindowEndsAt)
	}
	parent := orderByID(t, s, "CO-P")
	if parent.State != impl.OrderStatePendingClose {
		t.Fatalf("parent state = %q, want pending_close", parent.State)
	}
	mustSplit(t, s, "CO-P", "CO-B", "c3")
	children, err := s.Children("CO-P")
	if err != nil {
		t.Fatalf("Children failed: %v", err)
	}
	if len(children) != 2 {
		t.Fatalf("children = %+v, want two", children)
	}
}

func TestSplitScopeCannotExceedParent(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-P", "c1", "c2", "c3")
	atHour(s, 0)
	mustNotify(t, s, "CO-P")
	atHour(s, 2)
	if _, err := s.Split("CO-P", "CO-X", []string{"c4"}); !errors.Is(err, impl.ErrScopeNotInParent) {
		t.Fatalf("outside scope split error = %v, want ErrScopeNotInParent", err)
	}
	mustSplit(t, s, "CO-P", "CO-A", "c1", "c2")
	if _, err := s.Split("CO-P", "CO-B", []string{"c2", "c3"}); !errors.Is(err, impl.ErrScopeOverlap) {
		t.Fatalf("overlap split error = %v, want ErrScopeOverlap", err)
	}
	if _, err := s.Split("CO-P", "CO-C", nil); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("empty child scope error = %v, want ErrInvalidScope", err)
	}
}

func TestChildrenSettleIndependently(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-P", "c1", "c2", "c3")
	atHour(s, 0)
	mustNotify(t, s, "CO-P")
	atHour(s, 2)
	mustSplit(t, s, "CO-P", "CO-A", "c1", "c2")
	atHour(s, 3)
	mustSplit(t, s, "CO-P", "CO-B", "c3")
	mustObjection(t, s, "CO-B", "c3", "data residency question")
	atHour(s, 30)
	if childA := mustSettle(t, s, "CO-A"); childA.State != impl.OrderStateEffective {
		t.Fatalf("child A state = %q, want effective", childA.State)
	}
	if childB := mustSettle(t, s, "CO-B"); childB.State != impl.OrderStateFrozen {
		t.Fatalf("child B state = %q, want frozen", childB.State)
	}
	parent, err := s.Close("CO-P")
	if err != nil {
		t.Fatalf("Close parent failed: %v", err)
	}
	if parent.State != impl.OrderStateClosed {
		t.Fatalf("parent state = %q, want closed", parent.State)
	}
	if _, err := s.ApplyToCustomer("CO-B", "c3"); !errors.Is(err, impl.ErrOrderNotEffective) {
		t.Fatalf("apply frozen child error = %v, want ErrOrderNotEffective", err)
	}
	if _, err := s.ApplyToCustomer("CO-A", "c1"); err != nil {
		t.Fatalf("apply effective child failed: %v", err)
	}
}

func TestParentCloseRequiresAllChildrenSettled(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-P", "c1", "c2")
	atHour(s, 0)
	mustNotify(t, s, "CO-P")
	atHour(s, 2)
	mustSplit(t, s, "CO-P", "CO-A", "c1")
	mustSplit(t, s, "CO-P", "CO-B", "c2")
	atHour(s, 30)
	if _, err := s.Close("CO-P"); !errors.Is(err, impl.ErrChildrenPending) {
		t.Fatalf("close with open children error = %v, want ErrChildrenPending", err)
	}
	mustSettle(t, s, "CO-A")
	mustSettle(t, s, "CO-B")
	parent, err := s.Close("CO-P")
	if err != nil {
		t.Fatalf("Close after settlement failed: %v", err)
	}
	if parent.State != impl.OrderStateClosed {
		t.Fatalf("parent state = %q, want closed", parent.State)
	}
}

func TestSplitAfterEffectiveOrClosedRejected(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-E", "c1", "c2")
	atHour(s, 0)
	mustNotify(t, s, "CO-E")
	atHour(s, 25)
	mustSettle(t, s, "CO-E")
	if _, err := s.Split("CO-E", "CO-E1", []string{"c1"}); !errors.Is(err, impl.ErrOrderNotSplittable) {
		t.Fatalf("split effective order error = %v, want ErrOrderNotSplittable", err)
	}

	mustRegisterOrder(t, s, "CO-P", "c1", "c2")
	mustNotify(t, s, "CO-P")
	atHour(s, 27)
	mustSplit(t, s, "CO-P", "CO-A", "c1")
	mustSplit(t, s, "CO-P", "CO-B", "c2")
	atHour(s, 55)
	mustSettle(t, s, "CO-A")
	mustSettle(t, s, "CO-B")
	if _, err := s.Close("CO-P"); err != nil {
		t.Fatalf("Close parent failed: %v", err)
	}
	if _, err := s.Split("CO-P", "CO-C", []string{"c1"}); !errors.Is(err, impl.ErrOrderNotSplittable) {
		t.Fatalf("split closed order error = %v, want ErrOrderNotSplittable", err)
	}
}

func TestReleaseObjectionRequiresRemediationRecord(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-1", "c1", "c2", "c3")
	atHour(s, 0)
	mustNotify(t, s, "CO-1")
	atHour(s, 1)
	objection := mustObjection(t, s, "CO-1", "c2", "needs more detail")
	atHour(s, 25)
	mustSettle(t, s, "CO-1")

	if _, err := s.ReleaseObjection(objection.ObjectionID, impl.RemediationRecord{}); !errors.Is(err, impl.ErrRemediationRequired) {
		t.Fatalf("empty remediation error = %v, want ErrRemediationRequired", err)
	}
	wrongCustomer := impl.RemediationRecord{
		RecordID:   "RM-1",
		OrderID:    "CO-1",
		Customer:   "c3",
		Plan:       "regional hosting",
		ApprovedBy: "privacy-officer",
		CreatedAt:  privacyBase.Add(26 * time.Hour),
	}
	if _, err := s.ReleaseObjection(objection.ObjectionID, wrongCustomer); !errors.Is(err, impl.ErrRemediationRequired) {
		t.Fatalf("wrong customer remediation error = %v, want ErrRemediationRequired", err)
	}
	record := impl.RemediationRecord{
		RecordID:   "RM-2",
		OrderID:    "CO-1",
		Customer:   "c2",
		Plan:       "regional hosting and audit report",
		ApprovedBy: "privacy-officer",
		CreatedAt:  privacyBase.Add(26 * time.Hour),
	}
	atHour(s, 26)
	released, err := s.ReleaseObjection(objection.ObjectionID, record)
	if err != nil {
		t.Fatalf("ReleaseObjection failed: %v", err)
	}
	if released.State != impl.ObjectionStateReleased {
		t.Fatalf("objection state = %q, want released", released.State)
	}
	order := orderByID(t, s, "CO-1")
	if order.State != impl.OrderStateNotifying {
		t.Fatalf("order state after release = %q, want notifying", order.State)
	}
	if order.WindowRound != 2 {
		t.Fatalf("window round = %d, want 2", order.WindowRound)
	}
	if !order.WindowEndsAt.Equal(privacyBase.Add(26*time.Hour + privacyWindow)) {
		t.Fatalf("reopened window end = %s, want a fresh window", order.WindowEndsAt)
	}
}

func TestFrozenChildReleasedAfterParentClosed(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-P", "c1", "c2")
	atHour(s, 0)
	mustNotify(t, s, "CO-P")
	atHour(s, 2)
	mustSplit(t, s, "CO-P", "CO-A", "c1")
	mustSplit(t, s, "CO-P", "CO-B", "c2")
	atHour(s, 3)
	objection := mustObjection(t, s, "CO-B", "c2", "retention concern")
	atHour(s, 30)
	mustSettle(t, s, "CO-A")
	mustSettle(t, s, "CO-B")
	if _, err := s.Close("CO-P"); err != nil {
		t.Fatalf("Close parent failed: %v", err)
	}
	record := impl.RemediationRecord{
		RecordID:   "RM-1",
		OrderID:    "CO-B",
		Customer:   "c2",
		Plan:       "extended retention assessment",
		ApprovedBy: "privacy-officer",
		CreatedAt:  privacyBase.Add(31 * time.Hour),
	}
	atHour(s, 31)
	if _, err := s.ReleaseObjection(objection.ObjectionID, record); err != nil {
		t.Fatalf("ReleaseObjection after parent close failed: %v", err)
	}
	child := orderByID(t, s, "CO-B")
	if child.State != impl.OrderStateNotifying {
		t.Fatalf("child state after release = %q, want notifying", child.State)
	}
	parent := orderByID(t, s, "CO-P")
	if parent.State != impl.OrderStateClosed {
		t.Fatalf("parent state after child release = %q, want closed", parent.State)
	}
	atHour(s, 56)
	settled := mustSettle(t, s, "CO-B")
	if settled.State != impl.OrderStateEffective {
		t.Fatalf("child state after new window = %q, want effective", settled.State)
	}
	if parent := orderByID(t, s, "CO-P"); parent.State != impl.OrderStateClosed {
		t.Fatalf("parent state after child settlement = %q, want closed", parent.State)
	}
}

func TestConcurrentObjectionsFreezeWholeOrder(t *testing.T) {
	s := newPrivacy()
	customers := []string{"c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8"}
	mustRegisterOrder(t, s, "CO-1", customers...)
	atHour(s, 0)
	mustNotify(t, s, "CO-1")
	atHour(s, 1)

	const workers = 8
	start := make(chan struct{})
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := s.RaiseObjection("CO-1", customers[i], "concern")
			errs[i] = err
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d failed: %v", i, err)
		}
	}
	objections, err := s.Objections("CO-1")
	if err != nil {
		t.Fatalf("Objections failed: %v", err)
	}
	if len(objections) != workers {
		t.Fatalf("objections = %d, want %d", len(objections), workers)
	}
	atHour(s, 25)
	if order := mustSettle(t, s, "CO-1"); order.State != impl.OrderStateFrozen {
		t.Fatalf("settled state = %q, want frozen", order.State)
	}
}

func TestSnapshotRestoreKeepsOrdersAndWindows(t *testing.T) {
	s := newPrivacy()
	mustRegisterOrder(t, s, "CO-P", "c1", "c2", "c3")
	atHour(s, 0)
	mustNotify(t, s, "CO-P")
	atHour(s, 1)
	mustObjection(t, s, "CO-P", "c2", "needs review")
	atHour(s, 25)
	mustSettle(t, s, "CO-P")

	mustRegisterOrder(t, s, "CO-Q", "c4", "c5")
	mustNotify(t, s, "CO-Q")
	atHour(s, 27)
	mustSplit(t, s, "CO-Q", "CO-QA", "c4")
	mustSplit(t, s, "CO-Q", "CO-QB", "c5")
	atHour(s, 55)
	mustSettle(t, s, "CO-QA")

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPrivacy()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	frozen := orderByID(t, restored, "CO-P")
	if frozen.State != impl.OrderStateFrozen {
		t.Fatalf("restored CO-P state = %q, want frozen", frozen.State)
	}
	objections, err := restored.Objections("CO-P")
	if err != nil {
		t.Fatalf("restored Objections failed: %v", err)
	}
	if len(objections) != 1 || objections[0].State != impl.ObjectionStateRaised {
		t.Fatalf("restored objections = %+v, want one raised objection", objections)
	}
	children, err := restored.Children("CO-Q")
	if err != nil {
		t.Fatalf("restored Children failed: %v", err)
	}
	if len(children) != 2 {
		t.Fatalf("restored children = %+v, want two", children)
	}
	if childA := orderByID(t, restored, "CO-QA"); childA.State != impl.OrderStateEffective {
		t.Fatalf("restored CO-QA state = %q, want effective", childA.State)
	}
	if childB := orderByID(t, restored, "CO-QB"); !childB.WindowEndsAt.Equal(privacyBase.Add(27*time.Hour + privacyWindow)) {
		t.Fatalf("restored CO-QB window end = %s, want original", childB.WindowEndsAt)
	}
	if err := restored.Restore([]byte(`{"orders":[`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Order("CO-P"); !ok {
		t.Fatal("order lost after rejected restore")
	}
}
