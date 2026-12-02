package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-crm-01"
)

var tierNow = time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)

func newTierModule() *impl.CrmTierCycle {
	c := impl.NewCrmTierCycle(impl.TierCycleConfig{
		Thresholds: map[string]int64{
			impl.TierSilver:   100,
			impl.TierGold:     300,
			impl.TierPlatinum: 600,
		},
		MaxCycles:          8,
		MaxMembersPerCycle: 8,
	})
	c.SetNow(tierNow)
	return c
}

func monthWindow(month int) (time.Time, time.Time) {
	start := time.Date(2026, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0).Add(-time.Second)
	return start, end
}

func openMonthCycle(t *testing.T, c *impl.CrmTierCycle, cycleID string, month int) impl.TierCycle {
	t.Helper()
	start, end := monthWindow(month)
	cycle, err := c.OpenCycle(cycleID, start, end)
	if err != nil {
		t.Fatalf("OpenCycle(%q) failed: %v", cycleID, err)
	}
	return cycle
}

func accruePoints(t *testing.T, c *impl.CrmTierCycle, cycleID, memberID string, points int64) impl.AccrualResult {
	t.Helper()
	result, err := c.Accrue(cycleID, memberID, points, "order")
	if err != nil {
		t.Fatalf("Accrue(%q, %q, %d) failed: %v", cycleID, memberID, points, err)
	}
	return result
}

func closeCycle(t *testing.T, c *impl.CrmTierCycle, cycleID string) impl.CycleSettlement {
	t.Helper()
	settlement, err := c.CloseCycle(cycleID)
	if err != nil {
		t.Fatalf("CloseCycle(%q) failed: %v", cycleID, err)
	}
	return settlement
}

func publishCycle(t *testing.T, c *impl.CrmTierCycle, cycleID string) impl.CycleSettlement {
	t.Helper()
	settlement, err := c.Publish(cycleID)
	if err != nil {
		t.Fatalf("Publish(%q) failed: %v", cycleID, err)
	}
	return settlement
}

func requireTier(t *testing.T, c *impl.CrmTierCycle, memberID, want string) impl.MemberTier {
	t.Helper()
	tier, ok := c.GetTier(memberID)
	if !ok {
		t.Fatalf("GetTier(%q) not found", memberID)
	}
	if tier.Tier != want {
		t.Fatalf("tier of %q = %q, want %q", memberID, tier.Tier, want)
	}
	return tier
}

func cycleAccount(t *testing.T, ex impl.TierExplanation, cycleID string) impl.CycleAccount {
	t.Helper()
	for _, account := range ex.Cycles {
		if account.CycleID == cycleID {
			return account
		}
	}
	t.Fatalf("explanation has no cycle %q: %+v", cycleID, ex.Cycles)
	return impl.CycleAccount{}
}

func changeOfKind(t *testing.T, changes []impl.TierChangeOrder, kind string) impl.TierChangeOrder {
	t.Helper()
	for _, change := range changes {
		if change.Kind == kind {
			return change
		}
	}
	t.Fatalf("no %q change order in %+v", kind, changes)
	return impl.TierChangeOrder{}
}

func makeGoldMember(t *testing.T, c *impl.CrmTierCycle, memberID string) {
	t.Helper()
	openMonthCycle(t, c, "2026-01", 1)
	accruePoints(t, c, "2026-01", memberID, 350)
	closeCycle(t, c, "2026-01")
	publishCycle(t, c, "2026-01")
	requireTier(t, c, memberID, impl.TierGold)
}

