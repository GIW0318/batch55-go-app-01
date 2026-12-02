package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-privacy-02"
)

func privacyMappings() []impl.FieldMapping {
	return []impl.FieldMapping{
		{
			Version: 1,
			Fields: map[string]string{
				"email":   "email",
				"address": "address",
			},
		},
	}
}

func newPrivacyReplay(t *testing.T) *impl.PrivacyFieldPatchReplay {
	t.Helper()
	service, err := impl.NewPrivacyFieldPatchReplay("profile-1", map[string]string{
		"phone":   "111",
		"email":   "old@example.com",
		"address": "Main St",
	}, privacyMappings())
	if err != nil {
		t.Fatalf("NewPrivacyFieldPatchReplay failed: %v", err)
	}
	return service
}

func addWestReplica(t *testing.T, service *impl.PrivacyFieldPatchReplay) {
	t.Helper()
	if err := service.AddReplica("west", 1, map[string]string{
		"phone":   "111",
		"email":   "old@example.com",
		"address": "Main St",
	}); err != nil {
		t.Fatalf("AddReplica failed: %v", err)
	}
}

func mustSubmitCorrection(t *testing.T, service *impl.PrivacyFieldPatchReplay, requestID string, sequence int, changes map[string]string) impl.CorrectionPatch {
	t.Helper()
	patch, err := service.SubmitCorrection(requestID, sequence, changes)
	if err != nil {
		t.Fatalf("SubmitCorrection(%q) failed: %v", requestID, err)
	}
	return patch
}

func applyMasterAndReplicas(t *testing.T, service *impl.PrivacyFieldPatchReplay, patchID string) []impl.ReplicaResult {
	t.Helper()
	if _, err := service.ApplyToMaster(patchID); err != nil {
		t.Fatalf("ApplyToMaster failed: %v", err)
	}
	results, err := service.ApplyToReplicas(patchID)
	if err != nil {
		t.Fatalf("ApplyToReplicas failed: %v", err)
	}
	return results
}

func TestSubmitKeepsOnlyChangedFields(t *testing.T) {
	service := newPrivacyReplay(t)
	patch, err := service.SubmitCorrection("req-1", 1, map[string]string{
		"phone": "222",
		"email": "old@example.com",
	})
	if err != nil {
		t.Fatalf("SubmitCorrection failed: %v", err)
	}
	if len(patch.Fields) != 1 || patch.Fields[0] != "phone" {
		t.Fatalf("patch fields = %v, want [phone]", patch.Fields)
	}
	if patch.Values["phone"] != "222" {
		t.Fatalf("patch phone value = %q, want 222", patch.Values["phone"])
	}
	if patch.State != impl.PatchStatePending {
		t.Fatalf("patch state = %q, want pending", patch.State)
	}
	if patch.MappingVersion != 1 {
		t.Fatalf("mapping version = %d, want 1", patch.MappingVersion)
	}
}

func TestSubmitWithoutChangesRejected(t *testing.T) {
	service := newPrivacyReplay(t)
	if _, err := service.SubmitCorrection("req-1", 1, map[string]string{"phone": "111"}); !errors.Is(err, impl.ErrNoChanges) {
		t.Fatalf("SubmitCorrection error = %v, want ErrNoChanges", err)
	}
}

func TestSubmitUnknownFieldRejected(t *testing.T) {
	service := newPrivacyReplay(t)
	if _, err := service.SubmitCorrection("req-1", 1, map[string]string{"nickname": "alice"}); !errors.Is(err, impl.ErrFieldNotFound) {
		t.Fatalf("SubmitCorrection error = %v, want ErrFieldNotFound", err)
	}
}

func TestMasterVersionsAdvanceOnlyForChangedFields(t *testing.T) {
	service := newPrivacyReplay(t)
	patch := mustSubmitCorrection(t, service, "req-1", 1, map[string]string{"phone": "222"})
	if _, err := service.ApplyToMaster(patch.PatchID); err != nil {
		t.Fatalf("ApplyToMaster failed: %v", err)
	}
	phoneVersion, err := service.FieldVersion("phone")
	if err != nil {
		t.Fatalf("FieldVersion(phone) failed: %v", err)
	}
	emailVersion, err := service.FieldVersion("email")
	if err != nil {
		t.Fatalf("FieldVersion(email) failed: %v", err)
	}
	addressVersion, err := service.FieldVersion("address")
	if err != nil {
		t.Fatalf("FieldVersion(address) failed: %v", err)
	}
	if phoneVersion != 2 || emailVersion != 1 || addressVersion != 1 {
		t.Fatalf("versions = phone %d email %d address %d, want 2/1/1", phoneVersion, emailVersion, addressVersion)
	}
}

