<!-- codegraph-file-count: 73, last-commit: df60210f17fd10ab8bb7321e7496a850186d0bd6 -->

# zen-def v1 — Go 1.24 + Gio (gioui.org v0.10.1)

## Purpose
`zen-def` is a Linux GUI editor for the desktop's **Default Applications** (XDG MIME type → `.desktop` id associations). It reads the real XDG registries, shared-mime-info database and `.desktop` catalog, shows *what opens this type and why*, then lets the user set/unset defaults, add an association, register a binary as a new `.desktop` entry, edit or remove a user entry — always through a previewed plan and a post-write receipt. Its primary output is byte-precise edits to `~/.config/mimeapps.list` (or the correct XDG layer) and to user `.desktop` files. Stack: a single Go binary (`cmd/zen-def`), a Gio immediate-mode GUI, and hand-written XDG/desktop-entry/MIME parsers — no `dbus`, no `xdg-utils`, no subprocess at runtime.

## The three tasks it is built around

**T1 — "Make my portable browser *the* browser."**
Applications tab → `Register portable app…` → one card (the program, the name
and description, the icon, the types, a live preview) → `Register`. zen-def
writes

1. `~/.local/share/applications/<id>.desktop` — `Exec=… %u` for a URL role,
   the icon guessed from the program's own directory, and if a user entry
   already runs that binary it is **edited in place** so the keys zen-def did
   not write survive;
2. `~/.local/share/applications/mimeinfo.cache` — regenerated in the same
   transaction. Without this line no GLib consumer (Thunar's *Open With*,
   `gio mime`, `xdg-open`) ever sees the entry;
3. `~/.config/mimeapps.list` — `[Default Applications]` plus
   `[Added Associations]` lines for every type you ticked, one write for the
   whole bundle;
4. optionally, and only when the session is Xfce:
   `~/.local/share/xfce4/helpers/custom-WebBrowser.desktop` and the
   `WebBrowser=custom-WebBrowser` line in `~/.config/xfce4/helpers.rc`.

**T2 — "What opens this file?"**
Type a path (`~/notes.conf`) into the Types tab's search field. zen-def
resolves it by extension and, when no glob matches — `.conf` has none in
shared-mime-info — by *content*, and says which of the two it did. Pick an
app, preview the one-line diff, save. The panel states that the change applies
to every file of that type, and names the file that will be written.

**T3 — "Register my mail reader."**
Identical to T1 with the Mail role: `x-scheme-handler/mailto` and
`text/rfc822-headers`, `Categories=Network;Email;`, and the Xfce `MailReader`
helper behind the same checkbox.

### One card for both entry jobs

*Register a portable app* and *Edit entry…* are the same dialog: the same rows
(name, description, icon — both browsable —, Exec, types, categories), the same
preview of the exact bytes under them, and the same rule that nothing is written
until the last button. Registering adds the program row (browse to the
executable, the id suggested from it) and the role checkboxes; editing starts
from the entry's own values and adds the three booleans. The preview is **live**:
every keystroke rebuilds the plan the button would send, which is what replaced
the wizard's fourth step — and `Comment=`, the sentence a menu prints under the
name, is a row of the form, so an entry created here no longer arrives in the
launcher with a blank second line.

## What the UI shows, and what it means

### Explicit versus implicit (the reason the two lists disagree with `gio`)

Every row separates **what a file actually says** from **what a consumer would
guess with nothing set**. A `;`-list default (`a.desktop; b.desktop`) is shown
in full, never truncated to its first entry, and the row names its owner:
`user` (your `~/.config/mimeapps.list`), `shadow` (the desktop-specific
`xfce-mimeapps.list`), `system` (`/etc/xdg`, the data dirs), `defaults`. When
nothing is set the row reads `no default set — would open with X (implicit)`
and **nothing is pre-selected**: `gio` and `xdg-mime` disagree about the
implicit value, so zen-def never writes or ticks a guess.

### The Applications tab

Every installed entry — including the ones a desktop would hide. Each row
carries the origin badge (user/system), its declared type count, its `Exec`
target, and the badges that explain why a consumer may not offer it:
`binary not found`, `not in $PATH`, `not executable`, `no Exec key`,
`no %f or %u`, `NoDisplay`, `Hidden`, and *another entry points at this
binary* for the `firefox` / `firefox-wayland` case. A dead binary is listed
with words on it rather than disappearing, because a portable binary on an
unmounted disk is exactly who this tool is for.

Buttons: `Register portable app…`, `Edit entry…`, `Remove local entry…`,
`Reveal path`, `Rebuild desktop database…` (enabled only when the user's
`mimeinfo.cache` really is behind the entries on disk), `Refresh`.
`Reveal path` prints the entry's path in the detail pane and the status line —
it does not launch a file manager, because the program never launches anything.

### The shadow file (F22 / D16)

`$XDG_CONFIG_HOME/<desktop>-mimeapps.list` — `xfce-mimeapps.list` on this box —
**beats** `mimeapps.list` for both GLib and `xdg-mime`, but only when
`XDG_CURRENT_DESKTOP` is set and non-empty. zen-def reads it always, warns
when it wins, and offers a per-change checkbox, *off by default*, to write the
same line there too. It never writes it quietly, and never deletes it.

### What zen-def deliberately does not do

