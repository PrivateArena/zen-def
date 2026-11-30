package mimeapps

import (
	"crypto/sha256"
	"io/fs"
	"os"
	"strings"

	"zen-def/internal/mime"
)

// Canonical section names of a mimeapps.list (XDG "Registered Applications
// Specification"). Section comparison is case-insensitive; key comparison is
// case-insensitive on the NORMALISED MIME type (mime.Normalize, D17).
const (
	// SectionDefaults holds "type=app.desktop" — the explicit default. Its
	// values carry no ";" terminator (F3).
	SectionDefaults = "Default Applications"
	// SectionAdded holds "type=app.desktop;other.desktop;" — the Open With
	// list. Its values are ";"-terminated lists (F3).
	SectionAdded = "Added Associations"
	// SectionRemoved and SectionDeleted are read and re-emitted verbatim.
	// GLib honours them, xdg-mime ignores them (F8); Merge reports them as a
	// note instead of pretending to apply them.
	SectionRemoved = "Removed Associations"
	SectionDeleted = "Deleted Associations"
)

// kind is what one physical line of the document is. Nothing is dropped: every
// line of the input keeps exactly one entry, whatever it is.
type kind uint8

const (
	kindBlank   kind = iota // empty or whitespace-only
	kindComment             // first non-space character is '#' or ';'
	kindSection             // "[Name]"
	kindKey                 // "key=value" where key is a plausible id/type
	kindOther               // anything else — kept verbatim, never matched
)

// line is one physical line. raw is the whole line as it appeared, without the
// "\n" and (for a CRLF file) WITH its trailing "\r", so joining with "\n"
// reproduces the original bytes.
type line struct {
	raw   string
	group string // section in force at this line ("" before the first header)
	kind  kind
	key   string // kindKey: the key exactly as written
	val   string // kindKey: the value exactly as written
}

// Value is one key's content: the raw text from the file plus the parsed id
// list. Raw is kept so a ";"-list round-trips losslessly (F8) and so a value
// the parser cannot fully understand is never silently rewritten.
type Value struct {
	IDs   []string // parsed list, junk dropped (F23: "; what happens?" is not an id)
	Raw   string   // exactly what the file says after the "="
	Term  bool     // the list is ";"-terminated
	Owner Owner    // which registry file it came from (zero for a Doc lookup)
}

// String is the first id, or the raw text when the list parsed to nothing —
// the shorthand the UI prints.
func (v Value) String() string {
	if len(v.IDs) == 0 {
		return v.Raw
	}
	return v.IDs[0]
}

// Section describes one group header of a document.
type Section struct {
	Name string   // header text, e.g. "Default Applications"
	Line int      // index of the "[Name]" line
	Keys []string // keys of the section, in file order, as written
}

// Doc is a mimeapps.list kept as a document rather than as a map: every line
// survives Load → Encode untouched, and a change rewrites the one line it
// belongs to (D6, F12).
//
// The rules that make it byte-exact:
//   - comments, blank lines, unknown groups, keys outside any section and odd
//     spacing such as "key =value" are stored verbatim;
//   - the trailing-newline decision of the original file is preserved;
//   - a CRLF file keeps CRLF on untouched lines and gets CRLF on new ones;
//   - Set on an existing key replaces that line in place and nothing else;
//   - a new key is appended at the end of its section; a missing section is
//     created at the end of the file, preceded by one blank line (F12).
type Doc struct {
	// Path is the file this document came from. It is also the path of the
	// Write a plan produces from it.
	Path string
	// Mode is the file mode as loaded (0 for a document that does not exist
	// yet, which the writer reads as "0600 when created").
	Mode fs.FileMode

	base  [32]byte // sha256 of the bytes this document was loaded from
	lines []line
	dirty bool
	crlf  bool // the file uses CRLF line endings
	lastN bool // the file ended with a newline (true for an empty file)
	exist bool // the file existed when it was loaded
}

// Load reads a registry file. A missing file is an error here; callers that are
// happy to create one use Missing.
func Load(path string) (*Doc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseDoc(path, data, modeOf(path)), nil
}

