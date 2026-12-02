package ui

// `theme_colors`: the same patch-the-shipped-default rule the roles follow,
// applied to a palette. The promise under test is that the patch lands on the
// BASES the derived surfaces mix from, so the selected row, the chip and the
// warning strip move with it without a single line that knows a patch happened
// — and that a colour zen-def cannot read is a note, never a half-painted
// field. The contrast suite in appearance_test.go is deliberately untouched:
// it grades the shipped palettes, and these keys must not move them.

import (
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"zen-def/internal/config"
)

func TestThemeColorsPatchReachesTheWindowAndEveryDerivedSurface(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json",
		`{"theme": "cobalt2", "theme_colors": {"bg": "#0d2235", "fg": "#E8EEF5", "contrast_bg": "#FFC800"}}`)
	m := f.model(t)

	base := palNamed(config.ThemeCobalt2)
	got := m.palette()
	if want := (color.NRGBA{R: 0x0d, G: 0x22, B: 0x35, A: 0xff}); got.bg != want {
		t.Errorf("bg = %+v, want %+v", got.bg, want)
	}
	// Case is forgiven on the way in, like a theme name.
	if want := (color.NRGBA{R: 0xe8, G: 0xee, B: 0xf5, A: 0xff}); got.fg != want {
		t.Errorf("fg = %+v, want %+v (the file said #E8EEF5)", got.fg, want)
	}
	// A field the file did not mention keeps the palette's own colour.
	if got.ok != base.ok {
		t.Errorf("ok = %+v, want cobalt2's own %+v", got.ok, base.ok)
	}
	// The frame's hand-off: propagate is what the window draws with.
	u := &UI{m: m, icons: newIconCache(), entry: newEntryDialog()}
	u.propagate(m.palette(), m.Density())
	if want := got.bg; u.pal.bg != want || u.types.pal.bg != want || u.apps.pal.bg != want || u.icons.pal.bg != want {
		t.Error("a patched bg did not reach every widget the frame hands its colours to")
	}
	// Every derived surface moves with the patched bases, and is exactly the
	// same mix on the patched page — no accessor had to learn about the patch.
	for name, surface := range surfaces {
		patched, shipped := surface(got), surface(base)
		if patched == shipped {
			t.Errorf("%s did not move: it is not mixed from the patched field", name)
		}
	}
	// And the arithmetic is the shipped one, on the new page.
	sel := got.selRow()
	if want := mix(got.bg, got.contrastBg, 0.12); sel != want {
		t.Errorf("selRow = %+v, want mix(patched bg, patched accent) = %+v", sel, want)
	}
	// The window calls itself what the patched page is.
	if !m.Dark() {
		t.Error("a patched page does not agree with Dark()")
	}
}

// TestThemeColorsCannotHalfPaintAField: an unparseable colour is named in the
// notes and that field keeps the palette's own value; a good neighbour is still
// applied, because the promise is per field.
func TestThemeColorsCannotHalfPaintAField(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json",
		`{"theme": "light", "theme_colors": {
		   "bg": "#0d22", "contrast_bg": "rgb(1,2,3)", "plate": "#1e3a5f", "papaya": "#ffffff"}}`)
	m := f.model(t)
	base := palNamed(config.ThemeLight)
	got := m.palette()

	if got.bg != base.bg {
		t.Errorf("bg = %+v: a four-digit hex must not become a half-written colour", got.bg)
	}
	if got.contrastBg != base.contrastBg {
		t.Errorf("contrast_bg = %+v, want the palette's own: only #rrggbb spellings are colours", got.contrastBg)
	}
	if want := (color.NRGBA{R: 0x1e, G: 0x3a, B: 0x5f, A: 0xff}); got.plate != want {
		t.Errorf("plate = %+v, want the good entry to survive its broken neighbours", got.plate)
	}
	notes := strings.Join(m.SettingsNotes(), "\n")
	for _, want := range []string{`theme_colors "bg"`, "#0d22", `theme_colors "contrast_bg"`, `"papaya"`, "not a palette colour"} {
		if !strings.Contains(notes, want) {
			t.Errorf("no note names %s:\n%s", want, notes)
		}
	}
}

// TestThemeColorsShipsThePalettesUntouched is the "absent = today" half, said
// once for all seven palettes: the patch is applied to a copy, and an empty one
// is the named palette byte for byte.
func TestThemeColorsShipsThePalettesUntouched(t *testing.T) {
	for _, name := range config.ThemeProfiles {
		if got, want := palNamed(name).patched(colourPatch{}), palNamed(name); got != want {
			t.Errorf("%s: an empty patch changed the palette from %+v to %+v", name, want, got)
		}
	}
	if got := newFixture(t).model(t).palette(); got != lightPal {
		t.Errorf("a fixture with no settings file wears %+v, want the shipped light set", got)
	}
}

