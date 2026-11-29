package desktop

// roundtrip4c_test.go — plan §6 step 4c (F35): the groups of a .desktop file
// other than [Desktop Entry] (the [Desktop Action …] ones real terminals, file
// managers and KDE apps ship) must survive parse → render → parse with every
// key/value intact, and anything this renderer could only invent or drop must
// be REFUSED, not silently rewritten. groupLines/extraDiff live in
// encode_test.go next to semanticDiff, which reports them as hard classes.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"zen-def/internal/xdg"
)

// diffLines renders diff records for a failure message.
func diffLines(ds []diff) []string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = fmt.Sprintf("%s: %s %q -> %q", d.class, d.key, truncate(d.a), truncate(d.b))
	}
	return out
}

// reparse writes rendered bytes to a temp dir and reads them back.
func reparse(t *testing.T, env xdg.Env, dir, name string, data []byte) Entry {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	en, err := readEntry(env, p)
	if err != nil {
		t.Fatalf("re-parse %s: %v", name, err)
	}
	return en
}

func hasExtraGroup(e Entry, name string) bool {
	for _, g := range e.Extra {
		if g.Name == name {
			return true
		}
	}
	return false
}

func kvValue(g ExtraGroup, key string) string {
	for _, kv := range g.Keys {
		if kv.Key == key {
			return kv.Value
		}
	}
	return ""
}

