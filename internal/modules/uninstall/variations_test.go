package uninstall

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// Homebrew lays two kinds of variations over the top level of an
// installed caskfile before it uninstalls: "variations" (another macOS
// or processor) and "language_variations" (the language of the user:
// CaskStructGenerator.generate_cask_struct_hash merges each over the
// hash, CaskStruct#localise picks one, and cask_loader.rb takes the
// artifacts from the localised struct). A language variation can carry
// "artifacts" like the other kind, at the top level or inside a
// variation of a platform. Two casks of the present catalog do
// (cave-story, wondershare-edrawmax: another name of the application).
func TestLanguageVariationsOfTheDefinitionCount(t *testing.T) {
	more := `[{"pkg":["Zed.pkg"]},{"uninstall":[{"pkgutil":"dev.zed.pkg","launchctl":"dev.zed.helper"}]}]`
	languages := `[{"languages":["en"],"default":true,"value":"en"},` +
		`{"languages":["ja"],"value":"ja","artifacts":` + more + `}]`

	for name, caskfile := range map[string]string{
		"at the top level": `{"artifacts":[{"app":["Zed.app"]}],"language_variations":` + languages + `}`,
		"inside a variation of a platform": `{"artifacts":[{"app":["Zed.app"]}],` +
			`"variations":{"arm64_sonoma":{"language_variations":` + languages + `},` +
			`"sonoma":{"language_variations":` + languages + `}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})
			writeCask(t, e, caskFixture{token: "zed", caskfile: caskfile})

			casks := readCasks(e)
			require.Len(t, casks, 1)
			assert.False(t, casks[0].whole(),
				"a definition whose language variations install a package was taken for a simple one")
		})
	}
}

// Homebrew lays a variation over the top level key by key
// (json.merge(variation) in Homebrew::API.merge_variations), so the
// uninstall stanza, the flight blocks and the target of the
// application can only change through the "artifacts" of a variation.
// Each of them alone makes the definition one broom does not read.
func TestWhatAVariationCanChangeIsCovered(t *testing.T) {
	for name, artifacts := range map[string]string{
		"an uninstall stanza":        `[{"app":["Zed.app"]},{"uninstall":[{"launchctl":"dev.zed.helper"}]}]`,
		"a flight block":             `[{"app":["Zed.app"]},{"uninstall_preflight":null}]`,
		"another target":             `[{"app":["Zed.app",{"target":"Zed Preview.app"}]}]`,
		"no artifacts at all (null)": `null`,
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})
			writeCask(t, e, caskFixture{
				token:    "zed",
				caskfile: `{"artifacts":[{"app":["Zed.app"]}],"variations":{"arm64_sequoia":{"artifacts":` + artifacts + `}}}`,
			})

			casks := readCasks(e)
			require.Len(t, casks, 1)
			assert.False(t, casks[0].whole())
		})
	}
}

// The engine protects two kinds of places nothing may enter: the
// trees of the hard denylist (~/.ssh), which a receipt no longer leads
// into, and library packages and backup stores, protected by name
// wherever they are (safedelete.ProtectedName: a scan stays out of
// them). A receipt still leads into the second kind.
func TestAReceiptDoesNotLeadIntoALibraryPackage(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Synth.app", bundle{id: "com.example.synth", name: "Synth"})
	envtest.Write(t, e.SysPath("private", "var", "db", "receipts", "com.example.synth.pkg.plist"), 256)

	photo := e.HomePath("Pictures", "Photos Library.photoslibrary", "database", "Photos.sqlite")
	envtest.Write(t, photo, 64)

	rel, err := filepath.Rel(e.Root, photo)
	require.NoError(t, err)

	r := scan(t, e, &fake{pkgutil: []fakePackage{{
		id: "com.example.synth.pkg", files: []string{"Applications/Synth.app", filepath.ToSlash(rel)},
	}}})

	for _, f := range r.findings {
		assert.NotEqual(t, photo, f.Path, "a file inside the Photos library is listed (%s)", f.Stays)
	}
}
