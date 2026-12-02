package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrContactNotFound    = errors.New("contact not found")
	ErrClusterNotFound    = errors.New("cluster not found")
	ErrClusterLocked      = errors.New("cluster locked")
	ErrClusterFull        = errors.New("cluster member limit reached")
	ErrTooManyChannels    = errors.New("contact channel limit reached")
	ErrChannelNotVerified = errors.New("channel not verified")
	ErrNoPrimary          = errors.New("cluster has no primary")
	ErrInvalidChannel     = errors.New("invalid channel kind")
	ErrInvalidValue       = errors.New("invalid channel value")
)

// Channel kinds, ordered from highest to lowest priority.
const (
	ChannelEmail  = "email"
	ChannelPhone  = "phone"
	ChannelSocial = "social"

	MaxClusterMembers     = 50
	MaxChannelsPerContact = 2
)

// ChannelState is the verification state of one channel binding.
type ChannelState int

const (
	ChannelUnverified ChannelState = iota
	ChannelVerified
	ChannelExpired
)

// ClusterState is the lifecycle state of one identity cluster.
type ClusterState int

const (
	ClusterSingle ClusterState = iota
	ClusterMulti
	ClusterLocked
)

// Channel is one verified or unverified channel binding of a contact.
type Channel struct {
	Kind       string
	Value      string
	State      ChannelState
	VerifiedAt time.Time
}

// Contact is one contact record with its channel bindings.
type Contact struct {
	TenantID  string
	ContactID string
	Channels  []Channel

	archived bool
}

// Cluster is one identity cluster with its current member list.
type Cluster struct {
	TenantID  string
	ClusterID string
	State     ClusterState
	Members   []string
}

// PrimaryElection is one recorded decision of a cluster's primary contact.
type PrimaryElection struct {
	TenantID     string
	ClusterID    string
	ContactID    string
	ChannelKind  string
	ChannelValue string
	VerifiedAt   time.Time
	ElectedAt    time.Time
}

// CrmContactCluster owns identity clusters, channel verification and primary
// elections. Every record is tenant scoped, and one mutex guards the whole
// registry so elections, locks and detach operations run as serialized
// critical sections over the verification snapshot taken under the lock.
type CrmContactCluster struct {
	mu        sync.Mutex
	clusters  map[string]*Cluster
	contacts  map[string]*Contact
	history   map[string][]PrimaryElection
	primary   map[string]*PrimaryElection
	pending   map[string][]string
	lastElect time.Time
}

// NewCrmContactCluster creates an empty cluster registry.
func NewCrmContactCluster() *CrmContactCluster {
	return &CrmContactCluster{
		clusters: map[string]*Cluster{},
		contacts: map[string]*Contact{},
		history:  map[string][]PrimaryElection{},
		primary:  map[string]*PrimaryElection{},
		pending:  map[string][]string{},
	}
}

func clusterRecordKey(tenantID, clusterID string) string {
	return tenantID + "\x00" + clusterID
}

func contactRecordKey(tenantID, contactID string) string {
	return tenantID + "\x00" + contactID
}

// channelRank returns the election priority rank of a channel kind. Lower
// values win: email outranks phone, which outranks social.
func channelRank(kind string) (int, bool) {
	switch kind {
	case ChannelEmail:
		return 0, true
	case ChannelPhone:
		return 1, true
	case ChannelSocial:
		return 2, true
	default:
		return 0, false
	}
}

func stateForMembers(memberCount int) ClusterState {
	if memberCount >= 2 {
		return ClusterMulti
	}
	return ClusterSingle
}

// addPendingReview records an overflow item for a tenant. The formatted entry
// string is the stable identity of the item, so repeating the same rejected
// operation keeps the review queue free of duplicate rows. The caller holds c.mu.
func (c *CrmContactCluster) addPendingReview(tenantID, entry string) {
	for _, existing := range c.pending[tenantID] {
		if existing == entry {
			return
		}
	}
	c.pending[tenantID] = append(c.pending[tenantID], entry)
}

// CreateCluster registers a new, empty cluster inside one tenant boundary.
func (c *CrmContactCluster) CreateCluster(tenantID, clusterID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := clusterRecordKey(tenantID, clusterID)
	if _, exists := c.clusters[key]; exists {
		return fmt.Errorf("create cluster %q/%q: cluster already exists", tenantID, clusterID)
	}
	c.clusters[key] = &Cluster{
		TenantID:  tenantID,
		ClusterID: clusterID,
		State:     ClusterSingle,
		Members:   []string{},
	}
	return nil
}

