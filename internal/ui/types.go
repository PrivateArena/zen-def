package ui

import (
	"image"
	"image/color"
	"strconv"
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
	// pal is the frame's colour set; listScroll and detailsScroll spend the
	// configured wheel multiplier on the two lists.
	pal           pal
	dens          density
	listScroll    scroller
	detailsScroll scroller

	rowClicks  []widget.Clickable
	candClicks []widget.Clickable

	assign  widget.Clickable
	unset   widget.Clickable
	refresh widget.Clickable
	clear   widget.Clickable

	roleClicks map[roleKey]*widget.Clickable
	// stripSig and stripWidths cache the measure pass of the Common-tasks panel:
	// a second shaping of every button label, worth doing only when the text of a
	// button or the zoom changed. A repaint of an unchanged panel — the frame that
	// an animation or a hover causes — must not re-shape twelve labels.
	stripSig    string
	stripWidths []int
}

// roleKey keys the strip's click areas by ROLE, which is what the settings file
// can re-order and extend; an index would hand a click to the wrong button the
// moment a row moved.
type roleKey struct{ r mime.Role }

// The row icon, the candidate icon, the row font, the nickname column and
// the list's share/minimum width are density values (density.go): the names
// live once, `ui_density` picks the preset, and layout.go's propagate hands the
// chosen numbers to this tab — no site reads a package-level default.

// shareWidth is the list's share percent of px, never below the minimum and
// never above what is there. The rhythm is an argument, not a global: it is the
// frame's propagate that decides the numbers (density.go).
func shareWidth(d density, px, minpx int) int {
	w := px * d.listSharePct / 100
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
	if t.clear.Clicked(gtx) {
		m.ClearRole()
	}
	for _, e := range m.Roles() {
		c := t.roleClick(e.Role)
		if c.Clicked(gtx) {
			m.ChooseRole(e.Role)
		}
	}
}

// roleStrip is the Common-tasks panel at the very top of the tab (§5.5): one
// button per row of the Model's role table, each of which turns the assign into
// a one-preview bundle. The buttons FLOW: the table is twelve rows deep and
// grows with the settings file, so a single horizontal line would either scroll
// or be clipped, and a button you cannot see is a task nobody sets.
func (t *typesTab) roleStrip(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	roles := m.Roles()
	if len(roles) == 0 {
		return layout.Dimensions{}
	}
	// Two lists of the same buttons: the plain chip, measured once so the panel
	// knows where a row ends, and the clickable one that gets painted. The
	// measurement never runs a Clickable, because laying a widget out is also how
	// Gio reads its events, and a measured click would be a click nobody made.
	visual := make([]layout.Widget, 0, len(roles))
	for _, r := range roles {
		r := r
		visual = append(visual, func(gtx layout.Context) layout.Dimensions {
			return t.roleChip(gtx, th, r, r.Active)
		})
	}
	widths := t.stripWidths
	if sig := stripSignature(roles, gtx.Metric, t.dens); sig != t.stripSig || len(widths) != len(roles) {
		widths = measureWidths(gtx, visual)
		t.stripSig, t.stripWidths = sig, widths
	}
	var chips []layout.Widget
	for i, r := range roles {
		i, r := i, r
		// No click is read here: handleEvents already polled this frame's events
		// before anything was laid out, so reading again would race for the press.
		chips = append(chips, func(gtx layout.Context) layout.Dimensions {
			return t.roleClick(r.Role).Layout(gtx, visual[i])
		})
	}
	caption := func(gtx layout.Context) layout.Dimensions {
		l := material.Caption(th, "Common tasks")
		l.TextSize = unit.Sp(9)
		l.Color = t.pal.faded(0.5)
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, l.Layout)
	}
	return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		rows := flowRows(widths, gtx.Constraints.Max.X)
		cs := []layout.FlexChild{layout.Rigid(caption)}
		for _, row := range rows {
			row := row
			cs = append(cs, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				ws := make([]layout.Widget, 0, len(row))
				for _, i := range row {
					ws = append(ws, chips[i])
				}
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, flexChildren(ws)...)
			}))
		}
		macro := op.Record(gtx.Ops)
		dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx, cs...)
		call := macro.Stop()
		paintRect(gtx, dims.Size, mix(th.Palette.Bg, th.Palette.Fg, 0.04))
		call.Add(gtx.Ops)
		return dims
	})
}

