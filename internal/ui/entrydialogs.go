package ui

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"zen-def/internal/mime"
)

// The cards of the Applications tab: the ONE entry dialog (register a portable
// program, or edit an installed entry — see entryform.go for why they are one)
// and the removal confirmation.
//
// Like the rest of the Layout files these draw values the model decided: the
// entry dialog draws `Model.EntryRows()` in order and owns nothing but the
// plumbing that keeps a Gio editor and a model field in step without stealing
// the caret (syncField) and the widget that keeps a control alive between
// frames (the maps below).

// syncField keeps an editor showing a model value while still letting the user
// type: it re-seeds only when the MODEL moved, and pushes every keystroke back.
func syncField(gtx layout.Context, th *material.Theme, ed *widget.Editor, shown *string, value, hint string, onInput func(string)) layout.Dimensions {
	if *shown != value {
		ed.SetText(value)
		*shown = value
	}
	for {
		ev, ok := ed.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent, widget.SubmitEvent:
			if ed.Text() == *shown {
				// The editor reports a change for our own SetText too. Taking
				// that for a keystroke would mark the field "typed" and let the
				// model overwrite the value it had just supplied (the id
				// suggestion losing its collision note was exactly this).
				continue
			}
			*shown = ed.Text()
			if onInput != nil {
				onInput(ed.Text())
			}
		}
	}
	e := material.Editor(th, ed, hint)
	e.TextSize = unit.Sp(12)
	return e.Layout(gtx)
}

// syncCheck keeps a checkbox on a model bool.
func syncCheck(gtx layout.Context, th *material.Theme, b *widget.Bool, label string, value bool, onToggle func(bool)) layout.Dimensions {
	b.Value = value
	dims := material.CheckBox(th, b, label).Layout(gtx)
	if b.Value != value {
		if onToggle != nil {
			onToggle(b.Value)
		}
	}
	return dims
}

// ---------------------------------------------------------------- entry dialog ---

// formText is one text row's widget and the value it was last seeded from.
type formText struct {
	ed    widget.Editor
	shown string
}

// entryDialog is the card both entry use-cases draw. The controls are keyed by
// the form row's ID, so a field that appears in one dialog and not the other
// (the program row, the three booleans) needs no rule here: the model said the
// row exists, so the widget is made.
type entryDialog struct {
	texts  map[string]*formText
	checks map[string]*widget.Bool
	browse map[string]*widget.Clickable

	cancel widget.Clickable
	apply  widget.Clickable

	iconClicks []widget.Clickable
	scroll     widget.List
	wheel      scroller
	// pal is the frame's colour set, handed over once per theme change.
	pal pal
}

func newEntryDialog() *entryDialog {
	return &entryDialog{
		texts:  map[string]*formText{},
		checks: map[string]*widget.Bool{},
		browse: map[string]*widget.Clickable{},
	}
}

func (d *entryDialog) text(id string) *formText {
	t, ok := d.texts[id]
	if !ok {
		t = &formText{}
		d.texts[id] = t
	}
	return t
}

func (d *entryDialog) check(id string) *widget.Bool {
	b, ok := d.checks[id]
	if !ok {
		b = &widget.Bool{}
		d.checks[id] = b
	}
	return b
}

func (d *entryDialog) browseButton(id string) *widget.Clickable {
	c, ok := d.browse[id]
	if !ok {
		c = &widget.Clickable{}
		d.browse[id] = c
	}
	return c
}

// drawnKinds is every formKind the entry card knows how to draw, which is the
// same list as the switch in content(). A kind the model emits and the card
// ignores would vanish from the screen without an error anywhere to read, so
// the two lists are checked against each other by TestEveryFormRowHasADrawing.
var drawnKinds = map[formKind]bool{
	rowSection: true,
	rowText:    true,
	rowStatic:  true,
	rowCheck:   true,
	rowNote:    true,
	rowIcons:   true,
	rowPreview: true,
}

