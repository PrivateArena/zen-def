//go:build ((linux && !android) || freebsd || openbsd) && !nox11 && cgo

package wmicon

/*
#cgo linux pkg-config: x11
#cgo freebsd openbsd CFLAGS: -I/usr/local/include -I/usr/X11R6/include
#cgo freebsd openbsd LDFLAGS: -L/usr/local/lib -L/usr/X11R6/lib -lX11

#include <stdlib.h>
#include <X11/Xlib.h>
#include <X11/Xatom.h>

// Xlib exits the process on an unhandled protocol error, and the window the
// toolkit handed us can be gone by the time the property lands. Errors raised on
// our own connection are counted and discarded; anything raised on another one -
// Gio's, which drives rendering - goes to the handler that was installed before
// ours, so the toolkit keeps its own diagnostics.
static Display *wmIconDpy;
static int wmIconSawError;
static int wmIconErrorCode;
static XErrorHandler wmIconPrevious;
static int wmIconInstalled;

static int wmIconDiscard(Display *dpy, XErrorEvent *ev) {
	if (dpy != wmIconDpy) {
		return wmIconPrevious ? wmIconPrevious(dpy, ev) : 0;
	}
	wmIconSawError = 1;
	wmIconErrorCode = ev->error_code;
	return 0;
}

// wmIconOpen installs the discard handler once per process and never tears it
// down - restoring what we took would clobber anything installed in the meantime
// - then opens a connection of our own. While none is open wmIconDpy is NULL,
// which routes every error to the previous handler.
static Display *wmIconOpen(void) {
	if (!wmIconInstalled) {
		wmIconPrevious = XSetErrorHandler(wmIconDiscard);
		wmIconInstalled = 1;
	}
	wmIconSawError = 0;
	wmIconErrorCode = 0;
	wmIconDpy = XOpenDisplay(NULL);
	return wmIconDpy;
}

static void wmIconClose(void) {
	if (wmIconDpy == NULL) {
		return;
	}
	XSync(wmIconDpy, False);
	XCloseDisplay(wmIconDpy);
	wmIconDpy = NULL;
}

// wmIconWrite replaces the icon property. The window belongs to the toolkit, but
// a property is public data: any client may write it, which is how EWMH expects
// a client to publish its own icon.
//
// The error count is cleared between a flush and the writes, so only our own
// property is judged and nothing left over from an earlier round trip is
// mistaken for a rejected icon. On failure the server's own wording is copied
// out, because a rejected property describes three different mistakes.
static int wmIconWrite(Window w, const unsigned long *cards, int count, char *why, int whylen) {
	Atom icon = XInternAtom(wmIconDpy, "_NET_WM_ICON", False);
	XSync(wmIconDpy, False);
	wmIconSawError = 0;
	wmIconErrorCode = 0;
	XChangeProperty(wmIconDpy, w, icon, XA_CARDINAL, 32, PropModeReplace,
			(const unsigned char *)cards, count);
	XSync(wmIconDpy, False);
	if (wmIconSawError && why != NULL && whylen > 0) {
		XGetErrorText(wmIconDpy, wmIconErrorCode, why, whylen);
	}
	return wmIconSawError;
}
*/
import "C"

import (
	"fmt"
	"sync"
)

// supported is compiled in, so a build without X11 never decodes rasters it
// cannot publish.
const supported = true

// publishMu guards the C statics above: one icon, one connection, one call.
var publishMu sync.Mutex

// publish writes _NET_WM_ICON on the window the toolkit reported. It opens its
// own connection rather than writing through the toolkit's: the property needs no
// ownership, and keeping this off the display that services the render loop means
// a discarded error can never be one Gio was waiting for.
//
// Set only ever runs once Gio has created its window, which is also where
// XInitThreads gets called - the precondition for a second connection from this
// goroutine.
func publish(window uintptr, cards []uint32) error {
	// Property values of format 32 travel as C longs, not as 32 bit words.
	buf := make([]C.ulong, len(cards))
	for i, v := range cards {
		buf[i] = C.ulong(v)
	}

	publishMu.Lock()
	defer publishMu.Unlock()

	if C.wmIconOpen() == nil {
		return ErrNoDisplay
	}
	defer C.wmIconClose()

	// The wording has to be read while the connection is still open.
	why := make([]C.char, 256)
	if C.wmIconWrite(C.Window(window), &buf[0], C.int(len(buf)), &why[0], C.int(len(why))) != 0 {
		// Most often BadWindow: the toolkit's window was gone before the write
		// landed, which is a reason for a log line and nothing more.
		return fmt.Errorf("wmicon: the X server rejected the icon property: %s",
			C.GoString(&why[0]))
	}
	return nil
}
