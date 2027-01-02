-- The look that all blocks share: colors, and the parts that they are made of.
-- It needs no settings, so any plugin can require it.
--
-- Leave two columns free at each side, and a blank row between groups. Print
-- first and call look.select last, because printing clears the background.

local look = {}

-- Neon marks what needs attention; everything else stays gray. Light terminals
-- get a darker shade of the same hue.
local color = {
  green = { light = "#1a7f37", dark = "#64ff35" },
  yellow = { light = "#9a6700", dark = "#ffe600" },
  pink = { light = "#cf222e", dark = "#ff477e" },
  cyan = { light = "#0969da", dark = "#00e5ff" },
  gray = { light = "#6e7781", dark = "#7d8590" },
  surface = { light = "#eaeef2", dark = "#262b36" },
  cursor = { light = "#dde3ea", dark = "#2f3242" },
  faint = { light = "#afb8c1", dark = "#4c5166" },
  added = { light = "#e6ffec", dark = "#1e2f2f" },
  added_word = { light = "#abf2bc", dark = "#2a5e47" },
  removed = { light = "#ffebe9", dark = "#33222f" },
  removed_word = { light = "#ffc1ba", dark = "#71294a" },
  violet = { light = "#8250df", dark = "#c4a7ff" },
  sand = { light = "#0a3069", dark = "#e3d9a0" },
  cap = { light = "#dfe4ea", dark = "#323849" },
  key = { light = "#424a53", dark = "#c3cad6" },
  on_cyan = { light = "#ffffff", dark = "#06222b" },
  key_on_cyan = { light = "#b6d8ff", dark = "#00707f" },
  blue = { light = "#0550ae", dark = "#8fd3ff" },
  ink = { light = "#1f2328", dark = "#eff0eb" },
  card = { light = "#eaeef2", dark = "#292c3a" },
  card_on = { light = "#d5dce4", dark = "#3a3f55" },
  on_neon = { light = "#ffffff", dark = "#14151c" },
}
look.color = color

local style = {
  heading = rex.tui.style { bold = true },
  section = rex.tui.style { fg = color.gray, bold = true },
  accent = rex.tui.style { fg = color.cyan, bold = true },
  muted = rex.tui.style { fg = color.gray },
  positive = rex.tui.style { fg = color.green },
  warning = rex.tui.style { fg = color.yellow },
  negative = rex.tui.style { fg = color.pink, bold = true },
  selected = rex.tui.style { bg = color.surface },
  rule = rex.tui.style { fg = color.surface },
  cursor = rex.tui.style { bg = color.cursor },
  added = rex.tui.style { bg = color.added },
  removed = rex.tui.style { bg = color.removed },
  added_word = rex.tui.style { bg = color.added_word },
  removed_word = rex.tui.style { bg = color.removed_word },
  faint = rex.tui.style { fg = color.faint },
  cap = rex.tui.style { fg = color.key, bg = color.cap, bold = true },
  cap_edge = rex.tui.style { fg = color.cap },
  button_primary = rex.tui.style { fg = color.on_cyan, bg = color.cyan, bold = true },
  button_key_primary = rex.tui.style { fg = color.key_on_cyan, bg = color.cyan, bold = true },
  button_edge_primary = rex.tui.style { fg = color.cyan },
  button_plain = rex.tui.style { bg = color.cap, bold = true },
  button_key_plain = rex.tui.style { fg = color.gray, bg = color.cap, bold = true },
  button_edge_plain = rex.tui.style { fg = color.cap },
  button_off = rex.tui.style { fg = color.gray, bg = color.surface },
  button_key_off = rex.tui.style { fg = color.faint, bg = color.surface },
  button_edge_off = rex.tui.style { fg = color.surface },
  -- Syntax classes from rex-prs. They stay softer than the neon status colors.
  comment = rex.tui.style { fg = color.gray, italic = true },
  keyword = rex.tui.style { fg = color.violet },
  string = rex.tui.style { fg = color.sand },
  number = rex.tui.style { fg = color.sand },
  name = rex.tui.style { fg = color.blue },
}
style.neutral, style.info = style.muted, style.muted
look.style = style

