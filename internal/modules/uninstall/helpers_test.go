package uninstall

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"howett.net/plist"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// fake is what the tools of macOS say in a test. The zero value says
// that launchd has nothing loaded and that Spotlight knows nothing.
type fake struct {
	sigs    map[string]signature // by bundle path
	used    map[string]time.Time
	known   []string            // identifiers Spotlight knows, at <root>/elsewhere/<id>.app
	knownAt map[string][]string // identifiers Spotlight knows, with their paths
	// root is the sandbox the bundles Spotlight knows are made in, once
	// (see materialize): broom counts only what is on disk.
	root         string
	materialized bool
	loaded       map[string]int
	tools        []string // executables on PATH and Homebrew formulae
	noSearch     bool     // Spotlight cannot be asked
	noLaunchd    bool     // launchd cannot be asked
	// pkgutil is what pkgutil prints about the packages installed, in
	// the order it lists them.
	pkgutil   []fakePackage
	noPkgutil bool // pkgutil cannot be asked
	failInfo  bool // pkgutil lists the packages and answers nothing about one
	// asked counts the questions pkgutil was asked.
	asked atomic.Int64
}

// fakePackage is a package as pkgutil prints it: its identifier, the
// property list of --pkg-info-plist (built from version and location
// when info is nil), and the lines of --files.
type fakePackage struct {
	id                string
	version, location string
	info              []byte
	files             []string
}

func (f *fake) packages(context.Context) ([]byte, bool) {
	f.asked.Add(1)

	if f.noPkgutil {
		return nil, false
	}

	var b strings.Builder
	for _, p := range f.pkgutil {
		b.WriteString(p.id + "\n")
	}

	return []byte(b.String()), true
}

func (f *fake) packageInfo(_ context.Context, id string) ([]byte, bool) {
	f.asked.Add(1)

	if f.failInfo {
		return nil, false
	}

	for _, p := range f.pkgutil {
		if p.id == id && p.info != nil {
			return p.info, true
		}

		if p.id == id {
			return pkgInfoPlist(p.id, p.version, cmp.Or(p.location, "/")), true
		}
	}

	return nil, false
}

func (f *fake) packageFiles(_ context.Context, id string) ([]byte, bool) {
	f.asked.Add(1)

	for _, p := range f.pkgutil {
		if p.id == id {
			return []byte(strings.Join(p.files, "\n") + "\n"), true
		}
	}

	return nil, false
}

func (f *fake) signature(_ context.Context, bundle string) (signature, bool) {
	s, ok := f.sigs[bundle]

	return s, ok
}

func (f *fake) lastUsed(_ context.Context, bundle string) (time.Time, bool) {
	t, ok := f.used[bundle]

	return t, ok
}

func (f *fake) elsewhere(context.Context) (map[string][]string, bool) {
	if f.noSearch {
		return nil, false
	}

	out := make(map[string][]string)
	for _, id := range f.known {
		out[strings.ToLower(id)] = []string{f.knownPath(id)}
	}

	for id, paths := range f.knownAt {
		out[strings.ToLower(id)] = append(out[strings.ToLower(id)], paths...)
	}

	return out, true
}

func (f *fake) agents(context.Context) (map[string]int, bool) {
	return f.loaded, !f.noLaunchd
}

func (f *fake) commands(context.Context) (map[string]bool, bool) {
	out := make(map[string]bool)
	for _, name := range f.tools {
		out[strings.ToLower(name)] = true
	}

	return out, true
}

// bundle is an application to put into a fixture.
type bundle struct {
	id, name, version string
	binary            bool     // write Info.plist in the binary format
	helpers           []string // identifiers of bundles in Contents/Frameworks
	store             bool
}

// install creates an application bundle at a path below the root of
// the environment ("Applications/Example.app") and returns its path.
func install(t *testing.T, e env.Env, rel string, b bundle) string {
	t.Helper()

	path := e.SysPath(filepath.FromSlash(rel))
	writeInfo(t, filepath.Join(path, "Contents", "Info.plist"), b)
	envtest.Write(t, filepath.Join(path, "Contents", "MacOS", "main"), 64*1024)

	for i, helper := range b.helpers {
		dir := filepath.Join(path, "Contents", "Frameworks", "Helper"+string(rune('A'+i))+".app")
		writeInfo(t, filepath.Join(dir, "Contents", "Info.plist"), bundle{id: helper})
	}

	if b.store {
		envtest.Write(t, filepath.Join(path, "Contents", "_MASReceipt", "receipt"), 16)
	}

	return path
}

