package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidCategory   = errors.New("invalid category")
	ErrCategoryExists    = errors.New("category already registered")
	ErrCategoryNotFound  = errors.New("category not found")
	ErrInvalidLocation   = errors.New("invalid location")
	ErrLocationExists    = errors.New("location already registered")
	ErrLocationNotFound  = errors.New("location not found")
	ErrInvalidRule       = errors.New("invalid compatibility rule")
	ErrInvalidRequest    = errors.New("invalid placement request")
	ErrRequestExists     = errors.New("placement request already exists")
	ErrNotMixedWarning   = errors.New("location is not in mixed storage warning")
	ErrCaseExists        = errors.New("rectification case already exists")
	ErrCaseNotFound      = errors.New("rectification case not found")
	ErrCaseState         = errors.New("rectification case state conflict")
	ErrReviewRequired    = errors.New("rectification review is required")
	ErrInvalidConclusion = errors.New("invalid review conclusion")
	ErrItemNotFound      = errors.New("stored item not found")
	ErrBadSnapshot       = errors.New("malformed warehouse snapshot")
)

// Location states.
const (
	LocationNormal       = "normal"
	LocationMixedWarning = "mixed_warning"
	LocationIsolated     = "isolated"
)

// Rectification case states.
const (
	CaseOpened     = "opened"
	CaseRectifying = "rectifying"
	CaseReviewed   = "reviewed"
	CaseClosed     = "closed"
)

// Placement decision codes.
const (
	AdmissionAccepted   = "admitted"
	RejectIsolated      = "isolated"
	RejectQualification = "qualification"
	RejectVolume        = "volume"
	RejectWeight        = "weight"
	RejectIncompatible  = "incompatible"
)

// WarehouseConfig carries the hard limit of the module.
type WarehouseConfig struct {
	MaxItemsPerLocation int `json:"max_items_per_location"`
}

// Category is one registered item storage category.
type Category struct {
	Code   string   `json:"code"`
	Labels []string `json:"labels"`
}

// CompatRule is one symmetric compatibility declaration.
type CompatRule struct {
	A          string `json:"a"`
	B          string `json:"b"`
	Compatible bool   `json:"compatible"`
}

// LocationSpec is the registration payload of one storage location.
type LocationSpec struct {
	LocationID        string   `json:"location_id"`
	AllowedCategories []string `json:"allowed_categories"`
	MaxVolume         int      `json:"max_volume"`
	MaxWeight         int      `json:"max_weight"`
}

// Location is one storage location with its capacity and category set.
type Location struct {
	LocationID   string   `json:"location_id"`
	State        string   `json:"state"`
	MaxVolume    int      `json:"max_volume"`
	MaxWeight    int      `json:"max_weight"`
	UsedVolume   int      `json:"used_volume"`
	UsedWeight   int      `json:"used_weight"`
	Categories   []string `json:"categories"`
	ActiveCaseID string   `json:"active_case_id"`
}

// PlacementRequest is one item asking to enter a location.
type PlacementRequest struct {
	RequestID  string   `json:"request_id"`
	LocationID string   `json:"location_id"`
	ItemID     string   `json:"item_id"`
	Categories []string `json:"categories"`
	Volume     int      `json:"volume"`
	Weight     int      `json:"weight"`
}

// PlacementDecision is the admission answer for one placement request.
type PlacementDecision struct {
	RequestID           string `json:"request_id"`
	LocationID          string `json:"location_id"`
	ItemID              string `json:"item_id"`
	Admitted            bool   `json:"admitted"`
	Code                string `json:"code"`
	Reason              string `json:"reason"`
	ConflictingCategory string `json:"conflicting_category"`
	UsedVolume          int    `json:"used_volume"`
	UsedWeight          int    `json:"used_weight"`
}

// MixedFinding is one inspection record of incompatible goods sharing a location.
type MixedFinding struct {
	LocationID string    `json:"location_id"`
	Category   string    `json:"category"`
	Note       string    `json:"note"`
	At         time.Time `json:"at"`
}

