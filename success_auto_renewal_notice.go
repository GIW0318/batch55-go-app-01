package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrInvalidContract   = errors.New("invalid renewal contract")
	ErrContractExists    = errors.New("renewal contract already registered")
	ErrContractNotFound  = errors.New("renewal contract not found")
	ErrInvalidTimeZone   = errors.New("invalid contract time zone")
	ErrInvalidCycle      = errors.New("invalid renewal cycle")
	ErrNoticeExists      = errors.New("renewal notice already scheduled for this contract and cycle")
	ErrNoticeNotFound    = errors.New("renewal notice not found")
	ErrNoticeNotSent     = errors.New("renewal notice has not been sent")
	ErrNoticeAlreadySent = errors.New("renewal notice already sent")
	ErrNoticeState       = errors.New("renewal notice is in an unexpected state")
	ErrOptOutNotFound    = errors.New("opt-out request not found")
	ErrOptOutNotDeferred = errors.New("opt-out request is not deferred to the next cycle")
	ErrWindowOpen        = errors.New("opt-out window is still open")
	ErrResultNotFound    = errors.New("renewal result not found")
	ErrNotRenewed        = errors.New("renewal has not been executed")
	ErrBadSnapshot       = errors.New("malformed renewal snapshot")
)

// Renewal notice states.
const (
	NoticeStatePending  = "pending"
	NoticeStateSent     = "sent"
	NoticeStateRenewed  = "renewed"
	NoticeStateOptedOut = "opted_out"
)

// Opt-out request states.
const (
	OptOutStateEffective = "effective"
	OptOutStateDeferred  = "deferred"
)

// Renewal outcomes.
const (
	OutcomeRenewed  = "renewed"
	OutcomeOptedOut = "opted_out"
)

// ReasonPriceUndisclosed marks a renewal billed at the old price because the
// new price was never disclosed in the notice.
const ReasonPriceUndisclosed = "price_undisclosed"

// RenewalContract is one auto-renewing contract.
type RenewalContract struct {
	ID                string
	CustomerID        string
	TimeZone          string
	CurrentPriceCents int64
	RenewalAt         time.Time
}

// RenewalNotice is the single renewal notice of one contract and cycle.
type RenewalNotice struct {
	ID               string
	ContractID       string
	Cycle            string
	OldPriceCents    int64
	NewPriceCents    int64
	ListedPriceCents int64
	PriceDisclosed   bool
	IssuedAt         time.Time
	OptOutDeadline   time.Time
	SentAt           time.Time
	WindowOpen       bool
	State            string
}

// OptOutRequest is one opt-out submission of a contract and cycle.
type OptOutRequest struct {
	ID          string
	ContractID  string
	Cycle       string
	SubmittedAt time.Time
	State       string
	TargetCycle string
}

// RenewalResult is the renewal or opt-out outcome of one contract and cycle.
type RenewalResult struct {
	ContractID       string
	Cycle            string
	Outcome          string
	BilledPriceCents int64
	NextCycleRenewal bool
}

// PriceExplanation explains the billed price of one renewal result.
type PriceExplanation struct {
	ContractID       string
	Cycle            string
	BilledPriceCents int64
	ListedPriceCents int64
	Disclosed        bool
	Reason           string
}

// SuccessAutoRenewalNotice owns renewal notices, opt-out requests and renewal
// outcomes.
type SuccessAutoRenewalNotice struct {
	mu          sync.Mutex
	contracts   map[string]*RenewalContract
	notices     map[string]*RenewalNotice
	optouts     map[string]*OptOutRequest
	optoutOrder []string
	results     map[string]*RenewalResult
	seq         int
}

// NewSuccessAutoRenewalNotice builds an empty auto-renewal module.
func NewSuccessAutoRenewalNotice() *SuccessAutoRenewalNotice {
	return &SuccessAutoRenewalNotice{
		contracts: make(map[string]*RenewalContract),
		notices:   make(map[string]*RenewalNotice),
		optouts:   make(map[string]*OptOutRequest),
		results:   make(map[string]*RenewalResult),
	}
}

