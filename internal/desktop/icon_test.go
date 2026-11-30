package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"zen-def/internal/xdg"
)

// iconEnv is a rooted Env over testdata/icons — a fake filesystem with a
// user hicolor dir, a configured GTK theme (breeze-dark, SVG-only like the
// real one, F14), a system hicolor with NxN layout dirs, pixmaps, and two
// portable-app trees in the F13 shapes.
func iconEnv(t *testing.T) xdg.Env {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "icons"))
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(root, "usr", "share", "icons", "hicolor")); err != nil || !fi.IsDir() {
		t.Fatalf("testdata/icons fixture missing: %v", err)
	}
	t.Setenv("HOME", "/home/user")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_DIRS", "/usr/local/share:/usr/share")
	t.Setenv("XDG_CONFIG_DIRS", "/etc/xdg")
	t.Setenv("LANGUAGE", "en")
	return xdg.LoadUnder(root)
}

func iconRoot(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "testdata", "icons"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestIconIndexSinglePassAndO1: the scan reads each existing directory
// exactly once (the count below enumerates them), Get honours the exact
// NxN hicolor layout and the flat fallbacks, and lookups are map hits — no
// stat() storm per row (the selectdefaultapplication startup problem, §5.3).
func TestIconIndexSinglePassAndO1(t *testing.T) {
	e := iconEnv(t)
	ix := NewIconIndex(e)
	ix.Wait()

	// The fixture's existing icon directories: user hicolor (root, 48x48,
	// apps = 3), system breeze-dark (root, 48x48, actions = 3), pixmaps (1),
	// system hicolor (root + 4 size dirs + 4 context dirs = 9). Missing dirs
	// contribute nothing and are not counted.
	if got := ix.DirsScanned(); got != 16 {
		t.Errorf("DirsScanned = %d, want 16 (one ReadDir per existing dir)", got)
	}

	root := iconRoot(t)
	cases := []struct {
		name string
		px   int
		want string
	}{
		{"firefox-portable", 48, "usr/share/icons/hicolor/48x48/apps/firefox-portable.png"},
		{"firefox-portable", 64, "usr/share/icons/hicolor/48x48/apps/firefox-portable.png"},  // closest ≥, else largest
		{"tiny-only", 48, "usr/share/icons/hicolor/16x16/apps/tiny-only.png"},                // only size available
		{"big", 16, "usr/share/icons/hicolor/256x256/apps/big.png"},                          // only size available
		{"overridden", 48, "home/user/.local/share/icons/hicolor/48x48/apps/overridden.png"}, // user dir wins (same layout)
		{"loose-icon", 0, "home/user/.local/share/icons/hicolor/loose-icon.png"},             // flat file in theme root
		{"xterm", 32, "usr/share/pixmaps/xterm.png"},                                         // pixmaps flat
		{"Firefox-Portable", 48, "usr/share/icons/hicolor/48x48/apps/firefox-portable.png"},  // case-insensitive name
	}
	for _, c := range cases {
		got := ix.Get(c.name, c.px)
		if want := filepath.Join(root, filepath.FromSlash(c.want)); got != want {
			t.Errorf("Get(%q, %d) = %q, want %q", c.name, c.px, got, want)
		}
	}
	for _, miss := range []string{"no-such-icon", "vector", "svg-only"} {
		if got := ix.Get(miss, 48); got != "" {
			t.Errorf("Get(%q) = %q, want \"\" (letter badge)", miss, got)
		}
	}

	// Absolute Icon= values (F13): existence-checked through Root, returned
	// resolved; a missing absolute path is "".
	abs := filepath.Join("/opt", "portables", "plainapp", "plainapp.png")
	if got := ix.Get(abs, 0); got != filepath.Join(root, "opt/portables/plainapp/plainapp.png") {
		t.Errorf("Get(absolute) = %q, want the rooted fixture path", got)
	}
	if got := ix.Get("/does/not/exist.png", 0); got != "" {
		t.Errorf("Get(missing absolute) = %q, want \"\"", got)
	}
	if got := ix.Get("", 0); got != "" {
		t.Errorf("Get(\"\") = %q", got)
	}

	// O(1): 100k lookups are pure map traffic after the scan.
	start := time.Now()
	hits := 0
	for i := 0; i < 100000; i++ {
		if ix.Get("firefox-portable", 48) != "" {
			hits++
		}
		if ix.Get("overridden", 32) != "" {
			hits++
		}
	}
	el := time.Since(start)
	if hits != 200000 {
		t.Fatalf("hits = %d, want 200000", hits)
	}
	if el > 2*time.Second {
		t.Errorf("100k×2 Get took %v, want «1s (map hit, no stat)", el)
	}
	t.Logf("200k Get calls in %v", el)
}

// TestIconIndexConcurrent builds the index in its goroutine (NewIconIndex's
// contract) while readers hammer Get — run with -race.
func TestIconIndexConcurrent(t *testing.T) {
	e := iconEnv(t)
	ix := NewIconIndex(e) // NOT waited for: the readers race the scan
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for n := 0; n < 2000; n++ {
				ix.Get("firefox-portable", 48) // may be "" before ready
				_ = ix.scanReady()
			}
		}(i)
	}
	ix.Wait()
	wg.Wait()
	if got := ix.Get("firefox-portable", 48); got == "" {
		t.Fatal("after Wait, the 48x48 icon must resolve")
	}
}

