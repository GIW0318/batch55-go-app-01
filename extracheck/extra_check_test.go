package extracheck

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-crm-10"
)

func xTime(day, hour int) time.Time {
	return time.Date(2026, 3, day, hour, 0, 0, 0, time.UTC)
}

func xClock() time.Time { return xTime(30, 12) }

func xNew(t *testing.T, opts impl.AuditOptions) *impl.CrmPreferenceAudit {
	t.Helper()
	if opts.Now == nil {
		opts.Now = func() time.Time { return xClock() }
	}
	if opts.MaxKeysPerCustomer == 0 {
		opts.MaxKeysPerCustomer = 64
	}
	if opts.MaxEntriesPerKey == 0 {
		opts.MaxEntriesPerKey = 1024
	}
	return impl.NewCrmPreferenceAudit(opts)
}

func xDeclare(t *testing.T, a *impl.CrmPreferenceAudit, customer string, keys ...string) {
	t.Helper()
	if err := a.DeclareConsent(impl.ConsentScope{
		CustomerID: customer,
		Keys:       keys,
		UpdatedAt:  xTime(1, 8),
	}); err != nil {
		t.Fatalf("declare consent: %v", err)
	}
}

func xCommit(t *testing.T, a *impl.CrmPreferenceAudit, change impl.PreferenceChange) impl.PreferenceChangeEntry {
	t.Helper()
	entry, err := a.Propose(change)
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	committed, err := a.CommitEntry(entry.ID)
	if err != nil {
		t.Fatalf("commit %s: %v", entry.ID, err)
	}
	return committed
}

func xChange(customer, key, value string, from time.Time, backfill bool) impl.PreferenceChange {
	return impl.PreferenceChange{
		CustomerID:    customer,
		Key:           key,
		Value:         value,
		EffectiveFrom: from,
		Backfill:      backfill,
	}
}

func TestExtraEmptyArgsAndMissingEntries(t *testing.T) {
	a := xNew(t, impl.AuditOptions{})
	xDeclare(t, a, "cust", "email")

	if _, err := a.Propose(xChange("", "email", "v", xTime(2, 9), true)); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty customer propose err = %v, want ErrInvalidArgument", err)
	}
	if _, err := a.Propose(xChange("cust", "", "v", xTime(2, 9), true)); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty key propose err = %v, want ErrInvalidArgument", err)
	}
	badZero := xChange("cust", "email", "v", time.Time{}, true)
	if _, err := a.Propose(badZero); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("zero time propose err = %v, want ErrInvalidArgument", err)
	}
	badSpan := xChange("cust", "email", "v", xTime(5, 9), true)
	badSpan.EffectiveTo = xTime(4, 9)
	if _, err := a.Propose(badSpan); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("reversed span propose err = %v, want ErrInvalidArgument", err)
	}

	if _, _, err := a.ResolveAt("", "email", xTime(2, 9)); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("resolve empty customer err = %v", err)
	}
	if _, _, err := a.ResolveAt("cust", "", xTime(2, 9)); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("resolve empty key err = %v", err)
	}
	if _, err := a.History("", "email"); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("history empty customer err = %v", err)
	}
	if _, err := a.History("cust", ""); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("history empty key err = %v", err)
	}
	if _, err := a.Rejections(""); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("rejections empty customer err = %v", err)
	}
	if _, err := a.RevokeFuture("", "email", xTime(1, 9)); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("revokefuture empty customer err = %v", err)
	}
	if _, err := a.RevokeFuture("cust", "", xTime(1, 9)); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("revokefuture empty key err = %v", err)
	}
	if got := a.ArchivedCount(""); got != 0 {
		t.Fatalf("archived count empty customer = %d, want 0", got)
	}

	if _, err := a.ValidateConsent("does-not-exist"); !errors.Is(err, impl.ErrEntryMissing) {
		t.Fatalf("validate missing err = %v, want ErrEntryMissing", err)
	}
	if _, err := a.CommitEntry("does-not-exist"); !errors.Is(err, impl.ErrEntryMissing) {
		t.Fatalf("commit missing err = %v, want ErrEntryMissing", err)
	}
	if err := a.NarrowConsent("ghost", []string{"email"}); !errors.Is(err, impl.ErrCustomerMissing) {
		t.Fatalf("narrow unknown err = %v, want ErrCustomerMissing", err)
	}
	if err := a.RevokeConsent("ghost"); !errors.Is(err, impl.ErrCustomerMissing) {
		t.Fatalf("revoke unknown err = %v, want ErrCustomerMissing", err)
	}
}

