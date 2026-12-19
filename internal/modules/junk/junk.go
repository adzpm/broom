// Package junk is the junk cleanup module: caches, logs, the Trash,
// browser data and leftovers of developer tools. Everything it removes
// regenerates or is explicitly marked with what the user loses.
package junk

import (
	"context"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// Module is the junk cleanup module.
type Module struct{}

// New returns the junk cleanup module.
func New() module.Module { return Module{} }

// Info identifies the module.
func (Module) Info() module.Info {
	const order = 10

	return module.Info{
		ID:          ModuleID,
		Title:       "Junk cleanup",
		Description: "Caches, logs, Trash, browser data and developer leftovers",
		Order:       order,
	}
}

// Rules lists the junk rules.
func (Module) Rules(e env.Env) []core.Rule {
	all := specs(e)
	rules := make([]core.Rule, 0, len(all))

	for i := range all {
		rules = append(rules, all[i].Rule)
	}

	return rules
}

// PathRules lists the rules none of whose entries is taken by naming
// the rule: each model, each installer, each entry of ~/.cache, each
// Docker image and each simulator device is a judgment of its own,
// taken only when named with --path. Ollama's folder, simulator
// runtimes, stopped containers and unused volumes are listed only, and
// are taken neither way.
func (Module) PathRules() []string {
	return append([]string{
		ruleInstallers, "dot-cache", ruleDockerImages, ruleSimUnavailable, ruleSimDevices,
		ruleSimRuntimes, ruleDockerContainers, ruleDockerVolumes,
	}, modelRules...)
}

// Scan looks for junk.
func (Module) Scan(
	ctx context.Context, opts module.ScanOptions, emit func(ui.ScanEvent),
) ([]core.Finding, error) {
	return scan(ctx, opts.Env, opts.Config, emit, opts.Warn)
}

// Screen builds the junk view: the standard cleanup flow.
func (m Module) Screen(deps ui.Deps) ui.Screen {
	return ui.NewFlow(ui.FlowConfig{
		Title: m.Info().Title,
		Rules: m.Rules(deps.Env),
		Scan: func(ctx context.Context, emit func(ui.ScanEvent)) ([]core.Finding, error) {
			return scan(ctx, deps.Env, deps.Config, emit, nil)
		},
		InUse: inUse(deps.Env),
	}, deps)
}
