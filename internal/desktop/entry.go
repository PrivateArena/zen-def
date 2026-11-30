package desktop

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// ExecState is the reachability verdict for an entry's Exec target
// (plan F20: GLib silently discards an app whose binary is missing; we
// classify it and say so instead of making the entry vanish).
type ExecState uint8

const (
	// ExecOK: the binary exists and is an executable file.
	ExecOK ExecState = iota
	// ExecMissing: an absolute Exec path that does not exist (the portable
	// app on an unmounted disk — F20, T1's headline case).
	ExecMissing
	// ExecNotExecutable: the path exists but is not an executable file.
	ExecNotExecutable
	// ExecRelativeNotFound: a bare (or relative) Exec name that no $PATH
	// entry resolves to an executable file.
	ExecRelativeNotFound
	// ExecNoKey: the entry has no Exec key at all.
	ExecNoKey
)

// String implements fmt.Stringer for badges and test output.
func (s ExecState) String() string {
	switch s {
	case ExecOK:
		return "ok"
	case ExecMissing:
		return "binary not found"
	case ExecNotExecutable:
		return "not executable"
	case ExecRelativeNotFound:
		return "not in $PATH"
	case ExecNoKey:
		return "no Exec key"
	}
	return "unknown"
}

// KV is one key/value pair of an ExtraGroup, kept as the file spelled it: Key is
// the trimmed key token, Value the raw bytes after the first '=' (NOT unescaped,
// NOT re-trimmed), so re-emission of the *line* is byte-faithful. Raw, when
// non-empty, is the whole line as the file wrote it — used for the lines the key
// grammar rejects (no '='), which are kept rather than dropped (F35: never lose
// what the user wrote).
//
// Scope of "faithful": key/value lines only. Comments and blank lines inside a
// group are not carried (they are dropped, as in [Desktop Entry]); on this box
// exactly one of the 208 real entries has a comment inside an action group
// (systemsettings.desktop), and F34 promises semantic, not byte, preservation.
type KV struct {
	Key   string
	Value string
	Raw   string
}

// line returns the file line this pair stands for (no newline).
func (kv KV) line() string {
	if kv.Raw != "" {
		return kv.Raw
	}
	return kv.Key + "=" + kv.Value
}

// ExtraGroup is one group of a .desktop file that is not [Desktop Entry],
// kept so RenderEntry can write it back (F35: a re-rendered entry
// must not drop the [Desktop Action …] groups its Actions= key names).
// Name is the header text between the brackets exactly as written
// ("Desktop Action New"); an empty Name means "keys appeared before any group
// header", which no renderer can place. Keys keeps FILE ORDER and duplicate
// keys — unlike Entry.Keys, which is a first-value-wins map.
type ExtraGroup struct {
	Name string
	Keys []KV
}

// Entry is one parsed [Desktop Entry]. Name/GenericName/Comment are resolved
// for the caller's locale; Keys keeps every unescaped value verbatim so
// nothing is lost — phase 4b's "edit in place" (Q2/Q3) and the rule "omit
// TryExec/StartupNotify unless the source entry had them" both need the raw
// key set. Phase 4c added Extra (the file's other groups, verbatim) and
// Unrepresentable (why RenderEntry must refuse this one).
type Entry struct {
	ID          string // file base name, e.g. "firefox.desktop"
	SourcePath  string // the file this was read from (Root-prefixed when read via Catalog)
	Name        string // locale-resolved; "" only when the entry has no Name at all
	GenericName string // locale-resolved
	Comment     string // locale-resolved
	Exec        string
	Icon        string // RAW Icon= value: theme name OR absolute path (F13)
	Type        string // spec default "Application" when the key is absent
	Categories  []string
	Keywords    []string
	Mimes       []mime.Type // may be empty — 176 of 208 system entries declare no MimeType= (F1)
	Terminal    bool        // spec default false
	NoDisplay   bool
	Hidden      bool

	// Keys holds every [Desktop Entry] key — including X- vendor keys and the
	// plain untranslated "Name"/"Comment"/… — with first-occurrence values
	// (string-kind keys unescaped). Locale variants live in Localized.
	Keys map[string]string
	// Localized maps a base key to the variant keys found in the file, e.g.
	// "Name" -> ["Name[th]", "Name[nan_TW@latin]"].
	Localized map[string][]string
	// Extra holds every non-[Desktop Entry] group of the file, in the order
	// they appear, with their keys verbatim (F35). RenderEntry re-emits them
	// after the [Desktop Entry] block.
	Extra []ExtraGroup
	// Unrepresentable names the constructs RenderEntry would have to INVENT
	// or DROP: keys before any group header, a malformed group header, a
	// repeated group name. Every entry here is also in Problems; RenderEntry
	// refuses an entry whose list is non-empty instead of silently changing
	// the user's bytes.
	Unrepresentable []string
	// Problems records malformed lines and spec violations (missing Name,
	// missing Type, bad boolean…). Catalog keeps such entries and surfaces
	// the problems; nothing here panics or aborts.
	Problems []string
}

