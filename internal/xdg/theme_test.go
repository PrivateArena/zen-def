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
