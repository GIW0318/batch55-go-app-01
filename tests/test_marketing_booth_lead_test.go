package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-marketing-10"
)

func mustScanMarketing(t *testing.T, m *impl.MarketingBoothLead, in impl.ScanInput) *impl.Lead {
	t.Helper()
	lead, err := m.Scan(in)
	if err != nil {
		t.Fatalf("Scan(%s/%s/%s): %v", in.ActivityID, in.BoothID, in.BadgeID, err)
	}
	if lead == nil {
		t.Fatalf("Scan(%s/%s/%s) returned nil lead", in.ActivityID, in.BoothID, in.BadgeID)
	}
	return lead
}

func TestScanCreatesScannedLead(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	lead := mustScanMarketing(t, m, impl.ScanInput{
		ActivityID: "act-1",
		BoothID:    "booth-1",
		BadgeID:    "badge-1",
		ScanSeq:    7,
		At:         1000,
		Contact:    impl.Contact{Name: "张三", Company: "北方工业"},
	})
	if lead.ID == "" {
		t.Fatal("lead ID is empty")
	}
	if lead.Status != impl.LeadScanned {
		t.Fatalf("status = %q, want %q", lead.Status, impl.LeadScanned)
	}
	if lead.ScanCount != 1 {
		t.Fatalf("ScanCount = %d, want 1", lead.ScanCount)
	}
	if lead.BadgeID != "badge-1" || lead.BoothID != "booth-1" || lead.ActivityID != "act-1" {
		t.Fatalf("lead key = %s/%s/%s", lead.ActivityID, lead.BoothID, lead.BadgeID)
	}
	leads := m.Leads("act-1", "booth-1")
	if len(leads) != 1 {
		t.Fatalf("Leads length = %d, want 1", len(leads))
	}
	if leads[0].Contact.Name != "张三" {
		t.Fatalf("stored contact name = %q, want 张三", leads[0].Contact.Name)
	}
}

func TestScanSameBadgeSameBoothMerges(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	first := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100})
	second := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 2, At: 200})
	if second.ID != first.ID {
		t.Fatalf("second scan ID = %q, want %q", second.ID, first.ID)
	}
	if second.ScanCount != 2 {
		t.Fatalf("ScanCount = %d, want 2", second.ScanCount)
	}
	if got := len(m.Leads("act-1", "booth-1")); got != 1 {
		t.Fatalf("Leads length = %d, want 1", got)
	}
}

func TestScanSameBadgeDifferentBoothSeparate(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	first := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100})
	second := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-2", BadgeID: "badge-1", ScanSeq: 2, At: 200})
	if first.ID == second.ID {
		t.Fatalf("different booths produced the same lead ID %q", first.ID)
	}
	if got := len(m.Leads("act-1", "booth-1")); got != 1 {
		t.Fatalf("booth-1 leads = %d, want 1", got)
	}
	if got := len(m.Leads("act-1", "booth-2")); got != 1 {
		t.Fatalf("booth-2 leads = %d, want 1", got)
	}
}

func TestScanSameBadgeDifferentActivitySeparate(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	first := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100})
	second := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-2", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 2, At: 200})
	if first.ID == second.ID {
		t.Fatalf("different activities produced the same lead ID %q", first.ID)
	}
	if got := len(m.Leads("act-2", "booth-1")); got != 1 {
		t.Fatalf("act-2 leads = %d, want 1", got)
	}
}

func TestUpsertLeadKeepsScanCount(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	lead := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100, Contact: impl.Contact{Name: "张三"}})
	lead.Contact.Name = "李四"
	lead.Contact.Email = "lisi@example.com"
	updated, err := m.UpsertLead(*lead)
	if err != nil {
		t.Fatalf("UpsertLead: %v", err)
	}
	if updated.Status != impl.LeadSupplemented {
		t.Fatalf("status = %q, want %q", updated.Status, impl.LeadSupplemented)
	}
	if updated.ScanCount != 1 {
		t.Fatalf("ScanCount = %d, want 1", updated.ScanCount)
	}
	stored := m.Leads("act-1", "booth-1")
	if len(stored) != 1 {
		t.Fatalf("Leads length = %d, want 1", len(stored))
	}
	if stored[0].Contact.Name != "李四" || stored[0].Contact.Email != "lisi@example.com" {
		t.Fatalf("stored contact = %+v", stored[0].Contact)
	}
}

