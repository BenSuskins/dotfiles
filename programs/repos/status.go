package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// showStatus says what each checkout has to commit, push or pull. It fetches
// the branch first, and never changes local branches or files.
func showStatus(ctx context.Context, repo repository) result {
	path := repo.path
	branch, err := currentBranch(ctx, path)
	if err != nil {
		return failure("", err)
	}
	changes, err := git(ctx, path, "status", "--porcelain=v1", "--untracked-files=normal", "--ignore-submodules=none")
	if err != nil {
		return failure(branch, err)
	}
	uncommitted := ""
	if changes != "" {
		uncommitted = plural(strings.Count(changes, "\n")+1, "uncommitted file")
	}
	// The first part is the reason, in the color of the tone.
	report := func(tone tone, parts ...string) result {
		status := ok
		if tone == bad && parts[0] != "Diverged" {
			status = failed
		}
		var told []string
		for _, part := range parts {
			if part != "" {
				told = append(told, part)
			}
		}
		return result{branch: branch, status: status, tone: tone, detail: strings.Join(told, separator)}
	}
	// Uncommitted files come before everything except a problem.
	warn := func(reason string, rest ...string) result {
		if uncommitted != "" {
			reason, rest = uncommitted, append([]string{reason}, rest...)
		}
		return report(warning, append([]string{reason}, rest...)...)
	}

	if branch == "" {
		tip, err := git(ctx, path, "rev-parse", "--short", "HEAD")
		if err != nil {
			return failure("", err)
		}
		return warn("Not on a branch", tip)
	}
	remote, ref, err := branchUpstream(ctx, path, branch)
	if err != nil {
		return failure(branch, err)
	}
	if remote == "" || ref == "" {
		return warn(missingUpstream(ctx, path, branch), branch)
	}
	target, err := fetchBranch(ctx, path, remote, ref)
	if err != nil {
		if ctx.Err() != nil {
			return failure(branch, err)
		}
		if goneRef.MatchString(err.Error()) {
			return warn("Deleted on the remote", branch)
		}
		return report(bad, "Not checked", plainReason(err.Error()), uncommitted)
	}
	ahead, behind, err := divergence(ctx, path, "HEAD", target)
	if err != nil {
		return failure(branch, err)
	}
	shown := branch
	if branch == "main" || branch == "master" {
		shown = ""
	}
	push, fetch := count(ahead, "to push"), count(behind, "to pull")
	switch {
	case ahead > 0 && behind > 0:
		return report(bad, "Diverged", push+", "+fetch, uncommitted, shown)
	case uncommitted != "":
		return report(warning, uncommitted, push, fetch, shown)
	case ahead > 0:
		return report(warning, push, shown)
	case behind > 0:
		return report(info, fetch, shown)
	}
	return result{branch: branch, status: ok, quiet: true, detail: "Up to date"}
}

// missingUpstream tells an unpushed branch from one that only lacks tracking.
func missingUpstream(ctx context.Context, path, branch string) string {
	remote, err := defaultRemote(ctx, path)
	if err == nil && remote == "" {
		return "No remote"
	}
	if err == nil {
		if _, err := git(ctx, path, "show-ref", "--verify", "--quiet", "refs/remotes/"+remote+"/"+branch); err == nil {
			return "No upstream set"
		}
	}
	return "Not pushed yet"
}

// divergence counts the commits that only local has, and only upstream has.
func divergence(ctx context.Context, path, local, upstream string) (int, int, error) {
	output, err := git(ctx, path, "rev-list", "--left-right", "--count", local+"..."+upstream)
	if err != nil {
		return 0, 0, err
	}
	left, right, _ := strings.Cut(output, "\t")
	ahead, err := strconv.Atoi(left)
	if err != nil {
		return 0, 0, err
	}
	behind, err := strconv.Atoi(right)
	return ahead, behind, err
}

// count is empty for zero, so that it can be left out.
func count(number int, label string) string {
	if number == 0 {
		return ""
	}
	return fmt.Sprintf("%d %s", number, label)
}

func plural(number int, noun string) string {
	if number != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", number, noun)
}
