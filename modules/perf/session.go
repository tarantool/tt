package perf

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/tarantool/go-tarantool/v3"

	"github.com/tarantool/tt/sdk"
)

// sessionInfo describes a session on the instance.
// State: "recording" | "stopped" | "idle". ElapsedSeconds is computed on
// the instance (clocks may differ on a remote host). MaxDuration/Interval
// are ms; MaxSize/Size are bytes. StoppedBy: "stop" | "limit" | "size" | "error".
type sessionInfo struct {
	Type           string `json:"type"            yaml:"type"`
	State          string `json:"state"           yaml:"state"`
	StartedAt      int64  `json:"started_at"      yaml:"started_at"`
	StoppedAt      int64  `json:"stopped_at"      yaml:"stopped_at"`
	ElapsedSeconds int64  `json:"elapsed_seconds" yaml:"elapsed_seconds"`
	MaxDuration    int64  `json:"max_duration"    yaml:"max_duration"`
	MaxSize        int64  `json:"max_size"        yaml:"max_size"`
	Size           int64  `json:"size"            yaml:"size"`
	Samples        int64  `json:"samples"         yaml:"samples"`
	Path           string `json:"path"            yaml:"path"`
	StartedBy      string `json:"started_by"      yaml:"started_by"`
	StoppedBy      string `json:"stopped_by"      yaml:"stopped_by"`
	Error          string `json:"error"           yaml:"error"`
	Mode           string `json:"mode"            yaml:"mode"`
	Interval       int64  `json:"interval"        yaml:"interval"`
}

// stopResult is the data stopFetch returns for commit and output.
type stopResult struct {
	Path           string
	StoppedBy      string
	ErrorMsg       string
	ElapsedSeconds int64
	Size           int64
	MaxSize        int64
}

// mapCallGraphType maps the CLI value (full|leaf) to the sysprof mode (C|L).
// Invalid values are usage errors.
func mapCallGraphType(typ string) (string, error) {
	switch typ {
	case "full":
		return "C", nil
	case "leaf":
		return "L", nil
	default:
		return "", sdk.Usagef("unknown call-graph-type: %s", typ)
	}
}

// parseEvalResponse splits a raw Eval response into the first value and
// a Lua error message ([nil, msg] is a logical failure, err == nil).
func parseEvalResponse(resp []any) (any, string) {
	if len(resp) > 0 && resp[0] != nil {
		return resp[0], ""
	}

	if len(resp) > 1 && resp[1] != nil {
		return nil, fmt.Sprintf("%v", resp[1])
	}

	return nil, ""
}

// sessionInfoFromMap converts a Lua session table to sessionInfo.
// GetTyped(&[]sessionInfo) fails on the map-encoded Lua table
// ("msgpack: number of fields in array-encoded struct has changed"),
// so decode into `any` and map manually. Unknown keys are ignored.
// TestLuaFieldContract guards the key names.
func sessionInfoFromMap(mapVal map[string]any) (sessionInfo, error) {
	info := sessionInfo{} //nolint:exhaustruct_v5

	for _, field := range []struct {
		key string
		dst *string
	}{
		{"type", &info.Type},
		{"state", &info.State},
		{fieldPath, &info.Path},
		{"started_by", &info.StartedBy},
		{"stopped_by", &info.StoppedBy},
		{fieldError, &info.Error},
		{"mode", &info.Mode},
	} {
		if v, ok := mapVal[field.key]; ok && v != nil {
			str, ok := v.(string)
			if !ok {
				return info, fmt.Errorf("%s: %w, got %T",
					field.key, errExpectedString, v)
			}

			*field.dst = str
		}
	}

	for _, field := range []struct {
		key string
		dst *int64
	}{
		{"started_at", &info.StartedAt},
		{"stopped_at", &info.StoppedAt},
		{"elapsed_seconds", &info.ElapsedSeconds},
		{"max_duration", &info.MaxDuration},
		{"max_size", &info.MaxSize},
		{"size", &info.Size},
		{"samples", &info.Samples},
		{"interval", &info.Interval},
	} {
		if v, ok := mapVal[field.key]; ok && v != nil {
			n, err := intFromMsgpack(v)
			if err != nil {
				return info, fmt.Errorf("%s: %w", field.key, err)
			}

			*field.dst = n
		}
	}

	return info, nil
}

