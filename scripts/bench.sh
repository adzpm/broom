#!/bin/bash
# The benchmark next to Mole (docs/BENCHMARKS.md), on the REAL home folder of
# a GitHub-hosted macOS runner: it installs Mole and broom as a user does,
# writes a developer's home of about half a million files into ~ and
# /Applications (tools/bench), and times both tools on it, interleaved,
# cold and warm; then it records what each found, their memory, their
# start-up, and their size on disk.
#
# It changes the real home folder of whoever runs it. It refuses to start
# anywhere but on a GitHub-hosted macOS runner, and only with
# BROOM_BENCH=on-a-disposable-runner set as well (the guard of
# scripts/e2e.sh). Never run it on a Mac someone uses.
#
# Usage: BROOM_BENCH=on-a-disposable-runner scripts/bench.sh <bench tool> <e2etty> [<broom of main>]
#
# With BENCH_MOLE_SCRIPT=<version>, that release of Mole is also installed
# with its own install script and measured again (see the end); with
# BENCH_SCRIPT_ONLY=1 as well, only that is measured.
#
# <bench tool> and <e2etty> are the test binaries of tools/bench and
# tools/e2etty (go test -c). With a broom built from main, that build is
# timed as well, labelled broom-main. The numbers of rounds come from
# BENCH_ROUNDS_WARM, BENCH_ROUNDS_COLD (see below). Results go to
# $BENCH_OUT, by default $RUNNER_TEMP/broom-bench.
#
# Every path it writes or removes is one of its own: the files of the
# manifest (each created new, never over a file that is there), its work folder in
# $RUNNER_TEMP, broom's configuration file (absent on a fresh runner), one
# file of the freshness check, and Mole's own cache folder ~/.cache/mole,
# emptied before a cold run so that the run is Mole's first look.
#
# Written for the bash 3.2 that macOS ships.

if [ "${BASH_SOURCE[0]}" != "$0" ]; then
	echo "bench.sh: run it, do not source it" >&2
	return 2
fi

# --- the guard: the same as scripts/e2e.sh's --------------------------------

refuse() {
	echo "bench.sh: refusing to run: $*" >&2
	echo "bench.sh: this script changes the real home folder; it runs only on a GitHub-hosted macOS runner" >&2
	exit 2
}

[ "${BROOM_BENCH:-}" = on-a-disposable-runner ] || refuse "BROOM_BENCH is not set to on-a-disposable-runner"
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

[ $# -ge 2 ] && [ $# -le 3 ] || {
	echo "usage: BROOM_BENCH=on-a-disposable-runner $0 <bench tool> <e2etty> [<broom of main>]" >&2
	exit 2
}

BENCH=$1
E2ETTY=$2
BROOM_MAIN=${3:-}
for f in "$BENCH" "$E2ETTY" ${BROOM_MAIN:+"$BROOM_MAIN"}; do
	[ -x "$f" ] || { echo "not an executable: $f" >&2; exit 2; }
done

OUT=${BENCH_OUT:-$RUNNER_TEMP/broom-bench}
WORK=$RUNNER_TEMP/broom-bench-work
mkdir -p "$OUT" "$WORK"

# Rounds: each round times every command of a pair once, in turn, the
# order reversed every other round. Warm rounds follow one untimed run of
# each command; a cold round starts each command on an emptied file
# cache (sudo purge) and, for Mole, without its own cache.
ROUNDS_WARM=${BENCH_ROUNDS_WARM:-20}
ROUNDS_COLD=${BENCH_ROUNDS_COLD:-10}
# Mole's junk dry run takes four to six minutes a run on this data, and
# differs from broom's by a factor of about twenty with a spread of a few
# percent: fewer rounds settle it.
ROUNDS_JUNK_WARM=${BENCH_ROUNDS_JUNK_WARM:-10}
ROUNDS_JUNK_COLD=${BENCH_ROUNDS_JUNK_COLD:-5}
ROUNDS_SUDO=${BENCH_ROUNDS_SUDO:-4}
REPS_MEMORY=${BENCH_REPS_MEMORY:-2}
ROUNDS_SCRIPT=${BENCH_ROUNDS_SCRIPT:-10}
ROUNDS_SCRIPT_JUNK=${BENCH_ROUNDS_SCRIPT_JUNK:-5}
# BENCH_QUICK: two rounds of everything, to check the script; not results.
if [ -n "${BENCH_QUICK:-}" ]; then
	ROUNDS_WARM=2 ROUNDS_COLD=2 ROUNDS_JUNK_WARM=2 ROUNDS_JUNK_COLD=1 ROUNDS_SUDO=1
	REPS_MEMORY=1 REPS_STARTUP=3 ROUNDS_SCRIPT=2 ROUNDS_SCRIPT_JUNK=1