// Layout draws the entry card over the scrim.
func (d *entryDialog) Layout(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache) layout.Dimensions {
	if !m.EntryOpen() {
		return layout.Dimensions{}
	}
	dialogScrim(gtx, d.pal)
	rows := m.EntryRows()
	// The buttons are polled BEFORE the body is laid out: they were drawn in
	// the previous frame, which is the area Clicked matches against (F33).
	if d.cancel.Clicked(gtx) {
		m.EntryCancel()
		return layout.Dimensions{}
	}
	if d.apply.Clicked(gtx) {
		_ = m.EntryApply()
		return layout.Dimensions{}
	}
	for _, r := range rows {
		if r.Browse == "" {
			continue
		}
		if c := d.browseButton(r.ID); c.Clicked(gtx) {
			m.BrowseOpen(r.Browse)
		}
	}

	maxW := gtx.Dp(unit.Dp(760))
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return card(gtx, th, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, maxW)
			return d.content(gtx, th, m, icons, rows)
		})
	})
}

func (d *entryDialog) content(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache, rows []formRow) layout.Dimensions {
	var ws []layout.Widget
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, material.H6(th, m.EntryTitle()).Layout)
	})
	if intro := m.EntryIntro(); intro != "" {
		ws = append(ws, noteW(th, d.pal.faded(0.25), intro))
	}
	for _, r := range rows {
		r := r
		switch r.Kind {
		case rowSection:
			ws = append(ws, section(th, r.Label))
		case rowNote:
			ws = append(ws, noteW(th, d.tone(r.Tone), r.Value))
		case rowPreview:
			ws = append(ws, func(gtx layout.Context) layout.Dimensions {
				return monoBlock(gtx, th, d.pal, r.Value)
			})
		case rowStatic:
			ws = append(ws, func(gtx layout.Context) layout.Dimensions {
				return d.fieldRow(gtx, th, r.Label, func(gtx layout.Context) layout.Dimensions {
					l := material.Body2(th, r.Value)
					l.TextSize = unit.Sp(11)
					l.WrapPolicy = text.WrapWords
					l.Color = d.pal.faded(0.2)
					return layout.UniformInset(unit.Dp(4)).Layout(gtx, l.Layout)
				})
			})
		case rowText:
			t := d.text(r.ID)
			ws = append(ws, func(gtx layout.Context) layout.Dimensions {
				return d.fieldRow(gtx, th, r.Label, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return framed(th, func(gtx layout.Context) layout.Dimensions {
								return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return syncField(gtx, th, &t.ed, &t.shown, r.Value, r.Hint, r.Set)
								})
							})(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if r.Browse == "" {
								return layout.Dimensions{}
							}
							return layout.Inset{Left: unit.Dp(6)}.Layout(gtx,
								smallButton(th, d.browseButton(r.ID), "Browse…"))
						}),
					)
				})
			})
		case rowCheck:
			b := d.check(r.ID)
			ws = append(ws, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					// One persistent widget per id: a fresh widget.Bool per frame
					// loses the press, so the release never arrives (MED 7).
					return syncCheck(gtx, th, b, r.Label, r.On, r.Toggle)
				})
			})
		case rowIcons:
			ws = append(ws, d.iconRows(gtx, th, icons, r)...)
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			// The body grows with its content and stops at 420dp; past that it
			// scrolls, so the footer below is always on screen and the card can
			// hold a whole entry form without pushing the button off the window.
			gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(unit.Dp(420)))
			// The rows fill the card, so the scrollbar sticks to its right edge
			// instead of to the end of the widest line: a material List sizes
			// itself to its children and anchors the bar at THAT width.
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			d.scroll.Axis = layout.Vertical
			lst := material.List(th, &d.scroll)
			return d.wheel.scroll(gtx, &d.scroll.List, len(ws), m.ScrollSpeed(), func(gtx layout.Context) layout.Dimensions {
				return lst.LayoutWidgets(gtx, ws...)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			dims := d.buttons(gtx, th, m)
			call := macro.Stop()
			paintRect(gtx, dims.Size, d.pal.planBlock())
			call.Add(gtx.Ops)
			return dims
		}),
	)
}

// fieldRow is one labelled line: a caption of fixed width, then the control.
func (d *entryDialog) fieldRow(gtx layout.Context, th *material.Theme, label string, w layout.Widget) layout.Dimensions {
	return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(fixedWidth(gtx.Dp(unit.Dp(100)), captionW(th, label))),
			layout.Flexed(1, w),
		)
	})
}

