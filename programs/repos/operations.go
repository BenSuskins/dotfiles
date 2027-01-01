package main

import (
	"context"
	"fmt"
	"strings"
)

type outcome string

const (
	ok       outcome = "OK"
	skipped  outcome = "SKIP"
	failed   outcome = "FAIL"
	canceled outcome = "CANCEL"
)

type result struct {
	branch       string
	status       outcome
	detail       string // A reason, and more after a separator.
	quiet        bool   // Nothing happened and nothing waits.
	tone         tone   // Only for the status command.
	pullRequests []openPullRequest
	cleanups     []cleanup
}

type operation func(context.Context, repository) result

func failure(branch string, err error) result {
	return result{branch: branch, status: failed, detail: plainReason(err.Error())}
}

func showBranch(ctx context.Context, repo repository) result {
	branch, err := currentBranch(ctx, repo.path)
	if err != nil {
		return failure("", err)
	}
	if branch != "" {
		return result{branch: branch, status: ok}
	}
	tip, err := git(ctx, repo.path, "rev-parse", "--short", "HEAD")
	if err != nil {
		return failure("", err)
	}
	return result{branch: "detached at " + tip, status: ok}
}

func pull(ctx context.Context, repo repository, discard bool) result {
	path := repo.path
	branch, err := currentBranch(ctx, path)
	if err != nil {
		return failure("", err)
	}
	if branch == "" {
		return result{status: skipped, detail: "not on a branch"}
	}
	remote, ref, err := branchUpstream(ctx, path, branch)
	if err != nil {
		return failure(branch, err)
	}
	if remote == "" || ref == "" {
		return result{branch: branch, status: skipped, detail: missingReason(ctx, path, branch)}
	}
	previous, err := git(ctx, path, "rev-parse", "HEAD")
	if err != nil {
		return failure(branch, err)
	}
	target, err := fetchBranch(ctx, path, remote, ref)
	if err != nil {
		return failure(branch, err)
	}
	if err := checkDiverged(ctx, path, previous, target); err != nil {
		return failure(branch, err)
	}
	if discard {
		if err := discardChanges(ctx, path); err != nil {
			return failure(branch, err)
		}
	}
	if err := fastForward(ctx, path, target); err != nil {
		return failure(branch, err)
	}
	return updateResult(ctx, path, branch, previous, target, false)
}

func switchToDefault(ctx context.Context, repo repository, discard bool) result {
	path := repo.path
	branch, err := currentBranch(ctx, path)
	if err != nil {
		return failure("", err)
	}
	changed, err := dirty(ctx, path)
	if err != nil {
		return failure(branch, err)
	}
	if changed && !discard {
		return result{branch: branch, status: skipped, detail: "uncommitted changes"}
	}
	remote, err := defaultRemote(ctx, path)
	if err != nil {
		return failure(branch, err)
	}
	if remote == "" {
		return result{branch: branch, status: skipped, detail: "no remote"}
	}
	head, err := defaultHead(ctx, path, remote)
	if err != nil {
		return failure(branch, err)
	}
	localRef := "refs/heads/" + head.branch
	remoteRef := "refs/remotes/" + remote + "/" + head.branch
	target, err := fetchBranch(ctx, path, remote, localRef)
	if err != nil {
		return failure(branch, err)
	}
	previous, err := git(ctx, path, "show-ref", "--verify", "--hash", localRef)
	if err != nil {
		_, exists := git(ctx, path, "show-ref", "--exists", localRef)
		if !exitStatus(exists, 2) {
			return failure(branch, err)
		}
		trackingTip, err := git(ctx, path, "rev-parse", "--verify", remoteRef)
		if err != nil {
			return failure(branch, err)
		}
		if trackingTip != target {
			return failure(branch, fmt.Errorf("remote-tracking branch did not match the fetched default branch"))
		}
		if changed {
			if err := discardChanges(ctx, path); err != nil {
				return failure(branch, err)
			}
		}
		if _, err := git(ctx, path, "switch", "--no-overwrite-ignore", "--track", "-c", head.branch, remoteRef); err != nil {
			return failure(branch, err)
		}
		return result{branch: head.branch, status: ok, detail: "Created and switched to " + head.branch}
	}
	if err := checkDiverged(ctx, path, previous, target); err != nil {
		return failure(branch, fmt.Errorf("%s %w", head.branch, err))
	}
	if changed {
		if err := discardChanges(ctx, path); err != nil {
			return failure(branch, err)
		}
	}
	if branch != head.branch {
		if _, err := git(ctx, path, "switch", "--no-overwrite-ignore", "--", head.branch); err != nil {
			return failure(branch, err)
		}
	}
	if err := fastForward(ctx, path, target); err != nil {
		return failure(head.branch, err)
	}
	return updateResult(ctx, path, head.branch, previous, target, branch != head.branch)
}

func branchUpstream(ctx context.Context, path, branch string) (string, string, error) {
	output, err := git(ctx, path, "for-each-ref", "--format=%(upstream:remotename)%09%(upstream:remoteref)", "--", "refs/heads/"+branch)
	remote, ref, _ := strings.Cut(output, "\t")
	return remote, ref, err
}

func fetchBranch(ctx context.Context, path, remote, ref string) (string, error) {
	_, err := git(ctx, path, "fetch", "--no-prune", "--no-tags", "--no-recurse-submodules", "--", remote, ref)
	if err != nil {
		return "", err
	}
	return git(ctx, path, "rev-parse", "--verify", "FETCH_HEAD")
}

func fastForward(ctx context.Context, path, target string) error {
	_, err := git(ctx, path, "merge", "--ff-only", "--no-autostash", "--no-overwrite-ignore", target)
	return err
}

func updateResult(ctx context.Context, path, branch, previous, upstream string, switched bool) result {
	current, err := git(ctx, path, "rev-parse", "HEAD")
	if err != nil {
		return failure(branch, err)
	}
	updated, err := commitCount(ctx, path, previous, current)
	if err != nil {
		return failure(branch, err)
	}
	detail := "Up to date"
	if updated > 0 {
		detail = plural(updated, "new commit")
	} else if upstream != "" && isAncestor(ctx, path, upstream, current) {
		if ahead, err := commitCount(ctx, path, upstream, current); err == nil && ahead > 0 {
			detail += separator + count(ahead, "to push")
		}
	}
	if switched {
		detail = "Switched to " + branch + separator + detail
	}
	return result{branch: branch, status: ok, quiet: updated == 0 && !switched, detail: detail}
}

// checkDiverged fails if both sides have commits that the other one lacks.
func checkDiverged(ctx context.Context, path, local, upstream string) error {
	ahead, behind, err := divergence(ctx, path, local, upstream)
	if err == nil && ahead > 0 && behind > 0 {
		err = fmt.Errorf("diverged, %d to push and %d to pull", ahead, behind)
	}
	return err
}

func missingReason(ctx context.Context, path, branch string) string {
	switch missingUpstream(ctx, path, branch) {
	case "No remote":
		return "no remote"
	case "No upstream set":
		return branch + " has no upstream set"
	}
	return branch + " is not pushed yet"
}
