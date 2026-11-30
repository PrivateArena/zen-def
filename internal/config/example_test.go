package config

// The shipped example settings file, graded: it must be the file the README
// describes — valid JSON, every key a real key, and nothing in it that
// sanitise() would have to repair. config.json itself is the app's own save
// target when the app is run from the tree, so it is gitignored and cannot
// play this role.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// examplePath is the repo-root config.json.example, relative to this package.
func examplePath(t testing.TB) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "config.json.example"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("config.json.example missing: %v", err)
	}
	return p
}

func TestExampleSettingsFileIsValid(t *testing.T) {
	raw, err := os.ReadFile(examplePath(t))
	if err != nil {
		t.Fatal(err)
	}
	// Strict: an unknown key means the example invented a setting that does
	// not exist (or the struct renamed one and the example did not follow).
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		t.Fatalf("config.json.example does not unmarshal into Config: %v", err)
	}
	if err := dec.Decode(new(struct{})); err == nil {
		t.Error("config.json.example holds more than one JSON value")
	}
	// ...and the repair pass must find nothing to say: an example that needs
	// repairing is an example of a wrong value.
	notes := c.sanitise()
	if len(notes) != 0 {
		t.Errorf("sanitise() had to repair the example: %v", notes)
	}
	// The three keys with no `omitempty` must carry the shipped defaults, not
	// zeros: a copied example that says "zoom": 0 is a zoom the app refuses.
	if c.Zoom != ZoomDefault || c.ScrollSpeed != ScrollSpeedDefault || c.Theme != ThemeAuto {
		t.Errorf("example starts at zoom %v, scroll %v, theme %q; want the shipped %v/%v/%q",
			c.Zoom, c.ScrollSpeed, c.Theme, ZoomDefault, ScrollSpeedDefault, ThemeAuto)
	}
	if len(c.Roles) == 0 || len(c.ThemeColors) == 0 || len(c.ExtraSchemes) == 0 {
		t.Error("the example must show the list-valued key groups, not only the scalars")
	}
}
