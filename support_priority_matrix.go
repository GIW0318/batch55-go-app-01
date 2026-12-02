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
	ErrInvalidCustomer    = errors.New("invalid customer")
	ErrCustomerExists     = errors.New("customer already registered")
	ErrCustomerNotFound   = errors.New("customer not found")
	ErrInvalidTier        = errors.New("invalid customer tier")
	ErrInvalidTicket      = errors.New("invalid ticket")
	ErrTicketExists       = errors.New("ticket already exists")
	ErrTicketNotFound     = errors.New("ticket not found")
	ErrInvalidUrgency     = errors.New("invalid urgency")
	ErrInvalidImpact      = errors.New("invalid impact scope")
	ErrMatrixEntryMissing = errors.New("matrix entry missing")
	ErrTicketClosed       = errors.New("ticket already closed")
	ErrBadSnapshot        = errors.New("malformed priority snapshot")
)

const (
	TierStandard  = "standard"
	TierPremium   = "premium"
	TierStrategic = "strategic"
)

const (
	UrgencyNormal   = "normal"
	UrgencyHigh     = "high"
	UrgencyCritical = "critical"
)

const (
	PriorityLow    = "low"
	PriorityMedium = "medium"
	PriorityHigh   = "high"
	PriorityUrgent = "urgent"
)

const (
	ImpactSingle    = "single"
	ImpactMulti     = "multi"
	ImpactAllTenant = "all_tenant"
)

const (
	TicketOpen     = "open"
	TicketAssigned = "assigned"
	TicketClosed   = "closed"
)

const (
	AssessmentComputed    = "computed"
	AssessmentEffective   = "effective"
	AssessmentSuperseded  = "superseded"
	AssessmentNotComputed = "pending"
)

const snapshotFormat = "gsb/batch55-go-app-support-09/SupportPriorityMatrix"
const snapshotFormatVersion = 1

type PriorityConfig struct {
	Matrix                map[string]string
	TotalCustomers        int
	MaxCustomersPerTicket int
	MaxHistory            int
}

type Customer struct {
	CustomerID string
	Tier       string
}

type Ticket struct {
	TicketID string
	Urgency  string
	Status   string
	Assignee string
	Priority string
}

type PriorityAssessment struct {
	AssessmentID  string
	TicketID      string
	Priority      string
	ImpactLevel   string
	ImpactCount   int
	TopTier       string
	Urgency       string
	MatrixVersion int
	Status        string
	Reason        string
	CustomerSet   []string
}

type assessmentRecord struct {
	Assessment           PriorityAssessment `json:"assessment"`
	ReplacesAssessmentID string             `json:"replaces_assessment_id,omitempty"`
	Sequence             uint64             `json:"sequence"`
	CreatedAt            time.Time          `json:"created_at"`
}

type ticketRecord struct {
	Ticket          Ticket              `json:"ticket"`
	History         []*assessmentRecord `json:"history"`
	CurrentID       string              `json:"current_assessment_id"`
	PendingRemovals []string            `json:"pending_removals"`
}

type snapshotDocument struct {
	Format        string                   `json:"format"`
	FormatVersion int                      `json:"format_version"`
	MatrixVersion int                      `json:"matrix_version"`
	NextSequence  uint64                   `json:"next_sequence"`
	Config        PriorityConfig           `json:"config"`
	Matrix        map[string]string        `json:"matrix"`
	Customers     map[string]Customer      `json:"customers"`
	Tickets       map[string]*ticketRecord `json:"tickets"`
}

type evaluationOptions struct {
	monotonicExpansion  bool
	retainAssignedFloor bool
}

type SupportPriorityMatrix struct {
	mu sync.Mutex

	cfg           PriorityConfig
	matrix        map[string]string
	matrixVersion int
	nextSequence  uint64
	now           time.Time

	customers map[string]Customer
	tickets   map[string]*ticketRecord
}

