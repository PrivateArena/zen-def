package ui

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zen-def/internal/config"
	"zen-def/internal/desktop"
	"zen-def/internal/mime"
	"zen-def/internal/mimeapps"
	"zen-def/internal/xdg"
)

// The behaviours phase 6 owes the plan, tested as data: every assertion below
// reads a string or an index the Model produced, never a widget. The
// fixtures are rooted (plan D18), so nothing here can touch ~/.config.

// ---------------------------------------------------------------- item 1 ---
// NewModel on a rooted fixture: starts, produces rows, customised first.

// TestPendingCountsTheLoaderTable is the async-load-count pin: the spinner
// waits for exactly the deliveries load() makes, because both read the same
// loaders table — no magic 3 that a fourth delivery would leave spinning.
func TestPendingCountsTheLoaderTable(t *testing.T) {
	f := newFixture(t)
	m := mustModel(t, f.env()) // drained: pending reached 0
	if m.pending != 0 {
		t.Fatalf("after the drain pending = %d, want 0", m.pending)
	}
	m.Start(func() {})
	if got := m.pending; got != len(loaders) {
		t.Fatalf("after Start pending = %d, want len(loaders) = %d", got, len(loaders))
	}
	// Every loader posts: the drain must end the wait (the loop is the one
	// mustModel uses; a loader that never posts would keep m.Busy() true).
	for i := 0; i < 2000 && m.Busy(); i++ {
		m.Drain()
		time.Sleep(time.Millisecond)
	}
	m.Drain()
	if m.Busy() {
		t.Fatal("a loader in the table never posted: the drain hung")
	}
	if len(loaders) < 1 {
		t.Error("the loaders table is empty")
	}
	// Names are set, so a failure message can say WHICH delivery hung.
	for i, l := range loaders {
		if l.name == "" {
			t.Errorf("loader %d has no name", i)
		}
	}
}

func TestNewModelOnFixtureStartsAndPinsCustomisedFirst(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\nimage/png=miniapp.desktop\n")
	m := f.model(t)

	rows := m.Rows()
	if len(rows) < 10 {
		t.Fatalf("Rows() = %d rows, want a real universe (types + schemes + registry keys)", len(rows))
	}
	// x-scheme-handler/* is not in shared-mime-info (F9): without the built-in
	// seed the headline type of T1 would have no row at all.
	if findRow(rows, "x-scheme-handler/https") == nil {
		t.Errorf("no row for x-scheme-handler/https — F9's built-in schemes are missing")
	}
	// A key that exists only in [Default Applications] is a first-class row (F23).
	f2 := newFixture(t)
	f2.registry("[Default Applications]\ntext/x-only-in-defaults=somewhere.desktop\n")
	if findRow(f2.model(t).Rows(), "text/x-only-in-defaults") == nil {
		t.Error("a type that exists only in [Default Applications] is not a row (F23)")
	}

	// The two customised types must lead the list, in the model's own order.
	got := m.RowsFor("")
	if n := len(got); n == 0 {
		t.Fatal("RowsFor(\"\") is empty")
	}
	firstPlain, firstPNG := indexOfRowType(got, "text/plain"), indexOfRowType(got, "image/png")
	lastCustom, firstPlainRow := -1, len(got)
	for i, r := range got {
		if r.Customised {
			lastCustom = i
		} else if firstPlainRow == len(got) {
			firstPlainRow = i
		}
	}
	if firstPlain < 0 || firstPNG < 0 {
		t.Fatalf("customised types missing from the list: %v", firstTypes(got, 5))
	}
	if lastCustom > firstPlainRow {
		t.Errorf("customised rows are not pinned first: last customised at %d, first plain at %d (%v)",
			lastCustom, firstPlainRow, firstTypes(got, 6))
	}
	for _, r := range got {
		if r.Customised && r.Explicit == "" {
			t.Errorf("%s: Customised without an explicit default", r.Type)
		}
		if s := string(r.Type); s != strings.ToLower(s) {
			t.Errorf("row type %q is not normalised (F23)", r.Type)
		}
	}
	if got[0].Type != "image/png" {
		t.Errorf("row 0 = %s, want image/png (both customised rows keep the database order between themselves): %v",
			got[0].Type, firstTypes(got, 4))
	}

	// RowsFor must be a pure read: the query and the visible list unchanged.
	if m.QueryShown() != "" {
		t.Errorf("QueryShown() = %q, want the empty query", m.QueryShown())
	}
	if len(m.Rows()) != len(rows) {
		t.Error("RowsFor changed the model's row list")
	}
	if m.WriteTarget() != f.path("home/user/.config/mimeapps.list") {
		t.Errorf("WriteTarget() = %q, want the rooted user registry", m.WriteTarget())
	}
	if status := m.Status().Text; !strings.Contains(status, m.WriteTarget()) {
		t.Errorf("initial status %q does not name the file a write would touch", status)
	}
}

func TestNewModelRefusesAnUnresolvableHome(t *testing.T) {
	// Plan §5.1: no $HOME is not fatal to the Env, but the app has nowhere to
	// write, so the model must say so instead of drawing an empty window.
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("ZENDEF_ROOT", "")
	// The settings a build with no $HOME would be handed: the shipped defaults,
	// nowhere to write them. NewModel takes them rather than going to look, the
	// way main does.
	if _, err := NewModel(xdg.LoadUnder(""), config.Default(), config.Location{}, nil); err == nil {
		t.Fatal("NewModel with no $HOME returned no error")
	}
}

// ---------------------------------------------------------------- item 2 ---
// Search: the tiered list, the app-name half of the search, and a path.

func TestSearchConfSurfacesTextTypes(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)

	m.SetQuery("conf")
	rows := m.Rows()
	if len(rows) == 0 {
		t.Fatal(`SetQuery("conf") found nothing`)
	}
	top := rows[0]
	if !strings.HasPrefix(string(top.Type), "text/") {
		t.Errorf("top hit for %q is %s, want a text/* type (%v)", "conf", top.Type, rowTypes(rows))
	}
	if findRow(rows, "text/x-conf") == nil {
		t.Errorf("text/x-conf (segment-exact for \"conf\") is not in the results: %v", rowTypes(rows))
	}
	if d := m.DetailData(); d == nil || d.Type != top.Type {
		t.Errorf("the detail pane did not follow the new top row: %+v", d)
	}
	if d := m.DetailData(); d.Description == "" {
		t.Error("the streamed descriptions never landed: Detail.Description is empty")
	}
	// The plan's T2 sentence: "conf" is how the user reaches text/plain.
	m.SetQuery("plain")
	if findRow(m.Rows(), "text/plain") == nil {
		t.Error(`SetQuery("plain") does not surface text/plain`)
	}
}

