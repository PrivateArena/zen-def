package ui

import (
	"fmt"
	"image"
	"image/color"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// UI is the frame: the tab bar, the banner area, the tab body, the status
// line and the dialog overlay. It owns the Gio widgets; Model owns the
// meaning. Everything this file decides is pixels.
type UI struct {
	win   *app.Window
	th    *material.Theme
	m     *Model
	ops   op.Ops
	icons *iconCache
	// onEvent sees every event the loop reads, before the frame acts on it. The
	// queue has exactly ONE reader, so a second goroutine that wanted the
	// toolkit's window handle would steal frames from here; the process owner
	// installs its window-manager policy as an observer instead (cmd/zen-def
	// publishes the icon from the X11 view event that way). nil on every build
	// that has nothing to watch for.
	onEvent func(event.Event)
	// pal is the colour set the window is currently drawn with, refreshed once
	// per frame from the model's decision (Model.ThemeName) and handed to every
	// widget so no drawing code has to ask which theme it is or why.
	pal pal
	// dens is the same trick for the rhythm (Model.Density): the frame decides
	// once, every widget prints the numbers it was given, and no site reads a
	// package-level default.
	dens density

	tabs  [2]widget.Clickable
	types typesTab
	apps  appsTab
	prev  preview

	entry *entryDialog
	rem   removeDialog
	// chooser is the path picker (F17). It lives on the frame, not on a dialog,
	// because any field may open it, and it draws above whatever is below it.
	chooser pathBrowser

	bannerClicks []widget.Clickable
}

// New builds the frame around a model. The theme is created by main so the
// window, the DPI and the shaper are configured in exactly one place.
func New(win *app.Window, th *material.Theme, m *Model) *UI {
	u := &UI{win: win, th: th, m: m, icons: newIconCache()}
	u.types.search.SingleLine = true
	u.apps.search.SingleLine = true
	u.entry = newEntryDialog()
	// The colours are put in place here rather than left to the first frame, so
	// a theme that is dark from the settings file is dark in the very first
	// thing the window ever paints.
	u.syncTheme()
	return u
}

// OnEvent installs the frame's observer of the raw event stream, called once per
// event before the frame reacts to it. The frame pumps events and draws; what the
// desktop does with a window id is none of its business, so the command that
// owns the process decides that. Set it before Loop.
func (u *UI) OnEvent(f func(event.Event)) { u.onEvent = f }

// propagate gives every widget the set of decisions it will draw with: the
// colours, and the rhythm. Called when the frame's scheme changes, never per
// widget or per box.
//
// The palette goes to every widget, because every widget paints. The rhythm
// goes to the three that SPEND one (the two tabs' rows and lists, and the icon
// cache's cap); the dialogs carry no density field yet precisely because no
// line in them reads one — adding the field before the site is the first step
// of the drift this refactor exists to remove. density.go names the remaining
// literals and the decision each one still needs.
func (u *UI) propagate(p pal, d density) {
	u.pal, u.dens = p, d
	u.icons.pal, u.icons.dens = p, d
	u.types.pal, u.types.dens = p, d
	u.apps.pal, u.apps.dens = p, d
	u.prev.pal = p
	u.entry.pal = p
	u.chooser.pal = p
	u.rem.pal = p
}

// style is the frame's answer for this frame: the palette the model named
// (with its patch on) and the rhythm it asked for. Split out of syncTheme so
// the question can be asked without a material theme to paint into.
func (u *UI) style() (pal, density) { return u.m.palette(), u.m.Density() }

// syncTheme is the one place that asks what the window wears — the palette the
// model named and the rhythm it asked for — and the only writer of the
// theme's colours.
func (u *UI) syncTheme() {
	p, d := u.style()
	if p == u.pal && d.name == u.dens.name {
		return
	}
	u.propagate(p, d)
	u.th.Palette = material.Palette{
		Bg:         p.bg,
		Fg:         p.fg,
		ContrastBg: p.contrastBg,
		ContrastFg: p.contrastFg,
	}
}

// zoomedMetric is the whole text-zoom trick: every number in this program is a
// unit.Dp or a unit.Sp converted through gtx.Metric, so multiplying the metric
// scales the glyphs AND the boxes they live in, exactly like a browser zoom and
// without one layout file needing to know a zoom exists.
func zoomedMetric(m unit.Metric, k float64) unit.Metric {
	f := float32(k)
	if k == 1 {
		return m
	}
	return unit.Metric{PxPerDp: m.PxPerDp * f, PxPerSp: m.PxPerSp * f}
}

// Loop runs the window. The event shape is the v0.10 one (F33): there is no
// InitEvent and no event-range; a Window is created lazily by its first
// Event call and the loop ends at DestroyEvent.
func (u *UI) Loop() error {
	for {
		e := u.win.Event()
		if u.onEvent != nil {
			u.onEvent(e)
		}
		switch e := e.(type) {
		case app.ViewEvent:
			// The GPU view exists; nothing to build because Gio renders the
			// ops we hand to e.Frame. One repaint gets the first frame out.
			u.win.Invalidate()
		case app.FrameEvent:
			// Drain first: an async load that landed while the window was
			// idle must be in THIS frame, not the next one.
			u.m.Drain()
			gtx := app.NewContext(&u.ops, e)
			// Shortcuts before anything is drawn, and before the Metric is
			// computed: the frame a Ctrl+= arrives in is the frame that shows
			// the new size.
			handleShortcuts(gtx, u.m)
			u.syncTheme()
			gtx.Metric = zoomedMetric(e.Metric, u.m.Zoom())
			u.Layout(gtx)
			e.Frame(gtx.Ops)
		case app.DestroyEvent:
			u.m.Close()
			return e.Err
		}
	}
}

// Layout draws one frame.
func (u *UI) Layout(gtx layout.Context) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: u.th.Palette.Bg}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	bg := macro.Stop()

	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			// The fill goes in BEFORE the body: ops paint in the order they are
			// added, so the previous `defer bg.Add(gtx.Ops)` emitted the page
			// background on top of the whole window and the UI was invisible.
			bg.Add(gtx.Ops)
			return u.body(gtx)
		}),
		layout.Expanded(u.dialog),
		// Second overlay: the path chooser sits above the dialog that asked for
		// a path, and its scrim is what swallows the clicks behind it.
		layout.Expanded(u.fileChooser),
	)
}

