package junk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/safedelete"
)

// prepare is the module's say about the items the engine accepted. It
// keeps an Ollama model and its layers together: a layer goes only with
// every model of the run it belongs to, and a model only when every
// layer that goes with it was accepted, so that no model is left naming
// a layer that is gone, and no layer is left that no model names (Ollama
// deletes such a layer for good when it starts, and broom undo could not
// bring it back). What goes gets a guard, which reads the manifests again
// right before each file moves. Every other item passes as it is.
func prepare(items []safedelete.Item) []safedelete.Check {
	reasons := holdBack(items)
	ok := func(path string) bool { return reasons[path] == nil }

	run := make(map[string]bool)

	for _, it := range items {
		if it.Finding.RuleID == ruleOllama && !safedelete.IsPart(it.Finding) && ok(it.Finding.Path) {
			run[it.Finding.Path] = true
		}
	}

	checks := make([]safedelete.Check, 0, len(items))

	for _, it := range items {
		check := safedelete.Check{Item: it, Err: reasons[it.Finding.Path]}

		if check.Err == nil && it.Finding.RuleID == ruleOllama {
			if safedelete.IsPart(it.Finding) {
				check.Item.Rule.Guard = layerGuard(run)
			} else {
				check.Item.Rule.Guard = manifestGuard
			}
		}

		checks = append(checks, check)
	}

	return checks
}

// holdBack says, by path, which Ollama items stay and why, until
// nothing more changes: a layer that stays keeps its model, and a model
// that stays keeps the layers that would have gone with it.
func holdBack(items []safedelete.Item) map[string]error {
	reasons := make(map[string]error)
	going := make(map[string]bool, len(items))

	for _, it := range items {
		going[it.Finding.Path] = true
	}

	ok := func(path string) bool { return going[path] && reasons[path] == nil }

	for changed := true; changed; {
		changed = false

		for _, it := range items {
			f := it.Finding
			if f.RuleID != ruleOllama || !ok(f.Path) {
				continue
			}

			if why := stays(f, ok); why != nil {
				reasons[f.Path], changed = why, true
			}
		}
	}

	return reasons
}

// stays says why an item of the Ollama rule cannot go with the others,
// or nil.
func stays(f core.Finding, ok func(string) bool) error {
	switch {
	case f.Stays != "":
		// Listed only: the manifests could not all be read.
		return errUnread
	case safedelete.IsPart(f):
		if !allOK(f.PartOf, ok) {
			return errModelStays
		}
	default:
		// Every layer that goes with it must go: those it names alone,
		// and those it shares only with models of this run. The engine
		// may have refused one already, and then it is not among the
		// items at all.
		for _, part := range f.Parts {
			if allOK(part.Shared, ok) && !ok(part.Path) {
				return errLayerStays
			}
		}
	}

	return nil
}

func allOK(paths []string, ok func(string) bool) bool {
	for _, p := range paths {
		if !ok(p) {
			return false
		}
	}

	return true
}

// storeOfLayer and storeOfManifest find the models folder of Ollama
// from one of its files.
func storeOfLayer(path string) *ollamaStore {
	return &ollamaStore{dir: filepath.Dir(filepath.Dir(path))}
}

func storeOfManifest(path string) *ollamaStore {
	dir := path
	for range len(strings.Split(ollamaPattern, "/")) + 1 {
		dir = filepath.Dir(dir)
	}

	return &ollamaStore{dir: dir}
}

// reread reads every manifest of the store as it is now.
func (o *ollamaStore) reread() bool {
	o.list(&spec{})

	return !o.unread
}

// layerGuard lets a layer go only when every model that names it right
// now goes in this run (they go after their layers).
func layerGuard(run map[string]bool) func(context.Context, core.Finding) error {
	return func(_ context.Context, f core.Finding) error {
		o := storeOfLayer(f.Path)
		if !o.reread() {
			return errUnread
		}

		for _, m := range o.users[f.Path] {
			if !run[m] {
				return errLayerUsed
			}
		}

		return nil
	}
}

// manifestGuard lets a model go only when none of the layers it names
// is left behind with no model to name it: each is gone (it went
// before, as a part of the model), or another model names it.
func manifestGuard(_ context.Context, f core.Finding) error {
	o := storeOfManifest(f.Path)
	if !o.reread() {
		return errUnread
	}

	for _, l := range o.layers[f.Path] {
		if !exists(l) {
			continue
		}

		if !slices.ContainsFunc(o.users[l], func(m string) bool { return m != f.Path }) {
			return errLayerLeft
		}
	}

	return nil
}

// exists reports whether anything, a link included, is at path.
func exists(path string) bool {
	_, err := os.Lstat(path)

	return err == nil
}
