package junk

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/safedelete"
)

// Ollama keeps its models in one folder (~/.ollama/models, or
// $OLLAMA_MODELS): the layers of every model in blobs/, shared between
// models, and the names of the models in two trees, manifests/ of the
// older releases and manifests-v2/ of 0.40 and later (manifest/paths.go
// of github.com/ollama/ollama v0.40.23: legacyDirName and v2DirName),
// where a name is a link to a manifest that is itself a blob. Which
// layers a model still needs is decided from both trees and from
// manifest lists inside blobs. broom cannot be shown to read that the
// way the release in use does, so it does not remove anything of the
// folder: it lists it as one entry, with its size, the number of
// models its folders name, and the commands that remove a model.
// Nothing in the folder is opened.
const (
	ollamaLegacy = "manifests"
	ollamaV2     = "manifests-v2"
	// ollamaDepth is the depth of a name below either tree:
	// <registry>/<namespace>/<model>/<tag>.
	ollamaDepth = 4
)

// Ollama's registry has had two names; a model of either is the same.
var ollamaRegistries = []string{"registry.ollama.ai", "ollama.com"}

// Notes and the badge of the Ollama entry.
const (
	stayListed      = "listed only"
	noteOllamaCount = "The folders of Ollama name {count} models here."
	noteOllamaUse   = "broom only lists them: see them with ollama list, and remove one with ollama rm <model>."
	noteOllamaOther = "broom does not recognize how this folder is laid out, and only shows its size."
)

// ollama adds the rule over Ollama's folder of models. It declares no
// root: the engine refuses whatever is asked of it, and its one entry
// is listed only (core.Finding.Stays).
func (b *builder) ollama() {
	s := caution(ruleOllama, "Ollama models", catModels,
		"The folder where Ollama keeps its models, listed with its size and the number of models. "+
			"broom does not remove them: Ollama does, with ollama rm.",
		"Nothing: broom only lists this folder.")
	s.Disposal = core.DisposalNone

	dir, why := fromVar(b.env, "OLLAMA_MODELS")
	if why != nil {
		s.unscanned = append(s.unscanned, *why)
		b.add(s)

		return
	}

	store := orHome(b.env, dir, ".ollama", "models")
	// The folder is this rule's to show, and no other rule's to take:
	// the catch-all rules leave it out, and what holds it (claimed).
	s.listed = []string{store}
	s.list = func(s *spec) []candidate {
		if !realDir(b.env.Home, store) {
			return nil
		}

		return []candidate{{spec: s, path: store, name: b.env.Tilde(store)}}
	}
	s.fill = fillOllama
	b.add(s)
}

// fillOllama measures the folder and counts the models its trees name,
// from the folder entries alone.
func fillOllama(ctx context.Context, c candidate, f *core.Finding, links *fsscan.Links) bool {
	stamp, err := safedelete.Stamp(c.path)
	if err != nil {
		return false
	}

	usage, err := fsscan.Measure(ctx, c.path, links)
	if err != nil {
		return false
	}

	f.Stamp, f.Size, f.Files, f.Access = stamp, usage.Bytes, usage.Entries, usage.Access()
	f.Stays = stayListed

	names, known := ollamaNames(c.path)
	if !known {
		f.Note = noteOllamaOther

		return true
	}

	f.Note = joinNote(strings.ReplaceAll(noteOllamaCount, "{count}", strconv.Itoa(names)), noteOllamaUse)

	return true
}

// ollamaNames counts the models the two trees name, a model named in
// both once. It reports false when neither tree is there, or blobs/ is
// missing: then the layout is not one broom knows.
func ollamaNames(store string) (int, bool) {
	if !isDir(filepath.Join(store, "blobs")) {
		return 0, false
	}

	names := make(map[string]bool)
	known := false

	for _, tree := range []string{ollamaLegacy, ollamaV2} {
		root := filepath.Join(store, tree)
		if !isDir(root) {
			continue
		}

		known = true

		walkNames(root, nil, func(parts []string) {
			registry := parts[0]
			for _, r := range ollamaRegistries {
				if strings.EqualFold(registry, r) {
					registry = ollamaRegistries[0]
				}
			}

			names[strings.Join(append([]string{registry}, parts[1:]...), "/")] = true
		})
	}

	return len(names), known
}

// walkNames calls found with the path segments of every entry at the
// depth of a name, a file or a link, by reading directories only.
// Entries whose names start with a dot (.DS_Store, which Finder
// leaves) are not names, and Ollama skips them too.
func walkNames(dir string, parts []string, found func([]string)) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}

		next := append(append([]string(nil), parts...), entry.Name())

		switch {
		case len(next) == ollamaDepth:
			if !entry.IsDir() {
				found(next)
			}
		case entry.IsDir():
			walkNames(filepath.Join(dir, entry.Name()), next, found)
		}
	}
}
