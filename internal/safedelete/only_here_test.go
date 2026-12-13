package safedelete

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// forbidden lists the calls that remove, move or truncate files, by
// package. Outside this package no production code may make them:
// whatever leaves the disk leaves through the engine.
var forbidden = map[string][]string{
	"os": {
		"Remove", "RemoveAll", "Rename", "Truncate", "OpenRoot", "OpenInRoot",
	},
	"syscall": {
		"Unlink", "Unlinkat", "Rmdir", "Rename", "Renameat", "Truncate", "Ftruncate",
	},
	"unix": {
		"Unlink", "Unlinkat", "Rmdir", "Rename", "Renameat", "Renameat2", "RenameatxNp",
		"RenamexNp", "Truncate", "Ftruncate", "Removexattr",
	},
	"exec": {
		"Command", "CommandContext",
	},
}

// forbiddenMethods are method names that give the same powers through
// a value: (*os.Root).RemoveAll, (*os.File).Truncate and the like.
var forbiddenMethods = []string{"RemoveAll", "Truncate"}

// allowed lists the few places outside this package that may run an
// external command, with the reason.
var allowed = map[string]string{
	// ps and lsappinfo, both read-only, to list running processes.
	"internal/env/procs.go": "exec",
}

// TestOnlyTheEngineRemovesFiles reads every production source file of
// the module and fails when one outside this package can remove or
// move a file.
func TestOnlyTheEngineRemovesFiles(t *testing.T) {
	root := moduleRoot(t)

	var checked int

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		require.NoError(t, err)

		rel, _ := filepath.Rel(root, path)

		if d.IsDir() {
			if rel == "internal/safedelete" || strings.HasPrefix(d.Name(), ".") && rel != "." || d.Name() == "dist" {
				return filepath.SkipDir
			}

			return nil
		}

		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		checked++

		for _, violation := range violations(t, path, rel) {
			t.Errorf("%s", violation)
		}

		return nil
	})
	require.NoError(t, err)

	assert.Greater(t, checked, 10, "the walk found the source tree")
}

func violations(t *testing.T, path, rel string) []string {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, path, nil, 0)
	require.NoError(t, err)

	// Map the local name of each import to the package it stands for.
	imports := make(map[string]string)

	for _, imp := range file.Imports {
		pkgPath := strings.Trim(imp.Path.Value, `"`)
		name := filepath.Base(pkgPath)

		if imp.Name != nil {
			name = imp.Name.Name
		}

		imports[name] = filepath.Base(pkgPath)
	}

	var out []string

	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}

		where := fset.Position(sel.Pos()).String()

		if ident, ok := sel.X.(*ast.Ident); ok {
			if pkg, imported := imports[ident.Name]; imported {
				if slices.Contains(forbidden[pkg], sel.Sel.Name) && allowed[rel] != pkg {
					out = append(out, where+": "+pkg+"."+sel.Sel.Name+" is reserved for internal/safedelete")
				}

				return true
			}
		}

		if slices.Contains(forbiddenMethods, sel.Sel.Name) {
			out = append(out, where+": ."+sel.Sel.Name+" is reserved for internal/safedelete")
		}

		return true
	})

	return out
}

// moduleRoot finds the directory that holds go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	require.NoError(t, err)

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}

		parent := filepath.Dir(dir)
		require.NotEqual(t, dir, parent, "go.mod not found")

		dir = parent
	}
}

// TestTheCheckCatchesAViolation makes sure the check above can fail.
func TestTheCheckCatchesAViolation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.go")

	source := `package bad

import (
	"os"
	sys "golang.org/x/sys/unix"
	"os/exec"
)

func bad(root *os.Root) {
	_ = os.Remove("x")
	_ = os.RemoveAll("x")
	_ = os.Rename("a", "b")
	_ = sys.Unlinkat(0, "x", 0)
	_ = root.RemoveAll("x")
	_ = exec.Command("rm", "-rf", "x")
	_, _ = os.ReadFile("x")
}
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))

	found := violations(t, path, "internal/bad/bad.go")
	assert.Len(t, found, 6, "%v", found)
}
