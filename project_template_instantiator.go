package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidTemplate   = errors.New("invalid project template")
	ErrTemplateState     = errors.New("project template state conflict")
	ErrTemplateNotFound  = errors.New("project template not found")
	ErrTemplateNoPublish = errors.New("project template has no published version")
	ErrInvalidOrder      = errors.New("invalid instantiation order")
	ErrMissingParam      = errors.New("required template parameter missing")
	ErrDependencyCycle   = errors.New("template dependency cycle")
	ErrTaskLimit         = errors.New("template task limit exceeded")
	ErrOrderNotFound     = errors.New("instantiation order not found")
	ErrOrderState        = errors.New("instantiation order state conflict")
	ErrOrderConflict     = errors.New("instantiation order key conflict")
	ErrOrderCommitted    = errors.New("instantiation order already committed")
	ErrProjectNotFound   = errors.New("instantiated project not found")
	ErrBadSnapshot       = errors.New("malformed instantiation snapshot")
)

// Template version states.
const (
	TemplateDraft     = "draft"
	TemplatePublished = "published"
	TemplateRetired   = "retired"
)

// Instantiation order states.
const (
	OrderDraft      = "draft"
	OrderValidated  = "validated"
	OrderExpanding  = "expanding"
	OrderCommitted  = "committed"
	OrderRolledBack = "rolled_back"
)

// Node kinds produced during expansion.
const (
	NodeTask      = "task"
	NodeMilestone = "milestone"
)

// TemplateParameter declares one bound parameter of a template.
type TemplateParameter struct {
	Name     string
	Required bool
	Default  string
}

// TemplateTask declares one task and its dependencies inside a template.
type TemplateTask struct {
	TaskKey   string
	Title     string
	Milestone string
	DependsOn []string
}

// TemplateVersion is one version of a project template.
type TemplateVersion struct {
	TemplateID string
	Version    int
	State      string
	Parameters []TemplateParameter
	Tasks      []TemplateTask
	CreatedAt  time.Time
}

// InstantiationOrder pins a template version and a parameter snapshot.
type InstantiationOrder struct {
	OrderKey        string
	TemplateID      string
	TemplateVersion int
	State           string
	Parameters      map[string]string
	ProjectID       string
	CreatedAt       time.Time
}

// ProjectNode is one task or milestone node of an instantiated project.
type ProjectNode struct {
	NodeID    string
	TaskKey   string
	Kind      string
	Title     string
	Milestone string
	DependsOn []string
}

// DependencyEdge connects two task keys inside an instantiated project.
type DependencyEdge struct {
	EdgeID   string
	FromTask string
	ToTask   string
}

// ProjectSnapshot is the complete set of nodes and edges written in one commit.
type ProjectSnapshot struct {
	ProjectID string
	Nodes     []ProjectNode
	Edges     []DependencyEdge
}

// ProjectStore receives one atomic project commit and its rollback deletion.
type ProjectStore interface {
	Commit(ProjectSnapshot) error
	Delete(projectID string) error
}

// InstantiationResult is returned by a successful expansion.
type InstantiationResult struct {
	ProjectID string
	Nodes     []ProjectNode
	Edges     []DependencyEdge
	Order     InstantiationOrder
}

// ProjectTemplateInstantiator owns template versions, orders and instantiated projects.
type ProjectTemplateInstantiator struct {
	mu  sync.Mutex
	now time.Time
}

// NewProjectTemplateInstantiator builds an empty instantiator.
func NewProjectTemplateInstantiator() *ProjectTemplateInstantiator {
	return &ProjectTemplateInstantiator{}
}

// SetNow moves the instantiator clock used for template and order timestamps.
func (p *ProjectTemplateInstantiator) SetNow(now time.Time) {
	p.now = now
}

// RegisterTemplate creates the next draft version of one project template.
func (p *ProjectTemplateInstantiator) RegisterTemplate(templateID string, parameters []TemplateParameter, tasks []TemplateTask) (TemplateVersion, error) {
	return TemplateVersion{}, errNotImplemented
}

// PublishTemplate moves one draft version to the published state.
func (p *ProjectTemplateInstantiator) PublishTemplate(templateID string, version int) (TemplateVersion, error) {
	return TemplateVersion{}, errNotImplemented
}

// RetireTemplate moves one published version to the retired state.
func (p *ProjectTemplateInstantiator) RetireTemplate(templateID string, version int) error {
	return errNotImplemented
}

// TemplateVersion returns one version of a template.
func (p *ProjectTemplateInstantiator) TemplateVersion(templateID string, version int) (TemplateVersion, bool) {
	return TemplateVersion{}, false
}

// TemplateVersions lists every version of a template in registration order.
func (p *ProjectTemplateInstantiator) TemplateVersions(templateID string) []TemplateVersion {
	return nil
}

// SubmitOrder records an order key and pins the latest published template version.
func (p *ProjectTemplateInstantiator) SubmitOrder(orderKey, templateID string, parameters map[string]string) (InstantiationOrder, error) {
	return InstantiationOrder{}, errNotImplemented
}

// ValidateOrder checks parameter binding, dependency cycles and the task limit.
func (p *ProjectTemplateInstantiator) ValidateOrder(orderKey string) (InstantiationOrder, error) {
	return InstantiationOrder{}, errNotImplemented
}

// ExpandOrder builds all nodes and edges and writes them through one store commit.
func (p *ProjectTemplateInstantiator) ExpandOrder(orderKey string, store ProjectStore) (InstantiationResult, error) {
	return InstantiationResult{}, errNotImplemented
}

// RollbackOrder discards an order that has not been committed.
func (p *ProjectTemplateInstantiator) RollbackOrder(orderKey string) (InstantiationOrder, error) {
	return InstantiationOrder{}, errNotImplemented
}

// OrderState returns one instantiation order.
func (p *ProjectTemplateInstantiator) OrderState(orderKey string) (InstantiationOrder, bool) {
	return InstantiationOrder{}, false
}

// ProjectNodes returns the nodes of a committed project.
func (p *ProjectTemplateInstantiator) ProjectNodes(projectID string) ([]ProjectNode, error) {
	return nil, errNotImplemented
}

// Snapshot serialises template versions, orders and instantiated projects.
func (p *ProjectTemplateInstantiator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the instantiator content with a snapshot payload.
func (p *ProjectTemplateInstantiator) Restore(data []byte) error {
	return errNotImplemented
}
