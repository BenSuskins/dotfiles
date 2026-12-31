-- "What needs me now?" as a Rex custom block: Linear issues with their pull
-- requests, reviews, and Claude threads that wait. rex-today loads and sorts it.

local look = require("rex_look")
local kit = require("rex_kit")
local list = require("rex_list")
local style = look.style

local function load(kind)
  return function(self, done)
    kit.fetch(self, { "--json=" .. kind }, done)
  end
end

-- The names come from internal/today.
local position = { needs = 1, progress = 2, review = 3, next = 4, blocked = 5 }

local function close_quick(self, opened)
  if opened and self.options.quick then
    self:close()
  end
end

-- The pull request of a row: itself, or the one that belongs to the issue.
local function pull_of(item)
  if item.data.kind == "pull" then
    return item.url, item.title
  end
  return item.data.pull, item.data.pull_title
end

local function review(self, item)
  local url, title = pull_of(item)
  if url then
    close_quick(self, kit.open_review(self, title, url))
  else
    kit.say(self, "No open pull request here", style.muted)
  end
end

local function browser(self, item)
  if item.data.kind == "thread" then
    kit.say(self, "Threads have no page. Press enter to open it", style.muted)
  else
    list.browser.run(self, item)
  end
end

-- The brief ends up in a normal Claude Code session, which asks for permissions
-- as usual.
local function start_agent(self, item)
  local data = item.data
  if data.agent then
    close_quick(self, kit.open_thread(self, rex.settings.claude, data.agent, item.title, data.agent_cwd))
    return
  elseif data.kind ~= "issue" then
    kit.say(self, "Only Linear issues can start an agent", style.muted)
    return
  end
  kit.say(self, "Looking for repositories…", style.muted)
  kit.fetch(self, { "--json=folders", "--url=" .. item.url, "--pull=" .. (data.pull or "") }, function(folders, problem)
    if not folders then
      return kit.fail(self, "Could not list repositories", problem)
    end
    self.cache.feedback = nil
    local options = {}
    for index, folder in ipairs(folders) do
      options[index] = { label = folder.name, value = folder }
    end
    list.pick(self, "Where should Claude work on “" .. item.title .. "”?", options, "start agent", "coordinator", function(folder, key)
      local target = { "--url=" .. item.url, "--folder=" .. folder.path }
      if key == "tab" then
        kit.say(self, "Loading the ticket…", style.muted)
        kit.fetch(self, kit.argv({ "--json=brief" }, target), function(work, err)
          if not work then
            return kit.fail(self, "Could not load the ticket", err)
          end
          self:after(0, function()
            local settings = { claude = rex.settings.claude, instructions = rex.settings.coordinator }
            kit.tell_coordinator(self, settings, folder.path,
              "Plan this ticket and start the threads it needs. Put the ticket's identifier in each thread's name.\n\n" .. work.brief)
            self:redraw()
          end)
        end)
        return
      end
      kit.say(self, "Starting an agent in " .. folder.name .. "…", style.muted)
      kit.fetch(self, kit.argv({ "--json=start" }, target), function(work, err)
        if not work then
          return kit.fail(self, "Could not start the agent", err)
        end
        -- The next refresh finds the session by its name.
        data.agent, data.agent_cwd = work.id, folder.path
        kit.say(self, "Agent started in " .. folder.name .. ". Press a to open it")
      end, { timeout = 200, keep = true })
    end)
  end)
end

-- Moving a ticket changes it for the whole team, so a card only moves once
-- Linear has accepted the change.
local function move(self, item, arguments)
  if self.cache.moving then
    return kit.say(self, "Still moving the last ticket", style.muted)
  end
  self.cache.moving = true
  kit.say(self, "Moving the ticket…", style.muted)
  kit.fetch(self, kit.argv({ "--json=move", "--url=" .. item.url }, arguments), function(state, err)
    self.cache.moving = false
    if not state then
      return kit.fail(self, "Could not move the ticket", err)
    end
    -- A refresh can have replaced the item meanwhile.
    for _, current in ipairs(self.cache.loaded.items) do
      if current.url == item.url then
        current.data.column, current.data.column_order = state.name, state.order
        if not state.on_board then
          current.data.column = nil
        end
      end
    end
    list.changed(self)
    kit.say(self, "Moved to " .. state.name .. (state.on_board and "" or ", which the board leaves out"))
  end, { keep = true })
