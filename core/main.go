// Package core builds tt from a table of modules and runs it.
//
// A module is an sdk.Constructor: given the Services the core offers, it
// returns the commands it contributes and where they go. A module that
// contributes build backends or checks of the files a build lays out as well
// is an sdk.ModuleConstructor, which returns them in an sdk.Module. Main
// calls every constructor, hangs the commands on tt's root, registers the
// backends and the file checks, configures tt, hangs the external modules -
// the executables TT_CLI_MODULES_PATH lists - and runs the command line. A
// distribution of tt is a main package that calls Main with its table:
//
//	func main() {
//		os.Exit(core.Main(core.Modules{"builtin": core.Builtin}))
//	}
//
// Options give the distribution its own name and version (WithFlavour), its
// integrity provider (WithIntegrity) and the sources of the prebuilt archives
// tt binary installs (WithBundleSources).
//
// Nothing under cli/ but tt's main package may import this package: the core
// is built on top of the commands, never the other way round.
package core

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/tarantool/tt/sdk/integrity/v3"
	"github.com/tarantool/tt/sdk/v3"
	"github.com/tarantool/tt/sdk/v3/bundle"
	"github.com/tarantool/tt/sdk/v3/log"
	"github.com/tarantool/tt/sdk/v3/output"
	"github.com/tarantool/tt/v3/cli/cmd"
	"github.com/tarantool/tt/v3/cli/exitcode"
	"github.com/tarantool/tt/v3/cli/manifest/buildreg"
	"github.com/tarantool/tt/v3/cli/util"
	"github.com/tarantool/tt/v3/cli/version"
	"github.com/tarantool/tt/v3/core/internal/extmod"
	"github.com/tarantool/tt/v3/core/internal/mount"
	"github.com/tarantool/tt/v3/internal/binary/customerzone"
	"github.com/tarantool/tt/v3/internal/binary/ghrelease"
	"github.com/tarantool/tt/v3/internal/binary/rws"
)

// Modules are the modules tt is built from, by name. The name is the one
// errors and logs refer to the module by. The value is the constructor of
// the module: an sdk.Constructor, func(sdk.Services) []sdk.Mount, or an
// sdk.ModuleConstructor, func(sdk.Services) sdk.Module. Main refuses any
// other value before a command runs, as it refuses a module without one.
//
// The table takes either kind of constructor so that the main package of a
// distribution, which lists the constructors as they are, is the same for
// both.
type Modules map[string]any

// Option configures Main.
type Option func(*options)

// options are what the Options given to Main set.
type options struct {
	// flavour is how tt presents itself.
	flavour version.Flavour
	// withoutExternalModules leaves the external modules out: tt neither
	// looks for them nor has tt modules.
	withoutExternalModules bool
	// integrity is the integrity provider tt runs with; nil is the disabled
	// one.
	integrity integrity.Provider
	// bundleSources are the sources of prebuilt archives tt runs with, if
	// bundleSourcesSet; the customer zone otherwise.
	bundleSources    []bundle.Source
	bundleSourcesSet bool
}

// Flavour is how a distribution of tt presents itself: its name and its
// version, in the help, in tt version and in the report of an internal
// error. The version the distribution's core is - the one [platform].tt
// constraints are checked against and the one written to the files tt
// generates - stays the core's.
type Flavour struct {
	// Title is the distribution's name: "Tarantool CLI EE". Empty means
	// tt's own, "Tarantool CLI"; any other title heads the root help.
	Title string
	// Version is the distribution's version. A zero Version is an unknown
	// one.
	Version VersionInfo
	// Edition, when set, follows the version tt version --short prints, as
	// semver build metadata: "ee" makes it 2.15.0+ee.
	Edition string
}

// VersionInfo describes what a build of a distribution was made from.
type VersionInfo struct {
	// Tag is the tag the build is at or descends from, as git describe
	// prints it: v2.15.0, or v2.15.0-3-gabc1234 for a commit past it. Only
	// its numeric part makes the version. Empty means the version is
	// unknown.
	Tag string
	// Commit is the abbreviated hash of the commit built.
	Commit string
	// CommitsSinceTag is the number of commits between Tag and Commit. When
	// it is not zero tt version shows Tag as well.
	CommitsSinceTag int
	// Label, when set, follows the version: 2.15.0/label.
	Label string
}

