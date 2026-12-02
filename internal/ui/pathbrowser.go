package ui

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// The path chooser. Gio v0.10 ships no FilePicker (F17) and zen-def may not
// run zenity (no subprocesses, §4), so this is our own: os.ReadDir, directories
// first, executables marked, Up / Home / back, and no shell.
//
// It is a modal of its own, drawn above whichever dialog asked for a path, and
// it is not the wizard's: which field a pick belongs to is decided by the
// `browseTargets` table below, so a Browse… button anywhere in the app is one
// row of that table plus one click handler. The listing is still only ever a
// decision about the FILESYSTEM; nothing here knows about MIME or the plan.

// BrowseEntry is one line of the browser.
type BrowseEntry struct {
	Name   string
	Path   string // the path to hand back to the caller (logical, Root-free)
	IsDir  bool
	IsExec bool
	Size   int64
	Hidden bool
}

// The fields a Browse… button can fill. A row names itself so a form row, a test
// and the table can name the same field without agreeing on a number.
const (
	browseBinary = "binary" // the program the entry will run
	browseIcon   = "icon"   // the Icon= value of either entry dialog
)

// browseTarget is one field the chooser can write. `owner` says which dialog
// must be open for the field to exist at all (a chooser for a closed dialog
// would hang over the bare tabs), `start` is a path whose directory the chooser
// opens in — the value the field already holds, so re-browsing an icon does not
// drop you back in $HOME — and `pick` is who receives the choice.
type browseTarget struct {
	id    string
	title string
	owner func(m *Model) bool
	start func(m *Model) string
	pick  func(m *Model, path string)
}

var browseTargets = []browseTarget{
	{
		id:    browseBinary,
		title: "Pick the program",
		owner: wizardOpen,
		start: func(m *Model) string { return m.wizardBinary() },
		pick:  func(m *Model, p string) { m.WizardSetBinary(p) },
	},
	{
		// An icon lives beside its program far more often than anywhere else,
		// so the icon chooser starts at the typed icon when there is one and at
		// the program's directory when there is not. The row exists in both entry
		// dialogs, so both may open the chooser.
		id:    browseIcon,
		title: "Pick the icon",
		owner: entryOpen,
		start: func(m *Model) string {
			if v := m.entryFieldValue(browseIcon); filepath.IsAbs(v) {
				return v
			}
			return m.wizardBinary()
		},
		pick: func(m *Model, p string) { m.entrySetField(browseIcon, p) },
	},
}

// wizardOpen is the program row's owner rule: only the register dialog has one.
func wizardOpen(m *Model) bool { return m.WizardData() != nil }

// entryOpen is the icon row's: either entry dialog draws that field.
func entryOpen(m *Model) bool { return m.EntryOpen() }

func browseTargetOf(id string) (browseTarget, bool) {
	for _, t := range browseTargets {
		if t.id == id {
			return t, true
		}
	}
	return browseTarget{}, false
}

// Browser is one open chooser: the field it feeds, the directory it shows, the
// way back and why the last listing failed. Model state, never widget state,
// because every one of those is a fact a test must be able to assert.
type Browser struct {
	Field   string
	Dir     string
	Hist    []string
	Problem string
}

// BrowseOpen shows the chooser for one field of `browseTargets`, starting at
// that field's own directory: registering "/opt/foo/foo" opens "/opt/foo". It
// refuses when the field's dialog is not open or nothing answers to the id.
func (m *Model) BrowseOpen(field string) bool {
	t, ok := browseTargetOf(field)
	if !ok || !t.owner(m) {
		return false
	}
	b := &Browser{Field: field}
	if p := t.start(m); p != "" {
		if dir := filepath.Dir(filepath.Clean(p)); dir != "/" && dir != "." {
			b.Dir = dir
		}
	}
	m.browser = b
	return true
}

// BrowseClose hides the chooser. Nothing was picked.
func (m *Model) BrowseClose() { m.browser = nil }

// BrowseIsOpen reports whether a chooser is above everything else.
func (m *Model) BrowseIsOpen() bool { return m.browser != nil }

// BrowseField is the field the open chooser feeds ("" when it is closed).
func (m *Model) BrowseField() string {
	if m.browser == nil {
		return ""
	}
	return m.browser.Field
}

// BrowseTitle is the caption of the open chooser.
func (m *Model) BrowseTitle() string {
	if t, ok := browseTargetOf(m.BrowseField()); ok {
		return t.title
	}
	return "Browse"
}

// BrowseProblem is why the listing is empty ("" when it is not).
func (m *Model) BrowseProblem() string {
	if m.browser == nil {
		return ""
	}
	return m.browser.Problem
}

