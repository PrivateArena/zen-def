package mime

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"zen-def/internal/xdg"
)

// ----------------------------------------------------------------- helpers ---

// fixtureDir is the checked-in excerpt of the real shared-mime-info flat files.
func fixtureDir(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "testdata", "fdo-mini"))
	if err != nil {
		t.Fatalf("fixture path: %v", err)
	}
	if !isDir(p) {
		t.Fatalf("fixture %s is missing", p)
	}
	return p
}

// legacyFixtureDir is the same rules with the legacy "type:glob" file and no
// globs2, no types, no aliases, no subclasses.
func legacyFixtureDir(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "testdata", "fdo-mini-legacy"))
	if err != nil {
		t.Fatalf("fixture path: %v", err)
	}
	if !isDir(p) {
		t.Fatalf("fixture %s is missing", p)
	}
	return p
}

func loadFixture(t *testing.T, x Extra) *DB {
	t.Helper()
	d, rep := loadDirs([]string{fixtureDir(t)}, x)
	if rep.Skipped != 0 {
		t.Fatalf("the fixture must parse cleanly, skipped %d lines: %v", rep.Skipped, rep.BadLines)
	}
	if len(rep.Missing) != 0 {
		t.Fatalf("the fixture must be complete, missing: %v", rep.Missing)
	}
	return d
}

// mustFile writes a fixture file, creating the directories it needs. Test-only:
// the single-writer gate excludes _test.go on purpose (same pattern as
// internal/xdg).
func mustFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// copyTree copies a fixture directory under a new root, which is how the tests
// get a real xdg.Env (and a writable copy) instead of a stubbed one.
func copyTree(t *testing.T, from, to string) {
	t.Helper()
	des, err := os.ReadDir(from)
	if err != nil {
		t.Fatalf("read %s: %v", from, err)
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", to, err)
	}
	for _, de := range des {
		src, dst := filepath.Join(from, de.Name()), filepath.Join(to, de.Name())
		if de.IsDir() {
			copyTree(t, src, dst)
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("read %s: %v", src, err)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatalf("write %s: %v", dst, err)
		}
	}
}

// fixtureEnv is a real xdg.Env over a real (temporary) filesystem: the checked-in
// fixture becomes the SYSTEM mime directory and userFiles are written into the
// USER one, so Load walks the code path the shipped app uses, user-first.
func fixtureEnv(t *testing.T, userFiles map[string]string) (xdg.Env, string) {
	t.Helper()
	root := t.TempDir()
	copyTree(t, fixtureDir(t), filepath.Join(root, "usr", "share", "mime"))
	for name, content := range userFiles {
		mustFile(t, filepath.Join(root, "home", "u", ".local", "share", "mime", name), content)
	}
	e := xdg.FromEnvLookup(func(string) string { return "" }, "/home/u", nil)
	e.Root = root
	return e, root
}

func findEntry(all []Entry, want Type) (Entry, bool) {
	for _, e := range all {
		if e.Type == want {
			return e, true
		}
	}
	return Entry{}, false
}

func containsType(list []Type, want Type) bool {
	for _, t := range list {
		if t == want {
			return true
		}
	}
	return false
}

// --------------------------------------------------------------- universe ---

// TestFixtureDatabaseSize is where the SIZE expectations live: the checked-in
// fixture is byte-stable, so 41 types and 25 glob rules are facts the parser
// may be graded against — unlike the host's /usr/share/mime, which is whatever
// the distro felt like shipping (see TestLoadRealSystemDBPerformance, which
// only requires a clean parse and logs the sizes it found).
func TestFixtureDatabaseSize(t *testing.T) {
	d, rep := loadDirs([]string{fixtureDir(t)}, Extra{})
	if rep.Skipped != 0 {
		t.Fatalf("the fixture must parse cleanly, skipped %d lines: %v", rep.Skipped, rep.BadLines)
	}
	if rep.Types != 41 {
		t.Errorf("fixture universe = %d types, want 41 (a fixture edit must update this number)", rep.Types)
	}
	if rep.Globs != 25 {
		t.Errorf("fixture glob rules = %d, want 25 (a fixture edit must update this number)", rep.Globs)
	}
	if n := len(d.All()); n != rep.Types {
		t.Errorf("All() = %d rows, Report says %d types", n, rep.Types)
	}
}

// TestUniverseIncludesSchemes is F9: shared-mime-info has never heard of
// x-scheme-handler/* (grep -c x-scheme-handler /usr/share/mime/types is 0 on
// this box, and the fixture copies that absence), so the universe has to add
// the handlers real .desktop files declare — otherwise T1 has no row to click.
func TestUniverseIncludesSchemes(t *testing.T) {
	d := loadFixture(t, Extra{})

	if _, err := os.Stat(filepath.Join(fixtureDir(t), "types")); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(fixtureDir(t), "types"))
	if err != nil {
		t.Fatalf("read fixture types: %v", err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue // the fixture comments about the absence; only data counts
		}
		if strings.Contains(line, SchemePrefix) {
			t.Fatal("the fixture must NOT ship scheme handlers, that is the point of F9")
		}
	}

	all := d.All()
	for _, want := range []Type{SchemePrefix + "http", SchemePrefix + "https", SchemePrefix + "mailto"} {
		e, ok := findEntry(all, want)
		if !ok {
			t.Errorf("%s is not in the universe", want)
			continue
		}
		if e.Status != SchemeOnly {
			t.Errorf("%s status = %s, want scheme-only", want, e.Status)
		}
	}
	if n := len(builtinSchemes); n < 12 {
		t.Errorf("builtinSchemes shrank to %d entries", n)
	}
	for _, s := range builtinSchemes {
		if !d.Known(s) {
			continue // scheme handlers are deliberately NOT "known"
		}
		t.Errorf("Known(%s) = true; a scheme handler is not shared-mime-info knowledge", s)
	}
	// A scheme the box never heard of and that is not on the list is still a
	// type the user can be shown, once a registry names it.
	if got := d.Status(SchemePrefix + "zzz-niche"); got != UnknownToSystem {
		t.Errorf("Status of an unlisted scheme = %s, want unknown-to-system", got)
	}
}

