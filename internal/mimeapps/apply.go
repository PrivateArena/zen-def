package mimeapps

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// This file is the module's only disk writer. make single-writer-gate fails if a
// mutation call appears anywhere else, which is what keeps one atomic-write
// implementation, one ordering rule and one honest receipt (D13).
//
// The sequence per file, in the order the caller listed them (§5.4):
//
//	re-read and compare the sha256 captured when the plan was made
//	MkdirAll(dir, 0700)
//	symlink → write THROUGH the resolved target (F12: dotfiles repositories)
//	temp file in the same directory, ".name.zen-def-<n>.tmp", O_CREATE|O_EXCL
//	write, Sync, Chmod to the ORIGINAL mode (0600 for a new file), Rename
//	open(dir), Sync
//
// A fingerprint mismatch stops everything before the first byte is written. An
// I/O failure stops the list and leaves the earlier files as they are: the
// ordering rule the caller follows (plan → cache → registry → helper) makes
// "registered but not yet default" a finishable state, and "half a registry" not.

const (
	// newFileMode is what a file we create gets (GLib's own choice). An existing
	// file always keeps its mode — we never widen it (F3: the live registry is
	// 0644 and stays 0644; a competitor changed 0640 to 0644).
	newFileMode fs.FileMode = 0o600
	// dirMode is for directories that do not exist yet.
	dirMode fs.FileMode = 0o700
	// tempInfix marks a scratch file. The leading dot and the ".tmp" ending keep
	// it out of every "*.list" and "*.desktop" glob, and it is removed on every
	// path, so nothing is left behind for a watcher to find.
	tempInfix = ".zen-def-"
)

// Write is one file the tool intends to put on disk: the bytes, the mode, and
// the fingerprint of the bytes the plan was derived from.
//
// Mode 0 means "keep what the file has; use 0600 if it is new". BaseHash is the
// sha256 of the content the plan was built from (Doc.Hash); the zero value means
// "no staleness check" and is only right for a file rendered from scratch whose
// previous content nobody read.
//
// Delete turns the entry into a REMOVAL of Path instead of a write: this is the
// module's only delete primitive, so "Remove local entry…" (phase 7) goes
// through the same fingerprint check, the same ordering and the same receipt as
// every other mutation instead of calling os.Remove from the UI.
type Write struct {
	Path     string
	Bytes    []byte
	Mode     fs.FileMode
	BaseHash [32]byte
	Delete   bool
}

// ApplyAll writes the list in order and stops at the first failure. It is the
// only function in the module that changes the filesystem.
func ApplyAll(ws []Write) (Receipt, error) {
	var r Receipt

	// Pass 1: fingerprint every target before touching anything, so a stale plan
	// cannot even write its first file (§5.4: "write nothing further").
	for _, w := range ws {
		cur, err := readCurrent(w.Path)
		if err != nil {
			r.Skipped = append(r.Skipped, w.Path)
			return r, err
		}
		if w.BaseHash != [32]byte{} && sha256.Sum256(cur) != w.BaseHash {
			for _, s := range ws {
				r.Skipped = append(r.Skipped, s.Path)
			}
			return r, fmt.Errorf(
				"%s changed since this plan was made — the plan is stale and nothing was written (%s)",
				w.Path, fingerprintText(cur, w.BaseHash))
		}
	}

	for i, w := range ws {
		if w.Path == "" {
			return r, fmt.Errorf("mimeapps: write %d has no path", i)
		}
		if w.Delete {
			w.Bytes = nil // a removal has no content to compare or write
		}
		res, err := writeOne(w)
		r.Notes = append(r.Notes, res.notes...)
		if err != nil {
			r.Skipped = append(r.Skipped, w.Path)
			for _, rest := range ws[i+1:] {
				r.Skipped = append(r.Skipped, rest.Path)
			}
			r.Notes = append(r.Notes, fmt.Sprintf("stopped at %s: %v", w.Path, err))
			return r, fmt.Errorf("stopped at %s: %w", w.Path, err)
		}
		if res.unchanged {
			r.Skipped = append(r.Skipped, w.Path)
			continue
		}
		r.Written = append(r.Written, w.Path)
	}
	return r, nil
}

// result is what one file write produced.
type result struct {
	unchanged bool
	notes     []string
}

// removeOne deletes one file. A missing file is "already done", not an error:
// the plan said "this must not exist", and it does not.
//
// A symlink is UNLINKED, never followed: the user's dotfile repository holds
// the real bytes (F12), and deleting an entry means "this application is no
// longer registered here", not "destroy the file the link points at".
func removeOne(w Write) (result, error) {
	var res result
	if _, err := os.Lstat(w.Path); err != nil {
		if cannotExist(err) {
			res.unchanged = true
			return res, nil
		}
		return res, fmt.Errorf("%s: %w", w.Path, err)
	}
	if fi, err := os.Lstat(w.Path); err == nil && fi.IsDir() {
		return res, fmt.Errorf("%s is a directory, not an entry", w.Path)
	}
	if err := os.Remove(w.Path); err != nil {
		return res, fmt.Errorf("%s: %w", w.Path, err)
	}
	dir := filepath.Dir(w.Path)
	if err := syncDir(dir); err != nil {
		res.notes = append(res.notes, fmt.Sprintf("could not fsync %s: %v", dir, err))
	}
	return res, nil
}

