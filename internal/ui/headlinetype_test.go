package ui

// The wizard and the removal dialog no longer keep their own list of "the type
// the receipt should speak about": they ask the Common-tasks table. These two
// checks cover the shipped table and a table a settings file would produce.

import (
	"testing"

	"zen-def/internal/mime"
)

func TestHeadlineTypeComesFromTheRoleTable(t *testing.T) {
	f := newFixture(t)
	m := f.model(t)

	web := m.roleTable().Types(mime.RoleWebBrowser)
	if got := m.headlineType(web); got != "x-scheme-handler/https" {
		t.Errorf("headline of the shipped browser bundle = %s, want x-scheme-handler/https", got)
	}
	if got := m.headlineType(m.roleTable().Types(mime.RoleMailReader)); got != "x-scheme-handler/mailto" {
		t.Errorf("headline of the shipped mail bundle = %s, want x-scheme-handler/mailto", got)
	}

	// A settings-defined bundle is answered by its own row, with no code here.
	m.roles, _ = mime.NewRoleTable([]mime.RoleDef{
		{Role: "calendar-app", Label: "Calendar",
			Types: []mime.Type{"x-scheme-handler/webcal", "text/calendar"}},
	})
	if got := m.headlineType([]mime.Type{"text/calendar", "x-scheme-handler/webcal"}); got != "x-scheme-handler/webcal" {
		t.Errorf("headline of a settings-defined bundle = %s, want the row's leading x-scheme-handler/webcal", got)
	}
	// The wizard's own selection order (row order, canonicalised) is fine too.
	if got := m.headlineType([]mime.Type{"x-scheme-handler/webcal"}); got != "x-scheme-handler/webcal" {
		t.Errorf("headline of one selected type = %s, want it back", got)
	}
	if got := m.headlineType(nil); got != "" {
		t.Errorf("headline of nothing = %q, want the empty type", got)
	}
}
