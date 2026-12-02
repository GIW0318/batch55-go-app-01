// Package task contains the support ticket dependency contract.
package task

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TicketID identifies a support ticket.
type TicketID string

// TicketState describes where a ticket sits in the handling lifecycle.
type TicketState string

const (
	TicketOpen       TicketState = "open"
	TicketBlocked    TicketState = "blocked"
	TicketReady      TicketState = "ready"
	TicketInProgress TicketState = "in_progress"
	TicketResolved   TicketState = "resolved"
)

// DependencyState describes the lifecycle of one dependency edge.
type DependencyState string

const (
	DependencyPending   DependencyState = "pending"
	DependencyActive    DependencyState = "active"
	DependencyReleased  DependencyState = "released"
	DependencyCancelled DependencyState = "cancelled"
)

// Errors returned by the dependency module.
var (
	ErrNotImplemented      = errors.New("support ticket dependency: not implemented")
	ErrTicketExists        = errors.New("support ticket dependency: ticket already registered")
	ErrUnknownTicket       = errors.New("support ticket dependency: unknown ticket")
	ErrUnknownDependency   = errors.New("support ticket dependency: unknown dependency")
	ErrSelfDependency      = errors.New("support ticket dependency: ticket cannot block itself")
	ErrDuplicateDependency = errors.New("support ticket dependency: duplicate dependency")
	ErrBidirectional       = errors.New("support ticket dependency: reverse dependency already declared")
	ErrCycle               = errors.New("support ticket dependency: dependency cycle")
	ErrDepthExceeded       = errors.New("support ticket dependency: dependency depth exceeded")
	ErrEdgeLimitExceeded   = errors.New("support ticket dependency: dependency edge limit exceeded")
	ErrNoDependencies      = errors.New("support ticket dependency: no pending dependencies")
	ErrStillBlocked        = errors.New("support ticket dependency: ticket still has an active upstream")
	ErrDependencyNotActive = errors.New("support ticket dependency: dependency is not active")
	ErrInvalidTransition   = errors.New("support ticket dependency: invalid ticket transition")
)

const (
	// defaultMaxEdgesPerTicket is the hard cap on edges leaving one ticket.
	defaultMaxEdgesPerTicket = 32
	// defaultMaxDepth is the hard cap on dependency chain layers (tickets).
	defaultMaxDepth = 8
	// dependencyIDPrefix prefixes generated dependency identifiers.
	dependencyIDPrefix = "dep-"
)

// Dependency is one directed edge from a blocked ticket to its upstream.
type Dependency struct {
	ID        string
	BlockedID TicketID
	BlockerID TicketID
	State     DependencyState
	Reason    string
}

// PauseRecord is the pause reason submitted to the SLA timing module.
type PauseRecord struct {
	TicketID TicketID
	Reason   string
	At       time.Time
}

// Snapshot is the restorable view of the dependency graph and ticket states.
type Snapshot struct {
	Tickets      map[TicketID]TicketState
	Dependencies []Dependency
	Queue        []TicketID
	Pauses       []PauseRecord
}

// pairKey is the ordered identity of one directed dependency edge.
type pairKey struct {
	blocked TicketID
	blocker TicketID
}

// ticketRecord holds the mutable per-ticket lifecycle data.
type ticketRecord struct {
	state    TicketState
	assignee string
}

