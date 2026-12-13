package safedelete

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

var errKeeperGone = errors.New("the copy that stays is gone")

func TestGuardHoldsAnEntryBack(t *testing.T) {
	f := newFixture(t)

	kept, gone := filepath.Join(f.root, "kept"), filepath.Join(f.root, "gone")
	envtest.Write(t, kept, 10)
	envtest.Write(t, gone, 10)

	var asked []string

	rule := f.rule
	rule.Guard = func(_ context.Context, finding core.Finding) error {
		asked = append(asked, finding.Path)

		if finding.Path == kept {
			return errKeeperGone
		}

		return nil
	}

	items := []Item{
		f.itemFor(rule, kept, core.DisposalPermanent),
		f.itemFor(rule, gone, core.DisposalPermanent),
	}

	// A dry run does not ask the guard: it would read whole files.
	for _, check := range f.engine.Plan(items) {
		require.NoError(t, check.Err)
	}

	assert.Empty(t, asked)

	results := f.run(items...)

	assert.Equal(t, []string{kept, gone}, asked)

	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrGuard)
	require.ErrorIs(t, results[0].Err, errKeeperGone)
	assert.Equal(t, "the copy that stays is gone", Explain(results[0].Err))
	assert.FileExists(t, kept)

	assert.Equal(t, OutcomeRemoved, results[1].Outcome)
	assert.NoFileExists(t, gone)

	// The log says what was held back and why, and that it was never
	// started on.
	records := f.logRecords()
	require.Len(t, records, 2)
	assert.Equal(t, string(OutcomeRefused), records[0].Result)
	assert.Contains(t, records[0].Error, "the copy that stays is gone")
}

func TestGuardIsNotAskedAboutWhatTheEngineRefuses(t *testing.T) {
	f := newFixture(t)

	asked := false

	rule := f.rule
	rule.Guard = func(context.Context, core.Finding) error {
		asked = true

		return nil
	}

	results := f.run(f.itemFor(rule, filepath.Join(f.outside, "precious.txt"), core.DisposalPermanent))

	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrOutsideRoot)
	assert.False(t, asked, "the guard cannot override a refusal, and is not consulted after one")
	f.preciousIntact()
}

func TestGuardThatIsCanceledLeavesTheEntry(t *testing.T) {
	f := newFixture(t)

	file := filepath.Join(f.root, "file")
	envtest.Write(t, file, 10)

	ctx, cancel := context.WithCancel(context.Background())

	rule := f.rule
	rule.Guard = func(ctx context.Context, _ core.Finding) error {
		cancel() // the user stops the run while the guard is reading

		return ctx.Err()
	}

	results, err := f.engine.Execute(ctx, []Item{f.itemFor(rule, file, core.DisposalPermanent)}, nil)
	require.NoError(t, err)
	assert.Equal(t, OutcomeCanceled, results[0].Outcome)
	assert.FileExists(t, file)
}

func TestGuardRunsBeforeAMoveToTheTrash(t *testing.T) {
	f := newFixture(t)

	file := filepath.Join(f.root, "file")
	envtest.Write(t, file, 10)

	rule := f.rule
	rule.Disposal = core.DisposalTrash
	rule.Guard = func(context.Context, core.Finding) error { return errKeeperGone }

	results := f.run(f.itemFor(rule, file, core.DisposalTrash))

	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	assert.Empty(t, results[0].TrashPath)
	assert.FileExists(t, file)
	assert.False(t, envtest.Exists(t, filepath.Join(f.env.TrashDir(), "file")))
}

// A guard takes as long as it takes. Whatever happens to the entry
// meanwhile, the engine moves the entry it validated or nothing: the
// identity is checked again after the guard has answered.
func TestEntryReplacedWhileTheGuardRunsIsNotTouched(t *testing.T) {
	for _, disposal := range []core.Disposal{core.DisposalPermanent, core.DisposalTrash} {
		f := newFixture(t)

		file := filepath.Join(f.root, "file")
		envtest.Write(t, file, 10)

		rule := f.rule
		rule.Guard = func(context.Context, core.Finding) error {
			// What an editor does when it saves: write next to the
			// file, then rename over it.
			envtest.Write(t, file+".new", 20)
			require.NoError(t, os.Rename(file+".new", file))

			return nil
		}

		results := f.run(f.itemFor(rule, file, disposal))

		assert.Equal(t, OutcomeRefused, results[0].Outcome)
		require.ErrorIs(t, results[0].Err, ErrChanged)
		assert.Empty(t, results[0].TrashPath)

		info, err := os.Stat(file)
		require.NoError(t, err, "the file saved over the entry is still in its folder")
		assert.Equal(t, int64(20), info.Size())
		assert.False(t, envtest.Exists(t, f.env.TrashDir()))

		// Nothing was started on: the log has the refusal only.
		records := f.logRecords()
		require.Len(t, records, 1)
		assert.Equal(t, string(OutcomeRefused), records[0].Result)
	}
}

func TestEntryRemovedWhileTheGuardRunsIsSkipped(t *testing.T) {
	f := newFixture(t)

	file := filepath.Join(f.root, "file")
	envtest.Write(t, file, 10)

	rule := f.rule
	rule.Guard = func(context.Context, core.Finding) error {
		require.NoError(t, os.Remove(file))

		return nil
	}

	results := f.run(f.itemFor(rule, file, core.DisposalPermanent))

	assert.Equal(t, OutcomeSkipped, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrVanished)
}
