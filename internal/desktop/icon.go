package desktop

// icon.go resolves Icon= values to PNG files (plan §5.3, F13/F14). The index
// is built ONCE with one os.ReadDir per directory (no per-file stat() storm
// — that is selectdefaultapplication's startup problem) and is safe to
// build in a goroutine while Get is called from the UI's list rows.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"zen-def/internal/xdg"
)

// IconIndex maps lowercase icon names to PNG files over the directories
// xdg.Env.IconDirs() lists (user hicolor, the GTK theme, pixmaps, system
// hicolor — plan D10's flat fallback order). v1 indexes PNG only: the real
// breeze-dark theme holds 19905 SVG and 0 PNG (F14), so an SVG-capable index
// would be 19905 stats for zero hits until an SVG decoder lands; misses
// return "" and the UI draws a letter badge.
//
// NewIconIndex starts the scan in a goroutine and returns immediately;
// Get answers "" until the scan is done (Wait/scanReady report progress). The
// finished scan is swapped in under a mutex, so readers never see a partial
// map and -race stays clean.
type IconIndex struct {
	env xdg.Env
	// theme is the icon theme the scan was told to prefer ("" = whatever the
	// GTK settings answer). It is kept so a caller can ask what was searched;
	// the Env itself is never modified.
	theme string

	mu    sync.RWMutex
	flat  map[string]string         // lowercase name → path (non-sized layouts, first dir wins)
	sized map[string]map[int]string // lowercase name → NxN px → path (hicolor layout)
	ready bool
	dirs  int // directories ReadDir'd (one pass each; asserted in tests)

	done chan struct{} // closed when the build finishes (hit or miss)
}

// NewIconIndex starts building the index over e.IconDirs() in a background
// goroutine. It performs no IO itself beyond launching the scan.
func NewIconIndex(e xdg.Env) *IconIndex { return NewIconIndexTheme(e, "") }

// NewIconIndexTheme is NewIconIndex with the icon theme NAMED instead of
// detected: theme is the settings file's `icon_theme`, "" is today's
// detection. The name travels as an argument (internal/desktop must not
// import internal/config), and it reaches the lookup through the Env's own
// query, e.IconDirsTheme.
func NewIconIndexTheme(e xdg.Env, theme string) *IconIndex {
	ix := &IconIndex{env: e, theme: theme, done: make(chan struct{})}
	go ix.build()
	return ix
}

// Theme is the icon theme the index prefers: "" when it detects one from the
// desktop's settings, otherwise the name the caller passed.
func (ix *IconIndex) Theme() string { return ix.theme }

// Wait blocks until the initial scan has finished.
func (ix *IconIndex) Wait() { <-ix.done }

// scanReady reports whether the initial scan has finished. Test-only accessor:
// production asks Wait, and the field itself cannot be read without the lock.
func (ix *IconIndex) scanReady() bool {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return ix.ready
}

// DirsScanned counts the directories the scan ReadDir'd (each exactly once);
// meaningful after Wait.
func (ix *IconIndex) DirsScanned() int {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return ix.dirs
}

func (ix *IconIndex) build() {
	defer close(ix.done)
	flat := map[string]string{}
	sized := map[string]map[int]string{}
	seen := map[string]bool{}
	dirs := 0
	for _, root := range ix.env.IconDirsTheme(ix.theme) {
		if seen[root] {
			continue
		}
		n, _ := ix.scan(flat, sized, seen, root, 0, 0)
		dirs += n
	}
	ix.mu.Lock()
	ix.flat, ix.sized, ix.dirs, ix.ready = flat, sized, dirs, true
	ix.mu.Unlock()
}

// scan reads one directory exactly once and descends at most two levels,
// which is the whole hicolor layout (<theme>/<SxS>/<context>/<name>.png)
// plus the flat layouts (pixmaps/, theme roots with loose files). Errors
// (missing dirs) are not fatal — the dir simply contributes nothing.
func (ix *IconIndex) scan(flat map[string]string, sized map[string]map[int]string, seen map[string]bool, dir string, px, depth int) (int, error) {
	if seen[dir] {
		return 0, nil // same directory reached twice (overlapping IconDirs)
	}
	seen[dir] = true
	des, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	count := 1
	for _, de := range des {
		p := filepath.Join(dir, de.Name())
		if de.IsDir() {
			cpx := px
			if px == 0 { // <theme>/48x48/… — the size lives in the first level
				if n := parseIconSize(de.Name()); n > 0 {
					cpx = n
				}
			}
			if depth < 2 {
				n, _ := ix.scan(flat, sized, seen, p, cpx, depth+1)
				count += n
			}
			continue
		}
		// PNG only in v1 (F14); the extension is matched case-insensitively,
		// the NAME is indexed lowercase (real Icon= values spell "Alacritty").
		ext := strings.ToLower(filepath.Ext(de.Name()))
		if ext != ".png" {
			continue
		}
		key := strings.TrimSuffix(strings.ToLower(de.Name()), ext)
		if key == "" {
			continue
		}
		if px > 0 {
			m := sized[key]
			if m == nil {
				m = map[int]string{}
				sized[key] = m
			}
			if _, dup := m[px]; !dup {
				m[px] = p
			}
			continue
		}
		if _, dup := flat[key]; !dup {
			flat[key] = p
		}
	}
	return count, nil
}