func TestSearchMatchesAnInstalledAppName(t *testing.T) {
	// Mimic's lesson: people search for "kate", not for "org.kde.kate.desktop".
	f := newFixture(t)
	m := f.model(t)
	m.SetQuery("kate")
	if findRow(m.Rows(), "text/plain") == nil {
		t.Errorf(`searching "kate" must add the types kate declares; got %v`, rowTypes(m.Rows()))
	}
	if findRow(m.Rows(), "inode/directory") == nil {
		t.Error(`searching "kate" missed inode/directory, the other type kate declares`)
	}
}

func TestPathQueryReportsHowTheTypeWasFound(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)

	// A real path with no matching glob: F5 — shared-mime-info has no *.conf
	// rule, so the answer must come from the content and SAY so.
	plain := filepath.Join(testdataDir(t), "conf", "plain.conf")
	m.SetQuery(plain)
	rows := m.Rows()
	r := findRow(rows, "text/plain")
	if r == nil {
		t.Fatalf("%s resolved to %v, want text/plain", plain, rowTypes(rows))
	}
	if r.Found != "content" {
		t.Errorf("row.Found = %q, want \"content\"", r.Found)
	}
	d := m.DetailData()
	if d == nil || d.Type != "text/plain" {
		t.Fatalf("detail = %+v, want text/plain", d)
	}
	if d.Found != "content" {
		t.Errorf("Detail.Found = %q, want \"content\" (the pane prints %q)", d.Found, "Detected from: "+d.Found)
	}

	// A shell script has no glob either and sniffs as its own type, which the
	// database has never heard of in this fixture: it must still be a row.
	sheb := filepath.Join(testdataDir(t), "conf", "sheb.conf")
	m.SetQuery(sheb)
	if findRow(m.Rows(), "text/x-shellscript") == nil {
		t.Errorf("%s resolved to %v, want text/x-shellscript", sheb, rowTypes(m.Rows()))
	}
	if got := m.DetailData().Found; got != "content" {
		t.Errorf("Found = %q, want \"content\"", got)
	}

	// A name the glob rules DO answer must report "extension", not "content".
	dir := t.TempDir()
	txt := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(txt, []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.SetQuery(txt)
	r = findRow(m.Rows(), "text/plain")
	if r == nil {
		t.Fatalf("%s resolved to %v, want text/plain", txt, rowTypes(m.Rows()))
	}
	if r.Found != "extension" {
		t.Errorf("row.Found = %q, want \"extension\" (a *.txt rule answered)", r.Found)
	}
	if got := m.DetailData().Found; got != "extension" {
		t.Errorf("Detail.Found = %q, want \"extension\"", got)
	}

	// A "~" path resolves through the Env, never through os.Getenv.
	m.SetQuery("~/elsewhere.txt")
	if m.QueryShown() != "~/elsewhere.txt" {
		t.Errorf("QueryShown() = %q, want the text the user typed", m.QueryShown())
	}

	// And a query that is not a path is not treated as one.
	m.SetQuery("plain")
	if r := findRow(m.Rows(), "text/plain"); r == nil || r.Found != "" {
		t.Errorf(`a plain word query must not carry a "Detected from" marker: %+v`, r)
	}
}

// ---------------------------------------------------------------- item 3 ---
// F21: nothing set is not the same as something set.

func TestNoExplicitDefaultSelectsNothing(t *testing.T) {
	f := newFixture(t)
	// [Added Associations] only: an Open With list is NOT a default.
	f.registry("[Added Associations]\ntext/plain=org.kde.kate.desktop;miniapp.desktop;\n")
	m := f.model(t)

	m.SetQuery("plain")
	r := findRow(m.Rows(), "text/plain")
	if r == nil {
		t.Fatalf("text/plain missing from %v", rowTypes(m.Rows()))
	}
	if r.Customised {
		t.Error("[Added Associations] alone made the row look customised")
	}
	if !strings.HasPrefix(r.Default, "no default set") && !strings.HasPrefix(r.Default, "none set") {
		t.Errorf("Row.Default = %q, want a \"no default set\" phrasing", r.Default)
	}
	d := m.DetailData()
	if d.SelCandidate != -1 {
		t.Errorf("SelCandidate = %d, want -1: nothing may be pre-picked (F21)", d.SelCandidate)
	}
	for i, c := range d.Candidates {
		if c.Picked {
			t.Errorf("candidate %d (%s) is ticked although no file names a default", i, c.ID)
		}
	}
	if !strings.Contains(d.Header, "no default set") {
		t.Errorf("Detail.Header = %q, want the honest \"no default set\" line", d.Header)
	}
	if d.Implicit == "" {
		t.Error("Detail.Implicit is empty: the pane must still say what would open it")
	}
	if m.CanAssign() {
		t.Error("CanAssign() is true with nothing picked")
	}
	if m.CanUnset() {
		t.Error("CanUnset() is true for a default no file names (F21: never offer to undo a guess)")
	}

	// A plan needs a deliberate pick first.
	m.BuildPlan()
	if m.Plan() != nil {
		t.Error("BuildPlan produced a plan with nothing picked")
	}
	if m.PlanErr() == nil {
		t.Error("BuildPlan with nothing picked reported no error")
	}
	i := candidateIndex(d, "miniapp.desktop")
	m.PickCandidate(i)
	if !m.CanAssign() {
		t.Error("CanAssign() is false after picking a candidate")
	}
	m.BuildPlan()
	p := m.Plan()
	if p == nil {
		t.Fatalf("BuildPlan after a pick: %v", m.PlanErr())
	}
	mustContain(t, "plan preview", p.Preview(), "text/plain: (none) → miniapp.desktop")
	if m.DialogOpen() != DialogPreview {
		t.Error("DialogOpen() after a real plan is not DialogPreview")
	}
	m.CancelPlan()
	if m.Plan() != nil || m.DialogOpen() != DialogNone {
		t.Error("CancelPlan left the plan open")
	}
}

