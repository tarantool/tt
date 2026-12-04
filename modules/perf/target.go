package perf

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	goconfig "github.com/tarantool/go-config/v2"
	"github.com/tarantool/go-tarantool/v3"

	"github.com/tarantool/tt/sdk"
	"github.com/tarantool/tt/sdk/connect"
	"github.com/tarantool/tt/sdk/dial"
	"github.com/tarantool/tt/sdk/log"
)

// timeout bounds the connection and each request.
const timeout = 3 * time.Second

// errNoListenURI is returned when iproto.listen has no URI.
var errNoListenURI = errors.New("iproto.listen has no URI")

// connFlags are the flags of a command that connects to an instance.
type connFlags struct {
	username string
	password string
	lookup   sdk.AppLookup
}

// bind declares the flags on cmd.
func (f *connFlags) bind(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringVarP(&f.username, "username", "u", "", "the user to connect as")
	flags.StringVarP(&f.password, "password", "p", "", "the password of the user")
	sdk.AddAppFlags(cmd, &f.lookup)
}

// listen is an entry of iproto.listen in the configuration of an instance.
type listen struct {
	URI    string            `yaml:"uri"`
	Params map[string]string `yaml:"params"`
}

// connect connects to target: a URI, with or without credentials, or
// APP:INSTANCE. A failure to connect is a failure of the system: tt exits 2.
func (f *connFlags) connect(
	ctx context.Context, services sdk.Services, target string,
) (*tarantool.Connection, error) {
	opts, err := f.dialOpts(ctx, services, target)
	if err != nil {
		return nil, err
	}

	dialer, err := dial.New(opts)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	conn, err := tarantool.Connect(ctx, dialer, tarantool.Opts{
		Timeout:    timeout,
		SkipSchema: true,
		Logger:     log.LibraryOf(services.Log(), "go-tarantool"),
	})
	if err != nil {
		return nil, sdk.WithCode(sdk.ExitSystem,
			fmt.Errorf("connecting to %s: %w", log.RedactTarget(target), err))
	}

	return conn, nil
}

// dialOpts returns the options of a dialer to target. The credentials are
// the ones a URI carries, which exclude -u and -p; otherwise -u and -p, and
// for a URI an empty one is taken from TT_CLI_USERNAME or TT_CLI_PASSWORD,
// as tt connect takes them.
func (f *connFlags) dialOpts(
	ctx context.Context, services sdk.Services, target string,
) (dial.Opts, error) {
	//nolint:exhaustruct_v5
	opts := dial.Opts{Auth: tarantool.AutoAuth, User: f.username, Password: f.password}
	params := map[string]string{}
	uri := target

	switch {
	case connect.IsCredentialsURI(target):
		if f.username != "" || f.password != "" {
			return opts, sdk.Usagef("the URI has credentials: -u and -p are not allowed")
		}

		uri, opts.User, opts.Password = connect.ParseCredentialsURI(target)
	case connect.IsBaseURI(target):
		if opts.User == "" {
			opts.User = os.Getenv(connect.TarantoolUsernameEnv)
		}

		if opts.Password == "" {
			opts.Password = os.Getenv(connect.TarantoolPasswordEnv)
		}
	default:
		entry, err := f.instanceListen(ctx, services, target)
		if err != nil {
			return opts, err
		}

		uri, params = entry.URI, entry.Params
	}

	log.RegisterSecret(opts.Password)

	// host:port?transport=ssl&ssl_ca_file=ca.crt
	base, query, err := connect.SplitURIQuery(uri)
	if err != nil {
		return opts, sdk.WithUsage(err)
	}

	for key := range query {
		params[key] = query.Get(key)
	}

	opts.Transport = params["transport"]
	opts.SslKeyFile = params["ssl_key_file"]
	opts.SslCertFile = params["ssl_cert_file"]
	opts.SslCaFile = params["ssl_ca_file"]
	opts.SslCiphers = params["ssl_ciphers"]

	network, address := connect.ParseBaseURI(base)

	opts.Address = network + "://" + address

	return opts, nil
}

// instanceListen returns the first iproto.listen entry of the instance
// target, APP:INSTANCE, names, with its SSL files relative to the
// application directory made absolute. The URI is taken as it is written.
func (f *connFlags) instanceListen(
	ctx context.Context, services sdk.Services, target string,
) (listen, error) {
	app, instance := sdk.SplitInstance(target)
	if instance == "" {
		return listen{}, sdk.Usagef("%q is neither a URI nor APP:INSTANCE",
			log.RedactTarget(target))
	}

	cfg, err := services.ClusterConfig(ctx, sdk.AppSource(app).WithLookup(f.lookup))
	if err != nil {
		return listen{}, err
	}

	instanceCfg, err := sdk.InstanceConfig(cfg.Config, instance)
	if err != nil {
		return listen{}, err
	}

	var entries []listen

	_, err = instanceCfg.Get(goconfig.NewKeyPath("iproto/listen"), &entries)
	if err != nil {
		return listen{}, fmt.Errorf("%s: %w", target, errNoListenURI)
	}

	if len(entries) == 0 || entries[0].URI == "" {
		return listen{}, fmt.Errorf("%s: %w", target, errNoListenURI)
	}

	entry := entries[0]
	if entry.Params == nil {
		entry.Params = map[string]string{}
	}

	for key, value := range entry.Params {
		if strings.HasPrefix(key, "ssl_") && strings.HasSuffix(key, "_file") &&
			value != "" && !filepath.IsAbs(value) {
			entry.Params[key] = filepath.Join(cfg.Dir, value)
		}
	}

	return entry, nil
}
