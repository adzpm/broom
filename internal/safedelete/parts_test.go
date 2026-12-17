package safedelete

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adzpm/broom/internal/core"
)

func TestExpandPutsPartsBeforeTheirEntry(t *testing.T) {
	part := func(path string, size int64, shared ...string) core.Part {
		p := core.Part{Shared: shared}
		p.Path, p.Size, p.Files = path, size, 1

		return p
	}

	a := core.Finding{RuleID: "r", Module: "m", Path: "/m/a", Size: 1 + 10 + 20, Files: 3, Risk: core.RiskCaution,
		Parts: []core.Part{part("/b/own-a", 10), part("/b/also-a", 20), part("/b/shared", 99, "/m/b")}}
	b := core.Finding{RuleID: "r", Module: "m", Path: "/m/b", Size: 1, Files: 1,
		Parts: []core.Part{part("/b/shared", 99, "/m/a")}}
	plain := core.Finding{Path: "/c/x", Size: 7}

	paths := func(items []Item) []string {
		out := make([]string, 0, len(items))
		for _, it := range items {
			out = append(out, it.Finding.Path)
		}

		return out
	}

	// Alone, a takes what is its own; the shared part stays for b.
	got := Expand([]Item{{Finding: plain}, {Finding: a}})
	assert.Equal(t, []string{"/c/x", "/b/own-a", "/b/also-a", "/m/a"}, paths(got))
	assert.Equal(t, int64(1), got[3].Finding.Size, "the entry keeps its own size")
	assert.Equal(t, []string{"/m/a"}, got[1].Finding.PartOf)
	assert.Equal(t, "r", got[1].Finding.RuleID)
	assert.Equal(t, core.RiskCaution, got[1].Finding.Risk)
	assert.True(t, IsPart(got[1].Finding))
	assert.False(t, IsPart(got[3].Finding))

	// Together, the shared part goes, once.
	got = Expand([]Item{{Finding: a}, {Finding: b}})
	assert.Equal(t, []string{"/b/own-a", "/b/also-a", "/b/shared", "/m/a", "/m/b"}, paths(got))
	assert.Equal(t, []string{"/m/a", "/m/b"}, got[2].Finding.PartOf)
}
