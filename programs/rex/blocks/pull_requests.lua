-- "Pull requests to review" as a Rex custom block. Rex 1.1.0 or later.
--
-- The block only draws and handles keys. rex-prs fetches the data as JSON; its
-- path arrives in rex.settings.command from the rex.plugin entry in init.lua.

local shared = require("rex_prs_shared")
local style, run, fetch, fit = shared.style, shared.run, shared.fetch, shared.fit
local open_command = rex.settings.open_command or { "/usr/bin/open" }

local details_delay = 0.3 -- Seconds the selection must rest before details load.
local wide = 110 -- Columns needed to place details beside the list.

local icons = { positive = "✓", warning = "◷", negative = "×", info = "◌", neutral = "·" }

-- Groups are ordered by what the reviewer can act on first.
local groups = {
  { label = "● Ready to review", style = style.positive },
  { label = "◷ Waiting for CI", style = style.warning },
  { label = "× CI failing", style = style.negative },
  { label = "○ Draft", style = style.muted },
}

local function group_of(item)
  local group = 1
  for _, badge in ipairs(item.badges) do
    if badge.label == "Draft" then
      return 4
    elseif badge.label == "CI failed" then
      group = 3
    elseif badge.label == "CI pending" then
      group = 2
    end
  end
  return group
end

local function selected_item(self)
  return self.cache.items[self.cache.selected]
end

local function load_details(self, item)
  local entry = item and self.cache.details[item.url]
  if not item or entry and (entry.loading or not entry.stale) then
    return
  end
  -- A stale entry keeps its old sections on screen while it reloads.
  entry = entry or {}
  entry.loading, entry.stale = true, false
  self.cache.details[item.url] = entry
  fetch(self, { "--json=details", "--url=" .. item.url }, function(sections, err)
    entry.loading, entry.error, entry.lines = false, err, nil
    entry.sections = sections or entry.sections
    entry.stale = err ~= nil
  end)
end

