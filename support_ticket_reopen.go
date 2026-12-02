package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

const (
	// MaxReopenPerTicket 是单张工单允许的重开次数上限。
	MaxReopenPerTicket = 3
	// MaxSegmentsPerTicket 是单张工单允许保留的处理段总数上限。
	MaxSegmentsPerTicket = 4
	snapshotVersion      = 1
)

var (
	// ErrNotFound 表示工单或重开申请不存在。
	ErrNotFound = errors.New("support ticket not found")
	// ErrInvalidState 表示当前状态不允许该操作。
	ErrInvalidState = errors.New("support invalid state")
	// ErrInvalidArgument 表示标识或说明为空等入参问题。
	ErrInvalidArgument = errors.New("support invalid argument")
	// ErrReopenLimit 表示重开次数已达上限，只能转主管审批。
	ErrReopenLimit = errors.New("support reopen limit reached")
	// ErrSameOwner 表示新旧责任人相同，不属于重新分派。
	ErrSameOwner = errors.New("support owner unchanged")
	// ErrBadSnapshot 表示快照载荷无法解析或校验失败。
	ErrBadSnapshot = errors.New("support bad snapshot")
)

// SegmentStatus 描述处理段状态。
type SegmentStatus string

const (
	SegmentArchived SegmentStatus = "archived"
	SegmentActive   SegmentStatus = "processing"
)

// ReopenStatus 描述重开申请状态。
type ReopenStatus string

const (
	ReopenPending   ReopenStatus = "pending"
	ReopenApproved  ReopenStatus = "approved"
	ReopenEscalated ReopenStatus = "escalated"
)

const (
	ticketStatusClosed    = "closed"
	ticketStatusReopening = "reopening"
	ticketStatusReopened  = "reopened"
)

// TicketSegment 是一段连续的处理记录，重开只追加新段。
type TicketSegment struct {
	ID         string
	TicketID   string
	Index      int
	Owner      string
	ReadOnly   bool
	Status     SegmentStatus
	Resolution string
	StartedAt  int64
	ClosedAt   int64
	SLABegin   int64
}

// ReopenRequest 是一张重开申请。
type ReopenRequest struct {
	ID        string
	TicketID  string
	Requester string
	Reason    string
	Status    ReopenStatus
}

// ReopenEpisode 是一次重开申请对应的对外视图。
type ReopenEpisode = ReopenRequest

// SegmentView 是分段历史的只读视图。
type SegmentView struct {
	Index      int
	Owner      string
	Resolution string
	ReadOnly   bool
	Active     bool
}

type ticketRecord struct {
	ID              string
	Status          string
	Segments        []*TicketSegment
	Reopens         int
	Requests        []*ReopenRequest
	ActiveRequestID string
}

// SupportTicketReopen 维护工单处理段、重开申请与责任人。
type SupportTicketReopen struct {
	mu          sync.Mutex
	tickets     map[string]*ticketRecord
	requests    map[string]*ReopenRequest
	nextSegment int
	nextRequest int
}

type snapshotRequest struct {
	ID        string       `json:"id"`
	TicketID  string       `json:"ticket_id"`
	Requester string       `json:"requester"`
	Reason    string       `json:"reason"`
	Status    ReopenStatus `json:"status"`
}

type snapshotTicket struct {
	ID              string          `json:"id"`
	Status          string          `json:"status"`
	Segments        []TicketSegment `json:"segments"`
	Reopens         int             `json:"reopens"`
	RequestIDs      []string        `json:"request_ids"`
	ActiveRequestID string          `json:"active_request_id"`
}

type snapshotState struct {
	Version     int               `json:"version"`
	NextSegment int               `json:"next_segment"`
	NextRequest int               `json:"next_request"`
	Tickets     []snapshotTicket  `json:"tickets"`
	Requests    []snapshotRequest `json:"requests"`
}

