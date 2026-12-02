package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

var (
	ErrLeadNotFound      = errors.New("marketing booth lead: lead not found")
	ErrBoothFull         = errors.New("marketing booth lead: booth lead limit reached")
	ErrNoEligibleLeads   = errors.New("marketing booth lead: no eligible leads")
	ErrBatchNotFound     = errors.New("marketing booth lead: export batch not found")
	ErrBatchNotSealed    = errors.New("marketing booth lead: export batch is not sealed")
	ErrInvalidTransition = errors.New("marketing booth lead: invalid state transition")
	ErrInvalidInput      = errors.New("marketing booth lead: invalid input")
)

// LeadStatus is the lifecycle state of a booth lead.
type LeadStatus string

const (
	LeadScanned      LeadStatus = "scanned"
	LeadSupplemented LeadStatus = "supplemented"
	LeadExportable   LeadStatus = "exportable"
	LeadSealed       LeadStatus = "sealed"
	LeadWithdrawn    LeadStatus = "withdrawn"
)

// ConsentStatus is the consent state attached to a lead.
type ConsentStatus string

const (
	ConsentGranted   ConsentStatus = "granted"
	ConsentWithdrawn ConsentStatus = "withdrawn"
)

// BatchStatus is the lifecycle state of an export batch.
type BatchStatus string

const (
	BatchBuilding  BatchStatus = "building"
	BatchSealed    BatchStatus = "sealed"
	BatchDelivered BatchStatus = "delivered"
)

// Contact is the contact information captured with a booth lead.
type Contact struct {
	Name    string
	Company string
	Email   string
	Phone   string
}

// ScanInput carries one badge scan from a booth.
type ScanInput struct {
	ActivityID string
	BoothID    string
	BadgeID    string
	AttendeeID string
	ScanSeq    int64
	At         int64
	Contact    Contact
}

// Lead is one deduplicated booth lead.
type Lead struct {
	ID             string
	ActivityID     string
	BoothID        string
	BadgeID        string
	AttendeeID     string
	Status         LeadStatus
	ScanCount      int
	LastScanSeq    int64
	Contact        Contact
	Consent        ConsentStatus
	ConsentVersion int
	BatchID        string
}

// WithdrawalNotice records a consent withdrawal after a batch was sealed.
type WithdrawalNotice struct {
	BatchID        string
	LeadID         string
	BadgeID        string
	ConsentVersion int
	At             int64
}

// ExportBatch is a frozen set of leads and consent versions for export.
type ExportBatch struct {
	ID              string
	ActivityID      string
	BoothID         string
	Status          BatchStatus
	LeadIDs         []string
	ConsentVersions map[string]int
	CreatedAt       int64
	SealedAt        int64
}

// MarketingBoothLead coordinates booth scans, consent and sealed exports.
type MarketingBoothLead struct {
	mu sync.Mutex

	boothLeadLimit   int
	exportBatchLimit int

	leads         map[string]*leadRecord
	leadOrder     []string
	badgeIndex    map[string]string // activity\x00booth\x00badge -> leadID (primary badge plus reprint aliases)
	attendeeIndex map[string]string // activity\x00booth\x00attendee -> leadID
	boothCounts   map[string]int    // activity\x00booth -> number of distinct leads

	batches    map[string]*batchRecord
	batchOrder []string

	leadSeq  int64
	batchSeq int64
}

// leadRecord is the mutable stored form of a deduplicated lead.
type leadRecord struct {
	Lead
	BadgeAliases []string // extra badge IDs merged via badge reprint / attendee match
}

// batchRecord is a frozen export batch plus its append-only withdrawal notices.
type batchRecord struct {
	ExportBatch
	Notices []WithdrawalNotice
}

const (
	snapshotMagic   = "gsb.batch55.marketing-booth-lead"
	snapshotVersion = 1
)

func boothScopeKey(activityID, boothID string) string {
	return activityID + "\x00" + boothID
}

func badgeScopeKey(activityID, boothID, badgeID string) string {
	return activityID + "\x00" + boothID + "\x00" + badgeID
}

