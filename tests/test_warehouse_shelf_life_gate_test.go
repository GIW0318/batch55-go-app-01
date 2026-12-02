package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-warehouse-02"
)

func newGate() *impl.WarehouseShelfLifeGate {
	return impl.NewWarehouseShelfLifeGate(impl.ShelfLifeConfig{
		NearExpiryWindow: 72 * time.Hour,
		EventTTL:         24 * time.Hour,
		CredentialTTL:    24 * time.Hour,
	})
}

func registerBatch(t *testing.T, g *impl.WarehouseShelfLifeGate, id, zone string, quantity int, productionAt, expiresAt time.Time) impl.ShelfLifeBatch {
	t.Helper()
	batch, err := g.RegisterBatch(id, zone, quantity, productionAt, expiresAt)
	if err != nil {
		t.Fatalf("register batch %s: %v", id, err)
	}
	if batch.ID != id {
		t.Fatalf("registered batch id = %q, want %q", batch.ID, id)
	}
	return batch
}

func getBatch(t *testing.T, g *impl.WarehouseShelfLifeGate, id string) impl.ShelfLifeBatch {
	t.Helper()
	batch, ok := g.Batch(id)
	if !ok {
		t.Fatalf("batch %s not found", id)
	}
	return batch
}

func TestRegisterBatchStartsFreshAndAllocatable(t *testing.T) {
	g := newGate()
	productionAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expiresAt := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	batch := registerBatch(t, g, "b1", "z1", 100, productionAt, expiresAt)

	if batch.Tier != impl.TierFresh || batch.Status != impl.BatchStatusAvailable {
		t.Fatalf("new batch = %+v, want fresh and available", batch)
	}
	if batch.Quantity != 100 || batch.Generation != 0 || batch.FrozenByEventID != "" {
		t.Fatalf("new batch fields = %+v, want quantity 100 and no generation", batch)
	}
	if got := g.AllocatableBatches("z1"); len(got) != 1 || got[0].ID != "b1" {
		t.Fatalf("allocatable batches = %+v, want b1", got)
	}
	if got := g.LimitedBatches("z1"); len(got) != 0 {
		t.Fatalf("limited batches = %+v, want none", got)
	}
}

func TestRegisterBatchRejectsBadInput(t *testing.T) {
	g := newGate()
	productionAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expiresAt := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)

	if _, err := g.RegisterBatch("bad-qty", "z1", 0, productionAt, expiresAt); !errors.Is(err, impl.ErrInvalidQuantity) {
		t.Fatalf("zero quantity error = %v, want ErrInvalidQuantity", err)
	}
	if _, err := g.RegisterBatch("bad-date", "z1", 10, expiresAt, productionAt); !errors.Is(err, impl.ErrInvalidShelfLife) {
		t.Fatalf("reversed shelf life error = %v, want ErrInvalidShelfLife", err)
	}
	registerBatch(t, g, "b1", "z1", 10, productionAt, expiresAt)
	if _, err := g.RegisterBatch("b1", "z1", 10, productionAt, expiresAt); !errors.Is(err, impl.ErrDuplicateBatch) {
		t.Fatalf("duplicate batch error = %v, want ErrDuplicateBatch", err)
	}
}

func TestAdvanceIntoNearExpiryCreatesOneEvent(t *testing.T) {
	g := newGate()
	productionAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expiresAt := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	registerBatch(t, g, "b1", "z1", 100, productionAt, expiresAt)

	at := time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC)
	event, created, err := g.AdvanceTier("b1", at)
	if err != nil {
		t.Fatalf("advance tier: %v", err)
	}
	if !created {
		t.Fatal("near-expiry crossing did not create an event")
	}
	if event.BatchID != "b1" || event.FromTier != impl.TierFresh || event.ToTier != impl.TierNearExpiry {
		t.Fatalf("event = %+v, want fresh to near_expiry for b1", event)
	}
	if event.Generation != 1 || event.Status != impl.EventStatusPending || !event.ExpiresAt.Equal(at.Add(24*time.Hour)) {
		t.Fatalf("event = %+v, want pending generation 1 expiring at %v", event, at.Add(24*time.Hour))
	}
	batch := getBatch(t, g, "b1")
	if batch.Tier != impl.TierNearExpiry || batch.Status != impl.BatchStatusNearExpiry || batch.Generation != 1 {
		t.Fatalf("batch after crossing = %+v, want near_expiry generation 1", batch)
	}

	_, again, err := g.AdvanceTier("b1", at.Add(time.Hour))
	if err != nil {
		t.Fatalf("second advance: %v", err)
	}
	if again {
		t.Fatal("same tier crossing produced a second event")
	}
	if got := g.ClaimEvents("z1", at.Add(2*time.Hour), 10); len(got) != 1 {
		t.Fatalf("pending events = %d, want exactly 1", len(got))
	}
}

