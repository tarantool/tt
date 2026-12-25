package cluster

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tarantool/go-storage/v2/operation"
	"github.com/tarantool/go-storage/v2/predicate"
	"github.com/tarantool/go-storage/v2/tx"
	"github.com/tarantool/go-tarantool/v3"
)

// The fuzz target runs the driver against a model of a config storage while a
// script decoded from the input elects leaders, freezes, kills and partitions
// the instances and breaks the connections. The model keeps to what elections
// guarantee: a leader is elected by a majority, and a write is applied only by
// the leader of the latest term with a majority behind it. The clock is that
// of testing/synctest, so a script takes no real time, and a driver that hangs
// is a deadlock the test reports.
//
// Script layout: two header bytes, then two bytes per step (op, argument).
// Any byte string decodes. A run that fails logs its events.

const (
	simTimeout = 15 * time.Second
	simAsk     = time.Second
	simLatency = time.Millisecond
	simSynchro = 5 * time.Second
	// simBetween is the pause after the first command. It grows with every
	// next one, so that a long script runs a hundred commands, not thousands.
	simBetween  = 70 * time.Millisecond
	simMaxSteps = 48
	// simHealed bounds a write once the storage is well again, with an
	// instance that hangs at most: a pause after a refusal and the round
	// trips, and no wait for the one that hangs.
	simHealed = 2 * leaderPollInterval
)

// The operations of a script.
const (
	simElect = iota
	simLearn
	simStepDown
	simFreeze
	simThaw
	simKill
	simRestart
	simLoseQuorum
	simReachQuorum
	simDropBefore
	simDropAfter
	simGiveUp
	simWait
	simOps
)

// simDelays are the pauses after a step.
var simDelays = [...]time.Duration{
	0, simLatency, 50 * time.Millisecond, 300 * time.Millisecond, 1500 * time.Millisecond,
	7 * time.Second,
}

var errSimRefused = errors.New("sim: connection refused")

// simStorage is the model of a config storage.
type simStorage struct {
	mu    sync.Mutex
	nodes []*simNode
	// term is the latest term a leader was elected in.
	term uint64
	// applied counts how many times the write of a key was applied.
	applied map[string]int
	// attempts are the outcomes of the attempts to write a key, in order;
	// false is an attempt with an unknown one.
	attempts map[string][]bool
	driver   *leaderDriver
	started  time.Time
	events   []string
	failures []string
	// servers are the transactions the instances are working on, which go on
	// when the client has given up.
	servers sync.WaitGroup
}

// simNode is an instance of the model.
type simNode struct {
	storage *simStorage
	idx     int

	alive    bool
	writable bool
	term     uint64
	// quorum is what the instance publishes of the quorum.
	quorum bool
	// dropBefore and dropAfter break the connection of the next transaction
	// before it is applied and after.
	dropBefore, dropAfter bool
	// giveUp makes the instance give the next write up after the others have
	// got it: it reports a rollback, and the next leader carries the write out.
	giveUp bool
	// frozen is closed when the instance thaws; nil when it is not frozen.
	frozen chan struct{}
	// toldTerm is the term the instance has told the driver last.
	toldTerm uint64
	// toldAt is when it was.
	toldAt time.Time
}

var _ leaderNode = (*simNode)(nil)

func (s *simStorage) logf(format string, args ...any) {
	s.events = append(s.events,
		fmt.Sprintf("%8s ", time.Since(s.started))+fmt.Sprintf(format, args...))
}

func (s *simStorage) failf(format string, args ...any) {
	s.logf("FAILURE: "+format, args...)

	s.failures = append(s.failures, fmt.Sprintf(format, args...))
}

// majority tells whether node has a majority of working instances, itself
// included.
func (s *simStorage) majority(node *simNode) bool {
	working := 0

	for _, other := range s.nodes {
		if other.alive && other.frozen == nil {
			working++
		}
	}

	return node.alive && node.frozen == nil && working > len(s.nodes)/2
}

// elect makes node the leader of a new term. A bare majority votes for it: the
// others, the old leader among them, know nothing.
func (s *simStorage) elect(node *simNode) {
	if !s.majority(node) {
		return
	}

	s.term++

	voters := 0

	for shift := range s.nodes {
		voter := s.nodes[(node.idx+shift)%len(s.nodes)]
		if voter.alive && voter.frozen == nil && voters <= len(s.nodes)/2 {
			voter.term, voter.writable = s.term, voter == node
			voters++
		}
	}

	node.quorum = true
}

