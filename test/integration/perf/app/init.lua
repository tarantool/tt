local fiber = require('fiber')

-- Do not wait for the busy loop to finish on shutdown.
-- Without this, Tarantool waits `on_shutdown_trigger_timeout` (3s by default)
-- for every fiber before force-exiting.
box.ctl.set_on_shutdown_timeout(0)

local shutdown = false
box.ctl.on_shutdown(function()
    shutdown = true
end)

-- Busy loop so the profiler can collect samples.
fiber.create(function()
    while not shutdown do
        fiber.sleep(0.01)
    end
end)