package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-marketing-05"
)

var ticketBase = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func newTicketBook(t *testing.T, ticketLimit, transferLimit int) *impl.MarketingTicketTransfer {
	t.Helper()
	return impl.NewMarketingTicketTransfer(ticketLimit, transferLimit)
}

func issueTicket(t *testing.T, m *impl.MarketingTicketTransfer, ticketID, holderID string) {
	t.Helper()
	if err := m.IssueTicket(ticketID, "evt-1", holderID, ticketBase); err != nil {
		t.Fatalf("IssueTicket(%s): %v", ticketID, err)
	}
}

func transferTicket(t *testing.T, m *impl.MarketingTicketTransfer, ticketID, from, to string, at time.Time) {
	t.Helper()
	requestID, err := m.StartTransfer(ticketID, from, to, at)
	if err != nil {
		t.Fatalf("StartTransfer(%s -> %s): %v", from, to, err)
	}
	if err := m.VerifyTransferee(ticketID, requestID, true, at.Add(time.Minute)); err != nil {
		t.Fatalf("VerifyTransferee(%s): %v", requestID, err)
	}
	if err := m.CommitTransfer(ticketID, requestID, at.Add(2*time.Minute)); err != nil {
		t.Fatalf("CommitTransfer(%s): %v", requestID, err)
	}
}

func TestIssueTicketCreatesSingleHolder(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	if err := m.IssueTicket("t1", "evt-1", "alice", ticketBase); err != nil {
		t.Fatalf("IssueTicket: %v", err)
	}
	status, err := m.Status("t1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status != impl.TicketSold {
		t.Fatalf("status = %q, want %q", status, impl.TicketSold)
	}
	chain, err := m.HolderChain("t1")
	if err != nil {
		t.Fatalf("HolderChain: %v", err)
	}
	if len(chain) != 1 {
		t.Fatalf("holder chain length = %d, want 1", len(chain))
	}
	if chain[0].HolderID != "alice" || !chain[0].Active || !chain[0].Verified {
		t.Fatalf("first link = %+v, want active verified alice", chain[0])
	}
}

func TestStartTransferEntersVerification(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	requestID, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("StartTransfer: %v", err)
	}
	if requestID == "" {
		t.Fatal("StartTransfer returned an empty request id")
	}
	status, err := m.Status("t1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status != impl.TicketVerifying {
		t.Fatalf("status = %q, want %q", status, impl.TicketVerifying)
	}
	pending, err := m.PendingTransfers("t1")
	if err != nil {
		t.Fatalf("PendingTransfers: %v", err)
	}
	if len(pending) != 1 || pending[0].ToHolderID != "bob" || pending[0].Status != impl.TransferPending {
		t.Fatalf("pending transfers = %+v, want one pending request to bob", pending)
	}
}

func TestStartTransferByNonHolderRejected(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	_, err := m.StartTransfer("t1", "carol", "bob", ticketBase.Add(time.Hour))
	if !errors.Is(err, impl.ErrNotCurrentHolder) {
		t.Fatalf("StartTransfer error = %v, want ErrNotCurrentHolder", err)
	}
}

func TestCommitBeforeVerificationRejected(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	requestID, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("StartTransfer: %v", err)
	}
	err = m.CommitTransfer("t1", requestID, ticketBase.Add(2*time.Hour))
	if !errors.Is(err, impl.ErrVerificationRequired) {
		t.Fatalf("CommitTransfer error = %v, want ErrVerificationRequired", err)
	}
	chain, err := m.HolderChain("t1")
	if err != nil {
		t.Fatalf("HolderChain: %v", err)
	}
	if len(chain) != 1 || chain[0].HolderID != "alice" || !chain[0].Active {
		t.Fatalf("holder chain after rejected commit = %+v, want alice still active", chain)
	}
}

func TestRejectedVerificationKeepsHolder(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	requestID, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("StartTransfer: %v", err)
	}
	err = m.VerifyTransferee("t1", requestID, false, ticketBase.Add(2*time.Hour))
	if !errors.Is(err, impl.ErrVerificationRejected) {
		t.Fatalf("VerifyTransferee error = %v, want ErrVerificationRejected", err)
	}
	status, err := m.Status("t1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status != impl.TicketSold {
		t.Fatalf("status = %q, want %q", status, impl.TicketSold)
	}
	chain, err := m.HolderChain("t1")
	if err != nil {
		t.Fatalf("HolderChain: %v", err)
	}
	if len(chain) != 1 || chain[0].HolderID != "alice" || !chain[0].Active {
		t.Fatalf("holder chain after failed verification = %+v, want alice still active", chain)
	}
}

func TestVerifiedTransferSwitchesHolderAndKeepsChain(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	requestID, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("StartTransfer: %v", err)
	}
	if err := m.VerifyTransferee("t1", requestID, true, ticketBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("VerifyTransferee: %v", err)
	}
	if err := m.CommitTransfer("t1", requestID, ticketBase.Add(3*time.Hour)); err != nil {
		t.Fatalf("CommitTransfer: %v", err)
	}
	status, err := m.Status("t1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status != impl.TicketTransferred {
		t.Fatalf("status = %q, want %q", status, impl.TicketTransferred)
	}
	chain, err := m.HolderChain("t1")
	if err != nil {
		t.Fatalf("HolderChain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("holder chain length = %d, want 2", len(chain))
	}
	if chain[0].HolderID != "alice" || chain[0].Active {
		t.Fatalf("old holder link = %+v, want inactive alice", chain[0])
	}
	if chain[1].HolderID != "bob" || !chain[1].Active || !chain[1].Verified {
		t.Fatalf("new holder link = %+v, want active verified bob", chain[1])
	}
}

