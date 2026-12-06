package sdk_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/displaywidth"
)

type bookmarks struct{}

func (bookmarks) List(context.Context) (sdk.List, error) {
	return sdk.List{
		Summary: "2 bookmarks",
		Items: []sdk.Item{
			{Title: "Release notes", Subtitle: "team/service · updated today", Badge: sdk.Badge{Label: "Published", Tone: sdk.Positive}, Statuses: []sdk.Badge{{Label: "CI passed", Tone: sdk.Positive}}},
			{Title: "Roadmap", Subtitle: "team/planning", Badge: sdk.Badge{Label: "Draft", Tone: sdk.Warning}},
		},
	}, nil
}

func (bookmarks) Details(_ context.Context, item sdk.Item) ([]sdk.Section, error) {
	return []sdk.Section{{Title: "Summary", Text: "Includes " + item.Title, Entries: []sdk.DetailEntry{{Text: "Unit tests", Badge: sdk.Badge{Label: "Passed", Tone: sdk.Positive}}}}}, nil
}

type markdownBookmarks struct{ bookmarks }

func (markdownBookmarks) Details(context.Context, sdk.Item) ([]sdk.Section, error) {
	return []sdk.Section{
		{Title: "Overview", Text: "## Release notes\n\nAn **important** update with a [guide](https://example.com).\x1b[2J", Format: sdk.Markdown},
		{Title: "Discussion", Entries: []sdk.DetailEntry{
			{Text: "reviewer · 2026-12-06 12:00", Badge: sdk.Badge{Label: "Approved", Tone: sdk.Positive}},
			{Text: "- First item\n- Second item\n\n```go\nfmt.Println(\"hello\")\n```", Format: sdk.Markdown},
		}},
	}, nil
}

type actions struct {
	copied, opened sdk.Item
}

func (a *actions) Copy(_ context.Context, item sdk.Item) error {
	a.copied = item
	return nil
}

func (a *actions) Open(_ context.Context, item sdk.Item) error {
	a.opened = item
	return errors.New("browser unavailable")
}

func ready(t *testing.T, width, height int, actions sdk.Actions) tea.Model {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	model := sdk.New(t.Context(), "Bookmarks", bookmarks{}, actions)
	model, _ = model.Update(tea.WindowSizeMsg{Width: width, Height: height})
	model, _ = model.Update(model.Init()())
	return model
}

var sgr = regexp.MustCompile("\\x1b\\[[0-9;]*m")

func TestDashboardLayout(t *testing.T) {
	model := ready(t, 60, 15, nil)
	view := model.View()
	if !view.AltScreen || !sgr.MatchString(view.Content) {
		t.Fatalf("expected styled alternate screen, got %+v", view)
	}
	lines := strings.Split(sgr.ReplaceAllString(view.Content, ""), "\n")
	if len(lines) != 15 {
		t.Fatalf("expected footer at bottom of dashboard, got %q", lines)
	}
	for index, want := range map[int]string{0: "Bookmarks", 1: "2 bookmarks", 4: "▌› Release notes", 5: "▌  team/service", 7: "Roadmap", 14: "↻ r Refresh"} {
		if !strings.Contains(lines[index], want) {
			t.Errorf("line %d missing %q: %q", index, want, lines[index])
		}
	}
	if strings.Contains(view.Content, ";48;") || strings.Contains(view.Content, "[48;") {
		t.Fatal("expected foreground-only statuses and shortcuts")
	}
	if strings.Contains(lines[4], "CI passed") || !strings.Contains(lines[5], "✓ CI passed") ||
		strings.LastIndex(lines[5], "Published") <= strings.Index(lines[5], "team/service") || strings.Contains(lines[14], "Copy") {
		t.Fatalf("expected a right-aligned badge and no unconfigured actions, got %q", lines)
	}
}

func TestCompactViewportKeepsSelectionVisible(t *testing.T) {
	model := ready(t, 14, 6, nil)
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	for _, size := range []tea.WindowSizeMsg{{Width: 14, Height: 6}, {Width: 30, Height: 2}, {Width: 1, Height: 1}} {
		model, _ = model.Update(size)
		lines := strings.Split(sgr.ReplaceAllString(model.View().Content, ""), "\n")
		if len(lines) > size.Height {
			t.Fatalf("viewport overflow: %q", lines)
		}
		for _, line := range lines {
			if displaywidth.String(line) > size.Width {
				t.Errorf("line overflows %d columns: %q", size.Width, line)
			}
		}
		if size.Width > 1 && !strings.Contains(strings.Join(lines, "\n"), "Roadmap") {
			t.Errorf("selection is offscreen: %q", lines)
		}
	}
}

