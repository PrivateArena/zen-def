package ui

// The user's own settings, and the decisions taken from them.
//
// Like the rest of the non-pixel files this one imports nothing from gioui.org:
// the zoom is a number here and the frame loop is the only place that turns it
// into a Metric; the theme is a NAME here and the only place that turns it into
// colours is appearance.go; the wheel multiplier is a number here and scroll.go
// spends it. That is what makes all three testable without a window.
//
// This file is also where a settings KEY becomes a Model fact: the role table
// is merged here (buildRoles) and the four behaviour defaults are read from
// m.set.cfg here, so "which line of the file decides this?" has one answer.

import (
	"fmt"
	"strings"

	"zen-def/internal/config"
	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// settings is the Model's copy of the settings file plus what the desktop
// said for itself.
type settings struct {
	cfg config.Config
	// where is the file a change is written back to — the one that was read,
	// or the one the search order says should hold it.
	where config.Location
	// colour is the desktop's own answer (colour.Detected: "" on a desktop that
	// keeps the preference in dconf, which zen-def deliberately never reads)
	// plus the answer to paint with, which is the same thing until the probes
	// fall silent and `theme_when_undetected` speaks. It is the ONE colour fact
	// the Model keeps; ColourScheme and ThemeName are two readings of it.
	colour xdg.ColourProbe
	// schemes are the `extra_schemes` entries, normalised to their
	// x-scheme-handler/ spelling: the value the MIME universe is seeded with.
	schemes []mime.Type
	// dens is the layout rhythm the frame propagates (density.go): the one
	// place the settings file's `ui_density` name becomes numbers.
	dens density
	// colours is `theme_colors`, parsed once: the patch every palette the
	// window might wear is drawn through (Model.palette).
	colours colourPatch
}

// SettingsNotes is what the settings load has to say for itself: the file that
// was used, or the values that had to be repaired. main prints these to stderr
// once — a multi-path settings search that prints nothing is magic (skill:
// portable-design, "Discovery & Transparency").
func (m *Model) SettingsNotes() []string { return m.setNotes }

// Zoom is the factor the frame multiplies the window's pixels-per-dp by.
func (m *Model) Zoom() float64 { return m.set.cfg.Zoom }

// ScrollSpeed is the wheel multiplier for every list in the window.
func (m *Model) ScrollSpeed() float64 { return m.set.cfg.ScrollSpeed }

// PinsCustomised says whether the type list floats the types that already have
// a default to the top. It is the answer of `pin_customised_first`, read from
// the settings that were loaded — the shipped default is yes, and a Model that
// never loaded anything (a zero value in a test) gets the shipped answer too.
func (m *Model) PinsCustomised() bool { return m.set.cfg.PinsCustomisedFirst() }

// UnsetDanglingDefault is the starting answer of the removal card's "unset the
// defaults that point at it" checkbox. It is a DEFAULT of a per-change
// decision: the checkbox stays in the card, and a click wins over the file for
// that removal.
func (m *Model) UnsetDanglingDefault() bool { return m.set.cfg.UnsetsDanglingOnRemove() }

// ColourScheme is the desktop's own answer ("" when it keeps it somewhere
// zen-def will not look, which is a hint and not an error). It is never the
// `theme_when_undetected` fallback: that answer is ThemeName's, and a note that
// quoted it as "the desktop said" would be lying about the desktop.
func (m *Model) ColourScheme() string { return m.set.colour.Detected }

// Density is the layout rhythm the frame draws with: the numbers behind the
// `ui_density` name, resolved once here so no widget has to ask twice (and
// so the zero-value Model a test builds gets the shipped rhythm, exactly the
// way roleTable() answers for a Model that never loaded settings).
func (m *Model) Density() density {
	if m.set.dens.set {
		return m.set.dens
	}
	return defaultDensity()
}

// ExtraSchemes is the universe seed the settings file asked for: every entry
// of `extra_schemes` in its x-scheme-handler/ spelling. It is a value on the
// Model, not a mutation of the Env or of the MIME package's knowledge, because
// internal/mime must not import internal/config.
func (m *Model) ExtraSchemes() []mime.Type { return m.set.schemes }

// ThemeName is the palette the window wears: the configured profile, or — for
// "auto", and for a settings value that never went through config.sanitise —
// light or dark as the desktop's own settings file answered, falling back to
// `theme_when_undetected` when nothing readable answered at all.
func (m *Model) ThemeName() string {
	switch m.set.cfg.Theme {
	case config.ThemeAuto, "":
		if m.set.colour.Colour == xdg.ColourDark {
			return config.ThemeDark
		}
		return config.ThemeLight
	}
	return m.set.cfg.Theme
}

// Dark reports whether the palette in play paints a dark page. An explicit
// setting outranks the desktop, and a profile is as dark as its own bg is —
// which is why Cobalt2 is dark over a light desktop without this file knowing
// anything about Cobalt2's colours.
func (m *Model) Dark() bool { return m.palette().dark }

// palette is the colour set the window wears: the named palette, with the
// settings file's `theme_colors` patched over it. It is the ONE answer to that
// question — Dark(), the frame's propagate and every derived surface go through
// it — so a patched bg cannot reach the page without also moving the selected
// row, the chip and the warning strip that mix from it. An absent key is the
// empty patch, which is the named palette untouched.
func (m *Model) palette() pal { return palNamed(m.ThemeName()).patched(m.set.colours) }

// SettingsPath is the file a settings change is written to.
func (m *Model) SettingsPath() string { return m.set.where.Path }

// StepZoom is Ctrl+= / Ctrl+-: one configured step, saved, and said out loud.
// The bool says whether anything moved, which is what the tests assert and
// what a future "zoom is back to the desktop size, so forget the status line"
// would need.
func (m *Model) StepZoom(dir int) bool {
	if !m.set.cfg.StepZoom(dir) {
		if m.set.cfg.AtZoomEdge(dir) {
			m.status = StatusLine{Kind: StatusInfo, Text: "Text size " + m.set.cfg.Percent() +
				" is as " + edgeWord(dir) + " as zen-def goes"}
		}
		return false
	}
	m.announceZoom()
	return true
}

// edgeWord is the adjective for the end of the range the user just hit.
func edgeWord(dir int) string {
	if dir < 0 {
		return "small"
	}
	return "big"
}

// ResetZoom is Ctrl+0 — back to the size the window manager asked for.
func (m *Model) ResetZoom() bool {
	if !m.set.cfg.ResetZoom() {
		if m.set.cfg.Zoom == config.ZoomDefault {
			m.status = StatusLine{Kind: StatusInfo, Text: "Text size " + m.set.cfg.Percent() +
				" is already the size the desktop asked for"}
		}
		return false
	}
	m.announceZoom()
	return true
}

// announceZoom writes the status line and the file. A zoom that was not
// persisted says so: a user who zooms once and never thinks about it again
// should learn now that the file could not be written, not later.
func (m *Model) announceZoom() {
	m.status = StatusLine{Kind: StatusInfo, Text: "Text size " + m.set.cfg.Percent() +
		" (Ctrl+= larger, Ctrl+- smaller, Ctrl+0 the desktop size)" + m.saveSettings()}
}

// saveSettings writes the settings file and returns the sentence about it, ""
// when the write succeeded.
func (m *Model) saveSettings() string {
	if err := config.Save(m.set.where, m.set.cfg); err != nil {
		return " — not saved: " + err.Error()
	}
	return ""
}

// zoomKeyNames is every key the frame registers a Ctrl chord for. It lives
// next to the mapping rather than in the Gio file so a test can insist the two
// agree: a name the model acts on but the frame never asks for is a key that
// does nothing, and that is the kind of bug a user calls "the shortcut is
// broken". The names are the characters the keyboard reports (XKB keysyms).
var zoomKeyNames = []string{"=", "+", "-", "_", "0"}

// zoomShortcut is the whole keyboard mapping: which key name means which step.
//
// Every binding has two spellings because a real keyboard reports the SHIFTED
// name for a shifted key: Ctrl++ is Ctrl+Shift+= on a US layout and Ctrl+Shift++
// elsewhere, and Ctrl+_ is Ctrl+Shift+- on US.
func zoomShortcut(name string) (dir int, reset bool) {
	switch name {
	case "+", "=":
		return +1, false
	case "-", "_":
		return -1, false
	case "0":
		return 0, true
	}
	return 0, false
}

// probeColourScheme re-reads the desktop's own answer. Called at startup and on
// Refresh — zen-def runs no portal client and starts no timer, so a live switch
// of the desktop theme is picked up by the next Refresh rather than instantly.
//
// The settings file's two answers travel INTO the probe as arguments
// (xdg.ColourOptions): the files to ask before the built-in candidates, and the
// colour to wear when nothing answers. The Env is never modified.
func (m *Model) probeColourScheme() {
	m.set.colour = m.env.ProbeColour(xdg.ColourOptions{
		ExtraFiles:     m.set.cfg.ThemeFiles,
		WhenUndetected: m.set.cfg.WhenUndetected(),
	})
}

// probeIconTheme is the honest half of `icon_theme`: an override that names a
// theme with no index.theme on this box still renders (the letter badges), but
// the user is told which directories were searched and which file would fix it
// — the codebase's habit, and the only answer for a desktop that has the theme
// under a name zen-def was never told.
func (m *Model) probeIconTheme() {
	theme := m.iconTheme()
	if theme == "" || m.env.HasIconTheme(theme) {
		return
	}
	m.setNotes = append(m.setNotes, "icon_theme = "+theme+" is not an installed icon theme: "+
		"no index.theme in "+strings.Join(m.env.IconThemeDirs(theme), ", ")+
		" — the icons fall back to letter badges until that file exists")
}

// iconTheme is the name the icon lookup should prefer: the settings file's
// override when it named one, "" (detect) when it did not.
func (m *Model) iconTheme() string { return strings.TrimSpace(m.set.cfg.IconTheme) }

// applySettings turns what the process read once into the Model's state, and
// keeps the notes for main to print.
//
// The file itself is read in cmd/zen-def (main.go), not here: the window's
// geometry is about to want the same values, and a second config.Load in the
// same process would read the file twice and let the two answers disagree. So
// this function is given the config, the notes its load produced (the repairs,
// said in the load's own words) and the file a change is written back to.
//
// A value the user edited by hand while zen-def was running is not chased: the
// file is read on startup and written on change.
func (m *Model) applySettings(cfg config.Config, notes []string, where config.Location) {
	m.set.cfg, m.set.where = cfg, where
	// The two keys that are an option of a dialog the Model owns: the plan
	// dialog and the wizard read these fields, and the user's click overwrites
	// them for the rest of the session. The constructor no longer decides them.
	m.addAssoc = cfg.AddsAddedAssociations()
	m.alsoShadow = cfg.AlsoWritesShadow()
	// The three keys whose value is a fact the Model spends: the scheme seed,
	// the rhythm and the palette patch. All are resolved once, here, where a
	// settings key becomes model state; the frame and the loaders only ever
	// read the result, and what each one refused is kept for the notes below.
	var repairs []string
	m.set.schemes, repairs = schemesFromConfig(cfg, repairs)
	m.set.dens = densityFor(cfg.DensityName())
	m.set.colours, repairs = parseColourPatch(cfg.ThemeColors, repairs)
	said := "settings loaded from " + where.String()
	if !where.Found {
		said = "no settings file yet; a settings change would be written to " + where.Path
	}
	m.setNotes = append(append([]string{said}, notes...), repairs...)

	m.probeColourScheme()
	m.probeIconTheme()
	switch c := m.set.colour.Detected; {
	case c != "":
		// The file that answered is named, because "the desktop says dark" and
		// "the file zen-def read says dark" are different promises when the user
		// is holding a settings file of their own (`theme_files`).
		fromFile := ""
		if m.set.colour.Source != "" {
			fromFile = " in " + m.set.colour.Source
		}
		m.setNotes = append(m.setNotes, "the desktop's own settings say "+c+fromFile+
			", and theme = "+cfg.Theme+" paints the "+m.ThemeName()+" palette ("+darkWord(m.Dark())+")")
	case cfg.Theme == config.ThemeAuto:
		// The honest failure of "follow the system": a desktop that keeps the
		// answer in a database zen-def will not read gets the colour the
		// settings file named for exactly that case — light, until the user
		// says otherwise — and the note names the key that decided as well as
		// the file that would settle it outright.
		say, advise := config.ThemeDark, "to say so"
		if cfg.WhenUndetected() == xdg.ColourDark {
			say, advise = config.ThemeLight, "to change your mind"
		}
		m.setNotes = append(m.setNotes,
			"nothing readable says whether the desktop is dark, so theme_when_undetected = "+
				cfg.WhenUndetected()+" paints the "+m.ThemeName()+" window: "+
				"write \"theme\": \""+say+"\" in "+where.Path+" "+advise+" (the palettes are "+
				strings.Join(config.ThemeProfiles, ", ")+")")
	default:
		// A named profile needs no answer from the desktop, and still says what
		// it wore: "theme": "cobalt2" that quietly became the light window is
		// the failure a user cannot debug without this line.
		m.setNotes = append(m.setNotes, "theme = "+cfg.Theme+" paints its own palette ("+
			darkWord(m.Dark())+")")
	}
}

// darkWord is the adjective the startup notes use for a palette's page.
func darkWord(dark bool) string {
	if dark {
		return "dark"
	}
	return "light"
}

// --------------------------------------------------------- the scheme seed ---

// schemesFromConfig normalises the settings file's `extra_schemes` list into
// the seed the MIME universe is loaded with, and adds one note per entry it had
// to refuse. The rules are the ones PROJECT_OVERVIEW.md prints:
//
//   - "magnet" and "x-scheme-handler/magnet" are the same row, so a bare scheme
//     gets the prefix and the answer is the prefixed spelling;
//   - duplicates (in either spelling) collapse to one seed;
//   - an entry that is empty after trimming is refused, not silently dropped —
//     a key that says nothing is a typo the user should hear about.
//
// A name that is not a valid type at all is NOT refused here: it goes into the
// seed and internal/mime, which owns the shape test, reports it. This package
// does not decide what a MIME type is.
func schemesFromConfig(cfg config.Config, notes []string) ([]mime.Type, []string) {
	var out []mime.Type
	seen := map[mime.Type]bool{}
	for i, raw := range cfg.ExtraSchemes {
		s := strings.TrimSpace(raw)
		if s == "" {
			notes = append(notes, fmt.Sprintf("settings: extra_schemes entry #%d is empty, so it seeds nothing"+
				" (a scheme is \"magnet\" or \"x-scheme-handler/magnet\")", i+1))
			continue
		}
		if !strings.Contains(s, "/") {
			s = mime.SchemePrefix + s
		}
		t := mime.Normalize(mime.Type(s))
		if seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out, notes
}

// ------------------------------------------------------------- the role table ---

// buildRoles resolves the Common-tasks table from the settings that were just
// read. It is called once, at startup, because the table is what every role
// question is asked of; "roles: audio" in the file therefore needs a restart,
// which is the same contract "theme" has.
func (m *Model) buildRoles() {
	t, notes := mime.NewRoleTable(rolesFromConfig(m.set.cfg))
	m.roles = t
	m.setNotes = append(m.setNotes, notes...)
}

// roleTable is the Model's table, or the built-in one for a Model that never
// loaded settings (a zero-value Model in a test is allowed to ask).
func (m *Model) roleTable() *mime.RoleTable {
	if m.roles == nil {
		return mime.DefaultRoleTable()
	}
	return m.roles
}

// rolesFromConfig merges the settings file's "roles" list over the built-in
// rows and returns the rows in strip order.
//
// The rule is the one that makes both jobs doable with one list:
//
//   - an entry whose id names a built-in row PATCHES it, field by field; an
//     omitted field keeps the built-in's answer, so relabelling or hiding a row
//     never forces the user to retype its bundle of types. Types are the one
//     exception: `types` REPLACES the bundle, because re-bundling is the point
//     of editing the list; `disabled` likewise always says exactly what it is
//     told;
//   - an entry whose id is new ADDS a row, labelled from the id when the file
//     said no label ("code-python" → "Code python");
//   - the merged rows come first, in the order the file listed them, and the
//     built-ins nobody mentioned follow in their default order — which is how
//     the strip gets re-ordered as well as extended.
//
// Nothing here refuses a bad row: NewRoleTable repairs, drops and reports, so
// the same rules apply to a hand-built table in a test.
func rolesFromConfig(cfg config.Config) []mime.RoleDef {
	defs := mime.DefaultRoles()
	at := map[mime.Role]int{}
	for i, d := range defs {
		at[d.Role] = i
	}
	out := make([]mime.RoleDef, 0, len(defs)+len(cfg.Roles))
	listed := map[mime.Role]bool{}
	for _, c := range cfg.Roles {
		id := mime.Role(strings.ToLower(strings.TrimSpace(c.ID)))
		if id == "" {
			out = append(out, mime.RoleDef{}) // the file's empty id: NewRoleTable notes it
			continue
		}
		base, known := mime.RoleDef{Role: id, Label: humanRole(id)}, false
		if i, ok := at[id]; ok {
			// A patch starts from the built-in row, so every field the file left
			// out keeps the answer it already had.
			base, known = defs[i], true
		}
		d := patchRole(base, c, known)
		listed[id] = true
		out = append(out, d)
	}
	for _, d := range defs {
		if !listed[d.Role] {
			out = append(out, d)
		}
	}
	return out
}

// patchRole applies one settings entry to the row it patches. A field the file
// did not mention keeps the row it started from, which is the difference
// between "relabel Mail" and "relabel Mail and lose text/rfc822-headers".
func patchRole(d mime.RoleDef, c config.Role, known bool) mime.RoleDef {
	d.Role = mime.Role(strings.ToLower(strings.TrimSpace(c.ID)))
	if l := strings.TrimSpace(c.Label); l != "" {
		d.Label = l
	}
	if len(c.Types) > 0 {
		ts := make([]mime.Type, 0, len(c.Types))
		for _, t := range c.Types {
			ts = append(ts, mime.Type(strings.TrimSpace(t)))
		}
		d.Types = ts
	}
	if c.Category != "" {
		d.Category = c.Category
	}
	if len(c.Categories) > 0 {
		d.Categories = append([]string(nil), c.Categories...)
	}
	if c.URLs != nil {
		d.URLs = *c.URLs
	}
	if c.Xfce != "" {
		d.Xfce = c.Xfce
	}
	if len(c.Guess) > 0 {
		d.Guess = append([]string(nil), c.Guess...)
	}
	// A new row has nothing inherited to protect: without a category hint of
	// its own, one guessed from its types is worth having, so that a bundle of
	// audio/* still ranks audio players first. "known == false" is the guard.
	if !known && d.Category == "" {
		d.Category = guessCategory(d.Types)
	}
	d.Disabled = c.Disabled
	return d
}

// humanRole is the label of a role the file invented: "pdf-reader" reads as
// "Pdf reader" rather than the raw key, and an id like "school work" survives
// its own spaces.
func humanRole(r mime.Role) string {
	s := strings.TrimSpace(string(r))
	if s == "" {
		return s
	}
	s = strings.NewReplacer("-", " ", "_", " ").Replace(s)
	runes := []rune(s)
	runes[0] = []rune(strings.ToUpper(string(runes[0])))[0]
	return string(runes)
}

// guessCategory is the XDG category of a bundle nobody described: the class of
// its first type. It is a hint for candidate ordering and nothing else, so the
// first type — which the strip also selects first — is the honest thing to ask.
func guessCategory(types []mime.Type) string {
	if len(types) == 0 {
		return ""
	}
	top := strings.SplitN(string(mime.Normalize(types[0])), "/", 2)[0]
	switch top {
	case "audio", "video":
		return "AudioVideo"
	case "image":
		return "Graphics"
	case "text", "application":
		return "Utility"
	}
	return "" // a scheme handler, or a class no XDG category describes
}
