package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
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

type replicaState struct {
	mappingVersion int
	fields         map[string]string
}

type replicaReplay struct {
	appliedFields []string
	gaps          []FieldGap
}

// PrivacyFieldPatchReplay owns the master profile, field versions and replicas.
type PrivacyFieldPatchReplay struct {
	mu sync.RWMutex

	recordID       string
	masterFields   map[string]string
	masterVersions map[string]int

	mappings              map[int]map[string]string
	latestMappingVersion  int
	hasMapping            bool
	replicas              map[string]*replicaState
	replicaOrder          []string
	patches               map[string]CorrectionPatch
	patchOrder            []string
	requestPatches        map[string][]string
	idempotency           map[string]string
	nextPatchID           int
	masterApplied         map[string]bool
	fieldAppliedSequences map[string]int
	replays               map[string]map[string]replicaReplay
	gaps                  map[string][]FieldGap
}

// NewPrivacyFieldPatchReplay builds a master profile with its initial mappings.
func NewPrivacyFieldPatchReplay(recordID string, fields map[string]string, mappings []FieldMapping) (*PrivacyFieldPatchReplay, error) {
	p := &PrivacyFieldPatchReplay{
		recordID:              recordID,
		masterFields:          cloneStringMap(fields),
		masterVersions:        make(map[string]int),
		mappings:              make(map[int]map[string]string),
		replicas:              make(map[string]*replicaState),
		patches:               make(map[string]CorrectionPatch),
		requestPatches:        make(map[string][]string),
		idempotency:           make(map[string]string),
		nextPatchID:           1,
		masterApplied:         make(map[string]bool),
		fieldAppliedSequences: make(map[string]int),
		replays:               make(map[string]map[string]replicaReplay),
		gaps:                  make(map[string][]FieldGap),
	}
	for field := range p.masterFields {
		p.masterVersions[field] = 1
	}

	for _, mapping := range mappings {
		if p.hasMapping && mapping.Version <= p.latestMappingVersion {
			return nil, ErrMappingVersion
		}
		for field := range mapping.Fields {
			if _, ok := p.masterFields[field]; !ok {
				return nil, ErrFieldNotFound
			}
		}
		p.mappings[mapping.Version] = cloneStringMap(mapping.Fields)
		p.latestMappingVersion = mapping.Version
		p.hasMapping = true
	}
	return p, nil
}

// AddReplica registers one derived copy with its own mapping version.
func (p *PrivacyFieldPatchReplay) AddReplica(replicaID string, mappingVersion int, fields map[string]string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, ok := p.replicas[replicaID]; ok {
		return ErrReplicaExists
	}
	if _, ok := p.mappings[mappingVersion]; !ok {
		return ErrMappingNotFound
	}
	p.replicas[replicaID] = &replicaState{
		mappingVersion: mappingVersion,
		fields:         cloneStringMap(fields),
	}
	p.replicaOrder = append(p.replicaOrder, replicaID)
	return nil
}

// SetReplicaMapping upgrades the mapping version a replica replays with.
func (p *PrivacyFieldPatchReplay) SetReplicaMapping(replicaID string, mappingVersion int) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	replica, ok := p.replicas[replicaID]
	if !ok {
		return ErrReplicaNotFound
	}
	if _, ok := p.mappings[mappingVersion]; !ok {
		return ErrMappingNotFound
	}
	replica.mappingVersion = mappingVersion
	return nil
}

