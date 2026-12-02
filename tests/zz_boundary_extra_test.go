package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-marketing-05"
)

func extraMustIssue(t *testing.T, m *impl.MarketingTicketTransfer, ticketID, eventID, holder string, at time.Time) {
	t.Helper()
	if err := m.IssueTicket(ticketID, eventID, holder, at); err != nil {
		t.Fatalf("IssueTicket(%s): %v", ticketID, err)
	}
}

func extraFullTransfer(t *testing.T, m *impl.MarketingTicketTransfer, ticketID, from, to string, at time.Time) string {
	t.Helper()
	requestID, err := m.StartTransfer(ticketID, from, to, at)
	if err != nil {
		t.Fatalf("StartTransfer(%s %s->%s): %v", ticketID, from, to, err)
	}
	if err := m.VerifyTransferee(ticketID, requestID, true, at.Add(time.Minute)); err != nil {
		t.Fatalf("VerifyTransferee(%s): %v", requestID, err)
	}
	if err := m.CommitTransfer(ticketID, requestID, at.Add(2*time.Minute)); err != nil {
		t.Fatalf("CommitTransfer(%s): %v", requestID, err)
	}
	return requestID
}

func TestExtraBoundaryDuplicateStartKeepsSinglePending(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")

	first, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(time.Hour))
	if err != nil || first == "" {
		t.Fatalf("first StartTransfer: id=%q err=%v", first, err)
	}
	second, err := m.StartTransfer("t1", "alice", "carol", ticketBase.Add(time.Hour+time.Minute))
	if !errors.Is(err, impl.ErrTransferPending) {
		t.Fatalf("duplicate StartTransfer id=%q err=%v, want ErrTransferPending", second, err)
	}
	pending, err := m.PendingTransfers("t1")
	if err != nil {
		t.Fatalf("PendingTransfers: %v", err)
	}
	if len(pending) != 1 || pending[0].ID != first || pending[0].ToHolderID != "bob" {
		t.Fatalf("pending = %+v, want exactly %s (alice->bob)", pending, first)
	}
}

func TestExtraBoundaryRejectedVerificationCooldown(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	rejectAt := ticketBase.Add(2 * time.Hour)

	first, err := m.StartTransfer("t1", "alice", "bad", rejectAt.Add(-time.Minute))
	if err != nil {
		t.Fatalf("StartTransfer: %v", err)
	}
	if err := m.VerifyTransferee("t1", first, false, rejectAt); !errors.Is(err, impl.ErrVerificationRejected) {
		t.Fatalf("Verify false err = %v, want ErrVerificationRejected", err)
	}
	if status, _ := m.Status("t1"); status != impl.TicketSold {
		t.Fatalf("status after reject = %q, want sold", status)
	}
	if chain, _ := m.HolderChain("t1"); len(chain) != 1 {
		t.Fatalf("chain len after reject = %d, want 1", len(chain))
	}

	_, err = m.StartTransfer("t1", "alice", "late", rejectAt.Add(time.Minute))
	if !errors.Is(err, impl.ErrTransferCooldown) {
		t.Fatalf("retry inside cooldown err = %v, want ErrTransferCooldown", err)
	}
	if pending, _ := m.PendingTransfers("t1"); len(pending) != 0 {
		t.Fatalf("cooldown retry created pending request: %+v", pending)
	}
	if req, err := m.Transfer("t1", first); err != nil || req.Status != impl.TransferRejected {
		t.Fatalf("old request = %+v err=%v, want rejected preserved", req, err)
	}

	after := rejectAt.Add(impl.TransferReapplyCooldown + time.Minute)
	second, err := m.StartTransfer("t1", "alice", "carol", after)
	if err != nil {
		t.Fatalf("retry after cooldown: %v", err)
	}
	if second == first {
		t.Fatalf("new application reused old request id %s", second)
	}
	if err := m.VerifyTransferee("t1", second, true, after.Add(time.Minute)); err != nil {
		t.Fatalf("Verify new request: %v", err)
	}
	if err := m.CommitTransfer("t1", second, after.Add(2*time.Minute)); err != nil {
		t.Fatalf("Commit new request: %v", err)
	}
	chain, err := m.HolderChain("t1")
	if err != nil {
		t.Fatalf("HolderChain: %v", err)
	}
	if len(chain) != 2 || chain[1].HolderID != "carol" || !chain[1].Active || !chain[1].Verified || chain[1].TransferID != second {
		t.Fatalf("chain after cooldown recovery = %+v", chain)
	}
}

