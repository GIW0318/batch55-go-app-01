package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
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

const (
	// Active state is bounded. Older material and review records are moved to
	// the archive and remain reachable for idempotent fingerprint lookups.
	maxActiveDocumentsPerProfile       = 256
	maxActiveReviewHistoryPerProfile   = 256
	maxArchivedReviewHistoryPerProfile = 1024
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

type businessLineRequirement struct {
	requiredDocTypes []string
	minLevel         IdentityLevel
}

type reviewEvent struct {
	fingerprint string
	approved    bool
	status      DocumentStatus
	at          time.Time
	version     int
}

type profileRecord struct {
	mu sync.Mutex

	id        string
	documents map[string]*DocumentVersion
	archived  map[string]*DocumentVersion

	nextVersion     int
	level           IdentityLevel
	evidenceVersion int
	status          ProfileStatus
	everApproved    bool

	capabilities map[string]CapabilityGrant

	reviewHistory         []reviewEvent
	archivedReviewHistory []reviewEvent
}

// CrmIdentityProfile 管理实名材料、等级与业务线准入。
type CrmIdentityProfile struct {
	mu sync.RWMutex

	profiles      map[string]*profileRecord
	businessLines map[string]businessLineRequirement
}

// NewCrmIdentityProfile 创建实名档案服务。
func NewCrmIdentityProfile() *CrmIdentityProfile {
	return &CrmIdentityProfile{
		profiles:      make(map[string]*profileRecord),
		businessLines: make(map[string]businessLineRequirement),
	}
}

// RegisterBusinessLine 登记业务线所需的材料类型与最低等级。
func (c *CrmIdentityProfile) RegisterBusinessLine(line string, requiredDocTypes []string, minLevel IdentityLevel) error {
	line = strings.TrimSpace(line)
	if line == "" {
		return ErrInvalidDocument
	}
	if !isValidLevel(minLevel) {
		return ErrInvalidLevel
	}
	if len(requiredDocTypes) == 0 {
		return ErrInvalidDocument
	}

	required := make([]string, 0, len(requiredDocTypes))
	seen := make(map[string]struct{}, len(requiredDocTypes))
	for _, raw := range requiredDocTypes {
		docType := strings.TrimSpace(raw)
		if docType == "" {
			return ErrInvalidDocument
		}
		if _, ok := seen[docType]; ok {
			continue
		}
		seen[docType] = struct{}{}
		required = append(required, docType)
	}

	c.mu.Lock()
	c.businessLines[line] = businessLineRequirement{
		requiredDocTypes: required,
		minLevel:         minLevel,
	}
	c.mu.Unlock()
	return nil
}

// SubmitDocument 提交一份实名材料，返回其证据版本。
func (c *CrmIdentityProfile) SubmitDocument(profileID, docType, fingerprint string, allowedLevel IdentityLevel, issuedAt, expiresAt time.Time) (DocumentVersion, error) {
	if strings.TrimSpace(profileID) == "" || strings.TrimSpace(fingerprint) == "" {
		return DocumentVersion{}, ErrInvalidDocument
	}

	if profile := c.profileByID(profileID); profile != nil {
		profile.mu.Lock()
		defer profile.mu.Unlock()

		// Duplicate submissions are idempotent and must not revalidate the new
		// payload: the original version and review result are authoritative.
		if existing := profile.findDocument(fingerprint); existing != nil {
			return *existing, nil
		}
		if err := validateSubmission(docType, allowedLevel, issuedAt, expiresAt); err != nil {
			return DocumentVersion{}, err
		}
		return profile.addDocument(profileID, docType, fingerprint, allowedLevel, issuedAt, expiresAt), nil
	}

	if err := validateSubmission(docType, allowedLevel, issuedAt, expiresAt); err != nil {
		return DocumentVersion{}, err
	}

	profile := c.getOrCreateProfile(profileID)
	profile.mu.Lock()
	defer profile.mu.Unlock()

	// Another submission for this new profile may have won the creation race.
	if existing := profile.findDocument(fingerprint); existing != nil {
		return *existing, nil
	}
	return profile.addDocument(profileID, docType, fingerprint, allowedLevel, issuedAt, expiresAt), nil
}

// Review 审核一份已提交材料。
func (c *CrmIdentityProfile) Review(profileID, fingerprint string, approved bool, at time.Time) (DocumentVersion, error) {
	if strings.TrimSpace(profileID) == "" || strings.TrimSpace(fingerprint) == "" {
		return DocumentVersion{}, ErrInvalidDocument
	}

	profile, lines := c.profileAndBusinessLines(profileID)
	if profile == nil {
		return DocumentVersion{}, ErrProfileNotFound
	}

	profile.mu.Lock()
	defer profile.mu.Unlock()

	doc := profile.findDocument(fingerprint)
	if doc == nil {
		return DocumentVersion{}, ErrDocumentNotFound
	}

	oldLevel := profile.level
	expiredTypes := profile.expireDueLocked(at)
	if len(expiredTypes) > 0 {
		profile.refreshAfterExpirationLocked(lines, at, oldLevel)
	}
	if doc.Status != DocumentSubmitted {
		return DocumentVersion{}, ErrInvalidTransition
	}
	if doc.IssuedAt.After(at) {
		return DocumentVersion{}, ErrInvalidTransition
	}

	if approved {
		doc.Status = DocumentApproved
	} else {
		doc.Status = DocumentRejected
	}
	doc.ReviewedAt = at
	profile.appendReview(reviewEvent{
		fingerprint: fingerprint,
		approved:    approved,
		status:      doc.Status,
		at:          at,
		version:     doc.Version,
	})

	oldLevel = profile.level
	profile.recalculateLevelLocked(at)
	haveApproved := hasApprovedDocuments(profile, at)
	profile.everApproved = profile.everApproved || haveApproved
	if approved {
		profile.status = ProfileVerified
	} else {
		profile.applyStatusAfterRecalculate(oldLevel, profile.level, haveApproved)
	}
	profile.recalculateCapabilitiesLocked(lines, at, nil)

	return *doc, nil
}

// RecalculateLevel 按当前已通过材料重新计算等级。
func (c *CrmIdentityProfile) RecalculateLevel(profileID string, at time.Time) (LevelChange, error) {
	if strings.TrimSpace(profileID) == "" {
		return LevelChange{}, ErrInvalidDocument
	}

	profile, lines := c.profileAndBusinessLines(profileID)
	if profile == nil {
		return LevelChange{}, ErrProfileNotFound
	}

	profile.mu.Lock()
	defer profile.mu.Unlock()

	oldLevel := profile.level
	profile.expireDueLocked(at)
	profile.recalculateLevelLocked(at)
	profile.applyStatusAfterRecalculate(oldLevel, profile.level, hasApprovedDocuments(profile, at))
	profile.recalculateCapabilitiesLocked(lines, at, nil)

	return LevelChange{
		ProfileID:       profileID,
		From:            oldLevel,
		To:              profile.level,
		EvidenceVersion: profile.evidenceVersion,
		At:              at,
	}, nil
}

// ExpireDue 把在给定时刻已经到期的材料置为过期并返回等级变化。
func (c *CrmIdentityProfile) ExpireDue(at time.Time) ([]LevelChange, error) {
	c.mu.RLock()
	profiles := make([]*profileRecord, 0, len(c.profiles))
	for _, profile := range c.profiles {
		profiles = append(profiles, profile)
	}
	lines := c.copyBusinessLinesLocked()
	c.mu.RUnlock()

	changes := make([]LevelChange, 0)
	for _, profile := range profiles {
		profile.mu.Lock()

		oldLevel := profile.level
		expiredTypes := profile.expireDueLocked(at)
		if len(expiredTypes) == 0 {
			profile.mu.Unlock()
			continue
		}

		profile.recalculateLevelLocked(at)
		profile.applyStatusAfterRecalculate(oldLevel, profile.level, hasApprovedDocuments(profile, at))
		profile.recalculateCapabilitiesLocked(lines, at, expiredTypes)
		if oldLevel != profile.level {
			changes = append(changes, LevelChange{
				ProfileID:       profile.id,
				From:            oldLevel,
				To:              profile.level,
				EvidenceVersion: profile.evidenceVersion,
				At:              at,
			})
		}

		profile.mu.Unlock()
	}

	sort.Slice(changes, func(i, j int) bool {
		return changes[i].ProfileID < changes[j].ProfileID
	})
	return changes, nil
}

// RevokeDocument 撤销一份已通过材料。
func (c *CrmIdentityProfile) RevokeDocument(profileID, fingerprint string, at time.Time) error {
	if strings.TrimSpace(profileID) == "" || strings.TrimSpace(fingerprint) == "" {
		return ErrInvalidDocument
	}

	profile, lines := c.profileAndBusinessLines(profileID)
	if profile == nil {
		return ErrProfileNotFound
	}

	profile.mu.Lock()
	defer profile.mu.Unlock()

	doc := profile.findDocument(fingerprint)
	if doc == nil {
		return ErrDocumentNotFound
	}

	oldLevel := profile.level
	expiredTypes := profile.expireDueLocked(at)
	if len(expiredTypes) > 0 {
		profile.refreshAfterExpirationLocked(lines, at, oldLevel)
	}
	if doc.Status != DocumentApproved {
		return ErrInvalidTransition
	}

	doc.Status = DocumentRevoked
	oldLevel = profile.level
	profile.recalculateLevelLocked(at)
	profile.applyStatusAfterRecalculate(oldLevel, profile.level, hasApprovedDocuments(profile, at))
	profile.recalculateCapabilitiesLocked(lines, at, nil)
	return nil
}

// CheckAccess 查询指定业务线在给定时刻的准入结论。
func (c *CrmIdentityProfile) CheckAccess(profileID, businessLine string, at time.Time) (AccessDecision, error) {
	if strings.TrimSpace(profileID) == "" || strings.TrimSpace(businessLine) == "" {
		return AccessDecision{}, ErrInvalidDocument
	}

	profile, lines := c.profileAndBusinessLines(profileID)
	if profile == nil {
		return AccessDecision{}, ErrProfileNotFound
	}
	line := strings.TrimSpace(businessLine)
	requirement, ok := lines[line]
	if !ok {
		return AccessDecision{}, ErrBusinessLineUnknown
	}

	profile.mu.Lock()
	defer profile.mu.Unlock()

	decision, grant := evaluateAccess(profile, line, requirement, at)
	profile.capabilities[line] = grant
	return decision, nil
}

// Profile 返回实名档案快照。
func (c *CrmIdentityProfile) Profile(profileID string) (ProfileSnapshot, bool) {
	profile := c.profileByID(profileID)
	if profile == nil {
		return ProfileSnapshot{}, false
	}

	profile.mu.Lock()
	defer profile.mu.Unlock()

	snapshot := profile.snapshotLocked()
	return snapshot, true
}

// Documents 返回档案下的全部材料版本。
func (c *CrmIdentityProfile) Documents(profileID string) []DocumentVersion {
	profile := c.profileByID(profileID)
	if profile == nil {
		return nil
	}

	profile.mu.Lock()
	defer profile.mu.Unlock()
	return profile.documentsLocked()
}

// Capability 返回最近一次计算得到的业务线准入结果。
func (c *CrmIdentityProfile) Capability(profileID, businessLine string) (CapabilityGrant, bool) {
	profile := c.profileByID(profileID)
	if profile == nil {
		return CapabilityGrant{}, false
	}

	profile.mu.Lock()
	defer profile.mu.Unlock()
	grant, ok := profile.capabilities[strings.TrimSpace(businessLine)]
	return grant, ok
}

// EvidenceVersion 返回档案当前绑定的证据版本号。
func (c *CrmIdentityProfile) EvidenceVersion(profileID string) (int, error) {
	profile := c.profileByID(profileID)
	if profile == nil {
		return 0, ErrProfileNotFound
	}

	profile.mu.Lock()
	defer profile.mu.Unlock()
	return profile.evidenceVersion, nil
}

func (c *CrmIdentityProfile) profileByID(profileID string) *profileRecord {
	c.mu.RLock()
	profile := c.profiles[profileID]
	c.mu.RUnlock()
	return profile
}

func (c *CrmIdentityProfile) getOrCreateProfile(profileID string) *profileRecord {
	c.mu.Lock()
	defer c.mu.Unlock()

	if profile := c.profiles[profileID]; profile != nil {
		return profile
	}
	profile := &profileRecord{
		id:           profileID,
		documents:    make(map[string]*DocumentVersion),
		archived:     make(map[string]*DocumentVersion),
		status:       ProfileUnverified,
		capabilities: make(map[string]CapabilityGrant),
	}
	c.profiles[profileID] = profile
	return profile
}

func (c *CrmIdentityProfile) profileAndBusinessLines(profileID string) (*profileRecord, map[string]businessLineRequirement) {
	c.mu.RLock()
	profile := c.profiles[profileID]
	lines := c.copyBusinessLinesLocked()
	c.mu.RUnlock()
	return profile, lines
}

func (c *CrmIdentityProfile) copyBusinessLinesLocked() map[string]businessLineRequirement {
	lines := make(map[string]businessLineRequirement, len(c.businessLines))
	for line, requirement := range c.businessLines {
		required := append([]string(nil), requirement.requiredDocTypes...)
		lines[line] = businessLineRequirement{
			requiredDocTypes: required,
			minLevel:         requirement.minLevel,
		}
	}
	return lines
}

func (p *profileRecord) addDocument(profileID, docType, fingerprint string, allowedLevel IdentityLevel, issuedAt, expiresAt time.Time) DocumentVersion {
	version := p.nextVersion + 1
	p.nextVersion = version

	doc := &DocumentVersion{
		ProfileID:    profileID,
		DocType:      strings.TrimSpace(docType),
		Fingerprint:  fingerprint,
		Version:      version,
		Status:       DocumentSubmitted,
		AllowedLevel: allowedLevel,
		IssuedAt:     issuedAt,
		ExpiresAt:    expiresAt,
	}
	p.documents[fingerprint] = doc
	p.archiveActiveDocumentsLocked()

	if p.status == ProfileUnverified || p.status == ProfileDowngraded {
		p.status = ProfileReviewing
	}
	return *doc
}

func (p *profileRecord) findDocument(fingerprint string) *DocumentVersion {
	if doc := p.documents[fingerprint]; doc != nil {
		return doc
	}
	return p.archived[fingerprint]
}

func (p *profileRecord) allDocumentsLocked() []*DocumentVersion {
	documents := make([]*DocumentVersion, 0, len(p.documents)+len(p.archived))
	for _, doc := range p.documents {
		documents = append(documents, doc)
	}
	for _, doc := range p.archived {
		documents = append(documents, doc)
	}
	return documents
}

func (p *profileRecord) documentsLocked() []DocumentVersion {
	documents := p.allDocumentsLocked()
	sort.Slice(documents, func(i, j int) bool {
		return documents[i].Version < documents[j].Version
	})

	snapshot := make([]DocumentVersion, len(documents))
	for i, doc := range documents {
		snapshot[i] = *doc
	}
	return snapshot
}

func (p *profileRecord) snapshotLocked() ProfileSnapshot {
	return ProfileSnapshot{
		ProfileID:       p.id,
		Status:          p.status,
		Level:           p.level,
		EvidenceVersion: p.evidenceVersion,
		Documents:       p.documentsLocked(),
	}
}

func (p *profileRecord) archiveActiveDocumentsLocked() {
	for len(p.documents) > maxActiveDocumentsPerProfile {
		var oldestFingerprint string
		var oldestVersion int
		first := true
		for fingerprint, doc := range p.documents {
			if first || doc.Version < oldestVersion {
				first = false
				oldestFingerprint = fingerprint
				oldestVersion = doc.Version
			}
		}
		p.archived[oldestFingerprint] = p.documents[oldestFingerprint]
		delete(p.documents, oldestFingerprint)
	}
}

func (p *profileRecord) appendReview(event reviewEvent) {
	p.reviewHistory = append(p.reviewHistory, event)
	if len(p.reviewHistory) <= maxActiveReviewHistoryPerProfile {
		return
	}

	overflow := len(p.reviewHistory) - maxActiveReviewHistoryPerProfile
	p.archivedReviewHistory = append(p.archivedReviewHistory, p.reviewHistory[:overflow]...)
	p.reviewHistory = append([]reviewEvent(nil), p.reviewHistory[overflow:]...)

	if over := len(p.archivedReviewHistory) - maxArchivedReviewHistoryPerProfile; over > 0 {
		p.archivedReviewHistory = append([]reviewEvent(nil), p.archivedReviewHistory[over:]...)
	}
}

func (p *profileRecord) expireDueLocked(at time.Time) map[string]struct{} {
	expiredTypes := make(map[string]struct{})
	for _, doc := range p.allDocumentsLocked() {
		if doc.ExpiresAt.IsZero() || at.Before(doc.ExpiresAt) {
			continue
		}
		if doc.Status != DocumentSubmitted && doc.Status != DocumentReviewing && doc.Status != DocumentApproved {
			continue
		}
		doc.Status = DocumentExpired
		expiredTypes[doc.DocType] = struct{}{}
	}
	return expiredTypes
}

func (p *profileRecord) recalculateLevelLocked(at time.Time) {
	level := LevelUnverified
	evidenceVersion := 0
	haveApproved := false

	for _, doc := range p.allDocumentsLocked() {
		if !documentValidAt(doc, at) {
			continue
		}
		if !haveApproved || doc.AllowedLevel < level {
			level = doc.AllowedLevel
		}
		if doc.Version > evidenceVersion {
			evidenceVersion = doc.Version
		}
		haveApproved = true
	}

	p.level = level
	p.evidenceVersion = evidenceVersion
}

func (p *profileRecord) applyStatusAfterRecalculate(oldLevel, newLevel IdentityLevel, haveApproved bool) {
	if haveApproved {
		if oldLevel > newLevel {
			p.status = ProfileDowngraded
		} else {
			p.status = ProfileVerified
		}
		return
	}

	if p.everApproved || oldLevel > LevelUnverified {
		p.status = ProfileDowngraded
		return
	}
	if p.hasPendingDocumentsLocked() {
		p.status = ProfileReviewing
		return
	}
	p.status = ProfileUnverified
}

func (p *profileRecord) hasPendingDocumentsLocked() bool {
	for _, doc := range p.allDocumentsLocked() {
		if doc.Status == DocumentSubmitted || doc.Status == DocumentReviewing {
			return true
		}
	}
	return false
}

func (p *profileRecord) recalculateCapabilitiesLocked(lines map[string]businessLineRequirement, at time.Time, changedTypes map[string]struct{}) {
	for line, requirement := range lines {
		if changedTypes != nil && !requiresAny(requirement.requiredDocTypes, changedTypes) {
			continue
		}
		_, grant := evaluateAccess(p, line, requirement, at)
		p.capabilities[line] = grant
	}
}

func evaluateAccess(profile *profileRecord, line string, requirement businessLineRequirement, at time.Time) (AccessDecision, CapabilityGrant) {
	required := make(map[string]struct{}, len(requirement.requiredDocTypes))
	for _, docType := range requirement.requiredDocTypes {
		required[docType] = struct{}{}
	}

	foundTypes := make(map[string]struct{}, len(required))
	lineLevel := LevelUnverified
	lineEvidenceVersion := 0
	haveAny := false

	for _, doc := range profile.allDocumentsLocked() {
		if !documentValidAt(doc, at) {
			continue
		}
		if _, ok := required[doc.DocType]; !ok {
			continue
		}
		foundTypes[doc.DocType] = struct{}{}
		if !haveAny || doc.AllowedLevel < lineLevel {
			lineLevel = doc.AllowedLevel
		}
		if doc.Version > lineEvidenceVersion {
			lineEvidenceVersion = doc.Version
		}
		haveAny = true
	}

	missing := make([]string, 0, len(required))
	for _, docType := range requirement.requiredDocTypes {
		if _, ok := foundTypes[docType]; !ok {
			missing = append(missing, docType)
		}
	}

	status := GrantAllowed
	reason := "all required documents are valid"
	if len(missing) > 0 {
		status = GrantNeedsSupplement
		reason = "missing required documents: " + strings.Join(missing, ", ")
	} else if lineLevel < requirement.minLevel {
		status = GrantDenied
		reason = fmt.Sprintf("business line requires level %d, approved evidence supports level %d", requirement.minLevel, lineLevel)
	}

	allowed := status == GrantAllowed
	decision := AccessDecision{
		Allowed:         allowed,
		Status:          status,
		Level:           lineLevel,
		EvidenceVersion: lineEvidenceVersion,
		Reason:          reason,
	}
	grant := CapabilityGrant{
		ProfileID:       profile.id,
		BusinessLine:    line,
		Status:          status,
		GrantedLevel:    lineLevel,
		EvidenceVersion: lineEvidenceVersion,
		Reason:          reason,
	}
	return decision, grant
}

func documentValidAt(doc *DocumentVersion, at time.Time) bool {
	if doc.Status != DocumentApproved {
		return false
	}
	if doc.ReviewedAt.IsZero() || doc.ReviewedAt.After(at) {
		return false
	}
	if doc.IssuedAt.After(at) {
		return false
	}
	if !doc.ExpiresAt.IsZero() && !at.Before(doc.ExpiresAt) {
		return false
	}
	return true
}

func (p *profileRecord) refreshAfterExpirationLocked(lines map[string]businessLineRequirement, at time.Time, oldLevel IdentityLevel) {
	p.recalculateLevelLocked(at)
	p.applyStatusAfterRecalculate(oldLevel, p.level, hasApprovedDocuments(p, at))
	p.recalculateCapabilitiesLocked(lines, at, nil)
}

func hasApprovedDocuments(profile *profileRecord, at time.Time) bool {
	for _, doc := range profile.allDocumentsLocked() {
		if documentValidAt(doc, at) {
			return true
		}
	}
	return false
}

func requiresAny(requiredDocTypes []string, changedTypes map[string]struct{}) bool {
	for _, docType := range requiredDocTypes {
		if _, ok := changedTypes[docType]; ok {
			return true
		}
	}
	return false
}

func validateSubmission(docType string, allowedLevel IdentityLevel, issuedAt, expiresAt time.Time) error {
	if strings.TrimSpace(docType) == "" {
		return ErrInvalidDocument
	}
	if !isValidLevel(allowedLevel) {
		return ErrInvalidLevel
	}
	if issuedAt.IsZero() {
		return ErrInvalidDocument
	}
	if !expiresAt.IsZero() && (expiresAt.Before(issuedAt) || expiresAt.Equal(issuedAt)) {
		return ErrInvalidDocument
	}
	return nil
}

func isValidLevel(level IdentityLevel) bool {
	return level >= LevelUnverified && level <= LevelHigh
}