// TestUniverseIncludesRegistryKeys is F23: Mimic built its list out of
// mimeinfo.cache + MimeType= + [Added Associations] and orphaned every key that
// only exists in [Default Applications]. Here those keys are first-class rows:
// listable, and writable because Entry.Type is the normalised form.
func TestUniverseIncludesRegistryKeys(t *testing.T) {
	x := Extra{
		RegistryKeys: []Type{
			"application/x-portable-firefox", // [Added Associations] only
			"no-slash-not-a-type",            // garbage on purpose
			"two/slash/not-a-type",           // garbage on purpose
			"application/x-only-in-defaults", // [Default Applications] only
			"text/HTML",                      // F23: another tool's casing
			"x-scheme-handler/https",         // already a built-in scheme
		},
		AppTypes: []Type{
			"application/x-app-declared", // from a .desktop MimeType=
			"application/x-both-seeded",  // registry AND apps
		},
	}
	x.RegistryKeys = append(x.RegistryKeys, "application/x-both-seeded")

	e, _ := fixtureEnv(t, nil)
	d, rep := Load(e, x)
	if rep.Skipped == 0 {
		t.Error("the malformed registry key should have been rejected somewhere: it is not a type")
	}

	all := d.All()
	for _, want := range []Type{
		"application/x-portable-firefox",
		"application/x-only-in-defaults",
		"text/html",
		"application/x-app-declared",
		"application/x-both-seeded",
	} {
		if _, ok := findEntry(all, want); !ok {
			t.Errorf("%s missing from the universe: %v", want, all)
		}
	}
	for _, junk := range []Type{"no-slash-not-a-type", "two/slash/not-a-type"} {
		if _, ok := findEntry(all, junk); ok {
			t.Errorf("%q is not a MIME type and must not be a row", junk)
		}
	}
	if rep.Skipped < 2 {
		t.Errorf("Report.Skipped = %d, want the two junk seeds counted (%v)", rep.Skipped, rep.BadLines)
	}

	// The F23 casing case: one row, normalised key, first-seen display. The
	// system says "text/html" first, so that is what the UI prints, while the
	// registry's "text/HTML" is what we compare and write.
	html, ok := findEntry(all, "text/html")
	if !ok {
		t.Fatal("text/html missing")
	}
	if html.Display != "text/html" {
		t.Errorf("Display = %q, want the first-seen system spelling", html.Display)
	}
	if got := d.Status("text/HTML"); got != Known {
		t.Errorf("Status(text/HTML) = %s, want known (the seed must not hide system knowledge)", got)
	}

	// Provenance distinguishes the seeds.
	if got := d.Status("application/x-app-declared"); got != FromAppsOnly {
		t.Errorf("Status(app-declared) = %s, want apps-only", got)
	}
	if got := d.Status("application/x-both-seeded"); got != FromRegistryOnly {
		t.Errorf("Status(both-seeded) = %s, want registry-only (registry is seeded first)", got)
	}
	if got := d.Status("x-scheme-handler/https"); got != SchemeOnly {
		t.Errorf("Status(https seed) = %s, want scheme-only", got)
	}
	// A registry-only key must still be usable by the rest of the UI.
	if d.Nickname("application/x-only-in-defaults") == "" {
		t.Error("Nickname of a registry-only key is empty")
	}
	if d.Known("application/x-only-in-defaults") {
		t.Error("a registry-only key must not report itself as shared-mime-info knowledge")
	}
}

// TestNormalizeComparesLowercaseOnly: Normalize is the only comparison form
// (plan §5.2). Every API takes any spelling.
func TestNormalizeComparesLowercaseOnly(t *testing.T) {
	if got := Normalize("  Text/HTML\n"); got != "text/html" {
		t.Errorf("Normalize = %q, want text/html", got)
	}
	d := loadFixture(t, Extra{})
	if d.Normalize("IMAGE/PNG") != "image/png" {
		t.Error("(DB).Normalize disagrees with the package function")
	}

	// One type, four spellings, one row.
	for _, s := range []Type{"Text/HTML", "text/HTML", " TEXT/Html", "text/html"} {
		if got := d.Status(s); got != Known {
			t.Errorf("Status(%q) = %s, want known", s, got)
		}
		if got := d.Nickname(s); got != d.Nickname("text/html") {
			t.Errorf("Nickname(%q) = %q, want %q", s, got, d.Nickname("text/html"))
		}
		if exts := d.ExtensionsOf(s); len(exts) == 0 {
			t.Errorf("ExtensionsOf(%q) is empty", s)
		}
		if _, _, ok := d.matchName("a.HtM"); !ok {
			t.Error("matchName is case-insensitive for a non-:cs rule")
		}
	}

	// The universe is deduplicated by the normalised form.
	seen := map[Type]bool{}
	for _, e := range d.All() {
		if e.Type != Normalize(e.Type) {
			t.Errorf("universe row %q is not normalised", e.Type)
		}
		if seen[e.Type] {
			t.Errorf("universe row %q appears twice", e.Type)
		}
		seen[e.Type] = true
	}
}

// TestUnknownTypeIsStillDisplayable is the rule selectdefaultapplication
// learned from QMimeDatabase::isValid(): a valid type that the system does not
// know is shown and writable, never dropped.
func TestUnknownTypeIsStillDisplayable(t *testing.T) {
	d := loadFixture(t, Extra{RegistryKeys: []Type{"application/x-zen-portable-app"}})

	const odd = "application/x-zen-portable-app"
	if got := d.Status(odd); got != FromRegistryOnly {
		t.Errorf("Status = %s, want registry-only", got)
	}
	if got := d.Status("model/x-something-nobody-has"); got != UnknownToSystem {
		t.Errorf("Status of an untouched type = %s, want unknown-to-system", got)
	}
	if d.Known(odd) {
		t.Error("Known must be false for a type shared-mime-info never saw")
	}
	if got := d.Nickname(odd); got != "x-zen-portable-app" {
		t.Errorf("Nickname = %q, want the subtype", got)
	}
	if got := d.Ancestry(odd); got != nil {
		t.Errorf("Ancestry = %v, want nothing", got)
	}
	if _, ok := findEntry(d.All(), odd); !ok {
		t.Error("a seeded type must be listable")
	}
	// Garbage, by contrast, is rejected at the door: it is not a type.
	d.add("no slash here", srcRegistry)
	if _, ok := findEntry(d.All(), "no slash here"); ok {
		t.Error("a name without a slash entered the universe")
	}
}

// ---------------------------------------------------------------- nickname ---

