package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-recommend-04"
)

var explainNow = time.Date(2026, 8, 3, 10, 0, 0, 0, time.UTC)

func newExplainGate() *impl.RecommendExplanationFingerprintGate {
	g := impl.NewRecommendExplanationFingerprintGate(impl.GateConfig{
		MaxSignalsPerObject:  8,
		MinReasonsPerPackage: 1,
		MaxReasonsPerPackage: 5,
	})
	g.SetNow(explainNow)
	return g
}

func observeExplainSignal(t *testing.T, g *impl.RecommendExplanationFingerprintGate, objectID, signalKey, signalType, value string) impl.Signal {
	t.Helper()
	signal, err := g.ObserveSignal(impl.SignalObservation{
		ObjectID:       objectID,
		SignalKey:      signalKey,
		SignalType:     signalType,
		CanonicalValue: value,
	})
	if err != nil {
		t.Fatalf("ObserveSignal(%q, %q) failed: %v", objectID, signalKey, err)
	}
	return signal
}

func blockExplainType(t *testing.T, g *impl.RecommendExplanationFingerprintGate, userID, signalType string, blocked bool) {
	t.Helper()
	if err := g.SetBlockedType(userID, signalType, blocked); err != nil {
		t.Fatalf("SetBlockedType(%q, %q, %v) failed: %v", userID, signalType, blocked, err)
	}
}

func publishExplanation(t *testing.T, g *impl.RecommendExplanationFingerprintGate, objectID, requestID, userID string, reasons ...impl.ReasonItem) impl.ExplanationPackage {
	t.Helper()
	pkg, err := g.PublishExplanation(impl.ExplanationDraft{
		ObjectID:  objectID,
		RequestID: requestID,
		UserID:    userID,
		Reasons:   reasons,
	})
	if err != nil {
		t.Fatalf("PublishExplanation(%q, %q) failed: %v", objectID, requestID, err)
	}
	return pkg
}

func readExplanation(t *testing.T, g *impl.RecommendExplanationFingerprintGate, userID, objectID, requestID string) impl.ExplanationView {
	t.Helper()
	view, err := g.ReadExplanation(userID, objectID, requestID)
	if err != nil {
		t.Fatalf("ReadExplanation(%q, %q, %q) failed: %v", userID, objectID, requestID, err)
	}
	return view
}

func reason(key, signalType, text string) impl.ReasonItem {
	return impl.ReasonItem{SignalKey: key, SignalType: signalType, Text: text}
}

func TestObserveSignalAndFingerprint(t *testing.T) {
	g := newExplainGate()

	signal := observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	if signal.Fingerprint == "" {
		t.Fatal("observed signal has empty fingerprint")
	}
	if signal.Fingerprint != g.ValueFingerprint("100.00") {
		t.Fatalf("signal fingerprint = %q, want %q", signal.Fingerprint, g.ValueFingerprint("100.00"))
	}
	if signal.CanonicalValue != "100.00" || signal.SignalType != "price" {
		t.Fatalf("signal = %+v, want canonical 100.00 of type price", signal)
	}
	if !signal.ObservedAt.Equal(explainNow) {
		t.Fatalf("observed at = %v, want %v", signal.ObservedAt, explainNow)
	}

	g.SetNow(explainNow.Add(time.Minute))
	updated := observeExplainSignal(t, g, "obj-1", "price", "price", "90.00")
	if updated.Fingerprint == signal.Fingerprint {
		t.Fatalf("updated fingerprint %q equals the old one", updated.Fingerprint)
	}
	stored, ok := g.QuerySignal("obj-1", "price")
	if !ok || stored.CanonicalValue != "90.00" || stored.Fingerprint != updated.Fingerprint {
		t.Fatalf("QuerySignal(price) = %+v, %v; want updated 90.00", stored, ok)
	}
	if _, ok := g.QuerySignal("obj-1", "missing"); ok {
		t.Fatal("QuerySignal(missing) unexpectedly found")
	}
}

