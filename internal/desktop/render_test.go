package desktop

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// repoRoot is the absolute path of the checkout, used to expand the @ROOT@
// placeholder in testdata/golden-firefox-entry.desktop (the golden embeds an
// absolute Icon path — the entry's Icon IS an absolute path per F13/T1 — but
// must not embed THIS checkout's location).
func repoRoot(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRenderEntry(t *testing.T) {
	root := repoRoot(t)
	e := Entry{
		ID:   "firefox.desktop",
		Name: "Firefox (Portable)",
		// T1's binary; the plan's field-code rule (URL role ⇒ %u) applies.
		Exec: "/media/jang/home/PortableApp/firefox/firefox %u",
		Icon: filepath.Join(root, "testdata/icons/opt/portables/firefox/browser/chrome/icons/default/default128.png"),
		Mimes: []mime.Type{
			"text/html",
			"x-scheme-handler/http",
			"x-scheme-handler/https",
		},
		Categories: []string{"Network", "WebBrowser"},
	}
	got, err := RenderEntry(e)
	if err != nil {
		t.Fatalf("RenderEntry: %v", err)
	}
	wantRaw, err := os.ReadFile(filepath.Join(root, "testdata", "golden-firefox-entry.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	want := bytes.ReplaceAll(wantRaw, []byte("@ROOT@"), []byte(root))
	if !bytes.Equal(got, want) {
		t.Errorf("RenderEntry != golden\ngot:\n%s\nwant:\n%s", got, want)
	}

	// Why the golden differs from testdata/reference-firefox.desktop (the
	// user's hand-made file — the plan's §1 outcome this renderer must be
	// able to produce):
	//
	//   * reference has NO Icon= (F13: the user did not add one); the golden
	//     carries the absolute default128.png the wizard guesses — that is
	//     the whole point of GuessIcon/IconIndex;
	//   * reference MimeType lists five types (adds text/xml and
	//     application/xhtml+xml); the golden keeps T1's three, which is what
	//     §1 step 1 shows;
	//   * reference has StartupNotify=true and Terminal=false (the source had
	//     them, so re-rendering the PARSED reference keeps both — see
	//     TestEncodeIdentity); a FRESH entry follows §5.3 and §2's "omit
	//     unless the source had them": the golden therefore has no
	//     Terminal=false even though §1's illustrative snippet shows one
	//     (reported deviation);
	//   * key order and the terminating ';' on MimeType=/Categories= are the
	//     renderer's canonical form; the reference spells MimeType already
	//     terminated, so only order moved.
	//
	// Re-rendering the reference itself must keep every one of its keys:
	ref, err := ReadEntry(filepath.Join(root, "testdata", "reference-firefox.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := RenderEntry(ref)
	if err != nil {
		t.Fatalf("RenderEntry(reference): %v", err)
	}
	for _, want := range []string{"StartupNotify=true", "Terminal=false", "Categories=Network;WebBrowser;"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("rendered reference lost %q:\n%s", want, out)
		}
	}
	back, err := parseBytes(t, out, "firefox.desktop")
	if err != nil {
		t.Fatal(err)
	}
	if diff := keySetDiff(ref, back); len(diff) != 0 {
		t.Errorf("render(reference) re-parse key/value diff: %v\nrendered:\n%s", diff, out)
	}
	// Round-tripping the golden itself: parse(render(golden)) keeps the values.
	again, err := parseBytes(t, got, "firefox.desktop")
	if err != nil {
		t.Fatal(err)
	}
	if again.Name != e.Name || len(again.Mimes) != 3 || !hasMime(again.Mimes, "x-scheme-handler/https") {
		t.Errorf("re-parsed golden: Name=%q Mimes=%v", again.Name, again.Mimes)
	}
	if again.Exec != e.Exec {
		t.Errorf("re-parsed Exec = %q, want %q", again.Exec, e.Exec)
	}
	if again.Icon != e.Icon {
		t.Errorf("re-parsed Icon = %q, want the absolute path back", again.Icon)
	}
}

func hasMime(ts []mime.Type, want string) bool {
	for _, t := range ts {
		if t == mime.Type(want) {
			return true
		}
	}
	return false
}

// parseBytes parses rendered bytes by writing them to a temp file (tests may
// write; runtime code may not).
func parseBytes(t *testing.T, data []byte, id string) (Entry, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), id)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return ReadEntryIn(xdg.Load(), p)
}

func TestIDValidation(t *testing.T) {
	good := []string{
		"firefox.desktop",
		"org.kde.kate.desktop",
		"Firefox-browser.desktop",
		"a.desktop",
		"x-1_2.desktop",
		"firefox2.desktop",
	}
	bad := []string{
		"",
		"../evil.desktop",
		"firefox .desktop",  // space
		".desktop",          // dots only
		"...desktop",        // dots only
		"firefox.txt",       // wrong extension
		"/etc/passwd",       // path escape
		"firefox.desktop/",  // trailing junk
		"firefox.Desktop",   // extension is case-sensitive
		"firefox\t.desktop", // tab
		"sub/firefox.desktop",
	}
	for _, id := range good {
		if err := validateID(id); err != nil {
			t.Errorf("validateID(%q) = %v, want ok", id, err)
		}
		if _, err := RenderEntry(Entry{ID: id, Name: "x"}); err != nil {
			t.Errorf("RenderEntry with ID %q: %v", id, err)
		}
	}
	for _, id := range bad {
		if err := validateID(id); err == nil {
			t.Errorf("validateID(%q) = nil, want error", id)
		}
		if _, err := RenderEntry(Entry{ID: id, Name: "x"}); err == nil {
			t.Errorf("RenderEntry accepted bad ID %q", id)
		}
	}
	// SuggestID (plan §5.3: basename → "firefox.desktop").
	cases := map[string]string{
		"/media/jang/home/PortableApp/firefox/firefox": "firefox.desktop",
		"/opt/My App/My_App.bin":                       "my-app.desktop",
		"/usr/bin/kate":                                "kate.desktop",
		"Firefox Browser":                              "firefox-browser.desktop",
		"":                                             "application.desktop",
	}
	for in, want := range cases {
		if got := SuggestID(in); got != want {
			t.Errorf("SuggestID(%q) = %q, want %q", in, got, want)
		}
	}
	// Collisions (§5.3 example: taken ⇒ "firefox-portable.desktop").
	taken := map[string]bool{"firefox.desktop": true}
	if got := SuggestIDIn("/media/jang/home/PortableApp/firefox/firefox", taken); got != "firefox-portable.desktop" {
		t.Errorf("SuggestIDIn collision = %q, want firefox-portable.desktop", got)
	}
	taken["firefox-portable.desktop"] = true
	if got := SuggestIDIn("/media/jang/home/PortableApp/firefox/firefox", taken); got != "firefox-2.desktop" {
		t.Errorf("SuggestIDIn double collision = %q, want firefox-2.desktop", got)
	}
	if got := SuggestIDIn("/usr/bin/kate", nil); got != "kate.desktop" {
		t.Errorf("SuggestIDIn nil taken = %q", got)
	}
}

func TestExecQuotingSpaces(t *testing.T) {
	// The wizard path: BuildExec makes the binary ONE quoted token, the role
	// code rides in args (§5.3: URL roles ⇒ %u).
	e := Entry{
		ID:   "my-app.desktop",
		Name: "My App",
		Exec: BuildExec("/opt/My App/bin/my app", "%u"),
	}
	out, err := RenderEntry(e)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `Exec="/opt/My App/bin/my app" %u`) {
		t.Errorf("Exec not spec-quoted:\n%s", out)
	}
	back, err := parseBytes(t, out, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	// phase 4a must read the quoting back: execArgv0 → the bare path.
	argv0, quoted, ok := execArgv0(back.Exec)
	if !ok || argv0 != "/opt/My App/bin/my app" {
		t.Errorf("execArgv0 = %q (ok=%v), want the path with spaces", argv0, ok)
	}
	if !quoted {
		t.Error("execArgv0: quoted = false, want true")
	}
	// App-level classification sees the same target.
	a := appFromEntry(back, xdg.LayerUserApps, xdg.Env{})
	if a.Argv0 != "/opt/My App/bin/my app" || !a.ExecQuoted {
		t.Errorf("App.Argv0 = %q quoted=%v", a.Argv0, a.ExecQuoted)
	}
	// A path with a double quote in it survives one round trip.
	e2 := Entry{ID: "odd.desktop", Name: "x", Exec: BuildExec(`/opt/a"b/app`, "%F")}
	out2, err := RenderEntry(e2)
	if err != nil {
		t.Fatal(err)
	}
	back2, err := parseBytes(t, out2, e2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if argv0, _, _ := execArgv0(back2.Exec); argv0 != `/opt/a"b/app` {
		t.Errorf("escaped-quote argv0 = %q", argv0)
	}
	// A source entry that wrote the path escaped also comes out quoted.
	e3 := Entry{ID: "q.desktop", Name: "x", Keys: map[string]string{"Exec": `/opt/My\ App/app %u`}}
	out3, err := RenderEntry(e3)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out3), `Exec="/opt/My App/app" %u`) {
		t.Errorf("escaped source re-rendered wrong:\n%s", out3)
	}
	// Already-quoted source Exec stays quoted (identity through the parser).
	e4 := Entry{ID: "q2.desktop", Name: "x", Keys: map[string]string{"Exec": `"/opt/My App/app" %u`}}
	out4, err := RenderEntry(e4)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out4), `Exec="/opt/My App/app" %u`) {
		t.Errorf("quoted source re-rendered wrong:\n%s", out4)
	}
}

