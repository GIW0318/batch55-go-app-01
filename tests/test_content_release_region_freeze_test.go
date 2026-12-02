package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-content-08"
)

var releaseBase = time.Date(2026, 6, 3, 9, 0, 0, 0, time.UTC)

func newReleaseFreeze(t *testing.T) *impl.ContentReleaseRegionFreeze {
	t.Helper()
	return impl.NewContentReleaseRegionFreeze(impl.ReleaseConfig{MaxRegionsPerRelease: 8})
}

func mustRegisterDeclaration(t *testing.T, c *impl.ContentReleaseRegionFreeze, id string, version int, from, until time.Time) {
	t.Helper()
	err := c.RegisterDeclaration(impl.Declaration{
		DeclarationID: id,
		Version:       version,
		ValidFrom:     from,
		ValidUntil:    until,
	})
	if err != nil {
		t.Fatalf("RegisterDeclaration(%q, %d) error: %v", id, version, err)
	}
}

func mustDraft(t *testing.T, c *impl.ContentReleaseRegionFreeze, contentID string, regions []impl.RegionSpec) impl.ReleaseDraft {
	t.Helper()
	draft, err := c.CreateReleaseDraft(contentID, regions)
	if err != nil {
		t.Fatalf("CreateReleaseDraft(%q) error: %v", contentID, err)
	}
	return draft
}

func mustFreezeRelease(t *testing.T, c *impl.ContentReleaseRegionFreeze, contentID, releaseID string) impl.ReleaseRegionSet {
	t.Helper()
	set, err := c.FreezeRelease(contentID, releaseID)
	if err != nil {
		t.Fatalf("FreezeRelease(%q, %q) error: %v", contentID, releaseID, err)
	}
	return set
}

func referenceByRegion(refs []impl.DeclarationReference, region string) (impl.DeclarationReference, bool) {
	for _, ref := range refs {
		if ref.Region == region {
			return ref, true
		}
	}
	return impl.DeclarationReference{}, false
}

func TestFreezePinsDeclarationVersionsAndGrantsLicenses(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-travel", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustRegisterDeclaration(t, c, "decl-legal", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustRegisterDeclaration(t, c, "decl-legal", 2, releaseBase.Add(-12*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{
		{Region: "cn", DeclarationID: "decl-travel"},
		{Region: "eu", DeclarationID: "decl-legal"},
	})

	set := mustFreezeRelease(t, c, "post-1", "rel-1")
	if set.State != impl.ReleaseStateFrozen {
		t.Fatalf("frozen set state = %q, want %q", set.State, impl.ReleaseStateFrozen)
	}
	if !set.FrozenAt.Equal(releaseBase) {
		t.Fatalf("frozen at = %v, want %v", set.FrozenAt, releaseBase)
	}
	if len(set.Regions) != 2 {
		t.Fatalf("frozen region count = %d, want 2", len(set.Regions))
	}
	cn, ok := referenceByRegion(set.Regions, "cn")
	if !ok || cn.Version != 1 {
		t.Fatalf("cn reference = %+v ok=%v, want version 1", cn, ok)
	}
	eu, ok := referenceByRegion(set.Regions, "eu")
	if !ok || eu.Version != 2 {
		t.Fatalf("eu reference = %+v ok=%v, want version 2", eu, ok)
	}

	licenses := c.Licenses("post-1")
	if len(licenses) != 2 {
		t.Fatalf("license count = %d, want 2", len(licenses))
	}
	for _, license := range licenses {
		if license.State != impl.LicenseStateValid {
			t.Fatalf("license %+v state = %q, want %q", license, license.State, impl.LicenseStateValid)
		}
		if !license.GrantedAt.Equal(releaseBase) {
			t.Fatalf("license granted at %v, want %v", license.GrantedAt, releaseBase)
		}
	}
	if license, ok := c.License("post-1", "eu"); !ok || license.DeclarationVersion != 2 {
		t.Fatalf("eu license = %+v ok=%v, want pinned version 2", license, ok)
	}
}

