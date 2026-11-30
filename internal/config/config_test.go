package config

// The settings file, tested as data: every assertion reads a value this
// package produced, and nothing needs a window, a display or the real $HOME.
// The two directories that cannot be moved by a test — the executable's and the
// working one — are injected, which is the whole reason load takes them.

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"zen-def/internal/xdg"
)

// unrootedEnv is an environment with a real-looking $HOME and no ZENDEF_ROOT,
// so the search order is the one a user gets.
func unrootedEnv() xdg.Env {
	return xdg.FromEnvLookup(func(string) string { return "" }, "/home/user", nil)
}

// rootedEnv is the fixture shape: every path the Env hands out sits under root.
func rootedEnv(root string) xdg.Env {
	e := unrootedEnv()
	e.Root = root
	return e
}

func TestSearchOrderIsBinaryThenWorkingThenUser(t *testing.T) {
	bin := t.TempDir()
	wd := t.TempDir()
	got := searchPaths(unrootedEnv(), bin, wd)
	wantLayers := []Layer{LayerBinary, LayerCWD, LayerUser}
	if len(got) != len(wantLayers) {
		t.Fatalf("%d candidates, want %d: %v", len(got), len(wantLayers), got)
	}
	for i, l := range wantLayers {
		if got[i].Layer != l {
			t.Errorf("candidate %d is %s, want %s", i, got[i].Layer, l)
		}
		if filepath.Base(got[i].Path) != "config.json" {
			t.Errorf("candidate %d is %q, want a config.json", i, got[i].Path)
		}
	}
	if !strings.HasPrefix(got[0].Path, bin) {
		t.Errorf("the binary directory must win: %q not under %q", got[0].Path, bin)
	}
	if last := got[2].Path; !strings.HasSuffix(last, filepath.Join("zen-def", "config.json")) {
		t.Errorf("the user candidate is %q, want …/zen-def/config.json", last)
	}
}

func TestPortableLockKeepsTheSearchInsideTheFolder(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "portable.dat"), []byte("zen-def\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := searchPaths(unrootedEnv(), bin, t.TempDir())
	for _, l := range got {
		if l.Layer == LayerUser {
			t.Fatalf("a portable suite offered %s (%s); portable.dat must end the search", l.Layer, l.Path)
		}
	}
}

func TestSameFolderIsOfferedOnce(t *testing.T) {
	// `go run` lands in a temp dir, but `./zen-def` from the project root makes
	// the binary directory and the working directory the same place.
	got := searchPaths(unrootedEnv(), "/same", "/same")
	for _, l := range got[1:] {
		if l.Path == got[0].Path {
			t.Fatalf("%q listed twice: %v", l.Path, got)
		}
	}
}

func TestARootedEnvSeesOnlyItsOwnTree(t *testing.T) {
	root := t.TempDir()
	got := searchPaths(rootedEnv(root), t.TempDir(), t.TempDir())
	if len(got) != 1 {
		t.Fatalf("%d candidates (%v), want the rooted one only", len(got), got)
	}
	if !strings.HasPrefix(got[0].Path, root) {
		t.Errorf("%q escapes the fixture root %q", got[0].Path, root)
	}
	if !strings.Contains(got[0].Path, filepath.Join("home", "user", ".config")) {
		t.Errorf("%q is not where the fixture's XDG_CONFIG_HOME is", got[0].Path)
	}
}

func TestLoadTakesTheFirstFileThatExists(t *testing.T) {
	bin, wd := t.TempDir(), t.TempDir()
	e := unrootedEnv()
	write(t, filepath.Join(wd, "config.json"), `{"zoom": 1.4, "scroll_speed": 6, "theme": "dark"}`)

	cfg, notes, where := LoadFrom(e, bin, wd)
	if !where.Found || where.Layer != LayerCWD {
		t.Fatalf("loaded from %s, want the working directory", where)
	}
	if cfg.Zoom != 1.4 || cfg.ScrollSpeed != 6 || cfg.Theme != ThemeDark {
		t.Errorf("got %+v, want the file's own values", cfg)
	}
	if len(notes) != 0 {
		t.Errorf("a clean file should need no notes, got %v", notes)
	}
	// The binary directory still wins when it has a file.
	write(t, filepath.Join(bin, "config.json"), `{"theme": "light"}`)
	cfg, _, where = LoadFrom(e, bin, wd)
	if where.Layer != LayerBinary || cfg.Theme != ThemeLight || cfg.Zoom != ZoomDefault {
		t.Fatalf("binary directory must win, and absent keys keep their default: %+v %s", cfg, where)
	}
	if cfg.ScrollSpeed != ScrollSpeedDefault {
		t.Errorf("an omitted scroll_speed = %v, want the default %v", cfg.ScrollSpeed, ScrollSpeedDefault)
	}
}

