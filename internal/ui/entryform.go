package ui

// The entry form: what the ONE entry dialog draws, as data.
//
// Registering a binary and editing an installed entry are the same job — fill
// in the keys of one `.desktop` file and write it — so they share one card, one
// set of widgets and one preview. The wizard used to walk four modals to say
// what six fields say here; each step was a second place to decide what was
// valid, and the plan was only visible after the last one.
//
// A row is a value, not a widget: the model decides the order, the captions,
// which rows exist at all and what a change means, and a test can read the
// whole form without opening a window. This file imports no gioui.org.

import (
	"strings"

	"zen-def/internal/mime"
	"zen-def/internal/mimeapps"
)

// formKind says which control one line of the entry form is.
type formKind uint8

const (
	rowSection formKind = iota // a heading: the form is long enough to want one
	rowText                    // a labelled editor
	rowStatic                  // a labelled value the form derived: shown, not typed
	rowCheck                   // a labelled checkbox
	rowNote                    // one sentence of explanation, coloured by its tone
	rowIcons                   // the icon candidate rows (F13)
	rowPreview                 // the plan block: the exact bytes
)

// formTone is a note's colour family: which sentence is a warning and which is
// reassurance is a decision, so the model makes it and the dialog only owns the
// palette lookup (pattern #8).
type formTone uint8

const (
	toneMuted formTone = iota
	toneFaint
	toneOK
	toneWarn
	toneErr
)

// formRow is one line of the entry form. Which fields are read depends on Kind:
// a text row wants ID, Label, Value, Hint, Browse and Set; a check wants ID,
// Label, On and Toggle; a note wants Value and Tone.
type formRow struct {
	Kind formKind
	// ID names a control, which is how its editor or checkbox keeps its state
	// from one frame to the next. Notes, sections and blocks have none.
	ID string
	// Label is the caption of a text, static or check row.
	Label string
	// Value is the text row's content, the note's sentence and the preview's
	// bytes. A check reads On instead.
	Value string
	// Hint is an empty field's placeholder.
	Hint string
	// Browse names a row of browseTargets: the field gets a Browse… button.
	Browse string
	// Options is a rowIcons row's candidate list, best guess first.
	Options []string
	Tone    formTone
	On      bool
	// Set writes a text row, Toggle a check, and Pick is a rowIcons click on the
	// candidate at that index: a click names the row it landed on, which is what
	// keeps "every candidate row selects the first one" (F13) unrepeatable.
	Set    func(string)
	Toggle func(bool)
	Pick   func(int)
}

// entryFormKeys maps every field id of the entry form to the `.desktop` key it
// writes — the pair the two dialogs' row builders and the key table are checked
// against each other by TestEntryFormEditsExactlyTheEditedKeys. The ids that are
// not here (binary, id, other types) write no key of their own: they decide
// Exec=, the file name and MimeType= respectively.
var entryFormKeys = map[string]string{
	"name":       "Name",
	"comment":    "Comment",
	"icon":       "Icon",
	"exec":       "Exec",
	"types":      "MimeType",
	"categories": "Categories",
	"terminal":   "Terminal",
	"nodisplay":  "NoDisplay",
	"hidden":     "Hidden",
}

// entryTextFields is the editor's field list, in order: the form IS this table.
var entryTextFields = []struct{ id, label, hint string }{
	{"name", "Name", "Firefox (Portable)"},
	{"comment", "Comment", "what the application is for: the line a menu prints under the name"},
	{"icon", "Icon", "theme name or an absolute path"},
	{"exec", "Exec", "/path/to/program %u"},
	{"types", "Types", "text/html;x-scheme-handler/https;"},
	{"categories", "Categories", "Network;WebBrowser;"},
}

// entryBoolFields is the same for the three checkboxes the editor draws.
var entryBoolFields = []struct{ id, label string }{
	{"terminal", "Terminal"},
	{"nodisplay", "NoDisplay"},
	{"hidden", "Hidden"},
}

// entryForm is what the two entry use-cases answer so the dialog can be one
// card: the register wizard and the structured editor describe themselves with
// the same rows, verbs and problems.
type entryForm interface {
	// title is the card's caption.
	title() string
	// intro is the sentence under the caption.
	intro() string
	// rows is the whole form, in the order it is drawn.
	rows(m *Model) []formRow
	// verb is the apply button's word: "Register" or "Save".
	verb() string
	// files is how many the current plan would write.
	files() int
	// problem is why the form is not ready: the button stays, greyed, because a
	// control that vanishes reads as "the tool cannot do that".
	problem() string
}

