package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrNotImplemented        = errors.New("privacy_assessment_gate: not implemented")
	ErrInvalidArgument       = errors.New("privacy_assessment_gate: invalid argument")
	ErrActivityExists        = errors.New("privacy_assessment_gate: processing activity already exists")
	ErrActivityNotFound      = errors.New("privacy_assessment_gate: processing activity not found")
	ErrActivityInactive      = errors.New("privacy_assessment_gate: processing activity is inactive")
	ErrChangeExists          = errors.New("privacy_assessment_gate: change request already exists")
	ErrChangeNotFound        = errors.New("privacy_assessment_gate: change request not found")
	ErrCategoryUnknown       = errors.New("privacy_assessment_gate: data category is not registered on the activity")
	ErrAssessmentNotFound    = errors.New("privacy_assessment_gate: assessment not found")
	ErrAssessmentConcluded   = errors.New("privacy_assessment_gate: assessment already concluded")
	ErrAssessmentPending     = errors.New("privacy_assessment_gate: assessment has no conclusion")
	ErrAssessmentNotApproved = errors.New("privacy_assessment_gate: assessment did not approve the category")
	ErrAssessmentExpired     = errors.New("privacy_assessment_gate: assessment has expired")
)

type ChangeStatus string

const (
	ChangeDraft              ChangeStatus = "draft"
	ChangePartiallyEffective ChangeStatus = "partially_effective"
	ChangeFullyEffective     ChangeStatus = "fully_effective"
	ChangeRejected           ChangeStatus = "rejected"
)

type CategoryStatus string

const (
	CategoryPending   CategoryStatus = "pending_assessment"
	CategoryApproved  CategoryStatus = "approved"
	CategoryEffective CategoryStatus = "effective"
	CategoryExpired   CategoryStatus = "expired"
)

type AssessmentStatus string

const (
	AssessmentInProgress AssessmentStatus = "in_progress"
	AssessmentConcluded  AssessmentStatus = "concluded"
	AssessmentExpired    AssessmentStatus = "expired"
)

const (
	ledgerRegisterActivity   = "register_activity"
	ledgerSubmitChange       = "submit_change"
	ledgerOpenAssessment     = "open_assessment"
	ledgerConcludeAssessment = "conclude_assessment"
	ledgerReleaseCategory    = "release_category"
	ledgerExpireAssessment   = "expire_assessment"
)

type Assessment struct {
	ID          string
	ChangeID    string
	ActivityID  string
	Category    string
	Version     int
	Status      AssessmentStatus
	Approved    bool
	ValidUntil  time.Time
	ConcludedAt time.Time
}

type CategoryState struct {
	ActivityID        string
	Category          string
	Purpose           string
	PreviousPurpose   string
	Status            CategoryStatus
	AssessmentID      string
	AssessmentVersion int
	EffectiveAt       time.Time
}

type Change struct {
	ID         string
	ActivityID string
	Categories []string
	NewPurpose string
	Status     ChangeStatus
	CreatedAt  time.Time
}

type LedgerEntry struct {
	At           time.Time
	Action       string
	ActivityID   string
	ChangeID     string
	Category     string
	AssessmentID string
	Detail       string
}

type PrivacyAssessmentGate struct {
	mu sync.Mutex

	activities  map[string]map[string]string
	activityUse map[string]bool
	changes     map[string]*Change
	assessments map[string]*Assessment

	byCategory map[string]map[string][]*Assessment

	categoryChain map[string]map[string][]*Assessment

	categories map[string]map[string]*CategoryState

	releasedByChange map[string]map[string]string

	ledger []LedgerEntry

	assessmentSeq int
}

func NewPrivacyAssessmentGate() *PrivacyAssessmentGate {
	return &PrivacyAssessmentGate{
		activities:       make(map[string]map[string]string),
		activityUse:      make(map[string]bool),
		changes:          make(map[string]*Change),
		assessments:      make(map[string]*Assessment),
		byCategory:       make(map[string]map[string][]*Assessment),
		categoryChain:    make(map[string]map[string][]*Assessment),
		categories:       make(map[string]map[string]*CategoryState),
		releasedByChange: make(map[string]map[string]string),
	}
}

