package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-recommend-01"
)

var relNow = time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)

func newRelModule() *impl.RecommendRelatedEdgeComposer {
	r := impl.NewRecommendRelatedEdgeComposer(impl.RelatedEdgeConfig{
		MaxOutEdges:       10,
		MaxEditorialEdges: 3,
		MinCoVisits:       3,
		EvidenceWindow:    14 * 24 * time.Hour,
	})
	r.SetNow(relNow)
	return r
}

func submitEvidence(t *testing.T, r *impl.RecommendRelatedEdgeComposer, source, target string, visits int, at time.Time) impl.AlgorithmEdge {
	t.Helper()
	edge, err := r.SubmitAlgorithmEdge(source, target, visits, at)
	if err != nil {
		t.Fatalf("SubmitAlgorithmEdge(%q, %q, %d) failed: %v", source, target, visits, err)
	}
	return edge
}

func confirmEvidence(t *testing.T, r *impl.RecommendRelatedEdgeComposer, source, target string, visits int, at time.Time) impl.AlgorithmEdge {
	t.Helper()
	edge, err := r.ConfirmDirection(source, target, visits, at)
	if err != nil {
		t.Fatalf("ConfirmDirection(%q, %q, %d) failed: %v", source, target, visits, err)
	}
	return edge
}

func addEditorial(t *testing.T, r *impl.RecommendRelatedEdgeComposer, source, target string, expiresAt time.Time) impl.EditorialEdge {
	t.Helper()
	edge, err := r.UpsertEditorialEdge(source, target, expiresAt, "editor-1")
	if err != nil {
		t.Fatalf("UpsertEditorialEdge(%q, %q) failed: %v", source, target, err)
	}
	return edge
}

func resolveDisplay(t *testing.T, r *impl.RecommendRelatedEdgeComposer, itemID string) impl.DisplayResult {
	t.Helper()
	return r.ResolveDisplay(itemID)
}

func explainEdge(t *testing.T, r *impl.RecommendRelatedEdgeComposer, source, target string) impl.EdgeExplanation {
	t.Helper()
	explanation, ok := r.ExplainEdge(source, target)
	if !ok {
		t.Fatalf("ExplainEdge(%q, %q) not found", source, target)
	}
	return explanation
}

func targetOf(result impl.DisplayResult, itemID string) (impl.DisplayTarget, bool) {
	for _, target := range result.Targets {
		if target.ItemID == itemID {
			return target, true
		}
	}
	return impl.DisplayTarget{}, false
}

func requireItemState(t *testing.T, r *impl.RecommendRelatedEdgeComposer, itemID, want string) impl.ItemState {
	t.Helper()
	state, ok := r.ItemStateOf(itemID)
	if !ok {
		t.Fatalf("ItemStateOf(%q) not found", itemID)
	}
	if state.State != want {
		t.Fatalf("item %q state = %q, want %q", itemID, state.State, want)
	}
	return state
}

func TestSingleDirectionStaysPending(t *testing.T) {
	r := newRelModule()
	edge := submitEvidence(t, r, "item-a", "item-b", 5, relNow)
	if edge.State != impl.EdgePendingMutual {
		t.Fatalf("single direction edge = %+v, want pending_mutual", edge)
	}
	if edge.ForwardVisits != 5 || edge.ReverseVisits != 0 {
		t.Fatalf("evidence = %d/%d, want 5/0", edge.ForwardVisits, edge.ReverseVisits)
	}
	display := resolveDisplay(t, r, "item-a")
	if len(display.Targets) != 0 {
		t.Fatalf("display = %+v, want no targets", display)
	}
	explanation := explainEdge(t, r, "item-a", "item-b")
	if explanation.Displayable || explanation.Reason != impl.ReasonReverseMissing {
		t.Fatalf("explanation = %+v, want hidden with missing reverse evidence", explanation)
	}
	if !explanation.ForwardInWindow || explanation.ReverseInWindow {
		t.Fatalf("evidence windows = %v/%v, want forward only", explanation.ForwardInWindow, explanation.ReverseInWindow)
	}
	requireItemState(t, r, "item-a", impl.ItemOnSale)
}

