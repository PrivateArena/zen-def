package ui

// Colour, and the decisions about it.
//
// This file is the only place that knows what any of the themes look like. The
// Model decides WHICH palette the window wears (settings.theme, plus the
// desktop's own answer when that is "auto", in settings.go); this file turns
// that name into colours; the frame hands four of them to material and every
// other drawing site asks the scheme it was given. No theme colour literal is
// left in a drawing file — the
// ones that remain are the letter-badge palette in icons.go, which is an app's
// identity rather than a theme colour — and that is what keeps a dark window
// from having "faded" grey-on-grey text: fading a foreground towards white is
// wrong the moment the page is dark.

import (
	"fmt"
	"image/color"
	"sort"
	"strconv"
	"strings"

	"zen-def/internal/config"
	"zen-def/internal/xdg"
)

// pal is one lightness of the app's colour set. It is a value, not a pointer:
// copying eight colours is cheaper than the discipline it buys.
type pal struct {
	dark bool

	// The four colours material asks for. Everything a widget draws by itself
	// (buttons, editors, the caret, selection) comes from these.
	bg         color.NRGBA // the page
	fg         color.NRGBA // the text
	contrastBg color.NRGBA // the active, important control
	contrastFg color.NRGBA // text on contrastBg

	// The three sentence colours, and the two surfaces that are not the page.
	warn  color.NRGBA
	err   color.NRGBA
	ok    color.NRGBA
	card  color.NRGBA // a placeholder square, a dialog card
	plate color.NRGBA // the deeper square behind an absent icon

	// scrim dims the window behind an open dialog.
	scrim color.NRGBA

	// fade is where secondary text ends up when faded() mixes it away from the
	// foreground: the reference's own Muted colour, which is what that field was
	// for. Zero means the page, which is how the two shipped sets have always
	// done it — and right, until the page is mid-grey.
	fade color.NRGBA
}

// The light set is the one the app shipped with, so a user who never opens a
// config file sees exactly what they saw before.
var lightPal = pal{
	dark:       false,
	bg:         rgb(0xffffff),
	fg:         rgb(0x000000),
	contrastBg: rgb(0x3f51b5),
	contrastFg: rgb(0xffffff),
	warn:       rgb(0xc06010),
	err:        rgb(0xc02020),
	ok:         rgb(0x207030),
	card:       rgb(0xeeeeee),
	plate:      rgb(0xdddddd),
	scrim:      color.NRGBA{R: 0, G: 0, B: 0, A: 0x60},
}

// darkPal is the same set with the page inverted and every accent lifted: the
// light scheme's 0x207030 green on a #232629 page is the contrast failure this
// file exists to prevent, so the dark accents are the light ones with their
// lightness raised until they read on a dark page.
var darkPal = pal{
	dark:       true,
	bg:         rgb(0x232629),
	fg:         rgb(0xeff0f1),
	contrastBg: rgb(0x4d62c8),
	contrastFg: rgb(0xffffff),
	warn:       rgb(0xe8a33d),
	err:        rgb(0xf08787),
	ok:         rgb(0x7cc98a),
	card:       rgb(0x3a3f44),
	plate:      rgb(0x4a5057),
	scrim:      color.NRGBA{R: 0, G: 0, B: 0, A: 0x99},
}

