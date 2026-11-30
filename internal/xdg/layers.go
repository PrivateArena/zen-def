package xdg

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// LayerKind says which role a file plays in the lookup chain. It is what the
// UI prints as the provenance badge ("shadow", "system", "defaults").
type LayerKind uint8

// The registry layer kinds. This block is a DECLARATION list, not an order:
// registry precedence is owned by registrySteps below, which is the only
// thing RegistryLayers walks. Do not rank by the numeric values or by the
// declaration order here.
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
	// LayerDefaults is a vendor defaults.list: never user-writable.
	LayerDefaults
	// LayerDataApps is <dir>/applications/mimeapps.list from $XDG_DATA_DIRS.
	LayerDataApps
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

// ShadowName is the file name a desktop token gets for its registry: the ONE
// spelling of the <desktop>-mimeapps.list rule. ShadowName("XFCE") ==
// "xfce-mimeapps.list". The token is trimmed and lower-cased because that is
// what GLib and xdg-mime do; an empty token yields the plain registry name,
// which is what RegistryPath relies on for the unshadowed file.
func ShadowName(desktopPart string) string {
	return strings.ToLower(strings.TrimSpace(desktopPart)) + registrySuffix
}

// ShadowGlob is the file-name pattern that matches every shadow registry —
// "*" plus the suffix ShadowName appends, so a matcher can never drift from
// the constructor.
func ShadowGlob() string { return "*" + registrySuffix }

// RegistryPath is the registry file name for one directory and desktop token:
// RegistryPath("/home/u/.config", "XFCE") == "/home/u/.config/xfce-mimeapps.list",
// RegistryPath("/etc/xdg", "") == "/etc/xdg/mimeapps.list".
// It is the path builder over ShadowName, the owner of the name rule.
func RegistryPath(dir, desktopPart string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, ShadowName(desktopPart))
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

// layerCandidate is one file a precedence step offers. missingOK says the
// file is kept as a layer even when it is not on disk (provenance: the UI
// names the places it asked); false means "list it only when it is really
// there", which keeps the table readable on a bare system.
type layerCandidate struct {
	path      string
	missingOK bool
}

// layerStep is one rung of registry precedence: the kind it produces, and
// the files it offers, left to right. THE ORDER OF registrySteps IS THE
// PRECEDENCE (plan §5.1, F15 as corrected by F22/F25/F26 — leftmost wins
// everywhere, nothing is reversed): RegistryLayers walks the table and
// nothing else decides. To change which file wins, move a step in the table.
type layerStep struct {
	kind       LayerKind
	writable   bool
	candidates func(e Env) []layerCandidate
}

// registrySteps is the single source of truth for registry precedence.
var registrySteps = []layerStep{
	// 1. The session shadow. It is a layer only when XDG_CURRENT_DESKTOP is
	// set and non-empty (F22, corrected): with the variable unset neither
	// GLib nor xdg-mime reads any *-mimeapps.list, and there is no "xfce"
	// fallback — the old one was a measurement error. The file itself may be
	// missing: it is still the layer the session would use the moment it
	// appears (F7), so it is kept for provenance.
	{kind: LayerShadowRegistry, writable: true, candidates: func(e Env) []layerCandidate {
		part := e.DesktopIDPart()
		if part == "" {
			return nil
		}
		return []layerCandidate{{RegistryPath(e.ConfigHome, part), true}}
	}},
	// 2. The user registry: the file we always write.
	{kind: LayerUser, writable: true, candidates: func(e Env) []layerCandidate {
		if e.ConfigHome == "" {
			return nil
		}
		return []layerCandidate{{filepath.Join(e.ConfigHome, registryName), true}}
	}},
	// 3. $XDG_CONFIG_DIRS left to right: the leftmost dir wins (F25), and
	// inside one dir the prefixed file beats the plain one.
	{kind: LayerConfigDirs, candidates: func(e Env) []layerCandidate {
		var out []layerCandidate
		for _, dir := range e.ConfigDirs {
			if e.MenuPrefix != "" {
				out = append(out, layerCandidate{filepath.Join(dir, strings.ToLower(e.MenuPrefix)+registryName), false})
			}
			out = append(out, layerCandidate{filepath.Join(dir, registryName), true})
		}
		return out
	}},
	// 4. The deprecated user file (F4), listed only when it is really there.
	{kind: LayerLegacy, candidates: func(e Env) []layerCandidate {
		return []layerCandidate{{filepath.Join(e.DataHome, appsSubdir, registryName), false}}
	}},
	// 5. Vendor defaults (F26): the user data home first, then every data
	// directory left to right, <prefix>defaults.list before defaults.list.
	// DataDirs starts with DataHome, so the plain user file added first is
	// never repeated; a prefixed user file, if one exists, slots in at the
	// head of the data-dir pass. Nothing under $XDG_CONFIG_DIRS belongs in
	// this block: neither GLib nor xdg-mime reads it (F26).
	{kind: LayerDefaults, candidates: func(e Env) []layerCandidate {
		out := []layerCandidate{{filepath.Join(e.DataHome, appsSubdir, defaultsName), false}}
		for _, dir := range e.DataDirs {
			if e.MenuPrefix != "" {
				out = append(out, layerCandidate{filepath.Join(dir, appsSubdir, strings.ToLower(e.MenuPrefix)+defaultsName), false})
			}
			out = append(out, layerCandidate{filepath.Join(dir, appsSubdir, defaultsName), false})
		}
		return out
	}},
	// 6. Each data directory's applications file, left to right. DataDirs
	// starts with DataHome, whose file was layer 4, so 6 never repeats 4.
	{kind: LayerDataApps, candidates: func(e Env) []layerCandidate {
		var out []layerCandidate
		for _, dir := range e.DataDirs {
			out = append(out, layerCandidate{filepath.Join(dir, appsSubdir, registryName), false})
		}
		return out
	}},
}

