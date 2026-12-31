package pullrequests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

type GitHub struct {
	cache sdk.Cache
	view  View
}

// View selects which open pull requests the source returns.
type View uint8

const (
	ViewMyPullRequests View = iota
	ViewReviewRequests
)

func (view View) search(login string) (string, error) {
	switch view {
	case ViewMyPullRequests:
		return "is:pr is:open author:" + login, nil
	case ViewReviewRequests:
		return "is:pr is:open user-review-requested:@me", nil
	default:
		return "", fmt.Errorf("unsupported pull request view %d", view)
	}
}

const searchLimit = 1000
const changedFilesLimit = 3000

type searchPage struct {
	Total      int  `json:"total_count"`
	Incomplete bool `json:"incomplete_results"`
	Items      []struct {
		Title      string
		NodeID     string `json:"node_id"`
		Number     int
		Repository string `json:"repository_url"`
		URL        string `json:"html_url"`
		Draft      bool
		UpdatedAt  time.Time `json:"updated_at"`
	}
}

func (source GitHub) List(ctx context.Context) (sdk.List, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	list, _, err := listPullRequests(ctx, github, source.view)
	return list, err
}

func listPullRequests(ctx context.Context, request githubRequest, view View) (sdk.List, bool, error) {
	login, err := request(ctx, "api", "--hostname", "github.com", "user", "--jq", ".login")
	if err != nil {
		return sdk.List{}, false, fmt.Errorf("find signed-in GitHub account: %w", err)
	}
	account := strings.TrimSpace(string(login))
	if account == "" {
		return sdk.List{}, false, errors.New("GitHub returned no signed-in account")
	}
	search, err := view.search(account)
	if err != nil {
		return sdk.List{}, false, err
	}
	var pages []searchPage
	err = request.readJSON(ctx, &pages, "api", "--hostname", "github.com", "--method", "GET", "--paginate", "--slurp", "search/issues",
		"-f", "q="+search, "-f", "sort=updated", "-f", "order=desc", "-f", "per_page=100")
	if err != nil {
		return sdk.List{}, false, fmt.Errorf("list open pull requests: %w", err)
	}
	var list sdk.List
	incomplete := len(pages) == 0
	var total, drafts int
	seen := make(map[string]bool)
	var ids []string
	positions := make(map[string]int)
	for _, page := range pages {
		total = max(total, page.Total)
		if page.Incomplete {
			incomplete = true
			list.Notice = "GitHub reported incomplete results."
		}
		for _, candidate := range page.Items {
			if seen[candidate.URL] {
				continue
			}
			seen[candidate.URL] = true
			subtitle := fmt.Sprintf("%s#%d", strings.TrimPrefix(candidate.Repository, "https://api.github.com/repos/"), candidate.Number)
			if !candidate.UpdatedAt.IsZero() {
				subtitle += " · updated " + candidate.UpdatedAt.Local().Format("Jan 2, 15:04")
			}
			var badge sdk.Badge
			if candidate.Draft {
				drafts++
				badge = sdk.Badge{Label: "Draft", Tone: sdk.Neutral}
			}
			if candidate.NodeID != "" {
				ids = append(ids, candidate.NodeID)
				positions[candidate.NodeID] = len(list.Items)
			}
			list.Items = append(list.Items, sdk.Item{Title: candidate.Title, URL: candidate.URL, Subtitle: subtitle, Badge: badge})
		}
	}
	list.Summary = fmt.Sprintf("%d open · %d draft", len(list.Items), drafts)
	if total > searchLimit {
		list.Notice = fmt.Sprintf("Showing %d of %d PRs. GitHub search caps results at %d.", len(list.Items), total, searchLimit)
	} else if len(list.Items) < total && list.Notice == "" {
		list.Notice = fmt.Sprintf("Showing %d of %d PRs reported by GitHub.", len(list.Items), total)
	}
	states, statusErrors := loadStatuses(ctx, request, ids)
	if err := ctx.Err(); err != nil {
		return sdk.List{}, false, err
	}
	for id, index := range positions {
		item := &list.Items[index]
		item.Statuses = states[id].badges(item.Badge.Label == "Draft")
	}
	if len(states) < len(list.Items) {
		if list.Notice != "" {
			list.Notice += " "
		}
		list.Notice += "CI and review status unavailable for some PRs."
	}
	complete := !incomplete && !statusErrors && len(states) == len(list.Items) && len(list.Items) >= min(total, searchLimit)
	return list, complete, nil
}

