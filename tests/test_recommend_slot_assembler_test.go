package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-recommend-02"
)

func newAssembler() *impl.RecommendSlotAssembler {
	return impl.NewRecommendSlotAssembler(impl.AssemblerConfig{
		MaxSlots:      8,
		MaxDemand:     20,
		BorrowPercent: 30,
	})
}

func configureSlot(t *testing.T, a *impl.RecommendSlotAssembler, cfg impl.SlotConfig) {
	t.Helper()
	if err := a.ConfigureSlot(cfg); err != nil {
		t.Fatalf("configure slot %s: %v", cfg.ID, err)
	}
}

func candidates(ids ...string) []impl.Candidate {
	items := make([]impl.Candidate, 0, len(ids))
	for index, id := range ids {
		items = append(items, impl.Candidate{ID: id, Category: "general", Rank: index})
	}
	return items
}

func findSlot(t *testing.T, assembly impl.Assembly, slotID string) impl.SlotState {
	t.Helper()
	for _, slot := range assembly.Slots {
		if slot.ID == slotID {
			return slot
		}
	}
	t.Fatalf("slot %s not found in assembly %+v", slotID, assembly.Slots)
	return impl.SlotState{}
}

func countOccupancy(assembly impl.Assembly, objectID string) int {
	count := 0
	for _, occupancy := range assembly.Occupancies {
		if occupancy.ObjectID == objectID {
			count++
		}
	}
	return count
}

func TestAssembleReservesByPriority(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "high", Priority: 10, Floor: 1, Order: 1})
	configureSlot(t, a, impl.SlotConfig{ID: "low", Priority: 5, Floor: 1, Order: 2})
	assembly, err := a.AssemblePage(
		"r1",
		[]string{"low", "high"},
		map[string]int{"high": 2, "low": 2},
		map[string][]impl.Candidate{
			"high": candidates("c1", "c2", "c3"),
			"low":  candidates("d1", "d2", "d3"),
		},
	)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if assembly.Status != impl.AssemblyStatusAssembling {
		t.Fatalf("assembly status = %q, want assembling", assembly.Status)
	}
	high := findSlot(t, assembly, "high")
	low := findSlot(t, assembly, "low")
	if len(high.Items) != 2 || high.Items[0] != "c1" || high.Items[1] != "c2" {
		t.Fatalf("high slot items = %v, want [c1 c2]", high.Items)
	}
	if len(low.Items) != 2 || low.Items[0] != "d1" || low.Items[1] != "d2" {
		t.Fatalf("low slot items = %v, want [d1 d2]", low.Items)
	}
	if high.Status != impl.SlotStatusSatisfied || low.Status != impl.SlotStatusSatisfied {
		t.Fatalf("slot statuses = %q,%q, want satisfied", high.Status, low.Status)
	}
	if len(assembly.Occupancies) != 4 {
		t.Fatalf("occupancies = %d, want 4", len(assembly.Occupancies))
	}
}

func TestAssembleRejectsTooManySlots(t *testing.T) {
	a := newAssembler()
	slotIDs := make([]string, 0, 9)
	demands := map[string]int{}
	candidateMap := map[string][]impl.Candidate{}
	for i := 1; i <= 9; i++ {
		id := "s" + string(rune('0'+i))
		configureSlot(t, a, impl.SlotConfig{ID: id, Priority: i, Floor: 0, Order: i})
		slotIDs = append(slotIDs, id)
		demands[id] = 1
		candidateMap[id] = candidates("obj-" + id)
	}

	_, err := a.AssemblePage("r1", slotIDs, demands, candidateMap)
	if !errors.Is(err, impl.ErrTooManySlots) {
		t.Fatalf("nine-slot assemble error = %v, want ErrTooManySlots", err)
	}
}

func TestAssembleRejectsInvalidDemand(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "s1", Priority: 10, Floor: 0, Order: 1})
	pool := map[string][]impl.Candidate{"s1": candidates("c1", "c2")}

	if _, err := a.AssemblePage("r1", []string{"s1"}, map[string]int{"s1": 0}, pool); !errors.Is(err, impl.ErrInvalidDemand) {
		t.Fatalf("zero demand error = %v, want ErrInvalidDemand", err)
	}
	if _, err := a.AssemblePage("r1", []string{"s1"}, map[string]int{"s1": 21}, pool); !errors.Is(err, impl.ErrInvalidDemand) {
		t.Fatalf("demand 21 error = %v, want ErrInvalidDemand", err)
	}
}

