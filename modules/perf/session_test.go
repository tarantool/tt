//nolint:testpackage // white-box tests access internal functions.
package perf

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMapCallGraphType(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "full", want: "C"},
		{in: "leaf", want: "L"},
		{in: "none", wantErr: true},
		{in: "", wantErr: true},
		{in: "FULL", wantErr: true},
	}

	//nolint:varnamelen // tc is conventional for table-driven tests.
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got, err := mapCallGraphType(tc.in)
			if tc.wantErr {
				require.Error(t, err)
				assert.Empty(t, got)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestParseEvalResponse(t *testing.T) {
	cases := []struct {
		name       string
		resp       []any
		wantFirst  any
		wantErrStr string
	}{
		{
			name:      "single value",
			resp:      []any{"ok"},
			wantFirst: "ok",
		},
		{
			name:       "nil with message",
			resp:       []any{nil, "failed"},
			wantFirst:  nil,
			wantErrStr: "failed",
		},
		{
			name:       "first value wins over error",
			resp:       []any{"ok", "ignored"},
			wantFirst:  "ok",
			wantErrStr: "",
		},
		{
			name:      "nil,nil means no error",
			resp:      []any{nil, nil},
			wantFirst: nil,
		},
		{
			name:      "empty response",
			resp:      []any{},
			wantFirst: nil,
		},
		{
			// false is not nil: callers rely on `first == nil` to distinguish failure.
			name:      "false is a value",
			resp:      []any{false},
			wantFirst: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			first, errStr := parseEvalResponse(tc.resp)
			assert.Equal(t, tc.wantFirst, first)
			assert.Equal(t, tc.wantErrStr, errStr)
		})
	}
}

func TestMapStartError(t *testing.T) {
	t.Run("profiler disabled cpu", func(t *testing.T) {
		got := mapStartError("cpu", "profiler misuse: profiler is disabled")
		assert.Contains(t, got, "cpu profiling is not available")
		assert.Contains(t, got, "Linux x86_64")
	})

	t.Run("profiler disabled memory", func(t *testing.T) {
		got := mapStartError("memory", "profiler misuse: profiler is disabled")
		assert.Contains(t, got, "memory profiling is not available")
		assert.NotContains(t, got, "Linux x86_64",
			"memory message should not mention Linux x86_64 only")
	})

	t.Run("other error passes through unchanged", func(t *testing.T) {
		in := "profiler is running already"
		assert.Equal(t, in, mapStartError("cpu", in))
		assert.Equal(t, in, mapStartError("memory", in))
	})

	t.Run("case sensitivity is a documented limitation", func(t *testing.T) {
		// Engine messages are lowercase; a case change should break this test
		// and remind to update mapStartError.
		got := mapStartError("cpu", "Profiler is disabled")
		assert.Equal(t, "Profiler is disabled", got,
			"current implementation matches the exact lowercase phrase only")
	})
}
