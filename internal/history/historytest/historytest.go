// Package historytest gives a test environment a removal history: it
// moves and removes fixture paths through the engine, the way a
// module does, so that the removal log and the Trash are the real
// thing.
package historytest

import (
	"context"
	"testing"
	"time"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// Module is the module name the history is written under.
const Module = "test"

// Size is the size every entry is logged with.
const Size = 4096

// Ticking returns the environment with a clock that moves a second
// each time it is read, so that every run has its own identifier and
// its own time, as on a real machine.
func Ticking(e env.Env) env.Env {
	tick := 0

	e.Now = func() time.Time {
		tick++

		return envtest.Epoch.Add(time.Duration(tick) * time.Second)
	}

	return e
}

// Trash moves the paths to the Trash in one run of the engine.
func Trash(t *testing.T, e env.Env, engine *safedelete.Engine, paths ...string) []safedelete.Result {
	t.Helper()

	return Run(t, e, engine, nil, paths)
}

// Remove removes the paths for good in one run of the engine.
func Remove(t *testing.T, e env.Env, engine *safedelete.Engine, paths ...string) []safedelete.Result {
	t.Helper()

	return Run(t, e, engine, paths, nil)
}

// Run is one run of the engine that removes some paths for good and
// then moves others to the Trash. The results come in that order.
func Run(t *testing.T, e env.Env, engine *safedelete.Engine, remove, trash []string) []safedelete.Result {
	t.Helper()

	items := make([]safedelete.Item, 0, len(remove)+len(trash))

	for _, path := range remove {
		items = append(items, item(t, e, path, core.DisposalPermanent))
	}

	for _, path := range trash {
		items = append(items, item(t, e, path, core.DisposalTrash))
	}

	results, err := engine.Execute(context.Background(), items, nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range results {
		if r.Err != nil {
			t.Fatalf("%s: %v", r.Item.Finding.Path, r.Err)
		}
	}

	return results
}

func item(t *testing.T, e env.Env, path string, disposal core.Disposal) safedelete.Item {
	t.Helper()

	rule := core.Rule{
		ID: "test-" + string(disposal), Disposal: disposal,
		Roots: []core.Root{{Path: e.Home}, {Path: e.Root}},
	}

	stamp, err := safedelete.Stamp(path)
	if err != nil {
		t.Fatal(err)
	}

	return safedelete.Item{Rule: rule, Finding: core.Finding{
		Module: Module, RuleID: rule.ID, Path: path, Size: Size,
		Risk: core.RiskSafe, Disposal: disposal, Stamp: stamp,
	}}
}
