-- Solid cards: the rows of every list and board. A card says its status once,
-- with a colored icon and a word on why. Only the selected card has a colored
-- edge, and it opens to show its time, the changed lines and its buttons.
--
-- A card is a table with these fields:
--
--   title, subtitle   the subtitle is one line, and the title up to `most`
--   tone, icon        what its color means, a name in look.tones
--   chip              { text, tone }, a short word on why it is here
--   time              for the selected card, if no chip is on the same line
--   result            { added, removed }, the lines that were changed, for the
--                     selected card
--   quiet             finished or blocked, so it is dimmed
--   ticked, selected
--   buttons           for the selected card, each { key, label, tone }

local look = require("rex_look")
local fit, width_of, paint = look.fit, rex.text.width, look.paint
local color, tones = look.color, look.tones

local cards = {}

-- The edge, the icon and the spaces around them, which a title cannot use.
local indent = 5

-- A line of parts, each { text, color, bold, background }, on a solid background
-- of this width. The part with flex gives way if they do not fit.
local function line(frame, x, y, width, background, left, right)
  if y < 1 or y > frame.height then
    return
  end
  local used, flex = 0, nil
  for _, parts in ipairs { left, right } do
    for _, part in ipairs(parts) do
      used = used + width_of(part[1])
      flex = part.flex and part or flex
    end
  end
  if flex and used > width then
    local was = width_of(flex[1])
    flex[1] = fit(flex[1], math.max(0, was - used + width))
    used = used - was + width_of(flex[1])
  end
  local function put(parts)
    for _, part in ipairs(parts) do
      frame:print(x, y, paint(part[1], part[2], part[4] or background, part[3]))
      x = x + width_of(part[1])
    end
  end
  put(left)
  frame:print(x, y, paint((" "):rep(math.max(0, width - used)), color.ink, background))
  x = x + math.max(0, width - used)
  put(right)
end

-- Half a row in the card's color, above or below its text.
local function edge(frame, x, y, width, background, side, half)
  if y >= 1 and y <= frame.height then
    frame:print(x, y, paint(half, side), paint(half:rep(width - 1), background))
  end
end

local function chip_part(chip)
  local tone = tones[chip[2]]
  return { " " .. chip[1], tone.loud and tone.color or color.gray }
end

-- The buttons that fit in this width, each with its part of the line.
function cards.pills(buttons, width)
  local shown, x = {}, 0
  for _, button in ipairs(buttons or {}) do
    local label, key = " " .. button.label .. " ", look.symbol(button.key) .. " "
    local size = width_of(label .. key)
    if x + size > width then
      break
    end
    local fill = button.tone and tones[button.tone].color or color.cap
    shown[#shown + 1] = {
      key = button.key,
      x = x,
      size = size,
      parts = {
        { label, button.tone and color.on_neon or color.ink, true, fill },
        { key, button.tone and color.on_neon or color.key, false, fill },
      },
    }
    x = x + size + 1
  end
  return shown
end