func TestOpenCycleValidationAndLimit(t *testing.T) {
	c := newTierModule()
	start, end := monthWindow(1)
	cycle, err := c.OpenCycle("2026-01", start, end)
	if err != nil {
		t.Fatalf("OpenCycle(2026-01) failed: %v", err)
	}
	if cycle.ID != "2026-01" || cycle.State != impl.CycleOpen {
		t.Fatalf("opened cycle = %+v, want id 2026-01 in open state", cycle)
	}
	if !cycle.Start.Equal(start) || !cycle.End.Equal(end) {
		t.Fatalf("opened cycle window = %v..%v, want %v..%v", cycle.Start, cycle.End, start, end)
	}
	if _, err := c.OpenCycle("2026-01", start, end); !errors.Is(err, impl.ErrCycleExists) {
		t.Fatalf("duplicate cycle error = %v, want ErrCycleExists", err)
	}
	if _, err := c.OpenCycle("  ", start, end); !errors.Is(err, impl.ErrInvalidCycle) {
		t.Fatalf("blank cycle id error = %v, want ErrInvalidCycle", err)
	}
	if _, err := c.OpenCycle("2026-02", end, start); !errors.Is(err, impl.ErrInvalidCycle) {
		t.Fatalf("reversed window error = %v, want ErrInvalidCycle", err)
	}

	limited := impl.NewCrmTierCycle(impl.TierCycleConfig{
		Thresholds:         map[string]int64{impl.TierSilver: 100},
		MaxCycles:          2,
		MaxMembersPerCycle: 4,
	})
	limited.SetNow(tierNow)
	for _, id := range []string{"c1", "c2"} {
		if _, err := limited.OpenCycle(id, start, end); err != nil {
			t.Fatalf("OpenCycle(%q) under limit failed: %v", id, err)
		}
	}
	if _, err := limited.OpenCycle("c3", start, end); !errors.Is(err, impl.ErrCycleLimit) {
		t.Fatalf("cycle over limit error = %v, want ErrCycleLimit", err)
	}
}

func TestAccrueValidationAndLedger(t *testing.T) {
	c := newTierModule()
	openMonthCycle(t, c, "2026-01", 1)

	if _, err := c.Accrue("missing", "m-1", 10, "order"); !errors.Is(err, impl.ErrCycleNotFound) {
		t.Fatalf("unknown cycle error = %v, want ErrCycleNotFound", err)
	}
	if _, err := c.Accrue("2026-01", "  ", 10, "order"); !errors.Is(err, impl.ErrInvalidMember) {
		t.Fatalf("blank member error = %v, want ErrInvalidMember", err)
	}
	if _, err := c.Accrue("2026-01", "m-1", 0, "order"); !errors.Is(err, impl.ErrInvalidPoints) {
		t.Fatalf("zero points error = %v, want ErrInvalidPoints", err)
	}
	if _, err := c.Accrue("2026-01", "m-1", 10, "  "); !errors.Is(err, impl.ErrInvalidSource) {
		t.Fatalf("blank source error = %v, want ErrInvalidSource", err)
	}

	result := accruePoints(t, c, "2026-01", "m-1", 120)
	if result.AccrualID == "" {
		t.Fatal("accrual returned an empty identifier")
	}
	if result.CycleID != "2026-01" || result.MemberID != "m-1" || result.Points != 120 {
		t.Fatalf("accrual = %+v, want 120 points in 2026-01 for m-1", result)
	}
	if result.EffectivePoints != 120 || result.Pending {
		t.Fatalf("accrual effective points = %d pending = %v, want 120 and false", result.EffectivePoints, result.Pending)
	}

	ex := c.Explain("m-1")
	if ex.Tier != impl.TierBasic || !ex.Active {
		t.Fatalf("explanation = %+v, want active member on basic tier", ex)
	}
	account := cycleAccount(t, ex, "2026-01")
	if account.Accrued != 120 || account.Refunded != 0 || account.Effective != 120 {
		t.Fatalf("cycle account = %+v, want accrued 120 refunded 0 effective 120", account)
	}
}

func TestRefundReversesOriginalCycle(t *testing.T) {
	c := newTierModule()
	openMonthCycle(t, c, "2026-01", 1)
	openMonthCycle(t, c, "2026-02", 2)
	first := accruePoints(t, c, "2026-01", "m-1", 120)
	accruePoints(t, c, "2026-02", "m-1", 80)

	refund, err := c.Refund(first.AccrualID, 50, "return")
	if err != nil {
		t.Fatalf("Refund failed: %v", err)
	}
	if refund.CycleID != "2026-01" || refund.Reversed != 50 || refund.Remaining != 70 {
		t.Fatalf("refund = %+v, want 50 reversed in 2026-01 with 70 remaining", refund)
	}

	ex := c.Explain("m-1")
	january := cycleAccount(t, ex, "2026-01")
	february := cycleAccount(t, ex, "2026-02")
	if january.Effective != 70 || january.Refunded != 50 {
		t.Fatalf("january account = %+v, want effective 70 refunded 50", january)
	}
	if february.Effective != 80 {
		t.Fatalf("february account = %+v, want unchanged effective 80", february)
	}
	if _, err := c.Refund(first.AccrualID, 1000, "too much"); !errors.Is(err, impl.ErrRefundExceeds) {
		t.Fatalf("over refund error = %v, want ErrRefundExceeds", err)
	}
}

