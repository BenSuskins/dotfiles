package today

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/linear"
	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

// thread is a Claude Code background session.
type thread struct {
	ID, Name, Kind, State, CWD, WaitingFor string
	StartedAt                              int64
}

// loadThreads returns the background sessions, newest first.
func loadThreads(ctx context.Context, claude string) ([]thread, error) {
	if claude == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, claude, "agents", "--json", "--all").Output()
	if err != nil {
		return nil, commandError(err)
	}
	return parseThreads(output)
}

// commandError returns the first line that a failed command printed.
func commandError(err error) error {
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		if line, _, _ := strings.Cut(strings.TrimSpace(string(failed.Stderr)), "\n"); line != "" {
			return errors.New(line)
		}
	}
	return err
}

func parseThreads(output []byte) ([]thread, error) {
	var threads []thread
	if err := json.Unmarshal(output, &threads); err != nil {
		return nil, fmt.Errorf("decode the list of Claude threads: %w", err)
	}
	threads = slices.DeleteFunc(threads, func(thread thread) bool {
		return thread.Kind != "background" || thread.ID == ""
	})
	slices.SortStableFunc(threads, func(a, b thread) int { return cmp.Compare(b.StartedAt, a.StartedAt) })
	return threads, nil
}

// threadItems lists the threads that wait for the person.
func threadItems(threads []thread) []sdk.Item {
	var items []sdk.Item
	for _, thread := range threads {
		if thread.State != "blocked" {
			continue
		}
		alert := "needs you"
		switch thread.WaitingFor {
		case "permission prompt", "sandbox request":
			alert = "approval"
		case "input needed":
			alert = "question"
		}
		subtitle := "Claude"
		// A thread works in a worktree of the project it belongs to.
		if folder, _, _ := strings.Cut(thread.CWD, "/.claude/worktrees/"); folder != "" {
			subtitle += " · " + filepath.Base(folder)
		}
		item := withData(sdk.Item{Title: cmp.Or(thread.Name, thread.ID), Subtitle: subtitle}, needsYou, "thread", alert, sdk.Warning)
		item.Data["thread"], item.Data["cwd"] = thread.ID, thread.CWD
		items = append(items, item)
	}
	return items
}

// threadOf finds the newest thread with the issue's identifier in its name,
// which Start puts there.
func threadOf(issue linear.Issue, threads []thread) *thread {
	mention := mentionOf(issue.Identifier)
	for index := range threads {
		if mention.MatchString(threads[index].Name) {
			return &threads[index]
		}
	}
	return nil
}

func (thread thread) live() bool { return thread.State == "working" || thread.State == "blocked" }

var agentStates = map[string]string{
	"working": "agent working",
	"blocked": "agent waiting",
	"done":    "agent done",
	"failed":  "agent failed",
}
