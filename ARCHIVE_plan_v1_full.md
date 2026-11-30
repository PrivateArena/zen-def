# ARCHITECTURE PLAN — `zen-def`: a universal Default Applications editor for Linux

**Module:** `zen-def` · **Language:** Go 1.24+ (toolchain here: go1.27.0) · **GUI:** Gio (`gioui.org v0.10.3`)
**Project root:** `/media/jang/home/Deve/zen-def` (currently empty — greenfield, no existing code to conform to)
**Deliverable of this document:** a blueprint executable by an agent with no memory of this session.

> **Historical.** This is the archived v1 plan; the shipped code supersedes it in
> detail (see `ARCHITECTURE_PLAN_zen-def-default-applications.md` and, above
> both, the code and `PROJECT_OVERVIEW.md`). One claim below was simply wrong
> as measured: the `<?xml` sniff branch answers `application/xml` — `text/xml`
> is only its alias — and is stated correctly with the rest of the ladder.

---

## 1. Summary

We build a standalone app that edits the XDG MIME association registry (`~/.config/mimeapps.list` and its
layered siblings) so that any desktop environment — Xfce, Cinnamon, Plasma, plain Openbox — gets the
"Default Applications" editor that Xfce's `xfce4-mime-settings` never provided: search by extension
(`conf`, `py`, `JPG`), by human description ("Plain text"), or by *an actual file on disk*; see the full
layer chain and exactly which file a value is coming from; pick **any** installed application, not merely
the handful that happen to declare `MimeType=`.

The reason Xfce's helper feels crippled is measurable on this machine: **only 32 of 208** desktop files in
`/usr/share/applications` carry a `MimeType=` key, so an association-list-driven picker is nearly empty. We
therefore treat the registry as a *document to edit* (type ⇒ app, any app), not as a *derived view of
`MimeType=`*.

Two artifacts from one module: a CLI (`zend`) that is the provably-correct core and headless escape hatch,
and the Gio GUI (`zen-def`) layered on the identical facade. We never shell out to `xdg-mime`/`gio` for
functionality; they are used **only** as third-party oracles in interop tests, because they must agree with
the bytes we write.

**The reference user story** (reproduced from the request): user right-clicks `foo.conf` → picks kate →
afterwards `xdg-mime query default text/plain` prints `org.kde.kate.desktop`. Note the trap in §2.3:
`.conf` has **no glob in the shared MIME database**; the type comes from *content sniffing*, so a naive
globs-only implementation cannot serve this flow at all.

---

## 2. Ground truth (verified on this host — not assumed)

### 2.1 Toolchain / build feasibility
| Fact | Evidence |
|---|---|
| `go1.27.0 linux/amd64`, `GOMODCACHE=/media/jang/home/PortableApp/go/profile/pkg/mod` | `go env` |
| Gio latest released = `v0.10.3`, its `go.mod` requires `go 1.24.0` → compatible | `curl proxy.golang.org/gioui.org/@latest` |
| Gio C deps present: `egl`, `x11`, `wayland-client` pkg-configs + `/usr/bin/gcc` | `pkg-config --exists` |
| Session is X11 (`DISPLAY=:0.0`, no `WAYLAND_DISPLAY`), `XDG_CURRENT_DESKTOP=XFCE` | `env` |

### 2.2 The registry file
```
$ stat -c '%a %s %n' ~/.config/mimeapps.list      → 600 218 /home/jang/.config/mimeapps.list
```
```
[Added Associations]                                   ← section order as written by GLib/Thunar
text/plain=org.kde.kwrite.desktop;org.kde.kate.desktop;
text/x-shellscript=org.kde.kwrite.desktop;
                                                       ← blank line between sections (line 4) must survive re-encode
[Default Applications]
text/x-shellscript=org.kde.kwrite.desktop
text/plain=org.kde.kate.desktop
```
Format rules we must honour: `Added Associations` values are `;`-separated lists **terminated by `;`**;
`Default Applications` values as written here have **no trailing `;`**; file mode `0600`.

### 2.3 The `.conf` trap (drives a whole component)
```
$ grep conf /usr/share/mime/globs2          → only *.pac, *.confext.raw  (no "*.conf" anywhere in the DB)
$ xdg-mime query filetype /tmp/probe.conf   → text/plain      (content-sniffed, NOT extension-matched)
$ printf '\xff\xfe\x00b\x00' > bin.conf     → application/octet-stream
$ : > empty.conf                             → application/x-zerosize
$ printf '#!/bin/sh\n' > sheb.conf          → text/x-shellscript   ← NOT text/plain
```
Conclusion: type resolution needs a documented, testable **fallback ladder** (`internal/mime`), and the UI
must *show which rule produced the type* and let the user override it. Hard-coding `text/plain` in a test
would bake in a lie.

### 2.4 MIME DB layout (shared-mime-info 2.5.1 = `/usr/share/mime/version`)
| File | Format | Used for |
|---|---|---|
| `globs2` (1526 lines) | `weight:type:pattern[:cs]` — **5 four-field lines** (`:cs` case-sensitive flag), 2 comment lines, 1519 three-field | extension/name → type |
| `globs` (legacy) | `type:pattern` | fallback when `globs2` absent |
| `types` (1106) | one type per line | the type universe (what the list shows) |
| `aliases` (353) | `alias<SPACE>canonical` | canonicalisation |
| `subclasses` (606) | `child<SPACE>parent` — **may list several parents per child** (`text/x-csrc` has 2 lines) | inheritance walk |
| `generic-icons` (512) | `type:icon` | type icons |
| `icons` (83 B) | `type:icon-name` override | type icons |
| `magic` (44 KB), `mime.cache` (201 KB) | content rules / GLib's compiled DB | sniffing, and skew detection |
| `packages/freedesktop.org.xml` (3.17 MB) | XML | **only** `<comment>` descriptions → lazy |

Non-`*.<ext>` globs exist and must match: `*.so.[0-9]*` (`globs2:*`), `*,v`, `*~`, `meson.build`,
`sconscript.*`, `credits`. Tie-break rule observed empirically via `gio info`: with equal weight, **the
earliest line in `globs2` wins** (`a.3ds` → `application/x-nintendo-3ds-rom`, from line 1156, not
`image/x-3ds` from 1157).

### 2.5 Desktop entries
* `/usr/share/applications`: 208 `.desktop`; **85** visible (non-`NoDisplay`); **123** `NoDisplay=true`.
* `MimeType=` present in only **32**. `Exec=` has **no field codes at all in 166/208** files (e.g. `Alacritty.desktop:Exec=alacritty`), `%u`×15 `%U`×14 `%F`×9 `%f`×2.
* Real quoting hazard: `/usr/share/applications/cartes-geo-handler.desktop` — `Exec=… --fallback "https://cartes.app" %u`; `/bin/sh -c "…"` in `arch-update-tray.desktop` (also `NoDisplay=true`).
* 4 files have no `Exec=`; `Icon=` is a bare theme name in **223/223** files.
* `org.kde.kate.desktop` is mode **0755** (irrelevant to us, but proves modes vary).
* Localised-key explosion: kate has 248 lines, 234 of them bracketed (`Name[am]`, `GenericName[zh_CN]`, …).
* `mimeinfo.cache` (`[MIME Cache]`) is the *installed* registration table and the fallback source of "registered applications".
* Directory also contains non-`.desktop` files (`mimeinfo.cache`, `intent.cache`) → must glob, not blanket-read.

### 2.6 Precedence / oracle quirks (from the red-team pass, all reproduced)
1. `$XDG_CONFIG_HOME/xfce-mimeapps.list` **shadows** `$XDG_CONFIG_HOME/mimeapps.list` for both `gio` and `xdg-mime` (this box: `XDG_CURRENT_DESKTOP=XFCE`, `XDG_MENU_PREFIX=xfce-`). Today only `mimeapps.list` exists.
2. `Unset` written as `!` does **not** clear the effective default when a lower layer has a value — both oracles then report the inherited app.
3. `[Deleted]` group is honoured by GLib and ignored by `xdg-mime`: the two oracles *disagree*.
4. `Default Applications` values **can be `;`-lists** (`a.desktop;b.desktop;`) — first *existing* id wins. A single-value model silently truncates real files.
5. `Hidden=true` user-shadow: `gio` still reports the id, `xdg-mime` skips it. "Valid id" is not a well-defined predicate; we must pick GLib semantics and *report* the divergence.
6. `gio mime <path>` returns "No default applications" on this box even when the type has a default → **oracles are `gio info <path>` (type) and `gio mime <type>` / `xdg-mime query default <type>` (default).** Never `gio mime <path>`.
7. `xdg-mime query filetype` is not an independent oracle: `/usr/bin/xdg-mime` shells out to `gio info` when `gio` exists.
8. `/etc/xdg/mimeapps.list` **does not exist** here; `defaults.list` and legacy `$XDG_DATA_HOME/applications/mimeapps.list` **are** read by both oracles.

---

## 3. System boundaries