func writeInfo(t *testing.T, path string, b bundle) {
	t.Helper()

	values := map[string]string{}
	if b.id != "" {
		values["CFBundleIdentifier"] = b.id
	}

	if b.name != "" {
		values["CFBundleName"] = b.name
	}

	if b.version != "" {
		values["CFBundleShortVersionString"] = b.version
	}

	format := plist.XMLFormat
	if b.binary {
		format = plist.BinaryFormat
	}

	data, err := plist.Marshal(values, format)
	require.NoError(t, err)

	envtest.Mkdir(t, filepath.Dir(path))
	require.NoError(t, os.WriteFile(path, data, 0o644))
}

// writeAgent creates a launch agent's property list.
func writeAgent(t *testing.T, path, label, program string) {
	t.Helper()

	data, err := plist.Marshal(map[string]any{"Label": label, "ProgramArguments": []string{program}}, plist.XMLFormat)
	require.NoError(t, err)

	envtest.Mkdir(t, filepath.Dir(path))
	require.NoError(t, os.WriteFile(path, data, 0o644))
}

// leave fills ~/Library of a fixture with what applications leave
// there: paths below it.
func leave(t *testing.T, e env.Env, rels ...string) {
	t.Helper()

	for _, rel := range rels {
		path := e.HomePath("Library", filepath.FromSlash(rel))

		// A name that ends like a file is a file; everything else is a
		// folder with something in it.
		if ext := filepath.Ext(rel); ext == ".plist" || ext == ".binarycookies" {
			envtest.Write(t, path, 4096)
		} else {
			envtest.Write(t, filepath.Join(path, "data"), 8192)
		}
	}
}

// result is a scan with everything a test asks about it.
type result struct {
	t        *testing.T
	env      env.Env
	findings []core.Finding
	rules    map[string]core.Rule
	engine   *safedelete.Engine
	module   *Module
	facts    facts
}

// scanWith runs the whole scan of the module over a fixture.
// knownPath is where a bundle of known is, under the sandbox.
func (f *fake) knownPath(id string) string {
	return filepath.Join(f.root, "elsewhere", id+appSuffix)
}

// materialize makes on disk, under the sandbox, the bundles Spotlight
// knows, before the first scan with the fake: what it lists and is not
// on disk is no copy for broom. A path outside the sandbox is left as it
// is (and is gone). A test that deletes one afterwards scans again with
// the same fake.
func (f *fake) materialize(t *testing.T, e env.Env) {
	t.Helper()

	if f.materialized {
		return
	}

	f.root, f.materialized = e.Root, true

	paths := make([]string, 0, len(f.known))
	for _, id := range f.known {
		paths = append(paths, f.knownPath(id))
	}

	for _, list := range f.knownAt {
		paths = append(paths, list...)
	}

	for _, path := range paths {
		if rel, err := filepath.Rel(e.Root, path); err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}

		if _, err := os.Lstat(path); err == nil {
			continue
		}

		require.NoError(t, os.MkdirAll(path, 0o755))
	}
}

func scanWith(t *testing.T, e env.Env, cfg config.Config, f facts) result {
	t.Helper()

	if ff, ok := f.(*fake); ok {
		ff.materialize(t, e)
	}

	m := &Module{facts: func(env.Env) facts { return f }}

	findings, rules, err := m.ScanRules(context.Background(), module.ScanOptions{Env: e, Config: cfg},
		func(ui.ScanEvent) {})
	require.NoError(t, err)

	r := result{
		t: t, env: e, findings: findings, rules: make(map[string]core.Rule), engine: safedelete.New(e),
		module: m, facts: f,
	}
	for _, rule := range rules {
		r.rules[rule.ID] = rule
	}

	return r
}

func scan(t *testing.T, e env.Env, f facts) result {
	t.Helper()

	return scanWith(t, e, config.Config{}, f)
}

