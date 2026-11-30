package xdg

// What the desktop itself says about light and dark.
//
// zen-def runs no subprocesses and is deliberately not a portal client (plan
// D-6, "godbus: we are not a portal"), so the answer comes from the files the
// desktop writes for itself — the same trick as gtkIconThemeName below, and
// with the same contract: a hint, never an error, "" when nothing on disk
// speaks, and Root-honoured so a fixture tree can carry its own answer.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Colour scheme values returned by ColourScheme.
const (
	ColourDark  = "dark"
	ColourLight = "light"
)

// gtkSettingsSubdirs is the read order of the GTK settings files, NEWEST UI
// toolkit first: a GTK4-era desktop writes gtk-4.0/settings.ini, and a stale
// gtk-3.0 settings.ini must not outvote the modern file. This is the ONE
// list: colour detection (gtkColourScheme) and the icon-theme hint
// (gtkIconThemeName) both walk it, in this order, first file that speaks wins.
var gtkSettingsSubdirs = []string{"gtk-4.0", "gtk-3.0", "gtk-2.0"}

// gtkIconThemeKeys is the key the icon-theme hint is read under; it lives
// with gtkSettingsSubdirs because gtkIconThemeName is the only reader.
var gtkIconThemeKeys = []string{"gtk-icon-theme-name"}

// The keys that answer the question, in the order they are trusted. A key with
// a group prefix matches only in that group; a bare key matches in any group.
// Plasma 5 writes kdeglobals' colour scheme under [General], Plasma 6 under
// [Appearance]; [Icons] Theme= is the icon theme and must never be mistaken for
// the colour scheme, which is why kdeglobals is matched per group while the
// GTK keys — whose names are unambiguous — are not.
var (
	kdeThemeKeys = []string{"general.colorscheme", "appearance.colorscheme", "general.theme", "appearance.theme"}

	// kdeColourKeys name the actual colours Plasma wrote into the same file. A
	// scheme's NAME is a hint a theme is free not to honour — "Breeze Night" is
	// dark and never says so — so where the colour table exists, it wins.
	kdeColourKeys = []string{
		"colors:window.backgroundnormal",
		"colors:view.backgroundnormal",
		"colors:button.backgroundnormal",
		"general.background",
	}

	gtkPreferDark = []string{"gtk-application-prefer-dark-theme"}
	gtkThemeName  = []string{"gtk-theme-name"}
)

// Xfce keeps the answer in an xfconf channel file. The shape is a nested map,
// so one line has to carry the property name, the boolean type and the true
// value: matching the word "dark" anywhere in the file would read
// ThemeName="Adwaita-dark-but-not-dark-mode" as a dark-mode signal, which is a
// different question.
const (
	xfceDarkName = `name="ApplicationPreferDarkTheme"`
	xfceDarkType = `type="bool"`
	xfceDarkTrue = `value="true"`
)

// ColourProbe is the desktop's own answer, and the answer a caller should
// paint with. The two differ exactly when nothing on disk spoke: a desktop
// that keeps its preference in a binary database (GNOME, MATE, Cinnamon in
// dconf) says nothing to a program that reads no database, and zen-def then
// needs an answer of its own — which is the settings file's
// `theme_when_undetected`, handed in here as an argument because internal/xdg
// must not import internal/config.
type ColourProbe struct {
	// Detected is what a settings file or $GTK_THEME said: ColourDark,
	// ColourLight, or "" when nothing readable did.
	Detected string
	// Colour is Detected when a probe answered, and the caller's fallback
	// (ColourDark, ColourLight, or "" when it passed no answer) when none did.
	Colour string
	// Source is the file that answered, or "" when nothing did (or when
	// $GTK_THEME or the caller's fallback did). A note can name it.
	Source string
}

// ColourOptions is everything a caller that HAS a settings file adds to the
// colour question. Both fields are zero for the probe as it ran before either
// key existed, which is what makes `ColourScheme()` the no-options answer.
type ColourOptions struct {
	// ExtraFiles are GTK-style settings.ini paths — absolute, or `~` and
	// HOME-relative — probed BEFORE the built-in GTK candidates, with the same
	// keys and the same first-file-that-speaks rule (`theme_files`). They reach
	// the colour question only: the icon-theme hint keeps its own detection,
	// which `icon_theme` overrides outright.
	ExtraFiles []string
	// WhenUndetected is the colour to answer with when every probe stays
	// silent: ColourDark, ColourLight, or "" for the honest silence
	// (`theme_when_undetected`).
	WhenUndetected string
}