```mermaid
flowchart TB
  subgraph FS["Host filesystem (read-mostly)"]
    M1["/usr/share/mime/{globs2,types,aliases,subclasses,generic-icons,icons,version}"]
    M2["/usr/share/mime/packages/*.xml (3.17 MB) — lazy"]
    D1["/usr/share/applications/*.desktop + mimeinfo.cache"]
    D2["~/.local/share/applications/*.desktop"]
    R1["~/.config/[&lt;desktop&gt;-]mimeapps.list"]
    R2["legacy + $XDG_CONFIG_DIRS + $XDG_DATA_DIRS/applications/{[*-]mimeapps.list,defaults.list}"]
    I1["/usr/share/icons/&lt;theme&gt;/… (70k SVG, 5.8k PNG)"]
  end

  subgraph CORE["Pure Go, CGO_ENABLED=0, no process spawn (§D-9)"]
    KF["internal/keyfile — line-preserving key-file editor"]
    XDG["internal/xdg — env + layer ordering"]
    MIME["internal/mime — globs/aliases/subclasses/sniff"]
    DESK["internal/desktop — .desktop catalog, Exec spec, l10n"]
    REG["internal/registry — merged view, plan/apply, watch, undo"]
    ICON["internal/icon — theme inheritance resolver"]
    COREAPI["internal/core — the ONLY façade (xdg.Env + DB + Catalog + Registry)"]
  end

  CLI["cmd/zend (headless CLI, no cgo)"]
  UI["cmd/zen-def + internal/ui (Gio, cgo)"]

  M1 & M2 --> MIME
  D1 & D2 --> DESK
  I1 --> ICON
  R1 & R2 --> REG
  KF --> REG & DESK
  XDG --> MIME & DESK & REG & ICON
  MIME & DESK & REG --> COREAPI
  COREAPI --> CLI
  COREAPI --> UI
  ICON --> UI
```

**Boundary rules**
* `internal/core` is the only package allowed to be imported by both binaries. `internal/ui` is the **only** package importing `gioui.org`; `cmd/zend` must build under `CGO_ENABLED=0` (CI gate, §6 step 10).
* No package may `os/exec` for functionality. `xdg-mime`/`gio` appear only in `test/interop` and in `zend diagnose`'s *advisory* comparison output (behind `--compare-with-oracle`, off by default).
* Every scan problem becomes a typed `Issue` surfaced in `zend diagnose` and the GUI "Diagnostics" panel; nothing is swallowed (§7 F-14).

---

## 4. Data flow & state

### 4.1 Registry layer order (highest precedence first) — `internal/xdg/layers.go`
This ordering is the single most correctness-critical table in the project; getting it wrong means "we wrote
the file and nothing changed". It is derived from `/usr/bin/xdg-mime:1121-1206` + GLib `gappinfoglib.c`
behaviour, verified point by point in §2.6.

| # | Path template | Read | Written | Notes |
|---|---|---|---|---|
| 1 | `$XDG_CONFIG_HOME/<lc(DesktopName)>-mimeapps.list` | ✔ | only with `--into=desktop` | `XDG_CURRENT_DESKTOP=XFCE` → `xfce-mimeapps.list`. Shadows #2 for **both** oracles. |
| 2 | `$XDG_CONFIG_HOME/mimeapps.list` | ✔ | **default target** | the file in the user story |
| 3 | `$XDG_CONFIG_DIRS/<menuPrefix>mimeapps.list`, `$XDG_CONFIG_DIRS/mimeapps.list` | ✔ | ✘ | `XDG_CONFIG_DIRS=/etc/xdg`, `XDG_MENU_PREFIX=xfce-` (absent files are normal) |
| 4 | `$XDG_DATA_HOME/applications/mimeapps.list` | ✔ | only with `--into=legacy` | deprecated location, still read by both oracles |
| 5 | for d in `$XDG_DATA_DIRS`: `d/applications/mimeapps.list` | ✔ | ✘ | system layers |
| 6 | for d in `$XDG_DATA_DIRS`: `d/applications/<menuPrefix>defaults.list`, `d/applications/defaults.list` | ✔ | ✘ | `XDG_MENU_PREFIX=xfce-` ⇒ `xfce-defaults.list` outranks `defaults.list` |
| 7 | for d in `$XDG_DATA_DIRS`: `d/applications/mimeinfo.cache` | ✔ | ✘ (generated) | never a *default*; only "registered apps" + last-resort fallback |