// The two use-cases answer the same six questions. A compile-time check that
// they do, and that the dialog's `entryForm` is never implemented halfway.
var (
	_ entryForm = (*Wizard)(nil)
	_ entryForm = (*Editor)(nil)
)

// ------------------------------------------------------------- the model's API ---

// entryState is the open entry dialog's state, nil when neither use-case is
// open. The removal card is not one: it has no fields.
func (m *Model) entryState() entryForm {
	switch {
	case m.wizard != nil:
		return m.wizard
	case m.editor != nil:
		return m.editor
	}
	return nil
}

// EntryOpen reports whether one of the two entry use-cases owns the card.
func (m *Model) EntryOpen() bool { return m.entryState() != nil }

// EntryTitle is the card's caption ("" when no entry dialog is open).
func (m *Model) EntryTitle() string {
	if f := m.entryState(); f != nil {
		return f.title()
	}
	return ""
}

// EntryIntro is the sentence under the caption.
func (m *Model) EntryIntro() string {
	if f := m.entryState(); f != nil {
		return f.intro()
	}
	return ""
}

// EntryRows is the form: every row the dialog draws, in order, empty when no
// entry dialog is open.
func (m *Model) EntryRows() []formRow {
	if f := m.entryState(); f != nil {
		return f.rows(m)
	}
	return nil
}

// EntryConfirm is the apply button's label, the file count printed on it.
func (m *Model) EntryConfirm() string {
	f := m.entryState()
	if f == nil {
		return ""
	}
	n := f.files()
	switch n {
	case 0:
		return f.verb() + " — nothing to write yet"
	case 1:
		return f.verb() + " — write 1 file"
	}
	return f.verb() + " — write " + itoa(n) + " files"
}

// EntryBlocked is why the apply button cannot be trusted, "" when it can. With
// no card open there is nothing to answer: the answer is a refusal, not a "".
func (m *Model) EntryBlocked() string {
	if f := m.entryState(); f != nil {
		return f.problem()
	}
	return "no entry dialog is open"
}

// EntryCancel closes whichever entry dialog is open. Nothing was written.
func (m *Model) EntryCancel() {
	switch {
	case m.wizard != nil:
		m.WizardCancel()
	case m.editor != nil:
		m.EditorCancel()
	}
}

// EntryApply writes whichever entry dialog is open, in the same commitment
// order either way: the plan it showed is the plan it sends.
func (m *Model) EntryApply() error {
	switch {
	case m.wizard != nil:
		return m.WizardApply()
	case m.editor != nil:
		return m.EditorApply()
	}
	return nil
}

// entryFieldValue is the current value of one browsable field, whichever
// use-case is open — what the path chooser starts from — and entrySetField is
// where it hands back what was picked. Both are named by the `browseTargets`
// rows, so a chooser never has to know which dialog asked for a path.
func (m *Model) entryFieldValue(field string) string {
	switch field {
	case "icon":
		if w := m.wizard; w != nil {
			return w.Icon
		}
		if e := m.editor; e != nil {
			return e.Icon
		}
	}
	return ""
}

func (m *Model) entrySetField(field, value string) {
	switch field {
	case "icon":
		if m.wizard != nil {
			m.WizardSetIcon(value)
			return
		}
		if m.editor != nil {
			m.EditorSet("icon", value)
		}
	}
}

// ------------------------------------------------------------- row constructors ---

func sectionRow(label string) formRow {
	return formRow{Kind: rowSection, Label: label}
}

func noteRow(tone formTone, s string) formRow {
	return formRow{Kind: rowNote, Tone: tone, Value: s}
}

func checkRow(id, label string, on bool, toggle func(bool)) formRow {
	return formRow{Kind: rowCheck, ID: id, Label: label, On: on, Toggle: toggle}
}

func textRow(id, label, value, hint, browse string, set func(string)) formRow {
	return formRow{Kind: rowText, ID: id, Label: label, Value: value, Hint: hint, Browse: browse, Set: set}
}

// ------------------------------------------------------------------ the wizard ---

func (w *Wizard) title() string { return "Register a portable app" }

func (w *Wizard) intro() string {
	return "Pick the program and say what it opens: zen-def checks that the file exists and has " +
		"the executable bit — it never runs it — and writes a user entry, the desktop database and " +
		"the registry in one plan. Nothing is written until the button below is pressed."
}

func (w *Wizard) verb() string { return "Register" }

// problem is the register card's answer for the apply button: the sentence the
// plan build came up with, or the plain fact that there is nothing to write.
func (w *Wizard) problem() string { return entryProblem(w.Err, w.Plan) }

func (w *Wizard) files() int {
	if w.Plan == nil {
		return 0
	}
	return len(w.Plan.Writes)
}

