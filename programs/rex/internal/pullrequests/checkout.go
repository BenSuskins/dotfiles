package pullrequests

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Checkout puts the reviewed commit in a clone of its own, so an editor has the
// whole repository to work with and the user's checkouts stay as they are.
func (GitHub) Checkout(ctx context.Context, rawURL, head string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	pull, _, err := endpoints(rawURL)
	if err != nil {
		return "", err
	}
	if !isCommit(head) {
		return "", errors.New("a checkout needs a commit")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	parts := strings.Split(pull, "/") // repos/OWNER/NAME/pulls/NUMBER
	owner, name, number := parts[1], parts[2], parts[4]
	directory := filepath.Join(cache, "rex-prs", owner, name+"-"+number)
	return directory, checkout(ctx, directory, "https://github.com/"+owner+"/"+name+".git", number, head)
}

func checkout(ctx context.Context, directory, remote, number, head string) error {
	git := func(arguments ...string) (string, error) {
		command := exec.CommandContext(ctx, "git", append([]string{"-C", directory}, arguments...)...)
		command.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		output, err := command.CombinedOutput()
		if err != nil {
			lines := strings.Split(strings.TrimSpace(string(output)), "\n")
			return "", fmt.Errorf("git %s: %s", arguments[0], lines[len(lines)-1])
		}
		return strings.TrimSpace(string(output)), nil
	}
	if _, err := os.Stat(filepath.Join(directory, ".git")); err != nil {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return err
		}
		for _, arguments := range [][]string{
			{"init", "--quiet"},
			{"config", "credential.https://github.com.helper", "!gh auth git-credential"},
		} {
			if _, err := git(arguments...); err != nil {
				return err
			}
		}
	}
	if current, err := git("rev-parse", "--verify", "--quiet", "HEAD"); err == nil && current == head {
		return nil
	}
	// The remote is set each time, so an interrupted first run repairs itself.
	if _, err := git("config", "remote.origin.url", remote); err != nil {
		return err
	}
	if _, err := git("fetch", "--quiet", "--filter=blob:none", "origin", "refs/pull/"+number+"/head"); err != nil {
		return err
	}
	// Without --force, git refuses to overwrite edits made in this checkout.
	_, err := git("checkout", "--quiet", "--detach", head)
	return err
}
