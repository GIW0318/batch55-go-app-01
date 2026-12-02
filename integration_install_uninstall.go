package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

// 应用安装、卸载、凭据与排空链路的错误码。
var (
	ErrNotImplemented          = errors.New("not implemented")
	ErrInstallNotFound         = errors.New("installation not found")
	ErrInvalidStage            = errors.New("invalid stage")
	ErrCredentialRejected      = errors.New("credential rejected")
	ErrRetentionExpired        = errors.New("retention expired")
	ErrPurgeBeforeRetention    = errors.New("purge before retention end")
	ErrReinstallAfterPurge     = errors.New("reinstall after purge")
	ErrDrainDeadlineNotReached = errors.New("drain deadline not reached")
	ErrInstallActive           = errors.New("installation still active")
	ErrDuplicateEvent          = errors.New("duplicate event")

	ErrInvalidInstall = errors.New("invalid installation")
	ErrInstallExists  = errors.New("installation already exists")
	ErrInvalidEvent   = errors.New("invalid event")
)

// 安装状态。
const (
	InstallEffective    = "effective"
	InstallUninstalling = "uninstalling"
	InstallDisabled     = "disabled"
	InstallRetention    = "retention"
	InstallPurged       = "purged"
)

// 凭据状态。
const (
	CredentialValid     = "valid"
	CredentialReclaimed = "reclaimed"
)

// 事件状态。
const (
	EventPending   = "pending"
	EventDraining  = "draining"
	EventDrained   = "drained"
	EventDiscarded = "discarded"
)

// 卸载阶段的稳定标识。StageReceipt.Stage 返回当前安装状态，History 返回
// 实际发生过的阶段顺序，供审计和客服核对。
const (
	StageFreeze    = "freeze"
	StageReclaim   = "reclaim"
	StageDrain     = "drain"
	StageRetention = "retention"
	StagePurge     = "purge"
)

// Installation 是一次应用安装。
type Installation struct {
	ID             string
	TenantID       string
	Status         string
	Credential     string
	RetentionUntil int64
	FrozenAt       int64
}

// UninstallTicket 是卸载受理回执。
type UninstallTicket struct {
	InstallID string
	Status    string
	Frozen    bool
}

// ReclaimResult 是凭据回收结果。
type ReclaimResult struct {
	Credentials []string
	Status      string
}

// DrainResult 是在途事件排空结果。
type DrainResult struct {
	Drained []string
	Pending []string
	Status  string
}

// DrainAdjudication 是排空截止裁决结果。
type DrainAdjudication struct {
	Discarded []string
	Drained   []string
	Cleared   bool
}

// ReinstallResult 是保留期内重装结果。
type ReinstallResult struct {
	InstallID        string
	Status           string
	Credential       string
	RestoredIdentity bool
}

// PurgeResult 是到期清除结果。
type PurgeResult struct {
	InstallID     string
	Status        string
	Unrecoverable []string
}

// StageReceipt 是卸载阶段回执。
type StageReceipt struct {
	InstallID string
	Stage     string
	History   []string
}

type installRecord struct {
	id       string
	tenantID string
	status   string

	// activeCredential 只在安装已生效时被调用校验接受。卸载受理后立即撤销，
	// 回收阶段只是把最后的有效凭据移入永久回收清单。
	activeCredential     string
	credentialRevoked    bool
	issuedCredentials    []string
	reclaimedCredentials []string
	cycleReclaimed       []string

	startDay         int64
	drainDeadline    int64
	retentionLastDay int64
	purgeEarliestDay int64
	frozenAt         int64

	history      []string
	stages       map[string]bool
	frozen       bool
	reclaimed    bool
	drainStarted bool
	drainCleared bool

	events          map[string]string
	eventOrder      []string
	drainedEvents   []string
	discardedEvents []string

	purgeUnrecoverable []string
}

// IntegrationInstallUninstall 管理应用安装与卸载的保留期链路。
type IntegrationInstallUninstall struct {
	mu             sync.Mutex
	retentionDays  int
	drainGraceDays int
	nextCredential uint64
	installs       map[string]*installRecord
}

// NewIntegrationInstallUninstall 创建安装卸载管理器。
func NewIntegrationInstallUninstall(retentionDays, drainGraceDays int) *IntegrationInstallUninstall {
	return &IntegrationInstallUninstall{
		retentionDays:  retentionDays,
		drainGraceDays: drainGraceDays,
		installs:       make(map[string]*installRecord),
	}
}

