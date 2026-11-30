package ui

// The Common-tasks table as CONFIGURATION. The strip used to be eight roles
// because adding one meant editing a label map, an order list, a category map
// and three switches; the settings file's "roles" list is now the only thing a
// new bundle needs. These tests run the production load path — a rooted
// fixture with a real config.json — because the merge is exactly the kind of
// rule that reads fine on paper and orders the strip wrong in practice.

import (
	"encoding/json"
	"strings"
	"testing"

	"zen-def/internal/mime"
)

// labels is the strip as the user sees it: the buttons, in order.
func labels(rs []RoleEntry) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Label)
	}
	return out
}

func roleIDs(rs []RoleEntry) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, string(r.Role))
	}
	return out
}

// TestBuiltInStripIsTheTwelveBundles pins the default panel: twelve buttons,
// each with a label, a bundle and a category hint, and the media tripod
// together. It is the guard for "a settings file that is absent must not change
// what anyone saw yesterday".
func TestBuiltInStripIsTheTwelveBundles(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	want := []string{
		"Web browser", "Mail", "Calendar", "Text editor", "Code", "Video",
		"Audio", "Images", "PDF", "Archives", "Files", "Terminal",
	}
	if got := labels(m.Roles()); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("the strip says %v, want %v", got, want)
	}
	for _, r := range m.Roles() {
		if len(r.Types) == 0 {
			t.Errorf("%s has no types: a button that writes nothing", r.Label)
		}
		if m.roleTable().Category(r.Role) == "" {
			t.Errorf("%s has no category hint, so no candidate is ever ranked first", r.Label)
		}
	}
}

