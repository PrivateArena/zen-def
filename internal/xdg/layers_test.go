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

func TestLayerOrderGolden(t *testing.T) {
	root := t.TempDir()
	const home = "/home/u"

	// A fixture that has every layer on disk, in the layout the plan describes
	// (§7: a fake $HOME + fake /usr/share under one root).
	files := map[string]string{
		home + "/.config/xfce-mimeapps.list":              "[Default Applications]\ntext/plain=shadow.desktop\n",
		home + "/.config/mimeapps.list":                   "[Default Applications]\ntext/plain=user.desktop\n",
		"/etc/xdg/xfce-mimeapps.list":                     "",
		"/etc/xdg/mimeapps.list":                          "",
		home + "/.local/share/applications/mimeapps.list": "", // the 0 B legacy file of F4
		"/usr/local/share/applications/mimeapps.list":     "",
		"/usr/share/applications/mimeapps.list":           "",
		"/etc/xdg/applications/defaults.list":             "",
		"/usr/share/applications/defaults.list":           "text/plain=system.desktop\n",
		"/usr/share/applications/xfce-defaults.list":      "",
	}
	for rel, content := range files {
		mustFile(t, filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(rel, "/"))), content)
	}

	e := fixtureEnv(t, map[string]string{
		"XDG_CURRENT_DESKTOP": "XFCE",
		"XDG_MENU_PREFIX":     "xfce-",
		"XDG_DATA_DIRS":       "/opt/share:/usr/local/share:/usr/share",
	}, root)

	// All six kinds must be present, in this order. /opt/share has no
	// applications dir and /usr/local/share has no defaults.list, so those
	// candidates are dropped rather than listed as empty layers.
	want := []string{
		"shadow /home/u/.config/xfce-mimeapps.list",
		"user /home/u/.config/mimeapps.list",
		"config-dirs /etc/xdg/xfce-mimeapps.list",
		"config-dirs /etc/xdg/mimeapps.list",
		"legacy /home/u/.local/share/applications/mimeapps.list",
		"data-apps /usr/local/share/applications/mimeapps.list",
		"data-apps /usr/share/applications/mimeapps.list",
		"defaults /etc/xdg/applications/defaults.list",
		"defaults /usr/share/applications/xfce-defaults.list",
		"defaults /usr/share/applications/defaults.list",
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
		// Nothing on disk except the user registry: the shadow and the config
		// dir layers are still listed, because "no default set" has to name
		// the places that were asked.
		root2 := t.TempDir()
		mustFile(t, filepath.Join(root2, home, ".config", "mimeapps.list"), "")
		e2 := fixtureEnv(t, map[string]string{"XDG_CURRENT_DESKTOP": "XFCE"}, root2)
		got := layerStrings(t, root2, e2.RegistryLayers())
		want := []string{
			"shadow /home/u/.config/xfce-mimeapps.list", // does not exist, still a layer
			"user /home/u/.config/mimeapps.list",
			"config-dirs /etc/xdg/mimeapps.list", // does not exist either
		}
		failList(t, "sparse RegistryLayers", got, want)
	})

	t.Run("no session desktop reads the xfce shadow anyway (F22)", func(t *testing.T) {
		root3 := t.TempDir()
		mustFile(t, filepath.Join(root3, home, ".config", "mimeapps.list"), "")
		mustFile(t, filepath.Join(root3, home, ".config", "xfce-mimeapps.list"), "")
		e3 := fixtureEnv(t, map[string]string{"XDG_CURRENT_DESKTOP": ""}, root3)
		got := layerStrings(t, root3, e3.RegistryLayers())
		want := []string{
			"shadow /home/u/.config/xfce-mimeapps.list",
			"user /home/u/.config/mimeapps.list",
			"config-dirs /etc/xdg/mimeapps.list",
		}
		failList(t, "RegistryLayers with XDG_CURRENT_DESKTOP unset", got, want)

		// Same fixture, but the shadow file is absent: no shadow layer.
		root4 := t.TempDir()
		mustFile(t, filepath.Join(root4, home, ".config", "mimeapps.list"), "")
		e4 := fixtureEnv(t, map[string]string{"XDG_CURRENT_DESKTOP": ""}, root4)
		got = layerStrings(t, root4, e4.RegistryLayers())
		want = []string{
			"user /home/u/.config/mimeapps.list",
			"config-dirs /etc/xdg/mimeapps.list",
		}
		failList(t, "no shadow file, no shadow layer", got, want)
	})
}

