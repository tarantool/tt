package search

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tarantool/tt/v3/cli/version"
	"github.com/tarantool/tt/v3/internal/binary"
)

func TestIsMasked(t *testing.T) {
	old, err := version.Parse("gc64-2.11.1-0-r563")
	require.NoError(t, err)

	current, err := version.Parse("gc64-3.0.0-0-r1")
	require.NoError(t, err)

	for _, program := range []binary.Program{
		binary.ProgramCe, binary.ProgramEe, binary.ProgramSDK,
	} {
		assert.True(t, isMasked(program, old), program.String())
		assert.False(t, isMasked(program, current), program.String())
	}

	// tt, tt-ee and TCM have versions of their own.
	for _, program := range []binary.Program{
		binary.ProgramTt, binary.ProgramTtEe, binary.ProgramTcm,
	} {
		assert.False(t, isMasked(program, old), program.String())
	}
}

func TestReleaseTags(t *testing.T) {
	tags := []string{"3.8.0-entrypoint", "3.8.0", "3.9.0-rc1", "3.9.0-entrypoint"}
	versions := make(version.VersionSlice, 0, len(tags)+1)

	for _, tag := range tags {
		parsed, err := version.Parse(tag)
		require.NoError(t, err)

		versions = append(versions, parsed)
	}

	versions = append(versions, newMasterVersion())

	names := func(found version.VersionSlice) []string {
		result := make([]string, 0, len(found))
		for _, ver := range found {
			result = append(result, ver.Str)
		}

		return result
	}

	assert.Equal(t, []string{"3.8.0", "3.9.0-rc1", "master"}, names(releaseTags(versions, false)))
	assert.Equal(t, names(versions), names(releaseTags(versions, true)))
}

// TestParseRemoteTags checks that git ls-remote --tags --refs output gives
// the names after refs/tags/, those of the SDK with their slashes, and that
// a line of another shape is an error.
func TestParseRemoteTags(t *testing.T) {
	tags, err := parseRemoteTags("1111\trefs/tags/v2.9.0\n" +
		"2222\trefs/tags/sdk/build/v0.300.0\n" +
		"3333\trefs/tags/sdk/v0.300.0\n" +
		"4444\trefs/tags/v3.0.0\n")
	require.NoError(t, err)
	assert.Equal(t, []string{"v2.9.0", "sdk/build/v0.300.0", "sdk/v0.300.0", "v3.0.0"}, tags)

	tags, err = parseRemoteTags("")
	require.NoError(t, err)
	assert.Empty(t, tags)

	_, err = parseRemoteTags("1111\trefs/heads/master\n")
	require.ErrorIs(t, err, errUnexpectedDataFrom)

	_, err = parseRemoteTags("garbage\n")
	require.ErrorIs(t, err, errUnexpectedDataFrom)
}

// TestTagVersions checks that only a tag without a slash is a version: the
// tags of the SDK are not, even when the name after their last slash is.
func TestTagVersions(t *testing.T) {
	names := func(found version.VersionSlice) []string {
		result := make([]string, 0, len(found))
		for _, ver := range found {
			result = append(result, ver.Str)
		}

		return result
	}

	tags := []string{
		"v3.0.0", "sdk/build/v0.300.1", "sdk/v0.300.0", "sdk/build/v0.301.0", "v2.9.0",
		"not-a-version", "v3.0.0-rc.1",
	}

	assert.Equal(t, []string{"v2.9.0", "v3.0.0-rc.1", "v3.0.0"},
		names(tagVersions(tags, func(version.Version) bool { return false })))

	assert.Equal(t, []string{"v3.0.0-rc.1", "v3.0.0"},
		names(tagVersions(tags, func(ver version.Version) bool { return ver.Major < 3 })))

	assert.Empty(t, tagVersions(nil, func(version.Version) bool { return false }))
}

func TestNewSearchCtx(t *testing.T) {
	got := NewSearchCtx()
	assert.Equal(t, SearchRelease, got.Filter)
	assert.Equal(t, binary.ProgramUnknown, got.Program)
	assert.Empty(t, got.LocalRepo)
	assert.Empty(t, got.ReleaseVersion)
	assert.False(t, got.DevBuilds)
	assert.False(t, got.Debug)
}
