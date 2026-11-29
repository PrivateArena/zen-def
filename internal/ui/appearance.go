package ui

// Colour, and the one decision about it.
//
// This file is the only place that knows what "dark" looks like. The Model
// decides WHETHER the window is dark (settings.theme plus the desktop's own
// answer, in settings.go); this file turns that bool into colours; the frame
// hands four of them to material and every other drawing site asks the
// scheme it was given. No theme colour literal is left in a drawing file — the
// ones that remain are the letter-badge palette in icons.go, which is an app's
// identity rather than a theme colour — and that is what keeps a dark window
// from having "faded" grey-on-grey text: fading a foreground towards white is
// wrong the moment the page is dark.

import (
	"image/color"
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

// palFor is the whole decision: a bool in, a colour set out.
func palFor(dark bool) pal {
	if dark {
		return darkPal
	}
	return lightPal
}

// faded is the house style for secondary text: the foreground, part of the way
// towards the page it sits on.
func (p pal) faded(t float32) color.NRGBA { return mix(p.fg, p.bg, t) }

// dim returns one of the scheme's own colours, part of the way to the page.
// Callers use it when the colour being faded is not the foreground — a
// greyed-out accent background, a computed row colour.
func (p pal) dim(c color.NRGBA, t float32) color.NRGBA { return mix(c, p.bg, t) }

// surface is the page colour, named for the call sites that read better with
// a word than a field.
func (p pal) surface() color.NRGBA { return p.bg }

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
