package cluster

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	gstorage "github.com/tarantool/go-storage/v2"
	gsconnect "github.com/tarantool/go-storage/v2/connect"
	"github.com/tarantool/go-storage/v2/driver"
	"github.com/tarantool/go-storage/v2/driver/tcs"
	"github.com/tarantool/go-storage/v2/locker"
	"github.com/tarantool/go-storage/v2/operation"
	"github.com/tarantool/go-storage/v2/predicate"
	"github.com/tarantool/go-storage/v2/tx"
	"github.com/tarantool/go-storage/v2/watch"
	"github.com/tarantool/go-tarantool/v3"
	"github.com/vmihailenco/msgpack/v5"
	"github.com/vmihailenco/msgpack/v5/msgpcode"
)

var (
	errNoPeers = errors.New("the instance replicates from no other one")
	errPeers   = errors.New("cannot find the leader of the config storage: give the URI of " +
		"the leader, or let the user call box.info on this instance")
	errUnknownReplicaset = errors.New("the instance does not tell its replicaset")
)

// newFollowingStorage connects to an instance of a Tarantool config storage.
// The instance serves the reads. When it refuses a write as a replica, it is
// asked for the instances it replicates from, and the write goes to the leader
// among them (NewTCSLeaderStorage), with the credentials and the TLS settings
// of cfg. That takes the right to call box.info, which a user of a config
// storage does not need otherwise; without it the write fails.
func newFollowingStorage(ctx context.Context, cfg gsconnect.Config,
) (gstorage.Storage, gsconnect.CleanupFunc, error) {
	conn, err := connectTarantoolContext(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}

	following := &followingDriver{
		Driver: tcs.New(conn),
		cfg:    cfg,
		conn:   conn,
		mu:     sync.Mutex{},
		leader: nil,
	}

	return gstorage.NewStorage(following), following.close, nil
}

// followingDriver is the driver of newFollowingStorage.
type followingDriver struct {
	// Driver works with the instance.
	*tcs.Driver

	cfg  gsconnect.Config
	conn tarantool.Connector

	mu sync.Mutex
	// leader works with the leader; nil until it is needed.
	leader *leaderDriver
}

var _ driver.Driver = (*followingDriver)(nil)

// Execute implements driver.Driver.
func (d *followingDriver) Execute(ctx context.Context, predicates []predicate.Predicate,
	thenOps, elseOps []operation.Operation,
) (tx.Response, error) {
	resp, err := d.Driver.Execute(ctx, predicates, thenOps, elseOps)
	if err == nil || !isReadOnly(err) {
		return resp, err //nolint:wrapcheck // The driver is a proxy.
	}

	leader, errLeader := d.follow(ctx)
	if errLeader != nil {
		return resp, fmt.Errorf("%w; %w", err, errLeader)
	}

	return leader.Execute(ctx, predicates, thenOps, elseOps)
}

// Watch implements driver.Driver. A replica tells of the changes too.
func (d *followingDriver) Watch(ctx context.Context, key []byte,
) (<-chan watch.Event, func(), error) {
	return d.Driver.Watch(ctx, key) //nolint:wrapcheck // The driver is a proxy.
}

// NewLocker implements driver.Driver. A lock is a write.
func (d *followingDriver) NewLocker(ctx context.Context, name string, opts ...locker.Option,
) (locker.Locker, error) {
	state, err := readState(ctx, d.conn)
	if err != nil || !errors.Is(state.err, errReadOnly) {
		return d.Driver.NewLocker(ctx, name, opts...) //nolint:wrapcheck // The driver is a proxy.
	}

	leader, err := d.follow(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w; %w", state.err, err)
	}

	return leader.NewLocker(ctx, name, opts...)
}

// follow returns the driver that works with the leader of the storage.
func (d *followingDriver) follow(ctx context.Context) (*leaderDriver, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.leader != nil {
		return d.leader, nil
	}

	addresses, err := readPeers(ctx, d.conn)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errPeers, err)
	}

	state, err := readState(ctx, d.conn)
	if err == nil && state.replicaset == "" {
		err = errUnknownReplicaset
	}

	if err != nil {
		return nil, fmt.Errorf("%w: %w", errPeers, err)
	}

	endpoints := []gsconnect.Config{d.cfg}

	for _, address := range addresses {
		endpoint := d.cfg

		endpoint.Endpoints = []string{address}
		endpoints = append(endpoints, endpoint)
	}

	// The addresses are those the instances reach each other at. From here
	// one of them, such as 127.0.0.1:3301, may lead to another storage.
	d.leader = newLeaderDriver(newMembers(endpoints, state.replicaset), leaderTimeout)

	return d.leader, nil
}

func (d *followingDriver) close() {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.leader != nil {
		d.leader.close()
	}

	_ = d.conn.Close()
}

// readPeers returns the addresses of the instances the one conn is connected
// to replicates from.
func readPeers(ctx context.Context, conn tarantool.Connector) ([]string, error) {
	var infos []struct {
		Replication replication `msgpack:"replication"`
	}

	err := conn.Do(tarantool.NewCallRequest("box.info").Context(ctx)).GetTyped(&infos)
	if err != nil {
		return nil, fmt.Errorf("failed to call box.info: %w", err)
	}

	var addresses []string

	for _, info := range infos {
		for _, uri := range info.Replication {
			addresses = append(addresses, peerAddress(uri))
		}
	}

	if len(addresses) == 0 {
		return nil, errNoPeers
	}

	return addresses, nil
}

// peerAddress returns the address of the URI of a peer as box.info shows it,
// such as replicator@127.0.0.1:3301 or replicator@unix/:/run/i1.iproto.
func peerAddress(uri string) string {
	uri, _, _ = strings.Cut(uri, "?")

	address := uri[strings.LastIndex(uri, "@")+1:]

	if strings.HasPrefix(address, "unix/:") {
		return address
	}

	return "tcp://" + address
}

// replication are the URIs of the upstreams in box.info.replication.
type replication []string

var _ msgpack.CustomDecoder = (*replication)(nil)

// DecodeMsgpack implements msgpack.CustomDecoder. The table is indexed by the
// identifiers of the instances: it comes as an array, or as a map when some of
// them are missing.
func (r *replication) DecodeMsgpack(decoder *msgpack.Decoder) error {
	code, err := decoder.PeekCode()
	if err != nil {
		return fmt.Errorf("replication: %w", err)
	}

	isMap := msgpcode.IsFixedMap(code) || code == msgpcode.Map16 || code == msgpcode.Map32
	length := decoder.DecodeArrayLen

	if isMap {
		length = decoder.DecodeMapLen
	}

	count, err := length()
	if err != nil {
		return fmt.Errorf("replication: %w", err)
	}

	for range count {
		if isMap {
			err = decoder.Skip()
			if err != nil {
				return fmt.Errorf("replication: %w", err)
			}
		}

		var instance struct {
			Upstream struct {
				Peer string `msgpack:"peer"`
			} `msgpack:"upstream"`
		}

		err = decoder.Decode(&instance)
		if err != nil {
			return fmt.Errorf("replication: %w", err)
		}

		if instance.Upstream.Peer != "" {
			*r = append(*r, instance.Upstream.Peer)
		}
	}

	return nil
}

// isReadOnly tells whether err is the refusal of a write by a replica.
func isReadOnly(err error) bool {
	var serverErr tarantool.ServerError

	return errors.As(err, &serverErr) && strings.Contains(serverErr.Error(), readOnlyRefusal)
}
