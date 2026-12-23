package cluster

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gsconnect "github.com/tarantool/go-storage/v2/connect"
)

// TestPublish_oneTransaction checks that a configuration published whole
// replaces the old one in one transaction, so that no failure leaves the
// storage empty.
func TestPublish_oneTransaction(t *testing.T) {
	inst := startInstance(t, false, 2)

	stor, cleanup, err := NewTCSLeaderStorage(t.Context(), []gsconnect.Config{
		{Endpoints: []string{inst.addr}, DialTimeout: time.Second},
	})
	require.NoError(t, err)
	t.Cleanup(cleanup)

	raw, err := NewFactory().NewRemoteStorage(stor, "/prefix", "", 0, tcsStorageType)
	require.NoError(t, err)
	require.NoError(t, raw.Publish(0, []byte("groups: {}")))
	assert.Equal(t, [][]string{{"delete", "put"}}, inst.transactions())
}
