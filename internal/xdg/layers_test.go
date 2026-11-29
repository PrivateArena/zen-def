package xdg

import (
	"path/filepath"
	"strings"
	"testing"
)

// layerStrings renders a layer table as "kind path" lines, relative to the
// fixture root, which makes a failing golden diff readable.
func layerStrings(t *testing.T, root string, layers []Layer) []string {
	t.Helper()
	out := make([]string, 0, len(layers))
	for _, l := range layers {
		rel := strings.TrimPrefix(l.Path, root)
		out = append(out, l.Kind.String()+" "+filepath.ToSlash(rel))
	}
	return out
}

// pathsOfKind renders the paths of one kind, relative to the fixture root.
func pathsOfKind(layers []Layer, kind LayerKind, root string) []string {
	var out []string
	for _, l := range layers {
		if l.Kind == kind {
			out = append(out, filepath.ToSlash(strings.TrimPrefix(l.Path, root)))
		}
	}
	return out
}

// TestLayerOrderGolden is the plan §6 step 1 golden: every layer kind, on a
// fixture where every layer really exists, in the exact order plan §5.1
// demands after the F22/F25/F26 corrections — leftmost wins everywhere,
// nothing is reversed.
func TestLayerOrderGolden(t *testing.T) {
	root := t.TempDir()
	const home = "/home/u"

	// A fixture that has every layer on disk, in the layout the plan describes
	// (§7: a fake $HOME + fake /usr/share under one root).
	files := map[string]string{
		home + "/.config/xfce-mimeapps.list":               "[Default Applications]\ntext/plain=shadow.desktop\n",
		home + "/.config/mimeapps.list":                    "[Default Applications]\ntext/plain=user.desktop\n",
		"/etc/xdg/xfce-mimeapps.list":                      "",
		"/etc/xdg/mimeapps.list":                           "",
		"/opt/etc/xdg/xfce-mimeapps.list":                  "",
		"/opt/etc/xdg/mimeapps.list":                       "",
		home + "/.local/share/applications/mimeapps.list":  "", // the 0 B legacy file of F4
		home + "/.local/share/applications/defaults.list":  "", // F26: the user defaults file
		"/usr/local/share/applications/xfce-defaults.list": "",
		"/usr/local/share/applications/defaults.list":      "",
		"/usr/local/share/applications/mimeapps.list":      "",
		"/usr/share/applications/xfce-defaults.list":       "",
		"/usr/share/applications/defaults.list":            "[Default Applications]\ntext/plain=system.desktop\n",
		"/usr/share/applications/mimeapps.list":            "",
		// F26: neither GLib nor xdg-mime reads defaults.list under
		// $XDG_CONFIG_DIRS. The fixture ships one anyway and the golden
		// list below proves it is not a layer.
		"/etc/xdg/applications/defaults.list": "",
	}
	for rel, content := range files {
		mustFile(t, filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(rel, "/"))), content)
	}

	e := fixtureEnv(t, map[string]string{
		"XDG_CURRENT_DESKTOP": "XFCE",
		"XDG_MENU_PREFIX":     "xfce-",
		"XDG_CONFIG_DIRS":     "/etc/xdg:/opt/etc/xdg",
		"XDG_DATA_DIRS":       "/usr/local/share:/usr/share",
	}, root)

	// Every kind in plan §5.1 order: shadow, user, two config dirs left to
	// right (prefixed before plain inside each), the legacy user file, the
	// defaults block (user first, then each data dir left to right), and
	// finally each data dir's mimeapps.list, left to right.
	want := []string{
		"shadow /home/u/.config/xfce-mimeapps.list",
		"user /home/u/.config/mimeapps.list",
		"config-dirs /etc/xdg/xfce-mimeapps.list",
		"config-dirs /etc/xdg/mimeapps.list",
		"config-dirs /opt/etc/xdg/xfce-mimeapps.list",
		"config-dirs /opt/etc/xdg/mimeapps.list",
		"legacy /home/u/.local/share/applications/mimeapps.list",
		"defaults /home/u/.local/share/applications/defaults.list",
		"defaults /usr/local/share/applications/xfce-defaults.list",
		"defaults /usr/local/share/applications/defaults.list",
		"defaults /usr/share/applications/xfce-defaults.list",
		"defaults /usr/share/applications/defaults.list",
		"data-apps /usr/local/share/applications/mimeapps.list",
		"data-apps /usr/share/applications/mimeapps.list",
	}
	got := layerStrings(t, root, e.RegistryLayers())
	failList(t, "RegistryLayers order", got, want)

	// Only the user registry and its shadow are writable (D5, D16).
	for _, l := range e.RegistryLayers() {
		shouldWrite := l.Kind == LayerUser || l.Kind == LayerShadowRegistry
		if l.Writable != shouldWrite {
			t.Errorf("layer %s: Writable = %v, want %v", l.Path, l.Writable, shouldWrite)
		}
	}

	t.Run("missing user files are kept for provenance", func(t *testing.T) {
		// Nothing on disk except the user registry: the session shadow and
		// the plain config-dir file are still listed, because "no default
		// set" has to name the places that were asked.
		root2 := t.TempDir()
		mustFile(t, filepath.Join(root2, home, ".config", "mimeapps.list"), "")
		e2 := fixtureEnv(t, map[string]string{"XDG_CURRENT_DESKTOP": "XFCE"}, root2)
		got := layerStrings(t, root2, e2.RegistryLayers())
		want := []string{
			"shadow /home/u/.config/xfce-mimeapps.list", // does not exist, still a layer: the session names it
			"user /home/u/.config/mimeapps.list",
			"config-dirs /etc/xdg/mimeapps.list", // does not exist either
		}
		failList(t, "sparse RegistryLayers", got, want)
	})

	t.Run("a dormant shadow is not a layer (F22, corrected)", func(t *testing.T) {
		// The xfce shadow file exists but XDG_CURRENT_DESKTOP is unset:
		// no consumer reads it, so it is not a layer at all — the old
		// "GLib falls back to xfce" behaviour was a measurement error.
		root3 := t.TempDir()
		mustFile(t, filepath.Join(root3, home, ".config", "mimeapps.list"), "")
		mustFile(t, filepath.Join(root3, home, ".config", "xfce-mimeapps.list"), "")
		e3 := fixtureEnv(t, map[string]string{"XDG_CURRENT_DESKTOP": ""}, root3)
		got := layerStrings(t, root3, e3.RegistryLayers())
		want := []string{
			"user /home/u/.config/mimeapps.list",
			"config-dirs /etc/xdg/mimeapps.list",
		}
		failList(t, "RegistryLayers with XDG_CURRENT_DESKTOP unset", got, want)
	})
}

