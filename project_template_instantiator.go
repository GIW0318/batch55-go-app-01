package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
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

const (
	snapshotMagic         = "gsb/batch55-go-app-project-03/project-template-instantiator"
	snapshotFormatVersion = 1
	maxTasksPerOrder      = 200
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

type templateRecord struct {
	ID       string
	Versions []TemplateVersion
}

type orderRecord struct {
	Order       InstantiationOrder
	CleanupNote string `json:"cleanupNote,omitempty"`
	DeleteCalls int    `json:"deleteCalls,omitempty"`
	DeleteError string `json:"deleteError,omitempty"`
}

type projectRecord struct {
	Snapshot ProjectSnapshot
}

type snapshotFile struct {
	Magic     string            `json:"magic"`
	Format    int               `json:"format"`
	Seq       int64             `json:"seq"`
	Templates []TemplateVersion `json:"templates"`
	Orders    []snapshotOrder   `json:"orders"`
	Projects  []ProjectSnapshot `json:"projects"`
}

type snapshotOrder struct {
	Order       InstantiationOrder `json:"order"`
	CleanupNote string             `json:"cleanupNote,omitempty"`
	DeleteCalls int                `json:"deleteCalls,omitempty"`
	DeleteError string             `json:"deleteError,omitempty"`
}

// ProjectTemplateInstantiator owns template versions, orders and instantiated projects.
type ProjectTemplateInstantiator struct {
	mu        sync.Mutex
	now       time.Time
	seq       int64
	templates map[string]*templateRecord
	orders    map[string]*orderRecord
	projects  map[string]*projectRecord
}

// NewProjectTemplateInstantiator builds an empty instantiator.
func NewProjectTemplateInstantiator() *ProjectTemplateInstantiator {
	return &ProjectTemplateInstantiator{
		templates: make(map[string]*templateRecord),
		orders:    make(map[string]*orderRecord),
		projects:  make(map[string]*projectRecord),
	}
}

// SetNow moves the instantiator clock used for template and order timestamps.
func (p *ProjectTemplateInstantiator) SetNow(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = now
}

func (p *ProjectTemplateInstantiator) initLocked() {
	if p.templates == nil {
		p.templates = make(map[string]*templateRecord)
	}
	if p.orders == nil {
		p.orders = make(map[string]*orderRecord)
	}
	if p.projects == nil {
		p.projects = make(map[string]*projectRecord)
	}
}

func (p *ProjectTemplateInstantiator) clockLocked() time.Time {
	if p.now.IsZero() {
		return time.Now().UTC()
	}
	return p.now.UTC()
}

func cloneParameters(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneParameterDeclarations(in []TemplateParameter) []TemplateParameter {
	if in == nil {
		return nil
	}
	out := make([]TemplateParameter, len(in))
	copy(out, in)
	return out
}

func cloneTasks(in []TemplateTask) []TemplateTask {
	out := make([]TemplateTask, len(in))
	for i, task := range in {
		task.DependsOn = append([]string(nil), task.DependsOn...)
		out[i] = task
	}
	return out
}

func cloneVersion(version TemplateVersion) TemplateVersion {
	version.Parameters = cloneParameterDeclarations(version.Parameters)
	version.Tasks = cloneTasks(version.Tasks)
	return version
}

func cloneOrder(order InstantiationOrder) InstantiationOrder {
	order.Parameters = cloneParameters(order.Parameters)
	return order
}

func cloneNodes(in []ProjectNode) []ProjectNode {
	out := make([]ProjectNode, len(in))
	for i, node := range in {
		node.DependsOn = append([]string(nil), node.DependsOn...)
		out[i] = node
	}
	return out
}

func cloneEdges(in []DependencyEdge) []DependencyEdge {
	return append([]DependencyEdge(nil), in...)
}

func cloneSnapshot(snapshot ProjectSnapshot) ProjectSnapshot {
	snapshot.Nodes = cloneNodes(snapshot.Nodes)
	snapshot.Edges = cloneEdges(snapshot.Edges)
	return snapshot
}

func parametersEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if other, ok := b[key]; !ok || other != value {
			return false
		}
	}
	return true
}

func (p *ProjectTemplateInstantiator) findVersionLocked(templateID string, version int) *TemplateVersion {
	record := p.templates[templateID]
	if record == nil {
		return nil
	}
	for i := range record.Versions {
		if record.Versions[i].Version == version {
			return &record.Versions[i]
		}
	}
	return nil
}

