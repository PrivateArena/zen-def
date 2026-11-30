package ui

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zen-def/internal/config"
	"zen-def/internal/xdg"
)

// This file builds the playground every ui test runs in: a throwaway rooted
// filesystem (plan D18) that holds the .desktop catalog of testdata/apps, the
// shared-mime-info excerpt of testdata/fdo-mini and a user registry the test
// writes itself. Nothing here may touch the real $HOME: the whole point of
// the root is that the production code path runs against bytes we control.
//
// The pinned environment is the one plan §2 F2/F22 describes (an Xfce-style
// session) except where a test asks for something else, so a layer order that
// depends on XDG_CURRENT_DESKTOP is exercised the same way in every test.

// testdataDir is the absolute path of <module>/testdata.
func testdataDir(t testing.TB) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p, "apps")); err != nil {
		t.Fatalf("testdata/apps missing (test must run inside the module): %v", err)
	}
	return p
}

// fixture is a rooted fake filesystem plus the environment that points at it.
type fixture struct {
	t       testing.TB
	root    string
	desktop string // XDG_CURRENT_DESKTOP
	// written records what the test put in the tree, so a later assertion can
	// re-read a file it cares about.
	written map[string]bool
}

// newFixture copies testdata/apps (the .desktop tree + usr/bin binaries) and
// testdata/fdo-mini (the MIME database excerpt) into a temp directory.
//
// The MIME database is part of the fixture on purpose: a test that searched
// the host's /usr/share/mime would pass here and fail on a box with a
// different shared-mime-info, and F5's "no *.conf glob" would stop being a
// property of the fixture and start being a property of the machine.
func newFixture(t testing.TB) *fixture {
	t.Helper()
	root := t.TempDir()
	td := testdataDir(t)
	// apps/home and apps/usr are the user and system halves of the fake box.
	copyTree(t, filepath.Join(td, "apps", "home"), filepath.Join(root, "home"))
	copyTree(t, filepath.Join(td, "apps", "usr"), filepath.Join(root, "usr"))
	// The database excerpt lands where a data dir's mime files live.
	copyTree(t, filepath.Join(td, "fdo-mini"), filepath.Join(root, "usr", "share", "mime"))
	return &fixture{t: t, root: root, written: map[string]bool{}}
}

