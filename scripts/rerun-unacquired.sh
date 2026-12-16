#!/usr/bin/env bash
# Decides whether one attempt of a run of ci or release failed only because
# GitHub found no hosted runner for some of its jobs (they are cancelled
# after 15 minutes with "The job was not acquired by Runner of type hosted
# even after multiple attempts"), and if so re-runs the failed jobs of the
# run. .github/workflows/rerun-unacquired.yml calls this script; nothing
# else decides.
#
# usage: rerun-unacquired.sh [--dry-run] [--follow] [--as-of TIME] RUN_ID ATTEMPT
#
#   --dry-run   print the decision and its reason, re-run nothing
#   --follow    after a re-run, wait for that attempt to finish and judge
#               it too (the cap still holds); the workflow passes it
#   --as-of     with --dry-run only: judge as GitHub stood at TIME
#               (2026-12-14T16:39:00Z), ignoring runs created and attempts
#               started after it; for replaying old runs
#
# The rule: re-run only when
#   - the run is of a watched workflow (RERUN_WORKFLOWS);
#   - ATTEMPT is the latest attempt of the run (nobody re-ran it since);
#   - ATTEMPT completed with the conclusion "failure" (a run cancelled as a
#     whole, by a person or by a newer run of its concurrency group, ends
#     "cancelled" and is never re-run);
#   - at least one job of ATTEMPT was not acquired: cancelled, no runner,
#     no step, and the annotation above;
#   - every other job succeeded or was skipped: a job that failed after it
#     ran, was cancelled in any other way, timed out, or anything else,
#     blocks;
#   - ATTEMPT is below 3, so attempts 2 and 3 are the only automatic ones;
#   - no newer run of the same workflow exists for the same ref.
# A real failure is never re-run, not even next to an unacquired job: a
# flaky failure would turn green unseen, and on a tag a release would go
# out after it. A person has to look at that run anyway; the reason names
# the unacquired jobs and the failed ones.
#
# Needs gh and jq, and GH_TOKEN with actions: write (re-run) and
# checks: read (annotations). Prints "decision: re-run" or "decision: no"
# and "reason: ..."; also to $GITHUB_STEP_SUMMARY when set. Exits non-zero
# only on errors.
set -euo pipefail

max_attempt=3
watched="${RERUN_WORKFLOWS:-.github/workflows/ci.yml .github/workflows/release.yml}"
poll="${RERUN_POLL_SECONDS:-60}"
unacquired_message='The job was not acquired by Runner'
repo="${GITHUB_REPOSITORY:?set GITHUB_REPOSITORY to owner/name}"

dry_run=0
follow=0
as_of=""
while [ $# -gt 0 ]; do
	case "$1" in
	--dry-run) dry_run=1 ;;
	--follow) follow=1 ;;
	--as-of)
		as_of="${2:?--as-of needs a time}"
		shift
		;;
	--*)
		echo "unknown option $1" >&2
		exit 2
		;;
	*) break ;;
	esac
	shift
