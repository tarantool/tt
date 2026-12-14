package running

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	goconfig "github.com/tarantool/go-config/v2"
	"github.com/tarantool/tt/sdk/log"
	"github.com/tarantool/tt/v3/cli/app"
	"github.com/tarantool/tt/v3/cli/cluster"
	"github.com/tarantool/tt/v3/cli/running/internal/layout"
	"github.com/tarantool/tt/v3/cli/tarantool"
	"github.com/tarantool/tt/v3/cli/util"
	"github.com/tarantool/tt/v3/internal/binary"
	"github.com/tarantool/tt/v3/internal/instances"
)

var (
	errNoApplication = errors.New("no application")
	errNotAbsolute   = errors.New("is not an absolute path")
	// errRelativePath is wrapped by the error for a path in the config of an
	// installed instance that is relative to its version directory.
	errRelativePath = errors.New("relative paths in the config of an installed instance")
	// errOldLayout is wrapped by the error for a project whose data is still
	// where tt kept it before the scope layout, <project>/var/lib.
	errOldLayout = errors.New("the project keeps instance data in the old layout")
	// errUnknownScope is wrapped by the error for an instance context whose
	// scope tt binary has no counterpart for.
	errUnknownScope = errors.New("unknown scope")
)

// varLibDir is the directory of the data of the instances: under the scope
// root now, and under the project directory before the scope layout.
const varLibDir = "var/lib"

// writtenPathKeys are the keys of the config of a Tarantool instance that
// name a file or a directory the instance writes to. Relative, they are
// resolved against the working directory of the instance, its application
// directory.
var writtenPathKeys = []string{
	"wal.dir",
	"snapshot.dir",
	"vinyl.dir",
	"log.file",
	"console.socket",
	"process.pid_file",
}

// scriptWrittenPathKeys are the options of box.cfg that name a file or a
// directory an instance that runs its script writes to, among those tt can
// see: the TT_ variables of the env of its record. Relative, they are
// resolved against the working directory of the instance, its application
// directory. log is left out, since not every value of it is a path.
var scriptWrittenPathKeys = []string{
	"wal_dir",
	"memtx_dir",
	"vinyl_dir",
	"pid_file",
}

