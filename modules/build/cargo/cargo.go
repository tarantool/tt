// Package cargo is the cargo build backend: the library of a Rust package
// built as a cdylib, which Tarantool loads as a native module, copied into
// the directory of the modules of the build under the name module gives
// it, and a binary of the package, copied into the directory of the
// programs under its bin name. A block that names module builds the
// module, one that names bin builds the binary, one that names both builds
// both, and one that names neither builds the library under its own name.
//
// Where cargo puts what it built depends on the target, the profile and the
// target directory the project or the environment configures, so the paths
// are taken from what cargo reports with --message-format, never guessed.
//
// Every build is made with --locked, from the versions the Cargo.lock of the
// workspace pins, as a build of the project is made from the versions its
// lock pins: a package without a Cargo.lock is refused before anything is
// built.
//
// A build is made without tt too (build.Backend.Exports): the script of its
// export runs the cargo Run runs, for the machine it runs on, and takes
// what it built from the target directory of its own, so that LuaRocks
// builds the source rock of a package of cargo as tt does.
//
// The package depends on the standard library and the contract of a build
// backend (github.com/tarantool/tt/sdk/build/v3) only.
package cargo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/tarantool/tt/sdk/build/v3"
)

// Name is the name of the cargo backend.
const Name = "cargo"

// cargoTool is the program the backend runs.
const cargoTool = "cargo"

// DefaultProfile is the cargo profile a build is made with when its block
// names none.
const DefaultProfile = "release"

// lockfileName is the lock of the versions of a cargo workspace, beside the
// Cargo.toml of its root.
const lockfileName = "Cargo.lock"

// targetDirName is the directory of the state of the build of a project
// (build.Dirs.State) the cargo builds of the project share as their target
// directory, as cargo builds the packages of a workspace in one: a module
// and a program of one crate, or of one workspace, share the dependencies
// compiled once. Cargo keeps what it builds of each package and profile
// apart in it, and locks it while it builds.
const targetDirName = "cargo"

const (
	// darwinOS is the GOOS spelling of macOS.
	darwinOS = "darwin"
	// linuxModuleExt and darwinModuleExt are the extensions of the library
	// cargo builds.
	linuxModuleExt  = ".so"
	darwinModuleExt = ".dylib"
)

// cargoArches maps a GOARCH to the architecture of a Rust target triple.
var cargoArches = map[string]string{
	"amd64": "x86_64",
	"arm64": "aarch64",
}

var (
	// ErrStaticDarwin reports a static program for darwin: macOS has no
	// static libSystem to link against, so a static program cannot be made
	// there.
	ErrStaticDarwin = errors.New("a static program cannot be built for darwin")
	// errUnsupportedTarget reports a platform cargo is not mapped to a target
	// for.
	errUnsupportedTarget = errors.New("no cargo target for the platform")
	// errNoArtifact reports a cargo build that reported nothing it was asked
	// to build.
	errNoArtifact = errors.New("cargo reported no executable")
	// ErrNoLockfile reports a package whose workspace has no Cargo.lock: the
	// build is made with --locked, from the versions it pins.
	ErrNoLockfile = errors.New("the cargo package has no " + lockfileName)
	// errNoWorkspace reports a cargo locate-project that named no Cargo.toml.
	errNoWorkspace = errors.New("cargo locate-project named no Cargo.toml of the workspace")
)

