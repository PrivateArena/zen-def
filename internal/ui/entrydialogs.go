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

// The three dialogs the Applications tab opens: the four-step register wizard,
// the structured entry editor (Q2/Q3) and the removal confirmation.
//
// Like the rest of the Layout files these draw values the model decided. The
// only thing here is the plumbing that keeps a Gio editor and a model field in
// step without stealing the caret (syncField).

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

// ---------------------------------------------------------------- the wizard ---

type wizardDialog struct {
	binary    widget.Editor
	binShow   string
	id        widget.Editor
	idShow    string
	name      widget.Editor
	nameShow  string
	icon      widget.Editor
	iconShow  string
	other     widget.Editor
	otherShow string

	browse    widget.Clickable
	back      widget.Clickable
	next      widget.Clickable
	cancel    widget.Clickable
	confirm   widget.Clickable
	patchIcon []widget.Clickable

	addAssoc   widget.Bool
	xfce       widget.Bool
	shadow     widget.Bool
	editExists widget.Bool
	noIcon     widget.Bool // one persistent widget: a per-frame Bool drops the release (MED 7)
	roles      map[mime.Role]*widget.Bool

	scroll  widget.List
	wheel   scroller
	browser pathBrowser
	// pal is the frame's colour set, handed over once per theme change.
	pal pal
}

func newWizardDialog() *wizardDialog {
	return &wizardDialog{roles: map[mime.Role]*widget.Bool{}}
}

// Layout draws the wizard card over the scrim.
func (w *wizardDialog) Layout(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache) layout.Dimensions {
	dz := m.WizardData()
	if dz == nil {
		return layout.Dimensions{}
	}
	dialogScrim(gtx, w.pal)

	// The buttons are polled BEFORE the body is laid out: they were drawn in
	// the previous frame, which is the area Clicked matches against (F33).
	if w.cancel.Clicked(gtx) {
		m.WizardCancel()
		return layout.Dimensions{}
	}
	if w.back.Clicked(gtx) {
		m.WizardBack()
		return layout.Dimensions{}
	}
	if w.next.Clicked(gtx) {
		_ = m.WizardNext()
		return layout.Dimensions{}
	}
	if w.confirm.Clicked(gtx) {
		_ = m.WizardApply()
		return layout.Dimensions{}
	}
	if w.browse.Clicked(gtx) {
		m.BrowseOpen()
	}

	maxW := gtx.Dp(unit.Dp(720))
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return card(gtx, th, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = minInt(gtx.Constraints.Max.X, maxW)
			return w.content(gtx, th, m, icons)
		})
	})
}

func (w *wizardDialog) content(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache) layout.Dimensions {
	dz := m.WizardData()
	var ws []layout.Widget
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx,
			material.H6(th, "Register a portable app — step "+itoa(dz.Step)+" of 4: "+stepTitle(dz.Step)).Layout)
	})
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(2)).Layout(gtx,
			material.Body2(th, stepHint(dz.Step)).Layout)
	})

	switch dz.Step {
	case 1:
		ws = append(ws, w.step1Widgets(gtx, th, m)...)
	case 2:
		ws = append(ws, w.step2(gtx, th, m, icons)...)
	case 3:
		ws = append(ws, w.step3(gtx, th, m)...)
	case 4:
		ws = append(ws, w.step4(gtx, th, m)...)
	}

	// The buttons are a FOOTER of the dialog, not the last line of the scroll
	// list: the preview step is long, and a Confirm the user has to hunt for
	// below the fold is a Confirm they cannot see.
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// The body grows with its content and stops at 340dp; past that it
		// scrolls, so the footer below is always on screen.
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.Y = minInt(gtx.Constraints.Max.Y, gtx.Dp(unit.Dp(340)))
			w.scroll.Axis = layout.Vertical
			lst := material.List(th, &w.scroll)
			return w.wheel.scroll(gtx, &w.scroll.List, len(ws), m.ScrollSpeed(), func(gtx layout.Context) layout.Dimensions {
				return lst.LayoutWidgets(gtx, ws...)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			dims := w.buttons(gtx, th, m)
			call := macro.Stop()
			paintRect(gtx, dims.Size, mix(th.Palette.Bg, th.Palette.Fg, 0.05))
			call.Add(gtx.Ops)
			return dims
		}),
	)
}

