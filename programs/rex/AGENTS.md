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
- [blocks/today.lua](blocks/today.lua) declares the Today list (`cmd+alt+l`),
  with data from `rex-today`. See [Today](#today-trial).
- [blocks/ideas.lua](blocks/ideas.lua) is a list of ideas for each repository
  (`cmd+alt+i`), with data from `rex-ideas`. See [Ideas](#ideas-trial).
- [blocks/rex_look.lua](blocks/rex_look.lua) holds the colors, cards, key hints
  and other parts that give every block the same look. Use it for new blocks.
- [review_palette.lua](review_palette.lua) adds the command palette actions. It
  runs with `init.lua`, not in the block process.

### Add a block with a list

Go loads, caches and changes the data. Lua says what a row holds.

1. Implement `sdk.CachedSource`, keep the last list with `sdk.Cache`, and print
   it with `sdk.WriteJSON`. Set `Layout` on a section to draw it as checks,
   paths or a discussion. `Data` on an item carries any other fields to Lua.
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

## Today (trial)

`cmd+alt+l` lists what needs you, from your assigned Linear issues, your pull
requests and reviews, and the Claude threads that wait for you.
[internal/today](internal/today/today.go) decides what shows, in which group,
and why. An issue and its open pull request share a row, found by the link in
Linear or by the issue's identifier in the pull request's title.

The only thing that the block changes in Linear is the status of an issue. The key
needs read and write access for that, and read access for the rest. Without a
key it shows the other sources and says that the key is missing. To add one:

1. Create a personal API key in Linear under **Settings > Security & access**.
2. Run `security add-generic-password -U -s rex-linear -a "$USER" -w` and paste
   the key at the prompt. This keeps it in the macOS keychain, out of this
   repository and the shell history.

`v` switches between the list and a board with the workflow states as columns.
The board also has issues of future cycles and those completed in the last seven
days. The threads block has the same key. A list block gets a board when it
sets `column`; see [blocks/rex_board.lua](blocks/rex_board.lua).

`shift` with `←` or `→` moves a card to the next column, and `m` lists every
status of the issue's team. The whole team sees the change. The card moves once
Linear has accepted it.

`a` starts work on an issue. It asks for a repository in `~/workspace` and
remembers the last one for each Linear team. Enter runs `claude --bg` there with
the ticket, its links and its comments. Tab gives the ticket to the coordinator
of that repository instead. An issue finds its agent by the identifier in the
session's name, so keep it there. Claude Code must trust the folder first, which
it asks when you run `claude` there once.

`LINEAR_API_KEY` replaces the keychain if it is set. The last list, with issue
titles, is saved in `~/Library/Caches/repos/today-v2.json`, readable only by you.

## Ideas (trial)

`cmd+alt+i` opens the ideas of the repository that the focused terminal is in.
Tick some with `space`, and send them to Claude with `c` or to Codex with `x`.
Codex shows only where `programs.codex` is on. Enter opens the agent's session.
[internal/ideas](internal/ideas/store.go) saves the list and follows the agents.

- Each idea gets one agent and one worktree, in `.claude/worktrees/idea-…` on a
  branch of the same name. It starts from the remote's default branch. The block
  hides that folder from `git status` through `.git/info/exclude`.
- The line counts compare the worktree with the commit it started from, and
  leave out what came in from the default branch.
- Claude runs as a background session, so its ideas also show in the threads
  block. Codex has none, so each idea opens a tab. Codex reports the end of a
  turn through `notify`, which replaces your own `notify` setting in that
  session. A turn that changed nothing counts as a question.
- When you delete an idea, its session, worktree and branch stay. Remove them
  with `claude rm`, `git worktree remove` and `git branch -d`.
- The lists are in `~/.local/state/rex-ideas`, on this Mac only.