func TestCategoryCapLimitsSlot(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "s1", Priority: 10, Floor: 0, CategoryCap: 1, Order: 1})
	assembly, err := a.AssemblePage(
		"r1",
		[]string{"s1"},
		map[string]int{"s1": 2},
		map[string][]impl.Candidate{"s1": {
			{ID: "a1", Category: "shoes", Rank: 0},
			{ID: "a2", Category: "shoes", Rank: 1},
			{ID: "b1", Category: "bags", Rank: 2},
		}},
	)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	slot := findSlot(t, assembly, "s1")
	if len(slot.Items) != 2 || slot.Items[0] != "a1" || slot.Items[1] != "b1" {
		t.Fatalf("slot items = %v, want [a1 b1] under category cap", slot.Items)
	}
	if countOccupancy(assembly, "a2") != 0 {
		t.Fatal("second shoe over the category cap was reserved")
	}
	if slot.Status != impl.SlotStatusSatisfied {
		t.Fatalf("slot status = %q, want satisfied", slot.Status)
	}
}

func TestSameObjectOnlyOneSlot(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "high", Priority: 10, Floor: 0, Order: 1})
	configureSlot(t, a, impl.SlotConfig{ID: "low", Priority: 5, Floor: 0, Order: 2})
	assembly, err := a.AssemblePage(
		"r1",
		[]string{"low", "high"},
		map[string]int{"high": 1, "low": 1},
		map[string][]impl.Candidate{
			"high": candidates("x", "y"),
			"low":  candidates("x", "z"),
		},
	)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	high := findSlot(t, assembly, "high")
	low := findSlot(t, assembly, "low")
	if len(high.Items) != 1 || high.Items[0] != "x" {
		t.Fatalf("high items = %v, want [x]", high.Items)
	}
	if len(low.Items) != 1 || low.Items[0] != "z" {
		t.Fatalf("low items = %v, want [z] after losing x", low.Items)
	}
	if got := countOccupancy(assembly, "x"); got != 1 {
		t.Fatalf("occupancies for x = %d, want 1", got)
	}
	for _, occupancy := range assembly.Occupancies {
		if occupancy.ObjectID == "x" && occupancy.SlotID != "high" {
			t.Fatalf("x reserved by %s, want high priority slot", occupancy.SlotID)
		}
	}
}

func TestPinWinsBeforeSlotPriority(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "high", Priority: 10, Floor: 0, Order: 1})
	configureSlot(t, a, impl.SlotConfig{ID: "low", Priority: 5, Floor: 0, Order: 2})
	if _, err := a.SetPin("low", []string{"x"}); err != nil {
		t.Fatalf("set pin: %v", err)
	}
	assembly, err := a.AssemblePage(
		"r1",
		[]string{"low", "high"},
		map[string]int{"high": 1, "low": 1},
		map[string][]impl.Candidate{
			"high": candidates("x", "y"),
			"low":  candidates("x", "z"),
		},
	)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	low := findSlot(t, assembly, "low")
	high := findSlot(t, assembly, "high")
	if len(low.Items) != 1 || low.Items[0] != "x" {
		t.Fatalf("low items = %v, want pinned x", low.Items)
	}
	if len(high.Items) != 1 || high.Items[0] != "y" {
		t.Fatalf("high items = %v, want y after pin won x", high.Items)
	}
	if got := countOccupancy(assembly, "x"); got != 1 {
		t.Fatalf("occupancies for x = %d, want 1", got)
	}
}

func TestBorrowDirectionRejected(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "high", Priority: 10, Floor: 1, Order: 1})
	configureSlot(t, a, impl.SlotConfig{ID: "low", Priority: 5, Floor: 0, Order: 2})
	if _, err := a.AssemblePage(
		"r1",
		[]string{"high", "low"},
		map[string]int{"high": 2, "low": 10},
		map[string][]impl.Candidate{
			"high": candidates("c1", "c2", "c3", "c4", "c5"),
			"low":  candidates("d1", "d2", "d3", "d4", "d5", "d6", "d7"),
		},
	); err != nil {
		t.Fatalf("assemble: %v", err)
	}

	_, err := a.BorrowFrom("r1", "low", "high", []string{"d1"})
	if !errors.Is(err, impl.ErrBorrowDirection) {
		t.Fatalf("low to high borrow error = %v, want ErrBorrowDirection", err)
	}
}

