package task

import (
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-org-01"
)

var orgNow = time.Date(2026, 4, 6, 10, 0, 0, 0, time.UTC)

func newOrgModule() *impl.OrgRoleTemplateInstantiator {
	o := impl.NewOrgRoleTemplateInstantiator(impl.RoleTemplateConfig{
		MaxTemplates: 6,
		MaxInstances: 10,
		MaxBatch:     4,
	})
	o.SetNow(orgNow)
	return o
}

func publishTemplate(t *testing.T, o *impl.OrgRoleTemplateInstantiator, templateID string, permissions ...string) impl.TemplateVersion {
	t.Helper()
	version, err := o.PublishTemplate(templateID, permissions)
	if err != nil {
		t.Fatalf("PublishTemplate(%q, %v) failed: %v", templateID, permissions, err)
	}
	return version
}

func instantiateRole(t *testing.T, o *impl.OrgRoleTemplateInstantiator, templateID string, version int, instanceID, owner string) impl.RoleInstance {
	t.Helper()
	instance, err := o.Instantiate(templateID, version, instanceID, owner)
	if err != nil {
		t.Fatalf("Instantiate(%q, %d, %q) failed: %v", templateID, version, instanceID, err)
	}
	return instance
}

func getInstance(t *testing.T, o *impl.OrgRoleTemplateInstantiator, instanceID string) impl.RoleInstance {
	t.Helper()
	instance, ok := o.GetInstance(instanceID)
	if !ok {
		t.Fatalf("GetInstance(%q) not found", instanceID)
	}
	return instance
}

func previewUpgrade(t *testing.T, o *impl.OrgRoleTemplateInstantiator, instanceID string, targetVersion int) impl.UpgradePreview {
	t.Helper()
	preview, err := o.PreviewUpgrade(instanceID, targetVersion)
	if err != nil {
		t.Fatalf("PreviewUpgrade(%q, %d) failed: %v", instanceID, targetVersion, err)
	}
	return preview
}

func applyUpgrade(t *testing.T, o *impl.OrgRoleTemplateInstantiator, instanceID string, targetVersion, expectedRevision int) impl.UpgradeResult {
	t.Helper()
	result, err := o.ApplyUpgrade(instanceID, targetVersion, expectedRevision)
	if err != nil {
		t.Fatalf("ApplyUpgrade(%q, %d, %d) failed: %v", instanceID, targetVersion, expectedRevision, err)
	}
	return result
}

