package junk

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/plist"
	"github.com/adzpm/broom/internal/safedelete"
)

// How Ollama keeps its models (github.com/ollama/ollama, server/
// manifest.go and layer.go): below its models folder, a manifest per
// model and tag in manifests/<registry>/<namespace>/<model>/<tag>, a
// small JSON file that names the layers of the model by digest, and the
// layers themselves in blobs/sha256-<hex>, shared by every model that
// names them. Ollama deletes, when it starts, the layers no manifest
// names. So a model goes as its manifest and the layers no model that
// stays names, the layers first; a layer it shares with another model
// stays, and goes with the last model that names it.
const (
	ollamaManifests = "manifests"
	ollamaBlobs     = "blobs"
	// ollamaDepth is the depth of a manifest below manifests/.
	ollamaPattern = "*/*/*/*"
	// ollamaManifestLimit bounds what is read of a manifest. A real one
	// is a few hundred bytes.
	ollamaManifestLimit = 1 << 20
	// ollamaRegistry and ollamaLibrary are left out of a model's name,
	// the way the ollama command leaves them out.
	ollamaRegistry = "registry.ollama.ai"
	ollamaLibrary  = "library"
)

// digest is the form of a layer's digest in a manifest. Nothing else is
// made into a path.
var digest = regexp.MustCompile(`^sha256:([0-9a-f]{64})$`)

// Notes and reasons of the Ollama rule.
const (
	noteOllamaShared  = "Some of its layers are used by other models as well: they stay, and its size leaves them out."
	noteOllamaMissing = "Some of its layers are missing, so Ollama cannot run it as it is."
	noteOllamaUnread  = "broom could not read every manifest in this Ollama folder, so it cannot tell which layers " +
		"the models share. No model is offered until it can."
	stayUnread = "not read"
)

// Why a model or a layer stays after all.
var (
	errModelStays = errors.New("the model it belongs to stays, so it stays too")
	errLayerStays = errors.New("one of its layers cannot go, so the model stays")
	errLayerLeft  = errors.New("one of its layers is still in place and no other model uses it, so the model stays")
	errLayerUsed  = errors.New("a model that stays uses this layer now")
	errUnread     = errors.New("broom could not read every manifest of Ollama, so it cannot tell which layers are shared")
)

// ollama adds the rule over Ollama's models. Its entries are the
// manifests; the layers are declared to the engine and go as parts of
// the models (core.Finding.Parts). While Ollama runs, every model of
// it counts as in use: broom cannot tell which one it has loaded
// without asking Ollama itself, and does not run it.
func (b *builder) ollama() {
	owner := core.App{
		Name: "Ollama", BundleIDs: []string{"com.electron.ollama"}, Bundles: []string{"Ollama.app"},
		Executables: []string{"ollama"},
	}

	s := toTrash(caution(ruleOllama, "Ollama models", catModels,
		"Models Ollama downloaded or created, one entry per model and tag: its manifest, and the layers "+
			"no other model uses. Layers another model uses stay for it.",
		lossModel, owner))

	dir, why := fromVar(b.env, "OLLAMA_MODELS")
	if why != nil {
		s.unscanned = append(s.unscanned, *why)
		b.add(s)

		return
	}

	dir = orHome(b.env, dir, ".ollama", "models")
	store := &ollamaStore{dir: dir, home: b.env.Home}

	s.list = store.list
	s.fill = store.fill
	s.inspect = func(_ candidate, f *core.Finding, _ env.Snapshot) { store.lastRead(f) }
	b.add(s,
		target{root: filepath.Join(dir, ollamaManifests), pattern: ollamaPattern},
		target{root: filepath.Join(dir, ollamaBlobs), pattern: "sha256-*", declared: true})
}

// ollamaStore is what a scan learned of one models folder of Ollama.
type ollamaStore struct {
	dir string
	// home is where the way to dir is checked from: a link on the way
	// (~/.ollama/models moved to another disk and linked back) is not
	// followed. Empty when the store is read again by a guard, whose
	// files the engine checks itself.
	home string

	// layers lists the layers each manifest names, by path; users the
	// manifests that name each layer.
	layers map[string][]string
	users  map[string][]string
	// unread is set when a manifest could not be read or understood:
	// then nobody can tell which layers are shared.
	unread bool
}

// list finds the manifests and reads them all, before anything is
// measured: whether a layer is shared is a question about all of them.
func (o *ollamaStore) list(s *spec) []candidate {
	manifests := filepath.Join(o.dir, ollamaManifests)
	if !isDir(manifests) || (o.home != "" && !realDir(o.home, manifests)) {
		return nil
	}

	paths, denied := expand(manifests, strings.Split(ollamaPattern, "/"))

	out := make([]candidate, 0, len(paths)+len(denied))
	for _, dir := range denied {
		out = append(out, candidate{spec: s, path: dir, name: label(manifests, dir), denied: true})
		o.unread = true
	}

	o.layers, o.users = make(map[string][]string), make(map[string][]string)

	for _, p := range paths {
		layers, ok := o.read(p)
		if !ok {
			o.unread = true
		}

		o.layers[p] = layers
		for _, l := range layers {
			o.users[l] = append(o.users[l], p)
		}

		out = append(out, candidate{spec: s, path: p, name: modelName(manifests, p)})
	}

	return out
}

