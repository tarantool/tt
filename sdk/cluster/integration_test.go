package cluster_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.etcd.io/etcd/client/pkg/v3/transport"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.yaml.in/yaml/v3"

	pkgstorage "github.com/tarantool/go-storage/v2"
	gcrypto "github.com/tarantool/go-storage/v2/crypto"
	etcddriver "github.com/tarantool/go-storage/v2/driver/etcd"
	tcsdriver "github.com/tarantool/go-storage/v2/driver/tcs"
	"github.com/tarantool/go-storage/v2/hasher"
	etcdtest "github.com/tarantool/go-storage/v2/test_helpers/etcd"
	"github.com/tarantool/go-tarantool/v3"
	"github.com/tarantool/go-tarantool/v3/test_helpers"
	tcs_helper "github.com/tarantool/go-tarantool/v3/test_helpers/tcs"

	"github.com/tarantool/tt/sdk/cluster"
)

var (
	errAnyError = errors.New("any error")
	errDataSig  = errors.New("data ")
)

// yamlUnmarshal is a thin wrapper for unmarshalling YAML in tests.
func yamlUnmarshal(data []byte, v any) error {
	return yaml.Unmarshal(data, v)
}

const timeout = 5 * time.Second

func tcsIsSupported(t *testing.T) bool {
	t.Helper()

	ok, err := test_helpers.IsTcsSupported()
	if err != nil {
		t.Fatalf("Failed to check if TCS is supported: %s", err)
	}

	return ok
}

func startTcs(t *testing.T) *tcs_helper.TCS {
	t.Helper()

	tcs := tcs_helper.StartTesting(t, 3301)

	// The instance accepts connections before the config.storage role defines
	// its functions.
	require.Eventually(t, func() bool {
		_, err := tcs.Get(t.Context(), "/ready")

		return err == nil || errors.Is(err, tcs_helper.ErrNoValue)
	}, 10*time.Second, 10*time.Millisecond, "config.storage did not start")

	return &tcs
}

func stopTcs(t *testing.T, inst any) {
	t.Helper()

	tcs, ok := inst.(*tcs_helper.TCS)
	if !ok {
		t.Fatalf("Shutdown expected *tcs_helper.TCS, got %T", inst)
	}

	tcs.Stop()
}

type etcdOpts struct {
	Username string
	Password string
	KeyFile  string
	CertFile string
	CaFile   string
}

func doWithCtx(action func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	return action(ctx)
}

func startEtcd(t *testing.T) *etcdtest.LazyCluster {
	t.Helper()

	opts := etcdOpts{}

	myDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current working directory: %s", err)
	}

	var tls *transport.TLSInfo

	if opts.CaFile != "" || opts.CertFile != "" || opts.KeyFile != "" {
		tls = &transport.TLSInfo{}

		if opts.CaFile != "" {
			caPath := filepath.Join(myDir, opts.CaFile)

			tls.TrustedCAFile = caPath
		}

		if opts.CertFile != "" {
			certPath := filepath.Join(myDir, opts.CertFile)

			tls.CertFile = certPath
		}

		if opts.KeyFile != "" {
			keyPath := filepath.Join(myDir, opts.KeyFile)

			tls.KeyFile = keyPath
		}
	}

	config := etcdtest.ClusterConfig{Size: 1, PeerTLS: tls}
	inst := etcdtest.NewLazyCluster(config)

	if opts.Username == "" {
		return inst
	}

	etcd, err := clientv3.New(clientv3.Config{
		Endpoints: inst.EndpointsGRPC(),
	})
	require.NoError(t, err)

	defer func() {
		_ = etcd.Close()
	}()

	err = doWithCtx(func(ctx context.Context) error {
		_, err := etcd.UserAdd(ctx, opts.Username, opts.Password)
		return err
	})
	if err != nil {
		inst.Terminate()
		t.Fatalf("Failed to create user in etcd: %s", err)
	}

	if opts.Username != "root" {
		// We need the root user for auth enable anyway.
		err = doWithCtx(func(ctx context.Context) error {
			_, err := etcd.UserAdd(ctx, "root", "")
			return err
		})
		if err != nil {
			inst.Terminate()
			t.Fatalf("Failed to create root in etcd: %s", err)
		}

		err = doWithCtx(func(ctx context.Context) error {
			_, err := etcd.UserGrantRole(ctx, "root", "root")
			return err
		})
		if err != nil {
			inst.Terminate()
			t.Fatalf("Failed to grant root in etcd: %s", err)
		}
	}

	err = doWithCtx(func(ctx context.Context) error {
		_, err := etcd.UserGrantRole(ctx, opts.Username, "root")
		return err
	})
	if err != nil {
		inst.Terminate()
		t.Fatalf("Failed to grant user in etcd: %s", err)
	}

	err = doWithCtx(func(ctx context.Context) error {
		_, err := etcd.AuthEnable(ctx)
		return err
	})
	if err != nil {
		inst.Terminate()
		t.Fatalf("Failed to enable auth in etcd: %s", err)
	}

	return inst
}

