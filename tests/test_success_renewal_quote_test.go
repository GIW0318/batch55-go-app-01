package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-success-06"
)

func setupTierQuote(t *testing.T, s *impl.SuccessRenewalQuote, discountPct int) *impl.QuoteVersion {
	t.Helper()
	if err := s.RegisterCustomer("CU1", "甲公司"); err != nil {
		t.Fatalf("register customer: %v", err)
	}
	v, err := s.DraftQuote("Q1", "CU1", 100000, discountPct, 1000)
	if err != nil {
		t.Fatalf("draft quote: %v", err)
	}
	return v
}

func TestDraftQuoteCreatesFirstVersionAndTier(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	v := setupTierQuote(t, s, 10)
	if v.Version != 1 || v.Amount != 100000 || v.DiscountPct != 10 || v.Tier != 1 {
		t.Fatalf("unexpected quote version: %+v", v)
	}
	if v.Status != impl.QuoteDraft || v.CustomerName != "甲公司" || v.CreatedAt != 1000 {
		t.Fatalf("quote header wrong: %+v", v)
	}
	if v.ValidUntil != 0 {
		t.Fatalf("draft valid until = %d, want 0", v.ValidUntil)
	}
	if cur, err := s.CurrentVersion("Q1"); err != nil || cur != 1 {
		t.Fatalf("current version = %d err=%v, want 1", cur, err)
	}
	if _, err := s.DraftQuote("Q2", "CU1", 0, 10, 1000); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("zero amount error = %v, want ErrInvalidArgument", err)
	}
	if _, err := s.DraftQuote("Q2", "CU1", 100000, 60, 1000); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("bad discount error = %v, want ErrInvalidArgument", err)
	}
}

func TestDiscountTierBoundaries(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	cases := []struct {
		pct  int
		want int
	}{
		{0, 1}, {10, 1}, {11, 2}, {20, 2}, {21, 3}, {50, 3},
	}
	for _, tc := range cases {
		if got := s.TierForDiscount(tc.pct); got != tc.want {
			t.Fatalf("TierForDiscount(%d) = %d, want %d", tc.pct, got, tc.want)
		}
	}
}

func TestTierOneSendWithoutApproval(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 8)
	if err := s.Send("Q1", 1, 1000); err != nil {
		t.Fatalf("send tier one: %v", err)
	}
	v, err := s.Version("Q1", 1)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if v.Status != impl.QuoteSent || v.ValidUntil != 1000+30*86400 {
		t.Fatalf("sent version wrong: %+v", v)
	}
	if _, err := s.ApprovalFor("Q1", 1); !errors.Is(err, impl.ErrApprovalRequired) {
		t.Fatalf("tier one approval error = %v, want ErrApprovalRequired", err)
	}
}

func TestCrossTierWrongRoleRejected(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 15)
	if _, err := s.SubmitApproval("Q1", 1, "finance_director"); !errors.Is(err, impl.ErrRoleNotAllowed) {
		t.Fatalf("wrong role error = %v, want ErrRoleNotAllowed", err)
	}
	v, err := s.Version("Q1", 1)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if v.Status != impl.QuoteDraft {
		t.Fatalf("wrong role approval changed status to %q", v.Status)
	}
	if _, err := s.ApprovalFor("Q1", 1); !errors.Is(err, impl.ErrApprovalRequired) {
		t.Fatalf("approval record error = %v, want ErrApprovalRequired", err)
	}
}

func TestCrossTierCorrectRoleApproves(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 15)
	appr, err := s.SubmitApproval("Q1", 1, "sales_manager")
	if err != nil {
		t.Fatalf("submit approval: %v", err)
	}
	if appr.QuoteID != "Q1" || appr.Version != 1 || appr.Tier != 2 || appr.Role != "sales_manager" || !appr.Approved {
		t.Fatalf("unexpected approval: %+v", appr)
	}
	v, err := s.Version("Q1", 1)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if v.Status != impl.QuoteApproved {
		t.Fatalf("approved version status = %q", v.Status)
	}
	got, err := s.ApprovalFor("Q1", 1)
	if err != nil {
		t.Fatalf("approval for: %v", err)
	}
	if got.Role != "sales_manager" || got.Version != 1 {
		t.Fatalf("stored approval wrong: %+v", got)
	}
}