// Get resolves one raw Icon= value (theme name OR absolute path, F13) to a
// PNG path, or "" when nothing matches — the caller then draws the letter
// badge (F14: 8 of 85 visible apps resolve nowhere, 12 are SVG-only).
//
//   - an absolute name is returned Root-resolved when that file exists
//     (the portable-app case, T1); "" when it does not;
//   - a theme name is looked up lowercase: the size-aware index first —
//     exact NxN hit, else the closest size ≥ px, else the largest — then the
//     flat index (pixmaps and loose theme files);
//   - before the initial scan finished, "" (a miss, never a block).
//
// px ≤ 0 means "any size, prefer the smallest". Get only reads maps (plus
// the one stat for absolute paths): O(1) per row, safe under concurrency.
func (ix *IconIndex) Get(name string, px int) string {
	if name == "" {
		return ""
	}
	if filepath.IsAbs(name) {
		p := ix.env.ResolvePath(name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
		return ""
	}
	key := strings.ToLower(name)
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	if !ix.ready {
		return ""
	}
	if m := ix.sized[key]; len(m) > 0 {
		if p := nearestSize(m, px); p != "" {
			return p
		}
	}
	return ix.flat[key]
}

// nearestSize picks the exact size, else the smallest size ≥ px, else the
// largest available; px ≤ 0 picks the smallest.
func nearestSize(m map[int]string, px int) string {
	sizes := make([]int, 0, len(m))
	for s := range m {
		sizes = append(sizes, s)
	}
	sort.Ints(sizes)
	if px <= 0 {
		return m[sizes[0]]
	}
	for _, s := range sizes {
		if s >= px {
			return m[s]
		}
	}
	return m[sizes[len(sizes)-1]]
}

// parseIconSize reads the "48x48" (and "22x22@2") directory names of the
// hicolor layout; 0 = not a size directory ("apps", "scalable", "legacy").
func parseIconSize(name string) int {
	digits, _, ok := strings.Cut(name, "x")
	if !ok || digits == "" {
		return 0
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// GuessIcon implements the F13 portable-app icon hunt for one binary path
// (the wizard's "we found the icon that ships with the app" moment). The
// candidates are returned in plan order, existing files first-wins for the
// caller:
//
//	<dir>/chrome/icons/default/default{256,128,48}.png    (Betterbird shape)
//	<dir>/browser/chrome/icons/default/default{256,128,48}.png (Firefox shape)
//	<dir>/icons/*.png
//	<dir>/<name>.png, <dir>/<name>.ico
//
// and always the theme-name guess "<name>" (extension stripped) last, so the
// caller can fall back to Icon=<name> when the portable tree has none. The
// returned paths are Root-resolved (ZENDEF_ROOT fixtures, F32). Read-only.
func GuessIcon(e xdg.Env, binary string) []string {
	binary = strings.TrimSpace(binary)
	if binary == "" {
		return nil
	}
	binary = filepath.Clean(binary)
	name := filepath.Base(binary)
	dir := filepath.Dir(binary)
	theme := strings.TrimSuffix(name, filepath.Ext(name))

	var out []string
	push := func(p string) {
		rp := e.ResolvePath(p)
		if fi, err := os.Stat(rp); err == nil && fi.Mode().IsRegular() {
			out = append(out, rp)
		}
	}
	for _, sub := range []string{
		filepath.Join("chrome", "icons", "default"),
		filepath.Join("browser", "chrome", "icons", "default"),
	} {
		for _, sz := range []int{256, 128, 48} {
			push(filepath.Join(dir, sub, fmt.Sprintf("default%d.png", sz)))
		}
	}
	// <dir>/icons/*.png, deterministically ordered.
	if matches, err := filepath.Glob(e.ResolvePath(filepath.Join(dir, "icons", "*.png"))); err == nil {
		sort.Strings(matches)
		out = appendUnique(out, matches)
	}
	push(filepath.Join(dir, name+".png"))
	push(filepath.Join(dir, name+".ico"))

	if len(out) == 0 && theme == "" {
		return nil
	}
	if theme != "" {
		out = append(out, theme) // the theme-name guess, last (§5.3)
	}
	return out
}

// appendUnique appends the entries of add that dst does not hold yet, keeping
// order. It is real behaviour (a first-wins list), not plain containment, so it
// stays — but the "is it already there" question is the standard library's.
func appendUnique(dst, add []string) []string {
	for _, a := range add {
		if !slices.Contains(dst, a) {
			dst = append(dst, a)
		}
	}
	return dst
}
