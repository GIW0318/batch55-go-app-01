package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-content-04"
)

func publishArticleFixture(t *testing.T) (*impl.ContentErrataCase, impl.Revision) {
	t.Helper()
	c := impl.NewContentErrataCase()
	rev, err := c.PublishArticle("guide", "季度采购指引：预算上限八百万元。")
	if err != nil {
		t.Fatalf("publish article: %v", err)
	}
	return c, rev
}

func reportedCaseFixture(t *testing.T) (*impl.ContentErrataCase, impl.ErrataCase) {
	t.Helper()
	c, rev := publishArticleFixture(t)
	ec, err := c.Report(rev.ArticleID, rev.Number, "八百万元", "ticket-1")
	if err != nil {
		t.Fatalf("report case: %v", err)
	}
	return c, ec
}

func TestPublishArticleAssignsRevisionNumbers(t *testing.T) {
	c, first := publishArticleFixture(t)
	if first.Number != 1 {
		t.Fatalf("first revision number = %d, want 1", first.Number)
	}
	if first.State != impl.RevisionPublished {
		t.Fatalf("first revision state = %q, want %q", first.State, impl.RevisionPublished)
	}
	second, err := c.PublishArticle("guide", "季度采购指引：预算上限八百万元，含税。")
	if err != nil {
		t.Fatalf("second publish: %v", err)
	}
	if second.Number != 2 {
		t.Fatalf("second revision number = %d, want 2", second.Number)
	}
	chain := c.RevisionChain("guide")
	if len(chain) != 2 {
		t.Fatalf("revision chain length = %d, want 2", len(chain))
	}
	if chain[0].State != impl.RevisionSuperseded {
		t.Fatalf("old revision state = %q, want %q", chain[0].State, impl.RevisionSuperseded)
	}
	if chain[1].State != impl.RevisionPublished {
		t.Fatalf("new revision state = %q, want %q", chain[1].State, impl.RevisionPublished)
	}
}

func TestPublishArticleValidatesInput(t *testing.T) {
	c := impl.NewContentErrataCase()
	if _, err := c.PublishArticle("", "正文"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty article id: got %v, want ErrInvalidInput", err)
	}
	if _, err := c.PublishArticle("guide", "   "); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty body: got %v, want ErrInvalidInput", err)
	}
	if len(c.RevisionChain("guide")) != 0 {
		t.Fatalf("invalid publishes must not create revisions")
	}
	if _, err := c.PublishArticle("guide", "正文"); err != nil {
		t.Fatalf("valid publish: %v", err)
	}
}

func TestReportCreatesCaseInReportedState(t *testing.T) {
	c, rev := publishArticleFixture(t)
	ec, err := c.Report(rev.ArticleID, rev.Number, "八百万元", "ticket-1")
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if ec.ID == "" {
		t.Fatalf("case id must not be empty")
	}
	if ec.State != impl.CaseStateReported {
		t.Fatalf("case state = %q, want %q", ec.State, impl.CaseStateReported)
	}
	if ec.ArticleID != "guide" || ec.OriginalRevision != 1 || ec.Excerpt != "八百万元" || ec.ClientRef != "ticket-1" {
		t.Fatalf("unexpected case fields: %+v", ec)
	}
	got, ok := c.Case(ec.ID)
	if !ok || got.ID != ec.ID {
		t.Fatalf("reported case must be queryable, got %+v ok=%v", got, ok)
	}
	if len(c.Cases("guide")) != 1 {
		t.Fatalf("cases = %d, want 1", len(c.Cases("guide")))
	}
}

func TestReportOnSupersededRevisionRejected(t *testing.T) {
	c, first := publishArticleFixture(t)
	if _, err := c.PublishArticle("guide", "修订后的正文。"); err != nil {
		t.Fatalf("second publish: %v", err)
	}
	if _, err := c.Report("guide", first.Number, "八百万元", "ticket-2"); !errors.Is(err, impl.ErrRevisionNotPublished) {
		t.Fatalf("report on superseded revision: got %v, want ErrRevisionNotPublished", err)
	}
	if len(c.Cases("guide")) != 0 {
		t.Fatalf("rejected report must not create a case")
	}
}

