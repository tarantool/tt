package cluster

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gsconnect "github.com/tarantool/go-storage/v2/connect"
	"github.com/tarantool/go-storage/v2/operation"
	"github.com/vmihailenco/msgpack/v5"
)

// The IPROTO constants the fake instance needs.
const (
	iprotoCall        = 0x0a
	iprotoID          = 0x49
	iprotoWatchOnce   = 0x4d
	iprotoKeyTuple    = 0x21
	iprotoKeyFunction = 0x22
	iprotoKeyData     = 0x30
	iprotoKeyError    = 0x31
	iprotoKeyEvent    = 0x57
	iprotoError       = 0x8000
)

// infoDenied is the error of a call of box.info without the right to.
const infoDenied = "Execute access to function 'box.info' is denied for user 'client'"

// readOnlyMessage is how a config storage reports the write of a transaction
// on a read-only instance.
const readOnlyMessage = "builtin/config/storage/init.lua:482: on_success error: " +
	"builtin/config/storage/init.lua:388: operation 2 error: Can't modify data on a " +
	"read-only instance - state is election follower with term 2, leader is 1"

// The messages of the errors of a leader that has given a write up. The other
// instances may have got the write, and the next leader carries it out then.
const (
	quorumTimeoutMessage = "Quorum collection for a synchronous transaction is timed out"
	rollbackMessage      = "A rollback for a synchronous transaction is received"
)

// fakeInstance is an instance of a Tarantool config storage that answers as
// it is told to and records the transactions it gets.
type fakeInstance struct {
	addr string

	mu       sync.Mutex
	readOnly bool
	term     uint64
	storage  string
	// replicaset is the UUID of the replicaset.
	replicaset string
	// replication is box.info.replication; box.info is denied when it is nil.
	replication any
	// silent hides the box.status event.
	silent bool
	// frozen makes the instance hang: it accepts connections and answers
	// nothing.
	frozen bool
	// conns and asks count the connections and the questions what the
	// instance is.
	conns, asks int
	// onTxn answers a transaction: with an error message, or by closing the
	// connection. nil applies it. It is called with mu held.
	onTxn func() (message string, drop bool)
	// txns are the names of the operations of every transaction.
	txns [][]string
}

func startInstance(t *testing.T, readOnly bool, term uint64) *fakeInstance {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	inst := &fakeInstance{
		addr: listener.Addr().String(), readOnly: readOnly, term: term, storage: "connected",
		replicaset: "one",
	}

	var workers sync.WaitGroup

	workers.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}

			workers.Go(func() {
				defer func() { _ = conn.Close() }()

				_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
				inst.serve(conn)
			})
		}
	})

	t.Cleanup(func() {
		_ = listener.Close()

		workers.Wait()
	})

	return inst
}

// set changes the instance.
func (i *fakeInstance) set(change func()) {
	i.mu.Lock()
	defer i.mu.Unlock()

	change()
}

func (i *fakeInstance) transactions() [][]string {
	i.mu.Lock()
	defer i.mu.Unlock()

	return i.txns
}

// asked returns how many times the instance was asked what it is.
func (i *fakeInstance) asked() int {
	i.mu.Lock()
	defer i.mu.Unlock()

	return i.asks
}

// hangs tells whether the instance is frozen.
func (i *fakeInstance) hangs() bool {
	i.mu.Lock()
	defer i.mu.Unlock()

	return i.frozen
}

