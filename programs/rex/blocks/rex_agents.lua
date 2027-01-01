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
  { who = "claude", key = "t", label = "Claude", help = "give it to Claude, in a session of its own" },
  { who = "coordinator", key = "T", also = "shift+t", label = "coordinator", help = "give it to the coordinator of its repository" },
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
  kit.say(self, "Looking for the repository…", look.style.muted)
  kit.fetch(self, kit.argv(kit.argv({ "--json=folders" }, work.arguments), work.lookup or {}), function(folders, err)
    if not folders then
      return kit.fail(self, "Could not find the repository", err)
    elseif folders[1].only then
      return run(self, work, folders[1])
    end
    self.cache.feedback = nil
    local options = {}
    for index, folder in ipairs(folders) do
      options[index] = { label = folder.name, value = folder }
    end
    local name = who == "claude" and "Claude" or "the coordinator"
    list.pick(self, "Where should " .. name .. " work on “" .. work.title .. "”?", options, "start", function(folder)
      run(self, work, folder)
    end)
  end)
end

-- The work for a pull request. Claude reads it and then waits for questions.
function agents.pull_request(title, url)
  return { title = title, arguments = { "--url=" .. url }, talk = true }
end

-- The two actions of a list block. give(self, who, item) handles a key.
function agents.actions(give)
  local actions = {}
  for index, choice in ipairs(agents.choices) do
    actions[index] = {
      key = choice.key,
      also = choice.also,
      hint = choice.label,
      help = choice.help,
      run = function(self, item) give(self, choice.who, item) end,
    }
  end
  return actions[1], actions[2]
end

return agents
