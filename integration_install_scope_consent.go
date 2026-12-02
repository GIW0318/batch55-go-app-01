package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidScopeSet    = errors.New("invalid scope set")
	ErrInvalidScope       = errors.New("invalid scope")
	ErrScopeSetVersion    = errors.New("scope set version must increase")
	ErrScopeSetNotFound   = errors.New("scope set not found")
	ErrInvalidInstall     = errors.New("invalid install")
	ErrInstallExists      = errors.New("install already exists")
	ErrInstallNotFound    = errors.New("install not found")
	ErrInstallUninstalled = errors.New("install uninstalled")
	ErrInvalidUpgrade     = errors.New("invalid scope set upgrade")
	ErrNotPendingConsent  = errors.New("install has no pending scope consent")
	ErrScopeNotGranted    = errors.New("scope is not granted")
	ErrCredentialNotFound = errors.New("credential not found")
)

// PendingConsentTTL bounds how long an install may wait for re-consent. An
// expired pending request is treated exactly like a rejection: the pending
// scopes are discarded and the old installation remains usable.
var PendingConsentTTL = 24 * time.Hour

// Install states.
const (
	InstallStateActive         = "active"
	InstallStatePendingConsent = "pending_reconsent"
	InstallStateRejected       = "rejected"
	InstallStateUninstalled    = "uninstalled"
)

// Credential states.
const (
	CredentialStateActive     = "active"
	CredentialStateDowngraded = "downgraded"
)

// ScopeSet is one immutable version of an application's scopes.
type ScopeSet struct {
	Version int
	Scopes  []string
}

// Install is one tenant's installation of an application.
type Install struct {
	ID              string
	AppID           string
	TenantID        string
	ScopeSetVersion int
	PendingVersion  int
	State           string
	GrantedScopes   []string
	PendingScopes   []string
}

// ScopeDiff is the difference between an install's active and target versions.
type ScopeDiff struct {
	InstallID string
	Added     []string
	Removed   []string
	Unchanged []string
}

// Credential is one derived access credential of an install.
type Credential struct {
	ID        string
	InstallID string
	Scopes    []string
	State     string
}

// IntegrationInstallScopeConsent owns scope sets, installs and credentials.
type IntegrationInstallScopeConsent struct {
	mu sync.Mutex

	scopeSets      map[int]ScopeSet
	maxScopeSet    int
	installs       map[string]Install
	pendingExpiry  map[string]time.Time
	credentials    map[string]Credential
	installCreds   map[string][]string
	nextCredential int
	now            func() time.Time
}

// NewIntegrationInstallScopeConsent builds an empty install scope store.
func NewIntegrationInstallScopeConsent() *IntegrationInstallScopeConsent {
	return &IntegrationInstallScopeConsent{
		scopeSets:     make(map[int]ScopeSet),
		installs:      make(map[string]Install),
		pendingExpiry: make(map[string]time.Time),
		credentials:   make(map[string]Credential),
		installCreds:  make(map[string][]string),
		now:           time.Now,
	}
}

func (i *IntegrationInstallScopeConsent) initLocked() {
	if i.scopeSets == nil {
		i.scopeSets = make(map[int]ScopeSet)
	}
	if i.installs == nil {
		i.installs = make(map[string]Install)
	}
	if i.pendingExpiry == nil {
		i.pendingExpiry = make(map[string]time.Time)
	}
	if i.credentials == nil {
		i.credentials = make(map[string]Credential)
	}
	if i.installCreds == nil {
		i.installCreds = make(map[string][]string)
	}
	if i.now == nil {
		i.now = time.Now
	}
}

func normalizeScopes(scopes []string) ([]string, error) {
	if len(scopes) == 0 {
		return nil, ErrInvalidScope
	}
	seen := make(map[string]struct{}, len(scopes))
	out := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		if scope == "" || strings.TrimSpace(scope) != scope {
			return nil, ErrInvalidScope
		}
		if _, ok := seen[scope]; ok {
			return nil, ErrInvalidScope
		}
		seen[scope] = struct{}{}
		out = append(out, scope)
	}
	sort.Strings(out)
	return out, nil
}

