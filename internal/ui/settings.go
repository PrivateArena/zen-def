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
	// sysColour is xdg.Env.ColourScheme(): xdg.ColourDark, xdg.ColourLight,
	// or "" when no readable desktop setting answers the question.
	sysColour string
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
// zen-def will not look, which is a hint and not an error).
func (m *Model) ColourScheme() string { return m.set.sysColour }

// ThemeName is the palette the window wears: the configured profile, or — for
// "auto", and for a settings value that never went through config.sanitise —
// light or dark as the desktop's own settings file answered.
func (m *Model) ThemeName() string {
	switch m.set.cfg.Theme {
	case config.ThemeAuto, "":
		if m.set.sysColour == xdg.ColourDark {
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
func (m *Model) Dark() bool { return palNamed(m.ThemeName()).dark }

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
func (m *Model) probeColourScheme() {
	m.set.sysColour = m.env.ColourScheme()
}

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
	said := "settings loaded from " + where.String()
	if !where.Found {
		said = "no settings file yet; a settings change would be written to " + where.Path
	}
	m.setNotes = append([]string{said}, notes...)

	m.probeColourScheme()
	switch c := m.set.sysColour; {
	case c != "":
		m.setNotes = append(m.setNotes, "the desktop's own settings say "+c+
			", and theme = "+cfg.Theme+" paints the "+m.ThemeName()+" palette ("+darkWord(m.Dark())+")")
	case cfg.Theme == config.ThemeAuto:
		// The honest failure of "follow the system": a desktop that keeps the
		// answer in a database zen-def will not read gets the light window, and
		// says which file to fix.
		m.setNotes = append(m.setNotes,
			"nothing readable says whether the desktop is dark, so the window is light: "+
				"write \"theme\": \"dark\" in "+where.Path+" to say so (the palettes are "+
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

// ------------------------------------------------------- the role table ---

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
