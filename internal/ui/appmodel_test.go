package ui

// Phase 7's behaviours, tested as data: the Applications tab's rows and
// badges, the Common-tasks strip, the register wizard, the structured editor
// and the removal. Every assertion reads a value the Model produced, so none
// of this needs a display. The fixtures are rooted (D18): nothing here can
// touch the real ~/.config or ~/.local/share.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/mime"
	"zen-def/internal/mimeapps"
	"zen-def/internal/xdg"
)

// --------------------------------------------------------- Applications tab ---

func TestAppRowsCarryTheBadgeSet(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)
	m.SetTab(TabApps)

	rows := m.AppRows()
	if len(rows) == 0 {
		t.Fatal("the Applications tab lists nothing")
	}
	byID := map[string]AppRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}

	// F20: a dead binary is a ROW with a badge, never a missing row.
	dead, ok := byID["deadportable.desktop"]
	if !ok {
		t.Fatal("the dead-Exec fixture is not listed (F20, D15)")
	}
	if !hasBadge(dead.Badges, "binary not found") {
		t.Errorf("deadportable badges = %q, want \"binary not found\"", dead.Badges)
	}
	if !dead.Dead {
		t.Errorf("deadportable is not marked Dead")
	}
	if dead.Origin != "system" {
		t.Errorf("deadportable origin = %q, want system", dead.Origin)
	}

	// No field code at all (alacritty's Exec=alacritty).
	if al := byID["alacritty.desktop"]; !hasBadge(al.Badges, "no %f or %u") {
		t.Errorf("alacritty badges = %q, want the no-field-code badge", al.Badges)
	}
	// NoDisplay and Hidden, kept and labelled.
	if c := byID["cartes-geo-handler.desktop"]; !hasBadge(c.Badges, "NoDisplay") {
		t.Errorf("the geo handler badges = %q, want NoDisplay", c.Badges)
	}
	if h := byID["hidden-shadow.desktop"]; !hasBadge(h.Badges, "Hidden") {
		t.Errorf("the hidden entry badges = %q, want Hidden", h.Badges)
	}
	// Two ids, one binary (the firefox / firefox-wayland case).
	if k := byID["org.kde.kate.desktop"]; !hasBadge(k.Badges, "another entry points at this binary") {
		t.Errorf("kate badges = %q, want the sibling badge (hidden-shadow.desktop runs kate too)", k.Badges)
	}
	// The user directory is labelled, and its type count is shown.
	u, ok := byID["firefox.desktop"]
	if !ok {
		t.Fatal("firefox.desktop is not listed")
	}
	if u.Origin != "user" {
		t.Errorf("firefox origin = %q, want user (the user entry shadows the system one)", u.Origin)
	}
	if u.Types != 5 {
		t.Errorf("firefox type count = %d, want 5", u.Types)
	}
	// And the "no Exec key" case.
	if n := byID["noexec.desktop"]; !hasBadge(n.Badges, "no Exec key") {
		t.Errorf("noexec badges = %q, want \"no Exec key\"", n.Badges)
	}
}

func TestAppSearchMatchesNameIDAndExecBasename(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	for _, q := range []string{"kate", "Kate", "/usr/bin/miniapp", "mini"} {
		m.SetAppQuery(q)
		rows := m.AppRows()
		if len(rows) == 0 {
			t.Errorf("the Applications filter %q matched nothing", q)
			continue
		}
		for _, r := range rows {
			if !appRowMatches(r, strings.ToLower(q)) {
				t.Errorf("filter %q returned %s (%s / %s), which does not contain it", q, r.ID, r.Name, r.Exec)
			}
		}
	}
	m.SetAppQuery("nothing-called-this")
	if rows := m.AppRows(); len(rows) != 0 {
		t.Errorf("a nonsense filter returned %d rows", len(rows))
	}
	m.SetAppQuery("")
	if len(m.AppRows()) == 0 {
		t.Error("clearing the filter returned nothing")
	}
}

func TestSelectAppDetailAndRevealPath(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.SetAppQuery("kate")
	if m.AppSel() != 0 {
		t.Fatalf("AppSel = %d after a filter, want the first row selected", m.AppSel())
	}
	d := m.AppDetailData()
	if d == nil || d.ID != "org.kde.kate.desktop" {
		t.Fatalf("detail = %+v", d)
	}
	if len(d.Mimes) == 0 {
		t.Error("the detail pane does not list the types the entry declares")
	}
	if m.RevealShown() != "" {
		t.Error("RevealShown is set before anything was revealed")
	}
	got := m.RevealPath()
	if got == "" || got != d.Source {
		t.Errorf("RevealPath = %q, want the entry path %q", got, d.Source)
	}
	if m.RevealShown() != got {
		t.Errorf("the revealed path is not in the detail pane: %q", m.RevealShown())
	}
	if !strings.Contains(m.Status().Text, got) {
		t.Errorf("the status line does not print the path: %q", m.Status().Text)
	}
}

func TestRemoveAndEditAreOnlyOfferedForUserEntries(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	// A system id: removable? No.
	selectAppByID(t, m, "org.kde.kate.desktop")
	if m.CanRemoveApp() {
		t.Error("CanRemoveApp is true for a system entry")
	}
	if !m.CanEditApp() {
		t.Error("CanEditApp is false: editing writes a user copy, which is allowed")
	}
	// A user id: both.
	selectAppByID(t, m, "firefox.desktop")
	if !m.CanRemoveApp() {
		t.Error("CanRemoveApp is false for a user entry")
	}
}

