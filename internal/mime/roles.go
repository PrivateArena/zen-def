package mime

import (
	"fmt"
	"strings"
)

// Role is one "common task": a fixed bundle of types so one click does the
// whole job ("make this the web browser" sets the two scheme handlers,
// text/html, application/xhtml+xml and application/xml at once).
//
// A Role is a STRING id, not an iota, because the same id is what the settings
// file writes, what the strip prints, and what the inverse table answers with.
// That is what lets config.json add a role: the row is data, and no Go switch,
// label map or order list has to grow with it.
type Role string

const (
	RoleWebBrowser Role = "web-browser"
	RoleMailReader Role = "mail-reader"
	RoleCalendar   Role = "calendar"
	RoleTextEditor Role = "text-editor"
	RoleCode       Role = "code"
	RoleVideo      Role = "video"
	RoleAudio      Role = "audio"
	RoleImages     Role = "images"
	RolePDF        Role = "pdf"
	RoleArchives   Role = "archives"
	RoleFiles      Role = "files"
	RoleTerminal   Role = "terminal"
)

// RoleDef is one row of the Common-tasks table: everything zen-def knows about
// a task. The built-in rows and a config.json entry are the same shape, so
// "add Audio to the panel" is a data edit, never a code edit.
type RoleDef struct {
	// Role is the id: what the settings file writes and what a plan's
	// provenance names. It is stable, unlike Label.
	Role Role
	// Label is the human name on the button (English only, Q4).
	Label string
	// Types is the bundle, in assignment order. The x-scheme-handler entries
	// come first because they are the ones a consumer actually consults for
	// "open this link". Types do not have to be known to shared-mime-info
	// (x-scheme-handler/trash is F29's witness: a key the real registry
	// contains that the database has never heard of — it still belongs).
	Types []Type
	// Category is the XDG desktop category that hints "this app is probably
	// the one for this role" (see ui.Model.candidates). "" = no hint.
	Category string
	// Categories is the Categories= value the wizard writes for an entry it
	// registers with this role ticked. It defaults to [Category]; the two
	// differ where the freedesktop menu wants a main category first
	// ("Network;WebBrowser").
	Categories []string
	// Guess is the set of lowercase substrings of a binary's name that
	// pre-tick this role in the wizard (step 3's guess). Match order is the
	// table's order, so a specific name has to come before a general one.
	Guess []string
	// URLs says the entry receives a URI rather than file paths even for a
	// type that is not itself an x-scheme-handler (text/html, application/xml,
	// text/rfc822-headers): the reason the wizard demands %u (§5.3).
	URLs bool
	// Xfce names the Xfce helpers.rc category this role answers (F11 knows
	// "WebBrowser" and "MailReader"); "" = Xfce has no key for it.
	Xfce string
	// Headline is the type the receipt speaks about when the whole bundle is
	// written at once — the one a person means by the task, which is not always
	// the first one the row lists (the browser row leads with http because that
	// is the older handler, but "my browser" is asked about https). "" = the
	// first type of the row that the selection actually contains.
	Headline Type
	// Disabled keeps the row's types in RoleOf (a role is a fact about the
	// type) and drops the row from the strip and the wizard's checkbox list.
	Disabled bool
}

// Clone is a deep copy, so handing a row to a caller never hands out the table.
func (d RoleDef) Clone() RoleDef {
	out := d
	out.Types = append([]Type(nil), d.Types...)
	out.Categories = append([]string(nil), d.Categories...)
	out.Guess = append([]string(nil), d.Guess...)
	return out
}

