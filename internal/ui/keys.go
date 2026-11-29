package ui

// Keyboard shortcuts: Ctrl+= bigger, Ctrl+- smaller, Ctrl+0 the desktop's
// size. They are the only keyboard shortcuts in the program — the app is
// otherwise mouse-first by design — and they exist because "the text is too
// small" must be fixable without opening a file or a menu.
//
// The chords are registered with no Focus tag, which is what makes them work
// while the caret is sitting in a search field: io/input delivers a key event to
// every matching filter, not only to the focused handler (keyFilterMatch treats
// a nil Focus as "any"). The ModShortcut filter is Ctrl everywhere except
// macOS, where it is Command.

import (
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
)

// zoomChords is the filter set for the shortcut keys, one chord per name in
// zoomKeyNames. Shift is optional because Ctrl++ IS Ctrl+Shift+= on a US layout:
// the character the keyboard reports is the shifted one, and the modifier that
// produced it arrives with it.
var zoomChords = func() []event.Filter {
	out := make([]event.Filter, 0, len(zoomKeyNames))
	for _, n := range zoomKeyNames {
		out = append(out, key.Filter{
			Name:     key.Name(n),
			Required: key.ModShortcut,
			Optional: key.ModShift,
		})
	}
	return out
}()

// handleShortcuts drains this frame's zoom chords and applies them. It runs at
// the top of the frame, BEFORE the Metric is computed, so the frame a Ctrl+=
// arrives in is already the frame that shows the new size.
func handleShortcuts(gtx layout.Context, m *Model) {
	for {
		e, ok := gtx.Event(zoomChords...)
		if !ok {
			break
		}
		k, isKey := e.(key.Event)
		if !isKey || k.State != key.Press {
			continue
		}
		if dir, reset := zoomShortcut(string(k.Name)); reset {
			m.ResetZoom()
		} else if dir != 0 {
			m.StepZoom(dir)
		}
	}
}
