package mime

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestGlobs2CaseFlagDotC is F6 and the plan §6 golden: "X.C" is C++ and "x.c"
// is C. The real globs2 lists text/x-c++src:*.C on line 1176/1177 and
// text/x-csrc:*.c on line 1421/1422 — the C++ rule comes FIRST and its plain
// "*.C" form matches "x.c" case-insensitively, so the ":cs" rule has to
// outrank an equal-weight insensitive rule that appears earlier, or every .c
// file on this box would be C++.
func TestGlobs2CaseFlagDotC(t *testing.T) {
	d := loadFixture(t, Extra{})

	cases := []struct {
		name string
		want Type
		by   By
	}{
		{"X.C", "text/x-c++src", ByGlobCS},
		{"x.c", "text/x-csrc", ByGlobCS},
		{"prog.C", "text/x-c++src", ByGlobCS},
		{"prog.c", "text/x-csrc", ByGlobCS},
		// Not covered by a :cs rule: ordinary case-insensitive matching.
		{"Main.CC", "text/x-c++src", ByGlob},
		{"MAIN.CC", "text/x-c++src", ByGlob},
	}
	for _, c := range cases {
		got, by, ok := d.matchName(c.name)
		if !ok {
			t.Errorf("matchName(%q) did not answer", c.name)
			continue
		}
		if got != c.want {
			t.Errorf("matchName(%q) = %s, want %s", c.name, got, c.want)
		}
		if by != c.by {
			t.Errorf("matchName(%q) answered by %s, want %s", c.name, by, c.by)
		}
	}

	// The rule that could have gone wrong: the insensitive "*.C" line must not
	// be able to answer a lower-case name once a :cs rule exists.
	for i := range d.rules {
		r := &d.rules[i]
		if r.pattern == "*.C" && !r.cs {
			if got, _, _ := d.matchName("only.c"); got == r.typ {
				t.Errorf("the insensitive %q rule stole a .c file", r.pattern)
			}
			break
		}
	}
}

// TestTieBreakEarliestLine: with equal weight the earliest LINE wins (F6). The
// real file decides *.3ds that way — application/x-nintendo-3ds-rom on line
// 1156 beats image/x-3ds on line 1157 — and the fixture keeps both lines in
// that order. The reverse-ordered twin proves it is the line, not the type name
// or an accident of the ranking.
func TestTieBreakEarliestLine(t *testing.T) {
	d := loadFixture(t, Extra{})
	if got, _, ok := d.matchName("a.3ds"); !ok || got != "application/x-nintendo-3ds-rom" {
		t.Errorf("a.3ds = %q %v, want application/x-nintendo-3ds-rom (globs2 line 1156)", got, ok)
	}
	// The other *.3ds rule still resolves when it is the only one that fits.
	if got, _, ok := d.matchName("a.3gpp"); !ok || got != "video/3gpp" {
		t.Errorf("a.3gpp = %q %v, want video/3gpp", got, ok)
	}

	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "globs2"),
		"50:image/x-3ds:*.3ds\n50:application/x-nintendo-3ds-rom:*.3ds\n")
	flip, rep := loadDirs([]string{dir}, Extra{})
	if rep.Skipped != 0 {
		t.Fatalf("swap fixture skipped lines: %v", rep.BadLines)
	}
	if got, _, ok := flip.matchName("a.3ds"); !ok || got != "image/x-3ds" {
		t.Errorf("with the lines swapped a.3ds = %q %v, want image/x-3ds", got, ok)
	}
	// Same swap for a case-insensitive pair where the tie is not decided by the
	// case flag.
	if got, _, ok := flip.matchName("MODEL.3DS"); !ok || got != "image/x-3ds" {
		t.Errorf("MODEL.3DS = %q %v, want image/x-3ds (ties are case-insensitive)", got, ok)
	}
}

