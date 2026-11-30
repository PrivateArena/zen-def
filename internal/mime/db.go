package mime

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"zen-def/internal/xdg"
)

// Type is a MIME type in the spelling it was met in. Two Types are the same
// type only after Normalize (F23: another tool wrote "text/HTML" next to
// "text/html"; they are one row in the UI and one key in the registry).
type Type string

// String implements fmt.Stringer.
func (t Type) String() string { return string(t) }

// Normalize is the comparison form of a type: trimmed and lower-cased. It is
// the ONLY form anything may compare or write. Package-level because it needs
// no database; (DB).Normalize exists so callers holding a DB can spell it the
// way plan §5.2 declares it.
func Normalize(t Type) Type {
	return Type(strings.ToLower(strings.TrimSpace(string(t))))
}

// By says how an answer was produced, which is what the UI prints as "found
// by: …" (plan §5.2: display always says how the type was found).
type By uint8

const (
	// ByUnknown is the zero value: nothing answered.
	ByUnknown By = iota
	// ByGlob is a case-insensitive wildcard rule ("*.html").
	ByGlob
	// ByGlobCS is a ":cs" case-sensitive rule ("*.C:cs", F6).
	ByGlobCS
	// ByLiteral is a rule with no wildcards at all ("meson.build", "core").
	ByLiteral
	// ByPattern is a rule using ? or a character class ("*.so.[0-9]*").
	ByPattern
	// ByAlias is a resolved alias (image/vnd.mozilla.apng -> image/apng).
	ByAlias
	// ByContent is a sniffed answer (phase 3, sniff.go).
	ByContent
	// ByExtensionless is a name with no dot that matched anyway ("README").
	ByExtensionless
)

// String implements fmt.Stringer for badges and test output.
func (b By) String() string {
	switch b {
	case ByGlob:
		return "glob"
	case ByGlobCS:
		return "glob (case-sensitive)"
	case ByLiteral:
		return "literal name"
	case ByPattern:
		return "pattern"
	case ByAlias:
		return "alias"
	case ByContent:
		return "content"
	case ByExtensionless:
		return "extension-less name"
	}
	return "unknown"
}

// Status is how well the system database knows a type. Every value, including
// UnknownToSystem, still means "listable and writable": a type is never
// validated away (plan §5.2, the lesson selectdefaultapplication learned by
// throwing away every x-scheme-handler it met).
type Status uint8

const (
	// UnknownToSystem: syntactically fine, absent from every source. Kept
	// because the user or an app named it.
	UnknownToSystem Status = iota
	// Known: shared-mime-info lists it in types or points a glob at it.
	Known
	// Alias: an old spelling of a Known type (aliases file).
	Alias
	// SchemeOnly: an x-scheme-handler/* from builtinSchemes. F9: these appear
	// in no shared-mime-info file on this box while a dozen installed
	// .desktop files declare them.
	SchemeOnly
	// FromRegistryOnly: met only as a key of a mimeapps.list layer (F23: a key
	// that exists only in [Default Applications] must stay fixable).
	FromRegistryOnly
	// FromAppsOnly: met only in some .desktop MimeType=.
	FromAppsOnly
)

// String implements fmt.Stringer.
func (s Status) String() string {
	switch s {
	case Known:
		return "known"
	case Alias:
		return "alias"
	case SchemeOnly:
		return "scheme-only"
	case FromRegistryOnly:
		return "registry-only"
	case FromAppsOnly:
		return "apps-only"
	}
	return "unknown-to-system"
}

// Entry is one row of the type list. Type is the normalised form (compare and
// write with it); Display keeps the first spelling we met, which is what the
// UI shows so the user recognises their own typing (F23).
type Entry struct {
	Type     Type
	Display  Type
	Status   Status
	Nickname string
}

// Extra is what the caller seeds the universe with, because internal/mime may
// not import internal/mimeapps or internal/desktop (import cycle, plan §4).
// The UI loads the registry layers and the .desktop catalog first and hands
// their type names down before asking for the list.
type Extra struct {
	// RegistryKeys is every key of every registry layer, from both sections.
	RegistryKeys []Type
	// AppTypes is every type named by a .desktop MimeType=.
	AppTypes []Type
	// RoleSchemes is every x-scheme-handler type the caller's role table
	// bundles. It is seeded like builtinSchemes (srcScheme): the shipped and
	// settings-defined roles are the SOURCE for those rows, so a bundled
	// scheme handler is never "not in the system database".
	RoleSchemes []Type
	// UserSchemes is every scheme the settings file's `extra_schemes` list
	// named, normalised to its x-scheme-handler/ spelling by internal/ui (the
	// caller that read the file). It gets its OWN source bit, not srcScheme:
	// a scheme the user seeded must never be reported as one a role bundled,
	// the same provenance rule the layer kinds follow everywhere else.
	UserSchemes []Type
}

// Report is what Load found on the way: never fatal, always printable
// (plan §5.2: "never fatal: Report tells which files were missing").
type Report struct {
	// Missing lists the directories and files a working shared-mime-info
	// database would have and this one did not, in the order they were asked
	// for. Paths are Root-prefixed, ready to print.
	Missing []string
	// Sources lists the files that were really parsed, in precedence order.
	Sources []string
	// Skipped counts lines that were too short, malformed or unreadable.
	Skipped int
	// BadLines is a bounded sample of Skipped: "file:line: text".
	BadLines []string
	// UsedLegacyGlobs says globs2 was absent and the legacy "type:glob" file
	// answered instead: no weights, and no :cs case flags (F6).
	UsedLegacyGlobs bool
	// Notes carries the banner lines of the portability ladder.
	Notes []string
	// Types and Globs are the size of the loaded universe and rule set.
	Types int
	Globs int
}

