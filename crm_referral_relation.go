package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidInput      = errors.New("invalid input")
	ErrProfileNotFound   = errors.New("account profile not found")
	ErrRelationExists    = errors.New("referral relation already exists")
	ErrRelationNotFound  = errors.New("referral relation not found")
	ErrRelationState     = errors.New("referral relation state conflict")
	ErrSameAccount       = errors.New("inviter and referee must differ")
	ErrInviterIneligible = errors.New("inviter is not eligible")
	ErrAlreadyEffective  = errors.New("referee already has an effective relation")
	ErrPaymentIneligible = errors.New("payment is not eligible")
	ErrRewardNotFound    = errors.New("referral reward not found")
	ErrRewardNotMature   = errors.New("referral reward is not mature")
	ErrRewardState       = errors.New("referral reward state conflict")
	ErrBadSnapshot       = errors.New("malformed referral snapshot")
)

// Relation lifecycle states.
const (
	RelationCandidate  = "candidate"
	RelationQualifying = "qualifying"
	RelationEffective  = "effective"
	RelationExpired    = "expired"
)

// Reward maturity states.
const (
	RewardPendingMaturity = "pending_maturity"
	RewardAvailable       = "available"
	RewardIssued          = "issued"
	RewardReversed        = "reversed"
)

// Qualification reasons.
const (
	ReasonQualified          = "qualified"
	ReasonWindowElapsed      = "window_elapsed"
	ReasonHouseholdMatch     = "household_match"
	ReasonDeviceMatch        = "device_match"
	ReasonPaymentToolMatch   = "payment_tool_match"
	ReasonRefereeUnavailable = "referee_unavailable"
)

// ReferralConfig carries the two time windows of the referral programme.
type ReferralConfig struct {
	QualificationWindow time.Duration
	MaturityWindow      time.Duration
}

// PaymentEvent is the successful-payment record used for qualification.
type PaymentEvent struct {
	PaymentID           string
	Amount              int64
	Succeeded           bool
	Refunded            bool
	HouseholdID         string
	DeviceID            string
	PaymentInstrumentID string
	PaidAt              time.Time
}

// RefundEvent identifies the original reward that must be reversed.
type RefundEvent struct {
	RewardID   string
	PaymentID  string
	RefundedAt time.Time
}

// ReferralRelation is one invitation relationship between two accounts.
type ReferralRelation struct {
	ID                  string
	InviterID           string
	RefereeID           string
	State               string
	CreatedAt           time.Time
	AcceptedAt          time.Time
	ExpiresAt           time.Time
	EffectiveAt         time.Time
	ExpiredAt           time.Time
	QualifyingPaymentID string
}

// ReferralRewardMaturity is the single reward record created when a relation
// becomes effective.
type ReferralRewardMaturity struct {
	ID                string
	RelationID        string
	RefereeID         string
	State             string
	CreatedAt         time.Time
	MatureAt          time.Time
	IssuedAt          time.Time
	ReversedAt        time.Time
	ReversedPaymentID string
}

// QualificationResult reports the outcome of one qualification attempt.
type QualificationResult struct {
	Relation ReferralRelation
	Reward   *ReferralRewardMaturity
	Reason   string
}

// CrmReferralRelation owns referral relations and their reward maturity.
type CrmReferralRelation struct {
	cfg ReferralConfig
}

// NewCrmReferralRelation builds an empty referral ledger.
func NewCrmReferralRelation(cfg ReferralConfig) *CrmReferralRelation {
	return &CrmReferralRelation{cfg: cfg}
}

// RegisterProfile records the household, device and payment tool of an account.
func (c *CrmReferralRelation) RegisterProfile(accountID, householdID, deviceID, paymentInstrumentID string) error {
	return errNotImplemented
}

// Invite creates a candidate relation from an inviter to a referee.
func (c *CrmReferralRelation) Invite(inviterID, refereeID string, at time.Time) (ReferralRelation, error) {
	return ReferralRelation{}, errNotImplemented
}

// AcceptCandidate moves a candidate relation into its qualification window.
func (c *CrmReferralRelation) AcceptCandidate(relationID string, at time.Time) (ReferralRelation, error) {
	return ReferralRelation{}, errNotImplemented
}

// Qualify evaluates the first eligible payment of a qualifying relation.
func (c *CrmReferralRelation) Qualify(relationID string, payment PaymentEvent) (QualificationResult, error) {
	return QualificationResult{}, errNotImplemented
}

// Expire closes qualification windows that elapsed without a qualifying payment.
func (c *CrmReferralRelation) Expire(now time.Time) (int, error) {
	return 0, errNotImplemented
}

// RelationOf returns the relation currently attached to a referee.
func (c *CrmReferralRelation) RelationOf(refereeID string) (ReferralRelation, bool) {
	return ReferralRelation{}, false
}

// CandidateRelations lists every relation created for a referee.
func (c *CrmReferralRelation) CandidateRelations(refereeID string) []ReferralRelation {
	return nil
}

// IssueReward moves a matured reward to issued.
func (c *CrmReferralRelation) IssueReward(relationID string, at time.Time) (ReferralRewardMaturity, error) {
	return ReferralRewardMaturity{}, errNotImplemented
}

// Refund reverses the original reward identified by the refund event.
func (c *CrmReferralRelation) Refund(event RefundEvent) (ReferralRewardMaturity, error) {
	return ReferralRewardMaturity{}, errNotImplemented
}

// RewardOf returns the reward created for a relation.
func (c *CrmReferralRelation) RewardOf(relationID string) (ReferralRewardMaturity, bool) {
	return ReferralRewardMaturity{}, false
}

// Snapshot serialises the referral ledger for recovery.
func (c *CrmReferralRelation) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the referral ledger with a snapshot payload.
func (c *CrmReferralRelation) Restore(data []byte) error {
	return errNotImplemented
}
