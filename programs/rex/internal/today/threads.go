package today

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

type thread struct {
	ID, Name, Kind, State, CWD, WaitingFor string
}

// waitingThreads returns the Claude Code background sessions that wait for the
// person.
func waitingThreads(ctx context.Context, claude string) ([]sdk.Item, error) {
	if claude == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, claude, "agents", "--json", "--all").Output()
	if err != nil {
		var failed *exec.ExitError
		if errors.As(err, &failed) {
			if line, _, _ := strings.Cut(strings.TrimSpace(string(failed.Stderr)), "\n"); line != "" {
				return nil, errors.New(line)
			}
		}
		return nil, err
	}
	return threadItems(output)
}

func threadItems(output []byte) ([]sdk.Item, error) {
	var threads []thread
	if err := json.Unmarshal(output, &threads); err != nil {
		return nil, fmt.Errorf("decode the list of Claude threads: %w", err)
	}
	var items []sdk.Item
	for _, thread := range threads {
		if thread.Kind != "background" || thread.ID == "" || thread.State != "blocked" {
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
	return items, nil
}
