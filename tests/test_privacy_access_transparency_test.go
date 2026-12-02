package task

import (
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-privacy-08"
)

func privacyEntry(accessID string, at time.Time, subjects ...impl.SubjectRef) impl.AccessEntry {
	return impl.AccessEntry{
		AccessID: accessID,
		Subjects: subjects,
		ActorID:  "agent-7",
		Purpose:  "support investigation",
		At:       at,
		Location: "Shanghai",
	}
}

func TestRecordAccessCreatesOneEntry(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	entry := privacyEntry("acc-1", at, impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}})

	id, err := p.RecordAccess(entry)
	if err != nil {
		t.Fatalf("record access: %v", err)
	}
	if id == "" {
		t.Fatalf("recorded access id is empty")
	}
	if got := p.EntryCount(); got != 1 {
		t.Fatalf("entry count = %d, want 1", got)
	}
	stored, err := p.Entry(id)
	if err != nil {
		t.Fatalf("read recorded entry: %v", err)
	}
	if stored.AccessID != "acc-1" || stored.ActorID != "agent-7" || !stored.At.Equal(at) {
		t.Fatalf("stored entry = %#v, want access acc-1 by agent-7 at %v", stored, at)
	}
}

func TestDuplicateAccessIDIsIdempotent(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	first, err := p.RecordAccess(privacyEntry("acc-9", at, impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}}))
	if err != nil {
		t.Fatalf("first record: %v", err)
	}
	second, err := p.RecordAccess(privacyEntry("acc-9", at.Add(time.Hour), impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice Changed"}}))
	if err != nil {
		t.Fatalf("duplicate record: %v", err)
	}
	if first != second {
		t.Fatalf("duplicate access ids differ: %q vs %q", first, second)
	}
	if got := p.EntryCount(); got != 1 {
		t.Fatalf("entry count after duplicate = %d, want 1", got)
	}
	stored, err := p.Entry(first)
	if err != nil {
		t.Fatalf("read entry: %v", err)
	}
	if stored.Subjects[0].Fields["name"] != "Alice" {
		t.Fatalf("duplicate write mutated the original entry: %#v", stored.Subjects[0])
	}
}

func TestQueryBySubjectFiltersOthers(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	idA, err := p.RecordAccess(privacyEntry("acc-a", at, impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}}))
	if err != nil {
		t.Fatalf("record A entry: %v", err)
	}
	if _, err := p.RecordAccess(privacyEntry("acc-b", at.Add(time.Minute), impl.SubjectRef{SubjectID: "B", Fields: map[string]string{"name": "Bob"}})); err != nil {
		t.Fatalf("record B entry: %v", err)
	}
	entries, err := p.QueryBySubject("A")
	if err != nil {
		t.Fatalf("query subject A: %v", err)
	}
	if len(entries) != 1 || entries[0].ID != idA {
		t.Fatalf("query subject A = %#v, want only entry %s", entries, idA)
	}
}

func TestSharedAccessNotSplitInQuery(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	entry := privacyEntry("acc-shared", at,
		impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}},
		impl.SubjectRef{SubjectID: "B", Fields: map[string]string{"name": "Bob"}},
	)
	if _, err := p.RecordAccess(entry); err != nil {
		t.Fatalf("record shared entry: %v", err)
	}
	entries, err := p.QueryBySubject("A")
	if err != nil {
		t.Fatalf("query subject A: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("query subject A returned %d entries, want 1 shared entry", len(entries))
	}
	if len(entries[0].Subjects) != 2 {
		t.Fatalf("shared entry subject count = %d, want 2", len(entries[0].Subjects))
	}
	view, err := p.BuildDisclosureView("A", at.Add(time.Hour))
	if err != nil {
		t.Fatalf("build view for A: %v", err)
	}
	if len(view.Items) != 1 || view.Items[0].AccessCount != 1 {
		t.Fatalf("view items = %#v, want one item counted once", view.Items)
	}
}

