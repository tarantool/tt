package cmd

import (
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/tarantool/tt/sdk/v3/bundle"
	"github.com/tarantool/tt/sdk/v3/output"
	"github.com/tarantool/tt/v3/cli/cmdcontext"
	"github.com/tarantool/tt/v3/cli/printing"
	"github.com/tarantool/tt/v3/cli/util"
	"github.com/tarantool/tt/v3/internal/binary"
	"github.com/tarantool/tt/v3/internal/binary/install"
	"github.com/tarantool/tt/v3/internal/binary/list"
	"github.com/tarantool/tt/v3/internal/binary/search"
	switcher "github.com/tarantool/tt/v3/internal/binary/switch"
	"github.com/tarantool/tt/v3/internal/binary/uninstall"
)

const (
	binarySwitchMaxArgs = 2
	sdkLowercaseAlias   = "sdk"
	sdkUppercaseAlias   = "SDK"
)

var (
	errNotSupportedProgram        = errors.New("not supported program: ")
	errFromBuildDirectoryRequired = errors.New("--from-build requires a non-empty directory")
	errIncludeDirWithoutFromBuild = errors.New("--include-dir requires --from-build")
)

var binarySupportedPrograms = []string{
	binary.ProgramCe.String(),
	binary.ProgramEe.String(),
	binary.ProgramTt.String(),
	binary.ProgramTtEe.String(),
	binary.ProgramTcm.String(),
	binary.ProgramSDK.String(),
}

// Unified product entries open separate edition menus.
var binarySwitchPrograms = slices.DeleteFunc(slices.Clone(binarySupportedPrograms),
	func(program string) bool {
		return program == binary.ProgramEe.String() || program == binary.ProgramTtEe.String()
	})

// binaryFunc implements a binary command with common options.
type binaryFunc[T any] func(binary.BinaryContext, T, *cmdcontext.CmdCtx, []string) error

// NewBinaryCmd creates the command for managing binaries and SDK installations.
func NewBinaryCmd() *cobra.Command {
	var (
		base         binary.BinaryContext
		scopeName    string
		installCtx   install.InstallCtx
		uninstallCtx uninstall.UninstallCtx
		searchCtx    = search.NewSearchCtx()
		listCtx      listOptions
		switchCtx    switcher.SwitchCtx
	)

	binaryCmd := &cobra.Command{
		Use:   "binary",
		Short: "Manage binaries and SDK bundles",
		Long: `Manage tt and tt Enterprise, Tarantool Community and Enterprise, TCM,
and SDK bundles.

Use --scope to choose where binaries are managed:
  project (default): .tarantool/ in the project directory: the current
    directory or its nearest parent with app.manifest.toml,
    .templates/<name>/instances.yaml or .templates/<name>/config.yaml; the
    current directory outside a project.
  user: $TT_USER_ROOT when set; otherwise
    Linux: $XDG_DATA_HOME/tarantool when XDG_DATA_HOME is an absolute path;
      otherwise ~/.local/share/tarantool.
    macOS: ~/Library/Application Support/tarantool.
  system: $TT_SYSTEM_ROOT when set; otherwise
    Linux: /opt/tarantool.
    macOS: /Library/Application Support/tarantool.
TT_USER_ROOT and TT_SYSTEM_ROOT must be absolute paths.

Each scope stores executables directly in
<root>/versions/<product>/<product>_<version>/, with Tarantool headers in include/tarantool.
Active executables are linked from <root>/bin/, and active Tarantool headers
from <root>/include/tarantool.

Tarantool CE and EE keep separate versions and share the active Tarantool links.
tt and tt-ee keep separate versions and share the active tt executable.

For project installations, run "source .env/activate.sh" in the project
directory to activate the installed binaries.

SDK installations select Tarantool Enterprise, tt Enterprise, TCM, and headers together.`,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			var err error

			base.Scope, err = binary.ParseScope(scopeName)
			if err != nil {
				return commandError(cmd, util.NewArgError(err.Error()))
			}

			return nil
		},
	}

	binaryCmd.PersistentFlags().StringVar(&scopeName, "scope", binary.ScopeProject.String(),
		"Scope: project, user or system")
	binaryCmd.PersistentFlags().BoolVarP(&base.Verbose, "verbose", "V", false,
		"Show diagnostic output and build commands")

	binaryCmd.AddCommand(
		newBinaryInstallCmd(&base, &installCtx),
		newBinaryUninstallCmd(&base, &uninstallCtx),
		newBinarySearchCmd(&base, &searchCtx),
		newBinaryListCmd(&base, &listCtx),
		newBinarySwitchCmd(&base, &switchCtx),
		newBinaryBuildCmd(&base),
		newBinaryWorkspaceCmd(&base),
	)

	return binaryCmd
}