type overview struct {
	Body              string
	IsDraft           bool
	ReviewDecision    string
	StatusCheckRollup []struct {
		Name       string
		Context    string
		Status     string
		State      string
		Conclusion string
	}
}

func (details overview) sections() []sdk.Section {
	state := sdk.Badge{Label: "Ready for review", Tone: sdk.Informational}
	if details.IsDraft {
		state = sdk.Badge{Label: "Draft", Tone: sdk.Neutral}
	}
	review := reviewBadge(details.ReviewDecision)
	if review.Label == "" {
		review.Label = "No review decision"
	}
	description := details.Body
	if strings.TrimSpace(description) == "" {
		description = "No description."
	}
	overview := sdk.Section{Title: "Overview", Layout: sdk.Overview, Entries: []sdk.DetailEntry{
		{Badge: state}, {Badge: review}, {}, {Text: description, Format: sdk.Markdown},
	}}
	checks := sdk.Section{Title: "CI checks", Layout: sdk.Checks}
	for _, check := range details.StatusCheckRollup {
		name, outcome := check.Name, check.Conclusion
		if name == "" {
			name = check.Context
		}
		if outcome == "" {
			outcome = check.State
		}
		if outcome == "" {
			outcome = check.Status
		}
		checks.Entries = append(checks.Entries, sdk.DetailEntry{Text: name, Badge: checkBadge(outcome)})
	}
	if len(checks.Entries) == 0 {
		checks.Entries = []sdk.DetailEntry{{Badge: sdk.Badge{Label: "No checks reported"}}}
	}
	return []sdk.Section{overview, checks}
}

type changedFile struct {
	Filename string
}

type discussionEntry struct {
	User struct {
		Login string
	}
	Body      string
	State     string
	Path      string
	Created   time.Time `json:"created_at"`
	Submitted time.Time `json:"submitted_at"`
}

func (entry discussionEntry) time() time.Time {
	if !entry.Submitted.IsZero() {
		return entry.Submitted
	}
	return entry.Created
}

func (entry discussionEntry) details() []sdk.DetailEntry {
	name := entry.User.Login
	if name == "" {
		name = "Unknown account"
	}
	if !entry.time().IsZero() {
		name += " · " + entry.time().Local().Format("2006-01-02 15:04")
	}
	if entry.Path != "" {
		name += " · " + entry.Path
	}
	details := []sdk.DetailEntry{{Text: name, Badge: reviewBadge(entry.State)}}
	if strings.TrimSpace(entry.Body) != "" {
		details = append(details, sdk.DetailEntry{Text: entry.Body, Format: sdk.Markdown})
	}
	return details
}

