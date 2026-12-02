package ui

// The settings keys that answer a question the desktop or the box would
// otherwise answer badly: theme_when_undetected, theme_files, icon_theme,
// extra_schemes, ui_density, theme_colors. Every test writes the file into the
// rooted fixture and reads the Model's answer, so the production load path is
// the one under test and nothing of the developer's own desktop is involved.

import (
	"strings"
	"testing"

	"zen-def/internal/config"
	"zen-def/internal/mime"
)

// TestThemeWhenUndetectedPaintsWhatTheKeySays is the key's whole purpose: a
// desktop that keeps its answer in dconf (which zen-def will not read) gets the
// colour the file names, and the startup note says the key — not the desktop —
// decided.
func TestThemeWhenUndetectedPaintsWhatTheKeySays(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json", `{"theme": "auto", "theme_when_undetected": "dark"}`)
	m := f.model(t)
	if !m.Dark() {
		t.Error("theme_when_undetected = dark over a silent desktop must paint the dark palette")
	}
	if m.ThemeName() != config.ThemeDark {
		t.Errorf("ThemeName() = %q, want dark", m.ThemeName())
	}
	// The desktop is still honestly reported as silent: the note must never
	// credit GNOME's dconf with an answer zen-def never read.
	if m.ColourScheme() != "" {
		t.Errorf("ColourScheme() = %q, want the honest \"\"", m.ColourScheme())
	}
	notes := strings.Join(m.SettingsNotes(), "\n")
	for _, want := range []string{"theme_when_undetected = dark", "paints the dark window"} {
		if !strings.Contains(notes, want) {
			t.Errorf("the note does not say the key decided (%s):\n%s", want, notes)
		}
	}
}

// TestThemeWhenUndetectedNeverOutranksTheDesktop: the key answers ONLY when the
// probes say nothing, and an explicit `theme` outranks both.
func TestThemeWhenUndetectedNeverOutranksTheDesktop(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/kdeglobals", "[Colors:Window]\nBackgroundNormal=35,38,41\n") // dark
	f.write("home/user/.config/zen-def/config.json", `{"theme_when_undetected": "light"}`)
	m := f.model(t)
	if !m.Dark() {
		t.Error("a desktop that says dark must win over a light fallback")
	}
	if m.ColourScheme() != "dark" {
		t.Errorf("ColourScheme() = %q, want the desktop's own dark", m.ColourScheme())
	}
	if !strings.Contains(strings.Join(m.SettingsNotes(), "\n"), "the desktop's own settings say dark") {
		t.Errorf("the note does not credit the desktop:\n%s", strings.Join(m.SettingsNotes(), "\n"))
	}

	// And a named palette needs no answer from anybody.
	f2 := newFixture(t)
	f2.write("home/user/.config/zen-def/config.json", `{"theme": "cobalt2", "theme_when_undetected": "dark"}`)
	if got := f2.model(t).ThemeName(); got != config.ThemeCobalt2 {
		t.Errorf("ThemeName() = %q, want the named profile to outrank the key", got)
	}
}

// TestThemeWhenUndetectedBadValueIsRepairedAndSaid: the shipped answer is
// today's behaviour, so a typo lands there and says so.
func TestThemeWhenUndetectedBadValueIsRepairedAndSaid(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json", `{"theme_when_undetected": "midnight blue"}`)
	m := f.model(t)
	if m.Dark() {
		t.Error("an unsayable fallback must fall back to the shipped light")
	}
	notes := strings.Join(m.SettingsNotes(), "\n")
	for _, want := range []string{"theme_when_undetected", "light"} {
		if !strings.Contains(notes, want) {
			t.Errorf("no note about %s:\n%s", want, notes)
		}
	}
}