func etcdPut(t *testing.T, etcd *clientv3.Client, key, value string) {
	t.Helper()

	var (
		pResp *clientv3.PutResponse
		err   error
	)

	_ = doWithCtx(func(ctx context.Context) error {
		pResp, err = etcd.Put(ctx, key, value)
		return nil
	})

	require.NoError(t, err)
	require.NotNil(t, pResp)
}

func etcdGet(t *testing.T, etcd *clientv3.Client, key string) ([]byte, int64) {
	t.Helper()

	var (
		resp *clientv3.GetResponse
		err  error
	)

	_ = doWithCtx(func(ctx context.Context) error {
		resp, err = etcd.Get(ctx, key)
		return nil
	})

	require.NoError(t, err)
	require.NotNil(t, resp)

	if len(resp.Kvs) == 0 {
		return []byte(""), 0
	}

	require.Len(t, resp.Kvs, 1)

	return resp.Kvs[0].Value, resp.Kvs[0].ModRevision
}

func newEtcdCollector(t *testing.T, stor pkgstorage.Storage,
	key string,
) cluster.DataCollector {
	t.Helper()

	collector, err := cluster.NewFactory().NewRemoteStorage(stor, "/foo/", key, timeout, "etcd")
	require.NoError(t, err)

	return collector
}

func newEtcdPublisher(t *testing.T, stor pkgstorage.Storage,
	prefix, key string,
) cluster.DataPublisher {
	t.Helper()

	publisher, err := cluster.NewFactory().NewRemoteStorage(stor, prefix, key, timeout, "etcd")
	require.NoError(t, err)

	return publisher
}

func TestEtcdCollectors_single(t *testing.T) {
	inst := startEtcd(t)
	defer inst.Terminate()

	endpoints := inst.EndpointsGRPC()
	etcd, err := clientv3.New(clientv3.Config{Endpoints: endpoints})
	require.NoError(t, err)
	require.NotNil(t, etcd)

	stor := pkgstorage.NewStorage(etcddriver.New(etcd))

	defer func() {
		_ = etcd.Close()
	}()

	etcdPut(t, etcd, "/foo/config/bar", "foo: bar")

	cases := []struct {
		Name      string
		Collector cluster.DataCollector
	}{
		{"all", newEtcdCollector(t, stor, "")},
		{"key", newEtcdCollector(t, stor, "bar")},
	}

	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			data, err := tc.Collector.Collect()
			require.NoError(t, err)
			require.Len(t, data, 1)

			var parsed map[string]any

			require.NoError(t, yamlUnmarshal(data[0].Value, &parsed))
			assert.Equal(t, "bar", parsed["foo"])
		})
	}
}

func TestEtcdAllCollector_merge(t *testing.T) {
	inst := startEtcd(t)
	defer inst.Terminate()

	endpoints := inst.EndpointsGRPC()
	etcd, err := clientv3.New(clientv3.Config{Endpoints: endpoints})
	require.NoError(t, err)

	stor := pkgstorage.NewStorage(etcddriver.New(etcd))
	require.NotNil(t, etcd)

	defer func() {
		_ = etcd.Close()
	}()

	etcdPut(t, etcd, "/foo/config/a", "foo: bar")
	etcdPut(t, etcd, "/foo/config/b", "foo: car\nzoo: car")

	data, err := newEtcdCollector(t, stor, "").Collect()
	require.NoError(t, err)
	// Two separate etcd keys → two Data entries.
	require.Len(t, data, 2)

	// Each entry should contain valid YAML.
	for _, d := range data {
		var parsed map[string]any

		require.NoError(t, yamlUnmarshal(d.Value, &parsed))
	}

	// Verify that the first-wins key ("foo") comes from the alphabetically
	// first key ("/foo/config/a") in the raw data returned by the collector.
	parsed0 := map[string]any{}
	require.NoError(t, yamlUnmarshal(data[0].Value, &parsed0))
	assert.Equal(t, "bar", parsed0["foo"])
}

