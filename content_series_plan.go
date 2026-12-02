package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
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
	mu     sync.RWMutex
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
	if slotCount < 1 || slotCount > 500 {
		return Series{}, ErrInvalidSlotCount
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureInitialized()

	if _, ok := p.series[seriesID]; ok {
		return Series{}, ErrDuplicateSeries
	}

	series := Series{
		ID:        seriesID,
		SlotCount: slotCount,
		State:     SeriesPlanned,
		CreatedAt: at,
	}
	slots := make([]Slot, slotCount)
	for i := range slots {
		slots[i] = Slot{
			Number: i + 1,
			State:  SlotPlanned,
		}
	}

	p.series[seriesID] = series
	p.slots[seriesID] = slots
	return series, nil
}

// BindMember binds one member to a planned slot.
func (p *ContentSeriesPlan) BindMember(seriesID string, slot int, memberID string, at time.Time) (Slot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	series, slots, idx, err := p.mutableSeries(seriesID, slot)
	if err != nil {
		return Slot{}, err
	}

	current := &slots[idx]
	if current.MemberID == memberID && memberID != "" {
		return *current, nil
	}
	if current.MemberID != "" || current.State != SlotPlanned {
		return Slot{}, ErrSlotOccupied
	}
	if memberID == "" {
		return Slot{}, ErrInvalidState
	}

	current.MemberID = memberID
	current.State = SlotFilled
	p.slots[seriesID] = slots
	p.series[seriesID] = series
	return *current, nil
}

// PublishSlot publishes a filled slot and derives the series state.
func (p *ContentSeriesPlan) PublishSlot(seriesID string, slot int, at time.Time) (Slot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	series, slots, idx, err := p.mutableSeries(seriesID, slot)
	if err != nil {
		return Slot{}, err
	}

	current := &slots[idx]
	if current.State != SlotFilled || current.MemberID == "" {
		return Slot{}, ErrInvalidState
	}

	current.State = SlotPublished
	current.PublishedAt = at
	current.WithdrawnAt = time.Time{}
	series.State = publishedSeriesState(slots)

	p.slots[seriesID] = slots
	p.series[seriesID] = series
	return *current, nil
}

// WithdrawSlot withdraws a published or filled slot.
func (p *ContentSeriesPlan) WithdrawSlot(seriesID string, slot int, at time.Time) (Slot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	series, slots, idx, err := p.mutableSeries(seriesID, slot)
	if err != nil {
		return Slot{}, err
	}

	current := &slots[idx]
	if current.State != SlotFilled && current.State != SlotPublished {
		return Slot{}, ErrInvalidState
	}

	wasCompleted := series.State == SeriesCompleted
	current.MemberID = ""
	current.State = SlotWithdrawn
	current.PublishedAt = time.Time{}
	current.WithdrawnAt = at

	series.State = SeriesSerializing
	if wasCompleted {
		series.ReopenCount++
	}

	p.slots[seriesID] = slots
	p.series[seriesID] = series
	return *current, nil
}

// RefillSlot binds a member to a withdrawn slot.
func (p *ContentSeriesPlan) RefillSlot(seriesID string, slot int, memberID string, at time.Time) (Slot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	series, slots, idx, err := p.mutableSeries(seriesID, slot)
	if err != nil {
		return Slot{}, err
	}

	current := &slots[idx]
	if current.State != SlotWithdrawn {
		return Slot{}, ErrSlotNotWithdrawn
	}
	if memberID == "" {
		return Slot{}, ErrInvalidState
	}

	current.MemberID = memberID
	current.State = SlotFilled
	current.PublishedAt = time.Time{}
	current.WithdrawnAt = time.Time{}

	p.slots[seriesID] = slots
	p.series[seriesID] = series
	return *current, nil
}

// CompleteSeries completes a series when every slot has been published.
func (p *ContentSeriesPlan) CompleteSeries(seriesID string) (Series, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	series, ok := p.series[seriesID]
	if !ok {
		return Series{}, ErrNotFound
	}
	if series.State == SeriesArchived {
		return Series{}, ErrSeriesArchived
	}
	slots, ok := p.slots[seriesID]
	if !ok || !allSlotsPublished(slots) {
		return Series{}, ErrInvalidState
	}

	series.State = SeriesCompleted
	p.series[seriesID] = series
	return series, nil
}

// ReopenSeries moves a completed series back to serializing and counts the reopen.
func (p *ContentSeriesPlan) ReopenSeries(seriesID string) (Series, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	series, ok := p.series[seriesID]
	if !ok {
		return Series{}, ErrNotFound
	}
	slots, ok := p.slots[seriesID]
	if !ok {
		return Series{}, ErrNotFound
	}
	if series.State == SeriesArchived {
		if hasWithdrawnSlot(slots) {
			return Series{}, fmt.Errorf("%w: series still has withdrawn slots", ErrSeriesArchived)
		}
		return Series{}, ErrSeriesArchived
	}
	if series.State != SeriesCompleted {
		return Series{}, ErrInvalidState
	}

	series.ReopenCount++
	series.State = SeriesSerializing
	p.series[seriesID] = series
	return series, nil
}

// ArchiveSeries moves a series to the terminal archived state.
func (p *ContentSeriesPlan) ArchiveSeries(seriesID string) (Series, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	series, ok := p.series[seriesID]
	if !ok {
		return Series{}, ErrNotFound
	}
	if series.State == SeriesArchived {
		return series, nil
	}

	series.State = SeriesArchived
	p.series[seriesID] = series
	return series, nil
}

