package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-support-09"
)

var priorityTestNow = time.Date(2026, 6, 8, 9, 30, 0, 0, time.UTC)

func priorityRank(score int) string {
	switch {
	case score <= 1:
		return impl.PriorityLow
	case score == 2:
		return impl.PriorityMedium
	case score == 3:
		return impl.PriorityHigh
	default:
		return impl.PriorityUrgent
	}
}

func priorityMatrixTable() map[string]string {
	tiers := map[string]int{impl.TierStandard: 0, impl.TierPremium: 1, impl.TierStrategic: 2}
	urgencies := map[string]int{impl.UrgencyNormal: 0, impl.UrgencyHigh: 1, impl.UrgencyCritical: 2}
	impacts := map[string]int{impl.ImpactSingle: 0, impl.ImpactMulti: 1, impl.ImpactAllTenant: 2}
	table := make(map[string]string)
	for tier, tr := range tiers {
		for urgency, ur := range urgencies {
			for impact, ir := range impacts {
				table[tier+"|"+urgency+"|"+impact] = priorityRank(tr + ur + ir)
			}
		}
	}
	return table
}

func newPriorityModule(total, maxHistory, maxCustomers int) *impl.SupportPriorityMatrix {
	m := impl.NewSupportPriorityMatrix(impl.PriorityConfig{
		Matrix:                priorityMatrixTable(),
		TotalCustomers:        total,
		MaxCustomersPerTicket: maxCustomers,
		MaxHistory:            maxHistory,
	})
	m.SetNow(priorityTestNow)
	return m
}

func mustRegister(t *testing.T, m *impl.SupportPriorityMatrix, customerID, tier string) impl.Customer {
	t.Helper()
	c, err := m.RegisterCustomer(customerID, tier)
	if err != nil {
		t.Fatalf("RegisterCustomer(%q, %q) failed: %v", customerID, tier, err)
	}
	return c
}

func mustOpenTicket(t *testing.T, m *impl.SupportPriorityMatrix, ticketID, urgency string) impl.Ticket {
	t.Helper()
	ticket, err := m.OpenTicket(ticketID, urgency)
	if err != nil {
		t.Fatalf("OpenTicket(%q, %q) failed: %v", ticketID, urgency, err)
	}
	return ticket
}

func mustAssess(t *testing.T, m *impl.SupportPriorityMatrix, ticketID string, customers []string) impl.PriorityAssessment {
	t.Helper()
	a, err := m.Assess(ticketID, customers)
	if err != nil {
		t.Fatalf("Assess(%q, %v) failed: %v", ticketID, customers, err)
	}
	return a
}

func TestRegisterCustomerValidation(t *testing.T) {
	m := newPriorityModule(3, 8, 8)

	c := mustRegister(t, m, "cust-1", impl.TierStandard)
	if c.CustomerID != "cust-1" || c.Tier != impl.TierStandard {
		t.Fatalf("registered customer = %+v, want cust-1 standard", c)
	}
	if _, err := m.RegisterCustomer("  ", impl.TierStandard); !errors.Is(err, impl.ErrInvalidCustomer) {
		t.Fatalf("blank customer error = %v, want ErrInvalidCustomer", err)
	}
	if _, err := m.RegisterCustomer("cust-2", "gold"); !errors.Is(err, impl.ErrInvalidTier) {
		t.Fatalf("unknown tier error = %v, want ErrInvalidTier", err)
	}
	if _, err := m.RegisterCustomer("cust-1", impl.TierPremium); !errors.Is(err, impl.ErrCustomerExists) {
		t.Fatalf("duplicate customer error = %v, want ErrCustomerExists", err)
	}
	updated, err := m.UpdateCustomerTier("cust-1", impl.TierStrategic)
	if err != nil {
		t.Fatalf("UpdateCustomerTier failed: %v", err)
	}
	if updated.Tier != impl.TierStrategic {
		t.Fatalf("updated tier = %q, want strategic", updated.Tier)
	}
	if _, err := m.UpdateCustomerTier("cust-9", impl.TierStandard); !errors.Is(err, impl.ErrCustomerNotFound) {
		t.Fatalf("unknown update error = %v, want ErrCustomerNotFound", err)
	}
}

