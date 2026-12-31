-- Command palette actions that pick a pull request, or one of its files, and
-- open it in the review block.

local palette = {}

local files_flavor = "com.bensuskins.dotfiles.files"

-- register takes the rex-prs path and the bounds of a quick look.
function palette.register(options)
  local function fetch(arguments)
    local argv = { options.command }
    for _, argument in ipairs(arguments) do
      argv[#argv + 1] = argument
    end
    local result, err = rex.exec(argv, { timeout = 25 })
    if not result then
      error(err, 0)
    elseif not result.ok then
      error(result.stderr:match("[^\r\n]+") or "rex-prs failed", 0)
    end
    return assert(rex.json.decode(result.stdout))
  end

  -- The saved lists open at once. The last item asks GitHub again.
  local function pick_pull_request(title)
    local source = "--json=saved"
    while true do
      local items, seen = {}, {}
      for _, view in ipairs { { "review-requested", "To review" }, { "mine", "Mine" } } do
        for _, item in ipairs(fetch({ source, "--view=" .. view[1] }).items) do
          if not seen[item.url] then
            seen[item.url] = true
            items[#items + 1] =
              { id = item.url, title = item.title, subtitle = item.subtitle, icon = "branch", detail = view[2] }
          end
        end
      end
      if #items == 0 and source == "--json=saved" then
        source = "--json=list"
      else
        items[#items + 1] = { id = "refresh", title = "Refresh from GitHub", icon = "clock" }
        local choice, why = rex.ui.pick { title = title, placeholder = "Filter pull requests", items = items }
        if choice ~= "refresh" then
          return choice, why
        end
        source = "--json=list"
      end
    end
  end

  -- Closing the prompt is an answer. Anything else should be visible.
  local function stop(why)
    if why ~= "cancelled" and why ~= "timeout" then
      error("Could not ask in the command palette: " .. tostring(why), 0)
    end
  end

  rex.action {
    name = "review_pull_request",
    title = "Review a Pull Request…",
    description = "Pick a pull request and read all its files in a new tab.",
    category = "repos",
    keywords = "pr diff files github",
    run = function(context)
      local url, why = pick_pull_request("Review a pull request")
      if not url then
        return stop(why)
      end
      assert(rex.session.new_window {
        session_id = context.session_id,
        window_label = "Review #" .. url:match("%d+$"),
        layout = rex.layout.block { flavor = files_flavor, options = { url = url } },
      })
    end,
  }

  rex.action {
    name = "quick_look_pull_request_file",
    title = "Quick Look: File in a Pull Request…",
    description = "Pick a pull request and a file, and see the whole file in a floating pane.",
    category = "repos",
    keywords = "pr open file preview github",
    run = function(context)
      local url, why = pick_pull_request("File in which pull request?")
      if not url then
        return stop(why)
      end
      local items = {}
      for _, file in ipairs(fetch({ "--json=files", "--url=" .. url }).files) do
        if #items < 2000 then -- The palette takes no more.
          items[#items + 1] = {
            id = file.path,
            title = file.path:match("[^/]+$"),
            subtitle = file.path,
            icon = "document",
            detail = "+" .. file.additions .. " −" .. file.deletions,
          }
        end
      end
      local path
      path, why = rex.ui.pick { title = "Quick look at a file", placeholder = "Filter changed files", items = items }
      if not path then
        return stop(why)
      end
      assert(rex.session.new_layer {
        session_id = context.session_id,
        bounds = options.bounds,
        focus = true,
        layout = rex.layout.block { flavor = files_flavor, options = { url = url, path = path, quick = true } },
      })
    end,
  }
end

return palette
