package planreview

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/claude"
)

// Request is what a block asks for.
type Request struct {
	Kind    string // One of the kinds of WriteJSON.
	Session string // Find also takes the start of it, which is a thread's ID.
	Version int    // The version that the person looks at.
	Line    int    // For add.
	ID      int    // The comment, for edit, delete and resolve.
	Text    string // For add, edit and send.
	Claude  string // The Claude Code program, for session.
}

type planJSON struct {
	Session string `json:"session"`
	Title   string `json:"title"`
	Folder  string `json:"folder"`
	Name    string `json:"name"` // Of the folder.
	State   string `json:"state"`
	Version int    `json:"version"`
	Unsent  int    `json:"unsent"`
	At      string `json:"at"`

	Block    string    `json:"block,omitempty"`
	Words    int       `json:"words,omitempty"`
	Elements []Element `json:"elements,omitempty"`
	Comments []Comment `json:"comments,omitempty"`
}

type sessionJSON struct {
	Thread string `json:"thread"` // Empty for a session in a terminal.
	Name   string `json:"name"`
	CWD    string `json:"cwd"`
	Block  string `json:"block"`
}

// project is the folder that the session was started in, without its worktree.
func (plan Plan) project() string {
	folder, _ := claude.Thread{CWD: plan.Folder}.Project()
	return folder
}

func (plan Plan) summary() planJSON {
	plan = plan.current()
	return planJSON{
		Session: plan.Session, Title: plan.title(), Folder: plan.project(), Name: filepath.Base(plan.project()),
		State: plan.State, Version: plan.Version, Unsent: plan.unsent(), At: plan.At.Local().Format("Jan 2, 15:04"),
	}
}

func (plan Plan) whole() planJSON {
	shown := plan.summary()
	shown.Block, shown.Comments = plan.Block, plan.Comments
	shown.Words = len(strings.Fields(plan.Text))
	shown.Elements = parse(plan.Text)
	lines := changed(plan.Previous, plan.Text)
	for index := range shown.Elements {
		element := &shown.Elements[index]
		for line := element.Line; line <= element.End; line++ {
			element.Changed = element.Changed || lines[line]
		}
	}
	return shown
}

// Waiting returns the plan that a session waits on. It also takes the ID of a
// thread, which is the start of its session.
func Waiting(session string) (Plan, bool) {
	store, err := openStore()
	if err != nil || session == "" {
		return Plan{}, false
	}
	plans, _ := store.all()
	for _, plan := range plans {
		if plan.State == waiting && strings.HasPrefix(plan.Session, session) {
			return plan, true
		}
	}
	return Plan{}, false
}

// WriteJSON does what the request asks for and prints the plan. List prints all
// plans without their text, find the one that a thread waits on, session where
// to open the session, and brief the message for the coordinator.
func WriteJSON(ctx context.Context, output io.Writer, request Request) error {
	store, err := openStore()
	if err != nil {
		return err
	}
	encode := json.NewEncoder(output).Encode
	change := func(change func(*Plan) error) (Plan, error) {
		if _, err := store.read(request.Session); err != nil {
			return Plan{}, err
		}
		return store.update(request.Session, change)
	}
	text := strings.Join(strings.Fields(request.Text), " ")
	if text == "" && (request.Kind == "add" || request.Kind == "edit") {
		return errors.New("a comment needs some text")
	}

	var plan Plan
	switch request.Kind {
	case "list":
		plans, err := store.all()
		if err != nil {
			return err
		}
		items := []planJSON{}
		for _, plan := range plans {
			items = append(items, plan.summary())
		}
		return encode(map[string]any{"items": items})
	case "find":
		plan, found := Waiting(request.Session)
		if !found {
			return encode(map[string]any{"found": false})
		}
		return encode(map[string]any{"found": true, "session": plan.Session, "title": plan.title()})
	case "session":
		plan, err := store.read(request.Session)
		if err != nil {
			return err
		}
		session, err := claude.FindSession(ctx, request.Claude, plan.Session)
		if err != nil {
			return err
		} else if session == nil {
			return errors.New("Claude Code no longer has this session")
		}
		return encode(sessionJSON{Thread: session.ID, Name: cmp.Or(session.Name, plan.title()), CWD: session.CWD, Block: plan.Block})
	case "brief":
		plan, err := store.read(request.Session)
		if err != nil {
			return err
		}
		return encode(map[string]string{"brief": plan.brief()})
	case "show":
		plan, err = store.read(request.Session)
	case "add":
		plan, err = change(func(plan *Plan) error { return plan.add(request.Version, request.Line, text) })
	case "edit":
		plan, err = change(func(plan *Plan) error { return plan.edit(request.ID, text) })
	case "delete":
		plan, err = change(func(plan *Plan) error { plan.remove(request.ID); return nil })
	case "resolve":
		plan, err = change(func(plan *Plan) error { return plan.resolve(request.ID) })
	case "send", "approve":
		if _, err := store.read(request.Session); err != nil {
			return err
		}
		plan, err = store.answer(ctx, request.Session, request.Version, request.Kind == "approve", text)
	default:
		return fmt.Errorf("unknown request %q", request.Kind)
	}
	if err != nil {
		return err
	}
	return encode(plan.whole())
}

// brief gives the plan to the coordinator, which did not write it.
func (plan Plan) brief() string {
	state := "The user has not approved it yet."
	if plan.State == approved {
		state = "The user approved it, and the session that wrote it is building it."
	}
	return fmt.Sprintf("Look at this plan, and help the user decide on it. %s "+
		"It comes from the Claude Code session %s in %s. Do not build it or start a thread for it unless the user asks.\n\n%s\n",
		state, plan.Session, plan.Folder, strings.TrimSpace(plan.Text))
}
