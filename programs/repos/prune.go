package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type cleanupAction string

const (
	keep      cleanupAction = "Keep"
	removable cleanupAction = "Would remove"
	removed   cleanupAction = "Removed"
	stuck     cleanupAction = "Could not remove"
)

// cleanup is one worktree with its branch, or one remote-tracking ref.
type cleanup struct {
	action cleanupAction
	name   string
	path   string // Empty for a ref.
	reason string
	edited bool // Kept because of local edits.
}

func (item cleanup) String() string {
	text := string(item.action) + " " + item.name + separator + item.reason
	if item.path != "" {
		text += separator + item.path
	}
	return text
}

type pruneOptions struct {
	deleteItems bool
	force       bool
}

type worktree struct {
	path   string
	tip    string
	branch string
	locked bool
}

func listWorktrees(ctx context.Context, path string) ([]worktree, error) {
	output, err := git(ctx, path, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var trees []worktree
	for item := range strings.SplitSeq(strings.TrimRight(output, "\x00"), "\x00\x00") {
		var tree worktree
		for field := range strings.SplitSeq(item, "\x00") {
			key, value, _ := strings.Cut(field, " ")
			switch key {
			case "worktree":
				tree.path = value
			case "HEAD":
				tree.tip = value
			case "branch":
				tree.branch, _ = strings.CutPrefix(value, "refs/heads/")
			case "locked", "prunable":
				tree.locked = true
			}
		}
		if tree.path != "" {
			trees = append(trees, tree)
		}
	}
	return trees, nil
}

type mergeVerifier func(context.Context, string, string, remoteHead, worktree, evidence) bool

func prune(ctx context.Context, repo repository, options pruneOptions, verified mergeVerifier) result {
	trees, err := listWorktrees(ctx, repo.path)
	if err != nil {
		return failure("", err)
	}
	remotes, err := git(ctx, repo.path, "remote")
	if err != nil {
		return failure("", err)
	}
	if remotes == "" {
		return result{status: skipped, detail: "no remote"}
	}
	scratch, err := os.MkdirTemp("", "repos-merge-proof-")
	if err != nil {
		return failure("", err)
	}
	defer os.RemoveAll(scratch)
	proof, err := newEvidence(ctx, repo.path, scratch)
	if err != nil {
		return failure("", err)
	}
	report := result{status: ok}
	var problems []string
	add := func(items []cleanup, err error) {
		report.cleanups = append(report.cleanups, items...)
		if err != nil {
			problems = append(problems, plainReason(err.Error()))
		}
	}
	for remote := range strings.SplitSeq(remotes, "\n") {
		add(pruneRefs(ctx, repo.path, remote, options.deleteItems, proof))
	}
	if len(trees) > 1 {
		add(pruneLinked(ctx, repo.path, trees[1:], options, verified, proof))
	}

	counts := map[cleanupAction]int{}
	for _, item := range report.cleanups {
		counts[item.action]++
	}
	switch {
	case len(problems) > 0:
		report.status, report.detail = failed, strings.Join(problems, "; ")
	case counts[removed] > 0:
		report.detail = count(counts[removed], "removed")
	case counts[removable] > 0:
		report.detail = count(counts[removable], "can go")
	default:
		report.quiet = len(report.cleanups) == 0
		report.detail = "Nothing to clean up"
	}
	return report
}

func pruneLinked(ctx context.Context, path string, trees []worktree, options pruneOptions, verified mergeVerifier, proof evidence) ([]cleanup, error) {
	remote, err := defaultRemote(ctx, path)
	if err != nil {
		return nil, err
	}
	head, err := defaultHead(ctx, path, remote)
	if err != nil {
		return nil, err
	}
	if err := proof.fetchDefault(ctx, remote, head); err != nil {
		return nil, fmt.Errorf("verify current default branch: %w", err)
	}
	var items []cleanup
	incomplete := 0
	for _, tree := range trees {
		if ctx.Err() != nil {
			return items, ctx.Err()
		}
		item := cleanup{name: tree.branch, path: tree.path}
		if item.name == "" {
			item.name = filepath.Base(tree.path)
		}
		if samePath(path, tree.path) {
			item.action, item.reason = keep, "Current checkout"
		} else if err := pruneTree(ctx, path, remote, head, tree, options, verified, proof, &item); err != nil {
			item.action, item.reason = stuck, plainReason(err.Error())
			incomplete++
		}
		items = append(items, item)
	}
	if incomplete > 0 {
		return items, fmt.Errorf("could not clean up %s", plural(incomplete, "worktree"))
	}
	return items, nil
}

func samePath(first, second string) bool {
	if filepath.Clean(first) == filepath.Clean(second) {
		return true
	}
	resolvedFirst, firstErr := filepath.EvalSymlinks(first)
	resolvedSecond, secondErr := filepath.EvalSymlinks(second)
	return firstErr == nil && secondErr == nil && resolvedFirst == resolvedSecond
}

// pruneTree removes the worktree if it is merged, and writes the outcome to item.
func pruneTree(ctx context.Context, path, remote string, head remoteHead, tree worktree, options pruneOptions, verified mergeVerifier, proof evidence, item *cleanup) error {
	outcome := func(action cleanupAction, reason string) error {
		item.action, item.reason = action, reason
		return nil
	}
	switch {
	case tree.locked:
		return outcome(keep, "Locked or unavailable")
	case tree.branch == "":
		return outcome(keep, "Not on a branch")
	case tree.branch == head.branch:
		return outcome(keep, "Default branch")
	}
	changed, err := pruneDirty(ctx, tree.path)
	if err != nil {
		return err
	}
	if changed && !options.force {
		item.edited = true
		return outcome(keep, "Uncommitted changes")
	}
	if !proof.includes(ctx, tree.tip, head.tip) && !verified(ctx, path, remote, head, tree, proof) {
		return outcome(keep, "Merge not confirmed")
	}
	if !options.deleteItems {
		return outcome(removable, "Merged")
	}

	latest, err := listWorktrees(ctx, path)
	if err != nil {
		return err
	}
	position := slices.IndexFunc(latest, func(candidate worktree) bool { return candidate.path == tree.path })
	if position <= 0 || latest[position] != tree || samePath(path, tree.path) {
		return outcome(keep, "Changed during cleanup")
	}
	arguments := []string{"worktree", "remove"}
	if options.force {
		// Recheck dirtiness before granting Git permission to discard local files.
		changed, err = pruneDirty(ctx, tree.path)
		if err != nil {
			return err
		}
		if changed {
			arguments = append(arguments, "--force")
		}
	}
	if _, err := git(ctx, path, append(arguments, "--", tree.path)...); err != nil {
		return err
	}
	branchRef := "refs/heads/" + tree.branch
	tip, err := git(ctx, path, "show-ref", "--verify", "--hash", branchRef)
	if err != nil || tip != tree.tip {
		return outcome(removed, "Local branch changed, so it was kept")
	}
	// Git refuses to delete a branch that another worktree has checked out.
	if _, err := git(ctx, path, "branch", "-D", "--", tree.branch); err != nil {
		return fmt.Errorf("the worktree is gone, but not its branch: %w", err)
	}
	return outcome(removed, "Merged")
}

func pruneDirty(ctx context.Context, path string) (bool, error) {
	status, err := git(ctx, path, "status", "--porcelain=v1", "-z", "--untracked-files=normal",
		"--ignored=matching", "--ignore-submodules=none")
	return status != "", err
}

func pruneRefs(ctx context.Context, path, remote string, apply bool, proof evidence) ([]cleanup, error) {
	// Ask Git to interpret configured refspecs; only apply deletions inside refs/remotes.
	output, err := proof.git(ctx, "fetch", "--dry-run", "--porcelain", "--prune", "--no-prune-tags",
		"--no-tags", "--no-write-fetch-head", "--no-auto-maintenance", "--no-write-commit-graph",
		"--no-update-shallow", "--no-recurse-submodules", "--", remote)
	if err != nil {
		return nil, err
	}
	var items []cleanup
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 4 || fields[0] != "-" || !strings.HasPrefix(fields[3], "refs/remotes/") {
			continue
		}
		ref := fields[3]
		action := removable
		if apply {
			if _, err := git(ctx, path, "update-ref", "--no-deref", "-d", ref, fields[1]); err != nil {
				return items, err
			}
			action = removed
		}
		items = append(items, cleanup{action: action, name: strings.TrimPrefix(ref, "refs/remotes/"), reason: "Deleted on the remote"})
	}
	return items, nil
}