// iconRows are the guessed-icon candidates (F13): the program's own directory
// first, the theme name last, each one clickable and the current choice marked.
// The click names the INDEX, so a row that lost its index cannot silently pick a
// different candidate.
func (d *entryDialog) iconRows(gtx layout.Context, th *material.Theme, icons *iconCache, r formRow) []layout.Widget {
	if r.Pick == nil {
		return nil // a candidate list nothing can choose from is not drawn
	}
	var ws []layout.Widget
	for i, cand := range r.Options {
		i, cand := i, cand
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			for len(d.iconClicks) <= i {
				d.iconClicks = append(d.iconClicks, widget.Clickable{})
			}
			c := &d.iconClicks[i]
			clicked := c.Clicked(gtx)
			dims := c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return d.iconRow(gtx, th, icons, cand, r.Value == cand)
			})
			if clicked {
				r.Pick(i)
			}
			return dims
		})
	}
	return ws
}

func (d *entryDialog) iconRow(gtx layout.Context, th *material.Theme, icons *iconCache, path string, sel bool) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(unit.Dp(3)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				mark := "○"
				if sel {
					mark = "●"
				}
				return layout.UniformInset(unit.Dp(4)).Layout(gtx, material.Body1(th, mark).Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				px := gtx.Dp(unit.Dp(32))
				if o, ok := icons.image(path); ok {
					return imageBox(gtx, o, px)
				}
				return iconPlaceholder(gtx, d.pal, px)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				l := material.Caption(th, path)
				l.TextSize = unit.Sp(10)
				l.WrapPolicy = text.WrapWords
				return layout.Inset{Left: unit.Dp(8)}.Layout(gtx, l.Layout)
			}),
		)
	})
	call := macro.Stop()
	if sel {
		paintRect(gtx, dims.Size, d.pal.iconPlate())
	}
	call.Add(gtx.Ops)
	return dims
}

// buttons is the card's footer: Cancel on the left, the plan's own verb on the
// right, greyed while the form cannot be written. A button that would write
// nothing is painted, not hidden — it is how the dialog says "keep typing".
func (d *entryDialog) buttons(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	blocked := m.EntryBlocked()
	return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				b := material.Button(th, &d.cancel, "Cancel")
				b.TextSize = unit.Sp(12)
				b.Inset = layout.UniformInset(unit.Dp(10))
				b.Background = d.pal.fieldPlate()
				b.Color = th.Palette.Fg
				return b.Layout(gtx)
			}),
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				b := material.Button(th, &d.apply, m.EntryConfirm())
				b.TextSize = unit.Sp(12)
				b.Inset = layout.UniformInset(unit.Dp(10))
				if blocked != "" {
					b.Background = d.pal.deadButton()
					b.Color = d.pal.faded(0.6)
				}
				return b.Layout(gtx)
			}),
		)
	})
}

// tone is the note's colour, which is the only thing the model's tone decision
// costs the paint code.
func (d *entryDialog) tone(t formTone) color.NRGBA {
	switch t {
	case toneOK:
		return d.pal.ok
	case toneWarn:
		return d.pal.warn
	case toneErr:
		return d.pal.err
	case toneFaint:
		return d.pal.faded(0.45)
	}
	return d.pal.faded(0.3)
}

// -------------------------------------------------------------- remove dialog ---

type removeDialog struct {
	unset  widget.Bool
	yes    widget.Clickable
	no     widget.Clickable
	scroll widget.List
	wheel  scroller
	pal    pal
}

