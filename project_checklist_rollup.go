package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrChecklistNotFound = errors.New("checklist not found")
	ErrChecklistExists   = errors.New("checklist already exists")
	ErrNodeNotFound      = errors.New("checklist node not found")
	ErrNodeExists        = errors.New("checklist node already exists")
	ErrDepthExceeded     = errors.New("checklist depth exceeded")
	ErrNodeLimit         = errors.New("checklist node limit reached")
	ErrEvidenceConflict  = errors.New("evidence already bound to another node")
	ErrEvidenceNotFound  = errors.New("evidence not found on node")
	ErrBadSnapshot       = errors.New("malformed checklist snapshot")

	// ErrMoveCycle is returned when a move would place a node inside its own subtree.
	ErrMoveCycle = errors.New("move node into its own subtree is not allowed")
	// ErrEvidenceAlreadyBound is returned when a node already holds a valid binding
	// and a different evidence is attached without revoking the current one.
	ErrEvidenceAlreadyBound = errors.New("node already has a valid evidence binding")
)

// Node states.
const (
	NodePending   = "pending"
	NodeSatisfied = "satisfied"
	NodeStale     = "stale"
)

// Checklist states.
const (
	ChecklistIncomplete = "incomplete"
	ChecklistComplete   = "complete"
	ChecklistReopened   = "reopened"
)

// Evidence states.
const (
	EvidenceValid   = "valid"
	EvidenceStale   = "stale"
	EvidenceRevoked = "revoked"
)

const (
	defaultMaxDepth = 5
	defaultMaxNodes = 200

	snapshotMagic  = "gsb/batch55-go-app-project-09/project_checklist_rollup"
	snapshotSchema = 1
)

// ChecklistConfig carries the hard limits of one checklist tree.
type ChecklistConfig struct {
	MaxDepth int
	MaxNodes int
}

// Checklist is the header record of one acceptance checklist.
type Checklist struct {
	ID     string
	Title  string
	Status string
	Nodes  int
}

// NodeView is one node of a checklist tree.
type NodeView struct {
	ID          string
	ChecklistID string
	ParentID    string
	Version     int
	Content     string
	State       string
	Satisfied   bool
}

// Completion is the derived completion of one checklist.
type Completion struct {
	ChecklistID   string
	LeafTotal     int
	LeafSatisfied int
	Complete      bool
	Percent       int
}

// EvidenceRecord is one historical evidence binding.
type EvidenceRecord struct {
	EvidenceID  string
	NodeID      string
	NodeVersion int
	State       string
	ContentHash string
}

type checklist struct {
	id        string
	title     string
	roots     []string
	nodeCount int
}

type node struct {
	id          string
	checklistID string
	parentID    string
	version     int
	content     string
	staleMark   bool
	children    []string
	activeEvID  string
	evidence    []EvidenceRecord
}

type snapshotList struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Roots []string `json:"roots"`
}

type snapshotNode struct {
	ID          string           `json:"id"`
	ChecklistID string           `json:"checklist_id"`
	ParentID    string           `json:"parent_id"`
	Version     int              `json:"version"`
	Content     string           `json:"content"`
	StaleMark   bool             `json:"stale_mark"`
	Children    []string         `json:"children"`
	ActiveEvID  string           `json:"active_evidence_id"`
	Evidence    []EvidenceRecord `json:"evidence"`
}

type snapshotFile struct {
	Magic          string            `json:"magic"`
	Schema         int               `json:"schema"`
	Lists          []snapshotList    `json:"lists"`
	Nodes          []snapshotNode    `json:"nodes"`
	EvidenceOwners map[string]string `json:"evidence_owners"`
}

// ProjectChecklistRollup owns checklist trees and their evidence bindings.
type ProjectChecklistRollup struct {
	mu      sync.RWMutex
	cfg     ChecklistConfig
	lists   map[string]*checklist
	nodes   map[string]*node
	evOwner map[string]string
}

// NewProjectChecklistRollup builds an empty module with the given limits.
func NewProjectChecklistRollup(cfg ChecklistConfig) *ProjectChecklistRollup {
	return &ProjectChecklistRollup{
		cfg:     cfg,
		lists:   make(map[string]*checklist),
		nodes:   make(map[string]*node),
		evOwner: make(map[string]string),
	}
}

// Config returns the limits the module was built with.
func (p *ProjectChecklistRollup) Config() ChecklistConfig {
	return p.cfg
}

