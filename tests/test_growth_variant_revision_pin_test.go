package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-growth-08"
)

var growthBase = time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)

func newGrowth(t *testing.T) *impl.GrowthVariantRevisionPin {
	t.Helper()
	return impl.NewGrowthVariantRevisionPin(impl.RevisionConfig{MaxRevisions: 5})
}

func mustExperiment(t *testing.T, g *impl.GrowthVariantRevisionPin, experimentID string, variants ...string) impl.Experiment {
	t.Helper()
	experiment, err := g.CreateExperiment(experimentID, "conversion", variants)
	if err != nil {
		t.Fatalf("CreateExperiment(%q) error: %v", experimentID, err)
	}
	return experiment
}

func variantSpec(name string, weight float64) impl.VariantSpec {
	return impl.VariantSpec{Name: name, Params: map[string]float64{"weight": weight}}
}

func baseProposal() impl.RevisionProposal {
	return impl.RevisionProposal{
		BaseRevision:  0,
		PrimaryMetric: "conversion",
		Variants:      []impl.VariantSpec{variantSpec("control", 0.5), variantSpec("treatment", 0.5)},
		VariantCount:  2,
	}
}

func mustPropose(t *testing.T, g *impl.GrowthVariantRevisionPin, experimentID string, proposal impl.RevisionProposal) impl.VariantRevision {
	t.Helper()
	revision, err := g.ProposeRevision(experimentID, proposal)
	if err != nil {
		t.Fatalf("ProposeRevision(%q) error: %v", experimentID, err)
	}
	return revision
}

func mustAccept(t *testing.T, g *impl.GrowthVariantRevisionPin, experimentID string, revision int) impl.VariantRevision {
	t.Helper()
	accepted, err := g.AcceptRevision(experimentID, revision)
	if err != nil {
		t.Fatalf("AcceptRevision(%q, %d) error: %v", experimentID, revision, err)
	}
	return accepted
}

func mustAssign(t *testing.T, g *impl.GrowthVariantRevisionPin, experimentID, userID string) impl.Assignment {
	t.Helper()
	assignment, err := g.AssignUser(experimentID, userID)
	if err != nil {
		t.Fatalf("AssignUser(%q, %q) error: %v", experimentID, userID, err)
	}
	return assignment
}

func TestCreateExperimentValidatesBaseline(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	experiment := mustExperiment(t, g, "exp-1", "control", "treatment")
	if experiment.State != impl.ExperimentStateRunning {
		t.Fatalf("experiment state = %q, want %q", experiment.State, impl.ExperimentStateRunning)
	}
	if experiment.VariantCount != 2 || experiment.LatestRevision != 0 {
		t.Fatalf("experiment variants/latest = %d/%d, want 2/0", experiment.VariantCount, experiment.LatestRevision)
	}
	if _, err := g.CreateExperiment("exp-1", "conversion", []string{"control", "treatment"}); !errors.Is(err, impl.ErrExperimentExists) {
		t.Fatalf("duplicate CreateExperiment error = %v, want %v", err, impl.ErrExperimentExists)
	}
	if _, err := g.CreateExperiment("exp-2", "", []string{"control", "treatment"}); !errors.Is(err, impl.ErrInvalidPrimaryMetric) {
		t.Fatalf("CreateExperiment without metric error = %v, want %v", err, impl.ErrInvalidPrimaryMetric)
	}
	if _, err := g.CreateExperiment("exp-2", "conversion", []string{"control"}); !errors.Is(err, impl.ErrInvalidVariantSpec) {
		t.Fatalf("CreateExperiment with one variant error = %v, want %v", err, impl.ErrInvalidVariantSpec)
	}
	if _, err := g.CreateExperiment("exp-2", "conversion", []string{"control", "control"}); !errors.Is(err, impl.ErrDuplicateVariant) {
		t.Fatalf("CreateExperiment with duplicate variants error = %v, want %v", err, impl.ErrDuplicateVariant)
	}
}