// SupportTicketDependency owns ticket dependency edges, blocking and wake-up.
//
// The dependency graph is the single source of truth: every relationship is
// stored as one directed edge (blocked -> blocker) with its own lifecycle
// state. Ticket states, the processing queue, assessment flags and pause
// reasons are derived from or explicitly transitioned alongside that graph.
// A single mutex serializes every write (and read), so concurrent
// declarations of the same pair commit exactly one edge.
type SupportTicketDependency struct {
	mu sync.Mutex

	initialized bool

	tickets map[TicketID]*ticketRecord

	// deps stores every dependency record by ID.
	deps map[string]*Dependency
	// depOrder keeps dependency IDs in commit order.
	depOrder []string
	// depSeq backs generated dependency IDs.
	depSeq int

	// adjacency is the graph topology: blocked ticket -> ordered blockers.
	adjacency map[TicketID][]TicketID
	// pairToDep maps an ordered endpoint pair to its dependency ID.
	pairToDep map[pairKey]string

	// queue is the processing queue in enqueue order; queued mirrors its
	// membership so a ready ticket is enqueued at most once.
	queue  []TicketID
	queued map[TicketID]struct{}

	// pauseLog keeps every submitted pause reason in submission order;
	// pausesByTicket is the per-ticket view. Only reasons are kept here;
	// pause start/end intervals belong to the SLA timing module.
	pauseLog       []PauseRecord
	pausesByTicket map[TicketID][]PauseRecord
	assessment     map[TicketID]bool

	maxEdgesPerTicket int
	maxDepth          int
}

// NewSupportTicketDependency creates an empty dependency service with the
// default limits (32 edges per ticket, 8 graph layers).
func NewSupportTicketDependency() *SupportTicketDependency {
	s := &SupportTicketDependency{}
	s.initLocked()
	return s
}

// initLocked lazily initializes the maps and default limits. It is safe to
// call on a zero-value SupportTicketDependency as well as on a constructed one.
func (s *SupportTicketDependency) initLocked() {
	if s.initialized {
		return
	}
	s.initialized = true
	s.tickets = make(map[TicketID]*ticketRecord)
	s.deps = make(map[string]*Dependency)
	s.adjacency = make(map[TicketID][]TicketID)
	s.pairToDep = make(map[pairKey]string)
	s.queued = make(map[TicketID]struct{})
	s.pausesByTicket = make(map[TicketID][]PauseRecord)
	s.assessment = make(map[TicketID]bool)
	s.maxEdgesPerTicket = defaultMaxEdgesPerTicket
	s.maxDepth = defaultMaxDepth
}

// RegisterTicket makes a ticket known to the dependency graph. A freshly
// registered ticket starts in the open state and is not yet in the queue.
func (s *SupportTicketDependency) RegisterTicket(id TicketID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()
	if _, exists := s.tickets[id]; exists {
		return ErrTicketExists
	}
	s.tickets[id] = &ticketRecord{state: TicketOpen}
	return nil
}

// Declare records that blocked waits for blocker. Exactly one directed edge
// (blocked -> blocker) is written; the new edge starts in the pending state.
func (s *SupportTicketDependency) Declare(blocked, blocker TicketID, reason string) (*Dependency, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	if err := s.validateDeclarationLocked(blocked, blocker); err != nil {
		return nil, err
	}

	s.depSeq++
	record := &Dependency{
		ID:        fmt.Sprintf("%s%d", dependencyIDPrefix, s.depSeq),
		BlockedID: blocked,
		BlockerID: blocker,
		State:     DependencyPending,
		Reason:    reason,
	}
	s.deps[record.ID] = record
	s.depOrder = append(s.depOrder, record.ID)
	s.adjacency[blocked] = append(s.adjacency[blocked], blocker)
	s.pairToDep[pairKey{blocked: blocked, blocker: blocker}] = record.ID

	created := *record
	return &created, nil
}

// Validate runs the same acceptance checks as Declare without writing any
// state. The check and the eventual Declare commit happen under the same
// lock, so a passing pre-check cannot be invalidated by a partial write.
func (s *SupportTicketDependency) Validate(blocked, blocker TicketID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()
	return s.validateDeclarationLocked(blocked, blocker)
}