func TestImplicitGuessSkipsHiddenEntries(t *testing.T) {
	// F21/F20: the implicit value is "what a consumer would pick". A Hidden=true
	// entry is treated as deleted by a consumer (desktop-entry spec), so it must
	// never be the guess — the fixture's own mimeinfo.cache is the witness: it
	// names miniapp.desktop for text/plain, and no Hidden entry appears.
	f := newFixture(t)
	// A user entry on a binary the fixture really ships: the user directory
	// beats every system one, so this id must lead the consumer's order (F19).
	f.write("home/user/.local/share/applications/my-kate.desktop",
		"[Desktop Entry]\nType=Application\nName=My Kate\nExec=kate -b %U\nMimeType=text/plain;\n")
	m := f.model(t)
	m.SetQuery("plain")
	r := findRow(m.Rows(), "text/plain")
	if r == nil {
		t.Fatal("no text/plain row")
	}
	if r.Implicit != "my-kate.desktop" {
		t.Errorf("implicit = %q, want my-kate.desktop (the user directory is first, F19)", r.Implicit)
	}
	if r.Implicit == "hidden-shadow.desktop" {
		t.Error("a Hidden=true entry was offered as the consumer's guess")
	}
	// The header the pane prints for a type with no explicit default.
	m.Select(indexOfRowType(m.Rows(), "text/plain"))
	if d := m.DetailData(); !strings.Contains(d.Header, "My Kate") {
		t.Errorf("Header = %q, want the implicit entry's Name in the sentence", d.Header)
	}

	// And where every claimant is unreachable, there is no guess at all: F20
	// says a consumer will not launch a dead Exec, so it must not be named here
	// (the fixture's three text/html handlers all point outside the root).
	m.SetQuery("html")
	if r := findRow(m.Rows(), "text/html"); r == nil || r.Implicit != "" {
		t.Errorf("implicit for text/html = %+v, want no guess (every handler's Exec is dead)", r)
	}
}

// ---------------------------------------------------------------- item 4 ---
// F20: an unreachable Exec is still the explicit default, and is labelled.

func TestDeadExecDefaultIsListedAndBadged(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/html=deadportable.desktop\n")
	m := f.model(t)

	m.SetQuery("html")
	r := findRow(m.Rows(), "text/html")
	if r == nil {
		t.Fatalf("text/html missing from %v", rowTypes(m.Rows()))
	}
	if !r.Customised || r.Explicit != "deadportable.desktop" {
		t.Errorf("row = %+v, want the dead app shown as the explicit default (never hidden, D15)", r)
	}
	d := m.DetailData()
	if d.SelCandidate < 0 {
		t.Fatal("the explicit default is not pre-picked")
	}
	picked := d.Candidates[d.SelCandidate]
	if picked.ID != "deadportable.desktop" {
		t.Fatalf("pre-picked %q, want deadportable.desktop", picked.ID)
	}
	if !picked.Dead {
		t.Error("the dead app is not flagged Dead")
	}
	if !hasBadge(picked.Badges, "binary not found") {
		t.Errorf("badges = %v, want the exact badge \"binary not found\"", picked.Badges)
	}
	if !strings.Contains(d.Header, "deadportable.desktop") {
		t.Errorf("Detail.Header = %q, want it to name the dead default", d.Header)
	}
	// The plan warns about it before the write happens (F20, §5.4).
	m.PickCandidate(candidateIndex(d, "firefox.desktop"))
	m.BuildPlan()
	p := m.Plan()
	if p == nil {
		t.Fatalf("no plan: %v", m.PlanErr())
	}
	if w := execWarning(p.Warnings); w == "" {
		t.Errorf("warnings = %v, want an EXEC_MISSING warning naming the target", p.Warnings)
	}
	// The dead app itself: same warning when the plan is about to keep it.
	m.PickCandidate(candidateIndex(m.DetailData(), "deadportable.desktop"))
	m.BuildPlan()
	if w := execWarning(m.Plan().Warnings); w == "" {
		t.Errorf("re-picking the dead default produced no warning: %v", m.Plan().Warnings)
	}
}

func TestCandidateOrderRoleThenDeclaresThenRestThenDead(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.SetQuery("plain")
	d := m.DetailData()
	if len(d.Candidates) < 5 {
		t.Fatalf("only %d candidates; F1 says the list is every installed app", len(d.Candidates))
	}
	if d.Candidates[0].ID != "org.kde.kate.desktop" {
		t.Errorf("first candidate = %s, want the TextEditor-role app first", d.Candidates[0].ID)
	}
	if !hasBadge(d.Candidates[0].Badges, "role: Text editor (text-editor)") {
		t.Errorf("candidate 0 badges = %v, want the role hint by row name and id", d.Candidates[0].Badges)
	}
	if d.Candidates[1].ID != "miniapp.desktop" {
		t.Errorf("second candidate = %s, want the app that declares text/plain", d.Candidates[1].ID)
	}
	// Every live app before every app a consumer would not launch (D15).
	seenDead := false
	for _, c := range d.Candidates {
		if c.Dead {
			seenDead = true
			continue
		}
		if seenDead {
			t.Errorf("live app %s sorts after a dead one: %+v", c.ID, badgeList(d.Candidates))
			break
		}
	}
	if d.Candidates[len(d.Candidates)-1].Source == "" {
		t.Error("a candidate has no .desktop path (xdgctl's FILE column)")
	}
}

// ---------------------------------------------------------------- item 5 ---
// Provenance: which file owns the answer, in words.

