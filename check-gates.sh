#!/bin/sh
# check-gates.sh — the Makefile's two safety gates, alias-aware.
#
# The old gates were literal greps, so they had both failure modes: `import ots
# "os"` + ots.WriteFile walked straight through, os.CreateTemp/os.MkdirTemp/
# syscall.Exec/os.StartProcess were not in the verb list at all, and a doc
# COMMENT naming os.WriteFile( failed `make all`. This script resolves, per
# file, the name each of os, os/exec and syscall is imported under, then flags
# <alias>.<Verb>( calls outside the comments. Findings print as
#     <gate>: <file>:<line>: <the offending text>
# one per line; exit 0 is clean, 1 is a violation, 2 is a usage error.
#
# Same rules and the same exemptions as the Makefile text they replace:
#   no-exec-gate        runtime code spawns no subprocesses (tests excluded,
#                       they are the only place an oracle tool may run).
#   single-writer-gate  runtime code mutates the disk only in the two writers:
#                       internal/mimeapps/apply.go (the user's MIME registry)
#                       and internal/config/config.go (zen-def's own settings).
#
# Known limits, on purpose: dot-imports (`. "os"`) cannot be told from local
# calls without a parser, and block comments are not stripped — the line
# comment heuristic is what the false positive needed.
#
# Usage: check-gates.sh [gates|no-exec-gate|single-writer-gate|selftest] [dirs...]
# (dirs default to: internal cmd)

set -u

# Writer verbs: the os/syscall calls that change what is on disk. `Open` is
# NOT on the list: os.Open is O_RDONLY by definition, and flagging it would
# flag the four read sites in db.go/sniff.go/icons.go/entry.go for reading.
writer_verbs='Create|CreateTemp|OpenFile|WriteFile|Rename|RenameFile|Remove|RemoveAll|Mkdir|MkdirAll|MkdirTemp|Link|Symlink|Truncate|Chmod|Chown|StartProcess'
# exec verbs, per package: the exec package's own starters, and the syscall
# traps (Kill is here too: it is a process operation, the audit named it).
exec_exec_verbs='Command|CommandContext|Output|CombinedOutput'
syscall_exec_verbs='Exec|ForkExec|Kill'

# The files allowed to write (single-writer-gate), matched as path suffixes so
# the selftest fixture tree can exercise the exemption the same way.
exempt_files='internal/mimeapps/apply.go internal/config/config.go'

