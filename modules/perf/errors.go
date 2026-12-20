package perf

import "errors"

var (
	// Errors for fetch.go.
	errStatProfile         = errors.New("stat profile")
	errEmptyResponse       = errors.New("empty response")
	errUnexpectedRespType  = errors.New("unexpected response type")
	errProfileStillGrowing = errors.New("profile is still growing")

	// Errors for platform.go.
	errUnexpectedIntType = errors.New("unexpected integer type")
	errNonStringKey      = errors.New("non-string key")
	errUnexpectedMapType = errors.New("unexpected map type")
	errEmptyCapResp      = errors.New("capability check: empty response")
	errCPUUnavailable    = errors.New(
		"cpu profiling is not available on this instance (Linux x86_64 only)")
	errMemUnavailable = errors.New(
		"memory profiling is not available on this instance (x86_64 only)")
	errUnknownProfType = errors.New("unknown profile type")

	// Errors for session.go.
	errExpectedString       = errors.New("expected string")
	errStartProfiling       = errors.New("start profiling")
	errStopProfiling        = errors.New("stop profiling")
	errNoProfilingSession   = errors.New("no profiling session")
	errEmptyRemotePath      = errors.New("empty remote path")
	errFetchSizeMismatch    = errors.New("fetch profile size mismatch")
	errStatusRequest        = errors.New("status request")
	errUnexpectedStatusType = errors.New("unexpected status response type")

	// Errors for start.go.
	errEmptySize       = errors.New("empty size")
	errSizeNonNegative = errors.New("size must be non-negative")
	errSizeOverflow    = errors.New("size overflows int64")
	errInvalidSize     = errors.New("invalid size")

	// Errors for stop.go.
	errMultipleSessions = errors.New("multiple sessions active: specify --type")
)
