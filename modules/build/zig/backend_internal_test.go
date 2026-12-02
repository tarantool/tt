package zig

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tarantool/tt/sdk/build/v3"
	"github.com/tarantool/tt/sdk/build/v3/buildtest"
)

// A build of zig says what it makes, names its programs, checks what it
// needs first, names what else an incremental build reads and downloads its
// packages ahead into a mirror.
var (
	_ build.Producer     = zigBuild{}
	_ build.ProgramNamer = zigBuild{}
	_ build.Preflighter  = zigBuild{}
	_ build.InputHasher  = zigBuild{}
	_ build.Vendorer     = zigBuild{}
)

// component is the component hello, in the directory hello, which wants
// nothing.
func component() build.Component {
	return build.Component{
		Name: "hello", Path: "hello", Namespace: "demo", Package: "", Wants: nil,
	}
}

// program is the component agent, in the directory agent, which wants
// programs only, as kind = "executable" of manifest_version 0.1 does.
func program() build.Component {
	return build.Component{
		Name: "agent", Path: "agent", Namespace: "", Package: "",
		Wants: []build.Result{build.Program},
	}
}

// block is a build block of the fields rest, static as asked.
func block(rest map[string]any, static bool) buildtest.Block {
	return buildtest.Block{
		Common:      build.Common{Cwd: "", Env: nil, Output: nil, Static: static},
		Incremental: false,
		Fields:      rest,
	}
}

// validate checks the block of rest for component and returns its build.
func validate(t *testing.T, component build.Component, rest map[string]any,
	static bool,
) zigBuild {
	t.Helper()

	bld, err := buildtest.Validate(Backend(), component, block(rest, static))
	require.NoError(t, err)

	checked, ok := bld.(zigBuild)
	require.True(t, ok, "%T", bld)

	return checked
}

// writeTool writes the shell script body as zig in dir. The script is
// written aside and copied with no fork in between, so that starting it is
// not refused while parallel tests start processes.
func writeTool(t *testing.T, dir, body string) {
	t.Helper()

	src := filepath.Join(t.TempDir(), zigTool)
	require.NoError(t, os.WriteFile(src, []byte("#!/bin/sh\n"+body), 0o600))
	require.NoError(t, os.Chmod(src, 0o700))
	require.NoError(t, build.CopyFile(filepath.Join(dir, zigTool), src))
}

// fakeZig writes a zig into the tools directory of harness. zig version
// prints FAKE_ZIG_VERSION, 0.17.1 when it is not set; zig build --help prints
// the options of a build.zig, with -Dtarget unless FAKE_NO_TARGET is set;
// zig build --fetch=all --system checks the packages of a mirror, and fails
// saying a package is not found when FAKE_MISSING is set; zig build
// --fetch=all without --system fetches into its --pkg-dir the packages
// answer-1.0.0-AAAA and num-1.0.0-BBBB, and leaves a temporary directory of
// a fetch there; zig build records its working directory and its arguments at
// <state>/zig.args and the arguments of every run, one run a line, at
// <state>/zig.runs, and installs into the prefix of its -p the modules
// hello.so, libplain.so and a/b.dylib and the program hello-client, saying so
// on stderr; but for zig version, it fails when FAKE_FAIL is set.
func fakeZig(t *testing.T, harness *buildtest.Harness) string {
	t.Helper()

	log := filepath.Join(harness.Context.Dirs.State, "zig")

	writeTool(t, harness.Context.Dirs.Tools, `if [ "$1" = version ]; then
	echo "${FAKE_ZIG_VERSION:-0.17.1}"
	exit 0
fi
[ -n "$FAKE_FAIL" ] && exit 1
printf '%s\n' "$*" >> "`+log+`.runs"
case " $* " in *" --system "*)
	if [ -n "$FAKE_MISSING" ]; then
		echo "error: package not found at 'mirror/num-1.0.0-BBBB'" >&2
		exit 1
	fi
	exit 0;;
*" --fetch=all "*)
	pkg=
	while [ $# -gt 0 ]; do
		[ "$1" = --pkg-dir ] && pkg=$2
		shift
	done
	mkdir -p "$pkg/answer-1.0.0-AAAA" "$pkg/num-1.0.0-BBBB/src" "$pkg/.tmp-0123"
	echo answer > "$pkg/answer-1.0.0-AAAA/build.zig.zon"
	echo num > "$pkg/num-1.0.0-BBBB/src/num.zig"
	ln -s src/num.zig "$pkg/num-1.0.0-BBBB/root.zig"
	echo partial > "$pkg/.tmp-0123/build.zig.zon"
	exit 0;;
*" --help "*)
	echo '  -Doptimize=[enum]            Prioritize performance, safety, or binary size'
	[ -z "$FAKE_NO_TARGET" ] &&
		echo '  -Dtarget=[string]            The CPU architecture, OS, and ABI to build for'
	exit 0;;
esac
printf '%s\n' "$PWD" "$@" > "`+log+`.args"
prefix=
while [ $# -gt 0 ]; do
	[ "$1" = -p ] && prefix=$2
	shift
done
mkdir -p "$prefix/lib/a" "$prefix/bin"
echo hello > "$prefix/lib/hello.so"
echo plain > "$prefix/lib/libplain.so"
echo ab > "$prefix/lib/a/b.dylib"
echo client > "$prefix/bin/hello-client"
echo 'installing' >&2
`)

	return log
}

