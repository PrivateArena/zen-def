package ui

// Phase 7's brain: the Applications tab, the Common-tasks strip, the register
// wizard, the structured entry editor and the local-entry removal.
//
// Like model.go this file imports NOTHING from gioui.org: every badge, every
// warning sentence, the id suggestion, the field-code decision and the whole
// plan are decided here so a test can assert them without a display (§5.5).
// The Layout files only turn these values into boxes.
//
// The write rule stays the one from phase 5: this package assembles
// []mimeapps.Write and calls mimeapps.Apply / ApplyAll — and it orders them by
// increasing commitment (.desktop → mimeinfo.cache → mimeapps.list →
// helpers.rc / helper file, §5.4) so a mid-way failure leaves a finishable
// state rather than a confusing one.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"zen-def/internal/desktop"
	"zen-def/internal/mime"
	"zen-def/internal/mimeapps"
	"zen-def/internal/xdg"
)

// ------------------------------------------------------- the Applications tab ---

// AppRow is one line of the Applications list.
type AppRow struct {
	ID       string // the desktop id, e.g. "firefox.desktop"
	Name     string // the localised entry Name
	Origin   string // the provenance word of the entry's layer (see provenance)
	Types    int    // how many MIME types the entry declares (F1: usually 0)
	Exec     string // the Exec target the row prints
	State    string // ExecState.String(): "ok" · "binary not found" · …
	Source   string // the .desktop path (xdgctl's FILE column)
	Badges   []string
	IsUser   bool     // lives in $DataHome/applications ⇒ editable/removable
	Dead     bool     // NoDisplay / Hidden / unreachable Exec
	Siblings []string // other ids pointing at the same binary
}

// AppDetail is the Applications tab's right-hand pane.
type AppDetail struct {
	AppRow
	Comment    string
	Icon       string
	Categories string
	Mimes      []string
	Problems   []string
	HasUser    bool // a user entry exists for this id (editable in place)
	Reveal     string
	Actions    []string // the buttons that apply, as sentences
}

// AppRows is the Applications list for the current Applications query.
func (m *Model) AppRows() []AppRow { return m.appRows }

// AppSel is the selected Applications row, -1 when none.
func (m *Model) AppSel() int { return m.appSel }

// AppDetailData is the right-hand pane, or nil.
func (m *Model) AppDetailData() *AppDetail { return m.appDetail }

// AppQueryShown is the Applications tab's filter text.
func (m *Model) AppQueryShown() string { return m.appQuery }

// SetAppQuery replaces the Applications filter and rebuilds the list.
func (m *Model) SetAppQuery(q string) {
	if q == m.appQuery {
		return
	}
	m.appQuery = q
	m.recalcApps()
}

// recalcApps rebuilds the app list from the catalog and the filter. The
// search covers Name, id and the Exec basename (§5.5) — the same three things
// a person types when they are looking for "that Firefox I installed".
func (m *Model) recalcApps() {
	q := strings.ToLower(strings.TrimSpace(m.appQuery))
	var out []AppRow
	for _, a := range m.apps {
		r := m.appRow(a)
		if q != "" && !appMatches(a, q) {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := m.rankOf(out[i].ID), m.rankOf(out[j].ID)
		if ri != rj {
			return ri < rj
		}
		if c := strings.Compare(strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)); c != 0 {
			return c < 0
		}
		return out[i].ID < out[j].ID
	})
	m.appRows = out
	switch {
	case len(out) == 0:
		m.appSel = -1
		m.appDetail = nil
	case m.appSel < 0 || m.appSel >= len(out):
		m.selectApp(0)
	default:
		m.appDetail = m.buildAppDetail(out[m.appSel].ID)
	}
}

// rankOf is the catalog's bucket for an id (visible first, damaged, then
// hidden), read back from the catalog so the tab's order == CatalogRank.
func (m *Model) rankOf(id string) int {
	if a := m.byID[id]; a != nil {
		return a.CatalogRank()
	}
	return 1
}

// appMatches is the Name / id / Exec-basename filter.
func appMatches(a *desktop.App, q string) bool {
	if strings.Contains(strings.ToLower(a.ID), q) {
		return true
	}
	if strings.Contains(strings.ToLower(a.Name), q) {
		return true
	}
	if a.Argv0 != "" && strings.Contains(strings.ToLower(a.Argv0), q) {
		return true
	}
	return strings.Contains(strings.ToLower(filepath.Base(a.Exec)), q)
}

