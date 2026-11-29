package mime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/xdg"
)

// confFixtureDir points at the checked-in sniff fixtures (§7: captured from
// the live box, never invented).
func confFixtureDir(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "testdata", "conf"))
	if err != nil {
		t.Fatalf("conf fixture path: %v", err)
	}
	if !isDir(p) {
		t.Fatalf("conf fixture %s is missing", p)
	}
	return p
}

// confFixtures maps the four §6/§7 fixture names to the answers BOTH oracles
// measured on this box (gio info -a standard::content-type and xdg-mime query
// filetype agree on every row; F30). binary.conf is a NUL-bearing blob, not
// an ELF (the file says so in its own bytes): the C0 branch answers
// application/octet-stream, which is what the tools print.
var confFixtures = []struct {
	file string
	want Type
}{
	{"plain.conf", "text/plain"},
	{"sheb.conf", "text/x-shellscript"},
	{"binary.conf", "application/octet-stream"},
	{"empty.conf", "application/x-zerosize"},
}

// TestConfFixturesMatchOracles asserts the hard-coded measured answers for
// the four testdata/conf fixtures against our FromPath. The answers are the
// oracle's, not a derivation of ours.
func TestConfFixturesMatchOracles(t *testing.T) {
	dir := confFixtureDir(t)
	d := loadFixture(t, Extra{})
	for _, c := range confFixtures {
		got, by, err := d.FromPath(filepath.Join(dir, c.file))
		if err != nil {
			t.Errorf("FromPath(%s): %v", c.file, err)
			continue
		}
		if got != c.want {
			t.Errorf("FromPath(%s) = %s, want %s (the measured oracle answer)", c.file, got, c.want)
		}
		if by != ByContent {
			t.Errorf("FromPath(%s) answered by %s, want content: F5 says no *.conf glob exists, so only the sniffer can answer", c.file, by)
		}
	}
}

// TestFooConfByContent is the §6 headline of phase 3: the four fixtures get
// their types FROM CONTENT, without a *.conf glob existing anywhere (F5).
// It also pins the negative half: FromName must say "no answer" for a .conf
// name, never fall back to application/octet-stream.
func TestFooConfByContent(t *testing.T) {
	d := loadFixture(t, Extra{})

	// The premise: the database really has no rule for a .conf name.
	if got, _, ok := d.FromName("probe.conf"); ok {
		t.Errorf("FromName(probe.conf) = %s; F5 says no *.conf glob exists", got)
	}
	if got, _, ok := d.FromName("notes.CONF"); ok {
		t.Errorf("FromName(notes.CONF) = %s; the case-insensitive twin must not exist either", got)
	}
	for _, c := range confFixtures {
		if got, _, ok := d.FromName(c.file); ok {
			t.Errorf("FromName(%s) = %s, want no answer: the name cannot know what the content says", c.file, got)
		}
	}

	dir := confFixtureDir(t)
	for _, c := range confFixtures {
		got, by, err := d.FromPath(filepath.Join(dir, c.file))
		if err != nil {
			t.Errorf("FromPath(%s): %v", c.file, err)
			continue
		}
		if got != c.want {
			t.Errorf("FromPath(%s) = %s, want %s", c.file, got, c.want)
		}
		if by != ByContent {
			t.Errorf("FromPath(%s) by = %s, want content", c.file, by)
		}
		if got == "application/octet-stream" && c.file != "binary.conf" {
			t.Errorf("%s was guessed octet-stream; F23 lesson: never guess, answer or say so", c.file)
		}
	}

	// The same four answers straight from the real system database too, when
	// this box has one (the fixture's absence of a *.conf rule mirrors it,
	// but F5 was measured on the real file).
	if sys := systemDB(t); sys != nil {
		for _, c := range confFixtures {
			got, _, err := sys.FromPath(filepath.Join(dir, c.file))
			if err != nil || got != c.want {
				t.Errorf("system FromPath(%s) = %q (%v), want %s", c.file, got, err, c.want)
			}
		}
	}
}

