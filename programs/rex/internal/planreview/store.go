// Package planreview keeps the plans that Claude Code sessions wait on, and the
// comments on them. A hook hands over each plan and waits for the answer, so
// the answer always reaches the session that wrote the plan.
package planreview

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// The states of a plan.
const (
	waiting  = "waiting"  // The session waits for an answer.
	revising = "revising" // The session got comments.
	replied  = "replied"  // It answered the comments without a new plan.
	approved = "approved"
	closed   = "closed" // The session ended or moved on without an answer.
)

// The states of a comment.
const (
	open     = "open" // Not sent yet.
	sent     = "sent"
	resolved = "resolved"
)

// Plan is the last plan of one session.
type Plan struct {
	Session  string    `json:"session"`
	Folder   string    `json:"folder"`
	Block    string    `json:"block"` // The Rex block of the session's terminal, if it has one.
	Text     string    `json:"text"`
	Previous string    `json:"previous"` // The version before, to show what changed.
	Version  int       `json:"version"`
	State    string    `json:"state"`
	Process  int       `json:"process"` // The hook that waits.
	At       time.Time `json:"at"`
	Comments []Comment `json:"comments"`
	Last     int       `json:"last"` // The highest ID that a comment got.
	Answer   *Answer   `json:"answer,omitempty"`
}

// Comment is on one element of the plan.
type Comment struct {
	ID     int    `json:"id"`
	Line   int    `json:"line"` // Zero when a new version no longer has the text.
	Quote  string `json:"quote"`
	Source string `json:"source"` // The Markdown that it is on.
	Body   string `json:"body"`
	State  string `json:"state"`
}

// Answer is on its way to the hook.
type Answer struct {
	Version int    `json:"version"`
	Approve bool   `json:"approve"`
	Message string `json:"message"`
}

func (plan Plan) title() string {
	elements := parse(plan.Text)
	for _, element := range elements {
		if element.Kind == "heading" {
			return element.plain()
		}
	}
	for _, element := range elements {
		if text := element.plain(); text != "" {
			return text
		}
	}
	return "Plan"
}

func (plan Plan) unsent() int {
	count := 0
	for _, comment := range plan.Comments {
		if comment.State == open {
			count++
		}
	}
	return count
}

// current corrects the state if the hook is gone without a word.
func (plan Plan) current() Plan {
	if plan.State == waiting && errors.Is(syscall.Kill(plan.Process, 0), syscall.ESRCH) {
		plan.State = closed
	}
	return plan
}

// store is the folder with a file for each session. Plans hold private work and
// comments cannot be fetched again, so it is not in the cache directory.
type store struct{ folder string }

func openStore() (store, error) {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return store{}, err
		}
		state = filepath.Join(home, ".local", "state")
	}
	return store{filepath.Join(state, "rex-plans")}, nil
}

var sessionID = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

func (store store) path(session string) (string, error) {
	if !sessionID.MatchString(session) {
		return "", fmt.Errorf("%q is not a session", session)
	}
	return filepath.Join(store.folder, session+".json"), nil
}

func (store store) read(session string) (Plan, error) {
	path, err := store.path(session)
	if err != nil {
		return Plan{}, err
	}
	contents, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Plan{}, errors.New("this session has no plan")
	} else if err != nil {
		return Plan{}, err
	}
	var plan Plan
	if err := json.Unmarshal(contents, &plan); err != nil {
		return Plan{}, fmt.Errorf("read %s: %w", path, err)
	}
	return plan, nil
}

