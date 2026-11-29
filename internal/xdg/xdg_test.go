package xdg

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// lookup returns an injected getenv: a variable that is not in vars reads as
// "", exactly like a variable that is unset. No test in this package looks at
// the real environment or the real $HOME.
func lookup(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

// fixtureEnv is the environment the layer tests share: a plain Xfce-ish box
// (F2) with nothing set that the tests do not list.
func fixtureEnv(t *testing.T, vars map[string]string, root string) Env {
	t.Helper()
	base := map[string]string{
		"XDG_CONFIG_HOME": "",
		"XDG_DATA_HOME":   "",
		"XDG_CACHE_HOME":  "",
		"XDG_CONFIG_DIRS": "/etc/xdg",
		"XDG_DATA_DIRS":   "/usr/local/share:/usr/share",
	}
	for k, v := range vars {
		base[k] = v
	}
	home, ok := base["HOME"]
	if !ok {
		home = "/home/u"
		base["HOME"] = home
	}
	e := FromEnvLookup(lookup(base), home, nil)
	e.Root = root
	return e
}

// mustFile writes a fixture file, creating the directories it needs. Test-only:
// the single-writer gate excludes _test.go on purpose.
func mustFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func eqList[T comparable](got, want []T) bool { return reflect.DeepEqual(got, want) }

func failList(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !eqList(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestSpecDefaultsWhenUnset(t *testing.T) {
	e := FromEnvLookup(lookup(map[string]string{}), "/home/u", nil)

	if !e.Valid() {
		t.Fatal("an env with $HOME set must be Valid")
	}
	if e.ConfigHome != "/home/u/.config" {
		t.Errorf("ConfigHome = %q, want /home/u/.config", e.ConfigHome)
	}
	if e.DataHome != "/home/u/.local/share" {
		t.Errorf("DataHome = %q, want /home/u/.local/share", e.DataHome)
	}
	if e.CacheHome != "/home/u/.cache" {
		t.Errorf("CacheHome = %q, want /home/u/.cache", e.CacheHome)
	}
	failList(t, "ConfigDirs", e.ConfigDirs, []string{"/etc/xdg"})
	failList(t, "DataDirs", e.DataDirs, []string{"/home/u/.local/share", "/usr/local/share", "/usr/share"})
	if len(e.CurrentDesktop) != 0 {
		t.Errorf("CurrentDesktop = %q, want empty", e.CurrentDesktop)
	}
	if e.DesktopIDPart() != "" {
		t.Errorf("DesktopIDPart = %q, want empty", e.DesktopIDPart())
	}
	if e.MenuPrefix != "" || e.SessionType() != "" || e.Locale != "" {
		t.Errorf("MenuPrefix/SessionType/Locale = %q/%q/%q, want empty", e.MenuPrefix, e.SessionType(), e.Locale)
	}
	// The user registry is the write target even when nothing exists yet.
	if got, want := e.RegistryWriteTarget(), "/home/u/.config/mimeapps.list"; got != want {
		t.Errorf("RegistryWriteTarget = %q, want %q", got, want)
	}
	// Absolute variables win over the $HOME defaults.
	e2 := FromEnvLookup(lookup(map[string]string{
		"XDG_CONFIG_HOME": "/srv/cfg",
		"XDG_DATA_HOME":   "/srv/data",
		"XDG_CACHE_HOME":  "/srv/cache",
	}), "/home/u", nil)
	failList(t, "ConfigDirs(2)", e2.ConfigDirs, []string{"/etc/xdg"})
	failList(t, "DataDirs(2)", e2.DataDirs, []string{"/srv/data", "/usr/local/share", "/usr/share"})
	if e2.ConfigHome != "/srv/cfg" || e2.DataHome != "/srv/data" || e2.CacheHome != "/srv/cache" {
		t.Errorf("absolute variables must win: %+v", e2)
	}
}

func TestEmptyComponentFallsBackToSpecDefault(t *testing.T) {
	// "::" and "" components are the spec's "unset component": they expand to
	// the default for that variable, they do not vanish.
	e := FromEnvLookup(lookup(map[string]string{
		"XDG_DATA_DIRS":   "/opt/share::/srv/share",
		"XDG_CONFIG_DIRS": ":/etc/xdg2:",
	}), "/home/u", nil)

	failList(t, "DataDirs", e.DataDirs, []string{
		"/home/u/.local/share", "/opt/share", "/usr/local/share", "/usr/share", "/srv/share",
	})
	failList(t, "ConfigDirs", e.ConfigDirs, []string{"/etc/xdg", "/etc/xdg2"})

	// A variable that is empty as a whole is the plain default.
	e = FromEnvLookup(lookup(map[string]string{"XDG_DATA_DIRS": "", "XDG_CONFIG_DIRS": ""}), "/home/u", nil)
	failList(t, "DataDirs(empty)", e.DataDirs, []string{"/home/u/.local/share", "/usr/local/share", "/usr/share"})
	failList(t, "ConfigDirs(empty)", e.ConfigDirs, []string{"/etc/xdg"})

	// Duplicates keep the first occurrence, so the user dir stays in front.
	e = FromEnvLookup(lookup(map[string]string{
		"XDG_DATA_DIRS": "/usr/share:/home/u/.local/share:/usr/share",
	}), "/home/u", nil)
	failList(t, "DataDirs(dupes)", e.DataDirs, []string{"/home/u/.local/share", "/usr/share"})
}

func TestRelativePathIsDropped(t *testing.T) {
	// Spec: a relative path in these variables "must be ignored".
	e := FromEnvLookup(lookup(map[string]string{
		"XDG_DATA_DIRS":   "relative:./nowhere:/usr/share",
		"XDG_CONFIG_DIRS": "bad/../bad",
	}), "/home/u", nil)
	for _, p := range append(append([]string{}, e.DataDirs...), e.ConfigDirs...) {
		if !filepath.IsAbs(p) {
			t.Errorf("relative path survived: %q", p)
		}
	}
	failList(t, "DataDirs", e.DataDirs, []string{"/home/u/.local/share", "/usr/share"})
	// Every entry filtered out ⇒ the whole default, per the spec.
	failList(t, "ConfigDirs", e.ConfigDirs, []string{"/etc/xdg"})

	// A relative base directory is ignored the same way.
	e = FromEnvLookup(lookup(map[string]string{"XDG_CONFIG_HOME": ".config"}), "/home/u", nil)
	if e.ConfigHome != "/home/u/.config" {
		t.Errorf("ConfigHome = %q, want the $HOME default", e.ConfigHome)
	}
	e = FromEnvLookup(lookup(map[string]string{"XDG_CONFIG_HOME": ".config"}), "", nil)
	if e.ConfigHome != "" {
		t.Errorf("ConfigHome = %q, want empty without $HOME", e.ConfigHome)
	}
}

func TestLocaleCandidates(t *testing.T) {
	tests := []struct {
		name string
		vars map[string]string
		want []string
	}{
		{
			name: "LANG with encoding (plan §5.1 example)",
			vars: map[string]string{"LANG": "th_TH.UTF-8"},
			want: []string{"th_TH.UTF-8", "th_TH", "th", "en_US", "C"},
		},
		{
			name: "modifier is not a locale key",
			vars: map[string]string{"LANG": "th_TH.UTF-8@euro"},
			want: []string{"th_TH.UTF-8", "th_TH", "th", "en_US", "C"},
		},
		{
			name: "plain language",
			vars: map[string]string{"LANG": "de"},
			want: []string{"de", "en_US", "C"},
		},
		{
			name: "LC_ALL beats LANG",
			vars: map[string]string{"LANG": "en_US.UTF-8", "LC_ALL": "th_TH.UTF-8"},
			want: []string{"th_TH.UTF-8", "th_TH", "th", "en_US", "C"},
		},
		{
			name: "LC_MESSAGES beats LANG",
			vars: map[string]string{"LANG": "en_US.UTF-8", "LC_MESSAGES": "ja_JP.eucJP"},
			want: []string{"ja_JP.eucJP", "ja_JP", "ja", "en_US", "C"},
		},
		{
			name: "LANGUAGE beats LC_ALL, first entry only",
			vars: map[string]string{"LANGUAGE": "de:fr", "LC_ALL": "th_TH.UTF-8"},
			want: []string{"de", "en_US", "C"},
		},
		{
			name: "nothing set",
			vars: map[string]string{},
			want: []string{"en_US", "C"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vars := map[string]string{"HOME": "/home/u"}
			for k, v := range tt.vars {
				vars[k] = v
			}
			e := FromEnvLookup(lookup(vars), "/home/u", nil)
			failList(t, "LocaleCandidates", e.LocaleCandidates(), tt.want)
			wantLocale := tt.want[0]
			if i := strings.IndexAny(wantLocale, ".@"); i >= 0 {
				wantLocale = wantLocale[:i]
			}
			if tt.name == "nothing set" {
				wantLocale = ""
			}
			if e.Locale != wantLocale {
				t.Errorf("Locale = %q, want %q", e.Locale, wantLocale)
			}
		})
	}
}

func TestLoadUnderRootPrefixesEverything(t *testing.T) {
	root := t.TempDir()
	const home = "/home/u"
	mustFile(t, filepath.Join(root, home, ".config", "mimeapps.list"), "[Default Applications]\ntext/plain=ed.desktop\n")
	mustFile(t, filepath.Join(root, home, ".config", "xfce-mimeapps.list"), "")
	mustFile(t, filepath.Join(root, home, ".local/share/applications/mimeapps.list"), "")
	mustFile(t, filepath.Join(root, "/usr/share/applications/defaults.list"), "")
	mustFile(t, filepath.Join(root, "/usr/share/icons/hicolor/index.theme"), "")
	mustFile(t, filepath.Join(root, home, ".config/gtk-3.0/settings.ini"), "[Settings]\ngtk-icon-theme-name=breeze-dark\n")

	vars := map[string]string{
		"HOME":                home,
		"XDG_CURRENT_DESKTOP": "XFCE",
		"XDG_MENU_PREFIX":     "xfce-",
		"XDG_CONFIG_DIRS":     "/etc/xdg",
		"XDG_DATA_DIRS":       "/usr/local/share:/usr/share",
		"LANG":                "en_US.UTF-8",
	}

	// LoadUnder is Load rooted: the fixture directory stands in for the whole
	// filesystem, so the logical path is root + the path the environment says.
	e := fixtureEnv(t, map[string]string{"XDG_CURRENT_DESKTOP": "XFCE", "XDG_MENU_PREFIX": "xfce-", "LANG": "en_US.UTF-8"}, root)
	if e.Home != home || e.ConfigHome != home+"/.config" || e.DataHome != home+"/.local/share" {
		t.Fatalf("Env resolved from the injected map, not the fixture: %+v", e)
	}

	want := func(p string) string { return filepath.Join(root, strings.TrimPrefix(p, "/")) }
	if got := e.RegistryWriteTarget(); got != want(home+"/.config/mimeapps.list") {
		t.Errorf("RegistryWriteTarget = %q, want %q", got, want(home+"/.config/mimeapps.list"))
	}

	// Every path the Env hands out must be inside the root.
	check := func(what string, paths []string) {
		t.Helper()
		if len(paths) == 0 {
			t.Errorf("%s: no paths", what)
		}
		for _, p := range paths {
			if !strings.HasPrefix(p, root+string(filepath.Separator)) {
				t.Errorf("%s: %q is not under root %q", what, p, root)
			}
		}
	}
	layerPaths := func(ls []Layer) []string {
		out := make([]string, len(ls))
		for i, l := range ls {
			out[i] = l.Path
		}
		return out
	}
	shadowPaths := func(ss []Shadow) []string {
		out := make([]string, len(ss))
		for i, s := range ss {
			out[i] = s.Path
		}
		return out
	}
	check("RegistryLayers", layerPaths(e.RegistryLayers()))
	check("MimeDirs", e.MimeDirs())
	check("IconDirs", e.IconDirs())
	check("EffectiveWriteTargets", e.EffectiveWriteTargets())

	// The shadow glob must have run inside the root, not in the real $HOME.
	shadows := shadowPaths(e.ShadowRegistries())
	failList(t, "ShadowRegistries paths", shadows, []string{want(home + "/.config/xfce-mimeapps.list")})

	// Reading through the root finds the fixture registry: the layer exists.
	if _, err := os.Stat(e.RegistryWriteTarget()); err != nil {
		t.Errorf("rooted registry not readable: %v", err)
	}
	// A path that is only in the real filesystem must not resolve.
	if e.exists(filepath.Join(home, ".config", "not-in-the-fixture.list")) {
		t.Error("exists() escaped the root")
	}

	// Load() == LoadUnder(ZENDEF_ROOT), and a relative root is made absolute.
	t.Setenv("ZENDEF_ROOT", root)
	for _, k := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME",
		"XDG_CONFIG_DIRS", "XDG_DATA_DIRS", "XDG_CURRENT_DESKTOP", "XDG_MENU_PREFIX"} {
		t.Setenv(k, vars[k])
	}
	if got, wantEnv := Load(), LoadUnder(root); !reflect.DeepEqual(got, wantEnv) {
		t.Errorf("Load() != LoadUnder(ZENDEF_ROOT):\n got %+v\nwant %+v", got, wantEnv)
	}
	if got := LoadUnder("relative/root").Root; !filepath.IsAbs(got) {
		t.Errorf("LoadUnder kept a relative root: %q", got)
	}
	if got := Load().Root; got != root {
		t.Errorf("Load().Root = %q, want %q", got, root)
	}
}

func TestNoHomeIsNotFatal(t *testing.T) {
	// The fixture root keeps exists() off the real filesystem: a layer table
	// that depended on whether the HOST ships /usr/share/applications/defaults.list
	// would not be a unit test (plan F26: this box ships none).
	root := t.TempDir()
	e := FromEnvLookup(lookup(map[string]string{"XDG_CURRENT_DESKTOP": "XFCE"}), "", nil)
	e.Root = root
	unrooted := e
	unrooted.Root = ""

	if e.Valid() {
		t.Error("Valid() = true without $HOME, want false")
	}
	if e.ConfigHome != "" || e.DataHome != "" || e.CacheHome != "" {
		t.Errorf("user directories must stay empty without $HOME: %+v", e)
	}
	if got := e.RegistryWriteTarget(); got != "" {
		t.Errorf("RegistryWriteTarget = %q, want nothing to write into", got)
	}
	if got := e.ShadowRegistries(); len(got) != 0 {
		t.Errorf("ShadowRegistries = %+v, want none", got)
	}
	if got := e.EffectiveWriteTargets(); len(got) != 0 {
		t.Errorf("EffectiveWriteTargets = %q, want none", got)
	}

	// Nothing panics, and the only layers left are the system ones. Without
	// $HOME there is no config home, so the session shadow has no place to
	// live and is not a layer either.
	layers := e.RegistryLayers()
	rel := make([]string, 0, len(layers))
	for _, l := range layers {
		if l.Writable {
			t.Errorf("layer %s is writable without $HOME", l.Path)
		}
		r := strings.TrimPrefix(l.Path, root)
		if !strings.HasPrefix(r, "/etc/xdg") {
			t.Errorf("layer %q should not exist without $HOME", l.Path)
		}
		rel = append(rel, filepath.ToSlash(r))
	}
	failList(t, "layers without HOME", rel, []string{"/etc/xdg/mimeapps.list"})

	failList(t, "MimeDirs without HOME", unrooted.MimeDirs(), []string{"/usr/local/share/mime", "/usr/share/mime"})
	for _, p := range e.IconDirs() {
		if strings.Contains(p, "/home/") {
			t.Errorf("IconDirs leaked a home path: %q", p)
		}
	}
	if e.DesktopIDPart() != "xfce" {
		t.Errorf("DesktopIDPart = %q, want xfce", e.DesktopIDPart())
	}
	failList(t, "LocaleCandidates without HOME", e.LocaleCandidates(), []string{"en_US", "C"})
	if got := e.ResolvePath("/usr/share"); got != filepath.Join(root, "usr/share") {
		t.Errorf("ResolvePath with a root = %q", got)
	}
	if got := unrooted.ResolvePath("/usr/share"); got != "/usr/share" {
		t.Errorf("ResolvePath without a root = %q", got)
	}
	if got := unrooted.ResolvePath(""); got != "" {
		t.Errorf(`ResolvePath("") = %q`, got)
	}

	// The zero Env and Load() with an unset $HOME must behave the same way.
	var zero Env
	if zero.Valid() {
		t.Error("the zero Env is valid")
	}
	_ = zero.RegistryLayers()
	_ = zero.ShadowRegistries()
	_ = zero.IconDirs()
	_ = zero.MimeDirs()
	_ = zero.ApplicationsDirs()
	_ = zero.LocaleCandidates()
	_ = zero.EffectiveWriteTargets()
	_ = zero.DesktopIDPart()
	_ = zero.SessionType()

	t.Setenv("HOME", "")
	if got := Load(); got.Valid() {
		t.Error("Load() reported a valid env with HOME unset")
	} else if len(got.ShadowRegistries()) != 0 {
		t.Error("Load() found shadows without a config home")
	}
}