// NewInstanceCtx builds the context of the instance record inst of
// application, as app.Load and app.Resolve return them: what the commands
// that start, stop, inspect and clean up an instance need from it. It reads
// nothing but what application holds.
//
// The runtime artifacts of the instance go under the root of the scope of
// the application (layout.ScopeLayout), and its working directory is the
// application directory: the project directory, or the version directory
// <root>/apps/<app> pointed to when the application was loaded, never the
// link itself, so that an instance keeps running the version it started from
// when the link moves. The config of the instance has the last word on the
// paths it sets, as it always has: wal.dir, snapshot.dir, vinyl.dir and
// console.socket, relative ones resolved against the application directory,
// which is what tarantool resolves them against.
//
// What may stop an instance from starting, such as a relative path in the
// config of an installed one, is not checked here but at its start
// (IsAbleToStartInstances, Start, RunInstance and the Spec of every start):
// the context of an instance that cannot start is still the one to stop,
// inspect and clean it with.
//
// An external process, a record with binary, keeps its log and its pid files
// in the same layout. It runs in workdir of its record, or else in its data
// directory in the layout, the one data directory it has. It has no sockets
// and no config, so tt instance status asks it nothing.
//
// A Tarantool instance that runs its script, a record with script, has every
// path of the layout, and no cluster config: its script configures it with
// box.cfg (setScriptCtx).
//
// A config read by the best effort (app.App.BestEffortConfig) that does not
// declare the instance, or does not fit it, is left out for it, as one that
// cannot be read is: the instance gets the paths of the layout, and the
// reason goes to the debug log.
func NewInstanceCtx(application *app.App, inst instances.Instance) (InstanceCtx, error) {
	if application == nil {
		return InstanceCtx{}, fmt.Errorf("instance %q: %w", inst.Name, errNoApplication)
	}

	for _, dir := range [...]struct{ what, path string }{
		{"application directory", application.Dir},
		{"scope root", application.Root},
	} {
		if !filepath.IsAbs(dir.path) {
			return InstanceCtx{}, fmt.Errorf("application %q: the %s %q %w",
				application.Name, dir.what, dir.path, errNotAbsolute)
		}
	}

	wrap := func(err error) error {
		return fmt.Errorf("instance %q of %q: %w", inst.Name, application.Name, err)
	}

	scopeLayout, err := layout.NewScopeLayout(application.Root, application.Name, inst.Name)
	if err != nil {
		return InstanceCtx{}, wrap(err)
	}

	instCtx := InstanceCtx{
		AppDir:            application.Dir,
		InstanceScript:    "",
		Kind:              inst.Kind(),
		Binary:            "",
		Args:              nil,
		Workdir:           "",
		DataDir:           "",
		LogrotateSignal:   0,
		AppName:           application.Name,
		InstName:          inst.Name,
		RunDir:            scopeLayout.RunDir(),
		LogDir:            scopeLayout.LogDir(),
		Log:               scopeLayout.LogFile(),
		WalDir:            scopeLayout.DataDir(),
		MemtxDir:          scopeLayout.DataDir(),
		VinylDir:          scopeLayout.DataDir(),
		PIDFile:           scopeLayout.PidFile(),
		ProcessPIDFile:    "",
		Restart:           inst.Restart,
		StopSignal:        inst.StopSignal,
		StopTimeout:       inst.StopTimeout,
		ConsoleSocket:     scopeLayout.ConsoleSocket(),
		BinaryPort:        scopeLayout.BinaryPort(),
		ClusterConfigPath: application.Pair.ConfigFile,
		Configuration:     nil,
		Scope:             application.Scope,
		Root:              application.Root,
		Template:          "",
		Env:               maps.Clone(inst.Env),
		Unit:              "",
		Integrity:         application.Integrity,
		TCM:               NoTCM(),
		NotInConfig:       false,
		configVars:        nil,
		clusterConfig:     nil,
	}

	switch inst.Kind() {
	case instances.KindExternal:
		setExternalCtx(&instCtx, inst, scopeLayout)

		return instCtx, nil
	case instances.KindTCM:
		setTCMCtx(&instCtx, inst, scopeLayout, &application.Pair)

		return instCtx, nil
	case instances.KindScript:
		setScriptCtx(&instCtx, inst)
	case instances.KindCluster:
		instCtx.configVars = configVars(application.Config, inst.Name)

		if application.Config != nil {
			cfg, err := cluster.GetInstanceConfig(application.Config, inst.Name)

			switch {
			case err == nil:
				instCtx.Configuration = &cfg
				instCtx.clusterConfig = application.Config
			case application.BestEffortConfig:
				log.Debugf("%s; the cluster config is left out for it", wrap(err))
			default:
				return InstanceCtx{}, wrap(err)
			}
		}
	}

	withoutConfig := instCtx

	withoutConfig.Configuration = nil

	err = setInstCtxFromEffectiveConfig(&instCtx)
	if err != nil && application.BestEffortConfig && instCtx.Configuration != nil {
		// A config that does not fit the instance is left out, as one that
		// cannot be read is: the layout and the env of the record give the
		// paths.
		log.Debugf("%s; the cluster config is left out for it", wrap(err))

		instCtx = withoutConfig
		err = setInstCtxFromEffectiveConfig(&instCtx)
	}

	if err != nil {
		return InstanceCtx{}, wrap(err)
	}

	err = renderInstCtxMembers(&instCtx)
	if err != nil {
		return InstanceCtx{}, wrap(err)
	}

	if inst.Kind() == instances.KindCluster && application.NotInConfig(inst.Name) {
		return orphanCtx(instCtx), nil
	}

	return instCtx, nil
}