// The five profiles beyond light and dark.
//
// They are the palettes the sibling project's theme.go carries, written in this
// file's vocabulary:
//
//	BG  → bg     Text → fg      Accent → contrastBg   Success/Error/Warn → ok/err/warn
//	Panel → card (a raised square, a dialog card)
//	TabBG → plate (the square recessed BEHIND an absent icon)
//	Muted → fade (the far end of faded(), this app's secondary text)
//
// plate is the one field that never arrives intact, and not by accident: the
// reference's tab colour sits on the far side of its page from this app's plate
// — darker, where dark here means further from the text — and every one of the
// five is within 1.13:1 of its own page, which is not a surface but a smudge.
// Each plate line therefore names the value it replaced.
//
// Where a reference colour could not carry the invariant darkPal's comment
// states — an accent must READ on its own page — the colour below is the lifted
// one, its line gives the reference and the measured ratio, and
// TestThePalettesRead is what checks the claim. contrastFg is the ink on a
// filled control, hand-picked rather than computed: the house luminance
// threshold (icons.go, onColor) still calls a cyan like midnight's #00c8ff
// "dark enough for white text", which is a contrast failure with a name on it.
var grayPal = pal{
	dark:       false,
	bg:         rgb(0xd4d4d4),
	fg:         rgb(0x1a1a1a),
	contrastBg: rgb(0x7a2c7a),
	contrastFg: rgb(0xffffff),
	warn:       rgb(0x7c4f00), // the reference's #a06a00 is 3.1:1 on a grey page
	err:        rgb(0x8a0000),
	ok:         rgb(0x065a0b), // the reference's #0b6e0b is 3.6:1 on a selected row
	card:       rgb(0xe4e4e4), // the reference's #d8d8d8 is 1.04:1 from the page
	plate:      rgb(0xbcbcbc), // the reference's #c8c8c8 is 1.13:1
	scrim:      color.NRGBA{R: 0, G: 0, B: 0, A: 0x60},
	// The mid-grey page is where the house fade stops working: black mixed 55%
	// towards #d4d4d4 is #808080, which is 2.7:1 — secondary text written in
	// the page itself. So gray's text fades towards the grey the reference calls
	// muted, and stops while it still reads.
	fade: rgb(0x5a5a5a),
}

var midnightPal = pal{
	dark:       true,
	bg:         rgb(0x0b1c2d),
	fg:         rgb(0xe6f1ff),
	contrastBg: rgb(0x00c8ff),
	contrastFg: rgb(0x081626), // the theme's own deepest surface: black-on-cyan, not white
	warn:       rgb(0xffd54f),
	err:        rgb(0xff5252),
	ok:         rgb(0x00e676),
	card:       rgb(0x102a44), // the reference's Panel, which does read
	plate:      rgb(0x1d4267), // the reference's #081626 is 1.06:1, and darker, not recessed
	// A black veil cannot darken a page that is already this black: at any alpha
	// it moves #0b1c2d by less than the 1.2:1 a veil has to be worth. So
	// midnight's veil is its own text colour, and the page washes pale.
	scrim: color.NRGBA{R: 0xe6, G: 0xf1, B: 0xff, A: 0x1a},
	fade:  rgb(0x8fb3d9), // the reference's Muted
}

var solarizedPal = pal{
	dark:       true,
	bg:         rgb(0x002b36), // base03
	fg:         rgb(0xeee8d5), // base2
	contrastBg: rgb(0x1f7ab8), // the reference's #268bd2 holds only 3.7:1 of white ink
	contrastFg: rgb(0xffffff),
	warn:       rgb(0xb58900),
	err:        rgb(0xff6b5b), // base03 is a hard page for solarized-red's 3.3:1,
	ok:         rgb(0x9ec400), // and base-green is a hard ink on a selected row: 4.2:1
	card:       rgb(0x073642), // base02, the reference's Panel
	plate:      rgb(0x1c5563), // the reference's #00232e is 1.09:1, and darker, not recessed
	scrim:      color.NRGBA{R: 0, G: 0, B: 0, A: 0xb3},
	fade:       rgb(0x586e75), // base01, the reference's Muted
}

