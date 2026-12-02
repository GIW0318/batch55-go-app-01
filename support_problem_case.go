package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	ErrNotImplemented    = errors.New("support_problem_case: not implemented")
	ErrInvalidArgument   = errors.New("support_problem_case: invalid argument")
	ErrProblemExists     = errors.New("support_problem_case: problem already exists")
	ErrProblemNotFound   = errors.New("support_problem_case: problem not found")
	ErrProblemClosed     = errors.New("support_problem_case: problem closed, open a new problem case")
	ErrInvalidTransition = errors.New("support_problem_case: invalid status transition")
	ErrLinkExists        = errors.New("support_problem_case: problem and ticket already linked")
	ErrLinkNotFound      = errors.New("support_problem_case: link not found")
	ErrLinkLimit         = errors.New("support_problem_case: problem link limit reached")
)

const (
	MaxLinksPerProblem = 200
	ResolveBatchSize   = 50

	snapshotVersion = 1
)

type ProblemStatus string

const (
	ProblemInvestigating      ProblemStatus = "investigating"
	ProblemRootCauseConfirmed ProblemStatus = "root_cause_confirmed"
	ProblemFixVerifying       ProblemStatus = "fix_verifying"
	ProblemResolved           ProblemStatus = "resolved"
	ProblemClosed             ProblemStatus = "closed"
)

type LinkStatus string

const (
	LinkPending             LinkStatus = "pending"
	LinkLinked              LinkStatus = "linked"
	LinkReleased            LinkStatus = "released"
	LinkResolvedWithProblem LinkStatus = "resolved_with_problem"
)

type ProblemCase struct {
	ID     string
	Title  string
	Status ProblemStatus

	resolvedTickets []string
}

type ProblemLink struct {
	ProblemID  string
	TicketID   string
	Status     LinkStatus
	Handled    bool
	Conclusion string
}

type SupportProblemCase struct {
	mu       sync.RWMutex
	ticketMu sync.Mutex

	problems      map[string]*ProblemCase
	links         map[string]map[string]*ProblemLink
	handled       map[string]string
	closedTickets map[string]bool
	problemLocks  map[string]*sync.Mutex
}

type snapshotProblem struct {
	ID              string        `json:"id"`
	Title           string        `json:"title"`
	Status          ProblemStatus `json:"status"`
	Links           []ProblemLink `json:"links"`
	ResolvedTickets []string      `json:"resolved_tickets,omitempty"`
}

type snapshotData struct {
	Version       int               `json:"version"`
	Problems      []snapshotProblem `json:"problems"`
	Handled       map[string]string `json:"handled"`
	ClosedTickets []string          `json:"closed_tickets,omitempty"`
}

func NewSupportProblemCase() *SupportProblemCase {
	return &SupportProblemCase{
		problems:      make(map[string]*ProblemCase),
		links:         make(map[string]map[string]*ProblemLink),
		handled:       make(map[string]string),
		closedTickets: make(map[string]bool),
		problemLocks:  make(map[string]*sync.Mutex),
	}
}