// appRow decorates one catalog entry with §5.5's badge set. Nothing is
// filtered out (F20, D15): a dead, hidden, field-code-less entry is a row with
// words on it, never a missing row.
func (m *Model) appRow(a *desktop.App) AppRow {
	originWord, _ := provenance(a.Origin)
	r := AppRow{
		ID:       a.ID,
		Name:     a.Name,
		Origin:   originWord,
		Types:    len(a.Mimes),
		Exec:     a.Argv0,
		State:    a.ExecState.String(),
		Source:   a.SourcePath,
		IsUser:   a.Origin == xdg.LayerUserApps,
		Siblings: a.Siblings,
	}
	if r.Name == "" {
		r.Name = a.ID
	}
	if r.Exec == "" {
		r.Exec = a.Exec
	}
	if r.Exec == "" {
		r.Exec = "(no Exec)"
	}
	if a.ExecState != desktop.ExecOK {
		r.Dead = true
		r.Badges = append(r.Badges, a.ExecState.String())
	}
	if a.Exec != "" && !a.HandlesFiles() && !a.HandlesURLs() {
		r.Badges = append(r.Badges, "no %f or %u")
	}
	if a.NoDisplay {
		r.Dead = true
		r.Badges = append(r.Badges, "NoDisplay")
	}
	if a.Hidden {
		r.Dead = true
		r.Badges = append(r.Badges, "Hidden")
	}
	if len(a.Siblings) > 0 {
		r.Badges = append(r.Badges, "another entry points at this binary")
	}
	return r
}

// SelectApp makes row i the selected application.
func (m *Model) SelectApp(i int) {
	if i < 0 || i >= len(m.appRows) {
		return
	}
	m.selectApp(i)
}

func (m *Model) selectApp(i int) {
	m.appSel = i
	m.appDetail = m.buildAppDetail(m.appRows[i].ID)
}

// buildAppDetail is the pane's content: the whole entry, the actions that
// apply and, once Reveal was pressed, the path in words.
func (m *Model) buildAppDetail(id string) *AppDetail {
	a := m.byID[id]
	if a == nil {
		return nil
	}
	d := &AppDetail{
		AppRow:     m.appRow(a),
		Comment:    a.Comment,
		Icon:       a.Icon,
		Categories: a.Categories,
		Problems:   a.Problems,
		HasUser:    m.userEntryPath(id) != "",
	}
	for _, t := range a.Mimes {
		d.Mimes = append(d.Mimes, string(t))
	}
	switch {
	case d.HasUser:
		d.Actions = append(d.Actions, "Edit entry… and Remove local entry… write to "+m.userEntryPath(id))
	case d.IsUser:
		d.Actions = append(d.Actions, "Edit entry… and Remove local entry… write to "+a.SourcePath)
	default:
		d.Actions = append(d.Actions,
			"Edit entry… writes a copy into "+m.userAppsDir()+" — zen-def never writes a system directory")
	}
	if m.CacheStaleReport() == "" {
		d.Actions = append(d.Actions, "the desktop database is up to date")
	} else {
		d.Actions = append(d.Actions, m.CacheStaleReport())
	}
	return d
}

// RevealPath is [Reveal path]. It does NOT spawn a file manager: the runtime
// runs no subprocesses at all (D11, the Makefile's no-exec gate), so "reveal"
// puts the entry's path in the detail pane and in the status line, where it
// can be read and copied. That is the whole useful effect, said honestly
// instead of a button that quietly does nothing.
func (m *Model) RevealPath() string {
	if m.appDetail == nil {
		return ""
	}
	p := m.appDetail.Source
	if p == "" {
		return ""
	}
	m.appDetail.Reveal = p
	m.status = StatusLine{Kind: StatusInfo, Text: "Entry file: " + p}
	return p
}

// RevealShown is the revealed path ("" until Reveal was pressed).
func (m *Model) RevealShown() string {
	if m.appDetail == nil {
		return ""
	}
	return m.appDetail.Reveal
}

// CanEditApp / CanRemoveApp / CanRebuildCache are the three buttons' enable
// rules, decided here so the Layout files contain no conditions.
func (m *Model) CanEditApp() bool {
	return m.appDetail != nil && m.byID[m.appDetail.ID] != nil
}

