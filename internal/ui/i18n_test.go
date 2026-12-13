package ui

import (
	"context"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// Words of other lengths and widths than English: a long German
// compound, and Chinese, whose characters take two cells each.
//
//nolint:gosmopolitan // the point of the case is text in other scripts
var foreign = []struct {
	name, category, title, folder string
}{
	{
		name:     "German",
		category: "Systemdatenmüll und überflüssige Zwischenspeicherdateien",
		title:    "Anwendungszwischenspeicherverzeichnisbereinigung",
		folder:   "Programmzwischenspeicherdateienverzeichnis",
	},
	{
		name:     "Chinese",
		category: "系统垃圾和多余的缓存文件",
		title:    "应用程序缓存",
		folder:   "应用程序缓存文件夹",
	},
}

// foreignFlow is a flow whose rules and entries are named in another
// language.
func foreignFlow(t *testing.T, category, title, folder string) *flowFixture {
	t.Helper()

	e := envtest.New(t)
	x := &flowFixture{t: t, env: e}

	rule := core.Rule{
		ID: "caches", Title: title, Category: category, Description: title + " " + category,
		Risk: core.RiskSafe, Disposal: core.DisposalPermanent,
		Roots: []core.Root{{Path: e.HomePath("Library", "Caches")}},
	}

	x.add("caches", "Library/Caches/"+folder, 300_000, "")
	x.add("caches", "Library/Caches/"+folder+"2", 200_000, "")

	x.flow = NewFlow(FlowConfig{
		Title: title,
		Rules: []core.Rule{rule},
		Scan: func(context.Context, func(ScanEvent)) ([]core.Finding, error) {
			return x.findings, nil
		},
	}, Deps{Env: e, Engine: safedelete.New(e), Dark: true})

	return x
}

func TestTheFlowFitsWordsOfAnyLengthAndWidth(t *testing.T) {
	sizes := []struct{ width, height int }{{80, 20}, {50, 8}, {120, 36}, {79, 19}}

	for _, lang := range foreign {
		states := map[string]func(x *flowFixture){
			"review":  func(x *flowFixture) { x.scanned() },
			"filter":  func(x *flowFixture) { x.scanned().keys("/", "x") },
			"confirm": func(x *flowFixture) { x.scanned().keys("a", "c") },
			"summary": func(x *flowFixture) {
				x.scanned()
				x.flow.Update(cleanDoneMsg{})
			},
		}

		for state, prepare := range states {
			for _, size := range sizes {
				x := foreignFlow(t, lang.category, lang.title, lang.folder)
				prepare(x)

				lines := strings.Split(x.flow.View(size.width, size.height), "\n")
				require.Len(t, lines, size.height, "%s %s at %dx%d", lang.name, state, size.width, size.height)

				for _, line := range lines {
					require.Equal(t, size.width, lipgloss.Width(line),
						"%s %s at %dx%d: %q", lang.name, state, size.width, size.height, line)
				}
			}
		}

		// With room for them, the words are whole on screen.
		x := foreignFlow(t, lang.category, lang.title, lang.folder).scanned()
		view := stripANSI(x.flow.View(160, 36))
		assert.Contains(t, view, lang.category, lang.name)
		assert.Contains(t, view, lang.title, lang.name)
	}
}