fi
REPS_STARTUP=${BENCH_REPS_STARTUP:-15}
# The releases measured: what the tap and Homebrew must give; "any" takes
# whatever they give (each runner records it in env.txt).
BROOM_VERSION=${BENCH_BROOM_VERSION:-0.2.0}
# The release of Mole Homebrew must give; "any" takes whatever it gives.
MOLE_EXPECTED=${BENCH_MOLE_VERSION:-1.77.0}

export HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_INSTALL_CLEANUP=1 HOMEBREW_NO_ENV_HINTS=1 HOMEBREW_NO_ANALYTICS=1
export BROOM_LANG=en

say() { printf '\n[bench %s] %s\n' "$(date -u +%H:%M:%S)" "$*"; }
fail() {
	printf '\n::error title=bench::%s\n' "$*" >&2
	exit 1
}

# BENCH_PAIRS: only these pairs (of junk, artifacts, diskusage), for a
# shorter run; what each finds and the start-up are measured only when
# every pair is. A name of no pair fails the run before anything is done.
PAIRS=${BENCH_PAIRS:-junk artifacts diskusage}
for p in $PAIRS; do
	case $p in
	junk | artifacts | diskusage) ;;
	*) fail "BENCH_PAIRS names no pair \"$p\": junk, artifacts or diskusage" ;;
	esac
done
want() { case " $PAIRS " in *" $1 "*) return 0 ;; *) return 1 ;; esac; }
ALL=""
[ -n "${BENCH_PAIRS:-}" ] || ALL=1

# now: seconds since the epoch, to the microsecond.
now() { perl -MTime::HiRes=time -e 'printf "%.6f\n", time'; }

# --- install, as a user does --------------------------------------------------

say "installing Mole and hyperfine from Homebrew, broom from its tap"
# A user's brew install updates Homebrew first; the runner's image holds
# Homebrew's formulae as of the day it was built, so without this two
# runners of one run can install two releases of Mole.
t0=$(now)
brew update >"$WORK/brew-update.txt" 2>&1 || { cat "$WORK/brew-update.txt"; fail "brew update"; }
echo "brew_update_seconds=$(echo "$(now) - $t0" | bc)" >>"$WORK/install-times.txt"
t0=$(now)
brew install mole hyperfine >"$WORK/brew-install.txt" 2>&1 || { cat "$WORK/brew-install.txt"; fail "brew install mole hyperfine"; }
t1=$(now)
brew install --cask adzpm/tap/broom >"$WORK/brew-cask.txt" 2>&1 || { cat "$WORK/brew-cask.txt"; fail "brew install --cask adzpm/tap/broom"; }
t2=$(now)

MO=$(command -v mo) || fail "no mo after brew install mole"
BROOM=$(command -v broom) || fail "no broom after brew install --cask adzpm/tap/broom"
HYPERFINE=$(command -v hyperfine) || fail "no hyperfine"
BROOM_GOT=$("$BROOM" --version | awk '{print $3}')
[ "$BROOM_VERSION" = any ] || [ "$BROOM_GOT" = "$BROOM_VERSION" ] ||
	fail "the tap installed broom $BROOM_GOT, not $BROOM_VERSION: set the workflow input broom_version to what is measured"

MOLE_VERSION=$("$MO" --version | awk '/^Mole version/ {print $3}')
[ "$MOLE_EXPECTED" = any ] || [ "$MOLE_VERSION" = "$MOLE_EXPECTED" ] ||
	fail "Homebrew installed Mole $MOLE_VERSION, not $MOLE_EXPECTED: set the workflow input mole_version to what is measured"

