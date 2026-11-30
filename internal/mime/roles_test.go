package mime

import (
	"path/filepath"
	"testing"
)

// TestRoleOfSchemeHandler pins the §5.2 role table through RoleOf: the two
// rows the plan calls out explicitly (x-scheme-handler/https -> WebBrowser,
// mailto -> MailReader in both spellings), a row from every other role, and
// the negative half — a type the table does not name has no role, however
// well the system knows it.
func TestRoleOfSchemeHandler(t *testing.T) {
	tbl := DefaultRoleTable()
	for _, c := range []struct {
		in   Type
		want Role
		ok   bool
	}{
		{"x-scheme-handler/https", RoleWebBrowser, true},
		{"x-scheme-handler/http", RoleWebBrowser, true},
		{"X-Scheme-Handler/HTTPS", RoleWebBrowser, true}, // compared normalised (F23)
		{"text/html", RoleWebBrowser, true},
		{"application/xhtml+xml", RoleWebBrowser, true},
		{"application/xml", RoleWebBrowser, true},
		{"x-scheme-handler/mailto", RoleMailReader, true},
		{"mailto", RoleMailReader, true}, // the bare scheme, both spellings
		{"text/rfc822-headers", RoleMailReader, true},
		{"text/plain", RoleTextEditor, true},
		{"inode/directory", RoleFiles, true},
		{"x-scheme-handler/trash", RoleFiles, true}, // F29's registry-only key
		{"x-scheme-handler/term", RoleTerminal, true},
		{"image/png", RoleImages, true},
		{"application/pdf", RolePDF, true},
		{"video/matroska", RoleVideo, true},
		{"x-scheme-handler/magnet", "", false}, // in builtinSchemes, in no role
		{"application/octet-stream", "", false},
		{"text/HTML;", "", false}, // a malformed name is not a role key either
	} {
		got, ok := tbl.RoleOf(c.in)
		if ok != c.ok || (c.ok && got != c.want) {
			t.Errorf("tbl.RoleOf(%q) = %q/%v, want %q/%v", c.in, got, ok, c.want, c.ok)
		}
	}

	// RoleTypes is the plan table, in order, and returns a copy.
	web := tbl.Types(RoleWebBrowser)
	want := []Type{
		"x-scheme-handler/http", "x-scheme-handler/https",
		"text/html", "application/xhtml+xml", "application/xml",
	}
	if len(web) != len(want) {
		t.Fatalf("tbl.Types(WebBrowser) = %v, want %v", web, want)
	}
	for i := range want {
		if web[i] != want[i] {
			t.Errorf("RoleTypes[%d] = %s, want %s", i, web[i], want[i])
		}
	}
	web[0] = "clobbered"
	if tbl.Types(RoleWebBrowser)[0] != "x-scheme-handler/http" {
		t.Error("RoleTypes handed out the table itself")
	}
	if tbl.Types(Role("no-such-role")) != nil {
		t.Error("an unknown role must answer nothing")
	}
	// Every role has at least one type (the strip must never render empty).
	for _, r := range []Role{
		RoleWebBrowser, RoleMailReader, RoleTextEditor, RoleFiles,
		RoleTerminal, RoleImages, RolePDF, RoleVideo,
	} {
		if len(tbl.Types(r)) == 0 {
			t.Errorf("role %s has no types", r)
		}
		// And every listed type answers back with that role.
		for _, ty := range tbl.Types(r) {
			if got, ok := tbl.RoleOf(ty); !ok || got != r {
				t.Errorf("tbl.RoleOf(%s) = %q/%v, want %s (table and inverse disagree)", ty, got, ok, r)
			}
		}
	}
}

