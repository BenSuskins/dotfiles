# dotfiles

Rebuild an Apple Silicon Mac with Nix, nix-darwin and Home Manager.
The active profile is `personal`. The `work` profile is a dormant template with placeholder account details.

## First setup

Install [Nix](https://nixos.org/download) with flakes enabled. The Determinate
installer manages Nix separately from nix-darwin on these Macs.

Clone here so the Neovim symlink and shell aliases resolve.

```sh
mkdir -p ~/workspace
git clone git@github.com:BenSuskins/dotfiles.git ~/workspace/dotfiles
cd ~/workspace/dotfiles
```

Check the username and Git email in [flake.nix](../flake.nix) against your
account.

Build first to check the configuration without activating it.

```sh
sudo nix run nix-darwin/master#darwin-rebuild -- build --flake .#personal
```

**Activation can remove unmanaged Homebrew apps and their data** because
cleanup uses `zap`. Review `brew list --cask` against the shared and profile
cask lists before switching.

```sh
sudo nix run nix-darwin/master#darwin-rebuild -- switch --flake .#personal
```

## Rex without Nix

On a Mac that cannot use Nix, this installs only the Rex blocks and the hook that
hands Claude's plans to them. Install `go`, `gh` and Claude Code first. Run it
again after each `git pull`.

```sh
~/workspace/dotfiles/programs/rex/install.sh
```

## Everyday changes

Open a new terminal. Run `rebuild` to build the current profile and `switch`
to apply it. Both aliases use `~/workspace/dotfiles`.

- Edit [shared settings](../modules/shared/) for both Macs.
- Put only additions in [personal](../modules/personal/).
  [home.nix](../modules/shared/home.nix) combines each list with its shared
  defaults and selects Dock entries.
- The [repos CLI](../programs/repos/) and [Rex plugins](../programs/rex/) each keep their Nix build alongside their Go source.
- Edit [Neovim](../programs/neovim/) directly. Restart Neovim to pick up changes.

See [troubleshooting](TROUBLESHOOTING.md), [security](SECURITY.md) and
[license](../LICENSE). Based on [dustinlyons/nixos-config](https://github.com/dustinlyons/nixos-config).
