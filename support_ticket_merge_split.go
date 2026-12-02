package task

import (
	"errors"
	"sort"
	"sync"
)

// Limits for one merge case and one split operation.
const (
	MaxMergeMembers  = 20
	MaxSplitMessages = 200
)

var (
	ErrTicketNotFound    = errors.New("support: ticket not found")
	ErrTicketReadOnly    = errors.New("support: ticket is read-only")
	ErrMergeCaseNotFound = errors.New("support: merge case not found")
	ErrSurvivorRequired  = errors.New("support: survivor not selected")
	ErrSurvivorLocked    = errors.New("support: survivor already selected")
	ErrMemberNotInCase   = errors.New("support: ticket is not a member of the merge case")
	ErrMergeLimit        = errors.New("support: merge member limit exceeded")
	ErrMergeIrreversible = errors.New("support: merged ticket cannot enter another merge case")
	ErrSplitNotFound     = errors.New("support: split draft not found")
	ErrCutpointInvalid   = errors.New("support: cutpoint outside the message range")
	ErrSplitLimit        = errors.New("support: split message limit exceeded")
	ErrSplitChildRejoin  = errors.New("support: split child cannot rejoin its source ticket")

	ErrMergeMemberCount     = ErrMergeLimit
	ErrDuplicateMergeMember = errors.New("support: duplicate merge member")
	ErrTicketInOpenMerge    = errors.New("support: ticket is already in another open merge case; resolve that case first")
	ErrMergeCaseExists      = errors.New("support: merge case already exists")
	ErrTicketExists         = errors.New("support: ticket already exists")
	ErrSplitExists          = errors.New("support: split draft already exists")
	ErrSplitLocked          = errors.New("support: split has already been executed")
	ErrCutpointRequired     = ErrCutpointInvalid
	ErrInvalidSeconds       = errors.New("support: seconds must not be negative")

	// Aliases retained for callers that use the shorter spellings.
	ErrDuplicateMember     = ErrDuplicateMergeMember
	ErrMergeMemberConflict = ErrTicketInOpenMerge
	ErrTicketAlreadyExists = ErrTicketExists
	ErrSplitDraftExists    = ErrSplitExists
	ErrNoCutpoint          = ErrCutpointRequired
	ErrInvalidCutpoint     = ErrCutpointInvalid
)

// Message is one customer-visible message carried by a ticket. SourceTicketID
// keeps the ticket that originally received the message across merges.
type Message struct {
	Seq            int
	TicketID       string
	SourceTicketID string
	Body           string
	ReceivedAt     int64
	ReadOnly       bool
}

// SLARecord is the SLA ledger of one ticket. Frozen records belong to tickets
// that were folded into a master ticket and are kept read-only.
type SLARecord struct {
	TicketID         string
	TotalSeconds     int64
	RemainingSeconds int64
	Frozen           bool
	OwnerTicketID    string
}

// Ticket is the business view of a support ticket.
type Ticket struct {
	ID        string
	Subject   string
	Status    string
	ReadOnly  bool
	LineageID string
	OpenedAt  int64
	SLA       SLARecord
}

// MergeCase groups tickets that are being folded into one master ticket.
type MergeCase struct {
	ID         string
	MemberIDs  []string
	SurvivorID string
	MasterID   string
	Status     string
	LineageID  string
}

// SplitDraft carries the cutpoint selected before a split is executed.
type SplitDraft struct {
	ID       string
	MasterID string
	ChildID  string
	Cutpoint int
	Status   string
}

// LineageNode is one step in the ticket lineage tree.
type LineageNode struct {
	TicketID   string
	ParentID   string
	Generation int
	Relation   string
}

type ticketState struct {
	ticket      Ticket
	messages    []*Message
	lineage     LineageNode
	rootID      string
	mergeLocked bool
}

type mergeState struct {
	data MergeCase
}

type splitState struct {
	data     SplitDraft
	ready    bool
	executed bool
}

// SupportTicketMergeSplit owns tickets, merge cases, split drafts and lineage.
type SupportTicketMergeSplit struct {
	mu sync.Mutex

	nextSeq             int
	tickets             map[string]*ticketState
	mergeCases          map[string]*mergeState
	splitDrafts         map[string]*splitState
	activeMergeByTicket map[string]string
}

// NewSupportTicketMergeSplit creates an empty merge and split service.
func NewSupportTicketMergeSplit() *SupportTicketMergeSplit {
	s := &SupportTicketMergeSplit{}
	s.initLocked()
	return s
}