func TestFreezeRejectsMissingDeclarationAtomically(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-a", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{
		{Region: "cn", DeclarationID: "decl-a"},
		{Region: "us", DeclarationID: "decl-missing"},
	})

	if _, err := c.FreezeRelease("post-1", "rel-1"); !errors.Is(err, impl.ErrReleaseRejected) {
		t.Fatalf("FreezeRelease with missing declaration error = %v, want %v", err, impl.ErrReleaseRejected)
	}
	if _, ok := c.ReleaseSet("post-1"); ok {
		t.Fatalf("frozen set was stored despite whole release rejection")
	}
	if licenses := c.Licenses("post-1"); len(licenses) != 0 {
		t.Fatalf("partial licenses after rejection = %+v, want none", licenses)
	}

	mustRegisterDeclaration(t, c, "decl-missing", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	set := mustFreezeRelease(t, c, "post-1", "rel-1")
	if len(set.Regions) != 2 || len(c.Licenses("post-1")) != 2 {
		t.Fatalf("retry after registering declaration produced %d regions and %d licenses, want 2 and 2", len(set.Regions), len(c.Licenses("post-1")))
	}
}

func TestFreezePicksLatestVersionValidAtReleaseTime(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-a", 1, releaseBase.Add(-48*time.Hour), releaseBase.Add(48*time.Hour))
	mustRegisterDeclaration(t, c, "decl-a", 2, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustRegisterDeclaration(t, c, "decl-a", 3, releaseBase.Add(time.Hour), releaseBase.Add(2*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{{Region: "cn", DeclarationID: "decl-a"}})

	set := mustFreezeRelease(t, c, "post-1", "rel-1")
	ref, ok := referenceByRegion(set.Regions, "cn")
	if !ok || ref.Version != 2 {
		t.Fatalf("pinned reference = %+v ok=%v, want version 2", ref, ok)
	}
	if license, ok := c.License("post-1", "cn"); !ok || license.DeclarationVersion != 2 {
		t.Fatalf("license = %+v ok=%v, want pinned version 2", license, ok)
	}
}

func TestDirectRegionOpeningIsRejected(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-a", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{{Region: "cn", DeclarationID: "decl-a"}})
	mustFreezeRelease(t, c, "post-1", "rel-1")

	if _, err := c.AddRegion("post-1", "us", "decl-a"); !errors.Is(err, impl.ErrRetroRequired) {
		t.Fatalf("AddRegion error = %v, want %v", err, impl.ErrRetroRequired)
	}
	if licenses := c.Licenses("post-1"); len(licenses) != 1 {
		t.Fatalf("license count after direct opening = %d, want 1", len(licenses))
	}
	set, _ := c.ReleaseSet("post-1")
	if len(set.Regions) != 1 {
		t.Fatalf("frozen region count after direct opening = %d, want 1", len(set.Regions))
	}
}

func TestRetroAssessmentUsesPinnedVersionNotLatest(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-shared", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{{Region: "cn", DeclarationID: "decl-shared"}})
	mustFreezeRelease(t, c, "post-1", "rel-1")

	mustRegisterDeclaration(t, c, "decl-shared", 2, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	c.SetNow(releaseBase.Add(2 * time.Minute))
	result, err := c.SubmitRetroAssessment("post-1", "jp", "decl-shared", "req-pin")
	if err != nil {
		t.Fatalf("SubmitRetroAssessment error: %v", err)
	}
	if result.State != impl.RetroStatePassed || result.License == nil {
		t.Fatalf("retro result = %+v, want passed with a license", result)
	}
	if result.License.DeclarationVersion != 1 {
		t.Fatalf("new region pinned version = %d, want snapshot version 1", result.License.DeclarationVersion)
	}
	set, _ := c.ReleaseSet("post-1")
	ref, ok := referenceByRegion(set.Regions, "jp")
	if !ok || ref.Version != 1 {
		t.Fatalf("jp reference = %+v ok=%v, want pinned version 1", ref, ok)
	}
	if licenses := c.Licenses("post-1"); len(licenses) != 2 {
		t.Fatalf("license count = %d, want 2", len(licenses))
	}
}

func TestRetroAssessmentLeavesPublishedRegionsUntouched(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-a", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustRegisterDeclaration(t, c, "decl-b", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{
		{Region: "cn", DeclarationID: "decl-a"},
		{Region: "eu", DeclarationID: "decl-b"},
	})
	mustFreezeRelease(t, c, "post-1", "rel-1")
	before := c.Licenses("post-1")
	if len(before) != 2 {
		t.Fatalf("precondition license count = %d, want 2", len(before))
	}
	c.SetNow(releaseBase.Add(3 * time.Minute))
	if _, err := c.SubmitRetroAssessment("post-1", "jp", "decl-a", "req-add"); err != nil {
		t.Fatalf("SubmitRetroAssessment error: %v", err)
	}

	after := c.Licenses("post-1")
	if len(after) != 3 {
		t.Fatalf("license count after retro = %d, want 3", len(after))
	}
	for _, old := range before {
		var found *impl.RegionLicense
		for i := range after {
			candidate := after[i]
			if candidate.Region == old.Region {
				found = &candidate
				break
			}
		}
		if found == nil {
			t.Fatalf("published region %q disappeared after retro assessment", old.Region)
		}
		if found.DeclarationVersion != old.DeclarationVersion || !found.GrantedAt.Equal(old.GrantedAt) {
			t.Fatalf("published license changed: before %+v after %+v", old, *found)
		}
	}
}

func TestRetroAssessmentRejectsUnknownDeclaration(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-a", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{{Region: "cn", DeclarationID: "decl-a"}})
	mustFreezeRelease(t, c, "post-1", "rel-1")

	if _, err := c.SubmitRetroAssessment("post-1", "us", "decl-other", "req-1"); !errors.Is(err, impl.ErrDeclarationNotPinned) {
		t.Fatalf("retro with unpinned declaration error = %v, want %v", err, impl.ErrDeclarationNotPinned)
	}
	if _, err := c.SubmitRetroAssessment("post-1", "us", "decl-a", ""); !errors.Is(err, impl.ErrInvalidRequestKey) {
		t.Fatalf("retro with empty request key error = %v, want %v", err, impl.ErrInvalidRequestKey)
	}
	if licenses := c.Licenses("post-1"); len(licenses) != 1 {
		t.Fatalf("license count after rejected retro = %d, want 1", len(licenses))
	}
	set, _ := c.ReleaseSet("post-1")
	if len(set.Regions) != 1 {
		t.Fatalf("frozen region count after rejected retro = %d, want 1", len(set.Regions))
	}
}

func TestRetroAssessmentIsIdempotentPerRequestKey(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-a", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{{Region: "cn", DeclarationID: "decl-a"}})
	mustFreezeRelease(t, c, "post-1", "rel-1")

	first, err := c.SubmitRetroAssessment("post-1", "jp", "decl-a", "same-key")
	if err != nil {
		t.Fatalf("first retro error: %v", err)
	}
	second, err := c.SubmitRetroAssessment("post-1", "jp", "decl-a", "same-key")
	if err != nil {
		t.Fatalf("second retro with same key error: %v", err)
	}
	if first.State != impl.RetroStatePassed || second.State != impl.RetroStatePassed {
		t.Fatalf("retro states = %q/%q, want passed/passed", first.State, second.State)
	}
	if first.License == nil || second.License == nil || first.License.DeclarationVersion != second.License.DeclarationVersion {
		t.Fatalf("retro licenses differ: %+v vs %+v", first.License, second.License)
	}
	if licenses := c.Licenses("post-1"); len(licenses) != 2 {
		t.Fatalf("license count after idempotent retro = %d, want 2", len(licenses))
	}
	if _, err := c.SubmitRetroAssessment("post-1", "jp", "decl-a", "other-key"); !errors.Is(err, impl.ErrRegionAlreadyLicensed) {
		t.Fatalf("retro with different key error = %v, want %v", err, impl.ErrRegionAlreadyLicensed)
	}
}

func TestRemoveRegionRevokesOnlyThatLicense(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-a", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustRegisterDeclaration(t, c, "decl-b", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{
		{Region: "cn", DeclarationID: "decl-a"},
		{Region: "eu", DeclarationID: "decl-b"},
	})
	mustFreezeRelease(t, c, "post-1", "rel-1")

	result, err := c.RemoveRegion("post-1", "cn")
	if err != nil {
		t.Fatalf("RemoveRegion error: %v", err)
	}
	if result.License.State != impl.LicenseStateRevoked {
		t.Fatalf("removed license state = %q, want %q", result.License.State, impl.LicenseStateRevoked)
	}
	if !result.RemovedAt.Equal(releaseBase) {
		t.Fatalf("removed at = %v, want %v", result.RemovedAt, releaseBase)
	}
	if _, ok := c.License("post-1", "cn"); ok {
		t.Fatalf("removed region still has an active license")
	}
	if _, ok := c.License("post-1", "eu"); !ok {
		t.Fatalf("untouched region lost its license")
	}
	if licenses := c.Licenses("post-1"); len(licenses) != 1 {
		t.Fatalf("active license count = %d, want 1", len(licenses))
	}
}

