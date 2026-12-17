#!/usr/bin/env bash
# Captures the text screens in docs/screens in a real terminal: broom
# runs in tmux on a fresh sandbox (scripts/sandbox.sh) for every
# screen, is driven by keys, and the terminal is saved as plain text.
# Nothing outside the sandbox is read or changed.
#
# This is the slow way (about 11 seconds a screen). Most screens are
# captured in seconds, without a terminal, by the tests of
# internal/screens, which read the list of screens from this script
# (--list):
#
#   go test ./internal/screens -update            all committed languages
#   go test ./internal/screens -update -lang ru   one language
#
# What a test cannot do stays here (TERMINAL_ONLY below): screens that
# are caught half way, by timing, and the ones that need a real disk
# image. Run those with --terminal. Everything else this script can
# still capture, to check the tests against a real terminal.
#
# Usage: scripts/screens.sh [--lang <tag>] [--ansi <dir>] [--terminal] [pattern]
#        scripts/screens.sh --list
#
#   --lang ru     in another language, into docs/screens/<tag>/ (English
#                 goes to docs/screens itself); en-XA and en-XW are the
#                 pseudo-languages that check the layout for long and for
#                 wide words (see docs/TRANSLATING.md)
#   --ansi dir    also write each screen with its colors and styles, as
#                 the terminal holds them (ANSI escape sequences), to
#                 <dir>/<name>.ans; the screen designer
#                 (tools/designer) imports these
#   --terminal    only the screens that need a terminal (TERMINAL_ONLY)
#   --list        print the screens, one a line, and capture nothing:
#                 name, columns, rows, extra environment, what is done to
#                 the sandbox first, 1 for a terminal-only screen, and
#                 the keys (see key), separated by tabs; the keys by
#                 the character 0x1f
#   pattern       only screens whose name matches
#
# Runs may go in parallel (one per language, say): every run has a
# directory of its own (mktemp) for the sandbox, the binary and a tmux
# server of its own, and removes nothing but that directory. Only the
# captures of the language asked for are written to docs/screens.
#
# Motion is off (BROOM_REDUCED_MOTION=1), so that a capture never
# catches a screen half way in. The build carries the "demo" tag, which
# lets BROOM_DEMO_PACE slow a scan down for the screens that show one
# half way. Some screens change the sandbox between keys (a folder
# without access, a disk image mounted inside the sandbox); nothing
# outside it is touched. Needs tmux, and hdiutil for the volume.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/docs/screens"

# The screens that a test cannot capture: the first four are caught half
# way, which depends on how long the work takes; the others mount a disk
# image inside the sandbox.
TERMINAL_ONLY=" 18-scanning large-02-scanning diskusage/01-measuring uninstall-30-checking
	diskusage/12-choose-location diskusage/13-volume diskusage/14-volume-confirm
	diskusage/15-volume-after diskusage/16-whole-disk diskusage/17-mount-point "

LANGUAGE="en"
ANSI=""
LIST=""
TERMINAL=""
while [ $# -gt 0 ]; do
	case "$1" in
	--lang)
		LANGUAGE="${2:?--lang needs a language}"
		shift 2
		;;
	--ansi)
		ANSI="$(mkdir -p "${2:?--ansi needs a directory}" && cd "$2" && pwd)"
		shift 2
		;;
	--list)
		LIST=1
		shift
		;;
	--terminal)
		TERMINAL=1
		shift
		;;
	--*)
		echo "screens.sh: unknown option: $1" >&2
		exit 2
		;;
	*) break ;;
	esac
done
ONLY="${1:-}"
if [ "$LANGUAGE" != "en" ]; then
	OUT="$OUT/$LANGUAGE"
fi

# A short place, so that the paths of the sandbox on screen are short.
# Everything the run makes lives in it: the sandbox, the binary, and
# the socket of the run's own tmux server.
WORK=""
BIN=""
SESSION="broom-screens-$$"
# The colors as broom draws them, not as tmux narrows them: broom asks
# tmux whether it takes 24-bit color unless it does not know it runs in
# one. Only for the colored copy; the plain text is the same either way.
# It also takes longer to start under that name: it waits for answers
# about the terminal that tmux does not give.
COLORS=""
START=1
if [ -n "$ANSI" ]; then
	COLORS="-u TMUX TERM=xterm-256color COLORTERM=truecolor"
	START=2.5
fi

# detach lets go of a disk image a screen mounted in the sandbox.
detach() {
	if [ -d "$WORK/s/Volumes/BroomTestVol" ] && mount | grep -q "$WORK/s/Volumes/BroomTestVol"; then
		hdiutil detach -force "$WORK/s/Volumes/BroomTestVol" >/dev/null 2>&1 || true
	fi
}

cleanup() {
	trap - EXIT
	# Only the tmux server of this run (its socket is in $WORK), only
	# this run's directory.
	tmux kill-server 2>/dev/null || true
	detach
	chmod -R u+rwx "$WORK" 2>/dev/null || true
	rm -rf "$WORK"
}

