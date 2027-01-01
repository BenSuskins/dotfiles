// Package today answers "what needs me now?" from Linear issues, GitHub pull
// requests and Claude threads.
package today

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/claude"
	"github.com/BenSuskins/dotfiles/programs/rex/internal/linear"
	"github.com/BenSuskins/dotfiles/programs/rex/internal/pullrequests"
	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

// The groups, which ../../blocks/today.lua puts in order.
const (
	needsYou   = "needs"
	inProgress = "progress"
	toReview   = "review"
	upNext     = "next"
	blocked    = "blocked"
)

// Source combines the three. A source that fails leaves a notice, so the others
// still show.
type Source struct {
	Claude    string // The Claude Code program. Empty leaves threads out.
	Workspace string // The folder that holds the repositories, for Start.
	cache     sdk.Cache
	folders   string // The file that remembers the last folder of each team.
}

// New keeps the last complete list in the user cache directory.
func New(claude, workspace string) Source {
	source := Source{Claude: claude, Workspace: workspace}
	if directory, err := os.UserCacheDir(); err == nil {
		source.cache = sdk.Cache{Path: filepath.Join(directory, "repos", "today-v2.json")}
		source.folders = filepath.Join(directory, "repos", "today-folders-v1.json")
	}
	return source
}

func (source Source) List(ctx context.Context) (sdk.List, error) {
	list, _, err := source.PrepareList(ctx).Load(ctx)
	return list, err
}

func (source Source) PrepareList(ctx context.Context) sdk.ListRefresh {
	key := linear.FindKey(ctx)
	mine := pullrequests.NewGitHub(pullrequests.ViewMyPullRequests).PrepareList(ctx)
	reviews := pullrequests.NewGitHub(pullrequests.ViewReviewRequests).PrepareList(ctx)
	scope := scopeOf(key, mine.Scope)
	return sdk.ListRefresh{
		Scope: scope,
		Saved: source.cache.Read(scope),
		Load: func(ctx context.Context) (sdk.List, string, error) {
			ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
			defer cancel()
			now := time.Now()
			var found inputs
			var more bool
			var failures [4]error
			var mineScope string
			var group sync.WaitGroup
			group.Go(func() { found.issues, more, failures[0] = linear.Client{Key: key}.Issues(ctx, now) })
			group.Go(func() { found.mine, mineScope, failures[1] = loadPulls(ctx, mine) })
			group.Go(func() { found.reviews, _, failures[2] = loadPulls(ctx, reviews) })
			if source.Claude != "" {
				group.Go(func() { found.threads, failures[3] = claude.Threads(ctx, source.Claude) })
			}
			group.Wait()
			found.changes = changesOf(ctx, found)

			list := sdk.List{Items: arrange(found, now), UpdatedAt: now}
			complete, err := describe(&list, more, failures)
			if err != nil {
				return sdk.List{}, "", err
			}
			scope := scopeOf(key, mineScope)
			if complete {
				source.cache.Write(scope, list)
			}
			return list, scope, nil
		},
	}
}

func loadPulls(ctx context.Context, refresh sdk.ListRefresh) ([]sdk.Item, string, error) {
	list, scope, err := refresh.Load(ctx)
	return list.Items, scope, err
}

// describe puts what is missing in the notice. It fails if nothing loaded.
func describe(list *sdk.List, more bool, failures [4]error) (complete bool, err error) {
	names := [4]string{"Linear", "your pull requests", "reviews", "Claude threads"}
	var notices []string
	complete = true
	failed := 0
	for index, failure := range failures {
		if errors.Is(failure, linear.ErrNoKey) {
			notices = append(notices, "Add a Linear API key to see your issues.")
			failed++
		} else if failure != nil {
			notices = append(notices, "Could not load "+names[index]+": "+failure.Error())
			complete = false
			failed++
		}
	}
	if more {
		notices = append(notices, "Linear has more issues than this list shows.")
	}
	list.Notice = strings.Join(notices, " ")
	if failed == len(failures) {
		return false, errors.New(list.Notice)
	}
	return complete, nil
}

// scopeOf identifies the accounts without keeping their credentials.
func scopeOf(linearKey, githubScope string) string {
	if linearKey == "" && githubScope == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(linearKey + "\x00" + githubScope))
	return hex.EncodeToString(digest[:])
}

type inputs struct {
	issues        []linear.Issue
	mine, reviews []sdk.Item
	threads       []claude.Thread
	changes       map[string]lineCount // By the ID of the thread.
}

type lineCount struct{ added, removed int }

