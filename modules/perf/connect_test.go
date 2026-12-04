package perf_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tarantool/tt/modules/perf"
	"github.com/tarantool/tt/sdk"
	"github.com/tarantool/tt/sdk/sdktest"
)

// TestConnectInvalidTarget checks that a target which is neither a URI
// nor APP:INSTANCE is refused with a usage error, before any connection
// is attempted.
func TestConnectInvalidTarget(t *testing.T) {
	got := sdktest.Run(t, perf.New, "perf", "connect", "invalid-target")
	require.Error(t, got.Err)

	var usageErr *sdk.UsageError

	require.ErrorAs(t, got.Err, &usageErr)
}

// TestConnectMissingInstance checks that an APP:INSTANCE target whose
// application has no cluster configuration is reported as not found,
// without trying to connect to anything.
func TestConnectMissingInstance(t *testing.T) {
	got := sdktest.Run(t, perf.New, "perf", "connect", "app:instance")
	require.Error(t, got.Err)
	require.ErrorContains(t, got.Err, "cluster configuration of application \"app\": not found")
}

// TestConnectUnreachable checks that a well-formed URI pointing to an
// address where nothing listens fails as a system error (exit code 2),
// not as a usage error.
func TestConnectUnreachable(t *testing.T) {
	got := sdktest.Run(t, perf.New, "perf", "connect", "127.0.0.1:1")
	require.Error(t, got.Err)

	var exitErr *sdk.ExitError

	require.ErrorAs(t, got.Err, &exitErr)
	require.Equal(t, sdk.ExitSystem, exitErr.Code)
}

// TestConnectCredentialsConflict checks that credentials embedded in a
// URI cannot be combined with the -u/--username and -p/--password flags;
// such a combination is refused as a usage error.
func TestConnectCredentialsConflict(t *testing.T) {
	got := sdktest.Run(t, perf.New, "perf", "connect", "user:pass@127.0.0.1:3301", "-u", "admin")
	require.Error(t, got.Err)

	var usageErr *sdk.UsageError

	require.ErrorAs(t, got.Err, &usageErr)
}
