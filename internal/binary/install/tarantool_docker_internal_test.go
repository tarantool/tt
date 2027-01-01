package install

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tarantool/tt/v3/internal/binary"
)

func TestTarantoolDockerRunOptions(t *testing.T) {
	scopes := []binary.Scope{binary.ScopeProject, binary.ScopeUser, binary.ScopeSystem}
	for _, scope := range scopes {
		t.Run(scope.String(), func(t *testing.T) {
			artifactRoot := filepath.Join(t.TempDir(), scope.String())
			installCtx := InstallCtx{Scope: scope}
			opts := tarantoolDockerRunOptions("build-context", "3.0.0", artifactRoot,
				installCtx)
			assert.Equal(t, []string{
				"./tt", "binary", "--scope", "project", "install", "-f", "tarantool", "3.0.0",
				"--reinstall", "--source-build",
			}, opts.Command)
			assert.Equal(t, []string{
				filepath.Join(artifactRoot, "versions") + ":/work/.tarantool/versions",
			}, opts.Binds)
			assert.Equal(t, "build-context", opts.BuildCtxDir)
			assert.False(t, opts.Verbose)
		})
	}

	t.Run("build flags", func(t *testing.T) {
		installCtx := InstallCtx{
			Scope:     binary.ScopeUser,
			Verbose:   true,
			Reinstall: true,
			LocalRepo: "/source files",
			Dynamic:   true,
		}
		opts := tarantoolDockerRunOptions("build-context", "master", "user-root",
			installCtx)
		assert.Equal(t, []string{
			"./tt", "binary", "--scope", "project", "-V", "install", "-f", "tarantool", "master",
			"--reinstall", "--source-build", "--local-repo", "/tt_distfiles", "--dynamic",
		}, opts.Command)
		assert.Equal(t, []string{
			"user-root/versions:/work/.tarantool/versions",
			"/source files:/tt_distfiles",
		}, opts.Binds)
		assert.True(t, opts.Verbose)
	})
}

// TestCopyTtExecutableFollowsSymlink checks that a tt executable reached through
// a symlink is copied as a regular file, not as a link that dangles in the container.
func TestCopyTtExecutableFollowsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "tt-real")
	require.NoError(t, os.WriteFile(target, []byte("tt binary"), 0o755))

	link := filepath.Join(dir, "tt-link")
	require.NoError(t, os.Symlink(target, link))

	dst := filepath.Join(dir, "build-context", "tt")
	require.NoError(t, os.MkdirAll(filepath.Dir(dst), 0o755))
	require.NoError(t, copyTtExecutable(link, dst))

	info, err := os.Lstat(dst)
	require.NoError(t, err)
	assert.True(t, info.Mode().IsRegular(), "copied tt is not a regular file: %v", info.Mode())

	content, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, "tt binary", string(content))
}

// TestBuildDockerfile checks that the image gives the directories of the
// build to the uid of the process, which the container runs as, whether the
// user database knows the uid or not.
func TestBuildDockerfile(t *testing.T) {
	dockerfile, err := buildDockerfile()
	require.NoError(t, err)
	assert.Contains(t, dockerfile,
		"chown "+strconv.Itoa(os.Getuid())+" /work /work/.tarantool\n")
}
