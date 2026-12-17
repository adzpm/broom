package updates

import (
	"fmt"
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

// goesOnline is the one file of broom that may import them to go
// online.
const goesOnline = "internal/modules/updates/web.go"

// staysLocal is the one other file that may import net and net/http:
// it speaks HTTP to a Docker daemon of this Mac over a unix socket, and
// dials nothing else (unixOnly holds it to that, call by call).
const staysLocal = "internal/docker/system.go"

// unixOnly lists the dials of a file that may be of another network
// than "unix", written out at the call: a dial, or a listener, of any
// other network reaches beyond this Mac.
func unixOnly(file *ast.File) []string {
	var wrong []string

	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}

		at := -1

		switch sel.Sel.Name {
		case "Dial", "Listen", "ListenPacket", "DialTimeout":
			at = 0
		case "DialContext", "ListenContext":
			at = 1
		}

		if at < 0 {
			return true
		}

		if len(call.Args) <= at {
			wrong = append(wrong, sel.Sel.Name)

			return true
		}

		lit, ok := call.Args[at].(*ast.BasicLit)
		if !ok || lit.Value != `"unix"` {
			wrong = append(wrong, sel.Sel.Name)
		}

		return true
	})

	return wrong
}

// fenced says how a source file can reach a network when it may not.
func fenced(rel string, file *ast.File) []string {
	var problems []string

	for _, call := range socketCalls(file) {
		problems = append(problems, fmt.Sprintf("%s calls %s: only %s goes online, through net/http", rel, call, goesOnline))
	}

	if rel == staysLocal {
		for _, dial := range unixOnly(file) {
			problems = append(problems,
				fmt.Sprintf("%s calls %s of another network than unix: it speaks to a socket of this Mac only", rel, dial))
		}

		for _, use := range defaultClient(file) {
			problems = append(problems,
				fmt.Sprintf("%s uses %s: it speaks through its own transport, which dials the socket only", rel, use))
		}
	}

	for _, imp := range file.Imports {
		name, _ := strconv.Unquote(imp.Path.Value)
		if slices.Contains(offline, name) || rel == goesOnline || rel == staysLocal && (name == "net" || name == "net/http") {
			continue
		}

		for _, pkg := range online {
			if name == pkg || strings.HasPrefix(name, pkg+"/") {
				problems = append(problems, fmt.Sprintf("%s imports %s: only %s goes online", rel, name, goesOnline))
			}
		}
	}

	return problems
}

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

		for _, problem := range fenced(filepath.ToSlash(rel), file) {
			t.Error(problem)
		}

		return nil
	})
	require.NoError(t, err)

	assert.Greater(t, checked, 100, "the walk found the source tree")
}

// defaultClient lists what in a file can send a request that its own
// dial does not make: Go's default client and transport, the functions
// that use them, and a client or transport made without a dial of its
// own (it would dial wherever a URL says). The file that speaks to the
// Docker daemon may only send through a client whose transport dials
// itself, which unixOnly holds to "unix".
func defaultClient(file *ast.File) []string {
	var found []string

	name := "http"

	for _, imp := range file.Imports {
		if path, _ := strconv.Unquote(imp.Path.Value); path == "net/http" && imp.Name != nil {
			name = imp.Name.Name
		}
	}

	if name == "." || name == "_" {
		return []string{"a dot or blank import of net/http"}
	}

	defaults := []string{
		"Get", "Head", "Post", "PostForm", "DefaultClient", "DefaultTransport", "NewFileTransport",
		"NewFileTransportFS", "ProxyFromEnvironment", "ProxyURL",
	}

	// Of the composite literals of a client and of a transport, which
	// field gives what it sends through.
	needs := map[string]string{"Client": "Transport", "Transport": "DialContext"}

	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if pkg, ok := n.X.(*ast.Ident); ok && pkg.Name == name && slices.Contains(defaults, n.Sel.Name) {
				found = append(found, name+"."+n.Sel.Name)
			}
		case *ast.CompositeLit:
			if lack := withoutOwn(n, name, needs); lack != "" {
				found = append(found, lack)
			}
		}

		return true
	})

	return found
}

// withoutOwn says of a composite literal of a client or a transport of
// the package named pkg which field it lacks to send its own way, or "".
func withoutOwn(lit *ast.CompositeLit, pkg string, needs map[string]string) string {
	sel, ok := lit.Type.(*ast.SelectorExpr)
	if !ok {
		return ""
	}

	x, ok := sel.X.(*ast.Ident)
	field, wanted := needs[sel.Sel.Name]

	if !ok || x.Name != pkg || !wanted || hasField(lit, field) {
		return ""
	}

	return "a " + pkg + "." + sel.Sel.Name + " without its own " + field
}

// hasField reports whether a composite literal sets a field by name.
func hasField(lit *ast.CompositeLit, field string) bool {
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}

		if key, ok := kv.Key.(*ast.Ident); ok && key.Name == field {
			return true
		}
	}

	return false
}

// The file that speaks to the Docker daemon dials a unix socket and
// nothing else: a dial of another network is seen.
func TestTheFenceSeesADialOfAnotherNetwork(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", `package x
import "net"
func f() { var d net.Dialer; _, _ = d.DialContext(ctx, "unix", p); _, _ = d.DialContext(ctx, "tcp", a);
	_, _ = net.Dial(network, a) }`, 0)
	require.NoError(t, err)

	assert.Equal(t, []string{"DialContext", "Dial"}, unixOnly(file))
}

// A client whose transport dials the socket itself is the one way the
// Docker sender may send; a transport of its own that does not dial,
// or a client without a transport, is not.
func TestTheFenceTakesOnlyAClientWithItsOwnDial(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", `package x
import h "net/http"
func f() {
	c := &h.Client{Transport: &h.Transport{DialContext: dial}}
	_ = c
}`, 0)
	require.NoError(t, err)
	assert.Empty(t, defaultClient(file))

	file, err = parser.ParseFile(token.NewFileSet(), "x.go", `package x
import h "net/http"
func f() {
	_ = &h.Client{Transport: &h.Transport{}}
	_ = &h.Client{Timeout: 1}
	_ = h.DefaultTransport
}`, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"a h.Transport without its own DialContext", "a h.Client without its own Transport",
		"h.DefaultTransport"}, defaultClient(file))
}

func TestTheFenceSeesARawSocket(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", `package x
import sys "golang.org/x/sys/unix"
func f() { fd, _ := sys.Socket(2, 1, 0); _ = sys.Connect(fd, nil) }`, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"sys.Socket", "sys.Connect"}, socketCalls(file))
}