// maxBadLines bounds Report.BadLines so a corrupt file cannot grow it forever.
const maxBadLines = 12

// SchemePrefix is the type prefix GLib uses for URL scheme handlers.
const SchemePrefix = "x-scheme-handler/"

// builtinSchemes are the scheme handlers the universe always contains. F9:
// "grep -c x-scheme-handler /usr/share/mime/types" is 0 on this box and the
// count in packages/freedesktop.org.xml is 0 as well, while 12 installed
// .desktop files declare them. Without this list the web browser — the
// headline case T1 — has no row to click.
//
// The set is the handlers real desktop entries register today (browsers, mail,
// calendar, chat, editors) rather than the longer speculative list of plan
// §5.2; adding one is a one-line change here.
var builtinSchemes = []Type{
	SchemePrefix + "http",
	SchemePrefix + "https",
	SchemePrefix + "ftp",
	SchemePrefix + "irc",
	SchemePrefix + "magnet",
	SchemePrefix + "mailto",
	SchemePrefix + "webcal",
	SchemePrefix + "whatsapp",
	SchemePrefix + "slack",
	SchemePrefix + "discord",
	SchemePrefix + "signal",
	SchemePrefix + "telegram",
	SchemePrefix + "matrix",
	SchemePrefix + "thunderbird",
	SchemePrefix + "vscode",
	SchemePrefix + "code",
	SchemePrefix + "reserved",
	// Plan §5.2 phase-3 extension: tel/sms/call/geo are the dialer/map
	// handlers real entries declare, and trash is F29's witness —
	// x-scheme-handler/trash is a key of this box's real mimeapps.list that
	// shared-mime-info has never heard of, so it needs a row and a label.
	SchemePrefix + "tel",
	SchemePrefix + "sms",
	SchemePrefix + "call",
	SchemePrefix + "geo",
	SchemePrefix + "trash",
}

// schemeNicknames overrides the mechanical "<scheme> link" label: mailto is an
// address, not a link you click.
var schemeNicknames = map[string]string{
	"mailto": "mailto",
}

// Load builds the database over the environment's mime directories and seeds
// the universe with what the caller already knows. It never fails: a machine
// with no shared-mime-info at all still gets the built-in schemes plus
// everything the registry and the .desktop files name.
func Load(e xdg.Env, x Extra) (*DB, Report) {
	return loadDirs(e.MimeDirs(), x)
}

// LoadStd is Load with nothing to seed, for callers that have no registry or
// catalog yet (plan §5.2).
func LoadStd(e xdg.Env) (*DB, Report) { return Load(e, Extra{}) }

// entrySource is a bit set of the places a type name came from.
type entrySource uint8

const (
	srcTypes      entrySource = 1 << iota // listed in the types file
	srcGlobs                              // a glob points at it
	srcScheme                             // builtinSchemes
	srcRegistry                           // Extra.RegistryKeys
	srcApps                               // Extra.AppTypes
	srcSeed                               // builtinExts fallback table
	srcUserScheme                         // Extra.UserSchemes (`extra_schemes`)
)

type entry struct {
	display Type // first-seen spelling (F23)
	src     entrySource
	nick    string // extension-first label; "" means "no extension"
}

// DB is the loaded type database. Everything computable without re-reading
// disk is computed once in loadDirs. The only state that changes afterwards is
// the description table, the nickname-derived search index and the set of
// package files already streamed, all guarded by mu (plan §5.2: descriptions
// land later, from a goroutine).
type DB struct {
	dirs []string // Root-prefixed mime directories, user first

	entries map[Type]*entry
	rules   []globRule        // glob rules, in file order (line number ties)
	exts    map[Type][]string // best-first, lower-cased, no dot
	parents map[Type][]Type   // child -> parents (subclasses inverted)
	aliasOf map[Type]Type     // old -> new
	aliases map[Type][]Type   // new -> olds

	all []Entry // the universe, sorted by normalised type

	mu    sync.RWMutex
	descs map[Type]string
	done  map[string]bool // package files already streamed
	ix    *searchIndex
}

// newDB allocates an empty database over dirs.
func newDB(dirs []string) *DB {
	return &DB{
		dirs:    dirs,
		entries: map[Type]*entry{},
		exts:    map[Type][]string{},
		parents: map[Type][]Type{},
		aliasOf: map[Type]Type{},
		aliases: map[Type][]Type{},
		descs:   map[Type]string{},
		done:    map[string]bool{},
	}
}