// orphanCtx returns the context of inst, an instance that is not in the
// config (app.App.NotInConfig), as its watchdog runs it: the config no
// longer says where it keeps its console socket, its logs and its data, and
// the layout may not either, while the launch of its watchdog does. A
// watchdog without a launch leaves inst as the layout gives it.
func orphanCtx(inst InstanceCtx) InstanceCtx {
	inst.NotInConfig = true

	launch := RunningLaunch(&inst)
	if launch == nil {
		return inst
	}

	adopted := launch.Instance

	adopted.NotInConfig = true
	adopted.Integrity = inst.Integrity
	adopted.Template = inst.Template
	adopted.Unit = inst.Unit

	return adopted
}

// configPath is a key of the effective config of an instance that names a
// path tt keeps in its context.
type configPath struct {
	key  string
	dest *string
}

// effectivePaths returns the keys of the effective config of inst whose
// paths tt keeps in its context: those of the cluster config for a
// Tarantool instance it configures, and those of box.cfg tt passes an
// instance that runs its script (scriptSpec) for that one.
func effectivePaths(inst *InstanceCtx) []configPath {
	if IsScript(inst) {
		return []configPath{
			{"wal_dir", &inst.WalDir},
			{"vinyl_dir", &inst.VinylDir},
			{"memtx_dir", &inst.MemtxDir},
		}
	}

	return []configPath{
		{"wal.dir", &inst.WalDir},
		{"vinyl.dir", &inst.VinylDir},
		{"snapshot.dir", &inst.MemtxDir},
		{"console.socket", &inst.ConsoleSocket},
	}
}

// setInstCtxFromEffectiveConfig sets the paths the effective config of
// inst names, resolved against its application directory, over the paths of
// the layout: the config has the last word on where its instance writes, and
// on the unix socket it listens for iproto on (configBinaryPort).
func setInstCtxFromEffectiveConfig(inst *InstanceCtx) error {
	for _, target := range effectivePaths(inst) {
		value, found, err := effectiveString(inst, target.key)
		if err != nil {
			return err
		}

		if !found {
			continue
		}

		*target.dest, err = util.JoinAbspath(inst.AppDir, value)
		if err != nil {
			return err
		}
	}

	port, found, err := configBinaryPort(inst)
	if err != nil {
		return err
	}

	if found {
		inst.BinaryPort = port
	}

	return nil
}

// unixURIPrefix starts the URI of a unix socket in iproto.listen.
const unixURIPrefix = "unix/:"

// configBinaryPort returns the unix socket the config of a Tarantool
// instance has it listen for iproto on: the first entry of iproto.listen
// whose URI is unix/:<path>, with the variables of the config substituted
// and resolved against the application directory, as tarantool resolves it.
// found is false when the config lists no unix socket - no iproto.listen,
// TCP addresses only - or when the env of the record sets TT_IPROTO_LISTEN,
// which tarantool ranks above the config and tt does not parse: the binary
// port of the layout is kept then.
func configBinaryPort(inst *InstanceCtx) (string, bool, error) {
	if IsScript(inst) || inst.Configuration == nil {
		return "", false, nil
	}

	if _, ok := inst.Env[envName("iproto.listen")]; ok {
		return "", false, nil
	}

	var raw any

	_, err := inst.Configuration.Get(goconfig.NewKeyPath("iproto/listen"), &raw)
	if errors.Is(err, goconfig.ErrKeyNotFound) {
		return "", false, nil
	}

	if err != nil {
		return "", false, fmt.Errorf("getting %q from the config: %w", "iproto.listen", err)
	}

	entries, _ := raw.([]any)

	for _, entry := range entries {
		fields, _ := entry.(map[string]any)
		uri, _ := fields["uri"].(string)

		path, ok := strings.CutPrefix(applyConfigVars(uri, inst.configVars), unixURIPrefix)
		if !ok || path == "" {
			continue
		}

		port, err := util.JoinAbspath(inst.AppDir, path)
		if err != nil {
			return "", false, fmt.Errorf("iproto.listen %q: %w", uri, err)
		}

		return port, true, nil
	}

	return "", false, nil
}

