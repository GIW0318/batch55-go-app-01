package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidCampaignConfig   = errors.New("invalid campaign config")
	ErrCampaignSealed          = errors.New("campaign sealed")
	ErrAlreadySealed           = errors.New("campaign already sealed")
	ErrNotSealed               = errors.New("campaign not sealed")
	ErrAlreadyDrawn            = errors.New("campaign already drawn")
	ErrNotDrawn                = errors.New("campaign not drawn")
	ErrDuplicateEntry          = errors.New("duplicate raffle entry")
	ErrInvalidDaySequence      = errors.New("invalid day sequence")
	ErrDailyLimitReached       = errors.New("daily entry limit reached")
	ErrCampaignCapacityReached = errors.New("campaign entry capacity reached")
	ErrParticipantNotFound     = errors.New("participant not found")
	ErrNotWinner               = errors.New("participant is not a winner")
	ErrEntryForfeited          = errors.New("entry already forfeited")
	ErrPrizeNotReserved        = errors.New("prize not reserved")
	ErrPrizeAlreadyReserved    = errors.New("prize already reserved")
	ErrPrizeAlreadyClaimed     = errors.New("prize already claimed")
	ErrPrizeStockExhausted     = errors.New("prize stock exhausted")
	ErrRestoreFailed           = errors.New("restore failed")
)

// CampaignState describes the lifecycle of a raffle campaign.
type CampaignState string

const (
	CampaignOpen    CampaignState = "open"
	CampaignSealed  CampaignState = "sealed"
	CampaignDrawing CampaignState = "drawing"
	CampaignDrawn   CampaignState = "drawn"
	CampaignClosed  CampaignState = "closed"
)

// EntryState describes where a single raffle entry stands.
type EntryState string

const (
	EntryRegistered EntryState = "registered"
	EntryValid      EntryState = "valid"
	EntryWon        EntryState = "won"
	EntryLost       EntryState = "lost"
	EntryForfeited  EntryState = "forfeited"
)

// PrizeState describes the lifecycle of a prize slot.
type PrizeState string

const (
	PrizeAvailable PrizeState = "available"
	PrizeReserved  PrizeState = "reserved"
	PrizeClaimed   PrizeState = "claimed"
	PrizeRecycled  PrizeState = "recycled"
)

// RaffleEntry is one registration of a participant on a given day.
type RaffleEntry struct {
	EntryID       string
	CampaignID    string
	ParticipantID string
	Day           string
	DaySequence   int
	Sequence      int
	State         EntryState
}

// PrizeRecord is one prize slot in the campaign.
type PrizeRecord struct {
	PrizeID       string
	Rank          int
	ParticipantID string
	State         PrizeState
}

// PrizeReservation binds a prize slot to a winner.
type PrizeReservation struct {
	PrizeID       string
	Rank          int
	ParticipantID string
	State         PrizeState
}

// DrawResult reports the outcome of a draw over the sealed snapshot.
type DrawResult struct {
	CampaignID   string
	SnapshotSize int
	Winners      []string
	DrawnCount   int
	PrizeCount   int
}

// exportVersion tags the Export payload format.
const exportVersion = 1

// campaignExport is the serializable snapshot of a MarketingRaffleCampaign.
type campaignExport struct {
	Version    int            `json:"version"`
	CampaignID string         `json:"campaign_id"`
	DailyLimit int            `json:"daily_limit"`
	PrizeCount int            `json:"prize_count"`
	MaxEntries int            `json:"max_entries"`
	State      CampaignState  `json:"state"`
	Entries    []RaffleEntry  `json:"entries"`
	Snapshot   []RaffleEntry  `json:"snapshot"`
	Prizes     []PrizeRecord  `json:"prizes"`
	DedupKeys  []string       `json:"dedup_keys"`
	DayCounts  map[string]int `json:"day_counts"`
}

