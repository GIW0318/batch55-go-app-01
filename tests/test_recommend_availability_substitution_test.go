package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-recommend-08"
)

func mustNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func findSlotResult(results []impl.SlotResult, id string) (impl.SlotResult, bool) {
	for _, result := range results {
		if result.SlotID == id {
			return result, true
		}
	}
	return impl.SlotResult{}, false
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func setupUnavailableSlot(t *testing.T) *impl.RecommendAvailabilitySubstitution {
	t.Helper()
	svc := impl.NewRecommendAvailabilitySubstitution()
	_, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.AddSlot("req-1", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.AddCandidate("req-1", "g1", "o2", "phones"))
	mustNoError(t, svc.AddCandidate("req-1", "g1", "o3", "phones"))
	mustNoError(t, svc.SetAvailability("req-1", "o1", false))
	return svc
}

func TestCreateRequestReturnsSnapshotVersion(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	version, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	if version != 1 {
		t.Fatalf("snapshot version = %d, want 1", version)
	}
	_, err = svc.CreateRequest("req-1")
	if !errors.Is(err, impl.ErrRequestExists) {
		t.Fatalf("duplicate request error = %v, want ErrRequestExists", err)
	}
}

func TestAddSlotRecordsSelectedObject(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	_, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.AddSlot("req-1", "s1", "g1", "phones", "o1"))
	results := svc.Results("req-1")
	if len(results) != 1 {
		t.Fatalf("slot result count = %d, want 1", len(results))
	}
	if results[0].SlotID != "s1" || results[0].ObjectID != "o1" || results[0].Status != impl.SlotSelected {
		t.Fatalf("slot result = %+v, want selected s1/o1", results[0])
	}
}

func TestAddCandidatePreservesGroupOrder(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	_, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.AddSlot("req-1", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.AddCandidate("req-1", "g1", "o2", "phones"))
	mustNoError(t, svc.AddCandidate("req-1", "g1", "o3", "phones"))
	candidates := svc.Candidates("req-1", "g1")
	if len(candidates) != 2 {
		t.Fatalf("candidate count = %d, want 2", len(candidates))
	}
	if candidates[0].ObjectID != "o2" || candidates[1].ObjectID != "o3" {
		t.Fatalf("candidate order = %q,%q, want o2,o3", candidates[0].ObjectID, candidates[1].ObjectID)
	}
}

func TestCheckAvailabilityMarksUnavailableSlot(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	_, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.AddSlot("req-1", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.SetAvailability("req-1", "o1", false))
	results, err := svc.CheckAvailability("req-1")
	mustNoError(t, err)
	if len(results) != 1 {
		t.Fatalf("availability result count = %d, want 1", len(results))
	}
	if results[0].Available {
		t.Fatal("unavailable object reported as available")
	}
	if results[0].Status != impl.SlotUnavailable {
		t.Fatalf("slot status = %q, want %q", results[0].Status, impl.SlotUnavailable)
	}
}

func TestCheckAvailabilityMarksAvailableSlot(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	_, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.AddSlot("req-1", "s1", "g1", "phones", "o1"))
	results, err := svc.CheckAvailability("req-1")
	mustNoError(t, err)
	if len(results) != 1 || !results[0].Available {
		t.Fatalf("availability results = %+v, want one available slot", results)
	}
	if results[0].Status != impl.SlotAvailable {
		t.Fatalf("slot status = %q, want %q", results[0].Status, impl.SlotAvailable)
	}
}

func TestSubstituteOnceUsesNextCandidate(t *testing.T) {
	svc := setupUnavailableSlot(t)
	_, err := svc.CheckAvailability("req-1")
	mustNoError(t, err)
	outcome, err := svc.SubstituteOnce("req-1", "s1")
	mustNoError(t, err)
	if outcome.Status != impl.SlotSubstituted {
		t.Fatalf("substitution status = %q, want %q", outcome.Status, impl.SlotSubstituted)
	}
	if outcome.OriginalObject != "o1" || outcome.SubstituteObject != "o2" {
		t.Fatalf("substitution objects = %q -> %q, want o1 -> o2", outcome.OriginalObject, outcome.SubstituteObject)
	}
	result, ok := findSlotResult(svc.Results("req-1"), "s1")
	if !ok {
		t.Fatal("slot s1 missing")
	}
	if result.Status != impl.SlotSubstituted || result.ObjectID != "o2" || result.SubstitutionCount != 1 {
		t.Fatalf("slot after substitution = %+v, want substituted o2 with count 1", result)
	}
}

