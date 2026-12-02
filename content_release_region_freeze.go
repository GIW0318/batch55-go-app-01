package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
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

// snapshotMagic tags payloads produced by this module so truncated or foreign
// payloads are rejected without touching the live state.
const snapshotMagic = "gsb/batch55-go-app-content-08:content-release-region-freeze"

const snapshotVersion = 1

// directEdge is one direct reference edge from a pinned declaration version to
// the content region that pinned it. Propagation walks only these edges.
type directEdge struct {
	ContentID string `json:"content_id"`
	Region    string `json:"region"`
}

// snapshotPayload is the complete serialisable module state.
type snapshotPayload struct {
	Format             string                         `json:"format"`
	Version            int                            `json:"version"`
	Cfg                ReleaseConfig                  `json:"cfg"`
	Now                time.Time                      `json:"now"`
	Declarations       map[string]map[int]Declaration `json:"declarations"`
	Invalidated        map[string]map[int]bool        `json:"invalidated"`
	Drafts             map[string]*ReleaseDraft       `json:"drafts"`
	Sets               map[string]*ReleaseRegionSet   `json:"sets"`
	Licenses           map[string][]*RegionLicense    `json:"licenses"`
	RetroResults       map[string]RetroResult         `json:"retro_results"`
	ImpactEvents       map[string]*ImpactReport       `json:"impact_events"`
	InvalidationEvents map[string]string              `json:"invalidation_events"`
	DirectEdges        map[string][]directEdge        `json:"direct_edges"`
	Revisions          map[string]int                 `json:"revisions"`
	EventSeq           int                            `json:"event_seq"`
}

// ContentReleaseRegionFreeze owns release drafts, frozen region sets and region licenses.
type ContentReleaseRegionFreeze struct {
	mu sync.Mutex

	cfg ReleaseConfig
	now time.Time

	// declarations is declarationID -> version -> declaration record.
	declarations map[string]map[int]Declaration
	// invalidated is declarationID -> version -> invalidated flag.
	invalidated map[string]map[int]bool

	// drafts and sets are keyed by contentID.
	drafts map[string]*ReleaseDraft
	sets   map[string]*ReleaseRegionSet

	// licenseHistory is append-only per content and keeps every granted license,
	// including revoked ones; activeLicense indexes the single valid license.
	licenseHistory map[string][]*RegionLicense
	activeLicense  map[string]map[string]*RegionLicense

	// retroResults is keyed by contentID + "\x00" + requestKey for idempotency.
	retroResults map[string]RetroResult

	// impactEvents is keyed by eventID; invalidationEvents maps a pinned
	// declaration version key to its impact event for idempotent invalidation.
	impactEvents       map[string]*ImpactReport
	invalidationEvents map[string]string

	// directEdges maps declarationID + "\x00" + version to its direct reference
	// edges. Invalidation propagates along this index only.
	directEdges map[string][]directEdge

	revisions map[string]int
	eventSeq  int
}

// NewContentReleaseRegionFreeze builds an empty release region module.
func NewContentReleaseRegionFreeze(cfg ReleaseConfig) *ContentReleaseRegionFreeze {
	return &ContentReleaseRegionFreeze{
		cfg:                cfg,
		declarations:       map[string]map[int]Declaration{},
		invalidated:        map[string]map[int]bool{},
		drafts:             map[string]*ReleaseDraft{},
		sets:               map[string]*ReleaseRegionSet{},
		licenseHistory:     map[string][]*RegionLicense{},
		activeLicense:      map[string]map[string]*RegionLicense{},
		retroResults:       map[string]RetroResult{},
		impactEvents:       map[string]*ImpactReport{},
		invalidationEvents: map[string]string{},
		directEdges:        map[string][]directEdge{},
		revisions:          map[string]int{},
	}
}

// Config returns the release region budget.
func (c *ContentReleaseRegionFreeze) Config() ReleaseConfig {
	return c.cfg
}

