package links_test

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/BenSuskins/dotfiles/repos/internal/links"
)

type bookmarks struct{}

func (bookmarks) List(context.Context) (links.List, error) {
	return links.List{Items: []links.Item{
		{
			Title: "Release notes",
			URL:   "https://example.org/releases",
			Metadata: []links.Label{
				{Text: "team/service", Tone: links.ToneInformation},
				{Text: "CI passed", Tone: links.TonePositive},
				{Text: "Approved", Tone: links.TonePositive},
			},
		},
		{Title: "Documentation", URL: "https://example.org/docs", Metadata: []links.Label{
			{Text: "team/another-service-long-name", Tone: links.ToneInformation},
			{Text: "CI pending", Tone: links.ToneCaution},
			{Text: "Changes requested", Tone: links.ToneNegative},
		}},
	}}, nil
}

func (bookmarks) Details(_ context.Context, item links.Item) ([]links.Section, error) {
	return []links.Section{{Title: "Summary", Text: "Includes " + item.Title}}, nil
}

func TestLinkPluginDisplaysDetailsAndReturnsToList(t *testing.T) {
	var model tea.Model = links.New(t.Context(), "Bookmarks", bookmarks{})
	model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	model, _ = model.Update(model.Init()())
	if !strings.Contains(model.View().Content, "Release notes") {
		t.Fatalf("expected bookmark in list, got %q", model.View().Content)
	}
	model, loadDetails := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model, _ = model.Update(loadDetails())
	if !strings.Contains(model.View().Content, "Includes Release notes") {
		t.Fatalf("expected bookmark details, got %q", model.View().Content)
	}
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !strings.Contains(model.View().Content, "Bookmarks") {
		t.Fatalf("expected to return to list, got %q", model.View().Content)
	}
}

func TestLinkListPinsActionHintsToBottom(t *testing.T) {
	var model tea.Model = links.New(t.Context(), "Bookmarks", bookmarks{})
	model, _ = model.Update(tea.WindowSizeMsg{Width: 64, Height: 12})
	model, _ = model.Update(model.Init()())
	lines := strings.Split(model.View().Content, "\n")
	if len(lines) != 12 || !strings.Contains(lines[len(lines)-1], "↵ Details") {
		t.Fatalf("expected action hints on the last row, got %q", lines)
	}
	if !strings.Contains(lines[2], "| Release notes") {
		t.Fatalf("expected a selection bar beside the title, got %q", lines[2])
	}
}

func TestLinkListStylesSpacedRowsAndKeepsSelectionVisible(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	var model tea.Model = links.New(t.Context(), "Bookmarks", bookmarks{})
	model, _ = model.Update(tea.WindowSizeMsg{Width: 64, Height: 12})
	model, _ = model.Update(model.Init()())
	lines := strings.Split(model.View().Content, "\n")
	if lines[2] != "| Release notes" || lines[4] != "" || lines[5] != "  Documentation" {
		t.Fatalf("expected spaced two-line entries, got %q", lines)
	}
	for _, want := range []string{"\x1b[36mteam/service", "\x1b[32mCI passed", "\x1b[32mApproved"} {
		if !strings.Contains(lines[3], want) {
			t.Errorf("expected colored label %q in %q", want, lines[3])
		}
	}

	model, _ = model.Update(tea.WindowSizeMsg{Width: 42, Height: 8})
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	lines = strings.Split(model.View().Content, "\n")
	if len(lines) != 8 || lines[2] != "| Documentation" || !strings.Contains(lines[7], "q Quit") {
		t.Fatalf("expected selection and wrapped footer in a narrow pane, got %q", lines)
	}
	for _, want := range []string{"\x1b[33mCI pending", "\x1b[31mChanges requested"} {
		if !strings.Contains(lines[3], want) {
			t.Errorf("expected visible status %q in %q", want, lines[3])
		}
	}
}

func TestLinkListUsesTextLabelsWithoutColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	var model tea.Model = links.New(t.Context(), "Bookmarks", bookmarks{})
	model, _ = model.Update(tea.WindowSizeMsg{Width: 64, Height: 12})
	model, _ = model.Update(model.Init()())
	content := model.View().Content
	if strings.Contains(content, "\x1b[") || !strings.Contains(content, "| team/service · CI passed · Approved") {
		t.Fatalf("expected unstyled labels and selection marker, got %q", content)
	}
}
