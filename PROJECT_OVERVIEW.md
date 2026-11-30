<!-- codegraph-file-count: 73, last-commit: df60210f17fd10ab8bb7321e7496a850186d0bd6 -->

# zen-def v1 — Go 1.24 + Gio (gioui.org v0.10.1)

## Purpose
`zen-def` is a Linux GUI editor for the desktop's **Default Applications** (XDG MIME type → `.desktop` id associations). It reads the real XDG registries, shared-mime-info database and `.desktop` catalog, shows *what opens this type and why*, then lets the user set/unset defaults, add an association, register a binary as a new `.desktop` entry, edit or remove a user entry — always through a previewed plan and a post-write receipt. Its primary output is byte-precise edits to `~/.config/mimeapps.list` (or the correct XDG layer) and to user `.desktop` files. Stack: a single Go binary (`cmd/zen-def`), a Gio immediate-mode GUI, and hand-written XDG/desktop-entry/MIME parsers — no `dbus`, no `xdg-utils`, no subprocess at runtime.

## Architecture
```
Gio window (app.Window) -> ui.UI.Loop/Layout -> ui.Model (all state + use-cases)
  ui.Model -> xdg.Env (layers, rooting, theme)        [read-only]
           -> mime.DB (shared-mime-info + globs)     [read-only]
           -> desktop.Catalog / IconIndex / Render    [read + render bytes]
           -> mimeapps.View (merged registries) -> mimeapps.Plan -> apply.ApplyAll -> Receipt
```

## File Tree
```
cmd/zen-def/main.go                       only main package: xdg.Load -> mime.Load -> ui.NewModel -> ui.Loop
internal/xdg/                             xdg.go layers.go theme.go        Env, layer read order, dark/light
internal/mime/                            db.go globs.go lookup.go roles.go sniff.go
internal/desktop/                         entry.go catalog.go icon.go render.go
internal/mimeapps/document.go             byte-preserving mimeapps.list editor (the only INI writer)
internal/mimeapps/layers.go               registry merge across XDG layers -> View
internal/mimeapps/plan.go                 Op -> Write set, shadow handling, Preview() text
internal/mimeapps/apply.go                the one filesystem mutator (atomic temp+rename+fsync)
internal/mimeapps/receipt.go              re-merge after write: what actually took effect
internal/config/config.go                 zen-def's own settings file (2nd, separate writer)
internal/ui/model.go                      Model: rows, detail, plan/apply, banners, status
internal/ui/appmodel.go + entryops.go     Applications tab, wizard/editor/removal use-cases
internal/ui/layout.go types.go apps.go    Gio frame, Tabs tab, Apps tab
internal/ui/flow.go                       the Common-tasks panel's row packing (no gioui)
internal/ui/entrydialogs.go preview.go    wizard card, plan preview card, editor, removal card
internal/ui/appearance.go icons.go keys.go scroll.go settings.go   palettes, the theme_colors
                                                       patch, icon cache, shortcuts, zoom, density
testdata/                                 root-fixture FS, golden .list/.desktop, conf + oracle fixtures
packaging/                                zen-def.desktop, zen-def.svg
```

## Component Roles