// NewSupportTicketReopen 创建工单重开管理器。
func NewSupportTicketReopen() *SupportTicketReopen {
	return &SupportTicketReopen{
		tickets:  make(map[string]*ticketRecord),
		requests: make(map[string]*ReopenRequest),
	}
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func cloneSegment(segment *TicketSegment) *TicketSegment {
	if segment == nil {
		return nil
	}
	copied := *segment
	return &copied
}

func cloneRequest(request *ReopenRequest) *ReopenRequest {
	if request == nil {
		return nil
	}
	copied := *request
	return &copied
}

func findActiveSegment(ticket *ticketRecord) *TicketSegment {
	for _, segment := range ticket.Segments {
		if segment.Status == SegmentActive {
			return segment
		}
	}
	return nil
}

func sameOwner(left, right string) bool {
	return strings.TrimSpace(left) == strings.TrimSpace(right)
}

// RegisterClosedTicket 登记一张已关闭工单及其首段处理记录。
func (s *SupportTicketReopen) RegisterClosedTicket(ticketID, owner, resolution string, closedAt int64) (*TicketSegment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if isBlank(ticketID) || isBlank(owner) || isBlank(resolution) {
		return nil, ErrInvalidArgument
	}
	if _, exists := s.tickets[ticketID]; exists {
		return nil, ErrInvalidState
	}

	s.nextSegment++
	segment := &TicketSegment{
		ID:         fmt.Sprintf("segment-%d", s.nextSegment),
		TicketID:   ticketID,
		Index:      1,
		Owner:      owner,
		ReadOnly:   true,
		Status:     SegmentArchived,
		Resolution: resolution,
		StartedAt:  closedAt,
		ClosedAt:   closedAt,
		SLABegin:   closedAt,
	}
	ticket := &ticketRecord{
		ID:       ticketID,
		Status:   ticketStatusClosed,
		Segments: []*TicketSegment{segment},
		Requests: []*ReopenRequest{},
	}
	s.tickets[ticketID] = ticket

	return cloneSegment(segment), nil
}

// RequestReopen 为已关闭工单提交重开申请。
func (s *SupportTicketReopen) RequestReopen(ticketID, requester, reason string) (*ReopenRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if isBlank(ticketID) || isBlank(requester) || isBlank(reason) {
		return nil, ErrInvalidArgument
	}
	ticket, exists := s.tickets[ticketID]
	if !exists {
		return nil, ErrNotFound
	}
	if ticket.Status != ticketStatusClosed {
		return nil, ErrInvalidState
	}

	for _, existing := range ticket.Requests {
		if existing.Status == ReopenPending || existing.Status == ReopenEscalated {
			return cloneRequest(existing), nil
		}
	}

	status := ReopenPending
	if ticket.Reopens >= MaxReopenPerTicket || len(ticket.Segments) >= MaxSegmentsPerTicket {
		status = ReopenEscalated
	}

	s.nextRequest++
	request := &ReopenRequest{
		ID:        fmt.Sprintf("reopen-request-%d", s.nextRequest),
		TicketID:  ticketID,
		Requester: requester,
		Reason:    reason,
		Status:    status,
	}
	s.requests[request.ID] = request
	ticket.Requests = append(ticket.Requests, request)
	if status == ReopenPending {
		ticket.ActiveRequestID = request.ID
	}

	return cloneRequest(request), nil
}

// ApproveReopen 批准一张待处理的重开申请。
func (s *SupportTicketReopen) ApproveReopen(requestID, approver string) (*ReopenRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if isBlank(approver) {
		return nil, ErrInvalidArgument
	}
	request, exists := s.requests[requestID]
	if !exists {
		return nil, ErrNotFound
	}
	ticket, exists := s.tickets[request.TicketID]
	if !exists {
		return nil, ErrNotFound
	}

	switch request.Status {
	case ReopenApproved:
		return nil, ErrInvalidState
	case ReopenEscalated:
		return nil, ErrReopenLimit
	case ReopenPending:
	default:
		return nil, ErrInvalidState
	}

	if ticket.Reopens >= MaxReopenPerTicket || len(ticket.Segments) >= MaxSegmentsPerTicket {
		return nil, ErrReopenLimit
	}
	if ticket.Status != ticketStatusClosed || ticket.ActiveRequestID != request.ID || findActiveSegment(ticket) != nil {
		return nil, ErrInvalidState
	}

	request.Status = ReopenApproved
	ticket.Reopens++
	ticket.Status = ticketStatusReopening
	ticket.ActiveRequestID = request.ID

	return cloneRequest(request), nil
}

// OpenSegment 在重开工单上追加一个新的处理段。
func (s *SupportTicketReopen) OpenSegment(ticketID, owner string, now int64) (*TicketSegment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if isBlank(ticketID) || isBlank(owner) {
		return nil, ErrInvalidArgument
	}
	ticket, exists := s.tickets[ticketID]
	if !exists {
		return nil, ErrNotFound
	}
	if ticket.Status != ticketStatusReopening || ticket.ActiveRequestID == "" || findActiveSegment(ticket) != nil {
		return nil, ErrInvalidState
	}

	request := s.requests[ticket.ActiveRequestID]
	if request == nil || request.TicketID != ticket.ID || request.Status != ReopenApproved {
		return nil, ErrInvalidState
	}
	if len(ticket.Segments) == 0 || len(ticket.Segments) >= MaxSegmentsPerTicket {
		return nil, ErrInvalidState
	}

	previous := ticket.Segments[len(ticket.Segments)-1]
	if sameOwner(owner, previous.Owner) {
		return nil, ErrSameOwner
	}

	s.nextSegment++
	segment := &TicketSegment{
		ID:         fmt.Sprintf("segment-%d", s.nextSegment),
		TicketID:   ticketID,
		Index:      len(ticket.Segments) + 1,
		Owner:      owner,
		ReadOnly:   false,
		Status:     SegmentActive,
		Resolution: "",
		StartedAt:  now,
		ClosedAt:   0,
		SLABegin:   now,
	}
	ticket.Segments = append(ticket.Segments, segment)
	ticket.Status = ticketStatusReopened

	return cloneSegment(segment), nil
}

// AssignOwner 重新分派当前处理段的责任人。
func (s *SupportTicketReopen) AssignOwner(ticketID, newOwner string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if isBlank(ticketID) || isBlank(newOwner) {
		return ErrInvalidArgument
	}
	ticket, exists := s.tickets[ticketID]
	if !exists {
		return ErrNotFound
	}
	segment := findActiveSegment(ticket)
	if segment == nil {
		return ErrInvalidState
	}
	if sameOwner(newOwner, segment.Owner) {
		return ErrSameOwner
	}

	segment.Owner = newOwner
	return nil
}

// CloseSegment 关闭当前处理段并写回解决记录。
func (s *SupportTicketReopen) CloseSegment(ticketID, resolution string, now int64) (*TicketSegment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if isBlank(ticketID) || isBlank(resolution) {
		return nil, ErrInvalidArgument
	}
	ticket, exists := s.tickets[ticketID]
	if !exists {
		return nil, ErrNotFound
	}
	segment := findActiveSegment(ticket)
	if segment == nil {
		return nil, ErrInvalidState
	}

	segment.Status = SegmentArchived
	segment.ReadOnly = true
	segment.Resolution = resolution
	segment.ClosedAt = now
	ticket.Status = ticketStatusClosed
	ticket.ActiveRequestID = ""

	return cloneSegment(segment), nil
}

// History 返回工单全部分段的只读视图。
func (s *SupportTicketReopen) History(ticketID string) ([]SegmentView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ticket, exists := s.tickets[ticketID]
	if !exists {
		return nil, ErrNotFound
	}

	views := make([]SegmentView, 0, len(ticket.Segments))
	for _, segment := range ticket.Segments {
		views = append(views, SegmentView{
			Index:      segment.Index,
			Owner:      segment.Owner,
			Resolution: segment.Resolution,
			ReadOnly:   segment.Status == SegmentArchived,
			Active:     segment.Status == SegmentActive,
		})
	}
	sort.SliceStable(views, func(left, right int) bool {
		return views[left].Index < views[right].Index
	})
	return views, nil
}

// Segments 返回工单全部分段的副本。
func (s *SupportTicketReopen) Segments(ticketID string) ([]TicketSegment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ticket, exists := s.tickets[ticketID]
	if !exists {
		return nil, ErrNotFound
	}

	segments := make([]TicketSegment, len(ticket.Segments))
	for index, segment := range ticket.Segments {
		segments[index] = *segment
	}
	return segments, nil
}

// ReopenCount 返回工单已经批准的重开次数。
func (s *SupportTicketReopen) ReopenCount(ticketID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	ticket, exists := s.tickets[ticketID]
	if !exists {
		return 0
	}
	return ticket.Reopens
}

// PendingReopens 返回工单当前待审批的重开申请数。
func (s *SupportTicketReopen) PendingReopens(ticketID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	ticket, exists := s.tickets[ticketID]
	if !exists {
		return 0
	}

	count := 0
	for _, request := range ticket.Requests {
		if request.Status == ReopenPending {
			count++
		}
	}
	return count
}

// Snapshot 导出工单、处理段与重开申请的完整快照。
func (s *SupportTicketReopen) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := snapshotState{
		Version:     snapshotVersion,
		NextSegment: s.nextSegment,
		NextRequest: s.nextRequest,
		Tickets:     make([]snapshotTicket, 0, len(s.tickets)),
		Requests:    make([]snapshotRequest, 0, len(s.requests)),
	}

	for _, ticket := range s.tickets {
		snapshotTicket := snapshotTicket{
			ID:              ticket.ID,
			Status:          ticket.Status,
			Reopens:         ticket.Reopens,
			ActiveRequestID: ticket.ActiveRequestID,
			Segments:        make([]TicketSegment, 0, len(ticket.Segments)),
			RequestIDs:      make([]string, 0, len(ticket.Requests)),
		}
		for _, segment := range ticket.Segments {
			snapshotTicket.Segments = append(snapshotTicket.Segments, *segment)
		}
		for _, request := range ticket.Requests {
			snapshotTicket.RequestIDs = append(snapshotTicket.RequestIDs, request.ID)
		}
		state.Tickets = append(state.Tickets, snapshotTicket)
	}

	for _, request := range s.requests {
		state.Requests = append(state.Requests, snapshotRequest{
			ID:        request.ID,
			TicketID:  request.TicketID,
			Requester: request.Requester,
			Reason:    request.Reason,
			Status:    request.Status,
		})
	}

	sort.Slice(state.Tickets, func(left, right int) bool {
		return state.Tickets[left].ID < state.Tickets[right].ID
	})
	sort.Slice(state.Requests, func(left, right int) bool {
		return state.Requests[left].ID < state.Requests[right].ID
	})

	data, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("marshal support ticket snapshot: %w", err)
	}
	return data, nil
}