func permissionNames(instance impl.RoleInstance) []string {
	names := make([]string, 0, len(instance.Permissions))
	for name := range instance.Permissions {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func diffByPermission(preview impl.UpgradePreview) map[string]impl.PermissionDiff {
	diffs := make(map[string]impl.PermissionDiff, len(preview.Diffs))
	for _, diff := range preview.Diffs {
		diffs[diff.Permission] = diff
	}
	return diffs
}

func gapByPermission(gaps []impl.UpgradeGap, permission string) (impl.UpgradeGap, bool) {
	for _, gap := range gaps {
		if gap.Permission == permission {
			return gap, true
		}
	}
	return impl.UpgradeGap{}, false
}

func TestPublishTemplateAppendsVersions(t *testing.T) {
	o := newOrgModule()
	if _, err := o.PublishTemplate("  ", []string{"read"}); !errors.Is(err, impl.ErrInvalidTemplate) {
		t.Fatalf("blank template error = %v, want ErrInvalidTemplate", err)
	}
	if _, err := o.PublishTemplate("tpl-1", nil); !errors.Is(err, impl.ErrInvalidTemplate) {
		t.Fatalf("empty permissions error = %v, want ErrInvalidTemplate", err)
	}

	v1 := publishTemplate(t, o, "tpl-1", "write", "read", "write")
	if v1.Version != 1 || v1.State != impl.TemplatePublished {
		t.Fatalf("v1 = %+v, want published version 1", v1)
	}
	if len(v1.Permissions) != 2 || v1.Permissions[0] != "read" || v1.Permissions[1] != "write" {
		t.Fatalf("v1 permissions = %v, want deduplicated and sorted read/write", v1.Permissions)
	}
	v2 := publishTemplate(t, o, "tpl-1", "export", "read")
	if v2.Version != 2 || v2.State != impl.TemplatePublished {
		t.Fatalf("v2 = %+v, want published version 2", v2)
	}
	old, ok := o.GetTemplate("tpl-1", 1)
	if !ok || old.State != impl.TemplateSuperseded {
		t.Fatalf("v1 after v2 publish = %+v, %v; want superseded", old, ok)
	}
	versions := o.ListTemplateVersions("tpl-1")
	if len(versions) != 2 || versions[0].Version != 1 || versions[1].Version != 2 {
		t.Fatalf("template versions = %+v, want versions 1 and 2", versions)
	}
	if _, ok := o.GetTemplate("tpl-1", 9); ok {
		t.Fatal("GetTemplate returned an unpublished version")
	}
}

func TestInstantiateValidationAndLimit(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read", "write")
	instance := instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")
	if instance.AppliedVersion != 1 || instance.Revision != 1 || instance.State != impl.InstanceSynced {
		t.Fatalf("instance = %+v, want version 1 revision 1 synced", instance)
	}
	if !instance.Permissions["read"] || !instance.Permissions["write"] || len(instance.Overrides) != 0 {
		t.Fatalf("instance permissions = %+v, want read/write without overrides", instance)
	}
	if _, err := o.Instantiate("tpl-1", 1, "role-1", "owner-2"); !errors.Is(err, impl.ErrInstanceExists) {
		t.Fatalf("duplicate instance error = %v, want ErrInstanceExists", err)
	}
	if _, err := o.Instantiate("tpl-1", 1, " ", "owner-2"); !errors.Is(err, impl.ErrInvalidInstance) {
		t.Fatalf("blank instance error = %v, want ErrInvalidInstance", err)
	}
	if _, err := o.Instantiate("tpl-1", 1, "role-2", " "); !errors.Is(err, impl.ErrInvalidOwner) {
		t.Fatalf("blank owner error = %v, want ErrInvalidOwner", err)
	}
	if _, err := o.Instantiate("tpl-missing", 1, "role-2", "owner-2"); !errors.Is(err, impl.ErrTemplateNotFound) {
		t.Fatalf("unknown template error = %v, want ErrTemplateNotFound", err)
	}
	if _, err := o.Instantiate("tpl-1", 7, "role-2", "owner-2"); !errors.Is(err, impl.ErrTemplateVersion) {
		t.Fatalf("unknown version error = %v, want ErrTemplateVersion", err)
	}

	limited := impl.NewOrgRoleTemplateInstantiator(impl.RoleTemplateConfig{
		MaxTemplates: 2, MaxInstances: 1, MaxBatch: 2,
	})
	limited.SetNow(orgNow)
	publishTemplate(t, limited, "tpl-1", "read")
	instantiateRole(t, limited, "tpl-1", 1, "role-1", "owner-1")
	if _, err := limited.Instantiate("tpl-1", 1, "role-2", "owner-2"); !errors.Is(err, impl.ErrInstanceLimit) {
		t.Fatalf("instance over limit error = %v, want ErrInstanceLimit", err)
	}
}

func TestPreviewShowsTemplateDiff(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read", "write")
	instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")
	publishTemplate(t, o, "tpl-1", "read", "export")

	preview := previewUpgrade(t, o, "role-1", 2)
	if preview.Blocked || len(preview.Gaps) != 0 {
		t.Fatalf("preview = %+v, want unblocked without gaps", preview)
	}
	diffs := diffByPermission(preview)
	if diff, ok := diffs["export"]; !ok || diff.Action != impl.ActionAdd || !diff.TemplateGranted || diff.InstanceGranted {
		t.Fatalf("export diff = %+v, %v; want add", diff, ok)
	}
	if diff, ok := diffs["write"]; !ok || diff.Action != impl.ActionRemove || diff.TemplateGranted || !diff.InstanceGranted {
		t.Fatalf("write diff = %+v, %v; want remove", diff, ok)
	}
	if diff, ok := diffs["read"]; !ok || diff.Action != impl.ActionUnchanged {
		t.Fatalf("read diff = %+v, %v; want unchanged", diff, ok)
	}
}

func TestSetOverridePinsLocalValue(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read", "write")
	instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")

	instance, err := o.SetOverride("role-1", "audit", true)
	if err != nil {
		t.Fatalf("SetOverride(audit) failed: %v", err)
	}
	if !instance.Overrides["audit"] || !instance.Permissions["audit"] {
		t.Fatalf("instance after granting audit = %+v, want override and permission", instance)
	}
	if instance.Revision != 2 || instance.State != impl.InstanceHasOverride {
		t.Fatalf("instance revision/state = %d/%q, want 2/has_override", instance.Revision, instance.State)
	}
	instance, err = o.SetOverride("role-1", "write", false)
	if err != nil {
		t.Fatalf("SetOverride(write) failed: %v", err)
	}
	if granted, ok := instance.Overrides["write"]; !ok || granted {
		t.Fatalf("write override = %v, %v; want false", granted, ok)
	}
	if instance.Permissions["write"] {
		t.Fatalf("write permission = true, want locally denied")
	}
	if instance.Revision != 3 {
		t.Fatalf("revision after second override = %d, want 3", instance.Revision)
	}
	if _, err := o.SetOverride("role-1", " ", true); !errors.Is(err, impl.ErrInvalidPermission) {
		t.Fatalf("blank permission error = %v, want ErrInvalidPermission", err)
	}
}

func TestPreviewListsOverrideGaps(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read", "write")
	instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")
	if _, err := o.SetOverride("role-1", "write", false); err != nil {
		t.Fatalf("SetOverride failed: %v", err)
	}
	publishTemplate(t, o, "tpl-1", "read", "write", "export")

	preview := previewUpgrade(t, o, "role-1", 2)
	diff := diffByPermission(preview)["write"]
	if diff.Action != impl.ActionKeepOverride || !diff.Overridden || !diff.TemplateGranted || diff.InstanceGranted {
		t.Fatalf("write diff = %+v, want keep_override with template true and instance false", diff)
	}
	gap, ok := gapByPermission(preview.Gaps, "write")
	if !ok || gap.Reason != impl.GapOverrideKept || gap.Owner != "owner-1" || gap.InstanceGranted {
		t.Fatalf("write gap = %+v, %v; want kept override owned by owner-1", gap, ok)
	}
}

func TestApplyUpdatesOnlyUncoveredPermissions(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read", "write")
	instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")
	if _, err := o.SetOverride("role-1", "write", true); err != nil {
		t.Fatalf("SetOverride(write) failed: %v", err)
	}
	if _, err := o.SetOverride("role-1", "audit", true); err != nil {
		t.Fatalf("SetOverride(audit) failed: %v", err)
	}
	publishTemplate(t, o, "tpl-1", "read", "write", "export")

	result := applyUpgrade(t, o, "role-1", 2, 3)
	if result.FromVersion != 1 || result.ToVersion != 2 || result.Blocked {
		t.Fatalf("upgrade result = %+v, want version 1 to 2 unblocked", result)
	}
	if len(result.Applied) != 1 || result.Applied[0] != "export" {
		t.Fatalf("applied permissions = %v, want [export]", result.Applied)
	}
	instance := getInstance(t, o, "role-1")
	if instance.AppliedVersion != 2 || instance.Revision != 4 {
		t.Fatalf("instance version/revision = %d/%d, want 2/4", instance.AppliedVersion, instance.Revision)
	}
	if !instance.Permissions["export"] || !instance.Permissions["audit"] || !instance.Permissions["write"] {
		t.Fatalf("instance permissions = %v, want export audit write", permissionNames(instance))
	}
	if !instance.Overrides["write"] || !instance.Overrides["audit"] {
		t.Fatalf("instance overrides = %+v, want write and audit kept", instance.Overrides)
	}
	if len(o.ListGaps("role-1")) != 2 {
		t.Fatalf("gaps = %+v, want two kept overrides", o.ListGaps("role-1"))
	}
}

func TestApplyRejectsRevisionConflict(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read")
	instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")
	publishTemplate(t, o, "tpl-1", "read", "write")

	if _, err := o.ApplyUpgrade("role-1", 2, 2); !errors.Is(err, impl.ErrVersionConflict) {
		t.Fatalf("stale revision error = %v, want ErrVersionConflict", err)
	}
	instance := getInstance(t, o, "role-1")
	if instance.AppliedVersion != 1 || instance.Revision != 1 || instance.Permissions["write"] {
		t.Fatalf("instance after conflict = %+v, want unchanged version 1", instance)
	}
	if _, err := o.PreviewUpgrade("role-1", 1); !errors.Is(err, impl.ErrVersionOrder) {
		t.Fatalf("preview same version error = %v, want ErrVersionOrder", err)
	}
	if _, err := o.ApplyUpgrade("role-1", 1, 1); !errors.Is(err, impl.ErrVersionOrder) {
		t.Fatalf("apply same version error = %v, want ErrVersionOrder", err)
	}
}

func TestConcurrentApplyOnlyOneWins(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read")
	instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")
	publishTemplate(t, o, "tpl-1", "read", "write")

	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := o.ApplyUpgrade("role-1", 2, 1)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	success := 0
	conflicts := 0
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrVersionConflict):
			conflicts++
		default:
			t.Fatalf("unexpected apply error: %v", err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("apply outcomes success=%d conflicts=%d, want 1 and 1", success, conflicts)
	}
	instance := getInstance(t, o, "role-1")
	if instance.AppliedVersion != 2 || instance.Revision != 2 || !instance.Permissions["write"] {
		t.Fatalf("final instance = %+v, want version 2 revision 2 with write", instance)
	}
}

func TestRemovedOverriddenPermissionBlocksUpgrade(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read", "write")
	instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")
	if _, err := o.SetOverride("role-1", "write", false); err != nil {
		t.Fatalf("SetOverride failed: %v", err)
	}
	publishTemplate(t, o, "tpl-1", "read", "export")

	preview := previewUpgrade(t, o, "role-1", 2)
	if !preview.Blocked {
		t.Fatalf("preview = %+v, want blocked", preview)
	}
	if preview.BlockedReason != impl.GapOverrideRemovedInBase {
		t.Fatalf("blocked reason = %q, want %q", preview.BlockedReason, impl.GapOverrideRemovedInBase)
	}
	blocker, ok := gapByPermission(preview.Blockers, "write")
	if !ok || blocker.Owner != "owner-1" {
		t.Fatalf("blockers = %+v, want write owned by owner-1", preview.Blockers)
	}

	result, err := o.ApplyUpgrade("role-1", 2, 2)
	if !errors.Is(err, impl.ErrUpgradeBlocked) {
		t.Fatalf("blocked apply error = %v, want ErrUpgradeBlocked", err)
	}
	if !result.Blocked {
		t.Fatalf("blocked apply result = %+v, want Blocked true", result)
	}
	instance := getInstance(t, o, "role-1")
	if instance.AppliedVersion != 1 || instance.Permissions["export"] || instance.Permissions["write"] {
		t.Fatalf("instance after blocked apply = %+v, want unchanged version 1", instance)
	}
	if kept, ok := instance.Overrides["write"]; !ok || kept {
		t.Fatalf("write override after blocked apply = %v, %v; want kept false", kept, ok)
	}
}

func TestBlockedInstancesListOwner(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read", "write")
	instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")
	instantiateRole(t, o, "tpl-1", 1, "role-2", "owner-2")
	if _, err := o.SetOverride("role-1", "write", false); err != nil {
		t.Fatalf("SetOverride failed: %v", err)
	}
	publishTemplate(t, o, "tpl-1", "read")

	blocked := o.BlockedInstances("tpl-1", 2)
	if len(blocked) != 1 {
		t.Fatalf("blocked instances = %+v, want one", blocked)
	}
	if blocked[0].InstanceID != "role-1" || blocked[0].Owner != "owner-1" || blocked[0].Permission != "write" {
		t.Fatalf("blocked instance = %+v, want role-1 owner-1 on write", blocked[0])
	}
}

func TestClearOverrideResyncsToAppliedTemplate(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read", "write")
	instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")
	if _, err := o.SetOverride("role-1", "write", false); err != nil {
		t.Fatalf("SetOverride failed: %v", err)
	}
	instance, err := o.ClearOverride("role-1", "write")
	if err != nil {
		t.Fatalf("ClearOverride failed: %v", err)
	}
	if _, ok := instance.Overrides["write"]; ok {
		t.Fatalf("write override = %+v, want removed", instance.Overrides)
	}
	if !instance.Permissions["write"] {
		t.Fatalf("write permission = false, want resynced to template")
	}
	if instance.State != impl.InstanceSynced || instance.Revision != 3 {
		t.Fatalf("instance state/revision = %q/%d, want synced/3", instance.State, instance.Revision)
	}
	publishTemplate(t, o, "tpl-1", "read", "write", "export")
	applyUpgrade(t, o, "role-1", 2, 3)
	if !getInstance(t, o, "role-1").Permissions["export"] {
		t.Fatal("export permission was not applied after clearing override")
	}
}

func TestBatchApplyIsPerInstanceAtomic(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read", "write")
	instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")
	instantiateRole(t, o, "tpl-1", 1, "role-2", "owner-2")
	instantiateRole(t, o, "tpl-1", 1, "role-3", "owner-3")
	if _, err := o.SetOverride("role-2", "write", false); err != nil {
		t.Fatalf("SetOverride failed: %v", err)
	}
	publishTemplate(t, o, "tpl-1", "read", "export")

	result, err := o.BatchApply([]string{"role-1", "role-2", "role-3"}, 2)
	if err != nil {
		t.Fatalf("BatchApply failed: %v", err)
	}
	applied := append([]string(nil), result.Applied...)
	sort.Strings(applied)
	if len(applied) != 2 || applied[0] != "role-1" || applied[1] != "role-3" {
		t.Fatalf("batch applied = %v, want [role-1 role-3]", result.Applied)
	}
	if len(result.Blocked) != 1 || result.Blocked[0].InstanceID != "role-2" || result.Blocked[0].Owner != "owner-2" {
		t.Fatalf("batch blocked = %+v, want role-2 owner-2", result.Blocked)
	}
	role1 := getInstance(t, o, "role-1")
	if role1.AppliedVersion != 2 || !role1.Permissions["export"] || role1.Permissions["write"] {
		t.Fatalf("role-1 after batch = %+v, want version 2 with export only", role1)
	}
	role2 := getInstance(t, o, "role-2")
	if role2.AppliedVersion != 1 || role2.Permissions["export"] || role2.Permissions["write"] {
		t.Fatalf("role-2 after batch = %+v, want unchanged version 1", role2)
	}
}

func TestUpgradeOlderVersionRejected(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read")
	publishTemplate(t, o, "tpl-1", "read", "write")
	instantiateRole(t, o, "tpl-1", 2, "role-1", "owner-1")

	if _, err := o.PreviewUpgrade("role-1", 1); !errors.Is(err, impl.ErrVersionOrder) {
		t.Fatalf("preview older version error = %v, want ErrVersionOrder", err)
	}
	if _, err := o.ApplyUpgrade("role-1", 1, 1); !errors.Is(err, impl.ErrVersionOrder) {
		t.Fatalf("apply older version error = %v, want ErrVersionOrder", err)
	}
	instance := getInstance(t, o, "role-1")
	if instance.AppliedVersion != 2 || instance.Revision != 1 {
		t.Fatalf("instance after older version attempts = %+v, want version 2 unchanged", instance)
	}
}

func TestUnknownInstanceAndTemplate(t *testing.T) {
	o := newOrgModule()
	if _, ok := o.GetInstance("role-missing"); ok {
		t.Fatal("GetInstance returned an unknown role")
	}
	if _, err := o.PreviewUpgrade("role-missing", 1); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("preview unknown instance error = %v, want ErrInstanceNotFound", err)
	}
	if _, err := o.ApplyUpgrade("role-missing", 1, 1); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("apply unknown instance error = %v, want ErrInstanceNotFound", err)
	}
	if _, err := o.SetOverride("role-missing", "read", true); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("override unknown instance error = %v, want ErrInstanceNotFound", err)
	}
	publishTemplate(t, o, "tpl-1", "read")
	if _, ok := o.GetTemplate("tpl-1", 2); ok {
		t.Fatal("GetTemplate returned an unpublished version")
	}
	if _, err := o.Instantiate("tpl-1", 2, "role-1", "owner-1"); !errors.Is(err, impl.ErrTemplateVersion) {
		t.Fatalf("instantiate unknown version error = %v, want ErrTemplateVersion", err)
	}
}

