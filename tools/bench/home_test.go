package bench

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"io/fs"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// The home of the benchmark: what a developer's Mac holds after a year,
// written from a table, deterministically from a seed. Every item of the
// table is one thing a person would point at ("Chrome's disk cache", "the
// node_modules of shop-web"), with how many files it holds, how many bytes,
// how they are laid out, and how old they are. The table is the
// documentation of the data: docs/BENCHMARKS.md lists it.

// DefaultSeed is the seed of the published runs.
const DefaultSeed = 20270112

// Item is one entry of the manifest.
type Item struct {
	// Group is what the item is, for the tables: cache, log, trash,
	// artifact, app, leftover, orphan, installer, large, duplicate, user.
	Group string `json:"group"`
	// Kind names it more closely: "Chrome disk cache", "node_modules".
	Kind string `json:"kind"`
	// Path is absolute.
	Path string `json:"path"`
	// Files and Bytes are what was written (bytes of content, not blocks).
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
	// AgeMin and AgeMax are the ages of its files in days.
	AgeMin int `json:"age_min_days"`
	AgeMax int `json:"age_max_days"`
	// Skipped: files of the table not written because a file of that name
	// was there already, in a folder the machine had (it is in Before).
	Skipped int `json:"skipped,omitempty"`
	// Before: the files the item's folder held before it was written (the
	// runner has some of these folders already: Homebrew's downloads, pip's
	// cache). They are not the benchmark's and are left out of what a tool
	// is said to have found of the item. Paths relative to Path.
	Before []string `json:"before,omitempty"`
}

// Manifest is what home wrote.
type Manifest struct {
	Seed      uint64    `json:"seed"`
	Scale     float64   `json:"scale"`
	Home      string    `json:"home"`
	Apps      string    `json:"apps"`
	Reference time.Time `json:"reference"`
	Files     int       `json:"files"`
	Bytes     int64     `json:"bytes"`
	Items     []Item    `json:"items"`
}

// spec is one row of the table.
type spec struct {
	group, kind string
	// path below the home ("~/...") or the applications folder ("/Applications/...").
	path   string
	files  int
	mb     float64
	shape  shape
	ageMin int
	ageMax int
	// opened: files carry the record of their last opening that Finder
	// writes (com.apple.lastuseddate#PS), at their modification time.
	opened bool
	// source names where the layout comes from (docs/BENCHMARKS.md lists
	// each with its link); "plainest" where none was found.
	source string
	// same: the content is that of the file of this path (a copy).
	same string
	// fixed are files with a given content, written first (a project's
	// manifest, a CACHEDIR.TAG); they count among files.
	fixed map[string]string
	// byPath: the row draws from a stream of its own path, not of its place
	// in the table. Rows added after the data of a published run do, so
	// that adding them leaves every other row's names, sizes and dates as
	// they were.
	byPath bool
}

// shape lays out n files below a folder.
type shape func(r *rand.Rand, n int) []string

func homeMain(args []string) error {
	fl := flag.NewFlagSet("home", flag.ContinueOnError)
	home := fl.String("home", "", "the home folder to write into")
	apps := fl.String("apps", "", "the applications folder to write into")
	manifest := fl.String("manifest", "", "where to write the manifest")
	seed := fl.Uint64("seed", DefaultSeed, "seed")
	scale := fl.Float64("scale", 1, "scale of the byte sizes (file counts stay)")
	count := fl.Float64("count", 1, "scale of the file counts (for tests)")

	if err := fl.Parse(args); err != nil {
		return err
	}

	if *home == "" || *apps == "" || *manifest == "" || fl.NArg() != 0 {
		return errUsage
	}

	m, err := writeHome(*home, *apps, *seed, *scale, *count, time.Now(), true)
	if err != nil {
		return err
	}

	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}

	fmt.Printf("wrote %d files, %.2f GB, %d items\n", m.Files, float64(m.Bytes)/1e9, len(m.Items))

	return os.WriteFile(*manifest, append(data, '\n'), 0o644)
}