// ReadEntry parses one .desktop file, resolving locale variants with the
// process environment's locale chain. The path is used as-is; rooted
// callers pass an already-resolved path (or use ReadEntryIn).
func ReadEntry(path string) (Entry, error) {
	return ReadEntryIn(xdg.Load(), path)
}

// ReadEntryIn parses one .desktop file resolving Name[/GenericName/Comment]
// locale variants against e's candidate chain (xdg.Env.LocaleCandidates).
// The path must already be Root-prefixed. Read-only, always.
func ReadEntryIn(e xdg.Env, path string) (Entry, error) {
	return readEntry(e, path)
}

// valueKind is the per-key value type from the freedesktop desktop-entry
// spec; it decides which unescaping applies: string and locale values eat
// "\s \n \t \r \\"; lists and numbers do not (a trailing "\\" in a
// MimeType= list is data, not an escape).
type valueKind uint8

const (
	vString valueKind = iota
	vLocale
	vBool
	vList
	vNumeric
)

// specKinds types the standard keys; unknown and X- keys are strings (the
// spec's rule for vendored keys).
var specKinds = map[string]valueKind{
	"Name":              vLocale,
	"GenericName":       vLocale,
	"Comment":           vLocale,
	"Keywords":          vList,
	"Exec":              vString,
	"Icon":              vString,
	"Path":              vString,
	"Actions":           vString,
	"Terminal":          vBool,
	"NoDisplay":         vBool,
	"Hidden":            vBool,
	"StartupNotify":     vBool,
	"Categories":        vList,
	"MimeType":          vList,
	"NotShowIn":         vList,
	"OnlyShowIn":        vList,
	"Implements":        vList,
	"Version":           vNumeric,
	"InitialPreference": vNumeric,
	"MaxWidth":          vNumeric, // KDE extensions, numeric in practice
	"Opacity":           vNumeric,
}

func kindOf(key string) valueKind {
	if k, ok := specKinds[key]; ok {
		return k
	}
	return vString
}

// longLineWarn is the line length above which readEntry records a Problem: the
// 1 MiB the bufio.Scanner this parser used to carry, whose only effect was to
// make such a line a FATAL read error (A2: one long Keywords= line deleted an
// application). It is a reporting threshold, not a read limit — the line is
// read, parsed and kept either way.
const longLineWarn = 1024 * 1024