// changesOf counts the lines of the finished threads that belong to an issue.
func changesOf(ctx context.Context, found inputs) map[string]lineCount {
	counts := map[string]lineCount{}
	var lock sync.Mutex
	var group sync.WaitGroup
	for _, issue := range found.issues {
		agent := threadOf(issue, found.threads)
		if agent == nil || agent.State != "done" {
			continue
		}
		folder, worktree := agent.Project()
		if worktree == "" {
			continue
		}
		group.Go(func() {
			if added, removed, err := claude.Changes(ctx, folder, worktree); err == nil {
				lock.Lock()
				defer lock.Unlock()
				counts[agent.ID] = lineCount{added, removed}
			}
		})
	}
	group.Wait()
	return counts
}

// arrange chooses what to show, in which group, and why. An issue and its open
// pull request are one item.
func arrange(found inputs, now time.Time) []sdk.Item {
	items := threadItems(found.threads)
	linked := make(map[string]bool)
	issues := slices.Clone(found.issues)
	slices.SortStableFunc(issues, func(a, b linear.Issue) int {
		return cmp.Or(cmp.Compare(dueOrder(a), dueOrder(b)), cmp.Compare(priorityOrder(a), priorityOrder(b)))
	})
	for _, issue := range issues {
		pull := pullOf(issue, found.mine)
		if pull != nil {
			linked[pull.URL] = true
		}
		agent := threadOf(issue, found.threads)
		item := issueItem(issue, pull, agent, now)
		if agent != nil {
			if count := found.changes[agent.ID]; count.added+count.removed > 0 {
				item.Data["added"], item.Data["removed"] = strconv.Itoa(count.added), strconv.Itoa(count.removed)
			}
		}
		items = append(items, item)
	}
	for _, pull := range found.mine {
		if alert, tone := pullAlert(pull); alert != "" && !linked[pull.URL] {
			items = append(items, withData(pull, needsYou, "pull", alert, tone))
		}
	}
	for _, pull := range found.reviews {
		switch {
		case has(pull, "Draft"), has(pull, "CI failed"):
			// The author has work to do first.
		case has(pull, "CI pending"):
			items = append(items, withData(pull, toReview, "pull", "CI running", sdk.Warning))
		default:
			items = append(items, withData(pull, toReview, "pull", "", sdk.Neutral))
		}
	}
	return items
}

// issueItem leaves the group empty for issues that only the board shows.
func issueItem(issue linear.Issue, pull *sdk.Item, agent *claude.Thread, now time.Time) sdk.Item {
	card := issue.Identifier
	item := sdk.Item{Title: issue.Title, URL: issue.URL, Subtitle: issue.Identifier + " · " + issue.State.Name}
	if issue.PriorityLabel != "" && issue.Priority > 0 {
		tone := sdk.Neutral
		if issue.Priority == 1 {
			tone = sdk.Negative
		}
		item.Statuses = []sdk.Badge{{Label: issue.PriorityLabel, Tone: tone}}
	}

	group, alert, tone := "", "", sdk.Neutral
	switch issue.State.Type {
	case "started":
		group = inProgress
	case "unstarted":
		if issue.Cycle == nil || !issue.Cycle.IsFuture {
			group = upNext
		}
	}
	if blockers := issue.Blockers(); len(blockers) > 0 && group != "" {
		group, alert, tone = blocked, "blocked by "+strings.Join(blockers, ", "), sdk.Warning
	}
	today := now.Format(time.DateOnly)
	if issue.State.Type == "completed" {
		alert, tone = "", sdk.Neutral
	} else if issue.DueDate != "" && issue.DueDate < today {
		group, alert, tone = needsYou, "overdue", sdk.Negative
	} else if issue.DueDate == today {
		group, alert, tone = needsYou, "due today", sdk.Warning
	}
	if pull != nil {
		item.Subtitle += " · PR " + numberOf(*pull)
		card += " · PR " + numberOf(*pull)
		item.Statuses = append(item.Statuses, pull.Statuses...)
		if problem, problemTone := pullAlert(*pull); problem != "" {
			group, alert, tone = needsYou, problem, problemTone
		}
	}
	if state, known := agentStates[cmp.Or(agent, &claude.Thread{}).State]; known && issue.State.Type != "completed" {
		switch {
		case alert != "":
			item.Subtitle += " · " + state.text
			card += " · " + state.text
		case state.finished && pull == nil:
			// Nobody but the person can take it further.
			group, alert, tone = needsYou, state.text, state.tone
		default:
			alert, tone = state.text, state.tone
		}
	}
	item = withData(item, group, "issue", alert, tone)
	item.Data["branch"], item.Data["card"] = issue.BranchName, card
	item.Data["column"] = issue.State.Name
	item.Data["column_order"] = issue.State.Order()
	if agent != nil && live(*agent) {
		item.Data["agent"], item.Data["agent_cwd"], item.Data["agent_state"] = agent.ID, agent.CWD, agent.State
	}
	if pull != nil {
		item.Data["pull"], item.Data["pull_title"] = pull.URL, pull.Title
	}
	if due, err := time.Parse(time.DateOnly, issue.DueDate); err == nil && issue.DueDate != today && issue.State.Type != "completed" {
		item.Data["time"] = "due " + due.Format("Jan 2")
	} else if group == upNext && issue.Priority > 0 {
		item.Data["time"] = issue.PriorityLabel
	}
	return item
}

