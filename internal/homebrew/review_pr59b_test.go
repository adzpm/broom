package homebrew

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// From the second review of #59: Homebrew fails to load the cask
// (Config.canonicalize: Pathname#expand_path raises ArgumentError) when
// any of its folders, not only appdir, holds a NUL or names the home of
// a user who does not exist; checked by loading cask/config.rb. broom
// must not call such a config.json certain. And Ruby's parser stops at
// a nesting of 101, not 102.
func TestWhatHomebrewFailsOnIsNotCertain(t *testing.T) {
	for name, c := range map[string]struct {
		config string
		want   Certainty
	}{
		"a NUL in another folder": {`{"env":{"appdir":"/Applications","fontdir":"/x\u0000"}}`, Unreadable},
		"an unknown user in another folder": {
			`{"env":{"appdir":"/Applications","fontdir":"~nosuchuser-pr59/x"}}`, Unreadable,
		},
		"an unknown user in default": {`{"default":{"prefpanedir":"~nosuchuser-pr59"},"env":{}}`, Unreadable},
		"nested 100 deep":            {`{"env":{},"x":` + strings.Repeat("[", 99) + strings.Repeat("]", 99) + `}`, Certain},
		"nested 101 deep": {
			`{"env":{},"x":` + strings.Repeat("[", 100) + strings.Repeat("]", 100) + `}`, Unreadable,
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			room := record(t, e, "zed", "1.0", "20261201120000.000", `{"uninstall_artifacts":[{"app":["Zed.app"]}]}`)
			config := filepath.Join(room, ".metadata", "config.json")

			require.NoError(t, os.Remove(config))
			write(t, config, c.config)

			records := Records(e)
			require.Len(t, records, 1)
			assert.Equal(t, c.want, records[0].Certainty)
		})
	}
}
