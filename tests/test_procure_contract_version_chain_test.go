package task

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch55-go-app-procure-06"
)

func mustRegisterContract(t *testing.T, c *impl.ProcureContractVersionChain) {
	t.Helper()
	clauses := map[string]string{"1": "价格100", "2": "账期30天"}
	if got, err := c.RegisterContract("C1", clauses, "2026-01-01", "2026-12-31"); err != nil || got != 1 {
		t.Fatalf("register contract: version=%d err=%v", got, err)
	}
}

func mustCreateDraft(t *testing.T, c *impl.ProcureContractVersionChain) *impl.RenewalDraft {
	t.Helper()
	d, err := c.CreateRenewalDraft("C1")
	if err != nil {
		t.Fatalf("create renewal draft: %v", err)
	}
	return d
}

func mustRecordPriceDiff(t *testing.T, c *impl.ProcureContractVersionChain, draftID, value string) {
	t.Helper()
	if err := c.RecordClauseDiff(draftID, "1", value); err != nil {
		t.Fatalf("record price diff: %v", err)
	}
}

func TestRegisterContractCreatesVersionOne(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	cur, err := c.CurrentVersion("C1")
	if err != nil || cur != 1 {
		t.Fatalf("current version = %d err=%v, want 1", cur, err)
	}
	chain, err := c.VersionChain("C1")
	if err != nil {
		t.Fatalf("version chain: %v", err)
	}
	if len(chain) != 1 || chain[0].Version != 1 || chain[0].Status != impl.VersionCurrent {
		t.Fatalf("unexpected version chain: %+v", chain)
	}
	if chain[0].EffectiveFrom != "2026-01-01" || chain[0].EffectiveTo != "2026-12-31" {
		t.Fatalf("effective range = %s..%s", chain[0].EffectiveFrom, chain[0].EffectiveTo)
	}
	clauses, err := c.Clauses("C1", 1)
	if err != nil {
		t.Fatalf("clauses: %v", err)
	}
	if len(clauses) != 2 || clauses["1"] != "价格100" || clauses["2"] != "账期30天" {
		t.Fatalf("unexpected clauses: %+v", clauses)
	}
}

func TestRegisterContractRejectsInvalidInput(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	if _, err := c.RegisterContract("", map[string]string{"1": "x"}, "2026-01-01", "2026-12-31"); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty contract id error = %v, want ErrInvalidArgument", err)
	}
	if _, err := c.RegisterContract("C1", map[string]string{"1": "x"}, "2026/01/01", "2026-12-31"); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("bad date error = %v, want ErrInvalidArgument", err)
	}
	if _, err := c.RegisterContract("C1", map[string]string{"1": "x"}, "2026-12-31", "2026-01-01"); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("reversed term error = %v, want ErrInvalidArgument", err)
	}
	mustRegisterContract(t, c)
	if _, err := c.RegisterContract("C1", map[string]string{"1": "x"}, "2027-01-01", "2027-12-31"); !errors.Is(err, impl.ErrContractExists) {
		t.Fatalf("duplicate contract error = %v, want ErrContractExists", err)
	}
}

func TestCreateDraftInheritsBaseAndSetsNextDay(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	d := mustCreateDraft(t, c)
	if d.BaseVersion != 1 || d.Status != impl.DraftOpen || d.ContractID != "C1" {
		t.Fatalf("unexpected draft header: %+v", d)
	}
	if d.EffectiveFrom != "2027-01-01" || d.EffectiveTo != "2027-12-31" {
		t.Fatalf("draft term = %s..%s, want 2027-01-01..2027-12-31", d.EffectiveFrom, d.EffectiveTo)
	}
	if len(d.Clauses) != 2 || d.Clauses["1"] != "价格100" || d.Clauses["2"] != "账期30天" {
		t.Fatalf("draft did not inherit clauses: %+v", d.Clauses)
	}
	if len(d.Diffs) != 0 {
		t.Fatalf("new draft diffs = %d, want 0", len(d.Diffs))
	}
}