func NewSupportPriorityMatrix(cfg PriorityConfig) *SupportPriorityMatrix {
	cfg = clonePriorityConfig(cfg)
	if cfg.Matrix == nil {
		cfg.Matrix = make(map[string]string)
	}

	return &SupportPriorityMatrix{
		cfg:           cfg,
		matrix:        cloneStringMap(cfg.Matrix),
		matrixVersion: 1,
		customers:     make(map[string]Customer),
		tickets:       make(map[string]*ticketRecord),
	}
}

func (m *SupportPriorityMatrix) Config() PriorityConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return clonePriorityConfig(m.cfg)
}

func (m *SupportPriorityMatrix) SetNow(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
}

func (m *SupportPriorityMatrix) RegisterCustomer(customerID, tier string) (Customer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.TrimSpace(customerID) == "" {
		return Customer{}, ErrInvalidCustomer
	}
	if !validTier(tier) {
		return Customer{}, ErrInvalidTier
	}
	if _, exists := m.customers[customerID]; exists {
		return Customer{}, ErrCustomerExists
	}

	customer := Customer{CustomerID: customerID, Tier: tier}
	m.customers[customerID] = customer
	return customer, nil
}

func (m *SupportPriorityMatrix) UpdateCustomerTier(customerID, tier string) (Customer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.TrimSpace(customerID) == "" {
		return Customer{}, ErrInvalidCustomer
	}
	if !validTier(tier) {
		return Customer{}, ErrInvalidTier
	}
	customer, exists := m.customers[customerID]
	if !exists {
		return Customer{}, ErrCustomerNotFound
	}

	customer.Tier = tier
	m.customers[customerID] = customer
	return customer, nil
}

func (m *SupportPriorityMatrix) OpenTicket(ticketID, urgency string) (Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.TrimSpace(ticketID) == "" {
		return Ticket{}, ErrInvalidTicket
	}
	if !validUrgency(urgency) {
		return Ticket{}, ErrInvalidUrgency
	}
	if _, exists := m.tickets[ticketID]; exists {
		return Ticket{}, ErrTicketExists
	}

	ticket := Ticket{TicketID: ticketID, Urgency: urgency, Status: TicketOpen}
	m.tickets[ticketID] = &ticketRecord{
		Ticket:          ticket,
		History:         make([]*assessmentRecord, 0),
		PendingRemovals: make([]string, 0),
	}
	return ticket, nil
}

func (m *SupportPriorityMatrix) Assess(ticketID string, customers []string) (PriorityAssessment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, err := m.ticketRecordLocked(ticketID)
	if err != nil {
		return PriorityAssessment{}, err
	}
	if err := ensureTicketOpenLocked(record); err != nil {
		return PriorityAssessment{}, err
	}

	scope, err := m.normalizeScopeLocked(customers)
	if err != nil {
		return PriorityAssessment{}, err
	}
	return m.commitEvaluationLocked(record, scope, evaluationOptions{})
}

func (m *SupportPriorityMatrix) Raise(ticketID string, customers []string) (PriorityAssessment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, err := m.ticketRecordLocked(ticketID)
	if err != nil {
		return PriorityAssessment{}, err
	}
	if err := ensureTicketOpenLocked(record); err != nil {
		return PriorityAssessment{}, err
	}

	added := uniqueCustomerIDs(customers)
	if len(added) == 0 {
		return PriorityAssessment{}, ErrInvalidImpact
	}
	if err := m.validateCustomersRegisteredLocked(added); err != nil {
		return PriorityAssessment{}, err
	}

	baseScope := []string{}
	if current := m.currentAssessmentLocked(record); current != nil {
		baseScope = current.Assessment.CustomerSet
	}
	scope := unionCustomerIDs(baseScope, added)
	if err := m.validateScopeLimitsLocked(scope); err != nil {
		return PriorityAssessment{}, err
	}

	return m.commitEvaluationLocked(record, scope, evaluationOptions{monotonicExpansion: true})
}

