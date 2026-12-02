package task_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-messaging-04"
)

var extraBase = time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)

func extraStore(t *testing.T) *impl.MessagingReminderOccurrence {
	t.Helper()
	return impl.NewMessagingReminderOccurrence()
}

func extraCreate(t *testing.T, s *impl.MessagingReminderOccurrence, id string, plan []time.Time) {
	t.Helper()
	if err := s.CreateReminder(id, plan, extraBase.Add(-2*time.Hour)); err != nil {
		t.Fatalf("CreateReminder(%q): %v", id, err)
	}
}

func extraGenerate(t *testing.T, s *impl.MessagingReminderOccurrence, id string, until time.Time) []impl.Occurrence {
	t.Helper()
	occurrences, err := s.GenerateOccurrences(id, until)
	if err != nil {
		t.Fatalf("GenerateOccurrences(%q): %v", id, err)
	}
	return occurrences
}

func TestExtraMarkMissedAcrossDowntimeWindow(t *testing.T) {
	s := extraStore(t)
	plan := []time.Time{
		extraBase.Add(30 * time.Minute), // 09:30
		extraBase.Add(60 * time.Minute), // 10:00
		extraBase.Add(90 * time.Minute), // 10:30
	}
	extraCreate(t, s, "R-window", plan)
	all := extraGenerate(t, s, "R-window", extraBase.Add(120*time.Minute))
	if len(all) != 3 {
		t.Fatalf("generated = %d, want 3", len(all))
	}

	recoveredAt := extraBase.Add(120 * time.Minute) // 11:00 restart
	missed, err := s.MarkMissed("R-window", recoveredAt)
	if err != nil {
		t.Fatalf("MarkMissed: %v", err)
	}
	if len(missed) != 3 {
		t.Fatalf("missed = %v, want all 3 occurrences", missed)
	}
	for i, wantID := range []string{all[0].ID, all[1].ID, all[2].ID} {
		if missed[i] != wantID {
			t.Fatalf("missed[%d] = %q, want chronological %q (full=%v)", i, missed[i], wantID, missed)
		}
		info, err := s.OccurrenceInfo(wantID)
		if err != nil {
			t.Fatalf("OccurrenceInfo(%q): %v", wantID, err)
		}
		if info.Status != impl.OccurrenceMissed {
			t.Fatalf("%s status = %q, want missed", wantID, info.Status)
		}
		if count, _ := s.TriggerCount(wantID); count != 0 {
			t.Fatalf("missed %s trigger count = %d, want 0", wantID, count)
		}
		if err := s.Trigger(wantID, recoveredAt.Add(time.Minute)); !errors.Is(err, impl.ErrOccurrenceNotPending) {
			t.Fatalf("Trigger missed %s err = %v, want ErrOccurrenceNotPending", wantID, err)
		}
	}

	state, err := s.ReminderState("R-window")
	if err != nil {
		t.Fatalf("ReminderState: %v", err)
	}
	if state != impl.ReminderExpired {
		t.Fatalf("state = %q, want expired after whole window missed", state)
	}

	// Sweep is idempotent and generation never recreates missed slots.
	again, err := s.MarkMissed("R-window", recoveredAt.Add(time.Hour))
	if err != nil {
		t.Fatalf("second MarkMissed: %v", err)
	}
	if len(again) != 0 {
		t.Fatalf("second sweep marked %v, want nothing", again)
	}
	regen := extraGenerate(t, s, "R-window", extraBase.Add(3*time.Hour))
	if len(regen) != 3 {
		t.Fatalf("regen len = %d, want 3 same instances", len(regen))
	}
	if len(s.OccurrenceList("R-window")) != 3 {
		t.Fatalf("OccurrenceList len = %d, want 3", len(s.OccurrenceList("R-window")))
	}
}

