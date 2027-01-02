-- Plans that Claude Code wrote and waits on, as two blocks: the list of plans,
-- and the review of one plan with comments. Open the review with
-- options.session. rex-plans keeps the plans and hands comments to the session
-- that wrote the plan.

local look = require("rex_look")
local kit = require("rex_kit")
local list = require("rex_list")
local agents = require("rex_agents")
local style, fit, width_of = look.style, look.fit, rex.text.width

-- The states come from internal/planreview.
local states = {
  waiting = { group = 1, tone = "warning", text = "Waiting for you" },
  revising = { group = 2, tone = "info", text = "Claude is revising" },
  replied = { group = 1, tone = "warning", text = "Claude replied" },
  approved = { group = 3, tone = "positive", text = "Approved" },
  closed = { group = 4, tone = "neutral", text = "No longer waiting" },
}

local function with_version(version)
  return version > 1 and "version " .. version or "first version"
end

local function work_on(session, title, folder, name)
  return {
    title = title,
    arguments = { "--session=" .. session },
    folder = { name = name, path = folder },
  }
end

-- Opens the Claude Code session that wrote the plan.
local function open_session(self, session)
  kit.fetch(self, { "--json=session", "--session=" .. session }, function(found, err)
    if not found then
      return kit.fail(self, "Could not open the session", err)
    end
    self:after(0, function()
      if found.thread ~= "" then
        kit.open_thread(self, rex.settings.claude, found.thread, found.name, found.cwd)
      elseif not (found.block ~= "" and kit.focus_id(self, found.block)) then
        kit.say(self, "Its terminal is not in this Rex session", style.warning)
      end
      self:redraw()
    end)
  end)
end

-- The list -------------------------------------------------------------------

list.block {
  name = "com.bensuskins.plans.list",
  title = "Plans",
  description = "Plans from Claude Code, with the ones that wait for you first.",
  heading = "Plans",
  noun = "plan",
  empty = "No plans yet. A plan shows here when Claude finishes one in plan mode.",
  groups = {
    { label = "Waiting for you", tone = "warning", count = "need you", one = "needs you" },
    { label = "Revising", tone = "info" },
    { label = "Approved", tone = "positive", quiet = true, fold = true },
    { label = "No longer waiting", tone = "neutral", icon = "−", quiet = true, fold = true },
  },
  group = function(plan) return states[plan.state].group end,
  id = function(plan) return plan.session end,
  every = 3,

  list = function(self, done) kit.fetch(self, { "--json=list" }, done) end,
  row = function(plan)
    local subtitle = plan.name .. " · " .. with_version(plan.version)
    if plan.unsent > 0 then
      subtitle = subtitle .. " · ✎ " .. plan.unsent .. " not sent"
    end
    return { title = plan.title, subtitle = subtitle, alert = states[plan.state].text, time = plan.at }
  end,

  actions = {
    {
      key = "enter",
      also = "o",
      hint = "read",
      help = "read the plan and comment on it",
      button = function(plan) return plan.state == "waiting" and "Review" or "Read", plan.state == "waiting" and "warning" or nil end,
      run = function(self, plan)
        if kit.open_plan(self, plan.title, plan.session) and self.options.quick then
          self:close()
        end
      end,
    },
    {
      key = "t",
      hint = "Claude",
      help = "open the Claude session that wrote it",
      button = function() return "Open Claude" end,
      run = function(self, plan) open_session(self, plan.session) end,
    },
    {
      key = "T",
      also = "shift+t",
      hint = "coordinator",
      help = "ask the coordinator of its repository about it",
      button = function() return "Coordinator" end,
      run = function(self, plan)
        agents.give(self, "coordinator", work_on(plan.session, plan.title, plan.folder, plan.name))
      end,
    },
  },
}

-- The review -----------------------------------------------------------------

local wide = 104 -- Columns needed for the outline and the comments at the side.
local side_width = 42
local column = 84 -- The widest that text gets, so that it stays easy to read.
local margin = 4 -- Columns left of the text, for the cursor and the change bar.

local open_reviews = {}

