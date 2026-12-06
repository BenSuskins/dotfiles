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
4. Add a Nix package for the command. Use [the PR package](../../modules/shared/rex-package.nix)
   as a reference. Register the executable in [the Rex config](../../modules/shared/files.nix)
   with a unique action name and shortcut.
5. Run `go test ./...` from `programs/rex`. Run the command in a terminal and
   check that the Rex shortcut opens and closes its split.

Read [the SDK contract](sdk/plugin.go) for the content and action types.