// validateDeclarationLocked is the single decision path shared by Validate
// and Declare. The caller must hold s.mu.
func (s *SupportTicketDependency) validateDeclarationLocked(blocked, blocker TicketID) error {
	if _, ok := s.tickets[blocked]; !ok {
		return ErrUnknownTicket
	}
	if _, ok := s.tickets[blocker]; !ok {
		return ErrUnknownTicket
	}
	if blocked == blocker {
		return ErrSelfDependency
	}
	if depID, exists := s.pairToDep[pairKey{blocked: blocked, blocker: blocker}]; exists && depID != "" {
		return ErrDuplicateDependency
	}

	// Adding blocked -> blocker closes a cycle exactly when the blocker can
	// already reach the blocked ticket through committed edges.
	if s.reachesLocked(blocker, blocked) {
		if _, reverse := s.pairToDep[pairKey{blocked: blocker, blocker: blocked}]; reverse {
			// A direct mutual pair is both a bidirectional declaration and a
			// two-node cycle; expose both sentinels to callers.
			return errors.Join(ErrBidirectional, ErrCycle)
		}
		return ErrCycle
	}

	// Hard per-ticket edge cap, counted on the graph adjacency.
	if len(s.adjacency[blocked]) >= s.maxEdgesPerTicket {
		return ErrEdgeLimitExceeded
	}

	// Hard graph-depth cap, measured in chain layers (tickets) on the
	// candidate graph that would result from adding this edge.
	candidate := make(map[TicketID][]TicketID, len(s.adjacency)+1)
	for ticket, blockers := range s.adjacency {
		candidate[ticket] = append([]TicketID(nil), blockers...)
	}
	candidate[blocked] = append(candidate[blocked], blocker)
	if longestChainLayers(candidate) > s.maxDepth {
		return ErrDepthExceeded
	}

	return nil
}

// reachesLocked reports whether there is a directed path from src to dst
// following committed edges (blocked -> blocker). The caller must hold s.mu.
func (s *SupportTicketDependency) reachesLocked(src, dst TicketID) bool {
	if src == dst {
		return true
	}
	visited := make(map[TicketID]bool)
	stack := []TicketID{src}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if current == dst {
			return true
		}
		if visited[current] {
			continue
		}
		visited[current] = true
		for _, next := range s.adjacency[current] {
			if !visited[next] {
				stack = append(stack, next)
			}
		}
	}
	return false
}

// longestChainLayers returns the longest dependency chain in the graph,
// counted in tickets (layers). The committed graph is acyclic because every
// declaration is cycle-checked before commit.
func longestChainLayers(graph map[TicketID][]TicketID) int {
	memo := make(map[TicketID]int)
	var longestFrom func(TicketID) int
	longestFrom = func(id TicketID) int {
		if depth, ok := memo[id]; ok {
			return depth
		}
		best := 0
		for _, next := range graph[id] {
			if depth := longestFrom(next); depth > best {
				best = depth
			}
		}
		memo[id] = best + 1
		return memo[id]
	}
	best := 0
	for id := range graph {
		if depth := longestFrom(id); depth > best {
			best = depth
		}
	}
	return best
}

// Block activates every pending dependency of id, moves the ticket to
// blocked and removes it from the processing queue. Exactly one pause reason
// is submitted for this blocking action; reasons are append-only so a
// repeated block never overwrites the first reason.
func (s *SupportTicketDependency) Block(id TicketID, reason string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	info, ok := s.tickets[id]
	if !ok {
		return ErrUnknownTicket
	}

	var pending []*Dependency
	for _, depID := range s.depOrder {
		dep := s.deps[depID]
		if dep.BlockedID == id && dep.State == DependencyPending {
			pending = append(pending, dep)
		}
	}
	if len(pending) == 0 {
		return ErrNoDependencies
	}

	for _, dep := range pending {
		dep.State = DependencyActive
	}
	info.state = TicketBlocked
	s.removeFromQueueLocked(id)

	record := PauseRecord{TicketID: id, Reason: reason, At: at}
	s.pauseLog = append(s.pauseLog, record)
	s.pausesByTicket[id] = append(s.pausesByTicket[id], record)
	return nil
}

