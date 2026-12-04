package links

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/clipperhouse/displaywidth"
)

const labelDivider = " · "

func (view model) View() tea.View {
	terminal := tea.NewView("")
	terminal.AltScreen = true
	if view.width < 1 || view.height < 1 {
		return terminal
	}

	heading := view.title
	height := view.contentHeight()
	var body []string
	switch {
	case view.detail:
		heading = view.list.Items[view.selected].Title
		details := view.detailLines()
		start := min(view.offset, max(0, len(details)-height))
		body = details[start:]
	case view.listLoading:
		body = []string{"Loading…"}
	case view.listError != nil:
		body = []string{view.listError.Error(), "Press r to retry."}
	case len(view.list.Items) == 0:
		body = []string{"No links found."}
	default:
		body = view.listLines()
	}
	if view.detail || view.listLoading || view.listError != nil || len(view.list.Items) == 0 {
		for index, line := range body {
			body[index] = fit(line, view.width)
		}
	}

	footer := view.footerLines()
	header := []string{fit(heading, view.width), ""}
	output := make([]string, 0, view.height)
	output = append(output, header[:view.height-len(footer)-height]...)
	output = append(output, body[:min(len(body), height)]...)
	output = append(output, make([]string, view.height-len(output)-len(footer))...)
	output = append(output, footer...)
	terminal.SetContent(strings.Join(output, "\n"))
	return terminal
}

func (view model) contentHeight() int {
	return max(0, view.height-2-len(view.footerLines()))
}

func (view model) listPageSize() int {
	return max(1, (view.contentHeight()+1)/3)
}

func (view model) listLines() []string {
	page := view.listPageSize()
	start := max(0, min(view.selected-page/2, len(view.list.Items)-page))
	var lines []string
	for index := start; index < min(len(view.list.Items), start+page); index++ {
		if index > start {
			lines = append(lines, "")
		}
		item := view.list.Items[index]
		marker := "  "
		if index == view.selected {
			marker = "| "
		}
		prefix := fit(marker, view.width)
		width := max(0, view.width-displaywidth.String(prefix))
		lines = append(lines, prefix+fit(item.Title, width), prefix+view.metadata(item.Metadata, width))
	}
	return lines
}

func (view model) metadata(labels []Label, width int) string {
	dividerWidth := displaywidth.String(labelDivider)
	var visible []Label
	for _, label := range labels {
		label.Text = singleLine(label.Text)
		if label.Text != "" {
			visible = append(visible, label)
		}
	}
	limit := max(0, (width+dividerWidth)/(dividerWidth+1))
	visible = visible[:min(limit, len(visible))]
	if len(visible) == 0 {
		return ""
	}

	budgets := make([]int, len(visible))
	total := (len(visible) - 1) * dividerWidth
	for index, label := range visible {
		budgets[index] = displaywidth.String(label.Text)
		total += budgets[index]
	}
	// Preserve compact status labels when a long repository name uses the remaining width.
	for index := range budgets {
		cut := min(max(0, total-width), max(0, budgets[index]-4))
		budgets[index] -= cut
		total -= cut
	}
	for index := range budgets {
		cut := min(max(0, total-width), budgets[index]-1)
		budgets[index] -= cut
		total -= cut
	}

	fields := make([]string, len(visible))
	for index, label := range visible {
		fields[index] = label.Tone.paint(fit(label.Text, budgets[index]), view.color)
	}
	return strings.Join(fields, labelDivider)
}

func (view model) footerLines() []string {
	if view.width < 1 || view.height < 1 {
		return nil
	}
	hints := []string{"↵ Details", "c ⧉ Copy", "o ↗ Open", "r ↻ Refresh", "q Quit"}
	if view.detail {
		hints = []string{"⎋ Back", "c ⧉ Copy", "o ↗ Open", "q Quit"}
		if view.detailError != nil {
			hints = append([]string{"↵ Retry"}, hints...)
		}
	}

	var rows []string
	var row string
	for _, hint := range hints {
		if row == "" {
			row = hint
		} else if displaywidth.String(row+labelDivider+hint) <= view.width {
			row += labelDivider + hint
		} else {
			rows = append(rows, fit(row, view.width))
			row = hint
		}
	}
	rows = append(rows, fit(row, view.width))
	rows = rows[:min(len(rows), max(1, view.height-3))]

	var messages []string
	if view.feedback != "" {
		messages = append(messages, fit(view.feedback, view.width))
	}
	if !view.detail && view.list.Notice != "" {
		messages = append(messages, fit(view.list.Notice, view.width))
	}
	return append(messages[:min(len(messages), max(0, view.height-3-len(rows)))], rows...)
}

func fit(text string, width int) string {
	if width < 1 {
		return ""
	}
	return displaywidth.TruncateString(singleLine(text), width, "…")
}
