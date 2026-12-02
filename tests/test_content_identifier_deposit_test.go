package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-content-06"
)

func sampleMeta(title string) impl.Metadata {
	return impl.Metadata{Title: title, Creator: "cataloguer", PublishedYear: 2024}
}

func TestReservedIdentifierIsNotPubliclyAvailable(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	reservation, err := ledger.Reserve("id-1001")
	if err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	if reservation.State != impl.IdentifierReserved {
		t.Fatalf("reservation state = %q, want %q", reservation.State, impl.IdentifierReserved)
	}
	state, err := ledger.IdentifierState("id-1001")
	if err != nil || state != impl.IdentifierReserved {
		t.Fatalf("state = %q err = %v, want reserved", state, err)
	}
	if ledger.PubliclyAvailable("id-1001") {
		t.Fatalf("reserved identifier is publicly available, want false")
	}
}

func TestDuplicateReservationRejected(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1002"); err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	_, err := ledger.Reserve("id-1002")
	if !errors.Is(err, impl.ErrIdentifierTaken) {
		t.Fatalf("second reserve err = %v, want ErrIdentifierTaken", err)
	}
}

func TestSubmittedDepositKeepsIdentifierReserved(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1003"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	receipt, err := ledger.SubmitDeposit("dep-1003", "id-1003", sampleMeta("Draft title"))
	if err != nil {
		t.Fatalf("submit deposit: %v", err)
	}
	if receipt.Status != impl.DepositSubmitted || receipt.Kind != impl.DepositKindBase {
		t.Fatalf("receipt = %+v, want submitted base deposit", receipt)
	}
	state, err := ledger.IdentifierState("id-1003")
	if err != nil || state != impl.IdentifierReserved {
		t.Fatalf("state = %q err = %v, want reserved", state, err)
	}
	if ledger.PubliclyAvailable("id-1003") {
		t.Fatalf("identifier with pending deposit is publicly available, want false")
	}
}

func TestAcceptedDepositRegistersIdentifier(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1004"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	if _, err := ledger.SubmitDeposit("dep-1004", "id-1004", sampleMeta("Final title")); err != nil {
		t.Fatalf("submit deposit: %v", err)
	}
	receipt, err := ledger.AcceptDeposit("dep-1004")
	if err != nil {
		t.Fatalf("accept deposit: %v", err)
	}
	if receipt.Status != impl.DepositAccepted {
		t.Fatalf("receipt status = %q, want accepted", receipt.Status)
	}
	state, err := ledger.IdentifierState("id-1004")
	if err != nil || state != impl.IdentifierRegistered {
		t.Fatalf("state = %q err = %v, want registered", state, err)
	}
	if !ledger.PubliclyAvailable("id-1004") {
		t.Fatalf("registered identifier is not publicly available")
	}
	meta, ok := ledger.MetadataSnapshot("id-1004")
	if !ok {
		t.Fatalf("metadata snapshot missing")
	}
	if meta != sampleMeta("Final title") {
		t.Fatalf("metadata = %+v, want final title", meta)
	}
}

func TestSecondAcceptedBaseDepositRejected(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1005"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	if _, err := ledger.SubmitDeposit("dep-a", "id-1005", sampleMeta("First")); err != nil {
		t.Fatalf("submit first deposit: %v", err)
	}
	if _, err := ledger.SubmitDeposit("dep-b", "id-1005", sampleMeta("Second")); err != nil {
		t.Fatalf("submit second deposit: %v", err)
	}
	if _, err := ledger.AcceptDeposit("dep-a"); err != nil {
		t.Fatalf("accept first deposit: %v", err)
	}
	_, err := ledger.AcceptDeposit("dep-b")
	if !errors.Is(err, impl.ErrIdentifierAlreadyRegistered) {
		t.Fatalf("second accept err = %v, want ErrIdentifierAlreadyRegistered", err)
	}
	meta, ok := ledger.MetadataSnapshot("id-1005")
	if !ok || meta.Title != "First" {
		t.Fatalf("metadata = %+v ok = %v, want First", meta, ok)
	}
}

