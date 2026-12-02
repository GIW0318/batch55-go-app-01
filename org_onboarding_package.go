package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrPackageNotFound 表示入职包不存在。
	ErrPackageNotFound = errors.New("org onboarding: package not found")
	// ErrPackageExists 表示入职包标识已被占用。
	ErrPackageExists = errors.New("org onboarding: package already exists")
	// ErrTaskNotFound 表示入职任务不存在。
	ErrTaskNotFound = errors.New("org onboarding: task not found")
	// ErrTaskExists 表示任务标识重复。
	ErrTaskExists = errors.New("org onboarding: task already exists")
	// ErrDependencyNotFound 表示依赖的任务不存在。
	ErrDependencyNotFound = errors.New("org onboarding: dependency not found")
	// ErrDependencyCycle 表示任务依赖出现环。
	ErrDependencyCycle = errors.New("org onboarding: dependency cycle")
	// ErrTaskBlocked 表示前置任务失败或尚未成功。
	ErrTaskBlocked = errors.New("org onboarding: task blocked by dependency")
	// ErrTasksIncomplete 表示还有任务未成功，不能激活入职包。
	ErrTasksIncomplete = errors.New("org onboarding: tasks incomplete")
	// ErrNotEffectiveYet 表示还没有到生效日。
	ErrNotEffectiveYet = errors.New("org onboarding: effective date not reached")
	// ErrPackageCancelled 表示入职包已取消。
	ErrPackageCancelled = errors.New("org onboarding: package cancelled")
	// ErrPackageActive 表示入职包已经生效。
	ErrPackageActive = errors.New("org onboarding: package already active")
	// ErrGrantExists 表示授权标识重复。
	ErrGrantExists = errors.New("org onboarding: grant already declared")
)

// PackageStatus 描述入职包所处的阶段。
type PackageStatus string

const (
	PackageCreated          PackageStatus = "created"
	PackagePreparing        PackageStatus = "preparing"
	PackagePendingEffective PackageStatus = "pending_effective"
	PackageActive           PackageStatus = "active"
	PackageCancelled        PackageStatus = "cancelled"
)

// TaskStatus 描述入职任务的状态。
type TaskStatus string

const (
	OnboardingPending    TaskStatus = "pending"
	OnboardingRunning    TaskStatus = "running"
	OnboardingSuccess    TaskStatus = "success"
	OnboardingFailed     TaskStatus = "failed"
	OnboardingBlocked    TaskStatus = "blocked"
	OnboardingRolledBack TaskStatus = "rolled_back"
)

// GrantStatus 描述访问授权的激活状态。
type GrantStatus string

const (
	GrantPendingActivation GrantStatus = "pending_activation"
	GrantActive            GrantStatus = "active"
	GrantRevoked           GrantStatus = "revoked"
)

// OnboardingTask 是入职包中的一项配置任务。
type OnboardingTask struct {
	TaskID     string
	PackageID  string
	DependsOn  []string
	Reversible bool
	Status     TaskStatus
	Failure    string
	Layer      int
}

// Grant 是入职包声明的一项访问授权。
type Grant struct {
	GrantKey  string
	PackageID string
	TaskID    string
	Status    GrantStatus
}

// Package 是入职包实例。
type Package struct {
	PackageID   string
	PersonID    string
	EffectiveAt time.Time
	Status      PackageStatus
	Version     int
}

// CancelReport 描述取消入职包时的回滚与回收范围。
type CancelReport struct {
	PackageID     string
	Status        PackageStatus
	RolledBack    []string
	Recycled      []string
	RevokedGrants []string
}

// ActivationResult 描述生效日激活的结果。
type ActivationResult struct {
	PackageID       string
	Status          PackageStatus
	ActivatedGrants []string
	PendingGrants   []string
}

// OrgOnboardingPackage 管理入职包、依赖任务与授权激活。
type OrgOnboardingPackage struct {
}

// NewOrgOnboardingPackage 创建入职包服务。
func NewOrgOnboardingPackage() *OrgOnboardingPackage {
	return &OrgOnboardingPackage{}
}

// CreatePackage 创建入职包实例。
func (o *OrgOnboardingPackage) CreatePackage(packageID, personID string, effectiveAt time.Time) (Package, error) {
	return Package{}, errNotImplemented
}

// AddTask 向入职包添加任务及其依赖。
func (o *OrgOnboardingPackage) AddTask(packageID, taskID string, dependsOn []string, reversible bool) error {
	return errNotImplemented
}

// DeclareGrant 声明一项与任务关联的访问授权。
func (o *OrgOnboardingPackage) DeclareGrant(packageID, taskID, grantKey string) error {
	return errNotImplemented
}

// ExecuteTask 执行单个任务，fail 表示本次执行失败。
func (o *OrgOnboardingPackage) ExecuteTask(packageID, taskID string, fail bool) (OnboardingTask, error) {
	return OnboardingTask{}, errNotImplemented
}

// Activate 在生效日到达且任务全部成功后激活授权。
func (o *OrgOnboardingPackage) Activate(packageID string, at time.Time) (ActivationResult, error) {
	return ActivationResult{}, errNotImplemented
}

// Cancel 取消入职包，只回滚可逆任务并回收不可逆任务的产物。
func (o *OrgOnboardingPackage) Cancel(packageID string) (CancelReport, error) {
	return CancelReport{}, errNotImplemented
}

// Package 返回入职包当前状态。
func (o *OrgOnboardingPackage) Package(packageID string) (Package, bool) {
	return Package{}, false
}

// Tasks 返回入职包下的任务清单。
func (o *OrgOnboardingPackage) Tasks(packageID string) []OnboardingTask {
	return nil
}

// Task 返回单个任务。
func (o *OrgOnboardingPackage) Task(packageID, taskID string) (OnboardingTask, bool) {
	return OnboardingTask{}, false
}

// Grants 返回入职包下的授权清单。
func (o *OrgOnboardingPackage) Grants(packageID string) []Grant {
	return nil
}

// RollbackReport 返回最近一次取消的回滚报告。
func (o *OrgOnboardingPackage) RollbackReport(packageID string) (CancelReport, bool) {
	return CancelReport{}, false
}
