package shell

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/settings"
	"github.com/adzpm/broom/internal/ui"
)

func TestTheSettingsOpenFromTheMainScreen(t *testing.T) {
	app, _ := newApp(t)
	assert.Contains(t, text(app), "s  settings", "the key is in the hints")

	press(app, "s")
	_, ok := app.screen.(*settings.Screen)
	require.True(t, ok)
	assert.Contains(t, text(app), "SETTINGS")

	cmd := press(app, "esc")
	require.NotNil(t, cmd)
	app.Update(cmd())
	assert.Nil(t, app.screen, "esc goes back to the main screen")
}

// New settings are put in force at once: the engine gets the new
// exclusions, and the frame speaks the new language.
func TestNewSettingsAreInForceAtOnce(t *testing.T) {
	app, _ := newApp(t)
	e := app.deps.Env

	t.Cleanup(func() {
		_ = i18n.Set(i18n.Source)
		ui.SetLanguage(i18n.Source)
	})

	require.NoError(t, i18n.Set("ru"))
	app.Update(settings.ChangedMsg{Config: config.Config{Exclude: []string{e.HomePath("Music")}}, Lang: "ru"})

	assert.Equal(t, []string{e.HomePath("Music")}, app.deps.Config.Exclude)
	assert.NotNil(t, app.deps.Engine)
	assert.Contains(t, text(app), "настройки", "the hints are rebuilt in the new language")
}
