package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-org-05"
)

func TestEdgeExemptMiddleChainDownstreamBeforeUpstreamSource(t *testing.T) {
	o := impl.NewOrgUnitGrantRevocation()
	if err := o.AddUnit("u1"); err != nil {
		t.Fatal(err)
	}
	mustGrant := func(id, holder, source string) {
		t.Helper()
		if err := o.Grant(id, "u1", holder, source); err != nil {
			t.Fatalf("Grant(%s): %v", id, err)
		}
	}
	mustGrant("up", "h-up", "")
	mustGrant("ex", "h-ex", "up")
	mustGrant("down", "h-down", "ex")
	mustGrant("deep", "h-deep", "down")
	if err := o.DraftOrder("o", "u1"); err != nil {
		t.Fatal(err)
	}
	if err := o.AddExemption("o", "ex"); err != nil {
		t.Fatal(err)
	}
	if err := o.SubmitOrder("o"); err != nil {
		t.Fatal(err)
	}
	if err := o.ActivateOrder("o"); err != nil {
		t.Fatal(err)
	}
	if state, _ := o.GrantState("ex"); state != impl.GrantExemptPersonal {
		t.Fatalf("ex state=%v", state)
	}
	if scope, _ := o.GrantScope("ex"); scope != impl.ScopePersonal {
		t.Fatalf("ex scope=%v", scope)
	}
	trace, err := o.Propagate("o")
	if err != nil {
		t.Fatal(err)
	}
	pos := map[string]int{}
	for i, id := range trace {
		pos[id] = i
	}
	if pos["deep"] >= pos["down"] || pos["down"] >= pos["up"] {
		t.Fatalf("trace=%v want deep before down before up", trace)
	}
	if state, _ := o.GrantState("up"); state != impl.GrantInvalid {
		t.Fatalf("up=%v", state)
	}
	if state, _ := o.GrantState("down"); state != impl.GrantInvalid {
		t.Fatalf("down=%v", state)
	}
	if state, _ := o.GrantState("deep"); state != impl.GrantInvalid {
		t.Fatalf("deep=%v", state)
	}
	if state, _ := o.GrantState("ex"); state != impl.GrantExemptPersonal {
		t.Fatalf("ex changed=%v", state)
	}
	secondTrace, err := o.Propagate("o")
	if err != nil {
		t.Fatalf("repeat propagation: %v", err)
	}
	if len(secondTrace) != 0 {
		t.Fatalf("repeat trace=%v want empty", secondTrace)
	}
}

func TestEdgeSameHolderDifferentUnitsIndependent(t *testing.T) {
	o := impl.NewOrgUnitGrantRevocation()
	if err := o.AddUnit("u1"); err != nil {
		t.Fatal(err)
	}
	if err := o.AddUnit("u2"); err != nil {
		t.Fatal(err)
	}
	if err := o.Grant("g-u1", "u1", "same-holder", ""); err != nil {
		t.Fatal(err)
	}
	if err := o.Grant("g-u2", "u2", "same-holder", ""); err != nil {
		t.Fatal(err)
	}
	if err := o.DraftOrder("o1", "u1"); err != nil {
		t.Fatal(err)
	}
	if err := o.SubmitOrder("o1"); err != nil {
		t.Fatal(err)
	}
	if err := o.ActivateOrder("o1"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Propagate("o1"); err != nil {
		t.Fatal(err)
	}
	if allowed, err := o.CheckAccess("same-holder", "u1"); err != nil || allowed {
		t.Fatalf("u1 access=%v err=%v", allowed, err)
	}
	if allowed, err := o.CheckAccess("same-holder", "u2"); err != nil || !allowed {
		t.Fatalf("u2 access=%v err=%v", allowed, err)
	}
	if state, _ := o.GrantState("g-u2"); state != impl.GrantValid {
		t.Fatalf("other unit grant state=%v", state)
	}
}

func TestEdgeConcurrentBindingActivationSnapshot(t *testing.T) {
	for round := 0; round < 20; round++ {
		o := impl.NewOrgUnitGrantRevocation()
		if err := o.AddUnit("u1"); err != nil {
			t.Fatal(err)
		}
		if err := o.DraftOrder("o", "u1"); err != nil {
			t.Fatal(err)
		}
		if err := o.SubmitOrder("o"); err != nil {
			t.Fatal(err)
		}

		const n = 64
		var wg sync.WaitGroup
		var accepted, rejected int64
		var mu sync.Mutex
		acceptedIDs := make(map[string]bool)
		start := make(chan struct{})
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("g-%02d-%d", round, i)
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				<-start
				err := o.Grant(id, "u1", "h", "")
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					accepted++
					acceptedIDs[id] = true
				} else {
					rejected++
				}
			}(id)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_ = o.ActivateOrder("o")
		}()
		close(start)
		wg.Wait()

		if accepted+rejected != n {
			t.Fatalf("counts accepted=%d rejected=%d", accepted, rejected)
		}
		if _, err := o.Propagate("o"); err != nil {
			t.Fatal(err)
		}
		for id := range acceptedIDs {
			state, err := o.GrantState(id)
			if err != nil {
				t.Fatal(err)
			}
			if state != impl.GrantInvalid {
				t.Fatalf("accepted concurrent grant %s state=%v want invalid", id, state)
			}
		}
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("g-%02d-%d", round, i)
			if !acceptedIDs[id] {
				if state, err := o.GrantState(id); !errors.Is(err, impl.ErrGrantNotFound) {
					t.Fatalf("rejected grant %s state=%v err=%v", id, state, err)
				}
			}
		}
		if allowed, _ := o.CheckAccess("h", "u1"); allowed {
			t.Fatal("access allowed after concurrent revocation")
		}
	}
}

