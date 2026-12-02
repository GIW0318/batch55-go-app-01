package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-procure-05"
)

var procureBase = time.Date(2026, time.April, 6, 9, 0, 0, 0, time.UTC)

func newMatcher(maxLines int) *impl.ProcureThreeWayMatch {
	return impl.NewProcureThreeWayMatch(impl.MatchConfig{
		Tolerances: []impl.Tolerance{
			{Category: "parts", Quantity: 2, PriceBPS: 300},
		},
		MaxInvoiceLines: maxLines,
	})
}

func mustPOLine(t *testing.T, m *impl.ProcureThreeWayMatch, line impl.PurchaseOrderLine) {
	t.Helper()
	if err := m.AddPurchaseOrderLine(line); err != nil {
		t.Fatalf("AddPurchaseOrderLine(%q) failed: %v", line.POLineID, err)
	}
}

func mustReceipt(t *testing.T, m *impl.ProcureThreeWayMatch, receipt impl.ReceiptLine) {
	t.Helper()
	if err := m.AddReceiptLine(receipt); err != nil {
		t.Fatalf("AddReceiptLine(%q) failed: %v", receipt.ReceiptID, err)
	}
}

func mustReceive(t *testing.T, m *impl.ProcureThreeWayMatch, invoice impl.Invoice) impl.MatchCase {
	t.Helper()
	matchCase, err := m.ReceiveInvoice(invoice)
	if err != nil {
		t.Fatalf("ReceiveInvoice(%q) failed: %v", invoice.InvoiceKey, err)
	}
	return matchCase
}

func mustMatch(t *testing.T, m *impl.ProcureThreeWayMatch, invoiceKey string) impl.MatchCase {
	t.Helper()
	matchCase, err := m.Match(invoiceKey)
	if err != nil {
		t.Fatalf("Match(%q) failed: %v", invoiceKey, err)
	}
	return matchCase
}

func partsLine(lineID string, qty int, price int64) impl.PurchaseOrderLine {
	return impl.PurchaseOrderLine{
		POLineID:       lineID,
		POID:           "PO-1",
		Category:       "parts",
		OrderedQty:     qty,
		UnitPriceCents: price,
	}
}

func partsReceipt(receiptID, lineID string, qty int) impl.ReceiptLine {
	return impl.ReceiptLine{
		ReceiptID:   receiptID,
		POLineID:    lineID,
		ReceivedQty: qty,
		ReceivedAt:  procureBase,
	}
}

func partsInvoice(invoiceKey string, lines ...impl.InvoiceLine) impl.Invoice {
	return impl.Invoice{InvoiceKey: invoiceKey, Supplier: "acme-supply", Lines: lines}
}

func invoiceLine(no int, lineID string, qty int, price int64) impl.InvoiceLine {
	return impl.InvoiceLine{
		LineNo:         no,
		POLineID:       lineID,
		Category:       "parts",
		Quantity:       qty,
		UnitPriceCents: price,
	}
}

func TestAddPurchaseOrderLineValidation(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))

	if err := m.AddPurchaseOrderLine(partsLine("PO-1-L1", 100, 1000)); !errors.Is(err, impl.ErrLineExists) {
		t.Fatalf("duplicate line error = %v, want ErrLineExists", err)
	}
	if err := m.AddPurchaseOrderLine(partsLine("  ", 100, 1000)); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("blank line id error = %v, want ErrInvalidLine", err)
	}
	if err := m.AddPurchaseOrderLine(partsLine("PO-1-L2", 0, 1000)); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("zero quantity error = %v, want ErrInvalidLine", err)
	}
	if err := m.AddPurchaseOrderLine(impl.PurchaseOrderLine{
		POLineID:       "PO-1-L3",
		POID:           "PO-1",
		Category:       "unknown",
		OrderedQty:     10,
		UnitPriceCents: 100,
	}); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("unknown category error = %v, want ErrInvalidLine", err)
	}
}