done
if [ $# -ne 2 ]; then
	echo "usage: $0 [--dry-run] [--follow] [--as-of TIME] RUN_ID ATTEMPT" >&2
	exit 2
fi
run_id="$1"
attempt="$2"
if ! [[ "$run_id" =~ ^[0-9]+$ && "$attempt" =~ ^[1-9][0-9]*$ ]]; then
	echo "RUN_ID and ATTEMPT must be numbers" >&2
	exit 2
fi
if [ -n "$as_of" ] && [ "$dry_run" = 0 ]; then
	echo "--as-of only goes with --dry-run" >&2
	exit 2
fi

api() { gh api "repos/$repo/$1"; }

say() {
	printf '%s\n' "$*"
	if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
		printf '%s\n\n' "$*" >>"$GITHUB_STEP_SUMMARY"
	fi
}

join() {
	local IFS=,
	printf '%s' "$*" | sed 's/,/, /g'
}

# decide RUN_ID ATTEMPT: sets decision (re-run or no) and reason, and
# prints what it saw of every job.
decide() {
	local id="$1" n="$2"
	local run path latest started att status conclusion
	decision=no

	run="$(api "actions/runs/$id")"
	path="$(jq -r '.path | sub("@.*$"; "")' <<<"$run")"
	case " $watched " in
	*" $path "*) ;;
	*)
		reason="$path is not a watched workflow ($watched)"
		return
		;;
	esac

	latest="$(jq -r '.run_attempt' <<<"$run")"
	if ((n > latest)); then
		reason="the run has no attempt $n (its latest is $latest)"
		return
	fi
	if ((n < latest)); then
		started="$(api "actions/runs/$id/attempts/$((n + 1))" | jq -r '.run_started_at')"
		if [ -z "$as_of" ] || [[ ! "$started" > "$as_of" ]]; then
			reason="attempt $((n + 1)) already exists: someone or this workflow re-ran the run after attempt $n"
			return
		fi
	fi

	att="$(api "actions/runs/$id/attempts/$n")"
	status="$(jq -r '.status' <<<"$att")"
	conclusion="$(jq -r '.conclusion' <<<"$att")"
	if [ "$status" != completed ]; then
		reason="attempt $n is still $status"
		return
	fi
	case "$conclusion" in
	success)
		reason="attempt $n succeeded"
		return
		;;
	cancelled)
		reason="attempt $n was cancelled as a whole (by a person, or by a newer run of its concurrency group)"
		return
		;;
	failure) ;;
	*)
		reason="attempt $n ended $conclusion, not failure"
		return
		;;
	esac

	local jobs job name jconclusion runner steps jid note
	local -a unacquired=() failed=() other=()
	jobs="$(api "actions/runs/$id/attempts/$n/jobs?per_page=100")"
	while IFS= read -r job; do
		name="$(jq -r '.name' <<<"$job")"
		jconclusion="$(jq -r '.conclusion' <<<"$job")"
		runner="$(jq -r '.runner_id // 0' <<<"$job")"
		steps="$(jq -r '.steps // [] | length' <<<"$job")"
		jid="$(jq -r '.id' <<<"$job")"
		case "$jconclusion" in
		success | skipped | neutral)
			note="$jconclusion"
			;;
		failure)
			note="failed after it ran"
			failed+=("$name")
			;;
		cancelled)
			if [ "$runner" = 0 ] && [ "$steps" = 0 ] &&
				api "check-runs/$jid/annotations" |
				jq -e --arg m "$unacquired_message" 'any(.[]; .message | contains($m))' >/dev/null; then
				note="not acquired by a hosted runner"
				unacquired+=("$name")
			else
				note="cancelled, but not for want of a runner"
				other+=("$name")
			fi
			;;
		*)
			note="$jconclusion"
			other+=("$name")
			;;
		esac
		say "- job $name: $note"
	done < <(jq -c '.jobs[]' <<<"$jobs")

	if [ ${#other[@]} -gt 0 ]; then
		reason="attempt $n has jobs that did not end for want of a runner: $(join ${other[@]+"${other[@]}"})"
		return
	fi
	if [ ${#unacquired[@]} -eq 0 ]; then
		reason="attempt $n failed, and every job of it had a runner (failed: $(join ${failed[@]+"${failed[@]}"}))"
		return
	fi
	if [ ${#failed[@]} -gt 0 ]; then
		reason="attempt $n had jobs no hosted runner took ($(join ${unacquired[@]+"${unacquired[@]}"})), but also jobs that failed after they ran ($(join ${failed[@]+"${failed[@]}"})): a real failure is never re-run"
		return
	fi
	if ((n >= max_attempt)); then
		reason="attempt $n still had jobs no hosted runner took ($(join ${unacquired[@]+"${unacquired[@]}"})), and $((max_attempt - 1)) automatic re-runs is the cap: the run stays red"
		return
	fi

	# A re-run of an older run would cancel a newer run of the same ref
	# (ci's concurrency group is per ref). A push and a tag are found by
	# their branch or tag name, a pull request by its head branch and head
	# repository: all its runs share both.
	local wf number branch event head newer
	wf="$(jq -r '.workflow_id' <<<"$run")"
	number="$(jq -r '.run_number' <<<"$run")"
	branch="$(jq -r '.head_branch' <<<"$run")"
	event="$(jq -r '.event' <<<"$run")"
	head="$(jq -r '.head_repository.full_name' <<<"$run")"
	newer="$(api "actions/workflows/$wf/runs?branch=$(jq -rn --arg b "$branch" '$b|@uri')&event=$event&per_page=100" |
		jq -r --arg head "$head" --argjson number "$number" --arg asof "$as_of" '
			[.workflow_runs[]
			 | select(.head_repository.full_name == $head and .run_number > $number
			          and ($asof == "" or .created_at <= $asof))
			 | .id | tostring] | join(", ")')"
	if [ -n "$newer" ]; then
		reason="a newer run of the same workflow and ref exists ($newer): re-running this one would cancel it or be cancelled by it"
		return
	fi

	decision=re-run
	reason="attempt $n: no hosted runner took $(join ${unacquired[@]+"${unacquired[@]}"})"
}

while :; do
	say "run $run_id, attempt $attempt${as_of:+, as of $as_of}"
	decide "$run_id" "$attempt"
	say "decision: $decision"
	say "reason: $reason"
	if [ "$decision" != re-run ]; then
		exit 0
	fi
	if [ "$dry_run" = 1 ]; then
		say "dry run: nothing was re-run"
		exit 0
	fi

	gh api --method POST "repos/$repo/actions/runs/$run_id/rerun-failed-jobs" >/dev/null
	next=$((attempt + 1))
	say "re-ran the failed jobs of run $run_id: attempt $next"
	if [ "$follow" = 0 ]; then
		exit 0
	fi

	# Whether the completion of a re-run started with GITHUB_TOKEN fires
	# workflow_run again is not documented, so the job that started the
	# re-run waits for it and judges it itself. If the event does fire, its
	# run of the workflow waits in the same concurrency group and then finds
	# that attempt already judged.
	while :; do
		sleep "$poll"
		run="$(api "actions/runs/$run_id")"
		latest="$(jq -r '.run_attempt' <<<"$run")"
		if ((latest > next)); then
			say "the run is at attempt $latest, past $next: someone else re-ran it; stopping here"
			exit 0
		fi
		# Until the new attempt shows, the run still reads as the old one.
		if ((latest == next)) && [ "$(jq -r '.status' <<<"$run")" = completed ]; then
			break
		fi
	done
	attempt="$next"
done
