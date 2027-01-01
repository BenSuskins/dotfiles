package ideas

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/claude"
)

// Agents holds the programs. An empty one is not offered.
type Agents struct{ Claude, Codex string }

func (agents Agents) names() []string {
	names := []string{}
	if agents.Claude != "" {
		names = append(names, "claude")
	}
	if agents.Codex != "" {
		names = append(names, "codex")
	}
	return names
}

// An agent that has not started after this time never will. Claude Code can
// take two and a half minutes.
const startLimit = 4 * time.Minute

// send gives each ticked idea to an agent of its own, in its own worktree.
// Claude Code starts in the background. Codex has no such mode, so its ideas
// stay "starting" until the block opens a tab that calls Run.
func (agents Agents) send(ctx context.Context, store store, agent string) (List, error) {
	if (agent != "claude" || agents.Claude == "") && (agent != "codex" || agents.Codex == "") {
		return List{}, fmt.Errorf("the agent %q is not set up", agent)
	}
	base, err := startingPoint(ctx, store.folder)
	if err != nil {
		return List{}, err
	}
	var chosen []Idea
	if _, err := store.update(func(list *List) error {
		for index := range list.Ideas {
			idea := &list.Ideas[index]
			if idea.Ticked {
				idea.Ticked, idea.Agent, idea.State, idea.SentAt = false, agent, starting, time.Now()
				chosen = append(chosen, *idea)
			}
		}
		return nil
	}); err != nil {
		return List{}, err
	}
	if len(chosen) == 0 {
		return List{}, errors.New("tick an idea first")
	}

	problems := make([]error, len(chosen))
	// Git locks the repository while it adds a worktree, so this is one by one.
	for index := range chosen {
		chosen[index].Folder, chosen[index].Base, problems[index] = addWorktree(ctx, store.folder, base, chosen[index])
	}
	var group sync.WaitGroup
	for index := range chosen {
		idea, problem := &chosen[index], &problems[index]
		if agent != "claude" || *problem != nil {
			continue
		}
		group.Go(func() {
			name := strings.TrimLeft(idea.Text, "-– ")
			idea.Session, *problem = claude.Start(ctx, agents.Claude, idea.Folder, cmp.Or(name, "Idea"), brief(*idea))
			idea.State = working
		})
	}
	group.Wait()

	list, err := store.update(func(list *List) error {
		for index, sent := range chosen {
			idea, err := list.find(sent.ID)
			if err != nil {
				continue // It was deleted meanwhile.
			}
			idea.SentAt, idea.Folder, idea.Base = time.Now(), sent.Folder, sent.Base
			if problems[index] != nil {
				// It stays ticked, so that the next try includes it.
				idea.Ticked, idea.Agent, idea.State = true, "", ""
				continue
			}
			idea.Session, idea.State = sent.Session, sent.State
		}
		return nil
	})
	return list, errors.Join(err, errors.Join(problems...))
}

func brief(idea Idea) string {
	return "Work on this idea: " + idea.Text + "\n\n" +
		"You are in a Git worktree that was made for it, on its own branch. Stay in this folder. " +
		"If there is work on the idea here already, continue from it.\n\n" +
		"Follow the repository's own instructions and run its checks. Commit your work. " +
		"If the idea is unclear in a way that changes the result, ask before you build. " +
		"Finish with a short summary of the result, how you checked it, and the pull request link if there is one.\n"
}

var claudeStates = map[string]string{
	"working": working, "blocked": waiting, "done": done, "failed": failed, "stopped": stopped,
}

