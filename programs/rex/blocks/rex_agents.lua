-- The two ways to give a row to Claude, with the same keys in every block:
-- "t" starts a session of its own, and "T" gives it to the coordinator of the
-- repository. The plugin's settings need claude and coordinator.
--
-- The data program of the block answers these requests, next to the arguments
-- that name the work. See internal/handoff for what they return.
--
--   --json=folders            the repositories to choose from, the likely first
--   --json=start --folder=    starts a background session
--   --json=brief --folder=    the message for the coordinator

local look = require("rex_look")
local kit = require("rex_kit")
local list = require("rex_list")

local agents = {}

-- In the order that every block shows them. also is the key's name in some
-- versions of Rex.
agents.choices = {
  { who = "claude", key = "t", label = "Claude", button = "Claude", help = "give it to Claude, in a session of its own" },
  { who = "coordinator", key = "T", also = "shift+t", label = "coordinator", button = "Coordinator", help = "give it to the coordinator of its repository" },
}

local function start(self, work, folder)
  kit.say(self, "Starting Claude in " .. folder.name .. "…", look.style.muted)
  if work.starting then
    work.starting()
  end
  kit.fetch(self, kit.argv({ "--json=start", "--folder=" .. folder.path }, work.arguments), function(result, err)
    if not result then
      kit.fail(self, "Could not start Claude", err)
    elseif work.talk then
      self:after(0, function()
        local opened = kit.open_thread(self, rex.settings.claude, result.id, result.name, folder.path)
        if opened and self.options.quick then
          return self:close()
        end
        self.cache.feedback = opened and nil or self.cache.feedback
        self:redraw()
      end)
    else
      kit.say(self, "Claude started in " .. folder.name)
    end
    if work.started then
      work.started(result, folder)
    end
  end, { timeout = 240, keep = true })
end

local function tell(self, work, folder)
  kit.say(self, "Preparing it for the coordinator…", look.style.muted)
  kit.fetch(self, kit.argv({ "--json=brief", "--folder=" .. folder.path }, work.arguments), function(result, err)
    if not result then
      return kit.fail(self, "Could not prepare it", err)
    end
    self:after(0, function()
      local settings = { claude = rex.settings.claude, instructions = rex.settings.coordinator }
      if kit.tell_coordinator(self, settings, folder.path, result.brief) then
        if work.told then
          work.told()
        end
        if self.options.quick then
          return self:close()
        end
      end
      self:redraw()
    end)
  end, { timeout = 60 })
end

local function choose(self, who, what, folders, done)
  self.cache.feedback = nil
  local options = {}
  for index, folder in ipairs(folders) do
    options[index] = { label = folder.name, value = folder }
  end
  local name = who == "claude" and "Claude" or "the coordinator"
  list.pick(self, "Where should " .. name .. " work on " .. what .. "?", options, "start", done)
end

local function find_folders(self, work, done)
  kit.say(self, "Looking for the repository…", look.style.muted)
  kit.fetch(self, kit.argv(kit.argv({ "--json=folders" }, work.arguments), work.lookup or {}), function(folders, err)
    if folders then
      done(folders)
    else
      kit.fail(self, "Could not find the repository", err)
    end
  end)
end

-- Gives work to who, "claude" or "coordinator". work holds:
--
--   title       what the person sees
--   arguments   name the work for the data program
--   folder      { name, path }. Without it, the data program lists folders
--   lookup      optional, more arguments for that list
--   talk        opens the session of Claude, because the person has questions
--   starting(), started(result, folder), told()    optional. started gets nil
--                                                  if Claude did not start
function agents.give(self, who, work)
  local run = who == "claude" and start or tell
  if work.folder then
    return run(self, work, work.folder)
  end
  find_folders(self, work, function(folders)
    if folders[1].only then
      return run(self, work, folders[1])
    end
    choose(self, who, "“" .. work.title .. "”", folders, function(folder) run(self, work, folder) end)
  end)
end

-- Several at once ------------------------------------------------------------

