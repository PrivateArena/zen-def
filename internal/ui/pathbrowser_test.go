package ui

// The path chooser (F17) and the icon choice it feeds. The chooser used to be
// the wizard's step 1 private widget with its state on *Wizard, so a second
// field could not ask for a path; these tests are the reason it is a table of
// fields on the Model instead, and the reason one candidate row click selects
// the candidate that was clicked.

import (
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/mime"
)

// fixtureBinary is the fake box's one registerable program.
func fixtureBinary(f *fixture) string {
	return filepath.Join(f.root, "usr", "bin", "miniapp")
}

func TestBrowseOpenStartsAtTheFieldsDirectory(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	bin := fixtureBinary(f)
	if ok, why := m.checkBinary(bin); !ok {
		t.Fatalf("the fixture program is not registerable: %s", why)
	}

	if m.BrowseOpen(browseBinary) {
		t.Fatal("a chooser opened for a dialog that is not on screen")
	}
	m.BeginWizard()
	m.WizardSetBinary(bin)
	if !m.BrowseOpen(browseBinary) {
		t.Fatal("Browse… on the program field refused to open")
	}
	if !m.BrowseIsOpen() || m.BrowseField() != browseBinary {
		t.Fatalf("open=%v field=%q", m.BrowseIsOpen(), m.BrowseField())
	}
	if got, want := m.BrowseDir(), filepath.Dir(bin); got != want {
		t.Errorf("started in %q, want the typed program's directory %q", got, want)
	}
	var found bool
	for _, e := range m.BrowseEntries() {
		if e.Name != "miniapp" {
			continue
		}
		found = true
		if !e.IsExec {
			t.Error("the fixture program is listed as not executable")
		}
	}
	if !found {
		t.Error("the listing does not contain the program next door")
	}
}

func TestBrowseWalksAndRemembersTheWayBack(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.BeginWizard()
	m.WizardSetBinary(fixtureBinary(f))
	if !m.BrowseOpen(browseBinary) {
		t.Fatal("Browse… refused to open")
	}
	if got, want := m.BrowseDir(), filepath.Dir(fixtureBinary(f)); got != want {
		t.Fatalf("BrowseDir = %q, want %q", got, want)
	}
	sub := filepath.Join(f.root, "usr", "share")
	m.BrowseEnter(sub)
	if got := m.BrowseDir(); got != sub {
		t.Fatalf("after Enter: %q, want %q", got, sub)
	}
	m.BrowseUp()
	parent := filepath.Dir(sub)
	if got := m.BrowseDir(); got != parent {
		t.Fatalf("after Up: %q, want %q", got, parent)
	}
	m.BrowseHome()
	if got := m.BrowseDir(); got != filepath.Clean(m.env.Home) {
		t.Fatalf("after Home: %q, want %q", got, m.env.Home)
	}
	m.BrowseBack()
	if got := m.BrowseDir(); got != parent {
		t.Fatalf("after Back: %q, want the directory Home replaced (%q)", got, parent)
	}
}

// A read failure is a sentence, not an empty list.
func TestBrowseReportsAnUnreadableDirectory(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.BeginWizard()
	m.BrowseOpen(browseBinary)
	m.BrowseEnter(filepath.Join(f.root, "usr", "nowhere"))
	if n := len(m.BrowseEntries()); n != 0 {
		t.Errorf("an unreadable directory listed %d entries", n)
	}
	if got := m.BrowseProblem(); !strings.Contains(got, "cannot read") {
		t.Errorf("BrowseProblem = %q", got)
	}
	// Moving on clears the complaint, so an old one never labels a good list.
	m.BrowseEnter(filepath.Dir(fixtureBinary(f)))
	if got := m.BrowseProblem(); got != "" {
		t.Errorf("the problem outlived the directory: %q", got)
	}
}

