package connect

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/tarantool/tt/sdk/log"
	terminal "golang.org/x/term"

	"github.com/tarantool/go-prompt"
	"github.com/tarantool/tt/sdk/formatter"
	"github.com/tarantool/tt/v3/cli/connect/internal/luabody"
	"github.com/tarantool/tt/v3/cli/connector"
	"github.com/tarantool/tt/v3/cli/exitcode"
)

const (
	HistoryFileName       = ".tarantool_history"
	suggestionReadTimeout = 3 * time.Second

	MaxLivePrefixIndent = 15
	MaxHistoryLines     = 10000
)

var (
	ControlLeftBytes  = []byte{0x1b, 0x62}
	ControlRightBytes = []byte{0x1b, 0x66}
)

// errInstanceGone reports a connection the instance closed in the middle of
// a request.
//
//nolint:staticcheck // The message is printed to the user as a sentence.
var errInstanceGone = errors.New(
	"Connection was closed. Probably instance process isn't running anymore")

// Console describes the console connected to the tarantool instance.
type Console struct {
	input string

	title string

	// Console settings.
	language   Language
	format     formatter.Format
	formatOpts formatter.Opts
	quit       bool

	history *commandHistory

	prefix            string
	livePrefixEnabled bool
	livePrefix        string
	livePrefixFunc    func() (string, bool)

	conn connector.Connector

	executor   func(in string)
	completer  func(in prompt.Document) []prompt.Suggest
	validators map[Language]ValidateCloser
	delimiter  string

	prompt *prompt.Prompt
}

// genConsoleTitle generates console title string.
func genConsoleTitle(connOpts connector.ConnectOpts, connCtx ConnectCtx) string {
	if connCtx.ConnectTarget != "" {
		return connCtx.ConnectTarget
	}

	return connOpts.Address
}

// NewConsole creates a new console connected to the tarantool instance.
func NewConsole(connOpts connector.ConnectOpts, connectCtx ConnectCtx, title string) (*Console,
	error,
) {
	// Connect to specified address.
	conn, err := connector.Connect(connOpts)
	if err != nil {
		return nil, fmt.Errorf("failed to connect: %w", err)
	}

	console, err := newConsole(conn, connectCtx, title, genConsoleTitle(connOpts, connectCtx))
	if err != nil {
		_ = conn.Close()

		return nil, err
	}

	return console, nil
}

// newConsole creates a new console of the connection conn, titled title or,
// with no title, defaultTitle.
func newConsole(conn connector.Connector, connectCtx ConnectCtx, title, defaultTitle string) (
	*Console, error,
) {
	console := &Console{
		input:    "",
		title:    title,
		language: connectCtx.Language,
		format:   connectCtx.Format,
		formatOpts: formatter.Opts{
			Graphics:       true,
			ColumnWidthMax: 0,
			TableDialect:   formatter.DefaultTableDialect,
		},
		quit:              false,
		history:           nil,
		prefix:            "",
		livePrefixEnabled: false,
		livePrefix:        "",
		livePrefixFunc:    nil,
		conn:              conn,
		executor:          nil,
		completer:         nil,
		validators:        nil,
		delimiter:         "",
		prompt:            nil,
	}

	var err error

	// Initialize console history.
	console.history, err = newCommandHistory(HistoryFileName, MaxHistoryLines)
	if err == nil {
		// Load Tarantool console history from file.
		err = console.history.load()
		if err != nil {
			log.Debugf("Failed to load Tarantool console history: %s", err)
		}
	} else {
		log.Debugf("Failed to initialize console history: %s", err)
	}

	// Change a language.
	if connectCtx.Language != DefaultLanguage {
		err = ChangeLanguage(console.conn, connectCtx.Language)
		if err != nil {
			return nil, fmt.Errorf("unable to change a language: %w", err)
		}
	}

	// Initialize user commands executor.
	console.executor, err = getExecutor(console, connectCtx)
	if err != nil {
		return nil, fmt.Errorf("failed to init prompt: %w", err)
	}

	// Initialize commands completer.
	console.completer = getCompleter(console, connectCtx)

	// Initialize syntax checkers.
	luaValidator := NewLuaValidator()
	sqlValidator := NewSQLValidator()

	console.validators = make(map[Language]ValidateCloser)
	console.validators[DefaultLanguage] = luaValidator
	console.validators[LuaLanguage] = luaValidator
	console.validators[SQLLanguage] = sqlValidator

	// Set title and prompt prefix.
	setTitle(console, defaultTitle)
	setPrefix(console)

	return console, nil
}

