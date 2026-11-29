package ui

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"zen-def/internal/mimeapps"
)

// preview is the confirmation surface: the plan's own text verbatim, the
// warnings the plan carries, the plain-English sentence, the two opt-in
// checkboxes, and Confirm/Cancel.
//
// It renders what mimeapps decided and nothing else. The one sentence it
// composes itself is the heading; the diff lines are Plan.Preview() byte for
// byte, so what the user confirms is what the writer checks.
type preview struct {
	confirm   widget.Clickable
	cancel    widget.Clickable
	addAssoc  widget.Bool
	shadow    widget.Bool
	patchExec widget.Bool // D9: add the URL field code to the local entry
	scroll    widget.List
	// pal is the frame's colour set; wheel spends the wheel multiplier.
	pal   pal
	wheel scroller
	seen  bool
}

// Layout draws the scrim and the card. Called only while the model reports
// DialogPreview, so a nil plan is not this file's problem.
func (p *preview) Layout(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	if !p.seen {
		p.scroll.Axis = layout.Vertical
		p.seen = true
	}
	size := gtx.Constraints.Max
	st := clip.Rect{Max: size}.Push(gtx.Ops)
	paint.ColorOp{Color: p.pal.scrim}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()

	// Keep the checkbox widgets in step with the model, which owns the choice.
	p.addAssoc.Value = m.AddAssocOn()
	p.shadow.Value = m.AlsoShadowOn()
	p.patchExec.Value = m.PatchExecOn()

	if p.confirm.Clicked(gtx) {
		// Inline, on purpose: one small file rewrite, and the window is meant
		// to block for it (§5.5). The status line is built from the Receipt.
		_ = m.Apply()
		return layout.Dimensions{}
	}
	if p.cancel.Clicked(gtx) {
		m.CancelPlan()
		return layout.Dimensions{}
	}

	maxW := gtx.Dp(unit.Dp(620))
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return card(gtx, th, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(size.X, maxW)
			return p.content(gtx, th, m)
		})
	})
}

// content is the scrollable body of the card.
func (p *preview) content(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	pl := m.Plan()

	ws := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return material.H6(th, "Confirm this change").Layout(gtx)
		},
		func(gtx layout.Context) layout.Dimensions {
			l := material.Body1(th, m.PreviewSentence())
			l.TextSize = unit.Sp(12)
			return l.Layout(gtx)
		},
		func(gtx layout.Context) layout.Dimensions {
			return monoBlock(gtx, th, p.pal, pl.Preview())
		},
	}
	if len(pl.Warnings) > 0 {
		ws = append(ws, section(th, "Before you confirm"))
		for _, w := range pl.Warnings {
			w := w
			ws = append(ws, func(gtx layout.Context) layout.Dimensions {
				return warningRow(gtx, th, p.pal, w)
			})
		}
	}
	ws = append(ws, section(th, "Options"))
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		c := material.CheckBox(th, &p.addAssoc, "Also list the app in [Added Associations] (what a desktop does itself)")
		c.TextSize = unit.Sp(11)
		dims := c.Layout(gtx)
		// Layout consumed the click; the model owns the choice, so a
		// difference after Layout is a user change.
		if p.addAssoc.Value != m.AddAssocOn() {
			m.SetAddAssoc(p.addAssoc.Value)
		}
		// The height of the row is the CHECKBOX's, not zero: reporting an
		// empty size stacked the buttons on top of this line.
		return dims
	})
	if sh := m.ShadowOption(); sh != "" {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			c := material.CheckBox(th, &p.shadow, "Also write this line to "+sh+" (it beats mimeapps.list for both consumers)")
			c.TextSize = unit.Sp(11)
			dims := c.Layout(gtx)
			if p.shadow.Value != m.AlsoShadowOn() {
				m.SetAlsoShadow(p.shadow.Value)
			}
			return dims
		})
	}
	if lbl := m.PatchOffered(); lbl != "" {
		// D9's fix, drawn where the warning promised it (review MED 5: the
		// sentence named a checkbox that was never rendered, so the whole
		// "patch the local copy" write was unreachable).
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			c := material.CheckBox(th, &p.patchExec, lbl)
			c.TextSize = unit.Sp(11)
			dims := c.Layout(gtx)
			if p.patchExec.Value != m.PatchExecOn() {
				m.SetPatchExec(p.patchExec.Value)
			}
			return dims
		})
	}
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return p.buttons(gtx, th, m)
	})

	return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lst := material.List(th, &p.scroll)
		return p.wheel.scroll(gtx, &p.scroll.List, len(ws), m.ScrollSpeed(), func(gtx layout.Context) layout.Dimensions {
			return lst.LayoutWidgets(gtx, ws...)
		})
	})
}