// newBinaryInstallCmd creates install command.
func newBinaryInstallCmd(base *binary.BinaryContext,
	installCtx *install.InstallCtx,
) *cobra.Command {
	installCmd := &cobra.Command{
		Use:   "install",
		Short: "Install a program",
		Long: `Install tt, Tarantool, Enterprise, and TCM.

The installed version becomes active in the selected scope. See
"tt binary --help" for scope locations and the binary layout.

Project installations create .env/activate.sh and .env/deactivate.sh, and
activate.fish and deactivate.fish for fish, in the project directory once.
Source them to use the project binaries and headers or restore your shell environment.
Outside a project, the project scope is the current directory: the first
installation there says that it creates .tarantool/ and .env/ in it.

A build from source checks its dependencies first and names the packages
that are missing; --force skips the check. On an OS whose packages tt does
not know, tt asks whether to build without the check, and over an installed
master it asks whether to look for newer commits. It asks on a terminal
only, and --yes answers yes. Off a terminal or under --no-prompt, without
--yes, the build on an unknown OS fails and the installed master is kept.

In the project scope of a project, a product given no version is the version
app.manifest.lock pins (tt package resolve pins it): tarantool, or
tarantool-ee for an [ee] project, tt, and tcm.

A mirror tt package download made, among the rock servers of --registry,
TT_REGISTRIES or [platform].registries of the project, is asked first, with
no network, for every product it has a build of the version of, Community
tarantool and tt included: a prebuilt one, checked against the sha256 its
index lists. A version no mirror has is installed as without one.
`,
		Example: `# Install the latest Tarantool release for this project.
  $ tt binary install tarantool

  # Install the tarantool the lock pins from a mirror, with no network.
  $ tt binary install tarantool --registry ./mirror

  # Install tt for the current user.
  $ tt binary install tt --scope user

  # Install a local Enterprise archive system-wide.
  $ sudo tt binary install tarantool gc64-3.4.0-0-r60 \
      --scope system --local-dir ./bundles`,
	}
	installCmd.PersistentFlags().BoolVarP(&installCtx.Force, "force", "f", false,
		"Skip dependency checks, and the question of an unknown OS")
	installCmd.PersistentFlags().BoolVar(&installCtx.KeepTemp, "no-clean", false,
		"Keep temporary files")
	installCmd.PersistentFlags().BoolVar(&installCtx.Reinstall, "reinstall", false,
		"Reinstall an existing version")
	// The questions of an installation are confirmed as those of tt instance
	// are: with --yes, and on a terminal only.
	installCmd.PersistentFlags().BoolVarP(&instanceYes, "yes", "y", false,
		"Answer yes to the questions of the installation")
	addBinaryRegistryFlag(installCmd)

	installCtx.Confirm = confirm

	// Cobra traversal checks local flags before it merges persistent flags.
	installCmd.Flags().AddFlagSet(installCmd.PersistentFlags())

	tarantoolCmd := newInstallTarantoolCmd(base, installCtx)
	installCmd.AddCommand(
		newInstallTtCmd(base, installCtx),
		tarantoolCmd,
		newInstallTcmCmd(base, installCtx),
		newInstallTarantoolSDKCmd(base, installCtx),
	)
	tarantoolCmd.MarkFlagsMutuallyExclusive("from-build", "local-repo")

	return installCmd
}

// newInstallTtCmd creates a command to install tt.
func newInstallTtCmd(base *binary.BinaryContext,
	installCtx *install.InstallCtx,
) *cobra.Command {
	tntCmd := &cobra.Command{
		Use:   binary.ProgramTt.String() + " [version|commit|pull-request]",
		Short: "Install tt Community or Enterprise Edition",
		Long: `Install tt Community or Enterprise Edition.

Install prebuilt Community binaries from GitHub Releases: tt 3 is published
for Linux amd64/arm64 and macOS arm64 (tt 2 for macOS amd64 instead of arm64).
On other platforms, use --source-build to compile tt from source. Releases
without prebuilt archives are built from source automatically.
Use --source-build to always compile Community releases from source.

Bare versions select Community Edition: 3, 3.0, or 3.0.0. Append ce or ee to
select an edition explicitly: 3ce, 3.0ce, 3.0.0ce, 2ee, 2.15ee, or 2.15.0ee.
Omitting the version selects the latest Community release of tt 3: the newest
stable one, or the newest pre-release while tt 3 has none; tt 2 is installed
only by its version. Git commits, master, and pull requests also select
Community Edition. Use pr/<number> for a pull request.
Git commits, master, pull requests, and --local-repo select source builds automatically.

With --local-repo <dir>, <dir>/tt must be a local Git clone of the tt source
repository. With an ee version, --local-dir <dir> installs Enterprise Edition
from the standalone tt-ee-*.tar.gz archives in <dir>: 2.15ee --local-dir <dir>.
Enterprise search and installation are available only on Linux amd64.
Use "tt binary search tt" or "tt binary search tt-ee" to list available versions.`,
		Example: `# Install the latest tt release for the current user.
  $ tt binary install tt --scope user

  # Build tt from a pull request for this project.
  $ tt binary install tt pr/534

  # Build tt from a local source repository.
  $ tt binary install tt master --local-repo ./distfiles

  # Install the latest tt Enterprise release in minor version 2.15.
  $ tt binary install tt 2.15ee`,
		RunE: binaryRunE(base, installCtx, internalInstallModule),
		Args: cobra.MatchAll(cobra.MaximumNArgs(1), validateEditionInstallFlags),
	}

	tntCmd.Flags().BoolVar(&installCtx.SourceBuild, "source-build", false,
		"Always build tt Community releases from source")
	tntCmd.Flags().StringVar(&installCtx.LocalRepo, "local-repo", "",
		"Directory containing the tt Git source repository in tt/")
	addStandaloneInstallFlags(tntCmd, installCtx, binary.ProgramTtEe)
	tntCmd.MarkFlagsMutuallyExclusive("local-repo", "local-dir")

	return tntCmd
}