// TestNicknameAndStatusKinds pins the label rules and every Status value.
func TestNicknameAndStatusKinds(t *testing.T) {
	d := loadFixture(t, Extra{
		RegistryKeys: []Type{"application/x-only-default"},
		AppTypes:     []Type{"application/x-app-only"},
	})

	cases := []struct {
		in   Type
		want string
	}{
		{"application/pdf", "pdf"},
		{"text/html", "html"},  // the extension the subtype is named after
		{"image/jpeg", "jpeg"}, // unique to it, and the subtype's own name
		{"text/plain", "txt"},
		{"application/x-pcapng", ""}, // not in the fixture; exercises the fallback
		{"x-scheme-handler/https", "https link"},
		{"x-scheme-handler/mailto", "mailto"},
		{"x-scheme-handler/magnet", "magnet link"},
		{"image/vnd.mozilla.apng", d.Nickname("image/apng")}, // alias -> target
		{"text/x-c", "x-c"},                                  // no extension, no description yet
		{"application/x-only-default", "x-only-default"},
	}
	for _, c := range cases {
		got := d.Nickname(c.in)
		if c.want == "" {
			if got == "" {
				t.Errorf("Nickname(%s) is empty", c.in)
			}
			continue
		}
		if got != c.want {
			t.Errorf("Nickname(%s) = %q, want %q", c.in, got, c.want)
		}
	}

	// Nickname never returns "" — not even for nonsense.
	for _, s := range []Type{"", "/", "text/", "  ", "application/x-only-default"} {
		if d.Nickname(s) == "" {
			t.Errorf("Nickname(%q) is empty", s)
		}
	}

	want := map[Type]Status{
		"text/plain":                 Known,
		"image/vnd.mozilla.apng":     Alias,
		"x-scheme-handler/https":     SchemeOnly,
		"application/x-only-default": FromRegistryOnly,
		"application/x-app-only":     FromAppsOnly,
		"application/x-not-seeded":   UnknownToSystem,
	}
	for ty, st := range want {
		if got := d.Status(ty); got != st {
			t.Errorf("Status(%s) = %s, want %s", ty, got, st)
		}
		if st.String() == "" {
			t.Errorf("Status %d has no name", st)
		}
	}
}

// --------------------------------------------------------------- ancestry ---

// TestAncestryCycleGuard: subclasses is a DAG-ish file whose parents may be
// missing, repeated or circular. Ancestry must terminate, cap its depth and
// still walk a multi-parent chain.
func TestAncestryCycleGuard(t *testing.T) {
	d := loadFixture(t, Extra{})

	// text/x-chdr -> text/x-csrc -> {text/x-c++src, text/x-objcsrc}
	got := d.Ancestry("text/x-chdr")
	wantHead := []Type{"text/x-csrc"}
	if len(got) < 3 || !containsType(got[:len(wantHead)], wantHead[0]) {
		t.Fatalf("Ancestry(text/x-chdr) = %v, want text/x-csrc first", got)
	}
	if !containsType(got, "text/x-c++src") || !containsType(got, "text/x-objcsrc") {
		t.Errorf("Ancestry(text/x-chdr) = %v, want both grandparents", got)
	}
	for _, a := range got {
		if a == "text/x-chdr" {
			t.Error("Ancestry returned the type itself")
		}
	}
	// A parent outside the database is still reported (it is a real fact from
	// the file), and the walk does not stop there.
	if anc := d.Ancestry("video/3gpp"); !containsType(anc, "video/mp4") {
		t.Errorf("Ancestry(video/3gpp) = %v, want the out-of-database parent video/mp4", anc)
	}

	// A cycle, a self-loop and a chain deeper than the cap.
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("# cycle + self loop + deep chain\n")
	b.WriteString("text/x-a text/x-b\ntext/x-b text/x-a\ntext/x-c text/x-c\n")
	for i := 0; i < 30; i++ {
		b.WriteString("text/x-")
		b.WriteString(two(i))
		b.WriteString(" text/x-")
		b.WriteString(two(i + 1))
		b.WriteString("\n")
	}
	mustFile(t, filepath.Join(dir, "subclasses"), b.String())
	cyc, rep := loadDirs([]string{dir}, Extra{})
	if rep.Skipped != 0 {
		t.Fatalf("cycle fixture skipped lines: %v", rep.BadLines)
	}
	if got := cyc.Ancestry("text/x-a"); len(got) != 1 || got[0] != "text/x-b" {
		t.Errorf("Ancestry(text/x-a) = %v, want exactly [text/x-b] (the cycle must not repeat)", got)
	}
	if got := cyc.Ancestry("text/x-c"); len(got) != 0 {
		t.Errorf("Ancestry of a self-loop = %v, want nothing", got)
	}
	deep := cyc.Ancestry("text/x-00")
	if len(deep) > 12 {
		t.Errorf("Ancestry depth = %d, want the cap of 12", len(deep))
	}
	if len(deep) != 12 {
		t.Errorf("Ancestry depth = %d, want the cap to bite on a 30-link chain", len(deep))
	}
	// Ancestry of an unknown type is empty, not a panic.
	if got := cyc.Ancestry("application/x-nothing-here"); got != nil {
		t.Errorf("Ancestry of an unknown type = %v", got)
	}
}

func two(i int) string {
	if i < 10 {
		return "0" + string(rune('0'+i))
	}
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}

// ------------------------------------------------------------- extensions ---

func TestExtensionsAndAliases(t *testing.T) {
	d := loadFixture(t, Extra{})

	// "*.JPG" and "*.jpg" collapse into one extension, and the subtype's own
	// name comes first.
	if got := d.ExtensionsOf("image/jpeg"); len(got) == 0 || got[0] != "jpeg" {
		t.Errorf("ExtensionsOf(image/jpeg) = %v, want jpeg first", got)
	}
	for _, e := range d.ExtensionsOf("image/jpeg") {
		if strings.ContainsAny(e, ".*") {
			t.Errorf("extension %q is not a bare extension", e)
		}
	}
	// A pattern that is not an extension must not create one.
	if got := d.ExtensionsOf("application/x-sharedlib"); len(got) != 0 {
		t.Errorf("ExtensionsOf(x-sharedlib) = %v, want none (*.so.[0-9]* is a pattern)", got)
	}
	// Scheme handlers have no extension.
	if got := d.ExtensionsOf("x-scheme-handler/https"); got != nil {
		t.Errorf("ExtensionsOf(https) = %v, want none", got)
	}
	// An alias reports the target's extensions.
	if got := d.ExtensionsOf("image/vnd.mozilla.apng"); len(got) == 0 {
		t.Error("ExtensionsOf(alias) should resolve to the target")
	}
	// The returned slice is a copy.
	a := d.ExtensionsOf("text/html")
	if len(a) > 0 {
		a[0] = "zzz"
		if d.ExtensionsOf("text/html")[0] == "zzz" {
			t.Error("ExtensionsOf handed out the internal slice")
		}
	}

	if got := d.AliasesOf("image/apng"); !containsType(got, "image/vnd.mozilla.apng") {
		t.Errorf("AliasesOf(image/apng) = %v", got)
	}
	if got := d.AliasesOf("IMAGE/VND.MOZILLA.APNG"); !containsType(got, "image/vnd.mozilla.apng") {
		t.Errorf("AliasesOf(alias itself) = %v, want the same list as the target", got)
	}
	if got := d.AliasesOf("text/plain"); len(got) != 0 {
		t.Errorf("AliasesOf(text/plain) = %v, want none", got)
	}
	// Alias sources are resolvable but not rows: the UI must not show two
	// editable types for one thing.
	if _, ok := findEntry(d.All(), "image/vnd.mozilla.apng"); ok {
		t.Error("an alias source is listed as its own row")
	}
	if !d.Known("image/vnd.mozilla.apng") {
		t.Error("an alias must resolve to something Known")
	}
}

