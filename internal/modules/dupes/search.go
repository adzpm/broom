package dupes

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/safedelete"
)

// Phase is a stage of a search.
type Phase int

// The stages of a search, in order.
const (
	// PhaseList walks the folders and notes the size of every file.
	PhaseList Phase = iota
	// PhaseSample reads the beginning, the middle and the end of the
	// files that share their size with another.
	PhaseSample
	// PhaseRead reads the files whose samples agree, whole.
	PhaseRead
)

// Progress is where a search is.
type Progress struct {
	Phase Phase
	// Files is the number of files listed so far.
	Files int64
	// Done and Total count the files of the sample and read phases.
	Done, Total int64
	// Bytes and BytesTotal count what the read phase has read.
	Bytes, BytesTotal int64
	// Current names what is being looked at.
	Current string
}

// search finds the groups of identical files in the chosen folders.
// It changes nothing on disk. Files are told apart by size, then by
// a sample of their content, then by the SHA-256 of all of it.
func search(
	ctx context.Context, e env.Env, cfg config.Config, opts Options, report func(Progress),
) (*Result, error) {
	skip := newSkipper(e, cfg, opts.Swept, opts.Taken)
	folders, unsearched := resolve(e, skip, opts.Folders)

	res := &Result{
		Options: Options{
			Folders: folders, MinSize: max(opts.MinSize, 1), Swept: opts.Swept, Taken: opts.Taken,
		},
		Unsearched: unsearched,
	}

	w := newWalker(skip, res.Options.MinSize, func(seen int64, current string) {
		report(Progress{Phase: PhaseList, Files: seen, Current: current})
	})

	err := w.walk(ctx, folders)
	if err != nil {
		return nil, err
	}

	res.Stats = w.stats
	res.Stats.Files = w.seen.Load()
	res.Stats.Compared = int64(len(w.files))
	res.Denied = w.denied

	slices.Sort(res.Denied)

	s := &stage{ctx: ctx, report: report, stats: &res.Stats, files: res.Stats.Files}

	res.Groups, err = s.groups(w.files)
	if err != nil {
		return nil, err
	}

	sortGroups(res.Groups)

	return res, nil
}

// groups narrows the listed files down to the sets of identical ones:
// by size, then by sample, then by the hash of the whole content.
func (s *stage) groups(files []*file) ([]*Group, error) {
	// A file with a length of its own has no duplicate. Names of one
	// file are folded into one first.
	candidates := split(fold(files, s.stats), func(f *file) int64 { return f.size })

	// Files too short to sample go straight on to be read whole.
	var short, long []*file

	for _, f := range candidates {
		if sampled(f.size) {
			long = append(long, f)
		} else {
			short = append(short, f)
		}
	}

	long = s.sample(long)

	if s.ctx.Err() != nil {
		return nil, s.ctx.Err()
	}

	type sampleKey struct {
		size   int64
		sample [sampleSum]byte
	}

	candidates = split(append(long, short...), func(f *file) sampleKey { return sampleKey{f.size, f.sample} })
	candidates = s.side(s.read(candidates))

	if s.ctx.Err() != nil {
		return nil, s.ctx.Err()
	}

	// Identical means the same data and the same resource fork.
	type sumKey struct {
		size      int64
		sum, fork [sumSize]byte
	}

	var groups []*Group

	for _, set := range sets(candidates, func(f *file) sumKey { return sumKey{f.size, f.sum, f.fork} }) {
		if g := group(set); g != nil {
			groups = append(groups, g)
		}
	}

	return groups, nil
}

// fold merges the names of one file: hard links are one file, not
// duplicates, and removing one name frees nothing. The first name by
// path stands for the file.
func fold(files []*file, stats *Stats) []*file {
	type id struct{ dev, ino uint64 }

	slices.SortFunc(files, func(a, b *file) int { return cmp.Compare(a.path, b.path) })

	first := make(map[id]*file, len(files))
	out := make([]*file, 0, len(files))

	for _, f := range files {
		key := id{f.dev, f.ino}

		if known, ok := first[key]; ok {
			known.others = append(known.others, f.path)
			stats.HardLinks++

			continue
		}

		first[key] = f
		out = append(out, f)
	}

	return out
}

// sets groups files by a key and returns the groups of two and more,
// in the order their first file came.
func sets[K comparable](files []*file, key func(*file) K) [][]*file {
	index := make(map[K]int)

	var all [][]*file

	for _, f := range files {
		k := key(f)

		i, ok := index[k]
		if !ok {
			i = len(all)
			index[k] = i

			all = append(all, nil)
		}

		all[i] = append(all[i], f)
	}

	return slices.DeleteFunc(all, func(set []*file) bool { return len(set) < 2 }) //nolint:mnd // a pair
}