// Layout draws the removal confirmation, including the dangling defaults.
func (r *removeDialog) Layout(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	rm := m.RemovalData()
	if rm == nil {
		return layout.Dimensions{}
	}
	dialogScrim(gtx, r.pal)
	if r.no.Clicked(gtx) {
		m.RemovalCancel()
		return layout.Dimensions{}
	}
	if r.yes.Clicked(gtx) {
		_ = m.RemovalApply()
		return layout.Dimensions{}
	}
	if m.RemovalData().UnsetDangling { // keep the checkbox on the model's value
		r.unset.Value = m.UnsetDanglingOn()
	}
	maxW := gtx.Dp(unit.Dp(640))
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return card(gtx, th, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, maxW)
			var ws []layout.Widget
			ws = append(ws, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(4)).Layout(gtx,
					material.H6(th, "Remove "+rm.ID).Layout)
			})
			ws = append(ws, noteW(th, r.pal.faded(0.25), "Only the entry in YOUR applications directory is deleted; the system entry with the same id, if any, stays and becomes visible again."))
			if len(rm.Dangling) > 0 {
				ws = append(ws, noteW(th, r.pal.warn, "These [Default Applications] lines name the entry being removed: "+strings.Join(typeNames(rm.Dangling), ", ")))
				ws = append(ws, func(gtx layout.Context) layout.Dimensions {
					return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						dims := syncCheck(gtx, th, &r.unset, "Unset those defaults in the same plan (otherwise they dangle and GLib silently opens something else, F20)",
							m.UnsetDanglingOn(), func(on bool) { m.SetUnsetDangling(on) })
						return dims
					})
				})
			}
			if rm.PlanText != "" {
				ws = append(ws, func(gtx layout.Context) layout.Dimensions { return monoBlock(gtx, th, r.pal, rm.PlanText) })
			}
			if rm.Err != "" {
				ws = append(ws, noteW(th, r.pal.err, rm.Err))
			}
			ws = append(ws, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							b := material.Button(th, &r.no, "Cancel")
							b.TextSize = unit.Sp(12)
							b.Inset = layout.UniformInset(unit.Dp(10))
							b.Background = r.pal.fieldPlate()
							b.Color = th.Palette.Fg
							return b.Layout(gtx)
						}),
						layout.Flexed(1, layout.Spacer{}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							// A failed plan is nil, not empty (BuildRemovePlan returns early
							// when the registry cannot be read); dereferencing it here panicked
							// the frame instead of showing the error (review MED 4).
							n := 0
							if rm.Plan != nil {
								n = len(rm.Plan.Writes)
							}
							label := "Remove"
							if rm.Plan != nil {
								label = "Remove — write " + itoa(n) + " file(s)"
							}
							b := material.Button(th, &r.yes, label)
							b.TextSize = unit.Sp(12)
							b.Inset = layout.UniformInset(unit.Dp(10))
							if rm.Err != "" || rm.Plan == nil {
								b.Background = r.pal.fieldPlate()
								b.Color = mix(th.Palette.Fg, th.Palette.Bg, 0.5)
							}
							return b.Layout(gtx)
						}),
					)
				})
			})
			r.scroll.Axis = layout.Vertical
			lst := material.List(th, &r.scroll)
			return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return r.wheel.scroll(gtx, &r.scroll.List, len(ws), m.ScrollSpeed(), func(gtx layout.Context) layout.Dimensions {
					return lst.LayoutWidgets(gtx, ws...)
				})
			})
		})
	})
}

// ------------------------------------------------------------- shared bits ---

func dialogScrim(gtx layout.Context, p pal) {
	st := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	paint.ColorOp{Color: p.scrim}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
}

func captionW(th *material.Theme, s string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		l := material.Caption(th, s)
		l.TextSize = unit.Sp(10)
		l.Color = mix(th.Palette.Fg, th.Palette.Bg, 0.4)
		return l.Layout(gtx)
	}
}

// noteW is one coloured line of explanation, as a widget.
func noteW(th *material.Theme, c color.NRGBA, s string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		l := material.Body2(th, s)
		l.TextSize = unit.Sp(10)
		l.Color = c
		l.WrapPolicy = text.WrapWords
		return layout.UniformInset(unit.Dp(3)).Layout(gtx, l.Layout)
	}
}

func typeNames(ts []mime.Type) []string { return toStrings(ts) }

// iconPlaceholder is the square drawn when a candidate has no readable raster.
func iconPlaceholder(gtx layout.Context, p pal, px int) layout.Dimensions {
	box := image.Pt(px, px)
	paintRect(gtx, box, p.plate)
	return layout.Dimensions{Size: box}
}
