package mime

import (
	"path/filepath"
	"strconv"
	"strings"
)

// globRule is one line of globs2 (or of the legacy globs file). The zero value
// is not usable; build one with parseGlob.
type globRule struct {
	pattern string // as written, e.g. "*.C"
	lower   string // pattern lower-cased, for case-insensitive matching
	typ     Type   // normalised target type
	weight  int    // globs2 field; the legacy file has none and gets 50
	cs      bool   // the ":cs" case flag (F6)
	line    int    // global ordinal, 0-based: earlier line wins a tie

	// Ranking data, derived once in parseGlob.
	stars     int  // number of '*': fewer is more specific
	segs      int  // longest literal run between wildcards: longer wins
	dots      int  // number of '.': matches further "occurrences" in a name
	literal   bool // no wildcard character at all ("meson.build", "core")
	usesClass bool // uses '?' or a character class ("*.so.[0-9]*")
	hasSlash  bool // pattern names a path, so it must match the whole path
}

// defaultWeight is the weight the legacy globs file does not carry, and the
// weight of the built-in fallback table.
const defaultWeight = 50

// parseGlob parses one glob line.
//
// globs2 lines are "weight:mime-type:glob" and, for the five case-sensitive
// lines on this box (F6), "weight:mime-type:glob:cs". The legacy globs lines are
// "mime-type:glob". The parser tolerates both shapes in both files — a real
// /usr/share/mime/globs on some distros carries stray weights, and a globs2
// written by an older tool carries none — and it tolerates a glob that
// contains ':' by re-joining the leftover fields. Anything else is skipped and
// counted in the Report, never fatal.
func parseGlob(line string, legacy bool) (globRule, bool) {
	var r globRule
	fields := strings.Split(line, ":")

	// The two files differ only in the weight field, and real installations
	// mix them up. So: decide by shape, not by which file we were told we are
	// reading. Neither delegation can recurse forever: the second branch only
	// fires when the first field is not a number, the first only when the line
	// has exactly two fields.
	if !legacy && len(fields) == 2 {
		if _, err := strconv.Atoi(strings.TrimSpace(fields[0])); err != nil {
			return parseGlob(line, true) // "type:glob" inside a globs2 file
		}
	}
	if legacy {
		if _, err := strconv.Atoi(strings.TrimSpace(fields[0])); err == nil {
			return parseGlob(line, false) // a weighted line inside a globs file
		}
	}

	if legacy {
		if len(fields) < 2 {
			return r, false
		}
		r.typ = Type(strings.TrimSpace(fields[0]))
		r.pattern = strings.Join(fields[1:], ":")
		r.weight = defaultWeight
	} else {
		if len(fields) < 3 {
			return r, false
		}
		w, err := strconv.Atoi(strings.TrimSpace(fields[0]))
		if err != nil {
			return r, false
		}
		r.weight = w
		r.typ = Type(strings.TrimSpace(fields[1]))
		last := len(fields) - 1
		if flag := strings.ToLower(strings.TrimSpace(fields[last])); flag == "cs" && last > 2 {
			r.cs = true
			r.pattern = strings.Join(fields[2:last], ":")
		} else {
			// No flag: every leftover field belongs to the glob.
			r.pattern = strings.Join(fields[2:], ":")
		}
	}

	r.pattern = strings.TrimSpace(r.pattern)
	r.typ = Normalize(r.typ)
	if r.pattern == "" || !validType(r.typ) || !validPattern(r.pattern) {
		return r, false
	}
	r.lower = strings.ToLower(r.pattern)
	if !r.classify() {
		return r, false
	}
	return r, true
}