// effectiveString returns the value of the config key, dotted as in
// wal.dir, that tarantool will run inst with: the TT_ variable of the key in
// the env of the instance record, which tarantool ranks above the config
// files, or else the config of the instance. found is false when neither
// sets it; an empty value counts as unset, as tarantool takes it.
//
// The variables the environment of tt sets are in the config already:
// cluster.GetClusterConfig reads them the way tarantool does.
//
// An instance that runs its script has no config: its key is an option of
// box.cfg, such as wal_dir, and only the TT_ variable of the option in the
// env of its record counts. What the script passes to box.cfg is beyond tt.
//
// The variables of the config of the instance, such as {{ instance_name }},
// are substituted into the value, as tarantool substitutes them into the
// config, wherever the value came from (applyConfigVars).
func effectiveString(inst *InstanceCtx, key string) (string, bool, error) {
	value, found, err := rawEffectiveString(inst, key)
	if err != nil || !found {
		return value, found, err
	}

	return applyConfigVars(value, inst.configVars), true, nil
}

// rawEffectiveString is effectiveString with the variables of the config
// left as they are.
func rawEffectiveString(inst *InstanceCtx, key string) (string, bool, error) {
	if value, ok := inst.Env[envName(key)]; ok {
		return value, value != "", nil
	}

	if inst.Configuration == nil {
		return "", false, nil
	}

	var raw any

	_, err := inst.Configuration.Get(goconfig.NewKeyPath(strings.ReplaceAll(key, ".", "/")), &raw)
	if errors.Is(err, goconfig.ErrKeyNotFound) {
		return "", false, nil
	}

	if err != nil {
		return "", false, fmt.Errorf("getting %q from the config: %w", key, err)
	}

	value, ok := raw.(string)
	if !ok {
		return "", false, fmt.Errorf("%w%q as %T", errCannotGetConfigValueAtAs, key, value)
	}

	return value, value != "", nil
}

// envName returns the TT_ variable of the config key, dotted as in wal.dir,
// or of the box.cfg option, as in wal_dir.
func envName(key string) string {
	return "TT_" + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
}

// checkStart checks what has to hold before an instance starts.
//
// It runs before the directories of the instance are created, which would
// hide data left in the old layout, and again before every start of the
// watchdog, since a restart reads a config that may have changed. Every
// problem is reported at once, so that one pass fixes them. An external
// process has checks of its own (checkExternal): the TT_ variables in the env
// of its record are not a config of tarantool. An instance that runs its
// script needs the script (checkScript), and binds its console socket
// wherever it is (scriptSpec), so only its binary port has to fit. With the
// integrity checks on, a Tarantool instance gets no env from its record and
// runs on the links of its version (checkIntegrityStart).
func checkStart(inst *InstanceCtx) error {
	if IsTCM(inst) {
		_, err := checkTCM(inst)

		return err
	}

	if IsExternal(inst) {
		return checkExternal(inst)
	}

	var socketErr, scriptErr error

	if IsScript(inst) {
		scriptErr = checkScript(inst)
		_, socketErr = listenURI(inst)
	} else {
		_, _, socketErr = socketArgs(inst)
	}

	return errors.Join(scriptErr, checkOldLayout(inst), checkRelativePaths(inst), socketErr,
		checkIntegrityStart(inst))
}

