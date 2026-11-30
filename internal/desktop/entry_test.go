package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// envLang is a deterministic Env whose locale chain comes from LANGUAGE
// alone (no real environment, no $HOME): everything else is spec defaults.
func envLang(lang string) xdg.Env {
	return xdg.FromEnvLookup(func(k string) string {
		if k == "LANGUAGE" {
			return lang
		}
		return ""
	}, "/home/user", nil)
}

// writeEntry writes entry bytes to a temp file and returns its path.
func writeEntry(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.desktop")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const localeFixture = `[Desktop Entry]
Type=Application
Name=Kate
Name[th]=Kate (th)
Name[th_TH]=Kate (th_TH)
Name[en_GB]=Kate (en_GB)
Name[nan_TW@latin]=Kate (nan)
GenericName=Text Editor
GenericName[th]=เครื่องมือแก้ไขข้อความ
Comment=Advanced Text Editor
Comment[th]=แก้ไขแฟ้มข้อความ
Keywords=text;editor;
Exec=kate -b %U
`

func TestReadEntryLocaleSelection(t *testing.T) {
	path := writeEntry(t, localeFixture)
	tests := []struct {
		lang string
		want string
		why  string
	}{
		{"th_TH.UTF-8", "Kate (th_TH)", "exact candidate th_TH beats bare th"},
		{"th", "Kate (th)", "bare language exact hit"},
		{"de", "Kate (en_GB)", "no de variant: en-ish fallback before untranslated"},
		{"", "Kate (en_GB)", "no locale at all: en_US candidate misses, en_GB is the English-ish hit"},
	}
	for _, tc := range tests {
		en, err := ReadEntryIn(envLang(tc.lang), path)
		if err != nil {
			t.Fatalf("lang %q: %v", tc.lang, err)
		}
		if en.Name != tc.want {
			t.Errorf("lang %q: Name = %q, want %q (%s)", tc.lang, en.Name, tc.want, tc.why)
		}
	}

	// Language-only fallback when the file carries a dialect the candidate
	// chain strips (Name[th@dialect] under LANGUAGE=th_TH).
	dialect := writeEntry(t, "[Desktop Entry]\nType=Application\nName=Plain\nName[th@x]=Dialect\n")
	en, err := ReadEntryIn(envLang("th_TH"), dialect)
	if err != nil {
		t.Fatal(err)
	}
	if en.Name != "Dialect" {
		t.Errorf("Name = %q, want the th@x language-fallback value", en.Name)
	}

	// The untranslated value is never lost, and Comment/GenericName resolve.
	en, err = ReadEntryIn(envLang("th"), writeEntry(t, "[Desktop Entry]\nType=Application\nName=Plain\nName[th]=ไทย\nComment=Base comment\nComment[th]=คอมเมนต์\n"))
	if err != nil {
		t.Fatal(err)
	}
	if en.Name != "ไทย" {
		t.Errorf("Name = %q, want the th value", en.Name)
	}
	if got := en.Keys["Name"]; got != "Plain" {
		t.Errorf("Keys[Name] = %q, want the untranslated value preserved", got)
	}
	if en.Comment != "คอมเมนต์" {
		t.Errorf("Comment = %q, want the th value", en.Comment)
	}
	// The locale-able keys of the big fixture all resolve for th.
	en, err = ReadEntryIn(envLang("th_TH.UTF-8"), path)
	if err != nil {
		t.Fatal(err)
	}
	if en.GenericName != "เครื่องมือแก้ไขข้อความ" {
		t.Errorf("GenericName = %q", en.GenericName)
	}
	if en.Comment != "แก้ไขแฟ้มข้อความ" {
		t.Errorf("Comment = %q", en.Comment)
	}
	if len(en.Localized["Name"]) != 4 {
		t.Errorf("Localized[Name] = %v, want the 4 variant keys recorded", en.Localized["Name"])
	}
}

func TestMimeTypeTrailingSemicolonNotAType(t *testing.T) {
	tests := []struct {
		value string
		want  []mime.Type
	}{
		{"text/html;", []mime.Type{"text/html"}},
		{"text/html;;application/pdf;", []mime.Type{"text/html", "application/pdf"}},
		{"", nil},
		{";", nil},
		{"Text/HTML;x-Scheme-Handler/HTTPS;", []mime.Type{"text/html", "x-scheme-handler/https"}}, // normalised at parse (F23)
		{"inode/directory", []mime.Type{"inode/directory"}},                                       // missing terminator still parses
	}
	for _, tc := range tests {
		path := writeEntry(t, "[Desktop Entry]\nType=Application\nName=T\nMimeType="+tc.value+"\n")
		en, err := ReadEntryIn(envLang("en"), path)
		if err != nil {
			t.Fatalf("MimeType=%q: %v", tc.value, err)
		}
		if len(en.Mimes) != len(tc.want) {
			t.Errorf("MimeType=%q: got %v, want %v", tc.value, en.Mimes, tc.want)
			continue
		}
		for i := range tc.want {
			if en.Mimes[i] != tc.want[i] {
				t.Errorf("MimeType=%q: [%d] = %q, want %q", tc.value, i, en.Mimes[i], tc.want[i])
			}
		}
	}
}

func TestReadEntrySpecDefaultsAndRecordedProblems(t *testing.T) {
	// Type and Terminal default; a malformed line, a bad boolean and a
	// duplicate key are recorded, never fatal.
	path := writeEntry(t, `[Desktop Entry]
Name=Defaults App
this line has no equals sign
Terminal=maybe
Icon=foo
Icon=bar
Exec=app %u
`)
	en, err := ReadEntryIn(envLang("en"), path)
	if err != nil {
		t.Fatal(err)
	}
	if en.Type != "Application" {
		t.Errorf("Type = %q, want the spec default Application", en.Type)
	}
	if en.Terminal {
		t.Error("Terminal=maybe must not become true")
	}
	if en.Keys["Icon"] != "foo" {
		t.Errorf("Icon = %q, want the FIRST value (spec: duplicates keep the first)", en.Keys["Icon"])
	}
	wantProblems := []string{"malformed line", "not true/false", "duplicate key"}
	for _, want := range wantProblems {
		if !hasProblemContaining(en.Problems, want) {
			t.Errorf("Problems %v do not mention %q", en.Problems, want)
		}
	}

	// Missing Name and a missing [Desktop Entry] group are recorded.
	en, err = ReadEntryIn(envLang("en"), writeEntry(t, "[Desktop Entry]\nType=Application\nExec=app %u\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblemContaining(en.Problems, "missing Name") {
		t.Errorf("Problems = %v, want a missing Name note", en.Problems)
	}
	en, err = ReadEntryIn(envLang("en"), writeEntry(t, "Type=Application\nName=No Group\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblemContaining(en.Problems, "no [Desktop Entry] group") {
		t.Errorf("Problems = %v, want a missing-group note", en.Problems)
	}
}

func TestReadEntryStringEscapesAndGroups(t *testing.T) {
	// \s \n \t \r \\ apply to string values; other groups are parsed and
	// dropped; comments and blank lines tolerated; CRLF input accepted.
	path := writeEntry(t, "[Desktop Entry]\r\nName=My\\sApp\r\nComment=line1\\nline2\r\n"+
		"Exec=app \\%u\r\n[X-Group]\r\nName=Other group\r\n[Desktop Action A]\r\nName=Action\r\n")
	en, err := ReadEntryIn(envLang("en"), path)
	if err != nil {
		t.Fatal(err)
	}
	if en.Name != "My App" {
		t.Errorf("Name = %q, want `My App` from \\s", en.Name)
	}
	if en.Comment != "line1\nline2" {
		t.Errorf("Comment = %q, want \\n unescaped", en.Comment)
	}
	if en.Exec != "app %u" {
		t.Errorf("Exec = %q, want the unescaped string value", en.Exec)
	}
	if en.Keys["Name"] != "My App" {
		t.Errorf("Keys[Name] = %q", en.Keys["Name"])
	}
	// The other groups' Name= must not be visible anywhere.
	for _, p := range en.Problems {
		if strings.Contains(p, "Group") || strings.Contains(p, "Action") {
			t.Errorf("non-desktop group raised a problem: %q", p)
		}
	}
	if _, ok := en.Keys["Name[en]"]; ok {
		t.Error("unexpected key")
	}
}

func TestQuotedExecArgv0(t *testing.T) {
	// The whole pipeline (spec unescape, then Exec tokenising) for the two
	// shapes real files use: a quoted path with a space, and a bare name.
	a := appWithExec(t, `"/a b/app" %u [weird "dir"]`) // photocraft-style quoting
	if a.Argv0 != "/a b/app" {
		t.Errorf("Argv0 = %q, want /a b/app", a.Argv0)
	}
	if !a.ExecQuoted {
		t.Error("ExecQuoted = false, want true for a quoted command")
	}
	if a.ExecState != ExecMissing { // absolute and not present in the test env
		t.Errorf("ExecState = %v, want ExecMissing", a.ExecState)
	}
	b := appWithExec(t, `app %U --x "a b" -c '/bin/sh'`) // quotes on ARGS must not mark the app quoted
	if b.Argv0 != "app" || b.ExecQuoted {
		t.Errorf("Argv0 = %q, quoted = %v, want app/false", b.Argv0, b.ExecQuoted)
	}

	// execArgv0 operates on the (already unescaped) value, token by token.
	tests := []struct {
		exec     string
		wantArgv string
		quoted   bool
		ok       bool
	}{
		{`/a\ b/app %u`, "/a b/app", true, true},  // backslash-escaped space (pre-unescape shape)
		{`%c %k app %u`, "app", false, true},      // leading field codes skipped
		{`"a` + "`" + `b" %u`, "a`b", true, true}, // backtick inside quotes
		{"`a b` %u", "a b", true, true},           // deprecated backtick quoting
		{`"" %u`, "", false, false},               // empty command → no argv0
	}
	for _, tc := range tests {
		got, quoted, ok := execArgv0(tc.exec)
		if got != tc.wantArgv || quoted != tc.quoted || ok != tc.ok {
			t.Errorf("execArgv0(%q) = %q,%v,%v want %q,%v,%v", tc.exec, got, quoted, ok, tc.wantArgv, tc.quoted, tc.ok)
		}
	}
}

func TestHandlesFilesAndURLs(t *testing.T) {
	tests := []struct {
		exec       string
		files, url bool
	}{
		{"app %f", true, false},
		{"app %F", true, false},
		{"app %u", true, true},
		{"app %U", true, true},
		{"app %d %D %n %i", true, false},
		{"app", false, false},
		{"app --flag %U --x", true, true},
		{"app %Ux", false, false}, // glued code is literal text, not a field code
		{"app %%U", false, false}, // %% is a literal percent
		{"", false, false},
	}
	for _, tc := range tests {
		a := appWithExecRaw(tc.exec)
		if a.HandlesFiles() != tc.files {
			t.Errorf("Exec=%q: HandlesFiles = %v, want %v", tc.exec, a.HandlesFiles(), tc.files)
		}
		if a.HandlesURLs() != tc.url {
			t.Errorf("Exec=%q: HandlesURLs = %v, want %v", tc.exec, a.HandlesURLs(), tc.url)
		}
	}
}

// TestHasFieldCodeIsTheExportedPredicate pins that the predicate the UI asks
// is the very one the badges use (A1: one question, one answer), and that the
// glued token stays literal text in both.
func TestHasFieldCodeIsTheExportedPredicate(t *testing.T) {
	for _, exec := range []string{"app %u", "app %U", "/opt/%u/browser", "app %Ux", "app %F", "app", ""} {
		a := appWithExecRaw(exec)
		if got, want := HasFieldCode(exec, urlCodes...), a.HandlesURLs(); got != want {
			t.Errorf("HasFieldCode(%q, url codes) = %v, App.HandlesURLs = %v", exec, got, want)
		}
	}
	if HasFieldCode("/opt/%u/browser", "%u", "%U") {
		t.Error("a %u glued into a path must not count as a field code")
	}
	if !HasFieldCode("/opt/%u/browser %u", "%u", "%U") {
		t.Error("the appended standalone %u token must count as a field code")
	}
}

// appWithExec parses a one-line entry through the real pipeline (unescape +
// classify), which is what the catalog stores.
func appWithExec(t *testing.T, exec string) *App {
	t.Helper()
	path := writeEntry(t, "[Desktop Entry]\nType=Application\nName=T\nExec="+exec+"\nIcon=/nowhere/icon.png\n")
	en, err := ReadEntryIn(envLang("en"), path)
	if err != nil {
		t.Fatalf("Exec=%q: %v", exec, err)
	}
	return appFromEntry(en, xdg.LayerSystemApps, xdg.Env{})
}

// appWithExecRaw builds the smallest App that exercises the field-code
// rules, without touching the disk.
func appWithExecRaw(exec string) *App {
	return appFromEntry(Entry{Exec: exec, Keys: map[string]string{}, Localized: map[string][]string{}},
		xdg.LayerSystemApps, xdg.Env{})
}

func hasProblemContaining(problems []string, sub string) bool {
	for _, p := range problems {
		if strings.Contains(p, sub) {
			return true
		}
	}
	return false
}
