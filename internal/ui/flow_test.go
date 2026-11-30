package ui

import (
	"strings"
	"testing"
)

// TestFlowRows packs the strip the way the panel will: at a laptop width the
// twelve buttons are two or three rows, at a narrow width they are more, and
// nothing is ever dropped or left empty.

func TestFlowRowsPacksWidthsIntoRows(t *testing.T) {
	for _, c := range []struct {
		name     string
		widths   []int
		maxWidth int
		want     [][]int
	}{
		{"one row fits", []int{100, 100, 100}, 400, [][]int{{0, 1, 2}}},
		{"breaks before the overflow", []int{100, 100, 100}, 250, [][]int{{0, 1}, {2}}},
		{"exact fit is a fit", []int{100, 100}, 200, [][]int{{0, 1}}},
		{"a too-wide button gets its own row", []int{500, 100, 100}, 300, [][]int{{0}, {1, 2}}},
		{"two too-wide buttons are two rows", []int{500, 600}, 300, [][]int{{0}, {1}}},
		{"unknown width is one row", []int{100, 100, 100}, 0, [][]int{{0, 1, 2}}},
		{"nothing to pack", nil, 300, nil},
		{"a zero-width button still counts", []int{0, 50}, 40, [][]int{{0}, {1}}},
	} {
		got := flowRows(c.widths, c.maxWidth)
		if rowsString(got) != rowsString(c.want) {
			t.Errorf("%s: flowRows = %s, want %s", c.name, rowsString(got), rowsString(c.want))
		}
		// Every index appears exactly once, in order: no button lost, none twice.
		seen := map[int]bool{}
		n := 0
		for _, row := range got {
			if len(row) == 0 {
				t.Errorf("%s: an empty row", c.name)
			}
			for _, i := range row {
				if seen[i] {
					t.Errorf("%s: item %d is on two rows", c.name, i)
				}
				seen[i] = true
				n++
			}
		}
		if n != len(c.widths) {
			t.Errorf("%s: %d of %d items were packed", c.name, n, len(c.widths))
		}
	}
}

// TestFlowRowsCoversTheTwelveButtonStrip is the concrete question behind the
// rule: the default table at the two widths zen-def is likely to be run at.
func TestFlowRowsCoversTheTwelveButtonStrip(t *testing.T) {
	// Nine buttons of 150 px is a wide strip: three rows at 500 px, one at 1400.
	widths := make([]int, 12)
	for i := range widths {
		widths[i] = 150
	}
	if got := len(flowRows(widths, 500)); got != 4 {
		t.Errorf("12×150px at 500px = %d rows, want 4", got)
	}
	if got := len(flowRows(widths, 1800)); got != 1 {
		t.Errorf("12×150px at 1800px = %d rows, want 1", got)
	}
}

func rowsString(rows [][]int) string {
	var bs []string
	for _, r := range rows {
		bs = append(bs, intsString(r))
	}
	return "[" + strings.Join(bs, "] [") + "]"
}

func intsString(is []int) string {
	var ss []string
	for _, i := range is {
		ss = append(ss, itoa(i))
	}
	return strings.Join(ss, " ")
}