// ---------------------------------------------------------- the wizard flow ---

func TestWizardRegistersAPortableBinaryEndToEndInFixture(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)

	m.BeginWizard()
	if m.DialogOpen() != DialogWizard {
		t.Fatalf("DialogOpen = %v, want the wizard", m.DialogOpen())
	}
	// A non-existent path and a non-executable file must both be refused.
	m.WizardSetBinary("/nowhere/zen-thing")
	if m.WizardData().BinaryOK {
		t.Error("a missing binary was accepted")
	}
	m.WizardSetBinary(filepath.Join(f.root, "usr", "share", "applications", "mimeinfo.cache"))
	if w := m.WizardData(); w.BinaryOK {
		t.Errorf("a non-executable file was accepted: %+v", w)
	} else if !strings.Contains(w.BinaryProblem, "not executable") {
		t.Errorf("the refusal says %q, want the executable bit", w.BinaryProblem)
	}

	m.WizardSetBinary("/usr/bin/miniapp")
	w := m.WizardData()
	if !w.BinaryOK {
		t.Fatalf("the fixture binary was refused: %s", w.BinaryProblem)
	}
	if w.ID != "miniapp-portable.desktop" {
		t.Errorf("suggested id = %q, want miniapp-portable.desktop: the system directory already owns miniapp.desktop", w.ID)
	}
	// The system directory has miniapp.desktop: the user must be told, not
	// quietly re-directed.
	if w.Collision == "" || !strings.Contains(w.Collision, "miniapp.desktop") {
		t.Errorf("no collision warning for the taken id: %q", w.Collision)
	}
	if w.Name == "" {
		t.Error("no default name was derived from the binary")
	}
	// Step 2.
	if err := m.WizardNext(); err != nil {
		t.Fatalf("step 1 → 2: %v", err)
	}
	m.WizardSetName("Mini App Portable")
	// Step 3: the browser role, which demands %u.
	m.WizardToggleRole(mime.RoleWebBrowser, true)
	m.WizardSetOtherTypes("text/x-zenextra")
	if err := m.WizardNext(); err != nil {
		t.Fatalf("step 2 → 3: %v", err)
	}
	types := m.WizardTypes()
	if !hasType(types, "text/html") || !hasType(types, "x-scheme-handler/https") || !hasType(types, "text/x-zenextra") {
		t.Errorf("the wizard's type list is %v, want the browser role plus the free-text one", types)
	}
	if m.FieldCode() != "%u" {
		t.Errorf("FieldCode = %q, want %%u for a URL role", m.FieldCode())
	}
	if err := m.WizardNext(); err != nil {
		t.Fatalf("step 3 → 4: %v", err)
	}
	w = m.WizardData()
	if w.Plan == nil {
		t.Fatalf("no plan: %s", w.Err)
	}
	// The commitment order of §5.4: entry, cache, registry.
	if len(w.Plan.Writes) < 3 {
		t.Fatalf("the plan has %d writes, want entry + cache + registry:\n%s", len(w.Plan.Writes), w.PlanText)
	}
	appsDir := filepath.Join(f.root, "home", "user", ".local", "share", "applications")
	want := []string{
		filepath.Join(appsDir, w.ID),
		filepath.Join(appsDir, "mimeinfo.cache"),
		filepath.Join(f.root, "home", "user", ".config", "mimeapps.list"),
	}
	for i, p := range want {
		if w.Plan.Writes[i].Path != p {
			t.Errorf("write %d = %s, want %s", i, w.Plan.Writes[i].Path, p)
		}
	}
	// Nothing at all was written by the preview itself.
	if _, err := os.Stat(filepath.Join(appsDir, w.ID)); !os.IsNotExist(err) {
		t.Error("the entry exists before the final button")
	}
	if !strings.Contains(w.PlanText, "Exec=/usr/bin/miniapp %u") {
		t.Errorf("the preview does not show the Exec it will write:\n%s", w.PlanText)
	}
	if err := m.WizardApply(); err != nil {
		t.Fatalf("the final button: %v", err)
	}
	body := mustRead(t, filepath.Join(appsDir, w.ID))
	for _, want := range []string{"Name=Mini App Portable", "Exec=/usr/bin/miniapp %u", "text/x-zenextra;"} {
		if !strings.Contains(body, want) {
			t.Errorf("the entry lacks %q:\n%s", want, body)
		}
	}
	cache := mustRead(t, filepath.Join(appsDir, "mimeinfo.cache"))
	if !strings.Contains(cache, "text/html="+w.ID+";") {
		t.Errorf("the cache does not name the new entry (F19):\n%s", cache)
	}
	reg := mustRead(t, filepath.Join(f.root, "home", "user", ".config", "mimeapps.list"))
	if !strings.Contains(reg, "x-scheme-handler/https="+w.ID) {
		t.Errorf("the registry does not default the new entry:\n%s", reg)
	}
	if !strings.Contains(reg, "text/plain=org.kde.kate.desktop") {
		t.Errorf("the registry lost an untouched line:\n%s", reg)
	}
	// The catalog is re-read: the new app is in the Applications tab.
	if a := m.App(w.ID); a == nil {
		t.Error("after the write the catalog does not know the new entry")
	}
	if !strings.Contains(m.Status().Text, "Done") {
		t.Errorf("status = %q, want the receipt's sentence", m.Status().Text)
	}
}