// flexChildren turns widgets into rigid Flex children.
func flexChildren(ws []layout.Widget) []layout.FlexChild {
	cs := make([]layout.FlexChild, 0, len(ws))
	for _, w := range ws {
		cs = append(cs, layout.Rigid(w))
	}
	return cs
}

// roleChip is one button of the strip: the role, and the app that already
// covers all of its types, so "who is my browser right now?" is answered
// before anything is clicked.
func (t *typesTab) roleChip(gtx layout.Context, th *material.Theme, r RoleEntry, active bool) layout.Dimensions {
	border := mix(th.Palette.Fg, th.Palette.Bg, 0.78)
	bg := t.pal.quietChip()
	if active {
		bg = t.pal.roleChipActive()
		border = th.Palette.ContrastBg
	}
	inset := unit.Dp(t.dens.chipInsetDp)
	return layout.Inset{Top: inset, Bottom: inset, Left: inset, Right: inset}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			dims := layout.UniformInset(unit.Dp(t.dens.chipPadDp)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				sub := r.Current
				switch {
				case sub != "":
					sub = m0(sub)
				case active:
					sub = "click to clear"
				case r.Partial:
					sub = "mixed"
				default:
					sub = "not set"
				}
				return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Body1(th, r.Label)
						l.TextSize = unit.Sp(11)
						l.Color = th.Palette.Fg
						return l.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Caption(th, sub)
						l.TextSize = unit.Sp(9)
						l.Color = t.pal.faded(0.35)
						return l.Layout(gtx)
					}),
				)
			})
			call := macro.Stop()
			fillRounded(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(unit.Dp(t.dens.chipRingDp)), border)
			pad := gtx.Dp(unit.Dp(1))
			fillRounded(gtx, image.Rectangle{
				Min: image.Pt(pad, pad), Max: image.Pt(dims.Size.X-pad, dims.Size.Y-pad)}, gtx.Dp(unit.Dp(t.dens.chipCornerDp)), bg)
			call.Add(gtx.Ops)
			return dims
		})
}

// stripSignature names the state the measured widths belong to: the buttons,
// their text (the label and the caption the sub line prints, both decided in
// rolesList), the two device ratios that turn a font size into pixels, and the
// rhythm the chip is inset and rounded with.
//
// The density is in the key because gtx.Metric does NOT carry it: `ui_density`
// changes a chip's box (chipInsetDp, chipPadDp, chipCornerDp) while every
// pixels-per-dp ratio stays where the window manager put it. A signature that
// hashed only the Metric would keep comfortable widths for a compact panel,
// and flowRows would then pack a row of chips that no longer fit — the failure
// mode is invisible, so the input is named here and pinned by a test.
func stripSignature(roles []RoleEntry, met unit.Metric, d density) string {
	var b strings.Builder
	b.WriteString(strconv.FormatFloat(float64(met.PxPerDp), 'g', -1, 32))
	b.WriteByte('/')
	b.WriteString(strconv.FormatFloat(float64(met.PxPerSp), 'g', -1, 32))
	b.WriteString("/" + d.name)
	b.WriteByte(':')
	b.WriteString(strconv.Itoa(d.chipInsetDp))
	b.WriteByte(',')
	b.WriteString(strconv.Itoa(d.chipPadDp))
	b.WriteByte(',')
	b.WriteString(strconv.Itoa(d.chipCornerDp))
	for _, r := range roles {
		b.WriteByte(';')
		b.WriteString(r.Label)
		b.WriteByte(0)
		b.WriteString(r.Caption)
		b.WriteString(itoa(len(r.Types)))
	}
	return b.String()
}

