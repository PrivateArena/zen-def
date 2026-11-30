package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"zen-def/internal/xdg"
)

// Config is the whole of zen-def's own settings: one JSON object, every field
// optional. It is a plain value on purpose — the Model keeps a copy, the frame
// loop reads it, and the only thing that ever rewrites the file is a settings
// change the user made.
//
// Two rules hold every key here, and both exist because the file is written
// back from this struct:
//
//  1. A key is a PATCH of a shipped default, never the whole answer. Absent
//     means "ship what you ship": the behaviour of a build that never saw a
//     settings file is the behaviour of one whose file says nothing about the
//     key, and the shipped default lives in this package (a constant plus the
//     accessor that answers nil), not in the file. A boolean therefore has to
//     be a *bool — "false" is an answer and "absent" is not, which is exactly
//     the trick Role.URLs plays.
//  2. Config stores WHAT THE FILE SAID and never stores merged or derived
//     results, so a Save cannot expand a patch into its derived form. That is
//     why Roles keeps the user's three rows rather than the twelve the UI
//     merged from them, and why no field here holds a value the file did not
//     name.
type Config struct {
	// Zoom multiplies the pixels-per-dp the window manager reported, so it
	// scales text AND boxes together the way a browser zoom does. 1.0 = "use
	// what the WM said".
	Zoom float64 `json:"zoom"`
	// ScrollSpeed multiplies the wheel's distance. 1.0 is Gio's own step,
	// which on X11 is 10 pixels per notch — under one row of the app list.
	ScrollSpeed float64 `json:"scroll_speed"`
	// Theme is ThemeAuto, or one of the palette names in ThemeProfiles. Auto
	// follows the desktop's own settings file (see xdg.Env.ColourScheme) and
	// becomes ThemeLight or ThemeDark.
	Theme string `json:"theme"`
	// Roles patches the Common-tasks table: the bundles the strip writes in one
	// click. Absent means the built-in twelve rows (internal/mime.DefaultRoles);
	// every field of an entry is optional except `id`, so the same mechanism
	// relabels a built-in row, re-bundles it, hides it (`"disabled": true`) or
	// invents one. The merge lives in internal/ui/settings.go, which is the glue
	// file; this package only stores what the file said, verbatim, so a zoom
	// change written back cannot silently rewrite the user's role list into its
	// expanded form.
	Roles []Role `json:"roles,omitempty"`
	// The four keys below each set the STARTING ANSWER of a decision the user
	// still makes per change: the checkbox in the plan dialog, in the wizard or
	// in the removal card, or the order of the type list. Setting one to false
	// does not ban the behaviour — the control stays in the session and a click
	// outranks the file for that change — it only says what the box looks like
	// when the dialog opens. They are *bool for the reason Rule 1 above gives:
	// absent means "the shipped default", which is not the same answer as
	// false, and the shipped default is a named constant below so the docs,
	// the tests and the code cannot drift from each other.
	//
	// AddAddedAssociations is the plan dialog's and the wizard's "[Added
	// Associations]" checkbox (decision F24: GLib's own setter writes that
	// section too, so the shipped default follows it).
	AddAddedAssociations *bool `json:"add_added_associations,omitempty"`
	// AlsoWriteShadow is D16/Q6's "also write it to <desktop>-mimeapps.list"
	// checkbox. The shadow registry beats the user file on KDE/XFCE, so a KDE
	// user re-ticks it for every single change; true ticks it once, in the file.
	AlsoWriteShadow *bool `json:"also_write_shadow,omitempty"`
	// UnsetDanglingOnRemove is the removal card's "unset the defaults that
	// point at it" checkbox: true (the shipped answer, F20) clears the registry
	// lines naming the entry being deleted.
	UnsetDanglingOnRemove *bool `json:"unset_dangling_on_remove,omitempty"`
	// PinCustomisedFirst is the type list's ordering: true (the shipped answer)
	// floats the types the user has a default for to the top; false leaves the
	// list in the database's own order.
	PinCustomisedFirst *bool `json:"pin_customised_first,omitempty"`
	// The keys below answer questions the DESKTOP or the box answers badly, or
	// not at all: what colour a desktop that hides its preference in dconf
	// should be painted, which settings file to ask when the built-in
	// candidates are not the ones in use, which icon theme to believe, which
	// URL schemes deserve a row, how tight the layout should be, how big the
	// window should open, and which colours a named palette is allowed to
	// override. Every one of them is a patch: absent is today's behaviour, and
	// the shipped answer lives in a constant below, never in the file.
	//
	// ThemeWhenUndetected answers ONLY when the probes say nothing: ThemeLight
	// (the shipped answer, and what every GNOME, MATE and Cinnamon session has
	// always got, because zen-def does not read dconf) or ThemeDark. An
	// explicit `theme` still outranks the desktop and this key alike.
	ThemeWhenUndetected string `json:"theme_when_undetected,omitempty"`
	// ThemeFiles are extra GTK-style settings.ini paths — absolute, or `~` and
	// HOME-relative — that the colour probe reads BEFORE its own candidates,
	// with the same keys and the same first-file-that-speaks rule. They are for
	// a settings file zen-def does not look at (a non-standard XDG_CONFIG_DIRS,
	// a symlinked dotfile), not for a database it never reads.
	ThemeFiles []string `json:"theme_files,omitempty"`
	// IconTheme overrides the name the GTK settings would have answered for the
	// icon lookup; "" (absent) keeps today's detection.
	IconTheme string `json:"icon_theme,omitempty"`
	// ExtraSchemes are URL schemes that get a row of their own: each entry is
	// accepted with or without the x-scheme-handler/ prefix. The spelling is
	// kept exactly as the file wrote it (internal/ui owns the normalisation,
	// because internal/config does not decide what a MIME type is).
	ExtraSchemes []string `json:"extra_schemes,omitempty"`
	// UIDensity is the layout rhythm: DensityComfortable (the shipped answer,
	// which is the number every widget has always used) or DensityCompact. It
	// moves padding, insets, corner radius and row sizing. It does NOT move
	// text: `zoom` already scales the glyphs and the boxes around them.
	UIDensity string `json:"ui_density,omitempty"`
	// WindowSize and WindowMinSize are the hints cmd/zen-def gives the window
	// manager, in dp, as a [width, height] array; TouchTarget is the size of a
	// fingertip that a control must be able to take. All three apply at
	// startup — a running window is not re-sized — which is the same contract
	// `theme` has. `null` is absent, and so is a missing key.
	WindowSize    *Size `json:"window_size,omitempty"`
	WindowMinSize *Size `json:"window_min_size,omitempty"`
	TouchTarget   *DP   `json:"touch_target_dp,omitempty"`
	// ThemeColors patches named colours of the palette `theme` selects: the
	// keys are the palette's own field names in snake_case, the values are
	// #rgb, #rrggbb or #rrggbbaa. It stores what the file said — a Save must
	// never write back the whole merged palette — and internal/ui validates it,
	// because internal/config does not know what a palette is.
	ThemeColors map[string]string `json:"theme_colors,omitempty"`
}