func TestLoadRepairsAndSaysSo(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, "config.json"), `{"zoom": 40, "scroll_speed": -3, "theme": "papaya whipped"}`)
	cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
	if cfg.Zoom != ZoomMax || cfg.ScrollSpeed != ScrollSpeedMin || cfg.Theme != ThemeAuto {
		t.Errorf("not clamped into range: %+v", cfg)
	}
	if len(notes) != 3 {
		t.Fatalf("%d notes (%v), want one per repaired value", len(notes), notes)
	}
}

// TestEveryProfileSurvivesTheFile is the settings half of the promise the UI
// makes: a name the user is allowed to write is a name that comes back out of
// Load untouched and unwarned. The other half — that every allowed name has
// colours behind it — is asserted in internal/ui/appearance_test.go.
func TestEveryProfileSurvivesTheFile(t *testing.T) {
	for _, name := range append([]string{ThemeAuto}, ThemeProfiles...) {
		bin := t.TempDir()
		write(t, filepath.Join(bin, fileName), `{"theme": "`+name+`"}`)
		cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
		if cfg.Theme != name {
			t.Errorf("theme %q came back as %q", name, cfg.Theme)
		}
		if len(notes) != 0 {
			t.Errorf("%d notes for a legal theme name %q: %v", len(notes), name, notes)
		}
	}
}

// TestThemeSpellingIsForgiven is the normaliser: a settings file is hand-edited,
// and "Solarized Dark" is the same room as "solarizeddark". A name that is only
// ALMOST right is still repaired and still said out loud — this is about case
// and punctuation, not about guessing what the user meant.
func TestThemeSpellingIsForgiven(t *testing.T) {
	for _, c := range []struct{ said, want string }{
		{"Cobalt2", ThemeCobalt2},
		{"  DARK  ", ThemeDark},
		{"Solarized-Dark", ThemeSolarizedDark},
		{"HIGH_CONTRAST", ThemeHighContrast},
		{"Grey", ThemeGray},
		{"Auto", ThemeAuto},
		{"midnight blues", ""}, // no palette by that name: sanitise repairs it
	} {
		bin := t.TempDir()
		write(t, filepath.Join(bin, fileName), `{"theme": `+`"`+c.said+`"}`)
		cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
		if c.want == "" {
			if cfg.Theme != ThemeAuto || len(notes) != 1 {
				t.Errorf("%q: got %q and notes %v, want auto with one note", c.said, cfg.Theme, notes)
			}
			continue
		}
		if cfg.Theme != c.want {
			t.Errorf("theme %q = %q, want %q", c.said, cfg.Theme, c.want)
		}
		if len(notes) != 0 {
			t.Errorf("%q needed no repair, got %v", c.said, notes)
		}
	}
}