// Missing returns a document for a file that may not exist yet: when it does
// exist it behaves like Load, otherwise it returns an empty document that
// remembers the mode to create the file with. This is how a plan starts writing
// into a fresh $XDG_CONFIG_HOME without a special case.
func Missing(path string, mode fs.FileMode) (*Doc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			d := parseDoc(path, nil, mode)
			d.exist = false
			// sha256 of "no bytes": the writer compares it against the file
			// that may have appeared since, so an appearance is a conflict.
			return d, nil
		}
		return nil, err
	}
	return parseDoc(path, data, modeOf(path)), nil
}

// modeOf is the one stat the document model needs; a failure is not an error
// (mode 0 then means "keep whatever the file has").
func modeOf(path string) fs.FileMode {
	if fi, err := os.Stat(path); err == nil {
		return fi.Mode().Perm()
	}
	return 0
}

// parseDoc builds a document from bytes that are already in memory.
func parseDoc(path string, data []byte, mode fs.FileMode) *Doc {
	d := &Doc{Path: path, Mode: mode, exist: data != nil}
	d.base = sha256.Sum256(data)
	d.parse(data)
	return d
}

// Exists reports whether the file was there when the document was loaded.
func (d *Doc) Exists() bool { return d.exist }

// Dirty reports whether the document was changed since it was loaded.
func (d *Doc) Dirty() bool { return d.dirty }

// Hash is the fingerprint of the bytes this document came from. A Plan puts it
// in Write.BaseHash and ApplyAll refuses the file when the disk no longer
// matches (§5.4: an external edit must stop the writer).
func (d *Doc) Hash() [32]byte { return d.base }

// Raw is the current encoding. Identical to Encode; named for callers that
// want to hash or diff a document without thinking about dirt.
func (d *Doc) Raw() []byte { return d.Encode() }

// Encode re-emits the document. When the document was not modified the result
// is byte-identical to the file it was loaded from — asserted over the 805 B
// golden registry in document_test.go.
func (d *Doc) Encode() []byte {
	if len(d.lines) == 0 {
		return nil
	}
	var b strings.Builder
	for i, l := range d.lines {
		b.WriteString(l.raw)
		if i < len(d.lines)-1 || d.lastN {
			b.WriteByte('\n')
		}
	}
	return []byte(b.String())
}

// Lines is the number of physical lines the document holds.
func (d *Doc) Lines() int { return len(d.lines) }

// parse fills the line table from the file bytes.
func (d *Doc) parse(data []byte) {
	s := string(data)
	switch {
	case s == "":
		d.lastN = true // an empty file has no opinion; Encode returns nothing
		d.lines = nil
		return
	case strings.HasSuffix(s, "\n"):
		d.lastN = true
		s = s[:len(s)-1]
	default:
		d.lastN = false
	}

	parts := strings.Split(s, "\n")
	d.crlf = strings.HasSuffix(parts[0], "\r")

	group := ""
	d.lines = make([]line, 0, len(parts))
	for _, raw := range parts {
		l := classify(raw)
		if l.kind == kindSection {
			group = l.val
		}
		l.group = group
		d.lines = append(d.lines, l)
	}
}

// classify decides what a line is. Anything questionable becomes kindOther,
// which is kept verbatim and never matched — the safe direction for a file we
// must not damage.
func classify(raw string) line {
	l := line{raw: raw}
	t := strings.TrimSpace(raw)
	switch {
	case t == "":
		l.kind = kindBlank
	case t[0] == '#' || t[0] == ';':
		l.kind = kindComment
	case t[0] == '[':
		if name, ok := sectionName(t); ok {
			l.kind, l.val = kindSection, name
		} else {
			l.kind = kindOther
		}
	default:
		if key, val, ok := cutKV(t); ok {
			l.kind, l.key, l.val = kindKey, key, val
		} else {
			l.kind = kindOther
		}
	}
	return l
}

// sectionName extracts the name from "[Name]"; false when the header is
// malformed, in which case the line is kept as uninterpreted text.
func sectionName(t string) (string, bool) {
	if !strings.HasSuffix(t, "]") || len(t) < 3 {
		return "", false
	}
	name := strings.TrimSpace(t[1 : len(t)-1])
	return name, name != ""
}

