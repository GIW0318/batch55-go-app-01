package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidRules       = errors.New("finance ar writeoff: invalid aging rules")
	ErrReceivableExists   = errors.New("finance ar writeoff: receivable already exists")
	ErrReceivableNotFound = errors.New("finance ar writeoff: receivable not found")
	ErrBelowThreshold     = errors.New("finance ar writeoff: aging threshold not reached")
	ErrTicketNotFound     = errors.New("finance ar writeoff: writeoff ticket not found")
	ErrNotApproved        = errors.New("finance ar writeoff: writeoff ticket is not approved")
	ErrAlreadyWrittenOff  = errors.New("finance ar writeoff: receivable already written off")
	ErrInvalidTransition  = errors.New("finance ar writeoff: invalid state transition")
	ErrInvalidInput       = errors.New("finance ar writeoff: invalid input")
)

// AgingNotDueLabel is the bucket label used for receivables that are not yet due.
const AgingNotDueLabel = "未到期"

// ArStatus is the lifecycle state of one receivable.
type ArStatus string

const (
	ArOpen            ArStatus = "open"
	ArOverdue         ArStatus = "overdue"
	ArProvided        ArStatus = "provided"
	ArPendingWriteoff ArStatus = "pending_writeoff"
	ArWrittenOff      ArStatus = "written_off"
)

// TicketStatus is the lifecycle state of a writeoff ticket.
type TicketStatus string

const (
	TicketPending  TicketStatus = "pending_approval"
	TicketApproved TicketStatus = "approved"
	TicketExecuted TicketStatus = "executed"
	TicketRejected TicketStatus = "rejected"
)

// RecoveryStatus is the posting state of one recovery entry.
type RecoveryStatus string

const (
	RecoveryPending RecoveryStatus = "pending"
	RecoveryPosted  RecoveryStatus = "posted"
)

// AgingRule defines one aging bucket and its provision rate.
type AgingRule struct {
	Label           string
	MinDays         int
	MaxDays         int
	RateBasisPoints int
}

// Receivable is one outstanding customer invoice.
type Receivable struct {
	ID             string
	CustomerID     string
	InvoiceNo      string
	AmountCents    int64
	RemainingCents int64
	DueDay         int64
	Status         ArStatus
	ProvisionCents int64
	WriteoffID     string
	RecoveryCents  int64
}

// AgingBucket is one aging band with its amount and provision.
type AgingBucket struct {
	Label          string
	MinDays        int
	MaxDays        int
	AmountCents    int64
	ProvisionCents int64
	Count          int
}

// AgingReport is an exported aging view for one customer.
type AgingReport struct {
	CustomerID          string
	AsOfDay             int64
	Buckets             []AgingBucket
	TotalAmountCents    int64
	TotalProvisionCents int64
}

// ProvisionRun is one accounting-period provision snapshot.
type ProvisionRun struct {
	ID                  string
	Period              string
	AsOfDay             int64
	TotalAmountCents    int64
	TotalProvisionCents int64
	ItemCount           int
}

// WriteoffTicket is one writeoff approval request.
type WriteoffTicket struct {
	ID             string
	ReceivableID   string
	AmountCents    int64
	Status         TicketStatus
	RequestedBy    string
	ApprovedBy     string
	Reason         string
	RequestedAtDay int64
	ApprovedAtDay  int64
	ExecutedAtDay  int64
}

// WriteoffArchive is the traceable record left by an executed writeoff.
type WriteoffArchive struct {
	TicketID      string
	ReceivableID  string
	CustomerID    string
	InvoiceNo     string
	AmountCents   int64
	AgingDays     int
	Bucket        string
	ApprovedBy    string
	ExecutedAtDay int64
}

// RecoveryEntry is a post-writeoff cash recovery.
type RecoveryEntry struct {
	ID           string
	ReceivableID string
	AmountCents  int64
	Status       RecoveryStatus
	AtDay        int64
}

const snapshotVersion = 1

// relatedPartyRequiredLevel is the minimum sign-off level for related-party
// writeoffs. Normal customers only need any non-empty approver.
const relatedPartyRequiredLevel = 2

