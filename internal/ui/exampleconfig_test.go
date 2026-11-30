package ui

// The second half of the example-settings promise: config.json.example is
// valid not only to internal/config (example_test.go there grades sanitise),
// but to the two validators that live HERE — the role merge and the palette
// patch, which is where a bad `roles` row or a mis-spelled colour name turns
// into a startup note. An example that generates notes is an example of a
// warning nobody asked for.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"zen-def/internal/config"
	"zen-def/internal/mime"
)

func exampleConfig(t testing.TB) config.Config {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "config.json.example"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("config.json.example missing: %v", err)
	}
	var c config.Config
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatalf("config.json.example does not unmarshal: %v", err)
	}
	return c
}

func TestExampleSettingsRolesAndColoursNeedNoNotes(t *testing.T) {
	cfg := exampleConfig(t)

	tbl, notes := mime.NewRoleTable(rolesFromConfig(cfg))
	if len(notes) != 0 {
		t.Errorf("the example's roles list generates startup notes: %v", notes)
	}
	// What the example's three rows do to the twelve built-ins: relabel one,
	// add one, disable one — so the merged list is 12 + 1 − 1. `disabled`
	// removes the BUTTON and keeps the type→role answers, which is why the
	// disabled row is checked with RoleOf and not with Def.
	want := len(mime.DefaultRoles()) + 1 - 1
	if got := len(tbl.Rows()); got != want {
		t.Errorf("merged table has %d rows, want %d (the %d built-ins, plus the new row, minus the disabled one)",
			got, want, len(mime.DefaultRoles()))
	}
	for _, r := range []mime.Role{mime.RoleWebBrowser, mime.RoleMailReader, mime.RoleAudio} {
		if _, ok := tbl.Def(r); !ok {
			t.Errorf("role %s disappeared from the merged table", r)
		}
	}
	if d, ok := tbl.Def(mime.Role("school")); !ok || d.Label != "School" {
		t.Errorf("the example's new row is missing or mislabelled: %+v/%v", d, ok)
	}
	if d, ok := tbl.Def(mime.RoleTerminal); !ok || !d.Disabled {
		t.Errorf("the disabled terminal row is missing from the table: %+v/%v", d, ok)
	}
	for _, d := range tbl.Rows() {
		if d.Role == mime.RoleTerminal {
			t.Error("the disabled terminal row is still in Rows(), which is the button list")
		}
	}
	if r, ok := tbl.RoleOf("x-scheme-handler/term"); !ok || r != mime.RoleTerminal {
		t.Errorf("RoleOf(x-scheme-handler/term) = %q/%v; a disabled row must still answer", r, ok)
	}
	if d, _ := tbl.Def(mime.RoleAudio); d.Label != "Music" {
		t.Errorf("the example's relabel of the audio row did not land: %q", d.Label)
	}

	if _, notes := parseColourPatch(cfg.ThemeColors, nil); len(notes) != 0 {
		t.Errorf("the example's theme_colors generates notes: %v", notes)
	}
}