// newInstallTarantoolCmd creates a command to install tarantool.
func newInstallTarantoolCmd(base *binary.BinaryContext,
	installCtx *install.InstallCtx,
) *cobra.Command {
	tntCmd := &cobra.Command{
		Use:   binary.ProgramCe.String() + " [version|commit|pull-request]",
		Short: "Install Tarantool Community or Enterprise Edition",
		Long: `Install Tarantool Community or Enterprise Edition and its headers.

Bare versions select Community Edition: 3, 3.8, or 3.8.0.
Tarantool Community Edition installation supports version 3.0 and newer.

On Linux amd64/arm64 with glibc, use prebuilt Community release binaries when available.
Other platforms and releases without prebuilt packages are built from source automatically.
Use --source-build to always compile Community releases from source.

EE suffix selects Enterprise Edition: 3.8.1ee or 3ee.

Enterprise archive names such as gc64-3.8.0-0-r94 also select Enterprise Edition.
Use --dev for Enterprise development builds, stored as dev_<full-archive-version>
with their revision, separately from releases.
Use "tt binary search tarantool" or "tt binary search tarantool-ee" to list versions.

Omitting the version selects the latest Community release. Git commits, master,
and pull requests also select Community Edition. Use pr/<number> for a pull request.

With --local-repo <dir>, <dir>/tarantool
must be a local Git clone of the Tarantool source repository.
With an Enterprise version, 3ee or gc64-3.8.0-0-r94, --local-dir <dir> installs
it from the SDK archives in <dir>.

Git commits, master, and pull requests are built from source automatically.
The --local-repo, --dynamic, and --use-docker options also select source builds.

Use --from-build <dir> to link an existing Community or Enterprise build into
the selected scope without copying or rebuilding it. Use --include-dir to
select the headers directory. --from-build accepts no version argument.`,
		Example: `# Build and install Tarantool from the local repository.
  $ tt binary install tarantool --local-repo ./distfiles

  # Link an existing Tarantool build into the project scope.
  $ tt binary install tarantool \
      --from-build ~/src/tarantool/build

  # Link a build with custom headers into the user scope.
  $ tt binary install tarantool --scope user \
      --from-build ~/src/tarantool/build \
      --include-dir ~/src/tarantool/include

  # Build Tarantool with two parallel jobs.
  $ MAKEFLAGS="-j2" tt binary install tarantool 3.4.0 --source-build

  # Install the latest Enterprise release in minor version 3.8.
  $ tt binary install tarantool 3.8ee`,
		RunE: binaryRunE(base, installCtx, internalInstallModule),
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("from-build") {
				if installCtx.FromBuild == "" {
					return errFromBuildDirectoryRequired
				}

				return cobra.ExactArgs(0)(cmd, args)
			}

			if cmd.Flags().Changed("include-dir") {
				return errIncludeDirWithoutFromBuild
			}

			err := cobra.MaximumNArgs(1)(cmd, args)
			if err != nil {
				return err
			}

			err = validateEditionInstallFlags(cmd, args)
			if err != nil {
				return err
			}

			return nil
		},
	}

	tntCmd.Flags().BoolVar(&installCtx.SourceBuild, "source-build", false,
		"Always build Tarantool Community releases from source")
	tntCmd.Flags().BoolVar(&installCtx.BuildInDocker, "use-docker", false,
		"Build Tarantool in an Ubuntu Docker container")
	tntCmd.Flags().BoolVar(&installCtx.Dynamic, "dynamic", false,
		"Build Tarantool with dynamic linking")
	tntCmd.Flags().StringVar(&installCtx.LocalRepo, "local-repo", "",
		"Directory containing the Tarantool Git source repository in tarantool/")
	tntCmd.Flags().StringVar(&installCtx.FromBuild, "from-build", "",
		"Link Tarantool from an existing build directory")
	tntCmd.Flags().StringVar(&installCtx.IncDir, "include-dir", "",
		"Path to the Tarantool headers directory (requires --from-build)")

	sourceFlags := addEnterpriseInstallFlags(tntCmd, installCtx, binary.ProgramEe)

	tntCmd.Flags().Lookup("dev").Usage = "Install a development build (Enterprise Edition only)"

	tntCmd.MarkFlagsMutuallyExclusive("local-repo", "local-dir")
	tntCmd.MarkFlagsMutuallyExclusive("from-build", "local-dir")
	tntCmd.MarkFlagsMutuallyExclusive("from-build", "dev")

	for _, flag := range sourceFlags {
		tntCmd.MarkFlagsMutuallyExclusive("from-build", flag)
	}

	tntCmd.MarkFlagsMutuallyExclusive("from-build", "use-docker")
	tntCmd.MarkFlagsMutuallyExclusive("from-build", "dynamic")
	tntCmd.MarkFlagsMutuallyExclusive("from-build", "source-build")

	return tntCmd
}

// validateEditionInstallFlags rejects options belonging to the other source type.
func validateEditionInstallFlags(cmd *cobra.Command, args []string) error {
	requested := ""
	if len(args) == 1 {
		requested = args[0]
	}

	request, err := binary.ParseVersionRequest(cmd.Name(), requested)
	if err != nil {
		return err
	}

	incompatible := []string{"local-dir", "dev"}
	if request.Program.BundleSource() != binary.ProgramUnknown {
		incompatible = []string{"local-repo", "use-docker", "dynamic", "source-build"}
	} else {
		cmd.Flags().Visit(func(flag *pflag.Flag) {
			if _, ok := flag.Annotations[bundleSourceAnnotation]; ok {
				incompatible = append(incompatible, flag.Name)
			}
		})
	}

	for _, flag := range incompatible {
		if cmd.Flags().Changed(flag) {
			return util.NewArgError(fmt.Sprintf("--%s is not supported for %s",
				flag, request.Program))
		}
	}

	return nil
}