// The chooser is reusable because a pick is routed by the field that opened it,
// not by whoever happens to own the widget.
func TestBrowseChooseFeedsTheFieldThatAsked(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	bin := fixtureBinary(f)
	iconDir := filepath.Join(f.root, "usr", "share", "icons")
	icon := f.write("usr/share/icons/miniapp.png", "not really a png").path("usr/share/icons/miniapp.png")

	m.BeginWizard()
	m.WizardSetBinary(bin)
	if got := m.WizardData().Binary; got != bin {
		t.Fatalf("the wizard did not take the binary: %q", got)
	}

	// The icon field: it starts beside the program, and its pick is an icon
	// file rather than a theme name.
	if !m.BrowseOpen(browseIcon) {
		t.Fatal("Browse… on the icon field refused to open")
	}
	if got, want := m.BrowseDir(), filepath.Dir(bin); got != want {
		t.Errorf("the icon chooser started in %q, want the program's directory %q", got, want)
	}
	m.BrowseEnter(iconDir)
	m.BrowseChoose(icon)
	if m.BrowseIsOpen() {
		t.Error("the chooser stayed open after a pick")
	}
	w := m.WizardData()
	if w.Icon != icon {
		t.Errorf("Icon = %q, want the browsed %q", w.Icon, icon)
	}
	if w.IconMode != "file" {
		t.Errorf("IconMode = %q, want file", w.IconMode)
	}
	if !strings.Contains(w.IconNote, "icon file") {
		t.Errorf("nothing says what the pick means: %q", w.IconNote)
	}
	if w.Binary != bin {
		t.Errorf("picking an icon disturbed the program: %q", w.Binary)
	}

	// And the program field still routes to the program.
	if !m.BrowseOpen(browseBinary) {
		t.Fatal("Browse… on the program field refused to open")
	}
	m.BrowseChoose(bin)
	if m.WizardData().Binary != bin {
		t.Error("the program field did not receive its own pick")
	}
}

// iconGuessWizard is the wizard with a program whose directory holds two icon
// files, so step 2 really does have candidate #2. The program is named by its
// LOGICAL path (/usr/bin/miniapp), which is how a rooted Env resolves it and
// therefore how desktop.GuessIcon finds files beside it.
func iconGuessWizard(t *testing.T, f *fixture, m *Model) []string {
	t.Helper()
	f.write("usr/bin/icons/alpha.png", "a")
	f.write("usr/bin/icons/beta.png", "b")
	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	if !m.WizardData().BinaryOK {
		t.Fatalf("the rooted fixture program was refused: %q", m.WizardData().BinaryProblem)
	}
	g := m.WizardData().IconGuesses
	if len(g) < 2 {
		t.Fatalf("only %d icon candidates (%v); the test needs two files", len(g), g)
	}
	return g
}

// wizardIdentity is the wizard's step-1 identity, so a test can name what must not change.
func wizardIdentity(m *Model) (bin, icon, name, id string) {
	w := m.WizardData()
	return w.Binary, w.Icon, w.Name, w.ID
}

// A modal owns the keyboard, but the caret is not the only way in: while the
// chooser is up, the fields behind its scrim must not answer at all. The
// program field re-validates the path, the id, the collision note and the icon
// guess on every keystroke, so a stray key that reached it would rewrite
// answers the user cannot see.
func TestFieldsBehindTheChooserAreLocked(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.BeginWizard()
	bin := fixtureBinary(f)
	m.WizardSetBinary(bin)
	wasBin, wasIcon, wasName, wasID := wizardIdentity(m)
	if !m.BrowseOpen(browseBinary) {
		t.Fatal("Browse… refused to open")
	}
	m.WizardSetBinary("X")
	m.WizardSetIcon("Y")
	m.WizardSetName("Z")
	m.WizardSetID("z.desktop")
	m.WizardSetOtherTypes("text/plain")
	w := m.WizardData()
	if w.Binary != wasBin {
		t.Errorf("the program field answered behind the scrim: %q", w.Binary)
	}
	if w.Icon != wasIcon {
		t.Errorf("the icon field answered behind the scrim: %q, want %q", w.Icon, wasIcon)
	}
	if w.Name != wasName || w.ID != wasID || w.OtherTypes != "" {
		t.Errorf("name/id/types answered behind the scrim: %q %q %q",
			w.Name, w.ID, w.OtherTypes)
	}
	// The chooser's own pick still lands, because it closes before handing the
	// path over.
	m.BrowseChoose(bin)
	if m.BrowseIsOpen() || m.WizardData().Binary != bin {
		t.Error("the pick did not land after the chooser closed")
	}
}

// The reported bug: every candidate row selected the FIRST guess, so the
// highlight never moved off the top icon and the second icon was unreachable.
// The rows hand over their INDEX, so this is the call a click makes.
func TestWizardIconCandidateRowPicksThatRow(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	guesses := iconGuessWizard(t, f, m)

	if got := m.WizardData().Icon; got != guesses[0] {
		t.Fatalf("the automatic icon is %q, want the first candidate", got)
	}
	m.WizardPickIconGuess(1)
	if got := m.WizardData().Icon; got != guesses[1] {
		t.Fatalf("clicking candidate 2 gave %q, want %q", got, guesses[1])
	}
	if got := m.WizardData().IconMode; got != "file" {
		t.Errorf("a clicked file candidate has IconMode %q", got)
	}

	// The last candidate is GuessIcon's theme name, and it stays one.
	last := len(guesses) - 1
	m.WizardPickIconGuess(last)
	if w := m.WizardData(); w.Icon != guesses[last] || w.IconMode != "theme" {
		t.Errorf("the theme candidate gave Icon=%q mode=%q", w.Icon, w.IconMode)
	}

	// A click outside the list changes nothing rather than wrapping around.
	m.WizardPickIconGuess(last + 1)
	if got := m.WizardData().Icon; got != guesses[last] {
		t.Errorf("an out-of-range row moved the icon to %q", got)
	}

	// A choice the user made is not the automatic guess: re-reading the binary
	// must not silently drop it back to candidate #1.
	m.WizardPickIconGuess(1)
	m.WizardSetBinary("/usr/bin/miniapp")
	if got := m.WizardData().Icon; got != guesses[1] {
		t.Errorf("editing the binary discarded the chosen icon: %q", got)
	}
}

