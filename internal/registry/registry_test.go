package registry

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

type stub struct{ info module.Info }

func (s stub) Info() module.Info       { return s.info }
func (stub) Rules(env.Env) []core.Rule { return nil }
func (stub) Screen(ui.Deps) ui.Screen  { return nil }

func (stub) Scan(context.Context, module.ScanOptions, func(ui.ScanEvent)) ([]core.Finding, error) {
	return nil, nil
}

func TestJunkIsRegistered(t *testing.T) {
	m, ok := Find("junk")
	require.True(t, ok)
	assert.Equal(t, "junk", m.Info().ID)

	_, ok = Find("nope")
	assert.False(t, ok)
}

func TestModulesAreOrdered(t *testing.T) {
	saved := factories

	t.Cleanup(func() { factories = saved })

	// Only stubs: the test is about the ordering, not about which
	// modules exist.
	factories = nil

	for _, info := range []module.Info{
		{ID: "junk", Order: 10},
		{ID: "late", Order: 90},
		{ID: "b-tie", Order: 50},
		{ID: "a-tie", Order: 50},
		{ID: "early", Order: 1},
	} {
		Register(func() module.Module { return stub{info: info} })
	}

	// Whatever else is registered, these come in this order.
	want := []string{"early", "junk", "a-tie", "b-tie", "late"}

	var ids []string

	for _, m := range Modules() {
		if id := m.Info().ID; slices.Contains(want, id) {
			ids = append(ids, id)
		}
	}

	assert.Equal(t, want, ids)
}

func TestStartupIsRegistered(t *testing.T) {
	m, ok := Find("startup")
	require.True(t, ok)
	assert.Equal(t, 50, m.Info().Order)
}

func TestRuleIDsAreUniqueAcrossModules(t *testing.T) {
	e := envtest.New(t)
	seen := make(map[string]string)

	for _, m := range Modules() {
		for _, r := range m.Rules(e) {
			owner, dup := seen[r.ID]
			assert.False(t, dup, "rule %q is declared by both %s and %s", r.ID, owner, m.Info().ID)

			seen[r.ID] = m.Info().ID
		}
	}
}
