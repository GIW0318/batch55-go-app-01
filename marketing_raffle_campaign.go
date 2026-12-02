package task

import "errors"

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

// MarketingRaffleCampaign owns entries, the sealed snapshot and prize slots.
type MarketingRaffleCampaign struct {
	campaignID string
}

// NewCampaign creates a campaign with a daily entry limit, a prize count and a
// total entry capacity.
func NewCampaign(campaignID string, dailyLimit, prizeCount, maxEntries int) (*MarketingRaffleCampaign, error) {
	return nil, errNotImplemented
}

// Enter registers one participation with an explicit day sequence.
func (c *MarketingRaffleCampaign) Enter(participantID, day string, daySeq int) (RaffleEntry, error) {
	return RaffleEntry{}, errNotImplemented
}

// SealEntries freezes the current registrations into a read-only snapshot.
func (c *MarketingRaffleCampaign) SealEntries() error {
	return errNotImplemented
}

// Draw selects winners from the sealed snapshot only.
func (c *MarketingRaffleCampaign) Draw() (DrawResult, error) {
	return DrawResult{}, errNotImplemented
}

// ReservePrize binds an available prize slot to a winner.
func (c *MarketingRaffleCampaign) ReservePrize(participantID string) (PrizeReservation, error) {
	return PrizeReservation{}, errNotImplemented
}

// Claim marks the reserved prize of a winner as claimed.
func (c *MarketingRaffleCampaign) Claim(participantID string) error {
	return errNotImplemented
}

// Forfeit records that a winner gives up and hands the prize to the next
// eligible participant in draw order.
func (c *MarketingRaffleCampaign) Forfeit(participantID string) error {
	return errNotImplemented
}

// Result returns the current entries of one participant ordered by sequence.
func (c *MarketingRaffleCampaign) Result(participantID string) ([]RaffleEntry, error) {
	return nil, errNotImplemented
}

// Snapshot returns the read-only registration snapshot taken at seal time.
func (c *MarketingRaffleCampaign) Snapshot() ([]RaffleEntry, error) {
	return nil, errNotImplemented
}

// Winners returns the current winners ordered by prize rank.
func (c *MarketingRaffleCampaign) Winners() ([]string, error) {
	return nil, errNotImplemented
}

// PrizeLedger returns all prize slots ordered by rank.
func (c *MarketingRaffleCampaign) PrizeLedger() ([]PrizeRecord, error) {
	return nil, errNotImplemented
}

// CampaignState reports the current campaign state.
func (c *MarketingRaffleCampaign) CampaignState() CampaignState {
	return ""
}

// Export serializes the campaign state for recovery.
func (c *MarketingRaffleCampaign) Export() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the campaign state from a previously exported payload.
func (c *MarketingRaffleCampaign) Restore(data []byte) error {
	return errNotImplemented
}