var (
	// programNameRe is the shape of the name of a program: a plain file
	// name, which tt instance finds in .rocks/bin/ by the binary of an
	// instance description given without a slash.
	programNameRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._+-]*$`)
	// profileRe is the shape cargo allows a profile name.
	profileRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	// moduleRe is the shape of the module a cargo build makes: the file is
	// <module>.so in the namespace of the component, and the module is a
	// name of require and of the C functions of box.schema.func.create, so
	// no dot.
	moduleRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// Backend returns the cargo backend.
func Backend() build.Backend {
	return build.Backend{
		Name:        Name,
		Produces:    []build.Result{build.Module, build.Program},
		Config:      func() any { return new(Config) },
		New:         build.Typed(newBuild),
		Incremental: false,
		OutputFrom:  build.OutputNone,
		// The target directory cargo makes in the component when it is run
		// by hand holds the library and the proc-macros of the
		// dependencies, which are no files of the package: the build takes
		// what it built from the target directory it builds in.
		Exclude:        []string{"/target/"},
		NoSourceLayout: false,
		Hook:           false,
		// rustc builds for the Rust target of another platform, and zig cc
		// links for another Linux one (cross.go).
		Cross: true,
		// The script of a build runs the cargo Run runs (Export).
		Exports: true,
	}
}

// Config are the fields of a cargo build block.
type Config struct {
	// Module builds the library of the package as the module of this
	// name. A block that names neither module nor bin builds the library
	// under its own name.
	Module string `toml:"module"`
	// Package is the cargo package that holds the binary or the library.
	Package string `toml:"package"`
	// Bin builds the binary of this name, the program of the same name.
	// A block of a component of kind = "executable" (manifest_version 0.1,
	// deprecated) that names neither builds the binary named after the
	// component.
	Bin string `toml:"bin"`
	// Features are the features of the package enabled.
	Features []string `toml:"features"`
	// Profile is the profile built, release by default.
	Profile string `toml:"profile"`
}

// newBuild checks a cargo build block of the component, the shapes of its
// fields, and picks what it builds: the module when the block names it,
// the binary when it names it. One that names neither builds the library
// under its own name, or, for a component that wants programs alone
// (build.Component.Wants), the binary named after the component.
func newBuild(config *Config, component build.Component, common build.Common) (
	build.Build, error,
) {
	err := checkConfig(*config)
	if err != nil {
		return nil, err
	}

	module, bin := config.Module != "", config.Bin

	if !module && bin == "" {
		if slices.Equal(component.Wants, []build.Result{build.Program}) {
			bin = component.Name
		} else {
			module = true
		}
	}

	return cargoBuild{config: *config, bin: bin, module: module, static: common.Static}, nil
}

// checkConfig checks the shapes of the fields of a cargo build.
func checkConfig(config Config) error {
	if config.Bin != "" && !programNameRe.MatchString(config.Bin) {
		return build.FieldErrorf("bin", "%q is not a file name", config.Bin)
	}

	if config.Module != "" && !moduleRe.MatchString(config.Module) {
		return build.FieldErrorf("module", "%q is not a module name: a letter or _, "+
			"then letters, digits and _", config.Module)
	}

	for _, feature := range config.Features {
		if feature == "" || strings.ContainsAny(feature, ", \t\n") {
			return build.FieldErrorf("features", "%q is not a feature name", feature)
		}
	}

	if config.Profile != "" && !profileRe.MatchString(config.Profile) {
		return build.FieldErrorf("profile", "%q is not a profile name", config.Profile)
	}

	return nil
}

// cargoBuild is a checked cargo build block.
type cargoBuild struct {
	config Config
	// bin is the binary built; empty for none.
	bin string
	// module is set for a build of the library, as a module.
	module bool
	static bool
}

// Produces names what the build makes: a module, a program or both.
func (b cargoBuild) Produces() []build.Result {
	var results []build.Result

	if b.module {
		results = append(results, build.Module)
	}

	if b.bin != "" {
		results = append(results, build.Program)
	}

	return results
}

// Programs names the program the build makes, if it builds one.
func (b cargoBuild) Programs() ([]string, bool) {
	if b.bin == "" {
		return nil, true
	}

	return []string{b.bin}, true
}

// Preflight checks that a static program is not asked for darwin, that the
// platform has a target, that cargo is in the PATH of the build, that the
// Rust targets of the build are installed and, for another platform than
// the machine tt runs on, that it can be linked (checkTargets), that the
// workspace of the package has a Cargo.lock (findLockfile), and that cargo
// can tell the package the block builds (checkPackage).
func (b cargoBuild) Preflight(ctx context.Context, c *build.Context) error {
	if b.static && b.bin != "" && c.Target.OS == darwinOS {
		return fmt.Errorf("%w: static = true needs a linux build", ErrStaticDarwin)
	}

	_, err := b.target(c.Target, b.bin != "")
	if err != nil {
		return err
	}

	_, err = c.LookPath(cargoTool)
	if err != nil {
		return fmt.Errorf("%w: the %s backend runs %q, which is not in PATH",
			build.ErrNoTool, Name, cargoTool)
	}

	err = b.checkTargets(ctx, c)
	if err != nil {
		return err
	}

	lockfile, err := findLockfile(ctx, c)
	if err != nil {
		return err
	}

	return checkPackage(ctx, c, b.config, b.module, lockfile)
}

// metadata is the part of what cargo metadata --no-deps prints that the
// backend reads: the packages of the workspace, its members, and the
// Cargo.toml of each.
type metadata struct {
	Packages      []metadataPackage `json:"packages"`
	WorkspaceRoot string            `json:"workspace_root"`
}

// metadataPackage is a package of cargo metadata: its name and its
// Cargo.toml.
type metadataPackage struct {
	Name         string `json:"name"`
	ManifestPath string `json:"manifest_path"`
}

// plainSpecRe is the shape of a package specification of cargo that names
// the package by its name, before an @<version>: one of a URL or a glob is
// left to cargo.
var plainSpecRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// checkPackage checks, before anything is built, that cargo can tell the
// package the block of config builds, as package names it or as the working
// directory does, with what it would say otherwise left to cargo:
//
//   - a block of no package that builds the library, module, in a directory whose
//     Cargo.toml - the nearest one, which cargo locate-project names - is
//     the root of a workspace with no package of its own, a virtual
//     manifest, which cargo rustc refuses: the block is to name the package.
//     The binary is found by cargo build --bin among the packages of the
//     workspace, which needs none;
//   - a package of a plain name that is no member of the workspace and no
//     package lockfile, its Cargo.lock, pins: cargo would say no more than
//     that the specification matches no package.
func checkPackage(ctx context.Context, c *build.Context, config Config, module bool,
	lockfile string,
) error {
	if config.Package == "" && !module {
		return nil
	}

	out, err := c.Output(command(ctx, c, "metadata", "--no-deps", "--format-version", "1"))
	if err != nil {
		return fmt.Errorf("reading the members of the cargo workspace: %w", err)
	}

	var meta metadata

	err = json.Unmarshal(out, &meta)
	if err != nil {
		return fmt.Errorf("reading what cargo metadata printed: %w", err)
	}

	members := make([]string, 0, len(meta.Packages))
	for _, pkg := range meta.Packages {
		members = append(members, pkg.Name)
	}

	slices.Sort(members)

	if config.Package == "" {
		return checkVirtual(ctx, c, meta, members)
	}

	name, _, _ := strings.Cut(config.Package, "@")
	if !plainSpecRe.MatchString(name) || slices.Contains(members, name) {
		return nil
	}

	lock, err := os.ReadFile(lockfile)
	if err != nil {
		return fmt.Errorf("reading %s: %w", lockfile, err)
	}

	if slices.Contains(lockedPackages(lock), name) {
		return nil
	}

	return build.FieldErrorf("package", "%q is no member of the cargo workspace of %s, "+
		"nor a package its %s pins: %s", config.Package, meta.WorkspaceRoot, lockfileName,
		membersText(members))
}

// checkVirtual checks that the Cargo.toml of the working directory, the
// nearest one, is that of a package of meta, the workspace: cargo rustc,
// which builds the library, runs against one package only.
func checkVirtual(ctx context.Context, c *build.Context, meta metadata, members []string) error {
	out, err := c.Output(command(ctx, c, "locate-project", "--message-format", "plain"))
	if err != nil {
		return fmt.Errorf("finding the Cargo.toml of the cargo package: %w", err)
	}

	manifest := strings.TrimSpace(string(out))

	if slices.ContainsFunc(meta.Packages, func(pkg metadataPackage) bool {
		return pkg.ManifestPath == manifest
	}) {
		return nil
	}

	return build.FieldErrorf("package", "the Cargo.toml of %s %s; %s", filepath.Dir(manifest),
		virtualText, membersText(members))
}

// virtualText says, after the directory of a Cargo.toml, that it is a
// virtual manifest, which builds no library, and what the block is to name.
const virtualText = "is the root of a cargo workspace with no package of its own, and " +
	"cargo builds the library of a package: name the package to build, package = \"<name>\""

// membersText says what the members of a workspace are, members sorted.
func membersText(members []string) string {
	if len(members) == 0 {
		return "the workspace has no members"
	}

	return "the members of the workspace are " + strings.Join(members, ", ")
}

// lockedPackages returns the names of the packages lock, a Cargo.lock, pins:
// name = "<name>" of each [[package]].
func lockedPackages(lock []byte) []string {
	var names []string

	for line := range strings.Lines(string(lock)) {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), `name = "`)
		if !ok {
			continue
		}

		value, ok = strings.CutSuffix(value, `"`)
		if ok {
			names = append(names, value)
		}
	}

	return names
}