// ColourScheme reports what the user's desktop settings ask for: ColourDark,
// ColourLight or "" when nothing readable says (which is the honest answer for
// a desktop that keeps its preference in a binary database zen-def will not
// shell out to read).
//
// Read-only, honours Root, and cheap: it stops at the first file that speaks.
func (e Env) ColourScheme() string { return e.ProbeColour(ColourOptions{}).Detected }

// ProbeColour is ColourScheme with the settings file's two answers in it: the
// files to ask before the ones zen-def knows, and the colour to wear when
// nothing answers. Every file is read at most once, in the order the probes
// have always used, stopping at the first one that speaks.
func (e Env) ProbeColour(o ColourOptions) ColourProbe {
	type answer struct {
		colour, path string
	}
	ask := []func() answer{
		// KDE first: it is the only desktop that writes a plain-text answer,
		// and the one whose users see zen-def in their Settings menu
		// (packaging).
		func() answer { return answer{colour: e.kdeColourScheme(), path: e.settingsPath("kdeglobals")} },
		func() answer {
			c, p := e.gtkColourScheme(o.ExtraFiles)
			return answer{colour: c, path: p}
		},
		func() answer {
			return answer{colour: e.xfceColourScheme(), path: e.settingsPath(e.xfceSettingsPath())}
		},
	}
	for _, q := range ask {
		if a := q(); a.colour != "" {
			return ColourProbe{Detected: a.colour, Colour: a.colour, Source: a.path}
		}
	}
	// Last, because a shell line outlives the desktop setting it once matched:
	// the files are asked first, and $GTK_THEME answers only when they are
	// silent. It is in the Env rather than read here, so a test that injects
	// the environment gets the answer it wrote (F22's measurement trap).
	if strings.Contains(strings.ToLower(e.themeHint), "dark") {
		return ColourProbe{Detected: ColourDark, Colour: ColourDark}
	}
	if o.WhenUndetected == ColourDark || o.WhenUndetected == ColourLight {
		return ColourProbe{Colour: o.WhenUndetected}
	}
	return ColourProbe{}
}

// kdeColourScheme reads $ConfigHome/kdeglobals: the colour table first, the
// scheme name second, because the table is what the desktop will paint.
func (e Env) kdeColourScheme() string {
	if e.ConfigHome == "" {
		return ""
	}
	if vals := e.settingValues("kdeglobals", kdeColourKeys); len(vals) > 0 {
		if c, ok := classifyRGB(vals[0]); ok {
			return c
		}
	}
	return classifyFirst(e.settingValues("kdeglobals", kdeThemeKeys))
}

// gtkColourScheme reads the GTK settings files: an explicit
// prefer-dark=true wins, otherwise the theme's own name is the evidence.
// The files the caller named (ColourOptions.ExtraFiles, in its order) are
// asked BEFORE the built-in candidates; the returned path is the file that
// answered, so a note can name it.
func (e Env) gtkColourScheme(extra []string) (string, string) {
	for _, path := range e.gtkSettingsFiles(extra) {
		if vals := e.settingValues(path, gtkPreferDark); len(vals) > 0 {
			if isTrue(vals[0]) {
				return ColourDark, e.settingsPath(path)
			}
			// "false" is only half an answer: the theme's own name may still say
			// dark, and a user who set both meant the name.
		}
		if c := classifyFirst(e.settingValues(path, gtkThemeName)); c != "" {
			return c, e.settingsPath(path)
		}
	}
	return "", ""
}

// gtkSettingsFiles is the whole GTK read order in one list: the files the
// settings file named, in the order it named them, then the built-in
// candidates newest toolkit first (gtkSettingsSubdirs owns that order, and
// gtkIconThemeName walks the same list). Empty paths and duplicates are
// dropped, so a file named twice cannot be read twice.
func (e Env) gtkSettingsFiles(extra []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, p := range extra {
		add(strings.TrimSpace(p))
	}
	if e.ConfigHome == "" {
		return out // the built-in candidates all live under it
	}
	for _, sub := range gtkSettingsSubdirs {
		add(filepath.Join(sub, "settings.ini"))
	}
	return out
}

// xfceSettingsPath is the channel file xfceColourScheme reads, ConfigHome-
// relative: named once so the probe and a note cannot disagree about it.
func (e Env) xfceSettingsPath() string {
	return filepath.Join("xfce4", "xfconf", "xfce-perchannel-xml", "xsettings.xml")
}

// xfceColourScheme reads the Xfce channel file for the one property that means
// dark mode.
func (e Env) xfceColourScheme() string {
	if e.ConfigHome == "" {
		return ""
	}
	data, err := os.ReadFile(e.ResolvePath(filepath.Join(e.ConfigHome, e.xfceSettingsPath())))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, xfceDarkName) && strings.Contains(line, xfceDarkType) &&
			strings.Contains(line, xfceDarkTrue) {
			return ColourDark
		}
	}
	return ""
}