func TestProposeRevisionStartsDraft(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	revision := mustPropose(t, g, "exp-1", baseProposal())
	if revision.Revision != 1 || revision.Status != impl.RevisionStatusDraft {
		t.Fatalf("proposed revision = %+v, want revision 1 draft", revision)
	}
	if revision.VariantCount != 2 || revision.PrimaryMetric != "conversion" {
		t.Fatalf("proposed revision structural fields = count=%d metric=%q", revision.VariantCount, revision.PrimaryMetric)
	}
	if !revision.ProposedAt.Equal(growthBase) {
		t.Fatalf("proposed at = %v, want %v", revision.ProposedAt, growthBase)
	}
	snapshot, _ := g.SnapshotRevisions("exp-1")
	if snapshot.Experiment.LatestRevision != 0 {
		t.Fatalf("draft revision became latest before acceptance: %d", snapshot.Experiment.LatestRevision)
	}
	if len(g.Revisions("exp-1")) != 1 {
		t.Fatalf("revision count = %d, want 1", len(g.Revisions("exp-1")))
	}
}

func TestAcceptRevisionMakesItLatest(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	mustPropose(t, g, "exp-1", baseProposal())
	accepted := mustAccept(t, g, "exp-1", 1)
	if accepted.Status != impl.RevisionStatusAccepted {
		t.Fatalf("accepted revision status = %q, want %q", accepted.Status, impl.RevisionStatusAccepted)
	}
	if !accepted.AcceptedAt.Equal(growthBase) {
		t.Fatalf("accepted at = %v, want %v", accepted.AcceptedAt, growthBase)
	}
	snapshot, err := g.SnapshotRevisions("exp-1")
	if err != nil {
		t.Fatalf("SnapshotRevisions error: %v", err)
	}
	if snapshot.Experiment.LatestRevision != 1 {
		t.Fatalf("latest revision = %d, want 1", snapshot.Experiment.LatestRevision)
	}
}

func TestProposedVariantCountChangeRejected(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	mustPropose(t, g, "exp-1", baseProposal())
	mustAccept(t, g, "exp-1", 1)
	proposal := baseProposal()
	proposal.BaseRevision = 1
	proposal.VariantCount = 3
	if _, err := g.ProposeRevision("exp-1", proposal); !errors.Is(err, impl.ErrVariantCountChanged) {
		t.Fatalf("variant count change error = %v, want %v", err, impl.ErrVariantCountChanged)
	}
	if got := len(g.Revisions("exp-1")); got != 1 {
		t.Fatalf("revision count after rejected proposal = %d, want 1", got)
	}
}

func TestPrimaryMetricChangeRejected(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	proposal := baseProposal()
	proposal.PrimaryMetric = "revenue"
	if _, err := g.ProposeRevision("exp-1", proposal); !errors.Is(err, impl.ErrPrimaryMetricLocked) {
		t.Fatalf("primary metric change error = %v, want %v", err, impl.ErrPrimaryMetricLocked)
	}
	if got := len(g.Revisions("exp-1")); got != 0 {
		t.Fatalf("revision count after rejected metric change = %d, want 0", got)
	}
}

func TestVariantRemovalRejectedButAdditionAllowed(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	mustPropose(t, g, "exp-1", baseProposal())
	mustAccept(t, g, "exp-1", 1)

	remove := impl.RevisionProposal{
		BaseRevision:  1,
		PrimaryMetric: "conversion",
		Variants:      []impl.VariantSpec{variantSpec("control", 0.5), variantSpec("new", 0.5)},
		VariantCount:  2,
	}
	if _, err := g.ProposeRevision("exp-1", remove); !errors.Is(err, impl.ErrVariantRemoved) {
		t.Fatalf("variant removal error = %v, want %v", err, impl.ErrVariantRemoved)
	}

	add := impl.RevisionProposal{
		BaseRevision:  1,
		PrimaryMetric: "conversion",
		Variants: []impl.VariantSpec{
			variantSpec("control", 0.4),
			variantSpec("treatment", 0.4),
			variantSpec("geo", 0.2),
		},
		VariantCount: 3,
	}
	added := mustPropose(t, g, "exp-1", add)
	if added.VariantCount != 3 || len(added.Variants) != 3 {
		t.Fatalf("added variant revision = %+v, want 3 variants", added)
	}
	mustAccept(t, g, "exp-1", 2)
	snapshot, _ := g.SnapshotRevisions("exp-1")
	if snapshot.Experiment.VariantCount != 3 {
		t.Fatalf("experiment variant count after addition = %d, want 3", snapshot.Experiment.VariantCount)
	}
}

