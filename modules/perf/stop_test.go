//nolint:testpackage // white-box tests access internal functions.
package perf

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSafeTargetName(t *testing.T) {
	t.Run("scheme stripped", func(t *testing.T) {
		assert.Equal(t, "host-3301", safeTargetName("tcp://host:3301"))
	})
	t.Run("query stripped", func(t *testing.T) {
		assert.Equal(t, "host-3301", safeTargetName("tcp://host:3301?transport=ssl&ssl_ca_file=a"))
	})
	t.Run("app:instance", func(t *testing.T) {
		assert.Equal(t, "myapp-inst", safeTargetName("myapp:inst"))
	})
	t.Run("unix socket path", func(t *testing.T) {
		got := safeTargetName("unix:///tmp/tarantool.sock")
		assert.NotContains(t, got, "/", "path separators must be replaced")
		assert.NotContains(t, got, ":", "colons must be replaced")
	})
	t.Run("no scheme left", func(t *testing.T) {
		got := safeTargetName("tcp://host:3301")
		assert.NotContains(t, got, "://")
		assert.NotContains(t, got, "?")
		assert.NotContains(t, got, "@")
	})
	t.Run("credentials do not leak", func(t *testing.T) {
		// log.RedactTarget replaces the password; the sanitized name must not
		// contain it.
		got := safeTargetName("tcp://user:supersecret@host:3301")
		assert.NotContains(t, got, "supersecret",
			"password leaked into filename")
	})
}

func TestDefaultProfilePath(t *testing.T) {
	t.Run("APP:INSTANCE", func(t *testing.T) {
		t.Chdir(t.TempDir())

		got, err := defaultProfilePath("myapp:storage-1a", "cpu", "", 1700000000)
		require.NoError(t, err)
		// UTC, minute precision: 1700000000 = 2023-11-14T22:13:20Z.
		assert.Equal(t, "./perf/storage-1a-cpu-20231114T2213.prof", got)
	})
	t.Run("URI with box.info.name", func(t *testing.T) {
		t.Chdir(t.TempDir())

		got, err := defaultProfilePath("tcp://127.0.0.1:3301", "memory",
			"myinst", 1700000000)
		require.NoError(t, err)
		assert.Equal(t, "./perf/myinst-memory-20231114T2213.prof", got)
	})
	t.Run("URI without name falls back to sanitized target", func(t *testing.T) {
		t.Chdir(t.TempDir())

		got, err := defaultProfilePath(
			"tcp://storage.prod:3301?transport=ssl", "cpu", "", 1700000000)
		require.NoError(t, err)
		assert.Equal(t, "./perf/storage.prod-3301-cpu-20231114T2213.prof", got)
	})
	t.Run("URI with credentials does not leak password", func(t *testing.T) {
		t.Chdir(t.TempDir())

		got, err := defaultProfilePath(
			"tcp://user:supersecret@host:3301", "cpu", "", 1700000000)
		require.NoError(t, err)
		assert.NotContains(t, got, "supersecret",
			"password leaked into default filename")
		assert.NotContains(t, got, "user",
			"username should be stripped along with password")
	})
	t.Run("collision appends numeric suffix", func(t *testing.T) {
		t.Chdir(t.TempDir())
		require.NoError(t, os.MkdirAll("./perf", 0o755))
		require.NoError(t, os.WriteFile(
			"./perf/storage-1a-cpu-20231114T2213.prof", nil, 0o600))

		got, err := defaultProfilePath("myapp:storage-1a", "cpu", "",
			1700000000)
		require.NoError(t, err)
		assert.Equal(t,
			"./perf/storage-1a-cpu-20231114T2213-1.prof", got)

		require.NoError(t, os.WriteFile(
			"./perf/storage-1a-cpu-20231114T2213-1.prof", nil, 0o600))

		got, err = defaultProfilePath("myapp:storage-1a", "cpu", "",
			1700000000)
		require.NoError(t, err)
		assert.Equal(t,
			"./perf/storage-1a-cpu-20231114T2213-2.prof", got)
	})
}

func TestLocalProfileWriter(t *testing.T) {
	t.Run("success creates target and calls commit", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "out.prof")
		want := []byte("profile bytes")
		committed := false

		err := localProfileWriter(target,
			func(w io.Writer) error {
				_, err := w.Write(want)
				return err
			},
			func() { committed = true },
		)
		require.NoError(t, err)
		assert.True(t, committed, "commit must run after rename")

		got, err := os.ReadFile(target)
		require.NoError(t, err)
		assert.Equal(t, want, got)

		// No .tt-perf-* temp files left behind.
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, "out.prof", entries[0].Name())
	})

	t.Run("fetch error: target untouched, commit not called, temp cleaned", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "out.prof")
		fetchErr := errors.New("boom")
		committed := false

		err := localProfileWriter(target,
			func(w io.Writer) error {
				_, _ = w.Write([]byte("partial"))
				return fetchErr
			},
			func() { committed = true },
		)
		require.ErrorIs(t, err, fetchErr)
		assert.False(t, committed, "commit must not run on fetch failure")

		_, statErr := os.Stat(target)
		assert.True(t, os.IsNotExist(statErr),
			"target must not exist after fetch failure")

		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		assert.Empty(t, entries, "temp files must be removed on failure")
	})

	t.Run("overwrites existing target atomically", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "out.prof")
		require.NoError(t, os.WriteFile(target, []byte("old"), 0o600))

		err := localProfileWriter(target,
			func(w io.Writer) error {
				_, err := w.Write([]byte("new"))
				return err
			},
			func() {},
		)
		require.NoError(t, err)

		got, err := os.ReadFile(target)
		require.NoError(t, err)
		assert.Equal(t, []byte("new"), got)
	})

	t.Run("creates parent dir mode 0600, accepts empty fetch", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "a", "b", "out.prof")

		// Empty fetch is valid here: localProfileWriter does not interpret the
		// profile format. Whether a 0-byte profile is acceptable is a caller concern.
		err := localProfileWriter(target,
			func(w io.Writer) error { return nil },
			func() {},
		)
		require.NoError(t, err)

		stat, statErr := os.Stat(target)
		require.NoError(t, statErr)

		// Profile contains source paths — 0600, not world-readable.
		assert.Equal(t, os.FileMode(0o600), stat.Mode().Perm(),
			"profile must be 0600")

		assert.Equal(t, int64(0), stat.Size(),
			"empty fetch must produce empty file — writer does not validate content")
	})
}
