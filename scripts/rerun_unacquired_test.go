// Package scripts holds the tests of the shell scripts next to it.
package scripts

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The script that decides whether .github/workflows/rerun-unacquired.yml
// re-runs a run of ci or release, and its cases: answers of the GitHub API
// recorded from real runs of this repository (trimmed to the fields the
// script reads), some of them edited into cases no real run has shown yet.
// Each case directory holds:
//
//	args   the arguments of the script
//	want   the last decision it must print, and a part of its reason
//	posts  how many re-runs it must start (none when absent)
//	env    extra KEY=VALUE lines (optional)
//	*.json the answers, named by their API path ("/?&=" become "_");
//	       NAME.afterN.json answers instead of NAME.json after N re-runs,
//	       and with NAME.afterN.lag, only from the second time it is asked
const (
	script   = "rerun-unacquired.sh"
	casesDir = "testdata/rerun"
)

// fakeGH serves the recorded answers and logs the re-runs instead of
// starting them.
const fakeGH = `#!/bin/sh
[ "$1" = api ] || { echo "fake gh: only api" >&2; exit 3; }
shift
if [ "$1" = --method ]; then
	[ "$2" = POST ] || { echo "fake gh: only POST" >&2; exit 3; }
	echo "POST $3" >>"$GH_LOG"
	exit 0
fi
key=$(printf '%s' "${1#repos/adzpm/broom/}" | tr '/?&=' '____')
n=$(wc -l <"$GH_LOG" | tr -d ' ')
if [ "$n" -gt 0 ] && [ -f "$FIXTURES/$key.after$n.json" ]; then
	# NAME.afterN.lag: the first answer after re-run N is still the old one
	if [ -f "$FIXTURES/$key.after$n.lag" ] && [ ! -f "$GH_LOG.$key.$n" ]; then
		: >"$GH_LOG.$key.$n"
		old="$FIXTURES/$key.after$((n - 1)).json"
		[ "$n" -gt 1 ] || old="$FIXTURES/$key.json"
		exec cat "$old"
	fi
	exec cat "$FIXTURES/$key.after$n.json"
fi
if [ "$n" -gt 0 ] && [ -f "$FIXTURES/$key.after1.json" ]; then
	echo "fake gh: no recorded answer for $1 after re-run $n" >&2
	exit 1
fi
if [ -f "$FIXTURES/$key.json" ]; then
	exec cat "$FIXTURES/$key.json"
fi
echo "fake gh: no recorded answer for $1" >&2
exit 1
`

type outcome struct {
	decision string
	reason   string
	posts    int
	output   string
}

// needTools skips when a tool is missing, except in CI on Linux
// (checks / check), where the ubuntu image has them all and the rule must
// not go untested. The macOS image has no shellcheck.
func needTools(t *testing.T, tools ...string) {
	t.Helper()

	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			if os.Getenv("CI") != "" && runtime.GOOS == "linux" {
				t.Fatalf("%s is needed to test %s", tool, script)
			}

			t.Skipf("%s is not installed", tool)
		}
	}
}

func caseNames(t *testing.T) []string {
	t.Helper()

	entries, err := os.ReadDir(casesDir)
	if err != nil {
		t.Fatal(err)
	}

	var names []string

	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}

	if len(names) == 0 {
		t.Fatal("no cases")
	}

	return names
}

func readCase(t *testing.T, name, file string) string {
	t.Helper()

	b, err := os.ReadFile(filepath.Join(casesDir, name, file))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	return strings.TrimSpace(string(b))
}

// run runs the script at path on one case.
func run(t *testing.T, path, name string) outcome {
	t.Helper()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(fakeGH), 0o755); err != nil {
		t.Fatal(err)
	}

	log := filepath.Join(dir, "log")
	if err := os.WriteFile(log, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	fixtures, err := filepath.Abs(filepath.Join(casesDir, name))
	if err != nil {
		t.Fatal(err)
	}

	args := append([]string{path}, strings.Fields(readCase(t, name, "args"))...)
	cmd := exec.CommandContext(t.Context(), "bash", args...)

	cmd.Env = append(os.Environ(),
		"PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GITHUB_REPOSITORY=adzpm/broom",
		"GITHUB_STEP_SUMMARY=",
		"RERUN_WORKFLOWS=",
		"RERUN_POLL_SECONDS=0",
		"FIXTURES="+fixtures,
		"GH_LOG="+log,
	)
	cmd.Env = append(cmd.Env, strings.Fields(readCase(t, name, "env"))...)

	out, runErr := cmd.CombinedOutput()

	var o outcome

	o.output = string(out)
	if runErr != nil {
		o.decision = "error: " + runErr.Error()
	}

	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if d, ok := strings.CutPrefix(line, "decision: "); ok && runErr == nil {
			o.decision = d
		}

		if r, ok := strings.CutPrefix(line, "reason: "); ok {
			o.reason = r
		}
	}

	posts, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}

	o.posts = strings.Count(string(posts), "\n")

	return o
}