func (g *PrivacyAssessmentGate) ensureInitializedLocked() {
	if g.activities == nil {
		g.activities = make(map[string]map[string]string)
	}
	if g.activityUse == nil {
		g.activityUse = make(map[string]bool)
	}
	if g.changes == nil {
		g.changes = make(map[string]*Change)
	}
	if g.assessments == nil {
		g.assessments = make(map[string]*Assessment)
	}
	if g.byCategory == nil {
		g.byCategory = make(map[string]map[string][]*Assessment)
	}
	if g.categoryChain == nil {
		g.categoryChain = make(map[string]map[string][]*Assessment)
	}
	if g.categories == nil {
		g.categories = make(map[string]map[string]*CategoryState)
	}
	if g.releasedByChange == nil {
		g.releasedByChange = make(map[string]map[string]string)
	}
}

func containsCategory(categories []string, target string) bool {
	for _, category := range categories {
		if category == target {
			return true
		}
	}
	return false
}

func (g *PrivacyAssessmentGate) recordLedgerLocked(entry LedgerEntry) {
	g.ledger = append(g.ledger, entry)
}

func (g *PrivacyAssessmentGate) linkChangeSlotLocked(changeID, category string, assessment *Assessment) {
	slots := g.byCategory[changeID]
	if slots == nil {
		slots = make(map[string][]*Assessment)
		g.byCategory[changeID] = slots
	}
	for _, existing := range slots[category] {
		if existing.ID == assessment.ID {
			return
		}
	}
	slots[category] = append(slots[category], assessment)
}

func (g *PrivacyAssessmentGate) RegisterActivity(activityID string, baseline map[string]string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	if activityID == "" {
		return ErrInvalidArgument
	}
	if _, exists := g.activities[activityID]; exists {
		return ErrActivityExists
	}

	seed := make(map[string]string, len(baseline))
	for category, purpose := range baseline {
		if category == "" {
			return ErrInvalidArgument
		}
		seed[category] = purpose
	}

	g.activities[activityID] = seed
	g.activityUse[activityID] = true

	states := make(map[string]*CategoryState, len(seed))
	for category, purpose := range seed {
		states[category] = &CategoryState{
			ActivityID: activityID,
			Category:   category,
			Purpose:    purpose,
			Status:     CategoryPending,
		}
	}
	g.categories[activityID] = states
	g.categoryChain[activityID] = make(map[string][]*Assessment)

	g.recordLedgerLocked(LedgerEntry{
		At:         time.Now().UTC(),
		Action:     ledgerRegisterActivity,
		ActivityID: activityID,
		Detail:     fmt.Sprintf("registered %d baseline categories", len(seed)),
	})
	return nil
}

func (g *PrivacyAssessmentGate) SubmitChange(changeID, activityID string, categories []string, newPurpose string, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	if changeID == "" || activityID == "" {
		return ErrInvalidArgument
	}
	if _, exists := g.changes[changeID]; exists {
		return ErrChangeExists
	}

	baseline, knownActivity := g.activities[activityID]
	if !knownActivity {
		return ErrActivityNotFound
	}
	if !g.activityUse[activityID] {
		return ErrActivityInactive
	}
	if newPurpose == "" {
		return ErrInvalidArgument
	}
	if len(categories) == 0 {
		return ErrInvalidArgument
	}

	requested := make([]string, 0, len(categories))
	seen := make(map[string]struct{}, len(categories))
	for _, category := range categories {
		if category == "" {
			return ErrInvalidArgument
		}
		if _, registered := baseline[category]; !registered {
			return ErrCategoryUnknown
		}
		if _, duplicated := seen[category]; duplicated {
			return ErrInvalidArgument
		}
		seen[category] = struct{}{}
		requested = append(requested, category)
	}

	g.changes[changeID] = &Change{
		ID:         changeID,
		ActivityID: activityID,
		Categories: requested,
		NewPurpose: newPurpose,
		Status:     ChangeDraft,
		CreatedAt:  now,
	}
	g.byCategory[changeID] = make(map[string][]*Assessment)
	g.releasedByChange[changeID] = make(map[string]string)

	g.recordLedgerLocked(LedgerEntry{
		At:         now,
		Action:     ledgerSubmitChange,
		ActivityID: activityID,
		ChangeID:   changeID,
		Detail:     fmt.Sprintf("categories=%v new_purpose=%q", requested, newPurpose),
	})
	return nil
}