// bundleSourceAnnotation marks a flag of a source of archives with the name
// of the source.
const bundleSourceAnnotation = "tt.core/bundle-source"

// addEnterpriseInstallFlags registers the options shared by SDK archive
// products. It returns the names of the flags of the sources of program.
func addEnterpriseInstallFlags(cmd *cobra.Command, installCtx *install.InstallCtx,
	program binary.Program,
) []string {
	cmd.Flags().StringVar(&installCtx.LocalRepo, "local-dir", "",
		"Directory with Tarantool Enterprise SDK archives (tarantool-enterprise-sdk-*.tar.gz)")
	cmd.Flags().BoolVar(&installCtx.DevBuild, "dev", false, "Install a development build")

	return addBundleSourceFlags(cmd, program)
}

// addBundleSourceFlags adds the flags of the source of program in this build
// of tt, such as --credentials-file of the customer zone, to cmd, and returns
// their names. The source is the one asked for program: the first with it.
func addBundleSourceFlags(cmd *cobra.Command, program binary.Program) []string {
	source, err := binary.BundleSource(program)
	if err != nil {
		return nil
	}

	flagSource, ok := source.(bundle.FlagSource)
	if !ok {
		return nil
	}

	var names []string

	flags := pflag.NewFlagSet(source.Name(), pflag.ContinueOnError)
	flagSource.RegisterFlags(program.String(), flags)
	flags.VisitAll(func(flag *pflag.Flag) {
		if cmd.Flags().Lookup(flag.Name) != nil {
			return
		}

		if flag.Annotations == nil {
			flag.Annotations = map[string][]string{}
		}

		flag.Annotations[bundleSourceAnnotation] = []string{source.Name()}
		names = append(names, flag.Name)
	})
	cmd.Flags().AddFlagSet(flags)

	return names
}

// newInstallTcmCmd creates a command to install a standalone TCM archive.
func newInstallTcmCmd(base *binary.BinaryContext,
	installCtx *install.InstallCtx,
) *cobra.Command {
	const program = binary.ProgramTcm

	tntCmd := &cobra.Command{
		Use:   program.String() + " [version]",
		Short: "Install " + program.String() + " from an archive",
		Long: fmt.Sprintf(`Install %s from its standalone archive.

Omitting the version selects the latest stable build. Specify X, X.Y, or X.Y.Z
to select the latest matching stable build, or a complete version name to select
an exact build, including RC.
Partial names with prerelease or commit suffixes are not supported.
Use "tt binary search %s" to list available versions.

Use --dev for development builds, stored separately as dev_<full-archive-version>.

With --local-dir <dir>, the directory must contain %s-*.tar.gz archives.
The archive contains the %s executable directly at its root.`,
			program, program, program, program.Exec()),
		RunE: binaryRunE(base, installCtx, internalInstallModule),
		Args: cobra.MaximumNArgs(1),
	}

	addStandaloneInstallFlags(tntCmd, installCtx, program)

	return tntCmd
}

func addStandaloneInstallFlags(cmd *cobra.Command, installCtx *install.InstallCtx,
	program binary.Program,
) {
	cmd.Flags().StringVar(&installCtx.LocalRepo, "local-dir", "",
		"Directory containing "+program.String()+" standalone archives")
	addBundleSourceFlags(cmd, program)

	if program == binary.ProgramTcm {
		cmd.Flags().BoolVar(&installCtx.DevBuild, "dev", false, "Install a development build")
	}
}

// newInstallTarantoolSDKCmd uses the same archive source and version semantics as EE.
func newInstallTarantoolSDKCmd(base *binary.BinaryContext,
	installCtx *install.InstallCtx,
) *cobra.Command {
	cmd := &cobra.Command{
		Use:     binary.ProgramSDK.String() + " [version]",
		Aliases: []string{sdkLowercaseAlias, sdkUppercaseAlias},
		Short:   "Install Tarantool Enterprise SDK",
		Long: `Install Tarantool Enterprise, tt Enterprise, and TCM together with headers.

Omitting the version selects the latest stable gc64 build. Specify X, X.Y,
or X.Y.Z to select the latest matching stable gc64 build, or a complete version
name to select an exact build, including nogc64 or RC.
Use --local-dir <dir> to install an SDK archive from a local directory.

Components have separate sdk-<bundle-version> identities. Use "tt binary switch sdk"
to select the entire SDK, or switch individual products independently.
With --dev, the SDK uses dev_<bundle-version> and its components use sdk-dev_<bundle-version>,
including the full archive revision, separately from releases.
For project installations, run "source .env/activate.sh" in the project
directory to activate the installed binaries.`,
		Example: `# Install the latest stable SDK for this project.
  $ tt binary install tarantool-sdk

  # Install SDK 3.7.1 from a local directory in the user scope.
  $ tt binary install sdk 3.7.1 --local-dir ./bundles --scope user`,
		RunE: binaryRunE(base, installCtx, internalInstallModule),
		Args: cobra.MaximumNArgs(1),
	}
	addEnterpriseInstallFlags(cmd, installCtx, binary.ProgramSDK)

	return cmd
}

