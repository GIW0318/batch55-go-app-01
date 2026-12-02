package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-success-03"
)

func mustOpenPacket(t *testing.T, svc *impl.SuccessQbrPacket, packetID, accountID, cycle string) *impl.QBRPacket {
	t.Helper()
	packet, err := svc.OpenPacket(packetID, accountID, cycle)
	if err != nil {
		t.Fatalf("OpenPacket(%q): %v", packetID, err)
	}
	if packet == nil {
		t.Fatalf("OpenPacket(%q) returned nil", packetID)
	}
	return packet
}

func mustFreeze(t *testing.T, svc *impl.SuccessQbrPacket, packetID string, cutoffAt, frozenAt int64) *impl.QBRPacket {
	t.Helper()
	packet, err := svc.FreezeData(packetID, cutoffAt, frozenAt)
	if err != nil {
		t.Fatalf("FreezeData(%q): %v", packetID, err)
	}
	return packet
}

func mustReference(t *testing.T, svc *impl.SuccessQbrPacket, packetID, refID string, sourceAt int64) *impl.DataReference {
	t.Helper()
	ref, err := svc.AddReference(packetID, refID, "metric", "metric-"+refID, "v1", sourceAt)
	if err != nil {
		t.Fatalf("AddReference(%q,%q): %v", packetID, refID, err)
	}
	return ref
}

func publishFirst(t *testing.T, svc *impl.SuccessQbrPacket, packetID string, cutoffAt int64) *impl.QBRPacket {
	t.Helper()
	mustOpenPacket(t, svc, packetID, "acct-1", "2026-Q4")
	mustFreeze(t, svc, packetID, cutoffAt, 1000)
	mustReference(t, svc, packetID, "R0", cutoffAt-100)
	if err := svc.VerifyReferences(packetID, 1000); err != nil {
		t.Fatalf("VerifyReferences(%q): %v", packetID, err)
	}
	packet, err := svc.PublishPacket(packetID, 2000)
	if err != nil {
		t.Fatalf("PublishPacket(%q): %v", packetID, err)
	}
	return packet
}

func publishRevision(t *testing.T, svc *impl.SuccessQbrPacket, oldID, newID string, cutoffAt int64) *impl.QBRPacket {
	t.Helper()
	if _, err := svc.RevisePacket(oldID, newID, cutoffAt, 3000); err != nil {
		t.Fatalf("RevisePacket(%q,%q): %v", oldID, newID, err)
	}
	refID := "R-" + newID
	mustReference(t, svc, newID, refID, cutoffAt-50)
	if err := svc.VerifyReferences(newID, 3000); err != nil {
		t.Fatalf("VerifyReferences(%q): %v", newID, err)
	}
	if err := svc.SetDiff(newID, []impl.ReferenceDiff{{RefID: refID, Change: "added"}}); err != nil {
		t.Fatalf("SetDiff(%q): %v", newID, err)
	}
	if err := svc.Supersede(newID, 4000); err != nil {
		t.Fatalf("Supersede(%q): %v", newID, err)
	}
	return mustPacket(t, svc, newID)
}

func mustPacket(t *testing.T, svc *impl.SuccessQbrPacket, packetID string) *impl.QBRPacket {
	t.Helper()
	packet, err := svc.Packet(packetID)
	if err != nil {
		t.Fatalf("Packet(%q): %v", packetID, err)
	}
	return packet
}

func TestOpenPacketStartsDraft(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	packet := mustOpenPacket(t, svc, "P1", "acct-1", "2026-Q4")
	if packet.Status != "draft" || packet.Version != 1 {
		t.Fatalf("new packet should be draft version 1, got %+v", packet)
	}
	if packet.AccountID != "acct-1" || packet.Cycle != "2026-Q4" {
		t.Fatalf("account or cycle mismatch: %+v", packet)
	}
}

func TestFreezeDataRecordsCutoff(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	mustOpenPacket(t, svc, "P1", "acct-1", "2026-Q4")
	packet := mustFreeze(t, svc, "P1", 5000, 6000)
	if packet.Status != "frozen" || packet.CutoffAt != 5000 || packet.FrozenAt != 6000 {
		t.Fatalf("freeze should record cutoff 5000 and freeze time 6000, got %+v", packet)
	}
}

func TestAddReferenceRequiresFrozenPacket(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	mustOpenPacket(t, svc, "P1", "acct-1", "2026-Q4")
	_, err := svc.AddReference("P1", "R1", "metric", "arr", "v1", 900)
	if !errors.Is(err, impl.ErrPacketNotFrozen) {
		t.Fatalf("reference on draft packet: want ErrPacketNotFrozen, got %v", err)
	}
}

func TestAddReferenceRejectsSourceAfterCutoff(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	mustOpenPacket(t, svc, "P1", "acct-1", "2026-Q4")
	mustFreeze(t, svc, "P1", 5000, 6000)
	_, err := svc.AddReference("P1", "R1", "metric", "arr", "v1", 5001)
	if !errors.Is(err, impl.ErrReferenceAfterCutoff) {
		t.Fatalf("reference after cutoff: want ErrReferenceAfterCutoff, got %v", err)
	}
}

