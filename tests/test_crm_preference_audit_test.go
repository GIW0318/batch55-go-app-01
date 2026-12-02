package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-crm-10"
)

func crmTime(day, hour int) time.Time {
	return time.Date(2026, 3, day, hour, 0, 0, 0, time.UTC)
}

func crmDeclare(t *testing.T, a *impl.CrmPreferenceAudit, keys ...string) {
	t.Helper()
	if err := a.DeclareConsent(impl.ConsentScope{
		CustomerID: "cust-1",
		Keys:       keys,
		UpdatedAt:  crmTime(1, 8),
	}); err != nil {
		t.Fatalf("declare consent: %v", err)
	}
}

func crmCommit(t *testing.T, a *impl.CrmPreferenceAudit, change impl.PreferenceChange) impl.PreferenceChangeEntry {
	t.Helper()
	entry, err := a.Propose(change)
	if err != nil {
		t.Fatalf("propose change: %v", err)
	}
	committed, err := a.CommitEntry(entry.ID)
	if err != nil {
		t.Fatalf("commit entry: %v", err)
	}
	return committed
}

func TestDeclareConsentStoresActiveScope(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxKeysPerCustomer: 4, MaxEntriesPerKey: 8})
	if err := a.DeclareConsent(impl.ConsentScope{
		CustomerID: "cust-1",
		Keys:       []string{"email", "sms"},
		UpdatedAt:  crmTime(1, 9),
	}); err != nil {
		t.Fatalf("declare consent: %v", err)
	}
	scope, ok, err := a.Consent("cust-1")
	if err != nil {
		t.Fatalf("read consent: %v", err)
	}
	if !ok {
		t.Fatalf("consent scope not found")
	}
	if scope.Status != impl.ConsentStatusActive {
		t.Fatalf("consent status = %q, want %q", scope.Status, impl.ConsentStatusActive)
	}
	if len(scope.Keys) != 2 {
		t.Fatalf("consent keys = %v, want two keys", scope.Keys)
	}
}

func TestDeclareConsentEnforcesKeyLimit(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxKeysPerCustomer: 2, MaxEntriesPerKey: 8})
	err := a.DeclareConsent(impl.ConsentScope{
		CustomerID: "cust-1",
		Keys:       []string{"email", "sms", "push"},
		UpdatedAt:  crmTime(1, 9),
	})
	if !errors.Is(err, impl.ErrKeyLimit) {
		t.Fatalf("error = %v, want ErrKeyLimit", err)
	}
}

func TestProposeOutsideConsentRegistersRejection(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 8})
	crmDeclare(t, a, "email")
	entry, err := a.Propose(impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "push",
		Value:         "on",
		EffectiveFrom: crmTime(2, 9),
	})
	if err != nil {
		t.Fatalf("propose outside consent: %v", err)
	}
	if entry.Status != impl.EntryStatusRejected {
		t.Fatalf("entry status = %q, want %q", entry.Status, impl.EntryStatusRejected)
	}
	if entry.RejectReason == "" {
		t.Fatalf("rejected entry carries no reason")
	}
	rejected, err := a.Rejections("cust-1")
	if err != nil {
		t.Fatalf("list rejections: %v", err)
	}
	if len(rejected) != 1 {
		t.Fatalf("rejections = %d, want 1", len(rejected))
	}
}

func TestValidateConsentReturnsFalseForOutsideKey(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 8})
	crmDeclare(t, a, "email")
	entry, err := a.Propose(impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "push",
		Value:         "on",
		EffectiveFrom: crmTime(2, 9),
	})
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	ok, err := a.ValidateConsent(entry.ID)
	if err != nil {
		t.Fatalf("validate consent: %v", err)
	}
	if ok {
		t.Fatalf("consent validation accepted an outside key")
	}
}

func TestCommitEntryBecomesResolvable(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 8, Now: func() time.Time { return crmTime(10, 9) }})
	crmDeclare(t, a, "email")
	entry := crmCommit(t, a, impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "email",
		Value:         "weekly",
		EffectiveFrom: crmTime(2, 9),
		Backfill:      true,
	})
	if entry.Status != impl.EntryStatusActive {
		t.Fatalf("committed status = %q, want %q", entry.Status, impl.EntryStatusActive)
	}
	value, found, err := a.ResolveAt("cust-1", "email", crmTime(3, 9))
	if err != nil {
		t.Fatalf("resolve at: %v", err)
	}
	if !found {
		t.Fatalf("no value resolved after commit")
	}
	if value != "weekly" {
		t.Fatalf("value = %q, want weekly", value)
	}
}