// watchdogPlaceholder is replaced with watchdogLuaScript via strings.Replace
// (not fmt.Sprintf: the Lua source has literal '%' in os.date/format).
const watchdogPlaceholder = "__TT_PERF_WATCHDOG__"

// startLuaScript starts the profiler and the watchdog in one eval.
// External data comes via args (prof_type, mode, interval, max_duration,
// max_size, client); the embedded watchdog shares locals. State:
// _G.__tt_perf = { cpu, memory, last_cpu, last_memory }.
const startLuaScript = `
	local misc  = rawget(_G, 'misc') or require('misc')
	local fiber = require('fiber')
	local fio   = require('fio')
	local clock = require('clock')

	local args = ...
	local prof_type    = args.prof_type
	local mode         = args.mode
	local interval     = args.interval
	local max_duration = args.max_duration
	local max_size     = args.max_size
	local client       = args.client

	local perf = rawget(_G, '__tt_perf')
	if perf == nil then
		perf = {}
		rawset(_G, '__tt_perf', perf)
	end

	if perf[prof_type] ~= nil then
		local s = perf[prof_type]
		return nil, prof_type .. ' profiling already running since ' ..
			os.date('!%FT%TZ', s.started_at) ..
			', started by ' .. tostring(s.client)
	end
	if perf['last_' .. prof_type] ~= nil then
		local s = perf['last_' .. prof_type]
		return nil, prof_type .. ' profile of ' ..
			os.date('!%FT%TZ', s.started_at) ..
			' is not taken yet: take it with tt perf stop --type ' .. prof_type
	end

	-- Private per-session dir (fio.tempdir, 0700): the engine follows symlinks, 
	-- so the dir must be owned exclusively.
	local dir, derr = fio.tempdir()
	if dir == nil then return nil, tostring(derr) end
	local path = dir .. '/' .. prof_type .. '.prof'

	local ok, err
	if prof_type == 'cpu' then
		ok, err = misc.sysprof.start({
			mode = mode,
			interval = interval,
			path = path,
		})
	else
		ok, err = misc.memprof.start(path)
	end
	if not ok then
		-- fio.rmtree: a failed start can leave a partial profile inside dir; 
		-- rmdir would fail on a non-empty dir.
		fio.rmtree(dir)
		return nil, tostring(err)
	end

	local session = {
		path         = path,
		dir          = dir,
		started_at   = os.time(),
		started_mono = clock.monotonic(),
		limit        = max_duration,
		max_size     = max_size,
		client       = client,
	}
	if prof_type == 'cpu' then
		session.mode     = mode
		session.interval = interval
	end

	-- Publish before creating the watchdog: its first tick after sleep(1)
	-- checks perf[prof_type] == session and must see the assignment.
	perf[prof_type] = session

	-- Wrap watchdog setup in pcall: on failure roll back the profiler start,
	-- session record and temp dir.
	local ok_wd, err_wd = pcall(function()
		__TT_PERF_WATCHDOG__
	end)
	if not ok_wd then
		if prof_type == 'cpu' then
			pcall(misc.sysprof.stop)
		else
			pcall(misc.memprof.stop)
		end
		perf[prof_type] = nil
		pcall(fio.rmtree, dir)
		return nil, 'watchdog setup failed: ' .. tostring(err_wd)
	end

	return { path = path }
`