// readLines reads the lines of the file at path.
func readLines(t *testing.T, path string) []string {
	t.Helper()

	data, err := os.ReadFile(path)
	require.NoError(t, err)

	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestValidate(t *testing.T) {
	t.Parallel()

	bld := validate(t, component(), map[string]any{
		"module":   "hello",
		"bin":      "hello-client",
		"steps":    []any{"install", "docs"},
		"optimize": "ReleaseFast",
		"options":  map[string]any{"verify-cabi": "true"},
	}, true)

	assert.Equal(t, zigBuild{
		config: Config{
			Module: "hello", Bin: "hello-client", Steps: []string{"install", "docs"},
			Optimize: "ReleaseFast", Options: map[string]string{"verify-cabi": "true"},
		},
		module: "hello", bin: "hello-client", static: true,
	}, bld)

	names, exhaustive := bld.Programs()
	assert.Equal(t, []string{"hello-client"}, names)
	assert.True(t, exhaustive)
	assert.Equal(t, []build.Result{build.Module, build.Program}, bld.Produces())
}

// TestWhatTheBlockBuilds checks that the fields of the block say what the
// build makes: module the module, bin the program, both of them both, and,
// for a component of the deprecated kind = "executable", neither the program
// named after the component.
func TestWhatTheBlockBuilds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		component build.Component
		rest      map[string]any
		module    string
		programs  []string
	}{
		{"module", component(), map[string]any{"module": "hello"}, "hello", nil},
		{"a dotted module", component(), map[string]any{"module": "a.b_c"}, "a.b_c", nil},
		{"bin", component(), map[string]any{"bin": "hello-client"}, "",
			[]string{"hello-client"}},
		{"both", component(), map[string]any{"module": "hello", "bin": "hello-client"},
			"hello", []string{"hello-client"}},
		{"neither for programs", program(), nil, "", []string{"agent"}},
		{"bin for programs", program(), map[string]any{"bin": "agentd"}, "",
			[]string{"agentd"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			bld := validate(t, test.component, test.rest, false)
			assert.Equal(t, test.module, bld.module)

			names, _ := bld.Programs()
			assert.Equal(t, test.programs, names)

			var results []build.Result

			if test.module != "" {
				results = append(results, build.Module)
			}

			if test.programs != nil {
				results = append(results, build.Program)
			}

			assert.Equal(t, results, bld.Produces())
		})
	}
}

func TestValidateErrors(t *testing.T) {
	t.Parallel()

	const moduleMsg = " is not a module name: names of a letter or _, then letters, digits " +
		"and _, joined by dots"

	tests := []struct {
		name      string
		component build.Component
		rest      map[string]any
		field     string
		msg       string
	}{
		{"neither module nor bin", component(), nil,
			"", "names neither module nor bin: the build is to name what it makes, " +
				"the module, the program or both"},
		{"a module of a digit", component(), map[string]any{"module": "1a"},
			"module", `"1a"` + moduleMsg},
		{"a module of an empty part", component(), map[string]any{"module": "a..b"},
			"module", `"a..b"` + moduleMsg},
		{"a module with a dash", component(), map[string]any{"module": "hello-zig"},
			"module", `"hello-zig"` + moduleMsg},
		{"a bin of a dot", component(), map[string]any{"bin": ".."},
			"bin", `".." is not a file name`},
		{"a bin with a slash", component(), map[string]any{"bin": "bin/agent"},
			"bin", `"bin/agent" is not a file name`},
		{"a step of an option", component(), map[string]any{
			"module": "hello", "steps": []any{"install", "-Dx=1"},
		}, "steps[1]", `"-Dx=1" is not a step name`},
		{"a step of two words", component(), map[string]any{
			"module": "hello", "steps": []any{"install docs"},
		}, "steps[0]", `"install docs" is not a step name`},
		{"an empty step", component(), map[string]any{
			"module": "hello", "steps": []any{""},
		}, "steps[0]", `"" is not a step name`},
		{"an unknown optimize", component(), map[string]any{
			"module": "hello", "optimize": "release",
		}, "optimize", `"release" is not Debug, ReleaseSafe, ReleaseFast or ReleaseSmall`},
		{"an option with =", component(), map[string]any{
			"module": "hello", "options": map[string]any{"a=b": "1"},
		}, "options", `"a=b" is not an option name`},
		{"an option of optimize", component(), map[string]any{
			"module": "hello", "options": map[string]any{"optimize": "Debug"},
		}, "options.optimize", "is the field optimize of the block"},
		{"module for programs", program(), map[string]any{"module": "a"},
			"", "the build makes a module, which the component does not want"},
		{"steps of a string", component(), map[string]any{
			"module": "hello", "steps": "install",
		}, "steps", "must be an array, not a string"},
		{"an option of a boolean", component(), map[string]any{
			"module": "hello", "options": map[string]any{"verify": true},
		}, "options.verify", "must be a string, not a boolean"},
		{"an unknown field", component(), map[string]any{"module": "hello", "profile": "dev"},
			"profile", "unknown field"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := buildtest.Validate(Backend(), test.component, block(test.rest, false))

			var fieldErr *build.FieldError

			require.ErrorAs(t, err, &fieldErr)
			assert.Equal(t, test.field, fieldErr.Field)
			assert.Equal(t, test.msg, fieldErr.Msg)
		})
	}
}

