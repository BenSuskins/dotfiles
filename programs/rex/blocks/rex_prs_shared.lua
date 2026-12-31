-- Commands that the pull request blocks share. rex_look.lua holds their look.

local shared = {}

local command = assert(rex.settings.command, "set settings.command to the rex-prs argv")

local look = require("rex_look")
shared.style, shared.fit = look.style, look.fit

-- Commands run in a module-level timer, not in block callbacks. A callback that
-- waits in rex.exec holds up every key and redraw of its block, and Rex stops
-- rex.exec.start commands as soon as the callback returns. Module timers run
-- one at a time, so a single pump runs all the commands side by side. It exits
-- when none are left.
local waiting, pumping = {}, false

local function finish(job, output, err)
  local ok, problem = pcall(job.done, output, err)
  if not ok then
    rex.log("error", "pull request callback failed: " .. tostring(problem))
  end
  job.block:redraw()
end

-- Do not wrap this in pcall. Before 1.1.0-preview.4, rex.sleep cannot pause
-- inside one.
local function pump()
  local running = {}
  while #waiting > 0 or #running > 0 do
    while #waiting > 0 do
      local job = table.remove(waiting, 1)
      local handle, err = rex.exec.start(job.argv, { timeout = job.options.timeout or 60, stdin = job.options.input })
      if handle then
        job.handle = handle
        running[#running + 1] = job
      else
        finish(job, nil, tostring(err))
      end
    end
    for index = #running, 1, -1 do
      local job = running[index]
      if job.block.cache.closed and not job.options.keep then
        job.handle:kill()
        table.remove(running, index)
      elseif not job.handle:running() then
        table.remove(running, index)
        local result, err = job.handle:wait()
        if not result then
          finish(job, nil, tostring(err))
        elseif result.timed_out then
          finish(job, nil, "timed out")
        elseif not result.ok then
          finish(job, nil, result.stderr:match("[^\r\n]+") or ("exit status " .. tostring(result.code)))
        else
          finish(job, result.stdout)
        end
      end
    end
    rex.sleep(0.05)
  end
  pumping = false
end

-- options.input is sent to the command, options.timeout replaces 60 seconds, and
-- options.keep lets the command finish after its block closes.
function shared.run(self, base, arguments, done, options)
  options = options or {}
  local argv = {}
  for _, part in ipairs(base) do
    argv[#argv + 1] = part
  end
  for _, part in ipairs(arguments) do
    argv[#argv + 1] = part
  end
  waiting[#waiting + 1] = { block = self, argv = argv, done = done, options = options }
  if not pumping then
    pumping = true
    rex.after(0, pump)
  end
end

function shared.fetch(self, arguments, done, options)
  shared.run(self, command, arguments, function(output, err)
    if not output then
      return done(nil, err)
    end
    local ok, value = pcall(rex.json.decode, output)
    if ok and type(value) == "table" then
      done(value)
    else
      done(nil, "rex-prs returned invalid JSON")
    end
  end, options)
end

local function blocks_in(session_id)
  local target = { session_id = session_id }
  local listing, err = rex.call("session.list_blocks", target)
  -- Before 1.1.0-preview.4, only an attached client may list blocks.
  if not listing and rex.call("session.attach", target) then
    listing, err = rex.call("session.list_blocks", target)
    rex.call("session.detach", target)
  end
  return listing and listing.blocks, err
end

-- Opens a block in a new tab of the session that holds this block. It waits for
-- the server, so call it from a key or self:after, never from a done callback.
function shared.open_tab(self, block, label)
  local listing, err = rex.call("session.list")
  if not listing then
    return nil, err
  end
  for _, session in ipairs(listing.sessions) do
    local blocks, problem = blocks_in(session.session_id)
    err = err or problem
    for _, candidate in ipairs(blocks or {}) do
      if candidate.block_id == self.id then
        return rex.session.new_window {
          session_id = session.session_id,
          window_label = shared.fit(label, 60),
          layout = rex.layout.block(block),
        }
      end
    end
  end
  return nil, err or "this block is in no session"
end

return shared