// Run starts console.
func (console *Console) Run() error {
	if !terminal.IsTerminal(syscall.Stdin) {
		log.Debugf("Found piped input")

		pipedInputScanner := bufio.NewScanner(os.Stdin)
		for pipedInputScanner.Scan() {
			line := pipedInputScanner.Text()
			console.executor(line)
		}

		return nil
	} else {
		log.Infof("Connected to %s\n", console.title)
	}

	// Get options for Prompt instance.
	options := getPromptOptions(console)

	// Create Prompt instance.
	console.prompt = prompt.New(
		console.executor,
		console.completer,
		options...,
	)

	console.prompt.Run()

	return nil
}

// Close frees up resources used by the console.
func (console *Console) Close() {
	for _, v := range console.validators {
		_ = v.Close()
	}

	console.validators = nil
	if console.conn != nil {
		_ = console.conn.Close()
	}
}

// printPush prints a value pushed by box.session.push() as YAML.
func printPush(out io.Writer, pushedData any) {
	encodedData, err := formatter.EncodeYAML(pushedData)
	if err != nil {
		log.Warnf("Failed to encode pushed data: %s", err)

		return
	}

	_, _ = fmt.Fprintf(out, "%s\n", encodedData)
}

func (console *Console) recordCommand(command string) {
	history := console.history
	refresh := console.prompt != nil && history != nil &&
		(len(history.commands) == history.maxCommands || slices.Contains(history.commands, command))

	if history != nil && history.appendCommand(command) {
		err := history.writeToFile()
		if err != nil {
			log.Debug(err.Error())
		}
	}

	if console.prompt == nil {
		return
	}

	var err error

	if refresh {
		// Even an immediate repeat must reset the history cursor after Enter.
		err = prompt.OptionHistory(history.recallCommands())(console.prompt)
	} else {
		err = console.prompt.PushToHistory(command)
	}

	if err != nil {
		log.Debug(err.Error())
	}
}

// getExecutor returns command executor.
func getExecutor(console *Console, connectCtx ConnectCtx) (func(string), error) {
	commandsExecutor := newCmdExecutor()

	evalBody, err := luabody.GetEvalFuncBody(connectCtx.Evaler)
	if err != nil {
		return nil, err
	}

	// The executor is a go-prompt callback: it has no caller to return an
	// error to, so the ways out of the console end the process here, through
	// the same exit path the root takes.
	executor := func(line string) {
		if console.input == "" {
			if commandsExecutor.Execute(console, line) {
				if console.quit {
					console.Close()
					log.Infof("Quit from the console")
					exitcode.Exit(nil)
				}

				return
			}
		}

		var completed bool

		validator := console.validators[console.language]

		console.input, completed = AddStmtPart(console.input, line, console.delimiter, validator)

		if !completed {
			console.livePrefixEnabled = true
			return
		}

		console.recordCommand(strings.TrimSpace(console.input))

		var results []string

		needMetaInfo := console.format == formatter.TableFormat ||
			console.format == formatter.TTableFormat
		args := []any{
			console.input, console.language == SQLLanguage,
			needMetaInfo,
		}
		opts := connector.RequestOpts{
			PushCallback: func(pushedData any) {
				printPush(os.Stdout, pushedData)
			},
			ReadTimeout: 0,
			ResData:     &results,
		}

		var data string

		_, err := console.conn.Eval(evalBody, args, opts)

		switch {
		case err != nil:
			if errors.Is(err, io.EOF) {
				// We need to call 'console.Close()' here because in some cases (e.g 'os.exit()')
				// it won't be called from 'defer console.Close' in 'connect.runConsole()'.
				console.Close()
				exitcode.Exit(errInstanceGone)
			} else {
				//nolint:staticcheck // Integration tests match this capitalized message.
				exitcode.Exit(fmt.Errorf("Failed to execute command: %w", err))
			}
		case len(results) == 0:
			console.Close()
			log.Infof("Connection closed")
			exitcode.Exit(nil)
		default:
			data = results[0]
		}

		output, err := formatter.MakeOutput(console.format, data, console.formatOpts)
		if err != nil {
			log.Errorf("Unable to format output: %s", err)
			log.Infof("Source YAML:\n%s", data)
		} else {
			_, _ = fmt.Fprint(os.Stdout, output)
		}

		console.input = ""
		console.livePrefixEnabled = false
	}

	signallerExecutor := func(line string) {
		// Signal handler.
		handleSignals := func(console *Console, stop chan struct{}) {
			sig := make(chan os.Signal, 1)
			signal.Notify(sig, syscall.SIGINT, syscall.SIGQUIT)

			select {
			case <-stop:
				return
			case <-sig:
				console.Close()
				exitcode.Exit(nil)
			}
		}

		stop := make(chan struct{})
		go handleSignals(console, stop)

		executor(line)

		stop <- struct{}{}
	}

	return signallerExecutor, nil
}

