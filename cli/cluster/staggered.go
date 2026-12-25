package cluster

import (
	"context"
	"slices"
	"sync"
	"time"
)

// staggered runs the attempts 0 to count-1 and returns the result of the first
// one that succeeds. An attempt starts when another one fails, or when delay
// has passed since the last one started: the first one is enough when all is
// well, and one that hangs holds the others up for a moment only. The attempts
// that are not needed any more are cancelled and waited for, so an attempt
// must return when its context ends.
//
// An error for which final returns true ends the search too. When there is no
// result, the errors of the attempts that have failed are returned, in the
// order of the attempts.
func staggered[T any](ctx context.Context, count int, delay time.Duration,
	attempt func(ctx context.Context, idx int) (T, error), final func(err error) bool,
) (T, []error) {
	type result struct {
		idx   int
		value T
		err   error
	}

	var workers sync.WaitGroup

	defer workers.Wait()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	results := make(chan result, count)
	errs := make([]error, count)
	started := 0

	for failed := 0; failed < count; {
		// The channel is nil, and never ready, when nothing is left to start.
		var next <-chan time.Time

		if started < count {
			idx := started
			started++

			workers.Go(func() {
				value, err := attempt(ctx, idx)
				results <- result{idx: idx, value: value, err: err}
			})
		}

		if started < count {
			next = time.After(delay)
		}

		select {
		case <-next:
		case got := <-results:
			if got.err == nil {
				return got.value, nil
			}

			failed++

			errs[got.idx] = got.err

			if final(got.err) {
				failed = count
			}
		}
	}

	var zero T

	return zero, slices.DeleteFunc(errs, func(err error) bool { return err == nil })
}
