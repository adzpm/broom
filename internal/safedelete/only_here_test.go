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
	// lsof, read-only, to tell which processes hold the files of
	// Safari's history and cookies open.
	"internal/modules/junk/commands.go": {"lsofPath": "/usr/sbin/lsof"},
	// git ls-files, to tell what a repository tracks (by the full path
	// of one of the gits macOS and Homebrew install, never the stub in
	// /usr/bin, which asks to install developer tools); lsof, to tell
	// what is open and where processes work; open -R, to show a folder
	// in Finder. All read-only.
	"internal/modules/artifacts/commands.go": {
		"gitCLTPath":   "/Library/Developer/CommandLineTools/usr/bin/git",
		"gitXcodePath": "/Applications/Xcode.app/Contents/Developer/usr/bin/git",
		"gitBrewPath":  "/opt/homebrew/bin/git", "gitLocalPath": "/usr/local/bin/git",
		"lsofPath": "/usr/sbin/lsof", "openPath": "/usr/bin/open",
	},
	// codesign, mdls, mdfind and launchctl list, all read-only, to
	// tell what an application is and whether anything of it runs;
	// pkgutil, read-only too, for what an installer package put where.
	"internal/modules/uninstall/tools.go": {
		"codesignPath": "/usr/bin/codesign", "mdlsPath": "/usr/bin/mdls", "mdfindPath": "/usr/bin/mdfind",
		"launchctlPath": "/bin/launchctl", "pkgutilPath": "/usr/sbin/pkgutil",
	},
	// osascript, to ask Foundation how much of a volume macOS frees by
	// itself, and diskutil, to list the snapshots of an APFS volume.
	// Both only read.
	"internal/modules/diskusage/tools.go": {
		"osascriptPath": "/usr/bin/osascript", "diskutilPath": "/usr/sbin/diskutil", "statusPath": "/usr/bin/tmutil",
		"destinationsPath": "/usr/bin/tmutil",
	},
	// open, to show an application's page in the App Store when the
	// user asks for it with a key. Changes nothing.
	"internal/modules/updates/open.go": {"openPath": "/usr/bin/open"},
	// tmutil, to remove one local Time Machine snapshot the user chose,
	// by its date: the one command of broom that removes something that
	// is not a file. Written to the removal log before it runs.
	"internal/modules/diskusage/tmutil.go": {"tmutilPath": "/usr/bin/tmutil"},
	// launchctl, and codesign, dsmemberutil and open. Removes and moves
	// no file; a command that changes launchd is written to the removal
	// log before it runs.
	"internal/launchd/system.go": {
		"launchctlPath": "/bin/launchctl", "codesignPath": "/usr/bin/codesign",
		"dsmemberutilPath": "/usr/bin/dsmemberutil", "openPath": "/usr/bin/open",
	},
	// xcrun simctl and xcodebuild -checkFirstLaunchStatus, after the
	// user confirmed; id -P, to read the account's home folder; and
	// ps, to tell whether a simulator runs off a device. Moves no file;
	// the one command simctl.Allowed takes that changes anything makes
	// CoreSimulator forget a device whose folder is in the Trash
	// already, written to the removal log before it runs. Docker is
	// asked over its socket and runs nothing.
	"internal/simctl/system.go": {
		"xcrunPath": "/usr/bin/xcrun", "xcodebuildPath": "/usr/bin/xcodebuild", "idPath": "/usr/bin/id",
		"psPath": "/bin/ps",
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

// exactly holds a program to one whole command line: every argument,
// and their number. A word is a string written out at the call;
// "=name" is the string constant of that name, declared at the top of
// the file (not a variable or a parameter that shadows it); "&name" is
// the parameter of that name of the function the call is in, which
// nothing in the file assigns to (osascript takes "-e<script>" in any
// place, so a free argument that could be a string written out at the
// call would be a second script). No "..." spread. The disk usage module runs diskutil, which
// can also create and remove snapshots, and osascript, which can run
// any script: anything else than listing snapshots and the one script
// of the file (capacityScript, which reads the capacities of a volume)
// is a violation, and so is one argument more.
//
// tmutil can remove snapshots, add destinations, start and stop
// backups: the disk usage module reads its status in tools.go and
// removes one snapshot by its date in tmutil.go, never by a mount point
// (which takes every snapshot of a disk), never by thinning.
var exactly = map[string]map[string][]string{
	"internal/modules/diskusage/tools.go": {
		"diskutilPath":  {"apfs", "listSnapshots", "-plist", "&mount"},
		"osascriptPath": {"-l", "JavaScript", "-e", "=capacityScript", "&mount"},
		"statusPath":    {"status", "-X"},
		// Which Time Machine disks are set up, and nothing else.
		"destinationsPath": {"destinationinfo", "-X"},
	},
	"internal/modules/diskusage/tmutil.go": {
		"tmutilPath": {"deletelocalsnapshots", "&date"},
	},
}

// guarded holds the free argument of a command line (the "&name" of
// exactly) to a form: the function that runs the program must begin by
// refusing an argument the named check of the file does not accept,
// "if !check(name) { ...; return ... }", before anything else. tmutil
// takes a mount point where it takes a date, and removes every snapshot
// of that disk: only what has the form of a date reaches it.
var guarded = map[string]map[string]string{
	"internal/modules/diskusage/tmutil.go": {"tmutilPath": "tmDate"},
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

	commands, bad := allowedCommands(fset, file, imports, allowed[rel], onlyWith[rel], exactly[rel])
	out = append(out, bad...)
	out = append(out, unguarded(fset, file, imports, guarded[rel], exactly[rel])...)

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
	verbs, lines map[string][]string,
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
		if want, named := programs[identName(program, isIdent)]; named && paths[program.Name] == want &&
			fileConst(file, program) {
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

		// A program held to one command line, argument by argument.
		if line, held := lines[program.Name]; held && !sameLine(file, call, call.Args[arg+1:], line) {
			bad = append(bad, fset.Position(call.Pos()).String()+": "+paths[program.Name]+
				" may only be run here as "+strings.Join(line, " "))
		}

		return true
	})

	return ok, bad
}

