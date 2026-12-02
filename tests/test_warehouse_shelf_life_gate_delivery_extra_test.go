package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-warehouse-02"
)

func deliveryDate(year int, month time.Month, day, hour int, location *time.Location) time.Time {
	return time.Date(year, month, day, hour, 0, 0, 0, location)
}

func deliveryMinute(year int, month time.Month, day, hour, minute int, location *time.Location) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, location)
}

func TestDeliveryAbsoluteTierBoundaryAndTimeZone(t *testing.T) {
	g := impl.NewWarehouseShelfLifeGate(impl.ShelfLifeConfig{
		NearExpiryWindow: 72 * time.Hour,
		EventTTL:         24 * time.Hour,
		CredentialTTL:    24 * time.Hour,
	})
	utc := time.UTC
	productionAt := deliveryDate(2026, time.January, 1, 0, utc)
	expiresAt := deliveryDate(2026, time.January, 10, 0, utc)
	if _, err := g.RegisterBatch("boundary", "z1", 1, productionAt, expiresAt); err != nil {
		t.Fatalf("register: %v", err)
	}

	nearBoundary := deliveryDate(2026, time.January, 7, 0, utc)
	event, created, err := g.AdvanceTier("boundary", nearBoundary)
	if err != nil || !created {
		t.Fatalf("advance at exact window boundary created=%v err=%v", created, err)
	}
	if event.ToTier != impl.TierNearExpiry || event.Generation != 1 {
		t.Fatalf("boundary event = %+v, want near generation 1", event)
	}
	if _, created, err := g.AdvanceTier("boundary", nearBoundary.Add(time.Hour)); err != nil || created {
		t.Fatalf("same near tier created=%v err=%v", created, err)
	}

	expiryMoment := deliveryDate(2026, time.January, 10, 0, utc)
	expiredEvent, created, err := g.AdvanceTier("boundary", expiryMoment)
	if err != nil || !created {
		t.Fatalf("advance at expiry created=%v err=%v", created, err)
	}
	if expiredEvent.ToTier != impl.TierExpired || expiredEvent.Generation != 2 {
		t.Fatalf("expiry event = %+v, want expired generation 2", expiredEvent)
	}

	shanghai := time.FixedZone("Asia/Shanghai", 8*60*60)
	localProduction := deliveryDate(2026, time.January, 1, 0, shanghai)
	localExpiry := deliveryDate(2026, time.January, 10, 0, shanghai)
	if _, err := g.RegisterBatch("timezone", "z1", 1, localProduction, localExpiry); err != nil {
		t.Fatalf("register timezone batch: %v", err)
	}
	localNearBoundary := deliveryDate(2026, time.January, 7, 0, shanghai)
	localEvent, created, err := g.AdvanceTier("timezone", localNearBoundary)
	if err != nil || !created || localEvent.ToTier != impl.TierNearExpiry {
		t.Fatalf("local absolute boundary event=%+v created=%v err=%v", localEvent, created, err)
	}
}