func TestBorrowReservedObjectRejected(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "high", Priority: 10, Floor: 1, Order: 1})
	configureSlot(t, a, impl.SlotConfig{ID: "low", Priority: 5, Floor: 0, Order: 2})
	assembly, err := a.AssemblePage(
		"r1",
		[]string{"high", "low"},
		map[string]int{"high": 2, "low": 10},
		map[string][]impl.Candidate{
			"high": candidates("c1", "c2", "c3", "c4", "c5"),
			"low":  candidates("d1", "d2", "d3", "d4", "d5", "d6", "d7"),
		},
	)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}

	_, err = a.BorrowFrom("r1", "high", "low", []string{"c1"})
	if !errors.Is(err, impl.ErrObjectClaimed) {
		t.Fatalf("borrow reserved object error = %v, want ErrObjectClaimed", err)
	}
	after, ok := a.Assembly("r1")
	if !ok {
		t.Fatal("assembly missing after rejected borrow")
	}
	high := findSlot(t, after, "high")
	if len(high.Items) != 2 || high.Items[0] != "c1" || high.Items[1] != "c2" {
		t.Fatalf("lending slot items changed after rejected borrow: %v", high.Items)
	}
	if got := len(findSlot(t, after, "low").Items); got != 7 {
		t.Fatalf("borrowing slot items = %d, want unchanged 7", got)
	}
	if len(assembly.Occupancies) != len(after.Occupancies) {
		t.Fatalf("occupancy count changed after rejected borrow: %d then %d", len(assembly.Occupancies), len(after.Occupancies))
	}
}

func TestBorrowQuotaLimitedToThirtyPercent(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "high", Priority: 10, Floor: 1, Order: 1})
	configureSlot(t, a, impl.SlotConfig{ID: "low", Priority: 5, Floor: 0, Order: 2})
	if _, err := a.AssemblePage(
		"r1",
		[]string{"high", "low"},
		map[string]int{"high": 2, "low": 10},
		map[string][]impl.Candidate{
			"high": candidates("c1", "c2", "c3", "c4", "c5", "c6", "c7"),
			"low":  candidates("d1", "d2", "d3", "d4", "d5", "d6", "d7"),
		},
	); err != nil {
		t.Fatalf("assemble: %v", err)
	}

	_, err := a.BorrowFrom("r1", "high", "low", []string{"c3", "c4", "c5", "c6"})
	if !errors.Is(err, impl.ErrBorrowQuota) {
		t.Fatalf("four-item borrow error = %v, want ErrBorrowQuota", err)
	}
	record, err := a.BorrowFrom("r1", "high", "low", []string{"c3", "c4", "c5"})
	if err != nil {
		t.Fatalf("three-item borrow: %v", err)
	}
	if record.Amount != 3 || record.Status != impl.BorrowStatusTransferred {
		t.Fatalf("borrow record = %+v, want transferred 3", record)
	}
	assembly, _ := a.Assembly("r1")
	low := findSlot(t, assembly, "low")
	if len(low.Items) != 10 || low.Borrowed != 3 {
		t.Fatalf("low slot after borrow = %d items, borrowed %d, want 10 and 3", len(low.Items), low.Borrowed)
	}
	if got := countOccupancy(assembly, "c3"); got != 1 {
		t.Fatalf("occupancies for c3 = %d, want 1", got)
	}
}

func TestBorrowTransfersAndKeepsLendingFloor(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "high", Priority: 10, Floor: 1, Order: 1})
	configureSlot(t, a, impl.SlotConfig{ID: "low", Priority: 5, Floor: 0, Order: 2})
	if _, err := a.AssemblePage(
		"r1",
		[]string{"high", "low"},
		map[string]int{"high": 2, "low": 10},
		map[string][]impl.Candidate{
			"high": candidates("c1", "c2", "c3", "c4", "c5"),
			"low":  candidates("d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8"),
		},
	); err != nil {
		t.Fatalf("assemble: %v", err)
	}

	record, err := a.BorrowFrom("r1", "high", "low", []string{"c3", "c4"})
	if err != nil {
		t.Fatalf("borrow: %v", err)
	}
	if record.Amount != 2 || len(record.ObjectIDs) != 2 {
		t.Fatalf("borrow record = %+v, want two objects", record)
	}
	assembly, _ := a.Assembly("r1")
	high := findSlot(t, assembly, "high")
	if len(high.Items) != 2 || high.Items[0] != "c1" || high.Items[1] != "c2" {
		t.Fatalf("lending slot items = %v, want its two reserved items", high.Items)
	}
	low := findSlot(t, assembly, "low")
	if len(low.Items) != 10 || low.Borrowed != 2 {
		t.Fatalf("borrowing slot = %d items, borrowed %d, want 10 and 2", len(low.Items), low.Borrowed)
	}
}