func (s *SupportTicketMergeSplit) initLocked() {
	if s.tickets == nil {
		s.tickets = make(map[string]*ticketState)
	}
	if s.mergeCases == nil {
		s.mergeCases = make(map[string]*mergeState)
	}
	if s.splitDrafts == nil {
		s.splitDrafts = make(map[string]*splitState)
	}
	if s.activeMergeByTicket == nil {
		s.activeMergeByTicket = make(map[string]string)
	}
}

// OpenTicket creates an open ticket with a writable SLA ledger.
func (s *SupportTicketMergeSplit) OpenTicket(id, subject string, openedAt, slaSeconds int64) (*Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	if slaSeconds < 0 {
		return nil, ErrInvalidSeconds
	}
	if _, ok := s.tickets[id]; ok {
		return nil, ErrTicketExists
	}

	ticket := Ticket{
		ID:        id,
		Subject:   subject,
		Status:    "open",
		ReadOnly:  false,
		LineageID: id,
		OpenedAt:  openedAt,
		SLA: SLARecord{
			TicketID:         id,
			TotalSeconds:     slaSeconds,
			RemainingSeconds: slaSeconds,
			Frozen:           false,
			OwnerTicketID:    id,
		},
	}
	s.tickets[id] = &ticketState{
		ticket: ticket,
		lineage: LineageNode{
			TicketID:   id,
			Generation: 1,
			Relation:   "root",
		},
		rootID: id,
	}
	return cloneTicket(&ticket), nil
}

// AppendMessage adds a message and returns its global sequence number.
func (s *SupportTicketMergeSplit) AppendMessage(ticketID, body string, receivedAt int64) (*Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	state, ok := s.tickets[ticketID]
	if !ok {
		return nil, ErrTicketNotFound
	}
	if state.ticket.ReadOnly || state.ticket.Status == "merged" {
		return nil, ErrTicketReadOnly
	}

	s.nextSeq++
	message := &Message{
		Seq:            s.nextSeq,
		TicketID:       ticketID,
		SourceTicketID: ticketID,
		Body:           body,
		ReceivedAt:     receivedAt,
		ReadOnly:       false,
	}
	state.messages = append(state.messages, message)
	return cloneMessage(message), nil
}

// OpenMerge opens a merge case over the given member tickets.
func (s *SupportTicketMergeSplit) OpenMerge(caseID string, memberIDs []string) (*MergeCase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	if existing, ok := s.mergeCases[caseID]; ok {
		if sameStrings(existing.data.MemberIDs, memberIDs) {
			return cloneMergeCase(&existing.data), nil
		}
		return nil, ErrMergeCaseExists
	}
	if len(memberIDs) < 2 {
		return nil, ErrMergeMemberCount
	}
	if len(memberIDs) > MaxMergeMembers {
		return nil, ErrMergeLimit
	}

	members := make(map[string]bool, len(memberIDs))
	for _, id := range memberIDs {
		if members[id] {
			return nil, ErrDuplicateMergeMember
		}
		members[id] = true
	}

	for _, id := range memberIDs {
		state, ok := s.tickets[id]
		if !ok {
			return nil, ErrTicketNotFound
		}
		if state.mergeLocked || state.ticket.ReadOnly || state.ticket.Status == "merged" {
			return nil, ErrMergeIrreversible
		}
		if state.ticket.Status != "open" && state.ticket.Status != "master" {
			return nil, ErrTicketReadOnly
		}
		if active := s.activeMergeByTicket[id]; active != "" {
			return nil, ErrTicketInOpenMerge
		}
	}

	if err := s.validateNoSplitRejoinLocked(memberIDs); err != nil {
		return nil, err
	}

	lineageID := s.tickets[memberIDs[0]].ticket.LineageID
	mc := MergeCase{
		ID:        caseID,
		MemberIDs: append([]string(nil), memberIDs...),
		Status:    "open",
		LineageID: lineageID,
	}
	s.mergeCases[caseID] = &mergeState{data: mc}
	for _, id := range memberIDs {
		s.activeMergeByTicket[id] = caseID
	}
	return cloneMergeCase(&mc), nil
}

func (s *SupportTicketMergeSplit) validateNoSplitRejoinLocked(memberIDs []string) error {
	for i, id := range memberIDs {
		if !s.lineageHasSplitLocked(id) {
			continue
		}
		root := s.tickets[id].rootID
		for j, otherID := range memberIDs {
			if i == j {
				continue
			}
			if s.tickets[otherID].rootID == root {
				return ErrSplitChildRejoin
			}
		}
	}
	return nil
}