func TestExtraBoundaryCancelEventCascade(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	windowStart := ticketBase
	windowEnd := ticketBase.Add(6 * time.Hour)
	if err := m.SetTransferWindow("evt-sat", windowStart, windowEnd); err != nil {
		t.Fatalf("SetTransferWindow: %v", err)
	}
	extraMustIssue(t, m, "sat-sold", "evt-sat", "wu", ticketBase)
	extraMustIssue(t, m, "sat-pending", "evt-sat", "zheng", ticketBase)
	extraMustIssue(t, m, "sat-admitted", "evt-sat", "sun", ticketBase)
	extraMustIssue(t, m, "sat-refunded", "evt-sat", "zhou", ticketBase)

	pendingID, err := m.StartTransfer("sat-pending", "zheng", "qian", ticketBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("StartTransfer: %v", err)
	}
	if err := m.Admit("sat-admitted", "sun", ticketBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("Admit: %v", err)
	}
	if _, err := m.Refund("sat-refunded", "zhou", ticketBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("Refund: %v", err)
	}

	cancelAt := ticketBase.Add(3 * time.Hour)
	count, err := m.CancelEvent("evt-sat", cancelAt)
	if err != nil {
		t.Fatalf("CancelEvent: %v", err)
	}
	if count != 2 {
		t.Fatalf("CancelEvent count = %d, want 2 (sold + verifying)", count)
	}

	for _, id := range []string{"sat-sold", "sat-pending"} {
		status, err := m.Status(id)
		if err != nil {
			t.Fatalf("Status(%s): %v", id, err)
		}
		if status != impl.TicketVoidedStatus {
			t.Fatalf("Status(%s) = %q, want void", id, status)
		}
		chain, err := m.HolderChain(id)
		if err != nil || len(chain) != 1 {
			t.Fatalf("chain of voided %s = %+v err=%v", id, chain, err)
		}
	}
	if pending, _ := m.PendingTransfers("sat-pending"); len(pending) != 0 {
		t.Fatalf("pending after cancel = %+v, want 0", pending)
	}
	if req, err := m.Transfer("sat-pending", pendingID); err != nil || req.Status != impl.TransferRevoked {
		t.Fatalf("cancelled request = %+v err=%v, want revoked", req, err)
	}
	if _, err := m.StartTransfer("sat-sold", "wu", "x", cancelAt.Add(time.Minute)); !errors.Is(err, impl.ErrTicketVoided) {
		t.Fatalf("Start on voided err = %v, want ErrTicketVoided", err)
	}
	if err := m.Admit("sat-pending", "zheng", cancelAt.Add(time.Minute)); !errors.Is(err, impl.ErrTicketVoided) {
		t.Fatalf("Admit on voided err = %v, want ErrTicketVoided", err)
	}

	status, _ := m.Status("sat-admitted")
	if status != impl.TicketAdmitted {
		t.Fatalf("admitted ticket status = %q, want admitted (not reprocessed)", status)
	}
	status, _ = m.Status("sat-refunded")
	if status != impl.TicketRefunded {
		t.Fatalf("refunded ticket status = %q, want refunded (not reprocessed)", status)
	}
	if _, err := m.CancelEvent("evt-missing", cancelAt); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("CancelEvent unknown err = %v, want ErrEventNotFound", err)
	}
}

