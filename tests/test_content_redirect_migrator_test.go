package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-content-01"
)

func mustCreateVersion(t *testing.T, m *impl.ContentRedirectMigrator, version int) impl.RuleVersion {
	t.Helper()
	ruleVersion, err := m.CreateVersion(version)
	if err != nil {
		t.Fatalf("CreateVersion(%d) failed: %v", version, err)
	}
	return ruleVersion
}

func mustAddMapping(t *testing.T, m *impl.ContentRedirectMigrator, version int, source, target string, wildcard bool) {
	t.Helper()
	if err := m.AddMapping(version, source, target, wildcard); err != nil {
		t.Fatalf("AddMapping(%d,%q,%q,%v) failed: %v", version, source, target, wildcard, err)
	}
}

func mustActivate(t *testing.T, m *impl.ContentRedirectMigrator, version int) {
	t.Helper()
	if err := m.Activate(version); err != nil {
		t.Fatalf("Activate(%d) failed: %v", version, err)
	}
}

func mustResolve(t *testing.T, m *impl.ContentRedirectMigrator, path string) impl.Resolution {
	t.Helper()
	resolution, err := m.Resolve(path)
	if err != nil {
		t.Fatalf("Resolve(%q) failed: %v", path, err)
	}
	return resolution
}

func TestCreateVersionStartsDraft(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	version := mustCreateVersion(t, m, 1)
	if version.State != impl.VersionStateDraft || version.Rules != 0 || version.Version != 1 {
		t.Fatalf("new version = %+v", version)
	}
	if _, err := m.CreateVersion(1); !errors.Is(err, impl.ErrVersionExists) {
		t.Fatalf("duplicate version error = %v, want ErrVersionExists", err)
	}
	if _, err := m.CreateVersion(0); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("zero version error = %v, want ErrInvalidVersion", err)
	}
	if _, err := m.CreateVersion(-3); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("negative version error = %v, want ErrInvalidVersion", err)
	}
}

func TestAddMappingAndLookup(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	mustAddMapping(t, m, 1, "/old", "/new", false)
	rule, err := m.Mapping(1, "/old")
	if err != nil {
		t.Fatalf("Mapping failed: %v", err)
	}
	if rule.Source != "/old" || rule.Target != "/new" || rule.Wildcard || rule.Disabled {
		t.Fatalf("mapping = %+v", rule)
	}
	if err := m.AddMapping(1, "/old", "/other", false); !errors.Is(err, impl.ErrMappingExists) {
		t.Fatalf("duplicate mapping error = %v, want ErrMappingExists", err)
	}
	if _, err := m.Mapping(1, "/missing"); !errors.Is(err, impl.ErrMappingNotFound) {
		t.Fatalf("missing mapping error = %v, want ErrMappingNotFound", err)
	}
	if err := m.AddMapping(9, "/x", "/y", false); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("unknown version mapping error = %v, want ErrVersionNotFound", err)
	}
}

func TestAddMappingRequiresDraftVersion(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	mustActivate(t, m, 1)
	if err := m.AddMapping(1, "/old", "/new", false); !errors.Is(err, impl.ErrVersionNotDraft) {
		t.Fatalf("mapping active version error = %v, want ErrVersionNotDraft", err)
	}
	mustCreateVersion(t, m, 2)
	mustActivate(t, m, 2)
	if err := m.AddMapping(1, "/old", "/new", false); !errors.Is(err, impl.ErrVersionNotDraft) {
		t.Fatalf("mapping superseded version error = %v, want ErrVersionNotDraft", err)
	}
}