func TestAddReceiptLineValidation(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 100))

	if err := m.AddReceiptLine(partsReceipt("RC-1", "PO-1-L1", 10)); !errors.Is(err, impl.ErrInvalidReceipt) {
		t.Fatalf("duplicate receipt error = %v, want ErrInvalidReceipt", err)
	}
	if err := m.AddReceiptLine(partsReceipt("RC-2", "PO-9-L1", 10)); !errors.Is(err, impl.ErrInvalidReceipt) {
		t.Fatalf("unknown po line error = %v, want ErrInvalidReceipt", err)
	}
	reversed := partsReceipt("RC-3", "PO-1-L1", 5)
	reversed.ReversedQty = 6
	if err := m.AddReceiptLine(reversed); !errors.Is(err, impl.ErrInvalidReceipt) {
		t.Fatalf("reversed over receipt error = %v, want ErrInvalidReceipt", err)
	}
}

func TestReceiveInvoiceRejectsTooManyLines(t *testing.T) {
	m := newMatcher(2)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	invoice := partsInvoice("INV-BIG",
		invoiceLine(1, "PO-1-L1", 10, 1000),
		invoiceLine(2, "PO-1-L1", 10, 1000),
		invoiceLine(3, "PO-1-L1", 10, 1000),
	)
	if _, err := m.ReceiveInvoice(invoice); !errors.Is(err, impl.ErrInvoiceTooLarge) {
		t.Fatalf("oversized invoice error = %v, want ErrInvoiceTooLarge", err)
	}
}

func TestReceiveInvoiceDuplicateReturnsSameCase(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 100))

	first := mustReceive(t, m, partsInvoice("INV-1", invoiceLine(1, "PO-1-L1", 50, 1000)))
	second := mustReceive(t, m, partsInvoice("INV-1", invoiceLine(1, "PO-1-L1", 80, 1000)))
	if second.CaseID != first.CaseID {
		t.Fatalf("duplicate invoice case = %q, want %q", second.CaseID, first.CaseID)
	}
	if !second.Duplicate {
		t.Fatal("duplicate invoice not marked duplicate")
	}
	if len(second.Lines) != 1 || second.Lines[0].InvoicedQty != 50 {
		t.Fatalf("duplicate invoice lines = %+v, want original quantity 50", second.Lines)
	}
}

func TestMatchWithinTolerancePasses(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 100))
	mustReceive(t, m, partsInvoice("INV-1", invoiceLine(1, "PO-1-L1", 98, 1020)))

	matchCase := mustMatch(t, m, "INV-1")
	if matchCase.State != impl.CaseStateMatched {
		t.Fatalf("case state = %q, want %q", matchCase.State, impl.CaseStateMatched)
	}
	if len(matchCase.Lines) != 1 || matchCase.Lines[0].State != impl.LineStateMatched {
		t.Fatalf("line results = %+v, want one matched line", matchCase.Lines)
	}
	if matchCase.Lines[0].PriceDeltaBPS != 200 {
		t.Fatalf("price delta = %d bps, want 200", matchCase.Lines[0].PriceDeltaBPS)
	}
	if !matchCase.PaymentCandidate {
		t.Fatal("matched case is not a payment candidate")
	}
}

func TestMatchOverQuantityCreatesException(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 90))
	mustReceive(t, m, partsInvoice("INV-1", invoiceLine(1, "PO-1-L1", 100, 1000)))

	matchCase := mustMatch(t, m, "INV-1")
	if matchCase.State != impl.CaseStateException {
		t.Fatalf("case state = %q, want %q", matchCase.State, impl.CaseStateException)
	}
	if len(matchCase.Exceptions) != 1 {
		t.Fatalf("exceptions = %+v, want one", matchCase.Exceptions)
	}
	if matchCase.Exceptions[0].Kind != impl.ExceptionKindQuantity {
		t.Fatalf("exception kind = %q, want %q", matchCase.Exceptions[0].Kind, impl.ExceptionKindQuantity)
	}
	if matchCase.Exceptions[0].State != impl.ExceptionStateOpen {
		t.Fatalf("exception state = %q, want open", matchCase.Exceptions[0].State)
	}
}

func TestMatchPriceOverToleranceCreatesException(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 100))
	mustReceive(t, m, partsInvoice("INV-1", invoiceLine(1, "PO-1-L1", 100, 1050)))

	matchCase := mustMatch(t, m, "INV-1")
	if matchCase.State != impl.CaseStateException {
		t.Fatalf("case state = %q, want %q", matchCase.State, impl.CaseStateException)
	}
	if len(matchCase.Exceptions) != 1 || matchCase.Exceptions[0].Kind != impl.ExceptionKindPrice {
		t.Fatalf("exceptions = %+v, want one price exception", matchCase.Exceptions)
	}
}

