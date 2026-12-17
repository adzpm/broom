package updates

import (
	"go/ast"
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

// sockets are the calls of the system that open a way to a network
// without net: a raw socket, and the numbers of the same system calls
// for Syscall and RawSyscall.
var sockets = []string{
	"Socket", "Socketpair", "Connect", "Sendto", "Sendmsg", "SendmsgN",
	"SYS_SOCKET", "SYS_SOCKETPAIR", "SYS_CONNECT", "SYS_SENDTO", "SYS_SENDMSG",
}

// socketCalls finds the calls of unix and syscall that open a socket.
func socketCalls(file *ast.File) []string {
	names := map[string]bool{}

	for _, imp := range file.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		if path != "syscall" && path != "golang.org/x/sys/unix" {
			continue
		}

		name := filepath.Base(path)
		if imp.Name != nil {
			name = imp.Name.Name
		}

		names[name] = true
	}

	var calls []string

	// A dot import hides the package name this check goes by.
	if names["."] {
		calls = append(calls, "a dot import of syscall or unix")
	}

	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}

		if pkg, ok := sel.X.(*ast.Ident); ok && names[pkg.Name] && slices.Contains(sockets, sel.Sel.Name) {
			calls = append(calls, pkg.Name+"."+sel.Sel.Name)
		}

		return true
	})

	return calls
}

// goesOnline is the one file of broom that may import them.
const goesOnline = "internal/modules/updates/web.go"

// TestOnlyOneFileGoesOnline reads every production source file and
// fails when one other than web.go can reach a network (by import, or
// by a raw socket of unix or syscall): whatever broom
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

		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		require.NoError(t, err)

		for _, call := range socketCalls(file) {
			t.Errorf("%s calls %s: only %s goes online, through net/http", rel, call, goesOnline)
		}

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

func TestTheFenceSeesARawSocket(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", `package x
import sys "golang.org/x/sys/unix"
func f() { fd, _ := sys.Socket(2, 1, 0); _ = sys.Connect(fd, nil) }`, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"sys.Socket", "sys.Connect"}, socketCalls(file))
}