// loadDirs is the single implementation behind Load and behind the tests: it
// takes the mime directories directly so a test can point at a fixture
// without inventing an xdg.Env for every case. dirs are read in order and the
// FIRST reader wins every tie — the user directory beating the system one is
// exactly what MimeDirs' order means (plan §4).
func loadDirs(dirs []string, x Extra) (*DB, Report) {
	var rep Report
	d := newDB(dirs)

	for _, dir := range dirs {
		if !isDir(dir) {
			rep.Missing = append(rep.Missing, dir)
			continue
		}
		d.readTypes(dir, &rep)
		switch {
		case d.readGlobFile(dir, "globs2", false, &rep):
		case d.readGlobFile(dir, "globs", true, &rep):
			rep.UsedLegacyGlobs = true
			rep.Notes = append(rep.Notes,
				"no globs2: the legacy globs file has no weights and no case flags")
		}
		d.readPairs(dir, "aliases", &rep)
		d.readPairs(dir, "subclasses", &rep)
		if !isDir(filepath.Join(dir, "packages")) {
			rep.Missing = append(rep.Missing, filepath.Join(dir, "packages"))
		}
	}

	// Portability ladder (plan §5.2): globs2 -> globs -> builtinExts ->
	// sniff-only. Only a machine with no glob file at all reaches the table.
	if len(d.rules) == 0 {
		d.useBuiltinExts(&rep)
	}

	for _, s := range builtinSchemes {
		d.add(s, srcScheme)
	}
	// The role table's own scheme handlers join the built-in list (the roles
	// are the source: whatever a shipped or settings-defined row bundles must
	// have a row of its own, F9).
	for _, t := range x.RoleSchemes {
		if !d.add(Normalize(t), srcScheme) {
			badSeed(&rep, "role scheme type", t)
		}
	}
	// The settings file's own schemes join the same way, under their own bit:
	// a row the user asked for is not a row a role promised, and the note that
	// says which of the two named a type has to be able to tell them apart.
	for _, t := range x.UserSchemes {
		if !d.add(Normalize(t), srcUserScheme) {
			badSeed(&rep, "extra scheme", t)
			rep.Notes = append(rep.Notes, "extra_schemes: "+string(t)+" is not a type name, so it has no row")
		}
	}
	for _, t := range x.RegistryKeys {
		n := Normalize(t)
		if !d.add(n, srcRegistry) {
			badSeed(&rep, "registry key", t)
		}
	}
	for _, t := range x.AppTypes {
		n := Normalize(t)
		if !d.add(n, srcApps) {
			badSeed(&rep, "MimeType entry", t)
		}
	}

	d.finish(&rep)
	return d, rep
}

// add registers a type name, keeping the first-seen spelling, and reports
// whether the name is a type at all. Garbage is dropped here, never in the UI:
// a syntactically valid but unknown type always gets its row (plan §5.2 "never
// validate a type away").
func (d *DB) add(t Type, src entrySource) bool {
	n, display := seedName(t)
	if !validType(n) {
		return false
	}
	if e, ok := d.entries[n]; ok {
		e.src |= src
		return true
	}
	d.entries[n] = &entry{display: display, src: src}
	return true
}

// seedName normalises a caller-supplied or file-supplied type name. Beyond
// Normalize it drops the "MimeType=text/html;x-scheme-handler/http;" list
// terminator: a trailing ';' is desktop-file syntax, not part of the type
// (F3), and rejecting "text/html;" to its face is how a type gets validated
// away. The display spelling loses the terminator too, so the row shows what
// the user recognises without a stray semicolon.
func seedName(t Type) (norm Type, display Type) {
	s := strings.TrimSpace(string(t))
	for strings.HasSuffix(s, ";") {
		s = strings.TrimSpace(strings.TrimSuffix(s, ";"))
	}
	return Normalize(Type(s)), Type(s)
}

// finish derives the extension lists, the nicknames, the sorted universe and
// the search index. Called once, from loadDirs.
func (d *DB) finish(rep *Report) {
	// Extensions come from the rules: only a plain "*.ext" pattern is an
	// extension. "meson.build", "*~" and "*.so.[0-9]*" are names or patterns.
	type extRef struct {
		ext    string
		weight int
		shared bool // used by more than one type
		named  bool // the subtype ends with it
	}
	weight := map[Type]map[string]int{}
	users := map[string]int{}
	for _, r := range d.rules {
		ext, ok := extensionOf(r.pattern)
		if !ok {
			continue
		}
		if weight[r.typ] == nil {
			weight[r.typ] = map[string]int{}
		}
		if w, seen := weight[r.typ][ext]; !seen || r.weight > w {
			weight[r.typ][ext] = r.weight
		}
	}
	for t, m := range weight {
		for e := range m {
			users[e]++
		}
		_ = t
	}
	for t, m := range weight {
		refs := make([]extRef, 0, len(m))
		subtype := string(t)
		if i := strings.IndexByte(subtype, '/'); i >= 0 {
			subtype = subtype[i+1:]
		}
		for e, w := range m {
			refs = append(refs, extRef{
				ext:    e,
				weight: w,
				shared: users[e] > 1,
				named:  strings.HasSuffix(subtype, e),
			})
		}
		// The nickname wants the extension that NAMES the type: an extension
		// only this type claims, then one the subtype is built on ("html" for
		// text/html, "pcapng" for application/x-pcapng), then the heaviest
		// glob, then the shortest, then alphabetical. The list keeps that
		// order, so ExtensionsOf's first element is the nickname.
		sort.Slice(refs, func(i, j int) bool {
			if refs[i].shared != refs[j].shared {
				return !refs[i].shared
			}
			if refs[i].named != refs[j].named {
				return refs[i].named
			}
			if refs[i].weight != refs[j].weight {
				return refs[i].weight > refs[j].weight
			}
			if len(refs[i].ext) != len(refs[j].ext) {
				return len(refs[i].ext) < len(refs[j].ext)
			}
			return refs[i].ext < refs[j].ext
		})
		list := make([]string, len(refs))
		for i, r := range refs {
			list[i] = r.ext
		}
		d.exts[t] = list
		if len(list) > 0 {
			d.entries[t].nick = list[0]
		}
	}

	d.all = make([]Entry, 0, len(d.entries))
	for t, e := range d.entries {
		if !d.listable(t, e) {
			continue
		}
		d.all = append(d.all, Entry{
			Type:     t,
			Display:  e.display,
			Status:   d.status(t),
			Nickname: d.nicknameLocked(t, e),
		})
	}
	sort.Slice(d.all, func(i, j int) bool { return d.all[i].Type < d.all[j].Type })

	rep.Types = len(d.all)
	rep.Globs = len(d.rules)
	d.ix = d.buildIndex()
}

