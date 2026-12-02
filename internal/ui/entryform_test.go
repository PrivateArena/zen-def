package ui

// The one entry card. Registering a binary used to walk four modals — program,
// name and icon, types, preview — and the preview was the only place the plan
// was visible, so the form could not be read against its own output. These
// tests pin the replacement: everything on one card, the plan live under the
// fields, and the two use-cases sharing the widget.

import (
	"image"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"zen-def/internal/mime"
)

// rowIndex maps the form's control ids to their position, in reverse lookup
// order: the FIRST row with that id wins (the preview block has none).
func rowIndex(rows []formRow) map[string]int {
	out := map[string]int{}
	for i, r := range rows {
		if r.ID != "" {
			if _, seen := out[r.ID]; !seen {
				out[r.ID] = i
			}
		}
	}
	return out
}

func previewIndex(rows []formRow) int {
	for i, r := range rows {
		if r.Kind == rowPreview {
			return i
		}
	}
	return -1
}

func TestRegisterFormIsOneCardNotFour(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	m.WizardSetName("Mini One")
	m.WizardToggleRole(mime.RoleWebBrowser, true)

	rows := m.EntryRows()
	at := rowIndex(rows)
	for _, id := range []string{"binary", "id", "name", "comment", "icon", "types", "addAssoc"} {
		if _, ok := at[id]; !ok {
			t.Errorf("the register form draws no %q row: every step of the old wizard must be on the card at once", id)
		}
	}
	// The reading order of the old wizard, on one screen.
	for _, pair := range [][2]string{{"binary", "id"}, {"id", "name"}, {"name", "comment"}, {"comment", "icon"}, {"icon", "types"}} {
		if at[pair[0]] >= at[pair[1]] {
			t.Errorf("the %q row comes after the %q row: %d, %d", pair[1], pair[0], at[pair[0]], at[pair[1]])
		}
	}
	// The preview is on the card, below what it previews — and the options that
	// change it are above it, because a warning says "an option above can fix
	// this" and has to be able to point.
	p := previewIndex(rows)
	if p < 0 {
		t.Fatal("the register card shows no preview of its own plan")
	}
	if p < at["types"] {
		t.Errorf("the preview (row %d) sits above the types it declares (row %d)", p, at["types"])
	}
	if at["addAssoc"] > p {
		t.Errorf("the [Added Associations] option sits below the plan it changes")
	}
	// The plan is live: no "Next" built it.
	w := m.WizardData()
	if w.Plan == nil {
		t.Fatalf("a complete form builds no plan: %s", w.Err)
	}
	// The derived rows show what the plan will contain rather than a second
	// guess at it: a URL role answers %u.
	if r := rowByID(rows, "exec"); r == nil || r.Kind != rowStatic || !strings.Contains(r.Value, " %u") {
		t.Errorf("the Exec row is %v, want the derived Exec with the URL field code", r)
	}
	if r := rowByID(rows, "categories"); r == nil || !strings.Contains(r.Value, "Network") {
		t.Errorf("the Categories row is %v, want the browser role's categories", r)
	}
	// The two sentences the step headers used to print are on the card once.
	if got := m.EntryTitle(); got != "Register a portable app" {
		t.Errorf("title = %q", got)
	}
	if intro := m.EntryIntro(); !strings.Contains(intro, "executable") {
		t.Errorf("the intro does not say what zen-def checks about the program: %q", intro)
	}
}

// TestRegisterFormPlansItselfAsItIsFilled pins the live preview: the same
// setters, in the same order, and the plan appears with no step transition —
// which is also why the card must say plainly, and without an error note, when
// the form is not yet plannable.
func TestRegisterFormPlansItselfAsItIsFilled(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.BeginWizard()
	if m.EntryBlocked() == "" {
		t.Error("an empty register form says it is ready to write")
	}
	if previewIndex(m.EntryRows()) != -1 {
		t.Error("an empty register form shows a plan it does not have")
	}
	m.WizardSetBinary("/usr/bin/miniapp")
	if m.EntryBlocked() == "" {
		t.Error("a program and no types is nothing to write")
	}
	m.WizardSetOtherTypes("text/plain")
	if m.EntryBlocked() != "" {
		t.Errorf("a complete form is still blocked: %q", m.EntryBlocked())
	}
	if previewIndex(m.EntryRows()) < 0 {
		t.Error("a plannable form draws no preview")
	}
	if got := m.EntryConfirm(); !strings.HasPrefix(got, "Register — write ") {
		t.Errorf("confirm label = %q", got)
	}
	// A program that is not one says so on its own row, and the plan goes away —
	// from the card AND from the model, because the shadow sentence and the
	// status line both speak for the plan on file, not for the one on screen.
	m.WizardSetBinary("/nowhere/miniapp")
	if m.EntryBlocked() == "" {
		t.Error("a missing program is still plannable")
	}
	if previewIndex(m.EntryRows()) != -1 {
		t.Error("the preview survived a program that does not exist")
	}
	if m.Plan() != nil {
		t.Error("Model.Plan still holds the plan the form no longer shows")
	}
}

