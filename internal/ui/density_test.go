package ui

// The layout rhythm: the two presets, the Model's answer after a settings load,
// the propagation the way pal is propagated, and the Common-tasks width cache —
// which is the one place a wrong assumption about the density is invisible on
// screen and obvious in a test.

import (
	"reflect"
	"strings"
	"testing"

	"gioui.org/unit"

	"zen-def/internal/config"
)

// TestDensityPresetsDifferOnlyWhereTheTextIsNot is the line the key may not
// cross: `ui_density` moves the rhythm, `zoom` moves the size, and the two must
// not end up fighting over the same pixels.
func TestDensityPresetsDifferOnlyWhereTheTextIsNot(t *testing.T) {
	comfy, compact := defaultDensity(), compactDensity()
	if comfy.name == compact.name {
		t.Fatal("the two presets have the same name")
	}
	text, other, moved := 0, 0, 0
	for _, f := range densityFields(comfy) {
		if f.isText {
			text++
			if f.equal {
				continue
			}
			t.Errorf("%s is a TEXT size and a density preset moved it (%v → %v): zoom owns the glyphs",
				f.name, f.a, f.b)
			continue
		}
		other++
		if !f.equal {
			moved++
		}
	}
	if moved == 0 {
		t.Error("compact changes nothing at all: the preset is a copy of comfortable")
	}
	// And every field it DOES change is one a line of drawing code reads: a
	// preset that edits an unread recipe is a preset lying about the screen.
	for _, f := range densityFields(comfy) {
		if f.equal {
			continue
		}
		if _, read := rhythmIsRead[f.name]; !read {
			t.Errorf("compact moves %s, which no drawing line reads (the readers are %v)",
				f.name, readersOf())
		}
	}
	if text == 0 {
		t.Error("no text field was found: densityFields has lost the struct")
	}
	// scale multiplies every dp AND sp conversion, so it is a text size in
	// disguise and stays out of both presets.
	if comfy.scale != 1 || compact.scale != 1 {
		t.Errorf("scale is %v/%v; a density that scales is a zoom", comfy.scale, compact.scale)
	}
}

// rhythmIsRead is the set of density fields a line of drawing code actually
// reads, with the reader named so the failure message says where to look. A
// recipe that gains its first reader belongs in this list in the same commit
// that adds the reader.
var rhythmIsRead = map[string]string{
	"iconRowPx":    "types.go row, apps.go row",
	"iconDetailPx": "types.go candidate",
	"rowFontSp":    "types.go row, apps.go row (a TEXT size: no preset moves it)",
	"nickColDp":    "types.go nickname column",
	"listSharePct": "types.go, apps.go shareWidth",
	"listMinDp":    "types.go, apps.go shareWidth call",
	"chipInsetDp":  "types.go roleChip outer inset",
	"chipPadDp":    "types.go roleChip text inset",
	"chipCornerDp": "types.go roleChip fill",
	"chipRingDp":   "types.go roleChip border",
	"iconCacheMax": "icons.go limit (a cap, not a rhythm: no preset moves it)",
}

func readersOf() []string {
	out := make([]string, 0, len(rhythmIsRead))
	for k := range rhythmIsRead {
		out = append(out, k)
	}
	return out
}

type densityFieldDiff struct {
	name   string
	a, b   int64
	equal  bool
	isText bool
}

// densityFields compares two rhythms field by field, by name, so a field added
// to the struct is judged by the rule instead of needing a new test line.
// densityFields compares a rhythm with the compact preset, field by field and
// by name: a field added to the struct is judged by the rule ("a text size must
// not move") without anyone remembering to add it to a table.
func densityFields(d density) []densityFieldDiff {
	other := reflect.ValueOf(compactDensity())
	v := reflect.ValueOf(d)
	var out []densityFieldDiff
	for i := 0; i < v.NumField(); i++ {
		f := v.Type().Field(i)
		if f.Type.Kind() != reflect.Int {
			continue // name (compared by the caller) and scale (checked apart)
		}
		a, b := v.Field(i).Int(), other.Field(i).Int()
		out = append(out, densityFieldDiff{
			name: f.Name, a: a, b: b, equal: a == b,
			isText: strings.HasSuffix(f.Name, "Sp"),
		})
	}
	return out
}

// metricFor is a window's device ratios, so the signature test can say which
// Metric it measured.
func metricFor(dp, sp float32) unit.Metric { return unit.Metric{PxPerDp: dp, PxPerSp: sp} }

func TestModelReportsTheRhythmTheFileAskedFor(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json", `{"ui_density": "compact"}`)
	m := f.model(t)
	if got := m.Density().name; got != config.DensityCompact {
		t.Errorf("Density() = %q, want compact", got)
	}
	if m.Density() != compactDensity() {
		t.Error("the Model's rhythm is not the compact preset")
	}
	// Absent is today's numbers, and so is a Model that never loaded a file.
	if got := newFixture(t).model(t).Density(); got != defaultDensity() {
		t.Errorf("absent gave %+v, want the shipped rhythm", got)
	}
	if got := (&Model{}).Density(); got != defaultDensity() {
		t.Error("a zero Model has no rhythm")
	}
}

// TestStripSignatureFollowsTheRhythm is the cache's promise: the Common-tasks
// panel measures its chips once and re-measures when the state that decides a
// chip's box changes. gtx.Metric does NOT carry the density, so a signature
// that hashed only the Metric would keep comfortable widths for a compact
// panel — and flowRows would pack a row of chips that no longer fits.
func TestStripSignatureFollowsTheRhythm(t *testing.T) {
	roles := []RoleEntry{{Role: "audio", Label: "Audio", Caption: "not set"}}
	met := metricFor(2, 2)

	if stripSignature(roles, met, defaultDensity()) != stripSignature(roles, met, defaultDensity()) {
		t.Error("the same inputs produced two signatures: every frame would re-measure")
	}
	if stripSignature(roles, met, defaultDensity()) == stripSignature(roles, met, compactDensity()) {
		t.Error("a different rhythm produced the same signature: the widths go stale")
	}
	// Patch each of the signature's own inputs and insist the key moves: the
	// three rhythm fields are the chip's inset, padding and corner.
	for _, c := range []struct {
		name  string
		patch func(*density)
	}{
		{"chipInsetDp", func(d *density) { d.chipInsetDp++ }},
		{"chipPadDp", func(d *density) { d.chipPadDp++ }},
		{"chipCornerDp", func(d *density) { d.chipCornerDp++ }},
	} {
		d := defaultDensity()
		c.patch(&d)
		if stripSignature(roles, met, d) == stripSignature(roles, met, defaultDensity()) {
			t.Errorf("%s changed and the signature did not: the cache would keep the old widths", c.name)
		}
	}
	// A field that cannot move a chip's box must NOT invalidate the cache.
	d := defaultDensity()
	d.iconRowPx++
	d.iconCacheMax++
	if stripSignature(roles, met, d) != stripSignature(roles, met, defaultDensity()) {
		t.Error("the signature hashes a field the chip never spends: it re-measures on every repaint")
	}
	// And the text inputs still move it, which is what they were there for.
	if stripSignature(append(roles, RoleEntry{Label: "Video"}), met, defaultDensity()) ==
		stripSignature(roles, met, defaultDensity()) {
		t.Error("a new role did not change the signature")
	}
	if stripSignature(roles, metricFor(3, 2), defaultDensity()) == stripSignature(roles, met, defaultDensity()) {
		t.Error("a different Metric did not change the signature")
	}
}