// TestTheSpellingYouWriteIsNotTheSpellingItKeeps is the other half of a
// forgiving reader: the file is rewritten with the canonical name the next time
// ANY setting changes, so "Cobalt2" becomes "cobalt2" because you pressed
// Ctrl+=. Deliberate — one spelling in the file is what lets the settings note
// and the file agree — and therefore worth deciding on purpose in a test.
func TestTheSpellingYouWriteIsNotTheSpellingItKeeps(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, fileName), `{"theme": "Cobalt2", "zoom": 1.1}`)
	cfg, notes, where := LoadFrom(unrootedEnv(), bin, t.TempDir())
	if cfg.Theme != ThemeCobalt2 || len(notes) != 0 {
		t.Fatalf("theme = %q, notes %v", cfg.Theme, notes)
	}
	if err := Save(where, cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(where.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"theme": "cobalt2"`) {
		t.Errorf("the rewritten file kept the typed spelling:\n%s", raw)
	}
}

func TestBrokenJSONIsANoteNotACrash(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, "config.json"), `{"zoom": 1.2,`)
	cfg, notes, where := LoadFrom(unrootedEnv(), bin, t.TempDir())
	if !same(cfg, Default()) {
		t.Errorf("a file that does not parse changed the settings: %+v", cfg)
	}
	if !where.Found {
		t.Error("the broken file should still be the file we tell the user about")
	}
	if len(notes) == 0 || !strings.Contains(notes[0], "not valid JSON") {
		t.Fatalf("no note about the parse failure: %v", notes)
	}
}

func TestEmptyFileIsTheDefaultsQuietly(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, "config.json"), "   \n")
	cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
	if !same(cfg, Default()) {
		t.Errorf("an empty file changed the settings: %+v", cfg)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "empty") {
		t.Fatalf("notes = %v, want the one sentence about an empty file", notes)
	}
}

func TestStepZoomStaysOnRoundNumbersAndStopsAtTheEnds(t *testing.T) {
	c := Default()
	for i := 0; i < 40; i++ {
		c.StepZoom(+1)
	}
	if c.Zoom != ZoomMax {
		t.Errorf("after 40 steps up, zoom = %v, want the ceiling %v", c.Zoom, ZoomMax)
	}
	if !c.AtZoomEdge(+1) || c.AtZoomEdge(-1) {
		t.Errorf("AtZoomEdge at the ceiling = %v/%v, want true/false",
			c.AtZoomEdge(+1), c.AtZoomEdge(-1))
	}
	for i := 0; i < 60; i++ {
		c.StepZoom(-1)
	}
	if c.Zoom != ZoomMin {
		t.Errorf("after 60 steps down, zoom = %v, want the floor %v", c.Zoom, ZoomMin)
	}
	if !c.AtZoomEdge(-1) || c.AtZoomEdge(+1) {
		t.Errorf("AtZoomEdge at the floor = %v/%v, want true/false",
			c.AtZoomEdge(-1), c.AtZoomEdge(+1))
	}
	c = Default()
	if !c.StepZoom(+1) || c.Zoom != 1.1 {
		t.Errorf("one step up from 1.0 = %v, want 1.1 (and drift into 1.7000000000000002)", c.Zoom)
	}
	if c.StepZoom(0) {
		t.Error("step 0 reported a move")
	}
	if !c.ResetZoom() || c.Zoom != ZoomDefault {
		t.Errorf("Ctrl+0 gave %v, want %v", c.Zoom, ZoomDefault)
	}
	if c.ResetZoom() {
		t.Error("a reset of the default size reported a change")
	}
}

func TestPercentIsWhatTheUserReads(t *testing.T) {
	c := Default()
	c.Zoom = 1.1
	if got := c.Percent(); got != "110%" {
		t.Errorf("Percent() = %q, want 110%%", got)
	}
}

func TestSaveRoundTripsIntoTheFileItCameFrom(t *testing.T) {
	dir := t.TempDir()
	loc := Location{Path: filepath.Join(dir, "config.json"), Layer: LayerBinary}
	in := Config{Zoom: 1.3, ScrollSpeed: 5, Theme: ThemeDark}
	if err := Save(loc, in); err != nil {
		t.Fatalf("Save: %v", err)
	}
	raw, err := os.ReadFile(loc.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"scroll_speed": 5`) {
		t.Errorf("the file does not name the setting the way the user would write it:\n%s", raw)
	}
	if _, err := os.Stat(loc.Path + ".tmp"); err == nil {
		t.Error("the temp file survived the write")
	}
	cfg, notes, where := LoadFrom(unrootedEnv(), dir, t.TempDir())
	if !where.Found || !same(cfg, in) {
		t.Fatalf("round trip gave %+v from %s", cfg, where)
	}
	if len(notes) != 0 {
		t.Errorf("round trip needs no notes, got %v", notes)
	}
}

// A4 — the settings writer used to spell its modes as plain numbers AND to
// ignore the mode of the file it replaced: a user who narrowed config.json to
// 0600 got 0644 back on the next zoom keypress, while the registry writer kept
// the mode it was replacing. The creation modes are xdg's to name now, and an
// existing settings file keeps its own, the same rule.
func TestSaveKeepsTheModeOfAnExistingSettingsFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	write(t, path, `{"zoom": 1.2}`)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the fixture is not 0600: %v %v", fi, err)
	}
	_, _, where := LoadFrom(unrootedEnv(), t.TempDir(), dir)
	if !where.Found || where.Path != path {
		t.Fatalf("loaded from %s, want %s", where, path)
	}
	if err := Save(where, Default()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if fi, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Errorf("the user's mode did not survive the write: %o, want 0600", fi.Mode().Perm())
	}
}

// TestSaveGivesAFreshSettingsFileTheNamedMode is the other half of A4: the
// mode a NEW file gets is xdg.UserSettingsFileMode, and a directory the writer
// has to create is never wider than xdg.UserSettingsDirMode.
func TestSaveGivesAFreshSettingsFileTheNamedMode(t *testing.T) {
	dir := t.TempDir()
	loc := Location{Path: filepath.Join(dir, "config.json"), Layer: LayerUser}
	if err := Save(loc, Default()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if fi, err := os.Stat(loc.Path); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != xdg.UserSettingsFileMode {
		t.Errorf("new settings file mode = %o, want the named %o", fi.Mode().Perm(), xdg.UserSettingsFileMode)
	}
	sub := Location{Path: filepath.Join(dir, "sub", "config.json"), Layer: LayerUser}
	if err := Save(sub, Default()); err != nil {
		t.Fatalf("Save into a new directory: %v", err)
	}
	di, err := os.Stat(filepath.Dir(sub.Path))
	if err != nil {
		t.Fatal(err)
	}
	if extra := di.Mode().Perm() &^ xdg.UserSettingsDirMode; extra != 0 {
		t.Errorf("created directory mode = %o, want no more than the named %o",
			di.Mode().Perm(), xdg.UserSettingsDirMode)
	}
}

func TestSaveWalksDownFromTheFirstCandidateUntilOneIsWritable(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "readonly", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	wd := t.TempDir()
	if err := os.Chmod(bin, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(bin, 0o755) })

	_, _, where := LoadFrom(unrootedEnv(), bin, wd)
	if where.Found {
		t.Fatal("nothing exists yet, so nothing should be reported as found")
	}
	if !strings.HasPrefix(where.Path, wd) {
		t.Errorf("write target %q, want the writable working directory %q", where.Path, wd)
	}
}

