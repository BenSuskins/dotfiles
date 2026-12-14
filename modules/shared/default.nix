{ config, pkgs, ... }:

{
  imports = [
    ./home.nix
    ./fonts.nix
    ./nix-gc.nix
    ./system.nix
  ];

  nix = {
    package = pkgs.nix;
    enable = false;
  };

  homebrew.taps = builtins.attrNames config.nix-homebrew.taps;

  security.pam.services.sudo_local.touchIdAuth = true;

  nixpkgs = {
    config = {
      allowUnfree = true;
      allowBroken = true;
      allowInsecure = false;
      allowUnsupportedSystem = true;
    };
  };
}
