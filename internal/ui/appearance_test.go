package ui

// The palettes, and the two things that make a palette shippable: that the
// settings file's name has colours behind it, and that those colours read on
// their own page. Every bar is measured against what the light and dark sets
// have always cleared, so a new profile can be lifted to the standard but
// never quietly held to a lower one.

import (
	"image/color"
	"math"
	"testing"

	"zen-def/internal/config"
)

// TestPropagateReachesEveryWidget runs the frame's colour hand-off without a
// window. The list below is propagate's own list, written out a second time on
// purpose: the one thing a hand-written hand-off can do is miss a widget, and a
// widget nobody paints is a widget that keeps the zero palette — black on
// midnight, white-on-white on light.
func TestPropagateReachesEveryWidget(t *testing.T) {
	f := newFixture(t)
	u := &UI{m: f.model(t), icons: newIconCache(), wiz: newWizardDialog()}
	u.propagate(palNamed(config.ThemeCobalt2), defaultDensity())
	for name, got := range map[string]pal{
		"the frame itself":     u.pal,
		"the icon cache":       u.icons.pal,
		"the types tab":        u.types.pal,
		"the apps tab":         u.apps.pal,
		"the preview":          u.prev.pal,
		"the wizard":           u.wiz.pal,
		"the wizard's browser": u.wiz.browser.pal,
		"the editor":           u.edit.pal,
		"the remove dialog":    u.rem.pal,
	} {
		if got != cobaltPal {
			t.Errorf("%s did not get the palette the frame was given", name)
		}
	}
}

func TestEveryThemeNameHasAPalette(t *testing.T) {
	for _, name := range config.ThemeProfiles {
		if _, ok := pals[name]; !ok {
			t.Errorf("config allows theme %q and appearance.go has no colours for it", name)
		}
	}
	for name := range pals {
		if !config.IsTheme(name) {
			t.Errorf("appearance.go paints theme %q, which config would reject", name)
		}
	}
	if _, ok := pals[config.ThemeAuto]; ok {
		t.Error("auto is a question for the desktop, not a palette")
	}
}

// TestPalNamedIsTheTable asserts the lookup the frame uses, including the two
// names the settings file can still arrive with after config's repair.
func TestPalNamedIsTheTable(t *testing.T) {
	if got := palNamed(config.ThemeCobalt2); got != cobaltPal {
		t.Error("cobalt2 did not get its own colours")
	}
	if got := palNamed("papaya"); got != lightPal {
		t.Error("an unknown name should fall back to the set the app shipped with")
	}
	if got := palNamed(config.ThemeDark); !got.dark {
		t.Error("dark must say it is dark")
	}
}

// The bars are the floor the two shipped palettes already sit on, not WCAG's:
// light's warn orange is 4.27:1 on white and dark's accent is 2.82:1 on its
// page, and a promise this file makes ("a user who never opens a config file
// sees exactly what they saw before") is not broken by a test. So the numbers
// below are the worst shipped ratio minus a hair, and a new profile must not
// do worse than the old two. Raising the bars is a decision about light and
// dark first, and these are the three numbers that move when it is taken.
const (
	textBar    = 4.2
	controlBar = 2.8
	surfaceBar = 1.15

	// floorSlack is the grace given to the shipped floor itself: light's warn
	// orange is 4.267:1 and the bar is 4.2, so a colour measured at the bar is
	// never failed by the third decimal of an independent recomputation.
	floorSlack = 0.05
)