func TestTierNeverMovesBackward(t *testing.T) {
	g := newGate()
	productionAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expiresAt := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	registerBatch(t, g, "b1", "z1", 100, productionAt, expiresAt)
	if _, created, err := g.AdvanceTier("b1", time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC)); err != nil || !created {
		t.Fatalf("near advance created=%v err=%v, want event", created, err)
	}

	_, created, err := g.AdvanceTier("b1", time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("backward advance: %v", err)
	}
	if created {
		t.Fatal("backward time created an event")
	}
	if got := getBatch(t, g, "b1").Tier; got != impl.TierNearExpiry {
		t.Fatalf("tier after backward time = %q, want %q", got, impl.TierNearExpiry)
	}
	if got := g.ClaimEvents("z1", time.Date(2026, 1, 8, 1, 0, 0, 0, time.UTC), 10); len(got) != 1 {
		t.Fatalf("pending events = %d, want 1", len(got))
	}
}

func TestPendingEventKeepsBatchAllocatable(t *testing.T) {
	g := newGate()
	registerBatch(t, g, "b1", "z1", 100,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	if _, created, err := g.AdvanceTier("b1", time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC)); err != nil || !created {
		t.Fatalf("advance created=%v err=%v, want event", created, err)
	}

	allocatable := g.AllocatableBatches("z1")
	if len(allocatable) != 1 || allocatable[0].ID != "b1" {
		t.Fatalf("allocatable = %+v, want b1 while event is pending", allocatable)
	}
	if got := g.LimitedBatches("z1"); len(got) != 0 {
		t.Fatalf("limited batches = %+v, want none", got)
	}
	if got := g.ClaimEvents("z1", time.Date(2026, 1, 8, 1, 0, 0, 0, time.UTC), 10); len(got) != 1 || got[0].BatchID != "b1" {
		t.Fatalf("pending events = %+v, want b1", got)
	}
}