func TestOpenTicketValidation(t *testing.T) {
	m := newPriorityModule(3, 8, 8)

	ticket := mustOpenTicket(t, m, "ticket-1", impl.UrgencyHigh)
	if ticket.Status != impl.TicketOpen || ticket.Priority != "" {
		t.Fatalf("new ticket = %+v, want open with empty priority", ticket)
	}
	state, ok := m.TicketState("ticket-1")
	if !ok || state.Urgency != impl.UrgencyHigh {
		t.Fatalf("TicketState = %+v ok=%v, want ticket-1 high", state, ok)
	}
	if _, err := m.OpenTicket("  ", impl.UrgencyNormal); !errors.Is(err, impl.ErrInvalidTicket) {
		t.Fatalf("blank ticket error = %v, want ErrInvalidTicket", err)
	}
	if _, err := m.OpenTicket("ticket-2", "someday"); !errors.Is(err, impl.ErrInvalidUrgency) {
		t.Fatalf("unknown urgency error = %v, want ErrInvalidUrgency", err)
	}
	if _, err := m.OpenTicket("ticket-1", impl.UrgencyNormal); !errors.Is(err, impl.ErrTicketExists) {
		t.Fatalf("duplicate ticket error = %v, want ErrTicketExists", err)
	}
	if _, ok := m.TicketState("ticket-9"); ok {
		t.Fatal("unknown ticket reported as present")
	}
}

func TestAssessComputesMatrixPriority(t *testing.T) {
	m := newPriorityModule(3, 8, 8)
	mustRegister(t, m, "cust-1", impl.TierStandard)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyNormal)

	a := mustAssess(t, m, "ticket-1", []string{"cust-1"})
	if a.AssessmentID == "" {
		t.Fatal("assessment has empty identifier")
	}
	if a.Priority != impl.PriorityLow || a.ImpactLevel != impl.ImpactSingle {
		t.Fatalf("assessment = %+v, want low single", a)
	}
	if a.ImpactCount != 1 || a.TopTier != impl.TierStandard {
		t.Fatalf("assessment counts = %+v, want one standard customer", a)
	}
	if a.MatrixVersion != 1 || a.Status != impl.AssessmentEffective {
		t.Fatalf("assessment version/status = %+v, want version 1 effective", a)
	}
	if a.Urgency != impl.UrgencyNormal {
		t.Fatalf("assessment urgency = %q, want normal", a.Urgency)
	}
	current, ok := m.Effective("ticket-1")
	if !ok || current.AssessmentID != a.AssessmentID {
		t.Fatalf("Effective = %+v ok=%v, want the new assessment", current, ok)
	}
	ticket, _ := m.TicketState("ticket-1")
	if ticket.Priority != impl.PriorityLow {
		t.Fatalf("ticket priority = %q, want low", ticket.Priority)
	}
	scope := m.Scope("ticket-1")
	if len(scope) != 1 || scope[0] != "cust-1" {
		t.Fatalf("scope = %v, want [cust-1]", scope)
	}
}

func TestAssessRejectsUnknownCustomerAndEmptyScope(t *testing.T) {
	m := newPriorityModule(3, 8, 8)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyNormal)

	if _, err := m.Assess("ticket-9", []string{"cust-1"}); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("unknown ticket assess error = %v, want ErrTicketNotFound", err)
	}
	if _, err := m.Assess("ticket-1", nil); !errors.Is(err, impl.ErrInvalidImpact) {
		t.Fatalf("empty impact error = %v, want ErrInvalidImpact", err)
	}
	if _, err := m.Assess("ticket-1", []string{"cust-9"}); !errors.Is(err, impl.ErrCustomerNotFound) {
		t.Fatalf("unknown customer assess error = %v, want ErrCustomerNotFound", err)
	}
	if _, ok := m.Effective("ticket-1"); ok {
		t.Fatal("failed assessments left an effective record")
	}
}