// readEntry is the low-level key file reader used by ReadEntryIn and by
// Catalog. Grammar (plan §4 "why no shared keyfile"):
//
//   - [Group] headers; only [Desktop Entry] is typed. Every other group
//     ([Desktop Action …]) is kept verbatim in Entry.Extra in file order
//     (F35); a group whose bytes the renderer could not put back (malformed
//     header, repeated name, keys before any header) is additionally named in
//     Entry.Unrepresentable, which makes RenderEntry refuse;
//   - Key=value, key charset [A-Za-z0-9-] plus an optional [locale] or
//     .vendor suffix (X-Foo.bar[de]);
//   - "\s \n \t \r \\" unescaping in string values only;
//   - a duplicate key keeps its FIRST value (spec), the repeat is recorded;
//   - malformed lines, missing Name, missing Type: recorded in Problems,
//     parsing continues;
//   - a line longer than longLineWarn is named in Problems and still parsed:
//     nothing about the file's length may lose the application (A2).
func readEntry(e xdg.Env, path string) (Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return Entry{}, err
	}
	defer f.Close()

	en := Entry{
		ID:         baseName(path),
		SourcePath: path,
		Type:       "Application", // spec default (plan §5.3)
		Keys:       map[string]string{},
		Localized:  map[string][]string{},
	}

	inDesktop := false // currently inside [Desktop Entry]?
	seenDesktopGroup := false
	curExtra := -1                 // index in en.Extra of the group being read (-1: none)
	groupNames := map[string]int{} // header name -> times seen, for duplicate detection
	lineNo := 0
	// One line, however long: a 1 MiB Keywords= or MimeType= list is legal
	// desktop-entry content, and bufio.Scanner's fixed buffer turned one into a
	// fatal read error that made the whole application vanish from the catalog
	// (A2). bufio.Reader has no cap; an absurdly long line is named in Problems
	// below and still parsed.
	br := bufio.NewReaderSize(f, 64*1024) // the buffer size the old Scanner started with
	for {
		raw, rerr := br.ReadString('\n')
		if rerr == io.EOF && strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r") == "" {
			break // the file ended on its newline: there is no further line
		}
		if rerr != nil {
			return Entry{}, rerr
		}
		lineNo++
		line := strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r")
		if len(line) > longLineWarn {
			en.Problems = append(en.Problems, fmt.Sprintf(
				"line %d: %d bytes, more than %d (kept and parsed, but a line this long is not portable)",
				lineNo, len(line), longLineWarn))
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			if !strings.HasSuffix(trimmed, "]") {
				msg := fmt.Sprintf("line %d: malformed group header %q", lineNo, trimmed)
				en.Problems = append(en.Problems, msg)
				// Keep the following keys' bytes: they belong to this header,
				// which no renderer can re-emit, so the entry is refused.
				en.Unrepresentable = append(en.Unrepresentable, msg+" (cannot be re-emitted as a group)")
				en.Extra = append(en.Extra, ExtraGroup{Name: trimmed})
				curExtra = len(en.Extra) - 1
				inDesktop = false
				continue
			}
			name := trimmed[1 : len(trimmed)-1]
			if name == "Desktop Entry" {
				if seenDesktopGroup {
					// The keys merge into Keys as before (first value wins), but
					// re-emitting one canonical header would DROP a group.
					msg := fmt.Sprintf("line %d: duplicate [Desktop Entry] group", lineNo)
					en.Problems = append(en.Problems, msg)
					en.Unrepresentable = append(en.Unrepresentable, msg)
				}
				inDesktop, seenDesktopGroup, curExtra = true, true, -1
				continue
			}
			if groupNames[name] > 0 {
				msg := fmt.Sprintf("line %d: duplicate group %q", lineNo, trimmed)
				en.Problems = append(en.Problems, msg)
				en.Unrepresentable = append(en.Unrepresentable, msg+" (a second group of the same name is not re-emittable)")
			}
			groupNames[name]++
			en.Extra = append(en.Extra, ExtraGroup{Name: name})
			curExtra = len(en.Extra) - 1
			inDesktop = false
			continue
		}
		if !inDesktop {
			// A non-[Desktop Entry] group — or the orphan keys before any
			// header, which land in the group named "" and make the entry
			// unrenderable (F35: keep the bytes, refuse to guess).
			if curExtra < 0 {
				en.Extra = append(en.Extra, ExtraGroup{})
				curExtra = len(en.Extra) - 1
				msg := fmt.Sprintf("line %d: keys before any group header", lineNo)
				en.Problems = append(en.Problems, msg)
				en.Unrepresentable = append(en.Unrepresentable, msg+" (RenderEntry cannot know which group they belong to)")
			}
			kv, problems := extraKV(trimmed, lineNo)
			en.Problems = append(en.Problems, problems...)
			en.Extra[curExtra].Keys = append(en.Extra[curExtra].Keys, kv)
			continue
		}
		if !strings.Contains(trimmed, "=") {
			en.Problems = append(en.Problems, fmt.Sprintf("line %d: malformed line %q", lineNo, trimmed))
			continue
		}
		key, value, _ := strings.Cut(trimmed, "=")
		key = strings.TrimSpace(key)
		base, variant, bad := splitKey(key)
		if bad != "" {
			en.Problems = append(en.Problems, fmt.Sprintf("line %d: %s", lineNo, bad))
			continue
		}
		kind := kindOf(base)
		if _, dup := en.Keys[key]; dup {
			en.Problems = append(en.Problems, fmt.Sprintf("line %d: duplicate key %q (first value kept)", lineNo, key))
			continue
		}
		if kind == vString || kind == vLocale {
			// String and localized-string values take the spec escapes;
			// lists and numbers do not.
			value = unescapeString(value)
		}
		en.Keys[key] = value
		if variant != "" {
			en.Localized[base] = append(en.Localized[base], key)
		}

		switch key {
		case "Type":
			en.Type = strings.TrimSpace(value)
		case "Terminal", "NoDisplay", "Hidden":
			v := strings.TrimSpace(value)
			b := strings.EqualFold(v, "true")
			if v != "true" && v != "false" {
				en.Problems = append(en.Problems, fmt.Sprintf("line %d: %s=%q is not true/false (treated as false)", lineNo, key, v))
			}
			switch key {
			case "Terminal":
				en.Terminal = b
			case "NoDisplay":
				en.NoDisplay = b
			case "Hidden":
				en.Hidden = b
			}
		case "MimeType":
			en.Mimes = parseTypeList(value)
		case "Categories":
			en.Categories = parseStringList(value)
		case "Keywords":
			en.Keywords = parseStringList(value)
		}
	}

	if !seenDesktopGroup {
		en.Problems = append(en.Problems, "no [Desktop Entry] group")
	}
	if len(en.Keys) == 0 {
		en.Problems = append(en.Problems, "no keys parsed (entry is empty)")
	} else if _, ok := en.Keys["Type"]; !ok {
		en.Problems = append(en.Problems, "missing Type= (defaulted to Application)")
	}
	if _, ok := en.Keys["Name"]; !ok {
		en.Problems = append(en.Problems, "missing Name= (entry is not spec-valid)")
	}

	// Locale-resolved display values. The untranslated value is never
	// deleted from Keys, so an editor can always get it back.
	en.Name = resolveLocalized(en, "Name", e.LocaleCandidates())
	en.GenericName = resolveLocalized(en, "GenericName", e.LocaleCandidates())
	en.Comment = resolveLocalized(en, "Comment", e.LocaleCandidates())
	// Exec and Icon come straight out of Keys (string-kind values are already
	// unescaped above), so an entry that spells them later in the file still
	// resolves, and an Icon= that is an absolute path stays RAW for 4b to test.
	en.Exec = strings.TrimSpace(en.Keys["Exec"])
	en.Icon = strings.TrimSpace(en.Keys["Icon"])
	return en, nil
}