// startSession starts the profiler and watchdog atomically in one eval.
// mode is the already-mapped sysprof mode ("C"|"L"). interval/maxDuration
// are converted to ms; maxSize is bytes; startedBy is user@host.
func startSession(conn *tarantool.Connection,
	profType string, interval time.Duration, mode string,
	maxDuration time.Duration, maxSize int64, startedBy string) error {
	// strings.Replace, not fmt.Sprintf: the Lua source has literal '%'.
	// Limited to 1 occurrence — the placeholder appears once.
	luaScript := strings.Replace(startLuaScript,
		watchdogPlaceholder, watchdogLuaScript, 1)

	args := []any{map[string]any{
		argProfType:    profType,
		"mode":         mode,
		"interval":     interval.Milliseconds(),
		"max_duration": maxDuration.Milliseconds(),
		"max_size":     maxSize,
		"client":       startedBy,
	}}

	resp, err := conn.Do(
		tarantool.NewEvalRequest(luaScript).Args(args)).Get()
	if err != nil {
		return fmt.Errorf("start %s profiling: %w", profType, err)
	}

	first, luaErr := parseEvalResponse(resp)
	if luaErr != "" {
		return fmt.Errorf("%w %s: %s",
			errStartProfiling, profType, mapStartError(profType, luaErr))
	}

	if first == nil {
		return fmt.Errorf("%w %s: unknown error", errStartProfiling, profType)
	}

	return nil
}

// mapStartError maps "profiler is disabled" to the per-type platform
// message (cpu: Linux x86_64 only, memory: x86_64 only). Other errors
// pass through unchanged.
func mapStartError(profType, msg string) string {
	if strings.Contains(msg, "profiler is disabled") {
		if profType == profTypeCPU {
			return "cpu profiling is not available on this instance (Linux x86_64 only)"
		}

		return "memory profiling is not available on this instance (x86_64 only)"
	}

	return msg
}

// msgpack v5 decodes the returned table as map[string]any.
//
//nolint:dupword // lua: nested 'end' close blocks.
const stopLuaScript = `
	local misc  = rawget(_G, 'misc') or require('misc')

	local args = ...
	local prof_type = args.prof_type

	local perf = rawget(_G, '__tt_perf')
	if perf == nil then
		return nil, 'no profiling session'
	end

	local session = perf[prof_type] or perf['last_' .. prof_type]
	if session == nil then
		return nil, 'no profiling session'
	end

	-- If active, stop the engine. The already-stopped path (last_*) just
	-- reports the recorded state — the watchdog (or a previous stop) has
	-- already run engine stop and the file is ready for fetch.
	if perf[prof_type] ~= nil then
		if session.stopping then
			return nil, 'stop is already in progress'
		end
		session.stopping = true

		local stop_fn
		if prof_type == 'cpu' then
			stop_fn = misc.sysprof.stop
		else
			stop_fn = misc.memprof.stop
		end
		local pok, r_ok, r_err, r_errno = pcall(stop_fn)

		-- Ownership check: did the watchdog or another stop finalize while
		-- we were inside engine stop()?
		if perf[prof_type] == session then
			session.stopping = nil
			session.stopping_since = nil
			session.stopped_at = os.time()

			if not pok then
				session.stopped_by = 'error'
				-- Tarantool errors are often tables with .err; 
				-- tostring on a table gives "table: 0x...".
				if type(r_ok) == 'table' and r_ok.err then
					session.error = tostring(r_ok.err)
				else
					session.error = tostring(r_ok)
				end
			elseif r_ok then
				session.stopped_by = 'stop'
			else
				session.stopped_by = 'error'
				if r_errno and r_errno ~= 0 then
					session.error = string.format('%s (errno %s)',
						tostring(r_err), tostring(r_errno))
				else
					session.error = tostring(r_err)
				end
			end
			perf[prof_type], perf['last_' .. prof_type] = nil, session

			if session.watchdog then
				pcall(function() session.watchdog:cancel() end)
				session.watchdog = nil
			end
		else
			-- Watchdog or another stop finalized first. Use its verdict.
			session = perf['last_' .. prof_type]
			if session == nil then
				return nil, 'session disappeared during stop'
			end
		end
	end

	-- elapsed_seconds: defensive zero if stopped_at is missing.
	local elapsed = 0
	if session.stopped_at and session.started_at then
		elapsed = session.stopped_at - session.started_at
		if elapsed < 0 then elapsed = 0 end
	end

	return {
		path            = session.path,
		started_at      = session.started_at,
		stopped_at      = session.stopped_at,
		elapsed_seconds = elapsed,
		stopped_by      = session.stopped_by,
		error           = session.error,
		max_size        = session.max_size or 0,
	}
`