// TestRoundTripKeepsDesktopActions is F35's fix proved on an Alacritty-shaped
// fixture: [Desktop Action New] + Actions=New; + a quoted Exec containing a
// space survive parse → render → parse with every group's key/value set
// identical, the Actions= target still naming a group that exists, and the
// render reaching a FIXED POINT (render #2 == render #3, byte-for-byte).
func TestRoundTripKeepsDesktopActions(t *testing.T) {
	path := filepath.Join(repoRoot(t), "testdata", "actions-alacritty.desktop")
	orig, err := ReadEntry(absTest(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(orig.Extra) != 1 || orig.Extra[0].Name != "Desktop Action New" {
		t.Fatalf("Extra = %+v, want the one [Desktop Action New] group", orig.Extra)
	}
	if len(orig.Unrepresentable) != 0 {
		t.Errorf("Unrepresentable = %v, want none (the group is re-emittable)", orig.Unrepresentable)
	}
	if got := orig.Keys["Actions"]; got != "New;" {
		t.Fatalf("Actions = %q, want %q", got, "New;")
	}

	env := xdg.LoadUnder("")
	tmp := t.TempDir()
	r1, err := RenderEntry(orig)
	if err != nil {
		t.Fatalf("RenderEntry: %v", err)
	}
	if !bytes.Contains(r1, []byte("\n[Desktop Action New]\n")) {
		t.Errorf("render 1 lost the action group:\n%s", r1)
	}
	if !bytes.Contains(r1, []byte(`Exec="/opt/Alacritty App/alacritty" --hold`)) {
		t.Errorf("render 1 re-escaped or re-quoted the action's quoted Exec:\n%s", r1)
	}
	// The action group comes after the [Desktop Entry] block, never before it.
	if i, j := bytes.Index(r1, []byte("[Desktop Entry]")), bytes.Index(r1, []byte("[Desktop Action New]")); i > j {
		t.Errorf("group order wrong:\n%s", r1)
	}

	back := reparse(t, env, tmp, "actions-alacritty.desktop", r1)
	// [Desktop Entry] keys identical (identity classes only)...
	if diffs := keySetDiff(orig, back); len(diffs) != 0 {
		t.Errorf("render→reparse changed keys:\n  %s", strings.Join(diffs, "\n  "))
	}
	// ...and every other group identical line for line.
	if diffs := extraDiff(orig, back); len(diffs) != 0 {
		t.Errorf("render→reparse changed the other groups:\n  %s", strings.Join(diffLines(diffs), "\n  "))
	}
	// Actions= still names a group that exists in the rendered bytes.
	if got := back.Keys["Actions"]; got != "New;" {
		t.Fatalf("re-parsed Actions = %q, want %q", got, "New;")
	}
	if !hasExtraGroup(back, "Desktop Action New") {
		t.Errorf("re-parsed entry has no [Desktop Action New] group: %+v", back.Extra)
	}
	for _, p := range back.Problems {
		if strings.Contains(p, "Action") {
			t.Errorf("re-parse complained about the action group: %q (problems: %v)", p, back.Problems)
		}
	}
	// The action's own keys are readable and untouched.
	if len(back.Extra[0].Keys) != 3 {
		t.Errorf("action group keys = %+v, want the three written lines", back.Extra[0].Keys)
	}
	if v := kvValue(back.Extra[0], "Exec"); v != `"/opt/Alacritty App/alacritty" --hold` {
		t.Errorf("action Exec = %q, want the value verbatim", v)
	}
	if v := kvValue(back.Extra[0], "Name[th]"); v != "เทอร์มินัลใหม่" {
		t.Errorf("action Name[th] = %q, want the raw (still escaped) value", v)
	}

	// Fixed point: the second and third renders are byte-identical.
	r2, err := RenderEntry(back)
	if err != nil {
		t.Fatalf("RenderEntry(render 1): %v", err)
	}
	again := reparse(t, env, tmp, "second-actions-alacritty.desktop", r2)
	r3, err := RenderEntry(again)
	if err != nil {
		t.Fatalf("RenderEntry(render 2): %v", err)
	}
	if !bytes.Equal(r2, r3) {
		t.Errorf("render is not a fixed point\n--- render 2 ---\n%s\n--- render 3 ---\n%s", r2, r3)
	}
	if diffs := extraDiff(back, again); len(diffs) != 0 {
		t.Errorf("second render changed the other groups:\n  %s", strings.Join(diffLines(diffs), "\n  "))
	}
}

// TestRenderEntryRefusesUnrepresentableGroup is the "never silently lose a
// byte the user wrote" rule: keys before any group header, a malformed group
// header, a repeated group name and a repeated [Desktop Entry] are kept (their
// bytes land in Entry.Extra) and REFUSED by RenderEntry. A well-formed extra
// group — and a group holding one line the key grammar rejects, which takes no
// invention to put back — must NOT be refused.
func TestRenderEntryRefusesUnrepresentableGroup(t *testing.T) {
	const head = "[Desktop Entry]\nType=Application\nName=Refuse Me\nExec=app\n"
	cases := []struct {
		name    string
		body    string
		hand    Entry // used instead of body when non-zero
		wantRef bool
		wantCmp string // substring of the expected complaint
	}{
		{
			name:    "keys before any group header",
			body:    "Name=Orphan\nExec=nowhere\n" + head,
			wantRef: true, wantCmp: "before any group header",
		},
		{
			name:    "malformed group header",
			body:    head + "[Desktop Action New\nName=New Terminal\n",
			wantRef: true, wantCmp: "malformed group header",
		},
		{
			name:    "duplicate group name",
			body:    head + "[Desktop Action New]\nName=First\n[Desktop Action New]\nName=Second\n",
			wantRef: true, wantCmp: "duplicate group",
		},
		{
			name:    "duplicate [Desktop Entry]",
			body:    head + "[Desktop Entry]\nComment=Second block\n",
			wantRef: true, wantCmp: "duplicate [Desktop Entry]",
		},
		{
			name: "hand-built group with no name",
			hand: Entry{ID: "hand.desktop",
				Extra: []ExtraGroup{{Name: "", Keys: []KV{{Key: "Name", Value: "x"}}}}},
			wantRef: true, wantCmp: "no name",
		},
		{
			name: "hand-built second [Desktop Entry]",
			hand: Entry{ID: "hand.desktop",
				Extra: []ExtraGroup{{Name: "Desktop Entry"}}},
			wantRef: true, wantCmp: "repeats [Desktop Entry]",
		},
		{
			name: "hand-built group name with brackets",
			hand: Entry{ID: "hand.desktop",
				Extra: []ExtraGroup{{Name: "Desktop Action [New]"}}},
			wantRef: true, wantCmp: "not re-emittable as a header",
		},
		{
			name:    "well-formed action group is renderable",
			body:    head + "Actions=New;\n\n[Desktop Action New]\nName=New Terminal\nExec=app --hold\n",
			wantRef: false,
		},
		{
			name:    "a line the key grammar rejects is still put back verbatim",
			body:    head + "[Desktop Action New]\nBad Key=kept\nName=New Terminal\n",
			wantRef: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			en := tc.hand
			handBuilt := tc.hand.ID != ""
			if !handBuilt {
				var err error
				en, err = ReadEntryIn(xdg.LoadUnder(""), writeEntry(t, tc.body))
				if err != nil {
					t.Fatal(err)
				}
			}
			out, err := RenderEntry(en)
			if !tc.wantRef {
				if err != nil {
					t.Fatalf("RenderEntry refused a representable entry: %v", err)
				}
				if len(en.Unrepresentable) != 0 {
					t.Errorf("Unrepresentable = %v, want none", en.Unrepresentable)
				}
				// And the bytes come back: every extra group, line for line.
				back := reparse(t, xdg.LoadUnder(""), t.TempDir(), "x.desktop", out)
				if diffs := extraDiff(en, back); len(diffs) != 0 {
					t.Errorf("round trip changed the extra groups:\n  %s", strings.Join(diffLines(diffs), "\n  "))
				}
				return
			}
			if err == nil {
				t.Fatalf("RenderEntry accepted an unrepresentable entry:\n%s", out)
			}
			if !strings.Contains(err.Error(), tc.wantCmp) && !strings.Contains(fmt.Sprint(en.Unrepresentable), tc.wantCmp) {
				t.Fatalf("refusal = %v, Unrepresentable = %v, want one of them to mention %q",
					err, en.Unrepresentable, tc.wantCmp)
			}
			if handBuilt {
				return // nothing was parsed, so there is no Problems/Unrepresentable to check
			}
			if len(en.Unrepresentable) == 0 {
				t.Errorf("the parser did not fill Unrepresentable (Problems = %v)", en.Problems)
			}
			if !hasProblemContaining(en.Problems, tc.wantCmp) {
				t.Errorf("Problems = %v, want a note about %q", en.Problems, tc.wantCmp)
			}
			// The refused bytes are still in the Entry: the parser kept them.
			if len(en.Extra) == 0 && tc.wantCmp != "duplicate [Desktop Entry]" {
				t.Errorf("the parser dropped the group's bytes instead of keeping them: %+v", en.Extra)
			}
		})
	}
}

// TestEncodeIdentityNoLongerLosesGroups is the census over the REAL system
// entries (F35's claim): the files whose bytes carry a non-[Desktop Entry]
// header are exactly the files the parser reports extra groups for, none of
// them is refused by RenderEntry, and none of them loses or changes a key of
// any group on render → re-parse.
func TestEncodeIdentityNoLongerLosesGroups(t *testing.T) {
	const sysApps = "/usr/share/applications" // test-only: the real system dir, read-only
	des, err := os.ReadDir(sysApps)
	if err != nil {
		t.Skipf("%s absent on this box", sysApps)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local/share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_DIRS", "/usr/share")
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(home, "no-etc-xdg"))
	t.Setenv("LANGUAGE", "en")
	env := xdg.LoadUnder("")
	tmp := t.TempDir()

	headerRe := regexp.MustCompile(`(?m)^\[([^\]\r\n]*)\][ \t]*\r?$`)
	names := map[string]int{} // group name -> how many files carry it
	var seen, withExtra int
	for _, de := range des {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".desktop") {
			continue // the dir also holds mimeinfo.cache, intent.cache, …
		}
		seen++
		path := filepath.Join(sysApps, de.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// The independent count: the header lines the RAW bytes carry.
		var rawGroups []string
		for _, m := range headerRe.FindAllStringSubmatch(string(raw), -1) {
			if m[1] != "Desktop Entry" {
				rawGroups = append(rawGroups, m[1])
				names[m[1]]++
			}
		}
		en, err := readEntry(env, path)
		if err != nil {
			t.Fatal(err)
		}
		var gotGroups []string
		for _, g := range en.Extra {
			gotGroups = append(gotGroups, g.Name)
		}
		if strings.Join(gotGroups, "\n") != strings.Join(rawGroups, "\n") {
			t.Errorf("%s: parser groups %q != the header lines in the file %q", de.Name(), gotGroups, rawGroups)
		}
		if len(rawGroups) == 0 {
			continue
		}
		withExtra++
		if len(en.Unrepresentable) != 0 {
			t.Errorf("%s: a real entry carries unrepresentable constructs: %v", de.Name(), en.Unrepresentable)
		}
		out, err := RenderEntry(en)
		if err != nil {
			t.Errorf("RenderEntry(%s): %v", de.Name(), err)
			continue
		}
		back := reparse(t, env, tmp, de.Name(), out)
		if diffs := extraDiff(en, back); len(diffs) != 0 {
			t.Errorf("%s: render→re-parse changed the extra groups:\n  %s",
				de.Name(), strings.Join(diffLines(diffs), "\n  "))
		}
		// Fixed point for real files too: rendering the render again is a no-op.
		r2, err := RenderEntry(back)
		if err != nil {
			t.Errorf("RenderEntry(re-parsed %s): %v", de.Name(), err)
			continue
		}
		if !bytes.Equal(out, r2) {
			t.Errorf("%s: render is not a fixed point\n--- render 1 ---\n%s\n--- render 2 ---\n%s", de.Name(), out, r2)
		}
		if diffs := keySetDiff(en, back); len(diffs) != 0 {
			t.Errorf("%s: render→re-parse changed [Desktop Entry]:\n  %s", de.Name(), strings.Join(diffs, "\n  "))
		}
		// Actions= must never dangle: every name it lists has a group.
		for _, act := range splitRawList(en.Keys["Actions"]) {
			want := "Desktop Action " + act
			if !hasExtraGroup(back, want) {
				t.Errorf("%s: Actions=%q names %q, which the rendered file has no group for",
					de.Name(), en.Keys["Actions"], want)
			}
		}
	}
	if withExtra == 0 {
		t.Skip("no system entry on this box has extra groups")
	}
	if want := grepDesktopActionFiles(t, sysApps); withExtra != want {
		t.Errorf("entries with extra groups = %d, want %d (files whose bytes mention 'Desktop Action')", withExtra, want)
	}
	t.Logf("EXTRA GROUPS: %d of %d system entries carry them; group names = %v",
		withExtra, seen, sortedNameCount(names))
}

// grepDesktopActionFiles is the plan's own oracle (F35: `grep -l 'Desktop
// Action' /usr/share/applications`): how many .desktop files mention actions.
func grepDesktopActionFiles(t *testing.T, dir string) int {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, de := range des {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".desktop") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, de.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("Desktop Action")) {
			n++
		}
	}
	return n
}