func TestMasterFieldValueUpdated(t *testing.T) {
	service := newPrivacyReplay(t)
	patch := mustSubmitCorrection(t, service, "req-1", 1, map[string]string{"phone": "222"})
	if _, err := service.ApplyToMaster(patch.PatchID); err != nil {
		t.Fatalf("ApplyToMaster failed: %v", err)
	}
	value, version, err := service.MasterField("phone")
	if err != nil {
		t.Fatalf("MasterField(phone) failed: %v", err)
	}
	if value != "222" || version != 2 {
		t.Fatalf("master phone = %q version %d, want 222 version 2", value, version)
	}
}

func TestDuplicateCorrectionReturnsSamePatch(t *testing.T) {
	service := newPrivacyReplay(t)
	changes := map[string]string{"phone": "222"}
	first := mustSubmitCorrection(t, service, "req-1", 1, changes)
	second := mustSubmitCorrection(t, service, "req-1", 1, changes)
	if second.PatchID != first.PatchID {
		t.Fatalf("second patch id = %q, want %q", second.PatchID, first.PatchID)
	}
	if got := len(service.PatchesFor("req-1")); got != 1 {
		t.Fatalf("patches for request = %d, want 1", got)
	}
}

func TestApplyMasterTwiceDoesNotAdvanceVersion(t *testing.T) {
	service := newPrivacyReplay(t)
	patch := mustSubmitCorrection(t, service, "req-1", 1, map[string]string{"phone": "222"})
	if _, err := service.ApplyToMaster(patch.PatchID); err != nil {
		t.Fatalf("first ApplyToMaster failed: %v", err)
	}
	if _, err := service.ApplyToMaster(patch.PatchID); err != nil {
		t.Fatalf("second ApplyToMaster failed: %v", err)
	}
	version, err := service.FieldVersion("phone")
	if err != nil {
		t.Fatalf("FieldVersion failed: %v", err)
	}
	if version != 2 {
		t.Fatalf("phone version = %d, want 2", version)
	}
	stored, ok := service.Patch(patch.PatchID)
	if !ok {
		t.Fatal("patch not found")
	}
	if stored.State != impl.PatchStateMasterApplied {
		t.Fatalf("patch state = %q, want master_applied", stored.State)
	}
}

func TestSameFieldSequenceConflict(t *testing.T) {
	service := newPrivacyReplay(t)
	first := mustSubmitCorrection(t, service, "req-a", 5, map[string]string{"phone": "222"})
	if _, err := service.ApplyToMaster(first.PatchID); err != nil {
		t.Fatalf("first ApplyToMaster failed: %v", err)
	}
	second := mustSubmitCorrection(t, service, "req-b", 5, map[string]string{"phone": "333"})
	if _, err := service.ApplyToMaster(second.PatchID); !errors.Is(err, impl.ErrSequenceConflict) {
		t.Fatalf("conflicting ApplyToMaster error = %v, want ErrSequenceConflict", err)
	}
	value, version, err := service.MasterField("phone")
	if err != nil {
		t.Fatalf("MasterField failed: %v", err)
	}
	if value != "222" || version != 2 {
		t.Fatalf("master phone = %q version %d, want 222 version 2", value, version)
	}
}

func TestOrderedPatchesStackOnFieldVersion(t *testing.T) {
	service := newPrivacyReplay(t)
	first := mustSubmitCorrection(t, service, "req-a", 1, map[string]string{"phone": "222"})
	if _, err := service.ApplyToMaster(first.PatchID); err != nil {
		t.Fatalf("first ApplyToMaster failed: %v", err)
	}
	second := mustSubmitCorrection(t, service, "req-b", 2, map[string]string{"phone": "333"})
	if _, err := service.ApplyToMaster(second.PatchID); err != nil {
		t.Fatalf("second ApplyToMaster failed: %v", err)
	}
	value, version, err := service.MasterField("phone")
	if err != nil {
		t.Fatalf("MasterField failed: %v", err)
	}
	if value != "333" || version != 3 {
		t.Fatalf("master phone = %q version %d, want 333 version 3", value, version)
	}
}

func TestReplicaMissingMappingKeepsOldValue(t *testing.T) {
	service := newPrivacyReplay(t)
	addWestReplica(t, service)
	patch := mustSubmitCorrection(t, service, "req-1", 1, map[string]string{
		"phone": "222",
		"email": "new@example.com",
	})
	results := applyMasterAndReplicas(t, service, patch.PatchID)
	if len(results) != 1 {
		t.Fatalf("replica results = %d, want 1", len(results))
	}
	phone, err := service.ReplicaField("west", "phone")
	if err != nil {
		t.Fatalf("ReplicaField(phone) failed: %v", err)
	}
	if phone != "111" {
		t.Fatalf("replica phone = %q, want old value 111", phone)
	}
	email, err := service.ReplicaField("west", "email")
	if err != nil {
		t.Fatalf("ReplicaField(email) failed: %v", err)
	}
	if email != "new@example.com" {
		t.Fatalf("replica email = %q, want new@example.com", email)
	}
	if len(results[0].AppliedFields) != 1 || results[0].AppliedFields[0] != "email" {
		t.Fatalf("applied fields = %v, want [email]", results[0].AppliedFields)
	}
}