// TestShadowIsALayerOnlyWhenSessionDesktopSet is the F22 (corrected) matrix:
// both consumers read exactly one desktop-specific file,
// $ConfigHome/<lc(XDG_CURRENT_DESKTOP)>-mimeapps.list, and only when the
// variable is set and non-empty. There is no "xfce" fallback with the
// variable unset.
func TestShadowIsALayerOnlyWhenSessionDesktopSet(t *testing.T) {
	const home = "/home/u"
	tests := []struct {
		name       string
		currentSet bool   // false = the variable is not in the environment at all
		current    string // XDG_CURRENT_DESKTOP when currentSet
		files      []string
		wantShadow string   // expected shadow layer (fixture-relative), "" = none
		wantWins   []string // shadows ShadowRegistries must report as winning
		wantReport []string // shadows ShadowRegistries must report at all
	}{
		{
			name:       "unset — the user file wins for both consumers",
			currentSet: false,
			files:      []string{"xfce-mimeapps.list"},
			wantShadow: "",
			wantWins:   nil,
			wantReport: []string{"xfce"}, // exists, but dormant
		},
		{
			name:       "empty string — the user file wins",
			currentSet: true,
			current:    "",
			files:      []string{"xfce-mimeapps.list"},
			wantShadow: "",
			wantWins:   nil,
			wantReport: []string{"xfce"},
		},
		{
			name:       "XFCE with the file — the shadow is layer 1",
			currentSet: true,
			current:    "XFCE",
			files:      []string{"xfce-mimeapps.list"},
			wantShadow: "/home/u/.config/xfce-mimeapps.list",
			wantWins:   []string{"xfce"},
			wantReport: []string{"xfce"},
		},
		{
			name:       "GNOME without the file — session layer kept for provenance",
			currentSet: true,
			current:    "GNOME",
			files:      nil,
			wantShadow: "/home/u/.config/gnome-mimeapps.list", // missing, but the session names it
			wantWins:   nil,                                   // nothing on disk can win
			wantReport: nil,                                   // only existing files are reported
		},
		{
			name:       "GNOME with gnome-mimeapps.list — that file shadows",
			currentSet: true,
			current:    "GNOME",
			files:      []string{"gnome-mimeapps.list"},
			wantShadow: "/home/u/.config/gnome-mimeapps.list",
			wantWins:   []string{"gnome"},
			wantReport: []string{"gnome"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			mustFile(t, filepath.Join(root, home, ".config", "mimeapps.list"), "")
			for _, f := range tt.files {
				mustFile(t, filepath.Join(root, home, ".config", f), "")
			}

			vars := map[string]string{}
			if tt.currentSet {
				vars["XDG_CURRENT_DESKTOP"] = tt.current
			}
			e := fixtureEnv(t, vars, root)

			// The shadow layer: none when the variable is unset or empty,
			// the session's file (existing or not) when it is set.
			got := layerStrings(t, root, e.RegistryLayers())
			var shadows []string
			for _, g := range got {
				if strings.HasPrefix(g, "shadow ") {
					shadows = append(shadows, strings.TrimPrefix(g, "shadow "))
				}
			}
			switch {
			case tt.wantShadow == "" && len(shadows) != 0:
				t.Errorf("shadow layers = %q, want none (F22: no layer without a session desktop)", shadows)
			case tt.wantShadow != "":
				if len(shadows) != 1 || shadows[0] != tt.wantShadow {
					t.Fatalf("shadow layers = %q, want [%q]", shadows, tt.wantShadow)
				}
				if !strings.HasPrefix(got[0], "shadow ") {
					t.Errorf("the shadow must be the highest layer, got %q", got)
				}
			}

			// ShadowRegistries reports existing files only, and Wins only for
			// the one that names the session desktop.
			reported := map[string]Shadow{}
			for _, s := range e.ShadowRegistries() {
				reported[s.Desktop] = s
			}
			if len(reported) != len(tt.wantReport) {
				t.Fatalf("ShadowRegistries = %+v, want %d entries", reported, len(tt.wantReport))
			}
			for _, d := range tt.wantReport {
				s, ok := reported[d]
				if !ok {
					t.Fatalf("shadow %q missing from %+v", d, reported)
				}
				wantWin := contains(tt.wantWins, d)
				if s.Wins != wantWin {
					t.Errorf("shadow %q Wins = %v, want %v (%s)", d, s.Wins, wantWin, s.Why)
				}
				// Why is the sentence the UI prints: it must name both
				// consumers and the desktop under which the file wakes up.
				if s.Why == "" || !strings.Contains(s.Why, "GLib") || !strings.Contains(s.Why, "xdg-mime") ||
					!strings.Contains(s.Why, d) {
					t.Errorf("shadow %q Why = %q, must name GLib, xdg-mime and the desktop", d, s.Why)
				}
			}

			// The write targets: our file first, then only a shadow that
			// actually beats it for this session (D16).
			targets := e.EffectiveWriteTargets()
			if len(targets) == 0 || targets[0] != e.RegistryWriteTarget() {
				t.Fatalf("EffectiveWriteTargets = %q, want our registry first", targets)
			}
			for _, s := range reported {
				has := contains(targets, s.Path)
				if has != s.Wins {
					t.Errorf("EffectiveWriteTargets %q: shadow %q present = %v, want %v", targets, s.Desktop, has, s.Wins)
				}
			}
		})
	}
}