func TestActionsAndDetailsUseSelectedItem(t *testing.T) {
	adapter := &actions{}
	model := ready(t, 80, 20, adapter)
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	model, loadDetails := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model, _ = model.Update(loadDetails())
	if content := model.View().Content; !strings.Contains(content, "Includes Roadmap") || !strings.Contains(content, "Draft") || !strings.Contains(content, "\x1b[38;2;100;255;53m✓ Passed\x1b[0m") {
		t.Fatalf("expected selected bookmark details")
	}
	model, copyLink := model.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	model, _ = model.Update(copyLink())
	if adapter.copied.Title != "Roadmap" || !strings.Contains(model.View().Content, "Copied title and link") {
		t.Fatalf("copy did not receive selected item or show feedback")
	}
	model, openLink := model.Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
	model, _ = model.Update(openLink())
	if adapter.opened.Title != "Roadmap" || !strings.Contains(model.View().Content, "browser unavailable") {
		t.Fatalf("open did not receive selected item or show its error")
	}
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !strings.Contains(model.View().Content, "Bookmarks") {
		t.Fatalf("expected to return to list")
	}
}

func TestDashboardFitsEveryHeight(t *testing.T) {
	model := ready(t, 50, 15, nil)
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	for height := 1; height <= 20; height++ {
		model, _ = model.Update(tea.WindowSizeMsg{Width: 50, Height: height})
		lines := strings.Split(model.View().Content, "\n")
		if len(lines) > height {
			t.Errorf("height %d rendered %d lines", height, len(lines))
		}
	}
}

type recoveringSource struct {
	bookmarks
	loads int
}

func (source *recoveringSource) List(ctx context.Context) (sdk.List, error) {
	source.loads++
	if source.loads == 1 {
		return sdk.List{}, errors.New("fixture offline")
	}
	return source.bookmarks.List(ctx)
}

func TestRefreshRecoversFromSourceError(t *testing.T) {
	model := sdk.New(t.Context(), "Bookmarks", &recoveringSource{}, nil)
	model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	model, _ = model.Update(model.Init()())
	if !strings.Contains(model.View().Content, "fixture offline") {
		t.Fatal("expected source error in dashboard")
	}
	model, refresh := model.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	model, _ = model.Update(refresh())
	if !strings.Contains(model.View().Content, "Release notes") || strings.Contains(model.View().Content, "fixture offline") {
		t.Fatal("expected refreshed items to replace source error")
	}
}

func TestLateDetailsCannotReplaceCurrentSelection(t *testing.T) {
	model := ready(t, 80, 20, nil)
	model, first := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	model, second := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model, _ = model.Update(second())
	model, _ = model.Update(first())
	if content := model.View().Content; !strings.Contains(content, "Includes Roadmap") || strings.Contains(content, "Includes Release notes") {
		t.Fatal("late response replaced the active details")
	}
}

func TestDetailIndicatorsFitNarrowPanes(t *testing.T) {
	model := ready(t, 14, 20, nil)
	model, open := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model, _ = model.Update(open())
	lines := strings.Split(sgr.ReplaceAllString(model.View().Content, ""), "\n")
	for _, line := range lines {
		if displaywidth.String(line) > 14 {
			t.Fatalf("detail line overflows the pane: %q", line)
		}
	}
	if !strings.Contains(strings.Join(lines, "\n"), "✓ Passed\nUnit tests") {
		t.Fatalf("expected the indicator and check name on separate lines: %q", lines)
	}
}

func TestMarkdownDetailsRenderAndWrapWithinViewport(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	model := sdk.New(t.Context(), "Bookmarks", markdownBookmarks{}, nil)
	model, _ = model.Update(tea.WindowSizeMsg{Width: 52, Height: 20})
	model, _ = model.Update(model.Init()())
	model, open := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model, _ = model.Update(open())
	content := model.View().Content
	plain := ansi.Strip(content)
	for _, want := range []string{"Release notes", "important", "guide", "First item"} {
		if !strings.Contains(plain, want) {
			t.Errorf("rendered markdown is missing %q: %q", want, plain)
		}
	}
	for _, syntax := range []string{"## Release", "**important**", "[guide](", "```go"} {
		if strings.Contains(plain, syntax) {
			t.Errorf("markdown syntax %q was not rendered: %q", syntax, plain)
		}
	}
	if !sgr.MatchString(content) {
		t.Fatal("expected styled Markdown output")
	}
	for _, line := range strings.Split(plain, "\n") {
		if ansi.StringWidthWc(line) > 52 {
			t.Errorf("rendered line exceeds the pane: %q", line)
		}
	}
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	if content := ansi.Strip(model.View().Content); !strings.Contains(content, "fmt.Println") {
		t.Fatalf("scrolling did not reveal the end of the Markdown content: %q", content)
	}
}

func TestMarkdownDetailsRespectNoColorAndStripSourceControls(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	model := sdk.New(t.Context(), "Bookmarks", markdownBookmarks{}, nil)
	model, _ = model.Update(tea.WindowSizeMsg{Width: 52, Height: 20})
	model, _ = model.Update(model.Init()())
	model, open := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model, _ = model.Update(open())
	content := model.View().Content
	if sgr.MatchString(content) {
		t.Fatalf("expected color-free Markdown: %q", content)
	}
	if strings.Contains(content, "\x1b") {
		t.Fatalf("expected terminal control sequences to be stripped: %q", content)
	}
}