// SubmitCorrection turns one correction request into a minimal field patch.
func (p *PrivacyFieldPatchReplay) SubmitCorrection(requestID string, sequence int, changes map[string]string) (CorrectionPatch, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for field := range changes {
		if _, ok := p.masterFields[field]; !ok {
			return CorrectionPatch{}, ErrFieldNotFound
		}
	}

	inputFields := sortedKeys(changes)
	changedFields := make([]string, 0, len(changes))
	for field, value := range changes {
		if p.masterFields[field] != value {
			changedFields = append(changedFields, field)
		}
	}
	sort.Strings(changedFields)

	key := correctionKey(requestID, changedFields)
	if _, ok := p.idempotency[key]; ok {
		return clonePatch(p.patches[p.idempotency[key]]), nil
	}

	if len(changedFields) == 0 {
		// A retry after the master was already updated can legitimately have
		// no differences left. Return the prior patch when its field set and
		// values are exactly the retried correction. For a request with one
		// generated patch, unchanged fields supplied alongside the retried
		// change are ignored just as they were when the patch was created.
		for _, patchID := range p.requestPatches[requestID] {
			patch := p.patches[patchID]
			if sameStringSet(patch.Fields, inputFields) && samePatchValues(patch, changes) {
				return clonePatch(patch), nil
			}
		}
		if ids := p.requestPatches[requestID]; len(ids) == 1 {
			patch := p.patches[ids[0]]
			if fieldSetContained(patch.Fields, inputFields) && samePatchValues(patch, changes) {
				return clonePatch(patch), nil
			}
		}
		return CorrectionPatch{}, ErrNoChanges
	}

	if !p.hasMapping {
		return CorrectionPatch{}, ErrMappingNotFound
	}

	if previousIDs := p.requestPatches[requestID]; len(previousIDs) > 0 {
		lastSequence := p.patches[previousIDs[len(previousIDs)-1]].Sequence
		if sequence <= lastSequence {
			sequence = lastSequence + 1
		}
	}

	patchID := "patch-" + strconv.Itoa(p.nextPatchID)
	p.nextPatchID++

	values := make(map[string]string, len(changedFields))
	for _, field := range changedFields {
		values[field] = changes[field]
	}
	patch := CorrectionPatch{
		PatchID:        patchID,
		RequestID:      requestID,
		Sequence:       sequence,
		Fields:         append([]string(nil), changedFields...),
		Values:         values,
		MappingVersion: p.latestMappingVersion,
		State:          PatchStatePending,
	}

	p.patches[patchID] = patch
	p.patchOrder = append(p.patchOrder, patchID)
	p.requestPatches[requestID] = append(p.requestPatches[requestID], patchID)
	p.idempotency[key] = patchID
	return clonePatch(patch), nil
}

// ApplyToMaster applies one patch to the master record field by field.
func (p *PrivacyFieldPatchReplay) ApplyToMaster(patchID string) (MasterView, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	patch, ok := p.patches[patchID]
	if !ok {
		return MasterView{}, ErrPatchNotFound
	}
	if p.masterApplied[patchID] {
		return p.masterViewLocked(), nil
	}

	for _, field := range patch.Fields {
		if _, ok := p.masterFields[field]; !ok {
			return MasterView{}, ErrFieldNotFound
		}
		if appliedSequence, ok := p.fieldAppliedSequences[field]; ok && patch.Sequence <= appliedSequence {
			return MasterView{}, ErrSequenceConflict
		}
	}

	for _, field := range patch.Fields {
		p.masterFields[field] = patch.Values[field]
		p.masterVersions[field]++
		p.fieldAppliedSequences[field] = patch.Sequence
	}
	p.masterApplied[patchID] = true
	patch.State = laterPatchState(patch.State, PatchStateMasterApplied)
	p.patches[patchID] = patch
	return p.masterViewLocked(), nil
}