// listable decides who appears in All().
//
// An alias source ("application/acrobat") is normally NOT a row: the UI would
// show two editable types for one thing, 353 duplicates on this box. It becomes
// a row anyway when something real names it — the types file (image/x-hdr is
// both a type and an alias source on this box), a glob, or a caller seed. The
// last case is F23: a key the user's registry really contains must stay
// listable and fixable even when it is only an old spelling.
func (d *DB) listable(t Type, e *entry) bool {
	if _, isAlias := d.aliasOf[t]; isAlias {
		return e.src&(srcTypes|srcGlobs|srcRegistry|srcApps) != 0
	}
	return e.src != 0
}

// validType is the cheap shape test: "top/sub", no spaces, no colon, at most
// one slash. Deliberately permissive — an odd subtype is still displayable and
// writable, the test only rejects obvious garbage so a malformed line cannot
// invent a row.
func validType(t Type) bool {
	s := string(t)
	if s == "" || strings.ContainsAny(s, " \t:") {
		return false
	}
	i := strings.IndexByte(s, '/')
	if i <= 0 || i == len(s)-1 {
		return false
	}
	return !strings.Contains(s[i+1:], "/")
}

// status computes the Status of a normalised type from its source bits. Order
// matters: an alias wins over "known", and shared-mime-info knowledge wins over
// a seed, because that is the difference between "the system knows this" and
// "somebody typed this".
func (d *DB) status(t Type) Status {
	if _, ok := d.aliasOf[t]; ok {
		return Alias
	}
	e := d.entries[t]
	if e == nil {
		return UnknownToSystem
	}
	switch {
	case e.src&(srcTypes|srcGlobs|srcSeed) != 0:
		return Known
	case e.src&(srcScheme|srcUserScheme) != 0:
		// A scheme the settings file named reads as the scheme handler it is,
		// not as a type shared-mime-info has heard of: the STATUS is the honest
		// answer either way, and the source bit is what tells the two apart.
		return SchemeOnly
	case e.src&srcRegistry != 0:
		return FromRegistryOnly
	case e.src&srcApps != 0:
		return FromAppsOnly
	}
	return UnknownToSystem
}

// ---------------------------------------------------------------- lookups ---

// Normalize is the package Normalize reachable from a DB (plan §5.2 shape).
func (d *DB) Normalize(t Type) Type { return Normalize(t) }

// Known reports whether shared-mime-info (or the built-in fallback table)
// really knows the type, resolving one alias hop first. SchemeOnly,
// FromRegistryOnly and FromAppsOnly types are NOT Known: that is the whole
// point of F9.
func (d *DB) Known(t Type) bool {
	n := d.resolve(Normalize(t))
	e := d.entries[n]
	return e != nil && e.src&(srcTypes|srcGlobs|srcSeed) != 0
}

// Status reports how well the system knows t. An unknown type answers
// UnknownToSystem, never an error: it stays listable and writable.
func (d *DB) Status(t Type) Status {
	n := Normalize(t)
	if _, ok := d.entries[n]; !ok {
		if _, isAlias := d.aliasOf[n]; isAlias {
			return Alias
		}
		return UnknownToSystem
	}
	return d.status(n)
}

// resolve maps an alias to its target; anything else comes back unchanged.
// Phase 3 (lookup.go) uses this to report ByAlias.
func (d *DB) resolve(t Type) Type {
	if new, ok := d.aliasOf[t]; ok {
		return new
	}
	return t
}

// Canonical is resolve taken to the end of the chain: the spelling this
// machine's database treats as current (text/xml -> application/xml), so a
// role key, a plan and a consumer's question all name one type. The walk is
// capped and cycle-safe: a hand-edited aliases file can loop (a -> b -> a),
// and the last name reached before the repeat wins. A nil DB only normalises,
// so the result is always Normalize-consistent.
func (d *DB) Canonical(t Type) Type {
	n := Normalize(t)
	if d == nil {
		return n
	}
	seen := map[Type]bool{n: true}
	for hops := 0; hops < 8; hops++ {
		next, ok := d.aliasOf[n]
		if !ok {
			return n
		}
		if seen[next] {
			return n // cycle: answer with the last valid name, never spin
		}
		seen[next] = true
		n = next
	}
	return n
}

// ExtensionsOf lists the file extensions of a type, lower-cased, without the
// dot, most representative first (see finish). An alias resolves to its target.
// Scheme handlers have no extension and answer nil.
func (d *DB) ExtensionsOf(t Type) []string {
	n := d.resolve(Normalize(t))
	list := d.exts[n]
	if len(list) == 0 {
		return nil
	}
	out := make([]string, len(list))
	copy(out, list)
	return out
}

