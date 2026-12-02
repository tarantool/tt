package build

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdkbuild "github.com/tarantool/tt/sdk/build/v3"
	"github.com/tarantool/tt/sdk/v3"
	"github.com/tarantool/tt/v3/cli/exitcode"
	"github.com/tarantool/tt/v3/cli/manifest"
	"github.com/tarantool/tt/v3/cli/manifest/buildreg"
	"github.com/tarantool/tt/v3/cli/manifest/buildreg/buildregtest"
	"github.com/tarantool/tt/v3/cli/manifest/rocks"
)

// zigBuild is the build of the zig backend of a module, whose tool is
// nowhere.
type zigBuild struct{}

func (zigBuild) Preflight(_ context.Context, c *sdkbuild.Context) error {
	_, err := c.LookPath("no-such-zig-of-tt")
	if err != nil {
		return fmt.Errorf("%w: no-such-zig-of-tt", sdkbuild.ErrNoTool)
	}

	return nil
}

func (zigBuild) Run(context.Context, *sdkbuild.Context) error { return nil }

// zigManifest is a project with a component of a backend no module of the
// core provides.
const zigManifest = manifestHead + `
[components.fast]
path = 'fast'

[components.fast.build]
backend = 'zig'
steps = ['install']
`

// TestRun_unknownBackendFailsFirst checks that the build of a component of a
// backend tt has not fails before anything is resolved or built, while the
// manifest itself is only warned of.
func TestRun_unknownBackendFailsFirst(t *testing.T) {
	t.Parallel()

	dir := setupProject(t, zigManifest, map[string]string{"fast/build.zig": ""})

	var warnings []string

	opts := dryOptions(dir)

	opts.Warn = func(warning string) { warnings = append(warnings, warning) }

	err := Run(context.Background(), opts)
	require.ErrorIs(t, err, buildreg.ErrNoBackend)
	require.EqualError(t, err,
		`building component "fast": no module of this tt provides backend "zig"`)
	assert.Equal(t, sdk.ExitFailure, exitcode.Code(err))
	assert.Equal(t, []string{`components.fast.build: no module of this tt provides ` +
		`backend "zig"; its fields are not checked`}, warnings)
	assert.False(t, exists(t, filepath.Join(dir, lockFileName)))
}

// TestRun_pathDependencyOfUnknownBackend checks that the build of a path
// dependency with a component of a backend tt has not fails, naming the
// dependency, before the component is built.
func TestRun_pathDependencyOfUnknownBackend(t *testing.T) {
	t.Parallel()

	app, contrib := setupNeighbours(t)
	writeFile(t, filepath.Join(contrib, manifestFileName), strings.Replace(contribManifest,
		"backend = 'shell'\ncommand = 'sh'", "backend = 'zig'\nsteps = ['install']\n"+
			"command = 'sh'", 1))

	err := Run(context.Background(), dryOptions(app))
	require.EqualError(t, err, `path dependency "contrib": building component "native": `+
		`no module of this tt provides backend "zig"`)
	assert.False(t, exists(t, filepath.Join(app, buildDirName, pathDirName, "contrib",
		stageDirName)))
}

// errProbed stops a build at the preflight of lockProbe.
var errProbed = errors.New("probed")

// lockProbe is a build whose preflight records what the lock pins the rock
// wasm at, and stops the build.
type lockProbe struct {
	locked *[]string
}

func (p lockProbe) Preflight(_ context.Context, c *sdkbuild.Context) error {
	version, ok := c.LockedVersion("wasm")

	*p.locked = append(*p.locked, fmt.Sprintf("%s %t", version, ok))

	return errProbed
}

func (lockProbe) Run(context.Context, *sdkbuild.Context) error { return nil }