func TestUpgradeTakesEffectAtPublish(t *testing.T) {
	c := newTierModule()
	openMonthCycle(t, c, "2026-01", 1)
	accruePoints(t, c, "2026-01", "m-1", 150)

	settlement := closeCycle(t, c, "2026-01")
	if len(settlement.Changes) != 1 {
		t.Fatalf("settlement changes = %+v, want one order", settlement.Changes)
	}
	change := settlement.Changes[0]
	if change.Kind != impl.ChangeUpgrade || change.ToTier != impl.TierSilver {
		t.Fatalf("change = %+v, want upgrade to silver", change)
	}
	if change.State != impl.ChangePendingEffective {
		t.Fatalf("closed change state = %q, want %q", change.State, impl.ChangePendingEffective)
	}
	requireTier(t, c, "m-1", impl.TierBasic)

	published := publishCycle(t, c, "2026-01")
	if published.State != impl.CyclePublished || len(published.Changes) != 1 {
		t.Fatalf("published settlement = %+v, want one change in published state", published)
	}
	requireTier(t, c, "m-1", impl.TierSilver)
	changes := c.ListChanges("m-1")
	if len(changes) != 1 || changes[0].State != impl.ChangeEffective {
		t.Fatalf("changes after publish = %+v, want one effective order", changes)
	}
}

func TestInsufficientPointsEnterGraceNotDowngrade(t *testing.T) {
	c := newTierModule()
	makeGoldMember(t, c, "m-1")
	openMonthCycle(t, c, "2026-02", 2)
	accruePoints(t, c, "2026-02", "m-1", 50)

	settlement := closeCycle(t, c, "2026-02")
	change := changeOfKind(t, settlement.Changes, impl.ChangeDowngrade)
	if change.State != impl.ChangeGrace || change.ToTier != impl.TierBasic {
		t.Fatalf("downgrade order = %+v, want grace order to basic", change)
	}
	requireTier(t, c, "m-1", impl.TierGold)
}

func TestRequirementDuringGraceRevokesDowngrade(t *testing.T) {
	c := newTierModule()
	makeGoldMember(t, c, "m-1")
	openMonthCycle(t, c, "2026-02", 2)
	accruePoints(t, c, "2026-02", "m-1", 50)
	closeCycle(t, c, "2026-02")
	publishCycle(t, c, "2026-02")

	openMonthCycle(t, c, "2026-03", 3)
	accruePoints(t, c, "2026-03", "m-1", 320)
	settlement := closeCycle(t, c, "2026-03")

	downgrades := 0
	for _, change := range settlement.Changes {
		if change.Kind == impl.ChangeDowngrade {
			downgrades++
		}
	}
	if downgrades != 0 {
		t.Fatalf("settlement contains %d new downgrade orders, want 0", downgrades)
	}
	changes := c.ListChanges("m-1")
	grace := changeOfKind(t, changes, impl.ChangeDowngrade)
	if grace.State != impl.ChangeRevoked {
		t.Fatalf("grace order state = %q, want %q", grace.State, impl.ChangeRevoked)
	}
	publishCycle(t, c, "2026-03")
	requireTier(t, c, "m-1", impl.TierGold)
}

func TestGraceCycleExpiryAppliesDowngrade(t *testing.T) {
	c := newTierModule()
	makeGoldMember(t, c, "m-1")
	openMonthCycle(t, c, "2026-02", 2)
	accruePoints(t, c, "2026-02", "m-1", 50)
	closeCycle(t, c, "2026-02")
	publishCycle(t, c, "2026-02")

	openMonthCycle(t, c, "2026-03", 3)
	accruePoints(t, c, "2026-03", "m-1", 50)
	closeCycle(t, c, "2026-03")
	grace := changeOfKind(t, c.ListChanges("m-1"), impl.ChangeDowngrade)
	if grace.State != impl.ChangePendingEffective {
		t.Fatalf("grace order after expiry = %q, want %q", grace.State, impl.ChangePendingEffective)
	}
	requireTier(t, c, "m-1", impl.TierGold)

	publishCycle(t, c, "2026-03")
	requireTier(t, c, "m-1", impl.TierBasic)
	grace = changeOfKind(t, c.ListChanges("m-1"), impl.ChangeDowngrade)
	if grace.State != impl.ChangeEffective {
		t.Fatalf("grace order after publish = %q, want %q", grace.State, impl.ChangeEffective)
	}
}