// ------------------------------------------------------------------ search ---

// TestSearchTieringTopTen is the plan §6 step-2 search test: tiers, not fuzzy
// magic, and a 10-deep list.
func TestSearchTieringTopTen(t *testing.T) {
	d := loadFixture(t, Extra{})

	// A whole-word hit must beat a substring hit. In the real database the
	// substring case is application/x-ns-proxy-autoconfig, whose "conf" sits
	// inside "autoconfig"; text/x-conf is the word hit.
	hits := d.Search("conf", 10)
	if len(hits) < 2 {
		t.Fatalf("Search(conf) = %v, want both the word hit and the substring hit", hits)
	}
	if hits[0].Type != "text/x-conf" {
		t.Errorf("Search(conf)[0] = %s, want text/x-conf", hits[0].Type)
	}
	for i, h := range hits {
		if h.Type == "application/x-ns-proxy-autoconfig" && i == 0 {
			t.Error("the substring hit outranked the word hit")
		}
	}
	word, sub := -1, -1
	for i, h := range hits {
		switch h.Type {
		case "text/x-conf":
			word = i
		case "application/x-ns-proxy-autoconfig":
			sub = i
		}
	}
	if !(word >= 0 && sub > word) {
		t.Errorf("order = %v, want text/x-conf above the autoconfig substring hit", types(hits))
	}

	// "c" must surface text/x-c, not bury it under text/x-csrc and
	// text/x-c++src, which only START with it.
	hits = d.Search("c", 10)
	if len(hits) == 0 {
		t.Fatal("Search(c) found nothing")
	}
	if hits[0].Type != "text/x-c" {
		t.Errorf("Search(c)[0] = %s, want text/x-c, got %v", hits[0].Type, types(hits))
	}
	found := false
	for i, h := range hits {
		if h.Type == "text/x-c" && i < 3 {
			found = true
		}
	}
	if !found {
		t.Errorf("text/x-c buried in %v", types(hits))
	}

	// A segment-start query keeps every text/* type above everything that only
	// mentions it in its description.
	hits = d.Search("text", 10)
	if len(hits) == 0 {
		t.Fatal("Search(text) found nothing")
	}
	for _, h := range hits {
		if !strings.HasPrefix(string(h.Type), "text/") {
			t.Errorf("Search(text) returned %s, which is not a text/* type", h.Type)
		}
	}
	if _, ok := findEntry(hits, "text/plain"); !ok {
		t.Errorf("Search(text) lost text/plain: %v", types(hits))
	}

	// limit is honoured, an empty query is the whole universe, and a query
	// nothing matches is empty rather than a guess.
	if n := len(d.Search("", 3)); n != 3 {
		t.Errorf("Search(_, 3) returned %d", n)
	}
	if n := len(d.Search("", 0)); n != len(d.All()) {
		t.Errorf("Search with limit 0 returned %d of %d", n, len(d.All()))
	}
	if got := d.Search("qqzzxx", 10); len(got) != 0 {
		t.Errorf("Search(qqzzxx) = %v, want nothing", types(got))
	}
	// Case of the query is irrelevant.
	if a, b := d.Search("PDF", 5), d.Search("pdf", 5); len(a) != len(b) {
		t.Errorf("query case changed the result count")
	}
	if len(d.Search("pdf", 5)) == 0 {
		t.Error("Search(pdf) found nothing: the extension is the label users type")
	}
}

func types(es []Entry) []Type {
	out := make([]Type, len(es))
	for i, e := range es {
		out[i] = e.Type
	}
	return out
}

// -------------------------------------------------------------- load shape ---

// TestUserMimeDirOverridesSystem is plan §4's read order made visible: the
// user's ~/.local/share/mime beats the system database, which is what both
// GLib and shared-mime-info do, and it happens with no special case — the user
// file is read first, so its rule owns the earlier line number that betterGlob
// breaks ties with.
func TestUserMimeDirOverridesSystem(t *testing.T) {
	// The system fixture says *.pac is application/x-ns-proxy-autoconfig.
	e, root := fixtureEnv(t, map[string]string{
		"globs2": "50:text/plain:*.pac\n",
	})
	d, rep := Load(e, Extra{})
	if rep.Globs < 25 {
		t.Fatalf("the system globs2 was not read: %d rules", rep.Globs)
	}
	if got, _, ok := d.matchName("proxy.pac"); !ok || got != "text/plain" {
		t.Errorf("matchName(proxy.pac) = %q %v, want the user override text/plain", got, ok)
	}
	// The user dir has no types file of its own; the system one still answers.
	if got := d.Status("application/x-ns-proxy-autoconfig"); got != Known {
		t.Errorf("Status = %s, want the system type to stay known", got)
	}
	// And the user file is really the one that won: its path is in Sources
	// before the system path.
	var userSeen, sysSeen bool
	for _, p := range rep.Sources {
		switch {
		case strings.HasPrefix(p, filepath.Join(root, "home")) && strings.HasSuffix(p, "globs2"):
			userSeen = true
		case strings.HasPrefix(p, filepath.Join(root, "usr")) && strings.HasSuffix(p, "globs2"):
			sysSeen = true
		}
	}
	if !userSeen || !sysSeen || strings.Index(strings.Join(rep.Sources, "\n"), filepath.Join(root, "home")) >
		strings.Index(strings.Join(rep.Sources, "\n"), filepath.Join(root, "usr")) {
		t.Errorf("sources are not user-first: %v", rep.Sources)
	}
	// A user packages/ directory overrides the system comment for one type.
	mustFile(t, filepath.Join(root, "home", "u", ".local", "share", "mime", "packages", "mine.xml"),
		`<?xml version="1.0"?><mime-info><mime-type type="text/plain"><comment>My plain text</comment></mime-type></mime-info>`)
	d2, _ := Load(e, Extra{})
	if err := d2.LoadDescriptions(); err != nil {
		t.Fatalf("LoadDescriptions: %v", err)
	}
	if got := d2.Description("text/plain"); got != "My plain text" {
		t.Errorf("Description(text/plain) = %q, want the user comment", got)
	}
	// A type only the user's directory mentions is still a row.
	if got := d2.Status("text/plain"); got != Known {
		t.Errorf("Status(text/plain) = %s", got)
	}
}