if [ -z "$LIST" ]; then
	WORK="$(mktemp -d /tmp/bs.XXXX)"
	case "$WORK" in /tmp/bs.????) ;; *)
		echo "screens.sh: unexpected temporary directory: $WORK" >&2
		exit 1
		;;
	esac
	BIN="$WORK/broom"
	# Not the tmux server of the user, nor of another run: tmux takes its
	# socket from TMUX_TMPDIR, and from TMUX when this runs inside tmux.
	unset TMUX
	mkdir -p "$WORK/tmux"
	export TMUX_TMPDIR="$WORK/tmux"
	trap cleanup EXIT
	trap 'exit 130' INT TERM

	go build -tags demo -o "$BIN" "$ROOT/cmd/broom"
fi

# key <token>: a tmux key name (Enter, Escape, Space, Down, BSpace...),
# "=text" typed as it is, "@" to wait for a scan, "%seconds" to wait
# that long, "^COLSxROWS" to resize the terminal, "!command" to run
# a shell command on the sandbox, which it finds in $S (its home in $H),
# or ">folder|name" to move the cursor of a list sorted by name down to
# name, as the folder (with $S and $H in it) lists it.
key() {
	case "$1" in
	\>*)
		local spec="${1#>}" dir name n i S="$WORK/s" H="$WORK/s/Users/sandbox"
		dir="${spec%%|*}"
		name="${spec#*|}"
		dir="${dir//\$H/$H}"
		dir="${dir//\$S/$S}"
		n=$(ls -A "$dir" | LC_ALL=C sort -f | grep -nx "$name" | cut -d: -f1)
		for i in $(seq 2 "$n"); do
			tmux send-keys -t "$SESSION" Down
			sleep 0.05
		done
		;;
	@) sleep 1.5 ;;
	%*) sleep "${1#%}" ;;
	^*)
		local size="${1#^}"
		tmux resize-window -t "$SESSION" -x "${size%x*}" -y "${size#*x}" && sleep 0.5
		;;
	!*) S="$WORK/s" H="$WORK/s/Users/sandbox" bash -c "${1#!}" ;;
	=*) tmux send-keys -t "$SESSION" -l "${1#=}" && sleep 0.2 ;;
	*) tmux send-keys -t "$SESSION" "$1" && sleep 0.2 ;;
	esac
}

# shot <name> <columns> <rows> <extra env> <keys...>: one screen.
shot() {
	local name="$1" cols="$2" rows="$3" extra="$4"
	shift 4

	if [ -n "$ONLY" ] && [[ "$name" != *$ONLY* ]]; then
		return
	fi

	local terminal=""
	if [[ "$TERMINAL_ONLY" == *[[:space:]]"$name"[[:space:]]* ]]; then
		terminal=1
	fi

	if [ -n "$LIST" ]; then
		local k line="$name"$'\t'"$cols"$'\t'"$rows"$'\t'"$extra"$'\t'"${BEFORE:-}"$'\t'"${terminal:-0}"$'\t'
		for k in "$@"; do
			line+="$k"$'\037'
		done
		printf '%s\n' "$line"
		return
	fi

	if [ -n "$TERMINAL" ] && [ -z "$terminal" ]; then
		return
	fi

	local sandbox="$WORK/s"
	detach
	if [ -e "$sandbox" ]; then
		chmod -R u+rwx "$sandbox" && rm -rf "$sandbox"
	fi

	sh "$ROOT/scripts/sandbox.sh" "$sandbox" >/dev/null

	# What a screen needs in the sandbox before broom starts.
	if [ -n "${BEFORE:-}" ]; then
		S="$sandbox" H="$sandbox/Users/sandbox" bash -c "$BEFORE"
	fi

	tmux kill-session -t "$SESSION" 2>/dev/null || true
	tmux new-session -d -s "$SESSION" -x "$cols" -y "$rows" \
		"env $COLORS $extra BROOM_LANG=$LANGUAGE BROOM_REDUCED_MOTION=1 BROOM_SANDBOX=$sandbox $BIN; sleep 60"
	sleep "$START"

	local k
	for k in "$@"; do
		key "$k"
	done

	# A screen that is caught on the way ends with a wait of its own.
	if [[ "${k:-}" != %* ]]; then
		sleep 0.5
	fi

	mkdir -p "$(dirname "$OUT/$name.txt")"
	# The sandbox's own path, when a screen shows it, is the same in
	# every capture; tmux writes runs of blanks as tabs.
	tmux capture-pane -p -t "$SESSION" | expand -t 8 |
		sed -e "s|/private$sandbox|/sandbox|g" -e "s|$sandbox|/sandbox|g" >"$OUT/$name.txt"
	if [ -n "$ANSI" ]; then
		mkdir -p "$(dirname "$ANSI/$name.ans")"
		tmux capture-pane -e -p -t "$SESSION" |
			sed -e "s|/private$sandbox|/sandbox|g" -e "s|$sandbox|/sandbox|g" >"$ANSI/$name.ans"
	fi
	echo "$name"
}

