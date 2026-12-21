//nolint:testpackage // white-box tests access internal functions.
package perf

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatLimit(t *testing.T) {
	cases := []struct {
		ms   int64
		want string
	}{
		{0, "-"},
		{-1, "-"},
		{3600_000, "1h"},
		{600_000, "10m"},
		{30_000, "30s"},
		{60_000, "1m"},
		{90_000, "1m30s"},
		{120_000, "2m"},
	}
	for _, tc := range cases {
		t.Run(tc.want, func(t *testing.T) {
			assert.Equal(t, tc.want, formatLimit(tc.ms))
		})
	}
}

func TestFormatSize(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0 B"},
		{-1, "0 B"},
		{100, "100 B"},
		{1023, "1023 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{1024 * 1024, "1.0 MiB"},
		{1024*1024 + 512*1024, "1.5 MiB"},
		{1024 * 1024 * 1024, "1.0 GiB"},
	}
	for _, tc := range cases {
		t.Run(tc.want, func(t *testing.T) {
			assert.Equal(t, tc.want, formatSize(tc.n))
		})
	}
}

func TestTruncateError(t *testing.T) {
	t.Run("short untouched", func(t *testing.T) {
		assert.Equal(t, "abc", truncateError("abc", 10))
	})
	t.Run("exact length untouched", func(t *testing.T) {
		assert.Equal(t, "abcde", truncateError("abcde", 5))
	})
	t.Run("over length truncated with ellipsis", func(t *testing.T) {
		got := truncateError("abcdefghij", 5)
		assert.Equal(t, "abcd…", got)
	})
	t.Run("multibyte runes not split", func(t *testing.T) {
		// 6 Cyrillic runes, truncate to 4 → 3 + ellipsis.
		got := truncateError("ошибка", 4)
		assert.Equal(t, "оши…", got)
	})
}