{
	echo "runner_name=${RUNNER_NAME:-}"
	echo "image=${ImageOS:-} ${ImageVersion:-}"
	echo "macos=$(sw_vers -productVersion) ($(sw_vers -buildVersion))"
	echo "arch=$(uname -m)"
	echo "cpu=$(sysctl -n machdep.cpu.brand_string), $(sysctl -n hw.ncpu) cores"
	echo "memory_bytes=$(sysctl -n hw.memsize)"
	echo "broom=$("$BROOM" --version) at $BROOM"
	echo "broom_main=${BROOM_MAIN:+$("$BROOM_MAIN" --version) built from ${GITHUB_SHA:-}}"
	echo "mole=$MOLE_VERSION at $MO ($(brew info --json=v2 mole | /usr/bin/python3 -c 'import json,sys; f=json.load(sys.stdin)["formulae"][0]; print("formula", f["versions"]["stable"], "bottle" if f["installed"][0]["poured_from_bottle"] else "built")'))"
	echo "hyperfine=$("$HYPERFINE" --version)"
	echo "brew=$(brew --version | head -1)"
	echo "install_seconds_mole_and_hyperfine=$(echo "$t1 - $t0" | bc)"
	echo "install_seconds_broom=$(echo "$t2 - $t1" | bc)"
	cat "$WORK/install-times.txt"
	echo "df=$(df -k "$HOME" | tail -1)"
	# What decides some of Mole's code paths on this machine: with gtimeout
	# (coreutils) its run_with_timeout uses it, without it a Perl helper; and
	# Spotlight, which indexes the new data while the runs go on.
	echo "gtimeout=$(command -v gtimeout || echo none)"
	echo "spotlight=$(mdutil -s / 2>&1 | tr '\n' ' ' | sed 's/  */ /g') $(mdutil -s /System/Volumes/Data 2>&1 | tr '\n' ' ' | sed 's/  */ /g')"
	echo "started=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
} >"$OUT/env.txt"
cat "$OUT/env.txt"

# Size on disk: what each install put down, and what it downloaded.
{
	printf 'tool\tinstalled_kb\tfiles\tdownload_kb\n'
	cellar=$(brew --cellar mole)/$(brew list --versions mole | awk '{print $2}')
	printf 'mole\t%s\t%s\t%s\n' "$(du -sk "$cellar" | cut -f1)" "$(find "$cellar" -type f | wc -l | tr -d ' ')" \
		"$(du -sk "$(brew --cache mole)" 2>/dev/null | cut -f1)"
	cask=$(brew --prefix)/Caskroom/broom/$BROOM_GOT
	printf 'broom\t%s\t%s\t%s\n' "$(du -sk "$cask" | cut -f1)" "$(find "$cask" -type f | wc -l | tr -d ' ')" \
		"$(du -sk "$(brew --cache --cask adzpm/tap/broom)" 2>/dev/null | cut -f1)"
} >"$OUT/sizes.tsv"
brew deps --tree mole >"$OUT/mole-deps.txt" 2>&1
cat "$OUT/sizes.tsv"

# --- the data -------------------------------------------------------------------

say "writing the home of the benchmark"
t0=$(now)
"$BENCH" home --home "$HOME" --apps /Applications --manifest "$OUT/manifest.json" || fail "the data could not be written"
echo "data_seconds=$(echo "$(now) - $t0" | bc)" >>"$OUT/env.txt"
echo "df_with_data=$(df -k "$HOME" | tail -1)" >>"$OUT/env.txt"

# Both tools search ~/Projects, the same tree. Mole reads its folders from
# ~/.config/mole/purge_paths (`mo purge --paths` edits it); without that
# file its first run discovers them in the home folder and saves them. It is
# written here with ~/Projects alone, its best case, and kept in the
# results. broom is told the same folder in its configuration file, which
# this script moves aside only for the runs of broom at its defaults (the
# whole home folder). Neither file is there on a runner.
CFG="$HOME/Library/Application Support/broom/config.json"
[ ! -e "$CFG" ] || fail "broom has a configuration already: $CFG"
mkdir -p "$(dirname "$CFG")"
printf '{\n  "artifacts": {"folders": ["~/Projects"]}\n}\n' >"$CFG"
PURGE_PATHS="$HOME/.config/mole/purge_paths"
[ ! -e "$PURGE_PATHS" ] || fail "Mole has project folders configured already: $PURGE_PATHS"
mkdir -p "$(dirname "$PURGE_PATHS")"
printf '%s\n' "$HOME/Projects" >"$PURGE_PATHS"
cp "$PURGE_PATHS" "$OUT/mole-purge_paths.txt"

# Mole without administrator rights, as on a Mac whose user has not typed a
# password: the runner's sudo needs none, so a sudo that refuses stands
# before it on the PATH. Mole asks sudo by name (sudo -n -v).
NOSUDO=$WORK/nosudo
mkdir -p "$NOSUDO"
printf '#!/bin/sh\nexit 1\n' >"$NOSUDO/sudo"
chmod +x "$NOSUDO/sudo"
MO_USER="/usr/bin/env PATH=$NOSUDO:$PATH $MO"
mo_user() { /usr/bin/env PATH="$NOSUDO:$PATH" "$MO" "$@"; }

