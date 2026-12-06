package sdk

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/displaywidth"
)

type model struct {
	context context.Context
	title   string
	source  Source
	actions Actions

	width, height int
	noColor       bool
	selected      int
	offset        int
	list          List
	listReady     bool
	listScope     string
	listLoading   bool
	listError     error

	detail        bool
	detailItem    Item
	detailRequest uint64
	detailLoading bool
	detailError   error
	sections      []Section

	renderedDetails      []detailLine
	renderedDetailsWidth int

	actionRequest uint64
	feedback      Badge
}

type listed struct {
	list   List
	err    error
	scope  string
	scoped bool
}

// RefreshMsg requests a list refresh without changing the selected view.
type RefreshMsg struct{}

type prepared ListRefresh

type detailed struct {
	request  uint64
	sections []Section
	err      error
}

type acted struct {
	request  uint64
	feedback Badge
}

// Run starts the dashboard in the current terminal and waits for it to exit.
func Run(ctx context.Context, title string, source Source, actions Actions) error {
	_, err := tea.NewProgram(New(ctx, title, source, actions), tea.WithContext(ctx)).Run()
	return err
}

// New creates an alternate-screen dashboard for the supplied plugin ports.
func New(ctx context.Context, title string, source Source, actions Actions) tea.Model {
	return model{context: ctx, title: title, source: source, actions: actions, noColor: os.Getenv("NO_COLOR") != "", listLoading: true}
}

func (view model) Init() tea.Cmd {
	if source, ok := view.source.(CachedSource); ok {
		return func() tea.Msg { return prepared(source.PrepareList(view.context)) }
	}
	return view.loadList(view.source.List)
}

func (view model) loadList(load func(context.Context) (List, error)) tea.Cmd {
	return func() tea.Msg {
		list, err := load(view.context)
		return listed{list: list, err: err}
	}
}

func (view model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		view.width, view.height = message.Width, message.Height
		view.renderedDetails = nil
		if view.detail && !view.detailLoading && view.detailError == nil {
			view = view.withRenderedDetails()
		}
	case RefreshMsg:
		if !view.listLoading {
			view.listLoading = true
			view.listError = nil
			return view, view.Init()
		}
	case prepared:
		view = view.withScope(message.Scope)
		if message.Saved != nil && (!view.listReady || message.Saved.UpdatedAt.After(view.list.UpdatedAt)) {
			view = view.withList(*message.Saved)
		}
		return view, func() tea.Msg {
			list, scope, err := message.Load(view.context)
			return listed{list: list, err: err, scope: scope, scoped: true}
		}
	case listed:
		if message.scoped {
			view = view.withScope(message.scope)
		}
		view.listLoading = false
		view.listError = message.err
		if message.err == nil {
			view = view.withList(message.list)
		}
	case detailed:
		if view.detail && message.request == view.detailRequest {
			view.detailLoading = false
			view.sections, view.detailError = message.sections, message.err
			if message.err == nil {
				view = view.withRenderedDetails()
			}
		}
	case acted:
		if message.request == view.actionRequest {
			view.feedback = message.feedback
		}
	case tea.KeyPressMsg:
		return view.key(message.String())
	}
	return view, nil
}

func (view model) withScope(scope string) model {
	if scope == "" || scope != view.listScope {
		view.list, view.listReady, view.selected = List{}, false, 0
		view.detail, view.detailItem = false, Item{}
		view.actionRequest++
		view.feedback = Badge{}
	}
	view.listScope = scope
	return view
}

// SelectedItem returns the item or detail page currently in focus.
func SelectedItem(dashboard tea.Model) (Item, bool) {
	view, ok := dashboard.(model)
	if !ok {
		return Item{}, false
	}
	if view.detail {
		return view.detailItem, true
	}
	if len(view.list.Items) == 0 {
		return Item{}, false
	}
	return view.list.Items[view.selected], true
}

func (view model) withList(list List) model {
	selected := min(view.selected, max(0, len(list.Items)-1))
	if len(view.list.Items) > 0 {
		previous := view.list.Items[view.selected]
		if previous.ID != "" || previous.URL != "" {
			if index := slices.IndexFunc(list.Items, func(item Item) bool {
				if previous.ID != "" {
					return item.ID == previous.ID
				}
				return item.URL == previous.URL
			}); index >= 0 {
				selected = index
			}
		}
	}
	view.list, view.listReady, view.selected = list, true, selected
	return view
}

func (view model) refreshNotice() Badge {
	if !view.listReady {
		return Badge{}
	}
	var message Badge
	switch {
	case view.listLoading:
		message = Badge{Label: "Refreshing…", Tone: Informational}
	case errors.Is(view.listError, context.DeadlineExceeded):
		message = Badge{Label: "Refresh timed out", Tone: Warning}
	case view.listError != nil:
		message = Badge{Label: "Refresh failed", Tone: Warning}
	}
	if !view.list.UpdatedAt.IsZero() {
		updated := "Last updated " + view.list.UpdatedAt.Local().Format("Jan 2, 15:04:05")
		if message.Label == "" {
			return Badge{Label: updated}
		}
		message.Label += " · " + updated
	}
	if view.listError != nil && !errors.Is(view.listError, context.DeadlineExceeded) {
		message.Label += " · " + view.listError.Error()
	}
	return message
}

