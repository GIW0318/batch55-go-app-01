package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-crm-03"
)

var crmBaseTime = time.Date(2026, 9, 14, 9, 30, 0, 0, time.UTC)

func newCrmTest(t *testing.T) *impl.CrmMembershipGeneration {
	t.Helper()
	store := impl.NewCrmMembershipGeneration()
	store.SetNow(crmBaseTime)
	return store
}

func mustUpsertCustomer(t *testing.T, store *impl.CrmMembershipGeneration, customerID string, tags []string, values map[string]string) int64 {
	t.Helper()
	watermark, err := store.UpsertCustomer(customerID, tags, values)
	if err != nil {
		t.Fatalf("UpsertCustomer(%q) failed: %v", customerID, err)
	}
	return watermark
}

func mustDraftRule(t *testing.T, store *impl.CrmMembershipGeneration, segmentID string, rule impl.SegmentRule) impl.SegmentRuleVersion {
	t.Helper()
	version, err := store.DraftRule(segmentID, rule)
	if err != nil {
		t.Fatalf("DraftRule(%q) failed: %v", segmentID, err)
	}
	return version
}

func mustPublishRule(t *testing.T, store *impl.CrmMembershipGeneration, segmentID string, version int) impl.SegmentRuleVersion {
	t.Helper()
	published, err := store.PublishRule(segmentID, version)
	if err != nil {
		t.Fatalf("PublishRule(%q,%d) failed: %v", segmentID, version, err)
	}
	return published
}

func mustSealedGeneration(t *testing.T, store *impl.CrmMembershipGeneration, segmentID string) impl.MembershipGeneration {
	t.Helper()
	generation, err := store.StartGeneration(segmentID)
	if err != nil {
		t.Fatalf("StartGeneration(%q) failed: %v", segmentID, err)
	}
	sealed, err := store.SealGeneration(generation.GenerationID)
	if err != nil {
		t.Fatalf("SealGeneration(%q) failed: %v", generation.GenerationID, err)
	}
	return sealed
}

func TestPublishRuleAssignsSequentialVersions(t *testing.T) {
	store := newCrmTest(t)
	draft, err := store.DraftRule("seg-1", impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}})
	if err != nil {
		t.Fatalf("DraftRule failed: %v", err)
	}
	if draft.Version != 1 || draft.State != impl.RuleStateDraft {
		t.Fatalf("draft = %+v, want version 1 in draft state", draft)
	}
	if _, err := store.StartGeneration("seg-1"); !errors.Is(err, impl.ErrRuleNotPublished) {
		t.Fatalf("StartGeneration on draft error = %v, want ErrRuleNotPublished", err)
	}
	published := mustPublishRule(t, store, "seg-1", 1)
	if published.State != impl.RuleStatePublished || published.Version != 1 {
		t.Fatalf("published = %+v, want version 1 published", published)
	}
	if _, err := store.PublishRule("seg-1", 1); !errors.Is(err, impl.ErrRuleState) {
		t.Fatalf("second publish error = %v, want ErrRuleState", err)
	}
	if _, err := store.DraftRule("", impl.SegmentRule{RuleID: "rule-b"}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("blank segment error = %v, want ErrInvalidRule", err)
	}
}

func TestUpsertCustomerAdvancesWatermark(t *testing.T) {
	store := newCrmTest(t)
	first := mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	second := mustUpsertCustomer(t, store, "cust-2", []string{"new"}, map[string]string{"tier": "silver"})
	if first <= 0 || second <= first {
		t.Fatalf("watermarks = %d then %d, want strictly increasing positive values", first, second)
	}
	if _, err := store.UpsertCustomer("  ", nil, nil); !errors.Is(err, impl.ErrInvalidCustomer) {
		t.Fatalf("blank customer error = %v, want ErrInvalidCustomer", err)
	}
}

func TestStartGenerationPinsRuleAndWatermark(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	latest := mustUpsertCustomer(t, store, "cust-2", []string{"vip"}, map[string]string{"tier": "gold"})
	rule := impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}}
	mustDraftRule(t, store, "seg-1", rule)
	mustPublishRule(t, store, "seg-1", 1)

	generation, err := store.StartGeneration("seg-1")
	if err != nil {
		t.Fatalf("StartGeneration failed: %v", err)
	}
	if generation.GenerationID == "" || generation.State != impl.GenerationBuilding {
		t.Fatalf("generation = %+v, want non-empty id in building state", generation)
	}
	if generation.RuleVersion != 1 || generation.SegmentID != "seg-1" {
		t.Fatalf("generation rule/segment = %d/%q, want 1/seg-1", generation.RuleVersion, generation.SegmentID)
	}
	if generation.AttributeWatermark != latest {
		t.Fatalf("watermark = %d, want pinned %d", generation.AttributeWatermark, latest)
	}
	if _, err := store.StartGeneration("seg-missing"); !errors.Is(err, impl.ErrRuleNotPublished) {
		t.Fatalf("unknown segment error = %v, want ErrRuleNotPublished", err)
	}
}