func TestReceiptShortWithinTolerancePasses(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 100))
	mustReceive(t, m, partsInvoice("INV-1", invoiceLine(1, "PO-1-L1", 98, 1000)))

	matchCase := mustMatch(t, m, "INV-1")
	if matchCase.State != impl.CaseStateMatched {
		t.Fatalf("case state = %q, want matched when shortage is inside tolerance", matchCase.State)
	}
	if len(matchCase.Exceptions) != 0 {
		t.Fatalf("exceptions = %+v, want none", matchCase.Exceptions)
	}
}

func TestReceiptShortBeyondToleranceException(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 100))
	mustReceive(t, m, partsInvoice("INV-1", invoiceLine(1, "PO-1-L1", 95, 1000)))

	matchCase := mustMatch(t, m, "INV-1")
	if matchCase.State != impl.CaseStateException {
		t.Fatalf("case state = %q, want exception", matchCase.State)
	}
	if len(matchCase.Exceptions) != 1 || matchCase.Exceptions[0].Kind != impl.ExceptionKindQuantity {
		t.Fatalf("exceptions = %+v, want one quantity exception", matchCase.Exceptions)
	}
}

func TestPartialMatchReleasesPassingLines(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustPOLine(t, m, partsLine("PO-1-L2", 100, 500))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 100))
	mustReceipt(t, m, partsReceipt("RC-2", "PO-1-L2", 90))
	mustReceive(t, m, partsInvoice("INV-1",
		invoiceLine(1, "PO-1-L1", 98, 1000),
		invoiceLine(2, "PO-1-L2", 100, 500),
	))

	matchCase := mustMatch(t, m, "INV-1")
	if matchCase.State != impl.CaseStateException {
		t.Fatalf("case state = %q, want exception", matchCase.State)
	}
	lines, err := m.LineResults(matchCase.CaseID)
	if err != nil {
		t.Fatalf("LineResults failed: %v", err)
	}
	if len(lines) != 2 || lines[0].State != impl.LineStateMatched || lines[1].State != impl.LineStateException {
		t.Fatalf("line results = %+v, want first matched second exception", lines)
	}
	approved, err := m.ApprovePayment(matchCase.CaseID)
	if err != nil {
		t.Fatalf("ApprovePayment failed: %v", err)
	}
	if len(approved.ApprovedLines) != 1 || approved.ApprovedLines[0] != 1 {
		t.Fatalf("approved lines = %v, want [1]", approved.ApprovedLines)
	}
	candidates := m.PaymentCandidates()
	if len(candidates) != 1 || candidates[0] != "INV-1" {
		t.Fatalf("payment candidates = %v, want [INV-1]", candidates)
	}
}

func TestDuplicateMatchReturnsOriginalCase(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustPOLine(t, m, partsLine("PO-1-L2", 100, 500))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 100))
	mustReceipt(t, m, partsReceipt("RC-2", "PO-1-L2", 90))
	mustReceive(t, m, partsInvoice("INV-1",
		invoiceLine(1, "PO-1-L1", 98, 1000),
		invoiceLine(2, "PO-1-L2", 100, 500),
	))

	first := mustMatch(t, m, "INV-1")
	second := mustMatch(t, m, "INV-1")
	if second.CaseID != first.CaseID {
		t.Fatalf("repeated case id = %q, want %q", second.CaseID, first.CaseID)
	}
	if !second.Duplicate {
		t.Fatal("repeated match not marked duplicate")
	}
	if len(second.Lines) != len(first.Lines) || len(second.Exceptions) != len(first.Exceptions) {
		t.Fatalf("repeated match = %+v, want unchanged line and exception counts", second)
	}
}

