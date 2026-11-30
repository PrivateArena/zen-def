package xdg

// ColourScheme is a hint read from files the desktop writes, so the tests are
// fixture trees: one temp root, one kdeglobals or settings.ini inside it, and
// the rooted Env reading it. Nothing here may look at the developer's own
// theme, which is why fixtureEnv injects the environment instead of reading
// the process one.

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestColourSchemeSilentWhenNothingSays(t *testing.T) {
	root := t.TempDir()
	e := fixtureEnv(t, map[string]string{}, root)
	if got := e.ColourScheme(); got != "" {
		t.Errorf("an empty fixture answered %q, want the honest \"\"", got)
	}
}

func TestColourSchemeFromTheKDEColourTable(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{
			name: "plasma 6 dark window background",
			body: "[Appearance]\nColorScheme=Breeze Next\n[Colors:Window]\nBackgroundNormal=35,38,41\nForegroundNormal=252,252,252\n",
			want: ColourDark,
		},
		{
			name: "plasma light window background",
			body: "[Colors:Window]\nBackgroundNormal=239,240,241\n",
			want: ColourLight,
		},
		{
			name: "the colour table outranks a scheme name that does not say dark",
			body: "[General]\nColorScheme=Breeze Night\n[Colors:View]\nBackgroundNormal=23,25,26\n",
			want: ColourDark,
		},
		{
			name: "spaces and the old pattern spelling",
			body: "[Colors:Window]\nBackgroundNormal=42, 45, 48:252,252,252\n",
			want: ColourDark,
		},
		{
			name: "a name is still an answer when there is no table",
			body: "[General]\nColorScheme=Breeze Dark\n",
			want: ColourDark,
		},
		{
			name: "the icon theme is not the colour theme",
			body: "[Icons]\nTheme=breeze-dark\n[General]\nColorScheme=Breeze Light\n",
			want: ColourLight,
		},
		{
			name: "an unparseable colour is not an answer",
			body: "[Colors:Window]\nBackgroundNormal=window\n",
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			mustFile(t, filepath.Join(root, "/home/u/.config", "kdeglobals"), c.body)
			if got := fixtureEnv(t, map[string]string{}, root).ColourScheme(); got != c.want {
				t.Errorf("ColourScheme() = %q, want %q", got, c.want)
			}
		})
	}
}

func TestColourSchemeFromTheGTKSettings(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"prefer-dark is the explicit answer", "[Settings]\ngtk-application-prefer-dark-theme=true\n", ColourDark},
		{"yes and 1 mean the same", "[Settings]\ngtk-application-prefer-dark-theme=1\n", ColourDark},
		{"a dark theme name without the switch", "[Settings]\ngtk-theme-name=Adwaita-dark\n", ColourDark},
		{"the light theme says light", "[Settings]\ngtk-application-prefer-dark-theme=false\ngtk-theme-name=Adwaita:light\n", ColourLight},
		{"prefer-dark false, name dark: the name wins", "[Settings]\ngtk-application-prefer-dark-theme=false\ngtk-theme-name=Yaru-dark\n", ColourDark},
		{"a theme that says neither", "[Settings]\ngtk-theme-name=Adwaita\n", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			mustFile(t, filepath.Join(root, "/home/u/.config", "gtk-3.0", "settings.ini"), c.body)
			if got := fixtureEnv(t, map[string]string{}, root).ColourScheme(); got != c.want {
				t.Errorf("ColourScheme() = %q, want %q", got, c.want)
			}
		})
	}
}