// Size is one [width, height] pair in dp as the settings file writes it.
//
// A value that is not an array of two numbers is remembered rather than
// returned as an error: the JSON decoder's ONE error discards the whole
// settings file, and a mistyped size is not worth the user's zoom. sanitise
// names it and repairs it, which is what every other out-of-range key gets.
type Size struct {
	W, H int
	bad  bool
}

// DP is one device-pixel number (the touch target) with the same tolerance.
type DP struct {
	V   int
	bad bool
}

// UnmarshalJSON reads [width, height].
func (s *Size) UnmarshalJSON(raw []byte) error {
	var v []int
	if err := json.Unmarshal(raw, &v); err == nil && len(v) == 2 {
		s.W, s.H = v[0], v[1]
		return nil
	}
	s.bad = true
	return nil
}

// MarshalJSON writes [width, height]; sanitise has already repaired a value
// the file did not spell that way, so nothing unreadable can come back.
func (s Size) MarshalJSON() ([]byte, error) {
	if s.bad {
		return nil, fmt.Errorf("window size was not a [width, height] pair and was never repaired")
	}
	return []byte("[" + strconv.Itoa(s.W) + "," + strconv.Itoa(s.H) + "]"), nil
}

// UnmarshalJSON reads one integer, tolerating anything else.
func (d *DP) UnmarshalJSON(raw []byte) error {
	var n json.Number
	if err := json.Unmarshal(raw, &n); err == nil {
		if v, err := strconv.Atoi(n.String()); err == nil {
			d.V, d.bad = v, false
			return nil
		}
	}
	d.bad = true
	return nil
}

// MarshalJSON writes the number.
func (d DP) MarshalJSON() ([]byte, error) {
	if d.bad {
		return nil, fmt.Errorf("touch_target_dp was not a number and was never repaired")
	}
	return []byte(strconv.Itoa(d.V)), nil
}

