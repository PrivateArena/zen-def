package ui

// THE end-to-end proof of the product (§1's T1, §6 step 7, §7's oracle policy).
//
// It drives the real Model — the same code the window calls — through the
// register-an-app wizard in a REAL scratch $HOME, lets the real writer put
// bytes on disk, and then asks the system's own tools what they think:
//
//	gio mime                     — what a GLib consumer would do
//	xdg-mime query default       — what xdg-open would do
//	update-desktop-database      — who is right about mimeinfo.cache's bytes
//	desktop-file-validate        — is our entry valid
//	xdg-settings                 — what "the default web browser" means on Xfce
//
// Every oracle call goes through `env -i` with HOME/XDG_* pointing at the
// scratch tree, so the real ~/.config is never consulted and never written.
// The test is skipped under -short and when a tool is missing.
//
// os/exec appears in this file and nowhere else (plan §4's no-exec-gate).

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"zen-def/internal/config"
	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

func TestStoryT1PortableBrowserEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("the end-to-end story runs the real oracle tools; skipped under -short")
	}
	requireTools(t, "gio", "xdg-mime", "update-desktop-database", "desktop-file-validate")

	s := newStory(t, "zenstory")
	s.register(t, true)

	// ------------------------------------------------------ what we wrote ---
	t.Run("TheEntryIsWhatT1Promised", func(t *testing.T) {
		b := s.read(t, s.entry)
		for _, want := range []string{
			"[Desktop Entry]",
			"Type=Application",
			"Name=" + s.appName,
			"Exec=" + s.binary + " %u", // the URL role demands %u (D9)
			"MimeType=",
			"x-scheme-handler/https;",
			"text/html;",
			"Categories=Network;WebBrowser;",
		} {
			if !strings.Contains(b, want) {
				t.Errorf("the generated entry lacks %q:\n%s", want, b)
			}
		}
		if !strings.HasPrefix(b, "[Desktop Entry]\n") {
			t.Errorf("the entry does not start with the group header:\n%s", b)
		}
	})

	t.Run("DesktopFileValidateAgrees", func(t *testing.T) {
		out := s.run(t, "desktop-file-validate", s.entry)
		if out != "" {
			t.Logf("desktop-file-validate said: %s", out)
		}
		if code := s.code(t, "desktop-file-validate", s.entry); code != 0 {
			t.Fatalf("desktop-file-validate on %s exited %d: %s", s.entry, code, out)
		}
	})

	t.Run("TheCacheIsInTheSamePlan", func(t *testing.T) {
		// F19: the entry alone is invisible to GLib. The cache line naming it
		// has to be written with it, in one transaction.
		b := s.read(t, s.cache)
		for _, typ := range []string{"text/html", "x-scheme-handler/http", "x-scheme-handler/https"} {
			if !strings.Contains(b, typ+"="+s.id+";") {
				t.Errorf("mimeinfo.cache does not name %s=%s:\n%s", typ, s.id, b)
			}
		}
		if !strings.HasPrefix(b, "[MIME Cache]\n") {
			t.Errorf("mimeinfo.cache lost its header:\n%s", b)
		}
	})

	// ---------------------------------------------------- what gio thinks ---
	t.Run("GioMimeReportsOurEntry", func(t *testing.T) {
		out := s.run(t, "gio", "mime", "x-scheme-handler/https")
		if !strings.Contains(out, "Default application") || !strings.Contains(out, s.id) {
			t.Fatalf("gio mime x-scheme-handler/https did not report %s:\n%s", s.id, out)
		}
		if !inList(out, "Registered applications:", s.id) {
			t.Errorf("gio does not list %s as a registered application:\n%s", s.id, out)
		}
	})

	t.Run("UpdateDesktopDatabaseLeavesOurBytesAlone", func(t *testing.T) {
		before := s.bytes(t, s.cache)
		// The tool writes into the directory it is given, so the scratch tree
		// is the only thing it can touch.
		s.mustRun(t, "update-desktop-database", filepath.Dir(s.cache))
		after := s.bytes(t, s.cache)
		if !bytes.Equal(before, after) {
			t.Errorf("update-desktop-database rewrote our mimeinfo.cache.\nours:\n%s\ntheirs:\n%s", before, after)
		}
	})

	// ------------------------------------------------- the registry bytes ---
	t.Run("F19WithoutTheCacheGioChangesItsAnswer", func(t *testing.T) {
		// F19's real bite is on a type nothing defaults: the entry is on disk,
		// declares the type, and NO consumer sees it until the user cache
		// names it. Measured on this box: for a type that mimeapps.list
		// already names, GLib answers from the registry line and the cache is
		// irrelevant — so the proof is done with a second, hand-dropped
		// entry, which is also the case the Rebuild button exists for (D19).
		hand := filepath.Join(filepath.Dir(s.cache), "zendropped.desktop")
		body := "[Desktop Entry]\nType=Application\nName=Zen Dropped\n" +
			"Exec=" + s.binary + " %u\nMimeType=text/x-zenstory;\n"
		if err := os.WriteFile(hand, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		before := s.read(t, s.cache)

		out := s.run(t, "gio", "mime", "text/x-zenstory")
		if strings.Contains(out, "zendropped.desktop") {
			t.Fatalf("gio sees a hand-dropped entry that the cache does not name — F19 does not hold on this box:\n%s", out)
		}
		if !strings.Contains(out, "No default applications") {
			t.Logf("note: gio answered %q for a type nothing declares", out)
		}

		// The Applications tab's [Rebuild desktop database…] action, through
		// the model, and the very same oracle changes its answer.
		if _, stale := s.m.CacheStaleNow(); !stale {
			t.Error("CacheStale does not report the hand-dropped entry, so the button would stay disabled")
		}
		if err := s.m.BannerAction(ActionRebuild); err != nil {
			t.Fatalf("the Rebuild action failed: %v", err)
		}
		if err := s.m.Apply(); err != nil {
			t.Fatalf("applying the rebuild failed: %v", err)
		}
		after := s.read(t, s.cache)
		if !strings.Contains(after, "text/x-zenstory=zendropped.desktop;") {
			t.Errorf("the rebuilt cache does not name the dropped entry:\n%s", after)
		}
		if !strings.Contains(after, "x-scheme-handler/https="+s.id+";") {
			t.Errorf("the rebuilt cache lost the entry the wizard registered:\n%s", after)
		}
		out2 := s.run(t, "gio", "mime", "text/x-zenstory")
		if !strings.Contains(out2, "zendropped.desktop") {
			t.Fatalf("after the rebuild gio still does not list the dropped entry:\n%s", out2)
		}

		// And the reverse direction, with the file the wizard wrote: delete
		// the whole cache and its own types go quiet for xdg-mime's list.
		saved := []byte(before)
		if err := os.Remove(s.cache); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.restore(t, s.cache, saved) })
		if _, err := os.Stat(s.cache); err == nil {
			t.Fatal("the cache was not removed")
		}
		// The registry line still names it, so the DEFAULT answer survives;
		// this is the documented divergence from F19's list case, asserted so
		// a future change cannot quietly redefine it.
		out3 := s.run(t, "gio", "mime", "x-scheme-handler/https")
		if !strings.Contains(out3, s.id) {
			t.Errorf("with the registry line in place gio lost the default (expected it to survive):\n%s", out3)
		}
		s.restore(t, s.cache, saved)
	})

	t.Run("XdgMimeAgreesOnEveryType", func(t *testing.T) {
		for _, typ := range []string{"text/html", "x-scheme-handler/http", "x-scheme-handler/https"} {
			out := strings.TrimSpace(s.run(t, "xdg-mime", "query", "default", typ))
			if out != s.id {
				t.Errorf("xdg-mime query default %s = %q, want %s", typ, out, s.id)
			}
		}
	})

	// ------------------------------------------- the tool and our writer ---
	t.Run("RegistryLinesAndMode", func(t *testing.T) {
		s.checkRegistry(t)
	})

	// ------------------------------------------------------ the receipt ---
	t.Run("TheStatusLineQuotesTheReceipt", func(t *testing.T) {
		st := s.status
		if st.Kind != StatusOK && st.Kind != StatusWarn {
			t.Errorf("status kind = %v, want OK or Warn: %s", st.Kind, st.Text)
		}
		for _, want := range []string{"Done", "written", "x-scheme-handler/", s.id} {
			if !strings.Contains(st.Text, want) {
				t.Errorf("the status line does not contain %q: %s", want, st.Text)
			}
		}
	})
}