func TestOnlyOneOpenDraft(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	first := mustCreateDraft(t, c)
	if _, err := c.CreateRenewalDraft("C1"); !errors.Is(err, impl.ErrOpenDraftExists) {
		t.Fatalf("second draft error = %v, want ErrOpenDraftExists", err)
	}
	if err := c.AbandonDraft(first.ID); err != nil {
		t.Fatalf("abandon: %v", err)
	}
	d, err := c.CreateRenewalDraft("C1")
	if err != nil {
		t.Fatalf("create after abandon: %v", err)
	}
	if d.ID == first.ID || d.Status != impl.DraftOpen {
		t.Fatalf("unexpected replacement draft: %+v", d)
	}
}

func TestRecordClauseDiffCapturesOldAndNew(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	d := mustCreateDraft(t, c)
	mustRecordPriceDiff(t, c, d.ID, "价格90")
	got, err := c.Draft(d.ID)
	if err != nil {
		t.Fatalf("draft: %v", err)
	}
	if len(got.Diffs) != 1 {
		t.Fatalf("diff count = %d, want 1", len(got.Diffs))
	}
	diff := got.Diffs[0]
	if diff.ClauseNumber != "1" || diff.OldValue != "价格100" || diff.NewValue != "价格90" {
		t.Fatalf("unexpected diff: %+v", diff)
	}
	if got.Clauses["1"] != "价格90" {
		t.Fatalf("draft clause = %q, want 价格90", got.Clauses["1"])
	}
	if err := c.ValidateDraft(d.ID); err != nil {
		t.Fatalf("validate declared diff: %v", err)
	}
}

func TestValidateRejectsUndeclaredChange(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	d := mustCreateDraft(t, c)
	if err := c.SetDraftClause(d.ID, "2", "账期60天"); err != nil {
		t.Fatalf("set draft clause: %v", err)
	}
	if err := c.ValidateDraft(d.ID); !errors.Is(err, impl.ErrDiffNotDeclared) {
		t.Fatalf("validate undeclared change error = %v, want ErrDiffNotDeclared", err)
	}
}

func TestValidateRejectsMismatchedDeclaredValue(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	d := mustCreateDraft(t, c)
	mustRecordPriceDiff(t, c, d.ID, "价格90")
	if err := c.SetDraftClause(d.ID, "1", "价格80"); err != nil {
		t.Fatalf("set draft clause: %v", err)
	}
	if err := c.ValidateDraft(d.ID); !errors.Is(err, impl.ErrDiffNotDeclared) {
		t.Fatalf("validate mismatched diff error = %v, want ErrDiffNotDeclared", err)
	}
}

func TestSignRenewalCreatesNextVersion(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	d := mustCreateDraft(t, c)
	mustRecordPriceDiff(t, c, d.ID, "价格90")
	v, err := c.SignRenewal(d.ID)
	if err != nil || v != 2 {
		t.Fatalf("sign renewal version=%d err=%v, want 2", v, err)
	}
	cur, err := c.CurrentVersion("C1")
	if err != nil || cur != 2 {
		t.Fatalf("current version = %d err=%v, want 2", cur, err)
	}
	chain, err := c.VersionChain("C1")
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 || chain[0].Status != impl.VersionSuperseded || chain[1].Status != impl.VersionCurrent {
		t.Fatalf("unexpected chain statuses: %+v", chain)
	}
	oldClauses, err := c.Clauses("C1", 1)
	if err != nil {
		t.Fatalf("old clauses: %v", err)
	}
	if oldClauses["1"] != "价格100" {
		t.Fatalf("old version was rewritten: %+v", oldClauses)
	}
	newClauses, err := c.Clauses("C1", 2)
	if err != nil {
		t.Fatalf("new clauses: %v", err)
	}
	if newClauses["1"] != "价格90" || newClauses["2"] != "账期30天" {
		t.Fatalf("new version clauses wrong: %+v", newClauses)
	}
	if got := c.RenewalCount("C1"); got != 1 {
		t.Fatalf("renewal count = %d, want 1", got)
	}
	signed, err := c.Draft(d.ID)
	if err != nil {
		t.Fatalf("signed draft: %v", err)
	}
	if signed.Status != impl.DraftSigned {
		t.Fatalf("draft status = %q, want signed", signed.Status)
	}
}

func TestSignRejectsOverlappingTerm(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	d := mustCreateDraft(t, c)
	mustRecordPriceDiff(t, c, d.ID, "价格90")
	if err := c.SetDraftTerm(d.ID, "2026-12-31", "2027-12-30"); err != nil {
		t.Fatalf("set overlapping term: %v", err)
	}
	if _, err := c.SignRenewal(d.ID); !errors.Is(err, impl.ErrEffectiveMismatch) {
		t.Fatalf("overlap sign error = %v, want ErrEffectiveMismatch", err)
	}
}

