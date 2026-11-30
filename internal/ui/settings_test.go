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

// ------------------------------------------------------ the behaviour keys ---
//
// Four settings keys each set the STARTING ANSWER of a decision the user still
// makes per change: a checkbox in the plan dialog, the wizard, the removal
// card, and the order of the type list. Every key is tested the same three
// ways, and the first one is the important one:
//
//   - absent → the build behaves exactly as it did before the key existed;
//   - said → the shipped default is overridden (and "false" is an answer,
//     which is why the field is a *bool and not a bool);
//   - the key survives the write that the NEXT setting change performs.
//
// The promise in the other direction is kept too: a key nobody said must not
// appear in the file afterwards, because a saved default is a patch that turned
// into a copy of the build.

// settingsRel is the fixture's settings file: under ZENDEF_ROOT it is the only
// path config.searchPaths offers, so these tests exercise the production load
// and save without touching the developer's own.
const settingsRel = "home/user/.config/zen-def/config.json"

// assertKeyRoundTrip is the *bool promise: Ctrl+= rewrites the whole file from
// the struct, so a key the file named must come back with the same value, and a
// key it never named must stay missing.
func assertKeyRoundTrip(t *testing.T, f *fixture, m *Model, key, want string) {
	t.Helper()
	if !m.StepZoom(+1) {
		t.Fatal("Ctrl+= changed nothing, so no settings write happened")
	}
	raw, ok := readFile(t, f.path(settingsRel))
	if !ok {
		t.Fatalf("Ctrl+= wrote no settings file at %s", f.path(settingsRel))
	}
	present := strings.Contains(raw, `"`+key+`"`)
	if wantSeen := want != ""; present != wantSeen {
		t.Errorf("the rewritten file names %q = %v, want %v:\n%s", key, present, wantSeen, raw)
	}
	if want != "" && !strings.Contains(raw, want) {
		t.Errorf("the rewritten file no longer says %s:\n%s", want, raw)
	}
}

func TestAddAddedAssociationsIsTheCheckboxDefault(t *testing.T) {
	for _, c := range []struct {
		name, file string
		want       bool
	}{
		{"absent is the shipped yes (F24)", "", config.AddAddedAssociationsDefault},
		{"absent among other keys", `{"zoom": 1.1}`, config.AddAddedAssociationsDefault},
		{"false is an answer, not an absence", `{"add_added_associations": false}`, false},
		{"true says the shipped thing out loud", `{"add_added_associations": true}`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			if c.file != "" {
				f.write(settingsRel, c.file)
			}
			f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
			m := f.model(t)
			if m.AddAssocOn() != c.want {
				t.Fatalf("AddAssocOn() = %v, want %v", m.AddAssocOn(), c.want)
			}
			// The same default reaches the register wizard, which copies it.
			m.BeginWizard()
			if w := m.WizardData(); w == nil || w.AddAssoc != c.want {
				t.Fatalf("the wizard's checkbox = %+v, want AddAssoc %v", w, c.want)
			}
			m.WizardCancel()
			// And it reaches the bytes the plan would write.
			m.SetQuery("plain")
			m.Select(indexOfRowType(m.Rows(), "text/plain"))
			m.PickCandidate(candidateIndex(m.DetailData(), "miniapp.desktop"))
			m.BuildPlan()
			pl := m.Plan()
			if pl == nil {
				t.Fatalf("no plan: %v", m.PlanErr())
			}
			if got := strings.Contains(pl.Preview(), "[Added Associations]"); got != c.want {
				t.Errorf("the plan adds an [Added Associations] line = %v, want %v:\n%s",
					got, c.want, pl.Preview())
			}
			// A default is not a ban: the click still works, and wins.
			m.SetAddAssoc(!c.want)
			if m.AddAssocOn() != !c.want {
				t.Fatalf("the plan dialog's checkbox did not answer to the click: %v", m.AddAssocOn())
			}
			if got := strings.Contains(m.Plan().Preview(), "[Added Associations]"); got != !c.want {
				t.Errorf("after the click the plan says %v, want %v:\n%s",
					got, !c.want, m.Plan().Preview())
			}
			m.CancelPlan()
			want := ""
			if strings.Contains(c.file, "add_added_associations") {
				want = `"add_added_associations": ` + boolWord(c.want)
			}
			assertKeyRoundTrip(t, f, m, "add_added_associations", want)
		})
	}
}

func TestAlsoWriteShadowIsTheShadowCheckboxDefault(t *testing.T) {
	for _, c := range []struct {
		name, file string
		want       bool
	}{
		{"absent is the shipped no (D16/Q6)", "", config.AlsoWriteShadowDefault},
		{"false says the shipped thing out loud", `{"also_write_shadow": false}`, false},
		{"true spares the KDE user the second tick", `{"also_write_shadow": true}`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t).withDesktop("KDE")
			f.shadow("kde", "[Default Applications]\ntext/plain=kate.desktop\n")
			if c.file != "" {
				f.write(settingsRel, c.file)
			}
			m := f.model(t)
			if m.AlsoShadowOn() != c.want {
				t.Fatalf("AlsoShadowOn() = %v, want %v", m.AlsoShadowOn(), c.want)
			}
			// The register wizard copies the same starting answer.
			m.BeginWizard()
			if w := m.WizardData(); w == nil || w.AlsoShadow != c.want {
				t.Fatalf("the wizard's shadow checkbox = %+v, want AlsoShadow %v", w, c.want)
			}
			m.WizardCancel()
			// Still a per-change decision: the box in the dialog is the user's.
			m.SetAlsoShadow(!c.want)
			if m.AlsoShadowOn() != !c.want {
				t.Errorf("the shadow checkbox did not answer to the click: %v", m.AlsoShadowOn())
			}
			want := ""
			if strings.Contains(c.file, "also_write_shadow") {
				want = `"also_write_shadow": ` + boolWord(c.want)
			}
			assertKeyRoundTrip(t, f, m, "also_write_shadow", want)
		})
	}
}

