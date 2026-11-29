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

// gtkSettingsSubdirs is the read order of the GTK settings files, newest UI
// toolkit first — the same order gtkIconThemeName uses.
var gtkSettingsSubdirs = []string{"gtk-3.0", "gtk-4.0", "gtk-2.0"}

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

// ColourScheme reports what the user's desktop settings ask for: ColourDark,
// ColourLight or "" when nothing readable says (which is the honest answer for
// a desktop that keeps its preference in a binary database zen-def will not
// shell out to read).
//
// Read-only, honours Root, and cheap: it stops at the first file that speaks.
func (e Env) ColourScheme() string {
	if e.ConfigHome != "" {
		// KDE first: it is the only desktop that writes a plain-text answer, and
		// the one whose users see zen-def in their Settings menu (packaging).
		if v := e.kdeColourScheme(); v != "" {
			return v
		}
		if v := e.gtkColourScheme(); v != "" {
			return v
		}
		if v := e.xfceColourScheme(); v != "" {
			return v
		}
	}
	// Last, because a shell line outlives the desktop setting it once matched:
	// the files are asked first, and $GTK_THEME answers only when they are
	// silent. It is in the Env rather than read here, so a test that injects
	// the environment gets the answer it wrote (F22's measurement trap).
	if strings.Contains(strings.ToLower(e.themeHint), "dark") {
		return ColourDark
	}
	return ""
}

// kdeColourScheme reads $ConfigHome/kdeglobals: the colour table first, the
// scheme name second, because the table is what the desktop will paint.
func (e Env) kdeColourScheme() string {
	if vals := e.settingValues("kdeglobals", kdeColourKeys); len(vals) > 0 {
		if c, ok := classifyRGB(vals[0]); ok {
			return c
		}
	}
	return classifyFirst(e.settingValues("kdeglobals", kdeThemeKeys))
}

// gtkColourScheme reads the GTK settings files: an explicit
// prefer-dark=true wins, otherwise the theme's own name is the evidence.
func (e Env) gtkColourScheme() string {
	for _, sub := range gtkSettingsSubdirs {
		path := filepath.Join(sub, "settings.ini")
		if vals := e.settingValues(path, gtkPreferDark); len(vals) > 0 {
			if isTrue(vals[0]) {
				return ColourDark
			}
			// "false" is only half an answer: the theme's own name may still say
			// dark, and a user who set both meant the name.
		}
		if c := classifyFirst(e.settingValues(path, gtkThemeName)); c != "" {
			return c
		}
	}
	return ""
}

// xfceColourScheme reads the Xfce channel file for the one property that means
// dark mode.
func (e Env) xfceColourScheme() string {
	p := filepath.Join(e.ConfigHome, "xfce4", "xfconf", "xfce-perchannel-xml", "xsettings.xml")
	data, err := os.ReadFile(e.ResolvePath(p))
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
	data, err := os.ReadFile(e.ResolvePath(filepath.Join(e.ConfigHome, path)))
	if err != nil {
		return nil
	}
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
	for _, line := range strings.Split(string(data), "\n") {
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

// darkLuminance is the same threshold the letter badges use (icons.go,
// onColor): one number for "would black text read on this?".
const darkLuminance = 150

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
	var lum float64
	for i, p := range parts[:3] {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 0 || n > 255 {
			return "", false
		}
		lum += []float64{0.299, 0.587, 0.114}[i] * float64(n)
	}
	if lum > darkLuminance {
		return ColourLight, true
	}
	return ColourDark, true
}

// isTrue reads the three spellings a settings file uses for yes.
func isTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes":
		return true
	}
	return false
}
