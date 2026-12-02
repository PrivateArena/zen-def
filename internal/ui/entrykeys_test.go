package ui

// The entry form's field set and the key table in internal/desktop are one
// promise written twice unless they are checked against each other: the form
// edits exactly the keys desktop.EditedKeys() says it edits, and the
// "kept untouched" line names every other key the entry carries.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/desktop"
)

func TestEntryFormEditsExactlyTheEditedKeys(t *testing.T) {
	// The tables name the rows, entryFormKeys names the key each row writes,
	// and the key table names the keys a form writes. Three lists: no two of
	// them may disagree.
	ids := map[string]bool{}
	for _, f := range entryTextFields {
		ids[f.id] = true
	}
	for _, f := range entryBoolFields {
		ids[f.id] = true
	}
	byKey := map[string]string{}
	for id, key := range entryFormKeys {
		byKey[key] = id
		if !ids[id] {
			t.Errorf("entryFormKeys names the field %q, which no row of the form has", id)
		}
		if !desktop.IsEdited(key) {
			t.Errorf("the form edits %q, which the key table does not flag as Edited", key)
		}
		if _, ok := desktop.KeySpecOf(key); !ok {
			t.Errorf("the form edits %q, which is in no row of the key table", key)
		}
	}
	for _, k := range desktop.EditedKeys() {
		if _, ok := byKey[k]; !ok {
			t.Errorf("the key table calls %q edited, but no field of the form writes it", k)
		}
	}
	// The editor is the dialog that sees a whole entry, so it must carry a row
	// for every edited key — not just claim one in a table.
	f := newFixture(t)
	writeUserEntry(t, f, "keys.desktop", "[Desktop Entry]\nType=Application\nName=Keys\nExec=/usr/bin/miniapp %F\n")
	m := f.model(t)
	if err := m.BeginEdit("keys.desktop"); err != nil {
		t.Fatal(err)
	}
	drawn := map[string]bool{}
	for _, r := range m.EntryRows() {
		if r.Kind == rowText || r.Kind == rowCheck {
			drawn[r.ID] = true
		}
	}
	for _, k := range desktop.EditedKeys() {
		if !drawn[byKey[k]] {
			t.Errorf("the entry form draws no row for %q, which it is supposed to edit", k)
		}
	}
}

// TestEntryFormSharesItsBrowsableRows covers the rows the two dialogs share and
// the one each has alone. The program and id rows write no key of their own (the
// program becomes Exec=, the id becomes the file name), so the key table above
// cannot see them, and the icon row is the one a path chooser must open for in
// BOTH cards — the editor gained that button when the wizard lost its steps.
func TestEntryFormSharesItsBrowsableRows(t *testing.T) {
	f := newFixture(t)
	writeUserEntry(t, f, "browsed.desktop", "[Desktop Entry]\nType=Application\nName=Browsed\nIcon=/usr/share/pixmaps/browsed.png\nExec=/usr/bin/miniapp %F\n")
	m := f.model(t)

	m.BeginWizard()
	rows := m.EntryRows()
	for _, id := range []string{"binary", "id", "name", "comment", "icon", "types"} {
		if rowByID(rows, id) == nil {
			t.Errorf("the register form draws no %q row: %s", id, strings.Join(rowIDs(rows), " "))
		}
	}
	if r := rowByID(rows, "binary"); r != nil && r.Browse != browseBinary {
		t.Errorf("the program row opens no program chooser (Browse = %q)", r.Browse)
	}
	if r := rowByID(rows, "icon"); r != nil && r.Browse != browseIcon {
		t.Errorf("the register icon row opens no icon chooser (Browse = %q)", r.Browse)
	}
	m.WizardCancel()

	if err := m.BeginEdit("browsed.desktop"); err != nil {
		t.Fatal(err)
	}
	rows = m.EntryRows()
	if r := rowByID(rows, "icon"); r == nil {
		t.Error("the editor draws no icon row")
	} else if r.Browse != browseIcon {
		t.Error("the editor's icon row has no Browse button")
	} else if r.Value != "/usr/share/pixmaps/browsed.png" {
		t.Errorf("the editor's icon row holds %q", r.Value)
	}
	if r := rowByID(rows, "binary"); r != nil {
		t.Error("the editor draws a program row, which the register card owns")
	}
	// The chooser starts where the field points, whichever card asked.
	if !m.BrowseOpen(browseIcon) {
		t.Fatal("the editor's icon row cannot open the path chooser")
	}
	if m.BrowseField() != browseIcon {
		t.Errorf("the chooser feeds %q, want the icon field", m.BrowseField())
	}
	if got := m.BrowseDir(); got != "/usr/share/pixmaps" {
		t.Errorf("the chooser opened in %q, want the directory the field names", got)
	}
	m.BrowseClose()
}