// ApplyToReplicas replays one patch on every derived copy.
func (p *PrivacyFieldPatchReplay) ApplyToReplicas(patchID string) ([]ReplicaResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	patch, ok := p.patches[patchID]
	if !ok {
		return nil, ErrPatchNotFound
	}
	if !p.masterApplied[patchID] {
		return nil, ErrPatchNotApplied
	}

	results := make([]ReplicaResult, 0, len(p.replicaOrder))
	for _, replicaID := range p.replicaOrder {
		replica := p.replicas[replicaID]
		if replay, ok := p.replayFor(patchID, replicaID); ok {
			results = append(results, resultFromReplay(replicaID, replay))
			continue
		}

		effectiveVersion := replica.mappingVersion
		if effectiveVersion > patch.MappingVersion {
			effectiveVersion = patch.MappingVersion
		}

		appliedFields := make([]string, 0, len(patch.Fields))
		gaps := make([]FieldGap, 0, len(patch.Fields))
		mapping, mappingExists := p.mappings[effectiveVersion]
		for _, field := range patch.Fields {
			targetField, mapped := mapping[field]
			if !mappingExists || !mapped || targetField == "" {
				gaps = append(gaps, FieldGap{
					PatchID:        patchID,
					ReplicaID:      replicaID,
					Field:          field,
					MappingVersion: effectiveVersion,
					Reason:         "field is absent from the effective mapping",
				})
				continue
			}
			replica.fields[targetField] = patch.Values[field]
			appliedFields = append(appliedFields, field)
		}

		replay := replicaReplay{
			appliedFields: append([]string(nil), appliedFields...),
			gaps:          append([]FieldGap(nil), gaps...),
		}
		if _, ok := p.replays[patchID]; !ok {
			p.replays[patchID] = make(map[string]replicaReplay)
		}
		p.replays[patchID][replicaID] = replay
		p.gaps[replicaID] = append(p.gaps[replicaID], gaps...)
		results = append(results, resultFromReplay(replicaID, replay))
	}

	hasGap := false
	for _, replay := range p.replays[patchID] {
		if len(replay.gaps) > 0 {
			hasGap = true
			break
		}
	}
	if hasGap {
		patch.State = laterPatchState(patch.State, PatchStateReplicaGap)
	} else {
		patch.State = laterPatchState(patch.State, PatchStateReplicaApplied)
	}
	p.patches[patchID] = patch
	return results, nil
}

// FieldVersion returns the current master version of one field.
func (p *PrivacyFieldPatchReplay) FieldVersion(field string) (int, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	version, ok := p.masterVersions[field]
	if !ok {
		return 0, ErrFieldNotFound
	}
	return version, nil
}

// MasterField returns one master field and its version.
func (p *PrivacyFieldPatchReplay) MasterField(field string) (string, int, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	value, ok := p.masterFields[field]
	if !ok {
		return "", 0, ErrFieldNotFound
	}
	version, ok := p.masterVersions[field]
	if !ok {
		return "", 0, ErrFieldNotFound
	}
	return value, version, nil
}

// ReplicaField returns one field value of one replica.
func (p *PrivacyFieldPatchReplay) ReplicaField(replicaID, field string) (string, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	replica, ok := p.replicas[replicaID]
	if !ok {
		return "", ErrReplicaNotFound
	}
	if value, ok := replica.fields[field]; ok {
		return value, nil
	}
	if mapping, ok := p.mappings[replica.mappingVersion]; ok {
		if target, mapped := mapping[field]; mapped && target != "" {
			if value, ok := replica.fields[target]; ok {
				return value, nil
			}
		}
	}
	return "", ErrFieldNotFound
}

// Patch returns one patch by id.
func (p *PrivacyFieldPatchReplay) Patch(patchID string) (CorrectionPatch, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	patch, ok := p.patches[patchID]
	if !ok {
		return CorrectionPatch{}, false
	}
	return clonePatch(patch), true
}

// PatchesFor returns the patches created for one correction request.
func (p *PrivacyFieldPatchReplay) PatchesFor(requestID string) []CorrectionPatch {
	p.mu.RLock()
	defer p.mu.RUnlock()

	ids := p.requestPatches[requestID]
	patches := make([]CorrectionPatch, 0, len(ids))
	for _, patchID := range ids {
		patches = append(patches, clonePatch(p.patches[patchID]))
	}
	return patches
}

// Gaps returns the field-level mapping gaps of one replica.
func (p *PrivacyFieldPatchReplay) Gaps(replicaID string) []FieldGap {
	p.mu.RLock()
	defer p.mu.RUnlock()

	gaps := p.gaps[replicaID]
	if len(gaps) == 0 {
		return []FieldGap{}
	}
	result := make([]FieldGap, len(gaps))
	copy(result, gaps)
	return result
}

// UpgradeMapping installs a newer mapping version for later patches.
func (p *PrivacyFieldPatchReplay) UpgradeMapping(version int, fields map[string]string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.hasMapping && version <= p.latestMappingVersion {
		return ErrMappingVersion
	}
	for field := range fields {
		if _, ok := p.masterFields[field]; !ok {
			return ErrFieldNotFound
		}
	}
	p.mappings[version] = cloneStringMap(fields)
	p.latestMappingVersion = version
	p.hasMapping = true
	return nil
}

