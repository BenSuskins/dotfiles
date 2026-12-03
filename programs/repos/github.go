package main

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var githubRepoPattern = regexp.MustCompile("^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$")

func githubRepository(remoteURL string) string {
	var repository string
	if path, found := strings.CutPrefix(remoteURL, "git@github.com:"); found {
		repository = path
	} else if address, err := url.Parse(remoteURL); err == nil && address.Hostname() == "github.com" {
		switch address.Scheme {
		case "https", "ssh", "git":
			repository = strings.TrimPrefix(address.Path, "/")
		}
	}
	repository = strings.TrimSuffix(repository, ".git")
	if !githubRepoPattern.MatchString(repository) {
		return ""
	}
	owner, name, _ := strings.Cut(repository, "/")
	if owner == "." || owner == ".." || name == "." || name == ".." {
		return ""
	}
	return repository
}

type pullRef struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Repo struct {
		FullName string `json:"full_name"`
	} `json:"repo"`
}

type pullRequest struct {
	MergedAt    *time.Time `json:"merged_at"`
	MergeCommit string     `json:"merge_commit_sha"`
	Head        pullRef    `json:"head"`
	Base        pullRef    `json:"base"`
}

func githubMerged(ctx context.Context, path, remote string, head remoteHead, tree worktree, proof evidence) bool {
	address, err := git(ctx, path, "remote", "get-url", "--", remote)
	if err != nil {
		return false
	}
	base := githubRepository(address)
	if base == "" {
		return false
	}
	sourceRemote, sourceRef, err := branchUpstream(ctx, path, tree.branch)
	sourceBranch, isBranch := strings.CutPrefix(sourceRef, "refs/heads/")
	if err != nil || !isBranch || sourceRemote == "" {
		return false
	}
	address, err = git(ctx, path, "remote", "get-url", "--", sourceRemote)
	if err != nil {
		return false
	}
	source := githubRepository(address)
	if source == "" {
		return false
	}

	command := exec.CommandContext(ctx, "gh", "api", "--hostname", "github.com", "--paginate", "--slurp",
		"repos/"+base+"/commits/"+tree.tip+"/pulls?per_page=100")
	command.Dir = path
	command.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1")
	command.WaitDelay = 2 * time.Second
	output, err := command.Output()
	if err != nil {
		return false
	}
	committedAt, err := proof.git(ctx, "show", "-s", "--format=%cI", tree.tip)
	commitTime, timeErr := time.Parse(time.RFC3339, committedAt)
	if err != nil || timeErr != nil {
		return false
	}
	var pages [][]pullRequest
	if json.Unmarshal(output, &pages) != nil {
		return false
	}
	for _, page := range pages {
		for _, pull := range page {
			if pull.MergedAt == nil || commitTime.After(*pull.MergedAt) || pull.Head.SHA != tree.tip || pull.Head.Ref != sourceBranch ||
				!strings.EqualFold(pull.Head.Repo.FullName, source) || pull.Base.Ref != head.branch ||
				!strings.EqualFold(pull.Base.Repo.FullName, base) || !commitID(pull.MergeCommit) {
				continue
			}
			if proof.includes(ctx, pull.MergeCommit, head.tip) && proof.squashMatches(ctx, tree.tip, pull.MergeCommit) {
				return true
			}
		}
	}
	return false
}

func commitID(value string) bool {
	return len(value) == 40 && strings.Trim(value, "0123456789abcdef") == ""
}

type evidence struct {
	path        string
	environment []string
}

func newEvidence(ctx context.Context, path, scratch string) (evidence, error) {
	objects, err := git(ctx, path, "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return evidence{}, err
	}
	// Keep fetched and synthetic tree objects outside the repository.
	if err := os.MkdirAll(filepath.Join(scratch, "info"), 0o700); err != nil {
		return evidence{}, err
	}
	if err := os.WriteFile(filepath.Join(scratch, "info", "alternates"), []byte(objects+"\n"), 0o600); err != nil {
		return evidence{}, err
	}
	return evidence{path: path, environment: []string{
		"GIT_OBJECT_DIRECTORY=" + scratch, "GIT_NO_REPLACE_OBJECTS=1", "GIT_GRAFT_FILE=" + os.DevNull,
	}}, nil
}

func (proof evidence) git(ctx context.Context, arguments ...string) (string, error) {
	return gitWithEnvironment(ctx, proof.path, proof.environment, arguments...)
}

func (proof evidence) includes(ctx context.Context, older, newer string) bool {
	_, err := proof.git(ctx, "merge-base", "--is-ancestor", older, newer)
	return err == nil
}

func (proof evidence) fetchDefault(ctx context.Context, remote string, head remoteHead) error {
	if _, err := proof.git(ctx, "cat-file", "-e", head.tip+"^{commit}"); err == nil {
		return nil
	}
	_, err := proof.git(ctx, "fetch", "--no-write-fetch-head", "--refmap=", "--no-tags", "--no-prune",
		"--no-auto-maintenance", "--no-write-commit-graph", "--no-update-shallow", "--no-recurse-submodules",
		"--", remote, "refs/heads/"+head.branch)
	if err != nil {
		return err
	}
	_, err = proof.git(ctx, "cat-file", "-e", head.tip+"^{commit}")
	return err
}

func (proof evidence) squashMatches(ctx context.Context, tip, merged string) bool {
	parents, err := proof.git(ctx, "rev-list", "--parents", "-n", "1", merged)
	fields := strings.Fields(parents)
	if err != nil || len(fields) != 2 {
		return false
	}
	expected, err := proof.git(ctx, "rev-parse", merged+"^{tree}")
	if err != nil {
		return false
	}
	actual, err := proof.git(ctx, "merge-tree", "--write-tree", "--no-messages", fields[1], tip)
	return err == nil && actual == expected
}
