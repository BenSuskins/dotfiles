package links

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/clipperhouse/displaywidth"
)

// Source supplies the links and detail sections for a plugin.
type Source interface {
	List(context.Context) (List, error)
	Details(context.Context, Item) ([]Section, error)
}

type List struct {
	Items  []Item
	Notice string
}

type Item struct {
	Title    string
	URL      string
	Metadata []Label
}

type Section struct {
	Title string
	Text  string
}

type model struct {
	context context.Context
	title   string
	source  Source

	width, height int
	color         bool
	selected      int
	offset        int
	list          List
	listLoading   bool
	listError     error

	detail        bool
	detailRequest uint64
	detailLoading bool
	detailError   error
	sections      []Section

	actionRequest uint64
	feedback      string
}

type listed struct {
	list List
	err  error
}

type detailed struct {
	request  uint64
	sections []Section
	err      error
}

type acted struct {
	request  uint64
	feedback string
}

// New gives a link plugin a list, detail view, and the default link actions.
func New(ctx context.Context, title string, source Source) tea.Model {
	return model{context: ctx, title: title, source: source, listLoading: true, color: os.Getenv("NO_COLOR") == ""}
}

func (view model) Init() tea.Cmd {
	return func() tea.Msg {
		list, err := view.source.List(view.context)
		return listed{list: list, err: err}
	}
}

func (view model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		view.width, view.height = message.Width, message.Height
	case listed:
		view.listLoading = false
		view.list, view.listError = message.list, message.err
		view.selected = min(view.selected, max(0, len(view.list.Items)-1))
	case detailed:
		if view.detail && message.request == view.detailRequest {
			view.detailLoading = false
			view.sections, view.detailError = message.sections, message.err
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

	if view.listLoading || view.listError != nil || len(view.list.Items) == 0 {
		return view, nil
	}
	item := view.list.Items[view.selected]
	switch key {
	case "enter":
		if !view.detail || view.detailError != nil {
			view.detail = true
			view.detailLoading = true
			view.detailError = nil
			view.detailRequest++
			view.offset = 0
			return view, func() tea.Msg {
				sections, err := view.source.Details(view.context, item)
				return detailed{request: view.detailRequest, sections: sections, err: err}
			}
		}
	case "c", "o":
		view.actionRequest++
		view.feedback = ""
		return view, func() tea.Msg {
			return acted{request: view.actionRequest, feedback: linkAction(view.context, key, item)}
		}
	}
	return view, nil
}

func (view model) move(key string) model {
	position := &view.selected
	last := len(view.list.Items) - 1
	page := view.listPageSize()
	if view.detail {
		position = &view.offset
		page = max(1, view.contentHeight())
		last = len(view.detailLines()) - page
	}
	switch key {
	case "up", "k":
		*position--
	case "down", "j":
		*position++
	case "pgup":
		*position -= page
	case "pgdown":
		*position += page
	case "home":
		*position = 0
	case "end":
		*position = last
	}
	*position = max(0, min(last, *position))
	return view
}

func (view model) detailLines() []string {
	if view.detailLoading {
		return []string{"Loading details…"}
	}
	if view.detailError != nil {
		return []string{view.detailError.Error(), "Press Enter to retry."}
	}
	var lines []string
	for _, section := range view.sections {
		lines = append(lines, section.Title, "")
		for _, line := range strings.Split(strings.ReplaceAll(section.Text, "\r\n", "\n"), "\n") {
			lines = append(lines, wrapLine(singleLine(line), max(1, view.width))...)
		}
		lines = append(lines, "")
	}
	if len(lines) == 0 {
		return []string{"No details available."}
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

func linkAction(ctx context.Context, key string, item Item) string {
	address, err := url.Parse(item.URL)
	if err != nil || address.Hostname() == "" || (address.Scheme != "http" && address.Scheme != "https") {
		return "This item has no valid web link."
	}
	if key == "c" {
		command := exec.CommandContext(ctx, "/usr/bin/pbcopy")
		command.Stdin = strings.NewReader(singleLine(item.Title) + "\n" + address.String())
		if err := command.Run(); err != nil {
			return fmt.Sprintf("Could not copy link: %v", err)
		}
		return "Copied title and link."
	}
	if err := exec.CommandContext(ctx, "/usr/bin/open", address.String()).Run(); err != nil {
		return fmt.Sprintf("Could not open link: %v", err)
	}
	return "Opened link in browser."
}