func TestSendCrossTierWithoutApprovalRejected(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 21)
	if err := s.Send("Q1", 1, 1000); !errors.Is(err, impl.ErrApprovalRequired) {
		t.Fatalf("send without approval error = %v, want ErrApprovalRequired", err)
	}
	v, err := s.Version("Q1", 1)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if v.Status != impl.QuoteDraft || v.ValidUntil != 0 {
		t.Fatalf("rejected send changed version: %+v", v)
	}
}

func TestSendSetsThirtyDayValidity(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	if err := s.RegisterCustomer("CU1", "甲公司"); err != nil {
		t.Fatalf("register customer: %v", err)
	}
	if _, err := s.DraftQuote("Q1", "CU1", 50000, 5, 5000); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if err := s.Send("Q1", 1, 5000); err != nil {
		t.Fatalf("send: %v", err)
	}
	v, err := s.Version("Q1", 1)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if v.ValidUntil != 5000+30*86400 {
		t.Fatalf("valid until = %d, want %d", v.ValidUntil, 5000+30*86400)
	}
	if v.CreatedAt != 5000 || v.Status != impl.QuoteSent {
		t.Fatalf("sent version wrong: %+v", v)
	}
}

func TestSendRejectsNonCurrentVersion(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 10)
	if _, err := s.DraftQuote("Q1", "CU1", 90000, 10, 2000); err != nil {
		t.Fatalf("draft second version: %v", err)
	}
	cur, err := s.CurrentVersion("Q1")
	if err != nil || cur != 1 {
		t.Fatalf("current version = %d err=%v, want 1", cur, err)
	}
	if err := s.Send("Q1", 2, 2000); !errors.Is(err, impl.ErrNotCurrent) {
		t.Fatalf("send non-current error = %v, want ErrNotCurrent", err)
	}
	if err := s.Send("Q1", 1, 2000); err != nil {
		t.Fatalf("send current: %v", err)
	}
}

func TestReviseAmountRejectedAfterSend(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 10)
	if err := s.ReviseAmount("Q1", 1, 120000); err != nil {
		t.Fatalf("revise draft amount: %v", err)
	}
	v, err := s.Version("Q1", 1)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if v.Amount != 120000 {
		t.Fatalf("revised amount = %d, want 120000", v.Amount)
	}
	if err := s.Send("Q1", 1, 1000); err != nil {
		t.Fatalf("send: %v", err)
	}
	if err := s.ReviseAmount("Q1", 1, 130000); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("revise sent amount error = %v, want ErrImmutable", err)
	}
	v, err = s.Version("Q1", 1)
	if err != nil {
		t.Fatalf("version after revise: %v", err)
	}
	if v.Amount != 120000 {
		t.Fatalf("sent amount changed to %d", v.Amount)
	}
}

func TestSupersedeMovesCurrentPointer(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 10)
	if _, err := s.DraftQuote("Q1", "CU1", 90000, 10, 2000); err != nil {
		t.Fatalf("draft second version: %v", err)
	}
	if err := s.Supersede("Q1", 2); err != nil {
		t.Fatalf("supersede: %v", err)
	}
	cur, err := s.CurrentVersion("Q1")
	if err != nil || cur != 2 {
		t.Fatalf("current version = %d err=%v, want 2", cur, err)
	}
	old, err := s.Version("Q1", 1)
	if err != nil {
		t.Fatalf("old version: %v", err)
	}
	if old.Status != impl.QuoteSuperseded {
		t.Fatalf("old version status = %q, want superseded", old.Status)
	}
	if old.Amount != 100000 {
		t.Fatalf("supersede rewrote old amount: %d", old.Amount)
	}
}

func TestAcceptOldVersionRejectedWithCurrent(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 10)
	if err := s.Send("Q1", 1, 1000); err != nil {
		t.Fatalf("send first version: %v", err)
	}
	if _, err := s.DraftQuote("Q1", "CU1", 90000, 10, 2000); err != nil {
		t.Fatalf("draft second version: %v", err)
	}
	if err := s.Supersede("Q1", 2); err != nil {
		t.Fatalf("supersede: %v", err)
	}
	_, err := s.Accept("Q1", 1, 3000)
	if err == nil {
		t.Fatalf("accept superseded version succeeded")
	}
	var sup *impl.SupersededError
	if !errors.As(err, &sup) {
		t.Fatalf("accept error = %v, want SupersededError", err)
	}
	if sup.CurrentVersion != 2 {
		t.Fatalf("superseded current version = %d, want 2", sup.CurrentVersion)
	}
	if got := s.ContractCount("Q1"); got != 0 {
		t.Fatalf("contract count = %d, want 0", got)
	}
}

