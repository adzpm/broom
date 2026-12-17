package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// An Ollama model goes by path with the layers it alone names, which
// the dry run lists as well; naming its rule takes nothing; and undo
// puts back a model that works.
func TestAnOllamaModelGoesWithItsLayersAndComesBack(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	models := e.HomePath(".ollama", "models")
	layer := func(c byte, size int) string {
		path := filepath.Join(models, "blobs", "sha256-"+strings.Repeat(string(c), 64))
		envtest.Write(t, path, size)

		return path
	}
	manifest := func(name string, layers ...byte) string {
		digests := make([]string, 0, len(layers)-1)
		for _, l := range layers[1:] {
			digests = append(digests, `{"digest":"sha256:`+strings.Repeat(string(l), 64)+`"}`)
		}

		path := filepath.Join(models, "manifests", "registry.ollama.ai", "library", name, "latest")
		envtest.Mkdir(t, filepath.Dir(path))
		require.NoError(t, os.WriteFile(path, []byte(`{"config":{"digest":"sha256:`+
			strings.Repeat(string(layers[0]), 64)+`"},"layers":[`+strings.Join(digests, ",")+`]}`), 0o644))

		return path
	}

	weights, shared, config, other := layer('a', 256*1024), layer('b', 4096), layer('c', 4096), layer('d', 4096)
	qwen := manifest("qwen3", 'c', 'a', 'b')
	keeps := manifest("gemma3", 'd', 'b')

	// Naming the rule takes nothing: every model is a judgment.
	out, err := run(t, e, "", false, "clean", "--rule", "ollama-models", "--yes")
	require.NoError(t, err, out)
	assert.FileExists(t, qwen)

	out, err = run(t, e, "", false, "clean", "--dry-run", "--path", qwen)
	require.NoError(t, err, out)

	for _, path := range []string{weights, config, qwen} {
		assert.Contains(t, out, e.Tilde(path), "the dry run names every file that goes")
	}

	assert.NotContains(t, out, e.Tilde(shared), "gemma3 names it")
	assert.NotContains(t, out, e.Tilde(other))

	out, err = run(t, e, "", false, "clean", "--path", qwen, "--yes")
	require.NoError(t, err, out)

	for _, gone := range []string{weights, config, qwen} {
		assert.NoFileExists(t, gone)
	}

	assert.FileExists(t, shared)
	assert.FileExists(t, keeps)

	out, err = run(t, e, "", false, "undo", "--last", "--yes")
	require.NoError(t, err, out)

	for _, back := range []string{weights, config, qwen, shared} {
		assert.FileExists(t, back, "undo puts back a model that works")
	}
}