func TestBackend(t *testing.T) {
	t.Parallel()

	backend := Backend()

	assert.Equal(t, Name, backend.Name)
	assert.Equal(t, []build.Result{build.Module, build.Program}, backend.Produces)
	assert.False(t, backend.NoSourceLayout)
	assert.Equal(t, build.OutputNone, backend.OutputFrom)
	assert.Equal(t, []string{"/zig-out/", "/zig-pkg/"}, backend.Exclude)
	assert.True(t, backend.Incremental)
	assert.False(t, backend.Hook)
	assert.True(t, backend.Cross)

	fields, err := backend.Fields()
	require.NoError(t, err)
	assert.Equal(t, []string{"module", "bin", "steps", "optimize", "options"}, fields)

	// incremental = true is a field of the backend.
	_, err = buildtest.Validate(backend, component(), buildtest.Block{
		Common:      build.Common{Cwd: "", Env: nil, Output: nil, Static: false},
		Incremental: true,
		Fields:      map[string]any{"module": "hello"},
	})
	require.NoError(t, err)
}

func TestPreflight(t *testing.T) {
	t.Parallel()

	darwin := build.Target{OS: darwinOS, Arch: "arm64"}

	t.Run("a static program for darwin", func(t *testing.T) {
		t.Parallel()

		harness := buildtest.New(t, Backend(), component())
		writeTool(t, harness.Context.Dirs.Tools, "")

		harness.Context.Target = darwin

		err := validate(t, component(), map[string]any{"bin": "hello-client"}, true).
			Preflight(t.Context(), harness.Context)
		require.ErrorIs(t, err, ErrStaticDarwin)
		assert.Contains(t, err.Error(), "static = true needs a linux build")
	})

	// A static module is only checked after the build, and on macOS one that
	// needs libSystem alone passes.
	t.Run("a static module for darwin", func(t *testing.T) {
		t.Parallel()

		harness := buildtest.New(t, Backend(), component())
		writeTool(t, harness.Context.Dirs.Tools, "")

		harness.Context.Target = darwin

		require.NoError(t, validate(t, component(), map[string]any{"module": "hello"}, true).
			Preflight(t.Context(), harness.Context))
	})

	t.Run("a missing tool", func(t *testing.T) {
		t.Parallel()

		harness := buildtest.New(t, Backend(), component())

		harness.Context.Env["PATH"] = t.TempDir()

		err := harness.Run(t.Context(), validate(t, component(),
			map[string]any{"module": "hello"}, false))
		require.ErrorIs(t, err, build.ErrNoTool)
		assert.Contains(t, err.Error(), `the zig backend runs "zig", which is not in PATH`)
	})

	t.Run("a tool of the project", func(t *testing.T) {
		t.Parallel()

		harness := buildtest.New(t, Backend(), component())

		harness.Context.Env["PATH"] = t.TempDir()
		writeTool(t, harness.Context.Dirs.Tools, "")

		require.NoError(t, validate(t, component(), map[string]any{"module": "hello"}, false).
			Preflight(t.Context(), harness.Context))
	})
}