func (m *SupportPriorityMatrix) Shrink(ticketID string, customers []string) (PriorityAssessment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, err := m.ticketRecordLocked(ticketID)
	if err != nil {
		return PriorityAssessment{}, err
	}
	if err := ensureTicketOpenLocked(record); err != nil {
		return PriorityAssessment{}, err
	}

	removals := uniqueCustomerIDs(customers)
	if len(removals) == 0 {
		return PriorityAssessment{}, ErrInvalidImpact
	}
	if err := m.validateCustomersRegisteredLocked(removals); err != nil {
		return PriorityAssessment{}, err
	}

	current := m.currentAssessmentLocked(record)
	if current == nil {
		return PriorityAssessment{}, fmt.Errorf("%w: ticket has no current scope", ErrInvalidImpact)
	}
	currentScope := stringSet(current.Assessment.CustomerSet)
	for _, customerID := range removals {
		if _, ok := currentScope[customerID]; !ok {
			return PriorityAssessment{}, fmt.Errorf("%w: customer %s is outside the current scope", ErrInvalidImpact, customerID)
		}
	}

	pending := stringSet(record.PendingRemovals)
	for _, customerID := range removals {
		if _, exists := pending[customerID]; !exists {
			record.PendingRemovals = append(record.PendingRemovals, customerID)
			pending[customerID] = struct{}{}
		}
	}

	return cloneAssessment(current.Assessment), nil
}

func (m *SupportPriorityMatrix) AdvanceEvaluation(ticketID string) (PriorityAssessment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, err := m.ticketRecordLocked(ticketID)
	if err != nil {
		return PriorityAssessment{}, err
	}
	if err := ensureTicketOpenLocked(record); err != nil {
		return PriorityAssessment{}, err
	}

	current := m.currentAssessmentLocked(record)
	if current == nil {
		return PriorityAssessment{}, fmt.Errorf("%w: ticket has no evaluation to advance", ErrInvalidImpact)
	}

	scope := cloneStringSlice(current.Assessment.CustomerSet)
	if len(record.PendingRemovals) > 0 {
		removals := stringSet(record.PendingRemovals)
		reduced := make([]string, 0, len(scope))
		for _, customerID := range scope {
			if _, removed := removals[customerID]; !removed {
				reduced = append(reduced, customerID)
			}
		}
		scope = reduced
	}

	if len(scope) == 0 {
		return PriorityAssessment{}, fmt.Errorf("%w: evaluation scope must contain at least one customer", ErrInvalidImpact)
	}
	if err := m.validateCustomersRegisteredLocked(scope); err != nil {
		return PriorityAssessment{}, err
	}
	if err := m.validateScopeLimitsLocked(scope); err != nil {
		return PriorityAssessment{}, err
	}

	scopeChanged := !sameCustomerSet(scope, current.Assessment.CustomerSet)
	assessment, err := m.commitEvaluationLocked(record, scope, evaluationOptions{
		retainAssignedFloor: !scopeChanged,
	})
	if err != nil {
		return PriorityAssessment{}, err
	}
	record.PendingRemovals = make([]string, 0)
	return assessment, nil
}

func (m *SupportPriorityMatrix) Effective(ticketID string) (PriorityAssessment, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.tickets[ticketID]
	if !ok {
		return PriorityAssessment{}, false
	}
	current := m.currentAssessmentLocked(record)
	if current == nil {
		return PriorityAssessment{}, false
	}
	return cloneAssessment(current.Assessment), true
}

func (m *SupportPriorityMatrix) Scope(ticketID string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.tickets[ticketID]
	if !ok {
		return nil
	}
	current := m.currentAssessmentLocked(record)
	if current == nil {
		return nil
	}
	return cloneStringSlice(current.Assessment.CustomerSet)
}

func (m *SupportPriorityMatrix) Assign(ticketID, agent string) (Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, err := m.ticketRecordLocked(ticketID)
	if err != nil {
		return Ticket{}, err
	}
	if err := ensureTicketOpenLocked(record); err != nil {
		return Ticket{}, err
	}

	record.Ticket.Status = TicketAssigned
	record.Ticket.Assignee = agent
	return record.Ticket, nil
}

