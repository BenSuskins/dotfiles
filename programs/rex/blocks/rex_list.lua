-- A whole block that shows a list of cards, with details if the plugin has them.
-- The plugin says what to load and what each card holds. This module does the
-- rest: groups, selection, ticks, keys, mouse, refresh, saved lists, errors,
-- help, new ideas and layout.
--
-- list.block takes these fields. A done callback gets (value) or (nil, error).
--
--   name, title, description   as for rex.block_type
--   heading, noun, empty       the words at the top, "pull request", and the
--                              text for an empty list
--   groups                     in order, each { label, tone, icon }. The tone is
--                              a name in look.tones. count is a word for the top
--                              line, which shows only the warning and negative
--                              groups, and one the same for a single item. quiet
--                              dims the cards, and fold puts them behind one
--                              line until "z"
--   group(item)                the position of the item's group
--   ordered                    keeps the order of the items. Folded groups still
--                              go last
--   id(item)                   what identifies an item. Its url, if left out
--   row(item)                  { title, subtitle, alert, alert_tone, time,
--                              result }. tone and icon replace those of the
--                              group, and card is a shorter subtitle for the
--                              board. See rex_cards.lua
--   list(self, done)           loads { items, notice, updated_at }. An answer
--                              without list or error changes nothing
--   saved(self, done)          optional, the same from the last run
--   details(self, item, done)  optional, sections as sdk.WriteJSON prints them
--   every                      optional, seconds between refreshes
--   idle(self)                 optional, true to refresh only every fifth time
--   problem(self)              optional, why the block cannot work
--   place(self)                optional, a word beside the heading
--   progress(items)            optional, returns done, total and a label
--   column(item)               optional, returns { label, order } to let "v"
--                              show the items as a board. Items that are in no
--                              group appear on the board only
--   ticked(item), tick(self, item)   optional, if the plugin keeps the ticks
--   add(self, text)            optional, saves a new idea. Without it, "i" saves
--                              to the ideas of a repository
--   actions                    each { key, also, hint, help, run(self, item) }.
--                              label replaces the key in the help, and an
--                              action without help is left out there. always
--                              runs it without an item too.
--                              button(item) returns a label and a tone to put
--                              the action on the selected card, or nothing if
--                              it makes no sense there. applies(item) says the
--                              same for an action without a button.
--                              many(self, items) makes ticks possible, and takes
--                              the ticked items. send is its label then
--
-- An action that changed an item calls list.changed(self) to show it.

local look = require("rex_look")
local kit = require("rex_kit")
local board = require("rex_board")
local cards = require("rex_cards")
local style, fit = look.style, look.fit

local list = {}

local details_delay = 0.3 -- Seconds the selection must rest before details load.
local wide = 110 -- Columns needed to place details beside the list.
local top_height = 3

local icons = { positive = "✓", warning = "◷", negative = "×", info = "◌", neutral = "·" }
local feedback_icons = { [style.positive] = "✓ ", [style.negative] = "× ", [style.warning] = "● " }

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

-- Asks the person to choose from options, each { label, value }. enter names what
-- the key does, and done gets the value.
function list.pick(self, title, options, enter, done)
  self.cache.picker = {
    title = title,
    options = options,
    filter = "",
    selected = 1,
    hints = { { "enter", enter }, { "↑ ↓", "choose" }, { "type", "to filter" }, { "esc", "cancel" } },
    done = done,
  }
end

-- Asks the person for a line of text. input holds:
--
--   title, text    the words on the box, and the text to start with
--   place()        optional, a word at the right, such as where it goes
--   hint           what enter does
--   tab, tab_hint  optional, what tab does
--   save(text)     gets the text, unless it is empty
function list.ask(self, input)
  input.field = rex.tui.field { text = input.text or "" }
  self.cache.input = input
end

-- New ideas ------------------------------------------------------------------

-- The repository that a new idea is for: the one of the block, or else the last
-- one that the person chose.
local function idea_folder(self)
  local path = self.options.cwd or self.state.idea_folder
  return path and { path = path, name = path:match("([^/]+)/*$") or path }
end