func TestExtraRescheduleRejectsPastAndPreservesInstances(t *testing.T) {
	s := extraStore(t)
	now := extraBase
	extraCreate(t, s, "R-plan", []time.Time{now.Add(time.Hour)})

	err := s.Reschedule("R-plan", []time.Time{now.Add(-time.Minute)}, now)
	if !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("Reschedule to past err = %v, want ErrInvalidArgument", err)
	}
	if err := s.Reschedule("R-plan", []time.Time{now.Add(2 * time.Hour), now.Add(time.Hour)}, now); !errors.Is(err, impl.ErrInvalidSchedule) {
		t.Fatalf("Reschedule unsorted err = %v, want ErrInvalidSchedule", err)
	}
	if err := s.Reschedule("R-missing", []time.Time{now.Add(time.Hour)}, now); !errors.Is(err, impl.ErrReminderNotFound) {
		t.Fatalf("Reschedule missing err = %v, want ErrReminderNotFound", err)
	}

	// The rejected reschedule left the original plan in place.
	old := extraGenerate(t, s, "R-plan", now.Add(2*time.Hour))
	if len(old) != 1 || !old[0].ScheduledAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("after rejected reschedule batch = %+v", old)
	}

	// A valid later reschedule rewrites only the definition; the existing
	// instance keeps its original scheduled moment.
	if err := s.Reschedule("R-plan", []time.Time{now.Add(3 * time.Hour)}, now.Add(30*time.Minute)); err != nil {
		t.Fatalf("valid Reschedule: %v", err)
	}
	fresh := extraGenerate(t, s, "R-plan", now.Add(4*time.Hour))
	if len(fresh) != 1 || !fresh[0].ScheduledAt.Equal(now.Add(3*time.Hour)) {
		t.Fatalf("generate after reschedule = %+v, want only the new plan slot", fresh)
	}
	infos := s.OccurrenceList("R-plan")
	if len(infos) != 2 {
		t.Fatalf("OccurrenceList len = %d, want 2", len(infos))
	}
	if !infos[0].ScheduledAt.Equal(now.Add(time.Hour)) || infos[0].Status != impl.OccurrencePending {
		t.Fatalf("old instance mutated: %+v", infos[0])
	}
	if !infos[1].ScheduledAt.Equal(now.Add(3*time.Hour)) || infos[1].Status != impl.OccurrencePending {
		t.Fatalf("new instance wrong: %+v", infos[1])
	}
}

func TestExtraDoubleSnoozeGuard(t *testing.T) {
	s := extraStore(t)
	t0 := extraBase
	extraCreate(t, s, "R-snooze", []time.Time{t0})
	root := extraGenerate(t, s, "R-snooze", t0.Add(time.Hour))[0]
	if err := s.Trigger(root.ID, t0.Add(time.Minute)); err != nil {
		t.Fatalf("Trigger root: %v", err)
	}
	firstChild, err := s.Snooze(root.ID, t0.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("first Snooze: %v", err)
	}

	if _, err := s.Snooze(root.ID, t0.Add(20*time.Minute)); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("second Snooze on original err = %v, want ErrInvalidTransition", err)
	}
	chain, err := s.Lineage(firstChild)
	if err != nil {
		t.Fatalf("Lineage(child): %v", err)
	}
	if want := []string{root.ID, firstChild}; !equalStrings(chain, want) {
		t.Fatalf("chain after double-snooze = %v, want %v", chain, want)
	}
	if got := len(s.OccurrenceList("R-snooze")); got != 2 {
		t.Fatalf("OccurrenceList len = %d, want 2 (no second chain)", got)
	}

	// A pending derived occurrence cannot be snoozed before trigger either.
	if _, err := s.Snooze(firstChild, t0.Add(11*time.Minute)); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("Snooze pending child err = %v, want ErrInvalidTransition", err)
	}
	if err := s.Trigger(firstChild, t0.Add(11*time.Minute)); err != nil {
		t.Fatalf("Trigger child: %v", err)
	}
	secondChild, err := s.Snooze(firstChild, t0.Add(20*time.Minute))
	if err != nil {
		t.Fatalf("Snooze child: %v", err)
	}
	if _, err := s.Snooze(firstChild, t0.Add(25*time.Minute)); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("second Snooze on child err = %v, want ErrInvalidTransition", err)
	}
	chain, err = s.Lineage(secondChild)
	if err != nil {
		t.Fatalf("Lineage(leaf): %v", err)
	}
	if want := []string{root.ID, firstChild, secondChild}; !equalStrings(chain, want) {
		t.Fatalf("chain = %v, want %v", chain, want)
	}
	if got := len(s.OccurrenceList("R-snooze")); got != 3 {
		t.Fatalf("OccurrenceList len = %d, want 3", got)
	}
}