// BrowseDir is the chooser's current directory ("" = the user's home).
func (m *Model) BrowseDir() string {
	if m.browser == nil || m.browser.Dir == "" {
		return m.env.Home
	}
	return m.browser.Dir
}

// BrowseUp goes to the parent directory, stopping at the root.
func (m *Model) BrowseUp() {
	d := filepath.Clean(m.BrowseDir())
	up := filepath.Dir(d)
	if up == d {
		return
	}
	m.setBrowseDir(up)
}

// BrowseHome jumps to $HOME (the Env's, never os.Getenv twice).
func (m *Model) BrowseHome() { m.setBrowseDir(m.env.Home) }

// BrowseEnter moves into one directory.
func (m *Model) BrowseEnter(path string) {
	if path == "" || m.browser == nil {
		return
	}
	m.setBrowseDir(filepath.Clean(path))
}

// BrowseBack is the history's back step (people click into /opt/foo/bin and
// want the way they came, not the parent).
func (m *Model) BrowseBack() {
	b := m.browser
	if b == nil || len(b.Hist) == 0 {
		return
	}
	last := b.Hist[len(b.Hist)-1]
	b.Hist = b.Hist[:len(b.Hist)-1]
	b.Dir = last
	// The complaint belongs to the directory that was left, not this one.
	b.Problem = ""
}

func (m *Model) setBrowseDir(dir string) {
	b := m.browser
	if b == nil {
		return
	}
	dir = filepath.Clean(dir)
	if old := m.BrowseDir(); old != "" && old != dir {
		b.Hist = append(b.Hist, old)
		if len(b.Hist) > 32 {
			b.Hist = b.Hist[len(b.Hist)-32:]
		}
	}
	b.Dir = dir
	b.Problem = ""
}

// BrowseEntries lists the current directory: directories first, then the
// executables, then everything else, each group alphabetical. A directory that
// cannot be read is reported in BrowseProblem rather than shown as empty.
func (m *Model) BrowseEntries() []BrowseEntry {
	dir := m.BrowseDir()
	if dir == "" {
		return nil
	}
	des, err := os.ReadDir(m.rooted(dir))
	if err != nil {
		// The browser walks the REAL filesystem; a rooted demo may hold the
		// same tree under Root, so try the raw path before blaming it.
		des, err = os.ReadDir(dir)
		if err != nil {
			if m.browser != nil {
				m.browser.Problem = "cannot read " + dir + ": " + err.Error()
			}
			return nil
		}
	}
	var dirs, execs, rest []BrowseEntry
	for _, de := range des {
		name := de.Name()
		if name == ".git" || strings.HasPrefix(name, ".zoom") {
			continue
		}
		full := filepath.Join(dir, name)
		e := BrowseEntry{Name: name, Path: full, Hidden: strings.HasPrefix(name, ".")}
		switch {
		case de.IsDir():
			e.IsDir = true
			dirs = append(dirs, e)
		default:
			if fi, err := de.Info(); err == nil {
				e.Size = fi.Size()
				e.IsExec = fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
			}
			switch {
			case e.IsExec:
				execs = append(execs, e)
			default:
				rest = append(rest, e)
			}
		}
	}
	byName := func(l []BrowseEntry) {
		sort.Slice(l, func(i, j int) bool { return strings.ToLower(l[i].Name) < strings.ToLower(l[j].Name) })
	}
	byName(dirs)
	byName(execs)
	byName(rest)
	out := append(append(dirs, execs...), rest...)
	return out
}

// rooted applies the Env's Root to a logical path ("" when unrooted).
func (m *Model) rooted(p string) string { return m.env.ResolvePath(p) }

// BrowseChoose hands the path to the field the chooser was opened for and
// closes the chooser.
func (m *Model) BrowseChoose(path string) {
	t, ok := browseTargetOf(m.BrowseField())
	if !ok {
		return
	}
	m.BrowseClose()
	t.pick(m, path)
}

// pathBrowser is the widget half: a title, the navigation row, the list and the
// buttons. It draws itself as the modal it is, above the dialog that opened it.
type pathBrowser struct {
	list  widget.List
	wheel scroller
	pal   pal

	path  widget.Editor
	shown string // the directory the editor was last seeded with

	up     widget.Clickable
	home   widget.Clickable
	back   widget.Clickable
	goTo   widget.Clickable
	close  widget.Clickable
	choose widget.Clickable
	// blank is the scrim: it exists so that a press outside the card dies here
	// instead of landing on the dialog the chooser is standing in front of.
	// inside is the same trick for the card itself, so that the plate is not
	// "outside".
	blank  widget.Clickable
	inside widget.Clickable

	rowClicks []widget.Clickable
	field     string // the target these widgets were last set up for
	pending   string // the highlighted file
	wantFocus bool   // the frame the chooser opened in takes the caret
}