func TestObserveSignalValidationAndLimit(t *testing.T) {
	g := impl.NewRecommendExplanationFingerprintGate(impl.GateConfig{
		MaxSignalsPerObject:  2,
		MinReasonsPerPackage: 1,
		MaxReasonsPerPackage: 5,
	})
	g.SetNow(explainNow)

	invalid := []impl.SignalObservation{
		{SignalKey: "price", SignalType: "price", CanonicalValue: "1"},
		{ObjectID: "obj-1", SignalType: "price", CanonicalValue: "1"},
		{ObjectID: "obj-1", SignalKey: "price", CanonicalValue: "1"},
		{ObjectID: "obj-1", SignalKey: "price", SignalType: "price"},
	}
	for i, obs := range invalid {
		if _, err := g.ObserveSignal(obs); !errors.Is(err, impl.ErrInvalidSignal) {
			t.Fatalf("invalid observation %d error = %v, want ErrInvalidSignal", i, err)
		}
	}

	observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	observeExplainSignal(t, g, "obj-1", "stock", "stock", "12")
	if _, err := g.ObserveSignal(impl.SignalObservation{ObjectID: "obj-1", SignalKey: "browse", SignalType: "browse", CanonicalValue: "3"}); !errors.Is(err, impl.ErrSignalLimit) {
		t.Fatalf("signal over limit error = %v, want ErrSignalLimit", err)
	}
	updated := observeExplainSignal(t, g, "obj-1", "price", "price", "95.00")
	if updated.CanonicalValue != "95.00" {
		t.Fatalf("existing signal update = %+v, want 95.00", updated)
	}
}

func TestBlockedTypeHandling(t *testing.T) {
	g := newExplainGate()
	blockExplainType(t, g, "user-1", "browse", true)
	blockExplainType(t, g, "user-1", "price", true)
	blockExplainType(t, g, "user-1", "price", true)

	blocked := g.BlockedTypes("user-1")
	if len(blocked) != 2 || blocked[0] != "browse" || blocked[1] != "price" {
		t.Fatalf("blocked types = %v, want sorted [browse price]", blocked)
	}
	blockExplainType(t, g, "user-1", "browse", false)
	blocked = g.BlockedTypes("user-1")
	if len(blocked) != 1 || blocked[0] != "price" {
		t.Fatalf("blocked types after unblock = %v, want [price]", blocked)
	}
	if err := g.SetBlockedType("  ", "price", true); !errors.Is(err, impl.ErrInvalidUser) {
		t.Fatalf("blank user error = %v, want ErrInvalidUser", err)
	}
	if err := g.SetBlockedType("user-1", "  ", true); !errors.Is(err, impl.ErrInvalidSignal) {
		t.Fatalf("blank type error = %v, want ErrInvalidSignal", err)
	}
}

func TestPublishDraftValidation(t *testing.T) {
	g := newExplainGate()
	observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	validReason := reason("price", "price", "price is low")

	if _, err := g.PublishExplanation(impl.ExplanationDraft{ObjectID: "  ", RequestID: "req-1", UserID: "user-1", Reasons: []impl.ReasonItem{validReason}}); !errors.Is(err, impl.ErrInvalidObject) {
		t.Fatalf("blank object error = %v, want ErrInvalidObject", err)
	}
	if _, err := g.PublishExplanation(impl.ExplanationDraft{ObjectID: "obj-1", RequestID: "  ", UserID: "user-1", Reasons: []impl.ReasonItem{validReason}}); !errors.Is(err, impl.ErrInvalidDraft) {
		t.Fatalf("blank request error = %v, want ErrInvalidDraft", err)
	}
	if _, err := g.PublishExplanation(impl.ExplanationDraft{ObjectID: "obj-1", RequestID: "req-1", UserID: "  ", Reasons: []impl.ReasonItem{validReason}}); !errors.Is(err, impl.ErrInvalidUser) {
		t.Fatalf("blank user error = %v, want ErrInvalidUser", err)
	}
	if _, err := g.PublishExplanation(impl.ExplanationDraft{ObjectID: "obj-1", RequestID: "req-1", UserID: "user-1"}); !errors.Is(err, impl.ErrInvalidDraft) {
		t.Fatalf("empty reasons error = %v, want ErrInvalidDraft", err)
	}
	six := []impl.ReasonItem{validReason, validReason, validReason, validReason, validReason, validReason}
	if _, err := g.PublishExplanation(impl.ExplanationDraft{ObjectID: "obj-1", RequestID: "req-1", UserID: "user-1", Reasons: six}); !errors.Is(err, impl.ErrInvalidDraft) {
		t.Fatalf("six reasons error = %v, want ErrInvalidDraft", err)
	}
	if _, err := g.PublishExplanation(impl.ExplanationDraft{ObjectID: "obj-1", RequestID: "req-1", UserID: "user-1", Reasons: []impl.ReasonItem{reason("missing", "price", "x")}}); !errors.Is(err, impl.ErrSignalNotFound) {
		t.Fatalf("unknown signal error = %v, want ErrSignalNotFound", err)
	}
	if _, err := g.PublishExplanation(impl.ExplanationDraft{ObjectID: "obj-1", RequestID: "req-1", UserID: "user-1", Reasons: []impl.ReasonItem{validReason, validReason}}); !errors.Is(err, impl.ErrDuplicateReason) {
		t.Fatalf("duplicate reason error = %v, want ErrDuplicateReason", err)
	}
	if _, err := g.PublishExplanation(impl.ExplanationDraft{ObjectID: "obj-1", RequestID: "req-1", UserID: "user-1", Reasons: []impl.ReasonItem{reason("price", "stock", "type mismatch")}}); !errors.Is(err, impl.ErrInvalidDraft) {
		t.Fatalf("signal type mismatch error = %v, want ErrInvalidDraft", err)
	}
}