func TestNothingToWriteToIsAnErrorNotAPanic(t *testing.T) {
	if err := Save(Location{}, Default()); err == nil {
		t.Fatal("Save with no path succeeded")
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// same is the equality a Config can no longer spell with !=: the settings
// struct gained a slice field ("roles"), so the comparison is by value, field by
// field, which is what the three assertions below mean by "unchanged".
func same(a, b Config) bool { return reflect.DeepEqual(a, b) }

// The "roles" list is stored, not interpreted: what the file said is what the
// next write must put back, so internal/ui can merge it over the built-in
// table without this package deciding anything about MIME types.
func TestRolesAreStoredAndWrittenBackVerbatim(t *testing.T) {
	bin := t.TempDir()
	typed := `{"zoom": 1, "roles": [
	  {"id": "audio", "label": "Music", "types": ["audio/flac", "audio/ogg"], "urls": false, "disabled": true}
	]}`
	write(t, filepath.Join(bin, "config.json"), typed)
	cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
	if len(notes) != 0 {
		t.Fatalf("a well-formed roles list needed no repair: %v", notes)
	}
	if len(cfg.Roles) != 1 {
		t.Fatalf("%d role rows, want one: %+v", len(cfg.Roles), cfg.Roles)
	}
	r := cfg.Roles[0]
	if r.ID != "audio" || r.Label != "Music" || r.Category != "" || !r.Disabled {
		t.Errorf("the row was not read as written: %+v", r)
	}
	if len(r.Types) != 2 || r.Types[0] != "audio/flac" {
		t.Errorf("types = %v", r.Types)
	}
	// "urls": false is an ANSWER, not an absence — hence the pointer.
	if r.URLs == nil || *r.URLs {
		t.Errorf("urls = %v, want a pointer to false", r.URLs)
	}

	out := Location{Path: filepath.Join(t.TempDir(), "config.json")}
	if err := Save(out, cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{`"id": "audio"`, `"Music"`, `"audio/ogg"`, `"urls": false`, `"disabled": true`} {
		if !strings.Contains(s, want) {
			t.Errorf("the rewritten file lost %s:\n%s", want, s)
		}
	}
	// A build with no roles list writes no key at all: the defaults are not the
	// user's business until they say otherwise.
	plain := Location{Path: filepath.Join(t.TempDir(), "config.json")}
	if err := Save(plain, Default()); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(plain.Path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "roles") {
		t.Errorf("an empty roles list was written anyway:\n%s", raw)
	}
}

// A key zen-def does not know is not merely ignored: the next settings change
// rewrites the file from the struct and the user's line is gone. So it is said
// out loud at load, before anything is lost.
func TestAnUnknownRolesKeyIsNamedBeforeItIsDropped(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, "config.json"),
		`{"roles":[{"id":"audio","mimes":["audio/flac"],"disabledd":true,"Label":"Music"}]}`)
	cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
	joined := strings.Join(notes, "\n")
	for _, want := range []string{`"mimes"`, `"disabledd"`, "dropped"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no note names %s:\n%s", want, joined)
		}
	}
	// A key that merely differs in case IS read (encoding/json matches
	// case-insensitively), so it must not be reported as unknown.
	if strings.Contains(joined, `"Label"`) {
		t.Errorf("a key zen-def understood was reported as unknown:\n%s", joined)
	}
	if len(cfg.Roles) != 1 || cfg.Roles[0].Label != "Music" {
		t.Errorf("the readable fields were not loaded: %+v", cfg.Roles)
	}
	if len(cfg.Roles[0].Types) != 0 {
		t.Errorf("mimes is not types, so nothing should have been read: %v", cfg.Roles[0].Types)
	}
}