// TestMissingGlobs2FallsBack: the portability ladder globs2 -> globs, and what
// the fallback costs (the :cs flag, F6).
func TestMissingGlobs2FallsBack(t *testing.T) {
	d, rep := loadDirs([]string{legacyFixtureDir(t)}, Extra{})

	if !rep.UsedLegacyGlobs {
		t.Error("Report does not say the legacy globs file was used")
	}
	if rep.Globs == 0 {
		t.Fatal("no rules were read from the legacy file")
	}
	if len(rep.Missing) == 0 {
		t.Error("a directory with no types file must report what it lacked")
	}
	// The patterns still work.
	for _, c := range []struct {
		name string
		want Type
	}{
		{"libfoo.so.1", "application/x-sharedlib"},
		{"a.3ds", "application/x-nintendo-3ds-rom"}, // earliest line still wins
		{"meson.build", "text/x-meson"},
		{"a.html", "text/html"},
	} {
		got, _, ok := d.matchName(c.name)
		if !ok || got != c.want {
			t.Errorf("matchName(%q) = %q %v, want %q", c.name, got, ok, c.want)
		}
	}
	// What the missing case flag costs: "*.C" now swallows ".c" files, which is
	// why globs2 exists. Pinned so nobody "simplifies" the :cs handling away.
	if got, _, ok := d.matchName("prog.c"); !ok || got != "text/x-c++src" {
		t.Errorf("legacy fallback matchName(prog.c) = %q %v, want text/x-c++src (no :cs to save us)", got, ok)
	}
	// And with globs2 present, the same name answers correctly.
	full := loadFixture(t, Extra{})
	if got, by, ok := full.matchName("prog.c"); !ok || got != "text/x-csrc" || by != ByGlobCS {
		t.Errorf("globs2 matchName(prog.c) = %q %s %v, want text/x-csrc via the case-sensitive rule", got, by, ok)
	}
}

// TestLoadNeverPanicsOnMissingDirs: a machine where nothing is installed must
// still produce a usable universe (the built-in schemes) and a printable Report.
func TestLoadNeverPanicsOnMissingDirs(t *testing.T) {
	d, rep := loadDirs([]string{
		filepath.Join(t.TempDir(), "does", "not", "exist"),
		legacyFixtureDir(t),
		filepath.Join(t.TempDir(), "also", "missing"),
	}, Extra{})

	if len(rep.Missing) < 2 {
		t.Errorf("Report.Missing = %v, want the two absent directories", rep.Missing)
	}
	for _, s := range builtinSchemes {
		if _, ok := findEntry(d.All(), s); !ok {
			t.Fatalf("the universe lost %s", s)
		}
	}
	// An empty universe source list is still not fatal.
	empty, rep2 := loadDirs(nil, Extra{})
	if len(empty.All()) < len(builtinSchemes) {
		t.Errorf("with no directories at all the universe is %d rows, want at least the %d schemes",
			len(empty.All()), len(builtinSchemes))
	}
	if len(rep2.Missing) != 0 {
		t.Errorf("no directories means nothing to report missing, got %v", rep2.Missing)
	}
}

// TestBuiltinExtsWhenNoGlobFilesAtAll is the third rung of the ladder: no
// globs2, no globs, but the ~40 boring extensions still answer.
func TestBuiltinExtsWhenNoGlobFilesAtAll(t *testing.T) {
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "types"), "text/plain\n")
	d, rep := loadDirs([]string{dir}, Extra{})
	if rep.Globs == 0 {
		t.Fatal("the built-in extension table did not kick in")
	}
	if len(rep.Notes) == 0 {
		t.Error("the ladder step must be surfaced in Report.Notes")
	}
	for _, c := range []struct{ name, want string }{
		{"notes.txt", "text/plain"},
		{"report.pdf", "application/pdf"},
		{"app.desktop", "application/x-desktop"},
	} {
		if got, _, ok := d.matchName(c.name); !ok || got != Type(c.want) {
			t.Errorf("matchName(%q) = %q %v, want %q", c.name, got, ok, c.want)
		}
	}
	// F5: there is deliberately no *.conf rule in the table.
	if got, _, ok := d.matchName("probe.conf"); ok {
		t.Errorf("probe.conf answered %q; F5 says .conf has no glob anywhere", got)
	}
}

// TestBuiltinExtsCarryDefaultWeight is item 7's lock: the synthetic globs2
// line of the fallback ladder spells its weight as defaultWeight (globs.go
// owns the number), not as a copied literal. Change the constant and every
// built-in rule must follow it, or this fails.
func TestBuiltinExtsCarryDefaultWeight(t *testing.T) {
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "types"), "text/plain\n")
	d, rep := loadDirs([]string{dir}, Extra{})
	if rep.Globs == 0 {
		t.Fatal("the built-in extension table did not kick in")
	}
	if len(d.rules) == 0 {
		t.Fatal("no rules to check")
	}
	for _, r := range d.rules {
		if r.weight != defaultWeight {
			t.Fatalf("built-in rule %q carries weight %d, want defaultWeight (%d): "+
				"the synthetic line re-spells the number", r.pattern, r.weight, defaultWeight)
		}
	}
}

