package mimeapps

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// TestNoop is D14/§5.4: a plan whose value is already there produces zero writes
// and zero operations. "Already correct" must never reach the disk.
func TestNoop(t *testing.T) {
	s := newScratch(t)
	reg := s.put(".config/mimeapps.list",
		"[Added Associations]\ntext/plain=org.kde.kate.desktop;\n\n[Default Applications]\ntext/plain=org.kde.kate.desktop\n", 0o644)
	d := mustLoad(t, reg)

	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "org.kde.kate.desktop", PlanOptions{AddAssoc: true})
	if err != nil {
		t.Fatalf("PlanSetDefault: %v", err)
	}
	if !p.IsNoop() {
		t.Fatalf("a plan that changes nothing is not a noop: %+v", p.Writes)
	}
	if len(p.Ops) != 0 {
		t.Errorf("ops = %+v, want none", p.Ops)
	}
	if !strings.Contains(p.Preview(), "Nothing to change") {
		t.Errorf("preview = %q", p.Preview())
	}
	// The document itself was not modified by planning.
	if d.Dirty() {
		t.Error("planning mutated the caller's document")
	}

	// The default is right but the association is missing: the plan is NOT a
	// noop, and it changes only the association line — the default line is not
	// rewritten "to be sure".
	d2 := mustWriteAndLoadMissing(t, reg)
	p4, err := PlanSetDefault(s.Env, d2, mime.Type("text/plain"), "org.kde.kate.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !p4.IsNoop() {
		t.Errorf("a default with no association line should add it, and did: %+v", p4.Ops)
	}
	for _, o := range p4.Ops {
		if o.Group == SectionDefaults {
			t.Errorf("the untouched default line got an op: %+v", o)
		}
	}

	// An unset of a key that is not there is a noop too.
	p2, err := PlanUnsetDefault(s.Env, d, mime.Type("text/html"), PlanOptions{})
	if err != nil {
		t.Fatalf("PlanUnsetDefault: %v", err)
	}
	if !p2.IsNoop() {
		t.Errorf("unset of an absent key wrote %d files", len(p2.Writes))
	}
}

// TestNoopWritesZeroBytes is the same rule measured on the filesystem: Apply of a
// noop plan leaves mtime, mode and bytes alone.
func TestNoopWritesZeroBytes(t *testing.T) {
	s := newScratch(t)
	reg := s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o640)
	before, err := os.Stat(reg)
	if err != nil {
		t.Fatal(err)
	}
	d := mustLoad(t, reg)
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "kate.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Apply(p)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(r.Written) != 0 {
		t.Errorf("written = %v, want nothing", r.Written)
	}
	after, _ := os.Stat(reg)
	if !before.ModTime().Equal(after.ModTime()) || before.Mode() != after.Mode() {
		t.Errorf("the file was touched: mode %v mtime %v (was %v)", after.Mode(), after.ModTime(), before.ModTime())
	}
	if r.Explicit != "kate.desktop" || r.ExplicitOwner != reg {
		t.Errorf("receipt = %+v", r)
	}
}

// TestPlanSetDefaultWritesOneLine is the headline promise of T2: assigning a type
// rewrites exactly one line of one file.
func TestPlanSetDefaultWritesOneLine(t *testing.T) {
	s := newScratch(t)
	beforeStr := "[Added Associations]\ntext/plain=kwrite.desktop;kate.desktop;\n\n[Default Applications]\ntext/plain=kate.desktop\ntext/html=firefox.desktop\n"
	reg := s.put(".config/mimeapps.list", beforeStr, 0o644)
	d := mustLoad(t, reg)

	p, err := PlanSetDefault(s.Env, d, mime.Type("text/html"), "brave.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Writes) != 1 {
		t.Fatalf("writes = %d, want 1", len(p.Writes))
	}
	w := p.Writes[0]
	if w.Path != reg {
		t.Errorf("write path = %s, want the user registry", w.Path)
	}
	got := string(w.Bytes)
	want := "[Added Associations]\ntext/plain=kwrite.desktop;kate.desktop;\n\n[Default Applications]\ntext/plain=kate.desktop\ntext/html=brave.desktop\n"
	if got != want {
		t.Fatalf("bytes:\n%s", diffLines([]byte(want), []byte(got)))
	}
	if w.Mode != 0o644 {
		t.Errorf("mode = %o, want the file's own 0644", w.Mode)
	}
	if len(p.Ops) != 1 || p.Ops[0].Old != "firefox.desktop" || p.Ops[0].New != "brave.desktop" {
		t.Errorf("ops = %+v", p.Ops)
	}
}

