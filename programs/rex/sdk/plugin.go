// Package sdk provides the data layer for Rex blocks, and the Bubble Tea
// dashboard for the plugins that run in a terminal.
package sdk

import (
	"context"
	"time"
)

// Source supplies dashboard content. Methods run asynchronously and should honor
// the supplied context.
type Source interface {
	List(context.Context) (List, error)
	Details(context.Context, Item) ([]Section, error)
}

// CachedSource can show a saved list before its live request completes.
type CachedSource interface {
	Source
	PrepareList(context.Context) ListRefresh
}

// ListRefresh scopes the visible list and supplies the next live load.
type ListRefresh struct {
	Scope string // Opaque identity. An empty scope cannot reuse previous rows.
	Saved *List
	Load  func(context.Context) (list List, scope string, err error)
}

// Actions handles the selected item outside the TUI. Pass nil to New to omit
// the copy and open shortcuts. Methods may run concurrently.
type Actions interface {
	Copy(context.Context, Item) error
	Open(context.Context, Item) error
}

// List is the result of loading or refreshing the dashboard.
type List struct {
	Items     []Item
	Summary   string    // Optional summary above the list. Defaults to the item count.
	Notice    string    // Optional source warning shown near the footer.
	UpdatedAt time.Time // Optional time of the last successful refresh.
}

// Item is a selectable dashboard row.
type Item struct {
	Title    string
	Subtitle string
	URL      string
	Badge    Badge   // Optional item state, shown after the other statuses.
	Statuses []Badge // Optional indicators in display priority order.

	// Data holds more fields for the plugin's own block. The dashboard ignores it.
	Data map[string]string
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
	Format  ContentFormat // Format applies to Text.
	Entries []DetailEntry // Rendered after Text in the given order.
	Layout  Layout        // How a block draws the section. The dashboard ignores it.
}

// Layout tells a Rex block what a section holds.
type Layout string

const (
	// Entries is the zero value: one row per entry, with its state.
	Entries Layout = ""
	// Overview entries without text repeat the item's badges, so blocks skip them.
	Overview Layout = "overview"
	// Checks have one state per entry. Blocks count the positive ones.
	Checks Layout = "checks"
	// Paths have one file path per line of text.
	Paths Layout = "paths"
	// Discussion holds messages. An entry without text or badge ends each one,
	// and the first entry of a message is its author.
	Discussion Layout = "discussion"
)

// DetailEntry displays an optional state before its content.
type DetailEntry struct {
	Text   string
	Format ContentFormat
	Badge  Badge
}

// ContentFormat selects how SDK detail content is rendered.
type ContentFormat uint8

const (
	// PlainText is the zero value so existing plugins keep their current output.
	PlainText ContentFormat = iota
	// Markdown renders content with the SDK's terminal Markdown style.
	Markdown
)
