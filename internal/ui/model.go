package ui

// This file is the whole brain of the front end. It imports NOTHING from
// gioui.org (plan §5.5): every string the window prints — badges, provenance,
// "no default set — would open with X (implicit)" — is produced here, so a
// test can assert it without a display. If a Layout method ever needs an `if`
// about MIME or registry semantics, that `if` belongs in this file.
//
// Concurrency contract (three rules, no more):
//
//   - all state below is touched on the event goroutine only;
//   - the slow loads (Catalog, the re-seeded MIME database, the descriptions,
//     the icon index) run in the one goroutine started by Start and post to
//     msgs, which the frame loop drains at the top of every frame;
//   - Apply happens inline in the click handler: it is one small file rewrite
//     and the window is meant to block for it.

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"zen-def/internal/config"
	"zen-def/internal/desktop"
	"zen-def/internal/mime"
	"zen-def/internal/mimeapps"
	"zen-def/internal/xdg"
)

// Tab is which tab is showing. TabApps is phase 7's; the value and the enum
// exist now so the tab bar needs no new logic later.
type Tab uint8

const (
	TabTypes Tab = iota
	TabApps
)

// String is the tab bar label.
func (t Tab) String() string {
	switch t {
	case TabApps:
		return "Applications"
	}
	return "Types"
}

// StatusKind colours the status line.
type StatusKind uint8

const (
	StatusInfo StatusKind = iota
	StatusOK
	StatusWarn
	StatusError
)

// StatusLine is the single line at the bottom of the window. After Apply it
// is built from the mimeapps.Receipt, never from the intent (§5.4).
type StatusLine struct {
	Kind StatusKind
	Text string
}

// BannerKind separates a note from something the user may act on.
type BannerKind uint8

const (
	BannerNote BannerKind = iota
	BannerWarn
)

// ActionKind identifies a banner action HANDLER. It is a key, never the
// printed text: the label comes from Label(), so rewording a button cannot
// break the dispatch (BannerAction switches on the key, the widgets print
// Label(), and the Applications-tab button calls BannerAction with the same
// constant the banner carries).
type ActionKind string

const (
	// ActionRebuild regenerates the user mimeinfo.cache (F19). It is the one
	// action the banner offers, and the same verb the Applications tab's
	// [Rebuild] button performs.
	ActionRebuild ActionKind = "rebuild-desktop-database"
)

// Label is the button text for an action. Renaming a label here changes the
// paint only — routing reads the ActionKind, not this string.
func (a ActionKind) Label() string {
	switch a {
	case ActionRebuild:
		return "Rebuild desktop database"
	}
	return string(a)
}

// Banner is one line of the banner area: a shadow file exists, the desktop
// database is stale, shared-mime-info is missing, descriptions are loading.
type Banner struct {
	Kind   BannerKind
	Text   string
	Action ActionKind // optional handler key ("" = no button); paint its Label()
}

// Row is one line of the Types list.
type Row struct {
	Type        mime.Type // normalised: the key of everything downstream
	Display     string    // the spelling the database or the registry used
	Nickname    string    // "pdf", "https link", "Plain text"
	Description string    // "" until the descriptions land
	Explicit    string    // the id a file really names; "" when nothing does
	OwnerBadge  string    // "user" · "shadow" · "system" · "defaults" · ""
	OwnerPath   string    // the file that owns Explicit
	Implicit    string    // what a consumer would pick with nothing set (F21)
	Customised  bool      // has an explicit default ⇒ pinned to the top
	Found       string    // "extension" | "content" when a typed path resolved
	Default     string    // right-hand column, ready to print
}

// Candidate is one app in the detail pane's radio list.
type Candidate struct {
	ID       string // desktop id, e.g. "org.kde.kate.desktop"
	Name     string // localised entry name
	Exec     string // Argv0, for the "cannot launch" badge
	Source   string // the .desktop path (xdgctl's FILE column)
	Badges   []string
	Declares bool // its MimeType= names the selected type
	RoleHint bool // its Categories match the type's role
	Dead     bool // NoDisplay / Hidden / unreachable Exec ⇒ last, never hidden
	Picked   bool
}

// Detail is the right-hand pane: everything about the selected type.
type Detail struct {
	Type         mime.Type
	Nickname     string
	Display      string
	Description  string
	Extensions   []string
	Found        string // "Detected from: extension|content" when a path was typed
	Explicit     string
	ExplicitName string // the entry Name of Explicit, when the catalog knows it
	OwnerBadge   string
	OwnerPath    string
	Implicit     string
	Header       string   // the one sentence that replaces a bare checkbox
	Added        []string // [Added Associations] chips
	Candidates   []Candidate
	SelCandidate int // -1 = nothing picked, which is what F21 demands
	Footer       string
}

// MsgKind is what an async load delivered.
type MsgKind uint8

const (
	MsgIcons MsgKind = iota
	MsgApps
	MsgDB
)

// Msg is one completed async load. It carries data only; Model.accept folds
// it in, and accept runs on the event goroutine.
// Msg is one completed async load. Gen is the catalog generation it was
// started in: a delivery older than the current generation is dropped (review
// LOW 6), because reloadCatalog already installed fresher data.
type Msg struct {
	Gen    int
	Kind   MsgKind
	Apps   []*desktop.App
	Report desktop.Report
	DB     *mime.DB
	MRep   mime.Report
	Icons  *desktop.IconIndex
	Err    error
}

// Model is all of the application's state, as plain data.
type Model struct {
	// gen counts catalog reloads: a write bumps it, so an in-flight load started
	// before that write is recognised as stale when it lands (review LOW 6: the
	// startup catalog could undo a write made in the first milliseconds).
	gen       int
	reloading bool // one retry per stale universe delivery, so Start cannot recurse

	env    xdg.Env
	db     *mime.DB
	apps   []*desktop.App
	view   *mimeapps.View
	report mime.Report // what the MIME load found (drives the banners)
	appRep desktop.Report
	icons  *desktop.IconIndex

	tab    Tab
	query  string
	rows   []Row
	sel    int
	detail *Detail

	plan     *mimeapps.Plan
	planSet  bool
	planKind planKindT
	planErr  error
	status   StatusLine
	busy     bool
	banner   []Banner

	// foundBy / foundType describe a path query that resolved: "Detected
	// from: extension|content" on that one row.
	foundBy   string
	foundType mime.Type
	disp      map[mime.Type]string // normalised type → the spelling we show

	// Assign options the preview dialog exposes as checkboxes. They are
	// state here rather than widget state so a test can set them and re-plan.
	// Their starting values come from the settings file (F24's
	// `add_added_associations` and D16's `also_write_shadow`), which is applied
	// in settings.go; a click in the dialog overwrites them for the session.
	addAssoc   bool
	alsoShadow bool

	// Phase 7: the Applications tab's own list, selection and detail pane
	// (§5.5). It is a separate query because "which app?" and "which type?"
	// are different questions and neither answer should vanish when the user
	// switches tabs.
	appQuery  string
	appRows   []AppRow
	appSel    int
	appDetail *AppDetail

	// role is the Common-tasks strip's active role ("" = none). It turns the
	// single-line assign into a one-preview bundle (PlanSetDefaults).
	role mime.Role
	// roles is the Common-tasks TABLE the whole UI asks its role questions of:
	// the built-in rows of mime.DefaultRoles patched by the settings file's
	// "roles" list. It is resolved once, from the loaded settings, so the strip,
	// the wizard, the candidate ranking and the field-code rule can never
	// disagree about what a role is (two label maps and three order lists were
	// how one added a role before; there is now one row of data).
	roles *mime.RoleTable
	// patchExec is the D9 checkbox: add the role's field code to the local
	// copy of the entry, because an Exec without %u cannot receive a URL.
	patchExec bool

	wizard *Wizard  // the register-an-app dialog, nil when closed
	editor *Editor  // the Edit entry dialog, nil when closed
	remove *Removal // the Remove local entry dialog, nil when closed
	// browser is the path chooser (F17) sitting above whichever dialog opened
	// it, nil when none is open. It belongs to the Model, not to a dialog, so
	// every field in the app can ask for a path.
	browser *Browser

	// set is zen-def's OWN settings — text size, wheel speed, theme — and the
	// file a change is written back to. setNotes is what the load has to say
	// for itself, which main prints once (portable-design: never be magic).
	set      settings
	setNotes []string

	// Async bookkeeping.
	// claims is keyed by the CANONICAL type (see declares), so an entry that
	// still spells text/xml is found when the row says application/xml.
	claims  map[mime.Type][]string // type → live ids claiming it, consumer order
	byID    map[string]*desktop.App
	pending int
	msgs    chan Msg
	notify  func()
	ctx     context.Context
	cancel  context.CancelFunc
}

