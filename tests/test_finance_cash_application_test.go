package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-finance-04"
)

func registerReceipt(t *testing.T, f *impl.FinanceCashApplication, id, customer string, amount int64) impl.Receipt {
	t.Helper()
	r, err := f.RegisterReceipt(id, customer, "CNY", amount)
	if err != nil {
		t.Fatalf("register receipt %s: %v", id, err)
	}
	return r
}

func registerInvoice(t *testing.T, f *impl.FinanceCashApplication, id, customer string, amount int64) impl.Invoice {
	t.Helper()
	inv, err := f.RegisterInvoice(id, customer, "CNY", amount)
	if err != nil {
		t.Fatalf("register invoice %s: %v", id, err)
	}
	return inv
}

func TestRegisterReceiptInitialState(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	r := registerReceipt(t, f, "r-1", "c-1", 1000)
	if r.ID != "r-1" || r.CustomerID != "c-1" || r.Currency != "CNY" {
		t.Fatalf("unexpected receipt fields: %+v", r)
	}
	if r.State != impl.ReceiptStateReceived || r.Amount != 1000 || r.Applied != 0 || r.Remaining != 1000 {
		t.Fatalf("unexpected initial receipt: %+v", r)
	}
	if _, err := f.RegisterReceipt("r-1", "c-1", "CNY", 500); !errors.Is(err, impl.ErrDuplicateReceipt) {
		t.Fatalf("duplicate receipt: got %v, want ErrDuplicateReceipt", err)
	}
	if _, err := f.RegisterReceipt("r-2", "c-1", "CNY", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero amount: got %v, want ErrInvalidAmount", err)
	}
}

func TestApplyPartialPayment(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 1000)
	inv := registerInvoice(t, f, "inv-1", "c-1", 600)
	if inv.State != impl.InvoiceStateOpen || inv.Version != 1 {
		t.Fatalf("unexpected initial invoice: %+v", inv)
	}
	alloc, err := f.Apply("r-1", "inv-1", 600, "2026-01")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if alloc.Amount != 600 || alloc.Version != 1 || alloc.Period != "2026-01" || alloc.ReceiptID != "r-1" || alloc.InvoiceID != "inv-1" {
		t.Fatalf("unexpected allocation: %+v", alloc)
	}
	r, _ := f.Receipt("r-1")
	if r.Applied != 600 || r.Remaining != 400 || r.State != impl.ReceiptStatePartial {
		t.Fatalf("unexpected receipt after apply: %+v", r)
	}
	got, _ := f.Invoice("inv-1")
	if got.Paid != 600 || got.Version != 2 || got.State != impl.InvoiceStatePaid {
		t.Fatalf("unexpected invoice after apply: %+v", got)
	}
}

func TestApplyBeyondReceiptRemainingRejected(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 1000)
	registerInvoice(t, f, "inv-1", "c-1", 600)
	registerInvoice(t, f, "inv-2", "c-1", 500)
	if _, err := f.Apply("r-1", "inv-1", 600, "2026-01"); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if _, err := f.Apply("r-1", "inv-2", 500, "2026-01"); !errors.Is(err, impl.ErrReceiptExhausted) {
		t.Fatalf("overdraw receipt: got %v, want ErrReceiptExhausted", err)
	}
	if len(f.Allocations("r-1")) != 1 {
		t.Fatalf("allocations = %d, want 1", len(f.Allocations("r-1")))
	}
	inv, _ := f.Invoice("inv-2")
	if inv.Paid != 0 {
		t.Fatalf("rejected invoice paid = %d, want 0", inv.Paid)
	}
	r, _ := f.Receipt("r-1")
	if r.Remaining != 400 {
		t.Fatalf("receipt remaining = %d, want 400", r.Remaining)
	}
}

func TestApplyAcrossCustomersRejected(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 1000)
	registerInvoice(t, f, "inv-2", "c-2", 400)
	if _, err := f.Apply("r-1", "inv-2", 400, "2026-01"); !errors.Is(err, impl.ErrCustomerMismatch) {
		t.Fatalf("cross customer apply: got %v, want ErrCustomerMismatch", err)
	}
	if len(f.Allocations("r-1")) != 0 {
		t.Fatalf("rejected apply must not create an allocation")
	}
}