-- What a color means, with the same names as sdk.Tone. Every block uses them:
--
--   negative   something is broken, or late
--   warning    waits for the person
--   positive   finished, or ready for the next step
--   info       in progress without the person, and the main action
--   neutral    nothing to say
--
-- tint is a quiet background in the same hue, and loud tones want attention.
look.tones = {
  negative = { icon = "×", color = color.pink, tint = { light = "#ffe3e6", dark = "#472434" }, loud = true },
  warning = { icon = "●", color = color.yellow, tint = { light = "#fff3c4", dark = "#3f3b1e" }, loud = true },
  positive = { icon = "✓", color = color.green, tint = { light = "#dcf7e3", dark = "#233f26" }, loud = true },
  info = { icon = "◐", color = color.cyan, tint = { light = "#d9edff", dark = "#173d49" } },
  neutral = { icon = "○", color = color.gray, tint = { light = "#dfe4ea", dark = "#363b4d" } },
}

local paints = {}

-- Text in exact colors. Cards need it, because printing clears the background.
function look.paint(text, foreground, background, bold)
  local key = foreground.dark .. (background and background.dark or "") .. (bold and "b" or "")
  paints[key] = paints[key] or rex.tui.style { fg = foreground, bg = background, bold = bold or nil }
  return paints[key](text)
end

function look.fit(text, width)
  text = tostring(text):gsub("%c", " ")
  if rex.text.width(text) <= width then
    return text
  elseif width < 1 then
    return ""
  end
  return rex.text.truncate(text, width - 1) .. "…"
end

-- A quiet line below a heading.
function look.rule(frame, y)
  frame:print(3, y, style.rule(("─"):rep(math.max(0, frame.width - 4))))
end

-- The line between two columns.
function look.divider(frame)
  for y = 1, frame.height do
    frame:print(1, y, style.rule("│"))
  end
end

-- Marks the chosen rows, with a neon edge at the left.
function look.select(frame, first, last)
  for y = first, math.min(last or first, frame.height) do
    frame:row(y):apply(style.cursor)
    frame:print(1, y, style.accent("▌"))
  end
end