func TestDisclosureMasksThirdPartyFields(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	entry := privacyEntry("acc-shared", at,
		impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice", "email": "alice@example.com"}},
		impl.SubjectRef{SubjectID: "B", Fields: map[string]string{"name": "Bob", "email": "bob@example.com", "phone": "13800000000"}},
	)
	if _, err := p.RecordAccess(entry); err != nil {
		t.Fatalf("record shared entry: %v", err)
	}
	view, err := p.BuildDisclosureView("A", at.Add(time.Hour))
	if err != nil {
		t.Fatalf("build view for A: %v", err)
	}
	if len(view.Items) != 1 || len(view.Items[0].Subjects) != 2 {
		t.Fatalf("view item subjects = %#v, want two subjects", view.Items)
	}
	var third impl.DisclosedSubject
	found := false
	for _, subject := range view.Items[0].Subjects {
		if !subject.Self {
			third = subject
			found = true
		}
	}
	if !found {
		t.Fatalf("view has no third-party subject: %#v", view.Items[0].Subjects)
	}
	if third.SubjectID != impl.MaskedValue {
		t.Fatalf("third-party subject id = %q, want %q", third.SubjectID, impl.MaskedValue)
	}
	if len(third.Fields) != 3 {
		t.Fatalf("third-party field count = %d, want 3 masked fields", len(third.Fields))
	}
	for name, value := range third.Fields {
		if value != impl.MaskedValue {
			t.Fatalf("third-party field %q = %q, want %q", name, value, impl.MaskedValue)
		}
	}
}

func TestDisclosureKeepsOwnIdentifiers(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	entry := privacyEntry("acc-shared", at,
		impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice", "email": "alice@example.com"}},
		impl.SubjectRef{SubjectID: "B", Fields: map[string]string{"name": "Bob"}},
	)
	if _, err := p.RecordAccess(entry); err != nil {
		t.Fatalf("record shared entry: %v", err)
	}
	view, err := p.BuildDisclosureView("A", at.Add(time.Hour))
	if err != nil {
		t.Fatalf("build view for A: %v", err)
	}
	var own impl.DisclosedSubject
	found := false
	for _, subject := range view.Items[0].Subjects {
		if subject.Self {
			own = subject
			found = true
		}
	}
	if !found {
		t.Fatalf("view has no self subject: %#v", view.Items[0].Subjects)
	}
	if own.SubjectID != "A" || own.Fields["name"] != "Alice" || own.Fields["email"] != "alice@example.com" {
		t.Fatalf("own subject projection = %#v, want A with original fields", own)
	}
}

func TestFreezeHidesEntryFromView(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	entry := privacyEntry("acc-frozen", at, impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}})
	entry.Investigation = true
	id, err := p.RecordAccess(entry)
	if err != nil {
		t.Fatalf("record entry: %v", err)
	}
	if err := p.ApplyInvestigationFreeze([]string{id}, at.Add(24*time.Hour), "CASE-1"); err != nil {
		t.Fatalf("apply freeze: %v", err)
	}
	view, err := p.BuildDisclosureView("A", at.Add(time.Hour))
	if err != nil {
		t.Fatalf("build view during freeze: %v", err)
	}
	if len(view.Items) != 0 {
		t.Fatalf("view items during freeze = %#v, want none", view.Items)
	}
	state, err := p.FreezeStatus(id, at.Add(time.Hour))
	if err != nil {
		t.Fatalf("freeze status: %v", err)
	}
	if state != impl.FreezeActive {
		t.Fatalf("freeze state = %q, want %q", state, impl.FreezeActive)
	}
}

