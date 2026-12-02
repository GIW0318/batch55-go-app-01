package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-support-07"
)

func TestSelfCheckTicketCycleAndQuota(t *testing.T) {
	m := impl.NewSupportQaSample()
	if err := m.Plan("c1", []impl.StratumQuota{
		{Agent: "alice", Queue: "billing", Window: "morning", Limit: 1},
		{Agent: "bob", Queue: "billing", Window: "morning", Limit: 1},
		{Agent: "carol", Queue: "", Window: "morning", Limit: 5},
	}, 2); err != nil {
		t.Fatal(err)
	}
	if err := m.Plan("c1", nil, 1); !errors.Is(err, impl.ErrCycleExists) {
		t.Fatalf("duplicate plan = %v", err)
	}
	first, err := m.Sample("c1", impl.Ticket{ID: "T1", Agent: "alice", Queue: "billing", Window: "morning", Reopened: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Sample("c1", impl.Ticket{ID: "T1", Agent: "alice", Queue: "billing", Window: "morning", Reopened: true}); !errors.Is(err, impl.ErrTicketSampleDuplicate) {
		t.Fatalf("duplicate ticket = %v", err)
	}
	if _, err := m.Sample("c1", impl.Ticket{ID: "T3", Agent: "carol", Queue: "billing", Window: "morning"}); !errors.Is(err, impl.ErrStratumNotPlanned) {
		t.Fatalf("blank quota should not register: %v", err)
	}
	if _, err := m.Sample("c1", impl.Ticket{ID: "T2", Agent: "alice", Queue: "billing", Window: "morning"}); !errors.Is(err, impl.ErrStratumQuotaExceeded) {
		t.Fatalf("stratum quota = %v", err)
	}
	third, err := m.Sample("c1", impl.Ticket{ID: "T3", Agent: "bob", Queue: "billing", Window: "morning"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Sample("c1", impl.Ticket{ID: "T4", Agent: "alice", Queue: "billing", Window: "morning"}); !errors.Is(err, impl.ErrCycleQuotaExceeded) {
		t.Fatalf("cycle quota = %v", err)
	}
	if ids := m.CycleSamples("c1"); len(ids) != 2 || ids[0] != first || ids[1] != third {
		t.Fatalf("cycle order changed: %v", ids)
	}

	if err := m.Plan("c2", []impl.StratumQuota{{Agent: "alice", Queue: "billing", Window: "morning", Limit: 1}}, 1); err != nil {
		t.Fatal(err)
	}
	second, err := m.Sample("c2", impl.Ticket{ID: "T1", Agent: "alice", Queue: "billing", Window: "morning"})
	if err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatalf("sample id reused: %s", first)
	}
	t.Logf("sample c1=%s c2=%s", first, second)
}

func TestSelfCheckVersionChainSnapshotAndAppeals(t *testing.T) {
	m := impl.NewSupportQaSample()
	if err := m.Plan("c1", []impl.StratumQuota{{Agent: "alice", Queue: "billing", Window: "morning", Limit: 2}}, 2); err != nil {
		t.Fatal(err)
	}
	one, err := m.Sample("c1", impl.Ticket{ID: "T1", Agent: "alice", Queue: "billing", Window: "morning", Reopened: true})
	if err != nil {
		t.Fatal(err)
	}
	two, err := m.Sample("c1", impl.Ticket{ID: "T2", Agent: "alice", Queue: "billing", Window: "morning"})
	if err != nil {
		t.Fatal(err)
	}
	for i, sampleID := range []string{one, two} {
		ticketID := "T1"
		if i == 1 {
			ticketID = "T2"
		}
		if err := m.FreezeSnapshot(sampleID, impl.QaSnapshot{TicketID: ticketID, Agent: "alice", Queue: "billing", Body: "original", Reopened: i == 0, FrozenAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Score(one, "qa-carol", 70, "first", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Score(one, "qa-dave", 75, "second", time.Now()); err != nil {
		t.Fatal(err)
	}
	appealID, err := m.Appeal(one, "agent", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Score(one, "qa-erin", 80, "after appeal", time.Now()); !errors.Is(err, impl.ErrScoreClosed) {
		t.Fatalf("post-appeal score = %v", err)
	}
	if _, err := m.Review(appealID, "qa-carol", false, 91, "overturn", time.Now()); !errors.Is(err, impl.ErrReviewerIsScorer) {
		t.Fatalf("original scorer review = %v", err)
	}
	appeal, err := m.AppealInfo(appealID)
	if err != nil || appeal.State != impl.AppealStatePending || appeal.Reviewer != "" {
		t.Fatalf("rejected review changed appeal: %+v %v", appeal, err)
	}
	revision, err := m.Review(appealID, "qa-frank", false, 91, "overturn", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	versions := m.Versions(one)
	if len(versions) != 3 || versions[0].Points != 70 || versions[1].Points != 75 || revision.Version != 3 {
		t.Fatalf("version chain = %+v", versions)
	}
	snap, err := m.Snapshot(one)
	if err != nil || snap.Body != "original" || !snap.Reopened {
		t.Fatalf("snapshot changed = %+v %v", snap, err)
	}

	if _, err := m.Score(two, "qa-carol", 80, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	appealTwo, err := m.Appeal(two, "agent", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Review(appealTwo, "qa-grace", true, 0, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	t.Logf("versions sample=%s chain=%d; appeals reviewers sample1=qa-frank sample2=qa-grace", one, len(versions))
}

func TestSelfCheckAdjustAndConcurrency(t *testing.T) {
	m := impl.NewSupportQaSample()
	if err := m.Plan("c1", []impl.StratumQuota{
		{Agent: "alice", Queue: "billing", Window: "morning", Limit: 2},
		{Agent: "bob", Queue: "billing", Window: "morning", Limit: 1},
	}, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Sample("c1", impl.Ticket{ID: "A1", Agent: "alice", Queue: "billing", Window: "morning"}); err != nil {
		t.Fatal(err)
	}
	newLimit, err := m.AdjustRatio("c1", 6)
	if err != nil || newLimit != 6 {
		t.Fatalf("adjust = %d %v", newLimit, err)
	}
	for i := 0; i < 3; i++ {
		if _, err := m.Sample("c1", impl.Ticket{ID: "A" + string(rune('2'+i)), Agent: "alice", Queue: "billing", Window: "morning"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if _, err := m.Sample("c1", impl.Ticket{ID: "B" + string(rune('1'+i)), Agent: "bob", Queue: "billing", Window: "morning"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Sample("c1", impl.Ticket{ID: "A9", Agent: "alice", Queue: "billing", Window: "morning"}); !errors.Is(err, impl.ErrCycleQuotaExceeded) {
		t.Fatalf("post-adjust quota = %v", err)
	}

	race := impl.NewSupportQaSample()
	if err := race.Plan("r", []impl.StratumQuota{{Agent: "a", Queue: "q", Window: "w", Limit: 16}}, 1); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, duplicate := 0, 0
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := race.Sample("r", impl.Ticket{ID: "T", Agent: "a", Queue: "q", Window: "w"})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
			} else if errors.Is(err, impl.ErrTicketSampleDuplicate) {
				duplicate++
			}
		}()
	}
	wg.Wait()
	if ok != 1 || duplicate != 15 || len(race.CycleSamples("r")) != 1 {
		t.Fatalf("concurrency ok=%d duplicate=%d samples=%v", ok, duplicate, race.CycleSamples("r"))
	}
}
