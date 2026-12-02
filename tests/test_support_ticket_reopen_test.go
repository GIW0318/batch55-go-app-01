package task

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	impl "gsb/batch55-go-app-support-06"
)

func mustRegister(t *testing.T, s *impl.SupportTicketReopen, ticketID, owner, resolution string, closedAt int64) *impl.TicketSegment {
	t.Helper()
	seg, err := s.RegisterClosedTicket(ticketID, owner, resolution, closedAt)
	if err != nil {
		t.Fatalf("register closed ticket: %v", err)
	}
	return seg
}

func mustRequest(t *testing.T, s *impl.SupportTicketReopen, ticketID, requester, reason string) *impl.ReopenRequest {
	t.Helper()
	req, err := s.RequestReopen(ticketID, requester, reason)
	if err != nil {
		t.Fatalf("request reopen: %v", err)
	}
	return req
}

func mustApprove(t *testing.T, s *impl.SupportTicketReopen, requestID, approver string) *impl.ReopenRequest {
	t.Helper()
	req, err := s.ApproveReopen(requestID, approver)
	if err != nil {
		t.Fatalf("approve reopen: %v", err)
	}
	return req
}

func mustOpen(t *testing.T, s *impl.SupportTicketReopen, ticketID, owner string, now int64) *impl.TicketSegment {
	t.Helper()
	seg, err := s.OpenSegment(ticketID, owner, now)
	if err != nil {
		t.Fatalf("open segment: %v", err)
	}
	return seg
}

func mustClose(t *testing.T, s *impl.SupportTicketReopen, ticketID, resolution string, now int64) *impl.TicketSegment {
	t.Helper()
	seg, err := s.CloseSegment(ticketID, resolution, now)
	if err != nil {
		t.Fatalf("close segment: %v", err)
	}
	return seg
}

func TestRegisterClosedTicketCreatesArchivedSegment(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	seg := mustRegister(t, s, "T1", "alice", "问题已解决", 100)
	if seg.Index != 1 || seg.TicketID != "T1" || seg.Owner != "alice" {
		t.Fatalf("unexpected first segment: %+v", seg)
	}
	if seg.Resolution != "问题已解决" || seg.ClosedAt != 100 || seg.SLABegin != 100 {
		t.Fatalf("resolution or clock fields wrong: %+v", seg)
	}
	if !seg.ReadOnly || seg.Status != impl.SegmentArchived {
		t.Fatalf("first segment must be archived read-only: %+v", seg)
	}
	if got := s.ReopenCount("T1"); got != 0 {
		t.Fatalf("new ticket reopen count = %d, want 0", got)
	}
}

func TestRequestReopenRequiresClosedTicket(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	if _, err := s.RequestReopen("missing", "bob", "再处理"); !errors.Is(err, impl.ErrNotFound) {
		t.Fatalf("missing ticket error = %v, want ErrNotFound", err)
	}
	mustRegister(t, s, "T1", "alice", "done", 100)
	if _, err := s.RequestReopen("", "bob", "再处理"); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty ticket error = %v, want ErrInvalidArgument", err)
	}
	req := mustRequest(t, s, "T1", "bob", "客户补充材料")
	if req.Status != impl.ReopenPending || req.TicketID != "T1" || req.Requester != "bob" {
		t.Fatalf("unexpected request: %+v", req)
	}
}

func TestApproveReopenTransitionsOnlyOnce(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "done", 100)
	req := mustRequest(t, s, "T1", "bob", "客户补充材料")
	appr := mustApprove(t, s, req.ID, "team-lead")
	if appr.Status != impl.ReopenApproved {
		t.Fatalf("approved request status = %q, want approved", appr.Status)
	}
	if got := s.ReopenCount("T1"); got != 1 {
		t.Fatalf("reopen count = %d, want 1", got)
	}
	if _, err := s.ApproveReopen(req.ID, "team-lead"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second approve error = %v, want ErrInvalidState", err)
	}
	if got := s.ReopenCount("T1"); got != 1 {
		t.Fatalf("reopen count after second approve = %d, want 1", got)
	}
}

func TestOpenSegmentAppendsAndInheritsHistoryReadOnly(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "原始结论", 100)
	req := mustRequest(t, s, "T1", "bob", "客户补充材料")
	mustApprove(t, s, req.ID, "team-lead")
	seg := mustOpen(t, s, "T1", "bob", 500)
	if seg.Index != 2 || seg.Owner != "bob" || seg.Status != impl.SegmentActive {
		t.Fatalf("unexpected reopened segment: %+v", seg)
	}
	if seg.ReadOnly || seg.SLABegin != 500 || seg.StartedAt != 500 || seg.ClosedAt != 0 {
		t.Fatalf("new segment clock/read-only wrong: %+v", seg)
	}
	segs, err := s.Segments("T1")
	if err != nil {
		t.Fatalf("segments: %v", err)
	}
	if len(segs) != 2 {
		t.Fatalf("segment count = %d, want 2", len(segs))
	}
	if segs[0].Resolution != "原始结论" || segs[0].Owner != "alice" || !segs[0].ReadOnly {
		t.Fatalf("archived segment was rewritten: %+v", segs[0])
	}
	hist, err := s.History("T1")
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(hist) != 2 || hist[0].Active || !hist[1].Active {
		t.Fatalf("unexpected history activity: %+v", hist)
	}
	if !hist[0].ReadOnly || hist[1].ReadOnly {
		t.Fatalf("unexpected history read-only flags: %+v", hist)
	}
}

