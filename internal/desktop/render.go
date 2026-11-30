package desktop

// render.go is the write side of phase 4b: pure byte producers. NOTHING in
// this file touches the filesystem (plan §4 single-writer gate): every
// function takes parsed data (or an already-resolved directory for the few
// readers) and returns bytes. Writing them is internal/mimeapps/apply.go's
// job alone.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// --- id validation ---------------------------------------------------------

// desktopIDRe is the spec's basename rule (plan §5.3): [A-Za-z0-9._-] plus
// the mandatory ".desktop" suffix. It already rejects '/', spaces and the
// empty string; validateID adds the "dots only" case the character class
// would otherwise let through ("...desktop").
var desktopIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]+\.desktop$`)

// IsID is the module's ONE answer to "is this a valid .desktop id?" — the
// strict WRITING rule, shared by RenderEntry, RenderXfceHelper and the wizard:
// the spec's [A-Za-z0-9._-]+.desktop, no path separator, and a stem that is
// more than dots. internal/mimeapps' tolerant matcher (document.go
// looksLikeID) is the read-side question about values already in a registry and
// must not be used to decide what to write.
func IsID(s string) bool {
	if s == "" || strings.ContainsAny(s, `/\`) {
		return false
	}
	if !desktopIDRe.MatchString(s) {
		return false
	}
	return strings.Trim(strings.TrimSuffix(s, EntrySuffix), ".") != ""
}

// validateID rejects ids that must never become a file name: empty, "../evil.desktop"
// (any path separator), spaces, or a stem made only of dots. It is IsID with
// an error word for each way a string can fail.
func validateID(id string) error {
	if id == "" {
		return errors.New("desktop id is empty")
	}
	if IsID(id) {
		return nil
	}
	if strings.ContainsAny(id, `/\`) {
		return fmt.Errorf("desktop id %q contains a path separator", id)
	}
	if !desktopIDRe.MatchString(id) {
		return fmt.Errorf("desktop id %q does not match [A-Za-z0-9._-]+.desktop", id)
	}
	return fmt.Errorf("desktop id %q has no name besides dots", id)
}

// --- string escaping -------------------------------------------------------

// escapeDesktopString applies the desktop-entry string escapes (\s \n \t \r
// \\). A space is escaped as \s only at the start or end of the value, where
// careless readers trim it; interior spaces survive verbatim.
func escapeDesktopString(s string) string {
	if !strings.ContainsAny(s, "\\\n\r\t ") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case ' ':
			if i == 0 || i == len(s)-1 {
				b.WriteString(`\s`)
			} else {
				b.WriteByte(' ')
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// --- Exec rendering ----------------------------------------------------------

// renderExec re-emits an Exec value from its parsed tokens: every token is
// quoted per the spec's quoting rules when it must be (spaces, quotes,
// `\$ or empties — a binary path containing spaces therefore comes back
// spec-quoted, F20's other half) and tokens that the parser saw as quoted or
// escaped stay quoted. Field codes pass through untouched. The result is the
// Exec *value*; the caller still string-escapes it for the file line, and
// phase 4a's execArgv0 reads the combination back.
func renderExec(exec string) string {
	toks := splitExecTokens(exec)
	parts := make([]string, 0, len(toks))
	for _, t := range toks {
		parts = append(parts, quoteExecToken(t))
	}
	return strings.Join(parts, " ")
}