// cutKV splits "key=value" on the FIRST '='. The key may not contain blanks: a
// line like "some note = x" is prose, not a registry entry.
func cutKV(t string) (key, val string, ok bool) {
	i := strings.IndexByte(t, '=')
	if i <= 0 {
		return "", "", false
	}
	k := strings.TrimRight(t[:i], " \t")
	if k == "" || strings.ContainsAny(k, " \t") {
		return "", "", false
	}
	return k, t[i+1:], true
}

// normKey is the only comparison form for a key: lowercase + trim (F23, D17).
func normKey(s string) string { return string(mime.Normalize(mime.Type(s))) }

// sameSection compares section names the way a reader expects: trimmed and
// case-insensitive.
func sameSection(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// find returns the index of the line for section/typ, or -1. The match is on
// the normalised type, so "text/HTML" and "text/html" are the same key and the
// FIRST line wins — the same rule Merge applies across files.
func (d *Doc) find(section, typ string) int {
	want := normKey(typ)
	for i := range d.lines {
		l := &d.lines[i]
		if l.kind != kindKey || !sameSection(l.group, section) {
			continue
		}
		if normKey(l.key) == want {
			return i
		}
	}
	return -1
}

// sectionRange returns [start,end) over the lines that belong to section,
// header included. ok is false when the section does not exist.
func (d *Doc) sectionRange(section string) (start, end int, ok bool) {
	start = -1
	for i := range d.lines {
		l := &d.lines[i]
		if l.kind != kindSection {
			continue
		}
		if sameSection(l.val, section) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			return start, i, true
		}
	}
	if start < 0 {
		return 0, 0, false
	}
	return start, len(d.lines), true
}

// insertPoint is where a new key of section goes: after the last non-blank
// line of the section — xdg-mime appends at the end of the section, before the
// next header (F12) — or right after the header when the section is empty.
func (d *Doc) insertPoint(section string) (int, bool) {
	start, end, ok := d.sectionRange(section)
	if !ok {
		return 0, false
	}
	at := start + 1
	for i := start + 1; i < end; i++ {
		if d.lines[i].kind != kindBlank {
			at = i + 1
		}
	}
	return at, true
}

// newLine builds the raw text of a key line for this file's line ending. The
// key is written in normalised form (D17: the line we write is ours to write
// canonically; every other line keeps its bytes).
func (d *Doc) newLine(key, value string) string {
	return d.finish(normKey(key) + "=" + value)
}

// newHeader renders a section header line for this file's line ending.
func (d *Doc) newHeader(section string) string {
	return d.finish("[" + section + "]")
}

// finish adds the carriage return a CRLF file expects.
func (d *Doc) finish(raw string) string {
	if d.crlf {
		return raw + "\r"
	}
	return raw
}

// Get returns the raw value stored for section/typ.
func (d *Doc) Get(section, typ string) (string, bool) {
	v, ok := d.Lookup(section, typ)
	return v.Raw, ok
}

// Lookup returns the parsed value for section/typ.
func (d *Doc) Lookup(section, typ string) (Value, bool) {
	i := d.find(section, typ)
	if i < 0 {
		return Value{}, false
	}
	ids, term, _ := splitList(d.lines[i].val)
	return Value{IDs: ids, Raw: d.lines[i].val, Term: term}, true
}

// Has reports whether section/typ has a line.
func (d *Doc) Has(section, typ string) bool { return d.find(section, typ) >= 0 }

// Keys lists the keys of one section, as written, in file order.
func (d *Doc) Keys(section string) []string {
	var out []string
	for i := range d.lines {
		l := &d.lines[i]
		if l.kind == kindKey && sameSection(l.group, section) {
			out = append(out, l.key)
		}
	}
	return out
}

// Sections lists the sections of the document in file order. A name that
// appears twice is listed once, with the keys of both occurrences.
func (d *Doc) Sections() []Section {
	var out []Section
	at := map[string]int{}
	for i := range d.lines {
		l := &d.lines[i]
		if l.kind != kindSection {
			continue
		}
		k := strings.ToLower(l.val)
		if _, ok := at[k]; ok {
			continue
		}
		at[k] = len(out)
		out = append(out, Section{Name: l.val, Line: i})
	}
	for i := range d.lines {
		l := &d.lines[i]
		if l.kind != kindKey {
			continue
		}
		if idx, ok := at[strings.ToLower(strings.TrimSpace(l.group))]; ok {
			out[idx].Keys = append(out[idx].Keys, l.key)
		}
	}
	return out
}