// writeHome writes the table. It creates every file new and writes over
// none (a file of the data that is there already stops it); it adds files
// to a folder of the table that is there already (the runner has some:
// Homebrew's downloads, pip's cache), recording what that folder held;
// it refuses a project folder that is there already; it runs git only in
// the project folders it created, and sets the dates only of the files and
// folders it created. It is for a disposable machine all the same: it
// writes half a million files into the home folder it is given.
func writeHome(home, apps string, seed uint64, scale, count float64, now time.Time, git bool) (*Manifest, error) {
	return writeHomeWith(newWriter(seed), home, apps, seed, scale, count, now, git)
}

func writeHomeWith(w *writer, home, apps string, seed uint64, scale, count float64, now time.Time,
	git bool) (*Manifest, error) {
	ref := now.UTC().Truncate(24 * time.Hour)
	m := &Manifest{Seed: seed, Scale: scale, Home: home, Apps: apps, Reference: ref}

	var place uint64

	for _, s := range table() {
		files := max(int(math.Round(float64(s.files)*count)), len(s.fixed))
		if s.files > 0 {
			files = max(files, 1+len(s.fixed))
		}

		path := expand(s.path, home, apps)

		before, err := existing(path)
		if err != nil {
			return nil, err
		}

		if s.kind == "project source" {
			if _, err := os.Lstat(path); err == nil {
				return nil, fmt.Errorf("%w: a project folder %s", errExists, path)
			}
		}

		r := rand.New(rand.NewPCG(seed, stream(s, &place)))

		item, err := w.item(r, s, path, files, int64(s.mb*scale*1e6), ref)
		if err != nil {
			return nil, err
		}

		item.Before = before
		m.Items = append(m.Items, item)
		m.Files += item.Files
		m.Bytes += item.Bytes
	}

	if git {
		if err := gitProjects(projectDirs(m, w.created), ref); err != nil {
			return nil, err
		}
	}

	// Folder times last: writing a file moves its folder's.
	if err := settleFolders(m, w.created); err != nil {
		return nil, err
	}

	return m, nil
}

// stream is the random stream of a row: its place among the rows drawn by
// place, or, for a row drawn by its path, a hash of the path with the top
// bit set, which no place reaches.
func stream(s spec, place *uint64) uint64 {
	if !s.byPath {
		*place++

		return *place
	}

	h := fnv.New64a()
	_, _ = h.Write([]byte(s.path))

	return h.Sum64() | 1<<63
}

// existing lists the files below a folder that is there already. A file
// in the place of an item is refused: the data adds to folders, and never
// writes over a file (each of its files is created exclusively).
func existing(path string) ([]string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %s", errExists, path)
	}

	var files []string

	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(path, p)
			files = append(files, rel)
		}

		return err
	})

	return files, err
}

func expand(p, home, apps string) string {
	switch {
	case strings.HasPrefix(p, "~/"):
		return filepath.Join(home, p[2:])
	case strings.HasPrefix(p, "/Applications/"):
		return filepath.Join(apps, strings.TrimPrefix(p, "/Applications/"))
	}

	panic("a path of the table is neither ~/ nor /Applications/: " + p)
}

// writer writes file contents from a pool of random bytes: every file a
// different stretch of it with a header of its own, so that no two files
// are equal unless the table says so (duplicates).
type writer struct {
	pool []byte
	// created: the folders the data made, and only those.
	created map[string]bool
}

// poolSize is the size of the pool of random bytes; the tests use less.
var poolSize = 64 << 20

func newWriter(seed uint64) *writer {
	var key [32]byte
	binary.LittleEndian.PutUint64(key[:], seed)

	pool := make([]byte, poolSize)
	_, _ = rand.NewChaCha8(key).Read(pool)

	return &writer{pool: pool, created: map[string]bool{}}
}

