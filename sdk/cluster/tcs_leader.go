package cluster

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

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
)

const (
	// leaderTimeout bounds the search of a leader and the attempts to write
	// to it. It covers an election with the default settings of Tarantool: 4
	// seconds to notice that the leader is gone and 5 seconds to elect.
	leaderTimeout = 15 * time.Second
	// leaderPollInterval is the pause between the attempts, and between the
	// questions to an instance.
	leaderPollInterval = 200 * time.Millisecond
	// leaderFresh is how long a leader that was found is not looked for again.
	// It covers the write of a command that goes right after the storage is
	// opened, and not a wait for the user to confirm it: the longer it is, the
	// likelier is a write to an instance that has died, with an unknown
	// outcome.
	leaderFresh = 100 * time.Millisecond
	// storageDisconnected is the status of an instance of a config storage
	// that does not reach the quorum.
	storageDisconnected = "disconnected"
)

// ErrNoLeader is wrapped by the error of a storage of
// NewTCSLeaderStorage when none of the endpoints is the leader.
var ErrNoLeader = errors.New("no leader of the config storage among the endpoints")

// ErrUnknownOutcome is wrapped by the error of a write to a storage of
// NewTCSLeaderStorage that may have been applied or not: the connection was
// lost, or the leader gave the write up without the quorum, and the next leader
// may still carry it out.
var ErrUnknownOutcome = errors.New("it is unknown whether the write was applied")

var (
	errReadOnly      = errors.New("the instance is read-only")
	errNoQuorum      = errors.New("the instance does not reach the quorum")
	errUnknownStatus = errors.New("the instance does not tell whether it is read-only")
	errStaleTerm     = errors.New("the instance is a leader of an old term")
	errNoAnswer      = errors.New("the instance has not answered")

	errOtherReplicaset = errors.New("the instance is of another replicaset")
)

// NewTCSLeaderStorage returns a Tarantool config storage that is served by
// its leader. endpoints are the instances of the storage, each with the
// credentials and the TLS settings of its own; all the instances should be
// there.
//
// A replica of a config storage does not forward a write to the leader, and
// the leader may change at any time. So the leader is looked for before a
// transaction, unless it was found a moment ago: the endpoints are asked at
// the same time, and the leader is the one that takes writes, reaches the
// quorum and has the latest election term of all. A writable instance of an
// older term is a leader that was replaced and does not know it yet.
//
// The answers of a majority of the endpoints are enough, so an instance that
// hangs is not waited for. A leader is elected by a majority, and two
// majorities have an instance in common: at least one of the instances that
// have answered knows the latest term.
//
// A transaction the instance refused, as it is not the leader any more, is
// repeated on the new leader, for up to 15 seconds or until the context ends.
// A write whose outcome is unknown is not repeated: its error wraps
// ErrUnknownOutcome. A watch and a lock stay on the leader they started on.
//
// The function itself fails when no leader is found. The caller must invoke
// cleanup when finished.
func NewTCSLeaderStorage(ctx context.Context, endpoints []gsconnect.Config,
) (gstorage.Storage, gsconnect.CleanupFunc, error) {
	return newLeaderStorage(ctx, newLeaderDriver(newMembers(endpoints, ""), leaderTimeout))
}

func newLeaderStorage(ctx context.Context, leader *leaderDriver,
) (gstorage.Storage, gsconnect.CleanupFunc, error) {
	err := leader.check(ctx)
	if err != nil {
		leader.close()

		return nil, nil, err
	}

	return gstorage.NewStorage(leader), leader.close, nil
}

// leaderNode is an instance of a config storage. Its methods are not called
// at the same time.
type leaderNode interface {
	// ask asks what the instance is, connecting to it when needed. The error
	// is of an instance that has not answered.
	ask(ctx context.Context) (nodeState, error)
	// execute runs a transaction on the connection ask has made.
	execute(ctx context.Context, predicates []predicate.Predicate,
		thenOps, elseOps []operation.Operation) (tx.Response, error)
	// connect returns a new connection to the instance.
	connect(ctx context.Context) (tarantool.Connector, error)
	// close closes the connection ask has made.
	close()
}

// nodeState is what an instance tells about itself.
type nodeState struct {
	// term is the election term the instance knows.
	term uint64
	// replicaset is the UUID of the replicaset of the instance, encoded.
	replicaset string
	// err is why the instance is not the leader; nil when it may be.
	err error
}

// member is an endpoint of a config storage, name for the messages.
type member struct {
	name string
	node leaderNode
}