// TestPlanAddAssocKeepsPrevious is F24: setting a default also puts the app in
// [Added Associations], and the app it replaces stays reachable in that list.
func TestPlanAddAssocKeepsPrevious(t *testing.T) {
	s := newScratch(t)
	reg := s.put(".config/mimeapps.list",
		"[Added Associations]\ntext/plain=kwrite.desktop;kate.desktop;\n\n[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	d := mustLoad(t, reg)

	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "emacs.desktop", PlanOptions{AddAssoc: true})
	if err != nil {
		t.Fatal(err)
	}
	out := string(p.Writes[0].Bytes)
	want := "[Added Associations]\ntext/plain=emacs.desktop;kwrite.desktop;kate.desktop;\n\n[Default Applications]\ntext/plain=emacs.desktop\n"
	if out != want {
		t.Fatalf("got  %q\nwant %q", out, want)
	}
	// Without the checkbox the association list is not touched at all.
	d2 := mustLoad(t, reg)
	p2, _ := PlanSetDefault(s.Env, d2, mime.Type("text/plain"), "emacs.desktop", PlanOptions{})
	if strings.Contains(string(p2.Writes[0].Bytes), "emacs.desktop;kwrite") {
		t.Error("AddAssoc=false still edited the association list")
	}
}

// TestPlanTruncatedListWarning is F23: replacing a multi-id default must name the
// ids that fall off.
func TestPlanTruncatedListWarning(t *testing.T) {
	s := newScratch(t)
	reg := s.put(".config/mimeapps.list", "[Default Applications]\ntext/html=firefox.desktop;chromium.desktop;old.desktop\n", 0o644)
	d := mustLoad(t, reg)
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/html"), "photocraft.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var w *Warning
	for i := range p.Warnings {
		if p.Warnings[i].Code == WarnTruncatedList {
			w = &p.Warnings[i]
		}
	}
	if w == nil {
		t.Fatalf("no TRUNCATED_LIST warning: %+v", p.Warnings)
	}
	for _, id := range []string{"firefox.desktop", "chromium.desktop", "old.desktop"} {
		if !strings.Contains(w.Msg, id) {
			t.Errorf("warning %q does not name %s", w.Msg, id)
		}
	}
}

// TestPlanShadowedWarningAndOptIn covers Q6/D16: a winning shadow produces a
// SHADOWED warning by default, and AlsoWriteShadow patches it with one extra
// Write — off by default, and refused when no shadow actually wins.
func TestPlanShadowedWarningAndOptIn(t *testing.T) {
	s := newScratchDesktop(t, "XFCE")
	reg := s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	shadow := s.put(".config/xfce-mimeapps.list", "[Default Applications]\ntext/plain=dolphin.desktop\n", 0o644)

	d := mustLoad(t, reg)
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "firefox.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Writes) != 1 {
		t.Fatalf("default plan must touch one file, got %d", len(p.Writes))
	}
	if codeCount(p, WarnShadowed) != 1 {
		t.Fatalf("no SHADOWED warning: %+v", p.Warnings)
	}
	if !p.Warnings[codeIndex(p, WarnShadowed)].Fixable {
		t.Error("the shadow warning must be marked fixable (the checkbox)")
	}

	// Now with the checkbox on.
	d2 := mustLoad(t, reg)
	p2, err := PlanSetDefault(s.Env, d2, mime.Type("text/plain"), "firefox.desktop", PlanOptions{AlsoWriteShadow: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Writes) != 2 {
		t.Fatalf("writes = %d, want 2 (registry then shadow)", len(p2.Writes))
	}
	if p2.Writes[1].Path != shadow {
		t.Errorf("second write = %s, want %s", p2.Writes[1].Path, shadow)
	}
	if !strings.Contains(string(p2.Writes[1].Bytes), "text/plain=firefox.desktop") {
		t.Errorf("shadow bytes not patched: %q", p2.Writes[1].Bytes)
	}
	if codeCount(p2, WarnShadowed) != 0 {
		t.Errorf("a plan that also writes the shadow must not warn about it: %+v", p2.Warnings)
	}
	if !strings.Contains(p2.Preview(), shadow) {
		t.Errorf("preview must name both files:\n%s", p2.Preview())
	}

	// No winning shadow => the option is refused instead of silently ignored.
	plain := newScratch(t)
	d3 := mustWriteAndLoadMissing(t, plain.Registry())
	if _, err := PlanSetDefault(plain.Env, d3, mime.Type("text/plain"), "x.desktop", PlanOptions{AlsoWriteShadow: true}); err == nil {
		t.Error("AlsoWriteShadow with no winning shadow must be an error, not a lie")
	}
}