func (m *SupportPriorityMatrix) CloseTicket(ticketID string) (Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, err := m.ticketRecordLocked(ticketID)
	if err != nil {
		return Ticket{}, err
	}
	if record.Ticket.Status == TicketClosed {
		return Ticket{}, ErrTicketClosed
	}

	record.Ticket.Status = TicketClosed
	return record.Ticket, nil
}

func (m *SupportPriorityMatrix) History(ticketID string) []PriorityAssessment {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.tickets[ticketID]
	if !ok {
		return []PriorityAssessment{}
	}
	history := make([]PriorityAssessment, 0, len(record.History))
	for _, item := range record.History {
		history = append(history, cloneAssessment(item.Assessment))
	}
	return history
}

func (m *SupportPriorityMatrix) UpdateMatrix(matrix map[string]string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := validateMatrixComplete(matrix); err != nil {
		return 0, err
	}

	nextMatrix := cloneStringMap(matrix)
	m.matrix = nextMatrix
	m.cfg.Matrix = cloneStringMap(nextMatrix)
	m.matrixVersion++
	return m.matrixVersion, nil
}

func (m *SupportPriorityMatrix) MatrixVersion() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.matrixVersion
}

func (m *SupportPriorityMatrix) TicketState(ticketID string) (Ticket, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.tickets[ticketID]
	if !ok {
		return Ticket{}, false
	}
	return record.Ticket, true
}

func (m *SupportPriorityMatrix) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	config := clonePriorityConfig(m.cfg)
	config.Matrix = cloneStringMap(m.matrix)
	document := snapshotDocument{
		Format:        snapshotFormat,
		FormatVersion: snapshotFormatVersion,
		MatrixVersion: m.matrixVersion,
		NextSequence:  m.nextSequence,
		Config:        config,
		Matrix:        cloneStringMap(m.matrix),
		Customers:     cloneCustomerMap(m.customers),
		Tickets:       make(map[string]*ticketRecord, len(m.tickets)),
	}

	for ticketID, record := range m.tickets {
		copied := &ticketRecord{
			Ticket:          record.Ticket,
			CurrentID:       record.CurrentID,
			PendingRemovals: cloneStringSlice(record.PendingRemovals),
			History:         make([]*assessmentRecord, 0, len(record.History)),
		}
		for _, item := range record.History {
			copiedItem := *item
			copiedItem.Assessment = cloneAssessment(item.Assessment)
			copied.History = append(copied.History, &copiedItem)
		}
		document.Tickets[ticketID] = copied
	}

	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal priority snapshot: %w", err)
	}
	return data, nil
}

func (m *SupportPriorityMatrix) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var document snapshotDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("%w: invalid JSON: %v", ErrBadSnapshot, err)
	}
	if document.Format != snapshotFormat || document.FormatVersion != snapshotFormatVersion {
		return fmt.Errorf("%w: unsupported snapshot format", ErrBadSnapshot)
	}
	if err := validateSnapshotDocument(&document); err != nil {
		return err
	}

	customers := cloneCustomerMap(document.Customers)
	matrix := cloneStringMap(document.Matrix)
	tickets := make(map[string]*ticketRecord, len(document.Tickets))

	for ticketID, source := range document.Tickets {
		record := &ticketRecord{
			Ticket:          source.Ticket,
			CurrentID:       source.CurrentID,
			PendingRemovals: uniqueCustomerIDs(source.PendingRemovals),
			History:         make([]*assessmentRecord, 0, len(source.History)),
		}
		for _, item := range source.History {
			assessment := cloneAssessment(item.Assessment)
			assessment.CustomerSet = uniqueCustomerIDs(assessment.CustomerSet)
			record.History = append(record.History, &assessmentRecord{
				Assessment:           assessment,
				ReplacesAssessmentID: item.ReplacesAssessmentID,
				Sequence:             item.Sequence,
				CreatedAt:            item.CreatedAt,
			})
		}
		tickets[ticketID] = record
	}

	config := clonePriorityConfig(document.Config)
	config.Matrix = cloneStringMap(matrix)
	m.customers = customers
	m.matrix = matrix
	m.cfg = config
	m.matrixVersion = document.MatrixVersion
	m.nextSequence = document.NextSequence
	m.tickets = tickets
	return nil
}