// extraKV turns one line of a non-[Desktop Entry] group into a pair that
// reproduces the line byte-for-byte, reporting the same Problems the
// [Desktop Entry] path reports for it (a line without '=', a key the spec
// grammar rejects). A malformed line is kept whole in KV.Raw rather than
// dropped; a duplicate key inside an extra group is simply kept twice — the
// group is re-emitted verbatim, so nothing needs to be resolved.
func extraKV(line string, lineNo int) (KV, []string) {
	key, value, found := strings.Cut(line, "=")
	if !found {
		return KV{Raw: line}, []string{fmt.Sprintf("line %d: malformed line %q", lineNo, line)}
	}
	key = strings.TrimSpace(key)
	if _, _, bad := splitKey(key); bad != "" {
		return KV{Raw: line}, []string{fmt.Sprintf("line %d: %s", lineNo, bad)}
	}
	return KV{Key: key, Value: value}, nil
}

// baseName strips the directory from a path, leaving the file name, and
// returns the file's base name.
func baseName(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

// splitKey validates one key token and separates "Name" from "th_TH" in
// "Name[th_TH]". It returns a non-empty complaint when the key is not
// spec-shaped.
func splitKey(key string) (base, variant, problem string) {
	name, tag, hasTag := strings.Cut(key, "[")
	if name == "" || !isSpecKey(name) {
		return "", "", fmt.Sprintf("malformed key %q", key)
	}
	if hasTag {
		if !strings.HasSuffix(tag, "]") {
			return "", "", fmt.Sprintf("malformed key %q (unclosed '[')", key)
		}
		tag = tag[:len(tag)-1]
		if tag == "" || !isLocaleTag(tag) {
			return "", "", fmt.Sprintf("malformed key %q (bad locale/vendor code %q)", key, tag)
		}
		return name, tag, ""
	}
	// A dotted vendor or "-x-" extension without a tag: the name alone is
	// the key (X-Foo.bar values are still kept whole under their spelling).
	return name, "", ""
}

// isSpecKey: "[A-Za-z0-9-]" per the desktop-entry spec.
func isSpecKey(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-':
		default:
			return false
		}
	}
	return true
}