func TestExtraSnoozeDerivedKeepsOwnCount(t *testing.T) {
	s := extraStore(t)
	t0 := extraBase
	extraCreate(t, s, "R-derive", []time.Time{t0})
	root := extraGenerate(t, s, "R-derive", t0.Add(time.Hour))[0]
	if err := s.Trigger(root.ID, t0.Add(time.Minute)); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	childID, err := s.Snooze(root.ID, t0.Add(15*time.Minute))
	if err != nil {
		t.Fatalf("Snooze: %v", err)
	}
	child, err := s.OccurrenceInfo(childID)
	if err != nil {
		t.Fatalf("OccurrenceInfo child: %v", err)
	}
	if child.Status != impl.OccurrencePending || child.TriggeredAt != (time.Time{}) {
		t.Fatalf("derived copied trigger state: %+v", child)
	}
	if count, err := s.TriggerCount(childID); err != nil || count != 0 {
		t.Fatalf("derived count = %d, err=%v, want 0", count, err)
	}
	if count, _ := s.TriggerCount(root.ID); count != 1 {
		t.Fatalf("root count = %d, want 1", count)
	}
}

func TestExtraCompleteGuardsAndPausedFlow(t *testing.T) {
	s := extraStore(t)
	now := extraBase
	extraCreate(t, s, "R-done", []time.Time{now.Add(-2 * time.Hour), now.Add(2 * time.Hour)})
	occs := extraGenerate(t, s, "R-done", now.Add(3*time.Hour))

	if err := s.Pause("R-done"); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	cancelled, err := s.Complete("R-done", now)
	if err != nil {
		t.Fatalf("Complete from paused: %v", err)
	}
	if len(cancelled) != 1 || cancelled[0] != occs[1].ID {
		t.Fatalf("cancelled = %v, want [%s]", cancelled, occs[1].ID)
	}
	state, _ := s.ReminderState("R-done")
	if state != impl.ReminderCompleted {
		t.Fatalf("state = %q, want completed", state)
	}
	if _, err := s.Complete("R-done", now.Add(time.Minute)); !errors.Is(err, impl.ErrReminderCompleted) {
		t.Fatalf("second Complete err = %v, want ErrReminderCompleted", err)
	}
	if err := s.Pause("R-done"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("Pause completed err = %v, want ErrInvalidTransition", err)
	}

	extraCreate(t, s, "R-double", []time.Time{now.Add(time.Hour)})
	if _, err := s.Complete("R-double", now); err != nil {
		t.Fatalf("first Complete: %v", err)
	}
	if _, err := s.Complete("R-double", now); !errors.Is(err, impl.ErrReminderCompleted) {
		t.Fatalf("double Complete err = %v, want ErrReminderCompleted", err)
	}
	if _, err := s.Complete("R-missing", now); !errors.Is(err, impl.ErrReminderNotFound) {
		t.Fatalf("Complete missing err = %v, want ErrReminderNotFound", err)
	}
}

func TestExtraCompleteLeavesPastPendingForRecovery(t *testing.T) {
	s := extraStore(t)
	now := extraBase // 09:00
	extraCreate(t, s, "R-past", []time.Time{now.Add(-time.Hour), now.Add(time.Hour)})
	occs := extraGenerate(t, s, "R-past", now.Add(2*time.Hour))

	cancelled, err := s.Complete("R-past", now)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if len(cancelled) != 1 || cancelled[0] != occs[1].ID {
		t.Fatalf("cancelled = %v, want only future %s", cancelled, occs[1].ID)
	}
	past, err := s.OccurrenceInfo(occs[0].ID)
	if err != nil {
		t.Fatalf("past info: %v", err)
	}
	if past.Status != impl.OccurrencePending {
		t.Fatalf("past-due pending after Complete = %q, want still pending for MarkMissed", past.Status)
	}
	missed, err := s.MarkMissed("R-past", now.Add(time.Minute))
	if err != nil {
		t.Fatalf("MarkMissed: %v", err)
	}
	if len(missed) != 1 || missed[0] != occs[0].ID {
		t.Fatalf("recovery missed = %v, want [%s]", missed, occs[0].ID)
	}
}