// boolOf answers a key the way Role.URLs is answered: a nil pointer is "the
// file did not say", which is not false, so the shipped default speaks.
func boolOf(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// WhenUndetected is the colour `theme: "auto"` paints when no probe on disk
// says anything: the key's value, or the shipped ThemeWhenUndetectedDefault.
func (c Config) WhenUndetected() string {
	if c.ThemeWhenUndetected == "" {
		return ThemeWhenUndetectedDefault
	}
	return c.ThemeWhenUndetected
}

// DensityName is the layout rhythm the frame asks for: the key's value, or the
// shipped DensityDefault. The numbers themselves live in internal/ui, which is
// the package that knows what a row is.
func (c Config) DensityName() string {
	if c.UIDensity == "" {
		return DensityDefault
	}
	return c.UIDensity
}

// StartSize is the size the window opens at, in dp.
func (c Config) StartSize() Size { return sizeOr(c.WindowSize, WindowSizeDefault()) }

// MinimumSize is the smallest the window manager may squeeze the window to.
func (c Config) MinimumSize() Size { return sizeOr(c.WindowMinSize, WindowMinSizeDefault()) }

// FingerDP is the touch target a control must be able to take, in dp.
func (c Config) FingerDP() int {
	if c.TouchTarget == nil {
		return TouchTargetDefault
	}
	return c.TouchTarget.V
}

func sizeOr(p *Size, def Size) Size {
	if p == nil {
		return def
	}
	return *p
}

// AddsAddedAssociations is the default of the "[Added Associations]" checkbox.
func (c Config) AddsAddedAssociations() bool {
	return boolOf(c.AddAddedAssociations, AddAddedAssociationsDefault)
}

// AlsoWritesShadow is the default of the "also write the shadow registry"
// checkbox.
func (c Config) AlsoWritesShadow() bool {
	return boolOf(c.AlsoWriteShadow, AlsoWriteShadowDefault)
}

// UnsetsDanglingOnRemove is the default of the removal card's "unset the
// defaults that point at it" checkbox.
func (c Config) UnsetsDanglingOnRemove() bool {
	return boolOf(c.UnsetDanglingOnRemove, UnsetDanglingOnRemoveDefault)
}

// PinsCustomisedFirst is the default of the type list's customised-first sort.
func (c Config) PinsCustomisedFirst() bool {
	return boolOf(c.PinCustomisedFirst, PinCustomisedFirstDefault)
}

// Role is one entry of the settings file's "roles" list. It is a PATCH of one
// row of internal/mime.RoleDef, and its field names are that struct's: an
// omitted field keeps the built-in value of the row with the same id, and a
// brand-new id adds a row from the fields given here plus RoleDef's defaults.
//
//	{ "id": "mail-reader", "label": "Email" }          // relabel, keep the bundle
//	{ "id": "audio", "types": ["audio/mpeg","audio/flac"] }  // new row
//	{ "id": "terminal", "disabled": true }             // no button, same facts
//
// Order is meaningful: the listed rows come first, in the order listed, and the
// built-ins that were not listed follow in their default order — which is how
// the strip can be re-ordered as well as extended.
type Role struct {
	// ID is the role's stable name ("audio"), which is also the key a built-in
	// row is patched by. Required.
	ID string `json:"id"`
	// Label is what the button prints. Empty keeps the built-in's label, or
	// the id for a new row.
	Label string `json:"label,omitempty"`
	// Types REPLACES the bundle (it does not extend it): the whole list zen-def
	// writes for this one click, in assignment order.
	Types []string `json:"types,omitempty"`
	// Category is the XDG desktop category that ranks candidates for the role,
	// and Categories is what a newly registered entry gets written.
	Category   string   `json:"category,omitempty"`
	Categories []string `json:"categories,omitempty"`
	// URLs says the app receives a URI, so its Exec needs %u. A pointer
	// because "not said" (inherit the built-in) and "false" are different
	// answers.
	URLs *bool `json:"urls,omitempty"`
	// Xfce is the helpers.rc category this role answers, when Xfce has one.
	Xfce string `json:"xfce,omitempty"`
	// Guess lists the name fragments that pre-tick this role in the register
	// wizard ("audacious" ticks Audio).
	Guess []string `json:"guess,omitempty"`
	// Disabled drops the button but keeps the types' role, so a type still
	// explains itself in the detail pane.
	Disabled bool `json:"disabled,omitempty"`
}

// The ranges. They live here so a test can assert them and the UI cannot
// invent its own.
const (
	// ZoomDefault is "the size the window manager asked for".
	ZoomDefault = 1.0
	// ZoomMin stops the UI from being zoomed into unreadability, ZoomMax from
	// being zoomed past a 760x480 window's useful content.
	ZoomMin   = 0.7
	ZoomMax   = 2.4
	ZoomStep  = 0.1
	ZoomFixed = 100 // the JSON precision: 1.1, not 1.7000000000000002

	// ScrollSpeedDefault is 10 px/notch × 4 = 40 px, roughly one row of the
	// app list per notch, which is what a wheel is for.
	ScrollSpeedDefault = 4.0
	ScrollSpeedMin     = 1.0
	ScrollSpeedMax     = 12.0

	// ThemeAuto asks the desktop; every other name is a palette the UI owns
	// (internal/ui/appearance.go). The five beyond light and dark are the
	// profiles the sibling project's theme.go carries, under the same keys, so
	// a name written for one zen app means the same room in the other.
	ThemeAuto          = "auto"
	ThemeLight         = "light"
	ThemeDark          = "dark"
	ThemeGray          = "gray"
	ThemeMidnight      = "midnight"
	ThemeSolarizedDark = "solarizeddark"
	ThemeCobalt2       = "cobalt2"
	ThemeHighContrast  = "highcontrast"

	// ThemeWhenUndetectedDefault is what a desktop that keeps its preference in
	// a database zen-def will not read (GNOME, MATE, Cinnamon) has always got:
	// the light window. Saying so in the settings file is the key's whole job.
	ThemeWhenUndetectedDefault = ThemeLight

	// The two rhythms. DensityDefault is the numbers every widget has always
	// used, so a build that never saw the file paints exactly what it painted.
	// The values themselves are internal/ui/density.go's, exactly as one list.
	DensityComfortable = "comfortable"
	DensityCompact     = "compact"
	DensityDefault     = DensityComfortable

	// The clamp the two size keys are kept inside: below the first pair a
	// four-column layout cannot be read at all, above the second no window
	// manager is going to place the window usefully.
	WindowMaxWidth, WindowMaxHeight = 8192, 4320
	WindowMinWidth, WindowMinHeight = 320, 240

	appName  = "zen-def"
	fileName = "config.json"
	lockName = "portable.dat"

	// The four shipped defaults of the behaviour keys above: what a build that
	// never saw a settings file does. They are named here, rather than spelled
	// at the call sites, so that PROJECT_OVERVIEW.md, the tests and the code all
	// quote the same answer — and so that changing one is one line that every test that
	// pins the old answer fails on.
	//
	// Each is the default of a decision the user still makes per change, not a
	// ban on the decision (F24, D16/Q6, F20 and the type list's own rule).
	AddAddedAssociationsDefault  = true
	AlsoWriteShadowDefault       = false
	UnsetDanglingOnRemoveDefault = true
	PinCustomisedFirstDefault    = true
)

// The window's shipped hints: exactly what cmd/zen-def passed to app.Size and
// app.MinSize before these keys existed, so an absent key opens the same window
// the build that never heard of them opened. Functions, not package vars, so
// nothing in the program can move a shipped default at runtime.
func WindowSizeDefault() Size    { return Size{W: 1100, H: 720} }
func WindowMinSizeDefault() Size { return Size{W: 760, H: 480} }

const (
	// TouchTargetDefault is the finger size Gio scales its hit areas to; 28 dp
	// is what material.NewTheme's window has always asked for. The range is
	// the useful one: below 12 dp a control is a hairline, above 64 dp the
	// frame spends its width on padding.
	TouchTargetDefault = 28
	TouchTargetMin     = 12
	TouchTargetMax     = 64
)

// ThemeProfiles is every palette name the settings file may ask for, in the
// order PROJECT_OVERVIEW.md lists them. ThemeAuto is deliberately absent: it is the one
// value that does not name a palette, and "painting the auto palette" is
// nonsense. The UI asserts this list and its colour table agree
// (internal/ui/appearance_test.go) — one list is a fact, two are a drift risk.
var ThemeProfiles = []string{
	ThemeLight, ThemeDark, ThemeGray, ThemeMidnight,
	ThemeSolarizedDark, ThemeCobalt2, ThemeHighContrast,
}

// IsTheme reports whether name is one of the palettes in ThemeProfiles.
func IsTheme(name string) bool {
	for _, p := range ThemeProfiles {
		if p == name {
			return true
		}
	}
	return false
}

// themeName normalises what the file said into a palette name: lower case, and
// without the punctuation a human types between two words, so "Cobalt2",
// "Solarized Dark" and "high-contrast" all mean what they should. A name that
// still matches nothing comes back normalised anyway; it is sanitise that
// repairs it, and quotes the spelling the file actually had.
func themeName(v string) string {
	n := strings.ToLower(strings.TrimSpace(v))
	n = strings.NewReplacer("-", "", "_", "", " ", "").Replace(n)
	if n == "grey" { // the other spelling of the same room
		n = ThemeGray
	}
	return n
}

// Default is the configuration of a build that has never seen a settings file.
// The four behaviour keys stay nil rather than being set to their shipped
// answer: the accessors answer nil, and a file Save writes must not name keys
// the user never said (rule 1 above).
func Default() Config {
	return Config{Zoom: ZoomDefault, ScrollSpeed: ScrollSpeedDefault, Theme: ThemeAuto}
}

// Layer names one entry of the search order. It is a string, not an iota,
// because it ends up in a stderr line the user reads.
type Layer string

const (
	LayerBinary Layer = "binary directory"
	LayerCWD    Layer = "working directory"
	LayerUser   Layer = "user config directory"
)

// Location is one candidate path plus, after a load, whether it held a file.
type Location struct {
	Path  string
	Layer Layer
	Found bool
}

// String is the line printed to stderr: which file, and which rule put it there
// (portable-design: multi-path loading must never be magic).
func (l Location) String() string {
	if l.Found {
		return fmt.Sprintf("%s (%s)", l.Path, l.Layer)
	}
	return fmt.Sprintf("%s (%s, not present)", l.Path, l.Layer)
}

// searchPaths returns the candidates in priority order, given the two
// directories that are not the filesystem: the executable's and the working
// one. Passing them in is what makes the portable layout testable — a test
// cannot move its own binary.
//
// Under ZENDEF_ROOT the answer is the rooted user path and nothing else: a
// fixture run must not be changed by the developer's real settings, and it
// must not be able to reach outside its tree.
func searchPaths(e xdg.Env, binDir, wd string) []Location {
	user := filepath.Join(appName, fileName)
	if e.Root != "" {
		return []Location{{Path: e.ResolvePath(filepath.Join(e.ConfigHome, user)), Layer: LayerUser}}
	}
	var out []Location
	add := func(dir string, l Layer) {
		if dir == "" {
			return
		}
		p := abs(filepath.Join(dir, fileName))
		for _, has := range out {
			if has.Path == p {
				return
			}
		}
		out = append(out, Location{Path: p, Layer: l})
	}
	add(binDir, LayerBinary)
	add(wd, LayerCWD)
	// The portable lock: a suite that carries its own marker keeps every byte
	// inside its folder, settings included.
	if !portable(binDir) && e.ConfigHome != "" {
		add(filepath.Join(e.ConfigHome, appName), LayerUser)
	}
	return out
}

// Load reads the first settings file that exists and merges it over the
// defaults. It reports what it did — the loaded path, the values it had to
// repair and the file it would write to — and never fails: a settings file
// that does not parse is a note plus the defaults.
func Load(e xdg.Env) (Config, []string, Location) {
	bin := binaryDir()
	wd, _ := os.Getwd()
	return load(e, bin, wd)
}

// LoadFrom is Load with the two search directories named by the caller.
// It exists so a portable layout — binary next to its config.json, or a suite
// carrying a portable.dat — is testable without moving the test binary.
func LoadFrom(e xdg.Env, binDir, wd string) (Config, []string, Location) {
	return load(e, binDir, wd)
}

func load(e xdg.Env, binDir, wd string) (Config, []string, Location) {
	cfg := Default()
	var notes []string
	locs := searchPaths(e, binDir, wd)
	found := Location{}
	for _, l := range locs {
		raw, err := os.ReadFile(l.Path)
		if err != nil {
			if !os.IsNotExist(err) {
				// The file is there and could not be read: say so rather than
				// quietly preferring another location.
				notes = append(notes, "settings: cannot read "+l.Path+" ("+err.Error()+")")
			}
			continue // absent: the next candidate, or the default
		}
		found = l
		found.Found = true
		if len(strings.TrimSpace(string(raw))) == 0 {
			notes = append(notes, "settings: "+l.Path+" is empty, using the defaults")
			break
		}
		if err := json.Unmarshal(raw, &cfg); err != nil {
			notes = append(notes, fmt.Sprintf("settings: %s is not valid JSON (%v), using the defaults", l.Path, err))
			cfg = Default()
			break
		}
		notes = append(notes, cfg.sanitise()...)
		notes = append(notes, unknownKeys(raw)...)
		break
	}
	if !found.Found {
		found = writeTarget(locs)
	}
	return cfg, notes, found
}

// settingKeys and roleKeys are the two known-key sets: every key the top level
// of the file understands, and every key one of its "roles" entries does.
// encoding/json ignores what it does not know, and Save writes the STRUCT back,
// so a misspelt key is not merely inert: it is erased the next time any setting
// changes. This package cannot keep bytes it does not model, so it says so
// instead — the same transparency the zoom and the theme get.
//
// One list per level, and both levels live in one function (unknownKeys) so a
// new key is registered in exactly one place. config_test.go asserts each set
// against its struct's json tags, so a key added to the struct without being
// added here fails a test instead of silently warning about itself.
var (
	settingKeys = map[string]bool{
		"zoom": true, "scroll_speed": true, "theme": true, "roles": true,
		"add_added_associations": true, "also_write_shadow": true,
		"unset_dangling_on_remove": true, "pin_customised_first": true,
		"theme_when_undetected": true, "theme_files": true, "icon_theme": true,
		"extra_schemes": true, "ui_density": true, "theme_colors": true,
		"window_size": true, "window_min_size": true, "touch_target_dp": true,
	}
	roleKeys = map[string]bool{
		"id": true, "label": true, "types": true, "category": true,
		"categories": true, "urls": true, "xfce": true, "guess": true, "disabled": true,
	}
)

// dropNote is the sentence both levels get: it names the key, says it is
// ignored, and says the next settings change will lose it. One string, so the
// two levels cannot drift apart in what they promise.
const dropNote = "which zen-def does not know; it is ignored and will be dropped from the file on the next settings change"

// unknownKeys names the keys zen-def will drop on its next write: the unknown
// keys of the top level, then the unknown keys of each "roles" entry.
//
// Order is the file's own — the top level is read in the sequence it was
// written, and the role entries in the order they are listed — with one
// exception: the unknown keys inside ONE object are sorted, so the same file
// produces the same lines twice in a row (a map iteration would not).
func unknownKeys(raw []byte) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if !openObject(dec) {
		return nil // already reported as "not valid JSON" by the caller
	}
	var top, roles, out []string
	for dec.More() {
		key, ok := objectKey(dec)
		if !ok {
			break // a truncated tail: the notes we have are still the truth
		}
		if strings.ToLower(key) == "roles" {
			roles = append(roles, unknownRoleKeys(dec)...)
			continue
		}
		if !settingKeys[strings.ToLower(key)] {
			top = append(top, key)
		}
		if err := skipValue(dec); err != nil {
			break
		}
	}
	for _, k := range sorted(top) {
		out = append(out, fmt.Sprintf("settings: the settings file says %q, %s", k, dropNote))
	}
	return append(out, roles...)
}