func TestRepeatedDepositKeyReturnsFirstReceipt(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1006"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	first, err := ledger.SubmitDeposit("dep-1006", "id-1006", sampleMeta("Same"))
	if err != nil {
		t.Fatalf("submit deposit: %v", err)
	}
	second, err := ledger.SubmitDeposit("dep-1006", "id-1006", sampleMeta("Same"))
	if err != nil {
		t.Fatalf("repeat deposit: %v", err)
	}
	if second.Sequence != first.Sequence || second.Status != impl.DepositSubmitted {
		t.Fatalf("second receipt = %+v, want same sequence %d and submitted", second, first.Sequence)
	}
	history, err := ledger.History("id-1006")
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("history length = %d, want 2", len(history))
	}
}

func TestDepositKeyReuseWithDifferentPayloadRejected(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1007"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	if _, err := ledger.SubmitDeposit("dep-1007", "id-1007", sampleMeta("First")); err != nil {
		t.Fatalf("submit deposit: %v", err)
	}
	_, err := ledger.SubmitDeposit("dep-1007", "id-1007", sampleMeta("Changed"))
	if !errors.Is(err, impl.ErrDepositKeyReused) {
		t.Fatalf("reused key err = %v, want ErrDepositKeyReused", err)
	}
}

func TestFailedDepositCannotBeAccepted(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1008"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	if _, err := ledger.SubmitDeposit("dep-1008", "id-1008", sampleMeta("Failed")); err != nil {
		t.Fatalf("submit deposit: %v", err)
	}
	if _, err := ledger.FailDeposit("dep-1008", "metadata mismatch"); err != nil {
		t.Fatalf("fail deposit: %v", err)
	}
	_, err := ledger.AcceptDeposit("dep-1008")
	if !errors.Is(err, impl.ErrDepositState) {
		t.Fatalf("accept failed deposit err = %v, want ErrDepositState", err)
	}
	state, stateErr := ledger.IdentifierState("id-1008")
	if stateErr != nil || state != impl.IdentifierReserved {
		t.Fatalf("state = %q err = %v, want reserved", state, stateErr)
	}
}

func TestWithdrawnIdentifierBecomesUnavailable(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1009"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	withdrawn, err := ledger.Withdraw("id-1009")
	if err != nil {
		t.Fatalf("withdraw identifier: %v", err)
	}
	if withdrawn.State != impl.IdentifierWithdrawn {
		t.Fatalf("withdraw state = %q, want withdrawn", withdrawn.State)
	}
	state, err := ledger.IdentifierState("id-1009")
	if err != nil || state != impl.IdentifierWithdrawn {
		t.Fatalf("state = %q err = %v, want withdrawn", state, err)
	}
	if ledger.PubliclyAvailable("id-1009") {
		t.Fatalf("withdrawn identifier is publicly available, want false")
	}
}

func TestDepositAfterWithdrawRejected(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1010"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	if _, err := ledger.Withdraw("id-1010"); err != nil {
		t.Fatalf("withdraw identifier: %v", err)
	}
	_, err := ledger.SubmitDeposit("dep-1010", "id-1010", sampleMeta("Late"))
	if !errors.Is(err, impl.ErrIdentifierWithdrawn) {
		t.Fatalf("deposit after withdraw err = %v, want ErrIdentifierWithdrawn", err)
	}
}

func TestCannotReserveWithdrawnIdentifierAgain(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1011"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	if _, err := ledger.Withdraw("id-1011"); err != nil {
		t.Fatalf("withdraw identifier: %v", err)
	}
	_, err := ledger.Reserve("id-1011")
	if !errors.Is(err, impl.ErrIdentifierWithdrawn) {
		t.Fatalf("reserve withdrawn id err = %v, want ErrIdentifierWithdrawn", err)
	}
}

