-- Every changed file of one pull request, as one long diff. Open it with
-- options.url, and options.path to start at one file, shown whole.
--
-- rex-prs loads the diff, keeps unsent comments on disk and sends the review.
-- Nothing reaches GitHub until the reviewer confirms in the send panel.

local shared = require("rex_prs_shared")
local style, run, fetch, fit = shared.style, shared.run, shared.fetch, shared.fit
local open_command = rex.settings.open_command or { "/usr/bin/open" }
-- The login shell finds Neovim and its language servers.
local editor_command = rex.settings.editor_command or { "/bin/zsh", "-lic", 'exec nvim "$@"', "nvim" }

local wide = 100 -- Columns needed to show the file list beside the diff.
local gutter = 9 -- Columns for the cursor, the line number and the change bar.
local card = 76 -- The widest a comment gets.
local most_wraps = 20 -- Rows that one line can take, for minified files.

local marks = {
  added = { "+", style.positive },
  removed = { "−", style.negative },
  renamed = { "→", style.accent },
}

local help = {
  { "↑ ↓", "move by line" },
  { "space b", "move by page" },
  { "n p", "next and previous change" },
  { "] [", "next and previous file" },
  { "enter", "fold or unfold the file" },
  { "tab", "file list, in a narrow pane" },
  {},
  { "v", "mark the file as viewed" },
  { "f", "whole file, or only the changes" },
  { "e", "open the file in Neovim" },
  { "o", "open the pull request in the browser" },
  {},
  { "c", "comment on this line" },
  { "x", "delete a comment that is not sent" },
  { "s", "send the review" },
  { "r", "load the newest commits" },
  { "q", "close" },
}

local events = {
  a = { event = "APPROVE", label = "Approve", style = style.positive },
  c = { event = "COMMENT", label = "Comment", style = style.accent },
  r = { event = "REQUEST_CHANGES", label = "Request changes", style = style.negative },
}

local function line_place(line)
  if line.kind == "-" then
    return line.old, "LEFT"
  end
  return line.new, "RIGHT"
end

local function text_of(line)
  local text = ""
  for _, span in ipairs(line.text) do
    text = text .. span[1]
  end
  return text
end

local function is_viewed(self, file)
  return self.cache.review.progress.viewed[file.path] == file.sha
end

-- Rows -----------------------------------------------------------------------