func TestMutualEvidenceDisplaysOnce(t *testing.T) {
	r := newRelModule()
	submitEvidence(t, r, "item-a", "item-b", 5, relNow)
	edge := confirmEvidence(t, r, "item-b", "item-a", 4, relNow)
	if edge.State != impl.EdgeDisplayable {
		t.Fatalf("mutual edge = %+v, want displayable", edge)
	}
	if edge.ForwardVisits != 5 || edge.ReverseVisits != 4 {
		t.Fatalf("mutual evidence = %d/%d, want 5/4", edge.ForwardVisits, edge.ReverseVisits)
	}
	fromA := resolveDisplay(t, r, "item-a")
	if len(fromA.Targets) != 1 || fromA.Targets[0].ItemID != "item-b" || fromA.Targets[0].Kind != impl.DisplayAlgorithm {
		t.Fatalf("display of item-a = %+v, want one algorithm target item-b", fromA.Targets)
	}
	fromB := resolveDisplay(t, r, "item-b")
	if len(fromB.Targets) != 1 || fromB.Targets[0].ItemID != "item-a" {
		t.Fatalf("display of item-b = %+v, want one target item-a", fromB.Targets)
	}
	if edges := r.ListEdges("item-a"); len(edges) != 1 {
		t.Fatalf("edges of item-a = %+v, want one canonical pair", edges)
	}
}

func TestBelowThresholdKeepsPending(t *testing.T) {
	r := newRelModule()
	submitEvidence(t, r, "item-a", "item-b", 5, relNow)
	edge := confirmEvidence(t, r, "item-b", "item-a", 2, relNow)
	if edge.State == impl.EdgeDisplayable {
		t.Fatalf("edge with reverse visits 2 = %+v, want not displayable", edge)
	}
	if display := resolveDisplay(t, r, "item-a"); len(display.Targets) != 0 {
		t.Fatalf("display below threshold = %+v, want none", display)
	}
	edge = submitEvidence(t, r, "item-b", "item-a", 3, relNow)
	if edge.State != impl.EdgeDisplayable || edge.ReverseVisits != 3 {
		t.Fatalf("edge after reaching threshold = %+v, want displayable with reverse 3", edge)
	}
}

func TestEvidenceWindowExpiry(t *testing.T) {
	r := newRelModule()
	stale := relNow.Add(-15 * 24 * time.Hour)
	submitEvidence(t, r, "item-a", "item-b", 5, stale)
	edge := confirmEvidence(t, r, "item-b", "item-a", 5, stale)
	if edge.State == impl.EdgeDisplayable {
		t.Fatalf("stale mutual edge = %+v, want not displayable", edge)
	}
	explanation := explainEdge(t, r, "item-a", "item-b")
	if explanation.ForwardInWindow || explanation.ReverseInWindow {
		t.Fatalf("stale evidence windows = %v/%v, want both false", explanation.ForwardInWindow, explanation.ReverseInWindow)
	}
	if explanation.Displayable || explanation.Reason != impl.ReasonEvidenceExpired {
		t.Fatalf("stale explanation = %+v, want evidence_expired", explanation)
	}

	submitEvidence(t, r, "item-a", "item-b", 5, relNow)
	submitEvidence(t, r, "item-b", "item-a", 5, relNow)
	if display := resolveDisplay(t, r, "item-a"); len(display.Targets) != 1 {
		t.Fatalf("display after refreshing evidence = %+v, want one target", display)
	}
}

