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
           -> mimeapps.View (merged registries) -> mimeapps.Plan -> mimeapps.ApplyAll -> Receipt
```

## File Tree
```
cmd/zen-def/main.go                       only main package: xdg.Load -> config.Load (the one read) -> ui.NewModel -> ui.Loop
internal/xdg/                             xdg.go layers.go theme.go modes.go   Env, layer read order, dark/light, the created-file permissions
internal/mime/                            db.go globs.go lookup.go roles.go sniff.go
internal/desktop/                         entry.go catalog.go icon.go render.go keys.go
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
internal/ui/density.go                    the two rhythms behind `ui_density` (no gioui)
internal/ui/entrydialogs.go preview.go    wizard card, plan preview card, editor, removal card
internal/ui/appearance.go icons.go keys.go scroll.go settings.go   palettes, the theme_colors
                                                       patch, icon cache, shortcuts, zoom, density
testdata/                                 root-fixture FS, golden .list/.desktop, conf + oracle fixtures
packaging/                                zen-def.desktop, zen-def.svg
check-gates.sh                            the two gates, alias-aware + the selftest that checks the checker
config.json.example                       every settings key, at its shipped default
```

## Component Roles

| File / Module | Role | LOC | Key Exports (with signatures) |
|---|---|---|---|
| cmd/zen-def/main.go | Entry point; the ONE `config.Load` of the process (the Model and the window geometry get the same values), builds Env, wires Model to the Gio loop; exits with a message, never a panic | ~107 | `main()`, `run() error` |
| internal/xdg/xdg.go | Resolves `$XDG_*`/HOME into a rooted `Env`; every path in the app comes from here | ~273 | `Load() Env`, `LoadUnder(root string) Env`, `FromEnvLookup(getenv func(string) string, home string, current []string) Env`, `(Env) Valid() bool`, `(Env) ResolvePath(p string) string` |
| internal/xdg/layers.go | The XDG layer model: registry read/write order (the `registrySteps` table is the one owner of precedence), shadow files, Applications/Mime/Icon dirs, locale ladder | ~574 | `RegistryPath(dir, desktopPart string) string`, `ShadowName(desktopPart string) string`, `ShadowGlob() string`, `(Env) RegistryLayers() []Layer`, `(Env) RegistryWriteTarget() string`, `(Env) ShadowRegistries() []Shadow`, `(Env) WinningShadow() (Shadow, bool)`, `(Env) EffectiveWriteTargets() []string`, `(Env) ApplicationsDirs() []Layer`, `(Env) IconDirsTheme(theme string) []string`, `(Env) HasIconTheme(theme string) bool`, `(Env) LocaleCandidates() []string` |
| internal/xdg/theme.go | Detects desktop dark/light from KDE/GTK/XFCE settings files, with caller-supplied extra files and an undetected fallback | ~391 | `(Env) ColourScheme() string`, `(Env) ProbeColour(o ColourOptions) ColourProbe`, `(Env) settingValues(path string, keys []string) []string`, `classify(name string) string` |
| internal/xdg/modes.go | The ONE place the permissions of files and directories zen-def creates are named; both writers ask it, and both keep the mode of a file they replace | ~38 | `UserRegistryFileMode`, `UserRegistryDirMode`, `UserSettingsFileMode`, `UserSettingsDirMode` (the four `fs.FileMode` creation modes) |
| internal/mime/db.go | The MIME universe: parses freedesktop dirs, aliases, parents, globs, descriptions; in-memory ranked search index; canonicalises old spellings | ~1335 | `Load(e xdg.Env, x Extra) (*DB, Report)` (`Extra.RoleSchemes` seeds the role bundles' schemes, `Extra.UserSchemes` seeds `extra_schemes` under its own source bit), `(DB) Canonical(t Type) Type`, `(DB) Status(t Type) Status`, `(DB) Ancestry(t Type) []Type`, `(DB) All() []Entry`, `(DB) LoadDescriptions() error`, `(DB) Search(q string, limit int) []Entry`, `(DB) Known(t Type) bool` |
| internal/mime/globs.go | glob/globs2 parsing, ranking and matching (weight, specificity — star count and literal run —, the `:cs` case flag, line order, `*` vs `/` rules) | ~347 | `parseGlob(line string, legacy bool) (globRule, bool)`, `betterGlob(a, b *globRule) bool`, `(DB) matchName(name string) (Type, By, bool)`, `(DB) matchPath(path string) (Type, By, bool)` |
| internal/mime/lookup.go | Type-from-name / from-path resolution chain (ext → globs → magic → alias) | ~95 | `(DB) FromName(name string) (Type, By, bool)`, `(DB) FromPath(path string) (Type, By, error)` |
| internal/mime/roles.go | The Common-tasks TABLE as data: twelve built-in role rows (web-browser, mail-reader, calendar, text-editor, code, video, audio, images, pdf, archives, files, terminal), canonicalised through `mime.DB.Canonical` when the UI reads them (so the bundles name `application/xml` and `video/matroska`), plus the read-only RoleTable built from them | ~491 | `DefaultRoles() []RoleDef`, `NewRoleTable(defs []RoleDef) (*RoleTable, []string)`, `DefaultRoleTable() *RoleTable`, `(RoleTable) Rows() []RoleDef`, `(RoleTable) Def(r Role) (RoleDef, bool)`, `(RoleTable) Label(r Role) string`, `(RoleTable) Types(r Role) []Type`, `(RoleTable) RoleOf(t Type) (Role, bool)`, `(RoleTable) WantsURLs(t Type) bool`, `(RoleTable) WantsAny(types []Type) bool`, `(RoleTable) Headline(types []Type) Type` |
| internal/mime/sniff.go | Content sniffing of a file head (magic bytes), errors instead of guessing | ~123 | `Sniff(path string) (Type, error)`, `sniffBytes(head []byte, total int64) Type` |
| internal/desktop/entry.go | `.desktop` parser: locale selection, escapes, string/list parsing, Exec tokenising and field-code detection | ~726 | `ReadEntry(path string) (Entry, error)`, `ReadEntryIn(e xdg.Env, path string) (Entry, error)`, `HasFieldCode(exec string, codes ...string) bool` (the ONE answer to "can this Exec take a URL"), `parseTypeList(value string) []mime.Type`, `resolveLocalized(en Entry, base string, candidates []string) string` |
| internal/desktop/keys.go | The ONE owner of the `.desktop` key vocabulary: `specKeys` carries each key's value kind (read unescaping, write escaping), its place in RenderEntry's leading block, and whether the editor has a field for it; adding a key is adding one row | ~156 | `KeyKind(name string) valueKind`, `KeySpecOf(name string) (KeySpec, bool)`, `KeyOrder() []string`, `EditedKeys() []string`, `IsEdited(key string) bool` |
| internal/desktop/catalog.go | Scans Applications dirs into `[]*App` with provenance, dead/hidden badges, binary groups | ~410 | `Catalog(e xdg.Env) ([]*App, Report)`, `(App) Claims(t mime.Type) bool`, `(App) HandlesFiles() bool`, `(App) CatalogRank() int`, `ByBinary(apps []*App) []BinaryGroup`, `classifyExecFor(exec string, e *xdg.Env) (string, bool, ExecState, string, string)` |
| internal/desktop/icon.go | One-pass icon theme index, O(1) lookup by name+size, safe while UI repainted | ~297 | `NewIconIndex(e xdg.Env) *IconIndex`, `NewIconIndexTheme(e xdg.Env, theme string) *IconIndex`, `(ix *IconIndex) Wait()`, `(ix *IconIndex) Get(name string, px int) string`, `GuessIcon(e xdg.Env, binary string) []string` |
| internal/desktop/render.go | Emits `.desktop` bytes, `mimeinfo.cache` bytes (tool-compatible) and Xfce helper files; owns the id syntax test | ~825 | `IsID(s string) bool`, `RenderEntry(e Entry) ([]byte, error)`, `BuildExec(binary, args string) string`, `SuggestIDIn(binary string, taken map[string]bool) string`, `RenderMIMECacheChange(e xdg.Env, dir string, priority []string, add map[string][]mime.Type, drop []string) ([]byte, error)`, `CacheStale(e xdg.Env, dir string) ([]mime.Type, bool)`, `XfceHelperName(category string) string`, `RenderXfceHelper(e xdg.Env, category, id, execWithParam, execPlain, icon, name string) ([]byte, error)` |
| internal/mimeapps/document.go | Lossless line-oriented editor for `mimeapps.list` (CRLF, comments, terminators, unknown groups) | ~642 | `Load(path string) (*Doc, error)`, `Missing(path string, mode fs.FileMode) (*Doc, error)`, `(Doc) Encode() []byte`, `(Doc) Hash() [32]byte`, `(Doc) Lookup(section, typ string) (Value, bool)`, `(Doc) Set/AddToList/Delete(section, typ, …)`, `(Doc) SetLoose(key, value string)` |
| internal/mimeapps/layers.go | Merges every registry layer into one read model; first hit wins; explicit vs implicit kept apart | ~196 | `Merge(e xdg.Env, h Hints) (*View, error)`, `(View) Types() []mime.Type`, `(View) ExplicitDefault(t mime.Type) (Value, bool)` |
| internal/mimeapps/plan.go | Turns an intent into file `Op`s: target selection, shadow writes (via `xdg.Env.WinningShadow`), no-op detection, human preview | ~526 | `NewPlan(e xdg.Env, h Hints, typ mime.Type, ws []Write, ops ...Op) *Plan`, `PlanSetDefault(e xdg.Env, d *Doc, t mime.Type, id string, opts PlanOptions) (*Plan, error)`, `PlanSetDefaults(...)`, `PlanUnsetDefault(e, d, t, opts)`, `PlanAddAssociation(...)`, `(Plan) IsNoop() bool`, `(Plan) Preview() string` |
| internal/mimeapps/apply.go | The only filesystem mutation in the module: atomic temp+rename+dir fsync, symlink-preserving, fingerprint-guarded | ~342 | `ApplyAll(ws []Write) (Receipt, error)`, `PatchKV(path, key, value string) (Write, error)`, `writeOne(w Write) (result, error)`, `syncDir(dir string) error` |
| internal/mimeapps/receipt.go | Applies a plan, re-merges, reports what is now true (and what a shadow still overrides) | ~168 | `Apply(p *Plan) (Receipt, error)`, `Receipt.WrittenCount() int`, `Receipt.String() string` |
| internal/config/config.go | zen-def's own settings file: search order, self-repair with notes, unknown-key warnings, atomic save; every key a patch of a named shipped-default constant | ~1019 | `Default() Config`, `(Config) WhenUndetected() string`, `(Config) DensityName() string`, `(Config) StartSize() Size`, `(Config) MinimumSize() Size`, `(Config) FingerDP() int`, `(Config) AddsAddedAssociations/AlsoWritesShadow/UnsetsDanglingOnRemove/PinsCustomisedFirst() bool`, `Load(e xdg.Env) (Config, []string, Location)`, `LoadFrom(e xdg.Env, binDir, wd string) (Config, []string, Location)`, `Save(l Location, c Config) error`, `(Config) StepZoom(dir int) bool`, `(Config) Percent() string`, `IsTheme(name string) bool`, `Role` (one `roles` patch of a `mime.RoleDef`) |
| internal/ui/model.go | The Types tab state machine: universe, query→rows, detail pane, candidate ranking, plan/apply entry points | ~1757 | `NewModel(e xdg.Env, cfg config.Config, where config.Location, notes []string) (*Model, error)` (the settings arrive as arguments — the file was read once in `main.go`), `(Model) Start(notify func())`, `(Model) Drain()`, `(Model) RowsFor(q string) []Row`, `(Model) resolveQuery(q string) queryResult`, `(Model) candidates(t mime.Type) []Candidate`, `(Model) BuildPlan()`, `(Model) UnsetPlan()`, `(Model) Apply() error`, `(Model) Refresh()`, `(Model) IconFor(id string, px int) (raw, path string)` |
| internal/ui/appmodel.go | Applications tab state + role strip + `mimeinfo.cache` staleness/rebuild + `%k`/`%u` patch offers | ~867 | `(Model) AppRows() []AppRow`, `(Model) buildAppDetail(id string) *AppDetail`, `(Model) CanEditApp() bool`, `(Model) BeginRebuild() error`, `(Model) Roles() []RoleEntry`, `(Model) ChooseRole(r mime.Role)`, `(Model) WantsURLs() bool`, `(Model) addPatchExec(p *mimeapps.Plan, id string) error` |
| internal/ui/entryops.go | The three entry use-cases: wizard (register binary — its steps are the `wizardSteps` table), structured editor, removal — each builds a plan, writes nothing until Confirm | ~1659 | `(Model) BeginWizard()`, `(Model) WizardSetBinary(p string)`, `(Model) WizardSetIcon(value string)`, `(Model) WizardPickIconGuess(i int)`, `(Model) WizardNoIcon(on bool)`, `iconModeFor(value string) string`, `(Model) BuildWizardPlan()`, `(Model) WizardApply() error`, `(Model) BeginEdit(id string) error`, `(Model) BuildEditPlan()`, `(Model) BeginRemove(id string) error`, `(Model) BuildRemovePlan()`, `(Model) applyPlan(p *mimeapps.Plan) error` |
| internal/ui/entrydialogs.go | Gio cards for wizard (4 steps incl. byte preview), editor, removal | ~806 | `newWizardDialog() *wizardDialog`, `(wizardDialog) Layout(gtx, th, m *Model, icons *iconCache) layout.Dimensions`, `(wizardDialog) step1Widgets/step2/step3/step4(...) []layout.Widget`, `(editorDialog) Layout(gtx, th, m) layout.Dimensions`, `syncField(gtx, th, ed, shown, value, hint, onInput) layout.Dimensions` |
| internal/ui/layout.go | Frame owner: theme and density propagation, header, banners, tab switch, dialog overlay, status bar | ~390 | `New(win *app.Window, th *material.Theme, m *Model) *UI`, `(UI) Loop() error`, `(UI) Layout(gtx) layout.Dimensions`, `(UI) syncTheme()`, `(UI) propagate(p pal, d density)`, `(UI) style() (pal, density)`, `zoomedMetric(m unit.Metric, k float64) unit.Metric` |
| internal/ui/types.go | Types tab widgets: role strip (flowed rows), search bar, list, detail pane, button bar | ~738 | `(typesTab) Layout(gtx, th, m *Model, icons *iconCache) layout.Dimensions`, `(typesTab) roleStrip(gtx, th, m *Model) layout.Dimensions`, `(typesTab) roleChip(gtx, th, r RoleEntry, active bool)`, `measureWidths(gtx, ws []layout.Widget) []int`, `(typesTab) candidate(...)` |
| internal/ui/apps.go | Applications tab widgets: filter bar, list rows with badges, detail column with Edit/Remove/Reveal | ~327 | `(appsTab) Layout(gtx, th, m *Model, icons *iconCache) layout.Dimensions`, `(appsTab) bar(...)`, `(appsTab) detailCol(...)` |
| internal/ui/preview.go | The plan-preview card: sentence, per-file diff, warnings, "N files" confirm button | ~258 | `(preview) Layout(gtx, th, m *Model) layout.Dimensions`, `warningRow(gtx, th, p pal, w mimeapps.Warning) layout.Dimensions` |
| internal/ui/pathbrowser.go | The path chooser (F17) as a reusable modal: its whole state is a `Browser` on the Model, and the field a pick belongs to is one row of `browseTargets`, so any dialog can open it over itself | ~604 | `BrowseEntry`, `Browser{Field,Dir,Hist,Problem}`, `(Model) BrowseOpen(field string) bool`, `(Model) BrowseChoose(path string)`, `(Model) BrowseEntries() []BrowseEntry`, `(Model) BrowseIsOpen/BrowseField/BrowseProblem/BrowseUp/BrowseHome/BrowseBack()`, `browseTargets`, `pathBrowser.Layout(...)`, `smallButton(...)` |
| internal/ui/settings.go | Glue between the settings the process read once (in `main.go`) and the Model: `applySettings` turns the loaded `config.Config` into Model state (there is no second load and no `loadSettings` here), the colour probe call, the config→`mime.RoleTable` merge, notes for main to print | ~496 | `(Model) applySettings(cfg config.Config, notes []string, where config.Location)`, `(Model) SettingsNotes() []string`, `(Model) StepZoom(dir int) bool`, `(Model) ResetZoom() bool`, `(Model) ThemeName() string`, `(Model) Dark() bool`, `(Model) palette() pal`, `(Model) Density() density`, `(Model) probeColourScheme()`, `(Model) buildRoles()`, `(Model) roleTable() *mime.RoleTable`, `rolesFromConfig(cfg config.Config) []mime.RoleDef`, `schemesFromConfig(cfg config.Config, notes []string) ([]mime.Type, []string)`, `(Model) saveSettings() string`, `(Model) SettingsPath() string` |
| internal/ui/flow.go | The row-packing rule of the Common-tasks panel, gioui-free so it is testable without a window (`flowRows` is the only answer to "which chips share a line") | ~49 | `flowRows(widths []int, maxWidth int) [][]int` |
| internal/ui/density.go | The two rhythms behind `ui_density` as data: one named value per number a widget actually reads, and the rule that density owns the rhythm while zoom owns the size | ~168 | `densityFor(name string) density`, `defaultDensity() density`, `compactDensity() density` (unexported struct `density`, handed out by `Model.Density()`) |
| internal/ui/appearance.go | Named palettes (light/dark), the `theme_colors` patch table, and colour helpers; the single place a colour is defined | ~439 | `palNamed(name string) pal`, `(pal) faded(t float32) color.NRGBA`, `(pal) surface() color.NRGBA`, `parseColourPatch(in map[string]string, notes []string) (colourPatch, []string)`, `mix(a, b color.NRGBA, t float32) color.NRGBA` |
| internal/ui/icons.go | PNG decode cache with TTL, letter-colour fallback badges | ~277 | `newIconCache() *iconCache`, `(iconCache) image(path string) (paint.ImageOp, bool)`, `(iconCache) icon(gtx, th, m, id string, px int)`, `colorFor(id string) color.NRGBA`, `letterFor(id string) string` |
| internal/ui/keys.go | Window shortcuts (zoom, tab switch, quit) checked once per frame | ~55 | `handleShortcuts(gtx layout.Context, m *Model)` |
| internal/ui/scroll.go | Wheel boost shared by every list, driven by the configured scroll speed | ~90 | `(scroller) scroll(gtx, list, n int, speed float64, do func(layout.Context) layout.Dimensions) layout.Dimensions`, `scrollBoost(before, after layout.Position, n int, speed float64) (float32, bool)` |

*`internal/*/doc.go` are package comments only (no exports); `internal/mime/perf_norace_test.go` / `perf_race_test.go` hold one build-tagged constant each for the timing tests.*

## Cross-References
| File | Called by / calls | Why it's central |
|---|---|---|
| internal/ui/model.go | called by `cmd/zen-def/main.go` and every other file of `internal/ui`; calls `mime.Load`, `mimeapps.Merge`, and (through its async loaders) `desktop.Catalog` | Every tab, dialog and write goes through `Model` |
| internal/mime/db.go | called by `desktop/catalog.go`, `desktop/entry.go`, `desktop/render.go`, `mimeapps/{document,layers,plan,receipt}.go`, most `ui` files; calls `xdg.MimeDirs` | The type universe, the alias/`Canonical` table and the search index the whole UI lists from |
| internal/xdg/layers.go | called by `mime/db.go`, `mimeapps/layers.go`, `mimeapps/plan.go`, `desktop/catalog.go`, `ui/model.go` | Decides read order (`registrySteps`), write target and shadow files (`ShadowName`/`ShadowGlob`/`WinningShadow`) — the correctness root |
| internal/mimeapps/plan.go | called by `ui/model.go`, `ui/appmodel.go`, `ui/entryops.go`; calls `xdg.WinningShadow`/`xdg.ShadowGlob` and the `Doc` editor | All mutations funnel into `Plan` before anything touches disk |
| internal/mimeapps/document.go | called by `mimeapps/layers.go`, `mimeapps/plan.go`, `ui/model.go`, `ui/appmodel.go` | Byte-exact registry representation shared by read, plan and write |
| internal/desktop/entry.go | called by `desktop/catalog.go`, `desktop/render.go`, `ui/entryops.go`; asks `keys.go` (`kindOf`) what each key's value kind is | Parse↔render identity for `.desktop` files underpins the round-trip guarantee |
| internal/desktop/keys.go | called by `desktop/entry.go`, `desktop/render.go`, `ui/entryops.go` (`EditedKeys`, `IsEdited`) | The one `.desktop` key vocabulary: kind, render order, edited fields all read the same `specKeys` row |

## Data Flow
```
READ   $XDG_DATA_DIRS + $XDG_DATA_HOME  -> mime.DB (types, globs, aliases, parents)
       ApplicationsDirs                  -> desktop.Catalog ([]*App), IconIndex
       RegistryLayers (user > shadow > system)  -> mimeapps.Doc x N -> Merge -> View
                                                  (first hit wins; explicit != implicit)
PLAN   Model intent -> mimeapps.Plan{[]Write{path, bytes, mode, baseHash, delete}} -> Preview() text
WRITE  ApplyAll: temp file -> fsync -> rename -> syncDir -> Receipt
RE-READ View.Merge after write -> Receipt notes ("still shadowed by X", "nothing set")
CONFIG cmd/zen-def/main.go reads config.json ONCE -> Model.applySettings (zoom, theme,
       behaviour defaults, role table, density, colour patch); a settings change is
       written back by config.Save to the same file
ASYNC  Model.Start(notify) freezes a loadSnapshot (registry keys, role schemes,
       extra schemes, icon theme, the repaint callback) -> loaders post Msg ->
       Drain folds them into the next frame
```

## Key Architectural Patterns
1. **Two enforced gates, one alias-aware checker**: `make no-exec-gate` and `make single-writer-gate` both run `./check-gates.sh`, which resolves per-file import aliases (`ots "os"` is os), strips line comments before matching, covers more verbs than the old literal grep (`CreateTemp`, `MkdirTemp`, `RenameFile`, `StartProcess`, `syscall.Exec`/`ForkExec`/`Kill`), and exempts only `internal/mimeapps/apply.go` and `internal/config/config.go`. `make gates` also runs `gate-selftest`, which builds a throwaway tree and asserts the checker catches the shapes the old grep let through; `make race` runs the whole suite under the race detector. Tests are the only place a subprocess (`xdg-mime`, `gio`, `update-desktop-database`) is allowed.
2. **Plan → Preview → Apply → Receipt**: a `mimeapps.Plan` holds `Write{Path, Bytes, Mode, BaseHash, Delete}` values; `Preview()` renders the sentence and diff; `ApplyAll` is the sole mutator; `Receipt.verify` re-merges the registries so the status line reports what the *desktop* now sees, not what was intended.
3. **Byte-preserving line model**: `mimeapps.Doc` keeps one `line` struct per physical line (indent, comment, terminator, CRLF, trailing-newline presence); `Encode()` of an untouched file is byte-identical, and a no-op plan produces zero `Write`s — no second INI writer exists.
4. **Stale-write guard**: each `Write` carries the `Doc.Hash()` of the bytes it was planned from; `writeOne` re-reads and refuses if an external editor changed the file mid-session.
5. **Rooted Env for total testing**: `xdg.Env.ResolvePath` prefixes every path with `Root` (`ZENDEF_ROOT=testdata/root-fixture`), so tests and `make demo-rooted` exercise the real code against a fake filesystem; nothing re-reads `os.Getenv` directly.
6. **Explicit vs implicit kept apart (F21)**: `View.ExplicitDefault` never returns a guessed value; implicit/guessed defaults are shown as a separate badge and are never pre-selected or written.
7. **Layer-kind provenance**: `xdg.LayerKind` (user / system / distro / defaults / shadow) flows through `desktop.App`, `mimeapps.Owner` and `ui.Row`; the `provenance` switch in `internal/ui/model.go` is the ONE mapping from a kind to the badge word and the cache rank (`CatalogRank` is the Applications-tab sibling of the same rule), so every badge, sort and enable-rule states which file a fact came from and can never disagree with another.
8. **Model owns conditions, widgets own paint**: enable/visibility decisions are methods (`CanAssign`, `CanUnset`, `CanEditApp`, `PatchOffered`, `ShadowOption`); `layout.go`/`types.go`/`apps.go` contain no business rules. Async work is a `Start`/`post`/`Drain` dance folded into the frame that polls events, and the loaders touch only a frozen `loadSnapshot`, never Model fields: the repaint callback rides *in the snapshot* because the event goroutine owns `Model.notify` and a second `Start` may replace it while a loader is mid-flight (`go test -race` is clean and must stay so).
9. **A role is one row of data**: `mime.RoleDef` carries the label, the type bundle, the category hint, the wizard's `Categories=`, the guess fragments, the `%u` answer and the Xfce key for one Common task, and the `Model`'s `*mime.RoleTable` — the built-in rows patched by `config.json`'s `roles` list — is the only thing any of those questions is asked of. Adding a bundle therefore touches no Go switch, label map or order list, and a role defined in the settings file is indistinguishable from a shipped one.
10. **Settings are stored, not interpreted**: `Config.Roles` keeps what the file said (`types` replaces, other omitted fields inherit; `urls` is a pointer so "false" is not "absent"), and `Save` writes that back, so a zoom keypress can never expand the user's three lines into the derived twelve rows.
11. **A fact has one owner, and config.json patches it**: every recurring question is answered in exactly one table, predicate or path helper — `specKeys` in `internal/desktop/keys.go` (the whole `.desktop` key vocabulary: kind, render order, edited fields), `mime.RoleDef`/`RoleTable` (a Common task is one data row, headline and `%u` answer included), `registrySteps` in `internal/xdg/layers.go` (registry precedence is the table's row order), `internal/xdg/modes.go` (the permissions a created file gets), `desktop.IsID`/`HasFieldCode`, `xdg.ShadowName`/`ShadowGlob`, `ui.provenance`, `ui.wizardSteps`, `ui.browseTargets` (which field a path chooser feeds is one row: its caption, the dialog that must be open, where it starts, and who receives the pick), `ui.iconModeFor` (an absolute path is an icon file, anything else a theme name), `ui.loaders`, `ui.flowRows`, `ui.densityFor`. `config.json` never forks a code path: each key patches the *shipped default* the owner answers with when the pointer is nil, so the default stays a named constant and the behaviour stays one decision in one file.

## Read Triggers
| If you need to... | Open these files |
|---|---|
| Change which file a default gets written to (user vs shadow vs `$XDG_CONFIG_DIRS`) | internal/xdg/layers.go (`registrySteps`, `RegistryWriteTarget`, `EffectiveWriteTargets`, `ShadowRegistries`, `WinningShadow`), internal/mimeapps/plan.go (`addWrite`, `addShadowWrite`, `warnShadow`) |
| Change how the type list is searched/filtered/ordered | internal/mime/db.go (`Search`, `rank`, `buildIndex`), internal/ui/model.go (`resolveQuery`, `rowsFor`, `provenance`, `decorate`) |
| Add or edit a role bundle (web-browser, audio, archives, …) — in the shipped table or in the settings file | internal/mime/roles.go (`RoleDef`, `DefaultRoles`, `NewRoleTable`, `Headline`), config.json (`roles`), internal/config/config.go (`Role`), internal/ui/settings.go (`rolesFromConfig`, `buildRoles`), internal/ui/appmodel.go (`rolesList`, `roleCoverage`, `rolePlan`, `ChooseRole`), internal/ui/types.go (`roleStrip`, `flowRows`) |
| Change the "register an application" wizard steps | internal/ui/entryops.go (`wizardSteps`, `BeginWizard`, `WizardSetBinary`, `wizardTypes`, `BuildWizardPlan`, `wizardEntry`), internal/ui/entrydialogs.go (`step1Widgets`…`step4`) |
| Give another field a Browse… button, or change where the chooser opens or what a pick means | internal/ui/pathbrowser.go (`browseTargets`, `browseTargetOf`, `Browser`, `pathBrowser.Layout`), internal/ui/entryops.go (`WizardSetIcon`, `WizardPickIconGuess`, `guessedIcon`), internal/ui/layout.go (`fileChooser`, the second overlay) |
| Add a `.desktop` key the editor understands, or fix a key lost on write | internal/desktop/keys.go (`specKeys`, `KeyKind`, `KeyOrder`, `EditedKeys`), internal/desktop/entry.go (`readEntry`, `splitKey`, `resolveLocalized`), internal/desktop/render.go (`RenderEntry`, `checkRepresentable`), internal/ui/entryops.go (`BuildEditPlan`, `cloneKeys`) |
| Change what a plan checkbox defaults to (`add_added_associations`, `also_write_shadow`, `unset_dangling_on_remove`, `pin_customised_first`) | internal/config/config.go (the four `*bool` keys and their `…Default` constants), internal/ui/settings.go (`applySettings`, `PinsCustomised`, `UnsetDanglingDefault`), internal/ui/model.go (`addAssoc`, `alsoShadow`, `rowsFor`), internal/ui/entryops.go (`BeginRemove`) |
| Point the dark-mode probe at another file, or answer for a desktop that answers nothing | internal/xdg/theme.go (`ProbeColour`, `ColourOptions`, `gtkSettingsFiles`, `settingValues`), internal/ui/settings.go (`probeColourScheme`), internal/config/config.go (`ThemeFiles`, `ThemeWhenUndetected`) |
| Change atomicity, symlink/mode handling or what the receipt says | internal/mimeapps/apply.go (`writeOne`, `createTemp`, `writeTarget`, `fingerprintText`), internal/mimeapps/receipt.go (`Apply`, `verify`), internal/xdg/modes.go (the creation modes) |
| Fix registry precedence / first-hit-wins merge | internal/mimeapps/layers.go (`Merge`, `absorb`, `union`), internal/xdg/layers.go (`registrySteps`, `RegistryLayers`) |
| Change the registry write target (which file "make this the default" lands in) | internal/xdg/layers.go (`RegistryWriteTarget`, `registrySteps`), internal/mimeapps/plan.go (`addWrite`, `addShadowWrite`) |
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
| internal/config | zen-def settings file; depends on xdg (nothing else — it does not decide what a MIME type is) |
| internal/ui | Gio app; depends on all of the above |

## Build & Run
| Command | Purpose |
|---|---|
| `make build` | `go build ./...` (syntax/type gate) |
| `make bin` | Build the GUI binary to `bin/zen-def` |
| `make test` / `make short` | Full suite / suite that skips system-oracle tests |
| `make race` | `go test -race ./...` — the async loads and the repaint callback under the race detector (timing tests relax under it) |
| `make gates` | no-exec + single-writer invariant checks + `gate-selftest`, all via `./check-gates.sh` |
| `make interop` | Oracle comparison vs `xdg-mime`, `gio`, `update-desktop-database` |
| `make demo-rooted` | Run the real app over `testdata/root-fixture` (`ZENDEF_ROOT`) |
| `make demo-scratch` | Run with a disposable `$HOME` against the real `/usr/share` |
| `./run.sh` (`FIXTURE=1 ./run.sh`) | zen-run watcher: rebuild + restart the window on `.go` saves — a tracked **symlink** to `../zen-run/zen-run.sh`, outside this repo, so a fresh clone has a dangling link (the Makefile's `RUN_SH_NOTE` says the same) |
