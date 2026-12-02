package core

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tarantool/tt/sdk/v3"
	"github.com/tarantool/tt/sdk/v3/log"
	"github.com/tarantool/tt/sdk/v3/output"
	"github.com/tarantool/tt/v3/cli/cmd"
	"github.com/tarantool/tt/v3/cli/logging"
	"github.com/tarantool/tt/v3/cli/manifest/run"
)

// restoreProcess puts back, when the test ends, the process state a test of
// the core replaces: the CmdCtx and the process logger.
func restoreProcess(t *testing.T) {
	t.Helper()

	ctx := cmd.GetCmdCtxPtr()
	previousCtx, previousLogger := *ctx, slog.Default()

	t.Cleanup(func() {
		*ctx = previousCtx

		slog.SetDefault(previousLogger)
	})
}

// readyServices returns the Services of the module "m", ready, reading stdin
// from input and writing to out and errOut.
func readyServices(input io.Reader, out, errOut io.Writer) *services {
	ready := &atomic.Bool{}
	ready.Store(true)

	svc := newServices("m", ready)

	svc.streams = output.Streams{In: input, Out: out, Err: errOut}

	return svc
}

// TestServicesReadiness checks that only Log works before tt is configured.
func TestServicesReadiness(t *testing.T) {
	t.Parallel()

	ready := &atomic.Bool{}
	svc := newServices("early", ready)

	assert.NotNil(t, svc.Log())

	for method, call := range map[string]func(){
		"Tarantool": func() { _, _ = svc.Tarantool() },
		"Integrity": func() { svc.Integrity() },
		"Project":   func() { svc.Project() },
		"Rocks":     func() { svc.Rocks() },
		"Confirm":   func() { _, _ = svc.Confirm("?", true) },
		"Streams":   func() { svc.Streams() },
		"ClusterConfig": func() {
			_, _ = svc.ClusterConfig(t.Context(), sdk.FileSource("config.yaml"))
		},
		"Connect": func() {
			_, _ = svc.Connect(t.Context(), "app:inst", sdk.ConnectOptions{})
		},
		"LocalInstances": func() {
			_, _ = svc.LocalInstances(t.Context(), nil, sdk.AppLookup{})
		},
		"Exit": func() { svc.Exit(nil) },
	} {
		assert.PanicsWithValue(t, `module "early" used Services.`+method+
			` before tt was configured; use it in a command's hooks, not in the constructor`,
			call, method)
	}

	ready.Store(true)
	assert.NotPanics(t, func() { svc.Streams() })
}

// TestServicesLog checks that a module's logger is the process logger with
// the module's name, spinner included.
//
//nolint:paralleltest // Replaces the process logger.
func TestServicesLog(t *testing.T) {
	restoreProcess(t)

	var written bytes.Buffer

	require.NoError(t, logging.Setup(logging.Options{
		Level:      slog.LevelInfo,
		Format:     logging.FormatText,
		Writer:     &written,
		Redactor:   nil,
		IsTerminal: func(io.Writer) bool { return true },
		LookupEnv: func(key string) (string, bool) {
			switch key {
			case "TERM":
				return "xterm", true
			case "NO_COLOR":
				return "1", true
			default:
				return "", false
			}
		},
	}))

	svc := newServices("demo", &atomic.Bool{})

	stop := log.SpinnerOf(svc.Log(), "spinning")
	stop()
	assert.Contains(t, written.String(), "spinning", "the spinner draws on the terminal")

	written.Reset()
	svc.Log().Info("hello")
	assert.Contains(t, written.String(), "hello")
	assert.Contains(t, written.String(), "module=demo")
}

// useSystemEnv is the variable that makes a project run on the tarantool from
// PATH, spelled out because it is the public name.
const useSystemEnv = "TT_USE_SYSTEM_TARANTOOL"

// writeTarantool writes a fake tarantool at path whose --version prints
// banner.
func writeTarantool(t *testing.T, path, banner string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))

	script := "#!/bin/sh\nprintf '" + banner + "\\nTarget: test\\n'\n"
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
}