func TestExtraStateMachineAndIdempotentCommit(t *testing.T) {
	clock := xTime(10, 9)
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{
		MaxKeysPerCustomer: 16, MaxEntriesPerKey: 8,
		Now: func() time.Time { return clock },
	})
	xDeclare(t, a, "cust", "email")

	proposed, err := a.Propose(xChange("cust", "email", "weekly", xTime(2, 9), true))
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposed.Status != impl.EntryStatusRegistered {
		t.Fatalf("proposed status = %q, want registered", proposed.Status)
	}
	if proposed.ID == "" || proposed.CreatedAt.IsZero() {
		t.Fatalf("proposed entry missing id/created-at: %+v", proposed)
	}

	ok, err := a.ValidateConsent(proposed.ID)
	if err != nil || !ok {
		t.Fatalf("validate = (%v,%v), want (true,nil)", ok, err)
	}
	ok, err = a.ValidateConsent(proposed.ID)
	if err != nil || !ok {
		t.Fatalf("repeat validate = (%v,%v), want (true,nil)", ok, err)
	}

	committed, err := a.CommitEntry(proposed.ID)
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if committed.Status != impl.EntryStatusActive {
		t.Fatalf("committed status = %q, want active", committed.Status)
	}

	again, err := a.CommitEntry(proposed.ID)
	if err != nil {
		t.Fatalf("repeat commit: %v", err)
	}
	if again.Status != impl.EntryStatusActive || again.Value != committed.Value ||
		!again.EffectiveFrom.Equal(committed.EffectiveFrom) || !again.CreatedAt.Equal(committed.CreatedAt) {
		t.Fatalf("repeat commit rewrote entry: %+v vs %+v", again, committed)
	}
	ok, err = a.ValidateConsent(proposed.ID)
	if err != nil || !ok {
		t.Fatalf("validate active = (%v,%v), want (true,nil)", ok, err)
	}

	value, found, err := a.ResolveAt("cust", "email", xTime(3, 9))
	if err != nil || !found || value != "weekly" {
		t.Fatalf("resolve = %q,%v,%v want weekly/true/nil", value, found, err)
	}
}

func TestExtraBackfillMustBePastAtCommit(t *testing.T) {
	clock := xTime(10, 9)
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{
		MaxEntriesPerKey: 8, Now: func() time.Time { return clock },
	})
	xDeclare(t, a, "cust", "email")

	future, err := a.Propose(xChange("cust", "email", "future-bf", xTime(12, 9), true))
	if err != nil {
		t.Fatalf("propose future backfill: %v", err)
	}
	if _, err := a.CommitEntry(future.ID); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("commit future backfill err = %v, want ErrInvalidArgument", err)
	}
	if history, _ := a.History("cust", "email"); len(history) != 0 {
		t.Fatalf("history after failed backfill commit = %d, want 0", len(history))
	}

	clock = xTime(13, 9)
	committed, err := a.CommitEntry(future.ID)
	if err != nil {
		t.Fatalf("retry commit after clock advanced: %v", err)
	}
	if committed.Status != impl.EntryStatusActive {
		t.Fatalf("status = %q, want active", committed.Status)
	}

	equal, err := a.Propose(xChange("cust", "email", "equal-bf", xTime(13, 9), true))
	if err != nil {
		t.Fatalf("propose equal backfill: %v", err)
	}
	if _, err := a.CommitEntry(equal.ID); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("backfill at clock instant err = %v, want ErrInvalidArgument", err)
	}
}

func TestExtraSameMomentRealtimeBeatsBackfill(t *testing.T) {
	a := xNew(t, impl.AuditOptions{})
	xDeclare(t, a, "cust", "email")
	moment := xTime(10, 9)

	realtime := xCommit(t, a, xChange("cust", "email", "realtime", moment, false))
	backfill, err := a.Propose(xChange("cust", "email", "backfill", moment, true))
	if err != nil {
		t.Fatalf("propose backfill: %v", err)
	}
	if backfill.Status != impl.EntryStatusRegistered {
		t.Fatalf("backfill status = %q, want registered before commit", backfill.Status)
	}

	_, commitErr := a.CommitEntry(backfill.ID)
	if !errors.Is(commitErr, impl.ErrIntervalOverlap) || !errors.Is(commitErr, impl.ErrEntryRejected) {
		t.Fatalf("tie commit err = %v, want overlap+rejected classification", commitErr)
	}

	rejections, err := a.Rejections("cust")
	if err != nil {
		t.Fatalf("rejections: %v", err)
	}
	if len(rejections) != 1 || rejections[0].ID != backfill.ID || rejections[0].RejectReason == "" {
		t.Fatalf("rejections = %+v, want the backfill record with reason", rejections)
	}
	if _, err := a.CommitEntry(backfill.ID); !errors.Is(err, impl.ErrEntryRejected) {
		t.Fatalf("recommit rejected err = %v, want ErrEntryRejected", err)
	}
	if ok, err := a.ValidateConsent(backfill.ID); ok || err != nil {
		t.Fatalf("validate rejected = (%v,%v), want (false,nil)", ok, err)
	}

	value, found, err := a.ResolveAt("cust", "email", moment)
	if err != nil || !found || value != "realtime" {
		t.Fatalf("resolve at tie = %q,%v,%v want realtime", value, found, err)
	}
	history, _ := a.History("cust", "email")
	if len(history) != 1 || history[0].ID != realtime.ID || history[0].Status != impl.EntryStatusActive {
		t.Fatalf("history = %+v, want only the realtime entry", history)
	}
}