// AliasesOf lists the old spellings that resolve to t (the reverse of the
// aliases file). It resolves t through one alias hop first, so
// AliasesOf("image/apng") and AliasesOf("image/vnd.mozilla.apng") agree.
func (d *DB) AliasesOf(t Type) []Type {
	n := d.resolve(Normalize(t))
	list := d.aliases[n]
	if len(list) == 0 {
		return nil
	}
	out := make([]Type, len(list))
	copy(out, list)
	return out
}

// Ancestry returns the super-types of t, nearest first, following the inverted
// subclasses file. Multi-parent, cycle-safe (visited set), and it stops at
// ancestryMaxDepth so a hostile database cannot spin forever. t itself is
// never in the result.
func (d *DB) Ancestry(t Type) []Type {
	const ancestryMaxDepth = 12
	start := d.resolve(Normalize(t))
	seen := map[Type]bool{start: true}
	var out []Type
	front := []Type{start}
	for depth := 0; depth < ancestryMaxDepth && len(front) > 0; depth++ {
		var next []Type
		for _, cur := range front {
			parents := append([]Type(nil), d.parents[cur]...)
			sort.Slice(parents, func(i, j int) bool { return parents[i] < parents[j] })
			for _, p := range parents {
				if seen[p] {
					continue
				}
				seen[p] = true
				out = append(out, p)
				next = append(next, p)
			}
		}
		front = next
	}
	return out
}

// Nickname is the short label of the type list: the extension when there is one
// ("pdf", "html"), a scheme label for handlers ("https link", "mailto"), then
// the description, then the subtype. It never returns "". An alias gets the
// label of the type it stands for.
func (d *DB) Nickname(t Type) string {
	n := d.resolve(Normalize(t))
	if e := d.entries[n]; e != nil {
		return d.nicknameOf(n, e)
	}
	if s := d.descOf(n); s != "" {
		return s
	}
	return fallbackNick(n)
}

// nicknameOf reads the description table through the lock; nicknameLocked is
// the same computation for a caller that already holds it (finish, LoadDescriptions).
func (d *DB) nicknameOf(n Type, e *entry) string {
	return d.nicknameWith(n, e, d.descOf(n))
}

func (d *DB) nicknameLocked(n Type, e *entry) string {
	return d.nicknameWith(n, e, d.descs[n])
}

// nicknameWith is the label rule: extension, then scheme label, then comment,
// then subtype. Never "".
func (d *DB) nicknameWith(n Type, e *entry, desc string) string {
	if e.nick != "" {
		return e.nick
	}
	if strings.HasPrefix(string(n), SchemePrefix) {
		return schemeNick(strings.TrimPrefix(string(n), SchemePrefix))
	}
	if desc != "" {
		return desc
	}
	return fallbackNick(n)
}

func fallbackNick(n Type) string {
	s := string(n)
	if i := strings.IndexByte(s, '/'); i >= 0 && i+1 < len(s) {
		return s[i+1:]
	}
	if s == "" {
		return "(unknown)"
	}
	return s
}

// schemeNick is the label of one scheme: "https" -> "https link", with the
// small exception table schemeNicknames.
func schemeNick(s string) string {
	if l, ok := schemeNicknames[s]; ok {
		return l
	}
	return s + " link"
}

// All returns the universe: every type in the parsed database plus every
// built-in scheme plus everything the caller seeded through Extra, minus the
// alias sources (listable says why). Sorted by normalised type; the caller
// gets a copy it may keep.
func (d *DB) All() []Entry {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]Entry, len(d.all))
	copy(out, d.all)
	return out
}

// ------------------------------------------------------------ descriptions ---

// Description returns the human comment of a type from the packages XML, or ""
// while LoadDescriptions has not landed (plan §5.2).
func (d *DB) Description(t Type) string { return d.descOf(Normalize(t)) }

func (d *DB) descOf(n Type) string {
	n = d.resolve(n)
	d.mu.RLock()
	s := d.descs[n]
	d.mu.RUnlock()
	return s
}

// LoadDescriptions streams the <comment> of every type out of
// <mime-dir>/packages/*.xml.
//
// It is separate from Load because the plan calls it from a goroutine while the
// UI already shows the list. No lock is held during file IO: files are parsed
// into a local map and one short write lock merges it. The first comment wins,
// so the user directory (first in dirs) overrides the system one, and a second
// call re-reads only package files it has not seen. A missing packages/
// directory is not an error — a database without descriptions is a perfectly
// normal machine.
func (d *DB) LoadDescriptions() error {
	seen := d.doneFiles()
	var todo []string
	for _, dir := range d.dirs {
		names, err := packageFiles(filepath.Join(dir, "packages"))
		if err != nil {
			continue // no packages directory here: not fatal, ever
		}
		for _, n := range names {
			if p := filepath.Join(dir, "packages", n); !seen[p] {
				todo = append(todo, p)
			}
		}
	}

	var firstErr error
	got := map[Type]string{}
	for _, p := range todo {
		if err := streamPackage(p, got); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	d.mu.Lock()
	for t, s := range got {
		if _, ok := d.descs[t]; !ok {
			d.descs[t] = s
		}
	}
	for _, p := range todo {
		d.done[p] = true
	}
	// The description is the label of every type that has no extension, so the
	// row list and the index are rebuilt from the merged table: All(), Search()
	// and Nickname() must never disagree.
	if len(todo) > 0 {
		for i := range d.all {
			if en := d.entries[d.all[i].Type]; en != nil && en.nick == "" {
				d.all[i].Nickname = d.nicknameLocked(d.all[i].Type, en)
			}
		}
		d.ix = d.buildIndex()
	}
	d.mu.Unlock()
	return firstErr
}

func (d *DB) doneFiles() map[string]bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make(map[string]bool, len(d.done))
	for k := range d.done {
		out[k] = true
	}
	return out
}