// contrast is the WCAG 2 contrast ratio of two colours, 1.0 (no difference) to
// 21.0 (black on white). It lives in a test because nothing at runtime needs
// the arithmetic — the palettes are hand-written, and this is how a claim in a
// comment ("4.4:1 on the navy page") gets checked instead of trusted.
func contrast(a, b color.NRGBA) float64 {
	la, lb := channelLum(a), channelLum(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func channelLum(c color.NRGBA) float64 {
	lin := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func TestThePalettesRead(t *testing.T) {
	for _, name := range config.ThemeProfiles {
		p := palNamed(name)
		t.Run(name, func(t *testing.T) {
			// Text and the three sentence colours all sit on the page.
			for _, c := range []struct {
				what string
				c    color.NRGBA
			}{
				{"fg", p.fg}, {"warn", p.warn}, {"err", p.err}, {"ok", p.ok},
			} {
				if r := contrast(c.c, p.bg); r < textBar {
					t.Errorf("%s on the page is %.2f:1, below the %.1f text bar", c.what, r, textBar)
				}
			}
			// The filled control: its colour must read on the page, and its ink
			// must read on it. This is the pair a lifted accent can break.
			if r := contrast(p.contrastBg, p.bg); r < controlBar {
				t.Errorf("the accent on the page is %.2f:1, below the %.1f control bar", r, controlBar)
			}
			if r := contrast(p.contrastFg, p.contrastBg); r < textBar {
				t.Errorf("ink on the accent is %.2f:1, below the %.1f text bar", r, textBar)
			}
			// Secondary text is the foreground mixed towards the page, so a
			// palette whose fg already hugs its bg fades to nothing first.
			if r := contrast(p.faded(0.35), p.bg); r < textBar {
				t.Errorf("text faded 35%% is %.2f:1, below the %.1f text bar", r, textBar)
			}
			// The dark flag must agree with the page it describes, because
			// Model.Dark() and the startup notes quote it back at the user.
			word := "light"
			if channelLum(p.bg) < channelLum(rgb(0x808080)) {
				word = "dark"
			}
			if p.dark != (word == "dark") {
				t.Errorf("dark says %v, but the page #%02x%02x%02x is %s", p.dark, p.bg.R, p.bg.G, p.bg.B, word)
			}
			// The two non-page surfaces, each against the page.
			if r := contrast(p.card, p.bg); r < surfaceBar {
				t.Errorf("card on the page is %.2f:1, below the %.1f surface bar", r, surfaceBar)
			}
			if r := contrast(p.plate, p.bg); r < surfaceBar {
				t.Errorf("plate on the page is %.2f:1, below the %.1f surface bar", r, surfaceBar)
			}
		})
	}
}

// over is a scrim composited onto a page — the colour the user actually sees
// behind an open dialog, and the only reason a scrim has an alpha at all.
func over(scrim, bg color.NRGBA) color.NRGBA { return mix(scrim, bg, 1-float32(scrim.A)/255) }

// scrimBar is how far a veil must move the page. The shipped dark set moves its
// own page by 1.26:1, which is the precedent; a veil that moves it less is
// paint nobody sees.
const scrimBar = 1.20

// TestTheScrimIsFeltAndTheDialogStillStandsOffIt is the two halves of a veil:
// the page behind an open dialog must visibly change, and the page must still be
// there. What the card is checked against is the page, not the veil — the card
// is painted OVER the veil, and a card within 1.18:1 of its page (midnight) is
// arithmetically unable to also stand off a veil that moved the page by more.
func TestTheScrimIsFeltAndTheDialogStillStandsOffIt(t *testing.T) {
	for _, name := range config.ThemeProfiles {
		p := palNamed(name)
		dimmed := over(p.scrim, p.bg)
		if r := contrast(dimmed, p.bg); r < scrimBar {
			t.Errorf("%s: the veil moves the page by only %.2f:1 — a dialog is open and the window says nothing", name, r)
		}
		if p.scrim.A > 0xd8 {
			t.Errorf("%s: a scrim of %#x hides the page rather than dimming it", name, p.scrim.A)
		}
	}
}

// The surfaces the drawing code paints text ON. The page is the easy one; the
// table below grades the SAME accessors appearance.go names and the widgets
// call, each ink the colour that site chooses. A palette may look right on its
// page and wrong on a selected row, which is the bug this table exists to
// catch.
type inkFunc func(pal) color.NRGBA

// inkSpec is one colour a site paints; ink reads as a sentence in the table.
type inkSpec struct {
	name string
	col  inkFunc
}

func ink(name string, f func(pal) color.NRGBA) inkSpec { return inkSpec{name: name, col: f} }

type paintedSite struct {
	where   string
	surface inkFunc
	inks    []inkSpec
}

// The surfaces are the accessors the drawing code calls — appearance.go names
// each mix once, and this test grades THAT function, not a copy of it. The
// golden below pins the shipped palettes' bytes so a factor change is a
// deliberate, said-out-loud edit rather than a silent re-grade of a different
// colour.
var surfaces = map[string]func(pal) color.NRGBA{
	"selRow":         pal.selRow,
	"roleChipActive": pal.roleChipActive,
	"warnStrip":      pal.warnStrip,
	"deadButton":     pal.deadButton,
	"planBlock":      pal.planBlock,
	"deadAccent":     pal.deadAccent,
	"stillTab":       pal.stillTab,
	"quietChip":      pal.quietChip,
	"fieldPlate":     pal.fieldPlate,
	"iconPlate":      pal.iconPlate,
}

// goldenPaintedSurfaces is the ONE legitimate literal list: the exact bytes
// the shipped light and dark palettes paint for every named surface, as of
// the day the accessors were extracted. If one of these must change, the mix
// changed, and the change belongs in a commit that says so.
var goldenPaintedSurfaces = map[string]struct{ light, dark color.NRGBA }{
	"selRow":         {color.NRGBA{0xe7, 0xea, 0xf6, 0xff}, color.NRGBA{0x28, 0x2d, 0x3c, 0xff}},
	"roleChipActive": {color.NRGBA{0xcf, 0xd3, 0xec, 0xff}, color.NRGBA{0x2d, 0x35, 0x50, 0xff}},
	"warnStrip":      {color.NRGBA{0xfb, 0xf5, 0xf0, 0xff}, color.NRGBA{0x2e, 0x2d, 0x2a, 0xff}},
	"deadButton":     {color.NRGBA{0xea, 0xea, 0xea, 0xff}, color.NRGBA{0x33, 0x36, 0x39, 0xff}},
	"planBlock":      {color.NRGBA{0xf2, 0xf2, 0xf2, 0xff}, color.NRGBA{0x2d, 0x30, 0x33, 0xff}},
	"deadAccent":     {color.NRGBA{0x82, 0x8d, 0xce, 0xff}, color.NRGBA{0x3e, 0x4d, 0x90, 0xff}},
	"stillTab":       {color.NRGBA{0xe5, 0xe5, 0xe5, 0xff}, color.NRGBA{0x37, 0x3a, 0x3d, 0xff}},
	"quietChip":      {color.NRGBA{0xf7, 0xf7, 0xf7, 0xff}, color.NRGBA{0x29, 0x2c, 0x2f, 0xff}},
	"fieldPlate":     {color.NRGBA{0xe0, 0xe0, 0xe0, 0xff}, color.NRGBA{0x3b, 0x3e, 0x41, 0xff}},
	"iconPlate":      {color.NRGBA{0xeb, 0xed, 0xf7, 0xff}, color.NRGBA{0x27, 0x2c, 0x38, 0xff}},
}

// TestPaintedSurfacesMatchTheirGolden grades the SAME accessors the widgets
// call against the bytes they produced before the accessors existed.
func TestPaintedSurfacesMatchTheirGolden(t *testing.T) {
	for name, want := range goldenPaintedSurfaces {
		get, ok := surfaces[name]
		if !ok {
			t.Errorf("golden %q names no accessor — the surface lost its owner", name)
			continue
		}
		if got := get(lightPal); got != want.light {
			t.Errorf("%s on light = %v, want the golden %v (a mix changed)", name, got, want.light)
		}
		if got := get(darkPal); got != want.dark {
			t.Errorf("%s on dark = %v, want the golden %v (a mix changed)", name, got, want.dark)
		}
	}
	for name := range surfaces {
		if _, ok := goldenPaintedSurfaces[name]; !ok {
			t.Errorf("accessor %q has no golden — pin the bytes it ships with", name)
		}
	}
}

var paintedSites = []paintedSite{
	{"a selected row (types.go row, apps.go row, pathbrowser.go row)", pal.selRow, []inkSpec{
		ink("fg", func(p pal) color.NRGBA { return p.fg }),
		ink("faded 0.40", func(p pal) color.NRGBA { return p.faded(0.40) }),
		ink("faded 0.45", func(p pal) color.NRGBA { return p.faded(0.45) }),
		ink("faded 0.55", func(p pal) color.NRGBA { return p.faded(0.55) }),
		ink("warn", func(p pal) color.NRGBA { return p.warn }),
		ink("ok", func(p pal) color.NRGBA { return p.ok }),
	}},
	{"an active role chip (types.go roleChip)", pal.roleChipActive, []inkSpec{
		ink("fg", func(p pal) color.NRGBA { return p.fg }),
		ink("faded 0.35", func(p pal) color.NRGBA { return p.faded(0.35) }),
	}},
	{"a quiet role chip (types.go roleChip, inactive)", pal.quietChip, []inkSpec{
		ink("fg", func(p pal) color.NRGBA { return p.fg }),
		ink("faded 0.35", func(p pal) color.NRGBA { return p.faded(0.35) }),
	}},
	{"a warning strip (layout.go banners)", pal.warnStrip, []inkSpec{
		ink("warn", func(p pal) color.NRGBA { return p.warn }),
		ink("faded 0.40", func(p pal) color.NRGBA { return p.faded(0.40) }),
		ink("faded 0.55", func(p pal) color.NRGBA { return p.faded(0.55) }),
	}},
	{"a dead button (apps.go button, pathbrowser.go, entrydialogs.go)", pal.deadButton, []inkSpec{
		ink("faded 0.60", func(p pal) color.NRGBA { return p.faded(0.60) }),
	}},
	{"an inactive tab (layout.go tab)", pal.stillTab, []inkSpec{
		ink("faded 0.15", func(p pal) color.NRGBA { return p.faded(0.15) }),
	}},
	{"a dialog field (entrydialogs.go)", pal.fieldPlate, []inkSpec{
		ink("fg", func(p pal) color.NRGBA { return p.fg }),
		ink("faded 0.50", func(p pal) color.NRGBA { return p.faded(0.50) }),
	}},
	{"a plan block (preview.go monoBlock, entrydialogs.go)", pal.planBlock, []inkSpec{
		ink("fg", func(p pal) color.NRGBA { return p.fg }),
		ink("the ok-tinted line", func(p pal) color.NRGBA { return mix(p.fg, p.ok, 0.25) }),
	}},
	{"an icon plate (types.go candidate, entrydialogs.go iconPlaceholder)", pal.iconPlate, []inkSpec{
		ink("card", func(p pal) color.NRGBA { return p.card }),
	}},
	{"a disabled accent button (types.go assign, unset)", pal.deadAccent, []inkSpec{
		ink("contrastFg", func(p pal) color.NRGBA { return p.contrastFg }),
	}},
}

// TestTextReadsWhereItIsPainted is the mixed-surface half of the invariant: the
// bar for each pair is the worse of the two shipped palettes at that SAME pair,
// capped at textBar (a tinted surface is never asked to beat a page) and
// relaxed by floorSlack. That is a real bar rather than a wish: it lets a new
// profile differ from light and dark, but never to read worse than the app
// already accepts today.
func TestTextReadsWhereItIsPainted(t *testing.T) {
	for _, name := range config.ThemeProfiles {
		if name == config.ThemeLight || name == config.ThemeDark {
			continue // they set the bars, they are not judged by them
		}
		p := palNamed(name)
		t.Run(name, func(t *testing.T) {
			for _, site := range paintedSites {
				surf := site.surface(p)
				for _, in := range site.inks {
					bar := math.Min(contrast(in.col(lightPal), site.surface(lightPal)),
						contrast(in.col(darkPal), site.surface(darkPal)))
					if bar > textBar {
						bar = textBar
					}
					bar -= floorSlack
					if got := contrast(in.col(p), surf); got < bar {
						t.Errorf("%s on %s is %.2f:1, below the %.2f the shipped palettes manage there",
							in.name, site.where, got, bar)
					}
				}
			}
		})
	}
}
