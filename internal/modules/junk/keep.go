package junk

import (
	"cmp"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// What a rule lists and never selects for the user. A rule whose
// entries are junk as a kind may still find one that is not, or one
// whose removal costs the user something they would notice: a store
// that projects use, content downloaded to use offline, state a
// program keeps, what a running command runs from, or what takes long
// to come back. Such an entry is listed with a note that says what it
// holds and what removing it costs, and is held back the way an entry
// of a caution rule is: never preselected, never taken by naming the
// rule, nor by --include-running, nor by its path (the rules that keep
// entries take theirs by rule, not by path): only checked by hand in
// the interface.
//
// Each rule says it through spec.keep, which returns the note for an
// entry it holds back, and "" for one it may select.

// noteNotSelected ends every note of an entry a rule keeps.
const noteNotSelected = "It is not selected for you."

// kept is a folder a rule finds by its name and holds back: name is
// matched with path.Match against the folder's name, ignoring the
// letter case, as the volume of a Mac does.
type kept struct {
	name, note string
}

// keptCaches are folders in ~/Library/Caches named like an
// application's bundle identifier that hold more than a cache. The
// rule over application caches preselects such a folder when its
// application does not run, unless it is one of these. The reasons are
// in docs/RULES.md, with their sources.
var keptCaches = []kept{
	// renv keeps its global package cache here on macOS, and links the
	// library of every renv project to it (renv R/paths.R); R's
	// tools::R_user_dir(pkg, "cache") puts other packages' files here.
	{"org.R-project.R", "R packages keep files here, and renv keeps the packages that the libraries " +
		"of renv projects link to. Removed, those projects break until renv installs every package again. " +
		noteNotSelected},
	// Spotify keeps music and podcasts downloaded to play offline with
	// its cache, and asks its users to turn off cache-clearing apps
	// when downloads stop working (support.spotify.com, Listen offline).
	{"com.spotify.client", "Spotify can keep music and podcasts downloaded to play offline here. " +
		"Removed, they have to be downloaded again. " + noteNotSelected},
	// Zellij keeps in its cache folder (ProjectDirs of the directories
	// crate) the sessions it can resurrect and the permissions given to
	// its plugins (zellij-utils/src/consts.rs).
	{"org.Zellij-Contributors.Zellij", "Zellij keeps here the sessions it can bring back and " +
		"the permissions you gave its plugins. Removed, both are lost. " + noteNotSelected},
}

// Applications whose caches are held back out of caution, not for a
// known loss: their makers do not document what they keep in their
// caches, and they are password managers, VPN and proxy clients, tools
// that run containers or virtual machines, and launchers, whose failure
// would cost more than the little space their caches take. Other
// cleaners keep them out the same way: Mole, in should_protect_data and
// DATA_PROTECTED_BUNDLES (lib/core/app_protection*.sh), without a more
// specific reason. The reason does not depend on where a cache is: one
// table, keptApps, holds both what the rule over ~/Library/Caches looks
// for (the bundle identifier) and what the rule over the caches of
// Electron applications looks for (the data folder). The identifiers
// and folders come from public sources (docs/RULES.md lists them).
const noteUnvouched = "Its maker does not document what it keeps here, so broom holds it back out of " +
	"caution, as other cleaners do; no loss is known. " + noteNotSelected

// noteChromiumUnvouched ends the note of a cache of such an application
// that the rule over Electron caches finds: what it is, Chromium
// documents, and it is held back all the same.
const noteChromiumUnvouched = "These are Chromium's documented caches, which it makes again; broom holds " +
	"them back out of caution, as it does this application's other caches, not for a known loss. " +
	noteNotSelected

// The kinds of applications held back, each a sentence of the note.
const (
	kindPasswords = "It belongs to a password manager or an authenticator."
	kindNetwork   = "It belongs to a VPN or proxy client."
	kindMachines  = "It belongs to a tool that runs containers or virtual machines."
	kindLauncher  = "It belongs to a launcher."
)

// keptApp is an application held back out of caution: the pattern of
// its bundle identifier, which names its folder in ~/Library/Caches;
// its kind; and, for one built on Electron, the name of its data folder
// in ~/Library/Application Support, where Chromium keeps its caches
// (app.getPath("userData"), from the product's name). A data folder is
// matched whole, ignoring the letter case only.
type keptApp struct {
	id      string
	kind    string
	folders []string
}

func keptPassword(id string, folders ...string) keptApp { return keptApp{id, kindPasswords, folders} }
func keptNetwork(id string, folders ...string) keptApp  { return keptApp{id, kindNetwork, folders} }
func keptMachines(id string, folders ...string) keptApp { return keptApp{id, kindMachines, folders} }
func keptLauncher(id string) keptApp                    { return keptApp{id: id, kind: kindLauncher} }

// keptApps are those applications. Where one is built on Electron, its
// data folder is given beside its identifier.
var keptApps = []keptApp{
	keptPassword("com.1password.*"), keptPassword("com.agilebits.*"),
	keptPassword("com.lastpass.*"), keptPassword("com.dashlane.*"),
	keptPassword("com.bitwarden.*", "Bitwarden"), keptPassword("org.keepassxc.*"),
	keptPassword("com.authy.*"), keptPassword("com.yubico.*"),
	keptPassword("me.proton.pass.*", "Proton Pass"), keptPassword("com.nordsec.nordpass*", "NordPass"),
	keptPassword("in.sinew.Enpass*"), keptPassword("com.keepersecurity.*", "Keeper Password Manager"),
	keptPassword("com.hicknhacksoftware.MacPass"),
	keptPassword("net.antelle.keeweb", "KeeWeb"), keptPassword("pw.buttercup.desktop", "Buttercup"),

	keptNetwork("*tailscale*"), keptNetwork("*wireguard*"), keptNetwork("*zerotier*"),
	keptNetwork("*1dot1dot1dot1*"), keptNetwork("*nordvpn*"), keptNetwork("*expressvpn*"),
	keptNetwork("*protonvpn*"), keptNetwork("*surfshark*"), keptNetwork("*windscribe*"),
	keptNetwork("*mullvad*", "Mullvad VPN"), keptNetwork("*privateinternetaccess*"),
	keptNetwork("*openvpn*", "OpenVPN Connect"),
	keptNetwork("org.amnezia.*"), keptNetwork("com.nssurge.*"), keptNetwork("com.clash.*"),
	keptNetwork("com.west2online.ClashX*"), keptNetwork("*clash-verge*"), keptNetwork("*v2ray*"),
	keptNetwork("*sing-box*"), keptNetwork("com.qiuyuzhou.*"),
	keptNetwork("net.tunnelblick.*"), keptNetwork("com.viscosityvpn.*"),
	keptNetwork("com.cisco.secureclient.*"), keptNetwork("com.paloaltonetworks.GlobalProtect*"),
	keptNetwork("party.mihomo.*", "mihomo-party"), keptNetwork("net.ivpn.*", "IVPN"),
	// Packaged with @electron/packager and no appBundleId, so its bundle
	// identifier is packager's default for the name Pritunl.
	keptNetwork("com.electron.pritunl", "pritunl"),

	keptMachines("com.docker.*", "Docker Desktop"), keptMachines("dev.orbstack.*"), keptMachines("dev.kdrag0n.MacVirt"),
	keptMachines("com.utmapp.*"), keptMachines("com.vmware.fusion"), keptMachines("com.parallels.*"),
	keptMachines("org.virtualbox.*"), keptMachines("io.rancherdesktop.*", "Rancher Desktop"),
	keptMachines("io.podmandesktop.*", "Podman Desktop"), keptMachines("codes.rambo.VirtualBuddy"),

	keptLauncher("com.raycast.*"), keptLauncher("com.raycast-x.*"),
	keptLauncher("com.runningwithcrayons.Alfred*"), keptLauncher("com.blacktree.Quicksilver"),
	keptLauncher("at.obdev.LaunchBar"),
}

// keptAppCaches are keptApps as the rule over ~/Library/Caches looks
// for them, by bundle identifier.
func keptAppCaches() []kept {
	out := make([]kept, 0, len(keptApps))
	for _, a := range keptApps {
		out = append(out, kept{a.id, a.kind + " " + noteUnvouched})
	}

	return out
}

// keptAppFolder returns the note for the data folder of an application
// of keptApps built on Electron, by its whole name, or "".
func keptAppFolder(folder string) string {
	for _, a := range keptApps {
		for _, f := range a.folders {
			if strings.EqualFold(f, folder) {
				return a.kind + " " + noteChromiumUnvouched
			}
		}
	}

	return ""
}

// keptNote returns the note of the first of the folders whose name
// matches, or "".
func keptNote(list []kept, name string) string {
	lower := strings.ToLower(name)

	for _, k := range list {
		if ok, err := path.Match(strings.ToLower(k.name), lower); err == nil && ok {
			return k.note
		}
	}

	return ""
}

// keepByName holds back the entries of a rule whose names match.
func keepByName(list []kept) func(string) string {
	return func(p string) string { return keptNote(list, filepath.Base(p)) }
}

// Notes of what other rules hold back.
const (
	noteNewestSymbols = "It is one of the two newest versions here: most likely the system a device " +
		"of yours runs now. Removed, Xcode copies its symbols again when that device connects, which " +
		"takes minutes. " + noteNotSelected
	noteGradleModules = "Gradle's dependency cache: the libraries it downloaded, which builds read " +
		"from here. Removed, the next build of each project downloads them again, and fails while you " +
		"are offline. Gradle removes what it has not used for 30 days by itself. " + noteNotSelected
	noteNpx = "The packages of the commands npx runs: a command started with npx (a language server, " +
		"an MCP server) runs from them. Removed while it runs, it can fail. npx installs them again " +
		"the next time it runs one. " + noteNotSelected
	notePnpmDlx = "The packages of the commands pnpm dlx runs: a command started with pnpm dlx runs " +
		"from them. Removed while it runs, it can fail. pnpm installs them again the next time it runs " +
		"one. " + noteNotSelected
)

// noteCrateArchives is the note of the folders of crate archives Cargo
// downloaded, one a registry.
const noteCrateArchives = "The crate archives Cargo downloaded, from which it unpacks the sources it builds. " +
	"Removed, the next build downloads every crate again, and fails while you are offline. " +
	"Cargo 1.88 and later remove what goes unused by themselves. " + noteNotSelected

// newestKept is how many versions of the debug symbols of each kind
// of device (iOS DeviceSupport, watchOS DeviceSupport, …) stay listed
// and are not selected.
const newestKept = 2

// keepNewestSymbols holds back the newestKept most recently made
// folders of the DeviceSupport folder an entry is in: the versions of
// the system that connected devices ran last, which Xcode would copy
// from the device again, at its next connection. Which is newest is
// told by the time each folder last changed (Xcode makes it when it
// copies the symbols); of folders of the same time the higher version
// of the system is newer (see systemVersion), and the name breaks what
// is left of a tie. Only real folders count. A DeviceSupport folder
// that cannot be read keeps everything: which is newest is not known.
func keepNewestSymbols(p string) string {
	entries, err := os.ReadDir(filepath.Dir(p))
	if err != nil {
		return noteNewestSymbols
	}

	type version struct {
		name   string
		mod    int64
		system []int
	}

	var versions []version

	for _, entry := range entries {
		info, err := os.Lstat(filepath.Join(filepath.Dir(p), entry.Name()))
		if err != nil || !info.IsDir() {
			continue
		}

		versions = append(versions, version{entry.Name(), info.ModTime().UnixNano(), systemVersion(entry.Name())})
	}

	slices.SortFunc(versions, func(a, b version) int {
		return cmp.Or(cmp.Compare(b.mod, a.mod), slices.Compare(b.system, a.system), cmp.Compare(b.name, a.name))
	})

	for i, v := range versions {
		if i == newestKept {
			break
		}

		if v.name == filepath.Base(p) {
			return noteNewestSymbols
		}
	}

	return ""
}

// systemVersion reads the version of the system from the name Xcode
// gives a folder of symbols ("17.5 (21F79)", "iPhone15,2 18.2 (22C152)"):
// the first word made only of numbers and dots, as numbers, so that
// 10.2 comes after 9.3. A name without one has none, which comes
// before any.
func systemVersion(name string) []int {
	for word := range strings.FieldsSeq(name) {
		parts := strings.Split(word, ".")
		numbers := make([]int, 0, len(parts))

		for _, part := range parts {
			n, err := strconv.Atoi(part)
			if err != nil || n < 0 {
				numbers = nil

				break
			}

			numbers = append(numbers, n)
		}

		if numbers != nil {
			return numbers
		}
	}

	return nil
}
