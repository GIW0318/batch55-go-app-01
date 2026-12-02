package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-finance-08"
)

var claimBase = time.Date(2026, 7, 6, 9, 30, 0, 0, time.UTC)

func newClaims(t *testing.T) *impl.FinanceExpenseClaim {
	t.Helper()
	return impl.NewFinanceExpenseClaim(impl.ClaimConfig{
		DefaultLimitCents: 100000,
		CategoryLimits: map[string]int64{
			"travel": 100000,
			"meal":   50000,
		},
	})
}

func mustClaim(t *testing.T, f *impl.FinanceExpenseClaim, claimID, employeeID, period string) impl.ExpenseClaim {
	t.Helper()
	claim, err := f.CreateClaim(claimID, employeeID, period)
	if err != nil {
		t.Fatalf("CreateClaim(%q) error: %v", claimID, err)
	}
	return claim
}

func mustLine(t *testing.T, f *impl.FinanceExpenseClaim, claimID, lineID, category string, amountCents int64, invoiceNo, invoiceKind string) impl.ExpenseLine {
	t.Helper()
	line, err := f.AddLine(claimID, lineID, category, amountCents, invoiceNo, invoiceKind)
	if err != nil {
		t.Fatalf("AddLine(%q, %q) error: %v", claimID, lineID, err)
	}
	return line
}

func mustSubmit(t *testing.T, f *impl.FinanceExpenseClaim, claimID string) impl.ExpenseClaim {
	t.Helper()
	claim, err := f.Submit(claimID)
	if err != nil {
		t.Fatalf("Submit(%q) error: %v", claimID, err)
	}
	return claim
}

func mustDepartmentApprove(t *testing.T, f *impl.FinanceExpenseClaim, claimID, approver string) impl.ExpenseClaim {
	t.Helper()
	claim, err := f.DepartmentApprove(claimID, approver)
	if err != nil {
		t.Fatalf("DepartmentApprove(%q) error: %v", claimID, err)
	}
	return claim
}

func mustFinanceReview(t *testing.T, f *impl.FinanceExpenseClaim, claimID, reviewer string) impl.ReviewResult {
	t.Helper()
	result, err := f.FinanceReview(claimID, reviewer)
	if err != nil {
		t.Fatalf("FinanceReview(%q) error: %v", claimID, err)
	}
	return result
}

func lineByID(lines []impl.ExpenseLine, lineID string) (impl.ExpenseLine, bool) {
	for _, line := range lines {
		if line.LineID == lineID {
			return line, true
		}
	}
	return impl.ExpenseLine{}, false
}

func TestCreateClaimStartsDraftAndRejectsDuplicate(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	claim := mustClaim(t, f, "claim-1", "emp-7", "2026-07")
	if claim.State != impl.ClaimStateDraft {
		t.Fatalf("new claim state = %q, want %q", claim.State, impl.ClaimStateDraft)
	}
	if claim.TotalCents != 0 {
		t.Fatalf("new claim total = %d, want 0", claim.TotalCents)
	}
	if _, err := f.CreateClaim("claim-1", "emp-7", "2026-07"); !errors.Is(err, impl.ErrDuplicateClaim) {
		t.Fatalf("duplicate CreateClaim error = %v, want %v", err, impl.ErrDuplicateClaim)
	}
	if _, err := f.CreateClaim("claim-2", "", "2026-07"); !errors.Is(err, impl.ErrInvalidEmployeeID) {
		t.Fatalf("CreateClaim with empty employee error = %v, want %v", err, impl.ErrInvalidEmployeeID)
	}
}

