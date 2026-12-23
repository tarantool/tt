package cmd

import (
	"context"
	"fmt"

	goconfig "github.com/tarantool/go-config/v2"
	sdkcluster "github.com/tarantool/tt/sdk/cluster"
	"github.com/tarantool/tt/sdk/connect"
	"github.com/tarantool/tt/sdk/integrity"
	"github.com/tarantool/tt/v3/cli/cluster"
)

// ShowCtx contains information about cluster show command execution context.
type ShowCtx struct {
	// Username defines a username for connection.
	Username string
	// Password defines a password for connection.
	Password string
	// Collectors defines a used data collectors factory for URI-based show.
	Collectors sdkcluster.Factory
	// Integrity holds the integrity context used for file-based show.
	Integrity integrity.IntegrityCtx
	// Validate defines whether the command will check the showed
	// configuration.
	Validate bool
}

// ShowURI shows a configuration from URI.
func ShowURI(showCtx ShowCtx, opts connect.URIOpts) error {
	connOpts := sdkcluster.ConnectOpts{
		Username: showCtx.Username,
		Password: showCtx.Password,
	}

	collector, cancel, err := openRemoteCollector(showCtx.Collectors, connOpts, opts)
	if err != nil {
		return err
	}
	defer cancel()

	yamlBytes, err := cluster.CollectDataBytes(context.Background(), collector)
	if err != nil {
		return fmt.Errorf("failed to collect a configuration: %w", err)
	}

	instance := opts.Params["name"]
	if showCtx.Validate {
		err = validateRawConfig(yamlBytes, instance)
		if err != nil {
			return err
		}
	}

	return printRawClusterConfig(yamlBytes, instance, showCtx.Validate)
}

// ShowCluster shows a full cluster configuration for a configuration path.
func ShowCluster(showCtx ShowCtx, path, name string) error {
	ctx := context.Background()

	config, err := cluster.GetClusterConfig(ctx, path, showCtx.Integrity)
	if err != nil {
		return fmt.Errorf("failed to get a cluster configuration: %w", err)
	}

	return printClusterConfig(config, name, showCtx.Validate)
}

// ShowAppConfig shows the cluster config cfg of an application, as the
// application loaded it, and validates it when showCtx.Validate. The topology
// of the config is checked by checkTopology only once the config is valid, so
// that its errors are reported rather than the topology it fails to build.
// The config is the one validated, not a read of its own, so the two checks
// see the same config.
func ShowAppConfig(
	showCtx ShowCtx,
	cfg *goconfig.MutableConfig,
	checkTopology func(topology []string) error,
) error {
	err := printClusterConfig(cfg, "", showCtx.Validate)
	if err != nil || !showCtx.Validate {
		return err
	}

	topology, err := cluster.Instances(cfg.Snapshot())
	if err != nil {
		return fmt.Errorf("cannot read the topology of the cluster configuration: %w", err)
	}

	return checkTopology(topology)
}

// printClusterConfig prints a full-merged cluster configuration or an instance
// configuration if the instance name is specified.
func printClusterConfig(cconfig *goconfig.MutableConfig,
	instance string, validate bool,
) error {
	snap := cconfig.Snapshot()

	if instance == "" {
		var validateErr error

		if validate {
			validateErr = validateGoConfig(snap, true)
		}

		printErr := printGoConfig(snap)
		if printErr != nil {
			return printErr
		}

		return validateErr
	}

	return printInstanceConfig(snap, instance, true, validate)
}