func TestRepeatedCloseKeepsFirstSettlement(t *testing.T) {
	c := newTierModule()
	openMonthCycle(t, c, "2026-01", 1)
	accruePoints(t, c, "2026-01", "m-1", 150)

	first := closeCycle(t, c, "2026-01")
	second := closeCycle(t, c, "2026-01")
	if len(first.Changes) != 1 || len(second.Changes) != 1 {
		t.Fatalf("change counts first=%d second=%d, want 1 and 1", len(first.Changes), len(second.Changes))
	}
	if first.Changes[0].ID != second.Changes[0].ID {
		t.Fatalf("second close change id = %q, want first id %q", second.Changes[0].ID, first.Changes[0].ID)
	}
	if !first.SettledAt.Equal(second.SettledAt) {
		t.Fatalf("second close settled at %v, want first %v", second.SettledAt, first.SettledAt)
	}
	requireTier(t, c, "m-1", impl.TierBasic)
	if len(c.ListChanges("m-1")) != 1 {
		t.Fatalf("change orders = %d, want 1", len(c.ListChanges("m-1")))
	}
}

func TestMemberLimitDefersAndRetainsPoints(t *testing.T) {
	c := impl.NewCrmTierCycle(impl.TierCycleConfig{
		Thresholds:         map[string]int64{impl.TierSilver: 100, impl.TierGold: 300},
		MaxCycles:          4,
		MaxMembersPerCycle: 1,
	})
	c.SetNow(tierNow)
	openMonthCycle(t, c, "2026-01", 1)
	accruePoints(t, c, "2026-01", "m-1", 150)

	deferred, err := c.Accrue("2026-01", "m-2", 400, "order")
	if err != nil {
		t.Fatalf("deferred accrual failed: %v", err)
	}
	if !deferred.Pending {
		t.Fatalf("second member accrual = %+v, want pending true", deferred)
	}
	if deferred.EffectivePoints != 400 {
		t.Fatalf("deferred effective points = %d, want 400 retained", deferred.EffectivePoints)
	}
	pending := c.PendingMembers("2026-01")
	if len(pending) != 1 || pending[0].MemberID != "m-2" || pending[0].Points != 400 {
		t.Fatalf("pending members = %+v, want m-2 with 400 points", pending)
	}

	settlement := closeCycle(t, c, "2026-01")
	if len(settlement.Deferred) != 1 || settlement.Deferred[0] != "m-2" {
		t.Fatalf("settlement deferred = %v, want [m-2]", settlement.Deferred)
	}
	if len(settlement.Changes) != 1 || settlement.Changes[0].MemberID != "m-1" {
		t.Fatalf("settlement changes = %+v, want only m-1", settlement.Changes)
	}
	if got := cycleAccount(t, c.Explain("m-2"), "2026-01").Effective; got != 400 {
		t.Fatalf("deferred member retained points = %d, want 400", got)
	}
	publishCycle(t, c, "2026-01")
}

func TestConcurrentAccrualForSameMemberIsSerial(t *testing.T) {
	c := newTierModule()
	openMonthCycle(t, c, "2026-01", 1)

	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Accrue("2026-01", "m-1", 10, "concurrent")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Accrue failed: %v", err)
		}
	}
	if got := cycleAccount(t, c.Explain("m-1"), "2026-01").Effective; got != 400 {
		t.Fatalf("effective points after 40 accruals = %d, want 400", got)
	}
	if got := len(c.PendingMembers("2026-01")); got != 0 {
		t.Fatalf("pending members = %d, want 0", got)
	}
}

func TestSettlementSealsCycle(t *testing.T) {
	c := newTierModule()
	openMonthCycle(t, c, "2026-01", 1)
	accrual := accruePoints(t, c, "2026-01", "m-1", 120)
	closeCycle(t, c, "2026-01")

	if _, err := c.Accrue("2026-01", "m-1", 30, "late"); !errors.Is(err, impl.ErrCycleState) {
		t.Fatalf("late accrual error = %v, want ErrCycleState", err)
	}
	if _, err := c.Refund(accrual.AccrualID, 10, "late"); !errors.Is(err, impl.ErrCycleState) {
		t.Fatalf("late refund error = %v, want ErrCycleState", err)
	}
	if got := cycleAccount(t, c.Explain("m-1"), "2026-01").Effective; got != 120 {
		t.Fatalf("effective points after rejected late entries = %d, want 120", got)
	}
}

