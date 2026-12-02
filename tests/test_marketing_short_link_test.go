package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-marketing-06"
)

func shortLinkConfig() impl.LinkConfig {
	return impl.LinkConfig{
		AliasLimitPerCampaign:  4,
		ClickWindowLimit:       100,
		DedupeWindowSeconds:    60,
		RecycleCooldownSeconds: 100,
	}
}

func TestReservedAliasCannotResolve(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	state, err := link.AliasState("camp-1", "spring")
	if err != nil {
		t.Fatalf("alias state: %v", err)
	}
	if state != impl.AliasStateReserved {
		t.Fatalf("state = %q, want %q", state, impl.AliasStateReserved)
	}
	got, err := link.Resolve("camp-1", "spring", 1)
	if !errors.Is(err, impl.ErrAliasNotActive) {
		t.Fatalf("resolve err = %v, want ErrAliasNotActive", err)
	}
	if got.Target != "" || got.TargetVersion != 0 {
		t.Fatalf("resolve result = %+v, want zero value", got)
	}
}

func TestActivatedAliasResolvesCurrentTarget(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	if err := link.Activate("camp-1", "spring", 1); err != nil {
		t.Fatalf("activate alias: %v", err)
	}
	got, err := link.Resolve("camp-1", "spring", 5)
	if err != nil {
		t.Fatalf("resolve alias: %v", err)
	}
	if got.Target != "/spring" || got.TargetVersion != 1 {
		t.Fatalf("resolve result = %+v, want target /spring version 1", got)
	}
	state, err := link.AliasState("camp-1", "spring")
	if err != nil || state != impl.AliasStateActive {
		t.Fatalf("state = %q err = %v, want active", state, err)
	}
}

func TestDuplicateAliasRejectedWithinCampaign(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	err := link.ReserveAlias("camp-1", "spring", "/other", 1)
	if !errors.Is(err, impl.ErrAliasTaken) {
		t.Fatalf("second reserve err = %v, want ErrAliasTaken", err)
	}
	state, stateErr := link.AliasState("camp-1", "spring")
	if stateErr != nil || state != impl.AliasStateReserved {
		t.Fatalf("state = %q err = %v, want reserved", state, stateErr)
	}
}

func TestSameAliasAllowedInAnotherCampaign(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-a", "promo", "/a", 0); err != nil {
		t.Fatalf("reserve camp-a: %v", err)
	}
	if err := link.ReserveAlias("camp-b", "promo", "/b", 0); err != nil {
		t.Fatalf("reserve camp-b: %v", err)
	}
	if err := link.Activate("camp-a", "promo", 1); err != nil {
		t.Fatalf("activate camp-a: %v", err)
	}
	if err := link.Activate("camp-b", "promo", 1); err != nil {
		t.Fatalf("activate camp-b: %v", err)
	}
	gotA, err := link.Resolve("camp-a", "promo", 2)
	if err != nil || gotA.Target != "/a" {
		t.Fatalf("camp-a resolve = %+v err = %v, want /a", gotA, err)
	}
	gotB, err := link.Resolve("camp-b", "promo", 2)
	if err != nil || gotB.Target != "/b" {
		t.Fatalf("camp-b resolve = %+v err = %v, want /b", gotB, err)
	}
}

func TestRetargetSwitchesTargetVersion(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	if err := link.Activate("camp-1", "spring", 1); err != nil {
		t.Fatalf("activate alias: %v", err)
	}
	if err := link.Retarget("camp-1", "spring", "/summer", 10); err != nil {
		t.Fatalf("retarget alias: %v", err)
	}
	got, err := link.Resolve("camp-1", "spring", 11)
	if err != nil {
		t.Fatalf("resolve alias: %v", err)
	}
	if got.Target != "/summer" || got.TargetVersion != 2 {
		t.Fatalf("resolve result = %+v, want /summer version 2", got)
	}
	version, err := link.TargetVersion("camp-1", "spring")
	if err != nil || version != 2 {
		t.Fatalf("target version = %d err = %v, want 2", version, err)
	}
}

