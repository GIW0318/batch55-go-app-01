package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-marketing-07"
)

func marketingFixture(t *testing.T) (*impl.MarketingDealRegistration, time.Time) {
	t.Helper()
	return impl.NewMarketingDealRegistration(), time.Date(2026, 2, 2, 9, 0, 0, 0, time.UTC)
}

func mustSubmit(t *testing.T, r *impl.MarketingDealRegistration, id, customer, line, owner string, at time.Time) impl.DealRegistration {
	t.Helper()
	reg, err := r.Submit(id, customer, line, owner, at)
	if err != nil {
		t.Fatalf("submit %s: %v", id, err)
	}
	return reg
}

func mustProtected(t *testing.T, r *impl.MarketingDealRegistration, id, customer, line string, base time.Time) impl.ProtectionWindow {
	t.Helper()
	mustSubmit(t, r, id, customer, line, "OWNER-"+id, base)
	if _, err := r.Approve(id, base.Add(time.Hour)); err != nil {
		t.Fatalf("approve %s: %v", id, err)
	}
	win, err := r.OpenWindow(id, base.Add(2*time.Hour), base.Add(50*time.Hour))
	if err != nil {
		t.Fatalf("open window %s: %v", id, err)
	}
	return win
}

func TestSubmitCreatesPendingRegistration(t *testing.T) {
	r, base := marketingFixture(t)
	reg, err := r.Submit("DR-1", "CUST-1", "LINE-A", "OWNER-1", base)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if reg.ID != "DR-1" || reg.CustomerID != "CUST-1" || reg.ProductLine != "LINE-A" {
		t.Fatalf("unexpected registration: %+v", reg)
	}
	if reg.State != impl.RegPending {
		t.Fatalf("state = %q, want %q", reg.State, impl.RegPending)
	}
	if !reg.SubmittedAt.Equal(base) {
		t.Fatalf("submitted at = %v, want %v", reg.SubmittedAt, base)
	}
}

func TestSubmitRejectsDuplicateID(t *testing.T) {
	r, base := marketingFixture(t)
	mustSubmit(t, r, "DR-1", "CUST-1", "LINE-A", "OWNER-1", base)
	_, err := r.Submit("DR-1", "CUST-9", "LINE-B", "OWNER-9", base.Add(time.Hour))
	if !errors.Is(err, impl.ErrDuplicateID) {
		t.Fatalf("err = %v, want ErrDuplicateID", err)
	}
}

func TestApproveMovesPendingToApproved(t *testing.T) {
	r, base := marketingFixture(t)
	mustSubmit(t, r, "DR-1", "CUST-1", "LINE-A", "OWNER-1", base)
	reg, err := r.Approve("DR-1", base.Add(time.Hour))
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if reg.State != impl.RegApproved {
		t.Fatalf("state = %q, want %q", reg.State, impl.RegApproved)
	}
	if !reg.ApprovedAt.Equal(base.Add(time.Hour)) {
		t.Fatalf("approved at = %v", reg.ApprovedAt)
	}
}

