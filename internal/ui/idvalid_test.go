package ui

// One answer to "is this a valid .desktop id?": the wizard asks desktop.IsID,
// the strict writing rule, so no id this dialog accepts can be rejected by
// RenderEntry on the way to the disk. Before that the ui kept a third charset
// of its own and the two could disagree.

import (
	"testing"

	"zen-def/internal/desktop"
)

// idShapes are the shapes the disagreement used to hide in: dots inside, the
// suffix repeated, a separator, a character outside the spec charset, the empty
// string, and the legal-but-odd ones.
var idShapes = []string{
	"",
	"firefox.desktop",
	"Foo.Bar.desktop",
	"org.kde.Kate.desktop",
	"x.desktop.desktop",
	"Foo_Bar.desktop",
	"x-1_2.desktop",
	"a/b.desktop",
	"..desktop.desktop",
	"Foo#.desktop",
	"firefox .desktop",
	"firefox.Desktop",
	".hidden.desktop",
	"../evil.desktop",
	"firefox.desktop/",
	"firefox\t.desktop",
	"UPPER-CASE_v2.desktop",
	".desktop",
	"...desktop",
	"a .desktop",
	"sub/../etc.desktop",
}

func TestWizardAcceptsOnlyRenderableIDs(t *testing.T) {
	m := &Model{}
	for _, id := range idShapes {
		wizardOK := m.validateID(id) == nil
		if !wizardOK {
			continue
		}
		if _, err := desktop.RenderEntry(desktop.Entry{ID: id, Name: "x"}); err != nil {
			t.Errorf("the wizard accepted %q and RenderEntry rejected it: %v", id, err)
		}
		if !desktop.IsID(id) {
			t.Errorf("the wizard accepted %q, which desktop.IsID refuses", id)
		}
	}
}

// TestIDShapeVerdicts pins the interesting verdicts so the two predicates
// cannot drift apart again without a note here.
func TestIDShapeVerdicts(t *testing.T) {
	m := &Model{}
	cases := []struct {
		id           string
		wizardAccept bool
		renderAccept bool
	}{
		{"Foo.Bar.desktop", true, true},
		{"x.desktop.desktop", true, true},
		{"Foo_Bar.desktop", true, true},
		{"a/b.desktop", false, false},
		{"Foo#.desktop", false, false},
		{"", false, false},
		{"firefox .desktop", false, false},
		{".hidden.desktop", false, true}, // legal per spec, hidden per zen-def
		{"firefox.Desktop", false, false},
	}
	for _, c := range cases {
		if got := m.validateID(c.id) == nil; got != c.wizardAccept {
			t.Errorf("wizard accepted %q = %v, want %v", c.id, got, c.wizardAccept)
		}
		_, err := desktop.RenderEntry(desktop.Entry{ID: c.id, Name: "x"})
		if got := err == nil; got != c.renderAccept {
			t.Errorf("RenderEntry accepted %q = %v, want %v (%v)", c.id, got, c.renderAccept, err)
		}
	}
}
