package uninstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/safedelete"
)

// Why the module holds back an entry the engine would take.
var (
	// errBundleStays: what an application keeps goes only together
	// with the application.
	errBundleStays = errors.New("the application itself stays, so what it keeps stays with it")
	// errNoProcessList: nothing can tell whether the application runs.
	errNoProcessList = errors.New("the list of running processes is unavailable, so it may be running")
	// errNoLaunchd: nothing can tell whether the agent is loaded.
	errNoLaunchd = errors.New("launchd could not be asked whether its launch agent is loaded")
)

// watch is what the guards of one confirmation share: the tools to
// ask, and one look at the running processes, taken when the first
// entry is about to go and not before.
type watch struct {
	env   env.Env
	facts facts

	once    sync.Once
	running env.Snapshot
	err     error
}

// started returns the name of the application when it is running at
// the moment the run began to move things.
func (w *watch) started(ctx context.Context, owner core.App) (string, error) {
	w.once.Do(func() { w.running, w.err = w.env.Running(ctx) })

	if w.err != nil {
		return "", errNoProcessList
	}

	return w.running.AnyApp([]core.App{owner}), nil
}

// loaded asks launchd, now, whether it has the agent loaded.
func (w *watch) loaded(ctx context.Context, label string) error {
	agents, ok := w.facts.agents(ctx)
	if !ok {
		return errNoLaunchd
	}

	if _, loaded := agents[label]; loaded {
		return fmt.Errorf("launchd has its agent %s loaded: quit the application "+ //nolint:err113 // names the agent
			"or switch it off in the startup items first", label)
	}

	return nil
}

// prepare is the module's say about the items the engine accepted. An
// entry an application keeps stays when the application itself is not
// among them: taking the settings and the data of an application that
// stays is not uninstalling it. The property list of a launch agent
// stays when launchd has the agent loaded right now. Everything else
// goes under a rule with a guard, which the engine asks immediately
// before it moves the entry (see guard).
func (p plan) prepare(e env.Env, f facts, items []safedelete.Item) []safedelete.Check {
	states := p.states()
	w := &watch{env: e, facts: f}
	guard := w.guard(states)
	going := make(map[string]bool)

	for _, it := range items {
		if st := states[it.Finding.Path]; st.bundle {
			going[st.path] = true
		}
	}

	checks := make([]safedelete.Check, 0, len(items))

	for _, it := range items {
		check := safedelete.Check{Item: it}
		st, listed := states[it.Finding.Path]

		switch {
		case !listed || st.state != stateGoes || st.home == "":
			// Not an entry of an application that may go: an orphan, or
			// something the rule does not declare and the engine refuses.
		case !st.bundle && !going[st.home]:
			check.Err = errBundleStays
		case st.agent != "":
			check.Err = w.loaded(context.Background(), st.agent)
		}

		if check.Err == nil && listed && st.home != "" {
			check.Item.Rule.Guard = guard
		}

		checks = append(checks, check)
	}

	return checks
}

// guard is the core.Rule.Guard of the entries of applications: the
// engine asks it right before it moves an entry, because the
// confirmation may have been open for a while and the entries of a
// run go one after another. The application must not have started;
// the agent must not have been loaded; and what an application keeps
// goes only when the application itself, which is first, is gone.
func (w *watch) guard(states map[string]item) func(context.Context, core.Finding) error {
	return func(ctx context.Context, f core.Finding) error {
		st, listed := states[f.Path]
		if !listed {
			return nil
		}

		name, err := w.started(ctx, st.owner)
		if err != nil {
			return err
		}

		if name != "" {
			return fmt.Errorf("%s was started: quit it first", name) //nolint:err113 // names the application
		}

		if st.agent != "" {
			err := w.loaded(ctx, st.agent)
			if err != nil {
				return err
			}
		}

		if !st.bundle {
			if _, err := os.Lstat(st.home); err == nil {
				return errBundleStays
			}
		}

		return nil
	}
}
