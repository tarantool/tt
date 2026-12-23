package cluster

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gstorage "github.com/tarantool/go-storage/v2"
	gsconnect "github.com/tarantool/go-storage/v2/connect"
	"github.com/tarantool/go-storage/v2/operation"
)

func followingFrom(t *testing.T, inst *fakeInstance) gstorage.Storage {
	t.Helper()

	stor, cleanup, err := newFollowingStorage(t.Context(), gsconnect.Config{
		Endpoints: []string{"tcp://" + inst.addr}, DialTimeout: time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(cleanup)

	return stor
}

func write(t *testing.T, stor gstorage.Storage) error {
	t.Helper()

	_, err := stor.Tx(t.Context()).Then(operation.Put([]byte("/key"), []byte("value"))).Commit()

	return err
}

// peer is an instance in box.info.replication.
func peer(uri string) map[string]any {
	return map[string]any{"id": 1, "upstream": map[string]any{"peer": uri, "status": "follow"}}
}

// TestFollowingStorage checks that a write to a replica goes to the leader,
// whichever way the instances are listed, and that the reads stay.
func TestFollowingStorage(t *testing.T) {
	self := map[string]any{"id": 1}

	for name, replication := range map[string]func(leader, other string) any{
		"array": func(leader, other string) any {
			return []any{peer(other), self, peer(leader)}
		},
		"array with a gap": func(leader, _ string) any {
			return []any{peer(leader), nil, self}
		},
		"map": func(leader, other string) any {
			return map[int]any{2: self, 5: peer(leader), 7: peer(other)}
		},
	} {
		t.Run(name, func(t *testing.T) {
			replica := startInstance(t, true, 2)
			other := startInstance(t, true, 2)
			leader := startInstance(t, false, 2)

			replica.replication = replication("replicator@"+leader.addr, "replicator@"+other.addr)

			stor := followingFrom(t, replica)
			require.NoError(t, write(t, stor))
			require.NoError(t, write(t, stor))

			_, err := stor.Tx(t.Context()).Then(operation.Get([]byte("/key"))).Commit()
			require.NoError(t, err)

			assert.Equal(t, [][]string{{"put"}, {"put"}}, leader.transactions())
			assert.Equal(t, [][]string{{"put"}, {"put"}, {"get"}}, replica.transactions())
			assert.Empty(t, other.transactions())
		})
	}
}

// TestFollowingStorage_leader checks that nothing is looked for when the
// instance is the leader itself.
func TestFollowingStorage_leader(t *testing.T) {
	leader := startInstance(t, false, 2)

	require.NoError(t, write(t, followingFrom(t, leader)))
	assert.Equal(t, [][]string{{"put"}}, leader.transactions())
	assert.Zero(t, leader.asked())
}

// TestFollowingStorage_denied checks that a write to a replica that does not
// tell its peers fails with the refusal, and the error says what to do.
func TestFollowingStorage_denied(t *testing.T) {
	err := write(t, followingFrom(t, startInstance(t, true, 2)))
	require.ErrorContains(t, err, readOnlyRefusal)
	require.ErrorContains(t, err, "give the URI of the leader, or let the user call box.info")
	require.ErrorContains(t, err, infoDenied)

	alone := startInstance(t, true, 2)

	alone.replication = []any{map[string]any{"id": 1}}

	err = write(t, followingFrom(t, alone))
	require.ErrorContains(t, err, readOnlyRefusal)
	require.ErrorIs(t, err, errNoPeers)
}

// TestFollowingStorage_otherReplicaset checks that nothing is written to an
// instance of another storage, which the address of a peer may lead to from
// where tt runs.
func TestFollowingStorage_otherReplicaset(t *testing.T) {
	replica := startInstance(t, true, 2)
	stranger := startInstance(t, false, 9)

	stranger.replicaset = "two"
	replica.replication = []any{map[string]any{"id": 1}, peer("replicator@" + stranger.addr)}

	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()

	_, err := followingFrom(t, replica).Tx(ctx).
		Then(operation.Put([]byte("/key"), []byte("value"))).Commit()
	require.ErrorIs(t, err, ErrNoLeader)
	require.ErrorIs(t, err, errOtherReplicaset)
	assert.Empty(t, stranger.transactions())
}

func TestPeerAddress(t *testing.T) {
	for uri, want := range map[string]string{
		"replicator@127.0.0.1:3301":           "tcp://127.0.0.1:3301",
		"127.0.0.1:3301":                      "tcp://127.0.0.1:3301",
		"replicator@[::1]:3301?transport=ssl": "tcp://[::1]:3301",
		"replicator@unix/:/run/i1.iproto":     "unix/:/run/i1.iproto",
	} {
		assert.Equal(t, want, peerAddress(uri))
	}
}