// internalInstallModule is a default install module.
func internalInstallModule(base binary.BinaryContext, installCtx install.InstallCtx,
	cmdCtx *cmdcontext.CmdCtx, args []string,
) error {
	var err error

	installCtx.BinaryContext = base

	// A project pins the version of what it runs on; with no version asked,
	// that is the one installed into it. A build of something else - from a
	// directory, a repository, a development build - is not a pinned one.
	projectDir := projectForInstall(base.Scope)
	if len(args) == 0 && installCtx.FromBuild == "" && installCtx.LocalRepo == "" &&
		!installCtx.DevBuild {
		args = pinnedInstallArgs(cmdCtx.CommandName, projectDir)
	}

	if installCtx.FromBuild == "" && installCtx.LocalRepo == "" {
		request, err := requestOf(cmdCtx.CommandName, args)
		if err != nil {
			return err
		}

		err = installFromMirrors(request.Program, request.Version, projectDir)
		if err != nil {
			return err
		}
	}

	err = install.FillCtx(cmdCtx, &installCtx, args)
	if err != nil {
		return err
	}

	err = install.Install(installCtx)

	return err
}

// newBinaryUninstallCmd creates uninstall command.
func newBinaryUninstallCmd(base *binary.BinaryContext,
	uninstallCtx *uninstall.UninstallCtx,
) *cobra.Command {
	uninstallCmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Uninstall a program",
		Long: `Uninstall a program version from the selected scope.

Without a version, remove the only installed version of that product. For
Tarantool, an active local build is unlinked without deleting its source.
Removing an active version selects the latest eligible remaining version
within the same scope. Parent directories and other scopes are not searched.`,
		Example: `# Uninstall a Tarantool version.
  $ tt binary uninstall tarantool 3.0.0 --scope project`,
	}

	legacyEnterpriseCmd := newUninstallBundleCmd(base, uninstallCtx, binary.ProgramEe)
	legacyTtEnterpriseCmd := newUninstallBundleCmd(base, uninstallCtx, binary.ProgramTtEe)

	legacyEnterpriseCmd.Hidden = true
	legacyTtEnterpriseCmd.Hidden = true
	uninstallCmd.AddCommand(
		newUninstallTtCmd(base, uninstallCtx),
		newUninstallTarantoolCmd(base, uninstallCtx),
		legacyEnterpriseCmd,
		legacyTtEnterpriseCmd,
		newUninstallBundleCmd(base, uninstallCtx, binary.ProgramTcm),
		newUninstallTarantoolSDKCmd(base, uninstallCtx),
	)

	return uninstallCmd
}

// newUninstallTarantoolSDKCmd removes the recorded components of one SDK version.
func newUninstallTarantoolSDKCmd(base *binary.BinaryContext,
	uninstallCtx *uninstall.UninstallCtx,
) *cobra.Command {
	return &cobra.Command{
		Use:     binary.ProgramSDK.String() + " [version]",
		Aliases: []string{sdkLowercaseAlias, sdkUppercaseAlias},
		Short:   "Uninstall an SDK and its components",
		Long: `Remove all components of the selected SDK version in the selected scope.
X.Y.Z must match exactly one installed SDK; a full version selects an exact build.
Without a version, uninstall the only installed SDK.`,
		RunE:              binaryRunE(base, uninstallCtx, internalUninstallModule),
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeBinaryUninstall,
	}
}

// newUninstallTtCmd creates a command to uninstall tt.
func newUninstallTtCmd(base *binary.BinaryContext,
	uninstallCtx *uninstall.UninstallCtx,
) *cobra.Command {
	tntCmd := &cobra.Command{
		Use:   "tt [version]",
		Short: "Uninstall tt Community or Enterprise Edition",
		Long: `Uninstall a tt version. Bare versions select Community Edition.
Append ce or ee to select an edition explicitly, such as 2.15.0ce or 2.15.0ee.
Without a version, uninstall the only installed Community version.`,
		RunE:              binaryRunE(base, uninstallCtx, internalUninstallModule),
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeBinaryUninstall,
	}

	return tntCmd
}

// newUninstallTarantoolCmd creates a command to uninstall tarantool.
func newUninstallTarantoolCmd(base *binary.BinaryContext,
	uninstallCtx *uninstall.UninstallCtx,
) *cobra.Command {
	tntCmd := &cobra.Command{
		Use:   binary.ProgramCe.String() + " [version]",
		Short: "Uninstall Tarantool Community or Enterprise Edition",
		Long: `Uninstall a Tarantool version.
Bare versions select Community Edition. Append ce or ee to choose an edition
explicitly, or use an Enterprise build name such as gc64-3.8.0-0-r94.
Without a version, unlink the active local build or uninstall the only installed version.`,
		RunE:              binaryRunE(base, uninstallCtx, internalUninstallModule),
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeBinaryUninstall,
	}

	return tntCmd
}