func TestDeliverySplitInheritsLineageWithoutSharedEvents(t *testing.T) {
	g := newGate()
	productionAt := deliveryDate(2026, time.January, 1, 0, time.UTC)
	expiresAt := deliveryDate(2026, time.January, 10, 0, time.UTC)
	registerBatch(t, g, "parent", "z1", 100, productionAt, expiresAt)
	parentEvent, _, err := g.AdvanceTier("parent", deliveryDate(2026, time.January, 8, 0, time.UTC))
	if err != nil {
		t.Fatalf("advance parent: %v", err)
	}

	children, err := g.SplitBatch("parent", []string{"child-a", "child-b"}, []int{40, 60})
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if len(children) != 2 {
		t.Fatalf("children count = %d, want 2", len(children))
	}

	first := children[0]
	if first.ID != "child-a" || first.Quantity != 40 || first.ParentBatchID != "parent" {
		t.Fatalf("first child = %+v", first)
	}
	if first.Zone != "z1" || !first.ProductionAt.Equal(productionAt) || !first.ExpiresAt.Equal(expiresAt) {
		t.Fatalf("child shelf-life fields not inherited: %+v", first)
	}
	if first.Tier != impl.TierNearExpiry || first.Status != impl.BatchStatusNearExpiry || first.Generation != 1 {
		t.Fatalf("child lineage = tier %q status %q generation %d", first.Tier, first.Status, first.Generation)
	}
	if children[1].ID != "child-b" || children[1].Quantity != 60 || children[1].Generation != 1 {
		t.Fatalf("second child = %+v", children[1])
	}
	if parent, ok := g.Batch("parent"); !ok || parent.Quantity != 0 {
		t.Fatalf("parent after full split = %+v ok=%v, want quantity 0", parent, ok)
	}

	events := g.ClaimEvents("z1", deliveryDate(2026, time.January, 8, 1, time.UTC), 10)
	if len(events) != 1 || events[0].ID != parentEvent.ID || events[0].BatchID != "parent" {
		t.Fatalf("events after split = %+v, want only parent event", events)
	}

	childExpiredEvent, created, err := g.AdvanceTier("child-a", deliveryDate(2026, time.January, 12, 0, time.UTC))
	if err != nil || !created || childExpiredEvent.Generation != 2 || childExpiredEvent.ToTier != impl.TierExpired {
		t.Fatalf("child independent advance = %+v created=%v err=%v", childExpiredEvent, created, err)
	}
	if childB, _ := g.Batch("child-b"); childB.Tier != impl.TierNearExpiry || childB.Generation != 1 {
		t.Fatalf("other child changed independently: %+v", childB)
	}

	invalidSplits := []struct {
		name       string
		batchID    string
		childIDs   []string
		quantities []int
		target     error
	}{
		{"length mismatch", "parent", []string{"bad"}, []int{1, 2}, impl.ErrInvalidSplit},
		{"missing parent", "missing", []string{"x"}, []int{1}, impl.ErrBatchNotFound},
		{"existing child", "child-b", []string{"child-a"}, []int{1}, impl.ErrDuplicateBatch},
		{"duplicate child", "child-b", []string{"dup", "dup"}, []int{1, 1}, impl.ErrDuplicateBatch},
		{"zero quantity", "child-b", []string{"zero"}, []int{0}, impl.ErrInvalidQuantity},
		{"over quantity", "child-b", []string{"over"}, []int{61}, impl.ErrInvalidQuantity},
	}
	for _, tc := range invalidSplits {
		if _, err := g.SplitBatch(tc.batchID, tc.childIDs, tc.quantities); !errors.Is(err, tc.target) {
			t.Fatalf("%s error = %v, want %v", tc.name, err, tc.target)
		}
	}
}

func TestDeliveryRejectConclusionIsolatesAndCredentialBranch(t *testing.T) {
	g := newGate()
	productionAt := deliveryDate(2026, time.January, 1, 0, time.UTC)
	expiresAt := deliveryDate(2026, time.January, 10, 0, time.UTC)
	registerBatch(t, g, "direct-reject", "z1", 10, productionAt, expiresAt)
	event, _, err := g.AdvanceTier("direct-reject", deliveryDate(2026, time.January, 8, 0, time.UTC))
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	conclusion, err := g.RegisterConclusion(event.ID, impl.GradeReject, deliveryDate(2026, time.January, 8, 1, time.UTC))
	if err != nil || conclusion.Generation != 1 {
		t.Fatalf("reject conclusion = %+v err=%v", conclusion, err)
	}
	if batch, _ := g.Batch("direct-reject"); batch.Status != impl.BatchStatusIsolated {
		t.Fatalf("batch after reject = %+v, want isolated", batch)
	}
	if got := g.AllocatableBatches("z1"); len(got) != 0 {
		t.Fatalf("allocatable after direct reject = %+v, want empty", got)
	}
	if got := g.LimitedBatches("z1"); len(got) != 0 {
		t.Fatalf("limited after reject = %+v, want empty", got)
	}
	manifest, err := g.ExportExpiring("z1", deliveryDate(2026, time.January, 3, 12, time.UTC), deliveryDate(2026, time.January, 15, 0, time.UTC))
	if err != nil || len(manifest.Batches) != 0 {
		t.Fatalf("manifest after reject = %+v err=%v, want excluded", manifest.Batches, err)
	}

	registerBatch(t, g, "credential-reject", "z2", 10, productionAt, expiresAt)
	rejectEvent, _, err := g.AdvanceTier("credential-reject", deliveryDate(2026, time.January, 8, 0, time.UTC))
	if err != nil {
		t.Fatalf("advance reject credential batch: %v", err)
	}
	if _, err := g.ConsumeEvent(rejectEvent.ID, deliveryMinute(2026, time.January, 8, 0, 30, time.UTC)); err != nil {
		t.Fatalf("consume reject event: %v", err)
	}
	rejectConclusion, err := g.RegisterConclusion(rejectEvent.ID, impl.GradeReject, deliveryDate(2026, time.January, 8, 1, time.UTC))
	if err != nil {
		t.Fatalf("register reject conclusion: %v", err)
	}
	credential, err := g.IssueUnfreezeCredential(rejectConclusion.ID, time.Hour, deliveryDate(2026, time.January, 8, 2, time.UTC))
	if err != nil {
		t.Fatalf("issue reject credential: %v", err)
	}
	rejectedBatch, err := g.Unfreeze(credential.ID, deliveryMinute(2026, time.January, 8, 2, 30, time.UTC))
	if err != nil || rejectedBatch.Status != impl.BatchStatusIsolated {
		t.Fatalf("reject credential unfreeze = %+v err=%v, want isolated", rejectedBatch, err)
	}
	if _, err := g.Unfreeze(credential.ID, deliveryMinute(2026, time.January, 8, 2, 40, time.UTC)); !errors.Is(err, impl.ErrCredentialUsed) {
		t.Fatalf("reuse reject credential error = %v, want ErrCredentialUsed", err)
	}
	if got := g.AllocatableBatches("z2"); len(got) != 0 || len(g.LimitedBatches("z2")) != 0 {
		t.Fatalf("rejected z2 pools allocatable=%+v limited=%+v", g.AllocatableBatches("z2"), g.LimitedBatches("z2"))
	}
}