// SetNow moves the clock used for freezing and assessment replay.
func (c *ContentReleaseRegionFreeze) SetNow(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

// ensureLocked lazily initialises every map so a zero-value instance is usable.
// Callers must hold c.mu.
func (c *ContentReleaseRegionFreeze) ensureLocked() {
	if c.declarations == nil {
		c.declarations = map[string]map[int]Declaration{}
	}
	if c.invalidated == nil {
		c.invalidated = map[string]map[int]bool{}
	}
	if c.drafts == nil {
		c.drafts = map[string]*ReleaseDraft{}
	}
	if c.sets == nil {
		c.sets = map[string]*ReleaseRegionSet{}
	}
	if c.licenseHistory == nil {
		c.licenseHistory = map[string][]*RegionLicense{}
	}
	if c.activeLicense == nil {
		c.activeLicense = map[string]map[string]*RegionLicense{}
	}
	if c.retroResults == nil {
		c.retroResults = map[string]RetroResult{}
	}
	if c.impactEvents == nil {
		c.impactEvents = map[string]*ImpactReport{}
	}
	if c.invalidationEvents == nil {
		c.invalidationEvents = map[string]string{}
	}
	if c.directEdges == nil {
		c.directEdges = map[string][]directEdge{}
	}
	if c.revisions == nil {
		c.revisions = map[string]int{}
	}
}

// clockLocked returns the configured clock, falling back to wall-clock time.
// Callers must hold c.mu.
func (c *ContentReleaseRegionFreeze) clockLocked() time.Time {
	if c.now.IsZero() {
		return time.Now()
	}
	return c.now
}

func declarationVersionKey(declarationID string, version int) string {
	return declarationID + "\x00" + fmt.Sprintf("%d", version)
}

func retroRequestKey(contentID, requestKey string) string {
	return contentID + "\x00" + requestKey
}

// declarationValidAt reports whether the version validity window covers at.
// Both ends are inclusive; generated windows use wide margins around instants.
func declarationValidAt(decl Declaration, at time.Time) bool {
	return !at.Before(decl.ValidFrom) && !at.After(decl.ValidUntil)
}

func cloneReferences(refs []DeclarationReference) []DeclarationReference {
	out := make([]DeclarationReference, len(refs))
	copy(out, refs)
	return out
}

func cloneSet(set *ReleaseRegionSet) ReleaseRegionSet {
	return ReleaseRegionSet{
		ContentID: set.ContentID,
		ReleaseID: set.ReleaseID,
		Revision:  set.Revision,
		State:     set.State,
		FrozenAt:  set.FrozenAt,
		Regions:   cloneReferences(set.Regions),
	}
}

func cloneRetroResult(result RetroResult) RetroResult {
	out := result
	if result.License != nil {
		licenseCopy := *result.License
		out.License = &licenseCopy
	}
	return out
}

func cloneImpactReport(report *ImpactReport) ImpactReport {
	out := ImpactReport{
		EventID:       report.EventID,
		DeclarationID: report.DeclarationID,
		Version:       report.Version,
		Entries:       make([]ImpactEntry, len(report.Entries)),
	}
	copy(out.Entries, report.Entries)
	return out
}

func regionListed(refs []DeclarationReference, region string) bool {
	for _, ref := range refs {
		if ref.Region == region {
			return true
		}
	}
	return false
}

// addDirectEdgeLocked records one direct reference edge without duplicates.
// Callers must hold c.mu.
func (c *ContentReleaseRegionFreeze) addDirectEdgeLocked(declarationID string, version int, contentID, region string) {
	key := declarationVersionKey(declarationID, version)
	edges := c.directEdges[key]
	for _, edge := range edges {
		if edge.ContentID == contentID && edge.Region == region {
			return
		}
	}
	c.directEdges[key] = append(edges, directEdge{ContentID: contentID, Region: region})
}

// RegisterDeclaration adds one version of a declaration to the registry.
func (c *ContentReleaseRegionFreeze) RegisterDeclaration(decl Declaration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()

	if decl.DeclarationID == "" {
		return ErrInvalidDeclarationID
	}
	if decl.Version <= 0 {
		return ErrInvalidVersion
	}
	versions, ok := c.declarations[decl.DeclarationID]
	if !ok {
		versions = map[int]Declaration{}
		c.declarations[decl.DeclarationID] = versions
	}
	if _, exists := versions[decl.Version]; exists {
		return ErrDeclarationExists
	}
	if decl.RegisteredAt.IsZero() {
		decl.RegisteredAt = c.clockLocked()
	}
	versions[decl.Version] = decl
	return nil
}

// Declaration returns one registered declaration version.
func (c *ContentReleaseRegionFreeze) Declaration(declarationID string, version int) (Declaration, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	decl, ok := c.declarations[declarationID][version]
	return decl, ok
}

// CreateReleaseDraft builds the mutable region set of one content.
// Draft creation never grants licenses and never touches the frozen boundary.
func (c *ContentReleaseRegionFreeze) CreateReleaseDraft(contentID string, regions []RegionSpec) (ReleaseDraft, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()

	if contentID == "" {
		return ReleaseDraft{}, ErrInvalidContentID
	}
	seen := make(map[string]struct{}, len(regions))
	for _, spec := range regions {
		if spec.Region == "" {
			return ReleaseDraft{}, ErrInvalidRegion
		}
		if spec.DeclarationID == "" {
			return ReleaseDraft{}, ErrInvalidDeclarationID
		}
		if _, duplicated := seen[spec.Region]; duplicated {
			return ReleaseDraft{}, ErrDuplicateRegion
		}
		seen[spec.Region] = struct{}{}
	}
	if len(regions) > c.cfg.MaxRegionsPerRelease {
		return ReleaseDraft{}, ErrRegionLimit
	}

	revision := c.revisions[contentID]
	if revision <= 0 {
		revision = 1
		c.revisions[contentID] = revision
	}
	specs := make([]RegionSpec, len(regions))
	copy(specs, regions)

	draft := &ReleaseDraft{
		ContentID: contentID,
		Revision:  revision,
		Regions:   specs,
		State:     DraftStateOpen,
		CreatedAt: c.clockLocked(),
	}
	c.drafts[contentID] = draft

	out := *draft
	out.Regions = make([]RegionSpec, len(specs))
	copy(out.Regions, specs)
	return out, nil
}

// FreezeRelease pins every region declaration and grants the region licenses
// atomically. Every pin is resolved first; a single unpinnable region rejects
// the whole release and leaves the open draft retryable.
func (c *ContentReleaseRegionFreeze) FreezeRelease(contentID, releaseID string) (ReleaseRegionSet, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()

	if contentID == "" {
		return ReleaseRegionSet{}, ErrInvalidContentID
	}
	if releaseID == "" {
		return ReleaseRegionSet{}, ErrInvalidReleaseID
	}
	draft := c.drafts[contentID]
	if draft == nil {
		return ReleaseRegionSet{}, ErrContentNotFound
	}
	if draft.State == ReleaseStateFrozen || c.sets[contentID] != nil {
		return ReleaseRegionSet{}, ErrAlreadyFrozen
	}

	now := c.clockLocked()
	pinned := make([]DeclarationReference, 0, len(draft.Regions))
	for _, spec := range draft.Regions {
		pinnedVersion := 0
		for version, decl := range c.declarations[spec.DeclarationID] {
			if version > pinnedVersion && declarationValidAt(decl, now) {
				pinnedVersion = version
			}
		}
		if pinnedVersion == 0 {
			// Whole-release rejection: no set, no license and no edge is written.
			return ReleaseRegionSet{}, ErrReleaseRejected
		}
		pinned = append(pinned, DeclarationReference{
			Region:        spec.Region,
			DeclarationID: spec.DeclarationID,
			Version:       pinnedVersion,
		})
	}

	set := &ReleaseRegionSet{
		ContentID: contentID,
		ReleaseID: releaseID,
		Revision:  draft.Revision,
		State:     ReleaseStateFrozen,
		FrozenAt:  now,
		Regions:   pinned,
	}
	c.sets[contentID] = set
	draft.State = ReleaseStateFrozen

	if c.activeLicense[contentID] == nil {
		c.activeLicense[contentID] = map[string]*RegionLicense{}
	}
	for _, ref := range pinned {
		license := &RegionLicense{
			ContentID:          contentID,
			Region:             ref.Region,
			DeclarationID:      ref.DeclarationID,
			DeclarationVersion: ref.Version,
			State:              LicenseStateValid,
			GrantedAt:          now,
		}
		c.licenseHistory[contentID] = append(c.licenseHistory[contentID], license)
		c.activeLicense[contentID][ref.Region] = license
		c.addDirectEdgeLocked(ref.DeclarationID, ref.Version, contentID, ref.Region)
	}
	return cloneSet(set), nil
}

// SubmitRetroAssessment replays the snapshot-pinned declaration version for one
// new region. It never consults the latest registered version. The request key
// makes the assessment idempotent; a region with an active license is rejected.
func (c *ContentReleaseRegionFreeze) SubmitRetroAssessment(contentID, region, declarationID, requestKey string) (RetroResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()

	if requestKey == "" {
		return RetroResult{}, ErrInvalidRequestKey
	}
	if contentID == "" {
		return RetroResult{}, ErrInvalidContentID
	}
	if region == "" {
		return RetroResult{}, ErrInvalidRegion
	}
	if declarationID == "" {
		return RetroResult{}, ErrInvalidDeclarationID
	}

	key := retroRequestKey(contentID, requestKey)
	if cached, ok := c.retroResults[key]; ok {
		return cloneRetroResult(cached), nil
	}

	set := c.sets[contentID]
	if set == nil {
		return RetroResult{}, ErrContentNotFound
	}
	if active := c.activeLicense[contentID][region]; active != nil && active.State == LicenseStateValid {
		return RetroResult{}, ErrRegionAlreadyLicensed
	}

	// The declaration id must be pinned somewhere in this content snapshot; the
	// replayed version is the pinned one, never the current registry head.
	pinnedVersion := 0
	pinned := false
	for _, ref := range set.Regions {
		if ref.DeclarationID == declarationID {
			pinnedVersion = ref.Version
			pinned = true
			break
		}
	}
	if !pinned {
		return RetroResult{}, ErrDeclarationNotPinned
	}

	pinnedDecl, registered := c.declarations[declarationID][pinnedVersion]

	// Replay step 1: validity window evaluated at the release instant.
	if !registered || !declarationValidAt(pinnedDecl, set.FrozenAt) {
		result := RetroResult{
			ContentID:  contentID,
			Region:     region,
			RequestKey: requestKey,
			State:      RetroStateRejected,
			Reason:     "pinned declaration version was not valid at the release time",
		}
		c.retroResults[key] = cloneRetroResult(result)
		return cloneRetroResult(result), nil
	}

	// Replay step 2: the pinned version must not have been invalidated.
	if c.invalidated[declarationID] != nil && c.invalidated[declarationID][pinnedVersion] {
		result := RetroResult{
			ContentID:  contentID,
			Region:     region,
			RequestKey: requestKey,
			State:      RetroStateRejected,
			Reason:     "pinned declaration version has been invalidated",
		}
		c.retroResults[key] = cloneRetroResult(result)
		return cloneRetroResult(result), nil
	}

	now := c.clockLocked()
	license := &RegionLicense{
		ContentID:          contentID,
		Region:             region,
		DeclarationID:      declarationID,
		DeclarationVersion: pinnedVersion,
		State:              LicenseStateValid,
		GrantedAt:          now,
	}
	c.licenseHistory[contentID] = append(c.licenseHistory[contentID], license)
	if c.activeLicense[contentID] == nil {
		c.activeLicense[contentID] = map[string]*RegionLicense{}
	}
	c.activeLicense[contentID][region] = license

	// A genuinely new region extends the frozen boundary once; a removed region
	// re-entering through assessment keeps its existing boundary entry.
	if !regionListed(set.Regions, region) {
		set.Regions = append(set.Regions, DeclarationReference{
			Region:        region,
			DeclarationID: declarationID,
			Version:       pinnedVersion,
		})
	}
	// The assessment creates the direct reference edge for the granted license,
	// including a re-joined region pinned to a different declaration version.
	c.addDirectEdgeLocked(declarationID, pinnedVersion, contentID, region)

	result := RetroResult{
		ContentID:  contentID,
		Region:     region,
		RequestKey: requestKey,
		State:      RetroStatePassed,
		License:    license,
	}
	c.retroResults[key] = cloneRetroResult(result)
	return cloneRetroResult(result), nil
}

// AddRegion is the direct region opening entry and never bypasses retro assessment.
func (c *ContentReleaseRegionFreeze) AddRegion(contentID, region, declarationID string) (RegionLicense, error) {
	return RegionLicense{}, ErrRetroRequired
}

// RemoveRegion revokes the license of one region immediately. The frozen
// boundary and the reference edges are retained; a removed license never
// resurrects and re-entry requires a fresh retro assessment.
func (c *ContentReleaseRegionFreeze) RemoveRegion(contentID, region string) (RemovalResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()

	if contentID == "" {
		return RemovalResult{}, ErrInvalidContentID
	}
	if region == "" {
		return RemovalResult{}, ErrInvalidRegion
	}
	active := c.activeLicense[contentID][region]
	if active == nil || active.State != LicenseStateValid {
		return RemovalResult{}, ErrRegionNotLicensed
	}

	now := c.clockLocked()
	active.State = LicenseStateRevoked
	active.RevokedAt = now
	active.RevokeReason = "region-removed"
	delete(c.activeLicense[contentID], region)

	return RemovalResult{
		ContentID: contentID,
		Region:    region,
		RemovedAt: now,
		License:   *active,
	}, nil
}

// InvalidateDeclaration propagates one pinned declaration failure along the
// direct reference edges of exactly that declaration version. Only active
// licenses referencing the version are revoked and each is registered once.
// Repeating the same invalidation returns the original impact report.
func (c *ContentReleaseRegionFreeze) InvalidateDeclaration(declarationID string, version int) (ImpactReport, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()

	if declarationID == "" {
		return ImpactReport{}, ErrInvalidDeclarationID
	}
	if version <= 0 {
		return ImpactReport{}, ErrInvalidVersion
	}

	edgeKey := declarationVersionKey(declarationID, version)
	if eventID, ok := c.invalidationEvents[edgeKey]; ok {
		if report := c.impactEvents[eventID]; report != nil {
			return cloneImpactReport(report), nil
		}
	}

	c.eventSeq++
	eventID := fmt.Sprintf("impact-event-%d", c.eventSeq)

	if c.invalidated[declarationID] == nil {
		c.invalidated[declarationID] = map[int]bool{}
	}
	c.invalidated[declarationID][version] = true

	now := c.clockLocked()
	report := &ImpactReport{
		EventID:       eventID,
		DeclarationID: declarationID,
		Version:       version,
		Entries:       []ImpactEntry{},
	}

	// Walk only the direct reference edge index; no region-table scan and no
	// transitive closure. Already revoked regions have no active license and
	// are not counted in the impact list.
	for _, edge := range c.directEdges[edgeKey] {
		active := c.activeLicense[edge.ContentID][edge.Region]
		if active == nil || active.State != LicenseStateValid {
			continue
		}
		if active.DeclarationID != declarationID || active.DeclarationVersion != version {
			continue
		}

		active.State = LicenseStateRevoked
		active.RevokedAt = now
		active.RevokeReason = "declaration-invalidated"
		delete(c.activeLicense[edge.ContentID], edge.Region)

		report.Entries = append(report.Entries, ImpactEntry{
			EventID:       eventID,
			DeclarationID: declarationID,
			Version:       version,
			ContentID:     edge.ContentID,
			Region:        edge.Region,
			RevokedAt:     now,
		})
	}

	c.impactEvents[eventID] = report
	c.invalidationEvents[edgeKey] = eventID
	return cloneImpactReport(report), nil
}

// ImpactList returns the impact entries recorded for one declaration failure event.
func (c *ContentReleaseRegionFreeze) ImpactList(eventID string) []ImpactEntry {
	c.mu.Lock()
	defer c.mu.Unlock()

	report := c.impactEvents[eventID]
	if report == nil {
		return []ImpactEntry{}
	}
	entries := make([]ImpactEntry, len(report.Entries))
	copy(entries, report.Entries)
	return entries
}

// ReleaseSet returns the frozen region set of one content as an immutable copy.
func (c *ContentReleaseRegionFreeze) ReleaseSet(contentID string) (ReleaseRegionSet, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	set := c.sets[contentID]
	if set == nil {
		return ReleaseRegionSet{}, false
	}
	return cloneSet(set), true
}

// License returns the active license of one content region. Revoked or absent
// licenses report ok=false.
func (c *ContentReleaseRegionFreeze) License(contentID, region string) (RegionLicense, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	license := c.activeLicense[contentID][region]
	if license == nil {
		return RegionLicense{}, false
	}
	return *license, true
}

// Licenses returns every active license of one content in frozen receipt order.
func (c *ContentReleaseRegionFreeze) Licenses(contentID string) []RegionLicense {
	c.mu.Lock()
	defer c.mu.Unlock()

	active := []RegionLicense{}
	listed := map[string]struct{}{}
	if set := c.sets[contentID]; set != nil {
		for _, ref := range set.Regions {
			listed[ref.Region] = struct{}{}
			if license := c.activeLicense[contentID][ref.Region]; license != nil {
				active = append(active, *license)
			}
		}
	}
	// Defensive tail for any active license outside the boundary listing.
	for region, license := range c.activeLicense[contentID] {
		if _, ok := listed[region]; ok || license == nil {
			continue
		}
		active = append(active, *license)
	}
	return active
}

// ReviseContent records a new content revision without re-pinning a frozen set
// or touching existing region licenses.
func (c *ContentReleaseRegionFreeze) ReviseContent(contentID string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureLocked()

	if contentID == "" {
		return 0, ErrInvalidContentID
	}
	if c.drafts[contentID] == nil && c.sets[contentID] == nil {
		return 0, ErrContentNotFound
	}

	revision := c.revisions[contentID] + 1
	c.revisions[contentID] = revision
	if draft := c.drafts[contentID]; draft != nil && draft.State == DraftStateOpen {
		draft.Revision = revision
	}
	// A frozen set keeps its pinned Revision, references and licenses untouched.
	return revision, nil
}

// Snapshot serialises the module state for recovery.
func (c *ContentReleaseRegionFreeze) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	payload := snapshotPayload{
		Format:             snapshotMagic,
		Version:            snapshotVersion,
		Cfg:                c.cfg,
		Now:                c.now,
		Declarations:       c.declarations,
		Invalidated:        c.invalidated,
		Drafts:             c.drafts,
		Sets:               c.sets,
		Licenses:           c.licenseHistory,
		RetroResults:       c.retroResults,
		ImpactEvents:       c.impactEvents,
		InvalidationEvents: c.invalidationEvents,
		DirectEdges:        c.directEdges,
		Revisions:          c.revisions,
		EventSeq:           c.eventSeq,
	}
	data, err := json.Marshal(&payload)
	if err != nil {
		return nil, fmt.Errorf("marshal release snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the module state with a snapshot payload. Any malformed or
// foreign payload returns ErrBadSnapshot and leaves the current state intact.
func (c *ContentReleaseRegionFreeze) Restore(data []byte) error {
	payload := snapshotPayload{}
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != snapshotMagic || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	declarations := payload.Declarations
	if declarations == nil {
		declarations = map[string]map[int]Declaration{}
	}
	invalidated := payload.Invalidated
	if invalidated == nil {
		invalidated = map[string]map[int]bool{}
	}
	drafts := payload.Drafts
	if drafts == nil {
		drafts = map[string]*ReleaseDraft{}
	}
	sets := payload.Sets
	if sets == nil {
		sets = map[string]*ReleaseRegionSet{}
	}
	licenseHistory := payload.Licenses
	if licenseHistory == nil {
		licenseHistory = map[string][]*RegionLicense{}
	}
	retroResults := payload.RetroResults
	if retroResults == nil {
		retroResults = map[string]RetroResult{}
	}
	impactEvents := payload.ImpactEvents
	if impactEvents == nil {
		impactEvents = map[string]*ImpactReport{}
	}
	invalidationEvents := payload.InvalidationEvents
	if invalidationEvents == nil {
		invalidationEvents = map[string]string{}
	}
	directEdges := payload.DirectEdges
	if directEdges == nil {
		directEdges = map[string][]directEdge{}
	}
	revisions := payload.Revisions
	if revisions == nil {
		revisions = map[string]int{}
	}

	// Rebuild the single-active-license index from the append-only history.
	activeLicense := map[string]map[string]*RegionLicense{}
	for contentID, licenses := range licenseHistory {
		for _, license := range licenses {
			if license == nil || license.State != LicenseStateValid {
				continue
			}
			if activeLicense[contentID] == nil {
				activeLicense[contentID] = map[string]*RegionLicense{}
			}
			activeLicense[contentID][license.Region] = license
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = payload.Cfg
	c.now = payload.Now
	c.declarations = declarations
	c.invalidated = invalidated
	c.drafts = drafts
	c.sets = sets
	c.licenseHistory = licenseHistory
	c.activeLicense = activeLicense
	c.retroResults = retroResults
	c.impactEvents = impactEvents
	c.invalidationEvents = invalidationEvents
	c.directEdges = directEdges
	c.revisions = revisions
	c.eventSeq = payload.EventSeq
	return nil
}
