package docker

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// listenIn puts a listening socket into a folder and returns its path.
func listenIn(t *testing.T, dir string) string {
	t.Helper()

	socket := filepath.Join(dir, "d.sock")

	l, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", socket)
	require.NoError(t, err)

	t.Cleanup(func() { _ = l.Close() })

	return socket
}

// shortDir is a folder of the temporary directory with a short path: a
// socket path has a limit.
func shortDir(t *testing.T, mode os.FileMode) string {
	t.Helper()

	dir, err := os.MkdirTemp("", "bd") //nolint:usetesting // short: a socket path has a limit
	require.NoError(t, err)

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	require.NoError(t, os.Chmod(dir, mode))

	return dir
}

// Every folder up to the root is looked at, not only the one the socket
// stands in: whoever may write to a folder above can put another folder
// in its place. At a097a8cf no test fails when safeFolders stops at the
// first folder.
func TestEveryFolderAboveTheSocketIsLookedAt(t *testing.T) {
	open := shortDir(t, 0o777)
	inner := filepath.Join(open, "in")
	require.NoError(t, os.Mkdir(inner, 0o700))

	require.ErrorIs(t, CheckSocket(listenIn(t, inner)), ErrUnsafeSocket)
}

// A link to the socket: the folders of the link and the folders of what
// it leads to are both looked at, each on its own. At a097a8cf no test
// fails when either of the two looks is taken out alone.
func TestTheFoldersOfALinkAndOfItsTargetAreBothLookedAt(t *testing.T) {
	safe, open := shortDir(t, 0o700), shortDir(t, 0o777)

	// The link where anyone may replace it, the socket in a safe folder.
	link := filepath.Join(open, "l.sock")
	require.NoError(t, os.Symlink(listenIn(t, safe), link))
	require.ErrorIs(t, CheckSocket(link), ErrUnsafeSocket, "the folder of the link")

	// The link in a safe folder, the socket where anyone may replace it.
	link = filepath.Join(safe, "l.sock")
	require.NoError(t, os.Symlink(listenIn(t, open), link))
	require.ErrorIs(t, CheckSocket(link), ErrUnsafeSocket, "the folder of what the link leads to")
}