func (i *fakeInstance) serve(conn net.Conn) {
	i.set(func() { i.conns++ })

	if i.hangs() {
		_, _ = io.Copy(io.Discard, conn)

		return
	}

	salt := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))

	_, err := fmt.Fprintf(conn, "%-63s\n%-63s\n", "Tarantool 3.7.0 (Binary)", salt)
	if err != nil {
		return
	}

	for {
		var length [5]byte

		_, err := io.ReadFull(conn, length[:])
		if err != nil {
			return
		}

		packet := make([]byte, binary.BigEndian.Uint32(length[1:]))

		_, err = io.ReadFull(conn, packet)
		if err != nil {
			return
		}

		var (
			header map[uint64]uint64
			body   map[uint64]any
		)

		decoder := msgpack.NewDecoder(bytes.NewReader(packet))
		if decoder.Decode(&header) != nil || decoder.Decode(&body) != nil {
			return
		}

		if i.hangs() {
			_, _ = io.Copy(io.Discard, conn)

			return
		}

		code, answer, drop := i.answer(header[0], body)
		if drop {
			return
		}

		var response bytes.Buffer

		encoder := msgpack.NewEncoder(&response)
		if encoder.Encode(map[uint64]uint64{0: code, 1: header[1]}) != nil ||
			encoder.Encode(answer) != nil {
			return
		}

		binary.BigEndian.PutUint32(length[1:], uint32(response.Len())) //nolint:gosec

		_, err = conn.Write(append(length[:], response.Bytes()...))
		if err != nil {
			return
		}
	}
}

func (i *fakeInstance) answer(kind uint64, body map[uint64]any) (uint64, any, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()

	data := []any{}

	switch kind {
	case iprotoID:
		return 0, map[uint64]any{0x54: uint64(6), 0x55: []uint64{}}, false
	case iprotoWatchOnce:
		switch body[iprotoKeyEvent] {
		case "box.status":
			i.asks++

			if !i.silent {
				data = append(data, map[string]any{"is_ro": i.readOnly, "status": "running"})
			}
		case "box.election":
			data = append(data, map[string]any{"term": i.term, "is_ro": i.readOnly})
		case "config.storage.info":
			data = append(data, map[string]any{"status": i.storage})
		case "box.id":
			data = append(data, map[string]any{"replicaset_uuid": i.replicaset})
		}
	case iprotoCall:
		if body[iprotoKeyFunction] == "box.info" {
			if i.replication == nil {
				return iprotoError | 0x2a, map[uint64]any{iprotoKeyError: infoDenied}, false
			}

			data = append(data, map[string]any{"id": 1, "replication": i.replication})

			break
		}

		names := operationNames(body)

		i.txns = append(i.txns, names)

		if i.readOnly && i.onTxn == nil && slices.Contains(names, "put") {
			return iprotoError | 0x20, map[uint64]any{iprotoKeyError: readOnlyMessage}, false
		}

		if i.onTxn != nil {
			message, drop := i.onTxn()
			if message != "" || drop {
				return iprotoError | 0x20, map[uint64]any{iprotoKeyError: message}, drop
			}
		}

		data = append(data, map[string]any{
			"data":     map[string]any{"is_success": true, "responses": []any{}},
			"revision": 1,
		})
	}

	return 0, map[uint64]any{iprotoKeyData: data}, false
}

// operationNames returns the names of the operations of the call of
// config.storage.txn in body.
func operationNames(body map[uint64]any) []string {
	var names []string

	args, _ := body[iprotoKeyTuple].([]any)
	if len(args) == 0 {
		return nil
	}

	request, _ := args[0].(map[string]any)
	ops, _ := request["on_success"].([]any)

	for _, op := range ops {
		fields, _ := op.([]any)
		if len(fields) > 0 {
			names = append(names, fmt.Sprint(fields[0]))
		}
	}

	return names
}

func leaderOf(t *testing.T, timeout time.Duration, instances ...*fakeInstance) *leaderDriver {
	t.Helper()

	members := make([]member, 0, len(instances))
	for _, inst := range instances {
		members = append(members, member{name: inst.addr, node: &tcsNode{
			endpoint: gsconnect.Config{Endpoints: []string{inst.addr}, DialTimeout: time.Second},
		}})
	}

	leader := newLeaderDriver(members, timeout)
	t.Cleanup(leader.close)

	return leader
}

func put(ctx context.Context, leader *leaderDriver) error {
	_, err := leader.Execute(ctx, nil,
		[]operation.Operation{operation.Put([]byte("/key"), []byte("value"))}, nil)

	return err
}