// Release terminates one active dependency and applies the last-active-
// upstream rule to its blocked ticket. It returns the direct successor that
// became ready, or an empty slice when the ticket still has other active
// upstreams. Transitive successors are never touched.
func (s *SupportTicketDependency) Release(dependencyID string, at time.Time) ([]TicketID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	dep := s.deps[dependencyID]
	if dep == nil {
		return []TicketID{}, ErrUnknownDependency
	}
	if dep.State != DependencyActive {
		return []TicketID{}, ErrDependencyNotActive
	}

	// The release timestamp is accounted by the SLA timing module; this module
	// intentionally stores no pause start/end interval.
	_ = at
	dep.State = DependencyReleased

	woken := []TicketID{}
	if s.settleBlockedTicketLocked(dep.BlockedID) {
		woken = append(woken, dep.BlockedID)
	}
	return woken, nil
}

// Wake admits a ticket without active upstreams into the processing queue.
// A ticket that is already queued or already past the open/blocked stage is
// a repeated wake and is rejected. The independent-assessment flag is never
// cleared by Wake.
func (s *SupportTicketDependency) Wake(id TicketID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	info, ok := s.tickets[id]
	if !ok {
		return ErrUnknownTicket
	}
	if len(s.activeUpstreamsLocked(id)) > 0 {
		return ErrStillBlocked
	}
	if _, queued := s.queued[id]; queued {
		return ErrInvalidTransition
	}
	switch info.state {
	case TicketOpen, TicketBlocked:
		// The ticket is not yet in the processing queue and has no active
		// upstream, so waking it is a valid transition.
	default:
		return ErrInvalidTransition
	}

	info.state = TicketReady
	s.enqueueLocked(id)
	return nil
}

// CancelUpstream cancels every active dependency pointing at the cancelled
// upstream ticket. Direct successors that lose their last active upstream
// move to ready, are enqueued and flagged for independent assessment; they
// are never resolved automatically.
func (s *SupportTicketDependency) CancelUpstream(id TicketID, at time.Time) ([]TicketID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	if _, ok := s.tickets[id]; !ok {
		return []TicketID{}, ErrUnknownTicket
	}
	_ = at

	var affected []*Dependency
	for _, depID := range s.depOrder {
		dep := s.deps[depID]
		if dep.BlockerID == id && dep.State == DependencyActive {
			affected = append(affected, dep)
		}
	}

	for _, dep := range affected {
		dep.State = DependencyCancelled
	}

	woken := []TicketID{}
	for _, dep := range affected {
		blocked := dep.BlockedID
		if s.settleBlockedTicketLocked(blocked) {
			// Cancellation-driven readiness requires independent evaluation
			// and the marker survives later Wake calls until the ticket is
			// actually handled.
			s.assessment[blocked] = true
			woken = append(woken, blocked)
		}
	}
	return woken, nil
}

// Resolve marks a predecessor ticket resolved and releases every active
// dependency that points at it. Each affected direct successor is woken only
// when it has no other active upstream; transitive successors stay waiting.
func (s *SupportTicketDependency) Resolve(id TicketID, at time.Time) ([]TicketID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	info, ok := s.tickets[id]
	if !ok {
		return []TicketID{}, ErrUnknownTicket
	}
	_ = at

	var affected []*Dependency
	for _, depID := range s.depOrder {
		dep := s.deps[depID]
		if dep.BlockerID == id && dep.State == DependencyActive {
			affected = append(affected, dep)
		}
	}

	info.state = TicketResolved
	s.removeFromQueueLocked(id)
	delete(s.assessment, id)

	for _, dep := range affected {
		dep.State = DependencyReleased
	}

	woken := []TicketID{}
	for _, dep := range affected {
		if s.settleBlockedTicketLocked(dep.BlockedID) {
			woken = append(woken, dep.BlockedID)
		}
	}
	return woken, nil
}

// Start moves a ready ticket into handling. It clears the independent
// assessment marker because the ticket is now being processed.
func (s *SupportTicketDependency) Start(id TicketID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	info, ok := s.tickets[id]
	if !ok {
		return ErrUnknownTicket
	}
	if info.state != TicketReady {
		return ErrInvalidTransition
	}
	info.state = TicketInProgress
	s.removeFromQueueLocked(id)
	delete(s.assessment, id)
	return nil
}

