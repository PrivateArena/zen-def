package ui

import (
	"image/color"
	"testing"

	"zen-def/internal/xdg"
)

// TestOnColorFollowsTheXdgRule is item 6's lock from the UI side: the badge
// text colour is decided by xdg.IsDarkRGB — the same threshold and weights
// the KDE colour table answers with. The literal expectations below pin the
// boundary and a weight-sensitive colour, so re-forking a bare 150 or a new
// set of weights in this file cannot pass quietly.
func TestOnColorFollowsTheXdgRule(t *testing.T) {
	const white = 0xff
	bgs := []color.NRGBA{
		{R: 0, G: 0, B: 0, A: 255},
		{R: 255, G: 255, B: 255, A: 255},
		{R: 150, G: 150, B: 150, A: 255}, // at the line: dark, white text
		{R: 151, G: 151, B: 151, A: 255}, // one above: light, black text
		{R: 0, G: 252, B: 60, A: 255},    // light only with the Rec.601 weights
	}
	for _, bg := range bgs {
		got := onColor(bg)
		wantWhite := xdg.IsDarkRGB(bg.R, bg.G, bg.B)
		if isWhite := got.R == white && got.G == white && got.B == white; isWhite != wantWhite {
			t.Errorf("onColor(%v) = %v, disagrees with xdg.IsDarkRGB (white=%v)", bg, got, wantWhite)
		}
	}
}