# Mole's dry run lists in clean-list.txt what it removes itself. What it
# cleans through a tool's own command (go clean -modcache, npm cache clean,
# pip3 cache purge, uv cache prune, corepack cache clean, pnpm store prune)
# appears only as a row "<name> · would clean" in its output. Each such row
# is counted as found at the root Mole hands the tool, resolved the way
# Mole resolves it (lib/clean/dev.sh); a row with no known root is written
# to mole-would-clean-unmapped.txt.
tool_roots() {
	printf 'Go module cache\t%s\n' "$(go env GOMODCACHE 2>/dev/null)"
	printf 'Go build cache\t%s\n' "$(go env GOCACHE 2>/dev/null)"
	printf 'npm cache\t%s\n' "$(npm config get cache 2>/dev/null)/_cacache"
	printf 'pip cache\t%s\n' "$(pip3 cache dir 2>/dev/null)"
	printf 'uv cache\t%s\n' "$(uv cache dir 2>/dev/null)"
	printf 'Corepack cache\t%s\n' "${COREPACK_HOME:-$HOME/.cache/node/corepack}"
	printf 'pnpm cache\t%s\n' "$(pnpm store path 2>/dev/null)"
}
# mole_found <dry-run output> <clean-list.txt> <out>: the list and the rows.
mole_found() {
	local dir
	dir=$(dirname "$3")
	tool_roots >"$dir/mole-tool-roots.tsv"
	cp "$2" "$3"
	: >"$dir/mole-would-clean-unmapped.txt"
	sed 's/\x1b\[[0-9;]*m//g' "$1" | sed -n 's/^ *[^ ]* \(.*\) · would clean.*$/\1/p' | sort -u |
		while IFS= read -r row; do
			root=$(awk -F '\t' -v r="$row" '$1 == r {print $2}' "$dir/mole-tool-roots.tsv")
			if [ -n "$root" ] && [ "${root#/}" != "$root" ]; then
				printf '%s  # would clean (%s)\n' "$root" "$row" >>"$3"
			else
				echo "$row" >>"$dir/mole-would-clean-unmapped.txt"
			fi
		done
}

# --- the commands -----------------------------------------------------------
#
# cmd <pair> <tool>: the command line hyperfine runs (no shell: -N).

cmd() {
	case "$1/$2" in
	junk/broom) echo "$BROOM scan --json" ;;
	junk/broom-main) echo "$BROOM_MAIN scan --json" ;;
	junk/mole) echo "$MO_USER clean --dry-run" ;;
	junk/mole-sudo) echo "$MO clean --dry-run" ;;
	artifacts/broom) echo "$BROOM scan --module artifacts --json" ;;
	artifacts/broom-main) echo "$BROOM_MAIN scan --module artifacts --json" ;;
	artifacts/broom-home) echo "$BROOM scan --module artifacts --json" ;;
	artifacts/mole) echo "$MO_USER purge --dry-run" ;;
	diskusage/broom) echo "$BROOM scan --module diskusage --json --path $HOME" ;;
	diskusage/broom-main) echo "$BROOM_MAIN scan --module diskusage --json --path $HOME" ;;
	diskusage/mole) echo "$MO_USER analyze --json $HOME" ;;
	*) fail "no command for $1/$2" ;;
	esac
}

# prepare <mode> <tool>: what a run starts from.
#   cold: the file cache emptied, and for Mole its own cache too
#   walk: (disk usage) Mole's cache emptied, the file cache left warm
#   warm: nothing changed since the previous run
prepare() {
	case "$2" in
	mole*) case "${1%%-*}" in cold | walk) rm -rf "$HOME/.cache/mole" ;; esac ;;
	esac
	case "$2" in
	broom-home) mv "$CFG" "$CFG.aside" ;;
	esac
	if [ "${1%%-*}" = cold ]; then
		sync
		sudo purge || fail "sudo purge"
	fi
}

restore() {
	if [ -e "$CFG.aside" ]; then mv "$CFG.aside" "$CFG"; fi
}

# timed <pair> <mode> <round> <tool>: one run under hyperfine, its timing
# and its output kept.
timed() {
	local pair=$1 mode=$2 round=$3 tool=$4 dir name
	dir=$OUT/timings/$pair/$mode
	name=$(printf '%02d' "$round")-$tool
	mkdir -p "$dir" "$OUT/outputs/$pair/$mode"
	prepare "$mode" "$tool"
	# shellcheck disable=SC2046 # the command is words, as hyperfine -N takes it
	"$HYPERFINE" -N -i --runs 1 --style none --export-json "$dir/$name.json" \
		--output "$OUT/outputs/$pair/$mode/$name.txt" --command-name "$tool" "$(cmd "$pair" "$tool")" \
		>"$WORK/hyperfine.txt" 2>&1 || { restore; cat "$WORK/hyperfine.txt"; fail "hyperfine failed on $pair $tool"; }
	restore
	printf '  %s %s round %s %-10s %s\n' "$pair" "$mode" "$round" "$tool" \
		"$(/usr/bin/python3 -c 'import json,sys; m=json.load(open(sys.argv[1]))["results"][0]["measurements"][0]; print("%.3f s, exit %s" % (m["time_wall_clock"]["value"], m["exit_code"]))' "$dir/$name.json")"
}