// Reassign changes the handler of a ticket. Dependency ownership always stays
// with the original predecessor endpoint; reassignment never rewrites edges.
func (s *SupportTicketDependency) Reassign(id TicketID, assignee string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	info, ok := s.tickets[id]
	if !ok {
		return ErrUnknownTicket
	}
	info.assignee = assignee
	return nil
}

// TicketState reports the current state of one ticket.
func (s *SupportTicketDependency) TicketState(id TicketID) (TicketState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	info, ok := s.tickets[id]
	if !ok {
		return "", ErrUnknownTicket
	}
	return info.state, nil
}

// Dependency reports one dependency edge by identifier as a value copy.
func (s *SupportTicketDependency) Dependency(id string) (Dependency, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	dep, ok := s.deps[id]
	if !ok {
		return Dependency{}, ErrUnknownDependency
	}
	return *dep, nil
}

// Queue returns the ready tickets in processing (enqueue) order as a copy.
func (s *SupportTicketDependency) Queue() []TicketID {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()
	return append([]TicketID(nil), s.queue...)
}

// Graph returns the dependency adjacency: blocked ticket to ordered blockers.
// The returned map and slices are copies; the graph inside the service remains
// the single source of truth.
func (s *SupportTicketDependency) Graph() map[TicketID][]TicketID {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	graph := make(map[TicketID][]TicketID, len(s.adjacency))
	for blocked, blockers := range s.adjacency {
		graph[blocked] = append([]TicketID(nil), blockers...)
	}
	return graph
}

// ActiveUpstreams lists the blockers whose dependencies still hold id in
// the blocked state, in declaration order.
func (s *SupportTicketDependency) ActiveUpstreams(id TicketID) []TicketID {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()
	return s.activeUpstreamsLocked(id)
}

// AssessmentRequired reports whether the ticket must be independently
// evaluated after an upstream cancellation.
func (s *SupportTicketDependency) AssessmentRequired(id TicketID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()
	return s.assessment[id]
}

// SetLimits configures the hard per-ticket edge cap and graph depth cap.
// New values take effect immediately for subsequent declarations; existing
// edges are not rewritten or rejected.
func (s *SupportTicketDependency) SetLimits(maxEdgesPerTicket, maxDepth int) error {
	if maxEdgesPerTicket < 0 || maxDepth < 0 {
		return errors.New("support ticket dependency: limits must be non-negative")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()
	s.maxEdgesPerTicket = maxEdgesPerTicket
	s.maxDepth = maxDepth
	return nil
}

// PauseRecords returns the pause reasons submitted for a ticket in submission
// order as a copy.
func (s *SupportTicketDependency) PauseRecords(id TicketID) []PauseRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	records := s.pausesByTicket[id]
	if len(records) == 0 {
		return nil
	}
	return append([]PauseRecord(nil), records...)
}

// Snapshot captures the graph dependencies, ticket states, queue order and
// pause reasons. All returned containers are independent copies.
func (s *SupportTicketDependency) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	snapshot := Snapshot{
		Tickets:      make(map[TicketID]TicketState, len(s.tickets)),
		Dependencies: make([]Dependency, 0, len(s.depOrder)),
		Queue:        append([]TicketID(nil), s.queue...),
		Pauses:       append([]PauseRecord(nil), s.pauseLog...),
	}
	for id, info := range s.tickets {
		snapshot.Tickets[id] = info.state
	}
	for _, depID := range s.depOrder {
		snapshot.Dependencies = append(snapshot.Dependencies, *s.deps[depID])
	}
	return snapshot
}

