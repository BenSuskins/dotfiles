package today

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/claude"
	"github.com/BenSuskins/dotfiles/programs/rex/internal/linear"
	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

var now = time.Date(2026, 12, 31, 13, 0, 0, 0, time.Local)

func pull(number, title string, labels ...string) sdk.Item {
	item := sdk.Item{Title: title, URL: "https://github.com/acme/shop/pull/" + number, Subtitle: "acme/shop#" + number}
	for _, label := range labels {
		item.Statuses = append(item.Statuses, sdk.Badge{Label: label})
	}
	return item
}

func issues(t *testing.T, contents string) []linear.Issue {
	t.Helper()
	var issues []linear.Issue
	if err := json.Unmarshal([]byte(contents), &issues); err != nil {
		t.Fatal(err)
	}
	return issues
}

// shown prints each item as "title|group|alert".
func shown(items []sdk.Item) []string {
	var lines []string
	for _, item := range items {
		lines = append(lines, item.Title+"|"+item.Data["group"]+"|"+item.Data["alert"])
	}
	return lines
}

func TestArrangeIssues(t *testing.T) {
	found := inputs{issues: issues(t, `[
		{"identifier":"E-1","title":"started","state":{"type":"started"}},
		{"identifier":"E-2","title":"overdue","state":{"type":"backlog"},"dueDate":"2026-12-30"},
		{"identifier":"E-3","title":"today","state":{"type":"unstarted"},"dueDate":"2026-12-31"},
		{"identifier":"E-4","title":"low","state":{"type":"unstarted"},"priority":4},
		{"identifier":"E-5","title":"urgent","state":{"type":"unstarted"},"priority":1,"cycle":{"isFuture":false}},
		{"identifier":"E-6","title":"next cycle","state":{"type":"unstarted"},"cycle":{"isFuture":true}},
		{"identifier":"E-7","title":"blocked","state":{"type":"started"},"inverseRelations":{"nodes":[
			{"type":"blocks","issue":{"identifier":"E-8","state":{"type":"started"}}},
			{"type":"related","issue":{"identifier":"E-9","state":{"type":"started"}}}]}},
		{"identifier":"E-10","title":"unblocked","state":{"type":"started"},"inverseRelations":{"nodes":[
			{"type":"blocks","issue":{"identifier":"E-11","state":{"type":"completed"}}}]}}
	]`)}
	want := []string{
		"overdue|needs|overdue", "today|needs|due today", "urgent|next|", "low|next|",
		"started|progress|", "next cycle||", "blocked|blocked|blocked by E-8", "unblocked|progress|",
	}
	if got := shown(arrange(found, now)); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestArrangeJoinsPullRequests(t *testing.T) {
	found := inputs{
		issues: issues(t, `[
			{"identifier":"E-1","title":"by link","state":{"name":"In Review","type":"started"},"attachments":{"nodes":[{"url":"https://github.com/acme/shop/pull/1"}]}},
			{"identifier":"E-2","title":"by title","state":{"type":"started"}}
		]`),
		mine: []sdk.Item{
			pull("1", "Fix it", "CI failed", "Merge conflicts"),
			pull("2", "[e-2] Ship it", "CI passed", "Approved"),
			pull("3", "E-22 is another issue", "CI passed", "No review decision"),
			pull("4", "Waiting", "CI passed", "Review required"),
			pull("5", "Running", "CI pending", "Approved"),
		},
		reviews: []sdk.Item{pull("6", "Review me", "CI passed"), pull("7", "Not yet", "CI failed"), pull("8", "Soon", "CI pending")},
	}
	draft := pull("9", "Draft", "CI failed")
	draft.Badge.Label = "Draft"
	found.mine, found.reviews = append(found.mine, draft), append(found.reviews, draft)

	items := arrange(found, now)
	want := []string{
		"by link|needs|CI failed · conflicts", "by title|needs|can merge",
		"E-22 is another issue|needs|can merge", "Review me|review|", "Soon|review|CI running",
	}
	if got := shown(items); !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if items[0].Subtitle != "E-1 · In Review · PR #1" || items[0].Data["pull"] != found.mine[0].URL {
		t.Errorf("joined item = %+v", items[0])
	}
}

func TestThreads(t *testing.T) {
	threads, err := claude.ParseThreads([]byte(`[
		{"id":"old","name":"E-1 Fix","kind":"background","state":"done","startedAt":1},
		{"id":"a","name":"E-1 Fix again","kind":"background","state":"blocked","waitingFor":"input needed","cwd":"/src/shop/.claude/worktrees/x","startedAt":2},
		{"id":"b","name":"E-12 Other","kind":"background","state":"working","startedAt":3},
		{"id":"c","kind":"interactive","state":"blocked"}
	]`))
	if err != nil || len(threads) != 3 {
		t.Fatalf("claude.ParseThreads() = %+v, %v", threads, err)
	}
	waiting := threadItems(threads)
	if len(waiting) != 1 || waiting[0].Data["alert"] != "question" || waiting[0].Subtitle != "Claude · shop" {
		t.Errorf("threadItems() = %+v", waiting)
	}
	items := arrange(inputs{threads: threads, issues: issues(t, `[
		{"identifier":"E-1","state":{"name":"Doing","type":"started","position":2}},
		{"identifier":"E-2","state":{"name":"Done","type":"completed"},"dueDate":"2026-12-01"}
	]`)}, now)
	done, issue := items[1], items[2] // The earliest due date comes first.
	if issue.Data["agent"] != "a" || issue.Data["agent_state"] != "blocked" || issue.Data["alert"] != "Claude waiting" || issue.Data["column"] != "Doing" {
		t.Errorf("issue with an agent = %+v", issue)
	}
	// Finished work is only on the board, after work in progress.
	if done.Data["group"] != "" || done.Data["alert"] != "" || done.Data["column_order"] <= issue.Data["column_order"] {
		t.Errorf("completed issue = %+v", done)
	}
}

func TestFinishedThread(t *testing.T) {
	found := inputs{
		threads: []claude.Thread{{ID: "a", Name: "E-1 Fix", State: "done"}},
		changes: map[string]lineCount{"a": {14, 1}},
		issues:  issues(t, `[{"identifier":"E-1","state":{"name":"Doing","type":"started"}}]`),
	}
	item := arrange(found, now)[0]
	if item.Data["group"] != needsYou || item.Data["alert"] != "Claude finished" || item.Data["added"] != "14" || item.Data["removed"] != "1" {
		t.Errorf("finished issue = %+v", item)
	}
	// What else needs the person wins, and the state moves to the subtitle.
	found.issues = issues(t, `[{"identifier":"E-1","state":{"name":"Doing","type":"started"},"dueDate":"2000-01-01"}]`)
	if item := arrange(found, now)[0]; item.Data["alert"] != "overdue" || item.Subtitle != "E-1 · Doing · Claude finished" {
		t.Errorf("overdue issue = %+v", item)
	}
}

func TestDescribe(t *testing.T) {
	offline := errors.New("offline")
	tests := []struct {
		name     string
		failures [4]error
		complete bool
		fails    bool
		notice   string
	}{
		{"all loaded", [4]error{}, true, false, ""},
		{"no key", [4]error{linear.ErrNoKey}, true, false, "Add a Linear API key"},
		{"one failed", [4]error{nil, offline}, false, false, "Could not load your pull requests: offline"},
		{"all failed", [4]error{linear.ErrNoKey, offline, offline, offline}, false, true, "offline"},
	}
	for _, test := range tests {
		var list sdk.List
		complete, err := describe(&list, false, test.failures)
		if complete != test.complete || (err != nil) != test.fails || !strings.Contains(list.Notice, test.notice) {
			t.Errorf("%s: complete %v, error %v, notice %q", test.name, complete, err, list.Notice)
		}
	}
}

func TestIssueSectionsSortsComments(t *testing.T) {
	var details linear.Details
	details.Comments.Nodes = []linear.Comment{
		{Body: "second", CreatedAt: now.Add(time.Hour)}, {Body: "first", CreatedAt: now},
	}
	sections := issueSections(details)
	discussion := sections[len(sections)-1].Entries
	if len(discussion) != 5 || discussion[1].Text != "first" || discussion[2] != (sdk.DetailEntry{}) || discussion[4].Text != "second" {
		t.Errorf("discussion = %+v", discussion)
	}
}
