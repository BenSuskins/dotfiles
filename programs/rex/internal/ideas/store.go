// Package ideas keeps a list of ideas for each repository, gives them to coding
// agents, and follows what came of them.
package ideas

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// The states of an idea. It is empty until the idea goes to the coordinator,
// which makes it planning, or to an agent.
const (
	planning = "planning"
	starting = "starting"
	working  = "working"
	waiting  = "waiting"
	done     = "done"
	failed   = "failed"
	stopped  = "stopped"
)

// Idea is one line of the list.
type Idea struct {
	ID      string    `json:"id"` // Such as IDEA-7, which the names of its threads hold.
	Text    string    `json:"text"`
	Scope   string    `json:"scope"` // What the user agreed to before the work, in Markdown.
	Ticked  bool      `json:"ticked"`
	State   string    `json:"state"`
	Threads []Thread  `json:"threads"`
	Added   int       `json:"added"`
	Removed int       `json:"removed"`
	Since   time.Time `json:"since"` // Older threads belong to an earlier try.
}

// Thread is a Claude Code background session that works on the idea.
type Thread struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	CWD   string `json:"cwd"`
	State string `json:"state"`
}

// again forgets the work on the idea, but not its scope.
func (idea *Idea) again(state string) {
	idea.State, idea.Threads, idea.Added, idea.Removed = state, []Thread{}, 0, 0
	idea.Ticked, idea.Since = false, time.Now()
}

// live says if an agent still works on the idea, or waits for an answer.
func (idea Idea) live() bool {
	return idea.State == starting || idea.State == working || idea.State == waiting
}

// List is the saved file.
type List struct {
	Folder  string   `json:"folder"`
	Ideas   []Idea   `json:"ideas"`
	Last    int      `json:"last"` // The highest number that an idea got.
	Deleted *Deleted `json:"deleted,omitempty"`
}

// Deleted is the idea that was deleted last, so that the user can take it back.
type Deleted struct {
	Idea  Idea `json:"idea"`
	Index int  `json:"index"`
}

func (list List) index(id string) int {
	return slices.IndexFunc(list.Ideas, func(idea Idea) bool { return idea.ID == id })
}

func (list *List) find(id string) (*Idea, error) {
	if index := list.index(id); index >= 0 {
		return &list.Ideas[index], nil
	}
	return nil, errors.New("this idea is no longer in the list")
}

// store reads and writes the list of one repository.
type store struct{ folder, path string }

// openStore finds the list of the repository that holds the folder. All
// worktrees of a repository share one list. A folder outside Git has its own.
func openStore(folder string) (store, error) {
	if !filepath.IsAbs(folder) {
		return store{}, errors.New("--folder needs an absolute path")
	}
	folder = filepath.Clean(folder)
	output, err := exec.Command("git", "-C", folder, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if common := strings.TrimSpace(string(output)); err == nil && filepath.Base(common) == ".git" {
		folder = filepath.Dir(common)
	}
	// Ideas cannot be fetched again, so they are not in the cache directory.
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return store{}, err
		}
		state = filepath.Join(home, ".local", "state")
	}
	sum := sha256.Sum256([]byte(folder))
	name := filepath.Base(folder) + "-" + hex.EncodeToString(sum[:4]) + ".json"
	return store{folder: folder, path: filepath.Join(state, "rex-ideas", name)}, nil
}

func (store store) read() (List, error) {
	list := List{Folder: store.folder, Ideas: []Idea{}}
	contents, err := os.ReadFile(store.path)
	if errors.Is(err, fs.ErrNotExist) {
		return list, nil
	} else if err != nil {
		return list, err
	}
	if err := json.Unmarshal(contents, &list); err != nil {
		return list, fmt.Errorf("read %s: %w", store.path, err)
	}
	return list, nil
}

// update changes the list while no other process can. The block, the
// coordinator and a second block can all write at the same time.
func (store store) update(change func(*List) error) (List, error) {
	directory := filepath.Dir(store.path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return List{}, err
	}
	lock, err := os.OpenFile(store.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return List{}, err
	}
	defer lock.Close() // This also unlocks it.
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return List{}, err
	}
	list, err := store.read()
	if err != nil {
		return list, err
	}
	if err := change(&list); err != nil {
		return list, err
	}
	contents, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return list, err
	}
	file, err := os.CreateTemp(directory, ".ideas-")
	if err != nil {
		return list, err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(contents)
	if err := errors.Join(err, file.Close()); err != nil {
		return list, err
	}
	return list, os.Rename(file.Name(), store.path)
}

func clean(text string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "", errors.New("an idea needs some text")
	}
	return text, nil
}

func (store store) add(text string) (List, error) {
	text, err := clean(text)
	if err != nil {
		return List{}, err
	}
	return store.update(func(list *List) error {
		list.Last++
		list.Ideas = append(list.Ideas, Idea{ID: fmt.Sprintf("IDEA-%d", list.Last), Text: text, Threads: []Thread{}, Since: time.Now()})
		return nil
	})
}

func (store store) edit(id, text string) (List, error) {
	text, err := clean(text)
	if err != nil {
		return List{}, err
	}
	return store.update(func(list *List) error {
		idea, err := list.find(id)
		if err != nil {
			return err
		}
		idea.Text = text
		return nil
	})
}

// tick chooses the ideas to send. An idea that was sent before becomes open again.
func (store store) tick(id string, ticked bool) (List, error) {
	return store.update(func(list *List) error {
		idea, err := list.find(id)
		if err != nil {
			return err
		}
		if idea.live() {
			return errors.New("an agent is still on this idea")
		}
		if ticked {
			idea.again("")
		}
		idea.Ticked = ticked
		return nil
	})
}

func (store store) move(id string, step int) (List, error) {
	return store.update(func(list *List) error {
		from := list.index(id)
		if from < 0 {
			return errors.New("this idea is no longer in the list")
		}
		idea := list.Ideas[from]
		to := max(0, min(len(list.Ideas)-1, from+step))
		list.Ideas = slices.Insert(slices.Delete(list.Ideas, from, from+1), to, idea)
		return nil
	})
}

// remove only takes the idea off the list. Its threads and their work stay.
func (store store) remove(id string) (List, error) {
	return store.update(func(list *List) error {
		index := list.index(id)
		if index < 0 {
			return nil
		}
		list.Deleted = &Deleted{Idea: list.Ideas[index], Index: index}
		list.Ideas = slices.Delete(list.Ideas, index, index+1)
		return nil
	})
}

func (store store) restore() (List, error) {
	return store.update(func(list *List) error {
		if list.Deleted == nil {
			return errors.New("there is no deleted idea to bring back")
		}
		index := min(list.Deleted.Index, len(list.Ideas))
		list.Ideas = slices.Insert(list.Ideas, index, list.Deleted.Idea)
		list.Deleted = nil
		return nil
	})
}

func (store store) scope(id, text string) (List, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return List{}, errors.New("the scope is empty. Send it to stdin")
	}
	return store.update(func(list *List) error {
		idea, err := list.find(id)
		if err != nil {
			return err
		}
		idea.Scope = text
		return nil
	})
}