// RegisterContact registers a contact without any channel binding.
func (c *CrmContactCluster) RegisterContact(tenantID, contactID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := contactRecordKey(tenantID, contactID)
	if _, exists := c.contacts[key]; exists {
		return fmt.Errorf("register contact %q/%q: contact already exists", tenantID, contactID)
	}
	c.contacts[key] = &Contact{
		TenantID:  tenantID,
		ContactID: contactID,
		Channels:  []Channel{},
	}
	return nil
}

// VerifyChannel records a verified channel binding for a contact. Re-verifying
// the same kind updates that binding (and can revive an expired one); a new
// kind beyond the per-contact hard limit is rejected and queued for review.
func (c *CrmContactCluster) VerifyChannel(tenantID, contactID, kind, value string, at time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	contact, ok := c.contacts[contactRecordKey(tenantID, contactID)]
	if !ok {
		return fmt.Errorf("verify channel: %w: tenant=%s contact=%s", ErrContactNotFound, tenantID, contactID)
	}
	if _, valid := channelRank(kind); !valid {
		return fmt.Errorf("verify channel: %w: kind=%q", ErrInvalidChannel, kind)
	}
	if value == "" {
		return fmt.Errorf("verify channel: %w: tenant=%s contact=%s kind=%s", ErrInvalidValue, tenantID, contactID, kind)
	}

	for i := range contact.Channels {
		if contact.Channels[i].Kind == kind {
			contact.Channels[i].Value = value
			contact.Channels[i].State = ChannelVerified
			contact.Channels[i].VerifiedAt = at
			return nil
		}
	}

	if len(contact.Channels) >= MaxChannelsPerContact {
		c.addPendingReview(tenantID, fmt.Sprintf("channel:%s:%s", contactID, kind))
		return fmt.Errorf("verify channel %s for contact %s: %w", kind, contactID, ErrTooManyChannels)
	}

	contact.Channels = append(contact.Channels, Channel{
		Kind:       kind,
		Value:      value,
		State:      ChannelVerified,
		VerifiedAt: at,
	})
	return nil
}

// ExpireChannel marks a verified channel binding as expired. The channel leaves
// the next election snapshot, but the cluster's current primary reference and
// election history are intentionally untouched until ElectPrimary runs again.
func (c *CrmContactCluster) ExpireChannel(tenantID, contactID, kind string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	contact, ok := c.contacts[contactRecordKey(tenantID, contactID)]
	if !ok {
		return fmt.Errorf("expire channel: %w: tenant=%s contact=%s", ErrContactNotFound, tenantID, contactID)
	}
	if _, valid := channelRank(kind); !valid {
		return fmt.Errorf("expire channel: %w: kind=%q", ErrInvalidChannel, kind)
	}

	for i := range contact.Channels {
		if contact.Channels[i].Kind == kind {
			if contact.Channels[i].State == ChannelVerified {
				contact.Channels[i].State = ChannelExpired
			}
			return nil
		}
	}
	return fmt.Errorf("expire channel %s: %w: contact=%s has no such binding", kind, ErrChannelNotVerified, contactID)
}

// AttachContact puts a registered contact into a cluster. A cluster already at
// its member hard limit rejects the attachment, leaves the membership unchanged
// and queues the overflow item for manual review.
func (c *CrmContactCluster) AttachContact(tenantID, clusterID, contactID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := clusterRecordKey(tenantID, clusterID)
	cluster, ok := c.clusters[key]
	if !ok {
		return fmt.Errorf("attach contact: %w: tenant=%s cluster=%s", ErrClusterNotFound, tenantID, clusterID)
	}
	if _, ok := c.contacts[contactRecordKey(tenantID, contactID)]; !ok {
		return fmt.Errorf("attach contact: %w: tenant=%s contact=%s", ErrContactNotFound, tenantID, contactID)
	}
	for _, member := range cluster.Members {
		if member == contactID {
			return nil
		}
	}

	if len(cluster.Members) >= MaxClusterMembers {
		c.addPendingReview(tenantID, fmt.Sprintf("cluster:%s:%s", clusterID, contactID))
		return fmt.Errorf("attach contact %s to cluster %s: %w", contactID, clusterID, ErrClusterFull)
	}

	cluster.Members = append(cluster.Members, contactID)
	if cluster.State != ClusterLocked {
		cluster.State = stateForMembers(len(cluster.Members))
	}
	return nil
}