// fileChooser is the second overlay layer: the path chooser, drawn over the
// dialog that opened it. The widget decides whether there is anything to draw,
// so that it also gets the frame where the chooser closed and can forget the
// file that was highlighted in it.
func (u *UI) fileChooser(gtx layout.Context) layout.Dimensions {
	return u.chooser.Layout(gtx, u.th, u.m)
}

// body is the non-overlaid window: header, banners, tab, status.
func (u *UI) body(gtx layout.Context) layout.Dimensions {
	for i, t := range []Tab{TabTypes, TabApps} {
		if u.tabs[i].Clicked(gtx) {
			u.m.SetTab(t)
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(u.header),
		layout.Rigid(u.banners),
		layout.Flexed(1, u.tabBody),
		layout.Rigid(u.statusBar),
	)
}

// header is the title and the two tab buttons. The Applications tab is a
// live button that shows a placeholder body: phase 7 replaces the body, not
// the plumbing (Model.Tab/SetTab and this loop already know about it).
func (u *UI) header(gtx layout.Context) layout.Dimensions {
	return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(material.H6(u.th, "Default Applications").Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						layout.Rigid(u.tabButton(TabTypes, 0)),
						layout.Rigid(u.tabButton(TabApps, 1)),
					)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.E.Layout(gtx, u.writeTargetLabel)
			}),
		)
	})
}

func (u *UI) tabButton(t Tab, i int) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		b := material.Button(u.th, &u.tabs[i], t.String())
		b.TextSize = unit.Sp(12)
		b.Inset = layout.UniformInset(unit.Dp(8))
		b.CornerRadius = unit.Dp(4)
		if u.m.Tab() != t {
			b.Background = u.pal.stillTab()
			b.Color = u.pal.faded(0.15) // readable as "inactive", not as "disabled"
		}
		if i == 1 {
			return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, b.Layout)
		}
		return b.Layout(gtx)
	}
}

// writeTargetLabel prints the file every plan points at, in the header, so
// the answer to "where does this go?" is always on screen.
func (u *UI) writeTargetLabel(gtx layout.Context) layout.Dimensions {
	txt := u.m.WriteTarget()
	if txt == "" {
		txt = "no user registry"
	}
	l := material.Caption(u.th, txt)
	l.TextSize = unit.Sp(9)
	l.Color = u.pal.faded(0.45)
	return l.Layout(gtx)
}

