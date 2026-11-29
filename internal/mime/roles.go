package mime

import (
	"strings"
)

// Role is one "common task" of the plan §5.2 table: a fixed bundle of types
// so one click does the whole job ("make this the web browser" sets the two
// scheme handlers, text/html, application/xhtml+xml and text/xml at once).
// The table lives in Go (Q7): v1 has no user-editable role file.
type Role string

const (
	RoleWebBrowser Role = "web-browser"
	RoleMailReader Role = "mail-reader"
	RoleTextEditor Role = "text-editor"
	RoleFiles      Role = "files"
	RoleTerminal   Role = "terminal"
	RoleImages     Role = "images"
	RolePDF        Role = "pdf"
	RoleVideo      Role = "video"
)

// roleTypes is the plan §5.2 table verbatim. The order within a role is the
// assignment order, and the x-scheme-handler entries come first because they
// are the ones a consumer actually consults for "open this link".
// x-scheme-handler/trash is F29's witness: a key the real ~/.config
// mimeapps.list contains that shared-mime-info has never heard of — it still
// belongs to a role.
var roleTypes = map[Role][]Type{
	RoleWebBrowser: {
		SchemePrefix + "http",
		SchemePrefix + "https",
		"text/html",
		"application/xhtml+xml",
		"text/xml",
	},
	RoleMailReader: {
		SchemePrefix + "mailto",
		"text/rfc822-headers",
	},
	RoleTextEditor: {"text/plain"},
	RoleFiles:      {"inode/directory", SchemePrefix + "trash"},
	RoleTerminal:   {SchemePrefix + "term"},
	RoleImages:     {"image/png", "image/jpeg"},
	RolePDF:        {"application/pdf"},
	RoleVideo:      {"video/x-matroska", "video/mp4"},
}

// roleOfType inverts the table. One type, one role: no type appears in two
// rows of the plan table, and if an edit ever puts it in two, the first role
// in declaration order keeps it (map iteration is not deterministic, so the
// loop order below is fixed).
var roleOfType = func() map[Type]Role {
	order := []Role{
		RoleWebBrowser, RoleMailReader, RoleTextEditor, RoleFiles,
		RoleTerminal, RoleImages, RolePDF, RoleVideo,
	}
	m := map[Type]Role{}
	for _, r := range order {
		for _, t := range roleTypes[r] {
			if _, taken := m[t]; !taken {
				m[t] = r
			}
		}
	}
	// A bare "mailto" key (registry keys and hand-edited entries spell the
	// scheme both ways) is the same intent as x-scheme-handler/mailto.
	m["mailto"] = RoleMailReader
	return m
}()

// RoleOf reports the common task a type belongs to. It is a pure table
// lookup on the normalised name: ancestry is listed by Ancestry but never
// applied here (text/html is WebBrowser because the table says so, not
// because its parent text/plain is TextEditor), and a type the table does
// not name has no role — it stays perfectly assignable, just not part of a
// one-click bundle.
func RoleOf(t Type) (Role, bool) {
	r, ok := roleOfType[Normalize(t)]
	return r, ok
}

// RoleTypes lists the types of a role in assignment order, or nil for a role
// the table does not know. The result is a copy the caller may keep.
func RoleTypes(r Role) []Type {
	list := roleTypes[r]
	if len(list) == 0 {
		return nil
	}
	out := make([]Type, len(list))
	copy(out, list)
	return out
}

// WantsURLs reports whether an entry defaulted for t receives a URL rather
// than file paths — the reason the wizard demands %u and not %F in Exec
// (plan §5.3: "URL roles (browser, mail) => %u; file roles => %F"). A type
// with a role follows the role's field code; any OTHER x-scheme-handler/*
// (ftp, magnet, a private app scheme) receives a URI string by definition,
// so it wants %u too; plain file types want %F.
func WantsURLs(t Type) bool {
	n := Normalize(t)
	if r, ok := roleOfType[n]; ok {
		return r == RoleWebBrowser || r == RoleMailReader
	}
	return strings.HasPrefix(string(n), SchemePrefix)
}
