package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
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

	templateOrder []string
	templates     map[string][]TemplateVersion
	instances     map[string]*RoleInstance
}

// upgradePlan is the fully computed, not-yet-committed comparison for one upgrade.
type upgradePlan struct {
	target         TemplateVersion
	diffs          []PermissionDiff
	gaps           []UpgradeGap
	blockers       []UpgradeGap
	applied        []string
	keptOverrides  []string
	newPermissions map[string]bool
}

// snapshotEnvelope is the JSON form of the whole ledger.
type snapshotEnvelope struct {
	Kind      string             `json:"kind"`
	Format    int                `json:"format"`
	Templates []templateSnapshot `json:"templates"`
	Instances []RoleInstance     `json:"instances"`
}

type templateSnapshot struct {
	TemplateID string            `json:"template_id"`
	Versions   []TemplateVersion `json:"versions"`
}

const snapshotFormat = 1

// NewOrgRoleTemplateInstantiator builds an empty module with the given limits.
func NewOrgRoleTemplateInstantiator(cfg RoleTemplateConfig) *OrgRoleTemplateInstantiator {
	return &OrgRoleTemplateInstantiator{
		cfg:       cfg,
		templates: make(map[string][]TemplateVersion),
		instances: make(map[string]*RoleInstance),
	}
}

// Config returns the limits the module was built with.
func (o *OrgRoleTemplateInstantiator) Config() RoleTemplateConfig {
	return o.cfg
}

// SetNow moves the module clock used for publish timestamps.
func (o *OrgRoleTemplateInstantiator) SetNow(now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.now = now
}

func (o *OrgRoleTemplateInstantiator) clockNowLocked() time.Time {
	if o.now.IsZero() {
		return time.Now()
	}
	return o.now
}

// normalizePermissions deduplicates and sorts permission names.
func normalizePermissions(permissions []string) []string {
	seen := make(map[string]struct{}, len(permissions))
	normalized := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		if _, ok := seen[permission]; ok {
			continue
		}
		seen[permission] = struct{}{}
		normalized = append(normalized, permission)
	}
	sort.Strings(normalized)
	return normalized
}

func cloneTemplateVersion(version TemplateVersion) TemplateVersion {
	clone := version
	if version.Permissions != nil {
		clone.Permissions = append([]string(nil), version.Permissions...)
	}
	return clone
}

func cloneGaps(gaps []UpgradeGap) []UpgradeGap {
	if len(gaps) == 0 {
		return nil
	}
	return append([]UpgradeGap(nil), gaps...)
}

func cloneDiffs(diffs []PermissionDiff) []PermissionDiff {
	if len(diffs) == 0 {
		return nil
	}
	return append([]PermissionDiff(nil), diffs...)
}

func cloneInstance(instance *RoleInstance) RoleInstance {
	clone := *instance
	clone.Permissions = make(map[string]bool, len(instance.Permissions))
	for permission, granted := range instance.Permissions {
		clone.Permissions[permission] = granted
	}
	clone.Overrides = make(map[string]bool, len(instance.Overrides))
	for permission, granted := range instance.Overrides {
		clone.Overrides[permission] = granted
	}
	clone.Gaps = cloneGaps(instance.Gaps)
	return clone
}

// templateVersionLocked returns one stored version; the caller holds o.mu.
func (o *OrgRoleTemplateInstantiator) templateVersionLocked(templateID string, version int) (TemplateVersion, bool) {
	versions := o.templates[templateID]
	if version < 1 || version > len(versions) {
		return TemplateVersion{}, false
	}
	return versions[version-1], true
}

func permissionSet(permissions []string) map[string]bool {
	set := make(map[string]bool, len(permissions))
	for _, permission := range permissions {
		set[permission] = true
	}
	return set
}

func containsPermission(permissions []string, target string) bool {
	for _, permission := range permissions {
		if permission == target {
			return true
		}
	}
	return false
}

