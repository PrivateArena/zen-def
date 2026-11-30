# ARCHITECTURE PLAN — `zen-def` v1 (lean): Default Applications editor for Linux

**Module:** `zen-def` · **Language:** Go 1.24+ (host toolchain go1.27.0) · **GUI:** Gio (`gioui.org v0.10.3`, verified available on proxy)
**Project root:** `/media/jang/home/Deve/zen-def` · greenfield (only this plan + `testdata/` exist)
**Supersedes:** `ARCHIVE_plan_v1_full.md` (kept for its red-team evidence; everything we still need is restated here).

---

## 0. What changed from the previous draft

| Cut from v1 | Why | Where it goes |
|---|---|---|
| Second binary `zend` (CLI, TSV/JSON, `list/get/set/unset/apps/diagnose/undo`) | the product is the desktop app; Go tests are the headless harness | v2, only if we ever need headless editing |
| `undo.jsonl` journal + `Undo()` | one file, `0600`, human-editable, and we write one key at a time — a hash-checked re-plan is enough | v2 |
| Watcher/polling + `Conflict` Reload/Overwrite/Merge dialog | Plan→Apply is one function call inside one user click; re-hash before write and *tell* the user on mismatch | v2 |
| Multi-policy `WriteTarget` (`--into=user-desktop|legacy`) | a flag for a file the user should meet only when it actually bites; superseded by the per-change shadow checkbox (D16, F22) | v2 as a *preference*, not a flag |
| Full `magic` parser, XML comment cache, 7-layer diagnostics engine, `Issue` taxonomy | the flat files + an 8-branch sniff ladder + a status banner cover the user-visible cases | v2 |
| Icon-theme inheritance resolver as its own package | folded into `internal/desktop` as one file; PNG-first, SVG in phase 2 (deps already in `GOMODCACHE`) | — |
| Packages `keyfile`, `registry`, `icon`, `core` | see §4: five packages, each named after a domain object | — |

Kept from the old draft (all still load-bearing): byte-exact re-encode, `globs2` `:cs` flag + tie-break, the `.conf` trap, `xfce-mimeapps.list` shadow awareness, symlink write-through, "no `os/exec` for functionality", "never shell out to `gio`/`xdg-mime` at runtime".

**New since that draft (verified this session, §2 F9–F14):** `x-scheme-handler/*` do not exist in shared-mime-info at all; `xdg-mime`'s exact write algorithm (which we now match, minus its blank-line normalisation); `mimeinfo.cache` **is** read by `xdg-mime`, so we regenerate it; Xfce's separate *helper* mechanism (`helpers.rc`) is what "default web browser" means to `xdg-settings`; Gio v0.10 has **no** file-picker widget; `breeze-dark` ships **0 PNG icons**.

### 0.2 Applied from the competitor study (`ArijanJ/Mimic`, `sandsmark/selectdefaultapplication`, `mitjafelicijan/xdgctl`)

All three were read to the bottom; the claims below marked *executed* were reproduced against a scratch `$HOME` on this host (F19–F22), because three of them are things **we would have got wrong**.

| Reconsideration | Change forced into this plan | Evidence |
|---|---|---|
| `mimeinfo.cache` is on T1's critical path, not an optimisation | a hand-written `.desktop` is **invisible to GLib consumers until the cache names it** ⇒ cache render is part of every registration, plus a `Rebuild desktop database` button and a `CacheStale` indicator | F19 (executed) |
| "Default" in a file ≠ "what opens this now" | split the model: `Explicit` (with its owner file) vs `Implicit` (what a consumer picks with nothing set). The two oracles disagree on `Implicit`, so we never write or pre-tick an implicit value | F21, Mimic's "Apply with no change wrote a guess" bug |
| A missing `Exec` target silently voids the default in GLib | `App.ExecState`; we list and badge such apps (never hide them, which is what GLib does) and warn after Apply | F20 (executed) |
| Shadow registry goes from *warning* to *actionable* | the shadow is `$ConfigHome/<lc(first token of XDG_CURRENT_DESKTOP)>-mimeapps.list`, read **only when that variable is set and non-empty** (F22, corrected). On this box the session is Xfce, so it *is* active and beats whatever we write: the preview offers the same one-line patch against it, explicitly | F7, F22 (re-run clean) |
| One file writer for the whole product, ordered by commitment | `mimeapps.Write` / `ApplyAll`; `internal/desktop` only *renders* bytes; write order `.desktop → cache → mimeapps.list → xfce helper` so a mid-way failure leaves a finishable state and an honest receipt | partial-failure bugs in all three (xdgctl's category loop `break`s mid-write; Mimic's errors go to `print()`) |
| One MIME case policy | normalise to lowercase, match keys case-insensitively, re-case **only** the line we write | Mimic produced `text/HTML` and `text/html` rows with different defaults, and lowercased `[Added Associations]` keys but not `[Default Applications]` ones |
| Testability without a CLI | `xdg.LoadUnder(root)` + `ZENDEF_ROOT`: the real GUI and the real code paths run against a fixture filesystem (`make demo-rooted`), replacing xdgctl's `XDGCTL_DEV` fake-data mode with the honest version | xdgctl lesson |
| Provenance is the product | row vocabulary `explicit · user / shadow / system / defaults / none set (implicit: X)`, owner path in the detail pane, plus xdgctl's good idea: the `.desktop` path next to each candidate app | Mimic's `user/local/system/desktop/inherent` + disabled-control-with-a-naming-tooltip |
| The two things none of them do, we keep as the headline | register a binary that ships no `.desktop` (all three can only list what already exists), and repair an entry whose `Exec` cannot take the type's argument | all three source trees |

