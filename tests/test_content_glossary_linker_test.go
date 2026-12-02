package task

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	impl "gsb/batch55-go-app-content-10"
)

func publishGlossaryTerm(t *testing.T, l *impl.ContentGlossaryLinker, id, name string) *impl.TermEntry {
	t.Helper()
	if _, err := l.RegisterTerm(id, name); err != nil {
		t.Fatalf("RegisterTerm(%q, %q): %v", id, name, err)
	}
	term, err := l.PublishTerm(id, 1)
	if err != nil {
		t.Fatalf("PublishTerm(%q, 1): %v", id, err)
	}
	return term
}

func TestRegisterTermStartsDraft(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	term, err := l.RegisterTerm("term-gateway", "网关")
	if err != nil {
		t.Fatalf("RegisterTerm: %v", err)
	}
	if term.ID != "term-gateway" || term.Name != "网关" {
		t.Fatalf("term = %+v", term)
	}
	if term.Version != 1 {
		t.Fatalf("version = %d, want 1", term.Version)
	}
	if term.Status != impl.TermDraft {
		t.Fatalf("status = %q, want %q", term.Status, impl.TermDraft)
	}
	terms := l.Terms()
	if len(terms) != 1 || terms[0].ID != "term-gateway" {
		t.Fatalf("Terms = %+v", terms)
	}
}

func TestPublishTermActivates(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	term := publishGlossaryTerm(t, l, "term-gateway", "网关")
	if term.Status != impl.TermActive {
		t.Fatalf("status = %q, want %q", term.Status, impl.TermActive)
	}
	if term.Version != 1 {
		t.Fatalf("version = %d, want 1", term.Version)
	}
	if _, err := l.PublishTerm("term-gateway", 2); !errors.Is(err, impl.ErrVersionMismatch) {
		t.Fatalf("PublishTerm wrong version error = %v, want ErrVersionMismatch", err)
	}
}

func TestAddAliasResolvesToActiveTerm(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-gateway", "网关")
	if err := l.AddAlias("term-gateway", "接入网关"); err != nil {
		t.Fatalf("AddAlias: %v", err)
	}
	term, err := l.ResolveAlias("接入网关")
	if err != nil {
		t.Fatalf("ResolveAlias: %v", err)
	}
	if term.ID != "term-gateway" || term.Version != 1 || term.Status != impl.TermActive {
		t.Fatalf("resolved term = %+v", term)
	}
}

func TestAliasIsGloballyUnique(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-gateway", "网关")
	publishGlossaryTerm(t, l, "term-portal", "门户")
	if err := l.AddAlias("term-gateway", "接入"); err != nil {
		t.Fatalf("AddAlias first: %v", err)
	}
	if err := l.AddAlias("term-portal", "接入"); !errors.Is(err, impl.ErrAliasConflict) {
		t.Fatalf("AddAlias duplicate error = %v, want ErrAliasConflict", err)
	}
	term, err := l.ResolveAlias("接入")
	if err != nil {
		t.Fatalf("ResolveAlias: %v", err)
	}
	if term.ID != "term-gateway" {
		t.Fatalf("alias owner = %q, want term-gateway", term.ID)
	}
}

func TestRenameCreatesNewVersionAndKeepsOldName(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-gateway", "网关")
	renamed, err := l.RenameTerm("term-gateway", "接入网关")
	if err != nil {
		t.Fatalf("RenameTerm: %v", err)
	}
	if renamed.Version != 2 || renamed.Name != "接入网关" || renamed.Status != impl.TermActive {
		t.Fatalf("renamed term = %+v", renamed)
	}
	old, err := l.ResolveAlias("网关")
	if err != nil {
		t.Fatalf("ResolveAlias old name: %v", err)
	}
	if old.ID != "term-gateway" || old.Version != 2 {
		t.Fatalf("old name resolved to %+v, want version 2", old)
	}
	terms := l.Terms()
	if len(terms) != 2 {
		t.Fatalf("Terms length = %d, want 2 versions", len(terms))
	}
	var firstVersion *impl.TermEntry
	for i := range terms {
		if terms[i].Version == 1 {
			firstVersion = &terms[i]
		}
	}
	if firstVersion == nil || firstVersion.Status != impl.TermSuperseded {
		t.Fatalf("version 1 = %+v, want superseded", firstVersion)
	}
}