// TestAnUnknownTopLevelKeyIsNamedBeforeItIsDropped is the same promise one
// level up. A key at the top of the file has exactly the fate of a misspelt key
// inside a `roles` entry — encoding/json ignores it and the next settings
// change rewrites the file from the struct — so it is named at startup too,
// and a key zen-def DOES know is never named.
func TestAnUnknownTopLevelKeyIsNamedBeforeItIsDropped(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, "config.json"),
		`{"zoom": 1.2, "scrol_speed": 6, "Themes": "dark", "theme": "dark", "rolez": []}`)
	cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
	joined := strings.Join(notes, "\n")
	for _, want := range []string{`"scrol_speed"`, `"Themes"`, `"rolez"`, "dropped"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no note names %s:\n%s", want, joined)
		}
	}
	// A key that is modelled is not a typo, even when the value still has to be
	// repaired: `theme` is known, "dark" is a legal palette.
	if strings.Contains(joined, `"zoom"`) || strings.Contains(joined, `"theme"`) {
		t.Errorf("a key zen-def knows was reported as unknown:\n%s", joined)
	}
	// One note per unknown key, and nothing else: no clamp, no repair.
	if len(notes) != 3 {
		t.Fatalf("%d notes, want one per unknown key:\n%s", len(notes), joined)
	}
	// And the keys that ARE known still loaded.
	if cfg.Zoom != 1.2 || cfg.Theme != ThemeDark {
		t.Errorf("the unknown keys disturbed the known ones: %+v", cfg)
	}
}

// TestAKnownKeyIsQuietIs the other half of the warning: a file that spells
// every key right, including the four behaviour keys, produces no note at all.
func TestAKnownKeyIsQuiet(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, "config.json"),
		`{"zoom": 1.2, "scroll_speed": 6, "theme": "dark",
		  "add_added_associations": false, "also_write_shadow": true,
		  "unset_dangling_on_remove": false, "pin_customised_first": false,
		  "roles": [{"id": "audio", "label": "Music", "urls": false}]}`)
	_, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
	if len(notes) != 0 {
		t.Errorf("a file that says only known keys produced notes: %v", notes)
	}
}

// TestUnknownKeyNotesAreDeterministic is the "sorted for determinism" half of
// unknownKeys: the same file, loaded twice, prints the same lines in the same
// order (a map walk would not).
func TestUnknownKeyNotesAreDeterministic(t *testing.T) {
	raw := []byte(`{"zed_no": 1, "alpha_no": 2, "roles": [{"id":"a","q":1,"p":2}]}`)
	first := strings.Join(unknownKeys(raw), "\n")
	for i := 0; i < 20; i++ {
		if got := strings.Join(unknownKeys(raw), "\n"); got != first {
			t.Fatalf("run %d disagrees with run 0:\n%s\n---\n%s", i, got, first)
		}
	}
	want := []string{`"alpha_no"`, `"zed_no"`, `"p"`, `"q"`}
	lines := strings.Split(first, "\n")
	if len(lines) != len(want) {
		t.Fatalf("%d notes, want %d:\n%s", len(lines), len(want), first)
	}
	for i, w := range want {
		if !strings.Contains(lines[i], w) {
			t.Errorf("note %d is %q, want it to name %s", i, lines[i], w)
		}
	}
}

// TestTheBehaviourKeysArePatchesNotCopies is rule 1 at the file level: absent
// answers with the shipped default and writes back nothing, while a said value
// — including a false one — comes back as itself through a Save.
func TestTheBehaviourKeysArePatchesNotCopies(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		bin := t.TempDir()
		write(t, filepath.Join(bin, fileName), `{"zoom": 1.2}`)
		cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
		if len(notes) != 0 {
			t.Fatalf("a file with only known keys needed no notes: %v", notes)
		}
		if !cfg.AddsAddedAssociations() || !cfg.UnsetsDanglingOnRemove() || !cfg.PinsCustomisedFirst() {
			t.Errorf("absent must answer with the shipped yes: %+v", cfg)
		}
		if cfg.AlsoWritesShadow() {
			t.Error("absent must answer with the shipped no for the shadow")
		}
		out := Location{Path: filepath.Join(t.TempDir(), fileName)}
		if err := Save(out, cfg); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(out.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range behaviourKeyNames {
			if strings.Contains(string(raw), k) {
				t.Errorf("a key the user never said was written into the file anyway (%s):\n%s", k, raw)
			}
		}
	})

	t.Run("said", func(t *testing.T) {
		bin := t.TempDir()
		write(t, filepath.Join(bin, fileName),
			`{"add_added_associations": false, "also_write_shadow": true,
			  "unset_dangling_on_remove": false, "pin_customised_first": false}`)
		cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
		if len(notes) != 0 {
			t.Fatalf("a legal file needed no notes: %v", notes)
		}
		if cfg.AddsAddedAssociations() || !cfg.AlsoWritesShadow() ||
			cfg.UnsetsDanglingOnRemove() || cfg.PinsCustomisedFirst() {
			t.Fatalf("the file's answers did not survive the load: %+v", cfg)
		}
		// …and survive the write, which is where a plain bool would lie: the
		// second Save of the session must not be the one that forgets them.
		out := Location{Path: filepath.Join(t.TempDir(), fileName)}
		if err := Save(out, cfg); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(out.Path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			`"add_added_associations": false`, `"also_write_shadow": true`,
			`"unset_dangling_on_remove": false`, `"pin_customised_first": false`,
		} {
			if !strings.Contains(string(raw), want) {
				t.Errorf("the rewritten file lost %s:\n%s", want, raw)
			}
		}
		again, notes, _ := LoadFrom(unrootedEnv(), filepath.Dir(out.Path), t.TempDir())
		if len(notes) != 0 || again.AddsAddedAssociations() != cfg.AddsAddedAssociations() ||
			again.AlsoWritesShadow() != cfg.AlsoWritesShadow() ||
			again.UnsetsDanglingOnRemove() != cfg.UnsetsDanglingOnRemove() ||
			again.PinsCustomisedFirst() != cfg.PinsCustomisedFirst() {
			t.Errorf("the file does not read back as it was written: %+v %v", again, notes)
		}
	})
}