# rounds <pair> <mode> <n> <tool...>: n rounds, the order of the tools
# reversed in every second one; warm rounds after one untimed run of each.
rounds() {
	local pair=$1 mode=$2 n=$3 r t list
	shift 3
	say "$pair, $mode: $n rounds of $*"
	if [ "${mode%%-*}" != cold ]; then
		for t in "$@"; do
			prepare "$mode" "$t"
			# shellcheck disable=SC2046,SC2091 # the command line, as words
			$(cmd "$pair" "$t") >/dev/null 2>&1
			restore
		done
	fi
	r=1
	while [ "$r" -le "$n" ]; do
		if [ $((r % 2)) -eq 1 ]; then list="$*"; else list=$(printf '%s\n' "$@" | tail -r | tr '\n' ' '); fi
		for t in $list; do timed "$pair" "$mode" "$r" "$t"; done
		r=$((r + 1))
	done
}

MAIN=""
[ -z "$BROOM_MAIN" ] || MAIN=broom-main


# keep <file> <command...>, into $F: the output, and how long it took.
keep() {
	local file=$1 t0
	shift
	t0=$(now)
	"$@" >"$F/$file" 2>"$F/$file.stderr"
	echo "$file	$?	$(echo "$(now) - $t0" | bc)" >>"$F/runs.tsv"
}

# The applications of the data, by name, for mo uninstall.
/usr/bin/python3 -c 'import json,sys; [print(a["path"]) for a in json.load(open(sys.argv[1]))["items"] if a["group"]=="app"]' \
	"$OUT/manifest.json" | sed 's#.*/##; s#\.app$##' >"$WORK/apps.txt"

# The freshness check: a file appears two folders deep in ~/Documents.
deep=$(find "$HOME/Documents/Work" -mindepth 2 -maxdepth 2 -type d | sort | head -1)
[ -n "$deep" ] || fail "no folder two levels deep in ~/Documents/Work"
FRESH="$deep/bench-freshness.bin"
docs_size() { # docs_size <broom|mole> <json>: what it says ~/Documents holds
	/usr/bin/python3 -c '
import json, sys
tool, path, home = sys.argv[1], sys.argv[2], sys.argv[3]
d = json.load(open(path))
entries = d["tree"]["children"] if tool == "broom" else d["entries"]
for e in entries:
    if e["path"] == home + "/Documents":
        print(e["size"]); break
else:
    print("missing")' "$1" "$2" "$HOME"
}

# BENCH_SCRIPT_ONLY: only the check of Mole from its install script (below),
# on a runner of its own.
if [ -z "${BENCH_SCRIPT_ONLY:-}" ]; then

# --- what each finds -------------------------------------------------------

if [ -n "$ALL" ]; then
say "what each finds, one run each"
F=$OUT/findings
mkdir -p "$F"
printf 'output\texit\tseconds\n' >"$F/runs.tsv"
keep broom-junk.json "$BROOM" scan --json
keep broom-junk.txt "$BROOM" scan
keep mole-clean.txt mo_user clean --dry-run
cp "$HOME/.config/mole/clean-list.txt" "$F/mole-clean-list.txt"
mole_found "$F/mole-clean.txt" "$F/mole-clean-list.txt" "$F/mole-found.txt"
# Where Mole's time goes: its --debug prints the time of each step (PERF lines).
keep mole-clean-debug.txt mo_user clean --dry-run --debug
keep mole-clean-sudo.txt "$MO" clean --dry-run
cp "$HOME/.config/mole/clean-list.txt" "$F/mole-clean-list-sudo.txt"
mole_found "$F/mole-clean-sudo.txt" "$F/mole-clean-list-sudo.txt" "$F/mole-found-sudo.txt"
keep broom-artifacts.json "$BROOM" scan --module artifacts --json
keep broom-artifacts.txt "$BROOM" scan --module artifacts
mv "$CFG" "$CFG.aside"
keep broom-artifacts-home.json "$BROOM" scan --module artifacts --json
restore
keep mole-purge.txt mo_user purge --dry-run
keep mole-purge-debug.txt mo_user purge --dry-run --debug
keep broom-uninstall.json "$BROOM" scan --module uninstall --json
keep broom-uninstall.txt "$BROOM" scan --module uninstall
keep mole-uninstall-list.json mo_user uninstall --list
i=0
: >"$F/mole-uninstall-all.txt"
while IFS= read -r app; do
	i=$((i + 1))
	keep "mole-uninstall-$i.txt" mo_user uninstall --dry-run "$app"
	cat "$F/mole-uninstall-$i.txt" >>"$F/mole-uninstall-all.txt"