// TestServicesTarantool checks that Tarantool prefers the tarantool the
// project selects, falls back to the one on PATH and reports its version and
// edition.
//
//nolint:paralleltest // Changes the directory and the environment.
func TestServicesTarantool(t *testing.T) {
	restoreProcess(t)

	project := t.TempDir()
	t.Chdir(project)
	t.Setenv(useSystemEnv, "")

	pathDir := t.TempDir()
	t.Setenv("PATH", pathDir)

	environment := filepath.Join(pathDir, "tarantool")
	writeTarantool(t, environment, "Tarantool 3.9.0-0-gabcdef1")

	// The project selects an installation the way tt binary and a with-deps
	// tt package install do.
	bundled := filepath.Join(project, ".tarantool", "versions", "tarantool-ee",
		"tarantool-ee_3.2.1-12-g1a2b3c4-r579", "tarantool")
	writeTarantool(t, bundled, "Tarantool Enterprise 3.2.1-12-g1a2b3c4-r579")

	link := filepath.Join(project, ".tarantool", "bin", "tarantool")
	require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
	require.NoError(t, os.Symlink(bundled, link))

	svc := readyServices(strings.NewReader(""), io.Discard, io.Discard)

	check := func(wantPath string, want sdk.TarantoolVersion) {
		t.Helper()

		got, err := svc.Tarantool()
		require.NoError(t, err)

		resolved, err := filepath.EvalSymlinks(got.Path())
		require.NoError(t, err)

		wantResolved, err := filepath.EvalSymlinks(wantPath)
		require.NoError(t, err)
		assert.Equal(t, wantResolved, resolved)

		version, err := got.Version()
		require.NoError(t, err)
		assert.Equal(t, want, version)
	}

	bundledVersion := sdk.TarantoolVersion{
		Major: 3, Minor: 2, Patch: 1, Commits: 12, Hash: "1a2b3c4", Revision: 579,
		Edition: sdk.EditionEE, Raw: "3.2.1-12-g1a2b3c4-r579",
	}
	environmentVersion := sdk.TarantoolVersion{
		Major: 3, Minor: 9, Patch: 0, Hash: "abcdef1",
		Edition: sdk.EditionCE, Raw: "3.9.0-0-gabcdef1",
	}

	check(bundled, bundledVersion)

	// From a subdirectory of the project, the project's tarantool still, as
	// tt run takes it.
	require.NoError(t, os.WriteFile(filepath.Join(project, "app.manifest.toml"),
		[]byte("manifest_version = '0.1'\n"), 0o644))

	sub := filepath.Join(project, "app")
	require.NoError(t, os.MkdirAll(sub, 0o755))
	t.Chdir(sub)
	check(bundled, bundledVersion)
	t.Chdir(project)

	t.Setenv(useSystemEnv, "1")
	check(environment, environmentVersion)
	t.Setenv(useSystemEnv, "")

	require.NoError(t, os.Remove(link))
	check(environment, environmentVersion)

	require.NoError(t, os.Remove(environment))

	_, err := svc.Tarantool()
	require.ErrorIs(t, err, sdk.ErrNotFound)
	require.ErrorIs(t, err, run.ErrNoTarantool)
}

// TestServicesConfirm checks the prompt, the answers it takes and
// --no-prompt.
//
//nolint:paralleltest // Changes the CmdCtx.
func TestServicesConfirm(t *testing.T) {
	restoreProcess(t)

	var prompts bytes.Buffer

	svc := readyServices(strings.NewReader("maybe\nYES\nn\nrest"), io.Discard, &prompts)

	answer, err := svc.Confirm("Go on?", false)
	require.NoError(t, err)
	assert.True(t, answer)
	assert.Equal(t, "Go on? [y/n]: Go on? [y/n]: ", prompts.String())

	answer, err = svc.Confirm("Again?", true)
	require.NoError(t, err)
	assert.False(t, answer)

	rest, err := io.ReadAll(svc.streams.In)
	require.NoError(t, err)
	assert.Equal(t, "rest", string(rest), "nothing past the answer is read")

	_, err = svc.Confirm("At the end?", true)
	require.ErrorIs(t, err, io.EOF)

	cmd.GetCmdCtxPtr().Cli.NoPrompt = true

	prompts.Reset()

	for _, fallback := range []bool{true, false} {
		answer, err = svc.Confirm("Skipped?", fallback)
		require.NoError(t, err)
		assert.Equal(t, fallback, answer)
	}

	assert.Empty(t, prompts.String())
}