func TestActivateSetsOnlyActiveVersion(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	if _, err := m.Resolve("/anything"); !errors.Is(err, impl.ErrNoActiveVersion) {
		t.Fatalf("resolve without active version error = %v, want ErrNoActiveVersion", err)
	}
	if err := m.Activate(7); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("activate unknown version error = %v, want ErrVersionNotFound", err)
	}
	mustCreateVersion(t, m, 1)
	mustActivate(t, m, 1)
	if got := m.ActiveVersion(); got != 1 {
		t.Fatalf("active version = %d, want 1", got)
	}
	active, ok := m.VersionState(1)
	if !ok || active.State != impl.VersionStateActive {
		t.Fatalf("version state = %+v, %v", active, ok)
	}
	if err := m.Activate(1); !errors.Is(err, impl.ErrVersionAlreadyActive) {
		t.Fatalf("double activate error = %v, want ErrVersionAlreadyActive", err)
	}
}

func TestResolveDirectMapping(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	mustAddMapping(t, m, 1, "/old", "/new", false)
	mustActivate(t, m, 1)
	resolution := mustResolve(t, m, "/old")
	if resolution.Target != "/new" || resolution.Hops != 1 || resolution.Result != impl.ResolutionDirect {
		t.Fatalf("resolution = %+v", resolution)
	}
	missing := mustResolve(t, m, "/new")
	if missing.Result != impl.ResolutionNotFound || missing.Target != "" || missing.Hops != 0 {
		t.Fatalf("missing resolution = %+v", missing)
	}
}

func TestResolveFlattensChain(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	mustAddMapping(t, m, 1, "/a", "/b", false)
	mustAddMapping(t, m, 1, "/b", "/c", false)
	mustActivate(t, m, 1)
	resolution := mustResolve(t, m, "/a")
	if resolution.Target != "/c" || resolution.Hops != 2 || resolution.Result != impl.ResolutionFlattened {
		t.Fatalf("chain resolution = %+v", resolution)
	}
	second := mustResolve(t, m, "/b")
	if second.Target != "/c" || second.Hops != 1 || second.Result != impl.ResolutionDirect {
		t.Fatalf("second hop resolution = %+v", second)
	}
}

func TestResolveCycleReturnsNoTarget(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	mustAddMapping(t, m, 1, "/a", "/b", false)
	mustAddMapping(t, m, 1, "/b", "/a", false)
	mustActivate(t, m, 1)
	resolution := mustResolve(t, m, "/a")
	if resolution.Result != impl.ResolutionCycle || resolution.Target != "" {
		t.Fatalf("cycle resolution = %+v", resolution)
	}
	if resolution.Hops < 2 {
		t.Fatalf("cycle hops = %d, want at least 2", resolution.Hops)
	}
}

func TestResolveTooLongChain(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	for i := 0; i < 9; i++ {
		source := "/p" + string(rune('0'+i))
		target := "/p" + string(rune('0'+i+1))
		mustAddMapping(t, m, 1, source, target, false)
	}
	mustActivate(t, m, 1)
	resolution := mustResolve(t, m, "/p0")
	if resolution.Result != impl.ResolutionTooLong || resolution.Target != "" {
		t.Fatalf("too long resolution = %+v", resolution)
	}
}

func TestResolveExactlyEightHops(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	for i := 0; i < 8; i++ {
		source := "/q" + string(rune('0'+i))
		target := "/q" + string(rune('0'+i+1))
		mustAddMapping(t, m, 1, source, target, false)
	}
	mustActivate(t, m, 1)
	resolution := mustResolve(t, m, "/q0")
	if resolution.Result != impl.ResolutionFlattened || resolution.Target != "/q8" || resolution.Hops != impl.MaxRedirectHops {
		t.Fatalf("eight hop resolution = %+v", resolution)
	}
}

func TestExactMappingBeatsWildcard(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	mustAddMapping(t, m, 1, "/docs/*", "/archive/*", true)
	mustAddMapping(t, m, 1, "/docs/index", "/home", false)
	mustActivate(t, m, 1)
	exact := mustResolve(t, m, "/docs/index")
	if exact.Target != "/home" || exact.Hops != 1 {
		t.Fatalf("exact resolution = %+v", exact)
	}
	wild := mustResolve(t, m, "/docs/guide")
	if wild.Target != "/archive/guide" || wild.Hops != 1 {
		t.Fatalf("wildcard resolution = %+v", wild)
	}
}