// isLocaleTag accepts what real files actually contain: letters, digits,
// '_', '.', '@' (th_TH, nan_TW@latin, sr@latin, C).
func isLocaleTag(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '_', c == '.', c == '@':
		default:
			return false
		}
	}
	return true
}

// resolveLocalized picks the value for a locale-able key: an exact candidate
// hit in xdg's order (th_TH.UTF-8 → th_TH → th → en_US → C), then any
// variant sharing the first candidate's language, then an English-ish
// variant, then the untranslated key. The untranslated value always remains
// in Entry.Keys as well.
func resolveLocalized(en Entry, base string, candidates []string) string {
	for _, c := range candidates {
		if v, ok := en.Keys[base+"["+c+"]"]; ok && v != "" {
			return v
		}
	}
	lang := ""
	if len(candidates) > 0 {
		lang = cutTag(candidates[0])
	}
	english := ""
	for _, key := range en.Localized[base] {
		v := en.Keys[key]
		if v == "" {
			continue
		}
		tag := key[len(base)+1 : len(key)-1]
		tagLang := cutTag(tag)
		if lang != "" && tagLang == lang {
			return v
		}
		if strings.HasPrefix(tagLang, "en") && english == "" {
			english = v
		}
	}
	if english != "" {
		return english
	}
	return en.Keys[base]
}

