package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrInvalidTaskID       = errors.New("invalid reset task id")
	ErrInvalidCredentialID = errors.New("invalid credential id")
	ErrInvalidResourceID   = errors.New("invalid resource id")
	ErrInvalidFixtureName  = errors.New("invalid fixture name")
	ErrResetTaskExists     = errors.New("reset task already exists")
	ErrResetInProgress     = errors.New("another sandbox reset is in progress")
	ErrResetNotFound       = errors.New("reset task not found")
	ErrResetState          = errors.New("reset task state conflict")
	ErrProductionInScope   = errors.New("production resource appears in reset scope")
	ErrCredentialUnknown   = errors.New("credential not found")
	ErrCredentialStale     = errors.New("credential belongs to an old epoch")
	ErrCredentialRevoked   = errors.New("credential was invalidated by a reset")
	ErrSandboxResetting    = errors.New("sandbox is resetting")
	ErrCredentialLimit     = errors.New("test credential limit reached")
	ErrBadSnapshot         = errors.New("malformed sandbox snapshot")
)

const (
	EnvStateAvailable = "available"
	EnvStateResetting = "resetting"
)

const (
	ResetStateAccepted         = "accepted"
	ResetStateCleaning         = "cleaning"
	ResetStateCleaned          = "cleaned"
	ResetStateSwitched         = "switched"
	ResetStateFailedRolledBack = "failed_rolled_back"
)

const (
	CredentialClassTest       = "test"
	CredentialClassProduction = "production"
)

const (
	CredentialStateValid       = "valid"
	CredentialStateInvalidated = "invalidated"
)

type SandboxConfig struct {
	MaxTestCredentialsPerEpoch int
}

type Credential struct {
	CredentialID string
	Class        string
	Epoch        int
	Label        string
	State        string
	IssuedAt     time.Time
}

type ResetScope struct {
	TaskID        string
	ResourceIDs   []string
	CredentialIDs []string
	FixtureNames  []string
}

type ResetTask struct {
	TaskID       string
	State        string
	Scope        ResetScope
	FromEpoch    int
	ToEpoch      int
	RequestedAt  time.Time
	CleanedAt    time.Time
	SwitchedAt   time.Time
	RolledBackAt time.Time
	Reason       string
}

type EpochState struct {
	Epoch int
	State string
	Since time.Time
}

type CredentialCheck struct {
	CredentialID string
	Class        string
	Epoch        int
	State        string
	Valid        bool
}

type CleanReport struct {
	TaskID           string
	CleanedResources int
	CleanedAt        time.Time
}

type Fixture struct {
	Name       string
	Epoch      int
	ReadOnly   bool
	CapturedAt time.Time
}

const (
	snapshotMagic   = "gsb/batch55-go-app-integration-08/sandbox-snapshot"
	snapshotVersion = 1
)

type snapshotPayload struct {
	Magic                   string               `json:"magic"`
	Version                 int                  `json:"version"`
	Config                  SandboxConfig        `json:"config"`
	Now                     time.Time            `json:"now"`
	Epoch                   int                  `json:"epoch"`
	EnvironmentState        string               `json:"environment_state"`
	EpochSince              time.Time            `json:"epoch_since"`
	CredentialSequence      uint64               `json:"credential_sequence"`
	Credentials             []Credential         `json:"credentials"`
	ProductionCredentialIDs []string             `json:"production_credential_ids"`
	ProductionResources     []string             `json:"production_resources"`
	Tasks                   []ResetTask          `json:"tasks"`
	RevokedByEpoch          map[int][]Credential `json:"revoked_by_epoch"`
	FixturesByEpoch         map[int][]Fixture    `json:"fixtures_by_epoch"`
}

type IntegrationSandboxEpoch struct {
	mu sync.Mutex

	cfg   SandboxConfig
	now   time.Time
	epoch int

	envState   string
	epochSince time.Time

	credentials           map[string]Credential
	productionCredentials map[string]struct{}
	productionResources   map[string]struct{}
	tasks                 map[string]ResetTask
	revokedByEpoch        map[int][]Credential
	fixturesByEpoch       map[int][]Fixture
	credentialSequence    uint64
}