// packageFiles lists *.xml of a packages directory, sorted so the parse order —
// and therefore the first-comment-wins result — is reproducible.
func packageFiles(dir string) ([]string, error) {
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, de := range des {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".xml") {
			continue
		}
		out = append(out, de.Name())
	}
	sort.Strings(out)
	return out, nil
}

// streamPackage pulls the un-language-tagged <comment> of every <mime-type> out
// of one shared-mime-info package file, token by token: the real
// freedesktop.org.xml is 3.4 MB and most of it is translations.
//
// <alias> and <glob> are ignored on purpose: the flat aliases and globs2 files
// are the authority for those, and reading them here too would create a second
// source of truth for one fact.
func streamPackage(path string, out map[Type]string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	dec := xml.NewDecoder(bufio.NewReader(f))
	var cur Type
	taken := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "mime-type":
			cur, taken = "", false
			for _, a := range se.Attr {
				if a.Name.Local == "type" {
					cur = Normalize(Type(a.Value))
				}
			}
		case "comment":
			lang := ""
			for _, a := range se.Attr {
				if a.Name.Local == "lang" {
					lang = a.Value
				}
			}
			if taken || cur == "" || lang != "" {
				dec.Skip()
				continue
			}
			var s string
			if err := dec.DecodeElement(&s, &se); err != nil {
				continue
			}
			if s = strings.TrimSpace(s); s != "" {
				if _, ok := out[cur]; !ok {
					out[cur] = s
				}
				taken = true
			}
		default:
			// alias, glob, sub-class-of, icon, …: not our business here.
		}
	}
}

// ------------------------------------------------------------------ search ---

// Search tiers, best first. tierNone means "does not match".
const (
	tierExact = iota
	tierTypePrefix
	tierSegmentStart
	tierTokenPrefix
	tierSegmentSub
	tierWordPrefix
	tierSubstring
	tierNone
)

// word is one searchable word of a row plus the tier a prefix hit on it earns.
// Equality always means tierExact: a whole word ("conf" in text/x-conf, "c" in
// text/x-c) is what the user typed, and nothing beats it.
type word struct {
	s    string
	tier int
}

// searchable is one universe row flattened for ranking: every string that takes
// part in a search is lower-cased and split once, at build time, so a query is
// byte comparisons with no allocation, no splitting and no filesystem access.
type searchable struct {
	typ     Type // normalised type
	display Type
	nick    string // nickname as displayed
	name    string // normalised type, lower-cased (== typ.String())
	desc    string // lower-cased description, "" until loaded
	words   []word
	status  Status
}

// searchIndex is the immutable snapshot Search reads. Rows stay in universe
// order; n1/n2/n3 is an inverted index over the 1-, 2- and 3-byte windows at
// every position of every searchable string. A query of length n uses the
// n-byte index, so the candidate list is a superset of the true matches —
// never a subset — and is usually a few dozen rows out of 1122. A query longer
// than 3 bytes uses the 3-byte index on its first three bytes; a 1-byte query
// has no useful filter and scans the rows.
type searchIndex struct {
	rows []searchable
	n1   map[uint32][]int32
	n2   map[uint32][]int32
	n3   map[uint32][]int32
}

// buildIndex snapshots the current description table. Called from Load (no lock
// exists yet) and from LoadDescriptions (write lock held).
func (d *DB) buildIndex() *searchIndex {
	ix := &searchIndex{
		rows: make([]searchable, 0, len(d.all)),
		n1:   make(map[uint32][]int32, 512),
		n2:   make(map[uint32][]int32, 4096),
		n3:   make(map[uint32][]int32, 8192),
	}
	for i := range d.all {
		e := d.all[i]
		r := searchable{
			typ:     e.Type,
			display: e.Display,
			nick:    e.Nickname,
			name:    e.Type.String(),
			status:  e.Status,
		}
		// A type with no extension takes its label from the comment, which may
		// only have arrived now: recompute rather than trust the load-time row.
		if en := d.entries[e.Type]; en != nil && en.nick == "" {
			r.nick = d.nicknameLocked(e.Type, en)
		}
		if desc := d.descs[r.typ]; desc != "" {
			r.desc = strings.ToLower(desc)
		} else if alt := d.descs[d.resolve(r.typ)]; alt != "" {
			r.desc = strings.ToLower(alt)
		}
		exts := d.exts[e.Type]
		r.words = indexWords(string(r.typ), strings.ToLower(r.nick), r.desc, exts)
		ix.rows = append(ix.rows, r)
		ix.add(i, r.name, strings.ToLower(r.nick), r.desc, strings.Join(exts, " "))
	}
	return ix
}

