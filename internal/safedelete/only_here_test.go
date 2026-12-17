package safedelete

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// forbidden lists the calls that remove, move, overwrite or truncate
// files, by package. Outside this package no production code may make
// them: whatever leaves the disk leaves through the engine.
var forbidden = map[string][]string{
	"os": {
		"Remove", "RemoveAll", "Rename", "Truncate", "OpenRoot", "OpenInRoot",
		// Writing over an existing file destroys what it held.
		"Create", "WriteFile", "OpenFile", "CopyFS",
	},
	"syscall": {
		"Unlink", "Unlinkat", "Rmdir", "Rename", "Renameat", "Truncate", "Ftruncate",
		// A raw system call can be any of the above.
		"Syscall", "Syscall6", "Syscall9", "RawSyscall", "RawSyscall6",
	},
	"unix": {
		"Unlink", "Unlinkat", "Rmdir", "Rename", "Renameat", "Renameat2", "RenameatxNp",
		"RenamexNp", "Truncate", "Ftruncate", "Removexattr", "Exchangedata",
		"Syscall", "Syscall6", "Syscall9", "RawSyscall", "RawSyscall6",
	},
	"exec": {
		"Command", "CommandContext",
	},
}

// forbiddenMethods are method names that give the same powers through
// a value, whatever its type: (*os.Root).RemoveAll, (*os.File).Truncate,
// the Remove of a third-party filesystem library.
var forbiddenMethods = []string{"Remove", "RemoveAll", "Rename", "Truncate"}

// dotImportBanned are the packages that may not be imported with a
// dot: their functions would be called without the package name this
// check looks for.
var dotImportBanned = []string{"os", "syscall", "unix", "exec"}

// allowed lists the few places outside this package that may run an
// external command, and the programs each may run: a constant of the
// file, by name, that must hold exactly the path given here. Nothing
// else may be run there.
var allowed = map[string]map[string]string{
	// ps and lsappinfo, both read-only, to list running processes.
	"internal/env/procs.go": {"psPath": "/bin/ps", "lsappinfoPath": "/usr/bin/lsappinfo"},
	// lsof, to tell which files are open; mdls, to read Spotlight's
	// metadata; open -R, to show a file in Finder. All read-only.
	"internal/modules/large/commands.go": {
		"lsofPath": "/usr/sbin/lsof", "mdlsPath": "/usr/bin/mdls", "openPath": "/usr/bin/open",
	},
	// codesign, mdls, mdfind and launchctl list, all read-only, to
	// tell what an application is and whether anything of it runs;
	// pkgutil, read-only too, for what an installer package put where.
	"internal/modules/uninstall/tools.go": {
		"codesignPath": "/usr/bin/codesign", "mdlsPath": "/usr/bin/mdls", "mdfindPath": "/usr/bin/mdfind",
		"launchctlPath": "/bin/launchctl", "pkgutilPath": "/usr/sbin/pkgutil",
	},
	// launchctl, and codesign, dsmemberutil and open. Removes and moves
	// no file; a command that changes launchd is written to the removal
	// log before it runs.
	"internal/launchd/system.go": {
		"launchctlPath": "/bin/launchctl", "codesignPath": "/usr/bin/codesign",
		"dsmemberutilPath": "/usr/bin/dsmemberutil", "openPath": "/usr/bin/open",
	},
}

