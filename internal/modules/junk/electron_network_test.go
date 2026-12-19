package junk

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// A layout of the network service's files in a profile: where
// Network Persistent State is, and whether the marker of a finished
// migration is there.
type networkLayout struct {
	name           string
	root, inFolder bool // the file in the profile folder, in Network
	marker         bool // Network/NetworkDataMigrated
}

// The layouts a profile goes through: before the migration (every
// Chromium up to 160 on macOS), a new profile of Chromium 161 or later,
// a migration that stopped after copying (no marker: Chromium uses the
// profile folder and copies again), one that stopped before deleting
// the old files (marker: Chromium uses Network and deletes them), and
// one that finished.
var networkLayouts = []networkLayout{
	{name: "before the migration", root: true},
	{name: "a new profile", inFolder: true},
	{name: "copied, not marked", root: true, inFolder: true},
	{name: "marked, not cleaned up", root: true, inFolder: true, marker: true},
	{name: "migrated", inFolder: true, marker: true},
}

// make writes the profile files of the layout into dir, with the other
// files the migration moves.
func (l networkLayout) make(t *testing.T, dir string) {
	t.Helper()

	envtest.Write(t, filepath.Join(dir, "Preferences"), 512)

	if l.root {
		envtest.Write(t, filepath.Join(dir, markNetwork), 512)
		envtest.Write(t, filepath.Join(dir, "Cookies"), 4096)
	}

	if l.inFolder {
		for _, f := range []string{markNetwork, "Cookies", "Cookies-journal", "TransportSecurity", "Trust Tokens"} {
			envtest.Write(t, filepath.Join(dir, networkData, f), 512)
		}
	}

	if l.marker {
		envtest.Write(t, filepath.Join(dir, networkData, "NetworkDataMigrated"), 0)
	}
}

// networkApp makes an application's data folder and one partition in
// the layout, each with caches.
func networkApp(t *testing.T, e env.Env, l networkLayout) (string, string) {
	t.Helper()

	app := e.HomePath("Library", "Application Support", "App")
	l.make(t, app)
	fill(t, app, "Cache/Cache_Data", "Code Cache/js", "GPUCache", "GrShaderCache")

	part := filepath.Join(app, "Partitions", "p")
	l.make(t, part)
	fill(t, part, "Code Cache/js", "GPUCache")

	return app, part
}

// In each layout the profile and its partition are recognized, and
// what is listed is the same: the caches, never Network nor anything in
// it.
func TestElectronCachesInEveryLayoutOfTheNetworkFiles(t *testing.T) {
	for _, l := range networkLayouts {
		t.Run(l.name, func(t *testing.T) {
			e := envtest.New(t)
			networkApp(t, e, l)

			assert.ElementsMatch(t, []string{
				"App/Cache/Cache_Data", "App/Code Cache", "App/GPUCache", "App/GrShaderCache",
				"App/Partitions/p/Code Cache", "App/Partitions/p/GPUCache",
			}, labels(electronFindings(t, e)))

			for _, f := range run(t, e, config.Config{}) {
				assert.NotContains(t, f.Path, string(filepath.Separator)+networkData, "%s: %s", f.RuleID, f.Path)
			}
		})
	}
}