func TestSettingsRolesPatchAddDisableAndReorder(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json", `{
	  "zoom": 1,
	  "roles": [
	    { "id": "terminal",    "disabled": true },
	    { "id": "mail-reader", "label": "E-mail" },
	    { "id": "audio",       "label": "Music", "types": ["audio/flac", "audio/ogg"] },
	    { "id": "school-work", "types": ["application/x-iso9660-image"] }
	  ]
	}`)
	m := f.model(t)

	// Order: the rows the file listed, in the file's order; then the rows it
	// left alone, in the built-in order. The disabled row is listed first and
	// appears nowhere, which is the point of `"disabled"`.
	want := []string{"E-mail", "Music", "School work", "Web browser", "Calendar",
		"Text editor", "Code", "Video", "Images", "PDF", "Archives", "Files"}
	if got := labels(m.Roles()); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("strip = %v, want %v", got, want)
	}
	for _, id := range roleIDs(m.Roles()) {
		if id == "terminal" {
			t.Error("a disabled row still shows a button")
		}
	}

	// A patch without `types` kept the built-in bundle — relabelling Mail must
	// not silently lose text/rfc822-headers.
	mail := m.roleTable().Types(mime.RoleMailReader)
	if len(mail) != 2 || mail[0] != "x-scheme-handler/mailto" {
		t.Errorf("mail bundle = %v, want the built-in pair", mail)
	}
	// `types` REPLACES, which is how a bundle is re-cut.
	if got := m.roleTable().Types("audio"); strings.Join(toStrings(got), ",") != "audio/flac,audio/ogg" {
		t.Errorf("audio bundle = %v, want the file's two types", got)
	}
	// A new row is labelled from its id, and hinted from its first type.
	if got := m.roleTable().Label("school-work"); got != "School work" {
		t.Errorf("label = %q, want \"School work\"", got)
	}
	if got := m.roleTable().Category("school-work"); got != "Utility" {
		t.Errorf("guessed category = %q, want Utility", got)
	}
	// Disabled means no button, not no fact: the type still answers its role,
	// so the detail pane can still explain a term handler it finds in the file.
	if r, ok := m.roleTable().RoleOf("x-scheme-handler/term"); !ok || r != mime.RoleTerminal {
		t.Errorf("RoleOf(x-scheme-handler/term) = %q/%v with the row disabled", r, ok)
	}
	if _, ok := m.roleTable().Def(mime.RoleTerminal); !ok {
		t.Error("a disabled row left the table entirely, so Def cannot answer for it")
	}
	// A disabled row is also never pre-ticked in the wizard: step 3 would have
	// no checkbox for it, so its types would go into the entry un-untickably.
	if got := m.guessRoles("/usr/bin/konsole", ""); got[mime.RoleTerminal] {
		t.Errorf("konsole pre-ticked the disabled terminal row: %v", got)
	}

	// And the new bundle behaves like any other: one click, one preview.
	m.ChooseRole("audio")
	if got := rowTypes(m.Rows()); strings.Join(got, ",") != "audio/flac,audio/ogg" {
		t.Errorf("the Audio click lists %v", got)
	}
	if lbl := m.AssignLabel(); lbl != "Set for all 2 types…" {
		t.Errorf("AssignLabel = %q", lbl)
	}
	if !strings.Contains(m.RoleSentence(), "Music:") {
		t.Errorf("role sentence = %q, want it to name the configured label", m.RoleSentence())
	}
}

func TestRoleTableNotesSayWhatWasRepaired(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json", `{"roles": [
	  { "types": ["text/plain"] },
	  { "id": "no-bundle" },
	  { "id": "web-browser" },
	  { "id": "html2", "label": "Also web", "types": ["text/html"] }
	]}`)
	m := f.model(t)
	notes := strings.Join(m.SettingsNotes(), "\n")
	for _, want := range []string{"has no id", "no usable type", "belongs to"} {
		if !strings.Contains(notes, want) {
			t.Errorf("the notes never say %q:\n%s", want, notes)
		}
	}
	// The row whose ONLY type went to a row listed before it offers nothing, so
	// it gets no button — and the bundle it tried to copy is intact.
	for _, r := range m.Roles() {
		if r.Role == "html2" {
			t.Fatal("a row whose types all belong elsewhere still has a button")
		}
	}
	if r, _ := m.roleTable().RoleOf("text/html"); r != mime.RoleWebBrowser {
		t.Errorf("text/html went to %q, want web-browser (the first row keeps a shared type)", r)
	}
	if got := m.roleTable().Types(mime.RoleWebBrowser); len(got) != 5 {
		t.Errorf("the browser bundle is %v, want its five types", got)
	}
}

// TestSettingsRolesSurviveASettingsWrite is the reason the merge is not written
// back: a zoom keypress must not turn the user's three lines into the twelve
// rows zen-def derived from them.
func TestSettingsRolesSurviveASettingsWrite(t *testing.T) {
	f := newFixture(t)
	const typed = `{
	  "zoom": 1,
	  "roles": [ { "id": "audio", "label": "Music", "types": ["audio/flac"] } ]
	}`
	path := "home/user/.config/zen-def/config.json"
	f.write(path, typed)
	m := f.model(t)
	if !m.StepZoom(1) {
		t.Fatal("the zoom did not move, so nothing was written")
	}
	raw, ok := readFile(t, m.SettingsPath())
	if !ok {
		t.Fatal("no settings file after a zoom change")
	}
	var back map[string]any
	if err := json.Unmarshal([]byte(raw), &back); err != nil {
		t.Fatalf("the rewritten file does not parse: %v\n%s", err, raw)
	}
	if _, has := back["roles"]; !has {
		t.Fatalf("the roles list vanished from the settings file:\n%s", raw)
	}
	if strings.Contains(raw, "web-browser") || strings.Contains(raw, "Web browser") {
		t.Errorf("zen-def wrote its expanded table back instead of what the user typed:\n%s", raw)
	}
	if !strings.Contains(raw, `"Music"`) || !strings.Contains(raw, "audio/flac") {
		t.Errorf("the patched row was not kept verbatim:\n%s", raw)
	}
}

// TestRoleGuessingFollowsTheTable: step 3's pre-tick used to be a switch of
// hard-coded names. It now reads the Guess and Categories columns, so a bundle
// from the settings file can pre-tick itself and a renamed row stops lying.
func TestRoleGuessingFollowsTheTable(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json",
		`{"roles": [{"id": "school", "types": ["text/csv"], "guess": ["spread"]}]}`)
	m := f.model(t)
	// A row from the file pre-ticks, and its guessed category ranks candidates.
	if got := m.guessRoles("/usr/bin/my-spreadsheet", ""); !got["school"] {
		t.Errorf("the configured row did not pre-tick: %v", got)
	}
	if got := m.roleTable().Category("school"); got != "Utility" {
		t.Errorf("category = %q, guessed from the row's first type", got)
	}
	for _, c := range []struct {
		binary string
		want   mime.Role
	}{
		{"/usr/bin/audacious", mime.RoleAudio},
		{"/usr/bin/code", mime.RoleCode},
		{"/usr/bin/org.gnome.Calculator", ""},
		{"/usr/bin/file-roller", mime.RoleArchives},
		{"/usr/bin/kate", mime.RoleTextEditor},
		{"/usr/bin/gnome-calendar", mime.RoleCalendar},
	} {
		got := m.guessRoles(c.binary, "")
		if c.want == "" {
			if len(got) != 0 {
				t.Errorf("%s ticked %v, want nothing", c.binary, got)
			}
			continue
		}
		if !got[c.want] {
			t.Errorf("%s ticked %v, want %s", c.binary, got, c.want)
		}
	}
	// Categories answer for a name nothing recognises, and ONE row per category:
	// a tick adds a whole bundle, so "AudioVideo" must pick the video row and not
	// both media rows (the audio row hides behind the video one on purpose).
	if got := m.guessRoles("/usr/bin/mytool", "Graphics;Archiving"); !got[mime.RoleImages] || !got[mime.RoleArchives] {
		t.Errorf("categories ticked %v, want images and archives", got)
	}
	if got := m.guessRoles("/usr/bin/mytool", "AudioVideo"); !got[mime.RoleVideo] || got[mime.RoleAudio] {
		t.Errorf("AudioVideo ticked %v, want the video row alone", got)
	}
	// The Categories= the wizard writes is the rows' own column, in table order.
	if got := m.categoriesFor(map[mime.Role]bool{mime.RoleWebBrowser: true, mime.RoleArchives: true}); got != "Network;WebBrowser;Utility;Archiving" {
		t.Errorf("categoriesFor = %q", got)
	}
}

func TestRoleFieldCodeFollowsTheConfiguredRow(t *testing.T) {
	f := newFixture(t)
	f.write("home/user/.config/zen-def/config.json", `{"roles": [
	  { "id": "calendar", "urls": true }
	]}`)
	m := f.model(t)
	m.ChooseRole(mime.RoleCalendar)
	if m.FieldCode() != "%u" {
		t.Errorf("FieldCode = %q, want %%u because the row says so", m.FieldCode())
	}
	// The bundle's file type follows the row too: one entry, one Exec line.
	if !m.roleTable().WantsURLs("text/calendar") {
		t.Error("text/calendar did not follow its row")
	}
	// A scheme handler in NO row is a URI by definition, in any table.
	if !m.roleTable().WantsURLs("x-scheme-handler/magnet") {
		t.Error("a scheme handler outside every row stopped wanting URLs")
	}
}

// TestXfceHelperCategoryIsData: F11's two keys used to be an if/else in
// helperWrites; now the row names its own helpers.rc key, so a row from the
// settings file can add one that Xfce knows about.
func TestXfceHelperCategoryIsData(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	for r, want := range map[mime.Role]string{mime.RoleWebBrowser: "WebBrowser", mime.RoleMailReader: "MailReader"} {
		d, ok := m.roleTable().Def(r)
		if !ok || d.Xfce != want {
			t.Errorf("role %s names helpers.rc key %q, want %q", r, d.Xfce, want)
		}
	}
	if got := m.roleForWizard(map[mime.Role]bool{mime.RoleImages: true, mime.RoleMailReader: true}); got != mime.RoleMailReader {
		t.Errorf("roleForWizard = %q, want the mail reader (only two rows name a key)", got)
	}
	if got := m.roleForWizard(map[mime.Role]bool{mime.RoleImages: true}); got != "" {
		t.Errorf("roleForWizard = %q for an image viewer, want nothing", got)
	}
}