local function select(self, index)
  local cache = self.cache
  cache.selected = math.max(1, math.min(#cache.items, index))
  cache.scroll = 0
  local item = selected_item(self)
  self.state.selected_url = item and item.url or nil
  if item then
    self:after(details_delay, function()
      local current = selected_item(self)
      if current and current.url == item.url then
        load_details(self, current)
        self:redraw()
      end
    end)
  end
end

local function set_list(self, list)
  local cache = self.cache
  local ordered = {}
  for group = 1, #groups do
    for _, item in ipairs(list.items) do
      if group_of(item) == group then
        item.group = group
        ordered[#ordered + 1] = item
      end
    end
  end
  cache.items, cache.list = ordered, list
  local index = 1
  for position, item in ipairs(ordered) do
    if item.url == self.state.selected_url then
      index = position
    end
  end
  local scroll = ordered[index] and ordered[index].url == self.state.selected_url and cache.scroll or 0
  select(self, index)
  cache.scroll = scroll
end

local function refresh(self)
  local cache = self.cache
  if cache.loading then
    return
  end
  cache.loading, cache.error = true, nil
  fetch(self, { "--json=list" }, function(list, err)
    cache.loading, cache.error = false, err
    if list then
      cache.fresh = true
      for _, entry in pairs(cache.details) do
        entry.stale = true
      end
      set_list(self, list)
    end
  end)
end

local function open_selected(self)
  local item = selected_item(self)
  if not item or not item.url:match("^https://github%.com/") then
    return
  end
  self.cache.feedback = "Opening in browser"
  run(self, open_command, { item.url }, function(output, err)
    self.cache.feedback = output and "Opened in browser" or "Could not open link: " .. err
  end)
end

local function review_selected(self)
  local item = selected_item(self)
  if not item then
    return
  end
  local opened, err = shared.open_tab(self, {
    flavor = "com.bensuskins.dotfiles.files",
    options = { url = item.url },
  }, "Review: " .. item.title)
  if not opened then
    self.cache.feedback = "Could not open the review: " .. tostring(err)
  elseif self.options.quick then
    self:close()
  end
end

local function copy_selected(self)
  local item = selected_item(self)
  if item then
    self:copy(item.title .. "\n" .. item.url)
    self.cache.feedback = "Copied title and link"
  end
end

-- Details become a flat list of { text, style } lines, wrapped once per width.
local function detail_lines(entry, width)
  if entry.lines and entry.width == width then
    return entry.lines
  end
  local lines = {}
  local function add(text, line_style, indent)
    indent = indent or ""
    for part in (text .. "\n"):gmatch("(.-)\r?\n") do
      -- Bodies come from GitHub, so drop control characters.
      part = part:gsub("\t", "  "):gsub("%c", "")
      local wrapped = part == "" and { "" } or rex.text.wrap(part, math.max(1, width - #indent))
      for _, line in ipairs(wrapped) do
        lines[#lines + 1] = { indent .. line, line_style }
      end
    end
  end
  local function heading(text)
    if #lines > 0 then
      add("")
    end
    add(text:upper(), style.section)
  end

  for _, section in ipairs(entry.sections) do
    if section.title == "Overview" then
      -- The header already shows the state and review badges.
      heading("Description")
      for _, item in ipairs(section.entries) do
        if item.text ~= "" then
          add(item.text)
        end
      end
    elseif section.title == "CI checks" then
      local passed = 0
      heading(section.title)
      for _, item in ipairs(section.entries) do
        local tone = item.badge and item.badge.tone or "neutral"
        if tone == "positive" then
          passed = passed + 1
        else
          local label = item.badge and item.badge.label or ""
          add(icons[tone] .. " " .. label .. (item.text ~= "" and "  " .. item.text or ""), style[tone])
        end
      end
      if passed > 0 then
        add(icons.positive .. " " .. passed .. " passed", style.muted)
      end
    else
      heading(section.title)
      local after_gap = true
      for _, item in ipairs(section.entries) do
        if item.badge then
          add(icons[item.badge.tone] .. " " .. item.badge.label .. "  " .. item.text, style[item.badge.tone])
        elseif item.text ~= "" then
          -- In a discussion, each comment opens with its author line.
          local author = section.title == "Discussion" and after_gap
          add(item.text, author and style.heading or nil)
        else
          add("")
        end
        after_gap = item.text == "" and not item.badge
      end
    end
  end
  entry.lines, entry.width = lines, width
  return lines
end

local function draw_details(self, frame)
  local cache, item = self.cache, selected_item(self)
  cache.page = math.max(1, frame.height - 3)
  if not item or frame.height < 3 then
    return
  end
  frame:print(1, 1, style.heading(fit(item.title, frame.width)))
  local x = 1
  for _, badge in ipairs(item.badges) do
    local text = icons[badge.tone] .. " " .. badge.label
    if x + rex.text.width(text) <= frame.width + 1 then
      frame:print(x, 2, style[badge.tone](text))
      x = x + rex.text.width(text) + 2
    end
  end

  local entry = cache.details[item.url]
  if entry and entry.error and not entry.loading then
    frame:print(1, 3, style.negative(fit("× " .. entry.error, frame.width)))
  end
  if not entry or entry.loading and not entry.sections then
    frame:print(1, 4, style.muted(fit("Loading details…", frame.width)))
    return
  elseif not entry.sections then
    return
  end
  local lines = detail_lines(entry, frame.width)
  cache.scroll = math.max(0, math.min(cache.scroll, #lines - cache.page))
  for row = 1, cache.page do
    local line = lines[row + cache.scroll]
    if not line then
      break
    end
    if line[2] then
      frame:print(1, row + 3, line[2](line[1]))
    else
      frame:print(1, row + 3, line[1])
    end
  end
end

-- Each card is a title line and a status line, with a blank line between cards.
local card_height = 3

local function draw_card(frame, y, item, selected)
  local group = groups[item.group]
  local edge = group.style(selected and "┃" or "│")
  local title = fit(item.title, frame.width - 4)
  frame:print(1, y, edge, " ", selected and style.heading(title) or title)
  if y < frame.height then
    local status = fit(group.label, frame.width - 4)
    -- "team/service#42 · updated …" becomes "service #42".
    local repository, number = item.subtitle:match("([^/%s]+)#(%d+)")
    local reference = repository and (repository .. " #" .. number) or ""
    reference = fit(reference, frame.width - rex.text.width(status) - 6)
    frame:print(1, y + 1, edge, " ", style.muted(reference))
    frame:print_right(y + 1, group.style(status .. " "))
  end
  if selected then
    for line = y, math.min(y + 1, frame.height) do
      frame:row(line):apply(style.selected)
    end
  end
end

local function draw_list(self, frame)
  local cache = self.cache
  if #cache.items == 0 then
    local message, message_style = "Nothing to review. Enjoy the quiet.", style.muted
    if cache.error then
      message, message_style = "× " .. cache.error .. "  (r to retry)", style.negative
    elseif not cache.fresh then
      message = "Loading pull requests…"
    end
    frame:print(3, 1, message_style(fit(message, frame.width - 2)))
    return
  end

  -- Scroll by whole cards and keep the selected one near the middle.
  local visible = math.max(1, math.floor((frame.height + 1) / card_height))
  local first = math.max(1, math.min(cache.selected - math.floor(visible / 2), #cache.items - visible + 1))
  for offset = 0, math.min(visible, #cache.items - first + 1) - 1 do
    local index = first + offset
    draw_card(frame, offset * card_height + 1, cache.items[index], index == cache.selected)
  end
end

local function draw_status(self, frame)
  local cache = self.cache
  if cache.feedback then
    frame:print(1, 1, style.positive(fit(cache.feedback, frame.width)))
    return
  end
  frame:hints {
    { key = "↑↓", label = "select" },
    { key = "enter", label = "review files" },
    { key = "o", label = "browser" },
    { key = "c", label = "copy" },
    { key = "space", label = "scroll" },
    { key = "r", label = "refresh" },
    { key = "q", label = "close" },
  }
end

local keys = {
  up = function(self) select(self, self.cache.selected - 1) end,
  down = function(self) select(self, self.cache.selected + 1) end,
  home = function(self) select(self, 1) end,
  ["end"] = function(self) select(self, #self.cache.items) end,
  space = function(self) self.cache.scroll = self.cache.scroll + self.cache.page end,
  b = function(self) self.cache.scroll = math.max(0, self.cache.scroll - self.cache.page) end,
  enter = review_selected,
  o = open_selected,
  esc = function(self)
    if self.options.quick then
      self:close()
    end
  end,
  c = copy_selected,
  r = refresh,
  q = function(self) self:close() end,
}
keys.k, keys.j = keys.up, keys.down
keys.pagedown, keys.pageup = keys.space, keys.b

rex.block_type {
  name = "com.bensuskins.dotfiles.review",
  title = "Pull requests to review",
  description = "Open pull requests that request your review, with checks and discussion.",

  -- create also runs when Rex restores the block or reloads this file.
  create = function(self)
    local cache = self.cache
    cache.items, cache.details = {}, {}
    cache.selected, cache.scroll, cache.page = 1, 0, 1
    fetch(self, { "--json=saved" }, function(list)
      -- The live list wins if it arrived first.
      if list and not cache.fresh and #list.items > 0 then
        set_list(self, list)
      end
    end)
    refresh(self)
  end,

  close = function(self) self.cache.closed = true end,

  key = function(self, event)
    local action = keys[event.key]
    if action then
      self.cache.feedback = nil
      action(self)
      if not self.cache.closed then
        self:redraw()
      end
    end
  end,

  draw = function(self, frame)
    local cache = self.cache
    if frame.width < 4 or frame.height < 4 then
      return
    end
    local header, body = frame:cut_top(2)
    local content, footer = body:cut_bottom(1)

    local right = cache.loading and "refreshing…"
      or cache.list and cache.list.updated_at ~= "" and "updated " .. cache.list.updated_at:sub(12, 16)
      or ""
    if frame.width < 40 then
      right = ""
    end
    header:print(3, 1, style.heading(fit("To review", frame.width - 2)))
    if cache.list and frame.width >= 16 then
      header:print(14, 1, style.accent(#cache.items))
    end
    header:print_right(1, style.muted(right .. " "))

    if cache.error and #cache.items > 0 then
      header:print(3, 2, style.warning(fit("Refresh failed: " .. cache.error, frame.width - 2)))
    elseif cache.list and cache.list.notice ~= "" then
      header:print(3, 2, style.warning(fit(cache.list.notice, frame.width - 2)))
    end

    if #cache.items == 0 then
      draw_list(self, content)
    elseif frame.width >= wide then
      local list, details = content:cut_left(math.floor(frame.width * 0.42))
      local gutter
      gutter, details = details:cut_left(3)
      for y = 1, gutter.height do
        gutter:print(2, y, style.rule("│"))
      end
      draw_list(self, list)
      draw_details(self, details)
    else
      -- Give the list what it needs, up to 60% of the pane.
      -- Whole cards only, so no gap is left above the rule.
      local cards = math.max(1, math.floor((content.height * 0.6 + 1) / card_height))
      local list, details = content:cut_top(math.min(#cache.items, cards) * card_height - 1)
      local rule, _
      rule, details = details:cut_top(1)
      rule:print(1, 1, style.rule(("─"):rep(rule.width)))
      _, details = details:cut_left(2)
      draw_list(self, list)
      draw_details(self, details)
    end
    draw_status(self, footer)
  end,
}

require("review_files")