func TestNewUsersUseLatestAcceptedRevision(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	mustPropose(t, g, "exp-1", baseProposal())
	mustAccept(t, g, "exp-1", 1)
	first := mustAssign(t, g, "exp-1", "user-1")
	if first.Revision != 1 || !first.Pinned {
		t.Fatalf("first assignment = %+v, want pinned revision 1", first)
	}
	if first.Variant != "control" && first.Variant != "treatment" {
		t.Fatalf("first assignment variant = %q, want a baseline variant", first.Variant)
	}

	second := baseProposal()
	second.BaseRevision = 1
	second.Variants = []impl.VariantSpec{variantSpec("control", 0.7), variantSpec("treatment", 0.3)}
	mustPropose(t, g, "exp-1", second)
	mustAccept(t, g, "exp-1", 2)
	later := mustAssign(t, g, "exp-1", "user-2")
	if later.Revision != 2 || !later.Pinned {
		t.Fatalf("later assignment = %+v, want pinned revision 2", later)
	}
}

func TestRevisionLimitEnforced(t *testing.T) {
	g := impl.NewGrowthVariantRevisionPin(impl.RevisionConfig{MaxRevisions: 3})
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	mustPropose(t, g, "exp-1", baseProposal())
	mustAccept(t, g, "exp-1", 1)

	second := baseProposal()
	second.BaseRevision = 1
	mustPropose(t, g, "exp-1", second)
	if _, err := g.RejectRevision("exp-1", 2, "metric guard"); err != nil {
		t.Fatalf("RejectRevision error: %v", err)
	}

	third := baseProposal()
	third.BaseRevision = 1
	mustPropose(t, g, "exp-1", third)

	fourth := baseProposal()
	fourth.BaseRevision = 1
	if _, err := g.ProposeRevision("exp-1", fourth); !errors.Is(err, impl.ErrRevisionLimit) {
		t.Fatalf("fourth revision error = %v, want %v", err, impl.ErrRevisionLimit)
	}
	if got := len(g.Revisions("exp-1")); got != 3 {
		t.Fatalf("revision count = %d, want 3", got)
	}
}

func TestRejectedRevisionCannotBeAccepted(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	mustPropose(t, g, "exp-1", baseProposal())
	rejected, err := g.RejectRevision("exp-1", 1, "structure changed")
	if err != nil {
		t.Fatalf("RejectRevision error: %v", err)
	}
	if rejected.Status != impl.RevisionStatusRejected || rejected.RejectReason != "structure changed" {
		t.Fatalf("rejected revision = %+v, want rejected with reason", rejected)
	}
	if _, err := g.AcceptRevision("exp-1", 1); !errors.Is(err, impl.ErrRevisionState) {
		t.Fatalf("AcceptRevision on rejected revision error = %v, want %v", err, impl.ErrRevisionState)
	}
	if _, err := g.AssignUser("exp-1", "user-1"); !errors.Is(err, impl.ErrNoAcceptedRevision) {
		t.Fatalf("AssignUser without accepted revision error = %v, want %v", err, impl.ErrNoAcceptedRevision)
	}
}

