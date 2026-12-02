package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/app"
)

// The icon chain is one name repeated in artifacts no compiler ever reads: the
// id the process publishes, the entry that pairs a window to it, the theme that
// holds the picture, and the two containers a Windows or macOS build names. Each
// mismatch is silent — a panel with a generic tile, a Dock with nothing — so the
// only defence is a test that walks the chain. Run from cmd/zen-def, which is why
// every path starts with ../..: the artifacts live in the repository, not beside
// the binary.
//
// Regenerate what is missing with:
//
//	python3 assets/icons/build.py
func TestIconChainAgreesOnAppID(t *testing.T) {
	// The pin has to have happened, not merely be written down somewhere.
	if app.ID != AppID {
		t.Errorf("app.ID = %q, want %q: init() must pin it before a window exists", app.ID, AppID)
	}

	// The entry's FILE NAME is the id a panel pairs the window with, so the file
	// is the first thing the chain can get wrong.
	entry := filepath.Join(icons, "linux", AppID+".desktop")
	fields := readKeys(t, entry, "=", "KEY=VALUE fields")

	if got := fields["StartupWMClass"]; got != AppID {
		t.Errorf("%s: StartupWMClass = %q, want %q: the panel cannot pair a window "+
			"to this entry, so the launcher's icon is never used", entry, got, AppID)
	}
	// Bare name, not a path: a panel that resolves through the theme only will
	// not accept anything else.
	if got := fields["Icon"]; got != AppID {
		t.Errorf("%s: Icon = %q, want the bare name %q", entry, got, AppID)
	}
	if got := fields["Exec"]; got == "" {
		t.Errorf("%s: no Exec key", entry)
	}

	for _, p := range []string{
		// The sizes a panel asks for first, and the one a HiDPI launcher scales.
		filepath.Join(icons, "hicolor", "16x16", "apps", AppID+".png"),
		filepath.Join(icons, "hicolor", "48x48", "apps", AppID+".png"),
		filepath.Join(icons, "hicolor", "scalable", "apps", AppID+".svg"),
		// Windows and macOS reference their container by name, at build time.
		filepath.Join(icons, AppID+".ico"),
		filepath.Join(icons, AppID+".icns"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: %v\nIcon=%s resolves through these files: run the generator "+
				"(python3 assets/icons/build.py) and commit what it writes", p, err, AppID)
		}
	}

	// Two names, two consumers: the icon is the mark, the executable is the
	// product an updater looks for inside the bundle.
	plist := filepath.Join(icons, "macos", "Info.plist")
	lines := readLines(t, plist)
	if got := plistString(lines, "CFBundleIconFile"); got != AppID {
		t.Errorf("%s: CFBundleIconFile = %q, want %q (the .icns is named for the mark)",
			plist, got, AppID)
	}
	if got := plistString(lines, "CFBundleExecutable"); got == "" {
		t.Errorf("%s: no CFBundleExecutable", plist)
	}
}

// icons is where the generated artifacts live, relative to this package.
const icons = "../../assets/icons"

// readKeys parses a KEY=VALUE file (a desktop entry) into its last value per key,
// ignoring comments and continuation-free lines.
func readKeys(t *testing.T, path, sep, what string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, line := range readLines(t, path) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, sep)
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	if len(out) == 0 {
		t.Fatalf("%s: no %s in it", path, what)
	}
	return out
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v\nthe icon chain is named after AppID; regenerate the artifact "+
			"with python3 assets/icons/build.py, or fix the name", path, err)
	}
	return strings.Split(string(raw), "\n")
}

// plistString returns the <string> that follows a <key>, which is how a plist is
// read without a plist library.
func plistString(lines []string, key string) string {
	want := "<key>" + key + "</key>"
	for i, l := range lines {
		if strings.TrimSpace(l) != want {
			continue
		}
		if i+1 >= len(lines) {
			return ""
		}
		v := strings.TrimSpace(lines[i+1])
		return strings.TrimSuffix(strings.TrimPrefix(v, "<string>"), "</string>")
	}
	return ""
}