local function choose_idea_folder(self, done)
  local command = kit.argv(rex.settings.ideas, { "--json=folders" })
  kit.json(self, command, function(folders, err)
    if not folders then
      return kit.fail(self, "Could not list the repositories", err)
    end
    local options = {}
    for index, folder in ipairs(folders) do
      options[index] = { label = folder.name, value = folder }
    end
    list.pick(self, "Which repository is the idea for?", options, "choose", function(folder)
      self.state.idea_folder = folder.path
      done()
    end)
  end)
end

local ask_idea

local function save_idea(self, text)
  local folder = idea_folder(self)
  if not folder then
    return choose_idea_folder(self, function() save_idea(self, text) end)
  end
  local command = kit.argv(rex.settings.ideas, { "--json=add", "--folder=" .. folder.path, "--text=" .. text })
  kit.json(self, command, function(saved, err)
    if saved then
      kit.say(self, "Saved to the ideas of " .. folder.name)
    else
      kit.fail(self, "Could not save the idea", err)
      ask_idea(self, text) -- Nobody should have to type it again.
    end
  end, { keep = true })
end

function ask_idea(self, text)
  local own = self.cache.spec.add
  list.ask(self, {
    title = "New idea",
    text = text,
    hint = "save",
    place = function()
      local folder = idea_folder(self)
      return folder and "→ " .. folder.name or ""
    end,
    save = function(written) (own or save_idea)(self, written) end,
    tab_hint = not self.options.cwd and "repository" or nil,
    tab = not self.options.cwd and function(written)
      choose_idea_folder(self, function() ask_idea(self, written) end)
    end or nil,
  })
end

-- State ----------------------------------------------------------------------

local function selected_item(self)
  return self.cache.items[self.cache.selected]
end

local function is_ticked(spec, self, item)
  if spec.ticked then
    return spec.ticked(item)
  end
  return self.cache.ticked[spec.id(item)] == true
end

