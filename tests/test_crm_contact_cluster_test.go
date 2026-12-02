package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-crm-05"
)

var crmBase = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func newCrmTenant(t *testing.T) *impl.CrmContactCluster {
	t.Helper()
	c := impl.NewCrmContactCluster()
	if err := c.CreateCluster("t1", "cl-1"); err != nil {
		t.Fatalf("CreateCluster(t1, cl-1): %v", err)
	}
	return c
}

func registerCrmContacts(t *testing.T, c *impl.CrmContactCluster, contactIDs ...string) {
	t.Helper()
	for _, contactID := range contactIDs {
		if err := c.RegisterContact("t1", contactID); err != nil {
			t.Fatalf("RegisterContact(%s): %v", contactID, err)
		}
	}
}

func verifyCrmChannel(t *testing.T, c *impl.CrmContactCluster, contactID, kind, value string, at time.Time) {
	t.Helper()
	if err := c.VerifyChannel("t1", contactID, kind, value, at); err != nil {
		t.Fatalf("VerifyChannel(%s, %s): %v", contactID, kind, err)
	}
}

func attachCrmContact(t *testing.T, c *impl.CrmContactCluster, contactID string) {
	t.Helper()
	if err := c.AttachContact("t1", "cl-1", contactID); err != nil {
		t.Fatalf("AttachContact(%s): %v", contactID, err)
	}
}

func containsEntry(entries []string, want string) bool {
	for _, entry := range entries {
		if entry == want {
			return true
		}
	}
	return false
}

func sameStringSet(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	g := append([]string(nil), got...)
	w := append([]string(nil), want...)
	sort.Strings(g)
	sort.Strings(w)
	for i := range g {
		if g[i] != w[i] {
			return false
		}
	}
	return true
}

func TestClusterGrowsFromSingleToMulti(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-1", "c-2")
	verifyCrmChannel(t, c, "c-1", impl.ChannelEmail, "a@example.com", crmBase)
	verifyCrmChannel(t, c, "c-2", impl.ChannelPhone, "13800000000", crmBase.Add(time.Hour))
	attachCrmContact(t, c, "c-1")

	state, err := c.ClusterState("t1", "cl-1")
	if err != nil {
		t.Fatalf("ClusterState after one member: %v", err)
	}
	if state != impl.ClusterSingle {
		t.Fatalf("state after one member = %v, want ClusterSingle", state)
	}

	attachCrmContact(t, c, "c-2")
	state, err = c.ClusterState("t1", "cl-1")
	if err != nil {
		t.Fatalf("ClusterState after two members: %v", err)
	}
	if state != impl.ClusterMulti {
		t.Fatalf("state after two members = %v, want ClusterMulti", state)
	}
	if members := c.ClusterMembers("t1", "cl-1"); !sameStringSet(members, []string{"c-1", "c-2"}) {
		t.Fatalf("members = %v, want c-1 and c-2", members)
	}
}

func TestElectionPrefersHigherPriorityChannel(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-social", "c-email")
	verifyCrmChannel(t, c, "c-social", impl.ChannelSocial, "wx-1", crmBase)
	verifyCrmChannel(t, c, "c-email", impl.ChannelEmail, "b@example.com", crmBase.Add(time.Hour))
	attachCrmContact(t, c, "c-social")
	attachCrmContact(t, c, "c-email")

	election, err := c.ElectPrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("ElectPrimary: %v", err)
	}
	if election.ContactID != "c-email" {
		t.Fatalf("primary = %s, want c-email because email outranks social", election.ContactID)
	}
	if election.ChannelKind != impl.ChannelEmail || election.ChannelValue != "b@example.com" {
		t.Fatalf("winning channel = %s/%s, want email/b@example.com", election.ChannelKind, election.ChannelValue)
	}
}

func TestElectionUsesEarlierVerificationTime(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-late", "c-early")
	verifyCrmChannel(t, c, "c-late", impl.ChannelEmail, "late@example.com", crmBase.Add(2*time.Hour))
	verifyCrmChannel(t, c, "c-early", impl.ChannelEmail, "early@example.com", crmBase)
	attachCrmContact(t, c, "c-late")
	attachCrmContact(t, c, "c-early")

	election, err := c.ElectPrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("ElectPrimary: %v", err)
	}
	if election.ContactID != "c-early" {
		t.Fatalf("primary = %s, want c-early because its channel was verified first", election.ContactID)
	}
	if !election.VerifiedAt.Equal(crmBase) {
		t.Fatalf("winning verified time = %v, want %v", election.VerifiedAt, crmBase)
	}
}