`Unset` = delete the key from **all writable layers we own** (#1,#2,#4), then re-resolve; emit `!` **only**
if a lower layer still yields a value, and report `EffectiveAfter` so the UI can say "now inherited X from
/path" instead of lying about "cleared".

### 4.2 Reference flow — "set default for `foo.conf`"
```mermaid
sequenceDiagram
  autonumber
  actor U as User
  participant UI as internal/ui (Gio loop)
  participant F as core.Facade
  participant M as mime.DB
  participant G as registry.Service
  participant K as keyfile.Doc
  participant FS as ~/.config/mimeapps.list
  participant W as registry.Watcher

  U->>UI: pick foo.conf in File view
  UI->>F: ResolveFile(path)
  F->>M: FromName("foo.conf")
  M-->>F: (none, false)  ← no *.conf glob (§2.3)
  F->>M: SniffFile(path)
  M-->>F: text/plain, ResolvedByMagicText
  F->>G: ViewOf(text/plain)
  G-->>F: Detail{Default=kate@#2, Candidates, Sources[7]}
  UI-->>U: "text/plain (by content) — current default: Kate"
  U->>UI: select Mousepad → Apply
  UI->>F: SetDefault(text/plain, org.xfce.mousepad.desktop)
  F->>G: Plan(m)
  G->>K: Load(target) → Hash=H0
  G-->>UI: Plan{Ops, Diff}
  UI->>G: Apply(Plan)
  G->>FS: re-read, sha256 == H0 ?  (else ErrStale → re-plan once)
  G->>FS: O_CREAT|O_EXCL temp in same dir, write, fsync, chmod 600
  G->>FS: rename → fsync dir
  G->>G: record UndoRecord{Before gzip, BeforeHash, AfterHash}
  G-->>W: notify self-hash (suppresses our own event)
  W-->>UI: (no event; hash unchanged)
  UI->>F: ViewOf again → Receipt.Effective
```

### 4.3 State management

**Core state is a value snapshot behind one atomic pointer.** `Facade` holds `atomic.Pointer[snapshot]`
where `snapshot{mime *mime.DB, apps *desktop.Catalog, reg *registry.View, issues []Issue, builtAt}`. Reloads
build a *new* snapshot and `Store` it; readers `Load` it once per call. No mutex on the hot path, no torn
reads (red-team M15a).

```mermaid
stateDiagram-v2
  [*] --> Loading: New(ctx) fast pass (globs+types+desktop+registry)
  Loading --> Ready: snapshot stored
  Loading --> Degraded: ErrNoMimeDB (only mime.cache)
  Degraded --> Ready: user installs shared-mime-info
  Ready --> Ready: XML comments arrive → MsgCommentsReady → repaint
  Ready --> Planning: intent(Set/Unset)
  Planning --> Ready: user cancels
  Planning --> Applying: Apply(plan)
  Applying --> Ready: Receipt ok
  Applying --> Conflict: ErrStale (external edit) 
  Conflict --> Planning: auto re-plan once, same target
  Conflict --> Ready: semantics changed → dialog [Reload|Overwrite|Merge]
  Ready --> Ready: Watcher hash-change → reload snapshot (no repaint storm)
```

**UI concurrency contract ( Gio, red-team M15 ):**
* one `chan intent` (cap 1, `select{default: drop}` so double-clicks can't queue two plans);
* one `chan Msg` (cap 32) drained on every `frameEvent`; every send is guarded by `ctx.Done()`;
* `context.CancelFunc` is invoked on `app.SystemEvent{Type: Destroyed}` — a send after window close can never block forever;
* `Apply` re-plans transparently **once** on `ErrStale` when the recomputed plan is byte-identical in intent; otherwise it surfaces the Conflict dialog. A second `ErrStale` is always an error, never an infinite loop.

---

## 5. Implementation blueprint (one entry per file)

Pseudocode only: signatures, fields, contracts. Bodies are `// TODO` and, where the logic is the interesting
part, described as numbered rules. Each item names its build step (§6) and its "done when".

### 5.1 `go.mod` — create — step 0
```
module zen-def
go 1.24
require gioui.org v0.10.3        // + gioui.org/{app,widget,widget/material,layout,op,paint,text,unit,f32,svg? NO}
require github.com/srwiley/oksvg v0.0.0-...   // SVG rasterisation (§5.12); gioui.org has NO svg package
require github.com/srwiley/rasterx v0.4.x
```
**Done when** `go build ./...` and `CGO_ENABLED=0 go build ./internal/...` both succeed; `go list -m all` shows no package importing `gioui.org` from `internal/{keyfile,xdg,mime,desktop,registry,icon,core}` (asserted by `Makefile: cgo-free-gate` using `go list -deps`).

### 5.2 `Makefile` — create — step 0
Targets: `build` (`bin/zen-def`, `bin/zend`), `test` (`go test ./...`), `vet`, `race`, `cgo-free-gate`
(`CGO_ENABLED=0 go test ./internal/...` + import-graph assert), `interop` (`test/interop/run.sh`),
`golden-update`. Variables `SCRATCH:=$(shell mktemp -d)`; every interop target runs under `env -i` with a
scratch `HOME` so `~/.config/mimeapps.list` is never touched.

### 5.3 `internal/keyfile/keyfile.go` — create — step 1
The line-preserving editor shared by registry and desktop parsing. Types are `Doc/Group/Pair` (NOT
`File/Section/Value`, which collide with `os` and registry vocabulary).
```go
type PairKind uint8
const (PairKey PairKind = iota; PairComment; PairBlank; PairGroup)

type Pair struct {
    Kind   PairKind
    Key    string   // raw key, pre-locale-strip
    Base   string   // key without "[…]" locale suffix
    Locale string   // "" | "th" | "zh_CN" | "en_US.UTF-8"
    Value  string   // decoded per key-file escaping
    Raw    string   // EXACT source line, including trailing CR
    Line   int      // 1-based
    Err    string   // non-empty ⇒ malformed; kept, never dropped
}

type Group struct { Name string; Pairs []Pair }        // Name "" = preamble before first [group]
type KeySet  uint8
const (KeysMIMEApps KeySet = iota; KeysDesktopEntry; KeysLoose)

type Options struct {
    Keys           KeySet   // KeysMIMEApps: key = any non-empty, no '=' ; KeysDesktopEntry: [A-Za-z0-9-] + optional [locale]
    IgnoreLocalized bool    // fast path for LoadCatalog: skip every "Key[xx]=…" line
    PreserveCRLF    bool    // default: remember per-line, see Encode
}

type Doc struct {
    Path     string
    Groups   []*Group
    Mode     fs.FileMode
    ModTime  time.Time
    Hash     [sha256.Size]byte   // of the exact source bytes
    Problems []string            // malformed lines with Line numbers
    dirty    bool
}

func Load(path string, o Options) (*Doc, error)
func Parse(r io.Reader, o Options) (*Doc, error)
func (d *Doc) Get(group, key string) (Pair, bool)              // exact key match, Locale=="" first
func (d *Doc) GetLocalized(group, key, locale string) (Pair, bool)
func (d *Doc) List(group, key string) ([]string, bool)         // split ';', drop empties, trailing ';' ok
func (d *Doc) Set(group, key, value string)                    // new group appended at EOF; new pair appended at group end
func (d *Doc) SetList(group, key string, items []string, terminate bool)  // terminate=true ⇒ trailing ";" (Added Associations)
func (d *Doc) Delete(group, key string) bool                   // removes the line entirely (not emptied)
func (d *Doc) GroupsNamed() []string
func (d *Doc) Encode() []byte                                  // MUST be identity when !dirty
func ValidDesktopID(s string) error                            // ^[A-Za-z0-9._-]+\.desktop$
```
Escaping algorithm (rules, not code): unescape `\s \t \n \r \\` per Desktop Entry spec; support `\` line
continuation in *desktop* mode only; comments start at `#` at column 0 (GLib also accepts it mid-line — we
keep the raw line, so it never matters); a line with no `=` inside a group is recorded as `Pair{Err:…}` and
re-emitted verbatim.

**Done when** `TestEncodeIdentity` passes over `testdata/mimeapps-real.list` (the 218-byte capture) **and all
208** files in `/usr/share/applications` (skipped-with-message if absent), asserting
`bytes.Equal(Load(p).Encode(), originalBytes)`; `TestParseFixtures` covers the fixtures in §5.14.

### 5.4 `internal/xdg/xdg.go` — create — step 2
```go
type Locale struct { Language, LCAll, LCMessages, Lang string; Candidates []string }
// Candidates order = LANGUAGE, LC_ALL, LC_MESSAGES, LANG; each expanded "th_TH.UTF-8" → [th_TH.UTF-8, th_TH, th]

type DirOrigin struct { Path string; Layer Layer }
type Layer uint8
const (LayerUserDesktop Layer = iota; LayerUser; LayerConfigDirs; LayerLegacyData; LayerSystemData; LayerDefaultsList; LayerMimeInfoCache)

type Env struct {
    Home, ConfigHome, DataHome, CacheHome string
    ConfigDirs, DataDirs  []string          // ordered: leftmost = highest precedence
    CurrentDesktop        []string          // split ':' from XDG_CURRENT_DESKTOP
    MenuPrefix            string            // XDG_MENU_PREFIX, e.g. "xfce-"
    Locale                Locale
    IconThemeHint         string
}

func LoadEnv() (Env, error)                       // fatal only if $HOME unresolvable
func LoadEnvFrom(root string) (Env, error)        // test seam: root stands in for $HOME
func (e Env) DesktopRegistryNames() []string      // ["xfce-mimeapps.list","mimeapps.list"] — precedence order
func (e Env) UserRegistries() []string            // writable layers: #1,#2 and legacy #4
func (e Env) RegistryLayers() []string            // full §4.1 table, highest first, non-existent files KEPT (provenance)
func (e Env) DefaultWriteTarget() (string, error) // $XDG_CONFIG_HOME/mimeapps.list, MkdirAll(dir,0700) as needed
func (e Env) ApplicationsDirs() []DirOrigin       // DataHome first then DataDirs (…/applications); missing = skipped
func (e Env) MimeDirs() []string                  // each DataDir/mime + DataHome/mime, highest first
func (e Env) IconThemeNames() []string            // §5.11: gtk-3.0/settings.ini, kdeglobals, hint, "hicolor","Adwaita"
func (e Env) CacheFile(name string) string         // $XDG_CACHE_HOME/zen-def/<name>
```
**Done when** `TestLayerOrder` asserts the exact ordered slice for a synthetic env with all 7 layers present
(golden file), and `TestDefaultsWhenUnset` asserts spec defaults (`~/.config`, `~/.local/share`,
`~/.cache`, `/etc/xdg`, `/usr/local/share:/usr/share`), and `TestNoHomeFailsLoudly`.

### 5.5 `internal/mime/{db,globs,subclasses,sniff,xml}.go` — create — step 3/4
```go
type MIMEType string
type ResolvedBy uint8
const (ResolvedByGlob ResolvedBy = iota; ResolvedByGlobCS; ResolvedByLiteral; ResolvedByPattern
       ResolvedByAlias; ResolvedByMagic; ResolvedByTextFallback; ResolvedByOctetStream; ResolvedByZeroSize)

type LoadOptions struct {
    Descriptions DescPolicy   // DescLazy(default) | DescPreferCache | DescOff
    ExtraDirs    []string     // unit tests point at testdata/fdo-2.5.1
}
type LoadReport struct { SkippedLines int; Paths []string; Reasons []string; MimeCacheOnly bool }

type DB struct {
    universe  []MIMEType                      // from `types`
    extIndex  map[string]globMatch            // lower-cased suffix globs
    extCase   map[string]globMatch            // from `:cs` lines only
    literal   map[string]globMatch            // no wildcards — whole filename
    patterns  []compiledGlob                  // filepath.Match-class globs (*.so.[0-9]*)
    extsByType map[MIMEType][]ExtHit
    parents   map[MIMEType][]MIMEType         // `subclasses`; MAY BE MULTIPLE (§2.4) — file order preserved
    alias     map[MIMEType]MIMEType
    icons     map[MIMEType]string             // generic-icons + icons override
    comments  map[MIMEType]string             // lazily filled by xml pass
    version   string                          // /usr/share/mime/version
    mu        sync.RWMutex                    // guards comments only
    report    LoadReport
}
type globMatch struct { t MIMEType; weight int; line int }
type ExtHit  struct { Pattern, Display string; Weight int }   // Display = ".conf" | "meson.build"

func Load(e xdg.Env, o LoadOptions) (*DB, LoadReport, error)   // error ONLY if no usable DB at all (ErrNoMimeDB)
func (d *DB) FromName(name string) (MIMEType, ResolvedBy, bool)
func (d *DB) FromExt(ext string) (MIMEType, bool)
func (d *DB) ExtensionsOf(t MIMEType) []string                 // sorted: weight desc, then lexicographic, "." prefix; literal names unprefixed
func (d *DB) Description(t MIMEType) string                    // "" until lazy XML pass; then human name
func (d *DB) Canonical(t MIMEType) MIMEType
func (d *DB) Ancestry(t MIMEType) []MIMEType                   // first-parent chain, visited-set + max 12 hops, ends application/octet-stream
func (d *DB) AllAncestors(t MIMEType) []MIMEType               // multi-parent closure (used for "declared by parent" rank)
func (d *DB) All() []Entry
func (d *DB) TopLevelGroups() []string                         // "text","image","audio","video","application","inode","x-content",…
func (d *DB) IsKnown(t MIMEType) bool
func (d *DB) LoadDescriptions(ctx context.Context) (map[MIMEType]string, error) // xml.go; goroutine; cached to CacheFile("comments-<version>.json")

type SniffResult struct { Type MIMEType; By ResolvedBy; Read int }
func SniffFile(path string, maxRead int) (SniffResult, error)   // maxRead default 8192
```
`FromName` matching rules (in order, all deterministic):
1. take the **last path element**; try `literal` map (exact, then lower-cased);
2. try `extCase` (case-sensitive globs from `:cs` lines);
3. try `extIndex` with the lower-cased name (`*.x` suffix + `x*` prefix globs);
4. try `patterns` (full glob match);
5. pick the best candidate by `(weight desc, lineNo asc)` — this exact tie-break is what GLib does (§2.4);
6. canonicalise through `alias`; report `ResolvedByAlias` if the map changed the value.

`SniffFile` ladder (deliberately a *tiny, documented* magic subset — we are not shipping libmagic):
empty→`x-zerosize`; `%PDF-`→`application/pdf`; `PK\x03\x04`→`application/zip`; `\x7fELF`→`application/x-sharedlib`;
`#!`→`text/x-shellscript`; `<NUL` or invalid UTF-8 in the window→`application/octet-stream`;
`<?xml`→`application/xml` (`text/xml` is its alias, F30); otherwise→`text/plain` (`ResolvedByTextFallback`). Every branch is asserted against a
`gio info`-recorded oracle table (see §8 "test-only oracle").

**Done when** `TestGlobs2CaseFlag` (`X.C`→`text/x-c++src`, `x.c`→`text/x-csrc`), `TestGlobs2TieBreak`
(`a.3ds`, `a.djvu`, `a.der`, `a.m3u` — exact expected types listed in §2.4), `TestGlobs2OddPatterns`
(`libfoo.so.1`, `README,v`, `notes~`, `meson.build`, `sconscript.txt`, `credits`, `z.JPG`), `TestAncestry`
(`text/x-csrc` chain, cycle guard), `TestSniffOracle` (table vs recorded `gio info` output), `TestNoMimeDB`.

### 5.6 `internal/desktop/{app,exec,l10n}.go` — create — step 5
```go
type ID string                       // "org.kde.kate.desktop"
type Code byte                       // 'f','F','u','U','d','D','n','i','c','k','v','m','%'
type ExecSpec struct {
    Raw         string
    Argv        []string             // fully DES-quoted parse ('  "  `  \  and control chars)
    Codes       []Code
    HasFileCode bool                 // any of f,F,u,U,d,D,n present
    Path        string               // Argv[0]
    Err         error                // ErrNoExec, ErrUnknownCode, …
}
func ParseExec(raw string) (ExecSpec, error)
func (e ExecSpec) Expand(files []string, icon string) ([]string, error) // !HasFileCode && len(files)>0 ⇒ ErrNoFileCode
func (e ExecSpec) Resolve(env EnvPath) (abs string, err error)           // TryExec overrides; else LookPath

