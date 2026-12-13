package uninstall

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/launchd"
)

// signature is what the code signature of an application says.
type signature struct {
	// team is the developer's team identifier; empty for software that
	// is not signed by a developer.
	team string
	// groups are the application groups the signature entitles the
	// application to: the names of its folders in ~/Library/Group
	// Containers.
	groups []string
	// platform is set for software Apple signed as part of macOS.
	platform bool
}

// facts are the things only macOS can tell, each from a tool that
// ships with it and only reads: codesign, mdls, mdfind and launchctl.
// Every answer comes with whether there was one: a tool that is
// missing or fails is not an empty answer.
type facts interface {
	// signature reads the code signature of a bundle.
	signature(ctx context.Context, bundle string) (signature, bool)
	// lastUsed is when the application was last opened, where macOS
	// records it.
	lastUsed(ctx context.Context, bundle string) (time.Time, bool)
	// elsewhere lists the bundle identifiers of everything Spotlight
	// knows on this Mac that has one (applications anywhere, plug-ins,
	// extensions), lower-cased, each with the paths of the bundles
	// that carry it.
	elsewhere(ctx context.Context) (map[string][]string, bool)
	// agents lists the launch agents of the user that launchd has
	// loaded, by label, with the process ID of those that run and zero
	// for the others.
	agents(ctx context.Context) (map[string]int, bool)
	// commands lists, lower-cased, the names of the executables on the
	// user's PATH and of the formulae and casks Homebrew has installed:
	// software that is here without being an application bundle.
	commands(ctx context.Context) (map[string]bool, bool)
}

// factsFor picks where the facts come from: the tools of macOS on the
// real machine, a fixture file inside a sandbox. A sandbox never asks
// the real machine: its applications are not the real ones.
func factsFor(e env.Env) facts {
	if e.Sandboxed {
		return loadFixture(e)
	}

	return systemFacts{home: e.Home}
}

// FactsFile is the name of the file, in the root of a sandbox, that
// says what codesign, Spotlight and mdls would say there. What launchd
// has loaded is in launchd.SimFile, for every module that asks.
const FactsFile = "uninstall.json"

// fixture is the content of the facts file of a sandbox.
type fixture struct {
	// Signatures are keyed by the path of the bundle below the root:
	// "Applications/Example.app".
	Signatures map[string]fixtureSignature `json:"signatures"`
	// LastUsed is keyed the same way, with RFC 3339 times.
	LastUsed map[string]time.Time `json:"last_used"`
	// Elsewhere lists bundle identifiers of applications installed
	// where broom does not look.
	Elsewhere []string `json:"elsewhere"`
	// Commands are names of executables on PATH and of Homebrew
	// formulae.
	Commands []string `json:"commands"`

	root string
	// env is the sandbox: what launchd has loaded there is not in this
	// file, see agents.
	env env.Env
}

type fixtureSignature struct {
	Team     string   `json:"team"`
	Groups   []string `json:"groups"`
	Platform bool     `json:"platform"`
}

// loadFixture reads the facts file of a sandbox. A sandbox without
// one has no signatures and no launchd, and Spotlight knows nothing.
func loadFixture(e env.Env) *fixture {
	fx := &fixture{root: e.Root, env: e}

	data, err := os.ReadFile(e.SysPath(FactsFile))
	if err == nil {
		_ = json.Unmarshal(data, fx)
	}

	return fx
}

func (f *fixture) key(bundle string) string {
	rel, err := filepath.Rel(f.root, bundle)
	if err != nil {
		return bundle
	}

	return filepath.ToSlash(rel)
}

func (f *fixture) signature(_ context.Context, bundle string) (signature, bool) {
	s, ok := f.Signatures[f.key(bundle)]

	return signature{team: s.Team, groups: s.Groups, platform: s.Platform}, ok
}

func (f *fixture) lastUsed(_ context.Context, bundle string) (time.Time, bool) {
	t, ok := f.LastUsed[f.key(bundle)]

	return t, ok
}

func (f *fixture) elsewhere(context.Context) (map[string][]string, bool) {
	out := make(map[string][]string, len(f.Elsewhere))
	for _, id := range f.Elsewhere {
		out[strings.ToLower(id)] = []string{filepath.Join(f.root, "elsewhere", id+appSuffix)}
	}

	return out, true
}

// agents asks the launchd of the sandbox, the simulation the startup
// items ask as well: what is loaded there comes from launchd.json in
// the sandbox root and from the sandbox's own log, replayed. One
// source for both modules, as on the real machine, where both ask
// launchd: the uninstaller cannot hold an agent back as loaded which
// the startup items then remove as not loaded. The answer is read the
// way the real tool's is, from the table 'launchctl list' prints.
func (f *fixture) agents(context.Context) (map[string]int, bool) {
	return parseLaunchctl([]byte(launchd.SandboxSim(f.env).List())), true
}

func (f *fixture) commands(context.Context) (map[string]bool, bool) {
	out := make(map[string]bool, len(f.Commands))
	for _, name := range f.Commands {
		out[strings.ToLower(name)] = true
	}

	return out, true
}

// noFacts answers nothing. Rules lists what broom can tell from the
// disk alone; a scan asks the tools.
type noFacts struct{}

func (noFacts) signature(context.Context, string) (signature, bool)   { return signature{}, false }
func (noFacts) lastUsed(context.Context, string) (time.Time, bool)    { return time.Time{}, false }
func (noFacts) elsewhere(context.Context) (map[string][]string, bool) { return nil, false }
func (noFacts) agents(context.Context) (map[string]int, bool)         { return nil, false }
func (noFacts) commands(context.Context) (map[string]bool, bool)      { return nil, false }