func TestEtcdCollectors_empty(t *testing.T) {
	inst := startEtcd(t)
	defer inst.Terminate()

	endpoints := inst.EndpointsGRPC()
	etcd, err := clientv3.New(clientv3.Config{Endpoints: endpoints})
	stor := pkgstorage.NewStorage(etcddriver.New(etcd))

	require.NoError(t, err)
	require.NotNil(t, etcd)

	defer func() {
		_ = etcd.Close()
	}()

	cases := []struct {
		Name          string
		Collector     cluster.DataCollector
		ExpectedError string
	}{
		{
			"all", newEtcdCollector(t, stor, ""),
			`a configuration data not found in etcd for prefix "/foo"`,
		},
		{
			"key", newEtcdCollector(t, stor, "bar"),
			"failed to fetch data from etcd: integrity: not found",
		},
	}

	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			data, err := tc.Collector.Collect()
			assert.Nil(t, data)
			assert.EqualError(t, err, tc.ExpectedError)
		})
	}
}

func TestEtcdDataPublishers_Publish_single(t *testing.T) {
	inst := startEtcd(t)
	defer inst.Terminate()

	endpoints := inst.EndpointsGRPC()
	etcd, err := clientv3.New(clientv3.Config{Endpoints: endpoints})
	require.NoError(t, err)
	require.NotNil(t, etcd)

	stor := pkgstorage.NewStorage(etcddriver.New(etcd))

	defer func() {
		_ = etcd.Close()
	}()

	data := []byte("foo bar")
	cases := []struct {
		Name      string
		Key       string
		Publisher cluster.DataPublisher
	}{
		{"all", "all", newEtcdPublisher(t, stor, "/foo/", "")},
		{"key", "key", newEtcdPublisher(t, stor, "/foo/", "key")},
	}

	for _, testCase := range cases {
		t.Run(testCase.Name, func(t *testing.T) {
			err = testCase.Publisher.Publish(0, data)

			require.NoError(t, err)

			actual, _ := etcdGet(t, etcd, "/foo/config/"+testCase.Key)
			assert.Equal(t, data, actual)
		})
	}
}

func TestEtcdDataPublishers_Publish_rewrite(t *testing.T) {
	inst := startEtcd(t)
	defer inst.Terminate()

	endpoints := inst.EndpointsGRPC()
	etcd, err := clientv3.New(clientv3.Config{Endpoints: endpoints})
	require.NoError(t, err)
	require.NotNil(t, etcd)

	stor := pkgstorage.NewStorage(etcddriver.New(etcd))

	defer func() {
		_ = etcd.Close()
	}()

	oldData := []byte("foo bar zoo")
	newData := []byte("zoo bar foo")
	cases := []struct {
		Name      string
		Key       string
		Publisher cluster.DataPublisher
	}{
		{"all", "all", newEtcdPublisher(t, stor, "/foo/", "")},
		{"key", "key", newEtcdPublisher(t, stor, "/foo/", "key")},
	}

	for _, testCase := range cases {
		t.Run(testCase.Name, func(t *testing.T) {
			err = testCase.Publisher.Publish(0, oldData)
			require.NoError(t, err)

			err = testCase.Publisher.Publish(0, newData)
			require.NoError(t, err)

			actual, _ := etcdGet(t, etcd, "/foo/config/"+testCase.Key)
			assert.Equal(t, newData, actual)
		})
	}
}