func TestRenderLinksFirstOccurrenceOnly(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-gateway", "网关")
	text := "网关与网关"
	result, err := l.Render("doc-1", 1, text)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if result.Text != text || result.Revision != 1 || result.ContentID != "doc-1" {
		t.Fatalf("result header = %+v", result)
	}
	if len(result.Links) != 1 {
		t.Fatalf("link count = %d, want 1: %+v", len(result.Links), result.Links)
	}
	link := result.Links[0]
	if link.TermID != "term-gateway" || link.TermVersion != 1 {
		t.Fatalf("link term = %+v", link)
	}
	if link.Start != 0 || link.End != len("网关") || link.Matched != "网关" {
		t.Fatalf("link range = %d..%d matched %q", link.Start, link.End, link.Matched)
	}
	if link.Status != impl.LinkRendered {
		t.Fatalf("link status = %q, want %q", link.Status, impl.LinkRendered)
	}
}

func TestRenderLongestMatchWins(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-data", "数据")
	publishGlossaryTerm(t, l, "term-datacenter", "数据中心")
	result, err := l.Render("doc-1", 1, "数据中心")
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if len(result.Links) != 1 {
		t.Fatalf("link count = %d, want 1: %+v", len(result.Links), result.Links)
	}
	link := result.Links[0]
	if link.TermID != "term-datacenter" || link.Matched != "数据中心" {
		t.Fatalf("link = %+v, want longest term", link)
	}
	if link.Start != 0 || link.End != len("数据中心") {
		t.Fatalf("link range = %d..%d", link.Start, link.End)
	}
}

func TestRenderLinksSortedByStart(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-datacenter", "数据中心")
	publishGlossaryTerm(t, l, "term-gateway", "网关")
	text := "数据中心与网关"
	result, err := l.Render("doc-1", 1, text)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if len(result.Links) != 2 {
		t.Fatalf("link count = %d, want 2: %+v", len(result.Links), result.Links)
	}
	if result.Links[0].TermID != "term-datacenter" || result.Links[0].Start != 0 {
		t.Fatalf("first link = %+v", result.Links[0])
	}
	wantStart := strings.Index(text, "网关")
	if result.Links[1].TermID != "term-gateway" || result.Links[1].Start != wantStart {
		t.Fatalf("second link = %+v, want start %d", result.Links[1], wantStart)
	}
}

func TestRenderRevisionIndependent(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-gateway", "网关")
	if _, err := l.Render("doc-1", 1, "网关"); err != nil {
		t.Fatalf("Render revision 1: %v", err)
	}
	if _, err := l.Render("doc-1", 2, "没有术语"); err != nil {
		t.Fatalf("Render revision 2: %v", err)
	}
	if got := len(l.Links("doc-1", 1)); got != 1 {
		t.Fatalf("revision 1 links = %d, want 1", got)
	}
	if got := len(l.Links("doc-1", 2)); got != 0 {
		t.Fatalf("revision 2 links = %d, want 0", got)
	}
}

func TestDisableSuppressesExistingLinks(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-gateway", "网关")
	text := "网关与网关"
	if _, err := l.Render("doc-1", 1, text); err != nil {
		t.Fatalf("Render before disable: %v", err)
	}
	if err := l.DisableTerm("term-gateway"); err != nil {
		t.Fatalf("DisableTerm: %v", err)
	}
	result, err := l.Render("doc-1", 1, text)
	if err != nil {
		t.Fatalf("Render after disable: %v", err)
	}
	if result.Text != text {
		t.Fatalf("rendered text = %q, want unchanged %q", result.Text, text)
	}
	if len(result.Links) != 1 {
		t.Fatalf("link count = %d, want 1 suppressed record", len(result.Links))
	}
	if result.Links[0].Status != impl.LinkSuppressed {
		t.Fatalf("link status = %q, want %q", result.Links[0].Status, impl.LinkSuppressed)
	}
}