// SelectSurvivor selects the single master ticket of a merge case.
func (s *SupportTicketMergeSplit) SelectSurvivor(caseID, ticketID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	mc, ok := s.mergeCases[caseID]
	if !ok {
		return ErrMergeCaseNotFound
	}
	if mc.data.Status == "merged" || mc.data.SurvivorID != "" {
		return ErrSurvivorLocked
	}
	if !containsString(mc.data.MemberIDs, ticketID) {
		return ErrMemberNotInCase
	}
	state, ok := s.tickets[ticketID]
	if !ok {
		return ErrMemberNotInCase
	}
	if state.mergeLocked || state.ticket.ReadOnly || state.ticket.Status == "merged" {
		return ErrMergeIrreversible
	}
	if state.ticket.Status != "open" && state.ticket.Status != "master" {
		return ErrTicketReadOnly
	}

	mc.data.SurvivorID = ticketID
	return nil
}

// Merge folds the member tickets into the selected master ticket.
func (s *SupportTicketMergeSplit) Merge(caseID string) (*MergeCase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	mc, ok := s.mergeCases[caseID]
	if !ok {
		return nil, ErrMergeCaseNotFound
	}
	if mc.data.Status == "merged" {
		return cloneMergeCase(&mc.data), nil
	}
	if mc.data.SurvivorID == "" {
		return nil, ErrSurvivorRequired
	}

	masterID := mc.data.SurvivorID
	master, ok := s.tickets[masterID]
	if !ok {
		return nil, ErrTicketNotFound
	}
	if master.mergeLocked || master.ticket.ReadOnly || master.ticket.Status == "merged" {
		return nil, ErrMergeIrreversible
	}
	if master.ticket.Status != "open" && master.ticket.Status != "master" {
		return nil, ErrTicketReadOnly
	}

	for _, id := range mc.data.MemberIDs {
		state, exists := s.tickets[id]
		if !exists {
			return nil, ErrTicketNotFound
		}
		if state.mergeLocked || state.ticket.ReadOnly || state.ticket.Status == "merged" {
			return nil, ErrMergeIrreversible
		}
		if state.ticket.Status != "open" && state.ticket.Status != "master" {
			return nil, ErrTicketReadOnly
		}
		if s.activeMergeByTicket[id] != caseID {
			return nil, ErrTicketInOpenMerge
		}
	}

	resetMasterLineage := s.shouldStartNewLineageLocked(masterID, mc.data.MemberIDs)
	if resetMasterLineage {
		master.lineage = LineageNode{
			TicketID:   masterID,
			Generation: 1,
			Relation:   "root",
		}
		master.rootID = masterID
		master.ticket.LineageID = masterID
	}

	for _, id := range mc.data.MemberIDs {
		state := s.tickets[id]
		if id == masterID {
			continue
		}
		for _, message := range state.messages {
			message.TicketID = masterID
			master.messages = append(master.messages, message)
		}
		state.messages = nil
		state.ticket.Status = "merged"
		state.ticket.ReadOnly = true
		state.ticket.SLA.Frozen = true
		state.ticket.SLA.OwnerTicketID = masterID
		state.ticket.LineageID = master.ticket.LineageID
		state.lineage = LineageNode{
			TicketID:   id,
			ParentID:   masterID,
			Generation: master.lineage.Generation + 1,
			Relation:   "merge",
		}
		state.rootID = master.rootID
		state.mergeLocked = true
		delete(s.activeMergeByTicket, id)
	}

	master.ticket.Status = "master"
	master.ticket.ReadOnly = false
	master.ticket.SLA.Frozen = false
	master.ticket.SLA.OwnerTicketID = masterID
	master.ticket.SLA.TicketID = masterID
	master.mergeLocked = true
	delete(s.activeMergeByTicket, masterID)
	sortMessages(master.messages)

	mc.data.Status = "merged"
	mc.data.MasterID = masterID
	mc.data.LineageID = master.ticket.LineageID
	return cloneMergeCase(&mc.data), nil
}

func (s *SupportTicketMergeSplit) shouldStartNewLineageLocked(masterID string, memberIDs []string) bool {
	state := s.tickets[masterID]
	if !s.lineageHasSplitLocked(masterID) || state.rootID == masterID {
		return false
	}
	for _, id := range memberIDs {
		if id != masterID && s.tickets[id].rootID != state.rootID {
			return true
		}
	}
	return false
}

