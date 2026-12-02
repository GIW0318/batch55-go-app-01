package task

import (
	"errors"
	"sync"
)

// PublishWindowSeconds is the time allowed between freezing data and publishing.
const PublishWindowSeconds int64 = 24 * 60 * 60

// MaxRevisionsPerCycle is the maximum number of revision packets per cycle.
const MaxRevisionsPerCycle = 3

// Packet lifecycle statuses.
const (
	packetStatusDraft     = "draft"
	packetStatusFrozen    = "frozen"
	packetStatusPublished = "published"
	packetStatusRevised   = "revised"
	packetStatusArchived  = "archived"
)

// Data reference lifecycle statuses. A frozen reference is a valid traceable
// snapshot entry; any other status (for example "invalid" or "deleted") means
// the backing data file is gone and verification must fail.
const referenceStatusFrozen = "frozen"

// Derived diff change labels.
const (
	changeAdded   = "added"
	changeRemoved = "removed"
	changeUpdated = "updated"
)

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
//
// The aggregate enforces the "one current packet per account/cycle, every
// change recorded as a difference list" rule: packets move draft -> frozen ->
// published -> revised/archived, frozen reference snapshots are immutable, and
// later data can only enter a new revision packet.
type SuccessQbrPacket struct {
	mu      sync.Mutex
	packets map[string]*QBRPacket
}

// NewSuccessQbrPacket creates an empty QBR packet service.
func NewSuccessQbrPacket() *SuccessQbrPacket {
	return &SuccessQbrPacket{packets: make(map[string]*QBRPacket)}
}

func (s *SuccessQbrPacket) ensureStoreLocked() map[string]*QBRPacket {
	if s.packets == nil {
		s.packets = make(map[string]*QBRPacket)
	}
	return s.packets
}

func (s *SuccessQbrPacket) packetLocked(packetID string) (*QBRPacket, error) {
	packet, ok := s.ensureStoreLocked()[packetID]
	if !ok {
		return nil, ErrPacketNotFound
	}
	return packet, nil
}

// validateReferencesLocked checks the frozen reference snapshot against the
// packet cutoff. It requires a non-empty list whose entries all sit at or
// before the cutoff and still carry the frozen (valid) status.
func validateReferencesLocked(packet *QBRPacket) error {
	if len(packet.References) == 0 {
		return ErrNoReferences
	}
	for i := range packet.References {
		ref := &packet.References[i]
		if ref.SourceAt > packet.CutoffAt {
			return ErrReferenceAfterCutoff
		}
		if ref.Status != referenceStatusFrozen {
			return ErrReferenceInvalid
		}
	}
	return nil
}

// publishedForCycleLocked returns the current published packet of an
// account/cycle, optionally excluding one packet id (used for conflict checks).
func (s *SuccessQbrPacket) publishedForCycleLocked(accountID, cycle, excludeID string) *QBRPacket {
	for _, packet := range s.packets {
		if packet.AccountID == accountID &&
			packet.Cycle == cycle &&
			packet.Status == packetStatusPublished &&
			packet.PacketID != excludeID {
			return packet
		}
	}
	return nil
}

// revisionCountLocked counts revision packets (packets created via
// RevisePacket) belonging to one account/cycle.
func (s *SuccessQbrPacket) revisionCountLocked(accountID, cycle string) int {
	count := 0
	for _, packet := range s.packets {
		if packet.AccountID == accountID && packet.Cycle == cycle && packet.Supersedes != "" {
			count++
		}
	}
	return count
}

func cloneReferences(references []DataReference) []DataReference {
	if len(references) == 0 {
		return nil
	}
	cloned := make([]DataReference, len(references))
	copy(cloned, references)
	return cloned
}

func cloneDiffs(diffs []ReferenceDiff) []ReferenceDiff {
	if len(diffs) == 0 {
		return nil
	}
	cloned := make([]ReferenceDiff, len(diffs))
	copy(cloned, diffs)
	return cloned
}

