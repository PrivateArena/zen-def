package ui

// The two fixture filesystems — testdata/apps (the desktop.Catalog tests) and
// testdata/root-fixture (the rooted demo + UI tests) — carry the same
// applications tree, and the harnesses copy them into a temp root where the
// paths are load-bearing. That means the same .desktop file exists twice, and
// a fix applied in one tree only silently changes what one harness proves.
// This test makes that loud: every file the two trees share is compared byte
// for byte.

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestFixtureTreesAgreeOnSharedFiles pairs testdata/apps with
// testdata/root-fixture and fails on any paired file whose bytes differ.
func TestFixtureTreesAgreeOnSharedFiles(t *testing.T) {
	td := testdataDir(t)
	appsT := walkFixtureTree(t, filepath.Join(td, "apps"))
	rootT := walkFixtureTree(t, filepath.Join(td, "root-fixture"))

	// 1. the same relative path in both trees is the same logical file.
	var pairs [][2]string
	appsLeft, rootLeft := map[string]bool{}, map[string]bool{}
	for rel := range appsT {
		if _, ok := rootT[rel]; ok {
			pairs = append(pairs, [2]string{rel, rel})
			continue
		}
		appsLeft[rel] = true
	}
	for rel := range rootT {
		if _, ok := appsT[rel]; !ok {
			rootLeft[rel] = true
		}
	}

	// 2. otherwise pair by BASENAME, but only where the name is unambiguous
	// on both sides: "firefox.desktop" exists twice inside each tree (the
	// user's copy and the system copy, deliberately different files), and a
	// cross-product of those would compare two different fixtures.
	byBaseApps, byBaseRoot := map[string][]string{}, map[string][]string{}
	for rel := range appsLeft {
		b := filepath.Base(rel)
		byBaseApps[b] = append(byBaseApps[b], rel)
	}
	for rel := range rootLeft {
		b := filepath.Base(rel)
		byBaseRoot[b] = append(byBaseRoot[b], rel)
	}
	var unpaired []string
	for b, a := range byBaseApps {
		r := byBaseRoot[b]
		if len(a) == 1 && len(r) == 1 {
			pairs = append(pairs, [2]string{a[0], r[0]})
			delete(byBaseApps, b)
			delete(byBaseRoot, b)
			continue
		}
	}
	// what is left with the SAME name in both trees could not be matched: say
	// so rather than pretending the comparison happened.
	for b, a := range byBaseApps {
		if len(byBaseRoot[b]) == 0 {
			continue
		}
		for _, rel := range a {
			unpaired = append(unpaired, "apps/"+rel)
		}
	}
	for b, r := range byBaseRoot {
		if len(byBaseApps[b]) == 0 {
			continue
		}
		for _, rel := range r {
			unpaired = append(unpaired, "root-fixture/"+rel)
		}
	}

	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i][0] != pairs[j][0] {
			return pairs[i][0] < pairs[j][0]
		}
		return pairs[i][1] < pairs[j][1]
	})

	var diverging, checked []string
	for _, p := range pairs {
		a, b := appsT[p[0]], rootT[p[1]]
		if !bytes.Equal(a, b) {
			ha, hb := sha256.Sum256(a), sha256.Sum256(b)
			diverging = append(diverging, fmt.Sprintf(
				"apps/%s and root-fixture/%s differ (%d bytes %x vs %d bytes %x)",
				p[0], p[1], len(a), ha[:4], len(b), hb[:4]))
			continue
		}
		checked = append(checked, p[0])
	}
	sort.Strings(unpaired)

	if len(diverging) != 0 {
		t.Errorf("%d fixture file(s) are shared by the two harnesses but no longer byte-identical — "+
			"a fix landed in one harness only:\n  %s", len(diverging), strings.Join(diverging, "\n  "))
	}
	if len(checked) < 17 {
		t.Errorf("only %d paired files compared; the trees share %d: did a fixture move?",
			len(checked), len(pairs))
	}
	t.Logf("%d paired file(s) are byte-identical across the two harness trees; "+
		"%d same-basename file(s) stay unpaired on purpose (different logical files)",
		len(checked), len(unpaired))
	for _, rel := range unpaired {
		t.Logf("  unpaired: %s", rel)
	}
}

// walkFixtureTree returns every regular file under root, keyed by slash-separated
// path relative to root.
func walkFixtureTree(t testing.TB, root string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = b
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	if len(out) == 0 {
		t.Fatalf("%s holds no fixture files", root)
	}
	return out
}
