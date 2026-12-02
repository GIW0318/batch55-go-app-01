package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	MaxItemsPerLocation int
}

// Category is one registered item storage category.
type Category struct {
	Code   string
	Labels []string
}

// CompatRule is one symmetric compatibility declaration.
type CompatRule struct {
	A          string
	B          string
	Compatible bool
}

// LocationSpec is the registration payload of one storage location.
type LocationSpec struct {
	LocationID        string
	AllowedCategories []string
	MaxVolume         int
	MaxWeight         int
}

// Location is one storage location with its capacity and category set.
type Location struct {
	LocationID   string
	State        string
	MaxVolume    int
	MaxWeight    int
	UsedVolume   int
	UsedWeight   int
	Categories   []string
	ActiveCaseID string
}

// PlacementRequest is one item asking to enter a location.
type PlacementRequest struct {
	RequestID  string
	LocationID string
	ItemID     string
	Categories []string
	Volume     int
	Weight     int
}

// PlacementDecision is the admission answer for one placement request.
type PlacementDecision struct {
	RequestID           string
	LocationID          string
	ItemID              string
	Admitted            bool
	Code                string
	Reason              string
	ConflictingCategory string
	UsedVolume          int
	UsedWeight          int
}

// MixedFinding is one inspection record of incompatible goods sharing a location.
type MixedFinding struct {
	LocationID string
	Category   string
	Note       string
	At         time.Time
}

// RectificationCase tracks isolation and review of one mixed storage finding.
type RectificationCase struct {
	CaseID           string
	LocationID       string
	State            string
	Reason           string
	ReviewConclusion string
	OpenedAt         time.Time
	ReviewedAt       time.Time
	ClosedAt         time.Time
}

// CapacityView reports both capacity dimensions and the current categories.
type CapacityView struct {
	LocationID string
	State      string
	MaxVolume  int
	MaxWeight  int
	UsedVolume int
	UsedWeight int
	FreeVolume int
	FreeWeight int
	Categories []string
}

// WarehouseHazmatCompatAdmission owns categories, locations and admissions.
type WarehouseHazmatCompatAdmission struct {
	cfg WarehouseConfig
	now time.Time
}

// NewWarehouseHazmatCompatAdmission builds an empty module with the given limit.
func NewWarehouseHazmatCompatAdmission(cfg WarehouseConfig) *WarehouseHazmatCompatAdmission {
	return &WarehouseHazmatCompatAdmission{cfg: cfg}
}

// Config returns the limit the module was built with.
func (w *WarehouseHazmatCompatAdmission) Config() WarehouseConfig {
	return w.cfg
}

// SetNow moves the module clock used by findings and rectification.
func (w *WarehouseHazmatCompatAdmission) SetNow(now time.Time) {
	w.now = now
}

// RegisterCategory registers one storage category.
func (w *WarehouseHazmatCompatAdmission) RegisterCategory(code string, labels []string) (Category, error) {
	return Category{}, errNotImplemented
}

// RegisterLocation registers one location with qualification and capacities.
func (w *WarehouseHazmatCompatAdmission) RegisterLocation(spec LocationSpec) (Location, error) {
	return Location{}, errNotImplemented
}

// SetCompatRule declares one symmetric compatibility relationship.
func (w *WarehouseHazmatCompatAdmission) SetCompatRule(a, b string, compatible bool) error {
	return errNotImplemented
}

// IsCompatible reports the symmetric compatibility of two categories.
func (w *WarehouseHazmatCompatAdmission) IsCompatible(a, b string) bool {
	return false
}

// QueryLocation returns one registered location.
func (w *WarehouseHazmatCompatAdmission) QueryLocation(locationID string) (Location, bool) {
	return Location{}, false
}

// SubmitPlacement decides one placement against isolation, capacity and compatibility.
func (w *WarehouseHazmatCompatAdmission) SubmitPlacement(req PlacementRequest) (PlacementDecision, error) {
	return PlacementDecision{}, errNotImplemented
}

// ReportMixedStorage records a mixed storage finding and raises a warning.
func (w *WarehouseHazmatCompatAdmission) ReportMixedStorage(f MixedFinding) (Location, error) {
	return Location{}, errNotImplemented
}

// OpenRectification opens a rectification case and isolates the location.
func (w *WarehouseHazmatCompatAdmission) OpenRectification(locationID, reason string) (RectificationCase, error) {
	return RectificationCase{}, errNotImplemented
}

// StartRectification moves an opened case into rework.
func (w *WarehouseHazmatCompatAdmission) StartRectification(caseID string) (RectificationCase, error) {
	return RectificationCase{}, errNotImplemented
}

// SubmitReview records the review conclusion of one rectification case.
func (w *WarehouseHazmatCompatAdmission) SubmitReview(caseID, conclusion string) (RectificationCase, error) {
	return RectificationCase{}, errNotImplemented
}

// CloseRectification closes a reviewed rectification case.
func (w *WarehouseHazmatCompatAdmission) CloseRectification(caseID string) (RectificationCase, error) {
	return RectificationCase{}, errNotImplemented
}

// QueryRectification returns one rectification case.
func (w *WarehouseHazmatCompatAdmission) QueryRectification(caseID string) (RectificationCase, bool) {
	return RectificationCase{}, false
}

// ReleaseIsolation returns a closed location to normal operation.
func (w *WarehouseHazmatCompatAdmission) ReleaseIsolation(caseID string) (Location, error) {
	return Location{}, errNotImplemented
}

// RemoveItem takes one stored item out of an isolated location.
func (w *WarehouseHazmatCompatAdmission) RemoveItem(locationID, itemID string) (CapacityView, error) {
	return CapacityView{}, errNotImplemented
}

// QueryCapacity reports both capacity dimensions of one location.
func (w *WarehouseHazmatCompatAdmission) QueryCapacity(locationID string) (CapacityView, error) {
	return CapacityView{}, errNotImplemented
}

// Snapshot serialises categories, rules, locations and cases for recovery.
func (w *WarehouseHazmatCompatAdmission) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (w *WarehouseHazmatCompatAdmission) Restore(data []byte) error {
	return errNotImplemented
}