func TestExtraRecoveryRunbookWithSnapshotRestore(t *testing.T) {
	s := extraStore(t)
	day := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	plan := []time.Time{day.Add(9*time.Hour + 30*time.Minute), day.Add(10 * time.Hour), day.Add(10*time.Hour + 30*time.Minute)}
	if err := s.CreateReminder("R-run", plan, day.Add(8*time.Hour)); err != nil {
		t.Fatalf("Create: %v", err)
	}
	occs := extraGenerate(t, s, "R-run", day.Add(11*time.Hour))
	if len(occs) != 3 {
		t.Fatalf("generate len = %d", len(occs))
	}
	o930, o1000, o1030 := occs[0].ID, occs[1].ID, occs[2].ID

	// 09:30 the first occurrence fires once; then the process crashes 09:35.
	if err := s.Trigger(o930, day.Add(9*time.Hour+30*time.Minute)); err != nil {
		t.Fatalf("Trigger o930: %v", err)
	}
	snapshot, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}

	// 11:00 restart into a fresh process (fresh store, restored books).
	restarted := extraStore(t)
	if err := restarted.Restore(snapshot); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	// Step 1 of recovery: sweep due untriggered occurrences in time order.
	missed, err := restarted.MarkMissed("R-run", day.Add(11*time.Hour))
	if err != nil {
		t.Fatalf("MarkMissed after restart: %v", err)
	}
	if want := []string{o1000, o1030}; !equalStrings(missed, want) {
		t.Fatalf("missed = %v, want %v", missed, want)
	}

	// Step 2: generation only returns/materializes plan slots; no duplicates.
	batch := extraGenerate(t, restarted, "R-run", day.Add(12*time.Hour))
	if len(batch) != 3 {
		t.Fatalf("post-recovery generate len = %d, want 3", len(batch))
	}

	// Step 3: scanner replay must not re-trigger the 09:30 occurrence.
	if err := restarted.Trigger(o930, day.Add(11*time.Hour+1*time.Minute)); err != nil {
		t.Fatalf("replay Trigger o930: %v", err)
	}
	count, err := restarted.TriggerCount(o930)
	if err != nil || count != 1 {
		t.Fatalf("o930 count = %d err=%v, want 1", count, err)
	}
	info, err := restarted.OccurrenceInfo(o930)
	if err != nil {
		t.Fatalf("info o930: %v", err)
	}
	if !info.TriggeredAt.Equal(day.Add(9*time.Hour+30*time.Minute)) || info.Status != impl.OccurrenceTriggered {
		t.Fatalf("o930 replay changed record: %+v", info)
	}
	// The two downtime occurrences are missed and never fire.
	for _, id := range []string{o1000, o1030} {
		if err := restarted.Trigger(id, day.Add(11*time.Hour+2*time.Minute)); !errors.Is(err, impl.ErrOccurrenceNotPending) {
			t.Fatalf("Trigger %s after recovery err = %v, want ErrOccurrenceNotPending", id, err)
		}
	}

	// A second snapshot after recovery round-trips the reconciled state.
	finalSnapshot, err := restarted.Snapshot()
	if err != nil {
		t.Fatalf("final Snapshot: %v", err)
	}
	again := extraStore(t)
	if err := again.Restore(finalSnapshot); err != nil {
		t.Fatalf("second Restore: %v", err)
	}
	for _, tc := range []struct {
		id    string
		state impl.OccurrenceStatus
		count int
	}{
		{o930, impl.OccurrenceTriggered, 1},
		{o1000, impl.OccurrenceMissed, 0},
		{o1030, impl.OccurrenceMissed, 0},
	} {
		info, err := again.OccurrenceInfo(tc.id)
		if err != nil {
			t.Fatalf("restored info %s: %v", tc.id, err)
		}
		if info.Status != tc.state {
			t.Fatalf("%s status = %q, want %q", tc.id, info.Status, tc.state)
		}
		count, err := again.TriggerCount(tc.id)
		if err != nil || count != tc.count {
			t.Fatalf("%s count = %d err=%v, want %d", tc.id, count, err, tc.count)
		}
	}
	state, err := again.ReminderState("R-run")
	if err != nil || state != impl.ReminderExpired {
		t.Fatalf("restored reminder state = %q err=%v, want expired", state, err)
	}
}