func NewIntegrationSandboxEpoch(cfg SandboxConfig) *IntegrationSandboxEpoch {
	now := time.Now().UTC()
	return &IntegrationSandboxEpoch{
		cfg:                   cfg,
		now:                   now,
		epoch:                 1,
		envState:              EnvStateAvailable,
		epochSince:            now,
		credentials:           make(map[string]Credential),
		productionCredentials: make(map[string]struct{}),
		productionResources:   make(map[string]struct{}),
		tasks:                 make(map[string]ResetTask),
		revokedByEpoch:        make(map[int][]Credential),
		fixturesByEpoch:       make(map[int][]Fixture),
	}
}

func (s *IntegrationSandboxEpoch) Config() SandboxConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func (s *IntegrationSandboxEpoch) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

func (s *IntegrationSandboxEpoch) RequestReset(scope ResetScope) (ResetTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if scope.TaskID == "" {
		return ResetTask{}, ErrInvalidTaskID
	}
	if err := s.isolationCheckLocked(scope); err != nil {
		return ResetTask{}, err
	}
	if _, exists := s.tasks[scope.TaskID]; exists {
		return ResetTask{}, ErrResetTaskExists
	}
	if s.hasActiveResetLocked() {
		return ResetTask{}, ErrResetInProgress
	}

	now := s.currentTimeLocked()
	task := ResetTask{
		TaskID:      scope.TaskID,
		State:       ResetStateAccepted,
		Scope:       cloneScope(scope),
		FromEpoch:   s.epoch,
		ToEpoch:     s.epoch + 1,
		RequestedAt: now,
	}
	s.tasks[task.TaskID] = task
	s.envState = EnvStateResetting
	return cloneResetTask(task), nil
}

func (s *IntegrationSandboxEpoch) CleanEnvironment(taskID string) (CleanReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[taskID]
	if !ok {
		return CleanReport{}, ErrResetNotFound
	}
	if task.State != ResetStateAccepted {
		return CleanReport{}, ErrResetState
	}
	if err := s.isolationCheckLocked(task.Scope); err != nil {
		return CleanReport{}, err
	}

	now := s.currentTimeLocked()
	task.State = ResetStateCleaning
	task.CleanedAt = now
	cleanedResources := s.countCleanableResourcesLocked(task.Scope.ResourceIDs)
	task.State = ResetStateCleaned
	task.CleanedAt = now
	s.tasks[taskID] = task

	return CleanReport{
		TaskID:           taskID,
		CleanedResources: cleanedResources,
		CleanedAt:        now,
	}, nil
}

func (s *IntegrationSandboxEpoch) SwitchEpoch(taskID string) (EpochState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[taskID]
	if !ok {
		return EpochState{}, ErrResetNotFound
	}
	if task.State != ResetStateCleaned {
		return EpochState{}, ErrResetState
	}
	if err := s.isolationCheckLocked(task.Scope); err != nil {
		return EpochState{}, err
	}
	if s.epoch != task.FromEpoch {
		return EpochState{}, ErrResetState
	}

	now := s.currentTimeLocked()
	oldEpoch := s.epoch
	revoked := make([]Credential, 0)
	for credentialID, credential := range s.credentials {
		if credential.Class == CredentialClassTest && credential.Epoch == oldEpoch {
			credential.State = CredentialStateInvalidated
			s.credentials[credentialID] = credential
			revoked = append(revoked, credential)
		}
	}
	sort.Slice(revoked, func(i, j int) bool {
		return revoked[i].CredentialID < revoked[j].CredentialID
	})
	s.revokedByEpoch[oldEpoch] = cloneCredentials(revoked)

	s.epoch = oldEpoch + 1
	s.envState = EnvStateAvailable
	s.epochSince = now

	task.State = ResetStateSwitched
	task.SwitchedAt = now
	s.tasks[taskID] = task

	return EpochState{
		Epoch: s.epoch,
		State: s.envState,
		Since: now,
	}, nil
}