func TestExtraBoundaryMultiHandRefundInterceptionOrder(t *testing.T) {
	m := newTicketBook(t, 100, 5)
	issueTicket(t, m, "t1", "alice")
	extraFullTransfer(t, m, "t1", "alice", "bob", ticketBase.Add(time.Hour))
	extraFullTransfer(t, m, "t1", "bob", "carol", ticketBase.Add(4*time.Hour))
	extraFullTransfer(t, m, "t1", "carol", "dave", ticketBase.Add(7*time.Hour))

	if _, err := m.Refund("t1", "alice", ticketBase.Add(9*time.Hour)); !errors.Is(err, impl.ErrNotCurrentHolder) {
		t.Fatalf("original buyer refund err = %v, want ErrNotCurrentHolder", err)
	}
	if _, err := m.Refund("t1", "bob", ticketBase.Add(9*time.Hour)); !errors.Is(err, impl.ErrNotCurrentHolder) {
		t.Fatalf("first transferee refund err = %v, want ErrNotCurrentHolder", err)
	}
	if status, _ := m.Status("t1"); status != impl.TicketTransferred {
		t.Fatalf("ticket touched by rejected refunds: status=%q want transferred", status)
	}
	chain, _ := m.HolderChain("t1")
	if len(chain) != 4 {
		t.Fatalf("chain len = %d, want 4", len(chain))
	}
	for i, link := range chain {
		if link.Active != (i == 3) {
			t.Fatalf("link %d active=%v, want only tail active", i, link.Active)
		}
	}
	result, err := m.Refund("t1", "dave", ticketBase.Add(10*time.Hour))
	if err != nil {
		t.Fatalf("current holder refund: %v", err)
	}
	if result.HolderID != "dave" || result.RevokedTransfers != 0 {
		t.Fatalf("RefundResult = %+v, want dave with 0 revoked", result)
	}
	status, _ := m.Status("t1")
	if status != impl.TicketRefunded {
		t.Fatalf("status after refund = %q, want refunded", status)
	}
}

func TestExtraBoundaryChainSnapshotIsOrderedCopy(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	extraFullTransfer(t, m, "t1", "alice", "bob", ticketBase.Add(time.Hour))

	chain, err := m.HolderChain("t1")
	if err != nil {
		t.Fatalf("HolderChain: %v", err)
	}
	if len(chain) != 2 || chain[0].HolderID != "alice" || chain[1].HolderID != "bob" {
		t.Fatalf("chain order = %+v", chain)
	}
	chain[0].HolderID = "mutated"
	chain[0].Active = true
	again, _ := m.HolderChain("t1")
	if again[0].HolderID != "alice" || again[0].Active {
		t.Fatalf("returned chain is not an independent snapshot: %+v", again[0])
	}
	if again[1].TransferID == "" || !again[1].Verified {
		t.Fatalf("new link missing transfer id/verification: %+v", again[1])
	}
	if _, err := m.HolderChain("missing"); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("HolderChain missing err = %v, want ErrTicketNotFound", err)
	}
}

func TestExtraBoundaryRefundRevokesVerifiedAwaitingCommit(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	requestID, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := m.VerifyTransferee("t1", requestID, true, ticketBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	result, err := m.Refund("t1", "alice", ticketBase.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("Refund during verified transfer: %v", err)
	}
	if result.RevokedTransfers != 1 || result.HolderID != "alice" {
		t.Fatalf("result = %+v, want alice / 1 revoked", result)
	}
	req, err := m.Transfer("t1", requestID)
	if err != nil || req.Status != impl.TransferRevoked {
		t.Fatalf("request = %+v err=%v want revoked", req, err)
	}
	if err := m.CommitTransfer("t1", requestID, ticketBase.Add(4*time.Hour)); !errors.Is(err, impl.ErrTicketRefunded) {
		t.Fatalf("Commit after refund err = %v, want ErrTicketRefunded", err)
	}
}

func TestExtraBoundaryWindowHalfOpen(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	start := ticketBase.Add(2 * time.Hour)
	end := ticketBase.Add(4 * time.Hour)
	if err := m.SetTransferWindow("evt-1", start, end); err != nil {
		t.Fatalf("SetTransferWindow: %v", err)
	}
	issueTicket(t, m, "t1", "alice")
	if _, err := m.StartTransfer("t1", "alice", "bob", start.Add(-time.Second)); !errors.Is(err, impl.ErrTransferWindowClosed) {
		t.Fatalf("before window err = %v, want closed", err)
	}
	if _, err := m.StartTransfer("t1", "alice", "bob", start); err != nil {
		t.Fatalf("at window start: %v", err)
	}
	if _, err := m.StartTransfer("t1", "alice", "carol", end); !errors.Is(err, impl.ErrTransferWindowClosed) {
		t.Fatalf("at window end err = %v, want closed (half-open)", err)
	}
	if err := m.SetTransferWindow("evt-1", end, start); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("inverted window err = %v, want ErrInvalidInput", err)
	}
}