// WithFlavour makes tt present itself as the distribution flavour
// describes. Without it tt presents itself as tt.
func WithFlavour(flavour Flavour) Option {
	return func(o *options) {
		o.flavour = version.Flavour{
			Title: flavour.Title,
			Version: &version.Info{
				Tag:             flavour.Version.Tag,
				Commit:          flavour.Version.Commit,
				CommitsSinceTag: flavour.Version.CommitsSinceTag,
				Label:           flavour.Version.Label,
			},
			Edition: flavour.Edition,
		}
	}
}

// WithoutExternalModules builds tt without external modules: tt does not
// look for them in TT_CLI_MODULES_PATH, has no tt modules command and lists
// no external commands in its help.
func WithoutExternalModules() Option {
	return func(o *options) {
		o.withoutExternalModules = true
	}
}

// WithIntegrity makes tt check integrity with provider: register the
// integrity flags it has (--integrity-check, --integrity-check-period,
// --with-integrity-check), check the files of the project and the binaries
// it runs, and sign and verify what it publishes to and reads from a
// configuration storage. Without it tt has the disabled provider of
// [integrity.NewDisabledProvider]: no integrity flags, no checks. A nil
// provider is the disabled one.
//
// The provider is the distribution's choice, made once, before any command
// is built; a module cannot change it.
func WithIntegrity(provider integrity.Provider) Option {
	return func(o *options) {
		o.integrity = provider
	}
}

// WithBundleSources makes sources the sources of prebuilt archives tt binary
// install and tt binary search ask for the products they have, in order:
// the first source with a product is the one asked for it, and no other.
// Without it tt has the customer zone of tarantool.io ([CustomerZone]), the
// debs of Tarantool on rws.tarantool.org ([RWS]) and the releases of tt on
// GitHub ([GitHubReleases]); with no sources tt installs Tarantool
// Enterprise, the SDK, TCM and tt-ee from --local-dir only and builds
// Tarantool Community and tt from source. --local-dir is not a source: tt
// always has it.
//
// The sources are the distribution's choice, made once, before any command
// is built; a module cannot change them.
func WithBundleSources(sources ...bundle.Source) Option {
	return func(o *options) {
		o.bundleSources = slices.Clone(sources)
		o.bundleSourcesSet = true
	}
}

// CustomerZone returns the customer zone of tarantool.io: the source of the
// archives of Tarantool Enterprise, the SDK, TCM and tt-ee, which logs in
// with --credentials-file or TT_CLI_EE_USERNAME and TT_CLI_EE_PASSWORD.
func CustomerZone() bundle.Source {
	return customerzone.New()
}

// RWS returns the repository of the static deb packages of Tarantool 3 on
// rws.tarantool.org: the source of the prebuilt Tarantool Community that tt
// binary install takes for a release tag on Linux with glibc. Without a
// source of tarantool, tt builds every version of it from source.
func RWS() bundle.Source {
	return rws.New()
}

// GitHubReleases returns the releases of tt on GitHub: the source of the
// prebuilt tt that tt binary install takes for a release tag, and of the
// latest release it installs by default. Without a source of tt, tt builds
// every version of it from source, and the default version is the newest
// tag.
func GitHubReleases() bundle.Source {
	return ghrelease.New()
}

// sources returns the sources of prebuilt archives config sets.
func (o options) sources() []bundle.Source {
	if !o.bundleSourcesSet {
		return []bundle.Source{CustomerZone(), RWS(), GitHubReleases()}
	}

	return o.bundleSources
}

// Main builds tt from modules, runs the command line in os.Args and returns
// the process exit code, having reported the error tt failed with. It may be
// called once per process.
//
// It boots tt - the integrity provider, global flags, logging - and calls the constructors in the
// order of their names, then hangs their commands, configures tt, hangs the
// external modules and runs the command. An external module named like a top-level
// command takes its place, whoever built it, unless -I is given. Services
// other than Log are usable from the moment tt is configured. A constructor
// that panics, a mount the tree cannot hold, a failure to configure tt are
// reported and end tt with a failure before any command runs; a panic
// anywhere is reported as an internal error.
//
//nolint:nonamedreturns // The deferred recover sets the exit code.
func Main(modules Modules, opts ...Option) (code int) {
	var config options

	for _, opt := range opts {
		opt(&config)
	}

	defer func() {
		if r := recover(); r != nil {
			err := util.InternalError("Unhandled internal error: %s",
				config.flavour.GetVersion, r)
			exitcode.Report(err)

			code = exitcode.Code(err)
		}
	}()

	ready := &atomic.Bool{}

	_, err := build(os.Args[1:], modules, ready, config)
	if err != nil {
		exitcode.Report(err)

		return exitcode.Code(err)
	}

	ready.Store(true)

	return cmd.Run()
}

