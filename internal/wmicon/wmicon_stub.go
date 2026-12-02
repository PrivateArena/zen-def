//go:build !(((linux && !android) || freebsd || openbsd) && !nox11 && cgo)

package wmicon

// supported is false where X11 is not linked in. On Wayland there is no icon
// property a client may set, and on Windows and macOS the icon is not a runtime
// call at all: it travels in the executable resources (cmd/gio's .syso, which
// Gio loads by id 1 for its window class) and in the app bundle's .icns.
const supported = false

func publish(uintptr, []uint32) error { return ErrUnsupported }
