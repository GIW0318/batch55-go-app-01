package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidEvent        = errors.New("invalid bounce event")
	ErrInvalidAddress      = errors.New("invalid recipient address")
	ErrInvalidKind         = errors.New("invalid bounce kind")
	ErrInvalidCode         = errors.New("invalid SMTP code")
	ErrRecordLimit         = errors.New("bounce record limit reached")
	ErrSuppressionNotFound = errors.New("suppression not found")
	ErrNotRecoverable      = errors.New("suppression cannot be recovered automatically")
	ErrOperatorRequired    = errors.New("manual release needs an operator")
	ErrBadSnapshot         = errors.New("malformed suppression snapshot")
)

// Bounce kinds.
const (
	BounceHard      = "hard"
	BounceSoft      = "soft"
	BounceComplaint = "complaint"
)

// Suppression scopes.
const (
	ScopeGlobal    = "global"
	ScopeTenant    = "tenant"
	ScopeComplaint = "complaint"
)

// Suppression lifecycle states.
const (
	SuppressionRegistered = "registered"
	SuppressionReleased   = "released"
)

// Release methods describe how a suppression is, or may be, removed.
const (
	ReleaseAutomatic = "automatic"
	ReleaseManual    = "manual"
)

// SuppressionConfig carries the soft-bounce threshold and the hard limits.
type SuppressionConfig struct {
	SoftBounceThreshold int
	MaxRecords          int
}

// BounceEvent is one delivery report received from a sending path.
type BounceEvent struct {
	Address    string    `json:"address"`
	TenantID   string    `json:"tenant_id"`
	Kind       string    `json:"kind"`
	SMTPCode   int       `json:"smtp_code"`
	Diagnostic string    `json:"diagnostic,omitempty"`
	At         time.Time `json:"at"`
}

// BounceRecord is the ledger entry of one reported bounce.
type BounceRecord struct {
	RecordID   string    `json:"record_id"`
	Address    string    `json:"address"`
	TenantID   string    `json:"tenant_id"`
	Kind       string    `json:"kind"`
	Scope      string    `json:"scope"`
	Count      int       `json:"count"`
	At         time.Time `json:"at"`
	Diagnostic string    `json:"diagnostic,omitempty"`
}

