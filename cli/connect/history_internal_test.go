package connect

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConsoleHistoryPath(t *testing.T) {
	for _, test := range []struct {
		name string
		home string
		xdg  string
		dirs []string
		file string
		want string
	}{
		{"legacy first", "home", "xdg", []string{"xdg/tarantool"},
			"home/.tarantool_history", "home"},
		{"existing XDG", "home", "xdg", []string{"xdg/tarantool", "home/.local/state/tarantool"},
			"", "xdg/tarantool"},
		{"existing default", "home", "xdg", []string{"home/.local/state/tarantool"},
			"", "home/.local/state/tarantool"},
		{"fresh XDG", "home", "xdg", nil, "", "xdg/tarantool"},
		{"empty XDG", "home", "", nil, "", "home/.local/state/tarantool"},
		{"blocked XDG", "home", "xdg", nil, "xdg", "home/.local/state/tarantool"},
		{"XDG alone", "", "xdg", nil, "", "xdg/tarantool"},
		{"no state directory", "", "", nil, "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			path := func(name string) string {
				if name == "" {
					return ""
				}

				return filepath.Join(root, name)
			}
			t.Setenv("HOME", path(test.home))
			t.Setenv("XDG_STATE_HOME", path(test.xdg))

			for _, dir := range test.dirs {
				require.NoError(t, os.MkdirAll(path(dir), 0o700))
			}

			if test.file != "" {
				file := path(test.file)
				require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o700))
				require.NoError(t, os.WriteFile(file, []byte("return 1\n"), 0o600))
			}

			console, err := newConsole(echoConn{}, ConnectCtx{}, "", "test")
			require.NoError(t, err)
			t.Cleanup(console.Close)
			require.NotNil(t, console.history)

			if test.want == "" {
				require.Empty(t, console.history.filepath)
				console.recordCommand("return 1")
				require.Equal(t, []string{"return 1"}, console.history.commands)

				return
			}

			want := filepath.Join(path(test.want), HistoryFileName)
			require.Equal(t, want, console.history.filepath)
			require.DirExists(t, path(test.want))
		})
	}
}

func TestParseHistoryCells(t *testing.T) {
	t.Run("actual", func(t *testing.T) {
		lines := []string{
			"#1685979611",
			"print(1)",
			"#1685979622",
			"print(2",
			")",
			"#1685979630",
			"#1685979645",
			"box.cfg{}",
		}
		commands, timestamps := parseHistoryCells(lines)
		assert.Equal(t, []string{"print(1)", "print(2\n)", "box.cfg{}"}, commands)
		assert.Equal(t, []int64{1685979611, 1685979622, 1685979645}, timestamps)
	})

	t.Run("# in command", func(t *testing.T) {
		lines := []string{
			"#1111111111",
			"a={1,2,",
			"3}",
			"#2222222222",
			"#3333333333",
			"for i=0,",
			"#a",
			",1 do",
			"print(i)",
			"end",
			"#4444444444",
			"os.exit()",
		}
		commands, timestamps := parseHistoryCells(lines)
		assert.Equal(t,
			[]string{"a={1,2,\n3}", "for i=0,\n#a\n,1 do\nprint(i)\nend", "os.exit()"},
			commands)
		assert.Equal(t, []int64{1111111111, 3333333333, 4444444444}, timestamps)
	})

	t.Run("legacy", func(t *testing.T) {
		lines := []string{
			"a=3",
			"b=4",
			"print(a+b)",
			"box.cfg{}",
		}
		commands, timestamps := parseHistoryCells(lines)
		assert.Equal(t, []string{"a=3", "b=4", "print(a+b)", "box.cfg{}"}, commands)
		assert.Len(t, timestamps, 4)
	})
}

func TestHistoryAppendSkipsConsecutiveDuplicates(t *testing.T) {
	history := newCommandHistory("", 20)

	history.appendCommand("box.info()")
	history.appendCommand("box.slab.info()")
	history.appendCommand("box.slab.info()")
	history.appendCommand("box.slab.info()")
	history.appendCommand("box.info()")

	assert.Equal(t, []string{"box.info()", "box.slab.info()", "box.info()"}, history.commands)
	assert.Len(t, history.timestamps, 3)
}

func TestHistoryRecallCommands(t *testing.T) {
	history := newCommandHistory("", 20)

	// An existing file can contain both adjacent and non-adjacent repeats.
	history.commands = []string{"a", "b", "b", "a", "c", "a"}
	require.Equal(t, []string{"b", "c", "a"}, history.recallCommands())
	require.Equal(t, []string{"a", "b", "b", "a", "c", "a"}, history.commands)
}

func TestHistoryAppend(t *testing.T) {
	limit := 20

	history := newCommandHistory("", limit)

	for i := range limit {
		history.appendCommand(fmt.Sprintf("command%d", i))
		assert.Len(t, history.commands, i+1)
		assert.Len(t, history.timestamps, i+1)
	}

	for i := limit; i < 2*limit; i++ {
		history.appendCommand(fmt.Sprintf("command%d", i))
		assert.Len(t, history.commands, limit)
		assert.Len(t, history.timestamps, limit)
		assert.Equal(t, fmt.Sprintf("command%d", i+1-limit), history.commands[0])
	}
}
