package mime

import (
	"strings"
	"testing"
)

// The table is the single answer to every role question, and it is now built
// from data that may come from a settings file. These tests are what stands
// between "the strip is a nice table" and a button that writes nothing, prints
// an empty label, or hands a click to the wrong bundle.

func TestRoleTableRepairsAndReports(t *testing.T) {
	tbl, notes := NewRoleTable([]RoleDef{
		{Role: "alpha", Types: []Type{"text/plain"}},                  // no label → id
		{Role: "", Types: []Type{"text/html"}},                        // no id → dropped
		{Role: "beta"},                                                // no types → dropped
		{Role: "gamma", Types: []Type{"TEXT/PLAIN", "image/png", ""}}, // shares text/plain
		{Role: "alpha", Types: []Type{"audio/mpeg"}},                  // duplicate id
		{Role: "delta", Types: []Type{"x-scheme-handler/magnet"}},     // scheme alias
	})
	joined := strings.Join(notes, "\n")
	for _, want := range []string{
		`has no label`, `has no id`, `no usable type`, `belongs to`, `listed twice`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("no note says %q:\n%s", want, joined)
		}
	}
	if len(tbl.Defs()) != 3 {
		t.Fatalf("%d rows survived, want alpha, gamma, delta: %v", len(tbl.Defs()), roleIDsOf(tbl))
	}
	// alpha kept text/plain; gamma kept only image/png.
	if got := tbl.Types("alpha"); len(got) != 1 || got[0] != "text/plain" {
		t.Errorf("alpha = %v, want the one type it won", got)
	}
	if got := tbl.Types("gamma"); len(got) != 1 || got[0] != "image/png" {
		t.Errorf("gamma = %v, want image/png", got)
	}
	// A label the row never got is its id, so a button always prints something.
	if got := tbl.Label("alpha"); got != "alpha" {
		t.Errorf("Label(alpha) = %q, want the id", got)
	}
	// The scheme's bare spelling answers too, because a registry writes it that way.
	if r, ok := tbl.RoleOf("magnet"); !ok || r != "delta" {
		t.Errorf("RoleOf(magnet) = %q/%v, want delta", r, ok)
	}
}

func TestRoleTableRowsAreCopies(t *testing.T) {
	tbl, _ := NewRoleTable(DefaultRoles())
	web, _ := tbl.Def(RoleWebBrowser)
	web.Types[0] = "clobbered"
	web.Categories[0] = "Clobbered"
	if got := tbl.Types(RoleWebBrowser)[0]; got != "x-scheme-handler/http" {
		t.Errorf("a caller clobbered the table through Def: %v", tbl.Types(RoleWebBrowser))
	}
	list := tbl.Types(RoleWebBrowser)
	list[0] = "clobbered"
	if got := tbl.Types(RoleWebBrowser)[0]; got != "x-scheme-handler/http" {
		t.Error("Types handed out the table's own slice")
	}
	rows := tbl.Rows()
	rows[0].Label = "clobbered"
	if got := tbl.Label(RoleWebBrowser); got != "Web browser" {
		t.Errorf("Rows handed out the table's own rows: %q", got)
	}
	defs := tbl.Defs()
	defs[0].Role = RoleWebBrowser // the first row IS the browser; keep it sane
	if len(defs) != len(tbl.Defs()) {
		t.Error("Defs is not a copy of the row list")
	}
}

func TestRoleTableDisabledRowsVanishFromTheStripOnly(t *testing.T) {
	tbl, notes := NewRoleTable([]RoleDef{
		{Role: "one", Label: "One", Types: []Type{"text/plain"}},
		{Role: "two", Label: "Two", Types: []Type{"image/png"}, Disabled: true},
	})
	if len(notes) != 0 {
		t.Fatalf("a disabled row is a valid row, not a repair: %v", notes)
	}
	if got := len(tbl.Defs()); got != 2 {
		t.Errorf("%d rows in the table, want two", got)
	}
	rows := tbl.Rows()
	if len(rows) != 1 || rows[0].Role != "one" {
		t.Errorf("the strip offers %v, want only one", roleIDsOf(tbl))
	}
	if r, ok := tbl.RoleOf("image/png"); !ok || r != "two" {
		t.Errorf("the disabled row's type lost its role: %q/%v", r, ok)
	}
	// A disabled row still answers Def, so its types can still be explained,
	// but it is not offered, so nothing can select it by accident.
	if _, ok := tbl.Def("two"); !ok {
		t.Error("a disabled row cannot be described")
	}
	if d, _ := tbl.Def("two"); !d.Disabled {
		t.Error("the row forgot it was disabled")
	}
}

func TestRoleTableCategoriesDefaultToTheHint(t *testing.T) {
	tbl, _ := NewRoleTable([]RoleDef{
		{Role: "one", Label: "One", Types: []Type{"text/plain"}, Category: "TextEditor"},
		{Role: "two", Label: "Two", Types: []Type{"image/png"}},
	})
	if d, _ := tbl.Def("one"); strings.Join(d.Categories, ",") != "TextEditor" {
		t.Errorf("Categories = %v, want the single hint the row named", d.Categories)
	}
	if d, _ := tbl.Def("two"); len(d.Categories) != 0 {
		t.Errorf("Categories = %v for a row with no category, want none", d.Categories)
	}
}

// TestDefaultRoleTableIsTheBuiltInTable: the defaults are data, and the built-in
// table is that data — one source, no shadow copy.
func TestDefaultRoleTableIsTheBuiltInTable(t *testing.T) {
	tbl, notes := NewRoleTable(DefaultRoles())
	if len(notes) != 0 {
		t.Errorf("the shipped table needs a repair, and nothing would ever print it: %v", notes)
	}
	defs := DefaultRoles()
	if len(tbl.Defs()) != len(defs) {
		t.Fatalf("%d rows in the table, %d in DefaultRoles", len(tbl.Defs()), len(defs))
	}
	for i, d := range tbl.Defs() {
		if d.Role != defs[i].Role || d.Label != defs[i].Label {
			t.Errorf("row %d is %s/%q, want %s/%q", i, d.Role, d.Label, defs[i].Role, defs[i].Label)
		}
	}
	// No built-in type is in two rows: the first-wins rule exists for the
	// settings file, and the defaults must not need it.
	seen := map[Type]Role{}
	for _, d := range defs {
		for _, ty := range d.Types {
			if had, dup := seen[ty]; dup {
				t.Errorf("%s is in both %q and %q", ty, had, d.Role)
			}
			seen[ty] = d.Role
		}
	}
	// Every row is labelled, bundled and hinted.
	for _, d := range tbl.Rows() {
		if d.Label == "" || len(d.Types) == 0 {
			t.Errorf("row %q is unusable: label %q, %d types", d.Role, d.Label, len(d.Types))
		}
	}
	// DefaultRoles hands out a fresh copy every call.
	DefaultRoles()[0].Label = "clobbered"
	if DefaultRoleTable().Label(RoleWebBrowser) != "Web browser" {
		t.Error("DefaultRoles leaked its slice to the caller")
	}
}

func roleIDsOf(t *RoleTable) []string {
	var out []string
	for _, d := range t.Defs() {
		out = append(out, string(d.Role))
	}
	return out
}