// TestStoryT1WithoutTheXfceHelper is the other half of F11: the helper line is
// only written when the checkbox was used, and xdg-settings only answers with
// our entry when it was.
func TestStoryT1WithoutTheXfceHelper(t *testing.T) {
	if testing.Short() {
		t.Skip("oracle-backed; skipped under -short")
	}
	requireTools(t, "xdg-settings")
	s := newStory(t, "zenstory2")
	s.register(t, false)

	if _, err := os.Stat(s.helpersRC); !os.IsNotExist(err) {
		t.Errorf("helpers.rc was written without the checkbox: %v", err)
	}
	if _, err := os.Stat(s.helperEntry); !os.IsNotExist(err) {
		t.Errorf("the Xfce helper file was written without the checkbox")
	}
	out, code := s.try(t, "xdg-settings", "get", "default-web-browser")
	if strings.Contains(out, "custom-WebBrowser") {
		t.Errorf("xdg-settings reports the Xfce helper although the checkbox was off: %q", out)
	}
	t.Logf("without the helper, xdg-settings answered %q (exit %d)", strings.TrimSpace(out), code)
}

// TestStoryT1WithTheXfceHelper is the F11 promise: after the checkbox,
// `xdg-settings get default-web-browser` names our helper.
func TestStoryT1WithTheXfceHelper(t *testing.T) {
	if testing.Short() {
		t.Skip("oracle-backed; skipped under -short")
	}
	requireTools(t, "xdg-settings")
	s := newStory(t, "zenstory3")
	s.register(t, true)

	b := s.read(t, s.helpersRC)
	if !strings.Contains(b, "WebBrowser=custom-WebBrowser") {
		t.Errorf("helpers.rc does not name the helper:\n%s", b)
	}
	h := s.read(t, s.helperEntry)
	for _, want := range []string{"Type=X-XFCE-Helper", "X-XFCE-Category=WebBrowser", `"%s"`, s.binary} {
		if !strings.Contains(h, want) {
			t.Errorf("the helper file lacks %q:\n%s", want, h)
		}
	}
	out := strings.TrimSpace(s.run(t, "xdg-settings", "get", "default-web-browser"))
	if out != "custom-WebBrowser.desktop" {
		t.Fatalf("xdg-settings get default-web-browser = %q, want custom-WebBrowser.desktop", out)
	}
}

