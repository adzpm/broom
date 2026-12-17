package junk

// From the second round of the review of pull request #50 (79dfd8ed),
// kept: what holds for the variables, for Ollama's folder and for the
// guard of the Safari rules.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// The question of the second round: is a variable that points at or
// into the user's own folders refused, for every variable and every
// spelling the tools accept?
func TestRound2VariablesIntoTheUsersFolders(t *testing.T) {
	vars := map[string]string{
		"OLLAMA_MODELS":         ruleOllama,
		"HF_HOME":               ruleHuggingFace,
		"HF_HUB_CACHE":          ruleHuggingFace,
		"HUGGINGFACE_HUB_CACHE": ruleHuggingFace,
		"XDG_CACHE_HOME":        ruleHuggingFace,
	}
	places := [][]string{
		{"Documents"}, {"Documents", "llm"}, {"Documents", "a", "b", "c"},
		{"Desktop"}, {"Desktop", "llm"},
		{"Pictures"}, {"Pictures", "llm"},
		{"Downloads"}, {"Downloads", "llm"},
		{"Movies", "llm"}, {"Music", "llm"},
		{"Library", "Mobile Documents", "com~apple~CloudDocs", "llm"},
		{"Library", "CloudStorage", "GoogleDrive-x", "llm"},
		{".ssh", "x"}, {".gnupg"}, {"Library", "Keychains", "x"},
		{"Library"}, {"Library", "Application Support"},
	}

	for v, rule := range vars {
		for _, rel := range places {
			dir := filepath.Join(rel...)

			for spelling, value := range map[string]func(home string) string{
				"absolute":   func(home string) string { return filepath.Join(home, dir) },
				"tilde":      func(string) string { return "~/" + dir },
				"lower case": func(home string) string { return filepath.Join(home, strings.ToLower(dir)) },
				"upper case": func(home string) string { return filepath.Join(home, strings.ToUpper(dir)) },
				"slash":      func(home string) string { return filepath.Join(home, dir) + "/" },
				"dots":       func(home string) string { return home + "/x/../" + dir + "/./" },
			} {
				t.Run(v+" "+dir+" "+spelling, func(t *testing.T) {
					e := envtest.New(t)
					place := e.HomePath(rel...)

					// A store of each kind, wherever the rule would look.
					for _, sub := range []string{"", "hub", filepath.Join("huggingface", "hub")} {
						ollamaStore(t, filepath.Join(place, sub))
						envtest.Write(t, filepath.Join(place, sub, "models--org--name", "blobs", "x"), 4096)
					}

					ve := withVars(e, map[string]string{v: value(e.Home)})

					assert.Empty(t, ruleByID(t, ve, rule).Roots, "a root is declared")

					rows, listed := unscannedRows(run(t, ve, config.Config{}), rule)
					assert.Empty(t, listed, "something there is listed")
					require.Len(t, rows, 1)
					assert.Contains(t, rows[0].Note, v+"=", "the variable is named")
					assert.Equal(t, v, rows[0].Name)

					// And on the command line: a warning, no row.
					found, warnings := scanWarned(t, ve)
					assert.Empty(t, ofRule(found, rule))
					require.Len(t, warnings, 1)
					assert.Contains(t, warnings[0], v+"=")
				})
			}
		}
	}
}

// What is still allowed: a place of one's own inside the home folder,
// and inside a container such as ~/Library/Caches (the author's
// decision). The variable AT such a container is refused, although the
// rule would only look inside it.
func TestRound2VariablesThatAreAllowed(t *testing.T) {
	for name, tc := range map[string]struct {
		v       string
		rel     []string
		allowed bool
	}{
		"HF_HOME in a folder of one's own": {"HF_HOME", []string{"ai", "hf"}, true},
		"HF_HOME inside ~/Library/Caches":  {"HF_HOME", []string{"Library", "Caches", "huggingface"}, true},
		"HF_HUB_CACHE inside ~/.cache":     {"HF_HUB_CACHE", []string{".cache", "hub"}, true},
		"XDG_CACHE_HOME is ~/.cache":       {"XDG_CACHE_HOME", []string{".cache"}, true},
		// The rule over application caches looks through it already.
		"XDG_CACHE_HOME is ~/Library/Caches": {"XDG_CACHE_HOME", []string{"Library", "Caches"}, false},
		"HF_HOME inside ~/Public":            {"HF_HOME", []string{"Public", "hf"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			dir := e.HomePath(tc.rel...)
			ve := withVars(e, map[string]string{tc.v: dir})

			rows, _ := unscannedRows(run(t, ve, config.Config{}), ruleHuggingFace)
			if len(rows) > 0 {
				t.Logf("refused: %s", rows[0].Note)
			}

			assert.Equal(t, tc.allowed, len(rows) == 0)
		})
	}
}