func TestAssessImpactLevels(t *testing.T) {
	m := newPriorityModule(3, 8, 8)
	mustRegister(t, m, "cust-1", impl.TierStandard)
	mustRegister(t, m, "cust-2", impl.TierStandard)
	mustRegister(t, m, "cust-3", impl.TierStandard)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyHigh)

	first := mustAssess(t, m, "ticket-1", []string{"cust-1"})
	if first.ImpactLevel != impl.ImpactSingle || first.Priority != impl.PriorityLow {
		t.Fatalf("single impact = %+v, want single low", first)
	}
	second := mustAssess(t, m, "ticket-1", []string{"cust-1", "cust-2", "cust-1"})
	if second.ImpactLevel != impl.ImpactMulti || second.ImpactCount != 2 {
		t.Fatalf("multi impact = %+v, want multi with two customers", second)
	}
	if second.Priority != impl.PriorityMedium {
		t.Fatalf("multi priority = %q, want medium", second.Priority)
	}
	third := mustAssess(t, m, "ticket-1", []string{"cust-1", "cust-2", "cust-3"})
	if third.ImpactLevel != impl.ImpactAllTenant || third.ImpactCount != 3 {
		t.Fatalf("all tenant impact = %+v, want three customers", third)
	}
	if third.Priority != impl.PriorityHigh {
		t.Fatalf("all tenant priority = %q, want high", third.Priority)
	}

	history := m.History("ticket-1")
	if len(history) != 3 {
		t.Fatalf("history length = %d, want 3", len(history))
	}
	if history[0].Status != impl.AssessmentSuperseded || history[1].Status != impl.AssessmentSuperseded || history[2].Status != impl.AssessmentEffective {
		t.Fatalf("history statuses = %q %q %q, want superseded superseded effective",
			history[0].Status, history[1].Status, history[2].Status)
	}
}

func TestRaiseRejectsInvalidScopeAndKeepsAssessment(t *testing.T) {
	m := newPriorityModule(4, 8, 8)
	mustRegister(t, m, "cust-1", impl.TierStandard)
	mustRegister(t, m, "cust-2", impl.TierStandard)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyHigh)
	original := mustAssess(t, m, "ticket-1", []string{"cust-1", "cust-2"})
	if original.ImpactCount != 2 || original.Priority != impl.PriorityMedium {
		t.Fatalf("initial assessment = %+v, want medium over two customers", original)
	}

	if _, err := m.Raise("ticket-1", nil); !errors.Is(err, impl.ErrInvalidImpact) {
		t.Fatalf("raise with empty set error = %v, want ErrInvalidImpact", err)
	}
	if _, err := m.Raise("ticket-1", []string{"cust-9"}); !errors.Is(err, impl.ErrCustomerNotFound) {
		t.Fatalf("raise with unknown customer error = %v, want ErrCustomerNotFound", err)
	}

	current, ok := m.Effective("ticket-1")
	if !ok || current.AssessmentID != original.AssessmentID {
		t.Fatalf("effective after rejected raises = %+v ok=%v, want original assessment", current, ok)
	}
	scope := m.Scope("ticket-1")
	inScope := map[string]bool{}
	for _, customerID := range scope {
		inScope[customerID] = true
	}
	if len(scope) != 2 || !inScope["cust-1"] || !inScope["cust-2"] {
		t.Fatalf("scope after rejected raises = %v, want cust-1 and cust-2", scope)
	}
	if ticket, _ := m.TicketState("ticket-1"); ticket.Priority != impl.PriorityMedium {
		t.Fatalf("ticket priority after rejected raises = %q, want medium", ticket.Priority)
	}
}