done <"$WORK/apps.txt"
keep broom-large.json "$BROOM" scan --module large --json
keep mole-installer.txt mo_user installer --dry-run
keep broom-dupes.json "$BROOM" scan --module dupes --json
rm -rf "$HOME/.cache/mole"
keep mole-analyze.json mo_user analyze --json "$HOME"
keep broom-diskusage.json "$BROOM" scan --module diskusage --json --path "$HOME"

say "measuring what each found against the manifest"
"$BENCH" cover --manifest "$OUT/manifest.json" --out "$OUT/coverage.json" \
	"broom=broom-json:$F/broom-junk.json" \
	"broom (selected for you)=broom-selected:$F/broom-junk.json" \
	"Mole=mole-list:$F/mole-found.txt" \
	"Mole with sudo=mole-list:$F/mole-found-sudo.txt" \
	"broom artifacts=broom-json:$F/broom-artifacts.json" \
	"broom artifacts, whole home=broom-json:$F/broom-artifacts-home.json" \
	"Mole purge=mole-dry:$F/mole-purge.txt" \
	"broom uninstall=broom-json:$F/broom-uninstall.json" \
	"Mole uninstall=mole-paths:$F/mole-uninstall-all.txt" \
	"broom large=broom-json:$F/broom-large.json" \
	"Mole analyze large files=mole-analyze:$F/mole-analyze.json" \
	"Mole installer=mole-installer:$F/mole-installer.txt" \
	"broom duplicates=broom-json:$F/broom-dupes.json" ||
	echo "::warning title=bench::the coverage could not be measured"
fi

# --- the timings --------------------------------------------------------------

if want artifacts; then
	rounds artifacts cold "$ROUNDS_COLD" broom mole
	rounds artifacts warm "$ROUNDS_WARM" broom mole broom-home $MAIN
fi
if want diskusage; then
	rounds diskusage cold "$ROUNDS_COLD" broom mole $MAIN
	rounds diskusage walk "$ROUNDS_WARM" broom mole $MAIN
	rounds diskusage warm "$ROUNDS_WARM" broom mole $MAIN
fi

# Freshness: after the warm rounds, a file of 1 GB appears three folders deep
# in ~/Documents; what each says ~/Documents holds now, with Mole's cache as
# the warm rounds left it.
if want diskusage; then
say "freshness: a file added deep in ~/Documents"
{
	printf 'step\tbroom_documents_bytes\tmole_documents_bytes\n'
	"$BROOM" scan --module diskusage --json --path "$HOME" >"$WORK/b.json"
	mo_user analyze --json "$HOME" >"$WORK/m.json"
	printf 'before\t%s\t%s\n' "$(docs_size broom "$WORK/b.json")" "$(docs_size mole "$WORK/m.json")"
	dd if=/dev/urandom of="$FRESH" bs=1048576 count=1024 2>/dev/null
	"$BROOM" scan --module diskusage --json --path "$HOME" >"$WORK/b.json"
	mo_user analyze --json "$HOME" >"$WORK/m.json"
	printf 'after adding 1 GiB\t%s\t%s\n' "$(docs_size broom "$WORK/b.json")" "$(docs_size mole "$WORK/m.json")"
	rm -f "$FRESH"
} >"$OUT/freshness.tsv"
echo "the file: $FRESH" >>"$OUT/freshness.tsv"
cat "$OUT/freshness.tsv"
fi

if want junk; then
	rounds junk cold "$ROUNDS_JUNK_COLD" broom mole
	rounds junk warm "$ROUNDS_JUNK_WARM" broom mole $MAIN
	rounds junk sudo "$ROUNDS_SUDO" broom mole-sudo
fi

# --- memory -------------------------------------------------------------------
#
# The peak of the sum of resident memory of every process of the command
# (its process group, sampled every 50 ms: Mole runs as many processes), and
# the peak of the largest single process (/usr/bin/time -l).