func TestBackfillBeforeExistingEntryIsVisibleAtItsOwnTime(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 8, Now: func() time.Time { return crmTime(6, 9) }})
	crmDeclare(t, a, "email")
	crmCommit(t, a, impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "email",
		Value:         "daily",
		EffectiveFrom: crmTime(3, 9),
		Backfill:      true,
	})
	crmCommit(t, a, impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "email",
		Value:         "weekly",
		EffectiveFrom: crmTime(1, 9),
		EffectiveTo:   crmTime(3, 9),
		Backfill:      true,
	})
	early, found, err := a.ResolveAt("cust-1", "email", crmTime(2, 9))
	if err != nil {
		t.Fatalf("resolve early time: %v", err)
	}
	if !found || early != "weekly" {
		t.Fatalf("early value = %q found=%v, want weekly/true", early, found)
	}
	late, found, err := a.ResolveAt("cust-1", "email", crmTime(4, 9))
	if err != nil {
		t.Fatalf("resolve late time: %v", err)
	}
	if !found || late != "daily" {
		t.Fatalf("late value = %q found=%v, want daily/true", late, found)
	}
}

func TestBackfillOverlappingExistingIntervalIsRejected(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 8, Now: func() time.Time { return crmTime(10, 9) }})
	crmDeclare(t, a, "email")
	crmCommit(t, a, impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "email",
		Value:         "daily",
		EffectiveFrom: crmTime(3, 9),
		Backfill:      true,
	})
	entry, err := a.Propose(impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "email",
		Value:         "weekly",
		EffectiveFrom: crmTime(1, 9),
		EffectiveTo:   crmTime(4, 9),
		Backfill:      true,
	})
	if err != nil {
		t.Fatalf("propose overlapping backfill: %v", err)
	}
	_, err = a.CommitEntry(entry.ID)
	if !errors.Is(err, impl.ErrIntervalOverlap) {
		t.Fatalf("commit error = %v, want ErrIntervalOverlap", err)
	}
	value, found, err := a.ResolveAt("cust-1", "email", crmTime(5, 9))
	if err != nil {
		t.Fatalf("resolve after rejected backfill: %v", err)
	}
	if !found || value != "daily" {
		t.Fatalf("value = %q found=%v, want unchanged daily/true", value, found)
	}
}

func TestResolveAtRebuildsHistoricalValue(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 8, Now: func() time.Time { return crmTime(10, 9) }})
	crmDeclare(t, a, "email")
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "weekly", EffectiveFrom: crmTime(1, 9), Backfill: true})
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "daily", EffectiveFrom: crmTime(3, 9), Backfill: true})
	historical, found, err := a.ResolveAt("cust-1", "email", crmTime(2, 9))
	if err != nil {
		t.Fatalf("resolve historical: %v", err)
	}
	if !found || historical != "weekly" {
		t.Fatalf("historical value = %q found=%v, want weekly/true", historical, found)
	}
	current, found, err := a.ResolveAt("cust-1", "email", crmTime(4, 9))
	if err != nil {
		t.Fatalf("resolve current: %v", err)
	}
	if !found || current != "daily" {
		t.Fatalf("current value = %q found=%v, want daily/true", current, found)
	}
}

func TestResolveAtGapReturnsNotFound(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 8, Now: func() time.Time { return crmTime(10, 9) }})
	crmDeclare(t, a, "email")
	crmCommit(t, a, impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "email",
		Value:         "weekly",
		EffectiveFrom: crmTime(1, 9),
		EffectiveTo:   crmTime(2, 9),
		Backfill:      true,
	})
	crmCommit(t, a, impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "email",
		Value:         "daily",
		EffectiveFrom: crmTime(4, 9),
		Backfill:      true,
	})
	value, found, err := a.ResolveAt("cust-1", "email", crmTime(3, 9))
	if err != nil {
		t.Fatalf("resolve gap: %v", err)
	}
	if found {
		t.Fatalf("gap resolved to %q, want not found", value)
	}
}

func TestRevokeFutureWithdrawsOnlyScheduledEntries(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 8, Now: func() time.Time { return crmTime(10, 9) }})
	crmDeclare(t, a, "email")
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "v1", EffectiveFrom: crmTime(1, 9), Backfill: true})
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "v2", EffectiveFrom: crmTime(2, 9), Backfill: true})
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "v3", EffectiveFrom: crmTime(3, 9), Backfill: true})
	withdrawn, err := a.RevokeFuture("cust-1", "email", crmTime(1, 9))
	if err != nil {
		t.Fatalf("revoke future: %v", err)
	}
	if withdrawn != 2 {
		t.Fatalf("withdrawn = %d, want 2", withdrawn)
	}
	value, found, err := a.ResolveAt("cust-1", "email", crmTime(4, 9))
	if err != nil {
		t.Fatalf("resolve after revoke future: %v", err)
	}
	if !found || value != "v1" {
		t.Fatalf("value = %q found=%v, want v1/true", value, found)
	}
}