// banners is the non-fatal note area: shadow file, stale cache, missing
// shared-mime-info, still-loading. The text is the model's, verbatim.
//
// The area is capped: notes are advice, and a wall of advice that pushes the
// list off the screen helps nobody. What is not shown is counted.
func (u *UI) banners(gtx layout.Context) layout.Dimensions {
	bs := u.m.Banners()
	if len(bs) == 0 {
		return layout.Dimensions{}
	}
	shown := bs
	if len(shown) > maxBanners {
		shown = shown[:maxBanners]
	}
	ws := make([]layout.Widget, 0, len(shown)+1)
	for i, b := range shown {
		i, b := i, b
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			col := u.pal.faded(0.4)
			if b.Kind == BannerWarn {
				col = u.pal.warn
			}
			return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						l := material.Body2(u.th, b.Text)
						l.TextSize = unit.Sp(10)
						l.Color = col
						l.WrapPolicy = text.WrapWords
						return l.Layout(gtx)
					}),
					layout.Rigid(u.bannerAction(i, b)),
				)
			})
		})
	}
	if extra := len(bs) - len(shown); extra > 0 {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			l := material.Caption(u.th, fmt.Sprintf("+%d more note(s)", extra))
			l.TextSize = unit.Sp(9)
			l.Color = u.pal.faded(0.55)
			return layout.UniformInset(unit.Dp(4)).Layout(gtx, l.Layout)
		})
	}
	bg := u.pal.warnStrip()
	return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := flexAll(gtx, layout.Vertical, ws)
		call := macro.Stop()
		paintRect(gtx, dims.Size, bg)
		call.Add(gtx.Ops)
		return dims
	})
}

// dialog is the one overlay: whichever modal the model says is open. The entry
// card owns its own preview, so the wizard wins over the plain plan preview, and
// register and edit are the SAME card: one entryDialog, two use-cases.
func (u *UI) dialog(gtx layout.Context) layout.Dimensions {
	switch u.m.DialogOpen() {
	case DialogPreview:
		return u.prev.Layout(gtx, u.th, u.m)
	case DialogWizard:
		return u.entry.Layout(gtx, u.th, u.m, u.icons)
	case DialogEdit:
		if u.m.RemovalData() != nil {
			return u.rem.Layout(gtx, u.th, u.m)
		}
		return u.entry.Layout(gtx, u.th, u.m, u.icons)
	}
	return layout.Dimensions{}
}

// bannerAction is the verb on a note — F19's [Rebuild desktop database],
// painted from Banner.Action's Label() and dispatched by its ActionKind: the
// SAME handler the Applications tab's button calls, because both name
// ActionRebuild, not because two strings happen to agree. The click areas are
// indexed by banner position so two notes with actions never share a widget.
func (u *UI) bannerAction(i int, b Banner) layout.Widget {
	if b.Action == "" {
		return layout.Spacer{}.Layout
	}
	for len(u.bannerClicks) <= i {
		u.bannerClicks = append(u.bannerClicks, widget.Clickable{})
	}
	c := &u.bannerClicks[i]
	return func(gtx layout.Context) layout.Dimensions {
		clicked := c.Clicked(gtx)
		btn := material.Button(u.th, c, b.Action.Label())
		btn.TextSize = unit.Sp(10)
		btn.Inset = layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}
		btn.CornerRadius = unit.Dp(4)
		dims := btn.Layout(gtx)
		if clicked {
			_ = u.m.BannerAction(b.Action)
		}
		return dims
	}
}

// tabBody is the one place that knows which tab draws what.
func (u *UI) tabBody(gtx layout.Context) layout.Dimensions {
	if u.m.Tab() == TabApps {
		return u.apps.Layout(gtx, u.th, u.m, u.icons)
	}
	return u.types.Layout(gtx, u.th, u.m, u.icons)
}

// statusBar is the bottom line. After Apply it quotes the receipt, which is
// the whole point of the Receipt type (F20, F21, F22).
func (u *UI) statusBar(gtx layout.Context) layout.Dimensions {
	st := u.m.Status()
	if st.Text == "" {
		return layout.Dimensions{}
	}
	col := u.pal.faded(0.35)
	switch st.Kind {
	case StatusOK:
		col = u.pal.ok
	case StatusWarn:
		col = u.pal.warn
	case StatusError:
		col = u.pal.err
	}
	return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		l := material.Body2(u.th, st.Text)
		l.TextSize = unit.Sp(11)
		l.Color = col
		return l.Layout(gtx)
	})
}

// ------------------------------------------------------------- paint bits ---

// maxBanners is how many notes the banner area prints before it starts
// counting instead of listing.
const maxBanners = 4

// paintRect fills a rectangle at the current clip origin. Callers record
// their content first, fill, then replay the recorded calls on top.
func paintRect(gtx layout.Context, size image.Point, c color.NRGBA) {
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// flexAll lays out a vertical or horizontal stack of plain widgets. It exists
// because layout.Flex takes FlexChildren and every list in this file is a
// slice of widgets.
func flexAll(gtx layout.Context, axis layout.Axis, ws []layout.Widget) layout.Dimensions {
	cs := make([]layout.FlexChild, 0, len(ws))
	for _, w := range ws {
		w := w
		cs = append(cs, layout.Rigid(w))
	}
	return layout.Flex{Axis: axis}.Layout(gtx, cs...)
}
