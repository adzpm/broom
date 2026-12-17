package updates

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// What a check does: it asks every address the list holds, a few at a
// time, each once, within a time limit for each and one for the whole,
// and turns every answer into what the source says. A feed that cannot
// be read safely is one application marked as not checked, never the
// end of the check.

// Hosts lists the servers a check asks, in order.
func (r *Report) Hosts() []string {
	var hosts []string

	for _, en := range r.Entries {
		for _, a := range en.Answers {
			if a.Status == StatusNotChecked && a.Address != "" && !slices.Contains(hosts, a.Host) {
				hosts = append(hosts, a.Host)
			}
		}
	}

	slices.Sort(hosts)

	return hosts
}

// addresses lists what a check asks, each once.
func (r *Report) addresses() []string {
	var out []string

	for _, en := range r.Entries {
		for _, a := range en.Answers {
			if a.Status == StatusNotChecked && a.Address != "" && !slices.Contains(out, a.Address) {
				out = append(out, a.Address)
			}
		}
	}

	return out
}

// Pending counts the applications a check would ask about.
func (r *Report) Pending() int {
	n := 0

	for _, en := range r.Entries {
		if slices.ContainsFunc(en.Answers, func(a Answer) bool { return a.Status == StatusNotChecked && a.Address != "" }) {
			n++
		}
	}

	return n
}

// fetched is what came back for one address.
type fetched struct {
	data []byte
	err  error
	// via are the servers the request was sent on to.
	via []string
}

// check asks every address and fills in the answers. progress is
// called (from any goroutine) with how many of how many addresses are
// done. now is the clock, for how long it took.
func (r *Report) check(ctx context.Context, f Fetcher, now func() time.Time, progress func(done, total int)) {
	start := now()
	addresses := r.addresses()
	results := fetchAll(ctx, f, addresses, progress)

	// The connections of a check are not kept for the next one.
	if c, ok := f.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}

	r.Checked = true
	r.Stopped = errors.Is(ctx.Err(), context.Canceled)
	r.Took = now().Sub(start)

	for _, en := range r.Entries {
		for i := range en.Answers {
			a := &en.Answers[i]
			if a.Status != StatusNotChecked || a.Address == "" {
				continue
			}

			res, ok := results[a.Address]

			switch {
			case !ok && r.Stopped:
				a.Note = noteStopped

				continue
			case !ok:
				// The time of the whole check ran out before it was asked.
				res = fetched{err: ErrTimeout}
			}

			a.Asked, a.Via = ok, res.via
			apply(en.App, a, res, r.Machine, r.Country)
		}
	}
}

// fetchAll asks for each address, parallel at a time, within the limit
// of the whole check. An address that was not asked before the check
// ended (stopped, or out of time) has no result.
func fetchAll(ctx context.Context, f Fetcher, addresses []string, progress func(done, total int)) map[string]fetched {
	ctx, cancel := context.WithTimeout(ctx, wholeCheck)
	defer cancel()

	b := &batch{fetcher: f, progress: progress, total: len(addresses), results: make(map[string]fetched)}
	b.report(0)

	var wg sync.WaitGroup

	jobs := make(chan string)

	for range min(parallel, len(addresses)) {
		wg.Go(func() { b.work(ctx, jobs) })
	}

feed:
	for _, address := range addresses {
		select {
		case jobs <- address:
		case <-ctx.Done():
			break feed
		}
	}

	close(jobs)
	wg.Wait()

	return b.results
}

// batch is one check under way: what came back, and how far it is.
type batch struct {
	fetcher  Fetcher
	progress func(done, total int)
	total    int

	mu      sync.Mutex
	results map[string]fetched
	done    int
}

