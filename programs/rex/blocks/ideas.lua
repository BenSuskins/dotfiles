-- A list of ideas for the repository in options.cwd. Give them to Claude or to the
-- coordinator. rex-ideas saves the list and finds the threads of each idea.

local look = require("rex_look")
local kit = require("rex_kit")
local list = require("rex_list")
local agents = require("rex_agents")
local style = look.style

local live = { starting = true, working = true, waiting = true }

-- The group of each state, and what the card says. An idea that was not sent
-- has no state.
local states = {
  [""] = { group = 1 },
  planning = { group = 2, icon = "◆", text = "With the coordinator" },
  starting = { group = 2, text = "Starting Claude…" },
  working = { group = 2, text = "Claude is working" },
  waiting = { group = 3, text = "Claude needs you", button = "Answer", tone = "warning" },
  failed = { group = 4, text = "Claude failed", button = "Look", tone = "negative" },
  stopped = { group = 1, icon = "−", text = "Claude stopped" },
  done = { group = 5, text = "Done by Claude" },
}

-- Data -----------------------------------------------------------------------

local function request(self, arguments, done, options)
  kit.fetch(self, kit.argv(arguments, { "--folder=" .. self.options.cwd }), done, options)
end

-- rex-ideas prints { name, ideas, notice }.
local function shape(self, loaded)
  self.cache.name = loaded.name
  return { items = loaded.ideas, notice = loaded.notice }
end