end

local function step(by)
  return function(self, item)
    if not self.cache.columns then
      kit.say(self, "Press m to move a ticket from the list", style.muted)
    else
      move(self, item, { "--step=" .. by })
    end
  end
end

local function choose_state(self, item)
  if item.data.kind ~= "issue" then
    return kit.say(self, "Only Linear issues can move", style.muted)
  end
  kit.say(self, "Loading the team's statuses…", style.muted)
  kit.fetch(self, { "--json=states", "--url=" .. item.url }, function(states, err)
    if not states then
      return kit.fail(self, "Could not load the statuses", err)
    end
    self.cache.feedback = nil
    local options = {}
    for _, state in ipairs(states) do
      if not state.current then
        options[#options + 1] = { label = state.name, value = state }
      end
    end
    list.pick(self, "Move “" .. item.title .. "” to", options, "move", nil, function(state)
      move(self, item, { "--state=" .. state.id })
    end)
  end)
end

list.block {
  name = "com.bensuskins.today.list",
  title = "Today",
  description = "Linear issues, reviews and Claude threads, with what needs you first.",
  heading = "Today",
  noun = "item",
  empty = "Nothing needs you. Enjoy the quiet.",
  groups = {
    { label = "Needs you", icon = "●", style = style.warning, count = "need you" },
    { label = "In progress", icon = "◐", style = style.accent, count = "in progress" },
    { label = "To review", icon = "◆", style = style.positive, count = "to review" },
    { label = "Up next", icon = "○", style = style.muted },
    { label = "Blocked", icon = "−", style = style.muted, quiet = true },
  },
  group = function(item) return position[item.data.group] end,
  id = function(item) return item.data.thread or item.url end,
  every = 60,

  -- The board holds the Linear issues, in the workflow states of their teams.
  column = function(item)
    if item.data.column then
      return { label = item.data.column, order = item.data.column_order }
    end
  end,

  saved = load("saved"),
  list = load("list"),

  row = function(item)
    -- "team/service#42 · updated Dec 6, 19:42" becomes "service #42" and the date.
    local repository, number = item.subtitle:match("([^/%s]+)#(%d+)")
    local is_pull = item.data.kind == "pull"
    return {
      title = item.title,
      subtitle = is_pull and repository and repository .. " #" .. number or item.subtitle,
      card = item.data.card,
      alert = item.data.alert,
      alert_style = style[item.data.tone],
      time = item.data.time or is_pull and item.subtitle:match("updated (.+)$") or nil,
    }
  end,

  details = function(self, item, done)
    if item.data.kind == "thread" then
      done { {
        title = "Thread",
        layout = "",
        entries = { { text = "Claude is waiting for you. Press enter to open the thread." }, { text = item.data.cwd or "" } },
      } }
    else
      kit.fetch(self, { "--json=details", "--url=" .. item.url }, done)
    end
  end,

  actions = {
    {
      key = "enter",
      hint = "open",
      help = "open it in Linear, PR files or its thread",
      run = function(self, item)
        local data = item.data
        if data.kind == "thread" then
          close_quick(self, kit.open_thread(self, rex.settings.claude, data.thread, item.title, data.cwd))
        elseif data.kind == "pull" then
          review(self, item)
        else
          browser(self, item)
        end
      end,
    },
    { key = "a", hint = "agent", help = "start a Claude agent on the issue, or open its agent", run = start_agent },
    { key = "m", hint = "move", help = "move the issue to another status", run = choose_state },
    { key = "shift+left", label = "shift ←→", help = "move the card to the next column", run = step(-1) },
    { key = "shift+right", run = step(1) },
    { key = "p", hint = "PR files", help = "review the files of its pull request", run = review },
    { key = "o", help = "open it in the browser", run = browser },
    {
      key = "g",
      help = "copy the issue's Git branch name",
      run = function(self, item)
        if (item.data.branch or "") ~= "" then
          self:copy(item.data.branch)
          kit.say(self, "Copied " .. item.data.branch)
        else
          kit.say(self, "Only issues have a branch name", style.muted)
        end
      end,
    },
    {
      key = "c",
      help = "copy its title and link",
      run = function(self, item)
        if item.data.kind == "thread" then
          self:copy(item.title)
          kit.say(self, "Copied title")
        else
          list.copy.run(self, item)
        end
      end,
    },
  },
}