func TestExtraBoundaryQuotaNotReleasedByVoid(t *testing.T) {
	m := newTicketBook(t, 1, 3)
	extraMustIssue(t, m, "t1", "evt-1", "alice", ticketBase)
	count, err := m.TicketCount("evt-1")
	if err != nil || count != 1 {
		t.Fatalf("TicketCount = %d err=%v want 1", count, err)
	}
	if n, err := m.CancelEvent("evt-1", ticketBase.Add(time.Hour)); err != nil || n != 1 {
		t.Fatalf("CancelEvent = %d err=%v want 1", n, err)
	}
	if err := m.IssueTicket("t2", "evt-1", "bob", ticketBase.Add(2*time.Hour)); !errors.Is(err, impl.ErrTicketQuotaExceeded) {
		t.Fatalf("issue after void err = %v, want ErrTicketQuotaExceeded (quota not released)", err)
	}
	if err := m.IssueTicket("t1", "evt-1", "alice", ticketBase); !errors.Is(err, impl.ErrTicketExists) {
		t.Fatalf("duplicate issue err = %v, want ErrTicketExists", err)
	}
}

func TestExtraBoundaryDoubleRefundAndAdmitGuards(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	first, err := m.Refund("t1", "alice", ticketBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("first refund: %v", err)
	}
	if first.HolderID != "alice" || first.RefundedAt != ticketBase.Add(time.Hour) {
		t.Fatalf("first result = %+v", first)
	}
	if _, err := m.Refund("t1", "alice", ticketBase.Add(2*time.Hour)); !errors.Is(err, impl.ErrTicketRefunded) {
		t.Fatalf("double refund err = %v, want ErrTicketRefunded", err)
	}
	if err := m.Admit("t1", "alice", ticketBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrTicketRefunded) {
		t.Fatalf("admit refunded err = %v, want ErrTicketRefunded", err)
	}
	if err := m.Admit("t1", "alice", ticketBase.Add(4*time.Hour)); !errors.Is(err, impl.ErrTicketRefunded) {
		t.Fatalf("repeat admit refunded err = %v, want ErrTicketRefunded", err)
	}
	if _, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(5*time.Hour)); !errors.Is(err, impl.ErrTicketRefunded) {
		t.Fatalf("start transfer refunded err = %v, want ErrTicketRefunded", err)
	}
}

func TestExtraBoundaryAdmitDuringVerificationKeepsHolder(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	requestID, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := m.Admit("t1", "alice", ticketBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("original holder admit during verification: %v", err)
	}
	if err := m.VerifyTransferee("t1", requestID, true, ticketBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrTicketAdmitted) {
		t.Fatalf("verify after admit err = %v, want ErrTicketAdmitted", err)
	}
	if err := m.CommitTransfer("t1", requestID, ticketBase.Add(4*time.Hour)); !errors.Is(err, impl.ErrTicketAdmitted) {
		t.Fatalf("commit after admit err = %v, want ErrTicketAdmitted", err)
	}
	chain, _ := m.HolderChain("t1")
	if len(chain) != 1 || chain[0].HolderID != "alice" || !chain[0].Active {
		t.Fatalf("chain after admit-during-verify = %+v, want alice active only", chain)
	}
}