func TestSubstitutionRecordCapturesSnapshotVersion(t *testing.T) {
	svc := setupUnavailableSlot(t)
	_, err := svc.CheckAvailability("req-1")
	mustNoError(t, err)
	outcome, err := svc.SubstituteOnce("req-1", "s1")
	mustNoError(t, err)
	records := svc.RecordSubstitution("req-1")
	if len(records) != 1 {
		t.Fatalf("substitution record count = %d, want 1", len(records))
	}
	record := records[0]
	if record.SlotID != "s1" || record.OriginalObject != "o1" || record.SubstituteObject != "o2" {
		t.Fatalf("record = %+v, want s1 o1 -> o2", record)
	}
	if record.Reason == "" {
		t.Fatal("substitution record reason is empty")
	}
	if record.SnapshotVersion != 1 || outcome.SnapshotVersion != 1 {
		t.Fatalf("record/outcome snapshot version = %d/%d, want 1/1", record.SnapshotVersion, outcome.SnapshotVersion)
	}
}

func TestSubstituteOnceOnlyAllowedOnce(t *testing.T) {
	svc := setupUnavailableSlot(t)
	_, err := svc.CheckAvailability("req-1")
	mustNoError(t, err)
	_, err = svc.SubstituteOnce("req-1", "s1")
	mustNoError(t, err)
	_, err = svc.SubstituteOnce("req-1", "s1")
	if !errors.Is(err, impl.ErrAlreadySubstituted) {
		t.Fatalf("second substitution error = %v, want ErrAlreadySubstituted", err)
	}
	if records := svc.RecordSubstitution("req-1"); len(records) != 1 {
		t.Fatalf("record count after rejected second substitution = %d, want 1", len(records))
	}
}

func TestSubstituteOnceRejectsAvailableSlot(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	_, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.AddSlot("req-1", "s1", "g1", "phones", "o1"))
	_, err = svc.CheckAvailability("req-1")
	mustNoError(t, err)
	_, err = svc.SubstituteOnce("req-1", "s1")
	if !errors.Is(err, impl.ErrSlotNotUnavailable) {
		t.Fatalf("substitution on available slot error = %v, want ErrSlotNotUnavailable", err)
	}
}

func TestSubstituteWithoutCandidateLeavesPlaceholder(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	_, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.AddSlot("req-1", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.SetAvailability("req-1", "o1", false))
	_, err = svc.CheckAvailability("req-1")
	mustNoError(t, err)
	outcome, err := svc.SubstituteOnce("req-1", "s1")
	mustNoError(t, err)
	if outcome.Status != impl.SlotPlaceholder {
		t.Fatalf("outcome status = %q, want %q", outcome.Status, impl.SlotPlaceholder)
	}
	if outcome.Reason == "" {
		t.Fatal("placeholder outcome reason is empty")
	}
	result, ok := findSlotResult(svc.Results("req-1"), "s1")
	if !ok {
		t.Fatal("slot s1 missing")
	}
	if result.Status != impl.SlotPlaceholder || result.PlaceholderReason == "" {
		t.Fatalf("slot result = %+v, want placeholder with reason", result)
	}
	if records := svc.RecordSubstitution("req-1"); len(records) != 0 {
		t.Fatalf("substitution records for placeholder = %d, want 0", len(records))
	}
}