// No route moves anything in Ollama's folder: the engine refuses the
// folder and every file in it under every rule of the junk cleanup.
func TestRound2NothingInOllamasFolderIsDeclared(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	store := e.HomePath(".ollama", "models")
	ollamaStore(t, store)

	var inside []string

	require.NoError(t, filepath.WalkDir(e.HomePath(".ollama"), func(p string, _ os.DirEntry, err error) error {
		inside = append(inside, p)

		return err
	}))
	require.Greater(t, len(inside), 8)

	engine := safedelete.New(e)

	for _, rule := range New().Rules(e) {
		for _, p := range inside {
			stamp, err := safedelete.Stamp(p)
			require.NoError(t, err)

			for _, d := range []core.Disposal{core.DisposalTrash, core.DisposalPermanent} {
				f := core.Finding{Module: ModuleID, RuleID: rule.ID, Path: p, Stamp: stamp, Disposal: d, Size: 1}
				check := engine.Plan([]safedelete.Item{{Rule: rule, Finding: f}})[0]
				require.Error(t, check.Err, "%s accepts %s", rule.ID, p)
			}
		}
	}

	// The scan finds one row there, and no other rule lists anything.
	for _, f := range run(t, e, config.Config{}) {
		if strings.HasPrefix(f.Path, e.HomePath(".ollama")) {
			assert.Equal(t, ruleOllama, f.RuleID)
			assert.Equal(t, stayListed, f.Stays)
			assert.False(t, f.Preselected())
		}
	}
}

// The folder entries are read and no file is opened: access times of a
// manifest in each tree, the manifest blob and a layer stay as they were.
func TestRound2OllamaOpensNothing(t *testing.T) {
	e := envtest.New(t)
	store := e.HomePath(".ollama", "models")
	ollamaStore(t, store)

	old := time.Date(2019, time.January, 1, 12, 0, 0, 0, time.UTC)

	var files []string

	require.NoError(t, filepath.WalkDir(store, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			files = append(files, p)

			return os.Chtimes(p, old, old)
		}

		return err
	}))
	require.NotEmpty(t, files)

	run(t, e, config.Config{})

	for _, p := range files {
		var st unix.Stat_t
		require.NoError(t, unix.Lstat(p, &st))
		assert.Equal(t, old.Unix(), st.Atim.Sec, p)
	}
}

// Still open, small: with OLLAMA_MODELS inside ~/.cache the folder is
// listed twice, once "listed only" and once as an entry of ~/.cache
// that goes to the Trash.
func TestRound2OllamaFolderInsideDotCache(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	store := e.HomePath(".cache", "ollama", "models")
	ollamaStore(t, store)

	ve := withVars(e, map[string]string{"OLLAMA_MODELS": store})
	found := run(t, ve, config.Config{})

	listed := ofRule(found, ruleOllama)
	require.Len(t, listed, 1)
	assert.Equal(t, stayListed, listed[0].Stays)

	for _, f := range ofRule(found, "dot-cache") {
		t.Logf("dot-cache lists %s (stays=%q, disposal=%s)", ve.Tilde(f.Path), f.Stays, f.Disposal)
		assert.NotEqual(t, e.HomePath(".cache", "ollama"), f.Path, "the folder broom only lists is offered by another rule")

		if f.Path == e.HomePath(".cache", "ollama") {
			for _, r := range clean(t, ve, items(t, ve, f)) {
				t.Logf("%s %s %v", r.Outcome, ve.Tilde(r.Item.Finding.Path), r.Err)
			}

			assert.DirExists(t, store, "and the engine moves it, models and all")
		}
	}
}