// TestShadowGlobsIncludesXfceWithEnvUnset is the F22 regression: GLib reads
// ~/.config/xfce-mimeapps.list even when XDG_CURRENT_DESKTOP is unset, while
// xdg-mime only reads the file the variable names. ShadowRegistries must
// therefore report both fixture shadows in every combination, and must only
// claim Wins when BOTH consumers agree.
func TestShadowGlobsIncludesXfceWithEnvUnset(t *testing.T) {
	const home = "/home/u"
	tests := []struct {
		name      string // XDG_CURRENT_DESKTOP
		current   string
		wantXfce  bool
		wantOther bool
	}{
		{name: "set to XFCE (F2 on this box)", current: "XFCE", wantXfce: true, wantOther: false},
		{name: "set to lowercase xfce", current: "xfce", wantXfce: true, wantOther: false},
		{name: "unset", current: "", wantXfce: false, wantOther: false},
		{name: "set to something else", current: "KDE", wantXfce: false, wantOther: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			mustFile(t, filepath.Join(root, home, ".config", "xfce-mimeapps.list"), "")
			mustFile(t, filepath.Join(root, home, ".config", "other-mimeapps.list"), "")
			mustFile(t, filepath.Join(root, home, ".config", "mimeapps.list"), "")

			e := fixtureEnv(t, map[string]string{"XDG_CURRENT_DESKTOP": tt.current}, root)
			shadows := e.ShadowRegistries()
			if len(shadows) != 2 {
				t.Fatalf("ShadowRegistries = %+v, want the two fixture shadows", shadows)
			}
			byDesktop := map[string]Shadow{}
			for _, s := range shadows {
				byDesktop[s.Desktop] = s
			}
			// Both files are reported whatever the environment says: the glob
			// finds them and xfce is in the candidate set unconditionally.
			for _, d := range []string{"xfce", "other"} {
				s, ok := byDesktop[d]
				if !ok {
					t.Fatalf("shadow %q missing from %+v", d, shadows)
				}
				if s.Path != filepath.Join(root, home, ".config", d+"-mimeapps.list") {
					t.Errorf("shadow %q path = %q, want the rooted fixture path", d, s.Path)
				}
				if !strings.Contains(s.Path, "/.config/") {
					t.Errorf("shadow %q path is not under the config home: %q", d, s.Path)
				}
			}
			if got := byDesktop["xfce"].Wins; got != tt.wantXfce {
				t.Errorf("xfce Wins = %v, want %v (%s)", got, tt.wantXfce, byDesktop["xfce"].Why)
			}
			if got := byDesktop["other"].Wins; got != tt.wantOther {
				t.Errorf("other Wins = %v, want %v (%s)", got, tt.wantOther, byDesktop["other"].Why)
			}
			// Why is the sentence the UI prints: it must always name both
			// consumers, because that distinction is the whole point of F22.
			for _, s := range shadows {
				if s.Why == "" || !strings.Contains(s.Why, "GLib") || !strings.Contains(s.Why, "xdg-mime") {
					t.Errorf("shadow %q Why = %q, must name GLib and xdg-mime", s.Desktop, s.Why)
				}
			}

			// The write targets: our file first, then any shadow a consumer
			// actually reads. A shadow nobody reads is not offered.
			targets := e.EffectiveWriteTargets()
			if len(targets) == 0 || targets[0] != e.RegistryWriteTarget() {
				t.Fatalf("EffectiveWriteTargets = %q, want our registry first", targets)
			}
			xfcePath := filepath.Join(root, home, ".config", "xfce-mimeapps.list")
			otherPath := filepath.Join(root, home, ".config", "other-mimeapps.list")
			hasXfce := contains(targets, xfcePath)
			hasOther := contains(targets, otherPath)
			// GLib reads xfce-mimeapps.list in all four combinations, so it is
			// always a target worth offering; other-mimeapps.list is only a
			// target when it names the session desktop.
			if !hasXfce {
				t.Errorf("EffectiveWriteTargets = %q, want the xfce shadow (GLib reads it, F22)", targets)
			}
			if hasOther {
				t.Errorf("EffectiveWriteTargets = %q, must not offer %q, no consumer reads it", targets, otherPath)
			}
		})
	}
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