func TestCorrectionKeepsOriginalSnapshot(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1012"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	if _, err := ledger.SubmitDeposit("dep-base", "id-1012", sampleMeta("Original title")); err != nil {
		t.Fatalf("submit base deposit: %v", err)
	}
	if _, err := ledger.AcceptDeposit("dep-base"); err != nil {
		t.Fatalf("accept base deposit: %v", err)
	}
	correction, err := ledger.SubmitCorrection("id-1012", "dep-corr", "dep-base", sampleMeta("Corrected title"))
	if err != nil {
		t.Fatalf("submit correction: %v", err)
	}
	if correction.Kind != impl.DepositKindCorrection || correction.References != "dep-base" {
		t.Fatalf("correction receipt = %+v, want correction referencing dep-base", correction)
	}
	if _, err := ledger.AcceptDeposit("dep-corr"); err != nil {
		t.Fatalf("accept correction: %v", err)
	}
	current, ok := ledger.MetadataSnapshot("id-1012")
	if !ok || current.Title != "Corrected title" {
		t.Fatalf("current metadata = %+v ok = %v, want corrected title", current, ok)
	}
	original, ok := ledger.DepositSnapshot("dep-base")
	if !ok || original.Title != "Original title" {
		t.Fatalf("original snapshot = %+v ok = %v, want original title", original, ok)
	}
}

func TestCorrectionRequiresAcceptedBaseDeposit(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1013"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	if _, err := ledger.SubmitDeposit("dep-pending", "id-1013", sampleMeta("Pending")); err != nil {
		t.Fatalf("submit deposit: %v", err)
	}
	_, err := ledger.SubmitCorrection("id-1013", "dep-corr", "dep-pending", sampleMeta("Correction"))
	if !errors.Is(err, impl.ErrCorrectionBaseInvalid) {
		t.Fatalf("correction err = %v, want ErrCorrectionBaseInvalid", err)
	}
}

func TestHistoryIsAppendOnlyAndOrdered(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1014"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	if _, err := ledger.SubmitDeposit("dep-1014", "id-1014", sampleMeta("Original")); err != nil {
		t.Fatalf("submit deposit: %v", err)
	}
	if _, err := ledger.AcceptDeposit("dep-1014"); err != nil {
		t.Fatalf("accept deposit: %v", err)
	}
	if _, err := ledger.SubmitCorrection("id-1014", "dep-corr-1014", "dep-1014", sampleMeta("Revised")); err != nil {
		t.Fatalf("submit correction: %v", err)
	}
	if _, err := ledger.AcceptDeposit("dep-corr-1014"); err != nil {
		t.Fatalf("accept correction: %v", err)
	}
	history, err := ledger.History("id-1014")
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(history) != 5 {
		t.Fatalf("history length = %d, want 5", len(history))
	}
	wantKinds := []string{impl.HistoryKindReserve, impl.DepositKindBase, impl.DepositKindBase, impl.DepositKindCorrection, impl.DepositKindCorrection}
	for i, entry := range history {
		if entry.Sequence != i+1 {
			t.Fatalf("entry %d sequence = %d, want %d", i, entry.Sequence, i+1)
		}
		if entry.Kind != wantKinds[i] {
			t.Fatalf("entry %d kind = %q, want %q", i, entry.Kind, wantKinds[i])
		}
	}
	if history[1].Status != impl.DepositSubmitted || history[2].Status != impl.DepositAccepted {
		t.Fatalf("base deposit statuses = %q/%q, want submitted/accepted", history[1].Status, history[2].Status)
	}
}

func TestSnapshotRestoresLedger(t *testing.T) {
	ledger := impl.NewContentIdentifierDeposit()
	if _, err := ledger.Reserve("id-1015"); err != nil {
		t.Fatalf("reserve identifier: %v", err)
	}
	if _, err := ledger.SubmitDeposit("dep-1015", "id-1015", sampleMeta("Persisted")); err != nil {
		t.Fatalf("submit deposit: %v", err)
	}
	if _, err := ledger.AcceptDeposit("dep-1015"); err != nil {
		t.Fatalf("accept deposit: %v", err)
	}
	data, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewContentIdentifierDeposit()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	state, err := restored.IdentifierState("id-1015")
	if err != nil || state != impl.IdentifierRegistered {
		t.Fatalf("restored state = %q err = %v, want registered", state, err)
	}
	meta, ok := restored.MetadataSnapshot("id-1015")
	if !ok || meta.Title != "Persisted" {
		t.Fatalf("restored metadata = %+v ok = %v, want Persisted", meta, ok)
	}
	history, err := restored.History("id-1015")
	if err != nil || len(history) != 3 {
		t.Fatalf("restored history length = %d err = %v, want 3", len(history), err)
	}
	if _, err := restored.Withdraw("id-1015"); err != nil {
		t.Fatalf("withdraw restored identifier: %v", err)
	}
}
