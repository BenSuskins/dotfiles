{
  config,
  lib,
  pkgs,
  hostRole,
  agents,
}:

let
  rexPrs = pkgs.callPackage ../../programs/rex/rex-prs.nix { };
in
{
  # A symlink into the working copy, not a copy in the Nix store. Editing a Lua
  # file takes effect the next time Neovim starts, with no rebuild and no
  # `git add`. The cost is that this path is hard-coded: a fresh machine must
  # clone the repo here before the link resolves.
  ".config/nvim".source =
    config.lib.file.mkOutOfStoreSymlink "${config.home.homeDirectory}/workspace/dotfiles/programs/neovim";

  ".config/rex/init.lua".text = ''
    local plugins = dofile("${../../programs/rex/plugins.lua}")
    plugins.register {
      name = "repos_prs",
      title = "Toggle my open pull requests",
      shortcut = "cmd+shift+g",
      category = "repos",
      command = { "${rexPrs}/bin/rex-prs" },
    }
    plugins.register {
      name = "repos_prs_review_requested",
      title = "Toggle pull requests to review",
      shortcut = "cmd+shift+r",
      category = "repos",
      command = { "${rexPrs}/bin/rex-prs", "--view=review-requested" },
    }
    -- Trial: the review list as a custom block. Older versions of Rex have no
    -- block plugins, so they keep only the dashboards above.
    if rex.plugin then
      rex.plugin {
        name = "com.bensuskins.dotfiles",
        module = "pull_requests",
        settings = { command = { "${rexPrs}/bin/rex-prs", "--view=review-requested" } },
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
      dofile("${../../programs/rex/review_palette.lua}").register {
        command = "${rexPrs}/bin/rex-prs",
        bounds = plugins.quick_look_bounds,
      }

      -- Trial: a Claude Code coordinator with its background sessions.
      local claude = { "claude" }
      rex.plugin {
        name = "com.bensuskins.threads",
        module = "threads",
        settings = { command = claude, path = "${config.home.homeDirectory}/.local/bin:/opt/homebrew/bin" },
      }
      dofile("${../../programs/rex/claude_threads.lua}").register {
        command = claude,
        instructions = "${../../programs/rex/coordinator.md}",
        shortcut = "cmd+alt+t",
      }
    end
  '';
  # Rex loads block modules from the directory that holds init.lua.
  ".config/rex/pull_requests.lua".source = ../../programs/rex/blocks/pull_requests.lua;
  ".config/rex/review_files.lua".source = ../../programs/rex/blocks/review_files.lua;
  ".config/rex/rex_look.lua".source = ../../programs/rex/blocks/rex_look.lua;
  ".config/rex/rex_prs_shared.lua".source = ../../programs/rex/blocks/rex_prs_shared.lua;
  ".config/rex/threads.lua".source = ../../programs/rex/blocks/threads.lua;

  "Library/Application Support/com.mitchellh.ghostty" = {
    source = ../../programs/ghostty;
    recursive = true;
  };
}
// lib.optionalAttrs (hostRole == "personal") {
  ".ssh/config".source = ../../programs/ssh/config;
}
# The cross-harness Agent Skills convention, for harnesses without a
# home-manager module of their own.
// lib.mapAttrs' (
  name: source: lib.nameValuePair ".agents/skills/${name}" { inherit source; }
) agents.skills