type NotLaunchable string
const (NotMissingExec NotLaunchable = "missing-exec"; NotMissingTryExec = "missing-tryexec"
       NotHidden = "hidden"; NotNoExec = "no-exec"; NotTerminalOnly = "terminal-only"; NotNoFileCode = "no-file-code")

type IconKind uint8
const (IconName IconKind = iota; IconAbsPath; IconMissing)
type IconRef struct { Raw string; Kind IconKind }

type App struct {
    ID          ID
    Name        string                       // resolved for current locale (l10n.go)
    NameBy      string                       // which key supplied it: "" | "th" | …
    GenericName string
    Comment     string
    Icon        IconRef
    Mimes       []mime.MIMEType              // parsed MimeType= (may be empty — 176/208!)
    Exec        ExecSpec
    TryExec     string
    NoDisplay, Hidden, Terminal, Deprecated bool
    Categories  []string
    StartupWMClass string
    Source      string
    Origin      xdg.Layer                    // LayerUser beats LayerSystemData by ID (full replacement, no merge)
    NotLaunchable NotLaunchable              // "" ⇒ launchable-looking
}

type Catalog struct { byID map[ID]*App; byMime map[mime.MIMEType][]ID; cache *MimeInfoCache; report CatalogReport }
type CatalogReport struct { ParseErrors []PathErr; Skipped []string; Duplicates map[ID][]string; Count int }

type CatalogOptions struct { IgnoreLocalized bool; BuildByMime bool; LookPath func(string) (string, error) }
func LoadCatalog(e xdg.Env, o CatalogOptions) (*Catalog, CatalogReport, error)
func (c *Catalog) Get(id ID) (*App, bool)
func (c *Catalog) All(visibleOnly bool) []*App                 // sorts by Name (case-insensitive)
func (c *Catalog) Search(q string, limit int) []*App
func (c *Catalog) Declared(t mime.MIMEType) []*App
func (c *Catalog) ExistsForLookup(id ID) (OriginFile string, ok bool, hiddenShadow bool)
   // GLib semantics (§2.6.5); hiddenShadow=true ⇒ caller must warn that xdg-mime disagrees
type MimeInfoCache struct { Path string; Fresh bool; M map[mime.MIMEType][]ID }
func LoadMimeInfoCache(dir string) (*MimeInfoCache, error)      // [MIME Cache]; Fresh = mtime >= newest *.desktop
```
Localization resolution order for `Name`: `Name[<candidate>]` for each `e.Locale.Candidates`, then `Name`,
then `GenericName[…]`, then the ID stem. `LoadCatalog` uses `IgnoreLocalized:true` on the first (fast) pass
and re-parses only the matched/needed files for localized display — 1.6 MB of bracketed keys is not read on
first paint.

**Done when** `TestExecQuoting` (cartes-geo-handler, arch-update-tray `/bin/sh -c "…"`, `%i`/`%%` expansion),
`TestNoFieldCode` (Alacritty: `HasFileCode=false`, `Expand(["f"])` → `ErrNoFileCode`), `TestLocaleKate`
(fixture with 234 localized lines; `LANG=th_TH.UTF-8` picks `Name[th]`, `LANGUAGE=en` picks `en`),
`TestShadowByIDIgnoresSystemCopy`, `TestCatalogGlob` (does not choke on `mimeinfo.cache`/`intent.cache`).

### 5.7 `internal/registry/{view,plan,apply,watch,undo}.go` — create — step 6/7
```go
type Layer = xdg.Layer
type DefaultSpec struct {                 // LOSSLESS: values may be ';'-lists (§2.6.4)
    Apps     []desktop.ID
    Negated  bool                         // value == "!"
    Raw      string                       // exact source value, for untouched re-encode
    Layer    Layer
    SourcePath string
}
type View struct {
    Defaults map[mime.MIMEType]DefaultSpec
    Added    map[mime.MIMEType][]desktop.ID
    Deleted  map[mime.MIMEType]bool       // [Deleted] honoured by GLib, ignored by xdg-mime
    Missing  map[desktop.ID]MissingReason
    Sources  []LayerInfo                  // path, exists?, hash, mode, mtime — for the UI's "where is this from?"
    ShadowedBy string                     // non-empty ⇒ §2.6.1 warning
}
type LayerInfo struct { Path string; Exists bool; Mode fs.FileMode; Hash [32]byte; Layer Layer }

type Service struct { env xdg.Env; cat *desktop.Catalog; mu sync.Mutex; lastHash [32]byte; undo *UndoLog }
func Open(e xdg.Env, cat *desktop.Catalog) (*Service, error)
func (s *Service) Load() (*View, error)                    // merge §4.1, first-hit-wins per type, record provenance
func (s *Service) Effective(t mime.MIMEType, anc []mime.MIMEType) (DefaultSpec, Layer, bool) // exact type only; NO parent inheritance (verified: oracles do not inherit)

type MutKind uint8
const (MutSetDefault MutKind = iota; MutAddAssociation; MutUnset; MutRemoveAssociation)
type Mutation struct { Kind MutKind; Type mime.MIMEType; App desktop.ID; Into WriteTarget }
type WriteTarget uint8
const (TargetUser WriteTarget = iota; TargetUserDesktopPrefixed; TargetLegacy)

type Op struct { Layer Layer; Path, Group, Key, OldValue, NewValue string; Append bool; RemoveLine bool }
type LineDiff struct { Kind rune; Section, Text string }     // ' ' '+' '-'
type Plan struct {
    TargetPath string; TargetLayer Layer
    Base       [32]byte          // hash of the TARGET file (or zeroHash + BaseExists=false)
    BaseExists bool
    Ops        []Op
    Diff       []LineDiff
    Warnings   []Issue           // dangling id, Deleted entry to clear, shadowing file, NoDisplay app chosen
}
func (s *Service) Plan(m Mutation) (*Plan, error)           // pure: never touches the FS beyond reads
func (p *Plan) PreviewText() string                        // unified-diff-ish block for the GUI confirm dialog
func (s *Service) Apply(ctx context.Context, p *Plan) (Receipt, error)