// TestRunCopiesTheModuleAndTheProgram: zig build is run in the working
// directory with the prefix and the cache in the work directory, the steps,
// the optimization mode and the options of the block, and the module and the
// program it installed are copied into the directories of their types.
func TestRunCopiesTheModuleAndTheProgram(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	facts := harness.Context
	log := fakeZig(t, harness)

	require.NoError(t, harness.Run(t.Context(), validate(t, component(), map[string]any{
		"module":  "hello",
		"bin":     "hello-client",
		"steps":   []any{"install", "client"},
		"options": map[string]any{"verify-cabi": "true", "api": "3"},
	}, false)))

	cwd, err := filepath.EvalSymlinks(facts.Dirs.Cwd)
	require.NoError(t, err)

	work := facts.Dirs.Work
	assert.Equal(t, []string{
		cwd, "build", "install", "client", "-p", filepath.Join(work, "zig-out"),
		"--cache-dir", filepath.Join(work, "zig-cache"),
		"--pkg-dir", filepath.Join(work, "zig-pkg"), "--release=safe",
		"-Dapi=3", "-Dverify-cabi=true",
	}, readLines(t, log+".args"))

	data, err := os.ReadFile(filepath.Join(facts.Dirs.Modules, "hello"+facts.Target.ModuleExt()))
	require.NoError(t, err)
	assert.Equal(t, "hello\n", string(data))

	data, err = os.ReadFile(filepath.Join(facts.Dirs.Programs, "hello-client"))
	require.NoError(t, err)
	assert.Equal(t, "client\n", string(data))

	assert.NoFileExists(t, filepath.Join(facts.Dirs.Modules, "hello-client"))
	assert.NoDirExists(t, filepath.Join(facts.Dirs.Component, "zig-out"))
	assert.Equal(t, "installing\n", harness.Printed())
}

// TestRunJobs: the jobs of the build are -j<N> of zig build, one word, and
// with none zig build is given no -j.
func TestRunJobs(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	work := harness.Context.Dirs.Work
	log := fakeZig(t, harness)
	bld := validate(t, component(), map[string]any{"module": "hello"}, false)
	head := []string{
		"build", "-p", filepath.Join(work, "zig-out"),
		"--cache-dir", filepath.Join(work, "zig-cache"),
		"--pkg-dir", filepath.Join(work, "zig-pkg"),
	}

	require.NoError(t, harness.Run(t.Context(), bld))
	assert.Equal(t, append(slices.Clone(head), "--release=safe"),
		readLines(t, log+".args")[1:])

	harness.SetJobs(6)

	require.NoError(t, harness.Run(t.Context(), bld))
	assert.Equal(t, append(slices.Clone(head), "-j6", "--release=safe"),
		readLines(t, log+".args")[1:])
}

// TestRunOfThePackageDirectory: zig 0.17 and later fetch the packages into
// zig-pkg/ of the work directory, --pkg-dir, unless the env of the build
// names a directory of its own; an older zig, which refuses --pkg-dir, and a
// development version of 0.17.0 are given none.
func TestRunOfThePackageDirectory(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		version string
		env     string
		pkg     bool
	}{
		{"zig 0.17.1", "0.17.1", "", true},
		{"zig 0.17.0", "0.17.0", "", true},
		{"a development version of 0.18.0", "0.18.0-dev.12+0123abcd", "", true},
		{"zig 1.0.0", "1.0.0", "", true},
		{"zig 0.16.0", "0.16.0", "", false},
		{"a development version of 0.17.0", "0.17.0-dev.3+abcdef01", "", false},
		{"a version tt cannot read", "master", "", false},
		{"ZIG_LOCAL_PKG_DIR of the env", "0.17.1", "/srv/zig-pkg", false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			harness := buildtest.New(t, Backend(), component())
			log := fakeZig(t, harness)

			harness.Context.Env["FAKE_ZIG_VERSION"] = test.version
			if test.env != "" {
				harness.Context.Env["ZIG_LOCAL_PKG_DIR"] = test.env
			}

			require.NoError(t, harness.Run(t.Context(), validate(t, component(),
				map[string]any{"module": "hello"}, false)))

			args := readLines(t, log+".args")[1:]
			cache := slices.Index(args, "--cache-dir")
			require.GreaterOrEqual(t, cache, 0, args)

			work := harness.Context.Dirs.Work

			want := []string{"--cache-dir", filepath.Join(work, "zig-cache")}
			if test.pkg {
				want = append(want, "--pkg-dir", filepath.Join(work, "zig-pkg"))
			}

			assert.Equal(t, want, args[cache:cache+len(want)])
			assert.NotContains(t, args[cache+len(want):], "--pkg-dir")
		})
	}
}

// TestRunOfAPackageDirectoryOfTheUser: a ZIG_LOCAL_PKG_DIR exported where tt
// runs, not set by the block, is the user's too, and zig is given no
// --pkg-dir over it. Not parallel: it sets a variable of the process.
func TestRunOfAPackageDirectoryOfTheUser(t *testing.T) {
	t.Setenv("ZIG_LOCAL_PKG_DIR", "/srv/zig-pkg")

	harness := buildtest.New(t, Backend(), component())
	log := fakeZig(t, harness)

	harness.Context.Env["FAKE_ZIG_VERSION"] = "0.17.1"

	require.NoError(t, harness.Run(t.Context(), validate(t, component(),
		map[string]any{"module": "hello"}, false)))

	args := readLines(t, log+".args")[1:]
	assert.Contains(t, args, "--cache-dir")
	assert.NotContains(t, args, "--pkg-dir")
}

