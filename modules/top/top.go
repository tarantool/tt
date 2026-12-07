// Package top is the tt module for monitoring Tarantool instances.
package top

import "github.com/tarantool/tt/sdk"

// New builds the top module's commands.
func New(_ sdk.Services) []sdk.Mount {
	return []sdk.Mount{}
}