// findLockfile returns the Cargo.lock of the workspace of the package in the
// working directory, beside the Cargo.toml of its root, which cargo
// locate-project --workspace names. The build is made with --locked, which
// fails on a lock that is missing or stale, and a missing one is told here,
// before anything is built, with the command that writes it.
func findLockfile(ctx context.Context, c *build.Context) (string, error) {
	out, err := c.Output(command(ctx, c, "locate-project", "--workspace",
		"--message-format", "plain"))
	if err != nil {
		return "", fmt.Errorf("finding the root of the cargo workspace: %w", err)
	}

	manifest := strings.TrimSpace(string(out))
	if !filepath.IsAbs(manifest) {
		return "", fmt.Errorf("%w: %q", errNoWorkspace, manifest)
	}

	root := filepath.Dir(manifest)
	lockfile := filepath.Join(root, lockfileName)

	_, err = os.Stat(lockfile)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%w in %s: the build is made with --locked, from the versions "+
			"%s pins; run cargo generate-lockfile there, and keep %s with the sources",
			ErrNoLockfile, root, lockfileName, lockfileName)
	}

	if err != nil {
		return "", fmt.Errorf("reading the %s of %s: %w", lockfileName, root, err)
	}

	return lockfile, nil
}

// Run builds the module (see runModule), then the binary (see runBinary),
// as the block asks for them, from the crates of the mirror of the build
// when it has one (vendoredArgs).
func (b cargoBuild) Run(ctx context.Context, c *build.Context) error {
	err := b.Preflight(ctx, c)
	if err != nil {
		return err
	}

	sources, err := vendoredArgs(ctx, c)
	if err != nil {
		return err
	}

	if b.module {
		err = b.runModule(ctx, c, sources)
		if err != nil {
			return explainVendored(err, c)
		}
	}

	if b.bin == "" {
		return nil
	}

	return explainVendored(b.runBinary(ctx, c, sources), c)
}

