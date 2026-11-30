package ui

// The register wizard, the structured entry editor (Q2/Q3) and the removal of
// a local entry. Plain data + decisions, no gioui.org: a test drives every
// step below and asserts the plan, the preview text and the status line.
//
// Nothing is written by any Set*/Next* call. Each of the three flows builds a
// mimeapps.Plan and only Apply touches the disk, in the commitment order of
// §5.4: .desktop → mimeinfo.cache → mimeapps.list → helpers.rc / helper file.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"zen-def/internal/desktop"
	"zen-def/internal/mime"
	"zen-def/internal/mimeapps"
	"zen-def/internal/xdg"
)

// ---------------------------------------------------------------- the wizard ---

// Wizard is the register-an-app dialog's whole state (§5.5's four steps).
type Wizard struct {
	Step int // 1 binary · 2 name+icon · 3 types · 4 preview

	// The binary step: the program.
	Binary        string
	BinaryProblem string // why the binary is not usable, "" when it is
	BinaryOK      bool
	ID            string // the id we will write
	IDEdited      bool   // the user typed one: stop re-suggesting
	IDProblem     string
	Collision     string // the warning about an existing entry with this id
	ExistingUser  string // the USER entry we would edit in place (path), "" none
	EditExisting  bool   // Q2's default: keep the hand-made file, edit it

	// The name-and-icon step.
	Name string
	// Icon is the Icon= value we will write ("" = no icon). IconMode says how it
	// was arrived at: "guess" is the untouched automatic choice, "file" an
	// absolute path the user chose (a candidate row or the browser), "theme" a
	// name they typed, "none" the letter badge. Only "guess" is ever overwritten
	// when the binary changes: a choice the user made survives (F13).
	Icon        string
	IconMode    string
	IconGuesses []string // GuessIcon candidates (F13): files first, theme name last
	IconNote    string

	// The types step.
	Roles      map[mime.Role]bool
	OtherTypes string

	// The preview step: the checkboxes and the plan.
	AddAssoc   bool
	XfceHelper bool
	XfceRole   mime.Role
	AlsoShadow bool
	Plan       *mimeapps.Plan
	PlanText   string
	Err        string
}

// planWarnings is the open plan's warning list, for the dialog.
func (w *Wizard) planWarnings() []mimeapps.Warning {
	if w == nil || w.Plan == nil {
		return nil
	}
	return w.Plan.Warnings
}

// BeginWizard opens the register dialog on step 1 with an empty form.
func (m *Model) BeginWizard() {
	if m.bodyBlocked() {
		return // one dialog at a time; a dimmed control still has a hit area (MED 6)
	}
	m.wizard = &Wizard{
		Step:       1,
		IconMode:   "guess",
		Roles:      map[mime.Role]bool{},
		AddAssoc:   m.addAssoc,
		AlsoShadow: m.alsoShadow,
	}
	m.wizardRefresh()
}

// WizardData is the open wizard, nil when it is closed.
func (m *Model) WizardData() *Wizard { return m.wizard }

// wizardBinary is step 1's answer ("" when the wizard is closed): the field the
// program chooser starts from, and the icon chooser's fallback.
func (m *Model) wizardBinary() string {
	if w := m.wizard; w != nil {
		return w.Binary
	}
	return ""
}

// WizardCancel closes the dialog. Nothing was written.
func (m *Model) WizardCancel() {
	m.BrowseClose()
	m.wizard, m.plan, m.planSet, m.planKind = nil, nil, false, planNone
	m.status = StatusLine{Kind: StatusInfo, Text: m.footer()}
}

// WizardBack steps back; from step 1 it closes the dialog.
func (m *Model) WizardBack() {
	if m.wizard == nil {
		return
	}
	if m.wizard.Step == 1 {
		m.WizardCancel()
		return
	}
	m.wizard.Step--
	m.wizardRefresh()
}

// wizardStep is one row of the wizard: its identity, the two sentences the
// card prints, and what validates before the Next button advances. The table
// below is the ONE owner of the step count — "step N of M", the footer's
// Back/Next/Confirm rule and the preview step's plan build all read it, so
// inserting a step is inserting one row, never editing six places.
type wizardStep struct {
	// id is what the dialog switches on: a name, not a bare number.
	id string
	// title completes the card caption ("step N of M: the title").
	title string
	// hint is the sentence under the caption.
	hint string
	// validate says why the step cannot be left yet (nil: the step is the
	// preview — Next does nothing there, the Confirm button applies).
	validate func(m *Model, w *Wizard) error
}

// The step identities. They are strings so a dialog, a test and the table can
// name the same step without agreeing on a number.
const (
	stepBinary  = "binary"
	stepName    = "name"
	stepTypes   = "types"
	stepPreview = "preview"
)

// wizardSteps is the register wizard, in order.
var wizardSteps = []wizardStep{
	{
		id:    stepBinary,
		title: "the program",
		hint:  "Pick the executable. zen-def only checks that the file exists and has the executable bit — it never runs it.",
		validate: func(m *Model, w *Wizard) error {
			if !w.BinaryOK {
				return fmt.Errorf("Pick an existing executable file first.")
			}
			return m.validateID(w.ID)
		},
	},
	{
		id:    stepName,
		title: "name and icon",
		hint:  "The name the menu will show, and the icon. The candidates below come from the program's own directory (F13).",
		validate: func(m *Model, w *Wizard) error {
			if strings.TrimSpace(w.Name) == "" {
				return fmt.Errorf("The application needs a name.")
			}
			return nil
		},
	},
	{
		id:    stepTypes,
		title: "which types",
		hint:  "Tick the roles this program should take over. A URL role writes %u into Exec; a file role writes %F.",
		validate: func(m *Model, w *Wizard) error {
			if len(m.wizardTypes()) == 0 {
				return fmt.Errorf("Tick at least one type, or name one under “other types”.")
			}
			return nil
		},
	},
	{
		id:    stepPreview,
		title: "preview",
		hint:  "Nothing has been written yet. This is exactly what the final button will put on disk.",
		// No validate: the preview step is left by Confirm, not by Next.
	},
}

// wizardStepAt is the step at the 1-based position n.
func wizardStepAt(n int) (wizardStep, bool) {
	if n < 1 || n > len(wizardSteps) {
		return wizardStep{}, false
	}
	return wizardSteps[n-1], true
}

// wizardStepIsPreview says whether step n is the one that builds the plan and
// offers Confirm — the dialog's "last" rule, read from the table.
func wizardStepIsPreview(n int) bool {
	st, ok := wizardStepAt(n)
	return ok && st.id == stepPreview
}

// WizardStepHeading is the wizard card's caption for step n: which step, of
// how many, called what.
func (m *Model) WizardStepHeading(n int) string {
	st, ok := wizardStepAt(n)
	if !ok {
		return "Register a portable app"
	}
	return "Register a portable app — step " + itoa(n) + " of " + itoa(len(wizardSteps)) + ": " + st.title
}

// WizardStepHint is the sentence under the card's caption.
func (m *Model) WizardStepHint(n int) string {
	st, ok := wizardStepAt(n)
	if !ok {
		return ""
	}
	return st.hint
}

// WizardNext validates the current step and advances. The last step is the
// preview: Next there does nothing, the Confirm button applies.
func (m *Model) WizardNext() error {
	w := m.wizard
	if w == nil {
		return nil
	}
	st, ok := wizardStepAt(w.Step)
	if !ok || st.validate == nil {
		return nil // the preview step (or a nonsense index): Next does nothing
	}
	if err := st.validate(m, w); err != nil {
		w.Err = err.Error()
		return err
	}
	w.Err = ""
	if w.Step < len(wizardSteps) {
		w.Step++
	}
	m.wizardRefresh()
	return nil
}