// PublishTemplate appends one immutable template version.
func (o *OrgRoleTemplateInstantiator) PublishTemplate(templateID string, permissions []string) (TemplateVersion, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if strings.TrimSpace(templateID) == "" {
		return TemplateVersion{}, ErrInvalidTemplate
	}
	if len(permissions) == 0 {
		return TemplateVersion{}, ErrInvalidTemplate
	}
	normalized := normalizePermissions(permissions)
	for _, permission := range normalized {
		if strings.TrimSpace(permission) == "" {
			return TemplateVersion{}, ErrInvalidTemplate
		}
	}

	versions := o.templates[templateID]
	if len(versions) == 0 && o.cfg.MaxTemplates > 0 && len(o.templateOrder) >= o.cfg.MaxTemplates {
		return TemplateVersion{}, ErrTemplateLimit
	}

	published := TemplateVersion{
		TemplateID:  templateID,
		Version:     len(versions) + 1,
		Permissions: append([]string(nil), normalized...),
		State:       TemplatePublished,
		PublishedAt: o.clockNowLocked(),
	}
	for index := range versions {
		versions[index].State = TemplateSuperseded
	}
	o.templates[templateID] = append(versions, published)
	if len(versions) == 0 {
		o.templateOrder = append(o.templateOrder, templateID)
	}
	return cloneTemplateVersion(published), nil
}

// GetTemplate returns one template version.
func (o *OrgRoleTemplateInstantiator) GetTemplate(templateID string, version int) (TemplateVersion, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()

	versionData, ok := o.templateVersionLocked(templateID, version)
	if !ok {
		return TemplateVersion{}, false
	}
	return cloneTemplateVersion(versionData), true
}

// ListTemplateVersions returns all versions of one template in order.
func (o *OrgRoleTemplateInstantiator) ListTemplateVersions(templateID string) []TemplateVersion {
	o.mu.Lock()
	defer o.mu.Unlock()

	versions, ok := o.templates[templateID]
	if !ok || len(versions) == 0 {
		return nil
	}
	result := make([]TemplateVersion, 0, len(versions))
	for _, versionData := range versions {
		result = append(result, cloneTemplateVersion(versionData))
	}
	return result
}

// Instantiate creates one role instance from a published template version.
func (o *OrgRoleTemplateInstantiator) Instantiate(templateID string, version int, instanceID, owner string) (RoleInstance, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if strings.TrimSpace(instanceID) == "" {
		return RoleInstance{}, ErrInvalidInstance
	}
	if strings.TrimSpace(owner) == "" {
		return RoleInstance{}, ErrInvalidOwner
	}
	if _, exists := o.instances[instanceID]; exists {
		return RoleInstance{}, ErrInstanceExists
	}
	versions, ok := o.templates[templateID]
	if !ok {
		return RoleInstance{}, ErrTemplateNotFound
	}
	if version < 1 || version > len(versions) {
		return RoleInstance{}, ErrTemplateVersion
	}
	if o.cfg.MaxInstances > 0 && len(o.instances) >= o.cfg.MaxInstances {
		return RoleInstance{}, ErrInstanceLimit
	}

	bound := versions[version-1]
	instance := &RoleInstance{
		ID:             instanceID,
		TemplateID:     templateID,
		AppliedVersion: version,
		Revision:       1,
		Owner:          owner,
		Permissions:    permissionSet(bound.Permissions),
		Overrides:      make(map[string]bool),
		State:          InstanceSynced,
	}
	o.instances[instanceID] = instance
	return cloneInstance(instance), nil
}

// SetOverride pins one permission to a local value.
func (o *OrgRoleTemplateInstantiator) SetOverride(instanceID, permission string, granted bool) (RoleInstance, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	instance, ok := o.instances[instanceID]
	if !ok {
		return RoleInstance{}, ErrInstanceNotFound
	}
	if strings.TrimSpace(permission) == "" {
		return RoleInstance{}, ErrInvalidPermission
	}

	instance.Overrides[permission] = granted
	instance.Permissions[permission] = granted
	instance.Revision++
	instance.State = InstanceHasOverride
	return cloneInstance(instance), nil
}

// ClearOverride removes one local pin and resyncs it to the applied template.
func (o *OrgRoleTemplateInstantiator) ClearOverride(instanceID, permission string) (RoleInstance, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	instance, ok := o.instances[instanceID]
	if !ok {
		return RoleInstance{}, ErrInstanceNotFound
	}
	if strings.TrimSpace(permission) == "" {
		return RoleInstance{}, ErrInvalidPermission
	}

	if _, overridden := instance.Overrides[permission]; overridden {
		delete(instance.Overrides, permission)
		applied, found := o.templateVersionLocked(instance.TemplateID, instance.AppliedVersion)
		resyncedGranted := found && containsPermission(applied.Permissions, permission)
		if resyncedGranted {
			instance.Permissions[permission] = true
		} else {
			delete(instance.Permissions, permission)
		}
	}

	instance.Revision++
	if len(instance.Overrides) == 0 {
		instance.State = InstanceSynced
	} else {
		instance.State = InstanceHasOverride
	}
	return cloneInstance(instance), nil
}

