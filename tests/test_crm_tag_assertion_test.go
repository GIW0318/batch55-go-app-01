package task

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch55-go-app-crm-07"
)

func TestAssertCreatesCandidate(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	v, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000)
	if err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	if v.AssertionID == "" {
		t.Fatal("AssertionID must not be empty")
	}
	if v.State != impl.AssertionCandidate {
		t.Fatalf("state = %v, want candidate", v.State)
	}
	if v.Level != impl.LevelUnknown {
		t.Fatalf("level = %v, want unknown", v.Level)
	}
	if v.SupportCount != 0 {
		t.Fatalf("support count = %d, want 0", v.SupportCount)
	}
	active, archived := c.AssertionCount("cust-1")
	if active != 1 || archived != 0 {
		t.Fatalf("counts = (%d,%d), want (1,0)", active, archived)
	}
}

func TestAssertSameKeyIdempotent(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	first, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000)
	if err != nil {
		t.Fatalf("first Assert returned error: %v", err)
	}
	second, err := c.Assert("cust-1", "industry", impl.LevelLow, 2000)
	if err != nil {
		t.Fatalf("second Assert returned error: %v", err)
	}
	if first.AssertionID != second.AssertionID {
		t.Fatalf("assertion IDs differ: %q vs %q", first.AssertionID, second.AssertionID)
	}
	if second.DeclaredLevel != impl.LevelHigh {
		t.Fatalf("declared level = %v, want unchanged high", second.DeclaredLevel)
	}
	active, _ := c.AssertionCount("cust-1")
	if active != 1 {
		t.Fatalf("active = %d, want 1", active)
	}
}

func TestSingleSupportLevel(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	v, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID:   "s1",
		Source:      "registry",
		EvidenceVer: "v1",
		Level:       impl.LevelHigh,
		Deadline:    50000,
	}, 1100)
	if err != nil {
		t.Fatalf("AttachSupport returned error: %v", err)
	}
	if v.State != impl.AssertionSupported {
		t.Fatalf("state = %v, want supported", v.State)
	}
	if v.Level != impl.LevelHigh {
		t.Fatalf("level = %v, want high", v.Level)
	}
	if v.SupportCount != 1 {
		t.Fatalf("support count = %d, want 1", v.SupportCount)
	}
}

func TestTwoSourcesEstablished(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	if _, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s1", Source: "registry", EvidenceVer: "v1", Level: impl.LevelHigh, Deadline: 50000,
	}, 1100); err != nil {
		t.Fatalf("first AttachSupport returned error: %v", err)
	}
	v, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s2", Source: "crm-import", EvidenceVer: "v9", Level: impl.LevelMedium, Deadline: 60000,
	}, 1200)
	if err != nil {
		t.Fatalf("second AttachSupport returned error: %v", err)
	}
	if v.State != impl.AssertionEstablished {
		t.Fatalf("state = %v, want established", v.State)
	}
	if v.Level != impl.LevelMedium {
		t.Fatalf("level = %v, want medium (minimum of supports)", v.Level)
	}
	if v.SupportCount != 2 {
		t.Fatalf("support count = %d, want 2", v.SupportCount)
	}
}

func TestDeclaredLevelCapsEffectiveLevel(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelMedium, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	if _, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s1", Source: "a", EvidenceVer: "v1", Level: impl.LevelHigh, Deadline: 50000,
	}, 1100); err != nil {
		t.Fatalf("first AttachSupport returned error: %v", err)
	}
	v, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s2", Source: "b", EvidenceVer: "v2", Level: impl.LevelHigh, Deadline: 50000,
	}, 1200)
	if err != nil {
		t.Fatalf("second AttachSupport returned error: %v", err)
	}
	if v.Level != impl.LevelMedium {
		t.Fatalf("level = %v, want declared cap medium", v.Level)
	}
}