func (p *ProjectChecklistRollup) effectiveLimits() (maxDepth, maxNodes int) {
	maxDepth = p.cfg.MaxDepth
	if maxDepth <= 0 {
		maxDepth = defaultMaxDepth
	}
	maxNodes = p.cfg.MaxNodes
	if maxNodes <= 0 {
		maxNodes = defaultMaxNodes
	}
	return maxDepth, maxNodes
}

func badSnapshot(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBadSnapshot, fmt.Sprintf(format, args...))
}

func evidenceContentHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// CreateChecklist registers an empty checklist.
func (p *ProjectChecklistRollup) CreateChecklist(id, title string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.lists[id]; exists {
		return fmt.Errorf("%w: %s", ErrChecklistExists, id)
	}
	p.lists[id] = &checklist{id: id, title: title}
	return nil
}

// AddNode appends one node below an existing parent.
func (p *ProjectChecklistRollup) AddNode(checklistID, nodeID, parentID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	cl, ok := p.lists[checklistID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrChecklistNotFound, checklistID)
	}
	if _, exists := p.nodes[nodeID]; exists {
		return fmt.Errorf("%w: %s", ErrNodeExists, nodeID)
	}

	var parent *node
	parentDepth := 0
	if parentID != "" {
		parent, ok = p.nodes[parentID]
		if !ok || parent.checklistID != checklistID {
			return fmt.Errorf("%w: parent %s", ErrNodeNotFound, parentID)
		}
		parentDepth = p.depthLocked(parent)
	}

	maxDepth, maxNodes := p.effectiveLimits()
	newDepth := parentDepth + 1
	if newDepth > maxDepth {
		return fmt.Errorf("%w: node %s reaches depth %d (limit %d)", ErrDepthExceeded, nodeID, newDepth, maxDepth)
	}
	if cl.nodeCount >= maxNodes {
		return fmt.Errorf("%w: checklist %s holds %d nodes (limit %d)", ErrNodeLimit, checklistID, cl.nodeCount, maxNodes)
	}

	created := &node{
		id:          nodeID,
		checklistID: checklistID,
		parentID:    parentID,
		version:     1,
	}
	p.nodes[nodeID] = created
	cl.nodeCount++
	if parent == nil {
		cl.roots = append(cl.roots, nodeID)
	} else {
		parent.children = append(parent.children, nodeID)
	}
	return nil
}

// ReviseNode changes node content and advances its version.
func (p *ProjectChecklistRollup) ReviseNode(checklistID, nodeID, content string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, ok := p.lists[checklistID]; !ok {
		return 0, fmt.Errorf("%w: %s", ErrChecklistNotFound, checklistID)
	}
	target, ok := p.nodes[nodeID]
	if !ok || target.checklistID != checklistID {
		return 0, fmt.Errorf("%w: %s", ErrNodeNotFound, nodeID)
	}

	target.version++
	target.content = content
	if target.activeEvID != "" {
		p.transitionEvidenceLocked(target, target.activeEvID, EvidenceValid, EvidenceStale)
		delete(p.evOwner, target.activeEvID)
		target.activeEvID = ""
	}
	// The node now carries content newer than every evidence bound to its
	// previous versions, so its lifecycle state is stale until re-proven.
	target.staleMark = true
	return target.version, nil
}

// AttachEvidence binds one piece of evidence to the current node version.
func (p *ProjectChecklistRollup) AttachEvidence(nodeID, evidenceID, content string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	target, ok := p.nodes[nodeID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNodeNotFound, nodeID)
	}

	// Repeating the same valid binding is a retried request: keep history untouched.
	if target.activeEvID == evidenceID {
		return nil
	}

	if owner, busy := p.evOwner[evidenceID]; busy && owner != nodeID {
		return fmt.Errorf("%w: evidence %s is currently bound to node %s", ErrEvidenceConflict, evidenceID, owner)
	}
	if target.activeEvID != "" {
		return fmt.Errorf("%w: node %s already binds evidence %s", ErrEvidenceAlreadyBound, nodeID, target.activeEvID)
	}

	record := EvidenceRecord{
		EvidenceID:  evidenceID,
		NodeID:      nodeID,
		NodeVersion: target.version,
		State:       EvidenceValid,
		ContentHash: evidenceContentHash(content),
	}
	target.evidence = append(target.evidence, record)
	target.activeEvID = evidenceID
	target.staleMark = false
	p.evOwner[evidenceID] = nodeID
	return nil
}