// TestRenderMIMECacheShape pins the non-oracle properties: header, byte-sorted
// types, terminated ids, the ids priority list ("user ids first"), and the
// empty-directory byte shape (both verified against the real tool in
// oracle4b_test.go).
func TestRenderMIMECacheShape(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "zeta.desktop", entryWithMime("Zeta", "text/plain;x-scheme-handler/https;"))
	writeFixture(t, dir, "alpha.desktop", entryWithMime("Alpha", "application/pdf;text/plain"))
	writeFixture(t, dir, "gamma.desktop", entryWithMime("Gamma", "")) // no MimeType → absent
	writeFixture(t, dir, "nd.desktop", entryWithMime("ND", "inode/blockdevice;")+"NoDisplay=true\n")
	writeFixture(t, dir, "mimeinfo.cache", "stale garbage\n") // must be ignored as input

	got, err := RenderMIMECache(xdg.LoadUnder(""), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantLines := []string{
		"[MIME Cache]",
		"application/pdf=alpha.desktop;",
		"inode/blockdevice=nd.desktop;",          // NoDisplay IS indexed (real tool, F10)
		"text/plain=alpha.desktop;zeta.desktop;", // filename order, like the tool
		"x-scheme-handler/https=zeta.desktop;",
	}
	wantStr := strings.Join(wantLines, "\n") + "\n"
	if string(got) != wantStr {
		t.Errorf("RenderMIMECache =\n%s\nwant\n%s", got, wantStr)
	}

	// ids priority: the caller's order first (F19: cache order = implicit pick).
	got, err = RenderMIMECache(xdg.LoadUnder(""), dir, []string{"zeta.desktop", "nd.desktop"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "text/plain=zeta.desktop;alpha.desktop;\n") {
		t.Errorf("ids priority ignored:\n%s", got)
	}

	// Empty directory: header line alone (byte shape of the real tool).
	empty := t.TempDir()
	got, err = RenderMIMECache(xdg.LoadUnder(""), empty, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "[MIME Cache]\n" {
		t.Errorf("empty dir cache = %q, want header only", got)
	}

	// A rooted Env reads the fixture tree (ZENDEF_ROOT works, F32): the
	// fixture system dir's own ids are found through the Env, not cwd.
	e := fixtureEnvNoPath(t)
	data, err := RenderMIMECache(e, filepath.Join(rootOf(e), "usr/share/applications"), []string{"firefox.desktop"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "text/html=firefox.desktop;") {
		t.Errorf("rooted RenderMIMECache:\n%s", data)
	}
}

func TestCacheStaleSeesHandWrittenEntryInvisibleToGlib(t *testing.T) {
	// F19 reproduction: two entries declare text/x-zentest, the cache does not
	// name the type ⇒ stale; after writing the cache (the "Rebuild" button's
	// effect) ⇒ fresh.
	dir := t.TempDir()
	writeFixture(t, dir, "zenghost.desktop", entryWithMime("Ghost", "text/x-zentest;"))
	writeFixture(t, dir, "zenalive.desktop", entryWithMime("Alive", "text/x-zentest;text/plain;"))

	// No cache at all.
	missing, stale := CacheStale(xdg.LoadUnder(""), dir)
	if !stale {
		t.Fatal("no cache present: CacheStale = fresh, want stale (F19)")
	}
	if len(missing) != 2 || missing[0] != "text/plain" || missing[1] != "text/x-zentest" {
		t.Errorf("missing = %v, want [text/plain text/x-zentest] sorted", missing)
	}

	// The exact cache the renderer would produce makes it fresh.
	data, err := RenderMIMECache(xdg.LoadUnder(""), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, dir, "mimeinfo.cache", string(data))
	if missing, stale := CacheStale(xdg.LoadUnder(""), dir); stale {
		t.Errorf("after rebuild still stale, missing = %v", missing)
	}

	// A hand-written entry lands (the T1 moment): stale again, only its type.
	writeFixture(t, dir, "handmade.desktop", entryWithMime("Hand", "x-scheme-handler/https;text/plain;"))
	missing, stale = CacheStale(xdg.LoadUnder(""), dir)
	if !stale {
		t.Fatal("hand-written entry not in cache: want stale")
	}
	if len(missing) != 1 || missing[0] != "x-scheme-handler/https" {
		t.Errorf("missing = %v, want [x-scheme-handler/https] (text/plain already named)", missing)
	}

	// A directory with no declared types is never stale (no nag button).
	quiet := t.TempDir()
	writeFixture(t, quiet, "nomime.desktop", entryWithMime("NoMime", ""))
	if missing, stale := CacheStale(xdg.LoadUnder(""), quiet); stale || len(missing) != 0 {
		t.Errorf("no-mime dir: stale=%v missing=%v, want false/[]", stale, missing)
	}
}

// TestCacheStaleRealUserDir reports the state of the REAL user applications
// directory (read-only). This is the check that drives the "Rebuild desktop
// database" banner in a live session (F19).
func TestCacheStaleRealUserDir(t *testing.T) {
	e := xdg.Load()
	dirs := e.ApplicationsDirs()
	if len(dirs) == 0 {
		t.Skip("no user applications dir (no $HOME)")
	}
	dir := dirs[0].Path // the user applications dir, Root-resolved
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Skipf("%s absent — nothing to report", dir)
	}
	missing, stale := CacheStale(e, dir)
	if stale {
		t.Logf("REAL %s: STALE — types missing from mimeinfo.cache: %v", dir, missing)
	} else {
		t.Logf("REAL %s: fresh — mimeinfo.cache names every declared type", dir)
	}
}

func TestRenderXfceHelperBytes(t *testing.T) {
	const (
		bin  = "/media/jang/home/PortableApp/betterbird/betterbird"
		want = "testdata/reference-xfce-helper.desktop"
	)
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), want))
	if err != nil {
		t.Fatal(err)
	}
	// Byte-for-byte: the reference is the real file xdg-settings left behind
	// (F11), including its key order and its trailing blank line. The task
	// brief mentions X-XFCE-Name/X-XFCE-Exec keys; the REAL file (and
	// xdg-settings itself, F11) uses Name=/X-XFCE-Commands= — the reference
	// wins.
	got, err := RenderXfceHelper(xdg.LoadUnder(""), "MailReader", "custom-MailReader.desktop",
		bin+" %u", // the wizard's Exec template: the URL code becomes "%s"
		bin,       // the plain command for X-XFCE-Commands
		"betterbird", "betterbird")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, raw) {
		t.Errorf("RenderXfceHelper bytes differ\ngot:\n%q\nwant:\n%q", got, raw)
	}
	// No field code ⇒ " \"%s\"" is appended, same shape.
	got2, err := RenderXfceHelper(xdg.Env{}, "WebBrowser", "custom-WebBrowser.desktop", bin, bin, "ff", "Firefox")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got2), `X-XFCE-CommandsWithParameter=`+bin+` "%s"`+"\n") {
		t.Errorf("no-code exec:\n%s", got2)
	}
	// A path with spaces, quoted the way the wizard builds it (BuildExec).
	got3, _ := RenderXfceHelper(xdg.Env{}, "WebBrowser", "x.desktop",
		BuildExec("/opt/My App/app", "%U"), BuildExec("/opt/My App/app", ""), "i", "n")
	if !strings.Contains(string(got3), `X-XFCE-CommandsWithParameter="/opt/My App/app" "%s"`) ||
		!strings.Contains(string(got3), `X-XFCE-Commands="/opt/My App/app"`) {
		t.Errorf("spaced path:\n%s", got3)
	}
	// The id is validated (it becomes the file name in helpers/).
	if _, err := RenderXfceHelper(xdg.Env{}, "WebBrowser", "../evil.desktop", "e", "e", "i", "n"); err == nil {
		t.Error("evil id accepted")
	}
	if _, err := RenderXfceHelper(xdg.Env{}, "", "ok.desktop", "e", "e", "i", "n"); err == nil {
		t.Error("empty category accepted")
	}
}

// --- helpers -----------------------------------------------------------------

func writeFixture(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func entryWithMime(name, mime string) string {
	s := "[Desktop Entry]\nType=Application\nName=" + name + "\nExec=/bin/true\n"
	if mime != "" {
		s += "MimeType=" + mime + "\n"
	}
	return s
}

// rootOf digs the Root out of a fixture Env via ResolvePath on a known path.
func rootOf(e xdg.Env) string {
	return strings.TrimSuffix(e.ResolvePath("/usr/share"), "/usr/share")
}

// fixtureEnvNoPath is fixtureEnv without the $PATH pinning (render tests do
// not classify Exec).
func fixtureEnvNoPath(t *testing.T) xdg.Env {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "apps"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", "/home/user")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_DIRS", "/usr/local/share:/usr/share")
	t.Setenv("LANGUAGE", "en")
	return xdg.LoadUnder(root)
}
