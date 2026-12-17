package safedelete

import "github.com/adzpm/broom/internal/core"

// Expand returns the items with the parts of their findings
// (core.Finding.Parts) made items of their own, under the rule of the
// entry they belong to, each placed before that entry: what an entry
// needs goes first, so that the entry still stands when one of its
// parts cannot go. A part that other entries use as well goes only when
// every one of them is among the items, and then once. The entry keeps
// its own size; the size of the parts is theirs.
//
// The flow and the command line call it on what the user chose, before
// the engine is asked, so the confirmation and a dry run name every
// file that goes. It reads nothing and changes nothing.
func Expand(items []Item) []Item {
	chosen := make(map[string]bool, len(items))

	for _, it := range items {
		chosen[it.Finding.Path] = true
	}

	out := make([]Item, 0, len(items))
	taken := make(map[string]bool)

	for _, it := range items {
		f := it.Finding
		if len(f.Parts) == 0 {
			out = append(out, it)

			continue
		}

		own, files := f.Size, f.Files

		for _, part := range f.Parts {
			if len(part.Shared) == 0 {
				// Counted in the size of the entry: the entry is left
				// with what is its own.
				own -= part.Size
				files -= part.Files
			}

			if taken[part.Path] || !all(chosen, part.Shared) {
				continue
			}

			taken[part.Path] = true

			p := part.Finding
			p.Module, p.RuleID, p.Risk, p.Disposal = f.Module, f.RuleID, f.Risk, f.Disposal
			p.RunningApp = f.RunningApp
			p.PartOf = append([]string{f.Path}, part.Shared...)
			p.Parts = nil

			out = append(out, Item{Rule: it.Rule, Finding: p})
		}

		f.Size, f.Files = max(own, 0), max(files, 1)
		out = append(out, Item{Rule: it.Rule, Finding: f})
	}

	return out
}

func all(chosen map[string]bool, paths []string) bool {
	for _, p := range paths {
		if !chosen[p] {
			return false
		}
	}

	return true
}

// IsPart reports whether an item is a part Expand made of an entry's
// finding.
func IsPart(f core.Finding) bool { return len(f.PartOf) > 0 }