// RectificationCase tracks isolation and review of one mixed storage finding.
type RectificationCase struct {
	CaseID           string    `json:"case_id"`
	LocationID       string    `json:"location_id"`
	State            string    `json:"state"`
	Reason           string    `json:"reason"`
	ReviewConclusion string    `json:"review_conclusion"`
	OpenedAt         time.Time `json:"opened_at"`
	ReviewedAt       time.Time `json:"reviewed_at"`
	ClosedAt         time.Time `json:"closed_at"`
}

// CapacityView reports both capacity dimensions and the current categories.
type CapacityView struct {
	LocationID string   `json:"location_id"`
	State      string   `json:"state"`
	MaxVolume  int      `json:"max_volume"`
	MaxWeight  int      `json:"max_weight"`
	UsedVolume int      `json:"used_volume"`
	UsedWeight int      `json:"used_weight"`
	FreeVolume int      `json:"free_volume"`
	FreeWeight int      `json:"free_weight"`
	Categories []string `json:"categories"`
}

type compatPair struct {
	A string
	B string
}

type storedItem struct {
	ItemID     string
	Categories []string
	Volume     int
	Weight     int
}

type warehouseLocation struct {
	LocationID        string
	State             string
	MaxVolume         int
	MaxWeight         int
	AllowedCategories map[string]struct{}
	Items             map[string]storedItem
	ActiveCaseID      string
}

func (l *warehouseLocation) usage() (int, int) {
	usedVolume, usedWeight := 0, 0
	for _, item := range l.Items {
		usedVolume += item.Volume
		usedWeight += item.Weight
	}
	return usedVolume, usedWeight
}

func (l *warehouseLocation) categorySet() []string {
	set := make(map[string]struct{})
	for _, item := range l.Items {
		for _, category := range item.Categories {
			set[category] = struct{}{}
		}
	}
	categories := make([]string, 0, len(set))
	for category := range set {
		categories = append(categories, category)
	}
	sort.Strings(categories)
	return categories
}

func (l *warehouseLocation) toLocation() Location {
	usedVolume, usedWeight := l.usage()
	return Location{
		LocationID:   l.LocationID,
		State:        l.State,
		MaxVolume:    l.MaxVolume,
		MaxWeight:    l.MaxWeight,
		UsedVolume:   usedVolume,
		UsedWeight:   usedWeight,
		Categories:   l.categorySet(),
		ActiveCaseID: l.ActiveCaseID,
	}
}

func (l *warehouseLocation) capacityView() CapacityView {
	usedVolume, usedWeight := l.usage()
	return CapacityView{
		LocationID: l.LocationID,
		State:      l.State,
		MaxVolume:  l.MaxVolume,
		MaxWeight:  l.MaxWeight,
		UsedVolume: usedVolume,
		UsedWeight: usedWeight,
		FreeVolume: l.MaxVolume - usedVolume,
		FreeWeight: l.MaxWeight - usedWeight,
		Categories: l.categorySet(),
	}
}

// WarehouseHazmatCompatAdmission owns categories, locations and admissions.
type WarehouseHazmatCompatAdmission struct {
	mu          sync.RWMutex
	cfg         WarehouseConfig
	now         time.Time
	categories  map[string]Category
	rules       map[compatPair]bool
	locations   map[string]*warehouseLocation
	cases       map[string]*RectificationCase
	requests    map[string]struct{}
	nextCaseSeq int
}

// NewWarehouseHazmatCompatAdmission builds an empty module with the given limit.
func NewWarehouseHazmatCompatAdmission(cfg WarehouseConfig) *WarehouseHazmatCompatAdmission {
	return &WarehouseHazmatCompatAdmission{
		cfg:         cfg,
		now:         time.Now(),
		categories:  make(map[string]Category),
		rules:       make(map[compatPair]bool),
		locations:   make(map[string]*warehouseLocation),
		cases:       make(map[string]*RectificationCase),
		requests:    make(map[string]struct{}),
		nextCaseSeq: 1,
	}
}