// refresh looks at what the agents did since the last time. Ideas that an agent
// finished keep the numbers they had then.
func (agents Agents) refresh(ctx context.Context, store store) (List, error) {
	before, err := store.read()
	if err != nil {
		return before, err
	}
	var threads map[string]claude.Thread
	var problem error
	current := map[string]Idea{}
	for _, idea := range before.Ideas {
		if idea.State == "" || idea.State == done {
			continue
		}
		next := idea
		switch {
		case idea.State == starting:
			if time.Since(idea.SentAt) > startLimit {
				next.State = failed
			}
		case idea.Agent == "claude" && agents.Claude != "":
			if threads == nil && problem == nil {
				var found []claude.Thread
				found, problem = claude.Threads(ctx, agents.Claude)
				threads = map[string]claude.Thread{}
				for _, thread := range found {
					threads[thread.ID] = thread
				}
			}
			if problem != nil {
				continue
			}
			if thread, ok := threads[idea.Session]; ok {
				next.State = cmp.Or(claudeStates[thread.State], idea.State)
			} else if time.Since(idea.SentAt) > time.Minute {
				next.State = stopped // Claude Code no longer lists it.
			}
		case idea.Agent == "codex" && idea.live() && !alive(idea.PID):
			next.State = stopped
		}
		if added, removed, err := changes(ctx, next); err == nil {
			next.Added, next.Removed = added, removed
		}
		if next.Agent == "codex" && next.State == stopped && idea.live() && next.Added+next.Removed > 0 {
			next.State = done
		}
		if next != idea {
			current[idea.ID] = next
		}
	}
	if len(current) == 0 {
		return before, problem
	}
	list, err := store.update(func(list *List) error {
		for index, idea := range list.Ideas {
			next, ok := current[idea.ID]
			// Another process may have sent or finished the idea meanwhile.
			if ok && idea.State == before.Ideas[before.index(idea.ID)].State && idea.SentAt.Equal(next.SentAt) {
				list.Ideas[index].State, list.Ideas[index].Added, list.Ideas[index].Removed = next.State, next.Added, next.Removed
			}
		}
		return nil
	})
	return list, errors.Join(err, problem)
}

func alive(pid int) bool {
	return pid > 0 && !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// codexCommand starts on the idea, or continues the session it had. Codex calls
// this program after each turn, which is how the list knows that it finished.
func codexCommand(codex, self, folder string, idea Idea) ([]string, error) {
	notify, err := json.Marshal([]string{self, "--json=finished", "--folder=" + folder, "--id=" + idea.ID})
	if err != nil {
		return nil, err
	}
	command := []string{codex, "-c", "notify=" + string(notify)}
	if idea.Session != "" {
		return append(command, "resume", idea.Session), nil
	}
	return append(command, brief(idea)), nil
}

// run replaces this process with Codex, in the terminal of the block's tab.
func (agents Agents) run(store store, id string) error {
	if agents.Codex == "" {
		return errors.New("Codex is not set up")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	var command []string
	var folder string
	if _, err := store.update(func(list *List) error {
		idea, err := list.find(id)
		if err != nil {
			return err
		}
		if idea.Agent != "codex" || idea.Folder == "" {
			return errors.New("Codex does not have this idea")
		}
		folder = idea.Folder
		command, err = codexCommand(agents.Codex, self, store.folder, *idea)
		idea.PID = os.Getpid() // Codex keeps it.
		if idea.State != done {
			idea.State = working
		}
		return err
	}); err != nil {
		return err
	}
	if err := os.Chdir(folder); err != nil {
		return err
	}
	return syscall.Exec(command[0], command, os.Environ())
}

// finished records the end of a turn of Codex. A turn that changed nothing most
// likely ended in a question.
func finished(ctx context.Context, store store, id, payload string) error {
	var event struct {
		Type   string `json:"type"`
		Thread string `json:"thread-id"`
	}
	if err := json.Unmarshal([]byte(payload), &event); err != nil {
		return fmt.Errorf("decode the event of Codex: %w", err)
	}
	if event.Type != "agent-turn-complete" {
		return nil
	}
	list, err := store.read()
	if err != nil {
		return err
	}
	idea, err := list.find(id)
	if err != nil {
		return err
	}
	added, removed, err := changes(ctx, *idea)
	if err != nil {
		return err
	}
	_, err = store.update(func(list *List) error {
		idea, err := list.find(id)
		if err != nil || idea.Agent != "codex" {
			return err
		}
		idea.Session, idea.Added, idea.Removed = cmp.Or(event.Thread, idea.Session), added, removed
		idea.State = waiting
		if added+removed > 0 {
			idea.State = done
		}
		return nil
	})
	return err
}