// unguarded reports the calls that run a guarded program in a function
// that does not begin by checking the free argument (see guarded).
func unguarded(fset *token.FileSet, file *ast.File, imports map[string]string,
	guards map[string]string, lines map[string][]string,
) []string {
	var bad []string

	for _, decl := range file.Decls {
		fn, isFunc := decl.(*ast.FuncDecl)
		if !isFunc || fn.Body == nil {
			continue
		}

		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, isCall := n.(*ast.CallExpr)
			if !isCall {
				return true
			}

			sel, isSel := call.Fun.(*ast.SelectorExpr)
			if !isSel {
				return true
			}

			pkg, isPkg := sel.X.(*ast.Ident)
			if !isPkg || imports[pkg.Name] != "exec" || len(call.Args) == 0 {
				return true
			}

			program, isIdent := call.Args[0].(*ast.Ident)
			if sel.Sel.Name == "CommandContext" && len(call.Args) > 1 {
				program, isIdent = call.Args[1].(*ast.Ident)
			}

			check, held := guards[identName(program, isIdent)]
			if !held {
				return true
			}

			if !guardedBy(file, fn, check, freeArgument(lines[program.Name])) {
				bad = append(bad, fset.Position(call.Pos()).String()+": "+program.Name+
					" may only be run in a function that begins with if !"+check+"(...) { return }")
			}

			return true
		})
	}

	return bad
}

// freeArgument is the name of the parameter a command line takes
// ("&name"), or "".
func freeArgument(line []string) string {
	for _, word := range line {
		if name, ok := strings.CutPrefix(word, "&"); ok {
			return name
		}
	}

	return ""
}

// guardedBy reports whether fn begins with "if !check(param) {...}",
// whose last statement is a return, check being a function declared in
// the file and param a parameter of fn.
func guardedBy(file *ast.File, fn *ast.FuncDecl, check, param string) bool {
	if param == "" || len(fn.Body.List) == 0 {
		return false
	}

	stmt, isIf := fn.Body.List[0].(*ast.IfStmt)
	if !isIf || !returnsFirst(stmt) {
		return false
	}

	not, isNot := stmt.Cond.(*ast.UnaryExpr)
	if !isNot || not.Op != token.NOT {
		return false
	}

	call, isCall := not.X.(*ast.CallExpr)
	if !isCall || len(call.Args) != 1 {
		return false
	}

	name, isName := call.Fun.(*ast.Ident)
	arg, isArg := call.Args[0].(*ast.Ident)

	return isName && isArg && name.Name == check && arg.Name == param && fileFunc(file, name) &&
		untouchedParameter(file, arg)
}