func sortedNameCount(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, fmt.Sprintf("%s x%d", k, v))
	}
	for i := 1; i < len(out); i++ { // stable, tiny
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// TestExtraGroupValuesAreReEmittedRaw: a value in an extra group is stored as
// raw bytes, so the escaper never touches it twice. "\s" stays "\s" (an
// unescape→re-escape round trip would lose it: escapeDesktopString does not
// re-escape an INTERIOR space) and a literal "\\" stays "\\" (re-escaping
// would make it "\\\\", i.e. a different value).
func TestExtraGroupValuesAreReEmittedRaw(t *testing.T) {
	src := "[Desktop Entry]\nType=Application\nName=X\n\n" +
		"[Desktop Action New]\nName=\\sNew\\s\nExec=a\\\\b\ttab\nNoQuotes=keep;this;\n"
	en, err := ReadEntryIn(xdg.LoadUnder(""), writeEntry(t, src))
	if err != nil {
		t.Fatal(err)
	}
	if len(en.Extra) != 1 || len(en.Extra[0].Keys) != 3 {
		t.Fatalf("Extra = %+v", en.Extra)
	}
	out, err := RenderEntry(en)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Name=\\sNew\\s", `Exec=a\\b	tab`, "NoQuotes=keep;this;"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("render lost %q:\n%s", want, out)
		}
	}
	back := reparse(t, xdg.LoadUnder(""), t.TempDir(), "raw.desktop", out)
	if diffs := extraDiff(en, back); len(diffs) != 0 {
		t.Errorf("round trip changed the group:\n  %s", strings.Join(diffLines(diffs), "\n  "))
	}
	if v := kvValue(back.Extra[0], "Name"); v != "\\sNew\\s" {
		t.Errorf("Name = %q, want the raw \\sNew\\s (not unescaped)", v)
	}
}