func TestBlockedTypesScopedPerUser(t *testing.T) {
	g := newExplainGate()
	blockExplainType(t, g, "user-1", "browse", true)
	blockExplainType(t, g, "user-2", "price", true)

	userOne := g.BlockedTypes("user-1")
	if len(userOne) != 1 || userOne[0] != "browse" {
		t.Fatalf("user-1 blocked types = %v, want [browse]", userOne)
	}
	userTwo := g.BlockedTypes("user-2")
	if len(userTwo) != 1 || userTwo[0] != "price" {
		t.Fatalf("user-2 blocked types = %v, want [price]", userTwo)
	}
	if none := g.BlockedTypes("user-3"); len(none) != 0 {
		t.Fatalf("unknown user blocked types = %v, want none", none)
	}
}

func TestPublishSnapshotIsImmutable(t *testing.T) {
	g := newExplainGate()
	observed := observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	pkg := publishExplanation(t, g, "obj-1", "req-1", "user-1", reason("price", "price", "price is low"))
	if len(pkg.Reasons) != 1 {
		t.Fatalf("package reasons = %d, want 1", len(pkg.Reasons))
	}
	snapshot := pkg.Reasons[0]
	if snapshot.ObservedValue != "100.00" || snapshot.Fingerprint != observed.Fingerprint {
		t.Fatalf("reason snapshot = %+v, want observed value and fingerprint", snapshot)
	}
	if !snapshot.ObservedAt.Equal(explainNow) {
		t.Fatalf("reason observed at = %v, want %v", snapshot.ObservedAt, explainNow)
	}

	g.SetNow(explainNow.Add(time.Hour))
	observeExplainSignal(t, g, "obj-1", "price", "price", "120.00")
	reloaded, ok := g.QueryPackage("obj-1", "req-1")
	if !ok {
		t.Fatal("QueryPackage not found")
	}
	if len(reloaded.Reasons) != 1 || reloaded.Reasons[0].ObservedValue != "100.00" {
		t.Fatalf("package after signal change = %+v, want the original 100.00 snapshot", reloaded.Reasons)
	}
	if reloaded.Reasons[0].Fingerprint != observed.Fingerprint {
		t.Fatalf("package fingerprint = %q, want original %q", reloaded.Reasons[0].Fingerprint, observed.Fingerprint)
	}
}

func TestSinglePublishedPackageConflict(t *testing.T) {
	g := newExplainGate()
	observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	first := publishExplanation(t, g, "obj-1", "req-1", "user-1", reason("price", "price", "first"))

	if _, err := g.PublishExplanation(impl.ExplanationDraft{
		ObjectID:  "obj-1",
		RequestID: "req-1",
		UserID:    "user-1",
		Reasons:   []impl.ReasonItem{reason("price", "price", "second")},
	}); !errors.Is(err, impl.ErrPackageNotExhausted) {
		t.Fatalf("second publish error = %v, want ErrPackageNotExhausted", err)
	}
	current, ok := g.QueryPackage("obj-1", "req-1")
	if !ok || current.PackageID != first.PackageID {
		t.Fatalf("current package = %+v, %v; want original %q", current, ok, first.PackageID)
	}
}