// Install 安装应用并签发凭据。
func (m *IntegrationInstallUninstall) Install(installID, tenantID string) (Installation, error) {
	installID = strings.TrimSpace(installID)
	tenantID = strings.TrimSpace(tenantID)
	if installID == "" || tenantID == "" {
		return Installation{}, ErrInvalidInstall
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.installs == nil {
		m.installs = make(map[string]*installRecord)
	}
	if current, ok := m.installs[installID]; ok {
		if current.status == InstallPurged {
			return Installation{}, ErrReinstallAfterPurge
		}
		return Installation{}, ErrInstallExists
	}

	r := &installRecord{
		id:       installID,
		tenantID: tenantID,
		status:   InstallEffective,
		stages:   make(map[string]bool),
		events:   make(map[string]string),
	}
	credential := m.issueCredentialLocked(r)
	m.installs[installID] = r

	return Installation{
		ID:         installID,
		TenantID:   tenantID,
		Status:     InstallEffective,
		Credential: credential,
	}, nil
}

// BeginUninstall 受理卸载。旧凭据从这一刻起即失效，后续阶段不得重新启用它。
func (m *IntegrationInstallUninstall) BeginUninstall(installID string, at int64) (UninstallTicket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, err := m.getLocked(installID)
	if err != nil {
		return UninstallTicket{}, err
	}

	switch r.status {
	case InstallEffective:
		r.status = InstallUninstalling
		r.startDay = at
		r.drainDeadline = at + int64(m.drainGraceDays)
		r.retentionLastDay = at + int64(m.retentionDays) - 1
		r.purgeEarliestDay = at + int64(m.retentionDays)
		r.credentialRevoked = true
		r.frozen = false
		r.reclaimed = false
		r.drainStarted = false
		r.drainCleared = false
		r.frozenAt = 0
		r.events = make(map[string]string)
		r.eventOrder = nil
		r.drainedEvents = nil
		r.discardedEvents = nil
		r.cycleReclaimed = nil
		r.purgeUnrecoverable = nil
	case InstallUninstalling, InstallDisabled, InstallRetention:
		// 重复受理是幂等的，以首次受理的起始天序号为准。
	case InstallPurged:
		return UninstallTicket{}, ErrInvalidStage
	default:
		return UninstallTicket{}, ErrInvalidStage
	}

	return UninstallTicket{
		InstallID: r.id,
		Status:    r.status,
		Frozen:    r.frozen,
	}, nil
}

// Freeze 冻结安装，不再接受新调用。
func (m *IntegrationInstallUninstall) Freeze(installID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, err := m.getLocked(installID)
	if err != nil {
		return err
	}

	if r.status == InstallDisabled && r.frozen {
		return nil
	}
	if r.status != InstallUninstalling {
		return ErrInvalidStage
	}

	r.status = InstallDisabled
	r.frozen = true
	r.frozenAt = r.startDay
	r.addStageLocked(StageFreeze)
	return nil
}

// ReclaimCredentials 回收安装凭据。
func (m *IntegrationInstallUninstall) ReclaimCredentials(installID string) (ReclaimResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, err := m.getLocked(installID)
	if err != nil {
		return ReclaimResult{}, err
	}

	if r.status == InstallRetention && r.reclaimed {
		if r.drainStarted || r.drainCleared {
			return ReclaimResult{}, ErrInvalidStage
		}
		return ReclaimResult{
			Credentials: cloneStrings(r.cycleReclaimed),
			Status:      InstallRetention,
		}, nil
	}
	if r.status != InstallDisabled || !r.frozen || !r.stages[StageFreeze] {
		return ReclaimResult{}, ErrInvalidStage
	}
	if r.activeCredential == "" {
		return ReclaimResult{}, ErrInvalidStage
	}

	r.reclaimedCredentials = append(r.reclaimedCredentials, r.activeCredential)
	r.cycleReclaimed = append(r.cycleReclaimed, r.activeCredential)
	r.activeCredential = ""
	r.credentialRevoked = true
	r.reclaimed = true
	r.status = InstallRetention
	r.addStageLocked(StageReclaim)

	return ReclaimResult{
		Credentials: cloneStrings(r.cycleReclaimed),
		Status:      InstallRetention,
	}, nil
}

// DrainEvents 排空已确认事件。未出现在 eventIDs 中的事件仍然保留，直到
// AdjudicateDrainDeadline 在截止日后裁决。
func (m *IntegrationInstallUninstall) DrainEvents(installID string, eventIDs []string) (DrainResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, err := m.getLocked(installID)
	if err != nil {
		return DrainResult{}, err
	}
	if r.status != InstallRetention || !r.reclaimed || !r.stages[StageReclaim] || r.drainCleared {
		return DrainResult{}, ErrInvalidStage
	}

	seen := make(map[string]bool, len(eventIDs))
	for _, eventID := range eventIDs {
		if strings.TrimSpace(eventID) == "" {
			return DrainResult{}, ErrInvalidEvent
		}
		if seen[eventID] {
			return DrainResult{}, ErrDuplicateEvent
		}
		seen[eventID] = true
		if state, ok := r.events[eventID]; ok && state != EventPending {
			return DrainResult{}, ErrDuplicateEvent
		}
	}

	for _, eventID := range eventIDs {
		if _, ok := r.events[eventID]; !ok {
			r.events[eventID] = EventDraining
			r.eventOrder = append(r.eventOrder, eventID)
		}
		r.events[eventID] = EventDrained
		r.drainedEvents = append(r.drainedEvents, eventID)
	}

	r.drainStarted = true
	r.addStageLocked(StageDrain)

	return DrainResult{
		Drained: cloneStrings(r.drainedEvents),
		Pending: r.pendingEventsLocked(),
		Status:  r.status,
	}, nil
}

// AdjudicateDrainDeadline 裁决排空截止时刻后仍未确认的事件。
func (m *IntegrationInstallUninstall) AdjudicateDrainDeadline(installID string, at int64) (DrainAdjudication, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, err := m.getLocked(installID)
	if err != nil {
		return DrainAdjudication{}, err
	}
	if (r.status == InstallEffective || r.status == InstallPurged) && r.drainCleared {
		if at < r.drainDeadline {
			return DrainAdjudication{}, ErrDrainDeadlineNotReached
		}
		return r.adjudicationLocked(), nil
	}
	if r.status != InstallRetention || !r.reclaimed || !r.stages[StageReclaim] {
		return DrainAdjudication{}, ErrInvalidStage
	}
	if at < r.drainDeadline {
		return DrainAdjudication{}, ErrDrainDeadlineNotReached
	}

	m.clearDrainLocked(r)
	return r.adjudicationLocked(), nil
}

// Reinstall 在保留期内重装应用。重装只恢复身份并签发新凭据，旧凭据不会复活。
func (m *IntegrationInstallUninstall) Reinstall(installID string, at int64) (ReinstallResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, err := m.getLocked(installID)
	if err != nil {
		return ReinstallResult{}, err
	}

	switch r.status {
	case InstallPurged:
		return ReinstallResult{}, ErrReinstallAfterPurge
	case InstallEffective:
		return ReinstallResult{}, ErrInstallActive
	case InstallUninstalling, InstallDisabled:
		return ReinstallResult{}, ErrInvalidStage
	case InstallRetention:
		if at > r.retentionLastDay {
			return ReinstallResult{}, ErrRetentionExpired
		}
		if !r.drainCleared {
			if at >= r.drainDeadline {
				m.clearDrainLocked(r)
			} else if len(r.pendingEventsLocked()) > 0 {
				// 截止前不能丢弃未确认事件，也不能在排空未结清时让安装生效，
				// 否则会留下半恢复状态。
				return ReinstallResult{}, ErrDrainDeadlineNotReached
			} else {
				m.clearDrainLocked(r)
			}
		}

		credential := m.issueCredentialLocked(r)
		r.status = InstallEffective
		r.frozen = false
		r.reclaimed = false
		return ReinstallResult{
			InstallID:        r.id,
			Status:           r.status,
			Credential:       credential,
			RestoredIdentity: true,
		}, nil
	default:
		return ReinstallResult{}, ErrInvalidStage
	}
}

// Purge 在保留期结束后清除安装。清除是终态。
func (m *IntegrationInstallUninstall) Purge(installID string, at int64) (PurgeResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, err := m.getLocked(installID)
	if err != nil {
		return PurgeResult{}, err
	}
	if r.status == InstallPurged {
		return PurgeResult{
			InstallID:     r.id,
			Status:        InstallPurged,
			Unrecoverable: cloneStrings(r.purgeUnrecoverable),
		}, nil
	}
	if r.status == InstallEffective {
		return PurgeResult{}, ErrInstallActive
	}
	if r.status != InstallRetention || !r.reclaimed {
		return PurgeResult{}, ErrInvalidStage
	}
	if at < r.purgeEarliestDay {
		return PurgeResult{}, ErrPurgeBeforeRetention
	}

	if !r.drainCleared {
		if at < r.drainDeadline && len(r.pendingEventsLocked()) > 0 {
			return PurgeResult{}, ErrDrainDeadlineNotReached
		}
		m.clearDrainLocked(r)
	}

	r.status = InstallPurged
	r.frozen = false
	r.reclaimed = false
	r.activeCredential = ""
	r.credentialRevoked = true
	r.addStageLocked(StagePurge)
	r.purgeUnrecoverable = append(cloneStrings(r.reclaimedCredentials), cloneStrings(r.discardedEvents)...)

	return PurgeResult{
		InstallID:     r.id,
		Status:        InstallPurged,
		Unrecoverable: cloneStrings(r.purgeUnrecoverable),
	}, nil
}

// StageReceipt 返回卸载阶段回执。
func (m *IntegrationInstallUninstall) StageReceipt(installID string) (StageReceipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, err := m.getLocked(installID)
	if err != nil {
		return StageReceipt{}, err
	}
	return StageReceipt{
		InstallID: r.id,
		Stage:     r.status,
		History:   cloneStrings(r.history),
	}, nil
}

// CallWithCredential 用凭据发起一次调用。
func (m *IntegrationInstallUninstall) CallWithCredential(installID, credential string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.installs[installID]
	if !ok {
		return ErrCredentialRejected
	}
	if r.status != InstallEffective || r.credentialRevoked || r.activeCredential == "" {
		return ErrCredentialRejected
	}
	if credential != r.activeCredential {
		return ErrCredentialRejected
	}
	return nil
}

// InstallationStatus 返回安装状态。
func (m *IntegrationInstallUninstall) InstallationStatus(installID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	r, err := m.getLocked(installID)
	if err != nil {
		return "", err
	}
	return r.status, nil
}

func (m *IntegrationInstallUninstall) getLocked(installID string) (*installRecord, error) {
	r, ok := m.installs[installID]
	if !ok {
		return nil, ErrInstallNotFound
	}
	return r, nil
}

func (m *IntegrationInstallUninstall) issueCredentialLocked(r *installRecord) string {
	m.nextCredential++
	credential := fmt.Sprintf("%s:%s:%d", r.id, r.tenantID, m.nextCredential)
	r.issuedCredentials = append(r.issuedCredentials, credential)
	r.activeCredential = credential
	r.credentialRevoked = false
	return credential
}

func (m *IntegrationInstallUninstall) clearDrainLocked(r *installRecord) {
	if r.drainCleared {
		return
	}
	for _, eventID := range r.eventOrder {
		switch r.events[eventID] {
		case EventPending, EventDraining:
			r.events[eventID] = EventDiscarded
			r.discardedEvents = append(r.discardedEvents, eventID)
		}
	}
	r.drainCleared = true
	r.drainStarted = true
	r.addStageLocked(StageDrain)
	r.addStageLocked(StageRetention)
}

func (r *installRecord) addStageLocked(stage string) {
	if r.stages == nil {
		r.stages = make(map[string]bool)
	}
	if r.stages[stage] {
		return
	}
	r.stages[stage] = true
	r.history = append(r.history, stage)
}

func (r *installRecord) pendingEventsLocked() []string {
	pending := make([]string, 0, len(r.eventOrder))
	for _, eventID := range r.eventOrder {
		switch r.events[eventID] {
		case EventPending, EventDraining:
			pending = append(pending, eventID)
		}
	}
	return pending
}

func (r *installRecord) adjudicationLocked() DrainAdjudication {
	return DrainAdjudication{
		Discarded: cloneStrings(r.discardedEvents),
		Drained:   cloneStrings(r.drainedEvents),
		Cleared:   r.drainCleared,
	}
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	return append([]string(nil), values...)
}