func (s *simStorage) apply(step int, node *simNode) {
	s.mu.Lock()
	defer s.mu.Unlock()

	names := [...]string{
		"elect", "learn", "step down", "freeze", "thaw", "kill", "restart", "lose quorum",
		"reach quorum", "drop before", "drop after", "give up", "wait",
	}
	s.logf("%s %d", names[step], node.idx)

	switch step {
	case simElect:
		s.elect(node)
	case simLearn:
		if node.alive && node.frozen == nil && node.term < s.term {
			node.term, node.writable = s.term, false
		}
	case simStepDown:
		node.writable = false
	case simFreeze:
		if node.frozen == nil {
			node.frozen = make(chan struct{})
		}
	case simThaw:
		node.thaw()
	case simKill:
		node.alive, node.writable = false, false
		node.thaw()
	case simRestart:
		node.alive = true
	case simLoseQuorum:
		node.quorum = false
	case simReachQuorum:
		node.quorum = true
	case simDropBefore:
		node.dropBefore = true
	case simDropAfter:
		node.dropAfter = true
	case simGiveUp:
		node.giveUp = true
	}
}

// heal makes the storage work: every instance is up and knows the leader, but
// for the one that is left frozen.
func (s *simStorage) heal(leader, frozen int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, node := range s.nodes {
		node.thaw()

		node.alive, node.quorum, node.writable = true, true, false
		node.dropBefore, node.dropAfter, node.giveUp = false, false, false
	}

	if frozen != leader {
		s.nodes[frozen].frozen = make(chan struct{})
	}

	s.elect(s.nodes[leader])

	for _, node := range s.nodes {
		if node.frozen == nil {
			node.term = s.term
		}
	}

	s.logf("healed: leader %d, frozen %d", leader, frozen)
}

func (n *simNode) thaw() {
	if n.frozen != nil {
		close(n.frozen)

		n.frozen = nil
	}
}

// answer waits for the instance to get a request and work on it, and returns
// an error when it is down. The caller holds mu, which is released for the
// wait.
func (n *simNode) answer(ctx context.Context) error {
	for {
		frozen := n.frozen
		if !n.alive {
			return errSimRefused
		}

		if frozen == nil {
			return nil
		}

		n.storage.mu.Unlock()

		select {
		case <-ctx.Done():
			n.storage.mu.Lock()

			return ctx.Err()
		case <-frozen:
			n.storage.mu.Lock()
		}
	}
}

func (n *simNode) ask(ctx context.Context) (nodeState, error) {
	ctx, cancel := context.WithTimeout(ctx, simAsk)
	defer cancel()

	if !pause(ctx, simLatency) {
		return nodeState{}, ctx.Err()
	}

	n.storage.mu.Lock()
	defer n.storage.mu.Unlock()

	err := n.answer(ctx)
	if err != nil {
		return nodeState{}, err
	}

	n.toldTerm, n.toldAt = n.term, time.Now()

	state := nodeState{term: n.term}

	switch {
	case !n.writable:
		state.err = errReadOnly
	case !n.quorum:
		state.err = errNoQuorum
	}

	return state, nil
}

func (n *simNode) execute(ctx context.Context, _ []predicate.Predicate,
	thenOps, _ []operation.Operation,
) (tx.Response, error) {
	key := string(thenOps[0].Key())
	writes := hasWrites(thenOps)

	n.checkTerm(key)

	done := make(chan error, 1)

	// The instance goes on with the transaction if the client gives up.
	n.storage.servers.Go(func() { done <- n.serve(key, writes) }) //nolint:contextcheck

	var err error

	select {
	case <-ctx.Done():
		err = ctx.Err()
	case err = <-done:
	}

	n.storage.mu.Lock()
	defer n.storage.mu.Unlock()

	var serverErr tarantool.ServerError

	known := err == nil || (errors.As(err, &serverErr) &&
		serverErr.Msg != quorumTimeoutMessage && serverErr.Msg != rollbackMessage)

	n.storage.attempts[key] = append(n.storage.attempts[key], known)
	n.storage.logf("%s on %d: %v", key, n.idx, err)

	return tx.Response{Succeeded: err == nil}, err
}

// checkTerm checks that the driver sends no transaction to an instance after
// another one has told it of a later term.
func (n *simNode) checkTerm(key string) {
	n.storage.mu.Lock()
	defer n.storage.mu.Unlock()

	for _, other := range n.storage.nodes {
		if other.toldTerm > n.toldTerm && other.toldAt.Before(n.storage.driver.foundAt) {
			n.storage.failf("%s goes to %d of the term %d, while %d has told of the term %d",
				key, n.idx, n.toldTerm, other.idx, other.toldTerm)
		}
	}
}