func TestRetargetKeepsHistoricalClickAttribution(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	if err := link.Activate("camp-1", "spring", 1); err != nil {
		t.Fatalf("activate alias: %v", err)
	}
	if _, err := link.RecordClick("camp-1", "spring", "visitor-1", 10); err != nil {
		t.Fatalf("record first click: %v", err)
	}
	if err := link.Retarget("camp-1", "spring", "/summer", 20); err != nil {
		t.Fatalf("retarget alias: %v", err)
	}
	oldCount := link.ClickCountForTarget("camp-1", "spring", "/spring")
	newCount := link.ClickCountForTarget("camp-1", "spring", "/summer")
	if oldCount != 1 || newCount != 0 {
		t.Fatalf("old count = %d new count = %d, want 1 and 0", oldCount, newCount)
	}
	if _, err := link.RecordClick("camp-1", "spring", "visitor-2", 21); err != nil {
		t.Fatalf("record second click: %v", err)
	}
	if got := link.ClickCountForTarget("camp-1", "spring", "/summer"); got != 1 {
		t.Fatalf("new target count = %d, want 1", got)
	}
	if got := link.ClickCount("camp-1", "spring"); got != 2 {
		t.Fatalf("total count = %d, want 2", got)
	}
}

func TestSameVisitorDeduplicatedWithinWindow(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	if err := link.Activate("camp-1", "spring", 1); err != nil {
		t.Fatalf("activate alias: %v", err)
	}
	first, err := link.RecordClick("camp-1", "spring", "visitor-1", 10)
	if err != nil {
		t.Fatalf("first click: %v", err)
	}
	if !first.Counted {
		t.Fatalf("first click counted = false, want true")
	}
	second, err := link.RecordClick("camp-1", "spring", "visitor-1", 50)
	if err != nil {
		t.Fatalf("second click: %v", err)
	}
	if second.Counted {
		t.Fatalf("second click counted = true, want false")
	}
	if second.Reason != "duplicate" {
		t.Fatalf("second click reason = %q, want duplicate", second.Reason)
	}
	if got := link.ClickCount("camp-1", "spring"); got != 1 {
		t.Fatalf("click count = %d, want 1", got)
	}
}

func TestSameVisitorCountedInNextWindow(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	if err := link.Activate("camp-1", "spring", 1); err != nil {
		t.Fatalf("activate alias: %v", err)
	}
	first, err := link.RecordClick("camp-1", "spring", "visitor-1", 10)
	if err != nil || !first.Counted {
		t.Fatalf("first click = %+v err = %v, want counted", first, err)
	}
	second, err := link.RecordClick("camp-1", "spring", "visitor-1", 70)
	if err != nil {
		t.Fatalf("second click: %v", err)
	}
	if !second.Counted {
		t.Fatalf("second click counted = false, want true")
	}
	if got := link.ClickCount("camp-1", "spring"); got != 2 {
		t.Fatalf("click count = %d, want 2", got)
	}
}

func TestDifferentVisitorsCountedIndependently(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	if err := link.Activate("camp-1", "spring", 1); err != nil {
		t.Fatalf("activate alias: %v", err)
	}
	for _, visitor := range []string{"visitor-a", "visitor-b"} {
		result, err := link.RecordClick("camp-1", "spring", visitor, 10)
		if err != nil {
			t.Fatalf("record click %s: %v", visitor, err)
		}
		if !result.Counted {
			t.Fatalf("click %s counted = false, want true", visitor)
		}
	}
	if got := link.ClickCount("camp-1", "spring"); got != 2 {
		t.Fatalf("click count = %d, want 2", got)
	}
}

func TestExpiredLinkResolveFails(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	if err := link.Activate("camp-1", "spring", 1); err != nil {
		t.Fatalf("activate alias: %v", err)
	}
	if err := link.Expire("camp-1", "spring", 10); err != nil {
		t.Fatalf("expire alias: %v", err)
	}
	_, err := link.Resolve("camp-1", "spring", 11)
	if !errors.Is(err, impl.ErrLinkExpired) {
		t.Fatalf("resolve err = %v, want ErrLinkExpired", err)
	}
	state, stateErr := link.AliasState("camp-1", "spring")
	if stateErr != nil || state != impl.AliasStateExpired {
		t.Fatalf("state = %q err = %v, want expired", state, stateErr)
	}
}

