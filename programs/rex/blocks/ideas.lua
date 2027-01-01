-- A list of ideas for the repository in options.cwd. Send them to its coordinator,
-- which grills you about the scope and then starts its threads, or straight to
-- Claude. rex-ideas saves the list and finds the threads of each idea.

local look = require("rex_look")
local kit = require("rex_kit")
local list = require("rex_list")
local board = require("rex_board")
local style, fit = look.style, look.fit

local buttons = {
  { label = "Coordinator", key = "g", hint = "grill me" },
  { label = "Claude", key = "c", hint = "build now" },
}
local live = { starting = true, working = true, waiting = true }

-- The mark of an idea that was sent, and the line below it.
local states = {
  planning = { icon = "◆", style = style.accent, text = "With the coordinator" },
  starting = { icon = "◐", style = style.accent, text = "Starting Claude…" },
  working = { icon = "◐", style = style.accent, text = "Claude is working" },
  waiting = { icon = "●", style = style.warning, text = "Claude needs you", alert = true },
  done = { icon = "✓", style = style.positive, text = "Done by Claude", quiet = true },
  failed = { icon = "×", style = style.negative, text = "Claude failed. Tick it to try again", alert = true },
  stopped = { icon = "−", style = style.muted, text = "Claude stopped. Tick it to try again" },
}
local pies = { [0] = "○", "◔", "◑", "◕", "●" }
local open = {}

local function selected(self)
  for index, idea in ipairs(self.cache.ideas) do
    if idea.id == self.state.selected then
      return idea, index
    end
  end
  return self.cache.ideas[1], 1
end

