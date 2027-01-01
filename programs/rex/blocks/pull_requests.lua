-- "Pull requests to review" and "My open pull requests" as Rex custom blocks.
-- Rex 1.1.0 or later. rex-prs loads the data and works on GitHub.

local kit = require("rex_kit")
local list = require("rex_list")
local agents = require("rex_agents")

local function badges_of(item)
  local labels = {}
  for _, badge in ipairs(item.badges) do
    labels[badge.label] = true
  end
  return labels
end

local review_files = {
  key = "enter",
  hint = "files",
  button = function() return "Files" end,
  help = "review all its files",
  run = function(self, item)
    if kit.open_review(self, item.title, item.url) and self.options.quick then
      self:close()
    end
  end,
}

local claude, coordinator = agents.actions(function(self, who, item)
  agents.give(self, who, agents.pull_request(item.title, item.url))
end, function(self, who, items)
  local works = {}
  for index, item in ipairs(items) do
    works[index] = agents.pull_request(item.title, item.url)
  end
  agents.give_all(self, who, works)
end)

-- "team/service#42 · updated Dec 6, 19:42" becomes "service #42" and the date.
local function row(item)
  local repository, number = item.subtitle:match("([^/%s]+)#(%d+)")
  return {
    title = item.title,
    subtitle = repository and repository .. " #" .. number or item.subtitle,
    time = item.subtitle:match("updated (.+)$"),
  }
end

-- Short words for what the author has to fix.
local problems = {
  ["CI failed"] = "CI failed",
  ["Changes requested"] = "changes requested",
  ["Merge conflicts"] = "conflicts",
}

-- view is a view of rex-prs. reason(item) is optional, and replaces the label of
-- the group on a card. The rest is for list.block.
local function pull_requests(view, spec)
  local function load(kind)
    return function(self, done)
      kit.fetch(self, { "--view=" .. view, "--json=" .. kind }, done)
    end
  end
  spec.noun = "pull request"
  spec.saved, spec.list = load("saved"), load("list")
  spec.every = 120
  spec.row = function(item)
    local result = row(item)
    result.alert = spec.reason and spec.reason(item) or spec.groups[spec.group(item)].label
    return result
  end
  spec.details = function(self, item, done)
    kit.fetch(self, { "--json=details", "--url=" .. item.url }, done)
  end
  spec.actions = { claude, coordinator, review_files, list.browser, list.copy }
  list.block(spec)
end

pull_requests("review-requested", {
  name = "com.bensuskins.dotfiles.review",
  title = "Pull requests to review",
  description = "Open pull requests that request your review, with checks and discussion.",
  heading = "To review",
  empty = "Nothing to review. Enjoy the quiet.",
  -- What the reviewer can act on comes first.
  groups = {
    { label = "Ready to review", tone = "positive", icon = "◆", count = "ready" },
    { label = "Waiting for CI", tone = "info", icon = "◷" },
    { label = "CI failed", tone = "negative" },
    { label = "Draft", tone = "neutral" },
  },
  group = function(item)
    local has = badges_of(item)
    return has["Draft"] and 4 or has["CI failed"] and 3 or has["CI pending"] and 2 or 1
  end,
})

pull_requests("mine", {
  name = "com.bensuskins.dotfiles.mine",
  title = "My open pull requests",
  description = "Your open pull requests, with the ones that need work first.",
  heading = "My pull requests",
  empty = "No open pull requests. All shipped.",
  groups = {
    { label = "Needs work", tone = "negative", count = "to fix" },
    { label = "Ready to merge", tone = "positive" },
    { label = "Waiting for CI", tone = "info", icon = "◷" },
    { label = "Waiting for review", tone = "neutral", icon = "◌" },
    { label = "Status unknown", tone = "neutral", icon = "·" },
    { label = "Draft", tone = "neutral" },
  },
  group = function(item)
    local has = badges_of(item)
    if has["Draft"] then
      return 6
    elseif has["CI failed"] or has["Changes requested"] or has["Merge conflicts"] then
      return 1
    elseif has["CI pending"] then
      return 3
    elseif has["CI unknown"] or has["Review unknown"] then
      return 5
    end
    -- Without a required review, GitHub reports no decision.
    return (has["Approved"] or has["No review decision"]) and 2 or 4
  end,
  reason = function(item)
    local found = {}
    for _, badge in ipairs(item.badges) do
      found[#found + 1] = problems[badge.label]
    end
    return not badges_of(item)["Draft"] and #found > 0 and table.concat(found, " · ") or nil
  end,
})

require("review_files")