func TestEdgeCrossUnitReferenceIsRecordedButExcludedFromPropagation(t *testing.T) {
	o := impl.NewOrgUnitGrantRevocation()
	if err := o.AddUnit("u1"); err != nil {
		t.Fatal(err)
	}
	if err := o.AddUnit("u2"); err != nil {
		t.Fatal(err)
	}
	if err := o.Grant("src-u2", "u2", "h2", ""); err != nil {
		t.Fatal(err)
	}
	if err := o.Grant("derived-u1-from-u2", "u1", "h1", "src-u2"); err != nil {
		t.Fatalf("cross-unit reference should be recorded: %v", err)
	}
	if err := o.Grant("src-u1", "u1", "hs", ""); err != nil {
		t.Fatal(err)
	}
	if err := o.Grant("child-u1", "u1", "hc", "src-u1"); err != nil {
		t.Fatal(err)
	}
	if err := o.Grant("derived-u2-from-u1", "u2", "h3", "src-u1"); err != nil {
		t.Fatal(err)
	}
	if err := o.DraftOrder("o-u1", "u1"); err != nil {
		t.Fatal(err)
	}
	if err := o.SubmitOrder("o-u1"); err != nil {
		t.Fatal(err)
	}
	if err := o.ActivateOrder("o-u1"); err != nil {
		t.Fatal(err)
	}
	trace, err := o.Propagate("o-u1")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range trace {
		if id == "src-u2" || id == "derived-u2-from-u1" {
			t.Fatalf("cross-unit grant %s entered u1 trace %v", id, trace)
		}
	}
	for _, id := range []string{"derived-u1-from-u2", "child-u1", "src-u1"} {
		if state, err := o.GrantState(id); err != nil || state != impl.GrantInvalid {
			t.Fatalf("u1 grant %s state=%v err=%v want invalid", id, state, err)
		}
	}
	for id, holder := range map[string]string{
		"src-u2":             "h2",
		"derived-u2-from-u1": "h3",
	} {
		if state, err := o.GrantState(id); err != nil || state != impl.GrantValid {
			t.Fatalf("other-unit grant %s state=%v err=%v want valid", id, state, err)
		}
		if allowed, err := o.CheckAccess(holder, "u2"); err != nil || !allowed {
			t.Fatalf("u2 access holder=%s allowed=%v err=%v", holder, allowed, err)
		}
	}
}

func TestEdgeRegrantRequiresInvalidAndNewID(t *testing.T) {
	o := impl.NewOrgUnitGrantRevocation()
	if err := o.AddUnit("u1"); err != nil {
		t.Fatal(err)
	}
	if err := o.Grant("old", "u1", "h", ""); err != nil {
		t.Fatal(err)
	}
	if err := o.Regrant("old", "new"); !errors.Is(err, impl.ErrGrantState) {
		t.Fatalf("regrant valid error=%v want ErrGrantState", err)
	}
	if err := o.DraftOrder("o", "u1"); err != nil {
		t.Fatal(err)
	}
	if err := o.SubmitOrder("o"); err != nil {
		t.Fatal(err)
	}
	if err := o.ActivateOrder("o"); err != nil {
		t.Fatal(err)
	}
	if err := o.Regrant("old", "new"); !errors.Is(err, impl.ErrGrantState) {
		t.Fatalf("regrant propagating error=%v want ErrGrantState", err)
	}
	if _, err := o.Propagate("o"); err != nil {
		t.Fatal(err)
	}
	if err := o.Regrant("old", "old"); !errors.Is(err, impl.ErrGrantExists) {
		t.Fatalf("reuse old id error=%v want ErrGrantExists", err)
	}
	if err := o.Regrant("old", "new"); err != nil {
		t.Fatalf("new regrant: %v", err)
	}
	if state, _ := o.GrantState("old"); state != impl.GrantInvalid {
		t.Fatalf("old state=%v", state)
	}
	if state, _ := o.GrantState("new"); state != impl.GrantValid {
		t.Fatalf("new state=%v", state)
	}
	if scope, _ := o.GrantScope("new"); scope != impl.ScopeUnit {
		t.Fatalf("new scope=%v", scope)
	}
	if allowed, _ := o.CheckAccess("h", "u1"); !allowed {
		t.Fatal("new grant does not restore unit access")
	}
}