// TestRunOfAnOptimizationMode: Debug, the mode of a zig build asked for
// none, is no --release; the others are theirs.
func TestRunOfAnOptimizationMode(t *testing.T) {
	t.Parallel()

	for mode, release := range map[string]string{
		"Debug": "", "ReleaseSafe": "--release=safe", "ReleaseFast": "--release=fast",
		"ReleaseSmall": "--release=small",
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			harness := buildtest.New(t, Backend(), component())
			log := fakeZig(t, harness)

			require.NoError(t, harness.Run(t.Context(), validate(t, component(),
				map[string]any{"module": "hello", "optimize": mode}, false)))

			args := readLines(t, log+".args")[2:]
			assert.NotContains(t, strings.Join(args, " "), "-Doptimize")

			if release == "" {
				assert.NotContains(t, strings.Join(args, " "), "--release")
			} else {
				assert.Contains(t, args, release)
			}
		})
	}
}

// TestRunFindsTheModule: a module is taken under the name installModule of
// zig-tarantool gives it, or the one installArtifact gives a library, and a
// dotted one from its directory, and is copied under its name with the
// extension of the target.
func TestRunFindsTheModule(t *testing.T) {
	t.Parallel()

	for module, want := range map[string]string{
		"hello": "hello\n",
		"plain": "plain\n",
		"a.b":   "ab\n",
	} {
		t.Run(module, func(t *testing.T) {
			t.Parallel()

			harness := buildtest.New(t, Backend(), component())
			facts := harness.Context

			fakeZig(t, harness)

			require.NoError(t, harness.Run(t.Context(), validate(t, component(),
				map[string]any{"module": module}, false)))

			path := filepath.Join(append([]string{facts.Dirs.Modules},
				strings.Split(module, ".")...)...) + facts.Target.ModuleExt()

			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, want, string(data))
			assert.NoFileExists(t, filepath.Join(facts.Dirs.Programs, "hello-client"),
				"a program the block does not name is not taken")
		})
	}
}

// TestRunOfWhatZigDidNotInstall: a module or a program the build did not
// install fails it, saying what it installed.
func TestRunOfWhatZigDidNotInstall(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	prefix := filepath.Join(harness.Context.Dirs.Work, "zig-out")

	fakeZig(t, harness)

	err := harness.Run(t.Context(), validate(t, component(),
		map[string]any{"module": "missing"}, false))
	require.ErrorIs(t, err, errNoArtifact)
	assert.Equal(t, `zig build installed no module "missing": `+filepath.Join(prefix, "lib")+
		" has none of missing.so, missing.dylib, libmissing.so, libmissing.dylib "+
		"(it installed a/b.dylib, hello.so, libplain.so); install it with installModule of "+
		"zig-tarantool, or name the step that installs it in steps", err.Error())

	err = harness.Run(t.Context(), validate(t, component(),
		map[string]any{"bin": "missing"}, false))
	require.ErrorIs(t, err, errNoArtifact)
	assert.Equal(t, `zig build installed no program "missing": `+filepath.Join(prefix, "bin")+
		" has no missing (it installed hello-client); install it with b.installArtifact, "+
		"or name the step that installs it in steps", err.Error())
}

// TestRunOfAFailedBuild: the build fails when zig build does, and copies
// nothing.
func TestRunOfAFailedBuild(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	fakeZig(t, harness)

	harness.Context.Env["FAKE_FAIL"] = "1"

	err := harness.Run(t.Context(), validate(t, component(), map[string]any{"module": "hello"},
		false))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "running zig build")
	assert.NoFileExists(t, filepath.Join(harness.Context.Dirs.Modules,
		"hello"+harness.Context.Target.ModuleExt()))
}

// TestRunOfAStaticProgram: a static build of a program alone is made for
// musl, when the build.zig takes -Dtarget and the options name no target;
// a static build of a module and a program is made for the target of the
// module.
func TestRunOfAStaticProgram(t *testing.T) {
	t.Parallel()

	arch, ok := zigArches[runtime.GOARCH]
	if runtime.GOOS != "linux" || !ok {
		t.Skip("a static program is built for linux only")
	}

	musl := "-Dtarget=" + arch + "-linux-musl"

	tests := []struct {
		name     string
		rest     map[string]any
		noTarget bool
		help     bool
		want     string
	}{
		{"a program", map[string]any{"bin": "hello-client"}, false, true, musl},
		{"a build.zig that takes no target", map[string]any{"bin": "hello-client"}, true, true,
			""},
		{"a target of the options", map[string]any{
			"bin": "hello-client", "options": map[string]any{"target": "native-linux-musl"},
		}, false, false, "-Dtarget=native-linux-musl"},
		{"a module and a program", map[string]any{"module": "hello", "bin": "hello-client"},
			false, false, ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			harness := buildtest.New(t, Backend(), component())
			log := fakeZig(t, harness)

			if test.noTarget {
				harness.Context.Env["FAKE_NO_TARGET"] = "1"
			}

			require.NoError(t, harness.Run(t.Context(), validate(t, component(), test.rest, true)))

			runs := readLines(t, log+".runs")
			if test.help {
				require.Len(t, runs, 2)
				assert.True(t, strings.HasPrefix(runs[0], "build --help --cache-dir "), runs[0])
				assert.Contains(t, runs[0], " --pkg-dir "+
					filepath.Join(harness.Context.Dirs.Work, "zig-pkg"))
			} else {
				require.Len(t, runs, 1)
			}

			last := runs[len(runs)-1]
			if test.want == "" {
				assert.NotContains(t, last, "-Dtarget")
			} else {
				assert.True(t, strings.HasSuffix(last, " "+test.want), last)
			}
		})
	}
}