local span_styles = {
  strong = rex.tui.style { bold = true },
  emphasis = rex.tui.style { italic = true },
  code = rex.tui.style { fg = look.color.sand },
  link = rex.tui.style { fg = look.color.blue, underline = true },
  struck = style.muted,
}
local quoted = rex.tui.style { fg = look.color.gray, italic = true }
local code_face = rex.tui.style { bg = look.color.surface }

local comment_states = {
  open = { mark = "✎", text = "not sent", style = style.accent },
  sent = { mark = "●", text = "sent", style = style.warning },
  resolved = { mark = "✓", text = "resolved", style = style.positive },
}

-- Breaks styled text into lines. Code breaks anywhere, and text between words.
local function wrap(spans, room, is_code)
  room = math.max(1, room)
  local lines, line, used = {}, {}, 0
  local function finish()
    lines[#lines + 1] = line
    line, used = {}, 0
  end
  local function put(text, class)
    local last = line[#line]
    if last and last[2] == class then
      last[1] = last[1] .. text
    else
      line[#line + 1] = { text, class }
    end
    used = used + width_of(text)
  end
  -- A word can have several styles, such as `code`, with a comma after it.
  local word, word_width = {}, 0
  local function put_word()
    if used > 0 and used + word_width > room then
      finish()
    end
    for _, part in ipairs(word) do
      local text = part[1]
      while used + width_of(text) > room do
        local head = rex.text.truncate(text, room - used)
        if head == "" then
          if used == 0 then
            break -- One character is wider than the room.
          end
          finish()
        else
          put(head, part[2])
          text = text:sub(#head + 1)
          finish()
        end
      end
      if text ~= "" then
        put(text, part[2])
      end
    end
    word, word_width = {}, 0
  end
  for _, span in ipairs(spans) do
    if is_code then
      word = { span }
      put_word()
    else
      for space, text in span[1]:gmatch("(%s*)(%S*)") do
        if space ~= "" then
          put_word()
          if used > 0 and used < room then
            put(" ", span[2])
          end
        end
        if text ~= "" then
          word[#word + 1] = { text, span[2] }
          word_width = word_width + width_of(text)
        end
      end
    end
  end
  put_word()
  if #line > 0 or #lines == 0 then
    finish()
  end
  return lines
end

-- Gives each column of a table its room. The widest ones give way first.
local function column_widths(widths, room)
  local fitted, total = {}, 0
  for index, width in ipairs(widths) do
    fitted[index] = width
    total = total + width + 3
  end
  while total - 3 > room do
    local widest = 1
    for index, width in ipairs(fitted) do
      widest = width > fitted[widest] and index or widest
    end
    if fitted[widest] <= 4 then
      break
    end
    fitted[widest], total = fitted[widest] - 1, total - 1
  end
  return fitted
end

local function comments_on(self, element)
  local found = {}
  for _, comment in ipairs(self.cache.plan.comments) do
    if comment.line > 0 and comment.line >= element.line and comment.line <= element["end"] then
      found[#found + 1] = comment
    end
  end
  return found
end

local function current(self)
  return self.cache.plan and self.cache.plan.elements[self.cache.cursor]
end

-- Rows -----------------------------------------------------------------------

local function add_card(rows, comment, width, element)
  local state = comment_states[comment.state]
  local title = state.mark .. " " .. (comment.line > 0 and "Line " .. comment.line or "Its text has changed") .. " · " .. state.text
  local function add(part, text, quiet)
    rows[#rows + 1] = { card = part, text = text, width = width, comment = comment, element = element, quiet = quiet }
  end
  add("top", title)
  if comment.line == 0 or not element then
    for index, line in ipairs(rex.text.wrap(comment.quote, math.max(1, width - 4))) do
      if index > 2 then
        break
      end
      add("middle", line, true)
    end
  end
  for _, line in ipairs(rex.text.wrap(comment.body, math.max(1, width - 4))) do
    add("middle", line)
  end
  add("bottom")
end

-- The plan as one flat list of rows. Without a side, the comments go below the
-- text that they are on.
local function build(self, room, has_side)
  local cache = self.cache
  local rows, starts = {}, {}
  if not has_side then
    for _, comment in ipairs(cache.plan.comments) do
      if comment.line == 0 and comment.state ~= "resolved" then
        add_card(rows, comment, math.min(room, 76))
      end
    end
  end
  for index, element in ipairs(cache.plan.elements) do
    if element.gap and #rows > 0 then
      rows[#rows + 1] = {}
    end
    if element.label then
      rows[#rows + 1] = { label = element.label, element = index, x = element.indent and element.indent * 2 or 0 }
    end
    starts[index] = #rows + 1
    local function add(row)
      row.element, row.first = index, #rows + 1 == starts[index]
      rows[#rows + 1] = row
    end
    -- The marker of a list item hangs left of its text.
    local x = math.max(0, (element.indent or 0) * 2 - 2)
    local is_task = (element.marker or ""):sub(1, 1) == "["
    local hang = (element.indent or 0) > 0 and math.max(2, is_task and 2 or width_of(element.marker or "") + 1) or 0
    if element.quoted then
      x = x + 2
    end
    if element.kind == "rule" then
      add { rule = true }
    elseif element.kind == "row" then
      local widths = column_widths(element.widths, room - x)
      local cells, height = {}, 1
      for position, cell in ipairs(element.cells or {}) do
        cells[position] = wrap(cell, widths[position])
        height = math.max(height, #cells[position])
      end
      for part = 1, height do
        add { cells = cells, part = part, widths = widths, x = x, head = element.head }
      end
      if element.head then
        rows[#rows + 1] = { table_rule = widths, x = x, element = index }
      end
    else
      local is_code = element.kind == "code"
      local inset = is_code and 5 or hang
      for part, line in ipairs(wrap(element.text, room - x - inset, is_code)) do
        add {
          line = line, x = x, inset = inset, code = is_code,
          number = is_code and part == 1 and element.number or nil,
          marker = part == 1 and element.marker or nil,
          heading = element.kind == "heading" and element.level or nil,
          quoted = element.quoted,
        }
      end
      if element.kind == "heading" and element.level == 1 then
        rows[#rows + 1] = { underline = true, element = index }
      end
    end
    if not has_side then
      for _, comment in ipairs(comments_on(self, element)) do
        add_card(rows, comment, math.min(room, 76), index)
      end
    end
  end
  cache.rows, cache.starts, cache.built = rows, starts, room .. tostring(has_side)
end

-- Loading and saving ---------------------------------------------------------

local function move_to(self, index)
  local plan = self.cache.plan
  if plan then
    self.cache.cursor = math.max(1, math.min(#plan.elements, index))
  end
end

local function show(self, plan)
  local cache = self.cache
  local before, element = cache.plan, current(self)
  plan.elements, plan.comments = plan.elements or {}, plan.comments or {}
  cache.plan, cache.built, cache.error = plan, nil, nil
  if before and before.version ~= plan.version then
    -- Start at what Claude changed.
    cache.cursor = 1
    for index, candidate in ipairs(plan.elements) do
      if candidate.changed then
        cache.cursor = index
        break
      end
    end
    kit.say(self, "Claude sent version " .. plan.version .. ". Green bars mark what changed")
  elseif element then
    move_to(self, cache.cursor)
  end
end

-- Runs one request. Only the newest answer counts, so that a slow refresh
-- cannot bring back a deleted comment.
local function request(self, kind, arguments, done)
  local cache = self.cache
  cache.turn = cache.turn + 1
  local turn = cache.turn
  local command = kit.argv({ "--json=" .. kind, "--session=" .. tostring(self.options.session) }, arguments or {})
  cache.pending = cache.pending + 1
  kit.fetch(self, command, function(plan, err)
    cache.pending = cache.pending - 1
    if plan and turn == cache.turn then
      show(self, plan)
    end
    done(plan, err)
  end, { keep = kind ~= "show" })
end

local function refresh(self)
  if self.cache.pending == 0 then
    request(self, "show", nil, function(_, err) self.cache.error = err end)
  end
end

local function change(self, kind, arguments, failed)
  request(self, kind, arguments, function(_, err)
    if err then
      kit.fail(self, "Could not save", err)
      if failed then
        failed()
      end
    end
  end)
end

-- Actions --------------------------------------------------------------------

local function write(self, text)
  local element, plan = current(self), self.cache.plan
  if not element then
    return
  elseif element.kind == "rule" then
    return kit.say(self, "Move to some text to comment on it", style.warning)
  end
  local index = self.cache.cursor
  list.ask(self, {
    title = "Comment on line " .. element.line,
    text = text,
    hint = "save",
    save = function(written)
      change(self, "add", { "--version=" .. plan.version, "--line=" .. element.line, "--text=" .. written }, function()
        -- Nobody should have to type it again.
        move_to(self, index)
        write(self, written)
      end)
    end,
  })
end

-- The comments in the order of the plan. Those without a place come first.
local function ordered(plan)
  local comments = {}
  for _, comment in ipairs(plan.comments) do
    comments[#comments + 1] = comment
  end
  table.sort(comments, function(a, b)
    if a.line ~= b.line then
      return a.line < b.line
    end
    return a.id < b.id
  end)
  return comments
end

-- The comment that the keys act on: the one chosen with n or p, or else the
-- first one here that is not resolved.
local function chosen(self)
  local cache, element = self.cache, current(self)
  if not cache.plan then
    return
  end
  for _, comment in ipairs(cache.plan.comments) do
    if comment.id == cache.comment and comment.line == 0 then
      return comment
    end
  end
  local here = element and comments_on(self, element) or {}
  local found
  for _, comment in ipairs(here) do
    if comment.id == cache.comment then
      return comment
    elseif not found or found.state == "resolved" and comment.state ~= "resolved" then
      found = comment
    end
  end
  return found
end

local function on_comment(run)
  return function(self)
    local comment = chosen(self)
    if comment then
      run(self, comment)
    else
      kit.say(self, "There is no comment here. Press n to go to the next one", style.muted)
    end
  end
end

local edit = on_comment(function(self, comment)
  list.ask(self, {
    title = "Edit comment",
    text = comment.body,
    hint = "save",
    save = function(written) change(self, "edit", { "--id=" .. comment.id, "--text=" .. written }) end,
  })
end)

local function step_comment(by)
  return function(self)
    local cache = self.cache
    local comments = cache.plan and ordered(cache.plan) or {}
    if #comments == 0 then
      return kit.say(self, "No comments yet. Press c to write one", style.muted)
    end
    local here, element = chosen(self), current(self)
    local target
    for index, comment in ipairs(comments) do
      if here and comment.id == here.id then
        target = (index - 1 + by) % #comments + 1
      end
    end
    if not target then
      target = by > 0 and 1 or #comments
      for index, comment in ipairs(comments) do
        if by > 0 and comment.line > element.line then
          target = index
          break
        elseif by < 0 and comment.line < element.line then
          target = index
        end
      end
    end
    local comment = comments[target]
    cache.comment = comment.id
    for index, candidate in ipairs(cache.plan.elements) do
      if comment.line >= candidate.line and comment.line <= candidate["end"] and comment.line > 0 then
        move_to(self, index)
        break
      end
    end
  end
end

local function step_heading(by)
  return function(self)
    local elements = self.cache.plan and self.cache.plan.elements or {}
    local index = self.cache.cursor + by
    while elements[index] and elements[index].kind ~= "heading" do
      index = index + by
    end
    if elements[index] then
      move_to(self, index)
    end
  end
end

local function unsent(plan)
  local count = 0
  for _, comment in ipairs(plan.comments) do
    count = count + (comment.state == "open" and 1 or 0)
  end
  return count
end

local function answer(self, kind, arguments, done)
  local cache = self.cache
  cache.answering = true
  kit.say(self, kind == "send" and "Sending to Claude…" or "Approving…", style.muted)
  local version = "--version=" .. cache.plan.version
  request(self, kind, kit.argv({ version }, arguments), function(plan, err)
    cache.answering = false
    if plan then
      kit.say(self, done)
    else
      kit.fail(self, "Not sent", err)
    end
  end)
end

local function can_answer(self)
  local plan = self.cache.plan
  if not plan or self.cache.answering then
    return false
  elseif plan.state == "replied" then
    kit.say(self, "Claude answered without a new plan. Press t to read it", style.muted)
    return false
  elseif plan.state ~= "waiting" then
    kit.say(self, plan.state == "revising" and "Claude is working on your last comments"
      or "Claude does not wait for this plan any more. Press t to open its session", style.muted)
    return false
  end
  return true
end

local function send(self)
  if not can_answer(self) then
    return
  end
  local count = unsent(self.cache.plan)
  list.ask(self, {
    title = count == 0 and "Ask Claude for changes" or count == 1 and "Send 1 comment to Claude" or "Send " .. count .. " comments to Claude",
    hint = count == 0 and "send" or "send, with or without a message",
    empty = count > 0,
    save = function(message) answer(self, "send", { "--text=" .. message }, "Sent. Claude is revising the plan") end,
  })
end

local function approve(self)
  if not can_answer(self) then
    return
  elseif unsent(self.cache.plan) > 0 then
    return kit.say(self, "Some comments are not sent. Press s to send them, or r to resolve them", style.warning)
  end
  self.cache.approving = true
end

local function by_page(direction)
  return function(self)
    local cache = self.cache
    if not cache.starts or #cache.starts == 0 then
      return
    end
    local target = cache.starts[cache.cursor] + direction * cache.page
    local index = cache.cursor
    while cache.starts[index + direction] and (cache.starts[index] - target) * direction < 0 do
      index = index + direction
    end
    move_to(self, index)
  end
end

local help = {
  { "↑ ↓", "move by paragraph, list item or line of code" },
  { "space b", "move by page" },
  { "] [", "next and previous heading" },
  { "n p", "next and previous comment" },
  {},
  { "c", "comment on this part" },
  { "e", "edit the comment" },
  { "x", "delete the comment" },
  { "r", "resolve the comment, or open it again" },
  {},
  { "s", "send the comments to the Claude that wrote the plan" },
  { "a", "approve the plan" },
  { "t", "open the Claude session that wrote it" },
  { "T", "ask the coordinator of its repository about it" },
  { "q", "close" },
}

local keys = {
  up = function(self) move_to(self, self.cache.cursor - 1) end,
  down = function(self) move_to(self, self.cache.cursor + 1) end,
  home = function(self) move_to(self, 1) end,
  ["end"] = function(self) move_to(self, math.huge) end,
  space = by_page(1),
  b = by_page(-1),
  ["]"] = step_heading(1),
  ["["] = step_heading(-1),
  n = step_comment(1),
  p = step_comment(-1),
  c = function(self) write(self) end,
  e = edit,
  x = on_comment(function(self, comment) change(self, "delete", { "--id=" .. comment.id }) end),
  r = on_comment(function(self, comment) change(self, "resolve", { "--id=" .. comment.id }) end),
  s = send,
  a = approve,
  t = function(self) open_session(self, self.options.session) end,
  T = function(self)
    local plan = self.cache.plan
    if plan then
      agents.give(self, "coordinator", work_on(plan.session, plan.title, plan.folder, plan.name))
    end
  end,
  ["?"] = function(self) self.cache.helping = true end,
  q = function(self) self:close() end,
}
keys.k, keys.j = keys.up, keys.down
keys[" "], keys.pagedown, keys.pageup = keys.space, keys.space, keys.b
keys["shift+t"] = keys.T
keys["shift+/"] = keys["?"] -- Its name before 1.1.0-preview.4.

-- Drawing --------------------------------------------------------------------

local function draw_spans(frame, x, y, spans, base)
  for _, span in ipairs(spans) do
    local span_style = span_styles[span[2]] or style[span[2]] or base
    x = frame:print(x, y, span_style and span_style(span[1]) or span[1])
  end
  return x
end

local function draw_card(frame, x, y, row, bright)
  local quiet = row.comment.state == "resolved"
  look.card(frame, x, y, row.width, row.card, row.text, bright)
  if row.card == "middle" and (row.quiet or quiet) then
    frame:print(x + 2, y, style.muted(fit(row.text, row.width - 4)))
  elseif row.card == "top" then
    local mark = row.text:match("^%S+")
    frame:print(x + 3, y, comment_states[row.comment.state].style(mark))
  end
end

local function draw_row(self, frame, y, row, left)
  local plan, x = self.cache.plan, left + (row.x or 0)
  if row.card then
    local comment = chosen(self)
    return draw_card(frame, left, y, row, comment and comment.id == row.comment.id)
  elseif not row.element then
    return
  end
  local room = frame.width - left
  if row.label then
    frame:print(x + 5, y, style.muted(fit(row.label, room - 5)))
  elseif row.rule then
    frame:print(left, y, style.rule(("─"):rep(room)))
  elseif row.underline then
    frame:print(left, y, style.accent(("─"):rep(math.min(room, width_of(plan.title)))))
  elseif row.table_rule then
    for index, width in ipairs(row.table_rule) do
      x = frame:print(x, y, style.faint(("─"):rep(width) .. (row.table_rule[index + 1] and "─┼─" or "")))
    end
  elseif row.cells then
    for index, width in ipairs(row.widths) do
      draw_spans(frame, x, y, row.cells[index] and row.cells[index][row.part] or {}, row.head and style.heading)
      x = x + width
      if row.widths[index + 1] then
        frame:print(x + 1, y, style.faint("│"))
      end
      x = x + 3
    end
  else
    if row.quoted then
      frame:print(x - 2, y, style.accent("▎"))
    end
    if row.number then
      frame:print(x, y, style.faint(("%3d"):format(row.number)))
    elseif row.marker == "[x]" then
      frame:print(x, y, style.positive("✓"))
    elseif row.marker == "[ ]" then
      frame:print(x, y, style.muted("□"))
    elseif row.marker then
      frame:print(x, y, style.accent(row.marker))
    end
    local base = row.heading and style.heading or row.quoted and quoted or row.marker == "[x]" and style.muted or nil
    draw_spans(frame, x + row.inset, y, row.line, base)
  end
  if row.code or row.label then
    local _, face = frame:row(y):cut_left(x - 1)
    face:apply(code_face)
  end
end

local function draw_plan(self, frame, has_side)
  local cache, plan = self.cache, self.cache.plan
  local room = math.min(column, frame.width - margin - 4)
  if cache.built ~= room .. tostring(has_side) then
    build(self, room, has_side)
  end
  local indent = has_side and math.max(0, math.floor((frame.width - room - margin - 4) / 2)) or 0
  cache.page = math.max(1, frame.height - 2)
  local first = cache.starts[cache.cursor] or 1
  local last = first
  while cache.rows[last + 1] and cache.rows[last + 1].element == cache.cursor do
    last = last + 1
  end
  local lost = chosen(self)
  if not has_side and lost and lost.line == 0 then
    first, last = 1, 1 -- Comments without a place are at the top.
  end
  -- Keep the whole part in view, with a little around it.
  cache.top = math.max(cache.top, last + 2 - frame.height + 1)
  cache.top = math.min(cache.top, math.max(1, first - 2))
  cache.top = math.max(1, math.min(cache.top, #cache.rows - frame.height + 1))

  local left = indent + margin + 1
  local text = frame:cut_left(math.min(frame.width, left + room))
  for y = 1, frame.height do
    local row = cache.rows[cache.top + y - 1]
    if not row then
      break
    end
    draw_row(self, text, y, row, left)
    local element = row.element and plan.elements[row.element]
    if element and not row.card then
      if row.element == cache.cursor then
        local _, part = text:row(y):cut_left(indent + 1)
        part:apply(style.cursor)
        frame:print(indent + 1, y, style.accent("▌"))
      end
      if element.changed then
        frame:print(indent + 3, y, style.positive("▎"))
        if row.element == cache.cursor then
          local _, part = frame:row(y):cut_left(indent + 2)
          part:cut_left(1):apply(style.cursor)
        end
      end
      if row.first and has_side then
        local found
        for _, comment in ipairs(comments_on(self, element)) do
          if not found or found == "resolved" or comment.state == "open" then
            found = comment.state
          end
        end
        if found then
          frame:print(left + room + 1, y, comment_states[found].style(comment_states[found].mark))
        end
      end
    end
  end
end

local function draw_side(self, frame)
  local cache, plan = self.cache, self.cache.plan
  local room, y = frame.width - 4, 1
  -- The outline gets at most half of the height. The title is at the top already.
  local headings, here = {}, nil
  for index, element in ipairs(plan.elements) do
    if element.kind == "heading" and index > 1 then
      headings[#headings + 1] = element
      if index <= cache.cursor then
        here = #headings
      end
    end
  end
  local most = math.max(3, math.floor(frame.height / 2) - 3)
  if #headings > 0 then
    frame:print(3, y, style.section("In this plan"))
    y = y + 2
    local first = math.max(1, math.min((here or 1) - math.floor(most / 2), #headings - most + 1))
    for index = first, math.min(#headings, first + most - 1) do
      local heading, name = headings[index], ""
      for _, span in ipairs(heading.text) do
        name = name .. span[1]
      end
      local deep = math.max(0, heading.level - 2) * 2
      name = fit(name, room - 2 - deep)
      local mark = heading.changed and style.positive("▎") or style.faint("·")
      frame:print(3, y, index == here and style.accent("▸") or mark, " ", (" "):rep(deep),
        index == here and style.heading(name) or style.muted(name))
      y = y + 1
    end
    y = y + 1
  end

  local comments, rows, counts = ordered(plan), {}, { open = 0, sent = 0, resolved = 0 }
  local selected, at = chosen(self), nil
  for _, comment in ipairs(comments) do
    counts[comment.state] = counts[comment.state] + 1
    local is_selected = selected and selected.id == comment.id
    -- A resolved comment shows only while it is selected.
    if comment.state ~= "resolved" or is_selected then
      if is_selected then
        at = #rows + 1
      end
      add_card(rows, comment, room)
    end
  end
  local x = frame:print(3, y, style.section("Comments")) + 2
  for _, state in ipairs { "open", "sent", "resolved" } do
    if counts[state] > 0 then
      local look_of = comment_states[state]
      local text = counts[state] .. " " .. look_of.text
      if x + width_of(text) < frame.width then
        x = frame:print(x, y, (state == "resolved" and style.muted or look_of.style)(text)) + 2
      end
    end
  end
  y = y + 2
  if #comments == 0 then
    for index, line in ipairs(rex.text.wrap("None yet. Press c to comment on the marked part.", room)) do
      if y + index - 1 <= frame.height then
        frame:print(3, y + index - 1, style.muted(line))
      end
    end
  end
  local height = frame.height - y + 1
  local first = at and math.max(1, math.min(at, #rows - height + 1)) or 1
  for index = 0, height - 1 do
    local row = rows[first + index]
    if not row then
      break
    end
    draw_card(frame, 3, y + index, row, selected and selected.id == row.comment.id)
  end
end

local function hints_of(self, width)
  local cache = self.cache
  if cache.input then
    return { { "enter", cache.input.hint }, { "esc", "cancel" } }
  elseif cache.approving then
    return { { "enter", "approve" }, { "esc", "cancel" } }
  elseif cache.helping then
    return { { "any key", "back" } }
  end
  local plan = cache.plan
  local hints = { { "c", "comment" } }
  local comment = chosen(self)
  if comment then
    hints[#hints + 1] = { "r", comment.state == "resolved" and "reopen" or "resolve" }
  end
  if plan and #plan.comments > 0 then
    hints[#hints + 1] = { "n", "next comment" }
  end
  if plan and plan.state == "waiting" then
    hints[#hints + 1] = { "s", "send" }
    hints[#hints + 1] = { "a", "approve" }
  end
  if width >= 70 then
    hints[#hints + 1] = { "t", "Claude" }
    hints[#hints + 1] = { "T", "coordinator" }
  end
  hints[#hints + 1] = { "?", "all keys" }
  return hints
end

local function draw_header(self, frame)
  local cache, plan = self.cache, self.cache.plan
  local state = states[plan.state]
  local tone = look.tones[state.tone]
  local right = tone.icon .. " " .. state.text
  local count = unsent(plan)
  local x = frame:print(3, 1, style.heading("Plan")) + 2
  frame:print(x, 1, style.muted(fit(plan.name, frame.width - width_of(right) - x - 4)))
  frame:print_right(1, look.paint(right, tone.color, nil, true), "  ")
  local notes = count > 0 and "✎ " .. count .. " not sent  " or ""
  local under = with_version(plan.version):gsub("^%l", string.upper) .. " · " .. plan.words .. " words"
  if cache.error then
    frame:print(3, 2, style.warning(fit("● Refresh failed: " .. cache.error, frame.width - 4)))
  else
    frame:print(3, 2, style.muted(fit(under, frame.width - width_of(notes) - 4)))
    frame:print_right(2, style.accent(notes))
  end
end

local function draw(self, frame)
  local cache = self.cache
  if frame.width < 20 or frame.height < 8 then
    return
  end
  local header, body = frame:cut_top(3)
  if not cache.plan then
    local text = cache.error and "× " .. cache.error or "Loading the plan…"
    header:print(3, 1, (cache.error and style.negative or style.muted)(fit(text, frame.width - 4)))
    return
  end
  draw_header(self, header)

  local hints = hints_of(self, frame.width)
  local most = frame.height >= 20 and 2 or 1
  local hint_rows = look.hint_height(hints, frame.width, most)
  local extra = cache.input and 4 or cache.approving and 2 or 0
  local content, footer, _ = body:cut_bottom(1 + extra + hint_rows)
  _, footer = footer:cut_top(1)
  if extra > 0 then
    local above
    above, footer = footer:cut_top(extra)
    if cache.input then
      look.input(above, cache.input)
    else
      above:print(3, 1, style.accent(fit("Approve this plan? Claude starts to build it.", frame.width - 4)))
    end
  end
  if cache.feedback and extra == 0 and not cache.helping then
    footer:print(3, 1, cache.feedback.style(fit(cache.feedback.text, frame.width - 4)))
  else
    look.hints(footer, 1, hints, most)
  end

  cache.content_width = content.width
  if cache.helping then
    return look.help(content, help)
  end
  local has_side = frame.width >= wide
  if has_side then
    local divider, side
    content, side = content:cut_left(frame.width - side_width)
    divider, side = side:cut_left(1)
    look.divider(divider)
    draw_side(self, side)
    cache.content_width = content.width
  end
  draw_plan(self, content, has_side)
end

local function mouse(self, event)
  local cache = self.cache
  if not cache.rows or cache.input or cache.approving or cache.helping then
    return
  elseif event.kind == "wheel" then
    move_to(self, cache.cursor + (event.dy > 0 and 1 or -1))
  elseif event.kind == "press" and event.x <= cache.content_width and event.y > 3 then
    local row = cache.rows[cache.top + event.y - 4]
    if row and row.element then
      cache.feedback = nil
      cache.comment = row.comment and row.comment.id
      move_to(self, row.element)
    end
  end
end

rex.block_type {
  name = "com.bensuskins.plans.review",
  title = "Review a plan",
  description = "One plan from Claude Code, with comments and approval. Takes options.session.",

  create = function(self)
    local cache = self.cache
    cache.cursor, cache.top, cache.page = 1, 1, 10
    cache.turn, cache.pending = 0, 0
    open_reviews[self.id] = self
    refresh(self)
  end,

  close = function(self)
    self.cache.closed = true
    open_reviews[self.id] = nil
  end,

  key = function(self, event)
    local cache = self.cache
    if cache.input then
      cache.feedback = nil
      list.input_key(self, event)
    elseif cache.approving then
      cache.approving = false
      if event.key == "enter" and can_answer(self) then
        answer(self, "approve", {}, "Approved. Claude is building it")
      end
    elseif cache.helping then
      cache.helping = false
    elseif keys[event.key] and (cache.plan or event.key == "q") then
      cache.feedback = nil
      if event.key ~= "r" and event.key ~= "e" and event.key ~= "x" and event.key ~= "n" and event.key ~= "p" then
        cache.comment = nil
      end
      keys[event.key](self)
    end
    if not cache.closed then
      self:redraw()
    end
  end,

  on = {
    mouse = function(self, event)
      mouse(self, event)
      self:redraw()
    end,
    paste = function(self, event)
      if self.cache.input then
        self.cache.input.field:insert((event.text:gsub("%s*[\r\n]+%s*", " ")))
        self:redraw()
      end
    end,
  },
  draw = draw,
}

rex.every(2, function()
  for _, self in pairs(open_reviews) do
    refresh(self)
  end
end)
