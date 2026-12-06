package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/BenSuskins/dotfiles/programs/rex/internal/factory"
	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
	"github.com/charmbracelet/x/ansi"
)

type factorySource struct{ client factory.Client }

func (source factorySource) List(ctx context.Context) (sdk.List, error) {
	runs, err := source.client.List(ctx)
	if err != nil {
		return sdk.List{}, err
	}
	slices.SortStableFunc(runs, func(left, right factory.Run) int {
		switch {
		case left.Attention() != "" && right.Attention() == "":
			return -1
		case left.Attention() == "" && right.Attention() != "":
			return 1
		default:
			return right.Updated.Compare(left.Updated)
		}
	})
	list := sdk.List{UpdatedAt: time.Now(), Summary: fmt.Sprintf("%d runs across repositories", len(runs))}
	for _, run := range runs {
		status := sdk.Badge{Label: string(run.Stage), Tone: sdk.Informational}
		if attention := run.Attention(); attention != "" {
			status = sdk.Badge{Label: attention, Tone: sdk.Warning}
		} else if run.Stage == factory.Complete {
			status.Tone = sdk.Positive
		}
		list.Items = append(list.Items, sdk.Item{
			ID: run.ID, Title: run.Title, Subtitle: run.Remote, Badge: status, URL: run.PR,
		})
	}
	return list, nil
}

func (source factorySource) Details(ctx context.Context, item sdk.Item) ([]sdk.Section, error) {
	run, err := source.client.Get(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	sections := []sdk.Section{{Title: run.Remote, Text: string(run.Stage)}}
	if action := run.Attention(); action != "" {
		sections = append(sections, sdk.Section{Title: "Needs attention", Text: action})
	}
	if run.Question != "" {
		sections = append(sections, sdk.Section{Title: "Agent question", Text: run.Question, Format: sdk.Markdown})
	}
	for _, kind := range []factory.DocumentKind{factory.Brief, factory.Plan} {
		if doc := run.Current(kind); doc.Revision > 0 {
			sections = append(sections, sdk.Section{
				Title: fmt.Sprintf("%s · Revision %d", doc.Kind, doc.Revision), Text: documentText(doc), Format: sdk.Markdown,
			})
		}
	}
	if run.Review.Details != "" {
		sections = append(sections, sdk.Section{Title: "Review", Text: run.Review.Details, Format: sdk.Markdown})
	}
	if run.Verification.Details != "" {
		sections = append(sections, sdk.Section{Title: "Verification", Text: run.Verification.Details})
	}
	if run.PR != "" {
		sections = append(sections, sdk.Section{Title: "Draft pull request", Text: run.PR})
	}
	return sections, nil
}

func documentText(doc factory.Document) string {
	var text strings.Builder
	text.WriteString(doc.Body)
	if len(doc.Checks) > 0 {
		text.WriteString("\n\n## Verification commands\n\n```text\n")
		for _, command := range doc.Checks {
			fmt.Fprintf(&text, "%q\n", command)
		}
		text.WriteString("```\n")
	}
	return text.String()
}

type dashboard struct {
	ctx    context.Context
	client factory.Client
	list   tea.Model

	width, height int
	notice        string
	form          *startForm
	approval      *approvalView
	working       bool
}

type startForm struct {
	repository, idea string
	ideaField        bool
}

type approvalView struct {
	id       string
	document factory.Document
	lines    []string
	offset   int
}

type refreshTick struct{}
type actionFinished struct {
	text string
	err  error
}
type approvalLoaded struct {
	run factory.Run
	err error
}
type interviewLoaded struct {
	command *exec.Cmd
	err     error
}

func newDashboard(ctx context.Context, client factory.Client) *dashboard {
	return &dashboard{ctx: ctx, client: client, list: sdk.New(ctx, "Software Factory", factorySource{client}, nil)}
}

func nextRefresh() tea.Cmd {
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg { return refreshTick{} })
}

func (view *dashboard) Init() tea.Cmd { return tea.Batch(view.list.Init(), nextRefresh()) }

func (view *dashboard) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case tea.WindowSizeMsg:
		view.width, view.height = message.Width, message.Height
		view.renderApproval()
		message.Height = max(1, message.Height-1)
		return view.delegate(message)
	case refreshTick:
		_, refresh := view.delegate(sdk.RefreshMsg{})
		return view, tea.Batch(refresh, nextRefresh())
	case actionFinished:
		view.working = false
		view.notice = message.text
		if message.err != nil {
			view.notice = message.err.Error()
		}
		return view.delegate(sdk.RefreshMsg{})
	case approvalLoaded:
		view.working = false
		if message.err != nil {
			view.notice = message.err.Error()
		} else if doc := message.run.PendingApproval(); doc.Revision != 0 {
			view.approval = &approvalView{id: message.run.ID, document: doc}
			view.renderApproval()
		} else {
			view.notice = "This run has no document awaiting approval"
		}
		return view, nil
	case interviewLoaded:
		view.working = false
		if message.err != nil {
			view.notice = message.err.Error()
			return view, nil
		}
		return view, tea.ExecProcess(message.command, func(err error) tea.Msg {
			return actionFinished{text: "Returned from Codex", err: err}
		})
	case tea.PasteMsg:
		if view.form != nil {
			view.form.append(message.Content)
			return view, nil
		}
	case tea.KeyPressMsg:
		if message.String() == "ctrl+c" {
			return view, tea.Quit
		}
		if view.form != nil {
			return view, view.updateForm(message)
		}
		if view.approval != nil {
			return view, view.updateApproval(message)
		}
		if !view.working {
			if message.String() == "n" {
				directory, _ := os.Getwd()
				view.form = &startForm{repository: directory}
				return view, nil
			}
			if item, selected := sdk.SelectedItem(view.list); selected {
				switch message.String() {
				case "a", "i", "t", "o":
					view.working = true
					return view, view.action(message.String(), item.ID)
				}
			}
		}
	}
	return view.delegate(message)
}

