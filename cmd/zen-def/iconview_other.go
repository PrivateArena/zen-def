//go:build !((linux && !android) || freebsd || openbsd)

package main

import "gioui.org/io/event"

// x11IconView has nothing to report: Windows takes its icon from the executable
// resources (see the go:generate line in main.go) and macOS from the app bundle,
// both assembled at build time.
func x11IconView(event.Event) (uintptr, bool) { return 0, false }
