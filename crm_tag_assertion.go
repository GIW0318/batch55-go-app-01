package task

import (
	"errors"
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

// CrmTagAssertion 管理客户标签断言与来源支撑。
type CrmTagAssertion struct {
	mu sync.RWMutex
}

func NewCrmTagAssertion() *CrmTagAssertion {
	return &CrmTagAssertion{}
}

func (c *CrmTagAssertion) Assert(customerID, tagKey string, level Level, at int64) (AssertionView, error) {
	return AssertionView{}, ErrNotImplemented
}

func (c *CrmTagAssertion) AttachSupport(customerID, tagKey string, support EvidenceSupport, at int64) (AssertionView, error) {
	return AssertionView{}, ErrNotImplemented
}

func (c *CrmTagAssertion) RetractSupport(customerID, tagKey, supportID string, at int64) (AssertionView, error) {
	return AssertionView{}, ErrNotImplemented
}

func (c *CrmTagAssertion) SupersedeEvidence(customerID, tagKey, source, evidenceVer, replacementVer string, at int64) (int, error) {
	return 0, ErrNotImplemented
}

func (c *CrmTagAssertion) Resolve(customerID, tagKey string, at int64) (ReadResult, error) {
	return ReadResult{}, ErrNotImplemented
}

func (c *CrmTagAssertion) Supports(customerID, tagKey string) ([]SupportView, error) {
	return nil, ErrNotImplemented
}

func (c *CrmTagAssertion) History(customerID, tagKey string) ([]HistoryEntry, error) {
	return nil, ErrNotImplemented
}

func (c *CrmTagAssertion) ExpireDue(customerID string, now int64) (int, error) {
	return 0, ErrNotImplemented
}

func (c *CrmTagAssertion) AssertionCount(customerID string) (active, archived int) {
	return 0, 0
}

func (c *CrmTagAssertion) RenameTag(customerID, fromKey, toKey string, at int64) (int, error) {
	return 0, ErrNotImplemented
}

func (c *CrmTagAssertion) ArchiveAssertion(customerID, tagKey string, at int64) error {
	return ErrNotImplemented
}

func (c *CrmTagAssertion) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

func (c *CrmTagAssertion) Restore(data []byte) error {
	return ErrNotImplemented
}