func TestEtcdAllDataPublisher_Publish_rewrite_prefix(t *testing.T) {
	inst := startEtcd(t)
	defer inst.Terminate()

	endpoints := inst.EndpointsGRPC()
	etcd, err := clientv3.New(clientv3.Config{Endpoints: endpoints})
	require.NoError(t, err)
	require.NotNil(t, etcd)

	stor := pkgstorage.NewStorage(etcddriver.New(etcd))

	defer func() {
		_ = etcd.Close()
	}()

	etcdPut(t, etcd, "/foo/config/foo", "foo")
	etcdPut(t, etcd, "/foo/config/zoo", "zoo")

	data := []byte("zoo bar foo")

	err = newEtcdPublisher(t, stor, "/foo/", "").Publish(0, data)
	require.NoError(t, err)

	actual, _ := etcdGet(t, etcd, "/foo/config/zoo")
	assert.Equal(t, []byte(""), actual)

	actual, _ = etcdGet(t, etcd, "/foo/config/foo")
	assert.Equal(t, []byte(""), actual)

	actual, _ = etcdGet(t, etcd, "/foo/config/all")
	assert.Equal(t, data, actual)
}

func TestEtcdKeyDataPublisher_Publish_modRevision_specified(t *testing.T) {
	inst := startEtcd(t)
	defer inst.Terminate()

	endpoints := inst.EndpointsGRPC()
	etcd, err := clientv3.New(clientv3.Config{Endpoints: endpoints})
	require.NoError(t, err)
	require.NotNil(t, etcd)

	stor := pkgstorage.NewStorage(etcddriver.New(etcd))

	defer func() {
		_ = etcd.Close()
	}()

	etcdPut(t, etcd, "/foo/config/key", "bar")

	_, modRevision := etcdGet(t, etcd, "/foo/config/key")

	data := []byte("baz")

	publisher := newEtcdPublisher(t, stor, "/foo", "key")
	// Use wrong revision.
	err = publisher.Publish(modRevision-1, data)
	require.Error(t, err, "failed to put data into etcd: wrong revision")

	actual, _ := etcdGet(t, etcd, "/foo/config/key")
	assert.Equal(t, []byte("bar"), actual)

	// Use right revision.
	err = publisher.Publish(modRevision, data)
	require.NoError(t, err)

	actual, _ = etcdGet(t, etcd, "/foo/config/key")
	assert.Equal(t, data, actual)
}

func TestEtcdAllDataPublisher_Publish_ignore_prefix(t *testing.T) {
	inst := startEtcd(t)
	defer inst.Terminate()

	endpoints := inst.EndpointsGRPC()
	etcd, err := clientv3.New(clientv3.Config{Endpoints: endpoints})
	require.NoError(t, err)
	require.NotNil(t, etcd)

	stor := pkgstorage.NewStorage(etcddriver.New(etcd))

	defer func() {
		_ = etcd.Close()
	}()

	etcdPut(t, etcd, "/foo/config/", "foo")
	etcdPut(t, etcd, "/foo/config/foo", "zoo")

	data := []byte("zoo bar foo")

	err = newEtcdPublisher(t, stor, "/foo/", "all").Publish(0, data)

	require.NoError(t, err)

	actual, _ := etcdGet(t, etcd, "/foo/config/")
	assert.Equal(t, []byte("foo"), actual)

	actual, _ = etcdGet(t, etcd, "/foo/config/foo")
	assert.Equal(t, []byte("zoo"), actual)

	actual, _ = etcdGet(t, etcd, "/foo/config/all")
	assert.Equal(t, data, actual)
}

func TestEtcdAllDataPublisher_collect_publish_collect(t *testing.T) {
	inst := startEtcd(t)
	defer inst.Terminate()

	endpoints := inst.EndpointsGRPC()
	etcd, err := clientv3.New(clientv3.Config{Endpoints: endpoints})
	require.NoError(t, err)
	require.NotNil(t, etcd)

	stor := pkgstorage.NewStorage(etcddriver.New(etcd))

	defer func() {
		_ = etcd.Close()
	}()

	etcdPut(t, etcd, "/foo/config/foo", "zoo: bar")

	prefix := "/foo/"
	publisher := newEtcdPublisher(t, stor, prefix, "")
	collector := newEtcdCollector(t, stor, "")

	// Collect and verify initial data.
	data, err := collector.Collect()
	require.NoError(t, err)
	require.Len(t, data, 1)

	var parsed map[string]any

	require.NoError(t, yamlUnmarshal(data[0].Value, &parsed))
	assert.Equal(t, "bar", parsed["zoo"])

	// Publish new data.
	newConfig := []byte("foo: bar\n")

	err = publisher.Publish(0, newConfig)
	require.NoError(t, err)

	// Re-collect and verify.
	data, err = collector.Collect()
	require.NoError(t, err)
	require.Len(t, data, 1)

	parsed = map[string]any{}
	require.NoError(t, yamlUnmarshal(data[0].Value, &parsed))
	assert.Equal(t, "bar", parsed["foo"])

	_, hasFoo := parsed["zoo"]
	assert.False(t, hasFoo)
}