// Restore replaces the current state with a previously captured snapshot,
// rebuilding the graph topology, ticket states, queue and pause reasons.
// Limit configuration is operational and is left unchanged.
func (s *SupportTicketDependency) Restore(snapshot Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	tickets := make(map[TicketID]*ticketRecord, len(snapshot.Tickets))
	for id, state := range snapshot.Tickets {
		tickets[id] = &ticketRecord{state: state}
	}

	deps := make(map[string]*Dependency, len(snapshot.Dependencies))
	depOrder := make([]string, 0, len(snapshot.Dependencies))
	adjacency := make(map[TicketID][]TicketID)
	pairToDep := make(map[pairKey]string)
	depSeq := s.depSeq

	for _, stored := range snapshot.Dependencies {
		record := stored
		if record.ID == "" {
			depSeq++
			record.ID = fmt.Sprintf("%s%d", dependencyIDPrefix, depSeq)
		} else if number, ok := parseDependencySequence(record.ID); ok && number > depSeq {
			depSeq = number
		}
		deps[record.ID] = &record
		depOrder = append(depOrder, record.ID)
		adjacency[record.BlockedID] = append(adjacency[record.BlockedID], record.BlockerID)
		pairToDep[pairKey{blocked: record.BlockedID, blocker: record.BlockerID}] = record.ID
	}

	queue := append([]TicketID(nil), snapshot.Queue...)
	queued := make(map[TicketID]struct{}, len(queue))
	for _, id := range queue {
		queued[id] = struct{}{}
	}

	pauseLog := append([]PauseRecord(nil), snapshot.Pauses...)
	pausesByTicket := make(map[TicketID][]PauseRecord)
	for _, record := range pauseLog {
		pausesByTicket[record.TicketID] = append(pausesByTicket[record.TicketID], record)
	}

	s.tickets = tickets
	s.deps = deps
	s.depOrder = depOrder
	s.depSeq = depSeq
	s.adjacency = adjacency
	s.pairToDep = pairToDep
	s.queue = queue
	s.queued = queued
	s.pauseLog = pauseLog
	s.pausesByTicket = pausesByTicket
	s.assessment = make(map[TicketID]bool)
	return nil
}

// activeUpstreamsLocked returns the active blocker IDs of id in declaration
// order. The caller must hold s.mu.
func (s *SupportTicketDependency) activeUpstreamsLocked(id TicketID) []TicketID {
	upstreams := make([]TicketID, 0)
	for _, blocker := range s.adjacency[id] {
		depID := s.pairToDep[pairKey{blocked: id, blocker: blocker}]
		if dep := s.deps[depID]; dep != nil && dep.State == DependencyActive {
			upstreams = append(upstreams, blocker)
		}
	}
	return upstreams
}

// enqueueLocked appends id to the queue once. The caller must hold s.mu.
func (s *SupportTicketDependency) enqueueLocked(id TicketID) {
	if _, exists := s.queued[id]; exists {
		return
	}
	s.queued[id] = struct{}{}
	s.queue = append(s.queue, id)
}

// removeFromQueueLocked drops id from the queue while preserving order.
// The caller must hold s.mu.
func (s *SupportTicketDependency) removeFromQueueLocked(id TicketID) {
	filtered := make([]TicketID, 0, len(s.queue))
	for _, queuedID := range s.queue {
		if queuedID != id {
			filtered = append(filtered, queuedID)
		}
	}
	s.queue = filtered
	delete(s.queued, id)
}

// settleBlockedTicketLocked applies the last-active-upstream rule after one
// edge of id changed state. It returns true when id became ready and was
// enqueued; otherwise the ticket stays blocked and out of the queue.
// The caller must hold s.mu.
func (s *SupportTicketDependency) settleBlockedTicketLocked(id TicketID) bool {
	if len(s.activeUpstreamsLocked(id)) > 0 {
		if info := s.tickets[id]; info != nil {
			info.state = TicketBlocked
		}
		s.removeFromQueueLocked(id)
		return false
	}
	if info := s.tickets[id]; info != nil {
		info.state = TicketReady
	}
	s.enqueueLocked(id)
	return true
}

// parseDependencySequence extracts the numeric suffix of a generated ID.
func parseDependencySequence(id string) (int, bool) {
	if !strings.HasPrefix(id, dependencyIDPrefix) {
		return 0, false
	}
	number, err := strconv.Atoi(strings.TrimPrefix(id, dependencyIDPrefix))
	if err != nil || number < 0 {
		return 0, false
	}
	return number, true
}