func TestExtraSameMomentTwoBackfillsFirstRegisteredWins(t *testing.T) {
	a := xNew(t, impl.AuditOptions{})
	xDeclare(t, a, "cust", "email")
	moment := xTime(10, 9)

	first, err := a.Propose(xChange("cust", "email", "first", moment, true))
	if err != nil {
		t.Fatalf("propose first: %v", err)
	}
	second, err := a.Propose(xChange("cust", "email", "second", moment, true))
	if err != nil {
		t.Fatalf("propose second: %v", err)
	}
	if _, err := a.CommitEntry(first.ID); err != nil {
		t.Fatalf("commit first: %v", err)
	}
	if _, err := a.CommitEntry(second.ID); !errors.Is(err, impl.ErrIntervalOverlap) {
		t.Fatalf("commit second err = %v, want ErrIntervalOverlap", err)
	}

	value, found, _ := a.ResolveAt("cust", "email", moment)
	if !found || value != "first" {
		t.Fatalf("resolve = %q,%v want first/true", value, found)
	}
	rejections, _ := a.Rejections("cust")
	if len(rejections) != 1 || rejections[0].ID != second.ID {
		t.Fatalf("rejections = %+v, want second entry", rejections)
	}
}

func TestExtraSameMomentOutOfOrderCommitKeepsFirstRegistered(t *testing.T) {
	a := xNew(t, impl.AuditOptions{})
	xDeclare(t, a, "cust", "email")
	moment := xTime(10, 9)

	earlier, err := a.Propose(xChange("cust", "email", "earlier", moment, true))
	if err != nil {
		t.Fatalf("propose earlier: %v", err)
	}
	later, err := a.Propose(xChange("cust", "email", "later", moment, true))
	if err != nil {
		t.Fatalf("propose later: %v", err)
	}

	// The later-registered entry commits first and occupies the moment.
	if _, err := a.CommitEntry(later.ID); err != nil {
		t.Fatalf("commit later first: %v", err)
	}
	// The earlier-registered competitor must win the ordering rule and displace
	// the occupant through a status transition.
	winner, err := a.CommitEntry(earlier.ID)
	if err != nil {
		t.Fatalf("commit earlier: %v", err)
	}
	if winner.Status != impl.EntryStatusActive || winner.Value != "earlier" {
		t.Fatalf("winner = %+v, want active earlier", winner)
	}

	value, found, _ := a.ResolveAt("cust", "email", moment)
	if !found || value != "earlier" {
		t.Fatalf("resolve = %q,%v want earlier", value, found)
	}
	history, _ := a.History("cust", "email")
	if len(history) != 1 || history[0].ID != earlier.ID {
		t.Fatalf("history = %+v, want only earlier", history)
	}
	rejections, _ := a.Rejections("cust")
	if len(rejections) != 1 || rejections[0].ID != later.ID || rejections[0].Status != impl.EntryStatusRejected {
		t.Fatalf("rejections = %+v, want displaced later entry", rejections)
	}
}

func TestExtraNarrowKeepsScheduledEntriesOnRegistrationScope(t *testing.T) {
	clock := xTime(10, 9)
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{
		MaxKeysPerCustomer: 16, MaxEntriesPerKey: 16,
		Now: func() time.Time { return clock },
	})
	xDeclare(t, a, "cust", "email", "sms")

	scheduledSMS := xCommit(t, a, xChange("cust", "sms", "sms-on", xTime(20, 9), false))
	scheduledEmail := xCommit(t, a, xChange("cust", "email", "weekly", xTime(20, 9), false))

	if err := a.NarrowConsent("cust", []string{"email"}); err != nil {
		t.Fatalf("narrow: %v", err)
	}

	for _, at := range []time.Time{xTime(20, 9), xTime(21, 9)} {
		value, found, err := a.ResolveAt("cust", "sms", at)
		if err != nil || !found || value != "sms-on" {
			t.Fatalf("sms scheduled at %s = %q,%v,%v want sms-on", at, value, found, err)
		}
	}
	value, found, _ := a.ResolveAt("cust", "email", xTime(20, 9))
	if !found || value != "weekly" {
		t.Fatalf("email scheduled = %q,%v want weekly", value, found)
	}

	blocked, err := a.Propose(xChange("cust", "sms", "off", xTime(22, 9), false))
	if err != nil {
		t.Fatalf("propose narrowed sms: %v", err)
	}
	if blocked.Status != impl.EntryStatusRejected {
		t.Fatalf("narrowed sms status = %q, want rejected", blocked.Status)
	}
	if _, err := a.CommitEntry(blocked.ID); !errors.Is(err, impl.ErrEntryRejected) {
		t.Fatalf("commit blocked sms err = %v", err)
	}
	if allowed := xCommit(t, a, xChange("cust", "email", "daily", xTime(22, 9), false)); allowed.Status != impl.EntryStatusActive {
		t.Fatalf("email after narrow status = %q", allowed.Status)
	}

	if err := a.RevokeConsent("cust"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if err := a.NarrowConsent("cust", []string{"email"}); !errors.Is(err, impl.ErrConsentRevoked) {
		t.Fatalf("narrow after revoke err = %v, want ErrConsentRevoked", err)
	}
	if err := a.RevokeConsent("cust"); err != nil {
		t.Fatalf("double revoke should be idempotent: %v", err)
	}
	_ = scheduledSMS
	_ = scheduledEmail
}