func TestRetireRevisionBlockedWhilePinned(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	mustPropose(t, g, "exp-1", baseProposal())
	mustAccept(t, g, "exp-1", 1)
	mustAssign(t, g, "exp-1", "user-1")
	second := baseProposal()
	second.BaseRevision = 1
	mustPropose(t, g, "exp-1", second)
	mustAccept(t, g, "exp-1", 2)

	if _, err := g.RetireRevision("exp-1", 1); !errors.Is(err, impl.ErrRevisionPinned) {
		t.Fatalf("RetireRevision with pinned user error = %v, want %v", err, impl.ErrRevisionPinned)
	}
	revision, ok := g.Revision("exp-1", 1)
	if !ok || revision.Status != impl.RevisionStatusAccepted {
		t.Fatalf("revision 1 after blocked retirement = %+v ok=%v, want accepted", revision, ok)
	}
	if got := g.PinCount("exp-1", 1); got != 1 {
		t.Fatalf("pin count of revision 1 = %d, want 1", got)
	}
}

func TestRetireRevisionAfterPinsReleased(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	mustPropose(t, g, "exp-1", baseProposal())
	mustAccept(t, g, "exp-1", 1)
	mustAssign(t, g, "exp-1", "user-1")
	second := baseProposal()
	second.BaseRevision = 1
	mustPropose(t, g, "exp-1", second)
	mustAccept(t, g, "exp-1", 2)

	release, err := g.ReleasePin("exp-1", "user-1")
	if err != nil {
		t.Fatalf("ReleasePin error: %v", err)
	}
	if release.Revision != 1 || !release.ReleasedAt.Equal(growthBase) {
		t.Fatalf("pin release = %+v, want revision 1 released at base", release)
	}
	if got := g.PinCount("exp-1", 1); got != 0 {
		t.Fatalf("pin count after release = %d, want 0", got)
	}
	rev, err := g.RetireRevision("exp-1", 1)
	if err != nil {
		t.Fatalf("RetireRevision error: %v", err)
	}
	if rev.Status != impl.RevisionStatusRetired {
		t.Fatalf("retired revision status = %q, want %q", rev.Status, impl.RevisionStatusRetired)
	}
	latest, ok := g.Revision("exp-1", 2)
	if !ok || latest.Status != impl.RevisionStatusAccepted {
		t.Fatalf("latest revision after retirement = %+v ok=%v, want accepted", latest, ok)
	}
}

func TestRetireLatestRevisionRejected(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	mustPropose(t, g, "exp-1", baseProposal())
	mustAccept(t, g, "exp-1", 1)
	if _, err := g.RetireRevision("exp-1", 1); !errors.Is(err, impl.ErrRevisionInUse) {
		t.Fatalf("RetireRevision on latest error = %v, want %v", err, impl.ErrRevisionInUse)
	}
}

func TestRollbackCreatesNewRevisionWithoutRevivingOld(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	first := baseProposal()
	mustPropose(t, g, "exp-1", first)
	mustAccept(t, g, "exp-1", 1)
	mustAssign(t, g, "exp-1", "user-1")

	second := baseProposal()
	second.BaseRevision = 1
	second.Variants = []impl.VariantSpec{variantSpec("control", 0.8), variantSpec("treatment", 0.2)}
	mustPropose(t, g, "exp-1", second)
	mustAccept(t, g, "exp-1", 2)
	if _, err := g.ReleasePin("exp-1", "user-1"); err != nil {
		t.Fatalf("ReleasePin error: %v", err)
	}
	if _, err := g.RetireRevision("exp-1", 1); err != nil {
		t.Fatalf("RetireRevision error: %v", err)
	}

	rolled, err := g.RollbackViaRevision("exp-1", 1, "restore earlier weights")
	if err != nil {
		t.Fatalf("RollbackViaRevision error: %v", err)
	}
	if rolled.Revision != 3 || rolled.Status != impl.RevisionStatusAccepted {
		t.Fatalf("rollback revision = %+v, want revision 3 accepted", rolled)
	}
	if len(rolled.Variants) != 2 || rolled.Variants[0].Params["weight"] != 0.5 {
		t.Fatalf("rollback variants = %+v, want the original 0.5/0.5 weights", rolled.Variants)
	}
	old, ok := g.Revision("exp-1", 1)
	if !ok || old.Status != impl.RevisionStatusRetired {
		t.Fatalf("target revision after rollback = %+v ok=%v, want still retired", old, ok)
	}
	snapshot, err := g.SnapshotRevisions("exp-1")
	if err != nil {
		t.Fatalf("SnapshotRevisions error: %v", err)
	}
	if snapshot.Experiment.LatestRevision != 3 || len(snapshot.Revisions) != 3 {
		t.Fatalf("snapshot after rollback = latest %d, revisions %d, want 3/3", snapshot.Experiment.LatestRevision, len(snapshot.Revisions))
	}
}