func (s *IntegrationSandboxEpoch) RollbackReset(taskID, reason string) (ResetTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[taskID]
	if !ok {
		return ResetTask{}, ErrResetNotFound
	}
	if !isActiveResetState(task.State) {
		return ResetTask{}, ErrResetState
	}

	now := s.currentTimeLocked()
	task.State = ResetStateFailedRolledBack
	task.ToEpoch = task.FromEpoch
	task.Reason = reason
	task.RolledBackAt = now
	s.tasks[taskID] = task

	s.epoch = task.FromEpoch
	s.envState = EnvStateAvailable
	s.epochSince = now

	return cloneResetTask(task), nil
}

func (s *IntegrationSandboxEpoch) IssueTestCredential(label string) (Credential, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.testCredentialCountLocked(s.epoch) >= s.cfg.MaxTestCredentialsPerEpoch {
		return Credential{}, ErrCredentialLimit
	}

	credential := Credential{
		CredentialID: s.newCredentialIDLocked(),
		Class:        CredentialClassTest,
		Epoch:        s.epoch,
		Label:        label,
		State:        CredentialStateValid,
		IssuedAt:     s.currentTimeLocked(),
	}
	s.credentials[credential.CredentialID] = credential
	return credential, nil
}

func (s *IntegrationSandboxEpoch) RegisterProductionCredential(credentialID string) (Credential, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if credentialID == "" {
		return Credential{}, ErrInvalidCredentialID
	}
	if existing, ok := s.credentials[credentialID]; ok {
		if existing.Class != CredentialClassProduction {
			return Credential{}, ErrInvalidCredentialID
		}
		s.productionCredentials[credentialID] = struct{}{}
		return existing, nil
	}

	credential := Credential{
		CredentialID: credentialID,
		Class:        CredentialClassProduction,
		Epoch:        s.epoch,
		Label:        "production",
		State:        CredentialStateValid,
		IssuedAt:     s.currentTimeLocked(),
	}
	s.credentials[credentialID] = credential
	s.productionCredentials[credentialID] = struct{}{}
	return credential, nil
}

func (s *IntegrationSandboxEpoch) RegisterProductionResource(resourceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if resourceID == "" {
		return ErrInvalidResourceID
	}
	s.productionResources[resourceID] = struct{}{}
	return nil
}

func (s *IntegrationSandboxEpoch) ValidateCredential(credentialID string) (CredentialCheck, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	credential, ok := s.credentials[credentialID]
	if !ok {
		return CredentialCheck{}, ErrCredentialUnknown
	}

	check := CredentialCheck{
		CredentialID: credential.CredentialID,
		Class:        credential.Class,
		Epoch:        credential.Epoch,
		State:        credential.State,
	}

	if credential.Class == CredentialClassProduction {
		check.Valid = credential.State == CredentialStateValid
		return check, nil
	}

	if credential.State == CredentialStateInvalidated || credential.Epoch != s.epoch {
		return check, ErrCredentialRevoked
	}
	if s.envState == EnvStateResetting {
		return check, ErrSandboxResetting
	}

	check.Valid = true
	return check, nil
}

func (s *IntegrationSandboxEpoch) CurrentEpoch() EpochState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return EpochState{Epoch: s.epoch, State: s.envState, Since: s.epochSince}
}

func (s *IntegrationSandboxEpoch) ResetTask(taskID string) (ResetTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[taskID]
	if !ok {
		return ResetTask{}, false
	}
	return cloneResetTask(task), true
}

func (s *IntegrationSandboxEpoch) RevokedCredentials(epoch int) []Credential {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneCredentials(s.revokedByEpoch[epoch])
}

func (s *IntegrationSandboxEpoch) CaptureFixture(name string) (Fixture, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if name == "" {
		return Fixture{}, ErrInvalidFixtureName
	}

	fixture := Fixture{
		Name:       name,
		Epoch:      s.epoch,
		ReadOnly:   true,
		CapturedAt: s.currentTimeLocked(),
	}
	s.fixturesByEpoch[s.epoch] = append(s.fixturesByEpoch[s.epoch], fixture)
	return fixture, nil
}

