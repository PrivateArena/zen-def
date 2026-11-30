package mime

// Canonical is the alias walk that lets a role bundle name one spelling while
// the machine answers with another (text/xml vs application/xml). A cyclic
// aliases file must stop, not spin.

import (
	"path/filepath"
	"testing"
)

func TestCanonicalResolvesAlias(t *testing.T) {
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "aliases"), "text/xml application/xml\n")
	d, _ := loadDirs([]string{dir}, Extra{})
	if got := d.Canonical("text/xml"); got != "application/xml" {
		t.Errorf("Canonical(text/xml) = %s, want application/xml", got)
	}
	// The canonical name is a fixed point, and the walk is case/space-safe.
	if got := d.Canonical(" Application/XML "); got != "application/xml" {
		t.Errorf("Canonical( Application/XML ) = %q, want the normalised name", got)
	}
}

func TestCanonicalUnknownReturnsItself(t *testing.T) {
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "aliases"), "text/xml application/xml\n")
	d, _ := loadDirs([]string{dir}, Extra{})
	if got := d.Canonical("Text/HTML"); got != "text/html" {
		t.Errorf("Canonical(Text/HTML) = %q, want the normalised name unchanged", got)
	}
	// An alias whose target nobody knows still resolves to the target: the
	// aliases file, not the types file, is the authority on the spelling.
	if got := d.Canonical("application/never-heard-of"); got != "application/never-heard-of" {
		t.Errorf("Canonical of an unknown type = %q, want itself", got)
	}
}

func TestCanonicalTransitiveChain(t *testing.T) {
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "aliases"), "a/x b/x\nb/x c/x\n")
	d, _ := loadDirs([]string{dir}, Extra{})
	if got := d.Canonical("a/x"); got != "c/x" {
		t.Errorf("Canonical(a/x) = %q, want the end of the chain c/x", got)
	}
}

func TestCanonicalCyclicChainTerminates(t *testing.T) {
	dir := t.TempDir()
	mustFile(t, filepath.Join(dir, "aliases"), "a/x b/x\nb/x a/x\n")
	d, _ := loadDirs([]string{dir}, Extra{})
	// The walk stops at the name it reaches before the repeat; any answer is
	// acceptable as long as it is one of the two and the call returns.
	if got := d.Canonical("a/x"); got != "a/x" && got != "b/x" {
		t.Errorf("Canonical on a cycle = %q, want a/x or b/x", got)
	}
	// A self-alias must not loop either.
	mustFile(t, filepath.Join(dir, "aliases"), "a/x a/x\n")
	d2, _ := loadDirs([]string{dir}, Extra{})
	if got := d2.Canonical("a/x"); got != "a/x" {
		t.Errorf("Canonical(self-alias) = %q, want a/x", got)
	}
}

func TestCanonicalNilDB(t *testing.T) {
	var d *DB
	if got := d.Canonical(" Text/XML "); got != "text/xml" {
		t.Errorf("nil DB Canonical = %q, want Normalize(t)", got)
	}
}