func TestPublishStateAndMetadata(t *testing.T) {
	g := newExplainGate()
	observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	pkg := publishExplanation(t, g, "obj-1", "req-1", "user-1", reason("price", "price", "price is low"))

	if pkg.PackageID == "" {
		t.Fatal("published package identifier is empty")
	}
	if pkg.State != impl.PackagePublished {
		t.Fatalf("published package state = %q, want published", pkg.State)
	}
	if pkg.ObjectID != "obj-1" || pkg.RequestID != "req-1" || pkg.UserID != "user-1" {
		t.Fatalf("published package binding = %+v, want obj-1/req-1/user-1", pkg)
	}
	if pkg.PublishedAt.IsZero() {
		t.Fatal("published package has zero publication time")
	}
	if len(pkg.Reasons) != 1 || pkg.Reasons[0].SignalKey != "price" {
		t.Fatalf("published reasons = %+v, want one price reason", pkg.Reasons)
	}
}

func TestValueFingerprintStableForCanonicalValue(t *testing.T) {
	g := newExplainGate()

	first := g.ValueFingerprint("100.00")
	if first == "" {
		t.Fatal("fingerprint of a canonical value is empty")
	}
	if second := g.ValueFingerprint("100.00"); second != first {
		t.Fatalf("fingerprint changed for the same canonical value: %q vs %q", second, first)
	}
	if other := g.ValueFingerprint("100.01"); other == first {
		t.Fatalf("different canonical values share fingerprint %q", first)
	}
	observed := observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	if observed.Fingerprint != first {
		t.Fatalf("observed fingerprint = %q, want %q", observed.Fingerprint, first)
	}
}

func TestEmptyWhenAllExpired(t *testing.T) {
	g := newExplainGate()
	observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	observeExplainSignal(t, g, "obj-1", "stock", "stock", "12")
	publishExplanation(t, g, "obj-1", "req-1", "user-1",
		reason("price", "price", "price is low"),
		reason("stock", "stock", "stock is high"),
	)
	g.SetNow(explainNow.Add(time.Minute))
	observeExplainSignal(t, g, "obj-1", "price", "price", "120.00")
	observeExplainSignal(t, g, "obj-1", "stock", "stock", "2")

	view := readExplanation(t, g, "user-1", "obj-1", "req-1")
	if !view.Empty || len(view.Items) != 0 {
		t.Fatalf("all expired view = %+v, want empty explanation", view)
	}
	if view.FilteredCount != 2 || view.ExpiredCount != 2 || view.BlockedCount != 0 {
		t.Fatalf("all expired counters = %+v, want two expired filters", view)
	}
	status, ok := g.PackageStatus("obj-1", "req-1")
	if !ok || !status.AllExpired || status.Expired != 2 || status.State != impl.PackageExhausted {
		t.Fatalf("exhausted package status = %+v, %v", status, ok)
	}
}

func TestPackageStatusBeforeExpiry(t *testing.T) {
	g := newExplainGate()
	observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	observeExplainSignal(t, g, "obj-1", "stock", "stock", "12")
	pkg := publishExplanation(t, g, "obj-1", "req-1", "user-1",
		reason("price", "price", "price is low"),
		reason("stock", "stock", "stock is high"),
	)

	status, ok := g.PackageStatus("obj-1", "req-1")
	if !ok {
		t.Fatal("PackageStatus did not find the published package")
	}
	if status.PackageID != pkg.PackageID {
		t.Fatalf("status package id = %q, want %q", status.PackageID, pkg.PackageID)
	}
	if status.Total != 2 || status.Expired != 0 || status.AllExpired {
		t.Fatalf("status counts = %+v, want total 2 with no expired reasons", status)
	}
	if status.State != impl.PackagePublished {
		t.Fatalf("status state = %q, want published", status.State)
	}
}

func TestPackageByIDRetainsPublishedPackage(t *testing.T) {
	g := newExplainGate()
	observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	pkg := publishExplanation(t, g, "obj-1", "req-1", "user-1", reason("price", "price", "price is low"))

	byID, ok := g.PackageByID(pkg.PackageID)
	if !ok {
		t.Fatalf("PackageByID(%q) not found", pkg.PackageID)
	}
	if byID.PackageID != pkg.PackageID || byID.ObjectID != "obj-1" || byID.RequestID != "req-1" {
		t.Fatalf("package by id = %+v, want the published package", byID)
	}
	if len(byID.Reasons) != 1 || byID.Reasons[0].SignalKey != "price" {
		t.Fatalf("package by id reasons = %+v, want one price reason", byID.Reasons)
	}
	if _, ok := g.PackageByID("missing-package"); ok {
		t.Fatal("PackageByID unexpectedly found an unknown package")
	}
}