local function select(self, index)
  local ideas = self.cache.ideas
  local idea = ideas[math.max(1, math.min(#ideas, index))]
  self.state.selected = idea and idea.id
end

local function count(ideas, test)
  local total = 0
  for _, idea in ipairs(ideas) do
    total = total + (test(idea) and 1 or 0)
  end
  return total
end

local function ticked(self)
  return count(self.cache.ideas, function(idea) return idea.ticked end)
end

-- Data -----------------------------------------------------------------------

local function request(self, arguments, done, options)
  kit.fetch(self, kit.argv(arguments, { "--folder=" .. self.options.cwd }), done, options)
end

local function show(self, loaded)
  local _, index = selected(self)
  local cache = self.cache
  cache.ideas, cache.name = loaded.ideas, loaded.name
  cache.notice, cache.error = loaded.notice, nil
  cache.ready = true
  for _, idea in ipairs(cache.ideas) do
    if idea.id == self.state.selected then
      return
    end
  end
  select(self, index)
end

-- Commands run one after another, because each depends on the last. The block
-- already shows a change, so only the answer to the last one counts.
local function next_command(self)
  local cache = self.cache
  local job = cache.queue[1]
  if not job or cache.busy then
    return
  end
  cache.busy = true
  request(self, job.arguments, function(loaded, err)
    cache.busy = false
    table.remove(cache.queue, 1)
    if loaded and #cache.queue == 0 then
      show(self, loaded)
    elseif err and cache.ready then
      kit.fail(self, "Could not save", err)
      cache.queue[#cache.queue + 1] = { arguments = { "--json=list" } }
    elseif err then
      cache.error = err
    end
    if loaded and job.done then
      job.done(loaded)
    end
    next_command(self)
  end, { keep = true })
end

local function queue(self, arguments, done)
  local jobs = self.cache.queue
  jobs[#jobs + 1] = { arguments = arguments, done = done }
  next_command(self)
end

local function refresh(self)
  if #self.cache.queue == 0 then
    queue(self, { "--json=list" })
  end
end

-- The ticked ideas, or else the selected one.
local function chosen_ids(self)
  local ids = {}
  for _, idea in ipairs(self.cache.ideas) do
    if idea.ticked then
      ids[#ids + 1] = idea.id
    end
  end
  return ids
end

-- Shows a new state until the next list arrives.
local function mark(self, ids, state)
  for _, idea in ipairs(self.cache.ideas) do
    for _, id in ipairs(ids) do
      if idea.id == id then
        idea.ticked, idea.state = false, state
      end
    end
  end
end

-- Starts a background session for each ticked idea, without questions.
local function build(self)
  local ids = chosen_ids(self)
  if #ids == 0 then
    return kit.say(self, "Tick the ideas to build first, with space", style.muted)
  end
  mark(self, ids, "starting")
  -- The ticks must be saved first, so this waits for a list. The send itself
  -- takes long and must not hold up other changes.
  queue(self, { "--json=list" }, function()
    mark(self, ids, "starting")
    request(self, { "--json=send", "--id=" .. table.concat(ids, ",") }, function(_, err)
      if err then
        kit.fail(self, "Could not send every idea", err)
      end
      refresh(self)
    end, { timeout = 200, keep = true })
  end)
end

-- The same handoff as for a Linear ticket in the Today block. only leaves out
-- the ticked ideas and takes the selected one.
local function grill(self, only)
  local ids, idea = only and {} or chosen_ids(self), selected(self)
  if #ids == 0 then
    if not idea then
      return kit.say(self, "Add an idea first", style.muted)
    elseif live[idea.state] then
      return kit.say(self, "Claude is already building it. Press enter to talk to it", style.muted)
    end
    ids = { idea.id }
  end
  local argument = "--id=" .. table.concat(ids, ",")
  request(self, { "--json=handoff", argument }, function(work, err)
    if not work then
      return kit.fail(self, "Could not reach the coordinator", err)
    end
    self:after(0, function()
      local settings = { claude = rex.settings.claude, instructions = rex.settings.coordinator }
      if kit.tell_coordinator(self, settings, self.options.cwd, work.brief) then
        mark(self, ids, "planning")
        queue(self, { "--json=planned", argument })
      end
      self:redraw()
    end)
  end)
end

-- Keys -----------------------------------------------------------------------

local function trim(text)
  return (text:gsub("^%s+", ""):gsub("%s+$", ""))
end

local function write(self, idea)
  self.cache.editing = { id = idea and idea.id, field = rex.tui.field { text = idea and idea.text or "" } }
end

local function save(self)
  local editing = self.cache.editing
  local text = trim(editing.field.text)
  self.cache.editing = nil
  if text == "" then
    return
  elseif editing.id then
    for _, idea in ipairs(self.cache.ideas) do
      if idea.id == editing.id then
        idea.text = text
      end
    end
    queue(self, { "--json=edit", "--id=" .. editing.id, "--text=" .. text })
  else
    queue(self, { "--json=add", "--text=" .. text }, function(loaded)
      self.state.selected = loaded.ideas[#loaded.ideas].id
    end)
    write(self) -- Ideas come in groups. Esc ends this.
  end
end

local function toggle(self, idea)
  if live[idea.state] then
    return kit.say(self, "Claude is still on it. Press enter to look", style.muted)
  end
  idea.ticked = not idea.ticked
  if idea.ticked then
    idea.state = ""
  end
  queue(self, { "--json=tick", "--id=" .. idea.id, "--ticked=" .. tostring(idea.ticked) })
end

local function edit(self, idea)
  if live[idea.state] then
    kit.say(self, "Claude already has this idea. Press enter to talk to it", style.muted)
  else
    write(self, idea)
  end
end

local function move(by)
  return function(self, idea)
    local ideas, _, index = self.cache.ideas, selected(self)
    if ideas[index + by] then
      self.state.selected = idea.id
      ideas[index], ideas[index + by] = ideas[index + by], idea
      queue(self, { "--json=move", "--id=" .. idea.id, "--step=" .. by })
    end
  end
end

local function delete(self, idea)
  local _, index = selected(self)
  table.remove(self.cache.ideas, index)
  select(self, index)
  queue(self, { "--json=delete", "--id=" .. idea.id })
  kit.say(self, "Deleted. Press u to bring it back", style.muted)
end

local function open_thread(self, thread)
  kit.open_thread(self, rex.settings.claude, thread.id, thread.name, thread.cwd)
end

local function open_idea(self, idea)
  if idea.state == "" then
    edit(self, idea)
  elseif #idea.threads == 1 then
    open_thread(self, idea.threads[1])
  elseif #idea.threads > 1 then
    local options = {}
    for index, thread in ipairs(idea.threads) do
      options[index] = { label = states[thread.state].icon .. " " .. thread.name, value = thread }
    end
    list.pick(self, "Threads for “" .. idea.text .. "”", options, "open", nil, function(thread)
      self:after(0, function() open_thread(self, thread) end)
    end)
  elseif idea.state == "planning" then
    if not kit.focus(self, kit.coordinator_label(self.options.cwd)) then
      kit.say(self, "The coordinator was closed. Press g to ask again", style.muted)
    end
  else
    kit.say(self, "It has no thread to open", style.muted)
  end
end

local function read_scope(self, idea)
  if idea.scope == "" then
    kit.say(self, "No scope yet. Press g to agree on one", style.muted)
  else
    self.cache.reading = { idea = idea, top = 0 }
  end
end

local function step(by)
  return function(self)
    local _, index = selected(self)
    select(self, index + by)
  end
end

-- These work without an idea.
local keys = {
  up = step(-1),
  down = step(1),
  home = function(self) select(self, 1) end,
  ["end"] = function(self) select(self, #self.cache.ideas) end,
  a = function(self) write(self) end,
  u = function(self) queue(self, { "--json=restore" }) end,
  r = refresh,
  g = grill,
  c = build,
  q = function(self) self:close() end,
}
keys.k, keys.j = keys.up, keys.down

-- These get the selected idea.
local idea_keys = {
  space = toggle,
  e = edit,
  d = delete,
  enter = open_idea,
  s = read_scope,
  K = move(-1),
  J = move(1),
}
-- Their names in some versions of Rex.
idea_keys[" "] = idea_keys.space
idea_keys["shift+k"], idea_keys["shift+j"] = idea_keys.K, idea_keys.J
idea_keys["shift+up"], idea_keys["shift+down"] = idea_keys.K, idea_keys.J

local function read_key(self, key)
  local reading = self.cache.reading
  if key == "down" or key == "j" then
    reading.top = reading.top + 1
  elseif key == "up" or key == "k" then
    reading.top = reading.top - 1
  elseif key == "space" or key == " " or key == "pagedown" then
    reading.top = reading.top + 10
  elseif key == "g" then
    self.cache.reading = nil
    grill(self, true)
  else
    self.cache.reading = nil
  end
end

local function press(self, key)
  local idea = selected(self)
  if keys[key] then
    keys[key](self)
  elseif idea and idea_keys[key] then
    idea_keys[key](self, idea)
  end
end

-- Drawing --------------------------------------------------------------------

-- The rows of the list. Each knows its idea, and the first one its mark.
local function layout(self, width, height)
  local cache, rows = self.cache, {}
  local starts = {}
  for index, idea in ipairs(cache.ideas) do
    starts[index] = #rows + 1
    local state = states[idea.state]
    if cache.editing and cache.editing.id == idea.id then
      rows[#rows + 1] = { idea = idea, mark = true, field = true }
    else
      for position, line in ipairs(rex.text.wrap(fit(idea.text, 1000), math.max(8, width - 8))) do
        rows[#rows + 1] = { idea = idea, mark = position == 1, text = line, quiet = state and state.quiet }
      end
    end
    if state then
      rows[#rows + 1] = { idea = idea, state = state }
    elseif idea.scope ~= "" then
      rows[#rows + 1] = { idea = idea, scoped = true }
    end
  end
  local adding = cache.editing and not cache.editing.id
  starts[#starts + 1] = #rows + 1
  rows[#rows + 1] = { add = true, field = adding }

  -- Space between the ideas, if there is room for it.
  if #rows + #starts - 1 <= height then
    for index = #starts, 2, -1 do
      table.insert(rows, starts[index], {})
    end
  end
  return rows
end

local function draw_field(self, frame, y)
  local _, field = frame:row(y):cut_left(4)
  field = field:cut_right(2)
  field:field(self.cache.editing.field)
end

local function draw_changes(frame, x, y, idea)
  if idea.added + idea.removed > 0 then
    frame:print(x + 2, y, style.positive("+" .. idea.added), " ", style.negative("−" .. idea.removed))
  end
end

local function draw_list(self, frame)
  local cache = self.cache
  local chosen = selected(self)
  local rows = layout(self, frame.width, frame.height)
  local first, last = 1, 1
  for y, row in ipairs(rows) do
    if cache.editing and row.field or not cache.editing and chosen and row.idea == chosen then
      first, last = first == 1 and y or first, y
    end
  end
  -- Scroll only as far as the selected idea needs.
  local top = math.max(0, math.min(cache.top or 0, first - 1, #rows - frame.height))
  top = math.max(top, last - frame.height)
  cache.top, cache.hits = top, {}

  local from, to
  for y = 1, math.min(frame.height, #rows - top) do
    local row = rows[y + top]
    local idea = row.idea
    cache.hits[y] = row
    if row.add then
      frame:print(3, y, row.field and style.accent("+") or style.muted("+"))
      if not row.field then
        frame:print(5, y, style.muted("Add an idea"))
      end
    elseif row.scoped then
      frame:print(5, y, style.muted("Scope agreed"))
    elseif row.state then
      local text = fit(row.state.text, frame.width - 6)
      local x = frame:print(5, y, (row.state.alert and row.state.style or style.muted)(text))
      draw_changes(frame, x, y, idea)
    elseif idea then
      if row.mark then
        local state = states[idea.state]
        frame:print(3, y, state and state.style(state.icon) or idea.ticked and style.accent("▣") or style.muted("□"))
      end
      if row.text then
        frame:print(5, y, row.quiet and style.muted(row.text) or idea == chosen and not cache.editing and style.heading(row.text) or row.text)
      end
    end
    if idea and idea == chosen and not cache.editing then
      from, to = from or y, y
    end
  end
  if from then
    look.select(frame, from, to)
  end
  for y, row in ipairs(cache.hits) do
    if row.field then
      draw_field(self, frame, y)
    end
  end
end

local function draw_scope(self, frame)
  local reading = self.cache.reading
  local lines = rex.text.wrap(reading.idea.text, frame.width - 4)
  local title = #lines
  lines[#lines + 1] = ""
  for line in (reading.idea.scope .. "\n"):gmatch("(.-)\r?\n") do
    line = line:gsub("\t", "  "):gsub("%c", "")
    for _, part in ipairs(line == "" and { "" } or rex.text.wrap(line, frame.width - 4)) do
      lines[#lines + 1] = part
    end
  end
  reading.top = math.max(0, math.min(reading.top, #lines - frame.height))
  for y = 1, math.min(frame.height, #lines - reading.top) do
    local index = y + reading.top
    local line = lines[index]
    frame:print(3, y, (index <= title or line:match("^#")) and style.heading(line) or line)
  end
end

local function draw_header(self, frame)
  local cache = self.cache
  local ideas = cache.ideas
  local done = count(ideas, function(idea) return idea.state == "done" end)
  local quarter = 0
  if done > 0 then
    quarter = done == #ideas and 4 or math.max(1, math.min(3, math.floor(4 * done / #ideas + 0.5)))
  end
  local x = frame:print(3, 1, style.accent(pies[quarter]), " ", style.heading("Ideas"))
  local name = cache.name or self.options.cwd and self.options.cwd:match("([^/]+)/*$") or ""
  local number = ticked(self)
  local right = number > 0 and number .. " ticked" or done > 0 and done .. " of " .. #ideas .. " done" or ""
  frame:print(x + 2, 1, style.muted(fit(name, frame.width - x - 5 - #right)))
  frame:print_right(1, style.muted(right), "  ")
  look.rule(frame, 2)
end

local function usual_hints(self)
  local idea = selected(self)
  if not idea then
    return { { "a", "add" }, { "u", "undo delete" }, { "q", "close" } }
  end
  return {
    { "a", "add" },
    idea.state ~= "" and { "enter", "open" } or { "e", "edit" },
    { "space", "tick" },
    { "d", "delete" },
    { "K", "move up" },
    { "J", "move down" },
    idea.scope ~= "" and { "s", "scope" } or { "q", "close" },
  }
end

local function draw_footer(self, frame, hints, tall)
  local cache = self.cache
  look.rule(frame, 1)
  local number = cache.reading and 0 or ticked(self)
  local line, line_style = "", style.muted
  if cache.feedback then
    line, line_style = cache.feedback.text, cache.feedback.style
  elseif cache.error or cache.notice and cache.notice ~= "" then
    line, line_style = cache.error or cache.notice, style.warning
  elseif number > 0 then
    line = "Send " .. number .. (number == 1 and " ticked idea to" or " ticked ideas to")
  elseif #cache.ideas > 0 then
    line = "Send this idea to"
  end
  frame:print(3, 2, line_style(fit(line, frame.width - 4)))
  cache.buttons = {}
  local y = 3
  if tall then
    local x = 3
    for index, button in ipairs(buttons) do
      -- Claude starts at once, so it only takes ticked ideas.
      local off = #cache.ideas == 0 or button.key == "c" and number == 0
      local after = look.button(frame, x, y, button.label, button.key, index == 1, off)
      cache.buttons[index] = { from = x, to = after - 1, key = button.key }
      x = after + 2
    end
    y = 7
  end
  if cache.picker then
    hints = cache.picker.hints
  elseif cache.reading then
    hints = { { "↑ ↓", "scroll" }, { "g", "grill me" }, { "esc", "back" } }
  elseif cache.editing then
    hints = { { "enter", cache.editing.id and "save" or "add" }, { "esc", cache.editing.id and "cancel" or "done" } }
  end
  look.hints(frame, y, hints, tall and 3 or 1)
end

local function draw(self, frame)
  local cache = self.cache
  if frame.width < 20 or frame.height < 8 then
    return
  end
  local hints = usual_hints(self)
  local tall = frame.height >= 24
  if not tall then
    for index, button in ipairs(buttons) do
      table.insert(hints, index, { button.key, button.hint })
    end
  end
  local header, body = frame:cut_top(3)
  local content, footer = body:cut_bottom((tall and 6 or 2) + look.hint_height(hints, frame.width, tall and 3 or 1))
  draw_header(self, header)
  draw_footer(self, footer, hints, tall)
  cache.list_top, cache.footer_top = 3, frame.height - footer.height
  if not cache.ready then
    content:print(3, 1, (cache.error and style.negative or style.muted)(
      fit(cache.error and "× " .. cache.error .. "  (r to retry)" or "Loading ideas…", frame.width - 4)))
  elseif cache.picker then
    board.draw_picker(cache.picker, content)
  elseif cache.reading then
    draw_scope(self, content)
  else
    draw_list(self, content)
  end
end

local function mouse(self, event)
  local cache = self.cache
  if cache.picker or cache.reading then
    return
  end
  if event.kind == "wheel" and not cache.editing then
    step(event.dy > 0 and 1 or -1)(self)
  elseif event.kind ~= "press" or not cache.ready then
    return
  elseif event.y > cache.footer_top then
    local y = event.y - cache.footer_top
    for _, button in ipairs(cache.buttons) do
      if y >= 3 and y <= 5 and event.x >= button.from and event.x <= button.to then
        keys[button.key](self)
      end
    end
  else
    local row = cache.hits and cache.hits[event.y - cache.list_top]
    if row and row.add and not row.field then
      write(self)
    elseif row and row.idea and not row.field then
      cache.editing = nil
      self.state.selected = row.idea.id
      if row.mark and event.x <= 4 then
        toggle(self, row.idea)
      end
    end
  end
end

rex.block_type {
  name = "com.bensuskins.ideas.list",
  title = "Ideas",
  description = "Ideas for a repository, to send to the coordinator or to Claude. Takes options.cwd.",

  create = function(self)
    local cache = self.cache
    cache.ideas, cache.queue = {}, {}
    if not self.options.cwd then
      cache.error = "open this block with options.cwd"
      return
    end
    open[self.id] = self
    refresh(self)
  end,

  close = function(self)
    self.cache.closed = true
    open[self.id] = nil
  end,

  key = function(self, event)
    local cache = self.cache
    if cache.picker then
      board.picker_key(self, event.key)
    elseif cache.reading then
      read_key(self, event.key)
    elseif cache.editing then
      if event.key == "esc" then
        cache.editing = nil
      elseif event.key == "enter" then
        save(self)
      else
        cache.editing.field:key(event)
      end
    elseif cache.ready or event.key == "q" or event.key == "r" and open[self.id] then
      cache.feedback = nil
      press(self, event.key)
    end
    if not cache.closed then
      self:redraw()
    end
  end,

  on = {
    mouse = function(self, event)
      mouse(self, event)
      self:redraw()
    end,
    paste = function(self, event)
      if self.cache.editing then
        self.cache.editing.field:insert((event.text:gsub("%s*[\r\n]+%s*", " ")))
        self:redraw()
      end
    end,
  },

  draw = draw,
}

-- Threads change often, and the list itself rarely from elsewhere.
local ticks = 0
rex.every(3, function()
  ticks = ticks + 1
  for _, self in pairs(open) do
    if ticks % 5 == 0 or count(self.cache.ideas, function(idea) return live[idea.state] end) > 0 then
      refresh(self)
    end
  end
end)
