package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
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

const errataSnapshotVersion = 1

// excerptKey is the idempotency key that binds one article to one fragment.
type excerptKey struct {
	ArticleID string
	Excerpt   string
}

// articleRecord keeps the revision chain of one article together with the
// monotonic counter that hands out revision numbers.
type articleRecord struct {
	NextNumber int        `json:"next_number"`
	Revisions  []Revision `json:"revisions"`
}

// snapshotFile is the standard-library JSON representation of the ledger.
type snapshotFile struct {
	Version   int                       `json:"version"`
	CaseSeq   int                       `json:"case_seq"`
	Articles  map[string]*articleRecord `json:"articles"`
	CaseOrder []string                  `json:"case_order"`
	Cases     map[string]ErrataCase     `json:"cases"`
}

// ContentErrataCase owns articles, revisions and errata cases.
type ContentErrataCase struct {
	mu           sync.Mutex
	articles     map[string]*articleRecord
	cases        map[string]ErrataCase
	caseOrder    []string
	caseSeq      int
	excerptIndex map[excerptKey]string
}

// NewContentErrataCase creates an empty errata ledger.
func NewContentErrataCase() *ContentErrataCase {
	return &ContentErrataCase{
		articles:     make(map[string]*articleRecord),
		cases:        make(map[string]ErrataCase),
		caseOrder:    make([]string, 0),
		excerptIndex: make(map[excerptKey]string),
	}
}

// initLocked lazily initializes the maps so the zero value is usable too.
// The caller must hold c.mu.
func (c *ContentErrataCase) initLocked() {
	if c.articles == nil {
		c.articles = make(map[string]*articleRecord)
	}
	if c.cases == nil {
		c.cases = make(map[string]ErrataCase)
	}
	if c.caseOrder == nil {
		c.caseOrder = make([]string, 0)
	}
	if c.excerptIndex == nil {
		c.excerptIndex = make(map[excerptKey]string)
	}
}

func isBlankText(value string) bool {
	return strings.TrimSpace(value) == ""
}

func findRevision(art *articleRecord, number int) *Revision {
	for i := range art.Revisions {
		if art.Revisions[i].Number == number {
			return &art.Revisions[i]
		}
	}
	return nil
}