func TestSignRejectsGapTerm(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	d := mustCreateDraft(t, c)
	mustRecordPriceDiff(t, c, d.ID, "价格90")
	if err := c.SetDraftTerm(d.ID, "2027-01-02", "2028-01-01"); err != nil {
		t.Fatalf("set gap term: %v", err)
	}
	if _, err := c.SignRenewal(d.ID); !errors.Is(err, impl.ErrEffectiveMismatch) {
		t.Fatalf("gap sign error = %v, want ErrEffectiveMismatch", err)
	}
}

func TestSignRenewalIsIdempotent(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	d := mustCreateDraft(t, c)
	mustRecordPriceDiff(t, c, d.ID, "价格90")
	first, err := c.SignRenewal(d.ID)
	if err != nil {
		t.Fatalf("first sign: %v", err)
	}
	second, err := c.SignRenewal(d.ID)
	if err != nil {
		t.Fatalf("second sign: %v", err)
	}
	if first != 2 || second != first {
		t.Fatalf("sign versions = %d and %d, want both 2", first, second)
	}
	chain, err := c.VersionChain("C1")
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("chain length = %d, want 2", len(chain))
	}
}

func TestRenewalLimitFive(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	for i := 0; i < impl.MaxRenewals; i++ {
		d := mustCreateDraft(t, c)
		mustRecordPriceDiff(t, c, d.ID, fmt.Sprintf("价格%d", 90-i))
		if _, err := c.SignRenewal(d.ID); err != nil {
			t.Fatalf("renewal %d sign: %v", i+1, err)
		}
	}
	if got := c.RenewalCount("C1"); got != impl.MaxRenewals {
		t.Fatalf("renewal count = %d, want %d", got, impl.MaxRenewals)
	}
	if _, err := c.CreateRenewalDraft("C1"); !errors.Is(err, impl.ErrRenewalLimit) {
		t.Fatalf("sixth draft error = %v, want ErrRenewalLimit", err)
	}
}

func TestAbandonDraftFreesOpenSlot(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	d := mustCreateDraft(t, c)
	if err := c.AbandonDraft(d.ID); err != nil {
		t.Fatalf("abandon: %v", err)
	}
	got, err := c.Draft(d.ID)
	if err != nil {
		t.Fatalf("draft after abandon: %v", err)
	}
	if got.Status != impl.DraftAbandoned {
		t.Fatalf("draft status = %q, want abandoned", got.Status)
	}
	if _, err := c.SignRenewal(d.ID); !errors.Is(err, impl.ErrStateConflict) {
		t.Fatalf("sign abandoned error = %v, want ErrStateConflict", err)
	}
	if _, err := c.CreateRenewalDraft("C1"); err != nil {
		t.Fatalf("create after abandon: %v", err)
	}
}

func TestSnapshotRestoreVersionChain(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	mustRegisterContract(t, c)
	d := mustCreateDraft(t, c)
	mustRecordPriceDiff(t, c, d.ID, "价格90")
	if _, err := c.SignRenewal(d.ID); err != nil {
		t.Fatalf("sign: %v", err)
	}
	data, err := c.ExportSnapshot()
	if err != nil {
		t.Fatalf("export snapshot: %v", err)
	}
	restored := impl.NewProcureContractVersionChain()
	if err := restored.RestoreSnapshot(data); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	cur, err := restored.CurrentVersion("C1")
	if err != nil || cur != 2 {
		t.Fatalf("restored current = %d err=%v, want 2", cur, err)
	}
	chain, err := restored.VersionChain("C1")
	if err != nil {
		t.Fatalf("restored chain: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("restored chain length = %d, want 2", len(chain))
	}
	clauses, err := restored.Clauses("C1", 2)
	if err != nil {
		t.Fatalf("restored clauses: %v", err)
	}
	if clauses["1"] != "价格90" {
		t.Fatalf("restored clauses wrong: %+v", clauses)
	}
	if got := restored.RenewalCount("C1"); got != 1 {
		t.Fatalf("restored renewal count = %d, want 1", got)
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	c := impl.NewProcureContractVersionChain()
	if err := c.RestoreSnapshot([]byte("not-json")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}