func TestDeliveryCredentialExpiryKeepsCredentialUnusedUntilDeadline(t *testing.T) {
	g := newGate()
	registerBatch(t, g, "expiring-cred", "z1", 10,
		deliveryDate(2026, time.January, 1, 0, time.UTC),
		deliveryDate(2026, time.January, 10, 0, time.UTC))
	event, _, err := g.AdvanceTier("expiring-cred", deliveryDate(2026, time.January, 8, 0, time.UTC))
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	if _, err := g.ConsumeEvent(event.ID, deliveryDate(2026, time.January, 8, 1, time.UTC)); err != nil {
		t.Fatalf("consume: %v", err)
	}
	conclusion, err := g.RegisterConclusion(event.ID, impl.GradePass, deliveryDate(2026, time.January, 8, 2, time.UTC))
	if err != nil {
		t.Fatalf("conclusion: %v", err)
	}
	issuedAt := deliveryDate(2026, time.January, 8, 2, time.UTC)
	credential, err := g.IssueUnfreezeCredential(conclusion.ID, time.Hour, issuedAt)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := g.Unfreeze(credential.ID, issuedAt.Add(2*time.Hour)); !errors.Is(err, impl.ErrCredentialExpired) {
		t.Fatalf("expired unfreeze error = %v, want ErrCredentialExpired", err)
	}
	if _, err := g.Unfreeze(credential.ID, issuedAt.Add(2*time.Hour+time.Minute)); !errors.Is(err, impl.ErrCredentialExpired) {
		t.Fatalf("second expired unfreeze error = %v, want ErrCredentialExpired", err)
	}
}