// The guard of the two Safari rules is on the rules the engine gets:
// Safari started, or a process that opened the file, after the scan
// keeps every file. (The author's test calls the guard by itself; with
// the line that puts it on a rule removed, that test still passes.)
func TestRound2SafariGuardIsOnTheRules(t *testing.T) {
	const safariBin = "/System/Volumes/Preboot/Cryptexes/App/System/Applications/Safari.app/Contents/MacOS/Safari"

	history := "Library/Safari/History.db"
	wal := "Library/Safari/History.db-wal"
	cookies := "Library/Containers/com.apple.Safari/Data/Library/Cookies/Cookies.binarycookies"

	for name, after := range map[string]struct {
		safari bool
		open   map[string]string
		kept   []string
	}{
		"Safari started since the scan": {safari: true, kept: []string{history, wal, cookies}},
		"an agent opened the history since": {
			open: map[string]string{history: "SafariHistoryAgent"}, kept: []string{history},
		},
		"nothing changed (the files do go)": {},
		"something maps the cookies since": {
			open: map[string]string{cookies: "com.apple.WebKit.Networking"}, kept: []string{cookies},
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			tree(t, e, map[string]int{history: 4096, wal: 4096, cookies: 4096})
			fakeHolders(t, e, nil, false)

			var found []core.Finding

			for _, f := range run(t, e, config.Config{}) {
				if f.RuleID == "safari-history" || f.RuleID == "safari-cookies" {
					require.Empty(t, f.RunningApp)

					found = append(found, f)
				}
			}

			require.Len(t, found, 3)

			// The world after the scan.
			later := e
			if after.safari {
				later.Procs = env.StaticProcesses([]env.Proc{{PID: 7, Path: safariBin}})
			}

			fakeHolders(t, e, after.open, false)

			for _, r := range clean(t, later, items(t, later, found...)) {
				rel, _ := filepath.Rel(e.Home, r.Item.Finding.Path)
				t.Logf("%-8s %s %v", r.Outcome, rel, r.Err)
			}

			for _, rel := range []string{history, wal, cookies} {
				kept := false
				for _, k := range after.kept {
					kept = kept || k == rel
				}

				assert.Equal(t, kept, envtest.Exists(t, e.HomePath(rel)), rel)
			}
		})
	}
}

// O1 of the second round: a folder a rule only lists is no other
// rule's entry. With OLLAMA_MODELS inside ~/.cache or ~/Library/Caches,
// the catch-all rules leave out the folder that holds the store, and
// Ollama's row is the only place it appears.
func TestAFolderARuleOnlyListsIsNoOtherRulesEntry(t *testing.T) {
	for name, tc := range map[string]struct {
		store []string
		rule  string
		entry string
	}{
		"in ~/.cache":          {[]string{".cache", "ollama", "models"}, "dot-cache", "ollama"},
		"in ~/Library/Caches":  {[]string{"Library", "Caches", "ollama", "models"}, "user-caches", "ollama"},
		"~/.cache itself kept": {[]string{".cache", "models"}, "dot-cache", "models"},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			store := e.HomePath(tc.store...)
			ollamaStore(t, store)
			envtest.Write(t, e.HomePath(".cache", "uv", "x"), 4096)
			envtest.Write(t, e.HomePath("Library", "Caches", "com.example.app", "x"), 4096)

			ve := withVars(e, map[string]string{"OLLAMA_MODELS": store})
			found := run(t, ve, config.Config{})

			listed := ofRule(found, ruleOllama)
			require.Len(t, listed, 1)
			assert.Equal(t, store, listed[0].Path)

			for _, f := range found {
				if f.RuleID == ruleOllama {
					continue
				}

				assert.False(t, f.Path == store || strings.HasPrefix(store, f.Path+"/") ||
					strings.HasPrefix(f.Path, store+"/"), "%s offers %s", f.RuleID, f.Path)
			}

			assert.NotContains(t, byRule(found)[tc.rule], tc.entry)
			assert.NotEmpty(t, byRule(found)["dot-cache"], "the rest of ~/.cache is still listed")
			assert.Contains(t, byRule(found)["user-caches"], "com.example.app")
		})
	}
}

// O2 of the second round: XDG_CACHE_HOME=~/Library/Caches is not
// scanned, with the true reason.
func TestXDGCacheHomeInLibraryCachesSaysWhy(t *testing.T) {
	e := envtest.New(t)
	envtest.Write(t, e.HomePath("Library", "Caches", "huggingface", "hub", "models--org--m", "blobs", "x"), 4096)

	ve := withVars(e, map[string]string{"XDG_CACHE_HOME": e.HomePath("Library", "Caches")})
	rows, listed := unscannedRows(run(t, ve, config.Config{}), ruleHuggingFace)
	assert.Empty(t, listed)
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Note, "already looks through")
	assert.NotContains(t, rows[0].Note, "protects")
}