type snapshotState struct {
	RecordID              string                               `json:"record_id"`
	MasterFields          map[string]string                    `json:"master_fields"`
	MasterVersions        map[string]int                       `json:"master_versions"`
	Mappings              map[int]map[string]string            `json:"mappings"`
	LatestMappingVersion  int                                  `json:"latest_mapping_version"`
	HasMapping            bool                                 `json:"has_mapping"`
	Replicas              map[string]replicaSnapshot           `json:"replicas"`
	ReplicaOrder          []string                             `json:"replica_order"`
	Patches               map[string]CorrectionPatch           `json:"patches"`
	PatchOrder            []string                             `json:"patch_order"`
	RequestPatches        map[string][]string                  `json:"request_patches"`
	Idempotency           map[string]string                    `json:"idempotency"`
	NextPatchID           int                                  `json:"next_patch_id"`
	MasterApplied         map[string]bool                      `json:"master_applied"`
	FieldAppliedSequences map[string]int                       `json:"field_applied_sequences"`
	Replays               map[string]map[string]replaySnapshot `json:"replays"`
	Gaps                  map[string][]FieldGap                `json:"gaps"`
}

type replicaSnapshot struct {
	MappingVersion int               `json:"mapping_version"`
	Fields         map[string]string `json:"fields"`
}

type replaySnapshot struct {
	AppliedFields []string   `json:"applied_fields"`
	Gaps          []FieldGap `json:"gaps"`
}

type snapshotEnvelope struct {
	Magic    string          `json:"magic"`
	Version  int             `json:"version"`
	Checksum string          `json:"checksum"`
	State    json.RawMessage `json:"state"`
}

const (
	snapshotMagic   = "privacy-field-patch-replay"
	snapshotVersion = 1
)

// Snapshot serialises the master, replicas, patches and gaps.
func (p *PrivacyFieldPatchReplay) Snapshot() ([]byte, error) {
	p.mu.RLock()
	state := p.snapshotStateLocked()
	p.mu.RUnlock()

	stateBytes, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(stateBytes)
	envelope := snapshotEnvelope{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Checksum: hex.EncodeToString(sum[:]),
		State:    stateBytes,
	}
	return json.Marshal(envelope)
}

// Restore replaces the service content with a snapshot payload.
func (p *PrivacyFieldPatchReplay) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion || len(envelope.State) == 0 {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.State)
	if !strings.EqualFold(envelope.Checksum, hex.EncodeToString(sum[:])) {
		return ErrBadSnapshot
	}

	var state snapshotState
	if err := json.Unmarshal(envelope.State, &state); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshotState(&state); err != nil {
		return ErrBadSnapshot
	}
	normalizeSnapshotState(&state)

	p.mu.Lock()
	defer p.mu.Unlock()
	p.recordID = state.RecordID
	p.masterFields = cloneStringMap(state.MasterFields)
	p.masterVersions = cloneIntMap(state.MasterVersions)
	p.mappings = cloneMappings(state.Mappings)
	p.latestMappingVersion = state.LatestMappingVersion
	p.hasMapping = state.HasMapping
	p.replicas = make(map[string]*replicaState, len(state.Replicas))
	for replicaID, replica := range state.Replicas {
		p.replicas[replicaID] = &replicaState{
			mappingVersion: replica.MappingVersion,
			fields:         cloneStringMap(replica.Fields),
		}
	}
	p.replicaOrder = append([]string(nil), state.ReplicaOrder...)
	p.patches = clonePatches(state.Patches)
	p.patchOrder = append([]string(nil), state.PatchOrder...)
	p.requestPatches = cloneStringSliceMap(state.RequestPatches)
	p.idempotency = cloneStringMap(state.Idempotency)
	p.nextPatchID = state.NextPatchID
	p.masterApplied = cloneBoolMap(state.MasterApplied)
	p.fieldAppliedSequences = cloneIntMap(state.FieldAppliedSequences)
	p.replays = cloneSnapshotReplays(state.Replays)
	p.gaps = cloneGaps(state.Gaps)
	return nil
}

func (p *PrivacyFieldPatchReplay) masterViewLocked() MasterView {
	return MasterView{
		RecordID: p.recordID,
		Fields:   cloneStringMap(p.masterFields),
		Versions: cloneIntMap(p.masterVersions),
	}
}