// deriveReferenceDiffs compares two frozen reference snapshots and reports
// added, removed and updated entries in a stable order.
func deriveReferenceDiffs(oldReferences, newReferences []DataReference) []ReferenceDiff {
	oldByID := make(map[string]DataReference, len(oldReferences))
	for _, ref := range oldReferences {
		oldByID[ref.RefID] = ref
	}

	var diffs []ReferenceDiff
	present := make(map[string]bool, len(newReferences))
	for _, ref := range newReferences {
		present[ref.RefID] = true
		oldRef, exists := oldByID[ref.RefID]
		if !exists {
			diffs = append(diffs, ReferenceDiff{RefID: ref.RefID, Change: changeAdded})
			continue
		}
		if oldRef.Kind != ref.Kind ||
			oldRef.Name != ref.Name ||
			oldRef.Version != ref.Version ||
			oldRef.SourceAt != ref.SourceAt {
			diffs = append(diffs, ReferenceDiff{RefID: ref.RefID, Change: changeUpdated})
		}
	}
	for _, ref := range oldReferences {
		if !present[ref.RefID] {
			diffs = append(diffs, ReferenceDiff{RefID: ref.RefID, Change: changeRemoved})
		}
	}
	return diffs
}

// OpenPacket opens a draft QBR packet for one account and cycle.
// Multiple drafts may coexist for the same account/cycle; each packet starts
// at version 1.
func (s *SuccessQbrPacket) OpenPacket(packetID, accountID, cycle string) (*QBRPacket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	store := s.ensureStoreLocked()
	if _, exists := store[packetID]; exists {
		return nil, ErrPacketExists
	}
	packet := &QBRPacket{
		PacketID:  packetID,
		AccountID: accountID,
		Cycle:     cycle,
		Status:    packetStatusDraft,
		Version:   1,
	}
	store[packetID] = packet
	return packet, nil
}

// FreezeData fixes the data cutoff and freeze time of a draft packet. Once
// frozen the cutoff is locked and re-freezing is rejected.
func (s *SuccessQbrPacket) FreezeData(packetID string, cutoffAt, frozenAt int64) (*QBRPacket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	packet, err := s.packetLocked(packetID)
	if err != nil {
		return nil, err
	}
	switch packet.Status {
	case packetStatusDraft:
		packet.CutoffAt = cutoffAt
		packet.FrozenAt = frozenAt
		packet.Status = packetStatusFrozen
		return packet, nil
	case packetStatusFrozen:
		return nil, ErrAlreadyFrozen
	default:
		return nil, ErrPacketReadOnly
	}
}

// AddReference adds a metric or file reference to a frozen packet. The
// reference source time must not be later than the locked cutoff; the
// comparison uses the supplied source time only and is independent of any
// server clock. References are accepted only while the packet is frozen.
func (s *SuccessQbrPacket) AddReference(packetID, refID, kind, name, version string, sourceAt int64) (*DataReference, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	packet, err := s.packetLocked(packetID)
	if err != nil {
		return nil, err
	}
	if packet.Status != packetStatusFrozen {
		if packet.Status == packetStatusDraft {
			return nil, ErrPacketNotFrozen
		}
		return nil, ErrPacketReadOnly
	}
	if sourceAt > packet.CutoffAt {
		return nil, ErrReferenceAfterCutoff
	}
	for i := range packet.References {
		if packet.References[i].RefID == refID {
			return nil, ErrReferenceExists
		}
	}
	packet.References = append(packet.References, DataReference{
		RefID:    refID,
		Kind:     kind,
		Name:     name,
		Version:  version,
		SourceAt: sourceAt,
		Status:   referenceStatusFrozen,
	})
	return &packet.References[len(packet.References)-1], nil
}