func TestApplyBeyondInvoiceOutstandingRejected(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 1000)
	registerInvoice(t, f, "inv-1", "c-1", 100)
	if _, err := f.Apply("r-1", "inv-1", 200, "2026-01"); !errors.Is(err, impl.ErrInvoiceOverpaid) {
		t.Fatalf("overpay invoice: got %v, want ErrInvoiceOverpaid", err)
	}
	if _, err := f.Apply("r-1", "inv-1", 100, "2026-01"); err != nil {
		t.Fatalf("pay exact outstanding: %v", err)
	}
	if _, err := f.Apply("r-1", "inv-1", 1, "2026-01"); !errors.Is(err, impl.ErrInvoicePaid) {
		t.Fatalf("apply to paid invoice: got %v, want ErrInvoicePaid", err)
	}
	inv, _ := f.Invoice("inv-1")
	if inv.Paid != 100 || inv.Version != 2 {
		t.Fatalf("unexpected invoice: %+v", inv)
	}
}

func TestSuggestMatchDoesNotReserve(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 1000)
	registerInvoice(t, f, "inv-a", "c-1", 600)
	registerInvoice(t, f, "inv-b", "c-1", 300)
	suggestions, err := f.SuggestMatch("r-1", []string{"inv-b", "inv-a"})
	if err != nil {
		t.Fatalf("suggest match: %v", err)
	}
	if len(suggestions) != 2 {
		t.Fatalf("suggestions = %d, want 2", len(suggestions))
	}
	amounts := map[string]int64{}
	for _, s := range suggestions {
		if s.ReceiptID != "r-1" {
			t.Fatalf("suggestion receipt = %q, want r-1", s.ReceiptID)
		}
		amounts[s.InvoiceID] = s.Amount
	}
	if amounts["inv-a"] != 600 || amounts["inv-b"] != 300 {
		t.Fatalf("suggestion amounts = %+v", amounts)
	}
	inv, _ := f.Invoice("inv-a")
	if inv.Paid != 0 || inv.Version != 1 {
		t.Fatalf("suggestion must not change invoice: %+v", inv)
	}
	r, _ := f.Receipt("r-1")
	if r.Remaining != 1000 {
		t.Fatalf("suggestion must not reserve cash: remaining=%d", r.Remaining)
	}
	if len(f.Allocations("r-1")) != 0 {
		t.Fatalf("suggestion must not create allocations")
	}
}

func TestCreditTracksUnappliedCash(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 1000)
	registerInvoice(t, f, "inv-a", "c-1", 600)
	registerInvoice(t, f, "inv-b", "c-1", 300)
	if _, err := f.Apply("r-1", "inv-a", 600, "2026-01"); err != nil {
		t.Fatalf("apply a: %v", err)
	}
	if _, err := f.Apply("r-1", "inv-b", 300, "2026-01"); err != nil {
		t.Fatalf("apply b: %v", err)
	}
	credit := f.Credit("c-1", "CNY")
	if credit.Available != 100 || credit.Used != 900 || credit.Refunded != 0 {
		t.Fatalf("unexpected credit: %+v", credit)
	}
	r, _ := f.Receipt("r-1")
	if r.Remaining != 100 {
		t.Fatalf("receipt remaining = %d, want 100", r.Remaining)
	}
}

func TestApplyCreditUsesCustomerPool(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 500)
	registerInvoice(t, f, "inv-1", "c-1", 300)
	alloc, err := f.ApplyCredit("c-1", "CNY", "inv-1", 300, "2026-01")
	if err != nil {
		t.Fatalf("apply credit: %v", err)
	}
	if alloc.ReceiptID != "r-1" || alloc.Amount != 300 {
		t.Fatalf("unexpected credit allocation: %+v", alloc)
	}
	inv, _ := f.Invoice("inv-1")
	if inv.Paid != 300 || inv.State != impl.InvoiceStatePaid {
		t.Fatalf("unexpected invoice: %+v", inv)
	}
	r, _ := f.Receipt("r-1")
	if r.Remaining != 200 {
		t.Fatalf("receipt remaining = %d, want 200", r.Remaining)
	}
	credit := f.Credit("c-1", "CNY")
	if credit.Available != 200 || credit.Used != 300 {
		t.Fatalf("unexpected credit: %+v", credit)
	}
}