// TestOddGlobs pins the shapes in the real file that are not "star dot
// extension": a versioned shared library pattern, a RCS suffix, a backup tilde,
// an exact file name, and the upper-case spelling of an extension that has no
// rule of its own (z.JPG matches the insensitive *.jpg, exactly like on the
// real box, where globs2 has no *.JPG line at all).
func TestOddGlobs(t *testing.T) {
	d := loadFixture(t, Extra{})

	cases := []struct {
		name string
		want Type
		by   By
	}{
		{"libfoo.so.1", "application/x-sharedlib", ByPattern},
		{"libfoo.so.10.3", "application/x-sharedlib", ByPattern},
		{"README,v", "text/plain", ByGlob},
		{"notes~", "application/x-trash", ByGlob},
		{"meson.build", "text/x-meson", ByLiteral},
		{"z.JPG", "image/jpeg", ByGlob},
		{"z.jpg", "image/jpeg", ByGlob},
		{"z.JpG", "image/jpeg", ByGlob},
		{"index.HTML", "text/html", ByGlob},
		{"core", "", ByUnknown}, // not in the fixture: must not be guessed
		{"libfoo.so", "", ByUnknown},
		{"libfoo.so.x", "", ByUnknown},
		{"buildmeson.buildx", "", ByUnknown},
	}
	for _, c := range cases {
		got, by, ok := d.matchName(c.name)
		if c.want == "" {
			if ok {
				t.Errorf("matchName(%q) = %s, want no answer", c.name, got)
			}
			if by != ByUnknown {
				t.Errorf("matchName(%q) reported %s for a miss", c.name, by)
			}
			continue
		}
		if !ok || got != c.want {
			t.Errorf("matchName(%q) = %q (%v), want %q", c.name, got, ok, c.want)
			continue
		}
		if by != c.by {
			t.Errorf("matchName(%q) answered by %s, want %s", c.name, by, c.by)
		}
	}

	// Unknown extension means no answer, never application/octet-stream
	// (the xdgctl lesson in F23): the caller must sniff, not trust a guess.
	for _, name := range []string{"nope.conf", "archive.zzz", "plainfile"} {
		got, _, ok := d.matchName(name)
		if ok {
			t.Errorf("matchName(%q) = %s, want ok=false", name, got)
		}
		if got == "application/octet-stream" {
			t.Errorf("matchName(%q) guessed application/octet-stream", name)
		}
	}
}

// TestMatchPathAndSlashRules: a pattern is matched against the last path
// element, so "*.conf" can never match "dir/conf" (F6), except for the patterns
// that themselves name a path.
func TestMatchPathAndSlashRules(t *testing.T) {
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "globs2"), strings.Join([]string{
		"50:text/plain:*.conf",
		"50:text/x-meson:sub/dir/meson.build",
	}, "\n")+"\n")
	d, rep := loadDirs([]string{dir}, Extra{})
	if rep.Skipped != 0 {
		t.Fatalf("fixture skipped: %v", rep.BadLines)
	}

	cases := []struct {
		path string
		want Type
		ok   bool
	}{
		{"notes.conf", "text/plain", true},
		{"some/dir/notes.conf", "text/plain", true}, // the basename still matches
		{"some/dir/conf", "", false},                // F6: not "*.conf", no dot
		{"sub/dir/meson.build", "text/x-meson", true},
		{"meson.build", "", false}, // the path rule needs the whole path
	}
	for _, c := range cases {
		got, _, ok := d.matchPath(c.path)
		if ok != c.ok || got != c.want {
			t.Errorf("matchPath(%q) = %q %v, want %q %v", c.path, got, ok, c.want, c.ok)
		}
	}
}

