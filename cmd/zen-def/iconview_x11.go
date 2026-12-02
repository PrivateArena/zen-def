//go:build (linux && !android) || freebsd || openbsd

package main

import (
	"gioui.org/app"
	"gioui.org/io/event"
)

// x11IconView picks the X11 window id out of a Gio event. The toolkit sends it as
// soon as the window exists - before the first frame is drawn - so the icon
// property lands on a window the panels have not painted yet. An empty view event
// means the window is gone. On a Wayland session the toolkit reports a
// WaylandViewEvent instead, there is no X11 window to write to, and the answer is
// always false.
func x11IconView(e event.Event) (uintptr, bool) {
	view, ok := e.(app.X11ViewEvent)
	if !ok || !view.Valid() {
		return 0, false
	}
	return view.Window, true
}
