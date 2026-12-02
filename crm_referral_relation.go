package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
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

// profileRecord is the latest registered identity profile of one account.
type profileRecord struct {
	AccountID           string `json:"account_id"`
	HouseholdID         string `json:"household_id"`
	DeviceID            string `json:"device_id"`
	PaymentInstrumentID string `json:"payment_instrument_id"`
}

const (
	snapshotMagic   = "gsb/batch55-go-app-crm-06/referral-ledger"
	snapshotVersion = 1
)

// snapshotPayload is the serialisable form of the whole referral ledger:
// profiles, relations, the per-referee relation index, rewards and the
// relation-to-reward links together with both programme windows.
type snapshotPayload struct {
	Magic            string                            `json:"magic"`
	Version          int                               `json:"version"`
	Seq              uint64                            `json:"seq"`
	Config           ReferralConfig                    `json:"config"`
	Profiles         map[string]profileRecord          `json:"profiles"`
	Relations        map[string]ReferralRelation       `json:"relations"`
	RefereeRelations map[string][]string               `json:"referee_relations"`
	Rewards          map[string]ReferralRewardMaturity `json:"rewards"`
	RelationRewards  map[string]string                 `json:"relation_rewards"`
}

// CrmReferralRelation owns referral relations and their reward maturity.
//
// A single mutex guards the whole ledger so that the uniqueness adjudication
// (one effective relation per referee, exactly one reward per effective
// relation, reversal of the original reward on refund) is one atomic
// critical section. All timestamps are supplied by the caller, so the hard
// qualification and maturity windows are evaluated deterministically.
type CrmReferralRelation struct {
	mu sync.Mutex

	cfg ReferralConfig
	seq uint64

	profiles         map[string]profileRecord
	relations        map[string]ReferralRelation
	refereeRelations map[string][]string
	rewards          map[string]ReferralRewardMaturity
	relationRewards  map[string]string
}

// NewCrmReferralRelation builds an empty referral ledger.
func NewCrmReferralRelation(cfg ReferralConfig) *CrmReferralRelation {
	return &CrmReferralRelation{
		cfg:              cfg,
		profiles:         make(map[string]profileRecord),
		relations:        make(map[string]ReferralRelation),
		refereeRelations: make(map[string][]string),
		rewards:          make(map[string]ReferralRewardMaturity),
		relationRewards:  make(map[string]string),
	}
}

// nextID returns a ledger-unique identifier with the given prefix. The
// caller must hold c.mu.
func (c *CrmReferralRelation) nextID(prefix string) string {
	c.seq++
	return fmt.Sprintf("%s-%d", prefix, c.seq)
}

// RegisterProfile records the household, device and payment tool of an
// account. A later registration for the same account replaces the previous
// record and is the one used by overlap checks.
func (c *CrmReferralRelation) RegisterProfile(accountID, householdID, deviceID, paymentInstrumentID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if accountID == "" || householdID == "" || deviceID == "" || paymentInstrumentID == "" {
		return ErrInvalidInput
	}
	c.profiles[accountID] = profileRecord{
		AccountID:           accountID,
		HouseholdID:         householdID,
		DeviceID:            deviceID,
		PaymentInstrumentID: paymentInstrumentID,
	}
	return nil
}

// Invite creates a candidate relation from an inviter to a referee. The
// invitation only establishes a candidate; the referee must accept before
// the qualification window starts.
func (c *CrmReferralRelation) Invite(inviterID, refereeID string, at time.Time) (ReferralRelation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if inviterID == refereeID {
		return ReferralRelation{}, ErrSameAccount
	}
	if _, ok := c.profiles[inviterID]; !ok {
		return ReferralRelation{}, ErrProfileNotFound
	}

	for _, relationID := range c.refereeRelations[refereeID] {
		existing := c.relations[relationID]
		if existing.InviterID == inviterID {
			return ReferralRelation{}, ErrRelationExists
		}
		if existing.State == RelationEffective {
			return ReferralRelation{}, ErrAlreadyEffective
		}
	}

	relation := ReferralRelation{
		ID:        c.nextID("rel"),
		InviterID: inviterID,
		RefereeID: refereeID,
		State:     RelationCandidate,
		CreatedAt: at,
	}
	c.relations[relation.ID] = relation
	c.refereeRelations[refereeID] = append(c.refereeRelations[refereeID], relation.ID)
	return relation, nil
}

