package junk

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/docker"
	"github.com/adzpm/broom/internal/safedelete"
)

// The last look at a record asks the daemon for everything it keeps
// (GET /system/df), once a record. On the Mac this was reviewed on that
// answer takes about a second and the cache has 384 records the prune
// may take: "broom clean --dry-run --rule docker-build-cache" took 277
// seconds there, and a real run asks it all again, record by record,
// before each request. One listing answers for every record of a plan.
//
// The build cache is one entry now, its records its parts: the plan of
// that entry asks the daemon once, whatever the number of records.
func TestTheLastLookAtTheRecordsAsksTheDaemonOnce(t *testing.T) {
	state := dockerState()
	state.Cache = nil

	for i := range 40 {
		state.Cache = append(state.Cache, docker.SimCache{ID: fmt.Sprintf("rec%02d", i), Type: "regular", Size: 1000})
	}

	d := docker.NewSim(state)
	e, _ := machinesWithSim(t, d)

	var records []core.Finding

	for _, f := range run(t, e, config.Config{}) {
		if f.RuleID == ruleDockerCache {
			records = append(records, f)
		}
	}

	require.Len(t, records, 1)
	require.Len(t, records[0].Parts, 40)

	listings := func() int {
		n := 0

		for _, argv := range d.Sent() {
			if slices.ContainsFunc(argv, func(word string) bool { return strings.HasSuffix(word, "/system/df") }) {
				n++
			}
		}

		return n
	}

	before := listings()

	for _, check := range safedelete.New(e).Plan(itemsOf(e, records)) {
		require.NoError(t, check.Err)
	}

	assert.LessOrEqual(t, listings()-before, 1,
		"the plan of 40 records asked the daemon for everything it keeps, again and again")
}

// An image of four tags whose second request the daemon refuses: one of
// four requests ran. The message counts only up to the one that failed
// ("1 of 2 commands ran"), as if nothing were left to run.
//
// The daemon takes a tag off an image that keeps others even while a
// container uses it (it refuses only the last), so the second request
// fails here as it does when someone else took that tag off first.
func TestAPartOfSeveralCommandsIsCountedAgainstAllOfThem(t *testing.T) {
	state := dockerState()
	state.Images[2].Tags = []string{"myapp:1.2", "myapp:old", "myapp:older", "myapp:oldest"}
	d := docker.NewSim(state)
	e, _ := machinesWithSim(t, d)

	four := byPath(t, run(t, e, config.Config{}), dockerImage+imgTwoTags)
	require.Len(t, safedelete.Commands(itemsOf(e, []core.Finding{four})[0]), 4)

	d.BeforeSend(func(r docker.Request) {
		if r.Path == "/images/myapp:old" {
			d.Update(func(s *docker.SimState) {
				s.Images[2].Tags = slices.DeleteFunc(s.Images[2].Tags, func(tag string) bool { return tag == "myapp:old" })
			})
		}
	})

	results := execute(t, e, four)
	require.Equal(t, safedelete.OutcomeFailed, results[0].Outcome)

	assert.Contains(t, results[0].Err.Error(), "1 of 4 commands ran")
}