// wizardRefresh recomputes the derived content of the current step. It is the
// one place the wizard's defaults are (re)decided, so a test can call any
// setter and then read WizardData().
func (m *Model) wizardRefresh() {
	w := m.wizard
	if w == nil {
		return
	}
	w.Plan, w.PlanText, w.Err = nil, "", ""
	if wizardStepIsPreview(w.Step) {
		m.BuildWizardPlan()
	}
}

// WizardSetBinary validates a binary path and derives everything step 1 owns:
// the id, the collision warning, the existing user entry (Q2), the name, the
// icon guesses and the guessed roles.
func (m *Model) WizardSetBinary(p string) {
	w := m.wizard
	if w == nil || m.BrowseIsOpen() {
		return // the chooser is a modal over this field
	}
	w.Binary = strings.TrimSpace(p)
	w.BinaryOK, w.BinaryProblem = m.checkBinary(w.Binary)
	w.Err = w.BinaryProblem
	if !w.BinaryOK {
		return
	}
	if !w.IDEdited {
		w.ID, _ = m.suggestID(w.Binary)
	}
	w.Collision = m.idCollisionNote(w.ID)
	// The plain suggestion being taken is worth a sentence of its own: the
	// user typed "firefox" and must learn why the box now says
	// "firefox-portable" (§5.3's collision rule, made visible).
	if plain := desktop.SuggestID(w.Binary); plain != w.ID && m.byID[plain] != nil {
		where := m.byID[plain].SourcePath
		if p := m.userEntryPath(plain); p != "" {
			where = p
		}
		w.Collision = fmt.Sprintf("%s is already taken (%s), so zen-def suggested %s. Type the id yourself if you meant to shadow it.", plain, where, w.ID)
	}
	m.resolveEditTarget(w)
	if w.EditExisting {
		if w.Collision == "" {
			w.Collision = "A user entry already points at this binary: " + w.ID + " — editing it in place keeps everything zen-def did not write (Q2)."
		}
		// Step 2 starts from what the hand-made file SAYS, not from a prettier
		// guess at the binary's name: editing in place means the entry keeps
		// its own identity unless the user changes it.
		if w.Name == "" || w.Name == prettyName(w.Binary) {
			if en, err := desktop.ReadEntryIn(m.env, w.ExistingUser); err == nil && en.Name != "" {
				w.Name = en.Name
			}
		}
	} else if w.Collision == "" {
		w.Collision = m.idCollisionNote(w.ID)
	}
	if w.Name == "" {
		w.Name = prettyName(w.Binary)
	}
	w.IconGuesses = desktop.GuessIcon(m.env, w.Binary)
	if w.IconMode == "guess" {
		w.Icon = m.guessedIcon(w.IconGuesses)
	}
	if len(w.Roles) == 0 {
		w.Roles = m.guessRoles(w.Binary, m.categoriesFor(w.Roles))
	}
}

// checkBinary answers "is this a file we can register?" — existence plus the
// executable bit (plan §5.5 step 1). It never runs the binary.
//
// Under ZENDEF_ROOT the rooted path is tried first and the logical one second:
// a fixture demo must still be able to register a real program on the host (the
// §1 user story's portable browser lives outside any scratch root), which is
// also what makes F32's "fixture view" honest — the entry we write names the
// path the *session* will execute, not the fixture's copy.
func (m *Model) checkBinary(p string) (bool, string) {
	if p == "" {
		return false, "Type or browse to the program's path."
	}
	if !filepath.IsAbs(p) {
		return false, "The path must be absolute: " + p
	}
	logical := filepath.Clean(p)
	fi, err := os.Stat(m.env.ResolvePath(logical))
	if err != nil {
		fi, err = os.Stat(logical)
	}
	if err != nil {
		return false, "No such file: " + logical
	}
	if fi.IsDir() {
		return false, logical + " is a directory, not a program"
	}
	if !fi.Mode().IsRegular() {
		return false, logical + " is not a regular file"
	}
	if fi.Mode().Perm()&0o111 == 0 {
		return false, logical + " exists but is not executable (mode " + fi.Mode().Perm().String() + ")"
	}
	return true, ""
}

// validateID is the wizard's answer, and it IS desktop.IsID: the strict
// writing rule RenderEntry applies, so an id this dialog accepts can never be
// refused on the way to the disk the way it used to be, when the wizard, the
// renderer and the registry reader each typed a charset of their own and no
// two agreed. The one extra rule is zen-def's own and not the spec's: a
// leading dot makes the file hidden, which no menu will ever show.
func (m *Model) validateID(id string) error {
	if id == "" {
		return fmt.Errorf("the entry needs an id, e.g. firefox.desktop")
	}
	if !strings.HasSuffix(id, desktop.EntrySuffix) {
		return fmt.Errorf("the id must end in %s: %s", desktop.EntrySuffix, id)
	}
	if strings.HasPrefix(id, ".") {
		return fmt.Errorf("%q would be a hidden file, which no menu shows", id)
	}
	if !desktop.IsID(id) {
		return fmt.Errorf("%q is not a desktop id: letters, digits, '.', '-' and '_', with no path separator", id)
	}
	return nil
}

// suggestID is desktop.SuggestIDIn over every installed id, so a fresh
// "firefox.desktop" never overwrites the system's Firefox (plan §5.3).
func (m *Model) suggestID(binary string) (string, []string) {
	taken := map[string]bool{}
	for _, a := range m.apps {
		taken[a.ID] = true
	}
	id := desktop.SuggestIDIn(binary, taken)
	plain := desktop.SuggestID(binary)
	var list []string
	if plain != id {
		list = append(list, plain)
	}
	return id, append(list, id)
}

// idCollisionNote is step 1's collision warning: the id exists, and where.
func (m *Model) idCollisionNote(id string) string {
	if id == "" {
		return ""
	}
	a := m.byID[id]
	if a == nil {
		return ""
	}
	kind := "a system entry"
	if a.Origin == xdg.LayerUserApps {
		kind = "an entry in your own applications directory"
	}
	if p := m.userEntryPath(id); p != "" {
		return fmt.Sprintf("%s already exists (%s). The default is to EDIT it in place, so the keys zen-def did not write survive (Q2).", id, p)
	}
	return fmt.Sprintf("%s already exists as %s (%s). Writing this id creates a user entry that SHADOWS it — the system file is never touched.", id, kind, a.SourcePath)
}

// resolveEditTarget answers Q2's question for the current step-1 state: which
// existing user entry, if any, is this wizard editing in place? Every step-1
// setter calls it, so the id, the "edit in place" checkbox and the path about
// to be written cannot disagree (review HIGH 2: setting the binary and then
// typing an id used to leave EditExisting pointing at the previous file, which
// wrote the merged hand-made entry out under a NEW name and left the original
// behind — and the other order overwrote the hand-made file with a canonical
// rendering, losing keys zen-def never wrote).
func (m *Model) resolveEditTarget(w *Wizard) {
	w.ExistingUser, w.EditExisting = "", false
	if w.ID == "" {
		return
	}
	if p := m.userEntryPath(w.ID); p != "" {
		w.ExistingUser, w.EditExisting = p, true
		return
	}
	owner := m.binaryOwner(w.Binary)
	if owner == "" || owner == w.ID {
		return
	}
	if !w.IDEdited {
		// The entry that already runs this binary IS the thing to edit, so its
		// id is adopted: writing the merged result under a new id would leave
		// the hand-made file behind with a copy of itself.
		w.ID = owner
		w.ExistingUser, w.EditExisting = m.userEntryPath(owner), true
		return
	}
	// The user chose another id on purpose. The existing entry is then NOT
	// touched, which has to be said out loud rather than implied.
	w.Collision = w.ID + " is a new entry; " + owner + " already runs this binary and stays where it is until you remove it."
}

