package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// 单客户同时保留的断言数与单条断言的支撑数上限。
const (
	MaxActiveAssertionsPerCustomer = 20
	MaxSupportsPerAssertion        = 8
)

var (
	ErrNotImplemented    = errors.New("crm_tag_assertion: not implemented")
	ErrInvalidArgument   = errors.New("crm_tag_assertion: invalid argument")
	ErrAssertionNotFound = errors.New("crm_tag_assertion: assertion not found")
	ErrSupportNotFound   = errors.New("crm_tag_assertion: support not found")
	ErrSupportLimit      = errors.New("crm_tag_assertion: support limit reached")
	ErrAssertionArchived = errors.New("crm_tag_assertion: assertion archived")
	ErrNoActiveSupport   = errors.New("crm_tag_assertion: no active support")
)

// Level 是标签可信级别，数值越大可信度越高。
type Level int

const (
	LevelUnknown Level = iota
	LevelLow
	LevelMedium
	LevelHigh
)

// AssertionState 描述断言的生命周期状态。
type AssertionState int

const (
	AssertionCandidate    AssertionState = iota // 候选
	AssertionSupported                          // 支撑中
	AssertionEstablished                        // 已确立
	AssertionInsufficient                       // 依据不足
	AssertionArchived                           // 已归档
)

// SupportState 描述来源支撑的生命周期状态。
type SupportState int

const (
	SupportActive     SupportState = iota // 有效
	SupportRetracted                      // 已撤回
	SupportSuperseded                     // 已替代
)

// EvidenceSupport 是一条来源支撑的输入描述。
type EvidenceSupport struct {
	SupportID   string
	Source      string
	EvidenceVer string
	Level       Level
	Deadline    int64
}

// SupportView 是支撑的只读视图。
type SupportView struct {
	SupportID   string
	Source      string
	EvidenceVer string
	Level       Level
	State       SupportState
	Deadline    int64
	AttachedAt  int64
	RetiredAt   int64
}

// AssertionView 是标签断言的只读视图。
type AssertionView struct {
	AssertionID   string
	CustomerID    string
	TagKey        string
	State         AssertionState
	Level         Level
	SupportCount  int
	DeclaredLevel Level
	CreatedAt     int64
}

// ReadResult 是按时间点读取标签的结果。
type ReadResult struct {
	CustomerID string
	TagKey     string
	State      AssertionState
	Level      Level
	Known      bool
	Reason     string
	At         int64
}

// HistoryEntry 是一条断言变更留痕。
type HistoryEntry struct {
	At        int64
	Action    string
	SupportID string
	FromState AssertionState
	ToState   AssertionState
	FromLevel Level
	ToLevel   Level
	Reason    string
}

type supportRecord struct {
	SupportID   string
	Source      string
	EvidenceVer string
	Level       Level
	State       SupportState
	Deadline    int64
	AttachedAt  int64
	RetiredAt   int64
}

type tagAssertion struct {
	AssertionID   string
	CustomerID    string
	TagKey        string
	DeclaredLevel Level
	State         AssertionState
	Level         Level
	CreatedAt     int64
	ArchivedAt    int64
	Supports      []*supportRecord
	History       []HistoryEntry
}

// CrmTagAssertion 管理客户标签断言与来源支撑。
//
// 支撑记录从不因撤回、替代或到期而删除。断言只保存声明上限，展示与读取
// 的级别始终由查询时刻仍有效的支撑推导。
type CrmTagAssertion struct {
	mu              sync.RWMutex
	assertions      map[string]*tagAssertion
	active          map[string]map[string]string
	archived        map[string]map[string]string
	aliases         map[string]map[string]string
	nextAssertionID uint64
}

type snapshotData struct {
	Version         int
	NextAssertionID uint64
	Assertions      []*tagAssertion
	Aliases         map[string]map[string]string
}

func NewCrmTagAssertion() *CrmTagAssertion {
	c := &CrmTagAssertion{}
	c.initLocked()
	return c
}