func TestDeliveryClaimOrderLimitZoneAndExpiry(t *testing.T) {
	g := impl.NewWarehouseShelfLifeGate(impl.ShelfLifeConfig{
		NearExpiryWindow: 72 * time.Hour,
		EventTTL:         24 * time.Hour,
		CredentialTTL:    24 * time.Hour,
	})
	utc := time.UTC
	registerBatch(t, g, "a", "z1", 1, deliveryDate(2026, time.January, 1, 0, utc), deliveryDate(2026, time.January, 10, 0, utc))
	registerBatch(t, g, "b", "z1", 1, deliveryDate(2026, time.January, 1, 0, utc), deliveryDate(2026, time.January, 11, 0, utc))
	registerBatch(t, g, "c", "z2", 1, deliveryDate(2026, time.January, 1, 0, utc), deliveryDate(2026, time.January, 11, 0, utc))
	if _, _, err := g.AdvanceTier("a", deliveryDate(2026, time.January, 8, 0, utc)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.AdvanceTier("b", deliveryDate(2026, time.January, 8, 2, utc)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.AdvanceTier("c", deliveryDate(2026, time.January, 8, 1, utc)); err != nil {
		t.Fatal(err)
	}

	now := deliveryDate(2026, time.January, 8, 3, utc)
	if got := g.ClaimEvents("z1", now, 1); len(got) != 1 || got[0].BatchID != "a" {
		t.Fatalf("limit claim = %+v, want a", got)
	}
	if got := g.ClaimEvents("z1", now, 10); len(got) != 2 || got[0].BatchID != "a" || got[1].BatchID != "b" {
		t.Fatalf("ordered claim = %+v, want a then b", got)
	}
	if got := g.ClaimEvents("z2", now, 10); len(got) != 1 || got[0].BatchID != "c" {
		t.Fatalf("zone claim = %+v, want c", got)
	}
	if got := g.ClaimEvents("z1", now, 0); len(got) != 0 {
		t.Fatalf("zero limit claim = %+v, want empty", got)
	}
	if got := g.ClaimEvents("z1", deliveryDate(2026, time.January, 10, 0, utc), 10); len(got) != 0 {
		t.Fatalf("expired claim = %+v, want empty", got)
	}
}

func TestDeliverySameBatchOnlyOneEventFreezes(t *testing.T) {
	newLongTTLGate := func() *impl.WarehouseShelfLifeGate {
		return impl.NewWarehouseShelfLifeGate(impl.ShelfLifeConfig{
			NearExpiryWindow: 72 * time.Hour,
			EventTTL:         30 * 24 * time.Hour,
			CredentialTTL:    24 * time.Hour,
		})
	}
	utc := time.UTC
	productionAt := deliveryDate(2026, time.January, 1, 0, utc)
	expiresAt := deliveryDate(2026, time.January, 10, 0, utc)

	g := newLongTTLGate()
	registerBatch(t, g, "multi", "z1", 10, productionAt, expiresAt)
	first, _, err := g.AdvanceTier("multi", deliveryDate(2026, time.January, 8, 0, utc))
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := g.AdvanceTier("multi", deliveryDate(2026, time.January, 12, 0, utc))
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := g.ConsumeEvent(first.ID, deliveryDate(2026, time.January, 12, 1, utc))
	if err != nil {
		t.Fatalf("consume first event: %v", err)
	}
	if frozen.Status != impl.BatchStatusFrozen || frozen.FrozenByEventID != first.ID {
		t.Fatalf("frozen snapshot = %+v", frozen)
	}
	if _, err := g.ConsumeEvent(second.ID, deliveryDate(2026, time.January, 12, 2, utc)); !errors.Is(err, impl.ErrBatchAlreadyFrozen) {
		t.Fatalf("second sequential consume error = %v, want ErrBatchAlreadyFrozen", err)
	}
	stored, _ := g.Batch("multi")
	if stored.FrozenByEventID != first.ID || stored.Status != impl.BatchStatusFrozen {
		t.Fatalf("batch after duplicate freeze = %+v", stored)
	}

	concurrentGate := newLongTTLGate()
	registerBatch(t, concurrentGate, "concurrent-multi", "z1", 10, productionAt, expiresAt)
	concurrentFirst, _, _ := concurrentGate.AdvanceTier("concurrent-multi", deliveryDate(2026, time.January, 8, 0, utc))
	concurrentSecond, _, _ := concurrentGate.AdvanceTier("concurrent-multi", deliveryDate(2026, time.January, 12, 0, utc))
	const workers = 2
	errs := make([]error, workers)
	var wg sync.WaitGroup
	consume := func(index int, eventID string) {
		defer wg.Done()
		_, errs[index] = concurrentGate.ConsumeEvent(eventID, deliveryDate(2026, time.January, 12, 1, utc))
	}
	wg.Add(workers)
	go consume(0, concurrentFirst.ID)
	go consume(1, concurrentSecond.ID)
	wg.Wait()

	successes := 0
	for _, err := range errs {
		if err == nil {
			successes++
		} else if !errors.Is(err, impl.ErrBatchAlreadyFrozen) {
			t.Fatalf("unexpected concurrent consume error: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent distinct-event successes = %d, want 1; errors=%v", successes, errs)
	}
	concurrentBatch, _ := concurrentGate.Batch("concurrent-multi")
	if concurrentBatch.Status != impl.BatchStatusFrozen || concurrentBatch.FrozenByEventID == "" {
		t.Fatalf("concurrent batch = %+v, want exactly one frozen event", concurrentBatch)
	}
}

func TestDeliveryExportIncludesControlledBatchesAndExcludesIsolated(t *testing.T) {
	g := newGate()
	utc := time.UTC
	productionAt := deliveryDate(2026, time.January, 1, 0, utc)
	now := deliveryDate(2026, time.January, 3, 12, utc)
	horizon := deliveryDate(2026, time.January, 15, 0, utc)

	registerBatch(t, g, "normal", "z1", 1, productionAt, deliveryDate(2026, time.January, 10, 0, utc))

	registerBatch(t, g, "isolated", "z1", 1, productionAt, deliveryDate(2026, time.January, 5, 0, utc))
	isolatedEvent, _, err := g.AdvanceTier("isolated", deliveryDate(2026, time.January, 4, 0, utc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.ConsumeEvent(isolatedEvent.ID, deliveryDate(2026, time.January, 4, 1, utc)); err != nil {
		t.Fatal(err)
	}
	if _, err := g.RegisterConclusion(isolatedEvent.ID, impl.GradeReject, deliveryDate(2026, time.January, 4, 2, utc)); err != nil {
		t.Fatal(err)
	}

	registerBatch(t, g, "limited", "z1", 1, productionAt, deliveryDate(2026, time.January, 8, 0, utc))
	limitedEvent, _, err := g.AdvanceTier("limited", deliveryDate(2026, time.January, 6, 0, utc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.ConsumeEvent(limitedEvent.ID, deliveryDate(2026, time.January, 6, 1, utc)); err != nil {
		t.Fatal(err)
	}
	limitedConclusion, err := g.RegisterConclusion(limitedEvent.ID, impl.GradePass, deliveryDate(2026, time.January, 6, 2, utc))
	if err != nil {
		t.Fatal(err)
	}
	limitedCredential, err := g.IssueUnfreezeCredential(limitedConclusion.ID, 24*time.Hour, deliveryDate(2026, time.January, 6, 3, utc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Unfreeze(limitedCredential.ID, deliveryDate(2026, time.January, 6, 4, utc)); err != nil {
		t.Fatal(err)
	}

	registerBatch(t, g, "frozen", "z1", 1, productionAt, deliveryDate(2026, time.January, 9, 0, utc))
	frozenEvent, _, err := g.AdvanceTier("frozen", deliveryDate(2026, time.January, 7, 0, utc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.ConsumeEvent(frozenEvent.ID, deliveryDate(2026, time.January, 7, 1, utc)); err != nil {
		t.Fatal(err)
	}

	registerBatch(t, g, "other-zone", "z2", 1, productionAt, deliveryDate(2026, time.January, 9, 0, utc))
	manifest, err := g.ExportExpiring("z1", now, horizon)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	wantIDs := []string{"limited", "frozen", "normal"}
	if len(manifest.Batches) != len(wantIDs) {
		t.Fatalf("manifest IDs = %+v, want %v", manifest.Batches, wantIDs)
	}
	for index, wantID := range wantIDs {
		if manifest.Batches[index].ID != wantID {
			t.Fatalf("manifest[%d] = %q, want %q; full=%+v", index, manifest.Batches[index].ID, wantID, manifest.Batches)
		}
	}
	statuses := map[string]string{}
	for _, batch := range manifest.Batches {
		statuses[batch.ID] = batch.Status
	}
	if statuses["limited"] != impl.BatchStatusReleasedLimited || statuses["frozen"] != impl.BatchStatusFrozen || statuses["normal"] != impl.BatchStatusAvailable {
		t.Fatalf("manifest statuses = %+v", statuses)
	}
}

func TestDeliveryMissingAndInvalidReferences(t *testing.T) {
	g := newGate()
	if _, err := g.RegisterConclusion("missing-event", impl.GradePass, time.Now()); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("conclusion missing event error = %v", err)
	}
	registerBatch(t, g, "ref", "z1", 1,
		deliveryDate(2026, time.January, 1, 0, time.UTC),
		deliveryDate(2026, time.January, 10, 0, time.UTC))
	event, _, err := g.AdvanceTier("ref", deliveryDate(2026, time.January, 8, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.RegisterConclusion(event.ID, "unknown", deliveryDate(2026, time.January, 8, 1, time.UTC)); !errors.Is(err, impl.ErrInvalidGrade) {
		t.Fatalf("invalid grade error = %v, want ErrInvalidGrade", err)
	}
	if _, err := g.IssueUnfreezeCredential("missing-conclusion", time.Hour, deliveryDate(2026, time.January, 8, 2, time.UTC)); !errors.Is(err, impl.ErrConclusionNotFound) {
		t.Fatalf("missing conclusion credential error = %v", err)
	}
	if _, err := g.Unfreeze("missing-credential", deliveryDate(2026, time.January, 8, 3, time.UTC)); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("missing credential error = %v", err)
	}
	if _, err := g.ConsumeEvent("missing-event", deliveryDate(2026, time.January, 8, 3, time.UTC)); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("missing consume error = %v", err)
	}
	if _, err := g.RevokeEvent("missing-event", deliveryDate(2026, time.January, 8, 3, time.UTC)); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("missing revoke error = %v", err)
	}
}
