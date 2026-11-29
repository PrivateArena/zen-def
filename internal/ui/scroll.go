package ui

// Wheel scrolling, faster.
//
// A Gio list moves by the platform's scroll distance: on X11 that is a flat 10
// pixels per notch (app/os_x11.go, `scrollScale`), which is under one row of
// the app list, so a 300-type list takes a wrist workout. This file spends the
// configured multiplier without touching the platform's number: it measures
// what the wheel just did and asks the list for the extra distance.
//
// The pattern is the settled one from gio-design: ScrollBy after the layout,
// guarded by a settling frame, capped at the distance still available.
//
//   - mutating Position.Offset after Layout, or accumulating an offset before
//     it, pushes the list past its bounds and Gio's own clamp bounces it back;
//   - ScrollBy without the settling frame changes Position, the next frame reads
//     that change as another wheel move, and the list accelerates on its own;
//   - intercepting pointer scroll events is unreliable at this depth of area
//     hierarchy: the list's internal gesture already owns the scroll.
//
// scrollBoost is the arithmetic, and it is pure so a test can assert it without
// a window; scroll is the only place that talks to Gio.

import (
	"gioui.org/layout"
	"gioui.org/op"
)

// scroller is one list's scroll-speed state: the frame in which the extra
// distance is still being settled. It lives beside the list's widget.List,
// which is where the scroll position itself lives.
type scroller struct {
	settling bool
}

// scroll lays a list out through do and then moves it the extra distance.
// n is the number of rows, needed to turn pixels into rows.
func (s *scroller) scroll(gtx layout.Context, list *layout.List, n int, speed float64, do func(layout.Context) layout.Dimensions) layout.Dimensions {
	if s.settling {
		// This frame's Position change was ours, not the wheel's.
		s.settling = false
		return do(gtx)
	}
	before := list.Position
	dims := do(gtx)
	if items, ok := scrollBoost(before, list.Position, n, speed); ok {
		list.ScrollBy(items)
		s.settling = true
		gtx.Execute(op.InvalidateCmd{})
	}
	return dims
}

// scrollBoost is the whole decision: given where the list was before the wheel
// moved it and where it is after, how many MORE rows to jump.
//
// The measured move is the row-crossings plus the pixel change of the partially
// visible row; the multiplier owes (speed-1) of it. The cap is the point of the
// exercise: an uncapped jump past the last row (or before the first) is what
// makes a list bounce.
func scrollBoost(before, after layout.Position, n int, speed float64) (float32, bool) {
	if speed <= 0 || speed == 1 || n <= 0 || after.Length <= 0 {
		return 0, false
	}
	avg := float64(after.Length) / float64(n)
	if avg <= 0 {
		return 0, false
	}
	d := float64(after.First-before.First)*avg + float64(after.Offset-before.Offset)
	if d > -0.5 && d < 0.5 {
		return 0, false // not a wheel move, or a rounding artifact of a relayout
	}
	extra := d * (speed - 1)
	if d > 0 {
		rem := float64(n-after.First)*avg - float64(after.Offset)
		if extra > rem {
			extra = rem
		}
	} else {
		avail := float64(after.First)*avg + float64(after.Offset)
		if -extra > avail {
			extra = -avail
		}
	}
	items := float32(extra / avg)
	if items == 0 {
		return 0, false
	}
	return items, true
}
