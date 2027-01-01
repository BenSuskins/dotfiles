package ideas

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/claude"
)

// quote makes one word of the text in a shell command.
func quote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

func (store store) choose(ids []string) ([]Idea, error) {
	list, err := store.read()
	if err != nil {
		return nil, err
	}
	var chosen []Idea
	for _, id := range ids {
		idea, err := list.find(id)
		if err != nil {
			return nil, err
		}
		if idea.live() {
			return nil, errors.New("an agent is already on " + id)
		}
		chosen = append(chosen, *idea)
	}
	if len(chosen) == 0 {
		return nil, errors.New("tick an idea first")
	}
	return chosen, nil
}

// handoff is the message that gives ideas to the coordinator of the repository.
// The coordinator has its own instructions on how to grill the user.
func handoff(folder, self string, chosen []Idea) string {
	var text strings.Builder
	if len(chosen) == 1 {
		text.WriteString("Grill me about this idea before any thread starts on it.\n\n")
	} else {
		text.WriteString("Grill me about these ideas, one idea at a time, before any thread starts on them.\n\n")
	}
	for _, idea := range chosen {
		fmt.Fprintf(&text, "%s: %s\n", idea.ID, idea.Text)
		if idea.Scope != "" {
			text.WriteString("We agreed on this scope earlier. Start from it:\n<scope>\n" + idea.Scope + "\n</scope>\n")
		}
	}
	text.WriteString("\nAsk me one question at a time and recommend an answer. When I agree on the scope of an idea, save it with:\n\n")
	for _, idea := range chosen {
		text.WriteString(quote(self) + " --json=scope --folder=" + quote(folder) + " --id=" + idea.ID +
			" <<'SCOPE'\nTHE SCOPE OF " + idea.ID + ", IN MARKDOWN\nSCOPE\n\n")
	}
	text.WriteString("Then ask if I want it built. If I do, start the threads it needs, with the scope in each brief. " +
		"Start each thread's name with the idea's identifier, such as " + chosen[0].ID + ", because my list of ideas finds them by it.\n")
	return text.String()
}

// planned records that the coordinator got the ideas.
func (store store) planned(ids []string) (List, error) {
	return store.update(func(list *List) error {
		for index := range list.Ideas {
			if idea := &list.Ideas[index]; slices.Contains(ids, idea.ID) && !idea.live() {
				idea.again(planning)
			}
		}
		return nil
	})
}

// send gives each idea to a background session of its own, without questions.
func send(ctx context.Context, store store, program string, ids []string) (List, error) {
	if program == "" {
		return List{}, errors.New("the Claude Code program is not set")
	}
	chosen, err := store.choose(ids)
	if err != nil {
		return List{}, err
	}
	if _, err := store.update(func(list *List) error {
		for _, sent := range chosen {
			idea, err := list.find(sent.ID)
			if err != nil {
				return err
			}
			if idea.live() {
				return errors.New("an agent is already on " + sent.ID)
			}
			idea.again(starting)
		}
		return nil
	}); err != nil {
		return List{}, err
	}

	threads, problems := make([]Thread, len(chosen)), make([]error, len(chosen))
	var group sync.WaitGroup
	for index, idea := range chosen {
		group.Go(func() {
			name := idea.ID + " " + idea.Text
			id, err := claude.Start(ctx, program, store.folder, name, brief(idea))
			threads[index], problems[index] = Thread{ID: id, Name: name, CWD: store.folder, State: working}, err
		})
	}
	group.Wait()

	list, err := store.update(func(list *List) error {
		for index, sent := range chosen {
			idea, err := list.find(sent.ID)
			if err != nil {
				continue // It was deleted meanwhile.
			}
			if problems[index] != nil {
				idea.again("")
				idea.Ticked = true // The next try includes it.
			} else if idea.State == starting {
				idea.State, idea.Threads = working, []Thread{threads[index]}
			}
		}
		return nil
	})
	return list, errors.Join(err, errors.Join(problems...))
}

func brief(idea Idea) string {
	scope := ""
	if idea.Scope != "" {
		scope = "The user agreed to this scope. Build what it says, and no more:\n\n<scope>\n" + idea.Scope + "\n</scope>\n\n"
	}
	return "Work on this idea: " + idea.Text + "\n\n" + scope +
		"Follow the repository's own instructions and run its checks. Commit your work. " +
		"If the idea is unclear in a way that changes the result, ask before you build. " +
		"Finish with a short summary of the result, how you checked it, and the pull request link if there is one.\n"
}

var threadStates = map[string]string{
	"working": working, "blocked": waiting, "done": done, "failed": failed, "stopped": stopped,
}

// The state of an idea is the first of these that one of its threads has.
var stateOrder = []string{waiting, working, failed, done, stopped}

// A session that has not started after this time never will. Claude Code can
// take two and a half minutes.
const startLimit = 4 * time.Minute

// refresh finds the threads of each idea and what came of them, whoever
// started them.
func refresh(ctx context.Context, store store, program string) (List, error) {
	before, err := store.read()
	sent := func(idea Idea) bool { return idea.State != "" }
	if err != nil || program == "" || !slices.ContainsFunc(before.Ideas, sent) {
		return before, err
	}
	threads, err := claude.Threads(ctx, program)
	if err != nil {
		return before, err
	}
	current := map[string]Idea{}
	for _, idea := range before.Ideas {
		if next := follow(ctx, store.folder, idea, threads); sent(idea) && !reflect.DeepEqual(next, idea) {
			current[idea.ID] = next
		}
	}
	if len(current) == 0 {
		return before, nil
	}
	return store.update(func(list *List) error {
		for index, idea := range list.Ideas {
			// Another process may have sent the idea again meanwhile.
			if next, ok := current[idea.ID]; ok && idea.Since.Equal(next.Since) {
				idea.State, idea.Threads, idea.Added, idea.Removed = next.State, next.Threads, next.Added, next.Removed
				list.Ideas[index] = idea
			}
		}
		return nil
	})
}

func follow(ctx context.Context, repository string, idea Idea, threads []claude.Thread) Idea {
	found := []Thread{}
	added, removed := 0, 0
	for _, thread := range threads {
		folder, worktree := thread.Project()
		known := slices.ContainsFunc(idea.Threads, func(old Thread) bool { return old.ID == thread.ID })
		here := folder == repository || strings.HasPrefix(folder, repository+"/")
		recent := thread.StartedAt >= idea.Since.UnixMilli()
		if !known && !(here && recent && claude.Mentions(thread.Name, idea.ID)) {
			continue
		}
		found = append(found, Thread{
			ID: thread.ID, Name: cmp.Or(thread.Name, thread.ID), CWD: thread.CWD, State: cmp.Or(threadStates[thread.State], working),
		})
		if worktree != "" {
			if more, fewer, err := changes(ctx, repository, worktree); err == nil {
				added, removed = added+more, removed+fewer
			}
		}
	}
	if len(found) == 0 {
		switch age := time.Since(idea.Since); {
		case idea.State == starting && age > startLimit:
			idea.State = failed
		case (idea.State == working || idea.State == waiting) && age > time.Minute:
			idea.State = stopped // Claude Code no longer lists its threads.
		}
		return idea
	}
	idea.Threads = found
	for _, state := range stateOrder {
		if slices.ContainsFunc(found, func(thread Thread) bool { return thread.State == state }) {
			idea.State = state
			break
		}
	}
	// Merged work no longer differs from the default branch, so keep the numbers
	// it had before.
	if added+removed > 0 {
		idea.Added, idea.Removed = added, removed
	}
	return idea
}