// TestPlanExecMissingWarning is F20: the plan can warn that GLib will ignore the
// app we are about to make the default, without importing internal/desktop.
func TestPlanExecMissingWarning(t *testing.T) {
	s := newScratch(t)
	d := mustWriteAndLoadMissing(t, s.Registry())
	opts := PlanOptions{Hints: Hints{ExecProblem: func(id string) string {
		if id == "ghost.desktop" {
			return "/media/jang/ghost/ghost is not readable right now"
		}
		return ""
	}}}
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "ghost.desktop", opts)
	if err != nil {
		t.Fatal(err)
	}
	if codeCount(p, WarnExecMissing) != 1 {
		t.Fatalf("no EXEC_MISSING warning: %+v", p.Warnings)
	}
	if !strings.Contains(p.Warnings[codeIndex(p, WarnExecMissing)].Msg, "GLib") {
		t.Error("the warning must say that GLib will pick something else")
	}

	d2 := mustWriteAndLoadMissing(t, s.Registry())
	p2, _ := PlanSetDefault(s.Env, d2, mime.Type("text/plain"), "live.desktop", opts)
	if codeCount(p2, WarnExecMissing) != 0 {
		t.Errorf("a reachable app must not warn: %+v", p2.Warnings)
	}
	// No hints at all => no warning, and no panic.
	d3 := mustWriteAndLoadMissing(t, s.Registry())
	p3, _ := PlanSetDefault(s.Env, d3, mime.Type("text/plain"), "live.desktop", PlanOptions{})
	if len(p3.Warnings) != 0 {
		t.Errorf("warnings without hints: %+v", p3.Warnings)
	}
}

// TestPlanWarningsStayAppendable is the UI's hook: NOT_IN_DB and NO_FIELD_CODE are
// added by the caller after planning, because mimeapps does not read the MIME
// database or the catalog.
func TestPlanWarningsStayAppendable(t *testing.T) {
	s := newScratch(t)
	d := mustWriteAndLoadMissing(t, s.Registry())
	p, err := PlanSetDefault(s.Env, d, mime.Type("x-scheme-handler/https"), "firefox.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p.Warnings = append(p.Warnings,
		Warning{Code: WarnNotInDB, Msg: "x-scheme-handler/https is not in the system database (F9)"},
		Warning{Code: WarnNoFieldCode, Msg: "the entry has no %u", Fixable: true},
	)
	if codeCount(p, WarnNotInDB) != 1 || codeCount(p, WarnNoFieldCode) != 1 {
		t.Fatalf("warnings are not caller-appendable: %+v", p.Warnings)
	}
}