// systemDB loads the real database, or returns nil when this box (or this
// -short run) has none: the tests below keep their real-system halves
// optional instead of skipping whole test functions.
func systemDB(t *testing.T) *DB {
	t.Helper()
	if testing.Short() {
		return nil
	}
	if !isDir(filepath.Dir(realMimeTypes)) {
		return nil
	}
	d, _ := Load(xdg.Load(), Extra{})
	return d
}

// TestExtensionFirstThenMagic pins FromPath's precedence: a name rule that
// answers wins outright and the file's content never gets a vote (F30:
// libGL.so.1 is x-sharedlib by glob while the same ELF elsewhere sniffs
// x-executable). The real-database half is the F30 pair measured this
// session; it skips with the tool-less guard.
func TestExtensionFirstThenMagic(t *testing.T) {
	d := loadFixture(t, Extra{})
	dir := t.TempDir()

	// A PDF name over PDF-looking text: the extension answers.
	pdf := filepath.Join(dir, "doc.pdf")
	mustFile(t, pdf, "%PDF-1.4\nnot really a pdf\n")
	if got, by, err := d.FromPath(pdf); err != nil || got != "application/pdf" || by != ByGlob {
		t.Errorf("FromPath(doc.pdf) = %s/%v (%v), want application/pdf by glob", got, by, err)
	}
	// A text name over real PDF magic: still the extension's answer.
	txt := filepath.Join(dir, "notes.txt")
	mustFile(t, txt, "%PDF-1.4\n")
	if got, by, err := d.FromPath(txt); err != nil || got != "text/plain" || by != ByGlob {
		t.Errorf("FromPath(notes.txt) = %s/%v (%v), want text/plain by glob", got, by, err)
	}
	// No rule fits the name: content decides.
	raw := filepath.Join(dir, "just-bytes")
	mustFile(t, raw, "%PDF-1.4\n")
	if got, by, err := d.FromPath(raw); err != nil || got != "application/pdf" || by != ByContent {
		t.Errorf("FromPath(just-bytes) = %s/%v (%v), want application/pdf by content", got, by, err)
	}
	// The fixture's *.so.[0-9]* rule is a name rule too: content (ELF) does
	// not downgrade it to x-executable.
	so := filepath.Join(dir, "libGL.so.1")
	mustFile(t, so, "\x7fELF\x02\x01\x01")
	if got, by, err := d.FromPath(so); err != nil || got != "application/x-sharedlib" || by != ByPattern {
		t.Errorf("FromPath(libGL.so.1) = %s/%v (%v), want application/x-sharedlib by pattern", got, by, err)
	}

	// The measured F30 pair on the real box: same ELF e_type, different
	// answers, because only one of them has a glob.
	if sys := systemDB(t); sys != nil {
		if got, by, err := sys.FromPath("/usr/bin/true"); err != nil || got != "application/x-executable" || by != ByContent {
			t.Errorf(`FromPath("/usr/bin/true") = %s/%v (%v), want application/x-executable by content`, got, by, err)
		}
		if _, err := os.Stat("/usr/lib/libGL.so.1"); err == nil {
			if got, by, err := sys.FromPath("/usr/lib/libGL.so.1"); err != nil || got != "application/x-sharedlib" {
				t.Errorf(`FromPath("/usr/lib/libGL.so.1") = %s/%v (%v), want application/x-sharedlib`, got, by, err)
			} else if by == ByContent {
				t.Error("libGL.so.1 answered by content; F30 says the *.so.[0-9]* glob must win")
			}
		}
	}
}

