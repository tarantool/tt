package cmd

import (
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tarantool/tt/sdk/dial/v3"
	"github.com/tarantool/tt/sdk/v3"
	"github.com/tarantool/tt/v3/cli/cmdcontext"
	"github.com/tarantool/tt/v3/cli/connect"
	"github.com/tarantool/tt/v3/cli/connector"
)

func TestConnectionTLSFlags(t *testing.T) {
	oldConnect := connectFlags
	oldRSPassword, oldRSPasswordFile, oldRSTimeout := replicasetSslPassword,
		replicasetSslPasswordFile, replicasetConnectTimeout

	t.Cleanup(func() {
		connectFlags = oldConnect
		replicasetSslPassword, replicasetSslPasswordFile, replicasetConnectTimeout =
			oldRSPassword, oldRSPasswordFile, oldRSTimeout
	})

	cases := []struct {
		name       string
		newCommand func() *cobra.Command
		replicaset bool
	}{
		{name: "connect", newCommand: NewConnectCmd},
		{name: "replicaset upgrade", newCommand: newUpgradeCmd, replicaset: true},
		{name: "replicaset downgrade", newCommand: newDowngradeCmd, replicaset: true},
		{name: "replicaset status", newCommand: newStatusCmd, replicaset: true},
		{name: "replicaset promote", newCommand: newPromoteCmd, replicaset: true},
		{name: "replicaset vshard bootstrap", newCommand: newBootstrapVShardCmd, replicaset: true},
		{name: "replicaset roles add", newCommand: newRolesAddCmd, replicaset: true},
		{name: "replicaset roles remove", newCommand: newRolesRemoveCmd, replicaset: true},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			command := testCase.newCommand()
			flag := command.Flags().Lookup("connect-timeout")
			require.NotNil(t, flag)
			assert.Equal(t, "1s", flag.DefValue)
			require.NoError(t, command.Flags().Parse([]string{
				"--sslpassword=secret", "--sslpasswordfile=/run/secrets/key-password",
				"--connect-timeout=250ms",
			}))

			connectCtx, err := connectCtxOf(connectFlags)
			require.NoError(t, err)

			if testCase.replicaset {
				connectCtx = newReplicasetConnectCtx()
			}

			// An absent local config selects URI resolution, including credentials.
			opts, err := resolveConnectOpts(&cmdcontext.CmdCtx{},
				&connectCtx, "tcp://user:pass@localhost:3301")
			require.NoError(t, err)
			assert.Equal(t, connector.TCPNetwork, opts.Network)
			assert.Equal(t, "localhost:3301", opts.Address)
			assert.Equal(t, "user", opts.Username)
			assert.Equal(t, "pass", opts.Password)
			assert.Equal(t, "secret", opts.Ssl.Password)
			assert.Equal(t, "/run/secrets/key-password", opts.Ssl.PasswordFile)
			assert.Equal(t, 250*time.Millisecond, opts.ConnectTimeout)
		})
	}
}

// TestConnectFlagsOfSDK pins that tt connect has the flags of a connection a
// module gets from sdk.AddConnectFlags, with the same help and defaults, and
// that connectCtxOf takes them as tt connect takes its own.
func TestConnectFlagsOfSDK(t *testing.T) {
	var opts sdk.ConnectOptions

	module := &cobra.Command{Use: "record"}
	sdk.AddConnectFlags(module, &opts)

	connectCmd := NewConnectCmd()

	module.Flags().VisitAll(func(flag *pflag.Flag) {
		own := connectCmd.Flags().Lookup(flag.Name)
		require.NotNil(t, own, flag.Name)
		assert.Equal(t, flag.Shorthand, own.Shorthand, flag.Name)
		assert.Equal(t, flag.Usage, own.Usage, flag.Name)
		assert.Equal(t, flag.DefValue, own.DefValue, flag.Name)
		assert.Equal(t, flag.Value.Type(), own.Value.Type(), flag.Name)
	})

	assert.Equal(t, connector.DefaultConnectTimeout, sdk.DefaultConnectTimeout)

	require.NoError(t, module.Flags().Parse([]string{
		"-u", "user", "-p", "secret", "--auth-type", "chap-sha1", "--sslcafile", "ca.pem",
		"--connect-timeout", "2s",
	}))

	connectCtx, err := connectCtxOf(opts)
	require.NoError(t, err)
	assert.Equal(t, "user", connectCtx.Username)
	assert.Equal(t, "secret", connectCtx.Password)
	assert.Equal(t, dial.AuthChapSha1, connectCtx.Auth)
	assert.Equal(t, "ca.pem", connectCtx.SslCaFile)
	assert.Equal(t, 2*time.Second, connectCtx.ConnectTimeout)
	assert.Equal(t, dial.TransportDefault, connectCtx.Transport)

	_, err = connectCtxOf(sdk.ConnectOptions{AuthType: "md5"})
	require.ErrorContains(t, err, `--auth-type: unknown authentication method "md5"`)
}