func cloneScopes(scopes []string) []string {
	if len(scopes) == 0 {
		return nil
	}
	return append([]string(nil), scopes...)
}

func scopeMap(scopes []string) map[string]struct{} {
	out := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		out[scope] = struct{}{}
	}
	return out
}

func difference(left, right []string) []string {
	rightSet := scopeMap(right)
	out := make([]string, 0, len(left))
	for _, scope := range left {
		if _, ok := rightSet[scope]; !ok {
			out = append(out, scope)
		}
	}
	sort.Strings(out)
	return out
}

func intersection(left, right []string) []string {
	rightSet := scopeMap(right)
	out := make([]string, 0, len(left))
	for _, scope := range left {
		if _, ok := rightSet[scope]; ok {
			out = append(out, scope)
		}
	}
	sort.Strings(out)
	return out
}

func union(left, right []string) []string {
	seen := scopeMap(left)
	out := cloneScopes(left)
	for _, scope := range right {
		if _, ok := seen[scope]; ok {
			continue
		}
		seen[scope] = struct{}{}
		out = append(out, scope)
	}
	sort.Strings(out)
	return out
}

func containsScope(scopes []string, target string) bool {
	for _, scope := range scopes {
		if scope == target {
			return true
		}
	}
	return false
}

func copyInstall(install Install) Install {
	install.GrantedScopes = cloneScopes(install.GrantedScopes)
	install.PendingScopes = cloneScopes(install.PendingScopes)
	return install
}

func copyCredential(credential Credential) Credential {
	credential.Scopes = cloneScopes(credential.Scopes)
	return credential
}

func (i *IntegrationInstallScopeConsent) copyScopeSet(version int) (ScopeSet, bool) {
	set, ok := i.scopeSets[version]
	if !ok {
		return ScopeSet{}, false
	}
	set.Scopes = cloneScopes(set.Scopes)
	return set, true
}

func (i *IntegrationInstallScopeConsent) expirePendingLocked(installID string) {
	until, ok := i.pendingExpiry[installID]
	if !ok || until.IsZero() {
		return
	}
	if i.now().Before(until) {
		return
	}
	install := i.installs[installID]
	if install.State == InstallStateUninstalled {
		delete(i.pendingExpiry, installID)
		return
	}
	install.PendingVersion = 0
	install.PendingScopes = nil
	install.State = InstallStateRejected
	i.installs[installID] = install
	delete(i.pendingExpiry, installID)
}

func (i *IntegrationInstallScopeConsent) setPendingLocked(install Install, version int, pending []string) {
	install.PendingVersion = version
	install.PendingScopes = cloneScopes(pending)
	install.State = InstallStatePendingConsent
	i.installs[install.ID] = install
	i.pendingExpiry[install.ID] = i.now().Add(PendingConsentTTL)
}

func (i *IntegrationInstallScopeConsent) clearPendingLocked(install Install, state string) Install {
	install.PendingVersion = 0
	install.PendingScopes = nil
	install.State = state
	delete(i.pendingExpiry, install.ID)
	i.installs[install.ID] = install
	return install
}

// PublishScopeSet appends one immutable scope set version.
func (i *IntegrationInstallScopeConsent) PublishScopeSet(version int, scopes []string) (ScopeSet, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()

	if version <= 0 {
		return ScopeSet{}, ErrInvalidScopeSet
	}
	if _, exists := i.scopeSets[version]; exists || version <= i.maxScopeSet {
		return ScopeSet{}, ErrScopeSetVersion
	}
	normalized, err := normalizeScopes(scopes)
	if err != nil {
		return ScopeSet{}, err
	}

	set := ScopeSet{Version: version, Scopes: normalized}
	i.scopeSets[version] = set
	i.maxScopeSet = version
	return ScopeSet{Version: version, Scopes: cloneScopes(normalized)}, nil
}

// ScopeSet returns one published scope set.
func (i *IntegrationInstallScopeConsent) ScopeSet(version int) (ScopeSet, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()
	return i.copyScopeSet(version)
}

