package mime

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// f30Oracle is the sniff table measured with gio info -a standard::content-type
// and xdg-mime query filetype (the two agree on every row) over extensionless
// inputs, plan §2 F30. It is copied, not re-derived: every row is the
// authoritative answer for sniffBytes, and the inputs here are the literal
// F30 inputs.
var f30Oracle = []struct {
	name    string
	content string
	want    Type
}{
	{"empty", "", "application/x-zerosize"},
	{"nul", "abc\x00def", "application/octet-stream"},
	{"escape", "\x1b-morse code in a file", "application/octet-stream"},
	{"invalid-utf8", "a\xff\xfdbb", "text/plain"}, // correction: NOT octet-stream
	{"pdf", "%PDF-1.4\n%\xb5\xb5\xb5\xb5\n", "application/pdf"},
	{"zip", "PK\x03\x04stub", "application/zip"},
	{"gzip", "\x1f\x8b\x08\x00stub", "application/gzip"},         // correction: was missing
	{"bzip2", "BZh91AY&SYstub", "application/x-bzip2"},           // correction: was missing
	{"zstd", "\x28\xb5\x2f\xfd\x00\x00stub", "application/zstd"}, // correction: application/zstd, not x-zstd
	{"elf", "\x7fELF\x02\x01\x01\x00stub", "application/x-executable"},
	{"xml", "<?xml version=\"1.0\"?><a/>", "application/xml"}, // correction: application/xml
	{"xz", "\x5d\x00\x00=\x00stub", "application/octet-stream"},
	{"matroska", "\x1a\x45\xdf\xa3\x01\x00stub", "application/octet-stream"},
	{"shellscript", "#!/bin/sh\necho hi\n", "text/x-shellscript"},
}

// TestSniffOracleTableF30 asserts the ladder against the measured table —
// the bytes form via sniffBytes, and the same rows again through Sniff on
// real files, so the read path is pinned too.
func TestSniffOracleTableF30(t *testing.T) {
	dir := t.TempDir()
	for _, c := range f30Oracle {
		t.Run(c.name, func(t *testing.T) {
			got := sniffBytes([]byte(c.content), int64(len(c.content)))
			if got != c.want {
				t.Errorf("sniffBytes(%q) = %s, want %s", c.name, got, c.want)
			}
			if c.name == "empty" {
				return // writing a zero-byte file and reading it back is TestUTF8AndZeroSizeShortcuts
			}
			p := filepath.Join(dir, c.name)
			if err := os.WriteFile(p, []byte(c.content), 0o644); err != nil {
				t.Fatalf("write: %v", err)
			}
			got, err := Sniff(p)
			if err != nil {
				t.Fatalf("Sniff(%s): %v", c.name, err)
			}
			if got != c.want {
				t.Errorf("Sniff(%s) = %s, want %s", c.name, got, c.want)
			}
		})
	}
}

// TestUTF8AndZeroSizeShortcuts pins the two branches the old ladder got
// wrong by guessing: invalid UTF-8 ALONE is still text/plain (F30), and an
// empty file is application/x-zerosize, both from Sniff, from sniffBytes and
// from FromPath. It also proves the 8 KiB window: a control byte that starts
// past the head cannot flip a text file to octet-stream, because we never
// read that far.
func TestUTF8AndZeroSizeShortcuts(t *testing.T) {
	// sniffBytes directly: the F30 row verbatim, and its neighbours.
	if got := sniffBytes([]byte("a\xff\xfdbb"), 5); got != "text/plain" {
		t.Errorf("invalid UTF-8 = %s, want text/plain (F30 correction)", got)
	}
	if got := sniffBytes([]byte("caf\xe9"), 4); got != "text/plain" {
		t.Errorf("Latin-1 text = %s, want text/plain", got)
	}
	if got := sniffBytes(nil, 0); got != "application/x-zerosize" {
		t.Errorf("empty = %s, want application/x-zerosize", got)
	}
	// 0x7f (DEL) is not a C0 control: only 0x00-0x1f make a file binary.
	if got := sniffBytes([]byte("a\x7fb"), 3); got != "text/plain" {
		t.Errorf("DEL byte = %s, want text/plain (the branch says NUL or C0)", got)
	}
	// The five allowed controls keep text plain.
	for _, c := range []byte("\t\n\v\f\r") {
		if got := sniffBytes([]byte("a"+string(c)+"b"), 3); got != "text/plain" {
			t.Errorf("control %#02x = %s, want text/plain", c, got)
		}
	}

	dir := t.TempDir()
	d := loadFixture(t, Extra{})

	// Empty through every door.
	empty := filepath.Join(dir, "nothing")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got, err := Sniff(empty); err != nil || got != "application/x-zerosize" {
		t.Errorf("Sniff(empty) = %q (%v), want application/x-zerosize", got, err)
	}
	if got, by, err := d.FromPath(empty); err != nil || got != "application/x-zerosize" || by != ByContent {
		t.Errorf("FromPath(empty) = %s/%v (%v), want application/x-zerosize by content", got, by, err)
	}

	// Invalid UTF-8 through every door (name chosen so no real-system rule
	// can answer it either).
	bad := filepath.Join(dir, "utf8-\xf9\x2dprobe")
	if err := os.WriteFile(bad, []byte("a\xff\xfdbb"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got, err := Sniff(bad); err != nil || got != "text/plain" {
		t.Errorf("Sniff(invalid utf8) = %q (%v), want text/plain", got, err)
	}
	if got, by, err := d.FromPath(bad); err != nil || got != "text/plain" || by != ByContent {
		t.Errorf("FromPath(invalid utf8) = %s/%v (%v), want text/plain by content", got, by, err)
	}

	// The 8 KiB window: NUL at offset 9000 is never read, NUL at 100 is.
	far := bytes.Join([][]byte{bytes.Repeat([]byte("a"), 9000), []byte{0x00}, []byte("tail")}, nil)
	fp := filepath.Join(dir, "far-control")
	if err := os.WriteFile(fp, far, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got, err := Sniff(fp); err != nil || got != "text/plain" {
		t.Errorf("Sniff(NUL at 9000) = %q (%v), want text/plain: only the first 8 KiB are read", got, err)
	}
	near := bytes.Join([][]byte{[]byte("head"), []byte{0x00}, bytes.Repeat([]byte("a"), 9000)}, nil)
	np := filepath.Join(dir, "near-control")
	if err := os.WriteFile(np, near, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if got, err := Sniff(np); err != nil || got != "application/octet-stream" {
		t.Errorf("Sniff(NUL at 4) = %q (%v), want application/octet-stream", got, err)
	}
	if fi, err := os.Stat(fp); err == nil && fi.Size() <= sniffLimit {
		t.Errorf("the far-control fixture is only %d bytes; it must exceed the %d-byte window", fi.Size(), sniffLimit)
	}
}

// TestSniffErrorsNotGuesses: Sniff on a missing path and on a directory
// return errors; they never answer octet-stream for a file they could not
// read (the F23 lesson again, one layer down).
func TestSniffErrorsNotGuesses(t *testing.T) {
	dir := t.TempDir()
	if got, err := Sniff(filepath.Join(dir, "nope")); err == nil {
		t.Errorf("Sniff(missing) = %s, want an error", got)
	}
	if got, err := Sniff(dir); err == nil {
		t.Errorf("Sniff(directory) = %s, want an error", got)
	}
}