func TestNewDeclarationVersionDoesNotRewritePinnedReferences(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-a", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{{Region: "cn", DeclarationID: "decl-a"}})
	mustFreezeRelease(t, c, "post-1", "rel-1")

	c.SetNow(releaseBase.Add(time.Hour))
	mustRegisterDeclaration(t, c, "decl-a", 2, releaseBase.Add(-24*time.Hour), releaseBase.Add(48*time.Hour))

	set, ok := c.ReleaseSet("post-1")
	if !ok {
		t.Fatalf("frozen set disappeared after new declaration version")
	}
	ref, _ := referenceByRegion(set.Regions, "cn")
	if ref.Version != 1 {
		t.Fatalf("pinned reference version = %d, want 1 after new declaration version", ref.Version)
	}
	if license, ok := c.License("post-1", "cn"); !ok || license.DeclarationVersion != 1 {
		t.Fatalf("license = %+v ok=%v, want pinned version 1", license, ok)
	}
	if decl, ok := c.Declaration("decl-a", 2); !ok || decl.Version != 2 {
		t.Fatalf("new declaration version missing from registry: %+v ok=%v", decl, ok)
	}
}

func TestDeclarationInvalidationFollowsDirectReferencesOnly(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-shared", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustRegisterDeclaration(t, c, "decl-other", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-a", []impl.RegionSpec{{Region: "cn", DeclarationID: "decl-shared"}})
	mustFreezeRelease(t, c, "post-a", "rel-a")
	mustDraft(t, c, "post-b", []impl.RegionSpec{{Region: "us", DeclarationID: "decl-other"}})
	mustFreezeRelease(t, c, "post-b", "rel-b")

	report, err := c.InvalidateDeclaration("decl-shared", 1)
	if err != nil {
		t.Fatalf("InvalidateDeclaration error: %v", err)
	}
	if len(report.Entries) != 1 {
		t.Fatalf("impact entry count = %d, want 1", len(report.Entries))
	}
	if report.Entries[0].ContentID != "post-a" || report.Entries[0].Region != "cn" {
		t.Fatalf("impact entry = %+v, want post-a/cn", report.Entries[0])
	}
	if _, ok := c.License("post-a", "cn"); ok {
		t.Fatalf("directly referencing region still has an active license")
	}
	if _, ok := c.License("post-b", "us"); !ok {
		t.Fatalf("unrelated content region lost its license")
	}
	if entries := c.ImpactList(report.EventID); len(entries) != 1 {
		t.Fatalf("impact list length = %d, want 1", len(entries))
	}
}