// VerifyReferences checks that the reference list is non-empty, every
// reference belongs to the same locked cutoff boundary and none is invalid
// (for example because the backing file was deleted). On failure the packet
// stays frozen and is marked unverified so it cannot be published.
func (s *SuccessQbrPacket) VerifyReferences(packetID string, now int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	packet, err := s.packetLocked(packetID)
	if err != nil {
		return err
	}
	_ = now
	if err := validateReferencesLocked(packet); err != nil {
		packet.Verified = false
		return err
	}
	packet.Verified = true
	return nil
}

// PublishPacket publishes the first packet of a cycle. Only a non-revision
// frozen packet that passed verification and is inside the 24-hour publish
// window can become the single published packet of its account/cycle.
// Revision packets must go through RevisePacket + SetDiff + Supersede.
func (s *SuccessQbrPacket) PublishPacket(packetID string, now int64) (*QBRPacket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	packet, err := s.packetLocked(packetID)
	if err != nil {
		return nil, err
	}
	if packet.Supersedes != "" {
		return nil, ErrUseSupersede
	}
	switch packet.Status {
	case packetStatusPublished:
		return packet, nil
	case packetStatusDraft:
		return nil, ErrPacketNotFrozen
	case packetStatusFrozen:
	default:
		return nil, ErrPacketReadOnly
	}
	if now-packet.FrozenAt > PublishWindowSeconds {
		return nil, ErrPublishWindowClosed
	}
	if !packet.Verified {
		return nil, ErrNotVerified
	}
	if current := s.publishedForCycleLocked(packet.AccountID, packet.Cycle, packet.PacketID); current != nil {
		return nil, ErrCycleAlreadyPublished
	}

	packet.Status = packetStatusPublished
	packet.PublishedAt = now
	return packet, nil
}

// RevisePacket creates the next frozen revision from a published packet. The
// new cutoff must be later than the old one, the old reference snapshot is
// copied forward, and each account/cycle may have at most
// MaxRevisionsPerCycle revision packets. The old packet stays published until
// the revision is explicitly superseded.
func (s *SuccessQbrPacket) RevisePacket(oldPacketID, newPacketID string, cutoffAt, frozenAt int64) (*QBRPacket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	oldPacket, err := s.packetLocked(oldPacketID)
	if err != nil {
		return nil, err
	}
	store := s.ensureStoreLocked()
	if _, exists := store[newPacketID]; exists {
		return nil, ErrPacketExists
	}
	if oldPacket.Status != packetStatusPublished {
		return nil, ErrPacketNotPublished
	}
	if cutoffAt <= oldPacket.CutoffAt {
		return nil, ErrCutoffNotAdvanced
	}
	if s.revisionCountLocked(oldPacket.AccountID, oldPacket.Cycle) >= MaxRevisionsPerCycle {
		return nil, ErrRevisionLimit
	}

	revision := &QBRPacket{
		PacketID:   newPacketID,
		AccountID:  oldPacket.AccountID,
		Cycle:      oldPacket.Cycle,
		Status:     packetStatusFrozen,
		Version:    oldPacket.Version + 1,
		CutoffAt:   cutoffAt,
		FrozenAt:   frozenAt,
		Supersedes: oldPacketID,
		References: cloneReferences(oldPacket.References),
	}
	store[newPacketID] = revision
	return revision, nil
}

// SetDiff attaches the explicit difference list (added/removed/updated) of a
// revision against its predecessor. The list is required before Supersede.
// The manifest is only writable while the revision is still frozen.
func (s *SuccessQbrPacket) SetDiff(packetID string, diffs []ReferenceDiff) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	packet, err := s.packetLocked(packetID)
	if err != nil {
		return err
	}
	if packet.Status != packetStatusFrozen {
		return ErrPacketReadOnly
	}
	packet.Diffs = cloneDiffs(diffs)
	return nil
}