// newUninstallBundleCmd removes an individual product installed from an archive.
func newUninstallBundleCmd(base *binary.BinaryContext,
	uninstallCtx *uninstall.UninstallCtx, program binary.Program,
) *cobra.Command {
	tntCmd := &cobra.Command{
		Use:   program.String() + " [version]",
		Short: "Uninstall " + program.String(),
		Long: fmt.Sprintf(`Uninstall a %s version in the selected scope.

Specify X.Y.Z to select a single matching installed version, or use the full
installed version name.
If multiple builds match, the command reports their full names and requires
an unambiguous choice before removing anything.
Without a version, remove the only installed version.`, program),
		RunE:              binaryRunE(base, uninstallCtx, internalUninstallModule),
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeBinaryUninstall,
	}

	return tntCmd
}

// completeBinaryUninstall reads scope directly because completion skips the pre-run hook.
func completeBinaryUninstall(cmd *cobra.Command, args []string,
	toComplete string,
) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	scopeName, err := cmd.Flags().GetString("scope")
	if err != nil {
		return nil, cobra.ShellCompDirectiveError | cobra.ShellCompDirectiveNoFileComp
	}

	scope, err := binary.ParseScope(scopeName)
	if err != nil {
		return nil, cobra.ShellCompDirectiveError | cobra.ShellCompDirectiveNoFileComp
	}

	versions := uninstall.GetList(scope, cmd.Name())

	program, err := binary.ParseProgram(cmd.Name())
	if err != nil {
		return nil, cobra.ShellCompDirectiveError | cobra.ShellCompDirectiveNoFileComp
	}

	if enterprise := program.EnterpriseProgram(); enterprise != binary.ProgramUnknown {
		for _, installed := range uninstall.GetList(scope, enterprise.String()) {
			argument := binary.VersionArgument(enterprise, installed)

			versions = append(versions, argument)
		}
	}

	return versions, cobra.ShellCompDirectiveNoFileComp
}

// internalUninstallModule is a default uninstall module.
func internalUninstallModule(base binary.BinaryContext, uninstallCtx uninstall.UninstallCtx,
	cmdCtx *cmdcontext.CmdCtx, args []string,
) error {
	programVersion := ""
	if len(args) == 1 {
		programVersion = args[0]
	}

	request, err := binary.ParseVersionRequest(cmdCtx.CommandName, programVersion)
	if err != nil {
		return fmt.Errorf("failed to uninstall: %w", err)
	}

	uninstallCtx.BinaryContext = base
	uninstallCtx.Program = request.Program
	uninstallCtx.Version = request.Version

	return uninstall.UninstallProgram(uninstallCtx)
}

// newBinarySearchCmd creates search command.
func newBinarySearchCmd(base *binary.BinaryContext,
	searchCtx *search.SearchCtx,
) *cobra.Command {
	searchCmd := &cobra.Command{
		Use:   "search",
		Short: "Search available program versions",
		Long: `Search available program versions and mark installations in the selected scope.
Only that scope supplies [installed] and [active] labels.

For tt and Tarantool, use --local-repo <dir> with Git source repositories in
<dir>/tt or <dir>/tarantool. For Enterprise products and TCM, use --local-dir <dir>
with SDK, tt-ee, or TCM .tar.gz archives directly in that directory.`,
		Example: `# Search Tarantool Enterprise Edition releases.
  $ tt binary search tarantool-ee

  # Search Tarantool Enterprise Edition 3.0 debug builds.
  $ tt binary search tarantool-ee --debug --version 3.0

  # Search Tarantool Cluster Manager 1.3 releases.
  $ tt binary search tcm --version 1.3

  # Search local sources and mark versions installed for the current user.
  $ tt binary search tt --scope user --local-repo ./sources`,
	}

	searchCmd.AddCommand(
		newSearchTarantoolCmd(base, searchCtx),
		newSearchEnterpriseCmd(base, searchCtx, binary.ProgramEe),
		newSearchStandaloneCmd(base, searchCtx, binary.ProgramTtEe),
		newSearchEnterpriseCmd(base, searchCtx, binary.ProgramSDK),
		newSearchTtCmd(base, searchCtx),
		newSearchStandaloneCmd(base, searchCtx, binary.ProgramTcm),
	)

	return searchCmd
}

// newSearchTarantoolCmd creates a command to search tarantool.
func newSearchTarantoolCmd(base *binary.BinaryContext,
	searchCtx *search.SearchCtx,
) *cobra.Command {
	tntCmd := &cobra.Command{
		Use:   binary.ProgramCe.String(),
		Short: "Search available Tarantool Community Edition versions",
		Long: `Search available Tarantool Community Edition versions.

Available Tarantool Community Edition releases start with version 3.0.
The X.Y.Z-entrypoint tags of the repository mark where a version starts
and are no releases: they are left out unless --all is given, and
installing one builds it from source.

The versions are the Git tags of the repository. Without git on PATH, only
the releases with a prebuilt build for this host are listed: those of
rws.tarantool.org.

With --local-repo <dir>, <dir>/tarantool must be a local Git clone of the
Tarantool source repository. Versions are read from its Git tags.`,
		RunE: binaryRunE(base, searchCtx, internalSearchModule),
		Args: cobra.ExactArgs(0),
	}

	tntCmd.Flags().StringVar(&searchCtx.LocalRepo, "local-repo", "",
		"Directory containing the Tarantool Git source repository in tarantool/")
	tntCmd.Flags().BoolVar(&searchCtx.All, "all", false,
		"Also list the X.Y.Z-entrypoint development tags")

	return tntCmd
}