// AcceptCandidate moves a candidate relation into its qualification window.
// The window starts at accept time and its end is written onto the relation.
func (c *CrmReferralRelation) AcceptCandidate(relationID string, at time.Time) (ReferralRelation, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	relation, ok := c.relations[relationID]
	if !ok {
		return ReferralRelation{}, ErrRelationNotFound
	}
	if relation.State != RelationCandidate {
		return ReferralRelation{}, ErrRelationState
	}

	relation.State = RelationQualifying
	relation.AcceptedAt = at
	relation.ExpiresAt = at.Add(c.cfg.QualificationWindow)
	c.relations[relationID] = relation
	return relation, nil
}

// Qualify evaluates a payment against one qualifying relation. The whole
// adjudication (eligibility, overlap detection, effective uniqueness,
// single reward creation and sibling expiry) runs under the ledger lock.
func (c *CrmReferralRelation) Qualify(relationID string, payment PaymentEvent) (QualificationResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	relation, ok := c.relations[relationID]
	if !ok {
		return QualificationResult{}, ErrRelationNotFound
	}
	if relation.State != RelationQualifying {
		return QualificationResult{Relation: relation}, ErrRelationState
	}

	// The first qualifying payment must be a successful, non-refunded
	// payment. Failed or refunded attempts leave the relation qualifying.
	if !payment.Succeeded || payment.Refunded {
		return QualificationResult{Relation: relation}, ErrPaymentIneligible
	}

	// Hard qualification window: the payment must land inside
	// [AcceptedAt, ExpiresAt). The window is never extended; an elapsed
	// window is closed by Expire, after which Qualify reports state conflict.
	if payment.PaidAt.Before(relation.AcceptedAt) || !payment.PaidAt.Before(relation.ExpiresAt) {
		return QualificationResult{Relation: relation}, ErrPaymentIneligible
	}

	// Any overlap with the latest inviter profile is a self-referral signal:
	// the relation expires immediately and no reward is ever created.
	inviterProfile := c.profiles[relation.InviterID]
	switch {
	case payment.HouseholdID != "" && payment.HouseholdID == inviterProfile.HouseholdID:
		relation.State = RelationExpired
		relation.ExpiredAt = payment.PaidAt
		c.relations[relationID] = relation
		return QualificationResult{Relation: relation, Reason: ReasonHouseholdMatch}, nil
	case payment.DeviceID != "" && payment.DeviceID == inviterProfile.DeviceID:
		relation.State = RelationExpired
		relation.ExpiredAt = payment.PaidAt
		c.relations[relationID] = relation
		return QualificationResult{Relation: relation, Reason: ReasonDeviceMatch}, nil
	case payment.PaymentInstrumentID != "" && payment.PaymentInstrumentID == inviterProfile.PaymentInstrumentID:
		relation.State = RelationExpired
		relation.ExpiredAt = payment.PaidAt
		c.relations[relationID] = relation
		return QualificationResult{Relation: relation, Reason: ReasonPaymentToolMatch}, nil
	}

	// The first eligible payment wins: the relation becomes effective and
	// exactly one pending-maturity reward is created.
	paidAt := payment.PaidAt
	relation.State = RelationEffective
	relation.EffectiveAt = paidAt
	relation.QualifyingPaymentID = payment.PaymentID
	c.relations[relationID] = relation

	reward := ReferralRewardMaturity{
		ID:         c.nextID("rw"),
		RelationID: relation.ID,
		RefereeID:  relation.RefereeID,
		State:      RewardPendingMaturity,
		CreatedAt:  paidAt,
		MatureAt:   paidAt.Add(c.cfg.MaturityWindow),
	}
	c.rewards[reward.ID] = reward
	c.relationRewards[relation.ID] = reward.ID

	// Every other relation of the same referee is adjudicated expired in the
	// same critical section, so a referee can never hold two effective
	// relations (or two rewards) even when two payments complete at the
	// same instant.
	for _, siblingID := range c.refereeRelations[relation.RefereeID] {
		if siblingID == relation.ID {
			continue
		}
		sibling := c.relations[siblingID]
		if sibling.State == RelationExpired {
			continue
		}
		sibling.State = RelationExpired
		if sibling.ExpiredAt.IsZero() {
			sibling.ExpiredAt = paidAt
		}
		c.relations[siblingID] = sibling
	}

	rewardCopy := reward
	return QualificationResult{Relation: relation, Reward: &rewardCopy, Reason: ReasonQualified}, nil
}

