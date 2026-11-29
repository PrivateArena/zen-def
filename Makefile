# zen-def — Default Applications editor
# Gates are the cheap guarantee that the two hard rules never rot:
#   no-exec-gate        -> nothing in internal/ or cmd/ may spawn a subprocess
#   single-writer-gate  -> nothing may mutate the disk except the two writers
#                          named below: internal/mimeapps/apply.go (the user's
#                          MIME registry: one atomic write, one ordering rule,
#                          one receipt) and internal/config/config.go (zen-def's
#                          own settings file, which is not part of that
#                          document and must not pretend to be).

GO      ?= go
BIN     := bin/zen-def
CMD     := ./cmd/zen-def
PKGS    := ./...
RUNTIMESRC := internal cmd

.PHONY: all build bin test short vet fmt gates no-exec-gate single-writer-gate interop demo-rooted demo-scratch clean

all: gates vet test

build: $(GO) build $(PKGS)

bin:
	$(GO) build -o $(BIN) $(CMD)

test:
	$(GO) test $(PKGS)

# tests that do not need the system shared-mime-info / oracle tools
short:
	$(GO) test -short $(PKGS)

vet:
	$(GO) vet $(PKGS)

fmt:
	$(GO) fmt $(PKGS)

gates: no-exec-gate single-writer-gate

no-exec-gate:
	@out=$$(grep -rn --include='*.go' --exclude='*_test.go' -E '(^|[^[:alnum:]_./])os/exec|"os[/]exec"' $(RUNTIMESRC) 2>/dev/null || true); \
	if [ -n "$$out" ]; then echo "FAIL: subprocess use in runtime code:"; echo "$$out"; exit 1; fi
	@echo "OK   no-exec-gate (runtime code spawns no subprocesses)"

single-writer-gate:
	@out=$$(grep -rn --include='*.go' --exclude='*_test.go' -E '\bos\.(Create|OpenFile|WriteFile|Rename|RenameFile|Remove|RemoveAll|Mkdir|MkdirAll|Truncate|Chmod|Chown)\(' internal cmd 2>/dev/null | grep -v '^internal/mimeapps/apply.go:' | grep -v '^internal/config/config.go:' || true); \
	if [ -n "$$out" ]; then echo "FAIL: disk mutation outside apply.go and config.go:"; echo "$$out"; exit 1; fi
	@echo "OK   single-writer-gate (one registry writer, one settings writer, both named)"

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