// Groups is the plan §5.4 spelling of the section names.
func (d *Doc) Groups() []string {
	var out []string
	for _, s := range d.Sections() {
		out = append(out, s.Name)
	}
	return out
}

// Set writes section/typ = value.
//
// An existing line is replaced in place: the surrounding lines, their spacing,
// their comments and their casing are untouched (F12, D6). A missing line is
// appended at the end of its section; a missing section is created at the end
// of the file after one blank line (F12).
func (d *Doc) Set(section, typ, value string) {
	if i := d.find(section, typ); i >= 0 {
		d.replace(i, value)
		return
	}
	d.insert(section, typ, value)
}

// replace rewrites exactly one key line, in place, keeping the line ending and
// touching no other line.
func (d *Doc) replace(i int, value string) {
	raw := normKey(d.lines[i].key) + "=" + value
	if strings.HasSuffix(d.lines[i].raw, "\r") {
		raw += "\r"
	}
	if raw == d.lines[i].raw && value == d.lines[i].val {
		return
	}
	d.lines[i].raw = raw
	d.lines[i].val = value
	d.dirty = true
}

// insert appends a new key, creating the section when needed.
func (d *Doc) insert(section, typ, value string) {
	kl := line{raw: d.newLine(typ, value), kind: kindKey, key: normKey(typ), val: value}
	if at, ok := d.insertPoint(section); ok {
		kl.group = d.sectionName(section)
		d.insertAt(at, kl)
		d.dirty = true
		return
	}

	// New section at the end of the file, after one blank line — but never a
	// leading blank line in an empty document and never a doubled one. (This
	// is the one place we are tidier than xdg-mime, which prints a blank line
	// even into a 0-byte file.)
	if len(d.lines) > 0 && d.lines[len(d.lines)-1].kind != kindBlank {
		d.lines = append(d.lines, d.blank())
	}
	hl := line{raw: d.newHeader(section), kind: kindSection, val: section, group: section}
	kl.group = section
	d.lines = append(d.lines, hl, kl)
	d.dirty = true
}

// insertAt puts l at index i and shifts the rest of the document down.
func (d *Doc) insertAt(i int, l line) {
	d.lines = append(d.lines, line{})
	copy(d.lines[i+1:], d.lines[i:])
	d.lines[i] = l
}

// blank is an empty line in this file's line-ending style.
func (d *Doc) blank() line {
	return line{raw: d.finish(""), kind: kindBlank}
}

// sectionName returns the header spelling of section as the file writes it, so
// a section named "[default applications]" is not re-cased by our insert.
func (d *Doc) sectionName(section string) string {
	for i := range d.lines {
		l := &d.lines[i]
		if l.kind == kindSection && sameSection(l.val, section) {
			return l.val
		}
	}
	return section
}

// AddToList puts id at the FRONT of the ";"-list at section/typ (F24: GLib's
// own setter adds the app to [Added Associations] when it becomes the default;
// most-recent-first is how the Open With menu then reads) and reports whether
// the document changed.
//
// Duplicates are removed, the terminator of the line is kept exactly as it was
// — a line that had none does not get one — and a trailing fragment that is not
// an id (the inline comment of F23) survives verbatim instead of becoming a
// bogus association.
func (d *Doc) AddToList(section, typ, id string) bool {
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	before := string(d.Encode())

	i := d.find(section, typ)
	if i < 0 {
		// A line we create ourselves gets the canonical terminator (F3).
		d.insert(section, typ, id+terminatorFor(section))
		return string(d.Encode()) != before
	}

	ids, _, tail := splitList(d.lines[i].val)
	list := make([]string, 0, len(ids)+1)
	list = append(list, id)
	for _, s := range ids {
		if s != id {
			list = append(list, s)
		}
	}
	d.replace(i, strings.Join(list, ";")+tail)
	return string(d.Encode()) != before
}