// OpenSplit opens a draft for cutting a child out of a master ticket.
func (s *SupportTicketMergeSplit) OpenSplit(splitID, masterID, childID string) (*SplitDraft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	if existing, ok := s.splitDrafts[splitID]; ok {
		if existing.data.MasterID == masterID && existing.data.ChildID == childID {
			return cloneSplitDraft(&existing.data), nil
		}
		return nil, ErrSplitExists
	}
	if masterID == childID {
		return nil, ErrTicketExists
	}

	master, ok := s.tickets[masterID]
	if !ok {
		return nil, ErrTicketNotFound
	}
	if master.ticket.ReadOnly || master.ticket.Status == "merged" {
		return nil, ErrTicketReadOnly
	}
	if master.ticket.Status != "open" && master.ticket.Status != "master" {
		return nil, ErrTicketReadOnly
	}
	if len(master.messages) == 0 {
		return nil, ErrCutpointInvalid
	}
	if _, exists := s.tickets[childID]; exists {
		return nil, ErrTicketExists
	}

	draft := SplitDraft{
		ID:       splitID,
		MasterID: masterID,
		ChildID:  childID,
		Status:   "draft",
	}
	s.splitDrafts[splitID] = &splitState{data: draft}
	return cloneSplitDraft(&draft), nil
}

// AssignCutpoint sets the message sequence that separates parent history from
// the messages that move to the child ticket.
func (s *SupportTicketMergeSplit) AssignCutpoint(splitID string, cutpoint int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	draft, ok := s.splitDrafts[splitID]
	if !ok {
		return ErrSplitNotFound
	}
	if draft.executed {
		if draft.data.Cutpoint == cutpoint {
			return nil
		}
		return ErrSplitLocked
	}

	master, ok := s.tickets[draft.data.MasterID]
	if !ok {
		return ErrTicketNotFound
	}
	if master.ticket.ReadOnly || master.ticket.Status == "merged" {
		return ErrTicketReadOnly
	}
	if master.ticket.Status != "open" && master.ticket.Status != "master" {
		return ErrTicketReadOnly
	}
	if !validCutpoint(master.messages, cutpoint) {
		return ErrCutpointInvalid
	}

	draft.data.Cutpoint = cutpoint
	draft.data.Status = "ready"
	draft.ready = true
	return nil
}

// Split executes a split draft and returns the new child ticket.
func (s *SupportTicketMergeSplit) Split(splitID string) (*Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	draft, ok := s.splitDrafts[splitID]
	if !ok {
		return nil, ErrSplitNotFound
	}
	if draft.executed {
		child, exists := s.tickets[draft.data.ChildID]
		if !exists {
			return nil, ErrTicketNotFound
		}
		return cloneTicket(&child.ticket), nil
	}
	if !draft.ready {
		return nil, ErrCutpointRequired
	}

	master, ok := s.tickets[draft.data.MasterID]
	if !ok {
		return nil, ErrTicketNotFound
	}
	if master.ticket.ReadOnly || master.ticket.Status == "merged" {
		return nil, ErrTicketReadOnly
	}
	if master.ticket.Status != "open" && master.ticket.Status != "master" {
		return nil, ErrTicketReadOnly
	}
	if len(master.messages) == 0 || !validCutpoint(master.messages, draft.data.Cutpoint) {
		return nil, ErrCutpointInvalid
	}
	if len(master.messages) > MaxSplitMessages {
		return nil, ErrSplitLimit
	}
	if _, exists := s.tickets[draft.data.ChildID]; exists {
		return nil, ErrTicketExists
	}

	cutpoint := draft.data.Cutpoint
	childID := draft.data.ChildID
	parentMessages := make([]*Message, 0, len(master.messages))
	childMessages := make([]*Message, 0, len(master.messages))
	childOpenedAt := master.ticket.OpenedAt
	for _, message := range master.messages {
		if message.Seq <= cutpoint {
			parentMessages = append(parentMessages, message)
			copy := cloneMessage(message)
			copy.TicketID = childID
			copy.ReadOnly = true
			childMessages = append(childMessages, copy)
			childOpenedAt = message.ReceivedAt
			continue
		}
		message.TicketID = childID
		childMessages = append(childMessages, message)
	}
	sortMessages(childMessages)

	childTicket := Ticket{
		ID:        childID,
		Subject:   master.ticket.Subject,
		Status:    "open",
		ReadOnly:  false,
		LineageID: master.ticket.LineageID,
		OpenedAt:  childOpenedAt,
		SLA: SLARecord{
			TicketID:         childID,
			TotalSeconds:     master.ticket.SLA.TotalSeconds,
			RemainingSeconds: master.ticket.SLA.TotalSeconds,
			Frozen:           false,
			OwnerTicketID:    childID,
		},
	}
	childLineage := LineageNode{
		TicketID:   childID,
		ParentID:   master.ticket.ID,
		Generation: master.lineage.Generation + 1,
		Relation:   "split",
	}

	master.messages = parentMessages
	if master.ticket.Status == "open" {
		master.ticket.Status = "master"
	}
	s.tickets[childID] = &ticketState{
		ticket:   childTicket,
		messages: childMessages,
		lineage:  childLineage,
		rootID:   master.rootID,
	}
	draft.data.Status = "split"
	draft.executed = true
	return cloneTicket(&childTicket), nil
}

