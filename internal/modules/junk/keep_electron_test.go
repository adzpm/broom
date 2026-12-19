package junk

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// electronCachesIn makes the caches the rule over Electron caches
// takes in the data folder of an application: in its default profile,
// and in a partition. It returns the labels the rule gives them.
func electronCachesIn(t *testing.T, e env.Env, folder string) []string {
	t.Helper()

	dir := electronApp(t, e, folder)
	part := filepath.Join(dir, "Partitions", "work")
	chromiumProfile(t, part)

	tree(t, e, map[string]int{
		"Library/Application Support/" + folder + "/Cache/Cache_Data/data_0":         4096,
		"Library/Application Support/" + folder + "/GPUCache/data_1":                 4096,
		"Library/Application Support/" + folder + "/Partitions/work/Code Cache/js/x": 4096,
	})

	return []string{folder + "/Cache/Cache_Data", folder + "/GPUCache", folder + "/Partitions/work/Code Cache"}
}

// The Chromium caches of an application held back out of caution are
// listed and not selected, as its folder in ~/Library/Caches is, with a
// note that says they are Chromium's documented caches and why they
// stay; they can still be checked by hand, and the engine takes them
// then. Before this change they were selected.
func TestTheElectronCachesOfKeptApplicationsAreHeldBack(t *testing.T) {
	e := envtest.New(t)

	var labels []string

	for _, app := range keptApps {
		for _, folder := range app.folders {
			labels = append(labels, electronCachesIn(t, e, folder)...)
		}
	}

	require.NotEmpty(t, labels)

	findings := run(t, e, config.Config{})
	rules := map[string]core.Rule{}

	for _, s := range specs(e) {
		rules[s.ID] = s.Rule
	}

	for _, label := range labels {
		f := find(t, findings, ruleElectron, label)
		app, _, _ := strings.Cut(label, "/")

		keptBack(t, f, keptAppFolder(app))
		assert.Contains(t, f.Note, "Chromium's documented caches")

		for _, check := range safedelete.New(e).Plan([]safedelete.Item{{Rule: rules[ruleElectron], Finding: f}}) {
			assert.NoError(t, check.Err, "checked by hand, %s goes", label)
		}
	}
}

// A data folder is held back by its whole name: one that only starts
// or ends like one of the table's, or holds it, is an application of
// its own, and its caches are selected as before.
func TestALookAlikeDataFolderIsNotHeldBack(t *testing.T) {
	e := envtest.New(t)

	labels := make([]string, 0, 15)
	for _, folder := range []string{"Docker", "Docker Desktop Helper", "BitwardenX", "My Bitwarden", "NordPassword"} {
		labels = append(labels, electronCachesIn(t, e, folder)...)
	}

	findings := run(t, e, config.Config{})

	for _, label := range labels {
		f := find(t, findings, ruleElectron, label)
		assert.True(t, f.Preselected(), label)
		assert.Empty(t, f.Note, label)
	}

	assert.NotEmpty(t, keptAppFolder("docker desktop"), "the letter case is ignored, as the volume ignores it")
}

// The applications of the kinds held back that are built on Electron,
// with their bundle identifier and their data folder, from public
// sources (docs/RULES.md). Each has both kinds of cache folder, and
// both rules must hold both back: the test fails when one of the two is
// held back and the other is not.
var electronKeptApps = []struct{ id, folder string }{
	{"com.bitwarden.desktop", "Bitwarden"},
	{"me.proton.pass.electron", "Proton Pass"},
	{"com.nordsec.nordpass", "NordPass"},
	{"com.keepersecurity.passwordmanager", "Keeper Password Manager"},
	{"net.mullvad.vpn", "Mullvad VPN"},
	{"org.openvpn.client.app", "OpenVPN Connect"},
	{"com.docker.docker", "Docker Desktop"},
	{"io.rancherdesktop.app", "Rancher Desktop"},
	{"io.podmandesktop.PodmanDesktop", "Podman Desktop"},
	{"net.antelle.keeweb", "KeeWeb"},
	{"pw.buttercup.desktop", "Buttercup"},
	{"party.mihomo.app", "mihomo-party"},
	{"net.ivpn.client.IVPN", "IVPN"},
	{"com.electron.pritunl", "pritunl"},
}

func TestBothFoldersOfAKeptElectronApplicationAreHeldBack(t *testing.T) {
	e := envtest.New(t)

	for _, app := range electronKeptApps {
		tree(t, e, map[string]int{"Library/Caches/" + app.id + "/Cache.db": 4096})
		electronCachesIn(t, e, app.folder)
	}

	findings := run(t, e, config.Config{})

	for _, app := range electronKeptApps {
		caches := find(t, findings, "user-caches", app.id)
		data := find(t, findings, ruleElectron, app.folder+"/Cache/Cache_Data")

		assert.False(t, caches.Preselected(), "%s: its folder in ~/Library/Caches", app.id)
		assert.False(t, data.Preselected(), "%s: its caches in Application Support", app.folder)
		assert.Equal(t, caches.Risk, data.Risk, "%s is held back by one rule and not the other", app.id)
	}

	// And every data folder of the table belongs to one of these: a
	// folder added to the table needs its application here.
	known := map[string]bool{}
	for _, app := range electronKeptApps {
		known[app.folder] = true
	}

	for _, app := range keptApps {
		for _, folder := range app.folders {
			assert.True(t, known[folder], "%s: add its bundle identifier to electronKeptApps", folder)
		}
	}
}