// TestThemeFilesIsAskedBeforeTheBuiltInCandidates is the ordering promise: the
// file the user names answers with the same two keys, and the built-in
// candidate that would have answered first is now second.
func TestThemeFilesIsAskedBeforeTheBuiltInCandidates(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/gtk-4.0/settings.ini", "[Settings]\ngtk-theme-name=Adwaita-light\n")
	f.write("home/user/dotfiles/gtk-settings.ini", "[Settings]\ngtk-application-prefer-dark-theme=true\n")
	f.write("home/user/.config/zen-def/config.json",
		`{"theme_files": ["~/dotfiles/gtk-settings.ini"]}`)
	m := f.model(t)
	if !m.Dark() {
		t.Fatal("the named file must outvote the built-in candidate")
	}
	if m.ColourScheme() != "dark" {
		t.Errorf("ColourScheme() = %q, want the named file detected as dark", m.ColourScheme())
	}

	// Without the key, the same tree gives the same answer it always gave.
	f2 := newFixture(t)
	f2.write("home/user/.config/gtk-4.0/settings.ini", "[Settings]\ngtk-theme-name=Adwaita-light\n")
	f2.write("home/user/dotfiles/gtk-settings.ini", "[Settings]\ngtk-application-prefer-dark-theme=true\n")
	if f2.model(t).Dark() {
		t.Error("a file nobody named must not change the answer")
	}
}

// TestThemeFilesCannotReachOutsideTheFixture is the rooted promise, asserted
// honestly: under ZENDEF_ROOT a path is RE-ROOTED, not refused — so the real
// file outside the tree is never opened, and the same path inside the tree is.
func TestThemeFilesCannotReachOutsideTheFixture(t *testing.T) {
	const rel = "etc/xdg/alt/gtk-3.0/settings.ini"
	const abs = "/etc/xdg/alt/gtk-3.0/settings.ini"
	f := newFixture(t)
	f.write("home/user/.config/gtk-4.0/settings.ini", "[Settings]\ngtk-theme-name=Adwaita-light\n")
	f.write("home/user/.config/zen-def/config.json", `{"theme_files": ["`+abs+`"]}`)
	// The tree holds NO etc/xdg/alt file: the absolute path was re-rooted into
	// the fixture, where nothing answers, and the built-in light candidate does.
	if m := f.model(t); m.Dark() {
		t.Fatal("a rooted probe reached a file the fixture does not contain")
	}
	// The very same entry, with the file where the rooted probe actually looked.
	f.write(rel, "[Settings]\ngtk-application-prefer-dark-theme=true\n")
	if m := f.model(t); !m.Dark() {
		t.Fatalf("the re-rooted %s was not read: ColourScheme=%q", abs, m.ColourScheme())
	}
}

// TestIconThemeOverrideWinsOverDetection is the key spent on the real lookup:
// the desktop's GTK settings name one theme, the file names another, and the
// same Icon= value resolves in the NAMED theme.
func TestIconThemeOverrideWinsOverDetection(t *testing.T) {
	// One icon name, both themes, so only the choice of theme can decide.
	const iconRel = "48x48/apps/miniapp.png"
	f := newFixture(t)
	f.write("home/user/.config/gtk-4.0/settings.ini", "[Settings]\ngtk-icon-theme-name=alpha\n")
	f.write("usr/share/icons/alpha/"+iconRel, "alpha")
	f.write("usr/share/icons/Papirus/"+iconRel, "papirus")
	f.write("home/user/.config/zen-def/config.json", `{"icon_theme": "Papirus"}`)
	// Both themes need an index.theme for the note to consider them installed.
	f.write("usr/share/icons/alpha/index.theme", "[Icon Theme]\nName=alpha\n")
	f.write("usr/share/icons/Papirus/index.theme", "[Icon Theme]\nName=Papirus\n")

	_, path := f.model(t).IconFor("miniapp.desktop", 48)
	if want := f.path("usr/share/icons/Papirus/" + iconRel); path != want {
		t.Fatalf("IconFor = %q, want the overridden theme's %q", path, want)
	}

	// Detection, untouched: the same tree without the key resolves alpha.
	f2 := newFixture(t)
	f2.write("home/user/.config/gtk-4.0/settings.ini", "[Settings]\ngtk-icon-theme-name=alpha\n")
	f2.write("usr/share/icons/alpha/"+iconRel, "alpha")
	f2.write("usr/share/icons/Papirus/"+iconRel, "papirus")
	m2 := f2.model(t)
	_, path = m2.IconFor("miniapp.desktop", 48)
	if want := f2.path("usr/share/icons/alpha/" + iconRel); path != want {
		t.Fatalf("IconFor = %q, want the detected theme's %q", path, want)
	}
	// And no note about a theme nobody named.
	if n := strings.Join(m2.SettingsNotes(), "\n"); strings.Contains(n, "not an installed icon theme") {
		t.Errorf("an absent icon_theme produced a note:\n%s", n)
	}
}