// TestGlobParseFieldTolerance: the flat files are machine-written and
// machine-read, and the parser has to survive the shapes real tools produced
// over two decades, while still refusing to invent a rule out of noise.
func TestGlobParseFieldTolerance(t *testing.T) {
	ok := []struct {
		line   string
		legacy bool
		want   globRule
	}{
		{"50:text/plain:*.txt", false, globRule{typ: "text/plain", pattern: "*.txt", weight: 50}},
		{"80:text/html:*.html", false, globRule{typ: "text/html", pattern: "*.html", weight: 80}},
		{"50:text/x-csrc:*.c:cs", false, globRule{typ: "text/x-csrc", pattern: "*.c", weight: 50, cs: true}},
		{"50:text/x-genie:*.gs:CS", false, globRule{typ: "text/x-genie", pattern: "*.gs", cs: true}},
		// A legacy line inside a globs2 file, and a weighted line in globs.
		{"text/plain:*.md", false, globRule{typ: "text/plain", pattern: "*.md", weight: defaultWeight}},
		{"50:text/plain:*.txt", true, globRule{typ: "text/plain", pattern: "*.txt", weight: 50}},
		// Colons in a glob belong to the glob.
		{"50:text/plain:a:b.txt", false, globRule{typ: "text/plain", pattern: "a:b.txt"}},
		{"text/plain:a:b.txt", true, globRule{typ: "text/plain", pattern: "a:b.txt", weight: defaultWeight}},
	}
	for _, c := range ok {
		got, good := parseGlob(c.line, c.legacy)
		if !good {
			t.Errorf("parseGlob(%q, legacy=%v) rejected a valid line", c.line, c.legacy)
			continue
		}
		if got.typ != c.want.typ || got.pattern != c.want.pattern {
			t.Errorf("parseGlob(%q) = %s %q, want %s %q", c.line, got.typ, got.pattern, c.want.typ, c.want.pattern)
		}
		if c.want.weight != 0 && got.weight != c.want.weight {
			t.Errorf("parseGlob(%q) weight = %d, want %d", c.line, got.weight, c.want.weight)
		}
		if got.cs != c.want.cs {
			t.Errorf("parseGlob(%q) cs = %v, want %v", c.line, got.cs, c.want.cs)
		}
	}

	badLines := []string{
		"",
		"50:text/plain",         // no glob
		"nope:text/plain:*.txt", // weight is not a number
		"50:text/plain:",        // empty glob
		"50::*.txt",             // empty type
		"text/plain",            // one field
		"50:text/plain:*.bad[",  // unterminated character class
		"50:text/plain:a b.txt", // spaces mean "not a glob"
	}
	for _, l := range badLines {
		if r, good := parseGlob(l, false); good {
			t.Errorf("parseGlob(%q) accepted %s %q", l, r.typ, r.pattern)
		}
		if r, good := parseGlob(l, true); good {
			t.Errorf("parseGlob(%q, legacy) accepted %s %q", l, r.typ, r.pattern)
		}
	}
}

// TestGlobRanking covers the tie-break chain of betterGlob beyond the weight and
// the line: fewer wildcards, then a longer literal run, then more dots.
func TestGlobRanking(t *testing.T) {
	mk := func(pattern string, weight int, cs bool, line int) globRule {
		r, ok := parseGlob(itoa(weight)+":text/plain:"+pattern+csFlag(cs), false)
		if !ok {
			t.Fatalf("bad test pattern %q", pattern)
		}
		r.line = line
		return r
	}
	a := mk("*.txt", 50, false, 9)
	b := mk("*.tar.gz", 50, false, 8) // more dots: a tighter fit, but more specific too
	if betterGlob(&a, &b) {
		t.Error("*.txt must not beat *.tar.gz (more literal segments)")
	}
	c := mk("*txt", 50, false, 0)
	if !betterGlob(&a, &c) {
		t.Error("*.txt must beat *txt (longer literal run)")
	}
	d := mk("*.TXT", 60, false, 100)
	if !betterGlob(&d, &a) {
		t.Error("weight 60 must beat weight 50 regardless of the line")
	}
	e := mk("*.c", 50, true, 100)
	f := mk("*.c", 50, false, 0)
	if !betterGlob(&e, &f) {
		t.Error("a :cs rule must beat an earlier insensitive rule of equal weight")
	}
	g := mk("*.c", 50, false, 1)
	h := mk("*.c", 50, false, 2)
	if !betterGlob(&g, &h) {
		t.Error("the earlier line must win an otherwise perfect tie")
	}
}

func csFlag(cs bool) string {
	if cs {
		return ":cs"
	}
	return ""
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var s []byte
	for i > 0 {
		s = append([]byte{byte('0' + i%10)}, s...)
		i /= 10
	}
	if neg {
		return "-" + string(s)
	}
	return string(s)
}

// TestExtensionOf: only "*.ext" is an extension; everything else in the real
// globs2 file is a name or a pattern.
func TestExtensionOf(t *testing.T) {
	cases := []struct {
		pattern string
		want    string
		ok      bool
	}{
		{"*.pdf", "pdf", true},
		{"*.JPG", "jpg", true},
		{"*.so.[0-9]*", "", false},
		{"*.tar.gz", "", false},
		{"meson.build", "", false},
		{"*~", "", false},
		{"*,v", "", false},
		{"*.", "", false},
		{"?.txt", "", false},
		{"*.c[s]", "", false},
		{"sub/*.txt", "", false},
	}
	for _, c := range cases {
		got, ok := extensionOf(c.pattern)
		if ok != c.ok || got != c.want {
			t.Errorf("extensionOf(%q) = %q %v, want %q %v", c.pattern, got, ok, c.want, c.ok)
		}
	}
}
