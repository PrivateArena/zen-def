package mimeapps

import (
	"bytes"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/xdg"
)

// Shared scratch helpers for the phase-5 tests. Everything writes under
// t.TempDir(); testdata/ is only ever read (plan §7).

// testdata returns the absolute path of a fixture and checks it exists, so a
// missing fixture is a clear failure instead of a skipped assertion.
func testdata(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatalf("abs %s: %v", name, err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("fixture %s missing: %v", name, err)
	}
	return p
}

// fp joins path parts (the tests never build a path by hand).
func fp(parts ...string) string { return filepath.Join(parts...) }

// sha256Of is the fingerprint helper the identity test compares against.
func sha256Of(b []byte) [32]byte { return sha256.Sum256(b) }

// readTestdata returns a fixture's bytes.
func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(testdata(t, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return b
}

// scratch is a disposable HOME/XDG tree plus the Env that describes it.
type scratch struct {
	t        *testing.T
	Home     string
	Config   string // $HOME/.config
	DataHome string // $HOME/.local/share
	System   string // a fake /usr/share/applications
	Env      xdg.Env
	layers   // the layer lists the Env was built from
}

// layers holds the directory lists a test can grow before recomputing the Env.
type layers struct {
	SystemDirs []string // $XDG_DATA_DIRS
	ConfigDirs []string // $XDG_CONFIG_DIRS
}

func newScratch(t *testing.T) *scratch {
	t.Helper()
	return newScratchDesktop(t, "")
}

// newScratchDesktop builds the same tree for a given XDG_CURRENT_DESKTOP (""
// leaves the variable unset, which is F22's decisive case).
func newScratchDesktop(t *testing.T, desktop string) *scratch {
	t.Helper()
	root := t.TempDir()
	s := &scratch{
		t:        t,
		Home:     root,
		Config:   filepath.Join(root, ".config"),
		DataHome: filepath.Join(root, ".local/share"),
		System:   filepath.Join(root, "usr/share"),
	}
	for _, d := range []string{s.Config, s.DataHome, filepath.Join(s.System, "applications"), filepath.Join(root, "etc/xdg")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	s.SystemDirs = []string{s.System}
	s.ConfigDirs = []string{filepath.Join(root, "etc/xdg")}
	s.Env = s.envFor(desktop)
	return s
}

// envFor rebuilds the Env from the current layer lists.
func (s *scratch) envFor(desktop string) xdg.Env {
	dirs := append([]string(nil), s.SystemDirs...)
	cfgs := append([]string(nil), s.ConfigDirs...)
	env := xdg.FromEnvLookup(func(k string) string {
		switch k {
		case "HOME":
			return s.Home
		case "XDG_CONFIG_HOME":
			return s.Config
		case "XDG_DATA_HOME":
			return s.DataHome
		case "XDG_DATA_DIRS":
			return strings.Join(dirs, ":")
		case "XDG_CONFIG_DIRS":
			return strings.Join(cfgs, ":")
		case "XDG_CURRENT_DESKTOP":
			return desktop
		case "XDG_MENU_PREFIX":
			return "xfce-"
		}
		return ""
	}, s.Home, nil)
	return env
}

// Registry is the path the Env would write.
func (s *scratch) Registry() string { return s.Env.RegistryWriteTarget() }

// setDesktop re-resolves the Env for a different session desktop.
func (s *scratch) setDesktop(desktop string) { s.Env = s.envFor(desktop) }

// put writes a file under the scratch tree.
func (s *scratch) put(rel, content string, mode os.FileMode) string {
	s.t.Helper()
	p := filepath.Join(s.Home, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		s.t.Fatalf("mkdir %s: %v", filepath.Dir(p), err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		s.t.Fatalf("write %s: %v", p, err)
	}
	if err := os.Chmod(p, mode); err != nil {
		s.t.Fatalf("chmod %s: %v", p, err)
	}
	return p
}

// mustLoad loads a document or fails the test.
func mustLoad(t *testing.T, path string) *Doc {
	t.Helper()
	d, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%s): %v", path, err)
	}
	return d
}

// mustMissing loads a document that may not exist yet.
func mustMissing(t *testing.T, path string) *Doc {
	t.Helper()
	d, err := Missing(path, 0o644)
	if err != nil {
		t.Fatalf("Missing(%s): %v", path, err)
	}
	return d
}

// mustWrite writes a document's bytes to a scratch path and returns it.
func mustWrite(t *testing.T, path, content string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod %s: %v", path, err)
	}
	return path
}

// diffLines renders a -u style comparison the tests print, so a reviewer sees
// exactly which bytes moved.
func diffLines(before, after []byte) string {
	b := strings.Split(strings.ReplaceAll(string(before), "\r", ""), "\n")
	a := strings.Split(strings.ReplaceAll(string(after), "\r", ""), "\n")
	var sb strings.Builder
	sb.WriteString("--- before\n+++ after\n")
	lo := 0
	if len(b) < len(a) {
		lo = len(a)
	} else {
		lo = len(b)
	}
	for i := 0; i < lo; i++ {
		var x, y string
		if i < len(b) {
			x = b[i]
		}
		if i < len(a) {
			y = a[i]
		}
		switch {
		case x == y:
			sb.WriteString("  " + x + "\n")
		case x == "":
			sb.WriteString("+ " + y + "\n")
		case y == "":
			sb.WriteString("- " + x + "\n")
		default:
			sb.WriteString("- " + x + "\n")
			sb.WriteString("+ " + y + "\n")
		}
	}
	return sb.String()
}

// showBytes makes CR/NUL/trailing-newline visible in a test log line.
func showBytes(b []byte) string {
	return strings.ReplaceAll(string(b), "\r", `\r`)
}

// ---------------------------------------------------------------------------
// Oracle helpers: the ONLY place this package touches os/exec (plan §4 bans it in
// runtime code; the Makefile gate excludes _test.go).

// xdgForScratch builds the Env that describes a scratch HOME the oracle will also
// see, so our writes and xdg-mime's reads agree on the same paths.
func xdgForScratch(home, config, dataHome string) xdg.Env {
	if dataHome == "" {
		dataHome = filepath.Join(home, ".local/share")
	}
	return xdg.FromEnvLookup(func(k string) string {
		switch k {
		case "HOME":
			return home
		case "XDG_CONFIG_HOME":
			return config
		case "XDG_DATA_HOME":
			return dataHome
		}
		return ""
	}, home, nil)
}

// xdgMimeCmd runs xdg-mime with a scrubbed environment: env -i plus the three
// variables under test, so nothing leaks out of the developer's session (the
// XDG_CURRENT_DESKTOP lesson in F22).
func xdgMimeCmd(t *testing.T, home, config, dataHome string, args ...string) (string, error) {
	t.Helper()
	full := append([]string{
		"-i",
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + config,
		"XDG_DATA_HOME=" + dataHome,
		"XDG_DATA_DIRS=/usr/local/share:/usr/share",
		"PATH=" + os.Getenv("PATH"),
		"xdg-mime",
	}, args...)
	cmd := exec.Command("env", full...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

// xdgMimeQuery asks the oracle what the default for a type is.
func xdgMimeQuery(t *testing.T, home, config, dataHome, typ string) string {
	t.Helper()
	out, err := xdgMimeCmd(t, home, config, dataHome, "query", "default", typ)
	if err != nil {
		t.Fatalf("xdg-mime query default %s: %v\n%s", typ, err, out)
	}
	return strings.TrimSpace(out)
}