// PublishArticle creates the next published revision of an article.
func (c *ContentErrataCase) PublishArticle(articleID, body string) (Revision, error) {
	if isBlankText(articleID) || isBlankText(body) {
		return Revision{}, ErrInvalidInput
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	art := c.articles[articleID]
	if art == nil {
		art = &articleRecord{NextNumber: 1, Revisions: make([]Revision, 0)}
		c.articles[articleID] = art
	}

	number := art.NextNumber
	art.NextNumber++

	// The previously live revision is superseded by the new publication.
	for i := range art.Revisions {
		if art.Revisions[i].State == RevisionPublished {
			art.Revisions[i].State = RevisionSuperseded
		}
	}

	revision := Revision{
		ArticleID: articleID,
		Number:    number,
		Body:      body,
		State:     RevisionPublished,
	}
	art.Revisions = append(art.Revisions, revision)
	return revision, nil
}

// Report registers an errata report against one published revision.
func (c *ContentErrataCase) Report(articleID string, revision int, excerpt, clientRef string) (ErrataCase, error) {
	if isBlankText(excerpt) {
		return ErrataCase{}, ErrInvalidExcerpt
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	// Idempotent registration: the same article and fragment always maps to
	// the single case ever registered for that key, even across retries
	// carrying a different source ticket.
	if existingID, ok := c.excerptIndex[excerptKey{ArticleID: articleID, Excerpt: excerpt}]; ok {
		return c.cases[existingID], nil
	}

	art := c.articles[articleID]
	target := (*Revision)(nil)
	if art != nil {
		target = findRevision(art, revision)
	}
	if target == nil || target.State != RevisionPublished {
		return ErrataCase{}, ErrRevisionNotPublished
	}

	c.caseSeq++
	caseID := fmt.Sprintf("errata-case-%d", c.caseSeq)
	errataCase := ErrataCase{
		ID:               caseID,
		ArticleID:        articleID,
		OriginalRevision: revision,
		Excerpt:          excerpt,
		State:            CaseStateReported,
		ClientRef:        clientRef,
	}
	c.cases[caseID] = errataCase
	c.caseOrder = append(c.caseOrder, caseID)
	c.excerptIndex[excerptKey{ArticleID: articleID, Excerpt: excerpt}] = caseID
	return errataCase, nil
}

// Verify moves a reported case to verified.
func (c *ContentErrataCase) Verify(caseID string) (ErrataCase, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	errataCase, ok := c.cases[caseID]
	if !ok {
		return ErrataCase{}, ErrCaseNotFound
	}
	if errataCase.State == CaseStateVoided {
		return ErrataCase{}, ErrCaseVoided
	}
	if errataCase.State != CaseStateReported {
		return ErrataCase{}, ErrWrongCaseState
	}

	errataCase.State = CaseStateVerified
	c.cases[caseID] = errataCase
	return errataCase, nil
}

// SubmitCorrection creates a draft correction revision bound to the original
// revision, the reported fragment and the case.
func (c *ContentErrataCase) SubmitCorrection(caseID, body string) (Revision, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	errataCase, ok := c.cases[caseID]
	if !ok {
		return Revision{}, ErrCaseNotFound
	}
	if errataCase.State == CaseStateVoided {
		return Revision{}, ErrCaseVoided
	}
	if errataCase.State == CaseStateFixing {
		return Revision{}, ErrCorrectionPending
	}
	if errataCase.State != CaseStateVerified {
		return Revision{}, ErrWrongCaseState
	}
	if isBlankText(body) {
		return Revision{}, ErrInvalidInput
	}

	art := c.articles[errataCase.ArticleID]
	if art == nil {
		return Revision{}, ErrCaseNotFound
	}

	number := art.NextNumber
	art.NextNumber++

	revision := Revision{
		ArticleID:    errataCase.ArticleID,
		Number:       number,
		Body:         body,
		State:        RevisionDraft,
		Supersedes:   errataCase.OriginalRevision,
		ErrataCaseID: errataCase.ID,
		Excerpt:      errataCase.Excerpt,
	}
	art.Revisions = append(art.Revisions, revision)

	errataCase.State = CaseStateFixing
	errataCase.CorrectionRevision = number
	c.cases[caseID] = errataCase
	return revision, nil
}

// PublishCorrection publishes the pending correction revision, supersedes the
// original revision and moves the case to published.
func (c *ContentErrataCase) PublishCorrection(caseID string) (ErrataCase, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	errataCase, ok := c.cases[caseID]
	if !ok {
		return ErrataCase{}, ErrCaseNotFound
	}
	if errataCase.State == CaseStateVoided {
		return ErrataCase{}, ErrCaseVoided
	}
	if errataCase.State != CaseStateFixing {
		return ErrataCase{}, ErrWrongCaseState
	}

	art := c.articles[errataCase.ArticleID]
	if art == nil {
		return ErrataCase{}, ErrWrongCaseState
	}
	correction := findRevision(art, errataCase.CorrectionRevision)
	original := findRevision(art, errataCase.OriginalRevision)
	if correction == nil || correction.State != RevisionDraft || original == nil {
		return ErrataCase{}, ErrWrongCaseState
	}

	// All validation is finished before any mutation; the three writes happen
	// atomically under the ledger lock in the required order: the new
	// correction revision first, then the old revision, then the case state.
	correction.State = RevisionPublished
	original.State = RevisionSuperseded

	errataCase.State = CaseStatePublished
	c.cases[caseID] = errataCase
	return errataCase, nil
}

// RejectCorrection deletes the pending correction draft and returns the case
// to verified.
func (c *ContentErrataCase) RejectCorrection(caseID string) (ErrataCase, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	errataCase, ok := c.cases[caseID]
	if !ok {
		return ErrataCase{}, ErrCaseNotFound
	}
	if errataCase.State == CaseStateVoided {
		return ErrataCase{}, ErrCaseVoided
	}
	if errataCase.State != CaseStateFixing {
		return ErrataCase{}, ErrWrongCaseState
	}

	if art := c.articles[errataCase.ArticleID]; art != nil {
		kept := make([]Revision, 0, len(art.Revisions))
		for _, revision := range art.Revisions {
			if revision.Number == errataCase.CorrectionRevision &&
				revision.ErrataCaseID == errataCase.ID &&
				revision.State == RevisionDraft {
				continue
			}
			kept = append(kept, revision)
		}
		art.Revisions = kept
	}

	errataCase.State = CaseStateVerified
	errataCase.CorrectionRevision = 0
	c.cases[caseID] = errataCase
	return errataCase, nil
}

// Confirm closes a case after its correction has been published.
func (c *ContentErrataCase) Confirm(caseID string) (ErrataCase, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	errataCase, ok := c.cases[caseID]
	if !ok {
		return ErrataCase{}, ErrCaseNotFound
	}
	if errataCase.State == CaseStateVoided {
		return ErrataCase{}, ErrCaseVoided
	}
	if errataCase.State == CaseStateConfirmed {
		// Repeated confirmation is idempotent and leaves a single record.
		return errataCase, nil
	}
	if errataCase.State != CaseStatePublished {
		return ErrataCase{}, ErrWrongCaseState
	}

	errataCase.State = CaseStateConfirmed
	c.cases[caseID] = errataCase
	return errataCase, nil
}

// Void invalidates an open case. A confirmed case can never be voided and a
// voided case can never be revived.
func (c *ContentErrataCase) Void(caseID string) (ErrataCase, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	errataCase, ok := c.cases[caseID]
	if !ok {
		return ErrataCase{}, ErrCaseNotFound
	}
	switch errataCase.State {
	case CaseStateReported, CaseStateVerified, CaseStateFixing, CaseStatePublished:
		errataCase.State = CaseStateVoided
		c.cases[caseID] = errataCase
		return errataCase, nil
	default:
		// Confirmed (explicitly forbidden) and already voided both fail.
		return ErrataCase{}, ErrWrongCaseState
	}
}

// WithdrawArticle withdraws every published revision of an article and voids
// every open errata case of it. All records are retained.
func (c *ContentErrataCase) WithdrawArticle(articleID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	art := c.articles[articleID]
	if art == nil {
		return ErrArticleNotFound
	}

	for i := range art.Revisions {
		if art.Revisions[i].State == RevisionPublished {
			art.Revisions[i].State = RevisionWithdrawn
		}
	}

	for caseID, errataCase := range c.cases {
		if errataCase.ArticleID != articleID {
			continue
		}
		switch errataCase.State {
		case CaseStateReported, CaseStateVerified, CaseStateFixing, CaseStatePublished:
			errataCase.State = CaseStateVoided
			c.cases[caseID] = errataCase
		}
	}
	return nil
}

// Case returns one case by id.
func (c *ContentErrataCase) Case(caseID string) (ErrataCase, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	errataCase, ok := c.cases[caseID]
	return errataCase, ok
}

// Cases returns all cases of an article in registration order.
func (c *ContentErrataCase) Cases(articleID string) []ErrataCase {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	result := make([]ErrataCase, 0)
	for _, caseID := range c.caseOrder {
		errataCase := c.cases[caseID]
		if errataCase.ArticleID == articleID {
			result = append(result, errataCase)
		}
	}
	return result
}

// RevisionChain returns all revisions of an article ordered by revision number.
func (c *ContentErrataCase) RevisionChain(articleID string) []Revision {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	art := c.articles[articleID]
	if art == nil || len(art.Revisions) == 0 {
		return []Revision{}
	}

	chain := make([]Revision, len(art.Revisions))
	copy(chain, art.Revisions)
	sort.SliceStable(chain, func(i, j int) bool {
		return chain[i].Number < chain[j].Number
	})
	return chain
}

// Snapshot serializes all cases and revision chains with the standard library.
func (c *ContentErrataCase) Snapshot() ([]byte, error) {
	c.mu.Lock()
	snapshot := snapshotFile{
		Version:   errataSnapshotVersion,
		CaseSeq:   c.caseSeq,
		Articles:  make(map[string]*articleRecord, len(c.articles)),
		CaseOrder: make([]string, 0, len(c.caseOrder)),
		Cases:     make(map[string]ErrataCase, len(c.cases)),
	}
	for _, caseID := range c.caseOrder {
		snapshot.CaseOrder = append(snapshot.CaseOrder, caseID)
	}
	for caseID, errataCase := range c.cases {
		snapshot.Cases[caseID] = errataCase
	}
	for articleID, art := range c.articles {
		revisions := append([]Revision(nil), art.Revisions...)
		snapshot.Articles[articleID] = &articleRecord{
			NextNumber: art.NextNumber,
			Revisions:  revisions,
		}
	}
	c.mu.Unlock()

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSnapshotCorrupt, err)
	}
	return data, nil
}