// TestValidateGeneratedAlacrittyNoRegression: `desktop-file-validate` on the
// RE-RENDERED real Alacritty entry must report no error the source did not
// already report. Before 4c this was F35's proof: keeping Actions= while
// dropping [Desktop Action New] made the tool report a dangling action.
func TestValidateGeneratedAlacrittyNoRegression(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: oracle comparison")
	}
	tool, err := exec.LookPath("desktop-file-validate")
	if err != nil {
		t.Skip("desktop-file-validate not installed")
	}
	root := repoRoot(t)
	sources := []string{
		filepath.Join(root, "testdata", "actions-alacritty.desktop"),
		filepath.Join(root, "testdata", "apps", "usr", "share", "applications", "alacritty.desktop"),
		"/usr/share/applications/Alacritty.desktop", // the real one F35 names
	}
	for _, path := range sources {
		raw, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) && strings.HasPrefix(path, "/usr/share") {
				continue // not this box
			}
			t.Fatal(err)
		}
		en, err := ReadEntry(absTest(path))
		if err != nil {
			t.Fatal(err)
		}
		if len(en.Extra) == 0 {
			t.Errorf("%s: fixture has no extra groups to test", path)
			continue
		}
		out, err := RenderEntry(en)
		if err != nil {
			t.Fatal(err)
		}
		base := filepath.Base(path)
		origErrs := validateWith(t, tool, "orig-"+base, raw)
		newErrs := validateWith(t, tool, "rend-"+base, out)
		for _, e := range newErrs {
			if !inList(origErrs, e) {
				t.Errorf("rendered %s gained a validate error the source did not have:\n  %s\n(source errors:\n  %s)",
					base, e, strings.Join(origErrs, "\n  "))
			}
		}
		t.Logf("%s: source errors=%d, rendered errors=%d, no new class", base, len(origErrs), len(newErrs))
	}
}