// fetchErrorTimeout bounds the fetch when stopped_by == "error":
// the file may still be growing.
const fetchErrorTimeout = 5 * time.Minute

// stopFetch stops the profiler (if active) and fetches the profile into w.
// Does not remove the remote file or clear the record — stopCommit does.
// On StoppedBy == "error" the file is still fetched.
func stopFetch(ctx context.Context, conn *tarantool.Connection,
	profType string, writer io.Writer) (stopResult, error) {
	args := []any{map[string]any{argProfType: profType}}

	resp, err := conn.Do(tarantool.NewEvalRequest(stopLuaScript).
		Args(args)).Get()
	if err != nil {
		return stopResult{}, fmt.Errorf("stop %s profiling: %w", profType, err)
	}

	first, luaErr := parseEvalResponse(resp)
	if luaErr != "" {
		return stopResult{}, fmt.Errorf("%w %s: %s",
			errStopProfiling, profType, luaErr)
	}

	if first == nil {
		return stopResult{}, fmt.Errorf("%w: %s",
			errNoProfilingSession, profType)
	}

	// stopLuaScript returns a table with string keys (path, started_at,
	// stopped_at, stopped_by, error). vmihailenco/msgpack/v5 decodes it
	// as map[string]any — a bare `first.(map[any]any)` assertion fails.
	mapVal, err := asStringKeyMap(first)
	if err != nil {
		return stopResult{}, fmt.Errorf("stop %s profiling: %w", profType, err)
	}

	result := stopResult{} //nolint:exhaustruct_v5
	if v, ok := mapVal[fieldPath].(string); ok {
		result.Path = v
	}

	if v, ok := mapVal["stopped_by"].(string); ok {
		result.StoppedBy = v
	}

	if v, ok := mapVal[fieldError].(string); ok {
		result.ErrorMsg = v
	}

	if v, ok := mapVal["elapsed_seconds"]; ok && v != nil {
		elapsed, eerr := intFromMsgpack(v)
		if eerr != nil {
			return stopResult{}, fmt.Errorf(
				"stop %s profiling: elapsed_seconds: %w", profType, eerr)
		}

		result.ElapsedSeconds = elapsed
	}

	if v, ok := mapVal["max_size"]; ok && v != nil {
		maxSize, merr := intFromMsgpack(v)
		if merr != nil {
			return stopResult{}, fmt.Errorf(
				"stop %s profiling: max_size: %w", profType, merr)
		}

		result.MaxSize = maxSize
	}

	if result.Path == "" {
		return stopResult{}, fmt.Errorf("%w %s: %w",
			errStopProfiling, profType, errEmptyRemotePath)
	}

	expected, err := fetchSize(conn, result.Path)
	if err != nil {
		return result, fmt.Errorf("stat profile: %w", err)
	}

	fetchCtx := ctx

	var (
		cancel   context.CancelFunc
		maxBytes int64
	)

	if result.StoppedBy == stoppedByError {
		fetchCtx, cancel = context.WithTimeout(ctx, fetchErrorTimeout)
		defer cancel()

		maxBytes = result.MaxSize
	}

	total, err := fetchProfile(fetchCtx, conn, result.Path, writer, maxBytes)
	if err != nil {
		return result, fmt.Errorf("fetch profile: %w", err)
	}

	if total < expected ||
		(result.StoppedBy != stoppedByError && total > expected) {
		return result, fmt.Errorf(
			"%w: got %d of %d bytes", errFetchSizeMismatch, total, expected)
	}

	result.Size = total

	return result, nil
}

// stopCommitLuaScript removes the remote file and clears the record in one
// eval. The path guard prevents a stale confirmation from removing a new
// session's file.
const stopCommitLuaScript = `
	local fio = require('fio')

	local args = ...
	local prof_type = args.prof_type
	local path = args.path

	local perf = rawget(_G, '__tt_perf')
	if perf == nil then return true end

	local key = 'last_' .. prof_type
	if perf[key] ~= nil and perf[key].path == path then
		perf[key] = nil
	end

	fio.unlink(path)
	fio.rmdir(fio.dirname(path))
	return true
`