* **No subprocesses.** Nothing in the program runs `gio`, `xdg-mime`, `zenity`
  or a file manager; `os/exec` appears only in `_test.go`, and `./check-gates.sh`
  enforces it alias-aware, not by literal grep (`make gates`). The one thing it
  opens besides a file is a connection **of its own** to the X server, to write
  its window's icon property (`internal/wmicon`) — a socket, not a child process,
  and it never touches Gio's display or its error handler. The path chooser
  is its own directory browser — a modal of its own, which any field can open
  by naming itself in `browseTargets`.
* **No system-directory writes.** Everything lands in `$XDG_CONFIG_HOME` and
  `$XDG_DATA_HOME`. Editing a system entry writes a *copy* into your own
  applications directory, which is the standard override, and says so.
* No launching of applications, no "Open With" replacement, no undo journal,
  no watching for external edits (a plan whose file changed underneath it is
  refused instead, and says which file).
* No portal client and no D-Bus (rejected in the plan: *we are not a portal*).
  `theme: auto` therefore reads plain-text settings files, and a desktop that
  keeps its colour scheme only in a binary database (GNOME's dconf) stays
  unreadable: zen-def then says so on stderr and starts light. Writing
  `"theme": "dark"` (or any palette name) is the answer, `"theme_when_undetected"`
  is the answer you set once for every desktop of that kind, and `Rebuild`/
  `Refresh` re-reads the files after you change the desktop theme — nothing
  watches for the change.
* `.desktop` files are **semantically**, not byte-wise, preserved (key order
  and list terminators are normalised); the byte-exactness promise belongs to
  `mimeapps.list`, which is a human-edited file. An entry whose groups
  zen-def cannot re-emit (keys before any header, a malformed header) is
  **refused** with an explanation rather than rewritten and shortened.

## Configuration (`config.json`)

Four things the desktop knows better than the program: how big the text
should be, how far a wheel click should travel, which colours the room
should be wearing, and which jobs deserve a one-click button. All four are
settings in `internal/config`, one JSON object — and the section goes on:
there are behaviour keys, desktop keys and window keys below the four, and
every one of them patches a shipped default rather than replacing it:

```json
{
  "zoom": 1,
  "scroll_speed": 4,
  "theme": "auto",
  "roles": []
}
```

* **`zoom`** multiplies the pixels-per-dp the window manager reported, so text
  *and* the boxes around it scale together — a browser zoom, not a font-size
  bump. Range 0.7–2.4, one step is 0.1.
  **`Ctrl`+`=`** (or `Ctrl`+`+`) bigger, **`Ctrl`+`-`** smaller, **`Ctrl`+`0`**
  back to the size the desktop asked for. The status line says where you are,
  and the new value is written to the settings file immediately, so a window
  you open tomorrow is the size you left.
* **`scroll_speed`** multiplies the wheel's distance. Gio's own step is 10
  pixels per notch on X11 — less than one row of the app list — so the default
  is 4, roughly a row per click. Range 1–12. The extra distance is applied
  after the list has laid itself out and is capped at what is left to scroll,
  which is what keeps a fast wheel from bouncing at the ends.
* **`theme`** is `auto`, or the name of a palette: `light`, `dark`, `gray`,
  `midnight`, `solarizeddark`, `cobalt2`, `highcontrast`. Spelling is forgiving
  on the way in (`Cobalt2`, `Solarized-Dark`, `Grey`) and canonical on the way
  out: the next setting change rewrites the value as `cobalt2`.
  `auto` reads the desktop's own settings *file* — KDE's `kdeglobals` colour
  table, GTK's `gtk-application-prefer-dark-theme` and theme name, Xfce's
  `ApplicationPreferDarkTheme`, then `$GTK_THEME` — and becomes `light` or
  `dark`. An explicit value outranks the desktop, and every start says on stderr
  which palette it settled on.

  The five profiles beyond `light` and `dark` are the ones the sibling project
  `zen-valkyrie` carries, under the same names and mostly the same colours,
  written in this app's vocabulary. Those two are zen-def's own, unchanged from
  before the profiles existed, so a settings file that already says `light`
  paints exactly what it painted. Where a reference colour could not carry its
  own label — solarized-green on a selected row, a tab colour within 1.1:1 of
  its page — the colour is lifted, `appearance.go` names the value it replaced,
  and `appearance_test.go` measures the claim against the two shipped sets on
  every surface the widgets really paint on. `gray` is the one room with a
  mid-grey page: black text faded towards it runs out of contrast, so its
  secondary text fades towards the reference's own muted grey instead.

  This checkout is `cobalt2`: black-on-yellow buttons on a deep blue page. The
  file is the only way to change it — zen-def has no theme picker, and a zoom
  you can reach with a key is a different thing from a palette you choose once.

### The `roles` list: the Common-tasks buttons

The panel above the search box writes one bundle per click: *Web browser* sets
`x-scheme-handler/http`, `…/https`, `text/html`, `application/xhtml+xml` and
`application/xml` in a single previewed plan. Twelve rows ship built in — Web browser,
Mail, Calendar, Text editor, Code, Video, Audio, Images, PDF, Archives, Files,
Terminal — and `roles` is how you change that list without a rebuild:

```json
{
  "roles": [
    { "id": "terminal", "disabled": true },
    { "id": "mail-reader", "label": "Email" },
    { "id": "audio", "types": ["audio/mpeg", "audio/flac", "audio/ogg"] },
    { "id": "school", "label": "School work",
      "types": ["application/vnd.oasis.opendocument.text"],
      "category": "Education", "guess": ["libreoffice"] }
  ]
}
```

An entry whose `id` names a built-in row **patches** it, and every field you
leave out keeps that row's answer — so renaming or hiding a bundle never makes
you retype its types. An `id` nobody knows **adds** a row. Listed rows come
first, in the order you listed them, and the rest follow in their default order,
which is also how the panel is re-ordered.

| field | meaning |
|---|---|
| `id` | required; the row's stable name, and the key a built-in row is patched by |
| `label` | the button's text; a new row is named from its id (`school` → "School") |
| `types` | the whole bundle in write order — it **replaces** the built-in list |
| `category` | the XDG category that ranks candidates for the role ("AudioVideo") |
| `categories` | what a newly registered entry gets written; defaults to `category` |
| `urls` | the app receives a URI, so its `Exec` needs `%u` (browser, mail, calendar) |
| `xfce` | the Xfce `helpers.rc` key this row may write (F11) |
| `guess` | name fragments that pre-tick the row in the register wizard |
| `disabled` | `true` → no button; the types still know which role they belong to |

An empty value means "not said", not "clear it": `"label": ""` keeps the
built-in label and `"types": []` keeps the built-in bundle — because a patch
that inherits everything it does not mention is what makes relabelling cheap.
`disabled` and `urls` are the two keys that can say *no* (`urls` needs a real
`false`, since it inherits from the row it patches).

A bundle answers the `%u`-or-`%F` question once, because it is written into one
`Exec` line: a mixed row like Calendar (`x-scheme-handler/webcal` plus
`text/calendar`) is a URL role, so its entry gets `%u`, and a file type in a URL
row follows the row. That is also why `x-scheme-handler/trash` and
`x-scheme-handler/term` stay `%F` — their rows say so.

Two rules worth knowing before the first edit. A type listed in two rows belongs
to **the row that comes first**, and zen-def says so on stderr — so put a narrow
bundle before a broad one, and note that a row whose every type went to an
earlier one loses its *button*. Every repair is printed once at startup, next to
the settings verdict, and the merged table is never written back: a zoom keypress
saves the three lines you typed, not the twelve rows zen-def derived from them.
A key zen-def does not recognise — at the top level of the file or inside a
`roles` entry — is named at startup too, because the next settings rewrite
drops it: the file is written back from the struct, so a key nothing reads is a
key that does not survive. Spell the key from the field table above, or from
the key table below.
A new list needs a restart, which is the same contract `theme` has.

The four bundles the desktop panels have and the first shipped table did not —
Audio, Archives, Calendar, Code — are in the built-in table, so most people will
use `roles` to rename, hide, re-order or re-bundle rather than to fill a gap.
Routing a terminal is the one place a panel and a DE disagree:
`x-scheme-handler/term` is what zen-def writes, because this tool's contract is
`mimeapps.list`, while KDE reads `kdeglobals` and Xfce reads `helpers.rc`. The
Xfce key is a column of a role row like any other — and the terminal row names
none: only Web browser (`WebBrowser`) and Mail (`MailReader`) do, so those are
the only helpers the wizard ever offers.

### The keys that patch a shipped default

Below the four headline settings sits one family of keys, and the family obeys
one rule: a key is a **patch of a shipped default**, never a fork of the code
path. Absent means today's behaviour — the build that never saw the file and
the build whose file says nothing about the key do the same thing — and a
value zen-def cannot use is repaired with a note that quotes what the file
said. The keys come in two kinds. Four of them say what a *checkbox* looks
like when the dialog opens; each patches a decision that stays yours per
change: the box is still drawn, the click still works, and the click outranks
the file for that one change — a key never removes a capability, it only saves
you the tick (or the untick) you would otherwise give every single time. The
rest patch a decision the **desktop** makes — and sometimes refuses to: a
GNOME, MATE or Cinnamon session keeps its dark-mode answer in `dconf`, which
zen-def never reads (no subprocess, no D-Bus), so `theme: "auto"` had exactly
one answer for such a desktop and it was always *light*.

| key | type | shipped default | what it changes | which file owns that decision |
|---|---|---|---|---|
| `add_added_associations` | bool | `true` | the *"[Added Associations]"* box in the plan dialog and the register wizard starts **unticked**, so a change writes only `[Default Applications]` (F24) | the `addAssoc` of `internal/ui/model.go`, seeded by `applySettings` in `internal/ui/settings.go` |
| `also_write_shadow` | bool | `false` | the *"…also write it to `<desktop>-mimeapps.list`"* box starts **ticked** — the answer a KDE or Xfce session wants most of the time, since the shadow file beats your file (F22, D16/Q6) | the `alsoShadow` of the same Model, seeded the same way |
| `unset_dangling_on_remove` | bool | `true` | the removal card stops pre-clearing the registry lines that name the entry you are deleting, so they dangle and say so (F20) | `UnsetDanglingDefault`, read by `BeginRemove` in `internal/ui/entryops.go` |
| `pin_customised_first` | bool | `true` | the type list keeps the database's own order instead of floating every type you already set a default for to the top | `PinsCustomised`, read by `rowsFor` in `internal/ui/model.go` |
| `theme_when_undetected` | `light` or `dark` | `light` | the colour `theme: "auto"` wears when **no** probe answered — the dconf desktops, and a fresh user with no GTK or KDE settings at all. It never outvotes a desktop that *did* answer, and an explicit `theme` outranks both | `ProbeColour(ColourOptions)` in `internal/xdg/theme.go` |
| `theme_files` | array of paths | *(absent)* | extra GTK-style `settings.ini` files, asked with the same two keys **before** `gtk-4.0`, `gtk-3.0`, `gtk-2.0`. For a settings file zen-def does not look at — a non-standard `$XDG_CONFIG_DIRS`, a symlinked dotfile, a `~/dotfiles` tree — not for `dconf`, which is not a file it would read | `gtkSettingsFiles` in `internal/xdg/theme.go` |
| `icon_theme` | string | *(absent)* | the icon theme the lookup uses instead of the detected `gtk-icon-theme-name`. It replaces the detection, it does not extend it: icons are searched in the named theme, and in `hicolor` and `pixmaps` as always. Name a theme that has no `index.theme` and the startup note says which directories were searched | `IconDirsTheme` in `internal/xdg/layers.go` |
| `extra_schemes` | array of schemes | *(absent)* | URL schemes that get a row of their own: `"magnet"` and `"x-scheme-handler/magnet"` are the same entry, the list is normalised and de-duplicated, and the row reads as a scheme handler. Seeded as *your* list, not as one a Common-task bundled, so the two provenances never blur | `schemesFromConfig` → `mime.Extra.UserSchemes` |
| `ui_density` | `comfortable` or `compact` | `comfortable` | the **rhythm**: the row and candidate icons, the nickname column, the list's minimum width, and the Common-tasks chip's insets and corners — one dp off each. It does **not** touch text sizes — `zoom` already scales the glyphs *and* the boxes around them, and a density that moved text too would fight the zoom over the same pixels. Only the numbers a widget actually reads are offered: the padding and corner-radius recipes are named in `density.go` but no line prints them yet, so no preset moves them | `densityFor` in `internal/ui/density.go` |
| `window_size` | `[width, height]` dp | `[1100, 720]` | the size the window opens at, clamped to `320x240`…`8192x4320` | `cmd/zen-def/main.go`, from the one `config.Load` |
| `window_min_size` | `[width, height]` dp | `[760, 480]` | the smallest the window manager may squeeze it to, same clamp | the same |
| `touch_target_dp` | integer dp | `28` | how big a control must be to take a fingertip (`material.FingerSize`), clamped to `12`…`64` | the same |
| `theme_colors` | object of colours | *(absent)* | patches named colours of the palette `theme` selects — see below | `palColours` in `internal/ui/appearance.go` |

Absent means the shipped answer, which is *not* the same as writing `false`:
a bool key is read as a pointer, so "not said" and "said no" are different
answers, the way `urls` works inside a `roles` entry. A key nobody wrote is
never written back either — a settings change saves what you said, not the
whole build — and the shipped answers are named constants in
`internal/config/config.go`, so this document, the tests and the code all
quote the same one.

The three window keys apply at **startup**, the same contract `theme` has: a
window that is already open is not re-sized, so it takes a restart. An absent
key is exactly the size the program has always asked for — the numbers
`main.go` passed before the keys existed — and a value out of range is clamped
with a note rather than handed to the window manager. The settings file is
read exactly **once**, in `cmd/zen-def/main.go`, and handed to the Model: the
window's geometry and every behaviour default above are the same values from
the same read.

`theme_colors` is `roles` for a palette: one object, one field at a time, the
rest of the palette untouched. Values are `#rgb`, `#rrggbb` or `#rrggbbaa`,
either case; a name that is not a palette colour, or a string that will not
parse, is a note and that colour keeps the palette's own — zen-def never
half-writes a field from a truncated hex. The names are the palette's own
colour fields in snake_case:

```
theme_colors keys: bg, fg, contrast_bg, contrast_fg, warn, err, ok, card, plate, scrim, fade
```

Every surface that is *mixed* from those fields — the selected row, the active
chip, the warning strip, the plan block — moves with the patch, because it is
computed from the field rather than copied from a table.

```json
{
  "zoom": 1.2,
  "theme": "cobalt2",
  "also_write_shadow": true,
  "add_added_associations": false,
  "theme_when_undetected": "dark",
  "icon_theme": "Papirus",
  "ui_density": "compact",
  "extra_schemes": ["magnet", "x-scheme-handler/myapp"],
  "theme_colors": { "bg": "#0d2235", "fg": "#e8eef5", "contrast_bg": "#ffc800" },
  "window_size": [1280, 800]
}
```

These keys make the shipped defaults *patchable*; they do not turn zen-def into
a theme editor or a desktop detector. The detection it cannot do is still not
done: GNOME, MATE and Cinnamon keep the dark-mode answer in `dconf`, which
would take a D-Bus call or a subprocess, and `theme_when_undetected` is the
answer you give instead — not a reading of that database. A desktop that
answers nothing is still reported as answering nothing.

### Where the file lives

The file is looked for in the portable order: next to the executable, then the
working directory (which is the repository root when you run
`go run ./cmd/zen-def`), then `$XDG_CONFIG_HOME/zen-def/`. The first candidate
is the one that survives a change of directory, which is why this checkout keeps
its settings at `bin/config.json` rather than at the root: `make bin` and
`./run.sh` both write `bin/zen-def`, so the file and the binary it belongs to
stay together, and launching the app from `$HOME` reads exactly what launching
it from the tree reads. A file at the root is read only by a `go run` — whose
binary lives in a `go-build` temp, so `binaryDir()` falls back to the working
directory — and `make clean` removes `bin/` along with the settings in it.
A `portable.dat`
next to the executable stops the search there, so a suite on a USB stick never
leaves settings in `$HOME`. Whichever file was read is the one a change is
written back to; when there was none, the first writable location gets it.
Which file is in charge — the one that was read, or the one a change would
be written to — every repaired value, and the theme verdict, are printed to
stderr at startup.
Under `ZENDEF_ROOT` (the fixture mode) only the rooted path is read, so a demo
tree never picks up, or writes, your real settings.

`config.json.example` in the repository root is every key at its shipped
default, and `internal/config/example_test.go` grades it: valid JSON, every
key real, nothing in it that `sanitise()` would have to repair.

## Architecture
```
Gio window (app.Window) -> ui.UI.Loop/Layout -> ui.Model (all state + use-cases)
  ui.Model -> xdg.Env (layers, rooting, theme)        [read-only]
           -> mime.DB (shared-mime-info + globs)     [read-only]
           -> desktop.Catalog / IconIndex / Render    [read + render bytes]
           -> mimeapps.View (merged registries) -> mimeapps.Plan -> mimeapps.ApplyAll -> Receipt
  appicon.Rasters (embedded PNGs) -> wmicon.Set -> _NET_WM_ICON   [the window's own face, X11 only]
```

## File Tree
```
cmd/zen-def/main.go                       only main package: AppID, xdg.Load -> config.Load (the one read) -> ui.NewModel -> ui.Loop, and the icon publisher
cmd/zen-def/iconview_x11.go + _other.go   takes the X11 window id from the view event; the always-false twin elsewhere
cmd/zen-def/iconchain_test.go             the name chain: AppID, the entry, the theme tree, the two containers
cmd/zen-def/winres_test.go                reads the .syso back: the group icon Gio loads must be numbered 1
cmd/zen-def/icon_windows_amd64.syso       `make icon-syso` (rsrc), committed — a cross build needs no Windows
internal/wmicon/                          wmicon.go wmicon_x11.go wmicon_stub.go cards_test.go — the _NET_WM_ICON bridge: card packing,
                                                       budgets, a connection of its own, and the answer where X11 is not linked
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
internal/ui/appmodel.go + entryops.go     Applications tab, the two entry use-cases, removal
internal/ui/layout.go types.go apps.go    Gio frame, Tabs tab, Apps tab
internal/ui/pathbrowser.go                the Browse… modal (F17): Browser state, browseTargets, the chooser widget
internal/ui/flow.go                       the Common-tasks panel's row packing (no gioui)
internal/ui/density.go                    the two rhythms behind `ui_density` (no gioui)
internal/ui/entryform.go                  the entry card's CONTENT as data: rows, tones, the field→key table (no gioui)
internal/ui/entrydialogs.go preview.go    the entry card, plan preview card, removal card
internal/ui/appearance.go icons.go keys.go scroll.go settings.go   palettes, the theme_colors
                                                       patch, icon cache, shortcuts, zoom, density
assets/icons/build.py                     THE MARK as numbers: DOC/LINES/SEAL/PERSON + layers(); everything beside it is generated
assets/icons/zen-def.svg .ico .icns       the scalable icon, the Windows container, the macOS container
assets/icons/hicolor/                     nine rasters + the scalable slot the install targets copy into the theme
assets/icons/appicon/                     app-<S>.png and the //go:embed package the bridge and the installers read
assets/icons/linux/zen-def.desktop        the launcher entry — its FILE NAME is the application id
assets/icons/macos/Info.plist             CFBundleIconFile = zen-def, for whoever assembles the bundle
bin/config.json                           this checkout's settings, next to bin/zen-def so every cwd reads it (gitignored with bin/;
                                          `make clean` deletes it — copy it out first)
testdata/                                 root-fixture FS, golden .list/.desktop, conf + oracle fixtures
check-gates.sh                            the two gates, alias-aware + the selftest that checks the checker
config.json.example                       every settings key, at its shipped default
```

## Component Roles

| File / Module | Role | LOC | Key Exports (with signatures) |
|---|---|---|---|
| cmd/zen-def/main.go | Entry point; the ONE `config.Load` of the process (the Model and the window geometry get the same values), builds Env, wires Model to the Gio loop, pins the application id before any window exists and publishes the window icon when the X11 id arrives; exits with a message, never a panic | ~183 | `AppID` (the one name the whole icon chain starts from), `main()`, `run() error`, `iconPublisher() func(event.Event)`, `publishWindowIcon(window uintptr)` |
| internal/wmicon/wmicon.go | The portable half of the window-icon bridge: packs the rasters into the `_NET_WM_ICON` payload and decides what is publishable; no X, no cgo, testable anywhere | ~118 | `Supported() bool`, `Set(window uintptr, rasters [][]byte) error`, `Cards(rasters [][]byte) ([]uint32, error)`, `ErrUnsupported`, `ErrNoDisplay`, `ErrNoRaster`, `MaxEdge`, `MaxWords` |
| internal/wmicon/wmicon_x11.go (+ `wmicon_stub.go`) | The X11 half: opens a connection of its own (never Gio's), chains foreign X errors to the previous handler, writes the property and never restores the handler it replaced. The stub is the exact negation of its build tag and answers `supported = false` | ~137 | `supported`, `publish(window uintptr, cards []uint32) error` |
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
| internal/ui/entryops.go | The two entry use-cases (register a binary, edit an installed entry) and the removal — each builds a plan, writes nothing until the last button; every setter rebuilds the plan, so the preview is live | ~1583 | `(Model) BeginWizard()`, `(Model) WizardSetBinary(p string)`, `(Model) WizardSetComment(s string)`, `(Model) WizardSetIcon(value string)`, `(Model) WizardPickIconGuess(i int)`, `(Model) WizardNoIcon(on bool)`, `iconModeFor(value string) string`, `(Model) BuildWizardPlan()`, `(Model) WizardApply() error`, `(Model) BeginEdit(id string) error`, `(Model) BuildEditPlan()`, `(Model) BeginRemove(id string) error`, `(Model) BuildRemovePlan()`, `(Model) applyPlan(p *mimeapps.Plan) error` |
| internal/ui/entryform.go | The entry card's content as plain data: one row list per use-case, so the register form and the editor form are drawn by the same widget and asserted by the same test (no gioui) | ~508 | `formRow`, `formKind` (`rowText` · `rowStatic` · `rowCheck` · `rowNote` · `rowIcons` · `rowPreview`), `formTone`, `entryFormKeys` (field id → `.desktop` key), `entryTextFields` / `entryBoolFields` (the editor's form), `entryForm` (the interface `*Wizard` and `*Editor` answer), `(Model) EntryRows() []formRow`, `(Model) EntryTitle/EntryIntro/EntryConfirm/EntryBlocked/EntryOpen`, `(Model) EntryApply() error`, `(Model) EntryCancel()`, `warningText(w mimeapps.Warning) string` |
| internal/ui/entrydialogs.go | The Gio cards: the ONE entry dialog (register · edit) and the removal confirmation | ~515 | `newEntryDialog() *entryDialog`, `(entryDialog) Layout(gtx, th, m *Model, icons *iconCache) layout.Dimensions`, `(removeDialog) Layout(gtx, th, m) layout.Dimensions`, `syncField(gtx, th, ed, shown, value, hint, onInput) layout.Dimensions`, `syncCheck(...)` |
| internal/ui/layout.go | Frame owner: theme and density propagation, header, banners, tab switch, dialog overlay, status bar — and the ONLY reader of the window's event queue, which is why the process owner's window-manager policy rides in as an observer | ~424 | `New(win *app.Window, th *material.Theme, m *Model) *UI`, `(UI) Loop() error`, `(UI) OnEvent(f func(event.Event))`, `(UI) Layout(gtx) layout.Dimensions`, `(UI) syncTheme()`, `(UI) propagate(p pal, d density)`, `(UI) style() (pal, density)`, `zoomedMetric(m unit.Metric, k float64) unit.Metric` |
| assets/icons/build.py | The application's own mark, as numbers, and the only writer of every artifact under `assets/icons/`: the scalable SVG, the hicolor tree, the `.ico`, the `.icns` and the embedded rasters. Nothing there is edited by hand | ~557 | `APP_ID`, `DOC`/`LINES`/`SEAL`/`PERSON`, `MARKS`, `layers(mark)`, `--out`/`--only`/`--sizes`/`--preview` |
| assets/icons/appicon/appicon.go | The embedded half of the icon chain: the rasters the generator wrote, in the binary, so the window manager gets a face before a single file is installed | ~84 | `App`, `Sizes(mark string) []int`, `PNG(mark string, size int) []byte`, `Rasters(mark string) [][]byte` |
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
| assets/icons/appicon + internal/wmicon | called only by `cmd/zen-def/main.go`; appicon reads the rasters `assets/icons/build.py` wrote, wmicon writes only one X property | The window's own face, and the name chain behind it (`AppID` → entry file name → `StartupWMClass` → `Icon=` → theme → containers) that no compiler reads and three tests do |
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
ICON   assets/icons/build.py (the mark) -> zen-def.svg -> hicolor/ + .ico + .icns + appicon/app-<S>.png
       main.go: app.ID = AppID (WM_CLASS, app_id) -> the X11 view event, seen through
                ui.UI.OnEvent -> wmicon.Set(appicon.Rasters(App)) -> _NET_WM_ICON
                [X11 only, once per process, from a goroutine: an X round trip is not frame work]
       installed hicolor/ + <AppID>.desktop -> the panel's tile and the menu's face
                [Wayland has no property to publish, so there the two installed files ARE the icon]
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
11. **Writes are ordered by increasing commitment**: `.desktop` → `mimeinfo.cache` → `mimeapps.list` → `helpers.rc`, so a failure part-way through leaves a state you can finish from, and the receipt says which file stopped it. Removing an entry reverses the first and last of those — the registry is cleaned first and the file is deleted last, because the delete is the only step you cannot undo. `internal/xdg/modes.go` supplies the mode each created file gets, and after any registry write the status line quotes what the merged registry answers *now*, never what the button intended.
12. **A fact has one owner, and config.json patches it**: every recurring question is answered in exactly one table, predicate or path helper — `specKeys` in `internal/desktop/keys.go` (the whole `.desktop` key vocabulary: kind, render order, edited fields), `mime.RoleDef`/`RoleTable` (a Common task is one data row, headline and `%u` answer included), `registrySteps` in `internal/xdg/layers.go` (registry precedence is the table's row order), `internal/xdg/modes.go` (the permissions a created file gets), `desktop.IsID`/`HasFieldCode`, `xdg.ShadowName`/`ShadowGlob`, `ui.provenance`, `ui.entryFormKeys` with `entryTextFields` beside it (which field of the entry card writes which `.desktop` key: the id the row is drawn under and the key it ends up in, checked against the key table's `Edited` column by a test), `ui.browseTargets` (which field a path chooser feeds is one row: its caption, the dialog that must be open, where it starts, and who receives the pick), `ui.iconModeFor` (an absolute path is an icon file, anything else a theme name), `ui.loaders`, `ui.flowRows`, `ui.densityFor`, and `AppID` in `cmd/zen-def/main.go` with `assets/icons/build.py` behind it (one name for the window class, the entry and every artifact, one description of the mark). `config.json` never forks a code path: each key patches the *shipped default* the owner answers with when the pointer is nil, so the default stays a named constant and the behaviour stays one decision in one file.

## Read Triggers
| If you need to... | Open these files |
|---|---|
| Change which file a default gets written to (user vs shadow vs `$XDG_CONFIG_DIRS`) | internal/xdg/layers.go (`registrySteps`, `RegistryWriteTarget`, `EffectiveWriteTargets`, `ShadowRegistries`, `WinningShadow`), internal/mimeapps/plan.go (`addWrite`, `addShadowWrite`, `warnShadow`) |
| Change how the type list is searched/filtered/ordered | internal/mime/db.go (`Search`, `rank`, `buildIndex`), internal/ui/model.go (`resolveQuery`, `rowsFor`, `provenance`, `decorate`) |
| Add or edit a role bundle (web-browser, audio, archives, …) — in the shipped table or in the settings file | internal/mime/roles.go (`RoleDef`, `DefaultRoles`, `NewRoleTable`, `Headline`), config.json (`roles`), internal/config/config.go (`Role`), internal/ui/settings.go (`rolesFromConfig`, `buildRoles`), internal/ui/appmodel.go (`rolesList`, `roleCoverage`, `rolePlan`, `ChooseRole`), internal/ui/types.go (`roleStrip`, `flowRows`) |
| Change what the entry card asks, or the order it asks it in | internal/ui/entryform.go (`formRow`, `(*Wizard) rows`, `(*Editor) rows`, `entryTextFields`, `entryFormKeys`), internal/ui/entryops.go (`BeginWizard`, `WizardSetBinary`, `WizardSetComment`, `wizardTypes`, `BuildWizardPlan`, `wizardEntry`, `BeginEdit`, `BuildEditPlan`), internal/ui/entrydialogs.go (`(entryDialog) Layout`, `syncField`) |
| Give another field a Browse… button, or change where the chooser opens or what a pick means | internal/ui/pathbrowser.go (`browseTargets`, `browseTargetOf`, `Browser`, `pathBrowser.Layout`), internal/ui/entryops.go (`WizardSetIcon`, `WizardPickIconGuess`, `guessedIcon`), internal/ui/entryform.go (`entryFieldValue`, `entrySetField`, the row's `Browse` column), internal/ui/layout.go (`fileChooser`, the second overlay) |
| Change zen-def's OWN icon — the mark, the size ladder, the name it installs under, or where the window id is picked up | assets/icons/build.py (`DOC`, `LINES`, `SEAL`, `PERSON`, `MARKS`, `layers`), assets/icons/appicon/appicon.go (the per-mark embed glob), cmd/zen-def/main.go (`AppID`, `iconPublisher`, the `go:generate` line), internal/ui/layout.go (`OnEvent`), Makefile (`icons`, `icons-check`, `icon-syso`, `install`, `install-user`) — pinned by cmd/zen-def/iconchain_test.go, assets/icons/appicon/appicon_test.go and cmd/zen-def/winres_test.go |
| Add a `.desktop` key the editor understands, or fix a key lost on write | internal/desktop/keys.go (`specKeys`, `KeyKind`, `KeyOrder`, `EditedKeys`), internal/desktop/entry.go (`readEntry`, `splitKey`, `resolveLocalized`), internal/desktop/render.go (`RenderEntry`, `checkRepresentable`), internal/ui/entryops.go (`BuildEditPlan`, `cloneKeys`) |
| Change what a plan checkbox defaults to (`add_added_associations`, `also_write_shadow`, `unset_dangling_on_remove`, `pin_customised_first`) | internal/config/config.go (the four `*bool` keys and their `…Default` constants), internal/ui/settings.go (`applySettings`, `PinsCustomised`, `UnsetDanglingDefault`), internal/ui/model.go (`addAssoc`, `alsoShadow`, `rowsFor`), internal/ui/entryops.go (`BeginRemove`) |
| Point the dark-mode probe at another file, or answer for a desktop that answers nothing | internal/xdg/theme.go (`ProbeColour`, `ColourOptions`, `gtkSettingsFiles`, `settingValues`), internal/ui/settings.go (`probeColourScheme`), internal/config/config.go (`ThemeFiles`, `ThemeWhenUndetected`) |
| Change atomicity, symlink/mode handling or what the receipt says | internal/mimeapps/apply.go (`writeOne`, `createTemp`, `writeTarget`, `fingerprintText`), internal/mimeapps/receipt.go (`Apply`, `verify`), internal/xdg/modes.go (the creation modes) |
| Fix registry precedence / first-hit-wins merge | internal/mimeapps/layers.go (`Merge`, `absorb`, `union`), internal/xdg/layers.go (`registrySteps`, `RegistryLayers`) |
| Change the registry write target (which file "make this the default" lands in) | internal/xdg/layers.go (`RegistryWriteTarget`, `registrySteps`), internal/mimeapps/plan.go (`addWrite`, `addShadowWrite`) |
| Add a setting (zoom/scroll/theme/roles/density/schemes/window), a palette, a palette patch, or fix dark-mode detection for one desktop | Configuration (`config.json`) above, then internal/config/config.go (`Config`, `Role`, `Size`, `sanitise`, `Save`), internal/ui/appearance.go (`pal`, `palNamed`, `palColours`, `parseHexColour`), internal/ui/density.go (`densityFor`), internal/ui/settings.go (`applySettings`, `probeColourScheme`, `schemesFromConfig`, `ThemeName`, `Dark`), internal/xdg/theme.go (`ProbeColour`, `ColourOptions`, `settingValues`) |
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
| `make all` | `gates` + `vet` + `test` — the whole pre-commit bar |
| `make build` | `go build ./...` (syntax/type gate) |
| `make bin` | Build the GUI binary to `bin/zen-def` |
| `make test` / `make short` | Full suite / suite that skips system-oracle tests |
| `make race` | `go test -race ./...` — the async loads and the repaint callback under the race detector (timing tests relax under it) |
| `make gates` | no-exec + single-writer invariant checks + `gate-selftest`, all via `./check-gates.sh` |
| `make gate-selftest` | checks the checker: aliased imports, syscall traps, comment false positives |
| `make icons` | re-derive every artifact under `assets/icons/` from the mark in `build.py` — and commit them, or the binary keeps embedding the old picture |
| `make icons-preview` | the same run plus the dark/light contact sheet; the 16 px column is the one that decides |
| `make icons-check` | regenerate into a scratch tree and diff bytes: the staleness check a clone cannot fake with mtimes |
| `make icon-syso` | `go generate` the Windows resource from the `.ico` (needs `rsrc`); `winres_test.go` pins the id Gio loads |
| `make install-user` | install for the running user — `~/.local/bin`, `$XDG_DATA_HOME/applications`, `$XDG_DATA_HOME/icons` — which is what makes the menu show the mark |
| `make install [PREFIX=/usr] [DESTDIR=…]` | the same three trees system-wide, or staged for a package |
| `make vet` / `make fmt` | `go vet ./...` / `go fmt ./...` |
| `go test -race ./internal/... -count=1` | the repeat-one-run form of `make race` |
| `make interop` | Oracle comparison vs `xdg-mime`, `gio`, `update-desktop-database` |
| `make demo-rooted` | Run the real app over `testdata/root-fixture` (`ZENDEF_ROOT`); `make demo-rooted Root=<dir>` runs any tree shaped like it |
| `make demo-scratch` | Run with a disposable `$HOME` against the real `/usr/share` |
| `./run.sh` (`FIXTURE=1 ./run.sh`) | zen-run watcher: rebuild + restart the window on `.go` saves — a tracked **symlink** to `../zen-run/zen-run.sh`, outside this repo, so a fresh clone has a dangling link (the Makefile's `RUN_SH_NOTE` says the same) |

`demo-rooted` pins `HOME=/home/user`, because `ZENDEF_ROOT` prefixes *every*
path the environment hands out and the demo user lives at `<root>/home/user`.

The end-to-end proof is `internal/ui/story_test.go`: it drives the real Model
through the wizard in a scratch `$HOME`, writes for real, and then asks
`gio`, `xdg-mime`, `update-desktop-database`, `desktop-file-validate` and
`xdg-settings` — each under `env -i HOME=<scratch>` — whether they agree. It
is skipped under `-short` or when a tool is missing.

## Manual oracle checklist

Run these by hand after using the app on a real session. They are the
acceptance line of the plan: the tool is correct when the *system* agrees with
what the window said.

| Check | Command | What a correct answer looks like |
|---|---|---|
| Type of a `.conf` file | `gio info ~/notes.conf` | `text/plain` — and zen-def found it by **content**, because no `*.conf` glob exists |
| Default of a type | `gio mime text/plain` | the id zen-def wrote, under *Default application* |
| Same, xdg-mime's view | `xdg-mime query default text/plain` | the same id (the two disagree only about the *implicit* value) |
| The Xfce helper | `xdg-settings get default-web-browser` | `custom-WebBrowser.desktop` after ticking the helper checkbox; something else when you did not |
| A link really opens | `gio open https://example.com` | your newly registered browser. If it does not and the registry looks right, the entry's `Exec` has no `%u`, or the binary is unreachable — F20: GLib silently picks somebody else |
| Thunar | right-click a file → *Open With* | the new entry is listed. If it is missing, the `mimeinfo.cache` write did not happen — F19 |

> **`gio mime <path>` is broken on this box** (it answers "No default
> applications" while a default exists). Use `gio info <path>` for the type and
> `gio mime <type>` for the default. Do not chase it; it is a known bug in the
> tool, not in these files.

Two divergences are deliberate and are asserted by the tests, so a future
"fix" cannot quietly reintroduce them: the *implicit* default (F21) and the
visibility of an entry with an unreachable `Exec` (F20).