func TestSnapshotRestoreKeepsOverridesAndVersions(t *testing.T) {
	o := newOrgModule()
	publishTemplate(t, o, "tpl-1", "read", "write")
	instantiateRole(t, o, "tpl-1", 1, "role-1", "owner-1")
	if _, err := o.SetOverride("role-1", "audit", true); err != nil {
		t.Fatalf("SetOverride failed: %v", err)
	}
	publishTemplate(t, o, "tpl-1", "read", "write", "export")
	applyUpgrade(t, o, "role-1", 2, 2)

	data, err := o.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newOrgModule()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	instance := getInstance(t, restored, "role-1")
	if instance.AppliedVersion != 2 || !instance.Permissions["export"] || !instance.Permissions["audit"] {
		t.Fatalf("restored instance = %+v, want version 2 with export and audit", instance)
	}
	if !instance.Overrides["audit"] {
		t.Fatalf("restored overrides = %+v, want audit kept", instance.Overrides)
	}
	if version, ok := restored.GetTemplate("tpl-1", 2); !ok || version.State != impl.TemplatePublished {
		t.Fatalf("restored template v2 = %+v, %v; want published", version, ok)
	}
	if err := restored.Restore([]byte("garbage")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
	if instance := getInstance(t, restored, "role-1"); instance.AppliedVersion != 2 {
		t.Fatalf("instance after bad restore = %+v, want version 2", instance)
	}
}