// Detach removes a contact from a cluster. Removing the current primary clears
// the cluster's primary reference immediately so the next election re-adjudicates;
// removing a backup leaves the current primary unchanged. Election history is
// never modified.
func (c *CrmContactCluster) Detach(tenantID, clusterID, contactID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := clusterRecordKey(tenantID, clusterID)
	cluster, ok := c.clusters[key]
	if !ok {
		return fmt.Errorf("detach contact: %w: tenant=%s cluster=%s", ErrClusterNotFound, tenantID, clusterID)
	}

	index := -1
	for i, member := range cluster.Members {
		if member == contactID {
			index = i
			break
		}
	}
	if index == -1 {
		return fmt.Errorf("detach contact: %w: contact %s is not a member of cluster %s", ErrContactNotFound, contactID, clusterID)
	}

	cluster.Members = append(cluster.Members[:index], cluster.Members[index+1:]...)

	if current := c.primary[key]; current != nil && current.ContactID == contactID {
		delete(c.primary, key)
	}

	if cluster.State != ClusterLocked {
		cluster.State = stateForMembers(len(cluster.Members))
	}
	return nil
}

// LockCluster freezes primary re-adjudication for a cluster. The locked state
// is preserved across membership changes until UnlockCluster restores the
// single/multi state from the current member count.
func (c *CrmContactCluster) LockCluster(tenantID, clusterID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	cluster, ok := c.clusters[clusterRecordKey(tenantID, clusterID)]
	if !ok {
		return fmt.Errorf("lock cluster: %w: tenant=%s cluster=%s", ErrClusterNotFound, tenantID, clusterID)
	}
	cluster.State = ClusterLocked
	return nil
}

// UnlockCluster re-enables elections and restores the single/multi state based
// on the cluster's current member count.
func (c *CrmContactCluster) UnlockCluster(tenantID, clusterID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	cluster, ok := c.clusters[clusterRecordKey(tenantID, clusterID)]
	if !ok {
		return fmt.Errorf("unlock cluster: %w: tenant=%s cluster=%s", ErrClusterNotFound, tenantID, clusterID)
	}
	cluster.State = stateForMembers(len(cluster.Members))
	return nil
}

// candidate is one verified channel taking part in a ranking snapshot.
type candidate struct {
	contactID string
	rank      int
	channel   Channel
}

// choosePrimary builds the current verification snapshot of the cluster's
// members and returns the winning tuple. The caller must hold c.mu. Archived
// contacts are excluded; only verified channels participate.
func (c *CrmContactCluster) choosePrimary(tenantID string, cluster *Cluster) (PrimaryElection, bool) {
	candidates := make([]candidate, 0, len(cluster.Members))
	for _, contactID := range cluster.Members {
		contact := c.contacts[contactRecordKey(tenantID, contactID)]
		if contact == nil || contact.archived {
			continue
		}
		for _, channel := range contact.Channels {
			if channel.State != ChannelVerified {
				continue
			}
			rank, valid := channelRank(channel.Kind)
			if !valid {
				continue
			}
			candidates = append(candidates, candidate{
				contactID: contactID,
				rank:      rank,
				channel:   channel,
			})
		}
	}

	if len(candidates) == 0 {
		return PrimaryElection{}, false
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if !a.channel.VerifiedAt.Equal(b.channel.VerifiedAt) {
			return a.channel.VerifiedAt.Before(b.channel.VerifiedAt)
		}
		if a.contactID != b.contactID {
			return a.contactID < b.contactID
		}
		if a.channel.Kind != b.channel.Kind {
			return a.channel.Kind < b.channel.Kind
		}
		return a.channel.Value < b.channel.Value
	})

	winner := candidates[0]
	return PrimaryElection{
		TenantID:     tenantID,
		ClusterID:    cluster.ClusterID,
		ContactID:    winner.contactID,
		ChannelKind:  winner.channel.Kind,
		ChannelValue: winner.channel.Value,
		VerifiedAt:   winner.channel.VerifiedAt,
		ElectedAt:    time.Now().UTC(),
	}, true
}

