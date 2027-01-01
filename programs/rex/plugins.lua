local plugins = {}

plugins.quick_look_bounds = { 0.08, 0.06, 0.84, 0.88 }

-- The repository that holds the pane's working directory, or the directory.
-- Nil when the pane is not a terminal.
function plugins.current_folder(context)
  local running = context.block_id
    and rex.call("block.method", {
      session_id = context.session_id,
      block_id = context.block_id,
      method = "process",
    })
  local program = running and (running.foreground or running.child)
  local folder = program and program.cwd
  if not folder or folder == "" then
    return nil
  end
  local result = rex.exec({ "git", "-C", folder, "rev-parse", "--show-toplevel" }, { timeout = 5 })
  folder = result and result.ok and result.stdout:match("[^\r\n]+") or folder
  -- A thread works in a worktree of the project it belongs to.
  return folder:match("^(.+)/%.claude/worktrees/") or folder
end

-- With plugin.per_folder, each repository has a block of its own, which gets the
-- folder as options.cwd. plugin.side and plugin.ratio place the split.
function plugins.register(plugin)
  local function toggle(context)
    local session = assert(context.session_id, "Open a local Rex session first")
    local listing = assert(rex.session.list_blocks { session_id = session })
    local label, options = plugin.name, plugin.options
    if plugin.per_folder then
      local folder = plugins.current_folder(context)
      for _, block in ipairs(listing.blocks) do
        -- The focused block may be the one to close.
        if block.block_id == context.block_id and block.label:sub(1, #label + 1) == label .. " " then
          folder = block.label:sub(#label + 2)
        end
      end
      assert(folder, "Focus a terminal in the project's folder first")
      label, options = label .. " " .. folder, { cwd = folder }
    end
    for _, block in ipairs(listing.blocks) do
      if block.label == label and block.placement ~= "detached" then
        return assert(rex.call("block.close", {
          session_id = session,
          block_id = block.block_id,
        }))
      end
    end

    -- A plugin is a custom block (flavor) or a program in a terminal (command).
    local layout = plugin.flavor and rex.layout.block { flavor = plugin.flavor, options = options }
      or rex.layout.block {
        flavor = "com.superlogical.terminal.shell",
        options = {
          command = plugin.command,
          shell = "none",
        },
      }
    if plugin.floating then
      -- The layout holds the label, so the next toggle finds this block.
      layout.block.label = label
      return assert(rex.session.new_layer {
        session_id = session,
        bounds = plugins.quick_look_bounds,
        focus = true,
        layout = layout,
      })
    end
    local split = assert(rex.session.new_split {
      session_id = session,
      anchor_id = context.block_id,
      direction = "horizontal",
      side = plugin.side or "after",
      ratio = plugin.ratio,
      focus = true,
      layout = layout,
    })
    local block = split.block_ids[1]
    local labeled, err = rex.session.set_block_label {
      session_id = session,
      block_id = block,
      label = label,
    }
    if not labeled then
      rex.call("block.close", { session_id = session, block_id = block })
      error(err)
    end
    return split
  end

  rex.action {
    name = plugin.name,
    title = plugin.title,
    category = plugin.category or "plugins",
    keywords = plugin.keywords,
    run = toggle,
  }
  if plugin.shortcut then
    rex.bind(plugin.shortcut, plugin.name)
  end
end

return plugins
