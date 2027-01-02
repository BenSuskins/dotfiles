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
   as a reference. Register the executable in [the Rex config](config.lua)
   with a unique action name and shortcut.
5. Run `go test ./...` from `programs/rex`. Run the command in a terminal and
   check that the Rex shortcut opens and closes its split.

Read [the SDK contract](sdk/plugin.go) for the content and action types.

## Without Nix

[install.sh](install.sh) installs the blocks and the plan hook on a Mac that
cannot use Nix. It needs `go`, `git`, `gh` and `claude`, and it must run again
after each `git pull`. It writes to `~/.config/rex` and
`~/.local/share/rex-tools`, and adds the hook to `~/.claude/settings.json`.
`./install.sh --remove-hook` takes the hook out.

Both ways call [config.lua](config.lua), so add shortcuts and blocks there. A new
program also goes in the loop of `install.sh` and in [rex-prs.nix](rex-prs.nix).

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
- [blocks/plans.lua](blocks/plans.lua) lists the plans that Claude waits on
  (`cmd+alt+p`) and opens one to comment on, with data from `rex-plans`. See
  [Plans](#plans-trial).
- [blocks/rex_agents.lua](blocks/rex_agents.lua) gives a row to Claude or to the
  coordinator. See [the two choices](#claude-or-the-coordinator).
- [blocks/rex_look.lua](blocks/rex_look.lua) holds the colors, tones, key hints
  and other parts that give every block the same look. Use it for new blocks.
- [blocks/rex_cards.lua](blocks/rex_cards.lua) draws the cards and their buttons.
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
   See [the look](#the-look-of-a-list) for the tones and the shared keys.
3. For any other block, use [blocks/rex_kit.lua](blocks/rex_kit.lua) to run
   commands, open tabs and links, and show feedback.
4. Register it in [the Rex config](config.lua) with
   `rex.plugin` and `plugins.register`. Files in `blocks/` are installed on
   their own.

[RexKit](https://github.com/ZBGC/rexkit) needs Rex 1.1.0-preview.4 and brings
its own look and helper processes, so the blocks do not use it.

### The look of a list

Each item is a quiet solid card. A colored icon gives its state, and the
line below the title starts with the reason, such as "CI failed". Do not repeat the state anywhere else:
Ben found bars, filled badges and counts in every color too busy. Only the
selected card has a colored edge, its time and its buttons.
Every block uses a color for the same thing:

| Tone       | Color | Meaning                         |
| ---------- | ----- | ------------------------------- |
| `negative` | pink  | failed, blocked, or deletes     |
| `warning`  | yellow | waits for your answer          |
| `positive` | green | finished or ready               |
| `info`     | cyan  | in progress, and the main action |
| `neutral`  | gray  | not started                     |

Give an icon as well, so that nobody depends on the color. The buttons also take
a click, and replace the key hints of the other actions, which stay in `?`. Cards get space below
their text when the pane is tall enough.

These keys come with `list.block`:

- `space` ticks an item. An action with `many` then gets all ticked items.
- `i` opens a box for a new idea, which goes to [Ideas](#ideas-trial). `tab`
  changes the repository. The plugin's settings need `ideas`.
- `z` shows the finished items, which are one line until then. Set `fold` on
  their group.
- `f` and `b` scroll the details.

Use `list.ask` for any other line of text. `rex.ui.pick` needs the Rex app, and
`list.pick` does not.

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

`t` and `T` give an issue to Claude or the coordinator, with its links and its
comments. They ask for a repository and remember the last one for each Linear
team. See [the two choices](#claude-or-the-coordinator).

`LINEAR_API_KEY` replaces the keychain if it is set. The last list, with issue
titles, is saved in `~/Library/Caches/repos/today-v2.json`, readable only by you.

## Claude or the coordinator

Every block with work in it has the same two keys, in this order:

- `t` starts a Claude Code background session on the selected row.
- `T` gives the row to the coordinator of its repository, and opens one if needed.

[blocks/rex_agents.lua](blocks/rex_agents.lua) holds the keys, the labels and the
steps. [internal/handoff](internal/handoff/handoff.go) finds the repository and
starts the session. To add them to a block, answer `--json=folders`, `start` and
`brief` in its data program, and call `agents.actions`.

- With ticked rows, Claude starts a session for each one. The coordinator gets
  one message for each repository. The person chooses a repository at most once.
- A row finds its session by the identifier in the session's name: `ENG-12`,
  `IDEA-7` or `shop #42`. Keep it there. If there is a session already, `t` opens it.
- A pull request opens its session in a tab. Claude reads the pull request and
  then waits. It changes, pushes and comments only when asked. The file review
  has the keys too.
- The clone of a pull request's repository is found in `~/workspace` by its
  remote. Its folder can have any name.
- Claude Code must trust the folder first. It asks when you run `claude` there
  once.

## Ideas (trial)

`cmd+alt+i` opens the ideas of the repository that the focused terminal is in.
[internal/ideas](internal/ideas/store.go) saves the list and finds the threads.

- `i` adds an idea from any list, and `e` edits one here. `--json=folders` names
  the repositories.
- Threads from before the idea was last sent do not count for it.
- When you delete an idea, its threads and their work stay.
- The lists are in `~/.local/state/rex-ideas`, on this Mac only.

## Plans (trial)

`cmd+alt+p` lists the plans that Claude Code finished in plan mode. Comment on
any part of one with `c`, and press `s` to send the comments to the session that
wrote it. The new version replaces the old one, with a green bar at each change.
`a` approves the plan.

- [claude.nix](claude.nix) adds a hook to `claude` with `--settings`, so the
  user's own settings files stay as they are. Sessions that were started before,
  or with another `claude`, hand over no plans. Without Nix, the hook is in
  `~/.claude/settings.json` instead. If a session has both, the second one does nothing.
- The hook waits for the answer while Claude Code shows its own question. The
  first answer counts, so the terminal still works. [hook.go](internal/planreview/hook.go)
  has the steps.
- An answer counts as sent only once the hook has taken it. If Claude has moved
  on, the comments stay unsent.
- After an approval here, Claude edits in the mode that the session had before
  the plan. That is usually the one that asks before each edit.
- To open what a thread waits for, call `kit.answer_thread`. It opens the plan
  if there is one. The plugin's settings need `plans`.
- Plans and comments are in `~/.local/state/rex-plans`, on this Mac only.
  Finished ones go after 30 days, unless a comment was never sent.
