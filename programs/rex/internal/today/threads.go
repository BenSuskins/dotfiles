package today

import (
	"cmp"
	"path/filepath"
	"strings"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/claude"
	"github.com/BenSuskins/dotfiles/programs/rex/internal/linear"
	"github.com/BenSuskins/dotfiles/programs/rex/sdk"
)

// threadItems lists the threads that wait for the person.
func threadItems(threads []claude.Thread) []sdk.Item {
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
func threadOf(issue linear.Issue, threads []claude.Thread) *claude.Thread {
	mention := mentionOf(issue.Identifier)
	for index := range threads {
		if mention.MatchString(threads[index].Name) {
			return &threads[index]
		}
	}
	return nil
}

func live(thread claude.Thread) bool { return thread.State == "working" || thread.State == "blocked" }

var agentStates = map[string]string{
	"working": "agent working",
	"blocked": "agent waiting",
	"done":    "agent done",
	"failed":  "agent failed",
}
