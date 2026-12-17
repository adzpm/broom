package junk

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
)

// Rules of local AI models.
const (
	ruleOllama      = "ollama-models"
	ruleLMStudio    = "lmstudio-models"
	ruleHuggingFace = "huggingface-models"
	ruleGPT4All     = "gpt4all-models"
)

// catModels groups the rules over models that programs run on this Mac.
const catModels = "Local AI models"

// lossModel is what removing a model costs: the time to download it,
// or the model itself when it was made here.
const lossModel = "A model has to be downloaded again, and one you made or fine-tuned yourself cannot be. " +
	"Models go to the Trash, not away."

// noteLastRead says when a model's files were last read, by their
// access time: what loads a model reads them.
const noteLastRead = "Its files were last read on {date}."

// modelRules are the rules whose entries are taken only by path: every
// model is a judgment of its own. Ollama's folder is taken neither way.
var modelRules = []string{ruleOllama, ruleLMStudio, ruleHuggingFace, ruleGPT4All}

// models adds the rules over the models of LM Studio, the Hugging Face
// hub and GPT4All: one entry per model, never selected for the user, to
// the Trash; and the one over Ollama's folder, which is listed only. A
// folder an environment variable names (OLLAMA_MODELS, HF_HOME and its
// kin) is looked at only where place allows; otherwise the rule says
// the place was not scanned.
func (b *builder) models() {
	b.ollama()

	lmstudio := toTrash(caution(ruleLMStudio, "LM Studio models", catModels,
		"Models LM Studio downloaded, one folder per model, in ~/.lmstudio/models and, from older versions, "+
			"~/.cache/lm-studio/models.",
		lossModel, app("LM Studio", "ai.elementlabs.lmstudio", "LM Studio.app")))
	lmstudio.inspect = lastRead
	b.add(lmstudio,
		b.at(".lmstudio/models", "*/*"),
		b.at(".cache/lm-studio/models", "*/*"))

	hub := toTrash(caution(ruleHuggingFace, "Hugging Face models", catModels,
		"Models in the cache of the Hugging Face hub, which Transformers, MLX and other tools share: "+
			"one folder per model, with every revision of it. Links inside are moved with the folder, "+
			"never followed.",
		lossModel))
	hub.inspect = lastRead

	dir, why := b.hubCache()
	if why != nil {
		hub.unscanned = append(hub.unscanned, *why)
	}

	var targets []target
	if dir != "" {
		targets = append(targets, target{root: dir, pattern: "models--*"})
	}

	b.add(hub, targets...)

	gpt4all := toTrash(caution(ruleGPT4All, "GPT4All models", catModels,
		"Model files (.gguf) GPT4All downloaded to its folder in ~/Library/Application Support.",
		lossModel, core.App{Name: "GPT4All", Bundles: []string{"gpt4all.app"}}))
	gpt4all.inspect = lastRead
	b.add(gpt4all, b.at("Library/Application Support/nomic.ai/GPT4All", "*.gguf"))
}

// hubCache is the folder of the Hugging Face hub cache, the way the
// huggingface_hub library finds it (constants.py): HF_HUB_CACHE, else
// HUGGINGFACE_HUB_CACHE, its older name, else HF_HOME/hub, where
// HF_HOME is XDG_CACHE_HOME/huggingface when it is not set itself,
// else ~/.cache/huggingface/hub. The library expands a leading ~ in
// each. The first variable that is set decides, and when it may not be
// looked at, nothing is.
func (b *builder) hubCache() (string, *unscanned) {
	for _, v := range []struct {
		name string
		elem []string
	}{
		{"HF_HUB_CACHE", nil},
		{"HUGGINGFACE_HUB_CACHE", nil},
		{"HF_HOME", []string{"hub"}},
		{"XDG_CACHE_HOME", []string{"huggingface", "hub"}},
	} {
		if b.env.Var(v.name) == "" {
			continue
		}

		return fromVar(b.env, v.name, v.elem...)
	}

	return b.env.HomePath(".cache", "huggingface", "hub"), nil
}

// lastRead notes when the files of a model were last read, on the
// date of the time zone broom runs in (newestRead gives local times).
func lastRead(_ context.Context, c candidate, f *core.Finding, _ env.Snapshot) {
	if f.Access == core.AccessNone {
		return
	}

	if at := newestRead(c.path); !at.IsZero() {
		f.Note = joinNote(f.Note, strings.ReplaceAll(noteLastRead, "{date}", at.Format(time.DateOnly)))
	}
}

// maxReadLook bounds how many files newestRead looks at.
const maxReadLook = 10_000

// newestRead returns the latest access time of the regular files at or
// below path, without following a link and without leaving its volume.
func newestRead(path string) time.Time {
	var (
		newest time.Time
		seen   int
		top    unix.Stat_t
	)

	if unix.Lstat(path, &top) != nil {
		return newest
	}

	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || seen >= maxReadLook {
			return filepath.SkipDir
		}

		var st unix.Stat_t
		if unix.Lstat(p, &st) != nil || st.Dev != top.Dev {
			if d.IsDir() {
				return filepath.SkipDir
			}

			return nil
		}

		seen++

		if st.Mode&unix.S_IFMT == unix.S_IFREG {
			if at := time.Unix(st.Atim.Unix()); at.After(newest) {
				newest = at
			}
		}

		return nil
	})

	return newest
}

// joinNote adds a sentence to a note.
func joinNote(note, more string) string {
	if note == "" {
		return more
	}

	return note + " " + more
}

// isDir reports whether path is a directory, not a link to one.
func isDir(path string) bool {
	info, err := os.Lstat(path)

	return err == nil && info.IsDir()
}
