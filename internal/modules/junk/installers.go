package junk

import (
	"context"
	"errors"
	"path/filepath"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
)

// Rules of installers and firmware.
const (
	ruleFirmware   = "device-firmware"
	ruleInstallers = "macos-installers"
)

// firmware adds the rule over the software images (.ipsw) of iPhone
// and iPad that the Mac downloaded to update or restore a device:
// Finder keeps them where iTunes did, Apple Configurator in its group
// container. Both download them again when a device needs one.
func (b *builder) firmware() {
	configurator := app("Apple Configurator", "com.apple.configurator.ui", "Apple Configurator.app")
	itunes := app("iTunes", "com.apple.iTunes", "iTunes.app")

	b.add(safe(ruleFirmware, "iPhone and iPad software", catOther,
		"Software images (.ipsw) Finder or Apple Configurator downloaded to update or restore an iPhone or iPad. "+
			"They are downloaded again when a device needs one.",
		configurator, itunes),
		b.at("Library/iTunes/iPhone Software Updates", "*.ipsw"),
		b.at("Library/iTunes/iPad Software Updates", "*.ipsw"),
		b.at("Library/iTunes/iPod Software Updates", "*.ipsw"),
		b.at("Library/Group Containers/K36BKF7T3D.group.com.apple.configurator/Library/Caches/Firmware", "*.ipsw"))
}

// installer is what runs of a macOS installer: InstallAssistant, the
// application itself, has an identifier of this family; startosinstall
// and the helpers run from inside the bundle and are found by its name.
var installer = core.App{Name: "A macOS installer", BundlePrefix: "com.apple.InstallAssistant."}

// Why an installer stays.
var (
	errInstallerRuns = errors.New("it is running: quit it first")
	errNoProcesses   = errors.New("the list of running processes is unavailable, so it may be running")
)

// installers adds the rule over the macOS installers in /Applications.
// The App Store and softwareupdate put them there, usually as root:
// one the user may not move is listed as needing administrator rights,
// with the way through Finder, and left alone. Nothing of an installer
// that runs is touched: the scan marks it in use, and its guard asks
// again right before it moves.
func (b *builder) installers() {
	s := toTrash(caution(ruleInstallers, "macOS installers", catOther,
		"Install macOS applications in /Applications. Each holds a whole macOS, 12 GB or more; "+
			"the App Store downloads one again when needed.",
		"You can no longer install macOS from this copy or make a bootable installer with it. "+
			"It goes to the Trash, not away.",
		installer))
	s.inspect = inspectInstaller
	s.Guard = installerGuard(b.env)
	b.add(s, b.sys("Applications", "Install macOS *.app"))
}

// inspectInstaller marks an installer that runs, and one the user may
// not move.
func inspectInstaller(c candidate, f *core.Finding, running env.Snapshot) {
	if f.Access == core.AccessNone {
		return
	}

	bundle := filepath.Base(c.path)
	if f.RunningApp == "" && running.App(core.App{Bundles: []string{bundle}}) {
		f.RunningApp = bundle[:len(bundle)-len(filepath.Ext(bundle))]
	}

	if !movable(c.path) {
		f.Stays = "needs admin rights"
		f.Note = "You have no right to move it: it belongs to another user, usually root. " +
			"Finder can move it to the Trash, and asks for the password."
	}
}

// installerGuard holds an installer back when anything runs from it
// right before it would move.
func installerGuard(e env.Env) func(context.Context, core.Finding) error {
	return func(ctx context.Context, f core.Finding) error {
		running, err := e.Running(ctx)
		if err != nil {
			return errNoProcesses
		}

		bundle := filepath.Base(f.Path)
		if running.App(installer) || running.App(core.App{Bundles: []string{bundle}}) {
			return errInstallerRuns
		}

		return nil
	}
}

// movable reports whether the user may move the bundle out of its
// folder: that takes the right to write to the folder and, because the
// bundle's own ".." entry changes, to the bundle itself. The engine
// checks the same before it moves anything; this is to say so at the
// scan already.
func movable(bundle string) bool {
	return unix.Access(bundle, unix.W_OK) == nil && unix.Access(filepath.Dir(bundle), unix.W_OK) == nil
}
