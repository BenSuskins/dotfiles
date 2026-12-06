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
		return result{status: skipped, detail: "No remote configured"}
	}
	address, err := git(ctx, checkout.path, "remote", "get-url", "--", remote)
	if err != nil {
		return failure("", err)
	}
	repository := githubRepository(address)
	if repository == "" {
		return result{status: skipped, detail: fmt.Sprintf("Remote %s is not a supported GitHub repository", remote)}
	}
	pulls, err := listOpenPullRequests(ctx, checkout.path, repository)
	if err != nil {
		return failure("", err)
	}
	if len(pulls) == 0 {
		return result{status: ok, detail: "No open pull requests"}
	}
	detail := fmt.Sprintf("%d open pull requests", len(pulls))
	if len(pulls) == 1 {
		detail = "1 open pull request"
	}
	return result{status: ok, detail: detail, pullRequests: pulls}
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

func (pull openPullRequest) approvalState() (string, string) {
	switch pull.ReviewDecision {
	case "APPROVED":
		return "✓ Approved", "32"
	case "REVIEW_REQUIRED":
		return "! Waiting approval", "33"
	case "CHANGES_REQUESTED":
		return "× Changes requested", "31"
	case "":
		return "· No approval required", "90"
	default:
		return "· Approval unavailable", "90"
	}
}

func (pull openPullRequest) checkState() (string, string) {
	if pull.StatusCheckRollup == nil {
		return "· No CI checks", "90"
	}
	switch pull.StatusCheckRollup.State {
	case "SUCCESS":
		return "✓ CI passing", "32"
	case "FAILURE", "ERROR":
		return "× CI failing", "31"
	case "EXPECTED", "PENDING":
		return "◷ CI running", "33"
	default:
		return "· CI unavailable", "90"
	}
}

func terminalLink(text, address string) string {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() != "github.com" || parsed.User != nil {
		return text
	}
	return "\x1b]8;;" + parsed.String() + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}