// check says what is wrong with an outcome, or "".
func check(t *testing.T, name string, o outcome) string {
	t.Helper()

	want := strings.SplitN(readCase(t, name, "want"), "\n", 2)

	wantPosts := 0

	if p := readCase(t, name, "posts"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			t.Fatal(err)
		}

		wantPosts = n
	}

	switch {
	case o.decision != want[0]:
		return "decision " + o.decision + ", want " + want[0]
	case len(want) > 1 && !strings.Contains(o.reason, want[1]):
		return "reason " + o.reason + ", want it to contain " + want[1]
	case o.posts != wantPosts:
		return "re-runs started: " + strconv.Itoa(o.posts) + ", want " + strconv.Itoa(wantPosts)
	}

	return ""
}

func TestRerunUnacquiredDecides(t *testing.T) {
	t.Parallel()
	needTools(t, "bash", "jq")

	for _, name := range caseNames(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			o := run(t, script, name)
			if msg := check(t, name, o); msg != "" {
				t.Errorf("%s\n%s", msg, o.output)
			}
		})
	}
}

// A mutant is the script with one part of the rule broken. Every mutant
// must make the cases listed for it fail, and every case must be caught by
// some mutant: a case no broken rule can fail proves nothing.
type mutant struct {
	name  string
	edits [][2]string // old, new; each old must be in the script
	kills []string
}

var reRunCases = []string{
	"push-main-unacquired", "push-main-unacquired-2", "push-main-unacquired-3",
	"pr-unacquired", "pr-unacquired-2", "matrix-five-unacquired",
	"release-unacquired", "rerun-newest", "follow-to-the-cap",
}

var (
	anyCancelledJobCounts = [][2]string{
		{`'any(.[]; .message | contains($m))'`, `'true'`},
		{`[ "$runner" = 0 ] && [ "$steps" = 0 ] &&`, ``},
	}
	noNewestCheck = [2]string{`if [ -n "$newer" ]; then`, `if false; then`}
)