| File / Module | Role | LOC | Key Exports (with signatures) |
|---|---|---|---|
| cmd/zen-def/main.go | Entry point; builds Env, loads DB + registry, wires Model to the Gio loop; exits with a message, never a panic | ~94 | `main()`, `run() error` |
| internal/xdg/xdg.go | Resolves `$XDG_*`/HOME into a rooted `Env`; every path in the app comes from here | ~275 | `Load() Env`, `LoadUnder(root string) Env`, `FromEnvLookup(getenv func(string) string, home string, current []string) Env`, `(Env) Valid() bool`, `(Env) ResolvePath(p string) string` |
| internal/xdg/layers.go | The XDG layer model: registry read/write order, shadow files, Applications/Mime/Icon dirs, locale ladder | ~475 | `RegistryPath(dir, desktopPart string) string`, `(Env) RegistryLayers() []Layer`, `(Env) RegistryWriteTarget() string`, `(Env) ShadowRegistries() []Shadow`, `(Env) EffectiveWriteTargets() []string`, `(Env) ApplicationsDirs() []Layer`, `(Env) IconDirsTheme(theme string) []string`, `(Env) HasIconTheme(theme string) bool`, `(Env) LocaleCandidates() []string` |
| internal/xdg/theme.go | Detects desktop dark/light from KDE/GTK/XFCE settings files | ~254 | `(Env) ColourScheme() string`, `(Env) ProbeColour(o ColourOptions) ColourProbe`, `(Env) settingValues(path string, keys []string) []string`, `classify(name string) string` |
| internal/mime/db.go | The MIME universe: parses freedesktop dirs, aliases, parents, globs, descriptions; in-memory ranked search index | ~1281 | `Load(e xdg.Env, x Extra) (*DB, Report)` (`Extra.UserSchemes` seeds `extra_schemes` under its own source bit), `LoadStd(e xdg.Env) (*DB, Report)`, `(DB) Status(t Type) Status`, `(DB) Ancestry(t Type) []Type`, `(DB) All() []Entry`, `(DB) LoadDescriptions() error`, `(DB) Search(q string, limit int) []Entry`, `(DB) Known(t Type) bool` |
| internal/mime/globs.go | glob/globs2 parsing, ranking and matching (weight, mtime, case, `*` vs `/` rules) | ~347 | `parseGlob(line string, legacy bool) (globRule, bool)`, `betterGlob(a, b *globRule) bool`, `(DB) matchName(name string) (Type, By, bool)`, `(DB) matchPath(path string) (Type, By, bool)` |
| internal/mime/lookup.go | Type-from-name / from-path resolution chain (ext → globs → magic → alias) | ~95 | `(DB) FromName(name string) (Type, By, bool)`, `(DB) FromPath(path string) (Type, By, error)` |
| internal/mime/roles.go | The Common-tasks TABLE as data: twelve built-in role rows (web-browser, mail-reader, calendar, text-editor, code, video, audio, images, pdf, archives, files, terminal) and the read-only RoleTable built from them, which the whole UI asks its role questions of | ~405 | `DefaultRoles() []RoleDef`, `NewRoleTable(defs []RoleDef) (*RoleTable, []string)`, `DefaultRoleTable() *RoleTable`, `(RoleTable) Rows() []RoleDef`, `(RoleTable) Def(r Role) (RoleDef, bool)`, `(RoleTable) Label(r Role) string`, `(RoleTable) Types(r Role) []Type`, `(RoleTable) RoleOf(t Type) (Role, bool)`, `(RoleTable) WantsURLs(t Type) bool` |
| internal/mime/sniff.go | Content sniffing of a file head (magic bytes), errors instead of guessing | ~123 | `Sniff(path string) (Type, error)`, `sniffBytes(head []byte, total int64) Type` |
| internal/desktop/entry.go | `.desktop` parser: locale selection, escapes, string/list parsing, Exec tokenising and field-code detection | ~709 | `ReadEntry(path string) (Entry, error)`, `ReadEntryIn(e xdg.Env, path string) (Entry, error)`, `parseTypeList(value string) []mime.Type`, `resolveLocalized(en Entry, base string, candidates []string) string`, `hasFieldCode(exec string, codes ...string) bool` |
| internal/desktop/catalog.go | Scans Applications dirs into `[]*App` with provenance, dead/hidden badges, binary groups | ~410 | `Catalog(e xdg.Env) ([]*App, Report)`, `(App) Claims(t mime.Type) bool`, `(App) HandlesFiles() bool`, `(App) CatalogRank() int`, `ByBinary(apps []*App) []BinaryGroup`, `classifyExecFor(exec string, e *xdg.Env) (string, bool, ExecState, string, string)` |
| internal/desktop/icon.go | One-pass icon theme index, O(1) lookup by name+size, safe while UI repainted | ~277 | `NewIconIndex(e xdg.Env) *IconIndex`, `NewIconIndexTheme(e xdg.Env, theme string) *IconIndex`, `(ix *IconIndex) Wait()`, `(ix *IconIndex) Get(name string, px int) string`, `GuessIcon(e xdg.Env, binary string) []string` |
| internal/desktop/render.go | Emits `.desktop` bytes, `mimeinfo.cache` bytes (tool-compatible) and Xfce helper files | ~739 | `RenderEntry(e Entry) ([]byte, error)`, `BuildExec(binary, args string) string`, `SuggestIDIn(binary string, taken map[string]bool) string`, `RenderMIMECacheChange(e xdg.Env, dir string, priority []string, add map[string][]mime.Type, drop []string) ([]byte, error)`, `CacheStale(e xdg.Env, dir string) ([]mime.Type, bool)`, `RenderXfceHelper(e xdg.Env, category, id, execWithParam, execPlain, icon, name string) ([]byte, error)` |
| internal/mimeapps/document.go | Lossless line-oriented editor for `mimeapps.list` (CRLF, comments, terminators, unknown groups) | ~638 | `Load(path string) (*Doc, error)`, `Missing(path string, mode fs.FileMode) (*Doc, error)`, `(Doc) Encode() []byte`, `(Doc) Hash() [32]byte`, `(Doc) Lookup(section, typ string) (Value, bool)`, `(Doc) Set/AddToList/Delete(section, typ, …)`, `(Doc) SetLoose(key, value string)` |
| internal/mimeapps/layers.go | Merges every registry layer into one read model; first hit wins; explicit vs implicit kept apart | ~204 | `Merge(e xdg.Env, h Hints) (*View, error)`, `(View) Types() []mime.Type`, `(View) ExplicitDefault(t mime.Type) (Value, bool)` |
| internal/mimeapps/plan.go | Turns an intent into file `Op`s: target selection, shadow writes, no-op detection, human preview | ~558 | `NewPlan(e xdg.Env, h Hints, typ mime.Type, ws []Write, ops ...Op) *Plan`, `PlanSetDefault(e xdg.Env, d *Doc, t mime.Type, id string, opts PlanOptions) (*Plan, error)`, `PlanSetDefaults(...)`, `PlanUnsetDefault(e, d, t, opts)`, `PlanAddAssociation(...)`, `(Plan) IsNoop() bool`, `(Plan) Preview() string` |
| internal/mimeapps/apply.go | The only filesystem mutation in the module: atomic temp+rename+dir fsync, symlink-preserving, fingerprint-guarded | ~344 | `ApplyAll(ws []Write) (Receipt, error)`, `PatchKV(path, key, value string) (Write, error)`, `writeOne(w Write) (result, error)`, `syncDir(dir string) error` |
| internal/mimeapps/receipt.go | Applies a plan, re-merges, reports what is now true (and what a shadow still overrides) | ~175 | `Apply(p *Plan) (Receipt, error)`, `Receipt.WrittenCount() int`, `Receipt.String() string`, `ShadowTargets(e xdg.Env) []xdg.Shadow` |
| internal/config/config.go | zen-def's own settings (zoom, scroll speed, theme, role patches): search order, self-repair, atomic save | ~445 | `Default() Config`, `(Config) WhenUndetected() string`, `(Config) DensityName() string`, `(Config) StartSize() Size`, `(Config) FingerDP() int`, `Load(e xdg.Env) (Config, []string, Location)`, `LoadFrom(e xdg.Env, binDir, wd string) (Config, []string, Location)`, `Save(l Location, c Config) error`, `(Config) StepZoom(dir int) bool`, `(Config) Percent() string`, `IsTheme(name string) bool`, `Role` (one `roles` patch of a `mime.RoleDef`) |
| internal/ui/model.go | The Types tab state machine: universe, query→rows, detail pane, candidate ranking, plan/apply entry points | ~1553 | `NewModel(e xdg.Env) (*Model, error)`, `(Model) Start(notify func())`, `(Model) Drain()`, `(Model) RowsFor(q string) []Row`, `(Model) resolveQuery(q string) queryResult`, `(Model) candidates(t mime.Type) []Candidate`, `(Model) BuildPlan()`, `(Model) UnsetPlan()`, `(Model) Apply() error`, `(Model) Refresh()`, `(Model) IconFor(id string, px int) (raw, path string)` |
| internal/ui/appmodel.go | Applications tab state + role strip + `mimeinfo.cache` staleness/rebuild + `%k`/`%u` patch offers | ~800 | `(Model) AppRows() []AppRow`, `(Model) buildAppDetail(id string) *AppDetail`, `(Model) CanEditApp() bool`, `(Model) BeginRebuild() error`, `(Model) Roles() []RoleEntry`, `(Model) ChooseRole(r mime.Role)`, `(Model) WantsURLs() bool`, `(Model) addPatchExec(p *mimeapps.Plan, id string) error` |
| internal/ui/entryops.go | The three entry use-cases: wizard (register binary), structured editor, removal — each builds a plan, writes nothing until Confirm | ~1516 | `(Model) BeginWizard()`, `(Model) WizardSetBinary(p string)`, `(Model) BuildWizardPlan()`, `(Model) WizardApply() error`, `(Model) BeginEdit(id string) error`, `(Model) BuildEditPlan()`, `(Model) BeginRemove(id string) error`, `(Model) BuildRemovePlan()`, `(Model) applyPlan(p *mimeapps.Plan) error` |
| internal/ui/entrydialogs.go | Gio cards for wizard (4 steps incl. byte preview), editor, removal | ~832 | `newWizardDialog() *wizardDialog`, `(wizardDialog) Layout(gtx, th, m *Model, icons *iconCache) layout.Dimensions`, `(wizardDialog) step1Widgets/step2/step3/step4(...) []layout.Widget`, `(editorDialog) Layout(gtx, th, m) layout.Dimensions`, `syncField(gtx, th, ed, shown, value, hint, onInput) layout.Dimensions` |
| internal/ui/layout.go | Frame owner: theme and density propagation, header, banners, tab switch, dialog overlay, status bar | ~380 | `New(win *app.Window, th *material.Theme, m *Model) *UI`, `(UI) Loop() error`, `(UI) Layout(gtx) layout.Dimensions`, `(UI) syncTheme()`, `(UI) propagate(p pal, d density)`, `(UI) style() (pal, density)`, `zoomedMetric(m unit.Metric, k float64) unit.Metric` |
| internal/ui/types.go | Types tab widgets: role strip (flowed rows), search bar, list, detail pane, button bar | ~726 | `(typesTab) Layout(gtx, th, m *Model, icons *iconCache) layout.Dimensions`, `(typesTab) roleStrip(gtx, th, m *Model) layout.Dimensions`, `(typesTab) roleChip(gtx, th, r RoleEntry, active bool)`, `measureWidths(gtx, ws []layout.Widget) []int`, `(typesTab) candidate(...)` |
| internal/ui/apps.go | Applications tab widgets: filter bar, list rows with badges, detail column with Edit/Remove/Reveal | ~326 | `(appsTab) Layout(gtx, th, m *Model, icons *iconCache) layout.Dimensions`, `(appsTab) bar(...)`, `(appsTab) detailCol(...)` |
| internal/ui/preview.go | The plan-preview card: sentence, per-file diff, warnings, "N files" confirm button | ~258 | `(preview) Layout(gtx, th, m *Model) layout.Dimensions`, `warningRow(gtx, th, p pal, w mimeapps.Warning) layout.Dimensions` |
| internal/ui/pathbrowser.go | In-wizard file browser over the rooted Env (up/home/back, sizes) | ~390 | `(Model) BrowseOpen()`, `(Model) BrowseEntries() []BrowseEntry`, `(Model) BrowseChoose(path string)`, `(Model) rooted(p string) string`, `pathBrowser.Layout(...)` |
| internal/ui/settings.go | Glue between config.Config, the desktop colour scheme and the UI: zoom/scroll/theme, the config→`mime.RoleTable` merge, notes on repair | ~340 | `(Model) StepZoom(dir int) bool`, `(Model) ResetZoom() bool`, `(Model) ThemeName() string`, `(Model) Dark() bool`, `(Model) palette() pal`, `(Model) Density() density`, `(Model) buildRoles()`, `(Model) roleTable() *mime.RoleTable`, `rolesFromConfig(cfg config.Config) []mime.RoleDef`, `(Model) saveSettings() string`, `(Model) SettingsPath() string` |
| internal/ui/flow.go | The row-packing rule of the Common-tasks panel, gioui-free so it is testable without a window | ~49 | `flowRows(widths []int, maxWidth int) [][]int` |
| internal/ui/appearance.go | Named palettes (light/dark), the `theme_colors` patch table, and colour helpers; the single place a colour is defined | ~252 | `palNamed(name string) pal`, `(pal) faded(t float32) color.NRGBA`, `(pal) surface() color.NRGBA`, `mix(a, b color.NRGBA, t float32) color.NRGBA` |
| internal/ui/icons.go | PNG decode cache with TTL, letter-colour fallback badges | ~263 | `newIconCache() *iconCache`, `(iconCache) image(path string) (paint.ImageOp, bool)`, `(iconCache) icon(gtx, th, m, id string, px int)`, `colorFor(id string) color.NRGBA`, `letterFor(id string) string` |
| internal/ui/keys.go | Window shortcuts (zoom, tab switch, quit) checked once per frame | ~55 | `handleShortcuts(gtx layout.Context, m *Model)` |
| internal/ui/scroll.go | Wheel boost shared by every list, driven by the configured scroll speed | ~90 | `(scroller) scroll(gtx, list, n int, speed float64, do func(layout.Context) layout.Dimensions) layout.Dimensions`, `scrollBoost(before, after layout.Position, n int, speed float64) (float32, bool)` |