// TestRun_preflightReadsAFreshLock checks that a preflight, which runs before
// the lock is gated, reads the versions of a lock on disk that is fresh,
// and of none that is stale or missing.
func TestRun_preflightReadsAFreshLock(t *testing.T) {
	t.Parallel()

	var locked []string

	backends := buildregtest.Registry()
	require.NoError(t, backends.Add("wasm", []sdkbuild.Backend{{
		Name:     "probe",
		Produces: []sdkbuild.Result{sdkbuild.Data},
		Config:   func() any { return new(struct{}) },
		New: func(any, sdkbuild.Component, sdkbuild.Common) (sdkbuild.Build, error) {
			return lockProbe{locked: &locked}, nil
		},
	}}, nil))

	source := manifestHead + "\n[dependencies]\nwasm = '0.1.0'\n\n" +
		"[components.calc]\npath = 'calc'\n\n[components.calc.build]\nbackend = 'probe'\n"
	dir := setupProject(t, source, map[string]string{"calc/main.py": ""})

	man, _, err := manifest.ParseManifest([]byte(source))
	require.NoError(t, err)

	lock := &manifest.Lock{
		LockVersion: manifest.LockVersion, ManifestVersion: "0.1", GeneratedBy: "tt test",
		ManifestHash: man.Hash(),
		Products: map[string]manifest.LockProduct{"default": {
			Dependencies: []manifest.LockDependency{
				{Name: "wasm", Version: "0.1.0-1", Source: "registry"},
			},
		}},
	}

	data, err := lock.Marshal()
	require.NoError(t, err)
	writeFile(t, filepath.Join(dir, lockFileName), string(data))

	opts := dryOptions(dir)

	opts.Backends = backends

	// Fresh: the version the lock pins.
	require.ErrorIs(t, Run(context.Background(), opts), errProbed)

	// Stale: the manifest changed since; nothing is pinned yet.
	writeFile(t, filepath.Join(dir, manifestFileName),
		strings.Replace(source, "wasm = '0.1.0'", "wasm = '>=0.1.0'", 1))
	require.ErrorIs(t, Run(context.Background(), opts), errProbed)

	// Missing.
	require.NoError(t, os.Remove(filepath.Join(dir, lockFileName)))
	require.ErrorIs(t, Run(context.Background(), opts), errProbed)

	assert.Equal(t, []string{"0.1.0-1 true", " false", " false"}, locked)
	assert.NoFileExists(t, filepath.Join(dir, lockFileName))
}

// TestRun_preflightOfAModuleBackend checks that the build of a component of
// a backend a module provides asks its build what it needs before anything
// is resolved or built, as it asks one of the core.
func TestRun_preflightOfAModuleBackend(t *testing.T) {
	t.Parallel()

	dir := setupProject(t, zigManifest, map[string]string{"fast/build.zig": ""})

	type zigConfig struct {
		Steps []string `toml:"steps"`
	}

	backends := buildregtest.Registry()
	require.NoError(t, backends.Add("zig", []sdkbuild.Backend{{
		Name:     "zig",
		Produces: []sdkbuild.Result{sdkbuild.Module},
		Config:   func() any { return new(zigConfig) },
		New: func(any, sdkbuild.Component, sdkbuild.Common) (sdkbuild.Build, error) {
			return zigBuild{}, nil
		},
		Incremental: false,
		OutputFrom:  sdkbuild.OutputNone,
		Exclude:     nil,
		Hook:        false,
	}}, nil))

	opts := dryOptions(dir)

	opts.Backends = backends

	err := Run(context.Background(), opts)
	require.ErrorIs(t, err, sdkbuild.ErrNoTool)
	require.EqualError(t, err, `building component "fast": build tool not found: `+
		`no-such-zig-of-tt`)
	assert.Equal(t, sdk.ExitSystem, exitcode.Code(err))
	assert.False(t, exists(t, filepath.Join(dir, lockFileName)))

	// Where tt looked for the headers of Tarantool is no news to a build
	// that failed for another reason.
	opts.Tarantool = rocks.TarantoolInfo{Prefix: t.TempDir(), MissingHeaders: "looked nowhere"}

	err = Run(context.Background(), opts)
	require.ErrorIs(t, err, sdkbuild.ErrNoTool)
	assert.NotContains(t, err.Error(), "looked nowhere")
}

// fieldBuild is the build of a backend whose preflight finds a field of the
// block wrong, which it could only tell from the files of the component.
type fieldBuild struct{}