// all returns every plan, newest first.
func (store store) all() ([]Plan, error) {
	entries, err := os.ReadDir(store.folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	plans := []Plan{}
	for _, entry := range entries {
		session, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok {
			continue
		}
		if plan, err := store.read(session); err == nil {
			plans = append(plans, plan.current())
		}
	}
	slices.SortFunc(plans, func(a, b Plan) int {
		return cmp.Or(b.At.Compare(a.At), strings.Compare(a.Session, b.Session))
	})
	return plans, nil
}

// update changes a plan while no other process can. The hook and several blocks
// can all write at the same time. A session without a plan starts with an empty one.
func (store store) update(session string, change func(*Plan) error) (Plan, error) {
	path, err := store.path(session)
	if err != nil {
		return Plan{}, err
	}
	if err := os.MkdirAll(store.folder, 0o700); err != nil {
		return Plan{}, err
	}
	lock, err := os.OpenFile(filepath.Join(store.folder, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return Plan{}, err
	}
	defer lock.Close() // This also unlocks it.
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return Plan{}, err
	}
	plan := Plan{Session: session, Comments: []Comment{}}
	if _, err := os.Stat(path); err == nil {
		if plan, err = store.read(session); err != nil {
			return Plan{}, err
		}
	}
	if err := change(&plan); err != nil {
		return plan, err
	}
	contents, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return plan, err
	}
	file, err := os.CreateTemp(store.folder, ".plan-")
	if err != nil {
		return plan, err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(contents)
	if err := errors.Join(err, file.Close()); err != nil {
		return plan, err
	}
	return plan, os.Rename(file.Name(), path)
}

// keepFor is how long a finished plan stays in the list.
const keepFor = 30 * 24 * time.Hour

// prune removes old plans, except those with comments that were never sent.
func (store store) prune() {
	plans, _ := store.all()
	for _, plan := range plans {
		if plan.State != waiting && plan.unsent() == 0 && time.Since(plan.At) > keepFor {
			if path, err := store.path(plan.Session); err == nil {
				_ = os.Remove(path)
			}
		}
	}
}

// present records a new version of the session's plan.
func (plan *Plan) present(text, folder, block string, process int) {
	if plan.Version > 0 && plan.Text != text {
		plan.Previous = plan.Text
	}
	plan.Text, plan.Folder, plan.Block, plan.Process = text, folder, block, process
	plan.Version++
	plan.State, plan.At, plan.Answer = waiting, time.Now(), nil
	lines := strings.Split(text, "\n")
	for index := range plan.Comments {
		plan.Comments[index].follow(lines)
	}
}

// follow finds the text of the comment in a new version: the match that is
// nearest to where it was.
func (comment *Comment) follow(lines []string) {
	source := strings.Split(comment.Source, "\n")
	found := 0
	for start := 0; start+len(source) <= len(lines); start++ {
		if slices.Equal(lines[start:start+len(source)], source) &&
			(found == 0 || distance(start+1, comment.Line) < distance(found, comment.Line)) {
			found = start + 1
		}
	}
	comment.Line = found
}

func distance(a, b int) int { return max(a-b, b-a) }

// add puts a comment on the element that starts at this line of this version.
func (plan *Plan) add(version, line int, body string) error {
	text := plan.Text
	if version == plan.Version-1 && plan.Previous != "" {
		text = plan.Previous // Claude sent a new version while the person was typing.
	} else if version != plan.Version {
		return errors.New("Claude has changed the plan. Look at the new version first")
	}
	lines := strings.Split(text, "\n")
	for _, element := range parse(text) {
		if element.Line != line || element.End > len(lines) {
			continue
		}
		plan.Last++
		comment := Comment{
			ID: plan.Last, Line: line, Quote: element.plain(), Body: body, State: open,
			Source: strings.Join(lines[line-1:element.End], "\n"),
		}
		comment.follow(strings.Split(plan.Text, "\n"))
		plan.Comments = append(plan.Comments, comment)
		return nil
	}
	return fmt.Errorf("the plan has nothing on line %d", line)
}

func (plan *Plan) comment(id int) (*Comment, error) {
	for index := range plan.Comments {
		if plan.Comments[index].ID == id {
			return &plan.Comments[index], nil
		}
	}
	return nil, errors.New("this comment is gone")
}

func (plan *Plan) edit(id int, body string) error {
	comment, err := plan.comment(id)
	if err == nil {
		comment.Body, comment.State = body, open
	}
	return err
}

func (plan *Plan) remove(id int) {
	plan.Comments = slices.DeleteFunc(plan.Comments, func(comment Comment) bool { return comment.ID == id })
}

// resolve settles a comment. Once more, it is open again and goes with the next answer.
func (plan *Plan) resolve(id int) error {
	comment, err := plan.comment(id)
	if err != nil {
		return err
	}
	if comment.State == resolved {
		comment.State = open
	} else {
		comment.State = resolved
	}
	return nil
}

// changed returns the lines of the text that are not in the version before.
func changed(before, after string) map[int]bool {
	if before == "" {
		return nil
	}
	old, new := strings.Split(before, "\n"), strings.Split(after, "\n")
	if len(old)*len(new) > 4_000_000 {
		return nil // Too long to compare. Without marks, it still reads well.
	}
	// common[i][j] is the length of the longest common part of old[i:] and new[j:].
	common := make([][]int, len(old)+1)
	for index := range common {
		common[index] = make([]int, len(new)+1)
	}
	for i := len(old) - 1; i >= 0; i-- {
		for j := len(new) - 1; j >= 0; j-- {
			if old[i] == new[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	lines := map[int]bool{}
	for i, j := 0, 0; j < len(new); {
		switch {
		case i < len(old) && old[i] == new[j]:
			i, j = i+1, j+1
		case i < len(old) && common[i+1][j] >= common[i][j+1]:
			i++
		default:
			j++
			lines[j] = true
		}
	}
	return lines
}