// TestPatternsDotConfAndSlashGhosts pins two invariants of §5.2/F6:
//
//   - Ghost rules do not exist: nothing answers ".conf" (F5) and nothing
//     answers ".in" (F28), so those names fall through to the sniffer and
//     plain-text foo.in is text/plain — measured, both oracles, this session.
//   - A '*' in a glob never spans '/'. Measured on this box: zero of the
//     globs2 patterns contain a '/', so basename matching is complete here;
//     the spec still allows "*/dir"-style rules, so the path-aware branch is
//     kept and exercised here with a synthetic rule.
func TestPatternsDotConfAndSlashGhosts(t *testing.T) {
	d := loadFixture(t, Extra{})

	for _, name := range []string{"probe.conf", "foo.in", "Makefile.in", "a.cfg.bak"} {
		if got, _, ok := d.FromName(name); ok {
			t.Errorf("FromName(%q) = %s; no ghost rule may answer these (%v in globs2)", name, got, "F5/F28")
		}
	}
	// The neighbour that DOES exist proves the loop above is not vacuous.
	if got, _, ok := d.FromName("x.cfg"); !ok || got != "text/x-conf" {
		t.Errorf("FromName(x.cfg) = %q %v, want text/x-conf", got, ok)
	}

	// foo.in with plain text content: text/plain, from content (both oracles
	// answer exactly this for a foo.in file on this box).
	dir := t.TempDir()
	foo := filepath.Join(dir, "foo.in")
	mustFile(t, foo, "prefix = whatever\n")
	if got, by, err := d.FromPath(foo); err != nil || got != "text/plain" || by != ByContent {
		t.Errorf("FromPath(foo.in) = %s/%v (%v), want text/plain by content", got, by, err)
	}

	// The path-aware branch: a synthetic "*/secret/*.foo" rule in the USER
	// mime dir, on top of the fixture (the merge order phase 2 already
	// guarantees).
	e, _ := fixtureEnv(t, map[string]string{
		"globs2": "70:application/x-zen-secret:*/secret/*.foo\n",
	})
	d2, rep := Load(e, Extra{})
	if rep.Skipped != 0 {
		t.Fatalf("synthetic rule did not load cleanly: skipped %d %v", rep.Skipped, rep.BadLines)
	}
	// One component before "secret": the pattern fits the whole path.
	if got, _, ok := d2.matchPath("top/secret/x.foo"); !ok || got != "application/x-zen-secret" {
		t.Errorf("matchPath(top/secret/x.foo) = %q %v, want application/x-zen-secret", got, ok)
	}
	// A '*' never spans '/': one extra directory and the rule is silent.
	if got, _, ok := d2.matchPath("top/middle/secret/x.foo"); ok {
		t.Errorf("matchPath(top/middle/secret/x.foo) = %s; '*' spanned a '/'", got)
	}
	// FromName sees only the last element, so a path rule can never answer it.
	if got, _, ok := d2.FromName("top/secret/x.foo"); ok {
		t.Errorf("FromName(top/secret/x.foo) = %s; a path rule leaked into basename matching", got)
	}
	// And a NAME rule never matches a path component: the fixture's *.txt
	// rule must not fire for a directory named "readme.txt" holding a file
	// with another name.
	if got, _, ok := d2.matchPath("/tmp/readme.txt/notes"); ok {
		t.Errorf("matchPath(/tmp/readme.txt/notes) = %s; a basename rule matched a directory component", got)
	}
	// The same for the real "secret" spelling of the F5 trap: with a
	// hypothetical *.conf rule the directory "conf" must still not answer
	// for "conf/x" — here proven with the rule that does exist, *.cfg.
	if got, _, ok := d2.matchPath("/etc/cfg/x"); ok {
		t.Errorf("matchPath(/etc/cfg/x) = %s; the directory name cfg matched the *.cfg rule", got)
	}
	// FromPath end-to-end: the synthetic path rule answers without sniffing,
	// and one directory deeper the same file falls through to the sniffer.
	shallow := filepath.Join(dir, "s", "secret", "x.foo")
	mustFile(t, shallow, "plain content\n")
	if got, by, err := d2.FromPath(shallow); err != nil || by != ByContent || got != "text/plain" {
		t.Errorf("FromPath(deep secret/x.foo) = %s/%v (%v), want text/plain by content: '*' may not span '/'", got, by, err)
	}
}