// unknownRoleKeys walks the "roles" array the decoder is sitting on (its key
// has just been read) and reports one note per unknown key, entry by entry in
// the order the file lists them. The entry index is the file's, 1-based, which
// is what the user counts in their own text editor.
func unknownRoleKeys(dec *json.Decoder) []string {
	var out []string
	if !openArray(dec) {
		return nil // not an array: nothing to walk, and the value is consumed
	}
	for i := 1; dec.More(); i++ {
		if !openObject(dec) { // a string in the list: NewRoleTable will say what it makes of it
			continue
		}
		var bad []string
		for dec.More() {
			key, ok := objectKey(dec)
			if !ok {
				return out
			}
			// Decoded case-insensitively, like encoding/json itself: "Label" IS
			// read, so it is not a key worth warning about.
			if !roleKeys[strings.ToLower(key)] {
				bad = append(bad, key)
			}
			if err := skipValue(dec); err != nil {
				return out
			}
		}
		dec.Token() // the closing '}'
		for _, k := range sorted(bad) {
			out = append(out, fmt.Sprintf("settings: roles entry #%d says %q, %s", i, k, dropNote))
		}
	}
	dec.Token() // the closing ']'
	return out
}

// openObject consumes the opening '{' of the next value and reports whether
// that value is an object.
func openObject(dec *json.Decoder) bool {
	return openWith(dec, '{')
}