// mkdirs makes the folders up to dir, and records the ones it made.
func (w *writer) mkdirs(dir string) error {
	var missing []string

	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(d); err == nil || filepath.Dir(d) == d {
			break
		}

		missing = append(missing, d)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	for _, d := range missing {
		w.created[d] = true
	}

	return nil
}

// content writes size bytes for the key into path.
func (w *writer) write(path string, size int64, key uint64) error {
	if err := w.mkdirs(filepath.Dir(path)); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}

	var head [16]byte
	binary.LittleEndian.PutUint64(head[:], key)
	binary.LittleEndian.PutUint64(head[8:], uint64(size))

	off := int(key % uint64(poolSize/2))
	left := size

	for chunk := 0; left > 0; chunk++ {
		n := min(left, int64(poolSize-off))
		buf := w.pool[off : off+int(n)]

		if chunk == 0 && n >= int64(len(head)) {
			if _, err = f.Write(head[:]); err == nil {
				_, err = f.Write(buf[len(head):])
			}
		} else {
			_, err = f.Write(buf)
		}

		if err != nil {
			_ = f.Close()

			return err
		}

		left -= n
		off = int((key + uint64(chunk)*7919) % uint64(poolSize/2))
	}

	return f.Close()
}

func keyOf(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))

	return h.Sum64()
}

// item writes one row.
func (w *writer) item(r *rand.Rand, s spec, root string, files int, bytes int64, ref time.Time) (Item, error) {
	it := Item{Group: s.group, Kind: s.kind, Path: root, AgeMin: s.ageMin, AgeMax: s.ageMax}

	fixedNames := slices.Sorted(maps.Keys(s.fixed))

	var names []string
	if s.shape != nil {
		names = s.shape(r, files-len(fixedNames))
	}

	sizes := spread(r, len(names), bytes)

	add := func(name string, size int64, content string) error {
		n, err := w.file(r, s, filepath.Join(root, name), size, content, ref)

		switch {
		case errors.Is(err, errSkipped):
			it.Skipped++
		case err != nil:
			return err
		default:
			it.Files++
			it.Bytes += n
		}

		return nil
	}

	for _, name := range fixedNames {
		if err := add(name, 0, s.fixed[name]); err != nil {
			return it, err
		}
	}

	for i, name := range names {
		if err := add(name, sizes[i], ""); err != nil {
			return it, err
		}
	}

	return it, nil
}

// file writes one file of a row: the content given, or size bytes of the
// pool; then its dates, and the record of its opening if the row has them.
func (w *writer) file(r *rand.Rand, s spec, p string, size int64, content string, ref time.Time) (int64, error) {
	var err error

	if content != "" {
		err = w.writeText(p, content)
		size = int64(len(content))
	} else {
		key := keyOf(p)
		if s.same != "" {
			key = keyOf(s.same)
		}

		err = w.write(p, size, key)
	}

	if errors.Is(err, fs.ErrExist) && !w.created[filepath.Dir(p)] {
		// A file of this name is in a folder the machine had already
		// (go-build's README after the workflow's own build): it is the
		// machine's, left as it is and recorded with the folder's files.
		return 0, errSkipped
	}

	if err != nil {
		return 0, err
	}

	// A file with given content (a project's manifest, a lockfile, the
	// record a package manager keeps of what it installed) is the newest of
	// its item, as such files are: written last, at the start of the
	// item's youngest day.
	t := ref.Add(-time.Duration(s.ageMin) * 24 * time.Hour)

	if content == "" {
		age := s.ageMin
		if s.ageMax > s.ageMin {
			age += r.IntN(s.ageMax - s.ageMin + 1)
		}

		t = ref.Add(-time.Duration(age)*24*time.Hour - time.Duration(1+r.IntN(86399))*time.Second)
	}

	if t.After(time.Now()) {
		t = time.Now().Add(-time.Minute)
	}

	if err := os.Chtimes(p, t, t); err != nil {
		return 0, err
	}

	if s.opened {
		if err := setOpened(p, t); err != nil {
			return 0, err
		}
	}

	return size, nil
}

