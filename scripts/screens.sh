#!/usr/bin/env bash
# Captures the text screens in docs/screens: broom runs in tmux on a
# fresh sandbox (scripts/sandbox.sh) for every screen, is driven by
# keys, and the terminal is saved as plain text. Nothing outside the
# sandbox is read or changed.
#
# Usage: scripts/screens.sh [pattern]    only screens whose name matches
#
# Motion is off (BROOM_REDUCED_MOTION=1), so that a capture never
# catches a screen half way in. Needs tmux.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/docs/screens"
# A short place, so that the paths of the sandbox on screen are short.
WORK="$(mktemp -d /tmp/bs.XXXX)"
BIN="$WORK/broom"
SESSION="broom-screens-$$"
ONLY="${1:-}"

cleanup() {
	tmux kill-session -t "$SESSION" 2>/dev/null || true
	chmod -R u+w "$WORK" 2>/dev/null || true
	rm -rf "$WORK"
}
trap cleanup EXIT

go build -o "$BIN" "$ROOT/cmd/broom"

# key <token>: a tmux key name (Enter, Escape, Space, Down, BSpace...),
# "=text" typed as it is, or "@" to wait for a scan.
key() {
	case "$1" in
	@) sleep 1.5 ;;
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

	local sandbox="$WORK/s"
	if [ -e "$sandbox" ]; then
		chmod -R u+w "$sandbox" && rm -rf "$sandbox"
	fi

	sh "$ROOT/scripts/sandbox.sh" "$sandbox" >/dev/null

	tmux kill-session -t "$SESSION" 2>/dev/null || true
	tmux new-session -d -s "$SESSION" -x "$cols" -y "$rows" \
		"env $extra BROOM_REDUCED_MOTION=1 BROOM_SANDBOX=$sandbox $BIN; sleep 60"
	sleep 1

	for k in "$@"; do
		key "$k"
	done

	sleep 0.5
	mkdir -p "$(dirname "$OUT/$name.txt")"
	# The sandbox's own path, when a screen shows it, is the same in
	# every capture; tmux writes runs of blanks as tabs.
	tmux capture-pane -p -t "$SESSION" | expand -t 8 |
		sed -e "s|/private$sandbox|/sandbox|g" -e "s|$sandbox|/sandbox|g" >"$OUT/$name.txt"
	echo "$name"
}

N=""                     # 80x24
W="120 36"               # wide
J=(Enter @)              # open junk cleanup and wait for its scan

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

# Disk usage.
K=(Down Down Down Down Down Enter)
shot diskusage/00-main 80 24 "$N" Down Down Down Down Down
shot diskusage/01-choose 80 24 "$N" "${K[@]}"
shot diskusage/02-home 80 24 "$N" "${K[@]}" Enter @
shot diskusage/04-downloads 80 24 "$N" "${K[@]}" Enter @ Enter @
shot diskusage/06-sorted-by-name 80 24 "$N" "${K[@]}" Enter @ s
shot diskusage/07-confirm 80 24 "$N" "${K[@]}" Enter @ Enter @ t @
shot diskusage/08-summary 80 24 "$N" "${K[@]}" Enter @ Enter @ t @ y @
shot diskusage/11-help 80 24 "$N" "${K[@]}" Enter @ ?
shot diskusage/18-wide $W "$N" "${K[@]}" Enter @

# Undo: an application goes to the Trash first, so that there is a
# run to undo.
R=("${U[@]}" / =viewer Enter Enter @ c y @ Escape @ Escape Escape Down Down Down Down Down Enter @)
shot undo-01-home 80 24 "$N" Down Down Down Down Down Down
shot undo-02-runs 80 24 "$N" "${R[@]}"
shot undo-07-help 80 24 "$N" "${R[@]}" ?
shot undo-08-selected 80 24 "$N" "${R[@]}" Space
shot undo-09-confirm 80 24 "$N" "${R[@]}" Space u @
shot undo-13-summary 80 24 "$N" "${R[@]}" Space u @ y @
shot undo-12-list-wide $W "$N" "${R[@]}" Space