// The network file counts in the profile folder or in its Network
// folder, as a regular file, and nowhere else: not in a Network that is
// a link, not as a folder or a link of that name, not deeper, not in
// another folder of the profile; and the marker of a migration alone is
// no evidence.
func TestElectronCachesTheNetworkFileOnlyInItsTwoPlaces(t *testing.T) {
	e := envtest.New(t)
	as := e.HomePath("Library", "Application Support")
	outside := filepath.Join(e.Root, "outside")
	envtest.Write(t, filepath.Join(outside, "Network", markNetwork), 512)
	envtest.Write(t, filepath.Join(outside, "state"), 512)

	cases := map[string]func(dir string){
		"LinkedFolder": func(dir string) {
			envtest.Symlink(t, filepath.Join(outside, "Network"), filepath.Join(dir, networkData))
		},
		"FileIsFolder": func(dir string) {
			envtest.Mkdir(t, filepath.Join(dir, networkData, markNetwork))
		},
		"FileIsLink": func(dir string) {
			envtest.Symlink(t, filepath.Join(outside, "state"), filepath.Join(dir, networkData, markNetwork))
		},
		"OnlyTheMarker": func(dir string) {
			envtest.Write(t, filepath.Join(dir, networkData, "NetworkDataMigrated"), 0)
		},
		"Deeper": func(dir string) {
			envtest.Write(t, filepath.Join(dir, networkData, "Default", markNetwork), 512)
		},
		"ElsewhereInTheProfile": func(dir string) {
			envtest.Write(t, filepath.Join(dir, "Local Storage", markNetwork), 512)
		},
		"NetworkIsAFile": func(dir string) {
			envtest.Write(t, filepath.Join(dir, networkData), 512)
		},
		"LowerCase": func(dir string) {
			envtest.Write(t, filepath.Join(dir, "network", "network persistent state"), 512)
		},
		// The file's name right, the folder's not: on a volume that
		// ignores the letter case, a look for Network would find it.
		"LowerCaseFolder": func(dir string) {
			envtest.Write(t, filepath.Join(dir, "network", markNetwork), 512)
		},
	}

	for name, shape := range cases {
		dir := filepath.Join(as, name)
		envtest.Write(t, filepath.Join(dir, "Preferences"), 512)
		shape(dir)
		fill(t, dir, "Code Cache", "GPUCache")

		// A real profile with a partition shaped the same way.
		app := filepath.Join(as, name+"Parted")
		networkLayouts[0].make(t, app)

		part := filepath.Join(app, "Partitions", "p")
		envtest.Write(t, filepath.Join(part, "Preferences"), 512)
		shape(part)
		fill(t, part, "Code Cache")
	}

	assert.Empty(t, labels(electronFindings(t, e)), "no folder, no partition of these is a profile")
}

// Preferences counts in the profile folder only, where Chromium and
// Electron write it: not in Network, beside the network file.
func TestElectronCachesPreferencesOnlyInTheProfileFolder(t *testing.T) {
	e := envtest.New(t)
	as := e.HomePath("Library", "Application Support")

	shape := func(dir string) {
		envtest.Write(t, filepath.Join(dir, networkData, "Preferences"), 512)
		envtest.Write(t, filepath.Join(dir, networkData, markNetwork), 512)
		envtest.Write(t, filepath.Join(dir, networkData, "NetworkDataMigrated"), 0)
		fill(t, dir, "Code Cache", "GPUCache")
	}

	shape(filepath.Join(as, "App"))

	app := filepath.Join(as, "Parted")
	networkLayouts[0].make(t, app)
	shape(filepath.Join(app, "Partitions", "p"))

	assert.Empty(t, labels(electronFindings(t, e)))
}

// The guard looks again at the evidence in its two places right before
// removal: with the network file gone from where it was, the entry is
// refused and stays; with it still in one of the two places (a
// migration that cleaned up the old file meanwhile), it goes.
func TestElectronCachesTheGuardInEveryLayout(t *testing.T) {
	for _, l := range networkLayouts {
		t.Run(l.name, func(t *testing.T) {
			e := envtest.New(t)
			app, part := networkApp(t, e, l)

			findings := electronFindings(t, e)
			cache := find(t, findings, ruleElectron, "App/Code Cache")
			inPart := find(t, findings, ruleElectron, "App/Partitions/p/Code Cache")

			// The migration finishes between the scan and the removal:
			// the old file goes. Where it was also copied, the profile is
			// still one.
			if l.root && l.inFolder {
				for _, dir := range []string{app, part} {
					require.NoError(t, os.Remove(filepath.Join(dir, markNetwork)))
				}
			}

			// With the evidence in place, the guard lets a cache of the
			// data folder and one of the partition go.
			for _, label := range []string{"App/GPUCache", "App/Partitions/p/GPUCache"} {
				f := find(t, findings, ruleElectron, label)

				r := executeOne(t, e, f)
				require.NoError(t, r.Err, label)
				assert.Equal(t, safedelete.OutcomeRemoved, r.Outcome, label)
				assert.False(t, envtest.Exists(t, f.Path), "%s is gone", label)
			}

			// The evidence goes from every place it was.
			for _, dir := range []string{app, part} {
				_ = os.Remove(filepath.Join(dir, markNetwork))
				_ = os.Remove(filepath.Join(dir, networkData, markNetwork))
			}

			for _, f := range []core.Finding{cache, inPart} {
				r := executeOne(t, e, f)
				require.ErrorIs(t, r.Err, safedelete.ErrGuard, f.Path)
				assert.True(t, envtest.Exists(t, f.Path), "%s stays", f.Path)
			}
		})
	}
}