func TestGenerationUsesFullSnapshotMembership(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"region": "east", "tier": "gold"})
	mustUpsertCustomer(t, store, "cust-2", []string{"new"}, map[string]string{"region": "east"})
	mustUpsertCustomer(t, store, "cust-3", []string{"vip"}, map[string]string{"region": "west"})
	rule := impl.SegmentRule{
		RuleID:        "rule-east",
		IncludeTags:   []string{"vip"},
		RequiredAttrs: map[string]string{"region": "east"},
	}
	mustDraftRule(t, store, "seg-east", rule)
	mustPublishRule(t, store, "seg-east", 1)

	generation, err := store.StartGeneration("seg-east")
	if err != nil {
		t.Fatalf("StartGeneration failed: %v", err)
	}
	members, err := store.Members(generation.GenerationID)
	if err != nil {
		t.Fatalf("Members failed: %v", err)
	}
	if len(members) != 1 || members[0].CustomerID != "cust-1" {
		t.Fatalf("members = %+v, want only cust-1", members)
	}
	if members[0].RuleVersion != 1 || members[0].Values["tier"] != "gold" {
		t.Fatalf("member snapshot = %+v, want rule 1 and tier gold", members[0])
	}
}

func TestSealFreezesMembersAndCount(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	mustUpsertCustomer(t, store, "cust-2", []string{"vip"}, map[string]string{"tier": "silver"})
	rule := impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}}
	mustDraftRule(t, store, "seg-1", rule)
	mustPublishRule(t, store, "seg-1", 1)

	generation, err := store.StartGeneration("seg-1")
	if err != nil {
		t.Fatalf("StartGeneration failed: %v", err)
	}
	sealed, err := store.SealGeneration(generation.GenerationID)
	if err != nil {
		t.Fatalf("SealGeneration failed: %v", err)
	}
	if sealed.State != impl.GenerationSealed || sealed.MemberCount != 2 || len(sealed.Members) != 2 {
		t.Fatalf("sealed = %+v, want state sealed count 2 members 2", sealed)
	}
	if !sealed.SealedAt.Equal(crmBaseTime) {
		t.Fatalf("SealedAt = %v, want %v", sealed.SealedAt, crmBaseTime)
	}
	if _, err := store.SealGeneration(generation.GenerationID); !errors.Is(err, impl.ErrGenerationSealed) {
		t.Fatalf("second seal error = %v, want ErrGenerationSealed", err)
	}
}

func TestSealedGenerationIgnoresLaterCustomerChanges(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	rule := impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}}
	mustDraftRule(t, store, "seg-1", rule)
	mustPublishRule(t, store, "seg-1", 1)
	sealed := mustSealedGeneration(t, store, "seg-1")

	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "silver"})
	mustUpsertCustomer(t, store, "cust-4", []string{"vip"}, map[string]string{"tier": "gold"})
	members, err := store.Members(sealed.GenerationID)
	if err != nil {
		t.Fatalf("Members failed: %v", err)
	}
	if len(members) != 1 || members[0].Values["tier"] != "gold" {
		t.Fatalf("sealed members = %+v, want original cust-1 tier gold", members)
	}
	later := mustSealedGeneration(t, store, "seg-1")
	laterMembers, err := store.Members(later.GenerationID)
	if err != nil {
		t.Fatalf("later Members failed: %v", err)
	}
	if len(laterMembers) != 2 {
		t.Fatalf("later generation members = %d, want 2", len(laterMembers))
	}
}

func TestActivateEnforcesSingleActiveGeneration(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	rule := impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}}
	mustDraftRule(t, store, "seg-1", rule)
	mustPublishRule(t, store, "seg-1", 1)
	first := mustSealedGeneration(t, store, "seg-1")
	second := mustSealedGeneration(t, store, "seg-1")

	if _, err := store.Activate(first.GenerationID); err != nil {
		t.Fatalf("Activate(first) failed: %v", err)
	}
	active, ok := store.ActiveGeneration("seg-1")
	if !ok || active.GenerationID != first.GenerationID {
		t.Fatalf("active = %+v,%v want first %q", active, ok, first.GenerationID)
	}
	if _, err := store.Activate(second.GenerationID); err != nil {
		t.Fatalf("Activate(second) failed: %v", err)
	}
	active, ok = store.ActiveGeneration("seg-1")
	if !ok || active.GenerationID != second.GenerationID {
		t.Fatalf("active = %+v,%v want second %q", active, ok, second.GenerationID)
	}
	retired, _ := store.Generation(first.GenerationID)
	if retired.State != impl.GenerationArchived {
		t.Fatalf("previous active state = %q, want archived", retired.State)
	}
	building, err := store.StartGeneration("seg-1")
	if err != nil {
		t.Fatalf("StartGeneration failed: %v", err)
	}
	if _, err := store.Activate(building.GenerationID); !errors.Is(err, impl.ErrGenerationState) {
		t.Fatalf("Activate(building) error = %v, want ErrGenerationState", err)
	}
}