// buildUpgradePlanLocked computes the full comparison for one target version.
// The caller holds o.mu. Nothing is mutated until the plan is committed.
func (o *OrgRoleTemplateInstantiator) buildUpgradePlanLocked(instance *RoleInstance, targetVersion int) (*upgradePlan, error) {
	target, ok := o.templateVersionLocked(instance.TemplateID, targetVersion)
	if !ok {
		return nil, ErrTemplateVersion
	}
	if targetVersion <= instance.AppliedVersion {
		return nil, ErrVersionOrder
	}

	applied, _ := o.templateVersionLocked(instance.TemplateID, instance.AppliedVersion)
	appliedSet := permissionSet(applied.Permissions)
	targetSet := permissionSet(target.Permissions)

	nameSet := make(map[string]struct{})
	for _, permission := range target.Permissions {
		nameSet[permission] = struct{}{}
	}
	for permission := range instance.Permissions {
		nameSet[permission] = struct{}{}
	}
	for permission := range instance.Overrides {
		nameSet[permission] = struct{}{}
	}
	names := make([]string, 0, len(nameSet))
	for permission := range nameSet {
		names = append(names, permission)
	}
	sort.Strings(names)

	plan := &upgradePlan{
		target:         target,
		newPermissions: make(map[string]bool, len(instance.Permissions)+len(targetSet)),
	}
	for permission, granted := range instance.Permissions {
		plan.newPermissions[permission] = granted
	}

	for _, permission := range names {
		templateGranted := targetSet[permission]
		instanceGranted := instance.Permissions[permission]
		_, overridden := instance.Overrides[permission]

		diff := PermissionDiff{
			Permission:      permission,
			TemplateGranted: templateGranted,
			InstanceGranted: instanceGranted,
			Overridden:      overridden,
		}

		if overridden {
			gap := UpgradeGap{
				Permission:      permission,
				InstanceGranted: instanceGranted,
				Reason:          GapOverrideKept,
				Owner:           instance.Owner,
			}
			if appliedSet[permission] && !templateGranted {
				diff.Action = ActionBlocked
				gap.Reason = GapOverrideRemovedInBase
				plan.blockers = append(plan.blockers, gap)
			} else {
				diff.Action = ActionKeepOverride
				plan.keptOverrides = append(plan.keptOverrides, permission)
			}
			plan.gaps = append(plan.gaps, gap)
			plan.diffs = append(plan.diffs, diff)
			continue
		}

		switch {
		case templateGranted && !instanceGranted:
			diff.Action = ActionAdd
			plan.applied = append(plan.applied, permission)
			plan.newPermissions[permission] = true
		case !templateGranted && instanceGranted:
			diff.Action = ActionRemove
			plan.applied = append(plan.applied, permission)
			delete(plan.newPermissions, permission)
		default:
			diff.Action = ActionUnchanged
		}
		plan.diffs = append(plan.diffs, diff)
	}

	return plan, nil
}

// commitPlanLocked applies a validated plan atomically. The caller holds o.mu.
func (o *OrgRoleTemplateInstantiator) commitPlanLocked(instance *RoleInstance, plan *upgradePlan) UpgradeResult {
	fromVersion := instance.AppliedVersion

	instance.Permissions = plan.newPermissions
	instance.AppliedVersion = plan.target.Version
	instance.Revision++
	instance.Gaps = cloneGaps(plan.gaps)
	if len(instance.Overrides) > 0 {
		instance.State = InstanceHasOverride
	} else {
		instance.State = InstanceSynced
	}

	return UpgradeResult{
		InstanceID:    instance.ID,
		FromVersion:   fromVersion,
		ToVersion:     plan.target.Version,
		Applied:       append([]string(nil), plan.applied...),
		KeptOverrides: append([]string(nil), plan.keptOverrides...),
		Gaps:          cloneGaps(plan.gaps),
		Blocked:       false,
	}
}