func (s *SupportProblemCase) OpenProblem(id, title string) error {
	if isBlank(id) || isBlank(title) {
		return ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.problems[id]; ok {
		return ErrProblemExists
	}

	s.problems[id] = &ProblemCase{
		ID:     id,
		Title:  title,
		Status: ProblemInvestigating,
	}
	s.links[id] = make(map[string]*ProblemLink)
	s.problemLocks[id] = &sync.Mutex{}
	return nil
}

func (s *SupportProblemCase) Link(problemID, ticketID string) error {
	if isBlank(problemID) || isBlank(ticketID) {
		return ErrInvalidArgument
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	problem, ok := s.problems[problemID]
	if !ok {
		return ErrProblemNotFound
	}
	lock := s.problemLocks[problemID]
	lock.Lock()
	defer lock.Unlock()

	switch problem.Status {
	case ProblemInvestigating, ProblemRootCauseConfirmed, ProblemFixVerifying:
	case ProblemClosed:
		return ErrProblemClosed
	default:
		return ErrInvalidTransition
	}

	problemLinks := s.links[problemID]
	if _, ok := problemLinks[ticketID]; ok {
		return ErrLinkExists
	}
	if len(problemLinks) >= MaxLinksPerProblem {
		return ErrLinkLimit
	}

	link := &ProblemLink{
		ProblemID: problemID,
		TicketID:  ticketID,
		Status:    LinkLinked,
	}
	if conclusion, handled := s.handled[ticketID]; handled {
		link.Handled = true
		link.Conclusion = conclusion
	}
	problemLinks[ticketID] = link
	return nil
}

func (s *SupportProblemCase) ReleaseLink(problemID, ticketID string) error {
	if isBlank(problemID) || isBlank(ticketID) {
		return ErrInvalidArgument
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	problem, ok := s.problems[problemID]
	if !ok {
		return ErrProblemNotFound
	}
	lock := s.problemLocks[problemID]
	lock.Lock()
	defer lock.Unlock()

	if problem.Status == ProblemClosed {
		return ErrInvalidTransition
	}

	link, ok := s.links[problemID][ticketID]
	if !ok {
		return ErrLinkNotFound
	}
	switch link.Status {
	case LinkPending, LinkLinked:
		link.Status = LinkReleased
		return nil
	case LinkReleased:
		return nil
	default:
		return ErrInvalidTransition
	}
}

func (s *SupportProblemCase) ConfirmRootCause(problemID string) error {
	return s.advance(problemID, ProblemInvestigating, ProblemRootCauseConfirmed)
}

func (s *SupportProblemCase) VerifyFix(problemID string) error {
	return s.advance(problemID, ProblemRootCauseConfirmed, ProblemFixVerifying)
}

func (s *SupportProblemCase) advance(problemID string, from, to ProblemStatus) error {
	if isBlank(problemID) {
		return ErrInvalidArgument
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	problem, ok := s.problems[problemID]
	if !ok {
		return ErrProblemNotFound
	}
	lock := s.problemLocks[problemID]
	lock.Lock()
	defer lock.Unlock()

	if problem.Status != from {
		return ErrInvalidTransition
	}
	problem.Status = to
	return nil
}

func (s *SupportProblemCase) Resolve(problemID string) ([]string, error) {
	if isBlank(problemID) {
		return nil, ErrInvalidArgument
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	problem, ok := s.problems[problemID]
	if !ok {
		return nil, ErrProblemNotFound
	}
	lock := s.problemLocks[problemID]
	lock.Lock()
	defer lock.Unlock()

	if problem.Status == ProblemResolved || problem.Status == ProblemClosed {
		return copyStrings(problem.resolvedTickets), nil
	}
	if problem.Status != ProblemFixVerifying {
		return nil, ErrInvalidTransition
	}

	snapshot := make([]ProblemLink, 0, len(s.links[problemID]))
	for _, link := range s.links[problemID] {
		snapshot = append(snapshot, *link)
	}
	sort.Slice(snapshot, func(i, j int) bool {
		return snapshot[i].TicketID < snapshot[j].TicketID
	})

	closed := make([]string, 0, len(snapshot))
	for start := 0; start < len(snapshot); start += ResolveBatchSize {
		end := start + ResolveBatchSize
		if end > len(snapshot) {
			end = len(snapshot)
		}
		for _, item := range snapshot[start:end] {
			link := s.links[problemID][item.TicketID]
			if link == nil || link.Status != LinkLinked {
				continue
			}

			s.ticketMu.Lock()
			conclusion, individuallyHandled := s.handled[item.TicketID]
			alreadyClosed := s.closedTickets[item.TicketID]
			reserved := false
			if !link.Handled && !individuallyHandled && !alreadyClosed {
				s.closedTickets[item.TicketID] = true
				reserved = true
			}
			s.ticketMu.Unlock()

			if link.Handled || individuallyHandled {
				link.Handled = true
				if link.Conclusion == "" {
					link.Conclusion = conclusion
				}
				continue
			}
			if !reserved {
				continue
			}

			link.Status = LinkResolvedWithProblem
			closed = append(closed, item.TicketID)
		}
	}

	problem.resolvedTickets = copyStrings(closed)
	problem.Status = ProblemResolved
	return copyStrings(closed), nil
}

func (s *SupportProblemCase) Close(problemID string) error {
	if isBlank(problemID) {
		return ErrInvalidArgument
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	problem, ok := s.problems[problemID]
	if !ok {
		return ErrProblemNotFound
	}
	lock := s.problemLocks[problemID]
	lock.Lock()
	defer lock.Unlock()

	switch problem.Status {
	case ProblemResolved:
		problem.Status = ProblemClosed
		return nil
	case ProblemClosed:
		return nil
	default:
		return ErrInvalidTransition
	}
}

func (s *SupportProblemCase) Links(problemID string) ([]ProblemLink, error) {
	if isBlank(problemID) {
		return nil, ErrInvalidArgument
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	_, ok := s.problems[problemID]
	if !ok {
		return nil, ErrProblemNotFound
	}
	lock := s.problemLocks[problemID]
	lock.Lock()
	defer lock.Unlock()

	links := make([]ProblemLink, 0, len(s.links[problemID]))
	for _, link := range s.links[problemID] {
		links = append(links, *link)
	}
	sort.Slice(links, func(i, j int) bool {
		return links[i].TicketID < links[j].TicketID
	})
	return links, nil
}

func (s *SupportProblemCase) MarkTicketHandled(ticketID, conclusion string) error {
	if isBlank(ticketID) || isBlank(conclusion) {
		return ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.handled[ticketID]; ok {
		return nil
	}
	s.handled[ticketID] = conclusion

	for _, problemLinks := range s.links {
		if link, ok := problemLinks[ticketID]; ok {
			link.Handled = true
			link.Conclusion = conclusion
		}
	}
	return nil
}

func (s *SupportProblemCase) TicketConclusion(ticketID string) (string, bool) {
	if isBlank(ticketID) {
		return "", false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	conclusion, ok := s.handled[ticketID]
	return conclusion, ok
}

func (s *SupportProblemCase) ProblemStatus(problemID string) (ProblemStatus, error) {
	if isBlank(problemID) {
		return "", ErrInvalidArgument
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	problem, ok := s.problems[problemID]
	if !ok {
		return "", ErrProblemNotFound
	}
	lock := s.problemLocks[problemID]
	lock.Lock()
	defer lock.Unlock()
	return problem.Status, nil
}

func (s *SupportProblemCase) Snapshot() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snapshot := snapshotData{
		Version:       snapshotVersion,
		Handled:       make(map[string]string, len(s.handled)),
		ClosedTickets: make([]string, 0, len(s.closedTickets)),
		Problems:      make([]snapshotProblem, 0, len(s.problems)),
	}
	for ticketID, conclusion := range s.handled {
		snapshot.Handled[ticketID] = conclusion
	}
	s.ticketMu.Lock()
	for ticketID := range s.closedTickets {
		snapshot.ClosedTickets = append(snapshot.ClosedTickets, ticketID)
	}
	s.ticketMu.Unlock()
	sort.Strings(snapshot.ClosedTickets)

	problemIDs := make([]string, 0, len(s.problems))
	for problemID := range s.problems {
		problemIDs = append(problemIDs, problemID)
	}
	sort.Strings(problemIDs)

	for _, problemID := range problemIDs {
		problem := s.problems[problemID]
		lock := s.problemLocks[problemID]
		lock.Lock()

		item := snapshotProblem{
			ID:              problem.ID,
			Title:           problem.Title,
			Status:          problem.Status,
			Links:           make([]ProblemLink, 0, len(s.links[problemID])),
			ResolvedTickets: copyStrings(problem.resolvedTickets),
		}
		for _, link := range s.links[problemID] {
			item.Links = append(item.Links, *link)
		}
		sort.Slice(item.Links, func(i, j int) bool {
			return item.Links[i].TicketID < item.Links[j].TicketID
		})
		snapshot.Problems = append(snapshot.Problems, item)
		lock.Unlock()
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (s *SupportProblemCase) Restore(data []byte) error {
	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrInvalidArgument
	}
	if snapshot.Version != snapshotVersion {
		return ErrInvalidArgument
	}

	problems := make(map[string]*ProblemCase, len(snapshot.Problems))
	links := make(map[string]map[string]*ProblemLink, len(snapshot.Problems))
	problemLocks := make(map[string]*sync.Mutex, len(snapshot.Problems))

	for _, item := range snapshot.Problems {
		if isBlank(item.ID) || isBlank(item.Title) || !validProblemStatus(item.Status) {
			return ErrInvalidArgument
		}
		if _, exists := problems[item.ID]; exists {
			return ErrInvalidArgument
		}
		if len(item.Links) > MaxLinksPerProblem {
			return ErrInvalidArgument
		}

		problemLinks := make(map[string]*ProblemLink, len(item.Links))
		for _, link := range item.Links {
			if isBlank(link.TicketID) || !validLinkStatus(link.Status) {
				return ErrInvalidArgument
			}
			if link.ProblemID != "" && link.ProblemID != item.ID {
				return ErrInvalidArgument
			}
			if _, exists := problemLinks[link.TicketID]; exists {
				return ErrInvalidArgument
			}
			copied := link
			if copied.ProblemID == "" {
				copied.ProblemID = item.ID
			}
			problemLinks[copied.TicketID] = &copied
		}

		problems[item.ID] = &ProblemCase{
			ID:              item.ID,
			Title:           item.Title,
			Status:          item.Status,
			resolvedTickets: copyStrings(item.ResolvedTickets),
		}
		links[item.ID] = problemLinks
		problemLocks[item.ID] = &sync.Mutex{}
	}

	handled := make(map[string]string, len(snapshot.Handled))
	for ticketID, conclusion := range snapshot.Handled {
		if isBlank(ticketID) || isBlank(conclusion) {
			return ErrInvalidArgument
		}
		handled[ticketID] = conclusion
	}
	closedTickets := make(map[string]bool, len(snapshot.ClosedTickets))
	for _, ticketID := range snapshot.ClosedTickets {
		if isBlank(ticketID) {
			return ErrInvalidArgument
		}
		closedTickets[ticketID] = true
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.problems = problems
	s.links = links
	s.handled = handled
	s.closedTickets = closedTickets
	s.problemLocks = problemLocks
	return nil
}

func validProblemStatus(status ProblemStatus) bool {
	switch status {
	case ProblemInvestigating, ProblemRootCauseConfirmed, ProblemFixVerifying, ProblemResolved, ProblemClosed:
		return true
	default:
		return false
	}
}

func validLinkStatus(status LinkStatus) bool {
	switch status {
	case LinkPending, LinkLinked, LinkReleased, LinkResolvedWithProblem:
		return true
	default:
		return false
	}
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func copyStrings(values []string) []string {
	copied := make([]string, len(values))
	copy(copied, values)
	return copied
}