// TestLeaderDriver_choosesLeader checks that a write goes to the leader,
// wherever it stands among the endpoints.
func TestLeaderDriver_choosesLeader(t *testing.T) {
	down := &fakeInstance{addr: "127.0.0.1:1"}

	cases := map[string]func(leader *fakeInstance) []*fakeInstance{
		"alone": func(leader *fakeInstance) []*fakeInstance {
			return []*fakeInstance{leader}
		},
		"after replicas": func(leader *fakeInstance) []*fakeInstance {
			return []*fakeInstance{
				startInstance(t, true, 2), startInstance(t, true, 2), leader,
			}
		},
		"after an endpoint that is down": func(leader *fakeInstance) []*fakeInstance {
			return []*fakeInstance{down, leader}
		},
		"after a leader of an old term": func(leader *fakeInstance) []*fakeInstance {
			return []*fakeInstance{startInstance(t, false, 1), leader}
		},
		"after an instance without the quorum": func(leader *fakeInstance) []*fakeInstance {
			lost := startInstance(t, false, 2)

			lost.storage = "disconnected"

			return []*fakeInstance{lost, leader}
		},
		"after an instance that does not tell": func(leader *fakeInstance) []*fakeInstance {
			silent := startInstance(t, false, 2)

			silent.silent = true

			return []*fakeInstance{silent, leader}
		},
		"with a replica behind on the term": func(leader *fakeInstance) []*fakeInstance {
			return []*fakeInstance{startInstance(t, true, 1), leader}
		},
	}

	for name, instances := range cases {
		t.Run(name, func(t *testing.T) {
			leader := startInstance(t, false, 2)
			all := instances(leader)

			require.NoError(t, put(t.Context(), leaderOf(t, 5*time.Second, all...)))

			for _, inst := range all {
				if inst == leader {
					assert.Equal(t, [][]string{{"put"}}, inst.transactions())
				} else {
					assert.Empty(t, inst.transactions())
				}
			}
		})
	}
}

// TestLeaderDriver_frozenReplica checks that a replica that hangs delays
// nothing, whether it hangs from the start or after it has answered.
func TestLeaderDriver_frozenReplica(t *testing.T) {
	leader := startInstance(t, false, 2)
	first := startInstance(t, true, 2)
	second := startInstance(t, true, 2)

	first.set(func() { first.frozen = true })

	members := leaderOf(t, 30*time.Second, first, leader, second)
	for _, member := range members.members {
		node, ok := member.node.(*tcsNode)
		require.True(t, ok)

		node.endpoint.DialTimeout = 20 * time.Second
	}

	started := time.Now()

	require.NoError(t, members.check(t.Context()))
	require.NoError(t, put(t.Context(), members))

	first.set(func() { first.frozen = false })
	// Search until the first one, which answers now, has been heard of.
	require.Eventually(t, func() bool {
		members.leader = nil

		return members.check(t.Context()) == nil && first.asked() > 0
	}, 10*time.Second, 10*time.Millisecond)

	second.set(func() { second.frozen = true })

	members.leader = nil

	require.NoError(t, put(t.Context(), members))
	assert.Less(t, time.Since(started), 15*time.Second)
	assert.Len(t, leader.transactions(), 2)
}

// TestLeaderDriver_asksOnce checks that a write right after the storage is
// opened asks the leader nothing again, and that a later one asks it on the
// same connection.
func TestLeaderDriver_asksOnce(t *testing.T) {
	inst := startInstance(t, false, 2)
	leader := leaderOf(t, 10*time.Second, inst)

	require.NoError(t, leader.check(t.Context()))
	require.NoError(t, put(t.Context(), leader))
	assert.Equal(t, 1, inst.asked())

	leader.foundAt = time.Now().Add(-2 * leaderFresh)

	require.NoError(t, put(t.Context(), leader))
	assert.Equal(t, 2, inst.asked())

	inst.set(func() { assert.Equal(t, 1, inst.conns) })
}