// ---------------------------------------------------------------- the harness ---

// story is one scratch $HOME plus the model that wrote into it.
type story struct {
	t    *testing.T
	root string // the scratch HOME
	env  xdg.Env
	m    *Model

	binary      string // the executable the entry points at (F20: it must exist)
	appName     string
	id          string
	entry       string
	cache       string
	registry    string
	helpersRC   string
	helperEntry string

	status         StatusLine
	registryBefore string
	modeBefore     os.FileMode
	linesBefore    []string
}

// newStory builds a scratch HOME with a commented, blank-lined registry and a
// model pinned to it. Nothing under the real ~/.config is read or written:
// every XDG_* variable the code consults is set here.
func newStory(t *testing.T, name string) *story {
	t.Helper()
	home := t.TempDir()
	cfg := filepath.Join(home, ".config")
	data := filepath.Join(home, ".local", "share")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(data, "applications"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "etc", "xdg"), 0o700); err != nil {
		t.Fatal(err)
	}
	// A registry with a comment, a blank line and a mode that is NOT 0600:
	// both must survive the write (F3, F12, and Mimic's fidelity losses).
	reg := filepath.Join(cfg, "mimeapps.list")
	body := "# zen-def story registry — this comment must survive\n\n[Default Applications]\ntext/plain=org.kde.kate.desktop\n"
	if err := os.WriteFile(reg, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(reg, 0o640); err != nil {
		t.Fatal(err)
	}

	env := storyEnv(home)
	// The story runs on the SHIPPED settings: storyEnv is unrooted (the oracles
	// need the real /usr/share), and reading a developer's own config.json here
	// would make the story depend on their text size.
	m, err := NewModel(env, config.Default(), config.Location{}, nil)
	if err != nil {
		t.Fatalf("NewModel: %v", err)
	}
	t.Cleanup(m.Close)
	m.Start(func() {})
	// The catalog, the icon index and the descriptions arrive asynchronously;
	// the wizard needs them (it collides ids against the catalog).
	for i := 0; i < 4000 && m.Busy(); i++ {
		m.Drain()
		time.Sleep(time.Millisecond)
	}
	m.Drain()
	if m.Busy() {
		t.Fatal("the async loads never finished")
	}

	s := &story{
		t:              t,
		root:           home,
		env:            env,
		m:              m,
		appName:        strings.ToUpper(name[:1]) + name[1:] + " Browser",
		entry:          filepath.Join(data, "applications", "PLACEHOLDER"),
		cache:          filepath.Join(data, "applications", "mimeinfo.cache"),
		registry:       reg,
		helpersRC:      filepath.Join(cfg, "xfce4", "helpers.rc"),
		helperEntry:    filepath.Join(data, "xfce4", "helpers", "custom-WebBrowser.desktop"),
		registryBefore: body,
		modeBefore:     0o640,
		linesBefore:    strings.Split(strings.TrimRight(body, "\n"), "\n"),
	}
	s.binary = storyBinary(t, home)
	return s
}

