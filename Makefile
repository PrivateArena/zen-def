# zen-def — Default Applications editor
# Gates are the cheap guarantee that the two hard rules never rot:
#   no-exec-gate        -> nothing in internal/ or cmd/ may spawn a subprocess
#   single-writer-gate  -> nothing may mutate the disk except the two writers
#                          named below: internal/mimeapps/apply.go (the user's
#                          MIME registry: one atomic write, one ordering rule,
#                          one receipt) and internal/config/config.go (zen-def's
#                          own settings file, which is not part of that
#                          document and must not pretend to be).
# Both are enforced by ./check-gates.sh, which resolves per-file import aliases
# (ots "os" is os) instead of grepping literals, and ignores comments. The
# selftest builds a throwaway tree under /tmp with the shapes the old grep let
# through and asserts each one; it is fast (<0.5s) and part of `make gates`.
#
# RUN_SH_NOTE: `./run.sh` (and `FIXTURE=1 ./run.sh`) is a TRACKED SYMLINK to
# ../zen-run/zen-run.sh — a watcher that lives OUTSIDE this repository. A fresh
# clone therefore has a dangling symlink: the demo targets below (`make
# demo-rooted`, `make demo-scratch`) and `go run ./cmd/zen-def` still work, but
# the auto-rebuild loop needs the sibling zen-run checkout next to this repo.
# It is deliberately not vendored here.

GO      ?= go
BIN     := bin/zen-def
CMD     := ./cmd/zen-def
PKGS    := ./...
RUNTIMESRC := internal cmd
GATES   := ./check-gates.sh
# The icon chain: ONE name (AppID in $(CMD)/main.go), ONE generator
# (assets/icons/build.py), and everything else derived — the scalable SVG, the
# hicolor theme the desktop entry's Icon= resolves through, the .ico and .icns
# the Windows and macOS builds reference by name, and the rasters the binary
# embeds and publishes to the window manager. Nothing under assets/icons except
# build.py is edited by hand; `make icons-check` proves the committed artifacts
# still are what the generator produces.
ICONS   := assets/icons
ICONGEN := python3 $(ICONS)/build.py
# The one name, in the Makefile too: the entry's file name, the icon name the
# theme is installed under and the binary's name are all this word. Its other
# owner is AppID in $(CMD)/main.go, and cmd/zen-def/iconchain_test.go is what
# keeps the two from drifting.
APP     := zen-def
# Where `make install` puts things. PREFIX=/usr/local is the default because that
# is where a hand-built binary belongs; a packager passes PREFIX=/usr DESTDIR=...
PREFIX  ?= /usr/local
DATADIR := $(PREFIX)/share

.PHONY: all build bin test short race vet fmt gates no-exec-gate single-writer-gate gate-selftest interop demo-rooted demo-scratch icons icons-preview icons-check icon-syso install install-user clean

all: gates vet test

build:
	$(GO) build $(PKGS)

bin:
	$(GO) build -o $(BIN) $(CMD)

test:
	$(GO) test $(PKGS)

# tests that do not need the system shared-mime-info / oracle tools
short:
	$(GO) test -short $(PKGS)

# the whole suite under the race detector (the async loads: catalog, icons,
# descriptions, the repaint callback). Slow, and the timing tests relax.
race:
	$(GO) test -race $(PKGS)

vet:
	$(GO) vet $(PKGS)

fmt:
	$(GO) fmt $(PKGS)

gates: no-exec-gate single-writer-gate gate-selftest

no-exec-gate:
	@$(GATES) no-exec-gate $(RUNTIMESRC)

single-writer-gate:
	@$(GATES) single-writer-gate $(RUNTIMESRC)

# The checker checks itself: aliased imports, syscall.Exec, the verbs the old
# grep missed, and the doc-comment false positive that used to fail `make all`.
gate-selftest:
	@$(GATES) selftest

# Oracle comparison: runs xdg-mime/gio/update-desktop-database only from _test.go.
interop:
	$(GO) test -run 'Interop|Oracle' -v $(PKGS)

# The real app over a fixture filesystem (no risk to the user's registry).
#
# HOME is pinned to the fixture's user, because ZENDEF_ROOT prefixes every
# path the Env hands out: with the real $HOME the app would look in
# <root>/<real home>, and the demo tree lives at <root>/home/user.
demo-rooted:
	ZENDEF_ROOT=$${Root:-testdata/root-fixture} HOME=/home/user XDG_CONFIG_HOME= XDG_DATA_HOME= \
	XDG_CONFIG_DIRS=/etc/xdg XDG_DATA_DIRS=/usr/local/share:/usr/share XDG_CURRENT_DESKTOP=XFCE \
	XDG_MENU_PREFIX=xfce- LANG=en_US.UTF-8 $(GO) run $(CMD)