// Lineage returns the lineage path of a ticket.
func (s *SupportTicketMergeSplit) Lineage(ticketID string) ([]LineageNode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	if _, ok := s.tickets[ticketID]; !ok {
		return nil, ErrTicketNotFound
	}

	nodes := make([]LineageNode, 0)
	seen := make(map[string]bool)
	current := ticketID
	for current != "" {
		if seen[current] {
			return nil, ErrSplitChildRejoin
		}
		seen[current] = true
		state, ok := s.tickets[current]
		if !ok {
			return nil, ErrTicketNotFound
		}
		nodes = append(nodes, state.lineage)
		current = state.lineage.ParentID
	}
	for left, right := 0, len(nodes)-1; left < right; left, right = left+1, right-1 {
		nodes[left], nodes[right] = nodes[right], nodes[left]
	}
	return nodes, nil
}

// Ticket returns the current ticket view.
func (s *SupportTicketMergeSplit) Ticket(ticketID string) (*Ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	state, ok := s.tickets[ticketID]
	if !ok {
		return nil, ErrTicketNotFound
	}
	return cloneTicket(&state.ticket), nil
}

// Messages returns the messages currently visible on a ticket.
func (s *SupportTicketMergeSplit) Messages(ticketID string) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	state, ok := s.tickets[ticketID]
	if !ok {
		return nil, ErrTicketNotFound
	}
	messages := make([]Message, 0, len(state.messages))
	for _, message := range state.messages {
		messages = append(messages, *cloneMessage(message))
	}
	return messages, nil
}

// SLA returns the SLA ledger of a ticket.
func (s *SupportTicketMergeSplit) SLA(ticketID string) (SLARecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	state, ok := s.tickets[ticketID]
	if !ok {
		return SLARecord{}, ErrTicketNotFound
	}
	return state.ticket.SLA, nil
}

// ConsumeSLA advances the SLA clock of a writable ticket.
func (s *SupportTicketMergeSplit) ConsumeSLA(ticketID string, seconds int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()

	state, ok := s.tickets[ticketID]
	if !ok {
		return ErrTicketNotFound
	}
	if state.ticket.ReadOnly || state.ticket.SLA.Frozen || state.ticket.Status == "merged" {
		return ErrTicketReadOnly
	}
	if seconds < 0 {
		return ErrInvalidSeconds
	}
	if seconds >= state.ticket.SLA.RemainingSeconds {
		state.ticket.SLA.RemainingSeconds = 0
		return nil
	}
	state.ticket.SLA.RemainingSeconds -= seconds
	return nil
}

func (s *SupportTicketMergeSplit) lineageHasSplitLocked(ticketID string) bool {
	seen := make(map[string]bool)
	current := ticketID
	for current != "" {
		if seen[current] {
			return false
		}
		seen[current] = true
		state, ok := s.tickets[current]
		if !ok {
			return false
		}
		if state.lineage.Relation == "split" {
			return true
		}
		current = state.lineage.ParentID
	}
	return false
}

func validCutpoint(messages []*Message, cutpoint int) bool {
	if len(messages) == 0 {
		return false
	}
	minSeq, maxSeq := messages[0].Seq, messages[0].Seq
	for _, message := range messages[1:] {
		if message.Seq < minSeq {
			minSeq = message.Seq
		}
		if message.Seq > maxSeq {
			maxSeq = message.Seq
		}
	}
	return cutpoint >= minSeq && cutpoint <= maxSeq
}

func sortMessages(messages []*Message) {
	sort.SliceStable(messages, func(i, j int) bool {
		return messages[i].Seq < messages[j].Seq
	})
}

func cloneTicket(ticket *Ticket) *Ticket {
	if ticket == nil {
		return nil
	}
	copy := *ticket
	return &copy
}

func cloneMessage(message *Message) *Message {
	if message == nil {
		return nil
	}
	copy := *message
	return &copy
}

func cloneMergeCase(mc *MergeCase) *MergeCase {
	if mc == nil {
		return nil
	}
	copy := *mc
	copy.MemberIDs = append([]string(nil), mc.MemberIDs...)
	return &copy
}

func cloneSplitDraft(draft *SplitDraft) *SplitDraft {
	if draft == nil {
		return nil
	}
	copy := *draft
	return &copy
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