func TestUnsetDanglingOnRemoveIsTheRemovalCheckboxDefault(t *testing.T) {
	for _, c := range []struct {
		name, file string
		want       bool
	}{
		{"absent is the shipped yes (F20)", "", config.UnsetDanglingOnRemoveDefault},
		{"false leaves the dangling defaults alone", `{"unset_dangling_on_remove": false}`, false},
		{"true says the shipped thing out loud", `{"unset_dangling_on_remove": true}`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			if c.file != "" {
				f.write(settingsRel, c.file)
			}
			f.registry("[Default Applications]\nx-scheme-handler/https=firefox.desktop\ntext/html=firefox.desktop\n")
			m := f.model(t)
			if err := m.BeginRemove("firefox.desktop"); err != nil {
				t.Fatalf("BeginRemove: %v", err)
			}
			r := m.RemovalData()
			if r == nil {
				t.Fatal("no removal dialog")
			}
			if m.UnsetDanglingOn() != c.want {
				t.Fatalf("UnsetDanglingOn() = %v, want %v", m.UnsetDanglingOn(), c.want)
			}
			// The plan must match the box it is previewing under.
			warns := strings.Contains(r.PlanText, "still point at")
			if warns == c.want {
				t.Errorf("the plan warns about dangling defaults = %v, want %v:\n%s", warns, !c.want, r.PlanText)
			}
			reg := f.path("home/user/.config/mimeapps.list")
			touches := false
			for _, w := range r.Plan.Writes {
				if w.Path == reg {
					touches = true
				}
			}
			if touches != c.want {
				t.Errorf("the plan edits the registry %v, want %v:\n%s", touches, c.want, r.PlanText)
			}
			// And the box is still the user's for this one removal.
			m.SetUnsetDangling(!c.want)
			if m.UnsetDanglingOn() != !c.want {
				t.Errorf("the removal checkbox did not answer to the click: %v", m.UnsetDanglingOn())
			}
			m.RemovalCancel()
			want := ""
			if strings.Contains(c.file, "unset_dangling_on_remove") {
				want = `"unset_dangling_on_remove": ` + boolWord(c.want)
			}
			assertKeyRoundTrip(t, f, m, "unset_dangling_on_remove", want)
		})
	}
}

func TestPinCustomisedFirstIsTheTypeListOrder(t *testing.T) {
	for _, c := range []struct {
		name, file string
		want       bool
	}{
		{"absent pins the customised rows", "", config.PinCustomisedFirstDefault},
		{"false leaves the database's own order", `{"pin_customised_first": false}`, false},
		{"true says the shipped thing out loud", `{"pin_customised_first": true}`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			if c.file != "" {
				f.write(settingsRel, c.file)
			}
			f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\nimage/png=miniapp.desktop\n")
			m := f.model(t)
			rows := m.RowsFor("")
			lastCustom, firstPlain := -1, len(rows)
			for i, r := range rows {
				switch {
				case r.Customised:
					lastCustom = i
				case firstPlain == len(rows):
					firstPlain = i
				}
			}
			if pinned := lastCustom < firstPlain; pinned != c.want {
				t.Errorf("customised rows pinned first = %v, want %v: %v", pinned, c.want, firstTypes(rows, 6))
			}
			want := ""
			if strings.Contains(c.file, "pin_customised_first") {
				want = `"pin_customised_first": ` + boolWord(c.want)
			}
			assertKeyRoundTrip(t, f, m, "pin_customised_first", want)
		})
	}
}

// TestTheModelIsToldAndNeverGoesAndReadsAgain is the seam of the load: the
// settings are ARGUMENTS. A Model handed a config that disagrees with the file
// sitting in its own fixture must wear what it was told, because the
// alternative — the model going and reading the file again — is a second load
// in one process, which can disagree with the first. The notes and the write
// target travel the same way.
func TestTheModelIsToldAndNeverGoesAndReadsAgain(t *testing.T) {
	f := newFixture(t)
	f.write(settingsRel, `{"zoom": 1.2, "theme": "dark"}`)
	given := config.Default()
	given.Zoom = 1.4
	m, err := NewModel(f.env(), given, config.Location{}, []string{"the load had something to say"})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.Zoom() != 1.4 {
		t.Errorf("Zoom() = %v, want the 1.4 this Model was handed (not the file's 1.2)", m.Zoom())
	}
	if m.ThemeName() != config.ThemeLight {
		t.Errorf("ThemeName() = %q, want the given auto over a desktop that says nothing", m.ThemeName())
	}
	notes := strings.Join(m.SettingsNotes(), "\n")
	mustContain(t, "the notes", notes, "the load had something to say")
	if p := m.SettingsPath(); p != "" {
		t.Errorf("SettingsPath() = %q, want the empty target this Model was handed, "+
			"not one it derived for itself", p)
	}
}

// boolWord is the spelling the JSON file, and the assertion, both use.
func boolWord(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
