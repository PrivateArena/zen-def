package mimeapps

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// TestEncodeIdentity is the promise of the whole package: Load → Encode on an
// untouched document returns the same bytes. The golden file is the 805 B
// registry the user story produced (plan §7), and every fixture with a quirk in
// it is checked the same way.
func TestEncodeIdentity(t *testing.T) {
	golden := testdata(t, "golden-mimeapps-firefox.list")
	raw := readTestdata(t, "golden-mimeapps-firefox.list")
	if len(raw) != 805 {
		t.Fatalf("golden fixture is %d bytes, not 805: the fixture changed under us", len(raw))
	}
	d := mustLoad(t, golden)
	out := d.Encode()
	if !bytes.Equal(out, raw) {
		t.Fatalf("Load->Encode is not byte-identical on the 805 B golden registry:\n%s",
			diffLines(raw, out))
	}
	if len(out) != 805 {
		t.Fatalf("encoded %d bytes, want 805", len(out))
	}
	if d.Dirty() {
		t.Error("a document nobody touched reports Dirty()")
	}
	if got := d.Hash(); got != sha256Of(raw) {
		t.Error("Hash() is not the fingerprint of the loaded bytes")
	}

	for _, name := range []string{
		"mimeapps-empty.list",
		"mimeapps-crlf.list",
		"mimeapps-nolastnl.list",
		"mimeapps-comments.list",
		"mimeapps-multi-value.list",
		"mimeapps-unknown-group.list",
		"mimeapps-mixed-case-keys.list",
		"mimeapps-orphan-default.list",
		"mimeapps-inline-comment.list",
		"mimeapps-legacy-and-shadow/mimeapps.list",
		"mimeapps-legacy-and-shadow/xfce-mimeapps.list",
		"mimeapps-legacy-and-shadow/legacy-empty.list",
	} {
		want := readTestdata(t, name)
		got := mustLoad(t, testdata(t, name)).Encode()
		if !bytes.Equal(got, want) {
			t.Errorf("%s: not byte-identical\n%s", name, diffLines(want, got))
		}
	}
}

// TestSetReplacesInPlace is D6: one key, one line, everything else untouched —
// including on a file that has comments, CRLF and no trailing newline at once.
// The test prints a diff so the reviewer can see what moved.
func TestSetReplacesInPlace(t *testing.T) {
	before := "" +
		"# hand-written notes\r\n" +
		"\r\n" +
		"[Added Associations]\r\n" +
		"text/plain=org.kde.kwrite.desktop;org.kde.kate.desktop;\r\n" +
		"\r\n" +
		"[Default Applications]\r\n" +
		"# kate was chosen on purpose\r\n" +
		"text/plain =org.kde.kate.desktop\r\n" +
		"text/html=firefox.desktop;chromium.desktop\r\n" +
		"image/png=gwenview.desktop" // no trailing newline
	path := mustWrite(t, t.TempDir()+"/mimeapps.list", before, 0o640)

	d := mustLoad(t, path)
	d.Set(SectionDefaults, "text/plain", "firefox.desktop")
	after := d.Encode()

	wantLines := []string{
		"# hand-written notes",
		"",
		"[Added Associations]",
		"text/plain=org.kde.kwrite.desktop;org.kde.kate.desktop;",
		"",
		"[Default Applications]",
		"# kate was chosen on purpose",
		"text/plain=firefox.desktop", // the ONE line that changed
		"text/html=firefox.desktop;chromium.desktop",
		"image/png=gwenview.desktop",
	}
	got := strings.Split(strings.ReplaceAll(string(after), "\r\n", "\n"), "\n")
	if len(got) != len(wantLines) {
		t.Fatalf("got %d lines, want %d:\n%s", len(got), len(wantLines), diffLines([]byte(before), after))
	}
	for i := range wantLines {
		if got[i] != wantLines[i] {
			t.Errorf("line %d: got %q want %q", i+1, got[i], wantLines[i])
		}
	}
	// Exactly one line differs from the original file.
	beforeLines := strings.Split(strings.ReplaceAll(before, "\r\n", "\n"), "\n")
	changed := 0
	for i := range wantLines {
		if i >= len(beforeLines) || beforeLines[i] != wantLines[i] {
			changed++
		}
	}
	if changed != 1 {
		t.Errorf("%d lines differ from the original file, exactly 1 must", changed)
	}
	// The CRLF survived on the untouched lines and on ours, and the file still
	// has no trailing newline.
	if strings.Count(string(after), "\r\n") != 9 {
		t.Errorf("CRLF count = %d, want 9:\n%q", strings.Count(string(after), "\r\n"), showBytes(after))
	}
	if strings.HasSuffix(string(after), "\n") {
		t.Error("a file without a trailing newline grew one")
	}
	t.Logf("bytes before %d, after %d\n%s", len(before), len(after), diffLines([]byte(before), after))

	// Encoding twice must not drift.
	d2 := mustWriteAndLoad(t, path, after)
	d2.Set(SectionDefaults, "text/plain", "firefox.desktop")
	if !bytes.Equal(d2.Encode(), after) {
		t.Error("re-setting the same value on a reloaded document changed the bytes")
	}
}

