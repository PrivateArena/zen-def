package ui

// The Common-tasks strip is a FILTER ON THE TYPE LIST (see
// Model.resolveRoleQuery). These tests pin what a role click must never
// regress into: a list that shows fewer types than the button promises, or an
// empty one, while the status line still counts the whole bundle.

import (
	"strings"
	"testing"

	"zen-def/internal/mime"
)

func TestRoleListsEveryTypeOfTheBundle(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)

	// The bug as reported: Terminal counted one type and listed none, because
	// x-scheme-handler/term has no glob in the MIME database, and Images
	// counted two and listed one, because the list was the SEARCH RESULT of
	// the role's first type rather than the bundle.
	//
	// The expected bundle is DERIVED from the role table, not restated: the
	// point of the strip is that a bundle lives in one row of data, and a
	// test that copies the types would fight every legitimate table edit
	// (the audit flagged the hardcoded lists for exactly that).
	for _, role := range []mime.Role{
		mime.RoleTerminal, mime.RoleImages, mime.RoleVideo, mime.RoleWebBrowser,
	} {
		m.ClearRole() // start from an inactive strip, as a fresh click does
		m.ChooseRole(role)
		want := toStrings(m.canonicalBundle(m.roleTable().Types(role)))
		got := rowTypes(m.Rows())
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s lists %v, want the bundle in write order %v", role, got, want)
		}
		// The status line must count what the list shows.
		if !strings.Contains(m.RoleSentence(), strings.Join(want, ", ")) {
			t.Errorf("role sentence %q does not name the listed bundle", m.RoleSentence())
		}
		if m.detail == nil {
			t.Fatalf("%s leaves the detail pane empty (the reported bug)", role)
		}
		if m.detail.Type != mime.Type(want[0]) {
			t.Errorf("%s selects %s, want the first type of the bundle", role, m.detail.Type)
		}
		if lbl := "Set for all " + itoa(len(want)) + " types…"; m.AssignLabel() != lbl {
			t.Errorf("AssignLabel = %q, want %q", m.AssignLabel(), lbl)
		}
	}
}

func TestRoleClearingRestoresTheWholeList(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	before := len(m.Rows())
	m.ChooseRole(mime.RoleTerminal)
	if len(m.Rows()) >= before {
		t.Fatalf("the role list is %d rows, want the one type of the role", len(m.Rows()))
	}
	m.ClearRole()
	if got := len(m.Rows()); got != before {
		t.Errorf("after ClearRole the list is %d rows, want the universe of %d", got, before)
	}
	if m.ActiveRole() != "" {
		t.Errorf("ActiveRole = %q after clearing", m.ActiveRole())
	}
}

// The search box is the user's, so a role click must not type into it, and the
// list must stay the bundle even when the text does not describe it.
func TestRoleDoesNotHijackTheSearchText(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.SetQuery("pdf")
	m.ChooseRole(mime.RoleImages)
	if m.QueryShown() != "pdf" {
		t.Errorf("QueryShown = %q, want the text the user typed to survive a role click", m.QueryShown())
	}
	// "pdf" describes no type of the Images bundle. Narrowing to nothing would
	// be the reported bug again, so the bundle stays visible.
	if got := rowTypes(m.Rows()); strings.Join(got, ",") != "image/png,image/jpeg" {
		t.Errorf("a term outside the bundle leaves %v, want the whole bundle", got)
	}
	if m.detail == nil {
		t.Error("no detail pane although the status line names two types")
	}
}

// A term that DOES describe bundle members narrows the list, and the plan
// still writes the whole bundle — the button says "all N types".
func TestSearchNarrowsTheRoleBundle(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.ChooseRole(mime.RoleWebBrowser)
	m.SetQuery("xhtml")
	if got := rowTypes(m.Rows()); strings.Join(got, ",") != "application/xhtml+xml" {
		t.Fatalf("narrowing to xhtml gives %v", got)
	}
	if m.detail == nil || m.detail.Type != "application/xhtml+xml" {
		t.Fatalf("the narrowed row is not selected: %+v", m.detail)
	}
	i := candidateIndex(m.detail, "firefox.desktop")
	if i < 0 {
		t.Fatal("firefox.desktop is not a candidate")
	}
	m.PickCandidate(i)
	m.BuildPlan()
	p := m.Plan()
	if p == nil {
		t.Fatalf("no plan: %v", m.PlanErr())
	}
	seen := map[mime.Type]bool{}
	for _, o := range p.Ops {
		if o.Group == "Default Applications" {
			seen[mime.Type(o.Key)] = true
		}
	}
	for _, typ := range m.canonicalBundle(m.roleTable().Types(mime.RoleWebBrowser)) {
		if !seen[typ] {
			t.Errorf("the plan dropped %s, which the strip promised to write (ops: %v)", typ, seen)
		}
	}
}

// The bundle's order is the write order, so the customised-first pin that the
// plain list uses must not reorder it.
func TestRoleKeepsTheWriteOrderDespiteACustomisedType(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/html=org.kde.kate.desktop\n")
	m := f.model(t)
	m.ChooseRole(mime.RoleWebBrowser)
	got := rowTypes(m.Rows())
	if got[0] != "x-scheme-handler/http" {
		t.Errorf("the list starts at %s, want the first type written: %v", got[0], got)
	}
	if r := findRow(m.Rows(), "text/html"); r == nil || !r.Customised {
		t.Errorf("text/html is not marked customised: %+v", r)
	}
}

// A3: the bundle names the modern spelling, but a row the user clicked
// resolves through the aliases file (the fixture's aliases file carries the
// real shared-mime-info lines text/xml -> application/xml and video/x-matroska
// -> video/matroska). Matching, counting and writing must all ask with the
// name THIS machine treats as canonical, or the strip hints at nothing while
// the list shows the row.
func TestCanonicalTypesFindTheirRole(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	for _, c := range []struct {
		in   mime.Type
		want mime.Role
	}{
		{"application/xml", mime.RoleWebBrowser}, // the canonical row, as globs2 names it
		{"text/xml", mime.RoleWebBrowser},        // the old spelling still means the row
		{"video/matroska", mime.RoleVideo},
		{"video/x-matroska", mime.RoleVideo},
	} {
		if r, ok := m.roleFor(c.in); !ok || r != c.want {
			t.Errorf("roleFor(%s) = %q/%v, want %s", c.in, r, ok, c.want)
		}
	}
	// The role hint lands on the candidates of the canonical row, which is
	// what the user of a real .xml or .mkv file actually sees.
	var hinted bool
	for _, c := range m.candidates("application/xml") {
		if c.ID == "firefox.desktop" {
			hinted = c.RoleHint
		}
	}
	if !hinted {
		t.Error("firefox.desktop carries no role hint on the application/xml row")
	}
	// The bundle the strip writes and counts is spelled the way the machine
	// spells it, in declaration order.
	m.ChooseRole(mime.RoleVideo)
	if got := m.roleTypes(); len(got) != 2 || got[0] != "video/matroska" || got[1] != "video/mp4" {
		t.Errorf("roleTypes = %v, want [video/matroska video/mp4]", got)
	}
	// Two spellings of one type yield ONE key.
	if got := m.canonicalBundle([]mime.Type{"text/xml", "application/xml", "image/png"}); len(got) != 2 || got[0] != "application/xml" || got[1] != "image/png" {
		t.Errorf("canonicalBundle = %v, want [application/xml image/png]", got)
	}
}