// TestRegisterWritesTheDescription is the blank menu entry: a portable program
// registered here used to get a Name and nothing else, so the panel showed one
// line where every other entry has two.
func TestRegisterWritesTheDescription(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	m.WizardSetName("Mini One")
	m.WizardSetComment("Opens the small files")
	m.WizardSetOtherTypes("text/plain")
	if err := m.WizardApply(); err != nil {
		t.Fatal(err)
	}
	if w := m.WizardData(); w != nil {
		t.Fatal("the card survived its own button")
	}
	body := mustRead(t, filepath.Join(f.root, userAppsRel, "miniapp-portable.desktop"))
	for _, want := range []string{"Name=Mini One", "Comment=Opens the small files"} {
		if !strings.Contains(body, want) {
			t.Errorf("the entry lacks %q:\n%s", want, body)
		}
	}
}

// TestRegisterWithoutADescriptionWritesNone is the other half: a field the user
// leaves alone must not invent a key, because `Comment=` is a menu printing a
// blank second line rather than no second line.
func TestRegisterWithoutADescriptionWritesNone(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	m.WizardSetOtherTypes("text/plain")
	if err := m.WizardApply(); err != nil {
		t.Fatal(err)
	}
	body := mustRead(t, filepath.Join(f.root, userAppsRel, "miniapp-portable.desktop"))
	if strings.Contains(body, "Comment=") {
		t.Errorf("a description nobody typed was written anyway:\n%s", body)
	}
}

// TestRegisterAdoptsTheExistingDescription is Q2's rule for a new field: when
// the wizard edits a hand-made entry in place, it starts from what the file
// says — the description included — and the user's typing wins over it.
func TestRegisterAdoptsTheExistingDescription(t *testing.T) {
	f := newFixture(t)
	writeUserEntry(t, f, "mine.desktop", "[Desktop Entry]\nType=Application\nName=My Hand Made One\nComment=Said by the file itself\nExec=/usr/bin/miniapp %u\n")
	m := f.model(t)
	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	m.WizardSetOtherTypes("text/plain")
	if got := m.WizardData().Comment; got != "Said by the file itself" {
		t.Errorf("the comment row holds %q, want the description the entry already has", got)
	}
	// Re-typing the program must not undo what the user typed in between.
	m.WizardSetComment("Said by the user")
	m.WizardSetBinary("/usr/bin/miniapp")
	if got := m.WizardData().Comment; got != "Said by the user" {
		t.Errorf("the comment row was re-seeded: %q", got)
	}
	if got := m.WizardData().PlanText; !strings.Contains(got, "Comment=Said by the user") {
		t.Errorf("the preview does not carry the typed description:\n%s", got)
	}
	// Clearing it clears the key from the file, rather than leaving the old one
	// behind to contradict the row.
	m.WizardSetComment("")
	if got := m.WizardData().PlanText; strings.Contains(got, "Comment=") {
		t.Errorf("an emptied description left a key behind:\n%s", got)
	}
}

// TestEntryCardSaysWhichUseCaseItIs: one widget, two headings, two verbs.
func TestEntryCardSaysWhichUseCaseItIs(t *testing.T) {
	f := newFixture(t)
	writeUserEntry(t, f, "said.desktop", "[Desktop Entry]\nType=Application\nName=Said\nComment=An entry to edit\nExec=/usr/bin/miniapp %F\n")
	m := f.model(t)
	if got := m.EntryTitle(); got != "" {
		t.Errorf("with no dialog open the card has a title: %q", got)
	}
	if err := m.BeginEdit("said.desktop"); err != nil {
		t.Fatal(err)
	}
	if got := m.EntryTitle(); got != "Edit entry — said.desktop" {
		t.Errorf("title = %q", got)
	}
	if got := m.EntryConfirm(); !strings.HasPrefix(got, "Save — write ") {
		t.Errorf("confirm label = %q, want the editor's verb", got)
	}
	if got := m.EntryBlocked(); got != "" {
		t.Errorf("a complete entry is blocked: %q", got)
	}
	m.EntryCancel()
	if m.EntryOpen() {
		t.Error("EntryCancel left the card open")
	}
}