# The real app with a disposable HOME but the real /usr/share.
demo-scratch:
	HOME=$$(mktemp -d) $(GO) run $(CMD)

# -------------------------------------------------------------- the icon chain

# Re-derive every artifact from the mark's numbers. Commit what it writes: the
# PNGs are embedded by //go:embed, so an edited build.py whose rasters were not
# rebuilt ships the OLD picture from a binary that compiles and tests green.
icons:
	$(ICONGEN)

# The same run plus the dark/light contact sheet, and where to look at it. The
# 16 px column is the one that decides whether a mark works at all.
icons-preview:
	$(ICONGEN) --preview
	@echo "read $(ICONS)/preview-app.png"

# The staleness check that survives a git clone (a clone stamps every file with
# the same second, so mtimes say nothing): regenerate into a scratch directory
# and compare bytes. Skips build.py, the two hand-written launcher directories and
# the embed package — nothing generated is derived from those, and none of them is
# derived from the mark.
icons-check:
	@d=$$(mktemp -d); trap 'rm -rf "$$d"' EXIT; $(ICONGEN) --out "$$d" >/dev/null; \
	diff -r -x build.py -x linux -x macos -x '*.go' "$$d" $(ICONS) || { \
		echo "icons: what is committed is not what $(ICONGEN) produces — run 'make icons'"; exit 1; }
	@echo "icons: every artifact matches the mark in $(ICONS)/build.py"

# The Windows resource, from the .ico the generator writes. rsrc numbers the first
# group icon it emits 1, which is the id Gio loads; cmd/zen-def's winres_test.go
# reads the file back and fails if that ever stops being true, so the file is
# COMMITTED (and arch-named, so it is never linked into a Windows build of another
# machine type). Needs: go install github.com/akavel/rsrc@latest.
icon-syso:
	cd $(CMD) && go generate .

# Install for the running user, no root: the binary in ~/.local/bin, the entry and
# the hicolor fragments under $${XDG_DATA_HOME}. This is what makes Icon=$(APP)
# resolve in a menu, and it is the target to re-run while developing — a panel
# caches themes, so a face that did not change after this wants a re-login.
#
# Only $(APP)'s own files are pruned before the copy: these hicolor fragments are
# shared with every other per-user icon, and a delete of the whole theme would
# take a neighbour's artwork with it. Pruning is not cosmetic — a zen-def.png left
# over from a wider size ladder keeps resolving, and nothing says it is stale.
install-user: bin
	@xdg=$${XDG_DATA_HOME:-$$HOME/.local/share}; \
	install -Dm755 $(BIN) "$$HOME/.local/bin/$(APP)"; \
	mkdir -p "$$xdg/icons" "$$xdg/applications"; \
	{ find "$$xdg/icons/hicolor" -name '$(APP).*' -delete 2>/dev/null || true; }; \
	cp -r $(ICONS)/hicolor "$$xdg/icons/"; \
	install -m644 $(ICONS)/linux/$(APP).desktop "$$xdg/applications/"; \
	if [ -f "$$xdg/icons/hicolor/index.theme" ]; then gtk-update-icon-cache -q "$$xdg/icons/hicolor"; fi; \
	command -v update-desktop-database >/dev/null && update-desktop-database "$$xdg/applications" || true; \
	echo "installed $(APP) in $$HOME/.local/bin and $$xdg"

# System-wide install (the same three trees under $(PREFIX)), for a package or a
# box where the toolchain is a different person's problem. DESTDIR staging runs
# the same copy without touching the host's icon cache.
install: bin
	install -Dm755 $(BIN) $(DESTDIR)$(PREFIX)/bin/$(APP)
	install -Dm644 $(ICONS)/linux/$(APP).desktop $(DESTDIR)$(DATADIR)/applications/$(APP).desktop
	@mkdir -p $(DESTDIR)$(DATADIR)/icons
	@{ find $(DESTDIR)$(DATADIR)/icons/hicolor -name '$(APP).*' -delete 2>/dev/null || true; }
	cp -r $(ICONS)/hicolor $(DESTDIR)$(DATADIR)/icons/
	@if [ -z "$(DESTDIR)" ] && [ -f $(DATADIR)/icons/hicolor/index.theme ]; then \
		gtk-update-icon-cache -q $(DATADIR)/icons/hicolor || true; \
	fi

clean:
	rm -rf bin