func TestUpsertLeadUnknownFails(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	_, err := m.UpsertLead(impl.Lead{ID: "missing", ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-x"})
	if !errors.Is(err, impl.ErrLeadNotFound) {
		t.Fatalf("UpsertLead error = %v, want ErrLeadNotFound", err)
	}
}

func TestAttachConsentTracksVersion(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	lead := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100})
	granted, err := m.AttachConsent(lead.ID, true, 3, 1000)
	if err != nil {
		t.Fatalf("AttachConsent granted: %v", err)
	}
	if granted.Consent != impl.ConsentGranted || granted.ConsentVersion != 3 {
		t.Fatalf("consent = %q version = %d, want granted/3", granted.Consent, granted.ConsentVersion)
	}
	withdrawn, err := m.AttachConsent(lead.ID, false, 4, 2000)
	if err != nil {
		t.Fatalf("AttachConsent withdrawn: %v", err)
	}
	if withdrawn.Consent != impl.ConsentWithdrawn || withdrawn.ConsentVersion != 4 {
		t.Fatalf("consent = %q version = %d, want withdrawn/4", withdrawn.Consent, withdrawn.ConsentVersion)
	}
}

func TestBuildExportOnlyGrantedConsent(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	granted := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100})
	mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-2", ScanSeq: 2, At: 200})
	if _, err := m.AttachConsent(granted.ID, true, 2, 300); err != nil {
		t.Fatalf("AttachConsent: %v", err)
	}
	batches, err := m.BuildExport("act-1", "booth-1", 400)
	if err != nil {
		t.Fatalf("BuildExport: %v", err)
	}
	if len(batches) != 1 {
		t.Fatalf("batch count = %d, want 1", len(batches))
	}
	if len(batches[0].LeadIDs) != 1 || batches[0].LeadIDs[0] != granted.ID {
		t.Fatalf("batch leads = %v, want [%s]", batches[0].LeadIDs, granted.ID)
	}
	if batches[0].Status != impl.BatchBuilding {
		t.Fatalf("batch status = %q, want %q", batches[0].Status, impl.BatchBuilding)
	}
}

func TestBuildExportSplitsOversize(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	if err := m.SetLimits(20, 2); err != nil {
		t.Fatalf("SetLimits: %v", err)
	}
	for i := 0; i < 5; i++ {
		lead := mustScanMarketing(t, m, impl.ScanInput{
			ActivityID: "act-1",
			BoothID:    "booth-1",
			BadgeID:    "badge-" + string(rune('a'+i)),
			ScanSeq:    int64(i + 1),
			At:         int64(100 + i),
		})
		if _, err := m.AttachConsent(lead.ID, true, 1, int64(200+i)); err != nil {
			t.Fatalf("AttachConsent %d: %v", i, err)
		}
	}
	batches, err := m.BuildExport("act-1", "booth-1", 500)
	if err != nil {
		t.Fatalf("BuildExport: %v", err)
	}
	if len(batches) != 3 {
		t.Fatalf("batch count = %d, want 3", len(batches))
	}
	sizes := []int{len(batches[0].LeadIDs), len(batches[1].LeadIDs), len(batches[2].LeadIDs)}
	want := []int{2, 2, 1}
	for i := range want {
		if sizes[i] != want[i] {
			t.Fatalf("batch sizes = %v, want %v", sizes, want)
		}
	}
	seen := map[string]bool{}
	for _, batch := range batches {
		for _, id := range batch.LeadIDs {
			if seen[id] {
				t.Fatalf("lead %s exported twice", id)
			}
			seen[id] = true
		}
	}
	if len(seen) != 5 {
		t.Fatalf("exported lead count = %d, want 5", len(seen))
	}
}