func TestResolveConnectOptsURIQuery(t *testing.T) {
	cases := []struct {
		name    string
		target  string
		network string
		address string
		user    string
		pass    string
		title   string
		ssl     connector.SslOpts
	}{
		{
			name:    "tcp address",
			target:  "localhost:3301?transport=ssl&ssl_ca_file=/x",
			network: connector.TCPNetwork,
			address: "localhost:3301",
			title:   "localhost:3301",
			ssl:     connector.SslOpts{CaFile: "/x", Transport: dial.TransportSsl},
		},
		{
			name:    "credentials",
			target:  "user:secretpw@127.0.0.1:3311?transport=ssl&ssl_ca_file=/x",
			network: connector.TCPNetwork,
			address: "127.0.0.1:3311",
			user:    "user",
			pass:    "secretpw",
			title:   "127.0.0.1:3311",
			ssl:     connector.SslOpts{CaFile: "/x", Transport: dial.TransportSsl},
		},
		{
			name:    "ssl with no setting",
			target:  "user:secretpw@127.0.0.1:3311?transport=ssl",
			network: connector.TCPNetwork,
			address: "127.0.0.1:3311",
			user:    "user",
			pass:    "secretpw",
			title:   "127.0.0.1:3311",
			ssl:     connector.SslOpts{Transport: dial.TransportSsl},
		},
		{
			name: "scheme and every setting",
			target: "tcp://[::1]:3301?ssl_key_file=k.pem&ssl_cert_file=c.pem&ssl_ca_file=ca.pem" +
				"&ssl_ciphers=ECDHE:AES256&ssl_password=keypw123&ssl_password_file=/run/pw",
			network: connector.TCPNetwork,
			address: "[::1]:3301",
			title:   "tcp://[::1]:3301",
			ssl: connector.SslOpts{
				KeyFile: "k.pem", CertFile: "c.pem", CaFile: "ca.pem",
				Ciphers: "ECDHE:AES256", Password: "keypw123", PasswordFile: "/run/pw",
			},
		},
		{
			name:    "unix socket with the slash form",
			target:  "unix/:/tmp/s.sock?transport=plain",
			network: connector.UnixNetwork,
			address: "/tmp/s.sock",
			title:   "unix/:/tmp/s.sock",
			ssl:     connector.SslOpts{Transport: dial.TransportPlain},
		},
		{
			name:    "no query",
			target:  "localhost:3301",
			network: connector.TCPNetwork,
			address: "localhost:3301",
			title:   "localhost:3301",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			connectCtx := connect.ConnectCtx{}

			opts, err := resolveConnectOpts(&cmdcontext.CmdCtx{}, &connectCtx, testCase.target)
			require.NoError(t, err)
			assert.Equal(t, testCase.network, opts.Network)
			assert.Equal(t, testCase.address, opts.Address)
			assert.Equal(t, testCase.user, opts.Username)
			assert.Equal(t, testCase.pass, opts.Password)
			assert.Equal(t, testCase.ssl, opts.Ssl)
			// The title of the console has neither the credentials nor the query.
			assert.Equal(t, testCase.title, connectCtx.ConnectTarget)
		})
	}
}

func TestResolveConnectOptsURIQueryInvalid(t *testing.T) {
	cases := []struct {
		name   string
		target string
		ctx    connect.ConnectCtx
		msg    string
	}{
		{
			name:   "unsupported parameter",
			target: "user:secretpw@localhost:3301?timeout=5",
			msg:    `"timeout": unsupported parameter`,
		},
		{
			name:   "unknown transport",
			target: "user:secretpw@localhost:3301?transport=tls",
			msg:    "unknown transport",
		},
		{
			name:   "plain and a setting of the query",
			target: "user:secretpw@localhost:3301?transport=plain&ssl_ca_file=/x",
			msg:    `"ssl_ca_file": is a TLS setting, which conflicts with transport=plain`,
		},
		{
			name:   "plain and a setting of a flag",
			target: "user:secretpw@localhost:3301?transport=plain",
			ctx:    connect.ConnectCtx{SslCaFile: "/y"},
			msg:    `"--sslcafile": is a TLS setting, which conflicts with transport=plain`,
		},
		{
			name:   "malformed query",
			target: "user:secretpw@localhost:3301?ssl_password=secretpw%zz",
			msg:    "malformed URI query",
		},
		{
			name:   "setting given by a flag",
			target: "localhost:3301?ssl_ca_file=/x",
			ctx:    connect.ConnectCtx{SslCaFile: "/y"},
			msg:    `"ssl_ca_file": is specified with a flag`,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := resolveConnectOpts(&cmdcontext.CmdCtx{}, &testCase.ctx, testCase.target)
			require.ErrorContains(t, err, testCase.msg)
			assert.NotContains(t, err.Error(), "secretpw")
		})
	}
}