func TestExtraSnapshotRestoreLineageChain(t *testing.T) {
	s := extraStore(t)
	t0 := extraBase
	extraCreate(t, s, "R-chain", []time.Time{t0})
	root := extraGenerate(t, s, "R-chain", t0.Add(time.Hour))[0]
	if err := s.Trigger(root.ID, t0.Add(time.Minute)); err != nil {
		t.Fatalf("trigger root: %v", err)
	}
	child1, err := s.Snooze(root.ID, t0.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("snooze root: %v", err)
	}
	if err := s.Trigger(child1, t0.Add(11*time.Minute)); err != nil {
		t.Fatalf("trigger child1: %v", err)
	}
	child2, err := s.Snooze(child1, t0.Add(20*time.Minute))
	if err != nil {
		t.Fatalf("snooze child1: %v", err)
	}
	if err := s.Trigger(child2, t0.Add(21*time.Minute)); err != nil {
		t.Fatalf("trigger child2: %v", err)
	}

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	r := extraStore(t)
	if err := r.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	chain, err := r.Lineage(child2)
	if err != nil {
		t.Fatalf("Lineage after restore: %v", err)
	}
	if want := []string{root.ID, child1, child2}; !equalStrings(chain, want) {
		t.Fatalf("restored lineage = %v, want %v", chain, want)
	}
	wantStates := map[string]impl.OccurrenceStatus{
		root.ID: impl.OccurrenceSnoozed,
		child1:  impl.OccurrenceSnoozed,
		child2:  impl.OccurrenceTriggered,
	}
	for id, wantStatus := range wantStates {
		info, err := r.OccurrenceInfo(id)
		if err != nil {
			t.Fatalf("info %s: %v", id, err)
		}
		if info.Status != wantStatus {
			t.Fatalf("%s status = %q, want %q", id, info.Status, wantStatus)
		}
		count, err := r.TriggerCount(id)
		if err != nil || count != 1 {
			t.Fatalf("%s count = %d err=%v, want 1", id, count, err)
		}
	}
	if err := r.Trigger(child2, t0.Add(30*time.Minute)); err != nil {
		t.Fatalf("replay trigger after restore: %v", err)
	}
	if count, _ := r.TriggerCount(child2); count != 1 {
		t.Fatalf("child2 count after replay = %d, want 1", count)
	}

	// The sequence counter is restored: a new snooze gets a fresh unique id
	// and extends the same chain.
	child3, err := r.Snooze(child2, t0.Add(40*time.Minute))
	if err != nil {
		t.Fatalf("Snooze after restore: %v", err)
	}
	if child3 == child2 || child3 == child1 || child3 == root.ID {
		t.Fatalf("new derived id %q collides with existing chain", child3)
	}
	chain, err = r.Lineage(child3)
	if err != nil {
		t.Fatalf("Lineage child3: %v", err)
	}
	if want := []string{root.ID, child1, child2, child3}; !equalStrings(chain, want) {
		t.Fatalf("extended chain = %v, want %v", chain, want)
	}
	if got := len(r.OccurrenceList("R-chain")); got != 4 {
		t.Fatalf("list len after post-restore snooze = %d, want 4", got)
	}
}