*`internal/*/doc.go` are package comments only (no exports); `internal/mime/perf_norace.go` / `perf_race.go` hold one build-tagged constant each.*

## Cross-References
| File | Called by / calls | Why it's central |
|---|---|---|
| internal/ui/model.go | called by `cmd/zen-def/main.go`, `ui/layout.go`, `ui/appmodel.go`, `ui/entryops.go`; calls `mime.DB`, `mimeapps.Merge/Plan/Apply`, `desktop.Catalog` | Every tab, dialog and write goes through `Model` — 16 referencing files |
| internal/mime/db.go | called by `main.go`, `config.go`, `desktop/catalog.go`, `desktop/entry.go`, `mimeapps/receipt.go`, all UI files; calls `xdg.RegistryLayers/MimeDirs` | The type universe and search index the whole UI lists from (1289 refs, top hotspot) |
| internal/xdg/layers.go | called by `mime/db.go`, `mimeapps/layers.go`, `mimeapps/plan.go`, `desktop/catalog.go`, `ui/model.go` | Decides read order, write target and shadow files — the correctness root |
| internal/mimeapps/plan.go | called by `ui/model.go`, `ui/appmodel.go`, `ui/entryops.go`, `desktop/render.go`, `mimeapps/layers.go` | All mutations funnel into `Plan` before anything touches disk |
| internal/mimeapps/document.go | called by `main.go`, `mimeapps/layers.go`, `mimeapps/plan.go`, `mimeapps/apply.go`, `desktop/entry.go` | Byte-exact registry representation shared by read, plan and write |
| internal/desktop/entry.go | called by `desktop/catalog.go`, `desktop/render.go`, `mime/entry parsing`, `ui/entryops.go` | Parse↔render identity for `.desktop` files underpins the round-trip guarantee |