func TestShrinkAppliesAtNextEvaluationPoint(t *testing.T) {
	m := newPriorityModule(3, 8, 8)
	mustRegister(t, m, "cust-1", impl.TierStandard)
	mustRegister(t, m, "cust-2", impl.TierStandard)
	mustRegister(t, m, "cust-3", impl.TierStandard)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyHigh)
	mustAssess(t, m, "ticket-1", []string{"cust-1", "cust-2", "cust-3"})

	if _, err := m.Shrink("ticket-1", []string{"cust-2", "cust-3"}); err != nil {
		t.Fatalf("Shrink failed: %v", err)
	}
	current, ok := m.Effective("ticket-1")
	if !ok {
		t.Fatal("no effective assessment after shrink")
	}
	if current.Priority != impl.PriorityHigh {
		t.Fatalf("priority before evaluation point = %q, want unchanged high", current.Priority)
	}
	if scope := m.Scope("ticket-1"); len(scope) != 3 {
		t.Fatalf("scope before evaluation point = %v, want three customers", scope)
	}

	next, err := m.AdvanceEvaluation("ticket-1")
	if err != nil {
		t.Fatalf("AdvanceEvaluation failed: %v", err)
	}
	if next.Priority != impl.PriorityLow || next.ImpactCount != 1 || next.ImpactLevel != impl.ImpactSingle {
		t.Fatalf("assessment after evaluation point = %+v, want low single", next)
	}
	if scope := m.Scope("ticket-1"); len(scope) != 1 || scope[0] != "cust-1" {
		t.Fatalf("scope after evaluation point = %v, want [cust-1]", scope)
	}
	ticket, _ := m.TicketState("ticket-1")
	if ticket.Priority != impl.PriorityLow {
		t.Fatalf("ticket priority after evaluation point = %q, want low", ticket.Priority)
	}
}

func TestShrinkRejectsCustomerOutsideScope(t *testing.T) {
	m := newPriorityModule(3, 8, 8)
	mustRegister(t, m, "cust-1", impl.TierStandard)
	mustRegister(t, m, "cust-2", impl.TierStandard)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyHigh)
	mustAssess(t, m, "ticket-1", []string{"cust-1"})

	if _, err := m.Shrink("ticket-1", []string{"cust-2"}); !errors.Is(err, impl.ErrInvalidImpact) {
		t.Fatalf("shrink outside scope error = %v, want ErrInvalidImpact", err)
	}
	if scope := m.Scope("ticket-1"); len(scope) != 1 || scope[0] != "cust-1" {
		t.Fatalf("scope after rejected shrink = %v, want unchanged", scope)
	}
}

func TestAssignedTicketKeepsPriorityAfterTierDrop(t *testing.T) {
	m := newPriorityModule(3, 8, 8)
	mustRegister(t, m, "cust-1", impl.TierPremium)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyHigh)
	mustAssess(t, m, "ticket-1", []string{"cust-1"})
	assigned, err := m.Assign("ticket-1", "agent-7")
	if err != nil {
		t.Fatalf("Assign failed: %v", err)
	}
	if assigned.Status != impl.TicketAssigned || assigned.Assignee != "agent-7" {
		t.Fatalf("assigned ticket = %+v, want assigned to agent-7", assigned)
	}
	if _, err := m.UpdateCustomerTier("cust-1", impl.TierStandard); err != nil {
		t.Fatalf("UpdateCustomerTier failed: %v", err)
	}
	current, ok := m.Effective("ticket-1")
	if !ok || current.Priority != impl.PriorityMedium {
		t.Fatalf("priority right after tier drop = %+v ok=%v, want medium retained", current, ok)
	}
	next, err := m.AdvanceEvaluation("ticket-1")
	if err != nil {
		t.Fatalf("AdvanceEvaluation failed: %v", err)
	}
	if next.Priority != impl.PriorityMedium {
		t.Fatalf("assigned priority after re-evaluation = %q, want medium retained", next.Priority)
	}
	ticket, _ := m.TicketState("ticket-1")
	if ticket.Priority != impl.PriorityMedium {
		t.Fatalf("assigned ticket priority = %q, want medium retained", ticket.Priority)
	}
}