func (m *SupportPriorityMatrix) ticketRecordLocked(ticketID string) (*ticketRecord, error) {
	record, exists := m.tickets[ticketID]
	if !exists {
		return nil, ErrTicketNotFound
	}
	return record, nil
}

func ensureTicketOpenLocked(record *ticketRecord) error {
	if record.Ticket.Status == TicketClosed {
		return ErrTicketClosed
	}
	return nil
}

func (m *SupportPriorityMatrix) currentAssessmentLocked(record *ticketRecord) *assessmentRecord {
	if record.CurrentID == "" {
		return nil
	}
	for _, item := range record.History {
		if item.Assessment.AssessmentID == record.CurrentID {
			return item
		}
	}
	return nil
}

func (m *SupportPriorityMatrix) normalizeScopeLocked(customers []string) ([]string, error) {
	scope := uniqueCustomerIDs(customers)
	if len(scope) == 0 {
		return nil, ErrInvalidImpact
	}
	if err := m.validateCustomersRegisteredLocked(scope); err != nil {
		return nil, err
	}
	if err := m.validateScopeLimitsLocked(scope); err != nil {
		return nil, err
	}
	return scope, nil
}

func (m *SupportPriorityMatrix) validateCustomersRegisteredLocked(customerIDs []string) error {
	for _, customerID := range customerIDs {
		if _, exists := m.customers[customerID]; !exists {
			return fmt.Errorf("%w: %s", ErrCustomerNotFound, customerID)
		}
	}
	return nil
}

func (m *SupportPriorityMatrix) validateScopeLimitsLocked(scope []string) error {
	if m.cfg.MaxCustomersPerTicket > 0 && len(scope) > m.cfg.MaxCustomersPerTicket {
		return fmt.Errorf("%w: %d customers exceed per-ticket limit %d",
			ErrInvalidImpact, len(scope), m.cfg.MaxCustomersPerTicket)
	}
	if m.cfg.TotalCustomers > 0 && len(scope) > m.cfg.TotalCustomers {
		return fmt.Errorf("%w: %d customers exceed tenant total %d",
			ErrInvalidImpact, len(scope), m.cfg.TotalCustomers)
	}
	return nil
}

func (m *SupportPriorityMatrix) commitEvaluationLocked(
	record *ticketRecord,
	scope []string,
	options evaluationOptions,
) (PriorityAssessment, error) {
	scope = cloneStringSlice(scope)
	impactLevel := classifyImpactLevel(len(scope), m.cfg.TotalCustomers)
	topTier := m.highestTierLocked(scope)
	matrixKey := buildMatrixKey(topTier, record.Ticket.Urgency, impactLevel)
	matrixPriority, entryExists := m.matrix[matrixKey]
	if !entryExists || !validPriority(matrixPriority) {
		return PriorityAssessment{}, fmt.Errorf("%w: %s", ErrMatrixEntryMissing, matrixKey)
	}

	previous := m.currentAssessmentLocked(record)
	finalPriority := matrixPriority
	reason := ""
	if previous != nil {
		reason = "replaces:" + previous.Assessment.AssessmentID
		previousRank := priorityRank(previous.Assessment.Priority)
		computedRank := priorityRank(matrixPriority)
		if options.monotonicExpansion && computedRank < previousRank {
			finalPriority = previous.Assessment.Priority
			reason += ";scope_expansion_retains_current_priority"
		}
		if options.retainAssignedFloor && record.Ticket.Status == TicketAssigned && computedRank < previousRank {
			finalPriority = previous.Assessment.Priority
			reason += ";assigned_ticket_retains_current_priority"
		}
	}

	m.nextSequence++
	assessment := PriorityAssessment{
		AssessmentID:  fmt.Sprintf("ASM-%06d", m.nextSequence),
		TicketID:      record.Ticket.TicketID,
		Priority:      finalPriority,
		ImpactLevel:   impactLevel,
		ImpactCount:   len(scope),
		TopTier:       topTier,
		Urgency:       record.Ticket.Urgency,
		MatrixVersion: m.matrixVersion,
		Status:        AssessmentEffective,
		Reason:        reason,
		CustomerSet:   scope,
	}
	item := &assessmentRecord{
		Assessment:           assessment,
		ReplacesAssessmentID: record.CurrentID,
		Sequence:             m.nextSequence,
		CreatedAt:            m.currentTime(),
	}

	if previous != nil {
		previous.Assessment.Status = AssessmentSuperseded
	}
	record.History = append(record.History, item)
	record.CurrentID = assessment.AssessmentID
	record.Ticket.Priority = finalPriority
	m.enforceHistoryCapLocked(record)

	return cloneAssessment(assessment), nil
}

