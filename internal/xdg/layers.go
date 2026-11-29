package xdg

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LayerKind says which role a file plays in the lookup chain. It is what the
// UI prints as the provenance badge ("shadow", "system", "defaults").
type LayerKind uint8

// The registry layers, in decreasing precedence (plan §5.1).
const (
	// LayerShadowRegistry is $ConfigHome/<desktop>-mimeapps.list: it beats the
	// user registry for GLib, and for xdg-mime too when it names the session
	// desktop (F7, F22). Written only behind an explicit per-change checkbox
	// (D16).
	LayerShadowRegistry LayerKind = iota + 1
	// LayerUser is $ConfigHome/mimeapps.list: our default write target.
	LayerUser
	// LayerConfigDirs is <dir>/mimeapps.list from $XDG_CONFIG_DIRS.
	LayerConfigDirs
	// LayerLegacy is the deprecated $DataHome/applications/mimeapps.list (F4).
	LayerLegacy
	// LayerDataApps is <dir>/applications/mimeapps.list from $XDG_DATA_DIRS.
	LayerDataApps
	// LayerDefaults is a vendor defaults.list: never user-writable.
	LayerDefaults
)

// String implements fmt.Stringer for badges and test output.
func (k LayerKind) String() string {
	switch k {
	case LayerShadowRegistry:
		return "shadow"
	case LayerUser:
		return "user"
	case LayerConfigDirs:
		return "config-dirs"
	case LayerLegacy:
		return "legacy"
	case LayerDataApps:
		return "data-apps"
	case LayerDefaults:
		return "defaults"
	}
	return "unknown"
}

// Layer is one file in the lookup chain. Path is Root-prefixed, i.e. ready to
// open. A layer whose file does not exist is kept on purpose: the UI says
// "no default set (looked in …)" instead of pretending the file was never a
// candidate (plan §5.1 "MISSING FILES KEPT").
type Layer struct {
	Path     string
	Kind     LayerKind
	Writable bool // this tool may write the file (user registry, shadow on opt-in)
}

// RegistryPath is the registry file name for one directory and desktop token:
// RegistryPath("/home/u/.config", "XFCE") == "/home/u/.config/xfce-mimeapps.list",
// RegistryPath("/etc/xdg", "") == "/etc/xdg/mimeapps.list".
// The desktop part is lower-cased because that is what GLib and xdg-mime do.
func RegistryPath(dir, desktopPart string) string {
	if dir == "" {
		return ""
	}
	name := strings.ToLower(strings.TrimSpace(desktopPart)) + registrySuffix
	return filepath.Join(dir, name)
}

const (
	registryName   = "mimeapps.list"
	registrySuffix = "-mimeapps.list"
	defaultsName   = "defaults.list"

	// glibHardcodedShadow is the desktop GLib falls back to when it has
	// nothing better to go on: g_get_current_desktop() answers "xfce" from
	// Xdg/CurrentDesktop and friends, so xfce-mimeapps.list is read even with
	// XDG_CURRENT_DESKTOP unset, which xdg-mime is not (F22, executed).
	glibHardcodedShadow = "xfce"

	// appsSubdir / mimeSubdir / iconsSubdir / pixmapsSubdir are the fixed
	// directory names under a data directory.
	appsSubdir    = "applications"
	mimeSubdir    = "mime"
	iconsSubdir   = "icons"
	pixmapsSubdir = "pixmaps"

	hicolor = "hicolor"
)

// DesktopIDPart is the first ':'-separated token of XDG_CURRENT_DESKTOP,
// lower-cased: "XFCE" -> "xfce". "" when the variable is unset, in which case
// there is no session shadow file to read (but see F22 in ShadowRegistries).
func (e Env) DesktopIDPart() string {
	if len(e.CurrentDesktop) == 0 {
		return ""
	}
	return strings.ToLower(e.CurrentDesktop[0])
}

// SessionType is $XDG_SESSION_TYPE ("x11", "wayland", "tty", "").
func (e Env) SessionType() string { return e.sessionType }