// PreviewUpgrade compares one instance with a newer template version.
func (o *OrgRoleTemplateInstantiator) PreviewUpgrade(instanceID string, targetVersion int) (UpgradePreview, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	instance, ok := o.instances[instanceID]
	if !ok {
		return UpgradePreview{}, ErrInstanceNotFound
	}
	plan, err := o.buildUpgradePlanLocked(instance, targetVersion)
	if err != nil {
		return UpgradePreview{}, err
	}

	preview := UpgradePreview{
		InstanceID:  instance.ID,
		FromVersion: instance.AppliedVersion,
		ToVersion:   targetVersion,
		Diffs:       cloneDiffs(plan.diffs),
		Gaps:        cloneGaps(plan.gaps),
		Blockers:    cloneGaps(plan.blockers),
	}
	if len(plan.blockers) > 0 {
		preview.Blocked = true
		preview.BlockedReason = GapOverrideRemovedInBase
	}
	return preview, nil
}

// ApplyUpgrade applies one target version to one instance atomically.
func (o *OrgRoleTemplateInstantiator) ApplyUpgrade(instanceID string, targetVersion, expectedRevision int) (UpgradeResult, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	instance, ok := o.instances[instanceID]
	if !ok {
		return UpgradeResult{}, ErrInstanceNotFound
	}
	if expectedRevision != instance.Revision {
		return UpgradeResult{
			InstanceID:  instanceID,
			FromVersion: instance.AppliedVersion,
			ToVersion:   targetVersion,
		}, ErrVersionConflict
	}

	plan, err := o.buildUpgradePlanLocked(instance, targetVersion)
	if err != nil {
		return UpgradeResult{
			InstanceID:  instanceID,
			FromVersion: instance.AppliedVersion,
			ToVersion:   targetVersion,
		}, err
	}

	if len(plan.blockers) > 0 {
		return UpgradeResult{
			InstanceID:    instance.ID,
			FromVersion:   instance.AppliedVersion,
			ToVersion:     targetVersion,
			KeptOverrides: append([]string(nil), plan.keptOverrides...),
			Gaps:          cloneGaps(plan.gaps),
			Blocked:       true,
		}, ErrUpgradeBlocked
	}

	return o.commitPlanLocked(instance, plan), nil
}

// BatchApply applies one target version to many instances with per-instance atomicity.
func (o *OrgRoleTemplateInstantiator) BatchApply(instanceIDs []string, targetVersion int) (BatchUpgradeResult, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if o.cfg.MaxBatch > 0 && len(instanceIDs) > o.cfg.MaxBatch {
		return BatchUpgradeResult{}, ErrBatchLimit
	}

	result := BatchUpgradeResult{
		Applied: make([]string, 0, len(instanceIDs)),
		Blocked: make([]BlockedUpgrade, 0),
		Failed:  make([]string, 0),
	}

	for _, instanceID := range instanceIDs {
		instance, ok := o.instances[instanceID]
		if !ok {
			result.Failed = append(result.Failed, instanceID)
			continue
		}

		plan, err := o.buildUpgradePlanLocked(instance, targetVersion)
		if err != nil {
			if errors.Is(err, ErrVersionOrder) {
				// Already at or beyond the target: never downgrade, nothing to do.
				continue
			}
			result.Failed = append(result.Failed, instanceID)
			continue
		}

		if len(plan.blockers) > 0 {
			for _, blocker := range plan.blockers {
				result.Blocked = append(result.Blocked, BlockedUpgrade{
					InstanceID: instance.ID,
					Owner:      instance.Owner,
					Permission: blocker.Permission,
				})
			}
			continue
		}

		o.commitPlanLocked(instance, plan)
		result.Applied = append(result.Applied, instance.ID)
	}

	return result, nil
}

// GetInstance returns one role instance.
func (o *OrgRoleTemplateInstantiator) GetInstance(instanceID string) (RoleInstance, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()

	instance, ok := o.instances[instanceID]
	if !ok {
		return RoleInstance{}, false
	}
	return cloneInstance(instance), true
}

// ListGaps returns the gaps recorded by the last upgrade of one instance.
func (o *OrgRoleTemplateInstantiator) ListGaps(instanceID string) []UpgradeGap {
	o.mu.Lock()
	defer o.mu.Unlock()

	instance, ok := o.instances[instanceID]
	if !ok {
		return nil
	}
	return cloneGaps(instance.Gaps)
}

