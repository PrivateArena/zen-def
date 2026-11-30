package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// fixtureEnv returns a rooted Env over testdata/apps — a fake filesystem
// with a user applications dir, a system applications dir and one binary
// (usr/bin/miniapp). HOME, the XDG dirs, the locale and PATH are all pinned
// so verdicts and ordering are deterministic; the real $HOME is never read.
func fixtureEnv(t *testing.T) xdg.Env {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "apps"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "usr", "share", "applications")); err != nil {
		t.Fatalf("testdata/apps fixture missing: %v", err)
	}
	return pinnedEnv(t, root)
}

// pinnedEnv is the same pinned environment (HOME, the XDG dirs, the locale,
// PATH) over ANY root, so a test can lay out its own applications dir in a
// temp tree instead of the checked-in one.
func pinnedEnv(t *testing.T, root string) xdg.Env {
	t.Helper()
	t.Setenv("HOME", "/home/user") // logical; ResolvePath puts it under the root
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_DIRS", "/usr/local/share:/usr/share")
	t.Setenv("XDG_CONFIG_DIRS", "/etc/xdg")
	t.Setenv("LANGUAGE", "en")
	t.Setenv("PATH", filepath.Join(root, "usr", "bin")) // only the fixture's bin dir
	return xdg.LoadUnder(root)
}

func appByID(t *testing.T, apps []*App, id string) *App {
	t.Helper()
	var found []*App
	for _, a := range apps {
		if a.ID == id {
			found = append(found, a)
		}
	}
	if len(found) != 1 {
		t.Fatalf("catalog has %d entries with id %q, want exactly 1", len(found), id)
	}
	return found[0]
}

func idOrder(apps []*App) []string {
	ids := make([]string, 0, len(apps))
	for _, a := range apps {
		ids = append(ids, a.ID)
	}
	return ids
}

// TestGlobOnlyDotDesktop: the applications dirs also hold mimeinfo.cache,
// intent.cache, mimeapps.list and subdirectories; only regular *.desktop
// files may become Apps, and a directory that LOOKS like one is noted.
func TestGlobOnlyDotDesktop(t *testing.T) {
	apps, rep := Catalog(fixtureEnv(t))

	// The fixture holds 11 regular .desktop files; the system firefox.desktop
	// loses to the user one on its id before being opened → 10 candidates.
	if rep.Files != 10 || rep.Parsed != 10 {
		t.Errorf("Files = %d, Parsed = %d, want 10/10 (skipped: %v)", rep.Files, rep.Parsed, rep.Skipped)
	}
	if len(apps) != rep.Parsed {
		t.Errorf("len(apps) = %d, want Parsed = %d", len(apps), rep.Parsed)
	}
	if len(rep.Skipped) != 0 {
		t.Errorf("Skipped = %v, want none", rep.Skipped)
	}
	for _, bad := range []string{"mimeinfo.cache", "intent.cache", "mimeapps.list"} {
		for _, a := range apps {
			if strings.HasSuffix(a.ID, bad) {
				t.Errorf("catalog contains %q — the cache/list files must never be entries", a.ID)
			}
		}
	}
	// junk.desktop is a DIRECTORY named like an entry: noted, not parsed.
	if !hasNoteContaining(rep.Notes, "junk.desktop") || !hasNoteContaining(rep.Notes, "not a regular") {
		t.Errorf("Notes = %q, want the junk.desktop directory noted", strings.Join(rep.Notes, " | "))
	}
}

func TestUserEntryShadowsSystemByID(t *testing.T) {
	apps, rep := Catalog(fixtureEnv(t))

	// Exactly one firefox.desktop survives, and it is the user's.
	a := appByID(t, apps, "firefox.desktop")
	if a.Origin != xdg.LayerUserApps {
		t.Errorf("Origin = %v, want the user applications layer", a.Origin)
	}
	if a.Name != "Firefox (Portable)" {
		t.Errorf("Name = %q, want the user entry's name (no merge with the system one)", a.Name)
	}
	if !strings.Contains(a.Exec, "/media/jang/home/PortableApp/firefox/firefox") {
		t.Errorf("Exec = %q, want the user entry's Exec wholesale", a.Exec)
	}
	if !strings.Contains(a.SourcePath, filepath.Join("home", "user", ".local", "share")) {
		t.Errorf("SourcePath = %q, want the rooted user applications dir", a.SourcePath)
	}
	// The loser is reported, not silently dropped.
	if !hasNoteContaining(rep.Notes, "firefox.desktop is shadowed by") {
		t.Errorf("Notes = %q, want the shadowing of the system firefox recorded", strings.Join(rep.Notes, " | "))
	}
	// The system-only entries carry the system kind.
	if got := appByID(t, apps, "org.kde.kate.desktop").Origin; got != xdg.LayerSystemApps {
		t.Errorf("kate Origin = %v, want system apps", got)
	}
}

