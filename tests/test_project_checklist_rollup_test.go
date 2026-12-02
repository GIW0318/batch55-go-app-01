package task

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch55-go-app-project-09"
)

func newRollup() *impl.ProjectChecklistRollup {
	return impl.NewProjectChecklistRollup(impl.ChecklistConfig{MaxDepth: 5, MaxNodes: 200})
}

func newRollupWith(maxDepth, maxNodes int) *impl.ProjectChecklistRollup {
	return impl.NewProjectChecklistRollup(impl.ChecklistConfig{MaxDepth: maxDepth, MaxNodes: maxNodes})
}

func createChecklist(t *testing.T, r *impl.ProjectChecklistRollup, id string) {
	t.Helper()
	if err := r.CreateChecklist(id, "季度验收"); err != nil {
		t.Fatalf("CreateChecklist(%q) failed: %v", id, err)
	}
}

func addNode(t *testing.T, r *impl.ProjectChecklistRollup, checklistID, nodeID, parentID string) {
	t.Helper()
	if err := r.AddNode(checklistID, nodeID, parentID); err != nil {
		t.Fatalf("AddNode(%q, %q) failed: %v", nodeID, parentID, err)
	}
}

func flatTree(t *testing.T, r *impl.ProjectChecklistRollup, checklistID string, leaves int) (string, []string) {
	t.Helper()
	root := "root"
	addNode(t, r, checklistID, root, "")
	ids := make([]string, 0, leaves)
	for i := 1; i <= leaves; i++ {
		leaf := fmt.Sprintf("leaf-%d", i)
		addNode(t, r, checklistID, leaf, root)
		ids = append(ids, leaf)
	}
	return root, ids
}

func attachEvidence(t *testing.T, r *impl.ProjectChecklistRollup, nodeID, evidenceID string) {
	t.Helper()
	if err := r.AttachEvidence(nodeID, evidenceID, "evidence content for "+nodeID); err != nil {
		t.Fatalf("AttachEvidence(%q, %q) failed: %v", nodeID, evidenceID, err)
	}
}

func completionOf(t *testing.T, r *impl.ProjectChecklistRollup, checklistID string) impl.Completion {
	t.Helper()
	completion, err := r.Completion(checklistID)
	if err != nil {
		t.Fatalf("Completion(%q) failed: %v", checklistID, err)
	}
	return completion
}

func nodeOf(t *testing.T, r *impl.ProjectChecklistRollup, nodeID string) impl.NodeView {
	t.Helper()
	node, ok := r.Node(nodeID)
	if !ok {
		t.Fatalf("Node(%q) not found", nodeID)
	}
	return node
}

func TestCreateChecklistWithLeavesStartsIncomplete(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	_, leaves := flatTree(t, r, "checklist-a", 3)

	completion := completionOf(t, r, "checklist-a")
	if completion.LeafTotal != 3 || completion.LeafSatisfied != 0 {
		t.Fatalf("completion = %d/%d leaves, want 0/3", completion.LeafSatisfied, completion.LeafTotal)
	}
	if completion.Complete {
		t.Fatal("checklist without evidence is already complete")
	}
	if completion.Percent != 0 {
		t.Fatalf("completion percent = %d, want 0", completion.Percent)
	}
	for _, leaf := range leaves {
		node := nodeOf(t, r, leaf)
		if node.State != impl.NodePending || node.Satisfied {
			t.Fatalf("leaf %q state = %q satisfied=%v, want pending/false", leaf, node.State, node.Satisfied)
		}
		if node.Version != 1 {
			t.Fatalf("leaf %q version = %d, want 1", leaf, node.Version)
		}
	}
}

func TestAddNodeRejectsDuplicateIdentifier(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	addNode(t, r, "checklist-a", "root", "")

	err := r.AddNode("checklist-a", "root", "")
	if !errors.Is(err, impl.ErrNodeExists) {
		t.Fatalf("duplicate AddNode error = %v, want ErrNodeExists", err)
	}
}