// indexWords flattens everything a row can be found by, with the tier each kind
// of hit deserves: a segment of the type name is a strong hit, a '-'/'.'/'+'
// token of it is an exact word, a description word is weaker, an extension or
// the nickname is as strong as a segment.
func indexWords(name, nick, desc string, exts []string) []word {
	var out []word
	add := func(s string, tier int) {
		if s == "" {
			return
		}
		out = append(out, word{s: s, tier: tier})
	}
	for _, seg := range strings.Split(name, "/") {
		add(seg, tierSegmentStart)
		start := 0
		for i := 0; i <= len(seg); i++ {
			if i < len(seg) && !isTokenSep(seg[i]) {
				continue
			}
			if tok := seg[start:i]; tok != "" && tok != seg {
				add(tok, tierTokenPrefix)
			}
			start = i + 1
		}
	}
	add(nick, tierSegmentStart)
	for _, e := range exts {
		add(e, tierSegmentStart)
	}
	for _, w := range strings.Fields(desc) {
		add(w, tierWordPrefix)
	}
	return out
}

// add indexes every byte position of every haystack string of row i.
func (ix *searchIndex) add(i int, keys ...string) {
	id := int32(i)
	for _, s := range keys {
		for j := 0; j < len(s); j++ {
			ix.push(ix.n1, uint32(s[j]), id)
			if j+1 < len(s) {
				ix.push(ix.n2, uint32(s[j])<<8|uint32(s[j+1]), id)
			}
			if j+2 < len(s) {
				ix.push(ix.n3, uint32(s[j])<<16|uint32(s[j+1])<<8|uint32(s[j+2]), id)
			}
		}
	}
}

// push appends a row id, skipping repeated positions of the same row: the tail
// of the list is the last row added, so the check costs nothing.
func (ix *searchIndex) push(m map[uint32][]int32, k uint32, id int32) {
	l := m[k]
	if len(l) > 0 && l[len(l)-1] == id {
		return
	}
	m[k] = append(l, id)
}

// candidates is the superset of rows that can possibly match q.
func (ix *searchIndex) candidates(q string) []int32 {
	switch {
	case len(q) == 0:
		all := make([]int32, len(ix.rows))
		for i := range ix.rows {
			all[i] = int32(i)
		}
		return all
	case len(q) == 1:
		return nil // no useful filter: rankAllRows scans everything
	case len(q) == 2:
		return ix.n2[uint32(q[0])<<8|uint32(q[1])]
	default:
		return ix.n3[uint32(q[0])<<16|uint32(q[1])<<8|uint32(q[2])]
	}
}

func (ix *searchIndex) len() int { return len(ix.rows) }

// Search ranks the universe against q. Tiers, best first: exact — the whole
// type, one whole word of it ("conf" -> text/x-conf, "c" -> text/x-c), the
// nickname, an extension or the whole description; then type prefix, segment
// start ("text" -> text/plain), token prefix ("c" -> text/x-csrc), segment
// substring ("conf" -> application/x-ns-proxy-autoconfig), description word
// prefix, description substring. Inside a tier the order is (len(type), type),
// which is what puts the whole-word hit text/x-conf above the substring hit for
// "conf" and surfaces text/x-c for "c" instead of burying it.
//
// limit <= 0 means "no cap"; an empty query returns the universe in list
// order. Nothing in here touches the filesystem.
func (d *DB) Search(q string, limit int) []Entry {
	q = strings.ToLower(strings.TrimSpace(q))

	d.mu.RLock()
	ix := d.ix
	d.mu.RUnlock()
	if ix == nil {
		return nil
	}
	if limit <= 0 || limit > ix.len() {
		limit = ix.len()
	}
	if q == "" {
		out := make([]Entry, 0, limit)
		for _, r := range ix.rows[:limit] {
			out = append(out, r.entry())
		}
		return out
	}

	cands := ix.candidates(q)
	if cands == nil {
		// 1-byte query (or a query whose trigram nobody has): everything.
		all := make([]int32, ix.len())
		for i := range all {
			all[i] = int32(i)
		}
		cands = all
	}

	// hit is an id, not a row: copying searchable per hit is a 100-byte memmove
	// and the candidate list can be in the hundreds.
	type hit struct {
		id   int32
		tier uint8
	}
	hits := make([]hit, 0, 64)
	// "seen" is a []bool over row ids: candidate ids ARE row indices, so one
	// byte per row marks the set and the loop allocates nothing per row.
	seen := make([]bool, ix.len())
	for _, id := range cands {
		if seen[id] {
			continue
		}
		seen[id] = true
		if t := rank(q, ix.rows[id]); t != tierNone {
			hits = append(hits, hit{id: id, tier: uint8(t)})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].tier != hits[j].tier {
			return hits[i].tier < hits[j].tier
		}
		a, b := ix.rows[hits[i].id].typ, ix.rows[hits[j].id].typ
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return a < b
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]Entry, 0, len(hits))
	for _, h := range hits {
		out = append(out, ix.rows[h.id].entry())
	}
	return out
}

// rank is the whole per-row cost of a Search: precomputed word comparisons and,
// only when they did not already place the row, a couple of Contains calls.
func rank(q string, r searchable) int {
	best := tierNone
	for i := range r.words {
		w := r.words[i]
		if w.s == q {
			return tierExact
		}
		if len(q) <= len(w.s) && strings.HasPrefix(w.s, q) && w.tier < best {
			best = w.tier
		}
	}
	// The name prefix is the one tier the word list cannot express on its own:
	// "x-co" is a prefix of the whole name but of no single word.
	if strings.HasPrefix(r.name, q) && tierTypePrefix < best {
		best = tierTypePrefix
	}
	if best > tierSegmentSub && strings.Contains(r.name, q) {
		best = tierSegmentSub
	}
	if best > tierSubstring {
		if strings.Contains(r.nick, q) || strings.Contains(r.desc, q) {
			best = tierSubstring
		}
	}
	return best
}