func TestAddReferenceFreezesValidReference(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	mustOpenPacket(t, svc, "P1", "acct-1", "2026-Q4")
	mustFreeze(t, svc, "P1", 5000, 6000)
	ref := mustReference(t, svc, "P1", "R1", 4999)
	if ref.Status != "frozen" || ref.SourceAt != 4999 {
		t.Fatalf("valid reference should be frozen, got %+v", ref)
	}
	packet := mustPacket(t, svc, "P1")
	if len(packet.References) != 1 || packet.References[0].RefID != "R1" {
		t.Fatalf("packet should carry one reference, got %+v", packet.References)
	}
}

func TestPublishRequiresVerification(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	mustOpenPacket(t, svc, "P1", "acct-1", "2026-Q4")
	mustFreeze(t, svc, "P1", 5000, 6000)
	mustReference(t, svc, "P1", "R1", 4900)
	_, err := svc.PublishPacket("P1", 7000)
	if !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("publish without verification: want ErrNotVerified, got %v", err)
	}
}

func TestPublishWithinWindowSucceeds(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	mustOpenPacket(t, svc, "P1", "acct-1", "2026-Q4")
	mustFreeze(t, svc, "P1", 5000, 6000)
	mustReference(t, svc, "P1", "R1", 4900)
	if err := svc.VerifyReferences("P1", 6100); err != nil {
		t.Fatalf("VerifyReferences: %v", err)
	}
	packet, err := svc.PublishPacket("P1", 7000)
	if err != nil {
		t.Fatalf("PublishPacket: %v", err)
	}
	if packet.Status != "published" || packet.PublishedAt != 7000 {
		t.Fatalf("packet should be published at 7000, got %+v", packet)
	}
	source, err := svc.ExplainSource("P1", "R1")
	if err != nil {
		t.Fatalf("ExplainSource: %v", err)
	}
	if source.SourceAt != 4900 || source.CutoffAt != 5000 || source.Name != "metric-R1" || source.Version != "v1" {
		t.Fatalf("source explanation mismatch: %+v", source)
	}
	published, err := svc.PublishedForCycle("acct-1", "2026-Q4")
	if err != nil {
		t.Fatalf("PublishedForCycle: %v", err)
	}
	if published.PacketID != "P1" {
		t.Fatalf("published packet should be P1, got %q", published.PacketID)
	}
}

func TestPublishAfterWindowIsRejected(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	mustOpenPacket(t, svc, "P1", "acct-1", "2026-Q4")
	mustFreeze(t, svc, "P1", 5000, 6000)
	mustReference(t, svc, "P1", "R1", 4900)
	if err := svc.VerifyReferences("P1", 6100); err != nil {
		t.Fatalf("VerifyReferences: %v", err)
	}
	_, err := svc.PublishPacket("P1", 6000+impl.PublishWindowSeconds+1)
	if !errors.Is(err, impl.ErrPublishWindowClosed) {
		t.Fatalf("publish after 24 hours: want ErrPublishWindowClosed, got %v", err)
	}
	packet := mustPacket(t, svc, "P1")
	if packet.Status != "frozen" {
		t.Fatalf("rejected publish must leave the packet frozen, got %q", packet.Status)
	}
}

func TestSecondPublishSameCycleIsRejected(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	publishFirst(t, svc, "P1", 5000)
	mustOpenPacket(t, svc, "P2", "acct-1", "2026-Q4")
	mustFreeze(t, svc, "P2", 6000, 7000)
	mustReference(t, svc, "P2", "R1", 5900)
	if err := svc.VerifyReferences("P2", 7000); err != nil {
		t.Fatalf("VerifyReferences: %v", err)
	}
	_, err := svc.PublishPacket("P2", 8000)
	if !errors.Is(err, impl.ErrCycleAlreadyPublished) {
		t.Fatalf("second packet in the same cycle: want ErrCycleAlreadyPublished, got %v", err)
	}
}

func TestRevisePacketCreatesNextVersion(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	publishFirst(t, svc, "P1", 5000)
	packet, err := svc.RevisePacket("P1", "P2", 6000, 7000)
	if err != nil {
		t.Fatalf("RevisePacket: %v", err)
	}
	if packet.Version != 2 || packet.Status != "frozen" || packet.Supersedes != "P1" {
		t.Fatalf("revision should be frozen version 2 superseding P1, got %+v", packet)
	}
	if packet.CutoffAt != 6000 || len(packet.References) != 1 || packet.References[0].RefID != "R0" {
		t.Fatalf("revision should copy the old references and use the new cutoff, got %+v", packet)
	}
	old := mustPacket(t, svc, "P1")
	if old.Status != "published" {
		t.Fatalf("creating a revision must not unpublish the old packet, got %q", old.Status)
	}
}

