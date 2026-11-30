package ui

import (
	"strconv"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// appsTab is the Applications tab (§5.5): every installed app with its origin,
// its type count, its Exec target and the badge set that says whether a
// consumer would actually offer it.
//
// WIDGET STATE ONLY — the rows, the badges, the enable rules and every plan
// are decided in model.go / appmodel.go.
type appsTab struct {
	search widget.Editor
	list   widget.List
	detail widget.List
	// pal is the frame's colour set; the two scrollers spend the configured
	// wheel multiplier on the two lists.
	pal          pal
	dens         density
	listScroll   scroller
	detailScroll scroller

	rowClicks []widget.Clickable

	register widget.Clickable
	edit     widget.Clickable
	remove   widget.Clickable
	reveal   widget.Clickable
	rebuild  widget.Clickable
	refresh  widget.Clickable
}

// handleEvents reads the buttons before anything is drawn (F33: a Clickable
// must have been laid out in a previous frame for Clicked to fire, and the
// buttons below are laid out every frame from the tab's own Layout).
func (a *appsTab) handleEvents(gtx layout.Context, m *Model) {
	for {
		ev, ok := a.search.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent, widget.SubmitEvent:
			m.SetAppQuery(a.search.Text())
		}
	}
	if a.refresh.Clicked(gtx) {
		m.Refresh()
	}
	if a.reveal.Clicked(gtx) {
		m.RevealPath()
	}
	if a.rebuild.Clicked(gtx) {
		_ = m.BannerAction(ActionRebuild)
	}
	if a.register.Clicked(gtx) {
		m.BeginWizard()
	}
	if a.edit.Clicked(gtx) && m.CanEditApp() {
		if d := m.AppDetailData(); d != nil {
			_ = m.BeginEdit(d.ID)
		}
	}
	if a.remove.Clicked(gtx) && m.CanRemoveApp() {
		if d := m.AppDetailData(); d != nil {
			_ = m.BeginRemove(d.ID)
		}
	}
}

// clickRow registers the row's click area and applies it — the same order
// types.go uses: poll Clicked, then Layout, then act (F33).
func (a *appsTab) clickRow(i int, gtx layout.Context, m *Model, w layout.Widget) layout.Dimensions {
	for len(a.rowClicks) <= i {
		a.rowClicks = append(a.rowClicks, widget.Clickable{})
	}
	c := &a.rowClicks[i]
	clicked := c.Clicked(gtx)
	dims := c.Layout(gtx, w)
	if clicked {
		m.SelectApp(i)
	}
	return dims
}

// Layout draws the tab.
func (a *appsTab) Layout(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache) layout.Dimensions {
	a.handleEvents(gtx, m)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.bar(gtx, th, m) }),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return a.listCol(gtx, th, m, icons) }),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return a.detailCol(gtx, th, m, icons) }),
			)
		}),
	)
}

// bar is the search field and the five buttons. Their enable rule is the
// model's; the greyed paint is the only thing decided here.
func (a *appsTab) bar(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	_, stale := m.CacheStaleNow()
	return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return framed(th, func(gtx layout.Context) layout.Dimensions {
					ed := material.Editor(th, &a.search, "name, id, or the program's file name")
					ed.TextSize = unit.Sp(12)
					return layout.UniformInset(unit.Dp(4)).Layout(gtx, ed.Layout)
				})(gtx)
			}),
			layout.Rigid(a.button(th, &a.register, "Register portable app…", true)),
			layout.Rigid(a.button(th, &a.edit, "Edit entry…", m.CanEditApp())),
			layout.Rigid(a.button(th, &a.remove, "Remove local entry…", m.CanRemoveApp())),
			layout.Rigid(a.button(th, &a.reveal, "Reveal path", m.AppDetailData() != nil)),
			layout.Rigid(a.button(th, &a.rebuild, "Rebuild desktop database…", stale)),
			layout.Rigid(a.button(th, &a.refresh, "Refresh", true)),
		)
	})
}

// button is one caption button with the disabled look applied. A greyed button
// still tells the user why in the detail pane, so it is painted, not hidden:
// a control that vanishes reads as "the tool cannot do that at all".
func (a *appsTab) button(th *material.Theme, c *widget.Clickable, label string, enabled bool) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		b := material.Button(th, c, label)
		b.TextSize = unit.Sp(11)
		b.Inset = layout.UniformInset(unit.Dp(8))
		b.CornerRadius = unit.Dp(4)
		if !enabled {
			b.Background = a.pal.deadButton()
			b.Color = a.pal.faded(0.6)
		}
		return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, b.Layout)
	}
}

// listCol is the virtualised app list. The column width is fixed in pixels for
// the reason types.go documents: a Gio List grows to its widest child.
func (a *appsTab) listCol(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache) layout.Dimensions {
	rows := m.AppRows()
	a.list.Axis = layout.Vertical
	inset := gtx.Dp(unit.Dp(8))
	wide := shareWidth(a.dens, gtx.Constraints.Max.X-2*inset, gtx.Dp(unit.Dp(a.dens.listMinDp)))
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = wide
		gtx.Constraints.Max.X = wide
		lst := material.List(th, &a.list)
		return a.listScroll.scroll(gtx, &a.list.List, len(rows), m.ScrollSpeed(), func(gtx layout.Context) layout.Dimensions {
			return lst.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return a.clickRow(i, gtx, m, func(gtx layout.Context) layout.Dimensions {
					return a.row(gtx, th, m, icons, rows[i], i == m.AppSel())
				})
			})
		})
	})
}