// writeOne performs one atomic write.
func writeOne(w Write) (result, error) {
	if w.Delete {
		return removeOne(w)
	}
	var res result
	target, viaSymlink := writeTarget(w.Path)

	cur, fi, err := readExisting(target)
	if err != nil {
		return res, fmt.Errorf("%s: %w", w.Path, err)
	}
	if fi != nil && fi.IsDir() {
		return res, fmt.Errorf("%s is a directory", target)
	}
	if fi != nil && bytes.Equal(cur, w.Bytes) {
		// The disk already says exactly this. Rewriting it would churn the
		// mtime of a file the user did not ask us to touch (§5.4).
		res.unchanged = true
		return res, nil
	}

	// An existing file ALWAYS keeps its own mode (F3: the live registry is 0644
	// and stays 0644; a competitor turned 0640 into 0644). Write.Mode is the
	// creation mode for a file that does not exist yet, defaulting to 0600.
	mode := w.Mode
	if fi != nil {
		mode = fi.Mode().Perm()
	} else if mode == 0 {
		mode = newFileMode
	}

	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return res, fmt.Errorf("%s: %w", dir, err)
	}
	if viaSymlink != "" {
		res.notes = append(res.notes, fmt.Sprintf("wrote through symlink %s -> %s (F12)", w.Path, target))
	}

	tmp, f, err := createTemp(dir, filepath.Base(target))
	if err != nil {
		return res, fmt.Errorf("%s: %w", w.Path, err)
	}
	defer os.Remove(tmp) // no-op once the rename succeeded

	if _, err := f.Write(w.Bytes); err != nil {
		f.Close()
		return res, fmt.Errorf("%s: %w", tmp, err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return res, fmt.Errorf("%s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		return res, fmt.Errorf("%s: %w", tmp, err)
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return res, fmt.Errorf("%s: %w", tmp, err)
	}
	if err := os.Rename(tmp, target); err != nil {
		return res, fmt.Errorf("%s: %w", target, err)
	}
	if err := syncDir(dir); err != nil {
		// The bytes are in place under the right name; a lost directory fsync is
		// a durability nit, not a failed write.
		res.notes = append(res.notes, fmt.Sprintf("could not fsync %s: %v", dir, err))
	}
	return res, nil
}

// createTemp makes the scratch file next to the target with O_EXCL, so a race or
// a leftover can never be silently overwritten.
func createTemp(dir, base string) (string, *os.File, error) {
	for attempt := 0; attempt < 8; attempt++ {
		tmp := filepath.Join(dir, tempName(base, attempt))
		f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, newFileMode)
		if err == nil {
			return tmp, f, nil
		}
		if !os.IsExist(err) {
			return "", nil, err
		}
	}
	return "", nil, fmt.Errorf("cannot find a free temporary name in %s", dir)
}

// tempName is ".<name>.zen-def-<n>.tmp".
func tempName(base string, n int) string {
	return "." + base + tempInfix + strconv.Itoa(n) + ".tmp"
}

// syncDir flushes the directory entry so the rename survives a crash.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// writeTarget resolves a symlinked target to the file to actually replace
// (F12: xdg-mime realpaths the file and GLib writes through it; a competitor
// replaced the symlink with a regular file and destroyed the user's layout).
// The second return value is the link itself when we followed one.
func writeTarget(path string) (target, link string) {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return path, ""
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real, path
	}
	// A dangling link: keep the link and write where it points, which is what
	// "write through the symlink" means for a file that does not exist yet.
	if dst, err := os.Readlink(path); err == nil {
		if !filepath.IsAbs(dst) {
			dst = filepath.Join(filepath.Dir(path), dst)
		}
		return filepath.Clean(dst), path
	}
	return path, path
}

// readCurrent returns the bytes a Write would replace, following symlinks. A
// missing file reads as empty, which matches what Doc.Hash recorded for a file
// that did not exist when the plan was made.
func readCurrent(path string) ([]byte, error) {
	target, _ := writeTarget(path)
	data, err := os.ReadFile(target)
	if err != nil {
		if cannotExist(err) {
			return nil, nil // there is nothing to compare against yet
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return data, nil
}

// readExisting is readCurrent plus the stat that tells us the mode.
func readExisting(path string) ([]byte, fs.FileInfo, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		fi, serr := os.Stat(path)
		if serr != nil {
			return nil, nil, serr
		}
		return data, fi, nil
	}
	if cannotExist(err) {
		return nil, nil, nil
	}
	return nil, nil, err
}

// cannotExist reports "this file is not there", including the case where a
// parent in the path is not a directory: the file cannot exist either way, and
// the failure to CREATE it is reported by the writer, not by the fingerprint.
func cannotExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// fingerprintText explains a mismatch without dumping the file.
func fingerprintText(cur []byte, want [32]byte) string {
	return fmt.Sprintf("sha256 %x != planned %x", sha256.Sum256(cur), want)
}

// PatchKV returns the Write that sets key=value in a small key=value file that is
// not a registry — helpers.rc today — using the same line-preserving document
// model, so the module has no second INI writer (§4).
//
// The key is matched literally in whatever section already holds it (helpers.rc
// has none); an absent key is appended at the end of the file without creating a
// section, which is what xdg-settings' own "grep -v then echo" rewrite produces,
// minus the lost comments.
func PatchKV(path, key, value string) (Write, error) {
	if strings.TrimSpace(key) == "" {
		return Write{}, fmt.Errorf("mimeapps: PatchKV needs a key")
	}
	if strings.ContainsAny(key, "=\n\r") {
		return Write{}, fmt.Errorf("mimeapps: %q is not a key", key)
	}
	d, err := Missing(path, newFileMode)
	if err != nil {
		return Write{}, err
	}
	d.SetLoose(key, value)
	return Write{
		Path:     d.Path,
		Bytes:    d.Encode(),
		Mode:     d.Mode,
		BaseHash: d.Hash(),
	}, nil
}
