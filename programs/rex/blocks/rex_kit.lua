-- What every block needs besides its look: commands, sessions and feedback.
-- rex_look.lua holds the look, and rex_list.lua a whole block with a list.

local look = require("rex_look")
local kit = {}

-- The argv of the program that supplies the data, from the rex.plugin entry.
local command = assert(rex.settings.command, "set settings.command to the argv of the data program")
local open_command = rex.settings.open_command or { "/usr/bin/open" }

-- Shows a line in the footer until the next key.
function kit.say(self, text, text_style)
  self.cache.feedback = { text = text, style = text_style or look.style.positive }
end

function kit.fail(self, text, err)
  kit.say(self, text .. ": " .. tostring(err), look.style.negative)
end

function kit.argv(base, arguments)
  local argv = {}
  for _, list in ipairs { base, arguments } do
    for _, part in ipairs(list) do
      argv[#argv + 1] = part
    end
  end
  return argv
end

-- Commands run in a module-level timer, not in block callbacks. A callback that
-- waits in rex.exec holds up every key and redraw of its block, and Rex stops
-- rex.exec.start commands as soon as the callback returns. Module timers run
-- one at a time, so a single pump runs all the commands side by side. It exits
-- when none are left.
local waiting, pumping = {}, false

local function finish(job, output, err)
  local ok, problem = pcall(job.done, output, err)
  if not ok then
    rex.log("error", "command callback failed: " .. tostring(problem))
  end
  job.block:redraw()
end

-- Do not wrap this in pcall. Before 1.1.0-preview.4, rex.sleep cannot pause
-- inside one.
local function pump()
  local running = {}
  while #waiting > 0 or #running > 0 do
    while #waiting > 0 do
      local job = table.remove(waiting, 1)
      local handle, err = rex.exec.start(job.argv, { timeout = job.options.timeout or 60, stdin = job.options.input })
      if handle then
        job.handle = handle
        running[#running + 1] = job
      else
        finish(job, nil, tostring(err))
      end
    end
    for index = #running, 1, -1 do
      local job = running[index]
      if job.block.cache.closed and not job.options.keep then
        job.handle:kill()
        table.remove(running, index)
      elseif not job.handle:running() then
        table.remove(running, index)
        local result, err = job.handle:wait()
        if not result then
          finish(job, nil, tostring(err))
        elseif result.timed_out then
          finish(job, nil, "timed out")
        elseif not result.ok then
          finish(job, nil, result.stderr:match("[^\r\n]+") or ("exit status " .. tostring(result.code)))
        else
          finish(job, result.stdout)
        end
      end
    end
    rex.sleep(0.05)
  end
  pumping = false
end

-- Runs a command beside the block and calls done(output) or done(nil, error).
-- The block must set self.cache.closed when it closes. options.input is sent to
-- the command, options.timeout replaces 60 seconds, and options.keep lets the
-- command finish after its block closes.
function kit.run(self, argv, done, options)
  waiting[#waiting + 1] = { block = self, argv = argv, done = done, options = options or {} }
  if not pumping then
    pumping = true
    rex.after(0, pump)
  end
end

-- Runs the data program with these arguments and calls done(value) with the
-- JSON that it prints, or done(nil, error).
function kit.fetch(self, arguments, done, options)
  kit.json(self, kit.argv(command, arguments), done, options)
end

-- The same for any command that prints JSON.
function kit.json(self, argv, done, options)
  kit.run(self, argv, function(output, err)
    if not output then
      return done(nil, err)
    end
    local ok, value = pcall(rex.json.decode, output)
    if ok and type(value) == "table" then
      done(value)
    else
      done(nil, argv[1]:match("[^/]+$") .. " returned invalid JSON")
    end
  end, options)
end

function kit.open_url(self, url)
  if not url:match("^https://") then
    return
  end
  kit.say(self, "Opening in browser")
  kit.run(self, kit.argv(open_command, { url }), function(_, err)
    if err then
      kit.fail(self, "Could not open link", err)
    else
      kit.say(self, "Opened in browser")
    end
  end)
end

-- Calls work(session_id, blocks) for the session that holds this block, and
-- returns its results. A block can move between sessions, so this looks each
-- time. It waits for the server, so use it from a key or self:after, never from
-- a done callback, and never inside a pcall.
function kit.with_session(self, work)
  local listing, err = rex.call("session.list", {})
  for _, session in ipairs(listing and listing.sessions or {}) do
    local target = { session_id = session.session_id }
    local open, problem = rex.call("session.list_blocks", target)
    -- Before 1.1.0-preview.4, only an attached client may use a session. It
    -- detaches after, or it would control the size of the panes it opened.
    local attached = not open and rex.call("session.attach", target)
    if attached then
      open, problem = rex.call("session.list_blocks", target)
    end
    local found, result = false, nil
    for _, block in ipairs(open and open.blocks or {}) do
      found = found or block.block_id == self.id
    end
    if found then
      result, problem = work(session.session_id, open.blocks)
    end
    if attached then
      rex.call("session.detach", target)
    end
    if found then
      return result, problem
    end
    err = err or problem
  end
  return nil, err or "this block is in no session"
end

-- Opens a block in a new tab beside this one. With a label, it goes to the tab
-- that already has this label instead. See kit.with_session for where to use it.
function kit.open_tab(self, block, title, label)
  return kit.with_session(self, function(session_id, blocks)
    for _, open in ipairs(blocks) do
      if label and open.label == label and open.placement ~= "detached" then
        return rex.call("session.focus_block", { session_id = session_id, block_id = open.block_id })
      end
    end
    local window, err = rex.session.new_window {
      session_id = session_id,
      window_label = look.fit(title, 60),
      layout = rex.layout.block(block),
    }
    if not window or not label then
      return window, err
    end
    return rex.session.set_block_label { session_id = session_id, block_id = window.block_ids[1], label = label }
  end)
end

-- Opens the file review of a pull request in a tab.
function kit.open_review(self, title, url)
  local opened, err = kit.open_tab(self, {
    flavor = "com.bensuskins.dotfiles.files",
    options = { url = url },
  }, "Review: " .. title)
  if not opened then
    kit.fail(self, "Could not open the review", err)
  end
  return opened
end

-- Opens a Claude Code background session in a tab. claude is the program's argv.
function kit.open_thread(self, claude, id, name, cwd)
  local opened, err = kit.open_tab(self, {
    flavor = "com.superlogical.terminal.shell",
    options = {
      command = kit.argv(claude, { "attach", id }),
      cwd = cwd,
      interactive = true,
    },
  }, name, "thread " .. id)
  if not opened then
    kit.fail(self, "Could not open the thread", err)
  end
  return opened
end

-- Opens the review of a plan in a tab.
function kit.open_plan(self, title, session)
  local opened, err = kit.open_tab(self, {
    flavor = "com.bensuskins.plans.review",
    options = { session = session },
  }, "Plan: " .. title, "plan " .. session)
  if not opened then
    kit.fail(self, "Could not open the plan", err)
  end
  return opened
end

-- Opens what a thread waits for: the review of its plan, or else the thread.
-- opened(result) is optional. The plugin's settings need plans, or this always
-- opens the thread.
function kit.answer_thread(self, claude, id, name, cwd, opened)
  local function open(plan)
    local result
    if plan and plan.found then
      result = kit.open_plan(self, plan.title, plan.session)
    else
      result = kit.open_thread(self, claude, id, name, cwd)
    end
    if opened then
      opened(result)
    end
  end
  if not rex.settings.plans then
    return open()
  end
  kit.json(self, kit.argv(rex.settings.plans, { "--json=find", "--session=" .. id }), function(plan)
    self:after(0, function()
      open(plan)
      if not self.cache.closed then
        self:redraw()
      end
    end)
  end, { timeout = 10 })
end

-- Goes to an open block by its ID. Returns nil if it is not in this session.
function kit.focus_id(self, id)
  return kit.with_session(self, function(session_id, blocks)
    for _, block in ipairs(blocks) do
      if block.block_id == id and block.placement ~= "detached" then
        return rex.call("session.focus_block", { session_id = session_id, block_id = id })
      end
    end
  end)
end

-- Goes to the open block with this label. Returns nil if there is none.
function kit.focus(self, label)
  return kit.with_session(self, function(session_id, blocks)
    for _, block in ipairs(blocks) do
      if block.label == label and block.placement ~= "detached" then
        return rex.call("session.focus_block", { session_id = session_id, block_id = block.block_id })
      end
    end
  end)
end

-- The label of a folder's coordinator.
function kit.coordinator_label(folder)
  return "coordinator " .. (folder:match("([^/]+)/*$") or folder)
end

-- Gives text to the coordinator of a folder. An open one gets it as a draft, so
-- the text cannot answer a question that Claude is asking. Otherwise this opens
-- one, with its threads beside it, that starts on the text. claude_threads.lua
-- finds these blocks by the same labels. options holds claude and instructions.
function kit.tell_coordinator(self, options, folder, text)
  local name = folder:match("([^/]+)/*$") or folder
  local result, err = kit.with_session(self, function(session_id, blocks)
    for _, block in ipairs(blocks) do
      if block.label == kit.coordinator_label(folder) and block.placement ~= "detached" then
        local target = { session_id = session_id, block_id = block.block_id }
        local sent, problem = rex.call("block.event", {
          session_id = session_id,
          block_id = block.block_id,
          event = { type = "paste", payload = { text = text } },
        })
        if not sent then
          return nil, problem
        end
        rex.call("session.focus_block", target)
        return "draft"
      end
    end
    local window, problem = rex.session.new_window {
      session_id = session_id,
      window_label = look.fit(name .. " threads", 60),
      layout = rex.layout.block {
        flavor = "com.superlogical.terminal.shell",
        options = {
          command = kit.argv(options.claude, {
            "--name", "Coordinator: " .. name,
            "--append-system-prompt-file", options.instructions,
            text,
          }),
          cwd = folder,
          interactive = true,
        },
      },
    }
    if not window then
      return nil, problem
    end
    local coordinator = window.block_ids[1]
    rex.session.set_block_label { session_id = session_id, block_id = coordinator, label = kit.coordinator_label(folder) }
    local split = rex.session.new_split {
      session_id = session_id,
      anchor_id = coordinator,
      direction = "horizontal",
      side = "after",
      ratio = 0.62,
      focus = false,
      layout = rex.layout.block { flavor = "com.bensuskins.threads.list", options = { cwd = folder } },
    }
    if split then
      rex.session.set_block_label { session_id = session_id, block_id = split.block_ids[1], label = "threads " .. name }
    end
    return "started"
  end)
  if not result then
    kit.fail(self, "Could not reach the coordinator", err)
  elseif result == "draft" then
    kit.say(self, "Pasted into the coordinator. Press enter there to send it")
  else
    kit.say(self, "Started a coordinator on it")
  end
  return result
end

return kit
