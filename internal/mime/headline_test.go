package mime

// Headline is the type a receipt speaks about. It used to be a stale copy of
// two role rows written in internal/ui; it is the table's answer now, so a row
// the settings file defines headlines like a shipped one.

import "testing"

func TestHeadlineOfTheShippedBrowserBundle(t *testing.T) {
	tbl := DefaultRoleTable()
	bundle := tbl.Types(RoleWebBrowser)
	if len(bundle) < 3 {
		t.Fatalf("the browser bundle is %v", bundle)
	}
	// The row leads with x-scheme-handler/http; the person means https.
	if got := tbl.Headline(bundle); got != "x-scheme-handler/https" {
		t.Errorf("Headline(browser bundle) = %s, want x-scheme-handler/https", got)
	}
	// The same answer for the alphabetical list the wizard writes into MimeType=.
	sorted := []Type{"application/xml", "text/html", "x-scheme-handler/http",
		"x-scheme-handler/https", "application/xhtml+xml"}
	if got := tbl.Headline(sorted); got != "x-scheme-handler/https" {
		t.Errorf("Headline(sorted browser selection) = %s, want x-scheme-handler/https", got)
	}
	// Browser and mail in one selection still headlines https: the wizard's
	// MimeType= list is alphabetical, and x-scheme-handler/http, https and
	// mailto arrive in that order (the old hard-coded list said https, then
	// http, then mailto; the table answers the same from its two rows).
	both := append(append([]Type{}, sorted...), "x-scheme-handler/mailto", "text/rfc822-headers")
	if got := tbl.Headline(both); got != "x-scheme-handler/https" {
		t.Errorf("Headline(browser+mail) = %s, want x-scheme-handler/https", got)
	}
}

func TestHeadlineOfTheShippedMailBundle(t *testing.T) {
	got := DefaultRoleTable().Headline(DefaultRoleTable().Types(RoleMailReader))
	if got != "x-scheme-handler/mailto" {
		t.Errorf("Headline(mail bundle) = %s, want x-scheme-handler/mailto", got)
	}
}

// TestHeadlineFollowsASettingsDefinedRow is the point of moving the answer into
// the table: a row nobody shipped headlines with its own first type.
func TestHeadlineFollowsASettingsDefinedRow(t *testing.T) {
	tbl, notes := NewRoleTable([]RoleDef{
		{Role: "webcal-reader", Label: "Calendar", Types: []Type{"x-scheme-handler/webcal", "text/calendar"}},
	})
	if len(notes) != 0 {
		t.Fatalf("notes = %v", notes)
	}
	if got := tbl.Headline([]Type{"x-scheme-handler/webcal", "text/calendar"}); got != "x-scheme-handler/webcal" {
		t.Errorf("Headline = %s, want the row's own leading type x-scheme-handler/webcal", got)
	}
	// The row's order, not the selection's: asked about the same bundle with
	// text/calendar first, the row still leads with its own first type.
	if got := tbl.Headline([]Type{"text/calendar", "x-scheme-handler/webcal"}); got != "x-scheme-handler/webcal" {
		t.Errorf("Headline(reversed selection) = %s, want x-scheme-handler/webcal", got)
	}
	// Only the non-leading type selected: the answer is that type, not the row's.
	if got := tbl.Headline([]Type{"text/calendar"}); got != "text/calendar" {
		t.Errorf("Headline(text/calendar only) = %s, want text/calendar", got)
	}
	// A row may name its headline explicitly, and the shipped browser row does.
	tbl2, _ := NewRoleTable([]RoleDef{
		{Role: "web", Types: []Type{"x-scheme-handler/http", "x-scheme-handler/https", "text/html"},
			Headline: "x-scheme-handler/https"},
	})
	if got := tbl2.Headline([]Type{"x-scheme-handler/http", "text/html", "x-scheme-handler/https"}); got != "x-scheme-handler/https" {
		t.Errorf("Headline with an explicit row headline = %s, want x-scheme-handler/https", got)
	}
	// A headline the bundle does not contain is repaired and reported.
	tbl3, notes3 := NewRoleTable([]RoleDef{
		{Role: "web", Types: []Type{"text/html"}, Headline: "x-scheme-handler/https"},
	})
	if got := tbl3.Headline([]Type{"text/html"}); got != "text/html" {
		t.Errorf("Headline after the repair = %s, want text/html", got)
	}
	if len(notes3) == 0 {
		t.Error("a row headlining a type outside its bundle was accepted silently")
	}
}

func TestHeadlineFallsBackToTheSelection(t *testing.T) {
	tbl := DefaultRoleTable()
	if got := tbl.Headline([]Type{"application/x-never-a-role", "text/plain"}); got != "text/plain" {
		t.Errorf("Headline = %s, want the role row the selection does contain", got)
	}
	if got := tbl.Headline([]Type{"application/x-never-a-role", "application/x-other"}); got != "application/x-never-a-role" {
		t.Errorf("Headline with no row at all = %s, want the first selected type", got)
	}
	if got := tbl.Headline(nil); got != "" {
		t.Errorf("Headline(nil) = %q, want the empty type", got)
	}
	// The removal dialog's list is what the entry declared; one type is its own
	// headline when no row claims it.
	if got := tbl.Headline([]Type{"IMAGE/PNG"}); got != "image/png" {
		t.Errorf("Headline(IMAGE/PNG) = %s, want the normalised name", got)
	}
}