// otherTarget is a platform other than the machine of the test: its OS on
// the other architecture.
func otherTarget() build.Target {
	if runtime.GOARCH == "arm64" {
		return build.Target{OS: runtime.GOOS, Arch: "amd64"}
	}

	return build.Target{OS: runtime.GOOS, Arch: "arm64"}
}

// TestRunForAnotherPlatform: a build for another platform than the machine
// passes the zig target of the platform as -Dtarget, after asking zig build
// --help that the build.zig takes it: the gnu target of Linux for a module
// and a program, the musl one for a static program alone, and macos for
// darwin. A build.zig that takes no -Dtarget is refused, wrapping
// build.ErrTarget, before zig builds anything.
func TestRunForAnotherPlatform(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		target build.Target
		rest   map[string]any
		static bool
		want   string
	}{
		{"a module of linux", build.Target{OS: "linux", Arch: "arm64"},
			map[string]any{"module": "hello"}, false, "aarch64-linux-gnu"},
		{"a module and a program of linux", build.Target{OS: "linux", Arch: "amd64"},
			map[string]any{"module": "hello", "bin": "hello-client"}, true, "x86_64-linux-gnu"},
		{"a static program of linux", build.Target{OS: "linux", Arch: "arm64"},
			map[string]any{"bin": "hello-client"}, true, "aarch64-linux-musl"},
		{"a program of linux", build.Target{OS: "linux", Arch: "amd64"},
			map[string]any{"bin": "hello-client"}, false, "x86_64-linux-gnu"},
		{"a module of darwin", build.Target{OS: darwinOS, Arch: "arm64"},
			map[string]any{"module": "hello"}, false, "aarch64-macos"},
		{"a module of darwin of intel", build.Target{OS: darwinOS, Arch: "amd64"},
			map[string]any{"module": "hello"}, false, "x86_64-macos"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if !test.target.Cross() {
				t.Skipf("%s is the machine", test.target)
			}

			harness := buildtest.New(t, Backend(), component())
			log := fakeZig(t, harness)

			harness.SetTarget(test.target)

			require.NoError(t, harness.Run(t.Context(),
				validate(t, component(), test.rest, test.static)))

			runs := readLines(t, log+".runs")
			require.Len(t, runs, 2)
			assert.True(t, strings.HasPrefix(runs[0], "build --help --cache-dir "), runs[0])
			assert.True(t, strings.HasSuffix(runs[1], " -Dtarget="+test.want), runs[1])
		})
	}

	t.Run("a build.zig that takes no target", func(t *testing.T) {
		t.Parallel()

		harness := buildtest.New(t, Backend(), component())
		log := fakeZig(t, harness)

		harness.Context.Env["FAKE_NO_TARGET"] = "1"
		harness.SetTarget(otherTarget())

		err := harness.Run(t.Context(), validate(t, component(),
			map[string]any{"module": "hello"}, false))
		require.ErrorIs(t, err, build.ErrTarget)
		assert.Equal(t, fmt.Sprintf("the build cannot be made for the target platform: the "+
			"build.zig of %s declares no -Dtarget, as b.standardTargetOptions does, so zig "+
			"builds it for the machine alone, %s, and the build is for %s",
			harness.Context.Dirs.Cwd, build.HostTarget(), otherTarget()), err.Error())

		runs := readLines(t, log+".runs")
		require.Len(t, runs, 1, "zig built nothing")
		assert.NoFileExists(t, filepath.Join(harness.Context.Dirs.Modules,
			"hello"+otherTarget().ModuleExt()))
	})
}