// serve is a transaction as the instance runs it.
func (n *simNode) serve(key string, writes bool) error {
	closed := tarantool.ClientError{Code: tarantool.CodeConnectionClosed}

	time.Sleep(simLatency)

	n.storage.mu.Lock()
	defer n.storage.mu.Unlock()

	if n.answer(context.Background()) != nil {
		return closed
	}

	if n.dropBefore {
		n.dropBefore = false

		return closed
	}

	switch {
	case !n.quorum:
		return tarantool.ServerError{Msg: "bad storage status: disconnected"}
	case writes && !n.writable:
		return tarantool.ServerError{Msg: readOnlyMessage}
	case n.term < n.storage.term || !n.storage.majority(n):
		// Nobody confirms the transaction.
		n.storage.mu.Unlock()
		time.Sleep(simSynchro)
		n.storage.mu.Lock()

		return tarantool.ServerError{Msg: quorumTimeoutMessage}
	}

	if writes {
		n.storage.applied[key]++
	}

	if writes && n.giveUp {
		n.giveUp = false

		return tarantool.ServerError{Msg: rollbackMessage}
	}

	if n.dropAfter {
		n.dropAfter = false

		return closed
	}

	// The instance may die or freeze before the answer is out.
	n.storage.mu.Unlock()
	time.Sleep(simLatency)
	n.storage.mu.Lock()

	if n.answer(context.Background()) != nil {
		return closed
	}

	return nil
}

func (n *simNode) connect(context.Context) (tarantool.Connector, error) {
	return nil, errors.ErrUnsupported
}

func (n *simNode) close() {}

// write writes key and checks what the driver says of it.
func (s *simStorage) write(ctx context.Context, key string) error {
	started := time.Now()

	_, err := s.driver.Execute(ctx, nil,
		[]operation.Operation{operation.Put([]byte(key), nil)}, nil)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.logf("%s: %v", key, err)

	if spent := time.Since(started); spent > simTimeout {
		s.failf("%s has taken %s", key, spent)
	}

	switch applied := s.applied[key]; {
	case err == nil && applied != 1:
		s.failf("%s has succeeded and was applied %d times", key, applied)
	case err != nil && !errors.Is(err, ErrUnknownOutcome) && applied != 0:
		s.failf("%s has failed and was applied %d times", key, applied)
	}

	attempts := s.attempts[key]

	switch {
	case err == nil || errors.Is(err, ErrNoLeader):
	case !errors.Is(err, ErrUnknownOutcome) && time.Since(started) < simTimeout:
		s.failf("%s was given up before the time is over", key)
	case errors.Is(err, ErrUnknownOutcome) && attempts[len(attempts)-1]:
		s.failf("%s has an unknown outcome, though the instance has told it", key)
	}

	return err
}

func runScript(t *testing.T, data []byte) {
	t.Helper()

	var header [2]byte

	data = data[copy(header[:], data):]

	size := 1 + int(header[0]%5)
	frozen := int(header[0]/5) % size
	leader := int(header[1]) % size
	think := simDelays[int(header[1]/8)%len(simDelays)]

	synctest.Test(t, func(t *testing.T) {
		storage := &simStorage{
			applied: map[string]int{}, attempts: map[string][]bool{}, started: time.Now(),
		}

		members := make([]member, 0, size)

		for idx := range size {
			node := &simNode{storage: storage, idx: idx, alive: true, quorum: true}

			storage.nodes = append(storage.nodes, node)
			members = append(members, member{name: strconv.Itoa(idx), node: node})
		}

		storage.driver = newLeaderDriver(members, simTimeout)

		storage.mu.Lock()
		storage.elect(storage.nodes[0])
		storage.mu.Unlock()

		var script sync.WaitGroup

		stop := make(chan struct{})

		script.Go(func() {
			defer close(stop)

			for step := range slices.Chunk(data[:min(len(data)/2, simMaxSteps)*2], 2) {
				arg := int(step[1])

				storage.apply(int(step[0])%simOps, storage.nodes[arg%size])
				time.Sleep(simDelays[arg/size%len(simDelays)])
			}
		})

		// A command: it checks that there is a leader, waits for the user,
		// reads and writes.
		for number := 0; ; number++ {
			_ = storage.driver.check(t.Context())

			time.Sleep(think)

			_, _ = storage.driver.Execute(t.Context(), nil,
				[]operation.Operation{operation.Get([]byte("read"))}, nil)
			_ = storage.write(t.Context(), fmt.Sprintf("write-%d", number))

			time.Sleep(simBetween * time.Duration(number+1))

			select {
			case <-stop:
			default:
				continue
			}

			break
		}

		script.Wait()
		storage.heal(leader, frozen)

		// A leader that hangs right after it was found does leave the outcome
		// of a write unknown, so it is to be looked for again.
		time.Sleep(leaderFresh)

		started := time.Now()
		err := storage.write(t.Context(), "healed")
		spent := time.Since(started)

		storage.mu.Lock()

		// With one instance of two frozen there is no majority.
		if size != 2 || frozen == leader {
			if err != nil {
				storage.failf("the write to a healed storage has failed: %v", err)
			}

			if spent > simHealed {
				storage.failf("the write to a healed storage has taken %s", spent)
			}
		}

		for _, node := range storage.nodes {
			node.thaw()
		}

		storage.mu.Unlock()
		storage.servers.Wait()
		storage.driver.close()

		for _, key := range slices.Sorted(maps.Keys(storage.attempts)) {
			attempts := storage.attempts[key]
			if key != "read" && slices.Contains(attempts[:len(attempts)-1], false) {
				storage.failf("%s was repeated after an unknown outcome", key)
			}

			if storage.applied[key] > 1 {
				storage.failf("%s was applied %d times", key, storage.applied[key])
			}
		}

		if len(storage.failures) > 0 {
			t.Errorf("script %#v, %d instances:\n%s\n\nevents:\n%s", slices.Concat(header[:], data),
				size, strings.Join(storage.failures, "\n"), strings.Join(storage.events, "\n"))
		}
	})
}