// binaryOwner is the id of an existing entry whose Argv0 is exactly this
// binary: the "this app is already registered under another name" case.
func (m *Model) binaryOwner(binary string) string {
	want := filepath.Clean(binary)
	for _, a := range m.apps {
		if a.Origin != xdg.LayerUserApps || a.Argv0 == "" {
			continue
		}
		// Under ZENDEF_ROOT the caller holds a rooted path while the entry
		// spells the logical one, so compare both forms (production: identical).
		for _, cand := range []string{a.Argv0, m.env.ResolvePath(a.Argv0)} {
			if filepath.Clean(cand) == want {
				return a.ID
			}
		}
	}
	return ""
}

// guessedIcon is the first candidate that is a real file (F13); the theme-name
// guess is last, and "" means the letter badge.
func (m *Model) guessedIcon(cands []string) string {
	for _, c := range cands {
		if strings.HasPrefix(c, "/") || filepath.IsAbs(c) {
			return c
		}
	}
	if len(cands) > 0 {
		return cands[len(cands)-1]
	}
	return ""
}

// WizardSetID is the id field. Typing it stops the automatic suggestion.
func (m *Model) WizardSetID(id string) {
	w := m.wizard
	if w == nil || m.BrowseIsOpen() {
		return // the chooser is a modal over this field
	}
	w.ID, w.IDEdited = strings.TrimSpace(id), true
	if err := m.validateID(w.ID); err != nil {
		w.IDProblem, w.Err = err.Error(), err.Error()
		return
	}
	w.IDProblem, w.Err = "", ""
	// The order of the step-1 setters must not matter: resolve the edit target
	// from scratch, then explain the result (HIGH 2).
	m.resolveEditTarget(w)
	switch {
	case w.EditExisting && filepath.Base(w.ExistingUser) == w.ID:
		w.Collision = "Editing " + w.ID + " in place: keys zen-def did not write survive (Q2)."
	case w.Collision == "":
		w.Collision = m.idCollisionNote(w.ID)
	}
	if w.EditExisting && (w.Name == "" || w.Name == prettyName(w.Binary)) {
		if en, err := desktop.ReadEntryIn(m.env, w.ExistingUser); err == nil && en.Name != "" {
			w.Name = en.Name
		}
	}
}

// WizardSetName is the name field.
func (m *Model) WizardSetName(s string) {
	if m.wizard == nil || m.BrowseIsOpen() {
		return // the chooser is a modal over this field
	}
	m.wizard.Name = s
}

// WizardSetIcon is the ONE way an icon value changes: typed in step 2's field,
// clicked in the candidate list, or picked in the path chooser. What the value
// IS — an icon file or a theme name — is `iconModeFor`'s answer, so no caller
// has to know the rule and none can get it wrong.
func (m *Model) WizardSetIcon(value string) {
	w := m.wizard
	if w == nil || m.BrowseIsOpen() {
		return // the chooser is a modal above this field
	}
	w.Icon = strings.TrimSpace(value)
	if w.Icon == "" {
		// An emptied field is "no icon" by any other name, so the checkbox, the
		// note and the plan all say the same thing.
		w.IconMode, w.IconNote = "none", "no icon: the app gets a letter badge"
		return
	}
	w.IconMode = iconModeFor(w.Icon)
	if w.IconMode == "theme" {
		w.IconNote = "theme name: zen-def writes Icon=" + w.Icon + " and does not resolve it"
	} else {
		w.IconNote = "icon file: zen-def writes Icon=" + w.Icon + " as it stands"
	}
}

// WizardPickIconGuess is a click on one of step 2's candidate rows, named by
// its INDEX: the row that was clicked becomes the icon. Every row used to
// select candidate #1, which made the highlight look dead and every other icon
// unreachable.
func (m *Model) WizardPickIconGuess(i int) {
	w := m.wizard
	if w == nil || i < 0 || i >= len(w.IconGuesses) {
		return
	}
	m.WizardSetIcon(w.IconGuesses[i])
}

// WizardNoIcon is step 2's checkbox: on takes the icon away, off puts the
// automatic guess back (and says so when there is nothing to guess).
func (m *Model) WizardNoIcon(on bool) {
	w := m.wizard
	if w == nil || m.BrowseIsOpen() {
		return
	}
	if on {
		w.Icon, w.IconMode = "", "none"
		w.IconNote = "no icon: the app gets a letter badge"
		return
	}
	// Back to the automatic choice: the state step 1 left behind, note included,
	// and still a "guess", so editing the binary may improve it.
	w.IconMode, w.IconNote = "guess", ""
	w.Icon = m.guessedIcon(w.IconGuesses)
}

// iconModeFor is what one icon value IS: an absolute path names a file, and
// anything else names a theme icon. GuessIcon's last candidate — the bare
// program name — is therefore a theme name, which is exactly what it offers.
func iconModeFor(value string) string {
	if filepath.IsAbs(strings.TrimSpace(value)) {
		return "file"
	}
	return "theme"
}

// WizardToggleRole ticks one of step 3's role checkboxes.
func (m *Model) WizardToggleRole(r mime.Role, on bool) {
	w := m.wizard
	if w == nil {
		return
	}
	if w.Roles == nil {
		w.Roles = map[mime.Role]bool{}
	}
	w.Roles[r] = on
}

// WizardSetOtherTypes is step 3's free-text field.
func (m *Model) WizardSetOtherTypes(s string) {
	if m.wizard != nil && !m.BrowseIsOpen() {
		m.wizard.OtherTypes = s
	}
}

// WizardSetEditExisting is Q2's choice: keep and edit the hand-made user
// entry, or write a canonical one.
func (m *Model) WizardSetEditExisting(on bool) {
	if m.wizard != nil {
		m.wizard.EditExisting = on
	}
}

// WizardSetAddAssoc / WizardSetXfceHelper / WizardSetAlsoShadow are step 4's
// checkboxes. The Xfce one only exists when the session is Xfce (F11, D8).
func (m *Model) WizardSetAddAssoc(on bool) {
	if m.wizard != nil {
		m.wizard.AddAssoc = on
		m.BuildWizardPlan()
	}
}

func (m *Model) WizardSetXfceHelper(on bool) {
	if m.wizard != nil {
		m.wizard.XfceHelper = on
		m.BuildWizardPlan()
	}
}

func (m *Model) WizardSetAlsoShadow(on bool) {
	if m.wizard != nil {
		m.wizard.AlsoShadow = on
		m.BuildWizardPlan()
	}
}

// XfceAvailable reports whether the session is an Xfce one, which is the only
// case the helper checkbox may appear in (F11).
func (m *Model) XfceAvailable() bool {
	for _, d := range m.env.CurrentDesktop {
		if strings.EqualFold(d, "XFCE") {
			return true
		}
	}
	return false
}