// Layout draws the chooser over the scrim, and nothing at all when no field is
// asking — which is also the frame where the widget forgets the last pick.
func (b *pathBrowser) Layout(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	// New field, fresh widget state: the highlighted file of the program chooser
	// means nothing to the icon chooser, and neither survives a close.
	if f := m.BrowseField(); f != b.field {
		b.field, b.pending, b.shown = f, "", ""
		b.list.Position = layout.Position{}
		b.list.ScrollToEnd = false
		b.wantFocus = true
	}
	if b.field == "" {
		return layout.Dimensions{}
	}
	b.path.SingleLine = true
	// The editor keeps its own text while the user types; it is re-seeded only
	// when the MODEL's directory moved underneath it (Up / Home / a row click).
	if dir := m.BrowseDir(); dir != b.shown {
		b.path.SetText(dir)
		b.shown = dir
		// The highlighted file is not in this directory, and a Choose button
		// naming a file that is no longer on screen is a lie.
		b.pending = ""
	}
	for {
		ev, ok := b.path.Update(gtx)
		if !ok {
			break
		}
		if _, submit := ev.(widget.SubmitEvent); submit {
			m.BrowseEnter(b.path.Text())
		}
	}
	switch {
	case b.blank.Clicked(gtx):
		m.BrowseClose()
	case b.up.Clicked(gtx):
		m.BrowseUp()
	case b.home.Clicked(gtx):
		m.BrowseHome()
	case b.back.Clicked(gtx):
		m.BrowseBack()
	case b.goTo.Clicked(gtx):
		m.BrowseEnter(b.path.Text())
	case b.close.Clicked(gtx):
		m.BrowseClose()
	case b.choose.Clicked(gtx) && b.pending != "":
		m.BrowseChoose(b.pending)
	}
	// A pick or a close took the chooser away: do not paint the frame that
	// already belongs to whatever is underneath.
	if !m.BrowseIsOpen() {
		return layout.Dimensions{}
	}

	dialogScrim(gtx, b.pal)
	// The whole window as a press catcher: it is what stops a click on the
	// dialog the chooser is standing in front of. The card's controls are laid
	// out after it, so they win the hit test.
	b.blank.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = gtx.Constraints.Max
		return layout.Spacer{}.Layout(gtx)
	})
	maxW := gtx.Dp(unit.Dp(620))
	maxH := gtx.Dp(unit.Dp(440))
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx,
			// The plate's own catcher, sized to the CARD and not to its content,
			// so the rounded border is not "outside". Background lays out the
			// card first and emits its recorded ops after the catcher's, which is
			// why a control on the plate is still the topmost target.
			func(gtx layout.Context) layout.Dimensions {
				return b.inside.Layout(gtx, layout.Spacer{}.Layout)
			},
			func(gtx layout.Context) layout.Dimensions {
				return card(gtx, th, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, maxW)
					gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, maxH)
					return b.content(gtx, th, m)
				})
			},
		)
	})
}

func (b *pathBrowser) content(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	entries := m.BrowseEntries()
	rows := make([]layout.Widget, 0, len(entries)+1)
	for i, e := range entries {
		i, e := i, e
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			for len(b.rowClicks) <= i {
				b.rowClicks = append(b.rowClicks, widget.Clickable{})
			}
			c := &b.rowClicks[i]
			clicked := c.Clicked(gtx)
			dims := c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return b.row(gtx, th, e, b.pending == e.Path)
			})
			if clicked {
				if e.IsDir {
					m.BrowseEnter(e.Path)
					b.pending = ""
				} else {
					b.pending = e.Path
				}
			}
			return dims
		})
	}
	if len(entries) == 0 {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			l := material.Body2(th, orEmpty(m.BrowseProblem(), "empty"))
			l.TextSize = unit.Sp(11)
			return layout.UniformInset(unit.Dp(3)).Layout(gtx, l.Layout)
		})
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(4)).Layout(gtx,
				material.H6(th, m.BrowseTitle()).Layout)
		}),
		layout.Rigid(b.head(th)),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			// The listing is the only flexible part of the card, so it gets
			// whatever the header and the buttons left over — but never a
			// stub: a four-line box is not a file browser.
			if h := gtx.Dp(unit.Dp(180)); gtx.Constraints.Min.Y < h {
				gtx.Constraints.Min.Y = min(h, gtx.Constraints.Max.Y)
			}
			b.list.Axis = layout.Vertical
			lst := material.List(th, &b.list)
			return b.wheel.scroll(gtx, &b.list.List, len(rows), m.ScrollSpeed(), func(gtx layout.Context) layout.Dimensions {
				return lst.LayoutWidgets(gtx, rows...)
			})
		}),
		layout.Rigid(b.selectionRow(th, m)),
		layout.Rigid(b.foot(th)),
	)
}