// rows is the whole register form in the order it reads: the program, the entry
// it will write, the types it takes over, and the exact bytes.
func (w *Wizard) rows(m *Model) []formRow {
	rs := []formRow{sectionRow("The program")}
	rs = append(rs, textRow("binary", "Program", w.Binary, "/path/to/the/program", browseBinary,
		func(s string) { m.WizardSetBinary(s) }))
	if w.Binary != "" {
		if w.BinaryOK {
			rs = append(rs, noteRow(toneOK, "ok: an executable file"))
		} else {
			rs = append(rs, noteRow(toneWarn, w.BinaryProblem))
		}
	}
	rs = append(rs, textRow("id", "id", w.ID, "firefox.desktop", "",
		func(s string) { m.WizardSetID(s) }))
	if w.IDProblem != "" {
		rs = append(rs, noteRow(toneWarn, w.IDProblem))
	}
	if w.Collision != "" {
		rs = append(rs, noteRow(toneWarn, w.Collision))
	}
	if w.ExistingUser != "" {
		rs = append(rs, checkRow("editExisting",
			"Edit the existing entry in place (keeps the keys zen-def did not write)",
			w.EditExisting, func(on bool) { m.WizardSetEditExisting(on) }))
	}

	rs = append(rs, sectionRow("The entry the menu will show"))
	rs = append(rs, textRow("name", "Name", w.Name, "Firefox (Portable)", "",
		func(s string) { m.WizardSetName(s) }))
	rs = append(rs, textRow("comment", "Comment", w.Comment,
		"what the application is for: the line a menu prints under the name", "",
		func(s string) { m.WizardSetComment(s) }))
	if len(w.IconGuesses) > 0 {
		rs = append(rs, formRow{Kind: rowIcons, ID: "iconGuesses", Value: w.Icon, Options: w.IconGuesses,
			Pick: func(i int) { m.WizardPickIconGuess(i) }})
	}
	rs = append(rs, textRow("icon", "Icon", w.Icon, "theme name or an absolute path", browseIcon,
		func(s string) { m.WizardSetIcon(s) }))
	rs = append(rs, checkRow("noIcon", "no icon (a letter badge is drawn instead)", w.IconMode == "none",
		func(on bool) { m.WizardNoIcon(on) }))
	if w.IconNote != "" {
		rs = append(rs, noteRow(toneFaint, w.IconNote))
	}
	// The Exec the entry will really get, read back off that entry: the field
	// code is the role bundle's answer, and a row that recomputed it could
	// disagree with the plan printed under it.
	if exec := m.wizardShownExec(w); exec != "" {
		rs = append(rs, formRow{Kind: rowStatic, ID: "exec", Label: "Exec", Value: exec})
	}
	if cats := m.categoriesFor(w.Roles); cats != "" {
		rs = append(rs, formRow{Kind: rowStatic, ID: "categories", Label: "Categories", Value: cats})
	}

	rs = append(rs, sectionRow("The types it takes over"))
	rs = append(rs, formRow{Kind: rowNote, Tone: toneMuted,
		Value: "Tick the roles this program should take over. A URL role writes %u into Exec; a file role writes %F."})
	for _, d := range m.roleTable().Rows() {
		r, bundle := d.Role, append([]mime.Type(nil), d.Types...)
		rs = append(rs, checkRow("role:"+string(r),
			m.roleTable().Label(r)+"  —  "+strings.Join(typeNames(bundle), ", "),
			w.Roles[r], func(on bool) { m.WizardToggleRole(r, on) }))
	}
	rs = append(rs, textRow("types", "Other types", w.OtherTypes, "application/x-foo;text/rfc822-headers", "",
		func(s string) { m.WizardSetOtherTypes(s) }))
	if note := m.WizardTypeNote(); note != "" {
		rs = append(rs, noteRow(toneFaint, note))
	}
	if list := m.wizardTypes(); len(list) > 0 {
		rs = append(rs, noteRow(toneOK, "writes MimeType="+strings.Join(typeNames(list), ";")+"; and sets this app as the default for all of them ("+m.FieldCode()+")"))
	}

	rs = append(rs, m.wizardOptionRows(w)...)
	if w.PlanText != "" {
		rs = append(rs, formRow{Kind: rowPreview, Value: w.PlanText})
	}
	for _, wn := range w.planWarnings() {
		rs = append(rs, noteRow(toneWarn, warningText(wn)))
	}
	// The refusal to plan, once — and not the same sentence the program or the
	// id row already printed above.
	if w.Err != "" && w.Err != w.IDProblem && w.Err != w.BinaryProblem {
		rs = append(rs, noteRow(toneErr, w.Err))
	}
	return rs
}

