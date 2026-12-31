-- The board and the picker of rex_list.lua. A board shows cards in columns.

local look = require("rex_look")
local style, fit = look.style, look.fit

local board = {}

local narrowest = 26 -- Columns that a card needs at least.

-- Returns the columns from left to right, and the items in reading order. Each
-- column knows the position of its first item. Items without a column are left
-- out.
function board.arrange(items, column_of)
  local columns, by_label, ordered = {}, {}, {}
  for _, item in ipairs(items) do
    local place = column_of(item)
    if place then
      local column = by_label[place.label]
      if not column then
        column = { label = place.label, order = place.order, style = place.style, items = {} }
        by_label[place.label] = column
        columns[#columns + 1] = column
      elseif place.order < column.order then
        column.order = place.order -- Teams can share the name of a state.
      end
      column.items[#column.items + 1] = item
    end
  end
  table.sort(columns, function(a, b)
    if a.order ~= b.order then
      return a.order < b.order
    end
    return a.label < b.label
  end)
  for _, column in ipairs(columns) do
    column.first = #ordered + 1
    for _, item in ipairs(column.items) do
      ordered[#ordered + 1] = item
    end
  end
  return columns, ordered
end

local function column_at(columns, index)
  for position, column in ipairs(columns) do
    if index < column.first + #column.items then
      return position
    end
  end
  return #columns
end

-- The card at the same height in the next column, or in its last card.
function board.sideways(columns, index, by)
  local from = column_at(columns, index)
  local to = columns[math.max(1, math.min(#columns, from + by))]
  return to.first + math.min(index - columns[from].first, #to.items - 1)
end

-- The next card in the same column.
function board.below(columns, index, by)
  local column = columns[column_at(columns, index)]
  return math.max(column.first, math.min(column.first + #column.items - 1, index + by))
end

local function measure(row, width)
  local title = rex.text.wrap(fit(row.title, 500), width - 4)
  if #title > 2 then
    title = { title[1], fit(title[2] .. " " .. title[3], width - 4) }
  end
  local notes = row.alert or row.time
  local detail = row.card or row.subtitle
  return { row = row, title = title, detail = detail, height = #title + 2 + (detail and 1 or 0) + (notes and 1 or 0) }
end

local function draw_card(frame, x, y, width, card, is_selected)
  local row, line = card.row, y
  local function middle(...)
    line = line + 1
    look.card(frame, x, line, width, "middle", "", is_selected)
    return frame:print(x + 2, line, ...)
  end
  look.card(frame, x, y, width, "top", nil, is_selected)
  for _, text in ipairs(card.title) do
    middle(is_selected and style.heading(text) or text)
  end
  if card.detail then
    middle(style.muted(fit(card.detail, width - 4)))
  end
  if row.alert or row.time then
    local alert = fit(row.alert or "", width - 4)
    local time = row.time or ""
    middle((row.alert_style or style.warning)(alert))
    local at = x + width - 2 - rex.text.width(time)
    if time ~= "" and at > x + 2 + rex.text.width(alert) then
      frame:print(at, line, style.muted(time))
    end
  end
  look.card(frame, x, line + 1, width, "bottom", nil, is_selected)
end

-- Draws the columns that fit, around the selected one.
function board.draw(self, frame, row_of)
  local cache = self.cache
  local columns = cache.columns
  local shown = math.max(1, math.min(#columns, math.floor((frame.width - 2) / narrowest)))
  local width = math.min(44, math.floor((frame.width - 2) / shown))
  local current = column_at(columns, cache.selected)
  local first = math.max(1, math.min(current - math.floor((shown - 1) / 2), #columns - shown + 1))
  cache.hits = {}

  for offset = 0, shown - 1 do
    local position = first + offset
    local column = columns[position]
    local x, room = 2 + offset * width, width - 1
    local label = column.label .. " "
    if offset == 0 and first > 1 then
      label = "‹ " .. label
    end
    local more = offset == shown - 1 and position < #columns and " ›" or ""
    local heading = position == current and style.heading or column.style or style.muted
    frame:print(x + 1, 1, heading(fit(label, room - 6)), style.muted(#column.items .. more))

    local cards, top = {}, 1
    for index, item in ipairs(column.items) do
      cards[index] = measure(row_of(item), room)
    end
    if position == current then
      -- Leave out cards at the top until the selected one fits.
      local chosen = cache.selected - column.first + 1
      local height = 0
      for index = 1, chosen do
        height = height + cards[index].height
      end
      while top < chosen and height > frame.height - 2 do
        height, top = height - cards[top].height, top + 1
      end
    end
    local y, index = 2, top
    while cards[index] and y + cards[index].height - 1 <= frame.height - (index < #cards and 1 or 0) do
      local card, at = cards[index], column.first + index - 1
      draw_card(frame, x, y, room, card, at == cache.selected)
      cache.hits[#cache.hits + 1] = { x, y, x + room - 1, y + card.height - 1, at }
      y, index = y + card.height, index + 1
    end
    if index <= #cards and y <= frame.height then
      frame:print(x + 1, y, style.muted(fit("+ " .. #cards - index + 1 .. " more", room - 1)))
    end
  end
end

function board.card_at(self, x, y)
  for _, hit in ipairs(self.cache.hits or {}) do
    if x >= hit[1] and y >= hit[2] and x <= hit[3] and y <= hit[4] then
      return hit[5]
    end
  end
end

-- Picker ---------------------------------------------------------------------

local function matches(picker)
  local found = {}
  for _, option in ipairs(picker.options) do
    if option.label:lower():find(picker.filter:lower(), 1, true) then
      found[#found + 1] = option
    end
  end
  return found
end

function board.picker_key(self, key)
  local picker = self.cache.picker
  local found = matches(picker)
  if key == "esc" then
    self.cache.picker = nil
  elseif key == "enter" or key == "tab" and picker.tab then
    local option = found[picker.selected]
    if option then
      self.cache.picker = nil
      picker.done(option.value, key)
    end
  elseif key == "up" or key == "down" then
    picker.selected = math.max(1, math.min(#found, picker.selected + (key == "up" and -1 or 1)))
  elseif key == "backspace" then
    picker.filter, picker.selected = picker.filter:sub(1, -2), 1
  elseif #key == 1 then
    picker.filter, picker.selected = picker.filter .. key, 1
  end
end

function board.draw_picker(picker, frame)
  frame:print(3, 1, style.heading(fit(picker.title, frame.width - 4)))
  frame:print(3, 2, picker.filter == "" and style.muted("Type to filter") or style.accent(fit(picker.filter, frame.width - 4)))
  local found = matches(picker)
  local room = frame.height - 3
  local first = math.max(1, math.min(picker.selected - math.floor(room / 2), #found - room + 1))
  for y = 1, math.min(room, #found) do
    local index = first + y - 1
    local label = fit(found[index].label, frame.width - 6)
    frame:print(3, y + 3, index == picker.selected and style.heading(label) or label)
    if index == picker.selected then
      look.select(frame, y + 3)
    end
  end
  if #found == 0 then
    frame:print(3, 4, style.muted("Nothing matches"))
  end
end

return board