// RegisterInstall registers one tenant installation on a scope set version.
func (i *IntegrationInstallScopeConsent) RegisterInstall(installID, appID, tenantID string, version int) (Install, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()

	if strings.TrimSpace(installID) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(tenantID) == "" {
		return Install{}, ErrInvalidInstall
	}
	if _, exists := i.installs[installID]; exists {
		return Install{}, ErrInstallExists
	}
	set, ok := i.copyScopeSet(version)
	if !ok {
		return Install{}, ErrScopeSetNotFound
	}

	install := Install{
		ID:              installID,
		AppID:           appID,
		TenantID:        tenantID,
		ScopeSetVersion: version,
		State:           InstallStateActive,
		GrantedScopes:   cloneScopes(set.Scopes),
	}
	i.installs[installID] = install
	return copyInstall(install), nil
}

// Install returns one installation.
func (i *IntegrationInstallScopeConsent) Install(installID string) (Install, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()
	i.expirePendingLocked(installID)
	install, ok := i.installs[installID]
	if !ok {
		return Install{}, false
	}
	return copyInstall(install), true
}

// ScopeDiff returns the added, removed and unchanged scopes of an install.
func (i *IntegrationInstallScopeConsent) ScopeDiff(installID string) (ScopeDiff, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()
	i.expirePendingLocked(installID)

	install, ok := i.installs[installID]
	if !ok {
		return ScopeDiff{}, ErrInstallNotFound
	}
	if install.State == InstallStateUninstalled {
		return ScopeDiff{}, ErrInstallUninstalled
	}

	base, ok := i.copyScopeSet(install.ScopeSetVersion)
	if !ok {
		return ScopeDiff{}, ErrScopeSetNotFound
	}
	target := base
	if install.PendingVersion != 0 {
		pendingSet, exists := i.copyScopeSet(install.PendingVersion)
		if !exists {
			return ScopeDiff{}, ErrScopeSetNotFound
		}
		target = pendingSet
	}

	return ScopeDiff{
		InstallID: installID,
		Added:     difference(target.Scopes, base.Scopes),
		Removed:   difference(base.Scopes, target.Scopes),
		Unchanged: intersection(base.Scopes, target.Scopes),
	}, nil
}

// Consent grants the pending added scopes of one install.
func (i *IntegrationInstallScopeConsent) Consent(installID string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()
	i.expirePendingLocked(installID)

	install, ok := i.installs[installID]
	if !ok {
		return ErrInstallNotFound
	}
	if install.State == InstallStateUninstalled {
		return ErrInstallUninstalled
	}
	if install.PendingVersion == 0 || len(install.PendingScopes) == 0 {
		return nil
	}

	install.GrantedScopes = union(install.GrantedScopes, install.PendingScopes)
	install.ScopeSetVersion = install.PendingVersion
	i.clearPendingLocked(install, InstallStateActive)
	return nil
}

// Reject declines the pending added scopes while keeping the old install.
func (i *IntegrationInstallScopeConsent) Reject(installID string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()
	i.expirePendingLocked(installID)

	install, ok := i.installs[installID]
	if !ok {
		return ErrInstallNotFound
	}
	if install.State == InstallStateUninstalled {
		return ErrInstallUninstalled
	}
	if install.PendingVersion == 0 || len(install.PendingScopes) == 0 {
		return ErrNotPendingConsent
	}

	i.clearPendingLocked(install, InstallStateRejected)
	return nil
}

// IssueCredential issues one credential carrying the effective granted scopes.
func (i *IntegrationInstallScopeConsent) IssueCredential(installID string) (Credential, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()
	i.expirePendingLocked(installID)

	install, ok := i.installs[installID]
	if !ok {
		return Credential{}, ErrInstallNotFound
	}
	if install.State == InstallStateUninstalled {
		return Credential{}, ErrInstallUninstalled
	}

	i.nextCredential++
	credential := Credential{
		ID:        fmt.Sprintf("cred-%d", i.nextCredential),
		InstallID: installID,
		Scopes:    cloneScopes(install.GrantedScopes),
		State:     CredentialStateActive,
	}
	i.credentials[credential.ID] = credential
	i.installCreds[installID] = append(i.installCreds[installID], credential.ID)
	return copyCredential(credential), nil
}