// cobaltPal is Cobalt2, whose accent is black-on-yellow by its own author's
// rule: the filled control takes dark ink, which no light theme ever needed.
var cobaltPal = pal{
	dark:       true,
	bg:         rgb(0x193549),
	fg:         rgb(0xffffff),
	contrastBg: rgb(0xffc600),
	contrastFg: rgb(0x193549),
	warn:       rgb(0xff9f1c),
	err:        rgb(0xf2838a), // the reference's #f07178 is 4.1:1 on a warning strip
	ok:         rgb(0x9aedfe),
	card:       rgb(0x2b4a6e), // the reference's #213552 is 1.03:1 from its own page,
	plate:      rgb(0x33587f), // and its #142d41 is 1.11:1: invisible card, invisible plate
	scrim:      color.NRGBA{R: 0, G: 0, B: 0, A: 0x99},
	fade:       rgb(0x3d5a80), // the reference's Muted
}

var highContrastPal = pal{
	dark:       true,
	bg:         rgb(0x0a0a0a),
	fg:         rgb(0xfafafa),
	contrastBg: rgb(0x00ffff),
	contrastFg: rgb(0x000000),
	warn:       rgb(0xffff00),
	err:        rgb(0xff0000), // 5.0:1 on near-black, which is the whole point of the profile
	ok:         rgb(0x00ff00),
	card:       rgb(0x1e1e1e), // the reference's #141414 is 1.07:1 on black,
	plate:      rgb(0x333333), // and its #050505 is 1.03:1 — the opposite of what this profile is for
	// A black veil on a black page is no veil at all: 1.05:1 at any alpha. This
	// one washes the page grey, the only direction a #0a0a0a page can move in.
	scrim: color.NRGBA{R: 0xfa, G: 0xfa, B: 0xfa, A: 0x26},
	fade:  rgb(0xcfcfcf), // the reference's Muted
}

// pals is the table the settings file's names are looked up in. The keys are
// config's constants rather than strings, so a renamed setting breaks the build
// here instead of at runtime; the other direction — a name config allows and
// this file has no colours for — is TestEveryThemeNameHasAPalette's job.
var pals = map[string]pal{
	config.ThemeLight:         lightPal,
	config.ThemeDark:          darkPal,
	config.ThemeGray:          grayPal,
	config.ThemeMidnight:      midnightPal,
	config.ThemeSolarizedDark: solarizedPal,
	config.ThemeCobalt2:       cobaltPal,
	config.ThemeHighContrast:  highContrastPal,
}

// palNamed is the whole decision: a settings name in, a colour set out. An
// unknown name gets the light set, which is what a caller that skipped config's
// repair deserves, and is never reached from a settings file.
func palNamed(name string) pal {
	if p, ok := pals[name]; ok {
		return p
	}
	return lightPal
}

// --------------------------------------------------------- patched palettes ---

// colourPatch is the settings file's `theme_colors`, parsed: the name of a
// palette field, and the colour the user asked that field to wear. It is built
// ONCE, at settings load, because a key the file spelled wrong is a note the
// user should read once rather than one the frame would reprint every frame.
type colourPatch map[string]color.NRGBA

// palColours is the ONE list of patchable colours: one entry per colour field
// of pal, keyed by that field's own name in the spelling the settings file
// uses (snake_case), and applied by a setter that touches exactly that field.
// appearance_test.go asserts the set against the struct itself and against the
// list PROJECT_OVERVIEW.md prints, so the three cannot drift apart — and a palette field
// added without a line here is a failing test, not an unpatchable colour.
var palColours = map[string]func(*pal, color.NRGBA){
	"bg":          func(p *pal, c color.NRGBA) { p.bg = c },
	"fg":          func(p *pal, c color.NRGBA) { p.fg = c },
	"contrast_bg": func(p *pal, c color.NRGBA) { p.contrastBg = c },
	"contrast_fg": func(p *pal, c color.NRGBA) { p.contrastFg = c },
	"warn":        func(p *pal, c color.NRGBA) { p.warn = c },
	"err":         func(p *pal, c color.NRGBA) { p.err = c },
	"ok":          func(p *pal, c color.NRGBA) { p.ok = c },
	"card":        func(p *pal, c color.NRGBA) { p.card = c },
	"plate":       func(p *pal, c color.NRGBA) { p.plate = c },
	"scrim":       func(p *pal, c color.NRGBA) { p.scrim = c },
	"fade":        func(p *pal, c color.NRGBA) { p.fade = c },
}

