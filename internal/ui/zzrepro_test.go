package ui

import "testing"

import "zen-def/internal/mime"

func TestZZReproRoleRows(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)
	for _, r := range []mime.Role{mime.RoleTerminal, mime.RoleImages, mime.RoleWebBrowser, mime.RoleVideo} {
		m.ChooseRole(r)
		t.Logf("role %s: query=%q rows=%v sel=%d detail=%v", r, m.query, rowTypes(m.Rows()), m.sel, m.detail != nil)
	}
}