# file_aliases FILE — print "<line> <alias> <package>" for every import of os,
# os/exec or syscall, resolving the default name (dot/underscore imports come
# back under the package base name and are skipped by the scanner).
file_aliases() {
	awk '
	BEGIN { inb = 0 }
	{
		line = $0
		sub(/\/\/.*/, "", line)                     # commented-out import: gone
		if (!inb) {
			if (line ~ /^[ \t]*import[ \t]*\(/) { inb = 1; next }
			if (line !~ /^[ \t]*import[ \t]+"/ && line !~ /^[ \t]*import[ \t]+[A-Za-z_]/) next
			sub(/^[ \t]*import[ \t]+/, "", line)
		} else if (line ~ /^[ \t]*\)/) { inb = 0; next }
		gsub(/^[ \t]+|[ \t]+$/, "", line)
		if (line == "") next
		# line is:  "path"  |  alias "path"  |  . "path"  |  _ "path"
		if (substr(line, 1, 1) == "\"") { alias = ""; path = line }
		else {
			n = index(line, "\"")
			if (n == 0) next
			alias = substr(line, 1, n - 1)
			path = substr(line, n)
			gsub(/[ \t]/, "", alias)
		}
		gsub(/"/, "", path)
		if (path != "os" && path != "os/exec" && path != "syscall") next
		base = path
		sub(/^.*\//, "", base)
		if (alias == "" || alias == "." || alias == "_") alias = base
		print NR " " alias " " path
	}' "$1"
}

# is_exempt FILE — true for the two allowed writers.
is_exempt() {
	for e in $exempt_files; do
		case "$1" in
		*"$e") return 0 ;;
		esac
	done
	return 1
}

# scan_file GATE FILE — print one finding line per flagged call.
scan_file() {
	gate=$1
	file=$2
	aliases=$(file_aliases "$file")
	[ -z "$aliases" ] && return 0
	# One ERE per import alias, ORed: <alias>.<Verb>( with no word char or dot
	# in front, so a method named Rename on some other receiver cannot match.
	re=$(echo "$aliases" | awk \
		-v gate="$gate" \
		-v wv="$writer_verbs" \
		-v ev="$exec_exec_verbs" \
		-v sev="$syscall_exec_verbs" '
		{
			a = $2; p = $3
			if (p == "syscall") v = (gate == "no-exec-gate") ? sev : wv
			else if (p == "os") v = (gate == "no-exec-gate") ? "" : wv
			else v = (gate == "no-exec-gate") ? ev : ""     # os/exec
			if (v == "") next
			r = r "|(^|[^A-Za-z0-9_./])" a "\\.(" v ")\\("
		}
		END { sub(/^\|/, "", r); print r }')
	# The exec gate is also the "no os/exec import at all" rule the Makefile
	# had: at runtime even the import means a subprocess is in reach.
	if [ "$gate" = "no-exec-gate" ]; then
		echo "$aliases" | while read -r no a p _; do
			[ "$p" = "os/exec" ] && printf '%s: %s:%s: %s\n' "$gate" "$file" "$no" "$(sed -n "${no}p" "$file")"
		done
	fi
	[ -z "$re" ] && return 0
	# Strip the line comment BEFORE matching, so a comment that merely names
	# os.WriteFile( (the old false positive) cannot fail the build.
	RE="$re" GATE="$gate" awk '
	{
		line = $0
		sub(/\/\/.*/, "", line)
		if (line ~ ENVIRON["RE"]) printf "%s: %s:%d: %s\n", ENVIRON["GATE"], FILENAME, NR, $0
	}' "$file"
}

# run_gate GATE DIRS... — scan every non-test .go file under DIRS.
run_gate() {
	gate=$1
	shift
	for root in "$@"; do
		[ -d "$root" ] || { echo "check-gates: no such directory: $root" >&2; exit 2; }
		find "$root" -name '*.go' ! -name '*_test.go' -print | sort | while read -r f; do
			if [ "$gate" = "single-writer-gate" ] && is_exempt "$f"; then
				continue
			fi
			scan_file "$gate" "$f"
		done
	done
}

gate_no_exec() {
	out=$(run_gate no-exec-gate "$@")
	if [ -n "$out" ]; then
		echo "FAIL: subprocess use in runtime code:"
		echo "$out"
		exit 1
	fi
	echo "OK   no-exec-gate (runtime code spawns no subprocesses)"
}

gate_single_writer() {
	out=$(run_gate single-writer-gate "$@")
	if [ -n "$out" ]; then
		echo "FAIL: disk mutation outside apply.go and config.go:"
		echo "$out"
		exit 1
	fi
	echo "OK   single-writer-gate (one registry writer, one settings writer, both named)"
}

# ------------------------------------------------------------------ selftest ---

# selftest builds a throwaway tree under /tmp that contains exactly the shapes
# the old grep let through, plus the doc-comment false positive and the exempt
# writer, and asserts each expected hit/miss.
selftest() {
	root=$(mktemp -d) || { echo "FAIL gate-selftest: mktemp"; exit 1; }
	trap 'rm -rf "$root"' EXIT INT TERM
	mkdir -p "$root/internal/mimeapps" "$root/internal/config" "$root/pkg"

	# (1) the aliased import: invisible to the old literal grep
	cat >"$root/pkg/alias.go" <<'EOF'
package pkg

import (
	ots "os"
)

func f() error { return ots.WriteFile("/tmp/x", nil, 0o644) }
EOF
	# (2) the syscall trap
	cat >"$root/pkg/exec.go" <<'EOF'
package pkg

import "syscall"

func g() error { return syscall.Exec("/bin/true", nil, nil) }
EOF
	# (3) a verb the old list did not have
	cat >"$root/pkg/temp.go" <<'EOF'
package pkg

import "os"

func h() { _, _ = os.CreateTemp("", "x") }
EOF
	# (4) the false positive: a comment that merely names the call
	cat >"$root/pkg/comment.go" <<'EOF'
package pkg

// The old gate failed on this line: os.WriteFile( inside a doc comment is
// not a call.
func i() {}
EOF
	# (5) a clean file: the package imported, only reads performed
	cat >"$root/pkg/clean.go" <<'EOF'
package pkg

import "os"

func j() { _, _ = os.Hostname() }
EOF
	# (6) an exempt writer: allowed for the writer gate, still not for exec
	mkdir -p "$root/internal/config"
	cat >"$root/internal/config/config.go" <<'EOF'
package config

import "os"

func k() error { return os.WriteFile("/tmp/y", nil, 0o644) }
EOF

	fail=0
	w=$(run_gate single-writer-gate "$root")
	x=$(run_gate no-exec-gate "$root")

	expect() { # expect <name> <haystack> <needle>
		case "$2" in
		*"$3"*) ;;
		*)
			echo "FAIL gate-selftest: $1 found no $3 in:"
			echo "$2"
			fail=1
			;;
		esac
	}
	reject() { # reject <name> <haystack> <needle>
		case "$2" in
		*"$3"*)
			echo "FAIL gate-selftest: $1 flagged $3 but must not:"
			echo "$2"
			fail=1
			;;
		esac
	}

	expect writer-gate "$w" "alias.go"   # ots.WriteFile, via the import alias
	expect writer-gate "$w" "temp.go"    # os.CreateTemp, a verb the old list missed
	reject writer-gate "$w" "comment.go" # a doc comment is not a call
	reject writer-gate "$w" "clean.go"   # a read is not a write
	reject writer-gate "$w" "config.go"  # the settings writer stays exempt
	expect exec-gate "$x" "exec.go"      # syscall.Exec is a subprocess trap
	reject exec-gate "$x" "comment.go"
	reject exec-gate "$x" "clean.go"

	# and the shapes that must be caught under their own names too
	mkdir -p "$root/pkg2"
	cat >"$root/pkg2/direct.go" <<'EOF'
package pkg2

import (
	"os"
	"os/exec"
)

func f() { _, _ = exec.Command("true").Output(); os.Remove("/tmp/z") }
EOF
	expect exec-gate "$(run_gate no-exec-gate "$root/pkg2")" "direct.go"
	expect writer-gate "$(run_gate single-writer-gate "$root/pkg2")" "direct.go"

	[ "$fail" = 0 ] && echo "OK   gate-selftest" && exit 0
	exit 1
}

cmd=${1:-gates}
[ $# -gt 0 ] && shift
dirs="$*"
case "$dirs" in
*[![:space:]]*) ;;
*) dirs="internal cmd" ;; # nothing given: the Makefile's runtime roots
esac

# shellcheck disable=SC2086
case "$cmd" in
	no-exec-gate) gate_no_exec $dirs ;;
	single-writer-gate) gate_single_writer $dirs ;;
	gates)
		gate_no_exec $dirs
		gate_single_writer $dirs
		;;
	selftest) selftest ;;
	*)
		echo "usage: check-gates.sh [gates|no-exec-gate|single-writer-gate|selftest] [dirs...]" >&2
		exit 2
		;;
esac