func validateSnapshot(state *snapshotState) error {
	if state == nil || state.Version != snapshotVersion {
		return errors.New("unsupported snapshot version")
	}
	if state.NextSegment < 0 || state.NextRequest < 0 {
		return errors.New("invalid sequence counters")
	}

	requests := make(map[string]*snapshotRequest, len(state.Requests))
	for index := range state.Requests {
		request := &state.Requests[index]
		if isBlank(request.ID) || isBlank(request.TicketID) || isBlank(request.Requester) || isBlank(request.Reason) {
			return errors.New("invalid reopen request")
		}
		if _, exists := requests[request.ID]; exists {
			return errors.New("duplicate reopen request")
		}
		switch request.Status {
		case ReopenPending, ReopenApproved, ReopenEscalated:
		default:
			return errors.New("invalid reopen request status")
		}
		requests[request.ID] = request
	}

	tickets := make(map[string]*snapshotTicket, len(state.Tickets))
	referencedRequests := make(map[string]int, len(requests))

	for index := range state.Tickets {
		ticket := &state.Tickets[index]
		if isBlank(ticket.ID) {
			return errors.New("invalid ticket id")
		}
		if _, exists := tickets[ticket.ID]; exists {
			return errors.New("duplicate ticket")
		}
		switch ticket.Status {
		case ticketStatusClosed, ticketStatusReopening, ticketStatusReopened:
		default:
			return errors.New("invalid ticket status")
		}
		if ticket.Reopens < 0 || ticket.Reopens > MaxReopenPerTicket {
			return errors.New("invalid reopen count")
		}
		if len(ticket.Segments) == 0 || len(ticket.Segments) > MaxSegmentsPerTicket {
			return errors.New("invalid segment count")
		}

		segmentIDs := make(map[string]struct{}, len(ticket.Segments))
		activeSegments := 0
		for segmentIndex := range ticket.Segments {
			segment := &ticket.Segments[segmentIndex]
			if segment.Index != segmentIndex+1 || segment.TicketID != ticket.ID ||
				isBlank(segment.ID) || isBlank(segment.Owner) {
				return errors.New("invalid ticket segment")
			}
			if _, exists := segmentIDs[segment.ID]; exists {
				return errors.New("duplicate segment id")
			}
			segmentIDs[segment.ID] = struct{}{}
			if segment.SLABegin != segment.StartedAt {
				return errors.New("invalid SLA start")
			}

			switch segment.Status {
			case SegmentArchived:
				if !segment.ReadOnly || isBlank(segment.Resolution) {
					return errors.New("invalid archived segment")
				}
			case SegmentActive:
				activeSegments++
				if segment.ReadOnly || segment.Resolution != "" {
					return errors.New("invalid active segment")
				}
			default:
				return errors.New("invalid segment status")
			}
		}
		if activeSegments > 1 {
			return errors.New("multiple active segments")
		}

		requestIDs := make(map[string]struct{}, len(ticket.RequestIDs))
		pendingRequests := 0
		escalatedRequests := 0
		approvedRequests := 0
		for _, requestID := range ticket.RequestIDs {
			if _, duplicate := requestIDs[requestID]; duplicate {
				return errors.New("duplicate ticket request reference")
			}
			requestIDs[requestID] = struct{}{}

			request, exists := requests[requestID]
			if !exists || request.TicketID != ticket.ID {
				return errors.New("missing ticket request")
			}
			referencedRequests[requestID]++

			switch request.Status {
			case ReopenPending:
				pendingRequests++
			case ReopenEscalated:
				escalatedRequests++
			case ReopenApproved:
				approvedRequests++
			}
		}
		if ticket.Reopens != approvedRequests {
			return errors.New("reopen count does not match approved requests")
		}
		if pendingRequests > 1 || escalatedRequests > 1 {
			return errors.New("multiple unresolved requests")
		}

		if ticket.ActiveRequestID != "" {
			activeRequest, exists := requests[ticket.ActiveRequestID]
			if !exists || activeRequest.TicketID != ticket.ID {
				return errors.New("missing active request")
			}
			switch ticket.Status {
			case ticketStatusClosed:
				if activeSegments != 0 || activeRequest.Status != ReopenPending {
					return errors.New("invalid closed ticket active request")
				}
			case ticketStatusReopening:
				if activeSegments != 0 || activeRequest.Status != ReopenApproved {
					return errors.New("invalid reopening ticket state")
				}
			case ticketStatusReopened:
				if activeSegments != 1 || activeRequest.Status != ReopenApproved {
					return errors.New("invalid reopened ticket state")
				}
			}
		} else if ticket.Status != ticketStatusClosed || activeSegments != 0 {
			return errors.New("missing active request")
		}

		tickets[ticket.ID] = ticket
	}

	for requestID := range requests {
		if referencedRequests[requestID] != 1 {
			return errors.New("orphan reopen request")
		}
	}
	return nil
}