func TestWizardOffersToEditTheExistingUserEntry(t *testing.T) {
	f := newFixture(t)
	// A user entry that already runs the binary the wizard will be pointed at.
	user := filepath.Join(f.root, "home", "user", ".local", "share", "applications", "mine.desktop")
	if err := os.WriteFile(user, []byte("[Desktop Entry]\nType=Application\nName=My Hand Made One\nExec=/usr/bin/miniapp %u\nStartupNotify=true\nX-handy=yes\nMimeType=text/plain;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := f.model(t)
	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	w := m.WizardData()
	if !w.BinaryOK {
		t.Fatalf("the fixture binary was refused: %s", w.BinaryProblem)
	}
	if !w.EditExisting {
		t.Fatalf("the wizard did not default to editing the existing entry (Q2): %+v", w)
	}
	if w.ExistingUser != user {
		t.Errorf("ExistingUser = %q, want %q", w.ExistingUser, user)
	}
	if w.ID != "mine.desktop" {
		t.Errorf("id = %q, want the existing entry's own id (editing in place writes that file)", w.ID)
	}
	if w.Collision == "" {
		t.Error("no note explaining what was found")
	}
	m.WizardToggleRole(mime.RoleMailReader, true)
	for m.WizardData().Step < 4 {
		if err := m.WizardNext(); err != nil {
			t.Fatalf("step: %v", err)
		}
	}
	w = m.WizardData()
	if w.Plan == nil {
		t.Fatalf("no plan: %s", w.Err)
	}
	if w.Plan.Writes[0].Path != user {
		t.Errorf("the plan writes %s, want the existing user file", w.Plan.Writes[0].Path)
	}
	// The keys the hand-made file holds must survive the write.
	for _, want := range []string{"StartupNotify=true", "X-handy=yes", "Name=My Hand Made One"} {
		if !strings.Contains(w.PlanText, want) {
			t.Errorf("editing in place lost %q:\n%s", want, w.PlanText)
		}
	}
	if !strings.Contains(w.PlanText, "x-scheme-handler/mailto;") {
		t.Errorf("the new types were not merged into MimeType:\n%s", w.PlanText)
	}
	if !strings.Contains(w.PlanText, "text/plain;") {
		t.Errorf("the entry's own type was dropped:\n%s", w.PlanText)
	}
}

func TestWizardXfceCheckboxOnlyOnXfce(t *testing.T) {
	f := newFixture(t).withDesktop("XFCE")
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)
	if !m.XfceAvailable() {
		t.Fatal("the fixture session is not Xfce; this test pins the Xfce case")
	}
	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	m.WizardNext()
	m.WizardToggleRole(mime.RoleWebBrowser, true)
	m.WizardNext()
	m.WizardNext()
	if m.WizardData().XfceRole != mime.RoleWebBrowser {
		t.Fatalf("the wizard did not identify the helper role: %q", m.WizardData().XfceRole)
	}
	m.WizardSetXfceHelper(true)
	w := m.WizardData()
	if w.Plan == nil {
		t.Fatalf("no plan: %s", w.Err)
	}
	var sawHelper, sawRC bool
	for _, x := range w.Plan.Writes {
		switch filepath.Base(x.Path) {
		case "custom-WebBrowser.desktop":
			sawHelper = true
		case "helpers.rc":
			sawRC = true
		}
		if filepath.Base(x.Path) == "helpers.rc" && !strings.Contains(string(x.Bytes), "WebBrowser=custom-WebBrowser") {
			t.Errorf("helpers.rc does not name the helper:\n%s", x.Bytes)
		}
	}
	if !sawHelper || !sawRC {
		t.Errorf("the helper pair is missing (helper=%v rc=%v)", sawHelper, sawRC)
	}
	// And the helper is the LAST thing written: least commitment last (§5.4).
	last := w.Plan.Writes[len(w.Plan.Writes)-1].Path
	if filepath.Base(last) != "helpers.rc" {
		t.Errorf("the last write is %s, want helpers.rc", last)
	}
}

// ------------------------------------------------------------- the wizard ---

// TestWizardStepTableOwnsTheCount pins the one table: the "of N" caption is
// the table's length, every step has a title AND a hint (so adding a row
// cannot forget either sentence), and the caption is built by the model.
func TestWizardStepTableOwnsTheCount(t *testing.T) {
	if len(wizardSteps) < 1 {
		t.Fatal("the wizard has no steps")
	}
	want := "of " + itoa(len(wizardSteps))
	for i := range wizardSteps {
		st, ok := wizardStepAt(i + 1)
		if !ok {
			t.Fatalf("step %d of %d is not reachable", i+1, len(wizardSteps))
		}
		if st.title == "" {
			t.Errorf("step %d (%s) has no title", i+1, st.id)
		}
		if st.hint == "" {
			t.Errorf("step %d (%s) has no hint", i+1, st.id)
		}
		if st.id == "" {
			t.Errorf("step %d has no identity", i+1)
		}
		head := (&Model{}).WizardStepHeading(i + 1)
		if !strings.Contains(head, want) {
			t.Errorf("heading %q does not say %q (the count is the table's length)", head, want)
		}
		if !strings.HasSuffix(head, st.title) {
			t.Errorf("heading %q does not end in the step's title %q", head, st.title)
		}
		if got := (&Model{}).WizardStepHint(i + 1); got != st.hint {
			t.Errorf("step %d hint = %q, want the table's", i+1, got)
		}
	}
	// The preview step is the last one and the only one without a validator:
	// Next never leaves it, Confirm applies.
	last := wizardSteps[len(wizardSteps)-1]
	if last.id != stepPreview || last.validate != nil {
		t.Errorf("the last row is %q (validate=%v), want the preview step", last.id, last.validate != nil)
	}
	if !wizardStepIsPreview(len(wizardSteps)) || wizardStepIsPreview(len(wizardSteps)-1) {
		t.Error("wizardStepIsPreview disagrees with the table's last row")
	}
}

// ------------------------------------------------------------- role strip ---

// TestRoleChipCaptionIsDecidedByTheModel pins pattern #8 for the strip: the
// chip prints RoleEntry.Caption and the Model picks the word. The four states
// are the whole decision, and the wording is the one the chip printed before
// the caption moved out of types.go.
func TestRoleChipCaptionIsDecidedByTheModel(t *testing.T) {
	roleEntry := func(m *Model, r mime.Role) RoleEntry {
		for _, e := range m.Roles() {
			if e.Role == r {
				return e
			}
		}
		t.Fatalf("role %s is not in the strip", r)
		return RoleEntry{}
	}
	// Fully covered: one app is the explicit default for EVERY type of the
	// bundle, and the caption shortens its id (m0) to the app name.
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)
	if got := roleEntry(m, mime.RoleTextEditor).Caption; got != "kate" {
		t.Errorf("fully covered caption = %q, want the shortened app name \"kate\"", got)
	}
	// Nothing set: the empty bundle says so.
	if got := roleEntry(m, mime.RoleTerminal).Caption; got != "not set" {
		t.Errorf("unset caption = %q, want \"not set\"", got)
	}
	// Partially covered: SOME types have a default but no single app covers
	// the bundle — "mixed", not "not set" (RoleEntry's own distinction).
	f2 := newFixture(t)
	f2.registry("[Default Applications]\ntext/html=firefox.desktop\n")
	m2 := f2.model(t)
	if got := roleEntry(m2, mime.RoleWebBrowser).Caption; got != "mixed" {
		t.Errorf("partial caption = %q, want \"mixed\"", got)
	}
	// Active: the clicked role invites the second click that clears it.
	m2.ChooseRole(mime.RoleTerminal)
	if got := roleEntry(m2, mime.RoleTerminal).Caption; got != "click to clear" {
		t.Errorf("active caption = %q, want \"click to clear\"", got)
	}
	// A fully covered role keeps showing the app even when active: the name
	// answers "who is it", the clear hint only matters when it has no answer.
	f3 := newFixture(t)
	f3.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m3 := f3.model(t)
	m3.ChooseRole(mime.RoleTextEditor)
	if got := roleEntry(m3, mime.RoleTextEditor).Caption; got != "kate" {
		t.Errorf("active-and-covered caption = %q, want \"kate\"", got)
	}
}