// stopCommit removes the remote file and clears the record. Best-effort:
// the local profile is on disk, so a failure here is a warning.
func stopCommit(conn *tarantool.Connection,
	profType, path string, errW io.Writer) {
	args := []any{map[string]any{
		argProfType: profType,
		fieldPath:   path,
	}}

	_, err := conn.Do(tarantool.NewEvalRequest(stopCommitLuaScript).
		Args(args)).Get()
	if err != nil {
		_, _ = fmt.Fprintf(errW,
			"warning: failed to clean up %s session on the instance: %v\n",
			profType, err)
	}
}

// statusLuaScript returns one record per profile type in stable order
// (cpu, memory). Types with no session are reported as state='idle'.
// samples is queried only for recording cpu sessions.
//
//nolint:dupword // lua: nested 'end' close blocks.
const statusLuaScript = `
	local misc  = rawget(_G, 'misc') or require('misc')
	local fio   = require('fio')
	local clock = require('clock')

	local perf = rawget(_G, '__tt_perf') or {}

	local result = {}
	for _, prof_type in ipairs({'cpu', 'memory'}) do
		local s = perf[prof_type]
		local state = 'recording'
		if s == nil then
			s = perf['last_' .. prof_type]
			state = 'stopped'
		end

		if s == nil then
			table.insert(result, {
				type            = prof_type,
				state           = 'idle',
				started_at      = 0,
				stopped_at      = 0,
				elapsed_seconds = 0,
				max_duration    = 0,
				max_size        = 0,
				size            = 0,
				samples         = 0,
				path            = '',
				started_by      = '',
				stopped_by      = '',
				error           = '',
				mode            = '',
				interval        = 0,
			})
		else
			local st = fio.stat(s.path)

			-- elapsed_seconds on the instance: stopped uses wall-clock diff, 
			-- recording uses clock.monotonic().
			local since = 0
			if s.stopped_at and s.stopped_at > 0 then
				since = s.stopped_at - s.started_at
			elseif s.started_mono then
				since = clock.monotonic() - s.started_mono
			end
			if since < 0 then since = 0 end

			local samples = 0
			if prof_type == 'cpu' and state == 'recording' then
				local ok, report = pcall(function()
					return misc.sysprof.report()
				end)
				if ok and report then
					samples = report.samples or 0
				end
			end
			table.insert(result, {
				type            = prof_type,
				state           = state,
				started_at      = s.started_at or 0,
				stopped_at      = s.stopped_at or 0,
				elapsed_seconds = math.floor(since),
				max_duration    = s.limit or 0,
				max_size        = s.max_size or 0,
				size            = st and st.size or 0,
				samples         = samples,
				path            = s.path or '',
				started_by      = s.client or '',
				stopped_by      = s.stopped_by or '',
				error           = s.error or '',
				mode            = s.mode or '',
				interval        = s.interval or 0,
			})
		end
	end
	return result
`

// statusSessions returns the state of all profile types on the instance.
// Decoded manually (see sessionInfoFromMap), not via GetTyped.
func statusSessions(conn *tarantool.Connection) ([]sessionInfo, error) {
	resp, err := conn.Do(tarantool.NewEvalRequest(statusLuaScript)).Get()
	if err != nil {
		return nil, fmt.Errorf("status request failed: %w", err)
	}

	first, luaErr := parseEvalResponse(resp)
	if luaErr != "" {
		return nil, fmt.Errorf("%w: %s", errStatusRequest, luaErr)
	}

	if first == nil {
		return []sessionInfo{}, nil
	}

	arr, ok := first.([]any)
	if !ok {
		return nil, fmt.Errorf("%w: %T", errUnexpectedStatusType, first)
	}

	result := make([]sessionInfo, 0, len(arr))
	for idx, item := range arr {
		mapVal, merr := asStringKeyMap(item)
		if merr != nil {
			return nil, fmt.Errorf("status request: item %d: %w", idx, merr)
		}

		s, serr := sessionInfoFromMap(mapVal)
		if serr != nil {
			return nil, fmt.Errorf("status request: item %d: %w", idx, serr)
		}

		result = append(result, s)
	}

	return result, nil
}