const maxInt = int(^uint(0) >> 1)

// FinanceArWriteoff owns receivables, aging rules, provisions and writeoffs.
type FinanceArWriteoff struct {
	mu sync.Mutex

	thresholdDays int
	rules         []AgingRule

	seq uint64

	receivables     map[string]*Receivable
	receivableOrder []string

	tickets     map[string]*WriteoffTicket
	ticketOrder []string

	archives      []*WriteoffArchive
	archiveLatest map[string]*WriteoffArchive

	recoveries    map[string]*RecoveryEntry
	recoveryOrder []string

	provisions     map[string]*ProvisionRun
	provisionOrder []string
}

// NewFinanceArWriteoff creates an empty receivable ledger seeded with the
// canonical 180-day threshold and the standard aging bands.
func NewFinanceArWriteoff() *FinanceArWriteoff {
	return &FinanceArWriteoff{
		thresholdDays: 180,
		rules: []AgingRule{
			{Label: "1-90", MinDays: 1, MaxDays: 90, RateBasisPoints: 100},
			{Label: "91-180", MinDays: 91, MaxDays: 180, RateBasisPoints: 500},
			{Label: "181-365", MinDays: 181, MaxDays: 365, RateBasisPoints: 2000},
			{Label: "366+", MinDays: 366, MaxDays: 0, RateBasisPoints: 5000},
		},
		receivables:   make(map[string]*Receivable),
		tickets:       make(map[string]*WriteoffTicket),
		archiveLatest: make(map[string]*WriteoffArchive),
		recoveries:    make(map[string]*RecoveryEntry),
		provisions:    make(map[string]*ProvisionRun),
	}
}

// Configure sets the writeoff threshold and the aging rules. Rules are copied
// and sorted by MinDays; inclusive intervals must not overlap.
func (f *FinanceArWriteoff) Configure(thresholdDays int, rules []AgingRule) error {
	normalized, err := normalizeRules(thresholdDays, rules)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.thresholdDays = thresholdDays
	f.rules = normalized
	return nil
}

func normalizeRules(thresholdDays int, rules []AgingRule) ([]AgingRule, error) {
	if thresholdDays < 0 {
		return nil, ErrInvalidRules
	}
	normalized := make([]AgingRule, len(rules))
	copy(normalized, rules)
	for i := range normalized {
		rule := &normalized[i]
		if rule.MinDays < 1 {
			return nil, ErrInvalidRules
		}
		if rule.MaxDays != 0 && rule.MaxDays < rule.MinDays {
			return nil, ErrInvalidRules
		}
		if rule.RateBasisPoints < 0 {
			return nil, ErrInvalidRules
		}
	}
	sort.SliceStable(normalized, func(i, j int) bool {
		return normalized[i].MinDays < normalized[j].MinDays
	})
	for i := 1; i < len(normalized); i++ {
		previous := normalized[i-1]
		previousMax := previous.MaxDays
		if previousMax == 0 {
			previousMax = maxInt
		}
		if normalized[i].MinDays <= previousMax {
			return nil, ErrInvalidRules
		}
	}
	return normalized, nil
}

func (f *FinanceArWriteoff) nextID(prefix string) string {
	f.seq++
	return fmt.Sprintf("%s-%d", prefix, f.seq)
}

func cloneReceivable(value *Receivable) *Receivable {
	copied := *value
	return &copied
}

func cloneTicket(value *WriteoffTicket) *WriteoffTicket {
	copied := *value
	return &copied
}

func cloneArchive(value *WriteoffArchive) *WriteoffArchive {
	copied := *value
	return &copied
}

func cloneRecovery(value *RecoveryEntry) *RecoveryEntry {
	copied := *value
	return &copied
}

func cloneProvisionRun(value *ProvisionRun) *ProvisionRun {
	copied := *value
	return &copied
}

// provisionFor applies a basis-points rate to one amount using integer math.
func provisionFor(amountCents int64, rateBasisPoints int) int64 {
	if rateBasisPoints <= 0 || amountCents <= 0 {
		return 0
	}
	return amountCents * int64(rateBasisPoints) / 10000
}

