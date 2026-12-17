package ui

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// commandFlow is a flow at its confirmation, its plan set by hand: an
// entry another program removes by one long command, and one of many
// parts removed by long commands naming them.
func commandFlow(t *testing.T, parts int) *Flow {
	t.Helper()

	long := core.Rule{ID: "images", Disposal: core.DisposalCommand, Command: &core.Command{
		Argv: func(f core.Finding) [][]string {
			return [][]string{{"curl", "--unix-socket", "/Users/me/.docker/run/docker.sock", "-X", "DELETE",
				"-G", "--data-urlencode", `filters={"reference":["team/landing:0.3.3"]}`,
				"http://localhost/v1.44/images/" + f.Name}}
		},
	}}

	many := core.Rule{ID: "cache", Disposal: core.DisposalCommand, Command: &core.Command{
		Argv: func(f core.Finding) [][]string {
			ids := make([]string, 0, len(f.Parts))
			for _, p := range f.Parts {
				ids = append(ids, p.ID)
			}

			return [][]string{{"curl", "--unix-socket", "/s", "-X", "POST", "-G", "--data-urlencode",
				`filters={"id":["^(` + strings.Join(ids, "|") + `)$"]}`, "http://localhost/v1.44/build/prune"}}
		},
		Shown: func(core.Finding) []string { return []string{"curl", "--unix-socket", "/s", "(the form)"} },
	}}

	cache := core.Finding{RuleID: "cache", Path: "docker:build-cache", Name: "Records: " + strconv.Itoa(parts),
		Disposal: core.DisposalCommand, Size: int64(parts)}
	for i := range parts {
		cache.Parts = append(cache.Parts, core.Part{ID: fmt.Sprintf("rec%03d", i), Name: "COPY", Size: 1})
	}

	f := &Flow{
		theme: NewTheme(false), keys: defaultFlowKeys(), width: 80, height: 24, state: stateConfirm,
		deps: Deps{Env: envtest.New(t)}, tree: NewTree(nil, NewTheme(false)),
	}
	f.plan.items = []safedelete.Item{
		{Rule: long, Finding: core.Finding{RuleID: "images", Path: "docker:image/x", Name: "sha256:abc",
			Disposal: core.DisposalCommand, Size: 1}},
		{Rule: many, Finding: cache},
	}

	return f
}

// The confirmation is where the user says yes to a command: a command
// is shown whole, every word of it, and never broken inside a word (a
// quoted argument, or at a hyphen) that fits on a line of its own.
func TestTheConfirmationShowsEachCommandWhole(t *testing.T) {
	f := commandFlow(t, 2)
	text := stripANSI(strings.Join(f.confirmLines(), "\n"))

	for _, word := range []string{
		"--data-urlencode", `'filters={"reference":["team/landing:0.3.3"]}'`,
		"http://localhost/v1.44/images/sha256:abc", "/Users/me/.docker/run/docker.sock",
	} {
		assert.Contains(t, text, word, "a word of the command is on one line, whole")
	}

	assert.NotContains(t, text, "…")
	assert.Equal(t, 0, len(f.plan.items[1].Finding.Parts)-2, "two parts are shown as they are")
	assert.Contains(t, text, "^(rec000|rec001)$", "an entry of a few parts shows its command whole")
	assert.False(t, f.cut())
}

// An entry of hundreds of parts shows, on the confirmation, the form of
// its request, its first parts and the key that shows all of it; the
// page that key opens shows every part and every command whole, and the
// answer is given back on the confirmation.
func TestAnEntryOfManyPartsShowsAFewAndAKeyToAll(t *testing.T) {
	f := commandFlow(t, 384)

	confirm := stripANSI(strings.Join(f.confirmLines(), "\n"))
	assert.Contains(t, confirm, "(the form)")
	assert.Contains(t, confirm, "rec002")
	assert.NotContains(t, confirm, "rec003", "only the first parts")
	assert.Contains(t, confirm, "381")
	assert.Contains(t, confirm, "v")
	assert.Less(t, len(f.confirmLines()), 20, "nobody scrolls hundreds of lines to say yes")
	assert.True(t, f.cut())
	assert.Contains(t, helpKeys(f.Keys())[0], "v")

	_, _ = f.Update(press("v"))
	require.Equal(t, stateFull, f.state)

	full := stripANSI(strings.Join(f.fullLines(), "\n"))
	for i := range 384 {
		assert.Contains(t, full, fmt.Sprintf("rec%03d", i))
	}

	command := strings.ReplaceAll(stripANSI(strings.Join(f.fullLines(), "")), " ", "")
	assert.Contains(t, command, "rec382|rec383)$", "the command, whole, to its last ID")

	view := stripANSI(f.View(80, 24))
	assert.Contains(t, view, "Showing 1 to")

	_, _ = f.Update(press("pgdown"))
	assert.Positive(t, f.fullTop)

	_, _ = f.Update(press("esc"))
	assert.Equal(t, stateConfirm, f.state, "back to the confirmation, where the answer is given")
}

// A word wider than the whole room is the one thing cut, at its edge;
// every other break is between words.
func TestACommandBreaksOnlyBetweenItsWords(t *testing.T) {
	argv := []string{"curl", "--data-urlencode", "a-b-c-d-e-f", strings.Repeat("x", 25)}
	lines := wrappedCommand("> ", argv, 20)

	assert.Equal(t, []string{"> $ curl", "  --data-urlencode", "  a-b-c-d-e-f", "  xxxxxxxxxxxxxxxxxxxx", "  xxxxx"},
		lines)
	assert.Equal(t, []string{"$", "curl", "'a b'", "c"}, shellWords("$ curl 'a b' c"))
}

// An image of more than three references shows three on the
// confirmation and the key; the page behind the key shows every one of
// them, and every request that removes them.
func TestThePageShowsEveryReferenceOfAnImage(t *testing.T) {
	rule := core.Rule{ID: "images", Disposal: core.DisposalCommand, Command: &core.Command{
		Argv: func(f core.Finding) [][]string {
			argvs := make([][]string, 0, len(f.Parts))
			for _, p := range f.Parts {
				argvs = append(argvs, []string{"curl", "--unix-socket", "/s", "-X", "DELETE",
					"http://localhost/v1.44/images/" + p.ID})
			}

			return argvs
		},
	}}

	img := core.Finding{RuleID: "images", Path: "docker:image/sha256:abc", Name: "app:1, …",
		Disposal: core.DisposalCommand, Size: 5}
	for i := range 5 {
		img.Parts = append(img.Parts, core.Part{ID: fmt.Sprintf("app:%d", i)})
	}

	f := commandFlow(t, 0)
	f.plan.items = []safedelete.Item{{Rule: rule, Finding: img}}

	confirm := stripANSI(strings.Join(f.confirmLines(), "\n"))
	assert.Contains(t, confirm, "app:2")
	assert.NotContains(t, confirm, "app:3", "three on the confirmation")
	assert.True(t, f.cut())

	page := stripANSI(strings.Join(f.fullLines(), "\n"))

	for i := range 5 {
		assert.Contains(t, page, fmt.Sprintf("http://localhost/v1.44/images/app:%d", i), "every request is on the page")
	}
}
