package updates

import (
	"runtime"
	"strings"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
)

// machine is what a feed's requirements are held against: the version
// of macOS and the processor. An empty field is unknown, and nothing
// is held against an update for it.
type machine struct {
	system string
	arch   string
}

// What reading the file macOS keeps its version in may cost.
const (
	maxSystemPlist  = 64 << 10
	maxSystemDepth  = 4
	maxSystemValues = 200
)

// thisMachine reads the version of macOS from the system volume and
// the processor from the running program (under Rosetta it is the Mac's
// Apple silicon all the same). A sandbox says what it is in its own
// file, so that the same sandbox gives the same answers on every Mac.
func thisMachine(e env.Env, fixture *sandboxFile) machine {
	if fixture != nil {
		return machine{system: fixture.Machine.System, arch: fixture.Machine.Arch}
	}

	m := machine{arch: runtime.GOARCH}
	if m.arch == "amd64" {
		m.arch = "x86_64"
		if translated() {
			m.arch = "arm64"
		}
	}

	data, err := plist.ReadRegular(e.SysPath("System", "Library", "CoreServices", "SystemVersion.plist"), maxSystemPlist)
	if err != nil {
		return m
	}

	dict, err := plist.DecodeDict(data, plist.Limits{Size: maxSystemPlist, Depth: maxSystemDepth, Nodes: maxSystemValues})
	if err != nil {
		return m
	}

	if v, ok := dict["ProductVersion"].(string); ok && numbered(v) && len(v) < 32 {
		m.system = strings.TrimSpace(v)
	}

	return m
}