// Vendor downloads the crates the Cargo.lock of the workspace of the package
// pins, of crates.io and of git, into dir, as cargo vendor vendors them,
// with the source configuration of cargo, a mirror of crates.io say, as
// cargo builds with it: --versioned-dirs puts each crate into
// <name>-<version>/ of its own, which the components of every project of the
// mirror share, and --no-delete keeps what is there. A package without a
// Cargo.lock fails it (findLockfile), and one the Cargo.toml no longer
// matches fails as the build does (--locked).
func (b cargoBuild) Vendor(ctx context.Context, c *build.Context, dir string) error {
	_, err := c.LookPath(cargoTool)
	if err != nil {
		return fmt.Errorf("%w: the %s backend runs %q, which is not in PATH",
			build.ErrNoTool, Name, cargoTool)
	}

	_, err = findLockfile(ctx, c)
	if err != nil {
		return err
	}

	// cargo vendor prints the configuration of the sources it vendored to
	// stdout, which the build makes itself (vendoredArgs), and what it
	// vendors to stderr.
	_, err = c.Output(command(ctx, c, "vendor", "--locked", "--versioned-dirs", "--no-delete",
		"--respect-source-config", dir))

	return err
}

// vendoredSource is the name of the source of the crates of a mirror in the
// configuration a build from it gives cargo.
const vendoredSource = "tt-vendored"

// vendoredArgs are the options of cargo of a build from the crates of the
// mirror of its rock servers (build.Context.Vendored), which Vendor
// downloaded: --offline, so that cargo downloads nothing, and, through
// --config, so that no configuration of the sources is written, the
// replacement of crates.io and of every git repository the Cargo.lock of the
// workspace names (gitSources) by the directory of the mirror, as cargo
// vendor prints it. None for a build of no mirror.
func vendoredArgs(ctx context.Context, c *build.Context) ([]string, error) {
	if c.Vendored == "" {
		return nil, nil
	}

	lockfile, err := findLockfile(ctx, c)
	if err != nil {
		return nil, err
	}

	lock, err := os.ReadFile(lockfile)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", lockfile, err)
	}

	replace := "replace-with=" + tomlString(vendoredSource)

	args := []string{
		"--offline",
		"--config", "source.crates-io." + replace,
		"--config", "source." + vendoredSource + ".directory=" + tomlString(c.Vendored),
	}

	for _, source := range gitSources(lock) {
		key := "source." + tomlString(source.id) + "."

		args = append(args, "--config", key+"git="+tomlString(source.url))

		if source.ref != "" {
			args = append(args, "--config", key+source.kind+"="+tomlString(source.ref))
		}

		args = append(args, "--config", key+replace)
	}

	return args, nil
}

