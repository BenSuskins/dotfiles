package today

import (
	"cmp"
	"path/filepath"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/claude"
	"github.com/BenSuskins/dotfiles/programs/rex/internal/linear"
	"github.com/BenSuskins/dotfiles/programs/rex/internal/planreview"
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
		if _, found := planreview.Waiting(thread.ID); found {
			alert = "plan to review"
		}
		subtitle := "Claude"
		if folder, _ := thread.Project(); folder != "" {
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
	for index := range threads {
		if claude.Mentions(threads[index].Name, issue.Identifier) {
			return &threads[index]
		}
	}
	return nil
}

func live(thread claude.Thread) bool { return thread.State == "working" || thread.State == "blocked" }

var agentStates = map[string]struct {
	text     string
	tone     sdk.Tone
	finished bool
}{
	"working": {"Claude working", sdk.Informational, false},
	"blocked": {"Claude waiting", sdk.Warning, false},
	"done":    {"Claude finished", sdk.Positive, true},
	"failed":  {"Claude failed", sdk.Negative, true},
}