// row is icon · Name · id · badges, and the Exec target under it.
func (a *appsTab) row(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache, r AppRow, sel bool) layout.Dimensions {
	return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := a.pal.bg
		if sel {
			bg = a.pal.selRow()
		}
		macro := op.Record(gtx.Ops)
		dims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return icons.icon(gtx, th, m, r.ID, gtx.Dp(unit.Dp(a.dens.iconRowPx)))
				})
			}),
			layout.Flexed(1.2, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							l := material.Body1(th, r.Name)
							l.TextSize = unit.Sp(a.dens.rowFontSp)
							return l.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							l := material.Caption(th, r.ID+"  ·  "+r.Origin+"  ·  "+pluralTypes(r.Types))
							l.TextSize = unit.Sp(9)
							l.Color = a.pal.faded(0.4)
							return l.Layout(gtx)
						}),
					)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				sub := r.Exec
				if len(r.Badges) > 0 {
					sub = strings.Join(r.Badges, " · ") + "\n" + r.Exec
				}
				l := material.Caption(th, sub)
				l.TextSize = unit.Sp(9)
				l.Alignment = text.End
				if r.Dead {
					l.Color = a.pal.warn
				} else {
					l.Color = a.pal.faded(0.4)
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

func pluralTypes(n int) string {
	if n == 1 {
		return "1 type"
	}
	return itoa(n) + " types"
}

// detailCol is the right pane: the whole entry, the actions that apply, and
// the revealed path.
func (a *appsTab) detailCol(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache) layout.Dimensions {
	d := m.AppDetailData()
	if d == nil {
		return layout.Center.Layout(gtx, material.H6(th, "no application selected").Layout)
	}
	var ws []layout.Widget
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(2)).Layout(gtx, material.H5(th, d.Name+"  ·  "+d.ID).Layout)
	})
	if d.Comment != "" {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(2)).Layout(gtx, material.Body2(th, d.Comment).Layout)
		})
	}
	for _, line := range []struct{ k, v string }{
		{"origin", d.Origin + " entry"},
		{"file", d.Source},
		{"Exec", d.Exec},
		{"exec state", d.State},
		{"Icon", orDash(d.Icon)},
		{"Categories", orDash(d.Categories)},
		{"declares", orDash(strings.Join(d.Mimes, " · "))},
	} {
		k, v := line.k, line.v
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(1), Bottom: unit.Dp(1), Left: unit.Dp(2), Right: unit.Dp(2)}.Layout(gtx,
				func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						layout.Rigid(fixedWidth(gtx.Dp(unit.Dp(90)), func(gtx layout.Context) layout.Dimensions {
							l := material.Caption(th, k)
							l.TextSize = unit.Sp(10)
							l.Color = a.pal.faded(0.5)
							return l.Layout(gtx)
						})),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							l := material.Body2(th, v)
							l.TextSize = unit.Sp(11)
							l.WrapPolicy = text.WrapWords
							return l.Layout(gtx)
						}),
					)
				})
		})
	}
	if len(d.Badges) > 0 {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			l := material.Body2(th, "Badges: "+strings.Join(d.Badges, " · "))
			l.TextSize = unit.Sp(11)
			l.Color = a.pal.warn
			return layout.UniformInset(unit.Dp(2)).Layout(gtx, l.Layout)
		})
	}
	if d.Reveal != "" {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			l := material.Body1(th, "Revealed: "+d.Reveal)
			l.TextSize = unit.Sp(11)
			l.Color = a.pal.ok
			return layout.UniformInset(unit.Dp(4)).Layout(gtx, l.Layout)
		})
	}
	if len(d.Problems) > 0 {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			l := material.Caption(th, "Parse problems: "+strings.Join(d.Problems, " · "))
			l.TextSize = unit.Sp(9)
			l.Color = a.pal.warn
			return layout.UniformInset(unit.Dp(2)).Layout(gtx, l.Layout)
		})
	}
	for _, note := range d.Actions {
		note := note
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			l := material.Caption(th, "· "+note)
			l.TextSize = unit.Sp(10)
			l.Color = a.pal.faded(0.35)
			return layout.UniformInset(unit.Dp(2)).Layout(gtx, l.Layout)
		})
	}
	return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(8), Right: unit.Dp(16)}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			a.detail.Axis = layout.Vertical
			lst := material.List(th, &a.detail)
			return a.detailScroll.scroll(gtx, &a.detail.List, len(ws), m.ScrollSpeed(), func(gtx layout.Context) layout.Dimensions {
				return lst.LayoutWidgets(gtx, ws...)
			})
		})
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func itoa(n int) string { return strconv.Itoa(n) }