// leaderDriver is the driver of a Tarantool config storage that works with
// the leader of the storage.
type leaderDriver struct {
	members []member
	// timeout bounds a transaction with all its attempts.
	timeout time.Duration

	// mu serializes the use of the members.
	mu sync.Mutex
	// term is the latest election term an instance has told of.
	term uint64
	// leader is the leader found last, at foundAt; nil when it is to be
	// looked for.
	leader  leaderNode
	foundAt time.Time
	// conns are the connections of the watches and the locks, which live
	// until the storage is closed.
	conns []tarantool.Connector
}

var _ driver.Driver = (*leaderDriver)(nil)

func newLeaderDriver(members []member, timeout time.Duration) *leaderDriver {
	return &leaderDriver{
		members: members,
		timeout: timeout,
		mu:      sync.Mutex{},
		term:    0,
		leader:  nil,
		foundAt: time.Time{},
		conns:   nil,
	}
}

// Execute implements driver.Driver.
func (d *leaderDriver) Execute(ctx context.Context, predicates []predicate.Predicate,
	thenOps, elseOps []operation.Operation,
) (tx.Response, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()

	writes := hasWrites(thenOps) || hasWrites(elseOps)

	// refusal is the error of the last attempt.
	var refusal error

	for {
		leader, err := d.find(ctx)
		if err != nil {
			if refusal != nil {
				err = fmt.Errorf("%w; the last attempt: %w", err, refusal)
			}

			return tx.Response{}, err
		}

		resp, err := leader.execute(ctx, predicates, thenOps, elseOps)
		if err == nil {
			return resp, nil
		}

		d.leader = nil

		refused := isRefused(err)

		switch {
		case !refused && !isInterrupted(err):
			return tx.Response{}, err
		case !refused && writes:
			return tx.Response{}, fmt.Errorf("%w: %w", ErrUnknownOutcome, err)
		}

		refusal = err

		if !pause(ctx, leaderPollInterval) {
			return tx.Response{}, refusal
		}
	}
}

// Watch implements driver.Driver.
func (d *leaderDriver) Watch(ctx context.Context, key []byte,
) (<-chan watch.Event, func(), error) {
	conn, err := d.connect(ctx)
	if err != nil {
		return nil, nil, err
	}

	return tcs.New(conn).Watch(ctx, key) //nolint:wrapcheck // The driver is a proxy.
}

// NewLocker implements driver.Driver.
func (d *leaderDriver) NewLocker(ctx context.Context, name string, opts ...locker.Option,
) (locker.Locker, error) {
	conn, err := d.connect(ctx)
	if err != nil {
		return nil, err
	}

	return tcs.New(conn).NewLocker(ctx, name, opts...) //nolint:wrapcheck // The driver is a proxy.
}

// check fails when the storage has no leader and gets none in time.
func (d *leaderDriver) check(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()

	_, err := d.find(ctx)

	return err
}

// connect returns a new connection to the leader that lives until close.
func (d *leaderDriver) connect(ctx context.Context) (tarantool.Connector, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()

	leader, err := d.find(ctx)
	if err != nil {
		return nil, err
	}

	conn, err := leader.connect(ctx)
	if err != nil {
		return nil, err
	}

	d.conns = append(d.conns, conn)

	return conn, nil
}

func (d *leaderDriver) close() {
	d.mu.Lock()
	defer d.mu.Unlock()

	for _, conn := range d.conns {
		_ = conn.Close()
	}

	for _, member := range d.members {
		member.node.close()
	}

	d.conns, d.leader = nil, nil
}

// find returns the leader, the one found last if it was a moment ago. It
// waits for the storage to elect one until ctx ends. It fails at once when no
// endpoint answers.
func (d *leaderDriver) find(ctx context.Context) (leaderNode, error) {
	if len(d.members) == 0 {
		return nil, errFailedToConnectToTarantoolAtLeastOneEndpointIsRequired
	}

	if d.leader != nil && time.Since(d.foundAt) < leaderFresh {
		return d.leader, nil
	}

	d.leader = nil

	// The instances are asked over and over, each at a pace of its own: one
	// that hangs delays the answers of no other.
	var workers sync.WaitGroup

	defer workers.Wait()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	answers := make(chan answer)

	for idx, member := range d.members {
		workers.Go(func() { poll(ctx, idx, member.node, answers) })
	}

	latest := make([]*answer, len(d.members))

	for {
		select {
		case <-ctx.Done():
			return nil, d.noLeader(latest)
		case got := <-answers:
			latest[got.idx] = &got
			d.term = max(d.term, got.state.term)
		}

		leader, wait := d.choose(latest)
		if leader != nil {
			d.leader, d.foundAt = leader, time.Now()

			return leader, nil
		}

		if !wait {
			return nil, d.noLeader(latest)
		}
	}
}