// openArray consumes the opening '[' of the next value and reports whether
// that value is an array.
func openArray(dec *json.Decoder) bool {
	return openWith(dec, '[')
}

func openWith(dec *json.Decoder, want json.Delim) bool {
	t, err := dec.Token()
	if err != nil {
		return false
	}
	d, ok := t.(json.Delim)
	if !ok {
		return false // a scalar: the token WAS the whole value, already consumed
	}
	if d == want {
		return true // the decoder is now inside the container we wanted
	}
	// A container of the wrong shape: drain it so the caller stays aligned with
	// the file rather than warning about its contents.
	for dec.More() {
		if err := skipValue(dec); err != nil {
			return false
		}
	}
	dec.Token() // the closing delimiter
	return false
}

// objectKey reads the next key of the object the decoder is sitting in and
// leaves the decoder on its value.
func objectKey(dec *json.Decoder) (string, bool) {
	t, err := dec.Token()
	if err != nil {
		return "", false
	}
	s, ok := t.(string)
	return s, ok
}

// skipValue consumes the next JSON value, however deeply nested, so the
// walkers above can look at KEYS without this package having to model values.
func skipValue(dec *json.Decoder) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	d, ok := t.(json.Delim)
	if !ok || d != '{' && d != '[' {
		return nil // a scalar, or a closer we were not asked about
	}
	for dec.More() {
		if err := skipValue(dec); err != nil {
			return err
		}
	}
	_, err = dec.Token() // the closing delimiter
	return err
}

