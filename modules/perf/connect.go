package perf

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"github.com/tarantool/go-tarantool/v3"

	"github.com/tarantool/tt/sdk"
	"github.com/tarantool/tt/sdk/connect"
	"github.com/tarantool/tt/sdk/log"
	"github.com/tarantool/tt/sdk/output"
)

// connectResult is the result of tt perf connect.
type connectResult struct {
	Target string `json:"target" yaml:"target"`
	Status string `json:"status" yaml:"status"`
}

// Human prints the status of the instance.
func (r connectResult) Human(w io.Writer) error {
	_, err := fmt.Fprintf(w, "%s: %s\n", r.Target, r.Status)
	if err != nil {
		return fmt.Errorf("failed to print result: %w", err)
	}

	return nil
}

func newConnectCmd(services sdk.Services) *cobra.Command {
	var conn connFlags

	cmd := &cobra.Command{
		Use:   "connect (URI | APP:INSTANCE)",
		Short: "Connect to an instance and print its status",
		Long: "Connect to an instance and print box.info.status.\n\n" +
			"The URI is [user:password@]host:port, a path to a unix socket\n" +
			"or unix/:path, with an optional ?transport=ssl&ssl_ca_file=...\n\n" +
			connect.EnvTarantoolCredentialsHelp,
		Args: cobra.ExactArgs(1),
	}

	conn.bind(cmd)

	format := output.BindFormat(cmd.Flags(), output.FormatHuman,
		output.FormatHuman, output.FormatJSON, output.FormatYAML)

	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		instance, err := conn.connect(cmd.Context(), services, args[0])
		if err != nil {
			return err
		}

		defer func() { _ = instance.Close() }()

		var status []string

		err = instance.Do(tarantool.NewEvalRequest("return box.info.status")).
			GetTyped(&status)
		if err != nil {
			return fmt.Errorf("box.info.status: %w", err)
		}

		printer, err := services.Streams().Printer(format.Format())
		if err != nil {
			return err
		}

		return printer.Emit(connectResult{Target: log.RedactTarget(args[0]), Status: status[0]})
	}

	return cmd
}