## Data Flow
```
READ   $XDG_DATA_DIRS + $XDG_DATA_HOME  -> mime.DB (types, globs, aliases, parents)
       ApplicationsDirs                  -> desktop.Catalog ([]*App), IconIndex
       RegistryLayers (user > shadow > system)  -> mimeapps.Doc x N -> Merge -> View
                                                  (first hit wins; explicit != implicit)
PLAN   Model intent -> mimeapps.Plan{[]Write{path, before, after, hash, mode}} -> Preview() text
WRITE  ApplyAll: temp file -> fsync -> rename -> syncDir -> Receipt
RE-READ View.Merge after write -> Receipt notes ("still shadowed by X", "nothing set")
CONFIG Model <-> config.Config (~/.config/zen-def | ./config.json | portable marker)
```

## Key Architectural Patterns
1. **Two enforced gates**: `make no-exec-gate` fails if runtime code mentions `os/exec`; `make single-writer-gate` fails on any `os.Create|OpenFile|WriteFile|Rename|Remove|Mkdir|Chmod` outside `internal/mimeapps/apply.go` and `internal/config/config.go`. Tests are the only place a subprocess (`xdg-mime`, `gio`, `update-desktop-database`) is allowed.
2. **Plan → Preview → Apply → Receipt**: a `mimeapps.Plan` holds `Write{path, before, after *Doc, wantHash}` values; `Preview()` renders the sentence and diff; `ApplyAll` is the sole mutator; `Receipt.verify` re-merges the registries so the status line reports what the *desktop* now sees, not what was intended.
3. **Byte-preserving line model**: `mimeapps.Doc` keeps one `line` struct per physical line (indent, comment, terminator, CRLF, trailing-newline presence); `Encode()` of an untouched file is byte-identical, and a no-op plan produces zero `Write`s — no second INI writer exists.
4. **Stale-write guard**: each `Write` carries the `Doc.Hash()` of the bytes it was planned from; `writeOne` re-reads and refuses if an external editor changed the file mid-session.
5. **Rooted Env for total testing**: `xdg.Env.ResolvePath` prefixes every path with `Root` (`ZENDEF_ROOT=testdata/root-fixture`), so tests and `make demo-rooted` exercise the real code against a fake filesystem; nothing re-reads `os.Getenv` directly.
6. **Explicit vs implicit kept apart (F21)**: `View.ExplicitDefault` never returns a guessed value; implicit/guessed defaults are shown as a separate badge and are never pre-selected or written.
7. **Layer-kind provenance**: `xdg.LayerKind` (user / system / distro / defaults / shadow) flows through `desktop.App`, `mimeapps.Owner` and `ui.Row` so every badge, sort rank (`originRank`, `CatalogRank`) and enable-rule states which file a fact came from.
8. **Model owns conditions, widgets own paint**: enable/visibility decisions are methods (`CanAssign`, `CanUnset`, `CanEditApp`, `PatchOffered`, `ShadowOption`); `layout.go`/`types.go`/`apps.go` contain no business rules, and async work arrives via `Model.Start`/`post`/`Drain` folded into the frame that polls events.
9. **A role is one row of data**: `mime.RoleDef` carries the label, the type bundle, the category hint, the wizard's `Categories=`, the guess fragments, the `%u` answer and the Xfce key for one Common task, and the `Model`'s `*mime.RoleTable` — the built-in rows patched by `config.json`'s `roles` list — is the only thing any of those questions is asked of. Adding a bundle therefore touches no Go switch, label map or order list, and a role defined in the settings file is indistinguishable from a shipped one.
10. **Settings are stored, not interpreted**: `Config.Roles` keeps what the file said (`types` replaces, other omitted fields inherit; `urls` is a pointer so "false" is not "absent"), and `Save` writes that back, so a zoom keypress can never expand the user's three lines into the derived twelve rows.

