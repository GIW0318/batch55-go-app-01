package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-growth-05"
)

var trialBase = time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)

func newTrialBook(t *testing.T) *impl.GrowthTrialConversion {
	t.Helper()
	return impl.NewGrowthTrialConversion()
}

func registerTrialAccount(t *testing.T, g *impl.GrowthTrialConversion, accountID string) {
	t.Helper()
	if err := g.RegisterAccount(accountID, "UTC", trialBase); err != nil {
		t.Fatalf("RegisterAccount(%s): %v", accountID, err)
	}
}

func startTrial(t *testing.T, g *impl.GrowthTrialConversion, accountID string, at time.Time) *impl.Trial {
	t.Helper()
	if err := g.RecordQualifiedUse(accountID, trialBase); err != nil {
		t.Fatalf("RecordQualifiedUse(%s): %v", accountID, err)
	}
	trial, err := g.StartTrial(accountID, at)
	if err != nil {
		t.Fatalf("StartTrial(%s): %v", accountID, err)
	}
	return trial
}

func TestStartTrialWithoutQualifiedUseRejected(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	status, err := g.Status("acc-1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status != impl.TrialNotStarted {
		t.Fatalf("status = %q, want %q", status, impl.TrialNotStarted)
	}
	if _, err := g.StartTrial("acc-1", trialBase.Add(time.Hour)); !errors.Is(err, impl.ErrNoQualifiedUse) {
		t.Fatalf("StartTrial error = %v, want ErrNoQualifiedUse", err)
	}
}

func TestStartTrialUsesFirstQualifiedUse(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	trial := startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	if trial.Status != impl.TrialActive {
		t.Fatalf("status = %q, want %q", trial.Status, impl.TrialActive)
	}
	if !trial.StartAt.Equal(trialBase) {
		t.Fatalf("start = %v, want first qualified use %v", trial.StartAt, trialBase)
	}
	wantExpiry := time.Date(2026, 1, 14, 23, 59, 59, 0, time.UTC)
	if !trial.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("expiry = %v, want %v", trial.ExpiresAt, wantExpiry)
	}
}

func TestLaterQualifiedUseDoesNotMoveStart(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	if err := g.RecordQualifiedUse("acc-1", trialBase.AddDate(0, 0, 2)); err != nil {
		t.Fatalf("later RecordQualifiedUse: %v", err)
	}
	trial, err := g.Trial("acc-1")
	if err != nil {
		t.Fatalf("Trial: %v", err)
	}
	if !trial.StartAt.Equal(trialBase) {
		t.Fatalf("start = %v, want unchanged %v", trial.StartAt, trialBase)
	}
}

func TestExtendAddsDaysWithoutMovingStart(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	if err := g.Extend("acc-1", 7, trialBase.AddDate(0, 0, 1)); err != nil {
		t.Fatalf("Extend: %v", err)
	}
	trial, err := g.Trial("acc-1")
	if err != nil {
		t.Fatalf("Trial: %v", err)
	}
	wantExpiry := time.Date(2026, 1, 21, 23, 59, 59, 0, time.UTC)
	if !trial.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("expiry = %v, want %v", trial.ExpiresAt, wantExpiry)
	}
	if !trial.StartAt.Equal(trialBase) {
		t.Fatalf("start moved to %v, want %v", trial.StartAt, trialBase)
	}
	if len(trial.Extensions) != 1 || trial.Extensions[0].Days != 7 {
		t.Fatalf("extensions = %+v, want one 7-day entry", trial.Extensions)
	}
}

func TestExtendTwiceTotalsFourteenDays(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	if err := g.Extend("acc-1", 7, trialBase.AddDate(0, 0, 1)); err != nil {
		t.Fatalf("first Extend: %v", err)
	}
	if err := g.Extend("acc-1", 7, trialBase.AddDate(0, 0, 2)); err != nil {
		t.Fatalf("second Extend: %v", err)
	}
	trial, err := g.Trial("acc-1")
	if err != nil {
		t.Fatalf("Trial: %v", err)
	}
	if trial.Status != impl.TrialExtended {
		t.Fatalf("status = %q, want %q", trial.Status, impl.TrialExtended)
	}
	wantExpiry := time.Date(2026, 1, 28, 23, 59, 59, 0, time.UTC)
	if !trial.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("expiry = %v, want %v", trial.ExpiresAt, wantExpiry)
	}
	if len(trial.Extensions) != 2 {
		t.Fatalf("extensions = %d, want 2", len(trial.Extensions))
	}
}

func TestThirdExtensionRejected(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	if err := g.Extend("acc-1", 7, trialBase.AddDate(0, 0, 1)); err != nil {
		t.Fatalf("first Extend: %v", err)
	}
	if err := g.Extend("acc-1", 7, trialBase.AddDate(0, 0, 2)); err != nil {
		t.Fatalf("second Extend: %v", err)
	}
	err := g.Extend("acc-1", 1, trialBase.AddDate(0, 0, 3))
	if !errors.Is(err, impl.ErrExtensionLimit) {
		t.Fatalf("third Extend error = %v, want ErrExtensionLimit", err)
	}
	trial, err := g.Trial("acc-1")
	if err != nil {
		t.Fatalf("Trial: %v", err)
	}
	if !trial.ExpiresAt.Equal(time.Date(2026, 1, 28, 23, 59, 59, 0, time.UTC)) {
		t.Fatalf("expiry = %v, want unchanged 2026-01-28", trial.ExpiresAt)
	}
}