BIG='!python3 -c "import os,sys; d=os.path.join(sys.argv[1],\"Projects/webapp/node_modules\"); [os.makedirs(os.path.join(d,\"pkg%d\" % i,\"lib\",str(j)),exist_ok=True) for i in range(400) for j in range(200)]" "$H"'
N=""                     # 80x24
W="120 36"               # wide
J=(Enter @)              # open junk cleanup and wait for its scan

# The settings: the main view, each kind of setting, a configuration
# that could not be read in full.
G=(s)
BROKEN='mkdir -p "$H/Library/Application Support/broom" && printf "{\"exlude\": [\"~/Music\"], \"rules\": {\"trash\": \"no\"}}" >"$H/Library/Application Support/broom/config.json"'
shot settings-01-main 80 24 "$N" "${G[@]}"
shot settings-02-motion 80 24 "$N" "${G[@]}" Down Right
shot settings-03-limit 80 24 "$N" "${G[@]}" Down Down Enter
shot settings-04-limit-refused 80 24 "$N" "${G[@]}" Down Down Enter BSpace BSpace BSpace BSpace BSpace BSpace =huge Enter
shot settings-05-exclusions 80 24 "$N" "${G[@]}" Down Down Down Down Down Down Enter a =Music Enter a =Library/Caches/pip Enter
shot settings-06-stop-protecting 80 24 "$N" "${G[@]}" Down Down Down Down Down Down Enter a =Music Enter d
shot settings-07-rules 80 24 "$N" "${G[@]}" Down Down Down Down Down Down Down Enter
shot settings-08-wide $W "$N" "${G[@]}" Down
# The screens of 80x24 in a larger terminal that keeps the same frame (a
# title bar under 30 rows, one column of review under 118): the screen
# designer resizes its screens to these and compares (tools/designer).
shot settings-11-main-wider 100 28 "$N" "${G[@]}"
BEFORE="$BROKEN" shot settings-09-home-config-not-read 80 24 "$N"
BEFORE="$BROKEN" shot settings-10-config-not-read 80 24 "$N" "${G[@]}"

# Junk cleanup, the reference flow.
shot 01-home 80 24 "$N"
shot 02-review 80 24 "$N" "${J[@]}"
shot 03-details 80 24 "$N" "${J[@]}" / =sometool Enter G
shot 04-filter 80 24 "$N" "${J[@]}" / =chrome
shot 05-help 80 24 "$N" "${J[@]}" ?
shot 06-filter-then-group 80 24 "$N" "${J[@]}" / =trash Enter Down Space
shot 08-confirm 80 24 "$N" "${J[@]}" c
shot 09-confirm-scrolled 80 24 "$N" "${J[@]}" c Down Down Down Down Down Down Down Down
shot 10-summary 80 24 "$N" "${J[@]}" c y @
shot 11-after-clean 80 24 "$N" "${J[@]}" c y @ Enter @
shot 12-confirm-with-warnings 80 24 "$N" "${J[@]}" / =trash Enter Down Space c
shot 14-wide-no-color $W "NO_COLOR=1" "${J[@]}" / =old-installer Enter G
shot 16-confirm-wide $W "$N" "${J[@]}" c
shot 17-summary-wide $W "$N" "${J[@]}" c y @

shot 07-confirm-one 80 24 "$N" "${J[@]}" n / =old-installer Enter G Space c
shot 13-summary-with-problems 80 24 "$N" "${J[@]}" n / "=profile 1" Enter G Space \
	'!chmod 000 "$H/Library/Caches/Google/Chrome/Profile 1"' c y @
shot 15-resized-to-80x24 120 36 "$N" "${J[@]}" / =old-installer Enter G ^80x24
shot 18-scanning 80 24 "BROOM_DEMO_PACE=150" Enter %2

# Docker and the simulators, in a sandbox with a simulated Docker and a
# simulated Xcode: the rules, the request an entry is removed by, a
# confirmation that lists the requests and the command after a move to
# the Trash, every word of them (the build cache by the form of its
# requests and its first records), the page of everything in full, and
# the summary.
CONTAINERS='sh "$(git rev-parse --show-toplevel)/scripts/sandbox-containers.sh" "$S"'
D=(n / =myapp:1.2 Enter G Space Escape / "=iPhone 16" Enter G Space Escape
	/ =docker:build-cache Enter g Down Space Escape)