func TestOwnerProvenanceNamesTheOwningFile(t *testing.T) {
	f := newFixture(t)
	f.withDesktop("XFCE")
	f.registry("[Default Applications]\ntext/xml=user-xml.desktop\n")
	f.shadow("xfce", "[Default Applications]\ntext/plain=shadow-plain.desktop\n")
	f.shadow("mate", "[Default Applications]\ntext/html=dormant-html.desktop\n")
	f.configRegistry("[Default Applications]\nimage/png=config-png.desktop\n")
	f.systemRegistry("[Default Applications]\nimage/jpeg=dataapps-jpeg.desktop\n")
	f.defaultsList("[Default Applications]\napplication/pdf=defaults-pdf.desktop\n")
	m := f.model(t)

	cases := []struct{ typ, badge, pathPart string }{
		{"text/plain", "shadow", "xfce-mimeapps.list"},
		{"text/xml", "user", "/home/user/.config/mimeapps.list"},
		{"image/png", "system", "/etc/xdg/mimeapps.list"},
		{"image/jpeg", "system", "/usr/share/applications/mimeapps.list"},
		{"application/pdf", "defaults", "/usr/share/applications/defaults.list"},
	}
	for _, c := range cases {
		r := findRow(m.Rows(), c.typ)
		if r == nil {
			t.Errorf("%s: no row (%v)", c.typ, firstTypes(m.Rows(), 8))
			continue
		}
		if r.OwnerBadge != c.badge {
			t.Errorf("%s: OwnerBadge = %q, want %q", c.typ, r.OwnerBadge, c.badge)
		}
		if !strings.HasSuffix(r.OwnerPath, c.pathPart) {
			t.Errorf("%s: OwnerPath = %q, want it to end in %q", c.typ, r.OwnerPath, c.pathPart)
		}
		m.Select(indexOfRowType(m.Rows(), c.typ))
		d := m.DetailData()
		if !strings.Contains(d.Header, c.pathPart) || !strings.Contains(d.Header, c.badge) {
			t.Errorf("%s: Header = %q, want the owning file and the badge in one sentence", c.typ, d.Header)
		}
		if d.OwnerPath != r.OwnerPath {
			t.Errorf("%s: row and detail disagree about the owner: %q vs %q", c.typ, r.OwnerPath, d.OwnerPath)
		}
	}

	// The dormant shadow must NOT win (F22): text/html keeps no explicit default.
	if r := findRow(m.Rows(), "text/html"); r == nil || r.Customised {
		t.Errorf("a dormant mate-mimeapps.list owned text/html: %+v", r)
	}
	// And the banner must name it, plus say which session wakes it up.
	if !hasBannerWith(m.Banners(), "mate-mimeapps.list is dormant") {
		t.Errorf("banners = %v, want a dormant-shadow note naming mate-mimeapps.list", bannerTexts(m.Banners()))
	}
	if !hasBannerWith(m.Banners(), "xfce is the session desktop file") {
		t.Errorf("banners = %v, want a warning naming the winning xfce shadow", bannerTexts(m.Banners()))
	}
	// The winning shadow is the one the checkbox may offer; the dormant one never is.
	if got := m.ShadowOption(); !strings.HasSuffix(got, "xfce-mimeapps.list") {
		t.Errorf("ShadowOption() = %q, want the winning xfce file", got)
	}

	// With the session variable unset the same shadow file is dormant (F22).
	f2 := newFixture(t)
	f2.shadow("xfce", "[Default Applications]\ntext/plain=dolphin.desktop\n")
	f2.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m2 := f2.model(t)
	if r := findRow(m2.Rows(), "text/plain"); r == nil || r.OwnerBadge != "user" {
		t.Errorf("with XDG_CURRENT_DESKTOP unset the shadow still won: %+v", r)
	}
	if got := m2.ShadowOption(); got != "" {
		t.Errorf("ShadowOption() = %q, want \"\" (nothing wins for this session)", got)
	}
	if !hasBannerWith(m2.Banners(), "xfce-mimeapps.list is dormant") {
		t.Errorf("banners = %v, want the dormant explanation", bannerTexts(m2.Banners()))
	}
}

// TestEveryLayerKindSpeaksOneWord is the anti-drift pin of provenance: the
// Applications row's Origin word and the Types-tab badge word for the SAME
// layer kind must be one word, for EVERY declared kind — the table iterates
// the kinds rather than hand-listing the three that happen to have fixtures.
// The rank is asserted once, here too: the user's own layer sorts before every
// system one, and no kind ranks before it.
func TestEveryLayerKindSpeaksOneWord(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	kinds := []xdg.LayerKind{
		xdg.LayerShadowRegistry, xdg.LayerUser, xdg.LayerConfigDirs, xdg.LayerLegacy,
		xdg.LayerDefaults, xdg.LayerDataApps, xdg.LayerUserApps, xdg.LayerSystemApps,
	}
	userRank := -1
	for _, k := range kinds {
		word, rank := provenance(k)
		if word == "other" || word == "" {
			t.Errorf("provenance(%v) says %q: a declared LayerKind must get its own word", k, word)
		}
		// The Applications tab's word, through the very row the tab prints.
		row := m.appRow(&desktop.App{ID: "x.desktop", Origin: k})
		if row.Origin != word {
			t.Errorf("layer kind %v: the Applications row says %q, the provenance switch says %q", k, row.Origin, word)
		}
		// The Types-tab badge is decorated through the same switch; the pin is
		// that BOTH tabs read provenance, never a second vocabulary.
		if row.IsUser != (k == xdg.LayerUserApps) {
			t.Errorf("layer kind %v: IsUser = %v does not match the kind", k, row.IsUser)
		}
		if k == xdg.LayerUser || k == xdg.LayerUserApps {
			userRank = rank
		}
		if k != xdg.LayerUser && k != xdg.LayerUserApps && rank <= userRank {
			t.Errorf("layer kind %v ranks %d, at or before the user's own %d", k, rank, userRank)
		}
	}
	// The order the caches are consulted in, asserted once: user beats system
	// (plan §5.1), which is what buildIndexes sorts on.
	_, ur := provenance(xdg.LayerUserApps)
	_, sr := provenance(xdg.LayerSystemApps)
	if ur >= sr {
		t.Errorf("user-apps rank %d does not beat system-apps rank %d", ur, sr)
	}
}

// ---------------------------------------------------------------- item 6 ---
// The preview text, the two option checkboxes, and the no-op rule.

// TestThePlanCheckboxesAreOneSentenceEach is the anti-drift pin for the two
// option checkboxes: the sentences are produced once by the Model, and the
// dialog files only print what they are given. The shadow sentence had
// already drifted ("this line" vs "these lines") while it was written twice.
func TestThePlanCheckboxesAreOneSentenceEach(t *testing.T) {
	// The literal sentences may not be restated in a widget file.
	for _, file := range []string{"preview.go", "entrydialogs.go", "entryform.go", "apps.go", "layout.go", "types.go"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, banned := range []string{
			"Also list the app in [Added Associations]",
			"(it beats mimeapps.list for both consumers)",
		} {
			if strings.Contains(src, banned) {
				t.Errorf("%s restates a checkbox sentence the Model owns: %q", file, banned)
			}
		}
	}
	// Both cards read the model's value: the plan preview and the entry form,
	// which is the same two sentences in two use-cases.
	for _, file := range []string{"preview.go", "entryform.go"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, want := range []string{"m.AddAssocLabel()", "m.ShadowCaption()"} {
			if !strings.Contains(src, want) {
				t.Errorf("%s does not read the model's checkbox text (%s)", file, want)
			}
		}
	}
}