// mustWriteAndLoad writes bytes over path and reloads.
func mustWriteAndLoad(t *testing.T, path string, b []byte) *Doc {
	t.Helper()
	if err := os.WriteFile(path, b, 0o640); err != nil {
		t.Fatalf("write: %v", err)
	}
	return mustLoad(t, path)
}

// TestCreateMissingSection pins F12's section-creation rule: a new section goes
// at the end of the file, preceded by one blank line.
func TestCreateMissingSection(t *testing.T) {
	dir := t.TempDir()
	path := fp(dir, "mimeapps.list")
	mustWrite(t, path, "[Added Associations]\ntext/plain=a.desktop;\n", 0o644)

	d := mustLoad(t, path)
	d.Set(SectionDefaults, "text/plain", "b.desktop")
	got := string(d.Encode())
	want := "[Added Associations]\ntext/plain=a.desktop;\n\n[Default Applications]\ntext/plain=b.desktop\n"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}

	// A brand-new file gets no leading blank line (the one place we are tidier
	// than xdg-mime, which prints one even into a 0-byte file).
	fresh := mustMissing(t, fp(dir, "new-mimeapps.list"))
	fresh.Set(SectionDefaults, "text/plain", "b.desktop")
	if got := string(fresh.Encode()); got != "[Default Applications]\ntext/plain=b.desktop\n" {
		t.Fatalf("fresh document: %q", got)
	}
}

