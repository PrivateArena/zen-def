# zen-def — Default Applications

A small Linux desktop tool that answers one question honestly — *what opens
this, and why?* — and lets you change the answer. It is a Gio GUI over the
freedesktop MIME registry: it reads the XDG layers, shows who owns each
decision, and writes byte-preserving files when you tell it to.

The headline use case is the binary that ships no `.desktop` file: a portable
Firefox, an AppImage, a script in `~/bin`. Every other tool of its kind can only
list what is already registered; zen-def registers the missing entry, rebuilds
the desktop database so consumers can actually see it, and makes it the default —
including Xfce's separate *helper* mechanism, which is what
`xdg-settings get default-web-browser` reads.

## What it does

* **Types tab** — search by MIME type *or by file path*: a path is resolved by
  extension and, when no glob matches, by content, and the row says which.
* **Applications tab** — every installed entry, including the ones a desktop
  would hide, with the badges that explain why a consumer may not offer it.
* **Register portable app…** — one card, the same one *Edit entry…* draws: name,
  description, browsable icon, the types it takes over, and a live preview of the
  bytes. It writes the `.desktop` entry, regenerates `mimeinfo.cache`, sets the
  defaults, and on Xfce the `helpers.rc` entry.
* Every change is a **previewed plan**, one atomic writer, and a receipt that
  re-reads the registry and quotes what the desktop now sees.

No subprocesses, no D-Bus, no writes outside `$XDG_CONFIG_HOME` and
`$XDG_DATA_HOME`, and nothing is ever launched.

## Build and run

```
make bin          # bin/zen-def
make all          # gates + vet + tests
make demo-rooted  # the real app over testdata/root-fixture — your own registry is safe
./run.sh          # rebuild + restart on every .go save (a symlink to ../zen-run, so a
                  # fresh clone needs that sibling checkout — see the Makefile note)
```

## Install

`make install-user` puts the binary in `~/.local/bin`, the launcher entry in
`$XDG_DATA_HOME/applications`, and `assets/icons/hicolor` in `$XDG_DATA_HOME/icons`
— which is what makes `Icon=zen-def` resolve in a menu, next to the `_NET_WM_ICON`
the running window publishes by itself. `make install PREFIX=/usr DESTDIR=…` does
the same three trees system-wide. Xfce caches icon themes: a panel that keeps the
old face wants a re-login, not another install.

The mark is `assets/icons/build.py`, not a file to paint over — `make icons`
re-derives the SVG, the theme tree, the `.ico`, the `.icns` and the rasters the
binary embeds, and `make icons-check` fails if what is committed is not what it
produces.

## Configure

`config.json` — text zoom, wheel speed, palette, the Common-task bundles, and
the behaviour defaults. `config.json.example` is every key at its shipped
default.

It is read next to the executable first, then from the working directory, then
from `$XDG_CONFIG_HOME/zen-def/` — so keep it beside the binary you launch
(`bin/config.json` for `make bin` and `./run.sh`) and the same settings apply
from any directory. Only the file that was read is written back.

## Documentation

[`PROJECT_OVERVIEW.md`](PROJECT_OVERVIEW.md) is the single reference: the
architecture and file map, the data flow, every setting key, the behaviour
rules, the build/test commands and the manual oracle checklist.