// TestPreflightOfAnotherPlatform: a build for another platform than the
// machine whose options name a target of their own is refused, wrapping
// build.ErrTarget; one for the machine keeps the target of the options.
func TestPreflightOfAnotherPlatform(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	writeTool(t, harness.Context.Dirs.Tools, "")

	bld := validate(t, component(), map[string]any{
		"module": "hello", "options": map[string]any{"target": "x86_64-linux-musl"},
	}, false)

	require.NoError(t, bld.Preflight(t.Context(), harness.Context))

	harness.SetTarget(otherTarget())

	err := bld.Preflight(t.Context(), harness.Context)
	require.ErrorIs(t, err, build.ErrTarget)
	assert.Equal(t, "the build cannot be made for the target platform: options.target names "+
		"the target the build.zig builds for, and the build is for "+otherTarget().String()+
		", which the backend passes as -Dtarget itself; leave target out of options",
		err.Error())
}

// writeManifest writes a build.zig.zon into the working directory of harness.
func writeManifest(t *testing.T, harness *buildtest.Harness) {
	t.Helper()

	require.NoError(t, os.WriteFile(filepath.Join(harness.Context.Dirs.Cwd, manifestName),
		[]byte(".{ .name = .hello, .dependencies = .{} }\n"), 0o600))
}

// TestVendorFetchesThePackages: the packages of build.zig.zon are fetched with
// zig build --fetch=all into a directory of the download, and each one the
// mirror does not have is copied into it, its symbolic links too; one the
// mirror has stays as it is, and what a fetch left is not copied. The
// directory of the download is removed.
func TestVendorFetchesThePackages(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	log := fakeZig(t, harness)
	dir := filepath.Join(t.TempDir(), "mirror", Name)
	bld := validate(t, component(), map[string]any{"module": "hello"}, false)

	writeManifest(t, harness)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "answer-1.0.0-AAAA"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "answer-1.0.0-AAAA", "kept"), nil, 0o600))

	require.NoError(t, harness.Vendor(t.Context(), bld, dir))

	runs := readLines(t, log+".runs")
	require.Len(t, runs, 1)

	args := strings.Fields(runs[0])
	require.Len(t, args, 6, runs[0])
	assert.Equal(t, []string{"build", "--fetch=all", "--cache-dir"}, args[:3])
	assert.Equal(t, "--pkg-dir", args[4])

	scratch := filepath.Dir(args[5])
	assert.Equal(t, filepath.Join(scratch, "zig-cache"), args[3])
	assert.Equal(t, filepath.Join(scratch, "zig-pkg"), args[5])
	assert.NoDirExists(t, scratch, "the directory of the download is removed")

	data, err := os.ReadFile(filepath.Join(dir, "num-1.0.0-BBBB", "root.zig"))
	require.NoError(t, err)
	assert.Equal(t, "num\n", string(data))

	link, err := os.Readlink(filepath.Join(dir, "num-1.0.0-BBBB", "root.zig"))
	require.NoError(t, err)
	assert.Equal(t, "src/num.zig", link)

	assert.FileExists(t, filepath.Join(dir, "answer-1.0.0-AAAA", "kept"))
	assert.NoFileExists(t, filepath.Join(dir, "answer-1.0.0-AAAA", manifestName))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	assert.Equal(t, []string{"answer-1.0.0-AAAA", "num-1.0.0-BBBB"}, names)
	assert.NoDirExists(t, filepath.Join(harness.Context.Dirs.Cwd, "zig-pkg"))
	assert.NoDirExists(t, filepath.Join(harness.Context.Dirs.Cwd, ".zig-cache"))
}

// TestVendorOfNoManifest: a working directory without build.zig.zon has no
// package to fetch, and zig is not run.
func TestVendorOfNoManifest(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	log := fakeZig(t, harness)
	dir := filepath.Join(t.TempDir(), "mirror", Name)

	require.NoError(t, harness.Vendor(t.Context(),
		validate(t, component(), map[string]any{"module": "hello"}, false), dir))
	assert.NoFileExists(t, log+".runs")
	assert.NoDirExists(t, dir)
}

// TestVendorOfAnOlderZig: a zig older than 0.17, which keeps the packages in
// its global cache, fails the download of a build.zig.zon, and fetches
// nothing; and so does a failed fetch, saying what pins the packages.
func TestVendorOfAnOlderZig(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	log := fakeZig(t, harness)
	dir := filepath.Join(t.TempDir(), "mirror", Name)
	bld := validate(t, component(), map[string]any{"module": "hello"}, false)

	writeManifest(t, harness)

	harness.Context.Env["FAKE_ZIG_VERSION"] = "0.16.0"

	err := harness.Vendor(t.Context(), bld, dir)
	require.ErrorIs(t, err, ErrMirrorZig)
	assert.Equal(t, "the packages of a mirror need zig 0.17 or later: the download of the "+
		"packages into the mirror is made with the packages of build.zig.zon in a directory of "+
		"their own (--pkg-dir), and zig 0.16.0 keeps them in its global cache; install zig "+
		"0.17, or build with the network and no mirror", err.Error())
	assert.NoFileExists(t, log+".runs")

	harness.Context.Env["FAKE_ZIG_VERSION"] = "0.17.1"
	harness.Context.Env["FAKE_FAIL"] = "1"

	err = harness.Vendor(t.Context(), bld, dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "; the download takes the packages build.zig.zon pins by "+
		"the .hash of each, which zig fetch --save writes")
	assert.NoDirExists(t, dir)
}

