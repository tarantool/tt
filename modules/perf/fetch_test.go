//nolint:testpackage // white-box tests access internal functions.
package perf

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseFetchChunk(t *testing.T) {
	cases := []struct {
		name      string
		resp      []any
		wantChunk []byte
		wantEOF   bool
		wantErr   bool
	}{
		{
			name:      "binary chunk",
			resp:      []any{[]byte{1, 2, 3}},
			wantChunk: []byte{1, 2, 3},
		},
		{
			name:      "string chunk from iproto",
			resp:      []any{"abc"},
			wantChunk: []byte("abc"),
		},
		{
			name:    "empty string is EOF",
			resp:    []any{""},
			wantEOF: true,
		},
		{
			name:    "nil is EOF",
			resp:    []any{nil},
			wantEOF: true,
		},
		{
			name:    "empty response is EOF",
			resp:    []any{},
			wantEOF: true,
		},
		{
			name:    "lua error tuple",
			resp:    []any{nil, "no profile file"},
			wantErr: true,
		},
		{
			name:    "error wins even with data",
			resp:    []any{"partial", "err"},
			wantErr: true,
		},
		{
			name:    "wrong value type",
			resp:    []any{123},
			wantErr: true,
		},
	}

	//nolint:varnamelen // tc is conventional for table-driven tests.
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			chunk, eof, err := parseFetchChunk(tc.resp)
			if tc.wantErr {
				require.Error(t, err)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tc.wantEOF, eof)
			assert.Equal(t, tc.wantChunk, chunk)
		})
	}
}
