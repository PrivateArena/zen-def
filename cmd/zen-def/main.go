// Command zen-def is the Default Applications editor: a Gio window over the
// freedesktop MIME registry. It reads the XDG layers, shows what opens what and
// why, and writes exactly one byte-preserving file when you tell it to.
//
// It never spawns a subprocess (plan §4, `make no-exec-gate`) and the only code
// that touches the disk is internal/mimeapps/apply.go
// (`make single-writer-gate`).
package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"zen-def/assets/icons/appicon"
	"zen-def/internal/config"
	"zen-def/internal/ui"
	"zen-def/internal/wmicon"
	"zen-def/internal/xdg"
)

// AppID is the application's one name, and the only string the icon chain is
// allowed to start from: app.ID publishes it as the X11 WM_CLASS and the Wayland
// app_id, the desktop entry's StartupWMClass repeats it, its Icon= asks the
// hicolor theme for it, assets/icons names every artifact after it, and
// macOS's Info.plist points CFBundleIconFile at it. Renaming therefore means
// editing this constant, APP_ID in assets/icons/build.py, the entry's file name
// and the plist's two names — and cmd/zen-def/iconchain_test.go then fails the
// suite until every artifact follows, because none of these mismatches prints an
// error anywhere: it only shows a generic tile.
//
// The Windows resource is generated from the .ico of the same name; `make
// icon-syso` needs rsrc (go install github.com/akavel/rsrc@latest) and the file
// it writes is committed, because a cross build needs no Windows.
//
//go:generate rsrc -ico ../../assets/icons/zen-def.ico -o icon_windows_amd64.syso
const AppID = "zen-def"

// windowTitle is the WM title. English only, per the locked decision Q4.
const windowTitle = "Default Applications"

// init pins the application id before any window exists: Gio publishes app.ID
// when the window is created, and its default is the executable name — so a
// renamed binary, or one run out of a build directory, would match no desktop
// entry and no installed icon. Package initialisation runs before run().
func init() {
	app.ID = AppID
}

func main() {
	// Gio takes over the main thread on some platforms, so the loop runs in a
	// goroutine and app.Main owns main (gioui.org/app doc, "Main").
	errCh := make(chan error, 1)
	go func() { errCh <- run() }()

	// Ctrl-C and a kill from `timeout` must exit 0: the writes are synchronous
	// inside the click handler, so there is nothing to flush and no reason to
	// report a crash for an ordinary shutdown.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		s := <-sigCh
		fmt.Fprintf(os.Stderr, "zen-def: received %s, shutting down\n", s)
		os.Exit(0)
	}()

	go func() {
		if err := <-errCh; err != nil {
			fmt.Fprintln(os.Stderr, "zen-def:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}()

	app.Main()
}

// run builds the window and runs the event loop. Every failure here is a
// printed message and a non-zero exit: never a panic, never a toolkit dialog.
func run() error {
	env := xdg.Load()
	if !env.Valid() {
		return fmt.Errorf("$HOME is not resolvable: there is no user registry to read or write. " +
			"Set HOME (or XDG_CONFIG_HOME), or run with ZENDEF_ROOT=<fixture tree>")
	}
	// The settings are read ONCE, here, and handed to the Model: the window's
	// geometry and every behaviour default are the same values, and a second
	// load in the same process could disagree with the first.
	cfg, notes, where := config.Load(env)
	model, err := ui.NewModel(env, cfg, where, notes)
	if err != nil {
		return err
	}
	// Which settings file is in charge, and what the desktop said about light
	// and dark: said once, to stderr, because a search across three locations
	// that prints nothing is a mystery the user has to debug.
	for _, note := range model.SettingsNotes() {
		fmt.Fprintln(os.Stderr, "zen-def:", note)
	}

	w := new(app.Window)
	// The size and the title are hints; the DPI comes from the window manager
	// through every FrameEvent's Metric, which is why everything below is
	// measured in unit.Dp and never in pixels. The two sizes and the finger
	// size are the settings file's (`window_size`, `window_min_size`,
	// `touch_target_dp`) or, when the file said nothing, the numbers this
	// function has always passed: config's accessors answer the shipped pair,
	// so there is no second default to keep in sync here.
	//
	// They apply at STARTUP, from the one config.Load this process does: a
	// running window is not re-sized, which is the same contract `theme` has.
	start, smallest := cfg.StartSize(), cfg.MinimumSize()
	w.Option(
		app.Title(windowTitle),
		app.Size(unit.Dp(start.W), unit.Dp(start.H)),
		app.MinSize(unit.Dp(smallest.W), unit.Dp(smallest.H)),
	)

	// material.NewTheme takes no arguments in v0.10 (F33); fonts come from the
	// text.Shaper it builds, which loads system fonts, so Thai names render.
	th := material.NewTheme()
	th.FingerSize = unit.Dp(cfg.FingerDP())

	u := ui.New(w, th, model)
	// The window manager's icon is published from the frame's event stream, which
	// the frame owns; see iconPublisher for why the frame only watches.
	u.OnEvent(iconPublisher())
	// The async loads (application catalog, descriptions, icon index) post to
	// the model and wake the window through Invalidate.
	model.Start(w.Invalidate)
	return u.Loop()
}

// iconPublisher returns the observer that hands the window its face.
//
// Gio reports the X11 window id in a view event before the first frame, which is
// the earliest a panel can be told what the icon looks like: a taskbar button
// painted from a generic tile before that stays that way until something
// invalidates it. The returned closure runs on the loop's own goroutine, so it
// only notes the id and starts the write; the write itself costs an X round trip
// and has no business in the frame that is about to be laid out. It happens once
// per process — the property belongs to the window for its whole life.
//
// On Wayland the view event is a Wayland one, x11IconView never matches, and there
// is no icon property a client may set: the shell resolves the icon from app.ID
// and the desktop entry, which is what the installed hicolor tree is for.
func iconPublisher() func(event.Event) {
	iconPublished := false
	return func(e event.Event) {
		if iconPublished {
			return
		}
		window, ok := x11IconView(e)
		if !ok {
			return
		}
		iconPublished = true
		go publishWindowIcon(window)
	}
}

// publishWindowIcon writes _NET_WM_ICON on the window the toolkit reported, from
// the rasters the binary carries (assets/icons/appicon, generated by
// assets/icons/build.py). Losing it costs the taskbar its picture and nothing
// else, so the failure is one line on stderr beside every other startup fact,
// and never a reason not to open the window. Supported() is a compile-time answer
// about whether this build links X11 at all, not about the session; the window id
// is what says whether there is anything to write to.
func publishWindowIcon(window uintptr) {
	if !wmicon.Supported() {
		return
	}
	if err := wmicon.Set(window, appicon.Rasters(appicon.App)); err != nil &&
		!errors.Is(err, wmicon.ErrUnsupported) {
		fmt.Fprintln(os.Stderr, "zen-def: window manager icon not set:", err)
	}
}