func TestConfirmDirectionRules(t *testing.T) {
	r := newRelModule()
	if _, err := r.ConfirmDirection("item-a", "item-b", 3, relNow); !errors.Is(err, impl.ErrEdgeNotFound) {
		t.Fatalf("confirm without pair error = %v, want ErrEdgeNotFound", err)
	}
	submitEvidence(t, r, "item-a", "item-b", 5, relNow)
	if _, err := r.ConfirmDirection("item-a", "item-b", 4, relNow); !errors.Is(err, impl.ErrDirectionExists) {
		t.Fatalf("confirm duplicate direction error = %v, want ErrDirectionExists", err)
	}
	edge := confirmEvidence(t, r, "item-b", "item-a", 3, relNow)
	if edge.State != impl.EdgeDisplayable || edge.ForwardVisits != 5 || edge.ReverseVisits != 3 {
		t.Fatalf("confirmed edge = %+v, want displayable with 5/3", edge)
	}
}

func TestEditorialDisplaysImmediately(t *testing.T) {
	r := newRelModule()
	edge := addEditorial(t, r, "item-a", "item-b", relNow.Add(time.Hour))
	if edge.State != impl.EditorialActive || edge.Version != 1 {
		t.Fatalf("editorial edge = %+v, want active version 1", edge)
	}
	display := resolveDisplay(t, r, "item-a")
	target, ok := targetOf(display, "item-b")
	if !ok || target.Kind != impl.DisplayEditorial {
		t.Fatalf("display = %+v, want editorial target item-b", display)
	}
	if edges := r.ListEdges("item-a"); len(edges) != 0 {
		t.Fatalf("algorithm edges = %+v, want none", edges)
	}
	explanation := explainEdge(t, r, "item-a", "item-b")
	if !explanation.Displayable || !explanation.EditorialActive || explanation.Reason != impl.ReasonEditorialOverride {
		t.Fatalf("explanation = %+v, want editorial override", explanation)
	}
}

func TestEditorialKeepsAlgorithmAndFallsBack(t *testing.T) {
	r := newRelModule()
	submitEvidence(t, r, "item-a", "item-b", 5, relNow.Add(-24*time.Hour))
	submitEvidence(t, r, "item-b", "item-a", 4, relNow.Add(-24*time.Hour))
	addEditorial(t, r, "item-a", "item-b", relNow.Add(time.Hour))

	display := resolveDisplay(t, r, "item-a")
	target, ok := targetOf(display, "item-b")
	if !ok || target.Kind != impl.DisplayEditorial {
		t.Fatalf("display under editorial = %+v, want editorial", display.Targets)
	}
	edges := r.ListEdges("item-a")
	if len(edges) != 1 || edges[0].State != impl.EdgeDisplayable {
		t.Fatalf("algorithm edges under editorial = %+v, want one displayable", edges)
	}

	r.SetNow(relNow.Add(2 * time.Hour))
	display = resolveDisplay(t, r, "item-a")
	target, ok = targetOf(display, "item-b")
	if !ok || target.Kind != impl.DisplayAlgorithm {
		t.Fatalf("display after editorial expiry = %+v, want algorithm fallback", display.Targets)
	}
	explanation := explainEdge(t, r, "item-a", "item-b")
	if explanation.EditorialActive || !explanation.Displayable || explanation.Reason != impl.ReasonAlgorithmMutual {
		t.Fatalf("explanation after expiry = %+v, want algorithm mutual", explanation)
	}
	editorials := r.EditorialEdges("item-a")
	if len(editorials) != 1 || editorials[0].State != impl.EditorialExpired {
		t.Fatalf("editorial records = %+v, want one expired", editorials)
	}
}

func TestEditorialCannotBeRenewed(t *testing.T) {
	r := newRelModule()
	first := addEditorial(t, r, "item-a", "item-b", relNow.Add(time.Hour))
	if _, err := r.UpsertEditorialEdge("item-a", "item-b", relNow.Add(2*time.Hour), "editor-2"); !errors.Is(err, impl.ErrEditorialExists) {
		t.Fatalf("renew active editorial error = %v, want ErrEditorialExists", err)
	}
	r.SetNow(relNow.Add(2 * time.Hour))
	second := addEditorial(t, r, "item-a", "item-b", relNow.Add(3*time.Hour))
	if second.ID == first.ID {
		t.Fatalf("replacement editorial id = %q, want a new id", second.ID)
	}
	if second.Version != 2 || second.State != impl.EditorialActive {
		t.Fatalf("replacement editorial = %+v, want active version 2", second)
	}
	active := 0
	for _, edge := range r.EditorialEdges("item-a") {
		if edge.State == impl.EditorialActive {
			active++
		}
	}
	if active != 1 {
		t.Fatalf("active editorial edges = %d, want 1", active)
	}
}