var testsIntegrity = []struct {
	Name         string
	Applicable   func(t *testing.T) bool
	Setup        func(t *testing.T) any
	Shutdown     func(t *testing.T, inst any)
	NewPublisher func(
		t *testing.T,
		integrityOpts cluster.IntegrityOptions,
		prefix, key string,
		inst any,
	) (cluster.DataPublisher, func())
	NewCollector func(
		t *testing.T,
		integrityOpts cluster.IntegrityOptions,
		prefix, key string,
		inst any,
	) (cluster.DataCollector, func())
}{
	{
		Name:       "tarantool",
		Applicable: tcsIsSupported,
		Setup: func(t *testing.T) any {
			t.Helper()

			inst := startTcs(t)

			return inst
		},
		Shutdown: func(t *testing.T, inst any) {
			t.Helper()

			stopTcs(t, inst)
		},
		NewPublisher: func(
			t *testing.T,
			integrityOpts cluster.IntegrityOptions,
			prefix,
			key string,
			inst any,
		) (cluster.DataPublisher, func()) {
			t.Helper()

			tcs, ok := inst.(*tcs_helper.TCS)
			if !ok {
				t.Fatalf("NewPublisher expected *tcs_helper.TCS, got %T", inst)
			}

			publisherFactory := cluster.NewFactory(
				cluster.WithIntegrity(integrityOpts),
			)

			opts := tarantool.Opts{
				Timeout:       10 * time.Second,
				Reconnect:     10 * time.Second,
				MaxReconnects: 10,
			}

			conn, err := tarantool.Connect(context.Background(), tcs.Dialer(), opts)
			require.NoError(t, err)

			stor := pkgstorage.NewStorage(tcsdriver.New(conn))
			pub, err := publisherFactory.NewRemoteStorage(
				stor,
				prefix,
				key,
				1*time.Second,
				"tarantool",
			)
			require.NoError(t, err)

			return pub, func() { _ = conn.Close() }
		},
		NewCollector: func(
			t *testing.T,
			integrityOpts cluster.IntegrityOptions,
			prefix,
			key string,
			inst any,
		) (cluster.DataCollector, func()) {
			t.Helper()

			tcs, ok := inst.(*tcs_helper.TCS)
			if !ok {
				t.Fatalf("NewCollector expected *tcs_helper.TCS, got %T", inst)
			}

			collectorFactory := cluster.NewFactory(
				cluster.WithIntegrity(integrityOpts),
			)

			opts := tarantool.Opts{
				Timeout:       10 * time.Second,
				Reconnect:     10 * time.Second,
				MaxReconnects: 10,
			}

			conn, err := tarantool.Connect(
				context.Background(),
				tcs.Dialer(),
				opts,
			)
			require.NoError(t, err)

			stor := pkgstorage.NewStorage(tcsdriver.New(conn))
			coll, err := collectorFactory.NewRemoteStorage(
				stor,
				prefix,
				key,
				1*time.Second,
				"tarantool",
			)
			require.NoError(t, err)

			return coll, func() { _ = conn.Close() }
		},
	},
	{
		Name: "etcd",
		Applicable: func(t *testing.T) bool {
			t.Helper()

			return true
		},
		Setup: func(t *testing.T) any {
			t.Helper()

			inst := startEtcd(t)

			return inst
		},
		Shutdown: func(t *testing.T, inst any) {
			t.Helper()

			etcdInst, ok := inst.(*etcdtest.LazyCluster)
			require.True(t, ok, "unexpected etcd instance type: %T", inst)
			etcdInst.Terminate()
		},
		NewPublisher: func(
			t *testing.T,
			integrityOpts cluster.IntegrityOptions,
			prefix,
			key string,
			inst any,
		) (cluster.DataPublisher, func()) {
			t.Helper()

			publisherFactory := cluster.NewFactory(
				cluster.WithIntegrity(integrityOpts),
			)
			etcdInst, ok := inst.(*etcdtest.LazyCluster)
			require.True(t, ok, "unexpected etcd instance type: %T", inst)

			etcd, err := clientv3.New(clientv3.Config{
				Endpoints:   etcdInst.EndpointsGRPC(),
				DialTimeout: 1 * time.Second,
			})
			require.NoError(t, err)

			stor := pkgstorage.NewStorage(etcddriver.New(etcd))
			pub, err := publisherFactory.NewRemoteStorage(stor, prefix, key, 10*time.Second, "etcd")
			require.NoError(t, err)

			return pub, func() { _ = etcd.Close() }
		},
		NewCollector: func(
			t *testing.T,
			integrityOpts cluster.IntegrityOptions,
			prefix,
			key string,
			inst any,
		) (cluster.DataCollector, func()) {
			t.Helper()

			collectorFactory := cluster.NewFactory(
				cluster.WithIntegrity(integrityOpts),
			)
			etcdInst, ok := inst.(*etcdtest.LazyCluster)
			require.True(t, ok, "unexpected etcd instance type: %T", inst)

			etcd, err := clientv3.New(clientv3.Config{
				Endpoints:   etcdInst.EndpointsGRPC(),
				DialTimeout: 60 * time.Second,
			})
			require.NoError(t, err)

			stor := pkgstorage.NewStorage(etcddriver.New(etcd))
			coll, err := collectorFactory.NewRemoteStorage(
				stor,
				prefix,
				key,
				10*time.Second,
				"etcd",
			)
			require.NoError(t, err)

			return coll, func() { _ = etcd.Close() }
		},
	},
}