func TestAddNodeRejectsDepthBeyondLimit(t *testing.T) {
	r := newRollupWith(5, 200)
	createChecklist(t, r, "checklist-a")
	parent := ""
	for i := 1; i <= 5; i++ {
		nodeID := fmt.Sprintf("node-%d", i)
		addNode(t, r, "checklist-a", nodeID, parent)
		parent = nodeID
	}

	err := r.AddNode("checklist-a", "node-6", "node-5")
	if !errors.Is(err, impl.ErrDepthExceeded) {
		t.Fatalf("AddNode at depth six error = %v, want ErrDepthExceeded", err)
	}
}

func TestAddNodeRejectsNodeLimit(t *testing.T) {
	r := newRollupWith(5, 200)
	createChecklist(t, r, "checklist-a")
	addNode(t, r, "checklist-a", "root", "")
	for i := 1; i < 200; i++ {
		addNode(t, r, "checklist-a", fmt.Sprintf("node-%d", i), "root")
	}

	err := r.AddNode("checklist-a", "node-200", "root")
	if !errors.Is(err, impl.ErrNodeLimit) {
		t.Fatalf("AddNode over the node limit error = %v, want ErrNodeLimit", err)
	}
}

func TestCompletionTwoOfThreeLeavesIncomplete(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	_, leaves := flatTree(t, r, "checklist-a", 3)
	attachEvidence(t, r, leaves[0], "ev-1")
	attachEvidence(t, r, leaves[1], "ev-2")

	completion := completionOf(t, r, "checklist-a")
	if completion.LeafTotal != 3 || completion.LeafSatisfied != 2 {
		t.Fatalf("completion = %d/%d leaves, want 2/3", completion.LeafSatisfied, completion.LeafTotal)
	}
	if completion.Complete {
		t.Fatal("checklist with one missing leaf evidence is complete")
	}
	if nodeOf(t, r, leaves[2]).Satisfied {
		t.Fatal("leaf without evidence reports satisfied")
	}
}

func TestCompletionMarksChecklistComplete(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	_, leaves := flatTree(t, r, "checklist-a", 3)
	for i, leaf := range leaves {
		attachEvidence(t, r, leaf, fmt.Sprintf("ev-%d", i+1))
	}

	completion := completionOf(t, r, "checklist-a")
	if !completion.Complete || completion.LeafTotal != 3 || completion.LeafSatisfied != 3 {
		t.Fatalf("completion = %d/%d complete=%v, want 3/3 complete", completion.LeafSatisfied, completion.LeafTotal, completion.Complete)
	}
	if completion.Percent != 100 {
		t.Fatalf("completion percent = %d, want 100", completion.Percent)
	}
}

func TestReviseNodeMarksEvidenceStale(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	_, leaves := flatTree(t, r, "checklist-a", 1)
	attachEvidence(t, r, leaves[0], "ev-1")

	version, err := r.ReviseNode("checklist-a", leaves[0], "leaf content v2")
	if err != nil {
		t.Fatalf("ReviseNode failed: %v", err)
	}
	if version != 2 {
		t.Fatalf("revised version = %d, want 2", version)
	}
	completion := completionOf(t, r, "checklist-a")
	if completion.LeafSatisfied != 0 || completion.Complete {
		t.Fatalf("completion after revision = %d/%d complete=%v, want 0/1 false", completion.LeafSatisfied, completion.LeafTotal, completion.Complete)
	}
	node := nodeOf(t, r, leaves[0])
	if node.State != impl.NodeStale || node.Satisfied {
		t.Fatalf("node state after revision = %q satisfied=%v, want stale/false", node.State, node.Satisfied)
	}
	history := r.EvidenceHistory(leaves[0])
	if len(history) != 1 || history[0].State != impl.EvidenceStale {
		t.Fatalf("evidence history = %+v, want one stale record", history)
	}
}