// explainVendored adds to the failure err of a build from the crates of a
// mirror where they were taken from, and what fills the mirror: a crate the
// Cargo.lock pins that the mirror lacks fails the build.
func explainVendored(err error, c *build.Context) error {
	if err == nil || c.Vendored == "" {
		return err
	}

	return fmt.Errorf("%w; the build takes the crates from %s, offline, which tt package "+
		"download fills from the %s of the package: run it again after a change of the lock",
		err, c.Vendored, lockfileName)
}

// gitSource is a git repository the Cargo.lock of a workspace takes crates
// from.
type gitSource struct {
	// id is the source as Cargo.lock names it, but the commit:
	// git+<url>?<kind>=<ref>, the name of the source in the configuration
	// of cargo.
	id string
	// url is the repository.
	url string
	// kind is the reference the dependency names, branch, tag or rev, and
	// ref its value; both are empty for the default branch.
	kind, ref string
}

// gitSources returns the git repositories of the crates of lock, a
// Cargo.lock, in order and without repeats: source = "git+<url>?<kind>=<ref>
// #<commit>" of each package, the commit pinned. A source of another form is
// left out.
func gitSources(lock []byte) []gitSource {
	var sources []gitSource

	for line := range strings.Lines(string(lock)) {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), `source = "git+`)
		if !ok {
			continue
		}

		value, ok = strings.CutSuffix(value, `"`)
		if !ok {
			continue
		}

		value, _, _ = strings.Cut(value, "#")

		source := gitSource{id: "git+" + value, url: value, kind: "", ref: ""}

		if url, query, ok := strings.Cut(value, "?"); ok {
			source.url = url

			kind, ref, _ := strings.Cut(query, "=")
			if !slices.Contains([]string{"branch", "tag", "rev"}, kind) {
				continue
			}

			source.kind, source.ref = kind, ref
		}

		if !slices.ContainsFunc(sources, func(other gitSource) bool {
			return other.id == source.id
		}) {
			sources = append(sources, source)
		}
	}

	return sources
}

// tomlString is s as a basic string of TOML, which cargo reads --config in:
// a string of JSON is one.
func tomlString(s string) string {
	quoted, err := json.Marshal(s)
	if err != nil {
		return strconv.Quote(s)
	}

	return string(quoted)
}

// runBinary builds the binary in the working directory as
// cargo build --profile <profile> --bin <bin> and copies it to
// <programs>/<bin>; sources are the options of the crates of a mirror
// (vendoredArgs), and a build for another Linux platform links with zig
// (crossArgs).
func (b cargoBuild) runBinary(ctx context.Context, c *build.Context, sources []string) error {
	target, err := b.target(c.Target, true)
	if err != nil {
		return err
	}

	options, env, err := crossArgs(ctx, c, target)
	if err != nil {
		return err
	}

	cmd := command(ctx, c, b.args(target, c.Jobs, slices.Concat(sources, options))...)

	cmd.Env = append(cmd.Env, env...)

	stdout, err := c.Output(cmd)
	if err != nil {
		if b.static {
			return fmt.Errorf("%w; a static build is made for the target %s, "+
				"which rustup target add %s installs", err, target, target)
		}

		return err
	}

	executable, err := findExecutable(stdout, b.bin)
	if err != nil {
		return err
	}

	err = build.CopyFile(filepath.Join(c.Dirs.Programs, b.bin), executable)
	if err != nil {
		return fmt.Errorf("copy the binary %q: %w", executable, err)
	}

	return nil
}

