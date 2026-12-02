package task

import (
	"errors"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrNoChanges        = errors.New("correction has no changed fields")
	ErrFieldNotFound    = errors.New("field not found")
	ErrPatchNotFound    = errors.New("correction patch not found")
	ErrPatchNotApplied  = errors.New("patch not applied to the master record")
	ErrSequenceConflict = errors.New("field patch sequence conflict")
	ErrReplicaNotFound  = errors.New("replica not found")
	ErrReplicaExists    = errors.New("replica already exists")
	ErrMappingNotFound  = errors.New("mapping version not found")
	ErrMappingVersion   = errors.New("mapping version must increase")
	ErrBadSnapshot      = errors.New("malformed privacy snapshot")
)

// PatchState is the application state of one correction patch.
type PatchState string

const (
	PatchStatePending        PatchState = "pending"
	PatchStateMasterApplied  PatchState = "master_applied"
	PatchStateReplicaApplied PatchState = "replica_applied"
	PatchStateReplicaGap     PatchState = "replica_gap"
)

// FieldMapping maps source profile fields to the field names of one replica.
type FieldMapping struct {
	Version int
	Fields  map[string]string
}

// CorrectionPatch is the minimal set of changed fields for one request.
type CorrectionPatch struct {
	PatchID        string
	RequestID      string
	Sequence       int
	Fields         []string
	Values         map[string]string
	MappingVersion int
	State          PatchState
}

// FieldGap records one field that a replica mapping could not replay.
type FieldGap struct {
	PatchID        string
	ReplicaID      string
	Field          string
	MappingVersion int
	Reason         string
}

// ReplicaResult is the replay outcome of one patch on one replica.
type ReplicaResult struct {
	ReplicaID     string
	State         PatchState
	AppliedFields []string
	Gaps          []FieldGap
}

// MasterView is the exported state of the master profile.
type MasterView struct {
	RecordID string
	Fields   map[string]string
	Versions map[string]int
}

// PrivacyFieldPatchReplay owns the master profile, field versions and replicas.
type PrivacyFieldPatchReplay struct {
}

// NewPrivacyFieldPatchReplay builds a master profile with its initial mappings.
func NewPrivacyFieldPatchReplay(recordID string, fields map[string]string, mappings []FieldMapping) (*PrivacyFieldPatchReplay, error) {
	return &PrivacyFieldPatchReplay{}, nil
}

// AddReplica registers one derived copy with its own mapping version.
func (p *PrivacyFieldPatchReplay) AddReplica(replicaID string, mappingVersion int, fields map[string]string) error {
	return errNotImplemented
}

// SetReplicaMapping upgrades the mapping version a replica replays with.
func (p *PrivacyFieldPatchReplay) SetReplicaMapping(replicaID string, mappingVersion int) error {
	return errNotImplemented
}

// SubmitCorrection turns one correction request into a minimal field patch.
func (p *PrivacyFieldPatchReplay) SubmitCorrection(requestID string, sequence int, changes map[string]string) (CorrectionPatch, error) {
	return CorrectionPatch{}, errNotImplemented
}

// ApplyToMaster applies one patch to the master record field by field.
func (p *PrivacyFieldPatchReplay) ApplyToMaster(patchID string) (MasterView, error) {
	return MasterView{}, errNotImplemented
}

// ApplyToReplicas replays one patch on every derived copy.
func (p *PrivacyFieldPatchReplay) ApplyToReplicas(patchID string) ([]ReplicaResult, error) {
	return nil, errNotImplemented
}

// FieldVersion returns the current master version of one field.
func (p *PrivacyFieldPatchReplay) FieldVersion(field string) (int, error) {
	return 0, errNotImplemented
}

// MasterField returns one master field and its version.
func (p *PrivacyFieldPatchReplay) MasterField(field string) (string, int, error) {
	return "", 0, errNotImplemented
}

// ReplicaField returns one field value of one replica.
func (p *PrivacyFieldPatchReplay) ReplicaField(replicaID, field string) (string, error) {
	return "", errNotImplemented
}

// Patch returns one patch by id.
func (p *PrivacyFieldPatchReplay) Patch(patchID string) (CorrectionPatch, bool) {
	return CorrectionPatch{}, false
}

// PatchesFor returns the patches created for one correction request.
func (p *PrivacyFieldPatchReplay) PatchesFor(requestID string) []CorrectionPatch {
	return nil
}

// Gaps returns the field-level mapping gaps of one replica.
func (p *PrivacyFieldPatchReplay) Gaps(replicaID string) []FieldGap {
	return nil
}

// UpgradeMapping installs a newer mapping version for later patches.
func (p *PrivacyFieldPatchReplay) UpgradeMapping(version int, fields map[string]string) error {
	return errNotImplemented
}

// Snapshot serialises the master, replicas, patches and gaps.
func (p *PrivacyFieldPatchReplay) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the service content with a snapshot payload.
func (p *PrivacyFieldPatchReplay) Restore(data []byte) error {
	return errNotImplemented
}