// RevokeEvidence withdraws one valid evidence binding.
func (p *ProjectChecklistRollup) RevokeEvidence(nodeID, evidenceID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	target, ok := p.nodes[nodeID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNodeNotFound, nodeID)
	}
	if target.activeEvID != evidenceID {
		return fmt.Errorf("%w: evidence %s is not the current valid binding of node %s", ErrEvidenceNotFound, evidenceID, nodeID)
	}
	if !p.transitionEvidenceLocked(target, evidenceID, EvidenceValid, EvidenceRevoked) {
		return fmt.Errorf("%w: evidence %s on node %s", ErrEvidenceNotFound, evidenceID, nodeID)
	}
	delete(p.evOwner, evidenceID)
	target.activeEvID = ""
	target.staleMark = false
	return nil
}

// Reopen invalidates derived completion along the node subtree.
func (p *ProjectChecklistRollup) Reopen(nodeID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	root, ok := p.nodes[nodeID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNodeNotFound, nodeID)
	}

	p.walkSubtreeLocked(root, func(current *node) {
		if current.activeEvID != "" {
			evidenceID := current.activeEvID
			p.transitionEvidenceLocked(current, evidenceID, EvidenceValid, EvidenceStale)
			if owner := p.evOwner[evidenceID]; owner == current.id {
				delete(p.evOwner, evidenceID)
			}
			current.activeEvID = ""
		}
		// Reopening returns the whole subtree to pending; history is retained.
		current.staleMark = false
	})
	return nil
}

// MoveNode reparents one node inside the same checklist.
func (p *ProjectChecklistRollup) MoveNode(nodeID, newParentID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	moved, ok := p.nodes[nodeID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNodeNotFound, nodeID)
	}

	var newParent *node
	if newParentID != "" {
		newParent, ok = p.nodes[newParentID]
		if !ok || newParent.checklistID != moved.checklistID {
			return fmt.Errorf("%w: new parent %s", ErrNodeNotFound, newParentID)
		}
		// Walking the new parent's ancestor chain reaches the moved node iff
		// the move would create a cycle (newParent is the node itself or a descendant).
		if p.chainContainsLocked(newParent, moved.id) {
			return fmt.Errorf("%w: node %s under parent %s", ErrMoveCycle, nodeID, newParentID)
		}
	}

	if moved.parentID == newParentID {
		return nil
	}

	maxDepth, _ := p.effectiveLimits()
	newDepth := 1
	if newParent != nil {
		newDepth = p.depthLocked(newParent) + 1
	}
	if newDepth+p.subtreeHeightLocked(moved)-1 > maxDepth {
		return fmt.Errorf("%w: moved subtree of %s would exceed depth %d", ErrDepthExceeded, nodeID, maxDepth)
	}

	p.detachFromContainerLocked(moved)
	moved.parentID = newParentID
	if newParent == nil {
		cl := p.lists[moved.checklistID]
		cl.roots = append(cl.roots, moved.id)
	} else {
		newParent.children = append(newParent.children, moved.id)
	}
	return nil
}

// Completion derives checklist completion from leaf evidence.
func (p *ProjectChecklistRollup) Completion(checklistID string) (Completion, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	cl, ok := p.lists[checklistID]
	if !ok {
		return Completion{}, fmt.Errorf("%w: %s", ErrChecklistNotFound, checklistID)
	}

	result := Completion{ChecklistID: checklistID}
	for _, rootID := range cl.roots {
		if root, ok := p.nodes[rootID]; ok {
			p.countLeavesLocked(root, &result.LeafTotal, &result.LeafSatisfied)
		}
	}
	result.Complete = result.LeafTotal > 0 && result.LeafSatisfied == result.LeafTotal
	if result.LeafTotal > 0 {
		result.Percent = result.LeafSatisfied * 100 / result.LeafTotal
	}
	return result, nil
}

// Node returns one node view.
func (p *ProjectChecklistRollup) Node(nodeID string) (NodeView, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	target, ok := p.nodes[nodeID]
	if !ok {
		return NodeView{}, false
	}
	satisfied := p.subtreeSatisfiedLocked(target)
	state := NodePending
	switch {
	case target.staleMark:
		state = NodeStale
	case satisfied:
		state = NodeSatisfied
	}
	return NodeView{
		ID:          target.id,
		ChecklistID: target.checklistID,
		ParentID:    target.parentID,
		Version:     target.version,
		Content:     target.content,
		State:       state,
		Satisfied:   satisfied,
	}, true
}