BEFORE="$CONTAINERS" shot containers-01-review 80 24 "$N" "${J[@]}" / =Docker Enter
BEFORE="$CONTAINERS" shot containers-02-build-cache 80 24 "$N" "${J[@]}" / =Docker Enter Down Down
BEFORE="$CONTAINERS" shot containers-03-simulators 80 24 "$N" "${J[@]}" / =Simulator Enter
BEFORE="$CONTAINERS" shot containers-04-confirm 80 24 "$N" "${J[@]}" "${D[@]}" c
BEFORE="$CONTAINERS" shot containers-05-summary 80 24 "$N" "${J[@]}" "${D[@]}" c y @
BEFORE="$CONTAINERS" shot containers-06-everything 80 24 "$N" "${J[@]}" "${D[@]}" c v
shot 19-home-wider 120 36 "$N"
shot 21-review-wider 100 28 "$N" "${J[@]}"
shot 22-confirm-wider 100 28 "$N" "${J[@]}" c
shot 20-nothing-to-clean 80 24 "$N" '!rm -rf "$H/Library" "$H/.Trash" "$H/.npm" "$H/.gradle" "$H/.m2" "$H/.cache"; chmod -R u+w "$H/go"; rm -rf "$H/go"' "${J[@]}"

# The uninstaller: the list of applications, and one application.
U=(Down Enter @)
shot uninstall-01-home 80 24 "$N" Down
shot uninstall-02-applications 80 24 "$N" "${U[@]}"
shot uninstall-03-sorted-by-size 80 24 "$N" "${U[@]}" s
shot uninstall-05-filter 80 24 "$N" "${U[@]}" / =example
shot uninstall-06-help 80 24 "$N" "${U[@]}" ?
shot uninstall-07-part-of-macos 80 24 "$N" "${U[@]}" / =safari Enter
shot uninstall-08-application 80 24 "$N" "${U[@]}" / "=example editor" Enter Enter @
shot uninstall-14-confirm 80 24 "$N" "${U[@]}" / "=example editor" Enter Enter @ c
shot uninstall-16-summary 80 24 "$N" "${U[@]}" / "=example editor" Enter Enter @ c y @
shot uninstall-17-back-on-the-list 80 24 "$N" "${U[@]}" / "=example editor" Enter Enter @ c y @ Escape @ Escape
shot uninstall-18-running-application 80 24 "$N" "${U[@]}" / =chrome Enter Enter @
shot uninstall-19-needs-admin-in-the-list 80 24 "$N" "${U[@]}" / =locked Enter
shot uninstall-20-needs-admin-application 80 24 "$N" "${U[@]}" / =locked Enter Enter @
shot uninstall-24-orphans 80 24 "$N" "${U[@]}" o @
shot uninstall-28-wide $W "$N" "${U[@]}" / =viewer Enter Enter @

shot uninstall-30-checking 80 24 "$N" '!python3 -c "import os,sys; d=os.path.join(sys.argv[1],\"Applications/Example Editor.app/Contents/Resources/big\"); [os.makedirs(os.path.join(d,str(i),str(j)),exist_ok=True) for i in range(300) for j in range(300)]" "$S"' \
	"${U[@]}" / "=example editor" Enter Enter %4 '!tmux send-keys -t "$SESSION" c' %0.05
shot uninstall-04-sorted-by-last-use 80 24 "$N" "${U[@]}" s s
shot uninstall-09-name-another-application-may-share 80 24 "$N" "${U[@]}" / "=example editor" Enter Enter @ \
	/ "=support/example editor" Enter G
shot uninstall-10-why-it-matched 80 24 "$N" "${U[@]}" / "=example editor" Enter Enter @ / =shipit Enter G
shot uninstall-11-shared-group-stays 80 24 "$N" "${U[@]}" / "=example editor" Enter Enter @ / =suite Enter G
shot uninstall-12-launch-agent-loaded 80 24 "$N" "${U[@]}" / "=example editor" Enter Enter @ / =editor.sync Enter G
shot uninstall-13-needs-administrator-rights 80 24 "$N" "${U[@]}" / "=example editor" Enter Enter @ / =daemon Enter G
shot uninstall-15-confirm-scrolled 80 24 "$N" "${U[@]}" / "=example editor" Enter Enter @ c Down Down Down Down Down Down
shot uninstall-21-app-store-application 80 24 "$N" "${U[@]}" / "=notes plus" Enter Down Enter @
shot uninstall-22-not-without-the-application 80 24 "$N" "${U[@]}" / "=notes plus" Enter Down Enter @ Down Space c
shot uninstall-23-name-match-goes 80 24 "$N" "${U[@]}" / =zed Enter Enter @
shot uninstall-25-orphan-reason 80 24 "$N" "${U[@]}" o @ / =painter Enter Down Down
shot uninstall-26-orphans-confirm 80 24 "$N" "${U[@]}" o @ / =painter Enter Down Space c
shot uninstall-27-orphans-summary 80 24 "$N" "${U[@]}" o @ / =painter Enter Down Space c y @
shot uninstall-31-cask-in-the-list 80 24 "$N" "${U[@]}" / =viewer Enter
shot uninstall-32-cask-record 80 24 "$N" "${U[@]}" / =viewer Enter Enter @ / =caskroom Enter G
shot uninstall-33-cask-confirm 80 24 "$N" "${U[@]}" / =viewer Enter Enter @ c
shot uninstall-34-cask-left-to-homebrew 80 24 "$N" "${U[@]}" / =zed Enter Enter @ / =caskroom Enter G
shot uninstall-35-package-receipt 80 24 "$N" "${U[@]}" / =locked Enter Enter @ / =receipts Enter G
shot uninstall-36-package-entry 80 24 "$N" "${U[@]}" / =locked Enter Enter @ / =vst3 Enter G
shot uninstall-37-vendor-uninstaller 80 24 "$N" "${U[@]}" / =locked Enter Enter @ / "=uninstall locked" Enter G
shot uninstall-38-cask-without-its-application 80 24 "$N" "${U[@]}" o @ / =caskroom Enter G

