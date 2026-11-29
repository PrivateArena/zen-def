package desktop

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"zen-def/internal/xdg"
)

// TestEncodeIdentity is the phase-4b census (plan §6): for EVERY real system
// entry — parse (phase 4a) → RenderEntry → re-parse → the KEY/VALUE SET must
// be identical. Byte-identity is explicitly not expected: key order, list
// terminators, boolean spelling, Exec re-quoting and locale-variant placement
// legitimately change. Classes whose values only changed CANONICAL FORM
// (bool-spelling, list-format, mime-normalized, exec-requote) are counted and
// reported; anything else (a key appearing/vanishing, a value that changed
// meaning) fails the test.
func TestEncodeIdentity(t *testing.T) {
	const sysApps = "/usr/share/applications" // test-only: the real system dir, read-only
	if fi, err := os.Stat(sysApps); err != nil || !fi.IsDir() {
		t.Skipf("%s absent on this box", sysApps)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_DIRS", "/usr/share")
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(home, "no-etc-xdg"))
	t.Setenv("LANGUAGE", "en")
	env := xdg.LoadUnder("") // unrooted: the real filesystem

	apps, rep := Catalog(env)
	if rep.Parsed == 0 {
		t.Skip("catalog found nothing")
	}
	tmp := t.TempDir()

	type sample struct{ file, key, a, b string }
	classes := map[string][]sample{}
	record := func(class, file, key, a, b string) {
		classes[class] = append(classes[class], sample{file, key, a, b})
	}

	var byteIdent, semIdent, withExtra int
	hard := 0
	for _, a := range apps {
		orig := a.Entry()
		if len(orig.Extra) > 0 {
			withExtra++
		}
		out, err := RenderEntry(orig)
		if err != nil {
			t.Errorf("RenderEntry(%s): %v", a.ID, err)
			continue
		}
		if raw, err := os.ReadFile(a.SourcePath); err == nil && bytes.Equal(raw, out) {
			byteIdent++
		}
		// Re-parse the rendered bytes.
		p := filepath.Join(tmp, a.ID)
		if err := os.WriteFile(p, out, 0o644); err != nil {
			t.Fatal(err)
		}
		back, err := readEntry(env, p)
		if err != nil {
			t.Errorf("re-parse %s: %v", a.ID, err)
			continue
		}
		diffs := semanticDiff(orig, back)
		if len(diffs) == 0 {
			semIdent++
		}
		for _, d := range diffs {
			record(d.class, a.ID, d.key, d.a, d.b)
			switch d.class {
			case "key-missing", "key-extra", "value-changed", "list-changed",
				"group-count", "group-missing", "group-order":
				hard++
			}
		}
	}

	names := make([]string, 0, len(classes))
	for c := range classes {
		names = append(names, c)
	}
	sort.Strings(names)
	t.Logf("ENCODE IDENTITY: parsed=%d byte-identical=%d semantic-identical=%d entries-with-extra-groups=%d",
		rep.Parsed, byteIdent, semIdent, withExtra)
	for _, c := range names {
		s := classes[c]
		t.Logf("  class %-16s %4d occurrence(s), e.g. %s key %q: %q -> %q", c, len(s), s[0].file, s[0].key, truncate(s[0].a), truncate(s[0].b))
	}
	if hard != 0 {
		t.Errorf("%d hard identity violations (key set changed or value meaning changed) — see classes above", hard)
	}
}

func truncate(s string) string {
	if len(s) > 80 {
		return s[:80] + "…"
	}
	return s
}

type diff struct{ class, key, a, b string }

