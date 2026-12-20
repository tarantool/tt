package perf

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/tarantool/tt/sdk"
	"github.com/tarantool/tt/sdk/connect"
	"github.com/tarantool/tt/sdk/log"
)

const (
	// outputDirMode is the mode for the directory containing the profile.
	outputDirMode = 0o700
	// profileMode is the mode for the profile file itself.
	profileMode = 0o600
)

// safeTargetName turns a target into a filename-safe token: strips
// scheme/query, redacts credentials, replaces invalid chars with '-'.
func safeTargetName(target string) string {
	redacted := log.RedactTarget(target)
	if idx := strings.Index(redacted, "://"); idx >= 0 {
		redacted = redacted[idx+3:]
	}

	if idx := strings.Index(redacted, "?"); idx >= 0 {
		redacted = redacted[:idx]
	}

	return strings.NewReplacer(
		":", "-",
		"@", "-",
		"/", "-",
		"\\", "-",
	).Replace(redacted)
}

// localProfileWriter writes through a temp file and renames into place,
// so the target is never partial. commit runs only after rename.
// File mode 0600 (profiles contain source paths).
func localProfileWriter(outputPath string,
	fetch func(w io.Writer) error,
	commit func()) error {
	err := os.MkdirAll(filepath.Dir(outputPath), outputDirMode)
	if err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(outputPath), ".tt-perf-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}

	tmpPath := tmp.Name()
	success := false
	closed := false

	defer func() {
		if !success {
			if !closed {
				_ = tmp.Close()
			}

			_ = os.Remove(tmpPath)
		}
	}()

	err = fetch(tmp)
	if err != nil {
		return err
	}

	err = tmp.Chmod(profileMode)
	if err != nil {
		return fmt.Errorf("chmod profile: %w", err)
	}

	err = tmp.Sync()
	if err != nil {
		return fmt.Errorf("sync profile: %w", err)
	}

	err = tmp.Close()
	if err != nil {
		return fmt.Errorf("close profile: %w", err)
	}

	closed = true

	err = os.Rename(tmpPath, outputPath)
	if err != nil {
		return fmt.Errorf("rename profile: %w", err)
	}

	success = true

	commit()

	return nil
}

// defaultProfilePath builds ./perf/<name>-<type>-<timestamp>.prof (UTC,
// session start). Name: instance part, else box.info.name, else redacted
// target. Existing files get a -<num> suffix.
func defaultProfilePath(target, profType, instanceName string,
	startedAt int64) (string, error) {
	var name string

	switch {
	case instanceName != "":
		name = safeTargetName(instanceName)
	case connect.IsCredentialsURI(target) || connect.IsBaseURI(target):
		name = safeTargetName(target)
	default:
		if _, inst := sdk.SplitInstance(target); inst != "" {
			name = filepath.Base(inst)
		} else {
			name = safeTargetName(target)
		}
	}

	ts := time.Unix(startedAt, 0).UTC().Format("20060102T1504")
	base := fmt.Sprintf("./perf/%s-%s-%s", name, profType, ts)

	for i := 0; ; i++ {
		path := base + ".prof"
		if i > 0 {
			path = fmt.Sprintf("%s-%d.prof", base, i)
		}

		_, err := os.Stat(path)
		if os.IsNotExist(err) {
			return path, nil
		}

		if err != nil {
			return "", fmt.Errorf("stat %s: %w", path, err)
		}
	}
}

// resolveSession picks the profile type when it is empty and returns the
// startedAt of the matching non-idle session. After this returns
// successfully there is a matching session in sessions.
func resolveSession(sessions []sessionInfo, profType, target string) (
	string, int64, error) {
	if profType != "" {
		for _, s := range sessions {
			if s.Type == profType && s.State != stateIdle {
				return profType, s.StartedAt, nil
			}
		}

		//nolint:err113 // message carries both type and target.
		return "", 0, fmt.Errorf("no %s profiling session on %s",
			profType, target)
	}

	var active []sessionInfo

	for _, s := range sessions {
		if s.State != stateIdle {
			active = append(active, s)
		}
	}

	if len(active) == 0 {
		//nolint:err113 // message carries target.
		return "", 0, fmt.Errorf("no profiling session on %s", target)
	}

	if len(active) > 1 {
		return "", 0, errMultipleSessions
	}

	return active[0].Type, active[0].StartedAt, nil
}