// cutTag reduces a locale-ish tag to its bare lower-cased language: "th_TH"
// → "th", "nan_TW@latin" → "nan", "en" → "en".
func cutTag(tag string) string {
	tag = strings.ToLower(tag)
	fields := strings.FieldsFunc(tag, func(r rune) bool {
		return r == '_' || r == '.' || r == '@'
	})
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// unescapeString applies the spec's string-value escapes: \s \n \t \r \\
// (plus \f \v for legacy files). An unrecognised escape drops the backslash;
// a trailing backslash is dropped.
func unescapeString(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 's':
			b.WriteByte(' ')
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'f':
			b.WriteByte('\f')
		case 'v':
			b.WriteByte('\v')
		default: // \\ and unrecognised: the character itself
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// parseTypeList turns a MimeType= value into normalised types. The value is
// a ';'-separated list whose TERMINATOR is not data: "text/html;" is one
// type, not "text/html" plus an empty one; "a;;b;" is two.
func parseTypeList(value string) []mime.Type {
	parts := strings.Split(value, ";")
	out := make([]mime.Type, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, mime.Normalize(mime.Type(p)))
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// parseStringList splits a ';'-terminated list (Categories, Keywords),
// trimming spaces and dropping empty fields.
func parseStringList(value string) []string {
	parts := strings.Split(value, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// --- Exec grammar ----------------------------------------------------------

// Field-code sets (plan §5.3): file-capable and URL-capable codes.
var (
	fileCodes   = []string{"%f", "%F", "%u", "%U", "%d", "%D", "%n", "%i"}
	urlCodes    = []string{"%u", "%U"}
	prefixCodes = []string{"%c", "%k", "%v", "%m"} // optional, before the binary
)

// execToken is one unquoted token of an Exec value plus how it was written.
type execToken struct {
	value   string
	quoted  bool // written inside "..." or `...`
	escaped bool // contained a backslash escape (spec: treat as quoted)
}

func (t execToken) isFieldCode(codes []string) bool {
	for _, c := range codes {
		if t.value == c {
			return true
		}
	}
	return false
}

// splitExecTokens walks an Exec value per the spec's quoting rules:
// double-quoted strings (\\ \" \` \$ \n \<space> …), deprecated backtick
// strings, backslash escapes outside quotes; a token ends at whitespace.
func splitExecTokens(exec string) []execToken {
	var out []execToken
	s := exec
	for {
		for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
			s = s[1:]
		}
		if s == "" {
			return out
		}
		tok, rest := scanExecToken(s)
		out = append(out, tok)
		s = rest
	}
}

func scanExecToken(s string) (execToken, string) {
	var t execToken
	var b strings.Builder
	for len(s) > 0 {
		switch c := s[0]; c {
		case ' ', '\t':
			t.value = b.String()
			return t, s
		case '"':
			t.quoted = true
			s = s[1:]
			for len(s) > 0 {
				if s[0] == '"' {
					s = s[1:]
					break
				}
				if s[0] == '\\' && len(s) > 1 {
					b.WriteByte(unescapeExecByte(s[1]))
					s = s[2:]
					continue
				}
				b.WriteByte(s[0])
				s = s[1:]
			}
		case '`':
			t.quoted = true
			s = s[1:]
			for len(s) > 0 {
				if s[0] == '`' {
					s = s[1:]
					break
				}
				if s[0] == '\\' && len(s) > 1 {
					s = s[1:]
				}
				b.WriteByte(s[0])
				s = s[1:]
			}
		case '\\':
			if len(s) > 1 {
				t.escaped = true
				b.WriteByte(unescapeExecByte(s[1]))
				s = s[2:]
				continue
			}
			s = s[1:]
		default:
			b.WriteByte(c)
			s = s[1:]
		}
	}
	t.value = b.String()
	return t, s
}

// unescapeExecByte: inside Exec, a backslash may only precede
// \ ` $ " <space> n r t (and the spec drops it for anything else).
func unescapeExecByte(c byte) byte {
	switch c {
	case 'n':
		return '\n'
	case 't':
		return '\t'
	case 'r':
		return '\r'
	default: // \\ \` \$ \" \<space> and unrecognised: the character itself
		return c
	}
}

// execArgv0 returns the binary token of an Exec value (quoting undone,
// leading %c/%k/%v/%m and any field code skipped) and whether it was
// written quoted (a backslash-escaped token counts as quoted: the UI badge
// means "the raw Exec needed more than a bare path").
func execArgv0(exec string) (argv0 string, quoted bool, ok bool) {
	for _, t := range splitExecTokens(exec) {
		if t.value == "" {
			continue
		}
		if t.isFieldCode(prefixCodes) || t.isFieldCode(fileCodes) {
			continue
		}
		return t.value, t.quoted || t.escaped, true
	}
	return "", false, false
}

// HasFieldCode reports whether the Exec value contains one of the codes as a
// standalone token (a "%U" glued to a path is literal text, not a code).
//
// This is the module's ONE answer to "does this Exec accept a URL?": the
// catalog (App.HandlesURLs, App.HandlesFiles), the UI's patch guards and the
// wizard's NO_FIELD_CODE warning all ask it, so the badge, the warning and the
// patch decision can never disagree (A1: a strings.Contains test used to call
// "/opt/%u/browser" a URL handler, and the other way round).
func HasFieldCode(exec string, codes ...string) bool { return hasFieldCode(exec, codes...) }

// hasFieldCode reports whether the Exec value contains one of the codes as a
// standalone token (a "%U" glued to a path is literal text, not a code).
func hasFieldCode(exec string, codes ...string) bool {
	for _, t := range splitExecTokens(exec) {
		for _, c := range codes {
			if t.value == c {
				return true
			}
		}
	}
	return false
}
