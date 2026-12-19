package large

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// fakeLsof puts a shell script in lsof's place for the test.
func fakeLsof(t *testing.T, script string) {
	t.Helper()

	before := lsofCommand

	t.Cleanup(func() { lsofCommand = before })

	lsofCommand = func(ctx context.Context, _ []string) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/sh", "-c", script)
	}
}

// A list of open files counts only when lsof ended by itself, with
// success, in time, and printed it to the end. What a failed or stopped
// lsof printed is not the list: the files of the processes after the cut
// would count as free.
func TestTheListOfOpenFilesIsTakenWholeOrNotAtAll(t *testing.T) {
	const whole = `printf 'p1\ncQuickTime Player\nf3r\nD0x1000011\ni42\nn/Users/test/Movies/a.mov\n'`

	fakeLsof(t, whole)

	open, err := systemOpenFiles(1)(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "QuickTime Player", open[fileKey{dev: 0x1000011, ino: 42}])

	for what, script := range map[string]string{
		"cut short":           `printf 'p1\ncQuickTime Player\nf3r\nD0x1000011\ni42\nn/Users/test/Mov'`,
		"failed after output": whole + `; exit 1`,
		"failed without":      `exit 1`,
		"nothing at all":      `true`,
	} {
		fakeLsof(t, script)

		_, err := systemOpenFiles(1)(context.Background())
		require.ErrorIs(t, err, ErrNoOpenFiles, what)
	}
}

// An lsof that does not answer in time is stopped, and what it printed
// so far is not the list.
func TestAnLsofThatHangsIsNoList(t *testing.T) {
	before := commandTimeout

	t.Cleanup(func() { commandTimeout = before })

	commandTimeout = 200 * time.Millisecond

	fakeLsof(t, `printf 'p1\ncQuickTime Player\nf3r\nD0x1000011\ni42\nn/Users/test/Movies/a.mov\n'; exec /bin/sleep 30`)

	start := time.Now()
	_, err := systemOpenFiles(1)(context.Background())

	require.ErrorIs(t, err, ErrNoOpenFiles)
	assert.Less(t, time.Since(start), 10*time.Second)
}

// When the list cannot be read, the scan says so once, as a warning, and
// marks every file as possibly open, as junk does for what goes for good.
func TestTheScanWarnsWhenTheOpenFilesCannotBeRead(t *testing.T) {
	e := envtest.New(t)
	file(t, e, "Movies/a.mov", 128*kb, time.Time{})

	m := testModule()
	m.openFiles = func(env.Env) OpenFiles {
		return func(context.Context) (map[fileKey]string, error) { return nil, ErrNoOpenFiles }
	}

	var warnings []string

	opts := module.ScanOptions{Env: e, Values: map[string]string{"min-size": "100kB"},
		Warn: func(text string) { warnings = append(warnings, text) }}

	findings, err := m.Scan(context.Background(), opts, func(ui.ScanEvent) {})
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, unknownHolder, findings[0].RunningApp)
	assert.Equal(t, []string{warnOpenFilesUnknown}, warnings)
	assert.True(t, i18n.HasText(warnOpenFilesUnknown), "the warning is in the catalog")

	m = testModule()
	warnings = nil

	_, err = m.Scan(context.Background(), opts, func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, warnings, "with the list, no warning")
}