func TestFreezeOnlyHidesFrozenEntry(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	frozenEntry := privacyEntry("acc-frozen", at, impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}})
	frozenEntry.Investigation = true
	frozenID, err := p.RecordAccess(frozenEntry)
	if err != nil {
		t.Fatalf("record frozen entry: %v", err)
	}
	visibleID, err := p.RecordAccess(privacyEntry("acc-visible", at.Add(time.Minute), impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}}))
	if err != nil {
		t.Fatalf("record visible entry: %v", err)
	}
	if err := p.ApplyInvestigationFreeze([]string{frozenID}, at.Add(24*time.Hour), "CASE-2"); err != nil {
		t.Fatalf("apply freeze: %v", err)
	}
	view, err := p.BuildDisclosureView("A", at.Add(time.Hour))
	if err != nil {
		t.Fatalf("build view: %v", err)
	}
	if len(view.Items) != 1 || view.Items[0].EntryID != visibleID {
		t.Fatalf("view items = %#v, want only %s", view.Items, visibleID)
	}
}

func TestFreezeExpiresWithoutManualAction(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	entry := privacyEntry("acc-frozen", at, impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}})
	entry.Investigation = true
	id, err := p.RecordAccess(entry)
	if err != nil {
		t.Fatalf("record entry: %v", err)
	}
	until := at.Add(2 * time.Hour)
	if err := p.ApplyInvestigationFreeze([]string{id}, until, "CASE-3"); err != nil {
		t.Fatalf("apply freeze: %v", err)
	}
	view, err := p.BuildDisclosureView("A", until.Add(time.Second))
	if err != nil {
		t.Fatalf("build view after freeze expiry: %v", err)
	}
	if len(view.Items) != 1 || view.Items[0].EntryID != id {
		t.Fatalf("view items after expiry = %#v, want entry %s", view.Items, id)
	}
	state, err := p.FreezeStatus(id, until.Add(time.Second))
	if err != nil {
		t.Fatalf("freeze status after expiry: %v", err)
	}
	if state != impl.FreezeExpired {
		t.Fatalf("freeze state after expiry = %q, want %q", state, impl.FreezeExpired)
	}
}

func TestLiftFreezeBeforeExpiryRevealsEntry(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	entry := privacyEntry("acc-frozen", at, impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}})
	entry.Investigation = true
	id, err := p.RecordAccess(entry)
	if err != nil {
		t.Fatalf("record entry: %v", err)
	}
	if err := p.ApplyInvestigationFreeze([]string{id}, at.Add(24*time.Hour), "CASE-4"); err != nil {
		t.Fatalf("apply freeze: %v", err)
	}
	if err := p.LiftFreeze("CASE-4", at.Add(time.Hour)); err != nil {
		t.Fatalf("lift freeze: %v", err)
	}
	view, err := p.BuildDisclosureView("A", at.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("build view after lift: %v", err)
	}
	if len(view.Items) != 1 || view.Items[0].EntryID != id {
		t.Fatalf("view items after lift = %#v, want entry %s", view.Items, id)
	}
	state, err := p.FreezeStatus(id, at.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("freeze status after lift: %v", err)
	}
	if state != impl.FreezeLifted {
		t.Fatalf("freeze state after lift = %q, want %q", state, impl.FreezeLifted)
	}
}

func TestDeliverViewIdempotent(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	if _, err := p.RecordAccess(privacyEntry("acc-1", at, impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}})); err != nil {
		t.Fatalf("record entry: %v", err)
	}
	view, err := p.BuildDisclosureView("A", at.Add(time.Hour))
	if err != nil {
		t.Fatalf("build view: %v", err)
	}
	first := at.Add(2 * time.Hour)
	second := at.Add(3 * time.Hour)
	if err := p.Deliver(view.ID, first); err != nil {
		t.Fatalf("first delivery: %v", err)
	}
	if err := p.Deliver(view.ID, second); err != nil {
		t.Fatalf("second delivery: %v", err)
	}
	stored, err := p.View(view.ID)
	if err != nil {
		t.Fatalf("read view: %v", err)
	}
	if !stored.Delivered {
		t.Fatalf("view is not marked delivered")
	}
	if !stored.DeliveredAt.Equal(first) {
		t.Fatalf("delivered at = %v, want first delivery time %v", stored.DeliveredAt, first)
	}
}