func (m *SupportPriorityMatrix) highestTierLocked(customerIDs []string) string {
	topTier := ""
	topRank := -1
	for _, customerID := range customerIDs {
		customer, exists := m.customers[customerID]
		if !exists {
			continue
		}
		rank := tierRank(customer.Tier)
		if rank > topRank {
			topRank = rank
			topTier = customer.Tier
		}
	}
	return topTier
}

func (m *SupportPriorityMatrix) enforceHistoryCapLocked(record *ticketRecord) {
	if m.cfg.MaxHistory <= 0 || len(record.History) <= m.cfg.MaxHistory {
		return
	}
	removeCount := len(record.History) - m.cfg.MaxHistory
	record.History = append([]*assessmentRecord(nil), record.History[removeCount:]...)
}

func (m *SupportPriorityMatrix) currentTime() time.Time {
	if !m.now.IsZero() {
		return m.now
	}
	return time.Now().UTC()
}

func validateSnapshotDocument(document *snapshotDocument) error {
	if document.MatrixVersion < 1 {
		return fmt.Errorf("%w: missing matrix version", ErrBadSnapshot)
	}
	if document.Matrix == nil || document.Customers == nil || document.Tickets == nil {
		return fmt.Errorf("%w: missing required snapshot section", ErrBadSnapshot)
	}

	for customerID, customer := range document.Customers {
		if strings.TrimSpace(customerID) == "" || customer.CustomerID != customerID || !validTier(customer.Tier) {
			return fmt.Errorf("%w: invalid customer %q", ErrBadSnapshot, customerID)
		}
	}

	maxSequence := uint64(0)
	for ticketID, source := range document.Tickets {
		if source == nil {
			return fmt.Errorf("%w: nil ticket %q", ErrBadSnapshot, ticketID)
		}
		ticket := source.Ticket
		if ticket.TicketID != ticketID || strings.TrimSpace(ticket.TicketID) == "" {
			return fmt.Errorf("%w: ticket key mismatch for %q", ErrBadSnapshot, ticketID)
		}
		if !validUrgency(ticket.Urgency) || !validTicketStatus(ticket.Status) {
			return fmt.Errorf("%w: invalid ticket state for %q", ErrBadSnapshot, ticketID)
		}
		if ticket.Priority != "" && !validPriority(ticket.Priority) {
			return fmt.Errorf("%w: invalid ticket priority for %q", ErrBadSnapshot, ticketID)
		}

		if len(source.History) == 0 {
			if source.CurrentID != "" || ticket.Priority != "" || len(source.PendingRemovals) != 0 {
				return fmt.Errorf("%w: ticket %q has state without history", ErrBadSnapshot, ticketID)
			}
			continue
		}

		seenAssessmentIDs := make(map[string]struct{}, len(source.History))
		currentFound := false
		var currentAssessment PriorityAssessment
		for _, item := range source.History {
			if item == nil {
				return fmt.Errorf("%w: nil assessment in ticket %q", ErrBadSnapshot, ticketID)
			}
			assessment := item.Assessment
			if assessment.AssessmentID == "" {
				return fmt.Errorf("%w: assessment without id in ticket %q", ErrBadSnapshot, ticketID)
			}
			if _, duplicate := seenAssessmentIDs[assessment.AssessmentID]; duplicate {
				return fmt.Errorf("%w: duplicate assessment %q", ErrBadSnapshot, assessment.AssessmentID)
			}
			seenAssessmentIDs[assessment.AssessmentID] = struct{}{}
			if item.Sequence > maxSequence {
				maxSequence = item.Sequence
			}

			if assessment.TicketID != ticketID || assessment.MatrixVersion < 1 ||
				!validImpactLevel(assessment.ImpactLevel) || !validPriority(assessment.Priority) ||
				!validTier(assessment.TopTier) || !validUrgency(assessment.Urgency) ||
				!validAssessmentStatus(assessment.Status) {
				return fmt.Errorf("%w: invalid assessment %q", ErrBadSnapshot, assessment.AssessmentID)
			}
			if assessment.Urgency != ticket.Urgency || assessment.ImpactCount != len(assessment.CustomerSet) {
				return fmt.Errorf("%w: assessment fields inconsistent for %q", ErrBadSnapshot, assessment.AssessmentID)
			}
			uniqueSet := uniqueCustomerIDs(assessment.CustomerSet)
			if len(uniqueSet) != len(assessment.CustomerSet) || len(uniqueSet) == 0 {
				return fmt.Errorf("%w: invalid customer snapshot for %q", ErrBadSnapshot, assessment.AssessmentID)
			}
			expectedImpact := classifyImpactLevel(len(uniqueSet), document.Config.TotalCustomers)
			if assessment.ImpactLevel != expectedImpact {
				return fmt.Errorf("%w: impact level mismatch for %q", ErrBadSnapshot, assessment.AssessmentID)
			}
			for _, customerID := range uniqueSet {
				if _, exists := document.Customers[customerID]; !exists {
					return fmt.Errorf("%w: assessment references unknown customer %q", ErrBadSnapshot, customerID)
				}
			}

			if assessment.AssessmentID == source.CurrentID {
				currentFound = true
				currentAssessment = assessment
			}
		}

		if !currentFound {
			return fmt.Errorf("%w: current assessment missing for ticket %q", ErrBadSnapshot, ticketID)
		}
		if currentAssessment.Status != AssessmentEffective || ticket.Priority != currentAssessment.Priority {
			return fmt.Errorf("%w: current assessment is not effective for ticket %q", ErrBadSnapshot, ticketID)
		}
		for _, item := range source.History {
			if item.Assessment.AssessmentID == source.CurrentID {
				continue
			}
			if item.Assessment.Status != AssessmentSuperseded {
				return fmt.Errorf("%w: non-current assessment is not superseded in ticket %q", ErrBadSnapshot, ticketID)
			}
		}

		newest := source.History[len(source.History)-1]
		if newest.Assessment.AssessmentID != source.CurrentID {
			return fmt.Errorf("%w: current assessment is not the newest record for ticket %q", ErrBadSnapshot, ticketID)
		}
		currentScope := stringSet(currentAssessment.CustomerSet)
		for _, customerID := range source.PendingRemovals {
			if _, exists := currentScope[customerID]; !exists {
				return fmt.Errorf("%w: pending removal %q is outside current scope", ErrBadSnapshot, customerID)
			}
		}
	}

	if document.NextSequence < maxSequence {
		return fmt.Errorf("%w: sequence counter is behind assessment history", ErrBadSnapshot)
	}
	return nil
}