func TestDuplicateEvidenceVersionIdempotent(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	if _, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s1", Source: "registry", EvidenceVer: "v1", Level: impl.LevelHigh, Deadline: 5000,
	}, 1100); err != nil {
		t.Fatalf("first AttachSupport returned error: %v", err)
	}
	v, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s2", Source: "registry", EvidenceVer: "v1", Level: impl.LevelLow, Deadline: 9000,
	}, 1200)
	if err != nil {
		t.Fatalf("duplicate AttachSupport returned error: %v", err)
	}
	if v.SupportCount != 1 {
		t.Fatalf("support count = %d, want 1", v.SupportCount)
	}
	if v.Level != impl.LevelHigh {
		t.Fatalf("level = %v, want unchanged high", v.Level)
	}
	supports, err := c.Supports("cust-1", "industry")
	if err != nil {
		t.Fatalf("Supports returned error: %v", err)
	}
	if len(supports) != 1 {
		t.Fatalf("stored supports = %d, want 1", len(supports))
	}
	if supports[0].Deadline != 5000 {
		t.Fatalf("deadline = %d, want original 5000 (must not extend)", supports[0].Deadline)
	}
}

func TestNewEvidenceVersionSupersedes(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	if _, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s1", Source: "registry", EvidenceVer: "v1", Level: impl.LevelHigh, Deadline: 5000,
	}, 1100); err != nil {
		t.Fatalf("first AttachSupport returned error: %v", err)
	}
	v, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s2", Source: "registry", EvidenceVer: "v2", Level: impl.LevelMedium, Deadline: 6000,
	}, 1200)
	if err != nil {
		t.Fatalf("replacement AttachSupport returned error: %v", err)
	}
	if v.SupportCount != 1 {
		t.Fatalf("active support count = %d, want 1", v.SupportCount)
	}
	if v.Level != impl.LevelMedium {
		t.Fatalf("level = %v, want medium from replacement", v.Level)
	}
	supports, err := c.Supports("cust-1", "industry")
	if err != nil {
		t.Fatalf("Supports returned error: %v", err)
	}
	if len(supports) != 2 {
		t.Fatalf("stored supports = %d, want 2", len(supports))
	}
	byID := map[string]impl.SupportView{}
	for _, s := range supports {
		byID[s.SupportID] = s
	}
	old, ok := byID["s1"]
	if !ok || old.State != impl.SupportSuperseded {
		t.Fatalf("old support = %+v, want superseded s1", old)
	}
	replacement, ok := byID["s2"]
	if !ok || replacement.State != impl.SupportActive {
		t.Fatalf("new support = %+v, want active s2", replacement)
	}
}

func TestRetractDegradesButKeepsAssertion(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	inputs := []impl.EvidenceSupport{
		{SupportID: "s1", Source: "a", EvidenceVer: "v1", Level: impl.LevelHigh, Deadline: 50000},
		{SupportID: "s2", Source: "b", EvidenceVer: "v2", Level: impl.LevelMedium, Deadline: 50000},
		{SupportID: "s3", Source: "c", EvidenceVer: "v3", Level: impl.LevelLow, Deadline: 50000},
	}
	for _, in := range inputs {
		if _, err := c.AttachSupport("cust-1", "industry", in, 1100); err != nil {
			t.Fatalf("AttachSupport(%s) returned error: %v", in.SupportID, err)
		}
	}
	v, err := c.RetractSupport("cust-1", "industry", "s3", 2000)
	if err != nil {
		t.Fatalf("RetractSupport returned error: %v", err)
	}
	if v.SupportCount != 2 {
		t.Fatalf("support count = %d, want 2", v.SupportCount)
	}
	if v.Level != impl.LevelMedium {
		t.Fatalf("level = %v, want medium after low support removed", v.Level)
	}
	if v.State != impl.AssertionEstablished {
		t.Fatalf("state = %v, want established", v.State)
	}
	active, _ := c.AssertionCount("cust-1")
	if active != 1 {
		t.Fatalf("active assertions = %d, want 1", active)
	}
}

