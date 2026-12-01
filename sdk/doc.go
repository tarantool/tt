// Package sdk is the contract between tt and the modules compiled into it.
//
// A module may import this module and the other modules under sdk/ and
// nothing else from the tt repository.
//
// The root package holds the module contract and the error contract:
//
//   - a module is a [Constructor]: given the core's [Services], it returns
//     cobra commands as [Mount]s, each with the path of the group it goes
//     under; a module that contributes build backends or checks of the
//     files of a package as well is a [ModuleConstructor], which returns
//     all of them in a [Module];
//   - [Services] give a module's commands a logger, the [Tarantool] to run
//     and its [TarantoolVersion], files read through the [Integrity] checks,
//     the [Project] - the directory of the command and the project it is in
//     ([Project.Root]), what its manifest declares ([Project.Manifest]), a
//     [Dependency] declared in it as tt package add declares one
//     ([Project.AddDependency]), a [Component] appended to it
//     ([Project.AddComponent]), its rocks installed from the lock as tt
//     package fetch installs them ([Project.Install]), its project scope
//     and the scripts that activate it ([Project.ScopeDir],
//     [Project.PrepareEnvironment]) - rock servers indexed as tt package
//     index indexes one ([Services.Rocks]), prompts ([Services.Confirm]),
//     the standard [Streams] with their printers, the cluster configuration
//     of a [ClusterSource] ([Services.ClusterConfig]), a connection to an
//     instance, by its <app>:<instance> target or a URI, on which Lua runs
//     the same over the console and over iproto ([Services.Connect],
//     [Conn.Eval], whose Lua errors wrap [ErrEval]), with the flags of tt
//     connect ([AddConnectFlags], [ConnectOptions]), the instances of this
//     host the targets of tt instance status select, with where their
//     processes run, their run directories, their logs and their crashes
//     ([Services.LocalInstances], [LocalInstance], [Crash]), and the core's
//     way to end the process for code that cannot return an error
//     ([Services.Exit]);
//   - [ExitError] and [ExitCode] carry the exit code a command's error should
//     end tt with, [UsageError] marks an error in how a command was invoked,
//     which tt follows with the command's usage, and [Reported] one the user
//     has seen already, which tt does not print again;
//   - [CoreVersion] reports the version of the tt core the binary was built
//     with;
//   - [ClusterSource] names where a cluster configuration comes from - an
//     application ([AppSource]), a file ([FileSource]) or a configuration
//     storage ([StorageSource]) - and [ParseClusterSource] tells them apart
//     in a command-line argument; [AddAppFlags] declares --scope and
//     --template, which find an application as the instance commands find
//     it ([AppLookup], [ClusterSource.WithLookup]); [SplitInstance] splits
//     an "app:instance" reference, and [Instances] and [InstanceConfig] read
//     the instances of a cluster configuration and the configuration each of
//     them resolves.
//
// The subpackages hold the rest:
//
//   - [github.com/tarantool/tt/sdk/build/v3] is the contract of a build backend
//     and of a check of the files of a package, a module of its own that
//     depends on the standard library only;
//   - [github.com/tarantool/tt/sdk/v3/bundle] is the contract of a source of
//     the prebuilt archives tt binary installs, which a distribution
//     chooses;
//   - [github.com/tarantool/tt/sdk/v3/console] runs an interactive console
//     with line editing and history over a command processor;
//   - [github.com/tarantool/tt/sdk/v3/execfile] writes the programs and the
//     scripts a process runs with no fork of it in between, so that they
//     start while it starts other processes;
//   - [github.com/tarantool/tt/sdk/v3/formatter] renders the YAML a Tarantool
//     console answers with as YAML, Lua or tables, the way tt's consoles
//     print it;
//   - [github.com/tarantool/tt/sdk/v3/log] is the logging facade and the secret
//     redaction logic;
//   - [github.com/tarantool/tt/sdk/v3/output] writes a command's result to stdout
//     in the format the user asked for;
//   - [github.com/tarantool/tt/sdk/v3/sdktest] fakes the core's Services and
//     runs a module's commands in tests.
//
// The contract module depends on cobra, pflag and go-config
// (github.com/tarantool/go-config/v2), whose types appear in it, and pins
// their versions: a module builds against the versions the core uses. It
// also depends on [github.com/tarantool/tt/sdk/connect/v3], whose URI rules
// [ParseClusterSource] applies. The formatter adds go-pretty,
// go.yaml.in/yaml/v3 and go.yaml.in/yaml/v2, which read and render its
// output, and the console adds go-prompt and x/term.
//
// The process itself - which handlers log where, at what level, in which
// format - is configured by the tt core. Nothing in the SDK changes process
// state beyond what its documentation says.
package sdk