func TestGapRecordedForMissingField(t *testing.T) {
	service := newPrivacyReplay(t)
	addWestReplica(t, service)
	patch := mustSubmitCorrection(t, service, "req-1", 1, map[string]string{"phone": "222"})
	applyMasterAndReplicas(t, service, patch.PatchID)
	gaps := service.Gaps("west")
	if len(gaps) != 1 {
		t.Fatalf("gap count = %d, want 1", len(gaps))
	}
	if gaps[0].Field != "phone" || gaps[0].MappingVersion != 1 || gaps[0].PatchID != patch.PatchID {
		t.Fatalf("gap = %+v, want phone at mapping 1 for patch %s", gaps[0], patch.PatchID)
	}
}

func TestPatchReplicaGapStateAndIdempotentGap(t *testing.T) {
	service := newPrivacyReplay(t)
	addWestReplica(t, service)
	patch := mustSubmitCorrection(t, service, "req-1", 1, map[string]string{"phone": "222"})
	applyMasterAndReplicas(t, service, patch.PatchID)
	stored, ok := service.Patch(patch.PatchID)
	if !ok {
		t.Fatal("patch not found")
	}
	if stored.State != impl.PatchStateReplicaGap {
		t.Fatalf("patch state = %q, want replica_gap", stored.State)
	}
	if _, err := service.ApplyToReplicas(patch.PatchID); err != nil {
		t.Fatalf("second ApplyToReplicas failed: %v", err)
	}
	if got := len(service.Gaps("west")); got != 1 {
		t.Fatalf("gap count after replay = %d, want 1", got)
	}
}

func TestMappingUpgradeOnlyAffectsNewPatches(t *testing.T) {
	service := newPrivacyReplay(t)
	oldPatch := mustSubmitCorrection(t, service, "req-old", 1, map[string]string{"phone": "222"})
	if err := service.UpgradeMapping(2, map[string]string{
		"phone":   "phone",
		"email":   "email",
		"address": "address",
	}); err != nil {
		t.Fatalf("UpgradeMapping failed: %v", err)
	}
	newPatch := mustSubmitCorrection(t, service, "req-new", 2, map[string]string{"phone": "333"})
	if oldPatch.MappingVersion != 1 {
		t.Fatalf("old patch mapping = %d, want 1", oldPatch.MappingVersion)
	}
	if newPatch.MappingVersion != 2 {
		t.Fatalf("new patch mapping = %d, want 2", newPatch.MappingVersion)
	}
}

func TestNewPatchUsesUpgradedMapping(t *testing.T) {
	service := newPrivacyReplay(t)
	addWestReplica(t, service)
	if err := service.UpgradeMapping(2, map[string]string{
		"phone":   "phone",
		"email":   "email",
		"address": "address",
	}); err != nil {
		t.Fatalf("UpgradeMapping failed: %v", err)
	}
	if err := service.SetReplicaMapping("west", 2); err != nil {
		t.Fatalf("SetReplicaMapping failed: %v", err)
	}
	patch := mustSubmitCorrection(t, service, "req-2", 2, map[string]string{"phone": "333"})
	applyMasterAndReplicas(t, service, patch.PatchID)
	phone, err := service.ReplicaField("west", "phone")
	if err != nil {
		t.Fatalf("ReplicaField failed: %v", err)
	}
	if phone != "333" {
		t.Fatalf("replica phone = %q, want 333", phone)
	}
	if got := len(service.Gaps("west")); got != 0 {
		t.Fatalf("gap count = %d, want 0", got)
	}
}

func TestSnapshotRestorePreservesFieldVersionsAndGaps(t *testing.T) {
	service := newPrivacyReplay(t)
	addWestReplica(t, service)
	patch := mustSubmitCorrection(t, service, "req-1", 1, map[string]string{"phone": "222"})
	applyMasterAndReplicas(t, service, patch.PatchID)
	payload, err := service.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored, err := impl.NewPrivacyFieldPatchReplay("empty", map[string]string{}, nil)
	if err != nil {
		t.Fatalf("NewPrivacyFieldPatchReplay failed: %v", err)
	}
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	value, version, err := restored.MasterField("phone")
	if err != nil {
		t.Fatalf("restored MasterField failed: %v", err)
	}
	if value != "222" || version != 2 {
		t.Fatalf("restored master phone = %q version %d, want 222 version 2", value, version)
	}
	replicaPhone, err := restored.ReplicaField("west", "phone")
	if err != nil {
		t.Fatalf("restored ReplicaField failed: %v", err)
	}
	if replicaPhone != "111" {
		t.Fatalf("restored replica phone = %q, want 111", replicaPhone)
	}
	if got := len(restored.Gaps("west")); got != 1 {
		t.Fatalf("restored gaps = %d, want 1", got)
	}
}
