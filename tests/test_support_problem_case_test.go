package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-support-04"
)

func mustOpenProblem(t *testing.T, s *impl.SupportProblemCase, id string) {
	t.Helper()
	if err := s.OpenProblem(id, "problem "+id); err != nil {
		t.Fatalf("OpenProblem(%q): %v", id, err)
	}
}

func mustAdvanceToFixVerifying(t *testing.T, s *impl.SupportProblemCase, id string) {
	t.Helper()
	if err := s.ConfirmRootCause(id); err != nil {
		t.Fatalf("ConfirmRootCause(%q): %v", id, err)
	}
	if err := s.VerifyFix(id); err != nil {
		t.Fatalf("VerifyFix(%q): %v", id, err)
	}
}

func findLink(t *testing.T, links []impl.ProblemLink, ticketID string) impl.ProblemLink {
	t.Helper()
	for _, link := range links {
		if link.TicketID == ticketID {
			return link
		}
	}
	t.Fatalf("link for ticket %q not found", ticketID)
	return impl.ProblemLink{}
}

func TestOpenProblemStartsInvestigating(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	status, err := s.ProblemStatus("P-1")
	if err != nil {
		t.Fatalf("ProblemStatus: %v", err)
	}
	if status != impl.ProblemInvestigating {
		t.Fatalf("status = %q, want %q", status, impl.ProblemInvestigating)
	}
	if err := s.OpenProblem("P-1", "duplicate title"); !errors.Is(err, impl.ErrProblemExists) {
		t.Fatalf("duplicate OpenProblem err = %v, want ErrProblemExists", err)
	}
}

func TestLinkRequiresProblemAndRecordsLink(t *testing.T) {
	s := impl.NewSupportProblemCase()
	if err := s.Link("P-missing", "T-1"); !errors.Is(err, impl.ErrProblemNotFound) {
		t.Fatalf("Link missing problem err = %v, want ErrProblemNotFound", err)
	}
	mustOpenProblem(t, s, "P-1")
	if err := s.Link("P-1", "T-1"); err != nil {
		t.Fatalf("Link: %v", err)
	}
	links, err := s.Links("P-1")
	if err != nil {
		t.Fatalf("Links: %v", err)
	}
	if len(links) != 1 {
		t.Fatalf("len(links) = %d, want 1", len(links))
	}
	if links[0].TicketID != "T-1" || links[0].Status != impl.LinkLinked {
		t.Fatalf("link = %+v, want ticket T-1 in linked state", links[0])
	}
}

func TestLinkUniqueKey(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	if err := s.Link("P-1", "T-1"); err != nil {
		t.Fatalf("Link: %v", err)
	}
	if err := s.Link("P-1", "T-1"); !errors.Is(err, impl.ErrLinkExists) {
		t.Fatalf("duplicate Link err = %v, want ErrLinkExists", err)
	}
	links, err := s.Links("P-1")
	if err != nil {
		t.Fatalf("Links: %v", err)
	}
	if len(links) != 1 {
		t.Fatalf("len(links) = %d, want 1 after duplicate link", len(links))
	}
}