type staticHasher struct {
	name string
	hash func([]byte) []byte
}

func (h staticHasher) Name() string {
	return h.name
}

func (h staticHasher) Hash(data []byte) ([]byte, error) {
	return h.hash(data), nil
}

func (h staticHasher) Verify(data, stored []byte) error {
	if string(h.hash(data)) != string(stored) {
		return hasher.ErrHashMismatch
	}

	return nil
}

type echoSignerVerifier struct {
	name string
}

func (sv echoSignerVerifier) Name() string {
	return sv.name
}

func (sv echoSignerVerifier) Sign(data []byte) ([]byte, error) {
	return append([]byte(nil), data...), nil
}

func (sv echoSignerVerifier) Verify(data []byte, sig []byte) error {
	if string(data) != string(sig) {
		return fmt.Errorf("%w%q != sig %q", errDataSig, string(data), string(sig))
	}

	return nil
}

type failingSignerVerifier struct {
	name string
	err  error
}

func (sv failingSignerVerifier) Name() string {
	return sv.name
}

func (sv failingSignerVerifier) Sign([]byte) ([]byte, error) {
	return nil, sv.err
}

func (sv failingSignerVerifier) Verify([]byte, []byte) error {
	return sv.err
}

var validIntegrityOptions = cluster.IntegrityOptions{
	Hashers: []hasher.Hasher{
		staticHasher{
			name: "foo",
			hash: func(_ []byte) []byte {
				return []byte("foo")
			},
		},
		staticHasher{
			name: "bar",
			hash: func(data []byte) []byte {
				return append([]byte(nil), data...)
			},
		},
	},
	SignerVerifiers: []gcrypto.SignerVerifier{
		echoSignerVerifier{name: "sig"},
	},
}

func requireDataEqualIgnoreRevision(t *testing.T, expected, actual []cluster.Data) {
	t.Helper()

	require.Len(t, actual, len(expected))

	for i := range expected {
		require.Equal(t, expected[i].Source, actual[i].Source)
		require.Equal(t, expected[i].Value, actual[i].Value)
	}
}

// spell-checker:ignore abcdefg qwertyuiop