func TestDuplicateReportReturnsExistingOpenCase(t *testing.T) {
	c, ec := reportedCaseFixture(t)
	again, err := c.Report("guide", 1, ec.Excerpt, "ticket-9")
	if err != nil {
		t.Fatalf("duplicate report: %v", err)
	}
	if again.ID != ec.ID {
		t.Fatalf("duplicate report returned %q, want existing %q", again.ID, ec.ID)
	}
	if len(c.Cases("guide")) != 1 {
		t.Fatalf("cases after duplicate report = %d, want 1", len(c.Cases("guide")))
	}
}

func TestVerifyMovesCaseToVerified(t *testing.T) {
	c, ec := reportedCaseFixture(t)
	verified, err := c.Verify(ec.ID)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if verified.State != impl.CaseStateVerified {
		t.Fatalf("state after verify = %q, want %q", verified.State, impl.CaseStateVerified)
	}
}

func TestVerifyTwiceRejected(t *testing.T) {
	c, ec := reportedCaseFixture(t)
	if _, err := c.Verify(ec.ID); err != nil {
		t.Fatalf("first verify: %v", err)
	}
	if _, err := c.Verify(ec.ID); !errors.Is(err, impl.ErrWrongCaseState) {
		t.Fatalf("second verify: got %v, want ErrWrongCaseState", err)
	}
}

func TestSubmitCorrectionRequiresVerified(t *testing.T) {
	c, ec := reportedCaseFixture(t)
	if _, err := c.SubmitCorrection(ec.ID, "预算上限六百万元。"); !errors.Is(err, impl.ErrWrongCaseState) {
		t.Fatalf("submit on reported case: got %v, want ErrWrongCaseState", err)
	}
	got, _ := c.Case(ec.ID)
	if got.State != impl.CaseStateReported {
		t.Fatalf("case state changed to %q", got.State)
	}
}

func TestSubmitCorrectionCreatesBoundDraftRevision(t *testing.T) {
	c, ec := reportedCaseFixture(t)
	if _, err := c.Verify(ec.ID); err != nil {
		t.Fatalf("verify: %v", err)
	}
	rev, err := c.SubmitCorrection(ec.ID, "预算上限六百万元。")
	if err != nil {
		t.Fatalf("submit correction: %v", err)
	}
	if rev.Number != 2 {
		t.Fatalf("correction revision number = %d, want 2", rev.Number)
	}
	if rev.State != impl.RevisionDraft {
		t.Fatalf("correction revision state = %q, want %q", rev.State, impl.RevisionDraft)
	}
	if rev.Supersedes != ec.OriginalRevision {
		t.Fatalf("correction supersedes %d, want %d", rev.Supersedes, ec.OriginalRevision)
	}
	if rev.ErrataCaseID != ec.ID || rev.Excerpt != ec.Excerpt {
		t.Fatalf("correction not bound to case: %+v", rev)
	}
	got, _ := c.Case(ec.ID)
	if got.State != impl.CaseStateFixing {
		t.Fatalf("case state = %q, want %q", got.State, impl.CaseStateFixing)
	}
	if got.CorrectionRevision != 2 {
		t.Fatalf("case correction revision = %d, want 2", got.CorrectionRevision)
	}
}

func TestPublishCorrectionSupersedesOriginal(t *testing.T) {
	c, ec := reportedCaseFixture(t)
	if _, err := c.Verify(ec.ID); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if _, err := c.SubmitCorrection(ec.ID, "预算上限六百万元。"); err != nil {
		t.Fatalf("submit correction: %v", err)
	}
	published, err := c.PublishCorrection(ec.ID)
	if err != nil {
		t.Fatalf("publish correction: %v", err)
	}
	if published.State != impl.CaseStatePublished {
		t.Fatalf("case state = %q, want %q", published.State, impl.CaseStatePublished)
	}
	if published.CorrectionRevision != 2 {
		t.Fatalf("correction revision = %d, want 2", published.CorrectionRevision)
	}
	chain := c.RevisionChain("guide")
	if len(chain) != 2 {
		t.Fatalf("revision chain length = %d, want 2", len(chain))
	}
	if chain[0].State != impl.RevisionSuperseded || chain[1].State != impl.RevisionPublished {
		t.Fatalf("unexpected chain states: %q, %q", chain[0].State, chain[1].State)
	}
}

