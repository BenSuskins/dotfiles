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

	"github.com/BenSuskins/dotfiles/repos/internal/links"
)

type GitHub struct{}

const searchLimit = 1000
const changedFilesLimit = 3000

type searchPage struct {
	Total      int  `json:"total_count"`
	Incomplete bool `json:"incomplete_results"`
	Items      []searchItem
}

type searchItem struct {
	ID         string `json:"node_id"`
	Title      string
	Repository string `json:"repository_url"`
	URL        string `json:"html_url"`
	Draft      bool
}

func (GitHub) List(ctx context.Context) (links.List, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	login, err := github(ctx, "api", "--hostname", "github.com", "user", "--jq", ".login")
	if err != nil {
		return links.List{}, fmt.Errorf("find signed-in GitHub account: %w", err)
	}
	account := strings.TrimSpace(string(login))
	if account == "" {
		return links.List{}, errors.New("GitHub returned no signed-in account")
	}
	search := "is:pr is:open author:" + account
	var pages []searchPage
	err = readJSON(ctx, &pages, "api", "--hostname", "github.com", "--method", "GET", "--paginate", "--slurp", "search/issues",
		"-f", "q="+search, "-f", "sort=updated", "-f", "order=desc", "-f", "per_page=100")
	if err != nil {
		return links.List{}, fmt.Errorf("list open pull requests: %w", err)
	}
	var list links.List
	var total int
	var candidates []searchItem
	var ids []string
	seen := make(map[string]bool)
	for _, page := range pages {
		total = max(total, page.Total)
		if page.Incomplete {
			list.Notice = "GitHub reported incomplete results."
		}
		for _, candidate := range page.Items {
			if seen[candidate.URL] {
				continue
			}
			seen[candidate.URL] = true
			candidates = append(candidates, candidate)
			if candidate.ID != "" {
				ids = append(ids, candidate.ID)
			}
		}
	}
	summaries := loadSummaries(ctx, ids)
	for _, candidate := range candidates {
		summary := summaries[candidate.ID]
		repository := strings.TrimPrefix(candidate.Repository, "https://api.github.com/repos/")
		list.Items = append(list.Items, links.Item{
			Title: candidate.Title,
			URL:   candidate.URL,
			Metadata: []links.Label{
				{Text: repository, Tone: links.ToneInformation},
				summary.ciLabel(),
				summary.reviewLabel(candidate.Draft),
			},
		})
	}
	if total > searchLimit {
		list.Notice = fmt.Sprintf("Showing %d of %d PRs. GitHub search caps results at %d.", len(list.Items), total, searchLimit)
	} else if len(list.Items) < total && list.Notice == "" {
		list.Notice = fmt.Sprintf("Showing %d of %d PRs reported by GitHub.", len(list.Items), total)
	}
	return list, nil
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

func (details overview) text() string {
	state := "Ready for review"
	if details.IsDraft {
		state = "Draft"
	}
	review := details.ReviewDecision
	if review == "" {
		review = "No review decision"
	}
	description := details.Body
	if strings.TrimSpace(description) == "" {
		description = "No description."
	}
	lines := []string{state, strings.ReplaceAll(review, "_", " "), "", description, "", "CI checks"}
	if len(details.StatusCheckRollup) == 0 {
		lines = append(lines, "No checks reported.")
	}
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
		lines = append(lines, name+" · "+strings.ReplaceAll(outcome, "_", " "))
	}
	return strings.Join(lines, "\n")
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

func (entry discussionEntry) text() string {
	name := entry.User.Login
	if name == "" {
		name = "Unknown account"
	}
	if !entry.time().IsZero() {
		name += " · " + entry.time().Local().Format("2006-01-02 15:04")
	}
	if entry.State != "" {
		name += " · " + strings.ReplaceAll(entry.State, "_", " ")
	}
	if entry.Path != "" {
		name += " · " + entry.Path
	}
	if strings.TrimSpace(entry.Body) == "" {
		return name
	}
	return name + "\n" + entry.Body
}

func (GitHub) Details(ctx context.Context, item links.Item) ([]links.Section, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	pull, issue, err := endpoints(item.URL)
	if err != nil {
		return nil, err
	}

	var summary overview
	if err := readJSON(ctx, &summary, "pr", "view", item.URL, "--json", "body,isDraft,reviewDecision,statusCheckRollup"); err != nil {
		return nil, fmt.Errorf("load pull request overview: %w", err)
	}
	sections := []links.Section{{Title: "Overview", Text: summary.text()}}

	files, err := readPages[changedFile](ctx, pull+"/files")
	if err != nil {
		sections = append(sections, links.Section{Title: "Changed files", Text: "Could not load files: " + err.Error()})
	} else {
		names := make([]string, 0, len(files))
		for _, file := range files {
			names = append(names, file.Filename)
		}
		if len(names) == 0 {
			names = append(names, "No changed files.")
		} else if len(files) >= changedFilesLimit {
			names = append(names, "", "GitHub may omit files beyond its changed-file limit.")
		}
		sections = append(sections, links.Section{Title: "Changed files", Text: strings.Join(names, "\n")})
	}

	var discussion []discussionEntry
	var messages []string
	for _, stream := range []struct{ name, endpoint string }{
		{"comments", issue + "/comments"},
		{"reviews", pull + "/reviews"},
		{"inline comments", pull + "/comments"},
	} {
		entries, err := readPages[discussionEntry](ctx, stream.endpoint)
		if err != nil {
			messages = append(messages, "Could not load "+stream.name+": "+err.Error())
		}
		discussion = append(discussion, entries...)
	}
	sort.SliceStable(discussion, func(first, second int) bool {
		return discussion[first].time().Before(discussion[second].time())
	})
	for _, entry := range discussion {
		if entry.State != "PENDING" {
			messages = append(messages, entry.text())
		}
	}
	if len(messages) == 0 {
		messages = append(messages, "No discussion yet.")
	}
	return append(sections, links.Section{Title: "Discussion", Text: strings.Join(messages, "\n\n")}), nil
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
	err := readJSON(ctx, &pages, "api", "--hostname", "github.com", "--method", "GET", "--paginate", "--slurp", endpoint, "-f", "per_page=100")
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, page := range pages {
		items = append(items, page...)
	}
	return items, nil
}

func readJSON(ctx context.Context, destination any, arguments ...string) error {
	output, err := github(ctx, arguments...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(output, destination); err != nil {
		return fmt.Errorf("decode GitHub response: %w", err)
	}
	return nil
}

func github(ctx context.Context, arguments ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "gh", arguments...)
	command.Env = append(os.Environ(), "GH_HOST=github.com", "GH_PROMPT_DISABLED=1")
	output, err := command.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		if message := strings.TrimSpace(string(failed.Stderr)); message != "" {
			return output, errors.New(message)
		}
	}
	return output, err
}