// Expire closes qualification windows whose end has passed without a first
// eligible payment. It returns the number of relations expired in this run.
func (c *CrmReferralRelation) Expire(now time.Time) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	expired := 0
	for relationID, relation := range c.relations {
		if relation.State != RelationQualifying {
			continue
		}
		if now.Before(relation.ExpiresAt) {
			continue
		}
		relation.State = RelationExpired
		relation.ExpiredAt = now
		c.relations[relationID] = relation
		expired++
	}
	return expired, nil
}

// RelationOf returns the relation currently attached to a referee. An
// effective relation always wins; otherwise the most recently created
// relation is returned.
func (c *CrmReferralRelation) RelationOf(refereeID string) (ReferralRelation, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	relationIDs := c.refereeRelations[refereeID]
	if len(relationIDs) == 0 {
		return ReferralRelation{}, false
	}

	var latest ReferralRelation
	for _, relationID := range relationIDs {
		relation := c.relations[relationID]
		if relation.State == RelationEffective {
			return relation, true
		}
		latest = relation
	}
	return latest, true
}

// CandidateRelations returns every relation ever created for a referee, in
// creation order, including expired and effective ones.
func (c *CrmReferralRelation) CandidateRelations(refereeID string) []ReferralRelation {
	c.mu.Lock()
	defer c.mu.Unlock()

	relationIDs := c.refereeRelations[refereeID]
	if len(relationIDs) == 0 {
		return nil
	}
	relations := make([]ReferralRelation, 0, len(relationIDs))
	for _, relationID := range relationIDs {
		relations = append(relations, c.relations[relationID])
	}
	return relations
}

// IssueReward transitions the single reward of a relation from
// pending/available to issued once its maturity instant has been reached.
// Issuing early returns ErrRewardNotMature; issuing twice (or after a
// reversal) returns ErrRewardState.
func (c *CrmReferralRelation) IssueReward(relationID string, at time.Time) (ReferralRewardMaturity, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	rewardID, ok := c.relationRewards[relationID]
	if !ok {
		return ReferralRewardMaturity{}, ErrRewardNotFound
	}
	reward, ok := c.rewards[rewardID]
	if !ok {
		return ReferralRewardMaturity{}, ErrRewardNotFound
	}

	switch reward.State {
	case RewardIssued, RewardReversed:
		return ReferralRewardMaturity{}, ErrRewardState
	case RewardPendingMaturity, RewardAvailable:
		if at.Before(reward.MatureAt) {
			return ReferralRewardMaturity{}, ErrRewardNotMature
		}
		reward.State = RewardIssued
		reward.IssuedAt = at
		c.rewards[reward.ID] = reward
		return reward, nil
	default:
		return ReferralRewardMaturity{}, ErrRewardState
	}
}

// Refund reverses the original reward identified by the refund event. A
// pending, available or issued reward is moved to reversed in place and
// records the refund identifier and reversal instant. No second reward or
// compensation record is ever created; a repeated refund is a state
// conflict and an unknown reward is ErrRewardNotFound.
func (c *CrmReferralRelation) Refund(event RefundEvent) (ReferralRewardMaturity, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	reward, ok := c.rewards[event.RewardID]
	if !ok {
		return ReferralRewardMaturity{}, ErrRewardNotFound
	}
	if reward.State == RewardReversed {
		return ReferralRewardMaturity{}, ErrRewardState
	}

	reward.State = RewardReversed
	reward.ReversedAt = event.RefundedAt
	reward.ReversedPaymentID = event.PaymentID
	c.rewards[reward.ID] = reward
	return reward, nil
}

