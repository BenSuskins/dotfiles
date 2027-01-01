-- A whole block that shows a list, with details if the plugin has them. The
-- plugin says what to load and what each row holds. This module does the rest:
-- groups, selection, keys, mouse, refresh, saved lists, errors, help and layout.
--
-- list.block takes these fields. A done callback gets (value) or (nil, error).
--
--   name, title, description   as for rex.block_type
--   heading, noun, empty       the words at the top, "pull request", and the
--                              text for an empty list
--   groups                     in order, each { label, icon, style }. count is
--                              a word for the top line, and quiet dims the rows
--   group(item)                the position of the item's group
--   id(item)                   what identifies an item. Its url, if left out
--   row(item)                  { title, subtitle, alert, alert_style, time }.
--                              Rows with a subtitle take two lines
--   list(self, done)           loads { items, notice, updated_at }
--   saved(self, done)          optional, the same from the last run
--   details(self, item, done)  optional, sections as sdk.WriteJSON prints them
--   every                      optional, seconds between refreshes
--   status(self, frame)        optional, draws the second line of the top
--   progress(items)            optional, returns done, total and a label
--   column(item)               optional, returns { label, order, style } to let
--                              "v" show the items as a board. Items that are in
--                              no group appear on the board only
--   actions                    each { key, also, hint, help, run(self, item) }.
--                              label replaces the key in the help, and an
--                              action without help is left out there
--
-- An action that changed an item calls list.changed(self) to show it.

local look = require("rex_look")
local kit = require("rex_kit")
local board = require("rex_board")
local style, fit = look.style, look.fit

local list = {}

local details_delay = 0.3 -- Seconds the selection must rest before details load.
local wide = 110 -- Columns needed to place details beside the list.
local top_height = 3

local icons = { positive = "✓", warning = "◷", negative = "×", info = "◌", neutral = "·" }

-- For items that have a title and a url.
list.browser = {
  key = "o",
  hint = "browser",
  help = "open it in the browser",
  run = function(self, item) kit.open_url(self, item.url) end,
}
list.copy = {
  key = "c",
  hint = "copy",
  help = "copy its title and link",
  run = function(self, item)
    self:copy(item.title .. "\n" .. item.url)
    kit.say(self, "Copied title and link")
  end,
}

-- Asks the person to choose from options, each { label, detail, value }. done
-- gets the value and the key: enter, or tab if tab names a second way.
function list.pick(self, title, options, enter, tab, done)
  self.cache.picker = {
    title = title,
    options = options,
    filter = "",
    selected = 1,
    tab = tab,
    hints = { { "enter", enter }, tab and { "tab", tab } or { "↑ ↓", "choose" }, { "type", "to filter" }, { "esc", "cancel" } },
    done = done,
  }
end

-- State ----------------------------------------------------------------------

local function selected_item(self)
  return self.cache.items[self.cache.selected]
end

local function load_details(spec, self, item)
  local cache, id = self.cache, spec.id(item)
  local entry = cache.details[id]
  if entry and (entry.loading or not entry.stale) then
    return
  end
  -- A stale entry keeps its old sections on screen while it reloads.
  entry = entry or {}
  entry.loading, entry.stale = true, false
  cache.details[id] = entry
  spec.details(self, item, function(sections, err)
    entry.loading, entry.error, entry.lines = false, err, nil
    entry.sections = sections or entry.sections
    entry.stale = err ~= nil
  end)
end