func TestAddLineValidatesAndLocksAfterSubmit(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-1", "emp-7", "2026-07")
	line := mustLine(t, f, "claim-1", "line-1", "travel", 120000, "INV-100", "paper")
	if line.Policy != impl.LinePolicyPending {
		t.Fatalf("new line policy = %q, want %q", line.Policy, impl.LinePolicyPending)
	}
	claim, _ := f.Claim("claim-1")
	if claim.TotalCents != 120000 {
		t.Fatalf("claim total after one line = %d, want 120000", claim.TotalCents)
	}
	if _, err := f.AddLine("claim-1", "line-2", "meal", -1, "", ""); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("negative amount error = %v, want %v", err, impl.ErrInvalidAmount)
	}
	if _, err := f.AddLine("claim-1", "line-1", "meal", 100, "", ""); !errors.Is(err, impl.ErrDuplicateLine) {
		t.Fatalf("duplicate line error = %v, want %v", err, impl.ErrDuplicateLine)
	}
	mustLine(t, f, "claim-1", "line-2", "meal", 50000, "INV-200", "electronic")
	mustSubmit(t, f, "claim-1")
	if _, err := f.AddLine("claim-1", "line-3", "meal", 100, "", ""); !errors.Is(err, impl.ErrClaimState) {
		t.Fatalf("AddLine after submit error = %v, want %v", err, impl.ErrClaimState)
	}
}

func TestSubmitSplitsCompliantAndOverLimit(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-1", "emp-7", "2026-07")
	mustLine(t, f, "claim-1", "line-1", "travel", 120000, "INV-100", "paper")
	mustLine(t, f, "claim-1", "line-2", "meal", 50000, "INV-200", "electronic")
	claim := mustSubmit(t, f, "claim-1")
	if claim.State != impl.ClaimStateSubmitted {
		t.Fatalf("claim state = %q, want %q", claim.State, impl.ClaimStateSubmitted)
	}
	if claim.TotalCents != 170000 {
		t.Fatalf("claim total = %d, want 170000", claim.TotalCents)
	}
	lines := f.Lines("claim-1")
	over, _ := lineByID(lines, "line-1")
	if over.Policy != impl.LinePolicyOverLimit {
		t.Fatalf("line-1 policy = %q, want %q", over.Policy, impl.LinePolicyOverLimit)
	}
	compliant, _ := lineByID(lines, "line-2")
	if compliant.Policy != impl.LinePolicyCompliant {
		t.Fatalf("line-2 policy = %q, want %q", compliant.Policy, impl.LinePolicyCompliant)
	}
	if occupancy, ok := f.InvoiceOccupancy("INV-100"); !ok || occupancy.ClaimID != "claim-1" || occupancy.State != impl.InvoiceStateOccupied {
		t.Fatalf("INV-100 occupancy = %+v ok=%v, want claim-1 occupied", occupancy, ok)
	}
	if occupancy, ok := f.InvoiceOccupancy("INV-200"); !ok || occupancy.ClaimID != "claim-1" {
		t.Fatalf("INV-200 occupancy = %+v ok=%v, want claim-1", occupancy, ok)
	}
}

func TestSubmitRejectsDuplicateInvoiceAtomically(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-a", "emp-7", "2026-07")
	mustLine(t, f, "claim-a", "line-a", "travel", 30000, "INV-900", "paper")
	mustSubmit(t, f, "claim-a")

	mustClaim(t, f, "claim-b", "emp-9", "2026-07")
	mustLine(t, f, "claim-b", "line-b", "meal", 20000, "INV-900", "paper")
	if _, err := f.Submit("claim-b"); !errors.Is(err, impl.ErrDuplicateInvoice) {
		t.Fatalf("Submit duplicate invoice error = %v, want %v", err, impl.ErrDuplicateInvoice)
	}
	claimB, _ := f.Claim("claim-b")
	if claimB.State != impl.ClaimStateDraft {
		t.Fatalf("claim-b state after duplicate rejection = %q, want draft", claimB.State)
	}
	lines := f.Lines("claim-b")
	lineB, _ := lineByID(lines, "line-b")
	if lineB.Policy != impl.LinePolicyDuplicate {
		t.Fatalf("claim-b line policy = %q, want %q", lineB.Policy, impl.LinePolicyDuplicate)
	}
	occupancy, ok := f.InvoiceOccupancy("INV-900")
	if !ok || occupancy.ClaimID != "claim-a" {
		t.Fatalf("INV-900 occupancy after duplicate rejection = %+v ok=%v, want claim-a", occupancy, ok)
	}
}

