package task

import (
	"errors"
	"time"
)

var (
	ErrNotImplemented   = errors.New("not implemented")
	ErrNotFound         = errors.New("not found")
	ErrDuplicateSeries  = errors.New("duplicate series")
	ErrInvalidSlotCount = errors.New("slot count out of range")
	ErrInvalidSlot      = errors.New("invalid slot")
	ErrSlotOccupied     = errors.New("slot already occupied")
	ErrSlotNotWithdrawn = errors.New("slot is not withdrawn")
	ErrSeriesArchived   = errors.New("series archived")
	ErrInvalidState     = errors.New("invalid state")
)

const (
	SeriesPlanned     = "planned"
	SeriesSerializing = "serializing"
	SeriesCompleted   = "completed"
	SeriesArchived    = "archived"

	SlotPlanned   = "planned"
	SlotFilled    = "filled"
	SlotPublished = "published"
	SlotWithdrawn = "withdrawn"
)

// Series is a serialized content plan with a fixed number of slots.
type Series struct {
	ID          string
	SlotCount   int
	State       string
	ReopenCount int
	CreatedAt   time.Time
}

// Slot is one planned position inside a series.
type Slot struct {
	Number      int
	MemberID    string
	State       string
	PublishedAt time.Time
	WithdrawnAt time.Time
}

// ContentSeriesPlan coordinates series plans, slot binding and publication.
type ContentSeriesPlan struct {
	series map[string]Series
	slots  map[string][]Slot
}

// NewContentSeriesPlan returns an empty series plan ledger.
func NewContentSeriesPlan() *ContentSeriesPlan {
	return &ContentSeriesPlan{
		series: make(map[string]Series),
		slots:  make(map[string][]Slot),
	}
}

// CreateSeries creates a series with slots numbered from 1 to slotCount.
func (p *ContentSeriesPlan) CreateSeries(seriesID string, slotCount int, at time.Time) (Series, error) {
	return Series{}, ErrNotImplemented
}

// BindMember binds one member to a planned slot.
func (p *ContentSeriesPlan) BindMember(seriesID string, slot int, memberID string, at time.Time) (Slot, error) {
	return Slot{}, ErrNotImplemented
}

// PublishSlot publishes a filled slot and derives the series state.
func (p *ContentSeriesPlan) PublishSlot(seriesID string, slot int, at time.Time) (Slot, error) {
	return Slot{}, ErrNotImplemented
}

// WithdrawSlot withdraws a published or filled slot.
func (p *ContentSeriesPlan) WithdrawSlot(seriesID string, slot int, at time.Time) (Slot, error) {
	return Slot{}, ErrNotImplemented
}

// RefillSlot binds a member to a withdrawn slot.
func (p *ContentSeriesPlan) RefillSlot(seriesID string, slot int, memberID string, at time.Time) (Slot, error) {
	return Slot{}, ErrNotImplemented
}

// CompleteSeries completes a series when every slot has been published.
func (p *ContentSeriesPlan) CompleteSeries(seriesID string) (Series, error) {
	return Series{}, ErrNotImplemented
}

// ReopenSeries moves a completed series back to serializing and counts the reopen.
func (p *ContentSeriesPlan) ReopenSeries(seriesID string) (Series, error) {
	return Series{}, ErrNotImplemented
}

// ArchiveSeries moves a series to the terminal archived state.
func (p *ContentSeriesPlan) ArchiveSeries(seriesID string) (Series, error) {
	return Series{}, ErrNotImplemented
}

// Catalog returns the slots of a series ordered by slot number.
func (p *ContentSeriesPlan) Catalog(seriesID string) ([]Slot, error) {
	return nil, ErrNotImplemented
}

// SeriesState returns the current series header.
func (p *ContentSeriesPlan) SeriesState(seriesID string) (Series, error) {
	return Series{}, ErrNotImplemented
}

// ExportSnapshot serializes all series and slots.
func (p *ContentSeriesPlan) ExportSnapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

// RestoreSnapshot restores all series and slots from a snapshot.
func (p *ContentSeriesPlan) RestoreSnapshot(data []byte) error {
	return ErrNotImplemented
}
