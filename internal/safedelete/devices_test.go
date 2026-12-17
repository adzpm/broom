package safedelete

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

const testUDID = "5B1E8C34-9A6D-4F27-8C05-3D7A2E9B6F10"

// deviceRule is the rule of simulator devices as the junk module
// declares it.
func deviceRule(f *fixture) core.Rule {
	return core.Rule{
		ID: "simulator-devices", Disposal: core.DisposalTrash, Risk: core.RiskCaution, SimulatorDevices: true,
		Roots: []core.Root{{
			Path:    f.env.HomePath(devicesPath...),
			Entries: []string{"????????-????-????-????-????????????"},
		}},
	}
}

// usedDevice makes the folder of a device that ran: the stores iOS
// makes in it, and what an app keeps.
func usedDevice(t *testing.T, f *fixture, udid string) string {
	t.Helper()

	device := f.env.HomePath(append(devicesPath, udid)...)
	envtest.Write(t, filepath.Join(device, "device.plist"), 512)
	envtest.Write(t, filepath.Join(device, "data", ".DocumentRevisions-V100", "db-V1", "db.sqlite"), 4096)
	envtest.Write(t, filepath.Join(device, "data", "Library", "Photos", "Libraries", "Syndication.photoslibrary",
		"database", "Photos.sqlite"), 4096)
	envtest.Write(t, filepath.Join(device, "data", "Library", "Keychains", "keychain-2-debug.db"), 4096)
	envtest.Write(t, filepath.Join(device, "data", "Containers", "Data", "Application", "A", "Documents", "note.txt"), 64)

	return device
}

func deviceFixture(t *testing.T) *fixture {
	t.Helper()

	f := newFixture(t)
	envtest.Mkdir(t, f.env.HomePath(".Trash"))

	return f
}

// A device that ran goes to the Trash with the simulated system's own
// stores: the two exceptions, and nothing else.
func TestAUsedDeviceGoesWithItsOwnStores(t *testing.T) {
	f := deviceFixture(t)
	device := usedDevice(t, f, testUDID)
	it := f.itemFor(deviceRule(f), device, core.DisposalTrash)

	require.NoError(t, f.engine.Plan([]Item{it})[0].Err)

	results := f.run(it)
	assert.Equal(t, OutcomeTrashed, results[0].Outcome, "%v", results[0].Err)
	assert.DirExists(t, filepath.Join(results[0].TrashPath, "data", ".DocumentRevisions-V100"))
}

func TestTheExceptionsHoldOnlyWhereTheyAreDeclared(t *testing.T) {
	cases := map[string]func(t *testing.T, f *fixture, device string){
		"a store deeper in the device": func(t *testing.T, _ *fixture, device string) {
			t.Helper()

			envtest.Mkdir(t, filepath.Join(device, "data", "Containers", ".DocumentRevisions-V100"))
		},
		"a store directly in the device folder": func(t *testing.T, _ *fixture, device string) {
			t.Helper()

			envtest.Mkdir(t, filepath.Join(device, ".Spotlight-V100"))
		},
		"a photo library deeper than Libraries": func(t *testing.T, _ *fixture, device string) {
			t.Helper()

			envtest.Mkdir(t, filepath.Join(device, "data", "Library", "Photos", "Libraries", "x", "Deep.photoslibrary"))
		},
		"a photo library elsewhere in the device": func(t *testing.T, _ *fixture, device string) {
			t.Helper()

			envtest.Mkdir(t, filepath.Join(device, "data", "Media", "Other.photoslibrary"))
		},
		"another protected kind of package": func(t *testing.T, _ *fixture, device string) {
			t.Helper()

			envtest.Mkdir(t, filepath.Join(device, "data", "Library", "Photos", "Libraries", "Music.musiclibrary"))
		},
		"a store that is a symbolic link": func(t *testing.T, f *fixture, device string) {
			t.Helper()

			store := filepath.Join(device, "data", ".DocumentRevisions-V100")
			require.NoError(t, os.RemoveAll(store))
			envtest.Symlink(t, f.outside, store)
		},
		"a store that is a file": func(t *testing.T, _ *fixture, device string) {
			t.Helper()

			store := filepath.Join(device, "data", ".fseventsd")
			envtest.Write(t, store, 64)
		},
	}

	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			f := deviceFixture(t)
			device := usedDevice(t, f, testUDID)
			setup(t, f, device)

			it := f.itemFor(deviceRule(f), device, core.DisposalTrash)

			require.ErrorIs(t, f.engine.Plan([]Item{it})[0].Err, ErrProtected)

			results := f.run(it)
			require.ErrorIs(t, results[0].Err, ErrProtected)
			assert.DirExists(t, device)
			f.preciousIntact()
		})
	}
}

