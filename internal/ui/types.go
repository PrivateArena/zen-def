package ui

import (
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// typesTab is the Types tab: the search field, the list of types, and the
// detail pane with the candidate apps and the two buttons.
//
// It holds WIDGET STATE ONLY. The query, the rows, the selection, the
// candidate order, every badge — all of that is decided in model.go; this
// file turns those values into boxes and reports clicks back as method calls.
// There is no `if` about MIME or registry semantics here, by design.
type typesTab struct {
	search  widget.Editor
	list    widget.List
	details widget.List

	rowClicks  []widget.Clickable
	candClicks []widget.Clickable

	assign  widget.Clickable
	unset   widget.Clickable
	refresh widget.Clickable
}

const (
	iconRow     = 20 // dp, the row icon
	iconDetail  = 24 // dp, the candidate icon
	rowFontSize = 11
	nickCol     = 110 // dp, the nickname column

	// listShare is the percentage of the tab the type list gets, and listMin
	// the narrowest it may be squeezed to. The width is decided here rather
	// than by the rows because a Gio List returns the WIDEST child it laid
	// out: an over-long row would otherwise push the detail pane out of the
	// window entirely (see typeList).
	listShare = 42
	listMin   = 260 // dp
)

// shareWidth is listShare percent of px, never below the minimum and never
// above what is there.
func shareWidth(px, minpx int) int {
	w := px * listShare / 100
	if w < minpx && px > minpx {
		w = minpx
	}
	if w > px {
		w = px
	}
	return w
}

// fixedWidth lays out w in a column of exactly px pixels: the list rows need
// the nickname to line up, which a Flex cannot promise.
func fixedWidth(px int, w layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = px
		gtx.Constraints.Max.X = px
		return w(gtx)
	}
}

// handleEvents reads the widgets that can change the model before anything
// is laid out, so a keystroke and a click land in the same frame.
func (t *typesTab) handleEvents(gtx layout.Context, m *Model) {
	for {
		ev, ok := t.search.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			m.SetQuery(t.search.Text())
		case widget.SubmitEvent:
			m.SetQuery(t.search.Text())
		}
	}
	if t.assign.Clicked(gtx) {
		m.BuildPlan()
	}
	if t.unset.Clicked(gtx) {
		m.UnsetPlan()
	}
	if t.refresh.Clicked(gtx) {
		m.Refresh()
	}
}

// clickRow lays out row i, registers the row as its own click area, and
// applies the click. The table is indexed by row index, so a query change that
// shortens the list just leaves the tail unused.
//
// The area is the point: a widget.Clickable has no geometry until a clip is
// pushed around the content it should cover, so polling one BEFORE the row was
// laid out — as the first pass did — left every row dead to the mouse and the
// Types tab unusable.
func (t *typesTab) clickRow(i int, gtx layout.Context, m *Model, w layout.Widget) layout.Dimensions {
	t.growClicks(&t.rowClicks, i)
	c := &t.rowClicks[i]
	// Poll first, then register: Clickable.Layout claims the area for the NEXT
	// frame, and the click that belongs to this frame was matched against the
	// area of the last one. This is the order material.Button implies when an
	// app polls Clicked before laying the button out.
	clicked := c.Clicked(gtx)
	dims := c.Layout(gtx, w)
	if clicked {
		m.Select(i)
	}
	return dims
}

// clickCandidate is clickRow for the detail pane's radio list.
func (t *typesTab) clickCandidate(i int, gtx layout.Context, m *Model, w layout.Widget) layout.Dimensions {
	t.growClicks(&t.candClicks, i)
	c := &t.candClicks[i]
	clicked := c.Clicked(gtx)
	dims := c.Layout(gtx, w)
	if clicked {
		m.PickCandidate(i)
	}
	return dims
}

// growClicks keeps a click table at least i+1 entries long.
func (t *typesTab) growClicks(cs *[]widget.Clickable, i int) {
	for len(*cs) <= i {
		*cs = append(*cs, widget.Clickable{})
	}
}

// Layout draws the whole tab.
func (t *typesTab) Layout(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache) layout.Dimensions {
	t.handleEvents(gtx, m)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.searchBar(gtx, th, m)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return t.typeList(gtx, th, m, icons)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return t.detailPane(gtx, th, m, icons)
				}),
			)
		}),
	)
}

