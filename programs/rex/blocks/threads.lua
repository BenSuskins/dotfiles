-- Claude Code background sessions ("threads") as a Rex custom block. It draws
-- the list and opens threads. claude_threads.lua opens it beside a coordinator.

local look = require("rex_look")
local kit = require("rex_kit")
local list = require("rex_list")
local style = look.style

-- What needs the user comes first.
local groups = {
  { label = "Needs you", icon = "●", style = style.warning },
  { label = "Failed", icon = "×", style = style.negative },
  { label = "Working", icon = "·", style = style.muted },
  { label = "Done", icon = "✓", style = style.positive, quiet = true },
  { label = "Stopped", icon = "−", style = style.muted, quiet = true },
  { label = "Other", icon = "·", style = style.muted },
}
-- The states that `claude agents --json` documents.
local group_of_state = { blocked = 1, failed = 2, working = 3, done = 4, stopped = 5 }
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

local function count(threads, state)
  local total = 0
  for _, thread in ipairs(threads) do
    total = total + (thread.state == state and 1 or 0)
  end
  return total
end

list.block {
  name = "com.bensuskins.threads.list",
  title = "Claude threads",
  description = "Claude Code background sessions, with the ones that need you first.",
  heading = "Threads",
  noun = "thread",
  empty = "No threads yet. Ask the coordinator to start one.",
  groups = groups,
  group = function(thread) return group_of_state[thread.state] or 6 end,
  id = function(thread) return thread.id end,
  every = 3,

  row = function(thread)
    return {
      title = thread.name or thread.id,
      alert = waiting_labels[thread.waitingFor],
      time = age(thread.startedAt),
    }
  end,

  list = function(self, done)
    local arguments = { "agents", "--json", "--all" }
    if self.options.cwd then
      arguments = kit.argv(arguments, { "--cwd", self.options.cwd })
    end
    kit.fetch(self, arguments, function(sessions, err)
      if not sessions then
        return done(nil, err)
      end
      local threads = {}
      for _, session in ipairs(sessions) do
        -- Interactive sessions, such as the coordinator, are not threads.
        if session.kind == "background" and session.id then
          threads[#threads + 1] = session
        end
      end
      table.sort(threads, function(a, b)
        local first, second = a.startedAt or 0, b.startedAt or 0
        if first ~= second then
          return first > second
        end
        return a.id < b.id
      end)
      done { items = threads }
    end, { timeout = 10 })
  end,

  status = function(self, frame)
    local waiting = count(self.cache.items, "blocked")
    local alert = waiting > 0 and "● " .. waiting .. (waiting == 1 and " needs you  " or " need you  ") or ""
    local folder = self.options.cwd and self.options.cwd:match("([^/]+)/*$") or "All projects"
    frame:print(3, 2, style.muted(look.fit(folder, frame.width - rex.text.width(alert) - 3)))
    frame:print_right(2, style.warning(alert))
  end,
  progress = function(threads)
    local done = count(threads, "done")
    return done, #threads, " " .. done .. " of " .. #threads .. " done  "
  end,

  actions = {
    {
      key = "enter",
      also = "o",
      hint = "open",
      help = "open it in a tab",
      run = function(self, thread)
        local opened, err = kit.open_tab(self, {
          flavor = "com.superlogical.terminal.shell",
          options = {
            command = kit.argv(rex.settings.command, { "attach", thread.id }),
            cwd = thread.cwd,
            interactive = true,
          },
        }, thread.name or thread.id, "thread " .. thread.id)
        if not opened then
          kit.fail(self, "Could not open the thread", err)
        end
      end,
    },
  },
}
