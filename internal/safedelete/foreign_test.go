package safedelete

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

func TestInstallationPart(t *testing.T) {
	for _, rel := range []string{
		"Users", "System", "Library", "Applications", "private", "usr", "bin", "sbin", "cores", "opt",
		"users", "SYSTEM", // case does not matter on macOS volumes
		"Users/bob", "Users/bob/Library",
		"Users/bob/.ssh", "Users/bob/.ssh/id_ed25519",
		"Users/bob/Library/Keychains", "Users/bob/Library/Keychains/login.keychain-db",
	} {
		assert.True(t, installationPart(splitRel(rel)), rel)
	}

	for _, rel := range []string{
		"Footage", "Footage/Users", "Backups/old/System",
		"Users/bob/Movies", "Users/bob/Movies/clip.mov", "Users/bob/Library/Caches",
		"System/Library", "Library/Caches", // inside, the top folder protects only itself
	} {
		assert.False(t, installationPart(splitRel(rel)), rel)
	}
}

func splitRel(rel string) []string { return strings.Split(rel, "/") }

// TestOtherInstallationOnAVolume runs against a disk image laid out
// like the disk of another Mac.
func TestOtherInstallationOnAVolume(t *testing.T) {
	f := newFixture(t)
	mount, _ := volume(t, f, "APFS")

	for _, rel := range []string{
		"System/Library/CoreServices/SystemVersion.plist",
		"Library/Preferences/x.plist",
		"Applications/Old.app/Contents/Info.plist",
		"private/var/db/x",
		"usr/local/bin/tool",
		"Users/bob/.ssh/id_ed25519",
		"Users/bob/Library/Keychains/login.keychain-db",
		"Users/bob/Movies/clip.mov",
		"Footage/clip.mov",
	} {
		envtest.Write(t, filepath.Join(mount, filepath.FromSlash(rel)), 100)
	}

	rule := core.Rule{ID: "on-volume", Disposal: core.DisposalTrash, Roots: []core.Root{{Path: mount}}}

	for _, disposal := range []core.Disposal{core.DisposalTrash, core.DisposalPermanent} {
		r := rule
		r.Disposal = disposal

		for _, rel := range []string{
			"System", "Library", "Applications", "private", "usr", "Users",
			"Users/bob", "Users/bob/Library",
			"Users/bob/.ssh", "Users/bob/.ssh/id_ed25519",
			"Users/bob/Library/Keychains", "Users/bob/Library/Keychains/login.keychain-db",
		} {
			path := filepath.Join(mount, filepath.FromSlash(rel))
			err := f.engine.Plan([]Item{f.itemFor(r, path, disposal)})[0].Err

			require.ErrorIs(t, err, ErrProtected, "%s %s", disposal, rel)
			assert.Contains(t, Explain(err), reasonInstallation)
		}
	}

	results := f.run(f.itemFor(rule, filepath.Join(mount, "Users", "bob", ".ssh"), core.DisposalTrash))
	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	assert.FileExists(t, filepath.Join(mount, "Users", "bob", ".ssh", "id_ed25519"))

	// What is not part of the installation still goes.
	for _, rel := range []string{"Users/bob/Movies/clip.mov", "Footage"} {
		results := f.run(f.itemFor(rule, filepath.Join(mount, filepath.FromSlash(rel)), core.DisposalTrash))
		assert.Equal(t, OutcomeTrashed, results[0].Outcome, "%s: %v", rel, results[0].Err)
	}
}

func TestCredentialFilesAreProtected(t *testing.T) {
	f, rule := trashFixture(t)

	for _, rel := range []string{
		".config/gh/hosts.yml", ".docker/config.json", ".git-credentials", ".npmrc", ".pypirc",
		".gradle/gradle.properties", ".m2/settings.xml", ".cargo/credentials", ".cargo/credentials.toml",
		".gem/credentials", ".azure/msal_token_cache.json", ".config/gcloud/credentials.db",
		".vault-token", ".pgpass", ".my.cnf",
	} {
		path := f.env.HomePath(filepath.FromSlash(rel))
		envtest.Write(t, path, 10)

		for _, disposal := range []core.Disposal{core.DisposalTrash, core.DisposalPermanent} {
			r := rule
			r.Disposal = disposal

			err := f.engine.Plan([]Item{f.itemFor(r, path, disposal)})[0].Err
			require.ErrorIs(t, err, ErrProtected, "%s %s", disposal, rel)
			assert.Contains(t, Explain(err), reasonCredentials, rel)
		}
	}

	// The folders around them cannot go either; their caches still may.
	for _, rel := range []string{".docker", ".gradle", ".m2", ".cargo", ".config/gh"} {
		err := f.engine.Plan([]Item{f.itemFor(rule, f.env.HomePath(filepath.FromSlash(rel)), core.DisposalTrash)})[0].Err
		require.ErrorIs(t, err, ErrProtected, rel)
	}

	envtest.Write(t, f.env.HomePath(".gradle", "caches", "x"), 10)
	err := f.engine.Plan([]Item{f.itemFor(rule, f.env.HomePath(".gradle", "caches"), core.DisposalTrash)})[0].Err
	require.NoError(t, err)
}
