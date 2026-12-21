package perf

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tarantool/tt/sdk"
)

// minMaxSize is the smallest allowed --max-size. The engine flushes in
// 8 MiB steps, so a smaller limit cannot fire reliably.
const minMaxSize = 16 << 20

const (
	defaultMemoryDuration = 30 * time.Second
	defaultInterval       = 10 * time.Millisecond
)

// defaultMaxDuration returns the default session duration for the profile type.
func defaultMaxDuration(profType string) time.Duration {
	if profType == profTypeCPU {
		return time.Hour
	}

	return defaultMemoryDuration
}

// parseByteSize parses "128MB", "128MiB", "16M", or a plain byte count.
// All suffixes are 1024-based. Negatives are rejected here.
func parseByteSize(sizeStr string) (int64, error) {
	sizeStr = strings.TrimSpace(sizeStr)
	if sizeStr == "" {
		return 0, errEmptySize
	}

	num, err := strconv.ParseInt(sizeStr, 10, 64)
	if err == nil {
		if num < 0 {
			return 0, fmt.Errorf("%w %q", errSizeNonNegative, sizeStr)
		}

		return num, nil
	}

	lower := strings.ToLower(sizeStr)
	suffixes := []struct {
		suf string
		mul int64
	}{
		// Longer suffixes first: "mib" must be checked before "mb" before "m".
		{"gib", 1024 * 1024 * 1024},
		{"mib", 1024 * 1024},
		{"kib", 1024},
		{"gb", 1024 * 1024 * 1024},
		{"mb", 1024 * 1024},
		{"kb", 1024},
		{"g", 1024 * 1024 * 1024},
		{"m", 1024 * 1024},
		{"k", 1024},
		{"b", 1},
	}

	for _, suffix := range suffixes {
		if strings.HasSuffix(lower, suffix.suf) {
			numStr := strings.TrimSpace(sizeStr[:len(sizeStr)-len(suffix.suf)])

			num, err = strconv.ParseInt(numStr, 10, 64)
			if err != nil {
				return 0, fmt.Errorf("invalid size %q: %w", sizeStr, err)
			}

			if num < 0 {
				return 0, fmt.Errorf("%w %q", errSizeNonNegative, sizeStr)
			}

			if num > math.MaxInt64/suffix.mul {
				return 0, fmt.Errorf("%w %q", errSizeOverflow, sizeStr)
			}

			return num * suffix.mul, nil
		}
	}

	return 0, fmt.Errorf("%w %q", errInvalidSize, sizeStr)
}

func newStartCmd(services sdk.Services) *cobra.Command {
	var (
		conn          connFlags
		profType      string
		interval      time.Duration
		callGraphType string
		maxDuration   time.Duration
		maxSizeStr    string
	)

	cmd := &cobra.Command{
		Use:   "start (URI | APP:INSTANCE)",
		Short: "Start a profiling session on the instance",
		Args:  cobra.ExactArgs(1),
	}

	conn.bind(cmd)
	cmd.Flags().StringVar(&profType, "type", "cpu", "profile type: cpu or memory")
	cmd.Flags().DurationVar(&interval, "interval", defaultInterval,
		"sampling interval")
	cmd.Flags().StringVar(&callGraphType, "call-graph-type", "full",
		"call graph type: full or leaf")
	cmd.Flags().DurationVar(&maxDuration, "max-duration", 0,
		"max session duration; 0 = use default (1h for cpu, 30s for memory)")
	cmd.Flags().StringVar(&maxSizeStr, "max-size", "128MB",
		"max profile size, e.g. 128MB, 128MiB, 134217728 (default 128MB)")

	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if profType != profTypeCPU && profType != profTypeMemory {
			return sdk.Usagef("--type must be cpu or memory")
		}

		if profType == profTypeMemory {
			// --interval and --call-graph-type apply only to sysprof (cpu).
			// Reject them when the user passed them explicitly instead of
			// silently ignoring.
			if cmd.Flags().Changed("interval") {
				return sdk.Usagef("--interval is not applicable to --type memory")
			}

			if cmd.Flags().Changed("call-graph-type") {
				return sdk.Usagef("--call-graph-type is not applicable to --type memory")
			}
		}

		if interval < time.Millisecond || interval%time.Millisecond != 0 {
			return sdk.Usagef("--interval must be a multiple of 1ms, at least 1ms")
		}

		maxSize, err := parseByteSize(maxSizeStr)
		if err != nil {
			return sdk.Usagef("--max-size: %v", err)
		}

		// --max-size is a hard limit: 0 would disable the size watchdog in Lua.
		if maxSize < minMaxSize {
			return sdk.Usagef("--max-size must be at least 16MB")
		}

		// Negative --max-duration would disable the duration watchdog in Lua.
		if maxDuration < 0 {
			return sdk.Usagef("--max-duration must not be negative")
		}

		if maxDuration > 0 && maxDuration < time.Second {
			return sdk.Usagef("--max-duration must be at least 1s")
		}

		mode, err := mapCallGraphType(callGraphType)
		if err != nil {
			return err
		}

		if maxDuration == 0 {
			maxDuration = defaultMaxDuration(profType)
		}

		instance, err := conn.connect(cmd.Context(), services, args[0])
		if err != nil {
			return err
		}

		defer func() { _ = instance.Close() }()

		err = checkPlatform(instance, profType)
		if err != nil {
			return err
		}

		host, err := os.Hostname()
		if err != nil {
			host = "unknown"
		}

		user := os.Getenv("USER")
		if user == "" {
			user = "unknown"
		}

		startedBy := fmt.Sprintf("%s@%s", user, host)

		err = startSession(instance, profType,
			interval, mode, maxDuration, maxSize, startedBy)
		if err != nil {
			return err
		}

		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s profiling started: %s\n",
			profType, args[0])
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "stop with: tt perf stop %s\n", args[0])

		return nil
	}

	return cmd
}
