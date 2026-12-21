// Package top is the tt module for monitoring Tarantool instances.
package top

import (
	"errors"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/tarantool/tt/sdk"
)

var errTerminalRequired = errors.New("tt top requires an interactive terminal")

func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)

	return ok && term.IsTerminal(int(file.Fd()))
}

// New builds the top module's commands.
func New(services sdk.Services) []sdk.Mount {
	command := &cobra.Command{
		Use:   "top",
		Short: "Monitor Tarantool instances",
		RunE: func(cmd *cobra.Command, _ []string) error {
			streams := services.Streams().IO()
			if !isTerminal(streams.In) || !isTerminal(streams.Out) {
				return errTerminalRequired
			}

			screen := model{
				rows: []row{
					{name: "instance1", endpoint: "127.0.0.1:3301"},
					{name: "instance2", endpoint: "127.0.0.1:3302"},
					{name: "instance3", endpoint: "127.0.0.1:3303"},
				},
				width:  0,
				height: 0,
			}

			program := tea.NewProgram(screen,
				tea.WithContext(cmd.Context()),
				tea.WithInput(streams.In),
				tea.WithOutput(streams.Out),
			)

			_, err := program.Run()
			if err != nil {
				return fmt.Errorf("run tt top: %w", err)
			}

			return nil
		},
	}

	return []sdk.Mount{{Path: "", Cmd: command}}
}
