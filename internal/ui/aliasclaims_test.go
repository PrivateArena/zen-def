package ui

// "Declares this type" is an alias-aware question once the MIME database has
// had its say: shared-mime-info retired text/xml in favour of application/xml
// and video/x-matroska in favour of video/matroska, so an entry that still
// spells the old name declares the row the user is looking at. desktop.App
// .Claims stays the naive string comparison (internal/desktop must not need
// the database); Model.declares and the claims map are the ones that walk the
// alias.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/desktop"
	"zen-def/internal/mime"
)

// aliasApp writes one user entry declaring `mimes` with a live Exec.
func aliasApp(t *testing.T, f *fixture, id, mimes string) string {
	t.Helper()
	p := filepath.Join(f.root, "home", "user", ".local", "share", "applications", id)
	body := strings.Join([]string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=" + strings.TrimSuffix(id, ".desktop"),
		"Exec=/usr/bin/miniapp %F",
		"MimeType=" + mimes,
		"",
	}, "\n")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDeclaresFollowsTheAliasToTheCanonicalRow(t *testing.T) {
	f := newFixture(t)
	aliasApp(t, f, "xmlapp.desktop", "text/xml;")
	aliasApp(t, f, "mkvapp.desktop", "video/x-matroska;application/xml;")
	// The two rows a modern consumer asks about, present in the registry so
	// they are rows at all (F23: a key only in [Default Applications] is a row).
	f.registry("[Default Applications]\napplication/xml=miniapp.desktop\nvideo/matroska=miniapp.desktop\n")
	m := f.model(t)

	xml := m.byID["xmlapp.desktop"]
	mkv := m.byID["mkvapp.desktop"]
	if xml == nil || mkv == nil {
		t.Fatalf("the catalog lost the alias-spelling entries: %v %v", xml, mkv)
	}
	// The naive comparison is still the naive one — and still not enough.
	if xml.Claims("application/xml") {
		t.Error("desktop.App.Claims was expected to stay the string-exact comparison")
	}
	if !m.declares(xml, "application/xml") {
		t.Error("an entry declaring text/xml does not declare the canonical application/xml row")
	}
	if !m.declares(xml, "text/xml") {
		t.Error("an entry declaring text/xml must still declare the alias spelling")
	}
	if !m.declares(mkv, "video/matroska") {
		t.Error("an entry declaring video/x-matroska does not declare the canonical video/matroska row")
	}
	if m.declares(xml, "video/matroska") {
		t.Error("declares() matched a type the entry does not name at all")
	}
	// The claims map (the implicit pick, and mimeapps.Hints.ClaimedBy) is keyed
	// the same way, so the seeding and the lookup agree.
	if ids := m.hints().ClaimedBy("application/xml"); !hasString(ids, "xmlapp.desktop") {
		t.Errorf("ClaimedBy(application/xml) = %v, want it to credit xmlapp.desktop", ids)
	}
	if ids := m.hints().ClaimedBy("video/matroska"); !hasString(ids, "mkvapp.desktop") {
		t.Errorf("ClaimedBy(video/matroska) = %v, want it to credit mkvapp.desktop", ids)
	}

	// And the badge the user reads: on the canonical row, the alias-spelling
	// entry is offered as an app that declares this type.
	for _, q := range []struct{ query, id string }{
		{"application/xml", "xmlapp.desktop"},
		{"video/matroska", "mkvapp.desktop"},
	} {
		m.SetQuery(q.query)
		d := m.DetailData()
		if d == nil || d.Type != mime.Type(q.query) {
			t.Fatalf("query %q selected %+v, want the %s row", q.query, d, q.query)
		}
		c := candidateByID(d.Candidates, q.id)
		if c == nil {
			t.Fatalf("query %q: no candidate %s in %v", q.query, q.id, candidateIDs(d.Candidates))
		}
		if !c.Declares || !hasBadge(c.Badges, "declares this type") {
			t.Errorf("query %q: %s badges = %v, want \"declares this type\" (Declares=%v)",
				q.query, q.id, c.Badges, c.Declares)
		}
	}
}

// TestDeclaresWithoutADatabase is the nil-DB floor: normalisation only, no
// panic, and the alias pair is not magically joined.
func TestDeclaresWithoutADatabase(t *testing.T) {
	m := &Model{}
	a := &desktop.App{Mimes: []mime.Type{"text/xml"}}
	if !m.declares(a, "Text/XML") {
		t.Error("with no database, declares() must still normalise")
	}
	if m.declares(a, "application/xml") {
		t.Error("with no database there is no alias to follow, so this must stay false")
	}
}

func hasString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func candidateByID(cs []Candidate, id string) *Candidate {
	for i := range cs {
		if cs[i].ID == id {
			return &cs[i]
		}
	}
	return nil
}

func candidateIDs(cs []Candidate) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.ID)
	}
	return out
}
