package ui

// flowRows is the packing rule of the Common-tasks panel: given the measured
// width of every button, which ones share a row.
//
// It is here, and not inside a Layout method, because "does this fit" is a
// decision, and — like the rest of the non-pixel files — this one imports
// nothing from gioui.org, so a test can insist that twelve buttons become the
// rows a user can actually read at 1024 px and at 640 px without opening a
// window.

// flowRows packs items of the given widths into rows of at most maxWidth
// pixels, filling each row left to right, and returns the ITEM INDEXES of every
// row in order.
//
// Two rules worth naming. A row is never left empty: an item wider than the
// window gets a row of its own rather than being pushed off-screen or dropped,
// because a button that does not fit is still a task someone wants to set. And
// an unknown width (maxWidth <= 0, which is what an unconstrained measure
// reports) means "one row", so the caller that cannot tell the width is never
// given a staircase of one button each.
func flowRows(widths []int, maxWidth int) [][]int {
	if len(widths) == 0 {
		return nil
	}
	if maxWidth <= 0 {
		return [][]int{indexes(len(widths))}
	}
	var rows [][]int
	cur, used := []int{}, 0
	for i, w := range widths {
		if len(cur) > 0 && used+w > maxWidth {
			rows = append(rows, cur)
			cur, used = nil, 0
		}
		cur = append(cur, i)
		used += w
	}
	return append(rows, cur)
}

// indexes is 0..n-1.
func indexes(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}