// TestShadowCheckboxCountsTheLinesItWrites pins the plural rule: the caption
// names as many lines as the OPEN plan touches, and both dialogs get the SAME
// string because both call the same ShadowCaption.
func TestShadowCheckboxCountsTheLinesItWrites(t *testing.T) {
	f := newFixture(t)
	f.withDesktop("XFCE")
	f.shadow("xfce", "[Default Applications]\ntext/html=old-browser.desktop\n")
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)

	// One type, one line: the singular.
	m.SetQuery("plain")
	m.Select(indexOfRowType(m.Rows(), "text/plain"))
	m.PickCandidate(candidateIndex(m.DetailData(), "miniapp.desktop"))
	m.BuildPlan()
	single := m.ShadowCaption()
	if !strings.Contains(single, "this line") || strings.Contains(single, "these lines") {
		t.Errorf("one-line plan caption = %q, want the singular", single)
	}
	if got := m.planShadowLines(); got != 1 {
		t.Errorf("planShadowLines = %d, want 1", got)
	}

	// The role bundle touches several lines: the plural. Both dialogs would
	// now print this same string — ShadowCaption is the only producer, so the
	// two model calls agree by construction; the check below pins that the
	// plural form matches the plan's own [Default Applications] line count.
	m.CancelPlan() // close the preview: a dialog blocks the next pick
	m.ClearRole()
	m.ChooseRole(mime.RoleWebBrowser)
	m.PickCandidate(candidateIndex(m.DetailData(), "firefox.desktop"))
	m.BuildPlan()
	plural := m.ShadowCaption()
	if strings.Contains(plural, "this line") || !strings.Contains(plural, "these lines") {
		t.Errorf("multi-line plan caption = %q, want the plural", plural)
	}
	lines := m.planShadowLines()
	if lines < 2 {
		t.Fatalf("the browser bundle planned %d [Default Applications] lines, want several", lines)
	}
	if want := m.ShadowOptionLabel(m.ShadowOption(), lines > 1); want != plural {
		t.Errorf("ShadowCaption = %q, want ShadowOptionLabel(path, %v) = %q", plural, lines > 1, want)
	}
}

func TestPreviewNamesTheTargetAndTheOneChangedLine(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)

	m.SetQuery("plain")
	m.Select(indexOfRowType(m.Rows(), "text/plain"))
	m.PickCandidate(candidateIndex(m.DetailData(), "miniapp.desktop"))
	m.BuildPlan()
	p := m.Plan()
	if p == nil {
		t.Fatalf("no plan: %v", m.PlanErr())
	}
	target := f.path("home/user/.config/mimeapps.list")
	prev := p.Preview()
	mustContain(t, "preview", prev, target)
	mustContain(t, "preview", prev, "[Default Applications] text/plain: org.kde.kate.desktop → miniapp.desktop")
	// One line for the default, and the [Added Associations] line the option
	// adds by default (F24) — both in the same file, nothing else.
	if n := strings.Count(prev, "→"); n != 2 {
		t.Errorf("preview lists %d changes, want the default line plus the association line:\n%s", n, prev)
	}
	if n := strings.Count(prev, "\n"); n != 2 {
		t.Errorf("preview should name the target file once and then only its lines:\n%s", prev)
	}
	if len(p.Writes) != 1 {
		t.Errorf("Writes = %d, want 1", len(p.Writes))
	}
	// The plain-English sentence (plan §5.5) plus the file count.
	sent := m.PreviewSentence()
	for _, want := range []string{"Mini App", "text/plain", "Files written: 1"} {
		if !strings.Contains(sent, want) {
			t.Errorf("PreviewSentence() = %q, want it to contain %q", sent, want)
		}
	}
	// The [Added Associations] line appears only when the option is on (F24).
	m.SetAddAssoc(false)
	if !strings.Contains(m.Plan().Preview(), "miniapp.desktop") {
		t.Error("re-planning lost the change")
	}
	if strings.Contains(m.Plan().Preview(), "[Added Associations]") {
		t.Errorf("AddAssoc off still plans an association line:\n%s", m.Plan().Preview())
	}
	if n := strings.Count(m.Plan().Preview(), "→"); n != 1 {
		t.Errorf("with AddAssoc off the preview must be the single changed line:\n%s", m.Plan().Preview())
	}
	m.SetAddAssoc(true)
	mustContain(t, "preview", m.Plan().Preview(), "[Added Associations]")
	if n := len(m.Plan().Writes); n != 1 {
		t.Errorf("both lines go to one file: Writes = %d, want 1", n)
	}
}

func TestAlsoShadowOnAWinningShadowAddsOneMoreWrite(t *testing.T) {
	f := newFixture(t)
	f.withDesktop("XFCE")
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	f.shadow("xfce", "[Default Applications]\ntext/plain=org.kde.dolphin.desktop\n")
	m := f.model(t)

	m.SetQuery("plain")
	m.Select(indexOfRowType(m.Rows(), "text/plain"))
	m.PickCandidate(candidateIndex(m.DetailData(), "miniapp.desktop"))
	m.BuildPlan()
	base := len(m.Plan().Writes)
	if base != 1 {
		t.Fatalf("Writes = %d before the shadow option, want 1", base)
	}
	if w := shadowWarning(m.Plan().Warnings); w == "" {
		t.Error("a winning shadow produced no SHADOWED warning (F22)")
	}
	m.SetAlsoShadow(true)
	after := m.Plan()
	if len(after.Writes) != base+1 {
		t.Fatalf("Writes = %d with the shadow option, want %d", len(after.Writes), base+1)
	}
	var shadowPath string
	for _, w := range after.Writes {
		if strings.HasSuffix(w.Path, "xfce-mimeapps.list") {
			shadowPath = w.Path
		}
	}
	if shadowPath == "" {
		t.Fatalf("the extra write is not the shadow file: %v", writePaths(after.Writes))
	}
	if got := m.ShadowOption(); got != shadowPath {
		t.Errorf("ShadowOption() = %q, the dialog must point at the file the plan writes", got)
	}
	if shadowWarning(after.Warnings) != "" {
		t.Error("the shadow warning is still there after agreeing to write the shadow too")
	}
	mustContain(t, "preview", after.Preview(), "text/plain: org.kde.dolphin.desktop → miniapp.desktop")
	m.SetAlsoShadow(false)
	if len(m.Plan().Writes) != base {
		t.Error("unchecking the shadow option did not take the extra write back")
	}
}