func TestMatrixVersionFrozenPerAssessment(t *testing.T) {
	m := newPriorityModule(3, 8, 8)
	mustRegister(t, m, "cust-1", impl.TierStandard)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyNormal)
	first := mustAssess(t, m, "ticket-1", []string{"cust-1"})
	if first.MatrixVersion != 1 || first.Priority != impl.PriorityLow {
		t.Fatalf("first assessment = %+v, want version 1 low", first)
	}

	replacement := priorityMatrixTable()
	replacement[impl.TierStandard+"|"+impl.UrgencyNormal+"|"+impl.ImpactSingle] = impl.PriorityUrgent
	version, err := m.UpdateMatrix(replacement)
	if err != nil {
		t.Fatalf("UpdateMatrix failed: %v", err)
	}
	if version != 2 {
		t.Fatalf("matrix version = %d, want 2", version)
	}
	if got := m.MatrixVersion(); got != 2 {
		t.Fatalf("MatrixVersion = %d, want 2", got)
	}
	history := m.History("ticket-1")
	if len(history) != 1 || history[0].MatrixVersion != 1 || history[0].Priority != impl.PriorityLow {
		t.Fatalf("frozen history = %+v, want original version 1 low", history)
	}

	second := mustAssess(t, m, "ticket-1", []string{"cust-1"})
	if second.MatrixVersion != 2 || second.Priority != impl.PriorityUrgent {
		t.Fatalf("second assessment = %+v, want version 2 urgent", second)
	}
}

func TestClosedTicketIsNotReassessed(t *testing.T) {
	m := newPriorityModule(3, 8, 8)
	mustRegister(t, m, "cust-1", impl.TierStandard)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyNormal)
	original := mustAssess(t, m, "ticket-1", []string{"cust-1"})

	closed, err := m.CloseTicket("ticket-1")
	if err != nil {
		t.Fatalf("CloseTicket failed: %v", err)
	}
	if closed.Status != impl.TicketClosed {
		t.Fatalf("closed ticket = %+v, want closed", closed)
	}
	if _, err := m.Assess("ticket-1", []string{"cust-1"}); !errors.Is(err, impl.ErrTicketClosed) {
		t.Fatalf("assess closed error = %v, want ErrTicketClosed", err)
	}
	if _, err := m.Raise("ticket-1", []string{"cust-1"}); !errors.Is(err, impl.ErrTicketClosed) {
		t.Fatalf("raise closed error = %v, want ErrTicketClosed", err)
	}
	if _, err := m.Shrink("ticket-1", []string{"cust-1"}); !errors.Is(err, impl.ErrTicketClosed) {
		t.Fatalf("shrink closed error = %v, want ErrTicketClosed", err)
	}
	if _, err := m.Assign("ticket-1", "agent-7"); !errors.Is(err, impl.ErrTicketClosed) {
		t.Fatalf("assign closed error = %v, want ErrTicketClosed", err)
	}
	if _, err := m.CloseTicket("ticket-1"); !errors.Is(err, impl.ErrTicketClosed) {
		t.Fatalf("second close error = %v, want ErrTicketClosed", err)
	}
	current, ok := m.Effective("ticket-1")
	if !ok || current.AssessmentID != original.AssessmentID || current.Priority != impl.PriorityLow {
		t.Fatalf("effective after close = %+v ok=%v, want original record", current, ok)
	}
}