func TestSealFreezesConsentSnapshot(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	lead := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100})
	if _, err := m.AttachConsent(lead.ID, true, 2, 200); err != nil {
		t.Fatalf("AttachConsent: %v", err)
	}
	batches, err := m.BuildExport("act-1", "booth-1", 300)
	if err != nil {
		t.Fatalf("BuildExport: %v", err)
	}
	if len(batches) != 1 {
		t.Fatalf("batch count = %d, want 1", len(batches))
	}
	sealed, err := m.SealBatch(batches[0].ID, 5000)
	if err != nil {
		t.Fatalf("SealBatch: %v", err)
	}
	if sealed.Status != impl.BatchSealed {
		t.Fatalf("status = %q, want %q", sealed.Status, impl.BatchSealed)
	}
	if sealed.SealedAt != 5000 {
		t.Fatalf("SealedAt = %d, want 5000", sealed.SealedAt)
	}
	if got := sealed.ConsentVersions[lead.ID]; got != 2 {
		t.Fatalf("frozen consent version = %d, want 2", got)
	}
}

func TestWithdrawalBeforeBuildExcluded(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	keep := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100})
	drop := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-2", ScanSeq: 2, At: 200})
	if _, err := m.AttachConsent(keep.ID, true, 2, 300); err != nil {
		t.Fatalf("AttachConsent keep: %v", err)
	}
	if _, err := m.AttachConsent(drop.ID, true, 2, 300); err != nil {
		t.Fatalf("AttachConsent drop: %v", err)
	}
	if _, err := m.AttachConsent(drop.ID, false, 3, 400); err != nil {
		t.Fatalf("AttachConsent withdraw: %v", err)
	}
	batches, err := m.BuildExport("act-1", "booth-1", 500)
	if err != nil {
		t.Fatalf("BuildExport: %v", err)
	}
	if len(batches) != 1 {
		t.Fatalf("batch count = %d, want 1", len(batches))
	}
	if len(batches[0].LeadIDs) != 1 || batches[0].LeadIDs[0] != keep.ID {
		t.Fatalf("batch leads = %v, want [%s]", batches[0].LeadIDs, keep.ID)
	}
}

func TestWithdrawalAfterSealAppendsNotice(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	lead := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100})
	if _, err := m.AttachConsent(lead.ID, true, 2, 200); err != nil {
		t.Fatalf("AttachConsent: %v", err)
	}
	batches, err := m.BuildExport("act-1", "booth-1", 300)
	if err != nil {
		t.Fatalf("BuildExport: %v", err)
	}
	if len(batches) != 1 {
		t.Fatalf("batch count = %d, want 1", len(batches))
	}
	if _, err := m.SealBatch(batches[0].ID, 400); err != nil {
		t.Fatalf("SealBatch: %v", err)
	}
	if _, err := m.AttachConsent(lead.ID, false, 3, 6000); err != nil {
		t.Fatalf("AttachConsent withdraw: %v", err)
	}
	notices, err := m.NotifyWithdrawal(lead.ID, 6000)
	if err != nil {
		t.Fatalf("NotifyWithdrawal: %v", err)
	}
	if len(notices) != 1 {
		t.Fatalf("notice count = %d, want 1", len(notices))
	}
	batch, err := m.Batch(batches[0].ID)
	if err != nil {
		t.Fatalf("Batch: %v", err)
	}
	if batch.Status != impl.BatchSealed {
		t.Fatalf("batch status = %q, want %q", batch.Status, impl.BatchSealed)
	}
	if len(batch.LeadIDs) != 1 || batch.LeadIDs[0] != lead.ID {
		t.Fatalf("sealed lead IDs = %v, want [%s]", batch.LeadIDs, lead.ID)
	}
	if got := batch.ConsentVersions[lead.ID]; got != 2 {
		t.Fatalf("sealed consent version = %d, want 2", got)
	}
	if got := len(m.Notices(batches[0].ID)); got != 1 {
		t.Fatalf("stored notices = %d, want 1", got)
	}
	stored := m.Leads("act-1", "booth-1")
	if len(stored) != 1 || stored[0].Status != impl.LeadWithdrawn {
		t.Fatalf("stored lead = %+v, want one withdrawn lead", stored)
	}
}

