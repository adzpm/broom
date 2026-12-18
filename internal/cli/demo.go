package cli

import (
	"github.com/adzpm/broom/internal/demo"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/modules/diskusage"
)

// recordAs gives a recording (a build with the demo tag, in a sandbox)
// the fixed disk of package demo: the masthead's VOLUME line and Disk
// usage then show the same disk on every Mac, and nothing of the Mac
// the recording is made on. In any other run it changes nothing.
func (a *App) recordAs(e env.Env) {
	if !demo.Recording(e.Sandboxed) {
		return
	}

	diskusage.VolumeOf = func(string) (diskusage.Volume, error) {
		return diskusage.Volume{
			Capacity: demo.VolumeSize, Free: demo.VolumeFree, Available: demo.VolumeFree,
			Type: "apfs", Mount: "/System/Volumes/Data",
		}, nil
	}

	if a.volume == nil {
		a.volume = demo.Volume
	}
}