// TestGarbageLinesAreCountedNotFatal: short, wrong and unparseable lines are
// skipped and counted, and the good lines still load.
func TestGarbageLinesAreCountedNotFatal(t *testing.T) {
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "types"), "text/plain\n\n   \nnonsense-without-slash\nfoo/bar/baz\n:nope\ntext/html\n")
	mustFile(t, filepath.Join(dir, "globs2"),
		"50:text/plain:*.txt\n"+ // good
			"text/plain:*.md\n"+ // a legacy line inside globs2: tolerated
			"50:text/html:*.html:cs\n"+
			"nope\n"+ // too short
			"x:text/plain\n"+ // weight is not a number and there is no glob
			"50:broken\n"+
			"99:text/plain:*.weird[bad\n") // unterminated class
	mustFile(t, filepath.Join(dir, "aliases"), "text/old text/plain\nbroken-alias-line\n")
	mustFile(t, filepath.Join(dir, "subclasses"), "text/plain text/parent\nlonely\n")

	d, rep := loadDirs([]string{dir}, Extra{})
	if rep.Skipped < 4 {
		t.Errorf("Skipped = %d, want the garbage counted (%v)", rep.Skipped, rep.BadLines)
	}
	if len(rep.BadLines) == 0 {
		t.Error("no BadLines sample")
	}
	if got := d.Status("text/plain"); got != Known {
		t.Errorf("text/plain = %s after garbage", got)
	}
	if got, _, ok := d.matchName("a.md"); !ok || got != "text/plain" {
		t.Errorf("the tolerated legacy line failed: %q %v", got, ok)
	}
	if got, _, ok := d.matchName("a.weird[bad"); ok {
		t.Errorf("a broken pattern matched: %q", got)
	}
	if got := d.Ancestry("text/plain"); !containsType(got, "text/parent") {
		t.Errorf("Ancestry = %v, want the parent from subclasses", got)
	}
}

// TestLookupsTouchNoFiles proves the "no per-lookup os.Stat" rule
// behaviourally: after Load the database is deleted from disk and every query
// still answers the same way.
func TestLookupsTouchNoFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "mime")
	copyTree(t, fixtureDir(t), dir)

	d, _ := loadDirs([]string{dir}, Extra{})
	before := d.Search("conf", 10)
	nick := d.Nickname("application/pdf")
	exts := d.ExtensionsOf("text/html")

	if err := os.RemoveAll(root); err != nil {
		t.Fatalf("remove fixture: %v", err)
	}
	if got := d.Search("conf", 10); len(got) != len(before) {
		t.Fatalf("Search changed after the files vanished: %v vs %v", types(got), types(before))
	}
	if d.Nickname("application/pdf") != nick {
		t.Error("Nickname touched the filesystem")
	}
	if strings.Join(d.ExtensionsOf("text/html"), ",") != strings.Join(exts, ",") {
		t.Error("ExtensionsOf touched the filesystem")
	}
	if _, _, ok := d.matchName("a.pdf"); !ok {
		t.Error("matchName needs the filesystem")
	}
}

// ----------------------------------------------------------- descriptions ---

// TestDescriptionsStreamedOnce: Description is empty until LoadDescriptions,
// the packages directory is optional, and each package file is read once — a
// second call is a no-op, which is what makes calling it from a goroutine
// while the UI polls cheap.
func TestDescriptionsStreamedOnce(t *testing.T) {
	e, root := fixtureEnv(t, nil)
	d, rep := Load(e, Extra{})
	if rep.Types == 0 {
		t.Fatal("nothing loaded")
	}

	if got := d.Description("text/plain"); got != "" {
		t.Errorf("Description before LoadDescriptions = %q, want empty", got)
	}
	if err := d.LoadDescriptions(); err != nil {
		t.Fatalf("LoadDescriptions: %v", err)
	}
	got := d.Description("text/plain")
	// The fixture keeps the real comment, which is "Plain text document"; plan
	// §6 phrases the expectation as "Plain text", so the prefix is the contract.
	if !strings.HasPrefix(got, "Plain text") {
		t.Errorf("Description(text/plain) = %q, want it to start with %q", got, "Plain text")
	}
	if got := d.Description("text/HTML"); got != "HTML document" {
		t.Errorf("Description(text/HTML) = %q, want the C comment of text/html", got)
	}
	if got := d.Description("application/pdf"); got != "PDF document" {
		t.Errorf("Description(application/pdf) = %q", got)
	}
	// Translations are not the default comment.
	if got := d.Description("text/plain"); strings.Contains(got, "простий") {
		t.Errorf("Description picked a translated comment: %q", got)
	}
	// <alias>/<glob> in the XML are ignored: they are not descriptions and the
	// flat files are the authority.
	if _, ok := findEntry(d.All(), "text/html-hp"); ok {
		t.Error("an XML <alias> leaked into the universe")
	}

	// The nickname of a type with no extension follows the comment now.
	if got := d.Nickname("text/x-c"); got != "C source code" {
		t.Errorf("Nickname(text/x-c) = %q, want the description", got)
	}

	// All() and Search() print the label Nickname() returns: one refresh, no
	// second source of truth for the row text the UI shows.
	for _, e := range d.All() {
		if got := d.Nickname(e.Type); got != e.Nickname {
			t.Errorf("All() labels %s %q, Nickname() says %q", e.Type, e.Nickname, got)
		}
	}
	for _, h := range d.Search("c", 10) {
		if got := d.Nickname(h.Type); got != h.Nickname {
			t.Errorf("Search() labels %s %q, Nickname() says %q", h.Type, h.Nickname, got)
		}
	}

	// A second call must not re-read the file: change the file underneath it
	// and the old comment must still be there.
	pkg := filepath.Join(root, "usr", "share", "mime", "packages", "fdo-mini.xml")
	raw, err := os.ReadFile(pkg)
	if err != nil {
		t.Fatalf("read package: %v", err)
	}
	mutated := strings.Replace(string(raw), "<comment>PDF document</comment>", "<comment>CHANGED</comment>", 1)
	if err := os.WriteFile(pkg, []byte(mutated), 0o644); err != nil {
		t.Fatalf("write package: %v", err)
	}
	if err := d.LoadDescriptions(); err != nil {
		t.Fatalf("second LoadDescriptions: %v", err)
	}
	if got := d.Description("application/pdf"); got != "PDF document" {
		t.Errorf("Description changed on the second call: %q", got)
	}
	// ... and a fresh database does see the changed file.
	d2, _ := Load(e, Extra{})
	if err := d2.LoadDescriptions(); err != nil {
		t.Fatalf("LoadDescriptions on the fresh DB: %v", err)
	}
	if got := d2.Description("application/pdf"); got != "CHANGED" {
		t.Errorf("a fresh DB read the same file twice? %q", got)
	}

	// A missing packages/ directory is not fatal, ever.
	nodir, _ := loadDirs([]string{legacyFixtureDir(t)}, Extra{})
	if err := nodir.LoadDescriptions(); err != nil {
		t.Errorf("LoadDescriptions without a packages directory: %v", err)
	}
	if got := nodir.Description("text/plain"); got != "" {
		t.Errorf("Description = %q with no packages directory", got)
	}
}