// NewModel reads the cheap layers synchronously — the registry merge is tens
// of microseconds and the glob database a few milliseconds — so the first
// frame already has a full list. The application catalog, the re-seeded
// universe, the descriptions and the icon index arrive later through Start.
//
// The settings are ARGUMENTS, not something this function goes and reads: the
// process loads config.json exactly once, in cmd/zen-def/main.go, and hands the
// values, the notes that load produced and the file a change is written back to
// through here. A second read would be a second answer — and the window's
// geometry now needs the same cfg main already holds.
func NewModel(e xdg.Env, cfg config.Config, where config.Location, notes []string) (*Model, error) {
	if !e.Valid() {
		return nil, fmt.Errorf("zen-def: $HOME is not resolvable, so there is no user registry to read or write (set HOME or XDG_CONFIG_HOME)")
	}
	m := &Model{
		env:  e,
		tab:  TabTypes,
		sel:  -1,
		msgs: make(chan Msg, 8),
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.applySettings(cfg, notes, where)
	m.buildRoles()

	v, err := mimeapps.Merge(e, m.hints())
	if v == nil {
		return nil, fmt.Errorf("zen-def: reading the registry: %w", err)
	}
	m.view = v

	db, rep := mime.Load(e, m.extra())
	m.db, m.report = db, rep

	m.recalc()
	m.refreshBanners()
	m.status = StatusLine{Kind: StatusInfo, Text: m.footer()}
	return m, nil
}

// Start launches the one async load goroutine. notify is usually
// Window.Invalidate: a delivery that lands while the window is idle must
// still repaint.
func (m *Model) Start(notify func()) {
	m.notify = notify
	m.busy = true
	m.pending = len(loaders)
	m.refreshBanners()
	// Snapshot what the goroutine must not read later: the registry keys, the
	// role table and notify itself are model state, and model state belongs to
	// the event goroutine. notify rides in the snapshot because a second Start
	// (a reload, a test that starts twice) would otherwise be writing the field
	// a loader still holds — a data race on the repaint callback.
	go m.load(m.loadSnapshotNow(notify), m.gen)
}

// reloadAsync restarts the async load after our own write made the in-flight one
// stale. Separate from Start because it must not touch the status line: the
// receipt the user is reading matters more than a spinner (§5.5).
func (m *Model) reloadAsync() {
	m.pending += len(loaders)
	m.busy = true
	go m.load(m.loadSnapshotNow(m.notify), m.gen)
}

// Close stops the async goroutine. Safe to call twice.
func (m *Model) Close() {
	if m.cancel != nil {
		m.cancel()
	}
}

// loadSnapshot is what the async loaders may read: the event goroutine fills
// it in before starting load(), which then touches no Model field at all.
type loadSnapshot struct {
	// keys are the registry's own keys, both sections (F23).
	keys []mime.Type
	// roleSchemes are the x-scheme-handler types the role table bundles
	// (the roles are the SOURCE for those rows).
	roleSchemes []mime.Type
	// userSchemes are the `extra_schemes` entries the settings file named. They
	// ride in the snapshot for the same reason the role schemes do: the Model
	// field they come from belongs to the event goroutine, and a loader may not
	// reach into the Model.
	userSchemes []mime.Type
	// iconTheme is `icon_theme`: the name the icon index should prefer ("" for
	// "detect it yourself"), passed as an argument rather than stamped on the
	// Env (which is a value every loader shares).
	iconTheme string
	// notify is the repaint callback captured when the load started. A loader may
	// not read Model.notify: the event goroutine owns that field and may replace
	// it (a second Start) while this goroutine is mid-flight.
	notify func()
}

// loader is one async delivery: what load() runs, and what pending counts.
// The list below is the ONE owner of the number — Start, reloadAsync and the
// test drain all read len(loaders), so adding a delivery is adding a row,
// never hunting for a 3 that must become a 4.
type loader struct {
	name string
	// run posts its own Msg and hands the next loader the app catalog it
	// should see (the catalog loader produces it; a loader never reads Model
	// fields, only the snapshot and what came before it).
	run func(m *Model, snap loadSnapshot, gen int, apps []*desktop.App) []*desktop.App
}

// loaders are the async deliveries of load(), in their start order: icons
// (its own goroutine inside desktop), the catalog, then the universe
// re-seeded with the app types plus the streamed descriptions.
var loaders = []loader{
	{"icons", func(m *Model, snap loadSnapshot, gen int, apps []*desktop.App) []*desktop.App {
		go func() {
			ix := desktop.NewIconIndexTheme(m.env, snap.iconTheme)
			ix.Wait()
			m.post(snap, Msg{Gen: gen, Kind: MsgIcons, Icons: ix})
		}()
		return apps
	}},
	{"apps", func(m *Model, snap loadSnapshot, gen int, _ []*desktop.App) []*desktop.App {
		apps, arep := desktop.Catalog(m.env)
		m.post(snap, Msg{Gen: gen, Kind: MsgApps, Apps: apps, Report: arep})
		return apps
	}},
	{"universe", func(m *Model, snap loadSnapshot, gen int, apps []*desktop.App) []*desktop.App {
		db, mrep := mime.Load(m.env, extraFor(snap.keys, appTypesOf(apps), snap.roleSchemes, snap.userSchemes))
		if err := db.LoadDescriptions(); err != nil {
			mrep.Notes = append(mrep.Notes, "descriptions incomplete: "+err.Error())
		}
		m.post(snap, Msg{Gen: gen, Kind: MsgDB, DB: db, MRep: mrep})
		return apps
	}},
}

// load runs off the event goroutine and NEVER touches Model fields; it only
// produces Msg values, one per loader, in the table's order.
func (m *Model) load(snap loadSnapshot, gen int) {
	var apps []*desktop.App
	for _, l := range loaders {
		apps = l.run(m, snap, gen, apps)
	}
}

// post hands one delivery over, or gives up if the window is gone. The
// channel is small and the drainer runs every frame, so a send only blocks
// between frames; the ctx guard keeps a destroyed window from deadlocking.
func (m *Model) post(snap loadSnapshot, msg Msg) {
	select {
	case <-m.ctx.Done():
	case m.msgs <- msg:
		if snap.notify != nil {
			snap.notify()
		}
	}
}

// Drain applies every pending async message. The frame loop calls it before
// laying out, so a delivery is never a frame late.
func (m *Model) Drain() {
	for {
		select {
		case msg := <-m.msgs:
			m.accept(msg)
		default:
			return
		}
	}
}

// keep is the selection marker that survives a rebuild: the type, not the index.
type keep struct {
	Type mime.Type
	Pick string
}

// accept folds one async delivery into the state. Event goroutine only.
func (m *Model) accept(msg Msg) {
	focus := keep{Pick: "-"}
	if m.sel >= 0 && m.sel < len(m.rows) {
		focus.Type = m.rows[m.sel].Type
		if m.detail != nil {
			focus.Pick = m.pickedID()
		}
	}
	// A delivery that started before our own write carries data older than what
	// reloadCatalog already installed (review LOW 6). Icons do not depend on the
	// catalog, so they survive; the catalog itself is dropped, and the universe
	// triggers one fresh load so a type the write just introduced becomes
	// listable instead of staying invisible (§5.2). The race is a few
	// milliseconds wide at startup, which is why -race never saw it.
	if msg.Gen != m.gen {
		if msg.Kind == MsgIcons && msg.Icons != nil {
			m.icons = msg.Icons
		}
		if m.pending > 0 {
			m.pending--
		}
		m.busy = m.pending > 0
		if msg.Kind == MsgDB && !m.reloading {
			m.reloading = true
			m.reloadAsync() // re-seed with the post-write registry and catalog
		}
		return
	}
	switch msg.Kind {
	case MsgIcons:
		m.icons = msg.Icons
	case MsgApps:
		m.apps = msg.Apps
		m.appRep = msg.Report
		m.buildIndexes()
	case MsgDB:
		if msg.DB != nil {
			m.db = msg.DB
		}
		m.report = msg.MRep
	}
	if msg.Err != nil {
		m.report.Notes = append(m.report.Notes, msg.Err.Error())
	}
	if m.pending > 0 {
		m.pending--
	}
	m.busy = m.pending > 0

	m.recalc()
	m.restore(focus)
	// The banners are state too, and two of them are ABOUT the loads: without
	// this the "loading installed applications…" note would outlive every
	// delivery, and the catalog notes (a shadowed id, a stale cache) would only
	// appear after a manual Refresh.
	m.refreshBanners()
}

// buildIndexes prepares the two lookups the rows and the candidates need:
// id → app, and type → the ids a consumer would try in order (F19: the
// user directory first, then the data dirs left to right, then alphabetical —
// which is what update-desktop-database sorts by, F36).
func (m *Model) buildIndexes() {
	m.byID = make(map[string]*desktop.App, len(m.apps))
	m.claims = map[mime.Type][]string{}

	ordered := append([]*desktop.App(nil), m.apps...)
	sort.SliceStable(ordered, func(i, j int) bool {
		_, oi := provenance(ordered[i].Origin)
		_, oj := provenance(ordered[j].Origin)
		if oi != oj {
			return oi < oj
		}
		return ordered[i].ID < ordered[j].ID
	})
	for _, a := range ordered {
		m.byID[a.ID] = a
		if a.ExecState != desktop.ExecOK {
			continue // F20: a consumer will not reach this one, so it is not the implicit pick
		}
		if a.Hidden {
			// A Hidden=true entry is "treated the same way as a deleted entry"
			// (desktop-entry spec): it is in the mimeinfo.cache, which is why
			// update-desktop-database indexes it (F36), but no consumer offers it.
			// NoDisplay stays: those are hidden from menus only, and a real
			// handler (the geo one in the fixture) is NoDisplay.
			continue
		}
		for _, t := range a.Mimes {
			// The key is the canonical name, the same spelling declares()
			// compares with, so an alias-spelled MimeType= lands on the row a
			// consumer actually asks about.
			n := m.canonical(t)
			m.claims[n] = append(m.claims[n], a.ID)
		}
	}
}

// ------------------------------------------------------------- the row list ---

// RowsFor is the row list a query produces, with the customised types pinned
// to the top. It changes no state, so a test can call it directly.
func (m *Model) RowsFor(q string) []Row {
	return m.rowsFor(m.resolveQuery(q))
}

// queryResult is what a query means: the universe entries it selects, and
// the "Detected from" marker when it was a path that resolved.
type queryResult struct {
	entries   []mime.Entry
	foundType mime.Type
	foundBy   string
	// keepOrder says the entries are already in the order that matters (a
	// role bundle's assignment order) and must not be re-sorted.
	keepOrder bool
}

// rowsFor decorates a resolved query. foundType is carried in the argument
// rather than in the Model so RowsFor stays free of side effects.
func (m *Model) rowsFor(qr queryResult) []Row {
	rows := make([]Row, 0, len(qr.entries))
	for _, e := range qr.entries {
		r := m.decorate(e)
		if e.Type == qr.foundType && qr.foundBy != "" {
			r.Found = qr.foundBy
		}
		rows = append(rows, r)
	}
	// Customised first, everything else in the order Search/All produced. A
	// role bundle keeps its own order instead: the strip's list IS the write
	// order, and pinning the customised rows to the top would put text/html
	// above the scheme handlers the plan writes first. `pin_customised_first:
	// false` in the settings file drops the sort and leaves the database's own
	// order alone.
	if !qr.keepOrder && m.PinsCustomised() {
		sort.SliceStable(rows, func(i, j int) bool {
			return rows[i].Customised && !rows[j].Customised
		})
	}
	return rows
}

// resolveQuery turns a query into the universe entries it selects.
//
// A query starting with "/" or "~" is a PATH, not a search term (plan §5.2:
// Search does not handle paths): it is resolved through db.FromPath, which
// sniffs the content when no glob matches (F5: no *.conf glob exists), and
// the answer becomes the first row with its "Detected from" marker. Otherwise
// the database's tiering answers, and any app whose id or Exec basename
// matches adds the types it declares — the Mimic lesson that people search
// for "kate", not for "text/plain".
func (m *Model) resolveQuery(q string) queryResult {
	var qr queryResult
	q = strings.TrimSpace(q)
	// A Common-tasks role is a filter on the list, so it owns the universe.
	if m.roleActive() {
		return m.resolveRoleQuery(q)
	}
	if q == "" {
		qr.entries = m.db.All()
		return qr
	}
	if isPathQuery(q) {
		abs := m.expandPath(q)
		t, by, err := m.db.FromPath(abs)
		if err == nil {
			qr.foundType, qr.foundBy = t, byName(by)
			head := []mime.Entry{{Type: t, Display: m.displayType(t), Nickname: m.db.Nickname(t)}}
			rest := m.db.Search(string(t), 0)
			qr.entries = append(head, without(rest, t)...)
			return qr
		}
		qr.entries = m.db.Search(filepath.Base(q), 0)
		return qr
	}

	hits := m.db.Search(q, 0)
	seen := map[mime.Type]bool{}
	for _, e := range hits {
		seen[e.Type] = true
	}
	var extra []mime.Entry
	for _, a := range m.appsMatching(q) {
		for _, t := range a.Mimes {
			n := mime.Normalize(t)
			if seen[n] {
				continue
			}
			seen[n] = true
			extra = append(extra, mime.Entry{Type: n, Display: m.displayType(n), Nickname: m.db.Nickname(n)})
		}
	}
	qr.entries = append(hits, extra...)
	return qr
}

// -------------------------------------------------------- the role universe ---

// roleUniverse is the active role's bundle as entries, in assignment order.
// Types the MIME database has never heard of stay in: x-scheme-handler/term has
// no glob and no comment, and a role member is assignable all the same — which
// is exactly why filtering the database's answer was the wrong place for this.
func (m *Model) roleUniverse() []mime.Entry {
	ts := m.roleTypes()
	out := make([]mime.Entry, 0, len(ts))
	for _, t := range ts {
		out = append(out, m.entryFor(t))
	}
	return out
}

// entryFor is the universe entry of a type the caller already knows, spelled
// the way the database would have spelled it.
func (m *Model) entryFor(t mime.Type) mime.Entry {
	return mime.Entry{Type: t, Display: m.displayType(t), Nickname: m.db.Nickname(t)}
}

// resolveRoleQuery is a query inside a role: the bundle is the universe and the
// search text only narrows it, so the list always shows what the button has
// promised to write — every type of the role, not the search hits of its first
// one.
//
// A term that matches nothing in the bundle leaves the bundle visible. The
// alternative is a role click that empties the pane to "no type selected"
// while the status line still counts N types, and the search box — which the
// editor owns, not the model (see searchBar) — would not even show the text
// that hid them.
func (m *Model) resolveRoleQuery(q string) queryResult {
	bundle := m.roleUniverse()
	qr := queryResult{entries: bundle, keepOrder: true}
	if q == "" {
		return qr
	}
	term := q
	if isPathQuery(q) {
		// A path is not a word to match, so it is resolved first and its type
		// is what narrows the bundle; the "Detected from" marker lands on the
		// row when that type is part of the role, and is dropped when not.
		if t, by, err := m.db.FromPath(m.expandPath(q)); err == nil {
			term, qr.foundType, qr.foundBy = string(t), t, byName(by)
		}
	}
	if kept := m.narrow(bundle, term); len(kept) > 0 {
		qr.entries = kept
	}
	return qr
}

// narrow keeps the entries one term can describe. A role holds five types at
// most, so a substring scan beats the database's token index here and survives
// a term the index splits into tokens, like "xhtml".
func (m *Model) narrow(es []mime.Entry, q string) []mime.Entry {
	lq := strings.ToLower(q)
	var out []mime.Entry
	for _, e := range es {
		hay := strings.ToLower(string(e.Type) + " " + e.Nickname + " " + m.db.Description(e.Type))
		if strings.Contains(hay, lq) {
			out = append(out, e)
		}
	}
	return out
}

// appsMatching is the desktop id / Exec basename half of the search.
func (m *Model) appsMatching(q string) []*desktop.App {
	lq := strings.ToLower(q)
	var out []*desktop.App
	for _, a := range m.apps {
		base := strings.TrimSuffix(strings.ToLower(a.ID), desktop.EntrySuffix)
		if strings.Contains(base, lq) || strings.EqualFold(base, lq) {
			out = append(out, a)
			continue
		}
		if a.Argv0 != "" && strings.Contains(strings.ToLower(filepath.Base(a.Argv0)), lq) {
			out = append(out, a)
		}
	}
	return out
}

func isPathQuery(q string) bool {
	return strings.HasPrefix(q, "/") || strings.HasPrefix(q, "~/") || q == "~"
}

// expandPath resolves "~" against the Env, never against os.Getenv (plan §4:
// no path is invented from the process environment twice).
func (m *Model) expandPath(p string) string {
	if p == "~" {
		return m.env.Home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(m.env.Home, p[2:])
	}
	return filepath.Clean(p)
}

func without(es []mime.Entry, t mime.Type) []mime.Entry {
	out := es[:0:0]
	for _, e := range es {
		if e.Type != t {
			out = append(out, e)
		}
	}
	return out
}

func byName(b mime.By) string {
	if b == mime.ByContent {
		return "content"
	}
	return "extension"
}

// decorate turns one universe entry into a printable Row, pulling the
// explicit default, its owner badge and the implicit guess out of the view.
func (m *Model) decorate(e mime.Entry) Row {
	t := e.Type
	r := Row{Type: t, Display: string(e.Display), Nickname: e.Nickname, Description: m.db.Description(t)}
	if val, ok := m.view.ExplicitDefault(t); ok {
		r.Explicit = displayID(val)
		r.OwnerBadge, _ = provenance(val.Owner.Kind)
		r.OwnerPath = val.Owner.Path
		r.Customised = true
		r.Default = r.Explicit + " · " + r.OwnerBadge
	} else {
		r.Implicit = m.implicit(t)
		if r.Implicit != "" {
			r.Default = "none set · implicit: " + r.Implicit
		} else {
			r.Default = "no default set"
		}
	}
	if t == m.foundType && m.foundBy != "" {
		r.Found = m.foundBy
	}
	return r
}

// displayID prints a [Default Applications] value losslessly: a ";-list" keeps
// every id (F8), because showing only the first would hide what a consumer
// falls back to.
func displayID(v mimeapps.Value) string {
	if len(v.IDs) == 0 {
		if v.Raw == "" {
			return "(empty)"
		}
		return v.Raw
	}
	return strings.Join(v.IDs, "; ")
}

// provenance is the ONE mapping from a layer kind to how the UI speaks of it:
// the word every badge and row prints (the Types tab, the Applications tab,
// the detail pane) and the rank the caches are consulted in — the user's own
// layer beats every system one (plan §5.1 read order). Adding a LayerKind
// means adding ONE case here; the Applications row's Origin, the Types-tab
// OwnerBadge and the buildIndexes rank all read this switch, so they can
// never disagree about the same file.
func provenance(k xdg.LayerKind) (word string, rank int) {
	switch k {
	case xdg.LayerShadowRegistry:
		return "shadow", 1
	case xdg.LayerUser, xdg.LayerUserApps:
		return "user", 0
	case xdg.LayerDefaults:
		return "defaults", 1
	case xdg.LayerConfigDirs, xdg.LayerLegacy, xdg.LayerDataApps, xdg.LayerSystemApps:
		return "system", 1
	}
	return "other", 1
}

// SetQuery replaces the search text and rebuilds the list.
func (m *Model) SetQuery(q string) {
	if q == m.query {
		return
	}
	m.query = q
	m.recalc()
}

// recalc rebuilds the rows and the detail pane from the current query.
func (m *Model) recalc() {
	qr := m.resolveQuery(m.query)
	m.foundType, m.foundBy = qr.foundType, qr.foundBy
	m.disp = nil
	m.rows = m.rowsFor(qr)
	switch {
	case len(m.rows) == 0:
		m.sel = -1
		m.detail = nil
	case m.sel < 0 || m.sel >= len(m.rows):
		m.Select(0)
	default:
		m.detail = m.buildDetail(m.rows[m.sel].Type)
	}
	// The Applications tab reads the same catalog, so it is rebuilt with it:
	// after a write, after an async delivery, after a Refresh — one rule, no
	// stale list.
	m.recalcApps()
}

// restore puts the selection back on the type it was on before a rebuild.
func (m *Model) restore(k keep) {
	for i := range m.rows {
		if m.rows[i].Type == k.Type {
			m.sel = i
			m.detail = m.buildDetail(k.Type)
			if k.Pick != "" && k.Pick != "-" {
				for j := range m.detail.Candidates {
					if m.detail.Candidates[j].ID == k.Pick {
						m.pickCandidate(j)
						break
					}
				}
			}
			return
		}
	}
	if len(m.rows) > 0 {
		m.Select(0)
	}
}

// Select makes row i the selected type. Out-of-range is ignored, not fatal:
// a list click and a query change can race within one frame.
func (m *Model) Select(i int) {
	if m.bodyBlocked() {
		return
	}
	if i < 0 || i >= len(m.rows) {
		return
	}
	m.sel = i
	m.detail = m.buildDetail(m.rows[i].Type)
}

// Selected is the selected row, or nil.
func (m *Model) Selected() *Row {
	if m.sel < 0 || m.sel >= len(m.rows) {
		return nil
	}
	return &m.rows[m.sel]
}

// Rows is the visible list.
func (m *Model) Rows() []Row { return m.rows }

// Detail is the right-hand pane's content, or nil when nothing is selected.
func (m *Model) DetailData() *Detail { return m.detail }

// ------------------------------------------------------------- the detail ---

// buildDetail answers "what opens this type, and why" plus "what could".
func (m *Model) buildDetail(t mime.Type) *Detail {
	d := &Detail{
		Type:         t,
		Nickname:     m.db.Nickname(t),
		Display:      m.displayOf(t),
		Description:  m.db.Description(t),
		SelCandidate: -1,
		Footer:       m.footer(),
	}
	if t == m.foundType {
		d.Found = m.foundBy // "Detected from: extension|content", path queries only
	}
	for _, ext := range m.db.ExtensionsOf(t) {
		d.Extensions = append(d.Extensions, "."+ext)
	}
	if val, ok := m.view.ExplicitDefault(t); ok {
		d.Explicit = displayID(val)
		d.OwnerBadge, _ = provenance(val.Owner.Kind)
		d.OwnerPath = val.Owner.Path
		d.ExplicitName = m.nameOf(d.Explicit)
		d.Header = fmt.Sprintf("Explicit default: %s (%s), from %s (%s).", d.Explicit, d.ExplicitName, d.OwnerPath, d.OwnerBadge)
	} else {
		d.Implicit = m.implicit(t)
		if d.Implicit != "" {
			d.Header = fmt.Sprintf("no default set — would open with %s (implicit)", m.nameOf(d.Implicit))
		} else {
			d.Header = "no default set — nothing installed claims this type either"
		}
	}
	d.Added = m.view.Added[t]
	d.Candidates = m.candidates(t)
	// Only an EXPLICIT default may pre-select, and only when the line names
	// exactly one id. The implicit value is a consumer's guess and the two
	// oracles disagree about it (F21), so pre-ticking it would let Apply write
	// a guess — Mimic's shipped bug.
	if d.Explicit != "" && !strings.Contains(d.Explicit, ";") && !strings.Contains(d.Explicit, " ") {
		for i := range d.Candidates {
			if d.Candidates[i].ID == d.Explicit {
				d.SelCandidate = i
				d.Candidates[i].Picked = true
				break
			}
		}
	}
	return d
}

// declares reports whether one installed app says it handles this type. It is
// desktop.App.Claims plus the alias walk: both sides go through
// mime.DB.Canonical, so an entry whose MimeType= still names text/xml is
// credited with the now-canonical application/xml row, and one that names
// video/x-matroska with video/matroska (the pair shared-mime-info aliases).
// desktop.App.Claims stays the naive, database-free comparison it was —
// internal/desktop must not need the MIME database — and every ui question of
// "does this app declare this type" comes here instead.
func (m *Model) declares(a *desktop.App, t mime.Type) bool {
	want := m.canonical(t)
	for _, name := range a.Mimes {
		if m.canonical(name) == want {
			return true
		}
	}
	return false
}

// canonical is the spelling this machine's database treats as current, nil-DB
// safe (a zero-value Model in a test normalises and stops there).
func (m *Model) canonical(t mime.Type) mime.Type {
	if m.db == nil {
		return mime.Normalize(t)
	}
	return m.db.Canonical(t)
}

// candidates lists EVERY installed app (F1: 176 of 208 declare no MimeType
// at all), ordered: role hint → declares this type → everything else,
// alphabetical inside each bucket, with the apps GLib would hide kept,
// labelled, and put last (F20, D15).
func (m *Model) candidates(t mime.Type) []Candidate {
	roles := m.roleTable()
	role, hasRole := m.roleFor(t)
	out := make([]Candidate, 0, len(m.apps))
	for _, a := range m.apps {
		c := Candidate{
			ID:       a.ID,
			Name:     a.Name,
			Exec:     a.Argv0,
			Source:   a.SourcePath,
			Declares: m.declares(a, t),
		}
		if c.Name == "" {
			c.Name = a.ID
		}
		if hasRole && categoryMatches(a.Categories, roles.Category(role)) {
			c.RoleHint = true
			// The row's own name, which is what the strip calls it; the id is
			// printed too when a settings file made the two differ, so a badge can
			// always be traced back to the row that produced it.
			if name := roles.Label(role); name == string(role) {
				c.Badges = append(c.Badges, "role: "+name)
			} else {
				c.Badges = append(c.Badges, "role: "+name+" ("+string(role)+")")
			}
		}
		if c.Declares {
			c.Badges = append(c.Badges, "declares this type")
		}
		if a.Origin == xdg.LayerUserApps {
			c.Badges = append(c.Badges, "user entry")
		}
		if st := a.ExecState.String(); st != "ok" {
			c.Dead = true
			c.Badges = append(c.Badges, st)
		}
		if a.NoDisplay {
			c.Dead = true
			c.Badges = append(c.Badges, "NoDisplay")
		}
		if a.Hidden {
			c.Dead = true
			c.Badges = append(c.Badges, "Hidden")
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		bi, bj := bucket(out[i]), bucket(out[j])
		if bi != bj {
			return bi < bj
		}
		if c := strings.Compare(strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)); c != 0 {
			return c < 0
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// bucket is the candidate order: 0 role hint, 1 declares the type, 2 the
// rest, 3 the apps GLib would not launch at all.
func bucket(c Candidate) int {
	if c.Dead {
		return 3
	}
	switch {
	case c.RoleHint:
		return 0
	case c.Declares:
		return 1
	}
	return 2
}

// categoryMatches is the role's Category hint from the Common-tasks table.
func categoryMatches(cats, want string) bool {
	if want == "" || cats == "" {
		return false
	}
	for _, c := range strings.Split(cats, ";") {
		if strings.EqualFold(strings.TrimSpace(c), want) {
			return true
		}
	}
	return false
}

// implicit is "what a consumer picks with nothing set" — shown, never
// written, never pre-selected (F21, D14).
func (m *Model) implicit(t mime.Type) string {
	if id, ok := m.view.Implicit[t]; ok {
		return id
	}
	if ids := m.claims[m.canonical(t)]; len(ids) > 0 {
		return ids[0]
	}
	return ""
}

func (m *Model) nameOf(id string) string {
	if a, ok := m.byID[id]; ok && a.Name != "" {
		return a.Name
	}
	return strings.TrimSuffix(id, desktop.EntrySuffix)
}

func (m *Model) displayOf(t mime.Type) string { return string(m.displayType(t)) }

// displayType is the spelling the universe row carries: the first one we met,
// so the user recognises their own typing (F23). "" when the database has no
// row for it, which the caller reads as "print the normalised form".
func (m *Model) displayType(t mime.Type) mime.Type {
	if m.disp == nil && m.db != nil {
		m.disp = make(map[mime.Type]string)
		for _, e := range m.db.All() {
			m.disp[e.Type] = string(e.Display)
		}
	}
	if s, ok := m.disp[t]; ok {
		return mime.Type(s)
	}
	return t
}

// PickCandidate ticks candidate i. Out-of-range clears the tick, which is how
// the user says "actually, no change".
func (m *Model) PickCandidate(i int) {
	if m.bodyBlocked() {
		return
	}
	if m.detail == nil {
		return
	}
	m.pickCandidate(i)
	m.plan = nil
}

func (m *Model) pickCandidate(i int) {
	if m.detail == nil {
		return
	}
	for j := range m.detail.Candidates {
		m.detail.Candidates[j].Picked = j == i
	}
	if i >= 0 && i < len(m.detail.Candidates) {
		m.detail.SelCandidate = i
	} else {
		m.detail.SelCandidate = -1
	}
}

func (m *Model) pickedID() string {
	if m.detail == nil || m.detail.SelCandidate < 0 || m.detail.SelCandidate >= len(m.detail.Candidates) {
		return ""
	}
	return m.detail.Candidates[m.detail.SelCandidate].ID
}

// ------------------------------------------------------------------ plan ---

// SetAddAssoc is the preview dialog's "[Added Associations]" checkbox (F24).
func (m *Model) SetAddAssoc(on bool) {
	m.addAssoc = on
	m.Replan()
}

// SetAlsoShadow is the D16 checkbox: also patch the session shadow file, the
// one that beats ours for both consumers (F22).
func (m *Model) SetAlsoShadow(on bool) {
	m.alsoShadow = on
	m.Replan()
}

// Replan rebuilds the open plan after an option changed. It is the seam the
// preview dialog uses; with no plan open it does nothing.
func (m *Model) Replan() {
	if !m.planSet {
		return
	}
	switch m.planKind {
	case planSet, planRole:
		m.BuildPlan()
	case planUnset:
		m.UnsetPlan()
	case planWizard:
		m.BuildWizardPlan()
	case planEdit:
		m.BuildEditPlan()
	case planRemove:
		m.BuildRemovePlan()
	}
}

// BuildPlan makes the picked candidate the default for the selected type.
func (m *Model) BuildPlan() {
	m.plan, m.planErr = nil, nil
	if m.detail == nil {
		return
	}
	id := m.pickedID()
	if id == "" {
		m.planErr = fmt.Errorf("no application picked — click one in the list first")
		return
	}
	d, err := m.doc()
	if err != nil {
		m.planErr = err
		return
	}
	var p *mimeapps.Plan
	if m.roleActive() {
		// The strip is on: one preview for the whole bundle (§5.5).
		p, err = m.rolePlan(d, id)
	} else {
		p, err = mimeapps.PlanSetDefault(m.env, d, m.detail.Type, id, m.options())
	}
	if err != nil {
		m.planErr = err
		return
	}
	// D9: an Exec that cannot receive the argument is the silent failure.
	m.warnFieldCode(p, id)
	if m.roleActive() {
		m.patchExecWarning(p, id)
	}
	// The checkbox in the preview (PatchOffered): append the corrected local
	// copy to the same plan. Needed on the single-type path too, or the option
	// the warning names would do nothing there (review MED 5).
	if err := m.addPatchExec(p, id); err != nil {
		m.planErr = err
		m.plan = nil
		return
	}
	m.plan, m.planSet, m.planKind = p, true, m.planKindForRole()
	if p.IsNoop() {
		// "Already correct" is not a change to confirm: no dialog, no write,
		// and a status line that says so (D14, and the reason IsNoop exists).
		m.status = m.alreadySet(id)
		return
	}
	m.status = StatusLine{Kind: StatusInfo, Text: m.previewSentence(p, id)}
}

// alreadySet is the IsNoop sentence: the value is there and the file that
// already says so is named.
func (m *Model) alreadySet(id string) StatusLine {
	if m.detail == nil {
		return StatusLine{Kind: StatusInfo, Text: "Already set that way — nothing to write."}
	}
	t := m.detail.Type
	if val, ok := m.view.ExplicitDefault(t); ok && displayID(val) == id {
		return StatusLine{Kind: StatusInfo, Text: fmt.Sprintf("%s is already set to %s in %s — nothing to write.",
			t, id, val.Owner.Path)}
	}
	return StatusLine{Kind: StatusInfo, Text: fmt.Sprintf("%s is already set that way — nothing to write.", t)}
}

// UnsetPlan plans the removal of the explicit default for the selected type.
func (m *Model) UnsetPlan() {
	m.plan, m.planErr = nil, nil
	if m.detail == nil {
		return
	}
	d, err := m.doc()
	if err != nil {
		m.planErr = err
		return
	}
	p, err := mimeapps.PlanUnsetDefault(m.env, d, m.detail.Type, m.options())
	if err != nil {
		m.planErr = err
		return
	}
	m.plan, m.planSet, m.planKind = p, true, planUnset
	if p.IsNoop() {
		m.status = StatusLine{Kind: StatusInfo, Text: fmt.Sprintf("%s has no explicit default in %s to remove.", m.detail.Type, d.Path)}
		return
	}
	m.status = StatusLine{Kind: StatusInfo, Text: fmt.Sprintf("Remove the %s default from %s.", m.detail.Type, d.Path)}
}

// CancelPlan closes the preview without writing anything. The wizard, the
// editor and the removal own their dialogs and are closed by their own
// Cancel button, so cancelling the plan leaves them open.
func (m *Model) CancelPlan() {
	m.plan, m.planSet, m.planKind, m.planErr = nil, false, planNone, nil
	m.status = StatusLine{Kind: StatusInfo, Text: m.footer()}
}

// planKindForRole is the kind BuildPlan just planned as.
func (m *Model) planKindForRole() planKindT {
	if m.roleActive() {
		return planRole
	}
	return planSet
}

// Plan is the open plan, or nil.
func (m *Model) Plan() *mimeapps.Plan { return m.plan }

// Dialog is which modal is above the tabs: DialogNone, or the preview of an
// open plan. Phase 7 adds DialogWizard and one case in layout.go.
type Dialog uint8

const (
	DialogNone Dialog = iota
	// DialogPreview is the confirmation of an open plan.
	DialogPreview
	// DialogWizard is the register-an-app dialog (§5.5): the entry card with an
	// empty form and a program row.
	DialogWizard
	// DialogEdit is the structured entry editor (Q2/Q3) — the same card — and
	// the removal confirmation, which is a different one.
	DialogEdit
)

// DialogOpen reports which modal the frame should draw. The dialogs are
// exclusive: the entry card owns its own preview, so it wins over the plan.
// bodyBlocked reports whether a dialog owns the window. A dimmed control behind
// a card still has its hit area in Gio, so the guard lives in the model rather
// than in the paint code: while a dialog is open, the controls underneath must
// not change anything (review MED 6: clicking "Rebuild desktop database" or
// "Edit entry…" behind the wizard used to silently replace the pending plan).
func (m *Model) bodyBlocked() bool { return m.DialogOpen() != DialogNone }

// DialogOpen is the open dialog, DialogNone when the body owns the window.
func (m *Model) DialogOpen() Dialog {
	switch {
	case m.wizard != nil:
		return DialogWizard
	case m.editor != nil, m.remove != nil:
		return DialogEdit
	case m.plan != nil && !m.plan.IsNoop():
		return DialogPreview
	}
	return DialogNone
}

// CanAssign is the [Set default] button's enable rule: a type, a picked
// candidate, and the pick is not already the explicit value.
func (m *Model) CanAssign() bool {
	return m.detail != nil && m.pickedID() != "" && m.pickedID() != m.detail.Explicit
}

// CanUnset is the [Unset] button's enable rule: only a default some file
// really names can be removed (F21 — never offer to undo a guess).
func (m *Model) CanUnset() bool {
	return m.detail != nil && m.detail.Explicit != ""
}

// ShadowOption is the D16 checkbox's label: the session shadow that beats our
// file, or "" when there is none and the checkbox must not appear.
func (m *Model) ShadowOption() string {
	for _, s := range m.env.ShadowRegistries() {
		if s.Wins {
			return s.Path
		}
	}
	return ""
}

// AddAssocLabel is the [Added Associations] checkbox sentence. Both dialogs
// that show the option — the plan preview and the wizard's preview step —
// print THIS string, so the one sentence is written exactly once (pattern #8).
func (m *Model) AddAssocLabel() string {
	return "Also list the app in [Added Associations] (what a desktop does itself)"
}

// ShadowOptionLabel is the D16 checkbox sentence for the shadow file at path,
// in the singular when the open plan writes one [Default Applications] line
// there and in the plural when it writes several. It is the ONE spelling of
// that sentence; ShadowCaption feeds it the path and the count the open plan
// really has, and no dialog repeats the words.
func (m *Model) ShadowOptionLabel(path string, plural bool) string {
	noun := "this line"
	if plural {
		noun = "these lines"
	}
	return "Also write " + noun + " to " + path + " (it beats mimeapps.list for both consumers)"
}

// ShadowCaption is the checkbox sentence for whichever dialog is open: ""
// when no shadow wins (the checkbox must not appear at all), otherwise
// ShadowOptionLabel with the open plan's own line count.
func (m *Model) ShadowCaption() string {
	sh := m.ShadowOption()
	if sh == "" {
		return ""
	}
	return m.ShadowOptionLabel(sh, m.planShadowLines() > 1)
}

// planShadowLines is the number of [Default Applications] lines the OPEN plan
// touches — the same lines the preview prints, which is what the checkbox
// sentence counts. 0 when no plan is open.
func (m *Model) planShadowLines() int {
	if m.plan == nil {
		return 0
	}
	seen := map[string]bool{}
	for _, o := range m.plan.Ops {
		if o.Group == mimeapps.SectionDefaults {
			seen[o.Key] = true
		}
	}
	return len(seen)
}

// AddAssocOn / AlsoShadowOn report the two plan options for the dialog.
func (m *Model) AddAssocOn() bool   { return m.addAssoc }
func (m *Model) AlsoShadowOn() bool { return m.alsoShadow }

// PlanErr is why the last plan attempt failed ("" when it did not).
func (m *Model) PlanErr() error { return m.planErr }

type planKindT uint8

const (
	planNone planKindT = iota
	planSet
	planUnset
	// planRole is the Common-tasks strip: several types, one preview, one
	// write per file (PlanSetDefaults).
	planRole
	// planRebuild regenerates the user mimeinfo.cache (F19).
	planRebuild
	// planWizard, planEdit and planRemove are the Applications tab's three
	// entry operations. Each owns its own dialog, which shows its own text.
	planWizard
	planEdit
	planRemove
)

// doc loads the registry document the plan edits. Missing is deliberate: a
// first-time box has no ~/.config/mimeapps.list, and the plan must still be
// able to create it with the right mode.
func (m *Model) doc() (*mimeapps.Doc, error) {
	target := m.env.RegistryWriteTarget()
	if target == "" {
		return nil, fmt.Errorf("no XDG_CONFIG_HOME: there is no file to write")
	}
	d, err := mimeapps.Missing(target, 0)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", target, err)
	}
	return d, nil
}

func (m *Model) options() mimeapps.PlanOptions {
	return mimeapps.PlanOptions{
		AddAssoc:        m.addAssoc,
		AlsoWriteShadow: m.alsoShadow,
		Hints:           m.hints(),
	}
}

// hints is how this package tells mimeapps about the world it cannot read:
// who claims a type (for the implicit value) and which ids have an Exec we
// cannot reach (F20). Both are nil-safe when the catalog has not landed.
func (m *Model) hints() mimeapps.Hints {
	mu := m // same goroutine; no lock by contract
	return mimeapps.Hints{
		ClaimedBy: func(t mime.Type) []string {
			return mu.claims[mu.canonical(t)]
		},
		ExecProblem: func(id string) string {
			a, ok := mu.byID[id]
			if !ok || a.ExecState == desktop.ExecOK {
				return ""
			}
			why := a.ExecProblem
			if why == "" {
				why = a.ExecState.String()
			}
			target := a.Argv0
			if target == "" {
				target = id
			}
			return fmt.Sprintf("%s: %s", target, why)
		},
	}
}

// extra seeds the MIME universe with what the registry alone can see, plus the
// scheme handlers the role table bundles and the ones `extra_schemes` named
// (see roleSchemeTypes and schemesFromConfig).
func (m *Model) extra() mime.Extra {
	return extraFor(m.registryKeys(), nil, m.roleSchemeTypes(), m.ExtraSchemes())
}

// loadSnapshotNow is the event-goroutine half of Start: the state the async
// loaders may read, frozen so the goroutine never reaches into the Model.
func (m *Model) loadSnapshotNow(notify func()) loadSnapshot {
	return loadSnapshot{
		keys:        m.registryKeys(),
		roleSchemes: m.roleSchemeTypes(),
		userSchemes: m.ExtraSchemes(),
		iconTheme:   m.iconTheme(),
		notify:      notify,
	}
}

// roleSchemeTypes are the x-scheme-handler types the role table bundles.
// THE ROLE TABLE IS THE SOURCE for these rows: a bundle names
// x-scheme-handler/term, so a terminal is a thing this app can be told about,
// whether or not shared-mime-info ever heard of it (F9) — and a
// settings-defined x-scheme-handler/telegram row appears the same way. They
// seed the universe the way builtinSchemes do, so they are never the
// "not in the system database" warning's subject either.
func (m *Model) roleSchemeTypes() []mime.Type {
	var out []mime.Type
	for _, d := range m.roleTable().Rows() {
		for _, t := range d.Types {
			if strings.HasPrefix(string(t), mime.SchemePrefix) {
				out = append(out, t)
			}
		}
	}
	return out
}

func extraFor(reg, apps, roleSchemes, userSchemes []mime.Type) mime.Extra {
	return mime.Extra{
		RegistryKeys: reg,
		AppTypes:     apps,
		RoleSchemes:  roleSchemes,
		UserSchemes:  userSchemes,
	}
}

// registryKeys is every key of every layer, both sections (F23: a key that
// only exists in [Default Applications] must still be a listable row).
func (m *Model) registryKeys() []mime.Type {
	if m.view == nil {
		return nil
	}
	out := make([]mime.Type, 0, len(m.view.Default)+len(m.view.Added))
	for t := range m.view.Default {
		out = append(out, t)
	}
	for t := range m.view.Added {
		out = append(out, t)
	}
	return out
}

func appTypesOf(apps []*desktop.App) []mime.Type {
	out := make([]mime.Type, 0, 32)
	for _, a := range apps {
		out = append(out, a.Mimes...)
	}
	return out
}

// ----------------------------------------------------------------- apply ---

// Apply writes the open plan. It is called inline from the click handler: one
// small file rewrite, and the window is meant to block for it (§5.5).
//
// The status line is built from the RECEIPT, not from the plan: what the
// registry answers now, which file owns it, and every note the writer left
// (a shadow that still wins, a symlink written through, a stopped list).
func (m *Model) Apply() error {
	if m.plan == nil {
		m.status = StatusLine{Kind: StatusError, Text: "Nothing to apply: no plan is open."}
		return fmt.Errorf("no plan open")
	}
	p := m.plan
	if p.IsNoop() {
		// Zero writes means zero calls to the writer. Applying it anyway would
		// ask the receipt to verify a change the plan never contained.
		m.plan, m.planSet = nil, false
		m.status = m.alreadySet(m.pickedID())
		return nil
	}
	// applyPlan is the one write path: the registry plans and the multi-file
	// entry plans of phase 7 share the receipt, the status line and the
	// refresh, so an Apply is reported the same way wherever it was started.
	return m.applyPlan(p)
}

// statusFromReceipt is the F20/F21/F22 honesty gate: the sentence quotes the
// value the registry really holds and the file that owns it, and repeats
// every note the writer produced.
func statusFromReceipt(r mimeapps.Receipt, err error) StatusLine {
	var b strings.Builder
	switch {
	case err != nil:
		b.WriteString("Not fully applied: ")
		b.WriteString(err.Error())
	default:
		fmt.Fprintf(&b, "Done — %d file(s) written. ", r.WrittenCount())
		if r.Type != "" {
			fmt.Fprintf(&b, "%s → ", r.Type)
			if r.Explicit == "" {
				b.WriteString("no explicit default")
			} else {
				fmt.Fprintf(&b, "%s (explicit, %s)", r.Explicit, orNone(r.ExplicitOwner))
			}
		}
	}
	for _, n := range r.Notes {
		b.WriteString(" · ")
		b.WriteString(n)
	}
	kind := StatusOK
	if err != nil {
		kind = StatusError
	} else if len(r.Notes) > 0 {
		kind = StatusWarn
	}
	return StatusLine{Kind: kind, Text: b.String()}
}

func orNone(p string) string {
	if p == "" {
		return "no file"
	}
	return p
}

// Refresh re-reads the registry and rebuilds everything. Called after a write
// and by the [Refresh] button.
func (m *Model) Refresh() {
	focus := keep{Pick: "-"}
	if m.sel >= 0 && m.sel < len(m.rows) {
		focus.Type = m.rows[m.sel].Type
		focus.Pick = m.pickedID()
	}
	v, err := mimeapps.Merge(m.env, m.hints())
	if v != nil {
		m.view = v
	} else if err != nil {
		m.status = StatusLine{Kind: StatusError, Text: "Could not re-read the registry: " + err.Error()}
	}
	m.foundBy = ""
	m.recalc()
	m.restore(focus)
	m.refreshBanners()
	// Refresh is also how a desktop that changed its theme since startup gets
	// heard: zen-def runs no portal client and starts no watching timer.
	m.probeColourScheme()
}

// ------------------------------------------------------- banners, status ---

// refreshBanners is the non-fatal note area: a shadow file that wins or waits,
// a stale desktop database, a missing shared-mime-info, descriptions loading.
func (m *Model) refreshBanners() {
	var out []Banner
	for _, s := range m.env.ShadowRegistries() {
		if s.Wins {
			out = append(out, Banner{Kind: BannerWarn, Text: s.Why})
		} else {
			out = append(out, Banner{Kind: BannerNote, Text: s.Why})
		}
	}
	// Report.Missing lists every directory the loader asked for, including the
	// per-user overlay most boxes simply do not have (~/.local/share/mime) — on
	// a healthy box that is two "missing" files and a false alarm in the
	// banner. The honest test is whether ANY system source was parsed: the
	// plan's banner is "shared-mime-info not found", not "the optional user
	// database is absent".
	if len(m.report.Sources) == 0 {
		out = append(out, Banner{Kind: BannerWarn,
			Text: "shared-mime-info was not found — extension lookup is limited to the built-in list"})
	}
	for _, note := range m.report.Notes {
		out = append(out, Banner{Kind: BannerNote, Text: note})
	}
	// The catalog's notes are per-application chatter (which ids share a
	// binary, which id the user directory shadows): true information, but
	// Applications-tab material, and dozens of them on a real desktop — enough
	// to push the type list out of the window. What the user cannot learn
	// anywhere else is that entries were LOST, so that is the banner.
	if n := len(m.appRep.Skipped); n > 0 {
		out = append(out, Banner{Kind: BannerWarn,
			Text: fmt.Sprintf("%d installed .desktop entry(ies) could not be read — they are listed in the Applications tab", n)})
	}
	// F19: a hand-dropped .desktop is invisible to every consumer until the
	// user cache names it. This is the one note with an action, and the action
	// is the same code the Applications tab's button calls.
	if note := m.CacheStaleReport(); note != "" {
		out = append(out, Banner{Kind: BannerWarn, Text: note, Action: ActionRebuild})
	}
	if m.busy {
		out = append(out, Banner{Kind: BannerNote, Text: "loading installed applications and descriptions…"})
	}
	m.banner = out
}

// BannerAction runs the handler behind an action key. It dispatches on the
// ActionKind, so the banner area and the Applications button — which both
// name ActionRebuild — cannot drift apart even if the label is reworded.
// It is a method, not a widget.
func (m *Model) BannerAction(action ActionKind) error {
	switch action {
	case ActionRebuild:
		return m.BeginRebuild()
	}
	return nil
}

// Banners is the note area's content.
func (m *Model) Banners() []Banner { return m.banner }

// Status is the bottom line.
func (m *Model) Status() StatusLine { return m.status }

// Busy reports that an async load is still out.
func (m *Model) Busy() bool { return m.busy }

// Tab is the shown tab.
func (m *Model) Tab() Tab { return m.tab }

// SetTab switches tabs. Phase 7 fills in TabApps' body; the switch is here.
func (m *Model) SetTab(t Tab) {
	if m.bodyBlocked() {
		return
	}
	m.tab = t
}

// WriteTarget is the file a plan would write, shown in the footer.
func (m *Model) WriteTarget() string { return m.env.RegistryWriteTarget() }

func (m *Model) footer() string {
	t := m.WriteTarget()
	if t == "" {
		return "Writes one line to the user registry (XDG_CONFIG_HOME is not set)"
	}
	return "Writes one line to " + t
}

// previewSentence is the plain-English line of the preview dialog: what is
// about to happen, in one sentence, with the count of files afterwards.
func (m *Model) previewSentence(p *mimeapps.Plan, id string) string {
	t := m.detail.Type
	return fmt.Sprintf("Set %s as the default for %s (%s). Files written: %d.",
		m.nameOf(id), t, m.db.Nickname(t), len(p.Writes))
}

// PreviewSentence is the plain-English summary of the open plan.
func (m *Model) PreviewSentence() string {
	if m.plan == nil || m.detail == nil {
		return ""
	}
	return m.previewSentence(m.plan, m.pickedID())
}

// Icons is the icon index, nil until the scan lands.
func (m *Model) Icons() *desktop.IconIndex { return m.icons }

// IconFor resolves an entry's Icon= value to a PNG path ("" ⇒ letter badge).
func (m *Model) IconFor(id string, px int) (raw, path string) {
	a, ok := m.byID[id]
	if !ok {
		return "", ""
	}
	if m.icons == nil {
		return a.Icon, ""
	}
	return a.Icon, m.icons.Get(a.Icon, px)
}

// App returns the catalog entry for a desktop id, or nil.
func (m *Model) App(id string) *desktop.App { return m.byID[id] }

// Env exposes the resolved XDG environment (read-only).
func (m *Model) Env() xdg.Env { return m.env }

// View exposes the merged registry view (read-only).
func (m *Model) View() *mimeapps.View { return m.view }

// Apps is the installed application catalog.
func (m *Model) Apps() []*desktop.App { return m.apps }

// Sel is the index of the selected row, -1 when the list is empty.
func (m *Model) Sel() int { return m.sel }

// QueryShown is the current search text (the editor owns the caret; the
// model owns the meaning).
func (m *Model) QueryShown() string { return m.query }