// measureWidths lays every widget out once at unlimited width into a throwaway
// Ops and returns the natural widths. Gio has no Measure, so the layout is run
// and its paint discarded; that is only legal for a widget made of text in a
// box, with no click area and no state of its own — which is why the strip
// measures its chips before it wraps them in a Clickable (see roleStrip).
func measureWidths(gtx layout.Context, ws []layout.Widget) []int {
	out := make([]int, len(ws))
	for i, w := range ws {
		sub := gtx
		sub.Ops = new(op.Ops)
		// Width unbounded so nothing wraps while being measured; the height of
		// the chip is its own business.
		sub.Constraints.Max.X = 1 << 20
		sub.Constraints.Min = image.Point{}
		out[i] = w(sub).Size.X
	}
	return out
}

// m0 lives in appmodel.go with the Caption it feeds: every printed string is
// decided in the model, and the strip only paints it.

// roleClick returns (creating on demand) the click area of one role button.
func (t *typesTab) roleClick(r mime.Role) *widget.Clickable {
	if t.roleClicks == nil {
		t.roleClicks = map[roleKey]*widget.Clickable{}
	}
	k := roleKey{r}
	c, ok := t.roleClicks[k]
	if !ok {
		c = &widget.Clickable{}
		t.roleClicks[k] = c
	}
	return c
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
			return t.roleStrip(gtx, th, m)
		}),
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
				return framed(th, func(gtx layout.Context) layout.Dimensions {
					return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						ed := material.Editor(th, &t.search, "extension, type, description, app — or the path of a file")
						ed.TextSize = unit.Sp(12)
						return ed.Layout(gtx)
					})
				})(gtx)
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
	wide := shareWidth(t.dens, gtx.Constraints.Max.X-2*inset, gtx.Dp(unit.Dp(t.dens.listMinDp)))
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = wide
		gtx.Constraints.Max.X = wide
		lst := material.List(th, &t.list)
		return t.listScroll.scroll(gtx, &t.list.List, len(rows), m.ScrollSpeed(), func(gtx layout.Context) layout.Dimensions {
			return lst.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				return t.clickRow(i, gtx, m, func(gtx layout.Context) layout.Dimensions {
					return t.row(gtx, th, m, icons, rows[i], i == m.Sel())
				})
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
		bg := t.pal.surface()
		if sel {
			bg = t.pal.selRow()
		}
		macro := op.Record(gtx.Ops)
		dims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return icons.icon(gtx, th, m, t.iconOf(r), gtx.Dp(unit.Dp(t.dens.iconRowPx)))
				})
			}),
			layout.Rigid(fixedWidth(gtx.Dp(unit.Dp(t.dens.nickColDp)), material.Body2(th, r.Nickname).Layout)),
			layout.Flexed(1.1, func(gtx layout.Context) layout.Dimensions {
				l := material.Body1(th, r.Display)
				l.TextSize = unit.Sp(t.dens.rowFontSp)
				l.Color = t.pal.faded(0.55)
				return layout.UniformInset(unit.Dp(4)).Layout(gtx, l.Layout)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				l := material.Body1(th, r.Default)
				l.TextSize = unit.Sp(t.dens.rowFontSp)
				l.Alignment = text.End
				if r.Explicit == "" {
					l.Color = t.pal.faded(0.45)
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
	if r.Explicit != "" {
		// A multi-value default ("a.desktop; b.desktop") wears the FIRST id's
		// icon: the list is the answer, and its head is what a consumer tries
		// first. Phase 6 passed the whole string to the icon resolver, which
		// knew no such id and drew a "?".
		return firstID(r.Explicit)
	}
	return r.Implicit
}

// firstID is the head of a displayed ";-list" default.
func firstID(v string) string {
	if i := strings.IndexAny(v, "; "); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	return v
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
	// The buttons are NOT in the scroll list any more: with 200 candidates the
	// action the user came for was below the end of the pane (phase 6's
	// report). They are a footer of the column, always visible.
	body := func(gtx layout.Context) layout.Dimensions {
		t.details.Axis = layout.Vertical
		lst := material.List(th, &t.details)
		return t.detailsScroll.scroll(gtx, &t.details.List, len(ws), m.ScrollSpeed(), func(gtx layout.Context) layout.Dimensions {
			return lst.LayoutWidgets(gtx, ws...)
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			// The right inset keeps the last pixels of every line clear of the
			// list's scrollbar, which Gio draws on top of the content.
			return layout.Inset{Top: unit.Dp(8), Left: unit.Dp(8), Right: unit.Dp(16)}.Layout(gtx, body)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			dims := layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return buttonBar(gtx, th, t, m) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return footerBlock(gtx, th, d) }),
				)
			})
			call := macro.Stop()
			paintRect(gtx, dims.Size, t.pal.planBlock())
			call.Add(gtx.Ops)
			return dims
		}),
	)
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
		col = mix(col, th.Palette.Bg, 0.4)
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
				return icons.icon(gtx, th, m, c.ID, gtx.Dp(unit.Dp(t.dens.iconDetailPx)))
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
		paintRect(gtx, dims.Size, t.pal.iconPlate())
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
	if m.roleActive() {
		// The strip is on: say what the one button really does.
	}
	return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				b := material.Button(th, &t.assign, m.AssignLabel())
				b.TextSize = unit.Sp(12)
				b.Inset = layout.UniformInset(unit.Dp(10))
				if !m.CanAssign() {
					b.Background = t.pal.deadAccent()
				}
				return b.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				b := material.Button(th, &t.unset, "Unset")
				b.TextSize = unit.Sp(12)
				b.Inset = layout.UniformInset(unit.Dp(10))
				if !m.CanUnset() {
					b.Background = t.pal.deadAccent()
				}
				return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, b.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !m.roleActive() {
					return layout.Dimensions{}
				}
				b := material.Button(th, &t.clear, "Clear role")
				b.TextSize = unit.Sp(11)
				b.Inset = layout.UniformInset(unit.Dp(8))
				b.Background = t.pal.fieldPlate()
				b.Color = th.Palette.Fg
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

