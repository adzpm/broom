package registry

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
)

// What the modules hold in English as data (titles of modules and
// rules, descriptions, cautions, categories, the settings of the
// scans) is shown translated: each one must be in the catalog, by its
// English words, or it would stay in English in every language.
func TestEveryTextOfTheModulesCanBeTranslated(t *testing.T) {
	e := envtest.New(t)

	check := func(what, text string) {
		t.Helper()

		if text != "" {
			assert.True(t, i18n.HasText(text), "%s is not under data. in en.toml: %q", what, text)
		}
	}

	for _, m := range Modules() {
		info := m.Info()
		check(info.ID+" title", info.Title)
		check(info.ID+" description", info.Description)

		if tu, ok := m.(module.Tunable); ok {
			for _, s := range tu.Settings() {
				check(info.ID+" setting label", s.Label)
				check(info.ID+" setting usage", s.Usage)
			}
		}

		for _, r := range m.Rules(e) {
			check(r.ID+" category", r.Category)
			check(r.ID+" title", r.Title)
			check(r.ID+" description", r.Description)
			check(r.ID+" caution", r.Caution)
		}
	}
}