// build boots tt as config says with the command-line arguments args, hangs
// the commands of modules, whose Services are ready once ready is set,
// configures tt and hangs the external modules. It returns the root, ready
// to run.
func build(
	args []string, modules Modules, ready *atomic.Bool, config options,
) (*cobra.Command, error) {
	root, err := cmd.Boot(cmd.BootOptions{
		Args: args, Flavour: config.flavour, Integrity: config.integrity,
		BundleSources: config.sources(), Modules: moduleTable(modules),
	})
	if err != nil {
		return nil, err
	}

	entries, backends, err := construct(modules, ready, config.flavour.GetVersion)
	if err != nil {
		return nil, err
	}

	buildreg.SetProcess(backends)

	registry, err := mount.Hang(root, entries, reserved())
	if err != nil {
		return nil, err
	}

	err = cmd.Configure()
	if err != nil {
		return nil, err
	}

	var external []cmd.ExternalCommand

	if !config.withoutExternalModules {
		// After Configure: the files of the modules are read through the
		// integrity checks it sets up.
		external, err = mountExternalModules(root, registry, args)
		if err != nil {
			return nil, err
		}
	}

	cmd.ConfigureHelp(external)

	return root, nil
}

// mountExternalModules hangs the external modules TT_CLI_MODULES_PATH lists
// on root, whose commands registry records, and tt modules, and returns the
// external commands the root help lists. args is the command line tt runs:
// the modules describe themselves for a completion of a command name it
// asks for, and otherwise only for the help that lists them.
func mountExternalModules(
	root *cobra.Command, registry *mount.Registry, args []string,
) ([]cmd.ExternalCommand, error) {
	modules, err := extmod.Mount(root, extmod.Options{
		Path:          os.Getenv(extmod.PathEnv),
		Open:          integrityChecks{}.Open,
		ForceInternal: cmd.GetCmdCtxPtr().Cli.ForceInternal,
		Registry:      registry,
		Reserved:      reserved(),
		Log:           log.Logger(),
		Streams:       output.StdStreams(),
		CacheDir:      extmod.DefaultCacheDir(),
		Args:          args,
	})
	if err != nil {
		return nil, err
	}

	external := make([]cmd.ExternalCommand, 0, len(modules))

	for _, module := range modules {
		external = append(external, cmd.ExternalCommand{Name: module.Name, Help: module.Help})
	}

	return external, nil
}

// construct calls the constructor of every module, in the order of their
// names, and returns their mounts and the registry of their build backends,
// with their file checks: the core has no backend of its own, a tt builds
// with those of its modules, the standard module build's for one. A
// constructor that panics is an internal error naming its module and the
// version getVersion reports; a constructor of a type the core does not
// call, and a backend or a file check the registry refuses, is an error
// naming its module. The other constructors are still called, so that every
// such error is reported at once.
func construct(
	modules Modules, ready *atomic.Bool, getVersion util.VersionFunc,
) ([]mount.Entry, *buildreg.Registry, error) {
	var (
		entries []mount.Entry
		errs    []error
	)

	// The backends of each module come in its order, the modules in the order
	// of their names: the order the messages that list backends list them in.
	backends := buildreg.New()

	for _, name := range slices.Sorted(maps.Keys(modules)) {
		module, err := callConstructor(name, modules[name], newServices(name, ready),
			getVersion)
		if err != nil {
			errs = append(errs, err)

			continue
		}

		for _, m := range module.Commands {
			entries = append(entries, mount.Entry{
				Module: name,
				Path:   m.Path,
				Cmd:    m.Cmd,
				Legacy: m.Cmd != nil && m.Cmd.Annotations[cmd.LegacyAnnotation] == "true",
			})
		}

		err = backends.Add(name, module.Backends, module.FileChecks)
		if err != nil {
			errs = append(errs, err)
		}
	}

	return entries, backends, errors.Join(errs...)
}

