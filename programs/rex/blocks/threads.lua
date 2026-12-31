-- Claude Code background sessions ("threads") as a Rex custom block. It draws
-- the list and opens threads. claude_threads.lua opens it beside a coordinator.

local look = require("rex_look")
local style, fit = look.style, look.fit

local command = assert(rex.settings.command, "set settings.command to the claude argv")
local interval = 3 -- Seconds between refreshes.

-- Groups in the order they are listed: what needs the user first. The keys are
-- the states that `claude agents --json` documents.
local states = {
  blocked = { order = 1, title = "Needs you", icon = "●", style = style.warning },
  failed = { order = 2, title = "Failed", icon = "×", style = style.negative },
  working = { order = 3, title = "Working", icon = "·", style = style.muted },
  done = { order = 4, title = "Done", icon = "✓", style = style.positive, quiet = true },
  stopped = { order = 5, title = "Stopped", icon = "−", style = style.muted, quiet = true },
}
local unknown = { order = 6, title = "Other", icon = "·", style = style.muted }
local waiting_labels = {
  ["permission prompt"] = "approval",
  ["sandbox request"] = "approval",
  ["input needed"] = "question",
}

local function age(started_at)
  local minutes = math.max(0, math.floor((os.time() - (started_at or 0) / 1000) / 60))
  if minutes < 60 then
    return minutes .. "m"
  elseif minutes < 60 * 24 then
    return math.floor(minutes / 60) .. "h"
  end
  return math.floor(minutes / 60 / 24) .. "d"
end