# Large and old files.
L=(Down Down Enter @)
shot large-01-home 80 24 "$N" Down Down
shot large-03-by-type 80 24 "$N" "${L[@]}"
shot large-04-details-hard-link 80 24 "$N" "${L[@]}" / "=same file" Enter G
shot large-06-by-folder-oldest 80 24 "$N" "${L[@]}" v s
shot large-07-filter 80 24 "$N" "${L[@]}" / =downloads
shot large-08-limits 80 24 "$N" "${L[@]}" t
shot large-10-help 80 24 "$N" "${L[@]}" ?
shot large-11-selected 80 24 "$N" "${L[@]}" / =draft Enter G Space
shot large-12-confirm 80 24 "$N" "${L[@]}" / =draft Enter G Space c
shot large-13-summary 80 24 "$N" "${L[@]}" / =draft Enter G Space c y @
shot large-15-wide-no-color $W "NO_COLOR=1" "${L[@]}" / =holiday Enter G

GEN='!python3 -c "import os,sys; d=os.path.join(sys.argv[1],\"projects/generated\"); [os.makedirs(os.path.join(d,str(i),str(j)),exist_ok=True) for i in range(400) for j in range(200)]" "$H"'
shot large-02-scanning 80 24 "$N" "$GEN" Down Down Enter %0.6
shot large-05-in-use 80 24 "$N" "${L[@]}" / "=screen rec" Enter G
shot large-09-limits-error 80 24 "$N" "${L[@]}" t BSpace BSpace BSpace BSpace BSpace BSpace BSpace BSpace =x Enter
shot large-14-after 80 24 "$N" "${L[@]}" v s / =draft Enter G Space c y @ Escape Enter @

# Duplicate files.
D=(Down Down Down Enter)
shot dupes-01-home 80 24 "$N" Down Down Down
shot dupes-02-folders 80 24 "$N" "${D[@]}"
shot dupes-03-add-folder 80 24 "$N" "${D[@]}" a
shot dupes-06-review 80 24 "$N" "${D[@]}" Enter @
shot dupes-07-details 80 24 "$N" "${D[@]}" Enter @ Down Down
shot dupes-09-smart-selection 80 24 "$N" "${D[@]}" Enter @ s
shot dupes-10-keep-oldest 80 24 "$N" "${D[@]}" Enter @ s Enter
shot dupes-16-help 80 24 "$N" "${D[@]}" Enter @ ?
shot dupes-17-confirm 80 24 "$N" "${D[@]}" Enter @ s Enter c
shot dupes-19-summary 80 24 "$N" "${D[@]}" Enter @ s Enter c y @
shot dupes-23-wide-no-color $W "NO_COLOR=1" "${D[@]}" Enter @ s Enter

shot dupes-04a-trash-refused 80 24 "$N" "${D[@]}" a =.Trash Enter
shot dupes-04b-repository-refused 80 24 "$N" "${D[@]}" a =Code/site/assets Enter
shot dupes-05-folder-added 80 24 "$N" "${D[@]}" a "=Library/Application Support" Enter
shot dupes-08-not-searched 80 24 "$N" '!chmod 000 "$H/Documents/scans"' "${D[@]}" Enter @ G
shot dupes-11-keep-in-folder-ask 80 24 "$N" "${D[@]}" Enter @ s Down Down Enter
shot dupes-12-keep-in-folder 80 24 "$N" "${D[@]}" Enter @ s Down Down Enter BSpace BSpace BSpace BSpace BSpace BSpace \
	=Downloads Enter
