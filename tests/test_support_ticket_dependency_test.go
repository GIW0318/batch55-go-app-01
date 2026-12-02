package task

import (
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	impl "gsb/batch55-go-app-support-08"
)

func supportRegister(t *testing.T, s *impl.SupportTicketDependency, ids ...impl.TicketID) {
	t.Helper()
	for _, id := range ids {
		if err := s.RegisterTicket(id); err != nil {
			t.Fatalf("register ticket %q: %v", id, err)
		}
	}
}

func supportEdgeCount(graph map[impl.TicketID][]impl.TicketID) int {
	total := 0
	for _, blockers := range graph {
		total += len(blockers)
	}
	return total
}

func TestRegisterTicketRejectsDuplicate(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "T-1")
	if err := s.RegisterTicket("T-1"); !errors.Is(err, impl.ErrTicketExists) {
		t.Fatalf("duplicate registration error = %v, want ErrTicketExists", err)
	}
}

func TestDeclareCreatesPendingEdge(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "T-1", "T-2")

	dep, err := s.Declare("T-1", "T-2", "waiting for parts")
	if err != nil {
		t.Fatalf("declare dependency: %v", err)
	}
	if dep.BlockedID != "T-1" || dep.BlockerID != "T-2" {
		t.Fatalf("dependency endpoints = %q -> %q, want T-1 -> T-2", dep.BlockedID, dep.BlockerID)
	}
	if dep.State != impl.DependencyPending {
		t.Fatalf("dependency state = %q, want %q", dep.State, impl.DependencyPending)
	}
	graph := s.Graph()
	if got := graph["T-1"]; !reflect.DeepEqual(got, []impl.TicketID{"T-2"}) {
		t.Fatalf("graph[T-1] = %v, want [T-2]", got)
	}
}

func TestDeclareRejectsSelfDependency(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "T-1")

	if _, err := s.Declare("T-1", "T-1", "self"); !errors.Is(err, impl.ErrSelfDependency) {
		t.Fatalf("self dependency error = %v, want ErrSelfDependency", err)
	}
	if got := supportEdgeCount(s.Graph()); got != 0 {
		t.Fatalf("edge count after rejected self dependency = %d, want 0", got)
	}
}

func TestCycleRejectedAndGraphUnchanged(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "T-1", "T-2", "T-3")

	if _, err := s.Declare("T-1", "T-2", "a"); err != nil {
		t.Fatalf("declare T-1 -> T-2: %v", err)
	}
	if _, err := s.Declare("T-2", "T-3", "b"); err != nil {
		t.Fatalf("declare T-2 -> T-3: %v", err)
	}
	before := s.Graph()

	if _, err := s.Declare("T-3", "T-1", "cycle"); !errors.Is(err, impl.ErrCycle) {
		t.Fatalf("cycle declaration error = %v, want ErrCycle", err)
	}
	after := s.Graph()
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("graph changed after rejected cycle: before=%v after=%v", before, after)
	}
	if got := supportEdgeCount(after); got != 2 {
		t.Fatalf("edge count after rejected cycle = %d, want 2", got)
	}
}

func TestDepthLimitRejectsLongChain(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "T-1", "T-2", "T-3", "T-4")
	if err := s.SetLimits(10, 3); err != nil {
		t.Fatalf("set limits: %v", err)
	}
	if _, err := s.Declare("T-1", "T-2", "a"); err != nil {
		t.Fatalf("declare depth 2: %v", err)
	}
	if _, err := s.Declare("T-2", "T-3", "b"); err != nil {
		t.Fatalf("declare depth 3: %v", err)
	}
	if _, err := s.Declare("T-3", "T-4", "c"); !errors.Is(err, impl.ErrDepthExceeded) {
		t.Fatalf("depth overflow error = %v, want ErrDepthExceeded", err)
	}
	if got := supportEdgeCount(s.Graph()); got != 2 {
		t.Fatalf("edge count after rejected depth = %d, want 2", got)
	}
}

func TestEdgeLimitRejectsExtraDependency(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "T-1", "T-2", "T-3", "T-4")
	if err := s.SetLimits(2, 10); err != nil {
		t.Fatalf("set limits: %v", err)
	}
	if _, err := s.Declare("T-1", "T-2", "a"); err != nil {
		t.Fatalf("declare first edge: %v", err)
	}
	if _, err := s.Declare("T-1", "T-3", "b"); err != nil {
		t.Fatalf("declare second edge: %v", err)
	}
	if _, err := s.Declare("T-1", "T-4", "c"); !errors.Is(err, impl.ErrEdgeLimitExceeded) {
		t.Fatalf("edge limit error = %v, want ErrEdgeLimitExceeded", err)
	}
	if got := supportEdgeCount(s.Graph()); got != 2 {
		t.Fatalf("edge count after rejected edge = %d, want 2", got)
	}
}

