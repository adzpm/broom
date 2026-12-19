package junk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
)

// What a process of the user holds open is in use, whoever it is.
//
// Whether an application runs tells only of applications, and only by
// a name: a log that a background agent keeps writing (~/Library/Logs/
// agent.log), a cache a command-line program holds open, a socket a
// daemon listens on in its cache folder, the shared cache a booted
// simulator maps, none is named after a running application. So every
// rule that removes for good also asks which files the user's
// processes hold open (lsof): an entry that is, or holds, such a file
// is in use by that process, and is not selected for the user. Removed,
// a file that is open goes from the folder and not from the disk: the
// process keeps writing into it unseen, or fails when it opens the
// next file it expects there.
//
// lsof is asked once a scan, for every open file of the user's
// processes, and again, right before the confirmation and right before
// each removal, as the engine asks the rule's guard: a list that is
// older than openFresh is asked for again. Without an answer an entry
// may be open: it is not selected, and the guard leaves it.

// openFresh is how long one answer of lsof stands for the guard of the
// next entry: a clean of many entries asks it about once in this time,
// not once an entry.
const openFresh = time.Second

// onceAScan is how long an answer stands for a scan, and for the check
// before the confirmation: all of it.
const onceAScan = time.Duration(math.MaxInt64)

// openFilesFor returns how to list the files the user's processes hold
// open, by path, with the name of a process holding each: lsof on the
// real machine; in a sandbox or a test, which never ask the tools of
// the real machine, what the sandbox's OpenFilesFile says.
var openFilesFor = func(e env.Env) func(ctx context.Context) (map[string]string, error) {
	if e.Sandboxed {
		return func(context.Context) (map[string]string, error) { return sandboxOpenFiles(e.Root) }
	}

	return func(ctx context.Context) (map[string]string, error) { return systemOpenFiles(ctx, e.UID) }
}

// OpenFilesFile is the file at the root of a sandbox that says what
// the sandbox's processes hold open, in place of lsof: "open" maps a path below the
// sandbox's root to the name of the process that holds it, and an
// "error" makes the look fail, as lsof that cannot be run does. Without
// the file nothing is open.
const OpenFilesFile = "open-files.json"

// errSandboxOpenFiles is the failure a sandbox's OpenFilesFile asks for.
var errSandboxOpenFiles = errors.New("the sandbox says the open files cannot be read")

// sandboxOpenFiles reads a sandbox's OpenFilesFile.
func sandboxOpenFiles(root string) (map[string]string, error) {
	data, err := os.ReadFile(filepath.Join(root, OpenFilesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}

	if err != nil {
		return nil, err
	}

	var file struct {
		Open  map[string]string `json:"open"`
		Error string            `json:"error"`
	}

	err = json.Unmarshal(data, &file)
	if err != nil {
		return nil, err
	}

	if file.Error != "" {
		return nil, fmt.Errorf("%w: %s", errSandboxOpenFiles, file.Error)
	}

	open := make(map[string]string, len(file.Open))
	for rel, name := range file.Open {
		open[filepath.Join(root, filepath.FromSlash(rel))] = name
	}

	return open, nil
}

// openFiles is what one look at the open files saw, shared by the
// rules of a scan.
type openFiles struct {
	list func(ctx context.Context) (map[string]string, error)
	now  func() time.Time

	mu    sync.Mutex
	at    time.Time
	asked bool
	paths []string // sorted
	names map[string]string
	err   error
}

func newOpenFiles(e env.Env) *openFiles {
	return &openFiles{list: openFilesFor(e), now: time.Now}
}

// look asks again when the last answer is older than fresh, or when
// there is none.
func (o *openFiles) look(ctx context.Context, fresh time.Duration) {
	if o.asked && o.now().Sub(o.at) < fresh {
		return
	}

	names, err := o.list(ctx)
	if ctx.Err() != nil {
		// A canceled scan says nothing about the files: ask again.
		o.asked = false

		return
	}

	o.asked, o.at, o.names, o.err = true, o.now(), names, err
	o.paths = o.paths[:0]

	for p := range names {
		o.paths = append(o.paths, filepath.Clean(p))
	}

	slices.Sort(o.paths)
}

// holder names a process that holds the entry at path open, or a file
// in it, or "" when none does. An error means nobody can tell.
func (o *openFiles) holder(ctx context.Context, path string, fresh time.Duration) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.look(ctx, fresh)

	if !o.asked {
		return "", ctx.Err()
	}

	if o.err != nil {
		return "", o.err
	}

	return o.within(path), nil
}

