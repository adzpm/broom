package junk

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// Two kinds of rules only list what they find: Ollama's models
// (core.DisposalNone, from the rules of the local AI models) and, here,
// simulator runtimes, stopped containers and unused volumes (a rule of
// commands without a command). broom says and counts them in two ways:
//
//	broom rules      listed only  nothing     |  caution  listed
//	broom scan       · listed only ·  [stays: listed only]  |  · caution ·  [stays: shown only]
//	the interface    LISTED ONLY, 0 items, 0 B  |  CAUTION, 2 items, 918 kB
//	the totals       not counted  |  counted: 8.83 GB of a runtime in use in "Found … ≈ 76 GB" on a real Mac
//	clean --rule     one line that the rule only lists  |  a "leave alone" line an entry
//
// One way for both: a rule that removes nothing says so by its disposal.
func TestRulesThatOnlyListSayItTheSameWay(t *testing.T) {
	for _, s := range specs(envtest.New(t)) {
		if s.Disposal == core.DisposalCommand && s.Command == nil {
			assert.Equal(t, core.DisposalNone, s.Disposal,
				"%s only lists, and is not shown or counted as the rules that say so", s.ID)
		}
	}
}