// wizardShownExec is the Exec the preview will contain, asked of the entry
// itself rather than guessed here: editing in place can keep the file's own
// arguments, and the row has to show what survives, not a second rule.
func (m *Model) wizardShownExec(w *Wizard) string {
	if w == nil || !w.BinaryOK {
		return ""
	}
	en, err := m.wizardEntry(w, m.wizardTypes())
	if err != nil {
		return ""
	}
	return en.Exec
}

// ------------------------------------------------------------------- the editor ---

func (e *Editor) title() string { return "Edit entry — " + e.ID }

func (e *Editor) intro() string {
	return "Writes " + e.Source + " (" + e.Kind + "). Every key the form has no field for is " +
		"carried over verbatim; system directories are never written."
}

func (e *Editor) verb() string    { return "Save" }
func (e *Editor) problem() string { return entryProblem(e.Err, e.Plan) }

func (e *Editor) files() int {
	if e.Plan == nil {
		return 0
	}
	return len(e.Plan.Writes)
}

// fieldValue is the current value of one entryTextFields row, asked by the id
// the table carries — so the dialog holds no logic and the table stays the form.
func (e *Editor) fieldValue(field string) string {
	switch field {
	case "name":
		return e.Name
	case "comment":
		return e.Comment
	case "icon":
		return e.Icon
	case "exec":
		return e.Exec
	case "types":
		return e.Mimes
	case "categories":
		return e.Categories
	}
	return ""
}

func (e *Editor) rows(m *Model) []formRow {
	var rs []formRow
	if len(e.Kept) > 0 {
		rs = append(rs, noteRow(toneFaint, "kept untouched: "+strings.Join(e.Kept, " ")))
	}
	if e.Warning != "" {
		rs = append(rs, noteRow(toneErr, e.Warning))
	}
	rs = append(rs, sectionRow("The entry"))
	for _, f := range entryTextFields {
		browse := ""
		if f.id == "icon" {
			browse = browseIcon
		}
		id := f.id
		rs = append(rs, textRow(id, f.label, e.fieldValue(id), f.hint, browse,
			func(s string) { m.EditorSet(id, s) }))
	}
	for _, f := range entryBoolFields {
		id := f.id
		rs = append(rs, checkRow(id, f.label, e.boolField(id), func(on bool) { m.EditorSetBool(id, on) }))
	}
	rs = append(rs, sectionRow("Preview"))
	if e.PlanText != "" {
		rs = append(rs, formRow{Kind: rowPreview, Value: e.PlanText})
	}
	if e.Err != "" {
		rs = append(rs, noteRow(toneErr, e.Err))
	}
	return rs
}

// --------------------------------------------------------------- the options ---

// wizardOptionRows are the three choices a register plan can carry: the
// [Added Associations] list, the Xfce helper and the shadow registry. They come
// BEFORE the preview, because a plan warning that says "an option above can fix
// this" has to be able to point above. The editor has none of them: its plan
// writes the entry and the index, and touches no registry line.
func (m *Model) wizardOptionRows(w *Wizard) []formRow {
	rs := []formRow{sectionRow("Options and preview")}
	rs = append(rs, checkRow("addAssoc", m.AddAssocLabel(), w.AddAssoc,
		func(on bool) { m.WizardSetAddAssoc(on) }))
	if m.XfceAvailable() && w.XfceRole != "" {
		rs = append(rs, checkRow("xfce", "…also set as Xfce "+m.roleTable().Label(w.XfceRole)+" (helpers.rc + a helper file, F11)",
			w.XfceHelper, func(on bool) { m.WizardSetXfceHelper(on) }))
	}
	if sh := m.ShadowCaption(); sh != "" {
		rs = append(rs, checkRow("shadow", sh, w.AlsoShadow,
			func(on bool) { m.WizardSetAlsoShadow(on) }))
	}
	return rs
}

// entryProblem is the one rule behind both cards' apply button: a refusal is
// the sentence the plan build came up with, and a plan that was never built is
// "nothing to write" — the button is painted grey rather than hidden, because a
// control that vanishes reads as "the tool cannot do that at all".
func entryProblem(err string, p *mimeapps.Plan) string {
	if err != "" {
		return err
	}
	if p == nil {
		return "There is nothing to write yet."
	}
	return ""
}

// warningText is one plan warning as a sentence, the fixable hint included. It
// is the same sentence the plan-preview card prints, so a warning reads the same
// wherever it lands.
func warningText(w mimeapps.Warning) string {
	if w.Fixable {
		return strings.TrimSpace(w.Msg) + " — an option above can fix this"
	}
	return strings.TrimSpace(w.Msg)
}