// DefaultRoles is the built-in table: the plan §5.2 rows, plus the four bundles
// every desktop's "Preferred Applications" panel has and §5.2 did not list —
// Audio, Archives, Calendar and Code. The order of the returned slice IS the
// strip's order; a config.json "roles" list can re-order, relabel, re-bundle,
// disable or extend these rows without a rebuild (see ui.settings).
//
// A fresh slice every call: the table is derived from it, and nothing may be
// able to edit the defaults out from under another Model.
func DefaultRoles() []RoleDef {
	return []RoleDef{
		{
			Role: RoleWebBrowser, Label: "Web browser",
			Types: []Type{
				SchemePrefix + "http", SchemePrefix + "https",
				// application/xml, not text/xml: the modern canonical name
				// (shared-mime-info aliases line 308). mime.DB.Canonical adapts
				// the key to the running system's aliases, so a box where the
				// old spelling is still canonical gets the right key too.
				"text/html", "application/xhtml+xml", "application/xml",
			},
			Category: "WebBrowser", Categories: []string{"Network", "WebBrowser"},
			Guess: []string{"firefox", "chrome", "chromium", "brave", "edge", "opera", "vivaldi", "browser"},
			URLs:  true,
			Xfce:  "WebBrowser",
			// https, not the row's first type: the bundle is written in one
			// click and the receipt answers about the scheme people mean.
			Headline: SchemePrefix + "https",
		},
		{
			Role: RoleMailReader, Label: "Mail",
			Types:    []Type{SchemePrefix + "mailto", "text/rfc822-headers"},
			Category: "Email", Categories: []string{"Network", "Email"},
			Guess: []string{"thunderbird", "betterbird", "mailspring", "geary", "claws", "mail"},
			URLs:  true,
			Xfce:  "MailReader",
		},
		{
			// Every major panel pairs Mail with Calendar: an .ics invite that no
			// one claims opens in a text editor. URLs is true because the bundle
			// contains x-scheme-handler/webcal and a role writes ONE Exec line:
			// a URI argument reaches both a webcal client and a calendar that
			// opens a local .ics, while %F reaches neither for webcal: (the same
			// reason the browser bundle is a URL role, text/html and all).
			Role: RoleCalendar, Label: "Calendar",
			Types:    []Type{SchemePrefix + "webcal", "text/calendar"},
			Category: "Office", Categories: []string{"Office", "Calendar"},
			Guess: []string{"calendar", "evolution", "kontact", "khal", "gnome-calendar", "planner"},
			URLs:  true,
		},
		{
			Role: RoleTextEditor, Label: "Text editor",
			Types:    []Type{"text/plain"},
			Category: "TextEditor", Categories: []string{"Utility", "TextEditor"},
			Guess: []string{"kate", "gedit", "nano", "vim", "neovim", "emacs", "sublime", "mousepad", "editor", "writer"},
		},
		{
			// The developer's half of "text editor": a plain editor for
			// configs and an IDE for sources, set apart.
			Role: RoleCode, Label: "Code",
			Types: []Type{
				"text/x-python", "text/x-csrc", "text/x-c++src",
				"text/x-shellscript", "application/json", "text/markdown",
			},
			Category: "Development", Categories: []string{"Development", "TextEditor"},
			Guess: []string{"code", "codium", "cursor", "jetbrains", "idea", "pycharm",
				"goland", "webstorm", "eclipse", "gnome-builder", "liteide", "zed"},
		},
		{
			Role: RoleVideo, Label: "Video",
			// video/matroska, not video/x-matroska: the modern canonical name
			// (aliases line 328); mime.DB.Canonical adapts the key to the
			// running system's aliases, x- spelling included.
			Types:    []Type{"video/matroska", "video/mp4"},
			Category: "AudioVideo", Categories: []string{"AudioVideo"},
			Guess: []string{"vlc", "mpv", "mplayer", "totem", "celluloid", "kdenlive"},
		},
		{
			// After Video on purpose: "AudioVideo" is one XDG category and the
			// first row claiming it wins the wizard guess, which is today's
			// answer (a Categories=AudioVideo app is the video player).
			Role: RoleAudio, Label: "Audio",
			Types: []Type{
				"audio/mpeg", "audio/flac", "audio/ogg", "audio/x-vorbis+ogg",
				"audio/mp4", "audio/aac", "audio/vnd.wave",
			},
			Category: "AudioVideo", Categories: []string{"AudioVideo", "Player"},
			Guess: []string{"audacious", "deadbeef", "amarok", "strawberry", "rhythmbox",
				"cmus", "spotify", "music", "quod", "juk"},
		},
		{
			Role: RoleImages, Label: "Images",
			Types:    []Type{"image/png", "image/jpeg"},
			Category: "Graphics", Categories: []string{"Graphics", "Viewer"},
			Guess: []string{"gimp", "krita", "digikam", "eog", "gwenview", "nomacs", "feh", "image"},
		},
		{
			Role: RolePDF, Label: "PDF",
			Types:    []Type{"application/pdf"},
			Category: "Viewer", Categories: []string{"Utility", "Viewer"},
			Guess: []string{"pdf", "okular", "mupdf", "evince", "zathura", "sumatra"},
		},
		{
			// The most annoying one to do by hand: ten types, one action.
			Role: RoleArchives, Label: "Archives",
			Types: []Type{
				"application/zip", "application/x-tar", "application/gzip",
				"application/x-bzip2", "application/x-xz", "application/zstd",
				"application/x-7z-compressed", "application/vnd.rar",
				"application/x-compressed-tar",
			},
			Category: "Archiving", Categories: []string{"Utility", "Archiving"},
			Guess: []string{"file-roller", "xarchiver", "engrampa", "peazip", "archive",
				"7z", "p7zip"},
		},
		{
			Role: RoleFiles, Label: "Files",
			Types:    []Type{"inode/directory", SchemePrefix + "trash"},
			Category: "FileManager", Categories: []string{"System", "FileManager"},
			Guess: []string{"thunar", "nautilus", "dolphin", "pcmanfm", "nemo", "worker"},
		},
		{
			Role: RoleTerminal, Label: "Terminal",
			Types:    []Type{SchemePrefix + "term"},
			Category: "TerminalEmulator", Categories: []string{"System", "TerminalEmulator"},
			Guess: []string{"term", "konsole", "alacritty", "xterm", "kitty", "foot", "wezterm"},
		},
	}
}