// manifest is the part of an Ollama manifest broom reads.
type manifest struct {
	Config struct {
		Digest string `json:"digest"`
	} `json:"config"`
	Layers []struct {
		Digest string `json:"digest"`
	} `json:"layers"`
}

// read returns the paths of the layers a manifest names. A manifest
// that is not a regular file, is too large, is not JSON or names a
// layer in a form Ollama does not write is not understood.
func (o *ollamaStore) read(path string) ([]string, bool) {
	data, err := plist.ReadRegular(path, ollamaManifestLimit)
	if err != nil {
		return nil, false
	}

	var m manifest
	if json.Unmarshal(data, &m) != nil || m.Config.Digest == "" {
		return nil, false
	}

	digests := []string{m.Config.Digest}
	for _, l := range m.Layers {
		digests = append(digests, l.Digest)
	}

	var layers []string

	for _, d := range digests {
		hex := digest.FindStringSubmatch(d)
		if hex == nil {
			return nil, false
		}

		l := filepath.Join(o.dir, ollamaBlobs, "sha256-"+hex[1])
		if !slices.Contains(layers, l) {
			layers = append(layers, l)
		}
	}

	return layers, true
}

// fill measures a model: its manifest, and its layers as parts. The
// size of the model is what removing it frees: the manifest and the
// layers no other model names.
func (o *ollamaStore) fill(ctx context.Context, c candidate, f *core.Finding, links *fsscan.Links) bool {
	stamp, err := safedelete.Stamp(c.path)
	if err != nil {
		return false
	}

	usage, err := fsscan.Measure(ctx, c.path, links)
	if err != nil {
		return false
	}

	f.Stamp, f.Size, f.Files, f.Access = stamp, usage.Bytes, usage.Entries, usage.Access()

	if o.unread {
		f.Stays, f.Note = stayUnread, noteOllamaUnread

		return true
	}

	var shared, missing bool

	for _, l := range o.layers[c.path] {
		part, ok := o.part(ctx, c, l, links)
		if !ok {
			missing = true

			continue
		}

		if len(part.Shared) > 0 {
			shared = true
		} else {
			f.Size += part.Size
			f.Files += part.Files
		}

		f.Parts = append(f.Parts, part)
	}

	if shared {
		f.Note = joinNote(f.Note, noteOllamaShared)
	}

	if missing {
		f.Note = joinNote(f.Note, noteOllamaMissing)
	}

	return true
}

// part measures one layer of a model.
func (o *ollamaStore) part(ctx context.Context, c candidate, layer string, links *fsscan.Links) (core.Part, bool) {
	stamp, err := safedelete.Stamp(layer)
	if err != nil || stamp.Type.IsDir() {
		return core.Part{}, false
	}

	usage, err := fsscan.Measure(ctx, layer, links)
	if err != nil {
		return core.Part{}, false
	}

	var others []string

	for _, u := range o.users[layer] {
		if u != c.path {
			others = append(others, u)
		}
	}

	part := core.Part{Shared: others}
	part.Path, part.Name = layer, c.name+": "+filepath.Base(layer)[:len("sha256-")+12]
	part.Size, part.Files, part.Access, part.Stamp = usage.Bytes, usage.Entries, usage.Access(), stamp

	return part, true
}

// lastRead notes when the largest layer of a model, its weights, was
// last read: Ollama reads it when it loads the model. The manifests are
// read by the scan itself and say nothing.
func (o *ollamaStore) lastRead(f *core.Finding) {
	var largest core.Part

	for _, p := range f.Parts {
		if p.Size > largest.Size {
			largest = p
		}
	}

	if largest.Path == "" {
		return
	}

	lastRead(candidate{path: largest.Path}, f, env.Snapshot{})
}

// modelName is the name the ollama command gives the model of a
// manifest: llama3:8b, or with its namespace and registry when they
// are not Ollama's own.
func modelName(manifests, path string) string {
	rel, err := filepath.Rel(manifests, path)
	if err != nil {
		return filepath.Base(path)
	}

	parts := strings.Split(rel, string(filepath.Separator))

	const depth = 4
	if len(parts) != depth {
		return rel
	}

	registry, namespace, model, tag := parts[0], parts[1], parts[2], parts[3]

	switch {
	case registry == ollamaRegistry && namespace == ollamaLibrary:
		return model + ":" + tag
	case registry == ollamaRegistry:
		return namespace + "/" + model + ":" + tag
	default:
		return registry + "/" + namespace + "/" + model + ":" + tag
	}
}
