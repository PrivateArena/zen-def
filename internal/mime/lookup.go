package mime

import (
	"path/filepath"
	"strings"
)

// FromName resolves a file NAME to a type from the parsed glob database
// alone — it never opens the file. name may be a path; only its last element
// takes part (plan §5.2: "last path element"). The matching rules tried are
// the whole rule set of globs2 — exact literal names ("meson.build",
// "makefile"), case-sensitive ":cs" rules ("*.C:cs"), lower-cased suffix
// globs ("*.html" answering for ".HTML"), class/quantifier patterns
// ("*.so.[0-9]*") and plain wildcards ("*~") — and the answer is the BEST
// match by (weight desc, ":cs" match first, line asc), F6 as corrected by
// F27, which is exactly the ranking the phase-2 matcher (matchName) already
// implements and both oracles confirm. A winner that turns out to be an
// alias is resolved and reported ByAlias.
//
// Unknown answers ok=false, never application/octet-stream: an unknown
// extension must fall through to the caller's content sniff (and to "no
// answer" in the UI), because guessing octet-stream from a typo makes the
// user associate the wrong type (F23 lesson, plan §5.2). A name with no dot
// answers only when a rule genuinely matches it — the real globs2 has
// dot-less literals ("makefile", "credits") and "*~" answers for "notes~",
// and both oracles agree with that — otherwise the missing suffix is the
// unknown suffix and the answer is false.
func (d *DB) FromName(name string) (Type, By, bool) {
	base := lastElem(name)
	if base == "" {
		return "", ByUnknown, false
	}
	t, by, ok := d.matchName(base)
	if !ok {
		return "", ByUnknown, false
	}
	if !strings.ContainsRune(base, '.') {
		// "makefile", "notes~": matched, but not by an extension.
		by = ByExtensionless
	}
	return d.finishAlias(t, by)
}

// FromPath resolves a real path the way a desktop would: name rules first,
// content second. An extension, glob or pattern match wins outright (By !=
// ByUnknown) and the file is not even opened — that is why libGL.so.1 is
// application/x-sharedlib while the same ELF bytes in extensionless
// /usr/bin/true sniff as application/x-executable (F30). When no rule fits,
// the first 8 KiB decide (ByContent, sniff.go). If the name says nothing AND
// the file cannot be read, the error is returned; no guess is made (plan
// §5.2: an unknown extension returns ok=false, not octet-stream).
//
// Path-aware: a rule whose pattern contains '/' is tested against the whole
// path and a '*' never spans '/', so "*/dir" style rules see directories,
// while ordinary "*.ext" rules only ever see the last element (F6). Measured
// on this box: zero of the 1519 globs2 patterns contain a '/', so basename
// matching is complete here — the path branch is for the rules the spec
// allows and other databases ship.
func (d *DB) FromPath(path string) (Type, By, error) {
	if base := lastElem(path); base != "" {
		if t, by, ok := d.matchPath(path); ok {
			t, by, _ = d.finishAlias(t, by)
			return t, by, nil
		}
	}
	head, err := readHead(path)
	if err != nil {
		return "", ByUnknown, err
	}
	return sniffBytes(head, int64(len(head))), ByContent, nil
}

// finishAlias is the last rung of both ladders: a rule may point at an old
// spelling (the real globs2 sends "*.hdr" to image/x-hdr, which the aliases
// file renames to image/vnd.radiance); the user gets the current name and
// the honest "found by: alias".
func (d *DB) finishAlias(t Type, by By) (Type, By, bool) {
	if r := d.resolve(t); r != t {
		return r, ByAlias, true
	}
	return t, by, true
}

// lastElem is the last path element, "" for ".", "/" and the empty path, so
// the ladders can tell "no name" from a dot-less name like "makefile".
func lastElem(p string) string {
	if p == "" {
		return ""
	}
	b := filepath.Base(p)
	if b == "." || b == string(filepath.Separator) {
		return ""
	}
	return b
}