// RegistryLayers returns every registry file that takes part in a lookup,
// highest precedence first. Missing files are kept (provenance) for the
// locations a user or a distro is expected to put them; the more exotic
// locations (legacy, data dirs, defaults) are listed only when the file is
// really there, so the table stays readable on a bare system.
//
// Order (plan §5.1 / F15, and the F22 correction):
//
//  1. $ConfigHome/<desktop>-mimeapps.list   LayerShadowRegistry
//  2. $ConfigHome/mimeapps.list              LayerUser
//  3. $XDG_CONFIG_DIRS (reversed)            LayerConfigDirs
//  4. $DataHome/applications/mimeapps.list   LayerLegacy
//  5. $DataDirs/applications/mimeapps.list   LayerDataApps
//  6. defaults.list                           LayerDefaults
func (e Env) RegistryLayers() []Layer {
	var out []Layer
	seen := make(map[string]bool)

	add := func(path string, kind LayerKind, writable, missingOK bool) {
		if path == "" {
			return
		}
		clean := filepath.Clean(path)
		if seen[clean] {
			return
		}
		if !missingOK && !e.exists(clean) {
			return
		}
		seen[clean] = true
		out = append(out, Layer{Path: e.ResolvePath(clean), Kind: kind, Writable: writable})
	}

	// 1. the session shadow. With XDG_CURRENT_DESKTOP unset GLib still reads
	// xfce-mimeapps.list (F22), so that file is the shadow layer then as well.
	if part := e.DesktopIDPart(); part != "" {
		add(RegistryPath(e.ConfigHome, part), LayerShadowRegistry, true, true)
	} else if e.ConfigHome != "" {
		add(RegistryPath(e.ConfigHome, glibHardcodedShadow), LayerShadowRegistry, true, false)
	}

	// 2. the user registry: the file we always write.
	if e.ConfigHome != "" {
		add(filepath.Join(e.ConfigHome, registryName), LayerUser, true, true)
	}

	// 3. $XDG_CONFIG_DIRS, reversed: the highest index wins (plan §5.1).
	for i := len(e.ConfigDirs) - 1; i >= 0; i-- {
		dir := e.ConfigDirs[i]
		if e.MenuPrefix != "" {
			add(filepath.Join(dir, strings.ToLower(e.MenuPrefix)+registryName), LayerConfigDirs, false, false)
		}
		add(filepath.Join(dir, registryName), LayerConfigDirs, false, true)
	}

	// 4./5. the deprecated user file, then each data directory's applications
	// file. DataDirs starts with DataHome, so 5 never repeats 4.
	add(filepath.Join(e.DataHome, appsSubdir, registryName), LayerLegacy, false, false)
	for _, dir := range e.DataDirs {
		add(filepath.Join(dir, appsSubdir, registryName), LayerDataApps, false, false)
	}

	// 6. vendor defaults: $XDG_CONFIG_DIRS reversed, then the data directories
	// reversed, both per plan §5.1 and xdg-mime's read chain (F15).
	for i := len(e.ConfigDirs) - 1; i >= 0; i-- {
		add(filepath.Join(e.ConfigDirs[i], appsSubdir, defaultsName), LayerDefaults, false, false)
	}
	for i := len(e.DataDirs) - 1; i >= 0; i-- {
		if e.MenuPrefix != "" {
			add(filepath.Join(e.DataDirs[i], appsSubdir, strings.ToLower(e.MenuPrefix)+defaultsName), LayerDefaults, false, false)
		}
		add(filepath.Join(e.DataDirs[i], appsSubdir, defaultsName), LayerDefaults, false, false)
	}

	return out
}

// RegistryWriteTarget is the one file a plain "make this the default" writes:
// $ConfigHome/mimeapps.list, always, whatever else exists (D5). Rooted, so it
// can be handed straight to the writer. "" when there is no place to write.
func (e Env) RegistryWriteTarget() string {
	if e.ConfigHome == "" {
		return ""
	}
	return e.ResolvePath(filepath.Join(e.ConfigHome, registryName))
}