func TestBlockActivatesDependencyAndLeavesQueue(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "T-1", "T-2")
	at := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	dep, err := s.Declare("T-1", "T-2", "vendor reply")
	if err != nil {
		t.Fatalf("declare dependency: %v", err)
	}
	if err := s.Block("T-1", "awaiting vendor reply", at); err != nil {
		t.Fatalf("block ticket: %v", err)
	}
	if state, err := s.TicketState("T-1"); err != nil || state != impl.TicketBlocked {
		t.Fatalf("blocked ticket state = %q, err=%v, want %q", state, err, impl.TicketBlocked)
	}
	stored, err := s.Dependency(dep.ID)
	if err != nil {
		t.Fatalf("read dependency: %v", err)
	}
	if stored.State != impl.DependencyActive {
		t.Fatalf("dependency state = %q, want %q", stored.State, impl.DependencyActive)
	}
	for _, id := range s.Queue() {
		if id == "T-1" {
			t.Fatalf("blocked ticket T-1 still present in queue")
		}
	}
	pauses := s.PauseRecords("T-1")
	if len(pauses) != 1 || pauses[0].Reason != "awaiting vendor reply" {
		t.Fatalf("pause records = %#v, want one record with the submitted reason", pauses)
	}
}

func TestReleaseWakesOnlyDirectSuccessor(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "A", "B", "C")
	if _, err := s.Declare("A", "B", "a waits b"); err != nil {
		t.Fatalf("declare A -> B: %v", err)
	}
	depBC, err := s.Declare("B", "C", "b waits c")
	if err != nil {
		t.Fatalf("declare B -> C: %v", err)
	}
	if err := s.Block("A", "blocked on B", time.Time{}); err != nil {
		t.Fatalf("block A: %v", err)
	}
	if err := s.Block("B", "blocked on C", time.Time{}); err != nil {
		t.Fatalf("block B: %v", err)
	}

	woken, err := s.Release(depBC.ID, time.Time{})
	if err != nil {
		t.Fatalf("release B -> C: %v", err)
	}
	if !reflect.DeepEqual(woken, []impl.TicketID{"B"}) {
		t.Fatalf("woken tickets = %v, want [B]", woken)
	}
	if state, _ := s.TicketState("B"); state != impl.TicketReady {
		t.Fatalf("direct successor B state = %q, want %q", state, impl.TicketReady)
	}
	if state, _ := s.TicketState("A"); state != impl.TicketBlocked {
		t.Fatalf("transitive successor A state = %q, want %q", state, impl.TicketBlocked)
	}
}

func TestSuccessorWithOtherUpstreamStaysBlocked(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "A", "B", "C")
	depAB, err := s.Declare("A", "B", "a waits b")
	if err != nil {
		t.Fatalf("declare A -> B: %v", err)
	}
	depAC, err := s.Declare("A", "C", "a waits c")
	if err != nil {
		t.Fatalf("declare A -> C: %v", err)
	}
	if err := s.Block("A", "two upstreams", time.Time{}); err != nil {
		t.Fatalf("block A: %v", err)
	}

	woken, err := s.Release(depAB.ID, time.Time{})
	if err != nil {
		t.Fatalf("release A -> B: %v", err)
	}
	if len(woken) != 0 {
		t.Fatalf("woken tickets after first release = %v, want none", woken)
	}
	if state, _ := s.TicketState("A"); state != impl.TicketBlocked {
		t.Fatalf("A state after first release = %q, want %q", state, impl.TicketBlocked)
	}
	if up := s.ActiveUpstreams("A"); !reflect.DeepEqual(up, []impl.TicketID{"C"}) {
		t.Fatalf("active upstreams = %v, want [C]", up)
	}

	woken, err = s.Release(depAC.ID, time.Time{})
	if err != nil {
		t.Fatalf("release A -> C: %v", err)
	}
	if !reflect.DeepEqual(woken, []impl.TicketID{"A"}) {
		t.Fatalf("woken tickets after second release = %v, want [A]", woken)
	}
	if state, _ := s.TicketState("A"); state != impl.TicketReady {
		t.Fatalf("A state after second release = %q, want %q", state, impl.TicketReady)
	}
}

func TestWakeRejectedWhileUpstreamActive(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "A", "B")
	if _, err := s.Declare("A", "B", "a waits b"); err != nil {
		t.Fatalf("declare A -> B: %v", err)
	}
	if err := s.Block("A", "waiting", time.Time{}); err != nil {
		t.Fatalf("block A: %v", err)
	}
	if err := s.Wake("A"); !errors.Is(err, impl.ErrStillBlocked) {
		t.Fatalf("wake while upstream active error = %v, want ErrStillBlocked", err)
	}
	if state, _ := s.TicketState("A"); state != impl.TicketBlocked {
		t.Fatalf("A state after rejected wake = %q, want %q", state, impl.TicketBlocked)
	}
}

