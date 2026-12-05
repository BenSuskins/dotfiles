# Rex Plugin SDK

The SDK provides a Bubble Tea dashboard with a responsive list, scrollable
details, keyboard navigation, refresh, and optional copy and open actions.
Use it in a standalone CLI or launch that CLI in a Rex terminal split.

1. Implement [Source](plugin.go) to load your items and their detail sections.
   Return plain text for titles, metadata, and sections. Use an optional
   badge or a prioritized list of statuses alongside an item. Set a semantic
   tone for each status. The SDK owns the glyphs and palette for neutral,
   informational, positive, warning, and negative states. Use
   `Section.Entries` and `DetailEntry.Badge` for states in the detail body,
   such as the outcome of a check or a review.
2. Implement [Actions](plugin.go) to connect the dashboard to your clipboard
   and browser, or pass `nil` to hide those actions. Both ports receive the
   selected item and a context from the caller.
3. Run the model with Bubble Tea.

```go
import (
    tea "charm.land/bubbletea/v2"
    "github.com/BenSuskins/dotfiles/programs/repos/rexplugin"
)

// Inside your CLI entry point, with a context and your port implementations.
_, err := tea.NewProgram(
    rexplugin.New(ctx, "My links", source, actions),
    tea.WithContext(ctx),
).Run()
```

The SDK lives in the `programs/repos` Go module. Downstream Go modules can
import the package above once they have access to this repository and a
revision containing the SDK.

The [PR command](../prs.go) wires the
[GitHub source](../internal/pullrequests/github.go) to the
[macOS link actions](../internal/macoslinks/actions.go).
[Rex’s Lua registration helper](../../rex/plugins.lua) launches a command in
a terminal split. The dashboard also runs directly as `repos prs`.

Run `go test ./...` from `programs/repos`. The SDK tests use fake ports to
exercise the model without an authenticated account, browser, or clipboard.
