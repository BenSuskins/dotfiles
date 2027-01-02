-- Claude Code background sessions ("threads") as a Rex custom block. It draws
-- the list and opens threads. claude_threads.lua opens it beside a coordinator.

local kit = require("rex_kit")
local list = require("rex_list")

-- What needs the user comes first.
local groups = {
  { label = "Needs you", tone = "warning", count = "need you", one = "needs you" },
  { label = "Failed", tone = "negative", count = "failed" },
  { label = "Working", tone = "info" },
  { label = "Done", tone = "positive", quiet = true, fold = true },
  { label = "Stopped", tone = "neutral", icon = "−", quiet = true, fold = true },
  { label = "Other", tone = "neutral", icon = "·" },
}
-- What enter does, in the color of the group.
local buttons = { { "Answer", "warning" }, { "Look", "negative" }, { "Watch" }, { "Open" }, { "Open" }, { "Open" } }
-- The states that `claude agents --json` documents.
local group_of_state = { blocked = 1, failed = 2, working = 3, done = 4, stopped = 5 }
-- On the board, work moves from left to right.
local columns = { 2, 3, 1, 4, 5, 6 }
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

  column = function(thread)
    local position = group_of_state[thread.state] or 6
    return { label = groups[position].label, order = columns[position] }
  end,

  row = function(thread)
    local position = group_of_state[thread.state] or 6
    return {
      title = thread.name or thread.id,
      subtitle = age(thread.startedAt),
      alert = thread.plan and "plan to review" or waiting_labels[thread.waitingFor] or groups[position].label,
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
      if count(threads, "blocked") == 0 or not rex.settings.plans then
        return done { items = threads }
      end
      kit.json(self, kit.argv(rex.settings.plans, { "--json=list" }), function(plans)
        local waiting = {}
        for _, plan in ipairs(plans and plans.items or {}) do
          waiting[plan.session] = plan.state == "waiting" or nil
        end
        for _, thread in ipairs(threads) do
          thread.plan = thread.state == "blocked" and waiting[thread.sessionId]
        end
        done { items = threads }
      end, { timeout = 10 })
    end, { timeout = 10 })
  end,

  place = function(self)
    return self.options.cwd and self.options.cwd:match("([^/]+)/*$") or "all projects"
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
      button = function(thread)
        if thread.plan then
          return "Review plan", "warning"
        end
        local button = buttons[group_of_state[thread.state] or 6]
        return button[1], button[2]
      end,
      help = "open it in a tab, or the plan that it waits on",
      run = function(self, thread)
        kit.answer_thread(self, rex.settings.command, thread.id, thread.name or thread.id, thread.cwd)
      end,
    },
    {
      key = "t",
      help = "open it in a tab, also when it waits on a plan",
      run = function(self, thread)
        kit.open_thread(self, rex.settings.command, thread.id, thread.name or thread.id, thread.cwd)
      end,
    },
  },
}