func TestRoleStripPlansEveryTypeInOnePreview(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)

	m.ChooseRole(mime.RoleWebBrowser)
	if m.ActiveRole() != mime.RoleWebBrowser {
		t.Fatalf("ActiveRole = %q", m.ActiveRole())
	}
	if !strings.Contains(m.AssignLabel(), "all") {
		t.Errorf("AssignLabel = %q, want it to say the whole bundle", m.AssignLabel())
	}
	// Pick an app and plan the bundle.
	if m.detail == nil {
		t.Fatal("no detail pane after choosing a role")
	}
	i := candidateIndex(m.detail, "firefox.desktop")
	if i < 0 {
		t.Fatal("firefox.desktop is not a candidate")
	}
	m.PickCandidate(i)
	m.BuildPlan()
	p := m.Plan()
	if p == nil {
		t.Fatalf("no plan: %v", m.PlanErr())
	}
	// ONE write for the registry, no matter how many types (the plan is the
	// only place that knows the file is written once).
	var regWrites int
	for _, w := range p.Writes {
		if strings.HasSuffix(w.Path, "mimeapps.list") {
			regWrites++
		}
	}
	if regWrites != 1 {
		t.Errorf("the role plan produced %d mimeapps.list writes, want 1", regWrites)
	}
	seen := map[mime.Type]bool{}
	for _, o := range p.Ops {
		if o.Group == "Default Applications" {
			seen[mime.Type(o.Key)] = true
		}
	}
	// The bundle is asked of the table, not copied out of it: a row that gains
	// a type must gain an op in this plan too.
	for _, typ := range m.canonicalBundle(m.roleTable().Types(mime.RoleWebBrowser)) {
		if !seen[typ] {
			t.Errorf("the bundle missed %s (ops: %v)", typ, seen)
		}
	}
	if err := m.Apply(); err != nil {
		t.Fatalf("apply: %v", err)
	}
	reg := mustRead(t, filepath.Join(f.root, "home", "user", ".config", "mimeapps.list"))
	for _, typ := range []string{"x-scheme-handler/http", "x-scheme-handler/https", "text/html"} {
		if !strings.Contains(reg, typ+"=firefox.desktop") {
			t.Errorf("the registry has no line for %s:\n%s", typ, reg)
		}
	}
}

