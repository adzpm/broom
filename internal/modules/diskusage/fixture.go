package diskusage

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
)

// VolumeFile is the name of the file, in the root of a sandbox, that
// holds what the tools of macOS would print about a volume there. A
// sandbox never asks the real machine: its home is not the real one,
// and the snapshots of the real disk have nothing to do with it.
const VolumeFile = "volume.json"

// volumeFixture is the content of VolumeFile: the output of each tool,
// as it would print it, for every APFS volume of the sandbox.
type volumeFixture struct {
	// Capacities is what capacityScript prints.
	Capacities *string `json:"capacities"`
	// Snapshots is what 'diskutil apfs listSnapshots -plist' prints,
	// and SystemSnapshots what it prints for the system volume, /, when
	// it is given (Snapshots otherwise).
	Snapshots       *string `json:"snapshots"`
	SystemSnapshots *string `json:"system_snapshots"`
}

// errNotInSandbox: the fixture of the sandbox has no answer.
var errNotInSandbox = errors.New("the sandbox has no answer for it")

// fixtureTools answers from the fixture of a sandbox; without one,
// nothing is known.
type fixtureTools struct {
	fx volumeFixture
}

// toolsFor picks where the answers come from: the tools of macOS on the
// real machine, the fixture file inside a sandbox.
func toolsFor(e env.Env) Tools {
	if !e.Sandboxed {
		return systemTools{}
	}

	var fx volumeFixture

	// The sandbox's own file, read like any file nobody vouches for:
	// a regular file only, and never more than a tool may print.
	if data, err := plist.ReadRegular(e.SysPath(VolumeFile), toolOutputLimit); err == nil {
		_ = json.Unmarshal(data, &fx)
	}

	return fixtureTools{fx: fx}
}

func (f fixtureTools) Capacities(context.Context, string) ([]byte, error) {
	if f.fx.Capacities == nil {
		return nil, errNotInSandbox
	}

	return []byte(*f.fx.Capacities), nil
}

func (f fixtureTools) Snapshots(_ context.Context, mount string) ([]byte, error) {
	if mount == systemMount && f.fx.SystemSnapshots != nil {
		return []byte(*f.fx.SystemSnapshots), nil
	}

	if f.fx.Snapshots == nil {
		return nil, errNotInSandbox
	}

	return []byte(*f.fx.Snapshots), nil
}
