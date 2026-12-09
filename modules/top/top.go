// Package top is the tt module for monitoring Tarantool instances.
package top

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/tarantool/tt/sdk"
)

var errNotImplemented = errors.New("not implemented")

// New builds the top module's commands.
func New(_ sdk.Services) []sdk.Mount {
	command := &cobra.Command{
		Use:   "top",
		Short: "Monitor Tarantool instances",
		RunE: func(_ *cobra.Command, _ []string) error {
			return errNotImplemented
		},
	}

	return []sdk.Mount{{Path: "", Cmd: command}}
}