func TestFinanceReviewSetsPerLineConclusions(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-1", "emp-7", "2026-07")
	mustLine(t, f, "claim-1", "line-1", "travel", 120000, "INV-100", "paper")
	mustLine(t, f, "claim-1", "line-2", "meal", 50000, "INV-200", "electronic")
	mustSubmit(t, f, "claim-1")
	mustDepartmentApprove(t, f, "claim-1", "mgr-3")
	result := mustFinanceReview(t, f, "claim-1", "fin-2")
	if result.Claim.State != impl.ClaimStateFinanceReviewed {
		t.Fatalf("claim state after finance review = %q, want %q", result.Claim.State, impl.ClaimStateFinanceReviewed)
	}
	if result.PendingExceptions != 1 {
		t.Fatalf("pending exceptions = %d, want 1", result.PendingExceptions)
	}
	over, _ := lineByID(result.Lines, "line-1")
	if over.Conclusion != impl.LineConclusionExceptionPending {
		t.Fatalf("line-1 conclusion = %q, want %q", over.Conclusion, impl.LineConclusionExceptionPending)
	}
	compliant, _ := lineByID(result.Lines, "line-2")
	if compliant.Conclusion != impl.LineConclusionAutoApproved {
		t.Fatalf("line-2 conclusion = %q, want %q", compliant.Conclusion, impl.LineConclusionAutoApproved)
	}
	claim, _ := f.Claim("claim-1")
	if claim.State == impl.ClaimStateApproved {
		t.Fatalf("claim was approved automatically after finance review")
	}
}

func TestCompliantLinesRequireExplicitClaimApproval(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-1", "emp-7", "2026-07")
	mustLine(t, f, "claim-1", "line-1", "meal", 50000, "INV-300", "paper")
	mustSubmit(t, f, "claim-1")
	mustDepartmentApprove(t, f, "claim-1", "mgr-3")
	if _, err := f.ApproveClaim("claim-1", "fin-2"); !errors.Is(err, impl.ErrClaimState) {
		t.Fatalf("ApproveClaim before finance review error = %v, want %v", err, impl.ErrClaimState)
	}
	result := mustFinanceReview(t, f, "claim-1", "fin-2")
	if result.Claim.State == impl.ClaimStateApproved {
		t.Fatalf("claim with only compliant lines was approved by finance review")
	}
	approved, err := f.ApproveClaim("claim-1", "fin-2")
	if err != nil {
		t.Fatalf("ApproveClaim error: %v", err)
	}
	if approved.State != impl.ClaimStateApproved {
		t.Fatalf("claim state after explicit approval = %q, want %q", approved.State, impl.ClaimStateApproved)
	}
}

func TestApproveClaimWaitsForExceptionConclusion(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-1", "emp-7", "2026-07")
	mustLine(t, f, "claim-1", "line-1", "travel", 120000, "INV-100", "paper")
	mustSubmit(t, f, "claim-1")
	mustDepartmentApprove(t, f, "claim-1", "mgr-3")
	mustFinanceReview(t, f, "claim-1", "fin-2")
	if _, err := f.ApproveClaim("claim-1", "fin-2"); !errors.Is(err, impl.ErrUnresolvedLines) {
		t.Fatalf("ApproveClaim with pending exception error = %v, want %v", err, impl.ErrUnresolvedLines)
	}
	claim, _ := f.Claim("claim-1")
	if claim.State != impl.ClaimStateFinanceReviewed {
		t.Fatalf("claim state after blocked approval = %q, want %q", claim.State, impl.ClaimStateFinanceReviewed)
	}
}