// checkOldLayout refuses to start an instance of a project that still keeps
// the data of its instances where tt did before, <project>/var/lib,
// while nothing is in <project>/.tarantool/var/lib yet.
//
// The instance would start on an empty database next to its data, and the
// data would look lost. Moving it is not done for the user: whether the
// directories hold the data meant, and where each instance goes, is theirs
// to say. An instance whose config puts all of its data elsewhere is let
// through: it does not use the new tree, so starting it moves nothing.
func checkOldLayout(inst *InstanceCtx) error {
	if inst.Scope != app.ScopeProject {
		return nil
	}

	newData := filepath.Join(inst.Root, varLibDir)
	if !slices.ContainsFunc([]string{inst.WalDir, inst.MemtxDir, inst.VinylDir},
		func(dir string) bool { return isWithin(dir, newData) }) {
		return nil
	}

	oldData := filepath.Join(inst.AppDir, varLibDir)

	oldInfo, err := os.Stat(oldData)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("cannot look for the data of the old layout: %w", err)
	}

	if !oldInfo.IsDir() {
		return nil
	}

	_, err = os.Lstat(newData)

	switch {
	case err == nil:
		return nil
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("cannot look for the data of the new layout: %w", err)
	}

	return fmt.Errorf("instance %q of %q: %w: %s exists and %s does not; "+
		"the instances of a project keep their data in %s now, and tt does not move it: "+
		"move each %s to %s, or remove %s if its data is not needed",
		inst.InstName, inst.AppName, errOldLayout, oldData, newData,
		filepath.Join(newData, "<app>", "<instance>"),
		filepath.Join(oldData, "<instance>"),
		filepath.Join(newData, inst.AppName, "<instance>"), oldData)
}

// checkRelativePaths refuses a relative path in writtenPathKeys in the
// effective config of an instance installed into the user or the system
// scope, or in scriptWrittenPathKeys in the env of the record of an
// instance that runs its script, that leads into its version directory.
//
// An installed instance runs in its version directory, and such a path
// would have it write into that version, which is immutable: the next
// version would not have the data, and removing the version would remove it.
// A relative path that climbs out of the version, such as
// ../../../var/lib/<app>/{{ instance_name }} to the layout of the scope
// root, writes where an absolute one would, and is fine. In a project a
// relative path is resolved against the project directory, like everything
// else in the project, and is fine.
func checkRelativePaths(inst *InstanceCtx) error {
	if inst.Scope == app.ScopeProject {
		return nil
	}

	keys, name := writtenPathKeys, func(key string) string { return key }
	if IsScript(inst) {
		keys, name = scriptWrittenPathKeys, envName
	}

	var relative []string

	for _, key := range keys {
		value, found, err := effectiveString(inst, key)
		if err != nil {
			return err
		}

		if !found || filepath.IsAbs(value) {
			continue
		}

		if isWithin(filepath.Join(inst.AppDir, value), inst.AppDir) {
			relative = append(relative, fmt.Sprintf("%s %q", name(key), value))
		}
	}

	if len(relative) == 0 {
		return nil
	}

	return fmt.Errorf("instance %q of %q: %w: %s; the instance runs in %s, which belongs "+
		"to the installed version and is never written to: make the paths absolute or "+
		"lead them out of the version, or remove them to keep the files under %s",
		inst.InstName, inst.AppName, errRelativePath, strings.Join(relative, ", "),
		inst.AppDir, inst.Root)
}

// isWithin reports whether path is dir or lies under it.
func isWithin(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)

	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// socketArgs returns the console socket and the iproto listen setting
// tarantool gets, as TT_CONSOLE_SOCKET_DEFAULT and TT_IPROTO_LISTEN_DEFAULT.
//
// A socket path that is too long for a unix socket address is given
// relative to the working directory of tarantool where tarantool takes it
// that way: the iproto listen URI whatever the path, and the console socket only
// inside the working directory, since the config of tarantool turns a
// console socket outside of it back into an absolute path
// (rebase_file_path). So in a project, whose root is in the project
// directory, a long path is shortened; in the user and system scopes the
// run directory is outside of the version, and a console socket too long
// there is an error. Either way a path that cannot be bound is an error
// naming it, rather than a failure to bind inside tarantool.
func socketArgs(inst *InstanceCtx) (string, string, error) {
	console, err := appSocketPath(inst, inst.ConsoleSocket, false)
	if err != nil {
		return "", "", fmt.Errorf("instance %q of %q: the console socket: %w",
			inst.InstName, inst.AppName, err)
	}

	uri, err := listenURI(inst)
	if err != nil {
		return "", "", err
	}

	listen, err := json.Marshal([]map[string]string{{"uri": uri}})
	if err != nil {
		return "", "", fmt.Errorf("encoding the iproto listen setting: %w", err)
	}

	return console, string(listen), nil
}

