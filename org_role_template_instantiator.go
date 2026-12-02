package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidTemplate   = errors.New("invalid role template")
	ErrTemplateNotFound  = errors.New("role template not found")
	ErrTemplateVersion   = errors.New("role template version not found")
	ErrTemplateLimit     = errors.New("role template limit reached")
	ErrInvalidInstance   = errors.New("invalid role instance")
	ErrInstanceExists    = errors.New("role instance already exists")
	ErrInstanceNotFound  = errors.New("role instance not found")
	ErrInstanceLimit     = errors.New("role instance limit reached")
	ErrInvalidPermission = errors.New("invalid permission")
	ErrInvalidOwner      = errors.New("invalid instance owner")
	ErrVersionConflict   = errors.New("instance revision conflict")
	ErrVersionOrder      = errors.New("target template version is not newer")
	ErrUpgradeBlocked    = errors.New("upgrade blocked by overridden permission removal")
	ErrBatchLimit        = errors.New("batch size over limit")
	ErrBadSnapshot       = errors.New("malformed role template snapshot")
)

// Template version states.
const (
	TemplateDraft      = "draft"
	TemplatePublished  = "published"
	TemplateSuperseded = "superseded"
)

// Instance states.
const (
	InstancePending     = "pending"
	InstanceSynced      = "synced"
	InstanceHasOverride = "has_override"
)

// Upgrade diff actions.
const (
	ActionAdd          = "add"
	ActionRemove       = "remove"
	ActionKeepOverride = "keep_override"
	ActionBlocked      = "blocked"
	ActionUnchanged    = "unchanged"
)

// Upgrade gap reasons.
const (
	GapOverrideKept          = "local_override_kept"
	GapOverrideRemovedInBase = "overridden_permission_removed"
)

// RoleTemplateConfig carries the hard limits of the module.
type RoleTemplateConfig struct {
	MaxTemplates int
	MaxInstances int
	MaxBatch     int
}

// TemplateVersion is one immutable published template version.
type TemplateVersion struct {
	TemplateID  string
	Version     int
	Permissions []string
	State       string
	PublishedAt time.Time
}

// UpgradeGap is one locally kept permission that the template cannot cover.
type UpgradeGap struct {
	Permission      string
	InstanceGranted bool
	Reason          string
	Owner           string
}

// PermissionDiff is one three-column permission comparison.
type PermissionDiff struct {
	Permission      string
	TemplateGranted bool
	InstanceGranted bool
	Overridden      bool
	Action          string
}

// UpgradePreview is the read-only difference between an instance and one target version.
type UpgradePreview struct {
	InstanceID    string
	FromVersion   int
	ToVersion     int
	Diffs         []PermissionDiff
	Gaps          []UpgradeGap
	Blocked       bool
	BlockedReason string
	Blockers      []UpgradeGap
}

// UpgradeResult is the outcome of one applied upgrade.
type UpgradeResult struct {
	InstanceID    string
	FromVersion   int
	ToVersion     int
	Applied       []string
	KeptOverrides []string
	Gaps          []UpgradeGap
	Blocked       bool
}

// BlockedUpgrade names one instance and the owner responsible for a blocker.
type BlockedUpgrade struct {
	InstanceID string
	Owner      string
	Permission string
}

// BatchUpgradeResult is the per-instance outcome of a batch.
type BatchUpgradeResult struct {
	Applied []string
	Blocked []BlockedUpgrade
	Failed  []string
}

// RoleInstance is one instantiated role with local overrides.
type RoleInstance struct {
	ID             string
	TemplateID     string
	AppliedVersion int
	Revision       int
	Owner          string
	Permissions    map[string]bool
	Overrides      map[string]bool
	State          string
	Gaps           []UpgradeGap
}

// OrgRoleTemplateInstantiator owns template versions, role instances,
// overrides and upgrade previews.
type OrgRoleTemplateInstantiator struct {
	cfg RoleTemplateConfig
	now time.Time
	mu  sync.Mutex
}

// NewOrgRoleTemplateInstantiator builds an empty module with the given limits.
func NewOrgRoleTemplateInstantiator(cfg RoleTemplateConfig) *OrgRoleTemplateInstantiator {
	return &OrgRoleTemplateInstantiator{cfg: cfg}
}

// Config returns the limits the module was built with.
func (o *OrgRoleTemplateInstantiator) Config() RoleTemplateConfig {
	return o.cfg
}

// SetNow moves the module clock used for publish timestamps.
func (o *OrgRoleTemplateInstantiator) SetNow(now time.Time) {
	o.now = now
}

// PublishTemplate appends one immutable template version.
func (o *OrgRoleTemplateInstantiator) PublishTemplate(templateID string, permissions []string) (TemplateVersion, error) {
	return TemplateVersion{}, errNotImplemented
}

// GetTemplate returns one template version.
func (o *OrgRoleTemplateInstantiator) GetTemplate(templateID string, version int) (TemplateVersion, bool) {
	return TemplateVersion{}, false
}

// ListTemplateVersions returns all versions of one template in order.
func (o *OrgRoleTemplateInstantiator) ListTemplateVersions(templateID string) []TemplateVersion {
	return nil
}

// Instantiate creates one role instance from a published template version.
func (o *OrgRoleTemplateInstantiator) Instantiate(templateID string, version int, instanceID, owner string) (RoleInstance, error) {
	return RoleInstance{}, errNotImplemented
}

// SetOverride pins one permission to a local value.
func (o *OrgRoleTemplateInstantiator) SetOverride(instanceID, permission string, granted bool) (RoleInstance, error) {
	return RoleInstance{}, errNotImplemented
}

// ClearOverride removes one local pin and resyncs it to the applied template.
func (o *OrgRoleTemplateInstantiator) ClearOverride(instanceID, permission string) (RoleInstance, error) {
	return RoleInstance{}, errNotImplemented
}

// PreviewUpgrade compares one instance with a newer template version.
func (o *OrgRoleTemplateInstantiator) PreviewUpgrade(instanceID string, targetVersion int) (UpgradePreview, error) {
	return UpgradePreview{}, errNotImplemented
}

// ApplyUpgrade applies one target version to one instance atomically.
func (o *OrgRoleTemplateInstantiator) ApplyUpgrade(instanceID string, targetVersion, expectedRevision int) (UpgradeResult, error) {
	return UpgradeResult{}, errNotImplemented
}

// BatchApply applies one target version to many instances with per-instance atomicity.
func (o *OrgRoleTemplateInstantiator) BatchApply(instanceIDs []string, targetVersion int) (BatchUpgradeResult, error) {
	return BatchUpgradeResult{}, errNotImplemented
}

// GetInstance returns one role instance.
func (o *OrgRoleTemplateInstantiator) GetInstance(instanceID string) (RoleInstance, bool) {
	return RoleInstance{}, false
}

// ListGaps returns the gaps recorded by the last upgrade of one instance.
func (o *OrgRoleTemplateInstantiator) ListGaps(instanceID string) []UpgradeGap {
	return nil
}

// BlockedInstances lists the instances blocked from one target template version.
func (o *OrgRoleTemplateInstantiator) BlockedInstances(templateID string, targetVersion int) []BlockedUpgrade {
	return nil
}

// Snapshot exports templates, instances, overrides and gaps.
func (o *OrgRoleTemplateInstantiator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads a snapshot atomically.
func (o *OrgRoleTemplateInstantiator) Restore(data []byte) error {
	return errNotImplemented
}