func (s *IntegrationSandboxEpoch) Fixtures(epoch int) []Fixture {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneFixtures(s.fixturesByEpoch[epoch])
}

func (s *IntegrationSandboxEpoch) IsolationCheck(scope ResetScope) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isolationCheckLocked(scope)
}

func (s *IntegrationSandboxEpoch) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	payload := snapshotPayload{
		Magic:                   snapshotMagic,
		Version:                 snapshotVersion,
		Config:                  s.cfg,
		Now:                     s.now,
		Epoch:                   s.epoch,
		EnvironmentState:        s.envState,
		EpochSince:              s.epochSince,
		CredentialSequence:      s.credentialSequence,
		Credentials:             make([]Credential, 0, len(s.credentials)),
		ProductionCredentialIDs: sortedStringKeys(s.productionCredentials),
		ProductionResources:     sortedStringKeys(s.productionResources),
		Tasks:                   make([]ResetTask, 0, len(s.tasks)),
		RevokedByEpoch:          make(map[int][]Credential, len(s.revokedByEpoch)),
		FixturesByEpoch:         make(map[int][]Fixture, len(s.fixturesByEpoch)),
	}

	for _, credential := range s.credentials {
		payload.Credentials = append(payload.Credentials, credential)
	}
	sort.Slice(payload.Credentials, func(i, j int) bool {
		return payload.Credentials[i].CredentialID < payload.Credentials[j].CredentialID
	})

	for _, task := range s.tasks {
		payload.Tasks = append(payload.Tasks, cloneResetTask(task))
	}
	sort.Slice(payload.Tasks, func(i, j int) bool {
		return payload.Tasks[i].TaskID < payload.Tasks[j].TaskID
	})

	for epoch, credentials := range s.revokedByEpoch {
		payload.RevokedByEpoch[epoch] = cloneCredentials(credentials)
	}
	for epoch, fixtures := range s.fixturesByEpoch {
		payload.FixturesByEpoch[epoch] = cloneFixtures(fixtures)
	}

	return json.Marshal(payload)
}

func (s *IntegrationSandboxEpoch) Restore(data []byte) error {
	payload, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.cfg = payload.Config
	s.now = payload.Now
	s.epoch = payload.Epoch
	s.envState = payload.EnvironmentState
	s.epochSince = payload.EpochSince
	s.credentialSequence = payload.CredentialSequence

	s.credentials = make(map[string]Credential, len(payload.Credentials))
	for _, credential := range payload.Credentials {
		s.credentials[credential.CredentialID] = credential
	}

	s.productionCredentials = make(map[string]struct{}, len(payload.ProductionCredentialIDs))
	for _, credentialID := range payload.ProductionCredentialIDs {
		s.productionCredentials[credentialID] = struct{}{}
	}

	s.productionResources = make(map[string]struct{}, len(payload.ProductionResources))
	for _, resourceID := range payload.ProductionResources {
		s.productionResources[resourceID] = struct{}{}
	}

	s.tasks = make(map[string]ResetTask, len(payload.Tasks))
	for _, task := range payload.Tasks {
		s.tasks[task.TaskID] = cloneResetTask(task)
	}

	s.revokedByEpoch = make(map[int][]Credential, len(payload.RevokedByEpoch))
	for epoch, credentials := range payload.RevokedByEpoch {
		s.revokedByEpoch[epoch] = cloneCredentials(credentials)
	}

	s.fixturesByEpoch = make(map[int][]Fixture, len(payload.FixturesByEpoch))
	for epoch, fixtures := range payload.FixturesByEpoch {
		s.fixturesByEpoch[epoch] = cloneFixtures(fixtures)
	}

	return nil
}

func (s *IntegrationSandboxEpoch) currentTimeLocked() time.Time {
	if s.now.IsZero() {
		return time.Now().UTC()
	}
	return s.now
}

