package task

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch55-go-app-procure-01"
)

type procureLineSpec struct {
	id   string
	item string
	qty  int
}

func setupApprovedRequisition(t *testing.T, c *impl.ProcureRequisitionConverter, reqID string, specs ...procureLineSpec) {
	t.Helper()
	if _, err := c.CreateRequisition(reqID); err != nil {
		t.Fatalf("CreateRequisition(%q) error = %v", reqID, err)
	}
	for _, spec := range specs {
		if err := c.AddLine(reqID, spec.id, spec.item, spec.qty); err != nil {
			t.Fatalf("AddLine(%q, %q) error = %v", reqID, spec.id, err)
		}
	}
	if err := c.Submit(reqID); err != nil {
		t.Fatalf("Submit(%q) error = %v", reqID, err)
	}
	if err := c.Approve(reqID); err != nil {
		t.Fatalf("Approve(%q) error = %v", reqID, err)
	}
}

func procureKey(t *testing.T, c *impl.ProcureRequisitionConverter, reqID string, lines []impl.LineQty) string {
	t.Helper()
	key, err := c.ConversionKey(reqID, lines)
	if err != nil {
		t.Fatalf("ConversionKey() error = %v", err)
	}
	if key == "" {
		t.Fatal("ConversionKey() returned an empty key")
	}
	return key
}

func mustRemaining(t *testing.T, c *impl.ProcureRequisitionConverter, reqID, lineID string) int {
	t.Helper()
	remaining, err := c.Remaining(reqID, lineID)
	if err != nil {
		t.Fatalf("Remaining(%q, %q) error = %v", reqID, lineID, err)
	}
	return remaining
}

func TestApprovedTenConvertFourLeavesSix(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-1", procureLineSpec{"L1", "widget", 10})

	lines := []impl.LineQty{{LineID: "L1", Qty: 4}}
	order, err := c.Convert("REQ-1", "SUP-A", procureKey(t, c, "REQ-1", lines), lines)
	if err != nil {
		t.Fatalf("Convert() error = %v", err)
	}
	if order.Supplier != "SUP-A" {
		t.Errorf("order supplier = %q, want SUP-A", order.Supplier)
	}
	if len(order.Lines) != 1 || order.Lines[0].Qty != 4 {
		t.Fatalf("order lines = %+v, want one line of quantity 4", order.Lines)
	}
	if got := mustRemaining(t, c, "REQ-1", "L1"); got != 6 {
		t.Errorf("Remaining() = %d, want 6", got)
	}
	req, err := c.Requisition("REQ-1")
	if err != nil {
		t.Fatalf("Requisition() error = %v", err)
	}
	if req.Status != impl.ReqPartiallyConverted {
		t.Errorf("requisition status = %q, want %q", req.Status, impl.ReqPartiallyConverted)
	}
}

func TestPartialConversionsCompleteLine(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-2", procureLineSpec{"L1", "widget", 10})

	first := []impl.LineQty{{LineID: "L1", Qty: 4}}
	order1, err := c.Convert("REQ-2", "SUP-A", procureKey(t, c, "REQ-2", first), first)
	if err != nil {
		t.Fatalf("first Convert() error = %v", err)
	}
	second := []impl.LineQty{{LineID: "L1", Qty: 6}}
	order2, err := c.Convert("REQ-2", "SUP-B", procureKey(t, c, "REQ-2", second), second)
	if err != nil {
		t.Fatalf("second Convert() error = %v", err)
	}
	if order1.ID == order2.ID {
		t.Errorf("partial conversions reused order ID %q", order1.ID)
	}
	if got := mustRemaining(t, c, "REQ-2", "L1"); got != 0 {
		t.Errorf("Remaining() = %d, want 0", got)
	}
	state, err := c.LineState("REQ-2", "L1")
	if err != nil {
		t.Fatalf("LineState() error = %v", err)
	}
	if state != impl.LineConverted {
		t.Errorf("line state = %q, want %q", state, impl.LineConverted)
	}
	req, err := c.Requisition("REQ-2")
	if err != nil {
		t.Fatalf("Requisition() error = %v", err)
	}
	if req.Status != impl.ReqConverted {
		t.Errorf("requisition status = %q, want %q", req.Status, impl.ReqConverted)
	}
}

