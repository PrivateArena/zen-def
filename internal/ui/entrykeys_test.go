package ui

// The structured editor's field set and the key table in internal/desktop are
// one promise written twice unless they are checked against each other: the
// form edits exactly the keys desktop.EditedKeys() says it edits, and the
// "kept untouched" line names every other key the entry carries.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/desktop"
)

func TestEditorFormEditsExactlyTheEditedKeys(t *testing.T) {
	form := map[string]bool{}
	for _, f := range editorTextFields {
		form[f.key] = true
		if !desktop.IsEdited(f.key) {
			t.Errorf("the form edits %q, which the key table does not flag as Edited", f.key)
		}
		if _, ok := desktop.KeySpecOf(f.key); !ok {
			t.Errorf("the form edits %q, which is in no row of the key table", f.key)
		}
	}
	for _, f := range editorBoolFields {
		form[f.key] = true
		if !desktop.IsEdited(f.key) {
			t.Errorf("the form edits %q, which the key table does not flag as Edited", f.key)
		}
	}
	for _, k := range desktop.EditedKeys() {
		if !form[k] {
			t.Errorf("the key table calls %q edited, but the form has no field for it", k)
		}
	}
}

// TestEditorKeptLineNamesEveryPreservedKey is the drift the audit found: the
// old ui list also excluded Comment, GenericName and Type, so an entry that
// carried them was silently credited with nothing while the keys were in fact
// carried over untouched.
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
	for _, want := range []string{"Type", "GenericName", "Comment", "Keywords", "StartupWMClass", "X-Hand-Made-By"} {
		if !containsName(e.Kept, want) {
			t.Errorf("kept untouched = %q, which omits the preserved key %q", kept, want)
		}
	}
	for _, notWant := range desktop.EditedKeys() {
		if containsName(e.Kept, notWant) {
			t.Errorf("kept untouched = %q lists %q, which the form edits", kept, notWant)
		}
	}
	// And the plan really does keep them: the rendered bytes carry all three.
	if e.Plan == nil {
		t.Fatalf("no plan: %s", e.Err)
	}
	out := string(e.Plan.Writes[0].Bytes)
	for _, want := range []string{"GenericName=A viewer", "Comment=Shows things", "Type=Application"} {
		if !strings.Contains(out, want) {
			t.Errorf("the saved entry lost %q:\n%s", want, out)
		}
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