// Tarantool accepts '|' only in a bare absolute path. A colon, query or
// fragment can end the socket name without causing a parse error.
const (
	socketChars  = "a-zA-Z0-9._~!$&'()*+,;=@/-"
	socketEscape = "%(?:%|[[:xdigit:]]{1,2}|u[[:xdigit:]]{4})"
)

var (
	absoluteSocketPrefix = regexp.MustCompile("^(?:[|" + socketChars + "]|" + socketEscape + ")*")
	relativeSocketPrefix = regexp.MustCompile("^(?:[" + socketChars + "]|" + socketEscape + ")*")
	errInvalidSocketURI  = errors.New("not allowed in a Tarantool Unix socket URI")
)

// listenURI supplies a default even for a TCP listener: Tarantool validates
// each config source before merging them, so this URI must parse on its own.
func listenURI(inst *InstanceCtx) (string, error) {
	if inst.BinaryPort == "" {
		return "", nil
	}

	source := "TT_IPROTO_LISTEN_DEFAULT"
	if IsScript(inst) {
		source = "TT_LISTEN"

		_, inherited := os.LookupEnv(source)
		_, supplied := inst.Env[source]

		if supplied || inherited {
			return "", nil
		}
	}

	uri, err := appSocketPath(inst, inst.BinaryPort, true)
	if err != nil {
		return "", fmt.Errorf("instance %q of %q: the binary port: %w",
			inst.InstName, inst.AppName, err)
	}

	// The URI parser of tarantool takes a relative unix socket only behind
	// unix/:, and only with a leading ./: a bare "../x" is not a URI, and
	// "./../x" alone loses its dot.
	if !filepath.IsAbs(uri) {
		uri = "./" + uri

		err = verifySocketLength(uri)
		if err != nil {
			return "", fmt.Errorf("instance %q of %q: the binary port: %w",
				inst.InstName, inst.AppName, err)
		}

		if prefix := relativeSocketPrefix.FindString(uri); prefix != uri {
			bad, _ := utf8.DecodeRuneInString(uri[len(prefix):])

			return "", fmt.Errorf("instance %q of %q: cannot use %q for %s (socket %q): "+
				"%q is %w; rename the path component containing %q", inst.InstName,
				inst.AppName, unixURIPrefix+uri, source, inst.BinaryPort,
				bad, errInvalidSocketURI, bad)
		}

		uri = unixURIPrefix + uri
	}

	return uri, nil
}

// Keep a local symlink such as run -> /data/тест in the URI. For paths
// that climb out of dir, resolve the links first: the kernel interprets
// ".." relative to the physical directory.
func relativeSocketPath(dir, target string) (string, error) {
	rel, err := filepath.Rel(dir, target)
	if err == nil && filepath.IsLocal(rel) && relativeSocketPrefix.FindString(rel) == rel &&
		verifySocketLength(rel) == nil {
		return rel, nil
	}

	rel, err = filepath.Rel(physicalPath(dir), physicalPath(target))
	if err != nil {
		return "", fmt.Errorf("shortening the socket path %q: %w", target, err)
	}

	return rel, nil
}