## Read Triggers
| If you need to... | Open these files |
|---|---|
| Change which file a default gets written to (user vs shadow vs `$XDG_CONFIG_DIRS`) | internal/xdg/layers.go (`RegistryWriteTarget`, `EffectiveWriteTargets`, `ShadowRegistries`), internal/mimeapps/plan.go (`addWrite`, `addShadowWrite`, `warnShadow`) |
| Change how the type list is searched/filtered/ordered | internal/mime/db.go (`Search`, `rank`, `buildIndex`), internal/ui/model.go (`resolveQuery`, `rowsFor`, `originRank`, `decorate`) |
| Add or edit a role bundle (web-browser, audio, archives, …) | config.json (`roles`), internal/config/config.go (`Role`), internal/mime/roles.go (`RoleDef`, `DefaultRoles`, `NewRoleTable`), internal/ui/settings.go (`rolesFromConfig`, `buildRoles`), internal/ui/appmodel.go (`rolesList`, `roleCoverage`, `rolePlan`, `ChooseRole`), internal/ui/types.go (`roleStrip`, `flowRows`) |
| Change the "register an application" wizard steps | internal/ui/entryops.go (`BeginWizard`, `WizardSetBinary`, `wizardTypes`, `BuildWizardPlan`, `wizardEntry`), internal/ui/entrydialogs.go (`step1Widgets`…`step4`) |
| Add a field to the `.desktop` editor or fix a key lost on write | internal/desktop/entry.go (`readEntry`, `splitKey`, `resolveLocalized`), internal/desktop/render.go (`RenderEntry`, `checkRepresentable`), internal/ui/entryops.go (`BuildEditPlan`, `cloneKeys`) |
| Change atomicity, symlink/mode handling or what the receipt says | internal/mimeapps/apply.go (`writeOne`, `createTemp`, `writeTarget`, `fingerprintText`), internal/mimeapps/receipt.go (`Apply`, `verify`) |
| Fix registry precedence / first-hit-wins merge | internal/mimeapps/layers.go (`Merge`, `absorb`, `union`), internal/xdg/layers.go (`RegistryLayers`) |
| Add a setting (zoom/scroll/theme/roles/density/schemes/window), a palette, a palette patch, or fix dark-mode detection for one desktop | internal/config/config.go (`Config`, `Role`, `Size`, `sanitise`, `Save`), internal/ui/appearance.go (`pal`, `palNamed`, `palColours`, `parseHexColour`), internal/ui/density.go (`densityFor`), internal/ui/settings.go (`applySettings`, `probeColourScheme`, `schemesFromConfig`, `ThemeName`, `Dark`), internal/xdg/theme.go (`ProbeColour`, `ColourOptions`, `settingValues`) |
| Debug icon lookup or the letter-badge fallback | internal/desktop/icon.go (`NewIconIndex`, `scan`, `Get`, `GuessIcon`), internal/ui/icons.go (`iconCache.image`, `icon`, `letterFor`) |
| Reproduce behaviour without touching the real registry | Makefile (`demo-rooted`, `demo-scratch`), internal/xdg/xdg.go (`LoadUnder`, `FromEnvLookup`), testdata/root-fixture |