func TestExceptionApprovalUnlocksClaimApproval(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-1", "emp-7", "2026-07")
	mustLine(t, f, "claim-1", "line-1", "travel", 120000, "INV-100", "paper")
	mustSubmit(t, f, "claim-1")
	mustDepartmentApprove(t, f, "claim-1", "mgr-3")
	mustFinanceReview(t, f, "claim-1", "fin-2")
	line, err := f.ExceptionApprove("claim-1", "line-1", "dir-1", true)
	if err != nil {
		t.Fatalf("ExceptionApprove error: %v", err)
	}
	if line.Conclusion != impl.LineConclusionExceptionApproved {
		t.Fatalf("line conclusion = %q, want %q", line.Conclusion, impl.LineConclusionExceptionApproved)
	}
	approved, err := f.ApproveClaim("claim-1", "fin-2")
	if err != nil {
		t.Fatalf("ApproveClaim after exception approval error: %v", err)
	}
	if approved.State != impl.ClaimStateApproved {
		t.Fatalf("claim state = %q, want %q", approved.State, impl.ClaimStateApproved)
	}
}

func TestExceptionRejectionBlocksPayment(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-1", "emp-7", "2026-07")
	mustLine(t, f, "claim-1", "line-1", "travel", 120000, "INV-100", "paper")
	mustSubmit(t, f, "claim-1")
	mustDepartmentApprove(t, f, "claim-1", "mgr-3")
	mustFinanceReview(t, f, "claim-1", "fin-2")
	line, err := f.ExceptionApprove("claim-1", "line-1", "dir-1", false)
	if err != nil {
		t.Fatalf("ExceptionApprove error: %v", err)
	}
	if line.Conclusion != impl.LineConclusionExceptionRejected {
		t.Fatalf("line conclusion = %q, want %q", line.Conclusion, impl.LineConclusionExceptionRejected)
	}
	if _, err := f.ApproveClaim("claim-1", "fin-2"); !errors.Is(err, impl.ErrUnresolvedLines) {
		t.Fatalf("ApproveClaim after exception rejection error = %v, want %v", err, impl.ErrUnresolvedLines)
	}
	if _, err := f.MarkPaid("claim-1"); !errors.Is(err, impl.ErrClaimState) {
		t.Fatalf("MarkPaid after exception rejection error = %v, want %v", err, impl.ErrClaimState)
	}
	claim, _ := f.Claim("claim-1")
	if claim.State == impl.ClaimStatePaid {
		t.Fatalf("claim reached paid state with a rejected exception line")
	}
}

func TestWithdrawReleasesInvoiceForResubmit(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-a", "emp-7", "2026-07")
	mustLine(t, f, "claim-a", "line-a", "travel", 30000, "INV-700", "paper")
	mustSubmit(t, f, "claim-a")
	withdrawn, err := f.Withdraw("claim-a")
	if err != nil {
		t.Fatalf("Withdraw error: %v", err)
	}
	if withdrawn.State != impl.ClaimStateWithdrawn {
		t.Fatalf("withdrawn claim state = %q, want %q", withdrawn.State, impl.ClaimStateWithdrawn)
	}
	if _, ok := f.InvoiceOccupancy("INV-700"); ok {
		t.Fatalf("invoice occupancy survived withdrawal")
	}
	mustClaim(t, f, "claim-b", "emp-9", "2026-07")
	mustLine(t, f, "claim-b", "line-b", "meal", 20000, "INV-700", "paper")
	mustSubmit(t, f, "claim-b")
	occupancy, ok := f.InvoiceOccupancy("INV-700")
	if !ok || occupancy.ClaimID != "claim-b" {
		t.Fatalf("INV-700 occupancy after resubmit = %+v ok=%v, want claim-b", occupancy, ok)
	}
}

func TestRejectReleasesInvoiceOccupancy(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-a", "emp-7", "2026-07")
	mustLine(t, f, "claim-a", "line-a", "travel", 40000, "INV-710", "electronic")
	mustSubmit(t, f, "claim-a")
	rejected, err := f.Reject("claim-a", "policy")
	if err != nil {
		t.Fatalf("Reject error: %v", err)
	}
	if rejected.State != impl.ClaimStateRejected || rejected.Reason != "policy" {
		t.Fatalf("rejected claim = %+v, want state rejected with reason policy", rejected)
	}
	if _, ok := f.InvoiceOccupancy("INV-710"); ok {
		t.Fatalf("invoice occupancy survived rejection")
	}
	mustClaim(t, f, "claim-b", "emp-9", "2026-07")
	mustLine(t, f, "claim-b", "line-b", "meal", 20000, "INV-710", "electronic")
	mustSubmit(t, f, "claim-b")
	if occupancy, ok := f.InvoiceOccupancy("INV-710"); !ok || occupancy.ClaimID != "claim-b" {
		t.Fatalf("INV-710 occupancy after resubmit = %+v ok=%v, want claim-b", occupancy, ok)
	}
}