// MarketingRaffleCampaign owns entries, the sealed snapshot and prize slots.
//
// All exported methods are safe for concurrent use: a single mutex serializes
// registration, sealing, drawing and replacement so every observer sees one
// complete, consistent result.
type MarketingRaffleCampaign struct {
	mu sync.Mutex

	campaignID string
	dailyLimit int
	prizeCount int
	maxEntries int

	state CampaignState

	// entries is the live registration ledger, ordered by global Sequence.
	entries []RaffleEntry

	// dedupKeys stores the (campaign, participant, day, daySeq) uniqueness key.
	dedupKeys map[string]struct{}

	// dayCounts counts accepted entries per (participant, day).
	dayCounts map[string]int

	// snapshot is the immutable copy captured at SealEntries; it is never mutated.
	snapshot []RaffleEntry

	// prizes are the rank-ordered prize slots created by Draw.
	prizes []PrizeRecord
}

// NewCampaign creates a campaign with a daily entry limit, a prize count and a
// total entry capacity.
func NewCampaign(campaignID string, dailyLimit, prizeCount, maxEntries int) (*MarketingRaffleCampaign, error) {
	if campaignID == "" || dailyLimit <= 0 || prizeCount <= 0 || maxEntries <= 0 {
		return nil, ErrInvalidCampaignConfig
	}
	return &MarketingRaffleCampaign{
		campaignID: campaignID,
		dailyLimit: dailyLimit,
		prizeCount: prizeCount,
		maxEntries: maxEntries,
		state:      CampaignOpen,
		entries:    make([]RaffleEntry, 0),
		dedupKeys:  make(map[string]struct{}),
		dayCounts:  make(map[string]int),
	}, nil
}

func entryDedupKey(campaignID, participantID, day string, daySeq int) string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%d", campaignID, participantID, day, daySeq)
}

func participantDayKey(participantID, day string) string {
	return participantID + "\x00" + day
}

// Enter registers one participation with an explicit day sequence.
func (c *MarketingRaffleCampaign) Enter(participantID, day string, daySeq int) (RaffleEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.state != CampaignOpen {
		return RaffleEntry{}, ErrCampaignSealed
	}
	if participantID == "" || day == "" {
		return RaffleEntry{}, errors.New("participant id and day are required")
	}
	if daySeq < 1 {
		return RaffleEntry{}, ErrInvalidDaySequence
	}
	if daySeq > c.dailyLimit {
		return RaffleEntry{}, ErrDailyLimitReached
	}

	key := entryDedupKey(c.campaignID, participantID, day, daySeq)
	if _, duplicate := c.dedupKeys[key]; duplicate {
		return RaffleEntry{}, ErrDuplicateEntry
	}
	if len(c.entries) >= c.maxEntries {
		return RaffleEntry{}, ErrCampaignCapacityReached
	}

	dayKey := participantDayKey(participantID, day)
	if c.dayCounts[dayKey] >= c.dailyLimit {
		return RaffleEntry{}, ErrDailyLimitReached
	}

	sequence := len(c.entries) + 1
	entry := RaffleEntry{
		EntryID:       fmt.Sprintf("%s-entry-%d", c.campaignID, sequence),
		CampaignID:    c.campaignID,
		ParticipantID: participantID,
		Day:           day,
		DaySequence:   daySeq,
		Sequence:      sequence,
		State:         EntryRegistered,
	}
	c.entries = append(c.entries, entry)
	c.dedupKeys[key] = struct{}{}
	c.dayCounts[dayKey]++
	return entry, nil
}

// SealEntries freezes the current registrations into a read-only snapshot.
func (c *MarketingRaffleCampaign) SealEntries() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.state != CampaignOpen {
		return ErrAlreadySealed
	}

	for i := range c.entries {
		c.entries[i].State = EntryValid
	}
	c.snapshot = make([]RaffleEntry, len(c.entries))
	copy(c.snapshot, c.entries)
	c.state = CampaignSealed
	return nil
}