// The exceptions are the rule of simulator devices moving a whole
// device folder of the device set, and nothing else.
func TestTheExceptionsAreForWholeDevicesOfTheDeviceSetOnly(t *testing.T) {
	t.Run("a folder not shaped like a UDID", func(t *testing.T) {
		f := deviceFixture(t)
		device := usedDevice(t, f, "zzzzzzzz-zzzz-zzzz-zzzz-zzzzzzzzzzzz")

		require.ErrorIs(t, f.engine.Plan([]Item{f.itemFor(deviceRule(f), device, core.DisposalTrash)})[0].Err,
			ErrProtected)
	})

	t.Run("a rule that is not about devices", func(t *testing.T) {
		f := deviceFixture(t)
		device := usedDevice(t, f, testUDID)
		rule := deviceRule(f)
		rule.SimulatorDevices = false

		require.ErrorIs(t, f.engine.Plan([]Item{f.itemFor(rule, device, core.DisposalTrash)})[0].Err, ErrProtected)
	})

	t.Run("another module's rule over the whole home", func(t *testing.T) {
		f := deviceFixture(t)
		device := usedDevice(t, f, testUDID)
		rule := core.Rule{ID: "diskusage-trash", Disposal: core.DisposalTrash, Roots: []core.Root{{Path: f.env.Home}}}

		require.ErrorIs(t, f.engine.Plan([]Item{f.itemFor(rule, device, core.DisposalTrash)})[0].Err, ErrProtected)
	})

	t.Run("a device rule anywhere but the device set", func(t *testing.T) {
		f := deviceFixture(t)
		elsewhere := f.env.HomePath("Projects", testUDID)
		envtest.Write(t, filepath.Join(elsewhere, "data", ".DocumentRevisions-V100", "db"), 64)

		rule := deviceRule(f)
		rule.Roots = []core.Root{{Path: f.env.HomePath("Projects"), Entries: []string{"*"}}}

		require.ErrorIs(t, f.engine.Plan([]Item{f.itemFor(rule, elsewhere, core.DisposalTrash)})[0].Err, ErrProtected)
	})

	t.Run("the stores at the home root", func(t *testing.T) {
		f := deviceFixture(t)
		store := f.env.HomePath(".DocumentRevisions-V100")
		envtest.Write(t, filepath.Join(store, "db"), 64)

		rule := core.Rule{ID: "home", Disposal: core.DisposalTrash, SimulatorDevices: true,
			Roots: []core.Root{{Path: f.env.Home, Entries: []string{"*"}}}}

		require.ErrorIs(t, f.engine.Plan([]Item{f.itemFor(rule, store, core.DisposalTrash)})[0].Err, ErrProtected)
	})

	t.Run("the device set itself", func(t *testing.T) {
		f := deviceFixture(t)
		usedDevice(t, f, testUDID)

		devices := f.env.HomePath(devicesPath...)
		require.Error(t, f.engine.Plan([]Item{f.itemFor(deviceRule(f), devices, core.DisposalTrash)})[0].Err)
		assert.DirExists(t, devices)
	})

	t.Run("something inside a device", func(t *testing.T) {
		f := deviceFixture(t)
		device := usedDevice(t, f, testUDID)

		require.ErrorIs(t, f.engine.Plan([]Item{f.itemFor(deviceRule(f), filepath.Join(device, "data"),
			core.DisposalTrash)})[0].Err, ErrNotDeclared)
	})

	t.Run("removed for good", func(t *testing.T) {
		f := deviceFixture(t)
		device := usedDevice(t, f, testUDID)
		rule := deviceRule(f)
		rule.Disposal = core.DisposalPermanent

		results := f.run(f.itemFor(rule, device, core.DisposalPermanent))
		assert.NotEqual(t, OutcomeRemoved, results[0].Outcome, "the stores stay when nothing moves to the Trash")
		assert.DirExists(t, filepath.Join(device, "data", ".DocumentRevisions-V100"))
	})

	for _, link := range []string{"CoreSimulator", "Devices", testUDID} {
		t.Run("a symbolic link at "+link, func(t *testing.T) {
			f := deviceFixture(t)
			usedDevice(t, f, testUDID)

			// The folder moves aside and a link takes its place.
			path := f.env.HomePath("Library", "Developer", "CoreSimulator")

			switch link {
			case "Devices":
				path = filepath.Join(path, "Devices")
			case testUDID:
				path = filepath.Join(path, "Devices", testUDID)
			}

			moved := path + ".real"
			require.NoError(t, os.Rename(path, moved))
			envtest.Symlink(t, moved, path)

			device := f.env.HomePath(append(devicesPath, testUDID)...)
			item := f.itemFor(deviceRule(f), device, core.DisposalTrash)
			store := filepath.Join(moved, "data", ".DocumentRevisions-V100")

			if link == testUDID {
				// A device folder that is a link goes as a link, as every
				// link does: what it points at is never visited, and the
				// exceptions are never asked (the scan does not list it).
				f.run(item)
				assert.DirExists(t, store)

				return
			}

			require.ErrorIs(t, f.engine.Plan([]Item{item})[0].Err, ErrSymlinkInPath)

			results := f.run(item)
			assert.NotEqual(t, OutcomeTrashed, results[0].Outcome)
			assert.DirExists(t, moved)
		})
	}
}

