package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// App is one installed application as the catalog sees it. The field set
// follows plan §5.3; the additions (Argv0, ExecQuoted, ExecProblem,
// Siblings, Problems) are the data the Applications tab badges print and
// are documented at each field.
type App struct {
	ID          string // file base name, e.g. "firefox.desktop" — the key of the catalog
	Name        string // locale-resolved
	GenericName string
	Comment     string
	Icon        string // RAW Icon= value: theme name OR absolute path (F13); never resolved here
	Exec        string // verbatim Exec value (unescaped), not expanded
	Categories  string // ";"-joined Categories list, kept as one display string
	Mimes       []mime.Type
	Terminal    bool
	NoDisplay   bool
	Hidden      bool

	Origin     xdg.LayerKind // LayerUserApps / LayerSystemApps of the winning file
	SourcePath string        // the file this App was read from (Root-prefixed)

	Argv0        string    // unquoted first token of Exec — the binary the entry launches
	LaunchTarget string    // absolute Argv0 with Root applied (rooted fixtures); the written name when relative
	ExecQuoted   bool      // Argv0 was written quoted or backslash-escaped (UI badge)
	ExecState    ExecState // reachability verdict (F20)
	ExecProblem  string    // the os error behind a non-OK state, when there is one

	Siblings []string // ids of OTHER entries sharing this binary ("firefox" vs "firefox-wayland")
	Problems []string // recorded parse problems (missing Name, malformed lines…)

	entry Entry // kept for 4b: edit-in-place (Q2) needs the raw keys back
}

// Entry returns the parsed entry behind this app — the raw key set, locale
// variants and parse problems. Phase 4b (renderers, edit-in-place) reads it
// back from here instead of re-parsing the file.
func (a *App) Entry() Entry { return a.entry }

// Claims reports whether the entry declares this MIME type. Comparison is
// on normalised types (F23): the entry's list is normalised at parse, the
// argument is normalised here.
func (a *App) Claims(t mime.Type) bool {
	want := mime.Normalize(t)
	for _, m := range a.Mimes {
		if m == want {
			return true
		}
	}
	return false
}

// HandlesFiles reports whether the Exec line can receive a file argument
// (plan §5.3: %f %F %u %U %d %D %n %i).
func (a *App) HandlesFiles() bool { return HasFieldCode(a.Exec, fileCodes...) }

// HandlesURLs reports whether the Exec line can receive a URL (%u %U).
func (a *App) HandlesURLs() bool { return HasFieldCode(a.Exec, urlCodes...) }

// CatalogRank is the sort bucket Catalog orders by: 0 = visible with a
// reachable Exec, 1 = visible but damaged (no Exec, dead binary), 2 =
// Hidden/NoDisplay. Nothing is filtered out (F20, D15); damaged and hidden
// apps simply sort last.
func (a *App) CatalogRank() int {
	switch {
	case a.Hidden || a.NoDisplay:
		return 2
	case a.ExecState == ExecOK:
		return 0
	default:
		return 1
	}
}

func (a *App) displayName() string {
	if a.Name != "" {
		return a.Name
	}
	return a.ID
}

// SkippedEntry is one *.desktop file the catalog could not turn into an App.
// Nothing is dropped silently: the UI banner counts these (F23 lesson: a
// tool that loses data without saying so cannot be trusted with the
// registry).
type SkippedEntry struct {
	Path   string
	Reason string
	Err    string // the os error text, when the skip came from one
}

// Report is what one catalog run found. Files counts every regular
// *.desktop file opened as a candidate (a shadowed duplicate loses on its
// id before being opened), so Files − Parsed == len(Skipped).
type Report struct {
	Skipped []SkippedEntry
	Files   int
	Parsed  int
	Notes   []string
}