// classify derives the ranking data and rejects a pattern the matcher cannot
// compile (an unterminated character class).
func (r *globRule) classify() bool {
	for i := 0; i < len(r.pattern); i++ {
		switch r.pattern[i] {
		case '*':
			r.stars++
		case '?':
			r.usesClass = true
		case '[':
			r.usesClass = true
		case '.':
			r.dots++
		case '/':
			r.hasSlash = true
		}
	}
	r.literal = r.stars == 0 && !r.usesClass

	// Longest literal run between wildcards: "*.so.[0-9]*" has "so." and
	// "*.c" has none. It is what makes a long prefix beat a short one.
	run, best := 0, 0
	for i := 0; i < len(r.pattern); i++ {
		c := r.pattern[i]
		if c == '*' || c == '?' || c == '[' || c == ']' {
			if run > best {
				best = run
			}
			run = 0
			continue
		}
		run++
	}
	if run > best {
		best = run
	}
	r.segs = best

	// filepath.Match reports a malformed pattern once, here, so the matcher
	// below can ignore errors.
	if _, err := filepath.Match(r.pattern, "x"); err != nil {
		return false
	}
	if _, err := filepath.Match(r.lower, "x"); err != nil {
		return false
	}
	return true
}

// validPattern rejects the empty pattern and one containing a space, which in
// every real shared-mime-info file means "this line is not a glob".
func validPattern(p string) bool {
	if p == "" || strings.ContainsAny(p, " \t") {
		return false
	}
	// An unclosed character class is a broken rule: filepath.Match would have
	// said so, but classify() is also called with hand-built patterns.
	if strings.Contains(p, "[") && !strings.Contains(p, "]") {
		return false
	}
	return true
}

// betterGlob is the ranking rule, and the reason the database answers the same
// question the desktop answers:
//
//  1. higher weight wins (globs2 field);
//  2. at equal weight a case-SENSITIVE rule wins. This is not decoration:
//     globs2 lists "text/x-c++src:*.C" (line 1177 of the real file) long
//     before "text/x-csrc:*.c:cs" (line 1421), and "*.C" matches "prog.c"
//     case-insensitively. Without this rule every .c file would be C++.
//  3. fewer wildcards wins;
//  4. a longer literal run wins;
//  5. more '.' wins (a later occurrence in the name is a tighter fit);
//  6. the earliest line wins (F6 — measured on this box with *.3ds:
//     application/x-nintendo-3ds-rom on line 1156 beats image/x-3ds on 1157).
func betterGlob(a, b *globRule) bool {
	switch {
	case a.weight != b.weight:
		return a.weight > b.weight
	case a.cs != b.cs:
		return a.cs
	case a.stars != b.stars:
		return a.stars < b.stars
	case a.segs != b.segs:
		return a.segs > b.segs
	case a.dots != b.dots:
		return a.dots > b.dots
	}
	return a.line < b.line
}

// matches tests one name against the rule. The caller hands both the original
// and the lower-cased name so the insensitive path allocates nothing.
func (r *globRule) matches(name, lowerName string) bool {
	if r.cs {
		ok, _ := filepath.Match(r.pattern, name)
		return ok
	}
	ok, _ := filepath.Match(r.lower, lowerName)
	return ok
}

// matchName answers the glob layer for a file NAME (last path element):
// literal rules, ":cs" rules and wildcard rules, ranked by betterGlob. It is
// the matcher plan §5.2's FromName (phase 3, lookup.go) sits on top of; it is
// deliberately unexported so the exported lookup API stays the one in the plan.
//
// Unknown answers ok=false. It never falls back to application/octet-stream:
// xdgctl guesses octet-stream from a typo and the user then associates the
// wrong type (F23 lesson).
func (d *DB) matchName(name string) (Type, By, bool) {
	base := name
	if i := strings.LastIndexByte(base, filepath.Separator); i >= 0 {
		base = base[i+1:]
	}
	return d.match(name, base)
}

// matchPath is matchName for a whole path. A pattern that names a path
// (hasSlash) is tested against the path; every other pattern is tested against
// the last element only, which is what makes "*.conf" unable to match
// "dir/conf" (F6).
func (d *DB) matchPath(path string) (Type, By, bool) {
	base := filepath.Base(path)
	if base == "." || base == string(filepath.Separator) {
		base = path
	}
	return d.match(path, base)
}