// simScript encodes a script of three instances that writes at once and is
// healed with the leader 0 and the instance 2 frozen.
func simScript(steps ...[3]int) []byte {
	const size = 3

	data := make([]byte, 0, 2+2*len(steps))

	data = append(data, size-1+2*5, 0)

	for _, step := range steps {
		//nolint:gosec // The numbers are small.
		data = append(data, byte(step[0]), byte(step[1]+size*step[2]))
	}

	return data
}

// simSeeds are the scenarios to start from; a step is an operation, an
// instance and an index of simDelays.
func simSeeds() map[string][]byte {
	return map[string][]byte{
		"quiet":          simScript(),
		"replica frozen": simScript([3]int{simFreeze, 1, 5}),
		"leader frozen": simScript([3]int{simFreeze, 0, 3}, [3]int{simElect, 1, 5},
			[3]int{simThaw, 0, 4}, [3]int{simLearn, 0, 3}),
		"leader killed": simScript([3]int{simKill, 0, 4}, [3]int{simElect, 2, 4},
			[3]int{simRestart, 0, 3}),
		"leader replaced unaware": simScript([3]int{simElect, 1, 5}, [3]int{simLearn, 0, 3}),
		"connection lost before":  simScript([3]int{simDropBefore, 0, 4}),
		"connection lost after":   simScript([3]int{simDropAfter, 0, 4}),
		"given up":                simScript([3]int{simGiveUp, 0, 4}),
		"quorum lost": simScript([3]int{simFreeze, 1, 0}, [3]int{simFreeze, 2, 4},
			[3]int{simLoseQuorum, 0, 5}, [3]int{simThaw, 1, 0}, [3]int{simReachQuorum, 0, 4}),
		"no leader for long": simScript([3]int{simStepDown, 0, 5}, [3]int{simWait, 0, 5},
			[3]int{simWait, 0, 5}, [3]int{simElect, 2, 3}),
	}
}

// FuzzLeaderDriver runs the driver through scripts and checks that a write
// that has succeeded was applied once, one that has failed was not applied,
// one with an unknown outcome is not repeated, no write goes to a leader of an
// old term when a later one is known, and that a write to a working storage
// succeeds without a wait for an instance that hangs.
func FuzzLeaderDriver(f *testing.F) {
	seeds := simSeeds()
	for _, name := range slices.Sorted(maps.Keys(seeds)) {
		f.Add(seeds[name])
	}

	f.Fuzz(runScript)
}

// TestLeaderDriver_seeds replays each seed of FuzzLeaderDriver by name.
func TestLeaderDriver_seeds(t *testing.T) {
	seeds := simSeeds()
	for _, name := range slices.Sorted(maps.Keys(seeds)) {
		t.Run(name, func(t *testing.T) { runScript(t, seeds[name]) })
	}
}

// TestLeaderDriver_randomScripts runs scripts of FuzzLeaderDriver that are
// random and the same in every run, for the runs of the tests without fuzzing.
func TestLeaderDriver_randomScripts(t *testing.T) {
	const scripts = 300

	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // The scripts need no strong random.

	for number := 0; number < scripts && !t.Failed(); number++ {
		script := make([]byte, 2+2*random.IntN(simMaxSteps))
		for idx := range script {
			script[idx] = byte(random.IntN(256)) //nolint:gosec // It is a byte.
		}

		runScript(t, script)
	}
}
