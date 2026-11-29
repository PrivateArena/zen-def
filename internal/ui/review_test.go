package ui

// Regression tests for the phase-7 review. Each one reproduces the concrete
// trigger the reviewer measured, and asserts the plan rule it violated
// (F19, F20, F22, Q2, D9, F34).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/mime"
	"zen-def/internal/mimeapps"
)

const userAppsRel = "home/user/.local/share/applications"

// writeUserEntry puts a .desktop file in the fixture's user applications dir.
func writeUserEntry(t *testing.T, f *fixture, id, body string) string {
	t.Helper()
	rel := userAppsRel + "/" + id
	f.write(rel, body)
	return f.path(rel)
}

// walk the wizard to step 4, where the plan is built.
func wizardToPreview(t *testing.T, m *Model) *Wizard {
	t.Helper()
	for i := 1; i < 4; i++ {
		if err := m.WizardNext(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	w := m.WizardData()
	if w.Plan == nil {
		t.Fatalf("no plan at step 4: %s", w.Err)
	}
	return w
}

func cacheBytes(t *testing.T, p *mimeapps.Plan) string {
	t.Helper()
	for _, w := range p.Writes {
		if strings.HasSuffix(w.Path, "mimeinfo.cache") {
			return string(w.Bytes)
		}
	}
	t.Fatalf("the plan writes no mimeinfo.cache: %+v", p.Writes)
	return ""
}

func warnHas(p *mimeapps.Plan, code, needle string) bool {
	for _, w := range p.Warnings {
		if w.Code == code && strings.Contains(w.Msg, needle) {
			return true
		}
	}
	return false
}

// HIGH 1 — narrowing an entry's types must narrow the cache with it.
//
// The directory scan reads the entry as it is ON DISK, so a plain "add" of the
// new type list leaves the old types naming the id: "Open With" keeps offering
// an app that no longer claims the type, and CacheStale only looks for
// declared-but-not-cached, so Rebuild would never heal it either (F19).
func TestEditNarrowingTypesDropsThemFromTheCache(t *testing.T) {
	f := newFixture(t)
	writeUserEntry(t, f, "zenwide.desktop",
		"[Desktop Entry]\nType=Application\nName=Wide\nExec=/usr/bin/miniapp %U\nIcon=miniapp\nMimeType=text/html;text/xml;\n")
	// The user cache indexes the user directory only (F10), so the other
	// claimant of text/html has to be a user entry: firefox.desktop is one.
	f.write(userAppsRel+"/mimeinfo.cache",
		"[MIME Cache]\ntext/html=firefox.desktop;zenwide.desktop;\ntext/xml=zenwide.desktop;\n")
	m := f.model(t)

	if err := m.BeginEdit("zenwide.desktop"); err != nil {
		t.Fatalf("BeginEdit: %v", err)
	}
	m.EditorSet("types", "text/plain")
	e := m.EditorData()
	if e.Plan == nil {
		t.Fatalf("no plan: %s", e.Err)
	}
	cache := cacheBytes(t, e.Plan)
	for _, gone := range []string{"text/html", "text/xml"} {
		if strings.Contains(cache, gone+"=zenwide.desktop") {
			t.Errorf("the cache still names zenwide.desktop under %s:\n%s", gone, cache)
		}
	}
	if !strings.Contains(cache, "text/plain=zenwide.desktop;") {
		t.Errorf("the type it now declares is missing:\n%s", cache)
	}
	// The id is dropped, not the line: the other user claimant survives.
	if !strings.Contains(cache, "text/html=firefox.desktop;") {
		t.Errorf("firefox.desktop was removed from text/html along with it:\n%s", cache)
	}
}

// The same trap on Q2's documented alternative: a canonical rewrite of an
// existing entry, which declares fewer types than the file on disk.
func TestWizardCanonicalRewriteNarrowsTheCacheToo(t *testing.T) {
	f := newFixture(t)
	writeUserEntry(t, f, "zenwide.desktop",
		"[Desktop Entry]\nType=Application\nName=Wide\nExec=/usr/bin/miniapp %U\nIcon=miniapp\nMimeType=text/html;text/xml;\n")
	f.write(userAppsRel+"/mimeinfo.cache",
		"[MIME Cache]\ntext/html=zenwide.desktop;\ntext/xml=zenwide.desktop;\n")
	m := f.model(t)

	m.BeginWizard()
	m.WizardSetBinary(filepath.Join(f.root, "usr", "bin", "miniapp"))
	w := m.WizardData()
	if !w.EditExisting || w.ID != "zenwide.desktop" {
		t.Fatalf("the wizard did not adopt the entry that already runs the binary: %+v", w)
	}
	m.WizardSetEditExisting(false) // "write a canonical entry" instead
	for r := range m.WizardData().Roles {
		m.WizardToggleRole(r, false)
	}
	m.WizardToggleRole(mime.RoleTextEditor, true)
	w = wizardToPreview(t, m)

	cache := cacheBytes(t, w.Plan)
	for _, gone := range []string{"text/html", "text/xml"} {
		if strings.Contains(cache, gone+"=zenwide.desktop") {
			t.Errorf("%s still names zenwide.desktop after the rewrite:\n%s", gone, cache)
		}
	}
	if !strings.Contains(cache, "text/plain=zenwide.desktop;") {
		t.Errorf("the type it now declares is absent:\n%s", cache)
	}
}

// HIGH 2, trigger A — a hand-made entry exists; the user registers another
// build (which suggests a different id) and then types the existing id, exactly
// as the collision note invites. Before the fix the canonical rendering was
// written OVER the hand-made file, losing keys zen-def never wrote (Q2, F34).
func TestWizardTypeIDAfterBinaryEditsInPlace(t *testing.T) {
	f := newFixture(t)
	p := writeUserEntry(t, f, "zenhand.desktop",
		"[Desktop Entry]\nType=Application\nName=My Hand Made One\nX-handy=yes\nStartupNotify=true\nExec=/usr/bin/miniapp %u\nIcon=miniapp\n")
	m := f.model(t)

	m.BeginWizard()
	m.WizardSetBinary(filepath.Join(f.root, "usr", "bin", "miniapp"))
	m.WizardSetID("zenhand.desktop") // the same id, typed by hand
	w := m.WizardData()
	if !w.EditExisting || filepath.Base(w.ExistingUser) != "zenhand.desktop" {
		t.Fatalf("typing the id lost the in-place target: edit=%v existing=%q", w.EditExisting, w.ExistingUser)
	}
	m.WizardToggleRole(mime.RoleWebBrowser, true)
	w = wizardToPreview(t, m)
	if got := writePaths(w.Plan.Writes)[0]; got != p {
		t.Errorf("write #1 = %s, want the hand-made file %s", got, p)
	}
	if err := m.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got := mustRead(t, p)
	for _, keep := range []string{"X-handy=yes", "StartupNotify=true", "Name=My Hand Made One"} {
		if !strings.Contains(got, keep) {
			t.Errorf("editing in place lost %q:\n%s", keep, got)
		}
	}
}

// HIGH 2, trigger B — the mirror order: pick the binary (which adopts the
// existing entry) THEN type a different id. The merged entry used to be written
// under the new name while the original stayed behind: one binary, two entries,
// and a checkbox still claiming an in-place edit.
func TestWizardTypedNewIDLeavesTheOriginalAlone(t *testing.T) {
	f := newFixture(t)
	p := writeUserEntry(t, f, "zenhand.desktop",
		"[Desktop Entry]\nType=Application\nName=Hand\nExec=/usr/bin/miniapp %u\n")
	m := f.model(t)

	m.BeginWizard()
	m.WizardSetBinary(filepath.Join(f.root, "usr", "bin", "miniapp"))
	if !m.WizardData().EditExisting {
		t.Fatalf("the wizard did not adopt the entry that already runs this binary")
	}
	m.WizardSetID("zenbrand-new.desktop")
	w := m.WizardData()
	if w.EditExisting {
		t.Errorf("the id no longer names the adopted entry, but the dialog still claims an in-place edit")
	}
	if !strings.Contains(w.Collision, "zenhand.desktop") {
		t.Errorf("nothing says the original entry survives: %q", w.Collision)
	}
	m.WizardToggleRole(mime.RoleWebBrowser, true)
	w = wizardToPreview(t, m)
	for _, pth := range writePaths(w.Plan.Writes) {
		if pth == p {
			t.Errorf("the plan writes over the entry it said it would leave alone: %s", pth)
		}
	}
	if err := m.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := mustRead(t, p); !strings.Contains(got, "Name=Hand") {
		t.Errorf("the original changed:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(p), "zenbrand-new.desktop")); err != nil {
		t.Errorf("the new entry was not written: %v", err)
	}
}

// HIGH 3 — "unset those defaults" must not promise defaults the plan cannot
// reach: text/html is owned by the shadow file (F22), so deleting our line
// leaves it pointing at a file that no longer exists (F20).
func TestRemoveNamesTheDefaultsItCannotUnset(t *testing.T) {
	f := newFixture(t)
	f.withDesktop("xfce")
	p := writeUserEntry(t, f, "zenrm.desktop",
		"[Desktop Entry]\nType=Application\nName=Remove Me\nExec=/usr/bin/miniapp %u\n")
	f.registry("[Default Applications]\ntext/xml=zenrm.desktop\n")
	f.shadow("xfce", "[Default Applications]\ntext/html=zenrm.desktop\n")
	m := f.model(t)

	if err := m.BeginRemove("zenrm.desktop"); err != nil {
		t.Fatalf("BeginRemove: %v", err)
	}
	r := m.RemovalData()
	if r.Plan == nil {
		t.Fatalf("no plan: %s", r.Err)
	}
	if len(r.Dangling) != 2 {
		t.Fatalf("dangling = %v, want both types", r.Dangling)
	}
	if len(r.NotUnset) != 1 || r.NotUnset[0] != mime.Type("text/html") {
		t.Errorf("NotUnset = %v, want [text/html] (the shadow owns it)", r.NotUnset)
	}
	if strings.Contains(r.PlanText, "text/html: zenrm.desktop") {
		t.Errorf("the preview claims it unsets text/html:\n%s", r.PlanText)
	}
	if !strings.Contains(r.PlanText, "xfce-mimeapps.list") {
		t.Errorf("the preview never names the file that keeps the type:\n%s", r.PlanText)
	}
	if !warnHas(r.Plan, mimeapps.WarnShadowed, "text/html") {
		t.Errorf("no SHADOWED warning naming text/html: %+v", r.Plan.Warnings)
	}
	if err := m.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("the entry survived the removal")
	}
	if !strings.Contains(m.Status().Text, "text/html") {
		t.Errorf("the receipt stays silent about the type that still points at it: %q", m.Status().Text)
	}
}

// MED 4 — a removal whose registry cannot be read leaves a nil plan; the dialog
// must show the error rather than panic on the button label. Tested at the model
// level (the widget guard is checked by the live run).
func TestRemoveWithAnUnreadableRegistryHasNoPlan(t *testing.T) {
	f := newFixture(t)
	f.withDesktop("xfce")
	writeUserEntry(t, f, "zenrm.desktop",
		"[Desktop Entry]\nType=Application\nName=Remove Me\nExec=/usr/bin/miniapp %u\n")
	f.shadow("xfce", "[Default Applications]\ntext/html=zenrm.desktop\n")
	// A directory where the registry file should be: reading it fails.
	if err := os.MkdirAll(f.path("home/user/.config/mimeapps.list"), 0o700); err != nil {
		t.Fatal(err)
	}
	m := f.model(t)
	if err := m.BeginRemove("zenrm.desktop"); err != nil {
		t.Skipf("BeginRemove already refuses: %v", err)
	}
	r := m.RemovalData()
	if r.Err == "" {
		t.Errorf("no error even though the registry cannot be read: plan=%v", r.Plan != nil)
	}
	if r.Plan == nil && len(r.Dangling) == 0 {
		t.Skip("the shadow's default was not seen at all, so there is nothing to plan")
	}
}

// MED 5 — D9's fix has to be a control the user can tick, not a sentence
// describing one.
func TestTheFieldCodePatchIsOfferedAndApplied(t *testing.T) {
	f := newFixture(t)
	p := writeUserEntry(t, f, "zennourl.desktop",
		"[Desktop Entry]\nType=Application\nName=No URL\nExec=/usr/bin/miniapp %F\nIcon=miniapp\n")
	m := f.model(t)

	m.SetQuery("https")
	m.Select(indexOfRowType(m.Rows(), "x-scheme-handler/https"))
	i := candidateIndex(m.DetailData(), "zennourl.desktop")
	if i < 0 {
		t.Fatalf("zennourl.desktop is not offered for a URL type: %+v", m.DetailData().Candidates)
	}
	m.PickCandidate(i)
	m.BuildPlan()
	if m.Plan() == nil {
		t.Fatalf("no plan")
	}
	label := m.PatchOffered()
	if label == "" {
		t.Fatalf("no patch offered for an entry whose Exec has no %%u: %+v", m.Plan().Warnings)
	}
	if !warnHas(m.Plan(), mimeapps.WarnNoFieldCode, label) {
		t.Errorf("the warning does not name the checkbox the dialog draws: %+v", m.Plan().Warnings)
	}
	before := len(m.Plan().Writes)
	m.SetPatchExec(true)
	if len(m.Plan().Writes) <= before {
		t.Fatalf("ticking the option changed no plan: %d writes before, %d after", before, len(m.Plan().Writes))
	}
	var patched string
	for _, w := range m.Plan().Writes {
		if w.Path == p {
			patched = string(w.Bytes)
		}
	}
	if !strings.Contains(patched, "%u") {
		t.Errorf("the planned entry does not take a URL:\n%s", patched)
	}
	if err := m.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := mustRead(t, p); !strings.Contains(got, "%u") {
		t.Errorf("the entry on disk still cannot take a URL:\n%s", got)
	}
}

// MED 6 — a dimmed control keeps its hit area in Gio, so the model is the place
// that refuses: clicking Rebuild or Edit behind the wizard used to replace the
// pending plan and then get thrown away by Cancel.
func TestBodyControlsAreInertBehindADialog(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)
	m.SetTab(TabApps)
	m.BeginWizard()
	if m.DialogOpen() != DialogWizard {
		t.Fatalf("the wizard did not open")
	}
	m.SetTab(TabTypes)
	if m.Tab() != TabApps {
		t.Errorf("the tab changed behind the dialog: %v", m.Tab())
	}
	if err := m.BeginEdit("miniapp.desktop"); err == nil {
		t.Error("BeginEdit opened a second dialog under the wizard")
	}
	if err := m.BeginRemove("miniapp.desktop"); err == nil {
		t.Error("BeginRemove opened a second dialog under the wizard")
	}
	if err := m.BannerAction("Rebuild desktop database"); err == nil {
		t.Error("a banner action replaced the wizard's plan")
	}
	m.WizardCancel()
	if m.Tab() != TabApps {
		t.Errorf("the tab moved after all: %v", m.Tab())
	}
}

// LOW 6 — a catalog read that started before our write must not undo it.
func TestStaleCatalogDeliveryIsDropped(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.Drain()
	fresh := len(m.Apps())
	if fresh == 0 {
		t.Fatal("the fixture catalog is empty")
	}
	m.reloadCatalog() // what a write does: a fresh scan, a new generation
	// The startup goroutine's delivery, now stale: it carries no apps.
	m.post(Msg{Gen: m.gen - 1, Kind: MsgApps, Apps: nil})
	m.Drain()
	if got := len(m.Apps()); got != fresh {
		t.Errorf("a stale delivery replaced the fresh catalog: %d rows, want %d", got, fresh)
	}
	// A delivery from the current generation still applies, or the guard would
	// simply switch the catalog off.
	m.post(Msg{Gen: m.gen, Kind: MsgApps, Apps: m.Apps()[:1]})
	m.Drain()
	if got := len(m.Apps()); got != 1 {
		t.Errorf("a current-generation delivery was dropped too: %d rows", got)
	}
	m.post(Msg{Gen: m.gen, Kind: MsgApps, Apps: nil})
	m.Drain()
}

// LOW 1 — clearing a field removes the key; the editor must not invent
// `Icon=` / `MimeType=` lines (F34's "zero keys added or lost").
func TestEditorClearingAFieldRemovesTheKey(t *testing.T) {
	f := newFixture(t)
	p := writeUserEntry(t, f, "zenclear.desktop",
		"[Desktop Entry]\nType=Application\nName=Clear\nExec=/usr/bin/miniapp %u\nIcon=miniapp\nMimeType=text/plain;\n")
	m := f.model(t)

	if err := m.BeginEdit("zenclear.desktop"); err != nil {
		t.Fatalf("BeginEdit: %v", err)
	}
	m.EditorSet("icon", "")
	m.EditorSet("types", "")
	e := m.EditorData()
	if e.Plan == nil {
		t.Fatalf("no plan: %s", e.Err)
	}
	body := string(e.Plan.Writes[0].Bytes)
	for _, bad := range []string{"Icon=\n", "MimeType=\n"} {
		if strings.Contains(body, bad) {
			t.Errorf("the renderer invented an empty key %q:\n%s", bad, body)
		}
	}
	if err := m.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := mustRead(t, p); strings.Contains(got, "Icon=") {
		t.Errorf("the file kept an Icon= line with no value:\n%s", got)
	}
}