func TestConcurrentAcceptRevisionSingleWinner(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	mustPropose(t, g, "exp-1", baseProposal())

	const workers = 2
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	conflicts := 0
	other := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.AcceptRevision("exp-1", 1)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, impl.ErrRevisionState):
				conflicts++
			default:
				other++
			}
		}()
	}
	wg.Wait()

	if successes != 1 || conflicts != workers-1 || other != 0 {
		t.Fatalf("concurrent accept outcomes: success=%d conflict=%d other=%d, want 1/%d/0", successes, conflicts, other, workers-1)
	}
	revision, ok := g.Revision("exp-1", 1)
	if !ok || revision.Status != impl.RevisionStatusAccepted {
		t.Fatalf("revision after concurrent accept = %+v ok=%v, want accepted", revision, ok)
	}
	snapshot, _ := g.SnapshotRevisions("exp-1")
	if snapshot.Experiment.LatestRevision != 1 {
		t.Fatalf("latest revision = %d, want 1", snapshot.Experiment.LatestRevision)
	}
}

func TestSnapshotRestoreKeepsRevisionsAndPins(t *testing.T) {
	g := newGrowth(t)
	g.SetNow(growthBase)
	mustExperiment(t, g, "exp-1", "control", "treatment")
	mustPropose(t, g, "exp-1", baseProposal())
	mustAccept(t, g, "exp-1", 1)
	mustAssign(t, g, "exp-1", "user-1")

	second := baseProposal()
	second.BaseRevision = 1
	second.Variants = []impl.VariantSpec{variantSpec("control", 0.7), variantSpec("treatment", 0.3)}
	mustPropose(t, g, "exp-1", second)
	mustAccept(t, g, "exp-1", 2)
	mustAssign(t, g, "exp-1", "user-2")

	snapshot, err := g.SnapshotRevisions("exp-1")
	if err != nil {
		t.Fatalf("SnapshotRevisions error: %v", err)
	}
	if snapshot.PinCounts[1] != 1 || snapshot.PinCounts[2] != 1 {
		t.Fatalf("pin counts before snapshot = %+v, want 1 and 1", snapshot.PinCounts)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}

	restored := newGrowth(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	restoredSnapshot, err := restored.SnapshotRevisions("exp-1")
	if err != nil {
		t.Fatalf("restored SnapshotRevisions error: %v", err)
	}
	if restoredSnapshot.Experiment.LatestRevision != 2 || len(restoredSnapshot.Revisions) != 2 {
		t.Fatalf("restored experiment = latest %d with %d revisions, want 2/2", restoredSnapshot.Experiment.LatestRevision, len(restoredSnapshot.Revisions))
	}
	if restored.PinCount("exp-1", 1) != 1 || restored.PinCount("exp-1", 2) != 1 {
		t.Fatalf("restored pin counts = %d/%d, want 1/1", restored.PinCount("exp-1", 1), restored.PinCount("exp-1", 2))
	}
	if err := restored.Restore([]byte("not-a-revision-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore corrupt error = %v, want %v", err, impl.ErrBadSnapshot)
	}
	if _, ok := restored.Revision("exp-1", 1); !ok {
		t.Fatalf("revision disappeared after rejected restore")
	}
}
