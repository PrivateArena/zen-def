package ui

// The three settings, tested as data. The settings file is in the fixture tree
// (a rooted Env offers only that path), so these tests exercise the production
// load-and-save path without ever touching the developer's own settings.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/config"
)

// TestTextSizeComesFromFileAndGoesBackToFile is the whole promise: the file is
// the source of the size, a Ctrl+= changes it, and the file says so after.
func TestTextSizeComesFromFileAndGoesBackToFile(t *testing.T) {
	f := newFixture(t)
	rel := "home/user/.config/zen-def/config.json"
	f.write(rel, "{\n  \"zoom\": 1.2,\n  \"scroll_speed\": 7,\n  \"theme\": \"dark\"\n}\n")
	m := f.model(t)

	if m.Zoom() != 1.2 {
		t.Fatalf("Zoom() = %v, want the file's 1.2", m.Zoom())
	}
	if m.ScrollSpeed() != 7 {
		t.Fatalf("ScrollSpeed() = %v, want the file's 7", m.ScrollSpeed())
	}
	if !strings.Contains(strings.Join(m.SettingsNotes(), "\n"), "loaded from") {
		t.Errorf("the notes do not say which file was used: %v", m.SettingsNotes())
	}

	if !m.StepZoom(+1) {
		t.Fatal("Ctrl+= did not change the size")
	}
	if m.Zoom() != 1.3 {
		t.Errorf("Zoom() = %v, want 1.3", m.Zoom())
	}
	if !strings.Contains(m.Status().Text, "130%") {
		t.Errorf("the status line does not say the new size: %q", m.Status().Text)
	}
	assertFileContains(t, f.path(rel), `"zoom": 1.3`)

	// The saved file must still be loadable, or the second Ctrl+= of the
	// session would be the last one that ever worked.
	again := f.model(t)
	if again.Zoom() != 1.3 {
		t.Errorf("reloaded zoom = %v, want 1.3", again.Zoom())
	}
	if again.Dark() != true {
		t.Error("the theme written for one change must not forget the other")
	}
}

func TestCtrl0IsTheDesktopSizeAndCtrlMinusStopsAtTheFloor(t *testing.T) {
	f := newFixture(t)
	rel := "home/user/.config/zen-def/config.json"
	f.write(rel, `{"zoom": 0.75}`)
	m := f.model(t)

	for i := 0; i < 20; i++ {
		m.StepZoom(-1)
	}
	if m.Zoom() != config.ZoomMin {
		t.Fatalf("Zoom() = %v, want the floor %v", m.Zoom(), config.ZoomMin)
	}
	if m.StepZoom(-1) {
		t.Error("a zoom already at the floor reported another step down")
	}
	// A shortcut that does nothing must still answer, or it reads as broken.
	if !strings.Contains(m.Status().Text, "as small as zen-def goes") {
		t.Errorf("the floor went unannounced: %q", m.Status().Text)
	}
	if !m.ResetZoom() || m.Zoom() != config.ZoomDefault {
		t.Errorf("Ctrl+0 gave %v, want %v", m.Zoom(), config.ZoomDefault)
	}
	assertFileContains(t, f.path(rel), `"zoom": 1`)
	if m.ResetZoom() {
		t.Error("a second Ctrl+0 reported a change")
	}
	if !strings.Contains(m.Status().Text, "already the size the desktop asked for") {
		t.Errorf("the second Ctrl+0 went unannounced: %q", m.Status().Text)
	}
	assertFileContains(t, f.path(rel), `"zoom": 1`)
}

// TestTheFirstChangeWritesTheFileThatDidNotExist is the portable suite's first
// run: nothing to read, somewhere to write, and the notes say which.
func TestTheFirstChangeWritesTheFileThatDidNotExist(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	if m.Zoom() != config.ZoomDefault || m.ScrollSpeed() != config.ScrollSpeedDefault {
		t.Fatalf("with no file, defaults: zoom %v speed %v", m.Zoom(), m.ScrollSpeed())
	}
	if !strings.Contains(strings.Join(m.SettingsNotes(), "\n"), "no settings file") {
		t.Errorf("the notes do not say there was no file: %v", m.SettingsNotes())
	}
	if p := m.SettingsPath(); p == "" {
		t.Fatal("no write target")
	} else if !strings.HasPrefix(p, f.root) {
		t.Fatalf("write target %q is outside the fixture %q", p, f.root)
	}
	if !m.StepZoom(+1) {
		t.Fatal("Ctrl+= did not change the size")
	}
	if _, err := os.Stat(m.SettingsPath()); err != nil {
		t.Fatalf("the first change wrote nothing: %v", err)
	}
	if f2 := f.model(t); f2.Zoom() != 1.1 {
		t.Errorf("the created file does not hold the change: %v", f2.Zoom())
	}
}

func TestADesktopThatSaysDarkMakesTheWindowDark(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/kdeglobals", "[Colors:Window]\nBackgroundNormal=35,38,41\n")
	m := f.model(t)
	if m.ColourScheme() != "dark" {
		t.Fatalf("the desktop answer = %q, want dark", m.ColourScheme())
	}
	if !m.Dark() {
		t.Fatal("theme = auto with a dark desktop must be dark")
	}
}

func TestTheSettingOutranksTheDesktop(t *testing.T) {
	for _, c := range []struct {
		name string
		file string
		want bool
	}{
		{file: `{"theme": "light"}`, name: "light over a dark desktop", want: false},
		{file: `{"theme": "dark"}`, name: "dark over a light desktop", want: true},
		{file: `{"theme": "auto"}`, name: "auto over a light desktop", want: false},
		{file: `{"theme": "cobalt2"}`, name: "a dark profile over a light desktop", want: true},
		{file: `{"theme": "gray"}`, name: "a light profile over a dark desktop", want: false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.write("home/user/.config/zen-def/config.json", c.file)
			if m := f.model(t); m.Dark() != c.want {
				t.Errorf("Dark() = %v, want %v", m.Dark(), c.want)
			}
		})
	}
}