func TestApplyCreditAcrossCustomersRejected(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 500)
	registerInvoice(t, f, "inv-2", "c-2", 300)
	if _, err := f.ApplyCredit("c-1", "CNY", "inv-2", 300, "2026-01"); !errors.Is(err, impl.ErrCustomerMismatch) {
		t.Fatalf("cross customer credit: got %v, want ErrCustomerMismatch", err)
	}
	inv, _ := f.Invoice("inv-2")
	if inv.Paid != 0 {
		t.Fatalf("rejected invoice paid = %d, want 0", inv.Paid)
	}
}

func TestReverseAllocationRestoresInvoiceBalance(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 1000)
	registerInvoice(t, f, "inv-1", "c-1", 600)
	alloc, err := f.Apply("r-1", "inv-1", 600, "2026-01")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	reversal, err := f.ReverseAllocation(alloc.ID, "customer refund")
	if err != nil {
		t.Fatalf("reverse: %v", err)
	}
	if reversal.Amount != -600 || reversal.ReversalOf != alloc.ID {
		t.Fatalf("unexpected reversal: %+v", reversal)
	}
	entries := f.Allocations("r-1")
	if len(entries) != 2 {
		t.Fatalf("allocations = %d, want 2", len(entries))
	}
	if !entries[0].Reversed {
		t.Fatalf("original allocation must be marked reversed")
	}
	inv, _ := f.Invoice("inv-1")
	if inv.Paid != 0 || inv.Version != 3 || inv.State != impl.InvoiceStateOpen {
		t.Fatalf("unexpected invoice after reversal: %+v", inv)
	}
	r, _ := f.Receipt("r-1")
	if r.Applied != 0 || r.Remaining != 1000 || r.State != impl.ReceiptStateReceived {
		t.Fatalf("unexpected receipt after reversal: %+v", r)
	}
	credit := f.Credit("c-1", "CNY")
	if credit.Available != 1000 {
		t.Fatalf("credit available = %d, want 1000", credit.Available)
	}
}

func TestReverseTwiceRejected(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 500)
	registerInvoice(t, f, "inv-1", "c-1", 500)
	alloc, err := f.Apply("r-1", "inv-1", 500, "2026-01")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, err := f.ReverseAllocation(alloc.ID, "first"); err != nil {
		t.Fatalf("first reversal: %v", err)
	}
	if _, err := f.ReverseAllocation(alloc.ID, "second"); !errors.Is(err, impl.ErrAllocationAlreadyReversed) {
		t.Fatalf("second reversal: got %v, want ErrAllocationAlreadyReversed", err)
	}
}

func TestBounceReversesAllAllocations(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 1000)
	registerInvoice(t, f, "inv-a", "c-1", 600)
	registerInvoice(t, f, "inv-b", "c-1", 300)
	if _, err := f.Apply("r-1", "inv-a", 600, "2026-01"); err != nil {
		t.Fatalf("apply a: %v", err)
	}
	if _, err := f.Apply("r-1", "inv-b", 300, "2026-01"); err != nil {
		t.Fatalf("apply b: %v", err)
	}
	bounced, err := f.BounceReceipt("r-1")
	if err != nil {
		t.Fatalf("bounce: %v", err)
	}
	if bounced.State != impl.ReceiptStateBounced || bounced.Applied != 0 || bounced.Remaining != 0 || bounced.Refunded != 100 {
		t.Fatalf("unexpected bounced receipt: %+v", bounced)
	}
	invA, _ := f.Invoice("inv-a")
	invB, _ := f.Invoice("inv-b")
	if invA.Paid != 0 || invA.State != impl.InvoiceStateOpen || invB.Paid != 0 || invB.State != impl.InvoiceStateOpen {
		t.Fatalf("invoice balances not restored: a=%+v b=%+v", invA, invB)
	}
	entries := f.Allocations("r-1")
	if len(entries) != 4 {
		t.Fatalf("allocations after bounce = %d, want 4", len(entries))
	}
	reversed := 0
	for _, entry := range entries {
		if entry.Reversed {
			reversed++
		}
	}
	if reversed != 2 {
		t.Fatalf("reversed allocations = %d, want 2", reversed)
	}
	credit := f.Credit("c-1", "CNY")
	if credit.Available != 0 || credit.Used != 0 || credit.Refunded != 100 {
		t.Fatalf("unexpected credit after bounce: %+v", credit)
	}
}