func TestResolveExceptionAndRematchSameCase(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 90))
	mustReceive(t, m, partsInvoice("INV-1", invoiceLine(1, "PO-1-L1", 100, 1000)))

	matchCase := mustMatch(t, m, "INV-1")
	if len(matchCase.Exceptions) != 1 {
		t.Fatalf("exceptions = %+v, want one", matchCase.Exceptions)
	}
	exceptionID := matchCase.Exceptions[0].ExceptionID
	resolved, err := m.ResolveException(exceptionID, impl.ExceptionResolutionAccept)
	if err != nil {
		t.Fatalf("ResolveException failed: %v", err)
	}
	if resolved.State != impl.ExceptionStateResolved || resolved.Resolution != impl.ExceptionResolutionAccept {
		t.Fatalf("resolved exception = %+v, want resolved accept", resolved)
	}

	if _, err := m.Rematch("INV-1", "CASE-missing"); !errors.Is(err, impl.ErrCaseNotFound) {
		t.Fatalf("rematch wrong case error = %v, want ErrCaseNotFound", err)
	}
	rematched := mustRematch(t, m, "INV-1", matchCase.CaseID)
	if rematched.State != impl.CaseStateMatched {
		t.Fatalf("rematched case state = %q, want matched", rematched.State)
	}
	if len(rematched.Exceptions) != 0 {
		t.Fatalf("rematched exceptions = %+v, want none", rematched.Exceptions)
	}
}

func TestRematchWithOpenExceptionRejected(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 90))
	mustReceive(t, m, partsInvoice("INV-1", invoiceLine(1, "PO-1-L1", 100, 1000)))

	matchCase := mustMatch(t, m, "INV-1")
	if _, err := m.Rematch("INV-1", matchCase.CaseID); !errors.Is(err, impl.ErrExceptionOpen) {
		t.Fatalf("rematch open exception error = %v, want ErrExceptionOpen", err)
	}
}

func TestApprovePaymentWithoutPayableLine(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 90))
	mustReceive(t, m, partsInvoice("INV-1", invoiceLine(1, "PO-1-L1", 100, 1000)))

	matchCase := mustMatch(t, m, "INV-1")
	if _, err := m.ApprovePayment(matchCase.CaseID); !errors.Is(err, impl.ErrNoPayableLines) {
		t.Fatalf("approve exception-only case error = %v, want ErrNoPayableLines", err)
	}
	if candidates := m.PaymentCandidates(); len(candidates) != 0 {
		t.Fatalf("payment candidates = %v, want empty", candidates)
	}
}

func TestSnapshotRestoreKeepsCasesAndCandidates(t *testing.T) {
	m := newMatcher(10)
	mustPOLine(t, m, partsLine("PO-1-L1", 100, 1000))
	mustPOLine(t, m, partsLine("PO-1-L2", 100, 500))
	mustReceipt(t, m, partsReceipt("RC-1", "PO-1-L1", 100))
	mustReceipt(t, m, partsReceipt("RC-2", "PO-1-L2", 90))
	mustReceive(t, m, partsInvoice("INV-1",
		invoiceLine(1, "PO-1-L1", 98, 1000),
		invoiceLine(2, "PO-1-L2", 100, 500),
	))
	matchCase := mustMatch(t, m, "INV-1")
	if _, err := m.ApprovePayment(matchCase.CaseID); err != nil {
		t.Fatalf("ApprovePayment failed: %v", err)
	}

	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMatcher(10)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	got, ok := restored.CaseFor("INV-1")
	if !ok || got.CaseID != matchCase.CaseID {
		t.Fatalf("restored case = %+v ok=%v, want %q", got, ok, matchCase.CaseID)
	}
	if got.State != impl.CaseStateException || len(got.Lines) != 2 || len(got.Exceptions) != 1 {
		t.Fatalf("restored case = %+v, want exception with two lines and one exception", got)
	}
	if len(got.ApprovedLines) != 1 || got.ApprovedLines[0] != 1 {
		t.Fatalf("restored approved lines = %v, want [1]", got.ApprovedLines)
	}
	duplicate := mustReceive(t, restored, partsInvoice("INV-1", invoiceLine(1, "PO-1-L1", 10, 1000)))
	if duplicate.CaseID != matchCase.CaseID || !duplicate.Duplicate {
		t.Fatalf("duplicate after restore = %+v, want original case marked duplicate", duplicate)
	}
	if err := restored.Restore([]byte(`{"cases":[`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.CaseFor("INV-1"); !ok {
		t.Fatal("case lost after rejected restore")
	}
}

func mustRematch(t *testing.T, m *impl.ProcureThreeWayMatch, invoiceKey, caseID string) impl.MatchCase {
	t.Helper()
	matchCase, err := m.Rematch(invoiceKey, caseID)
	if err != nil {
		t.Fatalf("Rematch(%q, %q) failed: %v", invoiceKey, caseID, err)
	}
	return matchCase
}