// onlyWith narrows what a file may ask of a program it runs: the first
// argument of every call must be one of the words given here, written
// out where the call stands. launchctl can change what the Mac does
// after the next login; the uninstaller only asks it what is loaded,
// and that is held to here, not left to a comment. The one file that
// may run a launchctl command that changes anything is
// internal/launchd/system.go, which takes its arguments from
// Client.Apply.
//
// pkgutil can forget a package (--forget, with administrator rights):
// the uninstaller only reads the receipts, and that is held here too.
var onlyWith = map[string]map[string][]string{
	"internal/modules/uninstall/tools.go": {
		"launchctlPath": {"list"},
		"pkgutilPath":   {"--pkgs", "--pkg-info-plist", "--files"},
	},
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
			// The engine itself, and the helpers that build test
			// fixtures (they only ever run inside tests).
			if rel == "internal/safedelete" || rel == "internal/env/envtest" ||
				strings.HasPrefix(d.Name(), ".") && rel != "." || d.Name() == "dist" {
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

	commands, bad := allowedCommands(fset, file, imports, allowed[rel], onlyWith[rel])
	out = append(out, bad...)

	for _, imp := range file.Imports {
		pkg := filepath.Base(strings.Trim(imp.Path.Value, `"`))

		if imp.Name != nil && imp.Name.Name == "." && slices.Contains(dotImportBanned, pkg) {
			out = append(out, fset.Position(imp.Pos()).String()+": dot import of "+pkg+" hides calls from this check")
		}
	}

	ast.Inspect(file, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}

		where := fset.Position(sel.Pos()).String()

		if ident, ok := sel.X.(*ast.Ident); ok {
			if pkg, imported := imports[ident.Name]; imported {
				if slices.Contains(forbidden[pkg], sel.Sel.Name) && !commands[sel] {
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

// stringConstants maps the string constants of a file to their values.
func stringConstants(file *ast.File) map[string]string {
	values := make(map[string]string)

	for _, decl := range file.Decls {
		gen, isGen := decl.(*ast.GenDecl)
		if !isGen || gen.Tok != token.CONST {
			continue
		}

		for _, spec := range gen.Specs {
			vs, _ := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}

				if lit, isLit := vs.Values[i].(*ast.BasicLit); isLit && lit.Kind == token.STRING {
					values[name.Name] = strings.Trim(lit.Value, "`\"")
				}
			}
		}
	}

	return values
}

func identName(id *ast.Ident, ok bool) string {
	if !ok {
		return ""
	}

	return id.Name
}

// allowedCommands finds the calls of exec.Command and
// exec.CommandContext that run one of the programs a file may run: the
// program is named by one of the given constants, declared in the file
// as an absolute path. Programs that are not are reported.
func allowedCommands(
	fset *token.FileSet, file *ast.File, imports map[string]string, programs map[string]string,
	verbs map[string][]string,
) (map[*ast.SelectorExpr]bool, []string) {
	ok := make(map[*ast.SelectorExpr]bool)

	if len(programs) == 0 {
		return ok, nil
	}

	paths := stringConstants(file)

	var bad []string

	ast.Inspect(file, func(n ast.Node) bool {
		call, isCall := n.(*ast.CallExpr)
		if !isCall {
			return true
		}

		sel, isSel := call.Fun.(*ast.SelectorExpr)
		if !isSel {
			return true
		}

		pkg, isPkg := sel.X.(*ast.Ident)
		if !isPkg || imports[pkg.Name] != "exec" {
			return true
		}

		arg := 0
		if sel.Sel.Name == "CommandContext" {
			arg = 1
		}

		if len(call.Args) <= arg {
			return true
		}

		program, isIdent := call.Args[arg].(*ast.Ident)
		if want, named := programs[identName(program, isIdent)]; named && paths[program.Name] == want {
			ok[sel] = true
		} else {
			bad = append(bad, fset.Position(call.Pos()).String()+": runs a program that is not one of "+
				strings.Join(slices.Sorted(maps.Values(programs)), ", "))

			return true
		}

		// A program held to certain words: the first argument is one of
		// them, as a literal at the call.
		if words, held := verbs[program.Name]; held && !slices.Contains(words, firstWord(call.Args[arg+1:])) {
			bad = append(bad, fset.Position(call.Pos()).String()+": "+paths[program.Name]+
				" may only be run here with "+strings.Join(words, ", ")+" as its first argument")
		}

		return true
	})

	return ok, bad
}

// firstWord returns the first argument of a command when it is written
// out as a string at the call, and nothing otherwise: a variable, a
// slice spread with "..." or no argument at all cannot be vouched for.
func firstWord(args []ast.Expr) string {
	if len(args) == 0 {
		return ""
	}

	lit, isLit := args[0].(*ast.BasicLit)
	if !isLit || lit.Kind != token.STRING {
		return ""
	}

	word, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}

	return word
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

// TestTheCheckCatchesOtherWaysToDestroyData covers what the
// independent review found the check let through.
func TestTheCheckCatchesOtherWaysToDestroyData(t *testing.T) {
	cases := map[string]string{
		"truncate an existing file with os.Create": `package bad
import "os"
func bad() { _, _ = os.Create("/Users/x/Documents/thesis.docx") }`,

		"overwrite an existing file with os.WriteFile": `package bad
import "os"
func bad() { _ = os.WriteFile("/Users/x/Documents/thesis.docx", nil, 0o600) }`,

		"truncate with os.OpenFile and O_TRUNC": `package bad
import "os"
func bad() { _, _ = os.OpenFile("/Users/x/Documents/thesis.docx", os.O_WRONLY|os.O_TRUNC, 0) }`,

		"remove through a dot import": `package bad
import . "os"
func bad() { _ = Remove("/Users/x/Documents/thesis.docx"); _ = RemoveAll("/Users/x") }`,

		"remove through a raw system call": `package bad
import "syscall"
func bad(p *byte) { _, _, _ = syscall.Syscall(syscall.SYS_UNLINK, 0, 0, 0) }`,

		"remove through a third-party filesystem library": `package bad
import "github.com/spf13/afero"
func bad(fs afero.Fs) { _ = fs.Remove("/Users/x/Documents/thesis.docx") }`,

		"swap the content of two files": `package bad
import "golang.org/x/sys/unix"
func bad() { _ = unix.Exchangedata("/a", "/b", 0) }`,
	}

	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.go")
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))

			assert.NotEmpty(t, violations(t, path, "internal/bad/bad.go"))
		})
	}
}