// CanRemoveApp is true only for an entry that lives in the user's own
// applications directory: a system entry is not ours to delete.
func (m *Model) CanRemoveApp() bool {
	return m.appDetail != nil && m.appDetail.HasUser
}

// userAppsDir is the (Rooted) user applications directory — the only place
// zen-def ever writes a .desktop.
func (m *Model) userAppsDir() string {
	for _, l := range m.env.ApplicationsDirs() {
		if l.Kind == xdg.LayerUserApps {
			return l.Path
		}
	}
	if m.env.DataHome == "" {
		return ""
	}
	return m.env.ResolvePath(filepath.Join(m.env.DataHome, "applications"))
}

// userEntryPath is the path of the USER entry for an id, "" when there is
// none. It is the file Edit/Remove operate on (Q2).
func (m *Model) userEntryPath(id string) string {
	dir := m.userAppsDir()
	if dir == "" || id == "" {
		return ""
	}
	p := filepath.Join(dir, id)
	if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
		return p
	}
	return ""
}

// ------------------------------------------------------- the desktop database ---

// CacheStaleNow reports whether the user's mimeinfo.cache fails to describe the
// entries in the user's applications directory (F19). The bool is the
// [Rebuild desktop database… ] button's enable rule.
func (m *Model) CacheStaleNow() (missing []mime.Type, stale bool) {
	dir := m.userAppsDir()
	if dir == "" {
		return nil, false
	}
	return desktop.CacheStale(m.env, dir)
}

// CacheStaleReport is the banner sentence, or "" when there is nothing to say.
func (m *Model) CacheStaleReport() string {
	missing, stale := m.CacheStaleNow()
	if !stale {
		return ""
	}
	n := len(missing)
	more := ""
	if n > 3 {
		more = fmt.Sprintf(" (e.g. %s, …)", strings.Join([]string{string(missing[0]), string(missing[1]), string(missing[2])}, ", "))
	} else {
		more = fmt.Sprintf(" (%s)", strings.Join(toStrings(missing), ", "))
	}
	return fmt.Sprintf("%d declared MIME type(s) are missing from %s/%s%s — a consumer will not offer those apps until the database is rebuilt (F19)",
		n, m.userAppsDir(), desktop.MimeCacheName, more)
}

// cacheTypeLines is how many `type=ids;` lines a rendered cache holds.
func cacheTypeLines(b []byte) int {
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, "=") {
			n++
		}
	}
	return n
}

func toStrings(ts []mime.Type) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, string(t))
	}
	return out
}

// BeginRebuild is the [Rebuild desktop database…] button and the banner's
// [Rebuild] action: it plans the regenerated cache and shows the preview.
// Nothing is written until Confirm.
func (m *Model) BeginRebuild() error {
	if m.bodyBlocked() {
		return fmt.Errorf("a dialog is already open")
	}
	w, err := m.cacheWrite(nil, nil)
	if err != nil {
		m.status = StatusLine{Kind: StatusError, Text: err.Error()}
		return err
	}
	missing, _ := m.CacheStaleNow()
	ops := []mimeapps.Op{{
		Path:  w.Path,
		Group: "MIME Cache",
		Key:   "(regenerated)",
		Old:   fmt.Sprintf("%d type line(s)", m.cacheLineCount(w.Path)),
		New:   fmt.Sprintf("%d type line(s)", cacheTypeLines(w.Bytes)),
		Kind:  mimeapps.OpSet,
	}}
	for _, t := range missing {
		ops = append(ops, mimeapps.Op{Path: w.Path, Group: "MIME Cache", Key: string(t), Kind: mimeapps.OpAddList})
	}
	p := mimeapps.NewPlan(m.env, m.hints(), "", []mimeapps.Write{w}, ops...)
	m.plan, m.planSet, m.planKind, m.planErr = p, true, planRebuild, nil
	m.status = StatusLine{Kind: StatusInfo,
		Text: fmt.Sprintf("Rewrite %s so the installed entries are visible to every consumer (F19).", w.Path)}
	return nil
}

// cacheLineCount is how many type lines a cache file has now (0 when absent).
func (m *Model) cacheLineCount(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n := 0
	for _, l := range strings.Split(string(data), "\n") {
		if strings.Contains(l, "=") {
			n++
		}
	}
	return n
}