// RoleTable is a Common-tasks table: the rows, the type→role inverse, and
// nothing else. It is built once per run from the defaults patched by the
// settings file, then read by the Model, the strip, the wizard and the
// candidate ranking — the single source the whole UI asks the same question of.
//
// It is immutable after NewRoleTable: every getter returns a copy.
type RoleTable struct {
	defs   []RoleDef
	at     map[Role]int
	byType map[Type]Role
}

// defaultTable is the built-in table, built once at first use.
var defaultTable = func() *RoleTable {
	t, _ := NewRoleTable(DefaultRoles())
	return t
}()

// DefaultRoleTable is the table of DefaultRoles(), unpatched. A Model with no
// settings file wears it, and a test can name it.
func DefaultRoleTable() *RoleTable { return defaultTable }

// NewRoleTable builds the table from defs, in order. It repairs what it can and
// says so: an id-less or type-less row is dropped (a button that writes nothing
// is a bug the user cannot fix), a type listed in two rows stays with the row
// that came first (the same rule the built-in table documented), and a row with
// no label is labelled with its id.
func NewRoleTable(defs []RoleDef) (*RoleTable, []string) {
	var notes []string
	t := &RoleTable{at: map[Role]int{}, byType: map[Type]Role{}}
	owner := map[Type]Role{} // first row to claim a type keeps it
	for i, d := range defs {
		d = d.Clone()
		d.Role = Role(strings.ToLower(strings.TrimSpace(string(d.Role))))
		if d.Role == "" {
			notes = append(notes, fmt.Sprintf("roles: entry #%d has no id, so it is ignored", i+1))
			continue
		}
		if _, dup := t.at[d.Role]; dup {
			notes = append(notes, fmt.Sprintf("roles: %q is listed twice, so the second row is ignored", d.Role))
			continue
		}
		d.Label = strings.TrimSpace(d.Label)
		if d.Label == "" {
			d.Label = string(d.Role)
			notes = append(notes, fmt.Sprintf("roles: %q has no label, so the button says %q", d.Role, d.Label))
		}
		d.Types = normaliseTypes(d)
		if len(d.Types) == 0 {
			notes = append(notes, fmt.Sprintf("roles: %q names no usable type, so it gets no button (a role is a bundle of types to write)", d.Role))
			continue
		}
		if len(d.Categories) == 0 && d.Category != "" {
			d.Categories = []string{d.Category}
		}
		d.Headline = Normalize(d.Headline)
		// One pass over the bundle for the inverse table, so the notes name the
		// row that actually lost the type.
		for _, ty := range d.Types {
			if had, taken := owner[ty]; taken {
				notes = append(notes, fmt.Sprintf("roles: %s belongs to %q and %q, so %q keeps it", ty, had, d.Role, had))
				continue
			}
			owner[ty] = d.Role
		}
		// Keep only the types this row won, and remember them in both indexes.
		kept := d.Types[:0]
		for _, ty := range d.Types {
			if owner[ty] != d.Role {
				continue
			}
			kept = append(kept, ty)
			t.claim(ty, d.Role)
		}
		d.Types = kept
		if d.Headline != "" && !bundleHas(d.Types, d.Headline) {
			notes = append(notes, fmt.Sprintf("roles: %q headlines %s, which is not part of its bundle, so the row headlines with its first type", d.Role, d.Headline))
			d.Headline = ""
		}
		if len(d.Types) == 0 {
			notes = append(notes, fmt.Sprintf("roles: every type of %q belongs to a row listed before it, so %q loses its button", d.Role, d.Role))
			continue
		}
		if len(d.Categories) == 0 {
			d.Categories = nil
		}
		t.at[d.Role] = len(t.defs)
		t.defs = append(t.defs, d)
	}
	return t, notes
}

