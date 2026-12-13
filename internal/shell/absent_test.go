package shell

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adzpm/broom/internal/config"
)

func TestHomeWarnsAboutRuleSwitchesThatNameNothing(t *testing.T) {
	app, _ := newApp(t)

	app.deps.Config = config.Config{
		Path:   app.deps.Env.ConfigPath(),
		Rules:  map[string]bool{"uninstall-com-gone-app": false},
		Absent: []string{"uninstall-com-gone-app"},
	}

	assert.Contains(t, text(app),
		"! No rule uninstall-com-gone-app right now; its switch has no effect.")
}