say "memory"
peak() { # peak <file> <command...>: prints wall seconds, largest process MB, group peak MB
	local file=$1 pid t0 max=0 sum
	shift
	set -m
	t0=$(now)
	/usr/bin/time -l "$@" >/dev/null 2>"$file" &
	pid=$!
	set +m
	while kill -0 "$pid" 2>/dev/null; do
		sum=$(ps -A -o pgid=,rss= | awk -v g="$pid" '$1 == g {s += $2} END {print s + 0}')
		[ "$sum" -gt "$max" ] && max=$sum
		sleep 0.05
	done
	wait "$pid"
	printf '%s\t%s\t%s\n' "$(echo "$(now) - $t0" | bc)" \
		"$(awk '/maximum resident set size/ {printf "%.1f", $1 / 1048576}' "$file")" "$(echo "scale=1; $max / 1024" | bc)"
}
{
	printf 'pair\ttool\twall_s\tlargest_process_mb\tall_processes_mb\n'
	rep=1
	while [ "$rep" -le "$REPS_MEMORY" ]; do
		for pt in junk/broom junk/mole artifacts/broom artifacts/mole diskusage/broom diskusage/mole \
			${MAIN:+diskusage/broom-main}; do
			pair=${pt%/*}
			tool=${pt#*/}
			want "$pair" || continue
			prepare walk "$tool"
			# shellcheck disable=SC2046
			printf '%s\t%s\t%s\n' "$pair" "$tool" "$(peak "$WORK/time.txt" $(cmd "$pair" "$tool"))"
			restore
		done
		rep=$((rep + 1))
	done
} >"$OUT/memory.tsv"
cat "$OUT/memory.tsv"

# --- start-up -------------------------------------------------------------------
#
# From starting the program in a terminal (tools/e2etty, 100x40) to its
# first full screen: broom's home screen down to its last row, Mole's menu
# down to its last entry. Polled; the resolution is the time a poll takes.

if [ -n "$ALL" ]; then
say "start-up"
SOCK=$WORK/tty.sock
first_screen() { # first_screen <marker> <command...>
	local marker=$1 t0 t1 pid
	shift
	rm -f "$SOCK"
	t0=$(now)
	"$E2ETTY" serve "$SOCK" 100 40 "$@" >"$WORK/e2etty.log" 2>&1 &
	pid=$!
	while :; do
		if grep -qF "$marker" <<<"$("$E2ETTY" screen "$SOCK" 2>/dev/null)"; then
			t1=$(now)
			break
		fi
		if [ "$(echo "$(now) - $t0 > 60" | bc)" = 1 ]; then
			t1=""
			break
		fi
		sleep 0.02 # leave the cores to the program starting
	done
	"$E2ETTY" screen "$SOCK" >"$WORK/last-screen.txt" 2>/dev/null
	"$E2ETTY" stop "$SOCK" >/dev/null 2>&1
	kill "$pid" 2>/dev/null
	wait "$pid" 2>/dev/null
	if [ -n "$t1" ]; then echo "$t1 - $t0" | bc; else echo "timeout"; fi
}
{
	printf 'tool\trep\tseconds\n'
	rep=1
	while [ "$rep" -le "$REPS_STARTUP" ]; do
		if [ $((rep % 2)) -eq 1 ]; then order="broom mole"; else order="mole broom"; fi
		for tool in $order; do
			case $tool in
			broom) s=$(first_screen "09  Undo" /usr/bin/env BROOM_LANG=en "$BROOM") ;;
			mole) s=$(first_screen "Status       Monitor system health" /usr/bin/env PATH="$NOSUDO:$PATH" "$MO") ;;
			esac
			cp "$WORK/last-screen.txt" "$OUT/first-screen-$tool.txt"
			printf '%s\t%s\t%s\n' "$tool" "$rep" "$s"
		done
		rep=$((rep + 1))
	done
} >"$OUT/startup.tsv"
cat "$OUT/startup.tsv"
fi

fi # BENCH_SCRIPT_ONLY

