// Command rex-ideas keeps the lists of the Ideas block, and gives ideas to
// Claude Code.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/ideas"
)

func main() {
	var request ideas.Request
	flag.StringVar(&request.Kind, "json", "list", "what to do: list, add, edit, tick, move, delete, restore, folders, brief, planned or start")
	flag.StringVar(&request.Folder, "folder", "", "a folder in the repository that the ideas are for")
	flag.StringVar(&request.ID, "id", "", "the idea, or several with commas for brief, planned and start")
	flag.StringVar(&request.Text, "text", "", "the idea's text, for --json=add and --json=edit")
	flag.BoolVar(&request.Ticked, "ticked", false, "the new value for --json=tick")
	flag.IntVar(&request.Step, "step", 0, "places to move by for --json=move")
	flag.StringVar(&request.Claude, "claude", "", "Claude Code program, for --json=list and --json=start")
	flag.StringVar(&request.Workspace, "workspace", "", "folder that holds the repositories, for --json=folders")
	flag.Parse()
	if err := ideas.WriteJSON(context.Background(), os.Stdout, request); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