local function ticked_items(spec, self)
  local found = {}
  for _, item in ipairs(spec.many and self.cache.items or {}) do
    if is_ticked(spec, self, item) then
      found[#found + 1] = item
    end
  end
  return found
end

local function toggle(spec, self, item)
  if spec.tick then
    return spec.tick(self, item)
  end
  local id = spec.id(item)
  self.cache.ticked[id] = not self.cache.ticked[id] or nil
end

-- Forgets the ticks, once their items are on their way.
function list.untick(self)
  self.cache.ticked = {}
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

-- The items in order, and a line for each group that is folded.
local function set_list(spec, self, loaded)
  local cache = self.cache
  cache.columns = nil
  cache.counts = {}
  for _, item in ipairs(loaded.items) do
    local position = spec.group(item)
    if position then
      cache.counts[position] = (cache.counts[position] or 0) + 1
    end
  end
  if spec.column and self.state.board then
    return set_board(spec, self, loaded)
  end
  local ordered, entries, group_of, index = {}, {}, {}, 1
  local function add(item, group)
    ordered[#ordered + 1] = item
    group_of[#ordered] = group
    entries[#entries + 1] = { item = #ordered }
    if spec.id(item) == self.state.selected then
      index = #ordered
    end
  end
  if spec.ordered then
    for _, item in ipairs(loaded.items) do
      local group = spec.groups[spec.group(item)]
      if not group.fold then
        add(item, group)
      end
    end
  end
  for position, group in ipairs(spec.groups) do
    if group.fold and cache.counts[position] then
      local tone = look.tones[group.tone]
      entries[#entries + 1] = { fold = {
        tone = group.tone,
        icon = group.icon or tone.icon,
        text = cache.counts[position] .. " " .. group.label:lower(),
        hint = self.state.unfolded and "z hide" or "z show",
      } }
    end
    if group.fold and self.state.unfolded or not group.fold and not spec.ordered then
      for _, item in ipairs(loaded.items) do
        if spec.group(item) == position then
          add(item, group)
        end
      end
    end
  end
  local there, kept = {}, {}
  for _, item in ipairs(loaded.items) do
    there[spec.id(item)] = true
  end
  for id in pairs(cache.ticked) do
    kept[id] = there[id]
  end
  cache.ticked = kept
  cache.items, cache.loaded = ordered, loaded
  cache.entries, cache.group_of = entries, group_of
  local same = ordered[index] and spec.id(ordered[index]) == self.state.selected
  local scroll = same and cache.scroll or 0
  -- When the selected item goes, the next one takes its place.
  select(spec, self, same and index or math.min(cache.selected, math.max(1, #ordered)))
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

-- Shows a list that the plugin loaded or changed itself.
function list.show(self, loaded)
  self.cache.fresh, self.cache.error = true, nil
  set_list(self.cache.spec, self, loaded)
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

-- Below the list, the selected card already says what the heading would.
local function draw_details(spec, self, frame, below)
  local cache, item = self.cache, selected_item(self)
  local top = below and 0 or 4
  cache.page = math.max(1, frame.height - top)
  if not item or frame.height <= top then
    return
  end
  local width, row = frame.width - 4, spec.row(item)
  if not below then
    frame:print(3, 1, style.heading(fit(row.title, width)))
    local x = frame:print(3, 2, style.muted(fit(row.subtitle or "", width))) + 3
    for _, badge in ipairs(item.badges or {}) do
      local text = icons[badge.tone] .. " " .. badge.label
      if x + rex.text.width(text) <= frame.width - 1 then
        x = frame:print(x, 2, style[badge.tone](text)) + 3
      end
    end
    look.rule(frame, 3)
  end

  local entry = cache.details[spec.id(item)]
  if entry and entry.error and not entry.loading then
    frame:print(3, math.max(1, top), style.negative(fit("× " .. entry.error, width)))
  end
  if not entry or entry.loading and not entry.sections then
    frame:print(3, top + 1, style.muted(fit("Loading details…", width)))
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

-- The cards of the list.
local function make_card(spec, self, index, on_board)
  local item, group = self.cache.items[index], self.cache.group_of[index] or { tone = "neutral" }
  local row = spec.row(item)
  local alert_tone = row.alert_tone or group.tone
  return {
    title = row.title,
    subtitle = on_board and row.card or row.subtitle,
    tone = row.tone or group.tone,
    icon = row.icon or not row.tone and group.icon or nil,
    chip = (row.alert or "") ~= "" and { row.alert, alert_tone } or nil,
    time = row.time,
    result = row.result,
    quiet = group.quiet,
    ticked = is_ticked(spec, self, item),
    selected = index == self.cache.selected,
  }
end

-- The actions on the selected card. The first one is the main one.
local function buttons_of(spec, item)
  local buttons = {}
  for _, action in ipairs(spec.actions) do
    local label, tone
    if action.button then
      label, tone = action.button(item)
    end
    if label then
      buttons[#buttons + 1] = { key = action.key, label = label, tone = tone or #buttons == 0 and "info" or nil }
    end
  end
  return buttons
end

local function send_choices(spec)
  local choices = {}
  for _, action in ipairs(spec.actions) do
    if action.many then
      choices[#choices + 1] = { key = action.key, label = action.send, tone = #choices == 0 and "info" or nil }
    end
  end
  return choices
end

-- Buttons are only on the card while nothing is ticked.
local function make_entries(spec, self)
  local cache = self.cache
  for _, entry in ipairs(cache.entries) do
    if entry.item then
      entry.card = make_card(spec, self, entry.item)
      if entry.card.selected and not cache.sending and not cache.input then
        entry.card.buttons = buttons_of(spec, cache.items[entry.item])
      end
    end
  end
  return cache.entries
end

local function draw_list(self, frame, entries)
  local cache = self.cache
  cache.rows, cache.card_buttons = cards.draw_list(frame, entries)
  cache.list_bottom = frame.height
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
  local all = cache.loaded and cache.loaded.items or {}
  local x = frame:print(3, 1, style.heading(spec.heading))
  local place = spec.place and spec.place(self)
  if place then
    x = frame:print(x + 2, 1, style.muted(fit(place, math.max(0, frame.width - x - 20))))
  end
  if #cache.sending_items > 0 then
    frame:print_right(1, look.paint(" " .. #cache.sending_items .. " ticked ", look.color.on_neon, look.color.cyan, true), "  ")
  elseif spec.progress then
    if #all > 0 and frame.width >= 32 then
      local done, total, label = spec.progress(all)
      look.progress(frame, 1, done, total, frame.width >= 70 and 16 or frame.width >= 44 and 8 or 0, label)
    end
  elseif frame.width >= 40 then
    local updated = cache.loaded and cache.loaded.updated_at or ""
    frame:print_right(1, style.faint(cache.loading and "refreshing…" or updated:sub(12, 16)), "  ")
  end

  local notice = cache.loaded and cache.loaded.notice or ""
  if cache.error and #all > 0 then
    frame:print(3, 2, style.warning(fit("● Refresh failed: " .. cache.error, frame.width - 4)))
  elseif notice ~= "" then
    frame:print(3, 2, style.warning(fit("● " .. notice, frame.width - 4)))
  else
    -- How many need the person. The cards show the rest.
    x = 3
    for position, group in ipairs(spec.groups) do
      local size, tone = cache.counts[position], look.tones[group.tone]
      local urgent = group.tone == "warning" or group.tone == "negative"
      local text = size and urgent and (group.icon or tone.icon) .. " " .. size .. " " .. (size == 1 and group.one or group.count or group.label:lower())
      if text and not group.fold and x + rex.text.width(text) <= frame.width - 1 then
        x = frame:print(x, 2, look.paint(text, tone.color)) + 3
      end
    end
  end
end

-- The keys at the bottom. While the selected card shows its buttons, its other
-- actions are only in the help.
local function usual_hints(spec, self, shown)
  local cache = self.cache
  if cache.sending then
    return { { "space", "tick" }, { "?", "all keys" } }
  end
  local hints = {}
  local item = selected_item(self)
  local none = not item
  for _, action in ipairs(spec.actions) do
    local applies = item and (not action.button or action.button(item)) and (not action.applies or action.applies(item))
    local is_shown = shown[action.key] or next(shown) and action.key ~= "enter" and not action.many
    if action.hint and not is_shown and applies then
      hints[#hints + 1] = { action.key, action.hint }
    end
  end
  if spec.many and not none then
    hints[#hints + 1] = { "space", "tick" }
  end
  if spec.add or rex.settings.ideas then
    hints[#hints + 1] = { "i", "add idea" }
  end
  if spec.column and not none then
    hints[#hints + 1] = { "v", cache.columns and "list" or "board" }
  end
  if none then
    hints[#hints + 1] = { "r", "refresh" }
  end
  hints[#hints + 1] = none and { "q", "close" } or { "?", "all keys" }
  return hints
end

local function draw_input(self, frame)
  local input = self.cache.input
  local width = frame.width - 4
  look.card(frame, 3, 1, width, "top", input.title, true)
  look.card(frame, 3, 2, width, "middle", "", true)
  look.card(frame, 3, 3, width, "bottom", nil, true)
  local place = input.place and input.place() or ""
  local room = math.floor(width / 3)
  place = fit(place, room)
  local right = rex.text.width(place)
  frame:print(3 + width - 2 - right, 2, style.muted(place))
  local _, field = frame:row(2):cut_left(4)
  field = field:cut_right(right > 0 and right + 5 or 4)
  field:field(input.field)
end

-- Moves hits from a part of the frame to the whole one.
local function keep_hits(self, hits, top, left)
  for _, hit in ipairs(hits) do
    self.cache.buttons[#self.cache.buttons + 1] = {
      from = hit.from + left, to = hit.to + left, top = hit.top + top, bottom = hit.bottom + top, key = hit.key,
    }
  end
end

local function draw(spec, self, frame)
  local cache = self.cache
  if frame.width < 20 or frame.height < 8 then
    return
  end
  cache.buttons, cache.rows, cache.card_buttons, cache.list_width = {}, nil, {}, frame.width
  cache.sending_items = ticked_items(spec, self)
  cache.sending = #cache.sending_items > 0
  local header, body = frame:cut_top(top_height)
  local plain = cache.picker or cache.helping or cache.input
  local item = selected_item(self)

  -- What the buttons show does not need a hint too.
  local is_wide = spec.details and frame.width >= wide
  local list_width = is_wide and math.floor(frame.width * 0.38) or frame.width
  local shown, choices = {}, {}
  if cache.sending then
    choices = send_choices(spec)
  end
  local on_card = item and not cache.sending and not cache.columns and buttons_of(spec, item) or {}
  for _, pill in ipairs(cards.pills(cache.sending and choices or on_card, cards.pill_room(list_width - 4))) do
    shown[pill.key] = true
  end

  local hints = usual_hints(spec, self, shown)
  if cache.picker then
    hints = cache.picker.hints
  elseif cache.helping then
    hints = { { "any key", "back" } }
  elseif cache.input then
    local input = cache.input
    hints = { { "enter", input.hint }, input.tab and { "tab", input.tab_hint } or nil }
    hints[#hints + 1] = { "esc", "cancel" }
  end
  -- A narrow pane gets a second row of keys, if the list can spare it.
  local most = frame.height >= 20 and 2 or 1
  local hint_rows = look.hint_height(hints, frame.width, most)
  local extra = cache.input and 4 or cache.sending and not plain and cards.send_height(choices, frame.width, frame.height) or 0
  local content, footer = body:cut_bottom(1 + extra + hint_rows)
  local _
  _, footer = footer:cut_top(1)
  draw_header(spec, self, header)
  local footer_top = frame.height - extra - hint_rows
  if extra > 0 then
    local above
    above, footer = footer:cut_top(extra)
    if cache.input then
      draw_input(self, above)
    else
      above = above:cut_top(extra == 5 and 5 or 2)
      keep_hits(self, cards.draw_send(above, "Send " .. #cache.sending_items .. " ticked to", choices), footer_top, 0)
    end
  end
  if cache.feedback and not plain then
    local feedback = cache.feedback
    local text = (feedback_icons[feedback.style] or "") .. feedback.text
    for y, line in ipairs(rex.text.wrap(text, frame.width - 4)) do
      if y <= footer.height then
        frame:print(3, frame.height - footer.height + y, feedback.style(line))
      end
    end
  else
    look.hints(footer, 1, hints, most)
  end

  if cache.picker then
    board.draw_picker(cache.picker, content)
  elseif cache.helping then
    look.help(content, spec.help)
  elseif cache.columns and #cache.items > 0 then
    board.draw(self, content, function(index) return make_card(spec, self, index, true) end)
  elseif cache.columns or #(cache.entries or {}) == 0 then
    draw_empty(spec, self, content)
  else
    local entries = make_entries(spec, self)
    if is_wide then
      cache.list_width = list_width
      local left, divider, details
      left, details = content:cut_left(cache.list_width)
      divider, details = details:cut_left(1)
      look.divider(divider)
      draw_list(self, left, entries)
      draw_details(spec, self, details)
    elseif not spec.details or content.height < 24 then
      -- There is no room for useful details, so the list gets the whole pane.
      draw_list(self, content, entries)
    else
      -- Give the list what it needs, up to 70% of the pane.
      local height = cards.list_height(entries, content.width, math.floor(content.height * 0.7))
      local above, gap, details
      above, details = content:cut_top(height)
      gap, details = details:cut_top(2)
      look.rule(gap, 2)
      draw_list(self, above, entries)
      draw_details(spec, self, details, true)
    end
    keep_hits(self, cache.card_buttons, top_height, 0)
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
    i = function(self)
      if spec.add or rex.settings.ideas then
        ask_idea(self)
      end
    end,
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
    keys.f, keys.b = scroll(1), scroll(-1)
    help("f b", "scroll the details")
  end
  for _, group in ipairs(spec.groups) do
    if group.fold and not keys.z then
      keys.z = function(self)
        self.state.unfolded = not self.state.unfolded
        if self.cache.loaded then
          set_list(spec, self, self.cache.loaded)
        end
      end
      help("z", "show or hide finished work")
    end
  end
  if spec.many then
    keys.space = function(self)
      local item = selected_item(self)
      if item then
        toggle(spec, self, item)
      end
    end
    keys[" "] = keys.space -- Its name in some versions of Rex.
    help("space", "tick it, to send several together")
  end
  if spec.add or rex.settings.ideas then
    help("i", "write down an idea")
  end
  help()
  for _, action in ipairs(spec.actions) do
    local function run(self)
      local item, chosen = selected_item(self), action.many and ticked_items(spec, self) or {}
      if #chosen > 0 then
        action.many(self, chosen)
      elseif item or action.always then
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
  keys.pagedown, keys.pageup = keys.f, keys.b
  keys["shift+/"] = keys["?"] -- Its name before 1.1.0-preview.4.
  return keys
end

local function mouse(spec, self, event)
  local cache = self.cache
  if cache.helping or cache.picker or cache.input then
    return
  end
  if event.kind == "press" then
    for _, button in ipairs(cache.buttons or {}) do
      if event.x >= button.from and event.x <= button.to and event.y >= button.top and event.y <= button.bottom then
        cache.feedback = nil
        return cache.keys[button.key](self)
      end
    end
  end
  local y = event.y - top_height
  if cache.columns then
    local index = event.kind == "press" and board.card_at(self, event.x, y)
      or event.kind == "wheel" and #cache.items > 0 and board.below(cache.columns, cache.selected, event.dy > 0 and 1 or -1)
    if index then
      select(spec, self, index)
    end
    return
  elseif not cache.rows then
    return
  end
  local in_list = event.x <= cache.list_width and y <= cache.list_bottom
  if event.kind == "wheel" then
    local by = event.dy > 0 and 1 or -1
    if in_list then
      select(spec, self, cache.selected + by)
    else
      cache.scroll = math.max(0, cache.scroll + by * 3)
    end
  elseif event.kind == "press" and in_list then
    local entry = cache.rows[y]
    if entry and entry.fold then
      cache.keys.z(self)
    elseif entry and entry.item then
      select(spec, self, entry.item)
      -- The mark of a card ticks it.
      if spec.many and event.x <= 6 then
        toggle(spec, self, cache.items[entry.item])
      end
    end
  end
end

-- Declares the block. See the top of this file for the fields.
function list.block(spec)
  spec.id = spec.id or function(item) return item.url end
  for _, action in ipairs(spec.actions) do
    spec.many = spec.many or action.many ~= nil
  end
  local keys, open = build_keys(spec), {}

  rex.block_type {
    name = spec.name,
    title = spec.title,
    description = spec.description,

    -- create also runs when Rex restores the block or reloads this file.
    create = function(self)
      local cache = self.cache
      cache.spec = spec
      cache.keys = keys
      cache.items, cache.details, cache.ticked, cache.counts = {}, {}, {}, {}
      cache.selected, cache.scroll, cache.page = 1, 0, 1
      cache.sending_items = {}
      cache.error = spec.problem and spec.problem(self)
      if cache.error then
        return
      end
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
      if cache.input then
        local input = cache.input
        cache.feedback = nil
        if event.key == "esc" then
          cache.input = nil
        elseif event.key == "enter" or event.key == "tab" and input.tab then
          local text = input.field.text:gsub("^%s+", ""):gsub("%s+$", "")
          cache.input = nil
          if event.key == "tab" then
            input.tab(text)
          elseif text ~= "" then
            input.save(text)
          end
        else
          input.field:key(event)
        end
      elseif cache.picker then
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

    on = {
      mouse = function(self, event)
        mouse(spec, self, event)
        if not self.cache.closed then
          self:redraw()
        end
      end,
      paste = function(self, event)
        if self.cache.input then
          self.cache.input.field:insert((event.text:gsub("%s*[\r\n]+%s*", " ")))
          self:redraw()
        end
      end,
    },
    draw = function(self, frame) draw(spec, self, frame) end,
  }

  if spec.every then
    local turn = 0
    rex.every(spec.every, function()
      turn = turn + 1
      for _, self in pairs(open) do
        if turn % 5 == 0 or not (spec.idle and spec.idle(self)) then
          refresh(spec, self)
        end
      end
    end)
  end
end

return list
