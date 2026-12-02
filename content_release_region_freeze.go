package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidContentID       = errors.New("invalid content id")
	ErrInvalidReleaseID       = errors.New("invalid release id")
	ErrInvalidRegion          = errors.New("invalid region")
	ErrInvalidDeclarationID   = errors.New("invalid declaration id")
	ErrInvalidVersion         = errors.New("invalid declaration version")
	ErrInvalidRequestKey      = errors.New("invalid retro assessment request key")
	ErrDuplicateRegion        = errors.New("duplicate region in release draft")
	ErrRegionLimit            = errors.New("release region limit reached")
	ErrContentNotFound        = errors.New("content has no release draft")
	ErrAlreadyFrozen          = errors.New("release region set already frozen")
	ErrDeclarationExists      = errors.New("declaration version already registered")
	ErrDeclarationNotFound    = errors.New("declaration version not found")
	ErrDeclarationUnavailable = errors.New("no declaration version valid at release time")
	ErrReleaseRejected        = errors.New("release rejected as a whole")
	ErrDeclarationNotPinned   = errors.New("declaration is not pinned by the release snapshot")
	ErrRetroRequired          = errors.New("region can only be added through retro assessment")
	ErrRegionAlreadyLicensed  = errors.New("region already has an active license")
	ErrRegionNotLicensed      = errors.New("region has no active license")
	ErrBadSnapshot            = errors.New("malformed release snapshot")
)

// Draft and frozen set states.
const (
	DraftStateOpen     = "open"
	ReleaseStateFrozen = "frozen"
)

// License states.
const (
	LicenseStateValid   = "valid"
	LicenseStateRevoked = "revoked"
)

// Retro assessment states.
const (
	RetroStatePassed   = "passed"
	RetroStateRejected = "rejected"
)

// ReleaseConfig carries the fixed region budget of one release.
type ReleaseConfig struct {
	MaxRegionsPerRelease int
}

// Declaration is one versioned legal or policy declaration.
type Declaration struct {
	DeclarationID string
	Version       int
	ValidFrom     time.Time
	ValidUntil    time.Time
	RegisteredAt  time.Time
}

// RegionSpec names the declaration a region should pin at freeze time.
type RegionSpec struct {
	Region        string
	DeclarationID string
}

// DeclarationReference is a region with the declaration version pinned by a release.
type DeclarationReference struct {
	Region        string
	DeclarationID string
	Version       int
}

// ReleaseDraft is the mutable region set before it is frozen.
type ReleaseDraft struct {
	ContentID string
	Revision  int
	Regions   []RegionSpec
	State     string
	CreatedAt time.Time
}

// ReleaseRegionSet is the immutable region set frozen by one release.
type ReleaseRegionSet struct {
	ContentID string
	ReleaseID string
	Revision  int
	State     string
	FrozenAt  time.Time
	Regions   []DeclarationReference
}

// RegionLicense is the access right of one region of one content.
type RegionLicense struct {
	ContentID          string
	Region             string
	DeclarationID      string
	DeclarationVersion int
	State              string
	GrantedAt          time.Time
	RevokedAt          time.Time
	RevokeReason       string
}

// RetroResult is the decision of one retro assessment request.
type RetroResult struct {
	ContentID  string
	Region     string
	RequestKey string
	State      string
	Reason     string
	License    *RegionLicense
}

// RemovalResult reports the revocation caused by removing one region.
type RemovalResult struct {
	ContentID string
	Region    string
	RemovedAt time.Time
	License   RegionLicense
}

// ImpactEntry records one content region whose license was revoked by a declaration failure.
type ImpactEntry struct {
	EventID       string
	DeclarationID string
	Version       int
	ContentID     string
	Region        string
	RevokedAt     time.Time
}

// ImpactReport is the per direct reference impact list of one declaration failure.
type ImpactReport struct {
	EventID       string
	DeclarationID string
	Version       int
	Entries       []ImpactEntry
}

// ContentReleaseRegionFreeze owns release drafts, frozen region sets and region licenses.
type ContentReleaseRegionFreeze struct {
	cfg ReleaseConfig
	now time.Time
}

// NewContentReleaseRegionFreeze builds an empty release region module.
func NewContentReleaseRegionFreeze(cfg ReleaseConfig) *ContentReleaseRegionFreeze {
	return &ContentReleaseRegionFreeze{cfg: cfg}
}

// Config returns the release region budget.
func (c *ContentReleaseRegionFreeze) Config() ReleaseConfig {
	return c.cfg
}

// SetNow moves the clock used for freezing and assessment replay.
func (c *ContentReleaseRegionFreeze) SetNow(now time.Time) {
}

// RegisterDeclaration adds one version of a declaration to the registry.
func (c *ContentReleaseRegionFreeze) RegisterDeclaration(decl Declaration) error {
	return errNotImplemented
}

// Declaration returns one registered declaration version.
func (c *ContentReleaseRegionFreeze) Declaration(declarationID string, version int) (Declaration, bool) {
	return Declaration{}, false
}

// CreateReleaseDraft builds the mutable region set of one content.
func (c *ContentReleaseRegionFreeze) CreateReleaseDraft(contentID string, regions []RegionSpec) (ReleaseDraft, error) {
	return ReleaseDraft{}, errNotImplemented
}

// FreezeRelease pins every region declaration and grants the region licenses atomically.
func (c *ContentReleaseRegionFreeze) FreezeRelease(contentID, releaseID string) (ReleaseRegionSet, error) {
	return ReleaseRegionSet{}, errNotImplemented
}

// SubmitRetroAssessment replays the pinned declaration version for one new region.
func (c *ContentReleaseRegionFreeze) SubmitRetroAssessment(contentID, region, declarationID, requestKey string) (RetroResult, error) {
	return RetroResult{}, errNotImplemented
}

// AddRegion is the direct region opening entry and never bypasses retro assessment.
func (c *ContentReleaseRegionFreeze) AddRegion(contentID, region, declarationID string) (RegionLicense, error) {
	return RegionLicense{}, errNotImplemented
}

// RemoveRegion revokes the license of one region immediately.
func (c *ContentReleaseRegionFreeze) RemoveRegion(contentID, region string) (RemovalResult, error) {
	return RemovalResult{}, errNotImplemented
}

// InvalidateDeclaration propagates one pinned declaration failure along direct references.
func (c *ContentReleaseRegionFreeze) InvalidateDeclaration(declarationID string, version int) (ImpactReport, error) {
	return ImpactReport{}, errNotImplemented
}

// ImpactList returns the impact entries recorded for one declaration failure event.
func (c *ContentReleaseRegionFreeze) ImpactList(eventID string) []ImpactEntry {
	return nil
}

// ReleaseSet returns the frozen region set of one content.
func (c *ContentReleaseRegionFreeze) ReleaseSet(contentID string) (ReleaseRegionSet, bool) {
	return ReleaseRegionSet{}, false
}

// License returns the active license of one content region.
func (c *ContentReleaseRegionFreeze) License(contentID, region string) (RegionLicense, bool) {
	return RegionLicense{}, false
}

// Licenses returns every active license of one content in region order.
func (c *ContentReleaseRegionFreeze) Licenses(contentID string) []RegionLicense {
	return nil
}

// ReviseContent records a new content revision without re-pinning frozen references.
func (c *ContentReleaseRegionFreeze) ReviseContent(contentID string) (int, error) {
	return 0, errNotImplemented
}

// Snapshot serialises the module state for recovery.
func (c *ContentReleaseRegionFreeze) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module state with a snapshot payload.
func (c *ContentReleaseRegionFreeze) Restore(data []byte) error {
	return errNotImplemented
}
