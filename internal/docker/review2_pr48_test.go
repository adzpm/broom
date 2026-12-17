package docker

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Three records of a build, as Docker 29.10.1 (API 1.57) lists them in
// GET /system/df on the Mac this was reviewed on, copied from its answer
// with only the IDs and sizes shortened: the daemon writes the key of
// the parents with a space before it, " Parents". The root of the chain
// is listed first.
const chainOfARealDaemon = `{"Images":[],"Containers":[],"Volumes":[],"BuildCache":[
 {"ID":"root0000000000000000000aa","Type":"regular","Description":"[stage-0 1/3] COPY a /a",
  "InUse":false,"Shared":false,"Size":24576,"CreatedAt":"2026-12-17T17:52:37.399Z","UsageCount":1},
 {"ID":"middle00000000000000000bb"," Parents":["root0000000000000000000aa"],"Type":"regular",
  "Description":"[stage-0 2/3] COPY b /b","InUse":false,"Shared":false,"Size":24576,"UsageCount":1},
 {"ID":"leaf000000000000000000dcc"," Parents":["middle00000000000000000bb"],"Type":"regular",
  "Description":"[stage-0 3/3] COPY c /c","InUse":false,"Shared":false,"Size":24576,"UsageCount":1}]}`

// The daemon keeps a record while a record built on it is there: on
// that Mac, POST /build/prune?filters={"id":["^<root>$"]} answered
// {"CachesDeleted":null,"SpaceReclaimed":0} until the leaf and the
// middle record were gone. So the records must come out the leaf first,
// which needs the parents as the daemon really names them. Read under
// "Parents" only, no record has a parent, the order is the daemon's, and
// in that order the daemon keeps 244 of the 384 records of that Mac
// (7.96 GB of 18.97 GB) on the first run.
func TestTheParentsAreReadAsTheDaemonNamesThem(t *testing.T) {
	d := newDaemon(t, map[string]string{
		"GET /system/df":                         chainOfARealDaemon,
		`GET /images/json?{"dangling":["true"]}`: `[]`,
	})

	inv, err := New(System{}, d.socket).Inventory(context.Background())
	require.NoError(t, err)
	require.Len(t, inv.Cache, 3)

	order := []string{inv.Cache[0].ID, inv.Cache[1].ID, inv.Cache[2].ID}

	assert.Equal(t, []string{"leaf000000000000000000dcc", "middle00000000000000000bb", "root0000000000000000000aa"},
		order, "a record goes before the one it is built on")
}

// One request names one record. An answer that lists other records as
// deleted says that the daemon did not hold to the filter (an older or
// another daemon behind the socket): that is not a success to go on
// from with the next request.
func TestAPruneThatTookOtherRecordsIsNotASuccess(t *testing.T) {
	d := newDaemon(t, map[string]string{
		`POST /build/prune?{"id":["^(a1)$"]}`: `{"CachesDeleted":["a1","a10","zz"],"SpaceReclaimed":900000000}`,
	})

	_, err := New(System{}, d.socket).Run(context.Background(), PruneRequest(d.socket, []string{"a1"}).Argv())
	require.ErrorIs(t, err, ErrOtherRecords, "the daemon deleted records the request did not name")
	assert.Contains(t, err.Error(), "a10")
	assert.Len(t, d.sent(), 1, "the request was sent and answered, and the answer refused")
}

// The socket is checked for what it is and whose it is. The folder it
// stands in is not looked at: in a folder every user may write, and
// that keeps no entry to its owner (no sticky bit), anyone can put
// another socket under the same name between the check and the dial.
func TestASocketInAFolderAnyoneMayWriteIsNotUsed(t *testing.T) {
	dir, err := os.MkdirTemp("", "bd") //nolint:usetesting // short: a socket path has a limit
	require.NoError(t, err)

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	require.NoError(t, os.Chmod(dir, 0o777))

	socket := filepath.Join(dir, "d.sock")

	l, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", socket)
	require.NoError(t, err)

	t.Cleanup(func() { _ = l.Close() })

	require.Error(t, CheckSocket(socket))
}