func TestAttachEvidenceDuplicateIsIdempotent(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	_, leaves := flatTree(t, r, "checklist-a", 1)
	attachEvidence(t, r, leaves[0], "ev-1")
	attachEvidence(t, r, leaves[0], "ev-1")

	history := r.EvidenceHistory(leaves[0])
	if len(history) != 1 {
		t.Fatalf("duplicate attach produced %d history records, want 1", len(history))
	}
	completion := completionOf(t, r, "checklist-a")
	if !completion.Complete || completion.LeafSatisfied != 1 {
		t.Fatalf("completion after duplicate attach = %d/%d complete=%v", completion.LeafSatisfied, completion.LeafTotal, completion.Complete)
	}
}

func TestEvidenceCannotBindTwoNodes(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	_, leaves := flatTree(t, r, "checklist-a", 2)
	attachEvidence(t, r, leaves[0], "ev-shared")

	err := r.AttachEvidence(leaves[1], "ev-shared", "same proof")
	if !errors.Is(err, impl.ErrEvidenceConflict) {
		t.Fatalf("binding one evidence to a second node error = %v, want ErrEvidenceConflict", err)
	}
	if nodeOf(t, r, leaves[1]).Satisfied {
		t.Fatal("second node reports satisfied after rejected evidence binding")
	}
	if history := r.EvidenceHistory(leaves[1]); len(history) != 0 {
		t.Fatalf("second node history = %+v, want empty", history)
	}
	completion := completionOf(t, r, "checklist-a")
	if completion.LeafSatisfied != 1 || completion.LeafTotal != 2 || completion.Complete {
		t.Fatalf("completion = %d/%d complete=%v, want 1/2 false", completion.LeafSatisfied, completion.LeafTotal, completion.Complete)
	}
}

func TestRevokeEvidenceReturnsNodeToPending(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	_, leaves := flatTree(t, r, "checklist-a", 1)
	attachEvidence(t, r, leaves[0], "ev-1")

	if err := r.RevokeEvidence(leaves[0], "ev-1"); err != nil {
		t.Fatalf("RevokeEvidence failed: %v", err)
	}
	node := nodeOf(t, r, leaves[0])
	if node.State != impl.NodePending || node.Satisfied {
		t.Fatalf("node after revoke = %q satisfied=%v, want pending/false", node.State, node.Satisfied)
	}
	completion := completionOf(t, r, "checklist-a")
	if completion.LeafSatisfied != 0 || completion.Complete {
		t.Fatalf("completion after revoke = %d/%d complete=%v", completion.LeafSatisfied, completion.LeafTotal, completion.Complete)
	}
	history := r.EvidenceHistory(leaves[0])
	if len(history) != 1 || history[0].State != impl.EvidenceRevoked {
		t.Fatalf("history = %+v, want one revoked record", history)
	}
}

func TestReopenRootClearsSubtreeCompletion(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	root, leaves := flatTree(t, r, "checklist-a", 3)
	for i, leaf := range leaves {
		attachEvidence(t, r, leaf, fmt.Sprintf("ev-%d", i+1))
	}
	if !completionOf(t, r, "checklist-a").Complete {
		t.Fatal("checklist is not complete before reopen")
	}

	if err := r.Reopen(root); err != nil {
		t.Fatalf("Reopen(root) failed: %v", err)
	}
	completion := completionOf(t, r, "checklist-a")
	if completion.Complete || completion.LeafSatisfied != 0 {
		t.Fatalf("completion after reopen = %d/%d complete=%v, want 0/3 false", completion.LeafSatisfied, completion.LeafTotal, completion.Complete)
	}
	if node := nodeOf(t, r, root); node.Satisfied {
		t.Fatal("root still reports satisfied after reopen")
	}
	for _, leaf := range leaves {
		node := nodeOf(t, r, leaf)
		if node.State != impl.NodePending || node.Satisfied {
			t.Fatalf("leaf %q after reopen = %q satisfied=%v, want pending/false", leaf, node.State, node.Satisfied)
		}
	}
}