// Restore replaces the in-memory state from a snapshot produced by Snapshot.
func (c *ContentErrataCase) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrSnapshotCorrupt
	}

	snapshot := snapshotFile{}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrSnapshotCorrupt, err)
	}
	if err := validateSnapshot(&snapshot); err != nil {
		return err
	}

	excerptIndex := make(map[excerptKey]string, len(snapshot.Cases))
	for caseID, errataCase := range snapshot.Cases {
		excerptIndex[excerptKey{ArticleID: errataCase.ArticleID, Excerpt: errataCase.Excerpt}] = caseID
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.articles = snapshot.Articles
	c.cases = snapshot.Cases
	c.caseOrder = snapshot.CaseOrder
	c.caseSeq = snapshot.CaseSeq
	c.excerptIndex = excerptIndex
	return nil
}

// validateSnapshot checks structural integrity so a truncated, tampered or
// foreign payload is reported as ErrSnapshotCorrupt before state is replaced.
func validateSnapshot(snapshot *snapshotFile) error {
	if snapshot.Version != errataSnapshotVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrSnapshotCorrupt, snapshot.Version)
	}
	if snapshot.Articles == nil || snapshot.Cases == nil {
		return fmt.Errorf("%w: missing ledger sections", ErrSnapshotCorrupt)
	}

	ordered := make(map[string]bool, len(snapshot.CaseOrder))
	for _, caseID := range snapshot.CaseOrder {
		if caseID == "" || ordered[caseID] {
			return fmt.Errorf("%w: invalid case order", ErrSnapshotCorrupt)
		}
		ordered[caseID] = true
		if _, ok := snapshot.Cases[caseID]; !ok {
			return fmt.Errorf("%w: ordered case %q missing", ErrSnapshotCorrupt, caseID)
		}
	}
	if len(ordered) != len(snapshot.Cases) {
		return fmt.Errorf("%w: case order does not match cases", ErrSnapshotCorrupt)
	}

	validCaseState := map[CaseState]bool{
		CaseStateReported:  true,
		CaseStateVerified:  true,
		CaseStateFixing:    true,
		CaseStatePublished: true,
		CaseStateConfirmed: true,
		CaseStateVoided:    true,
	}
	validRevisionState := map[RevisionState]bool{
		RevisionDraft:      true,
		RevisionPublished:  true,
		RevisionSuperseded: true,
		RevisionWithdrawn:  true,
	}

	for caseID, errataCase := range snapshot.Cases {
		if caseID == "" || errataCase.ID != caseID {
			return fmt.Errorf("%w: case id mismatch", ErrSnapshotCorrupt)
		}
		if !validCaseState[errataCase.State] {
			return fmt.Errorf("%w: unknown case state %q", ErrSnapshotCorrupt, errataCase.State)
		}
		if errataCase.ArticleID == "" {
			return fmt.Errorf("%w: case %q without article", ErrSnapshotCorrupt, caseID)
		}
		art, ok := snapshot.Articles[errataCase.ArticleID]
		if !ok || art == nil {
			return fmt.Errorf("%w: case %q references missing article", ErrSnapshotCorrupt, caseID)
		}
		if findRevision(art, errataCase.OriginalRevision) == nil {
			return fmt.Errorf("%w: case %q references missing original revision", ErrSnapshotCorrupt, caseID)
		}
		if errataCase.CorrectionRevision != 0 && findRevision(art, errataCase.CorrectionRevision) == nil {
			return fmt.Errorf("%w: case %q references missing correction revision", ErrSnapshotCorrupt, caseID)
		}
	}

	for articleID, art := range snapshot.Articles {
		if articleID == "" || art == nil {
			return fmt.Errorf("%w: invalid article record", ErrSnapshotCorrupt)
		}
		if art.NextNumber <= 0 {
			return fmt.Errorf("%w: article %q has bad counter", ErrSnapshotCorrupt, articleID)
		}
		numbers := make(map[int]bool, len(art.Revisions))
		for _, revision := range art.Revisions {
			if revision.ArticleID != articleID {
				return fmt.Errorf("%w: revision belongs to another article", ErrSnapshotCorrupt)
			}
			if revision.Number <= 0 || numbers[revision.Number] {
				return fmt.Errorf("%w: duplicate or invalid revision number", ErrSnapshotCorrupt)
			}
			numbers[revision.Number] = true
			if !validRevisionState[revision.State] {
				return fmt.Errorf("%w: unknown revision state %q", ErrSnapshotCorrupt, revision.State)
			}
		}
	}
	return nil
}