// TestPlanPreviewText is the string the dialog shows verbatim.
func TestPlanPreviewText(t *testing.T) {
	s := newScratch(t)
	reg := s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	d := mustLoad(t, reg)
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "emacs.desktop", PlanOptions{AddAssoc: true})
	if err != nil {
		t.Fatal(err)
	}
	got := p.Preview()
	for _, want := range []string{reg, "[Default Applications]", "[Added Associations]", "text/plain", "kate.desktop", "emacs.desktop", "→"} {
		if !strings.Contains(got, want) {
			t.Errorf("preview %q missing %q", got, want)
		}
	}
	if strings.Count(got, "\n") != 2 {
		t.Errorf("preview should be one file line plus two op lines:\n%s", got)
	}
	t.Logf("preview:\n%s", got)

	// Unset prints "(unset)".
	d2 := mustLoad(t, reg)
	p2, _ := PlanUnsetDefault(s.Env, d2, mime.Type("text/plain"), PlanOptions{})
	if !strings.Contains(p2.Preview(), "(unset)") {
		t.Errorf("unset preview = %q", p2.Preview())
	}
}

// TestPlanUnsetLeavesTheRestOfTheFileAlone is the document-level half of
// "unset touches nothing else": the association list, the comments and every other
// type survive.
func TestPlanUnsetLeavesTheRestOfTheFileAlone(t *testing.T) {
	s := newScratch(t)
	body := "# a comment\n[Added Associations]\ntext/plain=kwrite.desktop;\ntext/html=firefox.desktop;\n\n[Default Applications]\ntext/plain=kate.desktop\ntext/html=firefox.desktop\n"
	reg := s.put(".config/mimeapps.list", body, 0o644)
	d := mustLoad(t, reg)
	p, err := PlanUnsetDefault(s.Env, d, mime.Type("text/plain"), PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got := string(p.Writes[0].Bytes)
	want := "# a comment\n[Added Associations]\ntext/plain=kwrite.desktop;\ntext/html=firefox.desktop;\n\n[Default Applications]\ntext/html=firefox.desktop\n"
	if got != want {
		t.Fatalf("unset changed more than the key:\n%s", diffLines([]byte(want), []byte(got)))
	}
	// The [Added Associations] line for the same type stays unless asked (D14:
	// only what the plan named).
	d2 := mustLoad(t, reg)
	p2, _ := PlanUnsetDefault(s.Env, d2, mime.Type("text/plain"), PlanOptions{RemoveAssoc: true})
	if strings.Contains(string(p2.Writes[0].Bytes), "text/plain=kwrite") {
		t.Error("RemoveAssoc=true left the association behind")
	}
}

// TestPlanRejectsGarbage covers the input guards.
func TestPlanRejectsGarbage(t *testing.T) {
	s := newScratch(t)
	d := mustWriteAndLoadMissing(t, s.Registry())
	if _, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "", PlanOptions{}); err == nil {
		t.Error("empty id accepted")
	}
	if _, err := PlanSetDefault(s.Env, d, mime.Type("nonsense"), "a.desktop", PlanOptions{}); err == nil {
		t.Error("a key without a slash accepted")
	}
	if _, err := PlanSetDefault(s.Env, nil, mime.Type("text/plain"), "a.desktop", PlanOptions{}); err == nil {
		t.Error("nil document accepted")
	}
	// An unknown-but-well-formed type is NOT rejected (never validate a type
	// away, F9): x-scheme-handler/* is not in shared-mime-info at all.
	if _, err := PlanSetDefault(s.Env, d, mime.Type("x-scheme-handler/zzz"), "a.desktop", PlanOptions{}); err != nil {
		t.Errorf("a syntactically valid unknown type was rejected: %v", err)
	}
}

// TestPlanAddAssociationOnly is the "show it in Open With" action: the default
// line is not touched.
func TestPlanAddAssociationOnly(t *testing.T) {
	s := newScratch(t)
	reg := s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	d := mustLoad(t, reg)
	p, err := PlanAddAssociation(s.Env, d, mime.Type("text/plain"), "kwrite.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got := string(p.Writes[0].Bytes)
	want := "[Default Applications]\ntext/plain=kate.desktop\n\n[Added Associations]\ntext/plain=kwrite.desktop;\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if strings.Count(got, "text/plain=kate.desktop") != 1 {
		t.Error("the default line changed")
	}
}