// TestTheCheckLeavesReadingAlone makes sure the check does not cry
// wolf over the calls production code does make.
func TestTheCheckLeavesReadingAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "good.go")

	source := `package good

import (
	"os"
	"path/filepath"
)

func good(dir string) {
	_, _ = os.ReadFile(filepath.Join(dir, "x"))
	_, _ = os.ReadDir(dir)
	_, _ = os.Lstat(dir)
	f, _ := os.Open(dir)
	_ = f.Close()
	_ = os.MkdirAll(dir, 0o700)
}
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))

	assert.Empty(t, violations(t, path, "internal/good/good.go"))
}

// From the integration review of main: the uninstaller is allowed
// /bin/launchctl, and that it only ever lists was a convention. The
// check holds the first argument now: anything but "list" there, or
// an argument that is not written out at the call, is a violation.
func TestTheCheckHoldsLaunchctlToListing(t *testing.T) {
	const rel = "internal/modules/uninstall/tools.go"

	header := `package uninstall

import (
	"context"
	"os/exec"
)

const launchctlPath = "/bin/launchctl"

`

	for name, tt := range map[string]struct {
		body string
		bad  int
	}{
		"listing": {
			`func loaded(ctx context.Context) { _ = exec.CommandContext(ctx, launchctlPath, "list") }`, 0,
		},
		"unloading a service": {
			`func bad(ctx context.Context) { _ = exec.CommandContext(ctx, launchctlPath, "bootout", "gui/501/x") }`, 1,
		},
		"disabling one, without a context": {
			`func bad() { _ = exec.Command(launchctlPath, "disable", "gui/501/x") }`, 1,
		},
		"a verb that is not written out": {
			`func bad(ctx context.Context, verb string) { _ = exec.CommandContext(ctx, launchctlPath, verb) }`, 1,
		},
		"arguments from somewhere else": {
			`func bad(ctx context.Context, args []string) { _ = exec.CommandContext(ctx, launchctlPath, args...) }`, 1,
		},
		"no argument at all": {
			`func bad(ctx context.Context) { _ = exec.CommandContext(ctx, launchctlPath) }`, 1,
		},
	} {
		path := filepath.Join(t.TempDir(), "tools.go")
		require.NoError(t, os.WriteFile(path, []byte(header+tt.body+"\n"), 0o600))

		found := violations(t, path, rel)
		assert.Len(t, found, tt.bad, "%s: %v", name, found)
	}

	// The real file is held to the same.
	require.Equal(t, []string{"list"}, onlyWith[rel]["launchctlPath"])
	assert.Empty(t, violations(t, filepath.Join(moduleRoot(t), filepath.FromSlash(rel)), rel))
}

// The uninstaller reads receipts with pkgutil and never makes it change
// anything: --forget, or any verb that is not written out, is a
// violation.
func TestTheCheckHoldsPkgutilToReading(t *testing.T) {
	const rel = "internal/modules/uninstall/tools.go"

	header := `package uninstall

import (
	"context"
	"os/exec"
)

const pkgutilPath = "/usr/sbin/pkgutil"

`

	for name, tt := range map[string]struct {
		body string
		bad  int
	}{
		"listing": {`func f(ctx context.Context) { _ = exec.CommandContext(ctx, pkgutilPath, "--pkgs") }`, 0},
		"reading one": {
			`func f(ctx context.Context, id string) { _ = exec.CommandContext(ctx, pkgutilPath, "--files", id) }`, 0,
		},
		"forgetting one": {
			`func f(ctx context.Context, id string) { _ = exec.CommandContext(ctx, pkgutilPath, "--forget", id) }`, 1,
		},
		"a verb that is not written out": {
			`func f(ctx context.Context, verb string) { _ = exec.CommandContext(ctx, pkgutilPath, verb) }`, 1,
		},
	} {
		path := filepath.Join(t.TempDir(), "tools.go")
		require.NoError(t, os.WriteFile(path, []byte(header+tt.body+"\n"), 0o600))

		found := violations(t, path, rel)
		assert.Len(t, found, tt.bad, "%s: %v", name, found)
	}

	assert.NotContains(t, onlyWith[rel]["pkgutilPath"], "--forget")
}
