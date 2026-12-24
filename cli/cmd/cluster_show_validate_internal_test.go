package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// clearAmbientTTEnv unsets the TT_* variables that the caller inherited, and
// restores them after the test, so that the fixture alone sets the config.
func clearAmbientTTEnv(t *testing.T) {
	t.Helper()

	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TT_") {
			continue
		}

		k, _, _ := strings.Cut(kv, "=")
		t.Setenv(k, os.Getenv(k))
		require.NoError(t, os.Unsetenv(k))
	}
}

// clusterShow runs tt cluster show of target with flags through its command
// handler, as the command line does, and returns the error of the command.
func clusterShow(t *testing.T, target string, flags ...string) error {
	t.Helper()

	cmd := findCommand(t, NewClusterCmd(), []string{"show"}, flags...)

	t.Cleanup(func() { showCtx.Validate = false })

	return cmd.RunE(cmd, []string{target})
}

// TestClusterShowValidateBrokenTopology pins that tt cluster show --validate of
// an application reports what is wrong with its cluster config, instead of
// failing first on the topology check: a key above the instances written in the
// wrong form, such as group for groups, leaves the topology empty, and the
// instances of the description are not in it.
//
//nolint:paralleltest // Sets the environment, the working directory and the flags.
func TestClusterShowValidateBrokenTopology(t *testing.T) {
	clearAmbientTTEnv(t)

	_, project := lookupFixture(t)

	writeFiles(t, project, map[string]string{
		".templates/default/instances.yaml": "router-1:\n",
		".templates/default/config.yaml": "group:\n  g:\n    replicasets:\n      r:\n" +
			"        instances:\n          router-1: {}\n",
	})

	err := clusterShow(t, "myapp", "--validate")
	require.ErrorContains(t, err, "an invalid cluster configuration")
	require.ErrorContains(t, err, "group [schema]")
	require.NotContains(t, err.Error(), "instances missing from the cluster topology")
}

// TestClusterShowChecksTopology pins that the instances of the description
// that the cluster config leaves out are reported as missing from its topology
// by tt cluster show of the application, with and without --validate, and of
// its instance, which is checked strictly: storage-1 is in the config, and
// router-1, declared beside it, is not.
//
//nolint:paralleltest // Sets the environment, the working directory and the flags.
func TestClusterShowChecksTopology(t *testing.T) {
	clearAmbientTTEnv(t)

	_, project := lookupFixture(t)

	writeFiles(t, project, map[string]string{
		".templates/default/instances.yaml": "storage-1:\nrouter-1:\n",
		".templates/default/config.yaml": "groups:\n  g:\n    replicasets:\n      r:\n" +
			"        instances:\n          storage-1: {}\n",
	})

	for _, scenario := range []struct {
		name   string
		target string
		flags  []string
	}{
		{name: "app", target: "myapp", flags: []string{"--validate=false"}},
		{name: "app validate", target: "myapp", flags: []string{"--validate"}},
		{name: "instance validate", target: "myapp:storage-1", flags: []string{"--validate"}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			err := clusterShow(t, scenario.target, scenario.flags...)
			require.ErrorContains(t, err, "instances missing from the cluster topology")
			require.ErrorContains(t, err, "router-1")
		})
	}
}

// TestClusterShowValidatePasses pins that tt cluster show --validate of an
// application whose config is valid and holds the instances of its description
// succeeds.
//
//nolint:paralleltest // Sets the environment, the working directory and the flags.
func TestClusterShowValidatePasses(t *testing.T) {
	clearAmbientTTEnv(t)

	_, project := lookupFixture(t)

	writeFiles(t, project, map[string]string{
		".templates/default/instances.yaml": "storage-1:\nrouter-1:\n",
		".templates/default/config.yaml": "groups:\n  g:\n    replicasets:\n      r:\n" +
			"        instances:\n          storage-1: {}\n          router-1: {}\n",
	})

	require.NoError(t, clusterShow(t, "myapp", "--validate"))
}

// TestClusterShowValidateIncompletePair pins that tt cluster show --validate of
// an application whose description needs a config.yaml that the pair lacks
// reports the pair as incomplete, naming the instance that needs the config.
//
//nolint:paralleltest // Sets the environment, the working directory and the flags.
func TestClusterShowValidateIncompletePair(t *testing.T) {
	clearAmbientTTEnv(t)

	_, project := lookupFixture(t)

	writeFiles(t, project, map[string]string{
		".templates/default/instances.yaml": "router-1:\n",
	})
	require.NoError(t, os.Remove(filepath.Join(project, ".templates", "default", "config.yaml")))

	err := clusterShow(t, "myapp", "--validate")
	require.ErrorContains(t, err, "incomplete pair")
	require.ErrorContains(t, err, "router-1")
}

// TestClusterShowValidateIgnoresRuntimeDirs pins that tt cluster show --validate
// of an application that takes its instances from its config alone reports the
// errors of the config, and not that a directory of the runtime of the
// application cannot be read: the instances that have run are not looked for.
//
//nolint:paralleltest // Sets the environment, the working directory and the flags.
func TestClusterShowValidateIgnoresRuntimeDirs(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a root user reads a directory whatever its permissions")
	}

	clearAmbientTTEnv(t)

	_, project := lookupFixture(t)

	writeFiles(t, project, map[string]string{
		".templates/default/config.yaml": "group:\n  g:\n    replicasets:\n      r:\n" +
			"        instances:\n          router-1: {}\n",
	})
	require.NoError(t, os.Remove(filepath.Join(project, ".templates", "default", "instances.yaml")))

	dataDir := filepath.Join(project, ".tarantool", "var", "lib", "myapp", "router-1")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	require.NoError(t, os.Chmod(filepath.Dir(dataDir), 0o000))
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(dataDir), 0o755) })

	err := clusterShow(t, "myapp", "--validate")
	require.ErrorContains(t, err, "an invalid cluster configuration")
	require.NotContains(t, err.Error(), "permission denied")
}
