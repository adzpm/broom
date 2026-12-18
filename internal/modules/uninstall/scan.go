package uninstall

import (
	"context"
	"runtime"
	"sync"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// measure sizes the items, several at a time, and returns their
// findings in the order of the items.
func measure(ctx context.Context, items []item, emit func(ui.ScanEvent)) ([]core.Finding, error) {
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		done  int
		found = make([]*core.Finding, len(items))
		links = fsscan.NewLinks()
		jobs  = make(chan int)
	)

	emit(ui.ScanEvent{Total: len(items)})

	for range min(maxWorkers, runtime.NumCPU()) {
		wg.Go(func() {
			for i := range jobs {
				f, ok := items[i].finding(ctx, links)

				mu.Lock()

				done++
				ev := ui.ScanEvent{Done: done, Total: len(items), Current: items[i].label}

				if ok {
					found[i] = &f
					ev.Finding = &f
				}

				emit(ev)
				mu.Unlock()
			}
		})
	}

feed:
	for i := range items {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}

	close(jobs)
	wg.Wait()

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	findings := make([]core.Finding, 0, len(items))

	for _, f := range found {
		if f != nil {
			findings = append(findings, *f)
		}
	}

	return findings, nil
}

// finding measures an item. It reports false for one that vanished.
// Everything the uninstaller reports is a caution finding that goes
// to the Trash: nothing of it is ever taken without being named.
func (it item) finding(ctx context.Context, links *fsscan.Links) (core.Finding, bool) {
	f := core.Finding{
		Module: ModuleID, RuleID: it.ruleID, Path: it.path, Name: it.label,
		Risk: core.RiskCaution, Disposal: core.DisposalTrash, Note: it.note(), RunningApp: it.user,
		Stays: it.stays,
	}

	if it.state == stateDenied {
		return unreadable(f), true
	}

	stamp, err := safedelete.Stamp(it.path)
	if err != nil {
		return refused(f, err), fsscan.Denied(err)
	}

	usage, err := fsscan.Measure(ctx, it.path, links)
	if err != nil {
		return refused(f, err), fsscan.Denied(err)
	}

	// A folder that cannot be listed itself is not read at all.
	if usage.Access() == core.AccessNone {
		return refused(f, usage.Refusal(it.path)), true
	}

	f.Stamp = stamp
	f.Size = usage.Bytes
	f.Files = usage.Entries
	f.Access, f.Refused = usage.TrashAccess(), usage.Refused()

	if f.Access == core.AccessPartial {
		f.Note += " Part of it could not be read; its size is a lower bound. " + usage.Hint()
	}

	return f, true
}

// refused is unreadable for a refusal the scan met: its hint says
// whether Full Disk Access would open it.
func refused(f core.Finding, err error) core.Finding {
	f = unreadable(f)
	f.Note = core.AccessHint(err)

	return f
}

// unreadable marks a finding the scan was not allowed to look at.
func unreadable(f core.Finding) core.Finding {
	f.Access = core.AccessNone
	f.Note = core.FullDiskAccessHint

	return f
}