func TestMarkdownDetailsFitNarrowPanes(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	model := sdk.New(t.Context(), "Bookmarks", markdownBookmarks{}, nil)
	model, _ = model.Update(tea.WindowSizeMsg{Width: 14, Height: 20})
	model, _ = model.Update(model.Init()())
	model, open := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model, _ = model.Update(open())
	for _, line := range strings.Split(model.View().Content, "\n") {
		if width := ansi.StringWidthWc(line); width > 14 {
			t.Errorf("Markdown line exceeds the narrow pane (%d columns): %q", width, line)
		}
	}
}

func TestNoColorKeepsStatusIcons(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	model := sdk.New(t.Context(), "Bookmarks", bookmarks{}, nil)
	model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	model, _ = model.Update(model.Init()())
	content := model.View().Content
	if sgr.MatchString(content) || !strings.Contains(content, "✓ CI passed") {
		t.Fatalf("expected status icons without ANSI color: %q", content)
	}
}

type refreshSource struct {
	bookmarks
	list sdk.List
	err  error
}

func (source *refreshSource) List(context.Context) (sdk.List, error) {
	return source.list, source.err
}

func TestRefreshKeepsSelectedRowsAndOpenDetailsUsable(t *testing.T) {
	first := sdk.Item{Title: "First PR", URL: "first"}
	second := sdk.Item{Title: "Second PR", URL: "second"}
	source := &refreshSource{list: sdk.List{Items: []sdk.Item{first, second}}}
	model := sdk.New(t.Context(), "Pull requests", source, nil)
	model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	model, _ = model.Update(model.Init()())
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	source.list.Items = []sdk.Item{second, first}
	model, refresh := model.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	if !strings.Contains(model.View().Content, "Second PR") {
		t.Fatal("refresh hid the current rows")
	}
	model, details := model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if details == nil {
		t.Fatal("could not open a PR during refresh")
	}
	model, _ = model.Update(refresh())
	model, _ = model.Update(details())
	if !strings.Contains(model.View().Content, "Includes Second PR") {
		t.Fatal("refresh changed the open details")
	}
	model, _ = model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !strings.Contains(sgr.ReplaceAllString(model.View().Content, ""), "▌› Second PR") {
		t.Fatal("refresh did not preserve selection by URL")
	}

	source.err = context.DeadlineExceeded
	model, refresh = model.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	model, _ = model.Update(refresh())
	if content := model.View().Content; !strings.Contains(content, "Second PR") || !strings.Contains(content, "Refresh timed out") {
		t.Fatalf("timeout should leave the saved rows and show a warning: %q", content)
	}

	source.err = nil
	source.list.Items = nil
	model, refresh = model.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	model, details = model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	model, _ = model.Update(refresh())
	model, _ = model.Update(details())
	if !strings.Contains(model.View().Content, "Includes Second PR") {
		t.Fatal("removing the last row invalidated the open details")
	}
}

type cachedSource struct {
	bookmarks
	refresh sdk.ListRefresh
}

func (source *cachedSource) PrepareList(context.Context) sdk.ListRefresh {
	return source.refresh
}

func TestCachedListShowsBeforeLiveResultAndClearsOnAccountChange(t *testing.T) {
	source := &cachedSource{refresh: sdk.ListRefresh{
		Scope: "first-account",
		Saved: &sdk.List{
			Items:     []sdk.Item{{Title: "Saved PR", URL: "saved"}},
			UpdatedAt: time.Now(),
		},
		Load: func(context.Context) (sdk.List, string, error) {
			return sdk.List{}, "first-account", context.DeadlineExceeded
		},
	}}
	model := sdk.New(t.Context(), "Pull requests", source, nil)
	model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	model, load := model.Update(model.Init()())
	if content := model.View().Content; !strings.Contains(content, "Saved PR") || !strings.Contains(content, "Refreshing") {
		t.Fatalf("saved rows did not render before the live request: %q", content)
	}
	model, _ = model.Update(load())
	if content := model.View().Content; !strings.Contains(content, "Saved PR") ||
		!strings.Contains(content, "Refresh timed out") || !strings.Contains(content, "Last updated") {
		t.Fatalf("timeout did not retain the saved rows and timestamp: %q", content)
	}

	source.refresh.Scope, source.refresh.Saved = "second-account", nil
	source.refresh.Load = func(context.Context) (sdk.List, string, error) {
		return sdk.List{Items: []sdk.Item{{Title: "Current PR", URL: "current"}}}, "second-account", nil
	}
	model, prepare := model.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	model, load = model.Update(prepare())
	if strings.Contains(model.View().Content, "Saved PR") {
		t.Fatal("refresh retained rows from the previous account")
	}
	model, _ = model.Update(load())
	if !strings.Contains(model.View().Content, "Current PR") {
		t.Fatal("refresh failed to render the current account's rows")
	}
}