// cacheWrite renders the user cache with the pending change applied. add is
// id → every type it will declare; drop lists ids being removed entirely.
//
// Every id named in `add` is dropped from the scanned cache before its new type
// list is inserted. The directory scan reads the files as they are on disk right
// now, so an entry that *loses* a type would otherwise keep advertising it
// (review HIGH 1: "Open With" still offers the app for types it no longer
// claims, and because CacheStale only looks for declared-but-not-cached, the
// Rebuild button would never heal it either). A cache that already holds these
// exact bytes produces no Write at all (§5.4: a no-op touches nothing).
func (m *Model) cacheWrite(add map[string][]mime.Type, drop []string) (mimeapps.Write, error) {
	dir := m.userAppsDir()
	if dir == "" {
		return mimeapps.Write{}, fmt.Errorf("no user applications directory: there is no cache to write")
	}
	path := filepath.Join(dir, desktop.MimeCacheName)
	priority := make([]string, 0, len(add))
	for id := range add {
		priority = append(priority, id)
	}
	sort.Strings(priority)
	if len(priority) > 0 {
		drop = append(append(make([]string, 0, len(drop)+len(priority)), drop...), priority...)
	}
	b, err := desktop.RenderMIMECacheChange(m.env, dir, priority, add, drop)
	if err != nil {
		return mimeapps.Write{}, fmt.Errorf("rendering the desktop database: %w", err)
	}
	cur, err := os.ReadFile(path)
	if err == nil && string(cur) == string(b) {
		return mimeapps.Write{}, nil // already correct: zero writes
	}
	d, err := mimeapps.Missing(path, 0)
	if err != nil {
		return mimeapps.Write{}, fmt.Errorf("%s: %w", path, err)
	}
	return mimeapps.Write{Path: path, Bytes: b, BaseHash: d.Hash()}, nil
}

// ------------------------------------------------------------- the role strip ---

// m0 is the friendly form of a desktop id for a chip: no vendor prefix, no
// ".desktop". It lives with the model because the shortened name is part of
// the Caption the strip prints, and every printed string is decided here.
func m0(id string) string {
	s := strings.TrimSuffix(id, desktop.EntrySuffix)
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}
	return s
}

// RoleEntry is one button of the Common-tasks strip.
type RoleEntry struct {
	Role  mime.Role
	Label string
	Types []mime.Type
	// Current is the app that is already the default for EVERY type of the
	// role ("" when they disagree or one is unset), so the strip can show it.
	Current string
	// Partial says some of the bundle has a default even though no single app
	// has all of it — the difference between "Mixed" and "not set", which is
	// the answer a user wants before clicking.
	Partial bool
	Active  bool
	// Caption is the strip's whole sub-line, decided here so the chip only
	// paints: the shortened app name when one app covers the bundle, "click
	// to clear" on the active role, "mixed" for a partial bundle and "not
	// set" for an empty one (pattern #8: the widget prints this, it never
	// picks between it).
	Caption string
}

// rolesList is the strip's content: every row of the Model's role table that
// the settings file did not disable, in the table's order (mime.RoleTable rows
// in, buttons out — the strip has no opinion of its own about what a role is
// called or in which order it appears).
func (m *Model) rolesList() []RoleEntry {
	rows := m.roleTable().Rows()
	out := make([]RoleEntry, 0, len(rows))
	for _, d := range rows {
		e := RoleEntry{Role: d.Role, Label: d.Label, Types: m.canonicalBundle(d.Types), Active: m.roleIs(d.Role)}
		e.Current, e.Partial = m.roleCoverage(d.Role)
		switch {
		case e.Current != "":
			e.Caption = m0(e.Current)
		case e.Active:
			e.Caption = "click to clear"
		case e.Partial:
			e.Caption = "mixed"
		default:
			e.Caption = "not set"
		}
		out = append(out, e)
	}
	return out
}

// Roles is the strip's data.
func (m *Model) Roles() []RoleEntry { return m.rolesList() }

