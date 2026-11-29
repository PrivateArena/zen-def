// Package mime is the type universe: the ~1106 known types plus every type
// referenced by an installed entry or a registry key, which the freedesktop
// database alone does not cover (x-scheme-handler/* exists nowhere in it).
//
// Contract (plan §5.2): read-only, sorted, allocation-light, no cgo, no
// gpgme, no subprocesses. A type that shared-mime-info does not know is
// displayable and writable, never dropped. Comparisons go through Normalize.
package mime