// searchBar is the filter field plus the refresh button. A query that starts
// with "/" or "~" is a path; the model says so in the detail pane.
func (t *typesTab) searchBar(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	// The editor is the source of truth for the query text: the model never
	// rewrites it, so a mid-word click can never move the caret.
	return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				ed := material.Editor(th, &t.search, "extension, type, description, app — or the path of a file")
				ed.TextSize = unit.Sp(12)
				return layout.UniformInset(unit.Dp(4)).Layout(gtx, ed.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				b := material.Button(th, &t.refresh, "Refresh")
				b.Inset = layout.UniformInset(unit.Dp(8))
				b.TextSize = unit.Sp(11)
				return b.Layout(gtx)
			}),
		)
	})
}

// typeList is the virtualised list of type rows.
//
// Its column width is FIXED here, in pixels, and every row is laid out inside
// it: layout.List returns the widest child it saw, so a row whose text was
// longer than the column used to grow the list until the detail pane had no
// room left and vanished from the window.
func (t *typesTab) typeList(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache) layout.Dimensions {
	rows := m.Rows()
	t.list.Axis = layout.Vertical
	inset := gtx.Dp(unit.Dp(8))
	wide := shareWidth(gtx.Constraints.Max.X-2*inset, gtx.Dp(unit.Dp(listMin)))
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = wide
		gtx.Constraints.Max.X = wide
		lst := material.List(th, &t.list)
		return lst.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return t.clickRow(i, gtx, m, func(gtx layout.Context) layout.Dimensions {
				return t.row(gtx, th, m, icons, rows[i], i == m.Sel())
			})
		})
	})
}

// row is one line of the list: icon · nickname · full type · default · badge.
// The text of the last two columns is produced by the model. Both text columns
// are Flexed, so long values wrap inside the column instead of widening it.
func (t *typesTab) row(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache, r Row, sel bool) layout.Dimensions {
	pad := layout.UniformInset(unit.Dp(4))
	return pad.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := th.Palette.Bg
		if sel {
			bg = mix(bg, th.Palette.ContrastBg, 0.12)
		}
		macro := op.Record(gtx.Ops)
		dims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return icons.icon(gtx, th, m, t.iconOf(r), gtx.Dp(unit.Dp(iconRow)))
				})
			}),
			layout.Rigid(fixedWidth(gtx.Dp(unit.Dp(nickCol)), material.Body2(th, r.Nickname).Layout)),
			layout.Flexed(1.1, func(gtx layout.Context) layout.Dimensions {
				l := material.Body1(th, r.Display)
				l.TextSize = unit.Sp(rowFontSize)
				l.Color = fade(th.Palette.Fg, 0.55)
				return layout.UniformInset(unit.Dp(4)).Layout(gtx, l.Layout)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				l := material.Body1(th, r.Default)
				l.TextSize = unit.Sp(rowFontSize)
				l.Alignment = text.End
				if r.Explicit == "" {
					l.Color = fade(th.Palette.Fg, 0.45)
				}
				return layout.UniformInset(unit.Dp(4)).Layout(gtx, l.Layout)
			}),
		)
		call := macro.Stop()
		paintRect(gtx, dims.Size, bg)
		call.Add(gtx.Ops)
		return dims
	})
}

// iconOf is which app's icon a row wears: the explicit default, or the
// implicit one, so a row is never an empty square for a reason the user
// cannot read. The decision itself lives in the model's Row.
func (t *typesTab) iconOf(r Row) string {
	if r.Explicit != "" && !strings.Contains(r.Explicit, ";") && !strings.Contains(r.Explicit, " ") {
		return r.Explicit
	}
	return r.Implicit
}

// detailPane is the right-hand column: what the type is, what opens it, and
// the list of everything that could.
func (t *typesTab) detailPane(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache) layout.Dimensions {
	d := m.DetailData()
	if d == nil {
		return layout.Center.Layout(gtx, material.H6(th, "no type selected").Layout)
	}
	var ws []layout.Widget
	ws = append(ws,
		func(gtx layout.Context) layout.Dimensions { return headBlock(gtx, th, d) },
		func(gtx layout.Context) layout.Dimensions { return defaultBlock(gtx, th, d) },
	)
	if len(d.Added) > 0 {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions { return addedBlock(gtx, th, d) })
	}
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return material.H6(th, "Open with").Layout(gtx)
	})
	for i := range d.Candidates {
		i := i
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			return t.clickCandidate(i, gtx, m, func(gtx layout.Context) layout.Dimensions {
				return t.candidate(gtx, th, m, icons, d.Candidates[i])
			})
		})
	}
	ws = append(ws,
		func(gtx layout.Context) layout.Dimensions { return buttonBar(gtx, th, t, m) },
		func(gtx layout.Context) layout.Dimensions { return footerBlock(gtx, th, d) },
	)

	// The right inset keeps the last pixels of every line clear of the list's
	// scrollbar, which Gio draws on top of the content.
	return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(8), Right: unit.Dp(16)}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			t.details.Axis = layout.Vertical
			lst := material.List(th, &t.details)
			return lst.LayoutWidgets(gtx, ws...)
		})
}