func findVersionIn(record *templateRecord, version int) *TemplateVersion {
	if record == nil {
		return nil
	}
	for i := range record.Versions {
		if record.Versions[i].Version == version {
			return &record.Versions[i]
		}
	}
	return nil
}

func (p *ProjectTemplateInstantiator) latestPublishedLocked(templateID string) *TemplateVersion {
	record := p.templates[templateID]
	if record == nil {
		return nil
	}
	var latest *TemplateVersion
	for i := range record.Versions {
		version := &record.Versions[i]
		if version.State == TemplatePublished && (latest == nil || version.Version > latest.Version) {
			latest = version
		}
	}
	return latest
}

// bindParameters builds the pinned snapshot from the declared parameters of
// the pinned version. Missing optional values fall back to their defaults and
// bindings that do not resolve to a declared parameter are treated as unbound.
func bindParameters(declared []TemplateParameter, input map[string]string) map[string]string {
	bound := make(map[string]string, len(declared))
	for _, parameter := range declared {
		if value, ok := input[parameter.Name]; ok && value != "" {
			bound[parameter.Name] = value
		} else {
			bound[parameter.Name] = parameter.Default
		}
	}
	return bound
}

func validateParameters(declared []TemplateParameter, bound map[string]string) error {
	for _, parameter := range declared {
		if parameter.Required && bound[parameter.Name] == "" {
			return ErrMissingParam
		}
	}
	return nil
}

// hasDependencyCycle reports whether the task dependency graph contains a
// cycle. Registration already guarantees every dependency points at a task of
// the same template.
func hasDependencyCycle(tasks []TemplateTask) bool {
	const (
		colorWhite = 0
		colorGray  = 1
		colorBlack = 2
	)
	adjacency := make(map[string][]string, len(tasks))
	for _, task := range tasks {
		adjacency[task.TaskKey] = append(adjacency[task.TaskKey], task.DependsOn...)
	}
	color := make(map[string]int, len(tasks))
	var visit func(string) bool
	visit = func(key string) bool {
		color[key] = colorGray
		for _, dependency := range adjacency[key] {
			switch color[dependency] {
			case colorGray:
				return true
			case colorWhite:
				if visit(dependency) {
					return true
				}
			}
		}
		color[key] = colorBlack
		return false
	}
	for _, task := range tasks {
		if color[task.TaskKey] == colorWhite && visit(task.TaskKey) {
			return true
		}
	}
	return false
}

// buildPlan materialises the complete node and edge lists for one expansion.
// Task nodes follow template registration order; a milestone node is emitted
// the first time that milestone appears; every declared dependency becomes one
// edge oriented from the prerequisite task to the dependent task.
func buildPlan(projectID string, tasks []TemplateTask) ([]ProjectNode, []DependencyEdge) {
	nodes := make([]ProjectNode, 0, len(tasks)*2)
	edges := make([]DependencyEdge, 0)
	milestoneSeen := make(map[string]struct{})

	for _, task := range tasks {
		nodes = append(nodes, ProjectNode{
			NodeID:    projectID + ":task:" + task.TaskKey,
			TaskKey:   task.TaskKey,
			Kind:      NodeTask,
			Title:     task.Title,
			Milestone: task.Milestone,
			DependsOn: append([]string(nil), task.DependsOn...),
		})
		if task.Milestone != "" {
			if _, seen := milestoneSeen[task.Milestone]; !seen {
				milestoneSeen[task.Milestone] = struct{}{}
				nodes = append(nodes, ProjectNode{
					NodeID:    projectID + ":milestone:" + task.Milestone,
					Kind:      NodeMilestone,
					Title:     task.Milestone,
					Milestone: task.Milestone,
				})
			}
		}
		for _, dependency := range task.DependsOn {
			edges = append(edges, DependencyEdge{
				EdgeID:   fmt.Sprintf("%s:edge:%d", projectID, len(edges)+1),
				FromTask: dependency,
				ToTask:   task.TaskKey,
			})
		}
	}
	return nodes, edges
}