func TestArchiveSealedGeneration(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	rule := impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}}
	mustDraftRule(t, store, "seg-1", rule)
	mustPublishRule(t, store, "seg-1", 1)
	sealed := mustSealedGeneration(t, store, "seg-1")

	archived, err := store.Archive(sealed.GenerationID)
	if err != nil {
		t.Fatalf("Archive failed: %v", err)
	}
	if archived.State != impl.GenerationArchived || archived.MemberCount != 1 {
		t.Fatalf("archived = %+v, want archived with count 1", archived)
	}
	if _, ok := store.ActiveGeneration("seg-1"); ok {
		t.Fatalf("ActiveGeneration found an active generation after archiving the only sealed one")
	}
	if _, err := store.Archive(sealed.GenerationID); !errors.Is(err, impl.ErrGenerationState) {
		t.Fatalf("second archive error = %v, want ErrGenerationState", err)
	}
}

func TestDiffClassifiesEnteredExitedAndChanged(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	mustUpsertCustomer(t, store, "cust-2", []string{"vip"}, map[string]string{"tier": "gold"})
	mustUpsertCustomer(t, store, "cust-3", []string{"vip"}, map[string]string{"tier": "gold"})
	mustDraftRule(t, store, "seg-1", impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}})
	mustPublishRule(t, store, "seg-1", 1)
	first := mustSealedGeneration(t, store, "seg-1")

	mustUpsertCustomer(t, store, "cust-2", []string{"vip"}, map[string]string{"tier": "silver"})
	mustUpsertCustomer(t, store, "cust-3", []string{"new"}, map[string]string{"tier": "gold"})
	mustUpsertCustomer(t, store, "cust-4", []string{"vip"}, map[string]string{"tier": "gold"})
	mustDraftRule(t, store, "seg-1", impl.SegmentRule{RuleID: "rule-b", IncludeTags: []string{"vip"}})
	mustPublishRule(t, store, "seg-1", 2)
	second := mustSealedGeneration(t, store, "seg-1")

	diff, err := store.Diff(first.GenerationID, second.GenerationID)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}
	if len(diff.Entered) != 1 || diff.Entered[0] != "cust-4" {
		t.Fatalf("entered = %v, want [cust-4]", diff.Entered)
	}
	if len(diff.Exited) != 1 || diff.Exited[0].CustomerID != "cust-3" {
		t.Fatalf("exited = %+v, want only cust-3", diff.Exited)
	}
	if len(diff.Changed) != 1 || diff.Changed[0].CustomerID != "cust-2" || diff.Changed[0].Field != "tier" || diff.Changed[0].From != "gold" || diff.Changed[0].To != "silver" {
		t.Fatalf("changed = %+v, want cust-2 tier gold to silver", diff.Changed)
	}
}

func TestDiffExitCarriesRuleVersionAndExclusion(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip", "blocked"}, map[string]string{"tier": "gold"})
	mustDraftRule(t, store, "seg-1", impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}})
	mustPublishRule(t, store, "seg-1", 1)
	first := mustSealedGeneration(t, store, "seg-1")

	mustDraftRule(t, store, "seg-1", impl.SegmentRule{RuleID: "rule-b", IncludeTags: []string{"vip"}, ExcludeTags: []string{"blocked"}})
	mustPublishRule(t, store, "seg-1", 2)
	second := mustSealedGeneration(t, store, "seg-1")

	diff, err := store.Diff(first.GenerationID, second.GenerationID)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}
	if len(diff.Exited) != 1 {
		t.Fatalf("exited = %+v, want exactly one exit", diff.Exited)
	}
	exit := diff.Exited[0]
	if exit.CustomerID != "cust-1" || exit.RuleVersion != 2 || exit.ExcludedBy != "blocked" {
		t.Fatalf("exit = %+v, want cust-1 rule 2 excluded by blocked", exit)
	}
}

