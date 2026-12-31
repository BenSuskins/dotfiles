-- "Pull requests to review" as a Rex custom block. Rex 1.1.0 or later.
--
-- The block only draws and handles keys. rex-prs fetches the data as JSON; its
-- path arrives in rex.settings.command from the rex.plugin entry in init.lua.

local look = require("rex_look")
local shared = require("rex_prs_shared")
local style, run, fetch, fit = shared.style, shared.run, shared.fetch, shared.fit
local open_command = rex.settings.open_command or { "/usr/bin/open" }

local details_delay = 0.3 -- Seconds the selection must rest before details load.
local wide = 110 -- Columns needed to place details beside the list.

local icons = { positive = "✓", warning = "◷", negative = "×", info = "◌", neutral = "·" }

-- Groups are ordered by what the reviewer can act on first.
local groups = {
  { label = "Ready to review", icon = "●", style = style.positive },
  { label = "Waiting for CI", icon = "◷", style = style.warning },
  { label = "CI failing", icon = "×", style = style.negative },
  { label = "Drafts", icon = "○", style = style.muted },
}

local help = {
  { "↑ ↓", "choose a pull request" },
  { "space b", "scroll the details" },
  {},
  { "enter", "review all its files" },
  { "o", "open it in the browser" },
  { "c", "copy its title and link" },
  {},
  { "r", "refresh" },
  { "q", "close" },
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
  cache.rows, cache.row_of = {}, {}
  for position, item in ipairs(ordered) do
    if position == 1 or ordered[position - 1].group ~= item.group then
      table.insert(cache.rows, { heading = groups[item.group].label })
    end
    cache.row_of[position] = #cache.rows + 1
    table.insert(cache.rows, { item = position, title = true })
    table.insert(cache.rows, { item = position })
    table.insert(cache.rows, {})
  end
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

-- "team/service#42 · updated Dec 6, 19:42" becomes "service #42" and the date.
local function reference_of(item)
  local repository, number = item.subtitle:match("([^/%s]+)#(%d+)")
  local updated = item.subtitle:match("updated (.+)$")
  return repository and repository .. " #" .. number or item.subtitle, updated
end

-- Details become a flat list of rows, wrapped once per width. A row is text with
-- an optional style, a path, or a part of a comment card.
local function detail_rows(entry, width)
  if entry.lines and entry.width == width then
    return entry.lines
  end
  local rows = {}
  local card_width = math.min(76, width)
  local function wrap(text, room)
    local lines = {}
    for part in (text .. "\n"):gmatch("(.-)\r?\n") do
      -- Bodies come from GitHub, so drop control characters.
      part = part:gsub("\t", "  "):gsub("%c", "")
      for _, line in ipairs(part == "" and { "" } or rex.text.wrap(part, math.max(1, room))) do
        lines[#lines + 1] = line
      end
    end
    return lines
  end
  local function add(text, text_style)
    for _, line in ipairs(wrap(text, width)) do
      rows[#rows + 1] = { text = line, style = text_style }
    end
  end
  local function heading(text)
    if #rows > 0 then
      add("")
    end
    add(text, style.muted)
  end
  local function add_badge(item)
    local badge = item.badge
    add(icons[badge.tone] .. " " .. badge.label .. (item.text ~= "" and "  " .. item.text or ""), style[badge.tone])
  end

  for _, section in ipairs(entry.sections) do
    if section.title == "Overview" then
      -- The header already shows the state and review badges.
      for _, item in ipairs(section.entries) do
        if item.text ~= "" then
          add(item.text)
        end
      end
    elseif section.title == "CI checks" then
      local passed = 0
      heading(section.title)
      for _, item in ipairs(section.entries) do
        if item.badge and item.badge.tone == "positive" then
          passed = passed + 1
        elseif item.badge then
          add_badge(item)
        end
      end
      if passed > 0 then
        rows[#rows + 1] = { text = passed .. " passed", icon = icons.positive }
      end
    elseif section.title == "Changed files" then
      heading(section.title)
      for _, item in ipairs(section.entries) do
        if item.badge then
          add_badge(item)
        end
        for path in item.text:gmatch("[^\n]+") do
          rows[#rows + 1] = { path = path:gsub("%c", "") }
        end
      end
    else
      -- In a discussion, each comment opens with its author, then a blank entry
      -- ends it. A badge there is the reviewer's decision.
      heading(section.title)
      local open = false
      local function close()
        if open then
          rows[#rows + 1], open = { card = "bottom", width = card_width }, false
        end
      end
      for position, item in ipairs(section.entries) do
        local next_item = section.entries[position + 1]
        local has_body = next_item and next_item.text ~= ""
        if item.text == "" and not item.badge then
          close()
        elseif item.badge and (item.text == "" or not open and not has_body) then
          add_badge(item)
        elseif not open and not (item.badge and item.badge.tone == "negative" and item.badge.label:match("^Could not")) then
          local title = item.badge and item.text .. " · " .. item.badge.label or item.text
          rows[#rows + 1], open = { card = "top", width = card_width, text = title:gsub("%c", "") }, true
        elseif open then
          for _, line in ipairs(wrap(item.text, card_width - 4)) do
            rows[#rows + 1] = { card = "middle", width = card_width, text = line }
          end
        else
          add_badge(item)
        end
      end
      close()
    end
  end
  entry.lines, entry.width = rows, width
  return rows
end

local function draw_details(self, frame)
  local cache, item = self.cache, selected_item(self)
  local top = 4
  cache.page = math.max(1, frame.height - top)
  if not item or frame.height <= top then
    return
  end
  local width = frame.width - 4
  frame:print(3, 1, style.heading(fit(item.title, width)))
  local reference = reference_of(item)
  local x = frame:print(3, 2, style.muted(fit(reference, width))) + 3
  for _, badge in ipairs(item.badges) do
    local text = icons[badge.tone] .. " " .. badge.label
    if x + rex.text.width(text) <= frame.width - 1 then
      x = frame:print(x, 2, style[badge.tone](text)) + 3
    end
  end
  look.rule(frame, 3)

  local entry = cache.details[item.url]
  if entry and entry.error and not entry.loading then
    frame:print(3, 4, style.negative(fit("× " .. entry.error, width)))
  end
  if not entry or entry.loading and not entry.sections then
    frame:print(3, 5, style.muted(fit("Loading details…", width)))
    return
  elseif not entry.sections then
    return
  end
  local rows = detail_rows(entry, width)
  cache.scroll = math.max(0, math.min(cache.scroll, #rows - cache.page))
  for y = 1, cache.page do
    local row = rows[y + cache.scroll]
    if not row then
      break
    elseif row.card then
      look.card(frame, 3, y + top, row.width, row.card, row.text)
    elseif row.path then
      look.path(frame, 3, y + top, row.path, width)
    elseif row.icon then
      frame:print(3, y + top, style.positive(row.icon), " ", style.muted(row.text))
    else
      frame:print(3, y + top, row.style and row.style(row.text) or row.text)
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

  local rows, at = cache.rows, cache.row_of[cache.selected]
  -- The last row is a gap, so it can stay out of view.
  local first = math.max(1, math.min(at - math.floor(frame.height / 2), #rows - frame.height))
  cache.list_first = first
  local selected
  for y = 1, math.min(frame.height, #rows - first + 1) do
    local row = rows[first + y - 1]
    local item = row.item and cache.items[row.item]
    if row.heading then
      frame:print(3, y, style.muted(fit(row.heading, frame.width - 4)))
    elseif item then
      local is_selected = row.item == cache.selected
      if is_selected then
        selected = selected or { y, y }
        selected[2] = y
      end
      if row.title then
        local group = groups[item.group]
        local title = fit(item.title, frame.width - 6)
        frame:print(3, y, group.style(group.icon), " ", is_selected and style.heading(title) or title)
      else
        local reference, updated = reference_of(item)
        reference = fit(reference, frame.width - 6)
        frame:print(5, y, style.muted(reference))
        if updated and rex.text.width(reference .. updated) + 9 <= frame.width then
          frame:print_right(y, style.muted(updated), "  ")
        end
      end
    end
  end
  if selected then
    look.select(frame, selected[1], selected[2])
  end
end

local function draw_footer(self, frame)
  local cache = self.cache
  if cache.helping then
    look.hints(frame, 1, { { "any key", "back" } })
  elseif cache.feedback then
    frame:print(3, 1, style.positive(fit(cache.feedback, frame.width - 3)))
  elseif #cache.items == 0 then
    look.hints(frame, 1, { { "r", "refresh" }, { "q", "close" } })
  else
    look.hints(frame, 1, {
      { "enter", "review files" }, { "o", "browser" }, { "c", "copy" }, { "space", "scroll" }, { "?", "all keys" },
    })
  end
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
  ["?"] = function(self) self.cache.helping = true end,
  q = function(self) self:close() end,
}
keys.k, keys.j = keys.up, keys.down
keys.pagedown, keys.pageup = keys.space, keys.b
keys["shift+/"] = keys["?"] -- Its name before 1.1.0-preview.4.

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
    if self.cache.helping then
      self.cache.helping = false
      self:redraw()
    elseif action then
      self.cache.feedback = nil
      action(self)
      if not self.cache.closed then
        self:redraw()
      end
    end
  end,

  on = {
    mouse = function(self, event)
      local cache = self.cache
      if cache.helping or #cache.items == 0 or not cache.list_first then
        return
      elseif event.kind == "wheel" then
        local by = event.dy > 0 and 1 or -1
        if event.x > cache.list_width or event.y > cache.list_bottom then
          cache.scroll = math.max(0, cache.scroll + by * 3)
        else
          select(self, cache.selected + by)
        end
      elseif event.kind == "press" and event.x <= cache.list_width and event.y > 3 and event.y <= cache.list_bottom then
        local row = cache.rows[cache.list_first + event.y - 4]
        if row and row.item then
          select(self, row.item)
        end
      end
    end,
  },

  draw = function(self, frame)
    local cache = self.cache
    if frame.width < 20 or frame.height < 8 then
      return
    end
    local header, body = frame:cut_top(3)
    local content, footer = body:cut_bottom(2)
    local _
    _, footer = footer:cut_top(1)

    header:print(3, 1, style.heading("To review"))
    local right = cache.loading and "refreshing…"
      or cache.list and cache.list.updated_at ~= "" and "updated " .. cache.list.updated_at:sub(12, 16)
      or ""
    if frame.width >= 40 then
      header:print_right(1, style.muted(right), "  ")
    end
    local count, ready = #cache.items, 0
    for _, item in ipairs(cache.items) do
      ready = ready + (item.group == 1 and 1 or 0)
    end
    if cache.error and count > 0 then
      header:print(3, 2, style.warning(fit("Refresh failed: " .. cache.error, frame.width - 4)))
    elseif cache.list and cache.list.notice ~= "" then
      header:print(3, 2, style.warning(fit(cache.list.notice, frame.width - 4)))
    elseif count > 0 then
      local total = count == 1 and "1 pull request" or count .. " pull requests"
      header:print(3, 2, style.muted(total .. "   "), ready > 0 and style.positive(ready .. " ready") or "")
    end

    if cache.helping then
      look.help(content, help)
    elseif count == 0 then
      draw_list(self, content)
    elseif frame.width >= wide then
      cache.list_width, cache.list_bottom = math.floor(frame.width * 0.38), 3 + content.height
      local list, divider, details
      list, details = content:cut_left(cache.list_width)
      divider, details = details:cut_left(1)
      look.divider(divider)
      draw_list(self, list)
      draw_details(self, details)
    elseif content.height < 14 then
      -- There is no room for useful details, so the list gets the whole pane.
      cache.list_width, cache.list_bottom = frame.width, 3 + content.height
      draw_list(self, content)
    else
      -- Give the list what it needs, up to half of the pane.
      local height = math.min(#cache.rows - 1, math.floor(content.height / 2))
      cache.list_width, cache.list_bottom = frame.width, 3 + height
      local list, gap, details
      list, details = content:cut_top(height)
      gap, details = details:cut_top(2)
      look.rule(gap, 2)
      draw_list(self, list)
      draw_details(self, details)
    end
    draw_footer(self, footer)
  end,
}

require("review_files")