// labels returns the labels of the findings of a rule.
func (r result) labels(rule string) []string {
	var out []string

	for _, f := range r.findings {
		if f.RuleID == rule {
			out = append(out, f.Label())
		}
	}

	return out
}

// find returns the finding with a label, under any rule.
func (r result) find(label string) core.Finding {
	r.t.Helper()

	for _, f := range r.findings {
		if f.Label() == label {
			return f
		}
	}

	r.t.Fatalf("no finding %q among %v", label, r.all())

	return core.Finding{}
}

func (r result) has(label string) bool {
	for _, f := range r.findings {
		if f.Label() == label {
			return true
		}
	}

	return false
}

func (r result) all() []string {
	out := make([]string, 0, len(r.findings))
	for _, f := range r.findings {
		out = append(out, f.RuleID+": "+f.Label())
	}

	return out
}

// verdict asks the engine whether it would act on a finding under the
// rule the scan wrote for it.
func (r result) verdict(label string) error {
	r.t.Helper()

	f := r.find(label)
	checks := r.engine.Plan([]safedelete.Item{{Rule: r.rules[f.RuleID], Finding: f}})

	return checks[0].Err
}

// goes lists the labels of the findings the engine would act on,
// each under the rule the scan wrote for it.
func (r result) goes() []string {
	var out []string

	for _, f := range r.findings {
		checks := r.engine.Plan([]safedelete.Item{{Rule: r.rules[f.RuleID], Finding: f}})
		if checks[0].Err == nil {
			out = append(out, f.Label())
		}
	}

	return out
}

// covers lists the labels of all findings of the scan that the engine
// would act on under one rule: what that rule lets go.
func (r result) covers(rule string) []string {
	var out []string

	for _, f := range r.findings {
		checks := r.engine.Plan([]safedelete.Item{{Rule: r.rules[rule], Finding: f}})
		if checks[0].Err == nil {
			out = append(out, f.Label())
		}
	}

	return out
}

// Rule IDs of the applications the fixtures install.
const (
	editorID = "uninstall-com-example-editor"
	viewerID = "uninstall-com-example-viewer"
)

// editor installs the application most tests are about.
func editor(t *testing.T, e env.Env) string {
	t.Helper()

	return install(t, e, "Applications/Editor.app", bundle{id: "com.example.editor", name: "Editor", version: "4.2"})
}

// uninstall does what "broom clean --rule <the editor's> --yes" does
// with a scan: it takes the findings of the rule that are selectable
// and not in use, asks the engine and then the module about them, and
// runs what both let go. It returns the results by label.
func (r result) uninstall() map[string]safedelete.Result {
	r.t.Helper()

	return r.uninstallRule(editorID)
}

// uninstallRule is uninstall for the application of any rule.
func (r result) uninstallRule(rule string) map[string]safedelete.Result {
	r.t.Helper()

	var items []safedelete.Item

	for _, f := range r.findings {
		if f.RuleID == rule && f.Selectable() && f.RunningApp == "" {
			items = append(items, safedelete.Item{Rule: r.rules[rule], Finding: f})
		}
	}

	var accepted []safedelete.Item

	for _, check := range r.engine.Plan(items) {
		if check.Err == nil {
			accepted = append(accepted, check.Item)
		}
	}

	out := make(map[string]safedelete.Result)

	var ready []safedelete.Item

	for _, check := range r.module.Prepare(module.ScanOptions{Env: r.env}, accepted) {
		if check.Err != nil {
			out[check.Item.Finding.Label()] = safedelete.Result{
				Item: check.Item, Outcome: safedelete.OutcomeRefused, Err: check.Err,
			}
		} else {
			ready = append(ready, check.Item)
		}
	}

	results, err := r.engine.Execute(context.Background(), ready, nil)
	require.NoError(r.t, err)

	for _, res := range results {
		out[res.Item.Finding.Label()] = res
	}

	return out
}

// trashed lists the labels of the results that went to the Trash.
func trashed(results map[string]safedelete.Result) []string {
	var out []string

	for label, res := range results {
		if res.Outcome == safedelete.OutcomeTrashed {
			out = append(out, label)
		}
	}

	return out
}
