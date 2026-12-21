// Package perf is the tt module of the perf commands:
// tt perf record, start, stop, status, report, export commands
// CPU and memory profiles; local and remote instances; the ttpf container; raw LuaJIT dumps.
//
// The module is built on the tt SDK alone. [New] is its constructor; a
// distribution of tt lists it in the table of modules it hands to the core.
package perf

import (
	"github.com/spf13/cobra"

	"github.com/tarantool/tt/sdk"
)

const (
	profTypeCPU    = "cpu"
	profTypeMemory = "memory"
	stateIdle      = "idle"
	fieldPath      = "path"
	fieldError     = "error"
	stoppedByError = "error"
	argProfType    = "prof_type"
)

// New builds the perf module's commands: the perf group with its record,
// start, stop, status, report, and export commands, mounted at the root of tt.
func New(services sdk.Services) []sdk.Mount {
	group := &cobra.Command{
		Use:   "perf",
		Short: "Performance profiling commands",
	}
	group.AddCommand(
		newConnectCmd(services),
		newStartCmd(services),
		newStopCmd(services),
		newStatusCmd(services),
	)

	return []sdk.Mount{{Path: "", Cmd: group}}
}
