package cli

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// explicitStub never chooses for the user. Its findings: a file it can
// take, one in use, one it could not read, and one its RuleFor refuses.
type explicitStub struct {
	scopedStub

	inUse, unreadable string
}

func (explicitStub) Info() module.Info {
	return module.Info{ID: "explicit", Title: "Explicit", Explicit: true}
}

func (s explicitStub) Scan(
	ctx context.Context, opts module.ScanOptions, emit func(ui.ScanEvent),
) ([]core.Finding, error) {
	findings, err := s.scopedStub.Scan(ctx, opts, emit)
	if err != nil {
		return nil, err
	}

	for i := range findings {
		switch findings[i].Path {
		case s.inUse:
			findings[i].RunningApp = "Preview"
		case s.unreadable:
			findings[i].Access = core.AccessNone
		}
	}

	return findings, nil
}

func explicitFixture(t *testing.T) (env.Env, explicitStub) {
	t.Helper()

	e := envtest.New(t)
	files := []string{
		e.HomePath("Documents", "a.bin"), e.HomePath("Documents", "b.bin"),
		e.HomePath("Documents", "open.bin"), e.HomePath("Documents", "locked.bin"),
	}

	for _, f := range files {
		envtest.Write(t, f, 100)
	}

	var values map[string]string

	stub := explicitStub{inUse: files[2], unreadable: files[3]}
	stub.files, stub.values = files, &values

	return e, stub
}

// RuleFor of the stub covers the first file only; give the in-use one
// a rule too, so that only --include-running decides about it.
func (s explicitStub) RuleFor(e env.Env, f core.Finding) core.Rule {
	if f.Path == s.inUse {
		r := s.rule()
		r.Roots = []core.Root{{Path: e.HomePath("Documents"), Entries: []string{"open.bin"}}}

		return r
	}

	return s.scopedStub.RuleFor(e, f)
}

func TestExplicitModulesTakeOnlyNamedPaths(t *testing.T) {
	e, stub := explicitFixture(t)
	modules := []module.Module{stub}
	a, b, open, locked := stub.files[0], stub.files[1], stub.files[2], stub.files[3]

	clean := func(args ...string) (string, error) {
		return runWith(t, e, modules, append([]string{"clean", "--module", "explicit"}, args...)...)
	}

	for _, args := range [][]string{{"--yes"}, {"--rule", "stub-files", "--yes"}, {"--dry-run"}} {
		out, err := clean(args...)
		require.ErrorIs(t, err, ErrNeedPaths, args)
		assert.Contains(t, out, "never chooses for you")
	}

	cases := map[string]string{
		open:   "in use by Preview; add --include-running to take it anyway",
		locked: "could not be read",
	}
	for path, reason := range cases {
		out, err := clean("--path", a, "--path", path, "--yes")
		require.ErrorIs(t, err, ErrPathsRefused, path)
		assert.Contains(t, out, "["+reason+"]")
		assert.FileExists(t, a, "nothing goes when one named path is refused")
	}

	// What the engine refuses (here: outside the rule the module
	// narrowed) stops the whole run as well.
	out, err := clean("--path", a, "--path", b, "--yes")
	require.ErrorIs(t, err, ErrPathsRefused)
	assert.Contains(t, out, "leave alone")
	assert.FileExists(t, a)
	assert.FileExists(t, b)

	// The scan says how to clean.
	out, err = runWith(t, e, modules, "scan", "--module", "explicit")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing is chosen for you")

	out, err = clean("--path", a, "--path", open, "--include-running", "--yes")
	require.NoError(t, err, out)
	assert.NoFileExists(t, a)
	assert.NoFileExists(t, open)
	assert.FileExists(t, b)
	assert.FileExists(t, locked)
}

func TestPathIsOnlyForExplicitModules(t *testing.T) {
	e, stub := explicitFixture(t)

	_, err := runWith(t, e, []module.Module{stub.scopedStub}, "clean", "--module", "stub", "--path", stub.files[0],
		"--dry-run")
	require.ErrorIs(t, err, ErrPathNotHere)
}

// One path inside another is told by what the folders are, not only
// by how the paths are written: a folder reached under a second
// spelling still holds what is in it.
func TestWithinComparesFoldersNotOnlySpellings(t *testing.T) {
	e := envtest.New(t)

	folder := e.HomePath("Projects", "Caf\u00e9")        // é as one character
	typed := e.HomePath("Projects", "Cafe\u0301")        // e, then the accent
	file := e.HomePath("Projects", "Caf\u00e9", "a.txt") // as the disk has it
	other := e.HomePath("Projects", "Other", "b.txt")

	envtest.Write(t, file, 100)
	envtest.Write(t, other, 100)

	finding := func(path string) core.Finding { return core.Finding{Path: path} }

	assert.True(t, within(finding(file), finding(folder)), "by spelling")
	assert.False(t, within(finding(folder), finding(file)), "a file holds nothing")
	assert.False(t, within(finding(other), finding(folder)))
	assert.False(t, within(finding(folder), finding(folder)), "a folder is not inside itself")
	assert.False(t, within(finding(file), finding(e.HomePath("Projects", "Gone"))), "what is not there holds nothing")

	// A link to the folder is not the folder: what is named through the
	// folder is not inside the link.
	envtest.Symlink(t, folder, e.HomePath("shortcut"))
	assert.False(t, within(finding(file), finding(e.HomePath("shortcut"))))

	if !envtest.Exists(t, filepath.Join(typed, "a.txt")) {
		t.Skip("this volume takes the two spellings for two names")
	}

	assert.True(t, within(finding(filepath.Join(typed, "a.txt")), finding(folder)), "the file through the other spelling")
	assert.True(t, within(finding(file), finding(typed)), "the folder through the other spelling")
	assert.False(t, within(finding(other), finding(typed)))
}

// scanCounter is an explicit module that counts its scans.
type scanCounter struct {
	explicitStub

	scans *int
}

func (s scanCounter) Scan(
	ctx context.Context, opts module.ScanOptions, emit func(ui.ScanEvent),
) ([]core.Finding, error) {
	*s.scans++

	return s.explicitStub.Scan(ctx, opts, emit)
}

// From the integration review of main: 'clean' for a module that
// takes only named paths ran the whole scan first and refused
// afterwards. For the duplicate finder that is minutes of reading the
// disk for an error message. Without --path nothing is scanned.
func TestCleanWithoutAPathDoesNotScan(t *testing.T) {
	e, stub := explicitFixture(t)

	scans := 0
	modules := []module.Module{scanCounter{explicitStub: stub, scans: &scans}}

	for _, args := range [][]string{{"--yes"}, {"--dry-run"}, {"--rule", "stub-files", "--yes"}, {"--include-running"}} {
		out, err := runWith(t, e, modules, append([]string{"clean", "--module", "explicit"}, args...)...)
		require.ErrorIs(t, err, ErrNeedPaths, args)
		assert.Contains(t, out, "never chooses for you", args)
		assert.Contains(t, out, "Configuration:", "%v: the configuration in use is still named", args)
	}

	assert.Zero(t, scans, "nothing was scanned for a command that takes nothing")

	// A rule that does not exist is still the first thing said.
	_, err := runWith(t, e, modules, "clean", "--module", "explicit", "--rule", "no-such-rule", "--yes")
	require.ErrorIs(t, err, ErrUnknownRule)
	assert.Zero(t, scans)

	// With a path the scan runs, once.
	_, err = runWith(t, e, modules, "clean", "--module", "explicit", "--dry-run", "--path", stub.files[0])
	require.NoError(t, err)
	assert.Equal(t, 1, scans)
}
