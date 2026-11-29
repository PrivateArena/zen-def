package mimeapps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// TestMergeFirstHitWins is the precedence rule: the user registry beats a
// $XDG_CONFIG_DIRS file, which beats a data-dir defaults.list, and a lower layer
// can never overwrite a higher one (F25: leftmost wins, nothing is reversed).
func TestMergeFirstHitWins(t *testing.T) {
	s := newScratch(t)
	s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=user.desktop\n", 0o644)
	s.put("etc/xdg/mimeapps.list", "[Default Applications]\ntext/plain=config.desktop\ntext/html=config.desktop\n", 0o644)
	s.put("usr/share/applications/defaults.list", "[Default Applications]\ntext/plain=defaults.desktop\ntext/css=defaults.desktop\n", 0o644)
	s.setDesktop("")

	v, err := Merge(s.Env, Hints{})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if got := v.Default[mime.Type("text/plain")].String(); got != "user.desktop" {
		t.Errorf("text/plain = %q, want user.desktop", got)
	}
	if got := v.Default[mime.Type("text/html")].String(); got != "config.desktop" {
		t.Errorf("text/html = %q, want config.desktop (only the config dir names it)", got)
	}
	if got := v.Default[mime.Type("text/css")].String(); got != "defaults.desktop" {
		t.Errorf("text/css = %q, want defaults.desktop (GLib needs the header, F26)", got)
	}
	if o := v.Sources[mime.Type("text/plain")]; o.Kind != xdg.LayerUser || !o.Ours {
		t.Errorf("owner of text/plain = %+v, want the user file (ours)", o)
	}
	if o := v.Sources[mime.Type("text/css")]; o.Kind != xdg.LayerDefaults || o.Ours {
		t.Errorf("owner of text/css = %+v, want a defaults layer that is not ours", o)
	}
}

// TestOrphanDefaultVisible is F23's headline competitor bug: a type that only
// appears in [Default Applications] must be listable and fixable.
func TestOrphanDefaultVisible(t *testing.T) {
	s := newScratch(t)
	raw := readTestdata(t, "mimeapps-orphan-default.list")
	reg := s.Registry()
	if err := os.WriteFile(reg, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := Merge(s.Env, Hints{})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	val, ok := v.ExplicitDefault(mime.Type("x-zen/orphan"))
	if !ok {
		t.Fatal("a type that exists only in [Default Applications] is invisible (F23)")
	}
	if val.String() != "org.kde.kate.desktop" {
		t.Errorf("value = %q", val.String())
	}
	if _, ok := v.Added[mime.Type("x-zen/orphan")]; ok {
		t.Error("the type must not appear in Added just because it is a default")
	}
	found := false
	for _, ty := range v.Types() {
		if ty == mime.Type("x-zen/orphan") {
			found = true
		}
	}
	if !found {
		t.Errorf("Types() = %v, want it to include the orphan", v.Types())
	}
}

// TestMergeMultiValueLossless is F8: a ";-list" default keeps every id.
func TestMergeMultiValueLossless(t *testing.T) {
	s := newScratch(t)
	reg := s.Registry()
	if err := os.WriteFile(reg, readTestdata(t, "mimeapps-multi-value.list"), 0o644); err != nil {
		t.Fatal(err)
	}
	v, _ := Merge(s.Env, Hints{})
	got := v.Default[mime.Type("text/html")]
	if got.Raw != "a.desktop;b.desktop;" {
		t.Errorf("Raw = %q, want the verbatim value", got.Raw)
	}
	if len(got.IDs) != 2 {
		t.Fatalf("ids = %q, want two", got.IDs)
	}
	if got.IDs[0] != "a.desktop" || got.IDs[1] != "b.desktop" {
		t.Errorf("ids = %q", got.IDs)
	}
	if !got.Term {
		t.Error("Term = false, want the terminator recorded")
	}
	if added := v.Added[mime.Type("text/html")]; len(added) != 3 {
		t.Errorf("added list = %q, want all three ids kept", added)
	}
}

// TestMergeNoParentInheritance: a text/plain default says nothing about
// text/html (verified against both oracles in phase 3).
func TestMergeNoParentInheritance(t *testing.T) {
	s := newScratch(t)
	s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	v, _ := Merge(s.Env, Hints{})
	if _, ok := v.Default[mime.Type("text/html")]; ok {
		t.Error("text/html inherited the text/plain default; nothing inherits")
	}
}

// TestMergeShadowWins is F22 + D16: with XDG_CURRENT_DESKTOP=XFCE the shadow file
// beats the user registry for BOTH consumers, so it must be the recorded owner.
func TestMergeShadowWins(t *testing.T) {
	s := newScratchDesktop(t, "XFCE")
	s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
	s.put(".config/xfce-mimeapps.list", "[Default Applications]\ntext/plain=dolphin.desktop\n", 0o644)

	v, err := Merge(s.Env, Hints{})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	val, _ := v.ExplicitDefault(mime.Type("text/plain"))
	if val.String() != "dolphin.desktop" {
		t.Errorf("text/plain = %q, want the shadow's value (F22)", val.String())
	}
	if val.Owner.Kind != xdg.LayerShadowRegistry {
		t.Errorf("owner kind = %v, want shadow", val.Owner)
	}
	if !val.Owner.Ours {
		t.Error("the shadow is writable behind the opt-in checkbox, so Ours must be true")
	}
	if len(v.Notes) == 0 {
		t.Error("a winning shadow must be reported as a note")
	}
}

// TestMergeDormantShadowIgnored: a gnome-mimeapps.list in an XFCE session (or any
// shadow when the variable is unset) is read by nobody and must not win (F22).
func TestMergeDormantShadowIgnored(t *testing.T) {
	for _, desktop := range []string{"", "XFCE"} {
		s := newScratchDesktop(t, desktop)
		s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)
		s.put(".config/gnome-mimeapps.list", "[Default Applications]\ntext/plain=gedit.desktop\n", 0o644)
		v, _ := Merge(s.Env, Hints{})
		if got := v.Default[mime.Type("text/plain")].String(); got != "kate.desktop" {
			t.Errorf("XDG_CURRENT_DESKTOP=%q: text/plain = %q, want kate.desktop", desktop, got)
		}
	}
}