// roleCoverage answers the two questions the chip prints: the app that covers
// the WHOLE bundle ("" when none does), and whether anything at all is set —
// "3 of 5 set" and "nothing set" want different badges.
func (m *Model) roleCoverage(r mime.Role) (current string, partial bool) {
	ones, set, total, agree := "", 0, 0, true
	// The SAME canonical keys the plan will write, or the chip would report
	// "nothing set" for a bundle whose default lives under the modern name.
	for _, t := range m.canonicalBundle(m.roleTable().Types(r)) {
		total++
		val, ok := m.view.ExplicitDefault(t)
		if !ok || len(val.IDs) != 1 {
			continue
		}
		set++
		if ones == "" {
			ones = val.IDs[0]
		} else if ones != val.IDs[0] {
			agree = false // two apps claim the bundle: "who is my browser?" has no answer
		}
	}
	if agree && ones != "" && set == total {
		return ones, false
	}
	return "", set > 0
}

// ChooseRole puts the strip on one role (clicking the active role again clears
// it) and moves the type selection to the role's first type so the detail pane
// explains what is about to happen.
//
// The search text is deliberately untouched: a role is a filter on the list
// (see resolveRoleQuery), and writing the first type into the model's query —
// as the first pass did — drew one row of a bundle that promises several, or no
// row at all when that first type has no glob in the database. The editor also
// owns the visible text, so the list would have been filtered by words nobody
// typed.
func (m *Model) ChooseRole(r mime.Role) {
	if m.roleIs(r) {
		m.ClearRole()
		return
	}
	if len(m.roleTable().Types(r)) == 0 {
		return // an empty role: the strip stays off rather than on nothing
	}
	m.role = r
	m.recalc()
	if i := indexOfRow(m.rows, m.roleTypes()[0]); i >= 0 {
		m.Select(i)
	}
	m.status = StatusLine{Kind: StatusInfo, Text: m.roleSentence()}
}

// ClearRole takes the strip off, which puts the whole universe back in the list.
func (m *Model) ClearRole() {
	m.role = ""
	m.recalc()
	m.Replan()
	m.status = StatusLine{Kind: StatusInfo, Text: m.footer()}
}

// ActiveRole is the strip's current role ("" when off).
func (m *Model) ActiveRole() mime.Role { return m.role }

// roleActive reports whether the strip is on.
func (m *Model) roleActive() bool { return m.role != "" }

// roleIs reports whether the strip is on this very role.
func (m *Model) roleIs(r mime.Role) bool { return m.roleActive() && m.role == r }

// roleFor answers the strip's question with the spelling this machine uses:
// the bundle names the modern name, but the row the user clicked resolved
// through the aliases file, so both are canonicalised before the lookup
// (mime.DB.Canonical).
func (m *Model) roleFor(t mime.Type) (mime.Role, bool) {
	return m.roleTable().RoleOf(m.db.Canonical(t))
}