func (view *dashboard) delegate(message tea.Msg) (tea.Model, tea.Cmd) {
	var command tea.Cmd
	view.list, command = view.list.Update(message)
	return view, command
}

func (view *dashboard) action(key, id string) tea.Cmd {
	return func() tea.Msg {
		switch key {
		case "a":
			run, err := view.client.Get(view.ctx, id)
			return approvalLoaded{run, err}
		case "i":
			command, err := view.client.Interview(view.ctx, id)
			return interviewLoaded{command, err}
		case "t":
			return actionFinished{text: "Retry requested", err: view.client.Retry(view.ctx, id)}
		case "o":
			run, err := view.client.Get(view.ctx, id)
			if err != nil {
				return actionFinished{err: err}
			}
			if !strings.HasPrefix(run.PR, "https://github.com/") {
				return actionFinished{text: "This run has no draft PR"}
			}
			err = exec.CommandContext(view.ctx, "open", run.PR).Run()
			return actionFinished{text: "Opened draft PR", err: err}
		default:
			return actionFinished{}
		}
	}
}

func (form *startForm) append(text string) {
	text = clean(text)
	if form.ideaField {
		form.idea += text
	} else {
		form.repository += text
	}
}

func (view *dashboard) updateForm(message tea.KeyPressMsg) tea.Cmd {
	form := view.form
	switch message.String() {
	case "esc":
		view.form = nil
	case "tab":
		form.ideaField = !form.ideaField
	case "ctrl+u":
		if form.ideaField {
			form.idea = ""
		} else {
			form.repository = ""
		}
	case "backspace":
		if form.ideaField {
			form.idea = removeLast(form.idea)
		} else {
			form.repository = removeLast(form.repository)
		}
	case "enter":
		if !form.ideaField {
			form.ideaField = true
			return nil
		}
		if strings.TrimSpace(form.repository) == "" || strings.TrimSpace(form.idea) == "" {
			view.notice = "Enter both a repository and an idea"
			return nil
		}
		view.form = nil
		view.working = true
		return func() tea.Msg {
			run, err := view.client.Start(view.ctx, form.repository, form.idea)
			return actionFinished{text: "Started " + run.Title, err: err}
		}
	default:
		form.append(message.Key().Text)
	}
	return nil
}

func removeLast(text string) string {
	characters := []rune(text)
	return string(characters[:max(0, len(characters)-1)])
}

func (view *dashboard) renderApproval() {
	if view.approval == nil || view.width < 1 {
		return
	}
	lines, err := sdk.RenderMarkdown(documentText(view.approval.document), max(1, view.width-2))
	if err != nil {
		lines = strings.Split(documentText(view.approval.document), "\n")
		for index := range lines {
			lines[index] = clean(lines[index])
		}
	}
	view.approval.lines = lines
	view.approval.offset = min(view.approval.offset, max(0, len(lines)-view.pageSize()))
}

func (view *dashboard) pageSize() int { return max(1, view.height-4) }

func (view *dashboard) updateApproval(message tea.KeyPressMsg) tea.Cmd {
	approval := view.approval
	last := max(0, len(approval.lines)-view.pageSize())
	switch message.String() {
	case "esc":
		view.approval = nil
	case "up", "k":
		approval.offset--
	case "down", "j":
		approval.offset++
	case "pgup":
		approval.offset -= view.pageSize()
	case "pgdown":
		approval.offset += view.pageSize()
	case "home":
		approval.offset = 0
	case "end":
		approval.offset = last
	case "y":
		view.approval = nil
		view.working = true
		return func() tea.Msg {
			err := view.client.Approve(view.ctx, approval.id, approval.document.Kind, approval.document.Revision)
			return actionFinished{text: "Approved " + string(approval.document.Kind), err: err}
		}
	}
	approval.offset = max(0, min(approval.offset, last))
	return nil
}

func clean(text string) string {
	return strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return -1
		}
		return character
	}, ansi.Strip(text))
}

func (view *dashboard) View() tea.View {
	width := max(1, view.width)
	clip := func(text string) string { return ansi.Truncate(text, width, "…") }
	if form := view.form; form != nil {
		repository, idea := "  ", "> "
		if !form.ideaField {
			repository, idea = "> ", "  "
		}
		lines := []string{"Start Factory run", "", repository + "Repository  " + form.repository, idea + "Idea        " + form.idea, "", view.notice, "Tab Switch · Enter Continue · Esc Back"}
		for index := range lines {
			lines[index] = clip(lines[index])
		}
		result := tea.NewView(strings.Join(lines, "\n"))
		result.AltScreen = true
		return result
	}
	if approval := view.approval; approval != nil {
		lines := []string{fmt.Sprintf("Approve %s · Revision %d", approval.document.Kind, approval.document.Revision), ""}
		for _, line := range approval.lines[approval.offset:min(len(approval.lines), approval.offset+view.pageSize())] {
			lines = append(lines, clip(line))
		}
		lines = append(lines, "", "↑↓ Scroll · y Approve this revision · Esc Back")
		result := tea.NewView(strings.Join(lines, "\n"))
		result.AltScreen = true
		return result
	}
	result := view.list.View()
	footer := "n New  a Approve  i Interview  t Retry  o Open PR"
	if view.notice != "" {
		footer = clean(view.notice)
	}
	result.Content += "\n" + clip(footer)
	return result
}