func TestAccessStatsCountsSharedAccessOncePerSubject(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	entry := privacyEntry("acc-shared", at,
		impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}},
		impl.SubjectRef{SubjectID: "B", Fields: map[string]string{"name": "Bob"}},
	)
	if _, err := p.RecordAccess(entry); err != nil {
		t.Fatalf("record shared entry: %v", err)
	}
	stats := p.AccessStats()
	if len(stats) != 2 {
		t.Fatalf("subject stats = %#v, want two subjects", stats)
	}
	counts := make(map[string]int)
	for _, stat := range stats {
		counts[stat.SubjectID] = stat.Accesses
	}
	if counts["A"] != 1 || counts["B"] != 1 {
		t.Fatalf("access counts = %#v, want A=1 B=1", counts)
	}
}

func TestUnknownSubjectViewIsEmpty(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	if _, err := p.RecordAccess(privacyEntry("acc-1", at, impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}})); err != nil {
		t.Fatalf("record entry: %v", err)
	}
	view, err := p.BuildDisclosureView("Z", at.Add(time.Hour))
	if err != nil {
		t.Fatalf("build view for unknown subject: %v", err)
	}
	if len(view.Items) != 0 {
		t.Fatalf("view items for unknown subject = %#v, want none", view.Items)
	}
}

func TestSnapshotRestorePreservesEntriesFreezesAndDelivery(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	entry := privacyEntry("acc-1", at, impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}})
	entry.Investigation = true
	id, err := p.RecordAccess(entry)
	if err != nil {
		t.Fatalf("record entry: %v", err)
	}
	if err := p.ApplyInvestigationFreeze([]string{id}, at.Add(24*time.Hour), "CASE-5"); err != nil {
		t.Fatalf("apply freeze: %v", err)
	}
	view, err := p.BuildDisclosureView("A", at.Add(time.Hour))
	if err != nil {
		t.Fatalf("build view: %v", err)
	}
	if err := p.Deliver(view.ID, at.Add(time.Hour)); err != nil {
		t.Fatalf("deliver view: %v", err)
	}
	snap := p.Snapshot()

	if _, err := p.RecordAccess(privacyEntry("acc-2", at.Add(time.Minute), impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}})); err != nil {
		t.Fatalf("record second entry: %v", err)
	}
	if err := p.Restore(snap); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	if got := p.EntryCount(); got != 1 {
		t.Fatalf("entry count after restore = %d, want 1", got)
	}
	state, err := p.FreezeStatus(id, at.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("freeze status after restore: %v", err)
	}
	if state != impl.FreezeActive {
		t.Fatalf("freeze state after restore = %q, want %q", state, impl.FreezeActive)
	}
	stored, err := p.View(view.ID)
	if err != nil {
		t.Fatalf("view after restore: %v", err)
	}
	if !stored.Delivered {
		t.Fatalf("view delivery state was lost by restore")
	}
}

func TestConcurrentDuplicateRecordSingleEntry(t *testing.T) {
	p := impl.NewPrivacyAccessTransparency()
	at := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	const workers = 32
	ids := make(chan string, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			id, err := p.RecordAccess(privacyEntry("acc-race", at, impl.SubjectRef{SubjectID: "A", Fields: map[string]string{"name": "Alice"}}))
			if err != nil {
				errs <- err
				return
			}
			ids <- id
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)

	for err := range errs {
		t.Fatalf("record access: %v", err)
	}
	var first string
	for id := range ids {
		if first == "" {
			first = id
			continue
		}
		if id != first {
			t.Fatalf("concurrent duplicate records returned %q and %q", first, id)
		}
	}
	if got := p.EntryCount(); got != 1 {
		t.Fatalf("entry count after concurrent duplicate records = %d, want 1", got)
	}
}