// Restore 从快照恢复工单、处理段与重开申请。
func (s *SupportTicketReopen) Restore(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if err := validateSnapshot(&state); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}

	restoredRequests := make(map[string]*ReopenRequest, len(state.Requests))
	for index := range state.Requests {
		request := state.Requests[index]
		restoredRequests[request.ID] = &ReopenRequest{
			ID:        request.ID,
			TicketID:  request.TicketID,
			Requester: request.Requester,
			Reason:    request.Reason,
			Status:    request.Status,
		}
	}

	restoredTickets := make(map[string]*ticketRecord, len(state.Tickets))
	for index := range state.Tickets {
		snapshotTicket := state.Tickets[index]
		segments := make([]*TicketSegment, len(snapshotTicket.Segments))
		for segmentIndex := range snapshotTicket.Segments {
			segment := snapshotTicket.Segments[segmentIndex]
			segments[segmentIndex] = &segment
		}

		requests := make([]*ReopenRequest, 0, len(snapshotTicket.RequestIDs))
		for _, requestID := range snapshotTicket.RequestIDs {
			requests = append(requests, restoredRequests[requestID])
		}

		restoredTickets[snapshotTicket.ID] = &ticketRecord{
			ID:              snapshotTicket.ID,
			Status:          snapshotTicket.Status,
			Segments:        segments,
			Reopens:         snapshotTicket.Reopens,
			Requests:        requests,
			ActiveRequestID: snapshotTicket.ActiveRequestID,
		}
	}

	s.tickets = restoredTickets
	s.requests = restoredRequests
	s.nextSegment = state.NextSegment
	s.nextRequest = state.NextRequest
	return nil
}