func (g *PrivacyAssessmentGate) OpenAssessment(changeID, category string, now time.Time) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	change, exists := g.changes[changeID]
	if !exists {
		return "", ErrChangeNotFound
	}
	if !containsCategory(change.Categories, category) {
		if _, known := g.activities[change.ActivityID][category]; known {
			return "", ErrInvalidArgument
		}
		return "", ErrCategoryUnknown
	}

	chain := g.categoryChain[change.ActivityID][category]
	if len(chain) > 0 && chain[len(chain)-1].Status != AssessmentExpired {
		existing := chain[len(chain)-1]
		g.linkChangeSlotLocked(changeID, category, existing)
		return existing.ID, nil
	}

	slot := g.byCategory[changeID][category]
	version := len(slot) + 1

	g.assessmentSeq++
	assessment := &Assessment{
		ID:         fmt.Sprintf("ASM-%d", g.assessmentSeq),
		ChangeID:   changeID,
		ActivityID: change.ActivityID,
		Category:   category,
		Version:    version,
		Status:     AssessmentInProgress,
	}
	g.assessments[assessment.ID] = assessment
	g.categoryChain[change.ActivityID][category] = append(chain, assessment)
	g.byCategory[changeID][category] = append(slot, assessment)

	g.recordLedgerLocked(LedgerEntry{
		At:           now,
		Action:       ledgerOpenAssessment,
		ActivityID:   change.ActivityID,
		ChangeID:     changeID,
		Category:     category,
		AssessmentID: assessment.ID,
		Detail:       fmt.Sprintf("version=%d", version),
	})
	return assessment.ID, nil
}

func (g *PrivacyAssessmentGate) SubmitConclusion(assessmentID string, approved bool, validUntil, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	assessment, exists := g.assessments[assessmentID]
	if !exists {
		return ErrAssessmentNotFound
	}
	switch assessment.Status {
	case AssessmentConcluded:
		return ErrAssessmentConcluded
	case AssessmentExpired:
		return ErrAssessmentExpired
	}
	if validUntil.Before(now) {
		return ErrInvalidArgument
	}

	assessment.Status = AssessmentConcluded
	assessment.Approved = approved
	assessment.ValidUntil = validUntil
	assessment.ConcludedAt = now

	if state := g.categories[assessment.ActivityID][assessment.Category]; state != nil {
		chain := g.categoryChain[assessment.ActivityID][assessment.Category]
		isCurrentVersion := len(chain) > 0 && chain[len(chain)-1].ID == assessment.ID
		if isCurrentVersion {
			if approved {
				if state.Status != CategoryEffective {
					state.Status = CategoryApproved
				}
			} else {
				state.Status = CategoryPending
			}
		}
	}

	verdict := "rejected"
	if approved {
		verdict = "approved"
	}
	g.recordLedgerLocked(LedgerEntry{
		At:           now,
		Action:       ledgerConcludeAssessment,
		ActivityID:   assessment.ActivityID,
		ChangeID:     assessment.ChangeID,
		Category:     assessment.Category,
		AssessmentID: assessment.ID,
		Detail:       fmt.Sprintf("verdict=%s version=%d valid_until=%s", verdict, assessment.Version, validUntil.Format(time.RFC3339)),
	})

	g.recomputeAllChangesLocked()
	return nil
}

func (g *PrivacyAssessmentGate) ReleaseCategory(changeID, category string, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	change, exists := g.changes[changeID]
	if !exists {
		return ErrChangeNotFound
	}
	if !containsCategory(change.Categories, category) {
		if _, known := g.activities[change.ActivityID][category]; known {
			return ErrInvalidArgument
		}
		return ErrCategoryUnknown
	}

	slot := g.byCategory[changeID][category]
	if len(slot) == 0 {
		return ErrAssessmentPending
	}
	assessment := slot[len(slot)-1]

	switch assessment.Status {
	case AssessmentInProgress:
		return ErrAssessmentPending
	case AssessmentExpired:
		return ErrAssessmentExpired
	case AssessmentConcluded:
		if !assessment.Approved {
			return ErrAssessmentNotApproved
		}
		if !assessment.ValidUntil.IsZero() && now.After(assessment.ValidUntil) {
			g.expireAssessmentLocked(assessment, now)
			return ErrAssessmentExpired
		}
	}

	if releasedAssessmentID := g.releasedByChange[changeID][category]; releasedAssessmentID == assessment.ID {
		return nil
	}

	state := g.categories[change.ActivityID][category]
	if state == nil {
		return ErrCategoryUnknown
	}

	state.AssessmentID = assessment.ID
	state.AssessmentVersion = assessment.Version
	state.PreviousPurpose = state.Purpose
	state.Purpose = change.NewPurpose
	state.Status = CategoryEffective
	state.EffectiveAt = now

	g.releasedByChange[changeID][category] = assessment.ID

	g.recordLedgerLocked(LedgerEntry{
		At:           now,
		Action:       ledgerReleaseCategory,
		ActivityID:   change.ActivityID,
		ChangeID:     changeID,
		Category:     category,
		AssessmentID: assessment.ID,
		Detail:       fmt.Sprintf("version=%d purpose=%q previous_purpose=%q", assessment.Version, change.NewPurpose, state.PreviousPurpose),
	})

	g.recomputeAllChangesLocked()
	return nil
}