func TestParseHexColourAcceptsTheThreeSpellings(t *testing.T) {
	for _, c := range []struct {
		in   string
		want color.NRGBA
		ok   bool
	}{
		{"#abc", color.NRGBA{0xaa, 0xbb, 0xcc, 0xff}, true},
		{"#ABC", color.NRGBA{0xaa, 0xbb, 0xcc, 0xff}, true},
		{"#aabbcc", color.NRGBA{0xaa, 0xbb, 0xcc, 0xff}, true},
		{"#AABBCCDD", color.NRGBA{0xaa, 0xbb, 0xcc, 0xdd}, true},
		{"#abcd", color.NRGBA{}, false}, // a truncated #rgb is not a colour
		{" #1e3a5f ", color.NRGBA{0x1e, 0x3a, 0x5f, 0xff}, true},
		{"#12", color.NRGBA{}, false},
		{"#0d22", color.NRGBA{}, false}, // a truncated #rrggbb stays refused
		{"#12345", color.NRGBA{}, false},
		{"1e3a5f", color.NRGBA{}, false},
		{"#gggggg", color.NRGBA{}, false},
		{"", color.NRGBA{}, false},
	} {
		got, ok := parseHexColour(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("parseHexColour(%q) = %+v, %v; want %+v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// TestThemeColorNamesAreOneList is the drift guard the settings documentation
// leans on: the patch table, the pal struct and the list printed in
// PROJECT_OVERVIEW.md are three spellings of one fact, and this test is what
// stops them disagreeing.
func TestThemeColorNamesAreOneList(t *testing.T) {
	// 1. the code's list == the struct's colour fields, derived by reflection.
	want := paletteColourFields()
	got := palColourNames()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("palColours covers %v, but pal has colour fields %v:\n"+
			"a palette field nobody can patch is a bug in the patch table", got, want)
	}

	// 2. the documented list == the code's list.
	raw, err := os.ReadFile(filepath.Join("..", "..", "PROJECT_OVERVIEW.md"))
	if err != nil {
		t.Skip("no PROJECT_OVERVIEW.md to check from this working directory")
	}
	documented := docThemeColorNames(string(raw))
	if len(documented) == 0 {
		t.Fatal("PROJECT_OVERVIEW.md no longer carries the `theme_colors keys:` line this test reads")
	}
	sort.Strings(documented)
	if strings.Join(documented, ",") != strings.Join(got, ",") {
		t.Errorf("PROJECT_OVERVIEW.md documents %v and the code accepts %v: fix one of them", documented, got)
	}
}

// paletteColourFields is every colour field of pal in the snake_case the
// settings file uses — the list the patch table is supposed to match.
func paletteColourFields() []string {
	var out []string
	typ := reflect.TypeOf(pal{})
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Type != reflect.TypeOf(color.NRGBA{}) {
			continue // `dark`, `set` and friends are not colours
		}
		out = append(out, snakeCase(f.Name))
	}
	sort.Strings(out)
	return out
}

// snakeCase is the one place a Go field name becomes a settings key.
func snakeCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r - 'A' + 'a')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// docThemeColorNames reads the documented list back out of the line in
// PROJECT_OVERVIEW.md that begins "theme_colors keys:".
func docThemeColorNames(doc string) []string {
	re := regexp.MustCompile(`(?m)^theme_colors keys: (.+)$`)
	m := re.FindStringSubmatch(doc)
	if m == nil {
		return nil
	}
	var out []string
	for _, f := range strings.Fields(m[1]) {
		if f == "or" || f == "," {
			continue
		}
		out = append(out, strings.TrimSuffix(f, ","))
	}
	return out
}

// TestAZoomKeypressDoesNotExpandThePalettePatch is the storage rule, spent on
// the palette: the file is written back from the struct, so a keypress that
// changes one number must not turn a three-line patch into the whole merged
// palette it produced (the same promise `roles` has).
func TestAZoomKeypressDoesNotExpandThePalettePatch(t *testing.T) {
	f := newFixture(t)
	rel := "home/user/.config/zen-def/config.json"
	f.write(rel, `{"theme":"cobalt2","theme_colors":{"bg":"#0d2235","contrast_bg":"#ffc800"}}`)
	m := f.model(t)
	if !m.StepZoom(+1) {
		t.Fatal("the zoom did not move, so nothing was written to check")
	}
	raw, ok := readFile(t, f.path(rel))
	if !ok {
		t.Fatal("no settings file after the zoom")
	}
	for _, want := range []string{`"theme_colors"`, `"bg": "#0d2235"`, `"contrast_bg": "#ffc800"`} {
		if !strings.Contains(raw, want) {
			t.Errorf("the rewritten file lost %s:\n%s", want, raw)
		}
	}
	for _, absent := range []string{`"plate"`, `"warn"`, `"scrim"`, `"fade"`, `"ok"`} {
		if strings.Contains(raw, absent) {
			t.Errorf("the patch was expanded into the merged palette (%s appeared):\n%s", absent, raw)
		}
	}
}

// TestPatchingThePageTeachesTheWindowWhatItIs: `dark` is not a patchable
// colour, it is the answer to "is this page dark?" — so a key that paints a
// light page onto a dark profile must move that answer with it, or the startup
// note and the status line would describe a window that is not there.
func TestPatchingThePageTeachesTheWindowWhatItIs(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json",
		`{"theme": "cobalt2", "theme_colors": {"bg": "#f5f7fa"}}`)
	m := f.model(t)
	if m.Dark() {
		t.Error("a patched light page still reports itself as dark")
	}
	if !strings.Contains(strings.Join(m.SettingsNotes(), "\n"), "paints its own palette (light)") {
		t.Errorf("the note still calls the window dark:\n%s", strings.Join(m.SettingsNotes(), "\n"))
	}
	// A patch that leaves the page alone leaves the flag alone: dark is only
	// re-derived when the patch touches the field it describes.
	f2 := newFixture(t)
	f2.write("home/user/.config/zen-def/config.json", `{"theme": "cobalt2", "theme_colors": {"card": "#ffffff"}}`)
	if !f2.model(t).Dark() {
		t.Error("patching a card flipped the page's own darkness")
	}
}