// TestColourSchemeNewestGTKWins documents the decision gtkSettingsSubdirs
// owns: the GTK settings files are read NEWEST TOOLKIT FIRST, and the first
// file that speaks answers — a GTK4-era desktop writes gtk-4.0/settings.ini,
// and a stale gtk-3.0 settings.ini must not outvote it. (The old order put
// gtk-3.0 first while this test's name claimed the newest won; the two
// disagreeing cases below are what the name always meant.)
func TestColourSchemeNewestGTKWins(t *testing.T) {
	t.Run("gtk-4.0 light outvotes a stale gtk-3.0 dark", func(t *testing.T) {
		root := t.TempDir()
		cfg := filepath.Join(root, "/home/u/.config")
		mustFile(t, filepath.Join(cfg, "gtk-3.0", "settings.ini"), "[Settings]\ngtk-application-prefer-dark-theme=true\n")
		mustFile(t, filepath.Join(cfg, "gtk-4.0", "settings.ini"), "[Settings]\ngtk-theme-name=Adwaita-light\n")
		if got := fixtureEnv(t, map[string]string{}, root).ColourScheme(); got != ColourLight {
			t.Fatalf("ColourScheme() = %q, want %q: the gtk-4.0 file must answer", got, ColourLight)
		}
	})
	t.Run("gtk-4.0 dark wins over a gtk-3.0 theme that says neither", func(t *testing.T) {
		root := t.TempDir()
		cfg := filepath.Join(root, "/home/u/.config")
		mustFile(t, filepath.Join(cfg, "gtk-3.0", "settings.ini"), "[Settings]\ngtk-theme-name=Adwaita\n")
		mustFile(t, filepath.Join(cfg, "gtk-4.0", "settings.ini"), "[Settings]\ngtk-application-prefer-dark-theme=true\n")
		if got := fixtureEnv(t, map[string]string{}, root).ColourScheme(); got != ColourDark {
			t.Fatalf("ColourScheme() = %q, want %q", got, ColourDark)
		}
	})
	t.Run("gtk-3.0 still answers when gtk-4.0 has no file", func(t *testing.T) {
		root := t.TempDir()
		cfg := filepath.Join(root, "/home/u/.config")
		mustFile(t, filepath.Join(cfg, "gtk-3.0", "settings.ini"), "[Settings]\ngtk-theme-name=Adwaita-dark\n")
		if got := fixtureEnv(t, map[string]string{}, root).ColourScheme(); got != ColourDark {
			t.Fatalf("ColourScheme() = %q, want %q (fallback order intact)", got, ColourDark)
		}
	})
}

func TestColourSchemeFromXfce(t *testing.T) {
	root := t.TempDir()
	mustFile(t, filepath.Join(root, "/home/u/.config", "xfce4", "xfconf", "xfce-perchannel-xml", "xsettings.xml"),
		`<?xml version="1.0"?>
<channel name="xsettings" version="4.0">
  <property name="Gtk" type="map">
    <property name="ThemeName" type="string" value="Adwaita"/>
    <property name="ApplicationPreferDarkTheme" type="bool" value="true"/>
  </property>
</channel>
`)
	if got := fixtureEnv(t, map[string]string{}, root).ColourScheme(); got != ColourDark {
		t.Fatalf("ColourScheme() = %q, want %q", got, ColourDark)
	}
	// The property name is matched, not the word "dark" anywhere in the file.
	mustFile(t, filepath.Join(root, "/home/u/.config", "xfce4", "xfconf", "xfce-perchannel-xml", "xsettings.xml"),
		`<property name="ThemeName" type="string" value="dark-but-not-dark-mode"/>`)
	if got := fixtureEnv(t, map[string]string{}, root).ColourScheme(); got != "" {
		t.Fatalf("ColourScheme() = %q, want \"\" (no dark-mode property)", got)
	}
}

func TestColourSchemeFallsBackToTheEnvironment(t *testing.T) {
	root := t.TempDir()
	if got := fixtureEnv(t, map[string]string{"GTK_THEME": "Adwaita:dark"}, root).ColourScheme(); got != ColourDark {
		t.Errorf("GTK_THEME ignored: %q", got)
	}
	// …but only when the files are silent: a stale shell line must not
	// outvote the desktop's own current answer.
	mustFile(t, filepath.Join(root, "/home/u/.config", "kdeglobals"),
		"[Colors:Window]\nBackgroundNormal=239,240,241\n")
	if got := fixtureEnv(t, map[string]string{"GTK_THEME": "Adwaita:dark"}, root).ColourScheme(); got != ColourLight {
		t.Errorf("kdeglobals lost to $GTK_THEME: %q", got)
	}
}