func TestExtraDeclareReactivatesAfterRevoke(t *testing.T) {
	a := xNew(t, impl.AuditOptions{})
	xDeclare(t, a, "cust", "email")
	if err := a.RevokeConsent("cust"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	rejected, err := a.Propose(xChange("cust", "email", "old", xTime(2, 9), false))
	if err != nil {
		t.Fatalf("propose after revoke: %v", err)
	}
	if rejected.Status != impl.EntryStatusRejected {
		t.Fatalf("status = %q want rejected", rejected.Status)
	}
	if err := a.DeclareConsent(impl.ConsentScope{CustomerID: "cust", Keys: []string{"email"}}); err != nil {
		t.Fatalf("re-declare: %v", err)
	}
	scope, ok, err := a.Consent("cust")
	if err != nil || !ok || scope.Status != impl.ConsentStatusActive {
		t.Fatalf("consent after re-declare = %+v,%v,%v", scope, ok, err)
	}
	committed := xCommit(t, a, xChange("cust", "email", "new", xTime(3, 9), false))
	if committed.Status != impl.EntryStatusActive {
		t.Fatalf("commit after re-declare status = %q", committed.Status)
	}
}

func TestExtraRevokeFutureBoundaryAndWithdrawnCommit(t *testing.T) {
	a := xNew(t, impl.AuditOptions{})
	xDeclare(t, a, "cust", "email")
	xCommit(t, a, xChange("cust", "email", "v1", xTime(1, 9), true))
	xCommit(t, a, xChange("cust", "email", "v2", xTime(2, 9), true))
	v3 := xCommit(t, a, xChange("cust", "email", "v3", xTime(3, 9), true))
	xCommit(t, a, xChange("cust", "email", "v4", xTime(5, 9), true))

	count, err := a.RevokeFuture("cust", "email", xTime(2, 9))
	if err != nil {
		t.Fatalf("revoke future: %v", err)
	}
	if count != 2 {
		t.Fatalf("revoke count = %d, want 2 (v3,v4 strictly after boundary)", count)
	}

	history, _ := a.History("cust", "email")
	statusByValue := map[string]string{}
	for _, entry := range history {
		statusByValue[entry.Value] = entry.Status
	}
	if statusByValue["v1"] != impl.EntryStatusActive || statusByValue["v2"] != impl.EntryStatusActive ||
		statusByValue["v3"] != impl.EntryStatusWithdrawn || statusByValue["v4"] != impl.EntryStatusWithdrawn {
		t.Fatalf("history statuses = %v", statusByValue)
	}

	checks := map[time.Time]string{
		xTime(1, 12): "v1",
		xTime(2, 9):  "v2", // boundary: v2 starts exactly at from and survives
		xTime(3, 9):  "v2", // withdrawn v3 removed; v2 extends
		xTime(4, 9):  "v2",
		xTime(6, 9):  "v2",
	}
	for at, want := range checks {
		value, found, err := a.ResolveAt("cust", "email", at)
		if err != nil || !found || value != want {
			t.Fatalf("resolve at %s = %q,%v,%v want %s", at, value, found, err, want)
		}
	}

	if _, err := a.CommitEntry(v3.ID); !errors.Is(err, impl.ErrEntryWithdrawn) {
		t.Fatalf("commit withdrawn v3 err = %v, want ErrEntryWithdrawn", err)
	}
	if again, err := a.RevokeFuture("cust", "email", xTime(2, 9)); err != nil || again != 0 {
		t.Fatalf("second revoke = %d,%v want 0,nil", again, err)
	}

	count, _ = a.RevokeFuture("cust", "email", xTime(0, 0))
	if count != 2 {
		t.Fatalf("revoke all remaining = %d, want 2 (v1,v2)", count)
	}
	if value, found, err := a.ResolveAt("cust", "email", xTime(10, 9)); err != nil || found || value != "" {
		t.Fatalf("resolve after all withdrawn = %q,%v,%v want empty/not-found", value, found, err)
	}
}

func TestExtraResolveWithoutEntriesIsNotFound(t *testing.T) {
	a := xNew(t, impl.AuditOptions{})
	xDeclare(t, a, "cust", "email")
	value, found, err := a.ResolveAt("cust", "email", xTime(10, 9))
	if err != nil || found || value != "" {
		t.Fatalf("empty resolve = %q,%v,%v want \"\",false,nil", value, found, err)
	}
}

func TestExtraArchiveExplicitEndBoundary(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{
		MaxKeysPerCustomer: 16, MaxEntriesPerKey: 2, Now: func() time.Time { return xClock() },
	})
	xDeclare(t, a, "cust", "email")

	old := xCommit(t, a, func() impl.PreferenceChange {
		change := xChange("cust", "email", "old", xTime(1, 9), true)
		change.EffectiveTo = xTime(2, 9)
		return change
	}())
	mid := xCommit(t, a, xChange("cust", "email", "mid", xTime(3, 9), true))
	newest := xCommit(t, a, xChange("cust", "email", "new", xTime(4, 9), true))
	_ = old
	_ = mid
	_ = newest

	if got := a.ArchivedCount("cust"); got != 1 {
		t.Fatalf("archived count = %d, want 1", got)
	}
	history, _ := a.History("cust", "email")
	if len(history) != 2 || history[0].Value != "mid" || history[1].Value != "new" {
		t.Fatalf("history = %+v, want mid,new", history)
	}
	if value, found, _ := a.ResolveAt("cust", "email", xTime(1, 12)); !found || value != "old" {
		t.Fatalf("archived old resolve = %q,%v want old", value, found)
	}
	if _, found, _ := a.ResolveAt("cust", "email", xTime(2, 9)); found {
		t.Fatalf("at explicit end boundary the old interval must be closed (half-open)")
	}
	if value, found, _ := a.ResolveAt("cust", "email", xTime(3, 9)); !found || value != "mid" {
		t.Fatalf("at mid start = %q,%v want mid", value, found)
	}

	// Reads must not trigger archival or mutation.
	for i := 0; i < 5; i++ {
		_, _ = a.History("cust", "email")
		_, _, _ = a.ResolveAt("cust", "email", xTime(1, 12))
	}
	if got := a.ArchivedCount("cust"); got != 1 {
		t.Fatalf("archived count changed after reads: %d", got)
	}
}