## Dependencies

### GUI toolkit (only external dependency of the runtime)
| Package / Module | Role | Version |
|---|---|---|
| gioui.org | Immediate-mode window, material theme, widget/event loop | v0.10.1 |
| gioui.org/shader | Gio shader dependency (indirect) | v1.0.8 |
| github.com/go-text/typesetting | Text shaping for material widgets (indirect) | v0.3.4 |

### Supporting (indirect)
| Package / Module | Role | Version |
|---|---|---|
| golang.org/x/image | Image formats (PNG decode for icons) | v0.26.0 |
| golang.org/x/exp/shiny | Gio input/window helpers | 2025-04-08 |
| golang.org/x/net, /sys, /text | Transport / syscall / Unicode underpinnings | v0.48.0, v0.39.0, v0.32.0 |

### Internal layering (no external XDG/MIME libraries anywhere)
| Package | Role |
|---|---|
| internal/xdg | Environment + layer resolution; depends on nothing internal |
| internal/mime | MIME database; depends on xdg |
| internal/desktop | `.desktop` parse/catalog/render/icon index; depends on xdg, mime |
| internal/mimeapps | Registry document, merge, plan, writer, receipt; depends on xdg, mime |
| internal/config | zen-def settings file; depends on xdg, mime |
| internal/ui | Gio app; depends on all of the above |

## Build & Run
| Command | Purpose |
|---|---|
| `make build` | `go build ./...` (syntax/type gate) |
| `make bin` | Build the GUI binary to `bin/zen-def` |
| `make test` / `make short` | Full suite / suite that skips system-oracle tests |
| `make gates` | no-exec + single-writer invariant checks |
| `make interop` | Oracle comparison vs `xdg-mime`, `gio`, `update-desktop-database` |
| `make demo-rooted` | Run the real app over `testdata/root-fixture` (`ZENDEF_ROOT`) |
| `make demo-scratch` | Run with a disposable `$HOME` against the real `/usr/share` |
| `./run.sh` (`FIXTURE=1 ./run.sh`) | zen-run watcher: rebuild + restart the window on `.go` saves |
