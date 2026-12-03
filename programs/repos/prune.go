package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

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
		return result{status: skipped, detail: "No remote configured"}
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
	var candidates int
	for remote := range strings.SplitSeq(remotes, "\n") {
		count, notes, err := pruneRefs(ctx, repo.path, remote, options.deleteItems, proof)
		candidates += count
		report.notes = append(report.notes, notes...)
		if err != nil {
			report.status = failed
			report.notes = append(report.notes, fmt.Sprintf("%s: %v", remote, err))
		}
	}
	if len(trees) > 1 {
		count, notes, err := pruneLinked(ctx, repo.path, trees[1:], options, verified, proof)
		candidates += count
		report.notes = append(report.notes, notes...)
		if err != nil {
			report.status = failed
			report.notes = append(report.notes, err.Error())
		}
	}

	switch {
	case report.status == failed:
		report.detail = "Cleanup incomplete · see details above"
	case candidates == 0:
		report.detail = "No eligible cleanup"
	case options.deleteItems:
		report.detail = fmt.Sprintf("Cleaned %d targets", candidates)
	default:
		report.detail = fmt.Sprintf("Preview · %d targets", candidates)
	}
	return report
}

func pruneLinked(ctx context.Context, path string, trees []worktree, options pruneOptions, verified mergeVerifier, proof evidence) (int, []string, error) {
	remote, err := defaultRemote(ctx, path)
	if err != nil {
		return 0, nil, err
	}
	head, err := defaultHead(ctx, path, remote)
	if err != nil {
		return 0, nil, err
	}
	if err := proof.fetchDefault(ctx, remote, head); err != nil {
		return 0, nil, fmt.Errorf("verify current default branch: %w", err)
	}
	var count int
	var notes []string
	var incomplete bool
	for _, tree := range trees {
		if ctx.Err() != nil {
			return count, notes, ctx.Err()
		}
		if samePath(path, tree.path) {
			notes = append(notes, "Keep "+tree.path+" · current checkout")
			continue
		}
		eligible, note, err := pruneTree(ctx, path, remote, head, tree, options, verified, proof)
		if eligible {
			count++
		}
		if note != "" {
			notes = append(notes, note)
		}
		if err != nil {
			incomplete = true
			notes = append(notes, fmt.Sprintf("%s: %v", tree.path, err))
		}
	}
	if incomplete {
		return count, notes, fmt.Errorf("One or more worktrees could not be processed")
	}
	return count, notes, nil
}

func samePath(first, second string) bool {
	if filepath.Clean(first) == filepath.Clean(second) {
		return true
	}
	resolvedFirst, firstErr := filepath.EvalSymlinks(first)
	resolvedSecond, secondErr := filepath.EvalSymlinks(second)
	return firstErr == nil && secondErr == nil && resolvedFirst == resolvedSecond
}

func pruneTree(ctx context.Context, path, remote string, head remoteHead, tree worktree, options pruneOptions, verified mergeVerifier, proof evidence) (bool, string, error) {
	label := tree.path
	if tree.branch != "" {
		label += " [" + tree.branch + "]"
	}
	keep := func(reason string) (bool, string, error) {
		return false, "Keep " + label + " · " + reason, nil
	}
	switch {
	case tree.locked:
		return keep("locked or unavailable")
	case tree.branch == "" || tree.branch == head.branch:
		return keep("detached HEAD or default branch")
	}
	changed, err := pruneDirty(ctx, tree.path)
	if err != nil {
		return false, "", err
	}
	if changed && !options.force {
		return keep("uncommitted changes")
	}
	if !proof.includes(ctx, tree.tip, head.tip) && !verified(ctx, path, remote, head, tree, proof) {
		return keep("merge could not be verified")
	}
	if !options.deleteItems {
		return true, "Would remove " + label + " and its local branch", nil
	}

	latest, err := listWorktrees(ctx, path)
	if err != nil {
		return false, "", err
	}
	position := slices.IndexFunc(latest, func(candidate worktree) bool { return candidate.path == tree.path })
	if position <= 0 || latest[position] != tree || samePath(path, tree.path) {
		return keep("checkout changed during cleanup")
	}
	arguments := []string{"worktree", "remove"}
	if options.force {
		// Recheck dirtiness before granting Git permission to discard local files.
		changed, err = pruneDirty(ctx, tree.path)
		if err != nil {
			return false, "", err
		}
		if changed {
			arguments = append(arguments, "--force")
		}
	}
	if _, err := git(ctx, path, append(arguments, "--", tree.path)...); err != nil {
		return false, "", err
	}
	branchRef := "refs/heads/" + tree.branch
	tip, err := git(ctx, path, "show-ref", "--verify", "--hash", branchRef)
	if err != nil || tip != tree.tip {
		return true, "Removed " + label + " · local branch changed and was retained", nil
	}
	// Git refuses to delete a branch that another worktree has checked out.
	if _, err := git(ctx, path, "branch", "-D", "--", tree.branch); err != nil {
		return true, "Removed " + label + " · local branch retained", err
	}
	return true, "Removed " + label + " and its local branch", nil
}

func pruneDirty(ctx context.Context, path string) (bool, error) {
	status, err := git(ctx, path, "status", "--porcelain=v1", "-z", "--untracked-files=normal",
		"--ignored=matching", "--ignore-submodules=none")
	return status != "", err
}

func pruneRefs(ctx context.Context, path, remote string, apply bool, proof evidence) (int, []string, error) {
	// Ask Git to interpret configured refspecs; only apply deletions inside refs/remotes.
	output, err := proof.git(ctx, "fetch", "--dry-run", "--porcelain", "--prune", "--no-prune-tags",
		"--no-tags", "--no-write-fetch-head", "--no-auto-maintenance", "--no-write-commit-graph",
		"--no-update-shallow", "--no-recurse-submodules", "--", remote)
	if err != nil {
		return 0, nil, err
	}
	var notes []string
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 4 || fields[0] != "-" || !strings.HasPrefix(fields[3], "refs/remotes/") {
			continue
		}
		ref := fields[3]
		verb := "Would prune "
		if apply {
			if _, err := git(ctx, path, "update-ref", "--no-deref", "-d", ref, fields[1]); err != nil {
				return len(notes), notes, err
			}
			verb = "Pruned "
		}
		notes = append(notes, verb+strings.TrimPrefix(ref, "refs/remotes/"))
	}
	return len(notes), notes, nil
}
