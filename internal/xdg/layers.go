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
	// LayerUserApps is $DataHome/applications: the directory a registered
	// portable .desktop is written into (plan T1), and the first place the
	// catalog is read from.
	LayerUserApps
	// LayerSystemApps is <dir>/applications from $XDG_DATA_DIRS: read-only
	// for us (system directories need root).
	LayerSystemApps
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
	case LayerUserApps:
		return "user-apps"
	case LayerSystemApps:
		return "system-apps"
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

	// appsSubdir / mimeSubdir / iconsSubdir / pixmapsSubdir are the fixed
	// directory names under a data directory.
	appsSubdir    = "applications"
	mimeSubdir    = "mime"
	iconsSubdir   = "icons"
	pixmapsSubdir = "pixmaps"

	hicolor = "hicolor"
)

// DesktopIDPart is the first ':'-separated token of XDG_CURRENT_DESKTOP,
// lower-cased: "XFCE" -> "xfce". "" when the variable is unset or empty,
// which means there is NO session shadow file at all (F22, corrected).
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
// Order (plan §5.1, F15 as corrected by F22/F25/F26 — leftmost wins
// everywhere, nothing is reversed):
//
//  1. $ConfigHome/<desktop>-mimeapps.list   LayerShadowRegistry (only when
//     XDG_CURRENT_DESKTOP is set and non-empty — F22)
//  2. $ConfigHome/mimeapps.list              LayerUser
//  3. $ConfigDirs[i]/[<prefix>]mimeapps.list, i left to right  LayerConfigDirs
//  4. $DataHome/applications/mimeapps.list   LayerLegacy
//  5. $DataHome/applications/defaults.list, then
//     $DataDirs[i]/applications/[<prefix>]defaults.list, left to right  LayerDefaults
//  6. $DataDirs[i]/applications/mimeapps.list, i left to right   LayerDataApps
//
// A *-mimeapps.list for a DIFFERENT desktop than the session is dormant
// (F22): it is reported by ShadowRegistries as a note but never becomes a
// layer here. defaults.list is never read from $XDG_CONFIG_DIRS (F26), so
// that location is deliberately not a layer either.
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

	// 1. the session shadow. It is a layer only when XDG_CURRENT_DESKTOP is
	// set and non-empty (F22, corrected): with the variable unset neither
	// GLib nor xdg-mime reads any *-mimeapps.list, and there is no "xfce"
	// fallback — the old one was a measurement error. The file itself may be
	// missing: it is still the layer the session would use the moment it
	// appears (F7), so it is kept for provenance.
	if part := e.DesktopIDPart(); part != "" {
		add(RegistryPath(e.ConfigHome, part), LayerShadowRegistry, true, true)
	}

	// 2. the user registry: the file we always write.
	if e.ConfigHome != "" {
		add(filepath.Join(e.ConfigHome, registryName), LayerUser, true, true)
	}

	// 3. $XDG_CONFIG_DIRS left to right: the leftmost dir wins (F25), and
	// inside one dir the prefixed file beats the plain one.
	for _, dir := range e.ConfigDirs {
		if e.MenuPrefix != "" {
			add(filepath.Join(dir, strings.ToLower(e.MenuPrefix)+registryName), LayerConfigDirs, false, false)
		}
		add(filepath.Join(dir, registryName), LayerConfigDirs, false, true)
	}

	// 4. the deprecated user file (F4), listed only when it is really there.
	add(filepath.Join(e.DataHome, appsSubdir, registryName), LayerLegacy, false, false)

	// 5. vendor defaults (F26): the user data home first, then every data
	// directory left to right, <prefix>defaults.list before defaults.list.
	// DataDirs starts with DataHome, so the plain user file added first is
	// never repeated; a prefixed user file, if one exists, slots in at the
	// head of the data-dir pass. Nothing under $XDG_CONFIG_DIRS belongs in
	// this block: neither GLib nor xdg-mime reads it (F26).
	add(filepath.Join(e.DataHome, appsSubdir, defaultsName), LayerDefaults, false, false)
	for _, dir := range e.DataDirs {
		if e.MenuPrefix != "" {
			add(filepath.Join(dir, appsSubdir, strings.ToLower(e.MenuPrefix)+defaultsName), LayerDefaults, false, false)
		}
		add(filepath.Join(dir, appsSubdir, defaultsName), LayerDefaults, false, false)
	}

	// 6. each data directory's applications file, left to right. DataDirs
	// starts with DataHome, whose file was layer 4, so 6 never repeats 4.
	for _, dir := range e.DataDirs {
		add(filepath.Join(dir, appsSubdir, registryName), LayerDataApps, false, false)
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
// $ConfigHome/mimeapps.list: every existing $ConfigHome/*-mimeapps.list
// (F22, corrected: a file only shadows when XDG_CURRENT_DESKTOP names its
// desktop, so there is no unconditional "xfce" candidate — the old hardcoded
// entry rested on the measurement error F22 retracts).
//
// Only files that exist are reported: a shadow you do not have cannot win.
// A file that exists but names a different desktop is dormant: reported with
// Wins == false and a Why that names the desktop under which it would wake
// up; it never enters RegistryLayers.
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

// shadowVerdict applies the two-consumer rule of F22 (corrected) to one
// shadow file: both GLib and xdg-mime read exactly one desktop-specific
// file, and only when XDG_CURRENT_DESKTOP is set and non-empty; any other
// *-mimeapps.list is dormant.
func (e Env) shadowVerdict(desktop, part string) (bool, string) {
	name := desktop + registrySuffix
	if part != "" && desktop == part {
		return true, fmt.Sprintf(
			"%s is the session desktop file: both GLib and xdg-mime read %s, and it shadows %s. "+
				"Writing only %s would not change what opens this type.",
			part, name, registryName, registryName)
	}
	session := "XDG_CURRENT_DESKTOP is unset"
	if part != "" {
		session = fmt.Sprintf("the session desktop is %q", part)
	}
	return false, fmt.Sprintf(
		"%s is dormant: %s, and both GLib and xdg-mime read a desktop-specific file only when "+
			"XDG_CURRENT_DESKTOP names %q; neither looks at it right now. It would shadow %s the "+
			"moment a %s session starts.",
		name, session, desktop, registryName, desktop)
}

// EffectiveWriteTargets are the files a plan may have to touch to actually
// change behaviour: our registry, plus the shadow that beats it for this
// session (so the preview can offer the same patch against it, D16). A
// dormant shadow — one that no running consumer reads — is not offered.
// Order is the order a writer should follow.
func (e Env) EffectiveWriteTargets() []string {
	var out []string
	if p := e.RegistryWriteTarget(); p != "" {
		out = append(out, p)
	}
	for _, s := range e.ShadowRegistries() {
		if s.Wins && s.Path != "" && !contains(out, s.Path) {
			out = append(out, s.Path)
		}
	}
	return out
}

// ApplicationsDirs lists the .desktop directories, user first: $DataHome/
// applications (kind LayerUserApps — where a registered portable entry is
// written, T1), then every $DataDir/applications (kind LayerSystemApps),
// leftmost = highest precedence (F25). Paths are Root-prefixed. Existence is
// NOT required: the catalog globs "*.desktop" and an absent directory simply
// yields nothing (plan §4: read order mirrors the reader's own precedence).
func (e Env) ApplicationsDirs() []Layer {
	var out []Layer
	seen := make(map[string]bool)
	add := func(dir string, kind LayerKind, writable bool) {
		if dir == "" {
			return
		}
		p := filepath.Join(dir, appsSubdir)
		if seen[p] {
			return
		}
		seen[p] = true
		out = append(out, Layer{Path: e.ResolvePath(p), Kind: kind, Writable: writable})
	}
	add(e.DataHome, LayerUserApps, true)
	for _, dir := range e.DataDirs {
		add(dir, LayerSystemApps, false)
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