func TestElectionUsesStableIdentifierAsTiebreaker(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-b", "c-a")
	verifyCrmChannel(t, c, "c-b", impl.ChannelEmail, "b@example.com", crmBase)
	verifyCrmChannel(t, c, "c-a", impl.ChannelEmail, "a@example.com", crmBase)
	attachCrmContact(t, c, "c-b")
	attachCrmContact(t, c, "c-a")

	election, err := c.ElectPrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("ElectPrimary: %v", err)
	}
	if election.ContactID != "c-a" {
		t.Fatalf("primary = %s, want c-a because identifiers are the final tiebreaker", election.ContactID)
	}
}

func TestExpiredChannelLeavesCurrentPrimaryUntilNextElection(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-email", "c-phone")
	verifyCrmChannel(t, c, "c-email", impl.ChannelEmail, "a@example.com", crmBase)
	verifyCrmChannel(t, c, "c-phone", impl.ChannelPhone, "13900000000", crmBase.Add(time.Hour))
	attachCrmContact(t, c, "c-email")
	attachCrmContact(t, c, "c-phone")

	if election, err := c.ElectPrimary("t1", "cl-1"); err != nil || election.ContactID != "c-email" {
		t.Fatalf("first ElectPrimary = %+v, %v; want c-email", election, err)
	}
	if err := c.ExpireChannel("t1", "c-email", impl.ChannelEmail); err != nil {
		t.Fatalf("ExpireChannel: %v", err)
	}

	current, err := c.ResolvePrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("ResolvePrimary after expiry: %v", err)
	}
	if current.ContactID != "c-email" {
		t.Fatalf("current primary after expiry = %s, want c-email until the next election", current.ContactID)
	}

	next, err := c.ElectPrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("second ElectPrimary: %v", err)
	}
	if next.ContactID != "c-phone" {
		t.Fatalf("next primary = %s, want c-phone after the email channel expired", next.ContactID)
	}
	state, err := c.ChannelState("t1", "c-email", impl.ChannelEmail)
	if err != nil {
		t.Fatalf("ChannelState: %v", err)
	}
	if state != impl.ChannelExpired {
		t.Fatalf("expired channel state = %v, want ChannelExpired", state)
	}
}

func TestPrimaryChangeKeepsMembersAndHistory(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-email", "c-phone")
	verifyCrmChannel(t, c, "c-email", impl.ChannelEmail, "a@example.com", crmBase)
	verifyCrmChannel(t, c, "c-phone", impl.ChannelPhone, "13900000000", crmBase.Add(time.Hour))
	attachCrmContact(t, c, "c-email")
	attachCrmContact(t, c, "c-phone")

	if _, err := c.ElectPrimary("t1", "cl-1"); err != nil {
		t.Fatalf("first ElectPrimary: %v", err)
	}
	if err := c.ExpireChannel("t1", "c-email", impl.ChannelEmail); err != nil {
		t.Fatalf("ExpireChannel: %v", err)
	}
	if _, err := c.ElectPrimary("t1", "cl-1"); err != nil {
		t.Fatalf("second ElectPrimary: %v", err)
	}

	history := c.ElectionHistory("t1", "cl-1")
	if len(history) != 2 {
		t.Fatalf("election history length = %d, want 2", len(history))
	}
	if history[0].ContactID != "c-email" || history[1].ContactID != "c-phone" {
		t.Fatalf("history contacts = %s then %s, want c-email then c-phone", history[0].ContactID, history[1].ContactID)
	}
	if members := c.ClusterMembers("t1", "cl-1"); !sameStringSet(members, []string{"c-email", "c-phone"}) {
		t.Fatalf("members after primary switch = %v, want both contacts retained", members)
	}
}

func TestLockedClusterKeepsPrimaryUntilUnlocked(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-email", "c-phone")
	verifyCrmChannel(t, c, "c-email", impl.ChannelEmail, "a@example.com", crmBase)
	verifyCrmChannel(t, c, "c-phone", impl.ChannelPhone, "13900000000", crmBase.Add(time.Hour))
	attachCrmContact(t, c, "c-email")
	attachCrmContact(t, c, "c-phone")

	if _, err := c.ElectPrimary("t1", "cl-1"); err != nil {
		t.Fatalf("initial ElectPrimary: %v", err)
	}
	if err := c.LockCluster("t1", "cl-1"); err != nil {
		t.Fatalf("LockCluster: %v", err)
	}
	if err := c.ExpireChannel("t1", "c-email", impl.ChannelEmail); err != nil {
		t.Fatalf("ExpireChannel: %v", err)
	}

	locked, err := c.ElectPrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("ElectPrimary while locked: %v", err)
	}
	if locked.ContactID != "c-email" {
		t.Fatalf("primary while locked = %s, want c-email", locked.ContactID)
	}
	if history := c.ElectionHistory("t1", "cl-1"); len(history) != 1 {
		t.Fatalf("history while locked = %d records, want 1", len(history))
	}
	if state, err := c.ClusterState("t1", "cl-1"); err != nil || state != impl.ClusterLocked {
		t.Fatalf("cluster state while locked = %v, %v; want ClusterLocked", state, err)
	}

	if err := c.UnlockCluster("t1", "cl-1"); err != nil {
		t.Fatalf("UnlockCluster: %v", err)
	}
	after, err := c.ElectPrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("ElectPrimary after unlock: %v", err)
	}
	if after.ContactID != "c-phone" {
		t.Fatalf("primary after unlock = %s, want c-phone", after.ContactID)
	}
}