func getCompleter(console *Console, connectCtx ConnectCtx) prompt.Completer {
	if len(connectCtx.Evaler) != 0 {
		return func(prompt.Document) []prompt.Suggest {
			return nil
		}
	}

	commandsExecutor := newCmdExecutor()

	completer := func(doc prompt.Document) []prompt.Suggest {
		if len(doc.Text) == 0 {
			return nil
		}

		// A backslash command is the console's, whatever the language, as
		// long as it starts a statement (getExecutor).
		if console.input == "" {
			word := doc.GetWordBeforeCursorUntilSeparator(tarantoolWordSeparators)

			suggestions, ok := commandsExecutor.Complete(doc.TextBeforeCursor(), word)
			if ok {
				return suggestions
			}
		}

		if console.language == SQLLanguage {
			// Tarantool does not implements auto-completion for SQL:
			// https://github.com/tarantool/tarantool/issues/2304
			return nil
		}

		lastWordStart := doc.FindStartOfPreviousWordUntilSeparator(tarantoolWordSeparators)
		lastWord := doc.Text[lastWordStart:]

		if len(lastWord) == 0 {
			return nil
		}

		var suggestionsTexts []string

		args := []any{lastWord, len(lastWord)}
		opts := connector.RequestOpts{
			PushCallback: nil,
			ReadTimeout:  suggestionReadTimeout,
			ResData:      &suggestionsTexts,
		}

		_, err := console.conn.Eval(luabody.GetSuggestionsFuncBody(), args, opts)
		if err != nil {
			return nil
		}

		// The instance gives the common start of its completions too, which
		// is the word itself when they share no more than it.
		suggestionsTexts = slices.DeleteFunc(suggestionsTexts, func(text string) bool {
			return text == lastWord
		})

		slices.Sort(suggestionsTexts)

		suggestionsTexts = slices.Compact(suggestionsTexts)
		if len(suggestionsTexts) == 0 {
			return nil
		}

		suggestions := make([]prompt.Suggest, len(suggestionsTexts))
		for i, suggestionText := range suggestionsTexts {
			suggestions[i] = prompt.Suggest{
				Text: suggestionText,
			}
		}

		return suggestions
	}

	return completer
}

func setTitle(console *Console, title string) {
	if console.title != "" {
		return
	} else {
		console.title = title
	}
}

func setPrefix(console *Console) {
	console.prefix = console.title + "> "

	livePrefixIndent := min(len(console.title), MaxLivePrefixIndent)

	console.livePrefix = strings.Repeat(" ", livePrefixIndent) + "> "

	console.livePrefixFunc = func() (string, bool) {
		return console.livePrefix, console.livePrefixEnabled
	}
}

func getPromptOptions(console *Console) []prompt.Option {
	options := []prompt.Option{
		prompt.OptionTitle(console.title),
		prompt.OptionPrefix(console.prefix),
		prompt.OptionLivePrefix(console.livePrefixFunc),

		prompt.OptionSuggestionBGColor(prompt.DarkGray),
		prompt.OptionPreviewSuggestionTextColor(prompt.DefaultColor),

		prompt.OptionCompletionWordSeparator(tarantoolWordSeparators),

		prompt.OptionAddASCIICodeBind(
			// Move to one word left.
			prompt.ASCIICodeBind{
				ASCIICode: ControlLeftBytes,
				Fn:        prompt.GoLeftWord,
			},
			// Move to one word right.
			prompt.ASCIICodeBind{
				ASCIICode: ControlRightBytes,
				Fn:        prompt.GoRightWord,
			},
		),
		// Interrupt current unfinished expression.
		prompt.OptionAddKeyBind(
			prompt.KeyBind{
				Key: prompt.ControlC,
				Fn: func(buf *prompt.Buffer) {
					console.input = ""
					console.livePrefixEnabled = false
					_, _ = fmt.Fprintln(os.Stdout, "^C")
				},
			},
		),

		prompt.OptionDisableAutoHistory(),
		prompt.OptionReverseSearch(),

		// A pasted line runs as a typed one does, a multi-line paste line by
		// line, the way the console of Tarantool takes it.
		prompt.OptionExecutePastedLines(),
		prompt.OptionBracketedPaste(),
	}

	if console.history != nil {
		options = append(options, prompt.OptionHistory(console.history.recallCommands()))
	}

	return options
}