local function argv(...)
  local result = {}
  for _, part in ipairs(command) do
    result[#result + 1] = part
  end
  for _, part in ipairs { ... } do
    result[#result + 1] = part
  end
  return result
end

local function set_threads(self, sessions)
  local cache, threads = self.cache, {}
  for _, session in ipairs(sessions) do
    -- Interactive sessions, such as the coordinator, are not threads.
    if session.kind == "background" and session.id then
      threads[#threads + 1] = {
        id = session.id,
        name = session.name or session.id,
        cwd = session.cwd or "",
        started_at = session.startedAt or 0,
        state = states[session.state] or unknown,
        waiting = waiting_labels[session.waitingFor],
      }
    end
  end
  table.sort(threads, function(a, b)
    if a.state.order ~= b.state.order then
      return a.state.order < b.state.order
    elseif a.started_at ~= b.started_at then
      return a.started_at > b.started_at
    end
    return a.id < b.id
  end)
  cache.threads, cache.selected = threads, 1
  for index, thread in ipairs(threads) do
    if thread.id == self.state.selected_id then
      cache.selected = index
    end
  end
end

local function refresh(self)
  -- Rex may start with a short PATH, so add the folders that can hold claude.
  local arguments = argv("agents", "--json", "--all")
  if rex.settings.path then
    table.insert(arguments, 1, 'PATH="$PATH:$0"; exec "$@"')
    table.insert(arguments, 2, rex.settings.path)
    table.insert(arguments, 1, "-c")
    table.insert(arguments, 1, "/bin/sh")
  end
  if self.options.cwd then
    arguments[#arguments + 1] = "--cwd"
    arguments[#arguments + 1] = self.options.cwd
  end
  local cache = self.cache
  local result, err = rex.exec(arguments, { timeout = 10 })
  if not result then
    cache.error = tostring(err)
  elseif not result.ok then
    cache.error = result.stderr:match("[^\r\n]+") or ("claude exited with status " .. tostring(result.code))
  else
    local ok, sessions = pcall(rex.json.decode, result.stdout)
    if ok and type(sessions) == "table" then
      cache.error, cache.loaded = nil, true
      set_threads(self, sessions)
    else
      cache.error = "claude returned invalid JSON"
    end
  end
  self:redraw()
end

-- Commands and server calls run in module timers. In a block callback they
-- would hold up the block's keys and redraws.
local blocks = {}
rex.every(interval, function()
  for _, block in pairs(blocks) do
    refresh(block)
  end
end)

-- Opens a thread in a new tab, or focuses the tab that already shows it.
-- Returns an error message, or nil.
local function show_thread(session, open, thread)
  local label = "thread " .. thread.id
  for _, block in ipairs(open) do
    if block.label == label and block.placement ~= "detached" then
      local _, err = rex.call("session.focus_block", { session_id = session, block_id = block.block_id })
      return err
    end
  end
  local window, err = rex.session.new_window {
    session_id = session,
    window_label = rex.text.truncate(thread.name, 60),
    layout = rex.layout.block {
      flavor = "com.superlogical.terminal.shell",
      options = { command = argv("attach", thread.id), cwd = thread.cwd, interactive = true },
    },
  }
  if not window then
    return err
  end
  local _, label_err = rex.session.set_block_label {
    session_id = session,
    block_id = window.block_ids[1],
    label = label,
  }
  return label_err
end

-- A block can move between sessions, so look its session up when needed. Do not
-- wrap this in pcall. Before 1.1.0-preview.4, server calls cannot pause in one.
local function open_thread(self, thread)
  local list, err = rex.call("session.list", {})
  for _, session in ipairs(list and list.sessions or {}) do
    local target = { session_id = session.session_id }
    local listing = rex.session.list_blocks(target)
    -- Before 1.1.0-preview.4, a plugin must attach to a session to use it. It
    -- detaches after, or it would keep control of the size of the new pane.
    local attached = not listing and rex.call("session.attach", target)
    if attached then
      listing = rex.session.list_blocks(target)
    end
    local open, found = listing and listing.blocks or {}, false
    for _, block in ipairs(open) do
      found = found or block.block_id == self.id
    end
    local problem = found and show_thread(session.session_id, open, thread)
    if attached then
      rex.call("session.detach", target)
    end
    if found then
      return problem
    end
  end
  return err or "this block's session was not found"
end

local function select(self, index)
  local cache = self.cache
  cache.selected = math.max(1, math.min(#cache.threads, index))
  local thread = cache.threads[cache.selected]
  self.state.selected_id = thread and thread.id or nil
end

local keys = {
  up = function(self) select(self, self.cache.selected - 1) end,
  down = function(self) select(self, self.cache.selected + 1) end,
  home = function(self) select(self, 1) end,
  ["end"] = function(self) select(self, #self.cache.threads) end,
  enter = function(self)
    local thread = self.cache.threads[self.cache.selected]
    if thread then
      rex.after(0, function()
        local err = open_thread(self, thread)
        self.cache.feedback = err and "Could not open the thread: " .. tostring(err) or nil
        self:redraw()
      end)
    end
  end,
  r = function(self)
    rex.after(0, function() refresh(self) end)
  end,
  q = function(self) self:close() end,
}
keys.k, keys.j, keys.o = keys.up, keys.down, keys.enter

-- One row per thread under a heading per group, with a blank line between groups.
local function list_rows(threads)
  local rows, group = {}, nil
  for index, thread in ipairs(threads) do
    if thread.state ~= group then
      if group then
        rows[#rows + 1] = {}
      end
      group = thread.state
      rows[#rows + 1] = { title = group.title }
    end
    rows[#rows + 1] = { index = index, thread = thread }
  end
  return rows
end

local function draw_thread(frame, y, thread, selected)
  local state = thread.state
  local time = age(thread.started_at)
  local note = thread.waiting and thread.waiting .. "  " or ""
  local name = fit(thread.name, frame.width - 8 - rex.text.width(note .. time))
  frame:print(3, y, state.style(state.icon), " ",
    selected and style.heading(name) or state.quiet and style.muted(name) or name)
  frame:print_right(y, state.style(note), style.muted(time), "  ")
  if selected then
    look.select(frame, y)
  end
end

local function draw_threads(self, frame)
  local cache = self.cache
  local rows, at = list_rows(cache.threads), 1
  for position, row in ipairs(rows) do
    if row.index == cache.selected then
      at = position
    end
  end
  -- Keep the selected thread near the middle.
  local first = math.max(1, math.min(at - math.floor(frame.height / 2), #rows - frame.height + 1))
  for y = 1, math.min(frame.height, #rows) do
    local row = rows[first + y - 1]
    if row.title then
      frame:print(3, y, style.muted(row.title))
    elseif row.thread then
      draw_thread(frame, y, row.thread, row.index == cache.selected)
    end
  end
end

local function draw_header(self, frame)
  local threads = self.cache.threads
  local waiting, done = 0, 0
  for _, thread in ipairs(threads) do
    waiting = waiting + (thread.state == states.blocked and 1 or 0)
    done = done + (thread.state == states.done and 1 or 0)
  end
  frame:print(3, 1, style.heading("Threads"))
  local folder = self.options.cwd and self.options.cwd:match("([^/]+)/*$") or "All projects"
  local alert = waiting > 0 and "● " .. waiting .. (waiting == 1 and " needs you  " or " need you  ") or ""
  frame:print(3, 2, style.muted(fit(folder, frame.width - rex.text.width(alert) - 3)))
  frame:print_right(2, style.warning(alert))
  if #threads > 0 and frame.width >= 32 then
    local label = " " .. done .. " of " .. #threads .. " done  "
    look.progress(frame, 1, done, #threads, frame.width >= 70 and 16 or frame.width >= 44 and 8 or 0, label)
  end
end

local function draw_empty(self, frame)
  local cache = self.cache
  if cache.error then
    frame:print(3, 1, style.negative(fit("× " .. cache.error, frame.width - 2)))
  elseif not cache.loaded then
    frame:print(3, 1, style.muted("Loading threads…"))
  else
    frame:print(3, 1, fit("No threads yet.", frame.width - 2))
    frame:print(3, 2, style.muted(fit("Ask the coordinator to start one.", frame.width - 2)))
  end
end

rex.block_type {
  name = "com.bensuskins.threads.list",
  title = "Claude threads",
  description = "Claude Code background sessions, with the ones that need you first.",

  -- create also runs when Rex restores the block or reloads this file.
  create = function(self)
    self.cache.threads, self.cache.selected = {}, 1
    blocks[self.id] = self
    rex.after(0, function() refresh(self) end)
  end,

  close = function(self) blocks[self.id] = nil end,

  key = function(self, event)
    local action = keys[event.key]
    if action then
      self.cache.feedback = nil
      action(self)
      if blocks[self.id] then
        self:redraw()
      end
    end
  end,

  draw = function(self, frame)
    local cache = self.cache
    if frame.width < 12 or frame.height < 6 then
      return
    end
    local header, body = frame:cut_top(3)
    local content, footer = body:cut_bottom(2)
    draw_header(self, header)
    if #cache.threads == 0 then
      draw_empty(self, content)
    else
      draw_threads(self, content)
    end

    if cache.feedback or cache.error and #cache.threads > 0 then
      local problem = cache.feedback or "Refresh failed: " .. cache.error
      footer:print(3, 2, style.negative(fit(problem, footer.width - 3)))
    else
      look.hints(footer, 2, { { "↑↓", "select" }, { "enter", "open" }, { "r", "refresh" }, { "q", "close" } })
    end
  end,
}
