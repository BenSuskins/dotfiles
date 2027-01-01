-- A list of ideas for the repository in options.cwd. Tick some and send them to
-- Claude or Codex. rex-ideas saves the list and follows the agents.

local look = require("rex_look")
local kit = require("rex_kit")
local style, fit = look.style, look.fit

local agents = {
  claude = { name = "Claude", key = "c" },
  codex = { name = "Codex", key = "x" },
}
local live = { starting = true, working = true, waiting = true }

-- The mark of an idea that an agent has, and the line below it.
local states = {
  starting = { icon = "◐", style = style.accent, text = "Starting %s…" },
  working = { icon = "◐", style = style.accent, text = "%s is working" },
  waiting = { icon = "●", style = style.warning, text = "%s needs you", alert = true },
  done = { icon = "✓", style = style.positive, text = "Done by %s", quiet = true },
  failed = { icon = "×", style = style.negative, text = "%s failed. Tick it to try again", alert = true },
  stopped = { icon = "−", style = style.muted, text = "%s stopped. Tick it to try again" },
}
local pies = { [0] = "○", "◔", "◑", "◕", "●" }
local open = {}

local function agent_name(idea)
  return agents[idea.agent] and agents[idea.agent].name or "The agent"
end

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
  cache.agents, cache.notice, cache.error = loaded.agents, loaded.notice, nil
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

-- Codex runs in a tab. The program behind it starts or continues its session.
local function open_codex(self, idea, behind)
  local opened, err = kit.open_tab(self, {
    flavor = "com.superlogical.terminal.shell",
    options = {
      command = kit.argv(rex.settings.command, { "--json=run", "--folder=" .. self.options.cwd, "--id=" .. idea.id }),
      cwd = idea.folder,
      interactive = true,
    },
  }, idea.text, "idea " .. idea.id, behind)
  if not opened then
    kit.fail(self, "Could not open Codex", err)
  end
end

local function send(self, agent)
  local cache = self.cache
  local sent, total = {}, 0
  for _, idea in ipairs(cache.ideas) do
    if idea.ticked then
      sent[idea.id], total = true, total + 1
    end
  end
  if total == 0 then
    return kit.say(self, "Tick an idea first, with space", style.muted)
  elseif cache.sending then
    return kit.say(self, "Still sending the last ideas", style.muted)
  end
  cache.sending = true
  -- The ticks must be saved first. The list after them starts the send, which
  -- takes long and must not hold up other changes.
  queue(self, { "--json=list" }, function()
    for _, idea in ipairs(cache.ideas) do
      if sent[idea.id] and idea.ticked then
        idea.ticked, idea.agent, idea.state = false, agent, "starting"
      end
    end
    request(self, { "--json=send", "--agent=" .. agent }, function(_, err)
      cache.sending = false
      if err then
        kit.fail(self, "Could not send every idea", err)
      end
      queue(self, { "--json=list" }, function(loaded)
        if agent ~= "codex" then
          return
        end
        self:after(0, function()
          for _, idea in ipairs(loaded.ideas) do
            if sent[idea.id] and idea.state == "starting" then
              open_codex(self, idea, total > 1)
            end
          end
          self:redraw()
        end)
      end)
    end, { timeout = 240, keep = true })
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
    return kit.say(self, agent_name(idea) .. " is still on it. Press enter to look", style.muted)
  end
  idea.ticked = not idea.ticked
  if idea.ticked then
    idea.state, idea.agent = "", ""
  end
  queue(self, { "--json=tick", "--id=" .. idea.id, "--ticked=" .. tostring(idea.ticked) })
end

local function edit(self, idea)
  if live[idea.state] then
    kit.say(self, agent_name(idea) .. " already has this idea. Press enter to talk to it", style.muted)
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

local function open_idea(self, idea)
  if idea.agent == "" then
    edit(self, idea)
  elseif idea.state == "starting" then
    kit.say(self, agent_name(idea) .. " is still starting", style.muted)
  elseif idea.agent == "codex" then
    open_codex(self, idea)
  else
    kit.open_thread(self, rex.settings.claude, idea.session, idea.text, idea.folder)
  end
end

local function step(by)
  return function(self)
    local _, index = selected(self)
    select(self, index + by)
  end
end

local function offers(self, name)
  for _, agent in ipairs(self.cache.agents) do
    if agent == name then
      return true
    end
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
  q = function(self) self:close() end,
}
keys.k, keys.j = keys.up, keys.down
for name, agent in pairs(agents) do
  keys[agent.key] = function(self)
    if offers(self, name) then
      send(self, name)
    end
  end