func quoteExecToken(t execToken) string {
	v := t.value
	if !execTokenNeedsQuote(t) {
		return v
	}
	var b strings.Builder
	b.Grow(len(v) + 4)
	b.WriteByte('"')
	for i := 0; i < len(v); i++ {
		switch c := v[i]; c {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '`':
			b.WriteString("\\`")
		case '$':
			b.WriteString(`\$`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// execTokenNeedsQuote: quoting is forced by a space, tab, newline, an empty
// value, by the spec's special characters (" ` $ \) or by the source having
// written the token quoted/escaped at all.
func execTokenNeedsQuote(t execToken) bool {
	return t.quoted || t.escaped || t.value == "" || strings.ContainsAny(t.value, " \t\r\n\"`$\\")
}

// BuildExec composes the Exec value of a fresh entry from the binary path and
// its trailing argument template: the binary becomes ONE spec-quoted token
// (a path containing spaces therefore renders as a quoted Exec= that phase
// 4a's execArgv0 reads back whole — §5.3), and args is appended verbatim
// (it carries the role's field code: "%u" for URL roles, "%F" for files).
// RenderEntry cannot invent this quoting later: once binary and args are one
// unquoted string, the split between them is information that no longer
// exists — which is exactly why the wizard calls BuildExec instead of
// concatenating.
func BuildExec(binary string, args string) string {
	tok := quoteExecToken(execToken{value: binary})
	args = strings.TrimSpace(args)
	if args == "" {
		return tok
	}
	return tok + " " + args
}

// --- RenderEntry -------------------------------------------------------------

// RenderEntry renders one entry as canonical, spec-shaped [Desktop Entry]
// bytes. No IO (single-writer gate); the caller writes the result through
// mimeapps.ApplyAll. The id is validated (^[A-Za-z0-9._-]+\.desktop$, no
// separators, no dots-only stem) so a wizard name can never escape its
// applications directory.
//
// Key order (documented and stable, §6 step 4b) is KeyOrder(), i.e. the Order
// column of specKeys (keys.go) — this file does not keep its own list:
//
//	[Desktop Entry]
//	Type, Name(+locale variants), GenericName(+variants), Comment(+variants),
//	Icon, Exec, TryExec, Path, StartupNotify, Terminal, NoDisplay, Hidden,
//	MimeType, Categories, Keywords,
//	then every remaining key of Entry.Keys sorted byte-wise (X- vendor keys,
//	NotShowIn, Actions, Version, StartupWMClass, …), then locale variants of
//	other keys;
//	then every Entry.Extra group in file order, separated by a blank line
//	and written verbatim (phase 4c, F35).
//
// An ordered key that no case in the emission loop claims (TryExec, Path,
// StartupNotify, and anything a future row adds) falls through to "emit it when
// the source had it, never invent it" — which is §5.3's rule for exactly those
// three keys.
//
// Emission rules:
//
//   - every key the SOURCE entry had (Entry.Keys, filled by phase 4a's
//     parser) is re-emitted, so parse→render→parse is key/value-set
//     identical (TestEncodeIdentity) — edit-in-place (Q2) loses nothing;
//   - keys with no source (a fresh wizard entry, Keys empty) come from the
//     struct fields instead: Type defaults to Application; a fresh entry has
//     no Entry.Extra, so it renders exactly one group;
//   - MimeType= and Categories= are re-terminated ("a;b;c;") and MimeType is
//     normalised (lowercase) — the spec's canonical list form;
//   - Terminal/NoDisplay/Hidden appear only when true or when the source had
//     them; every other untracked key (TryExec, Path, StartupNotify, …) only
//     when the source had it (§5.3);
//   - string and locale values are re-escaped (\s \n \t \r \\), Exec is
//     re-quoted per renderExec; extra-group values are written verbatim (the
//     parser stored them already escaped — escaping again would double every
//     backslash and change the value);
//   - LF line endings, one trailing newline, no comments, no blank lines
//     except the one before each re-emitted extra group;
//   - an entry whose Extra/Unrepresentable carry something this renderer
//     would have to invent or drop is REFUSED with an error (F35: never
//     silently lose a byte the user wrote).
func RenderEntry(e Entry) ([]byte, error) {
	if err := validateID(e.ID); err != nil {
		return nil, err
	}
	if err := checkRepresentable(e); err != nil {
		return nil, err
	}
	fresh := len(e.Keys) == 0 // a wizard entry carries no source keys
	var b bytes.Buffer
	b.WriteString("[Desktop Entry]\n")

	emitted := map[string]bool{}
	emitRaw := func(key, value string) {
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(value)
		b.WriteByte('\n')
		emitted[key] = true
	}
	// emitStr writes one string/locale value with the spec escapes applied.
	emitStr := func(key, value string) {
		emitRaw(key, escapeDesktopString(value))
	}
	// sourceOr returns the source value when the entry had the key; for a
	// fresh entry it falls back to the struct field. A parsed entry whose
	// source lacked the key emits nothing (identity beats defaults).
	sourceOr := func(key, field string) (string, bool) {
		if v, ok := e.Keys[key]; ok {
			return v, true
		}
		if fresh && field != "" {
			return field, true
		}
		return "", false
	}
	// emitLocale emits one locale-able base key plus its source variants.
	emitLocale := func(key, field string) {
		if v, ok := sourceOr(key, field); ok {
			emitStr(key, v)
		}
		for _, vk := range e.Localized[key] {
			if v, ok := e.Keys[vk]; ok {
				emitStr(vk, v)
			}
		}
	}
	// emitList writes a canonical ";'-terminated list from the parsed fields,
	// or the source value verbatim when nothing was parsed into a field.
	emitList := func(key string, list []string) {
		if len(list) > 0 {
			emitRaw(key, strings.Join(list, ";")+";")
			return
		}
		if v, ok := e.Keys[key]; ok {
			emitRaw(key, v) // source had the key but nothing parsed (e.g. "MimeType=;")
		}
	}
	// emitBool follows §5.3: only when true, or when the source had the key.
	// The value written is the PARSED bool, so "True"/"yes" normalise.
	emitBool := func(key string, v bool) {
		_, had := e.Keys[key]
		if !v && !had {
			return
		}
		emitRaw(key, fmt.Sprintf("%t", v))
	}

	// emitListVariants writes the ';'-list locale variants of a base key
	// (Keywords[de], …) verbatim — lists are never string-escaped.
	emitListVariants := func(base string) {
		for _, vk := range e.Localized[base] {
			if v, ok := e.Keys[vk]; ok {
				emitRaw(vk, v)
			}
		}
	}

	// 1..6. The leading block, in the key table's order (KeyOrder). The switch
	// says HOW one key is written — which struct field backs it, whether its
	// locale variants ride along; WHERE it goes is specKeys' business alone.
	for _, k := range KeyOrder() {
		switch k {
		case "Type":
			// From the source, or the spec default for a fresh entry.
			if v, ok := e.Keys[k]; ok {
				emitStr(k, v)
			} else if fresh {
				t := e.Type
				if t == "" {
					t = TypeApplication
				}
				emitStr(k, t)
			}
		case "Name":
			emitLocale(k, e.Name)
		case "GenericName":
			emitLocale(k, e.GenericName)
		case "Comment":
			emitLocale(k, e.Comment)
		case "Icon":
			// Icon is raw: theme name or absolute path (F13).
			if v, ok := sourceOr(k, e.Icon); ok {
				emitStr(k, v)
			}
		case "Exec":
			if v, ok := sourceOr(k, e.Exec); ok {
				emitStr(k, renderExec(v))
			}
		case "Terminal":
			emitBool(k, e.Terminal)
		case "NoDisplay":
			emitBool(k, e.NoDisplay)
		case "Hidden":
			emitBool(k, e.Hidden)
		case "MimeType":
			emitList(k, mimeList(e.Mimes))
			emitListVariants(k)
		case "Categories":
			emitList(k, e.Categories)
			emitListVariants(k)
		case "Keywords":
			emitList(k, e.Keywords)
			emitListVariants(k)
		default:
			// An ordered key with no field of its own (TryExec, Path,
			// StartupNotify): only when the source had it (§5.3), a boolean
			// verbatim (it is already "true"/"false" as parsed), anything else
			// with the string escapes.
			v, ok := e.Keys[k]
			if !ok {
				continue
			}
			if kindOf(k) == vBool {
				emitRaw(k, v)
			} else {
				emitStr(k, v)
			}
		}
	}
	// 7. Everything else the source had, byte-sorted, typed per kindOf.
	rest := make([]string, 0, len(e.Keys))
	for k := range e.Keys {
		if !emitted[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		if emitted[k] { // a variant emitted alongside its base above
			continue
		}
		v := e.Keys[k]
		base, _, _ := splitKey(k)
		if kindOf(base) == vList {
			emitRaw(k, v) // lists are not escaped (a trailing \ is data)
		} else {
			emitStr(k, v)
		}
	}
	// 8. The file's other groups, verbatim, in the order they were read
	// (F35): [Desktop Action …] and friends. Values are written exactly as the
	// parser stored them, which is exactly as the source had them.
	for _, g := range e.Extra {
		b.WriteString("\n[")
		b.WriteString(g.Name)
		b.WriteString("]\n")
		for _, kv := range g.Keys {
			b.WriteString(kv.line())
			b.WriteByte('\n')
		}
	}
	return b.Bytes(), nil
}

// checkRepresentable is RenderEntry's refusal rule (F35): it errors on any
// entry that carries bytes the renderer could not put back exactly — the
// parser's Unrepresentable list (keys before any group header, a malformed
// group header, a repeated group name) plus the shapes a hand-built Entry can
// hold but no file can round-trip through this renderer (a group with no
// name, a second [Desktop Entry], a group name carrying brackets or a
// newline). Refusing is the point: the alternative is dropping or inventing
// a byte the user wrote.
func checkRepresentable(e Entry) error {
	if len(e.Unrepresentable) > 0 {
		return fmt.Errorf("desktop entry %s: %d construct(s) this renderer would have to invent or drop: %s",
			e.ID, len(e.Unrepresentable), strings.Join(e.Unrepresentable, "; "))
	}
	for _, g := range e.Extra {
		switch {
		case g.Name == "":
			return fmt.Errorf("desktop entry %s: extra group with no name (keys before any group header?)", e.ID)
		case g.Name == "Desktop Entry":
			return fmt.Errorf("desktop entry %s: extra group repeats [Desktop Entry]", e.ID)
		case strings.ContainsAny(g.Name, "[]\n\r"):
			return fmt.Errorf("desktop entry %s: group name %q is not re-emittable as a header", e.ID, g.Name)
		}
	}
	return nil
}

// mimeList converts the parsed types back to plain strings for emitList.
func mimeList(ts []mime.Type) []string {
	if len(ts) == 0 {
		return nil
	}
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = string(t)
	}
	return out
}

// --- SuggestID ---------------------------------------------------------------

// SuggestID derives a desktop id from a binary path: basename, lowercased,
// sanitised to [a-z0-9._-] (space and "_" collapse to "-"), ".desktop"
// appended. "…/firefox/firefox" → "firefox.desktop". Collision handling is
// the caller's — see SuggestIDIn.
func SuggestID(binary string) string {
	stem := idStem(binary)
	if stem == "" {
		stem = "application"
	}
	return stem + EntrySuffix
}

// SuggestIDIn is SuggestID with collision handling (plan §5.3's example:
// "firefox.desktop" taken → "firefox-portable.desktop"). Candidates tried in
// order: the plain stem, "<stem>-portable", "<stem>-2", "<stem>-3", … — the
// first one not in taken whose id passes validateID wins. taken may be nil.
func SuggestIDIn(binary string, taken map[string]bool) string {
	base := SuggestID(binary)
	if !taken[base] {
		return base
	}
	stem := strings.TrimSuffix(base, EntrySuffix)
	for _, cand := range append([]string{stem + "-portable.desktop"}, numbered(stem)...) {
		if !taken[cand] && validateID(cand) == nil {
			return cand
		}
	}
	// Unreachable in practice (the numbered list is long); keep the caller
	// whole rather than returning an invalid id.
	return base
}

// numbered yields "<stem>-2.desktop" … "<stem>-1001.desktop".
func numbered(stem string) []string {
	out := make([]string, 0, 1000)
	for i := 2; i <= 1001; i++ {
		out = append(out, fmt.Sprintf("%s-%d.desktop", stem, i))
	}
	return out
}

// idStem is the sanitised, lowercased basename of a binary without its
// extension: "Firefox Browser" → "firefox-browser", "kate.bin" → "kate".
func idStem(binary string) string {
	name := filepath.Base(filepath.Clean(strings.TrimSpace(binary)))
	if name == "." || name == string(filepath.Separator) || name == ".." {
		return ""
	}
	// Drop one known executable-ish extension so "Firefox.bin" stems "firefox".
	if ext := filepath.Ext(name); len(ext) > 1 && len(ext) <= 6 {
		name = strings.TrimSuffix(name, ext)
	}
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-':
			b.WriteRune(r)
		case r == '_', r == ' ', r == '~':
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-.")
}

// --- mimeinfo.cache ----------------------------------------------------------

// MimeCacheName is the file update-desktop-database writes next to the
// entries, and the one name zen-def has to agree with the tools about. It is
// built in two places (the cache reader here and the ui's cache write), so it
// is spelled once.
const MimeCacheName = "mimeinfo.cache"

// mimeCacheHeader is the exact first line of every mimeinfo.cache the tools
// write (verified against the real update-desktop-database, F10).
const mimeCacheHeader = "[MIME Cache]\n"

// dirMIMETypes scans one applications directory (already Root-resolved, the
// way Catalog hands its paths out) and returns, for every normalised MIME
// type declared by a regular *.desktop entry, the ids that declare it in
// filename order — exactly what update-desktop-database indexes, NoDisplay
// and Hidden entries included (the real tool indexes them; verified this
// session). Read-only; unreadable entries are skipped, an unreadable
// directory is an error.
func dirMIMETypes(e xdg.Env, dir string) (map[string][]string, error) {
	// os.ReadDir returns entries sorted by filename, which is also the
	// order update-desktop-database walks the directory in.
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	byType := map[string][]string{}
	for _, de := range des {
		name := de.Name()
		if !strings.HasSuffix(name, EntrySuffix) || de.IsDir() {
			continue // mimeinfo.cache, intent.cache, directories, …
		}
		if !regularEntryFile(de, filepath.Join(dir, name)) {
			continue
		}
		en, err := readEntry(e, filepath.Join(dir, name))
		if err != nil {
			continue // a file we cannot read is not in the cache either
		}
		for _, t := range en.Mimes {
			key := string(t)
			list := byType[key]
			if !slices.Contains(list, name) {
				byType[key] = append(list, name)
			}
		}
	}
	return byType, nil
}

// removeID drops one id from a list, keeping the order of the rest.
func removeID(hay []string, needle string) []string {
	out := hay[:0:0]
	for _, h := range hay {
		if h != needle {
			out = append(out, h)
		}
	}
	return out
}

// insertSorted puts an id into a filename-ordered list at its sorted position,
// which is the order update-desktop-database emits in (F36) — appending would
// make our bytes differ from the tool's.
func insertSorted(list []string, id string) []string {
	i := sort.SearchStrings(list, id)
	out := make([]string, 0, len(list)+1)
	out = append(out, list[:i]...)
	out = append(out, id)
	out = append(out, list[i:]...)
	return out
}

// renderMIMECache produces the exact bytes of the `mimeinfo.cache` that
// `update-desktop-database <dir>` writes (F10, F19: without this file the
// entry is invisible to every GLib consumer). dir must already be
// Root-resolved (the shape xdg.Env.ApplicationsDirs hands out); the scan
// itself goes through xdg.Env so a ZENDEF_ROOT run indexes the fixture tree.
// No IO.
//
// Shape: "[MIME Cache]" header, then one `type=id;id;` line per type —
// byte-sorted by type (the tool's order), every id terminated with ';'.
// ids names ids that must come FIRST on their lines (the plan's "user ids
// first": the id order in the cache decides a consumer's implicit pick,
// F19); remaining ids keep the tool's filename order. A directory with no
// MIME-declaring entry yields the header line alone, like the tool.
func renderMIMECache(e xdg.Env, dir string, ids []string) ([]byte, error) {
	return renderCache(e, dir, ids, nil, nil)
}

// RenderMIMECacheChange is renderMIMECache for a directory that is about to
// change: add names the types an id WILL declare (a registration: the file is
// not on disk yet when the plan is made) and drop names the ids that are about
// to disappear (a removal, where the scan would still see the file). The type
// order, the id order and the terminators are the same renderer's, so the
// bytes still match what update-desktop-database writes afterwards (F36).
//
// add is keyed by desktop id; drop is a list of ids. Both may be nil/empty, in
// which case the result is byte-identical to renderMIMECache.
func RenderMIMECacheChange(e xdg.Env, dir string, priority []string, add map[string][]mime.Type, drop []string) ([]byte, error) {
	return renderCache(e, dir, priority, add, drop)
}

// renderCache is the one implementation of the cache format, so the "about to
// change" variant cannot drift from the plain one.
func renderCache(e xdg.Env, dir string, priority []string, add map[string][]mime.Type, drop []string) ([]byte, error) {
	byType, err := dirMIMETypes(e, dir)
	if err != nil {
		return nil, err
	}
	for _, id := range drop {
		for t, list := range byType {
			next := removeID(list, id)
			if len(next) == 0 {
				delete(byType, t) // nothing claims the type any more
				continue
			}
			byType[t] = next
		}
	}
	for id, types := range add {
		for _, t := range types {
			key := string(mime.Normalize(t))
			if key == "" || slices.Contains(byType[key], id) {
				continue
			}
			byType[key] = insertSorted(byType[key], id)
		}
	}
	rank := map[string]int{}
	for i, id := range priority {
		if _, dup := rank[id]; !dup {
			rank[id] = i
		}
	}
	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	sort.Strings(types)

	var b bytes.Buffer
	b.WriteString(mimeCacheHeader)
	for _, t := range types {
		list := orderIDs(byType[t], rank)
		b.WriteString(t)
		b.WriteByte('=')
		for _, id := range list {
			b.WriteString(id)
			b.WriteByte(';')
		}
		b.WriteByte('\n')
	}
	return b.Bytes(), nil
}

// orderIDs sorts one type's ids with the priority list first (rank order),
// the rest in their original (filename) order.
func orderIDs(ids []string, rank map[string]int) []string {
	if len(rank) == 0 {
		return ids
	}
	out := append([]string(nil), ids...)
	sort.SliceStable(out, func(i, j int) bool {
		ri, oki := rank[out[i]]
		rj, okj := rank[out[j]]
		switch {
		case oki && okj:
			return ri < rj
		case oki:
			return true
		case okj:
			return false
		}
		return false // both unprioritised: stable keeps filename order
	})
	return out
}

// CacheStale answers F19's question for one applications directory
// (Root-resolved): does its mimeinfo.cache still describe the entries that
// live in it? missing lists the MIME types that entries declare but the
// cache does not name (sorted, normalised); ok reports STALENESS — true
// when the cache is absent, unreadable, or missing at least one declared
// type, i.e. when "Rebuild desktop database" would change bytes. A directory
// with no declared types is never stale. Read-only.
func CacheStale(e xdg.Env, dir string) (missing []mime.Type, ok bool) {
	byType, err := dirMIMETypes(e, dir)
	if err != nil {
		return nil, false // an unreadable directory gets no button, no error
	}
	cached := map[string]bool{}
	data, err := os.ReadFile(filepath.Join(dir, MimeCacheName))
	if err != nil {
		// No cache at all: every declared type is invisible to GLib (F19).
		for t := range byType {
			missing = append(missing, mime.Type(t))
		}
		sort.Slice(missing, func(i, j int) bool { return missing[i] < missing[j] })
		return missing, len(missing) > 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || strings.HasPrefix(line, "[") || strings.HasPrefix(line, "#") {
			continue
		}
		if t, _, cut := strings.Cut(line, "="); cut {
			cached[strings.ToLower(strings.TrimSpace(t))] = true
		}
	}
	for t := range byType {
		if !cached[t] {
			missing = append(missing, mime.Type(t))
		}
	}
	sort.Slice(missing, func(i, j int) bool { return missing[i] < missing[j] })
	return missing, len(missing) > 0
}

// --- Xfce helper -------------------------------------------------------------

// xfceHelperPrefix is what xdg-settings calls a helper the user made: the key
// in helpers.rc, the file name and the entry's Name= all start with it, so it
// is spelled once, here.
const xfceHelperPrefix = "custom-"

// XfceHelperName is the helper id and helpers.rc value for one Xfce category:
// "WebBrowser" → "custom-WebBrowser". The ui writes it into helpers.rc and the
// renderer writes it into the file's own Name=, so the two cannot disagree.
func XfceHelperName(category string) string { return xfceHelperPrefix + category }

// xfceHelperKeys is the whole key list of an Xfce helper file, in the order the
// reference bytes (testdata/reference-xfce-helper.desktop) have them. Render-
// XfceHelper emits the file by walking this table, so adding a key is one row
// and not a hunt through twelve WriteString calls.
var xfceHelperKeys = []string{
	"NoDisplay",
	"Version",
	"Encoding", // deprecated, but xdg-settings writes it; byte-match
	"Type",
	"X-XFCE-Category",
	"X-XFCE-CommandsWithParameter",
	"Icon",
	"Name",
	"X-XFCE-Commands",
}

// xfceHelperFixed is the part of the helper that never depends on the app: the
// unregistered Type F11 documents included.
var xfceHelperFixed = map[string]string{
	"NoDisplay": "true",
	"Version":   "1.0",
	"Encoding":  "UTF-8",
	"Type":      "X-XFCE-Helper",
}

// RenderXfceHelper produces the bytes of one Xfce helper .desktop file — the
// pure-Go equivalent of what "xdg-settings set default-web-browser" leaves
// behind (F11; byte reference: testdata/reference-xfce-helper.desktop).
// No IO: the file goes to <dir>/xfce4/helpers/<id> via mimeapps.ApplyAll in
// phase 5, and the helpers.rc LINE goes through mimeapps.PatchKV, never here.
//
// execWithParam is the entry's Exec template; the file-code tokens
// (%f %F %u %U %d %D %n %i) become the quoted "%s" placeholder the Xfce
// consumer substitutes the URL for, exactly like the reference's
// `X-XFCE-CommandsWithParameter=/path/betterbird "%s"`. An exec without any
// code gets ` "%s"` appended. execPlain is the bare command (no codes) for
// X-XFCE-Commands. category is the Xfce role ("WebBrowser", "MailReader"),
// id the helper file's name — validated so it cannot escape the helpers dir.
func RenderXfceHelper(e xdg.Env, category, id, execWithParam, execPlain, icon, name string) ([]byte, error) {
	_ = e // the renderer does no IO; the Env keeps the signature uniform with the others
	if err := validateID(id); err != nil {
		return nil, err
	}
	if category == "" || !isSpecKey(strings.TrimRight(category, "0123456789")) {
		return nil, fmt.Errorf("xfce helper category %q is not a key-shaped token", category)
	}
	var b bytes.Buffer
	values := map[string]string{
		// Both X-XFCE keys name the SAME command, which is the path the
		// entry's Exec runs.
		"X-XFCE-Category":              category,
		"X-XFCE-CommandsWithParameter": xfceCommand(execWithParam),
		"Icon":                         escapeDesktopString(icon),
		"Name":                         escapeDesktopString(name),
		"X-XFCE-Commands":              renderExec(execPlain),
	}
	b.WriteString("[Desktop Entry]\n")
	for _, k := range xfceHelperKeys {
		v, ok := values[k]
		if !ok {
			v = xfceHelperFixed[k]
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(v)
		b.WriteByte('\n')
	}
	b.WriteString("\n") // the reference file ends with one blank line; byte-match
	return b.Bytes(), nil
}

// xfceCommand turns an Exec template into an X-XFCE-CommandsWithParameter
// value: the first file/URL field code becomes the literal quoted "%s";
// further codes are dropped (Xfce passes exactly one argument); the rest of
// the tokens survive with phase-4a quoting. No code at all ⇒ append " \"%s\"".
func xfceCommand(exec string) string {
	var parts []string
	placed := false
	for _, t := range splitExecTokens(exec) {
		if t.isFieldCode(fileCodes) {
			if !placed {
				parts = append(parts, `"%s"`)
				placed = true
			}
			continue
		}
		parts = append(parts, quoteExecToken(t))
	}
	if !placed {
		parts = append(parts, `"%s"`)
	}
	return strings.Join(parts, " ")
}
