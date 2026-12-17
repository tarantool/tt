package connect

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tarantool/tt/v3/cli/util"
)

const historyFileMode = 0o640

// commandHistory stores console command history.
type commandHistory struct {
	filepath    string
	commands    []string
	timestamps  []int64
	maxCommands int
}

// parseHistoryCells extracts timestamps and commands from history lines.
// If format doesn't contain timestamps, it sets the current timestamp
// for each command.
func parseHistoryCells(
	lines []string,
) ([]string, []int64) {
	var (
		commands   []string
		timestamps []int64
	)

	timestampRegex := regexp.MustCompile(`^#\d+$`)

	// startPos is the first position of a timestamp.
	startPos := -1

	for i, line := range lines {
		if timestampRegex.MatchString(line) {
			startPos = i
			break
		}
	}

	timestamps = make([]int64, 0)

	if startPos == -1 {
		// Read one line per command.
		// Set the current timestamp for each command.
		commands = lines

		timestamp := time.Now().Unix()

		for range lines {
			timestamps = append(timestamps, timestamp)
		}

		return commands, timestamps
	}

	commands = make([]string, 0)

	for startPos < len(lines) {
		nextPos := startPos + 1

		// Move pointer to the next timestamp.
		for nextPos < len(lines) && !timestampRegex.MatchString(lines[nextPos]) {
			nextPos++
		}

		// Extract the current timestamp.
		timestamp, err := strconv.ParseInt(lines[startPos][1:], 10, 0)

		if nextPos != startPos+1 && err == nil {
			timestamps = append(timestamps, timestamp)
			commands = append(commands, strings.Join(lines[startPos+1:nextPos], "\n"))
		}

		startPos = nextPos
	}

	return commands, timestamps
}

// load loads console history from the history file.
func (history *commandHistory) load() error {
	rawLines, err := util.GetLastNLines(history.filepath, history.maxCommands)
	if err != nil {
		return err
	}

	history.commands, history.timestamps = parseHistoryCells(rawLines)

	return nil
}

// recallCommands keeps only the last use of each command for Up and Ctrl-R.
// The file and \history keep the order of execution.
func (history *commandHistory) recallCommands() []string {
	seen := make(map[string]bool, len(history.commands))
	commands := make([]string, 0, len(history.commands))

	for _, command := range slices.Backward(history.commands) {
		if !seen[command] {
			commands = append(commands, command)
			seen[command] = true
		}
	}

	slices.Reverse(commands)

	return commands
}

// appendCommand appends new command to the history. It returns false and
// does nothing if the command repeats the last one, as the built-in console does.
func (history *commandHistory) appendCommand(command string) bool {
	if len(history.commands) > 0 && history.commands[len(history.commands)-1] == command {
		return false
	}

	history.commands = append(history.commands, command)
	history.timestamps = append(history.timestamps, time.Now().Unix())

	if len(history.commands) > history.maxCommands {
		history.commands = history.commands[1:]
		history.timestamps = history.timestamps[1:]
	}

	return true
}

// writeToFile writes console history to the file.
func (history *commandHistory) writeToFile() error {
	historyContent := bytes.Buffer{}
	for i, command := range history.commands {
		fmt.Fprintf(&historyContent, "#%d\n%s\n", history.timestamps[i], command)
	}

	err := os.WriteFile(history.filepath, historyContent.Bytes(), historyFileMode)
	if err != nil {
		return fmt.Errorf("failed to write to history file: %w", err)
	}

	return nil
}

// newCommandHistory returns new commandHistory instance.
func newCommandHistory(historyFileName string, maxCommands int) (*commandHistory, error) {
	homeDir, err := util.GetHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	history := commandHistory{
		filepath:    filepath.Join(homeDir, historyFileName),
		commands:    nil,
		timestamps:  nil,
		maxCommands: maxCommands,
	}

	return &history, nil
}