func TestCatalogKeepsDeadAndHiddenAppsWithBadges(t *testing.T) {
	apps, _ := Catalog(fixtureEnv(t))

	dead := appByID(t, apps, "deadportable.desktop")
	if dead.ExecState != ExecMissing {
		t.Errorf("deadportable ExecState = %v, want ExecMissing (F20: kept and BADGED, never hidden)", dead.ExecState)
	}
	if dead.CatalogRank() != 1 {
		t.Errorf("deadportable rank = %d, want 1 (visible but damaged)", dead.CatalogRank())
	}
	if !strings.Contains(dead.Icon, "default128.png") {
		t.Errorf("Icon = %q, want the raw absolute path kept (F13, resolution is 4b)", dead.Icon)
	}
	hidden := appByID(t, apps, "hidden-shadow.desktop")
	if !hidden.Hidden || hidden.CatalogRank() != 2 {
		t.Errorf("hidden-shadow: Hidden = %v rank = %d, want true/2", hidden.Hidden, hidden.CatalogRank())
	}
	noexec := appByID(t, apps, "noexec.desktop")
	if noexec.ExecState != ExecNoKey {
		t.Errorf("noexec ExecState = %v, want ExecNoKey", noexec.ExecState)
	}
	if noexec.ExecProblem != "" {
		t.Errorf("noexec ExecProblem = %q, want empty", noexec.ExecProblem)
	}
	cartes := appByID(t, apps, "cartes-geo-handler.desktop")
	if !cartes.NoDisplay || cartes.CatalogRank() != 2 {
		t.Errorf("cartes: NoDisplay = %v rank = %d, want true/2", cartes.NoDisplay, cartes.CatalogRank())
	}

	// visible+valid first, then visible+damaged, then hidden/NoDisplay;
	// inside a bucket, by display name (deterministic for later goldens).
	want := []string{
		"org.kde.kate.desktop", // Kate: visible, ExecOK (testdata/apps/usr/bin/kate is in the fixture $PATH)
		"miniapp.desktop",      // Mini App, ExecOK via the rooted absolute path
		"alacritty.desktop",    // visible, Exec not in the fixture $PATH
		"deadportable.desktop", // visible, ExecMissing
		"firefox.desktop",      // visible (user), ExecMissing
		"org.freedesktop.Platform.HTMLViewer.desktop",
		"noexec.desktop",
		"ai.storyteller.photocraft.desktop",
		"cartes-geo-handler.desktop", // NoDisplay
		"hidden-shadow.desktop",      // Hidden
	}
	got := idOrder(apps)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("catalog order =\n  %v\nwant\n  %v", got, want)
	}
	// Kate runs "kate -b %U"; the fixture bin dir holds a stand-in "kate" and
	// the test pins PATH to it, so Kate is the healthy rank-0 case next to
	// miniapp (which is reachable only because ResolvePath roots the absolute
	// path). Alacritty and the flatpak entry stay rank 1 on purpose: their
	// binaries are genuinely absent from the fixture $PATH, which is the
	// "installed app we cannot verify" state a rooted run is in by design.
	if k := appByID(t, apps, "org.kde.kate.desktop"); k.ExecState != ExecOK || k.CatalogRank() != 0 {
		t.Errorf("kate ExecState = %v rank = %d, want ok/0 (fixture PATH)", k.ExecState, k.CatalogRank())
	}
	if m := appByID(t, apps, "miniapp.desktop"); m.ExecState != ExecOK || m.CatalogRank() != 0 {
		t.Errorf("miniapp ExecState = %v rank = %d, want ok/0 (rooted Exec check via ResolvePath)", m.ExecState, m.CatalogRank())
	}

	// Siblings: grouping by binary is display-only, the key stays the id.
	kate := appByID(t, apps, "org.kde.kate.desktop")
	if !strings.Contains(strings.Join(kate.Siblings, ","), "hidden-shadow.desktop") {
		t.Errorf("kate Siblings = %v, want hidden-shadow.desktop (same Argv0)", kate.Siblings)
	}
	if !strings.Contains(strings.Join(hidden.Siblings, ","), "org.kde.kate.desktop") {
		t.Errorf("hidden Siblings = %v", hidden.Siblings)
	}
	groups := ByBinary(apps)
	if len(groups) != 1 || groups[0].Binary != "kate" || len(groups[0].Apps) != 2 {
		t.Errorf("ByBinary = %+v, want one group 'kate' with 2 entries", groups)
	}

	// Claims compares normalised types.
	if !kate.Claims("Text/Plain") || kate.Claims("text/html") {
		t.Errorf("kate Claims: Text/Plain = %v, text/html = %v, want true/false", kate.Claims("Text/Plain"), kate.Claims("text/html"))
	}
	if !dead.Claims("x-scheme-handler/HTTPS") {
		t.Error("deadportable must still claim x-scheme-handler/https (normalised)")
	}

	// Determinism: two runs, same order.
	again, _ := Catalog(fixtureEnv(t))
	if strings.Join(idOrder(again), ",") != strings.Join(idOrder(apps), ",") {
		t.Error("Catalog order is not deterministic across runs")
	}
}

