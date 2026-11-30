package ui

// Plan §4's quiet promise, promoted to a test: the developer's own mount
// point — the one that used to appear in story_test.go's browser hunt and in
// half a dozen test literals — must appear in NO Go file in this repository,
// so a fresh clone on another machine never inherits a path it cannot stat.
// story_test.go's portableFirefox() is the reason the rule exists (it finds
// the host's portable browser by searching, not by naming it); this test is
// what keeps the rule from rotting back.

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// hostPathPrefix is the forbidden literal, spelled in pieces so that this
// file — which searches for it — does not itself contain it.
var hostPathPrefix = "/media/" + "jang"

// TestNoHostPathInGoFiles walks the repository and fails on every Go file (and
// line) that names the host path.
func TestNoHostPathInGoFiles(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("repo root: %v", err)
	}
	var hits []string
	seen := 0
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "bin", "node_modules":
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		seen++
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for line := 1; sc.Scan(); line++ {
			if strings.Contains(sc.Text(), hostPathPrefix) {
				rel, _ := filepath.Rel(root, p)
				hits = append(hits, rel+":"+strconv.Itoa(line))
			}
		}
		return sc.Err()
	})
	if walkErr != nil {
		t.Fatalf("walk %s: %v", root, walkErr)
	}
	// A walk that found nothing is a broken walk, not a clean tree.
	if seen < 40 {
		t.Fatalf("scanned only %d Go files under %s: the walk is broken", seen, root)
	}
	if len(hits) != 0 {
		t.Errorf("%q appears in %d Go file(s), plan §4 says none: %v",
			hostPathPrefix, len(hits), hits)
	}
	t.Logf("%d Go files scanned, none names the host path", seen)
}