func TestReopenRetainsEvidenceHistory(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	root, leaves := flatTree(t, r, "checklist-a", 2)
	attachEvidence(t, r, leaves[0], "ev-1")
	attachEvidence(t, r, leaves[1], "ev-2")

	if err := r.Reopen(root); err != nil {
		t.Fatalf("Reopen(root) failed: %v", err)
	}
	for _, leaf := range leaves {
		history := r.EvidenceHistory(leaf)
		if len(history) != 1 {
			t.Fatalf("leaf %q history length = %d, want 1 retained record", leaf, len(history))
		}
		if history[0].State != impl.EvidenceStale {
			t.Fatalf("leaf %q evidence state = %q, want stale", leaf, history[0].State)
		}
	}
}

func TestSnapshotRestorePreservesCompletion(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	_, leaves := flatTree(t, r, "checklist-a", 3)
	attachEvidence(t, r, leaves[0], "ev-1")
	attachEvidence(t, r, leaves[1], "ev-2")
	before := completionOf(t, r, "checklist-a")

	payload, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRollup()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	after := completionOf(t, restored, "checklist-a")
	if after.LeafSatisfied != before.LeafSatisfied || after.LeafTotal != before.LeafTotal || after.Complete != before.Complete {
		t.Fatalf("restored completion = %d/%d complete=%v, want %d/%d complete=%v",
			after.LeafSatisfied, after.LeafTotal, after.Complete,
			before.LeafSatisfied, before.LeafTotal, before.Complete)
	}
	attachEvidence(t, restored, leaves[2], "ev-3")
	if !completionOf(t, restored, "checklist-a").Complete {
		t.Fatal("restored checklist cannot reach complete after the final evidence")
	}
}

func TestSnapshotRestorePreservesEvidenceHistory(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	_, leaves := flatTree(t, r, "checklist-a", 1)
	attachEvidence(t, r, leaves[0], "ev-1")
	if _, err := r.ReviseNode("checklist-a", leaves[0], "revised content"); err != nil {
		t.Fatalf("ReviseNode failed: %v", err)
	}

	payload, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRollup()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	history := restored.EvidenceHistory(leaves[0])
	if len(history) != 1 {
		t.Fatalf("restored history length = %d, want 1", len(history))
	}
	if history[0].EvidenceID != "ev-1" || history[0].State != impl.EvidenceStale || history[0].NodeVersion != 1 {
		t.Fatalf("restored history record = %+v, want ev-1 stale on version 1", history[0])
	}
	node := nodeOf(t, restored, leaves[0])
	if node.Version != 2 || node.State != impl.NodeStale {
		t.Fatalf("restored node = version %d state %q, want version 2 stale", node.Version, node.State)
	}
}

func TestParentSatisfiedOnlyWhenAllLeavesSatisfied(t *testing.T) {
	r := newRollup()
	createChecklist(t, r, "checklist-a")
	addNode(t, r, "checklist-a", "root", "")
	addNode(t, r, "checklist-a", "group", "root")
	addNode(t, r, "checklist-a", "leaf-a", "group")
	addNode(t, r, "checklist-a", "leaf-b", "group")

	attachEvidence(t, r, "leaf-a", "ev-a")
	if nodeOf(t, r, "group").Satisfied {
		t.Fatal("parent satisfied with one of two leaves proven")
	}
	if nodeOf(t, r, "root").Satisfied {
		t.Fatal("root satisfied with one of two leaves proven")
	}
	attachEvidence(t, r, "leaf-b", "ev-b")
	if !nodeOf(t, r, "group").Satisfied {
		t.Fatal("parent not satisfied after both leaves proven")
	}
	if !nodeOf(t, r, "root").Satisfied {
		t.Fatal("root not satisfied after both leaves proven")
	}
	completion := completionOf(t, r, "checklist-a")
	if !completion.Complete || completion.LeafTotal != 2 || completion.LeafSatisfied != 2 {
		t.Fatalf("completion = %d/%d complete=%v, want 2/2 true", completion.LeafSatisfied, completion.LeafTotal, completion.Complete)
	}
}
