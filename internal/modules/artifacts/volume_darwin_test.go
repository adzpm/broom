package artifacts

// A real second filesystem, from a disk image created, mounted (no
// sudo, hidden from Finder), detached and deleted inside the test's
// temporary directory.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// mountImage mounts a fresh disk image at the folder and detaches it
// when the test ends.
func mountImage(t *testing.T, e env.Env, mount string) {
	t.Helper()

	image := filepath.Join(e.Root, filepath.Base(mount)+".dmg")

	envtest.Mkdir(t, mount)

	out, err := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "create", "-size", "8m", "-fs", "HFS+",
		"-volname", "broomtest", image).CombinedOutput()
	if err != nil {
		t.Skipf("cannot create a disk image: %v: %s", err, out)
	}

	out, err = exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "attach", "-nobrowse",
		"-mountpoint", mount, image).CombinedOutput()
	if err != nil {
		t.Skipf("cannot mount a disk image: %v: %s", err, out)
	}

	t.Cleanup(func() {
		out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force", mount).CombinedOutput()
		envtest.BusyDiag(t, "cleanup", out, err, true)
		_ = os.Remove(image)
	})
}

// A project on another volume is not searched, and a node_modules that
// is a volume of its own is not offered: what is offered lies on the
// home volume.
func TestAnArtifactOnAnotherVolume(t *testing.T) {
	if testing.Short() {
		t.Skip("mounts disk images with hdiutil")
	}

	e := envtest.New(t)

	mountImage(t, e, e.HomePath("code", "external"))
	put(t, e, "code/external/app/package.json", "code/external/app/node_modules/x/index.js")

	put(t, e, "code/mounted/package.json")
	mountImage(t, e, e.HomePath("code", "mounted", "node_modules"))
	put(t, e, "code/mounted/node_modules/x/index.js")

	put(t, e, "code/local/package.json", "code/local/node_modules/x/index.js")

	res := scanHome(t, e, &fakeGit{})

	assert.Equal(t, []string{"code/local/node_modules"}, rels(e, res))

	// Handed to the engine all the same, under the rule it would get,
	// it is refused: the engine does not cross onto another volume.
	path := e.HomePath("code", "mounted", "node_modules")
	stamp, err := safedelete.Stamp(path)
	require.NoError(t, err)

	f := core.Finding{
		Module: ModuleID, RuleID: RuleDependencies, Path: path, Size: 1, Risk: core.RiskCaution,
		Disposal: core.DisposalTrash, Stamp: stamp,
	}
	rule := testModule(&fakeGit{}, opened()).RuleFor(e, f)
	require.NotEmpty(t, rule.Roots)
	require.Error(t, safedelete.New(e).Plan([]safedelete.Item{{Rule: rule, Finding: f}})[0].Err)
}
