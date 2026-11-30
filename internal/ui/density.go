package ui

// density is the seam the sizes live in. It mirrors what pal does for colour:
// one named value per decision, a table of defaults, and (after the next
// task) one config key that scales it.
//
// WHAT IS ALREADY MIGRATED: the values that previously existed as named
// consts — the row icon, the candidate (detail) icon, the row font size, the
// nickname column, the list's share of the tab and its minimum width
// (formerly types.go's const block), and the icon cache's cap (formerly
// icons.go's iconCacheSize) — plus the four most-repeated literal recipes in
// the package: the label (Sp 9, 9 sites), body (Sp 12, 19 sites) and small
// (Sp 11, 17 sites) text sizes, the standard padding (Dp 4, 48 sites) and the
// corner radius (Dp 4, the four material buttons' CornerRadius).
//
// WHAT STILL WAITS for the config task, and why a blanket sed is wrong:
// roughly 220 unit.Dp/unit.Sp literals remain at the call sites. They are NOT
// all "the same size that happens to repeat": Dp(4) is the list row's padding
// in one file and a hairline inset in another; Sp(11) is the row font in the
// lists and the plan text in the preview; Dp(8) is the frame's standard inset
// but also the exact width of a scrollbar gap. Folding a one-off value into a
// recipe field would make the one-off move whenever the recipe moves — a
// silent behaviour change per site. Each remaining literal therefore needs a
// decision ("is this the recipe, or this widget's own number?"), and that
// decision belongs to the task that adds the config key and can watch the
// screen while the answer changes. layout.go's zoom plumbing (zoomedMetric)
// deliberately untouched: it scales the Metric, which multiplies every dp/sp
// conversion at once — density.scale must be folded into THAT, not into the
// numbers, or a zoomed window would double-apply it.
type density struct {
	// scale is the density multiplier. 1.0 paints exactly what the app always
	// painted; the config task reads it from settings and applies it where
	// zoom is applied, the way pal is handed to every widget.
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

	iconCacheMax int // the icon cache's cap (icons.go)
}

// defaultDensity is what the app painted before this file existed: the named
// consts' own values, and the mode of each recipe literal.
func defaultDensity() density {
	return density{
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
		iconCacheMax: 300,
	}
}

// dens is the density every migrated site reads today. The config task
// replaces this package-level default with a propagated value (the pal
// pattern: Model decides, the frame hands it over, widgets print) — until
// then there is exactly one instance, so no site can disagree with it.
var dens = defaultDensity()