// behaviourKeyNames is the four new keys, spelled as the file spells them.
var behaviourKeyNames = []string{
	"add_added_associations", "also_write_shadow",
	"unset_dangling_on_remove", "pin_customised_first",
}

// TestKnownKeySetsAreTheStructs is the drift guard the warning depends on.
// settingKeys and roleKeys decide what startup calls a typo, and the json tags
// of Config and Role decide what encoding/json can read; if the two lists
// disagree, either a correct line is warned about or a doomed one is not.
// Adding a key to a struct without registering it fails here — which is the
// point, and the failure message names the key.
func TestKnownKeySetsAreTheStructs(t *testing.T) {
	for _, c := range []struct {
		name string
		typ  reflect.Type
		have map[string]bool
	}{
		{"Config", reflect.TypeOf(Config{}), settingKeys},
		{"Role", reflect.TypeOf(Role{}), roleKeys},
	} {
		want := jsonKeys(c.typ)
		for k := range want {
			if !c.have[k] {
				t.Errorf("%s: the struct carries the json key %q but the known-key set does not, "+
					"so a correct settings line would be called a typo: add it to the map", c.name, k)
			}
		}
		for k := range c.have {
			if !want[k] {
				t.Errorf("%s: the known-key set names %q, which no field of %s has: "+
					"it would keep quiet about a key the next Save drops", c.name, k, c.name)
			}
		}
	}
}

// jsonKeys is every key a struct can be loaded from: the json tag's name
// (before any option), or the field's own name when it has no tag.
func jsonKeys(typ reflect.Type) map[string]bool {
	out := map[string]bool{}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.PkgPath != "" {
			continue // unexported: encoding/json cannot see it
		}
		tag, ok := f.Tag.Lookup("json")
		if !ok || tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			name = f.Name
		}
		out[name] = true
	}
	return out
}

// The keys that patch a decision the desktop or the box would otherwise make
// (theme_when_undetected, theme_files, icon_theme, extra_schemes, ui_density),
// the window's geometry, and the palette patch. Every one of them is tested as
// data: absent is the shipped answer and stays out of the file, a said value is
// kept, and an unsayable one is repaired with a note that quotes the spelling
// the file used.

func TestTheNewKeysArePatchesNotCopies(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, fileName), `{"zoom": 1.2}`)
	cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
	if len(notes) != 0 {
		t.Fatalf("a file with only known keys needed no notes: %v", notes)
	}
	// The accessors answer the shipped behaviour, which is today's behaviour.
	if cfg.WhenUndetected() != ThemeWhenUndetectedDefault || cfg.WhenUndetected() != "light" {
		t.Errorf("WhenUndetected() = %q, want the shipped light", cfg.WhenUndetected())
	}
	if cfg.DensityName() != DensityComfortable {
		t.Errorf("DensityName() = %q, want the shipped rhythm", cfg.DensityName())
	}
	if len(cfg.ThemeFiles) != 0 || cfg.IconTheme != "" || len(cfg.ExtraSchemes) != 0 || cfg.ThemeColors != nil {
		t.Errorf("absent keys are not empty: %+v", cfg)
	}
	out := Location{Path: filepath.Join(t.TempDir(), fileName)}
	if err := Save(out, cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range newKeyNames {
		if strings.Contains(string(raw), k) {
			t.Errorf("a key the user never said was written into the file anyway (%s):\n%s", k, raw)
		}
	}
}

