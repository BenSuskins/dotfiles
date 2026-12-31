local plugins = {}

function plugins.register(plugin)
  local function toggle(context)
    local session = assert(context.session_id, "Open a local Rex session first")
    local listing = assert(rex.session.list_blocks { session_id = session })
    for _, block in ipairs(listing.blocks) do
      if block.label == plugin.name and block.placement ~= "detached" then
        return assert(rex.call("block.close", {
          session_id = session,
          block_id = block.block_id,
        }))
      end
    end

    -- A plugin is a custom block (flavor) or a program in a terminal (command).
    local layout = plugin.flavor and rex.layout.block { flavor = plugin.flavor }
      or rex.layout.block {
        flavor = "com.superlogical.terminal.shell",
        options = {
          command = plugin.command,
          shell = "none",
        },
      }
    local split = assert(rex.session.new_split {
      session_id = session,
      anchor_id = context.block_id,
      direction = "horizontal",
      side = "after",
      focus = true,
      layout = layout,
    })
    local block = split.block_ids[1]
    local labeled, err = rex.session.set_block_label {
      session_id = session,
      block_id = block,
      label = plugin.name,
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
    run = toggle,
  }
  rex.bind(plugin.shortcut, plugin.name)
end

return plugins