func TestExtraConcurrentSnoozeAdvancesChainOnce(t *testing.T) {
	s := extraStore(t)
	t0 := extraBase
	extraCreate(t, s, "R-conc-snooze", []time.Time{t0})
	root := extraGenerate(t, s, "R-conc-snooze", t0.Add(time.Hour))[0]
	if err := s.Trigger(root.ID, t0.Add(time.Minute)); err != nil {
		t.Fatalf("Trigger: %v", err)
	}

	const workers = 32
	var wg sync.WaitGroup
	type result struct {
		id  string
		err error
	}
	results := make(chan result, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id, err := s.Snooze(root.ID, t0.Add(time.Duration(15+i)*time.Minute))
			results <- result{id: id, err: err}
		}(i)
	}
	wg.Wait()
	close(results)

	winners := 0
	var winnerID string
	for res := range results {
		if res.err == nil {
			winners++
			winnerID = res.id
		} else if !errors.Is(res.err, impl.ErrInvalidTransition) {
			t.Fatalf("unexpected Snooze error: %v", res.err)
		}
	}
	if winners != 1 {
		t.Fatalf("snooze winners = %d, want exactly 1", winners)
	}
	if winnerID == "" || winnerID == root.ID {
		t.Fatalf("winner id invalid: %q", winnerID)
	}
	chain, err := s.Lineage(winnerID)
	if err != nil {
		t.Fatalf("Lineage winner: %v", err)
	}
	if want := []string{root.ID, winnerID}; !equalStrings(chain, want) {
		t.Fatalf("chain = %v, want %v", chain, want)
	}
	if got := len(s.OccurrenceList("R-conc-snooze")); got != 2 {
		t.Fatalf("OccurrenceList len = %d, want 2", got)
	}
}

func TestExtraTripleCorrespondenceAndLookupErrors(t *testing.T) {
	s := extraStore(t)
	t0 := extraBase
	plan := []time.Time{t0, t0.Add(30 * time.Minute), t0.Add(60 * time.Minute)}
	extraCreate(t, s, "R-triple", plan)
	occs := extraGenerate(t, s, "R-triple", t0.Add(2*time.Hour))

	for i, occ := range occs {
		info, err := s.OccurrenceInfo(occ.ID)
		if err != nil {
			t.Fatalf("OccurrenceInfo[%d]: %v", i, err)
		}
		if info.ReminderID != "R-triple" || !info.ScheduledAt.Equal(plan[i]) {
			t.Fatalf("occ[%d] correspondence broken: %+v plan=%v", i, info, plan[i])
		}
		if count, _ := s.TriggerCount(occ.ID); count != 0 {
			t.Fatalf("occ[%d] initial count = %d, want 0", i, count)
		}
		if err := s.Trigger(occ.ID, plan[i]); err != nil {
			t.Fatalf("Trigger occ[%d]: %v", i, err)
		}
		if count, _ := s.TriggerCount(occ.ID); count != 1 {
			t.Fatalf("occ[%d] count = %d, want 1", i, count)
		}
		info, _ = s.OccurrenceInfo(occ.ID)
		if !info.TriggeredAt.Equal(plan[i]) || info.Status != impl.OccurrenceTriggered {
			t.Fatalf("occ[%d] trigger record wrong: %+v", i, info)
		}
	}

	for _, id := range []string{"O-missing", ""} {
		if _, err := s.OccurrenceInfo(id); !errors.Is(err, impl.ErrOccurrenceNotFound) {
			t.Fatalf("OccurrenceInfo(%q) err = %v", id, err)
		}
		if _, err := s.Lineage(id); !errors.Is(err, impl.ErrOccurrenceNotFound) {
			t.Fatalf("Lineage(%q) err = %v", id, err)
		}
		if _, err := s.TriggerCount(id); !errors.Is(err, impl.ErrOccurrenceNotFound) {
			t.Fatalf("TriggerCount(%q) err = %v", id, err)
		}
		if err := s.Trigger(id, t0); !errors.Is(err, impl.ErrOccurrenceNotFound) {
			t.Fatalf("Trigger(%q) err = %v", id, err)
		}
	}
	if _, err := s.GenerateOccurrences("R-nope", t0); !errors.Is(err, impl.ErrReminderNotFound) {
		t.Fatalf("Generate missing err = %v", err)
	}
	if _, err := s.MarkMissed("R-nope", t0); !errors.Is(err, impl.ErrReminderNotFound) {
		t.Fatalf("MarkMissed missing err = %v", err)
	}
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrSnapshotCorrupt) {
		t.Fatalf("Restore bad json err = %v, want ErrSnapshotCorrupt", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrSnapshotCorrupt) {
		t.Fatalf("Restore nil err = %v, want ErrSnapshotCorrupt", err)
	}
}