// TestIconThemeOverrideThatNamesNothingIsSaidAndStillRenders: a bogus name is a
// note that names the directories, and a window that still lists its apps with
// letter badges rather than a crash or an empty pane.
func TestIconThemeOverrideThatNamesNothingIsSaidAndStillRenders(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json", `{"icon_theme": "Papirus-Lies"}`)
	m := f.model(t)

	notes := strings.Join(m.SettingsNotes(), "\n")
	for _, want := range []string{"Papirus-Lies", "index.theme", "icons"} {
		if !strings.Contains(notes, want) {
			t.Errorf("the icon note does not name %s:\n%s", want, notes)
		}
	}
	if !strings.Contains(notes, f.path("usr/share/icons")) {
		t.Errorf("the note names no directory that was searched:\n%s", notes)
	}
	// It still renders: the icon resolves nowhere, which is the letter badge's
	// own cue, and the badge itself is a function of the id, not of the theme.
	raw, path := m.IconFor("miniapp.desktop", 24)
	if raw == "" || path != "" {
		t.Errorf("IconFor = (%q, %q), want the raw name and no path", raw, path)
	}
	if letterFor(raw) == "" {
		t.Error("a missing theme left the badge with no letter to draw")
	}
	if len(m.Apps()) == 0 {
		t.Error("the catalog vanished over a bad icon theme")
	}
}

// TestExtraSchemesSeedTheUniverse is `extra_schemes`: with or without the
// prefix, de-duplicated, a row with the status a scheme handler has, and still
// a row after the async universe (re-seeded from the roles) has landed.
func TestExtraSchemesSeedTheUniverse(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/html=firefox.desktop\n")
	f.write("home/user/.config/zen-def/config.json",
		`{"extra_schemes": ["zenplay", "x-scheme-handler/zenplay", "x-scheme-handler/zenradio", "not a type"]}`)
	m := f.model(t)

	// The seed itself: two spellings of one scheme are one entry, the prefixed
	// spelling wins, and an entry that is not a type is still handed to the
	// loader (which reports it) rather than dropped here — internal/mime owns
	// what a type is.
	seed := m.ExtraSchemes()
	if len(seed) != 3 {
		t.Fatalf("seed = %v, want zenplay, zenradio and the unusable one", seed)
	}
	if seed[0] != "x-scheme-handler/zenplay" {
		t.Errorf("seed[0] = %q, want the normalised spelling of the bare name", seed[0])
	}
	if got := m.db.Status("x-scheme-handler/zenplay"); got != mime.SchemeOnly {
		t.Errorf("Status(zenplay) = %v, want SchemeOnly", got)
	}
	rows := m.RowsFor("")
	if n := len(rowsOfType(rows, "x-scheme-handler/zenplay")); n != 1 {
		t.Errorf("%d zenplay rows, want exactly one (the two spellings are one type)", n)
	}
	if findRow(rows, "x-scheme-handler/zenradio") == nil {
		t.Errorf("zenradio is not a row: %v", rowTypes(rows)[:20])
	}
	// A search finds it: the seed is in the index, not only in the universe.
	if findRow(m.RowsFor("zenplay"), "x-scheme-handler/zenplay") == nil {
		t.Error(`RowsFor("zenplay") lost the seeded scheme`)
	}
	// A role filter narrows the list to its own bundle, and clearing it must
	// not have eaten the seed either.
	m.ChooseRole("web-browser")
	if m.RowsFor("zenplay") == nil {
		t.Error("a role query returned nothing at all")
	}
	m.ClearRole()
	if findRow(m.RowsFor("zenplay"), "x-scheme-handler/zenplay") == nil {
		t.Error("the seeded scheme did not survive a role search")
	}

	// The refusal is said: a name that is not a type gets a note, not a crash.
	joined := strings.Join(m.SettingsNotes(), "\n")
	for _, b := range m.Banners() {
		joined += "\n" + b.Text
	}
	if !strings.Contains(joined, "not a type") {
		t.Errorf("no note names the unusable entry:\n%s", joined)
	}
}