// Draw selects winners from the sealed snapshot only.
func (c *MarketingRaffleCampaign) Draw() (DrawResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch c.state {
	case CampaignDrawn, CampaignClosed:
		return DrawResult{}, ErrAlreadyDrawn
	case CampaignSealed:
	default:
		return DrawResult{}, ErrNotSealed
	}

	c.state = CampaignDrawing

	c.prizes = make([]PrizeRecord, c.prizeCount)
	for rank := 1; rank <= c.prizeCount; rank++ {
		c.prizes[rank-1] = PrizeRecord{
			PrizeID: fmt.Sprintf("%s-prize-%d", c.campaignID, rank),
			Rank:    rank,
			State:   PrizeAvailable,
		}
	}

	// Select winners in global entry-sequence order. Each participant wins at
	// most once; later entries of an already-selected participant are skipped.
	winningSequence := make(map[string]int)
	winnerOrder := make([]string, 0, c.prizeCount)
	rank := 0
	for _, entry := range c.snapshot {
		participantID := entry.ParticipantID
		if _, won := winningSequence[participantID]; won {
			continue
		}
		if rank >= c.prizeCount {
			break
		}
		winningSequence[participantID] = entry.Sequence
		rank++
		c.prizes[rank-1].ParticipantID = participantID
		winnerOrder = append(winnerOrder, participantID)
	}

	winningSequences := make(map[int]bool, len(winningSequence))
	for _, sequence := range winningSequence {
		winningSequences[sequence] = true
	}
	for i := range c.entries {
		if winningSequences[c.entries[i].Sequence] {
			c.entries[i].State = EntryWon
		} else {
			c.entries[i].State = EntryLost
		}
	}

	c.state = CampaignDrawn

	return DrawResult{
		CampaignID:   c.campaignID,
		SnapshotSize: len(c.snapshot),
		Winners:      append([]string(nil), winnerOrder...),
		DrawnCount:   len(winnerOrder),
		PrizeCount:   c.prizeCount,
	}, nil
}

func (c *MarketingRaffleCampaign) requireDrawnLocked() error {
	if c.state != CampaignDrawn && c.state != CampaignClosed {
		return ErrNotDrawn
	}
	return nil
}

// prizeSlotIndexLocked returns the rank slot currently bound to participantID.
func (c *MarketingRaffleCampaign) prizeSlotIndexLocked(participantID string) int {
	for i := range c.prizes {
		if c.prizes[i].ParticipantID == participantID {
			return i
		}
	}
	return -1
}

func (c *MarketingRaffleCampaign) participantExistsLocked(participantID string) bool {
	for i := range c.entries {
		if c.entries[i].ParticipantID == participantID {
			return true
		}
	}
	return false
}

func (c *MarketingRaffleCampaign) participantForfeitedLocked(participantID string) bool {
	for i := range c.entries {
		if c.entries[i].ParticipantID == participantID && c.entries[i].State == EntryForfeited {
			return true
		}
	}
	return false
}

func (c *MarketingRaffleCampaign) participantErrorLocked(participantID string) error {
	if !c.participantExistsLocked(participantID) {
		return ErrParticipantNotFound
	}
	if c.participantForfeitedLocked(participantID) {
		return ErrEntryForfeited
	}
	return ErrNotWinner
}

func (c *MarketingRaffleCampaign) entryIndexBySequenceLocked(sequence int) int {
	for i := range c.entries {
		if c.entries[i].Sequence == sequence {
			return i
		}
	}
	return -1
}

// pickReplacementLocked walks the sealed snapshot in draw order and returns
// the first participant who is not currently holding a prize and has not
// forfeited. It must be called with c.mu held.
func (c *MarketingRaffleCampaign) pickReplacementLocked() (string, int) {
	holders := make(map[string]bool)
	for i := range c.prizes {
		slot := &c.prizes[i]
		if slot.ParticipantID != "" && slot.State != PrizeRecycled {
			holders[slot.ParticipantID] = true
		}
	}

	forfeited := make(map[string]bool)
	for i := range c.entries {
		if c.entries[i].State == EntryForfeited {
			forfeited[c.entries[i].ParticipantID] = true
		}
	}

	for _, entry := range c.snapshot {
		participantID := entry.ParticipantID
		if participantID == "" || holders[participantID] || forfeited[participantID] {
			continue
		}
		return participantID, entry.Sequence
	}
	return "", 0
}