func (GitHub) Details(ctx context.Context, item sdk.Item) ([]sdk.Section, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	pull, issue, err := endpoints(item.URL)
	if err != nil {
		return nil, err
	}

	var summary overview
	if err := githubRequest(github).readJSON(ctx, &summary, "pr", "view", item.URL, "--json", "body,isDraft,reviewDecision,statusCheckRollup"); err != nil {
		return nil, fmt.Errorf("load pull request overview: %w", err)
	}
	sections := summary.sections()

	files, err := readPages[changedFile](ctx, pull+"/files")
	if err != nil {
		sections = append(sections, sdk.Section{Title: "Changed files", Layout: sdk.Paths, Entries: []sdk.DetailEntry{{Text: err.Error(), Badge: sdk.Badge{Label: "Could not load files", Tone: sdk.Negative}}}})
	} else {
		names := make([]string, 0, len(files))
		for _, file := range files {
			names = append(names, file.Filename)
		}
		section := sdk.Section{Title: "Changed files", Layout: sdk.Paths, Text: strings.Join(names, "\n")}
		if len(names) == 0 {
			section.Entries = []sdk.DetailEntry{{Badge: sdk.Badge{Label: "No changed files"}}}
		} else if len(files) >= changedFilesLimit {
			section.Entries = []sdk.DetailEntry{{Badge: sdk.Badge{Label: "File list may be incomplete", Tone: sdk.Warning}}}
		}
		sections = append(sections, section)
	}

	var discussion []discussionEntry
	var messages []sdk.DetailEntry
	for _, stream := range []struct{ name, endpoint string }{
		{"comments", issue + "/comments"},
		{"reviews", pull + "/reviews"},
		{"inline comments", pull + "/comments"},
	} {
		entries, err := readPages[discussionEntry](ctx, stream.endpoint)
		if err != nil {
			messages = appendMessage(messages, sdk.DetailEntry{Text: err.Error(), Badge: sdk.Badge{Label: "Could not load " + stream.name, Tone: sdk.Negative}})
		}
		discussion = append(discussion, entries...)
	}
	sort.SliceStable(discussion, func(first, second int) bool {
		return discussion[first].time().Before(discussion[second].time())
	})
	for _, entry := range discussion {
		if entry.State != "PENDING" {
			messages = appendMessage(messages, entry.details()...)
		}
	}
	if len(messages) == 0 {
		messages = append(messages, sdk.DetailEntry{Badge: sdk.Badge{Label: "No discussion yet"}})
	}
	return append(sections, sdk.Section{Title: "Discussion", Layout: sdk.Discussion, Entries: messages}), nil
}

// appendMessage puts an empty entry between messages, as sdk.Discussion needs.
func appendMessage(messages []sdk.DetailEntry, message ...sdk.DetailEntry) []sdk.DetailEntry {
	if len(messages) > 0 {
		messages = append(messages, sdk.DetailEntry{})
	}
	return append(messages, message...)
}

func endpoints(rawURL string) (string, string, error) {
	address, err := url.Parse(rawURL)
	if err != nil || address.Scheme != "https" || address.Host != "github.com" || address.User != nil {
		return "", "", errors.New("pull request URL is not a GitHub HTTPS link")
	}
	parts := strings.Split(strings.TrimPrefix(address.EscapedPath(), "/"), "/")
	if len(parts) != 4 || parts[0] == "" || parts[1] == "" || parts[2] != "pull" {
		return "", "", errors.New("pull request URL has no repository and PR number")
	}
	number, err := strconv.Atoi(parts[3])
	if err != nil || number < 1 {
		return "", "", errors.New("pull request URL has an invalid PR number")
	}
	repository := "repos/" + parts[0] + "/" + parts[1]
	return fmt.Sprintf("%s/pulls/%d", repository, number), fmt.Sprintf("%s/issues/%d", repository, number), nil
}

func readPages[Item any](ctx context.Context, endpoint string) ([]Item, error) {
	var pages [][]Item
	err := githubRequest(github).readJSON(ctx, &pages, "api", "--hostname", "github.com", "--method", "GET", "--paginate", "--slurp", endpoint, "-f", "per_page=100")
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, page := range pages {
		items = append(items, page...)
	}
	return items, nil
}

type githubRequest func(context.Context, ...string) ([]byte, error)

func (request githubRequest) readJSON(ctx context.Context, destination any, arguments ...string) error {
	output, err := request(ctx, arguments...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(output, destination); err != nil {
		return fmt.Errorf("decode GitHub response: %w", err)
	}
	return nil
}

func github(ctx context.Context, arguments ...string) ([]byte, error) {
	return runGitHub(ctx, "", arguments...)
}

func runGitHub(ctx context.Context, token string, arguments ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "gh", arguments...)
	command.Env = append(os.Environ(), "GH_HOST=github.com", "GH_PROMPT_DISABLED=1")
	if token != "" {
		command.Env = append(command.Env, "GH_TOKEN="+token)
	}
	output, err := command.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		message := strings.TrimSpace(string(failed.Stderr))
		if token != "" {
			message = strings.ReplaceAll(message, token, "[redacted]")
		}
		if message != "" {
			return output, errors.New(message)
		}
	}
	return output, err
}