// withData copies the item and adds what the block needs besides its text.
func withData(item sdk.Item, group, kind, alert string, tone sdk.Tone) sdk.Item {
	item.Data = map[string]string{"group": group, "kind": kind}
	if alert != "" {
		item.Data["alert"], item.Data["tone"] = alert, tone.String()
	}
	return item
}

// pullAlert says what one of the person's own pull requests needs from them. It
// is empty while others or CI have work to do. The labels come from package
// pullrequests, and ../../blocks/pull_requests.lua groups by them too.
func pullAlert(pull sdk.Item) (string, sdk.Tone) {
	if has(pull, "Draft") {
		return "", sdk.Neutral
	}
	var problems []string
	for _, problem := range [][2]string{{"CI failed", "CI failed"}, {"Changes requested", "changes"}, {"Merge conflicts", "conflicts"}} {
		if has(pull, problem[0]) {
			problems = append(problems, problem[1])
		}
	}
	if len(problems) > 0 {
		return strings.Join(problems, " · "), sdk.Negative
	}
	// Without a required review, GitHub reports no decision.
	reviewed := has(pull, "Approved") || has(pull, "No review decision")
	if reviewed && !has(pull, "CI pending") && !has(pull, "CI unknown") {
		return "can merge", sdk.Positive
	}
	return "", sdk.Neutral
}

func has(item sdk.Item, label string) bool {
	return item.Badge.Label == label || slices.ContainsFunc(item.Statuses, func(badge sdk.Badge) bool { return badge.Label == label })
}

// pullOf finds the open pull request of an issue: the one that Linear links, or
// else one with the issue's identifier in its title.
func pullOf(issue linear.Issue, pulls []sdk.Item) *sdk.Item {
	for _, attachment := range issue.Attachments.Nodes {
		for index := range pulls {
			if strings.EqualFold(pulls[index].URL, attachment.URL) {
				return &pulls[index]
			}
		}
	}
	for index := range pulls {
		if claude.Mentions(pulls[index].Title, issue.Identifier) {
			return &pulls[index]
		}
	}
	return nil
}

func numberOf(pull sdk.Item) string {
	return "#" + pull.URL[strings.LastIndex(pull.URL, "/")+1:]
}

func dueOrder(issue linear.Issue) string { return cmp.Or(issue.DueDate, "9999") }

func priorityOrder(issue linear.Issue) int { return cmp.Or(issue.Priority, 5) }

// Details works for issues and pull requests.
func (source Source) Details(ctx context.Context, item sdk.Item) ([]sdk.Section, error) {
	if !linear.IsIssue(item.URL) {
		return pullrequests.GitHub{}.Details(ctx, item)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	details, err := linear.Client{Key: linear.FindKey(ctx)}.Details(ctx, item.URL)
	if err != nil {
		return nil, err
	}
	return issueSections(details), nil
}

func issueSections(details linear.Details) []sdk.Section {
	description := cmp.Or(strings.TrimSpace(details.Description), "No description.")
	overview := sdk.Section{Title: "Overview", Layout: sdk.Overview}
	if details.Project != nil {
		overview.Entries = append(overview.Entries, sdk.DetailEntry{Text: "Project: " + details.Project.Name}, sdk.DetailEntry{Text: " "})
	}
	overview.Entries = append(overview.Entries, sdk.DetailEntry{Text: description, Format: sdk.Markdown})
	sections := []sdk.Section{overview}

	links := sdk.Section{Title: "Links"}
	for _, attachment := range details.Attachments.Nodes {
		links.Entries = append(links.Entries, sdk.DetailEntry{Text: cmp.Or(attachment.Title, attachment.URL)})
	}
	if len(links.Entries) > 0 {
		sections = append(sections, links)
	}

	discussion := sdk.Section{Title: "Discussion", Layout: sdk.Discussion}
	for _, comment := range details.SortedComments() {
		if len(discussion.Entries) > 0 {
			discussion.Entries = append(discussion.Entries, sdk.DetailEntry{}) // Ends a message.
		}
		discussion.Entries = append(discussion.Entries,
			sdk.DetailEntry{Text: comment.Author() + " · " + comment.CreatedAt.Local().Format("2006-01-02 15:04")},
			sdk.DetailEntry{Text: cmp.Or(strings.TrimSpace(comment.Body), "No text."), Format: sdk.Markdown})
	}
	if len(discussion.Entries) == 0 {
		discussion.Entries = []sdk.DetailEntry{{Badge: sdk.Badge{Label: "No comments yet"}}}
	} else if details.Comments.PageInfo.HasNextPage {
		discussion.Title = "Discussion (only 50 comments shown)"
	}
	return append(sections, discussion)
}