func TestDiffRejectsUnsealedAndMismatched(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	mustDraftRule(t, store, "seg-1", impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}})
	mustPublishRule(t, store, "seg-1", 1)
	building, err := store.StartGeneration("seg-1")
	if err != nil {
		t.Fatalf("StartGeneration failed: %v", err)
	}
	sealed := mustSealedGeneration(t, store, "seg-1")

	mustDraftRule(t, store, "seg-2", impl.SegmentRule{RuleID: "rule-c", IncludeTags: []string{"vip"}})
	mustPublishRule(t, store, "seg-2", 1)
	other := mustSealedGeneration(t, store, "seg-2")

	if _, err := store.Diff(building.GenerationID, sealed.GenerationID); !errors.Is(err, impl.ErrGenerationNotSealed) {
		t.Fatalf("diff building error = %v, want ErrGenerationNotSealed", err)
	}
	if _, err := store.Diff(sealed.GenerationID, other.GenerationID); !errors.Is(err, impl.ErrSegmentMismatch) {
		t.Fatalf("diff segment mismatch error = %v, want ErrSegmentMismatch", err)
	}
	if _, err := store.Diff("missing-generation", sealed.GenerationID); !errors.Is(err, impl.ErrGenerationNotFound) {
		t.Fatalf("diff missing error = %v, want ErrGenerationNotFound", err)
	}
}

func TestDiffDoesNotReportAttributeChangeAsExit(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	mustDraftRule(t, store, "seg-1", impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}})
	mustPublishRule(t, store, "seg-1", 1)
	first := mustSealedGeneration(t, store, "seg-1")

	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "silver"})
	second := mustSealedGeneration(t, store, "seg-1")

	diff, err := store.Diff(first.GenerationID, second.GenerationID)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}
	if len(diff.Exited) != 0 || len(diff.Entered) != 0 {
		t.Fatalf("diff = %+v, want no exits and no entries", diff)
	}
	if len(diff.Changed) != 1 || diff.Changed[0].CustomerID != "cust-1" {
		t.Fatalf("changed = %+v, want cust-1 attribute change", diff.Changed)
	}
}

func TestMembersReturnsIndependentCopy(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	mustDraftRule(t, store, "seg-1", impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}})
	mustPublishRule(t, store, "seg-1", 1)
	sealed := mustSealedGeneration(t, store, "seg-1")

	members, err := store.Members(sealed.GenerationID)
	if err != nil {
		t.Fatalf("Members failed: %v", err)
	}
	if len(members) != 1 {
		t.Fatalf("members = %d, want 1", len(members))
	}
	members[0].Values["tier"] = "mutated"
	members[0].Tags[0] = "mutated"
	again, err := store.Members(sealed.GenerationID)
	if err != nil {
		t.Fatalf("second Members failed: %v", err)
	}
	if again[0].Values["tier"] != "gold" || again[0].Tags[0] != "vip" {
		t.Fatalf("stored member changed through copy: %+v", again[0])
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	mustDraftRule(t, store, "seg-1", impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}})
	mustPublishRule(t, store, "seg-1", 1)
	first := mustSealedGeneration(t, store, "seg-1")
	if _, err := store.Activate(first.GenerationID); err != nil {
		t.Fatalf("Activate failed: %v", err)
	}
	mustUpsertCustomer(t, store, "cust-2", []string{"vip"}, map[string]string{"tier": "silver"})
	mustDraftRule(t, store, "seg-1", impl.SegmentRule{RuleID: "rule-b", IncludeTags: []string{"vip"}})
	mustPublishRule(t, store, "seg-1", 2)
	second := mustSealedGeneration(t, store, "seg-1")

	payload, err := store.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCrmTest(t)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	rule, ok := restored.RuleVersion("seg-1", 2)
	if !ok || rule.State != impl.RuleStatePublished || rule.Rule.RuleID != "rule-b" {
		t.Fatalf("restored rule = %+v,%v want published rule-b", rule, ok)
	}
	active, ok := restored.ActiveGeneration("seg-1")
	if !ok || active.GenerationID != first.GenerationID {
		t.Fatalf("restored active = %+v,%v want %q", active, ok, first.GenerationID)
	}
	members, err := restored.Members(second.GenerationID)
	if err != nil || len(members) != 2 {
		t.Fatalf("restored second members = %d,%v want 2", len(members), err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	store := newCrmTest(t)
	mustUpsertCustomer(t, store, "cust-1", []string{"vip"}, map[string]string{"tier": "gold"})
	mustDraftRule(t, store, "seg-1", impl.SegmentRule{RuleID: "rule-a", IncludeTags: []string{"vip"}})
	mustPublishRule(t, store, "seg-1", 1)

	if err := store.Restore([]byte("not-a-membership-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore malformed error = %v, want ErrBadSnapshot", err)
	}
	rule, ok := store.RuleVersion("seg-1", 1)
	if !ok || rule.State != impl.RuleStatePublished {
		t.Fatalf("store damaged by failed restore: rule = %+v,%v", rule, ok)
	}
}