type Receipt struct { Path string; AppliedAt time.Time; BeforeHash, AfterHash [32]byte
                      Before, After []byte; Effective desktop.ID; EffectiveLayer Layer; UndoSeq uint64 }

var ErrStale, ErrReadOnly, ErrPermissionDir, ErrSymlinkEscape, ErrNoSpace, ErrAppNotInstalled error
// (error *values*, so tests can errors.Is them; "ErrNoSpace" is the oserror ENOSPC/EIO wrapper)

func (s *Service) Unset(t mime.MIMEType) (*Plan, error)     // deletes key from every writable layer; adds "!" only if a lower layer still answers

type Event struct { Paths []string; Hash [32]byte; FromSelf bool; At time.Time }
type Watcher interface { Events() <-chan Event; Close() error }
func NewWatcher(ctx context.Context, e xdg.Env, poll time.Duration) (Watcher, error)
// hash-polling only (§D-6): 1s when focused, 5s when unfocused; 200ms debounce; emits only on sha256 change of the concatenated registry bytes

type UndoRecord struct { Seq uint64; At time.Time; Path string; Type string; App string
                         BeforeHash, AfterHash [32]byte; Before []byte /*gzip*/ }
type UndoLog struct{ path string; cap int /*50*/ }
func OpenUndoLog(e xdg.Env) (*UndoLog, error)               // $XDG_CACHE_HOME/zen-def/undo.jsonl, append-only
func (l *UndoLog) Append(r UndoRecord) error
func (l *UndoLog) Latest() (UndoRecord, bool, error)
func (s *Service) Undo(ctx context.Context) (Receipt, error) // sha256(cur) != rec.AfterHash ⇒ ErrStale + external diff, NEVER auto-revert
```
`Apply` algorithm (contract; no business code here):
1. `EvalSymlinks(target)`; if it resolves outside `$HOME` and `!allowEscape` → `ErrSymlinkEscape`; **write through** the link's target so a dotfile-managed symlink stays a symlink.
2. Re-read target bytes; `sha256 != p.Base` (and not both "absent") → `ErrStale`.
3. `MkdirAll(dir, 0700)` if missing.
4. Apply `Ops` to the `keyfile.Doc`; if the type is in `[Deleted]`, add an `Op` clearing that entry (otherwise the write would appear to do nothing — §2.6.3).
5. `O_CREATE|O_EXCL` temp **in the same directory**, write all bytes, `File.Sync()`, `chmod` to the original mode (or `0600` for new files — §8 "decision"), `rename`, then `open(dir)` + `Sync()` to persist the rename.
6. Append `UndoRecord{Before: gzip(oldBytes), BeforeHash, AfterHash}`; update `s.lastHash` **before** returning so the watcher's self-event is a no-op.
7. Re-read and re-`Load()` to compute `Receipt.Effective` (so the UI reports what the system will actually see, not what we intended).

**Done when**
* `TestEncodeIdentityRoundTrip`: real 218-byte file → `Load`→`Encode` byte-identical; → `Plan(SetDefault)`→`Apply`→ diff touches exactly one line.
* `TestUnsetInheritsSystemLayer` and `TestDeletedIsCleared` (fixtures per §5.14).
* `TestApplySymlinkPreserved`, `TestApplyReadOnlyReturnsErrReadOnly`, `TestApplyStaleRejectsBlindOverwrite`, `TestWatcherSelfEventSuppressed`, `TestUndoStaleNeverReverts`.
* `make interop` (§5.15) green.

### 5.8 `internal/icon/icon.go` — create — step 11
```go
type Theme struct { Name string; Inherits []string; Directories []string; Root string }
type Resolver struct { searchPaths []string; themes map[string]*Theme; cache lru.Cache /*name+size→image*/ }
func NewResolver(e xdg.Env) (*Resolver, error)
type Lookup struct { Name string; Size int; Scale int }   // Scale 2 ⇒ "128x128@2" dirs exist on this box
func (r *Resolver) Lookup(l Lookup) (img image.Image, kind IconKind, err error)
func (r *Resolver) MimeIcon(t mime.MIMEType) string       // generic-icons + icons override
```
`Inherits` walk: BFS with visited-set and depth ≤ 8 (guards `Adwaita→AdwaitaLegacy→hicolor` cycles), directory
order = `index.theme [Directories]` else the 22-entry freedesktop fallback list; extension order
`.png` → `.svg` (rasterised via `oksvg` into `*image.RGBA`, 70131 SVG vs 5854 PNG files here — SVG is the
common case, not the exotic one) → placeholder. Failure is *never* fatal: `IconMissing` yields a letter
badge. Theme name discovery is pure file reads: `~/.config/gtk-3.0/settings.ini` (`gtk-icon-theme-name=` —
currently `breeze-dark`), `~/.config/kdeglobals` `[Icons] Theme=`, then `hicolor`, `Adwaita`.

**Done when** `TestInheritsWalk` (fixture tree: `breeze-dark → breeze → hicolor`), `TestCycleGuard`,
`TestMissingNeverErrors` (asserts a placeholder, not an error), and a manual `bin/zen-def` shows real icons
for kate/thunar/mpv.

### 5.9 `internal/core/{core,rows,diagnostics}.go` — create — step 8
The single façade for CLI + GUI.
```go
type snapshot struct { env xdg.Env; mime *mime.DB; cat *desktop.Catalog; view *registry.View; issues []Issue; at time.Time }
type Facade struct { s atomic.Pointer[snapshot]; reg *registry.Service }
func New(ctx context.Context) (*Facade, error)                 // fast pass; XML descriptions in background → MsgCommentsReady
func (f *Facade) Reload(ctx context.Context) error             // builds a new snapshot, atomic Store
func (f *Facade) Env() xdg.Env

type Query struct { Text string; Group string; OnlyCustomised bool; Limit int }  // Limit<=0 ⇒ 200
type AppSummary struct { ID desktop.ID; Name, IconName string; Launchable bool; WhyNot desktop.NotLaunchable; Origin xdg.Layer }
type TypeRow struct { Type mime.MIMEType; Description string; Exts []string; Group string
                      Default *AppSummary; Layer xdg.Layer; SourcePath string
                      Customised bool; Overridden bool; CandidateCount int }
type Candidate struct { App *desktop.App; Rank Rank; Why string }
type Rank uint8
const (RankEffective Rank = iota; RankAdded; RankDeclared; RankDeclaredParent; RankHistory; RankOther; RankNoDisplay; RankNotLaunchable)
type CandidateSet struct { Type mime.MIMEType; Groups []CandidateGroup }        // ordered presentation
func (c CandidateSet) All() []Candidate                                          // dedup by ID, sort (Rank, lower(Name))
type Detail struct { Type mime.MIMEType; Description string; Exts, Ancestry []mime.MIMEType
                     Default []AppSummary; Added []AppSummary; Candidates CandidateSet
                     Sources []registry.LayerInfo; ShadowedBy string; Deleted bool; Missing []registry.MissingReason }
type FileMatch struct { Path, Name string; Type mime.MIMEType; By mime.ResolvedBy
                        Size int64; SniffedBytes int; Detail Detail }