// write puts one file in the tree, creating parent directories. rel is
// relative to the root, e.g. "home/user/.config/mimeapps.list".
func (f *fixture) write(rel, content string) *fixture {
	f.t.Helper()
	p := filepath.Join(f.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
	f.written[rel] = true
	return f
}

// registry writes the user registry, $ConfigHome/mimeapps.list.
func (f *fixture) registry(s string) *fixture {
	return f.write("home/user/.config/mimeapps.list", s)
}

// shadow writes one desktop-specific registry, e.g. shadow("xfce", …).
func (f *fixture) shadow(desktop, s string) *fixture {
	return f.write("home/user/.config/"+desktop+"-mimeapps.list", s)
}

// configRegistry writes <XDG_CONFIG_DIRS[0]>/mimeapps.list.
func (f *fixture) configRegistry(s string) *fixture {
	return f.write("etc/xdg/mimeapps.list", s)
}

// systemRegistry writes <XDG_DATA_DIRS/applications>/mimeapps.list, the layer
// that ships in testdata/apps as an empty file.
func (f *fixture) systemRegistry(s string) *fixture {
	return f.write("usr/share/applications/mimeapps.list", s)
}

// defaultsList writes <data dir>/applications/defaults.list (F26).
func (f *fixture) defaultsList(s string) *fixture {
	return f.write("usr/share/applications/defaults.list", s)
}

// withDesktop pins XDG_CURRENT_DESKTOP, which decides whether a
// *-mimeapps.list wins or is dormant (F22).
func (f *fixture) withDesktop(s string) *fixture {
	f.desktop = s
	return f
}

// path is the rooted path of one file in the tree, for assertions that read
// bytes back.
func (f *fixture) path(rel string) string {
	return filepath.Join(f.root, filepath.FromSlash(rel))
}

// env pins the process environment for this test and returns the rooted Env.
// Every XDG_* the code reads is set explicitly, so a developer's own Xfce
// session (F22's measurement trap) cannot change a verdict.
func (f *fixture) env() xdg.Env {
	f.t.Helper()
	f.t.Setenv("HOME", "/home/user")
	f.t.Setenv("XDG_CONFIG_HOME", "")
	f.t.Setenv("XDG_DATA_HOME", "")
	f.t.Setenv("XDG_CACHE_HOME", "")
	f.t.Setenv("XDG_CONFIG_DIRS", "/etc/xdg")
	f.t.Setenv("XDG_DATA_DIRS", "/usr/local/share:/usr/share")
	f.t.Setenv("XDG_MENU_PREFIX", "")
	f.t.Setenv("XDG_SESSION_TYPE", "x11")
	f.t.Setenv("XDG_CURRENT_DESKTOP", f.desktop)
	f.t.Setenv("LANGUAGE", "en")
	f.t.Setenv("LANG", "en_US.UTF-8")
	// Only the fixture's binaries are on PATH, so Exec reachability is decided
	// by the fixture too (kate resolves, alacritty does not).
	f.t.Setenv("PATH", filepath.Join(f.root, "usr", "bin"))
	f.t.Setenv("ZENDEF_ROOT", "")
	return xdg.LoadUnder(f.root)
}

// model is env + NewModel + a fully drained Start: the async catalog,
// descriptions and icon index have landed, so candidates and badges are real.
func (f *fixture) model(t testing.TB) *Model {
	t.Helper()
	m := mustModel(t, f.env())
	return m
}

// mustModel builds the model over an arbitrary Env and waits for the loads.
// It loads the settings the way main does — config.Load over THIS Env — so a
// config.json written into the fixture root reaches a test unchanged (under
// ZENDEF_ROOT the search path is the rooted file and nothing else; see
// config.searchPaths).
func mustModel(t testing.TB, e xdg.Env) *Model {
	t.Helper()
	var woke atomic.Int32
	cfg, notes, where := config.Load(e)
	m, err := NewModel(e, cfg, where, notes)
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	t.Cleanup(m.Close)
	m.Start(func() { woke.Add(1) })
	// Drain until every async delivery is in: the count is len(loaders), the
	// same table Start() counts pending from (model.go). The cap of the
	// channel is larger than the number of posts, so a post never blocks; this
	// loop only waits for the goroutine to get there.
	for i := 0; i < 2000 && m.Busy(); i++ {
		m.Drain()
		time.Sleep(time.Millisecond)
	}
	m.Drain()
	if m.Busy() {
		t.Fatalf("async loads did not finish (still busy after 2s)")
	}
	return m
}

// rowsOfType returns every row with the given normalised type, so a test can
// assert both "present" and "present once".
func rowsOfType(rows []Row, typ string) []Row {
	var out []Row
	for _, r := range rows {
		if string(r.Type) == typ {
			out = append(out, r)
		}
	}
	return out
}

// findRow is the row for one type, or nil.
func findRow(rows []Row, typ string) *Row {
	got := rowsOfType(rows, typ)
	if len(got) == 0 {
		return nil
	}
	return &got[0]
}

// firstType lists the row types in order, for failure messages.
func firstTypes(rows []Row, n int) []string {
	out := []string{}
	for i, r := range rows {
		if i >= n {
			break
		}
		out = append(out, string(r.Type))
	}
	return out
}

// rowTypes is the whole list as strings.
func rowTypes(rows []Row) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, string(r.Type))
	}
	return out
}

// indexOfRowType is the position of one type in the list, -1 when absent.
func indexOfRowType(rows []Row, typ string) int {
	for i, r := range rows {
		if string(r.Type) == typ {
			return i
		}
	}
	return -1
}

// candidateIndex is the position of one app in the detail pane's list.
func candidateIndex(d *Detail, id string) int {
	if d == nil {
		return -1
	}
	for i, c := range d.Candidates {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// copyTree copies a whole directory tree, keeping the file mode (the fixture's
// usr/bin binaries must stay executable).
func copyTree(t testing.TB, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, info.Mode().Perm())
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil // the fixtures hold no symlinks; a real one would be copied by target
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, info.Mode().Perm())
	})
	if err != nil {
		t.Fatalf("copy %s: %v", from, err)
	}
}

// readFile is a test-side read of a fixture file ("" plus false when absent).
func readFile(t testing.TB, path string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(b), true
}

// mustContain fails unless needle is in hay, with a readable message.
func mustContain(t testing.TB, what, hay, needle string) {
	t.Helper()
	if !strings.Contains(hay, needle) {
		t.Fatalf("%s: want %q in\n%s", what, needle, hay)
	}
}
