package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

type openPullRequest struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Author struct {
		Login string `json:"login"`
	} `json:"author"`
	IsDraft           bool                   `json:"isDraft"`
	Mergeable         string                 `json:"mergeable"`
	ReviewDecision    string                 `json:"reviewDecision"`
	StatusCheckRollup *pullRequestCheckState `json:"statusCheckRollup"`
}

type pullRequestCheckState struct {
	State string `json:"state"`
}

type pullRequestPage struct {
	Data struct {
		Viewer struct {
			Login string `json:"login"`
		} `json:"viewer"`
		Repository *struct {
			PullRequests struct {
				Nodes    []openPullRequest `json:"nodes"`
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
			} `json:"pullRequests"`
		} `json:"repository"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

const pullRequestQuery = `query($owner:String!, $name:String!, $cursor:String) {
	viewer { login }
	repository(owner:$owner, name:$name) {
		pullRequests(first:100, after:$cursor, states:OPEN, orderBy:{field:UPDATED_AT, direction:DESC}) {
			nodes {
				number
				title
				url
				author { login }
				isDraft
				mergeable
				reviewDecision
				statusCheckRollup { state }
			}
			pageInfo { hasNextPage endCursor }
		}
	}
}`

func showPullRequests(ctx context.Context, checkout repository) result {
	remote, err := defaultRemote(ctx, checkout.path)
	if err != nil {
		return failure("", err)
	}
	if remote == "" {
		return result{status: skipped, detail: "no remote"}
	}
	address, err := git(ctx, checkout.path, "remote", "get-url", "--", remote)
	if err != nil {
		return failure("", err)
	}
	repository := githubRepository(address)
	if repository == "" {
		return result{status: skipped, detail: remote + " is not a GitHub repository"}
	}
	pulls, err := listOpenPullRequests(ctx, checkout.path, repository)
	if err != nil {
		return failure("", err)
	}
	if len(pulls) == 0 {
		return result{status: ok, quiet: true, detail: "No open pull requests"}
	}
	return result{status: ok, detail: plural(len(pulls), "open pull request"), pullRequests: pulls}
}

func listOpenPullRequests(ctx context.Context, path, repository string) ([]openPullRequest, error) {
	owner, name, found := strings.Cut(repository, "/")
	if !found || owner == "" || name == "" {
		return nil, fmt.Errorf("invalid GitHub repository %q", repository)
	}
	var pulls []openPullRequest
	cursor := ""
	for {
		arguments := []string{"api", "graphql", "--hostname", "github.com", "-f", "query=" + pullRequestQuery,
			"-F", "owner=" + owner, "-F", "name=" + name}
		if cursor != "" {
			arguments = append(arguments, "-F", "cursor="+cursor)
		}
		command := exec.CommandContext(ctx, "gh", arguments...)
		command.Dir = path
		command.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1")
		command.WaitDelay = 2 * time.Second
		var stderr bytes.Buffer
		command.Stderr = &stderr
		output, err := command.Output()
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if detail := strings.Join(strings.Fields(stderr.String()), " "); detail != "" {
				return nil, fmt.Errorf("list open pull requests for %s: %w: %s", repository, err, detail)
			}
			return nil, fmt.Errorf("list open pull requests for %s: %w", repository, err)
		}

		var page pullRequestPage
		if err := json.Unmarshal(output, &page); err != nil {
			return nil, fmt.Errorf("read pull requests for %s: %w", repository, err)
		}
		if len(page.Errors) > 0 {
			return nil, fmt.Errorf("read pull requests for %s: %s", repository, page.Errors[0].Message)
		}
		if page.Data.Repository == nil {
			return nil, fmt.Errorf("read pull requests for %s: repository was not returned", repository)
		}
		for _, pull := range page.Data.Repository.PullRequests.Nodes {
			if strings.EqualFold(pull.Author.Login, page.Data.Viewer.Login) {
				pulls = append(pulls, pull)
			}
		}
		pageInfo := page.Data.Repository.PullRequests.PageInfo
		if !pageInfo.HasNextPage {
			return pulls, nil
		}
		if pageInfo.EndCursor == "" || pageInfo.EndCursor == cursor {
			return nil, fmt.Errorf("read pull requests for %s: pagination cursor did not advance", repository)
		}
		cursor = pageInfo.EndCursor
	}
}

// pullState is a group of "My open pull requests" in
// programs/rex/blocks/pull_requests.lua. Keep the rules, labels and order the same.
type pullState int

const (
	needsWork pullState = iota
	readyToMerge
	waitingForCI
	waitingForReview
	statusUnknown
	draft
)

var pullStates = [...]struct {
	label string
	tone  tone
	icon  string
}{
	needsWork:        {"Needs work", bad, "×"},
	readyToMerge:     {"Ready to merge", good, "✓"},
	waitingForCI:     {"Waiting for CI", info, "◷"},
	waitingForReview: {"Waiting for review", neutral, "◌"},
	statusUnknown:    {"Status unknown", neutral, "·"},
	draft:            {"Draft", neutral, "○"},
}

// state returns the group, and why the pull request is in it.
func (pull openPullRequest) state() (pullState, string) {
	checks := "SUCCESS" // A pull request without checks does not wait for any.
	if pull.StatusCheckRollup != nil {
		checks = pull.StatusCheckRollup.State
	}
	var problems []string
	if checks == "FAILURE" || checks == "ERROR" {
		problems = append(problems, "CI failed")
	}
	if pull.Mergeable == "CONFLICTING" {
		problems = append(problems, "conflicts")
	}
	if pull.ReviewDecision == "CHANGES_REQUESTED" {
		problems = append(problems, "changes requested")
	}
	group := waitingForReview
	switch {
	case pull.IsDraft:
		group = draft
	case len(problems) > 0:
		reason := strings.Join(problems, separator)
		return needsWork, strings.ToUpper(reason[:1]) + reason[1:]
	case checks == "PENDING" || checks == "EXPECTED":
		group = waitingForCI
	case checks != "SUCCESS":
		group = statusUnknown
	case pull.ReviewDecision == "APPROVED" || pull.ReviewDecision == "":
		// Without a required review, GitHub reports no decision.
		group = readyToMerge
	}
	return group, pullStates[group].label
}

func terminalLink(text, address string) string {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() != "github.com" || parsed.User != nil {
		return text
	}
	return "\x1b]8;;" + parsed.String() + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}