func (fieldBuild) Preflight(context.Context, *sdkbuild.Context) error {
	return sdkbuild.FieldErrorf("steps", "names no step of build.zig")
}

func (fieldBuild) Run(context.Context, *sdkbuild.Context) error { return nil }

// TestRun_preflightOfAWrongField checks that a field of the block its
// preflight finds wrong is an error of the manifest, as one New finds is:
// the path of the field in the manifest, and exit code 1, the fix being on
// the side of the caller.
func TestRun_preflightOfAWrongField(t *testing.T) {
	t.Parallel()

	dir := setupProject(t, zigManifest, map[string]string{"fast/build.zig": ""})

	type zigConfig struct {
		Steps []string `toml:"steps"`
	}

	backends := buildregtest.Registry()
	require.NoError(t, backends.Add("zig", []sdkbuild.Backend{{
		Name:     "zig",
		Produces: []sdkbuild.Result{sdkbuild.Module},
		Config:   func() any { return new(zigConfig) },
		New: func(any, sdkbuild.Component, sdkbuild.Common) (sdkbuild.Build, error) {
			return fieldBuild{}, nil
		},
	}}, nil))

	opts := dryOptions(dir)

	opts.Backends = backends

	err := Run(context.Background(), opts)
	require.EqualError(t, err, `building component "fast": components.fast.build.steps: `+
		`names no step of build.zig`)

	validation, ok := errors.AsType[*manifest.ValidationError](err)
	require.True(t, ok)
	assert.Equal(t, "components.fast.build.steps", validation.Field)
	assert.Equal(t, sdk.ExitFailure, exitcode.Code(err))
	assert.False(t, exists(t, filepath.Join(dir, lockFileName)))
}

// headersBuild is the build of a backend that compiles against the headers
// of Tarantool, as c and lua-c do.
type headersBuild struct{}

func (headersBuild) Preflight(_ context.Context, c *sdkbuild.Context) error {
	if c.Tarantool.IncludeDir == "" {
		return fmt.Errorf("%w: cannot compile", sdkbuild.ErrNoHeaders)
	}

	return nil
}

func (headersBuild) Run(context.Context, *sdkbuild.Context) error { return nil }

// TestRun_preflightWithoutHeaders checks that a build that fails for want of
// the headers of Tarantool says where tt looked for them, and that a prefix
// with module.h gives the build its include directory.
func TestRun_preflightWithoutHeaders(t *testing.T) {
	t.Parallel()

	dir := setupProject(t, zigManifest, map[string]string{"fast/build.zig": ""})

	backends := buildregtest.Registry()
	require.NoError(t, backends.Add("zig", []sdkbuild.Backend{{
		Name:     "zig",
		Produces: []sdkbuild.Result{sdkbuild.Module},
		Config: func() any {
			return new(struct {
				Steps []string `toml:"steps"`
			})
		},
		New: func(any, sdkbuild.Component, sdkbuild.Common) (sdkbuild.Build, error) {
			return headersBuild{}, nil
		},
		Incremental: false,
		OutputFrom:  sdkbuild.OutputNone,
		Exclude:     nil,
		Hook:        false,
	}}, nil))

	opts := dryOptions(dir)

	opts.Backends = backends
	opts.Tarantool = rocks.TarantoolInfo{
		Executable: "/opt/tnt/tarantool", Prefix: t.TempDir(), Version: "3.3.5",
		MissingHeaders: "none found for /opt/tnt/tarantool, no module.h in /opt/include/tarantool",
	}

	err := Run(context.Background(), opts)
	require.ErrorIs(t, err, sdkbuild.ErrNoHeaders)
	require.EqualError(t, err, `building component "fast": tarantool development headers `+
		`not found: cannot compile: none found for /opt/tnt/tarantool, no module.h in `+
		`/opt/include/tarantool`)
	assert.Equal(t, sdk.ExitSystem, exitcode.Code(err))

	opts.Tarantool = rocks.TarantoolInfo{Prefix: fakeTarantoolPrefix(t), Version: "3.3.5"}

	require.NoError(t, Run(context.Background(), opts))
}