func TestCancelUpstreamRequiresIndependentAssessment(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "A", "B")
	if _, err := s.Declare("A", "B", "a waits b"); err != nil {
		t.Fatalf("declare A -> B: %v", err)
	}
	if err := s.Block("A", "waiting", time.Time{}); err != nil {
		t.Fatalf("block A: %v", err)
	}

	woken, err := s.CancelUpstream("B", time.Time{})
	if err != nil {
		t.Fatalf("cancel upstream B: %v", err)
	}
	if !reflect.DeepEqual(woken, []impl.TicketID{"A"}) {
		t.Fatalf("tickets moved to assessment = %v, want [A]", woken)
	}
	if state, _ := s.TicketState("A"); state != impl.TicketReady {
		t.Fatalf("A state after upstream cancel = %q, want %q", state, impl.TicketReady)
	}
	if state, _ := s.TicketState("A"); state == impl.TicketResolved {
		t.Fatalf("A was resolved automatically after upstream cancel")
	}
	if !s.AssessmentRequired("A") {
		t.Fatalf("A must require independent assessment after upstream cancel")
	}

	woken, err = s.CancelUpstream("B", time.Time{})
	if err != nil {
		t.Fatalf("repeat cancel upstream B: %v", err)
	}
	if len(woken) != 0 {
		t.Fatalf("repeat cancel woken tickets = %v, want none", woken)
	}
	if !s.AssessmentRequired("A") {
		t.Fatalf("repeat cancel cleared the independent assessment flag")
	}
}

func TestResolveWakesDirectSuccessors(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "A", "B")
	if _, err := s.Declare("A", "B", "a waits b"); err != nil {
		t.Fatalf("declare A -> B: %v", err)
	}
	if err := s.Block("A", "waiting", time.Time{}); err != nil {
		t.Fatalf("block A: %v", err)
	}

	woken, err := s.Resolve("B", time.Time{})
	if err != nil {
		t.Fatalf("resolve B: %v", err)
	}
	if !reflect.DeepEqual(woken, []impl.TicketID{"A"}) {
		t.Fatalf("woken tickets = %v, want [A]", woken)
	}
	if state, _ := s.TicketState("A"); state != impl.TicketReady {
		t.Fatalf("A state after resolve = %q, want %q", state, impl.TicketReady)
	}
	if s.AssessmentRequired("A") {
		t.Fatalf("resolve must not require independent assessment")
	}
}

func TestReleaseInactiveDependencyRejected(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "A", "B")
	dep, err := s.Declare("A", "B", "a waits b")
	if err != nil {
		t.Fatalf("declare A -> B: %v", err)
	}
	if err := s.Block("A", "waiting", time.Time{}); err != nil {
		t.Fatalf("block A: %v", err)
	}
	if _, err := s.Release(dep.ID, time.Time{}); err != nil {
		t.Fatalf("first release: %v", err)
	}
	if _, err := s.Release(dep.ID, time.Time{}); !errors.Is(err, impl.ErrDependencyNotActive) {
		t.Fatalf("second release error = %v, want ErrDependencyNotActive", err)
	}
}

func TestSnapshotRestorePreservesGraphAndQueue(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "A", "B", "C")
	if _, err := s.Declare("A", "B", "a waits b"); err != nil {
		t.Fatalf("declare A -> B: %v", err)
	}
	if err := s.Block("A", "waiting on B", time.Time{}); err != nil {
		t.Fatalf("block A: %v", err)
	}
	snap := s.Snapshot()

	supportRegister(t, s, "D")
	if _, err := s.Declare("C", "D", "c waits d"); err != nil {
		t.Fatalf("declare C -> D: %v", err)
	}
	if err := s.Restore(snap); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	if got := supportEdgeCount(s.Graph()); got != 1 {
		t.Fatalf("edge count after restore = %d, want 1", got)
	}
	if state, err := s.TicketState("A"); err != nil || state != impl.TicketBlocked {
		t.Fatalf("A state after restore = %q, err=%v, want %q", state, err, impl.TicketBlocked)
	}
	if _, err := s.TicketState("D"); !errors.Is(err, impl.ErrUnknownTicket) {
		t.Fatalf("ticket D after restore error = %v, want ErrUnknownTicket", err)
	}
	if pauses := s.PauseRecords("A"); len(pauses) != 1 {
		t.Fatalf("pause records after restore = %#v, want one", pauses)
	}
}

func TestConcurrentDeclareKeepsSingleEdge(t *testing.T) {
	s := impl.NewSupportTicketDependency()
	supportRegister(t, s, "A", "B")
	const workers = 32
	var success int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			if _, err := s.Declare("A", "B", "same pair"); err == nil {
				atomic.AddInt32(&success, 1)
			}
		}()
	}
	wg.Wait()
	if got := atomic.LoadInt32(&success); got != 1 {
		t.Fatalf("successful declarations = %d, want 1", got)
	}
	if got := supportEdgeCount(s.Graph()); got != 1 {
		t.Fatalf("edge count after concurrent declarations = %d, want 1", got)
	}
}