func TestExtraTimelineFaultPageReplay(t *testing.T) {
	// The duty-manual page records three failures; each is replayed against
	// the fixed ledger and asserted not to recur.
	day := time.Date(2026, 5, 12, 9, 0, 0, 0, time.UTC)

	t.Run("nineCompleteCancelsTenPop", func(t *testing.T) {
		s := extraStore(t)
		extraCreate(t, s, "R-meeting", []time.Time{day.Add(30 * time.Minute), day.Add(60 * time.Minute)})
		occs := extraGenerate(t, s, "R-meeting", day.Add(3*time.Hour))
		cancelled, err := s.Complete("R-meeting", day) // 09:00 user clicks complete
		if err != nil {
			t.Fatalf("Complete: %v", err)
		}
		if len(cancelled) != 2 {
			t.Fatalf("cancelled = %v, want 09:30 and 10:00", cancelled)
		}
		if err := s.Trigger(occs[1].ID, day.Add(60*time.Minute)); !errors.Is(err, impl.ErrOccurrenceNotPending) {
			t.Fatalf("10:00 reminder still fires after complete: err=%v", err)
		}
	})

	t.Run("tenFiveSnoozeKeepsOrigin", func(t *testing.T) {
		s := extraStore(t)
		extraCreate(t, s, "R-meeting2", []time.Time{day.Add(60 * time.Minute)})
		ten := extraGenerate(t, s, "R-meeting2", day.Add(2*time.Hour))[0]
		if err := s.Trigger(ten.ID, day.Add(60*time.Minute)); err != nil { // 10:00 pop
			t.Fatalf("Trigger 10:00: %v", err)
		}
		elevenFive := day.Add(65 * time.Minute) // 10:05 snooze
		derived, err := s.Snooze(ten.ID, elevenFive)
		if err != nil {
			t.Fatalf("Snooze: %v", err)
		}
		original, _ := s.OccurrenceInfo(ten.ID)
		if original.Status != impl.OccurrenceSnoozed || original.SnoozedTo != derived {
			t.Fatalf("original record overwritten/lost: %+v", original)
		}
		chain, err := s.Lineage(derived)
		if err != nil {
			t.Fatalf("Lineage: %v", err)
		}
		if want := []string{ten.ID, derived}; !equalStrings(chain, want) {
			t.Fatalf("lineage = %v, want %v (origin must remain traceable)", chain, want)
		}
	})

	t.Run("elevenRestartNoRetrigger", func(t *testing.T) {
		s := extraStore(t)
		extraCreate(t, s, "R-nine-thirty", []time.Time{day.Add(30 * time.Minute)})
		nineThirty := extraGenerate(t, s, "R-nine-thirty", day.Add(2*time.Hour))[0]
		if err := s.Trigger(nineThirty.ID, day.Add(30*time.Minute)); err != nil { // first fire 09:30
			t.Fatalf("Trigger: %v", err)
		}
		data, err := s.Snapshot()
		if err != nil {
			t.Fatalf("Snapshot: %v", err)
		}
		restarted := extraStore(t) // 11:00 service restart
		if err := restarted.Restore(data); err != nil {
			t.Fatalf("Restore: %v", err)
		}
		if err := restarted.Trigger(nineThirty.ID, day.Add(120*time.Minute)); err != nil { // scanner replay
			t.Fatalf("scanner replay after restart: %v", err)
		}
		count, _ := restarted.TriggerCount(nineThirty.ID)
		if count != 1 {
			t.Fatalf("count after restart replay = %d, want 1", count)
		}
		info, _ := restarted.OccurrenceInfo(nineThirty.ID)
		if !info.TriggeredAt.Equal(day.Add(30 * time.Minute)) {
			t.Fatalf("first trigger time lost: %v", info.TriggeredAt)
		}
	})
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
