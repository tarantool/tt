package distbuild

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// gitAt runs git in dir, with date for the dates of the commits and the tags
// it makes, and returns its output, trimmed, failing the test on an error.
func gitAt(t *testing.T, dir, date string, args ...string) string {
	t.Helper()

	args = append([]string{
		"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.com",
	}, args...)

	cmd := exec.CommandContext(context.Background(), "git", args...)

	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+date, "GIT_AUTHOR_DATE="+date)

	out, err := cmd.CombinedOutput()
	require.NoErrorf(t, err, "git %v: %s", args, out)

	return strings.TrimSpace(string(out))
}

// isolateGit keeps the configuration of the user and of the system out of
// git, and skips the test without git.
func isolateGit(t *testing.T) {
	t.Helper()

	_, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not in PATH")
	}

	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// TestDescribeSkipsSDKTags checks that a checkout of tt is described by its
// own tag when the commit also has the tags of the SDK, which are annotated
// and newer, and by the tag of the release before when it has only those.
func TestDescribeSkipsSDKTags(t *testing.T) {
	isolateGit(t)

	const (
		day1 = "2026-01-01T00:00:00Z"
		day2 = "2026-01-02T00:00:00Z"
		day3 = "2026-01-03T00:00:00Z"
	)

	dir := t.TempDir()
	gitAt(t, dir, day1, "init", "-q")
	gitAt(t, dir, day1, "commit", "-q", "--allow-empty", "-m", "Release 2.9.0.")
	gitAt(t, dir, day1, "tag", "-a", "v2.9.0", "-m", "v2.9.0")
	gitAt(t, dir, day1, "commit", "-q", "--allow-empty", "-m", "Release 3.0.0.")

	// The SDK is released first: the commit has its tags and not that of tt.
	gitAt(t, dir, day2, "tag", "-a", "sdk/v0.300.0", "-m", "sdk/v0.300.0")
	gitAt(t, dir, day2, "tag", "-a", "sdk/build/v0.300.0", "-m", "sdk/build/v0.300.0")

	head := gitAt(t, dir, day2, "rev-parse", "--short", "HEAD")

	assert.Equal(t, versionInfo{
		Tag: "v2.9.0-1-g" + head, Commit: head, CommitsSinceTag: 1, Label: "lbl",
	}, describe(t.Context(), dir, "lbl"))

	// The tag of tt comes and is older than those of the SDK, as a tag of
	// an earlier date or a lightweight one is.
	gitAt(t, dir, day1, "tag", "-a", "v3.0.0", "-m", "v3.0.0")

	assert.Equal(t, versionInfo{Tag: "v3.0.0", Commit: head, CommitsSinceTag: 0, Label: ""},
		describe(t.Context(), dir, ""))

	gitAt(t, dir, day3, "commit", "-q", "--allow-empty", "-m", "Development.")

	head = gitAt(t, dir, day3, "rev-parse", "--short", "HEAD")

	assert.Equal(t, versionInfo{
		Tag: "v3.0.0-1-g" + head, Commit: head, CommitsSinceTag: 1, Label: "",
	}, describe(t.Context(), dir, ""))
}

// TestDescribeKeepsOtherTags checks that only the tags of the SDK are passed
// over: a tag of another name with a slash describes the commit.
func TestDescribeKeepsOtherTags(t *testing.T) {
	isolateGit(t)

	const day1 = "2026-01-01T00:00:00Z"

	dir := t.TempDir()
	gitAt(t, dir, day1, "init", "-q")
	gitAt(t, dir, day1, "commit", "-q", "--allow-empty", "-m", "Release.")
	gitAt(t, dir, day1, "tag", "-a", "release/1.0.0", "-m", "release/1.0.0")

	head := gitAt(t, dir, day1, "rev-parse", "--short", "HEAD")

	assert.Equal(t, versionInfo{Tag: "release/1.0.0", Commit: head, CommitsSinceTag: 0, Label: ""},
		describe(t.Context(), dir, ""))
}