// RegisterTemplate creates the next draft version of one project template.
func (p *ProjectTemplateInstantiator) RegisterTemplate(templateID string, parameters []TemplateParameter, tasks []TemplateTask) (TemplateVersion, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	if templateID == "" || len(tasks) == 0 {
		return TemplateVersion{}, ErrInvalidTemplate
	}

	parameterNames := make(map[string]struct{}, len(parameters))
	for _, parameter := range parameters {
		if _, duplicate := parameterNames[parameter.Name]; duplicate {
			return TemplateVersion{}, ErrInvalidTemplate
		}
		parameterNames[parameter.Name] = struct{}{}
	}

	taskKeys := make(map[string]struct{}, len(tasks))
	for _, task := range tasks {
		if _, duplicate := taskKeys[task.TaskKey]; duplicate {
			return TemplateVersion{}, ErrInvalidTemplate
		}
		taskKeys[task.TaskKey] = struct{}{}
	}

	for _, task := range tasks {
		for _, dependency := range task.DependsOn {
			if _, ok := taskKeys[dependency]; !ok {
				return TemplateVersion{}, ErrInvalidTemplate
			}
		}
	}

	record := p.templates[templateID]
	versionNumber := 1
	if record == nil {
		record = &templateRecord{ID: templateID}
		p.templates[templateID] = record
	} else {
		versionNumber = len(record.Versions) + 1
	}

	version := TemplateVersion{
		TemplateID: templateID,
		Version:    versionNumber,
		State:      TemplateDraft,
		Parameters: cloneParameterDeclarations(parameters),
		Tasks:      cloneTasks(tasks),
		CreatedAt:  p.clockLocked(),
	}
	record.Versions = append(record.Versions, cloneVersion(version))
	return cloneVersion(version), nil
}

// PublishTemplate moves one draft version to the published state.
func (p *ProjectTemplateInstantiator) PublishTemplate(templateID string, version int) (TemplateVersion, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	target := p.findVersionLocked(templateID, version)
	if target == nil {
		return TemplateVersion{}, ErrTemplateNotFound
	}
	if target.State != TemplateDraft {
		return TemplateVersion{}, ErrTemplateState
	}
	target.State = TemplatePublished
	return cloneVersion(*target), nil
}

// RetireTemplate moves one published version to the retired state.
func (p *ProjectTemplateInstantiator) RetireTemplate(templateID string, version int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	target := p.findVersionLocked(templateID, version)
	if target == nil {
		return ErrTemplateNotFound
	}
	if target.State != TemplatePublished {
		return ErrTemplateState
	}
	target.State = TemplateRetired
	return nil
}

// TemplateVersion returns one version of a template.
func (p *ProjectTemplateInstantiator) TemplateVersion(templateID string, version int) (TemplateVersion, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	target := p.findVersionLocked(templateID, version)
	if target == nil {
		return TemplateVersion{}, false
	}
	return cloneVersion(*target), true
}

// TemplateVersions lists every version of a template in registration order.
func (p *ProjectTemplateInstantiator) TemplateVersions(templateID string) []TemplateVersion {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	record := p.templates[templateID]
	if record == nil {
		return nil
	}
	versions := make([]TemplateVersion, 0, len(record.Versions))
	for _, version := range record.Versions {
		versions = append(versions, cloneVersion(version))
	}
	return versions
}

// SubmitOrder records an order key and pins the latest published template version.
func (p *ProjectTemplateInstantiator) SubmitOrder(orderKey, templateID string, parameters map[string]string) (InstantiationOrder, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	pinned := p.latestPublishedLocked(templateID)
	if pinned == nil {
		return InstantiationOrder{}, ErrTemplateNoPublish
	}
	snapshot := bindParameters(pinned.Parameters, parameters)

	if existing, ok := p.orders[orderKey]; ok {
		switch existing.Order.State {
		case OrderCommitted:
			// First success wins: every later submission for the same key
			// returns the original committed order and project.
			return cloneOrder(existing.Order), nil
		case OrderRolledBack:
			// A rolled-back key may start a brand new draft order.
		default:
			if existing.Order.TemplateID == templateID &&
				existing.Order.TemplateVersion == pinned.Version &&
				parametersEqual(existing.Order.Parameters, snapshot) {
				return cloneOrder(existing.Order), nil
			}
			return InstantiationOrder{}, ErrOrderConflict
		}
	}

	order := InstantiationOrder{
		OrderKey:        orderKey,
		TemplateID:      templateID,
		TemplateVersion: pinned.Version,
		State:           OrderDraft,
		Parameters:      snapshot,
		CreatedAt:       p.clockLocked(),
	}
	p.orders[orderKey] = &orderRecord{Order: order}
	return cloneOrder(order), nil
}