var mutants = []mutant{
	{
		name:  "any workflow is watched",
		edits: [][2]string{{`*" $path "*) ;;`, `*) ;;`}},
		kills: []string{"unwatched-workflow"},
	},
	{
		name:  "an attempt that was already re-run is judged again",
		edits: [][2]string{{`if ((n < latest)); then`, `if false; then`}},
		kills: []string{"already-rerun"},
	},
	{
		name:  "no cap",
		edits: [][2]string{{`if ((n >= max_attempt)); then`, `if false; then`}},
		kills: []string{"past-the-cap", "follow-to-the-cap"},
	},
	{
		name:  "the cap one higher",
		edits: [][2]string{{`max_attempt=3`, `max_attempt=4`}},
		kills: []string{"past-the-cap", "follow-to-the-cap"},
	},
	{
		name:  "a newer run of the same ref does not stop it",
		edits: [][2]string{noNewestCheck},
		kills: []string{"not-newest-of-ref", "release-not-newest-of-tag"},
	},
	{
		name:  "the run itself counts as a newer run",
		edits: [][2]string{{`.run_number > $number`, `.run_number >= $number`}},
		kills: reRunCases,
	},
	{
		name:  "the annotation is not read",
		edits: [][2]string{anyCancelledJobCounts[0]},
		kills: []string{"cancelled-queued-other-reason"},
	},
	{
		name:  "a job that had a runner and steps can count as unacquired",
		edits: [][2]string{anyCancelledJobCounts[1]},
		kills: []string{"ran-then-cancelled-with-the-message"},
	},
	{
		name:  "any cancelled job counts as unacquired",
		edits: anyCancelledJobCounts,
		kills: []string{"timed-out-after-start", "cancelled-queued-other-reason", "ran-then-cancelled-with-the-message"},
	},
	{
		name: "another annotation text",
		edits: [][2]string{{
			`unacquired_message='The job was not acquired by Runner'`,
			`unacquired_message='The job was not acquired by Runner of type self-hosted'`,
		}},
		kills: reRunCases,
	},
	{
		name:  "a real failure counts as unacquired",
		edits: [][2]string{{`failed+=("$name")`, `unacquired+=("$name")`}},
		kills: []string{"real-test-failure", "release-real-failure", "unacquired-and-real-failure"},
	},
	{
		// The rule before: re-run, the real failure with the rest.
		name: "a real failure next to an unacquired job is re-run",
		edits: [][2]string{{
			"if [ ${#failed[@]} -gt 0 ]; then\n\t\treason=\"attempt $n had jobs",
			"if false; then\n\t\treason=\"attempt $n had jobs",
		}},
		kills: []string{"unacquired-and-real-failure"},
	},
	{
		// A run cancelled as a whole is stopped three times over: by its
		// conclusion, by its jobs, which a runner did take or which carry
		// another annotation, and by the newer run that replaced it.
		name: "a cancelled run is judged by its jobs, any cancelled job counts, and newer runs do not stop it",
		edits: append([][2]string{
			{"\tcancelled)\n\t\treason=", "\tnever)\n\t\treason="},
			{"\tfailure) ;;", "\tfailure | cancelled) ;;"},
			noNewestCheck,
		}, anyCancelledJobCounts...),
		kills: []string{"cancelled-by-newer-push", "cancelled-by-newer-pr-push", "cancelled-by-a-person"},
	},
	{
		name: "a green run is judged by its jobs, and no unacquired job is needed",
		edits: [][2]string{
			{"\tsuccess)\n\t\treason=", "\tnever)\n\t\treason="},
			{"\tfailure) ;;", "\tfailure | success) ;;"},
			{`if [ ${#unacquired[@]} -eq 0 ]; then`, `if false; then`},
		},
		kills: []string{"green"},
	},
	{
		name:  "the dry run re-runs",
		edits: [][2]string{{`if [ "$dry_run" = 1 ]; then`, `if false; then`}},
		kills: []string{"push-main-unacquired", "pr-unacquired", "matrix-five-unacquired", "release-unacquired"},
	},
	{
		name:  "the wait stops while the new attempt does not show yet",
		edits: [][2]string{{`if ((latest > next)); then`, `if ((latest != next)); then`}},
		kills: []string{"follow-to-the-cap"},
	},
	{
		name:  "the re-run is never started",
		edits: [][2]string{{`if [ "$dry_run" = 1 ]; then`, `if true; then`}},
		kills: []string{"rerun-newest", "follow-to-the-cap"},
	},
}

func TestRerunUnacquiredMutantsAreCaught(t *testing.T) {
	needTools(t, "bash", "jq")

	src, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}

	names := caseNames(t)
	caught := map[string]bool{}

	for _, m := range mutants {
		text := string(src)
		for _, e := range m.edits {
			if !strings.Contains(text, e[0]) {
				t.Fatalf("mutant %q: %q is not in %s", m.name, e[0], script)
			}

			text = strings.ReplaceAll(text, e[0], e[1])
		}

		path := filepath.Join(t.TempDir(), script)
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}

		t.Run(m.name, func(t *testing.T) {
			for _, name := range m.kills {
				if !slices.Contains(names, name) {
					t.Fatalf("no case %s", name)
				}

				caught[name] = true

				t.Run(name, func(t *testing.T) {
					t.Parallel()

					msg := check(t, name, run(t, path, name))
					if msg == "" {
						t.Errorf("the mutant passes %s", name)
					}

					t.Logf("caught: %s", msg)
				})
			}
		})
	}

	for _, name := range names {
		if !caught[name] {
			t.Errorf("no mutant is listed as failing %s", name)
		}
	}
}

func TestRerunUnacquiredIsShellcheckClean(t *testing.T) {
	needTools(t, "shellcheck")

	out, err := exec.CommandContext(t.Context(), "shellcheck", script).CombinedOutput()
	if err != nil {
		t.Errorf("shellcheck %s: %v\n%s", script, err, out)
	}
}