func validateMatrixComplete(matrix map[string]string) error {
	if len(matrix) == 0 {
		return fmt.Errorf("%w: matrix is empty", ErrMatrixEntryMissing)
	}

	for _, tier := range []string{TierStandard, TierPremium, TierStrategic} {
		for _, urgency := range []string{UrgencyNormal, UrgencyHigh, UrgencyCritical} {
			for _, impact := range []string{ImpactSingle, ImpactMulti, ImpactAllTenant} {
				key := buildMatrixKey(tier, urgency, impact)
				value, exists := matrix[key]
				if !exists {
					return fmt.Errorf("%w: %s", ErrMatrixEntryMissing, key)
				}
				if !validPriority(value) {
					return fmt.Errorf("%w: invalid priority %q for %s", ErrMatrixEntryMissing, value, key)
				}
			}
		}
	}
	return nil
}

func buildMatrixKey(tier, urgency, impact string) string {
	return tier + "|" + urgency + "|" + impact
}

func classifyImpactLevel(count, totalCustomers int) string {
	if count == 1 {
		return ImpactSingle
	}
	if totalCustomers > 0 && count >= totalCustomers {
		return ImpactAllTenant
	}
	return ImpactMulti
}

func tierRank(tier string) int {
	switch tier {
	case TierStandard:
		return 0
	case TierPremium:
		return 1
	case TierStrategic:
		return 2
	default:
		return -1
	}
}