// ValidateOrder checks parameter binding, dependency cycles and the task limit.
func (p *ProjectTemplateInstantiator) ValidateOrder(orderKey string) (InstantiationOrder, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	record, ok := p.orders[orderKey]
	if !ok {
		return InstantiationOrder{}, ErrOrderNotFound
	}
	if record.Order.State == OrderCommitted || record.Order.State == OrderRolledBack {
		return cloneOrder(record.Order), ErrOrderState
	}

	version := p.findVersionLocked(record.Order.TemplateID, record.Order.TemplateVersion)
	if version == nil {
		return cloneOrder(record.Order), ErrTemplateNotFound
	}

	if err := validateParameters(version.Parameters, record.Order.Parameters); err != nil {
		record.Order.State = OrderDraft
		return cloneOrder(record.Order), err
	}
	if hasDependencyCycle(version.Tasks) {
		record.Order.State = OrderDraft
		return cloneOrder(record.Order), ErrDependencyCycle
	}
	if len(version.Tasks) > maxTasksPerOrder {
		record.Order.State = OrderDraft
		return cloneOrder(record.Order), ErrTaskLimit
	}

	record.Order.State = OrderValidated
	return cloneOrder(record.Order), nil
}

// ExpandOrder builds all nodes and edges and writes them through one store commit.
func (p *ProjectTemplateInstantiator) ExpandOrder(orderKey string, store ProjectStore) (InstantiationResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	record, ok := p.orders[orderKey]
	if !ok {
		return InstantiationResult{}, ErrOrderNotFound
	}
	if record.Order.State != OrderValidated {
		return InstantiationResult{}, ErrOrderState
	}

	version := p.findVersionLocked(record.Order.TemplateID, record.Order.TemplateVersion)
	if version == nil {
		return InstantiationResult{}, ErrTemplateNotFound
	}

	p.seq++
	projectID := fmt.Sprintf("proj-%s-%04d", p.clockLocked().Format("20060102T150405"), p.seq)
	nodes, edges := buildPlan(projectID, version.Tasks)
	plan := ProjectSnapshot{ProjectID: projectID, Nodes: nodes, Edges: edges}
	storeSnapshot := cloneSnapshot(plan)

	record.Order.State = OrderExpanding

	if err := store.Commit(storeSnapshot); err != nil {
		deleteErr := store.Delete(projectID)
		record.Order.State = OrderRolledBack
		record.Order.ProjectID = ""
		record.DeleteCalls = 1
		if deleteErr != nil {
			record.DeleteError = deleteErr.Error()
			record.CleanupNote = fmt.Sprintf("commit failed: %v; compensating delete of %s failed: %v", err, projectID, deleteErr)
		} else {
			record.CleanupNote = fmt.Sprintf("commit failed: %v; compensating delete of %s succeeded", err, projectID)
		}
		delete(p.projects, projectID)
		return InstantiationResult{}, err
	}

	p.projects[projectID] = &projectRecord{Snapshot: cloneSnapshot(plan)}
	record.Order.State = OrderCommitted
	record.Order.ProjectID = projectID

	return InstantiationResult{
		ProjectID: projectID,
		Nodes:     cloneNodes(nodes),
		Edges:     cloneEdges(edges),
		Order:     cloneOrder(record.Order),
	}, nil
}

// RollbackOrder discards an order that has not been committed.
func (p *ProjectTemplateInstantiator) RollbackOrder(orderKey string) (InstantiationOrder, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	record, ok := p.orders[orderKey]
	if !ok {
		return InstantiationOrder{}, ErrOrderNotFound
	}
	switch record.Order.State {
	case OrderCommitted:
		return cloneOrder(record.Order), ErrOrderCommitted
	case OrderRolledBack:
		return cloneOrder(record.Order), nil
	default:
		record.Order.State = OrderRolledBack
		record.Order.ProjectID = ""
		record.CleanupNote = "order rolled back before commit; no project nodes or edges were written"
		return cloneOrder(record.Order), nil
	}
}

// OrderState returns one instantiation order.
func (p *ProjectTemplateInstantiator) OrderState(orderKey string) (InstantiationOrder, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	record, ok := p.orders[orderKey]
	if !ok {
		return InstantiationOrder{}, false
	}
	return cloneOrder(record.Order), true
}

// ProjectNodes returns an independent copy of the nodes of a committed project.
func (p *ProjectTemplateInstantiator) ProjectNodes(projectID string) ([]ProjectNode, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	record, ok := p.projects[projectID]
	if !ok {
		return nil, ErrProjectNotFound
	}
	return cloneNodes(record.Snapshot.Nodes), nil
}