func isTokenSep(c byte) bool { return c == '-' || c == '.' || c == '+' }

func (s searchable) entry() Entry {
	return Entry{Type: s.typ, Display: s.display, Status: s.status, Nickname: s.nick}
}

// ------------------------------------------------------------- flat files ---

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// eachLine reads a flat shared-mime-info file, skipping "#" comments, blank
// lines and CR. It reports whether the file existed and yielded anything,
// which is how loadDirs walks the portability ladder; a missing file is not an
// error at this level.
func eachLine(path string, fn func(line string, no int)) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	used := false
	no := 0
	for sc.Scan() {
		no++
		line := strings.TrimSuffix(sc.Text(), "\r")
		if trimmed := strings.TrimSpace(line); trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			used = true
			fn(trimmed, no)
		}
	}
	return used, sc.Err()
}

// bad records one skipped line, bounded.
func bad(rep *Report, path string, no int, line string) {
	rep.Skipped++
	if len(rep.BadLines) < maxBadLines {
		rep.BadLines = append(rep.BadLines, fmt.Sprintf("%s:%d: %s", filepath.Base(path), no, line))
	}
}

func (d *DB) readTypes(dir string, rep *Report) {
	path := filepath.Join(dir, "types")
	used, err := eachLine(path, func(line string, no int) {
		if !validType(Normalize(Type(line))) {
			bad(rep, path, no, line)
			return
		}
		d.add(Type(line), srcTypes)
	})
	if err != nil || !used {
		rep.Missing = append(rep.Missing, path)
		return
	}
	rep.Sources = append(rep.Sources, path)
}

// readPairs reads the two flat space-separated files, aliases ("old new") and
// subclasses ("child parent"), which share a shape but mean different things.
func (d *DB) readPairs(dir, name string, rep *Report) {
	path := filepath.Join(dir, name)
	used, err := eachLine(path, func(line string, no int) {
		a, b, ok := strings.Cut(line, " ")
		b = strings.TrimSpace(b)
		if !ok || a == "" || b == "" {
			bad(rep, path, no, line)
			return
		}
		x, y := Normalize(Type(a)), Normalize(Type(b))
		if !validType(x) || !validType(y) {
			bad(rep, path, no, line)
			return
		}
		if name == "aliases" {
			d.aliasOf[x] = y
			d.aliases[y] = append(d.aliases[y], x)
			return
		}
		if !d.parentsHas(x, y) {
			d.parents[x] = append(d.parents[x], y)
		}
	})
	if err != nil || !used {
		rep.Missing = append(rep.Missing, path)
		return
	}
	rep.Sources = append(rep.Sources, path)
}

func (d *DB) parentsHas(child, parent Type) bool {
	for _, p := range d.parents[child] {
		if p == parent {
			return true
		}
	}
	return false
}

// readGlobFile parses globs2 ("weight:type:glob[:cs]") or the legacy globs
// ("type:glob") and reports whether the file answered anything, which is how
// loadDirs walks the portability ladder. The first reader wins: a rule from the
// user directory is ranked ahead of an equal system rule because the global line
// counter counts it first (betterGlob tie-break 6).
// badSeed counts a name the caller seeded that is not a MIME type at all. It
// belongs in the Report, because "your registry contains three typos" is a fact
// the user deserves to see, and it is the only place a bad name can be caught.
func badSeed(rep *Report, what string, t Type) {
	rep.Skipped++
	if len(rep.BadLines) < maxBadLines {
		rep.BadLines = append(rep.BadLines, what+": "+string(t))
	}
}

func (d *DB) readGlobFile(dir, name string, legacy bool, rep *Report) bool {
	path := filepath.Join(dir, name)
	used, err := eachLine(path, func(line string, no int) {
		r, ok := parseGlob(line, legacy)
		if !ok {
			bad(rep, path, no, line)
			return
		}
		if r.typ = Normalize(r.typ); !validType(r.typ) {
			bad(rep, path, no, line)
			return
		}
		r.line = len(d.rules)
		d.add(r.typ, srcGlobs)
		d.rules = append(d.rules, r)
	})
	if err != nil || !used {
		if err != nil && !os.IsNotExist(err) {
			rep.Notes = append(rep.Notes, fmt.Sprintf("%s: %v", path, err))
		}
		return false
	}
	rep.Sources = append(rep.Sources, path)
	return true
}

// useBuiltinExts is the third rung of the portability ladder: a machine with no
// glob file at all still resolves the extensions people actually use.
func (d *DB) useBuiltinExts(rep *Report) {
	for _, e := range builtinExts {
		// The weight of the synthetic line is defaultWeight itself, not a copy
		// of its value: globs.go owns the number.
		r, ok := parseGlob(strconv.Itoa(defaultWeight)+":"+string(e.typ)+":"+e.pattern, false)
		if !ok || !validPattern(r.pattern) {
			continue
		}
		r.line = len(d.rules)
		d.add(e.typ, srcSeed)
		d.rules = append(d.rules, r)
	}
	if len(d.rules) > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf(
			"no globs2 and no globs: using the built-in extension table (%d rules)", len(d.rules)))
	}
}
