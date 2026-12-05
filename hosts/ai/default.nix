{
  config,
  lib,
  pkgs,
  agents,
  userInfo,
  ...
}:

{
  home = {
    inherit (userInfo) username;
    homeDirectory = "/home/${userInfo.username}";
    stateVersion = "26.11";
    packages = [ pkgs.neovim ];
    sessionVariables.EDITOR = "nvim";
    sessionPath = [
      "${config.home.homeDirectory}/.local/state/nix/profiles/ai-dev/bin"
      "${config.home.profileDirectory}/bin"
    ];

    file = {
      ".codex/AGENTS.md".text = agents.context.codex;
      ".claude/CLAUDE.md".source = ../../programs/agents/context/shared.md;
    }
    // lib.mapAttrs' (name: source: lib.nameValuePair ".codex/skills/${name}" { inherit source; }) (
      agents.skills // agents.reaSkills
    )
    // lib.mapAttrs' (
      name: source: lib.nameValuePair ".agents/skills/${name}" { inherit source; }
    ) agents.skills;
  };

  xdg.configFile.nvim.source = ../../programs/neovim;

  programs = {
    bash = {
      enable = true;
      package = null;
      bashrcExtra = ''
        . "${config.home.sessionVariablesPackage}/etc/profile.d/hm-session-vars.sh"
      '';
    };
    zsh = {
      enable = true;
      package = null;
      autosuggestion.enable = true;
      syntaxHighlighting.enable = true;
      shellAliases = {
        l = "eza -lah";
        ls = "eza";
        tree = "eza --tree --git-ignore";
        vi = "nvim";
        vim = "nvim";
      };
    };
    eza.enable = true;
    zoxide.enable = true;
    starship = import ../../modules/shared/starship.nix;
    git =
      (import ../../modules/shared/git.nix {
        inherit (userInfo) name email;
        signCommits = false;
      })
      // {
        package = null;
      };
  };
}
