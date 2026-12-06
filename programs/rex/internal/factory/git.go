package factory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
)

func commandOutput(ctx context.Context, directory, executable string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, executable, arguments...)
	command.Dir = directory
	var standardError bytes.Buffer
	command.Stderr = &standardError
	output, err := command.Output()
	result := strings.TrimSpace(string(output))
	if err != nil {
		diagnostics := strings.TrimSpace(result + "\n" + standardError.String())
		return diagnostics, fmt.Errorf("%s: %w\n%s", executable, err, diagnostics)
	}
	return result, nil
}

func git(ctx context.Context, directory string, arguments ...string) (string, error) {
	return commandOutput(ctx, directory, "git", arguments...)
}

func githubRepository(ctx context.Context, directory string) (string, error) {
	remote, err := git(ctx, directory, "config", "--get", "remote.origin.url")
	if err != nil {
		return "", err
	}
	if path, found := strings.CutPrefix(remote, "git@github.com:"); found {
		remote = "ssh://git@github.com/" + path
	}
	address, err := url.Parse(remote)
	if err != nil || address.Hostname() != "github.com" {
		return "", errors.New("the selected repository needs a GitHub origin")
	}
	repository := strings.TrimSuffix(strings.TrimPrefix(address.Path, "/"), ".git")
	parts := strings.Split(repository, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", errors.New("the GitHub origin needs an owner and repository")
	}
	return repository, nil
}

func prepareWorktree(ctx context.Context, run Run) error {
	if root, err := git(ctx, run.Worktree, "rev-parse", "--show-toplevel"); err == nil {
		if root != run.Worktree {
			return errors.New("the Factory worktree path belongs to a different repository")
		}
		branch, err := git(ctx, run.Worktree, "branch", "--show-current")
		if err != nil {
			return err
		}
		if branch != run.Branch {
			return errors.New("the Factory worktree is on a different branch")
		}
		return nil
	}
	if _, err := git(ctx, run.Repository, "fetch", "origin"); err != nil {
		return err
	}
	base, err := git(ctx, run.Repository, "symbolic-ref", "refs/remotes/origin/HEAD")
	if err != nil {
		return fmt.Errorf("resolve the origin default branch: %w", err)
	}
	_, err = git(ctx, run.Repository, "worktree", "add", "-b", run.Branch, run.Worktree, base)
	return err
}

func candidateCommit(ctx context.Context, run Run) (string, error) {
	status, err := git(ctx, run.Worktree, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if status != "" {
		if _, err := git(ctx, run.Worktree, "add", "-A"); err != nil {
			return "", err
		}
		if _, err := git(ctx, run.Worktree, "commit", "-m", run.Title); err != nil {
			return "", err
		}
	}
	head, err := git(ctx, run.Worktree, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	base, err := git(ctx, run.Worktree, "merge-base", "HEAD", "refs/remotes/origin/HEAD")
	if err != nil {
		return "", err
	}
	if head == base {
		return "", errors.New("implementation produced no changes")
	}
	return head, nil
}

func requireCandidate(ctx context.Context, run Run) error {
	head, err := git(ctx, run.Worktree, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	status, err := git(ctx, run.Worktree, "status", "--porcelain")
	if err != nil {
		return err
	}
	if head != run.Candidate || status != "" {
		return errors.New("the worktree no longer matches the reviewed candidate")
	}
	return nil
}

func verifyCandidate(ctx context.Context, run Run) (string, bool) {
	var evidence strings.Builder
	passed := true
	plan := run.Current(Plan)
	for _, check := range plan.Checks {
		output, err := commandOutput(ctx, run.Worktree, check[0], check[1:]...)
		message := "Pass"
		if err != nil {
			message = "Fail"
			passed = false
			if output == "" {
				output = err.Error()
			}
		}
		fmt.Fprintf(&evidence, "%s  %s\n", message, strings.Join(check, " "))
		if output != "" {
			const limit = 3000
			if len(output) > limit {
				output = "[end of output]\n" + output[len(output)-limit:]
			}
			fmt.Fprintf(&evidence, "%s\n", output)
		}
	}
	if err := requireCandidate(ctx, run); err != nil {
		fmt.Fprintln(&evidence, err)
		passed = false
	}
	return evidence.String(), passed
}

func existingDraft(ctx context.Context, run Run, repository string) (string, error) {
	output, err := commandOutput(ctx, run.Worktree, "gh", "pr", "list", "--repo", repository,
		"--head", run.Branch, "--state", "all", "--json", "url,headRefOid,isDraft,state")
	if err != nil {
		return "", err
	}
	var requests []struct {
		URL        string
		HeadRefOID string
		IsDraft    bool
		State      string
	}
	if err := json.Unmarshal([]byte(output), &requests); err != nil {
		return "", err
	}
	for _, request := range requests {
		if request.State == "OPEN" && request.IsDraft && request.HeadRefOID == run.Candidate {
			return request.URL, nil
		}
	}
	if len(requests) != 0 {
		return "", errors.New("the Factory branch already has a pull request with different state or code")
	}
	return "", nil
}

func publishDraft(ctx context.Context, run Run) (string, error) {
	if err := requireCandidate(ctx, run); err != nil {
		return "", err
	}
	repository, err := githubRepository(ctx, run.Worktree)
	if err != nil {
		return "", err
	}
	if link, err := existingDraft(ctx, run, repository); link != "" || err != nil {
		return link, err
	}
	if _, err := git(ctx, run.Worktree, "push", "--set-upstream", "origin", run.Candidate+":refs/heads/"+run.Branch); err != nil {
		return "", err
	}
	body := fmt.Sprintf("## Summary\n\n%s\n\n## Review\n\n%s\n\n## Verification\n\n%s",
		run.Title, run.Review.Details, run.Verification.Details)
	output, err := commandOutput(ctx, run.Worktree, "gh", "pr", "create", "--draft", "--repo", repository,
		"--head", run.Branch, "--title", run.Title, "--body", body)
	if err != nil {
		if link, lookupErr := existingDraft(ctx, run, repository); lookupErr == nil && link != "" {
			return link, nil
		}
		return "", err
	}
	lines := strings.Fields(output)
	for _, line := range lines {
		if strings.HasPrefix(line, "https://github.com/"+repository+"/pull/") {
			return line, nil
		}
	}
	return existingDraft(ctx, run, repository)
}