func TestOpenSegmentRejectsSameOwner(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "done", 100)
	req := mustRequest(t, s, "T1", "bob", "客户补充材料")
	mustApprove(t, s, req.ID, "team-lead")
	if _, err := s.OpenSegment("T1", "alice", 500); !errors.Is(err, impl.ErrSameOwner) {
		t.Fatalf("same owner error = %v, want ErrSameOwner", err)
	}
	if _, err := s.OpenSegment("T1", "", 500); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty owner error = %v, want ErrInvalidArgument", err)
	}
	seg := mustOpen(t, s, "T1", "bob", 500)
	if seg.Owner != "bob" {
		t.Fatalf("owner = %q, want bob", seg.Owner)
	}
}

func TestAssignOwnerChangesActiveOwner(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "done", 100)
	req := mustRequest(t, s, "T1", "bob", "客户补充材料")
	mustApprove(t, s, req.ID, "team-lead")
	mustOpen(t, s, "T1", "bob", 500)
	if err := s.AssignOwner("T1", ""); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty owner error = %v, want ErrInvalidArgument", err)
	}
	if err := s.AssignOwner("T1", "bob"); !errors.Is(err, impl.ErrSameOwner) {
		t.Fatalf("same owner error = %v, want ErrSameOwner", err)
	}
	if err := s.AssignOwner("T1", "carol"); err != nil {
		t.Fatalf("assign owner: %v", err)
	}
	segs, err := s.Segments("T1")
	if err != nil {
		t.Fatalf("segments: %v", err)
	}
	if segs[1].Owner != "carol" {
		t.Fatalf("active owner = %q, want carol", segs[1].Owner)
	}
	if err := s.AssignOwner("NOPE", "dave"); !errors.Is(err, impl.ErrNotFound) {
		t.Fatalf("missing ticket error = %v, want ErrNotFound", err)
	}
}

func TestCloseSegmentRequiresResolutionAndReopensClosedTicket(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "done", 100)
	req := mustRequest(t, s, "T1", "bob", "客户补充材料")
	mustApprove(t, s, req.ID, "team-lead")
	mustOpen(t, s, "T1", "bob", 500)
	if _, err := s.CloseSegment("T1", "", 600); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty resolution error = %v, want ErrInvalidArgument", err)
	}
	seg := mustClose(t, s, "T1", "第二次处理完成", 600)
	if seg.Status != impl.SegmentArchived || !seg.ReadOnly || seg.ClosedAt != 600 {
		t.Fatalf("closed segment wrong: %+v", seg)
	}
	if _, err := s.OpenSegment("T1", "carol", 700); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("open after close error = %v, want ErrInvalidState", err)
	}
	next := mustRequest(t, s, "T1", "bob", "再次重开")
	if next.Status != impl.ReopenPending {
		t.Fatalf("request after close status = %q, want pending", next.Status)
	}
}

func TestReopenLimitEscalatesToSupervisor(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "done", 100)
	owners := []string{"bob", "carol", "dave"}
	for i, owner := range owners {
		req := mustRequest(t, s, "T1", "customer", fmt.Sprintf("第%d次", i+1))
		mustApprove(t, s, req.ID, "team-lead")
		mustOpen(t, s, "T1", owner, int64(500+i*100))
		mustClose(t, s, "T1", "处理完成", int64(600+i*100))
	}
	req := mustRequest(t, s, "T1", "customer", "第四次")
	if req.Status != impl.ReopenEscalated {
		t.Fatalf("fourth request status = %q, want escalated", req.Status)
	}
	if _, err := s.ApproveReopen(req.ID, "team-lead"); !errors.Is(err, impl.ErrReopenLimit) {
		t.Fatalf("approve escalated error = %v, want ErrReopenLimit", err)
	}
	segs, err := s.Segments("T1")
	if err != nil {
		t.Fatalf("segments: %v", err)
	}
	if len(segs) != 4 {
		t.Fatalf("segment count = %d, want 4", len(segs))
	}
	if got := s.ReopenCount("T1"); got != impl.MaxReopenPerTicket {
		t.Fatalf("reopen count = %d, want %d", got, impl.MaxReopenPerTicket)
	}
}

