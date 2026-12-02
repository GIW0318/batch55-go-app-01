package task

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch55-go-app-support-03"
)

func mustOpenTicket(t *testing.T, svc *impl.SupportTicketMergeSplit, id string, sla int64) *impl.Ticket {
	t.Helper()
	tk, err := svc.OpenTicket(id, "subject-"+id, 1000, sla)
	if err != nil {
		t.Fatalf("OpenTicket(%q): %v", id, err)
	}
	if tk == nil {
		t.Fatalf("OpenTicket(%q) returned nil ticket", id)
	}
	return tk
}

func mustAppendMessage(t *testing.T, svc *impl.SupportTicketMergeSplit, ticketID, body string, at int64) *impl.Message {
	t.Helper()
	msg, err := svc.AppendMessage(ticketID, body, at)
	if err != nil {
		t.Fatalf("AppendMessage(%q): %v", ticketID, err)
	}
	if msg == nil {
		t.Fatalf("AppendMessage(%q) returned nil message", ticketID)
	}
	return msg
}

func mustOpenMerge(t *testing.T, svc *impl.SupportTicketMergeSplit, caseID string, members []string) *impl.MergeCase {
	t.Helper()
	mc, err := svc.OpenMerge(caseID, members)
	if err != nil {
		t.Fatalf("OpenMerge(%q): %v", caseID, err)
	}
	if mc == nil {
		t.Fatalf("OpenMerge(%q) returned nil case", caseID)
	}
	return mc
}

func seqs(messages []impl.Message) []int {
	out := make([]int, 0, len(messages))
	for _, m := range messages {
		out = append(out, m.Seq)
	}
	return out
}

func TestOpenTicketCreatesOpenTicket(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	tk := mustOpenTicket(t, svc, "T1", 7200)
	if tk.ID != "T1" || tk.Subject != "subject-T1" {
		t.Fatalf("unexpected ticket identity: %+v", tk)
	}
	if tk.Status != "open" || tk.ReadOnly {
		t.Fatalf("new ticket should be open and writable, got status=%q readOnly=%v", tk.Status, tk.ReadOnly)
	}
	if tk.SLA.RemainingSeconds != 7200 || tk.SLA.TotalSeconds != 7200 || tk.SLA.Frozen {
		t.Fatalf("new ticket should carry a full writable SLA, got %+v", tk.SLA)
	}
}

func TestAppendMessageAssignsIncreasingSequence(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 7200)
	first := mustAppendMessage(t, svc, "T1", "打印机卡纸", 100)
	second := mustAppendMessage(t, svc, "T1", "已经恢复", 200)
	if first.Seq != 1 || second.Seq != 2 {
		t.Fatalf("message sequences should be 1 and 2, got %d and %d", first.Seq, second.Seq)
	}
	if first.TicketID != "T1" || first.SourceTicketID != "T1" {
		t.Fatalf("message ownership should start at T1, got %+v", first)
	}
	if second.Body != "已经恢复" || second.ReceivedAt != 200 {
		t.Fatalf("message body or receive time changed: %+v", second)
	}
}

func TestAppendMessageRejectsUnknownTicket(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	_, err := svc.AppendMessage("missing", "body", 100)
	if !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("AppendMessage on unknown ticket: want ErrTicketNotFound, got %v", err)
	}
}

func TestOpenMergeRejectsMoreThanTwentyMembers(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	members := make([]string, 0, impl.MaxMergeMembers+1)
	for i := 0; i <= impl.MaxMergeMembers; i++ {
		id := fmt.Sprintf("T%02d", i)
		mustOpenTicket(t, svc, id, 3600)
		members = append(members, id)
	}
	_, err := svc.OpenMerge("M1", members)
	if !errors.Is(err, impl.ErrMergeLimit) {
		t.Fatalf("OpenMerge with %d members: want ErrMergeLimit, got %v", len(members), err)
	}
}