// ElectPrimary serializes elections for the cluster and adjudicates against
// the current verification snapshot. While locked it serves the frozen
// reference without re-adjudication or history growth. Repeating an election
// whose primary contact is unchanged returns the recorded decision and appends
// nothing; only a primary contact change appends one election record.
func (c *CrmContactCluster) ElectPrimary(tenantID, clusterID string) (PrimaryElection, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := clusterRecordKey(tenantID, clusterID)
	cluster, ok := c.clusters[key]
	if !ok {
		return PrimaryElection{}, fmt.Errorf("elect primary: %w: tenant=%s cluster=%s", ErrClusterNotFound, tenantID, clusterID)
	}

	if cluster.State == ClusterLocked {
		if current := c.primary[key]; current != nil {
			return *current, nil
		}
		return PrimaryElection{}, fmt.Errorf("elect primary: cluster %s is locked and has no frozen primary: %w", clusterID, ErrClusterLocked)
	}

	election, found := c.choosePrimary(tenantID, cluster)
	if !found {
		return PrimaryElection{}, fmt.Errorf("elect primary: %w: tenant=%s cluster=%s", ErrNoPrimary, tenantID, clusterID)
	}

	current := c.primary[key]
	if current == nil || current.ContactID != election.ContactID {
		c.history[key] = append(c.history[key], election)
		record := election
		c.primary[key] = &record
		c.lastElect = election.ElectedAt
		return election, nil
	}

	return *current, nil
}

// ResolvePrimary returns the cluster's currently referenced primary election
// without recomputing the ranking. It returns ErrNoPrimary when no reference
// exists, for example right after the current primary was detached.
func (c *CrmContactCluster) ResolvePrimary(tenantID, clusterID string) (PrimaryElection, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	key := clusterRecordKey(tenantID, clusterID)
	if _, ok := c.clusters[key]; !ok {
		return PrimaryElection{}, fmt.Errorf("resolve primary: %w: tenant=%s cluster=%s", ErrClusterNotFound, tenantID, clusterID)
	}
	current := c.primary[key]
	if current == nil {
		return PrimaryElection{}, fmt.Errorf("resolve primary: %w: tenant=%s cluster=%s", ErrNoPrimary, tenantID, clusterID)
	}
	return *current, nil
}

// ClusterMembers returns a copy of the cluster's member identifiers.
func (c *CrmContactCluster) ClusterMembers(tenantID, clusterID string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	cluster, ok := c.clusters[clusterRecordKey(tenantID, clusterID)]
	if !ok {
		return nil
	}
	return append([]string(nil), cluster.Members...)
}

// ElectionHistory returns a copy of every recorded election of the cluster in
// append order. Election records are never removed.
func (c *CrmContactCluster) ElectionHistory(tenantID, clusterID string) []PrimaryElection {
	c.mu.Lock()
	defer c.mu.Unlock()

	history := c.history[clusterRecordKey(tenantID, clusterID)]
	if len(history) == 0 {
		return nil
	}
	return append([]PrimaryElection(nil), history...)
}

// PendingReview returns a copy of the manual-review entries for one tenant.
func (c *CrmContactCluster) PendingReview(tenantID string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	entries := c.pending[tenantID]
	if len(entries) == 0 {
		return nil
	}
	return append([]string(nil), entries...)
}

// ArchiveContact marks a contact as deregistered. Archiving neither triggers an
// election nor removes history or membership references; the next election
// skips the archived contact and lets a backup succeed.
func (c *CrmContactCluster) ArchiveContact(tenantID, contactID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	contact, ok := c.contacts[contactRecordKey(tenantID, contactID)]
	if !ok {
		return fmt.Errorf("archive contact: %w: tenant=%s contact=%s", ErrContactNotFound, tenantID, contactID)
	}
	contact.archived = true
	return nil
}

// ChannelState returns the verification state of one channel kind.
func (c *CrmContactCluster) ChannelState(tenantID, contactID, kind string) (ChannelState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	contact, ok := c.contacts[contactRecordKey(tenantID, contactID)]
	if !ok {
		return ChannelUnverified, fmt.Errorf("channel state: %w: tenant=%s contact=%s", ErrContactNotFound, tenantID, contactID)
	}
	if _, valid := channelRank(kind); !valid {
		return ChannelUnverified, fmt.Errorf("channel state: %w: kind=%q", ErrInvalidChannel, kind)
	}
	for _, channel := range contact.Channels {
		if channel.Kind == kind {
			return channel.State, nil
		}
	}
	return ChannelUnverified, nil
}

// ClusterState returns the lifecycle state of one cluster.
func (c *CrmContactCluster) ClusterState(tenantID, clusterID string) (ClusterState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	cluster, ok := c.clusters[clusterRecordKey(tenantID, clusterID)]
	if !ok {
		return ClusterSingle, fmt.Errorf("cluster state: %w: tenant=%s cluster=%s", ErrClusterNotFound, tenantID, clusterID)
	}
	return cluster.State, nil
}