func (s *IntegrationSandboxEpoch) newCredentialIDLocked() string {
	s.credentialSequence++
	return fmt.Sprintf("test-epoch-%d-%d", s.epoch, s.credentialSequence)
}

func (s *IntegrationSandboxEpoch) testCredentialCountLocked(epoch int) int {
	count := 0
	for _, credential := range s.credentials {
		if credential.Class == CredentialClassTest && credential.Epoch == epoch {
			count++
		}
	}
	return count
}

func (s *IntegrationSandboxEpoch) hasActiveResetLocked() bool {
	for _, task := range s.tasks {
		if isActiveResetState(task.State) {
			return true
		}
	}
	return false
}

func (s *IntegrationSandboxEpoch) isolationCheckLocked(scope ResetScope) error {
	for _, credentialID := range scope.CredentialIDs {
		if _, production := s.productionCredentials[credentialID]; production {
			return ErrProductionInScope
		}
	}
	for _, resourceID := range scope.ResourceIDs {
		if _, production := s.productionResources[resourceID]; production {
			return ErrProductionInScope
		}
	}
	return nil
}

func (s *IntegrationSandboxEpoch) countCleanableResourcesLocked(resourceIDs []string) int {
	count := 0
	for _, resourceID := range resourceIDs {
		if resourceID == "" {
			continue
		}
		if _, production := s.productionResources[resourceID]; production {
			continue
		}
		count++
	}
	return count
}

func isActiveResetState(state string) bool {
	return state == ResetStateAccepted ||
		state == ResetStateCleaning ||
		state == ResetStateCleaned
}

func isValidTaskState(state string) bool {
	switch state {
	case ResetStateAccepted,
		ResetStateCleaning,
		ResetStateCleaned,
		ResetStateSwitched,
		ResetStateFailedRolledBack:
		return true
	default:
		return false
	}
}

func cloneScope(scope ResetScope) ResetScope {
	cloned := scope
	cloned.ResourceIDs = cloneStrings(scope.ResourceIDs)
	cloned.CredentialIDs = cloneStrings(scope.CredentialIDs)
	cloned.FixtureNames = cloneStrings(scope.FixtureNames)
	return cloned
}

func cloneResetTask(task ResetTask) ResetTask {
	task.Scope = cloneScope(task.Scope)
	return task
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append(make([]string, 0, len(values)), values...)
}

func cloneCredentials(credentials []Credential) []Credential {
	if credentials == nil {
		return nil
	}
	return append(make([]Credential, 0, len(credentials)), credentials...)
}

func cloneFixtures(fixtures []Fixture) []Fixture {
	if fixtures == nil {
		return nil
	}
	return append(make([]Fixture, 0, len(fixtures)), fixtures...)
}

func sortedStringKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func decodeSnapshot(data []byte) (snapshotPayload, error) {
	var payload snapshotPayload
	if len(data) == 0 {
		return payload, ErrBadSnapshot
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return payload, fmt.Errorf("%w: invalid JSON: %v", ErrBadSnapshot, err)
	}
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return payload, fmt.Errorf("%w: unsupported snapshot format", ErrBadSnapshot)
	}
	if payload.Epoch < 1 {
		return payload, fmt.Errorf("%w: invalid epoch", ErrBadSnapshot)
	}
	if payload.EnvironmentState != EnvStateAvailable && payload.EnvironmentState != EnvStateResetting {
		return payload, fmt.Errorf("%w: invalid environment state", ErrBadSnapshot)
	}

	credentialsByID := make(map[string]Credential, len(payload.Credentials))
	for _, credential := range payload.Credentials {
		if credential.CredentialID == "" {
			return payload, fmt.Errorf("%w: empty credential id", ErrBadSnapshot)
		}
		if _, exists := credentialsByID[credential.CredentialID]; exists {
			return payload, fmt.Errorf("%w: duplicate credential id", ErrBadSnapshot)
		}
		if credential.Class != CredentialClassTest && credential.Class != CredentialClassProduction {
			return payload, fmt.Errorf("%w: invalid credential class", ErrBadSnapshot)
		}
		if credential.State != CredentialStateValid && credential.State != CredentialStateInvalidated {
			return payload, fmt.Errorf("%w: invalid credential state", ErrBadSnapshot)
		}
		if credential.Epoch < 1 {
			return payload, fmt.Errorf("%w: invalid credential epoch", ErrBadSnapshot)
		}
		credentialsByID[credential.CredentialID] = credential
	}

	for _, credentialID := range payload.ProductionCredentialIDs {
		if credentialID == "" {
			return payload, fmt.Errorf("%w: empty production credential id", ErrBadSnapshot)
		}
		credential, ok := credentialsByID[credentialID]
		if !ok || credential.Class != CredentialClassProduction {
			return payload, fmt.Errorf("%w: production credential registry mismatch", ErrBadSnapshot)
		}
	}
	for _, resourceID := range payload.ProductionResources {
		if resourceID == "" {
			return payload, fmt.Errorf("%w: empty production resource id", ErrBadSnapshot)
		}
	}

	taskIDs := make(map[string]struct{}, len(payload.Tasks))
	for _, task := range payload.Tasks {
		if task.TaskID == "" {
			return payload, fmt.Errorf("%w: empty task id", ErrBadSnapshot)
		}
		if _, exists := taskIDs[task.TaskID]; exists {
			return payload, fmt.Errorf("%w: duplicate task id", ErrBadSnapshot)
		}
		if !isValidTaskState(task.State) {
			return payload, fmt.Errorf("%w: invalid task state", ErrBadSnapshot)
		}
		if task.FromEpoch < 1 || task.ToEpoch < 1 {
			return payload, fmt.Errorf("%w: invalid task epoch", ErrBadSnapshot)
		}
		taskIDs[task.TaskID] = struct{}{}
	}

	revokedCountsByEpoch := make(map[int]map[string]int)
	for epoch, credentials := range payload.RevokedByEpoch {
		if epoch < 1 {
			return payload, fmt.Errorf("%w: invalid revoked epoch", ErrBadSnapshot)
		}
		counts := revokedCountsByEpoch[epoch]
		if counts == nil {
			counts = make(map[string]int)
			revokedCountsByEpoch[epoch] = counts
		}
		for _, credential := range credentials {
			if credential.CredentialID == "" ||
				credential.Class != CredentialClassTest ||
				credential.Epoch != epoch ||
				credential.State != CredentialStateInvalidated {
				return payload, fmt.Errorf("%w: invalid revoked credential", ErrBadSnapshot)
			}
			stored, ok := credentialsByID[credential.CredentialID]
			if !ok || stored.Class != CredentialClassTest ||
				stored.Epoch != epoch || stored.State != CredentialStateInvalidated {
				return payload, fmt.Errorf("%w: revoked credential mismatch", ErrBadSnapshot)
			}
			counts[credential.CredentialID]++
			if counts[credential.CredentialID] > 1 {
				return payload, fmt.Errorf("%w: duplicate revoked credential", ErrBadSnapshot)
			}
		}
	}

	for _, credential := range payload.Credentials {
		if credential.Class == CredentialClassTest && credential.State == CredentialStateInvalidated {
			if revokedCountsByEpoch[credential.Epoch][credential.CredentialID] != 1 {
				return payload, fmt.Errorf("%w: revoked list inconsistent", ErrBadSnapshot)
			}
		}
	}

	for epoch, fixtures := range payload.FixturesByEpoch {
		if epoch < 1 {
			return payload, fmt.Errorf("%w: invalid fixture epoch", ErrBadSnapshot)
		}
		for _, fixture := range fixtures {
			if fixture.Name == "" || fixture.Epoch != epoch || !fixture.ReadOnly {
				return payload, fmt.Errorf("%w: invalid fixture snapshot", ErrBadSnapshot)
			}
		}
	}

	return payload, nil
}
