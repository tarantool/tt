package cmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tarantool/tt/v3/cli/cmdcontext"
)

// TestClusterShowValidateBrokenTopology pins that tt cluster show --validate of
// an application reports what is wrong with its cluster config, instead of
// failing first on the topology check: a key above the instances written in the
// wrong form, such as group for groups, leaves the topology empty, and the
// instances of the description are not in it.
//
//nolint:paralleltest // Sets the environment, the working directory and the flags.
func TestClusterShowValidateBrokenTopology(t *testing.T) {
	_, project := lookupFixture(t)

	writeFiles(t, project, map[string]string{
		".templates/default/instances.yaml": "router-1:\n",
		".templates/default/config.yaml": "group:\n  g:\n    replicasets:\n      r:\n" +
			"        instances:\n          router-1: {}\n",
	})

	findCommand(t, NewClusterCmd(), []string{"show"}, "--validate")

	showCtx.Validate = true

	t.Cleanup(func() { showCtx.Validate = false })

	err := internalClusterShowModule(&cmdcontext.CmdCtx{}, []string{"myapp"})
	require.Error(t, err)
	require.ErrorContains(t, err, "an invalid cluster configuration")
	require.NotContains(t, err.Error(), "instances missing from the cluster topology")
}
