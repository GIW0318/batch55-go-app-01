package task

import "errors"

// Metadata is the bibliographic payload carried by a deposit.
type Metadata struct {
	Title         string
	Creator       string
	PublishedYear int
}

// Reservation is the outcome of reserving a permanent identifier.
type Reservation struct {
	Identifier string
	State      string
}

// DepositReceipt describes one deposit or correction submission.
type DepositReceipt struct {
	DepositKey string
	Identifier string
	Status     string
	Kind       string
	References string
	Sequence   int
}

// HistoryEntry is one append-only registration history row.
type HistoryEntry struct {
	Sequence   int
	Kind       string
	DepositKey string
	Identifier string
	Status     string
}

// Identifier lifecycle states.
const (
	IdentifierReserved   = "reserved"
	IdentifierRegistered = "registered"
	IdentifierWithdrawn  = "withdrawn"
)

// Deposit lifecycle states.
const (
	DepositSubmitted = "submitted"
	DepositAccepted  = "accepted"
	DepositFailed    = "failed"
)

// Deposit kinds.
const (
	DepositKindBase       = "deposit"
	DepositKindCorrection = "correction"
)

// HistoryKindReserve marks the reservation event in the registration history.
const HistoryKindReserve = "reserve"

var (
	errNotImplemented = errors.New("not implemented")

	ErrIdentifierTaken             = errors.New("identifier already taken")
	ErrIdentifierNotFound          = errors.New("identifier not found")
	ErrIdentifierWithdrawn         = errors.New("identifier withdrawn")
	ErrIdentifierAlreadyRegistered = errors.New("identifier already registered")
	ErrDepositNotFound             = errors.New("deposit not found")
	ErrDepositState                = errors.New("deposit state does not allow operation")
	ErrDepositKeyReused            = errors.New("deposit key reused with different payload")
	ErrCorrectionBaseInvalid       = errors.New("correction base deposit is not accepted for this identifier")
	ErrInvalidArgument             = errors.New("invalid argument")
)

// ContentIdentifierDeposit owns permanent identifiers and their deposit history.
type ContentIdentifierDeposit struct{}

// NewContentIdentifierDeposit creates an empty registration ledger.
func NewContentIdentifierDeposit() *ContentIdentifierDeposit {
	return &ContentIdentifierDeposit{}
}

// Reserve occupies a permanent identifier without declaring it registered.
func (d *ContentIdentifierDeposit) Reserve(id string) (Reservation, error) {
	return Reservation{}, errNotImplemented
}

// IdentifierState reports the current state of an identifier.
func (d *ContentIdentifierDeposit) IdentifierState(id string) (string, error) {
	return "", errNotImplemented
}

// PubliclyAvailable reports whether the identifier may be announced externally.
func (d *ContentIdentifierDeposit) PubliclyAvailable(id string) bool {
	return false
}

// SubmitDeposit records a metadata deposit awaiting review.
func (d *ContentIdentifierDeposit) SubmitDeposit(depositKey, id string, meta Metadata) (DepositReceipt, error) {
	return DepositReceipt{}, errNotImplemented
}

// AcceptDeposit accepts a submitted deposit and registers the identifier.
func (d *ContentIdentifierDeposit) AcceptDeposit(depositKey string) (DepositReceipt, error) {
	return DepositReceipt{}, errNotImplemented
}

// FailDeposit marks a submitted deposit as failed.
func (d *ContentIdentifierDeposit) FailDeposit(depositKey, reason string) (DepositReceipt, error) {
	return DepositReceipt{}, errNotImplemented
}

// SubmitCorrection submits a new deposit that references an accepted base deposit.
func (d *ContentIdentifierDeposit) SubmitCorrection(id, depositKey, originalKey string, meta Metadata) (DepositReceipt, error) {
	return DepositReceipt{}, errNotImplemented
}

// Withdraw moves an identifier to its terminal withdrawn state.
func (d *ContentIdentifierDeposit) Withdraw(id string) (Reservation, error) {
	return Reservation{}, errNotImplemented
}

// History returns the append-only registration history for an identifier.
func (d *ContentIdentifierDeposit) History(id string) ([]HistoryEntry, error) {
	return nil, errNotImplemented
}

// MetadataSnapshot returns the current accepted metadata snapshot.
func (d *ContentIdentifierDeposit) MetadataSnapshot(id string) (Metadata, bool) {
	return Metadata{}, false
}

// DepositSnapshot returns the metadata snapshot accepted for one deposit key.
func (d *ContentIdentifierDeposit) DepositSnapshot(depositKey string) (Metadata, bool) {
	return Metadata{}, false
}

// Snapshot exports the ledger for restart recovery.
func (d *ContentIdentifierDeposit) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore rebuilds the ledger from an exported snapshot.
func (d *ContentIdentifierDeposit) Restore(data []byte) error {
	return errNotImplemented
}