func (p *PrivacyFieldPatchReplay) replayFor(patchID, replicaID string) (replicaReplay, bool) {
	byReplica, ok := p.replays[patchID]
	if !ok {
		return replicaReplay{}, false
	}
	replay, ok := byReplica[replicaID]
	return replay, ok
}

func resultFromReplay(replicaID string, replay replicaReplay) ReplicaResult {
	state := PatchStateReplicaApplied
	if len(replay.gaps) > 0 {
		state = PatchStateReplicaGap
	}
	return ReplicaResult{
		ReplicaID:     replicaID,
		State:         state,
		AppliedFields: cloneStrings(replay.appliedFields),
		Gaps:          cloneFieldGaps(replay.gaps),
	}
}

func laterPatchState(current, next PatchState) PatchState {
	if patchStateRank(next) > patchStateRank(current) {
		return next
	}
	return current
}

func patchStateRank(state PatchState) int {
	switch state {
	case PatchStatePending:
		return 0
	case PatchStateMasterApplied:
		return 1
	case PatchStateReplicaApplied:
		return 2
	case PatchStateReplicaGap:
		return 3
	default:
		return 0
	}
}

func correctionKey(requestID string, fields []string) string {
	return requestID + "\x1f" + strings.Join(fields, "\x1e")
}

func sortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func fieldSetContained(subset, superset []string) bool {
	if len(subset) > len(superset) {
		return false
	}
	inSuperset := make(map[string]bool, len(superset))
	for _, field := range superset {
		inSuperset[field] = true
	}
	for _, field := range subset {
		if !inSuperset[field] {
			return false
		}
	}
	return true
}

func samePatchValues(patch CorrectionPatch, changes map[string]string) bool {
	if len(patch.Values) != len(changes) {
		return false
	}
	for field, value := range patch.Values {
		if changes[field] != value {
			return false
		}
	}
	return true
}

func (p *PrivacyFieldPatchReplay) snapshotStateLocked() snapshotState {
	state := snapshotState{
		RecordID:              p.recordID,
		MasterFields:          cloneStringMap(p.masterFields),
		MasterVersions:        cloneIntMap(p.masterVersions),
		Mappings:              cloneMappings(p.mappings),
		LatestMappingVersion:  p.latestMappingVersion,
		HasMapping:            p.hasMapping,
		Replicas:              make(map[string]replicaSnapshot, len(p.replicas)),
		ReplicaOrder:          append([]string(nil), p.replicaOrder...),
		Patches:               clonePatches(p.patches),
		PatchOrder:            append([]string(nil), p.patchOrder...),
		RequestPatches:        cloneStringSliceMap(p.requestPatches),
		Idempotency:           cloneStringMap(p.idempotency),
		NextPatchID:           p.nextPatchID,
		MasterApplied:         cloneBoolMap(p.masterApplied),
		FieldAppliedSequences: cloneIntMap(p.fieldAppliedSequences),
		Replays:               snapshotReplays(p.replays),
		Gaps:                  cloneGaps(p.gaps),
	}
	for replicaID, replica := range p.replicas {
		state.Replicas[replicaID] = replicaSnapshot{
			MappingVersion: replica.mappingVersion,
			Fields:         cloneStringMap(replica.fields),
		}
	}
	return state
}