// buttons: Cancel on the left, Confirm on the right, and the number of files
// the writer is about to touch printed on the button itself.
func (p *preview) buttons(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	n := len(m.Plan().Writes)
	return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				b := material.Button(th, &p.cancel, "Cancel")
				b.TextSize = unit.Sp(12)
				b.Inset = layout.UniformInset(unit.Dp(10))
				b.Background = mix(th.Palette.Bg, th.Palette.Fg, 0.12)
				// The palette's ContrastFg is white, which on a washed-out grey
				// plate is an invisible label: a button the user cannot read is
				// a button they cannot trust.
				b.Color = th.Palette.Fg
				return b.Layout(gtx)
			}),
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				txt := fmt.Sprintf("Confirm — write %d file(s)", n)
				if n == 1 {
					txt = "Confirm — write 1 file"
				}
				if n == 0 {
					txt = "Confirm — nothing to write"
				}
				b := material.Button(th, &p.confirm, txt)
				b.TextSize = unit.Sp(12)
				b.Inset = layout.UniformInset(unit.Dp(10))
				return b.Layout(gtx)
			}),
		)
	})
}

// warningRow prints one plan warning verbatim, plus the checkbox hint when
// the plan says this tool could fix it.
func warningRow(gtx layout.Context, th *material.Theme, p pal, w mimeapps.Warning) layout.Dimensions {
	txt := w.Msg
	if w.Fixable {
		txt += " — an option above can fix this"
	}
	l := material.Body2(th, strings.TrimSpace(txt))
	l.TextSize = unit.Sp(11)
	l.Color = p.warn
	return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, l.Layout)
}

// monoBlock is the verbatim preview text on a plate, so it reads as the file
// and not as prose.
func monoBlock(gtx layout.Context, th *material.Theme, p pal, text string) layout.Dimensions {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	ws := make([]layout.Widget, 0, len(lines))
	for _, ln := range lines {
		ln := ln
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			l := material.Body2(th, ln)
			l.TextSize = unit.Sp(11)
			if strings.HasPrefix(ln, "  ") {
				l.Color = mix(th.Palette.Fg, p.ok, 0.25)
			}
			return l.Layout(gtx)
		})
	}
	bg := mix(th.Palette.Bg, th.Palette.Fg, 0.05)
	return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := flexAll(gtx, layout.Vertical, ws)
		call := macro.Stop()
		paintRect(gtx, dims.Size, bg)
		call.Add(gtx.Ops)
		return dims
	})
}

func section(th *material.Theme, s string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		l := material.H6(th, s)
		l.TextSize = unit.Sp(12)
		return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, l.Layout)
	}
}

// card is the dialog plate: a rounded panel with a border and a shadow-ish
// background, sized by its content.
func card(gtx layout.Context, th *material.Theme, w layout.Widget) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(unit.Dp(12)).Layout(gtx, w)
	call := macro.Stop()

	r := clip.RRect{
		Rect: image.Rectangle{Max: dims.Size},
		NW:   gtx.Dp(unit.Dp(6)), NE: gtx.Dp(unit.Dp(6)),
		SW: gtx.Dp(unit.Dp(6)), SE: gtx.Dp(unit.Dp(6)),
	}
	st := r.Push(gtx.Ops)
	paint.ColorOp{Color: opaque(th.Palette.Bg)}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
	call.Add(gtx.Ops)
	return dims
}

func opaque(c color.NRGBA) color.NRGBA { c.A = 0xff; return c }
