// Package rexplugin provides the shared Bubble Tea dashboard for Rex plugins.
package rexplugin

import "context"

// Source supplies dashboard content. Methods run asynchronously and should honor
// the supplied context.
type Source interface {
	List(context.Context) (List, error)
	Details(context.Context, Item) ([]Section, error)
}

// Actions handles the selected item outside the TUI. Pass nil to New to omit
// the copy and open shortcuts. Methods may run concurrently.
type Actions interface {
	Copy(context.Context, Item) error
	Open(context.Context, Item) error
}

// List is the result of loading or refreshing the dashboard.
type List struct {
	Items   []Item
	Summary string // Optional summary above the list. Defaults to the item count.
	Notice  string // Optional source warning shown near the footer.
}

// Item is a selectable dashboard row.
type Item struct {
	Title    string
	Subtitle string
	URL      string
	Badge    Badge   // Optional item state, shown after the other statuses.
	Statuses []Badge // Optional indicators in display priority order.
}

// Badge displays a status label with a semantic color.
type Badge struct {
	Label string
	Tone  Tone
}

// Tone selects a semantic state from the SDK palette.
type Tone int

const (
	Neutral Tone = iota
	Positive
	Warning
	Negative
	Informational
)

// Section contains a heading, optional plain text, and optional entries.
type Section struct {
	Title   string
	Text    string
	Entries []DetailEntry // Rendered after Text in the given order.
}

// DetailEntry displays an optional state before its plain-text content.
type DetailEntry struct {
	Text  string
	Badge Badge
}