func TestRoleStripWarnsAndPatchesAMissingFieldCode(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)
	m.ChooseRole(mime.RoleWebBrowser)
	// miniapp's Exec is "…/miniapp %F": it cannot receive a URL.
	i := candidateIndex(m.detail, "miniapp.desktop")
	if i < 0 {
		t.Fatal("miniapp.desktop is not a candidate")
	}
	m.PickCandidate(i)
	m.BuildPlan()
	p := m.Plan()
	if p == nil {
		t.Fatalf("no plan: %v", m.PlanErr())
	}
	found := false
	for _, wn := range p.Warnings {
		if wn.Code == "NO_FIELD_CODE" {
			found = true
			if !strings.Contains(wn.Msg, "%u") {
				t.Errorf("the warning does not name the field code: %q", wn.Msg)
			}
		}
	}
	if !found {
		t.Fatalf("no NO_FIELD_CODE warning for a %%F handler made the https default (D9): %+v", p.Warnings)
	}
	// The fix: a local copy of the entry with %u, plus the cache that names it.
	m.SetPatchExec(true)
	p = m.Plan()
	if p == nil {
		t.Fatalf("re-planning failed: %v", m.PlanErr())
	}
	var patched bool
	for _, w := range p.Writes {
		if filepath.Base(w.Path) == "miniapp.desktop" {
			patched = true
			if !strings.Contains(string(w.Bytes), "Exec=/usr/bin/miniapp %F %u") {
				t.Errorf("the patched entry does not carry the field code:\n%s", w.Bytes)
			}
		}
	}
	if !patched {
		t.Errorf("the patch option wrote no local entry:\n%s", planPaths(p.Writes))
	}
}

// The patch step has ONE owner: BuildPlan calls addPatchExec for both the
// single-type and the role path. rolePlan calling it too put the same entry
// Write and the same Exec Op into the plan twice, so the preview counted files
// that would be written once (and listed the diff twice).
func TestRolePatchExecIsAddedOnce(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)
	m.ChooseRole(mime.RoleWebBrowser)
	i := candidateIndex(m.detail, "miniapp.desktop")
	if i < 0 {
		t.Fatal("miniapp.desktop is not a candidate")
	}
	m.PickCandidate(i)
	m.SetPatchExec(true)
	m.BuildPlan()
	p := m.Plan()
	if p == nil {
		t.Fatalf("no plan: %v", m.PlanErr())
	}
	var entryWrites, cacheWrites, entryOps int
	for _, w := range p.Writes {
		switch filepath.Base(w.Path) {
		case "miniapp.desktop":
			entryWrites++
		case "mimeinfo.cache":
			cacheWrites++
		}
	}
	for _, o := range p.Ops {
		if filepath.Base(o.Path) == "miniapp.desktop" && o.Group == "Desktop Entry" && o.Key == "Exec" {
			entryOps++
		}
	}
	if entryWrites != 1 {
		t.Errorf("the plan carries %d miniapp.desktop writes, want 1:\n%s", entryWrites, planPaths(p.Writes))
	}
	if entryOps != 1 {
		t.Errorf("the plan carries %d miniapp.desktop Exec ops, want 1: %+v", entryOps, p.Ops)
	}
	if cacheWrites != 1 {
		t.Errorf("the plan carries %d mimeinfo.cache writes, want 1:\n%s", cacheWrites, planPaths(p.Writes))
	}
	noSelfDiffOps(t, p)
}

// ------------------------------------------------------------------ editor ---