func TestSegmentsReturnsCopy(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "原始结论", 100)
	segs, err := s.Segments("T1")
	if err != nil {
		t.Fatalf("segments: %v", err)
	}
	segs[0].Owner = "mallory"
	segs[0].Resolution = "被篡改"
	again, err := s.Segments("T1")
	if err != nil {
		t.Fatalf("segments again: %v", err)
	}
	if again[0].Owner != "alice" || again[0].Resolution != "原始结论" {
		t.Fatalf("stored segment changed through returned copy: %+v", again[0])
	}
}

func TestHistoryOrdersSegments(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "第一段", 100)
	req1 := mustRequest(t, s, "T1", "customer", "重开一")
	mustApprove(t, s, req1.ID, "lead")
	mustOpen(t, s, "T1", "bob", 200)
	mustClose(t, s, "T1", "第二段", 300)
	req2 := mustRequest(t, s, "T1", "customer", "重开二")
	mustApprove(t, s, req2.ID, "lead")
	mustOpen(t, s, "T1", "carol", 400)
	hist, err := s.History("T1")
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(hist) != 3 {
		t.Fatalf("history length = %d, want 3", len(hist))
	}
	for i, view := range hist {
		if view.Index != i+1 {
			t.Fatalf("history[%d] index = %d, want %d", i, view.Index, i+1)
		}
	}
	if hist[0].Resolution != "第一段" || hist[1].Resolution != "第二段" {
		t.Fatalf("history resolutions wrong: %+v", hist)
	}
	if hist[0].Active || hist[1].Active || !hist[2].Active {
		t.Fatalf("history active flags wrong: %+v", hist)
	}
}

func TestConcurrentApproveCreatesSingleReopen(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "done", 100)
	req := mustRequest(t, s, "T1", "bob", "并发审批")
	var wg sync.WaitGroup
	var ok int32
	var bad int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.ApproveReopen(req.ID, "lead"); err == nil {
				atomic.AddInt32(&ok, 1)
			} else {
				atomic.AddInt32(&bad, 1)
			}
		}()
	}
	wg.Wait()
	if ok != 1 || bad != 7 {
		t.Fatalf("concurrent approve ok=%d bad=%d, want 1 and 7", ok, bad)
	}
	if got := s.ReopenCount("T1"); got != 1 {
		t.Fatalf("reopen count = %d, want 1", got)
	}
}

func TestSnapshotRestoreKeepsSegmentsAndCount(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "原始结论", 100)
	req := mustRequest(t, s, "T1", "bob", "重开")
	mustApprove(t, s, req.ID, "lead")
	mustOpen(t, s, "T1", "bob", 500)
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewSupportTicketReopen()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.ReopenCount("T1"); got != 1 {
		t.Fatalf("restored reopen count = %d, want 1", got)
	}
	segs, err := restored.Segments("T1")
	if err != nil {
		t.Fatalf("restored segments: %v", err)
	}
	if len(segs) != 2 || segs[1].Owner != "bob" || segs[1].SLABegin != 500 {
		t.Fatalf("restored segments wrong: %+v", segs)
	}
	if segs[0].Resolution != "原始结论" || !segs[0].ReadOnly {
		t.Fatalf("restored archived segment wrong: %+v", segs[0])
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	if err := s.Restore([]byte("{not a snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}

func TestOpenSegmentRequiresApprovedRequest(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "done", 100)
	req := mustRequest(t, s, "T1", "bob", "尚未审批")
	if _, err := s.OpenSegment("T1", "bob", 500); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("open before approval error = %v, want ErrInvalidState", err)
	}
	mustApprove(t, s, req.ID, "lead")
	seg := mustOpen(t, s, "T1", "bob", 500)
	if seg.Index != 2 || seg.Owner != "bob" {
		t.Fatalf("unexpected segment after approval: %+v", seg)
	}
}

func TestPendingReopensCountsOnlyPending(t *testing.T) {
	s := impl.NewSupportTicketReopen()
	mustRegister(t, s, "T1", "alice", "done", 100)
	if got := s.PendingReopens("T1"); got != 0 {
		t.Fatalf("initial pending = %d, want 0", got)
	}
	req := mustRequest(t, s, "T1", "bob", "重开")
	if got := s.PendingReopens("T1"); got != 1 {
		t.Fatalf("pending after request = %d, want 1", got)
	}
	mustApprove(t, s, req.ID, "lead")
	if got := s.PendingReopens("T1"); got != 0 {
		t.Fatalf("pending after approve = %d, want 0", got)
	}
	mustOpen(t, s, "T1", "bob", 500)
	mustClose(t, s, "T1", "done again", 600)
	mustRequest(t, s, "T1", "bob", "再次重开")
	if got := s.PendingReopens("T1"); got != 1 {
		t.Fatalf("pending after second request = %d, want 1", got)
	}
}