func TestPaidClaimIsReadOnly(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-1", "emp-7", "2026-07")
	mustLine(t, f, "claim-1", "line-1", "meal", 50000, "INV-800", "electronic")
	mustSubmit(t, f, "claim-1")
	mustDepartmentApprove(t, f, "claim-1", "mgr-3")
	mustFinanceReview(t, f, "claim-1", "fin-2")
	if _, err := f.ApproveClaim("claim-1", "fin-2"); err != nil {
		t.Fatalf("ApproveClaim error: %v", err)
	}
	paid, err := f.MarkPaid("claim-1")
	if err != nil {
		t.Fatalf("MarkPaid error: %v", err)
	}
	if paid.State != impl.ClaimStatePaid {
		t.Fatalf("paid claim state = %q, want %q", paid.State, impl.ClaimStatePaid)
	}
	occupancy, ok := f.InvoiceOccupancy("INV-800")
	if !ok || occupancy.State != impl.InvoiceStateVerified {
		t.Fatalf("invoice occupancy after payment = %+v ok=%v, want verified", occupancy, ok)
	}
	if _, err := f.AddLine("claim-1", "line-2", "meal", 100, "", ""); !errors.Is(err, impl.ErrClaimPaid) {
		t.Fatalf("AddLine after payment error = %v, want %v", err, impl.ErrClaimPaid)
	}
	if _, err := f.Withdraw("claim-1"); !errors.Is(err, impl.ErrClaimPaid) {
		t.Fatalf("Withdraw after payment error = %v, want %v", err, impl.ErrClaimPaid)
	}
	if _, err := f.Reject("claim-1", "late"); !errors.Is(err, impl.ErrClaimPaid) {
		t.Fatalf("Reject after payment error = %v, want %v", err, impl.ErrClaimPaid)
	}
	if _, err := f.Submit("claim-1"); !errors.Is(err, impl.ErrClaimPaid) {
		t.Fatalf("Submit after payment error = %v, want %v", err, impl.ErrClaimPaid)
	}
	if _, err := f.MarkPaid("claim-1"); !errors.Is(err, impl.ErrClaimPaid) {
		t.Fatalf("second MarkPaid error = %v, want %v", err, impl.ErrClaimPaid)
	}
}

func TestApprovalOrderIsEnforced(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-1", "emp-7", "2026-07")
	mustLine(t, f, "claim-1", "line-1", "travel", 120000, "INV-100", "paper")
	mustLine(t, f, "claim-1", "line-2", "meal", 50000, "INV-200", "paper")
	mustSubmit(t, f, "claim-1")
	if _, err := f.FinanceReview("claim-1", "fin-2"); !errors.Is(err, impl.ErrClaimState) {
		t.Fatalf("FinanceReview before department approval error = %v, want %v", err, impl.ErrClaimState)
	}
	mustDepartmentApprove(t, f, "claim-1", "mgr-3")
	if _, err := f.DepartmentApprove("claim-1", "mgr-3"); !errors.Is(err, impl.ErrClaimState) {
		t.Fatalf("second DepartmentApprove error = %v, want %v", err, impl.ErrClaimState)
	}
	if _, err := f.MarkPaid("claim-1"); !errors.Is(err, impl.ErrClaimState) {
		t.Fatalf("MarkPaid before approval error = %v, want %v", err, impl.ErrClaimState)
	}
	mustFinanceReview(t, f, "claim-1", "fin-2")
	if _, err := f.ExceptionApprove("claim-1", "line-2", "dir-1", true); !errors.Is(err, impl.ErrLineState) {
		t.Fatalf("ExceptionApprove on compliant line error = %v, want %v", err, impl.ErrLineState)
	}
	if _, err := f.ExceptionApprove("claim-1", "missing", "dir-1", true); !errors.Is(err, impl.ErrLineNotFound) {
		t.Fatalf("ExceptionApprove on missing line error = %v, want %v", err, impl.ErrLineNotFound)
	}
}