func TestEditorialCapacity(t *testing.T) {
	r := impl.NewRecommendRelatedEdgeComposer(impl.RelatedEdgeConfig{
		MaxOutEdges:       10,
		MaxEditorialEdges: 1,
		MinCoVisits:       3,
		EvidenceWindow:    14 * 24 * time.Hour,
	})
	r.SetNow(relNow)
	addEditorial(t, r, "item-a", "item-b", relNow.Add(time.Hour))
	if _, err := r.UpsertEditorialEdge("item-a", "item-c", relNow.Add(time.Hour), "editor-1"); !errors.Is(err, impl.ErrEditorialCapacity) {
		t.Fatalf("editorial over capacity error = %v, want ErrEditorialCapacity", err)
	}
	if edges := r.EditorialEdges("item-a"); len(edges) != 1 {
		t.Fatalf("editorial edges = %+v, want one", edges)
	}
}

func TestOutEdgeCapacity(t *testing.T) {
	r := impl.NewRecommendRelatedEdgeComposer(impl.RelatedEdgeConfig{
		MaxOutEdges:       2,
		MaxEditorialEdges: 2,
		MinCoVisits:       3,
		EvidenceWindow:    14 * 24 * time.Hour,
	})
	r.SetNow(relNow)
	submitEvidence(t, r, "item-a", "item-b", 5, relNow)
	submitEvidence(t, r, "item-a", "item-c", 5, relNow)
	if _, err := r.SubmitAlgorithmEdge("item-a", "item-d", 5, relNow); !errors.Is(err, impl.ErrEdgeCapacity) {
		t.Fatalf("out edge over capacity error = %v, want ErrEdgeCapacity", err)
	}
	edges := r.ListEdges("item-a")
	if len(edges) != 2 {
		t.Fatalf("edges of item-a = %d, want 2 without the rejected pair", len(edges))
	}
}

func TestRetireTargetHidesRelation(t *testing.T) {
	r := newRelModule()
	submitEvidence(t, r, "item-a", "item-b", 5, relNow)
	submitEvidence(t, r, "item-b", "item-a", 5, relNow)
	if display := resolveDisplay(t, r, "item-a"); len(display.Targets) != 1 {
		t.Fatalf("display before retire = %+v, want one target", display)
	}
	state, err := r.RetireItem("item-b")
	if err != nil {
		t.Fatalf("RetireItem(item-b) failed: %v", err)
	}
	if state.State != impl.ItemTombstone || state.RetiredAt.IsZero() {
		t.Fatalf("retired item = %+v, want tombstone with timestamp", state)
	}
	if display := resolveDisplay(t, r, "item-a"); len(display.Targets) != 0 {
		t.Fatalf("display after target retire = %+v, want none", display)
	}
	explanation := explainEdge(t, r, "item-a", "item-b")
	if explanation.Displayable || explanation.Reason != impl.ReasonItemTombstoned {
		t.Fatalf("explanation after target retire = %+v, want tombstone reason", explanation)
	}
}

func TestRetireSourceReturnsEmptyAndWithdrawsEdges(t *testing.T) {
	r := newRelModule()
	submitEvidence(t, r, "item-a", "item-b", 5, relNow)
	submitEvidence(t, r, "item-b", "item-a", 5, relNow)
	if _, err := r.RetireItem("item-a"); err != nil {
		t.Fatalf("RetireItem(item-a) failed: %v", err)
	}
	display := resolveDisplay(t, r, "item-a")
	if !display.Tombstoned || len(display.Targets) != 0 {
		t.Fatalf("display of retired source = %+v, want tombstoned and empty", display)
	}
	edges := r.ListEdges("item-a")
	if len(edges) != 1 || edges[0].State != impl.EdgeWithdrawn {
		t.Fatalf("edges of retired source = %+v, want one withdrawn", edges)
	}
	requireItemState(t, r, "item-a", impl.ItemTombstone)
}

