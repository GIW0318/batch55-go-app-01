package task

import "errors"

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
)

var errNotImplemented = errors.New("support: not implemented")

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

// SupportTicketMergeSplit owns tickets, merge cases, split drafts and lineage.
type SupportTicketMergeSplit struct {
}

// NewSupportTicketMergeSplit creates an empty merge and split service.
func NewSupportTicketMergeSplit() *SupportTicketMergeSplit {
	return &SupportTicketMergeSplit{}
}

// OpenTicket creates an open ticket with a writable SLA ledger.
func (s *SupportTicketMergeSplit) OpenTicket(id, subject string, openedAt, slaSeconds int64) (*Ticket, error) {
	return nil, errNotImplemented
}

// AppendMessage adds a message and returns its global sequence number.
func (s *SupportTicketMergeSplit) AppendMessage(ticketID, body string, receivedAt int64) (*Message, error) {
	return nil, errNotImplemented
}

// OpenMerge opens a merge case over the given member tickets.
func (s *SupportTicketMergeSplit) OpenMerge(caseID string, memberIDs []string) (*MergeCase, error) {
	return nil, errNotImplemented
}

// SelectSurvivor selects the single master ticket of a merge case.
func (s *SupportTicketMergeSplit) SelectSurvivor(caseID, ticketID string) error {
	return errNotImplemented
}

// Merge folds the member tickets into the selected master ticket.
func (s *SupportTicketMergeSplit) Merge(caseID string) (*MergeCase, error) {
	return nil, errNotImplemented
}

// OpenSplit opens a draft for cutting a child out of a master ticket.
func (s *SupportTicketMergeSplit) OpenSplit(splitID, masterID, childID string) (*SplitDraft, error) {
	return nil, errNotImplemented
}

// AssignCutpoint sets the message sequence that separates parent history from
// the messages that move to the child ticket.
func (s *SupportTicketMergeSplit) AssignCutpoint(splitID string, cutpoint int) error {
	return errNotImplemented
}

// Split executes a split draft and returns the new child ticket.
func (s *SupportTicketMergeSplit) Split(splitID string) (*Ticket, error) {
	return nil, errNotImplemented
}

// Lineage returns the lineage path of a ticket.
func (s *SupportTicketMergeSplit) Lineage(ticketID string) ([]LineageNode, error) {
	return nil, errNotImplemented
}

// Ticket returns the current ticket view.
func (s *SupportTicketMergeSplit) Ticket(ticketID string) (*Ticket, error) {
	return nil, errNotImplemented
}

// Messages returns the messages currently visible on a ticket.
func (s *SupportTicketMergeSplit) Messages(ticketID string) ([]Message, error) {
	return nil, errNotImplemented
}

// SLA returns the SLA ledger of a ticket.
func (s *SupportTicketMergeSplit) SLA(ticketID string) (SLARecord, error) {
	return SLARecord{}, errNotImplemented
}

// ConsumeSLA advances the SLA clock of a writable ticket.
func (s *SupportTicketMergeSplit) ConsumeSLA(ticketID string, seconds int64) error {
	return errNotImplemented
}