func TestIntegrityDataPublisherKey_CollectorAll_valid(t *testing.T) {
	for _, test := range testsIntegrity {
		t.Run(test.Name, func(t *testing.T) {
			if !test.Applicable(t) {
				t.Skip()
			}

			inst := test.Setup(t)
			defer test.Shutdown(t, inst)

			const testPrefix = "/test1"

			data := []cluster.Data{
				{"bar", []byte("abcdefg"), 0},
				{"baz", []byte("qwertyuiop"), 0},
			}

			for _, entry := range data {
				publisher, closeConn := test.NewPublisher(
					t,
					validIntegrityOptions,
					testPrefix,
					entry.Source,
					inst,
				)
				defer closeConn()

				err := publisher.Publish(entry.Revision, entry.Value)
				require.NoError(t, err)
			}

			collector, closeConn := test.NewCollector(
				t,
				validIntegrityOptions,
				testPrefix,
				"",
				inst,
			)
			defer closeConn()

			result, err := collector.Collect()
			require.NoError(t, err)

			requireDataEqualIgnoreRevision(t, []cluster.Data{
				{testPrefix + "/config/bar", data[0].Value, 0},
				{testPrefix + "/config/baz", data[1].Value, 0},
			}, result)
		})
	}
}

func TestIntegrityDataPublisherKey_CollectorKey_valid(t *testing.T) {
	for _, test := range testsIntegrity {
		t.Run(test.Name, func(t *testing.T) {
			if !test.Applicable(t) {
				t.Skip()
			}

			inst := test.Setup(t)
			defer test.Shutdown(t, inst)

			const testPrefix = "/test2"

			data := []cluster.Data{
				{"bar", []byte("abcdefg"), 0},
				{"baz", []byte("qwertyuiop"), 0},
			}

			for _, entry := range data {
				publisher, closeConn := test.NewPublisher(
					t, validIntegrityOptions, testPrefix, entry.Source, inst)
				defer closeConn()

				err := publisher.Publish(entry.Revision, entry.Value)
				require.NoError(t, err)
			}

			for _, entry := range data {
				collector, closeConn := test.NewCollector(
					t, validIntegrityOptions, testPrefix, entry.Source, inst)
				defer closeConn()

				result, err := collector.Collect()
				require.NoError(t, err)

				requireDataEqualIgnoreRevision(t, []cluster.Data{
					{testPrefix + "/config/" + entry.Source, entry.Value, 0},
				}, result)
			}
		})
	}
}

func TestIntegrityDataCollectorAllPublisherAll_valid(t *testing.T) {
	for _, test := range testsIntegrity {
		t.Run(test.Name, func(t *testing.T) {
			if !test.Applicable(t) {
				t.Skip()
			}

			inst := test.Setup(t)
			defer test.Shutdown(t, inst)

			const testPrefix = "/test3"

			// Publish some data to check that "All" publisher erases it.
			data := []cluster.Data{
				{"bar", []byte("this shall be erased"), 0},
				{"baz", []byte("this shall be erased as well"), 0},
				{"", []byte("abcdefg"), 0},
			}

			for _, entry := range data {
				publisher, closeConn := test.NewPublisher(
					t,
					validIntegrityOptions,
					testPrefix,
					entry.Source,
					inst,
				)
				defer closeConn()

				err := publisher.Publish(entry.Revision, entry.Value)
				require.NoError(t, err)
			}

			collector, closeConn := test.NewCollector(
				t,
				validIntegrityOptions,
				testPrefix,
				"",
				inst,
			)
			defer closeConn()

			result, err := collector.Collect()
			require.NoError(t, err)

			requireDataEqualIgnoreRevision(t, []cluster.Data{
				{testPrefix + "/config/all", data[2].Value, 0},
			}, result)
		})
	}
}

func TestIntegrityDataCollectorKeyPublisherAll_valid(t *testing.T) {
	for _, test := range testsIntegrity {
		t.Run(test.Name, func(t *testing.T) {
			if !test.Applicable(t) {
				t.Skip()
			}

			inst := test.Setup(t)
			defer test.Shutdown(t, inst)

			const testPrefix = "/test4"

			// Publish some data to check that "All" publisher erases it.
			data := []cluster.Data{
				{"bar", []byte("this shall be erased"), 0},
				{"baz", []byte("this shall be erased as well"), 0},
				{"", []byte("abcdefg"), 0},
			}

			for _, entry := range data {
				publisher, closeConn := test.NewPublisher(
					t,
					validIntegrityOptions,
					testPrefix,
					entry.Source,
					inst,
				)
				defer closeConn()

				err := publisher.Publish(entry.Revision, entry.Value)
				require.NoError(t, err)
			}

			collector, closeConn := test.NewCollector(
				t,
				validIntegrityOptions,
				testPrefix,
				"all",
				inst,
			)
			defer closeConn()

			result, err := collector.Collect()
			require.NoError(t, err)

			requireDataEqualIgnoreRevision(t, []cluster.Data{
				{testPrefix + "/config/all", data[2].Value, 0},
			}, result)
		})
	}
}

