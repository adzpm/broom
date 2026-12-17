package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// installerFixture writes Apple's installer of macOS Sequoia into the
// applications of e.
func installerFixture(t *testing.T, path string) {
	t.Helper()

	envtest.Write(t, filepath.Join(path, "Contents", "SharedSupport", "SharedSupport.dmg"), 64*1024)
	require.NoError(t, os.WriteFile(filepath.Join(path, "Contents", "Info.plist"), []byte(
		`<plist version="1.0"><dict><key>CFBundleIdentifier</key>`+
			`<string>com.apple.InstallAssistant.macOSSequoia</string></dict></plist>`), 0o644))
}

// The command line of the rules this pull request added: nothing
// without --path, nothing by --rule (and it says why, and how), Ollama's
// folder by no route; by --path to the Trash, and back with undo. From
// the review of pull request 50.
func TestTheNewJunkRulesOnTheCommandLine(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	store := e.HomePath(".ollama", "models")
	envtest.Write(t, filepath.Join(store, "blobs", "sha256-"+strings.Repeat("a", 64)), 64*1024)
	envtest.Write(t, filepath.Join(store, "manifests", "registry.ollama.ai", "library", "qwen3", "latest"), 400)

	uv := e.HomePath(".cache", "uv")
	envtest.Write(t, filepath.Join(uv, "wheels", "x.whl"), 64*1024)
	envtest.Write(t, filepath.Join(uv, "CACHEDIR.TAG"), 64)

	token := e.HomePath(".cache", "huggingface", "token")
	envtest.Write(t, token, 40)

	hub := e.HomePath(".cache", "huggingface", "hub", "models--org--m")
	envtest.Write(t, filepath.Join(hub, "blobs", "x"), 64*1024)

	lms := e.HomePath(".lmstudio", "models", "pub", "repo")
	envtest.Write(t, filepath.Join(lms, "m.gguf"), 64*1024)

	gpt := e.HomePath("Library", "Application Support", "nomic.ai", "GPT4All", "m.gguf")
	envtest.Write(t, gpt, 64*1024)

	installer := e.SysPath("Applications", "Install macOS Sequoia.app")
	installerFixture(t, installer)

	ipsw := e.HomePath("Library", "iTunes", "iPhone Software Updates", "iPhone_18.ipsw")
	envtest.Write(t, ipsw, 64*1024)

	history := e.HomePath("Library", "Safari", "History.db")
	envtest.Write(t, history, 64*1024)
	envtest.Write(t, e.HomePath("Library", "Safari", "Bookmarks.plist"), 4096)

	byPath := []string{uv, hub, lms, gpt, installer}

	// Without --rule: only what is safe and selected. Of the new rules
	// that is the firmware, for good.
	out, err := run(t, e, "", false, "clean", "--dry-run")
	require.NoError(t, err, out)

	for _, p := range append(byPath, history, token, store) {
		assert.NotContains(t, out, e.Tilde(p))
	}

	assert.Contains(t, out, e.Tilde(ipsw))

	// --rule of a rule that goes by path only: nothing, and it says why
	// and how to take one.
	for _, rule := range []string{
		"dot-cache", "huggingface-models", "lmstudio-models", "gpt4all-models", "macos-installers",
	} {
		out, err = run(t, e, "", false, "clean", "--rule", rule, "--yes")
		require.NoError(t, err, out)
		assert.Contains(t, out, rule+" takes entries only by path: name each one with --path", rule)
	}

	out, err = run(t, e, "", false, "clean", "--rule", "ollama-models", "--yes")
	require.NoError(t, err, out)
	assert.Contains(t, out, "ollama-models only lists what it finds: nothing of it is removed")

	for _, p := range append(byPath, token, store) {
		assert.True(t, envtest.Exists(t, p), p)
	}

	// Ollama's folder by path: refused, it is listed only.
	out, err = run(t, e, "", false, "clean", "--path", store, "--yes")
	require.ErrorIs(t, err, ErrPathsRefused, out)
	assert.Contains(t, out, "listed only")
	assert.DirExists(t, store)

	// --path of what no rule lists, of the whole ~/.cache, of what
	// another rule takes by rule: refused.
	for _, p := range []string{e.HomePath(".cache", "huggingface"), e.HomePath(".cache"), history} {
		out, err = run(t, e, "", false, "clean", "--path", p, "--yes")
		require.Error(t, err, out)
	}

	assert.FileExists(t, token)
	assert.FileExists(t, history)

	// --path with --rule of another rule: nothing.
	_, err = run(t, e, "", false, "clean", "--path", uv, "--rule", "user-caches", "--yes")
	require.Error(t, err)
	assert.DirExists(t, uv)

	// --path: each to the Trash, and back.
	args := make([]string, 0, 2+2*len(byPath))
	args = append(args, "clean", "--yes")

	for _, p := range byPath {
		args = append(args, "--path", p)
	}

	out, err = run(t, e, "", false, args...)
	require.NoError(t, err, out)

	for _, p := range byPath {
		assert.False(t, envtest.Exists(t, p), p)
	}

	assert.FileExists(t, token)

	out, err = run(t, e, "", false, "undo", "--last", "--yes")
	require.NoError(t, err, out)

	for _, p := range byPath {
		assert.True(t, envtest.Exists(t, p), p)
	}

	// The Safari history: by its rule, for good, nothing else of Safari.
	out, err = run(t, e, "", false, "clean", "--rule", "safari-history", "--yes")
	require.NoError(t, err, out)
	assert.NoFileExists(t, history)
	assert.FileExists(t, e.HomePath("Library", "Safari", "Bookmarks.plist"))
}