// TestDormantShadowsReportedNotLayered is the other half of F22: existing
// *-mimeapps.list files for a DIFFERENT desktop are reported by
// ShadowRegistries (Wins = false, Why naming the DE that would activate
// them) but never enter RegistryLayers, and are never offered as write
// targets.
func TestDormantShadowsReportedNotLayered(t *testing.T) {
	root := t.TempDir()
	const home = "/home/u"
	mustFile(t, filepath.Join(root, home, ".config", "mimeapps.list"), "")
	mustFile(t, filepath.Join(root, home, ".config", "gnome-mimeapps.list"), "")
	mustFile(t, filepath.Join(root, home, ".config", "kde-mimeapps.list"), "")

	// Session is XFCE; neither the gnome nor the kde file names it, and the
	// xfce file itself does not exist.
	e := fixtureEnv(t, map[string]string{"XDG_CURRENT_DESKTOP": "XFCE"}, root)

	for _, l := range e.RegistryLayers() {
		if strings.Contains(l.Path, "gnome") || strings.Contains(l.Path, "kde") {
			t.Errorf("dormant shadow entered RegistryLayers: %q", l.Path)
		}
	}
	want := []string{
		"shadow /home/u/.config/xfce-mimeapps.list", // session names it; missing, kept
		"user /home/u/.config/mimeapps.list",
		"config-dirs /etc/xdg/mimeapps.list",
	}
	failList(t, "RegistryLayers with dormant shadows", layerStrings(t, root, e.RegistryLayers()), want)

	shadows := e.ShadowRegistries()
	if len(shadows) != 2 {
		t.Fatalf("ShadowRegistries = %+v, want the gnome and kde files", shadows)
	}
	for _, s := range shadows {
		if s.Wins {
			t.Errorf("dormant shadow %q reports Wins = true (%s)", s.Desktop, s.Why)
		}
		if !strings.Contains(s.Why, s.Desktop) {
			t.Errorf("Why of %q must name the desktop that activates it: %q", s.Desktop, s.Why)
		}
	}

	// A dormant shadow is not a write target: only our own registry is.
	failList(t, "EffectiveWriteTargets", e.EffectiveWriteTargets(),
		[]string{e.RegistryWriteTarget()})
}