// split keeps the files that share their key with another.
func split[K comparable](files []*file, key func(*file) K) []*file {
	return slices.Concat(sets(files, key)...)
}

// stage runs the reading phases of a search.
type stage struct {
	ctx    context.Context //nolint:containedctx // one search, one context: the stage does not outlive it
	report func(Progress)
	stats  *Stats
	files  int64
}

// sample reads the samples and returns the files it could read.
func (s *stage) sample(files []*file) []*file {
	var done atomic.Int64

	total := int64(len(files))

	return s.each(files, func(f *file) error {
		var err error

		f.sample, err = sample(f)

		s.report(Progress{
			Phase: PhaseSample, Files: s.files, Done: done.Add(1), Total: total, Current: f.path,
		})

		return err
	}, func() { s.stats.Sampled++ })
}

// read hashes the files whole and returns the ones it could read.
func (s *stage) read(files []*file) []*file {
	var (
		done, bytes atomic.Int64
		last        atomic.Int64 // when progress was last reported
		bytesTotal  int64
	)

	for _, f := range files {
		bytesTotal += f.size
	}

	total := int64(len(files))

	progress := func(current string) {
		s.report(Progress{
			Phase: PhaseRead, Files: s.files, Done: done.Load(), Total: total,
			Bytes: bytes.Load(), BytesTotal: bytesTotal, Current: current,
		})
	}

	defer func() { s.stats.ReadBytes = bytes.Load() }()

	return s.each(files, func(f *file) error {
		var err error

		f.sum, err = sum(s.ctx, f, func(n int64) {
			bytes.Add(n)

			// A large file reports while it is read, a few times a second.
			now := time.Now().UnixNano()
			if prev := last.Load(); now-prev > int64(reportInterval) && last.CompareAndSwap(prev, now) {
				progress(f.path)
			}
		})

		done.Add(1)
		progress(f.path)

		return err
	}, func() {
		s.stats.Read++
	})
}

// side reads what the files that agree in their data hold besides
// it, and returns the ones it could read.
func (s *stage) side(files []*file) []*file {
	out := make([]*file, 0, len(files))

	for _, f := range files {
		var err error

		f.fork, f.marks, err = sideContent(f.path)

		switch {
		case err == nil:
			out = append(out, f)
		case fsscan.Denied(err):
			s.stats.Unreadable++
		}
	}

	return out
}

// reportInterval is the least time between two progress reports of a
// file being read.
const reportInterval = 50 * time.Millisecond

// each runs work on every file, several at a time, and returns the
// files it succeeded on, in their order. A file that cannot be read
// is counted; one that changed or vanished is dropped silently.
func (s *stage) each(files []*file, work func(*file) error, ok func()) []*file {
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		kept = make([]bool, len(files))
		jobs = make(chan int)
	)

	for range workers() {
		wg.Go(func() {
			for i := range jobs {
				err := work(files[i])

				mu.Lock()

				switch {
				case err == nil:
					kept[i] = true

					ok()
				case fsscan.Denied(err):
					s.stats.Unreadable++
				}

				mu.Unlock()
			}
		})
	}

feed:
	for i := range files {
		select {
		case jobs <- i:
		case <-s.ctx.Done():
			break feed
		}
	}

	close(jobs)
	wg.Wait()

	out := make([]*file, 0, len(files))

	for i, f := range files {
		if kept[i] {
			out = append(out, f)
		}
	}

	return out
}

// group turns files with the same content into a group, with the
// identity of each as the engine takes it. It returns nil when fewer
// than two are still what the search read.
func group(set []*file) *Group {
	g := &Group{Size: set[0].size, Sum: set[0].sum}

	for _, f := range set {
		stamp, err := safedelete.Stamp(f.path)
		if err != nil || stamp.Dev != f.dev || stamp.Ino != f.ino || stamp.Type != 0 {
			continue // replaced or gone since it was read
		}

		c := &Copy{
			Path:     f.path,
			Alloc:    f.alloc,
			Modified: time.Unix(0, f.mtime),
			Links:    f.links,
			Others:   f.others,
			Stamp:    stamp,
			marks:    f.marks,
		}

		if f.born != 0 {
			c.Born = time.Unix(0, f.born)
		}

		g.Copies = append(g.Copies, c)
	}

	if len(g.Copies) < 2 { //nolint:mnd // a pair
		return nil
	}

	slices.SortFunc(g.Copies, func(a, b *Copy) int { return cmp.Compare(a.Path, b.Path) })
	g.Keep = g.Oldest()

	return g
}