// TestDescriptionsRaceWithReads is the -race test: the plan calls
// LoadDescriptions from a goroutine while the UI is reading the list, so
// concurrent readers must never see a torn map and the writer must never hold
// a lock across file IO.
func TestDescriptionsRaceWithReads(t *testing.T) {
	e, _ := fixtureEnv(t, nil)
	d, _ := Load(e, Extra{})

	const n = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			for k := 0; k < 200; k++ {
				d.Description("text/plain")
				d.Nickname("text/x-c")
				d.Search("conf", 10)
				d.All()
				d.ExtensionsOf("text/html")
			}
		}(i)
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		if err := d.LoadDescriptions(); err != nil {
			t.Errorf("LoadDescriptions: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		<-start
		_ = d.LoadDescriptions() // concurrent call: first writer wins, no race
	}()
	close(start)
	wg.Wait()

	if got := d.Description("text/plain"); !strings.HasPrefix(got, "Plain text") {
		t.Errorf("after the dust settled Description = %q", got)
	}
	if got := d.Nickname("text/x-c"); got != "C source code" {
		t.Errorf("the index/nickname did not pick up the description: %q", got)
	}
	// The rebuilt index must still rank the description hits correctly.
	if hits := d.Search("configuration", 5); len(hits) == 0 {
		t.Error("a description word is not findable after the index rebuild")
	}
}

// ------------------------------------------------------------------- perf ---

const realMimeTypes = "/usr/share/mime/types"

// skipWithoutSystemDB is the plan's guard: the performance numbers are measured
// on the real shared-mime-info database, and a machine without one skips with a
// message instead of lying.
func skipWithoutSystemDB(t *testing.T) xdg.Env {
	t.Helper()
	if _, err := os.Stat(realMimeTypes); err != nil {
		t.Skipf("no system shared-mime-info (%s): %v", realMimeTypes, err)
	}
	if testing.Short() {
		t.Skip("skipping the real-database measurement in -short mode")
	}
	return xdg.Load()
}

// TestLoadRealSystemDBPerformance: Load + index build under 10 ms.
func TestLoadRealSystemDBPerformance(t *testing.T) {
	e := skipWithoutSystemDB(t)

	const runs = 5
	var times [runs]time.Duration
	var rep Report
	var d *DB
	for i := 0; i < runs; i++ {
		start := time.Now()
		var r Report
		d, r = Load(e, Extra{})
		times[i] = time.Since(start)
		rep = r
	}
	sortDurations(times[:])
	t.Logf("Load(%d types, %d globs) over %d mime dirs: best %v, median %v, worst %v",
		rep.Types, rep.Globs, len(e.MimeDirs()), times[0], times[runs/2], times[runs-1])
	if rep.Skipped != 0 {
		t.Errorf("the real globs2 should parse cleanly, skipped %d: %v", rep.Skipped, rep.BadLines)
	}
	med := times[runs/2]
	if budget := scale(10 * time.Millisecond); med > budget {
		t.Errorf("median Load = %v, want < %v%s", med, budget, raceNote())
	}
	// The SIZE of the host database is not a promise this test may keep: a
	// slim container ships a few hundred types and the assertion would fail
	// for the wrong reason. It is logged, and the real numbers are asserted
	// against the checked-in fixture in TestFixtureDatabaseSize.
	t.Logf("host database: %d types, %d glob rules (size is informational)", rep.Types, rep.Globs)

	// Where the extra rows come from: globs may name types the types file does
	// not list, and the built-in schemes are on top.
	onlyGlobs, fromTypes, schemes := 0, 0, 0
	for _, en := range d.All() {
		e := d.entries[en.Type]
		switch {
		case e.src == srcScheme:
			schemes++
		case e.src&srcGlobs != 0:
			fromTypes++
		case e.src == srcTypes:
			onlyGlobs++
		}
	}
	t.Logf("universe %d = types+glob %d, types-only (no glob) %d, builtin schemes %d",
		rep.Types, fromTypes, onlyGlobs, schemes)

	// The descriptions of the real box must load too (this is the same IO the
	// goroutine does, measured once).
	start := time.Now()
	if err := d.LoadDescriptions(); err != nil {
		t.Fatalf("LoadDescriptions on the real box: %v", err)
	}
	t.Logf("LoadDescriptions over %v: %v", d.dirs, time.Since(start))
	if got := d.Description("text/plain"); !strings.HasPrefix(got, "Plain text") {
		t.Errorf("real Description(text/plain) = %q", got)
	}
	if got := d.Description("x-scheme-handler/https"); got != "" {
		t.Errorf("F9 says the system knows no scheme handler, but it has a comment: %q", got)
	}
}

// TestSearchRealUniversePerformance is the plan §6 measurement: 10 000 searches
// against the real universe, reported in µs and asserted in total.
func TestSearchRealUniversePerformance(t *testing.T) {
	e := skipWithoutSystemDB(t)
	d, rep := Load(e, Extra{})
	if err := d.LoadDescriptions(); err != nil {
		t.Fatalf("LoadDescriptions: %v", err)
	}

	// The mix a Types-tab input box actually sees: what the user has typed
	// after one to seven keystrokes, averaged over the whole typing session.
	// One- and two-byte queries are reported but not asserted: their candidate
	// set is the whole universe by construction (see Search's n-gram index).
	queries := []string{"con", "conf", "confi", "pdf", "text", "systemd", "zz", "htm"}
	start := time.Now()
	hits := 0
	for i := 0; i < 10_000; i++ {
		hits += len(d.Search(queries[i%len(queries)], 10))
	}
	total := time.Since(start)
	t.Logf("universe %d types; 10 000 Search calls in %v (%v avg, %d results total)",
		rep.Types, total, total/10_000, hits)
	if budget := scale(50 * time.Millisecond); total > budget {
		t.Errorf("10 000 Search calls took %v, want < %v%s", total, budget, raceNote())
	}
	for _, q := range []string{"c", "co", "con", "conf", "text", "ma"} {
		start := time.Now()
		for i := 0; i < 1000; i++ {
			d.Search(q, 10)
		}
		t.Logf("  Search(%-5q) %8v / call", q, time.Since(start)/1000)
	}

	// Nickname is a map read, not a walk or a stat.
	start = time.Now()
	var sink string
	for i := 0; i < 10_000; i++ {
		sink += d.Nickname("x-scheme-handler/https")[:0]
	}
	t.Logf("10 000 Nickname calls in %v (%v avg), sink %q", time.Since(start), time.Since(start)/10_000, sink)

	// And the tiering promise on the REAL data: "conf" must lead with a word
	// hit, not with a description that happens to mention it.
	top := d.Search("conf", 10)
	if len(top) == 0 {
		t.Fatal("Search(conf) found nothing on the real database")
	}
	t.Logf("Search(conf) top: %v", types(top))
	for _, h := range top {
		if strings.Contains(string(h.Type), "conf") {
			break
		}
		t.Errorf("Search(conf)[0] = %s has no \"conf\" in its name: %v", h.Type, types(top))
		break
	}
}