-- The whole file with the diff merged in, so removed lines stay in view.
local function merge(diff, whole)
  local lines, position, shift = {}, 1, 0
  local function fill(last)
    while position <= last and whole[position] do
      local line = whole[position]
      lines[#lines + 1] = { kind = " ", old = position - shift, new = position, text = line.text, outside = true }
      position = position + 1
    end
  end
  for _, line in ipairs(diff) do
    if line.kind == "@" then
      fill((line.new or 0) - 1)
    else
      if line.new then
        fill((line.new or 0) - 1)
        position = line.new + 1
      end
      shift = shift + (line.kind == "+" and 1 or line.kind == "-" and -1 or 0)
      lines[#lines + 1] = line
    end
  end
  fill(#whole)
  return lines
end

local function comments_by_place(self, file)
  local places = {}
  local function add(comment, draft)
    local key = comment.line > 0 and comment.side .. comment.line or "lost"
    places[key] = places[key] or {}
    table.insert(places[key], { comment = comment, draft = draft })
  end
  for _, comment in ipairs(file.comments) do
    add(comment)
  end
  for _, comment in ipairs(self.cache.review.progress.comments) do
    if comment.path == file.path then
      add(comment, true)
    end
  end
  return places
end

-- All files become one flat list of rows, so moving and drawing stay simple.
local function build_rows(self)
  local cache = self.cache
  local rows, starts = {}, {}
  local code_width = math.max(10, cache.diff_width - gutter)
  local width = math.min(card, code_width) - 4
  local function add(row)
    rows[#rows + 1] = row
  end
  for index, file in ipairs(cache.review.files) do
    starts[index] = #rows + 1
    add { type = "file", file = index }
    if file.open then
      add { type = "rule", file = index }
      local places = comments_by_place(self, file)
      local function add_comments(key)
        for _, entry in ipairs(places[key] or {}) do
          local head = entry.draft and "✎ Not sent yet" or entry.comment.author or "Unknown account"
          if key == "lost" then
            head = head .. ", its line has changed"
          end
          local function add_card(part, text)
            add { type = "comment", file = index, entry = entry, part = part, text = text, width = width + 4 }
          end
          add_card("top", head)
          for paragraph in (entry.comment.body .. "\n"):gmatch("(.-)\r?\n") do
            paragraph = paragraph:gsub("%c", " ")
            for _, part in ipairs(paragraph == "" and { "" } or rex.text.wrap(paragraph, width)) do
              add_card("middle", part)
            end
          end
          add_card("bottom")
        end
      end
      add_comments("lost")
      local lines = file.whole and file.merged or file.lines
      if file.note then
        add { type = "note", file = index, text = file.note }
      end
      if #lines == 0 then
        local reason = file.status == "renamed" and "Renamed without changes."
          or "GitHub sent no diff. The file is binary or too large. Press f for the whole file."
        add { type = "note", file = index, text = reason }
      end
      for _, line in ipairs(lines) do
        if line.kind == "@" then
          if (line.new or 0) > 1 then
            add { type = "hunk", file = index, line = line }
          end
        else
          line.width = line.width or rex.text.width(text_of(line))
          for part = 0, math.min(most_wraps, math.max(1, math.ceil(line.width / code_width))) - 1 do
            add { type = "line", file = index, line = line, from = part * code_width }
          end
          -- A context line has one number on each side, and a comment on either.
          if line.old and line.kind ~= "+" then
            add_comments("LEFT" .. line.old)
          end
          if line.new then
            add_comments("RIGHT" .. line.new)
          end
        end
      end
      add { type = "gap", file = index }
    end
  end
  cache.rows, cache.starts, cache.rows_width = rows, starts, cache.diff_width
end

local function current_row(self)
  return self.cache.rows and self.cache.rows[self.cache.cursor]
end

local function current_file(self)
  local row = current_row(self)
  if row then
    return self.cache.review.files[row.file], row.file
  end
end

local function move_to(self, position)
  local cache = self.cache
  if cache.rows and #cache.rows > 0 then
    cache.cursor = math.max(1, math.min(#cache.rows, position))
  end
end

-- Rebuilds the rows and puts the cursor back on the same line.
local function rebuild(self)
  local cache = self.cache
  local before = current_row(self)
  build_rows(self)
  if not before then
    return move_to(self, cache.cursor)
  end
  local position = cache.starts[before.file] or 1
  local last = (cache.starts[before.file + 1] or #cache.rows + 1) - 1
  local number, side
  if before.line then
    number, side = line_place(before.line)
  end
  for index = position, last do
    local row = cache.rows[index]
    if before.entry and row.entry and row.entry.comment == before.entry.comment then
      position = index
      break
    elseif number and row.type == "line" and row.from == 0 then
      local row_number, row_side = line_place(row.line)
      if row_side == side and row_number <= number then
        position = index
      end
    end
  end
  local offset = cache.cursor - cache.top
  move_to(self, position)
  cache.top = cache.cursor - offset
end

-- Loading and saving ---------------------------------------------------------

local function say(self, text, text_style)
  self.cache.feedback = { text = text, style = text_style or style.positive }
end

local function encode_progress(progress)
  return rex.json.encode {
    viewed = progress.viewed,
    comments = rex.json.array(progress.comments),
  }
end

-- One save runs at a time, so an older one can never win.
local function save(self)
  local cache = self.cache
  if cache.saving then
    cache.unsaved = true
    return
  end
  cache.saving, cache.unsaved = true, false
  local input = encode_progress(cache.review.progress)
  fetch(self, { "--json=progress", "--url=" .. cache.review.url }, function(_, err)
    cache.saving = false
    if err then
      say(self, "Could not save your progress: " .. err, style.negative)
    elseif cache.unsaved then
      save(self)
    end
  end, { input = input, keep = true })
end

local function show_whole(self, file)
  if file.whole then
    file.whole = false
    return rebuild(self)
  elseif file.status == "removed" then
    return say(self, "This pull request deletes the file, so the diff is all of it", style.warning)
  end
  file.open, file.whole = true, true
  if file.merged then
    return rebuild(self)
  end
  file.whole, file.note = false, "Loading the whole file…"
  rebuild(self)
  local review = self.cache.review
  fetch(self, { "--json=file", "--url=" .. review.url, "--head=" .. review.head, "--path=" .. file.path }, function(lines, err)
    if lines then
      file.merged, file.whole, file.note = merge(file.lines, lines), true, nil
    else
      file.note = "× " .. err
    end
    if self.cache.review == review then
      rebuild(self)
    end
  end)
end

local function load(self)
  local cache = self.cache
  if cache.loading then
    return
  elseif cache.saving or cache.sending then
    return say(self, "Still saving. Try again in a moment", style.warning)
  end
  cache.loading, cache.error, cache.changed = true, nil, false
  fetch(self, { "--json=files", "--url=" .. tostring(self.options.url) }, function(review, err)
    cache.loading, cache.error = false, err
    if not review then
      return
    end
    local previous = cache.review
    -- What was typed or marked during this load is newer than the loaded copy.
    if previous and (cache.changed or cache.prompt) then
      if previous.head ~= review.head then
        return say(self, "There are newer commits. Press r to load them", style.warning)
      end
      review.progress = previous.progress
    elseif previous and previous.head ~= review.head then
      say(self, "Loaded newer commits", style.warning)
    end
    local known = {}
    for _, file in ipairs(previous and previous.files or {}) do
      known[file.path] = file
    end
    cache.review = review
    for index, file in ipairs(review.files) do
      local old = known[file.path]
      if old and old.sha == file.sha then
        file.open = old.open
      else
        file.open = not is_viewed(self, file) and not file.generated
      end
      if not previous and file.path == self.options.path then
        cache.start = index
      end
    end
    rebuild(self)
    if cache.start then
      move_to(self, cache.starts[cache.start])
      cache.top = cache.cursor
      show_whole(self, review.files[cache.start])
      cache.start = nil
    end
  end)
end

-- Actions --------------------------------------------------------------------

local function change_progress(self)
  self.cache.changed = true
  save(self)
end

local function go_to_file(self, index)
  local cache = self.cache
  if cache.starts and cache.starts[index] then
    move_to(self, cache.starts[index])
    cache.top = cache.cursor
  end
end

local function step_file(self, by)
  local _, index = current_file(self)
  if index then
    if by < 0 and current_row(self).type ~= "file" then
      by = 0 -- First go to the top of this file.
    end
    go_to_file(self, index + by)
  end
end

-- A change is a run of added and removed lines.
local function step_change(self, by)
  local rows = self.cache.rows or {}
  local function changed(position)
    local row = rows[position]
    return row and row.type == "line" and row.line.kind ~= " "
  end
  local position = self.cache.cursor + by
  while rows[position] and not (changed(position) and not changed(position - 1)) do
    position = position + by
  end
  if rows[position] then
    move_to(self, position)
    local cache = self.cache
    -- Show what follows a change, not only its first line.
    if position < cache.top or position > cache.top + cache.page * 2 / 3 then
      cache.top = position - math.floor(cache.page / 4)
    end
  end
end

local function toggle_viewed(self)
  local file, index = current_file(self)
  if not file then
    return
  end
  local viewed = self.cache.review.progress.viewed
  if is_viewed(self, file) then
    viewed[file.path], file.open = nil, true
    build_rows(self)
    go_to_file(self, index)
  else
    viewed[file.path], file.open = file.sha, false
    build_rows(self)
    go_to_file(self, math.min(index + 1, #self.cache.review.files))
  end
  change_progress(self)
end

local function toggle_open(self)
  local file, index = current_file(self)
  if file then
    file.open = not file.open
    build_rows(self)
    go_to_file(self, index)
  end
end

local function ask(self, prompt)
  prompt.field = rex.tui.field { text = prompt.text or "" }
  self.cache.prompt = prompt
end

local function write_comment(self)
  local row = current_row(self)
  if not row then
    return
  end
  local progress, file = self.cache.review.progress, self.cache.review.files[row.file]
  if row.entry and row.entry.draft then
    local comment = row.entry.comment
    return ask(self, {
      title = "Edit comment",
      text = comment.body,
      done = function(text)
        if text ~= "" then
          comment.body = text
          rebuild(self)
          change_progress(self)
        end
      end,
    })
  end
  local line = row.line or row.entry and row.entry.comment
  if not line or row.type == "hunk" then
    return say(self, "Move to a line to comment on it", style.warning)
  elseif line.outside then
    return say(self, "GitHub only takes comments on lines in the diff", style.warning)
  end
  local number, side, code = line.line, line.side, line.code
  if row.line then
    number, side = line_place(line)
    code = text_of(line)
  elseif number == 0 then
    return
  else
    -- An answer to a comment. Find the text of the line that it is on.
    for _, candidate in ipairs(file.lines) do
      if (side == "LEFT" and candidate.old or side ~= "LEFT" and candidate.new) == number and candidate.kind ~= "@" then
        code = text_of(candidate)
      end
    end
  end
  ask(self, {
    title = "Comment on line " .. number,
    done = function(text)
      if text ~= "" then
        progress.comments[#progress.comments + 1] =
          { path = file.path, line = number, side = side, body = text, code = code }
        rebuild(self)
        change_progress(self)
      end
    end,
  })
end

local function delete_comment(self)
  local row = current_row(self)
  if not row or not row.entry or not row.entry.draft then
    return say(self, "Only a comment that is not sent can be deleted", style.warning)
  end
  local comments = self.cache.review.progress.comments
  for index, comment in ipairs(comments) do
    if comment == row.entry.comment then
      table.remove(comments, index)
      break
    end
  end
  rebuild(self)
  change_progress(self)
end

local function send(self, choice, text)
  local cache = self.cache
  local review = cache.review
  local input = rex.json.encode {
    event = choice.event,
    head = review.head,
    body = text,
    comments = rex.json.array(review.progress.comments),
  }
  cache.sending = true
  fetch(self, { "--json=submit", "--url=" .. review.url }, function(_, err)
    cache.sending = false
    if err then
      return say(self, "Not sent: " .. err, style.negative)
    end
    review.progress.comments = {}
    cache.changed = false
    say(self, "Review sent: " .. choice.label)
    load(self) -- Shows the sent comments as GitHub has them.
  end, { input = input, keep = true })
end

local function start_sending(self)
  local cache = self.cache
  if cache.sending or cache.saving or cache.loading then
    return say(self, "Still busy. Try again in a moment", style.warning)
  elseif cache.review then
    cache.choosing = true
  end
end

local function choose_event(self, key)
  self.cache.choosing = false
  local choice = events[key]
  if not choice then
    return
  end
  ask(self, {
    title = choice.label .. ", with a message",
    hint = "send to GitHub",
    done = function(text) send(self, choice, text) end,
  })
end

local function open_editor(self)
  local cache = self.cache
  local file = current_file(self)
  if not file then
    return
  elseif file.status == "removed" then
    return say(self, "This pull request deletes the file", style.warning)
  elseif cache.checking_out then
    return
  end
  -- A removed line has no place in the file, so use the nearest one above.
  local number = 1
  for position = cache.cursor, cache.starts[select(2, current_file(self))], -1 do
    local line = cache.rows[position].line
    if line and line.new and line.new > 0 then
      number = line.new
      break
    end
  end
  cache.checking_out = true
  say(self, "Getting the repository for Neovim…", style.muted)
  local review = cache.review
  fetch(self, { "--json=checkout", "--url=" .. review.url, "--head=" .. review.head }, function(result, err)
    cache.checking_out = false
    if err then
      return say(self, "Could not open Neovim: " .. err, style.negative)
    end
    self:after(0, function()
      local argv = {}
      for _, part in ipairs(editor_command) do
        argv[#argv + 1] = part
      end
      argv[#argv + 1] = "+" .. number
      argv[#argv + 1] = result.directory .. "/" .. file.path
      local opened, problem = shared.open_tab(self, {
        flavor = "com.superlogical.terminal.shell",
        options = { command = argv, shell = "none", cwd = result.directory },
      }, file.path:match("[^/]+$"))
      if opened then
        cache.feedback = nil
      else
        say(self, "Could not open Neovim: " .. tostring(problem), style.negative)
      end
      self:redraw()
    end)
  end, { timeout = 300 })
end

local function open_browser(self)
  local url = self.cache.review and self.cache.review.url
  if url and url:match("^https://github%.com/") then
    run(self, open_command, { url .. "/files" }, function(_, err)
      if err then
        say(self, "Could not open the browser: " .. err, style.negative)
      end
    end)
  end
end

local function by_rows(amount)
  return function(self) move_to(self, self.cache.cursor + amount) end
end

local function by_page(direction)
  return function(self)
    local cache = self.cache
    move_to(self, cache.cursor + direction * cache.page)
    cache.top = cache.top + direction * cache.page
  end
end

local keys = {
  up = by_rows(-1),
  down = by_rows(1),
  space = by_page(1),
  b = by_page(-1),
  home = function(self) move_to(self, 1) end,
  ["end"] = function(self) move_to(self, #(self.cache.rows or {})) end,
  n = function(self) step_change(self, 1) end,
  p = function(self) step_change(self, -1) end,
  ["]"] = function(self) step_file(self, 1) end,
  ["["] = function(self) step_file(self, -1) end,
  tab = function(self) self.cache.listing = not self.cache.listing end,
  enter = function(self)
    if self.cache.listing then
      self.cache.listing = false
    else
      toggle_open(self)
    end
  end,
  v = toggle_viewed,
  f = function(self)
    local file = current_file(self)
    if file then
      show_whole(self, file)
    end
  end,
  e = open_editor,
  c = write_comment,
  x = delete_comment,
  s = start_sending,
  o = open_browser,
  r = load,
  ["?"] = function(self) self.cache.helping = true end,
  q = function(self) self:close() end,
  esc = function(self)
    if self.options.quick then
      self:close()
    end
  end,
}
keys.k, keys.j = keys.up, keys.down
keys.pagedown, keys.pageup = keys.space, keys.b
keys["shift+/"] = keys["?"] -- Its name before 1.1.0-preview.4.

-- Drawing --------------------------------------------------------------------

-- Printing clears the background, so this returns the edited parts to color last.
local function draw_code(frame, y, line, from)
  local x, skip, edits = gutter + 1, from, {}
  for _, span in ipairs(line.text) do
    local text, class = span[1], span[2]
    if skip > 0 then
      local width = rex.text.width(text)
      if width <= skip then
        skip, text = skip - width, ""
      else
        text = text:sub(#rex.text.truncate(text, skip) + 1)
        skip = 0
      end
    end
    local room = frame.width - x + 1
    if room < 1 then
      break
    elseif text ~= "" then
      text = rex.text.truncate(text, room)
      local edited = class:sub(-1) == "!"
      -- Removed code has no syntax colors, so the new code stands out.
      local text_style = line.kind == "-" and style.muted or style[edited and class:sub(1, -2) or class]
      local start = x
      x = frame:print(x, y, text_style and text_style(text) or text)
      if edited and x > start then
        edits[#edits + 1] = { start, x - start }
      end
    end
  end
  return edits
end

-- The folder is quiet and the name is bold.
local function draw_path(frame, x, y, path, room, viewed)
  local name = path:match("[^/]+$")
  local folder = path:sub(1, #path - #name)
  name = fit(name, room)
  local rest = room - rex.text.width(name)
  if rex.text.width(folder) > rest then
    folder = rest > 4 and "…" .. rex.text.truncate_left(folder, rest - 1) or ""
  end
  return frame:print(x, y, style.muted(folder), viewed and style.muted(name) or style.heading(name))
end

local function counts_of(file)
  local parts = {}
  if file.additions > 0 then
    parts[#parts + 1] = style.positive("+" .. file.additions)
  end
  if file.deletions > 0 then
    parts[#parts + 1] = style.negative((#parts > 0 and " " or "") .. "−" .. file.deletions)
  end
  local width = (file.additions > 0 and #tostring(file.additions) + 1 or 0)
    + (file.deletions > 0 and #tostring(file.deletions) + 1 or 0) + (#parts > 1 and 1 or 0)
  return parts, width
end

local function draw_file_header(self, frame, y, file)
  local viewed = is_viewed(self, file)
  local state = viewed and "✓ viewed" or file.whole and "whole file" or file.generated and "generated" or ""
  local counts, width = counts_of(file)
  local room = frame.width - width - rex.text.width(state) - 9
  frame:print(3, y, style.faint(file.open and "▾" or "▸"))
  draw_path(frame, 5, y, file.path, room, viewed)
  counts[#counts + 1] = "  "
  frame:print_right(y, viewed and style.positive(state) or style.muted(state), "  ", unpack(counts))
end

local function draw_rule(frame, y)
  frame:print(3, y, style.rule(("─"):rep(math.max(0, frame.width - 4))))
end

local function draw_card(frame, y, row)
  local edge = row.entry.draft and style.accent or style.faint
  local x, width = gutter + 1, row.width
  if row.part == "top" then
    local title = fit(row.text, width - 6)
    local line = ("─"):rep(math.max(0, width - rex.text.width(title) - 5))
    frame:print(x, y, edge("╭─ "), row.entry.draft and style.accent(title) or style.heading(title), edge(" " .. line .. "╮"))
  elseif row.part == "bottom" then
    frame:print(x, y, edge("╰" .. ("─"):rep(width - 2) .. "╯"))
  else
    frame:print(x, y, edge("│ "), fit(row.text, width - 4))
    frame:print(x + width - 1, y, edge("│"))
  end
end

local function draw_row(self, frame, y, row, is_cursor)
  local line = row.line
  if row.type == "file" then
    draw_file_header(self, frame, y, self.cache.review.files[row.file])
  elseif row.type == "rule" then
    draw_rule(frame, y)
  elseif row.type == "hunk" then
    frame:print(6, y, style.faint(fit("⋯   " .. text_of(line), frame.width - 6)))
  elseif row.type == "note" then
    frame:print(gutter + 1, y, style.muted(fit(row.text, frame.width - gutter)))
  elseif row.type == "comment" then
    draw_card(frame, y, row)
  elseif row.type == "line" then
    if row.from == 0 then
      frame:print(3, y, (is_cursor and style.muted or style.faint)(("%4d"):format(line_place(line))))
    end
    local edits = draw_code(frame, y, line, row.from)
    if line.kind ~= " " then
      local added = line.kind == "+"
      frame:print(gutter - 1, y, added and style.positive("▎") or style.negative("▎"))
      local _, code = frame:row(y):cut_left(gutter - 2)
      code:apply(is_cursor and style.cursor or added and style.added or style.removed)
      for _, edit in ipairs(edits) do
        local _, rest = frame:row(y):cut_left(edit[1] - 1)
        local words = rest:cut_left(edit[2])
        words:apply(added and style.added_word or style.removed_word)
      end
    end
  end
  if is_cursor then
    if row.type == "line" and line.kind ~= " " then
      local numbers = frame:row(y):cut_left(gutter - 2)
      numbers:apply(style.cursor)
    else
      frame:row(y):apply(style.cursor)
    end
    frame:print(1, y, style.accent("▌"))
  end
end

local function draw_diff(self, frame)
  local cache = self.cache
  if cache.rows_width ~= cache.diff_width then
    rebuild(self)
  end
  local header, body = frame:cut_top(2)
  cache.page = math.max(1, body.height - 2)
  -- Keep two rows around the cursor, and no empty rows at the end.
  local margin = math.min(2, math.floor((body.height - 1) / 2))
  local at_file = current_row(self) and current_row(self).type == "file"
  cache.top = math.min(cache.top, cache.cursor - (at_file and 0 or margin))
  cache.top = math.max(cache.top, cache.cursor - body.height + 1 + margin)
  cache.top = math.max(1, math.min(cache.top, #cache.rows - body.height + 1))
  local first = cache.rows[cache.top]
  if first and first.type ~= "file" and first.type ~= "gap" then
    draw_file_header(self, header, 1, cache.review.files[first.file])
    draw_rule(header, 2)
  else
    body = frame -- The file's own header is in view.
  end
  cache.body_top = frame.height - body.height
  for y = 1, body.height do
    local position = cache.top + y - 1
    local row = cache.rows[position]
    if not row then
      break
    end
    draw_row(self, body, y, row, position == cache.cursor)
  end
end

-- Folders are headings, so each path shows once.
local function list_rows(files)
  local rows, folder = {}, nil
  for index, file in ipairs(files) do
    local name = file.path:match("[^/]+$")
    local parent = file.generated and "Generated" or file.path:sub(1, #file.path - #name - 1)
    if parent == "" then
      parent = "Top folder"
    end
    if parent ~= folder then
      if folder then
        rows[#rows + 1] = {}
      end
      rows[#rows + 1], folder = { folder = parent }, parent
    end
    rows[#rows + 1] = { file = index, name = name }
  end
  return rows
end

local function draw_files(self, frame)
  local cache = self.cache
  local files = cache.review.files
  local _, selected = current_file(self)
  cache.review.list = cache.review.list or list_rows(files)
  local rows, at = cache.review.list, 1
  for position, row in ipairs(rows) do
    if row.file == (selected or 1) then
      at = position
    end
  end
  local first = math.max(1, math.min(at - math.floor(frame.height / 2), #rows - frame.height + 1))
  cache.list_first = first
  local waiting = {}
  for _, comment in ipairs(cache.review.progress.comments) do
    waiting[comment.path] = (waiting[comment.path] or 0) + 1
  end
  for y = 1, math.min(frame.height, #rows) do
    local row = rows[first + y - 1]
    if row.folder then
      local folder = row.folder
      if rex.text.width(folder) > frame.width - 4 then
        folder = "…" .. rex.text.truncate_left(folder, frame.width - 5)
      end
      frame:print(3, y, style.muted(folder))
    elseif row.file then
      local file = files[row.file]
      local viewed, is_selected = is_viewed(self, file), row.file == selected
      local mark = viewed and { "✓", style.positive } or marks[file.status] or { "·", style.muted }
      local count = waiting[file.path] and "✎ " .. waiting[file.path] or #file.comments > 0 and "● " .. #file.comments or ""
      local name = fit(row.name, frame.width - 8 - rex.text.width(count))
      frame:print(3, y, mark[2](mark[1]), " ",
        viewed and style.muted(name) or is_selected and style.heading(name) or name)
      if count ~= "" then
        frame:print_right(y, waiting[file.path] and style.accent(count) or style.muted(count), "  ")
      end
      if is_selected then
        frame:row(y):apply(style.cursor)
        frame:print(1, y, style.accent("▌"))
      end
    end
  end
end

local function draw_help(frame)
  frame:print(3, 1, style.heading("Keys"))
  for index, entry in ipairs(help) do
    if entry[1] and index + 2 <= frame.height then
      frame:print(3, index + 2, style.accent(rex.text.pad(entry[1], 9)), fit(entry[2], frame.width - 12))
    end
  end
end

local function draw_hints(frame, y, hints)
  local x = 3
  for _, hint in ipairs(hints) do
    if x + rex.text.width(hint[1] .. hint[2]) + 1 <= frame.width then
      x = frame:print(x, y, style.heading(hint[1]), " ", style.muted(hint[2])) + 3
    end
  end
end

local function draw_footer(self, frame)
  local cache = self.cache
  if cache.prompt then
    frame:print(3, 1, style.accent(fit(cache.prompt.title, frame.width - 3)))
    local _, field = frame:row(2):cut_left(2)
    field:field(cache.prompt.field)
    draw_hints(frame, 3, { { "enter", cache.prompt.hint or "save" }, { "esc", "cancel" } })
  elseif cache.choosing then
    local count = #cache.review.progress.comments
    local what = count == 0 and "Send a review" or count == 1 and "Send a review with 1 comment"
      or "Send a review with " .. count .. " comments"
    frame:print(3, 1, style.accent(fit(what, frame.width - 3)))
    draw_hints(frame, 3, { { "a", "approve" }, { "c", "comment only" }, { "r", "request changes" }, { "esc", "cancel" } })
  elseif cache.sending then
    frame:print(3, 1, style.muted("Sending the review…"))
  elseif cache.feedback then
    frame:print(3, 1, cache.feedback.style(fit(cache.feedback.text, frame.width - 3)))
  else
    local row = current_row(self)
    local hints = { { "v", "viewed" }, { "f", "whole file" }, { "c", "comment" }, { "e", "Neovim" }, { "s", "send" }, { "?", "all keys" } }
    if cache.helping then
      hints = { { "any key", "back" } }
    elseif row and row.entry and row.entry.draft then
      hints = { { "c", "edit" }, { "x", "delete" }, { "s", "send" }, { "?", "all keys" } }
    elseif frame.width < wide then
      hints = { { "tab", "files" }, { "v", "viewed" }, { "c", "comment" }, { "s", "send" }, { "?", "all keys" } }
    end
    draw_hints(frame, 1, hints)
  end
end

local function draw(self, frame)
  local cache = self.cache
  cache.frame_width = frame.width
  if frame.width < 20 or frame.height < 8 then
    return
  end
  local header, body = frame:cut_top(3)
  local review = cache.review
  if not review then
    local text = cache.error and "× " .. cache.error .. "  (r to retry)" or "Loading every changed file…"
    header:print(3, 1, (cache.error and style.negative or style.muted)(fit(text, frame.width - 2)))
    return
  end

  local viewed, additions, deletions = 0, 0, 0
  for _, file in ipairs(review.files) do
    viewed = viewed + (is_viewed(self, file) and 1 or 0)
    additions, deletions = additions + file.additions, deletions + file.deletions
  end
  local progress = " " .. viewed .. " of " .. #review.files .. " viewed  "
  local bar = frame.width >= 70 and 16 or 0
  local filled = #review.files > 0 and math.floor(bar * viewed / #review.files) or 0
  if viewed > 0 and bar > 0 then
    filled = math.max(1, filled)
  end
  header:print(3, 1, style.heading(fit(review.title:gsub("%c", " "), frame.width - #progress - bar - 5)))
  header:print_right(1, (viewed == #review.files and style.positive or style.accent)(("━"):rep(filled)),
    style.rule(("━"):rep(bar - filled)), style.muted(progress))
  local repository, number = review.url:match("github%.com/[^/]+/([^/]+)/pull/(%d+)")
  local right = cache.loading and "refreshing…  " or ""
  local count = #review.progress.comments
  if count > 0 then
    right = "✎ " .. count .. " not sent  "
  end
  local problem = cache.error or review.notice ~= "" and review.notice
  local x = header:print(3, 2, style.muted(repository .. " #" .. number .. "   "),
    style.positive("+" .. additions), " ", style.negative("−" .. deletions), "   ")
  if problem then
    header:print(x, 2, style.warning(fit(problem, frame.width - x - rex.text.width(right) - 1)))
  end
  header:print_right(2, (count > 0 and style.accent or style.muted)(right))

  local content, footer, _ = body:cut_bottom((cache.prompt or cache.choosing) and 4 or 2)
  _, footer = footer:cut_top(1)
  cache.content_top = 3
  local side = frame.width >= wide
  if side then
    local list_width = math.min(44, math.floor(frame.width * 0.3))
    local list, rule
    list, content = content:cut_left(list_width)
    rule, content = content:cut_left(1)
    for y = 1, rule.height do
      rule:print(1, y, style.rule("│"))
    end
    draw_files(self, list)
    cache.list_width = list_width
  else
    cache.list_width = cache.listing and frame.width or 0
  end
  cache.diff_width = content.width
  if cache.helping then
    draw_help(content)
  elseif cache.listing and not side then
    draw_files(self, content)
  elseif #review.files == 0 then
    content:print(2, 2, style.muted("This pull request changes no files."))
  else
    draw_diff(self, content)
  end
  draw_footer(self, footer)
end

local function review_row(self, y)
  local list = self.cache.review.list
  return list and list[self.cache.list_first + y - 1]
end

local function mouse(self, event)
  local cache = self.cache
  if not cache.rows or cache.prompt or cache.choosing or cache.helping then
    return
  elseif event.kind == "wheel" then
    local by = event.dy > 0 and 3 or -3
    cache.top = cache.top + by
    move_to(self, cache.cursor + by)
  elseif event.kind == "press" then
    cache.feedback = nil
    local y = event.y - cache.content_top
    if y < 1 then
      return
    elseif event.x <= cache.list_width then
      local row = review_row(self, y)
      if row and row.file then
        go_to_file(self, row.file)
        cache.listing = false
      end
    elseif y > cache.body_top and cache.rows[cache.top + y - cache.body_top - 1] then
      move_to(self, cache.top + y - cache.body_top - 1)
      if current_row(self).type == "file" then
        toggle_open(self)
      end
    end
  end
end

rex.block_type {
  name = "com.bensuskins.dotfiles.files",
  title = "Review pull request files",
  description = "Every changed file of one pull request, with comments and approval. Takes options.url.",

  create = function(self)
    local cache = self.cache
    cache.cursor, cache.top, cache.page = 1, 1, 10
    cache.diff_width, cache.list_width = 80, 0
    load(self)
  end,

  close = function(self) self.cache.closed = true end,

  key = function(self, event)
    local cache = self.cache
    local prompt = cache.prompt
    if prompt then
      if event.key == "esc" then
        cache.prompt = nil
      elseif event.key == "enter" then
        cache.prompt = nil
        prompt.done((prompt.field.text:gsub("^%s+", ""):gsub("%s+$", "")))
      else
        prompt.field:key(event)
      end
    elseif cache.choosing then
      choose_event(self, event.key)
    elseif cache.helping then
      cache.helping = false
    else
      cache.feedback = nil
      -- In the narrow file list, the arrows step through files.
      if cache.listing and cache.frame_width < wide and (event.key == "up" or event.key == "k") then
        go_to_file(self, (select(2, current_file(self)) or 1) - 1)
      elseif cache.listing and cache.frame_width < wide and (event.key == "down" or event.key == "j") then
        go_to_file(self, (select(2, current_file(self)) or 1) + 1)
      elseif keys[event.key] and (cache.review or event.key == "r" or event.key == "q") then
        keys[event.key](self)
      end
    end
    if not cache.closed then
      self:redraw()
    end
  end,

  on = {
    mouse = mouse,
    paste = function(self, event)
      if self.cache.prompt then
        self.cache.prompt.field:insert((event.text:gsub("%s*[\r\n]+%s*", " ")))
      end
    end,
  },

  draw = draw,
}