// TestAddedAssociationsListTerminator pins the ";"-list rules: dedupe and
// move-to-front (F24), keep a terminator that exists, keep a missing terminator
// missing, and give a line we create the canonical terminator (F3).
func TestAddedAssociationsListTerminator(t *testing.T) {
	cases := []struct{ name, before, key, id, want string }{
		{
			name:   "append to a terminated list",
			before: "[Added Associations]\ntext/plain=a.desktop;b.desktop;\n",
			key:    "text/plain",
			id:     "c.desktop",
			want:   "[Added Associations]\ntext/plain=c.desktop;a.desktop;b.desktop;\n",
		},
		{
			name:   "already present moves to the front, no duplicate",
			before: "[Added Associations]\ntext/plain=a.desktop;b.desktop;\n",
			key:    "text/plain",
			id:     "b.desktop",
			want:   "[Added Associations]\ntext/plain=b.desktop;a.desktop;\n",
		},
		{
			name:   "a missing terminator stays missing",
			before: "[Added Associations]\ntext/plain=a.desktop\n",
			key:    "text/plain",
			id:     "b.desktop",
			want:   "[Added Associations]\ntext/plain=b.desktop;a.desktop\n",
		},
		{
			name:   "a new line gets the terminator",
			before: "[Added Associations]\n",
			key:    "text/plain",
			id:     "b.desktop",
			want:   "[Added Associations]\ntext/plain=b.desktop;\n",
		},
		{
			name:   "the inline comment of F23 is not an id and stays out of the list",
			before: "[Added Associations]\nimage/png=gwenview.desktop ; what happens?\n",
			key:    "image/png",
			id:     "org.kde.gwenview.desktop",
			want:   "[Added Associations]\nimage/png=org.kde.gwenview.desktop;gwenview.desktop ; what happens?\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := mustWrite(t, fp(t.TempDir(), "mimeapps.list"), tc.before, 0o644)
			d := mustLoad(t, path)
			d.AddToList(SectionAdded, tc.key, tc.id)
			if got := string(d.Encode()); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

// TestMultiValueNotTruncated is F23's Mimic bug: replacing one key must not
// collapse the ";-chain" of another, and the value we read must be lossless.
func TestMultiValueNotTruncated(t *testing.T) {
	path := testdata(t, "mimeapps-multi-value.list")
	d := mustLoad(t, path)

	raw, ok := d.Get(SectionDefaults, "text/html")
	if !ok {
		t.Fatal("text/html not found")
	}
	if raw != "a.desktop;b.desktop;" {
		t.Errorf("raw value = %q, want the lossless list (F8)", raw)
	}
	if got := d.Keys(SectionAdded); len(got) != 1 || got[0] != "text/html" {
		t.Errorf("added keys = %v", got)
	}

	d.Set(SectionDefaults, "text/plain", "kate.desktop")
	if v, _ := d.Get(SectionDefaults, "text/html"); v != "a.desktop;b.desktop;" {
		t.Errorf("untouched multi-value line became %q", v)
	}
	if v, _ := d.Get(SectionAdded, "text/html"); v != "firefox.desktop;chromium.desktop;org.kde.kate.desktop;" {
		t.Errorf("untouched added list became %q", v)
	}
	// Replacing a multi-value default is a VISIBLE change: the new value is a
	// single id, and the dropped ids are listed in the preview (plan.go).
	d.Set(SectionDefaults, "text/html", "kate.desktop")
	if v, _ := d.Get(SectionDefaults, "text/html"); v != "kate.desktop" {
		t.Errorf("set value = %q", v)
	}
	if !strings.Contains(string(d.Encode()), "text/html=kate.desktop\n") {
		t.Errorf("line not written:\n%s", d.Encode())
	}
}

// TestCaseInsensitiveKeyMatchWritesOneLine is D17: the lookup is on the
// normalised type, the write touches one line, and the other line — including
// its odd casing — is untouched.
func TestCaseInsensitiveKeyMatchWritesOneLine(t *testing.T) {
	path := testdata(t, "mimeapps-mixed-case-keys.list")
	d := mustLoad(t, path)

	// Both spellings normalise to text/html; the first line wins, like Merge.
	if v, ok := d.Get(SectionDefaults, "text/HTML"); !ok || v != "firefox.desktop" {
		t.Fatalf("Get(text/HTML) = %q,%v", v, ok)
	}
	if v, ok := d.Get(SectionDefaults, "text/html"); !ok || v != "firefox.desktop" {
		t.Fatalf("Get(text/html) = %q,%v (expected the first line, normalised compare)", v, ok)
	}

	before := string(d.Encode())
	d.Set(SectionDefaults, "text/html", "brave.desktop")
	after := string(d.Encode())

	if strings.Count(after, "brave.desktop") != 1 {
		t.Errorf("more than one line changed:\n%s", diffLines([]byte(before), []byte(after)))
	}
	if !strings.Contains(after, "text/html=chromium.desktop\n") {
		t.Errorf("the line we did not touch was re-cased or rewritten:\n%s", diffLines([]byte(before), []byte(after)))
	}
	// The line we DO write is written canonically (D17).
	if !strings.Contains(after, "text/html=brave.desktop\n") {
		t.Errorf("the touched line kept a non-normalised spelling:\n%s", after)
	}
	if strings.Count(after, "\n") != strings.Count(before, "\n") {
		t.Errorf("line count changed:\n%s", diffLines([]byte(before), []byte(after)))
	}
}

// TestDeleteLastDefaultRemovesTheLine is F23: deleting the last entry of a
// section was a silent no-op in a competitor. Here the line goes and the header
// stays (no churn), and IsNoop/Delete both report the truth.
func TestDeleteLastDefaultRemovesTheLine(t *testing.T) {
	path := mustWrite(t, fp(t.TempDir(), "mimeapps.list"),
		"[Default Applications]\ntext/plain=org.kde.kate.desktop\n", 0o644)
	d := mustLoad(t, path)
	if !d.Delete(SectionDefaults, "text/plain") {
		t.Fatal("Delete reported nothing to do")
	}
	got := string(d.Encode())
	want := "[Default Applications]\n"
	if got != want {
		t.Fatalf("got %q want %q (the header stays, the line must be gone)", got, want)
	}
	if d.Delete(SectionDefaults, "text/plain") {
		t.Error("deleting a key that is not there reported success")
	}

	// The last key of a section that has other neighbours: only that line goes.
	path2 := mustWrite(t, fp(t.TempDir(), "two.list"),
		"[Default Applications]\ntext/plain=a.desktop\ntext/html=b.desktop\n", 0o644)
	d2 := mustLoad(t, path2)
	d2.Delete(SectionDefaults, "text/plain")
	if got, want := string(d2.Encode()), "[Default Applications]\ntext/html=b.desktop\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

// TestUnsetNeverTouchesUntypedKeys is the "only the types in the plan" rule at
// document level: comments, other keys, other sections and the mode all stay.
func TestUnsetNeverTouchesUntypedKeys(t *testing.T) {
	path := mustWrite(t, fp(t.TempDir(), "mimeapps.list"),
		strings.ReplaceAll(string(readTestdata(t, "mimeapps-comments.list")), "\r\n", "\n"), 0o600)
	before := readTestdata(t, "mimeapps-comments.list")

	d := mustLoad(t, path)
	if !d.Delete(SectionDefaults, "text/x-shellscript") {
		t.Fatal("nothing deleted")
	}
	after := d.Encode()
	if strings.Contains(string(after), "text/x-shellscript") {
		t.Error("the deleted key is still there")
	}
	if n, want := strings.Count(string(after), "#"), strings.Count(string(before), "#"); n != want {
		t.Errorf("comment count moved from %d to %d", want, n)
	}
	for _, keep := range []string{"org.kde.kwrite.desktop;org.kde.kate.desktop;", "text/plain =org.kde.kate.desktop", "image/png=org.kde.gwenview.desktop"} {
		if !strings.Contains(string(after), keep) {
			t.Errorf("lost %q:\n%s", keep, diffLines(before, after))
		}
	}
	t.Logf("%s", diffLines(before, after))
}

// TestUnknownGroupPreserved: an unknown group and a key before any header are
// kept verbatim and never interpreted.
func TestUnknownGroupPreserved(t *testing.T) {
	path := testdata(t, "mimeapps-unknown-group.list")
	d := mustLoad(t, path)
	d.Set(SectionDefaults, "text/plain", "new.desktop")
	out := string(d.Encode())
	for _, keep := range []string{"text/plain=orphan.desktop", "[X-Foo-Experiment]", "text/plain=whatever.desktop"} {
		if !strings.Contains(out, keep) {
			t.Errorf("lost %q:\n%s", keep, out)
		}
	}
	// The orphan key before any header is not part of [Default Applications].
	if v, _ := d.Get(SectionDefaults, "text/plain"); v != "new.desktop" {
		t.Errorf("the ungrouped key was matched as a default: %q", v)
	}
	if got := d.Keys(""); len(got) != 1 || got[0] != "text/plain" {
		t.Errorf("ungrouped keys = %v", got)
	}
}

// TestInlineCommentNotAnAssociation is F23 verbatim: "image/png=gwenview.desktop
// ; what happens?" must parse to ONE id, never two.
func TestInlineCommentNotAnAssociation(t *testing.T) {
	path := testdata(t, "mimeapps-inline-comment.list")
	d := mustLoad(t, path)
	v, ok := d.Lookup(SectionAdded, "image/png")
	if !ok {
		t.Fatal("image/png missing")
	}
	if len(v.IDs) != 1 || v.IDs[0] != "gwenview.desktop" {
		t.Errorf("ids = %q, want exactly [gwenview.desktop]", v.IDs)
	}
	if v.Raw != "gwenview.desktop ; what happens?" {
		t.Errorf("raw = %q, want the verbatim value (F8)", v.Raw)
	}
}

// TestCRLFPreservedAndNewLinesMatch checks that a line we add to a CRLF file is
// CRLF too, and that a LF file stays LF.
func TestCRLFPreservedAndNewLinesMatch(t *testing.T) {
	path := testdata(t, "mimeapps-crlf.list")
	d := mustLoad(t, path)
	d.Set(SectionDefaults, "text/html", "firefox.desktop")
	out := d.Encode()
	if !bytes.Contains(out, []byte("text/html=firefox.desktop\r\n")) {
		t.Errorf("new line is not CRLF: %q", showBytes(out))
	}
	if !bytes.Contains(out, []byte("[Default Applications]\r\n")) {
		t.Errorf("existing CRLF lost: %q", showBytes(out))
	}
}

// TestNoTrailingNewlinePreserved is the -nolastnl fixture: an untouched
// re-encode adds nothing, and an appended line does not silently add one either.
func TestNoTrailingNewlinePreserved(t *testing.T) {
	raw := readTestdata(t, "mimeapps-nolastnl.list")
	if bytes.HasSuffix(raw, []byte("\n")) {
		t.Fatal("fixture grew a trailing newline")
	}
	d := mustLoad(t, testdata(t, "mimeapps-nolastnl.list"))
	if !bytes.Equal(d.Encode(), raw) {
		t.Fatalf("identity broken: %q", showBytes(d.Encode()))
	}
	d.Set(SectionDefaults, "text/html", "firefox.desktop")
	out := d.Encode()
	if bytes.HasSuffix(out, []byte("\n")) {
		t.Errorf("we added a trailing newline the file never had: %q", showBytes(out))
	}
	if !strings.HasSuffix(string(out), "text/html=firefox.desktop") {
		t.Errorf("new line missing: %q", showBytes(out))
	}
	if !strings.Contains(string(out), "text/plain=org.kde.kate.desktop\ntext/html=firefox.desktop") {
		t.Errorf("the previously last line was not terminated before the new one: %q", showBytes(out))
	}
}

// TestSectionsAndKeys covers the introspection the UI needs.
func TestSectionsAndKeys(t *testing.T) {
	d := mustLoad(t, testdata(t, "golden-mimeapps-firefox.list"))
	got := d.groups()
	if len(got) != 2 || got[0] != SectionAdded || got[1] != SectionDefaults {
		t.Fatalf("groups = %q, want [Added Associations] then [Default Applications] (F3)", got)
	}
	secs := d.sections()
	if len(secs) != 2 || secs[0].Line != 0 {
		t.Fatalf("sections = %+v", secs)
	}
	if len(secs[1].Keys) != 8 {
		t.Errorf("default section has %d keys, want 8", len(secs[1].Keys))
	}
	if v, ok := d.Lookup(SectionDefaults, "text/plain"); !ok || v.Raw != "org.kde.kate.desktop" || v.Term {
		t.Errorf("text/plain = %+v", v)
	}
	if v, ok := d.Lookup(SectionAdded, "text/plain"); !ok || !v.Term || len(v.IDs) != 2 {
		t.Errorf("added text/plain = %+v (F3: list values end with ';')", v)
	}
	if len(d.lines) != 20 {
		t.Errorf("lines = %d, want 20 (nothing may be dropped)", len(d.lines))
	}
}

// TestMissingToleratesAbsentFile covers the write-to-a-fresh-directory path.
func TestMissingToleratesAbsentFile(t *testing.T) {
	p := fp(t.TempDir(), "sub", "mimeapps.list")
	d, err := Missing(p, 0o600)
	if err != nil {
		t.Fatalf("Missing: %v", err)
	}
	if d.exists() {
		t.Error("exists() true for a file that is not there")
	}
	if len(d.Encode()) != 0 {
		t.Errorf("empty document encoded %q", d.Encode())
	}
	if _, err := Load(p); err == nil {
		t.Error("Load must report a missing file")
	}
}

// TestLooksLikeIDIsTheTolerantReadMatcher pins the deliberate gap between the
// two id questions: this matcher only decides whether a token already in a
// registry value is a list member (so the rest of the line survives byte-exact,
// F23), NOT whether zen-def would write such a name. The writing rule is the
// strict desktop.IsID, which refuses the first group below.
func TestLooksLikeIDIsTheTolerantReadMatcher(t *testing.T) {
	tolerantOnly := []string{
		"org.kde.kate",    // no .desktop suffix: a real value, never a file name
		"a/b.desktop",     // a separator: kept as text, refused by the writer
		"Firefox.Desktop", // the suffix is case-sensitive to the writer
	}
	for _, s := range tolerantOnly {
		if !looksLikeID(s) {
			t.Errorf("looksLikeID(%q) = false; the read side must recognise what a hand-edited registry holds", s)
		}
		if !strictIDRefuses(s) {
			t.Errorf("the writer also accepts %q, so this test no longer shows the gap", s)
		}
	}
	both := []string{"kate.desktop", "org.kde.kate.desktop", "Foo.Bar.desktop", "x-1_2.desktop"}
	for _, s := range both {
		if !looksLikeID(s) || !strictIDRefuses(s) == false {
			t.Errorf("%q: both predicates should accept it", s)
		}
	}
	for _, s := range []string{"", "no dot here", "a;b", "a=b", "a b", "x[1]", "tab\tx.desktop"} {
		if looksLikeID(s) {
			t.Errorf("looksLikeID(%q) = true; blanks and list/comment punctuation are not an id", s)
		}
	}
}

// strictIDRefuses is the writing rule (desktop.IsID), spelled here without
// importing internal/desktop: mimeapps must not depend on the renderer.
func strictIDRefuses(s string) bool {
	if !strings.HasSuffix(s, ".desktop") {
		return true
	}
	stem := strings.TrimSuffix(s, ".desktop")
	if strings.Trim(stem, ".") == "" {
		return true
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
		default:
			return true
		}
	}
	return false
}