func TestDisabledTermNotLinkedInNewContent(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-gateway", "网关")
	if err := l.DisableTerm("term-gateway"); err != nil {
		t.Fatalf("DisableTerm: %v", err)
	}
	result, err := l.Render("doc-2", 1, "网关")
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if len(result.Links) != 0 {
		t.Fatalf("link count = %d, want 0", len(result.Links))
	}
	if result.Text != "网关" {
		t.Fatalf("text = %q", result.Text)
	}
}

func TestRepeatRenderIsStable(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-gateway", "网关")
	text := "网关与网关"
	first, err := l.Render("doc-1", 1, text)
	if err != nil {
		t.Fatalf("first Render: %v", err)
	}
	second, err := l.Render("doc-1", 1, text)
	if err != nil {
		t.Fatalf("second Render: %v", err)
	}
	if !reflect.DeepEqual(first.Links, second.Links) {
		t.Fatalf("links changed between renders:\nfirst=%+v\nsecond=%+v", first.Links, second.Links)
	}
	if first.Text != second.Text || first.Revision != second.Revision {
		t.Fatalf("render header changed: %+v vs %+v", first, second)
	}
}

func TestRenderWithoutTermsReturnsEmptyLinks(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	result, err := l.Render("doc-empty", 4, "网关")
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if result.Text != "网关" || result.Revision != 4 || result.ContentID != "doc-empty" {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Links) != 0 {
		t.Fatalf("link count = %d, want 0", len(result.Links))
	}
	empty, err := l.Render("doc-empty", 5, "")
	if err != nil {
		t.Fatalf("Render empty: %v", err)
	}
	if empty.Text != "" || len(empty.Links) != 0 {
		t.Fatalf("empty render = %+v", empty)
	}
}

func TestSnapshotRestoreKeepsTermsAndLinks(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-gateway", "网关")
	if err := l.AddAlias("term-gateway", "接入网关"); err != nil {
		t.Fatalf("AddAlias: %v", err)
	}
	if _, err := l.Render("doc-1", 1, "网关"); err != nil {
		t.Fatalf("Render: %v", err)
	}
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty data")
	}
	restored := impl.NewContentGlossaryLinker()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	terms := restored.Terms()
	if len(terms) != 1 || terms[0].ID != "term-gateway" {
		t.Fatalf("restored terms = %+v", terms)
	}
	term, err := restored.ResolveAlias("接入网关")
	if err != nil {
		t.Fatalf("restored ResolveAlias: %v", err)
	}
	if term.Version != 1 {
		t.Fatalf("restored alias version = %d, want 1", term.Version)
	}
	if got := len(restored.Links("doc-1", 1)); got != 1 {
		t.Fatalf("restored links = %d, want 1", got)
	}
}

func TestRenameOldAliasLinksToNewVersion(t *testing.T) {
	l := impl.NewContentGlossaryLinker()
	publishGlossaryTerm(t, l, "term-gateway", "网关")
	if _, err := l.RenameTerm("term-gateway", "接入网关"); err != nil {
		t.Fatalf("RenameTerm: %v", err)
	}
	result, err := l.Render("doc-1", 1, "网关")
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if len(result.Links) != 1 {
		t.Fatalf("link count = %d, want 1: %+v", len(result.Links), result.Links)
	}
	link := result.Links[0]
	if link.TermID != "term-gateway" || link.TermVersion != 2 {
		t.Fatalf("link = %+v, want term version 2", link)
	}
	if link.Matched != "网关" {
		t.Fatalf("matched = %q, want old alias 网关", link.Matched)
	}
}
