# Rex plugin guide

The Rex SDK owns the dashboard layout, keybindings, glyphs, colors, and refresh.
Each plugin owns its data source and runs as a standalone executable.

## Add a plugin

1. Implement `sdk.Source`. Return an `sdk.List` from `List` and typed
   `sdk.Section` values from `Details`. Keep content plain text by default and
   set `Format: sdk.Markdown` for Markdown bodies. Use semantic `sdk.Tone`
   values. Honor the context in both methods.
2. Implement `sdk.CachedSource` if the plugin has a saved list. Keep storage in
   the plugin and give the SDK a scope that identifies the account or data set.
   Supply `sdk.Actions` if items can be copied or opened.
3. Add a command under `cmd/<name>/` and call `sdk.Run` with the source and
   actions. Follow [the PR command](cmd/rex-prs/main.go) and
   [its source](internal/pullrequests/github.go).
4. Add a Nix package for the command. Use [the PR package](rex-prs.nix)
   as a reference. Register the executable in [the Rex config](../../modules/shared/files.nix)
   with a unique action name and shortcut.
5. Run `go test ./...` from `programs/rex`. Run the command in a terminal and
   check that the Rex shortcut opens and closes its split.

Read [the SDK contract](sdk/plugin.go) for the content and action types.

## Custom blocks (trial)

The blocks need Rex 1.1.0, whose block API is a preview with no documentation.
`rex-prs --json=...` supplies their data and does their work on GitHub.

- [blocks/pull_requests.lua](blocks/pull_requests.lua) declares the list of
  your own pull requests (`cmd+alt+g`) and the review list (`cmd+alt+r`).
- [blocks/review_files.lua](blocks/review_files.lua) draws every changed file of
  one pull request, and sends the review.
- [blocks/rex_look.lua](blocks/rex_look.lua) holds the colors, cards, key hints
  and other parts that give every block the same look. Use it for new blocks.
- [review_palette.lua](review_palette.lua) adds the command palette actions. It
  runs with `init.lua`, not in the block process.

### Add a block with a list

Go loads, caches and changes the data. Lua says what a row holds.

1. Implement `sdk.CachedSource`, keep the last list with `sdk.Cache`, and print
   it with `sdk.WriteJSON`. Set `Layout` on a section to draw it as checks,
   paths or a discussion.
2. Declare the block with `list.block` from
   [blocks/rex_list.lua](blocks/rex_list.lua). The top of that file lists its
   fields. It handles groups, keys, mouse, refresh, details, errors and help.
   [blocks/threads.lua](blocks/threads.lua) is an example without details.
3. For any other block, use [blocks/rex_kit.lua](blocks/rex_kit.lua) to run
   commands, open tabs and links, and show feedback.
4. Register it in [the Rex config](../../modules/shared/files.nix) with
   `rex.plugin` and `plugins.register`. Files in `blocks/` are installed on
   their own.

[RexKit](https://github.com/ZBGC/rexkit) needs Rex 1.1.0-preview.4 and brings
its own look and helper processes, so the blocks do not use it.

Rules for a block:

- Never call `rex.exec` in a block callback. It holds up the block's keys and
  redraws until the command exits. Use `kit.run` or `kit.fetch`.
- Do not call Rex from a `fetch` callback, because 1.1.0-preview.2 cannot pause
  there. Use `self:after(0, ...)`.
- `rex config check` validates the entry. `rex server logs` shows Lua errors and
  names any field Rex does not know.
- `rex config reload` restarts the plugin and keeps its open blocks.

## Claude coordinator and threads (trial)

`cmd+alt+t` opens a tab with a Claude Code session told to act as a coordinator
([coordinator.md](coordinator.md)) and [blocks/threads.lua](blocks/threads.lua),
which lists the project's background sessions from `claude agents --json`.
[claude_threads.lua](claude_threads.lua) lays out the tab.

- Before Rex 1.1.0-preview.4, a plugin must attach to a session before it can
  list blocks or open tabs. Detach afterwards, or the plugin controls the size
  of the panes it opened.
- Do not read `~/.claude/jobs`. Claude Code documents it as unstable.
- [blocks/rex_look.lua](blocks/rex_look.lua) holds the colors and drawing shared
  by the blocks. Use it instead of adding styles to a block.
