package task

import "errors"

// errNotImplemented marks behaviour that this delivery does not provide yet.
var errNotImplemented = errors.New("glossary linker: not implemented")

var (
	ErrTermNotFound    = errors.New("glossary linker: term not found")
	ErrAliasConflict   = errors.New("glossary linker: alias already bound")
	ErrInvalidTerm     = errors.New("glossary linker: invalid term")
	ErrTermNotActive   = errors.New("glossary linker: term is not active")
	ErrVersionMismatch = errors.New("glossary linker: version mismatch")
	ErrInvalidInput    = errors.New("glossary linker: invalid input")
)

// TermStatus is the lifecycle state of one glossary term version.
type TermStatus string

const (
	TermDraft      TermStatus = "draft"
	TermActive     TermStatus = "active"
	TermSuperseded TermStatus = "superseded"
	TermDisabled   TermStatus = "disabled"
)

// LinkStatus is the rendering state of one link record.
type LinkStatus string

const (
	LinkCandidate  LinkStatus = "candidate"
	LinkRendered   LinkStatus = "rendered"
	LinkSuppressed LinkStatus = "suppressed"
)

// TermEntry is one version of a glossary term.
type TermEntry struct {
	ID      string
	Name    string
	Version int
	Status  TermStatus
	Aliases []string
}

// LinkRecord is one link candidate or rendered link for a content revision.
type LinkRecord struct {
	ContentID   string
	Revision    int
	TermID      string
	TermVersion int
	Start       int
	End         int
	Matched     string
	Status      LinkStatus
}

// RenderResult carries one rendered content revision and its link records.
type RenderResult struct {
	ContentID string
	Revision  int
	Text      string
	Links     []LinkRecord
}

// ContentGlossaryLinker owns glossary terms, aliases and rendered link records.
type ContentGlossaryLinker struct {
}

// NewContentGlossaryLinker creates an empty glossary linker.
func NewContentGlossaryLinker() *ContentGlossaryLinker {
	return &ContentGlossaryLinker{}
}

// RegisterTerm registers a new draft term version.
func (l *ContentGlossaryLinker) RegisterTerm(id, name string) (*TermEntry, error) {
	return nil, errNotImplemented
}

// PublishTerm activates a draft term version.
func (l *ContentGlossaryLinker) PublishTerm(id string, version int) (*TermEntry, error) {
	return nil, errNotImplemented
}

// RenameTerm creates a new version under a new name and keeps the old name as alias.
func (l *ContentGlossaryLinker) RenameTerm(id, newName string) (*TermEntry, error) {
	return nil, errNotImplemented
}

// AddAlias binds a globally unique alias to one term.
func (l *ContentGlossaryLinker) AddAlias(termID, alias string) error {
	return errNotImplemented
}

// DisableTerm disables a term so its existing links are suppressed on the next render.
func (l *ContentGlossaryLinker) DisableTerm(termID string) error {
	return errNotImplemented
}

// Render builds link records for one content revision.
func (l *ContentGlossaryLinker) Render(contentID string, revision int, text string) (*RenderResult, error) {
	return nil, errNotImplemented
}

// ResolveAlias resolves an alias or a current term name to the active term.
func (l *ContentGlossaryLinker) ResolveAlias(alias string) (*TermEntry, error) {
	return nil, errNotImplemented
}

// Links returns the stored link records for one content revision.
func (l *ContentGlossaryLinker) Links(contentID string, revision int) []LinkRecord {
	return nil
}

// Terms lists every registered term version.
func (l *ContentGlossaryLinker) Terms() []TermEntry {
	return nil
}

// Snapshot exports the complete glossary and link book.
func (l *ContentGlossaryLinker) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the glossary and link book from a snapshot.
func (l *ContentGlossaryLinker) Restore(data []byte) error {
	return errNotImplemented
}