// sorted is the determinism of one object's findings, without touching the
// caller's slice.
func sorted(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// sanitise clamps every value into its range and returns one note per repair, so
// the user is told what the file said and what zen-def decided instead.
//
// Only the keys that CAN be out of range are handled here: the four behaviour
// booleans need no repair, because "true", "false" and "absent" are the only
// answers they have, and an answer that is not one of those is a JSON type
// error the load already reported. A numeric key added later belongs in this
// function, next to the two clampNote lines, so its range lives in one place.
//
// Two rules the newer keys follow and a clamp would break: an ABSENT key is
// left absent ("" / nil), because answering with the shipped default is the
// accessor's job and a Save must not write a line nobody typed; and a key whose
// value belongs to another package — `theme_colors`, whose field names are a
// fact about internal/ui's palette — is stored here and repaired there, so this
// file never has to know what a palette is.
func (c *Config) sanitise() []string {
	var notes []string
	c.Zoom = clampNote(&notes, "zoom", c.Zoom, ZoomMin, ZoomMax, ZoomDefault)
	c.ScrollSpeed = clampNote(&notes, "scroll_speed", c.ScrollSpeed, ScrollSpeedMin, ScrollSpeedMax, ScrollSpeedDefault)
	said := c.Theme
	c.Theme = themeName(c.Theme)
	switch c.Theme {
	case "", ThemeAuto:
		c.Theme = ThemeAuto
	default:
		if !IsTheme(c.Theme) {
			notes = append(notes, fmt.Sprintf("settings: theme %q is not one of auto, %s; using %s",
				said, strings.Join(ThemeProfiles, ", "), ThemeAuto))
			c.Theme = ThemeAuto
		}
	}
	// The two keys that name one of a short list of words are repaired the same
	// way: normalise, and if the word is still not one of them, say the spelling
	// the file had and keep the shipped answer. Absent is left absent, because a
	// key nobody wrote must not appear in the file on the next Save.
	if c.ThemeWhenUndetected != "" {
		if v, ok := colourWord(c.ThemeWhenUndetected); ok {
			c.ThemeWhenUndetected = v
		} else {
			notes = append(notes, fmt.Sprintf("settings: theme_when_undetected %q is not light or dark; using %s",
				c.ThemeWhenUndetected, ThemeWhenUndetectedDefault))
			c.ThemeWhenUndetected = ThemeWhenUndetectedDefault
		}
	}
	if c.UIDensity != "" {
		if v, ok := densityWord(c.UIDensity); ok {
			c.UIDensity = v
		} else {
			notes = append(notes, fmt.Sprintf("settings: ui_density %q is not %s or %s; using %s",
				c.UIDensity, DensityComfortable, DensityCompact, DensityDefault))
			c.UIDensity = DensityDefault
		}
	}
	c.WindowSize = sizeNote(&notes, "window_size", c.WindowSize, WindowSizeDefault())
	c.WindowMinSize = sizeNote(&notes, "window_min_size", c.WindowMinSize, WindowMinSizeDefault())
	c.TouchTarget = dpNote(&notes, "touch_target_dp", c.TouchTarget)
	return notes
}

// colourWord is the one spelling test of the two keys that name a colour: a
// colour is a theme name minus "auto", so the same normalisation applies and
// cannot drift from the one above.
func colourWord(v string) (string, bool) {
	n := themeName(v)
	if n == ThemeLight || n == ThemeDark {
		return n, true
	}
	return "", false
}

// densityWord normalises a rhythm name: "Compact", "COMFORTABLE" and "comfy"
// all mean what they should.
func densityWord(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case DensityComfortable, "comfy", "comfort":
		return DensityComfortable, true
	case DensityCompact, "tight", "compacto":
		return DensityCompact, true
	}
	return "", false
}

