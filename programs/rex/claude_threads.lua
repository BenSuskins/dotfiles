-- One action opens a tab with a coordinator (a normal Claude Code session) on
-- the left and the threads block on the right, for the current pane's folder.

local threads = {}

-- Finds a pane by the start of its label.
local function placed(session, prefix)
  for _, block in ipairs(assert(rex.session.list_blocks { session_id = session }).blocks) do
    if (block.label .. " "):sub(1, #prefix + 1) == prefix .. " " and block.placement ~= "detached" then
      return block.block_id
    end
  end
end

local function base_name(folder)
  return folder:match("([^/]+)/*$") or folder
end

local function coordinator_layout(options, folder)
  local command = {}
  for _, part in ipairs(options.command) do
    command[#command + 1] = part
  end
  for _, part in ipairs {
    "--name", "Coordinator: " .. base_name(folder),
    "--append-system-prompt-file", options.instructions,
  } do
    command[#command + 1] = part
  end
  return rex.layout.block {
    flavor = "com.superlogical.terminal.shell",
    options = { command = command, cwd = folder, interactive = true },
  }
end

local function set_label(session, block, label)
  assert(rex.session.set_block_label { session_id = session, block_id = block, label = label })
end

function threads.register(options)
  rex.action {
    name = "claude_threads",
    title = "Open Claude coordinator and threads",
    category = "claude",
    run = function(context)
      local session = assert(context.session_id, "Open a local Rex session first")
      local folder = options.current_folder(context)
      local name = folder and base_name(folder)
      local coordinator = placed(session, name and "coordinator " .. name or "coordinator")
      assert(coordinator or folder, "Focus a terminal in the project's folder first")
      if coordinator then
        assert(rex.call("session.focus_block", { session_id = session, block_id = coordinator }))
      else
        local window = assert(rex.session.new_window {
          session_id = session,
          window_label = name .. " threads",
          layout = coordinator_layout(options, folder),
        })
        coordinator = window.block_ids[1]
        set_label(session, coordinator, "coordinator " .. name)
      end

      -- Also brings the list back after it was closed.
      if folder and not placed(session, "threads " .. name) then
        local split = assert(rex.session.new_split {
          session_id = session,
          anchor_id = coordinator,
          direction = "horizontal",
          side = "after",
          ratio = 0.62,
          focus = false,
          layout = rex.layout.block { flavor = "com.bensuskins.threads.list", options = { cwd = folder } },
        })
        set_label(session, split.block_ids[1], "threads " .. name)
      end
    end,
  }
  rex.bind(options.shortcut, "claude_threads")
end

return threads