func TestIdempotentConversionKeyReturnsSameOrder(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-3", procureLineSpec{"L1", "widget", 10})

	lines := []impl.LineQty{{LineID: "L1", Qty: 4}}
	key := procureKey(t, c, "REQ-3", lines)
	first, err := c.Convert("REQ-3", "SUP-A", key, lines)
	if err != nil {
		t.Fatalf("first Convert() error = %v", err)
	}
	second, err := c.Convert("REQ-3", "SUP-A", key, lines)
	if err != nil {
		t.Fatalf("retried Convert() error = %v", err)
	}
	if first.ID != second.ID {
		t.Errorf("retried order ID = %q, want %q", second.ID, first.ID)
	}
	if got := mustRemaining(t, c, "REQ-3", "L1"); got != 6 {
		t.Errorf("Remaining() after retry = %d, want 6", got)
	}
	if got := len(c.ConversionRecords("REQ-3")); got != 1 {
		t.Errorf("conversion records = %d, want 1", got)
	}
}

func TestConversionKeyMismatchRejected(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-4", procureLineSpec{"L1", "widget", 10})

	four := []impl.LineQty{{LineID: "L1", Qty: 4}}
	six := []impl.LineQty{{LineID: "L1", Qty: 6}}
	key := procureKey(t, c, "REQ-4", four)
	if _, err := c.Convert("REQ-4", "SUP-A", key, six); !errors.Is(err, impl.ErrConversionKeyMismatch) {
		t.Fatalf("Convert() with mismatched key error = %v, want ErrConversionKeyMismatch", err)
	}
	if got := mustRemaining(t, c, "REQ-4", "L1"); got != 10 {
		t.Errorf("Remaining() = %d, want 10", got)
	}
	if got := len(c.ConversionRecords("REQ-4")); got != 0 {
		t.Errorf("conversion records = %d, want 0", got)
	}
}

func TestOverConversionRejected(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-5", procureLineSpec{"L1", "widget", 10})

	four := []impl.LineQty{{LineID: "L1", Qty: 4}}
	if _, err := c.Convert("REQ-5", "SUP-A", procureKey(t, c, "REQ-5", four), four); err != nil {
		t.Fatalf("setup Convert() error = %v", err)
	}
	over := []impl.LineQty{{LineID: "L1", Qty: 7}}
	if _, err := c.Convert("REQ-5", "SUP-B", procureKey(t, c, "REQ-5", over), over); !errors.Is(err, impl.ErrOverConvert) {
		t.Fatalf("Convert() error = %v, want ErrOverConvert", err)
	}
	if got := mustRemaining(t, c, "REQ-5", "L1"); got != 6 {
		t.Errorf("Remaining() = %d, want 6", got)
	}
	state, err := c.LineState("REQ-5", "L1")
	if err != nil {
		t.Fatalf("LineState() error = %v", err)
	}
	if state != impl.LinePartiallyConverted {
		t.Errorf("line state = %q, want %q", state, impl.LinePartiallyConverted)
	}
}

func TestUnapprovedRequisitionCannotConvert(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	if _, err := c.CreateRequisition("REQ-6"); err != nil {
		t.Fatalf("CreateRequisition() error = %v", err)
	}
	if err := c.AddLine("REQ-6", "L1", "widget", 10); err != nil {
		t.Fatalf("AddLine() error = %v", err)
	}
	if err := c.Submit("REQ-6"); err != nil {
		t.Fatalf("Submit() error = %v", err)
	}

	lines := []impl.LineQty{{LineID: "L1", Qty: 3}}
	if _, err := c.Convert("REQ-6", "SUP-A", procureKey(t, c, "REQ-6", lines), lines); !errors.Is(err, impl.ErrNotApproved) {
		t.Fatalf("Convert() error = %v, want ErrNotApproved", err)
	}
	if got := mustRemaining(t, c, "REQ-6", "L1"); got != 10 {
		t.Errorf("Remaining() = %d, want 10", got)
	}
}