func TestRevokeConsentRejectsLaterChanges(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 8})
	crmDeclare(t, a, "email")
	if err := a.RevokeConsent("cust-1"); err != nil {
		t.Fatalf("revoke consent: %v", err)
	}
	entry, err := a.Propose(impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "email",
		Value:         "weekly",
		EffectiveFrom: crmTime(2, 9),
	})
	if err != nil {
		t.Fatalf("propose after revocation: %v", err)
	}
	if entry.Status != impl.EntryStatusRejected {
		t.Fatalf("entry status = %q, want rejected", entry.Status)
	}
	_, err = a.CommitEntry(entry.ID)
	if !errors.Is(err, impl.ErrEntryRejected) {
		t.Fatalf("commit error = %v, want ErrEntryRejected", err)
	}
}

func TestNarrowConsentBlocksRemovedKey(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 8})
	crmDeclare(t, a, "email", "sms")
	if err := a.NarrowConsent("cust-1", []string{"email"}); err != nil {
		t.Fatalf("narrow consent: %v", err)
	}
	blocked, err := a.Propose(impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "sms",
		Value:         "off",
		EffectiveFrom: crmTime(2, 9),
	})
	if err != nil {
		t.Fatalf("propose narrowed key: %v", err)
	}
	if blocked.Status != impl.EntryStatusRejected {
		t.Fatalf("narrowed key status = %q, want rejected", blocked.Status)
	}
	allowed := crmCommit(t, a, impl.PreferenceChange{
		CustomerID:    "cust-1",
		Key:           "email",
		Value:         "weekly",
		EffectiveFrom: crmTime(2, 9),
	})
	if allowed.Status != impl.EntryStatusActive {
		t.Fatalf("allowed key status = %q, want active", allowed.Status)
	}
}

func TestEntryLimitArchivesEndedEntry(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 2, Now: func() time.Time { return crmTime(10, 9) }})
	crmDeclare(t, a, "email")
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "v1", EffectiveFrom: crmTime(1, 9), Backfill: true})
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "v2", EffectiveFrom: crmTime(2, 9), Backfill: true})
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "v3", EffectiveFrom: crmTime(3, 9), Backfill: true})
	if got := a.ArchivedCount("cust-1"); got != 1 {
		t.Fatalf("archived count = %d, want 1", got)
	}
	history, err := a.History("cust-1", "email")
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("history size = %d, want 2", len(history))
	}
	archived, found, err := a.ResolveAt("cust-1", "email", crmTime(1, 12))
	if err != nil {
		t.Fatalf("resolve archived instant: %v", err)
	}
	if !found || archived != "v1" {
		t.Fatalf("archived value = %q found=%v, want v1/true", archived, found)
	}
}

func TestEntryLimitWithoutEndedEntryReturnsError(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 1, Now: func() time.Time { return crmTime(1, 9) }})
	crmDeclare(t, a, "email")
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "v1", EffectiveFrom: crmTime(2, 9)})
	entry, err := a.Propose(impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "v2", EffectiveFrom: crmTime(3, 9)})
	if err != nil {
		t.Fatalf("propose second future entry: %v", err)
	}
	_, err = a.CommitEntry(entry.ID)
	if !errors.Is(err, impl.ErrEntryLimit) {
		t.Fatalf("commit error = %v, want ErrEntryLimit", err)
	}
	history, err := a.History("cust-1", "email")
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(history) != 1 {
		t.Fatalf("history size = %d, want 1", len(history))
	}
}

func TestHistoryKeepsEntriesInTimeOrder(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxEntriesPerKey: 8, Now: func() time.Time { return crmTime(10, 9) }})
	crmDeclare(t, a, "email")
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "v1", EffectiveFrom: crmTime(1, 9), Backfill: true})
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "v2", EffectiveFrom: crmTime(2, 9), Backfill: true})
	crmCommit(t, a, impl.PreferenceChange{CustomerID: "cust-1", Key: "email", Value: "v3", EffectiveFrom: crmTime(3, 9), Backfill: true})
	history, err := a.History("cust-1", "email")
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(history) != 3 {
		t.Fatalf("history size = %d, want 3", len(history))
	}
	want := []string{"v1", "v2", "v3"}
	for i, entry := range history {
		if entry.Value != want[i] {
			t.Fatalf("history[%d] value = %q, want %q", i, entry.Value, want[i])
		}
		if entry.Status != impl.EntryStatusActive {
			t.Fatalf("history[%d] status = %q, want active", i, entry.Status)
		}
		if i > 0 && !entry.EffectiveFrom.After(history[i-1].EffectiveFrom) {
			t.Fatalf("history[%d] is not in ascending time order", i)
		}
	}
}