// TestIsDarkRGBisTheOneRule pins item 6: the dark/light line is ONE threshold
// (DarkLuminance) and ONE weighted sum (Luminance), and classifyRGB answers
// through them. The cases sit deliberately close to the boundary and to
// weight-sensitive colours so a re-forked 150 or a re-typed {0.299,0.587,
// 0.114} cannot hide. ui.onColor has the same check from its side.
func TestIsDarkRGBisTheOneRule(t *testing.T) {
	cases := []struct {
		r, g, b uint8
		dark    bool
	}{
		{0, 0, 0, true},
		{255, 255, 255, false},
		{150, 150, 150, true},  // luma exactly at the line: still dark
		{151, 151, 151, false}, // one above: light
		{0, 252, 60, false},    // luma 154.7: only the Rec.601 weights say light
		{0, 255, 0, true},      // pure green sits just under the line (149.7)
		{35, 38, 41, true},     // Breeze Dark's window background
		{239, 240, 241, false}, // Breeze Light's window background
	}
	for _, c := range cases {
		if got := IsDarkRGB(c.r, c.g, c.b); got != c.dark {
			t.Errorf("IsDarkRGB(%d,%d,%d) = %v, want %v", c.r, c.g, c.b, got, c.dark)
		}
		want := ColourLight
		if c.dark {
			want = ColourDark
		}
		if got, ok := classifyRGB(fmt.Sprintf("%d,%d,%d", c.r, c.g, c.b)); !ok || got != want {
			t.Errorf("classifyRGB diverged from IsDarkRGB on (%d,%d,%d): %q %v, want %q",
				c.r, c.g, c.b, got, ok, want)
		}
	}
}

// The two settings-file answers the colour probe can be given: the colour to
// wear when no probe says anything (theme_when_undetected) and the settings
// files to ask before the built-in candidates (theme_files). Both arrive as
// arguments to ProbeColour, and both are tested against a fixture tree, never
// against the developer's own desktop.

func TestProbeColourFallbackAnswersOnlyWhenNothingSays(t *testing.T) {
	root := t.TempDir()
	e := fixtureEnv(t, map[string]string{}, root)

	// Undetected + a fallback: the fallback is the answer, and the probe still
	// says the desktop itself said nothing (that is what the note quotes).
	got := e.ProbeColour(ColourOptions{WhenUndetected: ColourDark})
	if got.Colour != ColourDark || got.Detected != "" || got.Source != "" {
		t.Fatalf("ProbeColour = %+v, want Colour=dark, Detected=\"\", Source=\"\"", got)
	}
	// No fallback: exactly the answer ColourScheme has always given.
	if s := e.ProbeColour(ColourOptions{}); s.Colour != "" || s.Detected != "" {
		t.Fatalf("the no-options probe changed today's silence: %+v", s)
	}
	// A fallback that is not a colour is not an answer either.
	if s := e.ProbeColour(ColourOptions{WhenUndetected: "papaya"}); s.Colour != "" {
		t.Errorf("a nonsense fallback answered %q, want the silence preserved", s.Colour)
	}
}

func TestProbeColourDesktopOutranksTheFallback(t *testing.T) {
	root := t.TempDir()
	mustFile(t, filepath.Join(root, "/home/u/.config", "kdeglobals"),
		"[Colors:Window]\nBackgroundNormal=35,38,41\n") // dark

	got := fixtureEnv(t, map[string]string{}, root).ProbeColour(ColourOptions{WhenUndetected: ColourLight})
	if got.Detected != ColourDark || got.Colour != ColourDark {
		t.Fatalf("ProbeColour = %+v, want the KDE table to win over a light fallback", got)
	}
	if got.Source == "" {
		t.Error("a detected answer names no source file")
	}
	// ColourScheme keeps answering the desktop's own value, fallback or not.
	if s := fixtureEnv(t, map[string]string{}, root).ColourScheme(); s != ColourDark {
		t.Errorf("ColourScheme() = %q, want dark and no knowledge of the key", s)
	}
}