func TestExtraArchiveMultipleOldestInOrder(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{
		MaxKeysPerCustomer: 16, MaxEntriesPerKey: 2, Now: func() time.Time { return xClock() },
	})
	xDeclare(t, a, "cust", "email")
	for day := 1; day <= 4; day++ {
		xCommit(t, a, xChange("cust", "email", fmt.Sprintf("v%d", day), xTime(day, 9), true))
	}
	if got := a.ArchivedCount("cust"); got != 2 {
		t.Fatalf("archived count = %d, want 2", got)
	}
	history, _ := a.History("cust", "email")
	if len(history) != 2 || history[0].Value != "v3" || history[1].Value != "v4" {
		t.Fatalf("history = %+v, want v3,v4", history)
	}
	want := map[int]string{1: "v1", 2: "v2", 3: "v3", 4: "v4"}
	for day, value := range want {
		got, found, err := a.ResolveAt("cust", "email", xTime(day, 12))
		if err != nil || !found || got != value {
			t.Fatalf("resolve day %d = %q,%v,%v want %s", day, got, found, err, value)
		}
	}
}

func TestExtraArchiveScopedPerCustomerAndKey(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{
		MaxKeysPerCustomer: 16, MaxEntriesPerKey: 2, Now: func() time.Time { return xClock() },
	})
	xDeclare(t, a, "c1", "email", "sms")
	xDeclare(t, a, "c2", "email")

	for _, key := range []string{"email", "sms"} {
		for day := 1; day <= 3; day++ {
			xCommit(t, a, xChange("c1", key, fmt.Sprintf("%s-v%d", key, day), xTime(day, 9), true))
		}
	}
	for day := 1; day <= 3; day++ {
		xCommit(t, a, xChange("c2", "email", fmt.Sprintf("c2-v%d", day), xTime(day, 9), true))
	}

	if got := a.ArchivedCount("c1"); got != 2 {
		t.Fatalf("c1 archived = %d, want 2 (one per key)", got)
	}
	if got := a.ArchivedCount("c2"); got != 1 {
		t.Fatalf("c2 archived = %d, want 1", got)
	}
	if got := a.ArchivedCount("nobody"); got != 0 {
		t.Fatalf("unknown customer archived = %d, want 0", got)
	}
	smsOld, found, _ := a.ResolveAt("c1", "sms", xTime(1, 12))
	if !found || smsOld != "sms-v1" {
		t.Fatalf("archived sms resolve = %q,%v want sms-v1", smsOld, found)
	}
}

