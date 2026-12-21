package perf

import (
	"fmt"
	"math"

	"github.com/tarantool/go-tarantool/v3"
)

// capabilitiesLuaScript returns the instance platform and capability flags.
const capabilitiesLuaScript = `
	local misc = rawget(_G, 'misc') or require('misc')

	local function available(name, fallback)
		if type(misc) ~= 'table' or type(misc[name]) ~= 'table' then return false end
		if misc[name].available ~= nil then return misc[name].available end
		return fallback
	end

	return {
		sysprof = available('sysprof', jit.os == 'Linux' and jit.arch == 'x64'),
		memprof = available('memprof', jit.arch == 'x64'),
		name    = box.info.name,
	}
`

// intFromMsgpack accepts every integer width msgpack/v5 can produce when
// decoding into `any` (uint16 for a small pid, etc.).
func intFromMsgpack(value any) (int64, error) {
	switch num := value.(type) {
	case int8:
		return int64(num), nil
	case int16:
		return int64(num), nil
	case int32:
		return int64(num), nil
	case int64:
		return num, nil
	case uint8:
		return int64(num), nil
	case uint16:
		return int64(num), nil
	case uint32:
		return int64(num), nil
	case uint64:
		if num > math.MaxInt64 {
			return 0, fmt.Errorf("%w: %d", errSizeOverflow, num)
		}

		return int64(num), nil
	case int:
		return int64(num), nil
	case uint:
		if uint64(num) > math.MaxInt64 {
			return 0, fmt.Errorf("%w: %d", errSizeOverflow, num)
		}

		return int64(num), nil
	}

	return 0, fmt.Errorf("%w: %T", errUnexpectedIntType, value)
}

// asStringKeyMap normalizes a decoded msgpack map to map[string]any.
// msgpack v5 decodes all-string-key maps as map[string]any, others as
// map[any]any.
func asStringKeyMap(value any) (map[string]any, error) {
	switch mp := value.(type) {
	case map[string]any:
		return mp, nil
	case map[any]any:
		out := make(map[string]any, len(mp))
		for k, val := range mp {
			ks, ok := k.(string)
			if !ok {
				return nil, fmt.Errorf("%w: %T", errNonStringKey, k)
			}

			out[ks] = val
		}

		return out, nil
	}

	return nil, fmt.Errorf("%w: %T", errUnexpectedMapType, value)
}

// capabilities is the parsed result of capabilitiesLuaScript.
type capabilities struct {
	Sysprof bool
	Memprof bool
	Name    string
}

// checkCapabilities runs the capability-check eval (the first eval of any
// perf command) and returns the parsed result.
func checkCapabilities(conn *tarantool.Connection) (*capabilities, error) {
	resp, err := conn.Do(tarantool.NewEvalRequest(capabilitiesLuaScript)).Get()
	if err != nil {
		return nil, fmt.Errorf("capability check failed: %w", err)
	}

	if len(resp) == 0 || resp[0] == nil {
		return nil, errEmptyCapResp
	}

	mapVal, err := asStringKeyMap(resp[0])
	if err != nil {
		return nil, fmt.Errorf("capability check: %w", err)
	}

	caps := &capabilities{} //nolint:exhaustruct_v5

	if v, ok := mapVal["sysprof"].(bool); ok {
		caps.Sysprof = v
	}

	if v, ok := mapVal["memprof"].(bool); ok {
		caps.Memprof = v
	}

	if v, ok := mapVal["name"].(string); ok {
		caps.Name = v
	}

	return caps, nil
}

// validatePlatform checks the requested profile type is available on the
// instance. Messages match the spec's error table.
func validatePlatform(caps *capabilities, profType string) error {
	switch profType {
	case profTypeCPU:
		if !caps.Sysprof {
			return errCPUUnavailable
		}
	case profTypeMemory:
		if !caps.Memprof {
			return errMemUnavailable
		}
	default:
		return fmt.Errorf("%w: %s", errUnknownProfType, profType)
	}

	return nil
}

func checkPlatform(conn *tarantool.Connection, profType string) error {
	caps, err := checkCapabilities(conn)
	if err != nil {
		return err
	}

	return validatePlatform(caps, profType)
}