// claim records one type under one role, plus the bare spelling of a scheme:
// registry keys and hand-edited entries spell "mailto" as often as
// "x-scheme-handler/mailto", and both mean the same intent.
func (t *RoleTable) claim(ty Type, r Role) {
	t.byType[ty] = r
	if s := strings.TrimPrefix(string(ty), string(SchemePrefix)); s != string(ty) && s != "" {
		if _, taken := t.byType[Type(s)]; !taken {
			t.byType[Type(s)] = r
		}
	}
}

// normaliseTypes trims, normalises and de-duplicates a bundle, keeping order:
// the order IS the assignment order and the first type is the one the detail
// pane selects.
func normaliseTypes(d RoleDef) []Type {
	seen := map[Type]bool{}
	out := make([]Type, 0, len(d.Types))
	for _, ty := range d.Types {
		n := Normalize(ty)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

// Defs is every row in table order, disabled rows included (a copy).
func (t *RoleTable) Defs() []RoleDef {
	return t.rows(true)
}

// Rows is what the strip and the wizard offer: table order, disabled rows out.
func (t *RoleTable) Rows() []RoleDef { return t.rows(false) }

func (t *RoleTable) rows(withDisabled bool) []RoleDef {
	out := make([]RoleDef, 0, len(t.defs))
	for _, d := range t.defs {
		if d.Disabled && !withDisabled {
			continue
		}
		out = append(out, d.Clone())
	}
	return out
}

// Def is one row, and whether the table knows it.
func (t *RoleTable) Def(r Role) (RoleDef, bool) {
	i, ok := t.at[r]
	if !ok {
		return RoleDef{}, false
	}
	return t.defs[i].Clone(), true
}

// Label is the row's human name, or the id itself for a role the table does
// not know — a badge must never print an empty string.
func (t *RoleTable) Label(r Role) string {
	if d, ok := t.Def(r); ok {
		return d.Label
	}
	return string(r)
}

// Types is the bundle in assignment order, or nil for an unknown role.
func (t *RoleTable) Types(r Role) []Type {
	d, ok := t.at[r]
	if !ok {
		return nil
	}
	return append([]Type(nil), t.defs[d].Types...)
}

// Category is the row's XDG category hint ("" when it has none).
func (t *RoleTable) Category(r Role) string {
	d, ok := t.at[r]
	if !ok {
		return ""
	}
	return t.defs[d].Category
}

// RoleOf reports the common task a type belongs to. Pure table lookup on the
// normalised name: ancestry is listed by Ancestry but never applied here
// (text/html is web-browser because the row says so, not because its parent
// text/plain is text-editor), and a type no row names has no role — it stays
// perfectly assignable, just not part of a one-click bundle.
func (t *RoleTable) RoleOf(ty Type) (Role, bool) {
	r, ok := t.byType[Normalize(ty)]
	return r, ok
}

// WantsURLs reports whether an entry defaulted for ty receives a URI rather
// than file paths — the reason the wizard demands %u and not %F (§5.3: "URL
// roles (browser, mail) => %u; file roles => %F"). A type that belongs to a row
// follows the ROW's field code, which is how x-scheme-handler/trash and
// x-scheme-handler/term keep %F even though they are scheme handlers: the bundle
// is written into ONE entry's Exec, so the row and not the individual type has
// to answer. Any x-scheme-handler/* that belongs to NO row (ftp, magnet, a
// private app scheme) receives a URI string by definition, so it wants %u; plain
// file types want %F.
func (t *RoleTable) WantsURLs(ty Type) bool {
	n := Normalize(ty)
	if r, ok := t.byType[n]; ok {
		d, has := t.Def(r)
		return has && d.URLs
	}
	return strings.HasPrefix(string(n), string(SchemePrefix))
}

// WantsAny reports whether any of types does, which is the wizard's question:
// the entry it writes has ONE Exec line for the whole selection.
func (t *RoleTable) WantsAny(types []Type) bool {
	for _, ty := range types {
		if t.WantsURLs(ty) {
			return true
		}
	}
	return false
}

// bundleHas is the bundle's own "is this type listed" question, answered on
// normalised names.
func bundleHas(types []Type, want Type) bool {
	w := Normalize(want)
	for _, t := range types {
		if t == w {
			return true
		}
	}
	return false
}

// Headline is the type a receipt, a plan or a status line should speak about for
// this selection — the answer the Common-tasks table gives, so a bundle defined
// in the settings file is described exactly like a shipped one and a new row
// needs no code here.
//
// The rule, in the table's own order:
//
//   - the first selected type that belongs to a row decides the row (a selection
//     is a bundle of one task more often than not, and the selection order is
//     what the caller means first);
//   - that row answers with its Headline when the selection contains it — which
//     is how the browser bundle, listed http first, still headlines
//     x-scheme-handler/https;
//   - otherwise with the first of the row's own types the selection contains,
//     in the row's assignment order;
//   - and if no selected type belongs to any row, the first selected type.
//
// "" is the answer for an empty selection: the caller then names no type, which
// is what Plan.Type and the receipt already read as "verify nothing".
func (t *RoleTable) Headline(types []Type) Type {
	first := Type("")
	for _, ty := range types {
		n := Normalize(ty)
		if n == "" {
			continue
		}
		if first == "" {
			first = n
		}
		r, ok := t.byType[n]
		if !ok {
			continue
		}
		d, has := t.Def(r)
		if !has {
			continue
		}
		if d.Headline != "" && bundleHas(types, d.Headline) {
			return d.Headline
		}
		for _, cand := range d.Types {
			if bundleHas(types, cand) {
				return cand
			}
		}
		return n
	}
	return first
}