func (view model) key(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "ctrl+c", "q":
		return view, tea.Quit
	case "esc":
		if view.detail {
			view.detail = false
			return view, nil
		}
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
		return view.move(key), nil
	case "r":
		if !view.detail && !view.listLoading {
			view.listLoading = true
			view.listError = nil
			return view, view.Init()
		}
	}

	if !view.detail && len(view.list.Items) == 0 {
		return view, nil
	}
	item := view.detailItem
	if !view.detail {
		item = view.list.Items[view.selected]
	}
	switch key {
	case "enter":
		if !view.detail || view.detailError != nil {
			view.detail = true
			view.detailItem = item
			view.detailLoading = true
			view.detailError = nil
			view.renderedDetails = nil
			view.detailRequest++
			view.offset = 0
			return view, func() tea.Msg {
				sections, err := view.source.Details(view.context, item)
				return detailed{request: view.detailRequest, sections: sections, err: err}
			}
		}
	case "c", "o":
		if view.actions == nil {
			return view, nil
		}
		action, success, failure := view.actions.Copy, "Copied title and link.", "Could not copy link"
		if key == "o" {
			action, success, failure = view.actions.Open, "Opened link in browser.", "Could not open link"
		}
		view.actionRequest++
		view.feedback = Badge{}
		return view, func() tea.Msg {
			if err := action(view.context, item); err != nil {
				return acted{request: view.actionRequest, feedback: Badge{Label: failure + ": " + err.Error(), Tone: Negative}}
			}
			return acted{request: view.actionRequest, feedback: Badge{Label: success, Tone: Positive}}
		}
	}
	return view, nil
}

func (view model) move(key string) model {
	position := &view.selected
	last := len(view.list.Items) - 1
	if view.detail {
		position = &view.offset
		last = max(0, len(view.detailLines())-view.layout().body)
		*position = min(*position, last)
	}
	switch key {
	case "up", "k":
		*position--
	case "down", "j":
		*position++
	case "pgup":
		*position -= view.pageSize()
	case "pgdown":
		*position += view.pageSize()
	case "home":
		*position = 0
	case "end":
		*position = last
	}
	*position = max(0, min(last, *position))
	return view
}

func (view model) detailLines() []detailLine {
	if view.renderedDetails != nil && view.renderedDetailsWidth == view.lineWidth() {
		return view.renderedDetails
	}
	return view.buildDetailLines()
}

func (view model) withRenderedDetails() model {
	view.renderedDetails = view.buildDetailLines()
	view.renderedDetailsWidth = view.lineWidth()
	return view
}

func (view model) buildDetailLines() []detailLine {
	if view.detailLoading {
		return []detailLine{{text: "◌ Loading details…", style: accent}}
	}
	if view.detailError != nil {
		return []detailLine{{text: "× " + view.detailError.Error(), style: failure}, {text: "Press Enter to retry.", style: muted}}
	}
	var lines []detailLine
	width := view.lineWidth()
	indent := ""
	if width >= 26 {
		indent = "   "
		width -= len(indent)
	}
	for index, section := range view.sections {
		if index > 0 {
			lines = append(lines, detailLine{})
		}
		lines = append(lines, detailLine{text: "›  " + section.Title, style: "1;" + groupAccent(index)})
		if section.Text != "" {
			lines = appendDetailEntry(lines, DetailEntry{Text: section.Text, Format: section.Format}, width, indent)
		}
		for _, entry := range section.Entries {
			lines = appendDetailEntry(lines, entry, width, indent)
		}
	}
	if len(lines) == 0 {
		return []detailLine{{text: "· No details available.", style: muted}}
	}
	return lines
}

func appendDetailEntry(lines []detailLine, entry DetailEntry, width int, indent string) []detailLine {
	indicator, style := indicatorText(entry.Badge)
	var prefix string
	firstWidth := width
	if indicator != "" {
		needed := displaywidth.String(indicator) + 2
		if entry.Text != "" && width-needed >= 12 {
			prefix = indent + paint(style, indicator) + "  "
			firstWidth -= needed
		} else {
			lines = append(lines, detailLine{text: indent + fit(indicator, width), style: style})
			if entry.Text == "" {
				return lines
			}
		}
	}
	if entry.Format == Markdown {
		markdownWidth := width
		if prefix != "" {
			markdownWidth = max(1, width-displaywidth.String(ansi.Strip(prefix)))
		}
		formatted, err := RenderMarkdown(entry.Text, markdownWidth)
		if err == nil {
			for index, line := range formatted {
				linePrefix := indent
				if index == 0 {
					linePrefix = prefix
				}
				lines = append(lines, detailLine{text: line, prefix: linePrefix, formatted: true})
			}
			return lines
		}
	}
	for index, part := range strings.Split(strings.ReplaceAll(entry.Text, "\r\n", "\n"), "\n") {
		if index == 0 && prefix != "" {
			wrapped := wrapLine(singleLine(part), firstWidth)
			lines = append(lines, detailLine{text: wrapped[0], style: primary, prefix: prefix})
			for _, text := range wrapped[1:] {
				lines = append(lines, detailLine{text: indent + text, style: primary})
			}
			continue
		}
		for _, text := range wrapLine(singleLine(part), max(1, width)) {
			if text != "" {
				text = indent + text
			}
			lines = append(lines, detailLine{text: text, style: primary})
		}
	}
	return lines
}

func wrapLine(line string, width int) []string {
	var lines []string
	for displaywidth.String(line) > width {
		part := displaywidth.TruncateString(line, width, "")
		if part == "" {
			// A single grapheme can be wider than the pane.
			return append(lines, "…")
		}
		cut := len(part)
		if space := strings.LastIndexByte(part, ' '); space > 0 {
			cut = space
		}
		lines = append(lines, line[:cut])
		line = strings.TrimLeft(line[cut:], " ")
	}
	return append(lines, line)
}

func singleLine(text string) string {
	return strings.Map(func(character rune) rune {
		switch character {
		case '\t', '\n', '\r':
			return ' '
		}
		if unicode.IsControl(character) {
			return -1
		}
		return character
	}, text)
}