Considered and **rejected**: deriving the type list from installed apps (Mimic shows 307 of 1106 types and cannot edit an orphaned default — F23); grouping apps by `Exec` string (selectdefaultapplication's duplicates: "Foo" vs "Foo New Window"); dconf/gschema for app state (Mimic's Flatpak-only dependency); whole-file rewrite (every competitor's fidelity loss); a TUI, launching, or `--json`.

---

## 1. The problem, stated as three end-to-end tasks

### T1 — "Make Firefox Portable my web browser" (headline case)
Input: a binary that ships **no** `.desktop` file — `/media/jang/home/PortableApp/firefox/firefox` (an ELF launcher that `execv`s `firefox-bin` in its own directory; it accepts a URL argument).
Output, in this order, all pure file I/O:

1. `~/.local/share/applications/firefox.desktop`
   ```ini
   [Desktop Entry]
   Type=Application
   Name=Firefox (Portable)
   Exec=/media/jang/home/PortableApp/firefox/firefox %u
   Icon=/media/jang/home/PortableApp/firefox/browser/chrome/icons/default/default128.png
   MimeType=text/html;x-scheme-handler/http;x-scheme-handler/https;
   Categories=Network;WebBrowser;
   Terminal=false
   ```
2. `~/.local/share/applications/mimeinfo.cache` regenerated (equivalent of `update-desktop-database ~/.local/share/applications`). **Not cosmetic:** without this line the entry is not in any consumer's *application list* — no Open With entry, and no implicit pick (F19). An explicit default we write in the same plan still resolves, which is why the two belong in one plan.
3. `~/.config/mimeapps.list`: `[Added Associations]` + `[Default Applications]` lines for the three types — this is exactly what the user's `gio mime … firefox.desktop` + `xdg-mime default …` pair produced. Golden bytes: `testdata/golden-mimeapps-firefox.list`.
4. *(opt-in checkbox, Xfce only)* `~/.local/share/xfce4/helpers/custom-WebBrowser.desktop` + `WebBrowser=custom-WebBrowser` in `~/.config/xfce4/helpers.rc` — the pure-Go equivalent of `xdg-settings set default-web-browser firefox.desktop` (F11; reference bytes: `testdata/reference-xfce-helper.desktop`).

Acceptance, run by hand afterwards: `gio mime x-scheme-handler/https` prints `Default application … firefox.desktop` and `gio open https://example.com` opens Portable Firefox. Two ways this can fail with a *correct* `mimeapps.list`, and T1's test must therefore check both artefacts: a missing `mimeinfo.cache` line (F19) and an `Exec` target GLib cannot reach (F20).

### T2 — "What opens this file?"
Pick or type a path (`~/notes.conf`) → resolve its type (**including by content, because no `*.conf` glob exists in the database** — F5) → show `text/plain · Plain text · current default: Kate (from ~/.config/mimeapps.list)` → choose an app from *all* installed apps (not only those declaring `MimeType=` — F1) → preview the single-line diff → save. The panel must state that the change applies to every `text/plain` file.

### T3 — "Register Betterbird as my mail reader"
Same as T1 with `MimeType=x-scheme-handler/mailto;text/rfc822-headers;`, `Categories=Network;Email;`, icon auto-guessed from `chrome/icons/default/default256.png` (F13), plus the Xfce `MailReader` helper — which the user has already done by hand, so `~/.local/share/xfce4/helpers/custom-MailReader.desktop` is our second reference file.

---

## 2. Ground truth (verified on this host this session; `-` = from the archived draft, re-checked)

| # | Fact | Evidence |
|---|---|---|
| F1 | Only **32 of 208** `/usr/share/applications/*.desktop` declare `MimeType=` → any candidate list built from `MimeType=` is nearly empty; the picker must list *all* apps | `grep -l MimeType=` |
| F2 | Session: `XDG_CURRENT_DESKTOP=XFCE`, `XDG_MENU_PREFIX=xfce-`, `XDG_DATA_DIRS=/usr/local/share:/usr/share`, `XDG_CONFIG_DIRS=/etc/xdg`, `XDG_DATA_HOME` **unset**, `XDG_SESSION_TYPE=x11` | `env` |
| F3 | `~/.config/mimeapps.list` is **mode 644, 805 B**, `[Added Associations]` first, then a blank line, then `[Default Applications]`; list values end with `;`, default values do not | `stat`, `testdata/golden-mimeapps-firefox.list` |
| F4 | `~/.local/share/applications/mimeapps.list` **exists and is 0 bytes** (legacy layer must be tolerated, never written) | `stat` |
| F5 | `.conf` has **no glob** anywhere in shared-mime-info; `probe.conf`→`text/plain`, `#!/bin/sh`→`text/x-shellscript`, empty→`application/x-zerosize`, `\x00`→`application/octet-stream` | `grep conf /usr/share/mime/globs2`, old §2.3 |
| F6 | `globs2` lines are `weight:mime-type:glob[:cs]` (3 or 4 fields; 5 four-field lines on this box); non-extension globs exist (`*.so.[0-9]*`, `*,v`, `*~`, `meson.build`); equal weight used to be "earliest line wins" — **superseded by F27** | old §2.4 (kept), format re-checked in phase 2 |
| F7 | `$XDG_CONFIG_HOME/<lc(desktop)>-mimeapps.list` **shadows** `mimeapps.list` for `gio` and `xdg-mime`, where `<lc(desktop)>` is the first `:`-token of `XDG_CURRENT_DESKTOP` lowercased; the file does not exist on this box, but this box *runs* an Xfce session, so it would be layer 1 the moment it appears | old §2.6.1, re-verified in the F22 re-run |
| F8 | `Default Applications` values may be `;`-lists; `!` does not clear against a lower layer; `[Deleted…]` is honoured by GLib and ignored by `xdg-mime` | old §2.6.2–4 |
| F9 | **`x-scheme-handler/*` are absent from shared-mime-info**: `grep -c x-scheme-handler /usr/share/mime/types` → **0**, and 0 hits in `packages/freedesktop.org.xml`. 12 installed `.desktop` files nevertheless declare them | `grep -c … /usr/share/mime/types` |
| F10 | `~/.local/share/applications/mimeinfo.cache` (1415 B) contains **only** the two `.desktop` files in that directory ⇒ `update-desktop-database` indexes one directory. `xdg-mime` reads `$data/applications/${prefix}mimeinfo.cache` in its lookup path, so a stale cache hides a new app | `/usr/bin/xdg-mime:1206-1208`, `cat` |
| F11 | `xdg-settings` on Xfce reads `WebBrowser=` from `$XDG_CONFIG_HOME*/xfce4/helpers.rc` and needs `$XDG_DATA_*/xfce4/helpers/<name>.desktop` with `Type=X-XFCE-Helper`, `X-XFCE-Category`, `X-XFCE-Commands`, `X-XFCE-CommandsWithParameter` (`%F/%f/%U/%u` → `"%s"`) | `/usr/bin/xdg-settings:1054-1120` |
| F12 | `xdg-mime default` writes `mimeapps.list`: symlink→realpath, `touch` if missing, awk-rewrite to `.new` then `mv` (hence mode → 0644), replaces an existing `type=` line **in place** inside `[Default Applications]`, else appends at end of that section, else creates the section after one blank line; it **collapses blank lines** (we will not) | `/usr/bin/xdg-mime:1007-1071` |
| F13 | Portable apps ship their own icons: `firefox/browser/chrome/icons/default/default{16,32,48,64,128}.png`, `betterbird/chrome/icons/default/default{22,…,256}.png`. The user's hand-made `firefox.desktop` has **no** `Icon=` at all | `find`, `cat` |
| F14 | Icon reality: `breeze-dark` = 19905 SVG / **0 PNG**; `hicolor` = 683 PNG; of the 85 visible apps, **65** resolve to a PNG (hicolor/pixmaps/Adwaita), **12** are SVG-only, **8** resolve nowhere. `srwiley/oksvg` + `rasterx` are already in `GOMODCACHE` | probe over `/usr/share/icons` |
| F15 | `xdg-mime`'s legacy+system read chain also covers `defaults.list`, `${XDG_MENU_PREFIX}defaults.list`, `$XDG_CONFIG_DIRS`, and the deprecated `$XDG_DATA_HOME/applications/mimeapps.list` (precedence corrected in F25/F26) | `/usr/bin/xdg-mime:1121-1215` |
| F16 | Oracles all present: `gio`, `xdg-mime`, `xdg-settings`, `update-desktop-database`, `desktop-file-validate`, `update-mime-database`; `go1.27.0`; Gio C deps (`egl`,`x11`,`wayland-client`) present | `command -v`, `pkg-config` |
| F17 | **Gio v0.10.1/0.10.3 have no `FilePicker`/`FileList` widget** (grep of the module tree returns nothing) → the path chooser is our own `os.ReadDir` browser, and `zenity` is off-limits (§5 no-exec) | `grep -rln FilePicker gioui.org@v0.10.1` |
| F18 | `gio mime <path>` is broken here ("No default applications" while a default exists); use `gio info <path>` for type and `gio mime <type>` / `xdg-mime query default <type>` for the default | old §2.6.6 |
| F19 | **A hand-written `.desktop` is invisible to `gio mime <type>`'s *application list* until the user `mimeinfo.cache` names it** (the cache gates "registered/recommended applications", i.e. the Open With menu and any implicit pick — **not** an explicit `[Default Applications]` line, which `gio` honours even with no cache at all: measured, no cache + explicit `alpha` → `Default application: alpha.desktop` + `No registered applications`; cache naming only `bravo` → same answer for the default, `bravo` in neither list; no explicit default and no cache → "No default applications"). Executed again in phase 7: an entry dropped in by hand is *not offered* until Rebuild, and it becomes offered afterwards. The id **order in the cache decides** the consumer's implicit pick | scratch `$HOME` + `gio mime`, this session + phase 7 `TestStoryT1…/F19WithoutTheCacheGioChangesItsAnswer` |
| F20 | **GLib rejects an explicit default whose `Exec` binary is missing and reports another app instead; `xdg-mime` keeps ours.** Executed: `mimeapps.list` = `text/x-zentest=zenghost.desktop` (`Exec=/nonexistent/ghost`) → `xdg-mime query default` = `zenghost.desktop`, `gio mime` = "Default application: zenalive.desktop". GLib also drops such apps from `get_all_for_type` entirely (209 entries, ghost absent) | scratch `$HOME`, this session |
| F21 | With an **empty** `mimeapps.list`, both tools still print a "default" and they disagree (`gio` → `zenalive`, `xdg-mime` → `zenghost`, the first vs. the surviving entry of the cache list) ⇒ "a default exists" must never be read as "the user set one" | scratch `$HOME`, this session |
| F22 | **Corrected.** Both consumers read exactly one desktop-specific file: `$XDG_CONFIG_HOME/<lc(XDG_CURRENT_DESKTOP)>-mimeapps.list`, and **only when the variable is set and non-empty**. Clean matrix (every entry a valid `Exec`, so F20 cannot interfere): unset → user file wins for both; `=""` → user; `XFCE` → shadow; `GNOME` with no `gnome-` file → user; `GNOME` with `gnome-mimeapps.list` present → that file. The earlier "GLib reads `xfce-` even when unset" was **my measurement error**: the shadow value printed because the user file's target had a dead `Exec` (F20), and a later run leaked `XDG_CURRENT_DESKTOP=XFCE` from my own interactive shell through `env` without `-u`. `*-mimeapps.list` for a *different* DE is therefore **dormant**, not secretly active. GLib still refuses to *add/remove associations* in a desktop-specific file: "Only the non-desktop-specific mimeapps.list file may add or remove associations" | scratch `$HOME`, re-run with `env -i`/`env -u`, this session |
| F23 | Competitor behaviour measured: Mimic builds its type list from `mimeinfo.cache` + `.desktop MimeType=` + `[Added Associations]` keys and so shows **307 of 1106** types, with a type present only in `[Default Applications]` unlistable and unfixable; Mimic's rewrite dropped comments, changed mode `0640→0644`, turned `image/png=gwenview.desktop ; inline comment?` into a bogus second association id, and replacing a value discarded the rest of the `;`-chain (`http=firefox;chromium;old;` → `http=photocraft;`); deleting the last default was a silent no-op; none of the three writes `.desktop` files, regenerates the cache, or has a single behavioural test | `/tmp/mimic-src` (+ executed harness), `/tmp/sda-src`, `/tmp/xdgctl-src` |
| F24 | GLib's own setter adds the app to `[Added Associations]` as a side effect of setting a default (executed) ⇒ our doing the same is compatible behaviour, not scope creep | scratch `$HOME`, this session |
| F25 | **`XDG_CONFIG_DIRS` is left-to-right, first hit wins — not reversed.** Two config dirs with different defaults for one type: `c1:c2` → both tools answer `c1`; `c2:c1` → both answer `c2`. Same for `XDG_DATA_DIRS` (F26). §3.2/§5.1 of the old plan and the archive's "reversed, highest index wins" are wrong | scratch dirs + `gio`/`xdg-mime`, this session |
| F26 | `defaults.list` is read from `$XDG_DATA_HOME/applications/` and then each `$XDG_DATA_DIRS[i]/applications/`, **leftmost wins**, and **GLib requires a `[Default Applications]` header**: header-less → "No default applications", with the header → resolves. `xdg-mime` reads only `$XDG_DATA_HOME/applications/defaults.list` and accepts **either** format (bare `type=id;` lines too), and does **not** read the `$XDG_DATA_DIRS` ones (it answers from `mimeinfo.cache` instead). A `<prefix>defaults.list` variant exists in the `xdg-mime` source. Nothing on this box ships a `defaults.list` at all, so the distro-default layer is invisible here and must not be tested only against the live system | scratch dirs + `gio`/`xdg-mime`, this session |
| F27 | **A case-sensitive (`:cs`) glob match beats a case-insensitive one at equal weight, whatever the line order.** The real file has `50:text/x-c++src:*.C:cs` (1176), `50:text/x-c++src:*.C` (1177), `50:text/x-csrc:*.c:cs` (1421), `50:text/x-csrc:*.c` (1422) — so line order alone makes every `.c` file C++. Both oracles agree with the `:cs`-first rule: `prog.c` → `text/x-csrc`, `prog.C` → `text/x-c++src`, `notes.TXT` → `text/plain`, `data.CSV` → `text/csv` | `/tmp/zen-case` + `gio info -a standard::content-type` and `xdg-mime query filetype`, this session |
| F28 | Phase 2 measured the real database (shared-mime-info 2.5.1): `globs2` = `weight:type:glob[:cs]`, legacy `globs` = `type:glob`, `aliases` = **space**-separated `old new`, `subclasses` = space-separated `child parent`; there are exact duplicate `globs2` lines (`*.lnk`, `*.par2`, `*.pl` twice); **99 of 1106 types have no glob at all**; there is **no** `*.JPG` line (upper-case spellings ride on case-insensitive matching). Example data used earlier in this plan was invented and is now corrected: `text/x-c`, `text/x-conf`, `text/x-restructuredtext`, `model/3ds` **do not exist** (real: `text/x-csrc`, `text/x-rst`), `video/3gpp` never claimed `*.3ds` (the real `a.3ds` tie is `application/x-nintendo-3ds-rom` line 1156 vs `image/x-3ds` 1157 → the ROM wins), `*.conf`/`*.cfg`/`*.in` have no glob (F5 confirmed on 2.5.1) | `awk`/`grep` over `/usr/share/mime`, phase 2 |
| F29 | Universe measured with real seeds: 1123 types from the database → **1256** once `.desktop` `MimeType=` (460 types) and registry keys (34) are merged, of which **64 are apps-only** and **1 is registry-only: `x-scheme-handler/trash`**, a key in the real `~/.config/mimeapps.list` that shared-mime-info has never heard of. That single row is what Mimic's app-derived list would hide (F23), i.e. the universe rule pays for itself on this box | phase 2 test output |
| F30 | **Sniff oracle table, measured with `gio info -a standard::content-type` and `xdg-mime query filetype` (the two agree on every row).**: empty → `application/x-zerosize` · `abc\x00def` / `\x1b-…` → `application/octet-stream` · `a\xff\xfdbb` (invalid UTF-8, no NUL) → **`text/plain`** · `%PDF-` → `application/pdf` · `PK\x03\x04` → `application/zip` · `\x1f\x8b` → `application/gzip` · `BZh9` → `application/x-bzip2` · `\x28\xb5\x2f\xfd` → `application/zstd` (not `x-zstd`) · `\x7fELF` → **`application/x-executable`** · `<?xml` → **`application/xml`** · `\x5d\x00\x00=` (xz), Matroska EBML → `application/octet-stream`. With extensions, the globs win: `libGL.so.1` → `application/x-sharedlib` via `*.so.[0-9]*` (weight 60) while `/usr/bin/true` (same ELF `e_type`=3) → `application/x-executable`. The four `testdata/conf/*.conf` fixtures → `text/plain`, `text/x-shellscript`, `application/octet-stream` (the binary one is a NUL-bearing blob, no ELF header), `application/x-zerosize`; a bare ELF (`zenelf`, `/usr/bin/true`) → `application/x-executable` | `/tmp/zen-case` + `gio`/`xdg-mime`, this session |
| F31 | Census of the *real* `/usr/share/applications` through our own parser (phase 4a, `TestParseAllSystemEntriesNoPanic`): **208 files, 208 parsed, 176 with no `MimeType=`** (F1 reconfirmed), **123 `NoDisplay=true`**, 0 with an absolute `Exec` that is missing, 1 relative-not-in-`$PATH`, 1 not-executable, 5 with no `Exec` at all, 0 quoted. So in the *system* set the dead-binary case is essentially absent — F20's real exposure is the **user** directory (portable binaries, AppImages, unmounted disks), which is exactly where our own writes land; the badge still matters, but it is not a mass of red in the Applications tab | phase 4a test output on this box |
| F33 | **Gio v0.10.1 is verified working on this box end to end**: the module links (X11+EGL headers/libs present, `Xcursor.h` included), and a test program rendered **3 frames through the real GPU path** on `DISPLAY=:0` (`ViewEvent` → `FrameEvent` → `e.Frame`). The API in the old §5.5 sketch was stale; the shape that compiles today: `w := new(app.Window)` + `w.Option(app.Title(...), app.Size(unit.Dp, unit.Dp))`, loop on `switch e := w.Event().(type)` with cases `app.ViewEvent`, `app.FrameEvent`, `app.DestroyEvent` (**no** `app.InitEvent`, **no** `range w.Events()`), `gtx := app.NewContext(&ops, e)` … `e.Frame(gtx.Ops)`, and **`material.NewTheme()` takes no arguments** (`gofont.Collection()` is gone); `text.NewShaper()` loads *system* fonts by default, which is how Thai `Name[th]` values will render. Before using any other Gio symbol, check it with `go doc gioui.org/...` against the module cache — the API moved a lot between 0.4 and 0.10 | smoke program run this session, `grep` of `gioui.org@v0.10.1` |
| F34 | **`encode == identity` is unreachable for `.desktop`, and that is fine.** Re-rendering all 208 real system entries canonically: **1 byte-identical** (`org.kde.kdialog.desktop`), **192 semantically identical**, the other 16 differing in exactly one soft class — `Keywords`/`Categories` missing the terminating `;` (10) and `MimeType` case/terminator normalisation such as `audio/AMR;` → `audio/amr;` (6). Zero keys added or lost. `desktop-file-validate` reports 0 errors on our output. The byte-exactness promise therefore belongs to `mimeapps.list` alone (a human-edited file); `.desktop` files are *semantic*-preserving, which is what the Q2 "edit in place" answer relies on | phase 4b `TestEncodeIdentity`, `TestValidateGeneratedAllFixtures` |
| F35 | **Real defect class found by 4b:** phase 4a's parser keeps only `[Desktop Entry]`, so a re-rendered entry **loses `[Desktop Action …]` groups while keeping `Actions=`** — an invalid entry, and a silent data loss on `Edit entry…`. `Alacritty.desktop`, `org.kde.konsole.desktop` etc. have them (4b proved it on Alacritty). Fix in step 4c: keep every group verbatim in `Entry` and re-emit it, and make `RenderEntry` refuse to drop a group it cannot represent | phase 4b report + `grep -l 'Desktop Action' /usr/share/applications` |
| F36 | `update-desktop-database` sorts the ids of one type by **filename** (created `zz aa mm gg` → emitted `aa;gg;mm;zz`), not by readdir order, and `RenderMIMECache` is **byte-identical** to its output on a scratch dir (158 B; multi-id types, a no-`MimeType` entry, a `NoDisplay` entry). So F19's "user ids first" is expressible only as our writer's explicit priority list, never as a scanning side effect | phase 4b `TestRenderMIMECacheMatchesTool` |
| F37 | `xdg-mime default <app> <type>` writes **only** `[Default Applications]`: given `text/x-zenorder=one;two` in `[Added Associations]`, setting `three` as default left that line byte-identical and appended `[Default Applications]` at end of file (measured twice, with `three` absent and with `two` already in the list). The `[Added Associations]` side effect is **GLib's** (`gio set … content-type::default-app`, F24), not `xdg-mime`'s ⇒ our `AddAssoc` option mirrors GLib, and its move-to-front ordering is our choice, not the DE's — chosen because the golden shows a just-defaulted id *not* at the head (`text/plain=kwrite;kate;`) | `/tmp/zen-order` + `xdg-mime`, this session |

**Measurement hygiene for this file (learned the expensive way):** every oracle experiment must (a) use entries with a *reachable* `Exec`, or F20 silently changes the answer; (b) build the environment with `env -i` / `env -u XDG_CURRENT_DESKTOP`, because an interactive Xfce shell leaks `XDG_CURRENT_DESKTOP=XFCE` into plain `env VAR=… cmd`; (c) name the type with a throwaway (`text/x-zen*`) so the real `~/.config` and `/usr/share` cannot answer for it.

---

## 3. Scope

**In v1:** list/search MIME types (by extension, type name, description, or a real file), show the **explicit** default + which file owns it + what a consumer would actually pick now, assign/unassign a default, edit `[Added Associations]`, register/edit/remove a user `.desktop` for an arbitrary binary (portable apps), regenerate the user `mimeinfo.cache` (and rebuild it on demand when the user drops a `.desktop` in by hand), optional Xfce helper for browser/mail roles, byte-preserving `mimeapps.list` edits, atomic writes, a preview of the exact bytes before anything is written, and an honest "what is effective now" line after it.

**Not in v1** (each is a separate, additive step later): CLI, undo journal, file watching, launching apps, "Open With" replacement, system-directory writes (needs root), `defaults.list` writes, per-app `Name[lang]` editing, icon theme inheritance beyond the fallback list, SVG rasterising (phase 2, deps cached), GSettings/dconf backends for GNOME/KDE, AppImage packaging.

---

## 4. Package layout — five internal packages, one binary

```mermaid
flowchart LR
  FS["/usr/share/mime, */applications, ~/.config, ~/.local/share"]
  XDG["internal/xdg<br/>base dirs · layer order · locale"]
  MIME["internal/mime<br/>globs · aliases · ancestry<br/>sniff · descriptions · role presets"]
  DESK["internal/desktop<br/>.desktop catalog + renderers · mimeinfo.cache<br/>icon index · Exec state · Xfce helpers"]
  MA["internal/mimeapps<br/>byte-exact registry doc · plan · preview<br/>ApplyAll = the module's only writer"]
  UI["internal/ui<br/>Gio: types tab · apps tab · dialogs"]
  CMD["cmd/zen-def/main.go"]
  FS---XDG---MIME
  XDG---DESK
  XDG---MA
  MIME-->DESK
  MIME-->MA
  DESK-->UI
  MA-->UI
  MIME-->UI
  XDG-->UI
  UI-->CMD
```

| Package | Owns | Files |
|---|---|---|
| `internal/xdg` | `$XDG_*` parsing, defaults, ordered layer/path tables, locale candidates, and what the desktop's own settings files say about light and dark | `xdg.go` `theme.go` |
| `internal/config` | the settings file: search order (binary dir → CWD → user dir, `portable.dat` stops it), the range of `zoom`/`scroll_speed`, the legal `theme` names (`ThemeProfiles`), atomic write-back | `config.go` |
| `internal/mime` | type→extension, extension→type, ancestry, alias, sniff, human descriptions, role→type presets | `db.go` `globs.go` `sniff.go` `descs.go` `roles.go` |
| `internal/desktop` | the app catalog (incl. `Exec` reachability), `.desktop`/`mimeinfo.cache`/Xfce-helper **byte rendering** (no IO), icon index | `entry.go` `catalog.go` `render.go` `icon.go` |
| `internal/mimeapps` | the registry document (load layers, merged view, plan, preview) **and the module's only file writer** (`Write`/`ApplyAll`, used for the registry, the cache, helper files — everything) | `doc.go` `layers.go` `plan.go` `apply.go` |
| `internal/ui` | everything Gio, all state, all dialogs, and the colour each theme name means (`appearance.go`, the only file with theme literals) | `layout.go` `model.go` `settings.go` `appearance.go` `scroll.go` `keys.go` `types.go` `apps.go` `entryops.go` `appmodel.go` `preview.go` `pathbrowser.go` `entrydialogs.go` `icons.go` |

**Why no shared `keyfile`:** `mimeapps.list` needs *byte-exact* re-emission (keep unknown lines, CR, blank lines, comments verbatim — `doc.go`); `.desktop` files are generated from scratch and only *read* with locale/escaping rules (`entry.go`). The two grammars differ (desktop: `[A-Za-z0-9-]` keys, `Name[lang]`, `\` continuations, `\s\t\n` escapes; registry: `key=value` where the key **is** a MIME type). Duplicating ~25 lines of `[Group]`/`k=v` scanning buys an honest contract on each side; a `keyfile`/`utils` package would hide it.

**Boundary rules**
* `os/exec` is banned in `internal/...` and `cmd/`. Enforced at build time: `no-exec-gate: test -z "$(go list -deps ./cmd/... ./internal/... | grep -x os/exec)"`.
* Only `internal/ui` imports `gioui.org`; only `internal/ui` may call `Plan`/`Apply`.
* Exactly one place mutates the user's registry: `internal/mimeapps/apply.go`. `internal/desktop` renders bytes and returns them; the UI assembles `[]mimeapps.Write` and calls `ApplyAll`. Gate: `grep -nE 'os\.(Create|OpenFile|WriteFile|Rename|Remove)\b' internal/*/*.go | grep -v _test.go` must list only `apply.go`. This buys a single atomic-write implementation, a single ordering rule and an honest multi-file receipt — the failure class all three competitors exhibit (F23).
* One second writer exists, and it is named in the gate: `internal/config/config.go` writes **zen-def's own settings**, which are not part of the user's registry document and gain nothing by sharing its ordering rule or its receipt. Its atomic write (temp + rename) is its own.
* Read order mirrors the reader's own precedence: user dir first, then `$XDG_DATA_DIRS` left to right (`MimeDirs`, `ApplicationsDirs`), because shared-mime-info and GLib both let the user's `~/.local/share/mime` win.
* No hardcoded paths: everything comes from `xdg.Env` (`/media/jang/...`, `/usr/share/...` appear nowhere in Go source).
* Reads are per-call; no global caches except the loaded `.desktop` catalog in the model.
* `gio`/`xdg-mime`/`update-desktop-database`/`desktop-file-validate` appear **only** in `*_test.go` (guard: `if _, err := exec.LookPath(...); err != nil { t.Skip(...) }`) and in the README's manual checklist.

---

## 5. Contracts (signatures + the rules that matter)

### 5.1 `internal/xdg`
```go
type Env struct {
    Home, ConfigHome, DataHome, CacheHome string   // spec defaults applied: ~/.config, ~/.local/share, ~/.cache
    Root string                                     // "" ⇒ the real filesystem; otherwise every path below is prefixed (F19–F22 tests, `ZENDEF_ROOT`)
    ConfigDirs, DataDirs []string                   // ordered, leftmost = highest precedence
    CurrentDesktop []string                          // split on ':'
    MenuPrefix     string                            // "xfce-"
    Locale         string                            // LANGUAGE > LC_ALL > LC_MESSAGES > LANG, cut to "th_TH"
}
func Load() Env                                     // never fails; unresolvable $HOME ⇒ Env.Valid()==false, UI shows a fatal banner
func (e Env) Valid() bool
func (e Env) RegistryLayers() []Layer               // ordered, highest first, MISSING FILES KEPT (provenance)
func (e Env) RegistryWriteTarget() string              // = $XDG_CONFIG_HOME/mimeapps.list, always (the implemented name; plan used to call it WriteRegistry)
func LoadUnder(root string) Env                        // same as Load, rooted: the whole app runs against a fixture filesystem
func (e Env) ShadowRegistries() []Shadow               // existing files from glob($ConfigHome/*-mimeapps.list); Wins=true only for the session desktop's own file, the rest are dormant (F22, corrected)
func (e Env) EffectiveWriteTargets() []string          // our file, plus any shadow that would beat it (so a plan can ask about it explicitly)
type Shadow struct{ Path, Desktop string; Wins bool; Why string }   // Wins = overrides our write for BOTH glib and xdg-mime
func (e Env) ApplicationsDirs() []Layer              // $DataHome/applications (LayerUserApps, writable) then each $DataDir/applications; no stat — callers glob
func (e Env) MimeDirs() []string                       // $DataHome/mime FIRST, then each $DataDir/mime (user overrides the system, as GLib does)
type Layer struct { Path string; Kind LayerKind; Writable bool }
type LayerKind uint8   // LayerShadowRegistry LayerUser LayerConfigDirs LayerLegacy LayerDataApps LayerDefaults LayerUserApps LayerSystemApps (implemented names)
```
Layer order for the registry, highest first (F15 as corrected by F22/F25/F26 — **leftmost wins everywhere, nothing is reversed**):
1. `$XDG_CONFIG_HOME/<lc(first token of XDG_CURRENT_DESKTOP)>-mimeapps.list` (F7, F22) → a layer **only when the variable is set and non-empty**; on this box that is `xfce-mimeapps.list`. Written only through the one opt-in confirmation (D16), because it beats our file for both consumers
2. `$XDG_CONFIG_HOME/mimeapps.list` → **the default and always-written target**
3. `$XDG_CONFIG_DIRS[i]/<prefix>mimeapps.list` then `$XDG_CONFIG_DIRS[i]/mimeapps.list`, `i` left to right (F25)
4. `$XDG_DATA_HOME/applications/mimeapps.list` (exists here, 0 B — F4)
5. `$XDG_DATA_HOME/applications/[<prefix>]defaults.list`, then `$XDG_DATA_DIRS[i]/applications/<prefix>defaults.list` and `…/defaults.list`, `i` left to right (F26; read with or without a section header, GLib needs one)
6. `$XDG_DATA_DIRS[i]/applications/mimeapps.list`, `i` left to right
   Dormant `*-mimeapps.list` files (another DE's shadow) are reported as a note, never as a layer (F22). Layers 3–6 are read-only; a missing file is normal, not an error. `mimeinfo.cache` (F10) is *not* a layer — it is the "who claims this type" index owned by `internal/desktop`.

### 5.2 `internal/mime`
```go
type Type string
func Load(e xdg.Env, x Extra) (*DB, Report)          // never fatal: Report tells which files were missing.
                                                      // `mime` must NOT import mimeapps/desktop (cycle, §4), so the caller seeds it:
                                                      //   type Extra struct{ RegistryKeys, AppTypes []Type }
                                                      // LoadStd(e) == Load(e, Extra{}) for callers that have nothing yet.
func (d *DB) FromName(name string) (Type, By, bool)   // last path element → literal, :cs, lower-cased ext, glob, pattern
func (d *DB) ExtensionsOf(t Type) []string
func (d *DB) All() []Entry                           // the UNIVERSE: types ∪ .desktop MimeType ∪ EVERY key of every registry layer ∪ builtinSchemes
func (d *DB) Normalize(t Type) Type                   // lowercase + trim; the ONLY comparison form (F23)
func (d *DB) Nickname(t Type) string                   // "pdf", "https link", "Plain text" — extension-first label, xdgctl's best UI idea
func (d *DB) Status(t Type) Status                     // Known · Alias · SchemeOnly · FromRegistryOnly · FromAppsOnly · UnknownToSystem
func (d *DB) Description(t Type) string              // "" until LoadDescriptions lands
func (d *DB) LoadDescriptions() error                // streaming pass over */mime/packages/*.xml (called from a goroutine)
func (d *DB) Ancestry(t Type) []Type                 // multi-parent, visited-set, depth ≤ 12
func (d *DB) Known(t Type) bool
func (d *DB) Search(q string, limit int) []Entry     // tiers, below
type By uint8   // ByGlob ByGlobCS ByLiteral ByPattern ByAlias ByContent ByExtensionless ByUnknown
func Sniff(path string) (Type, error)                // ≤ 8 KiB
```
`FromName` ladder (corrected in phase 3, oracle-verified): **collect every matching rule of every kind, then pick the best by `(weight desc, case-sensitive match first, earliest line)`** — do *not* return from the first ladder rung that answers. Reason: `a.tar.gz` has a `*.tar.gz` rule (weight 50) and a `*.gz` suffix hit, and both oracles answer `application/x-compressed-tar`; a rung-by-rung ladder that tried the `.gz` suffix first would return `application/gzip`. Same shape as the phase-2 matcher, so `FromName` delegates to it.
Dot-less names (`makefile`, `credits`, `notes~`) DO answer when a rule genuinely matches them (`text/x-makefile`, `application/x-trash` — measured); everything else with no match returns `ok=false`, never `application/octet-stream` (F23 lesson).
Alias inputs resolve to the target type (`By = ByAlias`); a name ending in `;` (a `MimeType=` list fragment handed to the lookup by mistake) is stripped before validation so it can never make a type disappear. If nothing matches, the caller sniffs the content (`ByContent`). Path patterns: `*` never spans `/`; measured, this box's `globs2` has **zero** patterns containing `/`, so basename matching is complete here (path-aware branch kept for `*/dir`-style rules).

Portability ladder, because "all distros" means some box without shared-mime-info (checked in `Load`, surfaced as a banner): `globs2` → `globs` (legacy `type:pattern`) → `builtinExts` (≈52: `txt png jpg jpeg gif pdf zip tar gz desktop so html …`) → sniff-only. `types` missing ⇒ universe = `.desktop` MimeType ∪ registry keys ∪ `builtinSchemes`. Note `mime.cache` and `treemagic` also exist on this box (F28); we parse the text files only, so a stale compiled cache cannot corrupt our answer — but our answer can differ from GLib's if a distro ships a cache newer than the flat files.

Three rules learned the hard way by others (F23, and selectdefaultapplication shipping without browser support):
* **Never validate a type away.** A syntactically valid `type/subtype` that shared-mime-info does not know is *writable and displayable* (`Status: UnknownToSystem`, labelled "not in the system database", not rejected). `x-scheme-handler/*` is exactly this case (F9): selectdefaultapplication passed each declared type through `QMimeDatabase::isValid()` and silently lost every browser association. Same for lookups: an unknown extension returns `ok=false`, **not** `application/octet-stream` (xdgctl guesses octet-stream from a typo and the user then associates the wrong type).
* **Compare lowercase, write lowercase, never re-case a line we did not touch** (`Normalize`); the universe is deduplicated by the normalised form.
* Keys that exist only in `[Default Applications]` are first-class rows (unsettable, editable) — Mimic's list was app-derived and orphaned defaults became unfixable (F23).

Universe must include what is *not* in the DB (F9): `builtinSchemes` — phase 2 shipped 17 (`http https ftp irc magnet mailto webcal whatsapp slack discord signal telegram matrix thunderbird vscode code reserved`); extend the list with `tel sms call geo trash` so the real `x-scheme-handler/trash` key found in this box's `mimeapps.list` (F29) gets a label, and keep it one deduplicated list constant. Types found only in the registry or in `.desktop` files are shown with their raw name and a "(installed)" marker.

`Search` tiers (no fuzzy magic): 0 exact type/description · 1 type prefix · 2 extension prefix (`conf`→`.conf`) · 3 description-word prefix · 4 substring; sort by `(tier, len(type), type)`; a query that starts with `/` or `~` is handled by the caller as a file path, not here.

Sniff ladder — eight branches, **each row below measured against both oracles this session (F30)**, nothing invented:
`empty → application/x-zerosize` · `#! → text/x-shellscript` · magic: `%PDF- → application/pdf` · `PK\x03\x04 → application/zip` · `\x1f\x8b → application/gzip` · `BZh → application/x-bzip2` · `\x28\xb5\x2f\xfd → application/zstd` · `\x7fELF → application/x-executable` · `<?xml → application/xml` · `NUL or a C0 control byte → application/octet-stream` · else `text/plain` (`ByContent`).
Four corrections to the previous version of this list, all from measurement: invalid UTF-8 **alone** is `text/plain`, not `application/octet-stream`; the ELF branch is `x-executable`, not `x-sharedlib` (`libGL.so.1` is sharedlib because of the `*.so.[0-9]*` glob at weight 60, never from content — `/usr/bin/true` is the same `ET_DYN`); XML is `application/xml` (`text/xml` is its alias, so this is also an alias-resolution test case); gzip/zstd/bzip2 were missing.
`/usr/share/mime/magic` is a 4774-line `[weight:type]` rule file and we still do **not** parse it in v1: the ladder above covers every case in our tests, xz/Matroska/etc. answer `application/octet-stream` from the oracles anyway, and a real parser is phase-2 work with its own golden table.
Display always says *how* the type was found ("from content: looks like plain text") and every type shown is changeable before saving (F5).

### 5.3 `internal/desktop`
```go
type App struct {
    ID, Name, Comment, Icon string          // Icon = raw value (theme name OR absolute path, F13/F14)
    Exec, Categories string
    Mimes []mime.Type                       // may be empty — 176/208 (F1)
    NoDisplay, Hidden, Terminal bool
    Origin xdg.LayerKind                    // same ID in the user dir REPLACES the system one (no merge)
    SourcePath, LaunchTarget string         // LaunchTarget = Argv0 of Exec, for display
    ExecState ExecState                      // F20: GLib silently discards an app whose binary is missing; we list it and say so
    IconFile string                          // resolved PNG (SVG in phase 2); "" ⇒ letter badge
}
type ExecState uint8   // ExecOK · ExecMissing(abs path) · ExecNotExecutable · ExecRelativeNotFound(in $PATH) · ExecNoKey
func Catalog(e xdg.Env) ([]*App, Report)   // only glob("*.desktop") — the dir also holds mimeinfo.cache/intent.cache/mimeapps.list.
                                           // Filters NOTHING OUT that a naive tool would: NoDisplay, Hidden, and dead-Exec apps are kept,
                                           // flagged (ExecState, Hidden) and sorted last — GLib hides them and "my app vanished" becomes a bug report (F20)
func (a *App) Claims(t mime.Type) bool
func (a *App) HandlesFiles() bool          // Exec has %f|%F|%u|%U|%d|%D|%n|%i
func (a *App) HandlesURLs() bool           // Exec has %u|%U

type Entry struct { ID string; Name, Exec, Icon string; Mimes []mime.Type; Categories []string; Terminal, NoDisplay bool; Hidden bool }
func ReadEntry(path string) (Entry, error)
func RenderEntry(e Entry) ([]byte, error)               // canonical, spec-valid bytes; validates id ^[A-Za-z0-9._-]+\.desktop$; NO IO
func SuggestID(binary string) string                    // basename → "firefox" ; collisions ⇒ "firefox-portable.desktop"
func GuessIcon(binary string) []string                  // F13: <dir>/chrome/icons/default/default{256,128}.png,
                                                       // <dir>/browser/chrome/icons/default/…, <dir>/icons/*.png,
                                                       // <dir>/<name>.{png,ico}, then theme name "<name>"
func RenderMIMECache(dir string) ([]byte, error)         // F10/F19: [MIME Cache], one `type=id;id;` per line, byte-sorted by type, user ids first
func CacheStale(dir string) (missing []mime.Type, ok bool) // .desktop entries whose types are absent from mimeinfo.cache ⇒ drives "Rebuild desktop database"
func NewIconIndex(e xdg.Env) *IconIndex                  // ONE ReadDir pass over pixmaps + hicolor + <theme> PNG dirs (breeze-dark: 19905 svg / 0 png, F14),
                                                         // lowercase name→path map, built in a goroutine. Per-row `stat()` storms are
                                                         // selectdefaultapplication's startup problem (they preloaded the entire theme to dodge it)
func (ix *IconIndex) Get(name string, px int) string      // absolute path → itself; else index hit; "" ⇒ letter badge
func RenderXfceHelper(e xdg.Env, category, id, execWithParam, execPlain, icon, name string) ([]byte, error)
                                                         // F11 helper-file bytes, no IO; the helpers.rc *line* goes through mimeapps.PatchKV
```
Exec field codes are decided by role and are the reason wizard output differs from a hand-written file: **URL roles (browser, mail) ⇒ `%u`; file roles ⇒ `%F`**. If a chosen existing app's `Exec` lacks `%u`/`%U` and we are about to make it the default for an `x-scheme-handler/*`, the preview says so and offers to add `%u` to the local copy of the entry — a default that cannot receive the URL is the failure mode where "the tool wrote the file and links still don't open". Binary paths containing spaces are quoted per the spec's quoting rules. `TryExec` and `StartupNotify` are omitted unless the source entry had them.

**Implemented shape (phase 4a).** `ReadEntry(path)` + rooted `ReadEntryIn(e, path)`; `Entry` keeps every key in `Keys` (unescaped for string kinds), locale variants in `Localized`, complaints in `Problems` — so the editor in Q2/Q3 can round-trip without losing `X-` keys. `App` adds `Argv0`, `ExecQuoted`, `ExecProblem`, `Siblings`, `Origin`, `LaunchTarget`; `CatalogRank()` is the sort bucket (0 visible+`ExecOK`, 1 visible+damaged, 2 `NoDisplay`/`Hidden`), `ByBinary` groups ids sharing an `Argv0` **for display only** (a competitor grouped by `Exec` and got duplicate rows). `Report{Files, Parsed, Skipped []SkippedEntry, Notes}`. Under a rooted `Env`, absolute `Exec` targets are re-rooted (F32).

**Implemented shape (phase 4b).** Renderers take the `Env` so `ZENDEF_ROOT` works: `RenderMIMECache(e, dir, ids)`, `CacheStale(e, dir)`, `GuessIcon(e, binary)`; `CacheStale`'s bool means *stale* (a rebuild would change bytes), `false` with an unreadable dir. `BuildExec(binary, args) string` is the only place that quotes a binary path containing spaces — **the wizard must compose `Exec` with it** (F34: once binary and args are one unquoted string the split is unrecoverable). `RenderEntry` omits `Terminal`/`NoDisplay`/`Hidden` unless true or present in the source, so a fresh entry has no `Terminal=false` line (F34; §1's illustrative snippet predates that rule). Golden `testdata/golden-firefox-entry.desktop` holds `@ROOT@` for the icon path so it survives a moved checkout. `RenderXfceHelper` is byte-identical to `testdata/reference-xfce-helper.desktop` (`Name=`, `X-XFCE-Commands`, `X-XFCE-CommandsWithParameter`, `Encoding=`; there is **no** `X-XFCE-Name`/`X-XFCE-Exec` — those keys do not exist). Known gap: `[Desktop Action …]` groups (F35), fixed in step 4c.
Icon: `NewIconIndex` = one `ReadDir` per dir (16 dirs), `Get` is a map lookup (200 000 calls in 10.5 ms), PNG-only in v1 (F14), safe to build in a goroutine (`TestIconIndexConcurrent`, `-race`).

### 5.4 `internal/mimeapps`
```go
type Doc struct {                                  // the byte-exact document (this is the "keyfile" of v1)
    Path string; Mode fs.FileMode; hash [32]byte
    lines []line                                    // {raw string; group string; kind kind} — NOTHING is dropped
    dirty bool
}
func Load(path string) (*Doc, error)
func (d *Doc) Encode() []byte                       // MUST be byte-identity when !dirty (asserted over the live file + all 208 system .desktop-style quirks)
func (d *Doc) Value(group, typ string) (string, bool)      // raw value, e.g. "a.desktop;b.desktop;" (F8)
func (d *Doc) Set(group, typ, value string)               // replace in place (F12); else append to end of group; else create group after one blank line
func (d *Doc) Delete(group, typ string) bool              // removes the line, keeps its blank line
func (d *Doc) AppendList(group, typ, id string) bool      // add-or-merge a ";"-list member for [Added Associations]
func (d *Doc) Groups() []string

type Owner struct{ Path string; Kind xdg.LayerKind; Ours bool }   // Ours = this tool writes that file
type View struct{
    Default  map[mime.Type]Value   // EXPLICIT defaults only — a line a file actually contains
    Added    map[mime.Type][]string // ";"-lists, lossless (F8)
    Implicit map[mime.Type]string   // what a consumer picks with nothing set (first live id in cache order) — shown, NEVER written (F21)
    Sources  map[mime.Type]Owner
}
type Value struct{ IDs []string; Raw string; Owner Owner }        // LOSSLESS for ";-lists" (F8)
func Merge(e xdg.Env) (*View, error)   // first hit wins per type, key compared NORMALISED (F23);
                                       // no parent inheritance (verified: neither oracle inherits);
                                       // filters nothing out: an id with a dead Exec is still the explicit default (F20)

type Write struct{ Path string; Bytes []byte; Mode fs.FileMode }   // Mode 0 ⇒ keep the current mode, else 0600 for a new file
type Op struct{ Path, Group, Key, Old, New string; Kind OpKind }   // OpSet OpAddList OpDelete
type Warning struct{ Code, Msg string; Fixable bool }               // SHADOWED · EXEC_MISSING · NOT_IN_DB · TRUNCATED_LIST · NO_FIELD_CODE
type Plan struct{ Writes []Write; Ops []Op; Preview string; Warnings []Warning }
func PlanSetDefault(e xdg.Env, d *Doc, t mime.Type, id string, addAssoc bool) (*Plan, error)
func PlanUnsetDefault(e xdg.Env, d *Doc, t mime.Type) (*Plan, error)
func (p *Plan) IsNoop() bool             // compares NORMALISED values ⇒ "already correct" produces ZERO writes (Mimic wrote a guessed default on Apply)
type Receipt struct{ Written, Skipped []string; Explicit, Implicit string; Notes []string }
func Apply(p *Plan) (Receipt, error)                    // = ApplyAll(p.Writes) + verify
func ApplyAll(ws []Write) (Receipt, error)              // THE module's only disk mutation; ordered; stops at the first failing file
func PatchKV(path, key, value string) (Write, error)     // byte-exact doc for non-registry k=v files (helpers.rc), so no second INI writer anywhere
```
`ApplyAll`, per file, in the order given: re-read; if the bytes changed since planning (`sha256` mismatch) ⇒ error naming the file and **write nothing further**; `MkdirAll(dir,0700)`; if the path is a symlink, write *through* the realpath (F12, dotfiles repos — `xdg-mime` and GLib both do this, Mimic replaced it with a regular file and lost the edit); `O_CREATE|O_EXCL` temp **in the same directory** named `.name.zen-def.tmp` (a leading dot keeps it out of every `*.desktop` / `*.list` glob), write, `Sync`, `Chmod` to the **original mode**, else `0600` for a new file (GLib uses 0600, `xdg-mime` leaves 0644 — we preserve and never widen, F3), `Rename`, then `open(dir)`+`Sync`.

`Plan` orders its `Writes` by increasing commitment so a mid-way failure is finishable, not confusing: `.desktop` → `mimeinfo.cache` → `mimeapps.list` → `helpers.rc`/helper file. Failing at the first leaves the system untouched; failing at the third leaves an app that is registered and simply not yet the default.

Then **verify, don't assume** (`Apply`) — re-`Merge` and fill `Receipt.Explicit` (the value, and the file that now owns it) plus `Receipt.Implicit`. If `Explicit` is not what we just wrote, the status line says so and names the reason: a shadow file won (F22), or a lower layer re-appeared after an unset. If the app we just made default has an `Exec` we could not reach, warn that GLib will ignore it and open something else (F20). The UI reports the outcome, never the intent.

Divergences from `xdg-mime`, deliberate and documented (F12): we keep blank lines and comment lines exactly; we do not touch the file if the normalised value is already right; we never change the mode of an existing file.
A write touches **only the types in the plan** — browsing, viewing a checkbox, or unchecking a suggested type must never delete a default the user did not set (selectdefaultapplication deleted the third-party default for every type in an app's list that the user unchecked, `widget.cpp:384-387`). Deleting the last entry of a section must remove the line, not no-op (F23). Replacing a multi-value default lists the dropped ids in the preview as a `TRUNCATED_LIST` warning, and keeps the previous app in `[Added Associations]` (what GLib's own setter does, F24) so it stays one click away in the Open With menu.
`Unset` in v1 = delete the key from `~/.config/mimeapps.list` only, then re-merge and print the honest result ("now inherits Kate from /usr/share/applications/defaults.list"). We do **not** write `!` (it does not clear — F8). When a `*-mimeapps.list` shadow owns the type (F22), the preview gains one checkbox: *also write this line to `xfce-mimeapps.list`* — off by default, one line, same byte-exact patcher, and it is what makes "Firefox is now my browser" true rather than mostly true.
Multi-value defaults are preserved on untouched lines and rewritten as `a.desktop;` when we set them; a single-value write of a previously multi-valued key is a visible, listed change in the preview.

Roles (`internal/mime/roles.go`) — the "Common tasks" strip, each a fixed type set so one click does the whole job:

| Role | Types | Category hint | Field code |
|---|---|---|---|
| Web browser | `x-scheme-handler/http`, `x-scheme-handler/https`, `text/html`, `application/xhtml+xml`, `application/xml` | `WebBrowser` | `%u` |
| Email | `x-scheme-handler/mailto`, `text/rfc822-headers` | `Email` | `%u` |
| Text editor | `text/plain` | `TextEditor` | `%F` |
| Files | `inode/directory`, `x-scheme-handler/trash` | `FileManager` | `%F` |
| Terminal | `x-scheme-handler/term` | `TerminalEmulator` | — |
| Images | `image/png`, `image/jpeg` | `Viewer;Graphics` | `%F` |
| PDF | `application/pdf` | `Viewer` | `%F` |
| Video | `video/matroska`, `video/mp4` | `AudioVideo` | `%F` |

The shipped table has grown past this list: twelve rows now — the eight above plus **Calendar**, **Code**, **Audio** and **Archives** (`mime.DefaultRoles()`) — and the bundles name the modern canonical spellings, `application/xml` and `video/matroska` rather than `text/xml` and `video/x-matroska`; `mime.DB.Canonical` adapts the key to the running system's aliases, so a box where the old spelling is still canonical matches too. The receipt's headline type for the browser bundle is `x-scheme-handler/https` (`RoleDef.Headline`), not the row's first type.

### 5.5 `internal/ui`
```go
type Model struct {                                  // plain data; mutated only on the event goroutine
    env xdg.Env; db *mime.DB; apps []*desktop.App; view *mimeapps.View; report mime.Report
    tab Tab; query string; rows []mime.Entry; sel int
    detail *Detail                                    // type + default + sources + candidates
    pickedApp int; plan *mimeapps.Plan; dialog Dialog; status StatusLine; busy bool
}
func New(g *app.App, m Model) *UI
func (u *UI) Loop() error                            // for e := range u.win.Events()
```

**Corrected against the real v0.10 API (F33):** the entry point is `app.NewWindow()`/`new(app.Window)` with `w.Option(...)`, and the loop is
`for { switch e := w.Event().(type) { case app.ViewEvent: … case app.FrameEvent: gtx := app.NewContext(&u.ops, e); …; e.Frame(gtx.Ops); case app.DestroyEvent: return nil } }`.
There is no `*app.App` parameter and no `range w.Events()`. `material.NewTheme()` takes no args; `text.Shaper` reads system fonts, so Thai names render.

Concurrency contract (three rules, no more): **all** state is touched on the loop goroutine; the two slow calls (`Catalog`, `LoadDescriptions`) run once at startup in a goroutine that posts to `chan Msg` (cap 32) drained at the top of every frame, and every send is `select`-guarded on a `context.Context` cancelled at `SystemEvent{Destroyed}`; writes (`Apply`) happen inline in the click handler — they are one small file rewrite and the window is meant to block for it. A dropped message is never a stuck dialog: cap-1 + `select{default}` on the "open dialog" intent so a double click cannot queue two previews.

Screens:
* **Types tab** — search field (extension / type / description / absolute path; also matches a desktop id or an `Exec` basename, Mimic lesson). Row: `icon · nickname ("PDF", "https link") · full type · explicit default · owner badge`; customised rows pinned on top. Detail pane: description, extensions, `Detected from: content` when a path was typed, **explicit default + the file that owns it**, and when nothing is set the line reads `no default set — would open with X (implicit)` and the radio list starts on *nothing selected* (F21; Mimic pre-ticked a guess and Apply wrote it). `[Added Associations]` chips; candidate order: **role hint** → **declares this type** → rest alphabetical, with `NoDisplay` / dead-`Exec` apps kept, labelled, and last. Each candidate prints its `.desktop` path (xdgctl's "FILE" column). Footer: "Writes one line to ~/.config/mimeapps.list".
* **Common tasks strip** (top of Types tab) — the roles of the table (twelve shipped, all configurable); each opens the picker and, on save, plans all of that role's types in one preview. The buttons flow onto as many rows as the window width asks for.
* **Applications tab** — every installed app (`Name`, `id`, origin badge *user/system*, `MimeType` count, `Exec` target, `Exec` state badge: `binary not found` / `not executable` / `no %f or %u`, and "another entry points at this binary" when two ids share Argv0 — the `firefox`/`firefox-wayland` case, grouped by display only, keyed by id). Buttons: `Register portable app…`, `Edit entry…`, `Remove local entry`, `Reveal path`, and `Rebuild desktop database`, which is enabled whenever `CacheStale` reports entries missing from `mimeinfo.cache` (F19) — because users drop `.desktop` files in by hand, which is exactly what xdgctl's README tells its users to do manually.
* **Register wizard** (4 steps, one dialog, `Back/Next/Cancel`, never writes until the last button):
  1. Binary: text field + *Browse* (own `pathbrowser`: `os.ReadDir` + filter + Up/Home, F17) + `Paste` from clipboard; validates existence and the executable bit; suggests an ID and warns on collision with an existing system entry.
  2. Name + icon: name defaults to a de-dasherised basename; icon = `GuessIcon` candidates as thumbnails, plus "theme name" field, plus "no icon".
  3. Types: role checkboxes (pre-ticked from the guessed category; browser pre-ticked for a name containing firefox/chrome/brave…) + free-text "other types" field.
  4. Preview + Apply: the exact `.desktop` bytes, the exact `mimeapps.list` diff, a `…plus write the Xfce helper for Web browser` checkbox (shown only when `XDG_CURRENT_DESKTOP` contains `XFCE`, F11) and a `regenerate mimeinfo.cache` line.
* **Preview dialog** for everything else — the unified diff plus a plain-English sentence: "Set Firefox (Portable) as the default for HTTPS links, HTTP links and web pages. Files written: 3."
* **After Apply** — status line from the receipt, not from the intent: `Done — 3 files written. x-scheme-handler/https → firefox.desktop (explicit, ~/.config/mimeapps.list)`. Variants that must exist: partial (`Stopped at mimeinfo.cache: permission denied — firefox.desktop was written, the default was NOT set`), shadowed (`Written, but xfce-mimeapps.list still wins for this type — [Write there too]`), and unreachable (`Set, but GLib will ignore it: /media/…/firefox is not readable right now`, F20). Errors always carry the `os` error text and the path — every competitor we studied printed a generic failure or nothing at all (F23).
* **Banner area** — non-fatal notes: a shadow file exists and which types it owns (F22), "N installed entries are missing from the desktop database — [Rebuild]" (F19), "shared-mime-info not found — extension lookup is limited", "descriptions still loading".
* **Banner area** — non-fatal notes: "`~/.config/xfce-mimeapps.list` exists and overrides your choices (F7)", "shared-mime-info not found — extension lookup is limited", "descriptions still loading".

---

## 6. Build steps (each ends with a green `go test ./...`)

| # | Step | Files | Done when |
|---|---|---|---|
| 0 | Module, Makefile, fixtures | `go.mod`, `Makefile`, `testdata/` | `go build ./...`; `make no-exec-gate` green; fixtures from §7 in place |
| 1 | XDG env + layer table | `internal/xdg/*` — **done** | `TestLayerOrderGolden` (every layer, exact order), `TestSpecDefaultsWhenUnset`, `TestShadowIsALayerOnlyWhenSessionDesktopSet` (table: unset / empty / `XFCE` / `GNOME` with and without the file — F22), `TestDormantShadowsReportedNotLayered`, `TestConfigDirsLeftmostWins` (F25), `TestDefaultsListPathsAndPrefix` (F26), `TestMimeDirsUserFirst`, `TestApplicationsDirsUserFirst`, `TestLoadUnderRootPrefixesEverything`, `TestNoHomeIsNotFatal` |
| 2 | MIME db: parse, universe, globs, search | `internal/mime/{db,globs}.go` — **done** | `TestGlobs2CaseFlagDotC` (oracle-backed, F27: `prog.c`→`text/x-csrc`, `prog.C`→`text/x-c++src`; `:cs` beats line order), `TestTieBreakEarliestLine` (real tie is `a.3ds` → `application/x-nintendo-3ds-rom` over `image/x-3ds`, F28), `TestOddGlobs` (`libfoo.so.1`, `README,v`, `notes~`, `meson.build`, `z.JPG` with no `*.JPG` on disk), `TestUniverseIncludesSchemes` (F9), `TestUniverseIncludesRegistryKeys` (every key of every registry layer, incl. one that exists **only** in `[Default Applications]` — F23; real witness on this box: `x-scheme-handler/trash`, F29), `TestNormalizeComparesLowercaseOnly`, `TestUnknownTypeIsStillDisplayable`, `TestNicknameAndStatusKinds`, `TestSearchTieringTopTen` (measured: 10 000 calls 20 ms, 2 µs avg), `TestAncestryCycleGuard`, `TestMissingGlobs2FallsBack`, `TestDescriptionsStreamedOnce` + `TestDescriptionsRaceWithReads` (`-race`) |
| 3 | MIME lookup by name and by file, sniff, roles | `internal/mime/{lookup,sniff,roles}.go`, `oracle_test.go` — **done** | `TestFooConfByContent` (the four fixtures → `text/plain`, `text/x-shellscript`, `application/x-zerosize`, `application/octet-stream`, all **without** a `*.conf` glob existing — F5), `TestExtensionFirstThenMagic`, `TestPatternsDotConfAndSlashGhosts` (invariant: a `*` in a glob never spans `/`; measured on this box: **zero** of the 1519 `globs2` patterns contain `/`, so basename-only matching is complete here — but the spec allows `*/dir` style rules, so keep the path-aware branch and test it with a synthetic rule; `foo.in` is `text/plain`), `TestGlobs2CaseFlagHonoured`, `TestUTF8AndZeroSizeShortcuts`, `TestUnknownExtIsNotOctetStream`, `TestAliasUnifiesBothSpellings`, `TestTrailingSemicolonInMimeTypeIsIgnored`, `TestRoleOfSchemeHandler` (`x-scheme-handler/https`→WebBrowser, `mailto`→MailReader), `TestRoleWantsURLs` (⇒ the wizard must demand `%u`), `TestAncestryInheritanceNotAppliedButListed` |
| 4a | `.desktop` read side: entry parser + catalog | `internal/desktop/{entry,catalog}.go`, `testdata/apps/` — **done** | `TestReadEntryLocaleSelection` (`Name[th]` chosen per `LocaleCandidates`, untranslated value never lost), `TestReadEntryStringEscapesAndGroups`, `TestMimeTypeTrailingSemicolonNotAType`, `TestReadEntrySpecDefaultsAndRecordedProblems`, `TestGlobOnlyDotDesktop` (skips `mimeinfo.cache`, `intent.cache`, `mimeapps.list`, a directory named `*.desktop`), `TestUserEntryShadowsSystemByID` (user replaces, no field merge), `TestExecStateClassification` (absolute-missing / relative-found / relative-missing / not-executable / no-key, through `ResolvePath` + rooted `$PATH`), `TestQuotedExecArgv0`, `TestFlatpakExecKeepsAppIDVisible`, `TestCatalogKeepsDeadAndHiddenAppsWithBadges` (+ rank order + `Siblings`), `TestHandlesFilesAndURLs`, `TestParseAllSystemEntriesNoPanic` (F31 census) |
| 4b | `.desktop` write side: renderers + icon index | `internal/desktop/{render,icon}.go` — **done** (F33, F34; one gap → 4c) | `TestRenderEntry` == `testdata/golden-firefox-entry.desktop`, `TestEncodeIdentity` over **all 208** system files (re-render our parse of each; assert the *semantic* set of keys is identical and the byte diff is only key order/locale choice — report how many differ byte-for-byte), `TestRenderMIMECacheMatchesTool` (scratch dir + real `update-desktop-database`, byte-compare, skip if absent), `TestValidateGeneratedAllFixtures` (`desktop-file-validate` on our output, skip if absent), `TestCacheStaleSeesHandWrittenEntryInvisibleToGlib` (F19, assert before and after), `TestRenderXfceHelperBytes` (== `testdata/reference-xfce-helper.desktop` shape, F11), `TestIDValidation` (`../evil.desktop`, empty, spaces ⇒ error), `TestExecQuotingSpaces`, `TestIconIndexSinglePassAndO1`, `TestGuessIconOnPortableLayouts` (F13 fixtures), `TestIconIndexIgnoresSVGInV1` (F14) |
| 4c | Preserve non-`[Desktop Entry]` groups (F35) | `internal/desktop/{entry,render}.go` — **done** (11 real entries have actions, 33 groups, all round-trip; render is a fixed point for all 208) | `TestRoundTripKeepsDesktopActions`, `TestRenderEntryRefusesUnrepresentableGroup`, `TestEncodeIdentityNoLongerLosesGroups`, `TestExtraGroupValuesAreReEmittedRaw`, `TestValidateGeneratedAlacrittyNoRegression` (0 errors before and after) |
| 5 | Registry doc + plan + apply | `internal/mimeapps/*` — **done** (52 tests, `TestEncodeIdentity` byte-exact on the 805 B golden, `TestInteropXdgMimeAgrees` run against the real `xdg-mime`) | see §6 step 5 row above |
| 6 | Gio shell + Types tab + assign flow | `cmd/zen-def`, `internal/ui/{model,types,preview,icons,layout}.go` — **done** (25 model tests; live-run defects fixed: rows were not clickable, missing `paint.PaintOp`, list swallowed the detail pane) | window opens, real icons and letter badges, search incl. absolute paths, nothing pre-selected (F21), receipt-backed status line |
| 7 | Applications tab + wizard + roles + Xfce helper + packaging | `internal/ui/{appmodel,entryops,apps,pathbrowser,entrydialogs}.go`, `testdata/root-fixture/`, `packaging/`, `README.md` — **done**, then **reviewed**: 3 HIGH + 4 MED findings, all fixed with regression tests in `internal/ui/review_test.go` | `TestStoryT1PortableBrowserEndToEnd` (9 sub-tests: `gio`, `xdg-mime`, `desktop-file-validate`, `update-desktop-database`), `TestStoryT1With/WithoutTheXfceHelper` (`xdg-settings`), role strip, edit-in-place, removal of a shadow-owned default |

**Status: phases 0–7 complete, then reviewed.** 193 tests pass (`go test ./internal/... -count=1`), `-race` clean, both gates green, `bin/zen-def` builds and renders on X11, `desktop-file-validate packaging/zen-def.desktop` is clean. `TestStoryT1PortableBrowserEndToEnd` reproduces §1 end to end in a scratch `$HOME` against the real `gio`, `xdg-mime`, `desktop-file-validate`, `update-desktop-database` and `xdg-settings`. A review pass (phases 4c+7) found 3 HIGH / 4 MED issues — a `mimeinfo.cache` that kept types an entry no longer declared, an id typed after the binary that overwrote a hand-made entry instead of editing it, a removal that promised to unset shadow-owned defaults, plus the nil-plan panic, the unreachable D9 checkbox, the non-modal dialogs and the per-frame `widget.Bool`; each is fixed with a named regression test in `internal/ui/review_test.go`.

`Makefile`: `build` (`bin/zen-def`), `test`, `vet`, `no-exec-gate`, `single-writer-gate` (grep of §4), `interop` (skips missing tools), `demo-rooted Root=<dir>` (`ZENDEF_ROOT=…` ⇒ the real app over a fixture tree, safe for screenshots and for T1 rehearsal) and `demo-scratch` (`HOME=$(shell mktemp -d)` ⇒ real `/usr/share`, disposable registry, so testing T1 can never touch `~/.config/mimeapps.list`).

---

## 7. Verification

* **Unit tests** (`go test ./...`) are the headless replacement for the deleted CLI. Any behaviour that would have been `zend get` is a test asserting a returned value.
* **Fixtures** (`testdata/`, all captured from the live box so they are not invented):
  `golden-mimeapps-firefox.list` (805 B — the exact end state of T1) · `reference-firefox.desktop` (the hand-made entry we must be able to *edit*, Q2) · `golden-firefox-entry.desktop` (what the renderer emits) · `reference-xfce-helper.desktop` · `golden-mimeinfo-user.cache` · `fdo-mini/{types,globs2,aliases,subclasses,packages/fdo-mini.xml}` (**exists**, phase 2: real bytes excerpted from 2.5.1 + lines marked `[historical]`/`[added]`, F28) · `fdo-mini-legacy/globs` (the no-`globs2` fallback) · still to make: `mimeapps-empty.list`, `-crlf`, `-nolastnl`, `-comments`, `-multi-value`, `-unknown-group`, `-mixed-case-keys` (`text/HTML` beside `text/html`, F23), `-orphan-default` (type in `[Default Applications]` only), `-inline-comment` (must never become a bogus id, F23) · `conf/{plain,sheb,binary,empty}.conf` · `apps/` (kate, cartes-geo-handler quoting, Alacritty no-field-code, no-`Exec`, **dead-`Exec` portable**, `Hidden=true` shadow, `mimeinfo.cache`) · `root-fixture/` (below).
* **Test-only oracles, and an explicit agreement/divergence split.** `*_test.go`, `t.Skip` when a tool is missing, always under `env -i HOME=$scratch` (or `LoadUnder`). They must agree with us on: an **explicit** default written by us (`xdg-mime query default`, `gio mime`), the bytes of `mimeinfo.cache` vs `update-desktop-database`, and our generated entries vs `desktop-file-validate`. They are *expected* to disagree with us on the two documented places, and the tests assert that too, so a future "fix" cannot quietly reintroduce them: `Implicit` when nothing is set (F21) and the visibility of an app with an unreachable `Exec` (F20). Runtime code never gains `os/exec`.
* **Fixture root** `testdata/root-fixture/`: a complete fake `$HOME`+`/usr/share` tree (mime db excerpt, system + user `.desktop`s incl. a dead-`Exec` one, a `xfce-mimeapps.list` shadow, `mimeinfo.cache`, `helpers.rc`), used by `ZENDEF_ROOT` runs, UI screenshots and the step-7 demo. Everything above that is "verified on this host" is reproducible against it.
* **Manual acceptance checklist** (README, run once after step 7): `gio info file.conf` · `gio mime text/plain` · `xdg-settings get default-web-browser` · `gio open https://example.com` · Thunar right-click → Open With shows the new entry. Remember `gio mime <path>` is broken here (F18) — do not chase it.

---

## 8. Decisions

| ID | Decision | Rejected alternative | Why |
|---|---|---|---|
| D1 | Registry edited as a document: any app ↔ any type | filter candidates by `MimeType=` (what `xfce4-mime-settings` does) | F1 — 32/208; the filter *is* the Xfce pain |
| D2 | Own pure-Go resolver over the flat MIME files | `os/exec` `gio info`/`xdg-mime query filetype` | requirement; also `xdg-mime` itself shells out to `gio` and `gio mime <path>` is broken here (F18) |
| D3 | One package per domain object, five total; `.desktop` and `mimeapps.list` parsers kept separate | shared `internal/keyfile` | different contracts (byte-exact vs generated); avoids a `utils`-style catch-all |
| D4 | GUI-only binary; Go tests + test-only oracles as the harness | ship `zend` too | the app is the product; the CLI was ceremony |
| D5 | Write `~/.config/mimeapps.list`; the shadow file is read always and written only behind a per-change confirmation | silently writing both, or a `--into` target, or (previous D8) warn-only | duplicating state across two files creates drift no oracle can explain, but warn-only is not enough once the shadow *wins* (F22, D16) |
| D6 | `mimeapps.list` edit = in-place line replacement, everything else byte-identical | re-render the document | xdg-mime's own behaviour minus its blank-line churn (F12); least surprising to other tools |
| D7 | Regenerate the **user** `mimeinfo.cache` ourselves | require/`exec` `update-desktop-database`; or ignore the cache | F10: `xdg-mime` reads it, so skipping it hides the app we just registered; system dirs need root and stay untouched |
| D8 | Xfce helper write is an explicit checkbox in the wizard | always, or never | it is what "default web browser" means to `xdg-settings` on Xfce (F11); writing another DE's config file unprompted is not ours to do |
| D9 | Role → field code (`%u` for URL roles) and offer to patch the local entry | copy `Exec` verbatim | a `%F`-only browser registered as the https default fails silently |
| D10 | PNG icons from pixmaps/hicolor/Adwaita/theme dirs in v1; SVG in phase 2 with the cached `oksvg` | full theme-inheritance resolver now | F14: 65/85 get a PNG; the other 20 get a letter badge, which is a cosmetic gap, not a correctness one |
| D11 | Own `os.ReadDir` path browser + clipboard paste | `zenity`/`kdialog` subprocess | F17 + the no-`os/exec` rule |
| D12 | No launch button, no `Exec` expansion beyond Argv0 display | "Open with…" | launching needs terminals, flatpak refs and full field-code expansion; out of v1 scope |
| D13 | The registry package owns **all** writes (`mimeapps.ApplyAll`); the desktop package only renders bytes | `internal/store`-style generic package, or IO in every package | one atomic-write implementation, one ordering rule, one grep gate; `mimeapps` earns it because that file is where a lost byte is worst, and the gate stops it from rotting into a dumping ground |
| D14 | Report `Explicit` (with owner) and `Implicit` separately; never write or pre-select `Implicit` | one "default" field, as every competitor does | F21: with nothing set, GLib and `xdg-mime` both answer *some* app and disagree; writing it would make our tool silently decide for the user (Mimic's shipped bug) |
| D15 | List apps GLib would hide (dead `Exec`, `NoDisplay`) with a badge and a warning | filter like GLib | F20: portable binaries on an unmounted disk are our core user, and hiding the entry turns a visible problem into "the app vanished" |
| D16 | `xfce-mimeapps.list` is an actionable target behind one explicit checkbox | warn-only (previous D8) or always writing both | F22: the shadow wins for both consumers; warn-only leaves the headline promise false on a plain Xfce install |
| D17 | Normalise MIME case for comparison and for the line we write; keep other bytes untouched | case-insensitive rewriting of the whole file (Mimic) or fully case-sensitive matching | the spec says types are case-insensitive; the file must still look untouched |
| D18 | `ZENDEF_ROOT` fixture filesystem instead of a mock-data mode or a CLI for headless work | xdgctl's `XDGCTL_DEV` fake list; a `zend` binary | exercises the real code, incl. the plan/apply path, with zero production risk; the deleted CLI's verification job moves here and into tests |
| D19 | Maintain `mimeinfo.cache` in-process, and offer a rebuild button | tell the user to run `update-desktop-database` (xdgctl's README) | F19 as corrected: without it the app we just registered is in **no consumer's application list** — an explicit default we wrote in the same plan still resolves, but Open With and every implicit pick do not offer it, which reads as "the tool did nothing" |

## 9. Open questions (only the ones I cannot settle from the box)
| # | Question | My default if you say nothing |
|---|---|---|
| Q1 | Module path: `zen-def` or `github.com/<you>/zen-def`? | `module zen-def` (one line to change at step 0) |
| Q2 | `~/.local/share/applications/firefox.desktop` already exists (you made it by hand, no `Icon=`). Should the wizard *edit* an existing user entry in place, or overwrite it with the canonical rendering? | offer both in step 1 of the wizard, default = "edit in place" so the manual file survives |
| Q3 | Should `Edit entry…` be a plain-text editor of the `.desktop` bytes (fast to build, powerful) or structured fields only? | structured fields in v1, since the wizard already renders them |
| Q4 | UI language: English only, or English + Thai strings behind a map (your locale is `en_US.UTF-8` with Thai `LC_*`)? | English, app names localised via `Name[lang]` |
| Q5 | Do you want GNOME (`gio set`/`gsettings`) and KDE (`kdeglobals`) equivalents of the "helper" step as later phases, or is Xfce + plain MIME enough? | Xfce helper only; the MIME layer already covers GNOME/KDE defaults |
| Q6 | When a `*-mimeapps.list` shadow owns a type: per-change checkbox (as specced), a one-time global preference ("always also write to `xfce-mimeapps.list`"), or offer to delete the shadow file? Mimic asks the user "are you using this desktop?" on first run, which is the friendliest of the three but hides a real file operation behind a question | per-change checkbox in v1 (explicit, visible, reversible); global preference is a v2 one-liner on top of the same code |
| Q7 | Do we need user-editable role definitions (xdgctl persists them to `~/.config/xdgctl/mimetypes.ini`)? | v1 keeps the role table in Go; the file format is decided once someone actually wants to change a bundle |

Q1: zen-def
Q2. as recommended
Q3. as recommended
Q4. Engish only
Q5. as recommended
Q6. as recommended, also 
Q7. as recommended

### 9.1 Answers (locked, 2025-11-29)

| # | Locked decision | Effect in the build |
|---|---|---|
| Q1 | `module zen-def` | written in `go.mod` (done, phase 0) |
| Q2 | edit an existing user entry in place | wizard step 1 detects an existing `~/.local/share/applications/<id>.desktop` (or another entry whose `Exec` Argv0 equals the chosen binary) and defaults to *Edit existing entry*, with "write a canonical entry" as the alternative |
| Q3 | structured fields for `Edit entry…` | the wizard's field set is reused for editing; no raw-text editor in v1 |
| Q4 | English only | no string catalog; localisation stays limited to reading `Name[lang]` from entries |
| Q5 | Xfce helper only | `desktop.RenderXfceHelper` + `xdg.LayerKind`; no GNOME/KDE writes planned beyond the shared MIME layer |
| Q6 | per-change "also write to `xfce-mimeapps.list`" checkbox | `xdg.ShadowRegistries` + one extra `mimeapps.Write` in the plan, off by default |
| Q7 | role table in Go | `internal/mime/roles.go`; **superseded after v1**: the rows became data (`mime.RoleDef` + `RoleTable`) and `config.json`'s `roles` list patches them — same defaults, but a new bundle no longer needs a Go edit |

Build progress: **phase 0 done** (`go.mod`, `Makefile` with `no-exec-gate` + `single-writer-gate`, five package skeletons; `go build ./...` and both gates pass). Phases 1–7 per §6.