func stepTitle(n int) string {
	switch n {
	case 1:
		return "the program"
	case 2:
		return "name and icon"
	case 3:
		return "which types"
	default:
		return "preview"
	}
}

func stepHint(n int) string {
	switch n {
	case 1:
		return "Pick the executable. zen-def only checks that the file exists and has the executable bit — it never runs it."
	case 2:
		return "The name the menu will show, and the icon. The candidates below come from the program's own directory (F13)."
	case 3:
		return "Tick the roles this program should take over. A URL role writes %u into Exec; a file role writes %F."
	default:
		return "Nothing has been written yet. This is exactly what the final button will put on disk."
	}
}

// step1 is the binary field, the Browse button, the id and the collision note.
func (w *wizardDialog) step1Widgets(gtx layout.Context, th *material.Theme, m *Model) []layout.Widget {
	dz := m.WizardData()
	var ws []layout.Widget
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return framed(th, func(gtx layout.Context) layout.Dimensions {
						return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return syncField(gtx, th, &w.binary, &w.binShow, dz.Binary, "/path/to/the/program",
								func(s string) { m.WizardSetBinary(s) })
						})
					})(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, smallButton(th, &w.browse, "Browse…"))
				}),
			)
		})
	})
	if dz.Browsing {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return framed(th, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.Y = gtx.Dp(unit.Dp(220))
					gtx.Constraints.Max.Y = gtx.Dp(unit.Dp(260))
					return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return w.browser.Layout(gtx, th, m)
					})
				})(gtx)
			})
		})
	}
	if msg := dz.BinaryProblem; msg != "" {
		ws = append(ws, noteW(th, w.pal.warn, msg))
	} else if dz.BinaryOK {
		ws = append(ws, noteW(th, w.pal.ok, "ok: an executable file"))
	}
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(fixedWidth(gtx.Dp(unit.Dp(70)), captionW(th, "id"))),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return framed(th, func(gtx layout.Context) layout.Dimensions {
						return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return syncField(gtx, th, &w.id, &w.idShow, dz.ID, "firefox.desktop",
								func(s string) { m.WizardSetID(s) })
						})
					})(gtx)
				}),
			)
		})
	})
	if dz.IDProblem != "" {
		ws = append(ws, noteW(th, w.pal.warn, dz.IDProblem))
	}
	if dz.Collision != "" {
		ws = append(ws, noteW(th, w.pal.warn, dz.Collision))
	}
	if dz.ExistingUser != "" {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				dims := syncCheck(gtx, th, &w.editExists, "Edit the existing entry in place (keeps the keys zen-def did not write)",
					dz.EditExisting, func(on bool) { m.WizardSetEditExisting(on) })
				return dims
			})
		})
	}
	return ws
}

// step2 is the name and the icon chooser.
func (w *wizardDialog) step2(gtx layout.Context, th *material.Theme, m *Model, icons *iconCache) []layout.Widget {
	dz := m.WizardData()
	var ws []layout.Widget
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(fixedWidth(gtx.Dp(unit.Dp(70)), captionW(th, "name"))),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return framed(th, func(gtx layout.Context) layout.Dimensions {
						return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return syncField(gtx, th, &w.name, &w.nameShow, dz.Name, "Firefox (Portable)",
								func(s string) { m.WizardSetName(s) })
						})
					})(gtx)
				}),
			)
		})
	})
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, material.Body2(th, "Icon").Layout)
	})
	for i, cand := range dz.IconGuesses {
		i, cand := i, cand
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			for len(w.patchIcon) <= i {
				w.patchIcon = append(w.patchIcon, widget.Clickable{})
			}
			c := &w.patchIcon[i]
			clicked := c.Clicked(gtx)
			dims := c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return w.iconRow(gtx, th, icons, cand, dz.Icon == cand)
			})
			if clicked {
				m.WizardPickIcon("guess", cand)
				w.iconShow = ""
			}
			return dims
		})
	}
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(fixedWidth(gtx.Dp(unit.Dp(70)), captionW(th, "theme name"))),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return framed(th, func(gtx layout.Context) layout.Dimensions {
						return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return syncField(gtx, th, &w.icon, &w.iconShow, iconField(dz), "a theme icon name",
								func(s string) { m.WizardPickIcon("theme", s) })
						})
					})(gtx)
				}),
			)
		})
	})
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			// One persistent widget: a fresh widget.Bool per frame loses the
			// press, so the release never arrives (MED 7).
			return syncCheck(gtx, th, &w.noIcon, "no icon (a letter badge is drawn instead)", dz.IconMode == "none",
				func(on bool) {
					if on {
						m.WizardPickIcon("none", "")
					} else {
						m.WizardPickIcon("guess", "")
					}
				})
		})
	})
	if dz.IconNote != "" {
		ws = append(ws, noteW(th, w.pal.faded(0.3), dz.IconNote))
	}
	return ws
}