// palColourNames is every key of palColours, sorted: what a note lists and what
// a test compares the documented list against.
func palColourNames() []string {
	out := make([]string, 0, len(palColours))
	for k := range palColours {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// parseColourPatch reads the settings file's `theme_colors` into a patch, and
// returns one note per entry zen-def will not wear. Two ways to fail, and both
// are said in the same words:
//
//   - a key that is not a palette field ("background", or "contrastBg" spelled
//     the Go way) — the shipped colour of that field stays, and the note names
//     the key the file actually used;
//   - a value that is not a colour (no '#', the wrong length, a hex digit that
//     is not one) — and the field is left ALONE rather than half-written, which
//     is why #0d22 is refused instead of becoming a pale blue nobody typed.
//
// A valid entry is applied even when its neighbour is broken: the promise is
// per field, and losing three good colours to one typo would be the silent
// behaviour change this whole file exists to prevent.
func parseColourPatch(in map[string]string, notes []string) (colourPatch, []string) {
	out := colourPatch{}
	for _, k := range sortedKeys(in) {
		if _, ok := palColours[k]; !ok {
			notes = append(notes, fmt.Sprintf("settings: theme_colors says %q, which is not a palette colour "+
				"(the names are %s); that colour keeps the palette's own", k, strings.Join(palColourNames(), ", ")))
			continue
		}
		c, ok := parseHexColour(in[k])
		if !ok {
			notes = append(notes, fmt.Sprintf("settings: theme_colors %q is %q, not a colour: "+
				"write #rgb, #rrggbb or #rrggbbaa; %s keeps the palette's own", k, in[k], k))
			continue
		}
		out[k] = c // palColours[k] is applied by pal.patched, which owns the order
	}
	return out, notes
}

// patched puts the user's colours over a palette. It is the ONLY place a
// shipped set is modified, and it modifies the BASES: every derived surface
// (selRow, roleChipActive, warnStrip, …) is a method that mixes the fields
// below, so it moves with the patch without a line of code that knows a patch
// happened. An empty patch is the palette, byte for byte.
//
// One flag IS re-derived, and only when the patch touches the field it is
// about: `dark` is what Model.Dark() and the startup notes quote back, so a key
// that paints a light page onto a profile called dark must not be able to make
// the note lie. It uses the house rule (xdg.IsDarkRGB — the same one the letter
// badges and the KDE colour table are answered by), and on the shipped palettes
// it agrees with the flag they were written with, which is what
// TestThemeColorsShipsThePalettesUntouched pins.
func (p pal) patched(c colourPatch) pal {
	for k, col := range c {
		if set, ok := palColours[k]; ok {
			set(&p, col)
		}
	}
	if _, painted := c["bg"]; painted {
		p.dark = xdg.IsDarkRGB(p.bg.R, p.bg.G, p.bg.B)
	}
	return p
}

// parseHexColour reads #rgb, #rrggbb and #rrggbbaa, either case of either.
// The alpha of the short and long forms is opaque; #rrggbbaa is the only
// spelling that can paint a translucent scrim, which is why it is accepted.
func parseHexColour(s string) (color.NRGBA, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '#' {
		return color.NRGBA{}, false
	}
	hex := s[1:]
	switch len(hex) {
	case 3: // #rgb, each digit doubled
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	case 6, 8:
	default:
		// #rgba and #rrggbbdda are NOT accepted: a truncated #rrggbb (the
		// mistake a hand-edit actually makes) must be refused, not quietly
		// re-read as a colour with an alpha nobody typed.
		return color.NRGBA{}, false
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return color.NRGBA{}, false
	}
	c := color.NRGBA{A: 0xff}
	if len(hex) == 8 {
		c = color.NRGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}
		return c, true
	}
	c.R, c.G, c.B = uint8(v>>16), uint8(v>>8), uint8(v)
	return c, true
}

// sortedKeys is the determinism of a map the user wrote: the same file must
// produce the same notes twice in a row.
func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// faded is the house style for secondary text: the foreground, part of the way
// towards the page it sits on — or towards the palette's own floor, where the
// page is too near the middle to be one.
func (p pal) faded(t float32) color.NRGBA { return mix(p.fg, p.fadeTo(), t) }

// fadeTo is the far end of a fade.
func (p pal) fadeTo() color.NRGBA {
	if p.fade.A == 0 {
		return p.bg
	}
	return p.fade
}

// dim returns one of the scheme's own colours, part of the way to the page.
// Callers use it when the colour being faded is not the foreground — a
// greyed-out accent background, a computed row colour.
func (p pal) dim(c color.NRGBA, t float32) color.NRGBA { return mix(c, p.bg, t) }

// surface is the page colour, named for the call sites that read better with
// a word than a field.
func (p pal) surface() color.NRGBA { return p.bg }

// ------------------------------------------------- the painted surfaces ---

// Each surface the widgets paint text ON is named ONCE, here, and the drawing
// files call the accessor. TestTextReadsWhereItIsPainted grades these same
// accessors (with the shipped palettes' bytes pinned as a golden), so a
// factor changed here is a factor the contrast test re-grades — it cannot be
// left behind the way a list "copied from the call site" was.

// selRow is the selected row's plate (types.go, apps.go, pathbrowser.go).
func (p pal) selRow() color.NRGBA { return mix(p.bg, p.contrastBg, 0.12) }

// roleChipActive is the Common-tasks chip that is switched on (types.go).
func (p pal) roleChipActive() color.NRGBA { return mix(p.bg, p.contrastBg, 0.25) }

// warnStrip is the banner area's background (layout.go).
func (p pal) warnStrip() color.NRGBA { return mix(p.bg, p.warn, 0.06) }

// deadButton is a greyed-out button's plate (apps.go, pathbrowser.go,
// entrydialogs.go).
func (p pal) deadButton() color.NRGBA { return mix(p.bg, p.fg, 0.08) }

// planBlock is the plate under the verbatim plan text (preview.go,
// entrydialogs.go, types.go footer).
func (p pal) planBlock() color.NRGBA { return mix(p.bg, p.fg, 0.05) }

// deadAccent is the filled button whose action is unavailable (types.go).
func (p pal) deadAccent() color.NRGBA { return p.dim(p.contrastBg, 0.35) }

// stillTab is the tab button that is not showing (layout.go).
func (p pal) stillTab() color.NRGBA { return mix(p.bg, p.fg, 0.10) }

// quietChip is the Common-tasks chip that is switched off (types.go).
func (p pal) quietChip() color.NRGBA { return mix(p.bg, p.fg, 0.03) }

// fieldPlate is a dialog field or neutral button's plate (entrydialogs.go,
// preview.go, types.go).
func (p pal) fieldPlate() color.NRGBA { return mix(p.bg, p.fg, 0.12) }

// iconPlate is the square behind an icon candidate (types.go candidate,
// entrydialogs.go icon placeholder).
func (p pal) iconPlate() color.NRGBA { return mix(p.bg, p.contrastBg, 0.10) }

// mix blends a towards b by t.
func mix(a, b color.NRGBA, t float32) color.NRGBA {
	return color.NRGBA{
		R: byte(float32(a.R)*(1-t) + float32(b.R)*t),
		G: byte(float32(a.G)*(1-t) + float32(b.G)*t),
		B: byte(float32(a.B)*(1-t) + float32(b.B)*t),
		A: byte(float32(a.A)*(1-t) + float32(b.A)*t),
	}
}

func rgb(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xff}
}
