package perf

// watchdogLuaScript is embedded into startLuaScript via watchdogPlaceholder
// (strings.Replace, not fmt.Sprintf — startLuaScript has literal '%').
// Requires locals: prof_type, max_duration (ms), max_size (bytes), session,
// fio, fiber, clock, misc. Sets session.watchdog.
// session.stopping is a mutual-exclusion flag; if stopping persists >=
// STOPPING_TIMEOUT the watchdog finalizes as 'error' without re-entering
// engine stop(). Never deletes the profile.
//
//nolint:dupword // lua: nested 'end' close blocks.
const watchdogLuaScript = `
		local STOPPING_TIMEOUT = 5

		local function _tt_perf_stop_and_finalize(reason)
			local cur = rawget(_G, '__tt_perf')
			if cur == nil or cur[prof_type] ~= session then
				return
			end
			if session.stopping then
				return  -- manual stop owns this session
			end

			session.stopping = true

			local stop_fn
			if prof_type == 'cpu' then
				stop_fn = misc.sysprof.stop
			else
				stop_fn = misc.memprof.stop
			end
			local pok, r_ok, r_err, r_errno = pcall(stop_fn)

			cur = rawget(_G, '__tt_perf')
			if cur == nil or cur[prof_type] ~= session then
				return  -- session replaced while stop() was yielding
			end

			session.stopping = nil
			session.stopped_at = os.time()
			session.watchdog = nil   -- watchdog is finishing: do not leave
			                         -- a dangling fiber pointer on the session
			if not pok then
				session.stopped_by = 'error'
				if type(r_ok) == 'table' and r_ok.err then
					session.error = tostring(r_ok.err)
				else
					session.error = tostring(r_ok)
				end
			elseif r_ok then
				session.stopped_by = reason
			else
				session.stopped_by = 'error'
				if r_errno and r_errno ~= 0 then
					session.error = string.format('%s (errno %s)',
						tostring(r_err), tostring(r_errno))
				else
					session.error = tostring(r_err)
				end
			end

			cur[prof_type], cur['last_' .. prof_type] = nil, session
		end

		-- Finalize on manual-stop timeout without re-entering engine stop():
		-- the pending manual call may still be in progress.
		local function _tt_perf_timeout_finalize()
			local cur = rawget(_G, '__tt_perf')
			if cur == nil or cur[prof_type] ~= session then
				return
			end
			session.stopping = nil
			session.stopping_since = nil
			session.watchdog = nil
			session.stopped_at = os.time()
			session.stopped_by = 'error'
			session.error = 'manual stop timeout, finalized by watchdog'
			cur[prof_type], cur['last_' .. prof_type] = nil, session
		end

		local fh = fiber.create(function()
			while true do
				fiber.sleep(1)

				local cur = rawget(_G, '__tt_perf')
				if cur == nil or cur[prof_type] ~= session then
					return
				end

				if session.stopping then
					if not session.stopping_since then
						session.stopping_since = clock.monotonic()
					end
					if clock.monotonic() - session.stopping_since
					   >= STOPPING_TIMEOUT then
						_tt_perf_timeout_finalize()
						return
					end
				else
					if max_duration > 0 and
					   (clock.monotonic() - session.started_mono) * 1000
					   >= max_duration then
						_tt_perf_stop_and_finalize('limit')
						return
					end

					if max_size > 0 then
						local st = fio.stat(session.path)
						if st and st.size + 8 * 1024 * 1024 >= max_size then
							_tt_perf_stop_and_finalize('size')
							return
						end
					end
				end
			end
		end)

		fh:name('tt-perf/' .. prof_type .. '-watchdog')
		session.watchdog = fh
	`