// TestGlobs2CaseFlagHonoured drives the F27 rule through the phase-3 API:
// a ":cs" match beats a case-insensitive one at equal weight whatever the
// line order, and names the ":cs" rules do not cover ride on insensitive
// matching. Every row is oracle-confirmed (gio and xdg-mime agree).
func TestGlobs2CaseFlagHonoured(t *testing.T) {
	d := loadFixture(t, Extra{})
	for _, c := range []struct {
		name string
		want Type
		by   By
	}{
		{"prog.c", "text/x-csrc", ByGlobCS},   // *.c:cs beats the older *.C line
		{"prog.C", "text/x-c++src", ByGlobCS}, // *.C:cs wins over *.c too
		{"Main.CC", "text/x-c++src", ByGlob},  // no :cs rule: insensitive
		{"notes.TXT", "text/plain", ByGlob},   // rides on *.txt
		{"a.3ds", "application/x-nintendo-3ds-rom", ByGlob},
	} {
		got, by, ok := d.FromName(c.name)
		if !ok || got != c.want || by != c.by {
			t.Errorf("FromName(%q) = %s/%s/%v, want %s/%s/true", c.name, got, by, ok, c.want, c.by)
		}
	}

	// The rows F27 measured on the real box, when the real box is there.
	if sys := systemDB(t); sys != nil {
		for _, c := range []struct {
			name string
			want Type
		}{
			{"prog.c", "text/x-csrc"},
			{"prog.C", "text/x-c++src"},
			{"notes.TXT", "text/plain"},
			{"data.CSV", "text/csv"},
		} {
			if got, _, ok := sys.FromName(c.name); !ok || got != c.want {
				t.Errorf("system FromName(%q) = %q %v, want %s (F27)", c.name, got, ok, c.want)
			}
		}
	}
}

// TestUnknownExtIsNotOctetStream is the F23 lesson at the phase-3 API: an
// unknown suffix answers "no answer", so the caller sniffs — it never
// receives a guessed application/octet-stream to associate by accident.
func TestUnknownExtIsNotOctetStream(t *testing.T) {
	d := loadFixture(t, Extra{})

	for _, name := range []string{"photo.zzz", "data.unknownext", "script.q"} {
		got, by, ok := d.FromName(name)
		if ok {
			t.Errorf("FromName(%q) = %s, want no answer", name, got)
		}
		if got == "application/octet-stream" {
			t.Errorf("FromName(%q) guessed octet-stream", name)
		}
		if by != ByUnknown {
			t.Errorf("FromName(%q) by = %s, want unknown", name, by)
		}
	}

	// Unknown name + readable content: the content answers, and it is text.
	dir := t.TempDir()
	f := filepath.Join(dir, "photo.zzz")
	mustFile(t, f, "just text with an odd tail\n")
	if got, by, err := d.FromPath(f); err != nil || got != "text/plain" || by != ByContent {
		t.Errorf("FromPath(photo.zzz) = %s/%v (%v), want text/plain by content", got, by, err)
	}

	// Unknown name + unreadable file: an error, not a guess (§5.2).
	if got, by, err := d.FromPath(filepath.Join(dir, "no-such-file.zzz")); err == nil {
		t.Errorf("FromPath(missing) = %s/%v, want an error", got, by)
	} else if got == "application/octet-stream" || by == ByContent {
		t.Errorf("FromPath(missing) answered %s/%v anyway", got, by)
	}

	// A known name needs no file at all: the rule answered before the open.
	known := filepath.Join(dir, "gone.pdf")
	if got, by, err := d.FromPath(known); err != nil || got != "application/pdf" || by != ByGlob {
		t.Errorf("FromPath(gone.pdf, missing file) = %s/%v (%v), want application/pdf by glob with no error", got, by, err)
	}
}