// wizardTypes is step 3's answer: the role types plus the free-text ones,
// normalised, deduplicated, in a stable order.
func (m *Model) wizardTypes() []mime.Type {
	w := m.wizard
	if w == nil {
		return nil
	}
	seen := map[mime.Type]bool{}
	var out []mime.Type
	add := func(t mime.Type) {
		// Canonical first: the wizard writes the key a consumer will ask with
		// on this machine, not the spelling the bundle happened to ship.
		n := m.db.Canonical(t)
		if n == "" || seen[n] {
			return
		}
		seen[n] = true
		out = append(out, n)
	}
	for _, d := range m.roleTable().Rows() {
		if !w.Roles[d.Role] {
			continue
		}
		for _, t := range d.Types {
			add(t)
		}
	}
	for _, t := range parseTypeList(w.OtherTypes) {
		add(t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// WizardTypes is the type list the wizard will declare and default.
func (m *Model) WizardTypes() []mime.Type { return m.wizardTypes() }

// WizardTypeNote explains the free-text field's verdict, including the F9 case
// (a type shared-mime-info has never heard of is still writable).
func (m *Model) WizardTypeNote() string {
	w := m.wizard
	if w == nil {
		return ""
	}
	var unknown []string
	for _, t := range m.wizardTypes() {
		if m.db != nil && m.db.Status(t) == mime.UnknownToSystem {
			unknown = append(unknown, string(t))
		}
	}
	if len(unknown) == 0 {
		return ""
	}
	return strings.Join(unknown, ", ") + " is/are not in the system database — that is allowed (x-scheme-handler/* never is, F9); zen-def writes them anyway."
}

// parseTypeList reads a user-typed list of MIME types.
func parseTypeList(s string) []mime.Type {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ';' || r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	out := make([]mime.Type, 0, len(fields))
	for _, f := range fields {
		t := mime.Normalize(mime.Type(f))
		if !strings.Contains(string(t), "/") || strings.ContainsAny(string(t), " \t") {
			continue
		}
		out = append(out, t)
	}
	return out
}

// categoriesFor is the Categories= value implied by the ticked roles: every
// row's Categories column, in table order, de-duplicated. It feeds the
// icon/role guessing and is what a newly registered entry gets written
// (§1's example), so a row the settings file invented contributes exactly the
// categories the file named — and nothing the eight Go switches used to guess.
// The offered rows only: a disabled row has no checkbox in step 3, so it can
// never be ticked and must not sneak categories into the entry.
func (m *Model) categoriesFor(roles map[mime.Role]bool) string {
	if len(roles) == 0 {
		return ""
	}
	var cs []string
	add := func(c string) {
		for _, have := range cs {
			if have == c {
				return
			}
		}
		cs = append(cs, c)
	}
	for _, d := range m.roleTable().Rows() {
		if !roles[d.Role] {
			continue
		}
		for _, c := range d.Categories {
			add(c)
		}
	}
	return strings.Join(cs, ";")
}

// roleForWizard is the role the Xfce helper would be written for: the first
// ticked row whose Xfce column names a helpers.rc category (F11 covers only
// WebBrowser and MailReader, and today only the built-in table says so — a row
// from the settings file may name another, and zen-def will write that key).
func (m *Model) roleForWizard(roles map[mime.Role]bool) mime.Role {
	for _, d := range m.roleTable().Rows() {
		if d.Xfce != "" && roles[d.Role] {
			return d.Role
		}
	}
	return ""
}

// guessRoles is step 3's pre-tick: the binary's name matched against the table's
// Guess column, then the guessed categories matched against its Categories
// column. Each signal picks ONE row per match — the first row in table order
// that claims the name or the category — because a tick adds a whole bundle of
// defaults to the entry, and "AudioVideo" naming both the video and the audio
// row would tick two things the user then has to untick.
func (m *Model) guessRoles(binary, categories string) map[mime.Role]bool {
	out := map[mime.Role]bool{}
	rows := m.roleTable().Rows()
	n := strings.ToLower(filepath.Base(filepath.Clean(binary)))
	for _, d := range rows {
		for _, g := range d.Guess {
			if g != "" && strings.Contains(n, strings.ToLower(g)) {
				out[d.Role] = true
				return out
			}
		}
	}
	for _, c := range strings.Split(categories, ";") {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		for _, d := range rows {
			if roleListsCategory(d, c) {
				out[d.Role] = true
				break // one row per category, in table order
			}
		}
	}
	return out
}

// roleListsCategory reports whether a row writes or hints this XDG category.
func roleListsCategory(d mime.RoleDef, c string) bool {
	for _, dc := range d.Categories {
		if strings.EqualFold(dc, c) {
			return true
		}
	}
	return false
}

// prettyName is the plan's "de-dasherised basename": firefox-portable →
// "Firefox Portable".
func prettyName(binary string) string {
	s := strings.TrimSuffix(filepath.Base(filepath.Clean(binary)), desktop.EntrySuffix)
	s = strings.NewReplacer("-", " ", "_", " ", ".", " ").Replace(s)
	out := strings.Fields(s)
	for i, w := range out {
		r := []rune(w)
		if len(r) > 0 {
			out[i] = strings.ToUpper(string(r[0])) + string(r[1:])
		}
	}
	if len(out) == 0 {
		return "Application"
	}
	return strings.Join(out, " ")
}

// BuildWizardPlan is step 4: the exact bytes, in the commitment order, and the
// text the dialog prints. It is called by Next(3→4) and by every checkbox, and
// it writes nothing.
func (m *Model) BuildWizardPlan() {
	w := m.wizard
	if w == nil || !w.BinaryOK {
		return
	}
	w.Plan, w.PlanText, w.Err = nil, "", ""
	if err := m.validateID(w.ID); err != nil {
		w.Err = err.Error()
		return
	}
	types := m.wizardTypes()
	if len(types) == 0 {
		w.Err = "Tick at least one type."
		return
	}
	en, err := m.wizardEntry(w, types)
	if err != nil {
		w.Err = err.Error()
		return
	}
	bytes, err := desktop.RenderEntry(en)
	if err != nil {
		w.Err = err.Error()
		return
	}

	var ws []mimeapps.Write
	var ops []mimeapps.Op
	var text strings.Builder

	// 1. the .desktop entry. Editing in place means the file that is already
	// there, never a second name for one binary (HIGH 2's guard: resolveEditTarget
	// keeps ID and ExistingUser in step, and this refuses if they ever part).
	if w.EditExisting && filepath.Base(w.ExistingUser) != w.ID {
		w.Err = "the id (" + w.ID + ") and the entry selected for editing (" + filepath.Base(w.ExistingUser) + ") disagree; set them to the same value"
		return
	}
	path := filepath.Join(m.userAppsDir(), w.ID)
	if w.EditExisting && w.ExistingUser != "" {
		path = w.ExistingUser
	}
	d, err := mimeapps.Missing(path, 0)
	if err != nil {
		w.Err = fmt.Sprintf("%s: %v", path, err)
		return
	}
	ws = append(ws, mimeapps.Write{Path: path, Bytes: bytes, BaseHash: d.Hash()})
	had := oldMimes(path)
	ops = append(ops, mimeapps.Op{Path: path, Group: "Desktop Entry", Key: "MimeType",
		Old: strings.Join(toStrings(had), ";"), New: strings.Join(toStrings(types), ";"), Kind: mimeapps.OpSet})
	fmt.Fprintf(&text, "1. WRITE %s\n%s\n", path, string(bytes))

	// 2. the desktop database (F19: without it no consumer sees the entry).
	cw, err := m.cacheWrite(map[string][]mime.Type{w.ID: en.Mimes}, nil)
	if err != nil {
		w.Err = err.Error()
		return
	}
	if cw.Path != "" {
		ws = append(ws, cw)
		ops = append(ops, mimeapps.Op{Path: cw.Path, Group: "MIME Cache", Key: "(regenerated)", Kind: mimeapps.OpSet,
			Old: fmt.Sprintf("%d line(s)", m.cacheLineCount(cw.Path)), New: fmt.Sprintf("%d line(s)", strings.Count(string(cw.Bytes), "\n")-1)})
		fmt.Fprintf(&text, "\n2. WRITE %s\n%s", cw.Path, string(cw.Bytes))
	}

	// 3. the registry: every declared type in ONE plan (one write per file).
	id := w.ID
	doc, err := m.doc()
	if err != nil {
		w.Err = err.Error()
		return
	}
	opts := m.options()
	opts.AddAssoc = w.AddAssoc
	opts.AlsoWriteShadow = w.AlsoShadow
	items := make([]mimeapps.Assignment, 0, len(types))
	for _, t := range types {
		items = append(items, mimeapps.Assignment{Type: t, ID: id})
	}
	rp, err := mimeapps.PlanSetDefaults(m.env, doc, items, opts)
	if err != nil {
		w.Err = err.Error()
		return
	}
	ws = append(ws, rp.Writes...)
	ops = append(ops, rp.Ops...)
	if len(rp.Ops) > 0 {
		fmt.Fprintf(&text, "\n3. WRITE %s\n%s\n", doc.Path, rp.Preview())
	} else {
		fmt.Fprintf(&text, "\n3. %s already says this — nothing to write\n", doc.Path)
	}

	// 4. the Xfce helper, only when the session is Xfce and it was ticked.
	w.XfceRole = m.roleForWizard(w.Roles)
	if w.XfceHelper && m.XfceAvailable() && w.XfceRole != "" {
		hw, hpath, label, err := m.helperWrites(w, en)
		if err != nil {
			w.Err = err.Error()
			return
		}
		ws = append(ws, hw...)
		ops = append(ops, mimeapps.Op{Path: hpath, Group: "Xfce helper", Key: label, Kind: mimeapps.OpSet})
		fmt.Fprintf(&text, "\n4. WRITE %s\n   and %s → %s\n", hpath,
			m.env.XfceHelpersRC(), label)
	}

	p := mimeapps.NewPlan(m.env, m.hints(), m.headlineType(types), ws, ops...)
	for _, t := range types {
		if m.db != nil && m.db.Status(t) == mime.UnknownToSystem {
			p.AddWarn(mimeapps.Warning{Code: mimeapps.WarnNotInDB,
				Msg: fmt.Sprintf("%s is not in the system database — it is still written and readable (F9)", t)})
		}
	}
	// The same question wizardEntry asked when it picked the field code: the
	// WHOLE selection goes into ONE Exec, so the union of the types decides
	// (WantsAny), and the token-exact HasFieldCode decides what an Exec takes
	// (A1: WantsURLs(types[0]) plus strings.Contains used to disagree with the
	// catalog badge and with the code the wizard had just written).
	if m.mimeWantsAny(types) && !desktop.HasFieldCode(en.Exec, "%u", "%U") {
		p.AddWarn(mimeapps.Warning{Code: mimeapps.WarnNoFieldCode,
			Msg: "Exec has no %u, so a URL would not reach the program (D9)."})
	}
	for _, wn := range rp.Warnings {
		p.AddWarn(wn)
	}
	w.Plan = p
	w.PlanText = text.String()
	m.plan, m.planSet, m.planKind = p, true, planWizard
}

// headlineType is the type the receipt should speak about. The answer comes
// from the Common-tasks table (mime.RoleTable.Headline), so a bundle the
// settings file defines is described by the same rule as a shipped one and the
// headline of a role is one row of data, not a second list here. The
// MimeType= list stays alphabetical, so the bytes do not move.
func (m *Model) headlineType(types []mime.Type) mime.Type {
	return m.roleTable().Headline(types)
}

// helperWrites is F11's pair: the helper .desktop in $DataHome/xfce4/helpers
// plus the one line in $ConfigHome/xfce4/helpers.rc.
func (m *Model) helperWrites(w *Wizard, en desktop.Entry) ([]mimeapps.Write, string, string, error) {
	d, ok := m.roleTable().Def(w.XfceRole)
	if !ok || d.Xfce == "" {
		return nil, "", "", fmt.Errorf("no Xfce helper for %q: its role row names no helpers.rc category", w.XfceRole)
	}
	cat := d.Xfce
	// The file name, the helpers.rc value and the entry's Name= are one string:
	// desktop.XfceHelperName owns the "custom-" prefix.
	name := desktop.XfceHelperName(cat)
	helperID := name + desktop.EntrySuffix
	dir := m.env.XfceHelperDir()
	hpath := filepath.Join(dir, helperID)
	// Both X-XFCE keys name the SAME command, which is the path the entry's Exec
	// runs: resolving one and not the other made the two keys disagree under
	// ZENDEF_ROOT (review LOW 3). In production the values are identical anyway.
	execPlain := w.Binary
	b, err := desktop.RenderXfceHelper(m.env, cat, helperID, en.Exec, execPlain, en.Icon, en.Name)
	if err != nil {
		return nil, "", "", err
	}
	hd, err := mimeapps.Missing(hpath, 0)
	if err != nil {
		return nil, "", "", err
	}
	rc := m.env.XfceHelpersRC()
	kw, err := mimeapps.PatchKV(rc, cat, name)
	if err != nil {
		return nil, "", "", err
	}
	return []mimeapps.Write{{Path: hpath, Bytes: b, BaseHash: hd.Hash()}, kw}, hpath, cat + "=" + name, nil
}

// wizardEntry is the entry the wizard writes: a fresh canonical one, or the
// existing user entry with these fields replaced (Q2).
func (m *Model) wizardEntry(w *Wizard, types []mime.Type) (desktop.Entry, error) {
	code := "%F"
	if m.mimeWantsAny(types) {
		code = "%u"
	}
	binary := filepath.Clean(w.Binary)
	exec := desktop.BuildExec(binary, code)

	if w.EditExisting && w.ExistingUser != "" {
		en, err := desktop.ReadEntryIn(m.env, w.ExistingUser)
		if err != nil {
			return en, fmt.Errorf("reading %s: %w", w.ExistingUser, err)
		}
		if len(en.Unrepresentable) > 0 {
			return en, fmt.Errorf("%s holds %s, which zen-def would have to invent or drop. Cancel, and edit the file by hand — zen-def will not rewrite it and lose it (F35).",
				w.ExistingUser, strings.Join(en.Unrepresentable, "; "))
		}
		en.ID = w.ID
		en.Name = strings.TrimSpace(w.Name)
		en.Icon = strings.TrimSpace(w.Icon)
		en.Mimes = mergeTypes(en.Mimes, types)
		if cats := m.categoriesFor(w.Roles); cats != "" {
			en.Categories = strings.Split(strings.Trim(cats, ";"), ";")
		}
		// The point of the wizard is a working Exec: replace it, but keep the
		// user's own arguments when the binary is unchanged.
		if en.Exec == "" || sameBinary(en.Exec, binary) || !strings.Contains(en.Exec, "%") {
			en.Exec = exec
		}
		if en.Keys == nil {
			en.Keys = map[string]string{}
		}
		en.Keys["Exec"] = en.Exec
		en.Keys["Name"] = en.Name
		en.Keys["Icon"] = en.Icon
		en.Keys["MimeType"] = strings.Join(toStrings(en.Mimes), ";") + ";"
		if cats := m.categoriesFor(w.Roles); cats != "" {
			en.Keys["Categories"] = cats + ";"
		}
		if en.Type == "" {
			en.Type = desktop.TypeApplication
			en.Keys["Type"] = en.Type
		}
		return en, nil
	}

	return desktop.Entry{
		ID:         w.ID,
		Name:       strings.TrimSpace(w.Name),
		Icon:       strings.TrimSpace(w.Icon),
		Exec:       exec,
		Mimes:      types,
		Categories: splitListCI(m.categoriesFor(w.Roles)),
		Type:       desktop.TypeApplication,
	}, nil
}

// sameBinary reports whether an Exec template starts at this very binary.
func sameBinary(exec, binary string) bool {
	toks := strings.Fields(exec)
	if len(toks) == 0 {
		return false
	}
	return strings.Trim(toks[0], `"'`) == binary
}

// mimeWantsAny reports whether any of the types receives a URL, which is the
// question the wizard asks about the ONE Exec line it is about to write for a
// whole selection.
func (m *Model) mimeWantsAny(types []mime.Type) bool {
	return m.roleTable().WantsAny(types)
}

// mergeTypes is the union of what the entry declares and what the wizard
// ticks: editing in place must never drop a type the user had already put in.
func mergeTypes(have, add []mime.Type) []mime.Type {
	out := append([]mime.Type(nil), have...)
	for _, t := range add {
		n := mime.Normalize(t)
		found := false
		for _, h := range out {
			if mime.Normalize(h) == n {
				found = true
				break
			}
		}
		if !found {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// splitListCI splits a ";"-list, trimming spaces and empties.
func splitListCI(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ";") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// oldMimes is the MimeType= an existing file declares, for the diff line.
func oldMimes(path string) []mime.Type {
	en, err := desktop.ReadEntryIn(xdg.Load(), path)
	if err != nil {
		return nil
	}
	return en.Mimes
}

// WizardApply is step 4's final button: one ApplyAll, then the honest status
// line from the receipt (§5.5).
func (m *Model) WizardApply() error {
	w := m.wizard
	if w == nil {
		return fmt.Errorf("the wizard is not open")
	}
	if w.Plan == nil {
		m.BuildWizardPlan()
	}
	if w.Plan == nil {
		err := fmt.Errorf("%s", orEmpty(w.Err, "the wizard has nothing to write"))
		m.status = StatusLine{Kind: StatusError, Text: err.Error()}
		return err
	}
	m.BrowseClose() // and the chooser that may be sitting on top of it
	m.wizard = nil  // the dialog goes away whether or not the write works
	return m.applyPlan(w.Plan)
}

// ------------------------------------------------------------------ the edit ---

// Editor is the structured entry editor (Q3): the same fields as the wizard,
// pre-filled from the user's entry, and no raw text box.
type Editor struct {
	ID                          string
	Source                      string // the file that will be written
	Kind                        string // "user entry" · "system entry (a user copy will be written)"
	Name                        string
	Icon                        string
	Exec                        string
	Mimes                       string // the ";"-list, editable as text
	Categories                  string
	Terminal, NoDisplay, Hidden bool

	Kept     []string // what the edit carries over untouched (X- keys, groups…)
	Warning  string   // the F35 refusal, when the entry cannot be represented
	Plan     *mimeapps.Plan
	PlanText string
	Err      string
	base     desktop.Entry
}

// BeginEdit opens the editor on one installed id.
func (m *Model) BeginEdit(id string) error {
	if m.bodyBlocked() {
		return fmt.Errorf("a dialog is already open")
	}
	a := m.byID[id]
	if a == nil {
		return fmt.Errorf("%s is not in the catalog", id)
	}
	en := m.sourceEntry(a)
	e := &Editor{
		ID:         id,
		Kind:       "system entry (a user copy will be written)",
		Source:     filepath.Join(m.userAppsDir(), id),
		Name:       en.Name,
		Icon:       en.Icon,
		Exec:       en.Exec,
		Mimes:      strings.Join(toStrings(en.Mimes), ";"),
		Categories: strings.Join(en.Categories, ";"),
		Terminal:   en.Terminal,
		NoDisplay:  en.NoDisplay,
		Hidden:     en.Hidden,
		base:       en,
	}
	if p := m.userEntryPath(id); p != "" {
		e.Kind, e.Source = "user entry", p
	}
	// Every key the form has no field for is carried over, and said out loud:
	// the field set is desktop.EditedKeys(), the key table's Edited column, so
	// a key the editor does not touch (Comment, GenericName, Type, …) can never
	// be silently missing from the "kept untouched" line again.
	for k := range en.Keys {
		if !desktop.IsEdited(k) {
			e.Kept = append(e.Kept, k)
		}
	}
	sort.Strings(e.Kept)
	if len(en.Unrepresentable) > 0 {
		e.Warning = fmt.Sprintf("%s holds %s. zen-def refuses to rewrite it, because the result would LOSE those bytes (F35). Edit the file in a text editor instead.",
			e.Source, strings.Join(en.Unrepresentable, "; "))
	}
	for _, g := range en.Extra {
		e.Kept = append(e.Kept, "["+g.Name+"]")
	}
	m.editor = e
	m.BuildEditPlan()
	return nil
}

// EditorData is the open editor, nil when closed.
func (m *Model) EditorData() *Editor { return m.editor }

// EditorCancel closes the editor without writing.
func (m *Model) EditorCancel() {
	m.editor, m.plan, m.planSet, m.planKind = nil, nil, false, planNone
	m.status = StatusLine{Kind: StatusInfo, Text: m.footer()}
}

// EditorSet changes one field. The switch is by name so the Layout file holds
// no logic.
func (m *Model) EditorSet(field, value string) {
	e := m.editor
	if e == nil {
		return
	}
	switch field {
	case "name":
		e.Name = value
	case "icon":
		e.Icon = value
	case "exec":
		e.Exec = value
	case "types":
		e.Mimes = value
	case "categories":
		e.Categories = value
	}
	m.BuildEditPlan()
}

// EditorSetBool is the same for the three booleans.
func (m *Model) EditorSetBool(field string, on bool) {
	e := m.editor
	if e == nil {
		return
	}
	switch field {
	case "terminal":
		e.Terminal = on
	case "nodisplay":
		e.NoDisplay = on
	case "hidden":
		e.Hidden = on
	}
	m.BuildEditPlan()
}

// boolField is the current value of one editorBoolFields row, asked by the
// field id the table carries (the dialog owns no logic of its own).
func (e *Editor) boolField(field string) bool {
	switch field {
	case "terminal":
		return e.Terminal
	case "nodisplay":
		return e.NoDisplay
	case "hidden":
		return e.Hidden
	}
	return false
}

// BuildEditPlan renders what the editor currently says. The save is
// RenderEntry of the MERGED entry, so keys the form has no field for survive.
func (m *Model) BuildEditPlan() {
	e := m.editor
	if e == nil {
		return
	}
	e.Plan, e.PlanText, e.Err = nil, "", ""
	if e.Warning != "" {
		e.Err = e.Warning
		return
	}
	if err := m.validateID(e.ID); err != nil {
		e.Err = err.Error()
		return
	}
	if strings.TrimSpace(e.Name) == "" {
		e.Err = "The entry needs a Name."
		return
	}
	if strings.TrimSpace(e.Exec) == "" {
		e.Err = "The entry needs an Exec."
		return
	}
	en := e.base
	// The parse is the user's file; the form writes into a COPY of its keys, so
	// a cancelled or re-opened editor still sees the pristine values (review: a
	// field added later that has no form would otherwise read back a previous
	// attempt's edit).
	en.Keys = cloneKeys(e.base.Keys)
	en.ID = e.ID
	en.Name = strings.TrimSpace(e.Name)
	en.Icon = strings.TrimSpace(e.Icon)
	en.Exec = strings.TrimSpace(e.Exec)
	en.Mimes = parseTypeList(e.Mimes)
	en.Categories = splitListCI(e.Categories)
	en.Terminal, en.NoDisplay, en.Hidden = e.Terminal, e.NoDisplay, e.Hidden
	if en.Keys == nil {
		en.Keys = map[string]string{}
	}
	en.Keys["Name"] = en.Name
	en.Keys["Exec"] = en.Exec
	// An empty field deletes the key instead of writing `Icon=` / `MimeType=`:
	// a renderer that invents empty keys changes what a consumer sees (review
	// LOW 1 — "zero keys added or lost" (F34) applies to the merge too).
	setOrDelete(en.Keys, "Icon", strings.TrimSpace(e.Icon))
	mt := strings.Join(toStrings(en.Mimes), ";")
	if len(en.Mimes) > 0 {
		mt += ";"
	}
	setOrDelete(en.Keys, "MimeType", mt)
	ct := strings.Join(en.Categories, ";")
	if len(en.Categories) > 0 {
		ct += ";"
	}
	setOrDelete(en.Keys, "Categories", ct)
	if en.Type == "" {
		en.Type = desktop.TypeApplication
	}
	if en.Keys["Type"] == "" {
		en.Keys["Type"] = en.Type
	}
	bytes, err := desktop.RenderEntry(en)
	if err != nil {
		e.Err = err.Error()
		return
	}
	d, err := mimeapps.Missing(e.Source, 0)
	if err != nil {
		e.Err = fmt.Sprintf("%s: %v", e.Source, err)
		return
	}
	w := mimeapps.Write{Path: e.Source, Bytes: bytes, BaseHash: d.Hash()}
	ops := []mimeapps.Op{{Path: e.Source, Group: "Desktop Entry", Key: "(the whole entry)",
		Old: fmt.Sprintf("%d byte(s)", len(d.Raw())), New: fmt.Sprintf("%d byte(s)", len(bytes)), Kind: mimeapps.OpSet}}
	var text strings.Builder
	fmt.Fprintf(&text, "1. WRITE %s  (%s)\n%s\n", e.Source, e.Kind, string(bytes))

	ws := []mimeapps.Write{w}
	// The entry's types changed, so the index must change with it (F19).
	cw, err := m.cacheWrite(map[string][]mime.Type{e.ID: en.Mimes}, nil)
	if err == nil && cw.Path != "" {
		ws = append(ws, cw)
		ops = append(ops, mimeapps.Op{Path: cw.Path, Group: "MIME Cache", Key: "(regenerated)", Kind: mimeapps.OpSet})
		fmt.Fprintf(&text, "\n2. WRITE %s\n%s", cw.Path, string(cw.Bytes))
	}
	p := mimeapps.NewPlan(m.env, m.hints(), "", ws, ops...)
	e.Plan, e.PlanText = p, text.String()
	m.plan, m.planSet, m.planKind = p, true, planEdit
}

// EditorApply writes the edited entry.
func (m *Model) EditorApply() error {
	e := m.editor
	if e == nil {
		return fmt.Errorf("the editor is not open")
	}
	if e.Plan == nil {
		m.BuildEditPlan()
	}
	if e.Plan == nil {
		err := fmt.Errorf("%s", orEmpty(e.Err, "there is nothing to save"))
		m.status = StatusLine{Kind: StatusError, Text: err.Error()}
		return err
	}
	m.editor = nil
	return m.applyPlan(e.Plan)
}

// -------------------------------------------------------------- the removal ---

// Removal is the [Remove local entry…] confirmation: the file to delete, the
// defaults that would dangle, and the one plan that fixes both.
type Removal struct {
	ID     string
	Source string
	Name   string
	// Dangling lists the types whose [Default Applications] names this id:
	// F20 means removing the entry silently changes what those types open with.
	Dangling []mime.Type
	// NotUnset lists the dangling types this plan *cannot* clear, because the
	// line that names this entry lives in a file we do not write here (a shadow
	// registry, F22, or a system layer). The dialog shows them so the checkbox
	// never promises more than the plan does (review HIGH 3).
	NotUnset      []mime.Type
	UnsetDangling bool
	Types         []mime.Type // what the entry declared (the cache lines it is in)
	Plan          *mimeapps.Plan
	PlanText      string
	Err           string
}

// BeginRemove opens the removal dialog for one id. Only a user entry can be
// removed; a system entry is not ours to delete.
func (m *Model) BeginRemove(id string) error {
	if m.bodyBlocked() {
		return fmt.Errorf("a dialog is already open")
	}
	p := m.userEntryPath(id)
	if p == "" {
		return fmt.Errorf("%s is not in %s, so zen-def will not delete it", id, m.userAppsDir())
	}
	// The checkbox's starting answer is the settings file's (`unset_dangling_on_remove`,
	// shipped true because a dangling default is a silent behaviour change, F20);
	// the card still shows the box, so the user may say otherwise for this one
	// removal.
	r := &Removal{ID: id, Source: p, UnsetDangling: m.UnsetDanglingDefault(), Name: m.nameOf(id)}
	if en, err := desktop.ReadEntryIn(m.env, p); err == nil {
		r.Types = en.Mimes
	}
	for _, t := range m.view.Types() {
		val, ok := m.view.ExplicitDefault(t)
		if !ok {
			continue
		}
		for _, id2 := range val.IDs {
			if id2 == id {
				r.Dangling = append(r.Dangling, t)
				break
			}
		}
	}
	sort.Slice(r.Dangling, func(i, j int) bool { return r.Dangling[i] < r.Dangling[j] })
	m.remove = r
	m.BuildRemovePlan()
	return nil
}

// RemovalData is the open removal, nil when closed.
func (m *Model) RemovalData() *Removal { return m.remove }

// RemovalCancel closes the dialog without deleting anything.
func (m *Model) RemovalCancel() {
	m.remove, m.plan, m.planSet, m.planKind = nil, nil, false, planNone
	m.status = StatusLine{Kind: StatusInfo, Text: m.footer()}
}

// SetUnsetDangling is the "unset the defaults that point at it" checkbox. Its
// starting answer is the settings file's and the shipped default is on: leaving
// a dangling default behind is a silent behaviour change (F20), so the safe
// default is to clean it up.
func (m *Model) SetUnsetDangling(on bool) {
	if m.remove != nil {
		m.remove.UnsetDangling = on
		m.BuildRemovePlan()
	}
}

// UnsetDanglingOn reports the checkbox.
func (m *Model) UnsetDanglingOn() bool { return m.remove != nil && m.remove.UnsetDangling }

// BuildRemovePlan is the preview: delete the entry, regenerate the cache in the
// SAME plan, and unset the defaults the caller agreed to unset.
func (m *Model) BuildRemovePlan() {
	r := m.remove
	if r == nil {
		return
	}
	r.Plan, r.PlanText, r.Err = nil, "", ""
	var ws []mimeapps.Write
	var ops []mimeapps.Op
	var text strings.Builder

	// 1. the registry first: unsetting is reversible by the user, and a
	//    failure after the delete would leave the dangling default for good.
	if r.UnsetDangling && len(r.Dangling) > 0 {
		d, err := m.doc()
		if err != nil {
			r.Err = err.Error()
			return
		}
		ours, err := m.deletableTargets(d.Path, r.Dangling)
		if err != nil {
			r.Err = err.Error()
			return
		}
		before := string(d.Encode())
		var lines []string
		for _, t := range ours {
			old, _ := d.Get(mimeapps.SectionDefaults, string(t))
			if !d.Delete(mimeapps.SectionDefaults, string(t)) {
				continue
			}
			ops = append(ops, mimeapps.Op{Path: d.Path, Group: mimeapps.SectionDefaults, Key: string(t),
				Old: old, New: "", Kind: mimeapps.OpDelete})
			lines = append(lines, fmt.Sprintf("   [%s] %s: %s → (unset)", mimeapps.SectionDefaults, t, old))
		}
		if len(r.NotUnset) > 0 {
			fmt.Fprintf(&text, "\n   NOT UNSET (the line lives in another file, so deleting ours does not clear them):\n")
			for _, t := range r.NotUnset {
				owner := ""
				if o, ok := m.view.Sources[t]; ok {
					owner = o.Path
				}
				fmt.Fprintf(&text, "     %s — owned by %s\n", t, owner)
			}
			fmt.Fprintf(&text, "   GLib keeps resolving those to %s until they are edited there (F20, F22).\n", r.ID)
		}
		if string(d.Encode()) != before {
			ws = append(ws, mimeapps.Write{Path: d.Path, Bytes: d.Encode(), Mode: d.Mode, BaseHash: d.Hash()})
			fmt.Fprintf(&text, "1. EDIT %s\n%s\n", d.Path, strings.Join(lines, "\n"))
		}
	}

	// 2. the desktop database without this id (F19: a stale line would keep
	//    advertising an app that no longer exists).
	cw, err := m.cacheWrite(nil, []string{r.ID})
	if err != nil {
		r.Err = err.Error()
		return
	}
	if cw.Path != "" {
		ws = append(ws, cw)
		ops = append(ops, mimeapps.Op{Path: cw.Path, Group: "MIME Cache", Key: "(regenerated)", Kind: mimeapps.OpSet})
		fmt.Fprintf(&text, "\n2. WRITE %s\n%s", cw.Path, string(cw.Bytes))
	}

	// 3. the entry itself, last: the only irreversible line of the plan, and
	//    it goes through mimeapps (the single writer), not os.Remove.
	fi, err := os.Stat(r.Source)
	if err != nil {
		r.Err = fmt.Sprintf("%s: %v", r.Source, err)
		return
	}
	d, err := mimeapps.Missing(r.Source, 0)
	if err != nil {
		r.Err = fmt.Sprintf("%s: %v", r.Source, err)
		return
	}
	ws = append(ws, mimeapps.Write{Path: r.Source, Delete: true, BaseHash: d.Hash()})
	ops = append(ops, mimeapps.Op{Path: r.Source, Group: "Desktop Entry", Key: r.ID,
		Old: fmt.Sprintf("%d byte(s)", fi.Size()), Kind: mimeapps.OpDelete})
	fmt.Fprintf(&text, "\n3. DELETE %s\n", r.Source)
	if len(r.Dangling) > 0 && !r.UnsetDangling {
		fmt.Fprintf(&text, "\n   WARNING: %d default(s) still point at %s:\n", len(r.Dangling), r.ID)
		for _, t := range r.Dangling {
			fmt.Fprintf(&text, "     %s\n", t)
		}
		fmt.Fprintf(&text, "   GLib will silently open something else for them (F20).\n")
	}

	p := mimeapps.NewPlan(m.env, m.hints(), m.headlineType(r.Dangling), ws, ops...)
	if len(r.NotUnset) > 0 {
		p.AddWarn(mimeapps.Warning{
			Code: mimeapps.WarnShadowed,
			Msg: fmt.Sprintf("%s still name %s in a file this plan does not edit, so they keep pointing at it after the delete",
				strings.Join(toStrings(r.NotUnset), ", "), r.ID),
			Fixable: false,
		})
	}
	if len(ws) == 0 {
		p.AddWarn(mimeapps.Warning{Msg: "nothing to write"})
	}
	r.Plan, r.PlanText = p, text.String()
	m.plan, m.planSet, m.planKind = p, true, planRemove
}

// deletableTargets splits the dangling types into the ones whose [Default
// Applications] line really lives in `path` (the file this plan writes) and the
// ones owned by another layer. Without it, "unset those defaults" silently
// skipped the shadow-owned ones and the dialog claimed a cleanup it had not
// done (review HIGH 3, F22).
func (m *Model) deletableTargets(path string, ts []mime.Type) ([]mime.Type, error) {
	r := m.remove
	rust := make([]mime.Type, 0, len(ts))
	ours := make([]mime.Type, 0, len(ts))
	for _, t := range ts {
		owner := ""
		if m.view != nil {
			if o, ok := m.view.Sources[t]; ok {
				owner = o.Path
			}
		}
		if owner == "" || filepath.Clean(owner) == filepath.Clean(path) {
			ours = append(ours, t)
			continue
		}
		rust = append(rust, t)
	}
	if r != nil {
		r.NotUnset = rust
	}
	return ours, nil
}

// RemovalApply deletes the entry.
func (m *Model) RemovalApply() error {
	r := m.remove
	if r == nil {
		return fmt.Errorf("the removal dialog is not open")
	}
	if r.Plan == nil {
		m.BuildRemovePlan()
	}
	if r.Plan == nil || len(r.Plan.Writes) == 0 {
		err := fmt.Errorf("%s", orEmpty(r.Err, "there is nothing to write"))
		m.status = StatusLine{Kind: StatusError, Text: err.Error()}
		return err
	}
	m.remove = nil
	return m.applyPlan(r.Plan)
}

// ------------------------------------------------------------- shared bits ---

// applyPlan is the one write path: the module's Apply, the receipt's sentence,
// a catalog re-read and a registry refresh. The status line comes from
// mimeapps.Receipt, never from the intent (§5.5).
func (m *Model) applyPlan(p *mimeapps.Plan) error {
	m.plan, m.planSet, m.planKind = nil, false, planNone
	r, err := mimeapps.Apply(p)
	m.status = statusFromReceipt(r, err)
	if err != nil {
		m.Refresh()
		return err
	}
	// The catalog is stale the moment we write an entry: re-read it inline.
	// Writes already block the window by contract (§5.5), and a second pass is
	// the price of the Applications tab telling the truth right afterwards.
	m.reloadCatalog()
	m.Refresh()
	return nil
}

// reloadCatalog re-reads the .desktop tree synchronously after a write.
func (m *Model) reloadCatalog() {
	m.gen++ // anything the startup load posts after this point is stale (LOW 6)
	m.reloading = false
	apps, rep := desktop.Catalog(m.env)
	m.apps, m.appRep = apps, rep
	m.buildIndexes()
	m.recalcApps()
}

func orEmpty(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// cloneKeys copies a key map so a render never mutates the parsed original.
func cloneKeys(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// setOrDelete writes a key, or removes it when the value is empty (the editor
// must not invent empty keys, LOW 1).
func setOrDelete(keys map[string]string, key, value string) {
	if value == "" {
		delete(keys, key)
		return
	}
	keys[key] = value
}
