package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// The build cache of a real Mac goes in several requests (465 records in
// five, on the Mac this was reviewed on). The page of everything in full
// is where the user can read all of what will be sent, so every request
// is on it, not only the first. At a097a8cf no test fails when the page
// shows the first request alone: the fixture of the other tests has one.
func TestThePageOfEverythingShowsEveryRequest(t *testing.T) {
	const per = 100

	rule := core.Rule{ID: "cache", Disposal: core.DisposalCommand, Command: &core.Command{
		Argv: func(f core.Finding) [][]string {
			var argvs [][]string

			for start := 0; start < len(f.Parts); start += per {
				ids := make([]string, 0, per)
				for _, p := range f.Parts[start:min(start+per, len(f.Parts))] {
					ids = append(ids, p.ID)
				}

				argvs = append(argvs, []string{"curl", "--unix-socket", "/s", "-X", "POST", "-G", "--data-urlencode",
					`filters={"id":["^(` + strings.Join(ids, "|") + `)$"]}`, "http://localhost/v1.44/build/prune"})
			}

			return argvs
		},
		Shown: func(core.Finding) []string { return []string{"curl", "(the form)"} },
	}}

	cache := core.Finding{RuleID: "cache", Path: "docker:build-cache", Name: "Records: 250",
		Disposal: core.DisposalCommand, Size: 250}
	for i := range 250 {
		cache.Parts = append(cache.Parts, core.Part{ID: fmt.Sprintf("rec%03d", i), Name: "COPY", Size: 1})
	}

	f := &Flow{
		theme: NewTheme(false), keys: defaultFlowKeys(), width: 80, height: 24, state: stateConfirm,
		deps: Deps{Env: envtest.New(t)}, tree: NewTree(nil, NewTheme(false)),
	}
	f.plan.items = []safedelete.Item{{Rule: rule, Finding: cache}}

	require.Len(t, safedelete.Commands(f.plan.items[0]), 3)

	page := strings.ReplaceAll(stripANSI(strings.Join(f.fullLines(), "")), " ", "")

	for _, part := range []string{
		`["^(rec000|rec001|`, `|rec099)$"]`, `["^(rec100|rec101|`, `|rec199)$"]`, `["^(rec200|rec201|`, `|rec249)$"]`,
	} {
		assert.Contains(t, page, part, "a request that will be sent is not on the page of everything")
	}

	assert.Equal(t, 3, strings.Count(page, "http://localhost/v1.44/build/prune"))
}