func TestSupersedeRequiresDiffList(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	publishFirst(t, svc, "P1", 5000)
	if _, err := svc.RevisePacket("P1", "P2", 6000, 7000); err != nil {
		t.Fatalf("RevisePacket: %v", err)
	}
	if err := svc.VerifyReferences("P2", 7000); err != nil {
		t.Fatalf("VerifyReferences: %v", err)
	}
	err := svc.Supersede("P2", 8000)
	if !errors.Is(err, impl.ErrDiffRequired) {
		t.Fatalf("supersede without a diff list: want ErrDiffRequired, got %v", err)
	}
}

func TestSupersedeSwitchesPublishedPacket(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	publishFirst(t, svc, "P1", 5000)
	if _, err := svc.RevisePacket("P1", "P2", 6000, 7000); err != nil {
		t.Fatalf("RevisePacket: %v", err)
	}
	mustReference(t, svc, "P2", "R2", 5900)
	if err := svc.VerifyReferences("P2", 7000); err != nil {
		t.Fatalf("VerifyReferences: %v", err)
	}
	if err := svc.SetDiff("P2", []impl.ReferenceDiff{{RefID: "R2", Change: "added"}}); err != nil {
		t.Fatalf("SetDiff: %v", err)
	}
	if err := svc.Supersede("P2", 8000); err != nil {
		t.Fatalf("Supersede: %v", err)
	}
	old := mustPacket(t, svc, "P1")
	if old.Status != "revised" {
		t.Fatalf("old packet should become revised, got %q", old.Status)
	}
	current, err := svc.PublishedForCycle("acct-1", "2026-Q4")
	if err != nil {
		t.Fatalf("PublishedForCycle: %v", err)
	}
	if current.PacketID != "P2" || current.Status != "published" {
		t.Fatalf("current published packet should be P2, got %+v", current)
	}
	diffs, err := svc.DiffVersions("P1", "P2")
	if err != nil {
		t.Fatalf("DiffVersions: %v", err)
	}
	if len(diffs) != 1 || diffs[0].RefID != "R2" || diffs[0].Change != "added" {
		t.Fatalf("diff list mismatch: %+v", diffs)
	}
}

func TestOldPacketIsReadOnlyAfterRevision(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	publishFirst(t, svc, "P1", 5000)
	if _, err := svc.RevisePacket("P1", "P2", 6000, 7000); err != nil {
		t.Fatalf("RevisePacket: %v", err)
	}
	mustReference(t, svc, "P2", "R2", 5900)
	if err := svc.VerifyReferences("P2", 7000); err != nil {
		t.Fatalf("VerifyReferences: %v", err)
	}
	if err := svc.SetDiff("P2", []impl.ReferenceDiff{{RefID: "R2", Change: "added"}}); err != nil {
		t.Fatalf("SetDiff: %v", err)
	}
	if err := svc.Supersede("P2", 8000); err != nil {
		t.Fatalf("Supersede: %v", err)
	}
	_, err := svc.AddReference("P1", "R9", "metric", "late", "v1", 4000)
	if !errors.Is(err, impl.ErrPacketReadOnly) {
		t.Fatalf("adding a reference to a revised packet: want ErrPacketReadOnly, got %v", err)
	}
	_, err = svc.FreezeData("P1", 7000, 8000)
	if !errors.Is(err, impl.ErrPacketReadOnly) {
		t.Fatalf("freezing a revised packet again: want ErrPacketReadOnly, got %v", err)
	}
}

func TestRevisionLimitAllowsThreeRevisions(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	publishFirst(t, svc, "P1", 5000)
	publishRevision(t, svc, "P1", "P2", 6000)
	publishRevision(t, svc, "P2", "P3", 7000)
	publishRevision(t, svc, "P3", "P4", 8000)
	_, err := svc.RevisePacket("P4", "P5", 9000, 3000)
	if !errors.Is(err, impl.ErrRevisionLimit) {
		t.Fatalf("fourth revision: want ErrRevisionLimit, got %v", err)
	}
}

func TestArchiveKeepsPacketButHidesItFromCycle(t *testing.T) {
	svc := impl.NewSuccessQbrPacket()
	publishFirst(t, svc, "P1", 5000)
	packet, err := svc.ArchivePacket("P1")
	if err != nil {
		t.Fatalf("ArchivePacket: %v", err)
	}
	if packet.Status != "archived" {
		t.Fatalf("archived packet should be marked archived, got %q", packet.Status)
	}
	if _, err := svc.PublishedForCycle("acct-1", "2026-Q4"); !errors.Is(err, impl.ErrNoPublishedPacket) {
		t.Fatalf("archived packet must not remain published: want ErrNoPublishedPacket, got %v", err)
	}
	stored := mustPacket(t, svc, "P1")
	if stored.Status != "archived" || len(stored.References) != 1 {
		t.Fatalf("archived packet should remain readable, got %+v", stored)
	}
	_, err = svc.AddReference("P1", "R9", "metric", "late", "v1", 4000)
	if !errors.Is(err, impl.ErrPacketReadOnly) {
		t.Fatalf("adding a reference to an archived packet: want ErrPacketReadOnly, got %v", err)
	}
}
