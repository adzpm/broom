#!/bin/bash
# End-to-end run of the built broom binary against the REAL home folder of
# a GitHub-hosted macOS runner: it puts files into ~/Library, /Applications,
# ~/Library/LaunchAgents and Homebrew's Caskroom, has broom remove them,
# move them to the Trash and put them back, and checks every step on disk.
#
# It changes the real home folder of whoever runs it. It refuses to start
# anywhere but on a GitHub-hosted macOS runner, and only with
# BROOM_E2E=on-a-disposable-runner set as well. Never run it on a Mac
# someone uses: `task check` and `task sandbox` are the local ways.
#
# Usage: BROOM_E2E=on-a-disposable-runner scripts/e2e.sh <broom binary> [case...]
#        BROOM_E2E=on-a-disposable-runner scripts/e2e.sh tap
# Cases: ui-junk ui-uninstall ui-undo ui-unselectable (through the screens,
#        first, so that the undo screen holds only their runs), then junk
#        uninstall-app uninstall-cask startup large artifacts diskusage
#        dupes access (all of them, in that order, when none is named), and
#        uninstall-itsycal, which downloads a third-party cask and runs only
#        when named. tap checks the released broom that
#        `brew install adzpm/tap/broom` installs.
# Evidence (what was on disk before and after each step, every command's
# output) goes to $BROOM_E2E_OUT, by default $RUNNER_TEMP/broom-e2e.
#
# Written for the bash 3.2 that macOS ships.

# Sourced, it would run in the caller's shell: refuse before anything else.
if [ "${BASH_SOURCE[0]}" != "$0" ]; then
	echo "e2e.sh: run it, do not source it" >&2
	return 2
fi

# --- the guard: a real home is changed only on a disposable runner -------
#
# The variables say what GitHub says; the rest cannot be set from the
# environment: the programs are called by full path, the home folder of the
# user runner comes from the directory service, and a hosted runner is a
# virtual machine, which a Mac someone uses is not.

refuse() {
	echo "e2e.sh: refusing to run: $*" >&2
	echo "e2e.sh: this script changes the real home folder; it runs only on a GitHub-hosted macOS runner" >&2
	exit 2
}

[ "${BROOM_E2E:-}" = on-a-disposable-runner ] || refuse "BROOM_E2E is not set to on-a-disposable-runner"
[ "${GITHUB_ACTIONS:-}" = true ] || refuse "GITHUB_ACTIONS is not true"
[ "${RUNNER_ENVIRONMENT:-}" = github-hosted ] || refuse "RUNNER_ENVIRONMENT is not github-hosted"
[ "${RUNNER_OS:-}" = macOS ] || refuse "RUNNER_OS is not macOS"
case "${ImageOS:-}" in macos*) ;; *) refuse "ImageOS is not a macOS runner image" ;; esac
[ "$(/usr/bin/uname -s)" = Darwin ] || refuse "not macOS"
[ "$(/usr/bin/id -un)" = runner ] || refuse "the user is not runner"
[ "${HOME:-}" = /Users/runner ] || refuse "HOME is not /Users/runner"
[ "$(/usr/bin/dscl . -read /Users/runner NFSHomeDirectory 2>/dev/null | /usr/bin/awk '{print $2}')" = "$HOME" ] ||
	refuse "the directory service does not give /Users/runner as the home folder of runner"
[ "$(/usr/sbin/sysctl -n kern.hv_vmm_present 2>/dev/null)" = 1 ] || refuse "not a virtual machine"
[ -n "${RUNNER_TEMP:-}" ] && [ -d "$RUNNER_TEMP" ] || refuse "RUNNER_TEMP is not a folder"

set -u -o pipefail

# --- setup ---------------------------------------------------------------