func TestWizardNoIconClearsAndRefills(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	guesses := iconGuessWizard(t, f, m)
	m.WizardNoIcon(true)
	w := m.WizardData()
	if w.Icon != "" || w.IconMode != "none" {
		t.Fatalf("no icon left Icon=%q mode=%q", w.Icon, w.IconMode)
	}
	if !strings.Contains(w.IconNote, "letter badge") {
		t.Errorf("nothing says what no icon means: %q", w.IconNote)
	}
	m.WizardNoIcon(false)
	if w := m.WizardData(); w.Icon != guesses[0] || w.IconMode != "guess" {
		t.Errorf("un-ticking left Icon=%q mode=%q, want the automatic %q", w.Icon, w.IconMode, guesses[0])
	}
}

// An emptied icon field is "no icon" by any other name: the note, the mode and
// the checkbox must all say so rather than promise to write Icon=.
func TestWizardClearedIconFieldSaysNoIcon(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	iconGuessWizard(t, f, m)
	m.WizardSetIcon("   ")
	w := m.WizardData()
	if w.IconMode != "none" {
		t.Errorf("an emptied field is mode %q, so the checkbox disagrees with the note", w.IconMode)
	}
	if got := w.IconNote; !strings.Contains(got, "letter badge") {
		t.Errorf("empty icon note = %q", got)
	}
}

func TestIconModeForIsThePathRule(t *testing.T) {
	for _, tc := range []struct{ value, want string }{
		{"/a/b/c.png", "file"},
		{filepath.Join(string(filepath.Separator), "icons", "hicolor.svg"), "file"},
		{"firefox", "theme"},
		{"", "theme"},
		{"./relative/icon.png", "theme"},
	} {
		if got := iconModeFor(tc.value); got != tc.want {
			t.Errorf("iconModeFor(%q) = %q, want %q", tc.value, got, tc.want)
		}
	}
}

// The browsed icon is what lands in the file: the plan writes the path as given.
func TestBrowsedIconReachesThePlan(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	bin := fixtureBinary(f)
	icon := f.write("usr/share/icons/chosen.png", "x").path("usr/share/icons/chosen.png")
	m.BeginWizard()
	m.WizardSetBinary(bin)
	m.WizardToggleRole(mime.RoleWebBrowser, true)
	m.BrowseOpen(browseIcon)
	m.BrowseChoose(icon)

	w := wizardToPreview(t, m)
	if w.Icon != icon {
		t.Fatalf("Icon = %q, want %q", w.Icon, icon)
	}
	if !strings.Contains(w.PlanText, "Icon="+icon) {
		t.Errorf("the preview does not write the browsed icon:\n%s", w.PlanText)
	}
}

// Every field the table advertises must be reachable, or the Browse… button
// that names it is a dead control.
func TestEveryBrowseFieldIsReachable(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.BeginWizard()
	for _, tc := range browseTargets {
		if !m.BrowseOpen(tc.id) {
			t.Errorf("browseTargets row %q cannot be opened", tc.id)
			continue
		}
		if tc.title == "" {
			t.Errorf("%q has no caption", tc.id)
		}
		if got := m.BrowseTitle(); got != tc.title {
			t.Errorf("%q titled itself %q", tc.id, got)
		}
		m.BrowseClose()
	}
	if m.BrowseOpen("nonexistent") {
		t.Error("an unknown field id opened a chooser")
	}
}

// Closing the dialog closes its chooser: an orphaned file list over the tabs
// would be a modal with nothing to answer to.
func TestWizardCancelClosesTheChooser(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.BeginWizard()
	if !m.BrowseOpen(browseIcon) {
		t.Fatal("Browse… refused to open")
	}
	m.WizardCancel()
	if m.BrowseIsOpen() {
		t.Error("the chooser survived the dialog it belonged to")
	}
}