// ResolveCredential returns the effective scopes of one credential.
func (i *IntegrationInstallScopeConsent) ResolveCredential(credentialID string) (Credential, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()

	credential, ok := i.credentials[credentialID]
	if !ok {
		return Credential{}, ErrCredentialNotFound
	}
	i.expirePendingLocked(credential.InstallID)
	install, ok := i.installs[credential.InstallID]
	if !ok {
		return Credential{}, ErrInstallNotFound
	}
	if install.State == InstallStateUninstalled {
		return Credential{}, ErrInstallUninstalled
	}

	effective := intersection(credential.Scopes, install.GrantedScopes)
	state := CredentialStateActive
	if len(effective) != len(credential.Scopes) {
		state = CredentialStateDowngraded
	}
	credential.Scopes = effective
	credential.State = state
	return copyCredential(credential), nil
}

// NarrowScopes removes scopes from an install and degrades derived credentials.
func (i *IntegrationInstallScopeConsent) NarrowScopes(installID string, scopes []string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()
	i.expirePendingLocked(installID)

	normalized, err := normalizeScopes(scopes)
	if err != nil {
		return err
	}
	install, ok := i.installs[installID]
	if !ok {
		return ErrInstallNotFound
	}
	if install.State == InstallStateUninstalled {
		return ErrInstallUninstalled
	}
	for _, scope := range normalized {
		if !containsScope(install.GrantedScopes, scope) {
			return ErrScopeNotGranted
		}
	}

	remove := scopeMap(normalized)
	kept := make([]string, 0, len(install.GrantedScopes))
	for _, scope := range install.GrantedScopes {
		if _, drop := remove[scope]; !drop {
			kept = append(kept, scope)
		}
	}
	install.GrantedScopes = kept
	i.installs[installID] = install
	return nil
}

// UpgradeInstall moves one install to a newer scope set version.
func (i *IntegrationInstallScopeConsent) UpgradeInstall(installID string, newVersion int) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()
	i.expirePendingLocked(installID)

	install, ok := i.installs[installID]
	if !ok {
		return ErrInstallNotFound
	}
	if install.State == InstallStateUninstalled {
		return ErrInstallUninstalled
	}
	if _, ok := i.copyScopeSet(newVersion); !ok {
		return ErrScopeSetNotFound
	}

	// Rollback policy: a same-or-older version, including one older than an
	// already pending target, is rejected atomically. Existing pending scopes
	// are left untouched, so a rollback attempt never grants or revokes them.
	// Rolling the application content back through a newly published higher
	// version is handled below: if that version adds no scopes over the current
	// grants, any old pending request is cleared and the install becomes active.
	if newVersion <= install.ScopeSetVersion || (install.PendingVersion != 0 && newVersion <= install.PendingVersion) {
		return ErrInvalidUpgrade
	}

	target, _ := i.copyScopeSet(newVersion)
	oldGranted := cloneScopes(install.GrantedScopes)
	remaining := intersection(oldGranted, target.Scopes)
	pending := difference(target.Scopes, oldGranted)

	install.GrantedScopes = remaining
	if len(pending) == 0 {
		install.ScopeSetVersion = newVersion
		i.clearPendingLocked(install, InstallStateActive)
		return nil
	}
	i.setPendingLocked(install, newVersion, pending)
	return nil
}

// Uninstall removes one installation from service.
func (i *IntegrationInstallScopeConsent) Uninstall(installID string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()

	install, ok := i.installs[installID]
	if !ok {
		return ErrInstallNotFound
	}
	if install.State == InstallStateUninstalled {
		return nil
	}
	i.clearPendingLocked(install, InstallStateUninstalled)
	return nil
}

// Credentials lists credentials of one install in creation order.
func (i *IntegrationInstallScopeConsent) Credentials(installID string) []Credential {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.initLocked()

	ids := i.installCreds[installID]
	out := make([]Credential, 0, len(ids))
	for _, id := range ids {
		credential, ok := i.credentials[id]
		if ok {
			out = append(out, copyCredential(credential))
		}
	}
	return out
}