-- Finds the folder of each work, one after another. The person chooses at most
-- once, for all works that could be anywhere.
local function place_all(self, who, works, done)
  local placed, chosen = {}, nil
  local function next_work()
    local work = works[#placed + 1]
    if not work then
      return done(placed)
    end
    local function put(folder)
      placed[#placed + 1] = { work = work, folder = folder }
      next_work()
    end
    find_folders(self, work, function(folders)
      if folders[1].only or chosen then
        return put(folders[1].only and folders[1] or chosen)
      end
      choose(self, who, "the ticked tickets", folders, function(folder)
        chosen = folder
        put(folder)
      end)
    end)
  end
  next_work()
end

local function start_all(self, placed)
  local left, failed, problem = #placed, 0, nil
  kit.say(self, "Starting " .. #placed .. " Claude sessions…", look.style.muted)
  for _, entry in ipairs(placed) do
    local arguments = kit.argv({ "--json=start", "--folder=" .. entry.folder.path }, entry.work.arguments)
    kit.fetch(self, arguments, function(result, err)
      left = left - 1
      if not result then
        failed, problem = failed + 1, err
      end
      if left > 0 then
        return
      elseif failed > 0 then
        kit.fail(self, failed .. " of " .. #placed .. " did not start", problem)
      else
        kit.say(self, "Claude started on all " .. #placed)
      end
    end, { timeout = 240, keep = true })
  end
end

-- Each repository has its own coordinator, which gets one message.
local function tell_all(self, placed)
  local folders, by_path, left, problem = {}, {}, #placed, nil
  kit.say(self, "Preparing them for the coordinator…", look.style.muted)
  for index, entry in ipairs(placed) do
    local group = by_path[entry.folder.path]
    if not group then
      group = { path = entry.folder.path, briefs = {} }
      by_path[group.path] = group
      folders[#folders + 1] = group
    end
    local arguments = kit.argv({ "--json=brief", "--folder=" .. group.path }, entry.work.arguments)
    kit.fetch(self, arguments, function(result, err)
      left, problem = left - 1, problem or err
      group.briefs[index] = result and result.brief
      if left > 0 then
        return
      elseif problem then
        return kit.fail(self, "Could not prepare them", problem)
      end
      self:after(0, function()
        local settings = { claude = rex.settings.claude, instructions = rex.settings.coordinator }
        for _, folder in ipairs(folders) do
          local texts = {}
          for position = 1, #placed do
            texts[#texts + 1] = folder.briefs[position]
          end
          if not kit.tell_coordinator(self, settings, folder.path, table.concat(texts, "\n\n---\n\n")) then
            break
          end
        end
        self:redraw()
      end)
    end, { timeout = 60 })
  end
end

-- Gives several works at once. Claude gets a session for each of them.
function agents.give_all(self, who, works)
  if #works == 1 then
    list.untick(self)
    return agents.give(self, who, works[1])
  end
  place_all(self, who, works, function(placed)
    list.untick(self)
    if who == "claude" then
      start_all(self, placed)
    else
      tell_all(self, placed)
    end
  end)
end

-- The work for a pull request. Claude reads it and then waits for questions.
function agents.pull_request(title, url)
  return { title = title, arguments = { "--url=" .. url }, talk = true }
end

-- The two actions of a list block. give(self, who, item) handles a key, and
-- give_all(self, who, items) the same key with ticked items. button(who, item)
-- is optional, and returns another label and tone for the button, or false for
-- no button.
function agents.actions(give, give_all, button)
  local actions = {}
  for index, choice in ipairs(agents.choices) do
    actions[index] = {
      key = choice.key,
      also = choice.also,
      hint = choice.label,
      help = choice.help,
      send = choice.button,
      button = function(item)
        local label, tone
        if button then
          label, tone = button(choice.who, item)
        end
        if label == false then
          return nil
        end
        return label or choice.button, tone
      end,
      run = function(self, item) give(self, choice.who, item) end,
      many = function(self, items) give_all(self, choice.who, items) end,
    }
  end
  return actions[1], actions[2]
end

return agents