func TestBorrowFloorZeroTreatsAsOne(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "high", Priority: 10, Floor: 0, Order: 1})
	configureSlot(t, a, impl.SlotConfig{ID: "low", Priority: 5, Floor: 0, Order: 2})
	if _, err := a.AssemblePage(
		"r1",
		[]string{"high", "low"},
		map[string]int{"high": 2, "low": 5},
		map[string][]impl.Candidate{
			"high": candidates("c1", "c2", "c3", "c4"),
			"low":  candidates("d1", "d2", "d3"),
		},
	); err != nil {
		t.Fatalf("assemble: %v", err)
	}

	if _, err := a.BorrowFrom("r1", "high", "low", []string{"c3"}); err != nil {
		t.Fatalf("borrow with floor zero: %v", err)
	}
	assembly, _ := a.Assembly("r1")
	high := findSlot(t, assembly, "high")
	if len(high.Items) != 2 {
		t.Fatalf("lending slot items = %d, want its two reserved items", len(high.Items))
	}
	if got := countOccupancy(assembly, "c4"); got != 0 {
		t.Fatalf("c4 occupancy = %d, want still unreserved", got)
	}
	low := findSlot(t, assembly, "low")
	if low.Borrowed != 1 || len(low.Items) != 4 {
		t.Fatalf("low slot = %d items, borrowed %d, want 4 and 1", len(low.Items), low.Borrowed)
	}
}

func TestValidateQuota(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "s1", Priority: 10, Floor: 0, Order: 1})
	if err := a.ValidateQuota("s1", 10, 3); err != nil {
		t.Fatalf("three of ten invalid: %v", err)
	}
	if err := a.ValidateQuota("s1", 10, 4); !errors.Is(err, impl.ErrBorrowQuota) {
		t.Fatalf("four of ten error = %v, want ErrBorrowQuota", err)
	}
	if err := a.ValidateQuota("s1", 3, 1); !errors.Is(err, impl.ErrBorrowQuota) {
		t.Fatalf("one of three error = %v, want ErrBorrowQuota", err)
	}
	if err := a.ValidateQuota("s1", 0, 0); !errors.Is(err, impl.ErrInvalidDemand) {
		t.Fatalf("zero demand error = %v, want ErrInvalidDemand", err)
	}
	if err := a.ValidateQuota("s1", 10, -1); !errors.Is(err, impl.ErrInvalidBorrow) {
		t.Fatalf("negative borrow error = %v, want ErrInvalidBorrow", err)
	}
}

func TestPublishAndDegradeKeepOccupancyList(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "high", Priority: 10, Floor: 1, Order: 1})
	configureSlot(t, a, impl.SlotConfig{ID: "low", Priority: 5, Floor: 0, Order: 2})
	pools := map[string][]impl.Candidate{
		"high": candidates("c1", "c2"),
		"low":  candidates("d1", "d2"),
	}
	demands := map[string]int{"high": 2, "low": 2}

	publishedAssembly, err := a.AssemblePage("r1", []string{"high", "low"}, demands, pools)
	if err != nil {
		t.Fatalf("assemble r1: %v", err)
	}
	published, err := a.Publish("r1")
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if published.Status != impl.AssemblyStatusPublished {
		t.Fatalf("published status = %q, want published", published.Status)
	}
	for _, occupancy := range published.Occupancies {
		if occupancy.State != impl.OccupancyDisplayed {
			t.Fatalf("published occupancy = %+v, want displayed", occupancy)
		}
	}
	if _, err := a.Publish("r1"); !errors.Is(err, impl.ErrAlreadyPublished) {
		t.Fatalf("second publish error = %v, want ErrAlreadyPublished", err)
	}

	degradedAssembly, err := a.AssemblePage("r2", []string{"high", "low"}, demands, map[string][]impl.Candidate{
		"high": candidates("e1", "e2"),
		"low":  candidates("f1", "f2"),
	})
	if err != nil {
		t.Fatalf("assemble r2: %v", err)
	}
	degraded, err := a.Degrade("r2", "low", "stockout")
	if err != nil {
		t.Fatalf("degrade: %v", err)
	}
	if degraded.Status != impl.AssemblyStatusDegraded {
		t.Fatalf("degraded status = %q, want degraded", degraded.Status)
	}
	low := findSlot(t, degraded, "low")
	if low.Status != impl.SlotStatusDegraded || low.DegradeReason != "stockout" {
		t.Fatalf("degraded slot = %+v, want stockout reason", low)
	}
	if len(degraded.Occupancies) != len(degradedAssembly.Occupancies) {
		t.Fatalf("occupancies after degrade = %d, want full %d", len(degraded.Occupancies), len(degradedAssembly.Occupancies))
	}
	if len(publishedAssembly.Occupancies) != 4 {
		t.Fatalf("published occupancies = %d, want 4", len(publishedAssembly.Occupancies))
	}
}

