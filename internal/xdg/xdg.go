package xdg

import (
	"os"
	"path/filepath"
	"strings"
)

// Spec defaults (XDG Base Directory Specification 0.8, §"Concepts").
const (
	defaultConfigHome = ".config"
	defaultDataHome   = ".local/share"
	defaultCacheHome  = ".cache"
)

var (
	// specConfigDirs is the fallback for XDG_CONFIG_DIRS.
	specConfigDirs = []string{"/etc/xdg"}
	// specDataDirs is the fallback for XDG_DATA_DIRS.
	specDataDirs = []string{"/usr/local/share", "/usr/share"}
)

// Env is the whole XDG environment, resolved once. Every other package takes
// an Env instead of guessing a path: no /usr/share and no $HOME appear in any
// later package's source (plan §4).
//
// The directory fields hold LOGICAL absolute paths (what the environment
// says, with the spec defaults applied). Anything that touches the filesystem
// must pass them through ResolvePath first, which applies Root. Root == ""
// means the real filesystem.
//
// An Env built from an environment without $HOME is still safe to use: the
// user-level fields are empty and every lookup degrades to "nothing found"
// rather than a panic (plan §5.1).
type Env struct {
	Home       string // $HOME; "" when unresolvable
	ConfigHome string // $XDG_CONFIG_HOME or $Home/.config
	DataHome   string // $XDG_DATA_HOME or $Home/.local/share
	CacheHome  string // $XDG_CACHE_HOME or $Home/.cache
	Root       string // "" ⇒ real filesystem; else prefix of every read
	MenuPrefix string // $XDG_MENU_PREFIX, e.g. "xfce-"
	Locale     string // LANGUAGE > LC_ALL > LC_MESSAGES > LANG, cut to "th_TH"

	ConfigDirs     []string // ordered, leftmost = highest precedence
	DataDirs       []string // ordered, DataHome first, then $XDG_DATA_DIRS
	CurrentDesktop []string // $XDG_CURRENT_DESKTOP split on ':'

	localeRaw   string // the locale string before it was cut to language_COUNTRY
	sessionType string // $XDG_SESSION_TYPE ("x11", "wayland", "")
	// themeHint is $GTK_THEME, kept at load time because the colour-scheme
	// probe below must stay a pure function of the injected environment (the
	// same reason FromEnvLookup exists at all).
	themeHint string
}

// Load resolves the live environment. It never fails and never writes.
// ZENDEF_ROOT (plan D18) points the whole app at a fixture filesystem.
func Load() Env {
	return LoadUnder(os.Getenv("ZENDEF_ROOT"))
}

// LoadUnder is Load rooted at a fixture filesystem: every path the returned
// Env hands out is Root-prefixed, so the real code paths run against fake
// data. A relative root is made absolute so the result does not depend on the
// process working directory.
func LoadUnder(root string) Env {
	e := FromEnvLookup(os.Getenv, resolveHome(), nil)
	e.Root = abs(root)
	return e
}

// FromEnvLookup is Load with the environment injected, which is how the tests
// stay deterministic (they never read the real $HOME or the real environment).
//
//   - getenv is the only source of variables; nil behaves like an empty
//     environment.
//   - home is the value of $HOME ("" = unresolvable).
//   - current, when non-nil, overrides $XDG_CURRENT_DESKTOP (already split).
func FromEnvLookup(getenv func(string) string, home string, current []string) Env {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	home = abs(home)

	e := Env{
		Home:       home,
		ConfigHome: baseDir(getenv("XDG_CONFIG_HOME"), home, defaultConfigHome),
		DataHome:   baseDir(getenv("XDG_DATA_HOME"), home, defaultDataHome),
		CacheHome:  baseDir(getenv("XDG_CACHE_HOME"), home, defaultCacheHome),

		MenuPrefix: strings.TrimSpace(getenv("XDG_MENU_PREFIX")),

		ConfigDirs: dirList(getenv("XDG_CONFIG_DIRS"), specConfigDirs),

		localeRaw:   localeRaw(getenv),
		sessionType: strings.TrimSpace(getenv("XDG_SESSION_TYPE")),
		themeHint:   strings.TrimSpace(getenv("GTK_THEME")),
	}
	e.Locale = cutLocale(e.localeRaw)

	if current != nil {
		e.CurrentDesktop = splitCSV(strings.Join(current, ":"), ':')
	} else {
		e.CurrentDesktop = splitCSV(getenv("XDG_CURRENT_DESKTOP"), ':')
	}
	e.DataDirs = dataDirs(getenv("XDG_DATA_DIRS"), e.DataHome)
	return e
}