func TestApproveRejectsUnknownRegistration(t *testing.T) {
	r, base := marketingFixture(t)
	_, err := r.Approve("DR-MISSING", base)
	if !errors.Is(err, impl.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestOpenWindowRequiresApproval(t *testing.T) {
	r, base := marketingFixture(t)
	mustSubmit(t, r, "DR-1", "CUST-1", "LINE-A", "OWNER-1", base)
	_, err := r.OpenWindow("DR-1", base.Add(time.Hour), base.Add(24*time.Hour))
	if !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("err = %v, want ErrInvalidState", err)
	}
}

func TestOpenWindowCreatesActiveWindow(t *testing.T) {
	r, base := marketingFixture(t)
	mustSubmit(t, r, "DR-1", "CUST-1", "LINE-A", "OWNER-1", base)
	if _, err := r.Approve("DR-1", base.Add(time.Hour)); err != nil {
		t.Fatalf("approve: %v", err)
	}
	win, err := r.OpenWindow("DR-1", base.Add(2*time.Hour), base.Add(48*time.Hour))
	if err != nil {
		t.Fatalf("open window: %v", err)
	}
	if win.State != impl.WindowActive {
		t.Fatalf("window state = %q, want %q", win.State, impl.WindowActive)
	}
	reg, err := r.Registration("DR-1")
	if err != nil {
		t.Fatalf("registration: %v", err)
	}
	if reg.State != impl.RegProtected {
		t.Fatalf("registration state = %q, want %q", reg.State, impl.RegProtected)
	}
	active, err := r.ActiveFor("CUST-1", "LINE-A", base.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("active for: %v", err)
	}
	if active.ID != "DR-1" {
		t.Fatalf("active id = %q, want DR-1", active.ID)
	}
}

func TestSecondRegistrationDuringProtectionBecomesConflictPending(t *testing.T) {
	r, base := marketingFixture(t)
	mustProtected(t, r, "DR-1", "CUST-1", "LINE-A", base)
	mustSubmit(t, r, "DR-2", "CUST-1", "LINE-A", "OWNER-2", base.Add(3*time.Hour))
	reg, err := r.Approve("DR-2", base.Add(4*time.Hour))
	if !errors.Is(err, impl.ErrProtectionConflict) {
		t.Fatalf("err = %v, want ErrProtectionConflict", err)
	}
	if reg.State != impl.RegConflictPending {
		t.Fatalf("state = %q, want %q", reg.State, impl.RegConflictPending)
	}
	active, err := r.ActiveFor("CUST-1", "LINE-A", base.Add(5*time.Hour))
	if err != nil {
		t.Fatalf("active for: %v", err)
	}
	if active.ID != "DR-1" {
		t.Fatalf("active id = %q, want DR-1", active.ID)
	}
}

func TestRaiseConflictKeepsBothEvidence(t *testing.T) {
	r, base := marketingFixture(t)
	mustProtected(t, r, "DR-1", "CUST-1", "LINE-A", base)
	mustSubmit(t, r, "DR-2", "CUST-1", "LINE-A", "OWNER-2", base.Add(3*time.Hour))
	conflict, err := r.RaiseConflict("DR-2", "DR-1", []string{"new-call-log"}, []string{"existing-mail", "existing-crm"}, base.Add(4*time.Hour))
	if err != nil {
		t.Fatalf("raise conflict: %v", err)
	}
	if conflict.State != impl.ConflictPending {
		t.Fatalf("state = %q, want %q", conflict.State, impl.ConflictPending)
	}
	if len(conflict.NewEvidence) != 1 || conflict.NewEvidence[0] != "new-call-log" {
		t.Fatalf("new evidence = %#v", conflict.NewEvidence)
	}
	if len(conflict.ExistingEvidence) != 2 || conflict.ExistingEvidence[0] != "existing-mail" || conflict.ExistingEvidence[1] != "existing-crm" {
		t.Fatalf("existing evidence = %#v", conflict.ExistingEvidence)
	}
}

func TestResolveConflictKeepsExisting(t *testing.T) {
	r, base := marketingFixture(t)
	mustProtected(t, r, "DR-1", "CUST-1", "LINE-A", base)
	mustSubmit(t, r, "DR-2", "CUST-1", "LINE-A", "OWNER-2", base.Add(3*time.Hour))
	conflict, err := r.RaiseConflict("DR-2", "DR-1", []string{"new-call"}, []string{"existing-mail"}, base.Add(4*time.Hour))
	if err != nil {
		t.Fatalf("raise conflict: %v", err)
	}
	resolved, err := r.ResolveConflict(conflict.ID, impl.ConflictKeepExisting, base.Add(5*time.Hour))
	if err != nil {
		t.Fatalf("resolve conflict: %v", err)
	}
	if resolved.State == impl.ConflictPending {
		t.Fatalf("conflict still pending: %+v", resolved)
	}
	if resolved.Resolution != impl.ConflictKeepExisting {
		t.Fatalf("resolution = %q", resolved.Resolution)
	}
	existing, err := r.Registration("DR-1")
	if err != nil {
		t.Fatalf("existing registration: %v", err)
	}
	if existing.State != impl.RegProtected {
		t.Fatalf("existing state = %q, want %q", existing.State, impl.RegProtected)
	}
	newReg, err := r.Registration("DR-2")
	if err != nil {
		t.Fatalf("new registration: %v", err)
	}
	if newReg.State != impl.RegRejected {
		t.Fatalf("new state = %q, want %q", newReg.State, impl.RegRejected)
	}
}

func TestResolveConflictJointFollow(t *testing.T) {
	r, base := marketingFixture(t)
	mustProtected(t, r, "DR-1", "CUST-1", "LINE-A", base)
	mustSubmit(t, r, "DR-2", "CUST-1", "LINE-A", "OWNER-2", base.Add(3*time.Hour))
	conflict, err := r.RaiseConflict("DR-2", "DR-1", []string{"new-call"}, []string{"existing-mail"}, base.Add(4*time.Hour))
	if err != nil {
		t.Fatalf("raise conflict: %v", err)
	}
	resolved, err := r.ResolveConflict(conflict.ID, impl.ConflictJointFollow, base.Add(5*time.Hour))
	if err != nil {
		t.Fatalf("resolve conflict: %v", err)
	}
	if resolved.Resolution != impl.ConflictJointFollow {
		t.Fatalf("resolution = %q", resolved.Resolution)
	}
	newReg, err := r.Registration("DR-2")
	if err != nil {
		t.Fatalf("new registration: %v", err)
	}
	if newReg.State != impl.RegApproved || !newReg.JointFollow {
		t.Fatalf("new registration = %+v", newReg)
	}
}

func TestRenewExtendsWindowOnce(t *testing.T) {
	r, base := marketingFixture(t)
	mustProtected(t, r, "DR-1", "CUST-1", "LINE-A", base)
	newEnd := base.Add(96 * time.Hour)
	win, err := r.Renew("DR-1", newEnd, base.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	if !win.End.Equal(newEnd) {
		t.Fatalf("end = %v, want %v", win.End, newEnd)
	}
	if win.State != impl.WindowRenewed {
		t.Fatalf("window state = %q, want %q", win.State, impl.WindowRenewed)
	}
	if win.RenewalCount != 1 {
		t.Fatalf("renewal count = %d, want 1", win.RenewalCount)
	}
	active, err := r.ActiveFor("CUST-1", "LINE-A", base.Add(60*time.Hour))
	if err != nil {
		t.Fatalf("active for after renewal: %v", err)
	}
	if active.ID != "DR-1" {
		t.Fatalf("active id = %q", active.ID)
	}
}

func TestSecondRenewalRejected(t *testing.T) {
	r, base := marketingFixture(t)
	mustProtected(t, r, "DR-1", "CUST-1", "LINE-A", base)
	if _, err := r.Renew("DR-1", base.Add(96*time.Hour), base.Add(24*time.Hour)); err != nil {
		t.Fatalf("first renew: %v", err)
	}
	_, err := r.Renew("DR-1", base.Add(120*time.Hour), base.Add(25*time.Hour))
	if !errors.Is(err, impl.ErrRenewalExhausted) {
		t.Fatalf("err = %v, want ErrRenewalExhausted", err)
	}
	win, err := r.Window("DR-1")
	if err != nil {
		t.Fatalf("window: %v", err)
	}
	if !win.End.Equal(base.Add(96 * time.Hour)) {
		t.Fatalf("end changed to %v", win.End)
	}
}

func TestExpireMarksRegistrationReadOnly(t *testing.T) {
	r, base := marketingFixture(t)
	win := mustProtected(t, r, "DR-1", "CUST-1", "LINE-A", base)
	if !win.End.Equal(base.Add(50 * time.Hour)) {
		t.Fatalf("fixture end = %v", win.End)
	}
	expired := r.Expire(base.Add(51 * time.Hour))
	if len(expired) != 1 || expired[0] != "DR-1" {
		t.Fatalf("expired = %#v", expired)
	}
	reg, err := r.Registration("DR-1")
	if err != nil {
		t.Fatalf("registration: %v", err)
	}
	if reg.State != impl.RegExpired {
		t.Fatalf("state = %q, want %q", reg.State, impl.RegExpired)
	}
	window, err := r.Window("DR-1")
	if err != nil {
		t.Fatalf("window: %v", err)
	}
	if window.State != impl.WindowExpired {
		t.Fatalf("window state = %q, want %q", window.State, impl.WindowExpired)
	}
	if _, err := r.Renew("DR-1", base.Add(72*time.Hour), base.Add(52*time.Hour)); !errors.Is(err, impl.ErrExpiredReadOnly) {
		t.Fatalf("renew err = %v, want ErrExpiredReadOnly", err)
	}
	if _, err := r.Approve("DR-1", base.Add(52*time.Hour)); !errors.Is(err, impl.ErrExpiredReadOnly) {
		t.Fatalf("approve err = %v, want ErrExpiredReadOnly", err)
	}
}

func TestExpiredRegistrationDoesNotBlockNewRegistration(t *testing.T) {
	r, base := marketingFixture(t)
	mustProtected(t, r, "DR-1", "CUST-1", "LINE-A", base)
	r.Expire(base.Add(51 * time.Hour))
	mustSubmit(t, r, "DR-2", "CUST-1", "LINE-A", "OWNER-2", base.Add(52*time.Hour))
	if _, err := r.Approve("DR-2", base.Add(53*time.Hour)); err != nil {
		t.Fatalf("approve new registration: %v", err)
	}
	if _, err := r.OpenWindow("DR-2", base.Add(54*time.Hour), base.Add(100*time.Hour)); err != nil {
		t.Fatalf("open new window: %v", err)
	}
	active, err := r.ActiveFor("CUST-1", "LINE-A", base.Add(55*time.Hour))
	if err != nil {
		t.Fatalf("active for: %v", err)
	}
	if active.ID != "DR-2" {
		t.Fatalf("active id = %q, want DR-2", active.ID)
	}
}

func TestRaiseConflictRequiresSameCustomerAndProductLine(t *testing.T) {
	r, base := marketingFixture(t)
	mustSubmit(t, r, "DR-1", "CUST-1", "LINE-A", "OWNER-1", base)
	mustSubmit(t, r, "DR-2", "CUST-2", "LINE-A", "OWNER-2", base.Add(time.Minute))
	_, err := r.RaiseConflict("DR-2", "DR-1", []string{"new-call"}, []string{"existing-mail"}, base.Add(time.Hour))
	if !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("err = %v, want ErrInvalidInput", err)
	}
}
