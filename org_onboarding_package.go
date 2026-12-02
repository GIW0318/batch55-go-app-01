package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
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
	// ErrLimitExceeded 表示单包任务数或授权条数超过上限。
	ErrLimitExceeded = errors.New("org onboarding: package registration limit exceeded")
	// ErrInvalidArgument 表示入参为空或非法。
	ErrInvalidArgument = errors.New("org onboarding: invalid argument")
)

const (
	// MaxTasksPerPackage 限制单个入职包允许登记的任务数。
	MaxTasksPerPackage = 64
	// MaxGrantsPerPackage 限制单个入职包允许声明的授权条数。
	MaxGrantsPerPackage = 128
)

// 取消处置分类，写入 CancelStep.Classification，供回滚报告逐条解释去向。
const (
	// CancelStepRolledBack 表示可逆且已成功的任务已按逆层级回滚。
	CancelStepRolledBack = "rolled_back"
	// CancelStepRecycled 表示不可逆且已成功的任务进入回收清单并开具回收单。
	CancelStepRecycled = "recycled"
	// CancelStepSkipped 表示任务没有成功产物，无需回滚或回收。
	CancelStepSkipped = "skipped"
	// CancelStepGrantRevoked 表示已激活授权已走撤销流程（记录保留，不删除）。
	CancelStepGrantRevoked = "grant_revoked"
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

// CancelStep 描述取消报告中单个任务或授权的处置结果与回收去向。
type CancelStep struct {
	TaskID         string
	Layer          int
	Classification string
	Destination    string
	Detail         string
}

// CancelReport 描述取消入职包时的回滚与回收范围。
type CancelReport struct {
	PackageID     string
	Status        PackageStatus
	RolledBack    []string
	Recycled      []string
	RevokedGrants []string
	Steps         []CancelStep
}

// ActivationResult 描述生效日激活的结果。
type ActivationResult struct {
	PackageID       string
	Status          PackageStatus
	ActivatedGrants []string
	PendingGrants   []string
}

// GrantExplanation 是授权清单中单条授权的逐条解释，可指回具体任务与生效时刻。
type GrantExplanation struct {
	GrantKey    string
	PackageID   string
	PersonID    string
	TaskID      string
	TaskStatus  TaskStatus
	GrantStatus GrantStatus
	EffectiveAt time.Time
	DeclaredAt  time.Time
	ActivatedAt time.Time
	RevokedAt   time.Time
	Reason      string
}

// personDayKey 是“同一人员 + 同一生效绝对时刻”的幂等键。
type personDayKey struct {
	personID    string
	effectiveNS int64
}

// taskRecord 在 OnboardingTask 值之外保存登记序号与最近变更时刻。
type taskRecord struct {
	task      OnboardingTask
	seq       int
	updatedAt time.Time
}

// grantRecord 在 Grant 值之外保存声明、激活与撤销时刻，用于逐条解释。
type grantRecord struct {
	grant       Grant
	declaredAt  time.Time
	activatedAt time.Time
	revokedAt   time.Time
}

// packageState 是单个入职包的完整账本；所有字段只在持有 OrgOnboardingPackage.mu 时访问。
type packageState struct {
	pkg              Package
	dedupKey         personDayKey
	tasks            map[string]*taskRecord
	taskOrder        []string
	grants           map[string]*grantRecord
	grantOrder       []string
	report           *CancelReport
	createdAt        time.Time
	cancelledAt      time.Time
	activatedAt      time.Time
	effectiveHistory []time.Time
}

// OrgOnboardingPackage 管理入职包、依赖任务与授权激活。
// 服务内一把互斥锁串行化同一进程内的全部包操作：同一包的任务执行、
// 授权激活与取消不会交错，读方拿到的永远是完整且一致的清单快照。
type OrgOnboardingPackage struct {
	mu        sync.Mutex
	packages  map[string]*packageState
	aliases   map[string]string
	personDay map[personDayKey]string
}

// NewOrgOnboardingPackage 创建入职包服务。
func NewOrgOnboardingPackage() *OrgOnboardingPackage {
	return &OrgOnboardingPackage{
		packages:  make(map[string]*packageState),
		aliases:   make(map[string]string),
		personDay: make(map[personDayKey]string),
	}
}

// initLocked 兼容直接使用零值 OrgOnboardingPackage{} 的调用方式。
func (o *OrgOnboardingPackage) initLocked() {
	if o.packages == nil {
		o.packages = make(map[string]*packageState)
	}
	if o.aliases == nil {
		o.aliases = make(map[string]string)
	}
	if o.personDay == nil {
		o.personDay = make(map[personDayKey]string)
	}
}

// resolveLocked 按包标识解析规范实例；重复提交产生的别名也指向同一实例。
func (o *OrgOnboardingPackage) resolveLocked(packageID string) (*packageState, bool) {
	if st, ok := o.packages[packageID]; ok {
		return st, true
	}
	if canonicalID, ok := o.aliases[packageID]; ok {
		st, ok := o.packages[canonicalID]
		return st, ok
	}
	return nil, false
}

func cloneTask(task OnboardingTask) OnboardingTask {
	if task.DependsOn != nil {
		task.DependsOn = append([]string(nil), task.DependsOn...)
	}
	return task
}

func cloneReport(report CancelReport) CancelReport {
	copied := report
	copied.RolledBack = append([]string(nil), report.RolledBack...)
	copied.Recycled = append([]string(nil), report.Recycled...)
	copied.RevokedGrants = append([]string(nil), report.RevokedGrants...)
	copied.Steps = append([]CancelStep(nil), report.Steps...)
	return copied
}

// recomputeLayersLocked 按依赖最长路径计算层级：无前置为 0，否则为 max(前置层级)+1。
// 同时做三色 DFS 环检测，发现环返回 ErrDependencyCycle。
func recomputeLayersLocked(st *packageState) error {
	color := make(map[string]int, len(st.tasks)) // 0=未访问 1=访问中 2=完成

	var visit func(taskID string) (int, error)
	visit = func(taskID string) (int, error) {
		record, ok := st.tasks[taskID]
		if !ok {
			return 0, fmt.Errorf("%w: %s", ErrDependencyNotFound, taskID)
		}
		switch color[taskID] {
		case 1:
			return 0, fmt.Errorf("%w: %s", ErrDependencyCycle, taskID)
		case 2:
			return record.task.Layer, nil
		}
		color[taskID] = 1

		maxDepLayer := -1
		for _, depID := range record.task.DependsOn {
			depLayer, err := visit(depID)
			if err != nil {
				return 0, err
			}
			if depLayer > maxDepLayer {
				maxDepLayer = depLayer
			}
		}

		color[taskID] = 2
		if maxDepLayer < 0 {
			record.task.Layer = 0
		} else {
			record.task.Layer = maxDepLayer + 1
		}
		return record.task.Layer, nil
	}

	for _, taskID := range st.taskOrder {
		if _, err := visit(taskID); err != nil {
			return err
		}
	}
	return nil
}

// allTasksSucceededLocked 判断包内任务是否全部成功（空包视为 vacuous true）。
func allTasksSucceededLocked(st *packageState) bool {
	for _, taskID := range st.taskOrder {
		if st.tasks[taskID].task.Status != OnboardingSuccess {
			return false
		}
	}
	return true
}

// activationResultLocked 构建当前授权清单对应的激活结果（调用方持锁）。
func activationResultLocked(st *packageState) ActivationResult {
	activated := make([]string, 0, len(st.grantOrder))
	pending := make([]string, 0)
	for _, grantKey := range st.grantOrder {
		switch st.grants[grantKey].grant.Status {
		case GrantActive:
			activated = append(activated, grantKey)
		case GrantPendingActivation:
			pending = append(pending, grantKey)
		}
	}
	return ActivationResult{
		PackageID:       st.pkg.PackageID,
		Status:          st.pkg.Status,
		ActivatedGrants: activated,
		PendingGrants:   pending,
	}
}

// CreatePackage 创建入职包实例。
// 同一人员同一生效绝对时刻重复提交时返回原实例（幂等），不新建任务、不重复声明授权；
// 同一 packageID 被不同人员或不同生效时刻复用则返回 ErrPackageExists。
func (o *OrgOnboardingPackage) CreatePackage(packageID, personID string, effectiveAt time.Time) (Package, error) {
	if packageID == "" || personID == "" {
		return Package{}, fmt.Errorf("%w: packageID 与 personID 不能为空", ErrInvalidArgument)
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	if existing, ok := o.packages[packageID]; ok {
		if existing.pkg.PersonID == personID && existing.pkg.EffectiveAt.Equal(effectiveAt) {
			return existing.pkg, nil
		}
		return Package{}, fmt.Errorf("%w: %s", ErrPackageExists, packageID)
	}

	key := personDayKey{personID: personID, effectiveNS: effectiveAt.UnixNano()}
	if canonicalID, ok := o.personDay[key]; ok {
		canonical := o.packages[canonicalID]
		o.aliases[packageID] = canonicalID
		return canonical.pkg, nil
	}

	now := time.Now()
	state := &packageState{
		pkg: Package{
			PackageID:   packageID,
			PersonID:    personID,
			EffectiveAt: effectiveAt,
			Status:      PackageCreated,
			Version:     1,
		},
		dedupKey:         key,
		tasks:            make(map[string]*taskRecord),
		grants:           make(map[string]*grantRecord),
		createdAt:        now,
		effectiveHistory: []time.Time{effectiveAt},
	}
	o.packages[packageID] = state
	o.personDay[key] = packageID
	return state.pkg, nil
}

// AddTask 向入职包添加任务及其依赖。依赖必须已登记，自依赖或成环拒绝；
// 层级按依赖最长路径计算。首次登记任务后包从 created 进入 preparing。
func (o *OrgOnboardingPackage) AddTask(packageID, taskID string, dependsOn []string, reversible bool) error {
	if packageID == "" || taskID == "" {
		return fmt.Errorf("%w: packageID 与 taskID 不能为空", ErrInvalidArgument)
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok {
		return fmt.Errorf("%w: %s", ErrPackageNotFound, packageID)
	}
	switch state.pkg.Status {
	case PackageCancelled:
		return fmt.Errorf("%w: %s", ErrPackageCancelled, state.pkg.PackageID)
	case PackageActive:
		return fmt.Errorf("%w: %s", ErrPackageActive, state.pkg.PackageID)
	}

	if _, exists := state.tasks[taskID]; exists {
		return fmt.Errorf("%w: %s", ErrTaskExists, taskID)
	}
	if len(state.taskOrder) >= MaxTasksPerPackage {
		return fmt.Errorf("%w: 单包任务数上限为 %d", ErrLimitExceeded, MaxTasksPerPackage)
	}

	deps := append([]string(nil), dependsOn...)
	for _, depID := range deps {
		if depID == taskID {
			return fmt.Errorf("%w: 任务 %s 不能依赖自身", ErrDependencyCycle, taskID)
		}
		if _, ok := state.tasks[depID]; !ok {
			return fmt.Errorf("%w: 任务 %s 的前置 %s 未登记", ErrDependencyNotFound, taskID, depID)
		}
	}

	record := &taskRecord{
		task: OnboardingTask{
			TaskID:     taskID,
			PackageID:  state.pkg.PackageID,
			DependsOn:  deps,
			Reversible: reversible,
			Status:     OnboardingPending,
			Layer:      0,
		},
		seq:       len(state.taskOrder),
		updatedAt: time.Now(),
	}
	state.tasks[taskID] = record
	state.taskOrder = append(state.taskOrder, taskID)

	if err := recomputeLayersLocked(state); err != nil {
		delete(state.tasks, taskID)
		state.taskOrder = state.taskOrder[:len(state.taskOrder)-1]
		return err
	}

	if state.pkg.Status == PackageCreated || state.pkg.Status == PackagePendingEffective {
		state.pkg.Status = PackagePreparing
	}
	state.pkg.Version++
	return nil
}

// DeclareGrant 声明一项与具体任务关联的访问授权。授权在激活前一律 pending_activation，
// 不随任务成功提前放出；同一包内授权标识重复返回 ErrGrantExists。
func (o *OrgOnboardingPackage) DeclareGrant(packageID, taskID, grantKey string) error {
	if packageID == "" || taskID == "" || grantKey == "" {
		return fmt.Errorf("%w: packageID、taskID 与 grantKey 不能为空", ErrInvalidArgument)
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok {
		return fmt.Errorf("%w: %s", ErrPackageNotFound, packageID)
	}
	switch state.pkg.Status {
	case PackageCancelled:
		return fmt.Errorf("%w: %s", ErrPackageCancelled, state.pkg.PackageID)
	case PackageActive:
		return fmt.Errorf("%w: %s", ErrPackageActive, state.pkg.PackageID)
	}

	if _, ok := state.tasks[taskID]; !ok {
		return fmt.Errorf("%w: 授权 %s 关联的任务 %s 不存在", ErrTaskNotFound, grantKey, taskID)
	}
	if _, exists := state.grants[grantKey]; exists {
		return fmt.Errorf("%w: %s", ErrGrantExists, grantKey)
	}
	if len(state.grantOrder) >= MaxGrantsPerPackage {
		return fmt.Errorf("%w: 单包授权条数上限为 %d", ErrLimitExceeded, MaxGrantsPerPackage)
	}

	now := time.Now()
	state.grants[grantKey] = &grantRecord{
		grant: Grant{
			GrantKey:  grantKey,
			PackageID: state.pkg.PackageID,
			TaskID:    taskID,
			Status:    GrantPendingActivation,
		},
		declaredAt: now,
	}
	state.grantOrder = append(state.grantOrder, grantKey)
	state.pkg.Version++
	return nil
}

// ExecuteTask 执行单个任务。fail=true 表示任务自身执行失败（任务转 failed，
// 方法本身返回 nil error，与用例契约一致）。执行前硬检查全部前置：
// 前置已失败/被阻断时，当前任务转 blocked 并把原因记在自己身上，返回 ErrTaskBlocked；
// 前置仍 pending/running 时本次调用被拒绝但任务保持 pending，不跨支路记错误。
// 已成功任务重复执行直接返回成功（幂等）；failed/blocked 任务允许在前置恢复后重跑。
func (o *OrgOnboardingPackage) ExecuteTask(packageID, taskID string, fail bool) (OnboardingTask, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok {
		return OnboardingTask{}, fmt.Errorf("%w: %s", ErrPackageNotFound, packageID)
	}
	if state.pkg.Status == PackageCancelled {
		if record, ok := state.tasks[taskID]; ok {
			return cloneTask(record.task), fmt.Errorf("%w: %s", ErrPackageCancelled, state.pkg.PackageID)
		}
		return OnboardingTask{}, fmt.Errorf("%w: %s", ErrPackageCancelled, state.pkg.PackageID)
	}
	if state.pkg.Status == PackageActive {
		return OnboardingTask{}, fmt.Errorf("%w: %s", ErrPackageActive, state.pkg.PackageID)
	}

	record, ok := state.tasks[taskID]
	if !ok {
		return OnboardingTask{}, fmt.Errorf("%w: %s/%s", ErrTaskNotFound, packageID, taskID)
	}

	if record.task.Status == OnboardingSuccess {
		return cloneTask(record.task), nil
	}
	if record.task.Status == OnboardingRolledBack {
		return cloneTask(record.task), fmt.Errorf("%w: %s", ErrPackageCancelled, state.pkg.PackageID)
	}

	// 依赖闸门：任一前置未成功都不允许执行本任务。
	for _, depID := range record.task.DependsOn {
		dep, ok := state.tasks[depID]
		if !ok {
			return cloneTask(record.task), fmt.Errorf("%w: 任务 %s 的前置 %s 未登记", ErrDependencyNotFound, taskID, depID)
		}
		switch dep.task.Status {
		case OnboardingSuccess:
			continue
		case OnboardingFailed, OnboardingBlocked, OnboardingRolledBack:
			reason := fmt.Sprintf("前置任务 %s 未成功（状态=%s）", depID, dep.task.Status)
			if dep.task.Failure != "" {
				reason += "，前置原因：" + dep.task.Failure
			}
			record.task.Status = OnboardingBlocked
			record.task.Failure = reason
			record.updatedAt = time.Now()
			state.pkg.Version++
			return cloneTask(record.task), fmt.Errorf("%w: %s", ErrTaskBlocked, reason)
		default: // pending / running：前置尚无结论，拒绝本次执行但不改变本任务状态。
			reason := fmt.Sprintf("前置任务 %s 尚未成功（状态=%s）", depID, dep.task.Status)
			return cloneTask(record.task), fmt.Errorf("%w: %s", ErrTaskBlocked, reason)
		}
	}

	// 全部前置成功，落本任务执行结果。
	now := time.Now()
	if fail {
		record.task.Status = OnboardingFailed
		record.task.Failure = fmt.Sprintf("任务 %s 执行失败（fail 标记）", taskID)
	} else {
		record.task.Status = OnboardingSuccess
		record.task.Failure = ""
	}
	record.updatedAt = now
	state.pkg.Version++

	if allTasksSucceededLocked(state) {
		state.pkg.Status = PackagePendingEffective
	}
	return cloneTask(record.task), nil
}

// Activate 在生效日绝对时刻到达且全部任务成功后，于同一临界区内把全部授权
// 从 pending_activation 原子翻转为 active，返回激活清单。
// 未到生效时刻返回 ErrNotEffectiveYet 且不写任何状态；任务未全部成功返回
// ErrTasksIncomplete；已激活包重复调用幂等返回原清单，不重复发放授权。
func (o *OrgOnboardingPackage) Activate(packageID string, at time.Time) (ActivationResult, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok {
		return ActivationResult{}, fmt.Errorf("%w: %s", ErrPackageNotFound, packageID)
	}
	if state.pkg.Status == PackageCancelled {
		return ActivationResult{PackageID: state.pkg.PackageID, Status: PackageCancelled},
			fmt.Errorf("%w: %s", ErrPackageCancelled, state.pkg.PackageID)
	}
	if state.pkg.Status == PackageActive {
		return activationResultLocked(state), nil
	}

	// 生效日按绝对时刻判定：at 早于 EffectiveAt 一律拒绝，授权保持不变。
	if at.Before(state.pkg.EffectiveAt) {
		return ActivationResult{PackageID: state.pkg.PackageID, Status: state.pkg.Status},
			fmt.Errorf("%w: 调用时刻=%s，生效时刻=%s",
				ErrNotEffectiveYet, at.UTC().Format(time.RFC3339Nano), state.pkg.EffectiveAt.UTC().Format(time.RFC3339Nano))
	}

	for _, taskID := range state.taskOrder {
		if state.tasks[taskID].task.Status != OnboardingSuccess {
			return ActivationResult{PackageID: state.pkg.PackageID, Status: state.pkg.Status},
				fmt.Errorf("%w: 任务 %s 当前状态=%s", ErrTasksIncomplete, taskID, state.tasks[taskID].task.Status)
		}
	}

	// 原子激活：包状态与整份授权清单在同一把锁内一起翻转，读者看不到中间态。
	state.pkg.Status = PackageActive
	state.pkg.Version++
	state.activatedAt = at

	activated := make([]string, 0, len(state.grantOrder))
	for _, grantKey := range state.grantOrder {
		grant := state.grants[grantKey]
		grant.grant.Status = GrantActive
		grant.activatedAt = at
		activated = append(activated, grantKey)
	}

	return ActivationResult{
		PackageID:       state.pkg.PackageID,
		Status:          PackageActive,
		ActivatedGrants: activated,
		PendingGrants:   []string{},
	}, nil
}

// Cancel 取消入职包：
//   - 可逆且已成功的任务按层级逆序回滚（先下游后上游），状态置 rolled_back；
//   - 不可逆但已成功的任务不能抹除已建产物，进入回收清单并生成回收单，状态保留 success；
//   - 已激活授权一律转 revoked（撤销而非删除）；从未到激活点的待激活授权从未发放，记录保留；
//   - 报告逐条列出任务标识、层级与回收去向，保存后可经 RollbackReport 复查。
//
// 重复取消幂等返回同一份报告，不会二次回滚或二次撤销。
func (o *OrgOnboardingPackage) Cancel(packageID string) (CancelReport, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok {
		return CancelReport{}, fmt.Errorf("%w: %s", ErrPackageNotFound, packageID)
	}
	if state.report != nil {
		return cloneReport(*state.report), nil
	}

	report := CancelReport{
		PackageID: state.pkg.PackageID,
		Status:    PackageCancelled,
	}
	steps := make([]CancelStep, 0, len(state.taskOrder)+len(state.grantOrder))

	rollbackCandidates := make([]*taskRecord, 0)
	recycleCandidates := make([]*taskRecord, 0)
	for _, taskID := range state.taskOrder {
		record := state.tasks[taskID]
		if record.task.Status != OnboardingSuccess {
			continue
		}
		if record.task.Reversible {
			rollbackCandidates = append(rollbackCandidates, record)
		} else {
			recycleCandidates = append(recycleCandidates, record)
		}
	}

	// 逆层级回滚：Layer 大的下游先回滚；同层无依赖关系，按登记序号稳定排序。
	sort.SliceStable(rollbackCandidates, func(i, j int) bool {
		if rollbackCandidates[i].task.Layer != rollbackCandidates[j].task.Layer {
			return rollbackCandidates[i].task.Layer > rollbackCandidates[j].task.Layer
		}
		return rollbackCandidates[i].seq < rollbackCandidates[j].seq
	})
	for _, record := range rollbackCandidates {
		record.task.Status = OnboardingRolledBack
		record.updatedAt = time.Now()
		report.RolledBack = append(report.RolledBack, record.task.TaskID)
		steps = append(steps, CancelStep{
			TaskID:         record.task.TaskID,
			Layer:          record.task.Layer,
			Classification: CancelStepRolledBack,
			Destination:    "rollback-backout",
			Detail: fmt.Sprintf(
				"任务可逆且已成功（层级 %d），按逆层级顺序执行回滚，变更已撤销，任务状态置为 rolled_back",
				record.task.Layer),
		})
	}

	// 不可逆任务：账号等产物已经建成，不能当成没发生过，只能开回收单进入回收清单。
	sort.SliceStable(recycleCandidates, func(i, j int) bool {
		if recycleCandidates[i].task.Layer != recycleCandidates[j].task.Layer {
			return recycleCandidates[i].task.Layer > recycleCandidates[j].task.Layer
		}
		return recycleCandidates[i].seq < recycleCandidates[j].seq
	})
	for _, record := range recycleCandidates {
		ticket := fmt.Sprintf("recycle-ticket:%s:%s", state.pkg.PackageID, record.task.TaskID)
		report.Recycled = append(report.Recycled, record.task.TaskID)
		steps = append(steps, CancelStep{
			TaskID:         record.task.TaskID,
			Layer:          record.task.Layer,
			Classification: CancelStepRecycled,
			Destination:    ticket,
			Detail: fmt.Sprintf(
				"任务不可逆且已成功（层级 %d），已创建的账号/资源无法回滚抹除，转入回收清单并开具回收单 %s，任务状态保留 success",
				record.task.Layer, ticket),
		})
	}

	// 其余任务没有成功产物：逐条标注跳过原因，保证报告覆盖全部任务。
	for _, taskID := range state.taskOrder {
		record := state.tasks[taskID]
		switch record.task.Status {
		case OnboardingRolledBack, OnboardingSuccess:
			continue
		default:
			steps = append(steps, CancelStep{
				TaskID:         record.task.TaskID,
				Layer:          record.task.Layer,
				Classification: CancelStepSkipped,
				Destination:    "none",
				Detail: fmt.Sprintf(
					"任务当前状态=%s%s，未产生可回滚或可回收的成功产物",
					record.task.Status,
					withFailureSuffix(record.task.Failure)),
			})
		}
	}

	// 已激活授权必须撤销而不是删除；待激活授权从未发放，不进入撤销清单。
	now := time.Now()
	for _, grantKey := range state.grantOrder {
		grant := state.grants[grantKey]
		if grant.grant.Status != GrantActive {
			continue
		}
		grant.grant.Status = GrantRevoked
		grant.revokedAt = now
		report.RevokedGrants = append(report.RevokedGrants, grantKey)
		steps = append(steps, CancelStep{
			TaskID:         grant.grant.TaskID,
			Layer:          state.tasks[grant.grant.TaskID].task.Layer,
			Classification: CancelStepGrantRevoked,
			Destination:    "grant-revoke:" + grantKey,
			Detail: fmt.Sprintf(
				"授权 %s 已在生效时刻激活，取消后走撤销流程（状态 revoked，记录保留不删除）",
				grantKey),
		})
	}

	report.Steps = steps
	state.report = &report
	state.cancelledAt = now
	state.pkg.Status = PackageCancelled
	state.pkg.Version++

	return cloneReport(report), nil
}

func withFailureSuffix(failure string) string {
	if failure == "" {
		return ""
	}
	return "（原因：" + failure + "）"
}

// PostponeEffectiveAt 将入职包的生效日推迟到新的绝对时刻。
// 仅允许在 created/preparing/pending_effective 阶段调整；已激活或已取消的包拒绝。
// 推迟不改变任何已完成任务的状态，授权继续保持待激活，等待新的生效时刻。
func (o *OrgOnboardingPackage) PostponeEffectiveAt(packageID string, effectiveAt time.Time) (Package, error) {
	return o.rescheduleEffective(packageID, effectiveAt)
}

// RescheduleEffectiveAt 是 PostponeEffectiveAt 的同义入口。
func (o *OrgOnboardingPackage) RescheduleEffectiveAt(packageID string, effectiveAt time.Time) (Package, error) {
	return o.rescheduleEffective(packageID, effectiveAt)
}

func (o *OrgOnboardingPackage) rescheduleEffective(packageID string, effectiveAt time.Time) (Package, error) {
	if effectiveAt.IsZero() {
		return Package{}, fmt.Errorf("%w: 新生效时刻不能为空", ErrInvalidArgument)
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok {
		return Package{}, fmt.Errorf("%w: %s", ErrPackageNotFound, packageID)
	}
	switch state.pkg.Status {
	case PackageCancelled:
		return Package{}, fmt.Errorf("%w: %s", ErrPackageCancelled, state.pkg.PackageID)
	case PackageActive:
		return Package{}, fmt.Errorf("%w: %s", ErrPackageActive, state.pkg.PackageID)
	}

	oldKey := state.dedupKey
	newKey := personDayKey{personID: state.pkg.PersonID, effectiveNS: effectiveAt.UnixNano()}
	delete(o.personDay, oldKey)
	o.personDay[newKey] = state.pkg.PackageID
	state.dedupKey = newKey

	state.pkg.EffectiveAt = effectiveAt
	state.effectiveHistory = append(state.effectiveHistory, effectiveAt)
	state.pkg.Version++
	return state.pkg, nil
}

// Package 返回入职包当前状态（值副本）。
func (o *OrgOnboardingPackage) Package(packageID string) (Package, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok {
		return Package{}, false
	}
	return state.pkg, true
}

// Tasks 返回入职包下的任务清单（按登记顺序，切片为副本）。
func (o *OrgOnboardingPackage) Tasks(packageID string) []OnboardingTask {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok {
		return nil
	}
	tasks := make([]OnboardingTask, 0, len(state.taskOrder))
	for _, taskID := range state.taskOrder {
		tasks = append(tasks, cloneTask(state.tasks[taskID].task))
	}
	return tasks
}

// Task 返回单个任务（DependsOn 为副本）。
func (o *OrgOnboardingPackage) Task(packageID, taskID string) (OnboardingTask, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok {
		return OnboardingTask{}, false
	}
	record, ok := state.tasks[taskID]
	if !ok {
		return OnboardingTask{}, false
	}
	return cloneTask(record.task), true
}

// Grants 返回入职包下的授权清单（按声明顺序的完整快照）。
func (o *OrgOnboardingPackage) Grants(packageID string) []Grant {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok {
		return nil
	}
	grants := make([]Grant, 0, len(state.grantOrder))
	for _, grantKey := range state.grantOrder {
		grants = append(grants, state.grants[grantKey].grant)
	}
	return grants
}

// RollbackReport 返回最近一次取消的回滚报告副本；未取消过返回 false。
func (o *OrgOnboardingPackage) RollbackReport(packageID string) (CancelReport, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok || state.report == nil {
		return CancelReport{}, false
	}
	return cloneReport(*state.report), true
}

// ExplainGrants 按人逐条解释授权清单：每条授权为什么待激活、为什么已激活、
// 为什么被撤销或未激活，都指回关联任务（状态/层级/失败原因）与生效时刻。
func (o *OrgOnboardingPackage) ExplainGrants(packageID string) ([]GrantExplanation, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.initLocked()

	state, ok := o.resolveLocked(packageID)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrPackageNotFound, packageID)
	}

	explanations := make([]GrantExplanation, 0, len(state.grantOrder))
	for _, grantKey := range state.grantOrder {
		record := state.grants[grantKey]
		var taskStatus TaskStatus
		layer := -1
		failure := ""
		if task, exists := state.tasks[record.grant.TaskID]; exists {
			taskStatus = task.task.Status
			layer = task.task.Layer
			failure = task.task.Failure
		}
		explanations = append(explanations, GrantExplanation{
			GrantKey:    grantKey,
			PackageID:   state.pkg.PackageID,
			PersonID:    state.pkg.PersonID,
			TaskID:      record.grant.TaskID,
			TaskStatus:  taskStatus,
			GrantStatus: record.grant.Status,
			EffectiveAt: state.pkg.EffectiveAt,
			DeclaredAt:  record.declaredAt,
			ActivatedAt: record.activatedAt,
			RevokedAt:   record.revokedAt,
			Reason:      explainGrantReason(state, record, taskStatus, layer, failure),
		})
	}
	return explanations, nil
}

func explainGrantReason(state *packageState, record *grantRecord, taskStatus TaskStatus, layer int, failure string) string {
	effectiveText := state.pkg.EffectiveAt.UTC().Format(time.RFC3339)
	taskRef := fmt.Sprintf("关联任务 %s（层级 %d，状态 %s）", record.grant.TaskID, layer, taskStatus)

	switch record.grant.Status {
	case GrantActive:
		return fmt.Sprintf(
			"授权 %s：%s；任务成功后授权并不提前放出，须等到生效时刻 %s 由 Activate 统一激活，实际激活时刻 %s，授权当前为已激活。",
			record.grant.GrantKey, taskRef, effectiveText, record.activatedAt.UTC().Format(time.RFC3339))
	case GrantRevoked:
		return fmt.Sprintf(
			"授权 %s：%s；该授权曾于生效时刻 %s（实际激活时刻 %s）统一发放，入职包 %s 于 %s 取消，已激活授权按约束走撤销而非删除，撤销时刻 %s，授权当前为已撤销。",
			record.grant.GrantKey, taskRef, effectiveText,
			record.activatedAt.UTC().Format(time.RFC3339),
			state.pkg.PackageID, state.cancelledAt.UTC().Format(time.RFC3339),
			record.revokedAt.UTC().Format(time.RFC3339))
	default:
		if state.pkg.Status == PackageCancelled {
			return fmt.Sprintf(
				"授权 %s：%s；入职包已在生效时刻 %s 之前/当日取消（取消时刻 %s），授权从未进入统一激活点、未实际发放，记录保留为待激活，用于解释其未激活原因。",
				record.grant.GrantKey, taskRef, effectiveText,
				state.cancelledAt.UTC().Format(time.RFC3339))
		}
		if taskStatus != OnboardingSuccess {
			return fmt.Sprintf(
				"授权 %s：%s%s；前置链路未全部成功，入职包尚未进入待生效；授权在生效时刻 %s 之前一律待激活，不会随任务执行结果提前放出。",
				record.grant.GrantKey, taskRef, withFailureSuffix(failure), effectiveText)
		}
		return fmt.Sprintf(
			"授权 %s：%s 且任务已成功；访问授权不跟着任务成功放出，必须等到绝对生效时刻 %s 调用 Activate 才统一转为已激活，当前为待激活。",
			record.grant.GrantKey, taskRef, effectiveText)
	}
}
