//nolint:testpackage // white-box tests access internal functions.
package perf

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWatchdogPlaceholderInvariant guards strings.Replace(..., 1):
// startLuaScript must contain exactly one placeholder, or the watchdog
// silently stops being embedded.
func TestWatchdogPlaceholderInvariant(t *testing.T) {
	n := strings.Count(startLuaScript, watchdogPlaceholder)
	require.Equal(t, 1, n,
		"startLuaScript must contain exactly one %q — "+
			"strings.Replace(..., 1) relies on it",
		watchdogPlaceholder)

	substituted := strings.Replace(startLuaScript,
		watchdogPlaceholder, watchdogLuaScript, 1)
	assert.NotContains(t, substituted, watchdogPlaceholder,
		"placeholder left in script after substitution")
}

// TestLuaFieldContract guards the Go ↔ Lua interface: Go reads response
// fields by string key, so a rename on either side silently yields a zero
// value. Contract test, not a content test.
func TestLuaFieldContract(t *testing.T) {
	// luaFieldAssigned matches `key = value` preceded by `,` or `{`;
	// comments mentioning the key do not match.
	luaFieldAssigned := func(script, key string) bool {
		re := regexp.MustCompile(`[,{]\s*` + regexp.QuoteMeta(key) + `\s*=`)
		return re.MatchString(script)
	}

	t.Run("stopLuaScript produces every field stopFetch reads", func(t *testing.T) {
		// Fields stopResult reads from the stop response table.
		fields := []string{
			"path",
			"stopped_by",
			"error",
			"elapsed_seconds",
			"max_size",
		}
		for _, f := range fields {
			assert.True(t, luaFieldAssigned(stopLuaScript, f),
				"stopFetch reads %q from the stop response "+
					"but stopLuaScript does not assign it in a table", f)
		}
	})

	t.Run("statusLuaScript produces every field sessionInfo decodes", func(t *testing.T) {
		// Every sessionInfo field must be produced by statusLuaScript,
		// in both the active/stopped and the idle branch.
		fields := []string{
			"type", "state",
			"started_at", "stopped_at", "elapsed_seconds",
			"max_duration", "max_size", "size", "samples",
			"path", "started_by", "stopped_by", "error",
			"mode", "interval",
		}
		for _, f := range fields {
			assert.True(t, luaFieldAssigned(statusLuaScript, f),
				"sessionInfo expects %q from the status response "+
					"but statusLuaScript does not assign it in a table", f)
		}
	})

	t.Run("startLuaScript consumes every arg startSession sends", func(t *testing.T) {
		// startSession sends args by key; a rename on one side drops the arg
		// silently (args.foo == nil).
		fields := []string{
			"prof_type",
			"mode",
			"interval",
			"max_duration",
			"max_size",
			"client",
		}
		for _, f := range fields {
			pattern := `args\.` + f
			assert.Regexp(t, pattern, startLuaScript,
				"startSession sends %q in args "+
					"but startLuaScript does not read args.%s", f, f)
		}
	})

	t.Run("watchdog sees the locals declared in startLuaScript", func(t *testing.T) {
		// The watchdog is textually embedded and captures startLuaScript's locals.
		// A renamed local would be nil or global at runtime.
		locals := []string{
			"misc", "fiber", "fio", "clock",
			"prof_type", "max_duration", "max_size", "session",
		}
		for _, name := range locals {
			// "local <name>" followed by whitespace — distinguishes
			// `local prof_type = ...` from a mention of `prof_type`
			// in a comment.
			pattern := `(?m)^\s*local\s+` + name + `\s`
			assert.Regexp(t, pattern, startLuaScript,
				"startLuaScript must declare `local %s` "+
					"for the embedded watchdog to capture it", name)
		}
	})
}