-- Draws buttons in one row, and returns where each one is.
function cards.draw_pills(frame, x, y, width, background, pills)
  local parts, hits = {}, {}
  for index, pill in ipairs(pills) do
    parts[#parts + 1], parts[#parts + 2] = pill.parts[1], pill.parts[2]
    if index < #pills then
      parts[#parts + 1] = { " ", color.ink }
    end
    hits[index] = { from = x + pill.x, to = x + pill.x + pill.size - 1, top = y, bottom = y, key = pill.key }
  end
  line(frame, x, y, width, background, parts, {})
  return hits
end

-- The room for the buttons of a card.
function cards.pill_room(width)
  return width - indent
end

-- Wraps the title and decides where the chip goes. most is the number of lines
-- that a title may take, and padded adds half a row below the text.
local function measure(card, width, most, padded)
  local room = width - indent
  local lines = rex.text.wrap(fit(card.title, 400), math.max(1, room))
  if #lines > most then
    local rest = {}
    for index = most, #lines do
      rest[#rest + 1] = lines[index]
    end
    lines = { (table.unpack or unpack)(lines, 1, most - 1) }
    lines[most] = fit(table.concat(rest, " "), room)
  end
  local chip = card.chip and card.chip[1] ~= "" and chip_part(card.chip)
  -- The chip is easiest to find beside a short title.
  local beside = chip and #lines == 1 and width_of(lines[1]) + width_of(chip[1]) + 1 <= room
  local has_notes = card.subtitle or card.selected and (card.result or card.time) or chip and not beside
  local open = card.selected and card.buttons and #card.buttons > 0
  return {
    lines = lines,
    chip = chip,
    beside = beside,
    notes = has_notes,
    open = open,
    padded = padded or open,
    height = 1 + #lines + (has_notes and 1 or 0) + (open and 2 or 0) + ((padded or open) and 1 or 0),
  }
end

function cards.height(card, width, most, padded)
  return measure(card, width, most or 2, padded).height
end

-- Draws a card with its top at y, and returns where its buttons are. Rows
-- outside the frame are left out.
function cards.draw(frame, x, y, width, card, most, padded)
  local shape = measure(card, width, most or 2, padded)
  local tone = tones[card.tone] or tones.neutral
  local background = card.selected and color.card_on or card.ticked and tones.info.tint or color.card
  local side = card.selected and tone.color or background
  local slab = { " ", color.ink, false, side }
  local hits = {}
  edge(frame, x, y, width, background, side, "▄")
  for index, text in ipairs(shape.lines) do
    y = y + 1
    local icon = index > 1 and " " or card.ticked and "▣" or card.icon or tone.icon
    local ink = card.quiet and not card.selected and color.gray or color.ink
    line(frame, x, y, width, background, {
      slab,
      { " ", color.ink },
      { icon, card.ticked and color.cyan or tone.color, true },
      { " ", color.ink },
      { text, ink, card.selected },
    }, { shape.beside and index == 1 and shape.chip or { "", color.ink }, { " ", color.ink } })
  end
  if shape.notes then
    y = y + 1
    local right = {}
    if shape.chip and not shape.beside then
      right = { { " ", color.ink }, shape.chip }
    elseif card.selected and (card.time or "") ~= "" then
      right = { { "  " .. card.time, color.gray } }
    end
    right[#right + 1] = { " ", color.ink }
    local room = width - 4
    for _, part in ipairs(right) do
      room = room - width_of(part[1])
    end
    -- A few letters of a subtitle say nothing, and it goes before the chip. The
    -- numbers go before the subtitle loses its start.
    local subtitle = card.subtitle or ""
    local least = math.min(12, width_of(subtitle))
    if room < least then
      subtitle, least = "", 0
    end
    local left = { slab, { "   ", color.ink }, { subtitle, color.gray, flex = true } }
    if card.selected and card.result and room >= least + width_of(card.result.added .. card.result.removed) + 5 then
      local gap = subtitle ~= "" and "  " or ""
      left[#left + 1] = { gap .. "+" .. card.result.added, color.green, true }
      left[#left + 1] = { " −" .. card.result.removed, color.pink, true }
    end
    line(frame, x, y, width, background, left, right)
  end
  if shape.open then
    line(frame, x, y + 1, width, background, { slab }, {})
    y = y + 2
    line(frame, x, y, 4, background, { slab }, {})
    hits = cards.draw_pills(frame, x + 4, y, width - 4, background, cards.pills(card.buttons, cards.pill_room(width)))
  end
  if shape.padded then
    edge(frame, x, y + 1, width, background, side, "▀")
  end
  return hits
end

-- A list of cards -----------------------------------------------------------

-- entries are { card, item } or { fold = { tone, icon, text, hint }, item }.
-- Returns their heights, and whether there is room for padding below the text.
local function plan(entries, width, height)
  local function total(padded)
    local heights, sum = {}, 0
    for index, entry in ipairs(entries) do
      heights[index] = entry.card and cards.height(entry.card, width, 2, padded) or index > 1 and 2 or 1
      sum = sum + heights[index]
    end
    return heights, sum
  end
  local heights, sum = total(true)
  if sum <= height then
    return heights, sum, true
  end
  heights, sum = total(false)
  return heights, sum, false
end

-- The rows that a list takes, if it can have up to `height` of them.
function cards.list_height(entries, width, height)
  local _, sum = plan(entries, width - 4, height)
  return math.min(sum, height)
end

-- Draws a list around its selected card. Returns what is in each row, and where
-- the buttons are.
function cards.draw_list(frame, entries)
  local x, width = 3, frame.width - 4
  local heights, sum, padded = plan(entries, width, frame.height)
  local starts, at, size, y = {}, 0, 0, 0
  for index, entry in ipairs(entries) do
    starts[index] = y
    if entry.card and entry.card.selected then
      at, size = y, heights[index]
    end
    y = y + heights[index]
  end
  -- Keep the selected card near the middle, and begin with a whole card.
  local top = math.max(0, math.min(at - math.floor((frame.height - size) / 2), sum - frame.height))
  for _, start in ipairs(starts) do
    if start >= top then
      top = start <= at and start or top
      break
    end
  end
  local rows, buttons = {}, {}
  for index, entry in ipairs(entries) do
    local first = starts[index] - top + 1
    if first + heights[index] > 1 and first <= frame.height then
      if entry.card then
        for _, hit in ipairs(cards.draw(frame, x, first, width, entry.card, 2, padded)) do
          if hit.top <= frame.height then
            buttons[#buttons + 1] = hit
          end
        end
      else
        local fold, line_at = entry.fold, first + heights[index] - 1
        if line_at >= 1 and line_at <= frame.height then
          local after = frame:print(x, line_at, paint(" " .. fold.icon .. " ", tones[fold.tone].color, nil, true), paint(fold.text, color.gray))
          local hint = fold.hint .. "  "
          if after + width_of(hint) < frame.width then
            frame:print_right(line_at, paint(hint, color.faint))
          end
        end
      end
      for row = math.max(1, first), math.min(frame.height, first + heights[index] - 1) do
        rows[row] = entry
      end
    end
  end
  return rows, buttons
end

-- The buttons for the ticked items, with a line of text above them. They are
-- tall if the frame has five rows.
function cards.draw_send(frame, text, choices)
  frame:print(3, 1, paint(fit(text, frame.width - 4), color.ink, nil, true))
  if frame.height < 5 then
    return cards.draw_pills(frame, 3, 2, frame.width - 4, nil, cards.pills(choices, frame.width - 4))
  end
  local hits, x = {}, 3
  for index, choice in ipairs(choices) do
    local after = look.button(frame, x, 2, choice.label, look.symbol(choice.key), index == 1)
    hits[index] = { from = x, to = after - 1, top = 2, bottom = 4, key = choice.key }
    x = after + 2
  end
  return hits
end

-- The rows for cards.draw_send in a pane of this size, with a blank one below.
function cards.send_height(choices, width, height)
  local needed = 3
  for _, choice in ipairs(choices) do
    needed = needed + width_of(choice.label .. look.symbol(choice.key)) + 8
  end
  return needed <= width and height >= 24 and 5 or 3
end

return cards