func (w *writer) writeText(path, content string) error {
	if err := w.mkdirs(filepath.Dir(path)); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}

	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()

		return err
	}

	return f.Close()
}

// setOpened writes the record of the last opening Finder keeps: two
// little-endian 64-bit numbers, seconds and nanoseconds.
func setOpened(path string, t time.Time) error {
	var v [16]byte
	binary.LittleEndian.PutUint64(v[:], uint64(t.Unix()))

	err := unix.Setxattr(path, "com.apple.lastuseddate#PS", v[:], 0)
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP) {
		return nil // a file system without extended attributes (tests on Linux tmpfs)
	}

	return err
}

// spread divides bytes over n files, skewed as caches are: most files
// small, a few large. Every file has at least 64 bytes.
func spread(r *rand.Rand, n int, bytes int64) []int64 {
	if n == 0 {
		return nil
	}

	if n == 1 {
		return []int64{max(bytes, 64)}
	}

	weights := make([]float64, n)

	var sum float64

	for i := range weights {
		weights[i] = math.Exp(r.NormFloat64() * 1.3)
		sum += weights[i]
	}

	sizes := make([]int64, n)
	for i, wt := range weights {
		sizes[i] = max(int64(float64(bytes)*(wt/sum)), 64)
	}

	return sizes
}

// settleFolders gives every folder the data created the time of its
// newest entry, as a folder that was written to over a year has. A folder
// that was there before keeps its dates.
func settleFolders(m *Manifest, created map[string]bool) error {
	for _, it := range m.Items {
		info, err := os.Lstat(it.Path)
		if err != nil {
			return err
		}

		if !info.IsDir() {
			continue
		}

		if _, err := newest(it.Path, created); err != nil {
			return err
		}
	}

	return nil
}

// newest sets the times of a folder the data created to those of its
// newest entry, and returns them.
func newest(dir string, created map[string]bool) (time.Time, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return time.Time{}, err
	}

	var t time.Time

	for _, e := range entries {
		var et time.Time

		if e.IsDir() && e.Type()&fs.ModeSymlink == 0 {
			if e.Name() == ".git" {
				continue
			}

			et, err = newest(filepath.Join(dir, e.Name()), created)
			if err != nil {
				return t, err
			}
		} else {
			info, err := e.Info()
			if err != nil {
				return t, err
			}

			et = info.ModTime()
		}

		if et.After(t) {
			t = et
		}
	}

	if t.IsZero() || !created[dir] {
		return t, nil
	}

	return t, os.Chtimes(dir, t, t)
}

// projectDirs: the project folders of the data, those it created.
func projectDirs(m *Manifest, created map[string]bool) []string {
	var dirs []string

	for _, it := range m.Items {
		if it.Kind == "project source" && created[it.Path] {
			dirs = append(dirs, it.Path)
		}
	}

	return dirs
}

// gitProjects makes each project folder the data created a git repository
// with its sources committed and its build folders ignored, as projects are.
// It is given only folders it created, and runs git in nothing else.
func gitProjects(dirs []string, ref time.Time) error {
	date := ref.Add(-24 * time.Hour).Format(time.RFC3339)

	for _, dir := range dirs {
		for _, args := range [][]string{
			{"init", "-q", "-b", "main"},
			{"add", "-A"},
			{"-c", "user.name=bench", "-c", "user.email=bench@example.invalid", "-c", "core.hooksPath=/dev/null",
				"commit", "-q", "--no-verify", "-m", "sources"},
		} {
			cmd := exec.CommandContext(context.Background(), "git", args...)
			cmd.Dir = dir

			cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)

			if out, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("git %s in %s: %w: %s", args[0], dir, err, out)
			}
		}
	}

	return nil
}