// RewardOf returns the single reward attached to a relation.
func (c *CrmReferralRelation) RewardOf(relationID string) (ReferralRewardMaturity, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	rewardID, ok := c.relationRewards[relationID]
	if !ok {
		return ReferralRewardMaturity{}, false
	}
	reward, ok := c.rewards[rewardID]
	if !ok {
		return ReferralRewardMaturity{}, false
	}
	return reward, true
}

// Snapshot serialises profiles, relations, the referee index, rewards and
// both windows into a versioned payload.
func (c *CrmReferralRelation) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	payload := snapshotPayload{
		Magic:            snapshotMagic,
		Version:          snapshotVersion,
		Seq:              c.seq,
		Config:           c.cfg,
		Profiles:         c.profiles,
		Relations:        c.relations,
		RefereeRelations: c.refereeRelations,
		Rewards:          c.rewards,
		RelationRewards:  c.relationRewards,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal referral snapshot: %w", err)
	}
	return data, nil
}

// Restore validates a snapshot payload completely before replacing the
// ledger. Any corrupt or inconsistent payload yields ErrBadSnapshot and
// leaves the current ledger untouched.
func (c *CrmReferralRelation) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&payload); err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = payload.Config
	c.seq = payload.Seq
	c.profiles = payload.Profiles
	c.relations = payload.Relations
	c.refereeRelations = payload.RefereeRelations
	c.rewards = payload.Rewards
	c.relationRewards = payload.RelationRewards
	return nil
}

// validateSnapshot checks the envelope and every referential invariant of
// a snapshot before it is allowed to replace the live ledger.
func validateSnapshot(payload *snapshotPayload) error {
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if payload.Config.QualificationWindow < 0 || payload.Config.MaturityWindow < 0 {
		return ErrBadSnapshot
	}
	if payload.Profiles == nil || payload.Relations == nil ||
		payload.RefereeRelations == nil || payload.Rewards == nil ||
		payload.RelationRewards == nil {
		return ErrBadSnapshot
	}

	for relationID, relation := range payload.Relations {
		if relation.ID != relationID {
			return ErrBadSnapshot
		}
		switch relation.State {
		case RelationCandidate, RelationQualifying, RelationEffective, RelationExpired:
		default:
			return ErrBadSnapshot
		}
	}

	for refereeID, relationIDs := range payload.RefereeRelations {
		if len(relationIDs) == 0 {
			return ErrBadSnapshot
		}
		seen := make(map[string]struct{}, len(relationIDs))
		for _, relationID := range relationIDs {
			if _, duplicated := seen[relationID]; duplicated {
				return ErrBadSnapshot
			}
			seen[relationID] = struct{}{}
			relation, ok := payload.Relations[relationID]
			if !ok || relation.RefereeID != refereeID {
				return ErrBadSnapshot
			}
		}
	}

	for rewardID, reward := range payload.Rewards {
		if reward.ID != rewardID {
			return ErrBadSnapshot
		}
		switch reward.State {
		case RewardPendingMaturity, RewardAvailable, RewardIssued, RewardReversed:
		default:
			return ErrBadSnapshot
		}
		if _, ok := payload.Relations[reward.RelationID]; !ok {
			return ErrBadSnapshot
		}
	}

	for relationID, rewardID := range payload.RelationRewards {
		relation, ok := payload.Relations[relationID]
		if !ok {
			return ErrBadSnapshot
		}
		reward, ok := payload.Rewards[rewardID]
		if !ok || reward.RelationID != relationID {
			return ErrBadSnapshot
		}
		if relation.State != RelationEffective {
			return ErrBadSnapshot
		}
	}

	for relationID, relation := range payload.Relations {
		_, linked := payload.RelationRewards[relationID]
		if relation.State == RelationEffective && !linked {
			return ErrBadSnapshot
		}
	}
	if len(payload.Rewards) != len(payload.RelationRewards) {
		return ErrBadSnapshot
	}

	return nil
}
