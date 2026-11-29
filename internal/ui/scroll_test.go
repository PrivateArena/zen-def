package ui

// scrollBoost is the arithmetic of the wheel: pixels measured in, rows owed
// out. It is a pure function over two list positions so the interesting cases —
// the ends of the list, a relayout that moved nothing, a fraction of a row — are
// testable without a window.

import (
	"math"
	"testing"

	"gioui.org/layout"
)

func TestWheelMultiplierBuysRowsNotBounce(t *testing.T) {
	const (
		rows    = 100
		rowH    = 40 // px, the average the list reports
		notch   = 10 // px, what one X11 wheel click is worth
		lengths = rows * rowH
	)
	pos := layout.Position{Length: lengths}
	moved := layout.Position{Length: lengths}

	for _, c := range []struct {
		name     string
		before   layout.Position
		after    layout.Position
		n        int
		speed    float64
		want     float32
		wantMove bool
	}{
		{
			name:   "the default multiplier leaves the wheel alone",
			before: pos, after: withOffset(moved, notch), n: rows, speed: 1,
		},
		{
			name:   "×4 turns a 10 pixel notch into a row",
			before: pos, after: withOffset(moved, notch), n: rows, speed: 4,
			want: 0.75, wantMove: true, // 30 more px of a 40 px row
		},
		{
			name:   "a row already crossed is measured in rows",
			before: withFirst(pos, 5), after: withFirst(moved, 6), n: rows, speed: 4,
			want: 3, wantMove: true,
		},
		{
			name:   "the bottom of the list is a wall",
			before: withFirst(pos, 98), after: withFirst(moved, 99), n: rows, speed: 4,
			want: 1, wantMove: true, // only one row is left below it
		},
		{
			name:   "the top of the list is a wall",
			before: withOffset(pos, 20), after: withOffset(moved, notch), n: rows, speed: 4,
			want: -0.25, wantMove: true, // only 10 px are left above it
		},
		{
			name:   "a relayout that scrolled nothing is not a wheel move",
			before: pos, after: layout.Position{Length: lengths / 2}, n: rows, speed: 4,
		},
		{
			name:   "an empty list cannot be pushed",
			before: pos, after: withOffset(moved, notch), n: 0, speed: 4,
		},
		{
			name:   "a list whose size is not known yet is not pushed either",
			before: layout.Position{}, after: withOffset(layout.Position{}, notch), n: rows, speed: 4,
		},
		{
			name:   "zero is off, not infinite",
			before: pos, after: withOffset(moved, notch), n: rows, speed: 0,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok := scrollBoost(c.before, c.after, c.n, c.speed)
			if ok != c.wantMove {
				t.Fatalf("moved = %v (%v rows), want %v", ok, got, c.wantMove)
			}
			if !c.wantMove {
				return
			}
			if math.Abs(float64(got-c.want)) > 0.01 {
				t.Errorf("boost = %v rows, want %v", got, c.want)
			}
		})
	}
}

// TestWheelBoostGrowsWithTheMultiplier is the point of the setting: more
// multiplier, more distance, and nothing pathological at the extremes.
func TestWheelBoostGrowsWithTheMultiplier(t *testing.T) {
	before := layout.Position{Length: 4000}
	after := layout.Position{Length: 4000, Offset: 10}
	last := float32(-1)
	for _, speed := range []float64{2, 3, 4, 6, 8, 12} {
		got, ok := scrollBoost(before, after, 100, speed)
		if !ok {
			t.Fatalf("speed %v moved nothing", speed)
		}
		if got <= last {
			t.Errorf("speed %v gave %v rows, which is not more than %v", speed, got, last)
		}
		last = got
	}
}

func withOffset(p layout.Position, off int) layout.Position {
	p.Offset = off
	return p
}

func withFirst(p layout.Position, first int) layout.Position {
	p.First = first
	return p
}
