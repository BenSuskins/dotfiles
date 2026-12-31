-- Colors, text and commands that the pull request blocks share.

local shared = {}

local command = assert(rex.settings.command, "set settings.command to the rex-prs argv")

-- Neon marks what needs attention; everything else stays gray. Light terminals
-- get a darker shade of the same hue.
local color = {
  green = { light = "#1a7f37", dark = "#64ff35" },
  yellow = { light = "#9a6700", dark = "#ffe600" },
  pink = { light = "#cf222e", dark = "#ff477e" },
  cyan = { light = "#0969da", dark = "#00e5ff" },
  gray = { light = "#6e7781", dark = "#7d8590" },
  surface = { light = "#eaeef2", dark = "#262b36" },
  cursor = { light = "#dde3ea", dark = "#2f3242" },
  faint = { light = "#afb8c1", dark = "#4c5166" },
  added = { light = "#e6ffec", dark = "#1e2f2f" },
  added_word = { light = "#abf2bc", dark = "#2a5e47" },
  removed = { light = "#ffebe9", dark = "#33222f" },
  removed_word = { light = "#ffc1ba", dark = "#71294a" },
  violet = { light = "#8250df", dark = "#c4a7ff" },
  sand = { light = "#0a3069", dark = "#e3d9a0" },
  blue = { light = "#0550ae", dark = "#8fd3ff" },
}

local style = {
  heading = rex.tui.style { bold = true },
  section = rex.tui.style { fg = color.gray, bold = true },
  accent = rex.tui.style { fg = color.cyan, bold = true },
  muted = rex.tui.style { fg = color.gray },
  positive = rex.tui.style { fg = color.green },
  warning = rex.tui.style { fg = color.yellow },
  negative = rex.tui.style { fg = color.pink, bold = true },
  selected = rex.tui.style { bg = color.surface },
  rule = rex.tui.style { fg = color.surface },
  cursor = rex.tui.style { bg = color.cursor },
  added = rex.tui.style { bg = color.added },
  removed = rex.tui.style { bg = color.removed },
  added_word = rex.tui.style { bg = color.added_word },
  removed_word = rex.tui.style { bg = color.removed_word },
  faint = rex.tui.style { fg = color.faint },
  -- Syntax classes from rex-prs. They stay softer than the neon status colors.
  comment = rex.tui.style { fg = color.gray, italic = true },
  keyword = rex.tui.style { fg = color.violet },
  string = rex.tui.style { fg = color.sand },
  number = rex.tui.style { fg = color.sand },
  name = rex.tui.style { fg = color.blue },
}
style.neutral, style.info = style.muted, style.muted
shared.style = style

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

function shared.fit(text, width)
  text = tostring(text):gsub("%c", " ")
  if rex.text.width(text) <= width then
    return text
  elseif width < 1 then
    return ""
  end
  return rex.text.truncate(text, width - 1) .. "…"
end

-- Opens a block in a new tab of the session that holds this block. It waits for
-- the server, so call it from a key or self:after, never from a done callback.
function shared.open_tab(self, block, label)
  local listing, err = rex.call("session.list")
  if not listing then
    return nil, err
  end
  for _, session in ipairs(listing.sessions) do
    local content = rex.call("session.list_blocks", { session_id = session.session_id }) or { blocks = {} }
    for _, candidate in ipairs(content.blocks) do
      if candidate.block_id == self.id then
        return rex.session.new_window {
          session_id = session.session_id,
          window_label = shared.fit(label, 60),
          layout = rex.layout.block(block),
        }
      end
    end
  end
  return nil, "this block is in no session"
end

return shared