func (d *DB) match(full, base string) (Type, By, bool) {
	if base == "" {
		return "", ByUnknown, false
	}
	lowerBase := strings.ToLower(base)
	lowerFull := strings.ToLower(full)

	best := -1
	for i := range d.rules {
		r := &d.rules[i]
		name, lower := base, lowerBase
		if r.hasSlash {
			name, lower = full, lowerFull
		}
		if !r.matches(name, lower) {
			continue
		}
		if best < 0 || betterGlob(r, &d.rules[best]) {
			best = i
		}
	}
	if best < 0 {
		return "", ByUnknown, false
	}
	r := &d.rules[best]
	by := ByGlob
	switch {
	case r.literal:
		by = ByLiteral
	case r.usesClass:
		by = ByPattern
	case r.cs:
		by = ByGlobCS
	}
	return r.typ, by, true
}

// extensionOf reports the plain file extension a pattern stands for: "*.pdf"
// is "pdf"; "meson.build", "*~", "*,v", "*.so.[0-9]*" and "*.tar.gz" are not
// extensions (the last one is two, and guessing which half to show the user is
// how you end up associating every archive with one tool).
func extensionOf(pattern string) (string, bool) {
	if !strings.HasPrefix(pattern, "*.") {
		return "", false
	}
	ext := pattern[2:]
	if ext == "" || strings.ContainsAny(ext, "*?[]/\\") || strings.Contains(ext, ".") {
		return "", false
	}
	return strings.ToLower(ext), true
}

// builtinExts is the third rung of the portability ladder (plan §5.2): the
// extensions a machine with neither globs2 nor globs still has to answer for.
// It is deliberately small and boring, and it is NOT used when the real
// database exists — see Report.Notes.
//
// There is no "conf" entry on purpose: F5 measured that shared-mime-info has no
// *.conf glob at all and probe.conf answers text/plain by CONTENT. Inventing one
// here would make the fallback answer a question the real system leaves to the
// sniffer.
var builtinExts = []struct {
	pattern string
	typ     Type
}{
	{"*.txt", "text/plain"},
	{"*.asc", "text/plain"},
	{"*.md", "text/markdown"},
	{"*.html", "text/html"},
	{"*.htm", "text/html"},
	{"*.xml", "application/xml"},
	{"*.css", "text/css"},
	{"*.js", "text/javascript"},
	{"*.json", "application/json"},
	{"*.yaml", "application/yaml"},
	{"*.yml", "application/yaml"},
	{"*.c", "text/x-csrc"},
	{"*.h", "text/x-chdr"},
	{"*.cc", "text/x-c++src"},
	{"*.cpp", "text/x-c++src"},
	{"*.py", "text/x-python"},
	{"*.sh", "text/x-shellscript"},
	{"*.pl", "application/x-perl"},
	{"*.rb", "application/x-ruby"},
	{"*.pdf", "application/pdf"},
	{"*.ps", "application/postscript"},
	{"*.zip", "application/zip"},
	{"*.tar", "application/x-tar"},
	{"*.gz", "application/gzip"},
	{"*.bz2", "application/x-bzip2"},
	{"*.xz", "application/x-xz"},
	{"*.7z", "application/x-7z-compressed"},
	{"*.rar", "application/vnd.rar"},
	{"*.desktop", "application/x-desktop"},
	{"*.so", "application/x-sharedlib"},
	{"*.deb", "application/vnd.debian.binary-package"},
	{"*.rpm", "application/x-rpm"},
	{"*.png", "image/png"},
	{"*.jpg", "image/jpeg"},
	{"*.jpeg", "image/jpeg"},
	{"*.gif", "image/gif"},
	{"*.webp", "image/webp"},
	{"*.svg", "image/svg+xml"},
	{"*.bmp", "image/bmp"},
	{"*.tif", "image/tiff"},
	{"*.mp3", "audio/mpeg"},
	{"*.ogg", "audio/ogg"},
	{"*.mp4", "video/mp4"},
	{"*.webm", "video/webm"},
	{"*.mkv", "video/matroska"},
	{"*.epub", "application/epub+zip"},
	{"*.doc", "application/msword"},
	{"*.xls", "application/vnd.ms-excel"},
	{"*.ppt", "application/vnd.ms-powerpoint"},
	{"*.odt", "application/vnd.oasis.opendocument.text"},
	{"*.iso", "application/vnd.efi.iso"},
}
