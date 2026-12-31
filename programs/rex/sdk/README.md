# Rex Plugin SDK

The SDK provides a Bubble Tea dashboard with a responsive list, scrollable
details, keyboard navigation, refresh, and optional copy and open actions.
Use it in a standalone CLI or launch that CLI in a Rex terminal split.

Implement [Source](plugin.go) to supply items and detail sections. Plain text
is the default. Set `Format: sdk.Markdown` on a section or detail entry when its
content contains Markdown. The SDK renders and wraps it for the terminal pane.
Use semantic tones for states such as success, warning, or failure. The SDK
renders the glyphs and colors. Implement [Actions](plugin.go) to handle copy
and open, or pass `nil` to hide those actions.

```go
import "github.com/BenSuskins/dotfiles/programs/rex/sdk"

// Inside your CLI entry point, with a context and your port implementations.
err := sdk.Run(ctx, "My links", source, actions)
```

For a Rex custom block, use `sdk.Cache` to keep the last list and
`sdk.WriteJSON` to print lists and details. [rex_list.lua](../blocks/rex_list.lua)
draws them.

Follow the [plugin guide](../AGENTS.md) to package and register a plugin.
