package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// scopedStub reports two files and narrows its rule to the first only.
type scopedStub struct {
	files  []string
	values *map[string]string
}

func (scopedStub) Info() module.Info           { return module.Info{ID: "stub", Title: "Stub"} }
func (scopedStub) Screen(ui.Deps) ui.Screen    { return nil }
func (s scopedStub) Rules(env.Env) []core.Rule { return []core.Rule{s.rule()} }

func (scopedStub) Settings() []module.Setting {
	return []module.Setting{{Name: "min-size", Usage: "smallest", Default: "1 MB"}}
}

func (s scopedStub) Scan(_ context.Context, opts module.ScanOptions, _ func(ui.ScanEvent)) ([]core.Finding, error) {
	*s.values = opts.Values

	out := make([]core.Finding, 0, len(s.files))

	for _, path := range s.files {
		stamp, err := safedelete.Stamp(path)
		if err != nil {
			return nil, err
		}

		out = append(out, core.Finding{
			Module: "stub", RuleID: "stub-files", Path: path, Size: 10, Risk: core.RiskCaution,
			Disposal: core.DisposalTrash, Stamp: stamp,
		})
	}

	return out, nil
}

func (s scopedStub) RuleFor(_ env.Env, f core.Finding) core.Rule {
	r := s.rule()
	if f.Path == s.files[0] {
		r.Roots = []core.Root{{Path: filepath.Dir(f.Path), Entries: []string{filepath.Base(f.Path)}}}
	}

	return r
}

func (scopedStub) rule() core.Rule {
	return core.Rule{
		ID: "stub-files", Title: "Files", Category: "Stub", Risk: core.RiskCaution, Caution: "yours",
		Disposal: core.DisposalTrash,
	}
}

// plainStub takes no settings.
type plainStub struct{ scopedStub }

func (plainStub) Info() module.Info { return module.Info{ID: "plain", Title: "Plain"} }

func (plainStub) Settings() {}

func runWith(t *testing.T, e env.Env, modules []module.Module, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	root := New(WithEnv(e), WithOutput(&out), WithInput(strings.NewReader(""), false),
		WithModules(modules...)).Root()
	root.ErrWriter = &out

	err := root.Run(context.Background(), append([]string{"broom"}, args...))

	return out.String(), err
}

func TestModuleSettingsReachTheScan(t *testing.T) {
	e := envtest.New(t)

	var values map[string]string

	stub := scopedStub{files: nil, values: &values}

	_, err := runWith(t, e, []module.Module{stub}, "scan", "--module", "stub", "--min-size", "5MB")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"min-size": "5MB"}, values)

	_, err = runWith(t, e, []module.Module{stub}, "scan", "--module", "stub")
	require.NoError(t, err)
	assert.Empty(t, values, "nothing given, the module's defaults apply")

	plain := plainStub{scopedStub{values: &values}}

	_, err = runWith(t, e, []module.Module{stub, plain}, "clean", "--module", "plain", "--min-size", "5MB")
	require.ErrorIs(t, err, ErrNotASetting)

	out, err := runWith(t, e, []module.Module{stub}, "clean", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "--min-size string")
	assert.Contains(t, out, "smallest (module stub) (default: 1 MB)")
}

func TestScopedRulesComeFromTheModule(t *testing.T) {
	e := envtest.New(t)

	first := e.HomePath("Documents", "a.bin")
	second := e.HomePath("Documents", "b.bin")

	envtest.Write(t, first, 100)
	envtest.Write(t, second, 100)

	var values map[string]string

	stub := scopedStub{files: []string{first, second}, values: &values}

	out, err := runWith(t, e, []module.Module{stub}, "clean", "--module", "stub", "--rule", "stub-files", "--yes")
	require.NoError(t, err, out)
	assert.Regexp(t, `trashed .* ~/Documents/a\.bin`, out)
	assert.Regexp(t, `leave alone .* ~/Documents/b\.bin  \[path is outside the roots`, out,
		"the rule the module narrowed covers the first only")
	assert.NoFileExists(t, first)
	assert.FileExists(t, second)
}