// work asks for the addresses it is handed until there are no more.
func (b *batch) work(ctx context.Context, jobs <-chan string) {
	for address := range jobs {
		// The check ended while this waited: it is not asked.
		if ctx.Err() != nil {
			continue
		}

		one, stop := context.WithTimeout(ctx, perRequest)
		one, via := withReached(one)
		data, err := b.fetcher.Fetch(one, address, limitOf(address))

		stop()

		if errors.Is(err, context.DeadlineExceeded) {
			err = ErrTimeout
		}

		b.mu.Lock()

		// A check that was stopped leaves what it did not get unasked,
		// not failed.
		if !errors.Is(err, context.Canceled) {
			b.results[address] = fetched{data: data, err: err, via: via.list()}
		}

		b.done++
		done := b.done
		b.mu.Unlock()

		b.report(done)
	}
}

func (b *batch) report(done int) {
	if b.progress != nil {
		b.progress(done, b.total)
	}
}

// limitOf is how much of an answer is read: an appcast may hold its
// release notes, a lookup is small.
func limitOf(address string) int64 {
	if strings.HasPrefix(address, "https://"+lookupHost+"/") {
		return maxLookup
	}

	return maxFeed
}

// apply turns what came back into what the source says.
func apply(app App, a *Answer, res fetched, m machine, cc string) {
	if res.err != nil {
		a.Status, a.Err = StatusFailed, res.err

		return
	}

	switch a.Source {
	case SourceSparkle:
		applySparkle(app, a, res.data, m)
	case SourceAppStore:
		applyStore(app, a, res.data, m, cc)
	case SourceHomebrew:
	}
}

// errFeed is a feed that could not be read safely.
var errFeed = errors.New("the feed could not be read")

func applySparkle(app App, a *Answer, data []byte, m machine) {
	items, err := parseAppcast(data)
	if err != nil {
		a.Status, a.Err = StatusFailed, errFeed

		return
	}

	v := judge(items, app.Build, app.Short, m)

	switch {
	case !v.compared:
		a.Status, a.Note = StatusUnknown, noteFeedNoMatch
	case v.best == nil && v.needs == "":
		a.Status, a.Note = StatusUnknown, noteFeedNothing
	case v.best == nil:
		a.Status = StatusUpToDate
	case v.newer:
		a.Status, a.Available = StatusUpdate, clipVersion(v.best.shown())
		a.Notes = clipNotes(v.best.Notes)
	default:
		a.Status, a.Available = StatusUpToDate, clipVersion(v.best.shown())
	}

	if v.needs != "" {
		a.Note = needsNote(clipVersion(v.needsShown), clipVersion(v.needs))
	}
}

func applyStore(app App, a *Answer, data []byte, m machine, cc string) {
	item, found, err := parseLookup(data, app.ID)

	switch {
	case err != nil:
		a.Status, a.Err = StatusFailed, err

		return
	case !found:
		a.Status, a.Note = StatusUnknown, strings.ReplaceAll(noteStoreMissing, "{country}", strings.ToUpper(cc))

		return
	}

	a.TrackID = item.TrackID
	a.Available = clipVersion(item.Version)

	if !numbered(a.Available) || !numbered(app.Short) {
		a.Status, a.Note = StatusUnknown, noteStoreNoMatch

		return
	}

	newer := compareVersions(a.Available, app.Short) > 0

	switch {
	case newer && m.system != "" && item.MinSystem != "" && numbered(item.MinSystem) &&
		compareVersions(m.system, item.MinSystem) < 0:
		a.Status, a.Note = StatusUpToDate, needsNote(a.Available, item.MinSystem)
		a.Available = app.Short
	case newer:
		a.Status = StatusUpdate
	default:
		a.Status = StatusUpToDate
	}
}

func needsNote(version, system string) string {
	return strings.NewReplacer("{version}", version, "{system}", system).Replace(noteNeedsSystem)
}

// maxNotesLink bounds the link to release notes that is kept.
const maxNotesLink = 512

func clipNotes(link string) string {
	if _, err := secure(link); err != nil || len(link) > maxNotesLink {
		return ""
	}

	return link
}