func attendeeScopeKey(activityID, boothID, attendeeID string) string {
	return activityID + "\x00" + boothID + "\x00" + attendeeID
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func cloneIntMap(src map[string]int) map[string]int {
	dst := make(map[string]int, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

func cloneBatch(batch *ExportBatch) ExportBatch {
	copied := *batch
	copied.LeadIDs = append([]string(nil), batch.LeadIDs...)
	copied.ConsentVersions = cloneIntMap(batch.ConsentVersions)
	return copied
}

func leadView(lead *leadRecord) *Lead {
	copied := lead.Lead
	return &copied
}

func mergeContact(dst *Contact, src Contact) {
	if src.Name != "" {
		dst.Name = src.Name
	}
	if src.Company != "" {
		dst.Company = src.Company
	}
	if src.Email != "" {
		dst.Email = src.Email
	}
	if src.Phone != "" {
		dst.Phone = src.Phone
	}
}

func applyConsentLocked(lead *leadRecord, granted bool, version int) {
	if granted {
		lead.Consent = ConsentGranted
		lead.ConsentVersion = version
		if lead.Status != LeadSealed {
			lead.Status = LeadExportable
		}
		return
	}
	lead.Consent = ConsentWithdrawn
	lead.ConsentVersion = version
	lead.Status = LeadWithdrawn
}

// NewMarketingBoothLead creates an empty booth lead book.
func NewMarketingBoothLead() *MarketingBoothLead {
	return &MarketingBoothLead{
		leads:         map[string]*leadRecord{},
		badgeIndex:    map[string]string{},
		attendeeIndex: map[string]string{},
		boothCounts:   map[string]int{},
		batches:       map[string]*batchRecord{},
	}
}

// ensureLocked lazily allocates maps so a zero-value MarketingBoothLead is usable.
func (m *MarketingBoothLead) ensureLocked() {
	if m.leads == nil {
		m.leads = map[string]*leadRecord{}
	}
	if m.badgeIndex == nil {
		m.badgeIndex = map[string]string{}
	}
	if m.attendeeIndex == nil {
		m.attendeeIndex = map[string]string{}
	}
	if m.boothCounts == nil {
		m.boothCounts = map[string]int{}
	}
	if m.batches == nil {
		m.batches = map[string]*batchRecord{}
	}
}

// SetLimits sets the per-booth lead limit and the per-batch export limit.
// A non-positive value means unlimited; negative values are rejected.
func (m *MarketingBoothLead) SetLimits(boothLeadLimit, exportBatchLimit int) error {
	if boothLeadLimit < 0 || exportBatchLimit < 0 {
		return ErrInvalidInput
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.boothLeadLimit = boothLeadLimit
	m.exportBatchLimit = exportBatchLimit
	return nil
}

// Scan records one badge scan and merges repeat scans of the same booth badge.
// A reprinted badge carrying the same attendee at the same booth merges into the
// original lead instead of creating a new one.
func (m *MarketingBoothLead) Scan(in ScanInput) (*Lead, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if in.ActivityID == "" || in.BoothID == "" || in.BadgeID == "" {
		return nil, ErrInvalidInput
	}

	bKey := badgeScopeKey(in.ActivityID, in.BoothID, in.BadgeID)
	lead := m.leads[m.badgeIndex[bKey]]

	if lead == nil && in.AttendeeID != "" {
		attendeeID := m.attendeeIndex[attendeeScopeKey(in.ActivityID, in.BoothID, in.AttendeeID)]
		if attendeeID != "" {
			lead = m.leads[attendeeID]
		}
	}

	if lead == nil {
		scope := boothScopeKey(in.ActivityID, in.BoothID)
		if m.boothLeadLimit > 0 && m.boothCounts[scope] >= m.boothLeadLimit {
			return nil, ErrBoothFull
		}

		m.leadSeq++
		lead = &leadRecord{
			Lead: Lead{
				ID:             fmt.Sprintf("lead-%d", m.leadSeq),
				ActivityID:     in.ActivityID,
				BoothID:        in.BoothID,
				BadgeID:        in.BadgeID,
				AttendeeID:     in.AttendeeID,
				Status:         LeadScanned,
				ScanCount:      1,
				LastScanSeq:    in.ScanSeq,
				Contact:        in.Contact,
				Consent:        "",
				ConsentVersion: 0,
			},
		}
		m.leads[lead.ID] = lead
		m.leadOrder = append(m.leadOrder, lead.ID)
		m.badgeIndex[bKey] = lead.ID
		if in.AttendeeID != "" {
			m.attendeeIndex[attendeeScopeKey(in.ActivityID, in.BoothID, in.AttendeeID)] = lead.ID
		}
		m.boothCounts[scope]++
		return leadView(lead), nil
	}

	// Every arrived scan event counts once; the sequence only advances the
	// high-water mark so late offline sequences never shrink the position.
	lead.ScanCount++
	if in.ScanSeq > lead.LastScanSeq {
		lead.LastScanSeq = in.ScanSeq
	}
	if m.badgeIndex[bKey] == "" {
		m.badgeIndex[bKey] = lead.ID
		lead.BadgeAliases = append(lead.BadgeAliases, in.BadgeID)
	}
	if in.AttendeeID != "" {
		if lead.AttendeeID == "" {
			lead.AttendeeID = in.AttendeeID
		}
		m.attendeeIndex[attendeeScopeKey(in.ActivityID, in.BoothID, in.AttendeeID)] = lead.ID
	}
	mergeContact(&lead.Contact, in.Contact)
	return leadView(lead), nil
}

// UpsertLead supplements an existing lead with corrected contact details.
// Identity, scan history and consent state are preserved.
func (m *MarketingBoothLead) UpsertLead(lead Lead) (*Lead, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if lead.ID == "" {
		return nil, ErrInvalidInput
	}
	stored := m.leads[lead.ID]
	if stored == nil {
		return nil, ErrLeadNotFound
	}

	mergeContact(&stored.Contact, lead.Contact)
	if lead.AttendeeID != "" {
		if stored.AttendeeID == "" {
			stored.AttendeeID = lead.AttendeeID
		}
		m.attendeeIndex[attendeeScopeKey(stored.ActivityID, stored.BoothID, stored.AttendeeID)] = stored.ID
	}
	stored.Status = LeadSupplemented
	return leadView(stored), nil
}

// AttachConsent records a consent version for one lead.
func (m *MarketingBoothLead) AttachConsent(leadID string, granted bool, version int, at int64) (*Lead, error) {
	_ = at
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if leadID == "" {
		return nil, ErrInvalidInput
	}
	lead := m.leads[leadID]
	if lead == nil {
		return nil, ErrLeadNotFound
	}
	if version < 0 {
		return nil, ErrInvalidInput
	}
	applyConsentLocked(lead, granted, version)
	return leadView(lead), nil
}

// AttachConsentByBadge records consent using the activity, booth and badge key.
// Reprinted badge aliases resolve to the merged original lead.
func (m *MarketingBoothLead) AttachConsentByBadge(activityID, boothID, badgeID string, granted bool, version int, at int64) (*Lead, error) {
	_ = at
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if activityID == "" || boothID == "" || badgeID == "" {
		return nil, ErrInvalidInput
	}
	lead := m.leads[m.badgeIndex[badgeScopeKey(activityID, boothID, badgeID)]]
	if lead == nil {
		return nil, ErrLeadNotFound
	}
	if version < 0 {
		return nil, ErrInvalidInput
	}
	applyConsentLocked(lead, granted, version)
	return leadView(lead), nil
}

// BuildExport freezes the currently eligible leads into one or more building
// batches. Eligible means granted consent with a non-zero version. Leads are
// taken in first-scan (arrival) order and partitioned by the batch limit.
func (m *MarketingBoothLead) BuildExport(activityID, boothID string, at int64) ([]ExportBatch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if activityID == "" || boothID == "" {
		return nil, ErrInvalidInput
	}

	eligible := make([]*leadRecord, 0)
	for _, id := range m.leadOrder {
		lead := m.leads[id]
		if lead == nil || lead.ActivityID != activityID || lead.BoothID != boothID {
			continue
		}
		if lead.Consent == ConsentGranted && lead.ConsentVersion != 0 {
			eligible = append(eligible, lead)
		}
	}
	if len(eligible) == 0 {
		return nil, ErrNoEligibleLeads
	}

	limit := m.exportBatchLimit
	if limit <= 0 {
		limit = len(eligible)
	}

	batches := make([]ExportBatch, 0, (len(eligible)+limit-1)/limit)
	for start := 0; start < len(eligible); start += limit {
		end := start + limit
		if end > len(eligible) {
			end = len(eligible)
		}
		chunk := eligible[start:end]

		m.batchSeq++
		batch := &batchRecord{
			ExportBatch: ExportBatch{
				ID:              fmt.Sprintf("batch-%d", m.batchSeq),
				ActivityID:      activityID,
				BoothID:         boothID,
				Status:          BatchBuilding,
				LeadIDs:         make([]string, 0, len(chunk)),
				ConsentVersions: make(map[string]int, len(chunk)),
				CreatedAt:       at,
			},
		}
		for _, lead := range chunk {
			batch.LeadIDs = append(batch.LeadIDs, lead.ID)
			batch.ConsentVersions[lead.ID] = lead.ConsentVersion
			lead.BatchID = batch.ID
			lead.Status = LeadExportable
		}

		m.batches[batch.ID] = batch
		m.batchOrder = append(m.batchOrder, batch.ID)
		batches = append(batches, cloneBatch(&batch.ExportBatch))
	}
	return batches, nil
}

// SealBatch transitions a building batch to sealed and records the seal time.
// The lead set and consent-version snapshot are already frozen at build time
// and are never rewritten afterwards.
func (m *MarketingBoothLead) SealBatch(batchID string, at int64) (*ExportBatch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	batch := m.batches[batchID]
	if batch == nil {
		return nil, ErrBatchNotFound
	}
	if batch.Status != BatchBuilding {
		return nil, ErrInvalidTransition
	}

	batch.Status = BatchSealed
	batch.SealedAt = at
	for _, leadID := range batch.LeadIDs {
		if lead := m.leads[leadID]; lead != nil && lead.Status != LeadWithdrawn {
			lead.Status = LeadSealed
		}
	}

	copied := cloneBatch(&batch.ExportBatch)
	return &copied, nil
}

// Deliver marks a sealed batch as delivered.
func (m *MarketingBoothLead) Deliver(batchID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	batch := m.batches[batchID]
	if batch == nil {
		return ErrBatchNotFound
	}
	switch batch.Status {
	case BatchBuilding:
		return ErrBatchNotSealed
	case BatchSealed:
		batch.Status = BatchDelivered
		return nil
	case BatchDelivered:
		return nil
	default:
		return ErrInvalidTransition
	}
}

// NotifyWithdrawal appends one withdrawal notice per sealed (or delivered)
// batch that holds the lead. Notices are append-only: repeated notifications
// are retained as separate records.
func (m *MarketingBoothLead) NotifyWithdrawal(leadID string, at int64) ([]WithdrawalNotice, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if leadID == "" {
		return nil, ErrInvalidInput
	}
	lead := m.leads[leadID]
	if lead == nil {
		return nil, ErrLeadNotFound
	}

	notices := make([]WithdrawalNotice, 0)
	for _, batchID := range m.batchOrder {
		batch := m.batches[batchID]
		if batch == nil {
			continue
		}
		if batch.Status != BatchSealed && batch.Status != BatchDelivered {
			continue
		}
		if !containsString(batch.LeadIDs, leadID) {
			continue
		}
		notice := WithdrawalNotice{
			BatchID:        batch.ID,
			LeadID:         lead.ID,
			BadgeID:        lead.BadgeID,
			ConsentVersion: lead.ConsentVersion,
			At:             at,
		}
		batch.Notices = append(batch.Notices, notice)
		notices = append(notices, notice)
	}
	return notices, nil
}

// Leads lists the leads of one activity and booth in first-scan order.
func (m *MarketingBoothLead) Leads(activityID, boothID string) []Lead {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	leads := make([]Lead, 0)
	for _, id := range m.leadOrder {
		lead := m.leads[id]
		if lead != nil && lead.ActivityID == activityID && lead.BoothID == boothID {
			leads = append(leads, lead.Lead)
		}
	}
	return leads
}

// Batch returns a defensive copy of one export batch.
func (m *MarketingBoothLead) Batch(batchID string) (*ExportBatch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	batch := m.batches[batchID]
	if batch == nil {
		return nil, ErrBatchNotFound
	}
	copied := cloneBatch(&batch.ExportBatch)
	return &copied, nil
}

// Notices lists the withdrawal notices recorded for one batch.
func (m *MarketingBoothLead) Notices(batchID string) []WithdrawalNotice {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	batch := m.batches[batchID]
	if batch == nil || len(batch.Notices) == 0 {
		return nil
	}
	return append([]WithdrawalNotice(nil), batch.Notices...)
}

// snapshotFile is the versioned, self-describing serialization of the book.
type snapshotFile struct {
	Magic            string          `json:"magic"`
	Version          int             `json:"version"`
	BoothLeadLimit   int             `json:"booth_lead_limit"`
	ExportBatchLimit int             `json:"export_batch_limit"`
	LeadSeq          int64           `json:"lead_seq"`
	BatchSeq         int64           `json:"batch_seq"`
	Leads            []leadSnapshot  `json:"leads"`
	Batches          []batchSnapshot `json:"batches"`
}

type leadSnapshot struct {
	Lead
	BadgeAliases []string `json:"badge_aliases,omitempty"`
}

type batchSnapshot struct {
	ExportBatch
	Notices []WithdrawalNotice `json:"notices"`
}

// Snapshot exports the complete booth lead book as JSON.
func (m *MarketingBoothLead) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	snapshot := snapshotFile{
		Magic:            snapshotMagic,
		Version:          snapshotVersion,
		BoothLeadLimit:   m.boothLeadLimit,
		ExportBatchLimit: m.exportBatchLimit,
		LeadSeq:          m.leadSeq,
		BatchSeq:         m.batchSeq,
		Leads:            make([]leadSnapshot, 0, len(m.leadOrder)),
		Batches:          make([]batchSnapshot, 0, len(m.batchOrder)),
	}
	for _, id := range m.leadOrder {
		lead := m.leads[id]
		if lead == nil {
			continue
		}
		snapshot.Leads = append(snapshot.Leads, leadSnapshot{
			Lead:         lead.Lead,
			BadgeAliases: append([]string(nil), lead.BadgeAliases...),
		})
	}
	for _, id := range m.batchOrder {
		batch := m.batches[id]
		if batch == nil {
			continue
		}
		snapshot.Batches = append(snapshot.Batches, batchSnapshot{
			ExportBatch: cloneBatch(&batch.ExportBatch),
			Notices:     append([]WithdrawalNotice(nil), batch.Notices...),
		})
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the booth lead book from a snapshot. The payload is fully
// decoded and validated into candidate state before the live book is swapped,
// so any corrupt payload leaves the existing content untouched.
func (m *MarketingBoothLead) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if len(data) == 0 {
		return ErrInvalidInput
	}

	var snapshot snapshotFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrInvalidInput
	}
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return ErrInvalidInput
	}
	if snapshot.BoothLeadLimit < 0 || snapshot.ExportBatchLimit < 0 {
		return ErrInvalidInput
	}

	leads := make(map[string]*leadRecord, len(snapshot.Leads))
	leadOrder := make([]string, 0, len(snapshot.Leads))
	badgeIndex := make(map[string]string)
	attendeeIndex := make(map[string]string)
	boothCounts := make(map[string]int)

	for _, item := range snapshot.Leads {
		if item.ID == "" || item.ActivityID == "" || item.BoothID == "" || item.BadgeID == "" {
			return ErrInvalidInput
		}
		if _, exists := leads[item.ID]; exists {
			return ErrInvalidInput
		}
		lead := &leadRecord{
			Lead:         item.Lead,
			BadgeAliases: append([]string(nil), item.BadgeAliases...),
		}
		leads[lead.ID] = lead
		leadOrder = append(leadOrder, lead.ID)

		badgeIndex[badgeScopeKey(lead.ActivityID, lead.BoothID, lead.BadgeID)] = lead.ID
		for _, alias := range lead.BadgeAliases {
			if alias == "" {
				continue
			}
			badgeIndex[badgeScopeKey(lead.ActivityID, lead.BoothID, alias)] = lead.ID
		}
		if lead.AttendeeID != "" {
			attendeeIndex[attendeeScopeKey(lead.ActivityID, lead.BoothID, lead.AttendeeID)] = lead.ID
		}
		boothCounts[boothScopeKey(lead.ActivityID, lead.BoothID)]++
	}

	batches := make(map[string]*batchRecord, len(snapshot.Batches))
	batchOrder := make([]string, 0, len(snapshot.Batches))
	for _, item := range snapshot.Batches {
		if item.ID == "" {
			return ErrInvalidInput
		}
		if _, exists := batches[item.ID]; exists {
			return ErrInvalidInput
		}
		switch item.Status {
		case BatchBuilding, BatchSealed, BatchDelivered:
		default:
			return ErrInvalidInput
		}
		for _, leadID := range item.LeadIDs {
			if _, exists := leads[leadID]; !exists {
				return ErrInvalidInput
			}
		}
		for leadID := range item.ConsentVersions {
			if _, exists := leads[leadID]; !exists {
				return ErrInvalidInput
			}
		}

		batch := &batchRecord{
			ExportBatch: ExportBatch{
				ID:              item.ID,
				ActivityID:      item.ActivityID,
				BoothID:         item.BoothID,
				Status:          item.Status,
				LeadIDs:         append([]string(nil), item.LeadIDs...),
				ConsentVersions: cloneIntMap(item.ConsentVersions),
				CreatedAt:       item.CreatedAt,
				SealedAt:        item.SealedAt,
			},
			Notices: append([]WithdrawalNotice(nil), item.Notices...),
		}
		batches[batch.ID] = batch
		batchOrder = append(batchOrder, batch.ID)
	}

	m.leads = leads
	m.leadOrder = leadOrder
	m.badgeIndex = badgeIndex
	m.attendeeIndex = attendeeIndex
	m.boothCounts = boothCounts
	m.batches = batches
	m.batchOrder = batchOrder
	m.boothLeadLimit = snapshot.BoothLeadLimit
	m.exportBatchLimit = snapshot.ExportBatchLimit
	m.leadSeq = snapshot.LeadSeq
	m.batchSeq = snapshot.BatchSeq
	return nil
}