func TestHistoryIsCapped(t *testing.T) {
	m := newPriorityModule(3, 3, 8)
	mustRegister(t, m, "cust-1", impl.TierStandard)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyNormal)

	first := mustAssess(t, m, "ticket-1", []string{"cust-1"})
	for i := 0; i < 4; i++ {
		mustAssess(t, m, "ticket-1", []string{"cust-1"})
	}
	history := m.History("ticket-1")
	if len(history) != 3 {
		t.Fatalf("history length = %d, want the cap of 3", len(history))
	}
	for _, item := range history {
		if item.AssessmentID == first.AssessmentID {
			t.Fatalf("oldest assessment %q still present after cap", first.AssessmentID)
		}
	}
	effective := 0
	for _, item := range history {
		if item.Status == impl.AssessmentEffective {
			effective++
		}
	}
	if effective != 1 {
		t.Fatalf("effective assessments in history = %d, want 1", effective)
	}
}

func TestConcurrentAssessKeepsSingleEffective(t *testing.T) {
	m := newPriorityModule(3, 8, 8)
	mustRegister(t, m, "cust-1", impl.TierStandard)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyNormal)

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.Assess("ticket-1", []string{"cust-1"}); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Assess failed: %v", err)
	}

	effective := 0
	for _, item := range m.History("ticket-1") {
		if item.Status == impl.AssessmentEffective {
			effective++
		}
	}
	if effective != 1 {
		t.Fatalf("effective assessments after concurrency = %d, want exactly 1", effective)
	}
	if _, ok := m.Effective("ticket-1"); !ok {
		t.Fatal("no current assessment after concurrency")
	}
}

func TestSnapshotRestoreKeepsPendingShrink(t *testing.T) {
	m := newPriorityModule(3, 8, 8)
	mustRegister(t, m, "cust-1", impl.TierStandard)
	mustRegister(t, m, "cust-2", impl.TierStandard)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyHigh)
	mustAssess(t, m, "ticket-1", []string{"cust-1", "cust-2"})
	if _, err := m.Assign("ticket-1", "agent-3"); err != nil {
		t.Fatalf("Assign failed: %v", err)
	}
	if _, err := m.Shrink("ticket-1", []string{"cust-2"}); err != nil {
		t.Fatalf("Shrink failed: %v", err)
	}

	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPriorityModule(3, 8, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	current, ok := restored.Effective("ticket-1")
	if !ok || current.Priority != impl.PriorityMedium || len(restored.Scope("ticket-1")) != 2 {
		t.Fatalf("restored effective = %+v ok=%v scope=%v, want medium over two customers",
			current, ok, restored.Scope("ticket-1"))
	}
	ticket, ok := restored.TicketState("ticket-1")
	if !ok || ticket.Status != impl.TicketAssigned || ticket.Assignee != "agent-3" {
		t.Fatalf("restored ticket = %+v ok=%v, want assigned to agent-3", ticket, ok)
	}
	next, err := restored.AdvanceEvaluation("ticket-1")
	if err != nil {
		t.Fatalf("AdvanceEvaluation after restore failed: %v", err)
	}
	if next.Priority != impl.PriorityLow || next.ImpactCount != 1 {
		t.Fatalf("post-restore evaluation = %+v, want pending shrink applied", next)
	}
}

func TestMalformedSnapshotLeavesStateIntact(t *testing.T) {
	m := newPriorityModule(3, 8, 8)
	mustRegister(t, m, "cust-1", impl.TierStandard)
	mustOpenTicket(t, m, "ticket-1", impl.UrgencyNormal)
	original := mustAssess(t, m, "ticket-1", []string{"cust-1"})

	if err := m.Restore([]byte(`{"assessments":[`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(malformed) error = %v, want ErrBadSnapshot", err)
	}
	current, ok := m.Effective("ticket-1")
	if !ok || current.AssessmentID != original.AssessmentID {
		t.Fatalf("effective after malformed restore = %+v ok=%v, want original", current, ok)
	}
	if scope := m.Scope("ticket-1"); len(scope) != 1 || scope[0] != "cust-1" {
		t.Fatalf("scope after malformed restore = %v, want unchanged", scope)
	}
}