// semanticDiff compares two parsed entries the way the identity contract
// means it: same key set, and every value either identical or a canonical
// re-spelling of the same parsed meaning. Since 4c that includes the file's
// OTHER groups ([Desktop Action …]), which have no canonical re-spelling: any
// difference there is a hard class (F35).
func semanticDiff(orig, back Entry) []diff {
	var out []diff
	out = append(out, extraDiff(orig, back)...)
	check := func(k string) {
		ov, ook := orig.Keys[k]
		bv, bok := back.Keys[k]
		if !ook {
			out = append(out, diff{"key-extra", k, "", bv})
			return
		}
		if !bok {
			out = append(out, diff{"key-missing", k, ov, ""})
			return
		}
		if ov == bv {
			return
		}
		base, _, _ := splitKey(k)
		switch kindOf(base) {
		case vBool:
			if parseBool(ov) == parseBool(bv) {
				out = append(out, diff{"bool-spelling", k, ov, bv})
			} else {
				out = append(out, diff{"value-changed", k, ov, bv})
			}
		case vList:
			if listsEqual(ov, bv, strings.EqualFold(base, "MimeType")) {
				if strings.EqualFold(base, "MimeType") {
					out = append(out, diff{"mime-normalized", k, ov, bv})
				} else {
					out = append(out, diff{"list-format", k, ov, bv})
				}
			} else {
				out = append(out, diff{"list-changed", k, ov, bv})
			}
		case vString:
			if base == "Exec" && execTokensEqual(ov, bv) {
				out = append(out, diff{"exec-requote", k, ov, bv})
			} else {
				out = append(out, diff{"value-changed", k, ov, bv})
			}
		default:
			out = append(out, diff{"value-changed", k, ov, bv})
		}
	}
	keys := map[string]bool{}
	for k := range orig.Keys {
		keys[k] = true
	}
	for k := range back.Keys {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		check(k)
	}
	return out
}

// keySetDiff is the strict variant used by TestRenderEntry: any semantic
// difference at all is a failure string.
func keySetDiff(orig, back Entry) []string {
	var out []string
	for _, d := range semanticDiff(orig, back) {
		// Canonical re-spellings are fine for the golden round trip too, as
		// long as they are only format: report the hard ones plus exec/list
		// changes that altered meaning.
		switch d.class {
		case "bool-spelling", "list-format", "mime-normalized", "exec-requote":
			continue
		}
		out = append(out, fmt.Sprintf("%s: %s %q -> %q", d.class, d.key, d.a, d.b))
	}
	return out
}

// groupLines is one extra group rendered back to the file lines it stands
// for (header first): the round-trip contract compares spelling, order and
// raw values, not a normalised view of them.
func groupLines(g ExtraGroup) []string {
	out := make([]string, 0, len(g.Keys)+1)
	out = append(out, "["+g.Name+"]")
	for _, kv := range g.Keys {
		out = append(out, kv.line())
	}
	return out
}

// extraDiff compares the non-[Desktop Entry] groups of two parsed entries:
// the same groups in the same order, each with the same keys in the same
// order and the same raw values. Every class it reports is a hard one — a
// group or a key that came back different.
func extraDiff(orig, back Entry) []diff {
	var out []diff
	if len(orig.Extra) != len(back.Extra) {
		out = append(out, diff{"group-count", "groups",
			fmt.Sprint(len(orig.Extra)), fmt.Sprint(len(back.Extra))})
	}
	for i, a := range orig.Extra {
		if i >= len(back.Extra) {
			out = append(out, diff{"group-missing", a.Name, "", ""})
			continue
		}
		b := back.Extra[i]
		if a.Name != b.Name {
			out = append(out, diff{"group-order", a.Name, b.Name, ""})
			continue
		}
		la, lb := groupLines(a), groupLines(b)
		for j, x := range la {
			switch {
			case j >= len(lb):
				out = append(out, diff{"key-missing", a.Name, x, ""})
			case x != lb[j]:
				out = append(out, diff{"value-changed", a.Name, x, lb[j]})
			}
		}
		for j := len(la); j < len(lb); j++ {
			out = append(out, diff{"key-extra", a.Name, "", lb[j]})
		}
	}
	return out
}

func parseBool(s string) bool { return strings.EqualFold(strings.TrimSpace(s), "true") }

// listsEqual compares two raw ';'-list values as parsed lists; when lower is
// set, comparison is case-insensitive (MimeType is normalised at parse).
func listsEqual(a, b string, lower bool) bool {
	la, lb := splitRawList(a), splitRawList(b)
	if len(la) != len(lb) {
		return false
	}
	for i := range la {
		x, y := la[i], lb[i]
		if lower {
			x, y = strings.ToLower(x), strings.ToLower(y)
		}
		if x != y {
			return false
		}
	}
	return true
}

func splitRawList(v string) []string {
	parts := strings.Split(v, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// execTokensEqual compares two Exec values by parsed token values, ignoring
// how each token was quoted (the identity contract's meaning of "same").
func execTokensEqual(a, b string) bool {
	ta, tb := splitExecTokens(a), splitExecTokens(b)
	if len(ta) != len(tb) {
		return false
	}
	for i := range ta {
		if ta[i].value != tb[i].value {
			return false
		}
	}
	return true
}