// TestIconIndexIgnoresSVGInV1 (F14): breeze-dark is 19905 SVG / 0 PNG on the
// real box; an SVG-only name must miss so the UI draws the letter badge
// instead of pointing consumers at a file they cannot load.
func TestIconIndexIgnoresSVGInV1(t *testing.T) {
	ix := NewIconIndex(iconEnv(t))
	ix.Wait()
	// vector.svg lives in hicolor/scalable/apps, svg-only.svg in
	// breeze-dark/48x48/actions — both indexed? No: PNG only.
	for _, name := range []string{"vector", "svg-only"} {
		if got := ix.Get(name, 48); got != "" {
			t.Errorf("Get(%q) = %q, want \"\" — SVG must not enter the v1 index", name, got)
		}
	}
	// The PNG next to them in the same fixture tree DOES resolve.
	if got := ix.Get("firefox-portable", 48); !strings.HasSuffix(got, ".png") {
		t.Errorf("png lookup = %q", got)
	}
}

// TestGuessIconOnPortableLayouts (F13): the shipped-icon shapes of the two
// headline portable apps, an icons/ dir, a loose <name>.png/.ico pair, and
// the theme-name fallback. Returned paths are Root-resolved; the theme guess
// is always the last candidate.
func TestGuessIconOnPortableLayouts(t *testing.T) {
	e := iconEnv(t)
	root := iconRoot(t)
	joinf := func(rel ...string) string { return filepath.Join(append([]string{root}, rel...)...) }

	cases := []struct {
		binary string
		want   []string
	}{
		{
			"/opt/portables/firefox/firefox",
			[]string{
				joinf("opt/portables/firefox/browser/chrome/icons/default/default256.png"),
				joinf("opt/portables/firefox/browser/chrome/icons/default/default128.png"),
				joinf("opt/portables/firefox/browser/chrome/icons/default/default48.png"),
				"firefox",
			},
		},
		{
			"/opt/portables/betterbird/betterbird",
			[]string{
				joinf("opt/portables/betterbird/chrome/icons/default/default256.png"),
				joinf("opt/portables/betterbird/chrome/icons/default/default48.png"),
				"betterbird",
			},
		},
		{
			"/opt/portables/photocraft/photocraft",
			[]string{
				joinf("opt/portables/photocraft/icons/photocraft.png"),
				joinf("opt/portables/photocraft/icons/zz-second.png"),
				"photocraft",
			},
		},
		{
			"/opt/portables/plainapp/plainapp",
			[]string{
				joinf("opt/portables/plainapp/plainapp.png"),
				joinf("opt/portables/plainapp/plainapp.ico"),
				"plainapp",
			},
		},
		{
			"/opt/portables/ghost/ghost.bin", // nothing shipped: theme guess only
			[]string{"ghost"},
		},
	}
	for _, c := range cases {
		got := GuessIcon(e, c.binary)
		if strings.Join(got, "\x00") != strings.Join(c.want, "\x00") {
			t.Errorf("GuessIcon(%q) =\n  %v\nwant\n  %v", c.binary, got, c.want)
		}
	}
	if got := GuessIcon(e, ""); got != nil {
		t.Errorf("GuessIcon(\"\") = %v, want nil", got)
	}
}

// TestIconIndexThemeOverrideWinsOverDetection is the `icon_theme` key spent on
// a real lookup: the desktop's GTK settings name one theme, the caller names
// another, and the same icon name resolves in the NAMED theme — through the
// Env's query, with the Env itself untouched.
func TestIconIndexThemeOverrideWinsOverDetection(t *testing.T) {
	root := t.TempDir()
	// The detection answer and the override each hold the same icon name, so
	// the only thing that can decide the result is which theme is searched.
	writeIconFile(t, root, "home/user/.config/gtk-4.0/settings.ini", "[Settings]\ngtk-icon-theme-name=alpha\n")
	detected := filepath.Join(root, "usr/share/icons/alpha/48x48/apps/shared.png")
	named := filepath.Join(root, "usr/share/icons/Papirus/48x48/apps/shared.png")
	writeIconFile(t, root, "usr/share/icons/alpha/48x48/apps/shared.png", "alpha")
	writeIconFile(t, root, "usr/share/icons/Papirus/48x48/apps/shared.png", "papirus")
	t.Setenv("HOME", "/home/user")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_DIRS", "/etc/xdg")
	t.Setenv("XDG_DATA_DIRS", "/usr/share")
	e := xdg.LoadUnder(root)

	det := NewIconIndexTheme(e, "")
	det.Wait()
	if got := det.Get("shared", 48); got != detected {
		t.Errorf("detected index resolved %q, want the GTK theme's %q", got, detected)
	}
	if det.Theme() != "" {
		t.Errorf("Theme() = %q, want \"\" for a detecting index", det.Theme())
	}

	ov := NewIconIndexTheme(e, "Papirus")
	ov.Wait()
	if got := ov.Get("shared", 48); got != named {
		t.Errorf("override index resolved %q, want the named theme's %q", got, named)
	}
	if ov.Theme() != "Papirus" {
		t.Errorf("Theme() = %q, want the name the caller passed", ov.Theme())
	}
	// The Env the two indexes share still answers its own question: nothing was
	// stamped onto a value the whole program reads.
	for _, p := range e.IconDirs() {
		if strings.Contains(p, "Papirus") {
			t.Errorf("NewIconIndexTheme mutated the Env it was given: %v", e.IconDirs())
			break
		}
	}
	// NewIconIndex is the no-override call: today's behaviour, byte for byte.
	plain := NewIconIndex(e)
	plain.Wait()
	if got := plain.Get("shared", 48); got != detected {
		t.Errorf("NewIconIndex resolved %q, want the detected %q", got, detected)
	}
}

// writeIconFile is writeFile with the directories: an icon fixture is a tree.
func writeIconFile(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