func TestDeclarationInvalidationRegistersEveryImpactedRegion(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-shared", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-a", []impl.RegionSpec{
		{Region: "cn", DeclarationID: "decl-shared"},
		{Region: "jp", DeclarationID: "decl-shared"},
	})
	mustFreezeRelease(t, c, "post-a", "rel-a")

	report, err := c.InvalidateDeclaration("decl-shared", 1)
	if err != nil {
		t.Fatalf("InvalidateDeclaration error: %v", err)
	}
	if len(report.Entries) != 2 {
		t.Fatalf("impact entry count = %d, want 2", len(report.Entries))
	}
	regions := map[string]bool{}
	for _, entry := range report.Entries {
		regions[entry.Region] = true
		if entry.ContentID != "post-a" || entry.DeclarationID != "decl-shared" || entry.Version != 1 {
			t.Fatalf("impact entry = %+v, want post-a with decl-shared version 1", entry)
		}
	}
	if !regions["cn"] || !regions["jp"] {
		t.Fatalf("impact regions = %v, want cn and jp", regions)
	}
	repeat, err := c.InvalidateDeclaration("decl-shared", 1)
	if err != nil {
		t.Fatalf("repeated InvalidateDeclaration error: %v", err)
	}
	if len(repeat.Entries) != 2 {
		t.Fatalf("repeated impact entry count = %d, want 2 without duplicates", len(repeat.Entries))
	}
	if entries := c.ImpactList(report.EventID); len(entries) != 2 {
		t.Fatalf("impact list length after repeat = %d, want 2", len(entries))
	}
}