// within finds an open path that is path, or lies below it.
func (o *openFiles) within(path string) string {
	path = filepath.Clean(path)

	i, found := slices.BinarySearch(o.paths, path)
	if found {
		return o.names[o.paths[i]]
	}

	// Below path: the paths that start with it and a separator sort
	// right after it, before any other name that starts with it.
	prefix := path + string(filepath.Separator)

	j, _ := slices.BinarySearch(o.paths, prefix)
	if j < len(o.paths) && strings.HasPrefix(o.paths[j], prefix) {
		return o.names[o.paths[j]]
	}

	return ""
}

// noteOpenFilesUnknown is the note of an entry when lsof could not be
// asked: the same as the scan's warning.
const noteOpenFilesUnknown = core.WarnOpenFilesUnknown + "."

// failed reports whether the last look at the open files had no answer.
func (o *openFiles) failed() bool {
	o.mu.Lock()
	defer o.mu.Unlock()

	return o.asked && o.err != nil
}

// heldOpen marks an entry that a process holds open as in use, by the
// name of the process, at the scan.
func (o *openFiles) heldOpen(ctx context.Context, path string, f *core.Finding) {
	if f.RunningApp != "" || f.Access == core.AccessNone {
		return
	}

	name, err := o.holder(ctx, path, onceAScan)

	switch {
	case err != nil && ctx.Err() == nil:
		f.RunningApp, f.Note = core.OpenFilesUnknown, noteOpenFilesUnknown
	case name != "":
		f.RunningApp = name
	}
}

// notHeldOpen is the guard of a rule that asks which files are open:
// right before an entry goes, no process may hold it open, unless the
// scan said it was in use and it was taken all the same (checked by
// hand, or with --include-running), as the flow lets such an entry go.
// It comes after the rule's own guard, when the rule has one.
func (o *openFiles) notHeldOpen(
	own func(context.Context, core.Finding) error,
) func(context.Context, core.Finding) error {
	return func(ctx context.Context, f core.Finding) error {
		if own != nil {
			if err := own(ctx, f); err != nil {
				return err
			}
		}

		if f.RunningApp != "" {
			return nil
		}

		name, err := o.holder(ctx, f.Path, openFresh)

		switch {
		case err != nil:
			return errMaybeOpen
		case name != "":
			return heldOpenError{by: name}
		}

		return nil
	}
}

// openFailed reports whether the rules of a scan asked which files are
// open and had no answer.
func openFailed(all []spec) bool {
	for i := range all {
		if all[i].open != nil {
			return all[i].open.failed()
		}
	}

	return false
}

// inUse tells, right before the confirmation, which of the findings of
// the rules that ask a process holds open: one fresh look for all.
func inUse(e env.Env) func(ctx context.Context, findings []core.Finding) (map[string]string, error) {
	return func(ctx context.Context, findings []core.Finding) (map[string]string, error) {
		asks := make(map[string]bool)

		for _, s := range specs(e) {
			asks[s.ID] = s.open != nil
		}

		o := newOpenFiles(e)
		out := make(map[string]string)

		for _, f := range findings {
			if !asks[f.RuleID] || !f.OnDisk() {
				continue
			}

			name, err := o.holder(ctx, f.Path, onceAScan)
			if err != nil {
				return out, err
			}

			if name != "" {
				out[f.Path] = name
			}
		}

		return out, nil
	}
}