func TestAcceptCreatesSingleContract(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 10)
	if err := s.Send("Q1", 1, 1000); err != nil {
		t.Fatalf("send: %v", err)
	}
	first, err := s.Accept("Q1", 1, 2000)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if first.ID != "CT-Q1-v1" || first.QuoteVersion != 1 || first.CustomerID != "CU1" || first.Amount != 100000 {
		t.Fatalf("unexpected contract: %+v", first)
	}
	second, err := s.Accept("Q1", 1, 2500)
	if err != nil {
		t.Fatalf("second accept: %v", err)
	}
	if second.ID != first.ID || second.QuoteVersion != 1 {
		t.Fatalf("second accept returned another contract: %+v vs %+v", second, first)
	}
	if got := s.ContractCount("Q1"); got != 1 {
		t.Fatalf("contract count = %d, want 1", got)
	}
	bound, err := s.ContractFor("Q1")
	if err != nil {
		t.Fatalf("contract for: %v", err)
	}
	if bound.ID != first.ID {
		t.Fatalf("bound contract = %+v", bound)
	}
	v, err := s.Version("Q1", 1)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if v.Status != impl.QuoteAccepted {
		t.Fatalf("accepted version status = %q", v.Status)
	}
}

func TestConcurrentAcceptSingleContract(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 10)
	if err := s.Send("Q1", 1, 1000); err != nil {
		t.Fatalf("send: %v", err)
	}
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := s.Accept("Q1", 1, 2000)
			if err != nil {
				errs <- err
				return
			}
			ids <- c.ID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent accept error: %v", err)
	}
	var first string
	count := 0
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatalf("different contract ids: %q and %q", first, id)
		}
		count++
	}
	if count != 8 {
		t.Fatalf("successful accepts = %d, want 8", count)
	}
	if got := s.ContractCount("Q1"); got != 1 {
		t.Fatalf("contract count = %d, want 1", got)
	}
}

func TestSnapshotTermsIncludesApprovalsAndBinding(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 15)
	if _, err := s.SubmitApproval("Q1", 1, "sales_manager"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if err := s.Send("Q1", 1, 1000); err != nil {
		t.Fatalf("send: %v", err)
	}
	if _, err := s.Accept("Q1", 1, 2000); err != nil {
		t.Fatalf("accept: %v", err)
	}
	terms, err := s.SnapshotTerms("Q1")
	if err != nil {
		t.Fatalf("snapshot terms: %v", err)
	}
	if terms.QuoteID != "Q1" || terms.CurrentVersion != 1 {
		t.Fatalf("terms header wrong: %+v", terms)
	}
	if len(terms.Versions) != 1 || terms.Versions[0].Tier != 2 {
		t.Fatalf("terms versions wrong: %+v", terms.Versions)
	}
	if len(terms.Approvals) != 1 {
		t.Fatalf("approval count = %d, want 1", len(terms.Approvals))
	}
	appr := terms.Approvals[0]
	if appr.Version != 1 || appr.Tier != 2 || appr.Role != "sales_manager" || !appr.Approved {
		t.Fatalf("terms approval wrong: %+v", appr)
	}
	if terms.Contract == nil || terms.Contract.QuoteVersion != 1 || terms.Contract.Amount != 100000 {
		t.Fatalf("terms contract wrong: %+v", terms.Contract)
	}
}

func TestApprovalTiedToVersion(t *testing.T) {
	s := impl.NewSuccessRenewalQuote()
	setupTierQuote(t, s, 15)
	if _, err := s.SubmitApproval("Q1", 1, "sales_manager"); err != nil {
		t.Fatalf("approve first version: %v", err)
	}
	if err := s.Send("Q1", 1, 1000); err != nil {
		t.Fatalf("send first version: %v", err)
	}
	if _, err := s.DraftQuote("Q1", "CU1", 90000, 15, 2000); err != nil {
		t.Fatalf("draft second version: %v", err)
	}
	if err := s.Supersede("Q1", 2); err != nil {
		t.Fatalf("supersede: %v", err)
	}
	if err := s.Send("Q1", 2, 2000); !errors.Is(err, impl.ErrApprovalRequired) {
		t.Fatalf("send second version error = %v, want ErrApprovalRequired", err)
	}
	if _, err := s.SubmitApproval("Q1", 2, "sales_manager"); err != nil {
		t.Fatalf("approve second version: %v", err)
	}
	if err := s.Send("Q1", 2, 2000); err != nil {
		t.Fatalf("send approved second version: %v", err)
	}
}
