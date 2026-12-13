package safedelete

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The files allowed to run a program may run only the programs named
// for them, by a constant that holds an absolute path.
func TestAllowedFilesRunOnlyTheirPrograms(t *testing.T) {
	sources := map[string]string{
		"a literal program": `package x
import ("context"; "os/exec")
func f(ctx context.Context, p string) error { return exec.CommandContext(ctx, "/bin/rm", "-rf", p).Run() }`,
		"a variable": `package x
import "os/exec"
var rm = "/bin/rm"
func f(p string) error { return exec.Command(rm, p).Run() }`,
		"an allowed name that is not an absolute path": `package x
import "os/exec"
const lsofPath = "rm"
const psPath = "rm"
func f(p string) error { _ = exec.Command(psPath, p).Run(); return exec.Command(lsofPath, p).Run() }`,
		"an allowed name that holds another program": `package x
import "os/exec"
const lsofPath = "/bin/rm"
const psPath = "/bin/rm"
func f(p string) error { _ = exec.Command(psPath, p).Run(); return exec.Command(lsofPath, p).Run() }`,
		"the function as a value": `package x
import "os/exec"
var run = exec.Command`,
	}

	for rel := range allowed {
		for name, source := range sources {
			t.Run(rel+"/"+name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "x.go")
				require.NoError(t, os.WriteFile(path, []byte(source), 0o600))

				assert.NotEmpty(t, violations(t, path, rel))
			})
		}
	}

	// What the allowed files do is fine.
	ok := `package x
import ("context"; "os/exec")
const lsofPath = "/usr/sbin/lsof"
const psPath = "/bin/ps"
func f(ctx context.Context) { _ = exec.CommandContext(ctx, lsofPath, "-n"); _ = exec.Command(psPath) }`

	path := filepath.Join(t.TempDir(), "ok.go")
	require.NoError(t, os.WriteFile(path, []byte(ok), 0o600))

	good := `package x
import ("context"; "os/exec")
const lsofPath = "/usr/sbin/lsof"
func f(ctx context.Context) { _ = exec.CommandContext(ctx, lsofPath, "-n") }`

	goodPath := filepath.Join(t.TempDir(), "good.go")
	require.NoError(t, os.WriteFile(goodPath, []byte(good), 0o600))
	assert.Empty(t, violations(t, goodPath, "internal/modules/large/commands.go"))

	assert.NotEmpty(t, violations(t, path, "internal/env/procs.go"), "lsof is not one of procs.go's programs")
	assert.NotEmpty(t, violations(t, path, "internal/modules/large/commands.go"), "ps is not one of commands.go's")
}
