package mime

// This file is the ONLY place in the package that imports os/exec, and it is
// a _test.go: the no-exec-gate excludes test files on purpose (Makefile),
// because oracles may compare but must never decide (§4, D2). Note F18:
// `gio mime <path>` is broken on this host — content-type questions go
// through `gio info -a standard::content-type` and `xdg-mime query filetype`.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/xdg"
)

// haveTool is the plan's guard: an oracle that is not installed skips, it
// never fails the build.
func haveTool(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// skipWithoutOracles skips unless a comparison is possible at all: -short
// always skips, a box without the real shared-mime-info has nothing to agree
// with, and a box with neither gio nor xdg-mime has no oracle.
func skipWithoutOracles(t *testing.T) xdg.Env {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping live oracle comparison in -short mode")
	}
	if !haveTool("gio") && !haveTool("xdg-mime") {
		t.Skip("no gio and no xdg-mime on this box: nothing to compare against")
	}
	if !isDir(filepath.Dir(realMimeTypes)) {
		t.Skipf("no system shared-mime-info (%s): the oracles would be guessing too", realMimeTypes)
	}
	return xdg.Load()
}

// oracleRun executes one oracle command and returns its trimmed stdout. HOME
// points at a scratch directory: the tools may read whatever SYSTEM data they
// like, but the real user's $HOME is never opened, and no failure path
// prints the environment (only argv[0], stderr, and the file's base name
// appear in messages — no secrets, no env dumps).
func oracleRun(t *testing.T, home string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "HOME="+home)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s: %s", args[0], msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// gioContentType parses the one attribute line `gio info -a` prints.
func gioContentType(out string) (Type, bool) {
	const key = "standard::content-type:"
	for _, line := range strings.Split(out, "\n") {
		if _, v, ok := strings.Cut(line, key); ok {
			return Type(strings.TrimSpace(v)), true
		}
	}
	return "", false
}

// oracleFiles is the comparison set: every input EXTENSIONLESS, so no glob
// can answer and the content must decide (that is the ladder under test),
// and every expected answer is a row of the F30 table, not a derivation.
var oracleFiles = []struct {
	name    string
	content string
	want    Type
}{
	{"zenplain", "a = 1\nb = 2\n", "text/plain"},
	{"zensheb", "#!/bin/sh\necho hi\n", "text/x-shellscript"},
	{"zenbinary", "Key=Value\x00\x01\x02\xff", "application/octet-stream"},
	{"zenempty", "", "application/x-zerosize"},
	{"zenpdf", "%PDF-1.4\n%\xb5\xb5\xb5\xb5\nstream\n", "application/pdf"},
	{"zenzip", "PK\x03\x04\x14\x00stub", "application/zip"},
	{"zengzip", "\x1f\x8b\x08\x00stub", "application/gzip"},
	{"zenbzip2", "BZh91AY&SYstub", "application/x-bzip2"},
	{"zenzstd", "\x28\xb5\x2f\xfd\x00stub", "application/zstd"},
	{"zenelf", "\x7fELF\x02\x01\x01\x00stub", "application/x-executable"},
	{"zenxml", "<?xml version=\"1.0\"?><a/>\n", "application/xml"},
	{"zenxz", "\x5d\x00\x00=\x00stub", "application/octet-stream"},
	{"zenutf8", "a\xff\xfdbb", "text/plain"},
	{"zenesc", "\x1b[31mred\x1b[0m\n", "application/octet-stream"},
}

// TestOracleLiveAgreement runs the real gio and xdg-mime over generated
// extensionless files in t.TempDir() and requires that our FromPath agrees
// with them (F30 measured the two tools agreeing with each other on every
// one of these rows; here they must also agree with us). A missing tool
// skips its half; the file set and the expected answers come from the plan,
// not from the tools.
func TestOracleLiveAgreement(t *testing.T) {
	e := skipWithoutOracles(t)
	d, _ := Load(e, Extra{})
	home := t.TempDir() // passed to the tools as $HOME; ours stays untouched

	dir := t.TempDir()
	var gioRan, xdgRan, compared int
	for _, c := range oracleFiles {
		p := filepath.Join(dir, c.name)
		if err := os.WriteFile(p, []byte(c.content), 0o644); err != nil {
			t.Fatalf("write %s: %v", c.name, err)
		}

		got, by, err := d.FromPath(p)
		if err != nil {
			t.Errorf("FromPath(%s): %v", c.name, err)
			continue
		}
		if by != ByContent {
			t.Errorf("FromPath(%s) answered by %s; every name here is extensionless and unruled", c.name, by)
		}
		if got != c.want {
			t.Errorf("FromPath(%s) = %s, want %s (F30)", c.name, got, c.want)
		}

		if haveTool("gio") {
			out, err := oracleRun(t, home, "gio", "info", "-a", "standard::content-type", p)
			if err != nil {
				t.Errorf("gio info %s: %v", c.name, err)
			} else if gt, ok := gioContentType(out); !ok {
				t.Errorf("gio printed no content-type line for %s", c.name)
			} else {
				gioRan++
				if gt != got {
					t.Errorf("gio says %s for %s, we say %s", gt, c.name, got)
				}
			}
		}
		if haveTool("xdg-mime") {
			out, err := oracleRun(t, home, "xdg-mime", "query", "filetype", p)
			if err != nil {
				t.Errorf("xdg-mime query filetype %s: %v", c.name, err)
			} else {
				xt := Type(out)
				xdgRan++
				if xt != got {
					t.Errorf("xdg-mime says %s for %s, we say %s", xt, c.name, got)
				}
			}
		}
		compared++
	}

	if gioRan == 0 && xdgRan == 0 {
		t.Skip("neither oracle could be run")
	}
	t.Logf("live oracle agreement: %d files compared, gio ran %d times, xdg-mime ran %d times",
		compared, gioRan, xdgRan)
}