func TestConcurrentDirectionMerge(t *testing.T) {
	r := newRelModule()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := r.SubmitAlgorithmEdge("item-a", "item-b", 5, relNow)
		errs <- err
	}()
	go func() {
		defer wg.Done()
		_, err := r.SubmitAlgorithmEdge("item-b", "item-a", 4, relNow)
		errs <- err
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent SubmitAlgorithmEdge failed: %v", err)
		}
	}
	edges := r.ListEdges("item-a")
	if len(edges) != 1 {
		t.Fatalf("edges after concurrent proposals = %+v, want one merged pair", edges)
	}
	if edges[0].ForwardVisits != 5 || edges[0].ReverseVisits != 4 || edges[0].State != impl.EdgeDisplayable {
		t.Fatalf("merged edge = %+v, want 5/4 displayable", edges[0])
	}
	if display := resolveDisplay(t, r, "item-a"); len(display.Targets) != 1 {
		t.Fatalf("display after merge = %+v, want one target", display)
	}
}

func TestResolveVersionAndDedup(t *testing.T) {
	r := newRelModule()
	submitEvidence(t, r, "item-a", "item-b", 5, relNow)
	submitEvidence(t, r, "item-b", "item-a", 5, relNow)
	addEditorial(t, r, "item-a", "item-b", relNow.Add(time.Hour))

	first := resolveDisplay(t, r, "item-a")
	if len(first.Targets) != 1 || first.Targets[0].Kind != impl.DisplayEditorial {
		t.Fatalf("first display = %+v, want one editorial target", first.Targets)
	}
	if first.RelationVersion <= 0 {
		t.Fatalf("first relation version = %d, want positive", first.RelationVersion)
	}
	addEditorial(t, r, "item-a", "item-c", relNow.Add(time.Hour))
	second := resolveDisplay(t, r, "item-a")
	if len(second.Targets) != 2 {
		t.Fatalf("second display = %+v, want two targets", second.Targets)
	}
	if second.RelationVersion <= first.RelationVersion {
		t.Fatalf("second relation version = %d, want greater than %d", second.RelationVersion, first.RelationVersion)
	}
	if len(first.Targets) != 1 {
		t.Fatalf("first display mutated to %d targets", len(first.Targets))
	}
}

func TestItemStateAndUnknownItem(t *testing.T) {
	r := newRelModule()
	if _, ok := r.ItemStateOf("item-x"); ok {
		t.Fatal("ItemStateOf returned an unknown item")
	}
	submitEvidence(t, r, "item-a", "item-b", 5, relNow)
	stateA := requireItemState(t, r, "item-a", impl.ItemOnSale)
	stateB := requireItemState(t, r, "item-b", impl.ItemOnSale)
	if stateA.ItemID != "item-a" || stateB.ItemID != "item-b" {
		t.Fatalf("item records = %+v and %+v, want the two edge endpoints", stateA, stateB)
	}
	if !stateA.RetiredAt.IsZero() || !stateB.RetiredAt.IsZero() {
		t.Fatalf("on-sale items carry retirement time: %+v and %+v", stateA, stateB)
	}
	retired, err := r.RetireItem("item-a")
	if err != nil {
		t.Fatalf("RetireItem failed: %v", err)
	}
	again, err := r.RetireItem("item-a")
	if err != nil {
		t.Fatalf("second RetireItem failed: %v", err)
	}
	if again.State != impl.ItemTombstone || !again.RetiredAt.Equal(retired.RetiredAt) {
		t.Fatalf("second retire = %+v, want same tombstone as %+v", again, retired)
	}
	if _, err := r.RetireItem("item-missing"); !errors.Is(err, impl.ErrItemNotFound) {
		t.Fatalf("retire unknown item error = %v, want ErrItemNotFound", err)
	}
}
