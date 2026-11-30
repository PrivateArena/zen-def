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

.PHONY: all build bin test short race vet fmt gates no-exec-gate single-writer-gate gate-selftest interop demo-rooted demo-scratch clean

all: gates vet test

build: $(GO) build $(PKGS)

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

clean:
	rm -rf bin
