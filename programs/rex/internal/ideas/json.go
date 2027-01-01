package ideas

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/handoff"
)

// Request is what the block asks for.
type Request struct {
	Kind   string // One of the kinds of WriteJSON.
	Folder string // Any folder in the repository.
	ID     string // The idea. Brief, planned and start take several, with commas.
	Text   string // For add and edit.
	Ticked bool   // For tick.
	Step   int    // The number of places to move by.
	Claude string // The Claude Code program, for list and start.

	Workspace string // The folder that holds the repositories, for folders.
}

type ideasJSON struct {
	Name   string `json:"name"`
	Ideas  []Idea `json:"ideas"`
	Notice string `json:"notice"`
}

// WriteJSON does what the request asks for and prints the list. Brief prints
// the message for the coordinator instead, and folders the repositories that an
// idea can be for.
func WriteJSON(ctx context.Context, output io.Writer, request Request) error {
	if request.Kind == "folders" {
		folders, err := handoff.Folders(request.Workspace)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(folders)
	}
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
	case "brief":
		chosen, err := store.choose(ids)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(map[string]string{"brief": plan(chosen)})
	case "planned":
		list, err = store.planned(ids)
	case "start":
		list, err = start(ctx, store, request.Claude, ids)
	default:
		return fmt.Errorf("unknown request %q", request.Kind)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(ideasJSON{Name: filepath.Base(list.Folder), Ideas: list.Ideas, Notice: notice})
}