// TestMergeImplicitFromHints is F21: the implicit value is computed from the
// caller's catalog (never written) and stays empty without hints.
func TestMergeImplicitFromHints(t *testing.T) {
	s := newScratch(t)
	s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n[Added Associations]\ntext/html=firefox.desktop;\n", 0o644)

	v, _ := Merge(s.Env, Hints{ClaimedBy: func(ty mime.Type) []string {
		if ty == mime.Type("text/plain") {
			return []string{"ghost.desktop", "kate.desktop"}
		}
		return []string{"someone.desktop"}
	}})
	if got := v.Implicit[mime.Type("text/plain")]; got != "ghost.desktop" {
		t.Errorf("implicit text/plain = %q, want the first claimant (cache order, F19)", got)
	}
	if got := v.Implicit[mime.Type("text/html")]; got != "someone.desktop" {
		t.Errorf("implicit text/html = %q", got)
	}
	if got := v.Default[mime.Type("text/html")].String(); got != "" {
		t.Errorf("Implicit leaked into Default: %q", got)
	}
	// A type no registry file mentions is not Merge's business: it has no
	// universe to enumerate. The UI asks its own claim index for those rows.
	if got := v.Implicit[mime.Type("text/css")]; got != "" {
		t.Errorf("implicit text/css = %q, want empty (not a registry key)", got)
	}

	v2, _ := Merge(s.Env, Hints{})
	if len(v2.Implicit) != 0 {
		t.Errorf("without hints Implicit must be empty, got %v", v2.Implicit)
	}
}

// TestMergeUnknownIDStillExplicitDefault is F20/D15: an id we cannot find in the
// catalog is still the explicit default — provenance, not deletion.
func TestMergeUnknownIDStillExplicitDefault(t *testing.T) {
	s := newScratch(t)
	s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=does-not-exist.desktop\n", 0o644)
	v, _ := Merge(s.Env, Hints{ClaimedBy: func(mime.Type) []string { return nil }})
	val, ok := v.ExplicitDefault(mime.Type("text/plain"))
	if !ok || val.String() != "does-not-exist.desktop" {
		t.Fatalf("an unknown id was dropped from Default: %+v ok=%v", val, ok)
	}
}

// TestMergeCaseInsensitiveKeys is F23/D17 at merge level: text/HTML and
// text/html are one row, keyed in normalised form.
func TestMergeCaseInsensitiveKeys(t *testing.T) {
	s := newScratch(t)
	if err := os.WriteFile(s.Registry(), readTestdata(t, "mimeapps-mixed-case-keys.list"), 0o644); err != nil {
		t.Fatal(err)
	}
	v, _ := Merge(s.Env, Hints{})
	if got := v.Default[mime.Type("text/html")].String(); got != "firefox.desktop" {
		t.Errorf("text/html = %q, want the first line (firefox) under the normalised key", got)
	}
	if _, ok := v.Default[mime.Type("text/HTML")]; ok {
		t.Error("the view is keyed case-sensitively; the normalised form is the only key (D17)")
	}
}

// TestMergeEmptyAndMissingLayers: F4 (the legacy 0-byte file) and files that do
// not exist are normal, not errors.
func TestMergeEmptyAndMissingLayers(t *testing.T) {
	s := newScratch(t)
	if err := os.MkdirAll(filepath.Dir(fp(s.DataHome, "applications", "mimeapps.list")), 0o755); err != nil {
		t.Fatal(err)
	}
	s.put(".local/share/applications/mimeapps.list", "", 0o644) // the real box has this, 0 B (F4)
	s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n", 0o644)

	v, err := Merge(s.Env, Hints{})
	if err != nil {
		t.Fatalf("a 0-byte legacy layer must not be an error: %v", err)
	}
	if got := v.Default[mime.Type("text/plain")].String(); got != "kate.desktop" {
		t.Errorf("text/plain = %q", got)
	}
	// An empty environment with no config home still answers, and answers nothing.
	empty := xdg.FromEnvLookup(nil, "", nil)
	v2, err := Merge(empty, Hints{})
	if err != nil {
		t.Fatalf("Merge with no environment: %v", err)
	}
	if len(v2.Default) != 0 {
		t.Errorf("expected nothing, got %v", v2.Default)
	}
}

// TestMergeRemovedAssociationsNoted: we keep [Removed Associations] byte-exact but
// do not pretend to honour it, and we say so (F8).
func TestMergeRemovedAssociationsNoted(t *testing.T) {
	s := newScratch(t)
	s.put(".config/mimeapps.list", "[Default Applications]\ntext/plain=kate.desktop\n\n[Removed Associations]\ntext/html=firefox.desktop;\n", 0o644)
	v, _ := Merge(s.Env, Hints{})
	found := false
	for _, n := range v.Notes {
		if strings.Contains(n, "Removed") || strings.Contains(n, "Deleted") {
			found = true
		}
	}
	if !found {
		t.Errorf("no note about the removed section: %q", v.Notes)
	}
}