shot dupes-13-keep-this-one 80 24 "$N" "${D[@]}" Enter @ s Enter Down Down Enter
shot dupes-14-filter 80 24 "$N" "${D[@]}" Enter @ s Enter / =img_0412 Enter Down Down
shot dupes-15-filter-select-none 80 24 "$N" "${D[@]}" Enter @ s Enter / =img_0412 Enter Down Down n
shot dupes-18-confirm-small-scrolled 80 16 "$N" "${D[@]}" Enter @ s Enter c Down Down Down Down
shot dupes-20-after 80 24 "$N" "${D[@]}" Enter @ / =trip Enter Down Space c y @ Enter @
shot dupes-21-confirm-before-change 80 24 "$N" "${D[@]}" Enter @ / =trip Enter Down Space Escape / =img_0412 Enter Down Space \
	Down Down Down Space Escape c
shot dupes-22-summary-left-alone 80 24 "$N" "${D[@]}" Enter @ / =trip Enter Down Space Escape / =img_0412 Enter Down Space \
	Down Down Down Space Escape c '!echo changed >> "$H/Pictures/2023/IMG_0412.heic"' y @
shot dupes-24-wide-confirm 100 24 "$N" "${D[@]}" Enter @ s Enter c
shot dupes-25-nothing-found 80 24 "$N" "${D[@]}" d a =Downloads Enter '!rm -f "$H/Downloads/trip-2024 (1).mov" "$H/Downloads/IMG_0412.heic" "$H/Downloads/2025-return.pdf"' Enter @

# Startup items.
S=(Down Down Down Down Enter @)
shot startup-01-home 80 24 "$N" Down Down Down Down
shot startup-02-list 80 24 "$N" "${S[@]}"
shot startup-03-details-pane 80 24 "$N" "${S[@]}" / =example.updater Enter G
shot startup-04-details-full 80 24 "$N" "${S[@]}" / =example.updater Enter G Enter
shot startup-05-confirm-disable 80 24 "$N" "${S[@]}" / =example.updater Enter G d
shot startup-06-summary-disable 80 24 "$N" "${S[@]}" / =example.updater Enter G d y @
shot startup-10-broken-agent 80 24 "$N" "${S[@]}" / =oldtool.helper Enter G
shot startup-11-confirm-remove-broken 80 24 "$N" "${S[@]}" / =oldtool.helper Enter G x
shot startup-13-empty-property-list 80 24 "$N" "${S[@]}" / =updatetool Enter G
shot startup-18-label-clash 80 24 "$N" "${S[@]}" / =example.cloud Enter G
shot startup-20-named-pipe-not-read 80 24 "$N" "${S[@]}" / =zz-not Enter G
shot startup-24-login-item 80 24 "$N" "${S[@]}" / "=notes plus" Enter G
shot startup-27-launch-daemon 80 24 "$N" "${S[@]}" / =helperd Enter G
shot startup-31-help 80 24 "$N" "${S[@]}" ?
shot startup-32-wide-no-color $W "NO_COLOR=1" "${S[@]}" / =example.cloud Enter G

shot startup-07-disabled-stay-listed 80 24 "$N" "${S[@]}" / =example.updater Enter G d y @ Enter / =example.updater Enter G
shot startup-08-confirm-enable 80 24 "$N" "${S[@]}" / =example.updater Enter G d y @ Enter / =example.updater Enter G e
shot startup-09-summary-enable 80 24 "$N" "${S[@]}" / =example.updater Enter G d y @ Enter / =example.updater Enter G e y @
shot startup-12-summary-remove-broken 80 24 "$N" "${S[@]}" / =oldtool.helper Enter G x y @
shot startup-14-empty-cannot-be-disabled 80 24 "$N" "${S[@]}" / =updatetool Enter G d
shot startup-15-confirm-remove-empty 80 24 "$N" "${S[@]}" / =updatetool Enter G x
shot startup-16-summary-remove-empty 80 24 "$N" "${S[@]}" / =updatetool Enter G x y @
shot startup-17-action-refused 80 24 "$N" "${S[@]}" / =example.sync Enter G x
shot startup-19-label-clash-left-alone 80 24 "$N" "${S[@]}" / "=copy of cloud" Enter G d
shot startup-21-signature-not-from-apple 80 24 "$N" "${S[@]}" / =lookalike Enter G Enter
shot startup-22-hard-link 80 24 "$N" "${S[@]}" / =mirror Enter G
shot startup-23-hard-link-left-alone 80 24 "$N" "${S[@]}" / =mirror Enter G d
shot startup-25-login-item-not-changed 80 24 "$N" "${S[@]}" / "=notes plus" Enter G d
shot startup-26-login-items-group 80 24 "$N" "${S[@]}" / "=login items" Enter
shot startup-28-macos-itself 80 24 "$N" "${S[@]}" G
shot startup-29-open-settings-in-sandbox 80 24 "$N" "${S[@]}" G o
shot startup-30-filter 80 24 "$N" "${S[@]}" / =example

