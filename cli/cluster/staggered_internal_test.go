package cluster

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestStaggered pins when the attempts start and which of them gives the
// result.
func TestStaggered(t *testing.T) {
	const (
		delay = 300 * time.Millisecond
		hangs = time.Hour
	)

	errDown := errors.New("down")
	errEmpty := errors.New("empty")

	type attempt struct {
		takes time.Duration
		err   error
	}

	cases := map[string]struct {
		attempts []attempt
		// want is the attempt that gives the result, -1 when none does.
		want    int
		errs    []error
		started int
		takes   time.Duration
	}{
		"the first answers": {
			attempts: []attempt{{takes: time.Millisecond}, {}, {}},
			want:     0, started: 1, takes: time.Millisecond,
		},
		"the first hangs": {
			attempts: []attempt{{takes: hangs}, {takes: time.Millisecond}, {}},
			want:     1, started: 2, takes: delay + time.Millisecond,
		},
		"two hang": {
			attempts: []attempt{{takes: hangs}, {takes: hangs}, {takes: time.Millisecond}},
			want:     2, started: 3, takes: 2*delay + time.Millisecond,
		},
		"the first is down": {
			attempts: []attempt{{err: errDown}, {takes: time.Millisecond}, {}},
			want:     1, started: 2, takes: time.Millisecond,
		},
		"the first hangs and the second is down": {
			attempts: []attempt{{takes: hangs}, {err: errDown}, {takes: time.Millisecond}},
			want:     2, started: 3, takes: delay + time.Millisecond,
		},
		"the first is slow and still the first to answer": {
			attempts: []attempt{{takes: 2 * delay / 3 * 2}, {takes: hangs}, {takes: hangs}},
			want:     0, started: 2, takes: 2 * delay / 3 * 2,
		},
		"all are down": {
			attempts: []attempt{{takes: time.Second, err: errDown}, {err: errEmpty}},
			want:     -1, errs: []error{errDown, errEmpty}, started: 2, takes: time.Second,
		},
		"the first hangs and the second is final": {
			attempts: []attempt{{takes: hangs}, {err: context.Canceled}, {}},
			want:     -1, errs: []error{context.Canceled}, started: 2, takes: delay,
		},
		"no attempts": {want: -1, errs: []error{}},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			// A goroutine that is left running fails the test.
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				starts := make(chan int, len(testCase.attempts))

				got, errs := staggered(t.Context(), len(testCase.attempts), delay,
					func(ctx context.Context, idx int) (int, error) {
						starts <- idx

						select {
						case <-ctx.Done():
							return -1, ctx.Err()
						case <-time.After(testCase.attempts[idx].takes):
							return idx + 1, testCase.attempts[idx].err
						}
					},
					func(err error) bool { return errors.Is(err, context.Canceled) })

				assert.Equal(t, testCase.want+1, got)
				assert.Equal(t, testCase.errs, errs)
				assert.Len(t, starts, testCase.started)
				assert.Equal(t, testCase.takes, time.Since(began))
			})
		})
	}
}
