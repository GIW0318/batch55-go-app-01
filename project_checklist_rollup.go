package task

import (
	"errors"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrChecklistNotFound = errors.New("checklist not found")
	ErrChecklistExists   = errors.New("checklist already exists")
	ErrNodeNotFound      = errors.New("checklist node not found")
	ErrNodeExists        = errors.New("checklist node already exists")
	ErrDepthExceeded     = errors.New("checklist depth exceeded")
	ErrNodeLimit         = errors.New("checklist node limit reached")
	ErrEvidenceConflict  = errors.New("evidence already bound to another node")
	ErrEvidenceNotFound  = errors.New("evidence not found on node")
	ErrBadSnapshot       = errors.New("malformed checklist snapshot")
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

// ProjectChecklistRollup owns checklist trees and their evidence bindings.
type ProjectChecklistRollup struct {
	cfg ChecklistConfig
}

// NewProjectChecklistRollup builds an empty module with the given limits.
func NewProjectChecklistRollup(cfg ChecklistConfig) *ProjectChecklistRollup {
	return &ProjectChecklistRollup{cfg: cfg}
}

// Config returns the limits the module was built with.
func (p *ProjectChecklistRollup) Config() ChecklistConfig {
	return p.cfg
}

// CreateChecklist registers an empty checklist.
func (p *ProjectChecklistRollup) CreateChecklist(id, title string) error {
	return errNotImplemented
}

// AddNode appends one node below an existing parent.
func (p *ProjectChecklistRollup) AddNode(checklistID, nodeID, parentID string) error {
	return errNotImplemented
}

// ReviseNode changes node content and advances its version.
func (p *ProjectChecklistRollup) ReviseNode(checklistID, nodeID, content string) (int, error) {
	return 0, errNotImplemented
}

// AttachEvidence binds one piece of evidence to the current node version.
func (p *ProjectChecklistRollup) AttachEvidence(nodeID, evidenceID, content string) error {
	return errNotImplemented
}

// RevokeEvidence withdraws one valid evidence binding.
func (p *ProjectChecklistRollup) RevokeEvidence(nodeID, evidenceID string) error {
	return errNotImplemented
}

// Reopen invalidates derived completion along the node subtree.
func (p *ProjectChecklistRollup) Reopen(nodeID string) error {
	return errNotImplemented
}

// MoveNode reparents one node inside the same checklist.
func (p *ProjectChecklistRollup) MoveNode(nodeID, newParentID string) error {
	return errNotImplemented
}

// Completion derives checklist completion from leaf evidence.
func (p *ProjectChecklistRollup) Completion(checklistID string) (Completion, error) {
	return Completion{}, errNotImplemented
}

// Node returns one node view.
func (p *ProjectChecklistRollup) Node(nodeID string) (NodeView, bool) {
	return NodeView{}, false
}

// EvidenceHistory returns the retained evidence records of one node.
func (p *ProjectChecklistRollup) EvidenceHistory(nodeID string) []EvidenceRecord {
	return nil
}

// Snapshot serialises the checklist trees and evidence history.
func (p *ProjectChecklistRollup) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (p *ProjectChecklistRollup) Restore(data []byte) error {
	return errNotImplemented
}
