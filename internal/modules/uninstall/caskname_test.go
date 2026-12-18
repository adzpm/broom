package uninstall

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// Two dots in a row are part of a name ("0 A.D..app", the application
// of the cask 0-ad), not a step up: such a cask is read like any other,
// and its record goes with its application.
func TestANameWithTwoDotsInARowIsAName(t *testing.T) {
	e := envtest.New(t)
	path := install(t, e, "Applications/0 A.D..app", bundle{id: "com.wildfiregames.0ad", name: "0 A.D."})
	writeCask(t, e, caskFixture{token: "0-ad", receipt: artifactsReceipt(`[{"app":["0 A.D..app"]}]`), app: "0 A.D..app"})

	casks := readCasks(e)
	require.Len(t, casks, 1)
	assert.True(t, casks[0].read)
	assert.Equal(t, []string{path}, casks[0].apps)
	assert.True(t, casks[0].whole())

	a := &app{path: path, casks: casks}
	assert.Equal(t, recordGoes, recordFate(a, casks[0]))
}
