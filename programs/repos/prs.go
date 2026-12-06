package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

type openPullRequest struct {
	Number int
	Title  string
	Draft  bool
	URL    string `json:"html_url"`
	User   struct {
		Login string
	}
}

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

	notes := make([]string, 0, len(pulls))
	for _, pull := range pulls {
		author := "Unknown author"
		if pull.User.Login != "" {
			author = "@" + pull.User.Login
		}
		state := "Open"
		if pull.Draft {
			state = "Draft"
		}
		notes = append(notes, fmt.Sprintf("#%d %s · %s · %s · %s", pull.Number, pull.Title, author, state, pull.URL))
	}
	detail := fmt.Sprintf("%d open pull requests", len(pulls))
	if len(pulls) == 1 {
		detail = "1 open pull request"
	}
	return result{status: ok, detail: detail, notes: notes}
}

func listOpenPullRequests(ctx context.Context, path, repository string) ([]openPullRequest, error) {
	command := exec.CommandContext(ctx, "gh", "api", "--hostname", "github.com", "--paginate", "--slurp",
		"repos/"+repository+"/pulls?state=open&per_page=100")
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

	var pages [][]openPullRequest
	if err := json.Unmarshal(output, &pages); err != nil {
		return nil, fmt.Errorf("read open pull requests for %s: %w", repository, err)
	}
	var pulls []openPullRequest
	for _, page := range pages {
		pulls = append(pulls, page...)
	}
	return pulls, nil
}