func TestAllSupportsRetractedReturnsUnknown(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	if _, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s1", Source: "registry", EvidenceVer: "v1", Level: impl.LevelHigh, Deadline: 50000,
	}, 1100); err != nil {
		t.Fatalf("AttachSupport returned error: %v", err)
	}
	if _, err := c.RetractSupport("cust-1", "industry", "s1", 2000); err != nil {
		t.Fatalf("RetractSupport returned error: %v", err)
	}
	r, err := c.Resolve("cust-1", "industry", 2100)
	if err != nil {
		t.Fatalf("Resolve returned error: %v", err)
	}
	if r.Known {
		t.Fatal("Known = true, want false")
	}
	if r.Level != impl.LevelUnknown {
		t.Fatalf("level = %v, want unknown", r.Level)
	}
	if r.State != impl.AssertionInsufficient {
		t.Fatalf("state = %v, want insufficient", r.State)
	}
}

func TestResolvePointInTimeBeforeRetraction(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	if _, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s1", Source: "registry", EvidenceVer: "v1", Level: impl.LevelHigh, Deadline: 10000,
	}, 1100); err != nil {
		t.Fatalf("AttachSupport returned error: %v", err)
	}
	if _, err := c.RetractSupport("cust-1", "industry", "s1", 3000); err != nil {
		t.Fatalf("RetractSupport returned error: %v", err)
	}
	before, err := c.Resolve("cust-1", "industry", 2000)
	if err != nil {
		t.Fatalf("Resolve before returned error: %v", err)
	}
	if !before.Known || before.Level != impl.LevelHigh {
		t.Fatalf("before retraction = %+v, want known high", before)
	}
	after, err := c.Resolve("cust-1", "industry", 4000)
	if err != nil {
		t.Fatalf("Resolve after returned error: %v", err)
	}
	if after.Known {
		t.Fatal("after retraction Known = true, want false")
	}
}

func TestSupportLimit(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	for i := 0; i < impl.MaxSupportsPerAssertion; i++ {
		_, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
			SupportID:   fmt.Sprintf("s-%02d", i),
			Source:      fmt.Sprintf("source-%02d", i),
			EvidenceVer: "v1",
			Level:       impl.LevelHigh,
			Deadline:    50000,
		}, int64(1100+i))
		if err != nil {
			t.Fatalf("AttachSupport %d returned error: %v", i, err)
		}
	}
	_, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s-over", Source: "source-over", EvidenceVer: "v1", Level: impl.LevelHigh, Deadline: 50000,
	}, 2000)
	if !errors.Is(err, impl.ErrSupportLimit) {
		t.Fatalf("error = %v, want ErrSupportLimit", err)
	}
	supports, err := c.Supports("cust-1", "industry")
	if err != nil {
		t.Fatalf("Supports returned error: %v", err)
	}
	if len(supports) != impl.MaxSupportsPerAssertion {
		t.Fatalf("stored supports = %d, want %d", len(supports), impl.MaxSupportsPerAssertion)
	}
}

func TestActiveAssertionLimitArchivesOldest(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	for i := 0; i < impl.MaxActiveAssertionsPerCustomer; i++ {
		if _, err := c.Assert("cust-1", fmt.Sprintf("tag-%02d", i), impl.LevelHigh, int64(1000+i)); err != nil {
			t.Fatalf("Assert %d returned error: %v", i, err)
		}
	}
	if _, err := c.Assert("cust-1", "tag-overflow", impl.LevelHigh, 2000); err != nil {
		t.Fatalf("overflow Assert returned error: %v", err)
	}
	active, archived := c.AssertionCount("cust-1")
	if active != impl.MaxActiveAssertionsPerCustomer {
		t.Fatalf("active = %d, want %d", active, impl.MaxActiveAssertionsPerCustomer)
	}
	if archived != 1 {
		t.Fatalf("archived = %d, want 1", archived)
	}
}