// rowByID and rowIDs read the form the dialog reads.
func rowByID(rows []formRow, id string) *formRow {
	for i, r := range rows {
		if r.ID == id && r.Kind != rowSection && r.Kind != rowNote {
			return &rows[i]
		}
	}
	return nil
}

func rowIDs(rows []formRow) []string {
	var out []string
	for _, r := range rows {
		if r.ID != "" {
			out = append(out, r.ID)
		}
	}
	return out
}

// TestEditorKeptLineNamesEveryPreservedKey is the drift the audit found: the
// old ui list also excluded GenericName and Type, so an entry that carried them
// was silently credited with nothing while the keys were in fact carried over
// untouched. Comment left that list on the day the form grew a field for it.
func TestEditorKeptLineNamesEveryPreservedKey(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	user := filepath.Join(f.root, "home", "user", ".local", "share", "applications", "kept.desktop")
	if err := os.WriteFile(user, []byte(strings.Join([]string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=Kept",
		"GenericName=A viewer",
		"Comment=Shows things",
		"Exec=/usr/bin/miniapp %F",
		"MimeType=text/plain;",
		"Categories=Utility;",
		"Keywords=a;b;",
		"StartupWMClass=kept",
		"X-Hand-Made-By=me",
		"",
	}, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	m.reloadCatalog()
	if err := m.BeginEdit("kept.desktop"); err != nil {
		t.Fatal(err)
	}
	e := m.EditorData()
	if e == nil {
		t.Fatal("no editor")
	}
	kept := strings.Join(e.Kept, " ")
	for _, want := range []string{"Type", "GenericName", "Keywords", "StartupWMClass", "X-Hand-Made-By"} {
		if !containsName(e.Kept, want) {
			t.Errorf("kept untouched = %q, which omits the preserved key %q", kept, want)
		}
	}
	for _, notWant := range desktop.EditedKeys() {
		if containsName(e.Kept, notWant) {
			t.Errorf("kept untouched = %q lists %q, which the form edits", kept, notWant)
		}
	}
	// The description is a FIELD now: it is offered back, and it is not claimed
	// as something the form left alone.
	if e.Comment != "Shows things" {
		t.Errorf("the comment row holds %q, want the entry's own description", e.Comment)
	}
	// And the plan really does keep what the form has no row for: the rendered
	// bytes carry all three.
	if e.Plan == nil {
		t.Fatalf("no plan: %s", e.Err)
	}
	out := string(e.Plan.Writes[0].Bytes)
	for _, want := range []string{"GenericName=A viewer", "Comment=Shows things", "Type=Application"} {
		if !strings.Contains(out, want) {
			t.Errorf("the saved entry lost %q:\n%s", want, out)
		}
	}
	// Changing the row changes the key, and emptying it deletes the key rather
	// than writing `Comment=`, which a menu would print as a blank second line.
	m.EditorSet("comment", "Shows a great many things")
	if !strings.Contains(m.EditorData().PlanText, "Comment=Shows a great many things") {
		t.Errorf("the plan does not carry the edited description:\n%s", m.EditorData().PlanText)
	}
	m.EditorSet("comment", "")
	if strings.Contains(m.EditorData().PlanText, "Comment=") {
		t.Errorf("an emptied description wrote an empty key:\n%s", m.EditorData().PlanText)
	}
	if !strings.Contains(m.EditorData().PlanText, "GenericName=A viewer") {
		t.Errorf("deleting the description moved another key:\n%s", m.EditorData().PlanText)
	}
}

func containsName(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
