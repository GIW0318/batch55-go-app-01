package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-content-02"
)

func hasStrings(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[string]int{}
	for _, s := range got {
		seen[s]++
	}
	for _, s := range want {
		if seen[s] == 0 {
			return false
		}
		seen[s]--
	}
	return true
}

func TestCreateUnitStartsDraft(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	if err := c.CreateUnit("child"); err != nil {
		t.Fatalf("CreateUnit returned error: %v", err)
	}
	if err := c.CreateUnit("parent"); err != nil {
		t.Fatalf("CreateUnit second unit returned error: %v", err)
	}
	status, err := c.UnitStatus("child")
	if err != nil {
		t.Fatalf("UnitStatus returned error: %v", err)
	}
	if status != impl.UnitDraft {
		t.Fatalf("new unit status = %q, want %q", status, impl.UnitDraft)
	}
	if c.OnlineVersion() != 0 {
		t.Fatalf("initial online version = %d, want 0", c.OnlineVersion())
	}
}

func TestDeclareDependencyValidatesUnitsAndCycles(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	for _, id := range []string{"a", "b"} {
		if err := c.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if err := c.DeclareDependency("a", "missing"); !errors.Is(err, impl.ErrUnitNotFound) {
		t.Fatalf("dependency on missing unit error = %v, want ErrUnitNotFound", err)
	}
	if err := c.DeclareDependency("a", "b"); err != nil {
		t.Fatalf("DeclareDependency(a,b) returned error: %v", err)
	}
	if err := c.DeclareDependency("b", "a"); !errors.Is(err, impl.ErrDependencyCycle) {
		t.Fatalf("dependency cycle error = %v, want ErrDependencyCycle", err)
	}
}

func TestSelectUnitsCreatesBatch(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	for _, id := range []string{"parent", "child"} {
		if err := c.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if err := c.DeclareDependency("child", "parent"); err != nil {
		t.Fatalf("DeclareDependency returned error: %v", err)
	}
	batch, err := c.SelectUnits("batch-1", []string{"child", "parent"})
	if err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	if batch.Status != impl.BatchDraft || len(batch.Units) != 2 {
		t.Fatalf("batch = %+v, want draft with 2 units", batch)
	}
}

func TestValidateReportsDirectMissing(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	for _, id := range []string{"parent", "child"} {
		if err := c.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if err := c.DeclareDependency("child", "parent"); err != nil {
		t.Fatalf("DeclareDependency returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"child"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	result, err := c.Validate("batch-1")
	if err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if result.OK {
		t.Fatalf("Validate reported OK with a missing parent")
	}
	if !hasStrings(result.DirectMissing, "parent") {
		t.Fatalf("direct missing = %v, want [parent]", result.DirectMissing)
	}
	if len(result.TransitiveMissing) != 0 {
		t.Fatalf("transitive missing = %v, want none", result.TransitiveMissing)
	}
}

func TestValidateReportsTransitiveMissing(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	for _, id := range []string{"grand", "parent", "child"} {
		if err := c.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if err := c.DeclareDependency("parent", "grand"); err != nil {
		t.Fatalf("DeclareDependency(parent,grand) returned error: %v", err)
	}
	if err := c.DeclareDependency("child", "parent"); err != nil {
		t.Fatalf("DeclareDependency(child,parent) returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"child"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	result, err := c.Validate("batch-1")
	if err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if result.OK {
		t.Fatalf("Validate reported OK with missing ancestors")
	}
	if !hasStrings(result.DirectMissing, "parent") {
		t.Fatalf("direct missing = %v, want [parent]", result.DirectMissing)
	}
	if !hasStrings(result.TransitiveMissing, "grand") {
		t.Fatalf("transitive missing = %v, want [grand]", result.TransitiveMissing)
	}
}

func TestConfirmExplicitSetRejectsMissingDependency(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	for _, id := range []string{"parent", "child"} {
		if err := c.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if err := c.DeclareDependency("child", "parent"); err != nil {
		t.Fatalf("DeclareDependency returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"child"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	if _, err := c.Validate("batch-1"); err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if _, err := c.Confirm("batch-1", impl.ModeExplicitSet); !errors.Is(err, impl.ErrMissingDependencies) {
		t.Fatalf("explicit confirm error = %v, want ErrMissingDependencies", err)
	}
}

func TestConfirmAutoCompleteReturnsClosure(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	for _, id := range []string{"parent", "child"} {
		if err := c.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if err := c.DeclareDependency("child", "parent"); err != nil {
		t.Fatalf("DeclareDependency returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"child"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	if _, err := c.Validate("batch-1"); err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	result, err := c.Confirm("batch-1", impl.ModeAutoComplete)
	if err != nil {
		t.Fatalf("auto confirm returned error: %v", err)
	}
	if !hasStrings(result.FinalSet, "child", "parent") {
		t.Fatalf("final set = %v, want child and parent", result.FinalSet)
	}
	if result.Status != impl.BatchConfirmed {
		t.Fatalf("confirm status = %q, want %q", result.Status, impl.BatchConfirmed)
	}
}

func TestConfirmModeConflictRejected(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	if err := c.CreateUnit("child"); err != nil {
		t.Fatalf("CreateUnit returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"child"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	if _, err := c.Validate("batch-1"); err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if _, err := c.Confirm("batch-1", impl.ModeAutoComplete); err != nil {
		t.Fatalf("first Confirm returned error: %v", err)
	}
	if _, err := c.Confirm("batch-1", impl.ModeExplicitSet); !errors.Is(err, impl.ErrModeConflict) {
		t.Fatalf("second Confirm with other mode error = %v, want ErrModeConflict", err)
	}
}

func TestApplyPublishesAndBumpsVersion(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	for _, id := range []string{"parent", "child"} {
		if err := c.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if err := c.DeclareDependency("child", "parent"); err != nil {
		t.Fatalf("DeclareDependency returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"child"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	if _, err := c.Validate("batch-1"); err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if _, err := c.Confirm("batch-1", impl.ModeAutoComplete); err != nil {
		t.Fatalf("Confirm returned error: %v", err)
	}
	result, err := c.Apply("batch-1")
	if err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	if !hasStrings(result.PublishedUnits, "child", "parent") {
		t.Fatalf("published units = %v, want child and parent", result.PublishedUnits)
	}
	if result.Version != 1 || c.OnlineVersion() != 1 {
		t.Fatalf("version after apply = %d / %d, want 1", result.Version, c.OnlineVersion())
	}
	for _, id := range []string{"child", "parent"} {
		status, err := c.UnitStatus(id)
		if err != nil {
			t.Fatalf("UnitStatus(%q) returned error: %v", id, err)
		}
		if status != impl.UnitPublished {
			t.Fatalf("unit %q status = %q, want %q", id, status, impl.UnitPublished)
		}
	}
	batchStatus, err := c.BatchStatus("batch-1")
	if err != nil {
		t.Fatalf("BatchStatus returned error: %v", err)
	}
	if batchStatus != impl.BatchApplied {
		t.Fatalf("batch status = %q, want %q", batchStatus, impl.BatchApplied)
	}
}

func TestApplyTwiceIsIdempotent(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	if err := c.CreateUnit("only"); err != nil {
		t.Fatalf("CreateUnit returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"only"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	if _, err := c.Validate("batch-1"); err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if _, err := c.Confirm("batch-1", impl.ModeAutoComplete); err != nil {
		t.Fatalf("Confirm returned error: %v", err)
	}
	first, err := c.Apply("batch-1")
	if err != nil {
		t.Fatalf("first Apply returned error: %v", err)
	}
	second, err := c.Apply("batch-1")
	if err != nil {
		t.Fatalf("second Apply returned error: %v", err)
	}
	if first.Version != 1 || second.Version != 1 {
		t.Fatalf("apply versions = %d and %d, want 1 and 1", first.Version, second.Version)
	}
	if !hasStrings(second.PublishedUnits, first.PublishedUnits...) {
		t.Fatalf("second apply units = %v, want %v", second.PublishedUnits, first.PublishedUnits)
	}
	if c.OnlineVersion() != 1 {
		t.Fatalf("online version after repeated apply = %d, want 1", c.OnlineVersion())
	}
}

func TestConcurrentApplyBumpsVersionOnce(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	if err := c.CreateUnit("only"); err != nil {
		t.Fatalf("CreateUnit returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"only"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	if _, err := c.Validate("batch-1"); err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if _, err := c.Confirm("batch-1", impl.ModeAutoComplete); err != nil {
		t.Fatalf("Confirm returned error: %v", err)
	}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			defer wg.Done()
			_, errs[i] = c.Apply("batch-1")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent Apply[%d] returned error: %v", i, err)
		}
	}
	if c.OnlineVersion() != 1 {
		t.Fatalf("online version after concurrent apply = %d, want 1", c.OnlineVersion())
	}
}

func TestUnselectedUnitsRemainDraftWithEdges(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	for _, id := range []string{"u1", "u2", "u3", "u4"} {
		if err := c.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if err := c.DeclareDependency("u2", "u1"); err != nil {
		t.Fatalf("DeclareDependency(u2,u1) returned error: %v", err)
	}
	if err := c.DeclareDependency("u3", "u4"); err != nil {
		t.Fatalf("DeclareDependency(u3,u4) returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"u2"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	if _, err := c.Validate("batch-1"); err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if _, err := c.Confirm("batch-1", impl.ModeAutoComplete); err != nil {
		t.Fatalf("Confirm returned error: %v", err)
	}
	if _, err := c.Apply("batch-1"); err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	for _, id := range []string{"u3", "u4"} {
		status, err := c.UnitStatus(id)
		if err != nil {
			t.Fatalf("UnitStatus(%q) returned error: %v", id, err)
		}
		if status != impl.UnitDraft {
			t.Fatalf("unselected unit %q status = %q, want %q", id, status, impl.UnitDraft)
		}
	}
	if _, err := c.SelectUnits("batch-2", []string{"u3"}); err != nil {
		t.Fatalf("SelectUnits(batch-2) returned error: %v", err)
	}
	validation, err := c.Validate("batch-2")
	if err != nil {
		t.Fatalf("Validate(batch-2) returned error: %v", err)
	}
	if !hasStrings(validation.DirectMissing, "u4") {
		t.Fatalf("preserved dependency missing = %v, want [u4]", validation.DirectMissing)
	}
}

func TestPublishedUnitAndBatchLimitRejected(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	for _, id := range []string{"parent", "child"} {
		if err := c.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if err := c.DeclareDependency("child", "parent"); err != nil {
		t.Fatalf("DeclareDependency returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"parent", "child"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	if _, err := c.Validate("batch-1"); err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if _, err := c.Confirm("batch-1", impl.ModeExplicitSet); err != nil {
		t.Fatalf("Confirm returned error: %v", err)
	}
	if _, err := c.Apply("batch-1"); err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-2", []string{"parent"}); !errors.Is(err, impl.ErrUnitPublished) {
		t.Fatalf("select published unit error = %v, want ErrUnitPublished", err)
	}

	limited := impl.NewContentChangeUnitClosure(2)
	for _, id := range []string{"a", "b", "c"} {
		if err := limited.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if _, err := limited.SelectUnits("batch-3", []string{"a", "b", "c"}); !errors.Is(err, impl.ErrBatchUnitLimit) {
		t.Fatalf("batch limit error = %v, want ErrBatchUnitLimit", err)
	}
}

func TestValidateAllSelectedHasNoGaps(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	for _, id := range []string{"parent", "child"} {
		if err := c.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if err := c.DeclareDependency("child", "parent"); err != nil {
		t.Fatalf("DeclareDependency returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"parent", "child"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	result, err := c.Validate("batch-1")
	if err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if !result.OK {
		t.Fatalf("Validate = %+v, want OK with all dependencies selected", result)
	}
	if len(result.DirectMissing) != 0 || len(result.TransitiveMissing) != 0 {
		t.Fatalf("missing lists = %v / %v, want empty", result.DirectMissing, result.TransitiveMissing)
	}
	if !hasStrings(result.FinalSet, "parent", "child") {
		t.Fatalf("final set = %v, want parent and child", result.FinalSet)
	}
}

func TestSnapshotRestoreKeepsPublishedState(t *testing.T) {
	c := impl.NewContentChangeUnitClosure(200)
	for _, id := range []string{"parent", "child"} {
		if err := c.CreateUnit(id); err != nil {
			t.Fatalf("CreateUnit(%q) returned error: %v", id, err)
		}
	}
	if err := c.DeclareDependency("child", "parent"); err != nil {
		t.Fatalf("DeclareDependency returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-1", []string{"child"}); err != nil {
		t.Fatalf("SelectUnits returned error: %v", err)
	}
	if _, err := c.Validate("batch-1"); err != nil {
		t.Fatalf("Validate returned error: %v", err)
	}
	if _, err := c.Confirm("batch-1", impl.ModeAutoComplete); err != nil {
		t.Fatalf("Confirm returned error: %v", err)
	}
	if _, err := c.Apply("batch-1"); err != nil {
		t.Fatalf("Apply returned error: %v", err)
	}
	snapshot, err := c.ExportSnapshot()
	if err != nil {
		t.Fatalf("ExportSnapshot returned error: %v", err)
	}
	if err := c.CreateUnit("extra"); err != nil {
		t.Fatalf("CreateUnit(extra) returned error: %v", err)
	}
	if _, err := c.SelectUnits("batch-9", []string{"extra"}); err != nil {
		t.Fatalf("SelectUnits(batch-9) returned error: %v", err)
	}
	if err := c.RestoreSnapshot(snapshot); err != nil {
		t.Fatalf("RestoreSnapshot returned error: %v", err)
	}
	if _, err := c.UnitStatus("extra"); !errors.Is(err, impl.ErrUnitNotFound) {
		t.Fatalf("UnitStatus(extra) after restore error = %v, want ErrUnitNotFound", err)
	}
	if c.OnlineVersion() != 1 {
		t.Fatalf("online version after restore = %d, want 1", c.OnlineVersion())
	}
	status, err := c.UnitStatus("parent")
	if err != nil {
		t.Fatalf("UnitStatus(parent) returned error: %v", err)
	}
	if status != impl.UnitPublished {
		t.Fatalf("parent status after restore = %q, want %q", status, impl.UnitPublished)
	}
}