func TestConcurrentPublishSingleWinner(t *testing.T) {
	g := newExplainGate()
	observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	observeExplainSignal(t, g, "obj-1", "stock", "stock", "12")

	errs := make([]error, 2)
	startGate := make(chan struct{})
	var wg sync.WaitGroup
	for i, signalKey := range []string{"price", "stock"} {
		wg.Add(1)
		go func(index int, key string) {
			defer wg.Done()
			<-startGate
			_, errs[index] = g.PublishExplanation(impl.ExplanationDraft{
				ObjectID:  "obj-1",
				RequestID: "req-1",
				UserID:    "user-1",
				Reasons:   []impl.ReasonItem{reason(key, key, "reason "+key)},
			})
		}(i, signalKey)
	}
	close(startGate)
	wg.Wait()

	successes := 0
	for _, err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrPackageNotExhausted) {
			t.Fatalf("concurrent publish error = %v, want ErrPackageNotExhausted", err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent publish successes = %d, want exactly 1", successes)
	}
	current, ok := g.QueryPackage("obj-1", "req-1")
	if !ok || len(current.Reasons) != 1 {
		t.Fatalf("current package after concurrent publish = %+v, %v; want one reason", current, ok)
	}
}

func TestSnapshotRestoreKeepsSignalsAndBlockedTypes(t *testing.T) {
	g := newExplainGate()
	observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	pkg := publishExplanation(t, g, "obj-1", "req-1", "user-1", reason("price", "price", "price is low"))
	blockExplainType(t, g, "user-1", "browse", true)

	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newExplainGate()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}

	signal, ok := restored.QuerySignal("obj-1", "price")
	if !ok || signal.CanonicalValue != "100.00" || signal.Fingerprint != g.ValueFingerprint("100.00") {
		t.Fatalf("restored signal = %+v, %v; want the 100.00 observation", signal, ok)
	}
	blocked := restored.BlockedTypes("user-1")
	if len(blocked) != 1 || blocked[0] != "browse" {
		t.Fatalf("restored blocked types = %v, want [browse]", blocked)
	}
	current, ok := restored.QueryPackage("obj-1", "req-1")
	if !ok {
		t.Fatal("restored package not found")
	}
	if current.PackageID != pkg.PackageID || current.State != impl.PackagePublished || len(current.Reasons) != 1 {
		t.Fatalf("restored package = %+v, want the published package with one reason", current)
	}
	if current.Reasons[0].ObservedValue != "100.00" || current.Reasons[0].Fingerprint != signal.Fingerprint {
		t.Fatalf("restored reason snapshot = %+v, want the 100.00 value", current.Reasons[0])
	}
	if _, ok := restored.QueryPackage("obj-1", "req-missing"); ok {
		t.Fatal("restored QueryPackage unexpectedly found an unknown request")
	}

	if err := restored.Restore([]byte(`{"packages":[{"package_id":"x"`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if current, ok := restored.QueryPackage("obj-1", "req-1"); !ok || current.PackageID != pkg.PackageID {
		t.Fatalf("package after malformed restore = %+v, %v; want retained package", current, ok)
	}
}

func TestUnknownPackageAndSignal(t *testing.T) {
	g := newExplainGate()
	observeExplainSignal(t, g, "obj-1", "price", "price", "100.00")
	publishExplanation(t, g, "obj-1", "req-1", "user-1", reason("price", "price", "price is low"))

	if _, err := g.ReadExplanation("user-1", "obj-missing", "req-missing"); !errors.Is(err, impl.ErrPackageNotFound) {
		t.Fatalf("unknown package read error = %v, want ErrPackageNotFound", err)
	}
	if _, ok := g.QueryPackage("obj-missing", "req-missing"); ok {
		t.Fatal("QueryPackage unexpectedly found an unknown package")
	}
	if _, ok := g.PackageStatus("obj-missing", "req-missing"); ok {
		t.Fatal("PackageStatus unexpectedly found an unknown package")
	}
	if keys := g.ExpiredReasonKeys("obj-missing", "req-missing"); len(keys) != 0 {
		t.Fatalf("unknown package expired keys = %v, want none", keys)
	}
	if _, err := g.ReadExplanation("  ", "obj-1", "req-1"); !errors.Is(err, impl.ErrInvalidUser) {
		t.Fatalf("blank reader error = %v, want ErrInvalidUser", err)
	}
}