func TestRepeatedElectionWithoutChangeIsIdempotent(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-email", "c-phone")
	verifyCrmChannel(t, c, "c-email", impl.ChannelEmail, "a@example.com", crmBase)
	verifyCrmChannel(t, c, "c-phone", impl.ChannelPhone, "13900000000", crmBase.Add(time.Hour))
	attachCrmContact(t, c, "c-email")
	attachCrmContact(t, c, "c-phone")

	first, err := c.ElectPrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("first ElectPrimary: %v", err)
	}
	second, err := c.ElectPrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("second ElectPrimary: %v", err)
	}
	if first.ContactID != second.ContactID {
		t.Fatalf("repeat election changed primary from %s to %s", first.ContactID, second.ContactID)
	}
	if history := c.ElectionHistory("t1", "cl-1"); len(history) != 1 {
		t.Fatalf("history after repeat election = %d records, want 1", len(history))
	}
}

func TestConcurrentElectionProducesOnePrimaryRecord(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-email", "c-phone")
	verifyCrmChannel(t, c, "c-email", impl.ChannelEmail, "a@example.com", crmBase)
	verifyCrmChannel(t, c, "c-phone", impl.ChannelPhone, "13900000000", crmBase.Add(time.Hour))
	attachCrmContact(t, c, "c-email")
	attachCrmContact(t, c, "c-phone")

	const workers = 8
	var wg sync.WaitGroup
	results := make(chan impl.PrimaryElection, workers)
	errs := make(chan error, workers)
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			election, err := c.ElectPrimary("t1", "cl-1")
			results <- election
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ElectPrimary: %v", err)
		}
	}
	var winner string
	for election := range results {
		if winner == "" {
			winner = election.ContactID
		} else if election.ContactID != winner {
			t.Fatalf("concurrent election returned %s and %s, want one primary", winner, election.ContactID)
		}
	}
	if winner != "c-email" {
		t.Fatalf("concurrent winner = %s, want c-email", winner)
	}
	if history := c.ElectionHistory("t1", "cl-1"); len(history) != 1 {
		t.Fatalf("history after concurrent election = %d records, want exactly 1", len(history))
	}
}

func TestDetachPrimaryClearsReferenceAndReelects(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-email", "c-phone")
	verifyCrmChannel(t, c, "c-email", impl.ChannelEmail, "a@example.com", crmBase)
	verifyCrmChannel(t, c, "c-phone", impl.ChannelPhone, "13900000000", crmBase.Add(time.Hour))
	attachCrmContact(t, c, "c-email")
	attachCrmContact(t, c, "c-phone")
	if _, err := c.ElectPrimary("t1", "cl-1"); err != nil {
		t.Fatalf("initial ElectPrimary: %v", err)
	}

	if err := c.Detach("t1", "cl-1", "c-email"); err != nil {
		t.Fatalf("Detach primary: %v", err)
	}
	if _, err := c.ResolvePrimary("t1", "cl-1"); !errors.Is(err, impl.ErrNoPrimary) {
		t.Fatalf("ResolvePrimary after detaching primary error = %v, want ErrNoPrimary", err)
	}
	next, err := c.ElectPrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("ElectPrimary after detach: %v", err)
	}
	if next.ContactID != "c-phone" {
		t.Fatalf("primary after detach = %s, want c-phone", next.ContactID)
	}
	if members := c.ClusterMembers("t1", "cl-1"); !sameStringSet(members, []string{"c-phone"}) {
		t.Fatalf("members after detach = %v, want only c-phone", members)
	}
}

func TestDetachBackupKeepsPrimary(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-email", "c-phone")
	verifyCrmChannel(t, c, "c-email", impl.ChannelEmail, "a@example.com", crmBase)
	verifyCrmChannel(t, c, "c-phone", impl.ChannelPhone, "13900000000", crmBase.Add(time.Hour))
	attachCrmContact(t, c, "c-email")
	attachCrmContact(t, c, "c-phone")
	if _, err := c.ElectPrimary("t1", "cl-1"); err != nil {
		t.Fatalf("initial ElectPrimary: %v", err)
	}

	if err := c.Detach("t1", "cl-1", "c-phone"); err != nil {
		t.Fatalf("Detach backup: %v", err)
	}
	current, err := c.ResolvePrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("ResolvePrimary after detaching backup: %v", err)
	}
	if current.ContactID != "c-email" {
		t.Fatalf("primary after detaching backup = %s, want c-email", current.ContactID)
	}
	if members := c.ClusterMembers("t1", "cl-1"); !sameStringSet(members, []string{"c-email"}) {
		t.Fatalf("members after detaching backup = %v, want only c-email", members)
	}
}