func TestApplyURIQueryTransport(t *testing.T) {
	cases := []struct {
		name      string
		uri       string
		ctx       connect.ConnectCtx
		transport dial.Transport
		want      connect.ConnectCtx
	}{
		{
			name:      "ssl with no setting",
			uri:       "localhost:3301?transport=ssl",
			transport: dial.TransportSsl,
		},
		{
			name:      "ssl and a setting of a flag",
			uri:       "localhost:3301?transport=ssl",
			ctx:       connect.ConnectCtx{SslCiphers: "AES256-SHA"},
			transport: dial.TransportSsl,
			want:      connect.ConnectCtx{SslCiphers: "AES256-SHA"},
		},
		{
			name:      "plain with no setting",
			uri:       "localhost:3301?transport=plain",
			transport: dial.TransportPlain,
		},
		{
			name: "no transport and a setting",
			uri:  "localhost:3301?ssl_ca_file=/x",
			want: connect.ConnectCtx{SslCaFile: "/x"},
		},
		{
			name: "no query",
			uri:  "localhost:3301",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			connectCtx := testCase.ctx

			base, err := applyURIQuery(&connectCtx, testCase.uri)
			require.NoError(t, err)
			assert.Equal(t, "localhost:3301", base)
			assert.Equal(t, testCase.transport, connectCtx.Transport)

			// Nothing but the transport and the TLS settings is applied.
			connectCtx.Transport = dial.TransportDefault
			assert.Equal(t, testCase.want, connectCtx)
		})
	}
}

func TestApplyURIQueryTransportInvalid(t *testing.T) {
	cases := []struct {
		name    string
		uri     string
		ctx     connect.ConnectCtx
		wantErr error
		msg     string
	}{
		{
			name:    "plain and a setting of the query",
			uri:     "localhost:3301?ssl_password=secretpw&transport=plain",
			wantErr: errPlainTransportWithTLS,
			msg:     `"ssl_password": `,
		},
		{
			name:    "plain and a setting of a flag",
			uri:     "localhost:3301?transport=plain",
			ctx:     connect.ConnectCtx{SslPassword: "secretpw"},
			wantErr: errPlainTransportWithTLS,
			msg:     `"--sslpassword": `,
		},
		{
			name:    "plain, a setting of a flag and one of the query",
			uri:     "localhost:3301?transport=plain&ssl_key_file=/k",
			ctx:     connect.ConnectCtx{SslCaFile: "/x"},
			wantErr: errPlainTransportWithTLS,
			msg:     `"--sslcafile": `,
		},
		{
			name:    "unknown transport",
			uri:     "localhost:3301?transport=tls",
			wantErr: errUnknownTransport,
			msg:     `"transport": `,
		},
		{
			name:    "empty transport",
			uri:     "localhost:3301?transport=",
			wantErr: errUnknownTransport,
			msg:     `"transport": `,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := applyURIQuery(&testCase.ctx, testCase.uri)
			require.ErrorIs(t, err, testCase.wantErr)
			assert.Contains(t, err.Error(), testCase.msg)
			assert.NotContains(t, err.Error(), "secretpw")
		})
	}
}

// A target that is neither an instance nor a URI must not give its password
// to the error, wherever the lookup cut it.
func TestResolveConnectOptsDoNotLeakPassword(t *testing.T) {
	for _, target := range []string{
		"user:secretpw@host",
		"user:secretpw@host:port",
		"u/ser:secretpw@host:3301", // codespell:ignore ser
		"user:sec/retpw@host:3301",
		"tcp://user:secretpw@host",
		"secretpw@host:3301",
		":secretpw@host:3301",
		"user:secretpw@",
	} {
		t.Run(target, func(t *testing.T) {
			_, err := resolveConnectOpts(&cmdcontext.CmdCtx{}, &connect.ConnectCtx{}, target)
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "secretpw")
			assert.NotContains(t, err.Error(), "retpw")
		})
	}
}

func TestResolveAppTargetCredentialsURI(t *testing.T) {
	application, instances, instName, err := resolveAppTarget(&cmdcontext.CmdCtx{},
		"user:secretpw@127.0.0.1:3311?transport=ssl", readConfig)
	assert.Nil(t, application)
	assert.Nil(t, instances)
	assert.Empty(t, instName)
	require.ErrorIs(t, err, errNotAnAppTarget)
	assert.NotContains(t, err.Error(), "secretpw")
}