// newSearchEnterpriseCmd shares the archive catalog while keeping product
// installation labels independent.
func newSearchEnterpriseCmd(base *binary.BinaryContext,
	searchCtx *search.SearchCtx, program binary.Program,
) *cobra.Command {
	tntCmd := &cobra.Command{
		Use:   program.String(),
		Short: "Search available " + program.String() + " versions",
		Long: fmt.Sprintf(`Search available %s versions from SDK archives.
Installed and active labels refer to the requested product in the selected scope.

With --local-dir <dir>, the directory must contain Tarantool Enterprise SDK
archives named tarantool-enterprise-sdk-*.tar.gz. Archives are read directly
from that directory.`, program),
		RunE: binaryRunE(base, searchCtx, internalSearchModule),
		Args: cobra.ExactArgs(0),
	}
	if program == binary.ProgramSDK {
		tntCmd.Aliases = []string{sdkLowercaseAlias, sdkUppercaseAlias}
		tntCmd.Short = "Search available Tarantool Enterprise SDK versions"
	}

	tntCmd.Flags().StringVar(&searchCtx.LocalRepo, "local-dir", "",
		"Directory with Tarantool Enterprise SDK archives (tarantool-enterprise-sdk-*.tar.gz)")
	tntCmd.Flags().BoolVar(&searchCtx.Debug, "debug", false,
		"Search debug builds")
	tntCmd.Flags().StringVar(&searchCtx.ReleaseVersion, "version", "",
		"Filter by release version")
	tntCmd.Flags().BoolVar(&searchCtx.DevBuilds, "dev", false,
		"Search development builds")
	addBundleSourceFlags(tntCmd, program)

	return tntCmd
}

// newSearchTtCmd creates a command to search tt.
func newSearchTtCmd(base *binary.BinaryContext,
	searchCtx *search.SearchCtx,
) *cobra.Command {
	tntCmd := &cobra.Command{
		Use:   binary.ProgramTt.String(),
		Short: "Search available tt versions",
		Long: `Search available tt versions.

The versions are the Git tags of the repository. Without git on PATH, only
the releases with a prebuilt build for this host are listed: those of tt on
GitHub, which the GitHub API lists (GITHUB_TOKEN lifts its rate limit).

With --local-repo <dir>, <dir>/tt must be a local Git clone of the tt source
repository. Versions are read from its Git tags.`,
		RunE: binaryRunE(base, searchCtx, internalSearchModule),
		Args: cobra.ExactArgs(0),
	}

	tntCmd.Flags().StringVar(&searchCtx.LocalRepo, "local-repo", "",
		"Directory containing the tt Git source repository in tt/")

	return tntCmd
}

// newSearchStandaloneCmd searches independent tt-ee and TCM archive catalogs.
func newSearchStandaloneCmd(base *binary.BinaryContext,
	searchCtx *search.SearchCtx, program binary.Program,
) *cobra.Command {
	tcmCmd := &cobra.Command{
		Use:   program.String(),
		Short: "Search available " + program.String() + " versions",
		Long: fmt.Sprintf(`Search available %s versions from standalone archives.

With --local-dir <dir>, the directory must contain %s-*.tar.gz archives.
Archives are read directly from that directory.`, program, program),
		RunE: binaryRunE(base, searchCtx, internalSearchModule),
		Args: cobra.ExactArgs(0),
	}
	tcmCmd.Flags().StringVar(&searchCtx.LocalRepo, "local-dir", "",
		"Directory containing "+program.String()+" standalone archives")
	tcmCmd.Flags().StringVar(&searchCtx.ReleaseVersion, "version", "",
		"Filter by release version")
	addBundleSourceFlags(tcmCmd, program)

	if program == binary.ProgramTtEe {
		tcmCmd.Long += "\n\ntt-ee search and installation are available only on Linux amd64."
	} else {
		tcmCmd.Flags().BoolVar(&searchCtx.DevBuilds, "dev", false,
			"Search development builds")
	}

	return tcmCmd
}

// internalSearchModule is a default search module.
func internalSearchModule(base binary.BinaryContext, searchCtx search.SearchCtx,
	cmdCtx *cmdcontext.CmdCtx, args []string,
) error {
	var err error

	searchCtx.BinaryContext = base

	searchCtx.Program, err = binary.ParseProgram(cmdCtx.CommandName)
	if err != nil {
		return fmt.Errorf("failed to search: %w", err)
	}

	if searchCtx.LocalRepo != "" {
		return search.SearchVersionsLocal(searchCtx)
	}

	if searchCtx.Debug {
		searchCtx.Filter = search.SearchDebug
	} else {
		searchCtx.Filter = search.SearchRelease
	}

	return search.SearchVersions(searchCtx)
}

// newBinaryListCmd creates a command to list installed binaries.
func newBinaryListCmd(base *binary.BinaryContext,
	listCtx *listOptions,
) *cobra.Command {
	listCmd := &cobra.Command{
		Use:   listCmdName,
		Short: "List installed binaries and versions",
		Long: `List installed versions and active binaries in the selected scope.
The project scope is the .tarantool of the project the current directory is
in, found as "tt binary --help" says, even from its subdirectories; outside
a project, the .tarantool of the current directory.

Each line names the product and the version; the active version is marked
[active]. A local build linked with --from-build is listed by its path.
Use -o json or -o yaml for the same data in a machine format.`,
		Args: cobra.NoArgs,
		RunE: binaryRunE(base, listCtx, internalListModule),
	}

	listCtx.format = bindFormatFlag(listCmd)

	return listCmd
}