// framed draws a visible box around a field: a rounded border plate behind the
// content. An unframed Gio editor is a line of text floating on the page
// colour, and people do not notice it is a field (phase 6's live-run note).
func framed(th *material.Theme, w layout.Widget) layout.Widget {
	border := mix(th.Palette.Fg, th.Palette.Bg, 0.72)
	plate := mix(th.Palette.Bg, th.Palette.Fg, 0.04)
	return func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := w(gtx)
		call := macro.Stop()
		pad := gtx.Dp(unit.Dp(1))
		if dims.Size.X <= pad*2 || dims.Size.Y <= pad*2 {
			call.Add(gtx.Ops)
			return dims
		}
		fillRounded(gtx, image.Rectangle{Max: dims.Size}, gtx.Dp(unit.Dp(5)), border)
		fillRounded(gtx, image.Rectangle{
			Min: image.Pt(pad, pad),
			Max: image.Pt(dims.Size.X-pad, dims.Size.Y-pad),
		}, gtx.Dp(unit.Dp(4)), plate)
		call.Add(gtx.Ops)
		return dims
	}
}

// paintRounded fills a rounded rectangle at the current origin.
func paintRounded(gtx layout.Context, size image.Point, radius int, c color.NRGBA) {
	fillRounded(gtx, image.Rectangle{Max: size}, radius, c)
}

// paintRoundedInset fills a rounded rectangle inset by px on every side.
func paintRoundedInset(gtx layout.Context, size image.Point, radius, px int, c color.NRGBA) {
	r := image.Rectangle{Min: image.Pt(px, px), Max: image.Pt(size.X-px, size.Y-px)}
	fillRounded(gtx, r, radius, c)
}

func fillRounded(gtx layout.Context, r image.Rectangle, radius int, c color.NRGBA) {
	rr := clip.RRect{
		Rect: r,
		NW:   radius, NE: radius, SW: radius, SE: radius,
	}
	st := rr.Push(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
}