func TestClosedProblemRejectsNewLink(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	if err := s.Link("P-1", "T-1"); err != nil {
		t.Fatalf("Link: %v", err)
	}
	mustAdvanceToFixVerifying(t, s, "P-1")
	if _, err := s.Resolve("P-1"); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if err := s.Close("P-1"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	err := s.Link("P-1", "T-2")
	if !errors.Is(err, impl.ErrProblemClosed) {
		t.Fatalf("Link on closed problem err = %v, want ErrProblemClosed", err)
	}
	links, err := s.Links("P-1")
	if err != nil {
		t.Fatalf("Links: %v", err)
	}
	if len(links) != 1 {
		t.Fatalf("len(links) = %d, want closed problem to retain only original link", len(links))
	}
}

func TestConfirmRootCauseTransition(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	if err := s.ConfirmRootCause("P-1"); err != nil {
		t.Fatalf("ConfirmRootCause: %v", err)
	}
	status, err := s.ProblemStatus("P-1")
	if err != nil {
		t.Fatalf("ProblemStatus: %v", err)
	}
	if status != impl.ProblemRootCauseConfirmed {
		t.Fatalf("status = %q, want %q", status, impl.ProblemRootCauseConfirmed)
	}
	if err := s.ConfirmRootCause("P-1"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("second ConfirmRootCause err = %v, want ErrInvalidTransition", err)
	}
}

func TestVerifyFixRequiresConfirmedRootCause(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	if err := s.VerifyFix("P-1"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("VerifyFix from investigating err = %v, want ErrInvalidTransition", err)
	}
	if err := s.ConfirmRootCause("P-1"); err != nil {
		t.Fatalf("ConfirmRootCause: %v", err)
	}
	if err := s.VerifyFix("P-1"); err != nil {
		t.Fatalf("VerifyFix: %v", err)
	}
	status, err := s.ProblemStatus("P-1")
	if err != nil {
		t.Fatalf("ProblemStatus: %v", err)
	}
	if status != impl.ProblemFixVerifying {
		t.Fatalf("status = %q, want %q", status, impl.ProblemFixVerifying)
	}
}

func TestResolveClosesOnlyOpenUnhandledTickets(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	for _, ticket := range []string{"T-1", "T-2", "T-3", "T-4"} {
		if err := s.Link("P-1", ticket); err != nil {
			t.Fatalf("Link(%s): %v", ticket, err)
		}
	}
	if err := s.MarkTicketHandled("T-2", "customer applied documented workaround"); err != nil {
		t.Fatalf("MarkTicketHandled: %v", err)
	}
	if err := s.ReleaseLink("P-1", "T-4"); err != nil {
		t.Fatalf("ReleaseLink: %v", err)
	}
	mustAdvanceToFixVerifying(t, s, "P-1")
	closed, err := s.Resolve("P-1")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	sort.Strings(closed)
	want := []string{"T-1", "T-3"}
	if len(closed) != len(want) || closed[0] != want[0] || closed[1] != want[1] {
		t.Fatalf("closed = %v, want %v", closed, want)
	}
	conclusion, ok := s.TicketConclusion("T-2")
	if !ok || conclusion != "customer applied documented workaround" {
		t.Fatalf("T-2 conclusion = %q, %v, want preserved individual conclusion", conclusion, ok)
	}
	links, err := s.Links("P-1")
	if err != nil {
		t.Fatalf("Links: %v", err)
	}
	handled := findLink(t, links, "T-2")
	if !handled.Handled || handled.Status != impl.LinkLinked {
		t.Fatalf("T-2 link = %+v, want handled and not closed with problem", handled)
	}
	resolved := findLink(t, links, "T-1")
	if resolved.Status != impl.LinkResolvedWithProblem {
		t.Fatalf("T-1 link status = %q, want %q", resolved.Status, impl.LinkResolvedWithProblem)
	}
	released := findLink(t, links, "T-4")
	if released.Status != impl.LinkReleased {
		t.Fatalf("T-4 link status = %q, want %q", released.Status, impl.LinkReleased)
	}
}

func TestResolveIsIdempotent(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	if err := s.Link("P-1", "T-1"); err != nil {
		t.Fatalf("Link: %v", err)
	}
	mustAdvanceToFixVerifying(t, s, "P-1")
	first, err := s.Resolve("P-1")
	if err != nil {
		t.Fatalf("first Resolve: %v", err)
	}
	second, err := s.Resolve("P-1")
	if err != nil {
		t.Fatalf("second Resolve: %v", err)
	}
	if len(first) != 1 || len(second) != 1 || first[0] != "T-1" || second[0] != "T-1" {
		t.Fatalf("first = %v, second = %v, want both [T-1]", first, second)
	}
	links, err := s.Links("P-1")
	if err != nil {
		t.Fatalf("Links: %v", err)
	}
	if len(links) != 1 {
		t.Fatalf("len(links) = %d, want 1 after repeated resolve", len(links))
	}
}

func TestResolveRequiresFixVerifying(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	if _, err := s.Resolve("P-1"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("Resolve from investigating err = %v, want ErrInvalidTransition", err)
	}
	if err := s.ConfirmRootCause("P-1"); err != nil {
		t.Fatalf("ConfirmRootCause: %v", err)
	}
	if _, err := s.Resolve("P-1"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("Resolve from root cause confirmed err = %v, want ErrInvalidTransition", err)
	}
}

func TestCloseRequiresResolvedAndIsIdempotent(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	if err := s.Close("P-1"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("Close from investigating err = %v, want ErrInvalidTransition", err)
	}
	if err := s.Link("P-1", "T-1"); err != nil {
		t.Fatalf("Link: %v", err)
	}
	mustAdvanceToFixVerifying(t, s, "P-1")
	if _, err := s.Resolve("P-1"); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if err := s.Close("P-1"); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := s.Close("P-1"); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
	status, err := s.ProblemStatus("P-1")
	if err != nil {
		t.Fatalf("ProblemStatus: %v", err)
	}
	if status != impl.ProblemClosed {
		t.Fatalf("status = %q, want %q", status, impl.ProblemClosed)
	}
}

func TestLinksUnknownProblem(t *testing.T) {
	s := impl.NewSupportProblemCase()
	if _, err := s.Links("P-missing"); !errors.Is(err, impl.ErrProblemNotFound) {
		t.Fatalf("Links missing problem err = %v, want ErrProblemNotFound", err)
	}
}

func TestLinkLimitPerProblem(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	for i := 0; i < impl.MaxLinksPerProblem; i++ {
		ticket := fmt.Sprintf("T-%03d", i)
		if err := s.Link("P-1", ticket); err != nil {
			t.Fatalf("Link(%s): %v", ticket, err)
		}
	}
	err := s.Link("P-1", "T-overflow")
	if !errors.Is(err, impl.ErrLinkLimit) {
		t.Fatalf("Link beyond limit err = %v, want ErrLinkLimit", err)
	}
	links, err := s.Links("P-1")
	if err != nil {
		t.Fatalf("Links: %v", err)
	}
	if len(links) != impl.MaxLinksPerProblem {
		t.Fatalf("len(links) = %d, want %d", len(links), impl.MaxLinksPerProblem)
	}
}

func TestResolveAcrossBatches(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	total := impl.ResolveBatchSize + 5
	for i := 0; i < total; i++ {
		ticket := fmt.Sprintf("T-%03d", i)
		if err := s.Link("P-1", ticket); err != nil {
			t.Fatalf("Link(%s): %v", ticket, err)
		}
	}
	if err := s.MarkTicketHandled("T-000", "individually closed"); err != nil {
		t.Fatalf("MarkTicketHandled: %v", err)
	}
	mustAdvanceToFixVerifying(t, s, "P-1")
	closed, err := s.Resolve("P-1")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(closed) != total-1 {
		t.Fatalf("len(closed) = %d, want %d", len(closed), total-1)
	}
	for _, ticket := range closed {
		if ticket == "T-000" {
			t.Fatalf("individually handled ticket T-000 must not appear in closed list: %v", closed)
		}
	}
}

func TestSnapshotRestorePreservesLinksAndConclusions(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	if err := s.Link("P-1", "T-1"); err != nil {
		t.Fatalf("Link: %v", err)
	}
	if err := s.MarkTicketHandled("T-1", "manual fix by support"); err != nil {
		t.Fatalf("MarkTicketHandled: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewSupportProblemCase()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	status, err := restored.ProblemStatus("P-1")
	if err != nil {
		t.Fatalf("restored ProblemStatus: %v", err)
	}
	if status != impl.ProblemInvestigating {
		t.Fatalf("restored status = %q, want %q", status, impl.ProblemInvestigating)
	}
	conclusion, ok := restored.TicketConclusion("T-1")
	if !ok || conclusion != "manual fix by support" {
		t.Fatalf("restored conclusion = %q, %v, want preserved", conclusion, ok)
	}
	links, err := restored.Links("P-1")
	if err != nil {
		t.Fatalf("restored Links: %v", err)
	}
	if len(links) != 1 || !links[0].Handled {
		t.Fatalf("restored links = %+v, want one handled link", links)
	}
}

func TestConcurrentLinkSameTicketCreatesOneLink(t *testing.T) {
	s := impl.NewSupportProblemCase()
	mustOpenProblem(t, s, "P-1")
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- s.Link("P-1", "T-1")
		}()
	}
	wg.Wait()
	close(errs)
	var created, duplicates int
	for err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, impl.ErrLinkExists):
			duplicates++
		default:
			t.Fatalf("unexpected Link error: %v", err)
		}
	}
	if created != 1 || duplicates != workers-1 {
		t.Fatalf("created = %d, duplicates = %d, want 1 and %d", created, duplicates, workers-1)
	}
	links, err := s.Links("P-1")
	if err != nil {
		t.Fatalf("Links: %v", err)
	}
	if len(links) != 1 {
		t.Fatalf("len(links) = %d, want 1", len(links))
	}
}