// Snapshot serialises template versions, orders and instantiated projects.
func (p *ProjectTemplateInstantiator) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	env := snapshotFile{
		Magic:  snapshotMagic,
		Format: snapshotFormatVersion,
		Seq:    p.seq,
	}

	templateIDs := make([]string, 0, len(p.templates))
	for templateID := range p.templates {
		templateIDs = append(templateIDs, templateID)
	}
	sort.Strings(templateIDs)
	for _, templateID := range templateIDs {
		record := p.templates[templateID]
		for _, version := range record.Versions {
			env.Templates = append(env.Templates, cloneVersion(version))
		}
	}

	orderKeys := make([]string, 0, len(p.orders))
	for orderKey := range p.orders {
		orderKeys = append(orderKeys, orderKey)
	}
	sort.Strings(orderKeys)
	for _, orderKey := range orderKeys {
		record := p.orders[orderKey]
		env.Orders = append(env.Orders, snapshotOrder{
			Order:       cloneOrder(record.Order),
			CleanupNote: record.CleanupNote,
			DeleteCalls: record.DeleteCalls,
			DeleteError: record.DeleteError,
		})
	}

	projectIDs := make([]string, 0, len(p.projects))
	for projectID := range p.projects {
		projectIDs = append(projectIDs, projectID)
	}
	sort.Strings(projectIDs)
	for _, projectID := range projectIDs {
		env.Projects = append(env.Projects, cloneSnapshot(p.projects[projectID].Snapshot))
	}

	return json.MarshalIndent(env, "", "  ")
}

// Restore replaces the instantiator content with a snapshot payload.
// The payload is fully decoded and validated before any live state is touched.
func (p *ProjectTemplateInstantiator) Restore(data []byte) error {
	var env snapshotFile
	if err := json.Unmarshal(data, &env); err != nil {
		return ErrBadSnapshot
	}
	if env.Magic != snapshotMagic || env.Format != snapshotFormatVersion {
		return ErrBadSnapshot
	}

	templates := make(map[string]*templateRecord)
	for _, version := range env.Templates {
		if version.TemplateID == "" || version.Version < 1 {
			return ErrBadSnapshot
		}
		if version.State != TemplateDraft && version.State != TemplatePublished && version.State != TemplateRetired {
			return ErrBadSnapshot
		}
		record := templates[version.TemplateID]
		if record == nil {
			record = &templateRecord{ID: version.TemplateID}
			templates[version.TemplateID] = record
		}
		record.Versions = append(record.Versions, cloneVersion(version))
	}
	for _, record := range templates {
		sort.Slice(record.Versions, func(i, j int) bool {
			return record.Versions[i].Version < record.Versions[j].Version
		})
		seenVersions := make(map[int]struct{}, len(record.Versions))
		for _, version := range record.Versions {
			if _, duplicate := seenVersions[version.Version]; duplicate {
				return ErrBadSnapshot
			}
			seenVersions[version.Version] = struct{}{}
		}
	}

	orders := make(map[string]*orderRecord)
	for _, item := range env.Orders {
		order := item.Order
		if order.OrderKey == "" {
			return ErrBadSnapshot
		}
		if order.Parameters == nil {
			order.Parameters = make(map[string]string)
		}
		switch order.State {
		case OrderDraft, OrderValidated, OrderExpanding, OrderCommitted, OrderRolledBack:
		default:
			return ErrBadSnapshot
		}
		if findVersionIn(templates[order.TemplateID], order.TemplateVersion) == nil {
			return ErrBadSnapshot
		}
		if order.State == OrderCommitted && order.ProjectID == "" {
			return ErrBadSnapshot
		}
		orders[order.OrderKey] = &orderRecord{
			Order:       order,
			CleanupNote: item.CleanupNote,
			DeleteCalls: item.DeleteCalls,
			DeleteError: item.DeleteError,
		}
	}

	projects := make(map[string]*projectRecord)
	for _, snapshot := range env.Projects {
		if snapshot.ProjectID == "" {
			return ErrBadSnapshot
		}
		projects[snapshot.ProjectID] = &projectRecord{Snapshot: cloneSnapshot(snapshot)}
	}
	for _, record := range orders {
		if record.Order.State == OrderCommitted {
			if _, ok := projects[record.Order.ProjectID]; !ok {
				return ErrBadSnapshot
			}
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.templates = templates
	p.orders = orders
	p.projects = projects
	p.seq = env.Seq
	return nil
}