// storyEnv pins every variable the code reads. XDG_DATA_DIRS keeps the real
// /usr/share, because the ORACLES need the real MIME database to know what
// text/html is; the scratch HOME is first for everything user-level.
func storyEnv(home string) xdg.Env {
	vars := map[string]string{
		"XDG_CONFIG_HOME":     filepath.Join(home, ".config"),
		"XDG_DATA_HOME":       filepath.Join(home, ".local", "share"),
		"XDG_CACHE_HOME":      filepath.Join(home, ".cache"),
		"XDG_CONFIG_DIRS":     filepath.Join(home, "etc", "xdg"),
		"XDG_DATA_DIRS":       "/usr/local/share:/usr/share",
		"XDG_CURRENT_DESKTOP": "XFCE",
		"XDG_MENU_PREFIX":     "xfce-",
		"LANG":                "en_US.UTF-8",
		"LC_ALL":              "en_US.UTF-8",
	}
	getenv := func(k string) string { return vars[k] }
	return xdg.FromEnvLookup(getenv, home, nil)
}

// storyBinary is a real executable the entry can point at. F20 makes GLib
// ignore a default whose program cannot be reached, so a fake path would make
// every oracle below answer about somebody else. The portable Firefox of this
// box is used when it is there; otherwise the scratch tree gets a script that
// accepts a URL argument, which is all the entry needs.
func storyBinary(t *testing.T, home string) string {
	t.Helper()
	if p := portableFirefox(); p != "" {
		t.Logf("the entry will point at the host's real portable browser: %s", p)
		return p
	}
	dir := filepath.Join(home, "bin")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "zenstory-browser")
	t.Logf("ZENDEF_TEST_BINARY is not set and no portable browser was found; using a scratch script")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n# a stand-in for a portable browser: takes one URL\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// portableFirefox finds a REAL portable browser without hardcoding a host
