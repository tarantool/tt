//go:build mage

package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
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
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}

	return strings.TrimSpace(string(out))
}

// checkDescribeTt checks what describeTt gives the commit checked out in dir.
func checkDescribeTt(t *testing.T, dir, wantTag, wantSince string) {
	t.Helper()

	tag, since := describeTt(dir)
	if tag != wantTag || since != wantSince {
		t.Errorf("describeTt() = %q, %q; want %q, %q", tag, since, wantTag, wantSince)
	}
}

// TestDescribeTtSkipsSDKTags checks that the version of tt is taken from its
// own tag when the commit also has the tags of the SDK, which are annotated
// and newer, and from the tag of the release before when the commit has
// only those.
func TestDescribeTtSkipsSDKTags(t *testing.T) {
	_, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not in PATH")
	}

	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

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
	checkDescribeTt(t, dir, "v2.9.0-1-g"+head, "1")

	// The tag of tt comes and is older than those of the SDK, as a tag of
	// an earlier date or a lightweight one is.
	gitAt(t, dir, day1, "tag", "-a", "v3.0.0", "-m", "v3.0.0")
	checkDescribeTt(t, dir, "v3.0.0", "0")

	gitAt(t, dir, day3, "commit", "-q", "--allow-empty", "-m", "Development.")

	head = gitAt(t, dir, day3, "rev-parse", "--short", "HEAD")
	checkDescribeTt(t, dir, "v3.0.0-1-g"+head, "1")
}