// AddContract registers one auto-renewing contract.
func (m *SuccessAutoRenewalNotice) AddContract(c RenewalContract) error {
	if c.ID == "" || c.CustomerID == "" || c.CurrentPriceCents < 0 || c.RenewalAt.IsZero() {
		return ErrInvalidContract
	}
	if _, err := time.LoadLocation(c.TimeZone); err != nil {
		return ErrInvalidTimeZone
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.contracts[c.ID]; ok {
		return ErrContractExists
	}
	registered := c
	m.contracts[c.ID] = &registered
	return nil
}

// Contract returns one registered contract.
func (m *SuccessAutoRenewalNotice) Contract(contractID string) (RenewalContract, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	contract, ok := m.contracts[contractID]
	if !ok {
		return RenewalContract{}, false
	}
	return *contract, true
}

// ReviseContract changes the price that the next unscheduled cycle will use.
func (m *SuccessAutoRenewalNotice) ReviseContract(contractID string, newPriceCents int64, at time.Time) error {
	if newPriceCents < 0 {
		return ErrInvalidContract
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	contract, ok := m.contracts[contractID]
	if !ok {
		return ErrContractNotFound
	}
	contract.CurrentPriceCents = newPriceCents
	return nil
}

// TransferContract moves one contract to another customer without moving its
// renewal notices.
func (m *SuccessAutoRenewalNotice) TransferContract(contractID, newCustomerID string) error {
	if newCustomerID == "" {
		return ErrInvalidContract
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	contract, ok := m.contracts[contractID]
	if !ok {
		return ErrContractNotFound
	}
	contract.CustomerID = newCustomerID
	return nil
}

func (m *SuccessAutoRenewalNotice) nextID(prefix string) string {
	m.seq++
	return fmt.Sprintf("%s-%d", prefix, m.seq)
}

func cycleKey(contractID, cycle string) string {
	return contractID + "/" + cycle
}

// contractBoundaryAt walks the local calendar of the contract time zone
// backwards from the renewal instant, so the result keeps one fixed absolute
// moment regardless of where it is observed.
func contractBoundaryAt(renewalAt time.Time, location *time.Location, days int) time.Time {
	local := renewalAt.In(location)
	boundary := local.AddDate(0, 0, -days)
	return boundary.UTC()
}

func nextCycle(cycle string) string {
	year, month, err := parseCycle(cycle)
	if err != nil {
		return cycle
	}
	if month == 12 {
		year++
		month = 1
	} else {
		month++
	}
	return fmt.Sprintf("%04d-%02d", year, month)
}

func parseCycle(cycle string) (year, month int, err error) {
	if _, err = fmt.Sscanf(cycle, "%04d-%02d", &year, &month); err != nil {
		return 0, 0, ErrInvalidCycle
	}
	if month < 1 || month > 12 {
		return 0, 0, ErrInvalidCycle
	}
	return year, month, nil
}

// ScheduleNotice creates the single renewal notice of one contract and cycle.
func (m *SuccessAutoRenewalNotice) ScheduleNotice(contractID, cycle string, newPriceCents int64, disclose bool, at time.Time) (RenewalNotice, error) {
	if _, _, err := parseCycle(cycle); err != nil {
		return RenewalNotice{}, err
	}
	if newPriceCents < 0 {
		return RenewalNotice{}, ErrInvalidContract
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	contract, ok := m.contracts[contractID]
	if !ok {
		return RenewalNotice{}, ErrContractNotFound
	}
	key := cycleKey(contractID, cycle)
	if existing, ok := m.notices[key]; ok {
		return *existing, ErrNoticeExists
	}

	location, err := time.LoadLocation(contract.TimeZone)
	if err != nil {
		return RenewalNotice{}, ErrInvalidTimeZone
	}
	issuedAt := contractBoundaryAt(contract.RenewalAt, location, 60)
	deadline := contractBoundaryAt(contract.RenewalAt, location, 30)

	oldPrice := contract.CurrentPriceCents
	listedPrice := newPriceCents
	disclosed := disclose
	if newPriceCents > oldPrice {
		if !disclose {
			listedPrice = oldPrice
			disclosed = false
		}
	} else {
		// Price decreases and unchanged prices need no separate disclosure.
		disclosed = true
	}

	notice := &RenewalNotice{
		ID:               m.nextID("notice"),
		ContractID:       contractID,
		Cycle:            cycle,
		OldPriceCents:    oldPrice,
		NewPriceCents:    newPriceCents,
		ListedPriceCents: listedPrice,
		PriceDisclosed:   disclosed,
		IssuedAt:         issuedAt,
		OptOutDeadline:   deadline,
		State:            NoticeStatePending,
	}
	m.notices[key] = notice
	return *notice, nil
}

// SendNotice sends the notice and opens the opt-out window.
func (m *SuccessAutoRenewalNotice) SendNotice(contractID, cycle string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	notice, ok := m.notices[cycleKey(contractID, cycle)]
	if !ok {
		return ErrNoticeNotFound
	}
	if notice.State == NoticeStateSent || notice.State == NoticeStateRenewed || notice.State == NoticeStateOptedOut {
		return ErrNoticeAlreadySent
	}
	if notice.State != NoticeStatePending {
		return ErrNoticeState
	}
	notice.SentAt = at
	notice.WindowOpen = true
	notice.State = NoticeStateSent
	return nil
}

// SubmitOptOut records the opt-out request of one contract and cycle.
func (m *SuccessAutoRenewalNotice) SubmitOptOut(contractID, cycle string, at time.Time) (OptOutRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := cycleKey(contractID, cycle)
	notice, ok := m.notices[key]
	if !ok {
		return OptOutRequest{}, ErrNoticeNotFound
	}
	if notice.State == NoticeStatePending || !notice.WindowOpen {
		return OptOutRequest{}, ErrNoticeNotSent
	}
	if existing, ok := m.optouts[key]; ok {
		return *existing, nil
	}

	request := &OptOutRequest{
		ID:          m.nextID("optout"),
		ContractID:  contractID,
		Cycle:       cycle,
		SubmittedAt: at,
	}
	if at.Before(notice.OptOutDeadline) {
		request.State = OptOutStateEffective
	} else {
		request.State = OptOutStateDeferred
		request.TargetCycle = nextCycle(cycle)
	}
	m.optouts[key] = request
	m.optoutOrder = append(m.optoutOrder, key)
	return *request, nil
}

// DeferOptOut returns the next-cycle deferral of one late opt-out request.
func (m *SuccessAutoRenewalNotice) DeferOptOut(contractID, cycle string) (OptOutRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	request, ok := m.optouts[cycleKey(contractID, cycle)]
	if !ok {
		return OptOutRequest{}, ErrOptOutNotFound
	}
	if request.State != OptOutStateDeferred {
		return OptOutRequest{}, ErrOptOutNotDeferred
	}
	return *request, nil
}

// Renew executes the renewal of one contract and cycle.
func (m *SuccessAutoRenewalNotice) Renew(contractID, cycle string, at time.Time) (RenewalResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := cycleKey(contractID, cycle)
	notice, ok := m.notices[key]
	if !ok {
		return RenewalResult{}, ErrNoticeNotFound
	}
	if existing, ok := m.results[key]; ok {
		return *existing, nil
	}
	if notice.State == NoticeStatePending || !notice.WindowOpen {
		return RenewalResult{}, ErrNoticeNotSent
	}
	if at.Before(notice.OptOutDeadline) {
		return RenewalResult{}, ErrWindowOpen
	}

	result := &RenewalResult{ContractID: contractID, Cycle: cycle}
	if request, optedOut := m.optouts[key]; optedOut && request.State == OptOutStateEffective {
		result.Outcome = OutcomeOptedOut
		result.BilledPriceCents = 0
		result.NextCycleRenewal = true
		notice.State = NoticeStateOptedOut
	} else {
		result.Outcome = OutcomeRenewed
		result.BilledPriceCents = notice.ListedPriceCents
		if request, optedOut := m.optouts[key]; optedOut && request.State == OptOutStateDeferred {
			result.NextCycleRenewal = false
		} else {
			result.NextCycleRenewal = true
		}
		notice.State = NoticeStateRenewed
	}
	m.results[key] = result
	return *result, nil
}

// ExplainPrice returns the billed and listed prices of one renewal result.
func (m *SuccessAutoRenewalNotice) ExplainPrice(contractID, cycle string) (PriceExplanation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := cycleKey(contractID, cycle)
	result, ok := m.results[key]
	if !ok {
		return PriceExplanation{}, ErrNotRenewed
	}
	notice := m.notices[key]
	explanation := PriceExplanation{
		ContractID:       contractID,
		Cycle:            cycle,
		BilledPriceCents: result.BilledPriceCents,
		ListedPriceCents: notice.ListedPriceCents,
		Disclosed:        notice.PriceDisclosed,
	}
	if notice.NewPriceCents > notice.OldPriceCents && !notice.PriceDisclosed {
		explanation.Reason = ReasonPriceUndisclosed
	}
	return explanation, nil
}

// Result returns the current outcome or notice state of one contract and cycle.
func (m *SuccessAutoRenewalNotice) Result(contractID, cycle string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := cycleKey(contractID, cycle)
	if result, ok := m.results[key]; ok {
		return result.Outcome, nil
	}
	notice, ok := m.notices[key]
	if !ok {
		return "", ErrResultNotFound
	}
	return notice.State, nil
}

// Notice returns the renewal notice of one contract and cycle.
func (m *SuccessAutoRenewalNotice) Notice(contractID, cycle string) (RenewalNotice, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	notice, ok := m.notices[cycleKey(contractID, cycle)]
	if !ok {
		return RenewalNotice{}, false
	}
	return *notice, true
}

// OptOut returns the opt-out request of one contract and cycle.
func (m *SuccessAutoRenewalNotice) OptOut(contractID, cycle string) (OptOutRequest, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	request, ok := m.optouts[cycleKey(contractID, cycle)]
	if !ok {
		return OptOutRequest{}, false
	}
	return *request, true
}

// OptOuts returns all opt-out requests in registration order.
func (m *SuccessAutoRenewalNotice) OptOuts() []OptOutRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	requests := make([]OptOutRequest, 0, len(m.optoutOrder))
	for _, key := range m.optoutOrder {
		if request, ok := m.optouts[key]; ok {
			requests = append(requests, *request)
		}
	}
	return requests
}

type renewalSnapshot struct {
	Version     int               `json:"version"`
	Seq         int               `json:"seq"`
	Contracts   []RenewalContract `json:"contracts"`
	Notices     []RenewalNotice   `json:"notices"`
	OptOuts     []OptOutRequest   `json:"opt_outs"`
	OptOutOrder []string          `json:"opt_out_order"`
	Results     []RenewalResult   `json:"results"`
}

// Snapshot serialises contracts, notices, opt-outs and renewal results.
func (m *SuccessAutoRenewalNotice) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snapshot := renewalSnapshot{
		Version:     1,
		Seq:         m.seq,
		OptOutOrder: append([]string(nil), m.optoutOrder...),
	}
	for _, contract := range m.contracts {
		snapshot.Contracts = append(snapshot.Contracts, *contract)
	}
	for _, notice := range m.notices {
		snapshot.Notices = append(snapshot.Notices, *notice)
	}
	for _, request := range m.optouts {
		snapshot.OptOuts = append(snapshot.OptOuts, *request)
	}
	for _, result := range m.results {
		snapshot.Results = append(snapshot.Results, *result)
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the module content with a snapshot payload.
func (m *SuccessAutoRenewalNotice) Restore(data []byte) error {
	var snapshot renewalSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}

	contracts := make(map[string]*RenewalContract, len(snapshot.Contracts))
	for _, contract := range snapshot.Contracts {
		if contract.ID == "" || contract.RenewalAt.IsZero() {
			return ErrBadSnapshot
		}
		registered := contract
		contracts[contract.ID] = &registered
	}
	notices := make(map[string]*RenewalNotice, len(snapshot.Notices))
	for _, notice := range snapshot.Notices {
		if notice.ContractID == "" || notice.Cycle == "" {
			return ErrBadSnapshot
		}
		stored := notice
		notices[cycleKey(notice.ContractID, notice.Cycle)] = &stored
	}
	optouts := make(map[string]*OptOutRequest, len(snapshot.OptOuts))
	for _, request := range snapshot.OptOuts {
		if request.ContractID == "" || request.Cycle == "" {
			return ErrBadSnapshot
		}
		stored := request
		optouts[cycleKey(request.ContractID, request.Cycle)] = &stored
	}
	results := make(map[string]*RenewalResult, len(snapshot.Results))
	for _, result := range snapshot.Results {
		if result.ContractID == "" || result.Cycle == "" {
			return ErrBadSnapshot
		}
		stored := result
		results[cycleKey(result.ContractID, result.Cycle)] = &stored
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.contracts = contracts
	m.notices = notices
	m.optouts = optouts
	m.results = results
	m.optoutOrder = append([]string(nil), snapshot.OptOutOrder...)
	m.seq = snapshot.Seq
	return nil
}