func TestSelectSurvivorRejectsNonMember(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 3600)
	mustOpenTicket(t, svc, "T2", 3600)
	mustOpenTicket(t, svc, "T3", 3600)
	mustOpenMerge(t, svc, "M1", []string{"T1", "T2"})
	err := svc.SelectSurvivor("M1", "T3")
	if !errors.Is(err, impl.ErrMemberNotInCase) {
		t.Fatalf("SelectSurvivor with non-member: want ErrMemberNotInCase, got %v", err)
	}
}

func TestSelectSurvivorCanOnlyBeSetOnce(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 3600)
	mustOpenTicket(t, svc, "T2", 3600)
	mustOpenMerge(t, svc, "M1", []string{"T1", "T2"})
	if err := svc.SelectSurvivor("M1", "T1"); err != nil {
		t.Fatalf("first SelectSurvivor: %v", err)
	}
	err := svc.SelectSurvivor("M1", "T2")
	if !errors.Is(err, impl.ErrSurvivorLocked) {
		t.Fatalf("second SelectSurvivor with another member: want ErrSurvivorLocked, got %v", err)
	}
}

func TestMergeRequiresSelectedSurvivor(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 3600)
	mustOpenTicket(t, svc, "T2", 3600)
	mustOpenMerge(t, svc, "M1", []string{"T1", "T2"})
	_, err := svc.Merge("M1")
	if !errors.Is(err, impl.ErrSurvivorRequired) {
		t.Fatalf("Merge without survivor: want ErrSurvivorRequired, got %v", err)
	}
}

func TestMergeMigratesMessagesAndIsIdempotent(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 7200)
	mustOpenTicket(t, svc, "T2", 7200)
	mustAppendMessage(t, svc, "T1", "主单消息", 100)
	mustAppendMessage(t, svc, "T2", "来源单消息", 200)
	mustOpenMerge(t, svc, "M1", []string{"T1", "T2"})
	if err := svc.SelectSurvivor("M1", "T1"); err != nil {
		t.Fatalf("SelectSurvivor: %v", err)
	}
	mc, err := svc.Merge("M1")
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if mc.Status != "merged" || mc.MasterID != "T1" || mc.SurvivorID != "T1" {
		t.Fatalf("merge case should resolve to one T1 master, got %+v", mc)
	}
	messages, err := svc.Messages("T1")
	if err != nil {
		t.Fatalf("Messages(T1): %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("master should carry two messages, got %d", len(messages))
	}
	if messages[1].SourceTicketID != "T2" || messages[1].Body != "来源单消息" {
		t.Fatalf("migrated message lost its source: %+v", messages[1])
	}
	if _, err := svc.Merge("M1"); err != nil {
		t.Fatalf("repeated Merge should be idempotent: %v", err)
	}
	messages, err = svc.Messages("T1")
	if err != nil {
		t.Fatalf("Messages(T1) after repeated Merge: %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("repeated Merge duplicated messages: %d", len(messages))
	}
}

func TestMergedTicketBecomesReadOnly(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 7200)
	mustOpenTicket(t, svc, "T2", 7200)
	mustOpenMerge(t, svc, "M1", []string{"T1", "T2"})
	if err := svc.SelectSurvivor("M1", "T1"); err != nil {
		t.Fatalf("SelectSurvivor: %v", err)
	}
	if _, err := svc.Merge("M1"); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	t2, err := svc.Ticket("T2")
	if err != nil {
		t.Fatalf("Ticket(T2): %v", err)
	}
	if !t2.ReadOnly || t2.Status != "merged" {
		t.Fatalf("merged ticket should be read-only with status merged, got %+v", t2)
	}
	_, err = svc.AppendMessage("T2", "补一句", 300)
	if !errors.Is(err, impl.ErrTicketReadOnly) {
		t.Fatalf("append to merged ticket: want ErrTicketReadOnly, got %v", err)
	}
	_, err = svc.OpenMerge("M2", []string{"T1", "T2"})
	if !errors.Is(err, impl.ErrMergeIrreversible) {
		t.Fatalf("merged ticket re-entering a merge case: want ErrMergeIrreversible, got %v", err)
	}
}

