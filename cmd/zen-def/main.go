// Command zen-def is the Default Applications editor: a Gio window over the
// freedesktop MIME registry. It reads the XDG layers, shows what opens what and
// why, and writes exactly one byte-preserving file when you tell it to.
//
// It never spawns a subprocess (plan §4, `make no-exec-gate`) and the only code
// that touches the disk is internal/mimeapps/apply.go
// (`make single-writer-gate`).
package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"gioui.org/app"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"zen-def/internal/config"
	"zen-def/internal/ui"
	"zen-def/internal/xdg"
)

// windowTitle is the WM title. English only, per the locked decision Q4.
const windowTitle = "Default Applications"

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
	// The async loads (application catalog, descriptions, icon index) post to
	// the model and wake the window through Invalidate.
	model.Start(w.Invalidate)
	return u.Loop()
}