func TestExtraBoundaryTransferCapCheckedAtStart(t *testing.T) {
	m := newTicketBook(t, 100, 2)
	issueTicket(t, m, "t1", "alice")
	extraFullTransfer(t, m, "t1", "alice", "bob", ticketBase.Add(time.Hour))
	extraFullTransfer(t, m, "t1", "bob", "carol", ticketBase.Add(4*time.Hour))
	_, err := m.StartTransfer("t1", "carol", "dave", ticketBase.Add(7*time.Hour))
	if !errors.Is(err, impl.ErrTransferLimitExceeded) {
		t.Fatalf("third transfer start err = %v, want ErrTransferLimitExceeded", err)
	}
	chain, _ := m.HolderChain("t1")
	if len(chain) != 3 {
		t.Fatalf("chain len = %d, want 3 (cap rejection appended nothing)", len(chain))
	}
}

func TestExtraBoundaryConcurrentSerialAccess(t *testing.T) {
	m := newTicketBook(t, 1000, 10)
	const tickets = 24
	for i := 0; i < tickets; i++ {
		extraMustIssue(t, m, fmt.Sprintf("t%02d", i), "evt-1", fmt.Sprintf("holder%02d", i), ticketBase)
	}

	var wg sync.WaitGroup
	for i := 0; i < tickets; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("t%02d", i)
			from := fmt.Sprintf("holder%02d", i)
			at := ticketBase.Add(time.Duration(i+1) * time.Minute)
			rid, err := m.StartTransfer(id, from, "new", at)
			if err != nil {
				t.Errorf("concurrent Start %s: %v", id, err)
				return
			}
			if err := m.VerifyTransferee(id, rid, true, at.Add(time.Second)); err != nil {
				t.Errorf("concurrent Verify %s: %v", id, err)
				return
			}
			if err := m.CommitTransfer(id, rid, at.Add(2*time.Second)); err != nil {
				t.Errorf("concurrent Commit %s: %v", id, err)
			}
		}(i)
	}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < tickets; j++ {
				id := fmt.Sprintf("t%02d", j)
				if _, err := m.HolderChain(id); err != nil {
					t.Errorf("concurrent HolderChain %s: %v", id, err)
				}
				if _, err := m.Status(id); err != nil {
					t.Errorf("concurrent Status %s: %v", id, err)
				}
				if _, err := m.PendingTransfers(id); err != nil {
					t.Errorf("concurrent Pending: %v", err)
				}
			}
		}()
	}
	wg.Wait()

	for i := 0; i < tickets; i++ {
		id := fmt.Sprintf("t%02d", i)
		chain, err := m.HolderChain(id)
		if err != nil || len(chain) != 2 || !chain[1].Active || chain[1].HolderID != "new" {
			t.Fatalf("final chain %s = %+v err=%v", id, chain, err)
		}
		if pending, _ := m.PendingTransfers(id); len(pending) != 0 {
			t.Fatalf("pending %s = %+v", id, pending)
		}
	}

	contend := newTicketBook(t, 100, 3)
	issueTicket(t, contend, "c1", "alice")
	var startWG sync.WaitGroup
	var success, rejected int64
	var mu sync.Mutex
	for i := 0; i < 32; i++ {
		startWG.Add(1)
		go func() {
			defer startWG.Done()
			_, err := contend.StartTransfer("c1", "alice", "bob", ticketBase.Add(time.Hour))
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				success++
			} else if errors.Is(err, impl.ErrTransferPending) {
				rejected++
			} else {
				t.Errorf("contending Start returned unexpected error: %v", err)
			}
		}()
	}
	startWG.Wait()
	if success != 1 || rejected != 31 {
		t.Fatalf("contention success=%d rejected=%d, want 1/31", success, rejected)
	}
	pending, _ := contend.PendingTransfers("c1")
	if len(pending) != 1 {
		t.Fatalf("pending after contention = %d, want 1", len(pending))
	}
}