func TestExtraEntryLimitFailureIsAtomic(t *testing.T) {
	clock := xTime(1, 9)
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{
		MaxEntriesPerKey: 1, Now: func() time.Time { return clock },
	})
	xDeclare(t, a, "cust", "email")
	xCommit(t, a, xChange("cust", "email", "v1", xTime(2, 9), false))

	candidate, err := a.Propose(xChange("cust", "email", "v2", xTime(3, 9), false))
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if _, err := a.CommitEntry(candidate.ID); !errors.Is(err, impl.ErrEntryLimit) {
		t.Fatalf("commit = %v, want ErrEntryLimit", err)
	}
	if got := a.ArchivedCount("cust"); got != 0 {
		t.Fatalf("archived after limit failure = %d, want 0", got)
	}
	history, _ := a.History("cust", "email")
	if len(history) != 1 || history[0].Value != "v1" {
		t.Fatalf("history after limit failure = %+v, want only v1", history)
	}
	rejections, _ := a.Rejections("cust")
	if len(rejections) != 0 {
		t.Fatalf("limit failure must not fabricate rejection records: %+v", rejections)
	}
	value, found, _ := a.ResolveAt("cust", "email", xTime(5, 9))
	if !found || value != "v1" {
		t.Fatalf("existing chain changed after limit failure: %q,%v", value, found)
	}
}

func TestExtraKeyLimitOnDeclareAndNarrow(t *testing.T) {
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{MaxKeysPerCustomer: 2, MaxEntriesPerKey: 8})
	err := a.DeclareConsent(impl.ConsentScope{CustomerID: "c", Keys: []string{"a", "b", "c"}})
	if !errors.Is(err, impl.ErrKeyLimit) {
		t.Fatalf("declare 3 keys with limit 2 err = %v", err)
	}
	xDeclare(t, a, "c", "a", "b")
	if err := a.NarrowConsent("c", []string{"a", "b", "c"}); !errors.Is(err, impl.ErrKeyLimit) {
		t.Fatalf("narrow over limit err = %v, want ErrKeyLimit", err)
	}
	if err := a.NarrowConsent("c", []string{"a"}); err != nil {
		t.Fatalf("narrow to one key: %v", err)
	}
	scope, ok, _ := a.Consent("c")
	if !ok || len(scope.Keys) != 1 || scope.Keys[0] != "a" || scope.Status != impl.ConsentStatusNarrowed {
		t.Fatalf("scope after narrow = %+v ok=%v", scope, ok)
	}
}

func TestExtraHistoryIncludesWithdrawnButNotRejected(t *testing.T) {
	a := xNew(t, impl.AuditOptions{})
	xDeclare(t, a, "cust", "email")
	xCommit(t, a, xChange("cust", "email", "v1", xTime(1, 9), true))
	xCommit(t, a, xChange("cust", "email", "v2", xTime(2, 9), true))
	rejected, _ := a.Propose(xChange("cust", "sms", "x", xTime(2, 9), false))
	_ = rejected

	if _, err := a.RevokeFuture("cust", "email", xTime(1, 9)); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	history, _ := a.History("cust", "email")
	if len(history) != 2 {
		t.Fatalf("history = %d entries, want 2 (active+withdrawn)", len(history))
	}
	if history[0].Status != impl.EntryStatusActive || history[1].Status != impl.EntryStatusWithdrawn {
		t.Fatalf("statuses = %q,%q", history[0].Status, history[1].Status)
	}
	returned, _ := a.History("cust", "email")
	returned[0].Value = "MUTATED"
	again, _ := a.History("cust", "email")
	if again[0].Value != "v1" {
		t.Fatalf("returned slice aliases store: value mutated to %q", again[0].Value)
	}
}

