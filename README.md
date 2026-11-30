# zen-def — Default Applications

A small Linux desktop tool that answers one question honestly — *what opens
this, and why?* — and lets you change the answer. It is a Gio GUI over the
freedesktop MIME registry: it reads the XDG layers, shows who owns each
decision, and writes byte-preserving files when you tell it to.

The headline use case is the binary that ships no `.desktop` file: a portable
Firefox, an AppImage, a script in `~/bin`. Every other tool of its kind can
only list what is already registered; zen-def registers the missing entry,
rebuilds the desktop database so consumers can actually see it, and makes it
the default — including Xfce's separate *helper* mechanism, which is what
`xdg-settings get default-web-browser` reads.

---

## The three tasks it is built around

**T1 — "Make my portable browser *the* browser."**
Applications tab → `Register portable app…` → four steps (program, name and
icon, which types, preview) → `Register`. zen-def writes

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

---

## What you see, and what it means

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

### Text size, wheel speed, theme, and the task bundles (`config.json`)

Four things the desktop knows better than the program: how big the text
should be, how far a wheel click should travel, which colours the room
should be wearing, and which jobs deserve a one-click button. All four are
settings in `internal/config`, one JSON object (and the section goes on:
there are behaviour keys, desktop keys and window keys below the four, and
every one of them patches a shipped default rather than replacing it):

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

#### The `roles` list: the Common-tasks buttons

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

The four bundles the desktop panels have and §5.2 did not — Audio, Archives,
Calendar, Code — are in the built-in table, so most people will use `roles` to
rename, hide, re-order or re-bundle rather than to fill a gap. Routing a
terminal is the one place a panel and a DE disagree: `x-scheme-handler/term` is
what zen-def writes, because this tool's contract is `mimeapps.list`, while KDE
reads `kdeglobals` and Xfce reads `helpers.rc`. The Xfce key is a column of a
role row like any other — and the terminal row names none: only Web browser
(`WebBrowser`) and Mail (`MailReader`) do, so those are the only helpers the
wizard ever offers.

#### The keys that patch a shipped default

Below the four headline settings sits one family of keys, and the family obeys
one rule: a key is a **patch of a shipped default**, never a fork of the code
path. Absent means today's behaviour — the build that never saw the file and
the build whose file says nothing about the key do the same thing — and a
value zen-def cannot use is repaired with a note that quotes what the file
said. The keys come in two kinds. Four of them say what a *checkbox* looks
like when the dialog opens; each patches a decision that stays yours per
change: the box is still drawn, the click still works, and the click outranks
the file for that one change — a key never removes a capability, it only saves
you the tick (or the untick) you would otherwise give every single time. The rest patch a decision the
**desktop** makes — and sometimes refuses to: a GNOME, MATE or Cinnamon
session keeps its dark-mode answer in `dconf`, which zen-def never reads (no
subprocess, no D-Bus), so `theme: "auto"` had exactly one answer for such a
desktop and it was always *light*.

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
`internal/config/config.go`, so the README, the tests and the code all quote
the same one.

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

The file is looked for in the portable order: next to the executable, then the
working directory (which is the repository root when you run
`go run ./cmd/zen-def`), then `$XDG_CONFIG_HOME/zen-def/`. A `portable.dat`
next to the executable stops the search there, so a suite on a USB stick never
leaves settings in `$HOME`. Whichever file was read is the one a change is
written back to; when there was none, the first writable location gets it.
Which file is in charge — the one that was read, or the one a change would
be written to — every repaired value, and the theme verdict, are printed to
stderr at startup.
Under `ZENDEF_ROOT` (the fixture mode) only the rooted path is read, so a demo
tree never picks up, or writes, your real settings.

### What zen-def deliberately does not do

* **No subprocesses.** Nothing in the program runs `gio`, `xdg-mime`, `zenity`
  or a file manager; `os/exec` appears only in `_test.go`, and `./check-gates.sh`
  enforces it alias-aware, not by literal grep (`make gates`). The path chooser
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

---

## Building and testing

```
make all            # gates + vet + tests
make bin            # bin/zen-def
make gates          # the two rules — no subprocesses, one file writer — plus the
                    # checker's selftest (all three run ./check-gates.sh)
make gate-selftest  # checks the checker: aliased imports, syscall traps, comment false positives
make fmt            # go fmt ./...
make short          # tests that need no system MIME database or oracle tools
make race           # go test -race ./... (the timing tests relax under it)
make interop        # the oracle-backed tests (skips missing tools)
go test -race ./internal/... -count=1
```

Running it over a fixture filesystem — the real code, the real plan/apply
path, and nothing of your own registry at risk:

```
make demo-rooted                 # testdata/root-fixture
make demo-rooted Root=<dir>      # any tree shaped like it
make demo-scratch                # a throwaway $HOME, the real /usr/share
```

`demo-rooted` pins `HOME=/home/user`, because `ZENDEF_ROOT` prefixes *every*
path the environment hands out and the demo user lives at
`<root>/home/user`.

The end-to-end proof is `internal/ui/story_test.go`: it drives the real Model
through the wizard in a scratch `$HOME`, writes for real, and then asks
`gio`, `xdg-mime`, `update-desktop-database`, `desktop-file-validate` and
`xdg-settings` — each under `env -i HOME=<scratch>` — whether they agree. It
is skipped under `-short` or when a tool is missing.

---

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

---

## Layout

```
cmd/zen-def/        the window's entry point — and the one config.Load
internal/xdg/       $XDG_* · layer order · locale · file modes (modes.go) ·
                    ZENDEF_ROOT · ColourScheme()
internal/config/    the settings file · its search order · its ranges
internal/mime/      the type universe · globs · sniff · roles
internal/desktop/   .desktop parsing and rendering · the key vocabulary
                    (keys.go) · mimeinfo.cache · icons
internal/mimeapps/  the registry document · the plans · the registry's file writer
internal/ui/        all state and all Gio: model.go (types tab),
                    appmodel.go + entryops.go + settings.go + density.go +
                    flow.go (decisions, no gioui),
                    appearance.go (the palettes, no gioui), layout.go (the frame,
                    zoom and theme sync), scroll.go (wheel multiplier),
                    keys.go (Ctrl +/-/0), types.go apps.go pathbrowser.go
                    entrydialogs.go preview.go icons.go (pixels)
testdata/           fixtures, goldens, and root-fixture/ (a whole fake box)
packaging/          zen-def.desktop (passes desktop-file-validate) + zen-def.svg
check-gates.sh      the two safety gates, alias-aware — plus the selftest that
                    checks the checker (`make gates` runs both)
config.json         this checkout's settings: zoom, scroll_speed, theme
config.json.example every key with its shipped default, commented by example
```

Two files may write to disk, and the gate names both: `internal/mimeapps/apply.go`
writes your registry (one atomic write, one ordering rule, one receipt) and
`internal/config/config.go` writes zen-def's own settings, which are not part
of that document and must not pretend to be. The modes they create files and
directories with are not theirs either — both ask `internal/xdg/modes.go`, the
one place a permission is named.

Writes are ordered by increasing commitment — `.desktop` → `mimeinfo.cache` →
`mimeapps.list` → `helpers.rc` — so a failure part-way through leaves a state
you can finish from, and the receipt says which file stopped it. Removing an
entry reverses the first and last of those: the registry is cleaned first and
the file is deleted last, because the delete is the only step you cannot undo.

After a write that touches the registry, the status line quotes what the
registry answers *now* and which file owns that answer, never what the button
intended. A plan that only rewrote the cache or a helper file has no registry
answer to quote, so it reports the files instead.