func TestRevalidateDemotesCategoryOverflow(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	_, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.AddSlot("req-1", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.AddSlot("req-1", "s2", "g2", "phones", "o2"))
	_, err = svc.CheckAvailability("req-1")
	mustNoError(t, err)
	report, err := svc.Revalidate("req-1", map[string]int{"phones": 1})
	mustNoError(t, err)
	if !containsString(report.Demoted, "s2") {
		t.Fatalf("demoted slots = %v, want s2", report.Demoted)
	}
	if report.Reasons["s2"] != "category_limit" {
		t.Fatalf("s2 demotion reason = %q, want category_limit", report.Reasons["s2"])
	}
	result, ok := findSlotResult(svc.Results("req-1"), "s2")
	if !ok {
		t.Fatal("slot s2 missing")
	}
	if result.Status != impl.SlotPlaceholder || result.PlaceholderReason != "category_limit" {
		t.Fatalf("s2 result = %+v, want placeholder category_limit", result)
	}
}

func TestRevalidateDemotesDuplicateObjectAcrossSlots(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	_, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.AddSlot("req-1", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.AddSlot("req-1", "s2", "g2", "phones", "o1"))
	_, err = svc.CheckAvailability("req-1")
	mustNoError(t, err)
	report, err := svc.Revalidate("req-1", map[string]int{"phones": 2})
	mustNoError(t, err)
	if !containsString(report.Demoted, "s2") {
		t.Fatalf("demoted slots = %v, want s2", report.Demoted)
	}
	if report.Reasons["s2"] != "duplicate_object" {
		t.Fatalf("s2 demotion reason = %q, want duplicate_object", report.Reasons["s2"])
	}
	result, ok := findSlotResult(svc.Results("req-1"), "s2")
	if !ok {
		t.Fatal("slot s2 missing")
	}
	if result.Status != impl.SlotPlaceholder || result.PlaceholderReason != "duplicate_object" {
		t.Fatalf("s2 result = %+v, want placeholder duplicate_object", result)
	}
}

func TestPublishCountsOnlyNonPlaceholderExposure(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	_, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.AddSlot("req-1", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.AddSlot("req-1", "s2", "g2", "phones", "o2"))
	_, err = svc.CheckAvailability("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.Placeholder("req-1", "s2", "manual_hold"))
	published, err := svc.Publish("req-1")
	mustNoError(t, err)
	if len(published.Items) != 2 {
		t.Fatalf("published item count = %d, want 2", len(published.Items))
	}
	if published.ExposureBudget != 1 {
		t.Fatalf("exposure budget = %d, want 1 because placeholder does not count", published.ExposureBudget)
	}
	var placeholder *impl.PublishedItem
	for i := range published.Items {
		if published.Items[i].SlotID == "s2" {
			placeholder = &published.Items[i]
		}
	}
	if placeholder == nil {
		t.Fatal("placeholder slot s2 missing from published list")
	}
	if !placeholder.Placeholder || placeholder.Reason != "manual_hold" {
		t.Fatalf("published placeholder = %+v, want placeholder with manual_hold", *placeholder)
	}
}

func TestPublishBeforeAvailabilityCheckRejected(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	_, err := svc.CreateRequest("req-1")
	mustNoError(t, err)
	mustNoError(t, svc.AddSlot("req-1", "s1", "g1", "phones", "o1"))
	_, err = svc.Publish("req-1")
	if !errors.Is(err, impl.ErrPublishIncomplete) {
		t.Fatalf("publish before review error = %v, want ErrPublishIncomplete", err)
	}
}

func TestSnapshotAvailabilityIsBoundToRequestVersion(t *testing.T) {
	svc := setupUnavailableSlot(t)
	snapshot := svc.SnapshotAvailability("req-1")
	if snapshot["o1"] {
		t.Fatal("snapshot reports o1 available after SetAvailability false")
	}
	if snapshot["o2"] != true {
		t.Fatal("snapshot should default registered candidates to available")
	}
	_, err := svc.CheckAvailability("req-1")
	mustNoError(t, err)
	outcome, err := svc.SubstituteOnce("req-1", "s1")
	mustNoError(t, err)
	if outcome.SnapshotVersion != 1 {
		t.Fatalf("substitution snapshot version = %d, want request snapshot 1", outcome.SnapshotVersion)
	}
	if record := svc.RecordSubstitution("req-1"); len(record) != 1 || record[0].SnapshotVersion != 1 {
		t.Fatalf("records = %+v, want one record bound to version 1", record)
	}
}
