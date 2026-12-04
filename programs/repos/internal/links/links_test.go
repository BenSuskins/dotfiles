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
	return links.List{Items: []links.Item{{Title: "Release notes", URL: "https://example.org/releases"}}}, nil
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