// newKeyNames is every key added by this batch, spelled as the file spells them.
var newKeyNames = []string{
	"theme_when_undetected", "theme_files", "icon_theme", "extra_schemes",
	"ui_density", "theme_colors", "window_size", "window_min_size", "touch_target_dp",
}

func TestTheNewKeysSurviveTheFileVerbatim(t *testing.T) {
	bin := t.TempDir()
	typed := `{"theme_when_undetected": "dark", "theme_files": ["~/.config/other/settings.ini"],
	  "icon_theme": "Papirus", "extra_schemes": ["magnet", "x-scheme-handler/myapp", "magnet"],
	  "ui_density": "compact",
	  "window_size": [1280, 800], "window_min_size": [800, 600], "touch_target_dp": 36,
	  "theme_colors": {"bg": "#0d2235", "contrast_bg": "#FFC800"}}`
	write(t, filepath.Join(bin, fileName), typed)
	cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
	if len(notes) != 0 {
		t.Fatalf("a legal file needed no notes: %v", notes)
	}
	if cfg.WhenUndetected() != "dark" || cfg.DensityName() != "compact" || cfg.IconTheme != "Papirus" {
		t.Errorf("the words did not survive: %+v", cfg)
	}
	if len(cfg.ThemeFiles) != 1 || cfg.ThemeFiles[0] != "~/.config/other/settings.ini" {
		t.Errorf("theme_files = %v", cfg.ThemeFiles)
	}
	// The scheme list is stored EXACTLY as written, duplicates and all: the
	// normalisation is internal/ui's job, and a Save that tidied the user's
	// file would be a Save that rewrote lines nobody changed.
	if len(cfg.ExtraSchemes) != 3 || cfg.ExtraSchemes[1] != "x-scheme-handler/myapp" {
		t.Errorf("extra_schemes = %v, want the file's own three entries", cfg.ExtraSchemes)
	}
	if got := cfg.StartSize(); got != (Size{W: 1280, H: 800}) {
		t.Errorf("StartSize() = %+v", got)
	}
	if got := cfg.MinimumSize(); got != (Size{W: 800, H: 600}) {
		t.Errorf("MinimumSize() = %+v", got)
	}
	if got := cfg.FingerDP(); got != 36 {
		t.Errorf("FingerDP() = %d, want the file's 36", got)
	}
	if len(cfg.ThemeColors) != 2 || cfg.ThemeColors["contrast_bg"] != "#FFC800" {
		t.Errorf("theme_colors = %v, want the file's own spellings", cfg.ThemeColors)
	}

	// And back out again, unchanged: the round trip is what makes a hand-edited
	// value safe to keep.
	out := Location{Path: filepath.Join(t.TempDir(), fileName)}
	if err := Save(out, cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{
		`"theme_when_undetected": "dark"`, `"~/.config/other/settings.ini"`, `"Papirus"`,
		`"magnet"`, `"x-scheme-handler/myapp"`, `"ui_density": "compact"`,
		`"window_size": [`, `1280`, `800`, `"touch_target_dp": 36`,
		`"#0d2235"`, `"#FFC800"`, // the user's capitalisation, kept
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the rewritten file lost %s:\n%s", want, s)
		}
	}
	// A palette patch is a patch: writing the file back must not expand it into
	// the merged palette it produced.
	if strings.Contains(s, `"contrast_fg"`) || strings.Count(s, `"bg"`) > 1 {
		t.Errorf("theme_colors was expanded into a whole palette:\n%s", s)
	}
}

func TestTheNewWordKeysAreRepairedAndSaid(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, fileName),
		`{"theme_when_undetected": "papaya", "ui_density": "roomy"}`)
	cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
	if cfg.WhenUndetected() != ThemeWhenUndetectedDefault {
		t.Errorf("an unsayable colour became %q, want the shipped light", cfg.WhenUndetected())
	}
	if cfg.DensityName() != DensityDefault {
		t.Errorf("an unsayable rhythm became %q, want the shipped comfortable", cfg.DensityName())
	}
	joined := strings.Join(notes, "\n")
	for _, want := range []string{"theme_when_undetected", "papaya", "ui_density", "roomy"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no note names %s:\n%s", want, joined)
		}
	}
	if len(notes) != 2 {
		t.Errorf("%d notes, want one per repaired key: %v", len(notes), notes)
	}
	// Forgiving on the way in, canonical on the way out, like `theme`.
	bin2 := t.TempDir()
	write(t, filepath.Join(bin2, fileName), `{"theme_when_undetected": " Dark ", "ui_density": "COMPACT"}`)
	cfg2, notes2, _ := LoadFrom(unrootedEnv(), bin2, t.TempDir())
	if len(notes2) != 0 {
		t.Errorf("a spelled-differently-but-legal file needed notes: %v", notes2)
	}
	if cfg2.WhenUndetected() != "dark" || cfg2.DensityName() != "compact" {
		t.Errorf("normalisation failed: %+v", cfg2)
	}
}

