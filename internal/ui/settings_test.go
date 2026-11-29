package ui

// The three settings, tested as data. The settings file is in the fixture tree
// (a rooted Env offers only that path), so these tests exercise the production
// load-and-save path without ever touching the developer's own settings.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if m.Zoom() != 0.7 {
		t.Fatalf("Zoom() = %v, want the floor 0.7", m.Zoom())
	}
	if m.StepZoom(-1) {
		t.Error("a zoom already at the floor reported another step down")
	}
	// A shortcut that does nothing must still answer, or it reads as broken.
	if !strings.Contains(m.Status().Text, "as small as zen-def goes") {
		t.Errorf("the floor went unannounced: %q", m.Status().Text)
	}
	if !m.ResetZoom() || m.Zoom() != 1.0 {
		t.Errorf("Ctrl+0 gave %v, want 1.0", m.Zoom())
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
	if m.Zoom() != 1.0 || m.ScrollSpeed() != 4.0 {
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
	if m.Zoom() != 2.4 {
		t.Errorf("zoom escaped the ceiling: %v", m.Zoom())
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