-- The folder is quiet and the name is bold. quiet dims both.
function look.path(frame, x, y, path, room, quiet)
  local name = path:match("[^/]+$") or path
  local folder = path:sub(1, #path - #name)
  name = look.fit(name, room)
  local rest = room - rex.text.width(name)
  if rex.text.width(folder) > rest then
    folder = rest > 4 and "…" .. rex.text.truncate_left(folder, rest - 1) or ""
  end
  return frame:print(x, y, style.muted(folder), quiet and style.muted(name) or style.heading(name))
end

-- One row of a rounded card. part is "top" with a title, "middle" with a line
-- of text, or "bottom". A bright card waits for the person, or is selected.
-- Without a title, the top is a plain edge.
function look.card(frame, x, y, width, part, text, bright)
  local edge = bright and style.accent or style.faint
  if part == "top" and not text then
    frame:print(x, y, edge("╭" .. ("─"):rep(math.max(0, width - 2)) .. "╮"))
  elseif part == "top" then
    local title = look.fit(text, width - 6)
    local line = ("─"):rep(math.max(0, width - rex.text.width(title) - 5))
    frame:print(x, y, edge("╭─ "), bright and style.accent(title) or style.heading(title), edge(" " .. line .. "╮"))
  elseif part == "bottom" then
    frame:print(x, y, edge("╰" .. ("─"):rep(math.max(0, width - 2)) .. "╯"))
  else
    frame:print(x, y, edge("│ "), look.fit(text, width - 4))
    frame:print(x + width - 1, y, edge("│"))
  end
end

-- A box to type in, three rows high. See list.ask for what input holds.
function look.input(frame, input)
  local width = frame.width - 4
  look.card(frame, 3, 1, width, "top", input.title, true)
  look.card(frame, 3, 2, width, "middle", "", true)
  look.card(frame, 3, 3, width, "bottom", nil, true)
  local place = look.fit(input.place and input.place() or "", math.floor(width / 3))
  local right = rex.text.width(place)
  frame:print(3 + width - 2 - right, 2, style.muted(place))
  local _, field = frame:row(2):cut_left(4)
  field = field:cut_right(right > 0 and right + 5 or 4)
  field:field(input.field)
end

-- A progress bar for the right end of row y, followed by its label.
function look.progress(frame, y, done, total, width, label)
  local filled = total > 0 and math.floor(width * done / total) or 0
  if done > 0 and width > 0 then
    filled = math.max(1, filled)
  end
  frame:print_right(y, (done == total and style.positive or style.accent)(("━"):rep(filled)),
    style.rule(("━"):rep(width - filled)), style.muted(label))
end

-- Keys that a cap shows as a symbol.
local symbols = { enter = "⏎", space = "␣" }

function look.symbol(key)
  return symbols[key] or key
end

-- A key on a small cap. The half blocks leave half a column at each side.
local function cap(key)
  return style.cap_edge("▐"), style.cap(symbols[key] or key), style.cap_edge("▌")
end

-- Places hints on at most `most` rows of this width. The last one always gets
-- its place, because it leads to the others.
local function place(hints, width, most)
  local function size(hint)
    return rex.text.width((symbols[hint[1]] or hint[1]) .. hint[2]) + 3
  end
  local placed, last = {}, hints[#hints]
  local x, y = 2, 1
  for index, hint in ipairs(hints) do
    if x > 2 and x + size(hint) > width then
      if y == most then
        break
      end
      x, y = 2, y + 1
    end
    local is_last = index == #hints
    if is_last or y < most or x + size(hint) + 2 + size(last) <= width then
      placed[#placed + 1] = { hint = hint, x = x, y = y }
      x = x + size(hint) + 2
    end
  end
  return placed, y
end

-- The height that look.hints needs for the same arguments. A blank row keeps the
-- caps of two rows apart.
function look.hint_height(hints, width, most)
  local _, rows = place(hints, width, most or 1)
  return rows * 2 - 1
end

-- Key hints, such as { { "v", "viewed" }, { "?", "all keys" } }, from row y on.
-- They take one row, or up to `most` with a blank row between them.
function look.hints(frame, y, hints, most)
  for _, spot in ipairs((place(hints, frame.width, most or 1))) do
    local left, key, right = cap(spot.hint[1])
    frame:print(spot.x, y + (spot.y - 1) * 2, left, key, right, " ", style.muted(spot.hint[2]))
  end
end

-- A button with its key, three rows high. Returns the column after it. The
-- primary one is filled with the accent color, unless it is off.
function look.button(frame, x, y, label, key, primary, off)
  local kind = off and "off" or primary and "primary" or "plain"
  local face, edge = style["button_" .. kind], style["button_edge_" .. kind]
  local text = "  " .. label .. "  " .. key .. "  "
  local width = rex.text.width(text)
  frame:print(x, y, edge(("▄"):rep(width)))
  frame:print(x, y + 1, face("  " .. label .. "  "), style["button_key_" .. kind](key), face("  "))
  frame:print(x, y + 2, edge(("▀"):rep(width)))
  return x + width
end

-- Every key, for "?". An empty entry leaves a gap.
function look.help(frame, entries)
  frame:print(3, 1, style.heading("Keys"))
  for index, entry in ipairs(entries) do
    if entry[1] and index + 2 <= frame.height then
      frame:print(3, index + 2, style.accent(rex.text.pad(entry[1], 9)), look.fit(entry[2], frame.width - 12))
    end
  end
end

return look
