package perf

import (
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/tarantool/tt/sdk"
	"github.com/tarantool/tt/sdk/output"
)

const (
	// tabPadding is the number of spaces between status table columns.
	tabPadding = 2
	// errorMaxRunes truncates the ERROR column in the human table; the
	// full message is available in -o json|yaml.
	errorMaxRunes = 60
)

// statusResult is the result of tt perf status.
type statusResult struct {
	Sessions []sessionInfo `json:"sessions" yaml:"sessions"`
}

// formatLimit turns a millisecond limit into a short human form: "1h", "10m", "30s".
func formatLimit(ms int64) string {
	if ms <= 0 {
		return "-"
	}

	duration := time.Duration(ms) * time.Millisecond
	switch {
	case duration%time.Hour == 0:
		return fmt.Sprintf("%dh", int(duration/time.Hour))
	case duration%time.Minute == 0:
		return fmt.Sprintf("%dm", int(duration/time.Minute))
	default:
		return duration.String()
	}
}

// formatSize turns a byte count into a human-readable form: "8.0 MiB", "1.2 GiB".
func formatSize(size int64) string {
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)

	if size <= 0 {
		return "0 B"
	}

	switch {
	case size >= gib:
		return fmt.Sprintf("%.1f GiB", float64(size)/float64(gib))
	case size >= mib:
		return fmt.Sprintf("%.1f MiB", float64(size)/float64(mib))
	case size >= kib:
		return fmt.Sprintf("%.1f KiB", float64(size)/float64(kib))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

// truncateError shortens an error message to at most maxLen runes.
func truncateError(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}

	return string(runes[:maxLen-1]) + "…"
}

// Human prints the status table. Extends the spec's example with
// STOPPED BY ("stop"|"limit"|"size"|"error") and ERROR columns.
// Idle types are shown as "idle" with "-" everywhere.
func (r statusResult) Human(w io.Writer) error {
	writer := tabwriter.NewWriter(w, 0, 0, tabPadding, ' ', 0)

	_, _ = fmt.Fprintln(writer,
		"TYPE\tSTATE\tSINCE\tLIMIT\tSIZE\tSAMPLES\tSTARTED BY\tSTOPPED BY\tERROR")

	for _, session := range r.Sessions {
		if session.State == stateIdle {
			_, _ = fmt.Fprintf(writer,
				"%s\tidle\t-\t-\t-\t-\t-\t-\t-\n", session.Type)

			continue
		}

		since := time.Duration(session.ElapsedSeconds) * time.Second

		limitStr := "-"
		if session.MaxDuration > 0 {
			limitStr = formatLimit(session.MaxDuration)
		}

		sizeStr := "-"
		if session.Size > 0 {
			sizeStr = formatSize(session.Size)
		}

		samplesStr := "-"
		if session.Type == profTypeCPU && session.State == "recording" {
			samplesStr = strconv.FormatInt(session.Samples, 10)
		}

		stoppedByStr := "-"
		if session.StoppedBy != "" {
			stoppedByStr = session.StoppedBy
		}

		errorStr := "-"
		if session.Error != "" {
			errorStr = truncateError(session.Error, errorMaxRunes)
		}

		_, _ = fmt.Fprintf(writer, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			session.Type, session.State, since,
			limitStr, sizeStr, samplesStr, session.StartedBy,
			stoppedByStr, errorStr)
	}

	err := writer.Flush()
	if err != nil {
		return fmt.Errorf("flush status table: %w", err)
	}

	return nil
}

func newStatusCmd(services sdk.Services) *cobra.Command {
	var conn connFlags

	cmd := &cobra.Command{
		Use:   "status (URI | APP:INSTANCE)",
		Short: "Show profiling sessions on the instance",
		Args:  cobra.ExactArgs(1),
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

		sessions, err := statusSessions(instance)
		if err != nil {
			return err
		}

		printer, err := services.Streams().Printer(format.Format())
		if err != nil {
			return err
		}

		return printer.Emit(statusResult{Sessions: sessions})
	}

	return cmd
}