// EvidenceHistory returns the retained evidence records of one node.
func (p *ProjectChecklistRollup) EvidenceHistory(nodeID string) []EvidenceRecord {
	p.mu.RLock()
	defer p.mu.RUnlock()

	target, ok := p.nodes[nodeID]
	if !ok {
		return nil
	}
	return append([]EvidenceRecord(nil), target.evidence...)
}

// Snapshot serialises the checklist trees and evidence history.
func (p *ProjectChecklistRollup) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	snap := snapshotFile{
		Magic:          snapshotMagic,
		Schema:         snapshotSchema,
		EvidenceOwners: make(map[string]string, len(p.evOwner)),
	}

	listIDs := make([]string, 0, len(p.lists))
	for id := range p.lists {
		listIDs = append(listIDs, id)
	}
	sort.Strings(listIDs)
	for _, id := range listIDs {
		cl := p.lists[id]
		snap.Lists = append(snap.Lists, snapshotList{
			ID:    cl.id,
			Title: cl.title,
			Roots: append([]string(nil), cl.roots...),
		})
	}

	nodeIDs := make([]string, 0, len(p.nodes))
	for id := range p.nodes {
		nodeIDs = append(nodeIDs, id)
	}
	sort.Strings(nodeIDs)
	for _, id := range nodeIDs {
		target := p.nodes[id]
		snap.Nodes = append(snap.Nodes, snapshotNode{
			ID:          target.id,
			ChecklistID: target.checklistID,
			ParentID:    target.parentID,
			Version:     target.version,
			Content:     target.content,
			StaleMark:   target.staleMark,
			Children:    append([]string(nil), target.children...),
			ActiveEvID:  target.activeEvID,
			Evidence:    append([]EvidenceRecord(nil), target.evidence...),
		})
	}

	for evidenceID, nodeID := range p.evOwner {
		snap.EvidenceOwners[evidenceID] = nodeID
	}
	return json.Marshal(snap)
}

// Restore replaces the module content with a validated snapshot payload.
func (p *ProjectChecklistRollup) Restore(data []byte) error {
	snap, err := decodeSnapshot(data)
	if err != nil {
		return err
	}
	lists, nodes, owners := buildSnapshotState(snap)

	// Validation and state construction happen before touching live state,
	// so a corrupt payload leaves the existing content unchanged.
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lists = lists
	p.nodes = nodes
	p.evOwner = owners
	return nil
}