// runModule builds the library of the package in the working directory as a
// cdylib, which Tarantool loads as a native module - with require, and as
// the module of C stored procedures - and copies it to
// <output>/<module><ext>: module is the name of the library unless the
// block names another, and the extension .so, .dylib on macOS.
//
// cargo rustc --crate-type cdylib builds a cdylib whatever crate-type the
// package declares, and passes the link arguments of macOS to the library
// alone: its symbols of Tarantool are left to the loader, -undefined
// dynamic_lookup, as those of a C module are, and the dependencies are built
// as cargo builds them anyway. sources are the options of the crates of a
// mirror (vendoredArgs), and a build for another Linux platform links with
// zig (crossArgs).
func (b cargoBuild) runModule(ctx context.Context, c *build.Context, sources []string) error {
	target, err := b.target(c.Target, false)
	if err != nil {
		return err
	}

	options, env, err := crossArgs(ctx, c, target)
	if err != nil {
		return err
	}

	cmd := command(ctx, c,
		b.moduleArgs(target, c.Target.OS, c.Jobs, slices.Concat(sources, options))...)

	cmd.Env = append(cmd.Env, env...)

	stdout, err := c.Output(cmd)
	if err != nil {
		return err
	}

	library, name, err := findLibrary(stdout)
	if err != nil {
		return err
	}

	module := b.config.Module
	if module == "" {
		module = name
	}

	err = build.CopyFile(filepath.Join(c.Dirs.Modules, module+c.Target.ModuleExt()), library)
	if err != nil {
		return fmt.Errorf("copy the library %q: %w", library, err)
	}

	return nil
}

// targetDirKeys are the environment variables that name the target
// directory of cargo: CARGO_TARGET_DIR, and the build.target-dir setting of
// the cargo configuration as an environment variable.
var targetDirKeys = []string{"CARGO_TARGET_DIR", "CARGO_BUILD_TARGET_DIR"}

// command is cargo with args in c, with CARGO_TARGET_DIR in the state of the
// build of the project, so that the build leaves no target/ in the sources -
// another checkout's, for a path dependency. A target directory the
// environment of the build names, in env of the block or the environment tt
// runs in, is the user's choice and is kept; build.target-dir of the cargo
// configuration of the sources gives way, CARGO_TARGET_DIR winning over it.
// Where the target directory is makes no difference to the backend: it
// takes what cargo built from the paths cargo reports. Every command of the
// build is made so, those that build nothing too: cargo refuses to run with
// an empty CARGO_TARGET_DIR.
func command(ctx context.Context, c *build.Context, args ...string) *exec.Cmd {
	cmd := c.Command(ctx, cargoTool, args...)

	for _, key := range targetDirKeys {
		if value, ok := build.LookupEnv(cmd.Env, key); ok && value != "" {
			return cmd
		}
	}

	cmd.Env = append(cmd.Env, "CARGO_TARGET_DIR="+filepath.Join(c.Dirs.State, targetDirName))

	return cmd
}

// messageFormat is the option of cargo that has it print what it built as
// JSON messages, which the backend reads (scanMessages).
const messageFormat = "--message-format=json-render-diagnostics"

// args builds the cargo build argv, with the number of jobs of jobsArgs,
// from the versions Cargo.lock pins (--locked), with the options of cargo
// options last. Diagnostics are rendered by cargo to stderr as usual, and
// only the JSON messages go to stdout.
func (b cargoBuild) args(target string, jobs int, options []string) []string {
	args := append([]string{
		"build", "--profile", b.profile(), "--bin", b.bin, "--locked", messageFormat,
	}, b.selection(target)...)

	args = append(args, jobsArgs(jobs)...)

	return append(args, options...)
}

// moduleArgs builds the cargo rustc argv of the library of a module
// component, for goos, with the number of jobs of jobsArgs, from the versions
// Cargo.lock pins (--locked), with the options of cargo options after the
// others.
func (b cargoBuild) moduleArgs(target, goos string, jobs int, options []string) []string {
	args := []string{
		"rustc", "--lib", "--crate-type", "cdylib", "--profile", b.profile(), "--locked",
		messageFormat,
	}

	args = append(args, b.selection(target)...)
	args = append(args, jobsArgs(jobs)...)
	args = append(args, options...)

	if goos == darwinOS {
		args = append(args, "--", "-C", "link-arg=-undefined", "-C", "link-arg=dynamic_lookup")
	}

	return args
}

// jobsArgs is the part of a cargo argv that says how many jobs it runs at
// once: -j <jobs>, the Jobs of the build (build.Context.Jobs), when they
// are set, and nothing otherwise, so that cargo runs as many as its own
// configuration says, build.jobs or CARGO_BUILD_JOBS, one a CPU by default.
func jobsArgs(jobs int) []string {
	if jobs <= 0 {
		return nil
	}

	return []string{"-j", strconv.Itoa(jobs)}
}