// A data folder that is a link goes as a link: the stores it points at
// stay where they are, and no exception is asked for them.
func TestADeviceWhoseDataIsALinkTakesNothingAlong(t *testing.T) {
	f := deviceFixture(t)
	device := usedDevice(t, f, testUDID)

	data := filepath.Join(device, "data")
	moved := filepath.Join(f.outside, "data")
	require.NoError(t, os.Rename(data, moved))
	envtest.Symlink(t, moved, data)

	results := f.run(f.itemFor(deviceRule(f), device, core.DisposalTrash))
	assert.Equal(t, OutcomeTrashed, results[0].Outcome)
	assert.DirExists(t, filepath.Join(moved, ".DocumentRevisions-V100"))
	f.preciousIntact()
}

// With the exceptions switched off, a device that ran is refused like
// any folder: the fallback.
func TestWithoutTheExceptionsAUsedDeviceIsRefused(t *testing.T) {
	DeviceExceptions = false

	t.Cleanup(func() { DeviceExceptions = true })

	f := deviceFixture(t)
	device := usedDevice(t, f, testUDID)

	err := f.engine.Plan([]Item{f.itemFor(deviceRule(f), device, core.DisposalTrash)})[0].Err
	require.ErrorIs(t, err, ErrProtected)
	assert.DirExists(t, device)
}

// The exceptions are asked for a move to the Trash only: what is
// removed for good never gets them.
func TestTheExceptionsAreNeverAskedForRemovalForGood(t *testing.T) {
	f := deviceFixture(t)
	device := usedDevice(t, f, testUDID)

	rule := deviceRule(f)
	assert.NotEmpty(t, f.engine.deviceStores(f.itemFor(rule, device, core.DisposalTrash)))

	rule.Disposal = core.DisposalPermanent
	assert.Empty(t, f.engine.deviceStores(f.itemFor(rule, device, core.DisposalPermanent)))
}

// A store of the device on another volume is not one the exceptions
// let go: the store itself is refused by its name.
func TestAStoreOnAnotherVolumeIsNotSheltered(t *testing.T) {
	f := deviceFixture(t)
	device := usedDevice(t, f, testUDID)
	store := filepath.Join(device, "data", ".DocumentRevisions-V100")

	var st unix.Stat_t
	require.NoError(t, unix.Stat(store, &st))

	storeIno := st.Ino
	f.engine.device = func(s *unix.Stat_t) uint64 {
		if s.Ino == storeIno {
			return 999 // as if it were another volume
		}

		return devOf(s)
	}

	err := f.engine.Plan([]Item{f.itemFor(deviceRule(f), device, core.DisposalTrash)})[0].Err

	require.ErrorIs(t, err, ErrProtected, "refused for its name, not taken for a volume of its own")
	assert.DirExists(t, store)
}
