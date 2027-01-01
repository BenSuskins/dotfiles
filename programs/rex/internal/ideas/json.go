package ideas

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
)

// Request is what the block asks for.
type Request struct {
	Kind    string // One of the kinds of WriteJSON.
	Folder  string // Any folder in the repository.
	ID      string // The idea, for all kinds but list, add, restore and send.
	Text    string // For add and edit.
	Ticked  bool   // For tick.
	Step    int    // The number of places to move by.
	Agent   string // For send.
	Payload string // The event of Codex, for finished.
}

type ideasJSON struct {
	Name   string   `json:"name"`
	Agents []string `json:"agents"`
	Ideas  []Idea   `json:"ideas"`
	Notice string   `json:"notice"`
}

// WriteJSON does what the request asks for and prints the list. Codex calls
// finished, and run becomes Codex. Those two print nothing.
func (agents Agents) WriteJSON(ctx context.Context, output io.Writer, request Request) error {
	store, err := openStore(request.Folder)
	if err != nil {
		return err
	}
	var list List
	notice := ""
	switch request.Kind {
	case "list":
		list, err = agents.refresh(ctx, store)
		if err != nil && list.Ideas != nil {
			notice, err = "Could not check on the agents: "+err.Error(), nil
		}
	case "add":
		list, err = store.add(request.Text)
	case "edit":
		list, err = store.edit(request.ID, request.Text)
	case "tick":
		list, err = store.tick(request.ID, request.Ticked)
	case "move":
		list, err = store.move(request.ID, request.Step)
	case "delete":
		list, err = store.remove(request.ID)
	case "restore":
		list, err = store.restore()
	case "send":
		list, err = agents.send(ctx, store, request.Agent)
	case "run":
		return agents.run(store, request.ID)
	case "finished":
		return finished(ctx, store, request.ID, request.Payload)
	default:
		return fmt.Errorf("unknown request %q", request.Kind)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(ideasJSON{
		Name: filepath.Base(list.Folder), Agents: agents.names(), Ideas: list.Ideas, Notice: notice,
	})
}