// path (plan §4: the developer's own mount point appears in no Go file —
// TestNoHostPathInGoFiles in hostpath_test.go is what keeps that promise).
// The order is:
//
//	ZENDEF_TEST_BINARY                       — the honest knob
//	<dirname of $HOME>/PortableApp/firefox   — the layout this box uses
//	../../.. up from the module for PortableApp/firefox — the same tree,
//	                                          found from where the repo lives
//
// Anything found must be a regular executable file.
func portableFirefox() string {
	if p := os.Getenv("ZENDEF_TEST_BINARY"); p != "" {
		if usable(p) {
			return p
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, p := range []string{
			filepath.Join(filepath.Dir(home), "PortableApp", "firefox", "firefox"),
			filepath.Join(home, "PortableApp", "firefox", "firefox"),
		} {
			if usable(p) {
				return p
			}
		}
	}
	if wd, err := os.Getwd(); err == nil {
		dir := wd
		for i := 0; i < 6; i++ {
			p := filepath.Join(dir, "PortableApp", "firefox", "firefox")
			if usable(p) {
				return p
			}
			up := filepath.Dir(dir)
			if up == dir {
				break
			}
			dir = up
		}
	}
	return ""
}

func usable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

// register drives the four wizard steps and the final button, exactly as the
// mouse would: BeginWizard → binary → name/icon → types → preview → Confirm.
func (s *story) register(t *testing.T, xfceHelper bool) {
	t.Helper()
	m := s.m
	m.BeginWizard()
	m.WizardSetBinary(s.binary)
	w := m.WizardData()
	if w == nil {
		t.Fatal("BeginWizard did not open the wizard")
	}
	if !w.BinaryOK {
		t.Fatalf("the wizard rejected %s: %s", s.binary, w.BinaryProblem)
	}
	if w.ID == "" {
		t.Fatalf("the wizard suggested no id for %s", s.binary)
	}
	s.id = w.ID
	s.entry = filepath.Join(filepath.Dir(s.cache), s.id)
	m.WizardSetName(s.appName)
	if err := m.WizardNext(); err != nil {
		t.Fatalf("step 1 → 2: %v", err)
	}
	m.WizardToggleRole(mime.RoleWebBrowser, true)
	m.WizardSetOtherTypes("x-scheme-handler/http")
	if err := m.WizardNext(); err != nil {
		t.Fatalf("step 2 → 3: %v", err)
	}
	types := m.WizardTypes()
	if len(types) == 0 {
		t.Fatal("the wizard selected no types")
	}
	if err := m.WizardNext(); err != nil {
		t.Fatalf("step 3 → 4: %v", err)
	}
	if m.XfceAvailable() {
		m.WizardSetXfceHelper(xfceHelper)
	} else if xfceHelper {
		t.Skip("the session is not Xfce, so the helper checkbox does not exist")
	}
	if err := m.WizardNext(); err != nil {
		t.Fatalf("step 4: %v", err)
	}
	w = m.WizardData()
	if w.Plan == nil {
		t.Fatalf("the wizard built no plan: %s", w.Err)
	}
	if err := m.WizardApply(); err != nil {
		t.Fatalf("the final button failed: %v\nstatus: %s", err, m.Status().Text)
	}
	// The status line is overwritten by anything the test does afterwards, so
	// the receipt's sentence is captured here, where it was written.
	s.status = m.Status()
}

// ----------------------------------------------------------- oracle plumbing ---

// oracleEnv is the environment every tool call runs under: env -i plus the
// scratch tree, so the user's real registry cannot answer for us (F22's
// measurement lesson).
func (s *story) oracleEnv() []string {
	return []string{
		"HOME=" + s.root,
		"XDG_CONFIG_HOME=" + filepath.Join(s.root, ".config"),
		"XDG_DATA_HOME=" + filepath.Join(s.root, ".local", "share"),
		"XDG_CONFIG_DIRS=" + filepath.Join(s.root, "etc", "xdg"),
		"XDG_DATA_DIRS=/usr/local/share:/usr/share",
		"XDG_CURRENT_DESKTOP=XFCE",
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"NO_COLOR=1",
		// gio would otherwise talk to the session bus and learn the REAL
		// desktop's defaults (F22's "leaked through env" trap).
		"DBUS_SESSION_BUS_ADDRESS=",
		"DISPLAY=",
		"GIO_USE_UNIX_FUSION=",
	}
}

// try runs one oracle and returns its combined output plus the exit code.
func (s *story) try(t *testing.T, name string, args ...string) (string, int) {
	t.Helper()
	cmd := append(append([]string{"-i"}, s.oracleEnv()...), append([]string{name}, args...)...)
	c := exec.Command("env", cmd...)
	var buf bytes.Buffer
	c.Stdout = &buf
	c.Stderr = &buf
	err := c.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("run %s: %v", name, err)
	}
	return buf.String(), code
}

// run runs one oracle and fails when it does not start; the exit code is
// returned to the caller's judgement.
func (s *story) run(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, code := s.try(t, name, args...)
	if code != 0 && !strings.Contains(out, "No ") {
		t.Logf("%s %v exited %d: %s", name, args, code, out)
	}
	return out
}

// mustRun runs a tool that must succeed.
func (s *story) mustRun(t *testing.T, name string, args ...string) {
	t.Helper()
	out, code := s.try(t, name, args...)
	if code != 0 {
		t.Fatalf("%s %v exited %d: %s", name, args, code, out)
	}
}

func (s *story) code(t *testing.T, name string, args ...string) int {
	t.Helper()
	_, code := s.try(t, name, args...)
	return code
}