// answer is the answer of the member idx, or err when there is none.
type answer struct {
	idx   int
	state nodeState
	err   error
}

// poll asks node again and again until ctx ends.
func poll(ctx context.Context, idx int, node leaderNode, answers chan<- answer) {
	for {
		state, err := node.ask(ctx)

		// The end of the poll is no answer of the instance.
		if ctx.Err() != nil {
			return
		}

		select {
		case <-ctx.Done():
			return
		case answers <- answer{idx: idx, state: state, err: err}:
		}

		if !pause(ctx, leaderPollInterval) {
			return
		}
	}
}

// choose returns the leader according to the latest answers of the members,
// nil for a member that has not been heard of. When there is no leader yet, it
// returns whether it makes sense to wait for more answers: it does not when
// all the members are out of reach.
func (d *leaderDriver) choose(latest []*answer) (leaderNode, bool) {
	heard, answered := 0, 0

	for _, got := range latest {
		if got == nil {
			continue
		}

		heard++

		if got.err == nil {
			answered++
		}
	}

	if heard == len(latest) && answered == 0 {
		return nil, false
	}

	if heard < len(latest) && answered <= len(latest)/2 {
		return nil, true
	}

	for idx, got := range latest {
		if got != nil && got.err == nil && got.state.err == nil && got.state.term == d.term {
			return d.members[idx].node, false
		}
	}

	return nil, true
}

// noLeader returns the error that says what is wrong with every member.
func (d *leaderDriver) noLeader(latest []*answer) error {
	errs := make([]error, 0, len(latest))

	for idx, got := range latest {
		err := errNoAnswer

		switch {
		case got == nil:
		case got.err != nil:
			err = got.err
		case got.state.err != nil:
			err = got.state.err
		case got.state.term < d.term:
			err = fmt.Errorf("%w: %d, the latest one is %d", errStaleTerm, got.state.term, d.term)
		default:
			// The time has ended before enough of the others answered.
			continue
		}

		errs = append(errs, fmt.Errorf("%s: %w", d.members[idx].name, err))
	}

	return fmt.Errorf("%w: %w", ErrNoLeader, errors.Join(errs...))
}

// pause waits for the interval and returns false when ctx ends before.
func pause(ctx context.Context, interval time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(interval):
		return true
	}
}

// tcsNode is an instance of a config storage at endpoint.
type tcsNode struct {
	endpoint gsconnect.Config
	// replicaset is the UUID of the replicaset the instance must belong to,
	// encoded; empty for any.
	replicaset string
	// conn is the connection ask has made; nil when there is none.
	conn tarantool.Connector
}

var _ leaderNode = (*tcsNode)(nil)

// newMembers returns the members at endpoints. The ones that turn out to be
// in another replicaset than the given one, unless it is empty, are taken for
// unreachable.
func newMembers(endpoints []gsconnect.Config, replicaset string) []member {
	members := make([]member, 0, len(endpoints))
	for _, endpoint := range endpoints {
		members = append(members, member{
			name: strings.Join(endpoint.Endpoints, ","),
			node: &tcsNode{endpoint: endpoint, replicaset: replicaset, conn: nil},
		})
	}

	return members
}

// ask implements leaderNode.
func (n *tcsNode) ask(ctx context.Context) (nodeState, error) {
	state, err := n.askAny(ctx)
	if err == nil && n.replicaset != "" && state.replicaset != n.replicaset {
		return nodeState{term: 0, replicaset: "", err: nil}, errOtherReplicaset
	}

	return state, err
}

// askAny is ask that does not look at the replicaset of the instance.
func (n *tcsNode) askAny(ctx context.Context) (nodeState, error) {
	timeout := n.endpoint.DialTimeout
	if timeout == 0 {
		timeout = defaultStorageConnectTimeout
	}

	askCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if n.conn != nil {
		state, err := readState(askCtx, n.conn)
		// The connection is fine when it is the caller who gave up.
		if err == nil || ctx.Err() != nil {
			return state, err
		}

		n.close()
	}

	conn, err := n.connect(askCtx)
	if err != nil {
		return nodeState{term: 0, replicaset: "", err: nil}, err
	}

	n.conn = conn

	state, err := readState(askCtx, n.conn)
	if err != nil && ctx.Err() == nil {
		n.close()
	}

	return state, err
}