// TestThemeNameIsThePaletteInPlay is the name the frame paints with, which is
// what the notes and the status line quote back at the user: a profile is
// itself, and "auto" is whichever of light and dark the desktop answered.
func TestThemeNameIsThePaletteInPlay(t *testing.T) {
	for _, c := range []struct {
		name string
		desk string // a desktop setting: "" for none, "dark" for a dark one
		file string
		want string
	}{
		{name: "auto over a desktop that says nothing", desk: "", file: `{"theme": "auto"}`, want: config.ThemeLight},
		{name: "auto over a dark desktop", desk: "dark", file: `{"theme": "auto"}`, want: config.ThemeDark},
		{name: "no file at all", desk: "dark", file: "", want: config.ThemeDark},
		{name: "a named profile needs no desktop", desk: "", file: `{"theme": "cobalt2"}`, want: config.ThemeCobalt2},
		{name: "a named profile outranks the desktop", desk: "dark", file: `{"theme": "midnight"}`, want: config.ThemeMidnight},
		{name: "a typo is auto by the time the model sees it", desk: "dark", file: `{"theme": "papaya"}`, want: config.ThemeDark},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			if c.desk != "" {
				f.write("home/user/.config/kdeglobals", "[Colors:Window]\nBackgroundNormal=35,38,41\n")
			}
			if c.file != "" {
				f.write("home/user/.config/zen-def/config.json", c.file)
			}
			if got := f.model(t).ThemeName(); got != c.want {
				t.Errorf("ThemeName() = %q, want %q", got, c.want)
			}
		})
	}
}

// TestTheStartupNoteNamesThePalette is the no-magic promise: the stderr line
// says the palette it settled on, not just "dark", so a user who writes
// cobalt2 and wonders whether it was heard can read the answer.
func TestTheStartupNoteNamesThePalette(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/kdeglobals", "[Colors:Window]\nBackgroundNormal=35,38,41\n")
	f.write("home/user/.config/zen-def/config.json", `{"theme": "auto"}`)
	mustContain(t, "the startup note", strings.Join(f.model(t).SettingsNotes(), "\n"), "paints the dark palette")

	// The shipped configuration: a profile, and a desktop that keeps its answer
	// where zen-def will not look. A named profile asks nothing of the desktop, so
	// this is the only line that says the palette was heard at all.
	f2 := newFixture(t)
	f2.write("home/user/.config/zen-def/config.json", `{"theme": "cobalt2"}`)
	mustContain(t, "the note about a profile",
		strings.Join(f2.model(t).SettingsNotes(), "\n"), "theme = cobalt2 paints its own palette (dark)")
}

// TestRefreshReReadsTheDesktopAnswer is how a theme switch while zen-def is
// open gets heard: the app starts no watcher, so the Refresh button is the
// gesture, and it has to actually re-read.
func TestRefreshReReadsTheDesktopAnswer(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	if m.Dark() {
		t.Fatal("a fixture with no desktop settings is light")
	}
	f.write("home/user/.config/gtk-4.0/settings.ini", "[Settings]\ngtk-application-prefer-dark-theme=true\n")
	m.Refresh()
	if !m.Dark() {
		t.Fatal("Refresh did not pick up the desktop's new answer")
	}
}

func TestABrokenFileIsRepairedAndSaidOutLoud(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json", `{"zoom": 99, "theme": "bright"}`)
	m := f.model(t)
	if m.Zoom() != config.ZoomMax {
		t.Errorf("zoom escaped the ceiling: %v, want %v", m.Zoom(), config.ZoomMax)
	}
	if m.Dark() {
		t.Error("an unknown theme name must fall back to auto, not to dark")
	}
	notes := strings.Join(m.SettingsNotes(), "\n")
	for _, want := range []string{"zoom", "theme"} {
		if !strings.Contains(notes, want) {
			t.Errorf("no note about %s: %v", want, m.SettingsNotes())
		}
	}
}

// TestCtrlKeyMapping is the whole keyboard: the two spellings of each chord,
// the reset, and that the frame listens for exactly the keys the mapping acts
// on. The two lists live apart (one is the model's meaning, one is the filter
// set handed to Gio) and this is what keeps them from drifting.
func TestCtrlKeyMapping(t *testing.T) {
	want := map[string]struct {
		dir   int
		reset bool
	}{
		"=":   {dir: +1},
		"+":   {dir: +1},
		"-":   {dir: -1},
		"_":   {dir: -1},
		"0":   {reset: true},
		"A":   {},
		"Tab": {},
	}
	for name, w := range want {
		dir, reset := zoomShortcut(name)
		if dir != w.dir || reset != w.reset {
			t.Errorf("zoomShortcut(%q) = %d,%v want %d,%v", name, dir, reset, w.dir, w.reset)
		}
		registered := false
		for _, n := range zoomKeyNames {
			if n == name {
				registered = true
			}
		}
		moves := w.dir != 0 || w.reset
		if registered != moves {
			t.Errorf("%q: the frame registers it = %v but the mapping says it moves = %v", name, registered, moves)
		}
	}
}

// assertFileContains reads a file the test expects the model to have written.
func assertFileContains(t *testing.T, path, want string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if !strings.Contains(string(raw), want) {
		t.Fatalf("%s does not say %q:\n%s", filepath.Base(path), want, raw)
	}
}
