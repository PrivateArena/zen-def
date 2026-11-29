// Package xdg resolves the XDG Base Directory environment once and hands out
// the path tables every other package needs: registry layer order, MIME and
// application lookup dirs, icon dirs, locale fallback candidates, and the one
// question the desktop's own settings files answer about light and dark.
//
// Contract (plan §5.1): no writes, no subprocesses, no HOME baked into the
// binary — $HOME unset is a valid state that degrades to "nothing found".
// Env.Root prefixes every path so the whole app can run against a fixture
// filesystem (ZENDEF_ROOT).
package xdg
