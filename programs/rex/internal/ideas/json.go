package ideas

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// Request is what the block or the coordinator asks for.
type Request struct {
	Kind   string // One of the kinds of WriteJSON.
	Folder string // Any folder in the repository.
	ID     string // The idea. Handoff, planned and send take several, with commas.
	Text   string // For add and edit.
	Ticked bool   // For tick.
	Step   int    // The number of places to move by.
	Claude string // The Claude Code program, for list and send.
	Self   string // The path of this program, for handoff.
}

type ideasJSON struct {
	Name   string `json:"name"`
	Ideas  []Idea `json:"ideas"`
	Notice string `json:"notice"`
}

// WriteJSON does what the request asks for and prints the list. Handoff prints
// the message for the coordinator instead. Only scope reads the input.
func WriteJSON(ctx context.Context, input io.Reader, output io.Writer, request Request) error {
	store, err := openStore(request.Folder)
	if err != nil {
		return err
	}
	var ids []string
	if request.ID != "" {
		ids = strings.Split(request.ID, ",")
	}
	var list List
	notice := ""
	switch request.Kind {
	case "list":
		list, err = refresh(ctx, store, request.Claude)
		if err != nil && list.Ideas != nil {
			notice, err = "Could not check on the threads: "+err.Error(), nil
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
	case "scope":
		var text []byte
		if text, err = io.ReadAll(input); err == nil {
			list, err = store.scope(request.ID, string(text))
		}
	case "handoff":
		chosen, err := store.choose(ids)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(map[string]string{"brief": handoff(store.folder, request.Self, chosen)})
	case "planned":
		list, err = store.planned(ids)
	case "send":
		list, err = send(ctx, store, request.Claude, ids)
	default:
		return fmt.Errorf("unknown request %q", request.Kind)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(ideasJSON{Name: filepath.Base(list.Folder), Ideas: list.Ideas, Notice: notice})
}