// Valid reports whether $HOME resolved. When it does not, the user-level
// layers are absent and the UI shows a fatal banner (plan §5.1); the methods
// below still answer, they just find nothing.
func (e Env) Valid() bool { return e.Home != "" }

// ResolvePath applies Root to a logical absolute path. It is the only place
// that knows how rooting works, and it never touches the filesystem.
func (e Env) ResolvePath(p string) string {
	if e.Root == "" || p == "" {
		return p
	}
	if !filepath.IsAbs(p) {
		return filepath.Join(e.Root, p)
	}
	return filepath.Join(e.Root, strings.TrimPrefix(filepath.Clean(p), string(filepath.Separator)))
}

// stat is the single read the package performs on behalf of Root-relative
// paths; os.Stat never mutates anything (single-writer gate).
func (e Env) exists(p string) bool {
	if p == "" {
		return false
	}
	fi, err := os.Stat(e.ResolvePath(p))
	return err == nil && !fi.IsDir()
}

// baseDir resolves one base-directory variable: an absolute value wins, a
// relative or empty one is ignored in favour of $Home/<def> (spec: "must be
// absolute ... may not exist"), and with no $HOME the result is "".
func baseDir(v, home, def string) string {
	if filepath.IsAbs(v) {
		return filepath.Clean(v)
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, def)
}

// dirList parses a ':'-separated XDG path list (XDG_CONFIG_DIRS,
// XDG_DATA_DIRS). Empty components fall back to the spec default for that
// component, relative components are dropped, and a list that ends up empty
// falls back to the whole default. Duplicates are removed, first wins.
func dirList(raw string, def []string) []string {
	out := make([]string, 0, len(def)+2)
	seen := make(map[string]bool)
	push := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || !filepath.IsAbs(p) {
			return // spec: relative paths must be ignored
		}
		p = filepath.Clean(p)
		if seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, part := range strings.Split(raw, ":") {
		if strings.TrimSpace(part) == "" {
			// Empty component ⇒ the spec default for that component.
			for _, d := range def {
				push(d)
			}
			continue
		}
		push(part)
	}
	if len(out) == 0 {
		for _, d := range def {
			push(d)
		}
	}
	return out
}

// dataDirs is dirList with the user directory in front, which is what both
// GLib and shared-mime-info assume: ~/.local/share beats $XDG_DATA_DIRS.
func dataDirs(raw, user string) []string {
	dirs := dirList(raw, specDataDirs)
	if user == "" {
		return dirs
	}
	out := make([]string, 0, len(dirs)+1)
	out = append(out, user)
	for _, d := range dirs {
		if filepath.Clean(d) == user {
			continue
		}
		out = append(out, d)
	}
	return out
}

// splitCSV splits an XDG list on sep, trimming spaces and dropping empty
// fields. XDG_CURRENT_DESKTOP, LANGUAGE and friends are ':'-separated lists;
// the name is kept because the same helper serves comma lists later.
func splitCSV(s string, sep byte) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, string(sep))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// localeRaw picks the locale the same way the desktop does: LANGUAGE, then
// LC_ALL, then LC_MESSAGES, then LANG. LANGUAGE is a list; its first entry
// decides.
func localeRaw(getenv func(string) string) string {
	for _, key := range []string{"LANGUAGE", "LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(getenv(key))
		if v == "" {
			continue
		}
		if key == "LANGUAGE" {
			if all := splitCSV(v, ':'); len(all) > 0 {
				v = all[0]
			}
		}
		return v
	}
	return ""
}

// cutLocale reduces "th_TH.UTF-8@euro" to "th_TH" (plan §5.1).
func cutLocale(raw string) string {
	s := strings.TrimSpace(raw)
	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	return s
}

// abs cleans a path and makes it absolute when possible; "" stays "".
func abs(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return filepath.Clean(p)
}

// resolveHome is the non-test source of $HOME. There is deliberately no
// passwd fallback: an environment without $HOME must be reported as invalid
// (Valid() == false), not quietly patched with /etc/passwd.
func resolveHome() string {
	return strings.TrimSpace(os.Getenv("HOME"))
}
