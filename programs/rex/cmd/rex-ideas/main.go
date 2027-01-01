// Command rex-ideas keeps the lists of the Ideas block, and gives ideas to
// Claude Code and Codex.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/BenSuskins/dotfiles/programs/rex/internal/ideas"
)

func main() {
	var agents ideas.Agents
	var request ideas.Request
	flag.StringVar(&request.Kind, "json", "list", "what to do: list, add, edit, tick, move, delete, restore, send, run or finished")
	flag.StringVar(&request.Folder, "folder", "", "a folder in the repository that the ideas are for")
	flag.StringVar(&request.ID, "id", "", "the idea")
	flag.StringVar(&request.Text, "text", "", "the idea's text, for --json=add and --json=edit")
	flag.BoolVar(&request.Ticked, "ticked", false, "the new value for --json=tick")
	flag.IntVar(&request.Step, "step", 0, "places to move by for --json=move")
	flag.StringVar(&request.Agent, "agent", "", "claude or codex, for --json=send")
	flag.StringVar(&agents.Claude, "claude", "", "Claude Code program")
	flag.StringVar(&agents.Codex, "codex", "", "Codex program")
	flag.Parse()
	request.Payload = flag.Arg(0)
	if err := agents.WriteJSON(context.Background(), os.Stdout, request); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