func TestExecStateClassification(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "usr/bin", "usr/share/applications", "home/user/.local/share/applications", "opt/tool")
	writeFile(t, root, "usr/bin/realprog", "#!/bin/sh\n", 0o755)
	writeFile(t, root, "usr/bin/plainfile", "not executable\n", 0o644)

	t.Setenv("HOME", "/home/user")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_DATA_DIRS", "/usr/share")
	t.Setenv("LANGUAGE", "en")
	t.Setenv("PATH", filepath.Join(root, "usr", "bin"))
	env := xdg.LoadUnder(root)

	cases := map[string]struct {
		exec string
		want ExecState
	}{
		"absok":   {`/usr/bin/realprog %u`, ExecOK},
		"absmiss": {`/usr/bin/gone %u`, ExecMissing},
		"absnotx": {`/usr/bin/plainfile %u`, ExecNotExecutable},
		"absdir":  {`/opt/tool %u`, ExecNotExecutable}, // a directory is not a binary
		"relok":   {`realprog %u`, ExecOK},             // found in the fixture $PATH
		"relmiss": {`nosuchprog %u`, ExecRelativeNotFound},
		"relnotx": {`plainfile %u`, ExecNotExecutable}, // in $PATH but 0644
		"nokey":   {``, ExecNoKey},
	}
	appsDir := filepath.Join(root, "usr", "share", "applications")
	for id, tc := range cases {
		body := "[Desktop Entry]\nType=Application\nName=" + id + "\n"
		if tc.exec != "" {
			body += "Exec=" + tc.exec + "\n"
		}
		if err := os.WriteFile(filepath.Join(appsDir, id+".desktop"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	apps, rep := Catalog(env)
	if rep.Parsed != len(cases) {
		t.Fatalf("Parsed = %d, want %d (skipped: %v)", rep.Parsed, len(cases), rep.Skipped)
	}
	for id, tc := range cases {
		a := appByID(t, apps, id+".desktop")
		if a.ExecState != tc.want {
			t.Errorf("%s: ExecState = %v, want %v (problem: %q)", id, a.ExecState, tc.want, a.ExecProblem)
		}
	}
	// The absolute-path check goes through ResolvePath: the target recorded
	// for display is the ROOTED one (this is what makes ZENDEF_ROOT fixtures
	// work, D18).
	if got := appByID(t, apps, "absok.desktop").LaunchTarget; got != filepath.Join(root, "usr/bin/realprog") {
		t.Errorf("LaunchTarget = %q, want the rooted path %q", got, filepath.Join(root, "usr/bin/realprog"))
	}
}

// TestFlatpakExecKeepsAppIDVisible: flatpak entries run
// `flatpak run <app-id>//<arch> %u`; the App ID must survive in the raw Exec
// (4b re-renders it) while Argv0 stays the flatpak launcher. NOTE: this box
// has no flatpak installation at all (no /var/lib/flatpak/exports, no
// flatpak binary), so the fixture is HAND-MADE from the flatpak docs.
func TestFlatpakExecKeepsAppIDVisible(t *testing.T) {
	apps, _ := Catalog(fixtureEnv(t))
	a := appByID(t, apps, "org.freedesktop.Platform.HTMLViewer.desktop")
	if a.Argv0 != "flatpak" {
		t.Errorf("Argv0 = %q, want the flatpak launcher", a.Argv0)
	}
	if a.ExecState != ExecRelativeNotFound {
		t.Errorf("ExecState = %v, want ExecRelativeNotFound (no flatpak in the fixture $PATH)", a.ExecState)
	}
	if a.ExecQuoted {
		t.Error("ExecQuoted = true, want false (the command is bare)")
	}
	if !strings.Contains(a.Exec, "org.freedesktop.Platform.HTMLViewer//25.08") {
		t.Errorf("Exec = %q, want the full command with the App ID visible", a.Exec)
	}
	if got := a.Entry().Keys["X-Flatpak"]; got != "org.freedesktop.Platform.HTMLViewer" {
		t.Errorf("raw X-Flatpak key = %q, want it preserved for 4b", got)
	}
	if want := []mime.Type{"text/html"}; len(a.Mimes) != 1 || a.Mimes[0] != want[0] {
		t.Errorf("Mimes = %v, want %v", a.Mimes, want)
	}
	if a.Icon != "org.freedesktop.Platform.HTMLViewer" {
		t.Errorf("Icon = %q, want the raw theme name (icon resolution is 4b)", a.Icon)
	}
}

// TestParseAllSystemEntriesNoPanic parses EVERY real system entry. Read-only;
// skipped when this box has no system applications directory.
func TestParseAllSystemEntriesNoPanic(t *testing.T) {
	const sysApps = "/usr/share/applications" // test-only: the real system dir, read-only
	if fi, err := os.Stat(sysApps); err != nil || !fi.IsDir() {
		t.Skipf("%s absent — no system entries to parse on this box", sysApps)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_DIRS", "/usr/share")
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(home, ".no-etc-xdg"))

	apps, rep := Catalog(xdg.LoadUnder("")) // unrooted: the real filesystem

	matches, err := filepath.Glob(filepath.Join(sysApps, "*.desktop"))
	if err != nil || len(matches) == 0 {
		t.Skipf("no *.desktop files under %s", sysApps)
	}
	want := 0
	for _, m := range matches {
		// Same file rule as the catalog: regular file (symlinks resolved).
		if fi, err := os.Stat(m); err == nil && fi.Mode().IsRegular() {
			want++
		}
	}
	if rep.Files != want {
		t.Errorf("Files = %d, want %d (*.desktop regular files in %s)", rep.Files, want, sysApps)
	}
	if rep.Parsed != want || len(rep.Skipped) != 0 {
		t.Errorf("Parsed = %d of %d, Skipped = %v — every real entry must parse", rep.Parsed, want, rep.Skipped)
	}
	if len(apps) != rep.Parsed {
		t.Errorf("len(apps) = %d, want Parsed = %d", len(apps), rep.Parsed)
	}

	// F1/F20/F29 census of the real world, printed for the phase report.
	var noMime, noDisplay, hidden, deadAbs, deadRel, notX, noKey, quoted int
	for _, a := range apps {
		if len(a.Mimes) == 0 {
			noMime++
		}
		if a.NoDisplay {
			noDisplay++
		}
		if a.Hidden {
			hidden++
		}
		if a.ExecQuoted {
			quoted++
		}
		switch a.ExecState {
		case ExecMissing:
			deadAbs++
		case ExecRelativeNotFound:
			deadRel++
		case ExecNotExecutable:
			notX++
		case ExecNoKey:
			noKey++
		}
	}
	t.Logf("system census: files=%d parsed=%d | no MimeType=%d | NoDisplay=%d Hidden=%d | Exec: absolute-missing=%d not-in-PATH=%d not-executable=%d no-key=%d quoted=%d",
		rep.Files, rep.Parsed, noMime, noDisplay, hidden, deadAbs, deadRel, notX, noKey, quoted)
}

// A2 — one long line used to be fatal. The parser read the file with a
// 1 MiB bufio.Scanner buffer, so a longer line made sc.Err() non-nil,
// readEntry returned an error, and the catalog recorded a SkippedEntry: the
// application vanished from every list because of a legal, if silly, line.
// It must instead parse, keep its other keys and NAME the line in Problems.
func TestALongLineDoesNotDeleteTheApplication(t *testing.T) {
	const long = 1536 * 1024 // 1.5 MB: over the buffer the old reader died on
	root := t.TempDir()
	e := pinnedEnv(t, root)
	mkdir(t, root, "usr/bin", "usr/share/applications", "home/user/.local/share/applications")
	body := "[Desktop Entry]\nType=Application\nName=Long\nExec=/usr/bin/miniapp %u\nKeywords=" +
		strings.Repeat("a", long) + ";\nComment=after the long line\n"
	writeFile(t, root, "home/user/.local/share/applications/longline.desktop", body, 0o644)

	apps, rep := Catalog(e)
	if len(rep.Skipped) != 0 {
		t.Fatalf("a 1.5 MB line skipped the entry: %+v", rep.Skipped)
	}
	if rep.Files != 1 || rep.Parsed != 1 {
		t.Fatalf("Files = %d, Parsed = %d, want 1/1 (skipped %+v)", rep.Files, rep.Parsed, rep.Skipped)
	}
	a := appByID(t, apps, "longline.desktop")
	if a.Name != "Long" {
		t.Errorf("Name = %q, want Long (the keys before the long line)", a.Name)
	}
	if a.Exec != "/usr/bin/miniapp %u" {
		t.Errorf("Exec = %q, want the key as the file wrote it", a.Exec)
	}
	if a.Comment != "after the long line" {
		t.Errorf("Comment = %q: the keys AFTER the long line were not read", a.Comment)
	}
	if !problemNamingLine(a.Problems, 5) {
		t.Errorf("no Problem names the long line 5: %v", a.Problems)
	}
	// The parse↔render promise: the absurd value is kept, not dropped.
	en := a.Entry()
	if len(en.Keys["Keywords"]) < long {
		t.Errorf("Keywords = %d bytes, want the whole value kept", len(en.Keys["Keywords"]))
	}
	b, err := RenderEntry(en)
	if err != nil {
		t.Fatalf("RenderEntry: %v", err)
	}
	if back := reparse(t, e, t.TempDir(), "longline.desktop", b); len(back.Keys["Keywords"]) < long {
		t.Errorf("the long Keywords= value did not survive the render: %d bytes back", len(back.Keys["Keywords"]))
	}
}

// TestALargeMimeTypeListStillDeclaresItsTypes is A2's real-world shape: one
// handler declaring hundreds of types on ONE MimeType= line. The line is long
// enough to have killed the old reader, and every type on it must still reach
// the entry — that is the whole point of reading it.
func TestALargeMimeTypeListStillDeclaresItsTypes(t *testing.T) {
	root := t.TempDir()
	e := pinnedEnv(t, root)
	mkdir(t, root, "usr/bin", "usr/share/applications", "home/user/.local/share/applications")
	var b strings.Builder
	b.WriteString("[Desktop Entry]\nType=Application\nName=Wide\nExec=/usr/bin/miniapp %u\nMimeType=text/html;")
	for i := 0; b.Len() < 1536*1024; i++ {
		fmt.Fprintf(&b, "application/x-type%06d;", i)
	}
	b.WriteString("image/png;\n")
	writeFile(t, root, "home/user/.local/share/applications/wide.desktop", b.String(), 0o644)

	apps, rep := Catalog(e)
	if len(rep.Skipped) != 0 {
		t.Fatalf("a 1.5 MB MimeType= line skipped the entry: %+v", rep.Skipped)
	}
	a := appByID(t, apps, "wide.desktop")
	if len(a.Mimes) < 1000 {
		t.Fatalf("the entry declares %d types, want the whole oversized list", len(a.Mimes))
	}
	for _, want := range []mime.Type{"text/html", "image/png"} {
		if !a.Claims(want) {
			t.Errorf("the entry does not claim %s: the MimeType= list was not parsed", want)
		}
	}
	if !problemNamingLine(a.Problems, 5) {
		t.Errorf("no Problem names the long line 5: %v", a.Problems)
	}
}

// problemNamingLine reports whether one Problem names the given line number.
func problemNamingLine(problems []string, no int) bool {
	want := fmt.Sprintf("line %d:", no)
	for _, p := range problems {
		if strings.Contains(p, want) {
			return true
		}
	}
	return false
}

func mkdir(t *testing.T, root string, rel ...string) {
	t.Helper()
	for _, r := range rel {
		if err := os.MkdirAll(filepath.Join(root, r), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func writeFile(t *testing.T, root, rel, body string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, rel), []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func hasNoteContaining(notes []string, sub string) bool {
	for _, n := range notes {
		if strings.Contains(n, sub) {
			return true
		}
	}
	return false
}