func newStopCmd(services sdk.Services) *cobra.Command {
	var (
		conn       connFlags
		profType   string
		outputPath string
	)

	cmd := &cobra.Command{
		Use:   "stop (URI | APP:INSTANCE)",
		Short: "Stop the profiling session and fetch the profile",
		Args:  cobra.ExactArgs(1),
	}

	conn.bind(cmd)
	cmd.Flags().StringVar(&profType, "type", "",
		"profile type (optional if a single session is active)")
	cmd.Flags().StringVar(&outputPath, "output", "",
		"local path for the profile; \"-\" writes raw bytes to stdout")

	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if profType != "" && profType != profTypeCPU &&
			profType != profTypeMemory {
			return sdk.Usagef("--type must be cpu or memory")
		}

		// Reject an existing-directory --output before connecting.
		if outputPath != "" && outputPath != "-" {
			st, statErr := os.Stat(outputPath)
			if statErr == nil && st.IsDir() {
				return sdk.Usagef("--output: %s is a directory", outputPath)
			}
		}

		instance, err := conn.connect(cmd.Context(), services, args[0])
		if err != nil {
			return err
		}

		defer func() { _ = instance.Close() }()

		// checkCapabilities provides Name for the default filename on URI targets.
		caps, err := checkCapabilities(instance)
		if err != nil {
			return err
		}

		sessions, err := statusSessions(instance)
		if err != nil {
			return err
		}

		// Runtime errors ("no session", "multiple sessions") are not usage errors:
		// arguments are valid, the instance state just does not permit the op.
		// Use fmt.Errorf (exit 1), not sdk.Usagef.
		profType, startedAt, err := resolveSession(sessions, profType, args[0])
		if err != nil {
			return err
		}

		// --output -: raw bytes to stdout, progress to stderr. Fetch errors leave
		// the session on the instance so a retry fetches it again. Partial output
		// on mid-stream failure is intrinsic to an unseekable sink.
		if outputPath == "-" {
			result, fetchErr := stopFetch(cmd.Context(), instance, profType,
				cmd.OutOrStdout())
			if fetchErr != nil {
				return fetchErr
			}

			stopCommit(instance, profType, result.Path, cmd.ErrOrStderr())

			elapsed := time.Duration(result.ElapsedSeconds) * time.Second

			_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
				"%s profiling stopped after %s\n", profType, elapsed)
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
				"profile written to stdout (%s)\n", formatSize(result.Size))

			if result.StoppedBy == stoppedByError && result.ErrorMsg != "" {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
					"profiling failed: %s\n", result.ErrorMsg)
			}

			return nil
		}

		if outputPath == "" {
			var instanceName string

			if connect.IsCredentialsURI(args[0]) || connect.IsBaseURI(args[0]) {
				instanceName = caps.Name
			}

			outputPath, err = defaultProfilePath(args[0], profType,
				instanceName, startedAt)
			if err != nil {
				return err
			}
		}

		var result stopResult

		err = localProfileWriter(outputPath,
			func(w io.Writer) error {
				var fetchErr error

				result, fetchErr = stopFetch(cmd.Context(), instance,
					profType, w)

				return fetchErr
			},
			func() {
				stopCommit(instance, profType, result.Path, cmd.ErrOrStderr())
			},
		)
		if err != nil {
			return err
		}

		elapsed := time.Duration(result.ElapsedSeconds) * time.Second

		_, _ = fmt.Fprintf(cmd.OutOrStdout(),
			"%s profiling stopped after %s\n", profType, elapsed)

		if result.StoppedBy == stoppedByError && result.ErrorMsg != "" {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(),
				"profile written: %s (%s) (profiling failed: %s)\n",
				outputPath, formatSize(result.Size), result.ErrorMsg)
		} else {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(),
				"profile written: %s (%s)\n",
				outputPath, formatSize(result.Size))
		}

		return nil
	}

	return cmd
}
