package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// ScopeDiff is the difference between an install's granted and target scopes.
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
}

// NewIntegrationInstallScopeConsent builds an empty install scope store.
func NewIntegrationInstallScopeConsent() *IntegrationInstallScopeConsent {
	return &IntegrationInstallScopeConsent{}
}

// PublishScopeSet appends one immutable scope set version.
func (i *IntegrationInstallScopeConsent) PublishScopeSet(version int, scopes []string) (ScopeSet, error) {
	return ScopeSet{}, errNotImplemented
}

// ScopeSet returns one published scope set.
func (i *IntegrationInstallScopeConsent) ScopeSet(version int) (ScopeSet, bool) {
	return ScopeSet{}, false
}

// RegisterInstall registers one tenant installation on a scope set version.
func (i *IntegrationInstallScopeConsent) RegisterInstall(installID, appID, tenantID string, version int) (Install, error) {
	return Install{}, errNotImplemented
}

// Install returns one installation.
func (i *IntegrationInstallScopeConsent) Install(installID string) (Install, bool) {
	return Install{}, false
}

// ScopeDiff returns the added, removed and unchanged scopes of an install.
func (i *IntegrationInstallScopeConsent) ScopeDiff(installID string) (ScopeDiff, error) {
	return ScopeDiff{}, errNotImplemented
}

// Consent grants the pending added scopes of one install.
func (i *IntegrationInstallScopeConsent) Consent(installID string) error {
	return errNotImplemented
}

// Reject declines the pending added scopes while keeping the old install.
func (i *IntegrationInstallScopeConsent) Reject(installID string) error {
	return errNotImplemented
}

// IssueCredential issues one credential carrying the effective granted scopes.
func (i *IntegrationInstallScopeConsent) IssueCredential(installID string) (Credential, error) {
	return Credential{}, errNotImplemented
}

// ResolveCredential returns the effective scopes of one credential.
func (i *IntegrationInstallScopeConsent) ResolveCredential(credentialID string) (Credential, error) {
	return Credential{}, errNotImplemented
}

// NarrowScopes removes scopes from an install and degrades derived credentials.
func (i *IntegrationInstallScopeConsent) NarrowScopes(installID string, scopes []string) error {
	return errNotImplemented
}

// UpgradeInstall moves one install to a newer scope set version.
func (i *IntegrationInstallScopeConsent) UpgradeInstall(installID string, newVersion int) error {
	return errNotImplemented
}

// Uninstall removes one installation from service.
func (i *IntegrationInstallScopeConsent) Uninstall(installID string) error {
	return errNotImplemented
}

// Credentials lists credentials of one install in creation order.
func (i *IntegrationInstallScopeConsent) Credentials(installID string) []Credential {
	return nil
}