// Catalog returns the slots of a series ordered by slot number.
func (p *ContentSeriesPlan) Catalog(seriesID string) ([]Slot, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	if _, ok := p.series[seriesID]; !ok {
		return nil, ErrNotFound
	}
	slots, ok := p.slots[seriesID]
	if !ok {
		return nil, ErrNotFound
	}

	catalog := append([]Slot(nil), slots...)
	sort.Slice(catalog, func(i, j int) bool {
		return catalog[i].Number < catalog[j].Number
	})
	return catalog, nil
}

// SeriesState returns the current series header.
func (p *ContentSeriesPlan) SeriesState(seriesID string) (Series, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	series, ok := p.series[seriesID]
	if !ok {
		return Series{}, ErrNotFound
	}
	return series, nil
}

// ExportSnapshot serializes all series and slots.
func (p *ContentSeriesPlan) ExportSnapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	ids := make([]string, 0, len(p.series))
	for id := range p.series {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	snapshot := seriesPlanSnapshot{
		Series: make([]Series, 0, len(ids)),
		Slots:  make(map[string][]Slot, len(ids)),
	}
	for _, id := range ids {
		snapshot.Series = append(snapshot.Series, p.series[id])
		snapshot.Slots[id] = append([]Slot(nil), p.slots[id]...)
	}
	return json.Marshal(snapshot)
}

// RestoreSnapshot restores all series and slots from a snapshot.
func (p *ContentSeriesPlan) RestoreSnapshot(data []byte) error {
	var snapshot seriesPlanSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: decode snapshot: %v", ErrInvalidState, err)
	}

	restoredSeries := make(map[string]Series, len(snapshot.Series))
	for _, series := range snapshot.Series {
		if _, exists := restoredSeries[series.ID]; exists {
			return fmt.Errorf("%w: duplicate series %q", ErrInvalidState, series.ID)
		}
		if series.SlotCount < 1 || series.SlotCount > 500 || !validSeriesState(series.State) {
			return fmt.Errorf("%w: invalid series %q", ErrInvalidState, series.ID)
		}
		if series.ReopenCount < 0 {
			return fmt.Errorf("%w: negative reopen count for %q", ErrInvalidState, series.ID)
		}
		restoredSeries[series.ID] = series
	}

	restoredSlots := make(map[string][]Slot, len(snapshot.Slots))
	for id, slots := range snapshot.Slots {
		series, ok := restoredSeries[id]
		if !ok {
			return fmt.Errorf("%w: slots for unknown series %q", ErrInvalidState, id)
		}
		if len(slots) != series.SlotCount {
			return fmt.Errorf("%w: slot count mismatch for %q", ErrInvalidState, id)
		}

		copied := append([]Slot(nil), slots...)
		sort.Slice(copied, func(i, j int) bool {
			return copied[i].Number < copied[j].Number
		})
		for i, slot := range copied {
			if slot.Number != i+1 || !validSlotState(slot.State) {
				return fmt.Errorf("%w: invalid slot %d for %q", ErrInvalidState, slot.Number, id)
			}
			if err := validateSlotBinding(slot); err != nil {
				return fmt.Errorf("%w: slot %d for %q: %v", ErrInvalidState, slot.Number, id, err)
			}
		}
		restoredSlots[id] = copied
	}

	for id := range restoredSeries {
		if _, ok := restoredSlots[id]; !ok {
			return fmt.Errorf("%w: missing slots for series %q", ErrInvalidState, id)
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.series = restoredSeries
	p.slots = restoredSlots
	return nil
}

type seriesPlanSnapshot struct {
	Series []Series          `json:"series"`
	Slots  map[string][]Slot `json:"slots"`
}

func (p *ContentSeriesPlan) ensureInitialized() {
	if p.series == nil {
		p.series = make(map[string]Series)
	}
	if p.slots == nil {
		p.slots = make(map[string][]Slot)
	}
}

func (p *ContentSeriesPlan) mutableSeries(seriesID string, slotNumber int) (Series, []Slot, int, error) {
	series, ok := p.series[seriesID]
	if !ok {
		return Series{}, nil, 0, ErrNotFound
	}
	if series.State == SeriesArchived {
		return Series{}, nil, 0, ErrSeriesArchived
	}
	if slotNumber < 1 || slotNumber > series.SlotCount {
		return Series{}, nil, 0, ErrInvalidSlot
	}
	slots, ok := p.slots[seriesID]
	if !ok || len(slots) != series.SlotCount {
		return Series{}, nil, 0, ErrInvalidState
	}
	return series, slots, slotNumber - 1, nil
}

func publishedSeriesState(slots []Slot) string {
	if allSlotsPublished(slots) {
		return SeriesCompleted
	}
	return SeriesSerializing
}

func allSlotsPublished(slots []Slot) bool {
	if len(slots) == 0 {
		return false
	}
	for _, slot := range slots {
		if slot.State != SlotPublished {
			return false
		}
	}
	return true
}

func hasWithdrawnSlot(slots []Slot) bool {
	for _, slot := range slots {
		if slot.State == SlotWithdrawn {
			return true
		}
	}
	return false
}

func validSeriesState(state string) bool {
	switch state {
	case SeriesPlanned, SeriesSerializing, SeriesCompleted, SeriesArchived:
		return true
	default:
		return false
	}
}

func validSlotState(state string) bool {
	switch state {
	case SlotPlanned, SlotFilled, SlotPublished, SlotWithdrawn:
		return true
	default:
		return false
	}
}

func validateSlotBinding(slot Slot) error {
	switch slot.State {
	case SlotPlanned, SlotWithdrawn:
		if slot.MemberID != "" {
			return errors.New("empty slot has a member")
		}
	case SlotFilled, SlotPublished:
		if slot.MemberID == "" {
			return errors.New("occupied slot has no member")
		}
	}
	return nil
}