// ReservePrize binds an available prize slot to a winner.
func (c *MarketingRaffleCampaign) ReservePrize(participantID string) (PrizeReservation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.requireDrawnLocked(); err != nil {
		return PrizeReservation{}, err
	}

	index := c.prizeSlotIndexLocked(participantID)
	if index < 0 {
		return PrizeReservation{}, c.participantErrorLocked(participantID)
	}

	slot := &c.prizes[index]
	switch slot.State {
	case PrizeAvailable:
		slot.State = PrizeReserved
	case PrizeReserved:
		return PrizeReservation{}, ErrPrizeAlreadyReserved
	case PrizeClaimed:
		return PrizeReservation{}, ErrPrizeAlreadyClaimed
	default:
		return PrizeReservation{}, ErrNotWinner
	}

	return PrizeReservation{
		PrizeID:       slot.PrizeID,
		Rank:          slot.Rank,
		ParticipantID: slot.ParticipantID,
		State:         slot.State,
	}, nil
}

// Claim marks the reserved prize of a winner as claimed.
func (c *MarketingRaffleCampaign) Claim(participantID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.requireDrawnLocked(); err != nil {
		return err
	}

	index := c.prizeSlotIndexLocked(participantID)
	if index < 0 {
		return c.participantErrorLocked(participantID)
	}

	slot := &c.prizes[index]
	switch slot.State {
	case PrizeReserved:
		slot.State = PrizeClaimed
		return nil
	case PrizeClaimed:
		return ErrPrizeAlreadyClaimed
	case PrizeAvailable:
		return ErrPrizeNotReserved
	default:
		return ErrPrizeNotReserved
	}
}

// Forfeit records that a winner gives up (or times out) and hands the same
// prize rank to the next eligible participant in draw order. If nobody is
// eligible, the rank's prize is recycled and the rank stays vacant.
func (c *MarketingRaffleCampaign) Forfeit(participantID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.requireDrawnLocked(); err != nil {
		return err
	}

	index := c.prizeSlotIndexLocked(participantID)
	if index < 0 {
		return c.participantErrorLocked(participantID)
	}

	slot := &c.prizes[index]
	if slot.State == PrizeClaimed {
		return ErrPrizeAlreadyClaimed
	}

	for i := range c.entries {
		if c.entries[i].ParticipantID == participantID && c.entries[i].State == EntryWon {
			c.entries[i].State = EntryForfeited
			break
		}
	}

	// Release the rank before looking for a replacement; the rank itself is
	// reused so prize count and rank positions never change.
	slot.ParticipantID = ""

	replacementID, replacementSequence := c.pickReplacementLocked()
	if replacementID == "" {
		// No eligible successor: recycle the prize and leave the rank vacant.
		slot.State = PrizeRecycled
		return nil
	}

	slot.ParticipantID = replacementID
	slot.State = PrizeReserved
	if entryIndex := c.entryIndexBySequenceLocked(replacementSequence); entryIndex >= 0 {
		c.entries[entryIndex].State = EntryWon
	}
	return nil
}

// Result returns the current entries of one participant ordered by sequence.
func (c *MarketingRaffleCampaign) Result(participantID string) ([]RaffleEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	result := make([]RaffleEntry, 0)
	for i := range c.entries {
		if c.entries[i].ParticipantID == participantID {
			result = append(result, c.entries[i])
		}
	}
	if len(result) == 0 {
		return nil, ErrParticipantNotFound
	}
	return result, nil
}

// Snapshot returns the read-only registration snapshot taken at seal time.
func (c *MarketingRaffleCampaign) Snapshot() ([]RaffleEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.snapshot == nil {
		return nil, ErrNotSealed
	}
	result := make([]RaffleEntry, len(c.snapshot))
	copy(result, c.snapshot)
	return result, nil
}