func TestAdmitRejectsNonHolder(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	err := m.Admit("t1", "bob", ticketBase.Add(time.Hour))
	if !errors.Is(err, impl.ErrNotCurrentHolder) {
		t.Fatalf("Admit error = %v, want ErrNotCurrentHolder", err)
	}
	if err := m.Admit("t1", "alice", ticketBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("Admit current holder: %v", err)
	}
	status, err := m.Status("t1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status != impl.TicketAdmitted {
		t.Fatalf("status = %q, want %q", status, impl.TicketAdmitted)
	}
}

func TestAdmitUsesTransferredHolder(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	transferTicket(t, m, "t1", "alice", "bob", ticketBase.Add(time.Hour))
	err := m.Admit("t1", "alice", ticketBase.Add(3*time.Hour))
	if !errors.Is(err, impl.ErrNotCurrentHolder) {
		t.Fatalf("Admit old holder error = %v, want ErrNotCurrentHolder", err)
	}
	if err := m.Admit("t1", "bob", ticketBase.Add(4*time.Hour)); err != nil {
		t.Fatalf("Admit new holder: %v", err)
	}
}

func TestAdmittedTicketCannotTransfer(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	if err := m.Admit("t1", "alice", ticketBase.Add(time.Hour)); err != nil {
		t.Fatalf("Admit: %v", err)
	}
	_, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(2*time.Hour))
	if !errors.Is(err, impl.ErrTicketAdmitted) {
		t.Fatalf("StartTransfer error = %v, want ErrTicketAdmitted", err)
	}
}

func TestRefundOnlyToCurrentHolder(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	transferTicket(t, m, "t1", "alice", "bob", ticketBase.Add(time.Hour))
	_, err := m.Refund("t1", "alice", ticketBase.Add(3*time.Hour))
	if !errors.Is(err, impl.ErrNotCurrentHolder) {
		t.Fatalf("Refund old holder error = %v, want ErrNotCurrentHolder", err)
	}
	result, err := m.Refund("t1", "bob", ticketBase.Add(4*time.Hour))
	if err != nil {
		t.Fatalf("Refund current holder: %v", err)
	}
	if result.HolderID != "bob" {
		t.Fatalf("refund holder = %q, want bob", result.HolderID)
	}
	status, err := m.Status("t1")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status != impl.TicketRefunded {
		t.Fatalf("status = %q, want %q", status, impl.TicketRefunded)
	}
}

func TestRefundRevokesPendingTransfers(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	if _, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(time.Hour)); err != nil {
		t.Fatalf("StartTransfer: %v", err)
	}
	result, err := m.Refund("t1", "alice", ticketBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Refund: %v", err)
	}
	if result.RevokedTransfers != 1 {
		t.Fatalf("revoked transfers = %d, want 1", result.RevokedTransfers)
	}
	pending, err := m.PendingTransfers("t1")
	if err != nil {
		t.Fatalf("PendingTransfers: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending transfers after refund = %d, want 0", len(pending))
	}
}

func TestRefundedTicketCannotAdmitOrTransfer(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	issueTicket(t, m, "t1", "alice")
	if _, err := m.Refund("t1", "alice", ticketBase.Add(time.Hour)); err != nil {
		t.Fatalf("Refund: %v", err)
	}
	if err := m.Admit("t1", "alice", ticketBase.Add(2*time.Hour)); !errors.Is(err, impl.ErrTicketRefunded) {
		t.Fatalf("Admit error = %v, want ErrTicketRefunded", err)
	}
	if _, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrTicketRefunded) {
		t.Fatalf("StartTransfer error = %v, want ErrTicketRefunded", err)
	}
}

func TestTransferWindowEnforced(t *testing.T) {
	m := newTicketBook(t, 100, 3)
	if err := m.SetTransferWindow("evt-1", ticketBase, ticketBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("SetTransferWindow: %v", err)
	}
	issueTicket(t, m, "t1", "alice")
	_, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(3*time.Hour))
	if !errors.Is(err, impl.ErrTransferWindowClosed) {
		t.Fatalf("StartTransfer outside window error = %v, want ErrTransferWindowClosed", err)
	}
	if _, err := m.StartTransfer("t1", "alice", "bob", ticketBase.Add(time.Hour)); err != nil {
		t.Fatalf("StartTransfer inside window: %v", err)
	}
}

func TestTransferCountLimit(t *testing.T) {
	m := newTicketBook(t, 100, 2)
	issueTicket(t, m, "t1", "alice")
	transferTicket(t, m, "t1", "alice", "bob", ticketBase.Add(time.Hour))
	transferTicket(t, m, "t1", "bob", "carol", ticketBase.Add(4*time.Hour))
	_, err := m.StartTransfer("t1", "carol", "dave", ticketBase.Add(7*time.Hour))
	if !errors.Is(err, impl.ErrTransferLimitExceeded) {
		t.Fatalf("StartTransfer error = %v, want ErrTransferLimitExceeded", err)
	}
}

func TestEventTicketQuota(t *testing.T) {
	m := newTicketBook(t, 2, 3)
	issueTicket(t, m, "t1", "alice")
	issueTicket(t, m, "t2", "bob")
	err := m.IssueTicket("t3", "evt-1", "carol", ticketBase)
	if !errors.Is(err, impl.ErrTicketQuotaExceeded) {
		t.Fatalf("IssueTicket error = %v, want ErrTicketQuotaExceeded", err)
	}
}
