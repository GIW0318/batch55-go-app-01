package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrProfileNotFound 表示实名档案不存在。
	ErrProfileNotFound = errors.New("crm identity: profile not found")
	// ErrDocumentNotFound 表示档案下没有该指纹的材料。
	ErrDocumentNotFound = errors.New("crm identity: document not found")
	// ErrBusinessLineUnknown 表示业务线尚未登记材料要求。
	ErrBusinessLineUnknown = errors.New("crm identity: business line not configured")
	// ErrInvalidLevel 表示提交的等级超出允许范围。
	ErrInvalidLevel = errors.New("crm identity: invalid level")
	// ErrInvalidDocument 表示材料要素不完整或时间区间不合法。
	ErrInvalidDocument = errors.New("crm identity: invalid document")
	// ErrInvalidTransition 表示材料状态不允许当前操作。
	ErrInvalidTransition = errors.New("crm identity: invalid transition")
)

// IdentityLevel 是实名业务等级，数值越大可办理的业务越敏感。
type IdentityLevel int

const (
	LevelUnverified IdentityLevel = 0
	LevelBasic      IdentityLevel = 1
	LevelEnhanced   IdentityLevel = 2
	LevelHigh       IdentityLevel = 3
)

// DocumentStatus 描述单份实名材料所处的审核状态。
type DocumentStatus string

const (
	DocumentSubmitted DocumentStatus = "submitted"
	DocumentReviewing DocumentStatus = "reviewing"
	DocumentApproved  DocumentStatus = "approved"
	DocumentRejected  DocumentStatus = "rejected"
	DocumentExpired   DocumentStatus = "expired"
	DocumentRevoked   DocumentStatus = "revoked"
)

// ProfileStatus 描述实名档案的整体状态。
type ProfileStatus string

const (
	ProfileUnverified ProfileStatus = "unverified"
	ProfileReviewing  ProfileStatus = "reviewing"
	ProfileVerified   ProfileStatus = "verified"
	ProfileRechecking ProfileStatus = "rechecking"
	ProfileDowngraded ProfileStatus = "downgraded"
)

// GrantStatus 描述某条业务线的准入结论。
type GrantStatus string

const (
	GrantAllowed         GrantStatus = "allowed"
	GrantNeedsSupplement GrantStatus = "needs_supplement"
	GrantDenied          GrantStatus = "denied"
)

// DocumentVersion 是一份实名材料的证据版本。
type DocumentVersion struct {
	ProfileID    string
	DocType      string
	Fingerprint  string
	Version      int
	Status       DocumentStatus
	AllowedLevel IdentityLevel
	IssuedAt     time.Time
	ExpiresAt    time.Time
	ReviewedAt   time.Time
}

// ProfileSnapshot 是实名档案的只读快照。
type ProfileSnapshot struct {
	ProfileID       string
	Status          ProfileStatus
	Level           IdentityLevel
	EvidenceVersion int
	Documents       []DocumentVersion
}

// CapabilityGrant 是某条业务线的准入结果。
type CapabilityGrant struct {
	ProfileID       string
	BusinessLine    string
	Status          GrantStatus
	GrantedLevel    IdentityLevel
	EvidenceVersion int
	Reason          string
}

// AccessDecision 是一次业务准入查询的结论。
type AccessDecision struct {
	Allowed         bool
	Status          GrantStatus
	Level           IdentityLevel
	EvidenceVersion int
	Reason          string
}

// LevelChange 记录一次等级变化及其绑定的证据版本。
type LevelChange struct {
	ProfileID       string
	From            IdentityLevel
	To              IdentityLevel
	EvidenceVersion int
	At              time.Time
}

// CrmIdentityProfile 管理实名材料、等级与业务线准入。
type CrmIdentityProfile struct {
}

// NewCrmIdentityProfile 创建实名档案服务。
func NewCrmIdentityProfile() *CrmIdentityProfile {
	return &CrmIdentityProfile{}
}

// RegisterBusinessLine 登记业务线所需的材料类型与最低等级。
func (c *CrmIdentityProfile) RegisterBusinessLine(line string, requiredDocTypes []string, minLevel IdentityLevel) error {
	return errNotImplemented
}

// SubmitDocument 提交一份实名材料，返回其证据版本。
func (c *CrmIdentityProfile) SubmitDocument(profileID, docType, fingerprint string, allowedLevel IdentityLevel, issuedAt, expiresAt time.Time) (DocumentVersion, error) {
	return DocumentVersion{}, errNotImplemented
}

// Review 审核一份已提交材料。
func (c *CrmIdentityProfile) Review(profileID, fingerprint string, approved bool, at time.Time) (DocumentVersion, error) {
	return DocumentVersion{}, errNotImplemented
}

// RecalculateLevel 按当前已通过材料重新计算等级。
func (c *CrmIdentityProfile) RecalculateLevel(profileID string, at time.Time) (LevelChange, error) {
	return LevelChange{}, errNotImplemented
}

// ExpireDue 把在给定时刻已经到期的材料置为过期并返回等级变化。
func (c *CrmIdentityProfile) ExpireDue(at time.Time) ([]LevelChange, error) {
	return nil, errNotImplemented
}

// RevokeDocument 撤销一份已通过材料。
func (c *CrmIdentityProfile) RevokeDocument(profileID, fingerprint string, at time.Time) error {
	return errNotImplemented
}

// CheckAccess 查询指定业务线在给定时刻的准入结论。
func (c *CrmIdentityProfile) CheckAccess(profileID, businessLine string, at time.Time) (AccessDecision, error) {
	return AccessDecision{}, errNotImplemented
}

// Profile 返回实名档案快照。
func (c *CrmIdentityProfile) Profile(profileID string) (ProfileSnapshot, bool) {
	return ProfileSnapshot{}, false
}

// Documents 返回档案下的全部材料版本。
func (c *CrmIdentityProfile) Documents(profileID string) []DocumentVersion {
	return nil
}

// Capability 返回最近一次计算得到的业务线准入结果。
func (c *CrmIdentityProfile) Capability(profileID, businessLine string) (CapabilityGrant, bool) {
	return CapabilityGrant{}, false
}

// EvidenceVersion 返回档案当前绑定的证据版本号。
func (c *CrmIdentityProfile) EvidenceVersion(profileID string) (int, error) {
	return 0, errNotImplemented
}