// TestRunFromAMirror: a build of a build.zig.zon given a mirror checks with
// zig build --fetch=all --system that the mirror has every package, then
// builds with the mirror for its --pkg-dir, over a ZIG_LOCAL_PKG_DIR of the
// env too; a package the mirror lacks fails the build before it runs, saying
// where the packages are taken from.
func TestRunFromAMirror(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	log := fakeZig(t, harness)
	work := harness.Context.Dirs.Work
	mirror := filepath.Join(t.TempDir(), "mirror", Name)
	bld := validate(t, component(), map[string]any{"module": "hello"}, false)

	writeManifest(t, harness)

	harness.Context.Vendored = mirror
	harness.Context.Env["ZIG_LOCAL_PKG_DIR"] = "/srv/zig-pkg"

	require.NoError(t, harness.Run(t.Context(), bld))

	dirs := []string{"--cache-dir", filepath.Join(work, "zig-cache"), "--pkg-dir", mirror}

	runs := readLines(t, log+".runs")
	require.Len(t, runs, 2)
	assert.Equal(t, strings.Join(append([]string{"build", "--fetch=all", "--system", mirror},
		dirs...), " "), runs[0])
	assert.Equal(t, append(append([]string{"build", "-p", filepath.Join(work, "zig-out")},
		dirs...), "--release=safe"), readLines(t, log+".args")[1:])

	require.NoError(t, os.Remove(log+".runs"))

	harness.Context.Env["FAKE_MISSING"] = "1"

	err := harness.Run(t.Context(), bld)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "; the build takes the packages of build.zig.zon from "+
		mirror+", offline, which tt package download fills: run it again after a change of "+
		"build.zig.zon")
	assert.Len(t, readLines(t, log+".runs"), 1, "zig built nothing")
	assert.Contains(t, harness.Printed(), "package not found")
}

// TestRunFromAMirrorOfNoManifest: a build of no build.zig.zon has no package
// to take from a mirror, and builds as it does without one.
func TestRunFromAMirrorOfNoManifest(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	log := fakeZig(t, harness)

	harness.Context.Vendored = filepath.Join(t.TempDir(), "mirror", Name)
	harness.Context.Env["FAKE_ZIG_VERSION"] = "0.16.0"

	require.NoError(t, harness.Run(t.Context(),
		validate(t, component(), map[string]any{"module": "hello"}, false)))

	runs := readLines(t, log+".runs")
	require.Len(t, runs, 1)
	assert.NotContains(t, runs[0], "--pkg-dir")
	assert.NotContains(t, runs[0], "--system")
}

// TestRunFromAMirrorOfAnOlderZig: a zig older than 0.17 cannot take the
// packages from a mirror, and the build fails before zig runs.
func TestRunFromAMirrorOfAnOlderZig(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	log := fakeZig(t, harness)
	mirror := filepath.Join(t.TempDir(), "mirror", Name)

	writeManifest(t, harness)

	harness.Context.Vendored = mirror
	harness.Context.Env["FAKE_ZIG_VERSION"] = "0.16.0"

	err := harness.Run(t.Context(), validate(t, component(), map[string]any{"module": "hello"},
		false))
	require.ErrorIs(t, err, ErrMirrorZig)
	assert.Contains(t, err.Error(), "a build from the mirror "+mirror+" is made with the "+
		"packages of build.zig.zon in a directory of their own (--pkg-dir), and zig 0.16.0")
	assert.NoFileExists(t, log+".runs")
}

// TestInputs: an incremental build reads the version of zig and build.zig
// and build.zig.zon of the working directory besides.
func TestInputs(t *testing.T) {
	t.Parallel()

	harness := buildtest.New(t, Backend(), component())
	fakeZig(t, harness)

	bld := validate(t, component(), map[string]any{"module": "hello"}, false)

	inputs, err := bld.Inputs(t.Context(), harness.Context)
	require.NoError(t, err)
	assert.Equal(t, []string{"zig version 0.17.1"}, inputs)

	cwd := harness.Context.Dirs.Cwd
	require.NoError(t, os.WriteFile(filepath.Join(cwd, "build.zig"), []byte("a"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(cwd, "build.zig.zon"), []byte("b"), 0o600))

	inputs, err = bld.Inputs(t.Context(), harness.Context)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"zig version 0.17.1",
		"build.zig sha256:ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb",
		"build.zig.zon sha256:3e23e8160039594a33894f6564e1b1348bbd7a0088d42c4acb73eeaed59c009d",
	}, inputs)
}
