package claude

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func git(ctx context.Context, folder string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"-C", folder}, arguments...)...)
	command.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	output, err := command.Output()
	return strings.TrimSpace(string(output)), err
}

// Changes counts the lines that the work in a worktree added and removed,
// committed or not. It compares with the default branch of the remote, or
// without one with the commit that the repository has checked out.
func Changes(ctx context.Context, repository, worktree string) (added, removed int, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	target, err := git(ctx, repository, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/HEAD")
	if err != nil {
		if target, err = git(ctx, repository, "rev-parse", "--verify", "HEAD"); err != nil {
			return 0, 0, err
		}
	}
	base, err := git(ctx, worktree, "merge-base", "HEAD", target)
	if err != nil {
		return 0, 0, err
	}
	output, err := git(ctx, worktree, "diff", "--numstat", base)
	if err != nil {
		return 0, 0, err
	}
	for line := range strings.Lines(output) {
		if fields := strings.Fields(line); len(fields) >= 3 { // Binary files have "-".
			more, _ := strconv.Atoi(fields[0])
			fewer, _ := strconv.Atoi(fields[1])
			added, removed = added+more, removed+fewer
		}
	}
	untracked, err := git(ctx, worktree, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return 0, 0, err
	}
	for name := range strings.SplitSeq(untracked, "\x00") {
		if name != "" {
			added += lines(filepath.Join(worktree, name))
		}
	}
	return added, removed, nil
}

// lines counts the lines of a text file. Large and binary files count as none.
func lines(path string) int {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return 0
	}
	contents, err := os.ReadFile(path)
	if err != nil || bytes.IndexByte(contents, 0) >= 0 {
		return 0
	}
	count := bytes.Count(contents, []byte("\n"))
	if len(contents) > 0 && contents[len(contents)-1] != '\n' {
		count++
	}
	return count
}
