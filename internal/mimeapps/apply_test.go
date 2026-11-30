package mimeapps

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// TestApplyPreservesModeAndSymlink is F3 plus F12: the live registry is 0644 and
// a competitor changed 0640 to 0644; another replaced a symlinked registry with a
// regular file and destroyed the user's dotfiles layout.
func TestApplyPreservesModeAndSymlink(t *testing.T) {
	s := newScratch(t)
	reg := s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o640)

	d := mustLoad(t, reg)
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/html"), "firefox.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(p); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	fi, err := os.Stat(reg)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o640 {
		t.Errorf("mode = %o, want the original 0640 (we never widen, F3)", fi.Mode().Perm())
	}

	// And the mode a NEW file gets is the one xdg names (GLib's 0600 choice),
	// not a number this test repeats from the production file.
	fresh := filepath.Join(s.Home, "brand/new/mimeapps.list")
	fd := mustWriteAndLoadMissing(t, fresh)
	fp, err := PlanSetDefault(s.Env, fd, mime.Type("text/plain"), "kate.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(fp); err != nil {
		t.Fatalf("Apply new file: %v", err)
	}
	if fi, err := os.Stat(fresh); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != xdg.UserRegistryFileMode {
		t.Errorf("new file mode = %o, want the named creation mode %o",
			fi.Mode().Perm(), xdg.UserRegistryFileMode)
	}
	if di, err := os.Stat(filepath.Dir(fresh)); err != nil {
		t.Fatal(err)
	} else if di.Mode().Perm() != xdg.UserRegistryDirMode {
		t.Errorf("created directory mode = %o, want the named creation mode %o",
			di.Mode().Perm(), xdg.UserRegistryDirMode)
	}
}

// TestApplySymlinkPreserved is the F12 case on its own: the registry is a symlink,
// the plan writes, and afterwards the symlink is still a symlink holding the
// change in its target.
func TestApplySymlinkPreserved(t *testing.T) {
	s := newScratch(t)
	target := s.put("dotfiles/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	link := filepath.Join(s.Config, "mimeapps.list")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	d := mustLoad(t, link)
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "firefox.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Apply(p)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the symlink was replaced by a regular file (F12): mode %v", fi.Mode())
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "text/plain=firefox.desktop") {
		t.Errorf("the target does not hold the change: %q", got)
	}
	if _, err := os.Stat(link + ".tmp"); err == nil {
		t.Error("a stray temporary file was left behind")
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "symlink") {
		t.Errorf("the receipt should mention the write-through: %q", r.Notes)
	}
	// The link still points where it did.
	if dst, _ := os.Readlink(link); dst != target {
		t.Errorf("link target changed to %q", dst)
	}
}

