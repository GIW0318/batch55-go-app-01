package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
// elections inside one tenant boundary.
type CrmContactCluster struct {
	clusters  map[string]*Cluster
	contacts  map[string]*Contact
	history   map[string][]PrimaryElection
	pending   map[string][]string
	lastElect time.Time
}

// NewCrmContactCluster creates an empty cluster registry.
func NewCrmContactCluster() *CrmContactCluster {
	return &CrmContactCluster{}
}

// CreateCluster registers a new, empty cluster.
func (c *CrmContactCluster) CreateCluster(tenantID, clusterID string) error {
	return errNotImplemented
}

// RegisterContact registers a contact without any channel binding.
func (c *CrmContactCluster) RegisterContact(tenantID, contactID string) error {
	return errNotImplemented
}

// VerifyChannel records a verified channel binding for a contact.
func (c *CrmContactCluster) VerifyChannel(tenantID, contactID, kind, value string, at time.Time) error {
	return errNotImplemented
}

// ExpireChannel marks one verified channel binding as expired.
func (c *CrmContactCluster) ExpireChannel(tenantID, contactID, kind string) error {
	return errNotImplemented
}

// AttachContact puts a contact into a cluster.
func (c *CrmContactCluster) AttachContact(tenantID, clusterID, contactID string) error {
	return errNotImplemented
}

// Detach removes a contact from a cluster.
func (c *CrmContactCluster) Detach(tenantID, clusterID, contactID string) error {
	return errNotImplemented
}

// ElectPrimary re-evaluates and records the cluster primary.
func (c *CrmContactCluster) ElectPrimary(tenantID, clusterID string) (PrimaryElection, error) {
	return PrimaryElection{}, errNotImplemented
}

// LockCluster freezes automatic primary elections of a cluster.
func (c *CrmContactCluster) LockCluster(tenantID, clusterID string) error {
	return errNotImplemented
}

// UnlockCluster re-enables automatic primary elections of a cluster.
func (c *CrmContactCluster) UnlockCluster(tenantID, clusterID string) error {
	return errNotImplemented
}

// ResolvePrimary returns the currently referenced primary election.
func (c *CrmContactCluster) ResolvePrimary(tenantID, clusterID string) (PrimaryElection, error) {
	return PrimaryElection{}, errNotImplemented
}

// ClusterMembers returns the member identifiers of a cluster.
func (c *CrmContactCluster) ClusterMembers(tenantID, clusterID string) []string {
	return nil
}

// ElectionHistory returns every recorded primary election of a cluster.
func (c *CrmContactCluster) ElectionHistory(tenantID, clusterID string) []PrimaryElection {
	return nil
}

// PendingReview returns manual-review entries for a tenant.
func (c *CrmContactCluster) PendingReview(tenantID string) []string {
	return nil
}

// ArchiveContact archives a contact, keeping historical references intact.
func (c *CrmContactCluster) ArchiveContact(tenantID, contactID string) error {
	return errNotImplemented
}

// ChannelState returns the verification state of one channel kind.
func (c *CrmContactCluster) ChannelState(tenantID, contactID, kind string) (ChannelState, error) {
	return ChannelUnverified, errNotImplemented
}

// ClusterState returns the lifecycle state of one cluster.
func (c *CrmContactCluster) ClusterState(tenantID, clusterID string) (ClusterState, error) {
	return ClusterSingle, errNotImplemented
}