// Suppression is one active or released suppression entry.
type Suppression struct {
	Address       string    `json:"address"`
	TenantID      string    `json:"tenant_id"`
	Kind          string    `json:"kind"`
	Scope         string    `json:"scope"`
	State         string    `json:"state"`
	Reason        string    `json:"reason,omitempty"`
	Operator      string    `json:"operator,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	ReleasedAt    time.Time `json:"released_at,omitempty"`
	Count         int       `json:"count"`
	ReleaseMethod string    `json:"release_method"`
}

// SendDecision is the pre-send check result for one tenant and address.
type SendDecision struct {
	TenantID string `json:"tenant_id"`
	Address  string `json:"address"`
	Allowed  bool   `json:"allowed"`
	Scope    string `json:"scope,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// RecoveryResult is the outcome of one automatic recovery verification.
type RecoveryResult struct {
	TenantID  string `json:"tenant_id"`
	Address   string `json:"address"`
	Recovered bool   `json:"recovered"`
	Scope     string `json:"scope,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// SuppressionTableRow is the operator-facing view of one suppression.
// Scope and release method are deliberately separate fields.
type SuppressionTableRow struct {
	Address       string `json:"address"`
	TenantID      string `json:"tenant_id"`
	Kind          string `json:"kind"`
	Scope         string `json:"scope"`
	Count         int    `json:"count"`
	State         string `json:"state"`
	ReleaseMethod string `json:"release_method"`
}

// MessagingBounceSuppression classifies bounces and scopes suppressions.
type MessagingBounceSuppression struct {
	mu sync.RWMutex

	cfg SuppressionConfig
	now time.Time

	bounces      []BounceRecord
	suppressions []Suppression
	softCounts   map[string]int
}

// NewMessagingBounceSuppression builds an empty module with the given limits.
func NewMessagingBounceSuppression(cfg SuppressionConfig) *MessagingBounceSuppression {
	return &MessagingBounceSuppression{
		cfg:        cfg,
		softCounts: make(map[string]int),
	}
}

// Config returns the threshold and limits of the module.
func (m *MessagingBounceSuppression) Config() SuppressionConfig {
	return m.cfg
}

// SetNow moves the module clock used for new records.
func (m *MessagingBounceSuppression) SetNow(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
}

// Classify maps one SMTP code to a bounce kind.
func (m *MessagingBounceSuppression) Classify(code int) (string, error) {
	switch {
	case code >= 500 && code <= 599:
		return BounceHard, nil
	case code >= 400 && code <= 499:
		return BounceSoft, nil
	default:
		return "", ErrInvalidCode
	}
}

// ReportBounce registers one hard, soft or complaint bounce.
func (m *MessagingBounceSuppression) ReportBounce(ev BounceEvent) (BounceRecord, error) {
	address := strings.TrimSpace(ev.Address)
	tenantID := strings.TrimSpace(ev.TenantID)
	if address == "" {
		return BounceRecord{}, ErrInvalidAddress
	}
	if tenantID == "" || ev.At.IsZero() {
		return BounceRecord{}, ErrInvalidEvent
	}
	if !validBounceKind(ev.Kind) {
		return BounceRecord{}, ErrInvalidKind
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.cfg.MaxRecords > 0 && len(m.bounces) >= m.cfg.MaxRecords {
		return BounceRecord{}, ErrRecordLimit
	}

	record := BounceRecord{
		RecordID:   m.nextRecordIDLocked(),
		Address:    address,
		TenantID:   tenantID,
		Kind:       ev.Kind,
		At:         ev.At,
		Diagnostic: ev.Diagnostic,
	}

	switch ev.Kind {
	case BounceHard:
		record.Scope = ScopeGlobal
		record.Count = 1
		m.registerHardLocked(address, tenantID, ev.Diagnostic, ev.At)
	case BounceSoft:
		record.Scope = ScopeTenant
		record.Count = m.incrementSoftLocked(tenantID, address, ev.Diagnostic, ev.At)
	case BounceComplaint:
		record.Scope = ScopeComplaint
		record.Count = 1
		m.registerComplaintLocked(address, tenantID, ev.Diagnostic, ev.At)
	}

	m.bounces = append(m.bounces, record)
	return record, nil
}

// RegisterComplaint registers one complaint address for manual release only.
func (m *MessagingBounceSuppression) RegisterComplaint(address, tenantID, reason string) (Suppression, error) {
	address = strings.TrimSpace(address)
	tenantID = strings.TrimSpace(tenantID)
	if address == "" {
		return Suppression{}, ErrInvalidAddress
	}
	if tenantID == "" {
		return Suppression{}, ErrInvalidEvent
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	return m.registerComplaintLocked(address, tenantID, reason, m.clockNowLocked()), nil
}

// SoftBounceCount returns the soft bounce count of one tenant and address.
func (m *MessagingBounceSuppression) SoftBounceCount(tenantID, address string) int {
	tenantID = strings.TrimSpace(tenantID)
	address = strings.TrimSpace(address)
	if tenantID == "" || address == "" {
		return 0
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.softCounts[softKey(tenantID, address)]
}

// CheckSend decides whether one tenant may send to one address.
func (m *MessagingBounceSuppression) CheckSend(tenantID, address string) (SendDecision, error) {
	tenantID = strings.TrimSpace(tenantID)
	address = strings.TrimSpace(address)
	if address == "" {
		return SendDecision{}, ErrInvalidAddress
	}
	if tenantID == "" {
		return SendDecision{}, ErrInvalidEvent
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	decision := SendDecision{TenantID: tenantID, Address: address, Allowed: true}
	if suppression, ok := m.effectiveSuppressionLocked(tenantID, address); ok {
		decision.Allowed = false
		decision.Scope = suppression.Scope
		decision.Reason = suppressionDecisionReason(suppression)
	}
	return decision, nil
}

// SuppressionFor returns the active suppression that applies to one tenant.
func (m *MessagingBounceSuppression) SuppressionFor(tenantID, address string) (Suppression, bool) {
	tenantID = strings.TrimSpace(tenantID)
	address = strings.TrimSpace(address)
	if tenantID == "" || address == "" {
		return Suppression{}, false
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.effectiveSuppressionLocked(tenantID, address)
}

// VerifyRecovery runs the automatic recovery check for one suppression.
func (m *MessagingBounceSuppression) VerifyRecovery(tenantID, address string) (RecoveryResult, error) {
	tenantID = strings.TrimSpace(tenantID)
	address = strings.TrimSpace(address)
	if address == "" {
		return RecoveryResult{}, ErrInvalidAddress
	}
	if tenantID == "" {
		return RecoveryResult{}, ErrInvalidEvent
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if idx, ok := m.activeSuppressionLocked(address, ScopeGlobal, BounceHard, ""); ok {
		return RecoveryResult{
			TenantID: tenantID,
			Address:  address,
			Scope:    ScopeGlobal,
			Reason:   m.suppressions[idx].Reason,
		}, nil
	}
	if idx, ok := m.activeSuppressionLocked(address, ScopeComplaint, BounceComplaint, ""); ok {
		return RecoveryResult{
			TenantID: tenantID,
			Address:  address,
			Scope:    ScopeComplaint,
			Reason:   m.suppressions[idx].Reason,
		}, nil
	}
	if idx, ok := m.activeSuppressionLocked(address, ScopeTenant, BounceSoft, tenantID); ok {
		m.suppressions[idx].State = SuppressionReleased
		m.suppressions[idx].ReleasedAt = m.clockNowLocked()
		m.suppressions[idx].ReleaseMethod = ReleaseAutomatic
		delete(m.softCounts, softKey(tenantID, address))
		return RecoveryResult{
			TenantID:  tenantID,
			Address:   address,
			Recovered: true,
			Scope:     ScopeTenant,
			Reason:    "soft bounce suppression recovered",
		}, nil
	}

	return RecoveryResult{}, ErrSuppressionNotFound
}

// ManualRelease releases one suppression on behalf of an operator.
func (m *MessagingBounceSuppression) ManualRelease(address, operator string) (Suppression, error) {
	operator = strings.TrimSpace(operator)
	address = strings.TrimSpace(address)
	if operator == "" {
		return Suppression{}, ErrOperatorRequired
	}
	if address == "" {
		return Suppression{}, ErrInvalidAddress
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	releasedAt := m.clockNowLocked()
	selected := -1
	for i := range m.suppressions {
		if m.suppressions[i].Address != address || m.suppressions[i].State != SuppressionRegistered {
			continue
		}
		if selected < 0 || suppressionPriority(m.suppressions[i]) < suppressionPriority(m.suppressions[selected]) {
			selected = i
		}
	}
	if selected < 0 {
		return Suppression{}, ErrSuppressionNotFound
	}

	m.suppressions[selected].State = SuppressionReleased
	m.suppressions[selected].Operator = operator
	m.suppressions[selected].ReleasedAt = releasedAt
	m.suppressions[selected].ReleaseMethod = ReleaseManual
	return m.suppressions[selected], nil
}

// SuppressionRecords returns every suppression in creation order.
func (m *MessagingBounceSuppression) SuppressionRecords() []Suppression {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneSuppressions(m.suppressions)
}

// BounceRecords returns every reported bounce in arrival order.
func (m *MessagingBounceSuppression) BounceRecords() []BounceRecord {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneBounceRecords(m.bounces)
}

// SuppressionTable returns the per-address and per-tenant operator view.
func (m *MessagingBounceSuppression) SuppressionTable() []SuppressionTableRow {
	m.mu.RLock()
	defer m.mu.RUnlock()

	rows := make([]SuppressionTableRow, 0, len(m.suppressions))
	for _, suppression := range m.suppressions {
		releaseMethod := suppression.ReleaseMethod
		if releaseMethod == "" {
			releaseMethod = defaultReleaseMethod(suppression.Kind)
		}
		rows = append(rows, SuppressionTableRow{
			Address:       suppression.Address,
			TenantID:      suppression.TenantID,
			Kind:          suppression.Kind,
			Scope:         suppression.Scope,
			Count:         suppression.Count,
			State:         suppression.State,
			ReleaseMethod: releaseMethod,
		})
	}
	return rows
}

type suppressionSnapshot struct {
	Bounces      []BounceRecord `json:"bounces"`
	Suppressions []Suppression  `json:"suppressions"`
	SoftCounts   map[string]int `json:"soft_counts"`
}

// Snapshot serialises bounces, suppressions and per-tenant soft counts.
func (m *MessagingBounceSuppression) Snapshot() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	snapshot := suppressionSnapshot{
		Bounces:      cloneBounceRecords(m.bounces),
		Suppressions: cloneSuppressions(m.suppressions),
		SoftCounts:   make(map[string]int, len(m.softCounts)),
	}
	for key, count := range m.softCounts {
		snapshot.SoftCounts[key] = count
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the module content with a snapshot payload.
func (m *MessagingBounceSuppression) Restore(data []byte) error {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	for _, field := range []string{"bounces", "suppressions", "soft_counts"} {
		raw, ok := envelope[field]
		if !ok || string(raw) == "null" {
			return ErrBadSnapshot
		}
	}

	var snapshot suppressionSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(snapshot); err != nil {
		return ErrBadSnapshot
	}

	bounces := cloneBounceRecords(snapshot.Bounces)
	suppressions := cloneSuppressions(snapshot.Suppressions)
	softCounts := make(map[string]int, len(snapshot.SoftCounts))
	for key, count := range snapshot.SoftCounts {
		softCounts[key] = count
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.bounces = bounces
	m.suppressions = suppressions
	m.softCounts = softCounts
	return nil
}

func (m *MessagingBounceSuppression) nextRecordIDLocked() string {
	used := make(map[string]struct{}, len(m.bounces))
	for _, record := range m.bounces {
		used[record.RecordID] = struct{}{}
	}
	for sequence := len(m.bounces) + 1; ; sequence++ {
		candidate := fmt.Sprintf("bounce-%d", sequence)
		if _, exists := used[candidate]; !exists {
			return candidate
		}
	}
}

func (m *MessagingBounceSuppression) incrementSoftLocked(tenantID, address, diagnostic string, at time.Time) int {
	count := m.softCounts[softKey(tenantID, address)] + 1
	m.softCounts[softKey(tenantID, address)] = count

	threshold := m.cfg.SoftBounceThreshold
	if threshold < 1 {
		threshold = 1
	}
	if count < threshold {
		return count
	}

	if idx, ok := m.activeSuppressionLocked(address, ScopeTenant, BounceSoft, tenantID); ok {
		m.suppressions[idx].Count = count
		if diagnostic != "" {
			m.suppressions[idx].Reason = diagnostic
		}
		return count
	}

	reason := diagnostic
	if reason == "" {
		reason = fmt.Sprintf("soft bounce threshold reached after %d reports", count)
	}
	m.suppressions = append(m.suppressions, Suppression{
		Address:       address,
		TenantID:      tenantID,
		Kind:          BounceSoft,
		Scope:         ScopeTenant,
		State:         SuppressionRegistered,
		Reason:        reason,
		CreatedAt:     at,
		Count:         count,
		ReleaseMethod: ReleaseAutomatic,
	})
	return count
}

func (m *MessagingBounceSuppression) registerHardLocked(address, tenantID, diagnostic string, at time.Time) Suppression {
	if idx, ok := m.activeSuppressionLocked(address, ScopeGlobal, BounceHard, ""); ok {
		if diagnostic != "" {
			m.suppressions[idx].Reason = diagnostic
		}
		return m.suppressions[idx]
	}

	reason := diagnostic
	if reason == "" {
		reason = "hard bounce; recipient address is globally suppressed"
	}
	suppression := Suppression{
		Address:       address,
		TenantID:      tenantID,
		Kind:          BounceHard,
		Scope:         ScopeGlobal,
		State:         SuppressionRegistered,
		Reason:        reason,
		CreatedAt:     at,
		Count:         1,
		ReleaseMethod: ReleaseManual,
	}
	m.suppressions = append(m.suppressions, suppression)
	return suppression
}

func (m *MessagingBounceSuppression) registerComplaintLocked(address, tenantID, reason string, at time.Time) Suppression {
	if idx, ok := m.activeSuppressionLocked(address, ScopeComplaint, BounceComplaint, ""); ok {
		if strings.TrimSpace(reason) != "" {
			m.suppressions[idx].Reason = reason
		}
		return m.suppressions[idx]
	}

	suppressionReason := strings.TrimSpace(reason)
	if suppressionReason == "" {
		suppressionReason = "complaint; manual release required"
	}
	suppression := Suppression{
		Address:       address,
		TenantID:      tenantID,
		Kind:          BounceComplaint,
		Scope:         ScopeComplaint,
		State:         SuppressionRegistered,
		Reason:        suppressionReason,
		CreatedAt:     at,
		Count:         1,
		ReleaseMethod: ReleaseManual,
	}
	m.suppressions = append(m.suppressions, suppression)
	return suppression
}

func (m *MessagingBounceSuppression) effectiveSuppressionLocked(tenantID, address string) (Suppression, bool) {
	if idx, ok := m.activeSuppressionLocked(address, ScopeGlobal, BounceHard, ""); ok {
		return m.suppressions[idx], true
	}
	if idx, ok := m.activeSuppressionLocked(address, ScopeComplaint, BounceComplaint, ""); ok {
		return m.suppressions[idx], true
	}
	if idx, ok := m.activeSuppressionLocked(address, ScopeTenant, BounceSoft, tenantID); ok {
		return m.suppressions[idx], true
	}
	return Suppression{}, false
}

func (m *MessagingBounceSuppression) activeSuppressionLocked(address, scope, kind, tenantID string) (int, bool) {
	for idx := len(m.suppressions) - 1; idx >= 0; idx-- {
		suppression := m.suppressions[idx]
		if suppression.Address != address || suppression.Scope != scope || suppression.Kind != kind {
			continue
		}
		if suppression.State != SuppressionRegistered {
			continue
		}
		if scope == ScopeTenant && suppression.TenantID != tenantID {
			continue
		}
		return idx, true
	}
	return 0, false
}

func (m *MessagingBounceSuppression) clockNowLocked() time.Time {
	if !m.now.IsZero() {
		return m.now
	}
	return time.Now()
}

func validBounceKind(kind string) bool {
	switch kind {
	case BounceHard, BounceSoft, BounceComplaint:
		return true
	default:
		return false
	}
}

func softKey(tenantID, address string) string {
	return tenantID + "\x00" + address
}

func splitSoftKey(key string) (string, string, bool) {
	parts := strings.SplitN(key, "\x00", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func suppressionPriority(suppression Suppression) int {
	switch suppression.Kind {
	case BounceHard:
		return 0
	case BounceComplaint:
		return 1
	case BounceSoft:
		return 2
	default:
		return 3
	}
}

func defaultReleaseMethod(kind string) string {
	if kind == BounceSoft {
		return ReleaseAutomatic
	}
	return ReleaseManual
}

func suppressionDecisionReason(suppression Suppression) string {
	if suppression.Reason != "" {
		return suppression.Reason
	}
	switch suppression.Kind {
	case BounceHard:
		return "hard bounce; recipient address is globally suppressed"
	case BounceComplaint:
		return "complaint; manual release required"
	case BounceSoft:
		return "soft bounce threshold reached for this tenant"
	default:
		return "address suppressed"
	}
}

func cloneBounceRecords(records []BounceRecord) []BounceRecord {
	if records == nil {
		return nil
	}
	cloned := make([]BounceRecord, len(records))
	copy(cloned, records)
	return cloned
}

func cloneSuppressions(suppressions []Suppression) []Suppression {
	if suppressions == nil {
		return nil
	}
	cloned := make([]Suppression, len(suppressions))
	copy(cloned, suppressions)
	return cloned
}

func validateSnapshot(snapshot suppressionSnapshot) error {
	for _, record := range snapshot.Bounces {
		if strings.TrimSpace(record.RecordID) == "" || strings.TrimSpace(record.Address) == "" || strings.TrimSpace(record.TenantID) == "" {
			return ErrBadSnapshot
		}
		if !validBounceKind(record.Kind) || record.At.IsZero() || record.Count < 0 {
			return ErrBadSnapshot
		}
		if !validScopeForKind(record.Kind, record.Scope) {
			return ErrBadSnapshot
		}
	}
	for _, suppression := range snapshot.Suppressions {
		if strings.TrimSpace(suppression.Address) == "" || strings.TrimSpace(suppression.TenantID) == "" {
			return ErrBadSnapshot
		}
		if !validBounceKind(suppression.Kind) || suppression.CreatedAt.IsZero() || suppression.Count < 0 {
			return ErrBadSnapshot
		}
		if !validScopeForKind(suppression.Kind, suppression.Scope) {
			return ErrBadSnapshot
		}
		switch suppression.State {
		case SuppressionRegistered:
			if !suppression.ReleasedAt.IsZero() {
				return ErrBadSnapshot
			}
		case SuppressionReleased:
			if suppression.ReleasedAt.IsZero() {
				return ErrBadSnapshot
			}
		default:
			return ErrBadSnapshot
		}
		switch suppression.ReleaseMethod {
		case "", ReleaseAutomatic, ReleaseManual:
		default:
			return ErrBadSnapshot
		}
	}
	for key, count := range snapshot.SoftCounts {
		if _, _, ok := splitSoftKey(key); !ok || count < 0 {
			return ErrBadSnapshot
		}
	}
	return nil
}

func validScopeForKind(kind, scope string) bool {
	switch kind {
	case BounceHard:
		return scope == ScopeGlobal
	case BounceSoft:
		return scope == ScopeTenant
	case BounceComplaint:
		return scope == ScopeComplaint
	default:
		return false
	}
}