// canonicalBundle is a role's declared types spelled the way this machine's
// database spells them: alias names resolved, declaration order kept (the
// first type is the one the detail pane selects), duplicates dropped so two
// spellings of one type still yield ONE registry key.
func (m *Model) canonicalBundle(ts []mime.Type) []mime.Type {
	out := make([]mime.Type, 0, len(ts))
	seen := map[mime.Type]bool{}
	for _, t := range ts {
		c := m.db.Canonical(t)
		if seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// roleTypes is the active role's type list, canonicalised for this machine
// (see canonicalBundle) and filtered to types the strip can actually write (a
// role's type is always a valid type, so this only drops nothing today — it is
// the guard against a future table edit).
func (m *Model) roleTypes() []mime.Type {
	if !m.roleActive() {
		return nil
	}
	return m.canonicalBundle(m.roleTable().Types(m.role))
}

// AssignLabel is the assign button's caption: one line, or the whole role.
func (m *Model) AssignLabel() string {
	if m.roleActive() {
		return "Set for all " + itoa(len(m.roleTypes())) + " types…"
	}
	return "Set default…"
}

// roleSentence is the plain-English line of the role strip.
func (m *Model) roleSentence() string {
	ts := m.roleTypes()
	return fmt.Sprintf("%s: one change for %d type(s) — %s. Pick an app and the preview lists every line.",
		m.roleTable().Label(m.role), len(ts), strings.Join(toStrings(ts), ", "))
}

// RoleSentence is the strip's explanation for the detail pane.
func (m *Model) RoleSentence() string { return m.roleSentence() }

// rolePlan plans the whole bundle in ONE plan, which is the only correct shape:
// every Write carries the whole file, so N separate plans would undo each other
// (see mimeapps.PlanSetDefaults). The D9 patch step belongs to BuildPlan, which
// calls addPatchExec once for either path (calling it here too duplicated the
// entry and cache writes).
func (m *Model) rolePlan(d *mimeapps.Doc, id string) (*mimeapps.Plan, error) {
	items := make([]mimeapps.Assignment, 0, 5)
	seen := map[mime.Type]bool{}
	for _, t := range m.roleTypes() {
		if seen[t] {
			continue
		}
		seen[t] = true
		items = append(items, mimeapps.Assignment{Type: t, ID: id})
	}
	return mimeapps.PlanSetDefaults(m.env, d, items, m.options())
}

// indexOfRow is the position of one type in a row list, -1 when absent.
func indexOfRow(rows []Row, t mime.Type) int {
	for i, r := range rows {
		if r.Type == t {
			return i
		}
	}
	return -1
}

// --------------------------------------------------------------- D9, %u ---

// WantsURLs reports whether the type the user is working on receives a URL
// rather than a file path, which decides the field code. The wizard's own
// selection wins over the strip and the detail pane, because that is the
// decision the wizard is about to write down.
func (m *Model) WantsURLs() bool {
	if m.wizard != nil {
		return m.roleTable().WantsAny(m.wizardTypes())
	}
	if m.roleActive() {
		for _, t := range m.roleTypes() {
			if m.roleTable().WantsURLs(t) {
				return true
			}
		}
		return false
	}
	return m.detail != nil && m.roleTable().WantsURLs(m.detail.Type)
}

// FieldCode is the Exec field code the role demands: "%u" for URL roles,
// "%F" for file roles, "" when neither matters (plan §5.3).
func (m *Model) FieldCode() string {
	if m.WantsURLs() {
		return "%u"
	}
	return "%F"
}

// warnFieldCode adds the plan's NO_FIELD_CODE warning (D9): making an app the
// default for a URL type when its Exec has no %u/%U is the failure mode where
// "the tool wrote the file and links still don't open". The decision is
// patchState's, so the sentence and the checkbox can never disagree (A1).
func (m *Model) warnFieldCode(p *mimeapps.Plan, id string) {
	a := m.byID[id]
	if a == nil || p == nil {
		return
	}
	label, needed, fixable := m.patchState(id)
	if !needed {
		return
	}
	if fixable {
		p.AddWarn(mimeapps.Warning{
			Code: mimeapps.WarnNoFieldCode,
			Msg: fmt.Sprintf("%s has no %%u in Exec (%s), so it cannot receive the URL: the link will not open. Tick \"%s\" below to fix it.",
				id, a.Exec, label),
			Fixable: true,
		})
		return
	}
	p.AddWarn(mimeapps.Warning{
		Code: mimeapps.WarnNoFieldCode,
		Msg: fmt.Sprintf("%s has no %%u in Exec (%s), so it cannot receive the URL: the link will not open; edit its Exec to add %s.",
			id, a.Exec, m.FieldCode()),
		Fixable: false,
	})
}

// patchState is the ONE answer to the D9 question for one application: the
// checkbox's label, whether the entry needs the role's field code at all
// (needed), and whether we could really write the fix (fixable).
//
// needed asks desktop.HasFieldCode — the token-exact test the catalog badges
// use — of the entry we would actually copy, so "%u" glued into a path counts
// as the literal text it is. fixable additionally demands that appending the
// code CHANGES the Exec and that the result re-renders (F35: an entry whose
// groups we cannot represent is never silently rewritten). A patch that would
// put back the bytes it read is not a fix, so it is not offered, not warned
// about as tickable, not planned and not written (A1).
func (m *Model) patchState(id string) (label string, needed, fixable bool) {
	label = m.patchLabel(id)
	a := m.byID[id]
	if a == nil || !m.WantsURLs() {
		return label, false, false
	}
	en := m.sourceEntry(a)
	if desktop.HasFieldCode(en.Exec, "%u", "%U") {
		return label, false, false
	}
	patched, changed := m.withFieldCode(en)
	if !changed {
		return label, true, false
	}
	if _, err := desktop.RenderEntry(patched); err != nil {
		return label, true, false
	}
	return label, true, true
}

// SetPatchExec is the D9 checkbox's state.
func (m *Model) SetPatchExec(on bool) {
	m.patchExec = on
	m.Replan()
}

// patchExecWarning offers the fix next to the warning.
func (m *Model) patchExecWarning(p *mimeapps.Plan, id string) {
	if p == nil || m.patchExec {
		return
	}
	label, needed, fixable := m.patchState(id)
	if needed && fixable {
		p.AddWarn(mimeapps.Warning{
			Code:    mimeapps.WarnNoFieldCode,
			Msg:     "tick \"" + label + "\" below to fix this",
			Fixable: true,
		})
	}
}

// PatchOffered is the label of the D9 checkbox for the plan on screen, "" when
// the option does not apply. The warning text promises a checkbox; this is the
// function that makes the promise true, so the preview must draw exactly what
// it returns (review MED 5: the option used to exist only in the sentence).
func (m *Model) PatchOffered() string {
	id := m.pickedID()
	_, needed, fixable := m.patchState(id)
	if needed && fixable {
		return m.patchLabel(id)
	}
	return ""
}

// PatchExecOn exposes the checkbox state to the widgets.
func (m *Model) PatchExecOn() bool { return m.patchExec }

// patchLabel is the checkbox's text.
func (m *Model) patchLabel(id string) string {
	return "Add " + m.FieldCode() + " to the local copy of " + id
}

// addPatchExec appends the corrected entry (and the cache that must name it)
// to the plan, when the checkbox is on, it is needed and it would really fix
// something. A patch that changes nothing writes nothing: no Write, no Op (A1).
func (m *Model) addPatchExec(p *mimeapps.Plan, id string) error {
	a := m.byID[id]
	if a == nil || !m.patchExec {
		return nil
	}
	if _, needed, fixable := m.patchState(id); !needed || !fixable {
		return nil
	}
	en, changed, err := m.patchedEntry(a)
	if err != nil || !changed || en.Exec == a.Exec {
		return err
	}
	b, err := desktop.RenderEntry(en)
	if err != nil {
		return err
	}
	path := m.userEntryPath(id)
	if path == "" {
		path = filepath.Join(m.userAppsDir(), id)
	}
	d, err := mimeapps.Missing(path, 0)
	if err != nil {
		return err
	}
	w := mimeapps.Write{Path: path, Bytes: b, BaseHash: d.Hash()}
	cw, err := m.cacheWrite(map[string][]mime.Type{id: en.Mimes}, nil)
	if err != nil {
		return err
	}
	// Commitment order: the entry, then the index that makes it visible.
	ws := []mimeapps.Write{w}
	if cw.Path != "" {
		ws = append(ws, cw)
	}
	ws = append(ws, p.Writes...)
	p.Writes = ws
	p.Ops = append([]mimeapps.Op{{
		Path:  path,
		Group: "Desktop Entry",
		Key:   "Exec",
		Old:   a.Exec,
		New:   en.Exec,
		Kind:  mimeapps.OpSet,
	}}, p.Ops...)
	return nil
}

// patchedEntry is the local copy of an entry with the role's field code added
// to Exec. The Keys map is what RenderEntry writes, so both carry the change.
// The bool says whether that addition changed the Exec at all: a caller that
// gets false must write nothing and plan nothing (A1).
func (m *Model) patchedEntry(a *desktop.App) (desktop.Entry, bool, error) {
	en, changed := m.withFieldCode(m.sourceEntry(a))
	return en, changed, nil
}

// withFieldCode is patchedEntry's edit alone: the entry with the role's field
// code appended to Exec as a STANDALONE token, which is what the spec and
// desktop.HasFieldCode count. Whether the Exec already carries one is asked
// and answered by patchState; this only ever adds.
func (m *Model) withFieldCode(en desktop.Entry) (desktop.Entry, bool) {
	before := en.Exec
	en.Exec = strings.TrimSpace(before) + " " + m.FieldCode()
	if en.Keys == nil {
		en.Keys = map[string]string{}
	}
	en.Keys["Exec"] = en.Exec
	return en, en.Exec != before
}

// sourceEntry is the parsed entry behind an app: the raw bytes from the user
// file when one exists (Q2: edit in place, never re-derive from App), and the
// catalog's copy otherwise.
func (m *Model) sourceEntry(a *desktop.App) desktop.Entry {
	if p := m.userEntryPath(a.ID); p != "" {
		if en, err := desktop.ReadEntryIn(m.env, p); err == nil && en.ID != "" {
			return en
		}
	}
	en := a.Entry()
	if en.ID == "" {
		en.ID = a.ID
	}
	if en.Keys == nil {
		en.Keys = map[string]string{}
	}
	return en
}
