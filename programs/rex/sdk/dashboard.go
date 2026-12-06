package sdk

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/displaywidth"
)

type detailLine struct {
	text      string
	style     string
	prefix    string
	formatted bool
}

func (view model) View() tea.View {
	terminal := tea.NewView("")
	terminal.AltScreen = true
	if view.width < 1 || view.height < 1 {
		return terminal
	}

	width := view.lineWidth()
	layout := view.layout()
	heading := view.title
	summary := view.list.Summary
	if summary == "" {
		summary = fmt.Sprintf("%d links", len(view.list.Items))
	}
	switch {
	case view.detail:
		item := view.detailItem
		heading, summary = item.Title, item.Subtitle
	case !view.listReady && view.listLoading:
		summary = "Loading links…"
	case !view.listReady && view.listError != nil:
		summary = "Could not load links"
	}

	divider := paint(rule, strings.Repeat("─", width))
	title := paint(accent, fit("◇ ", width)) + paint(emphasis, fit(" "+heading, width-2))
	lines := []string{title}
	if layout.header >= 3 {
		metadata := paint(muted, fit(summary, width))
		if view.detail {
			metadata = statusLine(summary, muted, width, itemStatuses(view.detailItem))
		}
		lines = append(lines, metadata, divider)
		if layout.header == 4 {
			lines = append(lines, "")
		}
	}

	body := view.body(layout.body)
	lines = append(lines, body...)
	if layout.footer {
		for len(lines) < layout.header+layout.body {
			lines = append(lines, "")
		}
		for _, message := range layout.messages {
			label, style := indicatorText(message)
			lines = append(lines, paint(style, fit(label, width)))
		}
		lines = append(lines, divider, view.shortcuts(width))
	}

	if width < view.width {
		for index, line := range lines {
			if line != "" {
				lines[index] = "  " + line
			}
		}
	}
	content := strings.Join(lines, "\n")
	if view.noColor {
		content = ansi.Strip(content)
	}
	terminal.SetContent(content)
	return terminal
}

type dashboardLayout struct {
	header   int
	body     int
	footer   bool
	messages []Badge
}

func (view model) layout() dashboardLayout {
	layout := dashboardLayout{header: 1, body: view.height - 1, footer: view.height >= 5}
	if view.height >= 8 {
		layout.header = 3
		layout.body -= 2
	}
	if view.height >= 14 {
		layout.header++
		layout.body--
	}
	if layout.footer {
		layout.body -= 2
		messages := []Badge{view.feedback}
		if !view.detail {
			messages = []Badge{view.refreshNotice(), view.feedback, {Label: view.list.Notice, Tone: Warning}}
		}
		for _, message := range messages {
			if message.Label != "" && layout.body > 1 {
				layout.messages = append(layout.messages, message)
				layout.body--
			}
		}
	}
	layout.body = max(0, layout.body)
	return layout
}

func (view model) lineWidth() int {
	if view.width >= 28 {
		return view.width - 4
	}
	return view.width
}

func (view model) pageSize() int {
	body := view.layout().body
	if view.detail {
		return max(1, body)
	}
	rows := rowHeight(body)
	// The final item does not need the spacing between rows.
	body += max(0, rows-2)
	return max(1, body/rows)
}

func rowHeight(body int) int {
	switch {
	case body >= 18:
		return 4
	case body >= 8:
		return 3
	case body >= 2:
		return 2
	default:
		return 1
	}
}