// O3: a variable above a place of the denylist, not at it: ~/.docker
// holds Docker's credentials (~/.docker/config.json).
func TestAVariableAboveAProtectedPlace(t *testing.T) {
	e := envtest.New(t)

	for _, rel := range [][]string{{".docker"}, {".cargo"}, {".m2"}} {
		dir := e.HomePath(rel...)
		envtest.Write(t, filepath.Join(dir, "hub", "models--org--m", "blobs", "x"), 4096)

		ve := withVars(e, map[string]string{"HF_HOME": dir})
		rows, listed := unscannedRows(run(t, ve, config.Config{}), ruleHuggingFace)
		assert.Empty(t, listed, dir)
		require.Len(t, rows, 1, dir)
		assert.Contains(t, rows[0].Note, "keys or credentials", dir)
	}
}

// failingProcesses is a process list that cannot be had.
type failingProcesses struct{}

func (failingProcesses) Processes(context.Context) ([]env.Proc, error) {
	return nil, errNoProcesses
}

// O3: when the process list cannot be had right before a file goes,
// the guard of the Safari rules keeps it.
func TestSafariGuardWithoutAProcessList(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{"Library/Safari/History.db": 4096})
	fakeHolders(t, e, nil, false)

	found := ofRule(run(t, e, config.Config{}), "safari-history")
	require.Len(t, found, 1)

	later := e
	later.Procs = failingProcesses{}

	results := clean(t, later, items(t, later, found...))
	require.Len(t, results, 1)
	require.ErrorIs(t, results[0].Err, safedelete.ErrGuard)
	assert.FileExists(t, e.HomePath("Library", "Safari", "History.db"))
}

// O3: a link in /Applications named like an installer, to Apple's
// installer elsewhere, is not listed, and nothing of what it leads to
// is offered.
func TestALinkNamedLikeAnInstaller(t *testing.T) {
	e := envtest.New(t)
	elsewhere := filepath.Join(e.Root, "Volumes", "USB", "Install macOS Sequoia.app")
	envtest.Write(t, filepath.Join(elsewhere, "Contents", "SharedSupport", "SharedSupport.dmg"), 64*1024)
	require.NoError(t, os.WriteFile(filepath.Join(elsewhere, "Contents", "Info.plist"), []byte(
		`<plist version="1.0"><dict><key>CFBundleIdentifier</key>`+
			`<string>com.apple.InstallAssistant.macOSSequoia</string></dict></plist>`), 0o644))
	envtest.Symlink(t, elsewhere, e.SysPath("Applications", "Install macOS Sequoia.app"))

	assert.Empty(t, ofRule(run(t, e, config.Config{}), ruleInstallers))
	assert.False(t, isInstaller(e.SysPath("Applications", "Install macOS Sequoia.app")))
}

// O3: what lsof's answer counts as. Exit 1 is "nobody holds them" only
// when lsof printed nothing at all; with a message on standard error
// (a file it could not look at, a usage error), or any other failure,
// nobody can tell, which counts as held.
func TestWhatLsofsAnswerCountsAs(t *testing.T) {
	held, err := lsofAnswer(0, []byte("p42\ncSafari\nn/Users/a/Library/Safari/History.db\n"), nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"/Users/a/Library/Safari/History.db": "Safari"}, held)

	held, err = lsofAnswer(1, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, held, "nobody")

	for name, tc := range map[string]struct {
		code   int
		stderr string
	}{
		"exit 1 with a message":    {1, "lsof: status error on /x: No such file or directory"},
		"exit 1 with a usage line": {1, "lsof: unknown option\nusage: ..."},
		"killed by the time limit": {-1, ""},
		"another code":             {2, ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := lsofAnswer(tc.code, nil, []byte(tc.stderr))
			require.ErrorIs(t, err, errNoOpenFiles)
		})
	}

	// And an entry nobody can tell about is held back at the scan.
	e := envtest.New(t)
	tree(t, e, map[string]int{"Library/Safari/History.db": 4096})
	fakeHolders(t, e, nil, true)

	found := ofRule(run(t, e, config.Config{}), "safari-history")
	require.Len(t, found, 1)
	assert.NotEmpty(t, found[0].RunningApp)
}