// head is the navigation row: back, up, home, the directory field, Go.
func (b *pathBrowser) head(th *material.Theme) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(smallButton(th, &b.back, "←")),
				layout.Rigid(smallButton(th, &b.up, "Up")),
				layout.Rigid(smallButton(th, &b.home, "Home")),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return framed(th, func(gtx layout.Context) layout.Dimensions {
							ed := material.Editor(th, &b.path, "/path/to/directory")
							ed.TextSize = unit.Sp(11)
							return layout.UniformInset(unit.Dp(3)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								dims := ed.Layout(gtx)
								if b.wantFocus {
									// A modal takes the caret with the screen: the
									// keystrokes of someone who was typing in the
									// program field belong to the directory field now.
									// Asked in the SAME frame the editor registers its
									// input in, because the router drops a focus
									// request for a tag no op in the frame referenced
									// (io/key.FocusCmd).
									gtx.Execute(key.FocusCmd{Tag: &b.path})
									b.wantFocus = false
								}
								return dims
							})
						})(gtx)
					})
				}),
				layout.Rigid(smallButton(th, &b.goTo, "Go")),
			)
		})
	}
}

// selectionRow prints exactly what the Choose button would write, so a long
// path that scrolled out of the header is still readable.
func (b *pathBrowser) selectionRow(th *material.Theme, m *Model) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		txt, col := "", b.pal.faded(0.4)
		switch {
		case b.pending != "":
			txt, col = "choose: "+b.pending, b.pal.ok
		case m.BrowseProblem() != "":
			txt, col = m.BrowseProblem(), b.pal.warn
		default:
			txt = "click a file to select it"
		}
		l := material.Caption(th, txt)
		l.TextSize = unit.Sp(9)
		l.Color = col
		l.WrapPolicy = text.WrapWords
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, l.Layout)
	}
}

func (b *pathBrowser) foot(th *material.Theme) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			label := "Choose this file"
			if b.pending != "" {
				label = "Choose " + filepath.Base(b.pending)
			}
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				layout.Rigid(smallButton(th, &b.close, "Close")),
				layout.Flexed(1, layout.Spacer{}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					btn := material.Button(th, &b.choose, label)
					btn.TextSize = unit.Sp(11)
					if b.pending == "" {
						btn.Background = b.pal.deadButton()
						btn.Color = b.pal.faded(0.6)
					}
					return btn.Layout(gtx)
				}),
			)
		})
	}
}

func (b *pathBrowser) row(gtx layout.Context, th *material.Theme, e BrowseEntry, sel bool) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	mark := " "
	switch {
	case e.IsDir:
		mark = "▸"
	case e.IsExec:
		mark = "✚"
	}
	name := e.Name
	if e.IsDir {
		name += "/"
	}
	sub := ""
	if e.IsExec {
		sub = "executable"
	} else if !e.IsDir {
		sub = humanSize(e.Size)
	}
	dims := layout.UniformInset(unit.Dp(3)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(fixedWidth(gtx.Dp(unit.Dp(18)), material.Body1(th, mark).Layout)),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				l := material.Body1(th, name)
				l.TextSize = unit.Sp(11)
				l.WrapPolicy = text.WrapWords
				if e.IsDir {
					l.Color = th.Palette.Fg
				} else if e.IsExec {
					l.Color = b.pal.ok
				} else {
					l.Color = b.pal.faded(0.45)
				}
				return l.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Caption(th, sub)
				l.TextSize = unit.Sp(9)
				return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, l.Layout)
			}),
		)
	})
	call := macro.Stop()
	if sel {
		paintRect(gtx, dims.Size, b.pal.selRow())
	}
	call.Add(gtx.Ops)
	return dims
}

func humanSize(n int64) string {
	switch {
	case n < 1024:
		return itoa(int(n)) + " B"
	case n < 1024*1024:
		return itoa(int(n/1024)) + " KiB"
	default:
		return itoa(int(n/(1024*1024))) + " MiB"
	}
}

// smallButton is a compact caption button: the browser has many.
func smallButton(th *material.Theme, c *widget.Clickable, label string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		b := material.Button(th, c, label)
		b.TextSize = unit.Sp(11)
		b.Inset = layout.UniformInset(unit.Dp(6))
		b.CornerRadius = unit.Dp(4)
		return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, b.Layout)
	}
}
