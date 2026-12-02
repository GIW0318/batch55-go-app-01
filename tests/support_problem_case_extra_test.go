package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-support-04"
)

func extraOpen(t *testing.T, s *impl.SupportProblemCase, id string) {
	t.Helper()
	if err := s.OpenProblem(id, "problem "+id); err != nil {
		t.Fatalf("OpenProblem(%q): %v", id, err)
	}
}

func extraFixVerifying(t *testing.T, s *impl.SupportProblemCase, id string) {
	t.Helper()
	if err := s.ConfirmRootCause(id); err != nil {
		t.Fatalf("ConfirmRootCause(%q): %v", id, err)
	}
	if err := s.VerifyFix(id); err != nil {
		t.Fatalf("VerifyFix(%q): %v", id, err)
	}
}

func extraLink(t *testing.T, s *impl.SupportProblemCase, problemID, ticketID string) {
	t.Helper()
	if err := s.Link(problemID, ticketID); err != nil {
		t.Fatalf("Link(%q, %q): %v", problemID, ticketID, err)
	}
}

func containsTicket(tickets []string, ticketID string) bool {
	for _, ticket := range tickets {
		if ticket == ticketID {
			return true
		}
	}
	return false
}

func TestExtraMarkHandledWritesConclusionOnceAndFutureLinksInheritIt(t *testing.T) {
	s := impl.NewSupportProblemCase()
	extraOpen(t, s, "P-1")

	if err := s.MarkTicketHandled("T-1", "first individual conclusion"); err != nil {
		t.Fatalf("MarkTicketHandled: %v", err)
	}
	extraLink(t, s, "P-1", "T-1")

	links, err := s.Links("P-1")
	if err != nil {
		t.Fatalf("Links: %v", err)
	}
	if len(links) != 1 || !links[0].Handled || links[0].Conclusion != "first individual conclusion" {
		t.Fatalf("link = %+v, want handled link with inherited conclusion", links[0])
	}

	if err := s.MarkTicketHandled("T-1", "later replacement"); err != nil {
		t.Fatalf("second MarkTicketHandled: %v", err)
	}
	conclusion, ok := s.TicketConclusion("T-1")
	if !ok || conclusion != "first individual conclusion" {
		t.Fatalf("TicketConclusion = %q, %v, want first conclusion preserved", conclusion, ok)
	}
	links, err = s.Links("P-1")
	if err != nil {
		t.Fatalf("Links after second mark: %v", err)
	}
	if links[0].Conclusion != "first individual conclusion" {
		t.Fatalf("link conclusion = %q, want first conclusion preserved", links[0].Conclusion)
	}
}

func TestExtraReleasedLinkStaysInHistoryAndIsNeverBatchClosed(t *testing.T) {
	s := impl.NewSupportProblemCase()
	extraOpen(t, s, "P-1")
	extraLink(t, s, "P-1", "T-1")
	extraLink(t, s, "P-1", "T-2")

	if err := s.ReleaseLink("P-1", "T-2"); err != nil {
		t.Fatalf("ReleaseLink: %v", err)
	}
	if err := s.ReleaseLink("P-1", "T-2"); err != nil {
		t.Fatalf("repeated ReleaseLink: %v", err)
	}

	extraFixVerifying(t, s, "P-1")
	closed, err := s.Resolve("P-1")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(closed) != 1 || closed[0] != "T-1" {
		t.Fatalf("closed = %v, want [T-1]", closed)
	}

	links, err := s.Links("P-1")
	if err != nil {
		t.Fatalf("Links: %v", err)
	}
	if len(links) != 2 {
		t.Fatalf("len(links) = %d, want released link retained in history", len(links))
	}
	for _, link := range links {
		if link.TicketID == "T-2" && link.Status != impl.LinkReleased {
			t.Fatalf("T-2 link = %+v, want released", link)
		}
	}
}

func TestExtraOldTicketIsNotClosedAgainByNewProblem(t *testing.T) {
	s := impl.NewSupportProblemCase()
	extraOpen(t, s, "P-old")
	extraLink(t, s, "P-old", "T-1")
	extraFixVerifying(t, s, "P-old")
	oldClosed, err := s.Resolve("P-old")
	if err != nil {
		t.Fatalf("Resolve(P-old): %v", err)
	}
	if len(oldClosed) != 1 || oldClosed[0] != "T-1" {
		t.Fatalf("P-old closed = %v, want [T-1]", oldClosed)
	}
	if err := s.Close("P-old"); err != nil {
		t.Fatalf("Close(P-old): %v", err)
	}

	if err := s.MarkTicketHandled("T-1", "legacy individual conclusion"); err != nil {
		t.Fatalf("MarkTicketHandled(T-1): %v", err)
	}

	extraOpen(t, s, "P-new")
	extraLink(t, s, "P-new", "T-1")
	extraFixVerifying(t, s, "P-new")
	newClosed, err := s.Resolve("P-new")
	if err != nil {
		t.Fatalf("Resolve(P-new): %v", err)
	}
	if containsTicket(newClosed, "T-1") {
		t.Fatalf("P-new closed = %v, old ticket must not be closed again", newClosed)
	}
	conclusion, ok := s.TicketConclusion("T-1")
	if !ok || conclusion != "legacy individual conclusion" {
		t.Fatalf("T-1 conclusion = %q, %v, want old conclusion preserved", conclusion, ok)
	}
	if err := s.Close("P-old"); err != nil {
		t.Fatalf("repeated Close(P-old): %v", err)
	}
	status, err := s.ProblemStatus("P-old")
	if err != nil {
		t.Fatalf("ProblemStatus(P-old): %v", err)
	}
	if status != impl.ProblemClosed {
		t.Fatalf("P-old status = %q, want closed", status)
	}
}