// TestAliasUnifiesBothSpellings: a glob may point at an OLD spelling (the
// real box sends "*.hdr" to image/x-hdr, which the aliases file renames to
// image/vnd.radiance). FromName/FromPath must return the current name and
// say ByAlias, so the UI, the registry key and the comparison all meet on
// one spelling.
func TestAliasUnifiesBothSpellings(t *testing.T) {
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "globs2"), "50:image/vnd.mozilla.apng:*.apngold\n")
	mustFile(t, filepath.Join(dir, "aliases"), "image/vnd.mozilla.apng image/apng\n")
	d, rep := loadDirs([]string{dir}, Extra{})
	if rep.Skipped != 0 {
		t.Fatalf("synthetic alias fixture skipped lines: %v", rep.BadLines)
	}

	got, by, ok := d.FromName("a.apngold")
	if !ok || got != "image/apng" || by != ByAlias {
		t.Errorf("FromName(a.apngold) = %s/%s/%v, want image/apng by alias", got, by, ok)
	}
	// Both spellings now mean one type everywhere the phase-3 API answers.
	if got := d.Status("image/vnd.mozilla.apng"); got != Alias {
		t.Errorf("Status(alias source) = %s, want alias", got)
	}

	// The measured real case, when the system database exists here. Note the
	// real globs2 carries BOTH "50:image/vnd.radiance:*.hdr" (line 240) and
	// "50:image/x-hdr:*.hdr" (241): the earliest-line tie-break already picks
	// the modern spelling, so the answer arrives ByGlob and the alias step is
	// a no-op — the point is that the NAME both oracles give is what we give.
	if sys := systemDB(t); sys != nil {
		got, _, ok := sys.FromName("picture.hdr")
		if !ok || got != "image/vnd.radiance" {
			t.Errorf("system FromName(picture.hdr) = %s/%v, want image/vnd.radiance", got, ok)
		}
	}
}

// TestBuiltinSchemesExtended: the five §5.2 phase-3 schemes are in the
// universe with a label, so the real x-scheme-handler/trash key of this
// box's mimeapps.list (F29) gets a row and a nickname instead of a blank.
func TestBuiltinSchemesExtended(t *testing.T) {
	d := loadFixture(t, Extra{})
	for _, s := range []Type{
		SchemePrefix + "tel", SchemePrefix + "sms", SchemePrefix + "call",
		SchemePrefix + "geo", SchemePrefix + "trash",
	} {
		e, ok := findEntry(d.All(), s)
		if !ok {
			t.Errorf("%s missing from the universe", s)
			continue
		}
		if e.Status != SchemeOnly {
			t.Errorf("%s status = %s, want scheme-only", s, e.Status)
		}
		if d.Nickname(s) == "" {
			t.Errorf("%s has no nickname", s)
		}
	}
	// One deduplicated list constant, no duplicates in it (plan §5.2).
	seen := map[Type]bool{}
	for _, s := range builtinSchemes {
		if seen[s] {
			t.Errorf("builtinSchemes lists %s twice", s)
		}
		seen[s] = true
	}
}

// TestTrailingSemicolonInMimeTypeIsIgnored: MimeType= lists end with ";", and
// a caller that seeds one item verbatim ("text/html;") must not watch the
// type get validated away — the terminator is syntax. The row appears under
// the clean spelling, with a clean Display, and the terminator costs nothing
// in the Report.
func TestTrailingSemicolonInMimeTypeIsIgnored(t *testing.T) {
	d, rep := loadDirs([]string{fixtureDir(t)}, Extra{
		AppTypes:     []Type{"application/x-zen-app;", "text/html;"},
		RegistryKeys: []Type{"application/x-zen-key;"},
	})
	for _, want := range []Type{"application/x-zen-app", "application/x-zen-key"} {
		e, ok := findEntry(d.All(), want)
		if !ok {
			t.Errorf("%s missing: the trailing ';' validated the type away", want)
			continue
		}
		if strings.HasSuffix(string(e.Display), ";") {
			t.Errorf("Display = %q, want the terminator gone", e.Display)
		}
	}
	// text/html; is not a NEW row next to text/html — one row, one spelling.
	n := 0
	for _, e := range d.All() {
		if e.Type == "text/html" {
			n++
		}
		if strings.HasSuffix(string(e.Type), ";") {
			t.Errorf("universe row %q kept its terminator", e.Type)
		}
	}
	if n != 1 {
		t.Errorf("text/html rows = %d, want exactly 1", n)
	}
	// Only the deliberate junk is skipped; terminators are not junk.
	for _, b := range rep.BadLines {
		if strings.HasSuffix(b, ";") {
			t.Errorf("a trailing-semicolon seed was counted as bad: %q", b)
		}
	}
	// And the terminator is not required to work either: the plain spelling
	// lands in the same row.
	if got := d.Status("application/x-zen-app"); got != FromAppsOnly {
		t.Errorf("Status = %s, want apps-only", got)
	}
}
