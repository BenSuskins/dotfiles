package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type repository struct {
	path string
	name string
}

func git(ctx context.Context, path string, arguments ...string) (string, error) {
	return gitWithEnvironment(ctx, path, nil, arguments...)
}

func gitWithEnvironment(ctx context.Context, path string, environment []string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", arguments...)
	command.Dir = path
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !slices.Contains([]string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE",
			"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE",
			"GIT_PREFIX", "LC_ALL", "GIT_TERMINAL_PROMPT", "GIT_OPTIONAL_LOCKS"}, key) {
			command.Env = append(command.Env, entry)
		}
	}
	command.Env = append(command.Env, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	command.Env = append(command.Env, environment...)
	command.WaitDelay = 2 * time.Second
	var failure bytes.Buffer
	command.Stderr = &failure
	output, err := command.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		detail := strings.TrimSpace(failure.String())
		if detail == "" {
			return "", fmt.Errorf("git %s: %w", arguments[0], err)
		}
		return "", fmt.Errorf("git %s: %w: %s", arguments[0], err, detail)
	}
	return strings.TrimSuffix(string(output), "\n"), nil
}

func exitStatus(err error, status int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == status
}

func discover(ctx context.Context, directory string) ([]repository, error) {
	if path, err := git(ctx, directory, "rev-parse", "--show-toplevel"); err == nil {
		return []repository{{path: path, name: filepath.Base(path)}}, nil
	}
	children, err := os.ReadDir(directory)
	if err != nil {
		return nil, err
	}
	var repositories []repository
	for _, child := range children {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !child.IsDir() {
			continue
		}
		path := filepath.Join(directory, child.Name())
		if _, err := os.Lstat(filepath.Join(path, ".git")); err != nil {
			continue
		}
		directories, err := git(ctx, path, "rev-parse", "--absolute-git-dir", "--path-format=absolute", "--git-common-dir")
		gitDirectory, commonDirectory, found := strings.Cut(directories, "\n")
		if err == nil && found && filepath.Clean(gitDirectory) == filepath.Clean(commonDirectory) {
			repositories = append(repositories, repository{path: path, name: child.Name()})
		}
	}
	return repositories, ctx.Err()
}

func currentBranch(ctx context.Context, path string) (string, error) {
	branch, err := git(ctx, path, "symbolic-ref", "--quiet", "--short", "HEAD")
	if exitStatus(err, 1) {
		return "", nil
	}
	return branch, err
}

func dirty(ctx context.Context, path string) (bool, error) {
	status, err := git(ctx, path, "status", "--porcelain=v1", "-z", "--untracked-files=normal", "--ignore-submodules=none")
	return status != "", err
}

func discardChanges(ctx context.Context, path string) error {
	tracked, err := git(ctx, path, "status", "--porcelain=v1", "-z", "--untracked-files=no", "--ignore-submodules=dirty")
	if err != nil {
		return err
	}
	if tracked != "" {
		if _, err := git(ctx, path, "restore", "--source=HEAD", "--staged", "--worktree", "--no-recurse-submodules", "--", "."); err != nil {
			return err
		}
	}
	_, err = git(ctx, path, "clean", "-fd")
	return err
}

type remoteHead struct {
	branch string
	tip    string
}

func defaultHead(ctx context.Context, path, remote string) (remoteHead, error) {
	output, err := git(ctx, path, "ls-remote", "--symref", "--exit-code", "--", remote, "HEAD")
	if err != nil {
		return remoteHead{}, err
	}
	var head remoteHead
	for line := range strings.SplitSeq(output, "\n") {
		value, name, found := strings.Cut(line, "\t")
		if !found || name != "HEAD" {
			continue
		}
		if ref, isRef := strings.CutPrefix(value, "ref: refs/heads/"); isRef {
			head.branch = ref
		} else {
			head.tip = value
		}
	}
	if head.branch == "" || head.tip == "" {
		return remoteHead{}, fmt.Errorf("remote %s has no default branch", remote)
	}
	return head, nil
}

func defaultRemote(ctx context.Context, path string) (string, error) {
	output, err := git(ctx, path, "remote")
	if err != nil || output == "" {
		return "", err
	}
	remotes := strings.Split(output, "\n")
	if slices.Contains(remotes, "origin") {
		return "origin", nil
	}
	if len(remotes) == 1 {
		return remotes[0], nil
	}
	return "", fmt.Errorf("several remotes are configured and none is named origin")
}

func isAncestor(ctx context.Context, path, older, newer string) bool {
	_, err := git(ctx, path, "merge-base", "--is-ancestor", older, newer)
	return err == nil
}

func commitCount(ctx context.Context, path, previous, current string) (int, error) {
	count, err := git(ctx, path, "rev-list", "--count", previous+".."+current)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(count)
}