func TestDeliverRequiresSealedBatch(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	lead := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100})
	if _, err := m.AttachConsent(lead.ID, true, 1, 200); err != nil {
		t.Fatalf("AttachConsent: %v", err)
	}
	batches, err := m.BuildExport("act-1", "booth-1", 300)
	if err != nil {
		t.Fatalf("BuildExport: %v", err)
	}
	if len(batches) != 1 {
		t.Fatalf("batch count = %d, want 1", len(batches))
	}
	if err := m.Deliver(batches[0].ID); !errors.Is(err, impl.ErrBatchNotSealed) {
		t.Fatalf("Deliver before seal error = %v, want ErrBatchNotSealed", err)
	}
	if _, err := m.SealBatch(batches[0].ID, 400); err != nil {
		t.Fatalf("SealBatch: %v", err)
	}
	if err := m.Deliver(batches[0].ID); err != nil {
		t.Fatalf("Deliver after seal: %v", err)
	}
	batch, err := m.Batch(batches[0].ID)
	if err != nil {
		t.Fatalf("Batch: %v", err)
	}
	if batch.Status != impl.BatchDelivered {
		t.Fatalf("batch status = %q, want %q", batch.Status, impl.BatchDelivered)
	}
}

func TestBoothLeadLimitEnforced(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	if err := m.SetLimits(2, 10); err != nil {
		t.Fatalf("SetLimits: %v", err)
	}
	first := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100})
	mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-2", ScanSeq: 2, At: 200})
	if _, err := m.Scan(impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-3", ScanSeq: 3, At: 300}); !errors.Is(err, impl.ErrBoothFull) {
		t.Fatalf("third badge error = %v, want ErrBoothFull", err)
	}
	if got := len(m.Leads("act-1", "booth-1")); got != 2 {
		t.Fatalf("Leads length = %d, want 2", got)
	}
	repeat := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 4, At: 400})
	if repeat.ID != first.ID || repeat.ScanCount != 2 {
		t.Fatalf("repeat scan = ID %q count %d, want %q count 2", repeat.ID, repeat.ScanCount, first.ID)
	}
}

func TestSnapshotRestoreKeepsLeadsAndSeals(t *testing.T) {
	m := impl.NewMarketingBoothLead()
	lead := mustScanMarketing(t, m, impl.ScanInput{ActivityID: "act-1", BoothID: "booth-1", BadgeID: "badge-1", ScanSeq: 1, At: 100, Contact: impl.Contact{Name: "王五"}})
	if _, err := m.AttachConsent(lead.ID, true, 2, 200); err != nil {
		t.Fatalf("AttachConsent: %v", err)
	}
	batches, err := m.BuildExport("act-1", "booth-1", 300)
	if err != nil {
		t.Fatalf("BuildExport: %v", err)
	}
	if len(batches) != 1 {
		t.Fatalf("batch count = %d, want 1", len(batches))
	}
	if _, err := m.SealBatch(batches[0].ID, 400); err != nil {
		t.Fatalf("SealBatch: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty data")
	}
	restored := impl.NewMarketingBoothLead()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	leads := restored.Leads("act-1", "booth-1")
	if len(leads) != 1 {
		t.Fatalf("restored leads = %d, want 1", len(leads))
	}
	if leads[0].Contact.Name != "王五" || leads[0].ConsentVersion != 2 {
		t.Fatalf("restored lead = %+v", leads[0])
	}
	batch, err := restored.Batch(batches[0].ID)
	if err != nil {
		t.Fatalf("restored Batch: %v", err)
	}
	if batch.Status != impl.BatchSealed || len(batch.LeadIDs) != 1 {
		t.Fatalf("restored batch = %+v", batch)
	}
}
