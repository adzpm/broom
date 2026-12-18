package registry

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// ownedByNoApplication are the rules of modules that choose for the
// user whose entries belong to no application that could be running:
// they name no owner (core.Rule.Apps) and do not name their entries
// after one (core.Rule.OwnerByName). Every other such rule declares
// one of the two, and that is what the flow asks right before its
// confirmation: was the owner started since the scan?
//
// A rule is on this list on purpose. One that is added without a
// thought fails the test below, and so does one that leaves the list
// without being taken off it.
var ownedByNoApplication = map[string]string{
	"crash-reports":         "reports the system wrote about a crash that is over",
	"trash":                 "what the user threw away",
	"homebrew-cache":        "a command line tool, which no process list names as an application",
	"npm-cache":             "a command line tool",
	"pnpm-cache":            "a command line tool",
	"pip-cache":             "a command line tool",
	"go-build-cache":        "a command line tool",
	"go-module-cache":       "a command line tool",
	"gradle-cache":          "a command line tool",
	"maven-repository":      "a command line tool",
	"cocoapods-cache":       "a command line tool",
	"cargo-registry-cache":  "a command line tool",
	"ios-backups":           "backups of devices, named after the device",
	"startup-broken-agent":  "a launch agent, which the module asks launchd about by its label",
	"startup-empty-agent":   "a property list that defines nothing",
	"uninstall-needs-admin": "never executed: the engine refuses the rule",

	// Every program that uses the Hugging Face hub library shares its
	// cache, and none is an application a process list names.
	"huggingface-models": "a cache every program of the Hugging Face hub library shares",
	"dot-cache":          "command line tools, which no process list names as an application",
	"ollama-models":      "only listed: the rule declares nothing, and the engine refuses every entry",
	// Docker answers only while it runs: an owner that runs would hold
	// back everything, and nothing would ever be taken. Docker itself
	// refuses an image a container uses, and broom asks it right before.
	"docker-build-cache":        "objects inside Docker's machine, which needs Docker running",
	"docker-dangling-images":    "objects inside Docker's machine, which needs Docker running",
	"docker-unused-images":      "objects inside Docker's machine, which needs Docker running",
	"docker-stopped-containers": "only listed: the engine refuses every entry",
	"docker-volumes":            "only listed: the engine refuses every entry",
	// Xcode is open most of the day for whoever has devices; what keeps
	// a device from being moved is its being booted, which the rule's
	// guard asks simctl right before.
	"simulator-unavailable": "a device of CoreSimulator, held back while booted",
	"simulator-devices":     "a device of CoreSimulator, held back while booted",
	"simulator-runtimes":    "a runtime image, which simctl deletes only when no device uses it",
}

// From the integration review of pull request 8. The flow used to take
// any entry whose name is that of a running application for that
// application's data. It goes by what the rule declares now, so a rule
// whose entries are an application's has to say so, or an application
// started after the scan loses data it is using. The leftovers of
// removed applications were such a rule, and did not say it.
func TestEveryRuleSaysWhoOwnsItsEntries(t *testing.T) {
	e := envtest.New(t)

	// An application, so that the uninstaller has a rule for one.
	app := e.SysPath("Applications", "Editor.app")
	envtest.Write(t, filepath.Join(app, "Contents", "MacOS", "main"), 4096)
	require.NoError(t, os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(
		`<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.editor</string></dict></plist>`),
		0o644))

	var (
		undeclared []string
		byName     []string
		checked    int
	)

	for _, m := range Modules() {
		// A module that never chooses for the user works on the user's
		// own files: a name there says nothing about an owner, which is
		// what the flow got wrong before.
		if m.Info().Explicit {
			for _, rule := range m.Rules(e) {
				assert.False(t, rule.OwnerByName, "%s: a file of the user's is nobody's by its name", rule.ID)
				assert.Empty(t, rule.Apps, rule.ID)
			}

			continue
		}

		for _, rule := range m.Rules(e) {
			checked++

			switch {
			case rule.OwnerByName:
				byName = append(byName, rule.ID)
			case len(rule.Apps) == 0:
				undeclared = append(undeclared, rule.ID)
			}
		}
	}

	require.Greater(t, checked, 40, "the rules of the modules were looked at")

	listed := make([]string, 0, len(ownedByNoApplication))
	for id := range ownedByNoApplication {
		listed = append(listed, id)
	}

	slices.Sort(listed)
	slices.Sort(undeclared)

	assert.Equal(t, listed, undeclared,
		"a rule names its owners (Apps), names its entries after them (OwnerByName), or is listed above with the reason")

	// The rules whose entries are named after the application they
	// belong to: the folders of caches and logs, what a removed
	// application left behind, and the caches of an Electron
	// application, by its data folder (core.Rule.OwnerFolder).
	assert.ElementsMatch(t, []string{"user-caches", "user-logs", "uninstall-orphans", "electron-caches"}, byName)

	// And the application the uninstaller found is named by its rule.
	var owner []core.App

	for _, m := range Modules() {
		for _, rule := range m.Rules(e) {
			if rule.ID == "uninstall-com-example-editor" {
				owner = rule.Apps
			}
		}
	}

	require.Len(t, owner, 1)
	assert.Contains(t, owner[0].BundleIDs, "com.example.editor")
}
