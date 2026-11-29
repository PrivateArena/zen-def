package ui

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// The path chooser. Gio v0.10 ships no FilePicker (F17) and zen-def may not
// run zenity (no subprocesses, §4), so this is our own: os.ReadDir, directories
// first, executables marked, Up / Home / "~", and no shell.
//
// The listing is a decision about the FILESYSTEM, so it lives here next to the
// widget that draws it; nothing in this file decides anything about MIME, the
// registry or the plan.

// BrowseEntry is one line of the browser.
type BrowseEntry struct {
	Name   string
	Path   string // the path to hand back to the wizard (logical, Root-free)
	IsDir  bool
	IsExec bool
	Size   int64
	Hidden bool
}

// BrowseDir is the browser's current directory ("" = the user's home).
func (m *Model) BrowseDir() string {
	w := m.wizard
	if w == nil || w.BrowseDir == "" {
		return m.env.Home
	}
	return w.BrowseDir
}

// BrowseShown reports whether the browser is open inside step 1.
func (m *Model) BrowseShown() bool { return m.wizard != nil && m.wizard.Browsing }

// BrowseOpen shows the browser, starting at the binary's directory when one is
// already typed, so registering "/opt/foo/foo" starts in "/opt/foo".
func (m *Model) BrowseOpen() {
	w := m.wizard
	if w == nil {
		return
	}
	if w.BrowseDir == "" && w.Binary != "" {
		if dir := filepath.Dir(filepath.Clean(w.Binary)); dir != "/" && dir != "." {
			w.BrowseDir = dir
		}
	}
	w.Browsing = true
}

// BrowseClose hides it again.
func (m *Model) BrowseClose() {
	if m.wizard != nil {
		m.wizard.Browsing = false
	}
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
	if path == "" {
		return
	}
	m.setBrowseDir(filepath.Clean(path))
}

// BrowseBack is the history's back step (people click into /opt/foo/bin and
// want the way they came, not the parent).
func (m *Model) BrowseBack() {
	w := m.wizard
	if w == nil || len(w.BrowseHist) == 0 {
		return
	}
	last := w.BrowseHist[len(w.BrowseHist)-1]
	w.BrowseHist = w.BrowseHist[:len(w.BrowseHist)-1]
	w.BrowseDir = last
}

func (m *Model) setBrowseDir(dir string) {
	w := m.wizard
	if w == nil {
		return
	}
	dir = filepath.Clean(dir)
	if old := m.BrowseDir(); old != "" && old != dir {
		w.BrowseHist = append(w.BrowseHist, old)
		if len(w.BrowseHist) > 32 {
			w.BrowseHist = w.BrowseHist[len(w.BrowseHist)-32:]
		}
	}
	w.BrowseDir = dir
	w.BrowseProblem = ""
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
			if m.wizard != nil {
				m.wizard.BrowseProblem = "cannot read " + dir + ": " + err.Error()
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

// BrowseChoose picks a file from the browser and feeds it to step 1.
func (m *Model) BrowseChoose(path string) {
	w := m.wizard
	if w == nil {
		return
	}
	m.BrowseClose()
	m.WizardSetBinary(path)
}

// pathBrowser is the widget half: a header row, the list, and the buttons.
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

	rowClicks []widget.Clickable
	pending   string // the highlighted file
}

// Layout draws the browser inside the wizard's step 1.
func (b *pathBrowser) Layout(gtx layout.Context, th *material.Theme, m *Model) layout.Dimensions {
	// The editor keeps its own text while the user types; it is re-seeded only
	// when the MODEL's directory moved underneath it (Up / Home / a row click).
	if dir := m.BrowseDir(); dir != b.shown {
		b.path.SetText(dir)
		b.shown = dir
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
			return material.Body2(th, orEmpty(m.wizard.BrowseProblem, "empty")).Layout(gtx)
		})
	}

	head := func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(smallButton(th, &b.back, "←")),
				layout.Rigid(smallButton(th, &b.up, "Up")),
				layout.Rigid(smallButton(th, &b.home, "Home")),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						ed := material.Editor(th, &b.path, "/path/to/directory")
						ed.TextSize = unit.Sp(11)
						return layout.UniformInset(unit.Dp(3)).Layout(gtx, ed.Layout)
					})
				}),
				layout.Rigid(smallButton(th, &b.goTo, "Go")),
			)
		})
	}
	foot := func(gtx layout.Context) layout.Dimensions {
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
						btn.Background = mix(th.Palette.Bg, th.Palette.Fg, 0.08)
						btn.Color = b.pal.faded(0.6)
					}
					return btn.Layout(gtx)
				}),
			)
		})
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(head),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			b.list.Axis = layout.Vertical
			lst := material.List(th, &b.list)
			return b.wheel.scroll(gtx, &b.list.List, len(rows), m.ScrollSpeed(), func(gtx layout.Context) layout.Dimensions {
				return lst.LayoutWidgets(gtx, rows...)
			})
		}),
		layout.Rigid(foot),
	)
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
		paintRect(gtx, dims.Size, mix(th.Palette.Bg, th.Palette.ContrastBg, 0.12))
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
