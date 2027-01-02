#!/bin/bash
# Installs the Rex blocks and the plan hook on a Mac without Nix. Run it again
# after each git pull. Where Nix manages Rex, it stops without a change.
#
#   ./install.sh                 installs or updates
#   ./install.sh --remove-hook   takes the hook out of your Claude Code settings
#
# REX_WORKSPACE is the folder with the repositories, ~/workspace if it is not set.
set -euo pipefail

source_folder="$(cd "$(dirname "$0")" && pwd)"
tools="$HOME/.local/share/rex-tools"
config="${XDG_CONFIG_HOME:-$HOME/.config}/rex"
workspace="${REX_WORKSPACE:-$HOME/workspace}"
mark="-- Written by programs/rex/install.sh. Changes here are lost."

fail() {
  echo "$1" >&2
  exit 1
}

if [[ "${1:-}" == "--remove-hook" ]]; then
  [[ -x "$tools/bin/rex-plans" ]] || fail "The hook is not installed."
  "$tools/bin/rex-plans" --remove-hook
  echo "Removed the hook. The blocks are still there."
  exit
elif [[ $# -gt 0 ]]; then
  fail "Usage: $0 [--remove-hook]"
fi

if [[ "$(readlink "$config/init.lua" || true)" == /nix/store/* ]]; then
  fail "Nix already manages Rex on this Mac. Use darwin-rebuild instead."
elif [[ -e "$config/init.lua" ]] && ! grep -qF -- "$mark" "$config/init.lua"; then
  fail "You have your own $config/init.lua. Move it away first, then run this again."
fi
for program in go git gh claude; do
  # type -P skips aliases and shell functions.
  type -P "$program" >/dev/null || fail "$program is missing. Install it first, then run this again."
done

mkdir -p "$tools/libexec" "$tools/bin" "$tools/source" "$config"
echo "Building the programs…"
(cd "$source_folder" && go build -o "$tools/libexec/" ./cmd/...)

# Rex can start without the PATH of a terminal, so each program gets its own.
path="$(dirname "$(type -P git)"):$(dirname "$(type -P gh)"):$(dirname "$(type -P claude)")"
if type -P node >/dev/null; then
  path="$path:$(dirname "$(type -P node)")" # For Claude Code from npm.
fi
wrap() {
  printf '#!/bin/sh\nPATH=%q:"$PATH" exec %q "$@"\n' "$path" "$2" >"$tools/bin/$1.new"
  chmod +x "$tools/bin/$1.new"
  mv "$tools/bin/$1.new" "$tools/bin/$1"
}
for program in rex-prs rex-today rex-ideas rex-plans; do
  wrap "$program" "$tools/libexec/$program"
done
wrap claude "$(type -P claude)"

# Copies, so that a git pull cannot change the blocks before the programs.
cp "$source_folder"/*.lua "$source_folder/coordinator.md" "$tools/source/"
cp "$source_folder"/blocks/*.lua "$config/"
cat >"$config/init.lua" <<LUA
$mark
dofile("$tools/source/config.lua") {
  source = "$tools/source",
  bin = "$tools/bin",
  claude = "$tools/bin/claude",
  workspace = "$workspace",
}
LUA

"$tools/bin/rex-plans" --install-hook="$tools/bin/rex-plans"
echo "Done. Restart Rex and your Claude sessions. The blocks need a preview version of Rex."