// printedResult is what the printer of TestServicesStreams emits.
type printedResult struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Human renders the result for people.
func (r printedResult) Human(w io.Writer) error {
	_, err := fmt.Fprintf(w, "%s: %d\n", r.Name, r.Count)

	return err
}

// TestServicesStreams checks that the printers have the core's formats.
func TestServicesStreams(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	svc := readyServices(strings.NewReader(""), &out, io.Discard)

	printer, err := svc.Streams().Printer(output.FormatYAML)
	require.NoError(t, err)
	require.NoError(t, printer.Emit(printedResult{Name: "x", Count: 1}))
	assert.Equal(t, "name: x\ncount: 1\n", out.String())
	assert.False(t, printer.Terminal())

	_, err = svc.Streams().Printer("toml")
	require.ErrorIs(t, err, output.ErrUnknownFormat)

	assert.Same(t, &out, svc.Streams().IO().Out)
}

// fakeRepository knows files by path, with the contents it checked them
// with, as a repository does whose files were rewritten after the check.
type fakeRepository map[string]string

// errTampered is what fakeRepository refuses a file it does not have with.
var errTampered = errors.New("tampered")

// Read opens the file at path as it is on disk now, as the RSA repository
// returns the file it checked.
func (r fakeRepository) Read(path string) (io.ReadCloser, error) {
	if _, ok := r[path]; !ok {
		return nil, errTampered
	}

	return os.Open(path)
}

// ReadFile returns the contents path was checked with.
func (r fakeRepository) ReadFile(path string) ([]byte, error) {
	content, ok := r[path]
	if !ok {
		return nil, errTampered
	}

	return []byte(content), nil
}

// ValidateAll validates nothing.
func (fakeRepository) ValidateAll() error { return nil }

// TestServicesIntegrity checks that files are opened through the integrity
// repository tt was configured with, and that the reader holds the bytes the
// repository checked, not the file rewritten after the check.
//
//nolint:paralleltest // Changes the CmdCtx.
func TestServicesIntegrity(t *testing.T) {
	restoreProcess(t)

	dir := t.TempDir()
	good := filepath.Join(dir, "good")
	require.NoError(t, os.WriteFile(good, []byte("rewritten"), 0o644))

	cmd.GetCmdCtxPtr().Integrity.Repository = fakeRepository{good: "content"}

	svc := readyServices(strings.NewReader(""), io.Discard, io.Discard)

	file, err := svc.Integrity().Open(good)
	require.NoError(t, err)

	content, err := io.ReadAll(file)
	require.NoError(t, err)
	require.NoError(t, file.Close())
	assert.Equal(t, "content", string(content))

	_, err = svc.Integrity().Open(filepath.Join(dir, "bad"))
	require.ErrorIs(t, err, errTampered)
}

// TestServicesExit checks that Exit hands the error to the process's exit.
func TestServicesExit(t *testing.T) {
	t.Parallel()

	svc := readyServices(strings.NewReader(""), io.Discard, io.Discard)

	var exited []error

	svc.exit = func(err error) { exited = append(exited, err) }

	failure := sdk.WithCode(sdk.ExitPartial, errors.New("half done"))

	svc.Exit(failure)
	svc.Exit(nil)

	assert.Equal(t, []error{failure, nil}, exited)
}

// TestServicesClusterConfigFile checks a cluster configuration file that
// exists, one that does not and a source that names nothing.
func TestServicesClusterConfigFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	require.NoError(t, os.WriteFile(path, []byte(`
groups:
  g:
    replicasets:
      r:
        instances:
          i: {}
`), 0o600))

	svc := readyServices(strings.NewReader(""), io.Discard, io.Discard)

	cfg, err := svc.ClusterConfig(t.Context(), sdk.FileSource(path))
	require.NoError(t, err)
	assert.Equal(t, dir, cfg.Dir)

	names, err := sdk.Instances(cfg.Config)
	require.NoError(t, err)
	assert.Equal(t, []string{"i"}, names)

	_, err = svc.ClusterConfig(t.Context(), sdk.FileSource(filepath.Join(dir, "missing.yaml")))
	require.ErrorIs(t, err, sdk.ErrNotFound)
	require.ErrorContains(t, err, "missing.yaml")

	_, err = svc.ClusterConfig(t.Context(), sdk.ClusterSource{})
	require.ErrorIs(t, err, errNoSource)
	assert.NotErrorIs(t, err, sdk.ErrNotFound)
}