func validateSnapshotState(state *snapshotState) error {
	if state.NextPatchID <= 0 {
		return ErrBadSnapshot
	}
	if len(state.MasterVersions) != len(state.MasterFields) {
		return ErrBadSnapshot
	}
	for field := range state.MasterFields {
		version, ok := state.MasterVersions[field]
		if !ok || version < 1 {
			return ErrBadSnapshot
		}
	}
	for field := range state.MasterVersions {
		if _, ok := state.MasterFields[field]; !ok {
			return ErrBadSnapshot
		}
	}

	if state.HasMapping {
		if _, ok := state.Mappings[state.LatestMappingVersion]; !ok {
			return ErrBadSnapshot
		}
	} else if len(state.Mappings) != 0 {
		return ErrBadSnapshot
	}
	for _, mapping := range state.Mappings {
		for field := range mapping {
			if _, ok := state.MasterFields[field]; !ok {
				return ErrBadSnapshot
			}
		}
	}

	if len(state.ReplicaOrder) != len(state.Replicas) {
		return ErrBadSnapshot
	}
	seenReplicas := make(map[string]bool, len(state.ReplicaOrder))
	for _, replicaID := range state.ReplicaOrder {
		if seenReplicas[replicaID] {
			return ErrBadSnapshot
		}
		seenReplicas[replicaID] = true
		replica, ok := state.Replicas[replicaID]
		if !ok {
			return ErrBadSnapshot
		}
		if _, ok := state.Mappings[replica.MappingVersion]; !ok {
			return ErrBadSnapshot
		}
	}
	for replicaID := range state.Replicas {
		if !seenReplicas[replicaID] {
			return ErrBadSnapshot
		}
	}

	if len(state.PatchOrder) != len(state.Patches) {
		return ErrBadSnapshot
	}
	seenPatches := make(map[string]bool, len(state.PatchOrder))
	for _, patchID := range state.PatchOrder {
		if seenPatches[patchID] {
			return ErrBadSnapshot
		}
		seenPatches[patchID] = true
		patch, ok := state.Patches[patchID]
		if !ok || patch.PatchID != patchID {
			return ErrBadSnapshot
		}
		if len(patch.Fields) == 0 {
			return ErrBadSnapshot
		}
		for index, field := range patch.Fields {
			if field == "" {
				return ErrBadSnapshot
			}
			if index > 0 && patch.Fields[index-1] >= field {
				return ErrBadSnapshot
			}
			if _, ok := patch.Values[field]; !ok {
				return ErrBadSnapshot
			}
			if _, ok := state.MasterFields[field]; !ok {
				return ErrBadSnapshot
			}
		}
		if len(patch.Values) != len(patch.Fields) {
			return ErrBadSnapshot
		}
		switch patch.State {
		case PatchStatePending, PatchStateMasterApplied, PatchStateReplicaApplied, PatchStateReplicaGap:
		default:
			return ErrBadSnapshot
		}
	}
	for patchID := range state.Patches {
		if !seenPatches[patchID] {
			return ErrBadSnapshot
		}
	}

	for patchID, patch := range state.Patches {
		ids := state.RequestPatches[patch.RequestID]
		found := false
		for _, requestPatchID := range ids {
			if requestPatchID == patchID {
				found = true
				break
			}
		}
		if !found {
			return ErrBadSnapshot
		}
	}
	for requestID, ids := range state.RequestPatches {
		for _, patchID := range ids {
			patch, ok := state.Patches[patchID]
			if !ok || patch.RequestID != requestID {
				return ErrBadSnapshot
			}
		}
	}
	for _, patchID := range state.Idempotency {
		if _, ok := state.Patches[patchID]; !ok {
			return ErrBadSnapshot
		}
	}
	for patchID := range state.MasterApplied {
		if _, ok := state.Patches[patchID]; !ok {
			return ErrBadSnapshot
		}
	}
	for field := range state.FieldAppliedSequences {
		if _, ok := state.MasterFields[field]; !ok {
			return ErrBadSnapshot
		}
	}
	for patchID, byReplica := range state.Replays {
		if _, ok := state.Patches[patchID]; !ok {
			return ErrBadSnapshot
		}
		for replicaID, replay := range byReplica {
			if _, ok := state.Replicas[replicaID]; !ok {
				return ErrBadSnapshot
			}
			for _, gap := range replay.Gaps {
				if gap.PatchID != patchID || gap.ReplicaID != replicaID {
					return ErrBadSnapshot
				}
			}
		}
	}
	for replicaID, gaps := range state.Gaps {
		if _, ok := state.Replicas[replicaID]; !ok {
			return ErrBadSnapshot
		}
		for _, gap := range gaps {
			if gap.ReplicaID != replicaID {
				return ErrBadSnapshot
			}
			if _, ok := state.Patches[gap.PatchID]; !ok {
				return ErrBadSnapshot
			}
		}
	}
	return nil
}

