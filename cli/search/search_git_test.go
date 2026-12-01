package search

import (
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tarantool/tt/cli/version"
)

// sdkTags are the tags the tt repository gets for the Go modules of its SDK
// next to a release tag.
var sdkTags = []string{
	"sdk/v3.0.0",
	"sdk/backup/v3.0.0",
	"sdk/build/v3.0.0",
	"sdk/cluster/v3.0.0",
	"sdk/connect/v3.0.0",
	"sdk/dial/v3.0.0",
	"sdk/fetch/v3.0.0",
	"sdk/integrity/v3.0.0",
	"sdk/tuple/v3.0.0",
}

// runGit runs git in the given directory and fails the test on an error.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	args = append([]string{
		"-C", dir,
		"-c", "user.name=tt test",
		"-c", "user.email=tt@example.com",
		"-c", "tag.gpgSign=false",
		"-c", "commit.gpgSign=false",
	}, args...)
	out, err := exec.Command("git", args...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
}

// makeTaggedRepo creates a git repository with one commit and the given
// annotated tags on it.
func makeTaggedRepo(t *testing.T, tags ...string) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "commit", "-q", "--allow-empty", "-m", "Initial commit.")
	for _, tag := range tags {
		runGit(t, dir, "tag", "-a", "-m", tag, tag)
	}
	return dir
}

// versionStrings returns the string representations of the versions.
func versionStrings(versions version.VersionSlice) []string {
	strs := make([]string, 0, len(versions))
	for _, ver := range versions {
		strs = append(strs, ver.Str)
	}
	return strs
}

func TestParseLsRemoteTags(t *testing.T) {
	output := "" +
		"37a6e784c9a6fba1fc5e6c1ac91300fa9b272f22\trefs/tags/v2.16.0\n" +
		"81423b6f4e5a090192a00b31a7fed643c44ad14e\trefs/tags/sdk/v3.0.0\n" +
		"88b3975bedc2c95f41d232fdb4e9713dd3822916\trefs/tags/sdk/build/v3.0.0\n" +
		"00c70a80321712bcbb6763dab946e7a11beff153\trefs/tags/v3.0.0\n" +
		"71a88a89895f5be4bef474ecb871a19350131837\trefs/tags/2.11.5\n"

	tags, err := parseLsRemoteTags(output)
	require.NoError(t, err)
	assert.Equal(t,
		[]string{"v2.16.0", "sdk/v3.0.0", "sdk/build/v3.0.0", "v3.0.0", "2.11.5"}, tags)

	tags, err = parseLsRemoteTags("")
	require.NoError(t, err)
	assert.Empty(t, tags)

	for _, line := range []string{
		"no tab here",
		"37a6e784c9a6fba1fc5e6c1ac91300fa9b272f22\trefs/heads/master",
	} {
		_, err = parseLsRemoteTags(line)
		assert.Error(t, err, line)
	}
}

func TestVersionsFromTags(t *testing.T) {
	tags := append([]string{
		"v3.0.0",
		"v2.16.0",
		"v3.0.0-alpha.1",
		"2.11.5",
		"2.11.5-entrypoint",
		"2.10.1",
		"2.8.0",
		"2.8.4",
		"1.10.10",
		"1.10.15",
		"ci/build-9.9.9",
		"",
	}, sdkTags...)

	tests := []struct {
		name string
		mask bool
		want []string
	}{
		{
			name: "Not masked",
			mask: false,
			want: []string{
				"1.10.10", "1.10.15", "2.8.0", "2.8.4", "2.10.1",
				"2.11.5-entrypoint", "2.11.5", "v2.16.0", "v3.0.0",
			},
		},
		{
			name: "Masked",
			mask: true,
			want: []string{
				"1.10.15", "2.8.4", "2.11.5-entrypoint", "2.11.5", "v2.16.0", "v3.0.0",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, versionStrings(versionsFromTags(tags, tc.mask)))
		})
	}
}

func TestGetVersionsFromGit_NestedTags(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not found")
	}

	tests := []struct {
		name string
		tags []string
		want []string
	}{
		{
			name: "SDK tags before the release tag",
			tags: append([]string{"v2.16.0"}, sdkTags...),
			want: []string{"v2.16.0"},
		},
		{
			name: "SDK tags next to the release tag",
			tags: append([]string{"v2.16.0", "v3.0.0"}, sdkTags...),
			want: []string{"v2.16.0", "v3.0.0"},
		},
		{
			name: "Nested tag that parses as a version",
			tags: []string{"v2.16.0", "ci/build-9.9.9"},
			want: []string{"v2.16.0"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := makeTaggedRepo(t, tc.tags...)

			remote, err := GetVersionsFromGitRemote(repo)
			require.NoError(t, err)
			assert.Equal(t, tc.want, versionStrings(remote), "remote")

			local, err := GetVersionsFromGitLocal(repo)
			require.NoError(t, err)
			assert.Equal(t, tc.want, versionStrings(local), "local")
		})
	}
}