// Supersede validates a frozen revision (reference checks, verification
// flag, explicit diff list and publish window) and switches the cycle's
// current published packet to it. The predecessor becomes "revised" and
// read-only; the revision becomes the unique published packet.
func (s *SuccessQbrPacket) Supersede(packetID string, now int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	packet, err := s.packetLocked(packetID)
	if err != nil {
		return err
	}
	if packet.Supersedes == "" {
		return ErrNotRevision
	}
	switch packet.Status {
	case packetStatusPublished:
		return nil
	case packetStatusFrozen:
	default:
		return ErrPacketReadOnly
	}

	if err := validateReferencesLocked(packet); err != nil {
		packet.Verified = false
		return err
	}
	if !packet.Verified {
		return ErrNotVerified
	}
	if len(packet.Diffs) == 0 {
		return ErrDiffRequired
	}
	if now-packet.FrozenAt > PublishWindowSeconds {
		return ErrPublishWindowClosed
	}

	oldPacket, err := s.packetLocked(packet.Supersedes)
	if err != nil {
		return err
	}
	if current := s.publishedForCycleLocked(packet.AccountID, packet.Cycle, packet.PacketID); current != nil &&
		current.PacketID != oldPacket.PacketID {
		return ErrCycleAlreadyPublished
	}

	if oldPacket.Status == packetStatusPublished {
		oldPacket.Status = packetStatusRevised
	}
	packet.Status = packetStatusPublished
	packet.PublishedAt = now
	return nil
}

// DiffVersions returns the reference changes between a predecessor and its
// revision. The revision must declare the predecessor via Supersedes. When the
// revision carries an explicit difference manifest it is returned (the
// governed change list); otherwise the changes are derived from the two frozen
// reference snapshots.
func (s *SuccessQbrPacket) DiffVersions(oldPacketID, newPacketID string) ([]ReferenceDiff, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	oldPacket, err := s.packetLocked(oldPacketID)
	if err != nil {
		return nil, err
	}
	newPacket, err := s.packetLocked(newPacketID)
	if err != nil {
		return nil, err
	}
	if newPacket.Supersedes != oldPacketID {
		return nil, ErrNotRevision
	}
	if len(newPacket.Diffs) > 0 {
		return cloneDiffs(newPacket.Diffs), nil
	}
	return deriveReferenceDiffs(oldPacket.References, newPacket.References), nil
}

// ArchivePacket marks a packet as archived without deleting its record.
// Archived packets disappear from PublishedForCycle but remain readable via
// Packet and ExplainSource and can no longer be revised or extended.
func (s *SuccessQbrPacket) ArchivePacket(packetID string) (*QBRPacket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	packet, err := s.packetLocked(packetID)
	if err != nil {
		return nil, err
	}
	packet.Status = packetStatusArchived
	return packet, nil
}

// ExplainSource explains the source and cutoff of one reference, including for
// published, revised and archived packets whose history must stay traceable.
func (s *SuccessQbrPacket) ExplainSource(packetID, refID string) (SourceExplanation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	packet, err := s.packetLocked(packetID)
	if err != nil {
		return SourceExplanation{}, err
	}
	for _, ref := range packet.References {
		if ref.RefID == refID {
			return SourceExplanation{
				RefID:    ref.RefID,
				Kind:     ref.Kind,
				Name:     ref.Name,
				Version:  ref.Version,
				SourceAt: ref.SourceAt,
				CutoffAt: packet.CutoffAt,
				Status:   ref.Status,
			}, nil
		}
	}
	return SourceExplanation{}, ErrReferenceNotFound
}

// Packet returns the current packet view.
func (s *SuccessQbrPacket) Packet(packetID string) (*QBRPacket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.packetLocked(packetID)
}

// PublishedForCycle returns the published packet of an account and cycle.
// It returns ErrNoPublishedPacket when the cycle currently has no published
// packet (for example because the only one was archived).
func (s *SuccessQbrPacket) PublishedForCycle(accountID, cycle string) (*QBRPacket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	packet := s.publishedForCycleLocked(accountID, cycle, "")
	if packet == nil {
		return nil, ErrNoPublishedPacket
	}
	return packet, nil
}