func TestMergeFreezesSourceSLA(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 7200)
	mustOpenTicket(t, svc, "T2", 7200)
	mustOpenMerge(t, svc, "M1", []string{"T1", "T2"})
	if err := svc.SelectSurvivor("M1", "T1"); err != nil {
		t.Fatalf("SelectSurvivor: %v", err)
	}
	if _, err := svc.Merge("M1"); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	source, err := svc.SLA("T2")
	if err != nil {
		t.Fatalf("SLA(T2): %v", err)
	}
	if !source.Frozen || source.OwnerTicketID != "T1" {
		t.Fatalf("source SLA should be frozen and owned by T1, got %+v", source)
	}
	if err := svc.ConsumeSLA("T2", 60); !errors.Is(err, impl.ErrTicketReadOnly) {
		t.Fatalf("consume frozen source SLA: want ErrTicketReadOnly, got %v", err)
	}
	if err := svc.ConsumeSLA("T1", 600); err != nil {
		t.Fatalf("ConsumeSLA(T1): %v", err)
	}
	master, err := svc.SLA("T1")
	if err != nil {
		t.Fatalf("SLA(T1): %v", err)
	}
	if master.Frozen || master.RemainingSeconds != 6600 {
		t.Fatalf("master SLA should keep running at 6600, got %+v", master)
	}
}

func TestSplitPartitionsMessagesAtCutpoint(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 7200)
	mustAppendMessage(t, svc, "T1", "第一条", 100)
	mustAppendMessage(t, svc, "T1", "第二条", 200)
	mustAppendMessage(t, svc, "T1", "第三条", 300)
	if _, err := svc.OpenSplit("S1", "T1", "C1"); err != nil {
		t.Fatalf("OpenSplit: %v", err)
	}
	if err := svc.AssignCutpoint("S1", 2); err != nil {
		t.Fatalf("AssignCutpoint: %v", err)
	}
	child, err := svc.Split("S1")
	if err != nil {
		t.Fatalf("Split: %v", err)
	}
	if child.ID != "C1" || child.ReadOnly {
		t.Fatalf("split child should be writable C1, got %+v", child)
	}
	parentMessages, err := svc.Messages("T1")
	if err != nil {
		t.Fatalf("Messages(T1): %v", err)
	}
	if got := seqs(parentMessages); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("parent should keep only messages 1 and 2, got %v", got)
	}
	childMessages, err := svc.Messages("C1")
	if err != nil {
		t.Fatalf("Messages(C1): %v", err)
	}
	if got := seqs(childMessages); len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("child should see all three messages, got %v", got)
	}
	if !childMessages[0].ReadOnly || !childMessages[1].ReadOnly {
		t.Fatalf("history before the cutpoint must be read-only on the child: %+v", childMessages[:2])
	}
	if childMessages[2].ReadOnly || childMessages[2].TicketID != "C1" {
		t.Fatalf("message after the cutpoint should be owned by the child: %+v", childMessages[2])
	}
}

func TestSplitChildStartsFreshSLA(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 7200)
	if err := svc.ConsumeSLA("T1", 2200); err != nil {
		t.Fatalf("ConsumeSLA(T1): %v", err)
	}
	mustAppendMessage(t, svc, "T1", "历史", 100)
	mustAppendMessage(t, svc, "T1", "切点后", 200)
	if _, err := svc.OpenSplit("S1", "T1", "C1"); err != nil {
		t.Fatalf("OpenSplit: %v", err)
	}
	if err := svc.AssignCutpoint("S1", 1); err != nil {
		t.Fatalf("AssignCutpoint: %v", err)
	}
	if _, err := svc.Split("S1"); err != nil {
		t.Fatalf("Split: %v", err)
	}
	childSLA, err := svc.SLA("C1")
	if err != nil {
		t.Fatalf("SLA(C1): %v", err)
	}
	if childSLA.Frozen || childSLA.RemainingSeconds != 7200 || childSLA.OwnerTicketID != "C1" {
		t.Fatalf("split child should start a fresh full SLA, got %+v", childSLA)
	}
	parentSLA, err := svc.SLA("T1")
	if err != nil {
		t.Fatalf("SLA(T1): %v", err)
	}
	if parentSLA.RemainingSeconds != 5000 {
		t.Fatalf("split must not move the master remaining SLA, got %+v", parentSLA)
	}
}