func TestActivateSwitchesMappingsAtomically(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	mustAddMapping(t, m, 1, "/old", "/one", false)
	mustActivate(t, m, 1)
	mustCreateVersion(t, m, 2)
	mustAddMapping(t, m, 2, "/old", "/two", false)
	mustActivate(t, m, 2)
	if got := mustResolve(t, m, "/old"); got.Target != "/two" {
		t.Fatalf("resolution after activation = %+v, want /two", got)
	}
	oldVersion, ok := m.VersionState(1)
	if !ok || oldVersion.State != impl.VersionStateSuperseded {
		t.Fatalf("old version = %+v, %v", oldVersion, ok)
	}
	oldRule, err := m.Mapping(1, "/old")
	if err != nil || oldRule.Target != "/one" {
		t.Fatalf("old mapping = %+v, %v", oldRule, err)
	}
	if got := m.ActiveVersion(); got != 2 {
		t.Fatalf("active version = %d, want 2", got)
	}
}

func TestDisableReturnsTombstone(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	mustAddMapping(t, m, 1, "/a", "/b", false)
	mustAddMapping(t, m, 1, "/b", "/c", false)
	mustActivate(t, m, 1)
	if err := m.Disable(1, "/b"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	resolution := mustResolve(t, m, "/a")
	if resolution.Result != impl.ResolutionTombstone || resolution.Target != "" || !resolution.Tombstone {
		t.Fatalf("tombstone resolution = %+v", resolution)
	}
	tombstones := m.Tombstones(1)
	if len(tombstones) != 1 || tombstones[0] != "/b" {
		t.Fatalf("tombstones = %+v", tombstones)
	}
}

func TestResolveInvalidPath(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	mustActivate(t, m, 1)
	if _, err := m.Resolve(""); !errors.Is(err, impl.ErrInvalidPath) {
		t.Fatalf("empty path error = %v, want ErrInvalidPath", err)
	}
	resolution := mustResolve(t, m, "/absent")
	if resolution.Result != impl.ResolutionNotFound || resolution.Target != "" {
		t.Fatalf("absent path resolution = %+v", resolution)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	mustAddMapping(t, m, 1, "/a", "/b", false)
	mustActivate(t, m, 1)
	mustCreateVersion(t, m, 2)
	mustAddMapping(t, m, 2, "/a", "/c", false)
	mustActivate(t, m, 2)
	snapshot, err := m.ExportSnapshot()
	if err != nil {
		t.Fatalf("ExportSnapshot failed: %v", err)
	}
	restored := impl.NewContentRedirectMigrator()
	if err := restored.RestoreSnapshot(snapshot); err != nil {
		t.Fatalf("RestoreSnapshot failed: %v", err)
	}
	if got := restored.ActiveVersion(); got != 2 {
		t.Fatalf("restored active version = %d, want 2", got)
	}
	if got := mustResolve(t, restored, "/a"); got.Target != "/c" || got.Hops != 1 {
		t.Fatalf("restored resolution = %+v", got)
	}
	oldRule, err := restored.Mapping(1, "/a")
	if err != nil || oldRule.Target != "/b" {
		t.Fatalf("restored old mapping = %+v, %v", oldRule, err)
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	m := impl.NewContentRedirectMigrator()
	mustCreateVersion(t, m, 1)
	mustAddMapping(t, m, 1, "/a", "/b", false)
	mustActivate(t, m, 1)
	bad := impl.RedirectSnapshot{
		Versions: []impl.RuleVersion{
			{Version: 1, State: impl.VersionStateActive, Rules: 1},
		},
		ActiveVersion: 99,
	}
	if err := m.RestoreSnapshot(bad); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
	if err := m.RestoreSnapshot(impl.RedirectSnapshot{}); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("empty snapshot error = %v, want ErrBadSnapshot", err)
	}
	if got := mustResolve(t, m, "/a"); got.Target != "/b" {
		t.Fatalf("resolution after rejected restore = %+v", got)
	}
}
