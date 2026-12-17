package userfiles

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestByName(t *testing.T) {
	for name, want := range map[string]Owner{
		// The user's own.
		"Documents": User, "Projects": User, "Movies": User, "Suite 2.5": User, "Box": User, "Sync": User,
		"vendors": User, "environment": User, "Dropbox backup": User, ".app": User,

		// Bundles and packages, by suffix, in any letter case.
		"Zed.app": Package, "TOOL.APP": Package, "Notes.rtfd": Package, "Photos Library.photoslibrary": Package,
		"App.xcodeproj": Package, "Windows 11.pvm": Package, "Photo Booth Library": Package, "Mac.sparsebundle": Package,
		"Backups.backupdb": Package, "Film.fcpbundle": Package, "old.imovieproject": Package,

		// Dependencies and environments of projects.
		"node_modules": Project, "site-packages": Project, "venv": Project, "__pycache__": Project,
		"vendor": Project, "Pods": Project, "DerivedData": Project, "Node_Modules": Project,

		// Sync clients, wherever they are, and their folders per account.
		"Dropbox": Sync, "dropbox": Sync, "Google Drive": Sync, "OneDrive": Sync, "OneDrive - Company": Sync,
		"Dropbox (Work)": Sync, "Creative Cloud Files": Sync, "iCloud Drive (Archive)": Sync,
		"Nextcloud.localized": Sync, "Yandex.Disk": Sync,

		// Where version control keeps its own.
		".git": VersionControl, ".hg": VersionControl, "CVS": VersionControl, ".repo": VersionControl,
	} {
		assert.Equal(t, want, ByName(name), name)
	}
}

func TestAtHome(t *testing.T) {
	for rel, want := range map[string]Owner{
		// Names too plain for a sync folder anywhere else count at the top.
		"Box": Sync, "MEGA": Sync, "Sync": Sync, "My Drive": Sync, "OneDrive-Personal": Sync, "Box.localized": Sync,
		"Documents/Box": User, "Projects/Sync": User, "Work/MEGA": User,

		// What applications keep in Documents.
		"Documents/Image-Line": Application, "Documents/Native Instruments": Application,
		"documents/image-line": Application,
		"Image-Line":           User, "Music/Image-Line": User, "Documents/Projects/Image-Line": User,

		// What the junk module cleans.
		"go/pkg": ToolCache, "go/src": User, "work/go/pkg": User,

		"Documents": User, "Documents/Taxes": User,
	} {
		assert.Equal(t, want, AtHome(rel), rel)
	}
}

func TestByContent(t *testing.T) {
	has := func(names ...string) func(string) bool {
		return func(name string) bool { return slices.Contains(names, name) }
	}

	for name, tt := range map[string]struct {
		holds []string
		want  Owner
	}{
		"a plain folder":             {[]string{"a.txt", "b"}, User},
		"a working tree":             {[]string{".git", "main.go"}, Repository},
		"a linked working tree":      {[]string{".git"}, Repository},
		"Mercurial":                  {[]string{".hg"}, Repository},
		"a repository without one":   {[]string{"HEAD", "objects", "refs"}, Repository},
		"a head without objects":     {[]string{"HEAD", "notes.txt"}, User},
		"a Python environment":       {[]string{"pyvenv.cfg", "bin", "lib"}, Project},
		"a conda environment":        {[]string{"conda-meta", "lib"}, Project},
		"the root of a Dropbox":      {[]string{".dropbox", "Photos"}, Sync},
		"a repository in a Dropbox":  {[]string{".dropbox", ".git"}, Repository},
		"an environment in a folder": {[]string{"pyvenv.cfg", ".dropbox"}, Project},
	} {
		assert.Equal(t, tt.want, ByContent(has(tt.holds...)), name)
	}
}

func TestOnDisk(t *testing.T) {
	dir := t.TempDir()

	folder := func(rel string) string {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o644))

		return filepath.Dir(path)
	}

	assert.Equal(t, User, OnDisk(folder("plain/notes.txt")))
	assert.Equal(t, Project, OnDisk(folder("env/pyvenv.cfg")))
	assert.Equal(t, Sync, OnDisk(folder("moved/.dropbox")))
	assert.Equal(t, Repository, OnDisk(folder("tree/.git")))
	assert.Equal(t, User, OnDisk(filepath.Join(dir, "missing")))

	// Laid out as a bundle, whatever its name.
	bundle := filepath.Dir(folder("Thing/Contents/Info.plist"))
	assert.Equal(t, Package, OnDisk(bundle))
	assert.True(t, Packaged(bundle))
	assert.False(t, Packaged(folder("plain/notes.txt")))

	// A folder called Info.plist does not lay a bundle out.
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "Odd", "Contents", "Info.plist"), 0o755))
	assert.False(t, Packaged(filepath.Join(dir, "Odd")))
}

func TestCode(t *testing.T) {
	for name, want := range map[string]bool{
		"libtorch_cpu.dylib": true, "libssl.so": true, "libz.so.1": true, "libfoo.so.1.2.3": true,
		"engine.dll": true, "Setup.EXE": true, "module.node": true, "lib.a": true, "main.o": true,
		"native.jnilib": true, "ext.pyd": true, "app.wasm": true,

		"holiday.mov": false, "report.pdf": false, "archive.zip": false, "so.txt": false, "also": false,
		"notes.so.txt.bak": false, "a.out.log": false, "installer.pkg": false, "disk.dmg": false,
		"main.go": false, "script.py": false,
	} {
		assert.Equal(t, want, Code(name), name)
	}
}

func TestWithin(t *testing.T) {
	for rel, want := range map[string]Owner{
		"Movies/holiday.mov":                                    User,
		"Documents/Taxes/2023.pdf":                              User,
		"Dropbox.mov":                                           User, // the entry itself is not asked
		"Documents/Dropbox/holiday.mov":                         Sync,
		"Dropbox (Work)/scan.tiff":                              Sync,
		"Box/a.bin":                                             Sync,
		"Documents/Image-Line/FL Studio/Plugins/x.bin":          Application,
		"Projects/app/node_modules/pkg/big.bin":                 Project,
		"Applications/Tool.app/Contents/Resources/x.bin":        Package,
		"go/pkg/mod/cache/download/big.zip":                     ToolCache,
		"Code/old/CVS/Root":                                     VersionControl,
		"Pictures/Photos Library.photoslibrary/originals/a.jpg": Package,
	} {
		assert.Equal(t, want, Within(rel), rel)
	}
}

// Every owner has words for a list of what was left out, and the
// user has none.
func TestOwnersHaveNames(t *testing.T) {
	assert.Empty(t, User.String())

	seen := map[string]bool{}

	for o := Package; o <= ToolCache; o++ {
		name := o.String()
		require.NotEmpty(t, name, o)
		assert.False(t, seen[name], name)

		seen[name] = true
	}
}

func TestToolHome(t *testing.T) {
	for rel, want := range map[string]bool{
		".nvm": true, ".nvm/versions/node/v22.1.0/lib/node_modules": true, ".cargo/registry": true,
		"go": true, "go/src/example.com/app": true, ".vscode/extensions/ms-python/node_modules": true,
		"development/flutter/packages": true, "miniconda3": true, "homebrew/Library": true, ".Trash": true,

		"Projects": false, "gopher": false, "development": false, "development/app": false,
		"code/.nvm": false, "Documents/go": false, ".nvmrc": false, "": false,
	} {
		assert.Equal(t, want, ToolHome(rel), rel)
	}
}
