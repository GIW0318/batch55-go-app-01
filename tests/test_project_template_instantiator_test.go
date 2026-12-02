package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-project-03"
)

var projectBaseTime = time.Date(2026, 10, 8, 14, 5, 0, 0, time.UTC)

type recordingProjectStore struct {
	mu        sync.Mutex
	commitErr error
	commits   int
	deletes   int
	last      impl.ProjectSnapshot
}

func (s *recordingProjectStore) Commit(snapshot impl.ProjectSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.commits++
	s.last = snapshot
	if s.commitErr != nil {
		return s.commitErr
	}
	return nil
}

func (s *recordingProjectStore) Delete(projectID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deletes++
	return nil
}

func (s *recordingProjectStore) counts() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commits, s.deletes
}

func newProjectTest(t *testing.T) *impl.ProjectTemplateInstantiator {
	t.Helper()
	instantiator := impl.NewProjectTemplateInstantiator()
	instantiator.SetNow(projectBaseTime)
	return instantiator
}

func registerTemplate(t *testing.T, instantiator *impl.ProjectTemplateInstantiator, templateID string, parameters []impl.TemplateParameter, tasks []impl.TemplateTask) impl.TemplateVersion {
	t.Helper()
	version, err := instantiator.RegisterTemplate(templateID, parameters, tasks)
	if err != nil {
		t.Fatalf("RegisterTemplate(%q) failed: %v", templateID, err)
	}
	return version
}

func publishTemplate(t *testing.T, instantiator *impl.ProjectTemplateInstantiator, templateID string, version int) impl.TemplateVersion {
	t.Helper()
	published, err := instantiator.PublishTemplate(templateID, version)
	if err != nil {
		t.Fatalf("PublishTemplate(%q,%d) failed: %v", templateID, version, err)
	}
	return published
}

func submitOrder(t *testing.T, instantiator *impl.ProjectTemplateInstantiator, orderKey, templateID string, parameters map[string]string) impl.InstantiationOrder {
	t.Helper()
	order, err := instantiator.SubmitOrder(orderKey, templateID, parameters)
	if err != nil {
		t.Fatalf("SubmitOrder(%q,%q) failed: %v", orderKey, templateID, err)
	}
	return order
}

func validateOrder(t *testing.T, instantiator *impl.ProjectTemplateInstantiator, orderKey string) impl.InstantiationOrder {
	t.Helper()
	order, err := instantiator.ValidateOrder(orderKey)
	if err != nil {
		t.Fatalf("ValidateOrder(%q) failed: %v", orderKey, err)
	}
	return order
}

func expandOrder(t *testing.T, instantiator *impl.ProjectTemplateInstantiator, orderKey string, store impl.ProjectStore) impl.InstantiationResult {
	t.Helper()
	result, err := instantiator.ExpandOrder(orderKey, store)
	if err != nil {
		t.Fatalf("ExpandOrder(%q) failed: %v", orderKey, err)
	}
	return result
}