func TestStatusHuman(t *testing.T) {
	t.Run("header contains every column", func(t *testing.T) {
		var buf bytes.Buffer

		result := statusResult{Sessions: []sessionInfo{
			{Type: "cpu", State: "idle"},
		}}
		require.NoError(t, result.Human(&buf))

		firstLine, _, _ := strings.Cut(buf.String(), "\n")
		for _, col := range []string{
			"TYPE", "STATE", "SINCE", "LIMIT", "SIZE",
			"SAMPLES", "STARTED BY", "STOPPED BY", "ERROR",
		} {
			assert.Contains(t, firstLine, col, "header missing %q", col)
		}
	})

	t.Run("idle row shows dashes only", func(t *testing.T) {
		var buf bytes.Buffer

		result := statusResult{Sessions: []sessionInfo{
			{Type: "cpu", State: "idle"},
		}}
		require.NoError(t, result.Human(&buf))

		lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
		require.Len(t, lines, 2)

		idle := lines[1]
		assert.Contains(t, idle, "cpu")
		assert.Contains(t, idle, "idle")
		// No numeric values from the session.
		assert.NotContains(t, idle, "3600000")
	})

	t.Run("recording cpu shows live samples and limits", func(t *testing.T) {
		var buf bytes.Buffer

		result := statusResult{Sessions: []sessionInfo{
			{
				Type:           "cpu",
				State:          "recording",
				ElapsedSeconds: 47,
				MaxDuration:    3600_000,
				Size:           8 * 1024 * 1024,
				Samples:        2843,
				StartedBy:      "bigbes@deploy-1",
			},
		}}
		require.NoError(t, result.Human(&buf))

		out := buf.String()
		assert.Contains(t, out, "2843", "live samples must appear")
		assert.Contains(t, out, "bigbes@deploy-1")
		assert.Contains(t, out, "47s")
		assert.Contains(t, out, "1h")
		assert.Contains(t, out, "8.0 MiB")
	})

	t.Run("recording memory has no samples column value", func(t *testing.T) {
		var buf bytes.Buffer

		result := statusResult{Sessions: []sessionInfo{
			{
				Type:           "memory",
				State:          "recording",
				ElapsedSeconds: 10,
				MaxDuration:    30_000,
				Size:           1024,
				StartedBy:      "u@h",
				Samples:        999, // ignored for memory by the renderer.
			},
		}}
		require.NoError(t, result.Human(&buf))
		assert.NotContains(t, buf.String(), "999",
			"memory profiles must not display samples")
	})

	t.Run("stopped with limit reason", func(t *testing.T) {
		var buf bytes.Buffer

		result := statusResult{Sessions: []sessionInfo{
			{
				Type:           "memory",
				State:          "stopped",
				ElapsedSeconds: 134,
				MaxDuration:    30_000,
				Size:           3579 * 1024,
				StartedBy:      "bigbes@deploy-1",
				StoppedBy:      "limit",
			},
		}}
		require.NoError(t, result.Human(&buf))

		out := buf.String()
		assert.Contains(t, out, "limit")
		assert.Contains(t, out, "2m14s")
		assert.Contains(t, out, "30s")
	})

	t.Run("stopped with engine error surfaces the message", func(t *testing.T) {
		var buf bytes.Buffer

		result := statusResult{Sessions: []sessionInfo{
			{
				Type:           "cpu",
				State:          "stopped",
				ElapsedSeconds: 5,
				MaxDuration:    3600_000,
				StartedBy:      "u@h",
				StoppedBy:      "error",
				Error:          "profiler is not running",
			},
		}}
		require.NoError(t, result.Human(&buf))

		out := buf.String()
		assert.Contains(t, out, "error")
		assert.Contains(t, out, "profiler is not running")
	})

	t.Run("long error is truncated in human table", func(t *testing.T) {
		long := strings.Repeat("x", 100) + "SENTINEL"

		var buf bytes.Buffer

		result := statusResult{Sessions: []sessionInfo{
			{
				Type:      "cpu",
				State:     "stopped",
				StartedBy: "u@h",
				StoppedBy: "error",
				Error:     long,
			},
		}}
		require.NoError(t, result.Human(&buf))

		out := buf.String()
		assert.Contains(t, out, "…", "truncation marker expected")
		assert.NotContains(t, out, "SENTINEL",
			"tail of long error must be truncated")
	})

	t.Run("two sessions: cpu recording, memory idle", func(t *testing.T) {
		var buf bytes.Buffer

		result := statusResult{Sessions: []sessionInfo{
			{
				Type: "cpu", State: "recording",
				ElapsedSeconds: 47, MaxDuration: 3600_000,
				Size: 8 << 20, Samples: 2843,
				StartedBy: "bigbes@deploy-1",
			},
			{Type: "memory", State: "idle"},
		}}
		require.NoError(t, result.Human(&buf))

		lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
		require.Len(t, lines, 3, "header + cpu row + memory idle row")

		assert.Contains(t, lines[1], "cpu")
		assert.Contains(t, lines[1], "recording")
		assert.Contains(t, lines[1], "2843")
		assert.Contains(t, lines[2], "memory")
		assert.Contains(t, lines[2], "idle")
	})

	t.Run("two sessions: cpu stopped with error, memory recording", func(t *testing.T) {
		var buf bytes.Buffer

		result := statusResult{Sessions: []sessionInfo{
			{
				Type: "cpu", State: "stopped",
				ElapsedSeconds: 5, MaxDuration: 3600_000,
				StoppedBy: "error", Error: "profiler is not running",
				StartedBy: "u@h",
			},
			{
				Type: "memory", State: "recording",
				ElapsedSeconds: 10, MaxDuration: 30_000,
				StartedBy: "u@h",
			},
		}}
		require.NoError(t, result.Human(&buf))

		out := buf.String()
		assert.Contains(t, out, "profiler is not running")
		assert.Contains(t, out, "recording")
		assert.Contains(t, out, "error")
	})
}
