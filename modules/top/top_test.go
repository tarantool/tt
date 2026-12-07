package top_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tarantool/tt/modules/top"
	"github.com/tarantool/tt/sdk/sdktest"
)

func TestTopNotImplemented(t *testing.T) {
	t.Parallel()

	got := sdktest.Run(t, top.New, "top")
	require.EqualError(t, got.Err, "not implemented")
}