func (view model) body(height int) []string {
	if height == 0 {
		return nil
	}
	width := view.lineWidth()
	switch {
	case view.detail:
		details := view.detailLines()
		start := min(view.offset, max(0, len(details)-height))
		var lines []string
		for _, line := range details[start:min(len(details), start+height)] {
			content := paint(line.style, fit(line.text, width))
			if line.formatted {
				content = ansi.TruncateWc(line.text, width, "")
			}
			lines = append(lines, line.prefix+content)
		}
		return lines
	case !view.listReady && view.listLoading:
		return []string{paint(accent, fit("◌ Fetching links…", width))}
	case !view.listReady && view.listError != nil:
		lines := []string{paint(failure, fit("× "+view.listError.Error(), width))}
		if height > 1 {
			lines = append(lines, paint(muted, fit("Press r to retry.", width)))
		}
		return lines
	case len(view.list.Items) == 0:
		return []string{paint(muted, fit("· No links found.", width))}
	}

	visible := view.pageSize()
	start := max(0, min(view.selected-visible/2, len(view.list.Items)-visible))
	var lines []string
	rowSize := rowHeight(height)
	for index := start; index < min(len(view.list.Items), start+visible); index++ {
		if index > start && rowSize > 2 {
			lines = append(lines, make([]string, rowSize-2)...)
		}
		lines = append(lines, renderRow(view.list.Items[index], index, index == view.selected, width, rowSize > 1)...)
	}
	return lines
}

func renderRow(item Item, index int, selected bool, width int, showSubtitle bool) []string {
	railStyle := groupAccent(index)
	rail, cursor, titleStyle := "│", "  ", primary
	if selected {
		rail, cursor, titleStyle = "▌", "› ", "1;"+railStyle
	}
	marker, continuation := paint(railStyle, rail+cursor), paint(railStyle, rail+"  ")
	textWidth := width - 3
	if width < 8 {
		marker, continuation, textWidth = "", "", width
	}

	statuses := itemStatuses(item)
	if !showSubtitle {
		return []string{marker + statusLine(item.Title, titleStyle, textWidth, statuses)}
	}
	return []string{
		marker + paint(titleStyle, fit(item.Title, textWidth)),
		continuation + statusLine(item.Subtitle, muted, textWidth, statuses),
	}
}

func itemStatuses(item Item) []Badge {
	return append(append([]Badge(nil), item.Statuses...), item.Badge)
}

func statusLine(text, style string, width int, statuses []Badge) string {
	text = singleLine(text)
	available := width - min(16, displaywidth.String(text))
	var indicators []string
	for _, badge := range statuses {
		indicator, color := indicatorText(badge)
		if indicator == "" {
			continue
		}
		needed := displaywidth.String(indicator) + 2
		if needed > available {
			continue
		}
		available -= needed
		width -= needed
		indicators = append(indicators, paint(color, indicator))
	}
	text = fit(text, width)
	left := paint(style, text)
	if len(indicators) == 0 {
		return left
	}
	return left + strings.Repeat(" ", width-displaywidth.String(text)+2) + strings.Join(indicators, "  ")
}

func (view model) shortcuts(width int) string {
	type shortcut struct{ icon, key, label string }
	keys := []shortcut{{"↵", "", "Details"}, {"↻", "r", "Refresh"}}
	if view.detail {
		keys = []shortcut{{"⎋", "", "Back"}}
	}
	if view.actions != nil {
		keys = append(keys, shortcut{"▢", "c", "Copy"}, shortcut{"↗", "o", "Open"})
	}
	keys = append(keys, shortcut{"×", "q", "Quit"})

	var full, compact []string
	fullWidth := 0
	for _, key := range keys {
		hint := key.icon
		if key.key != "" {
			hint += " " + key.key
		}
		full = append(full, paint(primary, hint)+" "+paint(muted, key.label))
		compact = append(compact, hint)
		fullWidth += displaywidth.String(hint) + 1 + len(key.label)
	}
	if fullWidth+2*(len(full)-1) <= width {
		return strings.Join(full, "  ")
	}
	return paint(primary, fit(strings.Join(compact, "  "), width))
}

func fit(text string, width int) string {
	if width <= 0 {
		return ""
	}
	text = singleLine(text)
	return displaywidth.TruncateString(text, width, "…")
}

func paint(style, text string) string {
	if text == "" {
		return ""
	}
	return "\x1b[" + style + "m" + text + "\x1b[0m"
}
