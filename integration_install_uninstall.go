package task

import "errors"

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

// IntegrationInstallUninstall 管理应用安装与卸载的保留期链路。
type IntegrationInstallUninstall struct {
	retentionDays  int
	drainGraceDays int
}

// NewIntegrationInstallUninstall 创建安装卸载管理器。
func NewIntegrationInstallUninstall(retentionDays, drainGraceDays int) *IntegrationInstallUninstall {
	return &IntegrationInstallUninstall{retentionDays: retentionDays, drainGraceDays: drainGraceDays}
}

// Install 安装应用并签发凭据。
func (m *IntegrationInstallUninstall) Install(installID, tenantID string) (Installation, error) {
	return Installation{}, ErrNotImplemented
}

// BeginUninstall 受理卸载。
func (m *IntegrationInstallUninstall) BeginUninstall(installID string, at int64) (UninstallTicket, error) {
	return UninstallTicket{}, ErrNotImplemented
}

// Freeze 冻结安装，不再接受新调用。
func (m *IntegrationInstallUninstall) Freeze(installID string) error {
	return ErrNotImplemented
}

// ReclaimCredentials 回收安装凭据。
func (m *IntegrationInstallUninstall) ReclaimCredentials(installID string) (ReclaimResult, error) {
	return ReclaimResult{}, ErrNotImplemented
}

// DrainEvents 排空在途事件。
func (m *IntegrationInstallUninstall) DrainEvents(installID string, eventIDs []string) (DrainResult, error) {
	return DrainResult{}, ErrNotImplemented
}

// AdjudicateDrainDeadline 裁决排空截止时刻后仍未确认的事件。
func (m *IntegrationInstallUninstall) AdjudicateDrainDeadline(installID string, at int64) (DrainAdjudication, error) {
	return DrainAdjudication{}, ErrNotImplemented
}

// Reinstall 在保留期内重装应用。
func (m *IntegrationInstallUninstall) Reinstall(installID string, at int64) (ReinstallResult, error) {
	return ReinstallResult{}, ErrNotImplemented
}

// Purge 在保留期结束后清除安装。
func (m *IntegrationInstallUninstall) Purge(installID string, at int64) (PurgeResult, error) {
	return PurgeResult{}, ErrNotImplemented
}

// StageReceipt 返回卸载阶段回执。
func (m *IntegrationInstallUninstall) StageReceipt(installID string) (StageReceipt, error) {
	return StageReceipt{}, ErrNotImplemented
}

// CallWithCredential 用凭据发起一次调用。
func (m *IntegrationInstallUninstall) CallWithCredential(installID, credential string) error {
	return ErrNotImplemented
}

// InstallationStatus 返回安装状态。
func (m *IntegrationInstallUninstall) InstallationStatus(installID string) (string, error) {
	return "", ErrNotImplemented
}