// internalListModule is a list module. The list goes to stdout, coloured
// only on a terminal that takes colour.
func internalListModule(base binary.BinaryContext, listCtx listOptions,
	cmdCtx *cmdcontext.CmdCtx, args []string,
) error {
	listCtx.BinaryContext = base
	listCtx.Color = colorsHelp(isTerminal(os.Stdout), os.LookupEnv)

	listing, err := list.List(listCtx.ListCtx)
	if err != nil {
		return err
	}

	format := output.FormatHuman
	if listCtx.format != nil {
		format = listCtx.format.Format()
	}

	printer, err := printing.NewPrinter(format)
	if err != nil {
		return err
	}

	return printer.Emit(listing)
}

// listOptions are the options of tt binary list: those of the list and
// the output format.
type listOptions struct {
	list.ListCtx

	format *output.FormatFlag
}

// newBinarySwitchCmd creates a command to switch installed binaries.
func newBinarySwitchCmd(base *binary.BinaryContext,
	switchCtx *switcher.SwitchCtx,
) *cobra.Command {
	switchCmd := &cobra.Command{
		Use:   "switch [program] [version]",
		Short: "Switch the active binary",
		Long: `Switch to an installed version in the selected scope.
Without arguments, choose the program and version interactively. With only
a program, choose its version; for tarantool and tt the menu lists the
installed versions of both editions, Enterprise ones with the ee suffix.
The menus need a terminal: off one, a missing version is an error that lists
the installed versions. CE and EE share the active Tarantool binary
and headers. tt and tt-ee share the active tt executable.

Bare Tarantool and tt versions select CE; append ce or ee to choose an edition
explicitly. Tarantool Enterprise build names and sdk-<bundle-version> select EE.

Switching tarantool-sdk (also sdk and SDK) selects all of its components and
headers together. Use sdk-<bundle-version> to select an individual SDK component.

X, X.Y, or X.Y.Z must match a single installed version in the selected
scope: "tt binary switch tarantool 3.9" selects the 3.9.0 installed.
If multiple builds match, the command reports their full names and requires
an unambiguous choice before changing the active version.
Use a full installed version name to select a specific build.`,
		Example: `# Choose a program and version interactively.
  $ tt binary switch --scope project

  # Choose a Tarantool version interactively.
  $ tt binary switch tarantool --scope project

  # Switch to a specific Tarantool version.
  $ tt binary switch tarantool 3.0.0 --scope project`,
		RunE: binaryRunE(base, switchCtx, internalSwitchModule),
		Args: cobra.MatchAll(
			cobra.MaximumNArgs(binarySwitchMaxArgs), binarySwitchValidateArgs),
		ValidArgs: binarySwitchPrograms,
	}

	return switchCmd
}

// binarySwitchValidateArgs validates non-flag arguments of 'binary switch' command.
func binarySwitchValidateArgs(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		program, err := binary.ParseProgram(args[0])
		if err != nil || !slices.Contains(binarySupportedPrograms, program.String()) {
			return fmt.Errorf("%w%s", errNotSupportedProgram, args[0])
		}
	}

	return nil
}

// internalSwitchModule is a switch module.
func internalSwitchModule(base binary.BinaryContext, switchCtx switcher.SwitchCtx,
	cmdCtx *cmdcontext.CmdCtx, args []string,
) error {
	switchCtx.BinaryContext = base
	switchCtx.ExactVersion = len(args) < binarySwitchMaxArgs

	if len(args) >= binarySwitchMaxArgs {
		request, err := binary.ParseVersionRequest(args[0], args[1])
		if err != nil {
			return fmt.Errorf("failed to switch module: %w", err)
		}

		switchCtx.Program = request.Program
		switchCtx.Version = request.Version

		return switcher.Switch(&switchCtx)
	}

	var (
		program = binary.ProgramUnknown
		err     error
	)

	if len(args) > 0 {
		program, err = binary.ParseProgram(args[0])
		if err != nil {
			return fmt.Errorf("failed to switch module: %w", err)
		}
	}

	// The menus read stdin and draw on stdout: off a terminal there is no
	// one to answer them, and the version must be on the command line. The
	// menus refuse by themselves; the error here lists what is installed.
	if !switcher.Interactive() {
		return switcher.VersionRequired(base.Scope, program, binarySwitchPrograms)
	}

	if program == binary.ProgramUnknown {
		program, err = switcher.ChooseProgram(binarySwitchPrograms)
		if err != nil {
			return fmt.Errorf("failed to switch module: %w", err)
		}
	}

	selection, err := switcher.ChooseInstallation(base.Scope, program)
	if err != nil {
		return err
	}

	switchCtx.Program = selection.Program
	switchCtx.Version = selection.ID

	return switcher.Switch(&switchCtx)
}

// binaryRunE applies the flags inherited from binary to the whole operation.
func binaryRunE[T any](base *binary.BinaryContext, operationCtx *T, run binaryFunc[T],
) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		options := *base
		if !cmd.Flags().Changed("verbose") {
			options.Verbose = cmdCtx.Cli.Verbose
		}

		cmdCtx.CommandName = cmd.Name()
		cmdCtx.Cli.Verbose = options.Verbose

		err := setupLogging()
		if err != nil {
			return commandError(cmd, err)
		}

		err = run(options, *operationCtx, &cmdCtx, args)

		return commandError(cmd, err)
	}
}
