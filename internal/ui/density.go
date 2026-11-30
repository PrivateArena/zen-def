package ui

import "zen-def/internal/config"

// density is the seam the sizes live in. It mirrors what pal does for colour:
// one named value per decision, a table of presets, one config key that picks
// between them (`ui_density`), and the same hand-off the palette uses — the
// Model decides (Model.Density), layout.go's propagate hands it to every
// widget, and the drawing files print the numbers they were given. There is no
// package-level density any more, exactly as there is no package-level colour.
//
// WHAT IS MIGRATED: the values that previously existed as named consts — the
// row icon, the candidate (detail) icon, the row font size, the nickname
// column, the list's share of the tab and its minimum width (formerly
// types.go's const block), and the icon cache's cap (formerly icons.go's
// iconCacheSize) — plus the most-repeated literal recipes in the package: the
// label (Sp 9), body (Sp 12) and small (Sp 11) text sizes, the standard padding
// (Dp 4) and the corner radius (Dp 4), and the four numbers the Common-tasks
// chip is built from.
type density struct {
	// set says this value came from a real decision rather than from a zero
	// struct, which is how Model.Density() answers for a Model that never
	// loaded settings (a test's zero value gets the shipped rhythm).
	set bool
	// name is the preset the value came from — "comfortable" or "compact" —
	// and the only part of a rhythm a widget ever needs to remember. It is in
	// types.go's stripSignature, because a chip's box is made of the fields
	// below: when the rhythm changes, the measured widths are stale even
	// though gtx.Metric never moved.
	name string

	// scale is the density multiplier. 1.0 paints exactly what the app always
	// painted. It is deliberately NOT what `ui_density` moves — see the field
	// comment on scale's only caller, zoomedMetric.
	scale float64

	// The values that already had names.
	iconRowPx    int // dp, the list row's icon (types.go, apps.go)
	iconDetailPx int // dp, the candidate icon (types.go)
	rowFontSp    int // the list rows' font size (types.go, apps.go)
	nickColDp    int // dp, the nickname column (types.go)
	// listSharePct is the percentage of the tab the type list gets and
	// listMinDp the narrowest it may be squeezed to. The width is decided
	// here rather than by the rows because a Gio List returns the WIDEST
	// child it laid out: an over-long row would otherwise push the detail pane
	// out of the window entirely (see typeList).
	listSharePct int
	listMinDp    int

	// The repeated recipes, at the values the literals use today.
	labelSp  int // sp, captions
	bodySp   int // sp, body text
	smallSp  int // sp, small text
	padDp    int // dp, standard padding
	cornerDp int // dp, button corner radius

	// The Common-tasks chip's own rhythm, which is the part of the panel the
	// measured width cache belongs to.
	chipInsetDp  int // dp, the gap between chips
	chipPadDp    int // dp, the text's inset inside the chip
	chipCornerDp int // dp, the chip's rounded corner
	chipRingDp   int // dp, the border drawn outside it

	iconCacheMax int // the icon cache's cap (icons.go)
}

// defaultDensity is what the app painted before this file existed: the named
// consts' own values, and the mode of each recipe literal. It is the
// comfortable preset, and the answer for a name nobody knows.
func defaultDensity() density {
	return density{
		set: true, name: config.DensityComfortable,
		scale:        1,
		iconRowPx:    20,
		iconDetailPx: 24,
		rowFontSp:    11,
		nickColDp:    110,
		listSharePct: 42,
		listMinDp:    260,
		labelSp:      9,
		bodySp:       12,
		smallSp:      11,
		padDp:        4,
		cornerDp:     4,
		chipInsetDp:  3,
		chipPadDp:    6,
		chipCornerDp: 4,
		chipRingDp:   5,
		iconCacheMax: 300,
	}
}

// compactDensity is the same rhythm with one dp taken off every inset and a
// smaller step on every icon: more rows in the same window.
//
// WHAT IT MOVES, AND ONLY WHAT IT MOVES: every field below is one a line of
// drawing code actually reads (density_test.go names the reader of each), so a
// preset that changes it changes the screen. The standard padding and the
// corner radius are deliberately NOT moved, not because they are sacred but
// because no site reads them yet — the literals those two recipes describe are
// still printed as numbers (see the note at the foot of this file), and a
// preset that edited an unread field would be a preset lying about the UI.
//
// WHAT IT MUST NOT TOUCH, AND WHY: the four text sizes (rowFontSp, labelSp,
// bodySp, smallSp) are byte-for-byte the comfortable values, and so are scale
// and the cache cap. `zoom` is the key that makes text bigger or smaller — it
// multiplies the pixels-per-dp the window manager reported, so it scales the
// glyphs AND the boxes around them together (layout.go's zoomedMetric). If a
// density moved the text too, the two keys would fight over the same pixels and
// "120% zoom in a compact window" would stop meaning anything. So density owns
// the RHYTHM and zoom owns the SIZE; density_test.go is what keeps that line
// from being erased by the next number anyone tunes.
func compactDensity() density {
	d := defaultDensity()
	d.name = config.DensityCompact
	d.iconRowPx = 18
	d.iconDetailPx = 20
	d.nickColDp = 96
	d.listMinDp = 224
	d.chipInsetDp = 2
	d.chipPadDp = 4
	d.chipCornerDp = 3
	d.chipRingDp = 4
	// d.padDp and d.cornerDp stay at the comfortable values: the ~48 Dp(4)
	// paddings and the four button corner radii are still literals at the call
	// sites, so writing them here would change nothing but the diff.
	return d
}

// densityFor is the whole decision, and the density file's answer to
// appearance.go's palNamed: a settings name in, a set of numbers out. An
// unknown name gets the shipped rhythm, which is what a caller that skipped
// config's repair deserves and is never reached from a settings file.
func densityFor(name string) density {
	switch name {
	case config.DensityCompact:
		return compactDensity()
	default:
		return defaultDensity()
	}
}

// WHAT STILL WAITS, and why a blanket sed is wrong: roughly 220 unit.Dp and
// unit.Sp literals remain at the call sites, and they are NOT all "the same
// size that happens to repeat" — Dp(4) is the list row's padding in one file
// and a hairline inset in another, Sp(11) is the row font in the lists and the
// plan text in the preview, Dp(8) is the frame's standard inset but also the
// exact width of a scrollbar gap. Folding a one-off value into a recipe field
// would make the one-off move whenever the recipe moves, which is a silent
// behaviour change per site. Each remaining literal therefore needs a decision
// ("is this the recipe, or this widget's own number?"), and `ui_density` does
// not make that decision for them: the sites that now read a recipe (the row
// icon, the row font, the nickname column, the list's share and minimum, the
// icon cache's cap, the label/body/small text sizes, the standard padding, the
// corner radius and the Common-tasks chip's own four numbers) move with the
// rhythm; the rest are their widget's number and stay where they are.
//
// ONE CAVEAT THE PRESETS HAVE TO RESPECT: labelSp, bodySp, smallSp, padDp and
// cornerDp are named recipes that NO drawing line reads yet (the literals they
// describe are still written as numbers, exactly as before this file existed).
// A preset may therefore change only a field with a reader — density_test.go
// keeps the list of readers and fails on a preset that edits an unread field,
// which is the difference between a rhythm and a wish.
//
// layout.go's zoom plumbing (zoomedMetric) is deliberately untouched: it scales
// the Metric, which multiplies every dp/sp conversion at once. density.scale
// must be folded into THAT, not into the numbers, or a zoomed window would
// apply the factor twice.