func TestRegisterTemplateCreatesDraftVersion(t *testing.T) {
	instantiator := newProjectTest(t)
	parameters := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{
		{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"},
		{TaskKey: "build", Title: "Build", Milestone: "M1", DependsOn: []string{"kickoff"}},
	}
	version := registerTemplate(t, instantiator, "tpl-a", parameters, tasks)
	if version.Version != 1 || version.State != impl.TemplateDraft {
		t.Fatalf("version = %+v, want version 1 in draft", version)
	}
	if len(version.Parameters) != 1 || len(version.Tasks) != 2 {
		t.Fatalf("version content = %d params %d tasks, want 1 and 2", len(version.Parameters), len(version.Tasks))
	}
	if _, err := instantiator.RegisterTemplate("tpl-a", parameters, []impl.TemplateTask{{TaskKey: "same"}, {TaskKey: "same"}}); !errors.Is(err, impl.ErrInvalidTemplate) {
		t.Fatalf("duplicate task key error = %v, want ErrInvalidTemplate", err)
	}
	if _, err := instantiator.RegisterTemplate("tpl-a", parameters, []impl.TemplateTask{{TaskKey: "solo", DependsOn: []string{"ghost"}}}); !errors.Is(err, impl.ErrInvalidTemplate) {
		t.Fatalf("unknown dependency error = %v, want ErrInvalidTemplate", err)
	}
}

func TestPublishAndRetireTemplate(t *testing.T) {
	instantiator := newProjectTest(t)
	parameters := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"}}
	registerTemplate(t, instantiator, "tpl-a", parameters, tasks)
	published := publishTemplate(t, instantiator, "tpl-a", 1)
	if published.State != impl.TemplatePublished {
		t.Fatalf("published state = %q, want published", published.State)
	}
	if _, err := instantiator.PublishTemplate("tpl-a", 1); !errors.Is(err, impl.ErrTemplateState) {
		t.Fatalf("second publish error = %v, want ErrTemplateState", err)
	}
	if err := instantiator.RetireTemplate("tpl-a", 1); err != nil {
		t.Fatalf("RetireTemplate failed: %v", err)
	}
	retired, ok := instantiator.TemplateVersion("tpl-a", 1)
	if !ok || retired.State != impl.TemplateRetired {
		t.Fatalf("retired version = %+v,%v want retired", retired, ok)
	}
	if err := instantiator.RetireTemplate("tpl-missing", 1); !errors.Is(err, impl.ErrTemplateNotFound) {
		t.Fatalf("retire missing error = %v, want ErrTemplateNotFound", err)
	}
	if _, err := instantiator.SubmitOrder("order-1", "tpl-a", map[string]string{"client": "acme"}); !errors.Is(err, impl.ErrTemplateNoPublish) {
		t.Fatalf("submit after retire error = %v, want ErrTemplateNoPublish", err)
	}
}

func TestSubmitOrderPinsVersionAndParameters(t *testing.T) {
	instantiator := newProjectTest(t)
	parameters := []impl.TemplateParameter{{Name: "client", Required: true}, {Name: "region", Default: "east"}}
	tasks := []impl.TemplateTask{{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"}}
	registerTemplate(t, instantiator, "tpl-a", parameters, tasks)
	publishTemplate(t, instantiator, "tpl-a", 1)

	input := map[string]string{"client": "acme"}
	order := submitOrder(t, instantiator, "order-1", "tpl-a", input)
	if order.State != impl.OrderDraft || order.TemplateVersion != 1 || order.TemplateID != "tpl-a" {
		t.Fatalf("order = %+v, want draft pinned to tpl-a version 1", order)
	}
	input["client"] = "mutated"
	stored, ok := instantiator.OrderState("order-1")
	if !ok {
		t.Fatalf("OrderState(order-1) not found")
	}
	if stored.Parameters["client"] != "acme" {
		t.Fatalf("stored parameter = %q, want acme", stored.Parameters["client"])
	}
	if _, err := instantiator.SubmitOrder("order-2", "tpl-missing", nil); !errors.Is(err, impl.ErrTemplateNoPublish) {
		t.Fatalf("unknown template error = %v, want ErrTemplateNoPublish", err)
	}
}

func TestNewTemplateVersionDoesNotChangeSubmittedOrder(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	v1Tasks := []impl.TemplateTask{
		{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"},
		{TaskKey: "build", Title: "Build", Milestone: "M1", DependsOn: []string{"kickoff"}},
	}
	registerTemplate(t, instantiator, "tpl-a", params, v1Tasks)
	publishTemplate(t, instantiator, "tpl-a", 1)
	submitOrder(t, instantiator, "order-1", "tpl-a", map[string]string{"client": "acme"})

	v2Tasks := []impl.TemplateTask{
		{TaskKey: "a", Title: "A", Milestone: "M1"},
		{TaskKey: "b", Title: "B", Milestone: "M1"},
		{TaskKey: "c", Title: "C", Milestone: "M2"},
		{TaskKey: "d", Title: "D", Milestone: "M2"},
		{TaskKey: "e", Title: "E", Milestone: "M2"},
	}
	registerTemplate(t, instantiator, "tpl-a", params, v2Tasks)
	publishTemplate(t, instantiator, "tpl-a", 2)

	validateOrder(t, instantiator, "order-1")
	store := &recordingProjectStore{}
	result := expandOrder(t, instantiator, "order-1", store)
	if len(result.Nodes) != 3 {
		t.Fatalf("node count = %d, want 3 from pinned version 1", len(result.Nodes))
	}
	if len(result.Edges) != 1 || result.Edges[0].FromTask != "kickoff" || result.Edges[0].ToTask != "build" {
		t.Fatalf("edges = %+v, want kickoff to build", result.Edges)
	}
}

func TestValidateRejectsMissingRequiredParameter(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"}}
	registerTemplate(t, instantiator, "tpl-a", params, tasks)
	publishTemplate(t, instantiator, "tpl-a", 1)
	submitOrder(t, instantiator, "order-1", "tpl-a", nil)

	if _, err := instantiator.ValidateOrder("order-1"); !errors.Is(err, impl.ErrMissingParam) {
		t.Fatalf("ValidateOrder missing param error = %v, want ErrMissingParam", err)
	}
	order, ok := instantiator.OrderState("order-1")
	if !ok || order.State != impl.OrderDraft {
		t.Fatalf("order after failed validate = %+v,%v want draft", order, ok)
	}
	submitOrder(t, instantiator, "order-2", "tpl-a", map[string]string{"client": "acme"})
	validated := validateOrder(t, instantiator, "order-2")
	if validated.State != impl.OrderValidated {
		t.Fatalf("validated state = %q, want validated", validated.State)
	}
}

func TestValidateRejectsDependencyCycle(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{
		{TaskKey: "a", Title: "A", DependsOn: []string{"c"}},
		{TaskKey: "b", Title: "B", DependsOn: []string{"a"}},
		{TaskKey: "c", Title: "C", DependsOn: []string{"b"}},
	}
	registerTemplate(t, instantiator, "tpl-cycle", params, tasks)
	publishTemplate(t, instantiator, "tpl-cycle", 1)
	submitOrder(t, instantiator, "order-cycle", "tpl-cycle", map[string]string{"client": "acme"})

	if _, err := instantiator.ValidateOrder("order-cycle"); !errors.Is(err, impl.ErrDependencyCycle) {
		t.Fatalf("ValidateOrder cycle error = %v, want ErrDependencyCycle", err)
	}
	order, _ := instantiator.OrderState("order-cycle")
	if order.State != impl.OrderDraft {
		t.Fatalf("state after cycle = %q, want draft", order.State)
	}
}

func TestValidateRejectsOverTaskLimit(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := make([]impl.TemplateTask, 201)
	for i := range tasks {
		tasks[i] = impl.TemplateTask{TaskKey: "task-" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Title: "Task", Milestone: "M1"}
	}
	registerTemplate(t, instantiator, "tpl-big", params, tasks)
	publishTemplate(t, instantiator, "tpl-big", 1)
	submitOrder(t, instantiator, "order-big", "tpl-big", map[string]string{"client": "acme"})

	if _, err := instantiator.ValidateOrder("order-big"); !errors.Is(err, impl.ErrTaskLimit) {
		t.Fatalf("ValidateOrder over limit error = %v, want ErrTaskLimit", err)
	}
	order, _ := instantiator.OrderState("order-big")
	if order.State != impl.OrderDraft {
		t.Fatalf("state after limit rejection = %q, want draft", order.State)
	}
}

func TestExpandRequiresValidatedOrder(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"}}
	registerTemplate(t, instantiator, "tpl-a", params, tasks)
	publishTemplate(t, instantiator, "tpl-a", 1)
	submitOrder(t, instantiator, "order-1", "tpl-a", map[string]string{"client": "acme"})

	store := &recordingProjectStore{}
	if _, err := instantiator.ExpandOrder("order-1", store); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("ExpandOrder draft error = %v, want ErrOrderState", err)
	}
	order, _ := instantiator.OrderState("order-1")
	if order.State != impl.OrderDraft {
		t.Fatalf("state after rejected expand = %q, want draft", order.State)
	}
}

func TestExpandBuildsNodesEdgesAndMilestones(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{
		{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"},
		{TaskKey: "build", Title: "Build", Milestone: "M1", DependsOn: []string{"kickoff"}},
		{TaskKey: "launch", Title: "Launch", Milestone: "M2", DependsOn: []string{"build"}},
	}
	registerTemplate(t, instantiator, "tpl-a", params, tasks)
	publishTemplate(t, instantiator, "tpl-a", 1)
	submitOrder(t, instantiator, "order-1", "tpl-a", map[string]string{"client": "acme"})
	validateOrder(t, instantiator, "order-1")

	store := &recordingProjectStore{}
	result := expandOrder(t, instantiator, "order-1", store)
	if result.ProjectID == "" || result.Order.State != impl.OrderCommitted {
		t.Fatalf("result = %+v, want project id and committed order", result)
	}
	if len(result.Nodes) != 5 {
		t.Fatalf("node count = %d, want 5 (three tasks and two milestones)", len(result.Nodes))
	}
	taskKeys := make(map[string]bool)
	milestones := 0
	for _, node := range result.Nodes {
		if node.Kind == impl.NodeMilestone {
			milestones++
		}
		if node.Kind == impl.NodeTask {
			taskKeys[node.TaskKey] = true
		}
	}
	if milestones != 2 || !taskKeys["kickoff"] || !taskKeys["build"] || !taskKeys["launch"] {
		t.Fatalf("nodes = %+v, want two milestones and three task keys", result.Nodes)
	}
	if len(result.Edges) != 2 {
		t.Fatalf("edge count = %d, want 2", len(result.Edges))
	}
	if commits, _ := store.counts(); commits != 1 {
		t.Fatalf("store commits = %d, want 1", commits)
	}
	nodes, err := instantiator.ProjectNodes(result.ProjectID)
	if err != nil || len(nodes) != 5 {
		t.Fatalf("ProjectNodes = %d,%v want 5", len(nodes), err)
	}
}

func TestExpandStoreFailureRollsBack(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{
		{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"},
		{TaskKey: "build", Title: "Build", Milestone: "M1", DependsOn: []string{"kickoff"}},
	}
	registerTemplate(t, instantiator, "tpl-a", params, tasks)
	publishTemplate(t, instantiator, "tpl-a", 1)
	submitOrder(t, instantiator, "order-1", "tpl-a", map[string]string{"client": "acme"})
	validateOrder(t, instantiator, "order-1")

	store := &recordingProjectStore{commitErr: errors.New("store unavailable")}
	if _, err := instantiator.ExpandOrder("order-1", store); err == nil {
		t.Fatalf("ExpandOrder with failing store returned nil error")
	}
	order, ok := instantiator.OrderState("order-1")
	if !ok || order.State != impl.OrderRolledBack {
		t.Fatalf("order after store failure = %+v,%v want rolled_back", order, ok)
	}
	if order.ProjectID != "" {
		t.Fatalf("project id after rollback = %q, want empty", order.ProjectID)
	}
	if commits, deletes := store.counts(); commits != 1 || deletes != 1 {
		t.Fatalf("store commits/deletes = %d/%d, want 1/1", commits, deletes)
	}
}

func TestDuplicateSubmitAfterCommitIsIdempotent(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"}}
	registerTemplate(t, instantiator, "tpl-a", params, tasks)
	publishTemplate(t, instantiator, "tpl-a", 1)
	submitOrder(t, instantiator, "order-1", "tpl-a", map[string]string{"client": "acme"})
	validateOrder(t, instantiator, "order-1")
	store := &recordingProjectStore{}
	first := expandOrder(t, instantiator, "order-1", store)

	again := submitOrder(t, instantiator, "order-1", "tpl-a", map[string]string{"client": "other"})
	if again.ProjectID != first.ProjectID || again.State != impl.OrderCommitted {
		t.Fatalf("duplicate order = %+v, want committed project %q", again, first.ProjectID)
	}
	nodes, err := instantiator.ProjectNodes(first.ProjectID)
	if err != nil || len(nodes) != 2 {
		t.Fatalf("nodes after duplicate = %d,%v want 2", len(nodes), err)
	}
}

func TestDuplicateSubmitBeforeCommitConflicts(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"}}
	registerTemplate(t, instantiator, "tpl-a", params, tasks)
	registerTemplate(t, instantiator, "tpl-b", params, tasks)
	publishTemplate(t, instantiator, "tpl-a", 1)
	publishTemplate(t, instantiator, "tpl-b", 1)
	submitOrder(t, instantiator, "order-1", "tpl-a", map[string]string{"client": "acme"})

	if _, err := instantiator.SubmitOrder("order-1", "tpl-b", map[string]string{"client": "acme"}); !errors.Is(err, impl.ErrOrderConflict) {
		t.Fatalf("different template error = %v, want ErrOrderConflict", err)
	}
	if _, err := instantiator.SubmitOrder("order-1", "tpl-a", map[string]string{"client": "other"}); !errors.Is(err, impl.ErrOrderConflict) {
		t.Fatalf("different parameter error = %v, want ErrOrderConflict", err)
	}
	order, _ := instantiator.OrderState("order-1")
	if order.TemplateID != "tpl-a" || order.Parameters["client"] != "acme" {
		t.Fatalf("order after conflicts = %+v, want original tpl-a binding", order)
	}
}

func TestConcurrentExpandOnlyOnce(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"}}
	registerTemplate(t, instantiator, "tpl-a", params, tasks)
	publishTemplate(t, instantiator, "tpl-a", 1)
	submitOrder(t, instantiator, "order-1", "tpl-a", map[string]string{"client": "acme"})
	validateOrder(t, instantiator, "order-1")

	store := &recordingProjectStore{}
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	stateErrors := 0
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			defer wg.Done()
			_, err := instantiator.ExpandOrder("order-1", store)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
			} else if errors.Is(err, impl.ErrOrderState) {
				stateErrors++
			}
		}()
	}
	wg.Wait()
	if successes != 1 || stateErrors != 1 {
		t.Fatalf("concurrent expand successes/state errors = %d/%d, want 1/1", successes, stateErrors)
	}
	if commits, _ := store.counts(); commits != 1 {
		t.Fatalf("store commits = %d, want 1", commits)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"}}
	registerTemplate(t, instantiator, "tpl-a", params, tasks)
	publishTemplate(t, instantiator, "tpl-a", 1)
	submitOrder(t, instantiator, "order-1", "tpl-a", map[string]string{"client": "acme"})
	validateOrder(t, instantiator, "order-1")
	result := expandOrder(t, instantiator, "order-1", &recordingProjectStore{})

	registerTemplate(t, instantiator, "tpl-a", params, tasks)
	publishTemplate(t, instantiator, "tpl-a", 2)
	submitOrder(t, instantiator, "order-2", "tpl-a", map[string]string{"client": "beta"})

	payload, err := instantiator.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newProjectTest(t)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	versions := restored.TemplateVersions("tpl-a")
	if len(versions) != 2 {
		t.Fatalf("restored versions = %d, want 2", len(versions))
	}
	second, ok := restored.TemplateVersion("tpl-a", 2)
	if !ok || second.State != impl.TemplatePublished {
		t.Fatalf("restored second version = %+v,%v want published", second, ok)
	}
	committed, ok := restored.OrderState("order-1")
	if !ok || committed.State != impl.OrderCommitted || committed.ProjectID != result.ProjectID {
		t.Fatalf("restored committed order = %+v,%v", committed, ok)
	}
	nodes, err := restored.ProjectNodes(result.ProjectID)
	if err != nil || len(nodes) != 2 {
		t.Fatalf("restored nodes = %d,%v want 2", len(nodes), err)
	}
	pending, ok := restored.OrderState("order-2")
	if !ok || pending.State != impl.OrderDraft {
		t.Fatalf("restored draft order = %+v,%v want draft", pending, ok)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	instantiator := newProjectTest(t)
	params := []impl.TemplateParameter{{Name: "client", Required: true}}
	tasks := []impl.TemplateTask{{TaskKey: "kickoff", Title: "Kickoff", Milestone: "M1"}}
	registerTemplate(t, instantiator, "tpl-a", params, tasks)
	publishTemplate(t, instantiator, "tpl-a", 1)

	if err := instantiator.Restore([]byte("broken-instantiation-payload")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore malformed error = %v, want ErrBadSnapshot", err)
	}
	version, ok := instantiator.TemplateVersion("tpl-a", 1)
	if !ok || version.State != impl.TemplatePublished {
		t.Fatalf("instantiator damaged by failed restore: %+v,%v", version, ok)
	}
}