func TestEditEntryKeepsEveryKeyItHasNoFieldFor(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	user := filepath.Join(f.root, "home", "user", ".local", "share", "applications", "firefox.desktop")
	if err := os.WriteFile(user, []byte(strings.Join([]string{
		"[Desktop Entry]",
		"Name=Firefox (Portable)",
		"Exec=/usr/bin/miniapp %u",
		"Type=Application",
		"Categories=Network;WebBrowser;",
		"MimeType=text/html;",
		"StartupNotify=true",
		"X-Hand-Made-By=me",
		"",
		"[Desktop Action new-window]",
		"Name=New Window",
		"Exec=/usr/bin/miniapp --new-window %u",
		"",
	}, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	m.reloadCatalog()

	if err := m.BeginEdit("firefox.desktop"); err != nil {
		t.Fatal(err)
	}
	e := m.EditorData()
	if e == nil {
		t.Fatal("no editor")
	}
	if e.Name != "Firefox (Portable)" {
		t.Errorf("the name field = %q, want the entry's own name", e.Name)
	}
	if e.Warning != "" {
		t.Errorf("the editor refuses a representable entry: %s", e.Warning)
	}
	m.EditorSet("name", "Firefox Changed")
	if e.Plan == nil {
		t.Fatalf("no plan: %s", e.Err)
	}
	out := string(e.Plan.Writes[0].Bytes)
	for _, want := range []string{
		"Name=Firefox Changed",
		"X-Hand-Made-By=me",  // an unknown key survives (Q2)
		"StartupNotify=true", // the rule from §5.3
		"[Desktop Action new-window]",
		"Exec=/usr/bin/miniapp --new-window %u",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the saved entry lost %q:\n%s", want, out)
		}
	}
	if err := m.EditorApply(); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, user); !strings.Contains(got, "Name=Firefox Changed") {
		t.Errorf("the file was not written:\n%s", got)
	}
}

func TestEditEntryRefusesWhatItCannotRepresent(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	user := filepath.Join(f.root, "home", "user", ".local", "share", "applications", "weird.desktop")
	// Keys BEFORE any group header: no renderer can place them (F35).
	if err := os.WriteFile(user, []byte("Name=Orphan\n[Desktop Entry]\nType=Application\nExec=/usr/bin/miniapp %F\nName=Weird\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.reloadCatalog()
	if m.byID["weird.desktop"] == nil {
		t.Skip("the catalog dropped the orphan-keyed entry, so the editor cannot be reached")
	}
	if err := m.BeginEdit("weird.desktop"); err != nil {
		t.Fatal(err)
	}
	e := m.EditorData()
	if e.Warning == "" {
		t.Fatal("the editor accepted an entry it cannot re-render")
	}
	for _, want := range []string{"lose", "text editor"} {
		if !strings.Contains(strings.ToLower(e.Warning), want) {
			t.Errorf("the refusal does not explain itself (%q must be in it):\n%s", want, e.Warning)
		}
	}
	m.EditorSet("name", "Anything")
	if e.Plan != nil {
		t.Error("a plan was built for an unrepresentable entry")
	}
	if err := m.EditorApply(); err == nil {
		t.Error("the editor wrote an unrepresentable entry")
	}
}

// ---------------------------------------------------------------- removal ---

func TestRemoveLocalEntryUnsetsTheDefaultsThatDangle(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\nx-scheme-handler/https=firefox.desktop\ntext/html=firefox.desktop\n")
	m := f.model(t)

	if err := m.BeginRemove("firefox.desktop"); err != nil {
		t.Fatalf("BeginRemove: %v", err)
	}
	r := m.RemovalData()
	if r == nil {
		t.Fatal("no removal dialog")
	}
	if len(r.Dangling) != 2 {
		t.Errorf("dangling defaults = %v, want the two types naming firefox.desktop", r.Dangling)
	}
	if !m.UnsetDanglingOn() {
		t.Error("the unset checkbox is off by default")
	}
	if !strings.Contains(r.PlanText, "DELETE") {
		t.Errorf("the preview does not list the deletion:\n%s", r.PlanText)
	}
	appsDir := filepath.Join(f.root, "home", "user", ".local", "share", "applications")
	if err := m.RemovalApply(); err != nil {
		t.Fatalf("RemovalApply: %v", err)
	}
	if _, err := os.Stat(filepath.Join(appsDir, "firefox.desktop")); !os.IsNotExist(err) {
		t.Error("the entry is still on disk")
	}
	reg := mustRead(t, filepath.Join(f.root, "home", "user", ".config", "mimeapps.list"))
	if strings.Contains(reg, "firefox.desktop") {
		t.Errorf("the registry still names the removed id:\n%s", reg)
	}
	if !strings.Contains(reg, "text/plain=org.kde.kate.desktop") {
		t.Errorf("the removal disturbed an unrelated default:\n%s", reg)
	}
	cache := mustRead(t, filepath.Join(appsDir, "mimeinfo.cache"))
	if strings.Contains(cache, "=firefox.desktop;") {
		t.Errorf("the cache still names the removed id (F19):\n%s", cache)
	}
}

func TestRemoveLeavesTheDefaultsAloneWhenToldTo(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\nx-scheme-handler/https=firefox.desktop\n")
	m := f.model(t)
	if err := m.BeginRemove("firefox.desktop"); err != nil {
		t.Fatal(err)
	}
	m.SetUnsetDangling(false)
	r := m.RemovalData()
	if !strings.Contains(r.PlanText, "GLib will silently") {
		t.Errorf("the preview does not warn about the dangling default (F20):\n%s", r.PlanText)
	}
	if err := m.RemovalApply(); err != nil {
		t.Fatal(err)
	}
	reg := mustRead(t, filepath.Join(f.root, "home", "user", ".config", "mimeapps.list"))
	if !strings.Contains(reg, "x-scheme-handler/https=firefox.desktop") {
		t.Errorf("the default was removed after all:\n%s", reg)
	}
}

func TestRemoveRefusesASystemEntry(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	if err := m.BeginRemove("org.kde.kate.desktop"); err == nil {
		t.Fatal("a system entry was accepted for removal")
	}
	if m.RemovalData() != nil {
		t.Error("the dialog opened anyway")
	}
}

// TestRoleSchemeTypesAreSeededByTheRoleTable is task 8(a): the shipped
// Terminal row bundles x-scheme-handler/term, so that type gets its row from
// the ROLE TABLE — no second list in internal/mime — and it is not the
// "not in the system database" warning's subject.
func TestRoleSchemeTypesAreSeededByTheRoleTable(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	// The fixture's shared-mime-info excerpt and .desktop catalog name no
	// x-scheme-handler/term: the only way it is known is the role bundle.
	if got := m.db.Status("x-scheme-handler/term"); got == mime.UnknownToSystem {
		t.Errorf("status of the role-bundled scheme = %v, want it seeded from the role table", got)
	}
	if got := m.db.Status("x-scheme-handler/term"); got != mime.SchemeOnly {
		t.Errorf("status of the role-bundled scheme = %v, want the seeded scheme status", got)
	}
	// And the wizard that ticks the Terminal role no longer warns about it.
	m.BeginWizard()
	m.WizardSetBinary("/usr/bin/miniapp")
	if err := m.WizardNext(); err != nil {
		t.Fatal(err)
	}
	m.WizardSetName("Term Handler")
	m.WizardToggleRole(mime.RoleTerminal, true)
	if err := m.WizardNext(); err != nil {
		t.Fatal(err)
	}
	if err := m.WizardNext(); err != nil {
		t.Fatal(err)
	}
	w := m.WizardData()
	if w.Plan == nil {
		t.Fatalf("no plan: %s", w.Err)
	}
	for _, wn := range w.Plan.Warnings {
		if wn.Code == mimeapps.WarnNotInDB && strings.Contains(wn.Msg, "x-scheme-handler/term") {
			t.Errorf("the plan warns about the role's own scheme handler: %s", wn.Msg)
		}
	}
	if note := m.WizardTypeNote(); strings.Contains(note, "x-scheme-handler/term") {
		t.Errorf("the wizard's type note names the role's own scheme: %q", note)
	}
}

// --------------------------------------------------------- desktop database ---

// TestBannerAndAppsButtonShareOneHandlerKey pins F19's wiring: the banner and
// the Applications-tab button name the SAME handler KEY, and the key is not
// the printed text — rewording Label() cannot break the dispatch, which is
// what the old string equality silently allowed.
func TestBannerAndAppsButtonShareOneHandlerKey(t *testing.T) {
	f := newFixture(t)
	apps := filepath.Join(f.root, "home", "user", ".local", "share", "applications")
	if err := os.MkdirAll(apps, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apps, "dropped.desktop"),
		[]byte("[Desktop Entry]\nType=Application\nName=Dropped\nExec=/usr/bin/miniapp %F\nMimeType=application/x-dropped;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := f.model(t)

	var act ActionKind
	for _, b := range m.Banners() {
		if b.Action != "" {
			act = b.Action
		}
	}
	if act != ActionRebuild {
		t.Fatalf("the stale-cache banner carries action %q, want ActionRebuild", act)
	}
	// The key routes; the label is paint. A key that equals its label IS the
	// string-equality bug this replaced.
	if act == ActionKind(act.Label()) {
		t.Errorf("the action key is its display text again (%q): rewording the label would break the handler", act)
	}
	// The banner path: the frame prints Label() and calls BannerAction(key).
	if err := m.BannerAction(act); err != nil {
		t.Fatalf("banner action: %v", err)
	}
	if m.Plan() == nil {
		t.Fatal("the banner key did not reach the rebuild handler")
	}
	m.CancelPlan()
	// The Applications-tab path: apps.go calls BannerAction(ActionRebuild) —
	// the same constant, so the same handler.
	if err := m.BannerAction(ActionRebuild); err != nil {
		t.Fatalf("apps-tab action: %v", err)
	}
	p := m.Plan()
	if p == nil || len(p.Writes) != 1 || filepath.Base(p.Writes[0].Path) != "mimeinfo.cache" {
		t.Fatalf("the apps-tab key reached a different handler: %+v", p)
	}
}

func TestStaleCacheEnablesTheRebuildAndTheBanner(t *testing.T) {
	f := newFixture(t)
	apps := filepath.Join(f.root, "home", "user", ".local", "share", "applications")
	// A hand-dropped entry, which is exactly what the button exists for (D19).
	if err := os.MkdirAll(apps, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apps, "dropped.desktop"),
		[]byte("[Desktop Entry]\nType=Application\nName=Dropped\nExec=/usr/bin/miniapp %F\nMimeType=application/x-dropped;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := f.model(t)

	missing, stale := m.CacheStaleNow()
	if !stale {
		t.Fatal("the cache is not reported stale")
	}
	if !hasType(missing, "application/x-dropped") {
		t.Errorf("CacheStaleNow misses the dropped type: %v", missing)
	}
	note := m.CacheStaleReport()
	if note == "" {
		t.Error("no banner sentence")
	}
	var withAction bool
	for _, b := range m.Banners() {
		if b.Action == ActionRebuild {
			withAction = true
		}
	}
	if !withAction {
		t.Errorf("no banner carries the Rebuild action: %+v", m.Banners())
	}
	if err := m.BannerAction(ActionRebuild); err != nil {
		t.Fatal(err)
	}
	p := m.Plan()
	if p == nil || len(p.Writes) != 1 {
		t.Fatalf("the rebuild planned %d writes", len(p.Writes))
	}
	if got := p.Writes[0].Path; filepath.Base(got) != "mimeinfo.cache" {
		t.Errorf("the rebuild writes %s, want the user mimeinfo.cache", got)
	}
	if err := m.Apply(); err != nil {
		t.Fatal(err)
	}
	cache := mustRead(t, filepath.Join(apps, "mimeinfo.cache"))
	if !strings.Contains(cache, "application/x-dropped=dropped.desktop;") {
		t.Errorf("the rebuilt cache misses the dropped entry:\n%s", cache)
	}
	if _, stale := m.CacheStaleNow(); stale {
		t.Error("the cache is still stale after the rebuild")
	}
	for _, b := range m.Banners() {
		if b.Action == ActionRebuild {
			t.Errorf("the banner is still asking for a rebuild: %q", b.Text)
		}
	}
}

// ------------------------------------------------------------- the fixture root ---

// TestRootFixtureShowsEveryBadge runs the model over testdata/root-fixture —
// the same tree `make demo-rooted` opens — so the demo cannot rot into a
// screenshot that the tests do not cover.
func TestRootFixtureShowsEveryBadge(t *testing.T) {
	root := filepath.Join(testdataDir(t), "root-fixture")
	if _, err := os.Stat(root); err != nil {
		t.Skipf("no %s", root)
	}
	t.Setenv("HOME", "/home/user")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CONFIG_DIRS", "/etc/xdg")
	t.Setenv("XDG_DATA_DIRS", "/usr/local/share:/usr/share")
	t.Setenv("XDG_CURRENT_DESKTOP", "XFCE")
	t.Setenv("XDG_MENU_PREFIX", "xfce-")
	t.Setenv("ZENDEF_ROOT", root)
	t.Setenv("PATH", filepath.Join(root, "usr", "bin"))
	t.Setenv("LANG", "en_US.UTF-8")

	m := mustModel(t, xdg.Load())

	// The banners: the shadow that wins (F22) and the stale database (F19).
	var sawShadow, sawStale bool
	for _, b := range m.Banners() {
		switch {
		case strings.Contains(b.Text, "xfce-mimeapps.list"):
			sawShadow = true
		case b.Action == ActionRebuild:
			sawStale = true
		}
	}
	if !sawShadow {
		t.Error("the shadow banner is missing")
	}
	if !sawStale {
		t.Error(" the stale-cache banner is missing — the fixture's mimeinfo.cache must be out of date")
	}

	m.SetTab(TabApps)
	rows := m.AppRows()
	byID := map[string]AppRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	// Every §5.5 badge at once.
	wants := []struct{ id, badge string }{
		{"handwritten.desktop", ""},                               // user + a type the cache lacks
		{"notexecutable.desktop", "not executable"},               // ExecNotExecutable
		{"deadportable.desktop", "binary not found"},              // F20
		{"ai.storyteller.photocraft.desktop", "binary not found"}, // an AppImage on disk
		{"alacritty.desktop", "no %f or %u"},                      // no field code
		{"cartes-geo-handler.desktop", "NoDisplay"},               // hidden from menus
		{"hidden-shadow.desktop", "Hidden"},                       // hidden entirely
		{"org.kde.kate.desktop", "another entry points at this binary"},
	}
	for _, w := range wants {
		r, ok := byID[w.id]
		if !ok {
			t.Errorf("%s is not in the demo list", w.id)
			continue
		}
		if w.badge != "" && !hasBadge(r.Badges, w.badge) {
			t.Errorf("%s badges = %q, want %q", w.id, r.Badges, w.badge)
		}
	}
	if hw := byID["handwritten.desktop"]; !hw.IsUser {
		t.Error("the hand-dropped entry is not marked as a user entry")
	}
	// The provenance the whole tab is about: text/plain is owned by the user file.
	if r := findRow(m.Rows(), "text/plain"); r == nil {
		t.Error("no text/plain row")
	} else if r.OwnerBadge != "user" || !strings.Contains(r.OwnerPath, ".config/mimeapps.list") {
		t.Errorf("text/plain provenance = %q %q", r.OwnerBadge, r.OwnerPath)
	}
	// And the shadow owns text/html (F22).
	if r := findRow(m.Rows(), "text/html"); r == nil {
		t.Error("no text/html row")
	} else if r.OwnerBadge != "shadow" {
		t.Errorf("text/html owner = %q, want shadow", r.OwnerBadge)
	}
}

// ------------------------------------------------------------------ helpers ---

func hasType(ts []mime.Type, want string) bool {
	for _, t := range ts {
		if string(t) == want {
			return true
		}
	}
	return false
}

func appRowMatches(r AppRow, q string) bool {
	return strings.Contains(strings.ToLower(r.ID), q) ||
		strings.Contains(strings.ToLower(r.Name), q) ||
		strings.Contains(strings.ToLower(r.Exec), q)
}

func selectAppByID(t *testing.T, m *Model, id string) {
	t.Helper()
	m.SetTab(TabApps)
	for i, r := range m.AppRows() {
		if r.ID == id {
			m.SelectApp(i)
			return
		}
	}
	t.Fatalf("%s is not in the Applications list", id)
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func planPaths(ws []mimeapps.Write) string {
	var b strings.Builder
	for _, w := range ws {
		b.WriteString(w.Path + "\n")
	}
	return b.String()
}