// TestApplyRejectsExternalEdit is the fingerprint rule: if the file changed under
// us between plan and apply, nothing is written and the error names the file.
func TestApplyRejectsExternalEdit(t *testing.T) {
	s := newScratch(t)
	reg := s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	d := mustLoad(t, reg)
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "emacs.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}

	// Somebody else edits the file in the meantime (an editor, or this tool's
	// other window).
	edited := "[Default Applications]\ntext/plain=nano.desktop\n"
	if err := os.WriteFile(reg, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	r, err := Apply(p)
	if err == nil {
		t.Fatal("a stale plan was applied")
	}
	if !strings.Contains(err.Error(), reg) {
		t.Errorf("the error must name the file: %v", err)
	}
	if !strings.Contains(err.Error(), "stale") {
		t.Errorf("the error must say the plan is stale: %v", err)
	}
	if got := mustLoad(t, reg).Encode(); string(got) != edited {
		t.Errorf("our write overwrote the external edit:\n%s", got)
	}
	if len(r.Written) != 0 {
		t.Errorf("nothing may be written, got %v", r.Written)
	}
}

// TestPlanRejectsStaleTargetForEveryFile checks the pre-pass: a stale file LATER
// in the list stops the whole plan, so even the first file is untouched.
func TestPlanRejectsStaleTargetForEveryFile(t *testing.T) {
	s := newScratchDesktop(t, "XFCE")
	reg := s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	shadow := s.put(".config/xfce-mimeapps.list", "[Default Applications]\ntext/plain=dolphin.desktop\n", 0o644)

	d := mustLoad(t, reg)
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "firefox.desktop", PlanOptions{AlsoWriteShadow: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Writes) != 2 {
		t.Fatalf("plan should cover both files, got %d writes", len(p.Writes))
	}
	// Only the SECOND file is edited externally.
	if err := os.WriteFile(shadow, []byte("[Default Applications]\ntext/plain=changed.desktop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Apply(p)
	if err == nil {
		t.Fatal("a plan with one stale target applied anyway")
	}
	if !strings.Contains(err.Error(), shadow) {
		t.Errorf("the error must name the stale file %s: %v", shadow, err)
	}
	if got, _ := os.ReadFile(reg); strings.Contains(string(got), "firefox.desktop") {
		t.Error("the first file was written even though the plan was stale")
	}
	if len(r.Written) != 0 {
		t.Errorf("Written = %v, want empty", r.Written)
	}
	if len(r.Skipped) != 2 {
		t.Errorf("Skipped = %v, want both files", r.Skipped)
	}
}

// TestApplyAtomicTemp proves the scratch file is invisible to a "*.list" glob
// during and after the write, that O_EXCL is really used, and that nothing is
// left behind.
func TestApplyAtomicTemp(t *testing.T) {
	dir := t.TempDir()
	reg := filepath.Join(dir, "mimeapps.list")
	mustWrite(t, reg, "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	// A leftover temp name planted in advance: O_EXCL must make us pick another.
	leftover := filepath.Join(dir, tempName("mimeapps.list", 0))
	mustWrite(t, leftover, "do not clobber me", 0o600)

	w := Write{Path: reg, Bytes: []byte("[Default Applications]\ntext/plain=kate.desktop\ntext/html=firefox.desktop\n"), Mode: 0}
	if _, err := ApplyAll([]Write{w}); err != nil {
		t.Fatalf("ApplyAll: %v", err)
	}
	lists, err := filepath.Glob(filepath.Join(dir, "*.list"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range lists {
		if filepath.Base(m) == "mimeapps.list" {
			continue
		}
		t.Errorf("a *.list glob found %s", m)
	}
	tmps, err := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(tmps) != 1 || tmps[0] != leftover {
		t.Errorf("temporary files after the write = %v, want only the planted leftover %s", tmps, leftover)
	}
	if b, _ := os.ReadFile(leftover); string(b) != "do not clobber me" {
		t.Errorf("the O_EXCL path clobbered an existing temp file: %q", b)
	}
	if b, _ := os.ReadFile(reg); !strings.Contains(string(b), "text/html=firefox.desktop") {
		t.Errorf("the write did not land: %q", b)
	}
	// The name shape is what keeps it out of every glob a watcher may run.
	if n := tempName("mimeapps.list", 3); n != ".mimeapps.list.zen-def-3.tmp" {
		t.Errorf("tempName = %q", n)
	}
}

// TestApplyAllOrderAndPartialReceipt is the ordering rule and the honest partial
// failure: the caller lists files by increasing commitment (.desktop, cache,
// registry, helper), and a failure in the middle leaves the earlier ones done,
// names the rest as skipped, and carries the os error text.
func TestApplyAllOrderAndPartialReceipt(t *testing.T) {
	dir := t.TempDir()
	desktop := filepath.Join(dir, ".local/share/applications/firefox.desktop")
	cache := filepath.Join(dir, ".local/share/applications/mimeinfo.cache")
	// The registry path whose parent is a regular FILE: the write must fail.
	blocker := mustWrite(t, filepath.Join(dir, ".config"), "not a directory", 0o644)
	registry := filepath.Join(blocker, "mimeapps.list")
	helper := filepath.Join(dir, ".config-2/xfce4/helpers.rc")

	ws := []Write{
		{Path: desktop, Bytes: []byte("[Desktop Entry]\n")},
		{Path: cache, Bytes: []byte("[MIME Cache]\ntext/html=firefox.desktop;\n")},
		{Path: registry, Bytes: []byte("[Default Applications]\n")},
		{Path: helper, Bytes: []byte("WebBrowser=custom-WebBrowser\n")},
	}
	r, err := ApplyAll(ws)
	if err == nil {
		t.Fatal("expected a failure at the third file")
	}
	if len(r.Written) != 2 || r.Written[0] != desktop || r.Written[1] != cache {
		t.Errorf("Written = %v, want the .desktop then the cache", r.Written)
	}
	if len(r.Skipped) != 2 || r.Skipped[0] != registry || r.Skipped[1] != helper {
		t.Errorf("Skipped = %v, want the failing file and the one after it", r.Skipped)
	}
	if !strings.Contains(err.Error(), registry) {
		t.Errorf("the error must name the file: %v", err)
	}
	if !strings.Contains(err.Error(), "not a directory") && !strings.Contains(err.Error(), "file exists") {
		t.Errorf("the error must carry the os error text: %v", err)
	}
	if _, err := os.Stat(helper); !errors.Is(err, os.ErrNotExist) {
		t.Error("the file after the failure was written anyway")
	}
	if b, _ := os.ReadFile(desktop); string(b) != "[Desktop Entry]\n" {
		t.Error("the earlier file was not written")
	}
	t.Logf("receipt: %s | notes %q", r, r.Notes)
}

// TestCacheNotRewrittenWhenUnchanged: a Write whose bytes already sit on disk is
// skipped, so "Rebuild desktop database" on an up-to-date cache is a no-op and the
// mtime proves it.
func TestCacheNotRewrittenWhenUnchanged(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "mimeinfo.cache")
	body := "[MIME Cache]\ntext/html=firefox.desktop;\n"
	mustWrite(t, cache, body, 0o644)
	before, err := os.Stat(cache)
	if err != nil {
		t.Fatal(err)
	}

	r, err := ApplyAll([]Write{{Path: cache, Bytes: []byte(body)}})
	if err != nil {
		t.Fatalf("ApplyAll: %v", err)
	}
	if len(r.Written) != 0 {
		t.Errorf("Written = %v, want nothing", r.Written)
	}
	if len(r.Skipped) != 1 || r.Skipped[0] != cache {
		t.Errorf("Skipped = %v, want the cache", r.Skipped)
	}
	after, _ := os.Stat(cache)
	if !before.ModTime().Equal(after.ModTime()) {
		t.Error("the unchanged file was rewritten (mtime moved)")
	}

	// The same rule through a plan: setting a default that is already there
	// produces no Write at all (TestNoopWritesZeroBytes), and a document edit
	// that produces identical bytes is dropped by addWrite.
	reg := filepath.Join(dir, "mimeapps.list")
	mustWrite(t, reg, "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	d := mustLoad(t, reg)
	clone := d.clone()
	clone.Set(SectionDefaults, "text/plain", "kate.desktop")
	var p Plan
	p.addDocWrites(d, clone)
	if len(p.Writes) != 0 {
		t.Errorf("an edit that changed nothing produced %d writes", len(p.Writes))
	}
}

// TestPatchKVHelpersRC is the Xfce helper line (F11, T1 step 4): the same
// line-preserving document, no second INI writer, comments kept.
func TestPatchKVHelpersRC(t *testing.T) {
	dir := t.TempDir()
	rc := filepath.Join(dir, "helpers.rc")
	body := "# xfce helper choices, some by hand\nTerminalEmulator=custom-TerminalEmulator\nMailReader=custom-MailReader\n"
	mustWrite(t, rc, body, 0o644)

	w, err := PatchKV(rc, "WebBrowser", "custom-WebBrowser")
	if err != nil {
		t.Fatalf("PatchKV: %v", err)
	}
	got := string(w.Bytes)
	want := "# xfce helper choices, some by hand\nTerminalEmulator=custom-TerminalEmulator\nMailReader=custom-MailReader\nWebBrowser=custom-WebBrowser\n"
	if got != want {
		t.Fatalf("appended:\n%q\nwant\n%q", got, want)
	}
	if _, err := ApplyAll([]Write{w}); err != nil {
		t.Fatalf("ApplyAll: %v", err)
	}
	if fi, _ := os.Stat(rc); fi.Mode().Perm() != 0o644 {
		t.Errorf("mode = %o, want 0644 kept", fi.Mode().Perm())
	}

	// Replacing an existing key rewrites that one line only.
	w2, err := PatchKV(rc, "MailReader", "custom-Betterbird")
	if err != nil {
		t.Fatal(err)
	}
	got2 := string(w2.Bytes)
	want2 := "# xfce helper choices, some by hand\nTerminalEmulator=custom-TerminalEmulator\nMailReader=custom-Betterbird\nWebBrowser=custom-WebBrowser\n"
	if got2 != want2 {
		t.Fatalf("replace:\n%q\nwant\n%q", got2, want2)
	}
	if !strings.Contains(got2, "# xfce helper choices") {
		t.Error("the comment was dropped")
	}

	// A missing file is created, 0600.
	fresh := filepath.Join(dir, "sub", "helpers.rc")
	w3, err := PatchKV(fresh, "WebBrowser", "custom-WebBrowser")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyAll([]Write{w3}); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(fresh); fi.Mode().Perm() != xdg.UserRegistryFileMode {
		t.Errorf("new helpers.rc mode = %o, want the named creation mode %o",
			fi.Mode().Perm(), xdg.UserRegistryFileMode)
	}

	// Applying it, then trying to apply it again, must be refused: the second
	// attempt is planned against bytes the first one replaced.
	if _, err := ApplyAll([]Write{w2}); err != nil {
		t.Fatalf("ApplyAll(w2): %v", err)
	}
	if _, err := ApplyAll([]Write{w2}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Errorf("re-applying a planned Write must be refused as stale, got %v", err)
	}
	for _, badKey := range []string{"", " ", "a=b", "a\nb"} {
		if _, err := PatchKV(rc, badKey, "x"); err == nil {
			t.Errorf("PatchKV accepted key %q", badKey)
		}
	}
}

// TestApplyReportsNothingSetAfterUnset covers the receipt when nothing is left:
// the status line must be able to say "no default" instead of a stale value.
func TestApplyReportsNothingSetAfterUnset(t *testing.T) {
	s := newScratch(t)
	reg := s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	d := mustLoad(t, reg)
	p, err := PlanUnsetDefault(s.Env, d, mime.Type("text/plain"), PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Apply(p)
	if err != nil {
		t.Fatal(err)
	}
	if r.Explicit != "" || r.ExplicitOwner != "" {
		t.Errorf("receipt = %+v, want no explicit value", r)
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "no explicit default") {
		t.Errorf("notes = %q", r.Notes)
	}
	if !bytes.Contains(mustLoad(t, reg).Encode(), []byte("[Default Applications]")) {
		t.Error("the empty section header was churned away")
	}
}

// TestApplyNilAndEmpty covers the degenerate calls.
func TestApplyNilAndEmpty(t *testing.T) {
	if _, err := Apply(nil); err == nil {
		t.Error("Apply(nil) must fail")
	}
	r, err := ApplyAll(nil)
	if err != nil || len(r.Written) != 0 {
		t.Errorf("ApplyAll(nil) = %+v, %v", r, err)
	}
}

// TestInteropXdgMimeAgrees is the oracle check: what we write, xdg-mime reads —
// and what xdg-mime writes, we read without losing bytes. It runs the real tool
// under `env -i` with a scratch HOME only (plan §7), and skips when the tool or
// -short is absent.
func TestInteropXdgMimeAgrees(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: skipping the xdg-mime oracle")
	}
	if _, err := exec.LookPath("xdg-mime"); err != nil {
		t.Skipf("xdg-mime not installed: %v", err)
	}
	home := t.TempDir()
	config := filepath.Join(home, ".config")
	dataHome := filepath.Join(home, ".local/share")
	dataApps := filepath.Join(dataHome, "applications")
	for _, d := range []string{config, dataApps} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// xdg-mime only answers for an application whose entry it can find, so the
	// fixture entry has to be real (F10/F19 are about the cache, not this).
	id := "zenprobe5.desktop"
	entry := "[Desktop Entry]\nType=Application\nName=Zen Probe\nExec=/bin/true\n"
	if err := os.WriteFile(filepath.Join(dataApps, id), []byte(entry), 0o644); err != nil {
		t.Fatal(err)
	}

	env := xdgForScratch(home, config, dataHome)
	reg := filepath.Join(config, "mimeapps.list")
	d := mustWriteAndLoadMissing(t, reg)
	p, err := PlanSetDefault(env, d, mime.Type("text/x-zenprobe5"), id, PlanOptions{AddAssoc: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(p); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	got := xdgMimeQuery(t, home, config, dataHome, "text/x-zenprobe5")
	if got != id {
		t.Fatalf("xdg-mime query default said %q, want exactly %q (bytes we wrote: %q)", got, id, mustLoad(t, reg).Encode())
	}

	// The other direction: xdg-mime writes, we must read it back and re-emit it
	// byte-for-byte (F12: its awk rewrite is a file we did not make).
	if out, err := xdgMimeCmd(t, home, config, dataHome, "default", "zenprobe5.desktop", "text/x-zenprobe6"); err != nil {
		t.Fatalf("xdg-mime default: %v\n%s", err, out)
	}
	after := mustLoad(t, reg)
	raw, err := os.ReadFile(reg)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after.Encode(), raw) {
		t.Errorf("xdg-mime's own output does not round-trip:\n%s", diffLines(raw, after.Encode()))
	}
	if v, ok := after.Get(SectionDefaults, "text/x-zenprobe6"); !ok || v != id {
		t.Errorf("we read xdg-mime's line as %q,%v", v, ok)
	}
	if got := xdgMimeQuery(t, home, config, dataHome, "text/x-zenprobe6"); got != id {
		t.Errorf("xdg-mime agrees with itself on %q? got %q", "text/x-zenprobe6", got)
	}
}

// TestShadowLayoutEndToEnd runs the captured two-file layout of
// testdata/mimeapps-legacy-and-shadow (user registry + session shadow that wins,
// F22) through merge, plan, apply and the shadow opt-in, and proves the legacy
// 0-byte file (F4) is read but never written.
func TestShadowLayoutEndToEnd(t *testing.T) {
	s := newScratchDesktop(t, "XFCE")
	fixtureDir := filepath.Join("..", "..", "testdata", "mimeapps-legacy-and-shadow")
	body, err := os.ReadFile(filepath.Join(fixtureDir, "mimeapps.list"))
	if err != nil {
		t.Fatal(err)
	}
	shadowBody, err := os.ReadFile(filepath.Join(fixtureDir, "xfce-mimeapps.list"))
	if err != nil {
		t.Fatal(err)
	}
	reg := s.put(".config/mimeapps.list", string(body), 0o644)
	shadow := s.put(".config/xfce-mimeapps.list", string(shadowBody), 0o644)
	legacy := s.put(".local/share/applications/mimeapps.list", "", 0o644)

	v, err := Merge(s.Env, Hints{})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if got := v.Default[mime.Type("text/plain")].String(); got != "org.kde.dolphin.desktop" {
		t.Errorf("text/plain = %q, want the shadow's value (F22)", got)
	}

	d := mustLoad(t, reg)
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "firefox.desktop", PlanOptions{AddAssoc: true, AlsoWriteShadow: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Writes) != 2 || p.Writes[0].Path != reg || p.Writes[1].Path != shadow {
		t.Fatalf("writes = %+v", p.Writes)
	}
	r, err := Apply(p)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if r.Explicit != "firefox.desktop" || r.ExplicitOwner != shadow {
		t.Errorf("after writing both files the shadow still owns the type and should not: %+v", r)
	}
	for _, path := range []string{reg, shadow} {
		b, _ := os.ReadFile(path)
		if !strings.Contains(string(b), "text/plain=firefox.desktop") {
			t.Errorf("%s does not hold the change:\n%s", path, b)
		}
	}
	// The comments of the captured files survived the byte-exact patch.
	if b, _ := os.ReadFile(shadow); !strings.Contains(string(b), "# the shadow:") {
		t.Errorf("the shadow's comment was dropped:\n%s", b)
	}
	if b, _ := os.ReadFile(reg); !strings.Contains(string(b), "# pins:") {
		t.Errorf("the registry's comment was dropped:\n%s", b)
	}
	// The legacy file is read, never written (F4).
	if fi, err := os.Stat(legacy); err != nil || fi.Size() != 0 {
		t.Errorf("legacy layer file changed: %v %v", fi, err)
	}
}