// scale relaxes a performance target under -race, where every measurement is
// several times its real cost. The plain (Makefile "test") run asserts the plan's
// numbers exactly.
func scale(d time.Duration) time.Duration {
	if raceEnabled {
		return d * 20
	}
	return d
}

func raceNote() string {
	if raceEnabled {
		return " (race detector active: budget x20)"
	}
	return ""
}

func sortDurations(s []time.Duration) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// ------------------------------------------------------------------ seeds ---

// TestRealSeedsOnThisBox answers the honest question the plan asks: how many of
// the types this box can show come from the registry or from .desktop files
// rather than from shared-mime-info. It reads the real files read-only and
// skips when they are not there.
func TestRealSeedsOnThisBox(t *testing.T) {
	e := skipWithoutSystemDB(t)

	keys := registryKeysOf(t, e.RegistryWriteTarget())
	for _, l := range e.RegistryLayers() {
		keys = append(keys, registryKeysOf(t, l.Path)...)
	}
	apps := appTypesOf(t, e.ApplicationsDirs())

	d, rep := Load(e, Extra{RegistryKeys: keys, AppTypes: apps})
	byStatus := map[Status]int{}
	for _, en := range d.All() {
		byStatus[en.Status]++
	}
	t.Logf("real registry keys %d, .desktop MimeType types %d -> universe %d: known %d, alias %d, scheme-only %d, registry-only %d, apps-only %d, unknown %d",
		len(keys), len(apps), rep.Types,
		byStatus[Known], byStatus[Alias], byStatus[SchemeOnly],
		byStatus[FromRegistryOnly], byStatus[FromAppsOnly], byStatus[UnknownToSystem])

	// F9 again, from the other side: the scheme handlers this box's .desktop
	// files declare are in the universe only because we seeded them.
	if n := byStatus[SchemeOnly]; n == 0 {
		t.Errorf("no scheme-only rows: builtinSchemes did not reach the universe")
	}
}

// registryKeysOf is a deliberately tiny reader: parsing the registry is phase 5's
// job (internal/mimeapps), and importing it here would be the cycle plan §4
// forbids. The test only needs the keys, so it takes the keys.
func registryKeysOf(t *testing.T, path string) []Type {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			t.Logf("registry %s: %v", path, err)
		}
		return nil
	}
	defer f.Close()

	var out []Type
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "[") {
			continue
		}
		k, _, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, Type(k))
		}
	}
	if err := sc.Err(); err != nil {
		t.Logf("read %s: %v", path, err)
	}
	return out
}

// appTypesOf collects MimeType= from a directory of .desktop files, the same
// crude way: phase 4 owns the real parser.
func appTypesOf(t *testing.T, dirs []xdg.Layer) []Type {
	t.Helper()
	var out []Type
	for _, l := range dirs {
		des, err := os.ReadDir(l.Path)
		if err != nil {
			continue
		}
		for _, de := range des {
			if de.IsDir() || !strings.HasSuffix(de.Name(), ".desktop") {
				continue
			}
			f, err := os.Open(filepath.Join(l.Path, de.Name()))
			if err != nil {
				continue
			}
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if !strings.HasPrefix(line, "MimeType=") {
					continue
				}
				for _, s := range strings.Split(strings.TrimPrefix(line, "MimeType="), ";") {
					if s = strings.TrimSpace(s); s != "" {
						out = append(out, Type(s))
					}
				}
			}
			f.Close()
		}
	}
	return out
}

// TestUniverseIncludesUserSchemes is `extra_schemes`: a scheme the settings
// file named gets a row of its own, with the status a scheme handler has
// (SchemeOnly — shared-mime-info has never heard of it, exactly like a
// built-in one), and under a source bit of its own: a type the USER seeded is
// never reported as one a ROLE bundled, which is the provenance rule the whole
// program follows.
func TestUniverseIncludesUserSchemes(t *testing.T) {
	e, _ := fixtureEnv(t, nil)
	d, rep := Load(e, Extra{UserSchemes: []Type{
		"x-scheme-handler/zenplay", // the prefixed spelling
		"x-scheme-handler/zenradio",
		"not-a-type-at-all", // garbage: reported, never a crash
	}})
	if len(rep.Notes) == 0 {
		t.Error("the malformed user scheme produced no note")
	} else if !strings.Contains(strings.Join(rep.Notes, "\n"), "not-a-type-at-all") {
		t.Errorf("the note does not name the entry: %v", rep.Notes)
	}
	for _, want := range []Type{"x-scheme-handler/zenplay", "x-scheme-handler/zenradio"} {
		if !d.listable(want, d.entries[want]) {
			t.Errorf("%s seeded but not a row", want)
		}
		if got := d.Status(want); got != SchemeOnly {
			t.Errorf("Status(%s) = %v, want SchemeOnly", want, got)
		}
		if d.Known(want) {
			t.Errorf("Known(%s) = true: a user seed must not claim shared-mime-info knows it", want)
		}
		// The provenance bit is the point: srcUserScheme, and NOT srcScheme.
		if src := d.entries[want].src; src&srcUserScheme == 0 || src&srcScheme != 0 {
			t.Errorf("%s came from src=%d: a user seed must not be attributed to a role or a built-in", want, src)
		}
	}
	// A universe with no seed is today's universe: the key changes nothing it
	// does not name.
	plain, _ := Load(e, Extra{})
	for _, want := range []Type{"x-scheme-handler/zenplay", "x-scheme-handler/zenradio"} {
		if plain.Status(want) != UnknownToSystem {
			t.Errorf("without the seed %s is %v, want UnknownToSystem", want, plain.Status(want))
		}
	}
}
