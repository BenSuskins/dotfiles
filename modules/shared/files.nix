{
  config,
  lib,
  pkgs,
  hostRole,
  agents,
}:

let
  rexPrs = pkgs.callPackage ../../programs/rex/rex-prs.nix { };
  claudeCode = pkgs.callPackage ../../programs/rex/claude.nix { inherit rexPrs; };
in
{
  # A symlink into the working copy, not a copy in the Nix store. Editing a Lua
  # file takes effect the next time Neovim starts, with no rebuild and no
  # `git add`. The cost is that this path is hard-coded: a fresh machine must
  # clone the repo here before the link resolves.
  ".config/nvim".source =
    config.lib.file.mkOutOfStoreSymlink "${config.home.homeDirectory}/workspace/dotfiles/programs/neovim";

  ".config/rex/init.lua".text = ''
    dofile("${../../programs/rex}/config.lua") {
      source = "${../../programs/rex}",
      bin = "${rexPrs}/bin",
      claude = "${lib.getExe claudeCode}",
      workspace = "${config.home.homeDirectory}/workspace",
    }
  '';
  "Library/Application Support/com.mitchellh.ghostty" = {
    source = ../../programs/ghostty;
    recursive = true;
  };
}
# Rex loads block modules from the directory that holds init.lua.
// lib.mapAttrs' (
  name: _:
  lib.nameValuePair ".config/rex/${name}" { source = ../../programs/rex/blocks + "/${name}"; }
) (builtins.readDir ../../programs/rex/blocks)
// lib.optionalAttrs (hostRole == "personal") {
  ".ssh/config".source = ../../programs/ssh/config;
}
# The cross-harness Agent Skills convention, for harnesses without a
# home-manager module of their own.
// lib.mapAttrs' (
  name: source: lib.nameValuePair ".agents/skills/${name}" { inherit source; }
) agents.skills