// RegistryLayers returns every registry file that takes part in a lookup,
// highest precedence first, by walking registrySteps — the owner of the
// order (see the table for the per-rung rules). Missing files are kept
// (provenance) where a user or a distro is expected to put them.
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

	for _, step := range registrySteps {
		for _, c := range step.candidates(e) {
			add(c.path, step.kind, step.writable, c.missingOK)
		}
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
			Path:    e.ResolvePath(filepath.Join(e.ConfigHome, ShadowName(d))),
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
	name := ShadowName(desktop)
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

// WinningShadow is the ONE place that decides "does a shadow beat what we
// are about to write, and which file": the existing $ConfigHome/*-mimeapps.list
// that Wins for BOTH consumers right now (F22). ok is false when there is
// none. Every caller — write targets, plan warnings, the shadow write —
// asks this question here, never by re-scanning ShadowRegistries.
func (e Env) WinningShadow() (Shadow, bool) {
	for _, s := range e.ShadowRegistries() {
		if s.Wins && s.Path != "" {
			return s, true
		}
	}
	return Shadow{}, false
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
	if s, ok := e.WinningShadow(); ok && !slices.Contains(out, s.Path) {
		out = append(out, s.Path)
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
func (e Env) IconDirs() []string { return e.IconDirsTheme("") }

// IconDirsTheme is IconDirs with the icon theme NAMED instead of detected:
// "" means "ask the GTK settings, newest toolkit first", which is every call
// that existed before the `icon_theme` key. The name arrives as an argument
// because internal/xdg must not import internal/config, and the Env stays the
// immutable value it is.
func (e Env) IconDirsTheme(theme string) []string {
	if theme == "" {
		theme = e.gtkIconThemeName()
	}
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
	if theme != "" && theme != hicolor {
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

// IconThemeDirs lists the directories one icon theme would be found in, user
// directory first, rooted — the same slots IconDirsTheme puts the named theme
// in, and therefore the honest answer to "which directories did you search?"
// when a settings file names a theme this box has not got.
func (e Env) IconThemeDirs(theme string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, e.ResolvePath(p))
	}
	if e.DataHome != "" {
		add(filepath.Join(e.DataHome, iconsSubdir, theme))
	}
	for _, dir := range e.DataDirs {
		add(filepath.Join(dir, iconsSubdir, theme))
	}
	return out
}

// HasIconTheme reports whether a theme is really installed: one of the
// directories IconThemeDirs lists holds the index.theme that describes it.
// Read-only, rooted, and the question behind the startup note that says a
// named theme was not found (an icon theme without an index.theme is a
// directory, not a theme: the freedesktop spec says so).
func (e Env) HasIconTheme(theme string) bool {
	for _, dir := range e.IconThemeDirs(theme) {
		if fi, err := os.Stat(filepath.Join(dir, "index.theme")); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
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

// gtkIconThemeName reads gtk-icon-theme-name from the user's GTK settings,
// walking gtkSettingsSubdirs (the owner of the order) and taking the first
// file that speaks. "" when unset — it is a hint, never an error.
// Read-only, honours Root, and parses through settingValues like every other
// settings question — no second INI reader.
func (e Env) gtkIconThemeName() string {
	if e.ConfigHome == "" {
		return ""
	}
	for _, sub := range gtkSettingsSubdirs {
		if vals := e.settingValues(filepath.Join(sub, "settings.ini"), gtkIconThemeKeys); len(vals) > 0 {
			return vals[0]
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

// XfceHelpersRC is the one file the Xfce helper mechanism reads:
// $ConfigHome/xfce4/helpers.rc, Root-resolved (F11). xdg-settings greps
// "^WebBrowser=" there; zen-def patches the same line through PatchKV, and
// both the writer and the preview text ask this question here.
func (e Env) XfceHelpersRC() string {
	return e.ResolvePath(filepath.Join(e.ConfigHome, "xfce4", "helpers.rc"))
}

// XfceHelperDir is the directory the helper .desktop files live in:
// $DataHome/xfce4/helpers, Root-resolved.
func (e Env) XfceHelperDir() string {
	return e.ResolvePath(filepath.Join(e.DataHome, "xfce4", "helpers"))
}