// execute implements leaderNode.
func (n *tcsNode) execute(ctx context.Context, predicates []predicate.Predicate,
	thenOps, elseOps []operation.Operation,
) (tx.Response, error) {
	if n.conn == nil {
		return tx.Response{}, tarantool.ErrConnectionNotReady
	}

	//nolint:wrapcheck // The node is a proxy.
	return tcs.New(n.conn).Execute(ctx, predicates, thenOps, elseOps)
}

// connect implements leaderNode.
func (n *tcsNode) connect(ctx context.Context) (tarantool.Connector, error) {
	return connectTarantoolContext(ctx, n.endpoint)
}

// close implements leaderNode.
func (n *tcsNode) close() {
	if n.conn != nil {
		_ = n.conn.Close()
		n.conn = nil
	}
}

// readState asks the instance conn is connected to what it is. It reads the
// events of the instance, which need no privileges: a user of a config storage
// may be granted nothing but the config.storage functions.
func readState(ctx context.Context, conn tarantool.Connector) (nodeState, error) {
	var status struct {
		ReadOnly *bool `msgpack:"is_ro"`
	}

	var election struct {
		Term uint64 `msgpack:"term"`
	}

	// The event of the config storage is absent on the versions that do not
	// publish it: the storage checks the quorum on a transaction anyway.
	var storage struct {
		Status string `msgpack:"status"`
	}

	// The UUID is only compared, so it is left encoded.
	var identity struct {
		Replicaset msgpack.RawMessage `msgpack:"replicaset_uuid"`
	}

	// The requests go together, for one round trip, and are waited for then.
	readStatus := requestEvent(ctx, conn, "box.status", &status)
	readElection := requestEvent(ctx, conn, "box.election", &election)
	readStorage := requestEvent(ctx, conn, "config.storage.info", &storage)
	readID := requestEvent(ctx, conn, "box.id", &identity)

	err := errors.Join(readStatus(), readElection(), readStorage(), readID())
	if err != nil {
		return nodeState{term: 0, replicaset: "", err: nil}, err
	}

	state := nodeState{term: election.Term, replicaset: string(identity.Replicaset), err: nil}

	switch {
	case status.ReadOnly == nil:
		state.err = errUnknownStatus
	case *status.ReadOnly:
		state.err = errReadOnly
	case storage.Status == storageDisconnected:
		state.err = errNoQuorum
	}

	return state, nil
}

// requestEvent requests the current value of the event key and returns a
// function that waits for it and stores it in value, which is left as it is
// when the event has none.
func requestEvent[T any](ctx context.Context, conn tarantool.Connector, key string, value *T,
) func() error {
	future := conn.Do(tarantool.NewWatchOnceRequest(key).Context(ctx))

	return func() error {
		var values []T

		err := future.GetTyped(&values)
		if err != nil {
			return fmt.Errorf("failed to read the event %s: %w", key, err)
		}

		if len(values) > 0 {
			*value = values[0]
		}

		return nil
	}
}

func hasWrites(ops []operation.Operation) bool {
	for _, op := range ops {
		if op.Type() != operation.TypeGet {
			return true
		}
	}

	return false
}

// readOnlyRefusal is the message of the error of a write on a replica.
const readOnlyRefusal = "Can't modify data on a read-only instance"

// refusals are the messages of the errors an instance that is not the leader,
// or not a working one yet, refuses a transaction with. The messages are
// matched rather than the codes, as the storage wraps the error of an
// operation of a transaction into a string of its own.
var refusals = []string{
	readOnlyRefusal,
	"The synchronous transaction queue ",
	"bad storage status: ",
}

// givenUp are the messages of the errors of a write the leader has given up
// waiting for the quorum of. The rollback is that of the leader alone: when the
// other instances have got the write already, the next leader carries it out.
var givenUp = []string{
	"Quorum collection for a synchronous transaction is timed out",
	"A rollback for a synchronous transaction is received",
}

// isRefused tells whether err is of a transaction that was surely not
// applied, as the instance is not the leader or never got it.
func isRefused(err error) bool {
	if errors.Is(err, tarantool.ErrConnectionNotReady) ||
		errors.Is(err, tarantool.ErrConnectionShutdown) {
		return true
	}

	var serverErr tarantool.ServerError

	return errors.As(err, &serverErr) && containsAny(serverErr.Error(), refusals)
}

// isInterrupted tells whether err is of a transaction that may have been
// applied or not.
func isInterrupted(err error) bool {
	var serverErr tarantool.ServerError

	return !errors.As(err, &serverErr) || containsAny(serverErr.Error(), givenUp)
}

func containsAny(message string, parts []string) bool {
	return slices.ContainsFunc(parts, func(part string) bool {
		return strings.Contains(message, part)
	})
}