// Config returns the limit the module was built with.
func (w *WarehouseHazmatCompatAdmission) Config() WarehouseConfig {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.cfg
}

// SetNow moves the module clock used by findings and rectification.
func (w *WarehouseHazmatCompatAdmission) SetNow(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = now
}

func normalizeCode(code string) string {
	return strings.TrimSpace(code)
}

func normalizePair(a, b string) compatPair {
	a, b = normalizeCode(a), normalizeCode(b)
	if a > b {
		a, b = b, a
	}
	return compatPair{A: a, B: b}
}

func copyStrings(values []string) []string {
	if values == nil {
		return nil
	}
	result := make([]string, len(values))
	copy(result, values)
	return result
}

func normalizeRegisteredCategories(categories map[string]Category, codes []string) ([]string, error) {
	seen := make(map[string]struct{}, len(codes))
	for _, raw := range codes {
		code := normalizeCode(raw)
		if code == "" {
			return nil, ErrCategoryNotFound
		}
		if _, ok := categories[code]; !ok {
			return nil, ErrCategoryNotFound
		}
		seen[code] = struct{}{}
	}
	result := make([]string, 0, len(seen))
	for code := range seen {
		result = append(result, code)
	}
	sort.Strings(result)
	return result, nil
}

func (w *WarehouseHazmatCompatAdmission) isCompatibleLocked(a, b string) bool {
	a, b = normalizeCode(a), normalizeCode(b)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	return w.rules[normalizePair(a, b)]
}