func (g *PrivacyAssessmentGate) MarkAssessmentExpired(assessmentID string, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	assessment, exists := g.assessments[assessmentID]
	if !exists {
		return ErrAssessmentNotFound
	}
	if assessment.Status == AssessmentExpired {
		return ErrAssessmentExpired
	}
	g.expireAssessmentLocked(assessment, now)
	return nil
}

func (g *PrivacyAssessmentGate) expireAssessmentLocked(assessment *Assessment, now time.Time) {
	assessment.Status = AssessmentExpired

	if state := g.categories[assessment.ActivityID][assessment.Category]; state != nil {
		baselinePurpose := g.activities[assessment.ActivityID][assessment.Category]
		if state.AssessmentID == assessment.ID {
			rollbackPurpose := state.PreviousPurpose
			if rollbackPurpose == "" {
				rollbackPurpose = baselinePurpose
			}
			state.Purpose = rollbackPurpose
			state.Status = CategoryExpired
		} else {
			state.Status = CategoryPending
			state.Purpose = baselinePurpose
		}
	}

	g.recordLedgerLocked(LedgerEntry{
		At:           now,
		Action:       ledgerExpireAssessment,
		ActivityID:   assessment.ActivityID,
		ChangeID:     assessment.ChangeID,
		Category:     assessment.Category,
		AssessmentID: assessment.ID,
		Detail:       "assessment expired; bound category rolled back to previous approved purpose",
	})

	g.recomputeAllChangesLocked()
}

func (g *PrivacyAssessmentGate) DeactivateActivity(activityID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	if _, exists := g.activities[activityID]; !exists {
		return ErrActivityNotFound
	}
	g.activityUse[activityID] = false
	return nil
}

func (g *PrivacyAssessmentGate) ChangeStatus(changeID string) (ChangeStatus, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	change, exists := g.changes[changeID]
	if !exists {
		return "", ErrChangeNotFound
	}
	g.recomputeChangeStatusLocked(change)
	return change.Status, nil
}

func (g *PrivacyAssessmentGate) CategorySnapshot(activityID, category string) (CategoryState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	states, exists := g.categories[activityID]
	if !exists {
		return CategoryState{}, ErrActivityNotFound
	}
	state, exists := states[category]
	if !exists {
		return CategoryState{}, ErrCategoryUnknown
	}
	return *state, nil
}

func (g *PrivacyAssessmentGate) AssessmentInfo(assessmentID string) (Assessment, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	assessment, exists := g.assessments[assessmentID]
	if !exists {
		return Assessment{}, ErrAssessmentNotFound
	}
	return *assessment, nil
}

func (g *PrivacyAssessmentGate) AssessmentsFor(changeID string) []Assessment {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	result := make([]Assessment, 0)
	change := g.changes[changeID]
	if change == nil {
		return result
	}
	for _, category := range change.Categories {
		for _, assessment := range g.byCategory[changeID][category] {
			result = append(result, *assessment)
		}
	}
	return result
}

func (g *PrivacyAssessmentGate) ExportLedger() []LedgerEntry {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitializedLocked()

	exported := make([]LedgerEntry, len(g.ledger))
	copy(exported, g.ledger)
	return exported
}

func (g *PrivacyAssessmentGate) recomputeAllChangesLocked() {
	for _, change := range g.changes {
		g.recomputeChangeStatusLocked(change)
	}
}

func (g *PrivacyAssessmentGate) recomputeChangeStatusLocked(change *Change) {
	total := len(change.Categories)
	releasedCount := 0
	allCategoriesRejected := total > 0

	for _, category := range change.Categories {
		if g.releasedByChange[change.ID][category] != "" {
			releasedCount++
		}

		slot := g.byCategory[change.ID][category]
		var current *Assessment
		if len(slot) > 0 {
			current = slot[len(slot)-1]
		}
		if current == nil || current.Status != AssessmentConcluded || current.Approved {
			allCategoriesRejected = false
		}
	}

	switch {
	case total > 0 && releasedCount == total:
		change.Status = ChangeFullyEffective
	case releasedCount > 0:
		change.Status = ChangePartiallyEffective
	case allCategoriesRejected:
		change.Status = ChangeRejected
	default:
		change.Status = ChangeDraft
	}
}
