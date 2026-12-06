{
  config,
  lib,
  pkgs,
  hostRole,
  agents,
  factoryPackage,
}:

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
      command = { "${pkgs.callPackage ./rex-package.nix { }}/bin/rex-prs" },
    }
    plugins.register {
      name = "repos_prs_review_requested",
      title = "Toggle pull requests to review",
      shortcut = "cmd+shift+r",
      category = "repos",
      command = { "${pkgs.callPackage ./rex-package.nix { }}/bin/rex-prs", "--view=review-requested" },
    }
  ''
  + lib.optionalString (hostRole == "personal") ''
    plugins.register {
      name = "software_factory",
      title = "Toggle Software Factory",
      shortcut = "cmd+shift+f",
      category = "repos",
      command = { "${factoryPackage}/bin/rex-factory" },
    }
  '';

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