func (f *Facade) SearchTypes(q Query) []TypeRow
func (f *Facade) Detail(t mime.MIMEType) (Detail, error)
func (f *Facade) ResolveFile(path string) (FileMatch, error)        // FromName → SniffFile → Detail; sets By
func (f *Facade) SetDefault(ctx context.Context, t mime.MIMEType, id desktop.ID, into registry.WriteTarget) (registry.Receipt, error)
func (f *Facade) UnsetDefault(ctx, t) (registry.Receipt, error)
func (f *Facade) PlanPreview(m registry.Mutation) (*registry.Plan, error)
func (f *Facade) Undo(ctx context.Context) (registry.Receipt, error)
func (f *Facade) Watch(ctx context.Context, poll time.Duration) (registry.Watcher, error)
func (f *Facade) Diagnostics() []Issue
```
`Overridden` is defined exactly: `Layer == LayerUser && a lower layer holds a different value for the same type`.
`RankDeclaredParent` candidates are shown **but labelled** "declares `<parent>`": neither `gio` nor `xdg-mime`
inherits a default along the parent chain (verified: `text/plain` default does not make `text/x-shellscript`
resolve — the live file needs its own key).

`SearchTypes` ranking (deterministic; no fuzzy magic):
```
tier 0  EqualFold(Type) or EqualFold(Description)
tier 1  prefix of Type ("text/p")
tier 2  prefix of any Extension (".conf" ⇒ conf)          ← the headline feature
tier 3  prefix of any Description word ("plain")
tier 4  substring of Type or Description
sort by (tier, Customised desc, len(Type), Type)
```
`Issue` (diagnostics, shared): `type Issue struct{ Severity uint8; Code, Path string; Line int; Msg, Hint string }`
with stable `Code` values (`mime.NO_GLOBS2`, `registry.SHADOWED_BY_DESKTOP_FILE`, `desktop.NO_EXEC`, …).

**Done when** `TestSearchRanking` golden: `Query{Text:"conf"}` ⇒ `text/plain` in top 5 (it can only match via
description/extension-of-similar types since the DB has no `*.conf` — this is asserted *because* it is
surprising); `TestFacadeConcurrentReadsRace` clean under `go test -race`; `TestSnapshotAtomicSwap`.

### 5.10 `cmd/zend/*.go` — create — step 9
```
main.go            flag parsing, exit codes: 0 ok | 1 warning-only | 2 fatal | 3 stale/conflict
cmd_list.go        zend list [--group text] [--customised]                 → TSV: type<TAB>desc<TAB>exts<TAB>default
cmd_get.go         zend get <mime-type> | zend get --file <path>           → prints type, ResolvedBy, default, layer, sources
cmd_set.go         zend set --file <path> <desktop-id> | zend set <mime> <desktop-id> [--dry-run|--yes] [--into=user|user-desktop|legacy]
cmd_unset.go       zend unset <mime>
cmd_apps.go        zend apps [--mime <t>] [--all-include-nodisplay]
cmd_diagnose.go    zend diagnose [--json]   → env, layer table, parse problems, dangling ids, mime.cache-only, oracle diff
cmd_undo.go        zend undo
exitFor(*Plan) (int, error)   // shared dry-run/confirm logic between set and unset
```
**Done when** every write subcommand has `--dry-run` printing `Plan.PreviewText()` and writing nothing
(asserted by `TestDryRunLeavesHashUntouched`), and `make interop` drives `zend set` + both oracles (§5.15).

### 5.11 `internal/ui/*.go` + `cmd/zen-def/main.go` — create — steps 12–14
```
cmd/zen-def/main.go     func main() error            // app.New(), window opts, ui.New(g, f).Loop()
internal/ui/app.go      type UI struct { win *app.Window; f *core.Facade; m Model
                                          intents chan intent; msgs chan Msg; ctx, cancel; icons *icon.Resolver }
                        func New(g *app.App, f *core.Facade) (*UI, error)
                        func (u *UI) Loop() error    // for e := range u.win.Events()
internal/ui/msg.go      type MsgKind uint8           // MsgTypesReady, MsgDetailReady, MsgApplied, MsgStale, MsgWatchEvent, MsgCommentsReady, MsgError
                        type Msg struct{ Kind MsgKind; Rows []core.TypeRow; Det core.Detail; Rec registry.Receipt; Err error; Seq uint64 }
                        type intent struct{ Kind intentKind; Q core.Query; T mime.MIMEType; ID desktop.ID }
internal/ui/model.go    type Model struct { rows []core.TypeRow; sel int; detail core.Detail; query string
                                            plan *registry.Plan; conflict bool; busy bool; lastMsg Msg
                                            diag []core.Issue; activeTab Tab; filePick FilePick }
internal/ui/typelist.go type TypeList struct{ list widget.List; editor widget.Editor; onlyCustom widget.Bool }
                        func (u *UI) layoutTypes(gtx layout.Context) layout.Dimensions
internal/ui/detail.go   func (u *UI) layoutDetail(gtx layout.Context) layout.Dimensions   // description, exts chips, current default + source path, candidate groups, Apply/Reset
internal/ui/fileview.go func (u *UI) layoutFile(gtx layout.Context) layout.Dimensions      // widget.FilePicker → FileMatch
internal/ui/diff.go     func (u *UI) layoutPlan(gtx layout.Context) layout.Dimensions      // confirm dialog w/ PreviewText
internal/ui/diag.go     func (u *UI) layoutDiag(gtx layout.Context) layout.Dimensions
internal/ui/icons.go    type iconCache struct{ r *icon.Resolver; mu sync.Mutex; byID map[desktop.ID]paint.ImageOp }
                        func (c *iconCache) Op(ctx context.Context, a *desktop.App, px unit.Dp) paint.ImageOp  // async fill + Invalidate
internal/ui/theme.go    func themeFor() *material.Theme
internal/ui/strings.go  var S = map[string]string{ "app.title": "Default Applications", … }   // English only in v1
```
Layout: left = search + grouped type list (customised rows pinned first); right = detail panel; tab strip
`Types | File | Layers | Diagnostics`. No blocking call ever happens on the render goroutine: `ResolveFile`
and `Reload` run in workers and reply on `msgs`.

**Done when** `go vet ./... && go build ./...` produce `bin/zen-def`; the `.conf` story is completable by
mouse; closing the window mid-scan leaves no goroutine parked on a send (`TestLoopExitsOnClose` with
`goleak`-free manual counter assertions, or a `runtime.NumGoroutine` delta check); and no
`internal/ui` code path writes files directly (grep gate: `rg 'os\.(Write|Create|Remove)' internal/ui` empty).

### 5.12 Vendored/3rd-party surface
`gioui.org` (UI), `github.com/srwiley/oksvg` + `rasterx` (SVG icons). **Explicitly rejected deps:**
`github.com/fsnotify/fsnotify` (§D-6), `godbus` (we are not a portal), any `mimetype` sniffing lib (wrong
semantics: content-type libraries are not extension-glob engines).

### 5.13 `packaging/zen-def.desktop` — create — step 15
```
[Desktop Entry]
Type=Application
Name=Default Applications
GenericName=MIME associations editor
Comment=Choose which application opens each type of file
Exec=zen-def
TryExec=zen-def
Icon=zen-def
Categories=Settings;DesktopSettings;X-XFCE-SettingsDialog;
Keywords=MIME;Default applications;File types;
StartupNotify=true
```
**No `OnlyShowIn=`** (contrast `/usr/share/applications/xfce4-mime-settings.desktop`, which has
`OnlyShowIn=XFCE;` and is therefore invisible outside Xfce) and **no `NoDisplay=`** (we want it among the 85
visible entries). **Done when** `desktop-file-validate packaging/zen-def.desktop` exits 0.

### 5.14 Test fixtures — create — steps 1–9
```
internal/keyfile/testdata/: mimeapps-real.list (the 218 B live capture), -empty, -crlf, -nolastnl,
   -with-comments, -deleted (§2.6.3), -multi-value (§2.6.4), -bad-lines, -negated ("text/plain=!")
internal/mime/testdata/fdo-2.5.1/: globs2 (verbatim excerpt incl. the 5 ":cs" lines at 1176/1177 etc.,
   lines 240,241,329,979,980,1050,1156,1157,1200,1201,1215-1224,1439, "*.so.[0-9]*", "meson.build",
   "sconscript.*", "*,v", "*~"), aliases, types, subclasses, generic-icons, icons, version, glib-types.txt
internal/desktop/testdata/: org.kde.kate.desktop, org.xfce.mousepad.desktop, cartes-geo-handler.desktop,
   arch-update-tray.desktop, Alacritty.desktop, org.kde.baloorunner.desktop (no Exec), wezterm
   (user dir, no MimeType), hidden-shadow/org.kde.kate.desktop (Hidden=true)
test/interop/plain.conf      → bytes "name = value\n"
test/interop/shebang.conf    → "#!/bin/sh\n"     (asserts the honest answer text/x-shellscript)
test/interop/binary.conf, test/interop/empty.conf
test/interop/run.sh, run-shadow.sh, run-system-layer.sh
testdata/golden-mimeapps-after-set.list
```

### 5.15 `test/interop/run.sh` — create — step 9 — the project's real "done"
Runs entirely under a scratch HOME (`env -i`) so the live `~/.config/mimeapps.list` is never modified;
**never** uses `gio mime <path>` (§2.6.6).
```bash
scratch=$(mktemp -d); trap 'rm -rf "$scratch"' EXIT
mkdir -p "$scratch/.config" "$scratch/.local/share/applications"
cp /usr/share/applications/org.kde.kate.desktop "$scratch/.local/share/applications/"
cp test/interop/plain.conf "$scratch/"
E=(env -i LC_ALL=C PATH=/usr/bin:/bin HOME="$scratch" XDG_CONFIG_HOME="$scratch/.config"
   XDG_DATA_HOME="$scratch/.local/share" XDG_DATA_DIRS=/usr/local/share:/usr/share XDG_CURRENT_DESKTOP=XFCE)
"${E[@]}" ./bin/zend set-default --file "$scratch/plain.conf" org.kde.kate.desktop
t=$("${E[@]}" gio info "$scratch/plain.conf" | sed -n 's/.*standard::content-type: //p'); test -n "$t"
"${E[@]}" xdg-mime query default "$t" | grep -qx org.kde.kate.desktop
"${E[@]}" gio mime "$t" | head -1 | sed 's/.*: //' | grep -qx org.kde.kate.desktop
cmp "$scratch/.config/mimeapps.list" testdata/golden-mimeapps-after-set.list
```
Expected for `plain.conf`: `t=text/plain`, both oracle queries `org.kde.kate.desktop`, golden file
`[Default Applications]\ntext/plain=org.kde.kate.desktop\n`. `run-shadow.sh` and `run-system-layer.sh` are
separate targets so a failure localises (§2.6.1, §2.6.2).

---

## 6. Ordered, atomic build steps

Each step is self-contained: prior deps, files to touch, and how to know it is done.

| # | Step | Depends on | Files | Acceptance ("done when") |
|---|---|---|---|---|
| 0 | Module + build harness | — | `go.mod`, `Makefile`, `.gitignore`, `README.md` | `go build ./...`; `CGO_ENABLED=0 go build ./internal/...`; `make cgo-free-gate` green |
| 1 | Line-preserving key-file editor | 0 | `internal/keyfile/keyfile.go`, `_test.go`, `testdata/*` | `TestEncodeIdentity` over `mimeapps-real.list` + all 208 `/usr/share/applications/*.desktop` |
| 2 | XDG env + layer table | 0 | `internal/xdg/xdg.go`, `layers.go`, `_test.go` | `TestLayerOrder` golden (7 layers, exact order); `TestDefaultsWhenUnset` |
| 3 | MIME DB: globs/aliases/subclasses | 2 | `internal/mime/db.go`, `globs.go`, `subclasses.go` | `TestGlobs2CaseFlag`, `TestGlobs2TieBreak`, `TestGlobs2OddPatterns`, `TestAncestry` |
| 4 | Sniff + lazy descriptions | 3 | `internal/mime/sniff.go`, `xml.go` | `TestSniffOracle` vs `glib-types.txt`; `TestNoMimeDB`; `TestDescCacheReuses` |
| 5 | Desktop catalog + Exec + l10n | 1,2 | `internal/desktop/{app,exec,l10n}.go` | `TestExecQuoting`, `TestNoFieldCode`, `TestLocaleKate`, `TestCatalogGlob` |
| 6 | Registry read/merge (view only) | 1,2,4,5 | `internal/registry/view.go` | `TestMergeProvenance` (each value tagged with its layer+path), `TestDeletedParsed` |
| 7 | Plan/Apply/watch/undo + interop green | 6 | `plan.go`, `apply.go`, `watch.go`, `undo.go`, `test/interop/*` | `make interop` green **and** `TestApplySymlinkPreserved`, `TestApplyStaleRejectsBlindOverwrite`, `TestWatcherSelfEventSuppressed`, `TestUndoStaleNeverReverts` |
| 8 | Core façade + ranking | 7 | `internal/core/{core,rows,diagnostics}.go` | `TestSearchRanking` golden; `go test -race ./internal/core` clean |
| 9 | CLI | 8 | `cmd/zend/*.go` | `zend set-default --file test/interop/plain.conf kate` under scratch HOME ⇒ both oracles agree; `zend diagnose --json` lists every `Issue` code it found |
| 10 | Icon resolver | 5 | `internal/icon/icon.go` | `TestInheritsWalk`, `TestCycleGuard`, `TestMissingNeverErrors` |
| 11 | Gio shell + list + search | 8,10 | `cmd/zen-def/main.go`, `ui/{app,msg,model,typelist,theme,strings}.go` | window shows 1106 types ≤ 400 ms after first paint starts; typing `conf` surfaces `text/plain` |
| 12 | Detail + Apply/Reset + plan dialog | 11 | `ui/detail.go`, `ui/diff.go` | mouse-only reproduction of the `.conf` story, verified afterwards with `xdg-mime query default` |
| 13 | File tab + watch/conflict UI + diagnostics | 12 | `ui/fileview.go`, `ui/diag.go` | editing `mimeapps.list` externally with Thunar while the window is open ⇒ detail refreshes, no flicker storm; `Conflict` dialog offers Reload/Overwrite/Merge |
| 14 | Packaging + docs | 13 | `packaging/zen-def.desktop`, `packaging/build.sh`, `README.md` | `desktop-file-validate` clean; README documents Gio's C deps (`egl gl x11 xkbcommon xkbcommon-x11 x11-xcb xcursor xfixes`) and the musl/AppImage caveat (§9 F-15) |

---

## 7. Failure modes and the exact guard for each

| # | Failure mode | Guard (file · symbol) |
|---|---|---|
| F-1 | `4-field globs2` (`:cs`) mis-parsed → `*.C`/`*.c`/`core` silently broken | `internal/mime/globs.go::parseGlobLine` (`SplitN(…,4)` + `cs` flag, two indices) · `TestGlobs2CaseFlag` |
| F-2 | Case-sensitive-looking names (`README.TXT`, `z.JPG`) unresolved | `mime.DB.FromName` lower-case index · `TestGlobs2CaseInsensitive` |
| F-3 | `foo.so.1`, `*,v`, `*~`, `meson.build` wrong because "extension = after last dot" | `mime.DB.extIndex/patterns/literal` matcher · `TestGlobs2OddPatterns` |
| F-4 | `.conf` resolves to nothing → user story fails | `mime.SniffFile` ladder + `core.Facade.ResolveFile` (returns `By`) · `test/interop/run.sh` |
| F-5 | Sniff lies (shebang/zip/ELF) → wrong key written | `SniffResult.By` surfaced in UI ("detected from content"); UI lets the user switch type; interop test asserts the *tool-resolved* type, never `text/plain` |
| F-6 | Write succeeds but nothing changes (desktop-prefixed shadow file) | `xdg.Env.DesktopRegistryNames` + `registry.View.ShadowedBy` + `Plan.Warnings` · `make check-interop-shadow` |
| F-7 | External edit between Plan and Apply silently clobbered | `registry.Service.Apply` step 2 (`sha256 != Plan.Base` ⇒ `ErrStale`) · `TestApplyStaleRejectsBlindOverwrite` |
| F-8 | Our own rename triggers our watcher → reload storm (and rescan of 208 desktop files) | `registry.Watcher` hash-compare + `Service.Apply` step 6 self-hash registration · `TestWatcherSelfEventSuppressed` |
| F-9 | Symlinked `mimeapps.list` (dotfiles repo) replaced by a regular file | `registry.Service.Apply` step 1 `EvalSymlinks` + write-through · `TestApplySymlinkPreserved` |
| F-10 | `~/.config` missing / read-only file / read-only dir | `xdg.Env.DefaultWriteTarget` (`MkdirAll 0700`), `ErrReadOnly`/`ErrPermissionDir` · `TestApplyReadOnlyReturnsErrReadOnly` |
| F-11 | Dangling id written (uninstalled app) ⇒ every consumer ignores it, user thinks the tool is broken | `registry.Service.Plan` → `Catalog.ExistsForLookup` ⇒ `ErrAppNotInstalled` (bypass `--force`); `View.Missing` banner · `zend diagnose` non-zero exit |
| F-12 | Existing multi-value `Default Applications` line truncated on first write | `registry.DefaultSpec{Apps,Raw}` + `keyfile` byte-identity · `TestPreserveMultiValueDefault` |
| F-13 | `[Deleted]` entry makes our write appear to do nothing | `registry.View.Deleted` + auto `Op` clearing it · `TestDeletedIsCleared` |
| F-14 | `Hidden=true` user shadow: `gio` and `xdg-mime` disagree | `desktop.Catalog.ExistsForLookup(hiddenShadow)` ⇒ `Issue{Code:"desktop.HIDDEN_SHADOW"}` shown in both UI and `diagnose` |
| F-15 | Container/minimal install with only `mime.cache` | `mime.Load` ⇒ `ErrNoMimeDB`, `LoadReport.MimeCacheOnly`, GUI shows only registry-known types; `diagnose` prints the `update-mime-database` hint |
| F-16 | Gio GUI goroutine parked forever on an unbuffered send after window close | `ui.UI.ctx` cancelled on `SystemEvent{Destroyed}` + `select`-guarded sends · `TestLoopExitsOnClose` |
| F-17 | Double "Apply" queues two stale plans | `ui.UI.intents` cap 1 drop-when-busy + single transparent re-plan · `TestDoubleClickSingleApply` |
| F-18 | 3 MB XML on first paint = frozen window | `mime.LoadOptions.DescLazy` + `MsgCommentsReady` repaint; JSON cache keyed by `/usr/share/mime/version` |
| F-19 | Missing `Exec=`/`TryExec`/`Terminal=true` apps crash a "launch" affordance | `desktop.App.NotLaunchable` + we ship **no launcher at all** in v1 (§D-4): Exec is parsed for *validation and preview only* |
| F-20 | Undo reverts over someone else's edit | `registry.UndoLog` `AfterHash` check ⇒ `ErrStale` + external diff, never auto-revert · `TestUndoStaleNeverReverts` |
| F-21 | Icon theme cycle / missing theme kills rendering | `icon.Resolver` visited-set + depth ≤ 8 + placeholder · `TestCycleGuard` |

---

## 8. Key decisions and rejected alternatives

| ID | Decision | Alternative considered | Why rejected |
|---|---|---|---|
| D-1 | Registry is edited as a **document** (any app ↔ any type) | Filter candidates by `.desktop MimeType=` like `xfce4-mime-settings` | Only 32/208 files declare `MimeType=`; the filter is precisely the Xfce pain we are fixing, and the spec permits any id in `Default Applications` |
| D-2 | Own pure-Go MIME engine over `globs2`/`types`/`subclasses` | Shell out to `gio info` / `xdg-mime query filetype` | Oracles are a 400-line Perl script that itself shells out to `gio` (`/usr/bin/xdg-mime:809`); `gio mime <path>` is already broken on this box (§2.6.6). Also kills "works on most distros" for `zend` on headless boxes. Kept **test-only** |
| D-3 | Parse flat files; XML only for descriptions, lazily, disk-cached | Parse `packages/freedesktop.org.xml` eagerly / parse `mime.cache` | 3.17 MB XML on first paint is a UI stall; `mime.cache` is an undocumented binary (and its own skew source). Flat files total ~133 KB |
| D-4 | v1 does not launch applications | Implement a "Test / Open with…" button | Requires terminals (`Terminal=true` ×4), flatpak Exec, and full `Exec` field-code expansion for a *drop-down*. We parse Exec only to validate + preview. Cheap to add later as `zend launch --as <id> -- <file>` |
| D-5 | `Defaults` modelled as an ordered `[]desktop.ID` + `Raw` | `map[type]singleID` | §2.6.4: real files contain `;`-lists; single-value truncates them |
| D-6 | mtime+**sha256** polling (1 s focused / 5 s idle) | `github.com/fsnotify/fsnotify` | inotify watches do not survive `rename`-onto-path without re-adding; content-hash compare also collapses our own writes to a no-op. One less dep, structurally fixes F-8 |
| D-7 | Undo = `undo.jsonl` (gzip'd full before-image, last 50) in `$XDG_CACHE_HOME/zen-def/` | Rotate `mimeapps.list.bak.1..3` in `~/.config` | Backups litter the config dir that other tools scan, and are strictly weaker than a hashed before-image log (F-20) |
| D-8 | Write `~/.config/mimeapps.list`; *warn* (never auto-write) about `xfce-mimeapps.list` | Transparently mirror writes into the shadowing file | Silently duplicating state across two files creates drift neither oracle can explain; `--into=user-desktop` gives the expert the escape hatch |
| D-9 | One module, two binaries, `internal/core` shared | GUI-only app, tests behind `_test.go` | `zend` is both the headless fallback and the honest verification harness; keeps step 7 provable without a display |
| D-10 | CLI first (steps 0–9), GUI at 11–13 | GUI first (it is what the request asks for) | Every risky unknown (`:cs` globs, layer shadowing, GLib/xdg-mime disagreement) is in the core; the acceptance story is provable headlessly. GUI stays in scope — it just cannot become the place where core bugs are discovered |
| D-11 | `oksvg`/`rasterx` for icons | `gioui.org/svg` | **Does not exist in any released Gio** (module tree of v0.10.1–v0.10.3: app f32 font gesture gpu internal io layout op text unit widget). And SVG is the *majority* case here (70131 SVG vs 5854 PNG icon files) |
| D-12 | `module zen-def` (no domain) | `github.com/<user>/zen-def` | Never imported externally; a fake import path invites a broken `go get`. Trivial to rename in step 0 — see Q-1 |
| D-13 | UI strings English-only, behind `ui/strings.go` map | Ship `.po`/gettext i18n | Localisation of *app names* (`Name[th]`) is already in scope and is what Thai users actually need; UI-string i18n is a separate, additive later step |

---

## 9. Red-team critique summary (`subagent` role=review, all points triaged)

The pass returned 10 BLOCKERs, 18 MAJORs, 6 MINORs, 4 "alternatives" and 12 spec gaps. Verdict of this
triage: it overturned three premises of Draft v1 (the `.conf` assumption, `gioui.org/svg`, "write one file is
enough") and demanded 14 previously hand-wavy types be specified.

**Folded in (all were verified against the live system before acceptance):**
B1/B2/B3/B4 (`:cs` flag, case folding, real glob matching, earliest-line tie-break) → §5.5 + F-1..F-4 + step 3.
B5/B6 (`.conf` not in DB; sniff must be honest) → §2.3, §5.5, F-4/F-5, fixtures `plain.conf`/`shebang.conf`.
B7 (`gioui.org/svg` doesn't exist) → D-11, §5.12.
B8 (desktop-prefixed shadow file) → §4.1 #1, F-6, D-8.
B9 (symlink/mode/error taxonomy) → §5.7 Apply 1–6, F-9/F-10.
B10 (NoDisplay apps are legal defaults; `Hidden` oracle disagreement) → §5.6 `ExistsForLookup`, `RankNoDisplay`, F-14.
M1/M2/M3 (`!` doesn't clear; `[Deleted]`; multi-value defaults) → §4.1 Unset, F-12, F-13, `DefaultSpec`.
M4 (dangling ids) → F-11. M5 (`mimeinfo.cache` is the real registered-apps source) → §5.6 `LoadMimeInfoCache`.
M6 (full layer chain incl. `defaults.list`, legacy, `XDG_MENU_PREFIX`) → §4.1 table, `TestLayerOrder`.
M7/M8 (byte-identity `Encode`; two key grammars + localized-key explosion) → §5.3, step 1 acceptance.
M9 (flat `subclasses`/`generic-icons`/`icons`/`version` instead of XML) → §2.4, §5.5, D-3.
M10 (separator formats; alias-after-glob) → §5.5 rules. M11/M12 (Exec quoting, no-field-code, TryExec, Terminal) → §5.6, D-4.
M13 (watcher self-feed) → D-6, F-8. M14 (undo store) → §5.7 `UndoLog`, D-7. M15/M16/M17 → §4.3, §5.8, §2.6.6.
M18 (`ErrNoMimeDB`, no partial silent success) → F-15.
m1–m6 (cosmetics vs correctness of section order; 0600 on create; glob `*.desktop`; env defaults incl. `LANGUAGE`-first locale candidates; our own `.desktop` must lack `OnlyShowIn`) → folded as written.
S1–S12 (all previously-unspecified types: `Op/LineDiff/Receipt/CandidateSet/Detail/Query/TypeRow/IconRef/Origin/ResolvedBy/FileMatch/Event/Env.Locale/DB/Catalog/Service`) → enumerated in §5; the "everything is `{...}`" complaint is the plan's main Draft-v1 defect and is now closed.
Alternatives: took "keep subprocesses test-only", "hash-poll instead of fsnotify", "test-only `gio info` oracle table", "CLI first, GUI as 0.2".

**Rejected:**
1. *"Set `RankDeclaredParent` candidates to display-only so defaults never inherit"* — rejected as a **restriction**: writing an association for a parent type is legitimate user intent (and `gio` does honour exact-type writes); we keep the rank but label it. Rationale: the reviewer's own evidence shows the *oracles* don't inherit — that's a display problem, not a write problem.
2. *"Ship an AppImage"* (mentioned in passing) — out of scope here; step 14 documents build deps only. Adding AppImage tooling to a plan whose risk is semantic, not distributive, is scope creep.
3. *"Implement the full `magic` file parser for sniffing"* — rejected: 44 KB of nested magic rules is a multi-week subproject with no oracle-free way to prove parity; the documented 8-branch ladder + `By` provenance + user-editable type override delivers the user-visible behaviour at 1% of the cost.

---

## 10. Open questions

Each was raised by the red-team pass or by an unavoidable product choice; `grill-me` was **explicitly waived
by instruction**, so where a choice was reversible I made it (cited below) rather than deferring it.

| # | Question | Why it could not be resolved here | Default I chose |
|---|---|---|---|
| Q-1 | Real module path — `zen-def`, or a forge URL (`github.com/<you>/zen-def`)? | Needs your account/forge; unverifiable in this session. Cheap to change in step 0 (`git mv`-free: one `go.mod` line + import rewrite). | `module zen-def` (D-12) |
| Q-2 | Should `zen-def` also manage **per-desktop** files (`xfce-mimeapps.list`) as a first-class UI concept, or only warn? | Pure product-intent question (which is exactly what grill-me would have asked). Affects UI "Layers" tab and `--into=` defaults. | Warn + `--into=user-desktop` flag; never auto-write (D-8, F-6) |
| Q-3 | Should v1 ship a "Open with…" launch affordance (requires full Exec expansion + terminal handling) or keep Exec validation-only? | Depends on whether you intend `zen-def` to be *only* an editor or a general "Open With" replacement; both are defensible. | Validation + command preview only; no launching (D-4, F-19) |
| Q-4 | Thai UI strings (and how: `ui/strings.go` map vs gettext `.po`) | Your system locale here is `LANG=en_US.UTF-8` with Thai `LC_*` — genuinely ambiguous about UI language, and no project convention exists yet (empty repo). | English UI, localized *app names* via `Name[lang]` (D-13) |
| Q-5 | Distribution posture: local build only, or a static/musl-linked artifact for other distros? | Requires knowledge of your target machines; also note Gio cannot be fully static (EGL/X11 cgo), so "works on most distros" means *builds* on most distros, and the honest answer may be per-distro packaging work you'd rather defer. | Build locally + documented dep list; AppImage deferred (step 14) |