func TestClusterMemberLimitGoesToManualReview(t *testing.T) {
	c := newCrmTenant(t)
	for i := 1; i <= impl.MaxClusterMembers; i++ {
		contactID := fmt.Sprintf("c-%03d", i)
		registerCrmContacts(t, c, contactID)
		verifyCrmChannel(t, c, contactID, impl.ChannelEmail, contactID+"@example.com", crmBase.Add(time.Duration(i)*time.Minute))
		attachCrmContact(t, c, contactID)
	}
	overflowID := "c-overflow"
	registerCrmContacts(t, c, overflowID)
	verifyCrmChannel(t, c, overflowID, impl.ChannelEmail, "overflow@example.com", crmBase.Add(24*time.Hour))

	err := c.AttachContact("t1", "cl-1", overflowID)
	if !errors.Is(err, impl.ErrClusterFull) {
		t.Fatalf("AttachContact beyond member limit error = %v, want ErrClusterFull", err)
	}
	if members := c.ClusterMembers("t1", "cl-1"); len(members) != impl.MaxClusterMembers {
		t.Fatalf("members after rejected attach = %d, want %d", len(members), impl.MaxClusterMembers)
	}
	want := "cluster:cl-1:" + overflowID
	if pending := c.PendingReview("t1"); !containsEntry(pending, want) {
		t.Fatalf("pending review = %v, want entry %q", pending, want)
	}
}

func TestChannelLimitGoesToManualReview(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-1")
	verifyCrmChannel(t, c, "c-1", impl.ChannelEmail, "a@example.com", crmBase)
	verifyCrmChannel(t, c, "c-1", impl.ChannelPhone, "13800000000", crmBase.Add(time.Minute))
	if err := c.VerifyChannel("t1", "c-1", impl.ChannelSocial, "wx-1", crmBase.Add(2*time.Minute)); !errors.Is(err, impl.ErrTooManyChannels) {
		t.Fatalf("third channel error = %v, want ErrTooManyChannels", err)
	}
	if state, err := c.ChannelState("t1", "c-1", impl.ChannelEmail); err != nil || state != impl.ChannelVerified {
		t.Fatalf("email channel state = %v, %v; want ChannelVerified", state, err)
	}
	want := "channel:c-1:" + impl.ChannelSocial
	if pending := c.PendingReview("t1"); !containsEntry(pending, want) {
		t.Fatalf("pending review = %v, want entry %q", pending, want)
	}
}

func TestUnverifiedContactCannotWinElection(t *testing.T) {
	c := newCrmTenant(t)
	if err := c.RegisterContact("t1", "c-empty"); err != nil {
		t.Fatalf("RegisterContact: %v", err)
	}
	registerCrmContacts(t, c, "c-social")
	verifyCrmChannel(t, c, "c-social", impl.ChannelSocial, "wx-9", crmBase)
	attachCrmContact(t, c, "c-empty")
	attachCrmContact(t, c, "c-social")

	election, err := c.ElectPrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("ElectPrimary: %v", err)
	}
	if election.ContactID != "c-social" {
		t.Fatalf("primary = %s, want c-social because the other contact has no verified channel", election.ContactID)
	}
	if members := c.ClusterMembers("t1", "cl-1"); !sameStringSet(members, []string{"c-empty", "c-social"}) {
		t.Fatalf("members = %v, want both contacts", members)
	}
}

func TestSingleMemberClusterElectsItsOnlyContact(t *testing.T) {
	c := newCrmTenant(t)
	registerCrmContacts(t, c, "c-only")
	verifyCrmChannel(t, c, "c-only", impl.ChannelSocial, "wx-only", crmBase)
	attachCrmContact(t, c, "c-only")

	election, err := c.ElectPrimary("t1", "cl-1")
	if err != nil {
		t.Fatalf("ElectPrimary on single-member cluster: %v", err)
	}
	if election.ContactID != "c-only" {
		t.Fatalf("primary = %s, want c-only", election.ContactID)
	}
	if election.ClusterID != "cl-1" || election.TenantID != "t1" {
		t.Fatalf("election identities = %s/%s, want t1/cl-1", election.TenantID, election.ClusterID)
	}
	if history := c.ElectionHistory("t1", "cl-1"); len(history) != 1 {
		t.Fatalf("history length = %d, want 1", len(history))
	}
}