func (w *wizardDialog) iconRow(gtx layout.Context, th *material.Theme, icons *iconCache, path string, sel bool) layout.Dimensions {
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
				return iconPlaceholder(gtx, w.pal, px)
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
		paintRect(gtx, dims.Size, mix(th.Palette.Bg, th.Palette.ContrastBg, 0.10))
	}
	call.Add(gtx.Ops)
	return dims
}

// step3 is the role checkboxes and the free-text types field.
func (w *wizardDialog) step3(gtx layout.Context, th *material.Theme, m *Model) []layout.Widget {
	dz := m.WizardData()
	var ws []layout.Widget
	for _, d := range m.roleTable().Rows() {
		r, bundle := d.Role, append([]mime.Type(nil), d.Types...)
		b := w.roles[r]
		if b == nil {
			b = &widget.Bool{}
			w.roles[r] = b
		}
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			label := m.roleTable().Label(r) + "  —  " + strings.Join(typeNames(bundle), ", ")
			return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return syncCheck(gtx, th, b, label, dz.Roles[r], func(on bool) { m.WizardToggleRole(r, on) })
			})
		})
	}
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(fixedWidth(gtx.Dp(unit.Dp(90)), captionW(th, "other types"))),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return framed(th, func(gtx layout.Context) layout.Dimensions {
						return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return syncField(gtx, th, &w.other, &w.otherShow, dz.OtherTypes, "application/x-foo;text/rfc822-headers",
								func(s string) { m.WizardSetOtherTypes(s) })
						})
					})(gtx)
				}),
			)
		})
	})
	if note := m.WizardTypeNote(); note != "" {
		ws = append(ws, noteW(th, w.pal.faded(0.2), note))
	}
	if list := m.WizardTypes(); len(list) > 0 {
		ws = append(ws, noteW(th, w.pal.ok, "writes MimeType="+strings.Join(typeNames(list), ";")+"; and sets this app as the default for all of them ("+m.FieldCode()+")"))
	}
	return ws
}

// step4 is the preview: the exact bytes, the checkboxes, the warnings.
func (w *wizardDialog) step4(gtx layout.Context, th *material.Theme, m *Model) []layout.Widget {
	dz := m.WizardData()
	var ws []layout.Widget
	if dz.PlanText != "" {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions { return monoBlock(gtx, th, w.pal, dz.PlanText) })
	}
	for _, wn := range dz.planWarnings() {
		wn := wn
		ws = append(ws, func(gtx layout.Context) layout.Dimensions { return warningRow(gtx, th, w.pal, wn) })
	}
	ws = append(ws, func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return syncCheck(gtx, th, &w.addAssoc, "Also list the app in [Added Associations] (what a desktop does itself)",
				dz.AddAssoc, func(on bool) { m.WizardSetAddAssoc(on) })
		})
	})
	if m.XfceAvailable() && dz.XfceRole != "" {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return syncCheck(gtx, th, &w.xfce, "…also set as Xfce "+m.roleTable().Label(dz.XfceRole)+" (helpers.rc + a helper file, F11)",
					dz.XfceHelper, func(on bool) { m.WizardSetXfceHelper(on) })
			})
		})
	}
	if sh := m.ShadowOption(); sh != "" {
		ws = append(ws, func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return syncCheck(gtx, th, &w.shadow, "Also write these lines to "+sh+" (it beats mimeapps.list for both consumers)",
					dz.AlsoShadow, func(on bool) { m.WizardSetAlsoShadow(on) })
			})
		})
	}
	if dz.Err != "" {
		ws = append(ws, noteW(th, w.pal.err, dz.Err))
	}
	return ws
}