// BlockedInstances lists every instance blocked from one target template version,
// one row per blocking permission so shared removals stay per-instance.
func (o *OrgRoleTemplateInstantiator) BlockedInstances(templateID string, targetVersion int) []BlockedUpgrade {
	o.mu.Lock()
	defer o.mu.Unlock()

	instanceIDs := make([]string, 0, len(o.instances))
	for instanceID, instance := range o.instances {
		if instance.TemplateID == templateID {
			instanceIDs = append(instanceIDs, instanceID)
		}
	}
	sort.Strings(instanceIDs)

	blocked := make([]BlockedUpgrade, 0)
	for _, instanceID := range instanceIDs {
		instance := o.instances[instanceID]
		plan, err := o.buildUpgradePlanLocked(instance, targetVersion)
		if err != nil {
			continue
		}
		for _, blocker := range plan.blockers {
			blocked = append(blocked, BlockedUpgrade{
				InstanceID: instance.ID,
				Owner:      instance.Owner,
				Permission: blocker.Permission,
			})
		}
	}
	return blocked
}

// Snapshot exports templates, instances, overrides and gaps as one JSON payload.
func (o *OrgRoleTemplateInstantiator) Snapshot() ([]byte, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	envelope := snapshotEnvelope{
		Kind:   "gsb/batch55-go-app-org-01",
		Format: snapshotFormat,
	}
	envelope.Templates = make([]templateSnapshot, 0, len(o.templateOrder))
	for _, templateID := range o.templateOrder {
		versions := o.templates[templateID]
		snapshotTemplate := templateSnapshot{
			TemplateID: templateID,
			Versions:   make([]TemplateVersion, 0, len(versions)),
		}
		for _, versionData := range versions {
			snapshotTemplate.Versions = append(snapshotTemplate.Versions, cloneTemplateVersion(versionData))
		}
		envelope.Templates = append(envelope.Templates, snapshotTemplate)
	}

	instanceIDs := make([]string, 0, len(o.instances))
	for instanceID := range o.instances {
		instanceIDs = append(instanceIDs, instanceID)
	}
	sort.Strings(instanceIDs)
	envelope.Instances = make([]RoleInstance, 0, len(instanceIDs))
	for _, instanceID := range instanceIDs {
		envelope.Instances = append(envelope.Instances, cloneInstance(o.instances[instanceID]))
	}

	data, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore loads a snapshot atomically; a corrupt payload leaves the ledger untouched.
func (o *OrgRoleTemplateInstantiator) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if envelope.Format != snapshotFormat {
		return fmt.Errorf("%w: unsupported snapshot format %d", ErrBadSnapshot, envelope.Format)
	}

	templates := make(map[string][]TemplateVersion, len(envelope.Templates))
	templateOrder := make([]string, 0, len(envelope.Templates))
	for _, snapshotTemplate := range envelope.Templates {
		if strings.TrimSpace(snapshotTemplate.TemplateID) == "" {
			return fmt.Errorf("%w: empty template id", ErrBadSnapshot)
		}
		versions := make([]TemplateVersion, 0, len(snapshotTemplate.Versions))
		for _, versionData := range snapshotTemplate.Versions {
			versions = append(versions, TemplateVersion{
				TemplateID:  snapshotTemplate.TemplateID,
				Version:     versionData.Version,
				Permissions: append([]string(nil), versionData.Permissions...),
				State:       versionData.State,
				PublishedAt: versionData.PublishedAt,
			})
		}
		templates[snapshotTemplate.TemplateID] = versions
		templateOrder = append(templateOrder, snapshotTemplate.TemplateID)
	}

	instances := make(map[string]*RoleInstance, len(envelope.Instances))
	for _, snapshotInstance := range envelope.Instances {
		if strings.TrimSpace(snapshotInstance.ID) == "" {
			return fmt.Errorf("%w: empty instance id", ErrBadSnapshot)
		}
		permissions := snapshotInstance.Permissions
		if permissions == nil {
			permissions = make(map[string]bool)
		}
		overrides := snapshotInstance.Overrides
		if overrides == nil {
			overrides = make(map[string]bool)
		}
		instances[snapshotInstance.ID] = &RoleInstance{
			ID:             snapshotInstance.ID,
			TemplateID:     snapshotInstance.TemplateID,
			AppliedVersion: snapshotInstance.AppliedVersion,
			Revision:       snapshotInstance.Revision,
			Owner:          snapshotInstance.Owner,
			Permissions:    permissions,
			Overrides:      overrides,
			State:          snapshotInstance.State,
			Gaps:           cloneGaps(snapshotInstance.Gaps),
		}
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.templates = templates
	o.templateOrder = templateOrder
	o.instances = instances
	return nil
}