// moduleTable returns modules in the order of their names, each with the
// package of its constructor, for tt version --modules.
func moduleTable(modules Modules) []version.Module {
	table := make([]version.Module, 0, len(modules))

	for _, name := range slices.Sorted(maps.Keys(modules)) {
		table = append(table, version.Module{
			Name: name, Package: constructorPackage(modules[name]),
		})
	}

	return table
}

// constructorPackage returns the import path of the package that defines
// ctor, or "" when ctor is nil or the runtime does not know it. The runtime
// names a function by its package path and its name - path/to/pkg.New, or
// path/to/pkg.New.func1 for a closure - and the path may have dots in its
// last element only before the name.
func constructorPackage(ctor any) string {
	value := reflect.ValueOf(ctor)
	if value.Kind() != reflect.Func || value.IsNil() {
		return ""
	}

	fn := runtime.FuncForPC(value.Pointer())
	if fn == nil {
		return ""
	}

	name := fn.Name()

	slash := strings.LastIndex(name, "/")
	dot := strings.Index(name[slash+1:], ".")

	if dot < 0 {
		return name
	}

	return name[:slash+1+dot]
}

var (
	// errNoConstructor reports a module listed without a constructor.
	errNoConstructor = errors.New("no constructor")
	// errConstructorType reports a module listed with a value the core does
	// not call.
	errConstructorType = errors.New("the constructor is not a func(sdk.Services) " +
		"[]sdk.Mount or a func(sdk.Services) sdk.Module")
)

// callConstructor calls ctor, the constructor of the module name, and
// returns what the module contributes: the commands of an sdk.Constructor,
// everything an sdk.ModuleConstructor returns. A panic is an internal error
// naming the module and the version getVersion reports.
func callConstructor(
	name string, ctor any, services sdk.Services, getVersion util.VersionFunc,
) (_ sdk.Module, err error) {
	construct, err := moduleConstructor(name, ctor)
	if err != nil {
		return sdk.Module{}, err
	}

	defer func() {
		if r := recover(); r != nil {
			err = util.InternalError("module %q panicked while building its commands: %v",
				getVersion, name, r)
		}
	}()

	return construct(services), nil
}

// moduleConstructor returns ctor, the constructor of the module name, as an
// sdk.ModuleConstructor: an sdk.Constructor contributes its commands alone.
// A nil constructor and a value of another type are errors naming the
// module.
func moduleConstructor(name string, ctor any) (func(sdk.Services) sdk.Module, error) {
	if value := reflect.ValueOf(ctor); !value.IsValid() ||
		value.Kind() == reflect.Func && value.IsNil() {
		return nil, fmt.Errorf("module %q: %w", name, errNoConstructor)
	}

	// A function in the table keeps its own type: the named one of the SDK,
	// or the bare func type of a function declared with that signature.
	switch ctor := ctor.(type) {
	case sdk.Constructor:
		return commandsOnly(ctor), nil
	case func(sdk.Services) []sdk.Mount:
		return commandsOnly(ctor), nil
	case sdk.ModuleConstructor:
		return ctor, nil
	case func(sdk.Services) sdk.Module:
		return ctor, nil
	default:
		return nil, fmt.Errorf("module %q: %w: it is a %T", name, errConstructorType, ctor)
	}
}

// commandsOnly is the module of the sdk.Constructor ctor: its commands.
func commandsOnly(ctor func(sdk.Services) []sdk.Mount) func(sdk.Services) sdk.Module {
	return func(services sdk.Services) sdk.Module {
		return sdk.Module{Commands: ctor(services), Backends: nil, FileChecks: nil}
	}
}

// reserved returns what no module may take: the command names cobra uses at
// the root, and the flags every command answers to (-h) or that tt reserves
// for itself (-C).
func reserved() mount.Reserved {
	flags := pflag.NewFlagSet("reserved", pflag.ContinueOnError)
	flags.BoolP("help", "h", false, "")
	flags.StringP("directory", "C", "", "")

	return mount.Reserved{
		Names: []string{"help", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd},
		Flags: flags,
	}
}

// Builtin is the module of tt's own commands: the commands tt had before it
// was built from modules, each mounted at the root as it is.
func Builtin(sdk.Services) []sdk.Mount {
	commands := cmd.BuiltinCommands()
	mounts := make([]sdk.Mount, 0, len(commands))

	for _, command := range commands {
		mounts = append(mounts, sdk.Mount{Path: "", Cmd: command})
	}

	return mounts
}