local function select(spec, self, index)
  local cache = self.cache
  cache.selected = math.max(1, math.min(#cache.items, index))
  cache.scroll = 0
  local item = selected_item(self)
  local id = item and spec.id(item)
  self.state.selected = id
  if item and spec.details and not cache.columns then
    self:after(details_delay, function()
      local current = selected_item(self)
      if current and spec.id(current) == id then
        load_details(spec, self, current)
        self:redraw()
      end
    end)
  end
end

local function set_board(spec, self, loaded)
  local cache = self.cache
  cache.loaded = loaded
  cache.columns, cache.items = board.arrange(loaded.items, spec.column)
  cache.group_of = {}
  local index = 1
  for position, item in ipairs(cache.items) do
    cache.group_of[position] = spec.groups[spec.group(item)]
    if spec.id(item) == self.state.selected then
      index = position
    end
  end
  select(spec, self, index)
end

local function set_list(spec, self, loaded)
  local cache = self.cache
  cache.columns = nil
  if spec.column and self.state.board then
    return set_board(spec, self, loaded)
  end
  local ordered, rows, group_of, row_of, index = {}, {}, {}, {}, 1
  for position, group in ipairs(spec.groups) do
    local first = true
    for _, item in ipairs(loaded.items) do
      if spec.group(item) == position then
        ordered[#ordered + 1] = item
        group_of[#ordered] = group
        if spec.id(item) == self.state.selected then
          index = #ordered
        end
        local row = spec.row(item)
        if first then
          if #rows > 0 and rows[#rows].item then
            rows[#rows + 1] = {}
          end
          rows[#rows + 1], first = { heading = group.label }, false
        end
        rows[#rows + 1] = { item = #ordered, content = row, title = true }
        row_of[#ordered] = #rows
        if row.subtitle then
          rows[#rows + 1] = { item = #ordered, content = row }
          rows[#rows + 1] = {}
        end
      end
    end
  end
  if #rows > 0 and not rows[#rows].item then
    rows[#rows] = nil
  end
  cache.items, cache.loaded = ordered, loaded
  cache.rows, cache.row_of, cache.group_of = rows, row_of, group_of
  local kept = ordered[index] and spec.id(ordered[index]) == self.state.selected
  local scroll = kept and cache.scroll or 0
  select(spec, self, index)
  cache.scroll = scroll
end

local refresh
function refresh(spec, self)
  local cache = self.cache
  if cache.loading then
    return
  end
  cache.loading = true
  spec.list(self, function(loaded, err)
    cache.loading, cache.error = false, err
    if cache.changed then
      -- This list may be older than the change, so load another.
      cache.changed = false
      return refresh(spec, self)
    end
    if loaded then
      cache.fresh = true
      for _, entry in pairs(cache.details) do
        entry.stale = true
      end
      set_list(spec, self, loaded)
    end
  end)
end

-- Draws the items again after an action changed one, and then loads them.
function list.changed(self)
  local cache = self.cache
  cache.changed = cache.loading
  set_list(cache.spec, self, cache.loaded)
  refresh(cache.spec, self)
end

-- Drawing --------------------------------------------------------------------

-- Bodies come from other people, so this drops control characters.
local function wrap(text, room)
  local lines = {}
  for part in (text .. "\n"):gmatch("(.-)\r?\n") do
    part = part:gsub("\t", "  "):gsub("%c", "")
    for _, line in ipairs(part == "" and { "" } or rex.text.wrap(part, math.max(1, room))) do
      lines[#lines + 1] = line
    end
  end
  return lines
end

-- Each layout of sdk.Section adds its rows. A row is text with an optional
-- style, a path, or a part of a card.
local layouts = {}

local function add_text(rows, text, width, text_style)
  for _, line in ipairs(wrap(text, width)) do
    rows[#rows + 1] = { text = line, style = text_style }
  end
end

local function add_entry(rows, entry, width)
  local badge = entry.badge
  if not badge then
    return add_text(rows, entry.text, width)
  end
  local text = icons[badge.tone] .. " " .. badge.label .. (entry.text ~= "" and "  " .. entry.text or "")
  add_text(rows, text, width, style[badge.tone])
end

layouts[""] = function(rows, entries, width)
  for _, entry in ipairs(entries) do
    add_entry(rows, entry, width)
  end
end

-- The top already shows the badges.
function layouts.overview(rows, entries, width)
  for _, entry in ipairs(entries) do
    if entry.text ~= "" then
      add_text(rows, entry.text, width)
    end
  end
end

function layouts.checks(rows, entries, width)
  local passed = 0
  for _, entry in ipairs(entries) do
    if entry.badge and entry.badge.tone == "positive" then
      passed = passed + 1
    else
      add_entry(rows, entry, width)
    end
  end
  if passed > 0 then
    rows[#rows + 1] = { text = passed .. " passed", icon = icons.positive }
  end
end

function layouts.paths(rows, entries, width)
  for _, entry in ipairs(entries) do
    if entry.badge then
      add_entry(rows, entry, width)
    else
      for path in entry.text:gmatch("[^\n]+") do
        rows[#rows + 1] = { path = path:gsub("%c", "") }
      end
    end
  end
end

-- An entry without text or badge ends a message. A message of one entry has no
-- body, such as an approval or a failure to load, so it needs no card.
function layouts.discussion(rows, entries, width)
  width = math.min(76, width)
  local position = 1
  while entries[position] do
    local first, last = position, position
    local function ends(entry)
      return not entry or entry.text == "" and not entry.badge
    end
    while not ends(entries[last + 1]) do
      last = last + 1
    end
    local head = entries[first]
    if ends(head) then
      last = first - 1
    elseif first == last then
      add_entry(rows, head, width)
    else
      local title = head.text .. (head.badge and " · " .. head.badge.label or "")
      rows[#rows + 1] = { card = "top", width = width, text = title:gsub("%c", "") }
      for index = first + 1, last do
        for _, line in ipairs(wrap(entries[index].text, width - 4)) do
          rows[#rows + 1] = { card = "middle", width = width, text = line }
        end
      end
      rows[#rows + 1] = { card = "bottom", width = width }
    end
    position = last + 2
  end
end

-- All sections become one flat list of rows, wrapped once per width.
local function detail_rows(entry, width)
  if entry.lines and entry.width == width then
    return entry.lines
  end
  local rows = {}
  for _, section in ipairs(entry.sections) do
    if #rows > 0 then
      rows[#rows + 1] = { text = "" }
    end
    if section.layout ~= "overview" then
      add_text(rows, section.title, width, style.muted)
    end
    local add = layouts[section.layout] or layouts[""]
    add(rows, section.entries, width)
  end
  entry.lines, entry.width = rows, width
  return rows
end

local function draw_details(spec, self, frame)
  local cache, item = self.cache, selected_item(self)
  local top = 4
  cache.page = math.max(1, frame.height - top)
  if not item or frame.height <= top then
    return
  end
  local width, row = frame.width - 4, spec.row(item)
  frame:print(3, 1, style.heading(fit(row.title, width)))
  local x = frame:print(3, 2, style.muted(fit(row.subtitle or "", width))) + 3
  for _, badge in ipairs(item.badges or {}) do
    local text = icons[badge.tone] .. " " .. badge.label
    if x + rex.text.width(text) <= frame.width - 1 then
      x = frame:print(x, 2, style[badge.tone](text)) + 3
    end
  end
  look.rule(frame, 3)

  local entry = cache.details[spec.id(item)]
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
    local line = rows[y + cache.scroll]
    if not line then
      break
    elseif line.card then
      look.card(frame, 3, y + top, line.width, line.card, line.text)
    elseif line.path then
      look.path(frame, 3, y + top, line.path, width)
    elseif line.icon then
      frame:print(3, y + top, style.positive(line.icon), " ", style.muted(line.text))
    else
      frame:print(3, y + top, line.style and line.style(line.text) or line.text)
    end
  end
end

-- The alert and the time of a row, as far as they fit beside its text.
local function draw_notes(frame, y, x, row, group)
  local alert, time = row.alert or "", row.time or ""
  local room = frame.width - 1 - x
  if rex.text.width(alert .. time) + 7 > room then
    time = ""
  end
  if alert ~= "" and room > 6 then
    frame:print(x + 3, y, (row.alert_style or group.style)(fit(alert, room - 3)))
  end
  if time ~= "" then
    frame:print_right(y, style.muted(time), "  ")
  end
end

local function draw_row(frame, y, line, group, is_selected)
  local row = line.content
  if not line.title then
    local x = frame:print(5, y, style.muted(fit(row.subtitle, frame.width - 6)))
    return draw_notes(frame, y, x, row, group)
  end
  local alert = row.subtitle and "" or row.alert and row.alert .. "  " or ""
  local time = row.subtitle and "" or row.time or ""
  local notes = rex.text.width(alert .. time)
  local title = fit(row.title, frame.width - 6 - (notes > 0 and notes + 2 or 0))
  frame:print(3, y, group.style(group.icon), " ",
    is_selected and style.heading(title) or group.quiet and style.muted(title) or title)
  if notes > 0 then
    frame:print_right(y, (row.alert_style or group.style)(alert), style.muted(time), "  ")
  end
end

local function draw_list(self, frame)
  local cache = self.cache
  local rows, at = cache.rows, cache.row_of[cache.selected]
  -- Keep the selected item near the middle.
  local first = math.max(1, math.min(at - math.floor(frame.height / 2), #rows - frame.height + 1))
  cache.list_first = first
  local from, to
  for y = 1, math.min(frame.height, #rows - first + 1) do
    local line = rows[first + y - 1]
    if line.heading then
      if y < frame.height then -- A heading at the very end names nothing.
        frame:print(3, y, style.muted(fit(line.heading, frame.width - 4)))
      end
    elseif line.item then
      local is_selected = line.item == cache.selected
      if is_selected then
        from, to = from or y, y
      end
      draw_row(frame, y, line, cache.group_of[line.item], is_selected)
    end
  end
  if from then
    look.select(frame, from, to)
  end
end

local function draw_empty(spec, self, frame)
  local cache = self.cache
  local message, message_style = spec.empty, style.muted
  if cache.error then
    message, message_style = "× " .. cache.error .. "  (r to retry)", style.negative
  elseif not cache.fresh then
    message = "Loading " .. spec.noun .. "s…"
  end
  local lines = rex.text.wrap(message, math.max(1, frame.width - 4))
  for y = 1, math.min(#lines, frame.height) do
    frame:print(3, y, message_style(lines[y]))
  end
end

local function draw_header(spec, self, frame)
  local cache = self.cache
  frame:print(3, 1, style.heading(spec.heading))
  if spec.progress then
    if #cache.items > 0 and frame.width >= 32 then
      local done, total, label = spec.progress(cache.items)
      look.progress(frame, 1, done, total, frame.width >= 70 and 16 or frame.width >= 44 and 8 or 0, label)
    end
  elseif frame.width >= 40 then
    local updated = cache.loaded and cache.loaded.updated_at or ""
    local right = cache.loading and "refreshing…" or updated ~= "" and "updated " .. updated:sub(12, 16) or ""
    frame:print_right(1, style.muted(right), "  ")
  end

  local count = #cache.items
  local notice = cache.loaded and cache.loaded.notice or ""
  if cache.error and count > 0 then
    frame:print(3, 2, style.warning(fit("Refresh failed: " .. cache.error, frame.width - 4)))
  elseif notice ~= "" then
    frame:print(3, 2, style.warning(fit(notice, frame.width - 4)))
  elseif spec.status then
    spec.status(self, frame)
  elseif count > 0 then
    local x = frame:print(3, 2, style.muted(count .. " " .. spec.noun .. (count == 1 and "" or "s")))
    for _, group in ipairs(spec.groups) do
      local size = 0
      for index = 1, count do
        size = size + (cache.group_of[index] == group and 1 or 0)
      end
      local text = size .. " " .. (group.count or "")
      if group.count and size > 0 and x + rex.text.width(text) + 3 < frame.width then
        x = frame:print(x + 3, 2, group.style(text))
      end
    end
  end
end

-- The keys at the bottom, when nothing else is there.
local function usual_hints(spec, self)
  local cache = self.cache
  if #cache.items == 0 then
    return { { "r", "refresh" }, { "q", "close" } }
  end
  local hints = {}
  for _, action in ipairs(spec.actions) do
    hints[#hints + 1] = action.hint and { action.key, action.hint }
  end
  if spec.column then
    hints[#hints + 1] = { "v", cache.columns and "list" or "board" }
  end
  if not cache.columns then
    hints[#hints + 1] = spec.details and { "space", "scroll" } or { "r", "refresh" }
  end
  hints[#hints + 1] = { "?", "all keys" }
  return hints
end

local function draw_footer(self, frame, hints)
  local cache = self.cache
  if cache.picker then
    look.hints(frame, 1, cache.picker.hints, frame.height > 1 and 2 or 1)
  elseif cache.helping then
    look.hints(frame, 1, { { "any key", "back" } })
  elseif cache.feedback then
    frame:print(3, 1, cache.feedback.style(fit(cache.feedback.text, frame.width - 3)))
  else
    look.hints(frame, 1, hints, frame.height > 1 and 2 or 1)
  end
end

local function draw(spec, self, frame)
  local cache = self.cache
  if frame.width < 20 or frame.height < 8 then
    return
  end
  local header, body = frame:cut_top(top_height)
  -- A narrow pane gets a second row of keys, if the list can spare it.
  local hints = usual_hints(spec, self)
  local most = frame.height >= 20 and 2 or 1
  local content, footer = body:cut_bottom(1 + look.hint_height(hints, frame.width, most))
  local _
  _, footer = footer:cut_top(1)
  draw_header(spec, self, header)
  draw_footer(self, footer, hints)

  cache.list_width, cache.list_height = frame.width, content.height
  if cache.picker then
    board.draw_picker(cache.picker, content)
  elseif cache.helping then
    look.help(content, spec.help)
  elseif #cache.items == 0 then
    draw_empty(spec, self, content)
  elseif cache.columns then
    board.draw(self, content, spec.row)
  elseif not spec.details or content.height < 14 and frame.width < wide then
    -- There is no room for useful details, so the list gets the whole pane.
    draw_list(self, content)
  elseif frame.width >= wide then
    cache.list_width = math.floor(frame.width * 0.38)
    local left, divider, details
    left, details = content:cut_left(cache.list_width)
    divider, details = details:cut_left(1)
    look.divider(divider)
    draw_list(self, left)
    draw_details(spec, self, details)
  else
    -- Give the list what it needs, up to half of the pane.
    cache.list_height = math.min(#cache.rows, math.floor(content.height / 2))
    local above, gap, details
    above, details = content:cut_top(cache.list_height)
    gap, details = details:cut_top(2)
    look.rule(gap, 2)
    draw_list(self, above)
    draw_details(spec, self, details)
  end
end

-- Input ----------------------------------------------------------------------

local function build_keys(spec)
  local function scroll(direction)
    return function(self)
      self.cache.scroll = math.max(0, self.cache.scroll + direction * self.cache.page)
    end
  end
  local function sideways(by)
    return function(self)
      if self.cache.columns then
        select(spec, self, board.sideways(self.cache.columns, self.cache.selected, by))
      end
    end
  end
  local keys = {
    left = sideways(-1),
    right = sideways(1),
    up = function(self) select(spec, self, self.cache.selected - 1) end,
    down = function(self) select(spec, self, self.cache.selected + 1) end,
    home = function(self) select(spec, self, 1) end,
    ["end"] = function(self) select(spec, self, #self.cache.items) end,
    r = function(self) refresh(spec, self) end,
    ["?"] = function(self) self.cache.helping = true end,
    q = function(self) self:close() end,
    esc = function(self)
      if self.options.quick then
        self:close()
      end
    end,
  }
  spec.help = { { "↑ ↓", "choose " .. (spec.noun:match("^[aeiou]") and "an " or "a ") .. spec.noun } }
  local function help(key, text)
    spec.help[#spec.help + 1] = { key, text }
  end
  if spec.column then
    keys.v = function(self)
      self.state.board = not self.state.board
      if self.cache.loaded then
        set_list(spec, self, self.cache.loaded)
      end
    end
    help("v", "switch between the list and the board")
    help("← →", "change the column on the board")
  end
  if spec.details then
    keys.space, keys.b = scroll(1), scroll(-1)
    help("space b", "scroll the details")
  end
  help()
  for _, action in ipairs(spec.actions) do
    local function run(self)
      local item = selected_item(self)
      if item then
        action.run(self, item)
      end
    end
    keys[action.key] = run
    if action.also then
      keys[action.also] = run
    end
    if action.help then
      help(action.label or action.key, action.help)
    end
  end
  help()
  help("r", "refresh")
  help("q", "close")
  keys.k, keys.j = keys.up, keys.down
  keys.h, keys.l = keys.left, keys.right
  keys.pagedown, keys.pageup = keys.space, keys.b
  keys["shift+/"] = keys["?"] -- Its name before 1.1.0-preview.4.
  return keys
end

local function mouse(spec, self, event)
  local cache = self.cache
  if cache.helping or cache.picker or #cache.items == 0 then
    return
  end
  local y = event.y - top_height
  if cache.columns then
    local index = event.kind == "press" and board.card_at(self, event.x, y)
      or event.kind == "wheel" and board.below(cache.columns, cache.selected, event.dy > 0 and 1 or -1)
    if index then
      select(spec, self, index)
    end
    return
  elseif not cache.list_first then
    return
  end
  local in_list = event.x <= cache.list_width and y <= cache.list_height
  if event.kind == "wheel" then
    local by = event.dy > 0 and 1 or -1
    if in_list then
      select(spec, self, cache.selected + by)
    else
      cache.scroll = math.max(0, cache.scroll + by * 3)
    end
  elseif event.kind == "press" and in_list and y > 0 then
    local row = cache.rows[cache.list_first + y - 1]
    if row and row.item then
      select(spec, self, row.item)
    end
  end
end

-- Declares the block. See the top of this file for the fields.
function list.block(spec)
  spec.id = spec.id or function(item) return item.url end
  local keys, open = build_keys(spec), {}

  rex.block_type {
    name = spec.name,
    title = spec.title,
    description = spec.description,

    -- create also runs when Rex restores the block or reloads this file.
    create = function(self)
      local cache = self.cache
      cache.spec = spec
      cache.items, cache.details = {}, {}
      cache.selected, cache.scroll, cache.page = 1, 0, 1
      open[self.id] = self
      if spec.saved then
        spec.saved(self, function(loaded)
          -- The live list wins if it arrived first.
          if loaded and not cache.fresh and #loaded.items > 0 then
            set_list(spec, self, loaded)
          end
        end)
      end
      refresh(spec, self)
    end,

    close = function(self)
      self.cache.closed = true
      open[self.id] = nil
    end,

    key = function(self, event)
      local cache = self.cache
      if cache.picker then
        cache.feedback = nil
        board.picker_key(self, event.key)
      elseif cache.helping then
        cache.helping = false
      elseif keys[event.key] then
        cache.feedback = nil
        keys[event.key](self)
      end
      if not cache.closed then
        self:redraw()
      end
    end,

    on = { mouse = function(self, event) mouse(spec, self, event) end },
    draw = function(self, frame) draw(spec, self, frame) end,
  }

  if spec.every then
    rex.every(spec.every, function()
      for _, self in pairs(open) do
        refresh(spec, self)
      end
    end)
  end
end

return list
