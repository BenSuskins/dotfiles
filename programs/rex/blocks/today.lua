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
  saved = load("saved"),
  list = load("list"),

  row = function(item)
    -- "team/service#42 · updated Dec 6, 19:42" becomes "service #42" and the date.
    local repository, number = item.subtitle:match("([^/%s]+)#(%d+)")
    local is_pull = item.data.kind == "pull"
    return {
      title = item.title,
      subtitle = is_pull and repository and repository .. " #" .. number or item.subtitle,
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
    { key = "p", hint = "PR files", help = "review the files of its pull request", run = review },
    { key = "o", help = "open it in the browser", run = browser },
    {
      key = "g",
      hint = "copy branch",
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