// matchRuleIndex returns the unique band containing an overdue day count.
// MaxDays equal to zero denotes an open-ended band.
func (f *FinanceArWriteoff) matchRuleIndex(overdueDays int64) (int, AgingRule, bool) {
	for i := range f.rules {
		rule := f.rules[i]
		if int64(rule.MinDays) <= overdueDays && (rule.MaxDays == 0 || overdueDays <= int64(rule.MaxDays)) {
			return i, rule, true
		}
	}
	return -1, AgingRule{}, false
}

// RegisterReceivable registers one open receivable. The remaining balance
// always starts from the original amount.
func (f *FinanceArWriteoff) RegisterReceivable(r Receivable) (*Receivable, error) {
	if r.ID == "" || r.CustomerID == "" {
		return nil, ErrInvalidInput
	}
	if r.AmountCents <= 0 {
		return nil, ErrInvalidInput
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.receivables[r.ID]; exists {
		return nil, ErrReceivableExists
	}
	stored := r
	stored.Status = ArOpen
	stored.RemainingCents = r.AmountCents
	stored.ProvisionCents = 0
	stored.WriteoffID = ""
	stored.RecoveryCents = 0
	f.receivables[r.ID] = &stored
	f.receivableOrder = append(f.receivableOrder, r.ID)
	return cloneReceivable(&stored), nil
}

// Receivable returns one receivable by id.
func (f *FinanceArWriteoff) Receivable(id string) (*Receivable, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	stored, exists := f.receivables[id]
	if !exists {
		return nil, ErrReceivableNotFound
	}
	return cloneReceivable(stored), nil
}

// computeAgingLocked aggregates the live aging view for one customer. Only
// entries with a positive remaining balance that are not written off are
// included; buckets with no entries are omitted.
func (f *FinanceArWriteoff) computeAgingLocked(customerID string, asOfDay int64) []AgingBucket {
	ruleBuckets := make([]*AgingBucket, len(f.rules))
	for i := range f.rules {
		ruleBuckets[i] = &AgingBucket{
			Label:   f.rules[i].Label,
			MinDays: f.rules[i].MinDays,
			MaxDays: f.rules[i].MaxDays,
		}
	}

	var notDueAmount, notDueProvision int64
	notDueCount := 0

	for _, id := range f.receivableOrder {
		r := f.receivables[id]
		if r.CustomerID != customerID {
			continue
		}
		if r.Status == ArWrittenOff || r.RemainingCents <= 0 {
			continue
		}
		overdueDays := asOfDay - r.DueDay
		if overdueDays <= 0 {
			notDueAmount += r.RemainingCents
			notDueCount++
			continue
		}
		if index, rule, ok := f.matchRuleIndex(overdueDays); ok {
			bucket := ruleBuckets[index]
			bucket.AmountCents += r.RemainingCents
			bucket.ProvisionCents += provisionFor(r.RemainingCents, rule.RateBasisPoints)
			bucket.Count++
		}
	}

	buckets := make([]AgingBucket, 0, len(f.rules)+1)
	if notDueCount > 0 {
		buckets = append(buckets, AgingBucket{
			Label:          AgingNotDueLabel,
			AmountCents:    notDueAmount,
			ProvisionCents: notDueProvision,
			Count:          notDueCount,
		})
	}
	for _, bucket := range ruleBuckets {
		if bucket.Count > 0 {
			buckets = append(buckets, *bucket)
		}
	}
	return buckets
}

// ComputeAging computes aging buckets for one customer on a given day.
func (f *FinanceArWriteoff) ComputeAging(customerID string, asOfDay int64) ([]AgingBucket, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.computeAgingLocked(customerID, asOfDay), nil
}

// ExportAging exports the aging report for one customer.
func (f *FinanceArWriteoff) ExportAging(customerID string, asOfDay int64) (*AgingReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	buckets := f.computeAgingLocked(customerID, asOfDay)
	report := &AgingReport{
		CustomerID: customerID,
		AsOfDay:    asOfDay,
		Buckets:    buckets,
	}
	for i := range buckets {
		report.TotalAmountCents += buckets[i].AmountCents
		report.TotalProvisionCents += buckets[i].ProvisionCents
	}
	return report, nil
}

// AccrueProvision takes an idempotent provision snapshot for one period. A
// repeated call for the same period returns the frozen snapshot instead of
// recomputing it.
func (f *FinanceArWriteoff) AccrueProvision(period string, asOfDay int64) (*ProvisionRun, error) {
	if period == "" {
		return nil, ErrInvalidInput
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if existing, ok := f.provisions[period]; ok {
		return cloneProvisionRun(existing), nil
	}
	run := &ProvisionRun{
		ID:      f.nextID("pr"),
		Period:  period,
		AsOfDay: asOfDay,
	}
	for _, id := range f.receivableOrder {
		r := f.receivables[id]
		if r.Status == ArWrittenOff || r.RemainingCents <= 0 {
			continue
		}
		run.ItemCount++
		run.TotalAmountCents += r.RemainingCents
		overdueDays := asOfDay - r.DueDay
		var provision int64
		if overdueDays > 0 {
			if _, rule, ok := f.matchRuleIndex(overdueDays); ok {
				provision = provisionFor(r.RemainingCents, rule.RateBasisPoints)
			}
		}
		run.TotalProvisionCents += provision
		r.ProvisionCents = provision
	}
	f.provisions[period] = run
	f.provisionOrder = append(f.provisionOrder, period)
	return cloneProvisionRun(run), nil
}

// SubmitWriteoff opens a writeoff request for one receivable. The overdue
// age at the submission day must meet the configured threshold (inclusive).
// The receivable balance is locked while the ticket is in flight.
func (f *FinanceArWriteoff) SubmitWriteoff(receivableID, requestedBy, reason string, amountCents int64, atDay int64) (*WriteoffTicket, error) {
	if receivableID == "" || requestedBy == "" || amountCents <= 0 {
		return nil, ErrInvalidInput
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r, exists := f.receivables[receivableID]
	if !exists {
		return nil, ErrReceivableNotFound
	}
	if r.Status == ArWrittenOff {
		return nil, ErrAlreadyWrittenOff
	}
	if r.Status == ArPendingWriteoff {
		return nil, ErrInvalidTransition
	}
	if amountCents > r.RemainingCents {
		return nil, ErrInvalidInput
	}
	overdueDays := atDay - r.DueDay
	if overdueDays < int64(f.thresholdDays) {
		return nil, ErrBelowThreshold
	}
	ticket := &WriteoffTicket{
		ID:             f.nextID("wt"),
		ReceivableID:   receivableID,
		AmountCents:    amountCents,
		Status:         TicketPending,
		RequestedBy:    requestedBy,
		Reason:         reason,
		RequestedAtDay: atDay,
	}
	f.tickets[ticket.ID] = ticket
	f.ticketOrder = append(f.ticketOrder, ticket.ID)
	r.Status = ArPendingWriteoff
	r.WriteoffID = ticket.ID
	return cloneTicket(ticket), nil
}

// ApproveWriteoff approves a pending writeoff ticket. Related-party
// receivables require an approver at or above the senior level.
func (f *FinanceArWriteoff) ApproveWriteoff(ticketID, approver string, atDay int64) (*WriteoffTicket, error) {
	if approver == "" {
		return nil, ErrInvalidInput
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	ticket, exists := f.tickets[ticketID]
	if !exists {
		return nil, ErrTicketNotFound
	}
	if ticket.Status != TicketPending {
		return nil, ErrInvalidTransition
	}
	r, exists := f.receivables[ticket.ReceivableID]
	if !exists {
		return nil, ErrReceivableNotFound
	}
	if isRelatedPartyCustomer(r.CustomerID) && approverLevel(approver) < relatedPartyRequiredLevel {
		return nil, ErrNotApproved
	}
	ticket.Status = TicketApproved
	ticket.ApprovedBy = approver
	ticket.ApprovedAtDay = atDay
	return cloneTicket(ticket), nil
}

// ExecuteWriteoff executes an approved ticket and leaves a traceable archive.
// A full writeoff marks the receivable written off and read-only; a partial
// writeoff keeps the original due day for the remaining balance.
func (f *FinanceArWriteoff) ExecuteWriteoff(ticketID string, atDay int64) (*WriteoffArchive, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ticket, exists := f.tickets[ticketID]
	if !exists {
		return nil, ErrTicketNotFound
	}
	if ticket.Status == TicketExecuted {
		return nil, ErrAlreadyWrittenOff
	}
	if ticket.Status != TicketApproved {
		return nil, ErrNotApproved
	}
	r, exists := f.receivables[ticket.ReceivableID]
	if !exists {
		return nil, ErrReceivableNotFound
	}
	writeoffAmount := ticket.AmountCents
	if writeoffAmount > r.RemainingCents {
		return nil, ErrInvalidTransition
	}
	agingDays := int(ticket.RequestedAtDay - r.DueDay)
	bucketLabel := AgingNotDueLabel
	if agingDays > 0 {
		if _, rule, ok := f.matchRuleIndex(int64(agingDays)); ok {
			bucketLabel = rule.Label
		}
	}
	r.RemainingCents -= writeoffAmount
	if r.RemainingCents == 0 {
		r.Status = ArWrittenOff
	} else {
		r.Status = ArOpen
	}
	r.WriteoffID = ticket.ID
	archive := &WriteoffArchive{
		TicketID:      ticket.ID,
		ReceivableID:  r.ID,
		CustomerID:    r.CustomerID,
		InvoiceNo:     r.InvoiceNo,
		AmountCents:   writeoffAmount,
		AgingDays:     agingDays,
		Bucket:        bucketLabel,
		ApprovedBy:    ticket.ApprovedBy,
		ExecutedAtDay: atDay,
	}
	f.archives = append(f.archives, archive)
	f.archiveLatest[r.ID] = archive
	ticket.Status = TicketExecuted
	ticket.ExecutedAtDay = atDay
	return cloneArchive(archive), nil
}

// RegisterPayment records a post-writeoff recovery. It only creates a
// recovery entry and accumulates RecoveryCents; the receivable is never
// reopened and its writeoff archive is untouched.
func (f *FinanceArWriteoff) RegisterPayment(receivableID string, amountCents int64, atDay int64) (*RecoveryEntry, error) {
	if receivableID == "" || amountCents <= 0 {
		return nil, ErrInvalidInput
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r, exists := f.receivables[receivableID]
	if !exists {
		return nil, ErrReceivableNotFound
	}
	entry := &RecoveryEntry{
		ID:           f.nextID("rc"),
		ReceivableID: receivableID,
		AmountCents:  amountCents,
		Status:       RecoveryPending,
		AtDay:        atDay,
	}
	f.recoveries[entry.ID] = entry
	f.recoveryOrder = append(f.recoveryOrder, entry.ID)
	r.RecoveryCents += amountCents
	return cloneRecovery(entry), nil
}

// PostRecovery posts a pending recovery entry.
func (f *FinanceArWriteoff) PostRecovery(recoveryID string, atDay int64) (*RecoveryEntry, error) {
	if recoveryID == "" {
		return nil, ErrInvalidInput
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, exists := f.recoveries[recoveryID]
	if !exists {
		return nil, fmt.Errorf("finance ar writeoff: recovery entry %q not found", recoveryID)
	}
	if entry.Status == RecoveryPosted {
		return nil, ErrInvalidTransition
	}
	entry.Status = RecoveryPosted
	entry.AtDay = atDay
	return cloneRecovery(entry), nil
}

// Archive returns the latest writeoff archive for one receivable.
func (f *FinanceArWriteoff) Archive(receivableID string) (*WriteoffArchive, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.receivables[receivableID]; !exists {
		return nil, ErrReceivableNotFound
	}
	archive := f.archiveLatest[receivableID]
	if archive == nil {
		return nil, fmt.Errorf("finance ar writeoff: no writeoff archive for receivable %q", receivableID)
	}
	return cloneArchive(archive), nil
}

// snapshotDTO is the versioned full-ledger payload.
type snapshotDTO struct {
	Version       int                `json:"version"`
	ThresholdDays int                `json:"threshold_days"`
	Rules         []AgingRule        `json:"rules"`
	Seq           uint64             `json:"seq"`
	Receivables   []*Receivable      `json:"receivables"`
	Tickets       []*WriteoffTicket  `json:"tickets"`
	Archives      []*WriteoffArchive `json:"archives"`
	Recoveries    []*RecoveryEntry   `json:"recoveries"`
	ProvisionRuns []*ProvisionRun    `json:"provision_runs"`
}

// Snapshot exports the complete receivable ledger.
func (f *FinanceArWriteoff) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	dto := snapshotDTO{
		Version:       snapshotVersion,
		ThresholdDays: f.thresholdDays,
		Rules:         append([]AgingRule(nil), f.rules...),
		Seq:           f.seq,
		Receivables:   make([]*Receivable, 0, len(f.receivableOrder)),
		Tickets:       make([]*WriteoffTicket, 0, len(f.ticketOrder)),
		Archives:      append([]*WriteoffArchive(nil), f.archives...),
		Recoveries:    make([]*RecoveryEntry, 0, len(f.recoveryOrder)),
		ProvisionRuns: make([]*ProvisionRun, 0, len(f.provisionOrder)),
	}
	for _, id := range f.receivableOrder {
		dto.Receivables = append(dto.Receivables, cloneReceivable(f.receivables[id]))
	}
	for _, id := range f.ticketOrder {
		dto.Tickets = append(dto.Tickets, cloneTicket(f.tickets[id]))
	}
	for _, id := range f.recoveryOrder {
		dto.Recoveries = append(dto.Recoveries, cloneRecovery(f.recoveries[id]))
	}
	for _, period := range f.provisionOrder {
		dto.ProvisionRuns = append(dto.ProvisionRuns, cloneProvisionRun(f.provisions[period]))
	}
	data, err := json.Marshal(dto)
	if err != nil {
		return nil, fmt.Errorf("finance ar writeoff: snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the receivable ledger from a snapshot. Any invalid payload
// is rejected before the live state is touched, so a failed restore leaves
// the existing ledger intact.
func (f *FinanceArWriteoff) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrInvalidInput
	}
	var dto snapshotDTO
	if err := json.Unmarshal(data, &dto); err != nil {
		return fmt.Errorf("finance ar writeoff: restore: %w", ErrInvalidInput)
	}
	if dto.Version != snapshotVersion {
		return ErrInvalidInput
	}
	rules, err := normalizeRules(dto.ThresholdDays, dto.Rules)
	if err != nil {
		return ErrInvalidInput
	}

	receivables := make(map[string]*Receivable, len(dto.Receivables))
	receivableOrder := make([]string, 0, len(dto.Receivables))
	for _, r := range dto.Receivables {
		if r == nil || r.ID == "" || r.CustomerID == "" {
			return ErrInvalidInput
		}
		if _, duplicated := receivables[r.ID]; duplicated {
			return ErrInvalidInput
		}
		copied := *r
		receivables[r.ID] = &copied
		receivableOrder = append(receivableOrder, r.ID)
	}

	tickets := make(map[string]*WriteoffTicket, len(dto.Tickets))
	ticketOrder := make([]string, 0, len(dto.Tickets))
	for _, t := range dto.Tickets {
		if t == nil || t.ID == "" || t.ReceivableID == "" {
			return ErrInvalidInput
		}
		if _, duplicated := tickets[t.ID]; duplicated {
			return ErrInvalidInput
		}
		if _, ok := receivables[t.ReceivableID]; !ok {
			return ErrInvalidInput
		}
		copied := *t
		tickets[t.ID] = &copied
		ticketOrder = append(ticketOrder, t.ID)
	}

	archives := make([]*WriteoffArchive, 0, len(dto.Archives))
	archiveLatest := make(map[string]*WriteoffArchive, len(dto.Archives))
	for _, a := range dto.Archives {
		if a == nil || a.TicketID == "" || a.ReceivableID == "" {
			return ErrInvalidInput
		}
		if _, ok := receivables[a.ReceivableID]; !ok {
			return ErrInvalidInput
		}
		copied := *a
		archives = append(archives, &copied)
		archiveLatest[a.ReceivableID] = &copied
	}

	recoveries := make(map[string]*RecoveryEntry, len(dto.Recoveries))
	recoveryOrder := make([]string, 0, len(dto.Recoveries))
	for _, e := range dto.Recoveries {
		if e == nil || e.ID == "" || e.ReceivableID == "" {
			return ErrInvalidInput
		}
		if _, duplicated := recoveries[e.ID]; duplicated {
			return ErrInvalidInput
		}
		if _, ok := receivables[e.ReceivableID]; !ok {
			return ErrInvalidInput
		}
		copied := *e
		recoveries[e.ID] = &copied
		recoveryOrder = append(recoveryOrder, e.ID)
	}

	provisions := make(map[string]*ProvisionRun, len(dto.ProvisionRuns))
	provisionOrder := make([]string, 0, len(dto.ProvisionRuns))
	for _, p := range dto.ProvisionRuns {
		if p == nil || p.ID == "" || p.Period == "" {
			return ErrInvalidInput
		}
		if _, duplicated := provisions[p.Period]; duplicated {
			return ErrInvalidInput
		}
		copied := *p
		provisions[p.Period] = &copied
		provisionOrder = append(provisionOrder, p.Period)
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.thresholdDays = dto.ThresholdDays
	f.rules = rules
	f.seq = dto.Seq
	f.receivables = receivables
	f.receivableOrder = receivableOrder
	f.tickets = tickets
	f.ticketOrder = ticketOrder
	f.archives = archives
	f.archiveLatest = archiveLatest
	f.recoveries = recoveries
	f.recoveryOrder = recoveryOrder
	f.provisions = provisions
	f.provisionOrder = provisionOrder
	return nil
}

// isRelatedPartyCustomer recognises related-party customers by their stable
// identifier convention (RP- / related- prefixes and Chinese marker).
func isRelatedPartyCustomer(customerID string) bool {
	customer := strings.ToLower(strings.TrimSpace(customerID))
	if customer == "" {
		return false
	}
	prefixes := []string{"rp-", "rp_", "rp:", "related-", "related_", "related:"}
	for _, prefix := range prefixes {
		if strings.HasPrefix(customer, prefix) {
			return true
		}
	}
	return strings.Contains(customer, "related") || strings.Contains(customer, "关联")
}

var seniorApproverTitles = []string{
	"cfo", "ceo", "coo", "director",
	"finance director", "financial director", "finance head",
	"chief financial officer", "vp finance", "vice president finance",
	"general manager",
	"财务总监", "财务负责人", "首席财务官", "总监", "总经理",
}

// approverLevel derives the sign-off level from the approver identity. An
// explicit level marker such as "L2-bob" or "level2:bob" wins; senior
// finance titles map to level 2; ordinary approvers are level 1.
func approverLevel(approver string) int {
	identity := strings.ToLower(strings.TrimSpace(approver))
	if index := strings.Index(identity, "level"); index >= 0 {
		rest := strings.TrimLeft(identity[index+len("level"):], "-_: .")
		if level, ok := leadingDigits(rest); ok && level > 0 {
			return level
		}
	}
	if len(identity) > 1 && identity[0] == 'l' {
		rest := strings.TrimLeft(identity[1:], "-_: .")
		if level, ok := leadingDigits(rest); ok && level > 0 {
			return level
		}
	}
	for _, title := range seniorApproverTitles {
		if identity == title || strings.Contains(identity, title) {
			return relatedPartyRequiredLevel
		}
	}
	return 1
}

func leadingDigits(value string) (int, bool) {
	end := 0
	for end < len(value) && value[end] >= '0' && value[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	level := 0
	for _, digit := range value[:end] {
		level = level*10 + int(digit-'0')
	}
	return level, true
}