func priorityRank(priority string) int {
	switch priority {
	case PriorityLow:
		return 0
	case PriorityMedium:
		return 1
	case PriorityHigh:
		return 2
	case PriorityUrgent:
		return 3
	default:
		return -1
	}
}

func validTier(tier string) bool {
	return tierRank(tier) >= 0
}

func validUrgency(urgency string) bool {
	switch urgency {
	case UrgencyNormal, UrgencyHigh, UrgencyCritical:
		return true
	default:
		return false
	}
}

func validImpactLevel(impact string) bool {
	switch impact {
	case ImpactSingle, ImpactMulti, ImpactAllTenant:
		return true
	default:
		return false
	}
}

func validPriority(priority string) bool {
	return priorityRank(priority) >= 0
}

func validTicketStatus(status string) bool {
	switch status {
	case TicketOpen, TicketAssigned, TicketClosed:
		return true
	default:
		return false
	}
}

func validAssessmentStatus(status string) bool {
	switch status {
	case AssessmentComputed, AssessmentEffective, AssessmentSuperseded, AssessmentNotComputed:
		return true
	default:
		return false
	}
}

func uniqueCustomerIDs(customers []string) []string {
	seen := make(map[string]struct{}, len(customers))
	unique := make([]string, 0, len(customers))
	for _, customerID := range customers {
		if _, exists := seen[customerID]; exists {
			continue
		}
		seen[customerID] = struct{}{}
		unique = append(unique, customerID)
	}
	return unique
}

func unionCustomerIDs(base, added []string) []string {
	seen := make(map[string]struct{}, len(base)+len(added))
	union := make([]string, 0, len(base)+len(added))
	for _, customerID := range base {
		if _, exists := seen[customerID]; exists {
			continue
		}
		seen[customerID] = struct{}{}
		union = append(union, customerID)
	}
	for _, customerID := range added {
		if _, exists := seen[customerID]; exists {
			continue
		}
		seen[customerID] = struct{}{}
		union = append(union, customerID)
	}
	return union
}

func stringSet(values []string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}

func sameCustomerSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	rightSet := stringSet(right)
	for _, customerID := range left {
		if _, exists := rightSet[customerID]; !exists {
			return false
		}
	}
	return true
}

func cloneStringSlice(values []string) []string {
	if values == nil {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func cloneStringMap(values map[string]string) map[string]string {
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneCustomerMap(values map[string]Customer) map[string]Customer {
	cloned := make(map[string]Customer, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func clonePriorityConfig(config PriorityConfig) PriorityConfig {
	config.Matrix = cloneStringMap(config.Matrix)
	return config
}

func cloneAssessment(assessment PriorityAssessment) PriorityAssessment {
	assessment.CustomerSet = cloneStringSlice(assessment.CustomerSet)
	return assessment
}
