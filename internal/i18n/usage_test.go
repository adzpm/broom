package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// call is one call of T or N in the source.
type call struct {
	at     string
	key    string
	plural bool
	// names are the placeholders the call gives values for; nil when
	// they are not all written out.
	names []string
}

// calls finds every T and N call of the production code.
func calls(t *testing.T) []call {
	t.Helper()

	wd, err := os.Getwd()
	require.NoError(t, err)

	root := filepath.Join(wd, "..", "..")

	var out []call

	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		require.NoError(t, err)

		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && path != root || d.Name() == "dist" {
				return filepath.SkipDir
			}

			return nil
		}

		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		out = append(out, callsIn(t, path, filepath.Base(filepath.Dir(path)) == "i18n")...)

		return nil
	})
	require.NoError(t, err)

	return out
}

func callsIn(t *testing.T, path string, local bool) []call {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, path, nil, 0)
	require.NoError(t, err)

	var out []call

	ast.Inspect(file, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		name := funcName(c.Fun, local)
		if name != "T" && name != "N" {
			return true
		}

		at := fset.Position(c.Pos()).String()

		key, ok := literal(c.Args[0])
		if !ok {
			t.Errorf("%s: the key of %s is not written out; write it out so that the catalogs can be checked", at, name)

			return true
		}

		rest := c.Args[1:]
		if name == "N" {
			rest = rest[1:]
		}

		names := []string{}
		if name == "N" {
			names = append(names, "count")
		}

		for i := 0; i < len(rest); i += 2 {
			arg, ok := literal(rest[i])
			if !ok || c.Ellipsis.IsValid() {
				names = nil

				break
			}

			names = append(names, arg)
		}

		sort.Strings(names)
		out = append(out, call{at: at, key: key, plural: name == "N", names: names})

		return true
	})

	return out
}

// funcName is "T" for i18n.T(...) (and for T(...) inside the package).
func funcName(fun ast.Expr, local bool) string {
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		if x, ok := f.X.(*ast.Ident); ok && x.Name == "i18n" {
			return f.Sel.Name
		}
	case *ast.IndexExpr:
		return funcName(f.X, local)
	case *ast.Ident:
		if local {
			return f.Name
		}
	}

	return ""
}

func literal(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}

	s, err := strconv.Unquote(lit.Value)

	return s, err == nil
}

func TestEveryKeyTheCodeAsksForIsInEnglish(t *testing.T) {
	en := Catalogs()[Source]

	for _, c := range calls(t) {
		if !assert.True(t, en.Has(c.key), "%s: %s is not in en.toml", c.at, c.key) {
			continue
		}

		if c.plural {
			assert.True(t, en.Plural(c.key), "%s: N(%q) asks for plural forms; en.toml has a plain text", c.at, c.key)
		} else {
			assert.False(t, en.Plural(c.key), "%s: T(%q) asks for a plain text; en.toml has plural forms", c.at, c.key)
		}

		if c.names != nil {
			// A plural text may leave the number out ("items · freed
			// so far" after a number of its own).
			want, got := append([]string{}, unionOfPlaceholders(en.Forms(c.key))...), c.names
			if c.plural {
				want, got = without(want, "count"), without(got, "count")
			}

			assert.Equal(t, want, got, "%s: the values given for %s are not its placeholders", c.at, c.key)
		}
	}
}

// indirect are keys the code reaches other than by a T or N call with
// the key written out.
var indirect = []string{"language.", "size.", "date.", DataPrefix}

func TestEveryKeyOfEnglishIsUsed(t *testing.T) {
	used := map[string]bool{}
	for _, c := range calls(t) {
		used[c.key] = true
	}

	for _, key := range Catalogs()[Source].Keys() {
		if slices.ContainsFunc(indirect, func(p string) bool { return strings.HasPrefix(key, p) }) {
			continue
		}

		assert.True(t, used[key], "en.toml: nothing asks for %s", key)
	}
}
