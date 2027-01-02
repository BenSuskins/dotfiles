-- All Rex actions, shortcuts and blocks. init.lua calls this with the paths of
-- this computer: Nix writes that file, or install.sh where there is no Nix.
--
--   source      the folder of this file
--   bin         the folder with rex-prs, rex-today, rex-ideas and rex-plans
--   claude      the Claude Code program
--   workspace   the folder that holds the repositories
return function(paths)
  local plugins = dofile(paths.source .. "/plugins.lua")
  plugins.register {
    name = "repos_prs",
    title = "Toggle my open pull requests",
    shortcut = "cmd+shift+g",
    category = "repos",
    command = { paths.bin .. "/rex-prs" },
  }
  plugins.register {
    name = "repos_prs_review_requested",
    title = "Toggle pull requests to review",
    shortcut = "cmd+shift+r",
    category = "repos",
    command = { paths.bin .. "/rex-prs", "--view=review-requested" },
  }
  -- Trial: both lists as custom blocks. Older versions of Rex have no block
  -- plugins, so they keep only the dashboards above.
  if rex.plugin then
    -- The blocks can give their rows to Claude Code or to its coordinator.
    local claude = { paths.claude }
    local coordinator = paths.source .. "/coordinator.md"
    local claude_flag = "--claude=" .. claude[1]
    local workspace_flag = "--workspace=" .. paths.workspace
    -- "i" saves an idea from any block.
    local ideas = { paths.bin .. "/rex-ideas", claude_flag, workspace_flag }
    -- Claude hands its plans to this program. See claude.nix.
    local plans = { paths.bin .. "/rex-plans", claude_flag }
    rex.plugin {
      name = "com.bensuskins.dotfiles",
      module = "pull_requests",
      settings = {
        command = { paths.bin .. "/rex-prs", claude_flag, workspace_flag },
        claude = claude,
        coordinator = coordinator,
        ideas = ideas,
      },
    }
    plugins.register {
      name = "repos_prs_block",
      title = "Toggle my open pull requests (block)",
      shortcut = "cmd+alt+g",
      category = "repos",
      flavor = "com.bensuskins.dotfiles.mine",
    }
    plugins.register {
      name = "repos_prs_review_block",
      title = "Toggle pull requests to review (block)",
      shortcut = "cmd+alt+r",
      category = "repos",
      flavor = "com.bensuskins.dotfiles.review",
    }
    plugins.register {
      name = "quick_look_reviews",
      title = "Quick Look: Pull Requests to Review",
      category = "repos",
      keywords = "pr github",
      flavor = "com.bensuskins.dotfiles.review",
      options = { quick = true },
      floating = true,
    }
    dofile(paths.source .. "/review_palette.lua").register {
      command = paths.bin .. "/rex-prs",
      bounds = plugins.quick_look_bounds,
    }

    -- Trial: a Claude Code coordinator with its background sessions.
    rex.plugin {
      name = "com.bensuskins.threads",
      module = "threads",
      settings = { command = claude, ideas = ideas, plans = plans },
    }
    dofile(paths.source .. "/claude_threads.lua").register {
      command = claude,
      instructions = coordinator,
      current_folder = plugins.current_folder,
      shortcut = "cmd+alt+t",
    }

    -- Trial: what needs me now, from Linear, GitHub and those sessions.
    rex.plugin {
      name = "com.bensuskins.today",
      module = "today",
      settings = {
        command = { paths.bin .. "/rex-today", claude_flag, workspace_flag },
        claude = claude,
        coordinator = coordinator,
        ideas = ideas,
        plans = plans,
      },
    }
    plugins.register {
      name = "today",
      title = "Toggle Today",
      shortcut = "cmd+alt+l",
      category = "today",
      keywords = "linear issues tickets",
      flavor = "com.bensuskins.today.list",
    }
    plugins.register {
      name = "quick_look_today",
      title = "Quick Look: Today",
      category = "today",
      keywords = "linear issues tickets",
      flavor = "com.bensuskins.today.list",
      options = { quick = true },
      floating = true,
    }

    -- Trial: ideas for each repository, to give to Claude or the coordinator.
    rex.plugin {
      name = "com.bensuskins.ideas",
      module = "ideas",
      settings = {
        command = ideas,
        claude = claude,
        coordinator = coordinator,
        plans = plans,
      },
    }
    plugins.register {
      name = "ideas",
      title = "Toggle Ideas",
      shortcut = "cmd+alt+i",
      category = "ideas",
      keywords = "todo claude coordinator threads",
      flavor = "com.bensuskins.ideas.list",
      per_folder = true,
      side = "before",
      ratio = 0.27,
    }

    -- Trial: plans that Claude waits on, to read, comment on and approve.
    rex.plugin {
      name = "com.bensuskins.plans",
      module = "plans",
      settings = {
        command = plans,
        claude = claude,
        coordinator = coordinator,
        ideas = ideas,
      },
    }
    plugins.register {
      name = "plans",
      title = "Toggle Plans",
      shortcut = "cmd+alt+p",
      category = "plans",
      keywords = "claude review comments approve",
      flavor = "com.bensuskins.plans.list",
    }
  end
end
