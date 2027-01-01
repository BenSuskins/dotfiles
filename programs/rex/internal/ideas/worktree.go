package ideas

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func git(ctx context.Context, folder string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"-C", folder}, arguments...)...)
	command.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	output, err := command.Output()
	if err != nil {
		var failure *exec.ExitError
		if errors.As(err, &failure) && len(failure.Stderr) > 0 {
			lines := strings.Split(strings.TrimSpace(string(failure.Stderr)), "\n")
			return "", fmt.Errorf("git %s: %s", arguments[0], lines[len(lines)-1])
		}
		return "", fmt.Errorf("git %s: %w", arguments[0], err)
	}
	return strings.TrimSpace(string(output)), nil
}

// The default branch of the remote, as far as this clone knows it.
const remoteHead = "refs/remotes/origin/HEAD"

// startingPoint is the newest commit of the remote's default branch. Without a
// remote it is the current commit. Offline, it is the last one fetched.
func startingPoint(ctx context.Context, folder string) (string, error) {
	if _, err := git(ctx, folder, "rev-parse", "--verify", "--quiet", remoteHead); err == nil {
		fetching, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		_, _ = git(fetching, folder, "fetch", "--quiet", "origin")
		return git(ctx, folder, "rev-parse", "--verify", remoteHead)
	}
	return git(ctx, folder, "rev-parse", "--verify", "HEAD")
}

// slug is the start of the text, for the name of a branch.
func slug(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(character rune) bool {
		return (character < 'a' || character > 'z') && (character < '0' || character > '9')
	})
	name := ""
	for _, word := range words {
		if len(name)+len(word) > 32 {
			break
		}
		name += word + "-"
	}
	return name
}

// addWorktree gives the idea its own copy of the repository, in the folder that
// Claude Code uses for its worktrees. An earlier worktree of the idea is used
// again, so that no work gets lost.
func addWorktree(ctx context.Context, repository, base string, idea Idea) (folder, from string, err error) {
	if idea.Folder != "" {
		if _, err := os.Stat(filepath.Join(idea.Folder, ".git")); err == nil {
			return idea.Folder, idea.Base, nil
		}
	}
	name := "idea-" + slug(idea.Text) + idea.ID
	folder = filepath.Join(repository, ".claude", "worktrees", name)
	if _, err := git(ctx, repository, "check-ignore", "--quiet", folder); err != nil {
		if err := exclude(ctx, repository); err != nil {
			return "", "", err
		}
	}
	// The branch outlives a worktree that was removed.
	if _, err := git(ctx, repository, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err == nil {
		if _, err := git(ctx, repository, "worktree", "add", "--quiet", "--force", folder, name); err != nil {
			return idea.Folder, idea.Base, err
		}
		return folder, cmp.Or(idea.Base, base), nil
	}
	if _, err := git(ctx, repository, "worktree", "add", "--quiet", "--no-track", "-b", name, folder, base); err != nil {
		return "", "", err
	}
	return folder, base, nil
}

// exclude hides the worktrees from git status in this clone only.
func exclude(ctx context.Context, repository string) error {
	path, err := git(ctx, repository, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = file.WriteString("\n/.claude/worktrees/\n")
	return errors.Join(err, file.Close())
}

// changes counts the lines that the idea added and removed, committed or not.
func changes(ctx context.Context, idea Idea) (added, removed int, err error) {
	if idea.Folder == "" || idea.Base == "" {
		return 0, 0, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	base := idea.Base
	// If the agent brought in newer commits of the default branch, those are not
	// its own work.
	if newer, err := git(ctx, idea.Folder, "merge-base", "HEAD", remoteHead); err == nil {
		if _, err := git(ctx, idea.Folder, "merge-base", "--is-ancestor", base, newer); err == nil {
			base = newer
		}
	}
	output, err := git(ctx, idea.Folder, "diff", "--numstat", base)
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
	untracked, err := git(ctx, idea.Folder, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return 0, 0, err
	}
	for name := range strings.SplitSeq(untracked, "\x00") {
		if name != "" {
			added += lines(filepath.Join(idea.Folder, name))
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
	file, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer file.Close()
	contents, err := io.ReadAll(file)
	if err != nil || bytes.IndexByte(contents, 0) >= 0 {
		return 0
	}
	count := bytes.Count(contents, []byte("\n"))
	if len(contents) > 0 && contents[len(contents)-1] != '\n' {
		count++
	}
	return count
}