func TestClosedLineCannotConvert(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-7", procureLineSpec{"L1", "widget", 10})

	all := []impl.LineQty{{LineID: "L1", Qty: 10}}
	if _, err := c.Convert("REQ-7", "SUP-A", procureKey(t, c, "REQ-7", all), all); err != nil {
		t.Fatalf("setup Convert() error = %v", err)
	}
	if err := c.CloseLine("REQ-7", "L1"); err != nil {
		t.Fatalf("CloseLine() error = %v", err)
	}
	one := []impl.LineQty{{LineID: "L1", Qty: 1}}
	if _, err := c.Convert("REQ-7", "SUP-B", procureKey(t, c, "REQ-7", one), one); !errors.Is(err, impl.ErrLineIsClosed) {
		t.Fatalf("Convert() on closed line error = %v, want ErrLineIsClosed", err)
	}
	state, err := c.LineState("REQ-7", "L1")
	if err != nil {
		t.Fatalf("LineState() error = %v", err)
	}
	if state != impl.LineClosed {
		t.Errorf("line state = %q, want %q", state, impl.LineClosed)
	}
}

func TestDuplicateLineInConversionRejected(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-8", procureLineSpec{"L1", "widget", 10})

	lines := []impl.LineQty{{LineID: "L1", Qty: 2}, {LineID: "L1", Qty: 3}}
	if _, err := c.Convert("REQ-8", "SUP-A", procureKey(t, c, "REQ-8", lines), lines); !errors.Is(err, impl.ErrDuplicateLine) {
		t.Fatalf("Convert() error = %v, want ErrDuplicateLine", err)
	}
	if got := mustRemaining(t, c, "REQ-8", "L1"); got != 10 {
		t.Errorf("Remaining() = %d, want 10", got)
	}
}

func TestConversionLineLimitRejected(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	specs := make([]procureLineSpec, 0, 201)
	for i := 0; i < 201; i++ {
		specs = append(specs, procureLineSpec{fmt.Sprintf("L%03d", i), "widget", 1})
	}
	setupApprovedRequisition(t, c, "REQ-9", specs...)

	lines := make([]impl.LineQty, 0, 201)
	for i := 0; i < 201; i++ {
		lines = append(lines, impl.LineQty{LineID: fmt.Sprintf("L%03d", i), Qty: 1})
	}
	if _, err := c.Convert("REQ-9", "SUP-A", procureKey(t, c, "REQ-9", lines), lines); !errors.Is(err, impl.ErrTooManyLines) {
		t.Fatalf("Convert() error = %v, want ErrTooManyLines", err)
	}
}

func TestEmptySupplierRejected(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-10", procureLineSpec{"L1", "widget", 10})

	lines := []impl.LineQty{{LineID: "L1", Qty: 2}}
	if _, err := c.Convert("REQ-10", "   ", procureKey(t, c, "REQ-10", lines), lines); !errors.Is(err, impl.ErrSupplierRequired) {
		t.Fatalf("Convert() error = %v, want ErrSupplierRequired", err)
	}
	if got := mustRemaining(t, c, "REQ-10", "L1"); got != 10 {
		t.Errorf("Remaining() = %d, want 10", got)
	}
}

func TestLowerApprovedQuantityKeepsConvertedAmount(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-11", procureLineSpec{"L1", "widget", 10})

	first := []impl.LineQty{{LineID: "L1", Qty: 4}}
	if _, err := c.Convert("REQ-11", "SUP-A", procureKey(t, c, "REQ-11", first), first); err != nil {
		t.Fatalf("Convert() error = %v", err)
	}
	if err := c.SetApprovedQty("REQ-11", "L1", 8); err != nil {
		t.Fatalf("SetApprovedQty() error = %v", err)
	}
	if got := mustRemaining(t, c, "REQ-11", "L1"); got != 4 {
		t.Errorf("Remaining() after lowering = %d, want 4", got)
	}
	rest := []impl.LineQty{{LineID: "L1", Qty: 4}}
	if _, err := c.Convert("REQ-11", "SUP-B", procureKey(t, c, "REQ-11", rest), rest); err != nil {
		t.Fatalf("Convert() after lowering error = %v", err)
	}
	if got := mustRemaining(t, c, "REQ-11", "L1"); got != 0 {
		t.Errorf("Remaining() after final conversion = %d, want 0", got)
	}
}