// TestConfigDirsLeftmostWins is F25: XDG_CONFIG_DIRS is left-to-right, first
// hit wins — the old "reversed, highest index wins" line is retracted. The
// same rule holds for the data dirs (golden test above).
func TestConfigDirsLeftmostWins(t *testing.T) {
	root := t.TempDir()
	mustFile(t, filepath.Join(root, "/c1/mimeapps.list"), "[Default Applications]\ntext/plain=c1.desktop\n")
	mustFile(t, filepath.Join(root, "/c2/mimeapps.list"), "[Default Applications]\ntext/plain=c2.desktop\n")
	mustFile(t, filepath.Join(root, "/c1/zen-mimeapps.list"), "")

	e := fixtureEnv(t, map[string]string{"XDG_CONFIG_DIRS": "/c1:/c2"}, root)
	failList(t, "ConfigDirs c1:c2", pathsOfKind(e.RegistryLayers(), LayerConfigDirs, root),
		[]string{"/c1/mimeapps.list", "/c2/mimeapps.list"})

	e = fixtureEnv(t, map[string]string{"XDG_CONFIG_DIRS": "/c2:/c1"}, root)
	failList(t, "ConfigDirs c2:c1", pathsOfKind(e.RegistryLayers(), LayerConfigDirs, root),
		[]string{"/c2/mimeapps.list", "/c1/mimeapps.list"})

	// Inside one directory the prefixed file precedes the plain one, so a
	// merge that stops at the first hit reproduces both consumers.
	e = fixtureEnv(t, map[string]string{"XDG_CONFIG_DIRS": "/c1:/c2", "XDG_MENU_PREFIX": "zen-"}, root)
	failList(t, "ConfigDirs with a menu prefix", pathsOfKind(e.RegistryLayers(), LayerConfigDirs, root),
		[]string{"/c1/zen-mimeapps.list", "/c1/mimeapps.list", "/c2/mimeapps.list"})
}