func TestExtensionLongerThanFourteenDaysRejected(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	err := g.Extend("acc-1", 15, trialBase.AddDate(0, 0, 1))
	if !errors.Is(err, impl.ErrExtensionTooLong) {
		t.Fatalf("Extend error = %v, want ErrExtensionTooLong", err)
	}
	trial, err := g.Trial("acc-1")
	if err != nil {
		t.Fatalf("Trial: %v", err)
	}
	if !trial.ExpiresAt.Equal(time.Date(2026, 1, 14, 23, 59, 59, 0, time.UTC)) {
		t.Fatalf("expiry = %v, want unchanged 2026-01-14", trial.ExpiresAt)
	}
}

func TestQuoteRemainingCountsWholeDays(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	atStart, err := g.QuoteRemaining("acc-1", trialBase)
	if err != nil {
		t.Fatalf("QuoteRemaining at start: %v", err)
	}
	if atStart != 14 {
		t.Fatalf("remaining at start = %d, want 14", atStart)
	}
	atDayTen, err := g.QuoteRemaining("acc-1", time.Date(2026, 1, 10, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("QuoteRemaining on day ten: %v", err)
	}
	if atDayTen != 5 {
		t.Fatalf("remaining on day ten = %d, want 5", atDayTen)
	}
}

func TestConvertCreditsRemainingDays(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	conversion, err := g.Convert("acc-1", "pro", time.Date(2026, 1, 10, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if conversion.Plan != "pro" || conversion.CreditedDays != 5 {
		t.Fatalf("conversion = %+v, want plan pro with 5 credited days", conversion)
	}
	status, err := g.Status("acc-1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status != impl.TrialConverted {
		t.Fatalf("status = %q, want %q", status, impl.TrialConverted)
	}
}

func TestExpireAfterConversionRejected(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	if _, err := g.Convert("acc-1", "pro", time.Date(2026, 1, 10, 8, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("Convert: %v", err)
	}
	err := g.Expire("acc-1", time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrInvalidTrialState) {
		t.Fatalf("Expire error = %v, want ErrInvalidTrialState", err)
	}
}

func TestExpireBeforeExpiryRejected(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	err := g.Expire("acc-1", time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrTrialNotExpired) {
		t.Fatalf("Expire error = %v, want ErrTrialNotExpired", err)
	}
	status, err := g.Status("acc-1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status != impl.TrialActive {
		t.Fatalf("status = %q, want %q", status, impl.TrialActive)
	}
}

func TestExpireEntersReadOnlyCooldown(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	if err := g.Expire("acc-1", time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("Expire: %v", err)
	}
	status, err := g.Status("acc-1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status != impl.TrialCooldown {
		t.Fatalf("status = %q, want %q", status, impl.TrialCooldown)
	}
	readOnly, err := g.ReadOnly("acc-1")
	if err != nil {
		t.Fatalf("ReadOnly: %v", err)
	}
	if !readOnly {
		t.Fatal("cooldown account data must be read-only")
	}
}

func TestCooldownBlocksNewTrialFor180Days(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	if err := g.Expire("acc-1", time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("Expire: %v", err)
	}
	until, err := g.CooldownUntil("acc-1")
	if err != nil {
		t.Fatalf("CooldownUntil: %v", err)
	}
	expiry := time.Date(2026, 1, 14, 23, 59, 59, 0, time.UTC)
	if !until.Equal(expiry.AddDate(0, 0, 180)) {
		t.Fatalf("cooldown until = %v, want %v", until, expiry.AddDate(0, 0, 180))
	}
	if _, err := g.StartTrial("acc-1", time.Date(2026, 1, 16, 0, 0, 0, 0, time.UTC)); !errors.Is(err, impl.ErrCooldownActive) {
		t.Fatalf("StartTrial error = %v, want ErrCooldownActive", err)
	}
}

func TestExtendAfterConversionRejected(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	if _, err := g.Convert("acc-1", "pro", time.Date(2026, 1, 10, 8, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("Convert: %v", err)
	}
	err := g.Extend("acc-1", 1, time.Date(2026, 1, 11, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrTrialNotActive) {
		t.Fatalf("Extend error = %v, want ErrTrialNotActive", err)
	}
}

func TestRestoreTrialPreservesHistory(t *testing.T) {
	g := newTrialBook(t)
	registerTrialAccount(t, g, "acc-1")
	startTrial(t, g, "acc-1", trialBase.Add(2*time.Hour))
	if err := g.Extend("acc-1", 7, trialBase.AddDate(0, 0, 1)); err != nil {
		t.Fatalf("Extend: %v", err)
	}
	if _, err := g.Convert("acc-1", "pro", time.Date(2026, 1, 10, 8, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("Convert: %v", err)
	}
	data, err := g.SnapshotTrial("acc-1")
	if err != nil {
		t.Fatalf("SnapshotTrial: %v", err)
	}
	restored := impl.NewGrowthTrialConversion()
	if err := restored.RestoreTrial(data); err != nil {
		t.Fatalf("RestoreTrial: %v", err)
	}
	status, err := restored.Status("acc-1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status != impl.TrialConverted {
		t.Fatalf("status = %q, want %q", status, impl.TrialConverted)
	}
	trial, err := restored.Trial("acc-1")
	if err != nil {
		t.Fatalf("Trial: %v", err)
	}
	if !trial.StartAt.Equal(trialBase) {
		t.Fatalf("start = %v, want %v", trial.StartAt, trialBase)
	}
	if len(trial.Extensions) != 1 || trial.Extensions[0].Days != 7 {
		t.Fatalf("extensions = %+v, want one 7-day entry", trial.Extensions)
	}
	if trial.Conversion == nil || trial.Conversion.CreditedDays != 12 {
		t.Fatalf("conversion = %+v, want 12 credited days for 2026-01-10 through 2026-01-21", trial.Conversion)
	}
}
