package cli

import (
	"testing"

	"github.com/adzpm/broom/internal/env/envtest"
)

// The same as TestCachesThatCannotBeReadInFull, with the folders
// refused as macOS privacy protection refuses them: with EPERM.
func TestCachesUnderPrivacyProtection(t *testing.T) {
	if root, child := envtest.ProtectedRoot(); child {
		checkUnreadableCaches(t, envtest.At(t, root, chrome))

		return
	}

	e := fixture(t)
	envtest.Protected(t, e.Root, unreadableCaches(t, e)...)
}