// Tarantool turns the console path into a unix/: URI too. If the project
// was reached through a symlink it may not recognize the absolute path as
// local, so give it a relative path when the prefix is not URI-safe.
func appSocketPath(inst *InstanceCtx, socketPath string, iproto bool) (string, error) {
	prefix := relativeSocketPrefix
	if iproto {
		prefix = absoluteSocketPrefix
	}

	fits := verifySocketLength(socketPath) == nil
	if fits && prefix.FindString(socketPath) == socketPath {
		return socketPath, nil
	}

	const hint = "shorten the scope root, the application name or the instance name"

	// The console is opened before box.cfg changes the working directory.
	// Tarantool resolves its path against process.work_dir first, then
	// shortens it only if the result lies under the application directory.
	rel, err := relativeSocketPath(inst.AppDir, socketPath)
	if err != nil {
		return "", err
	}

	if !iproto && !filepath.IsLocal(rel) {
		if fits {
			return socketPath, nil
		}

		return "", fmt.Errorf("%w%d symbols: %q, and it is outside of the working "+
			"directory %s, where tarantool binds it by the full path; %s",
			errSocketPathIsLongerThanSymbols, socketPathLimit()-1, socketPath, inst.AppDir, hint)
	}

	if workDir := WorkDir(inst); workDir != inst.AppDir {
		rel, err = relativeSocketPath(workDir, socketPath)
		if err != nil {
			return "", err
		}
	}

	err = verifySocketLength(rel)
	if err != nil {
		return "", fmt.Errorf("%w; %s", err, hint)
	}

	return rel, nil
}

// physicalPath returns path with the links in it resolved, as far as it
// exists; the part that does not exist yet is joined as it is.
func physicalPath(path string) string {
	var missing []string

	for dir := filepath.Clean(path); ; {
		resolved, err := filepath.EvalSymlinks(dir)
		if err == nil {
			return filepath.Join(append([]string{resolved}, missing...)...)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return path
		}

		missing = append([]string{filepath.Base(dir)}, missing...)
		dir = parent
	}
}

// resolveTarantool chooses the tarantool an instance built from the
// application model runs on, by the rule tt run follows too
// (tarantool.Resolve). It is asked at every start rather than once when the
// context is built: stopping or inspecting an instance must not depend on
// its tarantool still being installed.
func resolveTarantool(inst *InstanceCtx) (tarantool.Executable, error) {
	var scope binary.Scope

	switch inst.Scope {
	case app.ScopeProject:
		scope = binary.ScopeProject
	case app.ScopeUser:
		scope = binary.ScopeUser
	case app.ScopeSystem:
		scope = binary.ScopeSystem
	default:
		return tarantool.Executable{}, fmt.Errorf("instance %q of %q: %w %q",
			inst.InstName, inst.AppName, errUnknownScope, inst.Scope)
	}

	exe, err := tarantool.Resolve(tarantool.App{Scope: scope, Dir: inst.AppDir})
	if err != nil {
		return tarantool.Executable{}, fmt.Errorf("instance %q of %q: %w",
			inst.InstName, inst.AppName, err)
	}

	return exe, nil
}

// DescribeTarantool names the tarantool the Tarantool instance inst starts
// on and where it comes from, as a phrase such as "/usr/bin/tarantool, the
// first tarantool on PATH", with the warnings of the choice, for
// tt instance status --details.
//
// The choice is made as the next start of the instance makes it
// (resolveTarantool), and runs no tarantool: an instance that runs already
// may have started on another one, should the choice have changed since,
// such as by tt binary switch in a project.
func DescribeTarantool(inst *InstanceCtx) (string, []string, error) {
	exe, err := resolveTarantool(inst)
	if err != nil {
		return "", nil, err
	}

	// The version is known for an installation of tt binary, and is the
	// version of its directory under versions/.
	version := "the tarantool"
	if exe.Version != "" {
		version = "version " + exe.Version
	}

	var origin string

	switch exe.Origin {
	case tarantool.OriginLock:
		origin = fmt.Sprintf("%s app.manifest.lock bundles, installed in the %s scope",
			version, inst.Scope)
	case tarantool.OriginConstraint:
		origin = fmt.Sprintf("%s, the highest installed in the %s scope that "+
			"[platform].tarantool allows", version, inst.Scope)
	case tarantool.OriginProject:
		origin = version + " the project selects in .tarantool/bin"
	case tarantool.OriginPath:
		origin = "the first tarantool on PATH"
	case tarantool.OriginUnknown:
		origin = "of unknown origin"
	}

	return exe.Path + ", " + origin, exe.Warnings, nil
}
