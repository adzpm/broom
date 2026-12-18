package uninstall

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// From the review of #57: a receipt whose uninstall_artifacts are not a
// list of stanzas leaves the definition unread for the uninstaller, even
// when the installed caskfile has artifacts of its own. Its record stays
// as one broom could not read, not as one that does more, and it is
// never listed as an orphan.
func TestABrokenReceiptLeavesTheDefinitionUnread(t *testing.T) {
	const (
		caskfile = `{"artifacts":[{"app":["Zed.app"]}]}`
		receipt  = `{"uninstall_flight_blocks":false,"uninstall_artifacts":{"app":"Zed.app"}}`
	)

	t.Run("its application installed", func(t *testing.T) {
		e := envtest.New(t)
		install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})
		writeCask(t, e, caskFixture{token: "zed", caskfile: caskfile, receipt: receipt, app: "Zed.app"})

		casks := readCasks(e)
		require.Len(t, casks, 1)
		assert.False(t, casks[0].read)

		r := scan(t, e, &fake{})
		rec := r.find("/opt/homebrew/Caskroom/zed")
		assert.Equal(t, "left to Homebrew", rec.Stays)
		assert.Contains(t, rec.Note, "broom could not read what Homebrew keeps of the cask")
	})

	t.Run("its application gone", func(t *testing.T) {
		e := envtest.New(t)
		writeCask(t, e, caskFixture{token: "zed", caskfile: caskfile, receipt: receipt, app: "Zed.app"})

		r := scan(t, e, &fake{})
		assert.False(t, r.has("/opt/homebrew/Caskroom/zed"), "an unread record is not listed as an orphan")
	})
}

// From the review of #57: an installed caskfile whose artifacts are null
// has none of its own, and the receipt's count, as for {}.
func TestNullArtifactsInTheCaskfileLeaveTheReceipts(t *testing.T) {
	e := envtest.New(t)
	path := install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})
	writeCask(t, e, caskFixture{
		token: "zed", caskfile: `{"artifacts":null}`, receipt: artifactsReceipt(`[{"app":["Zed.app"]}]`), app: "Zed.app",
	})

	casks := readCasks(e)
	require.Len(t, casks, 1)
	assert.True(t, casks[0].read)
	assert.Equal(t, []string{path}, casks[0].apps)
}
