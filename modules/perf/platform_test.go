//nolint:testpackage // white-box tests access internal functions.
package perf

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIntFromMsgpack(t *testing.T) {
	// Every width msgpack/v5 can emit into `any`. uint16 is how a small pid
	// arrives — a switch over int64/uint64 would miss it.
	cases := []struct {
		name string
		in   any
		want int64
	}{
		{"int8", int8(-1), -1},
		{"int16", int16(-300), -300},
		{"int32", int32(-70000), -70000},
		{"int64", int64(-1 << 40), -1 << 40},
		{"uint8", uint8(200), 200},
		{"uint16", uint16(12345), 12345},
		{"uint32", uint32(3_000_000_000), 3_000_000_000},
		{"uint64", uint64(1 << 50), 1 << 50},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := intFromMsgpack(tc.in)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("non-integer", func(t *testing.T) {
		_, err := intFromMsgpack("42")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unexpected integer type")
	})
}

func TestAsStringKeyMap(t *testing.T) {
	t.Run("map[string]any passes through", func(t *testing.T) {
		in := map[string]any{"a": 1, "b": "x"}
		got, err := asStringKeyMap(in)
		require.NoError(t, err)
		assert.Equal(t, in, got)
	})

	t.Run("map[any]any with string keys converted", func(t *testing.T) {
		in := map[any]any{"a": 1, "b": "x"}
		got, err := asStringKeyMap(in)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"a": 1, "b": "x"}, got)
	})

	t.Run("non-string key rejected", func(t *testing.T) {
		in := map[any]any{1: "x"}
		_, err := asStringKeyMap(in)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "non-string key")
	})

	t.Run("not a map", func(t *testing.T) {
		_, err := asStringKeyMap([]any{1, 2})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unexpected map type")
	})
}

func TestValidatePlatform(t *testing.T) {
	t.Run("cpu supported", func(t *testing.T) {
		require.NoError(t, validatePlatform(&capabilities{Sysprof: true}, "cpu"))
	})
	t.Run("cpu unsupported", func(t *testing.T) {
		err := validatePlatform(&capabilities{Sysprof: false}, "cpu")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cpu profiling is not available")
	})

	t.Run("memory supported", func(t *testing.T) {
		require.NoError(t, validatePlatform(&capabilities{Memprof: true}, "memory"))
	})
	t.Run("memory unsupported", func(t *testing.T) {
		err := validatePlatform(&capabilities{Memprof: false}, "memory")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "memory profiling is not available")
		assert.NotContains(t, err.Error(), "Linux", "memory message should not mention Linux only")
	})

	t.Run("independent flags", func(t *testing.T) {
		// cpu=off, memory=on: cpu must fail, memory must pass.
		caps := &capabilities{Sysprof: false, Memprof: true}
		require.Error(t, validatePlatform(caps, "cpu"))
		assert.NoError(t, validatePlatform(caps, "memory"))
	})

	t.Run("unknown profile type", func(t *testing.T) {
		err := validatePlatform(&capabilities{}, "gc")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown profile type")
	})
}