# --- Mole from its install script ---------------------------------------------
#
# Homebrew can lag behind Mole's releases. With BENCH_MOLE_SCRIPT=<version>,
# that release is installed with its own install script (from its tag) into
# this script's work folder, beside Homebrew's, and the commands its changes
# touch are measured again, labelled with the version: what it finds, and
# warm rounds against broom's release.
if [ -n "${BENCH_MOLE_SCRIPT:-}" ]; then
	V=$BENCH_MOLE_SCRIPT
	say "Mole $V from its install script"
	M2=$WORK/mole-$V
	mkdir -p "$M2/bin" "$M2/config"
	curl -fsSL "https://raw.githubusercontent.com/tw93/Mole/V$V/install.sh" -o "$WORK/mole-install-$V.sh" ||
		fail "cannot download Mole's install script of V$V"
	# Without Homebrew on the PATH the script installs beside Homebrew's Mole
	# instead of pointing at it.
	env PATH=/usr/bin:/bin:/usr/sbin:/sbin bash "$WORK/mole-install-$V.sh" --prefix "$M2/bin" --config "$M2/config" "$V" \
		>"$WORK/mole-install-$V.txt" 2>&1 || { cat "$WORK/mole-install-$V.txt"; fail "Mole's install script of V$V"; }
	MO=$M2/bin/mo
	[ -x "$MO" ] || MO=$M2/bin/mole
	[ -x "$MO" ] || fail "no mo after Mole's install script ($(ls "$M2/bin"))"
	echo "mole_script=$("$MO" --version | awk '/^Mole version/ {print $3}') at $MO (install script of V$V)" | tee -a "$OUT/env.txt"
	MO_USER="/usr/bin/env PATH=$NOSUDO:$PATH $MO"
	L=v$V
	F=$OUT/findings-$L
	mkdir -p "$F"
	printf 'output\texit\tseconds\n' >"$F/runs.tsv"
	keep mole-clean.txt mo_user clean --dry-run
	cp "$HOME/.config/mole/clean-list.txt" "$F/mole-clean-list.txt"
	mole_found "$F/mole-clean.txt" "$F/mole-clean-list.txt" "$F/mole-found.txt"
	keep mole-clean-debug.txt mo_user clean --dry-run --debug
	keep mole-purge.txt mo_user purge --dry-run
	i=0
	: >"$F/mole-uninstall-all.txt"
	while IFS= read -r app; do
		i=$((i + 1))
		keep "mole-uninstall-$i.txt" mo_user uninstall --dry-run "$app"
		cat "$F/mole-uninstall-$i.txt" >>"$F/mole-uninstall-all.txt"
	done <"$WORK/apps.txt"
	keep mole-installer.txt mo_user installer --dry-run
	rm -rf "$HOME/.cache/mole"
	keep mole-analyze.json mo_user analyze --json "$HOME"
	"$BENCH" cover --manifest "$OUT/manifest.json" --out "$OUT/coverage-$L.json" \
		"Mole $L=mole-list:$F/mole-found.txt" \
		"Mole $L purge=mole-dry:$F/mole-purge.txt" \
		"Mole $L uninstall=mole-paths:$F/mole-uninstall-all.txt" \
		"Mole $L analyze large files=mole-analyze:$F/mole-analyze.json" \
		"Mole $L installer=mole-installer:$F/mole-installer.txt" ||
		echo "::warning title=bench::the coverage of Mole $L could not be measured"

	rounds artifacts "warm-$L" "$ROUNDS_SCRIPT" broom mole
	rounds diskusage "walk-$L" "$ROUNDS_SCRIPT" broom mole
	rounds diskusage "warm-$L" "$ROUNDS_SCRIPT" broom mole

	say "freshness, Mole $L"
	{
		printf 'step\tbroom_documents_bytes\tmole_documents_bytes\n'
		"$BROOM" scan --module diskusage --json --path "$HOME" >"$WORK/b.json"
		mo_user analyze --json "$HOME" >"$WORK/m.json"
		printf 'before\t%s\t%s\n' "$(docs_size broom "$WORK/b.json")" "$(docs_size mole "$WORK/m.json")"
		dd if=/dev/urandom of="$FRESH" bs=1048576 count=1024 2>/dev/null
		"$BROOM" scan --module diskusage --json --path "$HOME" >"$WORK/b.json"
		mo_user analyze --json "$HOME" >"$WORK/m.json"
		printf 'after adding 1 GiB\t%s\t%s\n' "$(docs_size broom "$WORK/b.json")" "$(docs_size mole "$WORK/m.json")"
		rm -f "$FRESH"
	} >"$OUT/freshness-$L.tsv"
	cat "$OUT/freshness-$L.tsv"

	rounds junk "warm-$L" "$ROUNDS_SCRIPT_JUNK" broom mole
fi

# Did Mole say a step timed out or a size is unknown, in any timed run?
find "$OUT/outputs" -name '*-mole*.txt' -print0 | xargs -0 grep -lE "timed out|timeout|size unknown|unmeasured|incomplete|partial" \
	>"$OUT/mole-incomplete-runs.txt" 2>/dev/null || true
echo "runs whose output mentions a timeout or an incomplete result: $(wc -l <"$OUT/mole-incomplete-runs.txt" | tr -d ' ')"

cp "$PURGE_PATHS" "$OUT/mole-purge_paths-after.txt" 2>/dev/null || echo "Mole's purge_paths is gone" >"$OUT/mole-purge_paths-after.txt"
echo "finished=$(date -u +%Y-%m-%dT%H:%M:%SZ)" >>"$OUT/env.txt"
say "done: $OUT"