// TestDefaultsListPathsAndPrefix is F26: defaults.list lives under
// $XDG_DATA_HOME/applications and each $XDG_DATA_DIRS[i]/applications
// (prefixed variant first), never under $XDG_CONFIG_DIRS.
func TestDefaultsListPathsAndPrefix(t *testing.T) {
	root := t.TempDir()
	const home = "/home/u"
	files := map[string]string{
		home + "/.local/share/applications/defaults.list": "[Default Applications]\ntext/plain=user-defaults.desktop\n",
		"/d1/applications/xfce-defaults.list":             "",
		"/d1/applications/defaults.list":                  "",
		"/d2/applications/defaults.list":                  "",
		"/etc/xdg/applications/defaults.list":             "", // F26: read by nobody
	}
	for rel, content := range files {
		mustFile(t, filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(rel, "/"))), content)
	}

	e := fixtureEnv(t, map[string]string{
		"XDG_CURRENT_DESKTOP": "XFCE",
		"XDG_MENU_PREFIX":     "xfce-",
		"XDG_CONFIG_DIRS":     "/etc/xdg",
		"XDG_DATA_DIRS":       "/d1:/d2",
	}, root)
	failList(t, "defaults layers", pathsOfKind(e.RegistryLayers(), LayerDefaults, root), []string{
		"/home/u/.local/share/applications/defaults.list", // the user file first (F26)
		"/d1/applications/xfce-defaults.list",             // prefixed before plain, dirs left to right
		"/d1/applications/defaults.list",
		"/d2/applications/defaults.list",
	})

	// $XDG_CONFIG_DIRS ships a defaults.list in the fixture and it must not
	// appear anywhere: neither GLib nor xdg-mime reads it.
	for _, l := range e.RegistryLayers() {
		if strings.Contains(l.Path, "/etc/xdg/applications/") {
			t.Errorf("config-dir defaults.list leaked into the layers: %q", l.Path)
		}
	}

	// Without a menu prefix the prefixed file is not read, everything else
	// stays.
	e = fixtureEnv(t, map[string]string{
		"XDG_CONFIG_DIRS": "/etc/xdg",
		"XDG_DATA_DIRS":   "/d1:/d2",
	}, root)
	failList(t, "defaults layers without a prefix", pathsOfKind(e.RegistryLayers(), LayerDefaults, root), []string{
		"/home/u/.local/share/applications/defaults.list",
		"/d1/applications/defaults.list",
		"/d2/applications/defaults.list",
	})
}

// TestApplicationsDirsUserFirst covers ApplicationsDirs (plan §5.1, used by
// the phase 4 catalog): the user directory first, each data dir after,
// leftmost = highest precedence, Root-prefixed, existence NOT required —
// the caller globs, so nothing here touches the disk.
func TestApplicationsDirsUserFirst(t *testing.T) {
	const home = "/home/u"
	render := func(layers []Layer) []string {
		out := make([]string, 0, len(layers))
		for _, l := range layers {
			out = append(out, l.Kind.String()+" "+filepath.ToSlash(l.Path))
		}
		return out
	}

	// No root: the logical paths, and no fixture on disk — the table is the
	// same whether the directories exist or not.
	e := fixtureEnv(t, map[string]string{}, "")
	failList(t, "ApplicationsDirs", render(e.ApplicationsDirs()), []string{
		"user-apps " + home + "/.local/share/applications",
		"system-apps /usr/local/share/applications",
		"system-apps /usr/share/applications",
	})
	dirs := e.ApplicationsDirs()
	if len(dirs) == 0 || !dirs[0].Writable {
		t.Errorf("the user applications dir must be writable (T1 registers entries there): %+v", dirs)
	}
	for _, l := range dirs[1:] {
		if l.Writable {
			t.Errorf("system applications dir must not be writable (needs root): %q", l.Path)
		}
	}

	// A custom XDG_DATA_HOME comes first and is not repeated from the list.
	e = FromEnvLookup(lookup(map[string]string{
		"HOME":          home,
		"XDG_DATA_HOME": "/data/u",
		"XDG_DATA_DIRS": "/usr/share:/data/u",
	}), home, nil)
	failList(t, "ApplicationsDirs(odd XDG_DATA_HOME)", render(e.ApplicationsDirs()), []string{
		"user-apps /data/u/applications",
		"system-apps /usr/share/applications",
	})

	// Rooted: every entry is inside the fixture filesystem.
	e = fixtureEnv(t, map[string]string{}, "/fixture")
	for _, l := range e.ApplicationsDirs() {
		if !strings.HasPrefix(l.Path, "/fixture/") {
			t.Errorf("ApplicationsDirs not rooted: %q", l.Path)
		}
	}

	// Without $HOME there is no user entry and nothing is writable.
	e = FromEnvLookup(lookup(map[string]string{}), "", nil)
	failList(t, "ApplicationsDirs without HOME", render(e.ApplicationsDirs()), []string{
		"system-apps /usr/local/share/applications",
		"system-apps /usr/share/applications",
	})
}