// returnsFirst reports whether an if statement has no statement of its
// own before its condition and ends its body with a return.
func returnsFirst(stmt *ast.IfStmt) bool {
	if stmt.Init != nil || len(stmt.Body.List) == 0 {
		return false
	}

	_, returns := stmt.Body.List[len(stmt.Body.List)-1].(*ast.ReturnStmt)

	return returns
}

// fileFunc reports whether id names a function declared at the top of
// file.
func fileFunc(file *ast.File, id *ast.Ident) bool {
	if id.Obj == nil || id.Obj.Kind != ast.Fun {
		return false
	}

	decl, isFunc := id.Obj.Decl.(*ast.FuncDecl)

	return isFunc && decl.Recv == nil && slices.Contains(file.Decls, ast.Decl(decl))
}

// sameLine reports whether the arguments of a call are the command
// line given, word for word (see exactly). paths are the string
// constants of the file.
func sameLine(file *ast.File, call *ast.CallExpr, args []ast.Expr, line []string) bool {
	if call.Ellipsis.IsValid() || len(args) != len(line) {
		return false
	}

	for i, want := range line {
		id, isIdent := args[i].(*ast.Ident)

		switch {
		case strings.HasPrefix(want, "="):
			if !isIdent || id.Name != strings.TrimPrefix(want, "=") || !fileConst(file, id) {
				return false
			}
		case strings.HasPrefix(want, "&"):
			if !isIdent || id.Name != strings.TrimPrefix(want, "&") || !untouchedParameter(file, id) {
				return false
			}
		case firstWord(args[i:]) != want:
			return false
		}
	}

	return true
}

// fileConst reports whether id is a string constant declared at the top
// of file, and not a name of the same spelling declared closer to it.
func fileConst(file *ast.File, id *ast.Ident) bool {
	if id.Obj == nil || id.Obj.Kind != ast.Con {
		return false
	}

	for _, decl := range file.Decls {
		gen, isGen := decl.(*ast.GenDecl)
		if !isGen || gen.Tok != token.CONST {
			continue
		}

		for _, spec := range gen.Specs {
			if spec == id.Obj.Decl {
				return true
			}
		}
	}

	return false
}