func TestExtraSchemesEmptyEntryIsANoteNotACrash(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json", `{"extra_schemes": ["ok-scheme", "", "  "]}`)
	m := f.model(t) // the crash half of the promise is that this returns at all
	notes := strings.Join(m.SettingsNotes(), "\n")
	if !strings.Contains(notes, "extra_schemes entry #2 is empty") {
		t.Errorf("the empty entry went unmentioned:\n%s", notes)
	}
	if findRow(m.RowsFor(""), "x-scheme-handler/ok-scheme") == nil {
		t.Error("the good entry was lost with the empty one")
	}
}

// TestTheNoteNamesTheFileThatAnswered is the `theme_files` half of the
// no-magic promise: "the desktop says dark" is only useful if the user can see
// WHICH file was believed — theirs, or the one zen-def guessed.
func TestTheNoteNamesTheFileThatAnswered(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/gtk-4.0/settings.ini", "[Settings]\ngtk-theme-name=Adwaita-dark\n")
	note := strings.Join(f.model(t).SettingsNotes(), "\n")
	if !strings.Contains(note, f.path("home/user/.config/gtk-4.0/settings.ini")) {
		t.Errorf("the note does not name the file that answered:\n%s", note)
	}

	// And when the user names their own file, that is the path in the note.
	f2 := newFixture(t)
	f2.write("home/user/dotfiles/gtk-settings.ini", "[Settings]\ngtk-theme-name=Yaru-dark\n")
	f2.write("home/user/.config/gtk-4.0/settings.ini", "[Settings]\ngtk-theme-name=Adwaita-dark\n")
	f2.write("home/user/.config/zen-def/config.json", `{"theme_files": ["~/dotfiles/gtk-settings.ini"]}`)
	note = strings.Join(f2.model(t).SettingsNotes(), "\n")
	if !strings.Contains(note, f2.path("home/user/dotfiles/gtk-settings.ini")) {
		t.Errorf("the note does not credit the named file:\n%s", note)
	}
}

// TestPropagateCarriesTheRhythmIs the density half of the hand-off: the frame
// decides once and the widgets that spend a rhythm are given it — and the ones
// that spend none are not given a field to disagree with.
func TestPropagateCarriesTheRhythm(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json", `{"ui_density": "compact"}`)
	m := f.model(t)
	u := &UI{m: m, icons: newIconCache(), entry: newEntryDialog()}
	pal, d := u.style()
	u.propagate(pal, d)
	if pal != m.palette() || d != m.Density() {
		t.Error("the frame's style is not the model's decision")
	}
	for name, got := range map[string]density{
		"the frame":      u.dens,
		"the types tab":  u.types.dens,
		"the apps tab":   u.apps.dens,
		"the icon cache": u.icons.dens,
	} {
		if got.name != config.DensityCompact {
			t.Errorf("%s was handed %q, want the model's compact rhythm", name, got.name)
		}
	}
	// A palette-only change must not lose the rhythm, and vice versa: both are
	// re-read from the model on every sync.
	u.propagate(palNamed(config.ThemeHighContrast), defaultDensity())
	if u.types.dens.name != config.DensityComfortable {
		t.Error("propagate lost the rhythm it was given")
	}
}
