package updates

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// online are the packages that reach a network.
var online = []string{"net", "crypto/tls", "golang.org/x/net"}

// offline are packages below those that only parse or hold values.
var offline = []string{"net/url", "net/netip", "net/mail", "net/textproto"}

// goesOnline is the one file of broom that may import them.
const goesOnline = "internal/modules/updates/web.go"

// TestOnlyOneFileGoesOnline reads every production source file and
// fails when one other than web.go can reach a network: whatever broom
// asks online, it asks through the Fetcher, and the Fetcher of the real
// machine is in that file.
func TestOnlyOneFileGoesOnline(t *testing.T) {
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)

	_, err = os.Stat(filepath.Join(root, "go.mod"))
	require.NoError(t, err, "the root of the module")

	var checked int

	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		require.NoError(t, err)

		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && path != root || d.Name() == "dist" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}

			return nil
		}

		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		rel, _ := filepath.Rel(root, path)
		checked++

		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		require.NoError(t, err)

		for _, imp := range file.Imports {
			name, _ := strconv.Unquote(imp.Path.Value)
			if slices.Contains(offline, name) {
				continue
			}

			for _, pkg := range online {
				if (name == pkg || strings.HasPrefix(name, pkg+"/")) && filepath.ToSlash(rel) != goesOnline {
					t.Errorf("%s imports %s: only %s goes online", rel, name, goesOnline)
				}
			}
		}

		return nil
	})
	require.NoError(t, err)

	assert.Greater(t, checked, 100, "the walk found the source tree")
}