// buttons is the wizard's footer: Cancel · Back · Next/Confirm.
func (w *wizardDialog) buttons(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	dz := m.WizardData()
	last := dz.Step == 4
	n := 0
	if dz.Plan != nil {
		n = len(dz.Plan.Writes)
	}
	return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				b := material.Button(th, &w.cancel, "Cancel")
				b.TextSize = unit.Sp(12)
				b.Inset = layout.UniformInset(unit.Dp(10))
				b.Background = mix(th.Palette.Bg, th.Palette.Fg, 0.12)
				b.Color = th.Palette.Fg
				return b.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					b := material.Button(th, &w.back, "Back")
					b.TextSize = unit.Sp(12)
					b.Inset = layout.UniformInset(unit.Dp(10))
					b.Background = mix(th.Palette.Bg, th.Palette.Fg, 0.12)
					b.Color = th.Palette.Fg
					return b.Layout(gtx)
				})
			}),
			layout.Flexed(1, layout.Spacer{}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if last {
					txt := "Register — write " + itoa(n) + " file(s)"
					if n == 1 {
						txt = "Register — write 1 file"
					}
					b := material.Button(th, &w.confirm, txt)
					b.TextSize = unit.Sp(12)
					b.Inset = layout.UniformInset(unit.Dp(10))
					return b.Layout(gtx)
				}
				return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					b := material.Button(th, &w.next, "Next")
					b.TextSize = unit.Sp(12)
					b.Inset = layout.UniformInset(unit.Dp(10))
					return b.Layout(gtx)
				})
			}),
		)
	})
}

// -------------------------------------------------------------- edit / remove ---

type editorDialog struct {
	name      widget.Editor
	nameShow  string
	icon      widget.Editor
	iconShow  string
	exec      widget.Editor
	execShow  string
	types     widget.Editor
	typesShow string
	cats      widget.Editor
	catsShow  string

	terminal  widget.Bool
	nodisplay widget.Bool
	hidden    widget.Bool

	save   widget.Clickable
	cancel widget.Clickable
	scroll widget.List
	wheel  scroller
	pal    pal
}

// editorTextField is one text row of the structured editor. Key names the
// desktop key the row writes — it is the key table's Edited column, so the
// form, the "kept untouched" line and the renderer all speak one vocabulary —
// Field is the id EditorSet takes, Label the caption, Hint the placeholder.
//
// The two lists below ARE the form; TestEditorFormEditsExactlyTheEditedKeys
// fails if they ever disagree with desktop.EditedKeys().
type editorTextField struct{ key, field, label, hint string }

var editorTextFields = []editorTextField{
	{"Name", "name", "Name", "Firefox (Portable)"},
	{"Icon", "icon", "Icon", "theme name or an absolute path"},
	{"Exec", "exec", "Exec", "/path/to/program %u"},
	{"MimeType", "types", "MimeType", "text/html;x-scheme-handler/https;"},
	{"Categories", "categories", "Categories", "Network;WebBrowser;"},
}

// editorBoolField is one checkbox of the same form, same three names.
type editorBoolField struct{ key, field, label string }

var editorBoolFields = []editorBoolField{
	{"Terminal", "terminal", "Terminal"},
	{"NoDisplay", "nodisplay", "NoDisplay"},
	{"Hidden", "hidden", "Hidden"},
}