func TestExtraConcurrentDistinctMomentsNoOverlap(t *testing.T) {
	const goroutines = 64
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{
		MaxKeysPerCustomer: 128, MaxEntriesPerKey: 4096,
		Now: func() time.Time { return xClock() },
	})
	xDeclare(t, a, "cust", "email")
	base := xTime(1, 9)

	var wg sync.WaitGroup
	var mu sync.Mutex
	var commitErrs []error
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			change := xChange("cust", "email", fmt.Sprintf("v-%02d", i), base.Add(time.Duration(i)*time.Hour), false)
			entry, err := a.Propose(change)
			if err != nil {
				mu.Lock()
				commitErrs = append(commitErrs, err)
				mu.Unlock()
				return
			}
			if _, err := a.CommitEntry(entry.ID); err != nil {
				mu.Lock()
				commitErrs = append(commitErrs, err)
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if len(commitErrs) != 0 {
		t.Fatalf("concurrent commits produced %d errors: first=%v", len(commitErrs), commitErrs[0])
	}
	history, err := a.History("cust", "email")
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(history) != goroutines {
		t.Fatalf("history len = %d, want %d", len(history), goroutines)
	}
	for i := 0; i < goroutines; i++ {
		at := base.Add(time.Duration(i) * time.Hour)
		value, found, err := a.ResolveAt("cust", "email", at)
		if err != nil || !found || value != fmt.Sprintf("v-%02d", i) {
			t.Fatalf("resolve i=%d at %s = %q,%v,%v", i, at, value, found, err)
		}
	}
}

func TestExtraConcurrentSameMomentBackfillsSingleWinner(t *testing.T) {
	const goroutines = 32
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{
		MaxKeysPerCustomer: 128, MaxEntriesPerKey: 4096,
		Now: func() time.Time { return xClock() },
	})
	xDeclare(t, a, "cust", "email")
	moment := xTime(10, 9)

	var wg sync.WaitGroup
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			change := xChange("cust", "email", fmt.Sprintf("bf-%02d", i), moment, true)
			entry, err := a.Propose(change)
			if err != nil {
				return
			}
			_, _ = a.CommitEntry(entry.ID)
		}(i)
	}
	wg.Wait()

	history, _ := a.History("cust", "email")
	if len(history) != 1 || history[0].Status != impl.EntryStatusActive {
		t.Fatalf("history = %+v, want exactly one active winner", history)
	}
	winner := history[0]
	value, found, err := a.ResolveAt("cust", "email", moment)
	if err != nil || !found || value != winner.Value {
		t.Fatalf("resolve tie = %q,%v,%v want winner %q", value, found, err, winner.Value)
	}
	rejections, _ := a.Rejections("cust")
	if len(rejections) != goroutines-1 {
		t.Fatalf("rejections = %d, want %d losers", len(rejections), goroutines-1)
	}
	for _, rejected := range rejections {
		if rejected.RejectReason == "" {
			t.Fatalf("rejected entry %s has no reason", rejected.ID)
		}
	}
}

func TestExtraConcurrentMixedRealtimeBackfillRealtimeWins(t *testing.T) {
	const perKind = 16
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{
		MaxKeysPerCustomer: 128, MaxEntriesPerKey: 4096,
		Now: func() time.Time { return xClock() },
	})
	xDeclare(t, a, "cust", "email")
	moment := xTime(10, 9)

	var wg sync.WaitGroup
	run := func(i int, backfill bool, prefix string) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			change := xChange("cust", "email", fmt.Sprintf("%s-%02d", prefix, i), moment, backfill)
			entry, err := a.Propose(change)
			if err != nil {
				return
			}
			_, _ = a.CommitEntry(entry.ID)
		}()
	}
	for i := 0; i < perKind; i++ {
		run(i, false, "rt")
		run(i, true, "bf")
	}
	wg.Wait()

	history, _ := a.History("cust", "email")
	if len(history) != 1 {
		t.Fatalf("history len = %d, want exactly one winner", len(history))
	}
	winner := history[0]
	if winner.Backfill {
		t.Fatalf("winner %s is a backfill; realtime must win same-moment ordering", winner.Value)
	}
	value, found, _ := a.ResolveAt("cust", "email", moment)
	if !found || value != winner.Value {
		t.Fatalf("resolve = %q,%v want winner %q", value, found, winner.Value)
	}
	rejections, _ := a.Rejections("cust")
	if len(rejections) != 2*perKind-1 {
		t.Fatalf("rejections = %d, want %d", len(rejections), 2*perKind-1)
	}
}