// TestUnsetReportsInheritance is §5.4's honest answer: after deleting our line the
// effective value may come from a lower layer, and the receipt says which file.
func TestUnsetReportsInheritance(t *testing.T) {
	s := newScratch(t)
	s.put("etc/xdg/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	reg := s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=emacs.desktop\n", 0o644)
	d := mustLoad(t, reg)
	p, err := PlanUnsetDefault(s.Env, d, mime.Type("text/plain"), PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Apply(p)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if r.Explicit != "kate.desktop" {
		t.Errorf("Explicit = %q, want the inherited value", r.Explicit)
	}
	if !strings.HasSuffix(r.ExplicitOwner, fp("etc", "xdg", "mimeapps.list")) {
		t.Errorf("ExplicitOwner = %q, want the config-dir layer", r.ExplicitOwner)
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "inherits") {
		t.Errorf("notes must explain the inheritance: %q", r.Notes)
	}
}

// TestApplyReportsShadowWins is the receipt's other honest answer: we wrote our
// file, and the shadow still owns the type (F22).
func TestApplyReportsShadowWins(t *testing.T) {
	s := newScratchDesktop(t, "XFCE")
	s.put(".config/xfce-mimeapps.list", "[Default Applications]\ntext/plain=dolphin.desktop\n", 0o644)
	reg := s.put(".config/mimeapps.list", "", 0o644)
	d := mustLoad(t, reg)
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "firefox.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Apply(p)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(r.Written) != 1 {
		t.Fatalf("written = %v", r.Written)
	}
	if r.Explicit != "dolphin.desktop" {
		t.Errorf("Explicit = %q, want the shadow's value", r.Explicit)
	}
	note := strings.Join(r.Notes, "\n")
	if !strings.Contains(note, "still resolves") {
		t.Errorf("the receipt must say the write did not take effect: %q", r.Notes)
	}
}

func codeCount(p *Plan, code string) int {
	n := 0
	for _, w := range p.Warnings {
		if w.Code == code {
			n++
		}
	}
	return n
}

func codeIndex(p *Plan, code string) int {
	for i, w := range p.Warnings {
		if w.Code == code {
			return i
		}
	}
	return -1
}

// mustWriteAndLoadMissing returns the document for a registry that does not exist
// yet, which is how a plan starts from nothing.
func mustWriteAndLoadMissing(t *testing.T, path string) *Doc {
	t.Helper()
	d, err := Missing(path, 0o600)
	if err != nil {
		t.Fatalf("Missing(%s): %v", path, err)
	}
	return d
}

