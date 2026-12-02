package task

import "errors"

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
}

type ProblemLink struct {
	ProblemID  string
	TicketID   string
	Status     LinkStatus
	Handled    bool
	Conclusion string
}

type SupportProblemCase struct {
	problems map[string]*ProblemCase
	links    map[string]map[string]*ProblemLink
	handled  map[string]string
}

func NewSupportProblemCase() *SupportProblemCase {
	return &SupportProblemCase{
		problems: make(map[string]*ProblemCase),
		links:    make(map[string]map[string]*ProblemLink),
		handled:  make(map[string]string),
	}
}

func (s *SupportProblemCase) OpenProblem(id, title string) error {
	return ErrNotImplemented
}

func (s *SupportProblemCase) Link(problemID, ticketID string) error {
	return ErrNotImplemented
}

func (s *SupportProblemCase) ReleaseLink(problemID, ticketID string) error {
	return ErrNotImplemented
}

func (s *SupportProblemCase) ConfirmRootCause(problemID string) error {
	return ErrNotImplemented
}

func (s *SupportProblemCase) VerifyFix(problemID string) error {
	return ErrNotImplemented
}

func (s *SupportProblemCase) Resolve(problemID string) ([]string, error) {
	return nil, ErrNotImplemented
}

func (s *SupportProblemCase) Close(problemID string) error {
	return ErrNotImplemented
}

func (s *SupportProblemCase) Links(problemID string) ([]ProblemLink, error) {
	return nil, ErrNotImplemented
}

func (s *SupportProblemCase) MarkTicketHandled(ticketID, conclusion string) error {
	return ErrNotImplemented
}

func (s *SupportProblemCase) TicketConclusion(ticketID string) (string, bool) {
	return "", false
}

func (s *SupportProblemCase) ProblemStatus(problemID string) (ProblemStatus, error) {
	return "", ErrNotImplemented
}

func (s *SupportProblemCase) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

func (s *SupportProblemCase) Restore(data []byte) error {
	return ErrNotImplemented
}