func TestExpireDueRecomputesLevel(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	if _, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s1", Source: "a", EvidenceVer: "v1", Level: impl.LevelHigh, Deadline: 1500,
	}, 1100); err != nil {
		t.Fatalf("first AttachSupport returned error: %v", err)
	}
	if _, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s2", Source: "b", EvidenceVer: "v2", Level: impl.LevelMedium, Deadline: 5000,
	}, 1200); err != nil {
		t.Fatalf("second AttachSupport returned error: %v", err)
	}
	n, err := c.ExpireDue("cust-1", 1600)
	if err != nil {
		t.Fatalf("ExpireDue returned error: %v", err)
	}
	if n != 1 {
		t.Fatalf("expired supports = %d, want 1", n)
	}
	v, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1600)
	if err != nil {
		t.Fatalf("Assert after expiry returned error: %v", err)
	}
	if v.Level != impl.LevelMedium {
		t.Fatalf("level = %v, want medium after high support expired", v.Level)
	}
	if v.SupportCount != 1 {
		t.Fatalf("support count = %d, want 1", v.SupportCount)
	}
}

func TestHistoryRecordsTransitions(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	if _, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s1", Source: "registry", EvidenceVer: "v1", Level: impl.LevelHigh, Deadline: 50000,
	}, 2000); err != nil {
		t.Fatalf("AttachSupport returned error: %v", err)
	}
	history, err := c.History("cust-1", "industry")
	if err != nil {
		t.Fatalf("History returned error: %v", err)
	}
	if len(history) < 2 {
		t.Fatalf("history entries = %d, want at least 2", len(history))
	}
	if history[0].At != 1000 || history[0].Action == "" {
		t.Fatalf("first history = %+v, want a recorded transition at 1000", history[0])
	}
	if history[0].ToState != impl.AssertionCandidate {
		t.Fatalf("first history to state = %v, want candidate", history[0].ToState)
	}
	var attachEntry *impl.HistoryEntry
	for i := range history {
		if history[i].At == 2000 && history[i].ToLevel == impl.LevelHigh {
			attachEntry = &history[i]
			break
		}
	}
	if attachEntry == nil {
		t.Fatalf("history = %+v, want an entry at 2000 reaching high", history)
	}
	if attachEntry.ToState != impl.AssertionSupported {
		t.Fatalf("attach history to state = %v, want supported", attachEntry.ToState)
	}
}

func TestSnapshotRestore(t *testing.T) {
	c := impl.NewCrmTagAssertion()
	if _, err := c.Assert("cust-1", "industry", impl.LevelHigh, 1000); err != nil {
		t.Fatalf("Assert returned error: %v", err)
	}
	if _, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s1", Source: "a", EvidenceVer: "v1", Level: impl.LevelHigh, Deadline: 50000,
	}, 1100); err != nil {
		t.Fatalf("first AttachSupport returned error: %v", err)
	}
	if _, err := c.AttachSupport("cust-1", "industry", impl.EvidenceSupport{
		SupportID: "s2", Source: "b", EvidenceVer: "v2", Level: impl.LevelMedium, Deadline: 60000,
	}, 1200); err != nil {
		t.Fatalf("second AttachSupport returned error: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	restored := impl.NewCrmTagAssertion()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	active, archived := restored.AssertionCount("cust-1")
	if active != 1 || archived != 0 {
		t.Fatalf("restored counts = (%d,%d), want (1,0)", active, archived)
	}
	r, err := restored.Resolve("cust-1", "industry", 1300)
	if err != nil {
		t.Fatalf("restored Resolve returned error: %v", err)
	}
	if !r.Known || r.Level != impl.LevelMedium {
		t.Fatalf("restored resolve = %+v, want known medium", r)
	}
	supports, err := restored.Supports("cust-1", "industry")
	if err != nil {
		t.Fatalf("restored Supports returned error: %v", err)
	}
	if len(supports) != 2 {
		t.Fatalf("restored supports = %d, want 2", len(supports))
	}
}