func TestNoopSaysAlreadySetAndWritesZeroBytes(t *testing.T) {
	const reg = "# zen-def fixture\n[Added Associations]\ntext/plain=org.kde.kate.desktop;\n\n[Default Applications]\ntext/plain=org.kde.kate.desktop\n"
	f := newFixture(t)
	f.registry(reg)
	m := f.model(t)

	path := f.path("home/user/.config/mimeapps.list")
	before := statOf(t, path)

	m.SetQuery("plain")
	m.Select(indexOfRowType(m.Rows(), "text/plain"))
	d := m.DetailData()
	i := candidateIndex(d, "org.kde.kate.desktop")
	if i < 0 {
		t.Fatal("kate is not a candidate")
	}
	if d.SelCandidate != i {
		t.Fatalf("the explicit default is not the pre-picked candidate (%d vs %d)", d.SelCandidate, i)
	}
	if m.CanAssign() {
		t.Error("CanAssign() is true when the pick is already the default")
	}
	// The button is disabled, but the model must still be honest if asked.
	m.BuildPlan()
	if p := m.Plan(); p == nil || !p.IsNoop() {
		t.Fatalf("a plan that changes nothing is not a noop: %+v", p)
	}
	if m.DialogOpen() != DialogNone {
		t.Error("a no-op opened the confirm dialog: the user has nothing to confirm")
	}
	status := m.Status().Text
	if !strings.Contains(status, "already set") || !strings.Contains(status, "nothing to write") {
		t.Errorf("status = %q, want an \"already set / nothing to write\" sentence", status)
	}
	if !strings.Contains(status, path) {
		t.Errorf("status = %q, want it to name the file that already says so", status)
	}
	if err := m.Apply(); err != nil {
		t.Fatalf("Apply of a noop: %v", err)
	}

	after := statOf(t, path)
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Errorf("Apply wrote: mtime %v → %v, size %d → %d",
			before.ModTime(), after.ModTime(), before.Size(), after.Size())
	}
	if got, _ := readFile(t, path); got != reg {
		t.Errorf("the registry changed under a no-op:\n%s", got)
	}
}

// ---------------------------------------------------------------- item 7 ---
// Apply writes exactly these bytes, and the status quotes the receipt.

func TestApplyWritesExactlyTheseBytesAndReportsTheReceipt(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)

	m.SetQuery("plain")
	m.Select(indexOfRowType(m.Rows(), "text/plain"))
	m.PickCandidate(candidateIndex(m.DetailData(), "miniapp.desktop"))
	m.BuildPlan()
	target := f.path("home/user/.config/mimeapps.list")
	want := "[Default Applications]\ntext/plain=miniapp.desktop\n\n[Added Associations]\ntext/plain=miniapp.desktop;\n"
	if got := string(m.Plan().Writes[0].Bytes); got != want {
		t.Errorf("planned bytes:\n%q\nwant:\n%q", got, want)
	}
	if err := m.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got, _ := readFile(t, target)
	if got != want {
		t.Errorf("file on disk:\n%q\nwant:\n%q", got, want)
	}
	if fi := statOf(t, target); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600 (a new file never gets a wide mode, F3)", fi.Mode().Perm())
	}
	st := m.Status()
	if st.Kind != StatusOK {
		t.Errorf("status kind = %v, want OK: %q", st.Kind, st.Text)
	}
	for _, want := range []string{"1 file", "text/plain", "miniapp.desktop", "explicit", target} {
		if !strings.Contains(st.Text, want) {
			t.Errorf("status %q does not quote the receipt part %q", st.Text, want)
		}
	}
	if strings.Contains(st.Text, "unset") {
		t.Errorf("status of a set is phrased as an unset: %q", st.Text)
	}
	// The model's own view must agree with a fresh merge, not with the intent.
	v, err := mimeapps.Merge(m.Env(), mimeapps.Hints{})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	val, ok := v.ExplicitDefault("text/plain")
	if !ok || val.IDs[0] != "miniapp.desktop" {
		t.Fatalf("a fresh merge says %+v / %v", val, ok)
	}
	if mv, ok := m.View().ExplicitDefault("text/plain"); !ok || mv.Raw != val.Raw || mv.Owner.Path != val.Owner.Path {
		t.Errorf("model view %+v disagrees with a fresh merge %+v", mv, val)
	}
	d := m.DetailData()
	if d.Explicit != "miniapp.desktop" || d.OwnerBadge != "user" {
		t.Errorf("the detail pane did not refresh: %+v", d)
	}
	// And the plan is closed: no second Apply.
	if m.Plan() != nil {
		t.Error("Apply left a plan open")
	}
}

func TestRepickingTheCurrentDefaultDoesNotClaimAnUnset(t *testing.T) {
	// Only [Added Associations] changes here. The receipt must not report the
	// type as unset (it never was) — the status stays an OK "already the
	// default" sentence.
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)
	m.SetQuery("plain")
	m.Select(indexOfRowType(m.Rows(), "text/plain"))
	m.PickCandidate(candidateIndex(m.DetailData(), "org.kde.kate.desktop"))
	m.BuildPlan()
	if m.Plan().IsNoop() {
		t.Fatal("adding the id to [Added Associations] is a change, not a noop")
	}
	if err := m.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	st := m.Status()
	if strings.Contains(st.Text, "unset") || strings.Contains(st.Text, "inherits") {
		t.Errorf("status of an association-only change reads as an unset: %q", st.Text)
	}
	if st.Kind != StatusOK {
		t.Errorf("status kind = %v, want OK: %q", st.Kind, st.Text)
	}
	if !strings.Contains(st.Text, "org.kde.kate.desktop") {
		t.Errorf("status %q does not quote the value the registry holds", st.Text)
	}
}

// ---------------------------------------------------------------- item 8 ---
// F23/F26: an unset tells the truth about what it now inherits.