// TestProbeColourThemeFileWinsOverTheBuiltInCandidate is the whole promise of
// `theme_files`: the file the user named is asked with the same two keys,
// BEFORE the ones zen-def guessed, and the first file that speaks still wins.
func TestProbeColourThemeFileWinsOverTheBuiltInCandidate(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "/home/u/.config")
	// The built-in candidate zen-def would read (and would read first without
	// the key): an explicit light answer.
	mustFile(t, filepath.Join(cfg, "gtk-4.0", "settings.ini"), "[Settings]\ngtk-theme-name=Adwaita-light\n")
	// The file the settings file names: a dark answer, in a directory the
	// probe has never heard of (a non-standard XDG_CONFIG_DIRS shape).
	mustFile(t, filepath.Join(root, "/etc/xdg-alt/gtk-3.0/settings.ini"),
		"[Settings]\ngtk-application-prefer-dark-theme=true\n")

	e := fixtureEnv(t, map[string]string{}, root)
	got := e.ProbeColour(ColourOptions{ExtraFiles: []string{"/etc/xdg-alt/gtk-3.0/settings.ini"}})
	if got.Colour != ColourDark || got.Detected != ColourDark {
		t.Fatalf("ProbeColour = %+v, want the named file to answer dark before gtk-4.0 says light", got)
	}
	if want := filepath.Join(root, "/etc/xdg-alt/gtk-3.0/settings.ini"); got.Source != want {
		t.Errorf("Source = %q, want the named file %q", got.Source, want)
	}
	// Without the key, the same Env gives the same answer it gave before: the
	// built-in light candidate, and nothing else.
	if s := e.ColourScheme(); s != ColourLight {
		t.Errorf("ColourScheme() = %q, want the untouched gtk-4.0 answer", s)
	}
}

// TestProbeColourThemeFileIsSpelledOnceTheUserMeansIt: a "~/…" path is the
// Env's HOME, and a bare list entry keeps working in the order the file gave.
func TestProbeColourThemeFileHomeRelative(t *testing.T) {
	root := t.TempDir()
	mustFile(t, filepath.Join(root, "/home/u/dotfiles/settings.ini"), "[Settings]\ngtk-theme-name=Yaru-dark\n")
	mustFile(t, filepath.Join(root, "/home/u/.config", "gtk-4.0", "settings.ini"), "[Settings]\ngtk-theme-name=Adwaita-light\n")

	e := fixtureEnv(t, map[string]string{}, root) // fixture HOME is /home/u
	if got := e.ProbeColour(ColourOptions{ExtraFiles: []string{"~/dotfiles/settings.ini"}}); got.Colour != ColourDark {
		t.Fatalf("ProbeColour = %+v, want ~/dotfiles/settings.ini to answer dark", got)
	}
	// A named file that says nothing does not end the search: the built-in
	// candidate still gets its turn (first file THAT SPEAKS wins).
	if got := e.ProbeColour(ColourOptions{ExtraFiles: []string{"~/nowhere.ini"}}); got.Colour != ColourLight {
		t.Fatalf("ProbeColour = %+v, want the built-in light candidate to answer", got)
	}
	// Blank and repeated entries cost nothing.
	if got := e.ProbeColour(ColourOptions{ExtraFiles: []string{"", "~/dotfiles/settings.ini", "  "}}); got.Colour != ColourDark {
		t.Fatalf("ProbeColour = %+v, want the blanks ignored", got)
	}
}

// TestProbeColourThemeFileCannotReachOutsideTheRoot is the honest rooted
// promise: under ZENDEF_ROOT every path is re-rooted (ResolvePath), so naming a
// real absolute file outside the fixture reads <root>/<that path> — a file the
// fixture does not have. The real one is never opened.
func TestProbeColourThemeFileCannotReachOutsideTheRoot(t *testing.T) {
	root := t.TempDir()
	// A file that exists for real, OUTSIDE the fixture, saying dark.
	outside := filepath.Join(t.TempDir(), "gtk", "settings.ini")
	mustFile(t, outside, "[Settings]\ngtk-application-prefer-dark-theme=true\n")

	e := fixtureEnv(t, map[string]string{}, root)
	if got := e.ProbeColour(ColourOptions{ExtraFiles: []string{outside}}); got.Colour != "" {
		t.Fatalf("ProbeColour = %+v: a rooted probe read %s, which lives outside %s", got, outside, root)
	}
	// The same entry, copied to where the rooted probe actually looked, speaks:
	// the path was re-rooted, not refused.
	mustFile(t, filepath.Join(root, outside), "[Settings]\ngtk-application-prefer-dark-theme=true\n")
	if got := e.ProbeColour(ColourOptions{ExtraFiles: []string{outside}}); got.Colour != ColourDark {
		t.Fatalf("ProbeColour = %+v, want <root>%s to answer dark", got, outside)
	}
}