// terminatorFor is the trailing ";" a freshly created list line needs:
// [Added Associations] holds lists, [Default Applications] does not (F3).
func terminatorFor(section string) string {
	if sameSection(section, SectionAdded) {
		return ";"
	}
	return ""
}

// splitList cuts a raw value into its ids, whether it is ";"-terminated, and
// the text that follows the last id (terminator and inline comment included),
// which a rewrite must put back verbatim.
//
// Fragments that cannot be a desktop id are dropped from ids and stay in the
// tail — that is exactly the Mimic bug of F23, where "gwenview.desktop ;
// comment" became a second association.
func splitList(raw string) (ids []string, term bool, tail string) {
	seen := map[string]bool{}
	off, after := 0, -1 // after = byte offset just past the last accepted id
	for {
		end, more := len(raw), false
		if i := strings.IndexByte(raw[off:], ';'); i >= 0 {
			end, more = off+i, true
		}
		f := strings.TrimSpace(raw[off:end])
		if f != "" && looksLikeID(f) && !seen[f] {
			seen[f] = true
			ids = append(ids, f)
			after = off + strings.Index(raw[off:end], f) + len(f)
		}
		if !more {
			break
		}
		off = end + 1
	}
	switch {
	case after >= 0:
		tail = raw[after:]
	case len(ids) == 0:
		// Nothing in this value was a list member. A rewrite replaces it; the
		// junk was never going to resolve to an application anyway.
		tail = ""
	}
	term = strings.HasPrefix(strings.TrimLeft(tail, " \t"), ";")
	return ids, term, tail
}

// looksLikeID accepts what a desktop id (or a list element) can be: no blanks,
// no comment or list punctuation, and a dot.
//
// This is the READ side, and it is deliberately looser than the writing rule
// desktop.IsID: it only has to recognise a token already sitting in a registry
// as "not punctuation, not a comment", so that splitList can keep the rest of
// the line byte-exact (F23: "gwenview.desktop ; comment" must not become a
// second association). It never decides what zen-def will write — an
// existing value it accepts is edited as text, and every id zen-def produces
// goes through desktop.IsID, which is strict (letters, digits, . - _ and the
// .desktop suffix). Making this one strict would drop hand-written registry
// values the user still has to see.
func looksLikeID(s string) bool {
	if s == "" || !strings.Contains(s, ".") {
		return false
	}
	return !strings.ContainsAny(s, " \t;=#[]")
}

// Delete removes the line for section/typ and reports whether one was there.
// Deleting the last key of a section removes the LINE (F23: a competitor made
// this a silent no-op); the now-empty section header stays, because removing it
// would churn a part of the file the user did not ask about.
func (d *Doc) Delete(section, typ string) bool {
	i := d.find(section, typ)
	if i < 0 {
		return false
	}
	d.lines = append(d.lines[:i], d.lines[i+1:]...)
	d.dirty = true
	return true
}

// SetLoose replaces key wherever it lives, or appends it at the end of the
// document without creating a section. It is the shape helpers.rc and the other
// ungrouped key=value files need (xdg-settings greps "^WebBrowser=", it does
// not know about groups) and the reason there is no second INI writer anywhere.
func (d *Doc) SetLoose(key, value string) {
	k := strings.TrimSpace(key)
	for i := range d.lines {
		l := &d.lines[i]
		if l.kind != kindKey || l.key != k {
			continue
		}
		// The key keeps the caller's spelling: a loose key is not a MIME type,
		// so there is nothing to normalise.
		if raw := d.finish(k + "=" + value); raw != l.raw || l.val != value {
			l.raw, l.val = raw, value
			d.dirty = true
		}
		return
	}
	kl := line{raw: d.finish(k + "=" + value), kind: kindKey, key: k, val: value}
	if n := len(d.lines); n > 0 {
		kl.group = d.lines[n-1].group
	}
	d.lines = append(d.lines, kl)
	d.dirty = true
}

// clone returns a modifiable copy that shares no state with d.
func (d *Doc) clone() *Doc {
	c := *d
	c.lines = append([]line(nil), d.lines...)
	return &c
}