// profile is the profile of the build, release unless it names another.
func (b cargoBuild) profile() string {
	if b.config.Profile == "" {
		return DefaultProfile
	}

	return b.config.Profile
}

// selection is the part of a cargo argv that selects what to build: the
// package, the features and the target.
func (b cargoBuild) selection(target string) []string {
	var args []string

	if b.config.Package != "" {
		args = append(args, "--package", b.config.Package)
	}

	if len(b.config.Features) > 0 {
		args = append(args, "--features", strings.Join(b.config.Features, ","))
	}

	if target != "" {
		args = append(args, "--target", target)
	}

	return args
}

// target picks the --target of the build of the binary, for program, or of
// the module for platform, or none when cargo's own host target does.
//
// A static linux program is built for <arch>-unknown-linux-musl, which links
// the C library in: the gnu targets link glibc dynamically. A static module
// is not: Tarantool, which loads it, has its C library, and the build only
// checks that the module needs no other library. A build for the host takes
// no --target otherwise, so that the project's own configuration of its host
// builds applies; a build for another platform names the gnu or apple target
// of that platform.
func (b cargoBuild) target(platform build.Target, program bool) (string, error) {
	goos, goarch := platform.OS, platform.Arch

	arch, ok := cargoArches[goarch]
	if !ok {
		return "", fmt.Errorf("%w %s-%s", errUnsupportedTarget, goos, goarch)
	}

	host := goos == runtime.GOOS && goarch == runtime.GOARCH

	switch goos {
	case "linux":
		if b.static && program {
			return arch + "-unknown-linux-musl", nil
		}

		if host {
			return "", nil
		}

		return arch + "-unknown-linux-gnu", nil
	case darwinOS:
		if host {
			return "", nil
		}

		return arch + "-apple-darwin", nil
	default:
		return "", fmt.Errorf("%w %s-%s", errUnsupportedTarget, goos, goarch)
	}
}

// message is the part of a cargo JSON message the backend reads: a
// compiler-artifact message names the target it built and, for a binary, the
// executable it produced, and the files it produced.
type message struct {
	Reason string `json:"reason"`
	Target struct {
		Kind []string `json:"kind"`
		Name string   `json:"name"`
	} `json:"target"`
	Executable string   `json:"executable"`
	Filenames  []string `json:"filenames"`
}

// scanMessages calls visit with each JSON message of stdout. A line that is
// not a JSON message - a build script may print to stdout - is skipped.
func scanMessages(stdout []byte, visit func(msg message)) error {
	scanner := bufio.NewScanner(bytes.NewReader(stdout))
	scanner.Buffer(nil, len(stdout)+1)

	for scanner.Scan() {
		var msg message

		if json.Unmarshal(scanner.Bytes(), &msg) != nil {
			continue
		}

		visit(msg)
	}

	err := scanner.Err()
	if err != nil {
		return fmt.Errorf("reading the cargo messages: %w", err)
	}

	return nil
}

// findLibrary finds the cdylib cargo built among its JSON messages, and the
// name of its library. cargo reports a package after its dependencies, so the
// last cdylib is that of the package, should a dependency build one too.
func findLibrary(stdout []byte) (string, string, error) {
	library, name := "", ""

	err := scanMessages(stdout, func(msg message) {
		if msg.Reason != "compiler-artifact" || !slices.Contains(msg.Target.Kind, "cdylib") {
			return
		}

		for _, file := range msg.Filenames {
			ext := filepath.Ext(file)
			if ext == linuxModuleExt || ext == darwinModuleExt {
				library, name = file, msg.Target.Name
			}
		}
	})
	if err != nil {
		return "", "", err
	}

	if library == "" {
		return "", "", fmt.Errorf("%w for the library of the package", errNoArtifact)
	}

	return library, name, nil
}

// findExecutable finds the executable of the binary bin among the JSON
// messages cargo printed.
func findExecutable(stdout []byte, bin string) (string, error) {
	executable := ""

	err := scanMessages(stdout, func(msg message) {
		if msg.Reason == "compiler-artifact" && msg.Executable != "" &&
			msg.Target.Name == bin && slices.Contains(msg.Target.Kind, "bin") {
			executable = msg.Executable
		}
	})
	if err != nil {
		return "", err
	}

	if executable == "" {
		return "", fmt.Errorf("%w for the binary %q", errNoArtifact, bin)
	}

	return executable, nil
}