// TestLeaderDriver_noLeader checks that the error says what is wrong with
// every endpoint, a leader of an old term included.
func TestLeaderDriver_noLeader(t *testing.T) {
	stale := startInstance(t, false, 1)
	replica := startInstance(t, true, 2)

	err := put(t.Context(), leaderOf(t, 300*time.Millisecond, stale, replica))
	require.ErrorIs(t, err, ErrNoLeader)
	require.ErrorContains(t, err,
		stale.addr+": the instance is a leader of an old term: 1, the latest one is 2")
	require.ErrorContains(t, err, replica.addr+": the instance is read-only")
	assert.Empty(t, stale.transactions())
	assert.Empty(t, replica.transactions())

	_, _, err = newLeaderStorage(t.Context(), leaderOf(t, 300*time.Millisecond, replica))
	require.ErrorIs(t, err, ErrNoLeader)

	// There is nothing to wait for when no endpoint is reachable.
	started := time.Now()

	err = put(t.Context(), leaderOf(t, time.Minute, &fakeInstance{addr: "127.0.0.1:1"}))
	require.ErrorIs(t, err, ErrNoLeader)
	assert.Less(t, time.Since(started), 10*time.Second)
}

// TestLeaderDriver_waitsForElection checks that a write waits for a leader to
// be elected.
func TestLeaderDriver_waitsForElection(t *testing.T) {
	first := startInstance(t, true, 2)
	second := startInstance(t, true, 2)

	time.AfterFunc(400*time.Millisecond, func() {
		second.set(func() { second.readOnly, second.term = false, 3 })
	})

	require.NoError(t, put(t.Context(), leaderOf(t, 10*time.Second, first, second)))
	assert.Empty(t, first.transactions())
	assert.Equal(t, [][]string{{"put"}}, second.transactions())
}

// TestLeaderDriver_repeatsRefused checks that a transaction the old leader
// refused, as the leader changed after it was found, goes to the new one.
func TestLeaderDriver_repeatsRefused(t *testing.T) {
	for _, message := range []string{readOnlyMessage, "bad storage status: disconnected"} {
		first := startInstance(t, false, 2)
		second := startInstance(t, true, 2)

		first.onTxn = func() (string, bool) {
			first.readOnly, first.term = true, 3

			second.set(func() { second.readOnly, second.term = false, 3 })

			return message, false
		}

		require.NoError(t, put(t.Context(), leaderOf(t, 10*time.Second, first, second)))
		assert.Equal(t, [][]string{{"put"}}, first.transactions())
		assert.Equal(t, [][]string{{"put"}}, second.transactions())
	}
}

// TestLeaderDriver_unknownOutcome checks that a write that may have been
// applied is not repeated, and a read is.
func TestLeaderDriver_unknownOutcome(t *testing.T) {
	for name, onTxn := range map[string]func() (string, bool){
		"connection lost": func() (string, bool) { return "", true },
		"no quorum":       func() (string, bool) { return quorumTimeoutMessage, false },
		"given up":        func() (string, bool) { return rollbackMessage, false },
	} {
		t.Run(name, func(t *testing.T) {
			inst := startInstance(t, false, 2)

			inst.onTxn = onTxn

			leader := leaderOf(t, 10*time.Second, inst)

			require.ErrorIs(t, put(t.Context(), leader), ErrUnknownOutcome)
			assert.Len(t, inst.transactions(), 1)

			inst.set(func() {
				inst.txns = nil
				inst.onTxn = func() (string, bool) {
					if len(inst.txns) == 1 {
						return onTxn()
					}

					return "", false
				}
			})

			_, err := leader.Execute(t.Context(), nil,
				[]operation.Operation{operation.Get([]byte("/key"))}, nil)
			require.NoError(t, err)
			assert.Len(t, inst.transactions(), 2)
		})
	}
}

// TestLeaderDriver_reportsOtherErrors checks that an error that has nothing
// to do with the leader is returned at once.
func TestLeaderDriver_reportsOtherErrors(t *testing.T) {
	const denied = "Execute access to function 'config.storage.txn' is denied for user 'guest'"

	inst := startInstance(t, false, 2)

	inst.onTxn = func() (string, bool) { return denied, false }

	err := put(t.Context(), leaderOf(t, 10*time.Second, inst))
	require.ErrorContains(t, err, denied)
	require.NotErrorIs(t, err, ErrUnknownOutcome)
	assert.Len(t, inst.transactions(), 1)
}