func TestIntegrityDataPublisher_CollectorAll_check_error(t *testing.T) {
	for _, test := range testsIntegrity {
		t.Run(test.Name, func(t *testing.T) {
			if !test.Applicable(t) {
				t.Skip()
			}

			inst := test.Setup(t)
			defer test.Shutdown(t, inst)

			const testPrefix = "/test5"

			publisher, closeConn := test.NewPublisher(
				t,
				validIntegrityOptions,
				testPrefix,
				"bar",
				inst,
			)
			defer closeConn()

			exampleData1 := []byte("abcdefg")
			err := publisher.Publish(0, exampleData1)
			require.NoError(t, err)

			collector, closeConn := test.NewCollector(t,
				cluster.IntegrityOptions{
					Hashers: validIntegrityOptions.Hashers,
					Verifiers: []gcrypto.Verifier{
						failingSignerVerifier{
							name: "sig",
							err:  errAnyError,
						},
					},
				},
				testPrefix,
				"",
				inst,
			)
			defer closeConn()

			result, err := collector.Collect()
			require.ErrorIs(t, err, cluster.ErrIntegrityCheckFailed)
			require.ErrorIs(t, err, errAnyError)
			require.Nil(t, result)
		})
	}
}

func TestIntegrityDataPublisher_CollectorKey_check_error(t *testing.T) {
	for _, test := range testsIntegrity {
		t.Run(test.Name, func(t *testing.T) {
			if !test.Applicable(t) {
				t.Skip()
			}

			inst := test.Setup(t)
			defer test.Shutdown(t, inst)

			const testPrefix = "/test6"

			publisher, closeConn := test.NewPublisher(
				t,
				validIntegrityOptions,
				testPrefix,
				"",
				inst,
			)
			defer closeConn()

			exampleData1 := []byte("abcdefg")
			err := publisher.Publish(0, exampleData1)
			require.NoError(t, err)

			collector, closeConn := test.NewCollector(t,
				cluster.IntegrityOptions{
					Hashers: validIntegrityOptions.Hashers,
					Verifiers: []gcrypto.Verifier{
						failingSignerVerifier{
							name: "sig",
							err:  errAnyError,
						},
					},
				}, testPrefix, "all", inst)
			defer closeConn()

			result, err := collector.Collect()
			require.ErrorContains(t, err, "any error")
			require.Nil(t, result)
		})
	}
}

func TestIntegrityDataPublisherKey_sign_error(t *testing.T) {
	for _, test := range testsIntegrity {
		t.Run(test.Name, func(t *testing.T) {
			if !test.Applicable(t) {
				t.Skip()
			}

			inst := test.Setup(t)
			defer test.Shutdown(t, inst)

			const testPrefix = "/test7"

			publisher, closeConn := test.NewPublisher(t,
				cluster.IntegrityOptions{
					Hashers: validIntegrityOptions.Hashers,
					SignerVerifiers: []gcrypto.SignerVerifier{
						failingSignerVerifier{
							name: "sig",
							err:  errAnyError,
						},
					},
				}, testPrefix, "bar", inst)
			defer closeConn()

			exampleData1 := []byte("abcdefg")
			err := publisher.Publish(0, exampleData1)
			require.ErrorContains(t, err, "any error")
		})
	}
}

func TestIntegrityDataPublisherAll_sign_error(t *testing.T) {
	for _, test := range testsIntegrity {
		t.Run(test.Name, func(t *testing.T) {
			if !test.Applicable(t) {
				t.Skip()
			}

			inst := test.Setup(t)
			defer test.Shutdown(t, inst)

			const testPrefix = "/test8"

			publisher, closeConn := test.NewPublisher(t,
				cluster.IntegrityOptions{
					Hashers: validIntegrityOptions.Hashers,
					SignerVerifiers: []gcrypto.SignerVerifier{
						failingSignerVerifier{
							name: "sig",
							err:  errAnyError,
						},
					},
				}, testPrefix, "", inst)
			defer closeConn()

			exampleData1 := []byte("abcdefg")
			err := publisher.Publish(0, exampleData1)
			require.ErrorContains(t, err, "any error")
		})
	}
}