func TestSnapshotRestoreKeepsLinesAndOccupancy(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-1", "emp-7", "2026-07")
	mustLine(t, f, "claim-1", "line-1", "travel", 120000, "INV-100", "paper")
	mustLine(t, f, "claim-1", "line-2", "meal", 50000, "INV-200", "electronic")
	mustSubmit(t, f, "claim-1")
	detail, err := f.ExportDetail("claim-1")
	if err != nil {
		t.Fatalf("ExportDetail error: %v", err)
	}
	if detail.TotalCents != 170000 || len(detail.Lines) != 2 {
		t.Fatalf("export detail total/lines = %d/%d, want 170000/2", detail.TotalCents, len(detail.Lines))
	}
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}
	restored := newClaims(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	claim, ok := restored.Claim("claim-1")
	if !ok || claim.State != impl.ClaimStateSubmitted || claim.TotalCents != 170000 {
		t.Fatalf("restored claim = %+v ok=%v, want submitted with total 170000", claim, ok)
	}
	over, ok := lineByID(restored.Lines("claim-1"), "line-1")
	if !ok || over.Policy != impl.LinePolicyOverLimit {
		t.Fatalf("restored over limit line = %+v ok=%v", over, ok)
	}
	if occupancy, ok := restored.InvoiceOccupancy("INV-200"); !ok || occupancy.ClaimID != "claim-1" {
		t.Fatalf("restored occupancy = %+v ok=%v, want claim-1", occupancy, ok)
	}
	if err := restored.Restore([]byte("not-an-expense-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore corrupt error = %v, want %v", err, impl.ErrBadSnapshot)
	}
	if _, ok := restored.Claim("claim-1"); !ok {
		t.Fatalf("claim disappeared after rejected restore")
	}
}

func TestConcurrentSubmitSameInvoiceSingleWinner(t *testing.T) {
	f := newClaims(t)
	f.SetNow(claimBase)
	mustClaim(t, f, "claim-a", "emp-7", "2026-07")
	mustLine(t, f, "claim-a", "line-a", "travel", 30000, "INV-950", "paper")
	mustClaim(t, f, "claim-b", "emp-9", "2026-07")
	mustLine(t, f, "claim-b", "line-b", "meal", 20000, "INV-950", "paper")

	const workers = 2
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	duplicates := 0
	other := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			claimID := fmt.Sprintf("claim-%c", 'a'+n)
			_, err := f.Submit(claimID)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, impl.ErrDuplicateInvoice):
				duplicates++
			default:
				other++
			}
		}(i)
	}
	wg.Wait()

	if successes != 1 || duplicates != 1 || other != 0 {
		t.Fatalf("concurrent submit outcomes: success=%d duplicate=%d other=%d, want 1/1/0", successes, duplicates, other)
	}
	occupancy, ok := f.InvoiceOccupancy("INV-950")
	if !ok {
		t.Fatalf("invoice has no active occupancy after concurrent submit")
	}
	if occupancy.ClaimID != "claim-a" && occupancy.ClaimID != "claim-b" {
		t.Fatalf("invoice occupancy belongs to unexpected claim %q", occupancy.ClaimID)
	}
	winnerID := occupancy.ClaimID
	loserID := "claim-a"
	if winnerID == "claim-a" {
		loserID = "claim-b"
	}
	winner, _ := f.Claim(winnerID)
	if winner.State != impl.ClaimStateSubmitted {
		t.Fatalf("winner claim state = %q, want submitted", winner.State)
	}
	loser, _ := f.Claim(loserID)
	if loser.State != impl.ClaimStateDraft {
		t.Fatalf("loser claim state = %q, want draft", loser.State)
	}
}