// A place a variable names that is not scanned is a warning with the
// variable and the reason, not a line with a bare or relative path,
// and is not counted among what was found.
func TestAPlaceNotScannedIsAWarning(t *testing.T) {
	e := envtest.New(t)
	e.Vars = func(name string) string {
		if name == "HF_HOME" {
			return "relative/hf"
		}

		return ""
	}

	envtest.Write(t, e.HomePath("Library", "Caches", "com.example.app", "blob"), 4096)

	out, err := run(t, e, "", false, "scan")
	require.NoError(t, err, out)
	assert.Contains(t, out, "Warning: HF_HOME=relative/hf is not an absolute path, so broom does not look there.")
	assert.NotContains(t, out, "  relative/hf")
	assert.NotContains(t, out, "not scanned")

	out, err = run(t, e, "", false, "scan", "--json")
	require.NoError(t, err, out)
	assert.Contains(t, out, `"warnings": [`)
	assert.Contains(t, out, "HF_HOME=relative/hf is not an absolute path")
	assert.NotContains(t, out, `"path": "relative/hf"`)
}

// clean --help says how --rule and --path work for the rules that take
// their entries one by one.
func TestCleanHelpSaysHowEntriesAreTakenOneByOne(t *testing.T) {
	out, err := run(t, envtest.New(t), "", false, "clean", "--help")
	require.NoError(t, err, out)

	flat := strings.Join(strings.Fields(out), " ")
	assert.Contains(t, flat, "take nothing by --rule: name each entry with --path")
	assert.Contains(t, flat, "local AI models, macOS installers and the entries of ~/.cache")
}

// Ollama's rule says the same everywhere: it only lists and moves
// nothing, and its folder counts toward no total, in the text and in
// the JSON.
func TestARuleThatOnlyListsSaysSoEverywhere(t *testing.T) {
	e := envtest.New(t)
	store := e.HomePath(".ollama", "models")
	envtest.Write(t, filepath.Join(store, "blobs", "sha256-"+strings.Repeat("a", 64)), 512*1024)
	envtest.Write(t, filepath.Join(store, "manifests", "registry.ollama.ai", "library", "qwen3", "latest"), 400)
	envtest.Write(t, e.HomePath("Library", "Caches", "com.example.app", "blob"), 4096)

	out, err := run(t, e, "", false, "rules")
	require.NoError(t, err, out)

	line := ""

	for l := range strings.SplitSeq(out, "\n") {
		if strings.Contains(l, "ollama-models") {
			line = l
		}
	}

	assert.Contains(t, line, "listed only")
	assert.Contains(t, line, "nothing")
	assert.NotContains(t, line, "trash")
	assert.NotContains(t, line, "caution")

	out, err = run(t, e, "", false, "scan")
	require.NoError(t, err, out)
	assert.Contains(t, out, "Ollama models (ollama-models) · listed only · 0 items, 0 B")
	assert.Contains(t, out, "[stays: listed only]")
	assert.Contains(t, out, "Found 1 item,", "the folder is shown, not found to clean")

	out, err = run(t, e, "", false, "scan", "--json")
	require.NoError(t, err, out)

	var scanned struct {
		TotalSize int64 `json:"total_size"`
	}

	require.NoError(t, json.Unmarshal([]byte(out), &scanned))
	assert.Less(t, scanned.TotalSize, int64(512*1024))
}