// sizeNote clamps one [width, height] key: a value the file did not spell as a
// pair, or a pair outside the box the window manager will honour, is repaired
// and said. An absent key is left absent, so the accessor's shipped pair is the
// answer and the next Save stays quiet about it.
func sizeNote(n *[]string, key string, got *Size, def Size) *Size {
	if got == nil {
		return nil
	}
	if got.bad {
		*n = append(*n, fmt.Sprintf("settings: %s is not a [width, height] pair of whole numbers; using %dx%d",
			key, def.W, def.H))
		return &Size{W: def.W, H: def.H}
	}
	w, h := clampInt(got.W, WindowMinWidth, WindowMaxWidth), clampInt(got.H, WindowMinHeight, WindowMaxHeight)
	if w != got.W || h != got.H {
		*n = append(*n, fmt.Sprintf("settings: %s %dx%d is outside %dx%d…%dx%d; using %dx%d",
			key, got.W, got.H, WindowMinWidth, WindowMinHeight, WindowMaxWidth, WindowMaxHeight, w, h))
	}
	return &Size{W: w, H: h}
}

// dpNote is sizeNote for the one-number key, with the same absent-is-quiet rule.
func dpNote(n *[]string, key string, got *DP) *DP {
	if got == nil {
		return nil
	}
	if got.bad {
		*n = append(*n, fmt.Sprintf("settings: %s is not a whole number; using %d", key, TouchTargetDefault))
		return &DP{V: TouchTargetDefault}
	}
	if v := clampInt(got.V, TouchTargetMin, TouchTargetMax); v != got.V {
		*n = append(*n, fmt.Sprintf("settings: %s %d is outside %d…%d; using %d", key, got.V, TouchTargetMin, TouchTargetMax, v))
		return &DP{V: v}
	}
	return got
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// StepZoom moves the zoom one Ctrl+/- step and reports whether it moved. The
// rounding is the point: repeated stepping must not drift to 1.7000000000000002
// and must land on exactly ZoomMin / ZoomMax at the ends.
func (c *Config) StepZoom(dir int) bool {
	if dir == 0 {
		return false
	}
	before := c.Zoom
	next := round(c.Zoom + float64(dir)*ZoomStep)
	c.Zoom = clamp(next, ZoomMin, ZoomMax)
	return c.Zoom != before
}

// ResetZoom is Ctrl+0.
func (c *Config) ResetZoom() bool {
	before := c.Zoom
	c.Zoom = ZoomDefault
	return c.Zoom != before
}

// AtZoomEdge reports whether dir would ask for more of a size that has no more
// to give. It exists so the status line can answer a keypress that did nothing:
// a shortcut that goes silent at its limit reads as a broken shortcut.
func (c *Config) AtZoomEdge(dir int) bool {
	switch {
	case dir > 0:
		return c.Zoom >= ZoomMax
	case dir < 0:
		return c.Zoom <= ZoomMin
	}
	return false
}

// Percent is the zoom as the status line prints it: "115%".
func (c *Config) Percent() string { return fmt.Sprintf("%.0f%%", c.Zoom*100) }

// Save writes the settings back to the file they came from — or, when there
// was none, to the first candidate whose directory is there to be written to.
//
// This is the second and only other disk writer in the program, and it is
// deliberately NOT routed through mimeapps: the single-writer rule (D13)
// exists to keep one ordering rule and one honest receipt for the USER'S
// registry. zen-def's own settings are not part of that document, and making
// them share the writer would put "which file did we change and why" back in
// question. The gate in the Makefile names this file for exactly that reason.
//
// The write is atomic (temp + rename), same discipline as apply.go, and the
// modes are the ones named in internal/xdg/modes.go: a NEW settings file gets
// xdg.UserSettingsFileMode in a xdg.UserSettingsDirMode directory, and a file
// that already exists keeps the mode it has (F3, the registry writer's rule).
func Save(l Location, c Config) error {
	if l.Path == "" {
		return fmt.Errorf("no settings file to write: neither a binary directory nor a config directory is available")
	}
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	// Decide the mode BEFORE the write: the file's own, when it is there, and
	// the named default when it is not. A user who narrowed config.json to 0600
	// must not have it widened back by a zoom keypress.
	mode := xdg.UserSettingsFileMode
	if fi, err := os.Stat(l.Path); err == nil && !fi.IsDir() {
		mode = fi.Mode().Perm()
	}
	dir := filepath.Dir(l.Path)
	if err := os.MkdirAll(dir, xdg.UserSettingsDirMode); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	tmp := l.Path + ".tmp"
	if err := os.WriteFile(tmp, raw, mode); err != nil {
		return err
	}
	// os.WriteFile only applies perm when it CREATES the file; a leftover tmp
	// from an interrupted write would keep its own mode, so name it explicitly.
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, l.Path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// writeTarget picks where a settings file goes when none was found: the
// binary directory if a portable suite can be self-contained, else the user's
// config directory.
func writeTarget(locs []Location) Location {
	for _, l := range locs {
		if writableDir(filepath.Dir(l.Path)) {
			return l
		}
	}
	if len(locs) > 0 {
		return locs[len(locs)-1] // we can usually still create ~/.config/zen-def
	}
	return Location{}
}

// writableDir reports whether dir exists and may be written to. A directory
// that is not there yet counts as writable when its own parent is, which is
// the case of a first run's ~/.config/zen-def.
func writableDir(dir string) bool {
	fi, err := os.Stat(dir)
	if err != nil {
		if dir == "." || dir == "" || !strings.Contains(dir, string(filepath.Separator)) {
			return false
		}
		return writableDir(filepath.Dir(dir))
	}
	if !fi.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true // permission bits there mean nothing useful
	}
	return fi.Mode().Perm()&0o200 != 0
}

// binaryDir is the directory of the running executable, or the working
// directory when the binary is a `go run` artefact in a temp folder
// (portable-design §1: os.Executable, with the go-build escape hatch).
func binaryDir() string {
	exe, err := os.Executable()
	if err != nil {
		wd, _ := os.Getwd()
		return wd
	}
	dir := filepath.Dir(exe)
	if strings.Contains(exe, "go-build") || strings.Contains(dir, os.TempDir()) {
		if wd, err := os.Getwd(); err == nil {
			return wd
		}
	}
	return dir
}

// portable reports whether dir holds the portable marker.
func portable(dir string) bool {
	if dir == "" {
		return false
	}
	fi, err := os.Stat(filepath.Join(dir, lockName))
	return err == nil && !fi.IsDir()
}
func clampNote(n *[]string, key string, v, lo, hi, def float64) float64 {
	if v == 0 {
		return def // absent from the file
	}
	if v < lo || v > hi {
		*n = append(*n, fmt.Sprintf("settings: %s %.3f is outside %.2f…%.2f; using %.2f", key, v, lo, hi, clamp(v, lo, hi)))
	}
	return clamp(v, lo, hi)
}

func clamp(v, lo, hi float64) float64 {
	return math.Min(hi, math.Max(lo, v))
}

func round(v float64) float64 { return math.Round(v*ZoomFixed) / ZoomFixed }

func abs(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}