# Project artifacts: grouped by project, largest first; s sorts by age,
# v groups by kind.
A=(Down Down Down Down Down Down Enter @)
shot artifacts-01-home 80 24 "$N" Down Down Down Down Down Down
shot artifacts-02-review 80 24 "$N" "${A[@]}"
shot artifacts-03-details 80 24 "$N" "${A[@]}" Down
shot artifacts-04-by-kind-oldest 80 24 "$N" "${A[@]}" v s
shot artifacts-05-filter 80 24 "$N" "${A[@]}" / =node_modules
shot artifacts-06-help 80 24 "$N" "${A[@]}" ?
shot artifacts-07-python-cache 80 24 "$N" "${A[@]}" / =__pycache__ Enter G
shot artifacts-08-selected 80 24 "$N" "${A[@]}" / =web-shop Enter Down Space Down Space
shot artifacts-09-confirm 80 24 "$N" "${A[@]}" / =web-shop Enter Down Space Down Space c
shot artifacts-10-summary 80 24 "$N" "${A[@]}" / =web-shop Enter Down Space Down Space c y @
shot artifacts-11-wide-no-color $W "NO_COLOR=1" "${A[@]}" Down

# Disk usage: it opens on the home folder; o chooses another place.
K=(Down Down Down Down Down Enter @)
shot diskusage/00-main 80 24 "$N" Down Down Down Down Down
shot diskusage/02-home 80 24 "$N" "${K[@]}"
shot diskusage/04-downloads 80 24 "$N" "${K[@]}" Enter @
shot diskusage/06-sorted-by-name 80 24 "$N" "${K[@]}" s
shot diskusage/07-confirm 80 24 "$N" "${K[@]}" Enter @ t @
shot diskusage/08-summary 80 24 "$N" "${K[@]}" Enter @ t @ y @
shot diskusage/11-help 80 24 "$N" "${K[@]}" ?
shot diskusage/18-wide $W "$N" "${K[@]}"
# v: the volume, what macOS frees by itself, its snapshots (from the
# sandbox's volume.json), and the commands that give space back.
shot diskusage/19-volume-page 80 24 "$N" "${K[@]}" v
shot diskusage/20-volume-page-end 80 24 "$N" "${K[@]}" v Down Down Down Down Down Down Down Down Down Down Down Down
# On the page, space selects a Time Machine snapshot (nothing is
# selected for the user; the sealed system and the snapshots of other
# applications are never offered), x looks at it again and asks, y
# removes it for good: in the sandbox, from its volume.json only.
shot diskusage/21-snapshot-selected 80 24 "$N" "${K[@]}" v Down Space
shot diskusage/22-snapshot-select-first 80 24 "$N" "${K[@]}" v x
shot diskusage/23-snapshot-confirm 80 24 "$N" "${K[@]}" v Space x @
shot diskusage/24-snapshot-summary 80 24 "$N" "${K[@]}" v Space x @ y @
shot diskusage/25-snapshot-after 80 24 "$N" "${K[@]}" v Space x @ y @ Enter @

# The special states of disk usage: a large tree being measured, a
# folder without access, a hard link, a refusal, and another volume (a
# disk image mounted inside the sandbox).
VOL='!hdiutil create -quiet -size 64m -fs APFS -volname BroomTestVol "$S/vol.dmg" && mkdir -p "$S/Volumes/BroomTestVol" && hdiutil attach -quiet -nobrowse -mountpoint "$S/Volumes/BroomTestVol" "$S/vol.dmg" && mkdir "$S/Volumes/BroomTestVol/Footage" && dd if=/dev/zero of="$S/Volumes/BroomTestVol/Footage/take1.mov" bs=1m count=8 2>/dev/null && dd if=/dev/zero of="$S/Volumes/BroomTestVol/old.zip" bs=1m count=3 2>/dev/null'

# to <name> <dir>: the cursor of a folder sorted by name goes to name.
to() {
	echo ">$2|$1"
}

shot diskusage/01-measuring 80 24 "$N" "$BIG" Down Down Down Down Down Enter %0.4
shot diskusage/03-library-no-access 80 24 "$N" '!mkdir -p "$H/Library/Locked" && chmod 000 "$H/Library/Locked"' "${K[@]}" \
	s g "$(to Library '$H')" Enter @
shot diskusage/05-movies-hard-link 80 24 "$N" "${K[@]}" s g "$(to Movies '$H')" Enter @
shot diskusage/09-after-trash 80 24 "$N" "${K[@]}" s g "$(to Movies '$H')" Enter @ t @ y @
shot diskusage/10-refused 80 24 "$N" "${K[@]}" s g "$(to .ssh '$H')" t @
shot diskusage/12-choose-location 80 24 "$N" "$VOL" "${K[@]}" o
shot diskusage/13-volume 80 24 "$N" "$VOL" "${K[@]}" o Down Down Enter @
shot diskusage/14-volume-confirm 80 24 "$N" "$VOL" "${K[@]}" o Down Down Enter @ Down t @
shot diskusage/15-volume-after 80 24 "$N" "$VOL" "${K[@]}" o Down Down Enter @ Down t @ y @
shot diskusage/16-whole-disk 80 24 "$N" "$VOL" "${K[@]}" o Down Enter @
shot diskusage/17-mount-point 80 24 "$N" "$VOL" "${K[@]}" o Down Enter @ s g "$(to Volumes '$S')" Enter @