func TestBounceTwiceRejected(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 100)
	if _, err := f.BounceReceipt("r-1"); err != nil {
		t.Fatalf("first bounce: %v", err)
	}
	if _, err := f.BounceReceipt("r-1"); !errors.Is(err, impl.ErrReceiptAlreadyBounced) {
		t.Fatalf("second bounce: got %v, want ErrReceiptAlreadyBounced", err)
	}
}

func TestClosedPeriodRoutesToAdjustmentPeriod(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 300)
	registerInvoice(t, f, "inv-1", "c-1", 300)
	if err := f.ClosePeriod("2026-02"); err != nil {
		t.Fatalf("close period: %v", err)
	}
	alloc, err := f.Apply("r-1", "inv-1", 300, "2026-02")
	if err != nil {
		t.Fatalf("apply in closed period: %v", err)
	}
	if alloc.Period != "2026-02-ADJ" {
		t.Fatalf("closed period allocation period = %q, want 2026-02-ADJ", alloc.Period)
	}
	inv, _ := f.Invoice("inv-1")
	if inv.Paid != 300 {
		t.Fatalf("invoice paid = %d, want 300", inv.Paid)
	}
	registerReceipt(t, f, "r-2", "c-1", 100)
	registerInvoice(t, f, "inv-2", "c-1", 100)
	openAlloc, err := f.Apply("r-2", "inv-2", 100, "2026-03")
	if err != nil {
		t.Fatalf("apply in open period: %v", err)
	}
	if openAlloc.Period != "2026-03" {
		t.Fatalf("open period allocation period = %q, want 2026-03", openAlloc.Period)
	}
}

func TestExportAllocationsByCustomer(t *testing.T) {
	f := impl.NewFinanceCashApplication()
	registerReceipt(t, f, "r-1", "c-1", 1000)
	registerInvoice(t, f, "inv-1", "c-1", 600)
	alloc, err := f.Apply("r-1", "inv-1", 600, "2026-01")
	if err != nil {
		t.Fatalf("apply c1: %v", err)
	}
	if _, err := f.ReverseAllocation(alloc.ID, "correction"); err != nil {
		t.Fatalf("reverse c1: %v", err)
	}
	registerReceipt(t, f, "r-2", "c-2", 500)
	registerInvoice(t, f, "inv-2", "c-2", 400)
	if _, err := f.Apply("r-2", "inv-2", 400, "2026-01"); err != nil {
		t.Fatalf("apply c2: %v", err)
	}
	c1 := f.ExportAllocations("c-1")
	if len(c1) != 2 {
		t.Fatalf("c-1 allocations = %d, want 2 including reversal", len(c1))
	}
	for _, entry := range c1 {
		if entry.CustomerID != "c-1" {
			t.Fatalf("export leaked customer %q", entry.CustomerID)
		}
	}
	c2 := f.ExportAllocations("c-2")
	if len(c2) != 1 || c2[0].CustomerID != "c-2" {
		t.Fatalf("unexpected c-2 export: %+v", c2)
	}
	if len(f.ExportAllocations("c-3")) != 0 {
		t.Fatalf("unknown customer must export nothing")
	}
}
