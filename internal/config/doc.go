// Package config owns zen-def's own settings file: what it is called, where it
// may live, what the values mean and what a sane value is.
//
// Contract (plan §5.5, "decisions, not pixels"): this package is the only place
// that knows the settings' RANGE and their SEARCH ORDER. The UI asks a Model
// for a number and paints with it; it never decides whether 3.7 is a legal
// scroll multiplier — this file does.
//
// Two rules from the plan survive here:
//
//   - no hardcoded paths: the user-facing candidate comes from xdg.Env, so a
//     rooted demo (ZENDEF_ROOT, D18) reads a fake tree instead of the real
//     $XDG_CONFIG_HOME;
//   - a broken settings file is a note, never a crash. zen-def is a tool that
//     edits other people's configuration; it must not die because its own had
//     a comma in the wrong place.
//
// The search order is the portable one (skill: portable-design): binary
// directory, then working directory, then the user's config directory — and a
// portable.dat next to the executable stops the search at the second entry,
// so a suite on a USB stick never leaves settings behind in $HOME.
package config