// Winners returns the current winners ordered by prize rank.
func (c *MarketingRaffleCampaign) Winners() ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.requireDrawnLocked(); err != nil {
		return nil, err
	}

	winners := make([]string, 0, len(c.prizes))
	for i := range c.prizes {
		slot := &c.prizes[i]
		if slot.ParticipantID != "" && slot.State != PrizeRecycled {
			winners = append(winners, slot.ParticipantID)
		}
	}
	return winners, nil
}

// PrizeLedger returns all prize slots ordered by rank.
func (c *MarketingRaffleCampaign) PrizeLedger() ([]PrizeRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.requireDrawnLocked(); err != nil {
		return nil, err
	}

	ledger := make([]PrizeRecord, len(c.prizes))
	copy(ledger, c.prizes)
	return ledger, nil
}

// CampaignState reports the current campaign state.
func (c *MarketingRaffleCampaign) CampaignState() CampaignState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Export serializes the campaign state for recovery.
func (c *MarketingRaffleCampaign) Export() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	dto := campaignExport{
		Version:    exportVersion,
		CampaignID: c.campaignID,
		DailyLimit: c.dailyLimit,
		PrizeCount: c.prizeCount,
		MaxEntries: c.maxEntries,
		State:      c.state,
		Entries:    append([]RaffleEntry(nil), c.entries...),
		Snapshot:   append([]RaffleEntry(nil), c.snapshot...),
		Prizes:     append([]PrizeRecord(nil), c.prizes...),
		DedupKeys:  make([]string, 0, len(c.dedupKeys)),
		DayCounts:  make(map[string]int, len(c.dayCounts)),
	}
	for key := range c.dedupKeys {
		dto.DedupKeys = append(dto.DedupKeys, key)
	}
	for key, count := range c.dayCounts {
		dto.DayCounts[key] = count
	}

	data, err := json.Marshal(dto)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRestoreFailed, err)
	}
	return data, nil
}

// Restore replaces the campaign state from a previously exported payload.
func (c *MarketingRaffleCampaign) Restore(data []byte) error {
	var dto campaignExport
	if err := json.Unmarshal(data, &dto); err != nil {
		return fmt.Errorf("%w: %v", ErrRestoreFailed, err)
	}
	if dto.Version != exportVersion {
		return fmt.Errorf("%w: unsupported payload version %d", ErrRestoreFailed, dto.Version)
	}
	if dto.CampaignID == "" || dto.DailyLimit <= 0 || dto.PrizeCount <= 0 || dto.MaxEntries <= 0 {
		return fmt.Errorf("%w: invalid campaign configuration", ErrRestoreFailed)
	}
	switch dto.State {
	case CampaignOpen, CampaignSealed, CampaignDrawing, CampaignDrawn, CampaignClosed:
	default:
		return fmt.Errorf("%w: unknown campaign state %q", ErrRestoreFailed, dto.State)
	}
	if dto.Entries == nil {
		dto.Entries = []RaffleEntry{}
	}
	if dto.Snapshot == nil {
		dto.Snapshot = []RaffleEntry{}
	}
	if dto.Prizes == nil {
		dto.Prizes = []PrizeRecord{}
	}
	if dto.DayCounts == nil {
		dto.DayCounts = map[string]int{}
	}

	dedupKeys := make(map[string]struct{}, len(dto.DedupKeys))
	for _, key := range dto.DedupKeys {
		dedupKeys[key] = struct{}{}
	}
	entries := append([]RaffleEntry(nil), dto.Entries...)
	snapshot := append([]RaffleEntry(nil), dto.Snapshot...)
	prizes := append([]PrizeRecord(nil), dto.Prizes...)
	dayCounts := make(map[string]int, len(dto.DayCounts))
	for key, count := range dto.DayCounts {
		dayCounts[key] = count
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.campaignID = dto.CampaignID
	c.dailyLimit = dto.DailyLimit
	c.prizeCount = dto.PrizeCount
	c.maxEntries = dto.MaxEntries
	c.state = dto.State
	c.entries = entries
	c.snapshot = snapshot
	c.prizes = prizes
	c.dedupKeys = dedupKeys
	c.dayCounts = dayCounts
	return nil
}