// settingValues returns every value in the file whose key is wanted, in file
// order, for keys given in trust order. It is not an INI parser: it tracks the
// current group header and splits on the first "=", which is all "which
// theme?" needs. Missing file or missing key ⇒ nothing.
func (e Env) settingValues(path string, keys []string) []string {
	data, err := os.ReadFile(e.settingsPath(path))
	if err != nil {
		return nil
	}
	return settingValuesIn(string(data), keys)
}

// settingsPath resolves one settings-file path the way every probe reads it:
// a bare path is ConfigHome-relative (that is how the built-in candidates and
// kdeglobals are spelled), a "~/"-prefixed one is HOME-relative and an
// absolute one stands — the two spellings a `theme_files` entry may use — and
// all three then go through ResolvePath, so a ZENDEF_ROOT run keeps the read
// inside its tree instead of believing the developer's own dotfiles.
func (e Env) settingsPath(path string) string {
	switch {
	case path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~\\"):
		rest := strings.TrimPrefix(strings.TrimPrefix(path, "~"), "/")
		return e.ResolvePath(filepath.Join(e.Home, rest))
	case filepath.IsAbs(path):
		return e.ResolvePath(path)
	default:
		return e.ResolvePath(filepath.Join(e.ConfigHome, path))
	}
}

// settingValuesIn is the parser: the same trust-order answer for the keys of
// one file's bytes, shared by every reader so no second INI parser exists.
func settingValuesIn(text string, keys []string) []string {
	want := make(map[string]int, len(keys)) // lowercased key or "group.key" → trust rank
	for i, k := range keys {
		want[strings.ToLower(k)] = i
	}
	type hit struct {
		rank int
		val  string
	}
	var hits []hit
	group := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			group = strings.ToLower(line[1 : len(line)-1])
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		rank, ok := want[key]
		if !ok {
			rank, ok = want[group+"."+key]
		}
		if !ok {
			continue
		}
		if v := strings.TrimSpace(value); v != "" {
			hits = append(hits, hit{rank: rank, val: v})
		}
	}
	// Trust order first, file order within one rank: [Icons] Theme= must not win
	// the race against [General] ColorScheme= because of where they sit.
	var out []string
	for rank := 0; rank < len(keys); rank++ {
		for _, h := range hits {
			if h.rank == rank {
				out = append(out, h.val)
			}
		}
	}
	return out
}

// classifyFirst returns the first name that says dark or light.
func classifyFirst(vals []string) string {
	for _, v := range vals {
		if c := classify(v); c != "" {
			return c
		}
	}
	return ""
}

// classify answers "dark", "light" or "" for a theme or colour-scheme name.
func classify(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "dark"):
		return ColourDark
	case strings.Contains(n, "light"):
		return ColourLight
	}
	return ""
}

// DarkLuminance is the brightness line between a dark and a light colour: a
// colour whose Rec. 601 luma (Luminance) is at or below it gets white text /
// "dark" treatment. 150, not 128: the midpoint misjudges the saturated
// mid-greys and mid-blues desktop themes actually ship, and both the KDE
// colour table and the UI's letter badges ask THIS question, so one number
// owns the answer.
const DarkLuminance = 150

// Luminance is the Rec. 601 luma of a colour — the weighted sum every
// "is this dark?" question in zen-def is answered with.
func Luminance(r, g, b uint8) float64 {
	return 0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)
}

// IsDarkRGB says "would white text read better on this colour?" — the one
// rule behind classifyRGB and the letter badges (ui.icons onColor).
func IsDarkRGB(r, g, b uint8) bool { return Luminance(r, g, b) <= DarkLuminance }

// classifyRGB reads a kdeglobals colour — "35,38,41", and the older
// "35, 38, 41:252,252,252" pattern whose first triple is the background — and
// answers by luminance. ok is false when the value is not a colour at all.
func classifyRGB(v string) (string, bool) {
	if i := strings.IndexByte(v, ':'); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ",")
	if len(parts) < 3 {
		return "", false
	}
	var c [3]int
	for i, p := range parts[:3] {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 0 || n > 255 {
			return "", false
		}
		c[i] = n
	}
	if IsDarkRGB(uint8(c[0]), uint8(c[1]), uint8(c[2])) {
		return ColourDark, true
	}
	return ColourLight, true
}

// isTrue reads the three spellings a settings file uses for yes.
func isTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes":
		return true
	}
	return false
}