func TestReleaseFreesAllReservations(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "high", Priority: 10, Floor: 0, Order: 1})
	configureSlot(t, a, impl.SlotConfig{ID: "low", Priority: 5, Floor: 0, Order: 2})
	if _, err := a.AssemblePage(
		"r1",
		[]string{"high", "low"},
		map[string]int{"high": 1, "low": 1},
		map[string][]impl.Candidate{
			"high": candidates("c1"),
			"low":  candidates("d1"),
		},
	); err != nil {
		t.Fatalf("assemble: %v", err)
	}
	if err := a.Release("r1"); err != nil {
		t.Fatalf("release: %v", err)
	}
	snapshot, err := a.SnapshotPool("r1")
	if err != nil {
		t.Fatalf("snapshot after release: %v", err)
	}
	if !snapshot.Released {
		t.Fatal("snapshot not marked released")
	}
	if len(snapshot.Occupancies) != 2 {
		t.Fatalf("released occupancies = %d, want 2", len(snapshot.Occupancies))
	}
	for _, occupancy := range snapshot.Occupancies {
		if occupancy.State != impl.OccupancyReleased {
			t.Fatalf("occupancy after release = %+v, want released", occupancy)
		}
	}
}

func TestSnapshotPoolMatchesAssemblyAfterBorrow(t *testing.T) {
	a := newAssembler()
	configureSlot(t, a, impl.SlotConfig{ID: "high", Priority: 10, Floor: 1, Order: 1})
	configureSlot(t, a, impl.SlotConfig{ID: "low", Priority: 5, Floor: 0, Order: 2})
	assembly, err := a.AssemblePage(
		"r1",
		[]string{"high", "low"},
		map[string]int{"high": 2, "low": 10},
		map[string][]impl.Candidate{
			"high": candidates("c1", "c2", "c3", "c4", "c5"),
			"low":  candidates("d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8"),
		},
	)
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	before, err := a.SnapshotPool("r1")
	if err != nil {
		t.Fatalf("snapshot before borrow: %v", err)
	}
	if before.Released || len(before.Occupancies) != len(assembly.Occupancies) {
		t.Fatalf("snapshot before borrow = %+v, want %d reserved occupancies", before, len(assembly.Occupancies))
	}
	if _, err := a.BorrowFrom("r1", "high", "low", []string{"c3", "c4"}); err != nil {
		t.Fatalf("borrow: %v", err)
	}
	after, err := a.SnapshotPool("r1")
	if err != nil {
		t.Fatalf("snapshot after borrow: %v", err)
	}
	if len(after.Occupancies) != len(before.Occupancies)+2 {
		t.Fatalf("snapshot occupancies = %d, want %d", len(after.Occupancies), len(before.Occupancies)+2)
	}
	found := 0
	for _, occupancy := range after.Occupancies {
		if occupancy.ObjectID == "c3" || occupancy.ObjectID == "c4" {
			if occupancy.SlotID != "low" || occupancy.State != impl.OccupancyReserved {
				t.Fatalf("borrowed occupancy = %+v, want reserved in low", occupancy)
			}
			found++
		}
	}
	if found != 2 {
		t.Fatalf("borrowed occupancies found = %d, want 2", found)
	}
}
