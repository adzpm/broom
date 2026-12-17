package updates

// Tests from the second review of the pull request that added the
// module; each failed on its head then.

import (
	"bytes"
	"go/parser"
	"go/token"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// The socket fence sees the same system calls made through Syscall, or
// through a dot import.
func TestTheFenceSeesSyscallAndDotImports(t *testing.T) {
	for name, src := range map[string]string{
		"Syscall": `package x
import "syscall"
func f() { syscall.Syscall(syscall.SYS_SOCKET, 2, 1, 0) }`,
		"dot import": `package x
import . "golang.org/x/sys/unix"
func f() { fd, _ := Socket(2, 1, 0); _ = Connect(fd, nil) }`,
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
		require.NoError(t, err)
		assert.NotEmpty(t, socketCalls(file), "%s: a raw socket the fence does not see", name)
	}
}

// The servers a request was sent on to are named by a Location header: a
// host with a direction override or a C1 control (which Go's URL parser
// takes, raw or percent-encoded) must not reach "via" and "servers" in
// --json as it is.
func TestRedirectHostsAreKeptPrintableInJSON(t *testing.T) {
	e := envtest.New(t)

	ctx, via := withReached(t.Context())
	reachedHost(ctx, "evil\u202emoc.example.com")
	reachedHost(ctx, "a\u0085b.example.com")

	r := &Report{Checked: true, Entries: []*Entry{{
		App:     App{Path: e.SysPath("Applications", "Editor.app"), Name: "Editor"},
		Answers: []Answer{{Source: SourceSparkle, Status: StatusFailed, Asked: true, Host: "example.com", Via: via.list()}},
	}}}

	var out bytes.Buffer
	require.NoError(t, writeJSON(&out, e, r))
	assert.NotContains(t, out.String(), "\u202e", "a direction override in servers or via")
	assert.NotContains(t, out.String(), "\u0085", "a C1 control in servers or via")
}