// Shadow is one <desktop>-mimeapps.list next to the user registry, plus how
// much it actually interferes.
type Shadow struct {
	Path    string // Rooted; ready to read or (after confirmation) write
	Desktop string // the lower-cased desktop token, e.g. "xfce"
	Wins    bool   // overrides our write for BOTH GLib and xdg-mime
	Why     string // the two-consumer explanation the UI prints verbatim
}

// ShadowRegistries lists the desktop-specific registry files that shadow
// $ConfigHome/mimeapps.list: glob($ConfigHome/*-mimeapps.list) ∪
// {xfce-mimeapps.list}. The xfce entry is in the candidate set unconditionally
// because GLib reads it even with XDG_CURRENT_DESKTOP unset while xdg-mime does
// not (F22) — a "warn only when the env var mentions it" rule would miss the
// one case that bites on an Xfce box.
//
// Only files that exist are reported: a shadow you do not have cannot win.
func (e Env) ShadowRegistries() []Shadow {
	if e.ConfigHome == "" {
		return nil
	}
	dir := e.ResolvePath(e.ConfigHome)
	names := make(map[string]bool)
	if des, err := os.ReadDir(dir); err == nil {
		for _, d := range des {
			if d.IsDir() {
				continue
			}
			n := d.Name()
			if strings.HasSuffix(n, registrySuffix) && len(n) > len(registrySuffix) {
				names[strings.ToLower(strings.TrimSuffix(n, registrySuffix))] = true
			}
		}
	}
	// F22: xfce-mimeapps.list counts even when the glob missed it and no
	// session desktop asks for it.
	if e.exists(filepath.Join(e.ConfigHome, glibHardcodedShadow+registrySuffix)) {
		names[glibHardcodedShadow] = true
	}
	if len(names) == 0 {
		return nil
	}

	desktops := make([]string, 0, len(names))
	for d := range names {
		desktops = append(desktops, d)
	}
	sort.Strings(desktops)

	part := e.DesktopIDPart()
	out := make([]Shadow, 0, len(desktops))
	for _, d := range desktops {
		s := Shadow{
			Path:    e.ResolvePath(filepath.Join(e.ConfigHome, d+registrySuffix)),
			Desktop: d,
		}
		s.Wins, s.Why = e.shadowVerdict(d, part)
		out = append(out, s)
	}
	return out
}

// shadowVerdict applies the two-consumer rule of F22 to one shadow file.
func (e Env) shadowVerdict(desktop, part string) (bool, string) {
	name := desktop + registrySuffix
	switch {
	case part != "" && desktop == part:
		return true, fmt.Sprintf(
			"%s is the session desktop: both GLib and xdg-mime read %s, and it shadows %s. "+
				"Writing only %s would not change what opens this type.",
			part, name, registryName, registryName)
	case desktop == glibHardcodedShadow && part == "":
		return false, fmt.Sprintf(
			"XDG_CURRENT_DESKTOP is unset: GLib still reads %s (hardcoded Xfce fallback, F22) "+
				"and would use it, while xdg-mime reads %s only. Consumers disagree.",
			name, registryName)
	case desktop == glibHardcodedShadow:
		return false, fmt.Sprintf(
			"GLib reads %s anyway (hardcoded Xfce fallback, F22); xdg-mime does not, "+
				"because the session desktop is %q. Consumers disagree.", name, part)
	default:
		return false, fmt.Sprintf(
			"%s is read only when it names the session desktop (currently %q); "+
				"neither GLib nor xdg-mime looks at it right now.", name, part)
	}
}

// EffectiveWriteTargets are the files a plan may have to touch to actually
// change behaviour: our registry, plus every shadow that at least one consumer
// reads for this session (so the preview can offer the same patch against it,
// D16). Order is the order a writer should follow.
func (e Env) EffectiveWriteTargets() []string {
	var out []string
	if p := e.RegistryWriteTarget(); p != "" {
		out = append(out, p)
	}
	part := e.DesktopIDPart()
	for _, s := range e.ShadowRegistries() {
		readBySomeone := s.Wins || s.Desktop == glibHardcodedShadow || (part != "" && s.Desktop == part)
		if readBySomeone && s.Path != "" && !contains(out, s.Path) {
			out = append(out, s.Path)
		}
	}
	return out
}

