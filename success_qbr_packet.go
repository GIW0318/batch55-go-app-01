package task

import "errors"

// PublishWindowSeconds is the time allowed between freezing data and publishing.
const PublishWindowSeconds int64 = 24 * 60 * 60

// MaxRevisionsPerCycle is the maximum number of revision packets per cycle.
const MaxRevisionsPerCycle = 3

var (
	ErrPacketNotFound        = errors.New("success: QBR packet not found")
	ErrPacketExists          = errors.New("success: QBR packet already exists")
	ErrPacketNotFrozen       = errors.New("success: QBR packet data is not frozen")
	ErrPacketNotPublished    = errors.New("success: QBR packet is not published")
	ErrPacketReadOnly        = errors.New("success: QBR packet is read-only")
	ErrAlreadyFrozen         = errors.New("success: QBR packet data is already frozen")
	ErrReferenceExists       = errors.New("success: data reference already exists")
	ErrReferenceNotFound     = errors.New("success: data reference not found")
	ErrReferenceAfterCutoff  = errors.New("success: data reference is later than the cutoff")
	ErrNoReferences          = errors.New("success: QBR packet has no data references")
	ErrReferenceInvalid      = errors.New("success: data reference is no longer valid")
	ErrNotVerified           = errors.New("success: data references have not been verified")
	ErrPublishWindowClosed   = errors.New("success: publish window has closed")
	ErrCycleAlreadyPublished = errors.New("success: cycle already has a published packet")
	ErrRevisionLimit         = errors.New("success: revision limit reached")
	ErrDiffRequired          = errors.New("success: revision requires a difference list")
	ErrCutoffNotAdvanced     = errors.New("success: revision cutoff must be later than the old packet")
	ErrUseSupersede          = errors.New("success: revision packets must be published through supersede")
	ErrNoPublishedPacket     = errors.New("success: cycle has no published packet")
	ErrNotRevision           = errors.New("success: packet is not a revision of the given packet")
)

var errNotImplemented = errors.New("success: not implemented")

// DataReference is one metric or file reference frozen into a QBR packet.
type DataReference struct {
	RefID    string
	Kind     string
	Name     string
	Version  string
	SourceAt int64
	Status   string
}

// ReferenceDiff describes how a revision differs from its predecessor.
type ReferenceDiff struct {
	RefID  string
	Change string
}

// QBRPacket is one QBR material package.
type QBRPacket struct {
	PacketID    string
	AccountID   string
	Cycle       string
	Status      string
	Version     int
	CutoffAt    int64
	FrozenAt    int64
	PublishedAt int64
	Supersedes  string
	References  []DataReference
	Diffs       []ReferenceDiff
	Verified    bool
}

// SourceExplanation explains where one reference came from.
type SourceExplanation struct {
	RefID    string
	Kind     string
	Name     string
	Version  string
	SourceAt int64
	CutoffAt int64
	Status   string
}

// SuccessQbrPacket owns QBR packets, their references and revisions.
type SuccessQbrPacket struct {
}

// NewSuccessQbrPacket creates an empty QBR packet service.
func NewSuccessQbrPacket() *SuccessQbrPacket {
	return &SuccessQbrPacket{}
}

// OpenPacket opens a draft QBR packet for one account and cycle.
func (s *SuccessQbrPacket) OpenPacket(packetID, accountID, cycle string) (*QBRPacket, error) {
	return nil, errNotImplemented
}

// FreezeData fixes the data cutoff of a draft packet.
func (s *SuccessQbrPacket) FreezeData(packetID string, cutoffAt, frozenAt int64) (*QBRPacket, error) {
	return nil, errNotImplemented
}

// AddReference adds a metric or file reference to a frozen packet.
func (s *SuccessQbrPacket) AddReference(packetID, refID, kind, name, version string, sourceAt int64) (*DataReference, error) {
	return nil, errNotImplemented
}

// VerifyReferences checks that every reference is valid and inside the cutoff.
func (s *SuccessQbrPacket) VerifyReferences(packetID string, now int64) error {
	return errNotImplemented
}

// PublishPacket publishes the first packet of a cycle.
func (s *SuccessQbrPacket) PublishPacket(packetID string, now int64) (*QBRPacket, error) {
	return nil, errNotImplemented
}

// RevisePacket creates a new revision packet from a published packet.
func (s *SuccessQbrPacket) RevisePacket(oldPacketID, newPacketID string, cutoffAt, frozenAt int64) (*QBRPacket, error) {
	return nil, errNotImplemented
}

// SetDiff attaches the difference list to a revision packet.
func (s *SuccessQbrPacket) SetDiff(packetID string, diffs []ReferenceDiff) error {
	return errNotImplemented
}

// Supersede makes a verified revision the published packet of its cycle.
func (s *SuccessQbrPacket) Supersede(packetID string, now int64) error {
	return errNotImplemented
}

// DiffVersions returns the difference list between two packet versions.
func (s *SuccessQbrPacket) DiffVersions(oldPacketID, newPacketID string) ([]ReferenceDiff, error) {
	return nil, errNotImplemented
}

// ArchivePacket archives a published or revised packet without deleting it.
func (s *SuccessQbrPacket) ArchivePacket(packetID string) (*QBRPacket, error) {
	return nil, errNotImplemented
}

// ExplainSource explains the source and cutoff of one reference.
func (s *SuccessQbrPacket) ExplainSource(packetID, refID string) (SourceExplanation, error) {
	return SourceExplanation{}, errNotImplemented
}

// Packet returns the current packet view.
func (s *SuccessQbrPacket) Packet(packetID string) (*QBRPacket, error) {
	return nil, errNotImplemented
}

// PublishedForCycle returns the published packet of an account and cycle.
func (s *SuccessQbrPacket) PublishedForCycle(accountID, cycle string) (*QBRPacket, error) {
	return nil, errNotImplemented
}