func TestConversionKeyIsDeterministic(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-12",
		procureLineSpec{"L1", "widget", 10},
		procureLineSpec{"L2", "gadget", 10},
	)
	first := []impl.LineQty{{LineID: "L1", Qty: 2}, {LineID: "L2", Qty: 3}}
	again := []impl.LineQty{{LineID: "L1", Qty: 2}, {LineID: "L2", Qty: 3}}
	changed := []impl.LineQty{{LineID: "L1", Qty: 2}, {LineID: "L2", Qty: 4}}

	keyA := procureKey(t, c, "REQ-12", first)
	keyB := procureKey(t, c, "REQ-12", again)
	keyC := procureKey(t, c, "REQ-12", changed)
	if keyA != keyB {
		t.Errorf("same payload produced %q and %q", keyA, keyB)
	}
	if keyA == keyC {
		t.Errorf("different quantities produced the same key %q", keyA)
	}
}

func TestSnapshotRestoreKeepsRemainingAndIdempotency(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-13", procureLineSpec{"L1", "widget", 10})

	lines := []impl.LineQty{{LineID: "L1", Qty: 4}}
	key := procureKey(t, c, "REQ-13", lines)
	order, err := c.Convert("REQ-13", "SUP-A", key, lines)
	if err != nil {
		t.Fatalf("Convert() error = %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}

	restored := impl.NewProcureRequisitionConverter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore() error = %v", err)
	}
	if got := mustRemaining(t, restored, "REQ-13", "L1"); got != 6 {
		t.Errorf("Remaining() after restore = %d, want 6", got)
	}
	if got := len(restored.ConversionRecords("REQ-13")); got != 1 {
		t.Errorf("conversion records after restore = %d, want 1", got)
	}
	retried, err := restored.Convert("REQ-13", "SUP-A", key, lines)
	if err != nil {
		t.Fatalf("retried Convert() after restore error = %v", err)
	}
	if retried.ID != order.ID {
		t.Errorf("retried order ID = %q, want %q", retried.ID, order.ID)
	}
	if got := mustRemaining(t, restored, "REQ-13", "L1"); got != 6 {
		t.Errorf("Remaining() after idempotent retry = %d, want 6", got)
	}
}

func TestConversionRecordsListAllOrders(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-14", procureLineSpec{"L1", "widget", 10})

	first := []impl.LineQty{{LineID: "L1", Qty: 4}}
	order1, err := c.Convert("REQ-14", "SUP-A", procureKey(t, c, "REQ-14", first), first)
	if err != nil {
		t.Fatalf("first Convert() error = %v", err)
	}
	second := []impl.LineQty{{LineID: "L1", Qty: 6}}
	order2, err := c.Convert("REQ-14", "SUP-B", procureKey(t, c, "REQ-14", second), second)
	if err != nil {
		t.Fatalf("second Convert() error = %v", err)
	}
	records := c.ConversionRecords("REQ-14")
	if len(records) != 2 {
		t.Fatalf("conversion records = %d, want 2", len(records))
	}
	if records[0].Supplier != "SUP-A" || records[1].Supplier != "SUP-B" {
		t.Errorf("record suppliers = %q, %q, want SUP-A, SUP-B", records[0].Supplier, records[1].Supplier)
	}
	if records[0].OrderID != order1.ID || records[1].OrderID != order2.ID {
		t.Errorf("record order IDs = %q, %q, want %q, %q", records[0].OrderID, records[1].OrderID, order1.ID, order2.ID)
	}
	if records[0].Lines[0].Qty != 4 || records[1].Lines[0].Qty != 6 {
		t.Errorf("record quantities = %+v, %+v", records[0].Lines, records[1].Lines)
	}
}

func TestUnknownLineRejected(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-15", procureLineSpec{"L1", "widget", 10})

	if _, err := c.Remaining("REQ-15", "L-404"); !errors.Is(err, impl.ErrLineNotFound) {
		t.Fatalf("Remaining() error = %v, want ErrLineNotFound", err)
	}
	lines := []impl.LineQty{{LineID: "L-404", Qty: 1}}
	if _, err := c.Convert("REQ-15", "SUP-A", procureKey(t, c, "REQ-15", lines), lines); !errors.Is(err, impl.ErrLineNotFound) {
		t.Fatalf("Convert() error = %v, want ErrLineNotFound", err)
	}
}