usage() {
	echo "usage: BROOM_E2E=on-a-disposable-runner $0 <broom binary> [case...]" >&2
	echo "       BROOM_E2E=on-a-disposable-runner $0 tap" >&2
	exit 2
}
[ $# -ge 1 ] || usage
if [ "$1" = tap ]; then
	[ $# -eq 1 ] || usage
	BROOM=""
	CASES=tap
else
	BROOM=$1
	shift
	case "$BROOM" in /*) ;; *) BROOM="$PWD/$BROOM" ;; esac
	[ -f "$BROOM" ] && [ -x "$BROOM" ] || { echo "not an executable: $BROOM" >&2; exit 2; }
	CASES=${*:-ui-junk ui-uninstall ui-undo ui-unselectable junk uninstall-app uninstall-cask startup large artifacts diskusage dupes access}
	case " $CASES " in *" tap "*) usage ;; esac
fi

OUT=${BROOM_E2E_OUT:-$RUNNER_TEMP/broom-e2e}
WORK=$RUNNER_TEMP/broom-e2e-work
mkdir -p "$OUT" "$WORK"

UID_=$(/usr/bin/id -u)
GUI=gui/$UID_
LOG=$HOME/Library/Logs/broom/removals.jsonl
TRASH=$HOME/.Trash
export HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_INSTALL_CLEANUP=1 HOMEBREW_NO_ENV_HINTS=1 HOMEBREW_NO_ANALYTICS=1
# What broom prints is in English, whatever the runner's locale.
export BROOM_LANG=en

CASE=setup
STEP=0

# Every command broom runs here ends within this many seconds, or the case
# fails with what it has so far (instead of the job's timeout cutting off
# the evidence). Far above what any of them takes on a loaded runner.
CMD_LIMIT=300

# bounded <seconds> <command...>: the command, stopped by SIGALRM (exit
# 142) if it runs longer.
bounded() { perl -e 'alarm shift; exec @ARGV or die "exec: $!"' "$@"; }

say() { printf '\n[%s] %s\n' "$CASE" "$*"; }
fail() {
	printf '\n::error title=e2e %s::%s\n' "$CASE" "$*" >&2
	exit 1
}
ok() { printf '[%s] ok: %s\n' "$CASE" "$*"; }

# b <name> <args...>: runs broom, keeps its output as evidence, prints it,
# and leaves the exit status in RC and the output in the file $LAST.
b() {
	local name=$1
	shift
	STEP=$((STEP + 1))
	LAST=$OUT/$CASE/$(printf '%02d' "$STEP")-$name.txt
	mkdir -p "$OUT/$CASE"
	printf '\n[%s] $ broom %s\n' "$CASE" "$*"
	local t0=$SECONDS
	RC=0
	bounded "$CMD_LIMIT" "$BROOM" "$@" >"$LAST" 2>"$LAST.stderr" || RC=$?
	if [ "$name" = "${name%json}" ]; then cat "$LAST"; else head -c 4000 "$LAST"; echo; fi
	cat "$LAST.stderr" >&2
	echo "[exit $RC, $((SECONDS - t0))s]"
	[ "$RC" -ne 142 ] || fail "broom did not end within ${CMD_LIMIT}s and was stopped"
}

expect_rc() { [ "$RC" -eq "$1" ] || fail "broom exited with $RC, expected $1 ($LAST)"; }

# snap <root>: one line per entry below and including root: its path
# relative to root, type, size, modification time, inode, mode, and the
# SHA-256 of a regular file. Two snapshots that are equal are the same
# tree with the same content and the same objects.
snap() {
	(
		cd "$(dirname "$1")" || exit 1
		base=$(basename "$1")
		find "$base" -print0 | LC_ALL=C sort -z | while IFS= read -r -d '' p; do
			line=$(stat -f '%HT|%z|%m|%i|%Lp' "$p")
			if [ -f "$p" ] && [ ! -L "$p" ]; then
				line="$line|$(shasum -a 256 <"$p" | cut -c1-64)"
			fi
			printf '.%s|%s\n' "${p#"$base"}" "$line"
		done
	)
}

# keep <name> <root>: a snapshot of root, kept as evidence in
# $OUT/<case>/snap-<name>.txt.
keep() {
	mkdir -p "$OUT/$CASE"
	snap "$2" >"$OUT/$CASE/snap-$1.txt" || fail "cannot read $2"
}

# unchanged <name> <root> <what>: a new snapshot of root equals the one kept
# under before-<name>.
unchanged() {
	keep "now-$1" "$2"
	same "$OUT/$CASE/snap-before-$1.txt" "$OUT/$CASE/snap-now-$1.txt" "$3"
}

same() { # same <file> <file> <what>
	if ! cmp -s "$1" "$2"; then
		diff "$1" "$2" | head -40
		fail "$3: not the same (see $1 and $2)"
	fi
	ok "$3"
}

# tilde <path>: the path as broom prints it, ~ for the home folder.
tilde() {
	case "$1" in
	"$HOME"/*) printf '~%s' "${1#"$HOME"}" ;;
	*) printf '%s' "$1" ;;
	esac
}

# listed <verb> <path> [remark]: the output of the last command has a line of
# its own "<verb> ... <path>" for exactly this path (not one it is a prefix
# of), followed by "  [remark]" when one is given, or by nothing or a remark
# in brackets otherwise. The path may be printed with ~ for the home folder
# or in full, after at least one space (a long rule fills its column).
listed() {
	local short full line
	short=$(tilde "$2")
	full=$2
	while IFS= read -r line; do
		if [ $# -ge 3 ]; then
			case "$line" in
			"$1 "*" $short  [$3]" | "$1 "*" $full  [$3]") return 0 ;;
			esac
		else
			case "$line" in
			"$1 "*" $short" | "$1 "*" $short  ["* | "$1 "*" $full" | "$1 "*" $full  ["*) return 0 ;;
			esac
		fi
	done <"$LAST"
	fail "broom did not print a line '$1 ... $short${3:+  [$3]}' ($LAST)"
}

# printed <text> <file>: the file holds the text, on one line.
printed() { grep -qF -- "$1" "$2" || fail "broom did not print \"$1\" ($2)"; }

absent() { [ ! -e "$1" ] && [ ! -L "$1" ] || fail "still there: $1"; }
present() { [ -e "$1" ] || fail "missing: $1"; }

# unheld <path>...: waits until no process holds a file of the paths
# open or works in one of them, and none has for two seconds. A file just
# written is read by whatever watches the disk (Spotlight's importer,
# Quick Look, an antivirus) for a moment soon after; a step that checks
# what broom selects, or names a fixture, must not meet that moment. It
# asks lsof itself, as root (sudo -n), so that it sees every process,
# whatever broom would make of it: the cases do not rest on what broom
# disregards. After two minutes held it fails, and says by what.
unheld() {
	local quiet=0 tries=0 held="" seen=""
	# Without root's lsof, holders would see too little to say none.
	sudo -n /usr/bin/true 2>/dev/null || fail "sudo -n is refused: unheld cannot ask lsof as root"
	while [ "$quiet" -lt 4 ]; do
		held=$(holders "$@")
		if [ -z "$held" ]; then
			quiet=$((quiet + 1))
		else
			quiet=0
			seen=$held
		fi
		tries=$((tries + 1))
		[ "$tries" -lt 240 ] || fail "still held open after two minutes: $held"
		[ "$quiet" -ge 4 ] || sleep 0.5
	done
	# Said, so that a log shows how often a reader was there.
	[ -z "$seen" ] || printf '[%s] waited for: %s\n' "$CASE" "$(echo "$seen" | tr '\n' ';')"
}

# holders <path>...: the processes that hold a file of the paths open, or
# work in one of them, one "command pid path" a line, the path whole.
holders() {
	local p
	for p in "$@"; do
		[ -e "$p" ] || continue
		if [ -d "$p" ]; then
			sudo -n /usr/sbin/lsof -n -P -w -F pcn +D "$p" 2>/dev/null
		else
			sudo -n /usr/sbin/lsof -n -P -w -F pcn -- "$p" 2>/dev/null
		fi
	done | awk '/^p/ { pid = substr($0, 2) } /^c/ { cmd = substr($0, 2) } /^n/ { print cmd, pid, substr($0, 2) }'
}

# fill <path> <kilobytes>: random content, with its folders.
fill() {
	mkdir -p "$(dirname "$1")"
	dd if=/dev/urandom of="$1" bs=1024 count="$2" 2>/dev/null
}

le64() { # le64 <n>: n as 8 bytes, little-endian, in hex
	local n=$1 i=0 hex=""
	while [ $i -lt 8 ]; do hex="$hex$(printf '%02x' $((n % 256)))"; n=$((n / 256)); i=$((i + 1)); done
	printf '%s' "$hex"
}

# opened_long_ago <YYYYMMDDhhmm> <file>: dates of a file not touched since,
# with the record of its last opening that Finder writes.
opened_long_ago() {
	touch -a -m -t "$1" "$2"
	local sec
	sec=$(date -j -f %Y%m%d%H%M "$1" +%s)
	xattr -wx 'com.apple.lastuseddate#PS' "$(le64 "$sec")$(le64 0)" "$2"
}

# wait_for <seconds> <description> <command...>: polls the state until the
# command succeeds. Nothing here depends on how fast a process starts or
# ends; the bound is only there so that a hang ends the job.
wait_for() {
	local limit=$1 what=$2 i=0
	shift 2
	until "$@"; do
		i=$((i + 1))
		[ $i -ge "$limit" ] && fail "waited ${limit}s for: $what"
		sleep 1
	done
	ok "$what (after ${i}s)"
}

log_sha() { if [ -e "$LOG" ]; then shasum -a 256 <"$LOG" | cut -c1-64; else echo none; fi; }

# undo_json <file> [--all]: broom undo --json into the file; a failure of
# broom fails the case, so that an empty answer is never taken for "none".
undo_json() {
	local file=$1
	shift
	bounded "$CMD_LIMIT" "$BROOM" undo --json "$@" >"$file" 2>"$file.stderr" ||
		fail "broom undo --json $* failed with $? ($file.stderr: $(head -c 300 "$file.stderr"))"
	jq -e '.runs | type == "array"' "$file" >/dev/null || fail "broom undo --json $* printed no list of runs ($file)"
}

# last_run: the most recent run broom recorded, in RUN.
last_run() {
	undo_json "$WORK/undo-last.json"
	RUN=$(jq -r '.runs[0].run // empty' "$WORK/undo-last.json")
	[ -n "$RUN" ] || fail "broom undo lists no run"
}

# trash_path_of <original path>: where the log says the entry is in the
# Trash, in TP; empty when no run has it there.
trash_path_of() {
	undo_json "$WORK/undo-all.json" --all
	TP=$(jq -r --arg p "$1" \
		'[.runs[].entries[] | select(.path == $p and .state == "in_trash")][0].trash_path // empty' "$WORK/undo-all.json")
}

# restored <run> <path>: the removal log records that undo put it back.
restored() {
	jq -e -s --arg r "$1" --arg p "$2" \
		'any(.[]; .event == "restore" and .undo_run == $r and .path == $p and .result == "restored")' "$LOG" >/dev/null ||
		fail "the removal log has no restore of $2 from run $1"
}

# logged <run> <path> <result>: the removal log says so for this run.
logged() {
	jq -e -s --arg r "$1" --arg p "$2" --arg x "$3" \
		'any(.[]; .run == $r and .path == $p and .event == "done" and .result == $x)' "$LOG" >/dev/null
}

# finding <json file> <path> <jq condition>: the scan lists the path so.
finding() {
	jq -e --arg p "$2" "any(.findings[]?; .path == \$p and ($3))" "$1" >/dev/null ||
		fail "the scan does not list $2 with $3 ($1)"
}

# trashed <run> <original>: the entry left its place, is in the Trash as the
# log says, and the log records it for that run. The Trash path is in T.
trashed() {
	absent "$2"
	logged "$1" "$2" trashed || fail "the removal log has no 'trashed' for $2 in run $1"
	trash_path_of "$2"
	T=$TP
	[ -n "$T" ] || fail "broom undo does not list $2 as in the Trash"
	case "$T" in "$TRASH"/*) ;; *) fail "$2 went to $T, not into $TRASH" ;; esac
	[ -e "$T" ] || fail "$2 is not in the Trash at $T"
}

# --- 1. junk ---------------------------------------------------------------

case_junk() {
	local C=$HOME/Library/Caches/com.example.broom-e2e
	local L=$HOME/Library/Logs/com.example.broom-e2e
	local A=$HOME/Library/Developer/Xcode/Archives/2026-12-17-broom-e2e
	local M=$HOME/.m2/repository/broom-e2e
	# An Electron application's data folder, a Chromium profile by its
	# two files, and a folder of the same shape without them.
	local E="$HOME/Library/Application Support/BroomE2EElectron"
	local N="$HOME/Library/Application Support/BroomE2EPlain"
	local run p

	say "real files in the places the rules cover"
	fill "$C/blobs/a.bin" 2048
	fill "$C/index.db" 64
	fill "$L/app.log" 300
	fill "$L/old/app.1.log" 100
	fill "$A/BroomE2E.xcarchive/Products/Applications/BroomE2E.app/Contents/MacOS/BroomE2E" 512
	plutil -create xml1 "$A/BroomE2E.xcarchive/Info.plist"
	fill "$M/broom-e2e-lib/1.0/broom-e2e-lib-1.0.jar" 256
	echo '<project/>' >"$M/broom-e2e-lib/1.0/broom-e2e-lib-1.0.pom"
	fill "$E/Preferences" 1
	fill "$E/Network Persistent State" 1
	fill "$E/Cache/Cache_Data/f_000001" 512
	fill "$E/Code Cache/js/index" 64
	fill "$E/Local Storage/leveldb/000003.log" 64
	fill "$N/Cache/Cache_Data/f_000001" 512
	for p in C L A M E N; do keep "before-$p" "${!p}"; done
	unheld "$C" "$L" "$E" "$N"
	ls -la "$TRASH" >"$OUT/$CASE/trash-before.txt"
	local log0
	log0=$(log_sha)

	say "scan and clean --dry-run change nothing"
	b scan scan
	expect_rc 0
	b scan-json scan --json
	expect_rc 0
	finding "$LAST" "$C" '.rule == "user-caches" and .disposal == "permanent" and .selected'
	finding "$LAST" "$L" '.rule == "user-logs" and .disposal == "permanent" and .selected'
	finding "$LAST" "$A" '.rule == "xcode-archives" and .disposal == "trash"'
	finding "$LAST" "$M" '.rule == "maven-repository" and .disposal == "trash"'
	finding "$LAST" "$E/Cache/Cache_Data" '.rule == "electron-caches" and .disposal == "permanent" and .selected'
	finding "$LAST" "$E/Code Cache" '.rule == "electron-caches" and .disposal == "permanent" and .selected'
	jq -e --arg e "$E/" --arg n "$N/" '[.findings[]? | select(.path | startswith($e) or startswith($n)) | .path] |
		sort == ([$e + "Cache/Cache_Data", $e + "Code Cache"] | sort)' "$LAST" >/dev/null ||
		fail "the scan lists more of $E or $N than the two caches of the Chromium profile"
	ok "of the data folders, only the caches of the Chromium profile are listed"
	b clean-dry-run clean --dry-run --rule user-caches --rule user-logs --rule xcode-archives --rule maven-repository \
		--rule electron-caches
	expect_rc 0
	listed "would remove" "$C"
	listed "would remove" "$L"
	listed "would trash" "$A"
	listed "would trash" "$M"
	listed "would remove" "$E/Cache/Cache_Data"
	listed "would remove" "$E/Code Cache"
	ok "the dry run lists all six, each with what would happen to it"
	for p in C L A M E N; do
		unchanged "$p" "${!p}" "${!p} unchanged by scan and dry run"
	done
	ls -la "$TRASH" >"$OUT/$CASE/trash-after-dry-run.txt"
	same "$OUT/$CASE/trash-before.txt" "$OUT/$CASE/trash-after-dry-run.txt" "the Trash unchanged by scan and dry run"
	[ "$(log_sha)" = "$log0" ] || fail "the removal log changed during scan or dry run"
	ok "the removal log unchanged by scan and dry run"

	say "clean: what regenerates is removed, the rest goes to the Trash"
	unheld "$C" "$L" "$E"
	b clean clean --yes --rule user-caches --rule user-logs --rule xcode-archives --rule maven-repository \
		--rule electron-caches
	expect_rc 0
	last_run
	run=$RUN
	echo "run: $run"
	# shellcheck disable=SC2034 # read as ${!p} below
	local EC="$E/Cache/Cache_Data" ECC="$E/Code Cache"
	for p in C L EC ECC; do
		absent "${!p}"
		logged "$run" "${!p}" removed || fail "the removal log has no 'removed' for ${!p}"
		trash_path_of "${!p}"
		[ -z "$TP" ] || fail "${!p} is in the Trash; its rule removes for good"
		[ -e "$TRASH/$(basename "${!p}")" ] && fail "$(basename "${!p}") is in the Trash"
		ok "${!p} removed for good, and logged"
	done
	for p in A M; do
		trashed "$run" "${!p}"
		snap "$T" >"$OUT/$CASE/snap-in-trash-$p.txt"
		same "$OUT/$CASE/snap-before-$p.txt" "$OUT/$CASE/snap-in-trash-$p.txt" "${!p} is whole in the Trash at $T"
	done

	say "undo --last puts every trashed entry back"
	b undo-dry-run undo --last --dry-run
	expect_rc 0
	for p in A M; do
		listed "would restore" "${!p}"
		trash_path_of "${!p}"
		[ -n "$TP" ] || fail "the undo dry run took ${!p} out of the Trash"
		snap "$TP" >"$OUT/$CASE/snap-after-undo-dry-run-$p.txt"
		same "$OUT/$CASE/snap-before-$p.txt" "$OUT/$CASE/snap-after-undo-dry-run-$p.txt" "the undo dry run lists ${!p} and leaves it in the Trash"
	done
	b undo undo --last --yes
	expect_rc 0
	for p in A M; do
		keep "after-undo-$p" "${!p}"
		same "$OUT/$CASE/snap-before-$p.txt" "$OUT/$CASE/snap-after-undo-$p.txt" "${!p} back with the same content, the same files"
		trash_path_of "${!p}"
		[ -z "$TP" ] || fail "broom undo still lists ${!p} as in the Trash"
	done
	restored "$run" "$A"
	restored "$run" "$M"
	ok "the removal log records both restores"
	for p in C L; do absent "${!p}"; done
	ok "what was removed for good stays removed"
	present "$E/Preferences"
	present "$E/Network Persistent State"
	present "$E/Cache"
	present "$E/Local Storage/leveldb/000003.log"
	ok "the profile, its Local Storage and the folder around Cache_Data stay"
	unchanged N "$N" "$N, not a Chromium profile, unchanged"
	rm -rf "$A" "$M" "$E" "$N"
	rmdir "$(dirname "$A")" 2>/dev/null || true

	say "the folder .cache of the home: taken only as a path named with --path, to the Trash"
	local X=$HOME/.cache/broom-e2e
	fill "$X/blobs/b.bin" 512
	keep before-X "$X"
	b clean-rule-dot-cache clean --yes --rule dot-cache
	expect_rc 0
	printed "dot-cache takes entries only by path" "$LAST"
	unchanged X "$X" "naming the rule takes nothing"
	b clean-dot-cache clean --yes --path "$X"
	expect_rc 0
	last_run
	run=$RUN
	trashed "$run" "$X"
	b undo-dot-cache undo --last --yes
	expect_rc 0
	keep after-undo-X "$X"
	same "$OUT/$CASE/snap-before-X.txt" "$OUT/$CASE/snap-after-undo-X.txt" "$X back as it was"
	restored "$run" "$X"
	rm -rf "$X"
}

# --- 2a. uninstall a synthetic application ----------------------------------

ID=com.example.broom-e2e.app
APP="/Applications/Broom E2E.app"
NAME="Broom E2E"

# make_app: an ad-hoc signed application at $APP, identifier $ID, name $NAME.
make_app() {
	mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
	cat >"$APP/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>$ID</string>
<key>CFBundleName</key><string>$NAME</string>
<key>CFBundleDisplayName</key><string>$NAME</string>
<key>CFBundleExecutable</key><string>BroomE2E</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>1.0</string>
<key>CFBundleVersion</key><string>1</string>
<key>LSMinimumSystemVersion</key><string>13.0</string>
</dict></plist>
EOF
	printf '#!/bin/sh\nexit 0\n' >"$APP/Contents/MacOS/BroomE2E"
	chmod 755 "$APP/Contents/MacOS/BroomE2E"
	fill "$APP/Contents/Resources/data.bin" 512
	codesign --force --sign - "$APP" || fail "codesign"
}

# leftover_paths <bundle id>: where an application leaves things in
# ~/Library, by name, in LEFT.
leftover_paths() {
	local id=$1
	LEFT=(
		"$HOME/Library/Application Support/$id"
		"$HOME/Library/Caches/$id"
		"$HOME/Library/Preferences/$id.plist"
		"$HOME/Library/Saved Application State/$id.savedState"
		"$HOME/Library/HTTPStorages/$id"
		"$HOME/Library/Logs/$id"
	)
}

# leftovers <bundle id>: what an application leaves in ~/Library, made.
leftovers() {
	leftover_paths "$1"
	fill "${LEFT[0]}/db.sqlite" 128
	fill "${LEFT[1]}/Cache.db" 256
	mkdir -p "$HOME/Library/Preferences"
	plutil -create xml1 "${LEFT[2]}"
	plutil -insert lastRun -string broom-e2e "${LEFT[2]}"
	fill "${LEFT[3]}/windows.plist" 4
	fill "${LEFT[4]}/httpstorages.sqlite" 16
	fill "${LEFT[5]}/app.log" 8
}

# no_other_copy <id> <installed> [inside...]: no bundle of the identifier
# exists anywhere but the installed one, the Trash and the folders named
# (a cask's record). broom keeps an application's leftovers when Spotlight
# knows another copy, so a copy the script left would test that instead.
# What Spotlight lists that is no longer on disk is noted.
no_other_copy() {
	local id=$1 app=$2 path dir allowed
	shift 2
	while IFS= read -r path; do
		[ -n "$path" ] || continue
		allowed=""
		# The same bundle under another spelling of its path (the data
		# volume's /System/Volumes/Data/...) is the same file.
		{ [ "$path" = "$app" ] || [ "$path" -ef "$app" ]; } && allowed=1
		case "$path" in "$TRASH"/*) allowed=1 ;; esac
		for dir in "$@"; do
			case "$path" in "$dir"/*) allowed=1 ;; esac
		done
		[ -z "$allowed" ] || continue
		if [ -e "$path" ]; then
			fail "another bundle of $id exists at $path: broom would keep the leftovers as 'another copy is installed'"
		fi
		echo "[$CASE] note: Spotlight still lists $path, which is not on disk"
	done < <(bounded 60 /usr/bin/mdfind "kMDItemCFBundleIdentifier == '$id'" 2>/dev/null)
	ok "no other bundle of $id on disk"
}

# uninstall_and_undo <title> <bundle> <path...>: scan, dry run and clean of
# the rule of the application with that title, then undo. The paths are
# what the rule must take with the bundle. Leaves the run in RUN and the
# rule in RULE.
uninstall_and_undo() {
	local title=$1 app=$2 p i
	shift 2
	local paths=("$app" "$@")

	b rules-json rules --module uninstall --json
	expect_rc 0
	RULE=$(jq -r --arg t "$title" '[.[] | select(.title == $t)][0].id // empty' "$LAST")
	[ -n "$RULE" ] || fail "no uninstall rule for $title"
	ok "the rule of $title is $RULE"

	i=0
	for p in "${paths[@]}"; do
		keep "before-$i" "$p"
		i=$((i + 1))
	done

	no_other_copy "$(plutil -extract CFBundleIdentifier raw "$app/Contents/Info.plist")" "$app" "${paths[@]:1}"
	b scan-json scan --module uninstall --json
	expect_rc 0
	jq --arg r "$RULE" '[.findings[] | select(.rule == $r)]' "$LAST" >"$OUT/$CASE/findings-$RULE.json"
	for p in "${paths[@]}"; do
		finding "$LAST" "$p" ".rule == \"$RULE\" and .access == \"full\" and ((.stays // \"\") == \"\")"
	done
	ok "the scan lists the application and everything it left"

	b clean-dry-run clean --module uninstall --rule "$RULE" --dry-run
	expect_rc 0
	i=0
	for p in "${paths[@]}"; do
		listed "would trash" "$p"
		unchanged "$i" "$p" "$p listed by the dry run, and unchanged"
		i=$((i + 1))
	done

	b clean clean --module uninstall --rule "$RULE" --yes
	expect_rc 0
	last_run
	i=0
	for p in "${paths[@]}"; do
		trashed "$RUN" "$p"
		snap "$T" >"$OUT/$CASE/snap-in-trash-$i.txt"
		same "$OUT/$CASE/snap-before-$i.txt" "$OUT/$CASE/snap-in-trash-$i.txt" "$p is whole in the Trash"
		i=$((i + 1))
	done
	after_clean

	b undo undo --last --yes
	expect_rc 0
	i=0
	for p in "${paths[@]}"; do
		keep "after-undo-$i" "$p"
		same "$OUT/$CASE/snap-before-$i.txt" "$OUT/$CASE/snap-after-undo-$i.txt" "$p back, the same files with the same content"
		i=$((i + 1))
	done
	for p in "${paths[@]}"; do restored "$RUN" "$p"; done
	ok "the removal log records every restore"
	codesign --verify --deep --strict "$app" || fail "the signature of the restored $app does not verify"
	ok "the restored bundle's signature verifies"
}

# after_clean is what uninstall_and_undo checks once the clean is done;
# the cask cases set their own.
# shellcheck disable=SC2329
after_clean() { :; }

case_uninstall_app() {
	say "a synthetic application in /Applications, with leftovers in ~/Library"
	rm -rf "$APP"
	make_app
	leftovers "$ID"
	codesign --verify --deep --strict "$APP" || fail "codesign --verify"
	uninstall_and_undo "Broom E2E" "$APP" "${LEFT[@]}"
	rm -rf "$APP" "${LEFT[@]}"
}

# --- 2b. uninstall Homebrew casks ------------------------------------------

# brew_ <args...>: brew, bounded like broom, kept as evidence; its exit
# status is returned and left in BRC.
brew_() {
	STEP=$((STEP + 1))
	local out
	out=$OUT/$CASE/$(printf '%02d' "$STEP")-brew-$1.txt
	mkdir -p "$OUT/$CASE"
	printf '\n[%s] $ brew %s\n' "$CASE" "$*"
	BRC=0
	bounded "$CMD_LIMIT" brew "$@" >"$out" 2>&1 || BRC=$?
	cat "$out"
	echo "[brew exit $BRC]"
	[ "$BRC" -ne 142 ] || fail "brew $* did not end within ${CMD_LIMIT}s and was stopped"
	return "$BRC"
}

# cask_version <token>: the version Homebrew lists for the cask, in CV;
# empty when it lists none.
cask_version() {
	CV=$(bounded "$CMD_LIMIT" brew list --cask --versions "$1" 2>/dev/null | awk '{print $2}')
}

# A cask of a throwaway local tap whose url is a file:// zip the case
# builds: a real Caskroom record, brew list and brew uninstall, and no
# download. Its definition in the record is "{}" (only casks from Homebrew's
# API carry one there), but the receipt Homebrew writes names what
# uninstalling it does (its app), so broom moves the record with the
# application and Homebrew stops listing the cask until the undo.
LOCAL_TAP=broom-e2e/local
LOCAL_CASK=broom-e2e-cask
LOCAL_ID=com.example.broom-e2e.cask
LOCAL_APP="/Applications/Broom E2E Cask.app"

case_uninstall_cask() {
	local prefix record src zip sha tapdir
	prefix=$(bounded 60 brew --prefix) || fail "brew --prefix"
	record=$prefix/Caskroom/$LOCAL_CASK
	# The bundle the archive is packed from is built where Spotlight does
	# not look (a folder named *.noindex), and is gone before the install:
	# broom counts any other bundle of the identifier that Spotlight knows
	# as "another copy is installed", and keeps the leftovers.
	src=$WORK/cask-src.noindex
	zip=$WORK/broom-e2e-cask-1.0.zip

	say "a cask of a local tap, its archive built here and named with file://"
	[ -e "$LOCAL_APP" ] && fail "$LOCAL_APP exists already"
	rm -rf "$src" "$zip"
	APP="$src/Broom E2E Cask.app" ID=$LOCAL_ID NAME="Broom E2E Cask" make_app
	(cd "$src" && /usr/bin/ditto -c -k --keepParent "Broom E2E Cask.app" "$zip") || fail "ditto"
	rm -rf "$src"
	sha=$(shasum -a 256 "$zip" | cut -c1-64)
	brew_ tap-new --no-git "$LOCAL_TAP" || fail "brew tap-new $LOCAL_TAP"
	tapdir=$(bounded 60 brew --repository "$LOCAL_TAP") || fail "brew --repository $LOCAL_TAP"
	mkdir -p "$tapdir/Casks"
	cat >"$tapdir/Casks/$LOCAL_CASK.rb" <<CASKFILE
cask "$LOCAL_CASK" do
  version "1.0"
  sha256 "$sha"

  url "file://$zip"
  name "Broom E2E Cask"
  desc "Throwaway application of the broom end-to-end job"
  homepage "https://github.com/adzpm/broom"

  app "Broom E2E Cask.app"
end
CASKFILE
	brew_ install --cask "$LOCAL_TAP/$LOCAL_CASK" || fail "brew install --cask $LOCAL_TAP/$LOCAL_CASK"
	cask_version "$LOCAL_CASK"
	[ "$CV" = 1.0 ] || fail "Homebrew does not list $LOCAL_CASK 1.0 after installing it"
	[ -d "$record" ] || fail "no Caskroom record at $record"
	ok "Homebrew lists $LOCAL_CASK 1.0, record in $record"
	leftovers "$LOCAL_ID"

	after_clean() {
		cask_version "$LOCAL_CASK"
		[ -z "$CV" ] || fail "Homebrew still lists $LOCAL_CASK after broom moved its record"
		ok "Homebrew no longer lists $LOCAL_CASK"
	}
	uninstall_and_undo "Broom E2E Cask" "$LOCAL_APP" "$record" "${LEFT[@]}"
	# shellcheck disable=SC2329
	after_clean() { :; }

	cask_version "$LOCAL_CASK"
	[ "$CV" = 1.0 ] || fail "Homebrew does not list $LOCAL_CASK 1.0 again after the undo"
	ok "Homebrew lists $LOCAL_CASK 1.0 again"
	brew_ uninstall --cask "$LOCAL_CASK" || fail "brew uninstall --cask $LOCAL_CASK fails after the undo"
	absent "$LOCAL_APP"
	absent "$record"
	cask_version "$LOCAL_CASK"
	[ -z "$CV" ] || fail "Homebrew still lists $LOCAL_CASK after brew uninstall"
	ok "brew uninstall --cask removes the restored application and the record"
	rm -rf "${LEFT[@]}"
}

# shellcheck disable=SC2329 # called by name, after the case
cleanup_uninstall_cask() {
	bounded "$CMD_LIMIT" brew uninstall --cask --force "$LOCAL_CASK" >/dev/null 2>&1
	rm -rf "$LOCAL_APP"
	leftover_paths "$LOCAL_ID"
	rm -rf "${LEFT[@]}"
}

# A real third-party cask, itsycal (its application and nothing else), as
# Homebrew's API describes it: broom can read the definition, so the record
# goes with the application and comes back with the undo. It needs the
# network and a cask someone else maintains, so it runs in e2e-tap (weekly
# and after a release), not in the job that gates pull requests.
CASK=itsycal
CASK_ID=com.mowglii.ItsycalApp
CASK_APP=/Applications/Itsycal.app

case_uninstall_itsycal() {
	local prefix record version i
	prefix=$(bounded 60 brew --prefix) || fail "brew --prefix"
	record=$prefix/Caskroom/$CASK

	say "a real cask: brew install --cask $CASK"
	cask_version "$CASK"
	[ -z "$CV" ] || brew_ uninstall --cask --force "$CASK" || fail "brew uninstall --cask --force $CASK"
	for i in 1 2 3; do
		brew_ install --cask "$CASK" && break
		[ $i -eq 3 ] && fail "brew install --cask $CASK failed three times (network?)"
		sleep 20
	done
	cask_version "$CASK"
	version=$CV
	[ -n "$version" ] || fail "Homebrew does not list $CASK after installing it"
	ok "Homebrew lists $CASK $version, record in $record"
	leftovers "$CASK_ID"

	after_clean() {
		cask_version "$CASK"
		[ -z "$CV" ] || fail "Homebrew still lists $CASK after broom moved it"
		[ "$(bounded "$CMD_LIMIT" brew info --cask --json=v2 "$CASK" | jq -r '.casks[0].installed // "null"')" = null ] ||
			fail "brew info still says $CASK is installed"
		ok "Homebrew no longer lists $CASK"
	}
	uninstall_and_undo Itsycal "$CASK_APP" "$record" "${LEFT[@]}"
	# shellcheck disable=SC2329
	after_clean() { :; }

	cask_version "$CASK"
	[ "$CV" = "$version" ] || fail "Homebrew does not list $CASK $version again after the undo"
	ok "Homebrew lists $CASK $version again"
	brew_ uninstall --cask "$CASK" || fail "brew uninstall --cask $CASK fails after the undo"
	absent "$CASK_APP"
	absent "$record"
	ok "brew uninstall --cask works on the restored record"
	rm -rf "${LEFT[@]}"
}

# shellcheck disable=SC2329 # called by name, after the case
cleanup_uninstall_itsycal() {
	bounded "$CMD_LIMIT" brew uninstall --cask --force "$CASK" >/dev/null 2>&1
	leftover_paths "$CASK_ID"
	rm -rf "${LEFT[@]}"
}

# --- 3. startup items -------------------------------------------------------

AGENT=com.example.broom-e2e.agent
AGENT_PLIST=$HOME/Library/LaunchAgents/$AGENT.plist
AGENT_DIR=$HOME/broom-e2e-agent

loaded() { launchctl print "$GUI/$AGENT" >/dev/null 2>&1; }
not_loaded() { ! loaded; }
# The output is read whole before it is searched: with pipefail, grep -q
# leaving a pipe early could fail the writer and turn a match into a miss.
running() {
	local out
	out=$(launchctl print "$GUI/$AGENT" 2>/dev/null) || return 1
	grep -Eq '^[[:space:]]*state = running' <<<"$out"
}
disabled() {
	local out
	out=$(launchctl print-disabled "$GUI") || fail "launchctl print-disabled $GUI failed"
	grep -Eq "\"$AGENT\" => (disabled|true)" <<<"$out"
}
enabled() { ! disabled; }
agent_json() { # agent_json <jq condition>: broom startup --json says so of the agent
	bounded "$CMD_LIMIT" "$BROOM" startup --json | jq -e --arg l "$AGENT" "any(.items[]; .label == \$l and ($1))" >/dev/null
}

case_startup() {
	local run

	say "a real launch agent in ~/Library/LaunchAgents, loaded with launchctl"
	mkdir -p "$AGENT_DIR" "$HOME/Library/LaunchAgents"
	printf '#!/bin/sh\nexec /bin/sleep 86400\n' >"$AGENT_DIR/agent.sh"
	chmod 755 "$AGENT_DIR/agent.sh"
	cat >"$AGENT_PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>$AGENT</string>
<key>ProgramArguments</key><array><string>/bin/sh</string><string>$AGENT_DIR/agent.sh</string></array>
<key>RunAtLoad</key><true/>
</dict></plist>
EOF
	launchctl bootout "$GUI/$AGENT" >/dev/null 2>&1
	launchctl enable "$GUI/$AGENT"
	launchctl bootstrap "$GUI" "$AGENT_PLIST" || fail "launchctl bootstrap $AGENT_PLIST"
	wait_for 120 "the agent runs" running
	keep before-plist "$AGENT_PLIST"

	b list startup
	expect_rc 0
	b list-json startup --json
	expect_rc 0
	jq -e --arg l "$AGENT" 'any(.items[]; .label == $l and .loaded and .running and .changeable and (.disabled | not))' "$LAST" >/dev/null ||
		fail "broom startup does not list $AGENT as loaded, running and changeable"
	ok "broom lists the agent as loaded and running"

	say "disable"
	b disable-dry-run startup disable --dry-run "$AGENT"
	expect_rc 0
	running || fail "the dry run stopped the agent"
	enabled || fail "the dry run disabled the agent"
	ok "the dry run changed nothing in launchd"
	b disable startup disable --yes "$AGENT"
	expect_rc 0
	wait_for 120 "launchd has the agent disabled" disabled
	wait_for 120 "launchd no longer has the agent loaded" not_loaded
	unchanged plist "$AGENT_PLIST" "the property list stays as it was"
	agent_json '.disabled and (.loaded | not)' || fail "broom startup does not list the agent as disabled and not loaded"
	ok "broom lists it as disabled"
	jq -e -s --arg t "$GUI/$AGENT" '[.[] | select(.event == "state-done" and .target == $t and .result != null) | .action] | (index("disable") != null and index("bootout") != null)' "$LOG" >/dev/null ||
		fail "the removal log does not record the launchctl steps for $AGENT"
	ok "the removal log records the launchctl steps"

	say "enable undoes disable"
	b enable startup enable --yes "$AGENT"
	expect_rc 0
	wait_for 120 "launchd has the agent enabled" enabled
	wait_for 120 "the agent runs again" running
	agent_json '.loaded and (.disabled | not)' || fail "broom startup does not list the agent as loaded again"

	say "remove: the agent's program is gone, so the agent is broken"
	rm -f "$AGENT_DIR/agent.sh"
	agent_json '.broken' || fail "broom startup does not list the agent as broken"
	b remove-dry-run startup remove --dry-run "$AGENT"
	expect_rc 0
	loaded || fail "the dry run unloaded the agent"
	unchanged plist "$AGENT_PLIST" "the dry run leaves the property list"
	b remove startup remove --yes "$AGENT"
	expect_rc 0
	wait_for 120 "launchd no longer has the agent loaded" not_loaded
	last_run
	run=$RUN
	trashed "$run" "$AGENT_PLIST"
	snap "$T" >"$OUT/$CASE/snap-in-trash.txt"
	same "$OUT/$CASE/snap-before-plist.txt" "$OUT/$CASE/snap-in-trash.txt" "the property list is whole in the Trash"

	say "undo puts the property list back"
	b undo undo --last --yes
	expect_rc 0
	keep after-undo-plist "$AGENT_PLIST"
	same "$OUT/$CASE/snap-before-plist.txt" "$OUT/$CASE/snap-after-undo-plist.txt" "the property list is back as it was"
	restored "$run" "$AGENT_PLIST"
	not_loaded || fail "undo loaded the agent; it only puts the file back"
	agent_json '.broken and (.loaded | not)' || fail "broom startup does not list the restored agent"
	ok "broom lists the restored agent, not loaded, as it should be until the next login"
	rm -f "$AGENT_PLIST"
	rm -rf "$AGENT_DIR"
}

# --- 4. without Full Disk Access --------------------------------------------
#
# Folders broom may not read come in two kinds: those the file permissions
# close (EACCES) and those macOS's privacy protection (TCC) closes to a
# program without Full Disk Access (EPERM, "Operation not permitted"). The
# step shell of a hosted runner HAS Full Disk Access (the image grants it
# to /bin/bash and to the agent that starts the job), so the case first
# finds out what this runner enforces, then closes folders both ways: with
# chmod, and with the macOS sandbox (sandbox-exec), which refuses the way
# TCC does, with EPERM, while the names stay visible. The Trash is closed
# that way too, as it is to a terminal without Full Disk Access.

# tcc_probe <label>: what a process the shell starts can read of places
# only Full Disk Access opens.
tcc_probe() {
	local d
	for d in "/Library/Application Support/com.apple.TCC/TCC.db" "$HOME/Library/Mail" "$HOME/Library/Safari" "$HOME/Library/Messages"; do
		if [ -d "$d" ]; then
			ls "$d" >/dev/null 2>"$WORK/tcc.err" && echo "$1: readable: $d" || echo "$1: $(cat "$WORK/tcc.err")"
		elif [ -e "$d" ]; then
			head -c 16 "$d" >/dev/null 2>"$WORK/tcc.err" && echo "$1: readable: $d" || echo "$1: $(cat "$WORK/tcc.err")"
		fi
	done
}

# closed_profile <path...>: a sandbox profile that lets everything happen
# but reading the content of these folders, which fails with EPERM.
closed_profile() {
	local p
	echo '(version 1)'
	echo '(allow default)'
	for p in "$@"; do printf '(deny file-read-data (subpath "%s"))\n' "$p"; done
}

# sb <name> <args...>: broom in the sandbox of $PROFILE, otherwise as b.
sb() {
	local name=$1
	shift
	local saved=$BROOM
	BROOM=$WORK/sandboxed-broom
	b "$name" "$@"
	BROOM=$saved
}

case_access() {
	local archives=$HOME/Library/Developer/Xcode/Archives
	local safari=$HOME/Library/Caches/com.apple.Safari
	local cache_inside=$HOME/Library/Caches/com.example.broom-e2e.closed
	# A cache of root's, as a command run with sudo leaves one; one of
	# root's that the group staff may write to (umask 002); and one of
	# root's that an access control list lets runner empty.
	local root_cache=$HOME/Library/Caches/com.example.broom-e2e.sudo
	local group_cache=$HOME/Library/Caches/com.example.broom-e2e.staff
	local acl_cache=$HOME/Library/Caches/com.example.broom-e2e.acl
	# And one of root's whose list lets runner add entries and not delete
	# them: the system's yes to writing is not a yes to emptying.
	local drop_cache=$HOME/Library/Caches/com.example.broom-e2e.dropbox
	local cfg="$HOME/Library/Application Support/broom/config.json"
	local D=$HOME/BroomE2E-access
	local M=$HOME/.m2/repository/broom-e2e-access run kind

	say "what this runner's privacy protection allows the step shell"
	tcc_probe "step shell" | tee "$OUT/$CASE/tcc-step-shell.txt"
	if grep -q "Operation not permitted" "$OUT/$CASE/tcc-step-shell.txt"; then
		echo "the step shell has NO Full Disk Access" | tee -a "$OUT/$CASE/tcc-step-shell.txt"
	else
		echo "the step shell HAS Full Disk Access" | tee -a "$OUT/$CASE/tcc-step-shell.txt"
	fi
	csrutil status | tee -a "$OUT/$CASE/tcc-step-shell.txt" || true

	say "places closed by their permissions (EACCES) and by the sandbox (EPERM, as TCC refuses)"
	# The root of a rule (Xcode's archives) closed by its permissions; the
	# root of Safari's cache, which TCC closes on a Mac without Full Disk
	# Access, closed by the sandbox; and a cache whose inside is closed.
	[ -z "$(ls -A "$archives" 2>/dev/null)" ] || fail "$archives exists already, and holds something"
	touch "$WORK/access-made-archives"
	fill "$archives/2026-12-17/A.xcarchive/Info.plist" 4
	mkdir -p "$safari"
	fill "$cache_inside/data.bin" 64
	fill "$D/closed-eacces/secret.bin" 64
	fill "$D/closed-eperm/secret.bin" 64
	fill "$D/open.bin" 64
	chmod 000 "$archives" "$cache_inside" "$D/closed-eacces"
	PROFILE=$WORK/closed.sb
	closed_profile "$safari" "$D/closed-eperm" "$TRASH" >"$PROFILE"
	cat "$PROFILE"
	printf '#!/bin/sh\nexec /usr/bin/sandbox-exec -f "%s" "%s" "$@"\n' "$PROFILE" "$BROOM" >"$WORK/sandboxed-broom"
	chmod 755 "$WORK/sandboxed-broom"
	if /usr/bin/sandbox-exec -f "$PROFILE" ls "$D/closed-eperm" >/dev/null 2>"$WORK/eperm.err"; then
		fail "the sandbox does not close $D/closed-eperm"
	fi
	grep -q "Operation not permitted" "$WORK/eperm.err" || fail "the sandbox closes $D/closed-eperm, but not with EPERM: $(cat "$WORK/eperm.err")"
	/usr/bin/sandbox-exec -f "$PROFILE" ls "$TRASH" >/dev/null 2>&1 && fail "the sandbox does not close the Trash"
	ok "the sandbox refuses to list them with 'Operation not permitted', as TCC does"

	say "junk: closed roots of rules are listed as no access; the scan finishes and exits 0"
	for kind in b sb; do
		$kind scan-json scan --json
		expect_rc 0
		finding "$LAST" "$archives" '.rule == "xcode-archives" and .access == "none"'
		[ $kind = b ] || finding "$LAST" "$safari" '.rule == "safari-cache" and .access == "none"'
		finding "$LAST" "$cache_inside" '.access != "full"'
		jq -r '.findings[] | select(.access != "full") | "\(.access)\t\(.selected)\t\(.rule)\t\(.path)"' "$LAST" |
			tee "$OUT/$CASE/not-full-$kind.txt"
		$kind scan scan
		expect_rc 0
		grep -qF "$(tilde "$archives")  [no access]" "$LAST" || fail "the scan does not print [no access] for $archives"
		[ $kind = b ] || grep -qF "$(tilde "$safari")  [no access]" "$LAST" ||
			fail "the scan does not print [no access] for $safari"
	done
	ok "junk: [no access] for closed roots, by permissions and as TCC closes them"

	say "large files: closed folders are listed as no access, exit 0"
	for kind in b sb; do
		$kind large-json scan --module large --json
		expect_rc 0
		finding "$LAST" "$D/closed-eacces" '.access == "none"'
		[ $kind = b ] || finding "$LAST" "$D/closed-eperm" '.access == "none"'
	done
	ok "large files: closed folders are no access"

	say "clean and undo with the Trash closed to reading, as without Full Disk Access"
	fill "$M/lib/1.0/lib-1.0.jar" 64
	keep before-m2 "$M"
	sb clean clean --yes --rule maven-repository
	expect_rc 0
	last_run
	run=$RUN
	trashed "$run" "$M"
	ok "moved to the Trash without reading it"
	sb undo undo --last --yes
	expect_rc 0
	keep after-undo-m2 "$M"
	same "$OUT/$CASE/snap-before-m2.txt" "$OUT/$CASE/snap-after-undo-m2.txt" "put back from a Trash it could not read"
	restored "$run" "$M"
	sb startup-json startup --json
	expect_rc 0

	say "a cache that cannot be listed: no access, not selected, not taken even by its rule"
	chmod 700 "$cache_inside"
	keep before-closed-cache "$cache_inside"
	chmod 000 "$cache_inside"
	for kind in b sb; do
		$kind scan-json-closed scan --json
		expect_rc 0
		finding "$LAST" "$cache_inside" '.access == "none" and (.selected | not)'
	done
	b scan-closed scan
	expect_rc 0
	printed "$(tilde "$cache_inside")  [no access]" "$LAST"
	b clean-dry-run-closed clean --dry-run --rule user-caches
	expect_rc 0
	not_named "$cache_inside"
	b clean-closed clean --yes --rule user-caches
	expect_rc 0
	not_named "$cache_inside"
	chmod 700 "$cache_inside"
	keep after-closed-cache "$cache_inside"
	same "$OUT/$CASE/snap-before-closed-cache.txt" "$OUT/$CASE/snap-after-closed-cache.txt" "the closed cache is untouched"

	say "caches of root's: mode 755 and an ACL that only adds are held; mode 775 of the group staff, and an ACL for runner, go whole"
	for p in "$root_cache" "$group_cache" "$acl_cache" "$drop_cache"; do [ ! -e "$p" ] || fail "$p exists already"; done
	[ ! -e "$cfg" ] || fail "a broom configuration exists already"
	sudo -n /bin/mkdir -m 755 "$root_cache" || fail "cannot make $root_cache with sudo"
	sudo -n /bin/mkdir -m 775 "$group_cache" || fail "cannot make $group_cache with sudo"
	sudo -n /bin/mkdir -m 755 "$acl_cache" || fail "cannot make $acl_cache with sudo"
	sudo -n /bin/chmod +a "runner allow add_file,add_subdirectory,delete_child" "$acl_cache" ||
		fail "cannot give runner an ACL on $acl_cache"
	sudo -n /bin/mkdir -m 755 "$drop_cache" || fail "cannot make $drop_cache with sudo"
	sudo -n /bin/chmod +a "runner allow add_file,add_subdirectory" "$drop_cache" ||
		fail "cannot give runner an ACL on $drop_cache"
	for p in "$root_cache" "$group_cache" "$acl_cache" "$drop_cache"; do
		sudo -n /bin/dd if=/dev/urandom of="$p/cache.db" bs=1024 count=64 2>/dev/null ||
			fail "cannot write $p/cache.db with sudo"
		[ "$(stat -f %Su "$p")" = root ] && [ "$(stat -f %Su "$p/cache.db")" = root ] || fail "$p is not root's"
	done
	{
		stat -f '%Sp %Su:%Sg %N' "$root_cache" "$root_cache/cache.db" "$group_cache" "$acl_cache" "$drop_cache"
		/bin/ls -led "$acl_cache" "$drop_cache"
		/usr/bin/id -Gn
	} | tee "$OUT/$CASE/root-cache.txt"
	[ "$(stat -f %Sg "$group_cache")" = staff ] || fail "$group_cache does not have the group staff"
	case " $(/usr/bin/id -Gn) " in *" staff "*) ;; *) fail "runner is not in the group staff" ;; esac
	keep before-root-cache "$root_cache"
	keep before-drop-cache "$drop_cache"
	unheld "$root_cache" "$group_cache" "$acl_cache" "$drop_cache"
	b scan-json-root scan --json
	expect_rc 0
	finding "$LAST" "$root_cache" '.access == "held" and (.selected | not)'
	finding "$LAST" "$group_cache" '.access == "full" and .selected'
	finding "$LAST" "$acl_cache" '.access == "full" and .selected'
	finding "$LAST" "$drop_cache" '.access == "held" and (.selected | not)'
	b scan-root scan
	expect_rc 0
	printed "$(tilde "$root_cache")  [another user's]" "$LAST"
	printed "$(tilde "$drop_cache")  [another user's]" "$LAST"
	held_left
	# A plain clean, with every rule but user-caches switched off: what
	# it leaves is the point here, not the rest of the runner's junk.
	touch "$WORK/access-made-config"
	mkdir -p "$(dirname "$cfg")"
	bounded "$CMD_LIMIT" "$BROOM" rules --json |
		jq '{rules: (map(select(.id != "user-caches") | {(.id): false}) | add)}' >"$cfg" ||
		fail "cannot write $cfg"
	b clean-dry-run-root clean --dry-run
	expect_rc 0
	not_named "$root_cache"
	not_named "$drop_cache"
	listed "would remove" "$group_cache"
	listed "would remove" "$acl_cache"
	only_ours
	held_left
	b clean-root clean --yes
	expect_rc 0
	not_named "$root_cache"
	not_named "$drop_cache"
	listed removed "$group_cache"
	listed removed "$acl_cache"
	held_left
	unchanged root-cache "$root_cache" "a plain clean leaves the cache of root's"
	unchanged drop-cache "$drop_cache" "a plain clean leaves the cache of root's whose list only adds"
	for p in "$group_cache" "$acl_cache"; do
		absent "$p"
		last_done "$p" '.result == "removed"'
	done
	ok "the caches of root's that the system lets runner empty went whole"
	b clean-rule-root clean --yes --rule user-caches
	expect_rc 1
	listed failed "$root_cache" "another user's"
	listed failed "$drop_cache" "another user's"
	if grep -q "Full Disk Access" "$LAST"; then fail "Full Disk Access is suggested for a folder of root's ($LAST)"; fi
	unchanged root-cache "$root_cache" "named, nothing of it goes: all of it is root's"
	unchanged drop-cache "$drop_cache" "named, nothing of the cache whose list only adds goes"
	last_done "$root_cache" '.result == "failed" and any(.left[]?; .path == "cache.db")'
	rm -f "$cfg" "$WORK/access-made-config"
	ok "the cache of root's: held, left by a plain clean, named it fails as another user's, and the log says what stayed"

	chmod 755 "$archives" "$D/closed-eacces"
	rm -rf "$archives" "$cache_inside" "$D" "$M"
	sudo -n /bin/rm -rf "$HOME/Library/Caches/com.example.broom-e2e.sudo" \
		"$HOME/Library/Caches/com.example.broom-e2e.staff" "$HOME/Library/Caches/com.example.broom-e2e.acl" \
		"$HOME/Library/Caches/com.example.broom-e2e.dropbox"
}

# only_ours: a plain dry run here would take nothing but this script's
# own caches: every "would remove" line names a com.example.broom-e2e.*
# entry. Checked before the real clean runs.
only_ours() {
	local line
	while IFS= read -r line; do
		case "$line" in
		"would remove "*" ~/Library/Caches/com.example.broom-e2e."*) ;;
		"would remove "*) fail "a plain clean would take what is not this script's: $line ($LAST)" ;;
		esac
	done <"$LAST"
}

# last_done <path> <jq condition>: the last line of the removal log that
# says how the removal of the path ended meets the condition.
last_done() {
	jq -e -s --arg p "$1" "[.[] | select(.path == \$p and .event == \"done\")] | last | ($2)" "$LOG" >/dev/null ||
		fail "the removal log does not end the removal of $1 with $2"
}

# not_named <path>: the output of the last command does not name the path.
not_named() {
	if grep -qF -e "$(tilde "$1")" -e "$1" "$LAST"; then fail "broom names $1 ($LAST)"; fi
}

# held_left: the last command says how many entries that hold another
# user's folder a plain clean leaves (the runner may hold more than ours).
held_left() {
	grep -qE "^[0-9]+ items? holds? another user's folders?, so a plain clean leaves (it|them): " "$LAST" ||
		fail "broom does not say what a plain clean leaves of another user's ($LAST)"
}

# --- 5. large files, old files, duplicates ----------------------------------

case_large() {
	# A folder named *.noindex: Spotlight does not read what is in it.
	local D=$HOME/BroomE2E-large.noindex
	local big=$D/Movies/broom-e2e-big.mov old=$D/Archives/broom-e2e-old.zip
	local run p

	say "a large file and an old one, named on the command line"
	rm -rf "$D"
	fill "$big" $((24 * 1024))
	fill "$old" $((12 * 1024))
	opened_long_ago 202001151200 "$old"
	keep before-big "$big"
	keep before-old "$old"
	unheld "$big" "$old"

	b scan-json scan --module large --min-size 20MB --json
	expect_rc 0
	finding "$LAST" "$big" '(.selected | not)'
	finding "$LAST" "$old" '(.selected | not)'
	ok "both are listed and neither is selected for you"
	b clean-dry-run clean --module large --min-size 20MB --path "$big" --path "$old" --dry-run
	expect_rc 0
	listed "would trash" "$big"
	listed "would trash" "$old"
	unchanged big "$big" "the dry run lists the large file and leaves it"
	unchanged old "$old" "the dry run lists the old file and leaves it"
	b clean-nothing clean --module large --min-size 20MB --yes
	expect_rc 1
	printed "nothing was cleaned: this module takes only the entries you name with --path" "$LAST.stderr"
	unchanged big "$big" "without --path the large file stays"
	unchanged old "$old" "without --path the old file stays"

	unheld "$big" "$old"
	b clean clean --module large --min-size 20MB --path "$big" --path "$old" --yes
	expect_rc 0
	last_run
	run=$RUN
	for p in big old; do
		trashed "$run" "${!p}"
		snap "$T" >"$OUT/$CASE/snap-in-trash-$p.txt"
		same "$OUT/$CASE/snap-before-$p.txt" "$OUT/$CASE/snap-in-trash-$p.txt" "${!p} is whole in the Trash"
	done
	b undo undo --last --yes
	expect_rc 0
	for p in big old; do
		keep "after-undo-$p" "${!p}"
		same "$OUT/$CASE/snap-before-$p.txt" "$OUT/$CASE/snap-after-undo-$p.txt" "${!p} back as it was"
		restored "$run" "${!p}"
	done
	xattr -p 'com.apple.lastuseddate#PS' "$old" >/dev/null || fail "the record of the last opening did not come back with $old"
	ok "the old file keeps its record of the last opening"
	rm -rf "$D"
}

case_artifacts() {
	# A folder named *.noindex: Spotlight does not read what is in it.
	local P=$HOME/BroomE2E-projects.noindex
	local web=$P/web-shop nm=$P/web-shop/node_modules tgt=$P/cli-tool/target run p

	say "two projects in git: node_modules next to package.json, target next to Cargo.toml"
	rm -rf "$P"
	mkdir -p "$web" "$P/cli-tool/src"
	echo '{"name": "web-shop", "version": "1.0.0"}' >"$web/package.json"
	echo 'node_modules/' >"$web/.gitignore"
	fill "$nm/left-pad/index.js" 256
	printf '[package]\nname = "cli-tool"\nversion = "0.1.0"\n' >"$P/cli-tool/Cargo.toml"
	echo 'fn main() {}' >"$P/cli-tool/src/main.rs"
	echo '/target' >"$P/cli-tool/.gitignore"
	fill "$tgt/debug/cli-tool" 1024
	for p in "$web" "$P/cli-tool"; do
		{ git -C "$p" init -q && git -C "$p" add -A &&
			git -C "$p" -c user.name=e2e -c user.email=e2e@example.com commit -qm init; } || fail "git init in $p"
	done
	keep before-nm "$nm"
	keep before-tgt "$tgt"
	unheld "$P"

	b scan-json scan --module artifacts --json
	expect_rc 0
	finding "$LAST" "$nm" '(.selected | not)'
	finding "$LAST" "$tgt" '(.selected | not)'
	jq -e --arg p "$web/package.json" 'any(.findings[]; .path == $p) | not' "$LAST" >/dev/null || fail "a project file is listed"
	ok "both artifacts are listed, neither is selected for you"
	b clean-nothing clean --module artifacts --yes
	expect_rc 1
	printed "nothing was cleaned: this module takes only the entries you name with --path" "$LAST.stderr"
	for p in nm tgt; do unchanged "$p" "${!p}" "without --path ${!p} stays"; done
	b clean-dry-run clean --module artifacts --path "$nm" --path "$tgt" --dry-run
	expect_rc 0
	for p in nm tgt; do
		listed "would trash" "${!p}"
		unchanged "$p" "${!p}" "the dry run lists ${!p} and leaves it"
	done
	unheld "$P"
	b clean clean --module artifacts --path "$nm" --path "$tgt" --yes
	expect_rc 0
	last_run
	run=$RUN
	for p in nm tgt; do
		trashed "$run" "${!p}"
		snap "$T" >"$OUT/$CASE/snap-in-trash-$p.txt"
		same "$OUT/$CASE/snap-before-$p.txt" "$OUT/$CASE/snap-in-trash-$p.txt" "${!p} is whole in the Trash"
	done
	present "$web/package.json"
	[ -z "$(git -C "$web" status --porcelain)" ] || fail "the repository of $web changed"
	ok "the projects themselves are untouched"
	b undo undo --last --yes
	expect_rc 0
	for p in nm tgt; do
		keep "after-undo-$p" "${!p}"
		same "$OUT/$CASE/snap-before-$p.txt" "$OUT/$CASE/snap-after-undo-$p.txt" "${!p} back as it was"
		restored "$run" "${!p}"
	done
	rm -rf "$P"
}

case_diskusage() {
	local D=$HOME/BroomE2E-du
	local entry=$D/Old-Build typed run

	say "a folder named with --path, typed in another letter case than the disk has"
	rm -rf "$D"
	fill "$entry/obj/a.o" 512
	fill "$entry/bin/app" 256
	keep before-entry "$entry"
	typed=$D/old-build
	b scan-json scan --module diskusage --path "$D" --json
	expect_rc 0
	jq -e --arg p "$entry" 'any(.tree.children[]?; .path == $p and .type == "dir" and .access == "full" and .size > 0)' "$LAST" >/dev/null ||
		fail "the disk usage of $D does not list $entry ($LAST)"
	ok "the disk usage lists the folder under the name the disk has"
	b clean-dry-run clean --module diskusage --path "$typed" --dry-run
	expect_rc 0
	listed "would trash" "$entry"
	unchanged entry "$entry" "the dry run lists the folder under its own name and leaves it"
	b clean-nothing clean --module diskusage --yes
	expect_rc 1
	printed "nothing was cleaned: this module takes only the entries you name with --path" "$LAST.stderr"
	unchanged entry "$entry" "without --path nothing is taken"
	b clean clean --module diskusage --path "$typed" --yes
	expect_rc 0
	last_run
	run=$RUN
	trashed "$run" "$entry"
	ok "the entry went under the name the disk has"
	b undo undo --last --yes
	expect_rc 0
	unchanged entry "$entry" "the folder is back as it was, under its own name"
	restored "$run" "$entry"
	rm -rf "$D"
}

case_dupes() {
	local D=$HOME/BroomE2E-dupes
	local cfg_dir=$HOME/Library/Application\ Support/broom
	local keep_=$D/Pictures/broom-e2e-photo.jpg copy=$D/Downloads/broom-e2e-photo\ copy.jpg other=$D/Pictures/broom-e2e-other.jpg
	local run

	say "two identical files and a third that differs, in a folder named in the configuration"
	rm -rf "$D"
	fill "$keep_" 2048
	sleep 1 # the copy is the younger one by creation time, a whole second apart
	mkdir -p "$(dirname "$copy")"
	cp "$keep_" "$copy"
	fill "$other" 2048
	mkdir -p "$D/locked" && fill "$D/locked/x.jpg" 2048 && chmod 000 "$D/locked"
	if [ -e "$cfg_dir/config.json" ]; then fail "a broom configuration exists already"; fi
	touch "$WORK/dupes-made-config"
	mkdir -p "$cfg_dir"
	printf '{"duplicates": {"folders": ["%s"]}}\n' "$D" >"$cfg_dir/config.json"
	keep before-copy "$copy"
	keep before-keep "$keep_"

	b scan-json scan --module dupes --json
	expect_rc 0
	finding "$LAST" "$copy" "(.selected | not) and ((.note // \"\") | contains(\"$(basename "$keep_")\"))"
	jq -e --arg p "$keep_" 'any(.findings[]; .path == $p) | not' "$LAST" >/dev/null || fail "the copy that stays is listed as an extra copy"
	jq -e --arg p "$other" 'any(.findings[]; .path == $p) | not' "$LAST" >/dev/null || fail "a file that differs is listed as a copy"
	finding "$LAST" "$D/locked" '.access == "none"'
	ok "the younger copy is the extra one, the other file is no copy, the locked folder is no access"

	b clean-refused clean --module dupes --path "$keep_" --yes
	expect_rc 1
	listed "refused" "$keep_" "not something this scan found"
	printed "nothing was cleaned: a path named with --path was refused" "$LAST.stderr"
	unchanged keep "$keep_" "the copy that stays cannot be named"
	unchanged copy "$copy" "and nothing else goes either"
	b clean-dry-run clean --module dupes --path "$copy" --dry-run
	expect_rc 0
	listed "would trash" "$copy"
	unchanged copy "$copy" "the dry run lists the copy and leaves it"
	b clean clean --module dupes --path "$copy" --yes
	expect_rc 0
	last_run
	run=$RUN
	trashed "$run" "$copy"
	unchanged keep "$keep_" "the copy that stays is untouched"
	cmp -s "$keep_" "$T" || fail "the copy in the Trash differs from the one that stays"
	ok "the copy is in the Trash, the original stays with the same content"
	b undo undo --last --yes
	expect_rc 0
	keep after-undo-copy "$copy"
	same "$OUT/$CASE/snap-before-copy.txt" "$OUT/$CASE/snap-after-undo-copy.txt" "the copy is back as it was"
	restored "$run" "$copy"

	chmod 755 "$D/locked"
	rm -rf "$D" "$cfg_dir/config.json"
}

# --- 6. the released cask from the tap --------------------------------------

case_tap() {
	local bin real version
	say "brew install adzpm/tap/broom: the released cask, with its quarantine step"
	brew_ install --cask adzpm/tap/broom || fail "brew install --cask adzpm/tap/broom"
	cask_version broom
	version=$CV
	[ -n "$version" ] || fail "Homebrew does not list the cask after installing it"
	bin=$(bounded 60 brew --prefix)/bin/broom
	[ -x "$bin" ] || fail "no broom at $bin after the install"
	real=$(readlink -f "$bin")
	echo "cask $version, $bin -> $real"
	xattr -l "$real" | tee "$OUT/$CASE/xattr.txt"
	grep -q com.apple.quarantine "$OUT/$CASE/xattr.txt" && fail "the installed binary still has the quarantine flag"
	ok "the installed binary has no quarantine flag"
	BROOM=$bin
	b version --version
	expect_rc 0
	printed "$version" "$LAST"
	ok "broom --version prints $version"
	b scan scan
	expect_rc 0
	b scan-json scan --json
	expect_rc 0
	jq -e '.findings | type == "array"' "$LAST" >/dev/null || fail "broom scan --json printed no findings"
	ok "the released binary scans the real home"
	brew_ uninstall --cask adzpm/tap/broom || fail "brew uninstall --cask adzpm/tap/broom"
	absent "$bin"
	ok "brew uninstall removes it"
}

# --- 7. the interface ---------------------------------------------------------
#
# The same work through the screens: the real binary in a real
# pseudo-terminal of a fixed size, on the runner's real home. The terminal
# is tools/e2etty, a test binary: a small server that runs broom in a pty,
# keeps what it draws in a terminal emulator (charm.land/cvt) and answers
# on a socket: keys in, the screen out as text. The runner images have no
# tmux, and Homebrew builds it from source on Intel, which takes minutes;
# old GNU screen of macOS draws nothing of broom's. Nothing
# waits for a fixed time: after a key the script waits for what that key
# must bring to the screen, polling, and gives up after UI_LIMIT seconds
# with the last screen in the log. A key goes in only once the screen
# shows the effect of the one before (an escape followed too fast by
# another key would reach broom as one key with Alt).
#
# Before a removal is confirmed, the confirmation is read and the case
# fails if it lists anything but this script's own entries, by path.

UI_LIMIT=${UI_LIMIT:-120}
UI_COLS=100
UI_ROWS=40
UI_SOCK=$WORK/e2etty.sock
UI_SHOT=0
E2ETTY=${E2ETTY:-$RUNNER_TEMP/e2etty}

# tty_ <verb> [args...]: a request to the driver of this run's terminal.
tty_() {
	local verb=$1
	shift
	bounded 30 "$E2ETTY" "$verb" "$UI_SOCK" "$@"
}

# ui_start: broom's interface in a terminal of UI_COLSxUI_ROWS, English;
# the server stays when broom ends, so that its last screen can be read.
ui_start() {
	[ -x "$E2ETTY" ] || fail "no terminal driver at $E2ETTY (go test -c -o \$RUNNER_TEMP/e2etty ./tools/e2etty)"
	ui_stop
	"$E2ETTY" serve "$UI_SOCK" "$UI_COLS" "$UI_ROWS" /usr/bin/env BROOM_LANG=en "$BROOM" \
		>"$OUT/$CASE/e2etty.log" 2>&1 &
	echo $! >"$WORK/e2etty.pid"
	local start=$SECONDS
	until tty_ status >/dev/null 2>&1; do
		[ $((SECONDS - start)) -lt "$UI_LIMIT" ] || fail "the terminal driver did not start ($OUT/$CASE/e2etty.log)"
		sleep 0.2
	done
	echo "terminal: ${UI_COLS}x${UI_ROWS} TERM=xterm-256color, broom $(tty_ status)" | tee "$OUT/$CASE/terminal.txt"
}

# ui_stop: ends broom and the driver, if one runs.
ui_stop() {
	local pid
	if [ -S "$UI_SOCK" ]; then tty_ stop >/dev/null 2>&1; fi
	pid=$(cat "$WORK/e2etty.pid" 2>/dev/null)
	if [ -n "$pid" ]; then
		kill "$pid" >/dev/null 2>&1
		wait "$pid" 2>/dev/null
	fi
	rm -f "$UI_SOCK" "$WORK/e2etty.pid"
	return 0
}

# ui_text: the screen now, as text.
ui_text() { tty_ screen 2>/dev/null; }

# ui_shot <name>: the screen now, kept as evidence; its path in SHOT.
ui_shot() {
	UI_SHOT=$((UI_SHOT + 1))
	SHOT=$OUT/$CASE/screen-$(printf '%02d' "$UI_SHOT")-$1.txt
	ui_text >"$SHOT"
}

# ui_key <key...>: keys by name (Enter, Escape, Space) or character. Never
# y, which confirms a removal or a restore: only ui_confirm sends it.
ui_key() {
	local k
	for k in "$@"; do
		case "$k" in y | Y) fail "ui_key refuses $k: only ui_confirm confirms" ;; esac
	done
	printf '[%s] key: %s\n' "$CASE" "$*"
	tty_ key "$@" || fail "cannot send the keys $*"
}

# ui_type <text>: the text, literally; never with a y in it.
ui_type() {
	case "$1" in *[yY]*) fail "ui_type refuses a text with a y in it: $1" ;; esac
	printf '[%s] type: %s\n' "$CASE" "$1"
	tty_ type "$1" || fail "cannot type $1"
}

# ui_confirm: y, the one way it is sent: only on the very screen that
# confirm_lists_only passed (no other screen read since), and never in a
# case that sets UI_NO_CONFIRM.
UI_CHECKED=""
ui_confirm() {
	[ -z "${UI_NO_CONFIRM:-}" ] || fail "this case never confirms"
	[ -n "$UI_CHECKED" ] && [ "$UI_CHECKED" = "$SHOT" ] ||
		fail "no confirmation checked on the screen now shown ($SHOT)"
	UI_CHECKED=""
	printf '[%s] key: y (the confirmation in %s)\n' "$CASE" "$SHOT"
	tty_ key y || fail "cannot send y"
}

# ui_wait <what> <command...>: polls the screen (in UI, a file) until the
# command, run on it, succeeds. On timeout the case fails with the screen.
UI=$WORK/screen.txt
ui_wait() {
	local what=$1 start=$SECONDS
	shift
	while :; do
		ui_text >"$UI"
		if "$@"; then
			ui_shot "$(echo "$what" | tr -c 'A-Za-z0-9\n-' '-' | cut -c1-40)"
			printf '[%s] screen: %s (after %ss)\n' "$CASE" "$what" "$((SECONDS - start))"
			return 0
		fi
		if [ $((SECONDS - start)) -ge "$UI_LIMIT" ]; then
			ui_shot timeout
			echo "----- the last screen ($SHOT) -----" >&2
			cat "$SHOT" >&2
			echo "-----" >&2
			fail "waited ${UI_LIMIT}s for the screen to show: $what"
		fi
		sleep 0.2
	done
}

# Conditions on the screen in UI.
shows() { grep -qF -- "$1" "$UI"; }
shows_re() { grep -qE -- "$1" "$UI"; }
lacks() { ! grep -qF -- "$1" "$UI"; }
# details_has <line>: the details pane (between the first rule of ─ and
# the next) has a line that is exactly this, but for the margin.
details_has() {
	awk -v want="$1" '
		/^─/ { n++; next }
		/^▔/ { exit }
		n == 1 { sub(/^ +/, ""); sub(/ +$/, ""); if ($0 == want) found = 1 }
		END { exit !found }' "$UI"
}
# row <box> <name> [badge]: a row of the tree whose box is ◼ (ticked),
# ◻ (not ticked) or · (no box), whose label is the name, then nothing but
# the badge, if one is given, and the size.
row() {
	local re
	re="^ +$1 +$(re_escape "$2")"
	if [ $# -ge 3 ]; then re="$re +$(re_escape "$3")"; fi
	re="$re +[0-9][0-9.,]* (B|kB|MB|GB|TB|PB|EB)$"
	grep -qE -- "$re" "$UI"
}
re_escape() { printf '%s' "$1" | sed -e 's/[][\.*^$+?(){}|/]/\\&/g'; }
selected_is() { shows_re "SELECTED $1 OF [0-9]+"; }

# ui_filter <text>: the filter of a tree, typed and kept.
ui_filter() {
	ui_key /
	ui_wait "the filter prompt" shows "enter  keep filter"
	ui_type "$1"
	ui_wait "the filter typed" shows_re "^ +/ $(re_escape "$1")\$"
	ui_key Enter
	ui_wait "the filter kept" shows "filter: $1 (esc clears)"
}

ui_unfilter() {
	ui_key Escape
	ui_wait "the filter cleared" lacks "filter: "
}

# ui_down_to <line> <max>: moves the cursor down, a key at a time, until
# the details pane shows the line. A key's effect is the details pane
# changing, which nothing but the cursor changes.
ui_down_to() {
	local want=$1 max=$2 i=0 before
	ui_wait "the screen" true
	while ! details_has "$want"; do
		i=$((i + 1))
		[ $i -le "$max" ] || fail "the cursor did not reach a row showing \"$want\" in $max moves ($SHOT)"
		before=$(details_text)
		ui_key j
		ui_wait "the cursor moved" details_changed "$before"
	done
	ok "the cursor is on the row of $want"
}
details_text() { awk '/^─/ { n++; next } /^▔/ { exit } n == 1' "$UI"; }
details_changed() { [ "$(details_text)" != "$1" ]; }

# CONFIRM_ROW: a row of the confirmation's list, as planList
# (internal/ui/flow_view.go) draws it: the size (i18n.Bytes, from B to EB),
# "≥ " before it when the entry could be read only in part, then "to
# Trash" when it goes there, "in use" when an application that runs keeps
# it, and the path (or the first line of a command). The fifth group is
# what follows the marks.
CONFIRM_ROW='^ +(≥ )?[0-9][0-9.,]* (B|kB|MB|GB|TB|PB|EB)  (to Trash  )?(in use  )?(.+)$'

# confirm_heading: the count of the confirmation's heading ("CLEAN 3 ITEMS"
# or "RESTORE 8 ITEMS"), empty when it has none.
confirm_heading() { sed -nE 's/^ +(CLEAN|RESTORE) ([0-9]+) ITEMS? .*/\2/p' "$UI" | head -1; }

# confirm_lists_only <count> <path...>: the confirmation in UI lists
# exactly these paths, each once, and nothing else: count items, every
# row of a size and a path one of them, and all of them shown.
confirm_lists_only() {
	local count=$1 line path p n=0 found
	shift
	shows_re "^ +(CLEAN|RESTORE) $count ITEMS? " || fail "the confirmation is not for $count items ($SHOT)"
	if shows "Showing "; then fail "the confirmation does not show all its entries at once ($SHOT)"; fi
	while IFS= read -r line; do
		path=$(printf '%s\n' "$line" | sed -nE "s/$CONFIRM_ROW/\\5/p")
		[ -n "$path" ] || continue
		n=$((n + 1))
		found=""
		for p in "$@"; do
			if [ "$path" = "$p" ] || [ "$path" = "$(tilde "$p")" ]; then found=1; fi
		done
		[ -n "$found" ] || fail "the confirmation lists what is not this script's: $path ($SHOT)"
	done <"$UI"
	[ "$n" -eq "$count" ] || fail "the confirmation lists $n entries, not $count ($SHOT)"
	for p in "$@"; do
		grep -qE -- "^ +(≥ )?[0-9][0-9.,]* (B|kB|MB|GB|TB|PB|EB)  (to Trash  )?(in use  )?($(re_escape "$p")|$(re_escape "$(tilde "$p")"))$" "$UI" ||
			fail "the confirmation does not list $p ($SHOT)"
	done
	ok "the confirmation lists exactly this script's $count entries"
	UI_CHECKED=$SHOT
}

# confirm_rows: every row of the confirmation shown, its path alone, one a
# line, into $WORK/confirm-rows.txt; a list that scrolls is read to its
# end with the arrow key, each step waiting for the list to move. Fails
# unless it read as many entries as the heading says the clean takes.
confirm_rows() {
	local shown total count read
	count=$(confirm_heading)
	[ -n "$count" ] || fail "the confirmation does not say how many items it cleans ($SHOT)"
	: >"$WORK/confirm-rows.txt"
	while :; do
		sed -nE "s/$CONFIRM_ROW/\\5/p" "$UI" >>"$WORK/confirm-rows.txt"
		shown=$(sed -nE 's/^ +Showing [0-9]+ to ([0-9]+) of ([0-9]+)\..*/\1 \2/p' "$UI")
		[ -n "$shown" ] || break
		total=${shown#* }
		[ "${shown% *}" -lt "$total" ] || break
		ui_key Down
		ui_wait "the list moved on" eval "! shows_re '^ +Showing [0-9]+ to ${shown% *} of $total\.'"
	done
	sort -u -o "$WORK/confirm-rows.txt" "$WORK/confirm-rows.txt"
	read=$(wc -l <"$WORK/confirm-rows.txt" | tr -d ' ')
	if [ "$read" -ne "$count" ]; then
		echo "----- the heading -----" >&2
		grep -E '^ +(CLEAN|RESTORE) [0-9]+ ITEMS? ' "$UI" >&2
		echo "----- the $read entries read -----" >&2
		cat "$WORK/confirm-rows.txt" >&2
		echo "-----" >&2
		fail "read $read entries of the confirmation, whose heading says $count: $(tr '\n' ';' <"$WORK/confirm-rows.txt") ($SHOT)"
	fi
	echo "[$CASE] the confirmation lists $read entries, all of the $count it cleans"
}

# ui_home_open <number> <title> <masthead>: from the home screen just
# opened (cursor on 01), moves to the module a key at a time, each once
# the cursor shows on the row before, and opens it.
ui_home_open() {
	local i
	ui_wait "the home screen" shows "01  Junk cleanup"
	ui_wait "the cursor on 01" home_cursor_at 01
	i=1
	while [ "$i" -lt "$1" ]; do
		ui_key j
		i=$((i + 1))
		ui_wait "the cursor on $(printf '%02d' "$i")" home_cursor_at "$(printf '%02d' "$i")"
	done
	ui_wait "the cursor on $2" home_cursor_on "$(printf '%02d' "$1")  $2"
	ui_key Enter
	ui_wait "$3 opened" shows "$3"
}
# home_cursor_at <number>: the description line is under the row of that
# number.
home_cursor_at() {
	awk -v want="$1" '
		found_row { exit !($0 ~ /^      [^ ]/) }
		$1 == want { found_row = 1 }
		END { if (!found_row) exit 1 }' "$UI"
}

# home_cursor_on <row>: the description line is under this row (the home
# screen describes the row the cursor is on, and only it).
home_cursor_on() {
	awk -v want="$1" '
		found_row { exit !($0 ~ /^      [^ ]/) }
		{ line = $0; sub(/^ +/, "", line); sub(/ +$/, "", line) }
		line == want { found_row = 1 }
		END { if (!found_row) exit 1 }' "$UI"
}

# The junk the interface cleans, its own names so that a filter finds them
# and nothing else; and two the interface must never select by itself.
UI_C=$HOME/Library/Caches/com.example.broomuicache
UI_L=$HOME/Library/Logs/com.example.broomuilog
UI_ARCHIVES=$HOME/Library/Developer/Xcode/Archives
UI_A=$UI_ARCHIVES/2026-12-18-broomuiarchive
UI_HELD=$HOME/Library/Caches/com.example.broomuiheld
UI_LOCKED=$HOME/Library/Caches/com.example.broomuilocked
UI_CFG="$HOME/Library/Application Support/broom/config.json"
UI_APP="/Applications/Broom E2E UI.app"
UI_APP_ID=com.example.broomuiapp

# ui_config: only the rules these cases use, so that the scan is short and
# lists little of the runner's own; what is selected is checked anyway.
ui_config() {
	[ ! -e "$UI_CFG" ] || fail "a broom configuration exists already"
	touch "$WORK/ui-made-config"
	mkdir -p "$(dirname "$UI_CFG")"
	bounded "$CMD_LIMIT" "$BROOM" rules --json |
		jq '{rules: (map(select(.id != "user-caches" and .id != "user-logs" and .id != "xcode-archives") | {(.id): false}) | add)}' \
			>"$UI_CFG" || fail "cannot write $UI_CFG"
}

# 7a. Junk cleanup: the home screen, the scan, what is ticked, select
# nothing, tick this script's three entries by hand, read the
# confirmation, clean; then the disk and the log.
case_ui_junk() {
	local p run
	say "junk of this script's, and only three rules"
	for p in "$UI_C" "$UI_L" "$UI_A"; do [ ! -e "$p" ] || fail "$p exists already"; done
	[ -z "$(ls -A "$UI_ARCHIVES" 2>/dev/null)" ] || fail "$UI_ARCHIVES exists already, and holds something"
	touch "$WORK/ui-made-archives"
	fill "$UI_C/blobs/a.bin" 512
	fill "$UI_C/index.db" 64
	fill "$UI_L/app.log" 128
	fill "$UI_A/BroomUI.xcarchive/Products/Applications/BroomUI.app/Contents/MacOS/BroomUI" 256
	plutil -create xml1 "$UI_A/BroomUI.xcarchive/Info.plist"
	keep before-C "$UI_C"
	keep before-L "$UI_L"
	keep before-A "$UI_A"
	unheld "$UI_C" "$UI_L"
	ui_config

	say "the home screen, then Junk cleanup"
	ui_start
	ui_home_open 1 "Junk cleanup" "JUNK CLEANUP"
	ui_wait "the scan done" shows_re "SELECTED [0-9]+ OF [0-9]+"

	say "this script's entries: the caches and logs ticked, the archive (caution) not"
	ui_filter broomui
	ui_wait "the three entries listed" \
		eval 'row ◼ com.example.broomuicache && row ◼ com.example.broomuilog && row ◻ 2026-12-18-broomuiarchive'
	ok "the cache and the log are ticked for you; the archive, of a caution rule, is not"
	ui_unfilter

	say "select nothing, then tick this script's three by hand"
	ui_key n
	ui_wait "nothing selected" selected_is 0
	ui_pick com.example.broomuicache "$(tilde "$UI_C")" 1
	ui_pick com.example.broomuilog "$(tilde "$UI_L")" 2
	ui_pick 2026-12-18-broomuiarchive "$(tilde "$UI_A")" 3

	say "the confirmation: this script's three, nothing else"
	ui_key c
	ui_wait "the confirmation" shows "y  CLEAN NOW"
	confirm_lists_only 3 "$UI_C" "$UI_L" "$UI_A"
	unchanged C "$UI_C" "$UI_C unchanged until the confirmation"
	unchanged L "$UI_L" "$UI_L unchanged until the confirmation"
	unchanged A "$UI_A" "$UI_A unchanged until the confirmation"
	ui_confirm
	ui_wait "the summary" shows "DONE ·"
	ui_wait "the summary of three" eval 'shows_re "Removed +2 items" && shows_re "Trashed +1 item"'

	say "on disk: the cache and the log gone for good, the archive whole in the Trash, all in the log"
	last_run
	run=$RUN
	echo "$run" >"$WORK/ui-junk-run"
	for p in "$UI_C" "$UI_L"; do
		absent "$p"
		logged "$run" "$p" removed || fail "the removal log has no 'removed' for $p in run $run"
		trash_path_of "$p"
		[ -z "$TP" ] || fail "$p was removed for good, yet broom undo lists it in the Trash"
	done
	ok "the cache and the log are gone for good, and the log says so"
	trashed "$run" "$UI_A"
	snap "$T" >"$OUT/$CASE/snap-in-trash-A.txt"
	same "$OUT/$CASE/snap-before-A.txt" "$OUT/$CASE/snap-in-trash-A.txt" "the archive is whole in the Trash"
	ui_stop
	rm -f "$UI_CFG" "$WORK/ui-made-config"
}

# ui_pick <filter> <path shown> <selected after>: filters down to one
# entry, moves to it, ticks it, and clears the filter.
ui_pick() {
	ui_filter "$1"
	ui_down_to "$2" 6
	ui_key Space
	ui_wait "$1 ticked" eval "row ◼ '$1' && selected_is $3"
	ui_unfilter
}

# 7b. Uninstall through the screens: the list, the filter, the
# application's tree with every entry ticked, the confirmation, the move.
case_ui_uninstall() {
	local i p run
	say "a synthetic application with leftovers"
	[ ! -e "$UI_APP" ] || fail "$UI_APP exists already"
	leftover_paths "$UI_APP_ID"
	for p in "${LEFT[@]}"; do [ ! -e "$p" ] || fail "$p exists already"; done
	APP=$UI_APP ID=$UI_APP_ID NAME="Broom E2E UI" make_app
	leftovers "$UI_APP_ID"
	local paths=("$UI_APP" "${LEFT[@]}")
	i=0
	for p in "${paths[@]}"; do
		keep "before-$i" "$p"
		i=$((i + 1))
	done

	no_other_copy "$UI_APP_ID" "$UI_APP"
	ui_start
	ui_home_open 2 "Uninstall applications" "UNINSTALL APPLICATIONS"
	ui_wait "the list of applications" shows_re "[0-9]+ APPLICATIONS"
	ui_filter "broom e2e ui"
	ui_wait "the application under the cursor" details_has "$UI_APP · $UI_APP_ID"
	ui_key Enter
	ui_wait "the application's tree" eval 'shows "UNINSTALL › BROOM E2E UI" && shows_re "SELECTED [0-9]+ OF [0-9]+"'
	# shellcheck disable=SC2016 # expanded by eval, at each look
	ui_wait "every entry of it ticked" eval 'row ◼ "Broom E2E UI.app" &&
		row ◼ "Application Support/$UI_APP_ID" && row ◼ "Caches/$UI_APP_ID" &&
		row ◼ "Preferences/$UI_APP_ID.plist" && row ◼ "Saved Application State/$UI_APP_ID.savedState" &&
		row ◼ "HTTPStorages/$UI_APP_ID" && row ◼ "Logs/$UI_APP_ID" && selected_is 7'
	ui_key c
	ui_wait "the confirmation" shows "y  CLEAN NOW"
	confirm_lists_only 7 "${paths[@]}"
	i=0
	for p in "${paths[@]}"; do
		unchanged "$i" "$p" "$p unchanged until the confirmation"
		i=$((i + 1))
	done
	ui_confirm
	ui_wait "the summary" eval 'shows "DONE ·" && shows_re "Trashed +7 items"'

	say "on disk: the application and its leftovers whole in the Trash"
	last_run
	run=$RUN
	echo "$run" >"$WORK/ui-uninstall-run"
	i=0
	for p in "${paths[@]}"; do
		trashed "$run" "$p"
		snap "$T" >"$OUT/$CASE/snap-in-trash-$i.txt"
		same "$OUT/$CASE/snap-before-$i.txt" "$OUT/$CASE/snap-in-trash-$i.txt" "$p is whole in the Trash"
		i=$((i + 1))
	done
	ui_stop
}

# 7c. Undo through the screens: the runs of 7a and 7b, ticked by their
# identifiers in the details pane, restored, and back as they were.
case_ui_undo() {
	local junk_run app_run i p
	junk_run=$(cat "$WORK/ui-junk-run" 2>/dev/null)
	app_run=$(cat "$WORK/ui-uninstall-run" 2>/dev/null)
	[ -n "$junk_run" ] && [ -n "$app_run" ] || fail "ui-junk and ui-uninstall must have passed first"
	leftover_paths "$UI_APP_ID"
	local paths=("$UI_APP" "${LEFT[@]}")

	ui_start
	ui_home_open 9 "Undo" "UNDO"
	ui_wait "the runs" shows_re "SELECTED 0 OF [0-9]+ THAT CAN BE RESTORED"
	ui_down_to "$app_run" 40
	ui_key Space
	ui_wait "the uninstall run ticked" shows_re "SELECTED 7 OF [0-9]+ THAT CAN BE RESTORED"
	ui_down_to "$junk_run" 40
	ui_key Space
	ui_wait "the junk run ticked" shows_re "SELECTED 8 OF [0-9]+ THAT CAN BE RESTORED"
	ui_key u
	ui_wait "the confirmation" shows "y  RESTORE NOW"
	confirm_lists_only 8 "${paths[@]}" "$UI_A"
	ui_confirm
	ui_wait "the summary" eval 'shows "DONE ·" && shows_re "Restored +8 items"'

	say "on disk: all of it back, the same files with the same content"
	i=0
	for p in "${paths[@]}"; do
		snap "$p" >"$OUT/$CASE/snap-after-undo-$i.txt" || fail "cannot read $p after the undo"
		same "$OUT/ui-uninstall/snap-before-$i.txt" "$OUT/$CASE/snap-after-undo-$i.txt" "$p back as it was"
		restored "$app_run" "$p"
		i=$((i + 1))
	done
	snap "$UI_A" >"$OUT/$CASE/snap-after-undo-A.txt" || fail "cannot read $UI_A after the undo"
	same "$OUT/ui-junk/snap-before-A.txt" "$OUT/$CASE/snap-after-undo-A.txt" "$UI_A back as it was"
	restored "$junk_run" "$UI_A"
	for p in "$UI_C" "$UI_L"; do absent "$p"; done
	ok "what went for good stays gone"
	codesign --verify --deep --strict "$UI_APP" || fail "the signature of the restored $UI_APP does not verify"
	ui_stop
}

# 7d. What is never selected for you: a cache of root's, as sudo leaves one
# ("another user's"), and one holding a locked file ("locked"). Each is
# listed with its badge and an empty box, before and after "select
# suggested" (a), while a cache of this script's next to them is ticked.
case_ui_unselectable() {
	# The runner's own suggested caches are on this case's confirmation:
	# it reads it and declines, and ui_confirm refuses to send y here.
	local UI_NO_CONFIRM=1 p
	say "a cache of root's, a cache with a locked file, and an ordinary one"
	for p in "$UI_HELD" "$UI_LOCKED" "$UI_C"; do [ ! -e "$p" ] || fail "$p exists already"; done
	sudo -n /bin/mkdir -m 755 "$UI_HELD" || fail "cannot make $UI_HELD with sudo"
	sudo -n /bin/dd if=/dev/urandom of="$UI_HELD/cache.db" bs=1024 count=64 2>/dev/null || fail "cannot write $UI_HELD/cache.db"
	fill "$UI_LOCKED/cache.db" 64
	chflags uchg "$UI_LOCKED/cache.db" || fail "cannot lock $UI_LOCKED/cache.db"
	fill "$UI_C/index.db" 64
	keep before-held "$UI_HELD"
	keep before-locked "$UI_LOCKED"
	unheld "$UI_C"
	ui_config

	ui_start
	ui_home_open 1 "Junk cleanup" "JUNK CLEANUP"
	ui_wait "the scan done" shows_re "SELECTED [0-9]+ OF [0-9]+"
	ui_filter broomui
	ui_wait "the badges, and no tick" eval "row ◻ com.example.broomuiheld \"ANOTHER USER'S\" &&
		row ◻ com.example.broomuilocked LOCKED && row ◼ com.example.broomuicache"
	ok "another user's and locked: listed with their badges, not ticked for you"
	ui_unfilter
	ui_key n
	ui_wait "nothing selected" selected_is 0
	ui_key a
	ui_wait "the suggestions selected" eval '! selected_is 0'
	ui_filter broomui
	ui_wait "the suggestions, without the two" eval "row ◻ com.example.broomuiheld \"ANOTHER USER'S\" &&
		row ◻ com.example.broomuilocked LOCKED && row ◼ com.example.broomuicache"
	ok "select suggested ticks the ordinary cache and neither of the two"

	say "the confirmation of what is selected: the ordinary cache, neither of the two; declined"
	ui_unfilter
	ui_key c
	ui_wait "the confirmation" shows "y  CLEAN NOW"
	confirm_rows
	grep -qxF -- "$(tilde "$UI_C")" "$WORK/confirm-rows.txt" || fail "the confirmation does not list $UI_C ($WORK/confirm-rows.txt)"
	for p in "$UI_HELD" "$UI_LOCKED"; do
		if grep -qxF -e "$(tilde "$p")" -e "$p" "$WORK/confirm-rows.txt"; then fail "the confirmation lists $p"; fi
	done
	ok "the confirmation lists the ordinary cache and neither of the two"
	ui_key n
	ui_wait "back on the tree, nothing removed" eval 'lacks "CLEAN NOW" && shows_re "SELECTED [0-9]+ OF [0-9]+"'
	ui_key q
	ui_stop
	unchanged held "$UI_HELD" "the cache of root's is untouched"
	unchanged locked "$UI_LOCKED" "the cache with a locked file is untouched"
	rm -f "$UI_CFG" "$WORK/ui-made-config"
}

# shellcheck disable=SC2329 # called by name, after the case
cleanup_ui_junk() {
	ui_stop
	rm -rf "$UI_C" "$UI_L" "$UI_A"
	if [ -e "$WORK/ui-made-config" ]; then rm -f "$UI_CFG" "$WORK/ui-made-config"; fi
	return 0
}

# shellcheck disable=SC2329 # called by name, after the case
cleanup_ui_uninstall() {
	ui_stop
	rm -rf "$UI_APP"
	leftover_paths "$UI_APP_ID"
	rm -rf "${LEFT[@]}"
}

# shellcheck disable=SC2329 # called by name, after the case
cleanup_ui_undo() {
	cleanup_ui_uninstall
	rm -rf "$UI_A"
	if [ -e "$WORK/ui-made-archives" ]; then
		rmdir "$UI_ARCHIVES" 2>/dev/null
		rm -f "$WORK/ui-made-archives"
	fi
	return 0
}

# shellcheck disable=SC2329 # called by name, after the case
cleanup_ui_unselectable() {
	ui_stop
	sudo -n /bin/rm -rf "$HOME/Library/Caches/com.example.broomuiheld" 2>/dev/null
	chflags -R nouchg "$UI_LOCKED" 2>/dev/null
	rm -rf "$UI_LOCKED" "$UI_C"
	if [ -e "$WORK/ui-made-config" ]; then rm -f "$UI_CFG" "$WORK/ui-made-config"; fi
	return 0
}

# --- cleanup ----------------------------------------------------------------
#
# After each case, passed or not, cleanup_<case> takes away what the case
# made, so that a case that failed half way does not fail the next one
# with a second, misleading error. Every path is a fixed name the case
# itself made under the checked home folder.

# shellcheck disable=SC2329 # called by name, after the case
cleanup_junk() {
	rm -rf "$HOME/Library/Caches/com.example.broom-e2e" "$HOME/Library/Logs/com.example.broom-e2e" \
		"$HOME/Library/Developer/Xcode/Archives/2026-12-17-broom-e2e" "$HOME/.m2/repository/broom-e2e" \
		"$HOME/.cache/broom-e2e"
	rmdir "$HOME/Library/Developer/Xcode/Archives" 2>/dev/null
	return 0
}

# shellcheck disable=SC2329 # called by name, after the case
cleanup_uninstall_app() {
	rm -rf "/Applications/Broom E2E.app"
	leftover_paths com.example.broom-e2e.app
	rm -rf "${LEFT[@]}"
}

# shellcheck disable=SC2329 # called by name, after the case
cleanup_startup() {
	launchctl bootout "$GUI/$AGENT" >/dev/null 2>&1
	launchctl enable "$GUI/$AGENT" >/dev/null 2>&1
	rm -rf "$AGENT_PLIST" "$AGENT_DIR"
	return 0
}

# shellcheck disable=SC2329 # called by name, after the case
cleanup_large() { rm -rf "$HOME/BroomE2E-large.noindex"; }

# shellcheck disable=SC2329 # called by name, after the case
cleanup_artifacts() { rm -rf "$HOME/BroomE2E-projects.noindex"; }

# shellcheck disable=SC2329 # called by name, after the case
cleanup_diskusage() { rm -rf "$HOME/BroomE2E-du"; }

# shellcheck disable=SC2329 # called by name, after the case
cleanup_dupes() {
	chmod 755 "$HOME/BroomE2E-dupes/locked" 2>/dev/null
	rm -rf "$HOME/BroomE2E-dupes"
	if [ -e "$WORK/dupes-made-config" ]; then
		rm -f "$HOME/Library/Application Support/broom/config.json" "$WORK/dupes-made-config"
	fi
	return 0
}

# shellcheck disable=SC2329 # called by name, after the case
cleanup_access() {
	local archives=$HOME/Library/Developer/Xcode/Archives
	chmod 755 "$HOME/Library/Caches/com.example.broom-e2e.closed" "$HOME/BroomE2E-access/closed-eacces" 2>/dev/null
	rm -rf "$HOME/Library/Caches/com.example.broom-e2e.closed" "$HOME/BroomE2E-access" "$HOME/.m2/repository/broom-e2e-access"
	sudo -n /bin/rm -rf "$HOME/Library/Caches/com.example.broom-e2e.sudo" \
		"$HOME/Library/Caches/com.example.broom-e2e.staff" "$HOME/Library/Caches/com.example.broom-e2e.acl" \
		"$HOME/Library/Caches/com.example.broom-e2e.dropbox" 2>/dev/null
	if [ -e "$WORK/access-made-config" ]; then
		rm -f "$HOME/Library/Application Support/broom/config.json" "$WORK/access-made-config"
	fi
	if [ -e "$WORK/access-made-archives" ]; then
		chmod 755 "$archives" 2>/dev/null
		rm -rf "$archives" "$WORK/access-made-archives"
	fi
	return 0
}

# --- run ------------------------------------------------------------------

# Every name is checked before the first case runs.
for c in $CASES; do
	declare -f "case_$(echo "$c" | tr - _)" >/dev/null || { echo "unknown case: $c" >&2; exit 2; }
done

failed=""
for c in $CASES; do
	fn=case_$(echo "$c" | tr - _)
	CASE=$c
	STEP=0
	mkdir -p "$OUT/$c"
	echo "::group::case $c"
	start=$(date +%s)
	# No set -e: every check fails the case through fail, explicitly.
	("$fn")
	rc=$?
	if declare -f "cleanup_${fn#case_}" >/dev/null; then
		("cleanup_${fn#case_}") || echo "::warning title=e2e::the cleanup after case $c failed"
	fi
	echo "::endgroup::"
	if [ $rc -eq 0 ]; then
		echo "case $c: passed in $(($(date +%s) - start))s"
	else
		echo "::error title=e2e::case $c failed (exit $rc) after $(($(date +%s) - start))s"
		failed="$failed $c"
	fi
done

if [ -n "$failed" ]; then
	echo "failed:$failed"
	exit 1
fi
echo "all passed: $CASES"