func decodeSnapshot(data []byte) (*snapshotFile, error) {
	var snap snapshotFile
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, badSnapshot("invalid JSON: %v", err)
	}
	if snap.Magic != snapshotMagic || snap.Schema != snapshotSchema {
		return nil, badSnapshot("unrecognised snapshot format")
	}
	if err := validateSnapshot(&snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

func validateSnapshot(snap *snapshotFile) error {
	lists := make(map[string]*snapshotList, len(snap.Lists))
	for i := range snap.Lists {
		list := &snap.Lists[i]
		if _, dup := lists[list.ID]; dup {
			return badSnapshot("duplicate checklist id %q", list.ID)
		}
		lists[list.ID] = list
	}

	nodes := make(map[string]*snapshotNode, len(snap.Nodes))
	for i := range snap.Nodes {
		node := &snap.Nodes[i]
		if _, dup := nodes[node.ID]; dup {
			return badSnapshot("duplicate node id %q", node.ID)
		}
		nodes[node.ID] = node
		if _, ok := lists[node.ChecklistID]; !ok {
			return badSnapshot("node %q references missing checklist %q", node.ID, node.ChecklistID)
		}
	}

	for _, node := range snap.Nodes {
		if node.ParentID == "" {
			continue
		}
		parent, ok := nodes[node.ParentID]
		if !ok {
			return badSnapshot("node %q references missing parent %q", node.ID, node.ParentID)
		}
		if parent.ChecklistID != node.ChecklistID {
			return badSnapshot("node %q parent belongs to another checklist", node.ID)
		}
	}

	for _, list := range snap.Lists {
		for _, rootID := range list.Roots {
			root, ok := nodes[rootID]
			if !ok {
				return badSnapshot("checklist %q references missing root %q", list.ID, rootID)
			}
			if root.ChecklistID != list.ID || root.ParentID != "" {
				return badSnapshot("root %q of checklist %q is inconsistent", rootID, list.ID)
			}
		}
	}

	for _, node := range snap.Nodes {
		if node.ParentID == "" {
			list := lists[node.ChecklistID]
			listed := false
			for _, rootID := range list.Roots {
				if rootID == node.ID {
					listed = true
					break
				}
			}
			if !listed {
				return badSnapshot("top-level node %q is absent from checklist roots", node.ID)
			}
		} else {
			parent := nodes[node.ParentID]
			listed := false
			for _, childID := range parent.Children {
				if childID == node.ID {
					listed = true
					break
				}
			}
			if !listed {
				return badSnapshot("node %q is absent from parent %q children", node.ID, node.ParentID)
			}
		}

		for _, childID := range node.Children {
			child, ok := nodes[childID]
			if !ok {
				return badSnapshot("node %q references missing child %q", node.ID, childID)
			}
			if child.ParentID != node.ID {
				return badSnapshot("child %q does not point back to parent %q", childID, node.ID)
			}
			if child.ChecklistID != node.ChecklistID {
				return badSnapshot("child %q crosses checklist boundary", childID)
			}
		}

		validCount := 0
		var activeRecord *EvidenceRecord
		for i := range node.Evidence {
			record := &node.Evidence[i]
			if record.NodeID != node.ID {
				return badSnapshot("evidence %q is bound to mismatched node %q", record.EvidenceID, record.NodeID)
			}
			switch record.State {
			case EvidenceValid, EvidenceStale, EvidenceRevoked:
			default:
				return badSnapshot("evidence %q has unknown state %q", record.EvidenceID, record.State)
			}
			if record.State == EvidenceValid {
				validCount++
				activeRecord = record
				if record.NodeVersion != node.Version {
					return badSnapshot("valid evidence %q is bound to version %d while node is at %d",
						record.EvidenceID, record.NodeVersion, node.Version)
				}
			}
		}

		switch {
		case node.ActiveEvID == "" && validCount != 0:
			return badSnapshot("node %q has valid evidence but no active binding", node.ID)
		case node.ActiveEvID != "":
			if validCount != 1 || activeRecord == nil || activeRecord.EvidenceID != node.ActiveEvID {
				return badSnapshot("node %q active evidence %q is inconsistent", node.ID, node.ActiveEvID)
			}
		}
	}

	for evidenceID, nodeID := range snap.EvidenceOwners {
		owner, ok := nodes[nodeID]
		if !ok {
			return badSnapshot("evidence owner %q points to missing node %q", evidenceID, nodeID)
		}
		if owner.ActiveEvID != evidenceID {
			return badSnapshot("evidence owner map entry %q -> %q is inconsistent", evidenceID, nodeID)
		}
	}
	for _, node := range snap.Nodes {
		if node.ActiveEvID != "" {
			owner, ok := snap.EvidenceOwners[node.ActiveEvID]
			if !ok || owner != node.ID {
				return badSnapshot("active evidence %q of node %q lacks an owner entry", node.ActiveEvID, node.ID)
			}
		}
	}

	// Reachability plus cycle detection from every declared root.
	reachable := make(map[string]bool, len(snap.Nodes))
	var walk func(id string) error
	walk = func(id string) error {
		if reachable[id] {
			return badSnapshot("snapshot tree contains a cycle or duplicated reachable node %q", id)
		}
		reachable[id] = true
		current := nodes[id]
		for _, childID := range current.Children {
			if err := walk(childID); err != nil {
				return err
			}
		}
		return nil
	}
	for _, list := range snap.Lists {
		for _, rootID := range list.Roots {
			if err := walk(rootID); err != nil {
				return err
			}
		}
	}
	for _, node := range snap.Nodes {
		if !reachable[node.ID] {
			return badSnapshot("node %q is unreachable from any checklist root", node.ID)
		}
	}
	return nil
}

func buildSnapshotState(snap *snapshotFile) (map[string]*checklist, map[string]*node, map[string]string) {
	lists := make(map[string]*checklist, len(snap.Lists))
	for _, list := range snap.Lists {
		lists[list.ID] = &checklist{
			id:    list.ID,
			title: list.Title,
			roots: append([]string(nil), list.Roots...),
		}
	}

	nodes := make(map[string]*node, len(snap.Nodes))
	for _, stored := range snap.Nodes {
		restored := &node{
			id:          stored.ID,
			checklistID: stored.ChecklistID,
			parentID:    stored.ParentID,
			version:     stored.Version,
			content:     stored.Content,
			staleMark:   stored.StaleMark,
			children:    append([]string(nil), stored.Children...),
			activeEvID:  stored.ActiveEvID,
			evidence:    append([]EvidenceRecord(nil), stored.Evidence...),
		}
		nodes[restored.id] = restored
		if list := lists[restored.checklistID]; list != nil {
			list.nodeCount++
		}
	}

	owners := make(map[string]string, len(snap.EvidenceOwners))
	for evidenceID, nodeID := range snap.EvidenceOwners {
		owners[evidenceID] = nodeID
	}
	return lists, nodes, owners
}

func (p *ProjectChecklistRollup) transitionEvidenceLocked(target *node, evidenceID string, from, to string) bool {
	for i := range target.evidence {
		record := &target.evidence[i]
		if record.EvidenceID == evidenceID && record.State == from {
			record.State = to
			return true
		}
	}
	return false
}

func (p *ProjectChecklistRollup) walkSubtreeLocked(root *node, visit func(*node)) {
	visit(root)
	for _, childID := range root.children {
		if child, ok := p.nodes[childID]; ok {
			p.walkSubtreeLocked(child, visit)
		}
	}
}

func (p *ProjectChecklistRollup) depthLocked(target *node) int {
	depth := 1
	current := target
	seen := make(map[string]bool)
	for current.parentID != "" {
		if seen[current.id] {
			break
		}
		seen[current.id] = true
		parent, ok := p.nodes[current.parentID]
		if !ok {
			break
		}
		current = parent
		depth++
	}
	return depth
}

func (p *ProjectChecklistRollup) subtreeHeightLocked(root *node) int {
	height := 1
	for _, childID := range root.children {
		child, ok := p.nodes[childID]
		if !ok {
			continue
		}
		if childHeight := p.subtreeHeightLocked(child) + 1; childHeight > height {
			height = childHeight
		}
	}
	return height
}

// chainContainsLocked reports whether targetID appears on the parent chain
// starting at start (including start itself).
func (p *ProjectChecklistRollup) chainContainsLocked(start *node, targetID string) bool {
	current := start
	seen := make(map[string]bool)
	for current != nil {
		if current.id == targetID {
			return true
		}
		if seen[current.id] {
			return false
		}
		seen[current.id] = true
		if current.parentID == "" {
			return false
		}
		parent, ok := p.nodes[current.parentID]
		if !ok {
			return false
		}
		current = parent
	}
	return false
}

func (p *ProjectChecklistRollup) detachFromContainerLocked(target *node) {
	if target.parentID == "" {
		list := p.lists[target.checklistID]
		list.roots = removeStringID(list.roots, target.id)
		return
	}
	parent := p.nodes[target.parentID]
	if parent == nil {
		return
	}
	parent.children = removeStringID(parent.children, target.id)
}

func removeStringID(values []string, target string) []string {
	filtered := make([]string, 0, len(values))
	for _, value := range values {
		if value != target {
			filtered = append(filtered, value)
		}
	}
	return filtered
}

func (p *ProjectChecklistRollup) countLeavesLocked(root *node, leafTotal, leafSatisfied *int) {
	if len(root.children) == 0 {
		*leafTotal++
		if p.leafProvenLocked(root) {
			*leafSatisfied++
		}
		return
	}
	for _, childID := range root.children {
		if child, ok := p.nodes[childID]; ok {
			p.countLeavesLocked(child, leafTotal, leafSatisfied)
		}
	}
}

func (p *ProjectChecklistRollup) leafProvenLocked(target *node) bool {
	if target.activeEvID == "" {
		return false
	}
	for i := range target.evidence {
		record := &target.evidence[i]
		if record.EvidenceID == target.activeEvID &&
			record.State == EvidenceValid &&
			record.NodeVersion == target.version {
			return true
		}
	}
	return false
}

func (p *ProjectChecklistRollup) subtreeSatisfiedLocked(root *node) bool {
	if len(root.children) == 0 {
		return p.leafProvenLocked(root)
	}
	for _, childID := range root.children {
		child, ok := p.nodes[childID]
		if !ok || !p.subtreeSatisfiedLocked(child) {
			return false
		}
	}
	return true
}