func TestUnsetReportsWhatItNowInherits(t *testing.T) {
	f := newFixture(t)
	f.registry("[Default Applications]\ntext/plain=miniapp.desktop\n")
	// A vendor default under the user layer, exactly the F26 case.
	f.defaultsList("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	m := f.model(t)

	m.SetQuery("plain")
	m.Select(indexOfRowType(m.Rows(), "text/plain"))
	if !m.CanUnset() {
		t.Fatal("CanUnset() is false for an explicit default")
	}
	m.UnsetPlan()
	p := m.Plan()
	if p == nil {
		t.Fatalf("no unset plan: %v", m.PlanErr())
	}
	mustContain(t, "unset preview", p.Preview(), "text/plain: miniapp.desktop → (unset)")
	if err := m.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	st := m.Status()
	if !strings.Contains(st.Text, "inherits") ||
		!strings.Contains(st.Text, "org.kde.kate.desktop") ||
		!strings.Contains(st.Text, filepath.Join("usr", "share", "applications", "defaults.list")) {
		t.Errorf("status = %q, want \"now inherits org.kde.kate.desktop from <defaults.list>\"", st.Text)
	}
	// And the pane agrees: the lower layer's value, with its own provenance.
	d := m.DetailData()
	if d.Explicit != "org.kde.kate.desktop" || d.OwnerBadge != "defaults" {
		t.Errorf("detail after the unset = %+v", d)
	}
	if !strings.Contains(d.Header, "defaults") {
		t.Errorf("Header = %q, want the provenance of the file that now answers", d.Header)
	}
	// The line we removed is gone; the file is otherwise untouched.
	got, _ := readFile(t, f.path("home/user/.config/mimeapps.list"))
	if strings.Contains(got, "miniapp.desktop") {
		t.Errorf("the unset left the line behind:\n%s", got)
	}
	// With nothing underneath, the honest sentence is "no explicit default".
	f2 := newFixture(t)
	f2.registry("[Default Applications]\ntext/plain=miniapp.desktop\n")
	m2 := f2.model(t)
	m2.SetQuery("plain")
	m2.Select(indexOfRowType(m2.Rows(), "text/plain"))
	m2.UnsetPlan()
	if err := m2.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if st := m2.Status().Text; !strings.Contains(st, "no explicit default") {
		t.Errorf("status = %q, want the \"no explicit default anywhere\" sentence", st)
	}
	// Unsetting a type nothing owns is a noop, not a mystery.
	m2.UnsetPlan()
	if p := m2.Plan(); p != nil && !p.IsNoop() {
		t.Errorf("unsetting nothing produced a non-noop plan:\n%s", p.Preview())
	}
}

func TestUnsetUnderAWinningShadowSaysTheShadowStillOwnsIt(t *testing.T) {
	f := newFixture(t)
	f.withDesktop("XFCE")
	f.registry("[Default Applications]\ntext/plain=org.kde.kate.desktop\n")
	f.shadow("xfce", "[Default Applications]\ntext/plain=miniapp.desktop\n")
	m := f.model(t)
	m.SetQuery("plain")
	m.Select(indexOfRowType(m.Rows(), "text/plain"))
	if d := m.DetailData(); d.OwnerBadge != "shadow" {
		t.Fatalf("detail = %+v, want the shadow as the owner", d)
	}
	m.UnsetPlan()
	if err := m.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	st := m.Status().Text
	if !strings.Contains(st, "miniapp.desktop") || !strings.Contains(st, "xfce-mimeapps.list") {
		t.Errorf("status = %q, want the honest \"the shadow still answers with miniapp.desktop\"", st)
	}
}

// ---------------------------------------------------------------- item 9 ---
// The async contract: Start/Drain deliver, Close stops, Drain after Close is safe.

func TestAsyncLoadsLandAndCloseIsSafe(t *testing.T) {
	f := newFixture(t)
	e := f.env()
	var woke atomic.Int32
	// No settings file in this fixture: the shipped defaults, and the async
	// contract is all this test is about.
	m, err := NewModel(e, config.Default(), config.Location{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if m.Busy() {
		t.Error("a model that has not started reports busy")
	}
	if hasBannerWith(m.Banners(), "loading installed applications") {
		t.Error("the loading note is up before anything was started")
	}
	m.Start(func() { woke.Add(1) })
	if !m.Busy() || !hasBannerWith(m.Banners(), "loading installed applications") {
		t.Error("Start did not put the loading banner up")
	}

	// The rows are there from the synchronous load, before any delivery.
	if len(m.Rows()) == 0 {
		t.Error("NewModel produced no rows before the async loads landed")
	}
	// Drain until everything is in, the way the frame loop does.
	deadline := time.Now().Add(5 * time.Second)
	for m.Busy() && time.Now().Before(deadline) {
		m.Drain()
		time.Sleep(time.Millisecond)
	}
	m.Drain()
	if m.Busy() {
		t.Fatal("the async loads never completed")
	}
	if woke.Load() == 0 {
		t.Error("a delivery did not wake the window (notify was never called)")
	}
	if len(m.Apps()) == 0 {
		t.Error("the application catalog never landed")
	}
	if m.Icons() == nil {
		t.Error("the icon index never landed")
	}
	m.SetQuery("plain")
	if d := m.DetailData(); d == nil || d.Description == "" {
		t.Errorf("the descriptions never landed: %+v", d)
	}
	if _, path := m.IconFor("org.kde.kate.desktop", 24); path != "" {
		t.Errorf("IconFor resolved %q in a fixture with no icon theme", path)
	}
	// The loading banner must be gone once the loads are in (it is the point of
	// calling refreshBanners from accept).
	if hasBannerWith(m.Banners(), "loading installed applications") {
		t.Errorf("the loading banner outlived the loads: %v", bannerTexts(m.Banners()))
	}

	m.Close()
	m.Close() // documented as safe to call twice
	// A Drain after Close must not panic and must not race with the load
	// goroutine: every send is ctx-guarded, so at worst a buffered message is
	// folded in on this goroutine.
	m.Drain()
	m.SetQuery("")
	m.Select(0)
	m.Refresh()
	m.Drain()
}

func TestStartWithoutDrainStillFinishes(t *testing.T) {
	// A window that is not drawing frames (a modal blocking the loop, or a test)
	// must not deadlock the loader: the channel is bigger than the number of
	// posts, and a nil notify is allowed.
	f := newFixture(t)
	m, err := NewModel(f.env(), config.Default(), config.Location{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		m.Start(nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Start blocked")
	}
	defer m.Close()
	deadline := time.Now().Add(5 * time.Second)
	for m.Busy() && time.Now().Before(deadline) {
		m.Drain()
		time.Sleep(time.Millisecond)
	}
	m.Drain()
	if m.Busy() {
		t.Error("Drain did not fold the deliveries in")
	}
	if len(m.Apps()) == 0 {
		t.Error("the catalog never arrived")
	}
}

// ---------------------------------------------------------------- extras ---

func TestBannersAndFooterSurviveARefresh(t *testing.T) {
	f := newFixture(t)
	f.withDesktop("XFCE")
	f.shadow("xfce", "[Default Applications]\ntext/plain=miniapp.desktop\n")
	m := f.model(t)
	if !hasBannerWith(m.Banners(), "xfce") {
		t.Fatalf("banners = %v, want the shadow note", bannerTexts(m.Banners()))
	}
	m.Refresh()
	if !hasBannerWith(m.Banners(), "xfce") {
		t.Errorf("Refresh lost the shadow note: %v", bannerTexts(m.Banners()))
	}
	if hasBannerWith(m.Banners(), "loading installed applications") {
		t.Errorf("Refresh re-added the loading note after the loads: %v", bannerTexts(m.Banners()))
	}
	// The header line the window prints next to the tabs.
	if got := m.WriteTarget(); got != f.path("home/user/.config/mimeapps.list") {
		t.Errorf("WriteTarget = %q", got)
	}
}

func TestTabSwitchIsModelState(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	if m.Tab() != TabTypes || m.Tab().String() != "Types" {
		t.Errorf("Tab() = %v, want Types", m.Tab())
	}
	m.SetTab(TabApps)
	if m.Tab().String() != "Applications" {
		t.Errorf("Tab().String() = %q, want Applications", m.Tab().String())
	}
	m.SetTab(TabTypes)
	if m.Tab() != TabTypes {
		t.Error("SetTab back to Types failed")
	}
}

func TestSelectOutOfRangeIsIgnored(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	before := m.Sel()
	m.Select(-1)
	m.Select(len(m.Rows()) + 5)
	if m.Sel() != before {
		t.Errorf("an out-of-range Select moved the selection: %d → %d", before, m.Sel())
	}
	if m.Selected() == nil {
		t.Error("Selected() is nil with a valid selection")
	}
}

func TestNoRowsIsNotAPanic(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	m.SetQuery("zzzz-no-such-thing")
	if len(m.Rows()) != 0 {
		t.Errorf("a nonsense query returned %d rows", len(m.Rows()))
	}
	if m.DetailData() != nil {
		t.Error("DetailData is non-nil with an empty list")
	}
	if m.Selected() != nil {
		t.Error("Selected is non-nil with an empty list")
	}
	m.PickCandidate(3)
	m.BuildPlan()
	m.UnsetPlan()
	if m.Plan() != nil {
		t.Error("a plan was built with no selection")
	}
	if err := m.Apply(); err == nil {
		t.Error("Apply with no plan returned no error")
	}
	m.SetQuery("plain")
	if findRow(m.Rows(), "text/plain") == nil {
		t.Error("the list did not come back")
	}
}

// ----------------------------------------------------------------- helpers ---

func hasBadge(badges []string, want string) bool {
	for _, b := range badges {
		if b == want {
			return true
		}
	}
	return false
}

func badgeList(cs []Candidate) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.ID+" "+strings.Join(c.Badges, ","))
	}
	return out
}

func hasBannerWith(bs []Banner, want string) bool {
	for _, b := range bs {
		if strings.Contains(b.Text, want) {
			return true
		}
	}
	return false
}

func bannerTexts(bs []Banner) []string {
	out := make([]string, 0, len(bs))
	for _, b := range bs {
		out = append(out, b.Text)
	}
	return out
}

func execWarning(ws []mimeapps.Warning) string {
	for _, w := range ws {
		if w.Code == mimeapps.WarnExecMissing {
			return w.Msg
		}
	}
	return ""
}

func shadowWarning(ws []mimeapps.Warning) string {
	for _, w := range ws {
		if w.Code == mimeapps.WarnShadowed {
			return w.Msg
		}
	}
	return ""
}

func writePaths(ws []mimeapps.Write) []string {
	out := make([]string, 0, len(ws))
	for _, w := range ws {
		out = append(out, w.Path)
	}
	return out
}

func statOf(t testing.TB, path string) os.FileInfo {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return fi
}

func TestRowLabelsAreReadable(t *testing.T) {
	// Plan §6 step 6's acceptance sentence: typing "https" shows "HTTPS link".
	f := newFixture(t)
	m := f.model(t)
	m.SetQuery("https")
	r := findRow(m.Rows(), "x-scheme-handler/https")
	if r == nil {
		t.Fatalf("no row for x-scheme-handler/https: %v", rowTypes(m.Rows()))
	}
	if !strings.EqualFold(r.Nickname, "https link") {
		t.Errorf("Nickname = %q, want a readable \"https link\" label", r.Nickname)
	}
	// The detail pane's extension list comes from the database, dotted.
	m.SetQuery("plain")
	m.Select(indexOfRowType(m.Rows(), "text/plain"))
	d := m.DetailData()
	var hasTXT bool
	for _, e := range d.Extensions {
		if e == ".txt" {
			hasTXT = true
		}
		if !strings.HasPrefix(e, ".") {
			t.Errorf("Extensions = %v, want dotted values", d.Extensions)
		}
	}
	if !hasTXT {
		t.Errorf("Extensions = %v, want .txt among them", d.Extensions)
	}
	if d.Footer != "Writes one line to "+m.WriteTarget() {
		t.Errorf("Footer = %q", d.Footer)
	}
}

func TestBannerAreaIsAdviceNotAWall(t *testing.T) {
	// A real desktop has dozens of "these ids share a binary" notes; they are
	// Applications-tab material. A lost entry, however, is exactly what the
	// user cannot see anywhere else (F23: silence about lost data is the bug
	// every competitor shipped).
	f := newFixture(t)
	f.write("home/user/.local/share/applications/broken.desktop", "Name=Not a desktop entry\nExec=true\n")
	m := f.model(t)
	texts := bannerTexts(m.Banners())
	if !hasBannerWith(m.Banners(), "could not be read") {
		t.Errorf("banners = %v, want the unreadable-entry note", texts)
	}
	if m.App("broken.desktop") != nil {
		t.Error("an entry with no [Desktop Entry] group was catalogued anyway")
	}
	for _, s := range texts {
		if strings.Contains(s, "point at this binary") {
			t.Errorf("banners = %v, want the per-app sibling notes out of the banner area", texts)
		}
		if strings.Contains(s, "is shadowed by") {
			t.Errorf("banners = %v, want the shadowed-id note out of the banner area", texts)
		}
	}
	// A healthy database must not be reported as broken: the two "missing"
	// files on this box are the optional per-user overlay.
	for _, s := range texts {
		if strings.Contains(s, "shared-mime-info") {
			t.Errorf("banners = %v, want no shared-mime-info warning when the system database parsed", texts)
		}
	}
}
