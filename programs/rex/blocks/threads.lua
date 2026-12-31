-- Claude Code background sessions ("threads") as a Rex custom block. It draws
-- the list and opens threads. claude_threads.lua opens it beside a coordinator.

local command = assert(rex.settings.command, "set settings.command to the claude argv")
local interval = 3 -- Seconds between refreshes.
local card_height = 3 -- Title, status and a blank line.

-- Neon on dark terminals, a darker shade of the same hue on light ones.
local color = {
  green = { light = "#1a7f37", dark = "#64ff35" },
  yellow = { light = "#9a6700", dark = "#ffe600" },
  pink = { light = "#cf222e", dark = "#ff477e" },
  gray = { light = "#6e7781", dark = "#7d8590" },
  surface = { light = "#eaeef2", dark = "#262b36" },
}
local style = {
  heading = rex.tui.style { bold = true },
  muted = rex.tui.style { fg = color.gray },
  good = rex.tui.style { fg = color.green },
  attention = rex.tui.style { fg = color.yellow, bold = true },
  bad = rex.tui.style { fg = color.pink, bold = true },
  selected = rex.tui.style { bg = color.surface },
}

-- Ordered by what needs the user first. Keys are the states that
-- `claude agents --json` documents.
local states = {
  blocked = { order = 1, label = "Needs you", style = style.attention },
  failed = { order = 2, label = "Failed", style = style.bad },
  working = { order = 3, label = "Working", style = style.muted },
  done = { order = 4, label = "Done", style = style.good },
  stopped = { order = 5, label = "Stopped", style = style.muted },
}
local unknown = { order = 6, label = "Unknown", style = style.muted }
local waiting_labels = {
  ["permission prompt"] = "Needs approval",
  ["sandbox request"] = "Needs approval",
  ["input needed"] = "Has a question",
}

local function fit(text, width)
  text = tostring(text):gsub("%c", " ")
  if rex.text.width(text) <= width then
    return text
  elseif width < 1 then
    return ""
  end
  return rex.text.truncate(text, width - 1) .. "…"
end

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

local function draw_card(frame, y, thread, selected)
  local state = thread.state
  local edge = state.style(selected and "┃" or "│")
  local title = fit(thread.name, frame.width - 4)
  frame:print(1, y, edge, " ", selected and style.heading(title) or title)
  if y < frame.height then
    local label = fit(thread.waiting or state.label, frame.width - 4)
    local place = (thread.cwd:match("([^/]+)/*$") or "") .. " · " .. age(thread.started_at)
    place = fit(place, frame.width - rex.text.width(label) - 6)
    frame:print(1, y + 1, edge, " ", style.muted(place))
    frame:print_right(y + 1, state.style(label .. " "))
  end
  if selected then
    for line = y, math.min(y + 1, frame.height) do
      frame:row(line):apply(style.selected)
    end
  end
end

local function draw_empty(self, frame)
  local cache = self.cache
  if cache.error then
    frame:print(3, 1, style.bad(fit("× " .. cache.error, frame.width - 2)))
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
    if frame.width < 8 or frame.height < 4 then
      return
    end
    local header, body = frame:cut_top(2)
    local content, footer = body:cut_bottom(1)

    header:print(3, 1, style.heading("Threads"))
    local waiting = 0
    for _, thread in ipairs(cache.threads) do
      waiting = waiting + (thread.state == states.blocked and 1 or 0)
    end
    if waiting > 0 and frame.width >= 32 then
      header:print_right(1, style.attention(waiting .. (waiting == 1 and " needs you " or " need you ")))
    end

    if #cache.threads == 0 then
      draw_empty(self, content)
    else
      -- Scroll by whole cards and keep the selected one near the middle.
      local visible = math.max(1, math.floor((content.height + 1) / card_height))
      local first = math.max(1, math.min(cache.selected - math.floor(visible / 2), #cache.threads - visible + 1))
      for offset = 0, math.min(visible, #cache.threads - first + 1) - 1 do
        local index = first + offset
        draw_card(content, offset * card_height + 1, cache.threads[index], index == cache.selected)
      end
    end

    if cache.feedback or cache.error and #cache.threads > 0 then
      local problem = cache.feedback or "Refresh failed: " .. cache.error
      footer:print(1, 1, style.bad(fit(problem, footer.width)))
    else
      footer:hints {
        { key = "↑↓", label = "select" },
        { key = "enter", label = "open" },
        { key = "r", label = "refresh" },
        { key = "q", label = "close" },
      }
    end
  end,
}