// Layout draws the structured editor.
func (e *editorDialog) Layout(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	ed := m.EditorData()
	if ed == nil {
		return layout.Dimensions{}
	}
	dialogScrim(gtx, e.pal)
	if e.cancel.Clicked(gtx) {
		m.EditorCancel()
		return layout.Dimensions{}
	}
	if e.save.Clicked(gtx) {
		_ = m.EditorApply()
		return layout.Dimensions{}
	}
	maxW := gtx.Dp(unit.Dp(700))
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return card(gtx, th, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = minInt(gtx.Constraints.Max.X, maxW)
			var ws []layout.Widget
			ws = append(ws, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(4)).Layout(gtx,
					material.H6(th, "Edit entry — "+ed.ID).Layout)
			})
			ws = append(ws, noteW(th, e.pal.faded(0.25), "Writes "+ed.Source+" ("+ed.Kind+"). Every key the form has no field for is carried over verbatim; system directories are never written."))
			if len(ed.Kept) > 0 {
				ws = append(ws, noteW(th, e.pal.faded(0.4), "kept untouched: "+strings.Join(ed.Kept, " ")))
			}
			if ed.Warning != "" {
				ws = append(ws, noteW(th, e.pal.err, ed.Warning))
			}
			texts := []*widget.Editor{&e.name, &e.icon, &e.exec, &e.types, &e.cats}
			shown := []*string{&e.nameShow, &e.iconShow, &e.execShow, &e.typesShow, &e.catsShow}
			values := []string{ed.Name, ed.Icon, ed.Exec, ed.Mimes, ed.Categories}
			for i, f := range editorTextFields {
				if i >= len(texts) || i >= len(values) {
					break // the tables and the widgets are checked by test, not here
				}
				f, ed2, sh, val := f, texts[i], shown[i], values[i]
				ws = append(ws, func(gtx layout.Context) layout.Dimensions {
					return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(fixedWidth(gtx.Dp(unit.Dp(100)), captionW(th, f.label))),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return framed(th, func(gtx layout.Context) layout.Dimensions {
									return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return syncField(gtx, th, ed2, sh, val, f.hint,
											func(s string) { m.EditorSet(f.field, s) })
									})
								})(gtx)
							}),
						)
					})
				})
			}
			bools := []*widget.Bool{&e.terminal, &e.nodisplay, &e.hidden}
			for i, f := range editorBoolFields {
				if i >= len(bools) {
					break
				}
				f, b := f, bools[i]
				ws = append(ws, func(gtx layout.Context) layout.Dimensions {
					return layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return syncCheck(gtx, th, b, f.label, ed.boolField(f.field), func(on bool) { m.EditorSetBool(f.field, on) })
					})
				})
			}
			if ed.PlanText != "" {
				ws = append(ws, func(gtx layout.Context) layout.Dimensions { return monoBlock(gtx, th, e.pal, ed.PlanText) })
			}
			if ed.Err != "" {
				ws = append(ws, noteW(th, e.pal.err, ed.Err))
			}
			ws = append(ws, func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					files := 0
					if ed.Plan != nil {
						files = len(ed.Plan.Writes)
					}
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							b := material.Button(th, &e.cancel, "Cancel")
							b.TextSize = unit.Sp(12)
							b.Inset = layout.UniformInset(unit.Dp(10))
							b.Background = mix(th.Palette.Bg, th.Palette.Fg, 0.12)
							b.Color = th.Palette.Fg
							return b.Layout(gtx)
						}),
						layout.Flexed(1, layout.Spacer{}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							b := material.Button(th, &e.save, "Save — write "+itoa(files)+" file(s)")
							b.TextSize = unit.Sp(12)
							b.Inset = layout.UniformInset(unit.Dp(10))
							if ed.Err != "" {
								b.Background = mix(th.Palette.Bg, th.Palette.Fg, 0.08)
								b.Color = e.pal.faded(0.6)
							}
							return b.Layout(gtx)
						}),
					)
				})
			})
			e.scroll.Axis = layout.Vertical
			lst := material.List(th, &e.scroll)
			return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return e.wheel.scroll(gtx, &e.scroll.List, len(ws), m.ScrollSpeed(), func(gtx layout.Context) layout.Dimensions {
					return lst.LayoutWidgets(gtx, ws...)
				})
			})
		})
	})
}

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
			gtx.Constraints.Max.X = minInt(gtx.Constraints.Max.X, maxW)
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
							b.Background = mix(th.Palette.Bg, th.Palette.Fg, 0.12)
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
								b.Background = mix(th.Palette.Bg, th.Palette.Fg, 0.12)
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

// iconField is what the "theme name" box shows: the typed name, or "" when a
// file candidate or "no icon" is selected (so the box never lies).
func iconField(dz *Wizard) string {
	if dz.IconMode == "theme" {
		return dz.Icon
	}
	return ""
}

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

func minInt(a, b int) int { return min(a, b) }

// iconPlaceholder is the square drawn when a candidate has no readable raster.
func iconPlaceholder(gtx layout.Context, p pal, px int) layout.Dimensions {
	box := image.Pt(px, px)
	paintRect(gtx, box, p.plate)
	return layout.Dimensions{Size: box}
}