func TestSplitChildCannotRejoinSource(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 7200)
	mustAppendMessage(t, svc, "T1", "历史", 100)
	mustAppendMessage(t, svc, "T1", "切点后", 200)
	if _, err := svc.OpenSplit("S1", "T1", "C1"); err != nil {
		t.Fatalf("OpenSplit: %v", err)
	}
	if err := svc.AssignCutpoint("S1", 1); err != nil {
		t.Fatalf("AssignCutpoint: %v", err)
	}
	if _, err := svc.Split("S1"); err != nil {
		t.Fatalf("Split: %v", err)
	}
	_, err := svc.OpenMerge("M2", []string{"T1", "C1"})
	if !errors.Is(err, impl.ErrSplitChildRejoin) {
		t.Fatalf("merging a split child back into its source: want ErrSplitChildRejoin, got %v", err)
	}
}

func TestLineageRecordsMergeAndSplit(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 7200)
	mustOpenTicket(t, svc, "T2", 7200)
	mustOpenMerge(t, svc, "M1", []string{"T1", "T2"})
	if err := svc.SelectSurvivor("M1", "T1"); err != nil {
		t.Fatalf("SelectSurvivor: %v", err)
	}
	if _, err := svc.Merge("M1"); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	lineage, err := svc.Lineage("T2")
	if err != nil {
		t.Fatalf("Lineage(T2): %v", err)
	}
	var merged *impl.LineageNode
	var root *impl.LineageNode
	for i := range lineage {
		node := lineage[i]
		if node.TicketID == "T2" {
			merged = &node
		}
		if node.TicketID == "T1" {
			root = &node
		}
	}
	if merged == nil || merged.ParentID != "T1" || merged.Relation != "merge" || merged.Generation != 2 {
		t.Fatalf("T2 lineage node should be a generation-2 merge child of T1, got %+v", merged)
	}
	if root == nil || root.ParentID != "" || root.Relation != "root" || root.Generation != 1 {
		t.Fatalf("T1 should be the generation-1 root, got %+v", root)
	}

	mustAppendMessage(t, svc, "T1", "拆分历史", 300)
	if _, err := svc.OpenSplit("S1", "T1", "C1"); err != nil {
		t.Fatalf("OpenSplit: %v", err)
	}
	if err := svc.AssignCutpoint("S1", 1); err != nil {
		t.Fatalf("AssignCutpoint: %v", err)
	}
	if _, err := svc.Split("S1"); err != nil {
		t.Fatalf("Split: %v", err)
	}
	lineage, err = svc.Lineage("C1")
	if err != nil {
		t.Fatalf("Lineage(C1): %v", err)
	}
	var splitNode *impl.LineageNode
	for i := range lineage {
		if lineage[i].TicketID == "C1" {
			node := lineage[i]
			splitNode = &node
		}
	}
	if splitNode == nil || splitNode.ParentID != "T1" || splitNode.Relation != "split" || splitNode.Generation != 2 {
		t.Fatalf("C1 lineage node should be a generation-2 split child of T1, got %+v", splitNode)
	}
}

func TestSplitRejectsMoreThanTwoHundredMessages(t *testing.T) {
	svc := impl.NewSupportTicketMergeSplit()
	mustOpenTicket(t, svc, "T1", 7200)
	for i := 0; i < impl.MaxSplitMessages+1; i++ {
		mustAppendMessage(t, svc, "T1", fmt.Sprintf("m-%d", i), int64(i))
	}
	if _, err := svc.OpenSplit("S1", "T1", "C1"); err != nil {
		t.Fatalf("OpenSplit: %v", err)
	}
	if err := svc.AssignCutpoint("S1", 100); err != nil {
		t.Fatalf("AssignCutpoint: %v", err)
	}
	_, err := svc.Split("S1")
	if !errors.Is(err, impl.ErrSplitLimit) {
		t.Fatalf("split with %d messages: want ErrSplitLimit, got %v", impl.MaxSplitMessages+1, err)
	}
}