func TestExtraSnapshotRestorePreservesReleasedAndClosedState(t *testing.T) {
	s := impl.NewSupportProblemCase()
	extraOpen(t, s, "P-closed")
	extraLink(t, s, "P-closed", "T-handled")
	extraLink(t, s, "P-closed", "T-batch")
	if err := s.MarkTicketHandled("T-handled", "manual conclusion"); err != nil {
		t.Fatalf("MarkTicketHandled: %v", err)
	}
	extraFixVerifying(t, s, "P-closed")
	if _, err := s.Resolve("P-closed"); err != nil {
		t.Fatalf("Resolve(P-closed): %v", err)
	}
	if err := s.Close("P-closed"); err != nil {
		t.Fatalf("Close(P-closed): %v", err)
	}

	extraOpen(t, s, "P-released")
	extraLink(t, s, "P-released", "T-released")
	if err := s.ReleaseLink("P-released", "T-released"); err != nil {
		t.Fatalf("ReleaseLink: %v", err)
	}

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewSupportProblemCase()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	closedStatus, err := restored.ProblemStatus("P-closed")
	if err != nil {
		t.Fatalf("restored ProblemStatus(P-closed): %v", err)
	}
	if closedStatus != impl.ProblemClosed {
		t.Fatalf("P-closed status = %q, want closed", closedStatus)
	}
	if err := restored.Link("P-closed", "T-new"); !errors.Is(err, impl.ErrProblemClosed) {
		t.Fatalf("Link on restored closed problem err = %v, want ErrProblemClosed", err)
	}

	links, err := restored.Links("P-closed")
	if err != nil {
		t.Fatalf("restored Links(P-closed): %v", err)
	}
	if len(links) != 2 {
		t.Fatalf("len(P-closed links) = %d, want 2", len(links))
	}
	for _, link := range links {
		switch link.TicketID {
		case "T-handled":
			if !link.Handled || link.Status != impl.LinkLinked || link.Conclusion != "manual conclusion" {
				t.Fatalf("T-handled link = %+v, want handled linked conclusion", link)
			}
		case "T-batch":
			if link.Status != impl.LinkResolvedWithProblem {
				t.Fatalf("T-batch link = %+v, want resolved_with_problem", link)
			}
		}
	}
	releasedLinks, err := restored.Links("P-released")
	if err != nil {
		t.Fatalf("restored Links(P-released): %v", err)
	}
	if len(releasedLinks) != 1 || releasedLinks[0].Status != impl.LinkReleased {
		t.Fatalf("released links = %+v, want released history", releasedLinks)
	}

	replayed, err := restored.Resolve("P-closed")
	if err != nil {
		t.Fatalf("restored Resolve(P-closed): %v", err)
	}
	if len(replayed) != 1 || replayed[0] != "T-batch" {
		t.Fatalf("restored replayed closed = %v, want [T-batch]", replayed)
	}

	extraOpen(t, restored, "P-check")
	extraLink(t, restored, "P-check", "T-batch")
	extraFixVerifying(t, restored, "P-check")
	if closed, err := restored.Resolve("P-check"); err != nil {
		t.Fatalf("Resolve(P-check): %v", err)
	} else if containsTicket(closed, "T-batch") {
		t.Fatalf("P-check closed = %v, restored closed-ticket ledger was lost", closed)
	}
}

func TestExtraDifferentProblemsClaimSharedTicketOnlyOnce(t *testing.T) {
	const problems = 8
	s := impl.NewSupportProblemCase()
	for i := 0; i < problems; i++ {
		id := fmt.Sprintf("P-%d", i)
		extraOpen(t, s, id)
		extraLink(t, s, id, "T-shared")
		extraFixVerifying(t, s, id)
	}

	results := make([]([]string), 0, problems)
	results = make([][]string, problems)
	var wg sync.WaitGroup
	for i := 0; i < problems; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			closed, err := s.Resolve(fmt.Sprintf("P-%d", index))
			if err != nil {
				t.Errorf("Resolve(P-%d): %v", index, err)
				return
			}
			results[index] = closed
		}(i)
	}
	wg.Wait()

	claims := 0
	for _, closed := range results {
		if containsTicket(closed, "T-shared") {
			claims++
		}
	}
	if claims != 1 {
		t.Fatalf("shared ticket was claimed by %d problems, want exactly 1: %v", claims, results)
	}
}

func TestExtraConcurrentResolveSameProblemIsIdempotent(t *testing.T) {
	const workers = 8
	s := impl.NewSupportProblemCase()
	extraOpen(t, s, "P-1")
	for i := 0; i < impl.ResolveBatchSize+5; i++ {
		extraLink(t, s, "P-1", fmt.Sprintf("T-%03d", i))
	}
	extraFixVerifying(t, s, "P-1")

	results := make([][]string, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			closed, err := s.Resolve("P-1")
			if err != nil {
				t.Errorf("Resolve: %v", err)
				return
			}
			results[index] = closed
		}(i)
	}
	wg.Wait()

	if len(results[0]) != impl.ResolveBatchSize+5 {
		t.Fatalf("first result has %d tickets, want %d", len(results[0]), impl.ResolveBatchSize+5)
	}
	for i := 1; i < workers; i++ {
		if len(results[i]) != len(results[0]) {
			t.Fatalf("result %d = %v, want same first-closed list %v", i, results[i], results[0])
		}
		for j := range results[0] {
			if results[i][j] != results[0][j] {
				t.Fatalf("result %d = %v, want same first-closed list %v", i, results[i], results[0])
			}
		}
	}
}
