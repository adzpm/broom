package updates

import (
	"go/parser"
	"go/token"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// internal/docker/system.go may import net and net/http now, and the
// fence holds its dials to "unix". A request through Go's default
// client or transport dials nothing in that file and goes wherever its
// URL says: the fence of "only web.go goes online" does not see it.
func TestTheFenceSeesTheDefaultClientInTheFileThatStaysLocal(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", `package x
import "net/http"
func f() {
	_, _ = http.Get("https://example.com/")
	_, _ = http.DefaultClient.Head("https://example.com/")
	_, _ = (&http.Client{}).Get("https://example.com/")
}`, 0)
	require.NoError(t, err)

	assert.NotEmpty(t, fenced(staysLocal, file), "a request that does not go over the unix socket is not seen")
}