func TestPublishRequiresClosedCycle(t *testing.T) {
	c := newTierModule()
	openMonthCycle(t, c, "2026-01", 1)
	if _, err := c.Publish("2026-01"); !errors.Is(err, impl.ErrCycleState) {
		t.Fatalf("publish open cycle error = %v, want ErrCycleState", err)
	}
	if _, err := c.Publish("missing"); !errors.Is(err, impl.ErrCycleNotFound) {
		t.Fatalf("publish unknown cycle error = %v, want ErrCycleNotFound", err)
	}

	accruePoints(t, c, "2026-01", "m-1", 150)
	closeCycle(t, c, "2026-01")
	first := publishCycle(t, c, "2026-01")
	second := publishCycle(t, c, "2026-01")
	if first.State != impl.CyclePublished || second.State != impl.CyclePublished {
		t.Fatalf("publish states = %q and %q, want published", first.State, second.State)
	}
	if len(second.Changes) != 1 || second.Changes[0].ID != first.Changes[0].ID {
		t.Fatalf("repeat publish changes = %+v, want the first order", second.Changes)
	}
}

func TestSnapshotRestoreKeepsPublishedState(t *testing.T) {
	c := newTierModule()
	openMonthCycle(t, c, "2026-01", 1)
	accruePoints(t, c, "2026-01", "m-1", 350)
	closeCycle(t, c, "2026-01")
	publishCycle(t, c, "2026-01")
	firstChange := c.ListChanges("m-1")[0]

	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newTierModule()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	requireTier(t, restored, "m-1", impl.TierGold)
	changes := restored.ListChanges("m-1")
	if len(changes) != 1 || changes[0].ID != firstChange.ID || changes[0].State != impl.ChangeEffective {
		t.Fatalf("restored changes = %+v, want the effective first order", changes)
	}
	again := closeCycle(t, restored, "2026-01")
	if len(again.Changes) != 1 || again.Changes[0].ID != firstChange.ID {
		t.Fatalf("close after restore = %+v, want the first settlement", again.Changes)
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
	requireTier(t, restored, "m-1", impl.TierGold)
}

func TestChangeOrdersKeepCreationOrder(t *testing.T) {
	c := newTierModule()
	openMonthCycle(t, c, "2026-01", 1)
	accruePoints(t, c, "2026-01", "m-1", 150)
	closeCycle(t, c, "2026-01")
	publishCycle(t, c, "2026-01")

	c.SetNow(tierNow.Add(8 * 24 * time.Hour))
	openMonthCycle(t, c, "2026-02", 2)
	accruePoints(t, c, "2026-02", "m-1", 350)
	closeCycle(t, c, "2026-02")
	publishCycle(t, c, "2026-02")

	changes := c.ListChanges("m-1")
	if len(changes) != 2 {
		t.Fatalf("change orders = %d, want 2", len(changes))
	}
	if changes[0].Kind != impl.ChangeUpgrade || changes[0].ToTier != impl.TierSilver || changes[0].State != impl.ChangeEffective {
		t.Fatalf("first change = %+v, want effective upgrade to silver", changes[0])
	}
	if changes[1].Kind != impl.ChangeUpgrade || changes[1].ToTier != impl.TierGold || changes[1].State != impl.ChangeEffective {
		t.Fatalf("second change = %+v, want effective upgrade to gold", changes[1])
	}
	if changes[1].CreatedAt.Before(changes[0].CreatedAt) {
		t.Fatalf("second change created at %v before first %v", changes[1].CreatedAt, changes[0].CreatedAt)
	}
}

func TestExplainShowsAccruedRefundedEffective(t *testing.T) {
	c := newTierModule()
	openMonthCycle(t, c, "2026-01", 1)
	accrual := accruePoints(t, c, "2026-01", "m-1", 120)
	if _, err := c.Refund(accrual.AccrualID, 20, "partial return"); err != nil {
		t.Fatalf("Refund failed: %v", err)
	}

	ex := c.Explain("m-1")
	if ex.MemberID != "m-1" || ex.Tier != impl.TierBasic {
		t.Fatalf("explanation = %+v, want member m-1 on basic", ex)
	}
	account := cycleAccount(t, ex, "2026-01")
	if account.Accrued != 120 || account.Refunded != 20 || account.Effective != 100 {
		t.Fatalf("account = %+v, want 120 accrued, 20 refunded, 100 effective", account)
	}
	if len(ex.Changes) != 0 {
		t.Fatalf("changes before close = %+v, want none", ex.Changes)
	}
	if got := fmt.Sprintf("%d/%d/%d", account.Accrued, account.Refunded, account.Effective); got != "120/20/100" {
		t.Fatalf("account summary = %q, want 120/20/100", got)
	}
}
