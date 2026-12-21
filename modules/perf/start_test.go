//nolint:testpackage // white-box tests access internal functions.
package perf

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseByteSize(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    int64
		wantErr bool
	}{
		{name: "plain bytes", in: "1048576", want: 1048576},
		{name: "zero", in: "0", want: 0},
		{name: "MB upper", in: "16MB", want: 16 << 20},
		{name: "MB lower", in: "16mb", want: 16 << 20},
		{name: "MB mixed", in: "16Mb", want: 16 << 20},
		{name: "MiB", in: "16MiB", want: 16 << 20},
		{name: "MB with space", in: "16 MB", want: 16 << 20},
		{name: "trimmed", in: "  16MB  ", want: 16 << 20},
		{name: "GB", in: "1GB", want: 1 << 30},
		{name: "GiB", in: "1GiB", want: 1 << 30},
		{name: "KiB", in: "64KiB", want: 64 << 10},
		{name: "K short", in: "64K", want: 64 << 10},
		{name: "B suffix", in: "100B", want: 100},
		{name: "negative", in: "-1", wantErr: true},
		{name: "negative MB", in: "-128MB", wantErr: true},
		{name: "garbage", in: "abc", wantErr: true},
		{name: "empty", in: "", wantErr: true},
		{name: "whitespace only", in: "   ", wantErr: true},
		{name: "float", in: "16.5MB", wantErr: true},
		{name: "no digits before suffix", in: "MB", wantErr: true},
		{name: "trailing garbage", in: "16MB extra", wantErr: true},
		{name: "overflow", in: "9999999999999GB", wantErr: true},
	}

	//nolint:varnamelen // tc is conventional for table-driven tests.
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseByteSize(tc.in)
			if tc.wantErr {
				require.Error(t, err, "input=%q", tc.in)

				return
			}

			require.NoError(t, err, "input=%q", tc.in)
			assert.Equal(t, tc.want, got, "input=%q", tc.in)
		})
	}
}