-- Commands run one after another, because each depends on the last. The block
-- already shows a change, so only the answer to the last one counts. done gets
-- (loaded, error, last).
local function next_command(self)
  local jobs = self.cache.queue
  local job = jobs[1]
  if not job or self.cache.busy then
    return
  end
  self.cache.busy = true
  request(self, job.arguments, function(loaded, err)
    self.cache.busy = false
    table.remove(jobs, 1)
    job.done(loaded, err, #jobs == 0)
    next_command(self)
  end, { keep = true })
end

local function queue(self, arguments, done)
  self.cache.queue = self.cache.queue or {}
  table.insert(self.cache.queue, { arguments = arguments, done = done })
  next_command(self)
end

local function load(self, done)
  queue(self, { "--json=list" }, function(loaded, err, last)
    done(loaded and last and shape(self, loaded) or nil, err)
  end)
end

-- Saves a change. after(loaded) is optional.
local function change(self, arguments, after)
  queue(self, arguments, function(loaded, err, last)
    if not loaded then
      kit.fail(self, "Could not save", err)
      return load(self, function(list_now)
        if list_now then
          list.show(self, list_now)
        end
      end)
    end
    if after then
      after(loaded)
    end
    if last then
      list.show(self, shape(self, loaded))
    end
  end)
end

-- Shows a change before it is saved.
local function redraw(self)
  list.show(self, self.cache.loaded)
end

-- Actions --------------------------------------------------------------------

local function give(self, who, ideas)
  local ids, chosen = {}, {}
  for index, idea in ipairs(ideas) do
    if live[idea.state] then
      return kit.say(self, "Claude already has this idea. Press enter to talk to it", style.muted)
    end
    ids[index], chosen[idea.id] = idea.id, true
  end
  local argument = "--id=" .. table.concat(ids, ",")
  local function mark(state)
    for _, idea in ipairs(self.cache.loaded.items) do
      if chosen[idea.id] then
        idea.ticked, idea.state = false, state
      end
    end
    redraw(self)
  end
  local function refresh()
    change(self, { "--json=list" })
  end
  -- The changes before this must be saved first, so it waits for a list.
  queue(self, { "--json=list" }, function(loaded, err)
    if not loaded then
      return kit.fail(self, "Could not read the ideas", err)
    end
    agents.give(self, who, {
      arguments = { argument },
      folder = { name = loaded.name, path = self.options.cwd },
      starting = function() mark("starting") end,
      started = refresh,
      told = function()
        mark("planning")
        change(self, { "--json=planned", argument })
      end,
    })
  end)
end

local claude, coordinator = agents.actions(
  function(self, who, idea) give(self, who, { idea }) end,
  give,
  function(_, idea)
    if live[idea.state] then
      return false
    end
  end
)

local function tick(self, idea)
  if live[idea.state] then
    return kit.say(self, "Claude is still on it. Press enter to look", style.muted)
  end
  idea.ticked = not idea.ticked
  if idea.ticked then
    idea.state = ""
  end
  redraw(self)
  change(self, { "--json=tick", "--id=" .. idea.id, "--ticked=" .. tostring(idea.ticked) })
end

local function edit(self, idea)
  if live[idea.state] then
    return kit.say(self, "Claude already has this idea. Press enter to talk to it", style.muted)
  end
  list.ask(self, {
    title = "Edit " .. idea.id,
    text = idea.text,
    hint = "save",
    save = function(text)
      idea.text = text
      redraw(self)
      change(self, { "--json=edit", "--id=" .. idea.id, "--text=" .. text })
    end,
  })
end

local function position_of(self, idea)
  for index, other in ipairs(self.cache.loaded.items) do
    if other.id == idea.id then
      return index
    end
  end
end

local function move(by)
  return function(self, idea)
    local ideas, index = self.cache.loaded.items, position_of(self, idea)
    if index and ideas[index + by] then
      ideas[index], ideas[index + by] = ideas[index + by], idea
      redraw(self)
      change(self, { "--json=move", "--id=" .. idea.id, "--step=" .. by })
    end
  end
end

local function delete(self, idea)
  table.remove(self.cache.loaded.items, position_of(self, idea))
  redraw(self)
  change(self, { "--json=delete", "--id=" .. idea.id })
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
      options[index] = { label = thread.name .. " · " .. thread.state, value = thread }
    end
    list.pick(self, "Threads for “" .. idea.text .. "”", options, "open", function(thread)
      self:after(0, function() open_thread(self, thread) end)
    end)
  elseif idea.state == "planning" then
    if not kit.focus(self, kit.coordinator_label(self.options.cwd)) then
      kit.say(self, "The coordinator was closed. Press T to ask again", style.muted)
    end
  else
    kit.say(self, "It has no thread to open", style.muted)
  end
end

list.block {
  name = "com.bensuskins.ideas.list",
  title = "Ideas",
  description = "Ideas for a repository, to give to Claude or the coordinator. Takes options.cwd.",
  heading = "Ideas",
  noun = "idea",
  empty = "No ideas yet. Press i to write one down.",
  ordered = true,
  groups = {
    { label = "Open", tone = "neutral", icon = "□" },
    { label = "With Claude", tone = "info" },
    { label = "Needs you", tone = "warning", count = "need you", one = "needs you" },
    { label = "Failed", tone = "negative" },
    { label = "Done", tone = "positive", quiet = true, fold = true },
  },
  group = function(idea) return states[idea.state].group end,
  id = function(idea) return idea.id end,

  -- Threads change often, and the list itself rarely from elsewhere.
  every = 3,
  idle = function(self)
    for _, idea in ipairs(self.cache.loaded and self.cache.loaded.items or {}) do
      if live[idea.state] then
        return false
      end
    end
    return true
  end,

  problem = function(self)
    return not self.options.cwd and "Open this block with options.cwd" or nil
  end,
  place = function(self)
    return self.cache.name or self.options.cwd and self.options.cwd:match("([^/]+)/*$")
  end,
  progress = function(ideas)
    local done = 0
    for _, idea in ipairs(ideas) do
      done = done + (idea.state == "done" and 1 or 0)
    end
    return done, #ideas, " " .. done .. " of " .. #ideas .. " done  "
  end,

  list = load,
  row = function(idea)
    local state = states[idea.state]
    return {
      title = idea.text,
      subtitle = state.text and idea.id .. " · " .. state.text or idea.id,
      icon = state.icon,
      result = idea.added + idea.removed > 0 and { added = idea.added, removed = idea.removed } or nil,
    }
  end,

  ticked = function(idea) return idea.ticked end,
  tick = tick,
  add = function(self, text)
    change(self, { "--json=add", "--text=" .. text }, function(loaded)
      self.state.selected = loaded.ideas[#loaded.ideas].id
    end)
  end,

  actions = {
    claude,
    coordinator,
    {
      key = "enter",
      hint = "open",
      help = "open its thread, or edit it",
      button = function(idea)
        local state = states[idea.state]
        return state.button or idea.state == "" and "Edit" or "Open", state.tone
      end,
      run = open_idea,
    },
    { key = "e", help = "edit it", run = edit },
    { key = "d", hint = "delete", help = "delete it", run = delete },
    { key = "u", help = "bring back the last deleted idea", always = true, run = function(self) change(self, { "--json=restore" }) end },
    { key = "K", also = "shift+k", help = "move it up", run = move(-1) },
    { key = "J", also = "shift+j", help = "move it down", run = move(1) },
    { key = "shift+up", run = move(-1) },
    { key = "shift+down", run = move(1) },
  },
}