# Application updates: what is known from disk, then a check, which in
# the sandbox asks the answers of updates.json and never goes online.
P=(Down Down Down Down Down Down Down Enter @)
shot updates-01-home 80 24 "$N" Down Down Down Down Down Down Down
shot updates-02-list 80 24 "$N" "${P[@]}"
shot updates-03-two-sources 80 24 "$N" "${P[@]}" / =viewer Enter
shot updates-04-checked 80 24 "$N" "${P[@]}" c @
shot updates-05-two-sources-checked 80 24 "$N" "${P[@]}" c @ / =viewer Enter
shot updates-06-needs-newer-macos 80 24 "$N" "${P[@]}" c @ / =editor Enter
shot updates-07-insecure-feed 80 24 "$N" "${P[@]}" c @ / =zed Enter
shot updates-08-sorted-by-status 80 24 "$N" "${P[@]}" c @ s s
shot updates-09-app-store-in-sandbox 80 24 "$N" "${P[@]}" c @ / "=notes plus" Enter Down a
shot updates-10-help 80 24 "$N" "${P[@]}" ?
shot updates-11-wide-no-color $W "NO_COLOR=1" "${P[@]}" c @

# Undo: an application goes to the Trash first, so that there is a
# run to undo.
R=("${U[@]}" / =viewer Enter Enter @ c y @ Escape @ Escape Escape Down Down Down Down Down Down Down Enter @)
shot undo-01-home 80 24 "$N" Down Down Down Down Down Down Down Down
shot undo-02-runs 80 24 "$N" "${R[@]}"
shot undo-07-help 80 24 "$N" "${R[@]}" ?
shot undo-08-selected 80 24 "$N" "${R[@]}" Space
shot undo-09-confirm 80 24 "$N" "${R[@]}" Space u @
shot undo-13-summary 80 24 "$N" "${R[@]}" Space u @ y @
shot undo-12-list-wide $W "$N" "${R[@]}" Space

# Undo after two runs of junk cleanup that moved entries to the Trash
# (Xcode archives, Maven's repository, the backups of devices, which go
# there; the first run removed the caches it suggests for good), and the
# sandbox changed since: a path taken again, an entry
# gone from the Trash, a folder gone.
J2=("${J[@]}" / =archives Enter Down Space Escape / =maven Enter Down Space Escape c y @ Escape
	Enter @ n / =backups Enter Down Space Escape c y @ Escape)
AFTER='!mkdir -p "$H/.m2/repository/org" && rmdir "$H/Library/Developer/Xcode/Archives" 2>/dev/null; rm -rf "$H/.Trash/00008030-001C29E82E38802E"'
R2=("${J2[@]}" "$AFTER" Down Down Down Down Down Down Down Down Enter @)
shot undo-03-older-run 80 24 "$N" "${R2[@]}" Down Down Down Right
shot undo-04-path-taken 80 24 "$N" "${R2[@]}" Down Down Down Right Down Down
shot undo-05-gone-from-trash 80 24 "$N" "${R2[@]}" Down Down
shot undo-06-removed-permanently 80 24 "$N" "${R2[@]}" G Right
shot undo-10-confirm-keep-both 80 24 "$N" "${R2[@]}" Space Down Down Down Space u @ b
shot undo-11-confirm-wide 140 34 "$N" "${R2[@]}" Space Down Down Down Space u @ b
shot undo-14-after-restore 80 24 "$N" "${R2[@]}" Space Down Down Down Space u @ b y @ Enter @
shot undo-15-no-color 80 24 "NO_COLOR=1" "${R2[@]}" Space Down Down Down Space u @ b y @ Enter @ Down
shot undo-16-home-short-terminal 79 12 "$N" Down Down Down Down Down Down Down Down

# Undo of an entry whose folder went to the Trash after it.
F=('!mkdir -p "$H/Movies/Project" && dd if=/dev/zero of="$H/Movies/Project/raw.mov" bs=1k count=4 2>/dev/null'
	"${K[@]}" s g "$(to Movies '$H')" Enter @ g "$(to Project '$H/Movies')" Enter @ t @ y @ Escape @
	BSpace @ r @ g "$(to Project '$H/Movies')" t @ y @ Escape @ Escape Down Down Down Enter @)
shot undo-17-entry-with-its-folder 80 24 "$N" "${F[@]}" G Right Down
shot undo-18-confirm-folder-first 80 24 "$N" "${F[@]}" G Right Down Space u @
shot undo-19-summary-folder-first 80 24 "$N" "${F[@]}" G Right Down Space u @ y @