// MimeDirs lists the shared-mime-info directories, user first: GLib and
// shared-mime-info both let ~/.local/share/mime override the system, and the
// reader must mirror that order (plan §4). Rooted.
func (e Env) MimeDirs() []string {
	return e.dataSubdirs(mimeSubdir)
}

// IconDirs lists the icon lookup directories, highest precedence first:
// the user hicolor dir, the configured GTK icon theme (user then system),
// the pixmaps dirs, then the system hicolor dir. Plan D10 keeps this a flat
// fallback list rather than a theme-inheritance resolver. Rooted.
func (e Env) IconDirs() []string {
	var out []string
	seen := make(map[string]bool)
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, e.ResolvePath(p))
	}

	// 1. user hicolor
	if e.DataHome != "" {
		add(filepath.Join(e.DataHome, iconsSubdir, hicolor))
	}
	// 2. the theme the user's GTK settings ask for, user then system
	if theme := e.gtkIconThemeName(); theme != "" && theme != hicolor {
		if e.DataHome != "" {
			add(filepath.Join(e.DataHome, iconsSubdir, theme))
		}
		for _, dir := range e.DataDirs {
			add(filepath.Join(dir, iconsSubdir, theme))
		}
	}
	// 3. pixmaps, then 4. the system hicolor last
	for _, dir := range e.DataDirs {
		add(filepath.Join(dir, pixmapsSubdir))
	}
	for _, dir := range e.DataDirs {
		add(filepath.Join(dir, iconsSubdir, hicolor))
	}
	return out
}

// LocaleCandidates is the fallback chain for reading Name[...]/Comment[...]:
// the raw locale, its language_COUNTRY form, the bare language, then en_US and
// the C locale. For LANG=th_TH.UTF-8: th_TH.UTF-8, th_TH, th, en_US, C.
func (e Env) LocaleCandidates() []string {
	raw := e.localeRaw
	if raw == "" {
		raw = e.Locale
	}
	var out []string
	seen := make(map[string]bool)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}

	if s := strings.TrimSpace(raw); s != "" {
		// A locale modifier (@euro …) is not part of a desktop locale key.
		if i := strings.IndexByte(s, '@'); i >= 0 {
			s = s[:i]
		}
		add(s)
		stem := s
		if i := strings.IndexByte(stem, '.'); i >= 0 {
			stem = stem[:i]
			add(stem)
		}
		if i := strings.IndexByte(stem, '_'); i >= 0 {
			add(stem[:i])
		}
	}
	add("en_US")
	add("C")
	return out
}

// gtkIconThemeName reads gtk-icon-theme-name from the user's GTK settings
// (gtk-3.0 first, then gtk-4.0, then gtk-2.0). "" when unset — it is a hint,
// never an error. Read-only, honours Root.
func (e Env) gtkIconThemeName() string {
	if e.ConfigHome == "" {
		return ""
	}
	for _, sub := range []string{"gtk-3.0", "gtk-4.0", "gtk-2.0"} {
		data, err := os.ReadFile(e.ResolvePath(filepath.Join(e.ConfigHome, sub, "settings.ini")))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
			key, value, ok := strings.Cut(line, "=")
			if !ok || strings.TrimSpace(key) != "gtk-icon-theme-name" {
				continue
			}
			if value = strings.TrimSpace(value); value != "" {
				return value
			}
		}
	}
	return ""
}

// dataSubdirs collects <dir>/<sub> over DataHome then DataDirs, deduplicated,
// rooted, user first.
func (e Env) dataSubdirs(sub string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, dir := range e.DataDirs {
		p := filepath.Join(dir, sub)
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, e.ResolvePath(p))
	}
	return out
}

func contains(hay []string, needle string) bool {
	for _, h := range hay {
		if h == needle {
			return true
		}
	}
	return false
}
