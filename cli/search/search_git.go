package search

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/tarantool/tt/cli/config"
	"github.com/tarantool/tt/cli/util"
	"github.com/tarantool/tt/cli/version"
)

const (
	GitRepoTarantool = "https://github.com/tarantool/tarantool.git"
	GitRepoTT        = "https://github.com/tarantool/tt.git"
)

// isMasked function checks that the given version of tarantool is masked.
func isMasked(version version.Version) bool {
	// Mask all versions below 1.10: deprecated.
	if version.Major == 1 && version.Minor < 10 {
		return true
	}

	// Mask all versions below 1.10.11: static build is not supported.
	if version.Major == 1 && version.Minor == 10 && version.Patch < 11 {
		return true
	}

	// Mask all versions below 2.7: static build is not supported.
	if version.Major == 2 && version.Minor < 7 {
		return true
	}

	// Mask 2.10.1 version: https://github.com/orgs/tarantool/discussions/7646.
	if version.Major == 2 && version.Minor == 10 && version.Patch == 1 {
		return true
	}

	// Mask all 2.X.0 below 2.10.0: technical tags.
	if version.Major == 2 && version.Minor < 10 && version.Patch == 0 {
		return true
	}

	return false
}

// GetVersionsFromGitRemote returns sorted versions list from specified remote git repo.
func GetVersionsFromGitRemote(repo string) (version.VersionSlice, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, errors.New("'git' is required for 'tt search' to work")
	}

	output, err := exec.Command("git", "ls-remote", "--tags", "--refs", repo).Output()
	if err != nil {
		return nil, fmt.Errorf("failed to get versions from %s: %w", repo, err)
	}

	tags, err := parseLsRemoteTags(string(output))
	if err != nil {
		return nil, fmt.Errorf("unexpected Data from %s: %w", repo, err)
	}

	return versionsFromTags(tags, repo == GitRepoTarantool), nil
}

// parseLsRemoteTags returns the tag names from the output of
// `git ls-remote --tags --refs`: the refs without the "refs/tags/" prefix.
func parseLsRemoteTags(output string) ([]string, error) {
	const tagsPrefix = "refs/tags/"

	tags := []string{}
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		_, ref, found := strings.Cut(line, "\t")
		if !found || !strings.HasPrefix(ref, tagsPrefix) {
			return nil, fmt.Errorf("unexpected line %q", line)
		}
		tags = append(tags, strings.TrimPrefix(ref, tagsPrefix))
	}

	return tags, nil
}

// versionsFromTags returns the sorted versions of the release tags among
// the given tag names. Only a tag directly under "refs/tags/" is a release:
// a nested one, like the "sdk/v3.0.0" and "sdk/build/v3.0.0" tags of the Go
// modules of the tt SDK, is skipped like a name that is not a version.
// The masked versions are skipped if mask is true.
func versionsFromTags(tags []string, mask bool) version.VersionSlice {
	versions := version.VersionSlice{}

	for _, tag := range tags {
		if tag == "" || strings.Contains(tag, "/") {
			continue
		}
		ver, err := version.Parse(tag)
		if err != nil {
			continue
		}
		if mask && isMasked(ver) {
			continue
		}
		versions = append(versions, ver)
	}

	sort.Stable(versions)

	return versions
}

// GetCommitFromGitLocal returns hash or pr/ID info from specified local git repo.
func GetCommitFromGitLocal(repo, input string) (string, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return "", errors.New("unable to get commits: `git` command is missing")
	}

	isPullRequest, pullRequestID := util.IsPullRequest(input)

	if isPullRequest {
		commandStr := "pull/" + pullRequestID +
			"/head:" + input
		cmd := exec.Command("git", "fetch", "origin", commandStr)
		cmd.Dir = repo
		err := cmd.Run()
		if err != nil {
			return "", err
		}
	}

	cmd := exec.Command("git", "show", input, "--quiet")
	cmd.Dir = repo

	output, err := cmd.Output()
	if err != nil {
		return "", err
	}

	lines := strings.Split(strings.TrimSpace(string(output)), "\n")

	hash := strings.Split(lines[0], " ")[1]

	return hash, nil
}

// GetCommitFromGitRemote returns hash or pr/ID info from specified remote git repo.
func GetCommitFromGitRemote(repo, input string) (string, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return "", errors.New("unable to get commits: `git` command is missing")
	}

	tempRepoPath, err := os.MkdirTemp("", "tt_install_repo")
	if err != nil {
		return "", fmt.Errorf("failed to get commits from %q: %w", repo, err)
	}

	defer os.RemoveAll(tempRepoPath)

	cmd := exec.Command("git", "clone", "--filter=blob:none", "--no-checkout",
		repo, tempRepoPath)

	err = cmd.Run()
	if err != nil {
		return "", fmt.Errorf("unable to get commits: git clone failed: %w", err)
	}

	return GetCommitFromGitLocal(tempRepoPath, input)
}

// GetVersionsFromGitLocal returns sorted versions list from specified local git repo.
func GetVersionsFromGitLocal(repo string) (version.VersionSlice, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, errors.New("'git' is required for 'tt search' to work")
	}

	output, err := exec.Command("git", "-C", repo, "tag").Output()
	if err != nil {
		return nil, fmt.Errorf("failed to get versions from %s: %w", repo, err)
	}

	tags := strings.Split(strings.TrimSpace(string(output)), "\n")

	return versionsFromTags(tags, strings.Contains(repo, "tarantool")), nil
}

// searchVersionsGit handles searching versions from a remote Git repository.
func searchVersionsGit(cliOpts *config.CliOpts, repo string) (
	version.VersionSlice, error,
) {
	versions, err := GetVersionsFromGitRemote(repo)
	if err != nil {
		return nil, fmt.Errorf("failed to get versions from %s: %w", repo, err)
	}

	return append(versions, version.Version{Str: "master"}), nil
}
