package xdg

import "io/fs"

// This file is the ONE place that names the permissions zen-def gives to the
// files and directories it creates. Two writers exist (the Makefile's
// single-writer-gate names them: internal/mimeapps/apply.go for the user's
// MIME registry and internal/config/config.go for zen-def's own settings), and
// each used to spell its own modes, which is how two policies became two
// answers to one question. Both now ask xdg, which owns the filesystem facts.
//
// Both writers keep the mode of a file they replace: a permission the user chose
// is never widened (F3: the live registry is 0600 or 0640 or 0644 and stays
// whatever it is). These constants are CREATION modes only.
const (
	// UserRegistryFileMode is the mode of a registry file zen-def creates —
	// mimeapps.list, a user .desktop entry, a shadow, helpers.rc. It is 0600,
	// GLib's own choice: the file is private user preference data in the user's
	// own tree, nothing on the box needs to read it, and a narrower default is
	// the only direction a mistake cannot undo. The registry writer also uses it
	// for the scratch file it renames into place.
	UserRegistryFileMode fs.FileMode = 0o600
	// UserRegistryDirMode is the mode of a directory the registry writer has to
	// create on the way to one of those files ($DataHome/applications, a
	// $ConfigHome that does not exist yet). Private for the same reason.
	UserRegistryDirMode fs.FileMode = 0o700
	// UserSettingsFileMode is the mode of zen-def's own settings file. It stays
	// world-readable (0644) on purpose: a settings file holds no secret (zoom,
	// scroll speed, theme, role labels), users DO put it under version control or
	// symlink it between machines, and a support question is answerable by anyone
	// who can read the profile. Changing it would break both habits silently.
	UserSettingsFileMode fs.FileMode = 0o644
	// UserSettingsDirMode is the mode of the directory holding it. 0755 is the
	// normal XDG permission for $ConfigHome/<app>: the directory is not the
	// secret, the search order may be walked by another tool, and every other
	// application in the same place uses it.
	UserSettingsDirMode fs.FileMode = 0o755
)