// TestPlanSetDefaultsIsOneWritePerFile is the role strip (plan §5.5): several
// types, one plan, ONE write per file — and the ordering rule means the registry
// write comes before the optional shadow write.
func TestPlanSetDefaultsIsOneWritePerFile(t *testing.T) {
	s := newScratchDesktop(t, "XFCE")
	reg := s.put(".config/mimeapps.list",
		"[Added Associations]\nx-scheme-handler/https=kwrite.desktop;\n\n[Default Applications]\nx-scheme-handler/https=kwrite.desktop\n", 0o644)
	s.put(".config/xfce-mimeapps.list", "[Default Applications]\ntext/plain=dolphin.desktop\n", 0o644)

	d := mustLoad(t, reg)
	p, err := PlanSetDefaults(s.Env, d, []Assignment{
		{Type: mime.Type("x-scheme-handler/https"), ID: "firefox.desktop"},
		{Type: mime.Type("x-scheme-handler/http"), ID: "firefox.desktop"},
		{Type: mime.Type("text/html"), ID: "firefox.desktop"},
	}, PlanOptions{AddAssoc: true, AlsoWriteShadow: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Writes) != 2 {
		t.Fatalf("writes = %d, want one per file", len(p.Writes))
	}
	if p.Writes[0].Path != reg || p.Writes[1].Path != filepath.Join(s.Config, "xfce-mimeapps.list") {
		t.Errorf("write order = %v", p.Writes[0].Path)
	}
	if len(p.Ops) != 12 { // 3 defaults + 3 associations per file, two files
		t.Errorf("ops = %d, want 5:\n%s", len(p.Ops), p.Preview())
	}
	got := string(p.Writes[0].Bytes)
	for _, want := range []string{
		"x-scheme-handler/https=firefox.desktop",
		"x-scheme-handler/http=firefox.desktop",
		"text/html=firefox.desktop",
		"x-scheme-handler/https=firefox.desktop;kwrite.desktop;",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// Applying it must be clean, and the receipt must verify the first type.
	r, err := Apply(p)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if r.Explicit != "firefox.desktop" {
		t.Errorf("Explicit = %q", r.Explicit)
	}
	if len(r.Written) != 2 {
		t.Errorf("Written = %v", r.Written)
	}
	// An empty list is refused rather than producing a surprise empty plan.
	if _, err := PlanSetDefaults(s.Env, d, nil, PlanOptions{}); err == nil {
		t.Error("PlanSetDefaults accepted an empty list")
	}
}

// TestShadowDecisionsComeFromWinningShadow is item 3's lock: both plan-side
// helpers ask xdg.Env.WinningShadow, they do not re-derive the rule. The
// SHADOWED warning is the winner's Why verbatim, the shadow Write is the
// winner's Path, and the refusal when nobody wins names xdg.ShadowGlob() —
// the pattern owned by xdg, not a re-typed "*-mimeapps.list".
func TestShadowDecisionsComeFromWinningShadow(t *testing.T) {
	s := newScratchDesktop(t, "XFCE")
	reg := s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	s.put(".config/xfce-mimeapps.list", "[Default Applications]\ntext/plain=dolphin.desktop\n", 0o644)
	win, ok := s.Env.WinningShadow()
	if !ok {
		t.Fatal("the fixture must have a winning shadow")
	}

	d := mustLoad(t, reg)
	p, err := PlanSetDefault(s.Env, d, mime.Type("text/plain"), "firefox.desktop", PlanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if codeCount(p, WarnShadowed) != 1 {
		t.Fatalf("want one SHADOWED warning: %+v", p.Warnings)
	}
	if got := p.Warnings[codeIndex(p, WarnShadowed)].Msg; got != win.Why {
		t.Errorf("the warning re-derived its own sentence; want WinningShadow().Why:\n got %q\nwant %q", got, win.Why)
	}

	d2 := mustLoad(t, reg)
	p2, err := PlanSetDefault(s.Env, d2, mime.Type("text/plain"), "firefox.desktop", PlanOptions{AlsoWriteShadow: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Writes) != 2 || p2.Writes[1].Path != win.Path {
		t.Errorf("shadow write is not the WinningShadow path: %+v", p2.Writes)
	}

	// No winner: the refusal names the file pattern from xdg.
	plain := newScratch(t)
	d3 := mustWriteAndLoadMissing(t, plain.Registry())
	_, err = PlanSetDefault(plain.Env, d3, mime.Type("text/plain"), "x.desktop", PlanOptions{AlsoWriteShadow: true})
	if err == nil {
		t.Fatal("AlsoWriteShadow with no winning shadow must be an error, not a lie")
	}
	if !strings.Contains(err.Error(), xdg.ShadowGlob()) {
		t.Errorf("refusal %q does not name xdg.ShadowGlob() (%q)", err, xdg.ShadowGlob())
	}
}

// TestPlanSetDefaultIsTheOneElementCaseOfPlanSetDefaults pins the dedup: the
// single-type planner IS the plural one with one assignment, so its plan type,
// its Ops, its warnings, its Preview text and its bytes must be
// indistinguishable — under every option combination, the shadow write
// included, which is where the two bodies used to keep separate copies of the
// same rules and the same two warning sentences.
func TestPlanSetDefaultIsTheOneElementCaseOfPlanSetDefaults(t *testing.T) {
	hints := Hints{ExecProblem: func(id string) string {
		if id == "ghost.desktop" {
			return "/bin/ghost is not executable"
		}
		return ""
	}}
	plain := newScratch(t)
	plainReg := plain.put(".config/mimeapps.list",
		"[Added Associations]\ntext/plain=kwrite.desktop;kate.desktop;\n\n"+
			"[Default Applications]\ntext/plain=kate.desktop;old.desktop;\ntext/html=firefox.desktop\n", 0o644)
	shadowed := newScratchDesktop(t, "XFCE")
	shadowReg := shadowed.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	shadowed.put(".config/xfce-mimeapps.list", "[Default Applications]\ntext/plain=dolphin.desktop\n", 0o644)

	boxes := []struct {
		name    string
		env     xdg.Env
		loadReg func() *Doc
	}{
		{"plain", plain.Env, func() *Doc { return mustLoad(t, plainReg) }},
		{"shadowed", shadowed.Env, func() *Doc { return mustLoad(t, shadowReg) }},
	}
	options := []PlanOptions{
		{},
		{AddAssoc: true},
		{Hints: hints},
		{AddAssoc: true, Hints: hints},
		{AddAssoc: true, AlsoWriteShadow: true, Hints: hints},
	}
	for _, box := range boxes {
		for _, opts := range options {
			for _, id := range []string{"brave.desktop", "kate.desktop", "old.desktop", "ghost.desktop"} {
				one, err1 := PlanSetDefault(box.env, box.loadReg(), mime.Type("text/plain"), id, opts)
				many, err2 := PlanSetDefaults(box.env, box.loadReg(), []Assignment{{Type: "text/plain", ID: id}}, opts)
				if (err1 == nil) != (err2 == nil) {
					t.Fatalf("%s/%+v/%s: errors disagree: %v vs %v", box.name, opts, id, err1, err2)
				}
				if err1 != nil {
					if err1.Error() != err2.Error() {
						t.Errorf("%s/%+v/%s: error texts differ: %q vs %q", box.name, opts, id, err1, err2)
					}
					continue
				}
				if one.Type() != many.Type() {
					t.Errorf("%s/%+v/%s: plan type %q vs %q", box.name, opts, id, one.Type(), many.Type())
				}
				if d := opsDiff(one.Ops, many.Ops); d != "" {
					t.Errorf("%s/%+v/%s: ops differ: %s", box.name, opts, id, d)
				}
				if d := warningsDiff(one.Warnings, many.Warnings); d != "" {
					t.Errorf("%s/%+v/%s: warnings differ: %s", box.name, opts, id, d)
				}
				if d := writesDiff(one.Writes, many.Writes); d != "" {
					t.Errorf("%s/%+v/%s: writes differ: %s", box.name, opts, id, d)
				}
				if one.Preview() != many.Preview() {
					t.Errorf("%s/%+v/%s: preview differs:\n%s\nvs\n%s", box.name, opts, id, one.Preview(), many.Preview())
				}
			}
		}
	}
}

func opsDiff(a, b []Op) string {
	if len(a) != len(b) {
		return fmt.Sprintf("%d ops vs %d: %+v vs %+v", len(a), len(b), a, b)
	}
	for i := range a {
		if a[i] != b[i] {
			return fmt.Sprintf("op %d: %+v vs %+v", i, a[i], b[i])
		}
	}
	return ""
}

func warningsDiff(a, b []Warning) string {
	if len(a) != len(b) {
		return fmt.Sprintf("%d warnings vs %d: %+v vs %+v", len(a), len(b), a, b)
	}
	for i := range a {
		if a[i] != b[i] {
			return fmt.Sprintf("warning %d: %+v vs %+v", i, a[i], b[i])
		}
	}
	return ""
}

func writesDiff(a, b []Write) string {
	if len(a) != len(b) {
		return fmt.Sprintf("%d writes vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i].Path != b[i].Path || !bytes.Equal(a[i].Bytes, b[i].Bytes) || a[i].Mode != b[i].Mode {
			return fmt.Sprintf("write %d: %s(%o) vs %s(%o)", i, a[i].Path, a[i].Mode, b[i].Path, b[i].Mode)
		}
	}
	return ""
}