// RegisterCategory registers one storage category.
func (w *WarehouseHazmatCompatAdmission) RegisterCategory(code string, labels []string) (Category, error) {
	code = normalizeCode(code)
	if code == "" {
		return Category{}, ErrInvalidCategory
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.categories[code]; ok {
		return Category{}, ErrCategoryExists
	}
	category := Category{Code: code, Labels: copyStrings(labels)}
	w.categories[code] = category
	return Category{Code: category.Code, Labels: copyStrings(category.Labels)}, nil
}

// RegisterLocation registers one location with qualification and capacities.
func (w *WarehouseHazmatCompatAdmission) RegisterLocation(spec LocationSpec) (Location, error) {
	locationID := normalizeCode(spec.LocationID)
	if locationID == "" || spec.MaxVolume <= 0 || spec.MaxWeight <= 0 {
		return Location{}, ErrInvalidLocation
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.locations[locationID]; ok {
		return Location{}, ErrLocationExists
	}

	allowed, err := normalizeRegisteredCategories(w.categories, spec.AllowedCategories)
	if err != nil {
		return Location{}, err
	}
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, category := range allowed {
		allowedSet[category] = struct{}{}
	}

	location := &warehouseLocation{
		LocationID:        locationID,
		State:             LocationNormal,
		MaxVolume:         spec.MaxVolume,
		MaxWeight:         spec.MaxWeight,
		AllowedCategories: allowedSet,
		Items:             make(map[string]storedItem),
	}
	w.locations[locationID] = location
	return location.toLocation(), nil
}

// SetCompatRule declares one symmetric compatibility relationship.
func (w *WarehouseHazmatCompatAdmission) SetCompatRule(a, b string, compatible bool) error {
	a, b = normalizeCode(a), normalizeCode(b)
	if a == "" || b == "" || a == b {
		return ErrInvalidRule
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.rules[normalizePair(a, b)] = compatible
	return nil
}

// IsCompatible reports the symmetric compatibility of two categories.
func (w *WarehouseHazmatCompatAdmission) IsCompatible(a, b string) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.isCompatibleLocked(a, b)
}

// QueryLocation returns one registered location.
func (w *WarehouseHazmatCompatAdmission) QueryLocation(locationID string) (Location, bool) {
	locationID = normalizeCode(locationID)

	w.mu.RLock()
	defer w.mu.RUnlock()
	location, ok := w.locations[locationID]
	if !ok {
		return Location{}, false
	}
	return location.toLocation(), true
}

// SubmitPlacement decides one placement against isolation, capacity and compatibility.
func (w *WarehouseHazmatCompatAdmission) SubmitPlacement(req PlacementRequest) (PlacementDecision, error) {
	requestID := normalizeCode(req.RequestID)
	locationID := normalizeCode(req.LocationID)
	itemID := normalizeCode(req.ItemID)

	w.mu.Lock()
	defer w.mu.Unlock()

	if requestID == "" || locationID == "" || itemID == "" || req.Volume <= 0 || req.Weight <= 0 {
		return PlacementDecision{}, ErrInvalidRequest
	}
	if _, ok := w.requests[requestID]; ok {
		return PlacementDecision{}, ErrRequestExists
	}

	categories, err := normalizeRegisteredCategories(w.categories, req.Categories)
	if err != nil {
		return PlacementDecision{}, err
	}
	if len(categories) == 0 {
		return PlacementDecision{}, ErrInvalidRequest
	}

	location, ok := w.locations[locationID]
	if !ok {
		return PlacementDecision{}, ErrLocationNotFound
	}
	if _, ok := location.Items[itemID]; ok {
		return PlacementDecision{}, ErrInvalidRequest
	}

	w.requests[requestID] = struct{}{}
	usedVolume, usedWeight := location.usage()
	decision := PlacementDecision{
		RequestID:  requestID,
		LocationID: locationID,
		ItemID:     itemID,
		UsedVolume: usedVolume,
		UsedWeight: usedWeight,
	}
	reject := func(code, reason, conflict string) (PlacementDecision, error) {
		decision.Admitted = false
		decision.Code = code
		decision.Reason = reason
		decision.ConflictingCategory = conflict
		return decision, nil
	}

	if location.State == LocationIsolated {
		return reject(RejectIsolated, "location is isolated", "")
	}

	if len(location.AllowedCategories) > 0 {
		for _, category := range categories {
			if _, ok := location.AllowedCategories[category]; !ok {
				return reject(RejectQualification, "category is not qualified for this location", "")
			}
		}
	}

	if req.Volume > location.MaxVolume-usedVolume {
		return reject(RejectVolume, "insufficient volume capacity", "")
	}
	if req.Weight > location.MaxWeight-usedWeight {
		return reject(RejectWeight, "insufficient weight capacity", "")
	}

	for _, existingCategory := range location.categorySet() {
		for _, requestedCategory := range categories {
			if !w.isCompatibleLocked(existingCategory, requestedCategory) {
				return reject(RejectIncompatible, "incompatible category present in location", existingCategory)
			}
		}
	}

	location.Items[itemID] = storedItem{
		ItemID:     itemID,
		Categories: categories,
		Volume:     req.Volume,
		Weight:     req.Weight,
	}
	decision.Admitted = true
	decision.Code = AdmissionAccepted
	decision.Reason = "placement admitted"
	decision.UsedVolume = usedVolume + req.Volume
	decision.UsedWeight = usedWeight + req.Weight
	return decision, nil
}

// ReportMixedStorage records a mixed storage finding and raises a warning.
func (w *WarehouseHazmatCompatAdmission) ReportMixedStorage(f MixedFinding) (Location, error) {
	locationID := normalizeCode(f.LocationID)
	category := normalizeCode(f.Category)

	w.mu.Lock()
	defer w.mu.Unlock()
	location, ok := w.locations[locationID]
	if !ok {
		return Location{}, ErrLocationNotFound
	}
	if _, ok := w.categories[category]; !ok {
		return Location{}, ErrCategoryNotFound
	}
	if location.State == LocationNormal {
		location.State = LocationMixedWarning
	}
	return location.toLocation(), nil
}

func (w *WarehouseHazmatCompatAdmission) nextCaseIDLocked() string {
	for {
		caseID := fmt.Sprintf("case-%d", w.nextCaseSeq)
		w.nextCaseSeq++
		if _, ok := w.cases[caseID]; !ok {
			return caseID
		}
	}
}

// OpenRectification opens a rectification case and isolates the location.
func (w *WarehouseHazmatCompatAdmission) OpenRectification(locationID, reason string) (RectificationCase, error) {
	locationID = normalizeCode(locationID)

	w.mu.Lock()
	defer w.mu.Unlock()
	location, ok := w.locations[locationID]
	if !ok {
		return RectificationCase{}, ErrLocationNotFound
	}
	if location.ActiveCaseID != "" {
		return RectificationCase{}, ErrCaseExists
	}
	if location.State != LocationMixedWarning {
		return RectificationCase{}, ErrNotMixedWarning
	}

	caseID := w.nextCaseIDLocked()
	rectification := &RectificationCase{
		CaseID:     caseID,
		LocationID: locationID,
		State:      CaseOpened,
		Reason:     reason,
		OpenedAt:   w.now,
	}
	w.cases[caseID] = rectification
	location.State = LocationIsolated
	location.ActiveCaseID = caseID
	return *rectification, nil
}

// StartRectification moves an opened case into rework.
func (w *WarehouseHazmatCompatAdmission) StartRectification(caseID string) (RectificationCase, error) {
	caseID = normalizeCode(caseID)

	w.mu.Lock()
	defer w.mu.Unlock()
	rectification, ok := w.cases[caseID]
	if !ok {
		return RectificationCase{}, ErrCaseNotFound
	}
	if rectification.State != CaseOpened {
		return RectificationCase{}, ErrCaseState
	}
	rectification.State = CaseRectifying
	return *rectification, nil
}

// SubmitReview records the review conclusion of one rectification case.
func (w *WarehouseHazmatCompatAdmission) SubmitReview(caseID, conclusion string) (RectificationCase, error) {
	caseID = normalizeCode(caseID)
	conclusion = strings.TrimSpace(conclusion)

	w.mu.Lock()
	defer w.mu.Unlock()
	rectification, ok := w.cases[caseID]
	if !ok {
		return RectificationCase{}, ErrCaseNotFound
	}
	if conclusion == "" {
		return RectificationCase{}, ErrInvalidConclusion
	}
	if rectification.State != CaseRectifying {
		return RectificationCase{}, ErrCaseState
	}
	rectification.State = CaseReviewed
	rectification.ReviewConclusion = conclusion
	rectification.ReviewedAt = w.now
	return *rectification, nil
}

// CloseRectification closes a reviewed rectification case.
func (w *WarehouseHazmatCompatAdmission) CloseRectification(caseID string) (RectificationCase, error) {
	caseID = normalizeCode(caseID)

	w.mu.Lock()
	defer w.mu.Unlock()
	rectification, ok := w.cases[caseID]
	if !ok {
		return RectificationCase{}, ErrCaseNotFound
	}
	if rectification.State == CaseClosed {
		return RectificationCase{}, ErrCaseState
	}
	if rectification.State != CaseReviewed {
		return RectificationCase{}, ErrReviewRequired
	}
	if strings.TrimSpace(rectification.ReviewConclusion) == "" {
		return RectificationCase{}, ErrInvalidConclusion
	}
	rectification.State = CaseClosed
	rectification.ClosedAt = w.now
	return *rectification, nil
}

// QueryRectification returns one rectification case.
func (w *WarehouseHazmatCompatAdmission) QueryRectification(caseID string) (RectificationCase, bool) {
	caseID = normalizeCode(caseID)

	w.mu.RLock()
	defer w.mu.RUnlock()
	rectification, ok := w.cases[caseID]
	if !ok {
		return RectificationCase{}, false
	}
	return *rectification, true
}

// ReleaseIsolation returns a closed location to normal operation.
func (w *WarehouseHazmatCompatAdmission) ReleaseIsolation(caseID string) (Location, error) {
	caseID = normalizeCode(caseID)

	w.mu.Lock()
	defer w.mu.Unlock()
	rectification, ok := w.cases[caseID]
	if !ok {
		return Location{}, ErrCaseNotFound
	}
	if rectification.State != CaseClosed {
		return Location{}, ErrCaseState
	}
	location, ok := w.locations[rectification.LocationID]
	if !ok || location.State != LocationIsolated || location.ActiveCaseID != caseID {
		return Location{}, ErrCaseState
	}
	location.State = LocationNormal
	location.ActiveCaseID = ""
	return location.toLocation(), nil
}

// RemoveItem takes one stored item out of an isolated location.
func (w *WarehouseHazmatCompatAdmission) RemoveItem(locationID, itemID string) (CapacityView, error) {
	locationID = normalizeCode(locationID)
	itemID = normalizeCode(itemID)

	w.mu.Lock()
	defer w.mu.Unlock()
	location, ok := w.locations[locationID]
	if !ok {
		return CapacityView{}, ErrLocationNotFound
	}
	if _, ok := location.Items[itemID]; !ok {
		return CapacityView{}, ErrItemNotFound
	}
	delete(location.Items, itemID)
	return location.capacityView(), nil
}

// QueryCapacity reports both capacity dimensions of one location.
func (w *WarehouseHazmatCompatAdmission) QueryCapacity(locationID string) (CapacityView, error) {
	locationID = normalizeCode(locationID)

	w.mu.RLock()
	defer w.mu.RUnlock()
	location, ok := w.locations[locationID]
	if !ok {
		return CapacityView{}, ErrLocationNotFound
	}
	return location.capacityView(), nil
}

const warehouseSnapshotVersion = 1

type warehouseSnapshot struct {
	Version     int                         `json:"version"`
	Categories  []Category                  `json:"categories"`
	Rules       []CompatRule                `json:"rules"`
	Locations   []warehouseSnapshotLocation `json:"locations"`
	Cases       []RectificationCase         `json:"cases"`
	Requests    []string                    `json:"requests"`
	NextCaseSeq int                         `json:"next_case_seq"`
}

type warehouseSnapshotLocation struct {
	LocationID        string                  `json:"location_id"`
	State             string                  `json:"state"`
	MaxVolume         int                     `json:"max_volume"`
	MaxWeight         int                     `json:"max_weight"`
	UsedVolume        int                     `json:"used_volume"`
	UsedWeight        int                     `json:"used_weight"`
	Categories        []string                `json:"categories"`
	AllowedCategories []string                `json:"allowed_categories"`
	Items             []warehouseSnapshotItem `json:"items"`
	ActiveCaseID      string                  `json:"active_case_id"`
}

type warehouseSnapshotItem struct {
	ItemID     string   `json:"item_id"`
	Categories []string `json:"categories"`
	Volume     int      `json:"volume"`
	Weight     int      `json:"weight"`
}

// Snapshot serialises categories, rules, locations and cases for recovery.
func (w *WarehouseHazmatCompatAdmission) Snapshot() ([]byte, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	snapshot := warehouseSnapshot{
		Version:     warehouseSnapshotVersion,
		Categories:  make([]Category, 0, len(w.categories)),
		Rules:       make([]CompatRule, 0, len(w.rules)),
		Locations:   make([]warehouseSnapshotLocation, 0, len(w.locations)),
		Cases:       make([]RectificationCase, 0, len(w.cases)),
		Requests:    make([]string, 0, len(w.requests)),
		NextCaseSeq: w.nextCaseSeq,
	}

	for _, category := range w.categories {
		snapshot.Categories = append(snapshot.Categories, Category{
			Code:   category.Code,
			Labels: copyStrings(category.Labels),
		})
	}
	sort.Slice(snapshot.Categories, func(i, j int) bool {
		return snapshot.Categories[i].Code < snapshot.Categories[j].Code
	})

	for pair, compatible := range w.rules {
		snapshot.Rules = append(snapshot.Rules, CompatRule{A: pair.A, B: pair.B, Compatible: compatible})
	}
	sort.Slice(snapshot.Rules, func(i, j int) bool {
		if snapshot.Rules[i].A != snapshot.Rules[j].A {
			return snapshot.Rules[i].A < snapshot.Rules[j].A
		}
		return snapshot.Rules[i].B < snapshot.Rules[j].B
	})

	for _, location := range w.locations {
		usedVolume, usedWeight := location.usage()
		allowed := make([]string, 0, len(location.AllowedCategories))
		for category := range location.AllowedCategories {
			allowed = append(allowed, category)
		}
		sort.Strings(allowed)
		items := make([]warehouseSnapshotItem, 0, len(location.Items))
		for _, item := range location.Items {
			items = append(items, warehouseSnapshotItem{
				ItemID:     item.ItemID,
				Categories: copyStrings(item.Categories),
				Volume:     item.Volume,
				Weight:     item.Weight,
			})
		}
		sort.Slice(items, func(i, j int) bool {
			return items[i].ItemID < items[j].ItemID
		})
		snapshot.Locations = append(snapshot.Locations, warehouseSnapshotLocation{
			LocationID:        location.LocationID,
			State:             location.State,
			MaxVolume:         location.MaxVolume,
			MaxWeight:         location.MaxWeight,
			UsedVolume:        usedVolume,
			UsedWeight:        usedWeight,
			Categories:        location.categorySet(),
			AllowedCategories: allowed,
			Items:             items,
			ActiveCaseID:      location.ActiveCaseID,
		})
	}
	sort.Slice(snapshot.Locations, func(i, j int) bool {
		return snapshot.Locations[i].LocationID < snapshot.Locations[j].LocationID
	})

	for _, rectification := range w.cases {
		snapshot.Cases = append(snapshot.Cases, *rectification)
	}
	sort.Slice(snapshot.Cases, func(i, j int) bool {
		return snapshot.Cases[i].CaseID < snapshot.Cases[j].CaseID
	})

	for requestID := range w.requests {
		snapshot.Requests = append(snapshot.Requests, requestID)
	}
	sort.Strings(snapshot.Requests)

	return json.Marshal(snapshot)
}

func validLocationState(state string) bool {
	return state == LocationNormal || state == LocationMixedWarning || state == LocationIsolated
}

func validCaseState(state string) bool {
	return state == CaseOpened || state == CaseRectifying || state == CaseReviewed || state == CaseClosed
}

func stringsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Restore replaces the module content with a snapshot payload.
func (w *WarehouseHazmatCompatAdmission) Restore(data []byte) error {
	var snapshot warehouseSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != warehouseSnapshotVersion ||
		snapshot.Categories == nil || snapshot.Rules == nil ||
		snapshot.Locations == nil || snapshot.Cases == nil {
		return ErrBadSnapshot
	}

	categories := make(map[string]Category, len(snapshot.Categories))
	for _, category := range snapshot.Categories {
		code := normalizeCode(category.Code)
		if code == "" {
			return ErrBadSnapshot
		}
		if _, ok := categories[code]; ok {
			return ErrBadSnapshot
		}
		categories[code] = Category{Code: code, Labels: copyStrings(category.Labels)}
	}

	rules := make(map[compatPair]bool, len(snapshot.Rules))
	for _, rule := range snapshot.Rules {
		pair := normalizePair(rule.A, rule.B)
		if pair.A == "" || pair.B == "" || pair.A == pair.B {
			return ErrBadSnapshot
		}
		if _, ok := rules[pair]; ok {
			return ErrBadSnapshot
		}
		rules[pair] = rule.Compatible
	}

	locations := make(map[string]*warehouseLocation, len(snapshot.Locations))
	for _, locationSnapshot := range snapshot.Locations {
		locationID := normalizeCode(locationSnapshot.LocationID)
		if locationID == "" || locationSnapshot.MaxVolume <= 0 || locationSnapshot.MaxWeight <= 0 ||
			!validLocationState(locationSnapshot.State) {
			return ErrBadSnapshot
		}
		if _, ok := locations[locationID]; ok {
			return ErrBadSnapshot
		}

		allowed, err := normalizeRegisteredCategories(categories, locationSnapshot.AllowedCategories)
		if err != nil {
			return ErrBadSnapshot
		}
		allowedSet := make(map[string]struct{}, len(allowed))
		for _, category := range allowed {
			allowedSet[category] = struct{}{}
		}

		items := make(map[string]storedItem, len(locationSnapshot.Items))
		for _, itemSnapshot := range locationSnapshot.Items {
			itemID := normalizeCode(itemSnapshot.ItemID)
			if itemID == "" || itemSnapshot.Volume <= 0 || itemSnapshot.Weight <= 0 {
				return ErrBadSnapshot
			}
			if _, ok := items[itemID]; ok {
				return ErrBadSnapshot
			}
			itemCategories, err := normalizeRegisteredCategories(categories, itemSnapshot.Categories)
			if err != nil || len(itemCategories) == 0 {
				return ErrBadSnapshot
			}
			items[itemID] = storedItem{
				ItemID:     itemID,
				Categories: itemCategories,
				Volume:     itemSnapshot.Volume,
				Weight:     itemSnapshot.Weight,
			}
		}

		location := &warehouseLocation{
			LocationID:        locationID,
			State:             locationSnapshot.State,
			MaxVolume:         locationSnapshot.MaxVolume,
			MaxWeight:         locationSnapshot.MaxWeight,
			AllowedCategories: allowedSet,
			Items:             items,
			ActiveCaseID:      normalizeCode(locationSnapshot.ActiveCaseID),
		}
		usedVolume, usedWeight := location.usage()
		if locationSnapshot.UsedVolume != usedVolume || locationSnapshot.UsedWeight != usedWeight ||
			usedVolume > location.MaxVolume || usedWeight > location.MaxWeight {
			return ErrBadSnapshot
		}
		if !stringsEqual(locationSnapshot.Categories, location.categorySet()) {
			return ErrBadSnapshot
		}
		locations[locationID] = location
	}

	cases := make(map[string]*RectificationCase, len(snapshot.Cases))
	for _, caseSnapshot := range snapshot.Cases {
		caseID := normalizeCode(caseSnapshot.CaseID)
		if caseID == "" || !validCaseState(caseSnapshot.State) {
			return ErrBadSnapshot
		}
		if _, ok := cases[caseID]; ok {
			return ErrBadSnapshot
		}
		location, ok := locations[normalizeCode(caseSnapshot.LocationID)]
		if !ok {
			return ErrBadSnapshot
		}
		if (caseSnapshot.State == CaseReviewed || caseSnapshot.State == CaseClosed) &&
			strings.TrimSpace(caseSnapshot.ReviewConclusion) == "" {
			return ErrBadSnapshot
		}
		copied := caseSnapshot
		copied.CaseID = caseID
		copied.LocationID = location.LocationID
		cases[caseID] = &copied
	}

	for _, location := range locations {
		if location.ActiveCaseID == "" {
			if location.State == LocationIsolated {
				return ErrBadSnapshot
			}
			continue
		}
		rectification, ok := cases[location.ActiveCaseID]
		if !ok || rectification.LocationID != location.LocationID || location.State != LocationIsolated {
			return ErrBadSnapshot
		}
	}
	for _, rectification := range cases {
		if rectification.State != CaseClosed {
			location := locations[rectification.LocationID]
			if location.ActiveCaseID != rectification.CaseID {
				return ErrBadSnapshot
			}
		}
	}

	requests := make(map[string]struct{}, len(snapshot.Requests))
	for _, rawRequestID := range snapshot.Requests {
		requestID := normalizeCode(rawRequestID)
		if requestID == "" {
			return ErrBadSnapshot
		}
		if _, ok := requests[requestID]; ok {
			return ErrBadSnapshot
		}
		requests[requestID] = struct{}{}
	}
	if snapshot.NextCaseSeq <= 0 {
		return ErrBadSnapshot
	}

	w.mu.Lock()
	w.categories = categories
	w.rules = rules
	w.locations = locations
	w.cases = cases
	w.requests = requests
	w.nextCaseSeq = snapshot.NextCaseSeq
	w.mu.Unlock()
	return nil
}