// headBlock: the type, its label, its description, its extensions, and how
// a typed path was detected.
func headBlock(gtx layout.Context, th *material.Theme, d *Detail) layout.Dimensions {
	return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		f := layout.Flex{Axis: layout.Vertical}
		children := []layout.FlexChild{
			layout.Rigid(material.H5(th, d.Nickname+"  ·  "+d.Display).Layout),
		}
		if d.Description != "" {
			children = append(children, layout.Rigid(material.Body2(th, d.Description).Layout))
		}
		if d.Found != "" {
			children = append(children, layout.Rigid(material.Body2(th, "Detected from: "+d.Found).Layout))
		}
		if len(d.Extensions) > 0 {
			children = append(children, layout.Rigid(material.Caption(th, "extensions: "+strings.Join(d.Extensions, " ")).Layout))
		}
		return f.Layout(gtx, children...)
	})
}

// defaultBlock is the provenance line. When nothing is set it says exactly
// that, plus what a consumer would guess (F21) — never as a ticked choice.
func defaultBlock(gtx layout.Context, th *material.Theme, d *Detail) layout.Dimensions {
	txt := d.Header
	col := th.Palette.Fg
	if d.Explicit == "" {
		col = fade(col, 0.4)
	}
	return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		l := material.Body1(th, txt)
		l.Color = col
		l.WrapPolicy = text.WrapGraphemes // a MIME type has no spaces to break on
		return l.Layout(gtx)
	})
}

// addedBlock prints the [Added Associations] chips, which are the Open With
// menu's contents and are shown here so the user can see what a DE added.
func addedBlock(gtx layout.Context, th *material.Theme, d *Detail) layout.Dimensions {
	return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		l := material.Caption(th, "Added Associations: "+strings.Join(d.Added, " · "))
		return l.Layout(gtx)
	})
}

// candidate is one app row in the radio list: tick mark, icon, name, id,
// badges, and the .desktop path under it (xdgctl's FILE column).
func (t *typesTab) candidate(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache, c Candidate) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(unit.Dp(3)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				mark := "○"
				if c.Picked {
					mark = "●"
				}
				l := material.Body1(th, mark)
				l.TextSize = unit.Sp(14)
				return layout.UniformInset(unit.Dp(4)).Layout(gtx, l.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return icons.icon(gtx, th, m, c.ID, gtx.Dp(unit.Dp(iconDetail)))
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					name := c.Name
					if c.Declares {
						name += "  " + badge("claims this type", th)
					}
					nl := material.Body1(th, name)
					nl.TextSize = unit.Sp(12)
					var sub string
					if len(c.Badges) > 0 {
						sub += strings.Join(c.Badges, " · ")
					}
					if sub != "" {
						sub += "\n"
					}
					sub += c.Source
					sl := material.Caption(th, sub)
					sl.TextSize = unit.Sp(9)
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(nl.Layout),
						layout.Rigid(sl.Layout),
					)
				})
			}),
		)
	})
	call := macro.Stop()
	if c.Picked {
		paintRect(gtx, dims.Size, mix(th.Palette.Bg, th.Palette.ContrastBg, 0.10))
	}
	call.Add(gtx.Ops)
	return dims
}

// badge is a small parenthesised marker. It is a string, not a widget, because
// the model already produced the words; the styling is the only thing here.
func badge(s string, th *material.Theme) string { return "(" + s + ")" }

// buttonBar: the two actions. Their enable rule is the model's (CanAssign,
// CanUnset), never a condition in this file.
func buttonBar(gtx layout.Context, th *material.Theme, t *typesTab, m *Model) layout.Dimensions {
	return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				b := material.Button(th, &t.assign, "Set default…")
				b.TextSize = unit.Sp(12)
				b.Inset = layout.UniformInset(unit.Dp(10))
				if !m.CanAssign() {
					b.Background = fade(th.Palette.ContrastBg, 0.35)
				}
				return b.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				b := material.Button(th, &t.unset, "Unset")
				b.TextSize = unit.Sp(12)
				b.Inset = layout.UniformInset(unit.Dp(10))
				if !m.CanUnset() {
					b.Background = fade(th.Palette.ContrastBg, 0.35)
				}
				return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, b.Layout)
			}),
		)
	})
}

// footerBlock is the "which file will be written" line (plan §5.5).
func footerBlock(gtx layout.Context, th *material.Theme, d *Detail) layout.Dimensions {
	return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		l := material.Caption(th, d.Footer)
		l.TextSize = unit.Sp(10)
		return l.Layout(gtx)
	})
}