// untouchedParameter reports whether id is a parameter of a function,
// which no assignment in file changes.
func untouchedParameter(file *ast.File, id *ast.Ident) bool {
	if id.Obj == nil || id.Obj.Kind != ast.Var {
		return false
	}

	if _, isField := id.Obj.Decl.(*ast.Field); !isField {
		return false
	}

	assigned := false

	ast.Inspect(file, func(n ast.Node) bool {
		assign, isAssign := n.(*ast.AssignStmt)
		if !isAssign {
			return true
		}

		for _, lhs := range assign.Lhs {
			if left, isIdent := lhs.(*ast.Ident); isIdent && left.Obj == id.Obj {
				assigned = true
			}
		}

		return true
	})

	return !assigned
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

// The disk usage module lists snapshots with diskutil, which can also
// remove them: the check holds it to the three words of the listing,
// and osascript to the language and the script given at the call.
func TestTheCheckHoldsDiskutilToListingSnapshots(t *testing.T) {
	const rel = "internal/modules/diskusage/tools.go"

	header := `package diskusage

import (
	"context"
	"os/exec"
)

const (
	diskutilPath   = "/usr/sbin/diskutil"
	osascriptPath  = "/usr/bin/osascript"
	capacityScript = "1"
	removeScript   = "$.NSFileManager.defaultManager.removeItemAtPathError(argv[0], null)"
)

`

	for name, tt := range map[string]struct {
		body string
		bad  int
	}{
		"listing": {
			`func list(ctx context.Context, mount string) {
				_ = exec.CommandContext(ctx, diskutilPath, "apfs", "listSnapshots", "-plist", mount)
			}`, 0,
		},
		"asking Foundation": {
			`func ask(ctx context.Context, mount string) {
				_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", capacityScript, mount)
			}`, 0,
		},
		"removing a snapshot": {
			`func bad(ctx context.Context) {
				_ = exec.CommandContext(ctx, diskutilPath, "apfs", "deleteSnapshot", "/", "-name", "x")
			}`, 1,
		},
		"the first word alone": {
			`func bad(ctx context.Context) { _ = exec.CommandContext(ctx, diskutilPath, "apfs") }`, 1,
		},
		"a verb that is not written out": {
			`func bad(ctx context.Context, verb string) {
				_ = exec.CommandContext(ctx, diskutilPath, "apfs", verb, "-plist")
			}`, 1,
		},
		"without the language and the script": {
			`func bad(ctx context.Context) { _ = exec.CommandContext(ctx, osascriptPath, "-e", capacityScript) }`, 1,
		},
		"a path written out at the call": {
			`func bad(ctx context.Context) {
				_ = exec.CommandContext(ctx, diskutilPath, "apfs", "listSnapshots", "-plist", "/")
			}`, 1,
		},
		"the free argument a second script": {
			`func bad(ctx context.Context) {
				_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", capacityScript, "-e1")
			}`, 1,
		},
		"a mount parameter that is changed first": {
			`func bad(ctx context.Context, mount string) {
				mount = "-eApplication('Finder').emptyTrash()"
				_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", capacityScript, mount)
			}`, 1,
		},
		"a local variable named mount": {
			`func bad(ctx context.Context) {
				mount := "-e1"
				_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", capacityScript, mount)
			}`, 1,
		},
		"a script constant declared in the function": {
			`func bad(ctx context.Context, mount string) {
				const capacityScript = "$.NSFileManager.defaultManager.removeItemAtPathError(argv[0], null)"
				_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", capacityScript, mount)
			}`, 1,
		},
		"a program path that a local variable shadows": {
			`func bad(ctx context.Context, mount string) {
				diskutilPath := "/bin/rm"
				_ = exec.CommandContext(ctx, diskutilPath, "apfs", "listSnapshots", "-plist", mount)
			}`, 2,
		},
		"one argument more after the listing": {
			`func bad(ctx context.Context) {
				_ = exec.CommandContext(ctx, diskutilPath, "apfs", "listSnapshots", "-plist", "/", "-x")
			}`, 1,
		},
		"arguments spread from a slice": {
			`func bad(ctx context.Context, more []string) {
				_ = exec.CommandContext(ctx, diskutilPath, append([]string{"apfs", "listSnapshots", "-plist"}, more...)...)
			}`, 1,
		},
		// From the review of pull request 47: the script is held, not only
		// the words before it.
		"a script from a variable": {
			`func bad(ctx context.Context, s string) {
				_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", s, "/")
			}`, 1,
		},
		"another constant script that removes a file": {
			`func bad(ctx context.Context) {
				_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", removeScript, "/")
			}`, 1,
		},
		"a second -e after the fenced script": {
			`func bad(ctx context.Context) {
				_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", capacityScript, "-e",
					"Application('Finder').emptyTrash()")
			}`, 1,
		},
		"a shell through doShellScript": {
			`func bad(ctx context.Context) {
				_ = exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e",
					"var a=Application.currentApplication();a.includeStandardAdditions=true;a.doShellScript('rm -rf ~/x')")
			}`, 1,
		},
	} {
		path := filepath.Join(t.TempDir(), "tools.go")
		require.NoError(t, os.WriteFile(path, []byte(header+tt.body+"\n"), 0o600))

		found := violations(t, path, rel)
		assert.Len(t, found, tt.bad, "%s: %v", name, found)
	}

	// The real file is held to the same.
	assert.Empty(t, violations(t, filepath.Join(moduleRoot(t), filepath.FromSlash(rel)), rel))
}

// The disk usage module removes a local Time Machine snapshot with
// tmutil, which can also thin every snapshot of a disk or remove them
// all by its mount point: the check holds tmutil.go to one command line,
// deletelocalsnapshots and a date, and the date to a function that
// begins by refusing what is not one. tools.go may only read the status.
func TestTheCheckHoldsTmutilToOneSnapshotByItsDate(t *testing.T) {
	const rel = "internal/modules/diskusage/tmutil.go"

	header := `package diskusage

import (
	"context"
	"os/exec"
)

const tmutilPath = "/usr/bin/tmutil"

func tmDate(s string) bool { return len(s) == 17 }

func otherCheck(s string) bool { return true }

`

	for name, tt := range map[string]struct {
		body string
		bad  int
	}{
		"one snapshot by its date": {
			`func del(ctx context.Context, date string) error {
				if !tmDate(date) {
					return nil
				}
				return exec.CommandContext(ctx, tmutilPath, "deletelocalsnapshots", date).Run()
			}`, 0,
		},
		"without the check of the date": {
			`func del(ctx context.Context, date string) error {
				return exec.CommandContext(ctx, tmutilPath, "deletelocalsnapshots", date).Run()
			}`, 1,
		},
		"the check after something else": {
			`func del(ctx context.Context, date string) error {
				_ = ctx
				if !tmDate(date) {
					return nil
				}
				return exec.CommandContext(ctx, tmutilPath, "deletelocalsnapshots", date).Run()
			}`, 1,
		},
		"another check": {
			`func del(ctx context.Context, date string) error {
				if !otherCheck(date) {
					return nil
				}
				return exec.CommandContext(ctx, tmutilPath, "deletelocalsnapshots", date).Run()
			}`, 1,
		},
		"a check that does not return": {
			`func del(ctx context.Context, date string) error {
				if !tmDate(date) {
					date = "2026-12-14-100512"
				}
				return exec.CommandContext(ctx, tmutilPath, "deletelocalsnapshots", date).Run()
			}`, 2,
		},
		"a mount point written out": {
			`func del(ctx context.Context, date string) error {
				if !tmDate(date) {
					return nil
				}
				return exec.CommandContext(ctx, tmutilPath, "deletelocalsnapshots", "/").Run()
			}`, 1,
		},
		"thinning": {
			`func thin(ctx context.Context, date string) error {
				if !tmDate(date) {
					return nil
				}
				return exec.CommandContext(ctx, tmutilPath, "thinlocalsnapshots", date).Run()
			}`, 1,
		},
		"a snapshot made": {
			`func make(ctx context.Context, date string) error {
				if !tmDate(date) {
					return nil
				}
				return exec.CommandContext(ctx, tmutilPath, "localsnapshot").Run()
			}`, 1,
		},
		"one argument more": {
			`func del(ctx context.Context, date string) error {
				if !tmDate(date) {
					return nil
				}
				return exec.CommandContext(ctx, tmutilPath, "deletelocalsnapshots", date, "/").Run()
			}`, 1,
		},
	} {
		path := filepath.Join(t.TempDir(), "tmutil.go")
		require.NoError(t, os.WriteFile(path, []byte(header+tt.body+"\n"), 0o600))

		found := violations(t, path, rel)
		assert.Len(t, found, tt.bad, "%s: %v", name, found)
	}

	// tools.go reads the status of Time Machine and its destinations,
	// and nothing else.
	const tools = "internal/modules/diskusage/tools.go"

	for name, tt := range map[string]struct {
		body string
		bad  int
	}{
		"the status": {`func status(ctx context.Context) { _ = exec.CommandContext(ctx, statusPath, "status", "-X") }`, 0},
		"the destinations": {
			`func dests(ctx context.Context) { _ = exec.CommandContext(ctx, destinationsPath, "destinationinfo", "-X") }`,
			0,
		},
		"a destination removed": {
			`func bad(ctx context.Context, id string) {
				_ = exec.CommandContext(ctx, destinationsPath, "removedestination", id)
			}`, 1,
		},
		"a removal": {
			`func del(ctx context.Context, date string) {
				_ = exec.CommandContext(ctx, statusPath, "deletelocalsnapshots", date)
			}`,
			1,
		},
	} {
		path := filepath.Join(t.TempDir(), "tools.go")
		source := "package diskusage\n\nimport (\n\t\"context\"\n\t\"os/exec\"\n)\n\n" +
			"const (\n\tstatusPath = \"/usr/bin/tmutil\"\n\tdestinationsPath = \"/usr/bin/tmutil\"\n)\n\n"
		require.NoError(t, os.WriteFile(path, []byte(source+tt.body+"\n"), 0o600))

		found := violations(t, path, tools)
		assert.Len(t, found, tt.bad, "%s: %v", name, found)
	}

	// The real files are held to the same.
	for _, file := range []string{rel, tools} {
		assert.Empty(t, violations(t, filepath.Join(moduleRoot(t), filepath.FromSlash(file)), file))
	}
}