func TestSnapshotRestoreKeepsFrozenSetLicensesAndImpact(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-a", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustRegisterDeclaration(t, c, "decl-b", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-a", []impl.RegionSpec{
		{Region: "cn", DeclarationID: "decl-a"},
		{Region: "eu", DeclarationID: "decl-b"},
	})
	mustFreezeRelease(t, c, "post-a", "rel-a")
	mustDraft(t, c, "post-b", []impl.RegionSpec{{Region: "us", DeclarationID: "decl-b"}})
	mustFreezeRelease(t, c, "post-b", "rel-b")
	if _, err := c.SubmitRetroAssessment("post-a", "jp", "decl-a", "req-snap"); err != nil {
		t.Fatalf("SubmitRetroAssessment error: %v", err)
	}
	if _, err := c.RemoveRegion("post-a", "eu"); err != nil {
		t.Fatalf("RemoveRegion error: %v", err)
	}
	report, err := c.InvalidateDeclaration("decl-b", 1)
	if err != nil {
		t.Fatalf("InvalidateDeclaration error: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}

	restored := newReleaseFreeze(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	if _, ok := restored.License("post-a", "cn"); !ok {
		t.Fatalf("restored post-a/cn license missing")
	}
	if _, ok := restored.License("post-a", "jp"); !ok {
		t.Fatalf("restored post-a/jp license missing")
	}
	if _, ok := restored.License("post-a", "eu"); ok {
		t.Fatalf("restored removed region has an active license")
	}
	if _, ok := restored.License("post-b", "us"); ok {
		t.Fatalf("restored invalidated region has an active license")
	}
	if licenses := restored.Licenses("post-a"); len(licenses) != 2 {
		t.Fatalf("restored active license count = %d, want 2", len(licenses))
	}
	set, ok := restored.ReleaseSet("post-a")
	if !ok || len(set.Regions) != 3 {
		t.Fatalf("restored frozen set = %+v ok=%v, want 3 regions", set, ok)
	}
	if entries := restored.ImpactList(report.EventID); len(entries) != 1 {
		t.Fatalf("restored impact list length = %d, want 1", len(entries))
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-a", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{{Region: "cn", DeclarationID: "decl-a"}})
	mustFreezeRelease(t, c, "post-1", "rel-1")

	if err := c.Restore([]byte("not-a-release-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore corrupt error = %v, want %v", err, impl.ErrBadSnapshot)
	}
	if _, ok := c.ReleaseSet("post-1"); !ok {
		t.Fatalf("frozen set disappeared after rejected restore")
	}
	if _, ok := c.License("post-1", "cn"); !ok {
		t.Fatalf("license disappeared after rejected restore")
	}
}

func TestConcurrentRetroAssessmentGrantsSingleLicense(t *testing.T) {
	c := newReleaseFreeze(t)
	c.SetNow(releaseBase)
	mustRegisterDeclaration(t, c, "decl-a", 1, releaseBase.Add(-24*time.Hour), releaseBase.Add(24*time.Hour))
	mustDraft(t, c, "post-1", []impl.RegionSpec{{Region: "cn", DeclarationID: "decl-a"}})
	mustFreezeRelease(t, c, "post-1", "rel-1")

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	passed := 0
	already := 0
	other := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := c.SubmitRetroAssessment("post-1", "jp", "decl-a", fmt.Sprintf("key-%d", n))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				passed++
			case errors.Is(err, impl.ErrRegionAlreadyLicensed):
				already++
			default:
				other++
			}
		}(i)
	}
	wg.Wait()

	if passed != 1 || already != workers-1 || other != 0 {
		t.Fatalf("concurrent retro outcomes: passed=%d already=%d other=%d, want 1/%d/0", passed, already, other, workers-1)
	}
	if licenses := c.Licenses("post-1"); len(licenses) != 2 {
		t.Fatalf("license count after concurrent retro = %d, want 2", len(licenses))
	}
	set, _ := c.ReleaseSet("post-1")
	if len(set.Regions) != 2 {
		t.Fatalf("frozen region count after concurrent retro = %d, want 2", len(set.Regions))
	}
}
