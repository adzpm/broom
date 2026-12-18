package simctl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

const (
	udid  = "8E5A0D27-4F91-4C6B-A3D2-6B9C1E7F5A03"
	other = "3E7A1C90-52B4-4D1F-9A0C-6B2D8E4F1A07"
)

// devicePlist is a device.plist as CoreSimulator writes it, with more
// keys inside.
func devicePlist(udid, more string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>UDID</key><string>` + udid + `</string>
<key>deviceType</key><string>com.apple.CoreSimulator.SimDeviceType.iPhone-16</string>
<key>isDeleted</key><false/>
<key>name</key><string>iPhone 16</string>
<key>runtime</key><string>com.apple.CoreSimulator.SimRuntime.iOS-18-4</string>
` + more + `
</dict></plist>
`
}

func writeDevice(t *testing.T, set, id, more string) string {
	t.Helper()

	folder := filepath.Join(set, id)
	require.NoError(t, os.MkdirAll(filepath.Join(folder, "data"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "device.plist"), []byte(devicePlist(id, more)), 0o600))

	return folder
}

type fake struct {
	installed bool
	answers   map[string]Output
	calls     [][]string
}

func (f *fake) Installed() bool { return f.installed }

func (f *fake) Run(_ context.Context, argv []string) (Output, error) {
	f.calls = append(f.calls, argv)

	return f.answers[strings.Join(argv, " ")], nil
}

func TestOnlyTheCommandsBroomRunsAreAllowed(t *testing.T) {
	for _, argv := range [][]string{argvFirstLaunch, argvDevices, argvAccount, argvProcesses, ForgetArgv(udid)} {
		assert.True(t, Allowed(argv), "%q", argv)
	}

	for _, argv := range [][]string{
		{"xcrun", "simctl", "list", "--json"},
		{"xcrun", "simctl", "delete", "unavailable"},
		{"xcrun", "simctl", "delete", "all"},
		{"xcrun", "simctl", "delete", udid, other},
		{"xcrun", "simctl", "delete", strings.ToLower(udid)},
		{"xcrun", "simctl", "erase", udid},
		{"xcrun", "simctl", "runtime", "delete", udid},
		{"xcrun", "simctl", "runtime", "list", "--json"},
		{"xcrun", "simctl", "boot", udid},
		{"xcodebuild", "-runFirstLaunch"},
		{"ps", "-ax"},
		{"id"},
		{"sudo", "xcrun", "simctl", "delete", udid},
		nil,
	} {
		assert.False(t, Allowed(argv), "%q", argv)
	}
}

func TestReadyRunsNothingWithoutXcodeAndAsksTheFirstLaunch(t *testing.T) {
	f := &fake{}
	require.ErrorIs(t, New(f).Ready(context.Background()), ErrNotInstalled)
	assert.Empty(t, f.calls)

	f = &fake{installed: true, answers: map[string]Output{strings.Join(argvFirstLaunch, " "): {Exit: 1}}}
	require.ErrorIs(t, New(f).Ready(context.Background()), ErrFirstLaunch)
	assert.Equal(t, [][]string{argvFirstLaunch}, f.calls)
}

// What simctl says of a device is where it keeps its data: dataPath.
func TestDevicesSayWhereTheirDataIs(t *testing.T) {
	f := &fake{installed: true, answers: map[string]Output{strings.Join(argvDevices, " "): {Stdout: `{"devices": {
		"com.apple.CoreSimulator.SimRuntime.iOS-18-4": [
			{"udid": "` + udid + `", "dataPath": "/Users/me/Library/Developer/CoreSimulator/Devices/` + udid + `/data",
			 "state": "Shutdown", "lastBootedAt": "2024-09-18T16:30:06Z"},
			{"udid": "../../etc", "dataPath": "/etc"},
			{"udid": "` + other + `", "dataPath": "data/../../x", "state": "Booted\u001b[2J"}]}}`}}}

	listed, err := New(f).Devices(context.Background())
	require.NoError(t, err)
	require.Len(t, listed, 2, "a UDID of the wrong form is not listed")

	assert.Equal(t, other, listed[0].UDID)
	assert.Empty(t, listed[0].DataPath, "a data path that is not absolute and clean is no place")
	assert.NotContains(t, listed[0].State, "\x1b")
	assert.Equal(t, "/Users/me/Library/Developer/CoreSimulator/Devices/"+udid+"/data", listed[1].DataPath)

	for _, text := range []string{"", "nope", `{"devices":[1]}`} {
		f.answers[strings.Join(argvDevices, " ")] = Output{Stdout: text}

		_, err := New(f).Devices(context.Background())
		require.ErrorIs(t, err, ErrUnreadable, "%q", text)
	}
}

func TestTheAccountHomeAndTheRunningSimulators(t *testing.T) {
	f := &fake{installed: true, answers: map[string]Output{
		strings.Join(argvAccount, " "): {Stdout: "me:********:501:20::0:0:Me:/Users/me:/bin/zsh\n"},
		strings.Join(argvProcesses, " "): {Stdout: "/sbin/launchd\nlaunchd_sim /Users/me/Library/Developer/" +
			"CoreSimulator/Devices/" + udid + "/data/var/run/launchd_bootstrap.plist\n"},
	}}
	c := New(f)

	home, err := c.AccountHome(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "/Users/me", home)

	running, err := c.Running(context.Background(), "/Users/me/Library/Developer/CoreSimulator/Devices/"+udid)
	require.NoError(t, err)
	assert.True(t, running)

	running, err = c.Running(context.Background(), "/Users/me/Library/Developer/CoreSimulator/Devices/"+other)
	require.NoError(t, err)
	assert.False(t, running)

	f.answers[strings.Join(argvAccount, " ")] = Output{Stdout: "me:x:501\n"}
	_, err = c.AccountHome(context.Background())
	require.ErrorIs(t, err, ErrUnreadable)

	f.answers[strings.Join(argvProcesses, " ")] = Output{Exit: 1}
	_, err = c.Running(context.Background(), "/x")
	require.Error(t, err, "a process list that could not be read is not 'nothing runs'")
}

func TestForgetRunsOnlyTheOneCommand(t *testing.T) {
	f := &fake{installed: true, answers: map[string]Output{
		strings.Join(ForgetArgv(udid), " "): {Exit: 148, Stderr: "Invalid device: " + udid},
	}}
	c := New(f)

	_, err := c.Forget(context.Background(), argvDevices)
	require.ErrorIs(t, err, ErrNotAllowed)
	_, err = c.Forget(context.Background(), []string{"xcrun", "simctl", "delete", "unavailable"})
	require.ErrorIs(t, err, ErrNotAllowed)
	assert.Empty(t, f.calls)

	_, err = c.Forget(context.Background(), ForgetArgv(udid))
	require.ErrorIs(t, err, ErrFailed)
	assert.Contains(t, err.Error(), "Invalid device")
}

func TestTheDeviceSetIsReadFromDisk(t *testing.T) {
	set := t.TempDir()

	writeDevice(t, set, udid, `<key>state</key><integer>1</integer><key>lastUsedAt</key><date>2026-12-10T09:00:00Z</date>`)
	writeDevice(t, set, other, `<key>state</key><integer>3</integer>`)
	writeDevice(t, set, "6F3D9B85-2E71-4A0C-B547-1A8E6C4D2F39", ``)

	// Not devices: a folder not named like a UDID, one whose
	// device.plist names another, one deleted, one unreadable.
	writeDevice(t, set, "not-a-udid", ``)
	mismatch := filepath.Join(set, "7C2F9A41-0D63-4B8E-B5A2-91E4C3D7F258")
	require.NoError(t, os.MkdirAll(mismatch, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(mismatch, "device.plist"), []byte(devicePlist(udid, "")), 0o600))
	deleted := filepath.Join(set, "E1A57C3B-9D24-4E6F-B813-0F7C2A5D9B46")
	writeDevice(t, set, filepath.Base(deleted), ``)
	require.NoError(t, os.WriteFile(filepath.Join(deleted, "device.plist"),
		[]byte(strings.Replace(devicePlist(filepath.Base(deleted), ""), "<false/>", "<true/>", 1)), 0o600))
	broken := filepath.Join(set, "2A9C4E71-6B05-4D3F-9E28-7D1B5F0C3A94")
	require.NoError(t, os.MkdirAll(broken, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(broken, "device.plist"), []byte("\x1b[2J not a plist"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(set, "device_set.plist"), []byte("<plist/>"), 0o600))

	devices, err := ReadSet(set)
	require.NoError(t, err)
	require.Len(t, devices, 3)

	byUDID := map[string]Device{}
	for _, d := range devices {
		byUDID[d.UDID] = d
	}

	assert.True(t, byUDID[udid].Shutdown())
	assert.Equal(t, "2026-12-10", byUDID[udid].LastBooted.Format("2006-01-02"))
	assert.Equal(t, StateBooted, byUDID[other].State)
	assert.True(t, byUDID[other].LastBooted.IsZero(), "no date on disk: unknown, not never")
	assert.Equal(t, StateUnknown, byUDID["6F3D9B85-2E71-4A0C-B547-1A8E6C4D2F39"].State)
	assert.Equal(t, "iPhone 16", byUDID[udid].Name)
	assert.Equal(t, "iOS 18.4", RuntimeName(byUDID[udid].Runtime))

	_, err = ReadSet(filepath.Join(set, "nothing"))
	require.ErrorIs(t, err, ErrNoSet)
}

func TestRuntimesAreReadFromDisk(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "Library", "Developer", "CoreSimulator")
	dmg := filepath.Join(base, "Cryptex", "Images", "bundle", "R", "Restore", "090-44334-323.dmg")
	envtest.Write(t, dmg, 64<<10)

	require.NoError(t, os.MkdirAll(filepath.Join(base, "Images"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(base, "Images", "images.plist"), []byte(
		`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>images</key><array>
<dict><key>uuid</key><string>4D8B2E6F-1C7A-4935-A0B4-5E9F3C1D7A82</string>
<key>path</key><dict><key>relative</key>
<string>file:///Library/Developer/CoreSimulator/Cryptex/Images/bundle/R/Restore/090-44334-323.dmg</string></dict>
<key>runtimeInfo</key><dict>
<key>bundleIdentifier</key><string>com.apple.CoreSimulator.SimRuntime.iOS-18-4</string>
<key>build</key><string>22E238</string></dict></dict>
<dict><key>uuid</key><string>../../x</string></dict>
</array></dict></plist>`), 0o600))

	legacy := filepath.Join(base, "Profiles", "Runtimes", "iOS 16.4.simruntime")
	require.NoError(t, os.MkdirAll(filepath.Join(legacy, "Contents"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(legacy, "Contents", "Info.plist"), []byte(`<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.apple.CoreSimulator.SimRuntime.iOS-16-4</string></dict></plist>`), 0o600))

	runtimes, known := ReadRuntimes(root)
	require.True(t, known)
	require.Len(t, runtimes, 2)

	assert.Equal(t, "4D8B2E6F-1C7A-4935-A0B4-5E9F3C1D7A82", runtimes[0].ID)
	assert.Equal(t, "com.apple.CoreSimulator.SimRuntime.iOS-18-4", runtimes[0].Runtime)
	assert.Equal(t, dmg, runtimes[0].Path)
	assert.Positive(t, runtimes[0].Size)
	assert.True(t, runtimes[1].Folder)
	assert.Equal(t, "com.apple.CoreSimulator.SimRuntime.iOS-16-4", runtimes[1].Runtime)

	require.NoError(t, os.WriteFile(filepath.Join(base, "Images", "images.plist"), []byte("not a plist"), 0o600))

	_, known = ReadRuntimes(root)
	assert.False(t, known, "images that cannot be read leave unknown which runtimes are there")

	_, known = ReadRuntimes(t.TempDir())
	assert.True(t, known, "no images at all is known")
}

// The simulated simctl does what the real one does: told to forget a
// device whose data is in place, it deletes the data.
func TestTheSimDeletesWhatSimctlDeletes(t *testing.T) {
	set := t.TempDir()
	folder := writeDevice(t, set, udid, `<key>state</key><integer>1</integer>`)
	sim := NewSim(set, "/Users/me", SimState{}).DeletesWith(os.RemoveAll)

	listed, err := New(sim).Devices(context.Background())
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, filepath.Join(folder, "data"), listed[0].DataPath)

	_, err = New(sim).Forget(context.Background(), ForgetArgv(udid))
	require.NoError(t, err)
	assert.NoDirExists(t, folder, "simctl delete deletes the device's data")

	_, err = New(sim).Forget(context.Background(), ForgetArgv(udid))
	require.ErrorIs(t, err, ErrFailed, "a device it forgot is an invalid device")
}

// Without a function to remove with, the stand-in of a sandbox does not
// answer that a device went while its data is still on disk: it fails,
// as nothing outside the engine removes files.
func TestTheSandboxSimFailsRatherThanLeaveData(t *testing.T) {
	set := t.TempDir()
	folder := writeDevice(t, set, udid, `<key>state</key><integer>1</integer>`)
	sim := NewSim(set, "/Users/me", SimState{})

	_, err := New(sim).Forget(context.Background(), ForgetArgv(udid))
	require.ErrorIs(t, err, ErrFailed)
	assert.DirExists(t, folder)

	listed, err := New(sim).Devices(context.Background())
	require.NoError(t, err)
	assert.Len(t, listed, 1, "a device that is still there is not forgotten")
}

func TestASandboxWithoutXcodeHasNone(t *testing.T) {
	assert.False(t, For(envtest.New(t)).Installed())
}

func TestTheRealToolsAreNeverRunByATest(t *testing.T) {
	_, err := System{}.Run(context.Background(), argvDevices)
	require.ErrorIs(t, err, ErrTestGuard)
}

// Which devices are paired is read from the device set's
// device_set.plist, DevicePairs; no file is no pair, and a file that
// cannot be read tells nothing.
func TestReadPairs(t *testing.T) {
	const (
		phone = "11111111-2222-3333-4444-555555555555"
		watch = "66666666-7777-8888-9999-AAAAAAAAAAAA"
	)

	dir := t.TempDir()

	paired, known := ReadPairs(dir)
	assert.True(t, known)
	assert.Empty(t, paired)

	write := func(content string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "device_set.plist"), []byte(content), 0o600))
	}

	write(`<plist version="1.0"><dict><key>DefaultDevices</key><dict/><key>DevicePairs</key><dict/>` +
		`<key>Version</key><integer>0</integer></dict></plist>`)

	paired, known = ReadPairs(dir)
	assert.True(t, known)
	assert.Empty(t, paired)

	write(`<plist version="1.0"><dict><key>DevicePairs</key><dict><key>AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE</key>` +
		`<dict><key>companion</key><string>` + phone + `</string><key>gizmo</key><string>` + watch + `</string>` +
		`</dict></dict></dict></plist>`)

	paired, known = ReadPairs(dir)
	assert.True(t, known)
	assert.Equal(t, map[string]bool{phone: true, watch: true}, paired)

	write("not a property list")

	_, known = ReadPairs(dir)
	assert.False(t, known)
}

// Only a phone or a watch pairs; a device whose type device.plist does
// not say may.
func TestMayPair(t *testing.T) {
	for typ, want := range map[string]bool{
		"com.apple.CoreSimulator.SimDeviceType.iPhone-16-Pro":                 true,
		"com.apple.CoreSimulator.SimDeviceType.Apple-Watch-Series-10-46mm":    true,
		"com.apple.CoreSimulator.SimDeviceType.iPad-Air-11-inch-M3":           false,
		"com.apple.CoreSimulator.SimDeviceType.Apple-TV-4K-3rd-generation-4K": false,
		"com.apple.CoreSimulator.SimDeviceType.Apple-Vision-Pro":              false,
		"": true,
	} {
		assert.Equal(t, want, Device{Type: typ}.MayPair(), typ)
	}
}
