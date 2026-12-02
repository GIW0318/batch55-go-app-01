package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidInput         = errors.New("invalid input")
	ErrArticleNotFound      = errors.New("article not found")
	ErrRevisionNotPublished = errors.New("revision not published")
	ErrCaseNotFound         = errors.New("errata case not found")
	ErrWrongCaseState       = errors.New("errata case in wrong state")
	ErrCaseVoided           = errors.New("errata case voided")
	ErrInvalidExcerpt       = errors.New("invalid excerpt")
	ErrCorrectionPending    = errors.New("correction already submitted")
	ErrSnapshotCorrupt      = errors.New("snapshot corrupt")
)

// CaseState enumerates the lifecycle of an errata case.
type CaseState string

const (
	CaseStateReported  CaseState = "reported"
	CaseStateVerified  CaseState = "verified"
	CaseStateFixing    CaseState = "fixing"
	CaseStatePublished CaseState = "published"
	CaseStateConfirmed CaseState = "confirmed"
	CaseStateVoided    CaseState = "voided"
)

// RevisionState enumerates the lifecycle of an article revision.
type RevisionState string

const (
	RevisionDraft      RevisionState = "draft"
	RevisionPublished  RevisionState = "published"
	RevisionSuperseded RevisionState = "superseded"
	RevisionWithdrawn  RevisionState = "withdrawn"
)

// Revision is one immutable article revision.
type Revision struct {
	ArticleID    string
	Number       int
	Body         string
	State        RevisionState
	Supersedes   int
	ErrataCaseID string
	Excerpt      string
}

// ErrataCase binds a reported fragment to a published revision and its fix.
type ErrataCase struct {
	ID                 string
	ArticleID          string
	OriginalRevision   int
	Excerpt            string
	State              CaseState
	CorrectionRevision int
	ClientRef          string
}

// ContentErrataCase owns articles, revisions and errata cases.
type ContentErrataCase struct {
}

// NewContentErrataCase creates an empty errata ledger.
func NewContentErrataCase() *ContentErrataCase {
	return &ContentErrataCase{}
}

// PublishArticle creates the next published revision of an article.
func (c *ContentErrataCase) PublishArticle(articleID, body string) (Revision, error) {
	return Revision{}, errNotImplemented
}

// Report registers an errata report against one published revision.
func (c *ContentErrataCase) Report(articleID string, revision int, excerpt, clientRef string) (ErrataCase, error) {
	return ErrataCase{}, errNotImplemented
}

// Verify moves a reported case to verified.
func (c *ContentErrataCase) Verify(caseID string) (ErrataCase, error) {
	return ErrataCase{}, errNotImplemented
}

// SubmitCorrection creates a draft correction revision bound to the original revision.
func (c *ContentErrataCase) SubmitCorrection(caseID, body string) (Revision, error) {
	return Revision{}, errNotImplemented
}

// PublishCorrection publishes the pending correction revision.
func (c *ContentErrataCase) PublishCorrection(caseID string) (ErrataCase, error) {
	return ErrataCase{}, errNotImplemented
}

// RejectCorrection withdraws a pending correction draft and returns the case to verified.
func (c *ContentErrataCase) RejectCorrection(caseID string) (ErrataCase, error) {
	return ErrataCase{}, errNotImplemented
}

// Confirm closes a case after its correction has been published.
func (c *ContentErrataCase) Confirm(caseID string) (ErrataCase, error) {
	return ErrataCase{}, errNotImplemented
}

// Void invalidates an open case.
func (c *ContentErrataCase) Void(caseID string) (ErrataCase, error) {
	return ErrataCase{}, errNotImplemented
}

// WithdrawArticle withdraws all published revisions and voids open errata cases.
func (c *ContentErrataCase) WithdrawArticle(articleID string) error {
	return errNotImplemented
}

// Case returns one case by id.
func (c *ContentErrataCase) Case(caseID string) (ErrataCase, bool) {
	return ErrataCase{}, false
}

// Cases returns all cases of an article in registration order.
func (c *ContentErrataCase) Cases(articleID string) []ErrataCase {
	return nil
}

// RevisionChain returns all revisions of an article ordered by revision number.
func (c *ContentErrataCase) RevisionChain(articleID string) []Revision {
	return nil
}

// Snapshot serializes all cases and revision chains.
func (c *ContentErrataCase) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the in-memory state from a snapshot.
func (c *ContentErrataCase) Restore(data []byte) error {
	return errNotImplemented
}