func TestExtraConcurrentMultipleKeysIndependent(t *testing.T) {
	const keys = 4
	const perKey = 16
	a := impl.NewCrmPreferenceAudit(impl.AuditOptions{
		MaxKeysPerCustomer: 128, MaxEntriesPerKey: 4096,
		Now: func() time.Time { return xClock() },
	})
	agreed := make([]string, keys)
	for k := 0; k < keys; k++ {
		agreed[k] = fmt.Sprintf("key%d", k)
	}
	xDeclare(t, a, "cust", agreed...)
	base := xTime(1, 9)

	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	for k := 0; k < keys; k++ {
		for i := 0; i < perKey; i++ {
			wg.Add(1)
			go func(k, i int) {
				defer wg.Done()
				key := agreed[k]
				at := base.Add(time.Duration(k*100+i) * time.Hour)
				change := xChange("cust", key, fmt.Sprintf("k%d-v%02d", k, i), at, false)
				entry, err := a.Propose(change)
				if err != nil {
					mu.Lock()
					errs = append(errs, err)
					mu.Unlock()
					return
				}
				if _, err := a.CommitEntry(entry.ID); err != nil {
					mu.Lock()
					errs = append(errs, err)
					mu.Unlock()
				}
			}(k, i)
		}
	}
	wg.Wait()
	if len(errs) != 0 {
		t.Fatalf("concurrent multi-key errors: %d first=%v", len(errs), errs[0])
	}
	for k := 0; k < keys; k++ {
		history, err := a.History("cust", agreed[k])
		if err != nil {
			t.Fatalf("history key%d: %v", k, err)
		}
		if len(history) != perKey {
			t.Fatalf("key%d history = %d, want %d", k, len(history), perKey)
		}
		for i := 0; i < perKey; i++ {
			at := base.Add(time.Duration(k*100+i) * time.Hour)
			value, found, err := a.ResolveAt("cust", agreed[k], at)
			if err != nil || !found || value != fmt.Sprintf("k%d-v%02d", k, i) {
				t.Fatalf("key%d i=%d resolve = %q,%v,%v", k, i, value, found, err)
			}
		}
	}
}

func TestExtraNarrowToEmptyKeysBlocksEverything(t *testing.T) {
	a := xNew(t, impl.AuditOptions{})
	xDeclare(t, a, "cust", "email", "sms")
	if err := a.NarrowConsent("cust", []string{}); err != nil {
		t.Fatalf("narrow to empty: %v", err)
	}
	scope, ok, err := a.Consent("cust")
	if err != nil || !ok || scope.Status != impl.ConsentStatusNarrowed || len(scope.Keys) != 0 {
		t.Fatalf("scope = %+v ok=%v err=%v", scope, ok, err)
	}
	for _, key := range []string{"email", "sms", "push"} {
		entry, err := a.Propose(xChange("cust", key, "on", xTime(2, 9), false))
		if err != nil {
			t.Fatalf("propose %s: %v", key, err)
		}
		if entry.Status != impl.EntryStatusRejected || entry.RejectReason == "" {
			t.Fatalf("key %s entry = %+v, want rejected with reason", key, entry)
		}
	}
	rejections, _ := a.Rejections("cust")
	if len(rejections) != 3 {
		t.Fatalf("rejections = %d, want 3", len(rejections))
	}
}

func TestExtraBackfillFillingGapDoesNotOverlap(t *testing.T) {
	a := xNew(t, impl.AuditOptions{})
	xDeclare(t, a, "cust", "email")
	// Bounded early value [d1,d2) and open later value [d4,∞), leaving a gap at d3.
	xCommit(t, a, func() impl.PreferenceChange {
		c := xChange("cust", "email", "early", xTime(1, 9), true)
		c.EffectiveTo = xTime(2, 9)
		return c
	}())
	xCommit(t, a, xChange("cust", "email", "late", xTime(4, 9), true))

	// Backfill the gap with an exactly adjacent interval [d2,d4).
	gapFill, err := a.Propose(func() impl.PreferenceChange {
		c := xChange("cust", "email", "gap-fill", xTime(2, 9), true)
		c.EffectiveTo = xTime(4, 9)
		return c
	}())
	if err != nil {
		t.Fatalf("propose gap fill: %v", err)
	}
	committed, err := a.CommitEntry(gapFill.ID)
	if err != nil {
		t.Fatalf("gap fill must be accepted: %v", err)
	}
	if committed.Status != impl.EntryStatusActive {
		t.Fatalf("gap fill status = %q", committed.Status)
	}

	want := map[int]string{1: "early", 2: "gap-fill", 3: "gap-fill", 4: "late", 5: "late"}
	for day, value := range want {
		got, found, err := a.ResolveAt("cust", "email", xTime(day, 12))
		if err != nil || !found || got != value {
			t.Fatalf("day %d = %q,%v,%v want %s", day, got, found, err, value)
		}
	}
}

func TestExtraZeroValueAuditUsable(t *testing.T) {
	var a impl.CrmPreferenceAudit
	if err := a.DeclareConsent(impl.ConsentScope{CustomerID: "c", Keys: []string{"email"}}); err != nil {
		t.Fatalf("declare on zero-value audit: %v", err)
	}
	committed := xCommit(t, &a, xChange("c", "email", "ok", xTime(2, 9), false))
	if committed.Status != impl.EntryStatusActive {
		t.Fatalf("zero-value commit status = %q", committed.Status)
	}
	value, found, err := a.ResolveAt("c", "email", xTime(3, 9))
	if err != nil || !found || value != "ok" {
		t.Fatalf("zero-value resolve = %q,%v,%v", value, found, err)
	}
}