func normalizeSnapshotState(state *snapshotState) {
	if state.MasterFields == nil {
		state.MasterFields = make(map[string]string)
	}
	if state.MasterVersions == nil {
		state.MasterVersions = make(map[string]int)
	}
	if state.Mappings == nil {
		state.Mappings = make(map[int]map[string]string)
	}
	if state.Replicas == nil {
		state.Replicas = make(map[string]replicaSnapshot)
	}
	if state.Patches == nil {
		state.Patches = make(map[string]CorrectionPatch)
	}
	if state.RequestPatches == nil {
		state.RequestPatches = make(map[string][]string)
	}
	if state.Idempotency == nil {
		state.Idempotency = make(map[string]string)
	}
	if state.MasterApplied == nil {
		state.MasterApplied = make(map[string]bool)
	}
	if state.FieldAppliedSequences == nil {
		state.FieldAppliedSequences = make(map[string]int)
	}
	if state.Replays == nil {
		state.Replays = make(map[string]map[string]replaySnapshot)
	}
	if state.Gaps == nil {
		state.Gaps = make(map[string][]FieldGap)
	}
}

func cloneStringMap(source map[string]string) map[string]string {
	if source == nil {
		return map[string]string{}
	}
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func cloneIntMap(source map[string]int) map[string]int {
	if source == nil {
		return map[string]int{}
	}
	result := make(map[string]int, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func cloneBoolMap(source map[string]bool) map[string]bool {
	if source == nil {
		return map[string]bool{}
	}
	result := make(map[string]bool, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func cloneMappings(source map[int]map[string]string) map[int]map[string]string {
	if source == nil {
		return map[int]map[string]string{}
	}
	result := make(map[int]map[string]string, len(source))
	for version, mapping := range source {
		result[version] = cloneStringMap(mapping)
	}
	return result
}

func clonePatches(source map[string]CorrectionPatch) map[string]CorrectionPatch {
	if source == nil {
		return map[string]CorrectionPatch{}
	}
	result := make(map[string]CorrectionPatch, len(source))
	for patchID, patch := range source {
		result[patchID] = clonePatch(patch)
	}
	return result
}

func clonePatch(patch CorrectionPatch) CorrectionPatch {
	patch.Fields = append([]string(nil), patch.Fields...)
	patch.Values = cloneStringMap(patch.Values)
	return patch
}

func cloneStrings(source []string) []string {
	result := make([]string, len(source))
	copy(result, source)
	return result
}

func cloneFieldGaps(source []FieldGap) []FieldGap {
	result := make([]FieldGap, len(source))
	copy(result, source)
	return result
}

func cloneStringSliceMap(source map[string][]string) map[string][]string {
	if source == nil {
		return map[string][]string{}
	}
	result := make(map[string][]string, len(source))
	for key, values := range source {
		result[key] = append([]string(nil), values...)
	}
	return result
}

func snapshotReplays(source map[string]map[string]replicaReplay) map[string]map[string]replaySnapshot {
	if source == nil {
		return map[string]map[string]replaySnapshot{}
	}
	result := make(map[string]map[string]replaySnapshot, len(source))
	for patchID, byReplica := range source {
		cloned := make(map[string]replaySnapshot, len(byReplica))
		for replicaID, replay := range byReplica {
			cloned[replicaID] = replaySnapshot{
				AppliedFields: append([]string(nil), replay.appliedFields...),
				Gaps:          append([]FieldGap(nil), replay.gaps...),
			}
		}
		result[patchID] = cloned
	}
	return result
}

func cloneSnapshotReplays(source map[string]map[string]replaySnapshot) map[string]map[string]replicaReplay {
	if source == nil {
		return map[string]map[string]replicaReplay{}
	}
	result := make(map[string]map[string]replicaReplay, len(source))
	for patchID, byReplica := range source {
		cloned := make(map[string]replicaReplay, len(byReplica))
		for replicaID, replay := range byReplica {
			cloned[replicaID] = replicaReplay{
				appliedFields: append([]string(nil), replay.AppliedFields...),
				gaps:          append([]FieldGap(nil), replay.Gaps...),
			}
		}
		result[patchID] = cloned
	}
	return result
}

func cloneGaps(source map[string][]FieldGap) map[string][]FieldGap {
	if source == nil {
		return map[string][]FieldGap{}
	}
	result := make(map[string][]FieldGap, len(source))
	for replicaID, gaps := range source {
		result[replicaID] = append([]FieldGap(nil), gaps...)
	}
	return result
}