func TestConfirmBeforePublishRejected(t *testing.T) {
	c, ec := reportedCaseFixture(t)
	if _, err := c.Verify(ec.ID); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if _, err := c.Confirm(ec.ID); !errors.Is(err, impl.ErrWrongCaseState) {
		t.Fatalf("confirm before publish: got %v, want ErrWrongCaseState", err)
	}
}

func TestConfirmClosesCaseIdempotently(t *testing.T) {
	c, ec := reportedCaseFixture(t)
	if _, err := c.Verify(ec.ID); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if _, err := c.SubmitCorrection(ec.ID, "预算上限六百万元。"); err != nil {
		t.Fatalf("submit correction: %v", err)
	}
	if _, err := c.PublishCorrection(ec.ID); err != nil {
		t.Fatalf("publish correction: %v", err)
	}
	first, err := c.Confirm(ec.ID)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if first.State != impl.CaseStateConfirmed {
		t.Fatalf("state after confirm = %q, want %q", first.State, impl.CaseStateConfirmed)
	}
	second, err := c.Confirm(ec.ID)
	if err != nil {
		t.Fatalf("second confirm: %v", err)
	}
	if second.State != impl.CaseStateConfirmed || second.CorrectionRevision != 2 {
		t.Fatalf("confirm not idempotent: %+v", second)
	}
}

func TestWithdrawArticleVoidsOpenCases(t *testing.T) {
	c, ec := reportedCaseFixture(t)
	if _, err := c.Verify(ec.ID); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if _, err := c.SubmitCorrection(ec.ID, "预算上限六百万元。"); err != nil {
		t.Fatalf("submit correction: %v", err)
	}
	if _, err := c.PublishCorrection(ec.ID); err != nil {
		t.Fatalf("publish correction: %v", err)
	}
	if err := c.WithdrawArticle("guide"); err != nil {
		t.Fatalf("withdraw article: %v", err)
	}
	got, ok := c.Case(ec.ID)
	if !ok {
		t.Fatalf("voided case must be retained")
	}
	if got.State != impl.CaseStateVoided {
		t.Fatalf("case state after withdrawal = %q, want %q", got.State, impl.CaseStateVoided)
	}
	chain := c.RevisionChain("guide")
	if len(chain) != 2 {
		t.Fatalf("revision chain length = %d, want 2", len(chain))
	}
	if chain[1].State != impl.RevisionWithdrawn {
		t.Fatalf("published correction state = %q, want %q", chain[1].State, impl.RevisionWithdrawn)
	}
}

func TestConfirmVoidedCaseRejected(t *testing.T) {
	c, ec := reportedCaseFixture(t)
	if err := c.WithdrawArticle("guide"); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	if _, err := c.Confirm(ec.ID); !errors.Is(err, impl.ErrCaseVoided) {
		t.Fatalf("confirm voided case: got %v, want ErrCaseVoided", err)
	}
	if _, err := c.Verify(ec.ID); !errors.Is(err, impl.ErrCaseVoided) {
		t.Fatalf("verify voided case: got %v, want ErrCaseVoided", err)
	}
}

func TestSnapshotRestorePreservesCasesAndRevisions(t *testing.T) {
	c, ec := reportedCaseFixture(t)
	if _, err := c.Verify(ec.ID); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if _, err := c.SubmitCorrection(ec.ID, "预算上限六百万元。"); err != nil {
		t.Fatalf("submit correction: %v", err)
	}
	if _, err := c.PublishCorrection(ec.ID); err != nil {
		t.Fatalf("publish correction: %v", err)
	}
	if _, err := c.Confirm(ec.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatalf("snapshot must not be empty")
	}
	restored := impl.NewContentErrataCase()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	got, ok := restored.Case(ec.ID)
	if !ok {
		t.Fatalf("restored case missing")
	}
	if got.State != impl.CaseStateConfirmed || got.CorrectionRevision != 2 {
		t.Fatalf("restored case = %+v", got)
	}
	chain := restored.RevisionChain("guide")
	if len(chain) != 2 {
		t.Fatalf("restored chain length = %d, want 2", len(chain))
	}
	if chain[0].State != impl.RevisionSuperseded || chain[1].State != impl.RevisionPublished {
		t.Fatalf("restored chain states = %q, %q", chain[0].State, chain[1].State)
	}
	if len(restored.Cases("guide")) != 1 {
		t.Fatalf("restored cases = %d, want 1", len(restored.Cases("guide")))
	}
}