func TestConsumeEventFreezesAndRemovesFromAllocation(t *testing.T) {
	g := newGate()
	registerBatch(t, g, "b1", "z1", 100,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	event, created, err := g.AdvanceTier("b1", time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC))
	if err != nil || !created {
		t.Fatalf("advance created=%v err=%v", created, err)
	}

	batch, err := g.ConsumeEvent(event.ID, time.Date(2026, 1, 8, 1, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("consume event: %v", err)
	}
	if batch.Status != impl.BatchStatusFrozen || batch.FrozenByEventID != event.ID {
		t.Fatalf("batch after consume = %+v, want frozen by %s", batch, event.ID)
	}
	if got := g.AllocatableBatches("z1"); len(got) != 0 {
		t.Fatalf("allocatable after freeze = %+v, want none", got)
	}
	if got := g.ClaimEvents("z1", time.Date(2026, 1, 8, 2, 0, 0, 0, time.UTC), 10); len(got) != 0 {
		t.Fatalf("pending events after consume = %+v, want none", got)
	}
}

func TestSecondConsumeRejected(t *testing.T) {
	g := newGate()
	registerBatch(t, g, "b1", "z1", 100,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	event, _, err := g.AdvanceTier("b1", time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	if _, err := g.ConsumeEvent(event.ID, time.Date(2026, 1, 8, 1, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("first consume: %v", err)
	}

	_, err = g.ConsumeEvent(event.ID, time.Date(2026, 1, 8, 2, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrEventNotPending) {
		t.Fatalf("second consume error = %v, want ErrEventNotPending", err)
	}
	if got := getBatch(t, g, "b1").Status; got != impl.BatchStatusFrozen {
		t.Fatalf("batch status = %q, want frozen", got)
	}
}

func TestRevokePendingEventBlocksLaterConsume(t *testing.T) {
	g := newGate()
	registerBatch(t, g, "b1", "z1", 100,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	event, _, err := g.AdvanceTier("b1", time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("advance: %v", err)
	}

	revoked, err := g.RevokeEvent(event.ID, time.Date(2026, 1, 8, 1, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if revoked.Status != impl.EventStatusRevoked {
		t.Fatalf("revoked event status = %q, want %q", revoked.Status, impl.EventStatusRevoked)
	}
	_, err = g.ConsumeEvent(event.ID, time.Date(2026, 1, 8, 2, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrEventNotPending) {
		t.Fatalf("consume revoked event error = %v, want ErrEventNotPending", err)
	}
	if got := g.AllocatableBatches("z1"); len(got) != 1 {
		t.Fatalf("allocatable after revoke = %+v, want b1", got)
	}
}

func TestRevokeConsumedEventRejected(t *testing.T) {
	g := newGate()
	registerBatch(t, g, "b1", "z1", 100,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	event, _, err := g.AdvanceTier("b1", time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	if _, err := g.ConsumeEvent(event.ID, time.Date(2026, 1, 8, 1, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("consume: %v", err)
	}

	_, err = g.RevokeEvent(event.ID, time.Date(2026, 1, 8, 2, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrEventConsumed) {
		t.Fatalf("revoke consumed event error = %v, want ErrEventConsumed", err)
	}
	if got := getBatch(t, g, "b1").Status; got != impl.BatchStatusFrozen {
		t.Fatalf("batch status = %q, want frozen", got)
	}
}

func TestExpiredEventCannotFreezeBatch(t *testing.T) {
	g := impl.NewWarehouseShelfLifeGate(impl.ShelfLifeConfig{
		NearExpiryWindow: 72 * time.Hour,
		EventTTL:         time.Hour,
		CredentialTTL:    24 * time.Hour,
	})
	registerBatch(t, g, "b1", "z1", 100,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	event, created, err := g.AdvanceTier("b1", time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC))
	if err != nil || !created {
		t.Fatalf("advance created=%v err=%v", created, err)
	}

	_, err = g.ConsumeEvent(event.ID, time.Date(2026, 1, 8, 2, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrEventExpired) {
		t.Fatalf("expired consume error = %v, want ErrEventExpired", err)
	}
	if got := getBatch(t, g, "b1").Status; got != impl.BatchStatusNearExpiry {
		t.Fatalf("batch status = %q, want near_expiry without freeze", got)
	}
	if got := g.AllocatableBatches("z1"); len(got) != 1 {
		t.Fatalf("allocatable = %+v, want b1 still allocatable", got)
	}
}

func TestConclusionAndCredentialCarryEventGeneration(t *testing.T) {
	g := newGate()
	registerBatch(t, g, "b1", "z1", 100,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	event, _, err := g.AdvanceTier("b1", time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	if _, err := g.ConsumeEvent(event.ID, time.Date(2026, 1, 8, 1, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("consume: %v", err)
	}

	conclusion, err := g.RegisterConclusion(event.ID, impl.GradePass, time.Date(2026, 1, 8, 2, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("register conclusion: %v", err)
	}
	if conclusion.BatchID != "b1" || conclusion.EventID != event.ID || conclusion.Generation != 1 || conclusion.Grade != impl.GradePass {
		t.Fatalf("conclusion = %+v, want generation 1 pass for b1", conclusion)
	}

	issuedAt := time.Date(2026, 1, 8, 3, 0, 0, 0, time.UTC)
	credential, err := g.IssueUnfreezeCredential(conclusion.ID, 12*time.Hour, issuedAt)
	if err != nil {
		t.Fatalf("issue credential: %v", err)
	}
	if credential.BatchID != "b1" || credential.EventID != event.ID || credential.Generation != 1 {
		t.Fatalf("credential = %+v, want generation 1 for b1", credential)
	}
	if credential.Status != impl.CredentialStatusIssued || !credential.ExpiresAt.Equal(issuedAt.Add(12*time.Hour)) {
		t.Fatalf("credential = %+v, want issued until %v", credential, issuedAt.Add(12*time.Hour))
	}
}

func TestUnfreezeWithCurrentCredentialEntersLimitedPool(t *testing.T) {
	g := newGate()
	registerBatch(t, g, "b1", "z1", 100,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	event, created, err := g.AdvanceTier("b1", time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC))
	if err != nil || !created {
		t.Fatalf("advance created=%v err=%v", created, err)
	}
	frozen, err := g.ConsumeEvent(event.ID, time.Date(2026, 1, 8, 0, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("consume event before unfreeze: %v", err)
	}
	if frozen.Status != impl.BatchStatusFrozen || frozen.FrozenByEventID != event.ID {
		t.Fatalf("batch before unfreeze = %+v, want frozen by %s", frozen, event.ID)
	}
	conclusion, err := g.RegisterConclusion(event.ID, impl.GradePass, time.Date(2026, 1, 8, 1, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("register conclusion: %v", err)
	}
	credential, err := g.IssueUnfreezeCredential(conclusion.ID, time.Hour, time.Date(2026, 1, 8, 2, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("issue credential: %v", err)
	}

	batch, err := g.Unfreeze(credential.ID, time.Date(2026, 1, 8, 2, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("unfreeze: %v", err)
	}
	if batch.Status != impl.BatchStatusReleasedLimited {
		t.Fatalf("batch after unfreeze = %+v, want released_limited", batch)
	}
	if got := g.AllocatableBatches("z1"); len(got) != 0 {
		t.Fatalf("allocatable after unfreeze = %+v, want empty", got)
	}
	if got := g.LimitedBatches("z1"); len(got) != 1 || got[0].ID != "b1" {
		t.Fatalf("limited pool = %+v, want b1", got)
	}
	_, err = g.Unfreeze(credential.ID, time.Date(2026, 1, 8, 2, 40, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrCredentialUsed) {
		t.Fatalf("second unfreeze error = %v, want ErrCredentialUsed", err)
	}
}

func TestUnfreezeWithOldGenerationRejected(t *testing.T) {
	g := newGate()
	registerBatch(t, g, "b1", "z1", 100,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	event1, created, err := g.AdvanceTier("b1", time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC))
	if err != nil || !created {
		t.Fatalf("first advance created=%v err=%v", created, err)
	}
	conclusion1, err := g.RegisterConclusion(event1.ID, impl.GradePass, time.Date(2026, 1, 8, 1, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("first conclusion: %v", err)
	}
	credential1, err := g.IssueUnfreezeCredential(conclusion1.ID, 7*24*time.Hour, time.Date(2026, 1, 8, 2, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("first credential: %v", err)
	}
	if _, err := g.RevokeEvent(event1.ID, time.Date(2026, 1, 8, 3, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("revoke first event: %v", err)
	}

	event2, created, err := g.AdvanceTier("b1", time.Date(2026, 1, 12, 0, 0, 0, 0, time.UTC))
	if err != nil || !created {
		t.Fatalf("expired advance created=%v err=%v", created, err)
	}
	if event2.Generation != 2 {
		t.Fatalf("second event generation = %d, want 2", event2.Generation)
	}
	if _, err := g.ConsumeEvent(event2.ID, time.Date(2026, 1, 12, 1, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("consume second event: %v", err)
	}
	conclusion2, err := g.RegisterConclusion(event2.ID, impl.GradePass, time.Date(2026, 1, 12, 2, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("second conclusion: %v", err)
	}
	credential2, err := g.IssueUnfreezeCredential(conclusion2.ID, 24*time.Hour, time.Date(2026, 1, 12, 3, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("second credential: %v", err)
	}

	_, err = g.Unfreeze(credential1.ID, time.Date(2026, 1, 12, 4, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrGenerationMismatch) {
		t.Fatalf("old generation unfreeze error = %v, want ErrGenerationMismatch", err)
	}
	batch, err := g.Unfreeze(credential2.ID, time.Date(2026, 1, 12, 5, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("current generation unfreeze: %v", err)
	}
	if batch.Status != impl.BatchStatusReleasedLimited || batch.Generation != 2 {
		t.Fatalf("batch after current unfreeze = %+v, want released_limited generation 2", batch)
	}
}

func TestConcurrentConsumeAllowsSingleWinner(t *testing.T) {
	g := newGate()
	registerBatch(t, g, "b1", "z1", 100,
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	event, created, err := g.AdvanceTier("b1", time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC))
	if err != nil || !created {
		t.Fatalf("advance created=%v err=%v", created, err)
	}

	const workers = 2
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, errs[index] = g.ConsumeEvent(event.ID, time.Date(2026, 1, 8, 1, 0, 0, 0, time.UTC))
		}(i)
	}
	wg.Wait()

	succeeded := 0
	for _, err := range errs {
		if err == nil {
			succeeded++
		} else if !errors.Is(err, impl.ErrEventNotPending) {
			t.Fatalf("unexpected consume error: %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("successful consumes = %d, want exactly 1", succeeded)
	}
	if got := getBatch(t, g, "b1"); got.Status != impl.BatchStatusFrozen || got.FrozenByEventID != event.ID {
		t.Fatalf("batch after concurrent consume = %+v, want frozen by %s", got, event.ID)
	}
}

func TestExportExpiringFiltersZoneAndSorts(t *testing.T) {
	g := newGate()
	productionAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	registerBatch(t, g, "b1", "z1", 10, productionAt, time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	registerBatch(t, g, "b2", "z1", 20, productionAt, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC))
	registerBatch(t, g, "b3", "z2", 30, productionAt, time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC))
	registerBatch(t, g, "b4", "z1", 40, productionAt, time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC))

	now := time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC)
	manifest, err := g.ExportExpiring("z1", now, time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("export expiring: %v", err)
	}
	if manifest.Zone != "z1" || !manifest.GeneratedAt.Equal(now) {
		t.Fatalf("manifest header = %+v, want zone z1 at %v", manifest, now)
	}
	if len(manifest.Batches) != 2 {
		t.Fatalf("manifest batches = %d, want 2 inside the horizon", len(manifest.Batches))
	}
	if manifest.Batches[0].ID != "b2" || manifest.Batches[1].ID != "b1" {
		t.Fatalf("manifest order = %s,%s, want b2 then b1", manifest.Batches[0].ID, manifest.Batches[1].ID)
	}
}