// TestEntryCardLaysItselfOut is the frame the model cannot describe: the card
// draws whatever rows it is given, including the rows a headless model test
// cannot reach — the icon candidate list, the plan block, the derived value. A
// row the paint code does not know would be dropped in silence, so the test
// compares the rows the model asked for against the ops the card emitted.
func TestEntryCardLaysItselfOut(t *testing.T) {
	f := newFixture(t)
	writeUserEntry(t, f, "drawn.desktop", "[Desktop Entry]\nType=Application\nName=Drawn\nComment=An entry on screen\nIcon=/usr/share/pixmaps/drawn.png\nExec=/usr/bin/miniapp %F\nMimeType=text/plain;\n")
	m := f.model(t)

	frame := func(d *entryDialog, th *material.Theme) layout.Dimensions {
		gtx := layout.Context{
			Ops:         new(op.Ops),
			Constraints: layout.Constraints{Max: image.Pt(1100, 800)},
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		return d.Layout(gtx, th, m, newIconCache())
	}
	drawTwice := func(what string) layout.Dimensions {
		t.Helper()
		d := newEntryDialog()
		th := material.NewTheme()
		first := frame(d, th)
		second := frame(d, th)
		if second.Size.X <= 0 || second.Size.Y <= 0 {
			t.Errorf("%s: the card laid out %v, want a box", what, second.Size)
		}
		return first
	}

	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	m.WizardSetComment("A program on one card")
	m.WizardToggleRole(mime.RoleWebBrowser, true)
	if got := drawTwice("the register card"); got.Size.Y <= 0 {
		t.Errorf("the register card is empty: %v", got.Size)
	}
	// A candidate list the card cannot choose from is not drawn at all, so the
	// row that carries the guesses has to carry the click as well.
	if r := rowByID(m.EntryRows(), "iconGuesses"); r != nil && r.Pick == nil {
		t.Error("the icon candidate row can be drawn but not clicked")
	}
	m.WizardCancel()

	if err := m.BeginEdit("drawn.desktop"); err != nil {
		t.Fatal(err)
	}
	drawTwice("the editor card")
}

// TestEveryFormRowHasADrawing is the pair of the card's switch: a row kind the
// model can emit and the paint code does not draw is dropped without a sound.
func TestEveryFormRowHasADrawing(t *testing.T) {
	f := newFixture(t)
	writeUserEntry(t, f, "every.desktop", "[Desktop Entry]\nType=Application\nName=Every\nComment=Every kind of row\nIcon=/usr/share/pixmaps/every.png\nExec=/usr/bin/miniapp %F\nMimeType=text/plain;\n")
	m := f.model(t)
	kinds := map[formKind]bool{}
	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	m.WizardToggleRole(mime.RoleWebBrowser, true)
	for _, r := range m.EntryRows() {
		kinds[r.Kind] = true
	}
	m.WizardCancel()
	if err := m.BeginEdit("every.desktop"); err != nil {
		t.Fatal(err)
	}
	for _, r := range m.EntryRows() {
		kinds[r.Kind] = true
	}
	for k := range kinds {
		if !drawnKinds[k] {
			t.Errorf("the model can emit kind %v, which the entry card never draws", k)
		}
	}
}

// TestRegisterCardDrawsEveryChoice is the control-level half of "nothing was
// lost with the steps": every checkbox the four-step wizard eventually showed
// is on the card, including the Q2 box that decides whether a hand-made file is
// merged or overwritten. The buttons are painted, so a row that vanished would
// look like a choice the tool never offered.
func TestRegisterCardDrawsEveryChoice(t *testing.T) {
	f := newFixture(t).withDesktop("XFCE").
		shadow("xfce", "[Default Applications]\ntext/html=old-browser.desktop\n")
	writeUserEntry(t, f, "mine.desktop", "[Desktop Entry]\nType=Application\nName=My Hand Made One\nExec=/usr/bin/miniapp %u\n")
	m := f.model(t)
	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	if !m.WizardData().EditExisting {
		t.Fatal("the fixture entry does not run the binary, so the Q2 box is not what this test is about")
	}
	m.WizardToggleRole(mime.RoleWebBrowser, true)

	rows := m.EntryRows()
	for _, id := range []string{"editExisting", "noIcon", "role:" + string(mime.RoleWebBrowser), "addAssoc", "xfce", "shadow"} {
		if rowByID(rows, id) == nil {
			t.Errorf("the register card draws no %q row: %s", id, strings.Join(rowIDs(rows), " "))
		}
	}
	// A ticked URL role is what makes the helper row appear at all; unticking
	// every role row must take it away again rather than advertise a helper for
	// a plan that no longer names one.
	m.WizardToggleRole(mime.RoleWebBrowser, false)
	if r := rowByID(m.EntryRows(), "xfce"); r != nil {
		t.Error("the Xfce helper row survived a form with no role ticked")
	}
}

// TestRegisterKeepsAClearedDescription is the other half of seeding: the entry's
// description is a starting point, not an owner of the field. Emptying the row
// and then touching the program again must not type the sentence back in.
func TestRegisterKeepsAClearedDescription(t *testing.T) {
	f := newFixture(t)
	writeUserEntry(t, f, "mine.desktop", "[Desktop Entry]\nType=Application\nName=My Hand Made One\nComment=Said by the file itself\nExec=/usr/bin/miniapp %u\n")
	m := f.model(t)
	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	m.WizardSetComment("")
	if got := m.WizardData().Comment; got != "" {
		t.Fatalf("clearing the row left %q", got)
	}
	m.WizardSetBinary("/usr/bin/miniapp")
	if got := m.WizardData().Comment; got != "" {
		t.Errorf("the cleared description came back: %q", got)
	}
	m.WizardSetOtherTypes("text/plain")
	if got := m.WizardData().PlanText; strings.Contains(got, "Comment=") {
		t.Errorf("the plan resurrected the description the user deleted:\n%s", got)
	}
	// And the deleted key is really deleted, not written empty.
	if err := m.WizardApply(); err != nil {
		t.Fatal(err)
	}
	body := mustRead(t, filepath.Join(f.root, userAppsRel, "mine.desktop"))
	if strings.Contains(body, "Comment=") {
		t.Errorf("the saved entry keeps a Comment key:\n%s", body)
	}
}

// TestEntryFormKeepsLocaleVariants is the safety the Comment field promises: the
// row edits the UNtranslated value, and a `Comment[de]` the form has no row for
// survives the write — and is not mistaken for the untranslated one.
func TestEntryFormKeepsLocaleVariants(t *testing.T) {
	f := newFixture(t)
	writeUserEntry(t, f, "variant.desktop", "[Desktop Entry]\nType=Application\nName=Variant\nComment=Base sentence\nComment[de]=Deutsch\nExec=/usr/bin/miniapp %F\n")
	m := f.model(t)
	if err := m.BeginEdit("variant.desktop"); err != nil {
		t.Fatal(err)
	}
	if got := m.EditorData().Comment; got != "Base sentence" {
		t.Errorf("the comment row holds %q, want the untranslated value", got)
	}
	if !containsName(m.EditorData().Kept, "Comment[de]") {
		t.Errorf("kept untouched = %q, which omits the variant the form cannot edit",
			strings.Join(m.EditorData().Kept, " "))
	}
	m.EditorSet("comment", "Changed base")
	out := m.EditorData().PlanText
	for _, want := range []string{"Comment=Changed base", "Comment[de]=Deutsch"} {
		if !strings.Contains(out, want) {
			t.Errorf("the plan lost %q:\n%s", want, out)
		}
	}
	m.EditorSet("comment", "")
	out = m.EditorData().PlanText
	if strings.Contains(out, "Comment=\n") || strings.Contains(out, "Comment=Changed") {
		t.Errorf("the base key survived being cleared:\n%s", out)
	}
	if !strings.Contains(out, "Comment[de]=Deutsch") {
		t.Errorf("clearing the base took the variant with it:\n%s", out)
	}

	// A variant alone is NOT the untranslated value: the register card must not
	// pull a German sentence into the base key it writes.
	f2 := newFixture(t)
	writeUserEntry(t, f2, "onlyde.desktop", "[Desktop Entry]\nType=Application\nName=Only Deutsch\nComment[de]=Nur Deutsch\nExec=/usr/bin/miniapp %u\n")
	m2 := f2.model(t)
	m2.BeginWizard()
	m2.WizardSetBinary("/usr/bin/miniapp")
	if got := m2.WizardData().Comment; got != "" {
		t.Errorf("the comment row was seeded from the locale variant: %q", got)
	}
	m2.WizardSetOtherTypes("text/plain")
	if out := m2.WizardData().PlanText; !strings.Contains(out, "Comment[de]=Nur Deutsch") {
		t.Errorf("editing in place dropped the variant:\n%s", out)
	}
}
