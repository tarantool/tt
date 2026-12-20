//nolint:testpackage // white-box tests access internal functions.
package perf

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tarantool/tt/sdk"
)

// TestStartCmdValidation exercises validation paths that run before connect;
// nil Services is fine because connect is never reached.
func TestStartCmdValidation(t *testing.T) {
	var services sdk.Services // nil; validation returns before connect.

	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "invalid type",
			args:    []string{"myapp:inst", "--type", "gc"},
			wantErr: "--type must be cpu or memory",
		},
		{
			name:    "interval with memory",
			args:    []string{"myapp:inst", "--type", "memory", "--interval", "5ms"},
			wantErr: "not applicable to --type memory",
		},
		{
			name:    "call-graph-type with memory",
			args:    []string{"myapp:inst", "--type", "memory", "--call-graph-type", "leaf"},
			wantErr: "not applicable to --type memory",
		},
		{
			name:    "max-size below floor",
			args:    []string{"myapp:inst", "--max-size", "8MB"},
			wantErr: "at least 16MB",
		},
		{
			name:    "max-size negative",
			args:    []string{"myapp:inst", "--max-size=-128MB"},
			wantErr: "non-negative",
		},
		{
			name:    "interval below 1ms",
			args:    []string{"myapp:inst", "--interval", "500us"},
			wantErr: "multiple of 1ms",
		},
		{
			name:    "interval not a multiple of 1ms",
			args:    []string{"myapp:inst", "--interval", "1500us"},
			wantErr: "multiple of 1ms",
		},
		{
			name:    "unknown call-graph-type",
			args:    []string{"myapp:inst", "--call-graph-type", "none"},
			wantErr: "unknown call-graph-type",
		},
		{
			name:    "negative max-duration",
			args:    []string{"myapp:inst", "--max-duration=-1s"},
			wantErr: "must not be negative",
		},
		{
			name:    "sub-second max-duration",
			args:    []string{"myapp:inst", "--max-duration", "500ms"},
			wantErr: "must be at least 1s",
		},
	}

	//nolint:varnamelen // tc is conventional for table-driven tests.
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := newStartCmd(services)
			cmd.SetArgs(tc.args)

			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			err := cmd.Execute()
			require.Error(t, err, "args=%v must fail validation", tc.args)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestStopCmdValidation(t *testing.T) {
	var services sdk.Services // nil; validation returns before connect.

	t.Run("invalid type", func(t *testing.T) {
		cmd := newStopCmd(services)
		cmd.SetArgs([]string{"myapp:inst", "--type", "gc"})

		cmd.SilenceUsage = true
		cmd.SilenceErrors = true

		err := cmd.Execute()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--type must be cpu or memory")
	})

	t.Run("output is a directory", func(t *testing.T) {
		dir := t.TempDir()

		cmd := newStopCmd(services)
		cmd.SetArgs([]string{"myapp:inst", "--output", dir})

		cmd.SilenceUsage = true
		cmd.SilenceErrors = true

		err := cmd.Execute()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "is a directory")
	})
}