// TestWindowSizeAbsentIsTheOldHardCodedNumbers pins the promise the README
// makes: the shipped pair is exactly what cmd/zen-def used to pass, so a build
// that never saw the file opens the same window.
func TestWindowSizeAbsentIsTheOldHardCodedNumbers(t *testing.T) {
	if got, want := WindowSizeDefault(), (Size{W: 1100, H: 720}); got != want {
		t.Errorf("WindowSizeDefault() = %+v, want the number main used to hard-code %+v", got, want)
	}
	if got, want := WindowMinSizeDefault(), (Size{W: 760, H: 480}); got != want {
		t.Errorf("WindowMinSizeDefault() = %+v, want %+v", got, want)
	}
	if TouchTargetDefault != 28 {
		t.Errorf("TouchTargetDefault = %d, want 28", TouchTargetDefault)
	}
	cfg, notes, _ := LoadFrom(unrootedEnv(), t.TempDir(), t.TempDir()) // no file at all
	if got := cfg.StartSize(); got != WindowSizeDefault() {
		t.Errorf("StartSize() = %+v, want the shipped %+v", got, WindowSizeDefault())
	}
	if got := cfg.MinimumSize(); got != WindowMinSizeDefault() {
		t.Errorf("MinimumSize() = %+v, want the shipped %+v", got, WindowMinSizeDefault())
	}
	if got := cfg.FingerDP(); got != 28 {
		t.Errorf("FingerDP() = %d, want 28", got)
	}
	if len(notes) != 0 {
		t.Errorf("an absent key produced notes: %v", notes)
	}
}

func TestWindowSizeIsClampedAndSaid(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, fileName),
		`{"window_size": [100, 100], "window_min_size": [99999, 99999], "touch_target_dp": 200}`)
	cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
	if got := cfg.StartSize(); got != (Size{W: WindowMinWidth, H: WindowMinHeight}) {
		t.Errorf("a too-small window became %+v, want clamped to the %dx%d floor", got, WindowMinWidth, WindowMinHeight)
	}
	if got := cfg.MinimumSize(); got != (Size{W: WindowMaxWidth, H: WindowMaxHeight}) {
		t.Errorf("a too-large minimum became %+v, want the ceiling", got)
	}
	if got := cfg.FingerDP(); got != TouchTargetMax {
		t.Errorf("FingerDP() = %d, want the %d ceiling", got, TouchTargetMax)
	}
	if len(notes) != 3 {
		t.Fatalf("%d notes, want one per clamped key: %v", len(notes), notes)
	}
	joined := strings.Join(notes, "\n")
	for _, k := range []string{"window_size", "window_min_size", "touch_target_dp"} {
		if !strings.Contains(joined, k) {
			t.Errorf("no note names %s:\n%s", k, joined)
		}
	}
}

// TestWindowSizeWrongShapeIsANoteNotACrashOrALoss: the file still means what it
// said about the OTHER keys, because a Size that cannot be read repairs itself
// instead of taking the whole settings file down with it.
func TestWindowSizeWrongShapeIsANoteNotACrashOrALoss(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, fileName),
		`{"zoom": 1.5, "window_size": "big", "window_min_size": [700], "touch_target_dp": "wide"}`)
	cfg, notes, _ := LoadFrom(unrootedEnv(), bin, t.TempDir())
	if cfg.Zoom != 1.5 {
		t.Errorf("the rest of the file was lost to a mistyped size: zoom = %v", cfg.Zoom)
	}
	if got := cfg.StartSize(); got != WindowSizeDefault() {
		t.Errorf(`"big" became %+v, want the shipped pair`, got)
	}
	if got := cfg.MinimumSize(); got != WindowMinSizeDefault() {
		t.Errorf("[700] became %+v, want the shipped pair", got)
	}
	if got := cfg.FingerDP(); got != TouchTargetDefault {
		t.Errorf(`"wide" became %d, want the shipped 28`, got)
	}
	joined := strings.Join(notes, "\n")
	for _, k := range []string{"window_size", "window_min_size", "touch_target_dp"} {
		if !strings.Contains(joined, k) {
			t.Errorf("no note names %s:\n%s", k, joined)
		}
	}
	// A repaired value writes back as the repair, never as the broken shape.
	out := Location{Path: filepath.Join(t.TempDir(), fileName)}
	if err := Save(out, cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out.Path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"big"`) || strings.Contains(string(raw), `"wide"`) {
		t.Errorf("the broken shapes were written back:\n%s", raw)
	}
}