func TestMimeDirsUserFirst(t *testing.T) {
	const home = "/home/u"
	e := fixtureEnv(t, map[string]string{}, "")
	want := []string{
		home + "/.local/share/mime", // the user's own overrides the system
		"/usr/local/share/mime",
		"/usr/share/mime",
	}
	failList(t, "MimeDirs", e.MimeDirs(), want)

	// XDG_DATA_HOME set elsewhere still comes first, and is not repeated from
	// the data-dir list.
	e = FromEnvLookup(lookup(map[string]string{
		"HOME":          home,
		"XDG_DATA_HOME": "/data/u",
		"XDG_DATA_DIRS": "/usr/share:/data/u",
	}), home, nil)
	failList(t, "MimeDirs(odd XDG_DATA_HOME)", e.MimeDirs(), []string{"/data/u/mime", "/usr/share/mime"})

	// Rooted: every entry is inside the fixture filesystem.
	e = fixtureEnv(t, map[string]string{}, "/fixture")
	for _, p := range e.MimeDirs() {
		if !strings.HasPrefix(p, "/fixture/") {
			t.Errorf("MimeDirs not rooted: %q", p)
		}
	}
}

func TestIconDirsOrder(t *testing.T) {
	const home = "/home/u"
	root := t.TempDir()
	mustFile(t, filepath.Join(root, home, ".config", "gtk-3.0", "settings.ini"),
		"[Settings]\ngtk-icon-theme-name=breeze-dark\ngtk-theme-name=Adwaita\n")

	e := fixtureEnv(t, map[string]string{}, root)
	want := []string{
		"/home/u/.local/share/icons/hicolor", // user hicolor first
		"/home/u/.local/share/icons/breeze-dark",
		"/usr/local/share/icons/breeze-dark",
		"/usr/share/icons/breeze-dark",
		"/home/u/.local/share/pixmaps",
		"/usr/local/share/pixmaps",
		"/usr/share/pixmaps",
		"/usr/local/share/icons/hicolor",
		"/usr/share/icons/hicolor", // system hicolor last (plan F14)
	}
	got := make([]string, len(e.IconDirs()))
	for i, p := range e.IconDirs() {
		got[i] = strings.TrimPrefix(p, root)
	}
	failList(t, "IconDirs", got, want)

	// No GTK settings: the theme slot is simply absent, nothing else changes.
	e = fixtureEnv(t, map[string]string{}, t.TempDir())
	got = got[:0]
	for _, p := range e.IconDirs() {
		got = append(got, strings.TrimPrefix(p, e.Root))
	}
	failList(t, "IconDirs without a theme", got, []string{
		"/home/u/.local/share/icons/hicolor",
		"/home/u/.local/share/pixmaps",
		"/usr/local/share/pixmaps",
		"/usr/share/pixmaps",
		"/usr/local/share/icons/hicolor",
		"/usr/share/icons/hicolor",
	})
}