func (c *CrmTagAssertion) initLocked() {
	if c.assertions == nil {
		c.assertions = make(map[string]*tagAssertion)
	}
	if c.active == nil {
		c.active = make(map[string]map[string]string)
	}
	if c.archived == nil {
		c.archived = make(map[string]map[string]string)
	}
	if c.aliases == nil {
		c.aliases = make(map[string]map[string]string)
	}
}

func validLevel(level Level) bool {
	return level >= LevelUnknown && level <= LevelHigh
}

func validateKey(customerID, tagKey string, at int64) error {
	if customerID == "" || tagKey == "" || at < 0 {
		return ErrInvalidArgument
	}
	return nil
}

func (c *CrmTagAssertion) Assert(customerID, tagKey string, level Level, at int64) (AssertionView, error) {
	if err := validateKey(customerID, tagKey, at); err != nil || !validLevel(level) {
		return AssertionView{}, ErrInvalidArgument
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	canonical := c.resolveAliasLocked(customerID, tagKey)
	if a := c.findByKeyLocked(customerID, canonical); a != nil {
		if a.State == AssertionArchived {
			return AssertionView{}, ErrAssertionArchived
		}
		return a.viewAt(at), nil
	}

	if len(c.active[customerID]) >= MaxActiveAssertionsPerCustomer {
		c.archiveOldestLocked(customerID, at)
	}

	c.nextAssertionID++
	id := fmt.Sprintf("assertion-%d", c.nextAssertionID)
	for c.assertions[id] != nil {
		c.nextAssertionID++
		id = fmt.Sprintf("assertion-%d", c.nextAssertionID)
	}

	a := &tagAssertion{
		AssertionID:   id,
		CustomerID:    customerID,
		TagKey:        canonical,
		DeclaredLevel: level,
		State:         AssertionCandidate,
		Level:         LevelUnknown,
		CreatedAt:     at,
	}
	view := a.viewAt(at)
	c.assertions[id] = a
	if c.active[customerID] == nil {
		c.active[customerID] = make(map[string]string)
	}
	c.active[customerID][canonical] = id
	a.History = append(a.History, HistoryEntry{
		At:        at,
		Action:    "assert",
		FromState: AssertionCandidate,
		ToState:   view.State,
		FromLevel: LevelUnknown,
		ToLevel:   view.Level,
		Reason:    "tag assertion created with declared level as an upper bound",
	})
	a.State = view.State
	a.Level = view.Level
	return view, nil
}

func (c *CrmTagAssertion) AttachSupport(customerID, tagKey string, support EvidenceSupport, at int64) (AssertionView, error) {
	if err := validateKey(customerID, tagKey, at); err != nil ||
		support.SupportID == "" || support.Source == "" || support.EvidenceVer == "" ||
		!validLevel(support.Level) {
		return AssertionView{}, ErrInvalidArgument
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	a := c.findActiveLocked(customerID, tagKey)
	if a == nil {
		if exists := c.findByKeyLocked(customerID, c.resolveAliasLocked(customerID, tagKey)); exists != nil {
			return AssertionView{}, ErrAssertionArchived
		}
		return AssertionView{}, ErrAssertionNotFound
	}

	// 同一来源、同一证据版本只能存在一条记录。即使旧记录已撤回或已替代，
	// 再次提交同一版本也只返回当前视图，不生成影子支撑，不复活旧记录。
	for _, s := range a.Supports {
		if s.Source == support.Source && s.EvidenceVer == support.EvidenceVer {
			return a.viewAt(at), nil
		}
	}
	for _, s := range a.Supports {
		if s.SupportID == support.SupportID {
			return AssertionView{}, ErrInvalidArgument
		}
	}

	before := a.viewAt(at)
	activeAt := a.activeSupportsAt(at)

	// 同来源的新证据版本替代旧版本。被替代记录继续留在支撑与历史中，
	// 但不再进入级别计算。
	var superseding []*supportRecord
	for _, s := range a.Supports {
		if s.State == SupportActive && s.Source == support.Source && s.EvidenceVer != support.EvidenceVer {
			superseding = append(superseding, s)
		}
	}

	resultingActive := len(activeAt)
	for _, s := range superseding {
		if supportActiveAt(s, at) {
			resultingActive--
		}
	}
	if resultingActive >= MaxSupportsPerAssertion {
		return AssertionView{}, ErrSupportLimit
	}

	for _, old := range superseding {
		old.State = SupportSuperseded
		old.RetiredAt = at
		a.History = append(a.History, HistoryEntry{
			At:        at,
			Action:    "supersede",
			SupportID: old.SupportID,
			FromState: before.State,
			ToState:   before.State,
			FromLevel: before.Level,
			ToLevel:   before.Level,
			Reason:    fmt.Sprintf("source %q evidence version %q replaced by %q", old.Source, old.EvidenceVer, support.EvidenceVer),
		})
	}

	newSupport := &supportRecord{
		SupportID:   support.SupportID,
		Source:      support.Source,
		EvidenceVer: support.EvidenceVer,
		Level:       support.Level,
		State:       SupportActive,
		Deadline:    support.Deadline,
		AttachedAt:  at,
	}
	a.Supports = append(a.Supports, newSupport)

	after := a.viewAt(at)
	action := "attach"
	reason := fmt.Sprintf("support %q attached from source %q", support.SupportID, support.Source)
	if len(superseding) > 0 {
		reason = fmt.Sprintf("new evidence version %q attached; %d older version(s) superseded", support.EvidenceVer, len(superseding))
	}
	a.History = append(a.History, HistoryEntry{
		At:        at,
		Action:    action,
		SupportID: support.SupportID,
		FromState: before.State,
		ToState:   after.State,
		FromLevel: before.Level,
		ToLevel:   after.Level,
		Reason:    reason,
	})
	a.State = after.State
	a.Level = after.Level
	return after, nil
}

func (c *CrmTagAssertion) RetractSupport(customerID, tagKey, supportID string, at int64) (AssertionView, error) {
	if err := validateKey(customerID, tagKey, at); err != nil || supportID == "" {
		return AssertionView{}, ErrInvalidArgument
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	a := c.findActiveLocked(customerID, tagKey)
	if a == nil {
		if exists := c.findByKeyLocked(customerID, c.resolveAliasLocked(customerID, tagKey)); exists != nil {
			return AssertionView{}, ErrAssertionArchived
		}
		return AssertionView{}, ErrAssertionNotFound
	}

	var target *supportRecord
	for _, s := range a.Supports {
		if s.SupportID == supportID {
			target = s
			break
		}
	}
	if target == nil {
		return AssertionView{}, ErrSupportNotFound
	}

	// 已撤回或已替代的支撑不重复处理；Retract 可以安全重试。
	if target.State != SupportActive {
		return a.viewAt(at), nil
	}

	before := a.viewAt(at)
	target.State = SupportRetracted
	target.RetiredAt = at
	a.History = append(a.History, HistoryEntry{
		At:        at,
		Action:    "retract",
		SupportID: supportID,
		FromState: before.State,
		ToState:   before.State,
		FromLevel: before.Level,
		ToLevel:   before.Level,
		Reason:    fmt.Sprintf("support %q retracted; earlier reads remain unchanged", supportID),
	})

	after := a.viewAt(at)
	if after.State != before.State || after.Level != before.Level {
		a.History = append(a.History, HistoryEntry{
			At:        at,
			Action:    "degrade",
			SupportID: supportID,
			FromState: before.State,
			ToState:   after.State,
			FromLevel: before.Level,
			ToLevel:   after.Level,
			Reason:    "assertion state recomputed from remaining active supports",
		})
	}
	a.State = after.State
	a.Level = after.Level
	return after, nil
}

func (c *CrmTagAssertion) SupersedeEvidence(customerID, tagKey, source, evidenceVer, replacementVer string, at int64) (int, error) {
	if err := validateKey(customerID, tagKey, at); err != nil || source == "" || evidenceVer == "" || replacementVer == "" {
		return 0, ErrInvalidArgument
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	a := c.findActiveLocked(customerID, tagKey)
	if a == nil {
		if exists := c.findByKeyLocked(customerID, c.resolveAliasLocked(customerID, tagKey)); exists != nil {
			return 0, ErrAssertionArchived
		}
		return 0, ErrAssertionNotFound
	}

	before := a.viewAt(at)
	count := 0
	found := false
	for _, s := range a.Supports {
		if s.Source != source || s.EvidenceVer != evidenceVer {
			continue
		}
		found = true
		if s.State != SupportActive {
			continue
		}
		s.State = SupportSuperseded
		s.RetiredAt = at
		count++
		a.History = append(a.History, HistoryEntry{
			At:        at,
			Action:    "supersede",
			SupportID: s.SupportID,
			FromState: before.State,
			ToState:   before.State,
			FromLevel: before.Level,
			ToLevel:   before.Level,
			Reason:    fmt.Sprintf("source %q evidence version %q superseded by %q", source, evidenceVer, replacementVer),
		})
	}
	if !found {
		return 0, ErrSupportNotFound
	}

	after := a.viewAt(at)
	if count > 0 && (after.State != before.State || after.Level != before.Level) {
		a.History = append(a.History, HistoryEntry{
			At:        at,
			Action:    "degrade",
			FromState: before.State,
			ToState:   after.State,
			FromLevel: before.Level,
			ToLevel:   after.Level,
			Reason:    "assertion state recomputed after evidence supersession",
		})
	}
	a.State = after.State
	a.Level = after.Level
	return count, nil
}

func (c *CrmTagAssertion) Resolve(customerID, tagKey string, at int64) (ReadResult, error) {
	if err := validateKey(customerID, tagKey, at); err != nil {
		return ReadResult{}, ErrInvalidArgument
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	a := c.findByKeyLocked(customerID, c.resolveAliasLocked(customerID, tagKey))
	if a == nil {
		return ReadResult{}, ErrAssertionNotFound
	}

	result := ReadResult{
		CustomerID: customerID,
		TagKey:     a.TagKey,
		Level:      LevelUnknown,
		Known:      false,
		At:         at,
	}
	if at < a.CreatedAt {
		result.State = AssertionCandidate
		result.Reason = "unknown: assertion did not exist at the requested time"
		return result, nil
	}
	if a.State == AssertionArchived && at >= a.ArchivedAt {
		result.State = AssertionArchived
		result.Reason = "archived: assertion no longer participates in current reads; history remains available"
		return result, nil
	}

	view := a.viewAt(at)
	result.State = view.State
	result.Level = view.Level
	result.Known = view.SupportCount > 0 && view.Level != LevelUnknown
	switch view.State {
	case AssertionCandidate:
		result.Reason = "unknown: assertion has no support at the requested time"
	case AssertionInsufficient:
		result.Reason = "unknown: no active support remains after retraction, expiry, or supersession"
	case AssertionSupported:
		result.Reason = fmt.Sprintf("known: %d active support(s); level is the minimum of declared level and active support levels", view.SupportCount)
	case AssertionEstablished:
		result.Reason = fmt.Sprintf("known: %d active supports from at least two sources; level is the minimum of declared level and active support levels", view.SupportCount)
	case AssertionArchived:
		result.Reason = "archived: assertion no longer participates in current reads; history remains available"
	}
	if !result.Known && view.SupportCount > 0 {
		result.Reason = "unknown: active support exists but the effective level is unknown"
	}
	return result, nil
}

func (c *CrmTagAssertion) Supports(customerID, tagKey string) ([]SupportView, error) {
	if customerID == "" || tagKey == "" {
		return nil, ErrInvalidArgument
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	a := c.findByKeyLocked(customerID, c.resolveAliasLocked(customerID, tagKey))
	if a == nil {
		return nil, ErrAssertionNotFound
	}
	out := make([]SupportView, 0, len(a.Supports))
	for _, s := range a.Supports {
		out = append(out, SupportView{
			SupportID:   s.SupportID,
			Source:      s.Source,
			EvidenceVer: s.EvidenceVer,
			Level:       s.Level,
			State:       s.State,
			Deadline:    s.Deadline,
			AttachedAt:  s.AttachedAt,
			RetiredAt:   s.RetiredAt,
		})
	}
	return out, nil
}

func (c *CrmTagAssertion) History(customerID, tagKey string) ([]HistoryEntry, error) {
	if customerID == "" || tagKey == "" {
		return nil, ErrInvalidArgument
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	a := c.findByKeyLocked(customerID, c.resolveAliasLocked(customerID, tagKey))
	if a == nil {
		return nil, ErrAssertionNotFound
	}
	out := make([]HistoryEntry, len(a.History))
	copy(out, a.History)
	return out, nil
}

func (c *CrmTagAssertion) ExpireDue(customerID string, now int64) (int, error) {
	if customerID == "" || now < 0 {
		return 0, ErrInvalidArgument
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	total := 0
	for _, id := range c.active[customerID] {
		a := c.assertions[id]
		if a == nil || a.State == AssertionArchived {
			continue
		}
		before := a.viewAt(now)
		changed := 0
		for _, s := range a.Supports {
			if s.State != SupportActive || s.Deadline <= 0 || now < s.Deadline {
				continue
			}
			s.State = SupportSuperseded
			// 有效期在绝对到期时刻终止；即使 ExpireDue 晚调用，历史读取
			// 也不会把 Deadline 到调用时刻之间的区间算成有效。
			s.RetiredAt = s.Deadline
			changed++
			a.History = append(a.History, HistoryEntry{
				At:        now,
				Action:    "expire",
				SupportID: s.SupportID,
				FromState: before.State,
				ToState:   before.State,
				FromLevel: before.Level,
				ToLevel:   before.Level,
				Reason:    fmt.Sprintf("support %q reached absolute deadline %d", s.SupportID, s.Deadline),
			})
		}
		if changed == 0 {
			continue
		}
		total += changed
		after := a.viewAt(now)
		if after.State != before.State || after.Level != before.Level {
			a.History = append(a.History, HistoryEntry{
				At:        now,
				Action:    "degrade",
				FromState: before.State,
				ToState:   after.State,
				FromLevel: before.Level,
				ToLevel:   after.Level,
				Reason:    "assertion state recomputed after support expiry",
			})
		}
		a.State = after.State
		a.Level = after.Level
	}
	return total, nil
}

func (c *CrmTagAssertion) AssertionCount(customerID string) (active, archived int) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.active[customerID]), len(c.archived[customerID])
}

func (c *CrmTagAssertion) RenameTag(customerID, fromKey, toKey string, at int64) (int, error) {
	if err := validateKey(customerID, fromKey, at); err != nil || toKey == "" {
		return 0, ErrInvalidArgument
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	fromCanonical := c.resolveAliasLocked(customerID, fromKey)
	a := c.findActiveLocked(customerID, fromKey)
	if a == nil {
		if exists := c.findByKeyLocked(customerID, fromCanonical); exists != nil {
			return 0, ErrAssertionArchived
		}
		return 0, ErrAssertionNotFound
	}
	if fromCanonical == toKey {
		return 0, nil
	}
	if existing := c.findByKeyLocked(customerID, toKey); existing != nil {
		return 0, ErrInvalidArgument
	}

	delete(c.active[customerID], fromCanonical)
	a.TagKey = toKey
	c.active[customerID][toKey] = a.AssertionID
	if c.aliases[customerID] == nil {
		c.aliases[customerID] = make(map[string]string)
	}
	c.aliases[customerID][fromCanonical] = toKey

	view := a.viewAt(at)
	a.History = append(a.History, HistoryEntry{
		At:        at,
		Action:    "rename",
		FromState: view.State,
		ToState:   view.State,
		FromLevel: view.Level,
		ToLevel:   view.Level,
		Reason:    fmt.Sprintf("tag key renamed from %q to %q; old-key history remains queryable", fromCanonical, toKey),
	})
	return 1, nil
}

func (c *CrmTagAssertion) ArchiveAssertion(customerID, tagKey string, at int64) error {
	if err := validateKey(customerID, tagKey, at); err != nil {
		return ErrInvalidArgument
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	canonical := c.resolveAliasLocked(customerID, tagKey)
	if id, ok := c.archived[customerID][canonical]; ok && c.assertions[id] != nil {
		return nil
	}
	a := c.findActiveLocked(customerID, tagKey)
	if a == nil {
		return ErrAssertionNotFound
	}
	c.archiveLocked(a, at)
	return nil
}

func (c *CrmTagAssertion) Snapshot() ([]byte, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	data := snapshotData{
		Version:         1,
		NextAssertionID: c.nextAssertionID,
		Assertions:      make([]*tagAssertion, 0, len(c.assertions)),
		Aliases:         c.aliases,
	}
	for _, a := range c.assertions {
		data.Assertions = append(data.Assertions, a)
	}
	// 固定断言顺序，避免快照内容因 map 遍历顺序而漂移。
	sort.Slice(data.Assertions, func(i, j int) bool {
		return data.Assertions[i].AssertionID < data.Assertions[j].AssertionID
	})
	return json.Marshal(data)
}

func (c *CrmTagAssertion) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrInvalidArgument
	}
	var restored snapshotData
	if err := json.Unmarshal(data, &restored); err != nil {
		return ErrInvalidArgument
	}
	if restored.Version != 1 {
		return ErrInvalidArgument
	}

	assertions := make(map[string]*tagAssertion)
	active := make(map[string]map[string]string)
	archived := make(map[string]map[string]string)
	aliases := restored.Aliases
	if aliases == nil {
		aliases = make(map[string]map[string]string)
	}
	for _, a := range restored.Assertions {
		if a == nil || a.AssertionID == "" || a.CustomerID == "" || a.TagKey == "" || !validLevel(a.DeclaredLevel) {
			return ErrInvalidArgument
		}
		if assertions[a.AssertionID] != nil {
			return ErrInvalidArgument
		}
		assertions[a.AssertionID] = a
		if a.State == AssertionArchived {
			if archived[a.CustomerID] == nil {
				archived[a.CustomerID] = make(map[string]string)
			}
			if archived[a.CustomerID][a.TagKey] != "" {
				return ErrInvalidArgument
			}
			archived[a.CustomerID][a.TagKey] = a.AssertionID
		} else {
			if active[a.CustomerID] == nil {
				active[a.CustomerID] = make(map[string]string)
			}
			if active[a.CustomerID][a.TagKey] != "" {
				return ErrInvalidArgument
			}
			active[a.CustomerID][a.TagKey] = a.AssertionID
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.assertions = assertions
	c.active = active
	c.archived = archived
	c.aliases = aliases
	c.nextAssertionID = restored.NextAssertionID
	return nil
}

func (c *CrmTagAssertion) findActiveLocked(customerID, tagKey string) *tagAssertion {
	canonical := c.resolveAliasLocked(customerID, tagKey)
	id, ok := c.active[customerID][canonical]
	if !ok {
		return nil
	}
	a := c.assertions[id]
	if a == nil || a.State == AssertionArchived {
		return nil
	}
	return a
}

func (c *CrmTagAssertion) findByKeyLocked(customerID, tagKey string) *tagAssertion {
	canonical := c.resolveAliasLocked(customerID, tagKey)
	if id, ok := c.active[customerID][canonical]; ok {
		return c.assertions[id]
	}
	if id, ok := c.archived[customerID][canonical]; ok {
		return c.assertions[id]
	}
	return nil
}

func (c *CrmTagAssertion) resolveAliasLocked(customerID, tagKey string) string {
	seen := make(map[string]bool)
	cur := tagKey
	for {
		if seen[cur] {
			return cur
		}
		seen[cur] = true
		next, ok := c.aliases[customerID][cur]
		if !ok || next == "" || next == cur {
			return cur
		}
		cur = next
	}
}

func (c *CrmTagAssertion) archiveOldestLocked(customerID string, at int64) {
	var oldest *tagAssertion
	for _, id := range c.active[customerID] {
		a := c.assertions[id]
		if a == nil || a.State == AssertionArchived {
			continue
		}
		if oldest == nil || a.CreatedAt < oldest.CreatedAt ||
			(a.CreatedAt == oldest.CreatedAt && a.AssertionID < oldest.AssertionID) {
			oldest = a
		}
	}
	if oldest != nil {
		c.archiveLocked(oldest, at)
	}
}

func (c *CrmTagAssertion) archiveLocked(a *tagAssertion, at int64) {
	if a.State == AssertionArchived {
		return
	}
	before := a.viewAt(at)
	delete(c.active[a.CustomerID], a.TagKey)
	if c.archived[a.CustomerID] == nil {
		c.archived[a.CustomerID] = make(map[string]string)
	}
	c.archived[a.CustomerID][a.TagKey] = a.AssertionID
	a.State = AssertionArchived
	a.Level = LevelUnknown
	a.ArchivedAt = at
	a.History = append(a.History, HistoryEntry{
		At:        at,
		Action:    "archive",
		FromState: before.State,
		ToState:   AssertionArchived,
		FromLevel: before.Level,
		ToLevel:   LevelUnknown,
		Reason:    "assertion archived; it no longer participates in reads and releases the customer quota",
	})
}

func (a *tagAssertion) viewAt(at int64) AssertionView {
	view := AssertionView{
		AssertionID:   a.AssertionID,
		CustomerID:    a.CustomerID,
		TagKey:        a.TagKey,
		State:         AssertionCandidate,
		Level:         LevelUnknown,
		SupportCount:  0,
		DeclaredLevel: a.DeclaredLevel,
		CreatedAt:     a.CreatedAt,
	}
	if a.State == AssertionArchived && at >= a.ArchivedAt {
		view.State = AssertionArchived
		return view
	}

	active := a.activeSupportsAt(at)
	view.SupportCount = len(active)
	if len(active) > 0 {
		view.Level = effectiveLevel(a.DeclaredLevel, active)
		sources := make(map[string]struct{}, len(active))
		for _, s := range active {
			sources[s.Source] = struct{}{}
		}
		if len(sources) >= 2 {
			view.State = AssertionEstablished
		} else {
			view.State = AssertionSupported
		}
		return view
	}

	hasAnySupport := false
	for _, s := range a.Supports {
		if s.AttachedAt <= at {
			hasAnySupport = true
			break
		}
	}
	if hasAnySupport {
		view.State = AssertionInsufficient
	} else {
		view.State = AssertionCandidate
	}
	return view
}

func (a *tagAssertion) activeSupportsAt(at int64) []*supportRecord {
	out := make([]*supportRecord, 0, len(a.Supports))
	for _, s := range a.Supports {
		if supportActiveAt(s, at) {
			out = append(out, s)
		}
	}
	return out
}

func supportActiveAt(s *supportRecord, at int64) bool {
	if s.AttachedAt > at {
		return false
	}
	if s.Deadline > 0 && at >= s.Deadline {
		return false
	}
	switch s.State {
	case SupportActive:
		return true
	case SupportRetracted, SupportSuperseded:
		return s.RetiredAt > at
	default:
		return false
	}
}

func effectiveLevel(declared Level, active []*supportRecord) Level {
	level := declared
	for _, s := range active {
		if s.Level < level {
			level = s.Level
		}
	}
	return level
}