end

-- These get the selected idea.
local idea_keys = {
  space = toggle,
  e = edit,
  d = delete,
  enter = open_idea,
  K = move(-1),
  J = move(1),
}
-- Their names in some versions of Rex.
idea_keys[" "] = idea_keys.space
idea_keys["shift+k"], idea_keys["shift+j"] = idea_keys.K, idea_keys.J
idea_keys["shift+up"], idea_keys["shift+down"] = idea_keys.K, idea_keys.J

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
    elseif row.state then
      local text = fit(row.state.text:format(agent_name(idea)), frame.width - 6)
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
    idea.agent ~= "" and { "enter", "open" } or { "e", "edit" },
    { "space", "tick" },
    { "d", "delete" },
    { "K", "move up" },
    { "J", "move down" },
    { "q", "close" },
  }
end

local function draw_footer(self, frame, hints, buttons, most)
  local cache = self.cache
  look.rule(frame, 1)
  local number = ticked(self)
  local line, line_style = "", style.muted
  if cache.feedback then
    line, line_style = cache.feedback.text, cache.feedback.style
  elseif cache.error or cache.notice and cache.notice ~= "" then
    line, line_style = cache.error or cache.notice, style.warning
  elseif number > 0 then
    line = "Send " .. number .. (number == 1 and " ticked idea to" or " ticked ideas to")
  elseif #cache.agents > 0 then
    line = "Tick ideas to send them to"
  end
  frame:print(3, 2, line_style(fit(line, frame.width - 4)))
  cache.buttons = {}
  local y = 3
  if buttons then
    local x = 3
    for index, name in ipairs(cache.agents) do
      local agent = agents[name]
      local after = look.button(frame, x, y, agent.name, agent.key, index == 1, number == 0)
      cache.buttons[index] = { from = x, to = after - 1, agent = name }
      x = after + 2
    end
    y = 7
  end
  if cache.editing then
    hints = { { "enter", cache.editing.id and "save" or "add" }, { "esc", cache.editing.id and "cancel" or "done" } }
  end
  look.hints(frame, y, hints, most)
end

local function draw(self, frame)
  local cache = self.cache
  if frame.width < 20 or frame.height < 8 then
    return
  end
  local hints = usual_hints(self)
  local tall = frame.height >= 24
  local buttons = #cache.agents > 0 and tall
  if not buttons and ticked(self) > 0 then
    for index, name in ipairs(cache.agents) do
      table.insert(hints, index, { agents[name].key, agents[name].name })
    end
  end
  local most = tall and 3 or 1
  local header, body = frame:cut_top(3)
  local content, footer = body:cut_bottom((buttons and 6 or 2) + look.hint_height(hints, frame.width, most))
  draw_header(self, header)
  draw_footer(self, footer, hints, buttons, most)
  cache.list_top, cache.footer_top = 3, frame.height - footer.height
  if not cache.ready then
    content:print(3, 1, (cache.error and style.negative or style.muted)(
      fit(cache.error and "× " .. cache.error .. "  (r to retry)" or "Loading ideas…", frame.width - 4)))
  else
    draw_list(self, content)
  end
end

local function mouse(self, event)
  local cache = self.cache
  if event.kind == "wheel" and not cache.editing then
    step(event.dy > 0 and 1 or -1)(self)
  elseif event.kind ~= "press" or not cache.ready then
    return
  elseif event.y > cache.footer_top then
    local y = event.y - cache.footer_top
    for _, button in ipairs(cache.buttons) do
      if y >= 3 and y <= 5 and event.x >= button.from and event.x <= button.to then
        send(self, button.agent)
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
  description = "Ideas for a repository, to send to Claude or Codex. Takes options.cwd.",

  create = function(self)
    local cache = self.cache
    cache.ideas, cache.agents, cache.queue = {}, {}, {}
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
    if cache.editing then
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

-- Agents change often, and the list of another pane or Mac app rarely.
local ticks = 0
rex.every(3, function()
  ticks = ticks + 1
  for _, self in pairs(open) do
    if ticks % 5 == 0 or count(self.cache.ideas, function(idea) return live[idea.state] end) > 0 then
      refresh(self)
    end
  end
end)