// TestRoleWantsURLs is the field-code rule (§5.3): an entry made default for
// one of these types gets a URL, so its Exec must carry %u/%U — a browser
// whose Exec only has %F is the "the tool wrote the file and links still do
// not open" failure. File types want %F; so do the two roles the plan table
// gives %F even though they are scheme handlers (trash, term).
func TestRoleWantsURLs(t *testing.T) {
	tbl := DefaultRoleTable()
	for _, c := range []struct {
		in   Type
		want bool
	}{
		{"x-scheme-handler/https", true},
		{"x-scheme-handler/http", true},
		{"text/html", true},
		{"application/xml", true},
		{"x-scheme-handler/mailto", true},
		{"mailto", true},
		{"text/rfc822-headers", true},
		{"X-Scheme-Handler/MailTo", true}, // compared normalised
		{"x-scheme-handler/magnet", true}, // no role, but a URI is a URI
		{"x-scheme-handler/ftp", true},
		{"text/plain", false},
		{"image/jpeg", false},
		{"application/pdf", false},
		{"inode/directory", false},
		{"x-scheme-handler/trash", false}, // Files role: the table says %F
		{"x-scheme-handler/term", false},  // Terminal role: the table says %F
		// Calendar mixes a scheme handler with a file type and answers once, for
		// the ONE Exec line the bundle writes: a calendar that can take %F
		// cannot receive webcal:, so the row says URL for all of its types.
		{"x-scheme-handler/webcal", true},
		{"text/calendar", true},
		{"application/x-iso9660-image", false}, // no role, and not a URI
	} {
		if got := tbl.WantsURLs(c.in); got != c.want {
			t.Errorf("tbl.WantsURLs(%q) = %v, want %v", c.in, got, c.want)
		}
	}

	// The role/field-code link is the table's: exactly the URL rows want URLs;
	// nothing RoleTypes lists as a file type flips that.
	for _, r := range []Role{RoleWebBrowser, RoleMailReader} {
		for _, ty := range tbl.Types(r) {
			if !tbl.WantsURLs(ty) {
				t.Errorf("%s: role %s is a URL role but WantsURLs is false", ty, r)
			}
		}
	}
	for _, r := range []Role{RoleTextEditor, RoleFiles, RoleTerminal, RoleImages, RolePDF, RoleVideo} {
		for _, ty := range tbl.Types(r) {
			if tbl.WantsURLs(ty) {
				t.Errorf("%s: role %s is a file role but WantsURLs is true", ty, r)
			}
		}
	}
}

// TestAncestryInheritanceNotAppliedButListed: the subclasses file is real and
// Ancestry walks it (text/html IS a child of text/plain in the fixture,
// verbatim from the real file), but no phase-3 answer inherits through it:
// neither oracle inherits a default that way (plan §5.4: "no parent
// inheritance, verified"), and if roles did, image/apng would silently be an
// "image viewer" type and text/html would compete between TextEditor and
// WebBrowser.
func TestAncestryInheritanceNotAppliedButListed(t *testing.T) {
	d := loadFixture(t, Extra{})
	tbl := DefaultRoleTable()

	// Listed: the fixture's subclasses file says text/html -> text/plain and
	// image/apng -> image/png.
	if anc := d.Ancestry("text/html"); !containsType(anc, "text/plain") {
		t.Fatalf("Ancestry(text/html) = %v, want text/plain listed", anc)
	}
	if anc := d.Ancestry("image/apng"); !containsType(anc, "image/png") {
		t.Fatalf("Ancestry(image/apng) = %v, want image/png listed", anc)
	}

	// Not applied to the lookup: an .html file is text/html, never the
	// parent's answer, and the parent's rules do not answer for the child.
	dir := t.TempDir()
	page := filepath.Join(dir, "index.html")
	mustFile(t, page, "<html><body>hi</body></html>\n")
	if got, by, err := d.FromPath(page); err != nil || got != "text/html" || by != ByGlob {
		t.Errorf("FromPath(index.html) = %s/%v (%v), want text/html by glob", got, by, err)
	}
	// text/plain has no extension rule of its own in the fixture except
	// *.txt; the point is that resolving a CHILD never consults the
	// parent's rules or vice versa.
	if got, _, ok := d.FromName("notes.txt"); !ok || got != "text/plain" {
		t.Errorf("FromName(notes.txt) = %q %v, want text/plain", got, ok)
	}

	// Not applied to roles: text/plain is TextEditor and its CHILD text/html
	// is WebBrowser — one table row each, no inheritance either way. And
	// image/apng, a child of the Images type image/png, has no role at all.
	if r, _ := tbl.RoleOf("text/plain"); r != RoleTextEditor {
		t.Errorf("tbl.RoleOf(text/plain) = %s, want text-editor", r)
	}
	if r, _ := tbl.RoleOf("text/html"); r != RoleWebBrowser {
		t.Errorf("tbl.RoleOf(text/html) = %s, want web-browser (not inherited from the parent)", r)
	}
	if _, ok := tbl.RoleOf("image/apng"); ok {
		t.Error("tbl.RoleOf(image/apng) answered: ancestry leaked into the role table (image/png is Images)")
	}
	// Same for WantsURLs: application/xhtml+xml is a WebBrowser type because
	// the table says so; its ancestry (if the loaded DB has one) changes
	// nothing, and a plain text child of nothing keeps %F.
	if !tbl.WantsURLs("application/xhtml+xml") {
		t.Error("application/xhtml+xml must want URLs per the table")
	}
	if tbl.WantsURLs("image/apng") {
		t.Error("image/apng inherited WantsURLs from image/png")
	}
}