// Catalog reads every .desktop directory in e.ApplicationsDirs() — user
// first, then the data dirs left to right (plan §4: the read order mirrors
// the reader's own precedence, and leftmost wins, F25) — and returns the
// installed applications sorted for display: visible+reachable first, then
// visible+damaged, then hidden/NoDisplay; inside a bucket by display name
// then id, so later golden tests are stable.
//
// Rules (plan §5.3):
//
//   - only regular files whose name ends in ".desktop" are read; the dirs
//     also hold mimeinfo.cache, intent.cache, mimeapps.list and
//     subdirectories, all ignored;
//   - one id, one App: the FIRST file seen wins, so the user entry shadows
//     the system one with NO field merge (the second entry with the same id
//     is recorded as shadowed in Report.Notes, never merged);
//   - NOTHING is filtered out: NoDisplay, Hidden, dead Exec (F20) and
//     no-MimeType entries (F1: most of them) stay in the list, flagged, and
//     sort last;
//   - the walk is read-only (single-writer gate) and never fatal: a broken
//     file becomes a SkippedEntry, an unreadable directory a Note.
func Catalog(e xdg.Env) ([]*App, Report) {
	var rep Report
	apps := map[string]*App{}

	for _, layer := range e.ApplicationsDirs() {
		dirents, err := os.ReadDir(layer.Path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				rep.Notes = append(rep.Notes, fmt.Sprintf("%s: %v", layer.Path, err))
			}
			continue // a missing applications dir is normal; ApplicationsDirs does not stat
		}
		// os.ReadDir returns entries sorted by filename, so the walk — and
		// the report counters — are deterministic.
		for _, de := range dirents {
			name := de.Name()
			if !strings.HasSuffix(name, EntrySuffix) {
				continue // mimeinfo.cache, intent.cache, mimeapps.list, *.directory…
			}
			path := filepath.Join(layer.Path, name)
			if old, dup := apps[name]; dup {
				// Same id already taken by a HIGHER-precedence directory (the
				// user dir is walked first, then the data dirs left to right,
				// F25). The later file is the shadowed one: recorded, never
				// merged, never replaces. It is not a SkippedEntry — nothing
				// is wrong with it, it simply loses.
				rep.Notes = append(rep.Notes, fmt.Sprintf("%s is shadowed by %s (same id)", path, old.SourcePath))
				continue
			}
			if !regularEntryFile(de, path) {
				rep.Notes = append(rep.Notes, fmt.Sprintf("%s: not a regular .desktop file, ignored", path))
				continue
			}
			rep.Files++
			en, err := readEntry(e, path)
			if err != nil {
				rep.Skipped = append(rep.Skipped, SkippedEntry{Path: path, Reason: "read error", Err: err.Error()})
				continue
			}
			if reason := fatalProblem(en); reason != "" {
				rep.Skipped = append(rep.Skipped, SkippedEntry{Path: path, Reason: reason})
				continue
			}
			app := appFromEntry(en, layer.Kind, e)
			rep.Parsed++
			apps[app.ID] = app
		}
	}

	out := make([]*App, 0, len(apps))
	for _, a := range apps {
		out = append(out, a)
	}
	linkSiblings(out, &rep)

	sort.Slice(out, func(i, j int) bool {
		ri, rj := out[i].CatalogRank(), out[j].CatalogRank()
		if ri != rj {
			return ri < rj
		}
		ni, nj := strings.ToLower(out[i].displayName()), strings.ToLower(out[j].displayName())
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	return out, rep
}

// regularEntryFile: only regular files are entries. ReadDir's DirEntry
// reports lstat information, so a symlink is resolved here on purpose:
// distros ship symlinked .desktop files and the symlink's TARGET decides
// regularity (a dangling symlink is not a regular file and is skipped).
func regularEntryFile(de os.DirEntry, path string) bool {
	if de.IsDir() {
		return false
	}
	if de.Type()&os.ModeSymlink == 0 {
		return de.Type().IsRegular()
	}
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

// BinaryGroup is one launch target shared by two or more catalog ids — the
// "firefox vs firefox-wayland" case. Grouping is for DISPLAY only (plan
// §5.3, the competitor's duplicate-rows bug); the key of the catalog stays
// the id.
type BinaryGroup struct {
	Binary string // the shared LaunchTarget
	Apps   []*App // the entries, in catalog order
}

// IDs returns the member ids, sorted.
func (g BinaryGroup) IDs() []string {
	ids := make([]string, 0, len(g.Apps))
	for _, a := range g.Apps {
		ids = append(ids, a.ID)
	}
	sort.Strings(ids)
	return ids
}

// ByBinary groups the catalog by launch target and returns only binaries
// with more than one entry, sorted by binary. Entries without a parsed
// command (no Exec key) are never grouped.
func ByBinary(apps []*App) []BinaryGroup {
	by := map[string][]*App{}
	for _, a := range apps {
		if a.ExecState == ExecNoKey || a.LaunchTarget == "" {
			continue
		}
		by[a.LaunchTarget] = append(by[a.LaunchTarget], a)
	}
	targets := make([]string, 0, len(by))
	for t := range by {
		if len(by[t]) > 1 {
			targets = append(targets, t)
		}
	}
	sort.Strings(targets)
	out := make([]BinaryGroup, 0, len(targets))
	for _, t := range targets {
		out = append(out, BinaryGroup{Binary: t, Apps: by[t]})
	}
	return out
}

// linkSiblings fills App.Siblings from the ByBinary grouping and records one
// note per collision ("another entry points at this binary").
func linkSiblings(apps []*App, rep *Report) {
	for _, g := range ByBinary(apps) {
		ids := g.IDs()
		rep.Notes = append(rep.Notes, fmt.Sprintf("%s: %d entries point at this binary (%s)",
			g.Binary, len(ids), strings.Join(ids, ", ")))
		for _, a := range g.Apps {
			for _, other := range ids {
				if other != a.ID {
					a.Siblings = append(a.Siblings, other)
				}
			}
		}
	}
}

// fatalProblem returns a non-empty reason for the files that cannot be an
// App at all — no [Desktop Entry] group, or a file that yielded no keys.
// Everything else (missing Name, malformed lines) is a recorded problem,
// not a skip: the Catalog keeps going.
func fatalProblem(en Entry) string {
	for _, p := range en.Problems {
		if p == "no [Desktop Entry] group" || p == "no keys parsed (entry is empty)" {
			return p
		}
	}
	return ""
}

// appFromEntry maps a parsed Entry to the catalog shape and classifies its
// Exec with e's rooting (ZENDEF_ROOT fixtures, D18).
func appFromEntry(en Entry, origin xdg.LayerKind, e xdg.Env) *App {
	a := &App{
		ID:          en.ID,
		Name:        en.Name,
		GenericName: en.GenericName,
		Comment:     en.Comment,
		Icon:        en.Icon,
		Exec:        en.Exec,
		Categories:  strings.Join(en.Categories, ";"),
		Mimes:       en.Mimes,
		Terminal:    en.Terminal,
		NoDisplay:   en.NoDisplay,
		Hidden:      en.Hidden,
		Origin:      origin,
		SourcePath:  en.SourcePath,
		Problems:    en.Problems,
		entry:       en,
	}
	a.Argv0, a.ExecQuoted, a.ExecState, a.LaunchTarget, a.ExecProblem = classifyExecFor(a.Exec, &e)
	return a
}

// classifyExecFor implements the ExecState ladder (plan §5.3):
//
//	no Exec key           → ExecNoKey
//	absolute path         → checked through e.ResolvePath (so ZENDEF_ROOT
//	                          fixtures work): exists + executable bit,
//	                          else ExecMissing / ExecNotExecutable
//	bare / relative name  → $PATH lookup (LookPath semantics, unrooted:
//	                          $PATH belongs to the running system); nothing
//	                          found → ExecRelativeNotFound
//
// It only ever stats — the single-writer and no-exec gates both hold.
func classifyExecFor(exec string, e *xdg.Env) (argv0 string, quoted bool, st ExecState, target, problem string) {
	if strings.TrimSpace(exec) == "" {
		return "", false, ExecNoKey, "", ""
	}
	argv0, quoted, ok := execArgv0(exec)
	if !ok || argv0 == "" {
		return "", quoted, ExecNoKey, "", "Exec value has no command token"
	}
	if filepath.IsAbs(argv0) {
		target = argv0
		if e != nil {
			target = e.ResolvePath(argv0)
		}
		fi, err := os.Lstat(target)
		if err != nil {
			return argv0, quoted, ExecMissing, target, err.Error()
		}
		if !usableBinary(fi) {
			return argv0, quoted, ExecNotExecutable, target, target + " is not an executable regular file"
		}
		return argv0, quoted, ExecOK, target, ""
	}
	// Bare or relative name: display keeps the written spelling (absolute
	// but relative targets would root-resolve differently for no benefit).
	fi, exists, err := searchPath(argv0)
	if !exists {
		msg := "not found in $PATH"
		if err != nil {
			msg = err.Error()
		}
		return argv0, quoted, ExecRelativeNotFound, argv0, msg
	}
	if !usableBinary(fi) {
		return argv0, quoted, ExecNotExecutable, argv0, argv0 + " exists in $PATH but is not executable"
	}
	return argv0, quoted, ExecOK, argv0, ""
}

// searchPath walks $PATH looking for name with exec.LookPath's semantics:
// a name containing a separator is tried as-is; a candidate that exists but
// lacks the executable bit does not end the search (a later PATH hit may
// work), but is remembered so "found, not executable" stays distinguishable
// from "not found". exists reports any candidate seen at all.
func searchPath(name string) (fi os.FileInfo, exists bool, err error) {
	var best os.FileInfo
	if strings.ContainsRune(name, filepath.Separator) {
		st, stErr := os.Stat(name)
		if stErr != nil {
			return nil, false, stErr
		}
		return st, true, nil
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			dir = "."
		}
		st, stErr := os.Stat(filepath.Join(dir, name))
		if stErr != nil {
			err = stErr // reported when nothing at all was found
			continue
		}
		exists = true
		if st.Mode().IsRegular() && st.Mode().Perm()&0111 != 0 {
			return st, true, nil
		}
		if best == nil {
			best = st
		}
	}
	if best != nil {
		return best, true, nil
	}
	return nil, exists, err
}

// usableBinary: a regular file with at least one executable bit. The bits
// are checked directly instead of via unix.Access: the answer must not
// depend on which uid happens to run the tool.
func usableBinary(fi os.FileInfo) bool {
	if fi == nil || !fi.Mode().IsRegular() {
		return false
	}
	return fi.Mode().Perm()&0111 != 0
}