func TestRecycleMovesExpiredLinkToRecycledState(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	if err := link.Activate("camp-1", "spring", 1); err != nil {
		t.Fatalf("activate alias: %v", err)
	}
	if err := link.Expire("camp-1", "spring", 10); err != nil {
		t.Fatalf("expire alias: %v", err)
	}
	if err := link.Recycle("camp-1", "spring", 20); err != nil {
		t.Fatalf("recycle alias: %v", err)
	}
	state, err := link.AliasState("camp-1", "spring")
	if err != nil {
		t.Fatalf("alias state: %v", err)
	}
	if state != impl.AliasStateRecycled {
		t.Fatalf("state = %q, want %q", state, impl.AliasStateRecycled)
	}
}

func TestRecycleRequiresExpiredState(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	if err := link.Activate("camp-1", "spring", 1); err != nil {
		t.Fatalf("activate alias: %v", err)
	}
	err := link.Recycle("camp-1", "spring", 5)
	if !errors.Is(err, impl.ErrAliasNotActive) {
		t.Fatalf("recycle err = %v, want ErrAliasNotActive", err)
	}
	state, stateErr := link.AliasState("camp-1", "spring")
	if stateErr != nil || state != impl.AliasStateActive {
		t.Fatalf("state = %q err = %v, want active", state, stateErr)
	}
}

func TestAliasCooldownAfterRecycle(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	if err := link.Activate("camp-1", "spring", 1); err != nil {
		t.Fatalf("activate alias: %v", err)
	}
	if err := link.Expire("camp-1", "spring", 10); err != nil {
		t.Fatalf("expire alias: %v", err)
	}
	if err := link.Recycle("camp-1", "spring", 20); err != nil {
		t.Fatalf("recycle alias: %v", err)
	}
	if err := link.ReserveAlias("camp-1", "spring", "/autumn", 50); !errors.Is(err, impl.ErrAliasCooldown) {
		t.Fatalf("reserve during cooldown err = %v, want ErrAliasCooldown", err)
	}
	if err := link.ReserveAlias("camp-1", "spring", "/autumn", 121); err != nil {
		t.Fatalf("reserve after cooldown: %v", err)
	}
	state, err := link.AliasState("camp-1", "spring")
	if err != nil || state != impl.AliasStateReserved {
		t.Fatalf("state = %q err = %v, want reserved", state, err)
	}
}

func TestAliasLimitPerCampaign(t *testing.T) {
	cfg := shortLinkConfig()
	cfg.AliasLimitPerCampaign = 2
	link := impl.NewMarketingShortLink(cfg)
	if err := link.ReserveAlias("camp-1", "one", "/one", 0); err != nil {
		t.Fatalf("reserve one: %v", err)
	}
	if err := link.ReserveAlias("camp-1", "two", "/two", 0); err != nil {
		t.Fatalf("reserve two: %v", err)
	}
	err := link.ReserveAlias("camp-1", "three", "/three", 0)
	if !errors.Is(err, impl.ErrAliasLimit) {
		t.Fatalf("third reserve err = %v, want ErrAliasLimit", err)
	}
	if _, stateErr := link.AliasState("camp-1", "three"); !errors.Is(stateErr, impl.ErrAliasNotFound) {
		t.Fatalf("state err = %v, want ErrAliasNotFound", stateErr)
	}
}

func TestConcurrentClicksSameVisitorCountOnce(t *testing.T) {
	link := impl.NewMarketingShortLink(shortLinkConfig())
	if err := link.ReserveAlias("camp-1", "spring", "/spring", 0); err != nil {
		t.Fatalf("reserve alias: %v", err)
	}
	if err := link.Activate("camp-1", "spring", 1); err != nil {
		t.Fatalf("activate alias: %v", err)
	}

	const workers = 8
	var wg sync.WaitGroup
	results := make(chan impl.ClickResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := link.RecordClick("camp-1", "spring", "visitor-1", 10)
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent click err = %v", err)
		}
	}
	counted := 0
	for result := range results {
		if result.Counted {
			counted++
		}
	}
	if counted != 1 {
		t.Fatalf("counted clicks = %d, want 1", counted)
	}
	if got := link.ClickCount("camp-1", "spring"); got != 1 {
		t.Fatalf("click count = %d, want 1", got)
	}
}