// ------------------------------------------------------------- file helpers ---

func (s *story) read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func (s *story) bytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

// sectionLines is one section's key → value map, from the written bytes.
func sectionLines(t *testing.T, body, name string) map[string]string {
	t.Helper()
	out := map[string]string{}
	sec := ""
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") {
			sec = strings.Trim(l, "[]")
			continue
		}
		if sec != name || l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if ok {
			out[k] = v
		}
	}
	return out
}

func (s *story) restore(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatalf("restore %s: %v", path, err)
	}
}

// checkRegistry is the byte-level promise: the comment, the blank line, the
// unrelated line and the mode all survive, and the only additions are the
// lines the plan named.
func (s *story) checkRegistry(t *testing.T) {
	t.Helper()
	got := s.read(t, s.registry)
	fi, err := os.Stat(s.registry)
	if err != nil {
		t.Fatal(err)
	}
	if p := fi.Mode().Perm(); p != s.modeBefore {
		t.Errorf("the registry mode changed from %v to %v (F3: we never widen)", s.modeBefore, p)
	}
	if !strings.HasPrefix(got, "# zen-def story registry — this comment must survive\n") {
		t.Errorf("the leading comment is gone:\n%s", got)
	}
	if !strings.Contains(got, "text/plain=org.kde.kate.desktop") {
		t.Errorf("an untouched default was lost:\n%s", got)
	}
	// Every original line is still there, and the additions are the section
	// header, one blank line, and the lines naming OUR id.
	before := map[string]int{}
	for _, l := range s.linesBefore {
		before[l]++
	}
	after := map[string]int{}
	for _, l := range strings.Split(strings.TrimRight(got, "\n"), "\n") {
		after[l]++
	}
	var added, removed []string
	for l, n := range before {
		if after[l] < n {
			removed = append(removed, l)
		}
	}
	for l, n := range after {
		if n > before[l] {
			added = append(added, l)
		}
	}
	sort.Strings(added)
	if len(removed) > 0 {
		sort.Strings(removed)
		t.Errorf("lines the write removed: %q", removed)
	}
	for _, l := range added {
		if l == "" || strings.HasPrefix(l, "[") {
			continue // the new section and its blank line
		}
		if !strings.Contains(l, s.id) {
			t.Errorf("a line the write added names somebody else: %q", l)
		}
	}
	if len(added) == 0 {
		t.Fatalf("the registry gained no line at all:\n%s", got)
	}
	// The two sections keep their own value grammar (F3): a default is a bare
	// id, an association is a ";"-terminated list.
	defs := sectionLines(t, got, "Default Applications")
	adds := sectionLines(t, got, "Added Associations")
	if len(defs) == 0 {
		t.Fatalf("no [Default Applications] lines:\n%s", got)
	}
	for _, l := range defs {
		if strings.HasSuffix(l, ";") {
			t.Errorf("a [Default Applications] line is terminated like a list: %q", l)
		}
	}
	for _, l := range adds {
		if !strings.HasSuffix(l, ";") {
			t.Errorf("an [Added Associations] line is not a list: %q", l)
		}
	}
	// Every type of the shipped WebBrowser bundle, in both sections: the list
	// comes from the table the wizard wrote from, so a bundle edit cannot make
	// this loop silently check a stale five.
	for _, typ := range mime.DefaultRoleTable().Types(mime.RoleWebBrowser) {
		if _, ok := defs[string(typ)]; !ok {
			t.Errorf("[Default Applications] has no line for %s:\n%s", typ, got)
		}
		if _, ok := adds[string(typ)]; !ok {
			t.Errorf("[Added Associations] has no line for %s (F24):\n%s", typ, got)
		}
	}
	t.Logf("added lines: %q", added)
}

// inList reports whether id is one of the entries under a "Section:" header of
// a tool's output (gio's list format: a header line, then tab-indented items).
func inList(out, header, id string) bool {
	i := strings.Index(out, header)
	if i < 0 {
		return false
	}
	for _, l := range strings.Split(out[i+len(header):], "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasSuffix(l, ":") {
			if l != "" {
				return false // the next section began
			}
			continue
		}
		if l == id {
			return true
		}
	}
	return false
}

// requireTools skips the test when an oracle is not installed.
func requireTools(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed on this box: %v", tool, err)
		}
	}
}
